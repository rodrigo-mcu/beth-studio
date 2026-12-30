package main

// session_names.go — o nome de cada sessão do Claude, lembrado pelo Studio.
//
// O Claude Code guarda o nome da sessão (/rename, ou `--name`) no próprio .jsonl,
// em registros {"type":"custom-title"} e {"type":"agent-name"}, e o mostra no título
// do terminal (OSC) e na lista do /resume. Conferido em 2026-12-15/16 (Claude Code
// 2.1.346): "Copy to <conta> and continue" (a troca de conta depois do limite
// semanal, account_copy.go) NÃO continua a sessão: cria outra, com outro id, como um
// /branch ({"type":"derived-from", ... "via":"branch"}), e essa sessão nova nasce com
// o nome "<primeira mensagem> (Branch)" (custom-title.json ao lado do .jsonl com
// "by":"auto"). Em 15/12 isso apagou o nome de 16 sessões (BETH-STUDIO, CARDEA, ERP,
// RXPPRO, ORACULO, ...), copiadas dentro do Claude aberto logo depois do /login; o
// Rodrigo deu /rename de novo em quase todas. Os nomes das abas e dos terminais do
// Studio (pane_names do web-settings.json) não se perderam: os reinícios do Studio
// daquele dia não tocaram nos terminais (host o mesmo, "nao_restaurar mesmo_host").
//
// Aqui o Studio:
//   - lembra o nome que a PESSOA deu a cada sessão (por id; session-names.json),
//     aprendido a cada leitura do pane_usage (15 s) pelo título do .jsonl;
//   - quando o terminal passa a mostrar uma sessão nova com nome automático de
//     cópia ("… (Branch)"), a sessão nova herda o nome da anterior do MESMO terminal
//     e o terminal fica marcado com o nome perdido (o ícone do Claude na aba avisa);
//   - ao retomar (`claude --resume <id>`), acrescenta `--name '<nome>'` quando o
//     nome é seguro para o shell (conferido: `--resume <id> --name X` grava o nome);
//   - depois de uma cópia de conta num terminal que o Studio acabou de retomar,
//     digita `/rename <nome>` só com a caixa de entrada vazia e o Claude parado
//     (account_copy.go);
//   - pelo clique no ícone do Claude na aba, digita `/rename <nome da aba>` com as
//     mesmas travas (serveAgentRename).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	sessionNamesFile = "session-names.json"
	sessionNamesKeep = 120 * 24 * time.Hour
	sessionNamesMax  = 3000
	sessionNameMax   = 60
)

// O nome que o Claude dá sozinho a uma cópia ou ramificação: "<texto> (Branch)",
// "(Branch 2)", "Branched session (Branch)". Não é nome dado pela pessoa.
var autoBranchRe = regexp.MustCompile(`(?i)(?:\((?:branch|fork)(?:\s+\d+)?\)|^branched session)\s*$`)

func autoBranchTitle(t string) bool { return autoBranchRe.MatchString(strings.TrimSpace(t)) }

// cleanSessionName: uma linha, sem o símbolo de atividade que o Claude põe no
// título do terminal ("✳ ", "◐ "), sem caracteres de controle, até sessionNameMax.
func cleanSessionName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	for {
		r, n := utf8.DecodeRuneInString(s)
		if n == 0 || r == utf8.RuneError || unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(`"'([{<#@_.-/`, r) {
			break
		}
		s = strings.TrimSpace(s[n:])
	}
	if r := []rune(s); len(r) > sessionNameMax {
		s = strings.TrimSpace(string(r[:sessionNameMax]))
	}
	return s
}

// sameSessionName: o título do terminal mostra este nome (sem o símbolo da frente).
func sameSessionName(title, name string) bool {
	return name != "" && strings.EqualFold(cleanSessionName(title), cleanSessionName(name))
}

type sessionNameRec struct {
	Name string `json:"name"`
	At   int64  `json:"at"`             // unix s
	From string `json:"from,omitempty"` // rename | studio | herdado | ponte (sessionNameByAgent)
}

type sessionNameData struct {
	Version  int                       `json:"version"`
	Sessions map[string]sessionNameRec `json:"sessions"`
}

