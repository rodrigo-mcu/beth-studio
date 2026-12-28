package main

// hibernate.go — "Hibernar agentes parados": um Claude Code que terminou o turno,
// que ninguém está vendo e que ficou parado N minutos sai (`/exit`) para liberar
// memória e processos; o terminal continua, com o shell. Quando o terminal volta à
// tela (ou chega mensagem para a sessão pela fila ou pela ponte), o Studio digita
// `claude --resume <sessão>` com as opções originais.
//
// Opcional, desligado por padrão. Desenho:
// docs/superpowers/specs/2026-12-09-hibernar-agentes-design.md.
//
// Este arquivo é só a regra e a máquina de estados, sem Win32 nem bridge: tudo entra
// por hibDeps (hibernate_wire.go monta as de verdade; os testes trocam). Na dúvida,
// não hiberna.
//
// Privacidade: o log recebe só números de terminal, estados e o começo do id da
// sessão (como o "Retomar"); nunca tela, conversa nem comando.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	hibMinMinutes   = 5
	hibMaxMinutes   = 24 * 60
	hibDefMinutes   = 30
	hibPerMinute    = 2                // hibernações por minuto, no máximo
	hibExitWait     = 60 * time.Second // o agente tem isto para voltar ao shell
	hibWakeWait     = 90 * time.Second // e isto para aparecer de novo no terminal
	hibWakeSettle   = 4 * time.Second  // depois de aparecer, a caixa de entrada sobe
	hibReportFresh  = 6 * time.Second  // relatório da janela mais velho que isto não vale
	hibProcFresh    = 50 * time.Second // leitura de processos mais velha que isto não vale
	hibStartupGrace = 90               // s: filho que nasceu até isto depois do agente é MCP
	hibRecheck      = 60 * time.Second // conferência cara (transcrito) no máximo uma vez por isto
	hibBigHistory   = resumeBigHistory
	hibViewTicks    = 2 // verificações seguidas à vista antes de acordar
)

// Estados de um terminal.
const (
	hibStExiting    = "saindo"       // /exit digitado, esperando voltar ao shell
	hibStHibernated = "hibernado"    // agente fora, shell no terminal
	hibStWaking     = "voltando"     // comando de retomar digitado
	hibStFailExit   = "nao_hibernou" // não voltou ao shell: o agente continua
	hibStFailWake   = "nao_voltou"   // a retomada falhou: o terminal ficou no shell
)

// HibernateSettings: Configurações > Sessões e processos > Hibernar agentes parados.
type HibernateSettings struct {
	On      bool `json:"on,omitempty"`
	Minutes int  `json:"minutes,omitempty"`
	// NoClaude: com a opção ligada, o Claude hiberna (padrão); isto desliga só ele.
	NoClaude bool `json:"no_claude,omitempty"`
}

func (s HibernateSettings) normalized() HibernateSettings {
	if s.Minutes < hibMinMinutes || s.Minutes > hibMaxMinutes {
		s.Minutes = hibDefMinutes
	}
	return s
}

func (st *settingsStore) hibernate() HibernateSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.Hibernate == nil {
		return HibernateSettings{}.normalized()
	}
	return st.s.Hibernate.normalized()
}

func (st *settingsStore) setHibernate(h HibernateSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	h = h.normalized()
	st.s.Hibernate = &h
	return st.saveLocked()
}

// ---------------------------------------------------------------------------
// processos
// ---------------------------------------------------------------------------

// hibProc: o agente de um terminal pela leitura de processos.
type hibProc struct {
	Agent    string // "claude", "codex"...
	Count    int    // agentes no terminal (mais de um = dúvida)
	PID      int
	Start    int64
	Cmd      string
	Session  string   // Windows: a sessão que o próprio Claude registrou para o processo
	ParentOK bool     // o pai é um shell interativo: sair do agente volta ao shell
	Busy     bool     // filhos ativos (comando, subagente, servidor)
	BusyKids []string // nomes de processo dos filhos ativos (só para o diagnóstico)
	Side     string   // windows | wsl
}

var hibBenignNames = map[string]bool{"conhost": true, "openconsole": true}

func hibIsShell(name string) bool { return apShells[name] || name == "cmd" }

func hibBenign(n apNode) bool {
	return hibBenignNames[n.Name] || strings.HasPrefix(n.Name, "bethstudio")
}

// hibProcFacts: terminal -> agente, com os filhos e o pai conferidos.
// cmdOf devolve a linha de comando de um processo quando o nó não a tem (Windows: o
// pai do agente); nil = só a do nó.
func hibProcFacts(nodes []apNode, side string, cmdOf func(pid int) string) map[int]hibProc {
	byPID := map[int]apNode{}
	kids := map[int][]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	for _, n := range nodes {
		if p, ok := byPID[n.PPID]; ok && n.PPID != n.PID && p.Start <= n.Start+2 {
			kids[n.PPID] = append(kids[n.PPID], n)
		}
	}
	byPane := map[int][]apNode{}
	for _, n := range nodes {
		if agentOfNode(n) != "" && n.HasPane {
			byPane[n.Pane] = append(byPane[n.Pane], n)
		}
	}
	out := map[int]hibProc{}
	for pane, list := range byPane {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Start < list[j].Start })
		n := list[0]
		parent, hasParent := byPID[n.PPID]
		pcmd := parent.Cmd
		if pcmd == "" && cmdOf != nil && hasParent {
			pcmd = cmdOf(parent.PID)
		}
		busy := hibBusyKids(n, kids)
		out[pane] = hibProc{Agent: agentOfNode(n), Count: len(list), PID: n.PID, Start: n.Start, Cmd: n.Cmd, Session: n.Session, Side: side,
			ParentOK: hasParent && parent.Start <= n.Start+2 && hibShellKeeps(parent.Name, pcmd),
			Busy:     len(busy) > 0, BusyKids: busy}
	}
	return out
}

