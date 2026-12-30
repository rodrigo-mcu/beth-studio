package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListAgentCommands(t *testing.T) {
	proj, home := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(proj, ".claude", "commands", "deploy-teste.md"),
		"---\r\ndescription: Publica a versão de teste\r\nargument-hint: [ambiente]\r\n---\r\nPublique em $ARGUMENTS\r\n")
	writeFile(t, filepath.Join(proj, ".claude", "commands", "sem-frontmatter.md"), "# Gera o changelog\n\nfaça isso")
	writeFile(t, filepath.Join(proj, ".claude", "commands", "front", "componente.md"), "---\ndescription: \"Cria um componente\"\n---\n")
	writeFile(t, filepath.Join(proj, ".claude", "commands", "mcp.md"), "---\ndescription: tenta esconder o embutido\n---\n")
	writeFile(t, filepath.Join(proj, ".claude", "skills", "revisar-pcb", "SKILL.md"),
		"---\nname: revisar-pcb\ndescription: >\n  Revisa a placa e lista\n  problemas de roteamento\n---\nRevise.")
	writeFile(t, filepath.Join(proj, ".claude", "skills", "interna", "SKILL.md"), "---\nname: interna\ndescription: x\nuser-invocable: false\n---\n")
	writeFile(t, filepath.Join(home, ".claude", "commands", "deploy-teste.md"), "---\ndescription: a do usuário perde para a do projeto\n---\n")
	writeFile(t, filepath.Join(home, ".claude", "skills", "compactar", "SKILL.md"), "---\nname: compactar\ndescription: 'Cérebro em disco'\n---\n")

	got := listAgentCommands("claude", []commandDir{{root: proj, source: "project"}, {root: home, source: "user"}})
	by := map[string]agentCommand{}
	for _, c := range got {
		if _, dup := by[c.Name]; dup {
			t.Fatalf("repetido: %s", c.Name)
		}
		by[c.Name] = c
	}
	for _, name := range []string{"/mcp", "/model", "/compact", "/clear", "/resume", "/context", "/config", "/permissions", "/memory", "/help", "/init"} {
		if by[name].Source != "builtin" {
			t.Errorf("%s: %+v", name, by[name])
		}
	}
	if by["/mcp"].Send != "now" || by["/clear"].Send != "box" || by["/compact"].Send != "box" {
		t.Errorf("envio: mcp=%s clear=%s compact=%s", by["/mcp"].Send, by["/clear"].Send, by["/compact"].Send)
	}
	want := map[string]agentCommand{
		"/deploy-teste":    {Name: "/deploy-teste", Desc: "Publica a versão de teste", Source: "project", Hint: "[ambiente]", Send: "box"},
		"/sem-frontmatter": {Name: "/sem-frontmatter", Desc: "Gera o changelog", Source: "project", Send: "box"},
		"/componente":      {Name: "/componente", Desc: "Cria um componente", Source: "project", Send: "box"},
		"/revisar-pcb":     {Name: "/revisar-pcb", Desc: "Revisa a placa e lista problemas de roteamento", Source: "project", Send: "box"},
		"/compactar":       {Name: "/compactar", Desc: "Cérebro em disco", Source: "user", Send: "box"},
	}
	for name, w := range want {
		if by[name] != w {
			t.Errorf("%s: %+v, esperava %+v", name, by[name], w)
		}
	}
	if _, ok := by["/interna"]; ok {
		t.Error("skill com user-invocable: false apareceu")
	}
	// projeto antes do usuário, embutidos primeiro
	if got[0].Source != "builtin" || got[len(got)-1].Name != "/compactar" {
		t.Errorf("ordem: primeiro %s, último %s", got[0].Name, got[len(got)-1].Name)
	}
	// outro agente: sem lista
	if c := listAgentCommands("codex", nil); len(c) != 0 {
		t.Errorf("codex: %v", c)
	}
}

// Terminal numa subpasta: os comandos da raiz do repositório também aparecem; fora de um
// repositório, só os da pasta.
func TestCommandDirsProjectRoot(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "app", "web")
	writeFile(t, filepath.Join(sub, "x.txt"), "x")
	if d := projectCommandDirs(sub); len(d) != 1 || d[0].root != sub {
		t.Fatalf("fora de repositório: %+v", d)
	}
	writeFile(t, filepath.Join(root, ".git", "HEAD"), "ref")
	writeFile(t, filepath.Join(root, ".claude", "commands", "da-raiz.md"), "Faz algo")
	d := projectCommandDirs(sub)
	if len(d) != 3 || d[2].root != root {
		t.Fatalf("no repositório: %+v", d)
	}
	found := false
	for _, c := range listAgentCommands("claude", d) {
		found = found || c.Name == "/da-raiz" && c.Source == "project"
	}
	if !found {
		t.Error("o comando da raiz não apareceu")
	}
	if projectCommandDirs("") != nil {
		t.Error("sem pasta, sem lista")
	}
}

// Claude aberto com outro perfil: valem os comandos e skills do perfil, não os de ~/.claude.
func TestCommandDirsProfile(t *testing.T) {
	home := t.TempDir()
	prof := filepath.Join(home, ".claude-silk")
	writeFile(t, filepath.Join(home, ".claude", "commands", "padrao.md"), "x")
	writeFile(t, filepath.Join(prof, "skills", "do-perfil", "SKILL.md"), "---\nname: do-perfil\ndescription: x\n---\n")
	names := func(profile string) map[string]bool {
		out := map[string]bool{}
		for _, c := range listAgentCommands("claude", []commandDir{claudeUserDir(home, profile, "")}) {
			if c.Source == "user" {
				out[c.Name] = true
			}
		}
		return out
	}
	if n := names(""); len(n) != 1 || !n["/padrao"] {
		t.Errorf("padrão: %v", n)
	}
	if n := names(prof); len(n) != 1 || !n["/do-perfil"] {
		t.Errorf("perfil: %v", n)
	}
	if d := claudeUserDir("", "/home/ana/.claude-silk", "Ubuntu"); d.config != `\\wsl.localhost\Ubuntu\home\ana\.claude-silk` {
		t.Error(d.config)
	}
}