type paneSessName struct{ Session, Name string }

type sessionNameStore struct {
	mu     sync.Mutex
	dir    string // "" = ponteDataDir() na primeira vez
	loaded bool
	d      sessionNameData
	pane   map[int]paneSessName // o que cada terminal mostrou por último
	lost   map[int]string       // terminal -> nome que a sessão atual perdeu
	now    func() time.Time
	logf   func(format string, args ...any)
}

var sessionNames = &sessionNameStore{}

func (s *sessionNameStore) nowT() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *sessionNameStore) logLocked(format string, args ...any) {
	if s.logf != nil {
		s.logf(format, args...)
		return
	}
	eventsLog.note("studio", format, args...)
}

func (s *sessionNameStore) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.dir == "" {
		s.dir = ponteDataDir()
	}
	s.d = sessionNameData{Version: 1, Sessions: map[string]sessionNameRec{}}
	s.pane, s.lost = map[int]paneSessName{}, map[int]string{}
	b, err := os.ReadFile(filepath.Join(s.dir, sessionNamesFile))
	if err != nil {
		return
	}
	var d sessionNameData
	if json.Unmarshal(b, &d) == nil && d.Sessions != nil {
		s.d.Sessions = d.Sessions
	}
}

func (s *sessionNameStore) saveLocked() {
	if s.dir == "" {
		return
	}
	// os mais antigos saem (prazo e teto)
	cut := s.nowT().Add(-sessionNamesKeep).Unix()
	for k, r := range s.d.Sessions {
		if r.At < cut {
			delete(s.d.Sessions, k)
		}
	}
	if len(s.d.Sessions) > sessionNamesMax {
		ids := make([]string, 0, len(s.d.Sessions))
		for k := range s.d.Sessions {
			ids = append(ids, k)
		}
		sort.Slice(ids, func(i, j int) bool { return s.d.Sessions[ids[i]].At < s.d.Sessions[ids[j]].At })
		for _, k := range ids[:len(ids)-sessionNamesMax] {
			delete(s.d.Sessions, k)
		}
	}
	b, err := json.MarshalIndent(s.d, "", " ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(s.dir, 0o755)
	_ = writeAtomic(filepath.Join(s.dir, sessionNamesFile), b)
}

// Name: o nome lembrado da sessão ("" = nenhum).
func (s *sessionNameStore) Name(sid string) string {
	if s == nil || sid == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.d.Sessions[sid].Name
}

// sessionNameByAgent: o nome veio de um /rename que outro agente digitou pela ponte.
const sessionNameByAgent = "ponte"

// ByAgent: outro agente deu este nome à sessão, pela ponte.
func (s *sessionNameStore) ByAgent(sid, name string) { s.Remember(-1, sid, name, sessionNameByAgent) }

// Given: o nome da sessão, se quem o deu foi a pessoa.
func (s *sessionNameStore) Given(sid string) string {
	n := s.Name(sid)
	if n == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Sessions[sid].From == sessionNameByAgent {
		return ""
	}
	return n
}

// Remember grava o nome da sessão (e, com pane >= 0, que o terminal mostra esse nome).
func (s *sessionNameStore) Remember(pane int, sid, name, from string) {
	name = cleanSessionName(name)
	if s == nil || !agentSessionIDRe.MatchString(sid) || name == "" || autoBranchTitle(name) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.rememberLocked(sid, name, from) {
		s.saveLocked()
	}
	if pane >= 0 {
		s.pane[pane] = paneSessName{sid, name}
	}
}

func (s *sessionNameStore) rememberLocked(sid, name, from string) bool {
	cur, ok := s.d.Sessions[sid]
	if ok && cur.Name == name {
		// renova o prazo uma vez por dia (sem gravar a cada leitura)
		if s.nowT().Unix()-cur.At < 86400 {
			return false
		}
		if cur.From == sessionNameByAgent {
			from = sessionNameByAgent // lido de volta do .jsonl: continua sendo o dado pelo agente
		}
	}
	s.d.Sessions[sid] = sessionNameRec{Name: name, At: s.nowT().Unix(), From: from}
	return true
}

// paneNameSeen: o que o pane_usage leu de um terminal com Claude.
type paneNameSeen struct {
	Session string
	Title   string // nome da sessão lido do .jsonl (agent_title.go)
	Source  string // user | ai
}

// Observe: uma leitura do pane_usage (todos os terminais com Claude). Devolve os
// terminais cuja sessão atual perdeu o nome que tinha (terminal -> nome).
func (s *sessionNameStore) Observe(seen map[int]paneNameSeen) map[int]string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	dirty := false
	for pane, v := range seen {
		if !agentSessionIDRe.MatchString(v.Session) {
			continue
		}
		title := cleanSessionName(v.Title)
		prev := s.pane[pane]
		if v.Source == "user" && title != "" && !autoBranchTitle(title) {
			if s.rememberLocked(v.Session, title, "rename") {
				dirty = true
			}
			s.pane[pane] = paneSessName{v.Session, title}
			delete(s.lost, pane)
			continue
		}
		name := s.d.Sessions[v.Session].Name
		if name == "" && prev.Session != "" && prev.Session != v.Session && prev.Name != "" && autoBranchTitle(title) {
			// a cópia para outra conta (ou um /branch) criou outra sessão no mesmo
			// Claude: ela herda o nome da anterior
			name = prev.Name
			s.d.Sessions[v.Session] = sessionNameRec{Name: name, At: s.nowT().Unix(), From: "herdado"}
			dirty = true
			s.logLocked("NOME sessao herdada pane=%d de=%s para=%s", pane, shortID(prev.Session), shortID(v.Session))
		}
		s.pane[pane] = paneSessName{v.Session, name}
		switch {
		case name == "":
			delete(s.lost, pane)
		case title != "" && !sameSessionName(title, name):
			if s.lost[pane] != name {
				s.logLocked("NOME sessao sem_nome pane=%d sessao=%s", pane, shortID(v.Session))
			}
			s.lost[pane] = name
		case title != "":
			delete(s.lost, pane)
		}
	}
	for pane := range s.pane {
		if _, ok := seen[pane]; !ok {
			delete(s.lost, pane)
		}
	}
	if dirty {
		s.saveLocked()
	}
	out := make(map[int]string, len(s.lost))
	for k, v := range s.lost {
		out[k] = v
	}
	return out
}

