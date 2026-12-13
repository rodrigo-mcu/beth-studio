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

	got := listAgentCommands("claude", []commandDir{{proj, "project"}, {home, "user"}})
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
