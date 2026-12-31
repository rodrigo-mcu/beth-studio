package main

// chat_api.go — chat nativo (fase 1): a visão de conversa de um terminal de agente, lida do
// transcrito do Claude (ou do Codex e do OpenCode: chat_agents.go). Opcional: o padrão é "Só terminal" e, sem ninguém pedindo, nenhum
// leitor existe (custo zero). Cada leitor só vive enquanto a janela o consulta (terminal
// visível em modo chat/os dois). Fechado, ou parado por 30 s, ele fica guardado sem trabalhar
// (chatKeep): voltar à aba manda só o que mudou, em vez de reler e reenviar a conversa.
//
// API (só no Studio deste computador; o celular fica com a tela do terminal):
//
//	GET  /api/chat                 -> {default, internal, max_readers, panes}
//	POST /api/chat/default {mode}  -> idem (terminal | chat | both)
//	POST /api/chat/internal {on}   -> idem (mostrar pensamento)
//	POST /api/chat/view {pane, mode}   -> idem ("" = seguir o padrão)
//	POST /api/chat/poll {pane, session, epoch, since} -> chatPoll (só o que mudou)
//	POST /api/chat/older {pane}    -> chatPoll (mais um trecho antigo, lista inteira)
//	POST /api/chat/close {pane}
//	POST /api/chat/last {pane}     -> chatLast (última resposta, para a caixa de não lidos)
//	POST /api/chat/menu {pane}     -> {menu} (a pergunta na tela, para "Ouvir"; null = nenhuma)
//	POST /api/chat/listening {from} -> avisa as outras janelas: a leitura (ou a gravação) agora é em "from"
//	POST /api/chat/files e /files/open, /files/go -> arquivos e pastas citados na conversa: chat_files.go
//	POST /api/chat/questions {pane} e /questions-enabled {on}: claude_questions_api.go
//
// A janela pede por número de terminal; nunca manda caminho. Conteúdo nunca vai para log.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	chatMaxReaders = 6
	chatIdle       = 30 * time.Second
	chatKeep       = 10 * time.Minute // leitor guardado (aba fora da tela): por quanto tempo
	chatMaxKept    = 8                // e quantos (cada um segura o trecho lido, alguns MB)
	chatLiveWindow = 10 * time.Second // leitor consultado há menos que isto conta para o teto
	chatRetryEvery = 5 * time.Second  // de quanto em quanto tempo procurar um arquivo que não existia
	chatMaxViews   = 500
)

func chatModeValid(m string) bool { return m == "terminal" || m == "chat" || m == "both" }

type chatPrefs struct {
	Default  string            `json:"default"`
	Internal bool              `json:"internal"`
	Sessions map[string]string `json:"sessions,omitempty"` // id da sessão do agente -> modo
	// Questions: "Perguntas do Claude em painel" (claude_questions_api.go). Desligada por padrão.
	Questions bool `json:"questions,omitempty"`
}

type chatDeps struct {
	records func() []agentRecord
	paths   chatPathDeps
	bg      bgDeps // sessão em segundo plano que o terminal mostra (agent_bg.go); vazio = desligado
	now     func() time.Time
	logf    func(format string, args ...any)
	load    func() ([]byte, bool)
	save    func([]byte) error
}

type chatReader struct {
	mu       sync.Mutex
	pane     int
	session  string
	internal bool
	path     string
	state    string
	tail     *claudeTail
	oc       *ocTail // conversa do OpenCode (tail é a base dela); nil nos outros agentes
	lastTry  time.Time
	started  int64 // início da sessão (unix), do registro do hook
	agent    string // "" = Claude

	// protegidos por chatCoord.mu, não por mu
	lastPoll time.Time
	parked   bool // guardado: ninguém consulta e não conta para o teto
}

func (r *chatReader) refresh() (bool, bool, error) {
	if r.oc != nil {
		return r.oc.refresh()
	}
	return r.tail.refresh()
}

func (r *chatReader) older() (bool, error) {
	if r.oc != nil {
		return r.oc.older()
	}
	return r.tail.older()
}