// hibBusyKids: os filhos ativos do agente (só os nomes de processo, para o resumo do
// diagnóstico); vazio = parado. Veja o desenho (item 7).
func hibBusyKids(agent apNode, kids map[int][]apNode) []string {
	var out []string
	for _, c := range kids[agent.PID] {
		busy := false
		switch {
		case hibBenign(c):
		case agentOfNode(c) != "":
			busy = true
		case apShells[c.Name]:
			busy = !hibOnlyStudioHook(c, kids, 0)
		case c.Name == "cmd":
			// cmd /c npx ... : servidor MCP aberto com o agente; depois disso, dúvida
			busy = c.Start > agent.Start+hibStartupGrace && !hibOnlyStudioHook(c, kids, 0)
		default:
			busy = c.Start > agent.Start+hibStartupGrace
		}
		if busy {
			out = append(out, c.Name)
		}
	}
	return out
}

// hibOnlyStudioHook: o shell só embrulha um gancho do Studio (ponte-hook,
// agent-hook): todos os descendentes são shells, conhost ou bethstudio-*, e há pelo
// menos um bethstudio-*. Shell sozinho (laço, builtin) é atividade.
func hibOnlyStudioHook(sh apNode, kids map[int][]apNode, depth int) bool {
	if depth > 8 {
		return false
	}
	found := false
	for _, c := range kids[sh.PID] {
		switch {
		case strings.HasPrefix(c.Name, "bethstudio"):
			found = true
		case hibBenignNames[c.Name]:
		case hibIsShell(c.Name):
			if !hibOnlyStudioHook(c, kids, depth+1) {
				return false
			}
			found = true
		default:
			return false
		}
	}
	return found
}

// hibShellKeeps: sair do agente devolve este shell à pessoa (e não fecha o terminal)?
func hibShellKeeps(name, cmd string) bool {
	if !hibIsShell(name) {
		return false
	}
	toks := hibSplitArgs(cmd)
	if len(toks) == 0 {
		return false // sem a linha de comando: dúvida
	}
	args := toks[1:]
	switch name {
	case "pwsh", "powershell":
		noExit, runs := false, false
		for _, a := range args {
			switch strings.ToLower(a) {
			case "-noexit":
				noExit = true
			case "-c", "-command", "-f", "-file", "-e", "-ec", "-encodedcommand", "-commandwithargs", "-cwa":
				runs = true
			}
		}
		return noExit || !runs
	case "cmd":
		for _, a := range args {
			l := strings.ToLower(a)
			if strings.HasPrefix(l, "/c") {
				return false
			}
			if strings.HasPrefix(l, "/k") {
				return true
			}
		}
		return true
	default: // bash, sh, zsh, dash, fish
		for _, a := range args {
			switch {
			case strings.HasPrefix(a, "--"):
			case strings.HasPrefix(a, "-"):
				if strings.Contains(a[1:], "c") {
					return false
				}
			default:
				return false // script: quando ele termina, o shell sai
			}
		}
		return true
	}
}

// hibSplitArgs: separa a linha de comando (aspas duplas do Windows; o ps do Linux não
// tem aspas).
func hibSplitArgs(s string) []string {
	var out []string
	var b strings.Builder
	inQ, have := false, false
	for _, r := range s {
		switch {
		case r == '"':
			inQ = !inQ
			have = true
		case (r == ' ' || r == '\t') && !inQ:
			if have {
				out = append(out, b.String())
				b.Reset()
				have = false
			}
		default:
			b.WriteRune(r)
			have = true
		}
	}
	if have {
		out = append(out, b.String())
	}
	return out
}

// ---------------------------------------------------------------------------
// linha de comando do Claude
// ---------------------------------------------------------------------------

var (
	hibFlagPlain = map[string]bool{
		"--dangerously-skip-permissions": true, "--allow-dangerously-skip-permissions": true,
		"--verbose": true, "--ide": true, "--chrome": true, "--no-chrome": true, "--strict-mcp-config": true,
	}
	hibFlagValue = map[string]bool{
		"--model": true, "--permission-mode": true, "--fallback-model": true, "--add-dir": true,
		"--mcp-config": true, "--settings": true, "--agent": true, "--setting-sources": true,
	}
	hibFlagDrop      = map[string]bool{"--continue": true, "-c": true, "--fork-session": true}
	hibFlagDropValue = map[string]bool{"--session-id": true}
	hibFlagDropMaybe = map[string]bool{"--resume": true, "-r": true}
	hibSafeValue     = regexp.MustCompile(`^[A-Za-z0-9._:/@+=,-]{1,200}$`)
)

