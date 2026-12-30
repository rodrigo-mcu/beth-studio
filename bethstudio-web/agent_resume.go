package main

// agent_resume.go — "Retomar sessões do Claude" depois que o host reinicia.
//
// Um hook do Claude Code (`bethstudio-tool.exe agent-hook`, nos eventos
// SessionStart e SessionEnd) grava, para cada terminal, qual sessão do Claude
// roda nele: o terminal vem de WEZTERM_PANE (o host põe essa variável em todo
// terminal; o patch 0205 a leva também para dentro do WSL) e o host vem do
// host.pid, como em toda identidade de pane do Studio. Um arquivo por terminal
// em <dados>\agent-sessions.
//
// A receita da restauração (pane_specs.go) leva o id da sessão de cada
// terminal. Quando o host volta vazio e o Studio recria os terminais, cada
// terminal que tinha uma sessão vira uma oferta: a faixa do Studio mostra
// "Retomar" (ou o Studio retoma sozinho, se a pessoa escolheu isso), que
// digita `claude --resume <id>` no terminal novo.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const agentHookFlag = "agent-hook"

var agentSessionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{7,79}$`)

// agentRecord: o que o hook grava por terminal.
type agentRecord struct {
	Agent     string `json:"agent"` // "claude"
	SessionID string `json:"session_id"`
	Pane      int    `json:"pane"`
	Host      string `json:"host"`
	Cwd       string `json:"cwd,omitempty"`
	Side      string `json:"side,omitempty"` // windows | wsl
	// Profile: a pasta do perfil (CLAUDE_CONFIG_DIR) quando não é ~/.claude (claude_profiles.go)
	Profile string `json:"profile,omitempty"`
	// Source: como a sessão começou (startup, resume, clear, compact); vazio = não se sabe
	Source string `json:"source,omitempty"`
	At     int64  `json:"at"` // unix: último SessionStart
	Ended  int64  `json:"ended,omitempty"`

	// só do Codex e do OpenCode (chat_agents.go), nunca gravados
	distro string
	path   string // o arquivo da conversa (Codex)
	state  string // chatSt*
	proc   string // o processo: chave da visão enquanto não há conversa
}

// isClaude: registro do hook do Claude (os antigos não dizem o agente).
func (r agentRecord) isClaude() bool { return r.Agent != "codex" && r.Agent != "opencode" }

func agentSessionsDir() string { return filepath.Join(ponteDataDir(), "agent-sessions") }

// hostIDIn: a mesma identidade de settingsStore.hostID (pid@mtime do host.pid).
func hostIDIn(dir string) string {
	p := filepath.Join(dir, "host.pid")
	if id := hostID(); id != "" {
		p = filepath.Join(dir, "hosts", id+".pid")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	fi, err := os.Stat(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b)) + "@" + strconv.FormatInt(fi.ModTime().Unix(), 10)
}

func agentRecordFile(dir, host string, pane int) string {
	h := strings.NewReplacer("@", "_", ":", "_", `\`, "_", "/", "_").Replace(host)
	return filepath.Join(dir, fmt.Sprintf("%s-%d.json", h, pane))
}

// hookPaneOfParents: trocada nos testes, que rodam dentro de um terminal do Studio.
var hookPaneOfParents = hookPaneFromProcessTree

// agentHookMain roda dentro do hook do Claude: nunca falha, nunca escreve na
// saída (o Claude mostraria) e termina rápido.
func agentHookMain(args []string, in io.Reader) int {
	var input struct {
		SessionID string `json:"session_id"`
		Cwd       string `json:"cwd"`
		Event     string `json:"hook_event_name"`
		// o .jsonl da sessão: diz o perfil (a variável de ambiente não passa do WSL para o .exe)
		Transcript string `json:"transcript_path"`
		Source     string `json:"source"` // startup | resume | clear | compact
	}
	b, _ := io.ReadAll(io.LimitReader(in, 1<<20))
	_ = json.Unmarshal(b, &input)
	if !agentSessionIDRe.MatchString(input.SessionID) {
		return 0
	}
	mode := hookModeOf(args, input.SessionID)
	if mode == hookPrint {
		return 0 // claude -p / SDK (hook_attended.go): não é a conversa do terminal, nem no início nem no fim
	}
	// Sem WEZTERM_PANE (terminal WSL aberto por um host sem o patch 0205, ou
	// fora do Studio): grava só pela pasta; o Studio casa pela pasta se der.
	pane, err := strconv.Atoi(strings.TrimSpace(os.Getenv("WEZTERM_PANE")))
	if err != nil || pane < 0 {
		// O Claude (ou quem o abriu) pode ter tirado a variável do ambiente do hook, mas
		// o shell do terminal a mantém: procura nos processos pais.
		if n, ok := hookPaneOfParents(); ok {
			pane, err = n, nil
		}
	}
	if err != nil || pane < 0 {
		pane = -1
		if strings.TrimSpace(input.Cwd) == "" {
			return 0
		}
	}
	side := "windows"
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--lado" && args[i+1] == "wsl" {
			side = "wsl"
		}
	}
	data := ponteDataDir()
	host := hostIDIn(data)
	if host == "" {
		return 0
	}
	dir := filepath.Join(data, "agent-sessions")
	_ = os.MkdirAll(dir, 0o755)
	file := agentRecordFile(dir, host, pane)
	loose := filepath.Join(dir, strings.TrimSuffix(filepath.Base(agentRecordFile(dir, host, 0)), "-0.json")+"-s-"+input.SessionID+".json")
	if mode == hookBackground && pane >= 0 {
		// `claude --bg` herda o WEZTERM_PANE de quem o abriu, mas não roda nesse
		// terminal: não toma o lugar da conversa aberta ali.
		cur, ok := readAgentRecord(file)
		_, err := os.Stat(loose)
		if err == nil || (ok && cur.Ended == 0 && cur.SessionID != input.SessionID) {
			pane = -1
		}
	}
	if pane < 0 {
		file = loose
	}
	now := time.Now().Unix()
	rec := agentRecord{Agent: "claude", SessionID: input.SessionID, Pane: pane, Host: host, Cwd: input.Cwd, Side: side, Profile: claudeProfileOf(input.Transcript), At: now}
	switch input.Source {
	case "startup", "resume", "clear", "compact":
		rec.Source = input.Source
	}
	if input.Event == "SessionEnd" {
		// Sessão aberta antes de o hook existir também conta: a pessoa sai do
		// Claude e a sessão fica anotada (encerrada) para retomar depois.
		var old agentRecord
		raw, err := os.ReadFile(file)
		haveOld := err == nil && json.Unmarshal(raw, &old) == nil
		if haveOld && old.SessionID == input.SessionID {
			rec = old
		} else if pane >= 0 {
			// O Claude de um host que acabou de sair termina depois de o host novo
			// gravar o host.pid: o SessionEnd dele chegava com o host NOVO e marcava
			// o terminal de mesmo número do host novo com uma sessão que nunca rodou
			// nele (2026-12-03: o #33 WSL ficou com a sessão do #33 Windows antigo).
			// Fecha o registro do host antigo e não mexe no host novo.
			if agentEndElsewhere(dir, host, pane, input.SessionID, now) {
				return 0
			}
			if haveOld && old.Ended == 0 {
				return 0 // o terminal tem outra sessão aberta: não a troca por uma encerrada
			}
		}
		rec.Ended = now
	}
	if out, err := json.Marshal(rec); err == nil {
		_ = writeAtomic(file, out)
	}
	return 0
}

func readAgentRecord(file string) (agentRecord, bool) {
	var r agentRecord
	raw, err := os.ReadFile(file)
	ok := err == nil && len(raw) <= 16<<10 && json.Unmarshal(raw, &r) == nil && agentSessionIDRe.MatchString(r.SessionID)
	return r, ok
}

// agentEndElsewhere: há um registro aberto desta sessão neste terminal em outro
// host? Marca-o encerrado e diz que sim.
func agentEndElsewhere(dir, host string, pane int, sid string, now int64) bool {
	files, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("*-%d.json", pane)))
	found := false
	for _, f := range files {
		raw, err := os.ReadFile(f)
		var r agentRecord
		if err != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &r) != nil {
			continue
		}
		if r.Host == host || r.Pane != pane || r.SessionID != sid {
			continue
		}
		found = true
		if r.Ended == 0 {
			r.Ended = now
			if out, err := json.Marshal(r); err == nil {
				_ = writeAtomic(f, out)
			}
		}
	}
	return found
}

// --- leitura no Studio ----------------------------------------------------

var agentRecCache struct {
	mu   sync.Mutex
	at   time.Time
	host string
	recs []agentRecord
}

// agentRecordsFor: as sessões gravadas para os terminais do host `host`
// (lido no máximo a cada 3 s; a lista chega a cada 2 s). Arquivos de hosts
// antigos com mais de 14 dias são apagados.
func agentRecordsFor(dir, host string) []agentRecord {
	agentRecCache.mu.Lock()
	defer agentRecCache.mu.Unlock()
	if agentRecCache.host == host && time.Since(agentRecCache.at) < 3*time.Second && agentRecCache.recs != nil {
		return agentRecCache.recs
	}
	var out []agentRecord
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.IsDir() || st.Size() > 16<<10 {
			continue
		}
		raw, err := os.ReadFile(f)
		var r agentRecord
		if err != nil || json.Unmarshal(raw, &r) != nil {
			continue
		}
		if r.Host != host {
			if time.Since(st.ModTime()) > 14*24*time.Hour {
				_ = os.Remove(f)
			}
			continue
		}
		if agentSessionIDRe.MatchString(r.SessionID) {
			out = append(out, r)
		}
	}
	if out == nil {
		out = []agentRecord{}
	}
	agentRecCache.at, agentRecCache.host, agentRecCache.recs = time.Now(), host, out
	return out
}

// sameCwd: pastas iguais sem ligar para maiúsculas, barras e barra no fim.
func sameCwd(a, b string) bool {
	n := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), `\`, "/")
		return strings.ToLower(strings.TrimRight(s, "/"))
	}
	return a != "" && b != "" && n(a) == n(b)
}

// attachAgentSessions põe na receita a sessão de cada terminal.
//
// Registro com terminal: vai para esse terminal. Registro só com a pasta: vai
// para o terminal do mesmo lado (WSL ou Windows) nessa pasta, se for o único
// terminal ali sem sessão; com mais de um registro na pasta, o mais recente.
func attachAgentSessions(specs []paneSpec, recs []agentRecord) []paneSpec {
	set := func(i int, r agentRecord) {
		specs[i].Resume = &resumeSpec{Agent: r.Agent, SessionID: r.SessionID, Ended: r.Ended != 0, At: r.At, Cwd: r.Cwd}
		// O shell só avisa a pasta no prompt: com `cd pasta && claude --resume`
		// numa linha, ou com o terminal aberto em "/" antes do disco montar, a
		// receita ficava com "/" e o terminal voltava fora da pasta do agente
		// (2026-11-29). A pasta que a sessão do agente registrou vale mais.
		if specs[i].Kind == "wsl" && r.Side == "wsl" && r.Cwd != "" && strings.HasPrefix(r.Cwd, "/") {
			if c := strings.TrimRight(specs[i].Cwd, "/"); c == "" || c == "~" {
				specs[i].Cwd = r.Cwd
			}
		}
	}
	byPane := map[int]agentRecord{}
	var loose []agentRecord
	for _, r := range recs {
		if r.Pane >= 0 {
			if old, ok := byPane[r.Pane]; !ok || r.At >= old.At {
				byPane[r.Pane] = r
			}
		} else {
			loose = append(loose, r)
		}
	}
	for i := range specs {
		if r, ok := byPane[specs[i].PaneID]; ok {
			set(i, r)
		}
	}
	sort.SliceStable(loose, func(i, j int) bool { return loose[i].At > loose[j].At })
	used := map[string]bool{}
	for _, r := range loose {
		key := r.Side + "|" + strings.ToLower(r.Cwd)
		if used[key] {
			continue // a pasta já recebeu a sessão mais recente
		}
		match := -1
		for i := range specs {
			wsl := specs[i].Kind == "wsl"
			if (r.Side == "wsl") != wsl || specs[i].Tool != nil || !sameCwd(specs[i].Cwd, r.Cwd) {
				continue
			}
			if match >= 0 {
				match = -2 // dois terminais na mesma pasta: não dá para saber qual
				break
			}
			match = i
		}
		used[key] = true
		if match >= 0 && specs[match].Resume == nil {
			set(match, r)
		}
	}
	return specs
}

// resumeSpec: a sessão do agente que rodava no terminal (na receita).
type resumeSpec struct {
	Agent     string `json:"agent"`
	SessionID string `json:"session_id"`
	Ended     bool   `json:"ended,omitempty"` // a pessoa tinha saído do Claude
	At        int64  `json:"at,omitempty"`
	// Cwd: a pasta onde a sessão começou (registro do hook). `claude --resume`
	// procura a conversa pela pasta do projeto: retomar noutra pasta dá "No
	// conversation found".
	Cwd string `json:"cwd,omitempty"`
}

// --- configuração ---------------------------------------------------------

// AgentResumeSettings: Configurações > Retomar sessões.
type AgentResumeSettings struct {
	// ask (padrão): a faixa oferece "Retomar"; auto: retoma sozinho as sessões
	// que estavam abertas; off: não oferece.
	Mode string `json:"mode,omitempty"`
	// Comando digitado no terminal; {id} vira o id da sessão.
	Command string `json:"command,omitempty"`
	// WSLAuto: quando o WSL cai com o host no ar, reabre sozinho os terminais
	// WSL (restore_wsl_lost.go); senão pergunta na faixa.
	WSLAuto bool `json:"wsl_auto,omitempty"`
	// BigSessionMB: acima disso o .jsonl da sessão do Claude deixa o
	// indicador do terminal amarelo e oferece "Nova sessão com handoff"
	// (session_handoff.go). 0 = padrão (200).
	BigSessionMB int `json:"big_session_mb,omitempty"`
	// AccountCopy: ao retomar, aceitar copiar a conversa para a conta logada
	// (account_copy.go). Desligado por padrão.
	AccountCopy bool `json:"account_copy,omitempty"`
	// AccountKeep: na tela "Continue this session as…", continuar e não perguntar mais, em
	// qualquer terminal com Claude (account_move.go). Desligado por padrão.
	AccountKeep bool `json:"account_keep,omitempty"`
}

const defaultResumeCommand = "claude --resume {id}"

func (a AgentResumeSettings) normalized() AgentResumeSettings {
	switch a.Mode {
	case "ask", "auto", "off":
	default:
		a.Mode = "ask"
	}
	if strings.TrimSpace(a.Command) == "" {
		a.Command = defaultResumeCommand
	}
	switch {
	case a.BigSessionMB <= 0:
		a.BigSessionMB = defaultBigSessionMB
	case a.BigSessionMB < 10:
		a.BigSessionMB = 10
	case a.BigSessionMB > 100000:
		a.BigSessionMB = 100000
	}
	return a
}

func validResumeCommand(c string) error {
	c = strings.TrimSpace(c)
	switch {
	case c == "":
		return nil
	case len(c) > 200:
		return errors.New("comando grande demais (até 200 caracteres)")
	case strings.ContainsAny(c, "\r\n\x00"):
		return errors.New("o comando tem que ser uma linha só")
	case !strings.Contains(c, "{id}"):
		return errors.New("o comando precisa ter {id} no lugar do id da sessão")
	}
	return nil
}

// resumeCommandFor: o texto digitado no terminal (sem o Enter).
func resumeCommandFor(tmpl, sid string) (string, error) {
	if !agentSessionIDRe.MatchString(sid) {
		return "", errors.New("id de sessão inválido")
	}
	if tmpl = strings.TrimSpace(tmpl); tmpl == "" {
		tmpl = defaultResumeCommand
	}
	return strings.ReplaceAll(tmpl, "{id}", sid), nil
}

func (st *settingsStore) agentResume() AgentResumeSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.AgentResume == nil {
		return AgentResumeSettings{}.normalized()
	}
	return st.s.AgentResume.normalized()
}

func (st *settingsStore) setAgentResume(a AgentResumeSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	a = a.normalized()
	st.s.AgentResume = &a
	return st.saveLocked()
}

// --- ofertas depois da restauração ---------------------------------------

// resumeOffer: um terminal recriado que tinha uma sessão do agente.
type resumeOffer struct {
	PaneID    int    `json:"pane_id"` // id NOVO
	OldPane   int    `json:"old_pane"`
	Title     string `json:"title,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	Agent     string `json:"agent"`
	SessionID string `json:"session_id"`
	Ended     bool   `json:"ended,omitempty"`
	// HistoryMB: tamanho do histórico da sessão quando passa do limite; o
	// Studio não a retoma sozinho (retomar lê o histórico inteiro na memória).
	HistoryMB int `json:"history_mb,omitempty"`
	// SessionCwd: a pasta onde a sessão começou; Kind: o shell do terminal
	// (wsl, powershell, pwsh, cmd, gitbash). Com os dois, o comando entra na
	// pasta antes de retomar.
	SessionCwd string `json:"session_cwd,omitempty"`
	Kind       string `json:"kind,omitempty"`
	// NoHistory: a sessão não tem conversa gravada (sem .jsonl); fica na faixa só
	// para a pessoa saber, sem botão de retomar.
	NoHistory bool `json:"no_history,omitempty"`
	// Reason: por que ficou na faixa em vez de ser retomada sozinha (encerrada,
	// grande, sem_conversa, incerta, grupo, ...).
	Reason string `json:"reason,omitempty"`
	// Profile: o perfil em que a conversa foi achada ("Abrir grupo"), para quando a leitura das
	// distros ligadas ainda não viu a que acabou de subir.
	Profile string `json:"profile,omitempty"`
}

