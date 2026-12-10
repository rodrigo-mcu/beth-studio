package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Registro por clique em Codex, Grok e Cursor, numa pasta de usuário falsa.
func TestPonteSetupToolsAddCheckRemove(t *testing.T) {
	home := t.TempDir()
	old := ponteToolHome
	ponteToolHome = func(ctx context.Context, target, distro string) (string, error) { return home, nil }
	t.Cleanup(func() { ponteToolHome = old })
	if ponteToolPath() == "" {
		// o teste roda sem o bethstudio-tool.exe ao lado: cria um falso
		self, _ := os.Executable()
		p := filepath.Join(filepath.Dir(self), "bethstudio-tool.exe")
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Skip("sem como criar o bethstudio-tool.exe falso")
		}
		t.Cleanup(func() { os.Remove(p) })
	}
	// arquivos que a pessoa já tinha
	mk := func(rel, body string) string {
		p := filepath.Join(home, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	codexCfg := mk(".codex/config.toml", "model = \"gpt-5\"\n\n[mcp_servers.outro]\ncommand = \"x\"\n")
	cursorMCP := mk(".cursor/mcp.json", `{"mcpServers":{"outro":{"command":"y"}}}`)
	ctx := context.Background()
	for _, tool := range []string{"codex", "grok", "cursor"} {
		if on, _, err := ponteSetupTool(ctx, tool, "windows", "", "check"); err != nil || on {
			t.Fatalf("%s antes: %v %v", tool, on, err)
		}
		if on, msg, err := ponteSetupTool(ctx, tool, "windows", "", "add"); err != nil || !on {
			t.Fatalf("%s add: %v %s %v", tool, on, msg, err)
		}
		// duas vezes não duplica
		if _, _, err := ponteSetupTool(ctx, tool, "windows", "", "add"); err != nil {
			t.Fatal(err)
		}
		if on, msg, err := ponteSetupTool(ctx, tool, "windows", "", "check"); err != nil || !on || !strings.Contains(msg, "Registrado neste lado") {
			t.Fatalf("%s check: %v %s %v", tool, on, msg, err)
		}
	}
	b, _ := os.ReadFile(codexCfg)
	if strings.Count(string(b), "[mcp_servers.beth-ponte]") != 1 || !strings.Contains(string(b), `"--ferramenta", "codex"`) || !strings.Contains(string(b), "[mcp_servers.outro]") {
		t.Fatalf("config.toml: %s", b)
	}
	if bak, err := os.ReadFile(codexCfg + ".beth-ponte.bak"); err != nil || strings.Contains(string(bak), "beth-ponte") {
		t.Fatalf("cópia: %s %v", bak, err)
	}
	hb, _ := os.ReadFile(filepath.Join(home, ".codex", "hooks.json"))
	if !strings.Contains(string(hb), "SessionStart") || !strings.Contains(string(hb), "ponte inicio --ferramenta codex") {
		t.Fatalf("codex hooks: %s", hb)
	}
	var cur map[string]any
	cb, _ := os.ReadFile(cursorMCP)
	if json.Unmarshal(cb, &cur) != nil {
		t.Fatalf("mcp.json: %s", cb)
	}
	srv := cur["mcpServers"].(map[string]any)
	if srv["outro"] == nil || srv["beth-ponte"] == nil {
		t.Fatalf("cursor mcp: %s", cb)
	}
	ch, _ := os.ReadFile(filepath.Join(home, ".cursor", "hooks.json"))
	if !strings.Contains(string(ch), `"version": 1`) || !strings.Contains(string(ch), "--formato cursor") {
		t.Fatalf("cursor hooks: %s", ch)
	}
	// Remover desfaz: só a nossa entrada sai
	for _, tool := range []string{"codex", "grok", "cursor"} {
		if _, _, err := ponteSetupTool(ctx, tool, "windows", "", "remove"); err != nil {
			t.Fatalf("%s remove: %v", tool, err)
		}
	}
	b, _ = os.ReadFile(codexCfg)
	if strings.Contains(string(b), "beth-ponte") || string(b) != "model = \"gpt-5\"\n\n[mcp_servers.outro]\ncommand = \"x\"\n" {
		t.Fatalf("config.toml depois de remover: %q", b)
	}
	for _, gone := range []string{".codex/hooks.json", ".grok/hooks/beth-ponte.json", ".cursor/hooks.json"} {
		if _, err := os.Stat(filepath.Join(home, gone)); err == nil {
			t.Fatalf("%s ficou", gone)
		}
	}
	cb, _ = os.ReadFile(cursorMCP)
	if strings.Contains(string(cb), "beth-ponte") || !strings.Contains(string(cb), "outro") {
		t.Fatalf("cursor depois: %s", cb)
	}
	// entrada feita à mão: não mexe
	mk(".grok/config.toml", "[mcp_servers.beth-ponte]\ncommand = \"meu\"\n")
	if _, _, err := ponteSetupTool(ctx, "grok", "windows", "", "add"); err == nil || !strings.Contains(err.Error(), "à mão") {
		t.Fatalf("à mão: %v", err)
	}
	if _, _, err := ponteSetupTool(ctx, "vim", "windows", "", "add"); err == nil {
		t.Fatal("ferramenta desconhecida passou")
	}
}

func TestPonteReadOnlyHints(t *testing.T) {
	want := map[string]bool{"ponte_agentes": true, "ponte_enviar": false, "ponte_aguardar": true, "ponte_estado": true, "ponte_renomear": false}
	seen := map[string]bool{}
	for _, tool := range ponteTools {
		name, _ := tool["name"].(string)
		ann, _ := tool["annotations"].(map[string]any)
		ro, _ := ann["readOnlyHint"].(bool)
		if ro != want[name] {
			t.Fatalf("%s readOnlyHint %v", name, ro)
		}
		seen[name] = true
	}
	if len(seen) != len(want) {
		t.Fatalf("%v", seen)
	}
}

func TestDetectToolMuseAndOpenCode(t *testing.T) {
	if got := detectTool("claude-muse", nil); got != "claude" {
		t.Fatalf("claude-muse: %q", got)
	}
	if got := detectTool("museum catalog", nil); got != "" {
		t.Fatalf("museum: %q", got)
	}
	if got := detectTool("Muse Code", []string{"muse"}); got != "muse" {
		t.Fatalf("muse: %q", got)
	}
	if got := detectTool("", []string{"opencode"}); got != "opencode" {
		t.Fatalf("opencode: %q", got)
	}
}

func TestPonteCLIDetectTool(t *testing.T) {
	t.Setenv("GROK_SESSION_ID", "")
	t.Setenv("MUSE_SESSION_ID", "")
	if ponteCLIDetectTool() != "" {
		t.Fatal(ponteCLIDetectTool())
	}
	t.Setenv("MUSE_SESSION_ID", "m1")
	if ponteCLIDetectTool() != "muse" {
		t.Fatal(ponteCLIDetectTool())
	}
	t.Setenv("GROK_SESSION_ID", "g1")
	if ponteCLIDetectTool() != "grok" {
		t.Fatal(ponteCLIDetectTool())
	}
}

func TestPonteMuseAndOpenCodeEditors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	if _, _, err := ponteMuseMCPEdit([]byte(`{"schema_version":2}`), "add", "x", nil); err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Fatalf("schema: %v", err)
	}
	only, _, err := ponteMuseMCPEdit([]byte(`{"mcpServers":{"beth-ponte":{"command":"C:/x/bethstudio-tool.exe","args":["ponte-mcp"]}}}`), "remove", "", nil)
	if err != nil || len(only) != 0 {
		t.Fatalf("apagar arquivo só nosso: %q %v", only, err)
	}
	kept, _, err := ponteMuseMCPEdit([]byte(`{"schema_version":1,"mcpServers":{"beth-ponte":{"command":"C:/x/bethstudio-tool.exe"}}}`), "remove", "", nil)
	if err != nil || !strings.Contains(string(kept), `"schema_version": 1`) || strings.Contains(string(kept), "beth-ponte") {
		t.Fatalf("schema fica: %s %v", kept, err)
	}
	foreign, _, err := ponteMuseMCPEdit([]byte(`{"schema_version":1,"mcpServers":{"beth-ponte":{"command":"outro"}}}`), "add", "C:/x/bethstudio-tool.exe", []string{"ponte-mcp"})
	if err == nil || foreign != nil || !strings.Contains(err.Error(), "à mão") {
		t.Fatalf("à mão: %v %s", err, foreign)
	}

	home := t.TempDir()
	oldHome, oldPath := ponteToolHome, ponteToolPath
	ponteToolHome = func(ctx context.Context, target, distro string) (string, error) { return home, nil }
	exe := `C:\Users\Public\BethStudio\bethstudio-tool.exe`
	ponteToolPath = func() string { return exe }
	t.Cleanup(func() { ponteToolHome, ponteToolPath = oldHome, oldPath })
	mk := func(rel, body string) {
		t.Helper()
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk(".config/muse/settings.json", `{
  "schema_version": 1,
  "telemetry": true,
  "mcpServers": {"beth-ponte": {"type": "stdio", "command": "C:/Users/Public/BethStudio/bethstudio-tool.exe", "args": ["ponte-mcp", "--ferramenta", "muse"]}},
  "hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "\"C:/Users/Public/BethStudio/bethstudio-tool.exe\" ponte inicio --ferramenta muse", "timeout": 8}]}]}
}`)
	mk(".config/opencode/opencode.jsonc", `{
  // comentario que o gravador não preserva
  "$schema": "https://opencode.ai/config.json",
  "model": "local",
}`)
	ctx := context.Background()
	// Muse já tinha o MCP e só o SessionStart: o Verificar pede o hook do prompt.
	if on, msg, err := ponteSetupTool(ctx, "muse", "windows", "", "check"); err != nil || !on || !strings.Contains(msg, "aviso de início de sessão não está") {
		t.Fatalf("muse antes: %v %s %v", on, msg, err)
	}
	if on, _, err := ponteSetupTool(ctx, "opencode", "windows", "", "check"); err != nil || on {
		t.Fatalf("opencode antes: %v %v", on, err)
	}
	for _, tool := range []string{"muse", "opencode"} {
		if on, _, err := ponteSetupTool(ctx, tool, "windows", "", "add"); err != nil || !on {
			t.Fatalf("%s add: %v %v", tool, on, err)
		}
		if _, _, err := ponteSetupTool(ctx, tool, "windows", "", "add"); err != nil {
			t.Fatal(err)
		}
		if on, msg, err := ponteSetupTool(ctx, tool, "windows", "", "check"); err != nil || !on || !strings.Contains(msg, "Registrado neste lado") {
			t.Fatalf("%s check: %v %s %v", tool, on, msg, err)
		}
	}
	mb, _ := os.ReadFile(filepath.Join(home, ".config", "muse", "settings.json"))
	if !strings.Contains(string(mb), `"telemetry": true`) || !strings.Contains(string(mb), `"schema_version": 1`) ||
		!strings.Contains(string(mb), `"mode": "optional"`) || !strings.Contains(string(mb), `"framing": "line_delimited_json"`) ||
		strings.Count(string(mb), "UserPromptSubmit") != 1 || strings.Count(string(mb), "--so-se-houver") != 1 ||
		strings.Count(string(mb), "SessionStart") != 1 {
		t.Fatalf("muse: %s", mb)
	}
	ob, _ := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.jsonc"))
	if strings.Contains(string(ob), "comentario") || !strings.Contains(string(ob), `"$schema"`) || !strings.Contains(string(ob), `"model": "local"`) ||
		!strings.Contains(string(ob), `"type": "local"`) || !strings.Contains(string(ob), `"startup": 20000`) || !strings.Contains(string(ob), `"execution": 600000`) ||
		strings.Contains(string(ob), `"enabled"`) || strings.Contains(string(ob), `"disabled"`) || strings.Count(string(ob), `"beth-ponte"`) != 1 {
		t.Fatalf("opencode: %s", ob)
	}
	pb, _ := os.ReadFile(filepath.Join(home, ".config", "opencode", "plugins", "beth-ponte.js"))
	if !strings.Contains(string(pb), "beth-ponte-plugin") || !strings.Contains(string(pb), "ponte inicio --ferramenta opencode") ||
		!strings.Contains(string(pb), `--so-se-houver`) || strings.Contains(string(pb), "`") {
		t.Fatalf("plugin: %s", pb)
	}
	if _, _, err := ponteSetupTool(ctx, "muse", "windows", "", "remove"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ponteSetupTool(ctx, "opencode", "windows", "", "remove"); err != nil {
		t.Fatal(err)
	}
	mb, _ = os.ReadFile(filepath.Join(home, ".config", "muse", "settings.json"))
	if strings.Contains(string(mb), "beth-ponte") || !strings.Contains(string(mb), `"telemetry": true`) || !strings.Contains(string(mb), `"schema_version": 1`) {
		t.Fatalf("muse depois: %s", mb)
	}
	ob, _ = os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.jsonc"))
	if strings.Contains(string(ob), "beth-ponte") || !strings.Contains(string(ob), `"model": "local"`) {
		t.Fatalf("opencode depois: %s", ob)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "opencode", "plugins", "beth-ponte.js")); !os.IsNotExist(err) {
		t.Fatalf("plugin ficou: %v", err)
	}

	// entrada antiga do OpenCode fica no formato antigo
	legacy := []byte(`{"$schema":"https://opencode.ai/config.json","model":"z","mcp":{"outro":{"type":"local","command":["y"],"enabled":true},"beth-ponte":{"type":"local","command":["C:/Users/Public/BethStudio/bethstudio-tool.exe","ponte-mcp"],"enabled":false,"timeout":5000}}}`)
	out, _, err := ponteOpenCodeMCPEdit(legacy, "add", exe, []string{"ponte-mcp", "--ferramenta", "opencode"})
	if err != nil || strings.Contains(string(out), `"servers"`) || !strings.Contains(string(out), `"timeout": 600000`) || !strings.Contains(string(out), `"enabled": true`) || !strings.Contains(string(out), `"outro"`) {
		t.Fatalf("legado: %s %v", out, err)
	}
	wsl, wslArgs := ponteToolCmd("opencode", "wsl", exe)
	wslOut, _, err := ponteOpenCodeMCPEdit(nil, "add", wsl, wslArgs)
	if err != nil || !strings.Contains(string(wslOut), "--lado") || !strings.Contains(string(wslOut), "wsl") {
		t.Fatalf("wsl: %s %v", wslOut, err)
	}
	plug := ponteOpenCodePluginSource("/home/u/.local/bin/bethstudio-ponte", "wsl")
	if !strings.Contains(plug, "--lado wsl") || strings.Contains(plug, "`") {
		t.Fatal(plug)
	}
	if _, _, err := ponteOpenCodePluginEdit([]byte("exports.mine = 1\n"), "add", plug); err == nil || !strings.Contains(err.Error(), "à mão") {
		t.Fatalf("plugin à mão: %v", err)
	}
}

