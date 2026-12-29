package main

// pane_clear.go — "Limpar histórico" e "Reiniciar sessão" do terminal.
//
// Limpar histórico: a ponte pede ao host para apagar o histórico do terminal
// (op clear_scrollback, patch 0210; o mesmo ClearScrollback do WezTerm); a
// tela visível fica. O xterm do Studio não guarda histórico (scrollback 0:
// só a tela; o histórico fica no host), então apagar no host apaga em todo
// lugar.
//
// Reiniciar sessão (só quando o Studio sabe a sessão do Claude do terminal):
//   1. digita /exit e espera o processo do agente terminar (até 10 s);
//   2. se não sair, devolve "stuck" e a interface pergunta antes de forçar;
//   3. limpa o terminal (histórico e tela);
//   4. digita `claude --resume <id>` (o comando de Configurações > Sessões)
//      na pasta da sessão.
// Nunca roda sozinho: só pelo clique da pessoa.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var errOldBridge = errors.New("a ponte deste Beth Studio é antiga e não sabe limpar o histórico do host; reinicie o Beth Studio depois de atualizar")

// clearDone entrega o "cleared" (ou o erro) a quem espera. Uma ponte antiga
// responde "bad request: unknown variant `clear_scrollback`" sem id: todos os
// que esperam recebem o erro.
func (h *hub) clearDone(line []byte, ev bridgeEvent) bool {
	var rid string
	if ev.Ev == "cleared" {
		var c struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(line, &c)
		rid = c.RequestID
	} else {
		rid = scrollbackReqFromErr(ev.Message)
	}
	res := ""
	if ev.Ev != "cleared" {
		res = ev.Message
		if strings.Contains(ev.Message, "unknown variant") {
			res = errOldBridge.Error()
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delivered := false
	for id, ch := range h.clearWait {
		if id == rid || (rid == "" && ev.Ev != "cleared") {
			select {
			case ch <- res:
			default:
			}
			delete(h.clearWait, id)
			delivered = true
		}
	}
	return delivered || ev.Ev == "cleared"
}

// clearScrollback apaga o histórico do terminal no host; viewport também
// apaga a tela (menos a linha do cursor, que vai para o topo).
func (h *hub) clearScrollback(pane int, viewport bool, timeout time.Duration) error {
	if h.bridge == nil {
		return errBridgeDown
	}
	rid := fmt.Sprintf("cl%d", time.Now().UnixNano())
	ch := make(chan string, 1)
	h.mu.Lock()
	if h.clearWait == nil {
		h.clearWait = map[string]chan string{}
	}
	h.clearWait[rid] = ch
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clearWait, rid)
		h.mu.Unlock()
	}()
	if err := h.bridge.write(map[string]any{"op": "clear_scrollback", "pane_id": pane, "viewport": viewport, "request_id": rid}); err != nil {
		return err
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case msg := <-ch:
		if msg != "" {
			return errors.New(msg)
		}
		return nil
	case <-t.C:
		return errOldBridge
	}
}

// shellClearCommand: o comando que limpa a tela no shell do terminal (com o
// agente já fora e o shell no prompt).
func shellClearCommand(kind string) string {
	switch kind {
	case "powershell", "pwsh":
		return "Clear-Host"
	case "cmd":
		return "cls"
	}
	return "clear"
}

// cdCommand: entrar na pasta da sessão antes de retomar (o Claude procura a
// sessão pela pasta). "" quando não precisa ou não dá para escrever com segurança.
func cdCommand(kind, cur, dest string) string {
	if dest == "" || sameCwd(cur, dest) || strings.ContainsAny(dest, "\"'`$\r\n\x00") {
		return ""
	}
	wsl := strings.HasPrefix(dest, "/")
	if (kind == "wsl") != wsl {
		return "" // pasta do outro lado (Windows x Linux)
	}
	switch kind {
	case "cmd":
		return `cd /d "` + dest + `"`
	case "powershell", "pwsh":
		return `Set-Location -LiteralPath '` + dest + `'`
	}
	return `cd '` + dest + `'`
}

func (h *hub) paneLite(pane int) (PaneLite, bool) {
	for _, p := range h.sysmonPanes() {
		if p.ID == pane {
			return p, true
		}
	}
	return PaneLite{}, false
}

func (h *hub) sendKeys(pane int, data string) error {
	if h.bridge == nil {
		return errBridgeDown
	}
	return h.bridge.write(map[string]any{"op": "send", "pane_id": pane, "data": data})
}

// restartResult: a resposta do "Reiniciar sessão".
type restartResult struct {
	OK      bool   `json:"ok"`
	Stuck   bool   `json:"stuck,omitempty"` // o agente não saiu: perguntar antes de forçar
	Error   string `json:"error,omitempty"`
	Session string `json:"session,omitempty"`
	Note    string `json:"note,omitempty"`
}