// hibClaudeIndex: a posição do próprio claude na linha de comando (o .exe, o script
// do npm ou o binário do Linux). -1 = não achou.
func hibClaudeIndex(toks []string) int {
	for i, t := range toks {
		low := strings.ToLower(strings.ReplaceAll(t, `\`, "/"))
		if strings.HasPrefix(low, "-") {
			continue
		}
		base := path.Base(low)
		for _, suf := range []string{".exe", ".js", ".mjs", ".cjs", ".cmd"} {
			base = strings.TrimSuffix(base, suf)
		}
		if base == "claude" || strings.Contains(low, "@anthropic-ai/claude-code") {
			return i
		}
	}
	return -1
}

// hibClaudeFlags: as opções do claude original que voltam na retomada, em grupos
// ("--model opus"). why != "" = não dá para repetir com segurança (não hiberna).
func hibClaudeFlags(cmd string) (keep []string, why string) {
	toks := hibSplitArgs(cmd)
	i := hibClaudeIndex(toks)
	if i < 0 {
		return nil, "linha de comando do claude desconhecida"
	}
	args := toks[i+1:]
	for j := 0; j < len(args); j++ {
		a := args[j]
		if a == "--" {
			break // o resto é o texto inicial
		}
		if !strings.HasPrefix(a, "-") {
			continue // texto inicial: a sessão retomada já tem
		}
		name, val, hasEq := strings.Cut(a, "=")
		switch {
		case hibFlagPlain[name] && !hasEq:
			keep = append(keep, name)
		case hibFlagValue[name]:
			if !hasEq {
				if j+1 >= len(args) {
					return nil, "opção sem valor: " + name
				}
				j++
				val = args[j]
			}
			if !hibSafeValue.MatchString(val) {
				return nil, "valor que o Studio não repete com segurança em " + name
			}
			keep = append(keep, name+" "+val)
		case name == "--append-system-prompt-file":
			// o arquivo do "Papéis de agentes" (papeis.go): só o da pasta do Studio
			if !hasEq {
				if j+1 >= len(args) {
					return nil, "opção sem valor: " + name
				}
				j++
				val = args[j]
			}
			if !hibPapelFileOK(val) {
				return nil, "arquivo de instruções fora da pasta de papéis do Studio em " + name
			}
			keep = append(keep, name+` "`+val+`"`)
		case hibFlagDrop[name] && !hasEq:
		case hibFlagDropValue[name]:
			if !hasEq {
				j++
			}
		case hibFlagDropMaybe[name]:
			if !hasEq && j+1 < len(args) && !strings.HasPrefix(args[j+1], "-") {
				j++
			}
		default:
			return nil, "opção que o Studio não conhece: " + name
		}
	}
	return keep, ""
}

var (
	// hibPapeisDir: a pasta onde papelArquivo grava (os testes trocam).
	hibPapeisDir = func() string { return filepath.Join(ponteDataDir(), "papeis") }
	// hibPapelExists: o arquivo ainda está lá (sem ele o claude retomado falha).
	hibPapelExists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	hibPapelName   = regexp.MustCompile(`^i-[0-9a-f]{16}\.md$`)
)

// hibPapelFileOK: o valor de --append-system-prompt-file é um arquivo do Studio
// (<dados>/papeis/i-<hash>.md, no caminho do Windows ou no /mnt/<letra>/... do WSL),
// sem caractere que o shell interprete, e ainda existe. Outro arquivo: não repete.
func hibPapelFileOK(val string) bool {
	if val == "" || strings.ContainsAny(val, "\"$`%!'\r\n\t") {
		return false
	}
	norm := strings.ReplaceAll(val, `\`, "/")
	i := strings.LastIndex(norm, "/")
	if i < 0 {
		return false
	}
	dir, base := norm[:i], norm[i+1:]
	if !hibPapelName.MatchString(base) {
		return false
	}
	pd := hibPapeisDir()
	if pd == "" {
		return false
	}
	same := func(a, b string) bool {
		if runtime.GOOS == "windows" {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	switch {
	case same(dir, strings.ReplaceAll(pd, `\`, "/")):
	case runtime.GOOS == "windows" && strings.HasPrefix(dir, "/mnt/") && strings.EqualFold(dir, wslLinuxCwd(pd)):
	default:
		return false
	}
	return hibPapelExists(filepath.Join(pd, base))
}

// hibResumeCommand: o modelo de "Retomar sessões" com o id e as opções originais que
// ele ainda não tem.
func hibResumeCommand(tmpl, sid string, flags []string) (string, error) {
	base, err := resumeCommandFor(tmpl, sid)
	if err != nil {
		return "", err
	}
	have := map[string]bool{}
	for _, t := range strings.Fields(base) {
		name, _, _ := strings.Cut(t, "=")
		have[name] = true
	}
	var b strings.Builder
	b.WriteString(base)
	for _, g := range flags {
		name := strings.Fields(g)[0]
		if have[name] {
			continue
		}
		b.WriteString(" ")
		b.WriteString(g)
	}
	return b.String(), nil
}

// ---------------------------------------------------------------------------
// transcrito
// ---------------------------------------------------------------------------

// hibTurnEnded: o fim do .jsonl diz que o turno da conversa principal acabou?
// tail são os últimos bytes do arquivo; whole = tail começa no início do arquivo (sem
// linha cortada no começo).
func hibTurnEnded(tail []byte, whole bool) bool {
	lines := strings.Split(string(tail), "\n")
	if !whole && len(lines) > 0 {
		lines = lines[1:] // a primeira pode estar cortada
	}
	for i := len(lines) - 1; i >= 0; i-- {
		rec, st := decodeClaudeLine([]byte(lines[i]), int64(i))
		if st != decOK || rec.Sidechain || rec.Type == "other" {
			continue
		}
		switch rec.Type {
		case "assistant":
			return rec.Stop == "end_turn" || rec.Stop == "stop_sequence"
		case "system":
			if rec.Sub == "turn_duration" {
				return true
			}
		case "user":
			if rec.Meta {
				continue
			}
			return false
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// regra "pode hibernar?"
// ---------------------------------------------------------------------------

// hibReport: o que a janela diz de um terminal com agente (a cada ~1,5 s).
type hibReport struct {
	Pane  int    `json:"pane"`
	Phase string `json:"phase"` // running | ready | waiting | unknown
	// Idle: a tela está à vista e confirma o prompt vazio, sem pedido nem tarefa em
	// segundo plano no rodapé (hibernate.ts, hibScreenIdle).
	Idle bool `json:"idle"`
	// Screen: a janela tinha a tela (só os terminais observados). Sem ela, Idle não diz
	// nada e o Studio lê a tela sozinho (hibernate_screen.go).
	Screen bool `json:"screen"`
}

// hibFacts: tudo o que a regra olha de um terminal, já coletado.
type hibFacts struct {
	Settings     HibernateSettings
	Never        bool
	Proc         *hibProc
	ProcAge      time.Duration
	Report       *hibReport
	ReportAge    time.Duration
	Screen       *hibScr // última leitura da tela (janela ou Studio); nil = nenhuma
	Session      string  // sessão aberta do gancho neste terminal ("" = nenhuma)
	Live         bool    // o terminal está na lista do host
	Viewed       bool
	Waiting      bool
	Queued       bool
	PontePending bool
}

// hibBlock: por que não hiberna agora ("" = as condições baratas valem; o tempo e o
// transcrito são conferidos à parte).
func hibBlock(f hibFacts) string {
	switch {
	case !f.Settings.On:
		return "desligado"
	case f.Never:
		return "nunca hibernar"
	case !f.Live:
		return "terminal fora da lista"
	case f.Proc == nil:
		return "sem agente"
	case f.Proc.Agent != "claude":
		return "só o Claude hiberna"
	case f.Settings.NoClaude:
		return "Claude desligado"
	case f.Proc.Count != 1:
		return "mais de um agente no terminal"
	case f.ProcAge > hibProcFresh:
		return "leitura de processos velha"
	case f.Session == "":
		return "sessão desconhecida"
	case f.Proc.Session != "" && f.Proc.Session != f.Session:
		return "sessões diferentes no gancho e no Claude"
	case !f.Proc.ParentOK:
		return "sair do agente não volta a um shell"
	case f.Proc.Busy:
		return "filhos ativos"
	case f.Report == nil || f.ReportAge > hibReportFresh:
		return "a janela não relatou"
	case f.Report.Phase != "ready":
		return hibWhyNotReady
	case f.Waiting:
		return "aguardando você"
	case f.Viewed:
		return "na tela"
	case f.Queued:
		return "mensagem na fila"
	case f.PontePending:
		return "mensagem da ponte guardada"
	}
	if _, why := hibClaudeFlags(f.Proc.Cmd); why != "" {
		return why
	}
	// a tela por último: "sem leitura de tela" = todo o resto já vale (o Studio lê)
	switch {
	case f.Screen == nil:
		return hibWhyNoScreen
	case !f.Screen.Idle:
		return hibWhyScreenBusy
	}
	return ""
}

// hibDeep: o resultado das conferências caras (transcrito e conversa gravada).
type hibDeep struct {
	HistOK    bool
	HistSize  int64
	TurnEnded bool
	IdleFor   time.Duration // desde a última gravação do .jsonl e da pasta de subagentes
}

func hibDeepBlock(d hibDeep, minutes int) string {
	switch {
	case !d.HistOK:
		return "sem conversa gravada"
	case d.HistSize > hibBigHistory:
		return "histórico grande demais"
	case !d.TurnEnded:
		return "o transcrito não mostra o fim do turno"
	case d.IdleFor < time.Duration(minutes)*time.Minute:
		return "conversa gravada há pouco"
	}
	return ""
}

// ---------------------------------------------------------------------------
// coordenador
// ---------------------------------------------------------------------------

// hibPaneMeta: o que a lista do host diz do terminal.
type hibPaneMeta struct {
	Kind string
	Cwd  string // já no formato do lado (Linux no WSL)
}

type hibDeps struct {
	now      func() time.Time
	settings func() HibernateSettings
	hostID   func() string
	panes    func() map[int]hibPaneMeta // nil = a lista ainda não chegou
	// session: a sessão aberta (gancho) do terminal e a pasta onde ela começou
	session      func(pane int) (sid, cwd string)
	sessionInUse func(sid string, except int) bool
	viewed       func(pane int) bool
	waiting      func(pane int) bool
	queued       func(sid string) bool
	pontePending func(sid string) bool
	deep         func(pane int, sid string) hibDeep
	resumeTmpl   func() string
	// readScreens: texto da tela de cada terminal pela ponte, com os escapes SGR (o
	// esmaecido marca a sugestão na caixa); nil = sem leitor
	readScreens func(panes []int) map[int]string
	// sendLine digita o texto e, um instante depois, Enter.
	sendLine func(pane int, text string) error
	// woke: o comando de retomar foi digitado ao acordar (account_copy.go); pode ser nil
	woke func(pane int, sid string)
	// profile: a pasta do perfil do Claude em que a conversa está ("" = padrão; claude_profiles.go)
	profile func(kind, sid string) string
	save     func(b []byte) error
	load     func() ([]byte, bool)
	logf     func(format string, args ...any)
	life     func(msg string)
	changed  func()
}

// hibEntry: um terminal hibernado (ou a caminho), persistido.
type hibEntry struct {
	Pane       int      `json:"pane"`
	Host       string   `json:"host"`
	Session    string   `json:"session"`
	SessionCwd string   `json:"session_cwd,omitempty"`
	Flags      []string `json:"flags,omitempty"`
	State      string   `json:"state"`
	At         int64    `json:"at"` // unix ms da última mudança de estado
	Note       string   `json:"note,omitempty"`
	Reason     string   `json:"reason,omitempty"` // por que acordou: tela | fila | ponte | pedido
	AgentSeen  int64    `json:"agent_seen,omitempty"`
}

type hibNever struct {
	Host     string          `json:"host,omitempty"`
	Panes    map[int]bool    `json:"panes,omitempty"`
	Sessions map[string]bool `json:"sessions,omitempty"`
}

type hibFile struct {
	Version int               `json:"version"`
	Host    string            `json:"host,omitempty"`
	Entries map[int]*hibEntry `json:"entries"`
	Never   hibNever          `json:"never"`
}

type hibCoord struct {
	mu      sync.Mutex
	d       hibDeps
	f       hibFile
	procs   map[int]hibProc
	procsAt time.Time
	reports map[int]hibReport
	repAt   map[int]time.Time
	since   map[int]time.Time // desde quando as condições baratas valem sem parar
	sinceS  map[int]string    // a sessão daquele "desde"
	deepAt  map[int]time.Time
	viewN   map[int]int // verificações seguidas com o terminal hibernado à vista
	recent  []time.Time // hibernações do último minuto
	loaded  bool
	// diagnóstico (hibernate_diag.go): o motivo de cada terminal no último giro, o da
	// última conferência funda e quando gravar o próximo resumo
	lastBlock map[int]string
	deepWhy   map[int]string
	sumNext   time.Time
	// tela (hibernate_screen.go): última leitura de cada terminal, última tentativa de
	// leitura do Studio, quando foi a última leitura e quantas o Studio fez
	scr     map[int]hibScr
	readTry map[int]time.Time
	readAt  time.Time
	readsN  int
}

var errHibUnknown = errors.New("terminal sem hibernação")

func newHibCoord(d hibDeps) *hibCoord {
	if d.logf == nil {
		d.logf = func(string, ...any) {}
	}
	if d.life == nil {
		d.life = func(string) {}
	}
	if d.changed == nil {
		d.changed = func() {}
	}
	c := &hibCoord{d: d, procs: map[int]hibProc{}, reports: map[int]hibReport{}, repAt: map[int]time.Time{},
		since: map[int]time.Time{}, sinceS: map[int]string{}, deepAt: map[int]time.Time{}, viewN: map[int]int{},
		lastBlock: map[int]string{}, deepWhy: map[int]string{}, scr: map[int]hibScr{}, readTry: map[int]time.Time{}}
	c.f = hibFile{Version: 1, Entries: map[int]*hibEntry{}}
	if b, ok := d.load(); ok {
		var f hibFile
		if json.Unmarshal(b, &f) == nil {
			if f.Entries == nil {
				f.Entries = map[int]*hibEntry{}
			}
			f.Version = 1
			c.f = f
		}
	}
	return c
}

func sid8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func (c *hibCoord) saveLocked() {
	b, err := json.Marshal(c.f)
	if err == nil {
		err = c.d.save(b)
	}
	if err != nil {
		c.d.logf("HIBERNA nao_gravou")
	}
}

// hostCheckLocked: estado de outro host (o host reiniciou) não vale: os terminais
// mudaram de número.
func (c *hibCoord) hostCheckLocked() bool {
	host := c.d.hostID()
	if host == "" {
		return false
	}
	if c.f.Host != host {
		dropped := len(c.f.Entries)
		c.f.Host = host
		c.f.Entries = map[int]*hibEntry{}
		if c.f.Never.Host != host {
			c.f.Never.Host = host
			c.f.Never.Panes = nil
		}
		if dropped > 0 {
			c.d.logf("HIBERNA host_mudou descartados=%d", dropped)
		}
		c.saveLocked()
	}
	return true
}

// Procs: a leitura de processos de um lado (a cada 15 s). side "windows" ou "wsl|<distro>".
func (c *hibCoord) Procs(m map[int]hibProc, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if at.After(c.procsAt) {
		c.procsAt = at
	}
	for p, v := range m {
		c.procs[p] = v
	}
}

// ProcsReplace: a leitura completa (todos os lados) feita em `at`.
func (c *hibCoord) ProcsReplace(m map[int]hibProc, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.procs = m
	c.procsAt = at
}

// Report: a janela diz a fase de cada terminal com agente.
func (c *hibCoord) Report(list []hibReport) {
	c.mu.Lock()
	now := c.d.now()
	for _, r := range list {
		c.reports[r.Pane] = r
		c.repAt[r.Pane] = now
		if r.Screen {
			c.scr[r.Pane] = hibScr{At: now, Idle: r.Idle && r.Phase == "ready", Window: true}
		}
	}
	c.mu.Unlock()
}

// InputBlocked: a digitação da pessoa neste terminal cairia no shell enquanto o
// agente sai ou volta.
func (c *hibCoord) InputBlocked(pane int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.f.Entries[pane]
	if e == nil || e.Host != c.d.hostID() {
		return false // estado de outro host: o terminal de mesmo número é outro
	}
	switch e.State {
	case hibStExiting, hibStHibernated, hibStWaking:
		return true
	}
	return false
}

// EntryOf: o estado de hibernação do terminal (saindo, hibernado, voltando...) e
// desde quando, se é deste host e da sessão `sid` ("" = qualquer).
func (c *hibCoord) EntryOf(pane int, sid string) (state string, at int64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.f.Entries[pane]
	if e == nil || e.Host != c.d.hostID() || (sid != "" && e.Session != "" && e.Session != sid) {
		return "", 0, false
	}
	return e.State, e.At, true
}

func (c *hibCoord) setStateLocked(e *hibEntry, st, note string) {
	e.State, e.Note, e.At = st, note, c.d.now().UnixMilli()
}

// Tick: a cada segundo. A conferência cara (transcrito) roda fora da trava; antes de
// digitar, as condições baratas são conferidas de novo.
func (c *hibCoord) Tick() {
	pane, sid, reads := c.tickLocked()
	c.readScreens(reads)
	if pane < 0 {
		return
	}
	deep := c.d.deep(pane, sid)
	// a tela vista há pouco: a janela relata a cada 1,5 s; senão, uma leitura agora
	if hibDeepBlock(deep, c.d.settings().Minutes) == "" && c.needFinalRead(pane) {
		c.readScreens([]int{pane})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.d.now()
	set := c.d.settings()
	panes := c.d.panes()
	if panes == nil || c.exitingLocked() || c.f.Entries[pane] != nil || len(c.recent) >= hibPerMinute {
		return
	}
	f := c.factsLocked(pane, now, set, panes)
	deepWhy := hibDeepBlock(deep, set.Minutes)
	c.deepWhy[pane] = deepWhy
	if deepWhy == "" && (f.Screen == nil || now.Sub(f.Screen.At) > hibReportFresh) {
		c.deepWhy[pane] = "sem leitura recente da tela"
		return
	}
	if hibBlock(f) != "" || f.Session != sid || deepWhy != "" {
		return
	}
	if c.hibernateLocked(pane, f) {
		c.saveLocked()
		go c.d.changed()
	}
}

func (c *hibCoord) exitingLocked() bool {
	for _, e := range c.f.Entries {
		if e.State == hibStExiting {
			return true
		}
	}
	return false
}

// tickLocked: avança os estados e devolve um terminal candidato à conferência cara
// (-1 = nenhum).
func (c *hibCoord) tickLocked() (int, string, []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hostCheckLocked() {
		return -1, "", nil
	}
	now := c.d.now()
	panes := c.d.panes()
	if panes == nil {
		return -1, "", nil
	}
	changed := false
	exiting := false
	for pane, e := range c.f.Entries {
		_, live := panes[pane]
		proc, hasAgent := c.procs[pane]
		procAfter := func(ms int64) bool { return c.procsAt.UnixMilli() > ms+1000 }
		if !live {
			delete(c.f.Entries, pane)
			c.d.logf("HIBERNA terminal_fechou pane=%d", pane)
			changed = true
			continue
		}
		switch e.State {
		case hibStExiting:
			exiting = true
			// voltou ao shell: leitura de processos depois do /exit sem agente e o
			// gancho fechou a sessão (SessionEnd)
			if sid, _ := c.d.session(pane); procAfter(e.At) && !hasAgent && sid != e.Session {
				c.setStateLocked(e, hibStHibernated, "")
				c.d.logf("HIBERNA pane=%d resultado=ok", pane)
				c.d.life(fmt.Sprintf("hibernar: agente do terminal #%d encerrado (sessão %s)", pane, sid8(e.Session)))
				changed = true
			} else if now.Sub(time.UnixMilli(e.At)) > hibExitWait {
				c.setStateLocked(e, hibStFailExit, "o Claude não voltou ao shell em 60 s; nada mais foi digitado")
				c.d.logf("HIBERNA pane=%d resultado=nao_voltou_ao_shell", pane)
				changed = true
			}
		case hibStHibernated:
			if procAfter(e.At) && hasAgent {
				// a pessoa abriu um agente ali por conta própria
				delete(c.f.Entries, pane)
				c.d.logf("HIBERNA pane=%d agente_voltou_por_fora", pane)
				changed = true
				continue
			}
			// à vista por 2 s seguidos: uma espiada de passagem não acorda
			if c.d.viewed(pane) {
				c.viewN[pane]++
			} else {
				delete(c.viewN, pane)
			}
			why := ""
			switch {
			case c.viewN[pane] >= hibViewTicks:
				why = "tela"
			case c.d.queued(e.Session):
				why = "fila"
			case c.d.pontePending(e.Session):
				why = "ponte"
			}
			if why != "" {
				delete(c.viewN, pane)
				c.wakeLocked(pane, e, panes[pane], why)
				changed = true
			}
		case hibStWaking:
			if hasAgent && procAfter(e.At) && proc.Agent == "claude" {
				if e.AgentSeen == 0 {
					e.AgentSeen = now.UnixMilli()
					changed = true
				}
				if now.Sub(time.UnixMilli(e.AgentSeen)) >= hibWakeSettle {
					delete(c.f.Entries, pane)
					c.since[pane] = now // o relógio da próxima hibernação recomeça
					c.d.logf("HIBERNA acorda pane=%d motivo=%s resultado=ok", pane, e.Reason)
					c.d.life(fmt.Sprintf("hibernar: terminal #%d retomado (sessão %s)", pane, sid8(e.Session)))
					changed = true
				}
			} else if now.Sub(time.UnixMilli(e.At)) > hibWakeWait {
				c.setStateLocked(e, hibStFailWake, "o Claude não apareceu no terminal em 90 s; o terminal ficou no shell. Use Retomar sessões ou digite o comando.")
				c.d.logf("HIBERNA acorda pane=%d motivo=%s resultado=falhou", pane, e.Reason)
				changed = true
			}
		case hibStFailExit:
			// o agente continua lá; a pessoa olhando o terminal limpa o aviso e o relógio
			// recomeça
			if c.d.viewed(pane) || !hasAgent {
				delete(c.f.Entries, pane)
				c.since[pane] = now
				changed = true
			}
		case hibStFailWake:
			if hasAgent && procAfter(e.At) {
				delete(c.f.Entries, pane)
				changed = true
			}
		}
	}
	cand, sid := -1, ""
	var reads []int
	if !exiting {
		cand, sid, reads = c.considerLocked(now, panes)
	}
	if changed {
		c.saveLocked()
		go c.d.changed()
	}
	return cand, sid, reads
}

// considerLocked: procura um terminal para hibernar (um por vez): o primeiro que
// passou N minutos nas condições baratas. Devolve também os terminais cuja tela o
// Studio deve ler agora (hibernate_screen.go).
func (c *hibCoord) considerLocked(now time.Time, panes map[int]hibPaneMeta) (int, string, []int) {
	set := c.d.settings()
	if !set.On {
		c.since = map[int]time.Time{}
		c.lastBlock = map[int]string{}
		c.deepWhy = map[int]string{}
		c.scr = map[int]hibScr{}
		c.readTry = map[int]time.Time{}
		c.sumNext = time.Time{}
		return -1, "", nil
	}
	keep := c.recent[:0]
	for _, t := range c.recent {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	c.recent = keep
	ids := make([]int, 0, len(c.procs))
	for p := range c.procs {
		ids = append(ids, p)
	}
	sort.Ints(ids)
	for p := range c.since {
		if _, ok := c.procs[p]; !ok {
			delete(c.since, p)
		}
	}
	for p := range c.deepWhy {
		if _, ok := c.procs[p]; !ok {
			delete(c.deepWhy, p)
		}
	}
	for p := range c.scr {
		if _, ok := c.procs[p]; !ok {
			delete(c.scr, p)
			delete(c.readTry, p)
		}
	}
	// o giro passa por todos (o resumo do diagnóstico precisa do motivo de cada um),
	// mas só o primeiro que venceu o prazo vai à conferência funda, como antes
	c.lastBlock = make(map[int]string, len(ids))
	limited := len(c.recent) >= hibPerMinute
	cand, candSID := -1, ""
	for _, pane := range ids {
		if c.f.Entries[pane] != nil {
			continue
		}
		f := c.factsLocked(pane, now, set, panes)
		why := hibBlock(f)
		c.lastBlock[pane] = why
		if why != "" {
			delete(c.since, pane)
			if why != hibWhyNoScreen && why != hibWhyScreenBusy {
				// outra trava: a tela pode ter mudado; vale só uma leitura nova
				delete(c.scr, pane)
			}
			continue
		}
		if s, ok := c.since[pane]; !ok || c.sinceS[pane] != f.Session {
			c.since[pane] = now
			c.sinceS[pane] = f.Session
			continue
		} else if now.Sub(s) < time.Duration(set.Minutes)*time.Minute {
			continue
		}
		if limited || cand >= 0 {
			continue
		}
		if at, ok := c.deepAt[pane]; ok && now.Sub(at) < hibRecheck {
			continue
		}
		c.deepAt[pane] = now
		cand, candSID = pane, f.Session
	}
	reads := c.pickReadsLocked(now, ids)
	c.summaryTickLocked(now, panes)
	return cand, candSID, reads
}

func (c *hibCoord) factsLocked(pane int, now time.Time, set HibernateSettings, panes map[int]hibPaneMeta) hibFacts {
	f := hibFacts{Settings: set, ProcAge: now.Sub(c.procsAt)}
	_, f.Live = panes[pane]
	if p, ok := c.procs[pane]; ok {
		pp := p
		f.Proc = &pp
	}
	if r, ok := c.reports[pane]; ok {
		rr := r
		f.Report = &rr
		f.ReportAge = now.Sub(c.repAt[pane])
	}
	if s, ok := c.scr[pane]; ok {
		ss := s
		f.Screen = &ss
	}
	f.Session, _ = c.d.session(pane)
	f.Never = c.f.Never.Panes[pane] || (f.Session != "" && c.f.Never.Sessions[f.Session])
	f.Viewed = c.d.viewed(pane)
	f.Waiting = c.d.waiting(pane)
	if f.Session != "" {
		f.Queued = c.d.queued(f.Session)
		f.PontePending = c.d.pontePending(f.Session)
	}
	return f
}

// hibernateLocked: grava o estado e digita /exit.
func (c *hibCoord) hibernateLocked(pane int, f hibFacts) bool {
	flags, why := hibClaudeFlags(f.Proc.Cmd)
	if why != "" {
		return false
	}
	_, cwd := c.d.session(pane)
	e := &hibEntry{Pane: pane, Host: c.f.Host, Session: f.Session, SessionCwd: cwd, Flags: flags}
	c.setStateLocked(e, hibStExiting, "")
	c.f.Entries[pane] = e
	c.saveLocked() // antes de digitar: o Studio reaberto no meio sabe o que fazia
	if err := c.d.sendLine(pane, "/exit"); err != nil {
		delete(c.f.Entries, pane)
		c.d.logf("HIBERNA pane=%d resultado=nao_digitou", pane)
		return true
	}
	c.recent = append(c.recent, c.d.now())
	delete(c.since, pane)
	c.d.logf("HIBERNA saindo pane=%d", pane)
	return true
}

// wakeLocked: digita o comando de retomar.
func (c *hibCoord) wakeLocked(pane int, e *hibEntry, meta hibPaneMeta, why string) {
	e.Reason = why
	e.AgentSeen = 0
	fail := func(note, code string) {
		c.setStateLocked(e, hibStFailWake, note)
		c.d.logf("HIBERNA acorda pane=%d motivo=%s resultado=falhou_%s", pane, why, code)
	}
	if c.d.sessionInUse(e.Session, pane) {
		fail("a sessão já está aberta em outro terminal; nada foi digitado", "sessao_em_uso")
		return
	}
	cmd, err := hibResumeCommand(c.d.resumeTmpl(), e.Session, e.Flags)
	if err != nil {
		fail("não montei o comando de retomar: "+err.Error(), "comando")
		return
	}
	cmd = withSessionName(cmd, meta.Kind, e.Session)
	if c.d.profile != nil {
		cmd = withClaudeProfile(cmd, meta.Kind, c.d.profile(meta.Kind, e.Session))
	}
	cmd = resumeCdPrefix(meta.Kind, e.SessionCwd, meta.Cwd) + cmd
	c.setStateLocked(e, hibStWaking, "")
	if err := c.d.sendLine(pane, cmd); err != nil {
		fail("não consegui digitar no terminal: "+err.Error(), "digitar")
		return
	}
	c.d.logf("HIBERNA acorda pane=%d motivo=%s digitou", pane, why)
	if c.d.woke != nil {
		c.d.woke(pane, e.Session)
	}
}

// --- ações da janela ------------------------------------------------------

// SetNever: "Nunca hibernar este terminal" (marca o terminal e a sessão dele).
func (c *hibCoord) SetNever(pane int, never bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hostCheckLocked()
	sid, _ := c.d.session(pane)
	if never {
		if c.f.Never.Panes == nil {
			c.f.Never.Panes = map[int]bool{}
		}
		c.f.Never.Panes[pane] = true
		if sid != "" {
			if c.f.Never.Sessions == nil {
				c.f.Never.Sessions = map[string]bool{}
			}
			c.f.Never.Sessions[sid] = true
		}
		delete(c.since, pane)
	} else {
		delete(c.f.Never.Panes, pane)
		if sid != "" {
			delete(c.f.Never.Sessions, sid)
		}
	}
	if len(c.f.Never.Sessions) > 500 {
		c.f.Never.Sessions = map[string]bool{sid: never}
	}
	c.d.logf("HIBERNA nunca pane=%d valor=%t", pane, never)
	c.saveLocked()
}

// Dismiss: some com o aviso de falha.
func (c *hibCoord) Dismiss(pane int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.f.Entries[pane]
	if e == nil {
		return errHibUnknown
	}
	if e.State != hibStFailExit && e.State != hibStFailWake {
		return errors.New("só o aviso de falha pode ser dispensado")
	}
	delete(c.f.Entries, pane)
	c.since[pane] = c.d.now()
	c.saveLocked()
	return nil
}

// WakeNow: "Voltar agora".
func (c *hibCoord) WakeNow(pane int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.f.Entries[pane]
	if e == nil || e.State != hibStHibernated {
		return errHibUnknown
	}
	panes := c.d.panes()
	meta, ok := panes[pane]
	if !ok {
		return errors.New("o terminal não está mais na lista")
	}
	c.wakeLocked(pane, e, meta, "pedido")
	c.saveLocked()
	return nil
}

// hibPaneView: o estado de um terminal para a janela.
type hibPaneView struct {
	State string `json:"state"`
	Since int64  `json:"since"`
	Note  string `json:"note,omitempty"`
}

type hibView struct {
	Settings HibernateSettings      `json:"settings"`
	Panes    map[string]hibPaneView `json:"panes"`
	Never    []int                  `json:"never"`
	Count    int                    `json:"count"` // hibernados agora
	// Com a opção ligada: por que os terminais não hibernam (hibernate_diag.go).
	Blocks map[string]int `json:"blocks,omitempty"`
	Diag   *hibSummary    `json:"diag,omitempty"`
}

func (c *hibCoord) View() hibView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := hibView{Settings: c.d.settings(), Panes: map[string]hibPaneView{}, Never: []int{}}
	if v.Settings.On {
		if panes := c.d.panes(); panes != nil {
			s := c.summaryLocked(c.d.now(), panes)
			v.Blocks, v.Diag = s.Blocks, &s
		}
	}
	for p, e := range c.f.Entries {
		v.Panes[fmt.Sprint(p)] = hibPaneView{State: e.State, Since: e.At, Note: e.Note}
		if e.State == hibStHibernated || e.State == hibStWaking {
			v.Count++
		}
	}
	for p, on := range c.f.Never.Panes {
		if on {
			v.Never = append(v.Never, p)
		}
	}
	sort.Ints(v.Never)
	return v
}

// --- à mão ("Terminais parados", idle_panes.go) -------------------------------

// manualBlockLocked: por que o terminal não pode hibernar à mão agora ("" = pode).
// Vale com a opção desligada: é a pessoa que pede, olhando a lista. As travas são as
// da regra automática menos o tempo parado e a opção: um Claude só, sessão
// conhecida, sair volta ao shell, sem filhos trabalhando, turno terminado (phase,
// a mesma fase da fila e da ponte), sem pedido aberto, fora da tela, nada na fila.
func (c *hibCoord) manualBlockLocked(pane int, phase string) (hibFacts, string) {
	if !c.hostCheckLocked() {
		return hibFacts{}, "o host ainda não respondeu"
	}
	panes := c.d.panes()
	if panes == nil {
		return hibFacts{}, "a lista de terminais ainda não chegou"
	}
	now := c.d.now()
	f := c.factsLocked(pane, now, c.d.settings(), panes)
	if e := c.f.Entries[pane]; e != nil {
		switch e.State {
		case hibStFailExit, hibStFailWake:
		default:
			return f, "já está hibernado"
		}
	}
	switch {
	case !f.Live:
		return f, "o terminal não está mais na lista"
	case f.Proc == nil:
		return f, "sem agente"
	case f.Proc.Agent != "claude":
		return f, "só o Claude hiberna"
	case f.Proc.Count != 1:
		return f, "mais de um agente no terminal"
	case f.ProcAge > hibProcFresh:
		return f, "leitura de processos velha"
	case f.Session == "":
		return f, "sessão desconhecida (o gancho de Retomar sessões não viu este Claude)"
	case f.Proc.Session != "" && f.Proc.Session != f.Session:
		return f, "sessões diferentes no gancho e no Claude"
	case !f.Proc.ParentOK:
		return f, "sair do agente não volta a um shell"
	case f.Proc.Busy:
		return f, "o Claude está com programas rodando"
	case phase == "running":
		return f, "trabalhando"
	case phase == "waiting" || f.Waiting:
		return f, "esperando uma resposta sua"
	case phase != "ready":
		return f, "não sei se o Claude terminou o turno"
	case f.Viewed:
		return f, "está na tela (ele voltaria na hora): troque de aba e tente de novo"
	case f.Queued:
		return f, "mensagem na fila"
	case f.PontePending:
		return f, "mensagem da ponte guardada"
	}
	if _, why := hibClaudeFlags(f.Proc.Cmd); why != "" {
		return f, why
	}
	return f, ""
}

// ManualBlock: o motivo, sem ler a tela (a lista mostra o botão ou o motivo).
func (c *hibCoord) ManualBlock(pane int, phase string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, why := c.manualBlockLocked(pane, phase)
	return why
}

// HibernateNow: "Hibernar" da lista. Lê a tela antes (a caixa de entrada tem de
// estar vazia: /exit no meio de um texto viraria mensagem), confere tudo de novo e
// digita /exit. A volta é a mesma da hibernação automática (abrir o terminal).
func (c *hibCoord) HibernateNow(pane int, phase string) error {
	c.mu.Lock()
	_, why := c.manualBlockLocked(pane, phase)
	c.mu.Unlock()
	if why != "" {
		return errors.New(why)
	}
	if c.d.readScreens == nil {
		return errors.New("não consigo ler a tela do terminal")
	}
	text, ok := c.d.readScreens([]int{pane})[pane]
	if !ok {
		return errors.New("não consegui ler a tela do terminal")
	}
	idle := hibScreenIdle(hibScreenPlain(text))
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.d.now()
	c.scr[pane] = hibScr{At: now, Idle: idle}
	if !idle {
		return errors.New("a tela não mostra o Claude parado com a caixa vazia")
	}
	f, why := c.manualBlockLocked(pane, phase)
	if why != "" {
		return errors.New(why)
	}
	delete(c.f.Entries, pane) // um aviso de falha antigo
	if !c.hibernateLocked(pane, f) {
		return errors.New("não consegui hibernar")
	}
	if c.f.Entries[pane] == nil {
		return errors.New("não consegui digitar no terminal")
	}
	c.d.logf("HIBERNA manual pane=%d", pane)
	c.saveLocked()
	go c.d.changed()
	return nil
}