func TestPonteRegCheckMuseOpenCode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	write := func(rel, s string) {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".config/muse/settings.json", `{"schema_version":1,"mcpServers":{"beth-ponte":{"command":"/home/u/.local/bin/bethstudio-ponte","args":["ponte-mcp"]}}}`)
	write(".config/opencode/opencode.json", `{"mcp":{"servers":{"beth-ponte":{"type":"local","command":["/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe","ponte-mcp"]}}}}`)
	m := ponteRegCheckSide("wsl", home, true, nil)
	if m["muse"].State != "ok" || m["opencode"].State != "old" {
		t.Fatalf("%+v", m)
	}
	empty := t.TempDir()
	if m := ponteRegCheckSide("windows", empty, false, nil); m["muse"].State != "missing" || m["opencode"].State != "missing" {
		t.Fatalf("faltando: %+v", m)
	}
}

func TestPonteToolCmdWSL(t *testing.T) {
	cmd, args := ponteToolCmd("cursor", "wsl", `C:\Users\Public\BethStudio\bethstudio-tool.exe`)
	if cmd != "/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe" || strings.Join(args, " ") != "ponte-mcp --lado wsl --ferramenta cursor" {
		t.Fatalf("%s %v", cmd, args)
	}
	if s := ponteToolSnippet("windows", `C:\x\bethstudio-tool.exe`); !strings.Contains(s, `"C:\x\bethstudio-tool.exe" ponte entrar --nome`) {
		t.Fatal(s)
	}
}
