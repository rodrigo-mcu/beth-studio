package main

// hibernate_wire.go — liga "Hibernar agentes parados" (hibernate.go) ao Studio:
// arquivo hibernados.json (gravação durável com .bak), terminais e sessões do hub,
// fila de mensagens, caixa da ponte, transcrito do Claude, digitação pela bridge e a
// API /api/hibernate.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

func hibernatePath() string { return filepath.Join(dataDir(), "hibernados.json") }

const hibTailBytes = 256 << 10

// hibPanes: os terminais da lista do host, com a pasta no formato do lado.
func (h *hub) hibPanes() map[int]hibPaneMeta {
	h.mu.Lock()
	list := h.lastList
	h.mu.Unlock()
	if list == nil {
		return nil
	}
	out := map[int]hibPaneMeta{}
	for _, p := range panesFromList(list) {
		cwd := windowsCwd(p.CWD)
		if p.Kind == "wsl" {
			cwd = wslLinuxCwd(p.CWD)
		}
		out[p.ID] = hibPaneMeta{Kind: p.Kind, Cwd: cwd}
	}
	return out
}

// paneViewed: alguma página mostra o terminal em primeiro plano (janela principal,
// janela destacada, Studio remoto), ou o celular / o Studio remoto o acompanham.
func (h *hub) paneViewed(pane int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.watch[pane] && (!c.bg[pane] || c.phone || c.remote != "") {
			return true
		}
	}
	return false
}

// hibAskRe: o aviso do agente pede uma decisão (permissão, aprovação, escolha).
var hibAskRe = regexp.MustCompile(`(?i)permiss|approv|aprova|\ballow\b|confirm|choose|escolh|needs your`)

