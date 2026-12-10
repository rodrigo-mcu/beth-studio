package main

// agent_phase.go — fase do agente (rodando, esperando, pronto) vinda de um
// gancho do Claude e do Codex. Fica desligada até a pessoa ligar em
// Configurações. Sem um aviso recente, a tela continua decidindo.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const agentFaseFlag = "agent-fase"

// agentFaseFreshWaiting: o arquivo some da lista depois deste prazo. A janela
// encurta "rodando" para 45 min; um pedido de permissão pode ficar mais tempo.
const agentFaseFreshWaiting = 2 * time.Hour

func agentFaseFromHook(event, noteType, message string) string {
	switch event {
	case "UserPromptSubmit", "PreToolUse", "PostToolUse":
		return "running"
	case "PermissionRequest":
		return "waiting"
	case "Stop", "SubagentStop":
		return "ready"
	case "Notification":
		blob := strings.ToLower(noteType + " " + message)
		if strings.Contains(blob, "permission") || strings.Contains(blob, "waiting") ||
			strings.Contains(blob, "confirm") || strings.Contains(blob, "approval") ||
			strings.Contains(blob, "permiss") {
			return "waiting"
		}
		return ""
	default:
		return ""
	}
}

func agentFaseEvents(tool string) []string {
	base := []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop"}
	if tool == "claude" {
		return append(base, "Notification", "PermissionRequest")
	}
	return base
}

func agentFaseDir() string { return filepath.Join(ponteDataDir(), "agent-phase") }

type agentFaseReport struct {
	Phase string `json:"phase"`
	At    int64  `json:"at"`
	Tool  string `json:"tool,omitempty"`
	Event string `json:"event,omitempty"`
	Pane  int    `json:"pane"`
}

func agentFaseTool(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "claude", "codex":
		return s
	default:
		return ""
	}
}

// agentFaseMain: gancho do Claude ou do Codex. Não escreve nada (a saída do
// gancho do Codex entra no contexto) e nunca falha o turno.
func agentFaseMain(args []string, in io.Reader) int {
	var input struct {
		Event   string `json:"hook_event_name"`
		Message string `json:"message"`
		Type    string `json:"notification_type"`
		Title   string `json:"title"`
	}
	b, _ := io.ReadAll(io.LimitReader(in, 1<<20))
	_ = json.Unmarshal(b, &input)
	if input.Event == "" {
		return 0
	}
	phase := agentFaseFromHook(input.Event, input.Type, strings.TrimSpace(input.Title+" "+input.Message))
	if phase == "" {
		return 0
	}
	pane, err := strconv.Atoi(strings.TrimSpace(os.Getenv("WEZTERM_PANE")))
	if err != nil || pane < 0 {
		return 0
	}
	tool := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--ferramenta" {
			tool = agentFaseTool(args[i+1])
		}
	}
	data := ponteDataDir()
	host := hostIDIn(data)
	if host == "" {
		return 0
	}
	dir := filepath.Join(data, "agent-phase")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0
	}
	rec := agentFaseReport{Phase: phase, At: time.Now().UnixMilli(), Tool: tool, Event: input.Event, Pane: pane}
	body, err := json.Marshal(rec)
	if err != nil {
		return 0
	}
	_ = writeDurablePerm(agentRecordFile(dir, host, pane), append(body, '\n'), 0o600)
	return 0
}

// agentFaseList: avisos do host atual que ainda estão dentro do prazo longo.
// A janela decide o prazo curto (rodando / esperando).
func agentFaseList() map[string]agentFaseReport {
	out := map[string]agentFaseReport{}
	host := hostIDIn(ponteDataDir())
	if host == "" {
		return out
	}
	dir := agentFaseDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	prefix := strings.TrimSuffix(filepath.Base(agentRecordFile(dir, host, 0)), "-0.json") + "-"
	cut := time.Now().Add(-agentFaseFreshWaiting).UnixMilli()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(b) > 4096 {
			continue
		}
		var rec agentFaseReport
		if json.Unmarshal(b, &rec) != nil {
			continue
		}
		if rec.Pane < 0 || rec.At < cut {
			continue
		}
		switch rec.Phase {
		case "running", "waiting", "ready":
		default:
			continue
		}
		out[strconv.Itoa(rec.Pane)] = rec
	}
	return out
}

func agentFaseCommand(exe string, wsl bool, tool string) string {
	tool = agentFaseTool(tool)
	if wsl {
		return shSingleQuote(windowsPathToWSLMount(exe)) + " " + agentFaseFlag + " --ferramenta " + tool
	}
	return `"` + strings.ReplaceAll(exe, `\`, "/") + `" ` + agentFaseFlag + " --ferramenta " + tool
}

func agentFaseIsOurs(h any) bool {
	m, ok := h.(map[string]any)
	if !ok {
		return false
	}
	cmd, _ := m["command"].(string)
	return strings.Contains(cmd, " "+agentFaseFlag) && strings.Contains(strings.ToLower(cmd), "bethstudio-tool")
}

func agentFaseSpec(exe string, wsl bool, tool string) claudeHookSpec {
	cmd := agentFaseCommand(exe, wsl, tool)
	return claudeHookSpec{
		events: agentFaseEvents(tool),
		isOurs: agentFaseIsOurs,
		entry: func() map[string]any {
			return map[string]any{"type": "command", "command": cmd, "timeout": 8}
		},
	}
}

func agentFaseSetup(ctx context.Context, tool, target, distro, action string) (bool, string, error) {
	tool = agentFaseTool(tool)
	if tool == "" {
		return false, "", errors.New("ferramenta inválida")
	}
	switch action {
	case "add", "remove", "check":
	default:
		return false, "", errors.New("ação inválida")
	}
	if target != "windows" && target != "wsl" {
		return false, "", errors.New("destino inválido")
	}
	exe := ponteToolPath()
	if exe == "" && action == "add" {
		return false, "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
	}
	var path string
	var err error
	switch tool {
	case "claude":
		path, err = ponteHookSettingsPath(ctx, target, distro)
	default:
		home, herr := ponteToolHome(ctx, target, distro)
		if herr != nil {
			return false, "", herr
		}
		path = filepath.Join(home, ".codex", "hooks.json")
	}
	if err != nil {
		return false, "", err
	}
	on, msg, err := claudeHookApply(path, action, agentFaseSpec(exe, target == "wsl", tool))
	if err != nil {
		return false, "", err
	}
	if tool == "codex" && action == "remove" {
		if b, rerr := os.ReadFile(path); rerr == nil && strings.TrimSpace(string(b)) == "{}" {
			_ = os.Remove(path)
		}
	}
	if action == "check" {
		if on {
			msg = "Ligado neste lado."
		} else {
			msg = "Desligado neste lado."
		}
	}
	if action == "add" && tool == "codex" {
		msg += " O Codex pede para revisar e confiar no gancho na primeira vez (/hooks)."
	}
	return on, msg + "\n(" + path + ")", nil
}

func (s *server) serveAgentPhase(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/agent-phase")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, map[string]any{"phases": agentFaseList()})
		return
	}
	if path != "/setup" {
		http.NotFound(w, r)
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
		Tool   string `json:"tool"`
		Target string `json:"target"`
		Distro string `json:"distro"`
		Action string `json:"action"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	on, out, err := agentFaseSetup(r.Context(), body.Tool, body.Target, body.Distro, body.Action)
	resp := map[string]any{"ok": on, "output": out}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}
