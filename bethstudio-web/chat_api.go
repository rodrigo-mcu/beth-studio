package main

// chat_api.go — chat nativo (fase 1): a visão de conversa de um terminal de agente, lida do
// transcrito do Claude. Opcional: o padrão é "Só terminal" e, sem ninguém pedindo, nenhum
// leitor existe (custo zero). Cada leitor só vive enquanto a janela o consulta (terminal
// visível em modo chat/os dois); parado por 30 s, é descartado.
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
	chatLiveWindow = 10 * time.Second // leitor consultado há menos que isto conta para o teto
	chatRetryEvery = 5 * time.Second  // de quanto em quanto tempo procurar um arquivo que não existia
	chatMaxViews   = 500
)

func chatModeValid(m string) bool { return m == "terminal" || m == "chat" || m == "both" }

type chatPrefs struct {
	Default  string            `json:"default"`
	Internal bool              `json:"internal"`
	Sessions map[string]string `json:"sessions,omitempty"` // id da sessão do agente -> modo
}

type chatDeps struct {
	records func() []agentRecord
	paths   chatPathDeps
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
	lastPoll time.Time
	lastTry  time.Time
}

type chatCoord struct {
	mu      sync.Mutex
	prefs   chatPrefs
	readers map[int]*chatReader
	epochs  int64
	deps    chatDeps
}

