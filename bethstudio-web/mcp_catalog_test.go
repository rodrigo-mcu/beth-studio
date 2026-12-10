package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPNormalize(t *testing.T) {
	if _, err := mcpNormalize([]mcpServer{{Name: "beth-ponte", Command: "x"}}); err == nil {
		t.Fatal("beth-ponte")
	}
	if _, err := mcpNormalize([]mcpServer{{Name: "Git Hub", Command: "x"}}); err == nil {
		t.Fatal("espaço")
	}
	got, err := mcpNormalize([]mcpServer{{Name: "github", Command: "npx", Args: []string{"-y", "pkg"}, Env: map[string]string{"TOKEN": "abc"}}})
	if err != nil || got[0].Env["TOKEN"] != "abc" || len(got[0].Args) != 2 {
		t.Fatal(err, got)
	}
}

func TestMCPCatalogNaoPisaNoQueEhDeMao(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	claude := []byte("{\n  \"num\": 1,\n  \"mcpServers\": {\n    \"beth-ponte\": {\"command\": \"ponte\", \"args\": [\"ponte-mcp\"]},\n    \"github\": {\"command\": \"outro\", \"args\": []}\n  }\n}\n")
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), claude, 0o644); err != nil {
		t.Fatal(err)
	}
	codex := []byte("[mcp_servers.github]\ncommand = 'outro'\n")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), codex, 0o644); err != nil {
		t.Fatal(err)
	}
	servers := []mcpServer{{Name: "github", Command: "npx", Args: []string{"-y", "pkg"}, Env: map[string]string{"TOKEN": "segredo"}}}
	lines := mcpApplyAt(home, "windows", "Windows", servers, "add")
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "Claude (Windows): github já existia") || !strings.Contains(text, "Codex (Windows): github já existia") {
		t.Fatalf("%s", text)
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if !strings.Contains(string(b), "beth-ponte") || !strings.Contains(string(b), `"command": "outro"`) {
		t.Fatalf("claude mudou: %s", b)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude.json.beth-mcp.bak")); !os.IsNotExist(err) {
		t.Fatal("não devia copiar um arquivo que não mudou")
	}
	cb, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if string(cb) != string(codex) {
		t.Fatalf("toml mudou: %s", cb)
	}
}

func TestMCPCatalogGravaERemove(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	servers := []mcpServer{{Name: "github", Command: "npx", Args: []string{"-y", "pkg"}, Env: map[string]string{"TOKEN": "segredo"}}}
	lines := mcpApplyAt(home, "windows", "Windows", servers, "add")
	text := strings.Join(lines, "\n")
	for _, want := range []string{"Claude (Windows): github gravado", "Codex (Windows): github gravado", "Grok (Windows): github gravado", "Cursor (Windows): github gravado", "Muse Code (Windows): github gravado", "OpenCode (Windows): github gravado"} {
		if !strings.Contains(text, want) {
			t.Fatalf("falta %s em\n%s", want, text)
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if strings.Contains(string(b), "beth-ponte") || !strings.Contains(string(b), "segredo") {
		t.Fatalf("claude: %s", b)
	}
	toml, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if !strings.Contains(string(toml), "# bethstudio-mcp-begin github") || !strings.Contains(string(toml), "segredo") {
		t.Fatalf("toml: %s", toml)
	}
	muse, _ := os.ReadFile(filepath.Join(home, ".config", "muse", "settings.json"))
	if !strings.Contains(string(muse), "line_delimited_json") || !strings.Contains(string(muse), `"schema_version": 1`) {
		t.Fatalf("muse: %s", muse)
	}
	oc, _ := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.jsonc"))
	if !strings.Contains(string(oc), `"type": "local"`) || strings.Contains(string(oc), `"enabled"`) {
		t.Fatalf("opencode: %s", oc)
	}
	again := mcpApplyAt(home, "windows", "Windows", servers, "add")
	if strings.Contains(strings.Join(again, "\n"), "gravado") {
		t.Fatalf("segunda aplicação não devia regravar: %s", again)
	}
	removed := strings.Join(mcpApplyAt(home, "windows", "Windows", servers, "remove"), "\n")
	if !strings.Contains(removed, "Claude (Windows): github removido") || !strings.Contains(removed, "Codex (Windows): github removido") {
		t.Fatalf("%s", removed)
	}
	left, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if strings.Contains(string(left), "github") {
		t.Fatalf("toml ainda tem github: %s", left)
	}
}

func TestMCPCatalogCopiaOArquivoQueJaExistia(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	dir := filepath.Join(home, ".grok")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	orig := []byte("model = \"x\"\n")
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), orig, 0o644); err != nil {
		t.Fatal(err)
	}
	servers := []mcpServer{{Name: "linear", Command: "linear", Args: []string{}}}
	mcpApplyAt(home, "windows", "Windows", servers, "add")
	bak, err := os.ReadFile(filepath.Join(dir, "config.toml.beth-mcp.bak"))
	if err != nil || string(bak) != string(orig) {
		t.Fatalf("cópia: %q %v", bak, err)
	}
	mcpApplyAt(home, "windows", "Windows", servers, "remove")
	left, _ := os.ReadFile(filepath.Join(dir, "config.toml"))
	if !strings.Contains(string(left), "model") || strings.Contains(string(left), "linear") {
		t.Fatalf("depois de tirar: %s", left)
	}
}