// paneWaiting: o aviso do agente (patch 0175) pede uma decisão da pessoa. O sino de
// "terminei" (sem texto) não conta: o turno acabou, e a tela e o transcrito conferem
// se há pedido de permissão aberto.
func (h *hub) paneWaiting(pane int) bool {
	h.mu.Lock()
	msg, ok := h.agents[pane]
	h.mu.Unlock()
	if !ok {
		return false
	}
	var ev struct {
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(msg, &ev) != nil {
		return true // não dá para ler: dúvida
	}
	return hibAskRe.MatchString(ev.Detail)
}

// Viewing: um chat do agente está lendo este terminal agora.
func (c *chatCoord) Viewing(pane int, now time.Time) bool {
	c.mu.Lock()
	r := c.readers[pane]
	c.mu.Unlock()
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return now.Sub(r.lastPoll) < chatLiveWindow
}

// HasSession: há mensagem na fila desta sessão.
func (c *mqCoord) HasSession(sid string) bool {
	if sid == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.f.Queues["sid:"+sid]
	return q != nil && len(q.Items) > 0
}

// pendingForSession: há mensagem guardada (não entregue) para o agente desta sessão
// do Claude, ligado ou ausente.
func (h *ponteHub) pendingForSession(sid string) bool {
	if sid == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, k := range h.known {
		if k.Session == sid && h.boxCallsLocked(id) {
			return true
		}
	}
	for id, a := range h.agents {
		if (a.Session == sid || id == "cc-"+sid) && h.boxCallsLocked(id) {
			return true
		}
	}
	return false
}

func hibOpenRecord(pane int) (agentRecord, bool) {
	return chatRecordFor(agentRecordsFor(agentSessionsDir(), settings.hostID()), pane)
}

// hibDeepCheck: conversa gravada, fim do turno e há quanto tempo nada é gravado.
func hibDeepCheck(pane int, sid string) hibDeep {
	var d hibDeep
	rec, ok := hibOpenRecord(pane)
	if !ok || rec.SessionID != sid {
		return d
	}
	p, st := chatResolvePath(rec, defaultChatPathDeps())
	if st != chatStOK || p == "" {
		return d
	}
	fi, err := os.Stat(p)
	if err != nil {
		return d
	}
	d.HistOK, d.HistSize = true, fi.Size()
	newest := fi.ModTime()
	// subagentes e tarefas da sessão gravam em <sessão>/ ao lado do .jsonl
	n := 0
	_ = filepath.WalkDir(strings.TrimSuffix(p, ".jsonl"), func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if n++; n > 2000 {
			return filepath.SkipAll
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	d.IdleFor = time.Since(newest)
	f, err := os.Open(p)
	if err != nil {
		d.HistOK = false
		return d
	}
	defer f.Close()
	start := int64(0)
	if fi.Size() > hibTailBytes {
		start = fi.Size() - hibTailBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return d
	}
	tail, err := io.ReadAll(io.LimitReader(f, hibTailBytes))
	if err != nil {
		return d
	}
	d.TurnEnded = hibTurnEnded(tail, start == 0)
	return d
}

func newHubHibernate(h *hub) *hibCoord {
	return newHibCoord(hibDeps{
		now:      time.Now,
		settings: settings.hibernate,
		hostID:   settings.hostID,
		panes:    h.hibPanes,
		session: func(pane int) (string, string) {
			r, ok := hibOpenRecord(pane)
			if !ok {
				return "", ""
			}
			return r.SessionID, r.Cwd
		},
		sessionInUse: func(sid string, except int) bool {
			agents, _ := h.paneAgentsNow()
			for _, r := range agentRecordsFor(agentSessionsDir(), settings.hostID()) {
				if r.SessionID == sid && r.Ended == 0 && r.Pane >= 0 && r.Pane != except && agents[r.Pane] != "" {
					return true
				}
			}
			return false
		},
		viewed: func(pane int) bool {
			return h.paneViewed(pane) || (h.chat != nil && h.chat.Viewing(pane, time.Now()))
		},
		waiting: h.paneWaiting,
		queued: func(sid string) bool {
			return h.msgq != nil && h.msgq.HasSession(sid)
		},
		pontePending: ponte.pendingForSession,
		deep:         hibDeepCheck,
		resumeTmpl:   func() string { return settings.agentResume().Command },
		// tela dos terminais que a janela não observa (hibernate_screen.go): a leitura
		// pontual de "procurar também no conteúdo da tela", em ritmo limitado
		readScreens: func(ids []int) map[int]string {
			if len(ids) == 0 { // sem lista lê todos
				return nil
			}
			return h.paneScreensSGR(ids) // com escapes: o esmaecido diz o que é sugestão
		},
		sendLine: func(pane int, text string) error {
			if h.bridge == nil {
				return errBridgeDown
			}
			if err := h.bridge.write(map[string]any{"op": "send", "pane_id": pane, "data": text}); err != nil {
				return err
			}
			stormQuiet.touch(time.Now())
			go func() {
				time.Sleep(300 * time.Millisecond)
				_ = h.bridge.write(map[string]any{"op": "send", "pane_id": pane, "data": "\r"})
			}()
			return nil
		},
		profile: func(kind, sid string) string { return resumeProfile(kind, sid) },
		woke: func(pane int, sid string) {
			h.claims.Mark(sid, pane, time.Now())
			h.watchAccountCopy(pane, "acordar", sid)
		},
		save: func(b []byte) error { return writeDurableWithBackup(hibernatePath(), b) },
		load: func() ([]byte, bool) {
			p := hibernatePath()
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, false
			}
			if !json.Valid(stripBOM(b)) {
				if bak, ok := recoverFromBackup(p, errors.New("ilegível"), json.Valid); ok {
					return bak, true
				}
				return nil, false
			}
			return stripBOM(b), true
		},
		logf: func(format string, args ...any) { eventsLog.note("studio", format, args...) },
		life: lifeLog,
	})
}

// feedHibernate: a leitura de processos (Windows e as distros ligadas). Só vale a
// leitura completa: com um lado faltando, o terminal pareceria sem agente.
func (h *hub) feedHibernate(win []apNode, winOK bool, cmdOf func(pid int) string, linux map[string][]apNode, running int, at time.Time) {
	if h.hib == nil || !winOK || len(linux) != running {
		return
	}
	all := hibProcFacts(win, "windows", cmdOf)
	for _, nodes := range linux {
		for p, v := range hibProcFacts(nodes, "wsl", nil) {
			if old, ok := all[p]; ok {
				old.Count += v.Count
				all[p] = old
				continue
			}
			all[p] = v
		}
	}
	h.hib.ProcsReplace(all, at)
}

func (h *hub) runHibernate(ctx context.Context) {
	if h.hib == nil {
		return
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.hib.Tick()
		}
	}
}

const msgHibBlocked = "Este terminal está hibernado: o Claude sai ou volta agora. Espere ele ficar pronto para digitar (Ctrl+C passa)."

// serveHibernate:
//
//	GET  /api/hibernate                        -> view
//	POST /api/hibernate/report  {panes}        -> view (a janela repete a cada ~1,5 s)
//	POST /api/hibernate/settings {on, minutes, no_claude}
//	POST /api/hibernate/never   {pane, never}
//	POST /api/hibernate/dismiss {pane} | /wake {pane}
func (s *server) serveHibernate(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A hibernação de agentes se configura só no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil || h.hib == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	c := h.hib
	path := strings.TrimPrefix(r.URL.Path, "/api/hibernate")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, c.View())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if h.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		Panes    []hibReport `json:"panes"`
		Pane     int         `json:"pane"`
		Never    bool        `json:"never"`
		On       bool        `json:"on"`
		Minutes  int         `json:"minutes"`
		NoClaude bool        `json:"no_claude"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	var err error
	switch path {
	case "/report":
		c.Report(body.Panes)
	case "/settings":
		err = settings.setHibernate(HibernateSettings{On: body.On, Minutes: body.Minutes, NoClaude: body.NoClaude})
		if err == nil {
			eventsLog.note("studio", "HIBERNA config ligado=%t minutos=%d", body.On, settings.hibernate().Minutes)
		}
	case "/never":
		c.SetNever(body.Pane, body.Never)
	case "/dismiss":
		err = c.Dismiss(body.Pane)
	case "/wake":
		err = c.WakeNow(body.Pane)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, c.View())
}