// phase: no Codex e no OpenCode, um turno aberto antes de o processo nascer não está andando:
// o agente anterior caiu no meio dele.
func (r *chatReader) phase() string {
	t := r.tail
	if r.agent == "" || t.phase != "busy" {
		return t.phase
	}
	var last time.Time
	if r.oc != nil {
		last = time.UnixMilli(r.oc.since)
	} else if n := len(t.recs); n > 0 {
		last, _ = time.Parse(time.RFC3339, t.recs[n-1].TS)
	}
	if !last.IsZero() && last.Unix() < r.started-2 {
		return "ready"
	}
	return t.phase
}

// openTail abre o leitor da conversa do registro (Codex e OpenCode; o do Claude é claudeTail).
func (c *chatCoord) openTail(rec agentRecord, o chatBuildOpts) (*claudeTail, *ocTail) {
	if rec.Agent == "opencode" {
		t := newOCTail(rec.SessionID, c.live.deps.ask(rec.Side, rec.distro), o, c.deps.now)
		return t.base(), t
	}
	return newCodexTail(rec.path, o), nil
}

type chatCoord struct {
	mu      sync.Mutex
	prefs   chatPrefs
	readers map[int]*chatReader
	epochs  int64
	deps    chatDeps
	bgSeen  map[int]chatBGLink // por terminal; ver recordFor
	cq      map[int]*cqEntry   // perguntas por terminal (claude_questions_api.go)
	live    *chatLive          // Codex e OpenCode abertos (chat_agents.go); nil = só Claude
}

// chatBGLink: o resultado guardado da procura da sessão em segundo plano de um terminal.
type chatBGLink struct {
	sid string // "" = nenhuma ligação
	at  time.Time
}

const chatBGTTL = 10 * time.Second

func newChatCoord(d chatDeps) *chatCoord {
	c := &chatCoord{readers: map[int]*chatReader{}, bgSeen: map[int]chatBGLink{}, deps: d, prefs: chatPrefs{Default: "terminal"}}
	if d.load != nil {
		if b, ok := d.load(); ok {
			var p chatPrefs
			if json.Unmarshal(b, &p) == nil {
				if chatModeValid(p.Default) {
					c.prefs.Default = p.Default
				}
				c.prefs.Internal = p.Internal
				c.prefs.Questions = p.Questions
				for k, v := range p.Sessions {
					if chatKeyRe.MatchString(k) && chatModeValid(v) {
						if c.prefs.Sessions == nil {
							c.prefs.Sessions = map[string]string{}
						}
						c.prefs.Sessions[k] = v
					}
				}
			}
		}
	}
	return c
}

func (c *chatCoord) saveLocked() error {
	if c.deps.save == nil {
		return nil
	}
	b, _ := json.MarshalIndent(c.prefs, "", "  ")
	return c.deps.save(b)
}

type chatPaneState struct {
	Session string `json:"session"`
	View    string `json:"view"` // "" = segue o padrão
	// Agent: codex ou opencode; ausente = Claude. Neles a sessão pode vir vazia (conversa
	// nova, ou não dá para saber qual é): a janela mostra o motivo.
	Agent string `json:"agent,omitempty"`
}

type chatState struct {
	Default    string                   `json:"default"`
	Internal   bool                     `json:"internal"`
	Questions  bool                     `json:"questions"`
	MaxReaders int                      `json:"max_readers"`
	Panes      map[string]chatPaneState `json:"panes"`
}