func newChatCoord(d chatDeps) *chatCoord {
	c := &chatCoord{readers: map[int]*chatReader{}, deps: d, prefs: chatPrefs{Default: "terminal"}}
	if d.load != nil {
		if b, ok := d.load(); ok {
			var p chatPrefs
			if json.Unmarshal(b, &p) == nil {
				if chatModeValid(p.Default) {
					c.prefs.Default = p.Default
				}
				c.prefs.Internal = p.Internal
				for k, v := range p.Sessions {
					if agentSessionIDRe.MatchString(k) && chatModeValid(v) {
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
}

type chatState struct {
	Default    string                   `json:"default"`
	Internal   bool                     `json:"internal"`
	MaxReaders int                      `json:"max_readers"`
	Panes      map[string]chatPaneState `json:"panes"`
}

// State: os terminais que têm o chat disponível (sessão gravada pelo hook) e a escolha de cada um.
func (c *chatCoord) State() chatState {
	recs := c.deps.records()
	c.mu.Lock()
	defer c.mu.Unlock()
	st := chatState{Default: c.prefs.Default, Internal: c.prefs.Internal, MaxReaders: chatMaxReaders, Panes: map[string]chatPaneState{}}
	seen := map[int]bool{}
	for _, r := range recs {
		if r.Pane < 0 || seen[r.Pane] {
			continue
		}
		seen[r.Pane] = true
		if rec, ok := chatRecordFor(recs, r.Pane); ok {
			st.Panes[strconv.Itoa(rec.Pane)] = chatPaneState{Session: rec.SessionID, View: c.prefs.Sessions[rec.SessionID]}
		}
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
	rec, ok := chatRecordFor(c.deps.records(), pane)
	if !ok {
		return errors.New("este terminal não tem uma sessão do agente com conversa gravada")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if mode == "" {
		delete(c.prefs.Sessions, rec.SessionID)
	} else {
		if c.prefs.Sessions == nil {
			c.prefs.Sessions = map[string]string{}
		}
		if len(c.prefs.Sessions) >= chatMaxViews {
			for k := range c.prefs.Sessions { // lista cheia: esquece uma qualquer
				delete(c.prefs.Sessions, k)
				break
			}
		}
		c.prefs.Sessions[rec.SessionID] = mode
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
	Stats    chatStats  `json:"stats"`
}

type chatPollReq struct {
	Pane    int    `json:"pane"`
	Session string `json:"session"`
	Epoch   int64  `json:"epoch"`
	Since   int64  `json:"since"`
}

func (c *chatCoord) sweepLocked(now time.Time) {
	for p, r := range c.readers {
		if now.Sub(r.lastPoll) > chatIdle {
			delete(c.readers, p)
			c.deps.logf("CHAT leitor fechado pane=%d (parado)", p)
		}
	}
}

func (c *chatCoord) readerFor(pane int, now time.Time) (*chatReader, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepLocked(now)
	if r, ok := c.readers[pane]; ok {
		return r, true
	}
	live := 0
	for _, r := range c.readers {
		if now.Sub(r.lastPoll) < chatLiveWindow {
			live++
		}
	}
	if live >= chatMaxReaders {
		return nil, false
	}
	r := &chatReader{pane: pane, state: chatStNoSession}
	c.readers[pane] = r
	return r, true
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
	rec, ok := chatRecordFor(c.deps.records(), req.Pane)
	if !ok {
		c.drop(req.Pane)
		return chatPoll{State: chatStNoSession, Items: []chatItem{}, Reset: true}
	}
	r, ok := c.readerFor(req.Pane, now)
	if !ok {
		return chatPoll{State: chatStLimit, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
	}
	c.mu.Lock()
	internal := c.prefs.Internal
	c.mu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastPoll = now
	if r.session != rec.SessionID || r.internal != internal {
		r.session, r.internal, r.tail, r.path = rec.SessionID, internal, nil, ""
		r.lastTry = time.Time{}
	}
	if r.tail == nil {
		if !r.lastTry.IsZero() && now.Sub(r.lastTry) < chatRetryEvery {
			return chatPoll{State: r.state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
		}
		r.lastTry = now
		path, state := chatResolvePath(rec, c.deps.paths)
		r.state = state
		if state != chatStOK {
			return chatPoll{State: state, Session: rec.SessionID, Items: []chatItem{}, Reset: true}
		}
		r.path = path
		r.tail = newClaudeTail(path, chatBuildOpts{Internal: internal})
		r.tail.epoch = c.nextEpoch()
	}
	_, reloaded, err := r.tail.refresh()
	if err != nil {
		if os.IsNotExist(err) {
			r.tail, r.state = nil, chatStNoFile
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
	return chatSnapshot(r, req, false)
}

func chatSnapshot(r *chatReader, req chatPollReq, all bool) chatPoll {
	t := r.tail
	full := all || req.Since <= 0 || req.Since > t.rev || req.Epoch != t.epoch || req.Session != r.session
	items := []chatItem{}
	for _, it := range t.items {
		if full || it.Rev > req.Since {
			items = append(items, it)
		}
	}
	return chatPoll{State: chatStOK, Session: r.session, Epoch: t.epoch, Rev: t.rev, Reset: full, Items: items, Phase: t.phase,
		HasOlder: t.hasOlder(), Stats: chatStats{Lines: t.lines, Skipped: t.skipped, ReadKB: t.readBytes >> 10}}
}

// Older: lê mais um trecho antigo (rolar para cima) e devolve a lista inteira.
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
	if _, err := r.tail.older(); err != nil {
		c.deps.logf("CHAT erro pane=%d tipo=leitura-antiga", pane)
	}
	return chatSnapshot(r, chatPollReq{Pane: pane}, true)
}

func (c *chatCoord) Close(pane int) {
	c.mu.Lock()
	_, had := c.readers[pane]
	delete(c.readers, pane)
	c.mu.Unlock()
	if had {
		c.deps.logf("CHAT leitor fechado pane=%d", pane)
	}
}

// Readers: quantos leitores existem (testes e diagnóstico).
func (c *chatCoord) Readers() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.readers)
}

// ---- ligação ao Studio --------------------------------------------------------------

func chatPrefsPath() string { return filepath.Join(dataDir(), "chat-view.json") }

func newHubChat() *chatCoord {
	return newChatCoord(chatDeps{
		records: func() []agentRecord { return agentRecordsFor(agentSessionsDir(), settings.hostID()) },
		paths:   defaultChatPathDeps(),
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
	var body struct {
		chatPollReq
		Mode string `json:"mode"`
		On   bool   `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	if h.readOnly && (path == "/default" || path == "/internal" || path == "/view") {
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
