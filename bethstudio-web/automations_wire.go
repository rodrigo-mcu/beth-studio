package main

// automations_wire.go — liga as automações agendadas (automations.go) ao Studio:
// arquivo automations.json, terminais e agentes do hub, digitação pela mesma
// ponte da fila de mensagens e a API /api/automations.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func automationsPath() string { return filepath.Join(dataDir(), "automations.json") }

const autoAgentWait = 90 * time.Second

// autoPanesOf: os terminais abertos, com pasta normalizada, agente e espera.
func (h *hub) autoPanes() []autoPane {
	h.mu.Lock()
	list := h.lastList
	waiting := make(map[int]bool, len(h.agents))
	for p := range h.agents {
		waiting[p] = true
	}
	h.mu.Unlock()
	agents, _ := h.paneAgentsNow()
	var out []autoPane
	for _, p := range panesFromList(list) {
		cwd := ""
		switch {
		case p.Kind == "wsl":
			cwd = wslLinuxCwd(p.CWD)
		case windowsShells[p.Kind] != "":
			cwd = windowsCwd(p.CWD)
		}
		out = append(out, autoPane{ID: p.ID, Cwd: cwd, Agent: agents[p.ID], Waiting: waiting[p.ID]})
	}
	return out
}

func (h *hub) pastePrompt(pane int, text string) error {
	if h.bridge == nil {
		return errBridgeDown
	}
	// colagem (bracketed paste) e, um instante depois, Enter: como a fila de mensagens
	if err := h.bridge.write(map[string]any{"op": "paste", "pane_id": pane, "data": text}); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	return h.bridge.write(map[string]any{"op": "send", "pane_id": pane, "data": "\r"})
}

// waitAgent: espera o Studio reconhecer o processo do agente no terminal.
func (h *hub) waitAgentIn(ctx context.Context, pane int, agent string, patience time.Duration) error {
	deadline := time.NewTimer(patience)
	defer deadline.Stop()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		if m, _ := h.paneAgentsNow(); m[pane] == agent {
			// o agente acabou de subir: dá um instante para a caixa de entrada aparecer
			select {
			case <-time.After(4 * time.Second):
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("não apareceu %s no terminal em %d s", agent, int(patience.Seconds()))
		case <-tick.C:
		}
	}
}

func newHubAutomations(h *hub) *autoCoord {
	return newAutoCoord(autoDeps{
		now: time.Now,
		save: func(b []byte) error {
			return writeDurableWithBackup(automationsPath(), b)
		},
		load: func() ([]byte, bool) {
			p := automationsPath()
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
		urgent:   func() bool { return tooManyProcs.Urgent(time.Now()) },
		panes:    h.autoPanes,
		readOnly: func() bool { return h.readOnly },
		launch: func(ctx context.Context, a Automation) (int, error) {
			return h.launch(ctx, Launcher{Name: "automação " + a.Name, ShellID: a.ShellID, Cwd: a.Cwd, Command: autoAgentCommand(a)}, a.Cwd)
		},
		waitAgent: func(ctx context.Context, pane int, agent string) error {
			return h.waitAgentIn(ctx, pane, agent, autoAgentWait)
		},
		paste:    h.pastePrompt,
		precheck: runAutoPrecheck,
		// o log guarda só id, nome, horário e resultado: nunca o prompt nem a saída do precheck
		logf: func(format string, args ...any) { lifeLog(fmt.Sprintf(format, args...)) },
		newID: func() string {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			return hex.EncodeToString(b)
		},
	})
}

// runAutomations: o agendador (um passo a cada autoTick).
func (h *hub) runAutomations(ctx context.Context) {
	t := time.NewTicker(autoTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if c := h.autos; c != nil {
				c.Tick(ctx)
			}
		}
	}
}

// serveAutomations:
//
//	GET  /api/automations                     -> {enabled, max_per_hour, items, history, running, next, shells}
//	POST /api/automations/enabled {enabled, max_per_hour}
//	POST /api/automations/save    {item}      | /delete {id} | /toggle {id,enabled}
//	POST /api/automations/run     {id}        -> executa agora (respeita trava, limite e processos)
//	POST /api/automations/clear-history
func (s *server) serveAutomations(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "As automações só existem no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil || h.autos == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	c := h.autos
	view := func() map[string]any {
		v := c.View()
		return map[string]any{"enabled": v.Enabled, "max_per_hour": v.MaxPerHour, "items": v.Items, "history": v.History,
			"running": v.Running, "next": v.Next, "shells": shellViews(h.shellsList())}
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/automations")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, view())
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
		Item       Automation `json:"item"`
		ID         string     `json:"id"`
		Enabled    bool       `json:"enabled"`
		MaxPerHour int        `json:"max_per_hour"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	var err error
	switch path {
	case "/enabled":
		err = c.SetEnabled(body.Enabled, body.MaxPerHour)
	case "/save":
		_, err = c.Save(body.Item)
	case "/delete":
		err = c.Delete(body.ID)
	case "/toggle":
		err = c.Toggle(body.ID, body.Enabled)
	case "/clear-history":
		err = c.ClearHistory()
	case "/run":
		ctx := context.Background()
		go c.Run(ctx, body.ID, "manual")
		time.Sleep(150 * time.Millisecond) // deixa o "pulada" imediato aparecer na resposta
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, view())
}