// State: os terminais que têm o chat disponível (sessão gravada pelo hook) e a escolha de cada um.
func (c *chatCoord) State() chatState {
	recs := c.deps.records()
	live := map[int]agentRecord{}
	for _, pane := range c.live.panes() {
		own, has := chatRecordFor(recs, pane)
		if rec, ok := c.live.record(pane, own, has, false); ok {
			live[pane] = rec
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st := chatState{Default: c.prefs.Default, Internal: c.prefs.Internal, Questions: c.prefs.Questions, MaxReaders: chatMaxReaders, Panes: map[string]chatPaneState{}}
	seen := map[int]bool{}
	for _, r := range recs {
		if r.Pane < 0 || seen[r.Pane] {
			continue
		}
		seen[r.Pane] = true
		if rec, ok := chatRecordFor(recs, r.Pane); ok {
			if sid := c.bgCachedLocked(r.Pane); sid != "" {
				rec.SessionID = sid // o que o terminal mostra de fato (já confirmado por Poll)
			}
			st.Panes[strconv.Itoa(rec.Pane)] = chatPaneState{Session: rec.SessionID, View: c.prefs.Sessions[rec.SessionID]}
		}
	}
	for pane, l := range c.bgSeen { // terminal sem registro próprio, que mostra uma sessão em segundo plano
		if _, has := st.Panes[strconv.Itoa(pane)]; !has && l.sid != "" && c.deps.now().Sub(l.at) < 6*chatBGTTL {
			st.Panes[strconv.Itoa(pane)] = chatPaneState{Session: l.sid, View: c.prefs.Sessions[l.sid]}
		}
	}
	for pane, rec := range live {
		view := c.prefs.Sessions[rec.SessionID]
		if view == "" {
			view = c.prefs.Sessions[rec.proc]
		}
		if view == "" && rec.state != chatStOK && rec.state != chatStNoFile {
			view = "terminal" // sem conversa para mostrar, o padrão "Chat" não tapa a tela do agente
		}
		st.Panes[strconv.Itoa(pane)] = chatPaneState{Session: rec.SessionID, View: view, Agent: rec.Agent}
	}
	return st
}

func (c *chatCoord) SetDefault(mode string) error {
	if !chatModeValid(mode) {
		return errors.New("modo inválido")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prefs.Default = mode
	return c.saveLocked()
}

func (c *chatCoord) SetInternal(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prefs.Internal = on
	return c.saveLocked()
}

// SetView grava a visão do terminal, lembrada pela sessão do agente do terminal (sobrevive a
// reiniciar o Studio e o host). mode "" volta a seguir o padrão.
func (c *chatCoord) SetView(pane int, mode string) error {
	if mode != "" && !chatModeValid(mode) {
		return errors.New("modo inválido")
	}
	rec, ok := c.recordFor(pane, c.deps.records(), c.deps.now())
	if !ok {
		return errors.New("este terminal não tem uma sessão do agente com conversa gravada")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := []string{rec.SessionID}
	if rec.proc != "" { // Codex e OpenCode: vale também para a próxima conversa deste processo
		if keys = []string{rec.proc}; rec.SessionID != "" {
			keys = append(keys, rec.SessionID)
		}
	}
	if mode == "" {
		for _, k := range keys {
			delete(c.prefs.Sessions, k)
		}
	} else {
		if c.prefs.Sessions == nil {
			c.prefs.Sessions = map[string]string{}
		}
		for len(c.prefs.Sessions)+len(keys) > chatMaxViews {
			for k := range c.prefs.Sessions { // lista cheia: esquece uma qualquer
				delete(c.prefs.Sessions, k)
				break
			}
		}
		for _, k := range keys {
			c.prefs.Sessions[k] = mode
		}
	}
	return c.saveLocked()
}

type chatStats struct {
	Lines   int   `json:"lines"`
	Skipped int   `json:"skipped"`
	ReadKB  int64 `json:"read_kb"`
}

type chatPoll struct {
	State    string     `json:"state"`
	Session  string     `json:"session,omitempty"`
	Epoch    int64      `json:"epoch"`
	Rev      int64      `json:"rev"`
	Reset    bool       `json:"reset"`
	Items    []chatItem `json:"items"`
	Phase    string     `json:"phase,omitempty"`
	HasOlder bool       `json:"has_older"`
	Usage    *chatCtxUsage `json:"usage,omitempty"`
	// Queued: mensagens da pessoa que o Claude ainda não leu (sempre a lista inteira)
	Queued []chatQueued `json:"queued,omitempty"`
	Stats    chatStats  `json:"stats"`
	Agent    string     `json:"agent,omitempty"` // codex | opencode; ausente = Claude
}

type chatPollReq struct {
	Pane    int    `json:"pane"`
	Session string `json:"session"`
	Epoch   int64  `json:"epoch"`
	Since   int64  `json:"since"`
}

func (c *chatCoord) sweepLocked(now time.Time) {
	kept := 0
	for p, r := range c.readers {
		if !r.parked && now.Sub(r.lastPoll) > chatIdle {
			r.parked = true
			c.deps.logf("CHAT leitor guardado pane=%d (parado)", p)
		}
		if r.parked && now.Sub(r.lastPoll) > chatKeep {
			delete(c.readers, p)
			continue
		}
		if r.parked {
			kept++
		}
	}
	for ; kept > chatMaxKept; kept-- {
		old := -1
		for p, r := range c.readers {
			if r.parked && (old < 0 || r.lastPoll.Before(c.readers[old].lastPoll)) {
				old = p
			}
		}
		delete(c.readers, old)
	}
}

// readerFor: o leitor do terminal; woke = estava guardado. ok falso = leitores demais.
func (c *chatCoord) readerFor(pane int, now time.Time) (r *chatReader, woke, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepLocked(now)
	r, had := c.readers[pane]
	if had && !r.parked {
		r.lastPoll = now
		return r, false, true
	}
	live := 0
	for _, r := range c.readers {
		if !r.parked && now.Sub(r.lastPoll) < chatLiveWindow {
			live++
		}
	}
	if live >= chatMaxReaders {
		return nil, false, false
	}
	if had {
		r.parked, r.lastPoll = false, now
		return r, true, true
	}
	r = &chatReader{pane: pane, state: chatStNoSession, lastPoll: now}
	c.readers[pane] = r
	return r, false, true
}

func (c *chatCoord) nextEpoch() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epochs += 1000
	return c.epochs
}

func (c *chatCoord) drop(pane int) {
	c.mu.Lock()
	delete(c.readers, pane)
	c.mu.Unlock()
}

// Poll: lê o que há de novo no transcrito deste terminal e devolve só o que mudou desde req.
func (c *chatCoord) Poll(req chatPollReq) chatPoll {
	now := c.deps.now()
	recs := c.deps.records()
	rec, ok := c.recordFor(req.Pane, recs, now)
	p := c.poll(req, now, recs, rec, ok)
	if ok && !rec.isClaude() {
		p.Agent = rec.Agent
	}
	return p
}

func (c *chatCoord) poll(req chatPollReq, now time.Time, recs []agentRecord, rec agentRecord, ok bool) chatPoll {
	if !ok {
		c.drop(req.Pane)
		st := chatStNoSession
		if chatLooseLive(recs) {
			st = chatStNoTerminal
		}
		return chatPoll{State: st, Items: []chatItem{}, Reset: true}
	}
	r, woke, ok := c.readerFor(req.Pane, now)
	if !ok {
		return chatPoll{State: chatStLimit, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
	}
	c.mu.Lock()
	internal := c.prefs.Internal
	c.mu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	r.started = rec.At
	if woke {
		r.lastTry = time.Time{} // quem abre o chat não espera a próxima tentativa
	}
	agent := ""
	if !rec.isClaude() {
		agent = rec.Agent
	}
	if r.session != rec.SessionID || r.internal != internal || r.agent != agent {
		r.session, r.internal, r.agent, r.tail, r.oc, r.path = rec.SessionID, internal, agent, nil, nil, ""
		r.lastTry = time.Time{}
	}
	if agent != "" && rec.state != chatStOK {
		r.tail, r.oc, r.state = nil, nil, rec.state
		return chatPoll{State: rec.state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
	}
	if r.tail == nil && agent != "" {
		r.path = rec.path
		r.tail, r.oc = c.openTail(rec, chatBuildOpts{Internal: internal})
		r.tail.epoch = c.nextEpoch()
	}
	if r.tail == nil {
		if !r.lastTry.IsZero() && now.Sub(r.lastTry) < chatRetryEvery {
			return chatPoll{State: r.state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
		}
		r.lastTry = now
		path, state := chatResolvePath(rec, c.deps.paths)
		if state == chatStNoFile && chatSwappedFor(rec, recs) {
			state = chatStSwapped
		}
		r.state = state
		if state != chatStOK {
			return chatPoll{State: state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
		}
		r.path = path
		r.tail = newClaudeTail(path, chatBuildOpts{Internal: internal})
		r.tail.epoch = c.nextEpoch()
	}
	_, reloaded, err := r.refresh()
	if err != nil {
		if os.IsNotExist(err) {
			r.tail, r.oc, r.state = nil, nil, chatStNoFile
		} else {
			r.state = chatStError
			c.deps.logf("CHAT erro pane=%d tipo=leitura", req.Pane)
		}
		return chatPoll{State: r.state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
	}
	r.state = chatStOK
	if reloaded {
		c.deps.logf("CHAT leitor pane=%d linhas=%d ignoradas=%d lido=%dKB", req.Pane, r.tail.lines, r.tail.skipped, r.tail.readBytes>>10)
	}
	return chatSnapshot(r, req, false, now)
}

func chatSnapshot(r *chatReader, req chatPollReq, all bool, now time.Time) chatPoll {
	t := r.tail
	full := all || req.Since <= 0 || req.Since > t.rev || req.Epoch != t.epoch || req.Session != r.session
	items := []chatItem{}
	for _, it := range t.items {
		if full || it.Rev > req.Since {
			items = append(items, it)
		}
	}
	older, queued := t.hasOlder(), t.queue
	if r.oc != nil { // a fila do OpenCode vem do banco dele: o que está lá ainda espera
		older = r.oc.hasOlder()
	} else {
		queued = chatQueueAlive(t.queue, t.compact, t.phase, t.lastMod, now, r.started)
	}
	return chatPoll{State: chatStOK, Session: r.session, Epoch: t.epoch, Rev: t.rev, Reset: full, Items: items, Phase: r.phase(),
		HasOlder: older, Usage: t.usage,
		Queued: queued, Stats: chatStats{Lines: t.lines, Skipped: t.skipped, ReadKB: t.readBytes >> 10}}
}

// recordFor: a sessão que este terminal mostra.
//
// Normalmente é o registro do terminal (chatRecordFor). Se esse registro não tem conversa
// em disco (ou não existe) e o terminal tem um Claude anexado a uma sessão em segundo plano
// (agent_bg.go), vale a sessão em segundo plano, que é a que está na tela. A procura é
// guardada por chatBGTTL: nada de ler arquivos a cada consulta.
func (c *chatCoord) recordFor(pane int, recs []agentRecord, now time.Time) (agentRecord, bool) {
	rec, ok := chatRecordFor(recs, pane)
	if live, has := c.live.record(pane, rec, ok, true); has {
		return live, true
	}
	if c.deps.bg.clients == nil {
		return rec, ok
	}
	c.mu.Lock()
	l, seen := c.bgSeen[pane]
	c.mu.Unlock()
	if !seen || now.Sub(l.at) >= chatBGTTL {
		prev := l.sid
		l = chatBGLink{at: now}
		own := false
		if ok {
			_, st := chatResolvePath(rec, c.deps.paths)
			own = st == chatStOK || st == chatStWSLDown || rec.Side == "wsl"
		}
		if !own {
			if sid, found := bgAttachedSession(pane, c.deps.bg); found {
				l.sid = sid
			}
		}
		c.mu.Lock()
		if len(c.bgSeen) > 200 {
			c.bgSeen = map[int]chatBGLink{}
		}
		c.bgSeen[pane] = l
		c.mu.Unlock()
		if l.sid != "" && l.sid != prev {
			c.deps.logf("CHAT pane=%d mostra a sessão em segundo plano %s (terminal sem registro próprio com conversa)", pane, l.sid[:8])
		}
	}
	if l.sid == "" {
		return rec, ok
	}
	if ok && rec.SessionID == l.sid {
		return rec, true
	}
	for _, r := range recs {
		if r.SessionID == l.sid && r.Ended == 0 {
			r.Pane = pane
			return r, true
		}
	}
	return agentRecord{Agent: "claude", SessionID: l.sid, Pane: pane, Side: "windows"}, true
}

// bgCachedLocked (com c.mu): a sessão em segundo plano já ligada a este terminal, sem procurar de novo.
func (c *chatCoord) bgCachedLocked(pane int) string {
	l := c.bgSeen[pane]
	if l.sid != "" && c.deps.now().Sub(l.at) < 6*chatBGTTL {
		return l.sid
	}
	return ""
}

// chatLooseLive: há sessão do agente aberta que o hook gravou sem terminal (pane -1).
func chatLooseLive(recs []agentRecord) bool {
	for _, r := range recs {
		if r.Pane < 0 && r.Ended == 0 && agentSessionIDRe.MatchString(r.SessionID) {
			return true
		}
	}
	return false
}

// chatSwappedFor: o terminal registrou a sessão `rec`, que não tem conversa, e há uma
// sessão mais nova, aberta e sem terminal, na mesma pasta, lado e host. Não dá para
// afirmar que é a deste terminal (não se adivinha); só serve para explicar à pessoa.
func chatSwappedFor(rec agentRecord, recs []agentRecord) bool {
	for _, r := range recs {
		if r.Pane < 0 && r.Ended == 0 && r.SessionID != rec.SessionID && r.At > rec.At && r.Side == rec.Side &&
			r.Host == rec.Host && sameCwd(r.Cwd, rec.Cwd) {
			return true
		}
	}
	return false
}

// Older: lê mais um trecho antigo (rolar para cima) e devolve a lista inteira.
// chatLastMax: quanto da última resposta vai para a janela (o fim dela; a prévia usa 2 linhas).
const chatLastMax = 2000

type chatLast struct {
	State   string `json:"state"`
	Session string `json:"session,omitempty"`
	Text    string `json:"text,omitempty"`
}

// Last: o texto da última resposta do assistente na conversa deste terminal, para a prévia
// da caixa de não lidos (docs/superpowers/specs/2026-12-09-caixa-nao-lidos-design.md).
// Leitura única da cauda: não cria leitor nem conta para o teto. Conteúdo nunca vai para log.
func (c *chatCoord) Last(pane int) chatLast {
	recs := c.deps.records()
	rec, ok := c.recordFor(pane, recs, c.deps.now())
	if !ok {
		return chatLast{State: chatStNoSession}
	}
	r := chatReader{}
	if rec.isClaude() {
		path, st := chatResolvePath(rec, c.deps.paths)
		if st != chatStOK {
			return chatLast{State: st, Session: rec.SessionID}
		}
		r.tail = newClaudeTail(path, chatBuildOpts{})
	} else {
		if rec.state != chatStOK {
			return chatLast{State: rec.state, Session: rec.SessionID}
		}
		r.tail, r.oc = c.openTail(rec, chatBuildOpts{})
	}
	t := r.tail
	if _, _, err := r.refresh(); err != nil {
		if os.IsNotExist(err) {
			return chatLast{State: chatStNoFile, Session: rec.SessionID}
		}
		c.deps.logf("CHAT ultima pane=%d tipo=leitura", pane)
		return chatLast{State: chatStError, Session: rec.SessionID}
	}
	return chatLast{State: chatStOK, Session: rec.SessionID, Text: chatLastText(t.items)}
}

// chatLastText: os blocos de texto da última resposta do assistente que tem texto (o fim, até chatLastMax runas).
func chatLastText(items []chatItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind != "assistant" {
			continue
		}
		var parts []string
		for _, b := range it.Blocks {
			if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text))
			}
		}
		if len(parts) == 0 {
			continue
		}
		r := []rune(strings.Join(parts, "\n\n"))
		if len(r) > chatLastMax {
			r = r[len(r)-chatLastMax:]
		}
		return string(r)
	}
	return ""
}

func (c *chatCoord) Older(pane int) chatPoll {
	c.mu.Lock()
	r := c.readers[pane]
	c.mu.Unlock()
	if r == nil {
		return chatPoll{State: chatStNoSession, Items: []chatItem{}, Reset: true}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tail == nil {
		return chatPoll{State: r.state, Items: []chatItem{}, Reset: true}
	}
	if _, err := r.older(); err != nil {
		c.deps.logf("CHAT erro pane=%d tipo=leitura-antiga", pane)
	}
	return chatSnapshot(r, chatPollReq{Pane: pane}, true, c.deps.now())
}

func (c *chatCoord) Close(pane int) {
	c.mu.Lock()
	r, had := c.readers[pane]
	had = had && !r.parked
	if had {
		r.parked = true
		c.sweepLocked(c.deps.now())
	}
	c.mu.Unlock()
	if had {
		c.deps.logf("CHAT leitor guardado pane=%d", pane)
		// sem nenhum chat aberto ninguém mais varre: solta a memória no prazo
		time.AfterFunc(chatKeep+time.Second, func() {
			c.mu.Lock()
			c.sweepLocked(c.deps.now())
			c.mu.Unlock()
		})
	}
}

// Readers: quantos leitores trabalham (testes e diagnóstico); os guardados ficam de fora.
func (c *chatCoord) Readers() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, r := range c.readers {
		if !r.parked {
			n++
		}
	}
	return n
}

// ---- ligação ao Studio --------------------------------------------------------------

func chatPrefsPath() string { return filepath.Join(dataDir(), "chat-view.json") }

func newHubChat(titles func() map[int]string) *chatCoord {
	c := newChatCoord(chatDeps{
		records: func() []agentRecord { return agentRecordsFor(agentSessionsDir(), settings.hostID()) },
		paths:   defaultChatPathDeps(),
		bg:      defaultBgDeps(),
		now:     time.Now,
		logf:    func(format string, args ...any) { eventsLog.note("studio", format, args...) },
		load: func() ([]byte, bool) {
			b, err := os.ReadFile(chatPrefsPath())
			if err != nil {
				return nil, false
			}
			b = stripBOM(b)
			if !json.Valid(b) {
				if bak, ok := recoverFromBackup(chatPrefsPath(), errors.New("ilegível"), json.Valid); ok {
					return bak, true
				}
				return nil, false
			}
			return b, true
		},
		save: func(b []byte) error { return writeDurableWithBackup(chatPrefsPath(), b) },
	})
	c.live = newChatLive(chatLiveDeps{now: time.Now, titles: titles, ask: ocAskFor, glob: globFiles})
	return c
}

// sendListening: uma leitura em voz alta por vez entre as janelas deste PC (a principal e as dos
// terminais destacados têm perfis WebView2 separados e não se falam sozinhas).
func (h *hub) sendListening(from string) {
	b, err := json.Marshal(map[string]string{"ev": "listening", "from": from})
	if err != nil || len(from) > 64 {
		return
	}
	h.mu.Lock()
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		if !c.phone && c.remote == "" {
			c.enqueue(b)
		}
	}
}

func (s *server) serveChat(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "O chat do agente só existe no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil || h.chat == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	c := h.chat
	path := strings.TrimPrefix(r.URL.Path, "/api/chat")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, c.State())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if path == "/files" || path == "/files/open" || path == "/files/go" { // chat_files.go
		serveChatFiles(w, r, c.deps.paths.runningDistros)
		return
	}
	var body struct {
		chatPollReq
		Mode string `json:"mode"`
		On   bool   `json:"on"`
		From string `json:"from"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	if h.readOnly && (path == "/default" || path == "/internal" || path == "/view" || path == "/questions-enabled") {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var err error
	switch path {
	case "/poll":
		writeJSON(w, http.StatusOK, c.Poll(body.chatPollReq))
		return
	case "/older":
		writeJSON(w, http.StatusOK, c.Older(body.Pane))
		return
	case "/close":
		c.Close(body.Pane)
	case "/last":
		writeJSON(w, http.StatusOK, c.Last(body.Pane))
		return
	case "/menu":
		m, _ := h.currentMenu(body.Pane) // tela rolada: sem a pergunta
		writeJSON(w, http.StatusOK, map[string]any{"menu": m})
		return
	case "/listening":
		h.sendListening(body.From)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	case "/questions":
		writeJSON(w, http.StatusOK, c.Questions(body.Pane))
		return
	case "/questions-enabled":
		err = c.SetQuestions(body.On)
	case "/default":
		err = c.SetDefault(body.Mode)
	case "/internal":
		err = c.SetInternal(body.On)
	case "/view":
		err = c.SetView(body.Pane, body.Mode)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, c.State())
}