// PaneName: o nome que o terminal deveria mostrar (o da sessão atual dele).
func (s *sessionNameStore) PaneName(pane int) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.pane[pane].Name
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// --- no comando de retomar -------------------------------------------------------

// nameArg: o nome como argumento do shell do terminal; false quando não dá para
// escrever com segurança (aí vale o /rename depois, ou nada).
func nameArg(kind, name string) (string, bool) {
	name = cleanSessionName(name)
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "\"'‘’‚‛“”„`$\\%!^&|<>;(){}[]*?~\r\n\t") {
		return "", false
	}
	if kind == "cmd" {
		return `"` + name + `"`, true
	}
	return `'` + name + `'`, true
}

// claudeCommand: o primeiro programa da linha é o Claude (claude, claude-sem-mouse,
// claude1, ...); outro agente não ganha --name.
func claudeCommand(cmd string) bool {
	f := strings.Fields(cmd)
	return len(f) > 0 && strings.Contains(strings.ToLower(filepath.Base(strings.Trim(f[0], `"'`))), "claude")
}

// withSessionName: o comando de retomar com `--name '<nome>'` quando o Studio lembra
// o nome da sessão.
func withSessionName(cmd, kind, sid string) string {
	name := sessionNames.Name(sid)
	if name == "" || !claudeCommand(cmd) {
		return cmd
	}
	for _, t := range strings.Fields(cmd) {
		if t == "--name" || t == "-n" || strings.HasPrefix(t, "--name=") {
			return cmd
		}
	}
	q, ok := nameArg(kind, name)
	if !ok {
		return cmd
	}
	return cmd + " --name " + q
}

// --- /rename digitado ------------------------------------------------------------

var errRenameBusy = errors.New("o Claude está ocupado — tente quando ele parar")

