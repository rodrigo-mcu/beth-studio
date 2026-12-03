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

func TestPonteToolCmdWSL(t *testing.T) {
	cmd, args := ponteToolCmd("cursor", "wsl", `C:\Users\Public\BethStudio\bethstudio-tool.exe`)
	if cmd != "/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe" || strings.Join(args, " ") != "ponte-mcp --lado wsl --ferramenta cursor" {
		t.Fatalf("%s %v", cmd, args)
	}
	if s := ponteToolSnippet("windows", `C:\x\bethstudio-tool.exe`); !strings.Contains(s, `"C:\x\bethstudio-tool.exe" ponte entrar --nome`) {
		t.Fatal(s)
	}
}
