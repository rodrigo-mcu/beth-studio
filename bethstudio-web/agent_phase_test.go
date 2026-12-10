package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentFaseFromHook(t *testing.T) {
	if agentFaseFromHook("PreToolUse", "", "") != "running" {
		t.Fatal("ferramenta")
	}
	if agentFaseFromHook("UserPromptSubmit", "", "") != "running" {
		t.Fatal("prompt")
	}
	if agentFaseFromHook("PermissionRequest", "", "") != "waiting" {
		t.Fatal("permissão")
	}
	if agentFaseFromHook("Stop", "", "") != "ready" {
		t.Fatal("fim")
	}
	if agentFaseFromHook("Notification", "", "task completed") != "" {
		t.Fatal("aviso comum não muda a fase")
	}
	if agentFaseFromHook("Notification", "permission_prompt", "Bash") != "waiting" {
		t.Fatal("aviso de permissão")
	}
	if agentFaseFromHook("SessionStart", "", "") != "" {
		t.Fatal("início de sessão não é fase")
	}
}

func TestAgentFaseGravaELista(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_HOST_ID", "")
	if err := os.WriteFile(filepath.Join(dir, "host.pid"), []byte("5151"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEZTERM_PANE", "7")
	if code := agentFaseMain([]string{"--ferramenta", "claude"}, strings.NewReader(`{"hook_event_name":"PreToolUse"}`)); code != 0 {
		t.Fatal(code)
	}
	got := agentFaseList()
	rec, ok := got["7"]
	if !ok || rec.Phase != "running" || rec.Tool != "claude" || rec.Pane != 7 {
		t.Fatalf("%+v", got)
	}
	agentFaseMain([]string{"--ferramenta", "codex"}, strings.NewReader(`{"hook_event_name":"Notification","message":"task completed"}`))
	if agentFaseList()["7"].Phase != "running" {
		t.Fatal("aviso comum não podia apagar o rodando")
	}
	agentFaseMain([]string{"--ferramenta", "codex"}, strings.NewReader(`{"hook_event_name":"Stop"}`))
	if agentFaseList()["7"].Phase != "ready" || agentFaseList()["7"].Tool != "codex" {
		t.Fatalf("%+v", agentFaseList())
	}
	t.Setenv("WEZTERM_PANE", "")
	agentFaseMain(nil, strings.NewReader(`{"hook_event_name":"PreToolUse"}`))
	if agentFaseList()["7"].Phase != "ready" {
		t.Fatal("sem pane não grava")
	}
}

func TestAgentFaseHookNaoMexeNoRetomar(t *testing.T) {
	raw := []byte(`{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "echo meu"}]}]
  }
}`)
	spec := agentFaseSpec(`C:\Users\Public\BethStudio\bethstudio-tool.exe`, false, "claude")
	out, on, err := claudeHookEdit(raw, "add", spec)
	if err != nil || !on {
		t.Fatal(err, on)
	}
	text := string(out)
	if !strings.Contains(text, "echo meu") || !strings.Contains(text, "agent-fase") || !strings.Contains(text, "PermissionRequest") {
		t.Fatalf("%s", text)
	}
	if strings.Contains(text, "asyncRewake") {
		t.Fatal("este gancho não acorda a sessão")
	}
	back, on, err := claudeHookEdit(out, "remove", spec)
	if err != nil || on {
		t.Fatal(err, on)
	}
	if !strings.Contains(string(back), "echo meu") || strings.Contains(string(back), "agent-fase") {
		t.Fatalf("remove: %s", back)
	}
	codex := agentFaseSpec(`C:\x\bethstudio-tool.exe`, true, "codex")
	if len(codex.events) != 4 {
		t.Fatalf("codex: %v", codex.events)
	}
	if !strings.Contains(codex.entry()["command"].(string), "agent-fase --ferramenta codex") {
		t.Fatal(codex.entry())
	}
}