// renameCommand: o texto digitado ("" = nome inválido).
func renameCommand(name string) string {
	name = cleanSessionName(name)
	if name == "" {
		return ""
	}
	return "/rename " + name
}

// typeRename digita `/rename <nome>` num Claude parado com a caixa de entrada vazia,
// confere que a caixa mostra exatamente o comando e só então manda o Enter. Com algo
// digitado, trabalho em andamento, pergunta ou menu na tela: errRenameBusy e nada é
// digitado.
func typeRename(read func() (string, bool), keys func(string) error, sleep func(time.Duration), poll time.Duration, name string) error {
	cmd := renameCommand(name)
	if cmd == "" {
		return errors.New("nome vazio")
	}
	sgr, ok := read()
	if !ok {
		return errors.New("o terminal não respondeu")
	}
	if claudeMenuDetect(sgr) != nil || !hibScreenIdle(plainText(sgr)) {
		return errRenameBusy
	}
	if text, _, ok := hibClaudeInput(plainText(sgr)); !ok || (text != "" && !hibPlaceholder.MatchString(text)) {
		return errRenameBusy
	}
	if err := keys(cmd); err != nil {
		return err
	}
	got := ""
	for i := 0; i < 20; i++ {
		sleep(poll)
		if s, ok := read(); ok {
			if t, _, ok := hibClaudeInput(plainText(s)); ok {
				got = t
				if got == cmd {
					break
				}
			}
		}
	}
	if got != cmd {
		return fmt.Errorf("a caixa de entrada não mostrou o comando; nada foi confirmado (o texto ficou na caixa)")
	}
	return keys("\r")
}

// --- clique no ícone do Claude na aba ----------------------------------------------

// renameResult: a resposta de POST /api/pane/agent-rename.
type renameResult struct {
	OK    bool   `json:"ok"`
	Busy  bool   `json:"busy,omitempty"`
	Error string `json:"error,omitempty"`
	Name  string `json:"name,omitempty"`
}

// renameAgent: o clique no ícone do Claude da aba. Só num Claude parado, com a caixa
// de entrada vazia (typeRename); grava o nome para reaplicar na retomada.
func (h *hub) renameAgent(pane int, name string) renameResult {
	name = cleanSessionName(name)
	if name == "" {
		return renameResult{Error: "a aba não tem nome para dar à sessão"}
	}
	u, ok := paneUsage.get(pane)
	if !ok || u.Agent == nil || u.Agent.Agent != "claude" {
		return renameResult{Error: "não achei o Claude neste terminal (a leitura é a cada 15 s; tente de novo)"}
	}
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return renameResult{Busy: true, Error: errRenameBusy.Error()}
	}
	defer lock.Unlock()
	err := typeRename(
		func() (string, bool) { s, ok := h.paneScreensFresh([]int{pane})[pane]; return s, ok },
		func(k string) error { return h.sendKeys(pane, k) },
		time.Sleep, 150*time.Millisecond, name)
	if errors.Is(err, errRenameBusy) {
		eventsLog.note("studio", "NOME renomear pane=%d resultado=ocupado", pane)
		return renameResult{Busy: true, Error: err.Error()}
	}
	if err != nil {
		eventsLog.note("studio", "NOME renomear pane=%d resultado=falhou motivo=%s", pane, redactText(err.Error()))
		return renameResult{Error: err.Error()}
	}
	sessionNames.Remember(pane, u.Agent.Session, name, "studio")
	eventsLog.note("studio", "NOME renomear pane=%d sessao=%s resultado=ok", pane, shortID(u.Agent.Session))
	lifeLog(fmt.Sprintf("nome: terminal #%d, sessão do Claude renomeada para \"%s\" pelo ícone da aba", pane, name))
	return renameResult{OK: true, Name: name}
}

// serveAgentRename: POST /api/pane/agent-rename {pane_id, name} -> renameResult
func (s *server) serveAgentRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		PaneID int    `json:"pane_id"`
		Name   string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.PaneID < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	writeJSON(w, http.StatusOK, s.hub.renameAgent(body.PaneID, body.Name))
}