// resumable: dá para retomar sem pedir confirmação (nem "Retomar todas" passa
// por cima do limite de histórico).
func (o resumeOffer) resumable() bool { return !o.NoHistory && o.HistoryMB == 0 }

// resumeBigHistory: acima disso a sessão não é retomada sozinha. Em
// 2026-11-29 retomar uma sessão com histórico de 1,3 GB esgotou a memória do
// Windows (80 GB com o arquivo de paginação) e travou o PC.
const resumeBigHistory = 300 << 20

// sessionHistoryStat: o .jsonl da sessão do Claude (Windows e WSL): tamanho e
// se existe. O Claude Code só grava o arquivo depois da primeira mensagem: uma
// sessão aberta e fechada sem conversa não tem arquivo e `claude --resume` dela
// responde "No conversation found with session ID" (2026-11-30).
var sessionHistoryStat = func(sessionID string) (int64, bool) {
	if p := findSessionFile(globFiles, windowsHomeDir(), listWSLDistros(), "", sessionID); p != "" {
		if st, err := os.Stat(p); err == nil {
			return st.Size(), true
		}
	}
	return 0, false
}

// sessionHistoryGlobs: onde o .jsonl da sessão pode estar no perfil padrão (os outros
// perfis: findSessionFile, claude_profiles.go). Até 2026-12-01 o caminho do
// WSL começava com uma barra invertida só (faltava a segunda do caminho de rede), não
// achava nada, e toda sessão do WSL era descartada como "sem conversa gravada" (e a de
// histórico gigante não era barrada).
func sessionHistoryGlobs(home string, distros []string, sessionID string) []string {
	var globs []string
	if home != "" {
		globs = append(globs, filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl"))
	}
	for _, d := range distros {
		if !safeDistroName(d) {
			continue
		}
		for _, root := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
			globs = append(globs, root+d+`\home\*\.claude\projects\*\`+sessionID+".jsonl",
				root+d+`\root\.claude\projects\*\`+sessionID+".jsonl")
		}
	}
	return globs
}

// resumeCdPrefix: entrar na pasta onde a sessão começou antes de retomar,
// quando ela é outra que a do terminal. "" quando não precisa ou não dá para
// escrever com segurança (aspas na pasta, lado trocado, shell desconhecido).
func resumeCdPrefix(kind, sessionCwd, paneCwd string) string {
	c := strings.TrimSpace(sessionCwd)
	if c == "" || sameCwd(c, paneCwd) || strings.ContainsAny(c, "'\"`$\r\n%!") {
		return ""
	}
	linux := strings.HasPrefix(c, "/")
	win := len(c) >= 3 && c[1] == ':' && (c[2] == '\\' || c[2] == '/')
	switch kind {
	case "wsl":
		if linux {
			return "cd '" + c + "' && "
		}
	case "gitbash":
		if win {
			return "cd '" + strings.ReplaceAll(c, `\`, "/") + "' && "
		}
	case "powershell", "pwsh":
		if win {
			return "Set-Location -LiteralPath '" + c + "'; "
		}
	case "cmd":
		if win {
			return `cd /d "` + c + `" && `
		}
	}
	return ""
}

// sessionStartCwd: a pasta onde a sessão começou, pelo .jsonl da sessão (o
// campo "cwd" das primeiras linhas), quando o registro do hook não a tem.
var sessionStartCwd = func(sessionID string) string {
	if !agentSessionIDRe.MatchString(sessionID) {
		return ""
	}
	if p := findSessionFile(globFiles, windowsHomeDir(), listWSLDistros(), "", sessionID); p != "" {
		return jsonlFirstCwd(p)
	}
	return ""
}

// jsonlFirstCwd: o primeiro "cwd" nos primeiros 256 KB do .jsonl.
func jsonlFirstCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 256<<10))
	for _, line := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"cwd"`)) {
			continue
		}
		var v struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(line, &v) == nil && strings.TrimSpace(v.Cwd) != "" {
			return v.Cwd
		}
	}
	return ""
}

// classifyOffers: a mesma regra para a restauração e para a pausa combinada.
// Sessão sem conversa gravada (sem .jsonl) não é retomada (e não é trocada por
// outra sessão da mesma pasta: fica na faixa com o motivo); histórico acima de
// resumeBigHistory não é retomado sozinho.
func classifyOffers(offers []resumeOffer, stat func(string) (int64, bool), logf func(string)) []resumeOffer {
	out := make([]resumeOffer, 0, len(offers))
	for _, o := range offers {
		n, ok := stat(o.SessionID)
		switch {
		case !ok:
			o.NoHistory = true
			o.Reason = "sem_conversa"
			logf(fmt.Sprintf("retomar: sessão %s sem conversa gravada; não retomada (terminal #%d)", o.SessionID, o.PaneID))
		case n > resumeBigHistory:
			o.HistoryMB = int(n >> 20)
			o.Reason = "grande"
			logf(fmt.Sprintf("retomar: sessão %s não retomada sozinha (histórico de %d MB); fica como oferta", o.SessionID, o.HistoryMB))
		case o.Ended:
			o.Reason = "encerrada"
		}
		out = append(out, o)
	}
	return out
}

// resumeOffers monta as ofertas a partir da receita e do mapa velho -> novo.
func resumeOffers(specs []paneSpec, m map[int]int) []resumeOffer {
	var out []resumeOffer
	for _, s := range specs {
		if s.Resume == nil || !agentSessionIDRe.MatchString(s.Resume.SessionID) {
			continue
		}
		nid, ok := m[s.PaneID]
		if !ok {
			continue
		}
		sc := s.Resume.Cwd
		if sc == "" {
			sc = sessionStartCwd(s.Resume.SessionID)
		}
		out = append(out, resumeOffer{PaneID: nid, OldPane: s.PaneID, Title: s.Title, Cwd: s.Cwd, Agent: s.Resume.Agent, SessionID: s.Resume.SessionID, Ended: s.Resume.Ended,
			SessionCwd: sc, Kind: s.Kind})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PaneID < out[j].PaneID })
	return out
}

// setResumeOffers guarda (retomadas.json) e espalha as ofertas.
func (h *hub) setResumeOffers(offers []resumeOffer) {
	if h.resumeQ != nil {
		h.resumeQ.SetOffers(settings.hostID(), offers)
	}
	h.publishResumeOffers(offers)
}

// publishResumeOffers espalha as ofertas ({"ev":"agent_resume"}).
func (h *hub) publishResumeOffers(offers []resumeOffer) {
	if offers == nil {
		offers = []resumeOffer{}
	}
	b, err := json.Marshal(map[string]any{"ev": "agent_resume", "offers": offers})
	if err != nil {
		return
	}
	h.mu.Lock()
	h.resumeList = offers
	h.resumeMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// takeResumeOffers tira da faixa as ofertas pedidas. Para retomar (run), "todas"
// não leva as de histórico grande, as sem conversa gravada nem as incertas: a
// grande só com o pedido explícito daquele terminal (force), a incerta só pelo
// botão dela, e a sem conversa nunca.
func (h *hub) takeResumeOffers(ids []int, all, run, force bool) []resumeOffer {
	h.resumeTakeMu.Lock()
	defer h.resumeTakeMu.Unlock()
	h.mu.Lock()
	want := map[int]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var take, keep []resumeOffer
	for _, o := range h.resumeList {
		pick := all || want[o.PaneID]
		// "incerta" (o Studio fechou enquanto digitava): só pelo botão daquele terminal
		if pick && run && (o.NoHistory || (o.HistoryMB > 0 && (all || !force)) || (all && o.Reason == rqUnsure)) {
			pick = false
		}
		if pick {
			take = append(take, o)
		} else {
			keep = append(keep, o)
		}
	}
	h.mu.Unlock()
	h.setResumeOffers(keep)
	return take
}

// startResumeQueue: digita `run` (em lotes) e põe `band` na faixa, pela fila
// durável quando há uma (Studio com supervisor).
func (h *hub) startResumeQueue(source string, run, band []resumeOffer, batch int, gap, first time.Duration) {
	if h.resumeQ != nil {
		h.resumeQ.Start(source, settings.hostID(), run, band, batch, gap, first)
		return
	}
	h.setResumeOffers(band)
	tmpl := settings.agentResume().Command
	go func() {
		time.Sleep(first)
		for i, o := range run {
			if batch > 0 && i > 0 && i%batch == 0 {
				time.Sleep(gap)
			}
			err := h.resumeIn(o, tmpl)
			if h.pausa != nil {
				st := rqDone
				if err != nil {
					st = rqFailed
				}
				h.pausa.ResumeResult(o.SessionID, st)
			}
		}
	}()
}

// resumeIn digita o comando de retomar no terminal e depois o Enter (separado,
// para o shell não tomar o Enter como parte de uma colagem).
func (h *hub) resumeIn(o resumeOffer, tmpl string) (err error) {
	defer func() {
		if err != nil {
			eventsLog.note("studio", "RESTAURA sessao pane=%d agente=%s resultado=falhou motivo=%s", o.PaneID, o.Agent, redactText(err.Error()))
			return
		}
		eventsLog.note("studio", "RESTAURA sessao pane=%d agente=%s resultado=retomada era=%d", o.PaneID, o.Agent, o.OldPane)
	}()
	if h.bridge == nil {
		return errBridgeDown
	}
	cmd, err := resumeCommandFor(tmpl, o.SessionID)
	if err != nil {
		return err
	}
	if o.Agent == "claude" {
		profile := resumeProfile(o.Kind, o.SessionID)
		if profile == "" {
			profile = o.Profile
		}
		cmd = withClaudeProfile(withSessionName(cmd, o.Kind, o.SessionID), o.Kind, profile)
	}
	cmd = resumeCdPrefix(o.Kind, o.SessionCwd, o.Cwd) + cmd
	// o último passo antes de digitar: a mesma conversa nunca vai para dois terminais
	if !h.claims.Typing(o.SessionID, o.PaneID) {
		return errSessionClaimed
	}
	defer func() {
		if err != nil {
			h.claims.Drop(o.SessionID, o.PaneID)
		}
	}()
	if err := h.bridge.write(map[string]any{"op": "send", "pane_id": o.PaneID, "data": cmd}); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	if err := h.bridge.write(map[string]any{"op": "send", "pane_id": o.PaneID, "data": "\r"}); err != nil {
		return err
	}
	stormQuiet.touch(time.Now())
	lifeLog(fmt.Sprintf("retomar: sessão %s do %s no terminal #%d (era #%d)", o.SessionID, o.Agent, o.PaneID, o.OldPane))
	h.watchAccountCopy(o.PaneID, "retomar", o.SessionID)
	return nil
}

// afterRestoreResume: chamado no fim da restauração.
// file.Retomar: o comando `restaurar --retomar` pediu para retomar sozinho, mesmo com
// "Retomar sessões" em perguntar ou desligado.
func (h *hub) afterRestoreResume(file specsFile, m map[int]int) {
	specs := file.Specs
	h.noteGroupTerminals(specs, m)
	cfg := settings.agentResume()
	if file.Retomar {
		cfg.Mode = "auto"
	}
	// pausa combinada em andamento: ela retoma (em lotes) as sessões dos agentes que
	// pausou, mesmo com "Não oferecer"; o resto segue a regra de sempre
	pausing := h.pausa != nil && h.pausa.resumingNow()
	if cfg.Mode == "off" && !pausing {
		return
	}
	offers := h.dropGroupOffers(classifyOffers(resumeOffers(specs, m), sessionHistoryStat, lifeLog))
	if pausing && h.pausa.TakeOffers(offers) {
		return
	}
	if cfg.Mode == "off" || len(offers) == 0 {
		return
	}
	source, held := rqAuto, groupHeld
	if file.Asked || file.Retomar {
		source, held = rqAsked, nil
	}
	run, rest := splitAutoResume(offers, cfg.Mode == "auto", held)
	// o shell novo ainda está subindo (perfil do PowerShell, WSL): 3 s antes do primeiro
	h.startResumeQueue(source, run, rest, 0, 0, 3*time.Second)
}

// splitAutoResume: com "retomar sozinho", as abertas, com conversa gravada e
// dentro do limite vão para a fila; o resto fica na faixa. held (nil = ninguém): quem está
// num grupo espera "Abrir grupo" (agent_groups_hold.go).
func splitAutoResume(offers []resumeOffer, auto bool, held func(resumeOffer) (resumeOffer, bool)) (run, rest []resumeOffer) {
	for _, o := range offers {
		if !auto || o.Ended || !o.resumable() {
			rest = append(rest, o)
			continue
		}
		if held != nil {
			if x, ok := held(o); ok {
				x.Reason = rqGroup
				rest = append(rest, x)
				continue
			}
		}
		run = append(run, o)
	}
	return run, rest
}

// --- API -----------------------------------------------------------------

// serveAgentResume:
//
//	GET  /api/agent-resume                  -> {settings, offers, tool, resume_big_mb}
//	POST /api/agent-resume/settings {mode, command}
//	POST /api/agent-resume/run      {pane_ids, all}   (retoma)
//	POST /api/agent-resume/dismiss  {pane_ids, all}   (esquece a oferta)
//	POST /api/agent-resume/setup    {target, distro, action: add|remove|check}
func (s *server) serveAgentResume(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/agent-resume")
	if path == "" || path == "/" {
		s.hub.mu.Lock()
		offers := append([]resumeOffer{}, s.hub.resumeList...)
		s.hub.mu.Unlock()
		distros := listWSLDistros()
		if distros == nil {
			distros = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings.agentResume(), "offers": offers, "tool": ponteToolPath(), "default_command": defaultResumeCommand, "distros": distros, "resume_big_mb": resumeBigHistory >> 20})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	switch path {
	case "/settings":
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
		var body AgentResumeSettings
		if err != nil || json.Unmarshal(raw, &body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		// página antiga (sem o campo no pedido) não desliga a opção
		var has struct {
			AccountCopy *bool `json:"account_copy"`
			AccountKeep *bool `json:"account_keep"`
		}
		if json.Unmarshal(raw, &has) == nil {
			if has.AccountCopy == nil {
				body.AccountCopy = settings.agentResume().AccountCopy
			}
			if has.AccountKeep == nil {
				body.AccountKeep = settings.agentResume().AccountKeep
			}
		}
		if err := validResumeCommand(body.Command); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := settings.setAgentResume(body); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings.agentResume()})
	case "/run", "/dismiss":
		var body struct {
			PaneIDs []int `json:"pane_ids"`
			All     bool  `json:"all"`
			// Force: retomar mesmo com o histórico acima do limite (só por terminal)
			Force bool `json:"force"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		taken := s.hub.takeResumeOffers(body.PaneIDs, body.All, path == "/run", body.Force)
		if path == "/run" {
			tmpl := settings.agentResume().Command
			for _, o := range taken {
				if why := s.hub.resumeBlocked(o); why != "" {
					eventsLog.note("studio", "RETOMAR pulada pane=%d era=%d motivo=%s origem=faixa", o.PaneID, o.OldPane, why)
					continue
				}
				if err := s.hub.resumeIn(o, tmpl); errors.Is(err, errSessionClaimed) {
					continue // outro clique já a está retomando
				} else if err != nil {
					writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
					return
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(taken)})
	case "/setup":
		var body struct {
			Target string `json:"target"`
			Distro string `json:"distro"`
			Action string `json:"action"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		on, out, err := agentHookSetup(r, body.Target, body.Distro, body.Action)
		resp := map[string]any{"ok": on, "output": out}
		if err != nil {
			resp["error"] = err.Error()
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		http.NotFound(w, r)
	}
}

// --- hook no settings.json do Claude ---------------------------------------

const agentHookMarker = "agent-hook"

var agentHookEvents = []string{"SessionStart", "SessionEnd"}

func agentHookCommand(tool string, wsl bool) string {
	if wsl {
		return shSingleQuote(windowsPathToWSLMount(tool)) + " " + agentHookMarker + " --lado wsl " + hookModeArg
	}
	return `"` + strings.ReplaceAll(tool, `\`, "/") + `" ` + agentHookMarker
}

func agentHookIsOurs(h any) bool {
	m, ok := h.(map[string]any)
	if !ok {
		return false
	}
	cmd, _ := m["command"].(string)
	return strings.Contains(cmd, " "+agentHookMarker) && strings.Contains(strings.ToLower(cmd), "bethstudio-tool")
}

func agentHookSetup(r *http.Request, target, distro, action string) (bool, string, error) {
	switch action {
	case "add", "remove", "check":
	default:
		return false, "", errors.New("ação inválida")
	}
	tool := ponteToolPath()
	if tool == "" && action == "add" {
		return false, "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
	}
	path, err := ponteHookSettingsPath(r.Context(), target, distro)
	if err != nil {
		return false, "", err
	}
	spec := claudeHookSpec{
		events: agentHookEvents,
		isOurs: agentHookIsOurs,
		entry: func() map[string]any {
			return map[string]any{"type": "command", "command": agentHookCommand(tool, target == "wsl"), "timeout": 10}
		},
	}
	on, msg, err := claudeHookApply(path, action, spec)
	if err != nil {
		return false, "", err
	}
	if action == "check" {
		if on {
			msg = "Ligado neste lado."
		} else {
			msg = "Desligado neste lado."
		}
	}
	return on, msg + "\n(" + path + ")", nil
}