// waitAgentGone: espera o processo do agente terminar.
func waitAgentGone(a paneAgentUse, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if !agentAlive(a) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// restartAgent: o fluxo do "Reiniciar sessão" (ver o topo do arquivo).
func (h *hub) restartAgent(pane int, force, interrupt bool) restartResult {
	u, ok := paneUsage.get(pane)
	if !ok || u.Agent == nil {
		return restartResult{Error: "não achei o agente neste terminal (a leitura é a cada 15 s; tente de novo)"}
	}
	a := *u.Agent
	if !a.Resume || !agentSessionIDRe.MatchString(a.Session) {
		return restartResult{Error: "o Studio não sabe a sessão deste agente para retomar"}
	}
	lite, _ := h.paneLite(pane)
	tmpl := settings.agentResume().Command
	cmd, err := resumeCommandFor(tmpl, a.Session)
	if err != nil {
		return restartResult{Error: err.Error()}
	}
	if a.Agent == "claude" {
		cmd = withClaudeProfile(withSessionName(cmd, lite.Kind, a.Session), lite.Kind, resumeProfile(lite.Kind, a.Session))
	}
	why := fmt.Sprintf("CPU %.0f%%, %d MB", a.CPU, a.Mem>>20)
	h.claims.Mark(a.Session, pane, time.Now()) // entre sair e voltar, ninguém a abre em outro terminal
	if force {
		if err := agentKill(a); err != nil {
			return restartResult{Error: "não consegui encerrar o agente: " + err.Error()}
		}
		lifeLog(fmt.Sprintf("reiniciar sessão: %s (PID %d) encerrado à força a pedido do usuário no terminal #%d", a.Name, a.PID, pane))
		if !waitAgentGone(a, 5*time.Second) {
			return restartResult{Error: "o agente continua aberto mesmo depois de encerrar"}
		}
	} else {
		if interrupt {
			// trabalhando: Esc interrompe a resposta (a pessoa confirmou)
			if err := h.sendKeys(pane, "\x1b"); err != nil {
				return restartResult{Error: err.Error()}
			}
			time.Sleep(700 * time.Millisecond)
		}
		if err := h.sendKeys(pane, "/exit"); err != nil {
			return restartResult{Error: err.Error()}
		}
		time.Sleep(300 * time.Millisecond)
		if err := h.sendKeys(pane, "\r"); err != nil {
			return restartResult{Error: err.Error()}
		}
		if !waitAgentGone(a, 10*time.Second) {
			return restartResult{Stuck: true, Session: a.Session, Error: "o agente não saiu em 10 s"}
		}
	}
	time.Sleep(600 * time.Millisecond) // o shell volta ao prompt
	// A tela pelo shell (apagar a tela só no host deixaria o ConPTY com o
	// cursor noutro lugar e o texto digitado sairia no meio da tela), depois
	// o histórico no host (inclui o que o clear empurrou para cima).
	note := ""
	if err := h.sendKeys(pane, shellClearCommand(lite.Kind)+"\r"); err != nil {
		return restartResult{Error: err.Error()}
	}
	time.Sleep(700 * time.Millisecond)
	if err := h.clearScrollback(pane, false, 2*time.Second); err != nil {
		note = "Limpei só a tela: " + err.Error()
	}
	cur := windowsCwd(lite.CWD)
	if lite.Kind == "wsl" {
		cur = wslLinuxCwd(lite.CWD)
	}
	if cd := cdCommand(lite.Kind, cur, a.Cwd); cd != "" {
		_ = h.sendKeys(pane, cd+"\r")
		time.Sleep(300 * time.Millisecond)
	}
	if err := h.sendKeys(pane, cmd); err != nil {
		return restartResult{Error: err.Error()}
	}
	time.Sleep(300 * time.Millisecond)
	if err := h.sendKeys(pane, "\r"); err != nil {
		return restartResult{Error: err.Error()}
	}
	lifeLog(fmt.Sprintf("reiniciar sessão: sessão %s do %s no terminal #%d (estava com %s)", a.Session, a.Agent, pane, why))
	h.watchAccountCopy(pane, "reiniciar", a.Session)
	return restartResult{OK: true, Session: a.Session, Note: note}
}

// servePaneClear:
//
//	POST /api/pane/clear          {pane_id}                       -> {ok}
//	POST /api/pane/agent-restart  {pane_id, force?, interrupt?}   -> restartResult
//	GET  /api/pane/usage                                           -> {panes}
func (s *server) servePaneClear(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/pane/usage" {
		paneUsage.mu.Lock()
		out := make(map[string]PaneUsage, len(paneUsage.last))
		for k, v := range paneUsage.last {
			out[fmt.Sprint(k)] = v
		}
		paneUsage.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"panes": out})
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
	var body struct {
		PaneID    int  `json:"pane_id"`
		Force     bool `json:"force"`
		Interrupt bool `json:"interrupt"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.PaneID < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	switch r.URL.Path {
	case "/api/pane/clear":
		// Só o histórico. A tela fica: apagá-la no host deixaria o ConPTY com
		// o cursor noutro lugar (o texto seguinte sai no meio da tela), e
		// mandar Ctrl+L ou cls seria digitar no programa que estiver rodando.
		if err := s.hub.clearScrollback(body.PaneID, false, 3*time.Second); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lifeLog(fmt.Sprintf("limpar histórico: terminal #%d", body.PaneID))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "/api/pane/agent-restart":
		writeJSON(w, http.StatusOK, s.hub.restartAgent(body.PaneID, body.Force, body.Interrupt))
	default:
		http.NotFound(w, r)
	}
}
