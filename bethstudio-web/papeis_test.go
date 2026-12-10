package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func papeisTestDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", d)
	return d
}

func TestPapeisPadraoDesligadoComModelos(t *testing.T) {
	papeisTestDir(t)
	cfg, err := papeisLoad()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.Note {
		t.Fatal("papéis e nota têm de nascer desligados")
	}
	if len(cfg.Papeis) != 4 || cfg.find("revisor") == nil || cfg.find("documentador") == nil {
		t.Fatalf("modelos: %+v", cfg.Papeis)
	}
	// desligado: o comando passa como veio, sem gravar nada
	got, err := papelAgentCommand("claude", "revisor", `C:\x`, "pwsh")
	if err != nil || got != "claude" {
		t.Fatalf("desligado mudou o comando: %q %v", got, err)
	}
	if papelInstrucaoPara("revisor", "") != "" {
		t.Fatal("instrução com a chave desligada")
	}
}

func TestPapeisNormalize(t *testing.T) {
	out, err := papeisNormalize(papeisConfig{Papeis: []papel{
		{Name: "Revisão de Segurança", Instructions: "a"},
		{ID: "x", Name: "Outro", Instructions: "b"},
		{ID: "x", Name: "Mais um", Instructions: "c"},
	}, Repos: []papelRepo{{}, {Path: `C:\repo`, Text: "t"}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Papeis[0].ID != "revisao-de-seguranca" || out.Papeis[1].ID != "x" || out.Papeis[2].ID == "x" {
		t.Fatalf("ids: %+v", out.Papeis)
	}
	if len(out.Repos) != 1 {
		t.Fatalf("repo vazio devia sumir: %+v", out.Repos)
	}
	if _, err := papeisNormalize(papeisConfig{Papeis: []papel{{Name: "Sem texto"}}}); err == nil {
		t.Fatal("papel sem instruções")
	}
	if _, err := papeisNormalize(papeisConfig{Repos: []papelRepo{{Path: "relativo", Text: "t"}}}); err == nil {
		t.Fatal("pasta relativa")
	}
}

func TestPapelPathUnder(t *testing.T) {
	cases := []struct {
		dir, root string
		want      bool
	}{
		{`C:\mcu\repo\beth`, `c:\MCU\repo`, true},
		{`C:\mcu\repo2`, `C:\mcu\repo`, false},
		{`/mnt/c/mcu/repo/x`, `C:\mcu\repo\`, true},
		{`/home/u/p`, `\\wsl.localhost\Ubuntu\home\u`, true},
		{`file:///C:/mcu/repo`, `C:\mcu\repo`, true},
		{"", `C:\mcu`, false},
	}
	for _, c := range cases {
		if got := papelPathUnder(c.dir, c.root); got != c.want {
			t.Errorf("%q em %q = %v", c.dir, c.root, got)
		}
	}
}

func TestPapelInstrucaoJuntaPapelRepoENota(t *testing.T) {
	cfg := papeisConfig{Enabled: true, Note: true, Papeis: papeisModelos(), Repos: []papelRepo{
		{Path: `C:\mcu\repo`, Text: "Use pt-BR."},
		{Path: `C:\outro`, Text: "não"},
	}}
	got := papelInstrucao(cfg, "testador", `C:\mcu\repo\app`)
	for _, want := range []string{"## Papel: Testador", "Use pt-BR.", `C:\mcu\repo\app\.beth\notas.md`, ".git/info/exclude"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em:\n%s", want, got)
		}
	}
	if strings.Contains(got, "não\n") {
		t.Error("entrou repositório de outra pasta")
	}
	if !strings.Contains(papelInstrucao(cfg, "", "/home/u/p"), "/home/u/p/.beth/notas.md") {
		t.Error("nota no WSL com caminho Linux")
	}
	cfg.Note = false
	if papelInstrucao(cfg, "", `C:\nada`) != "" {
		t.Error("sem papel, repo nem nota: texto vazio")
	}
}

func TestPapelCommandWith(t *testing.T) {
	cases := []struct{ cmd, file, want string }{
		{"claude", `C:\d\i.md`, `claude --append-system-prompt-file "C:\d\i.md"`},
		{"claude --dangerously-skip-permissions", "/mnt/c/d/i.md", `claude --append-system-prompt-file "/mnt/c/d/i.md" --dangerously-skip-permissions`},
		{`C:\bin\codex.exe --full-auto`, `C:\d\i.md`, `C:\bin\codex.exe -c "developer_instructions=Leia o arquivo C:\d\i.md antes de comecar e siga as instrucoes dele durante toda a sessao." --full-auto`},
		{"cursor-agent", `C:\d\i.md`, "cursor-agent"},
		{"gemini", `C:\d\i.md`, "gemini"},
	}
	for _, c := range cases {
		got, err := papelCommandWith(c.cmd, c.file)
		if err != nil || got != c.want {
			t.Errorf("%q: %q %v", c.cmd, got, err)
		}
	}
	if _, err := papelCommandWith("claude", `C:\Users\a$b\i.md`); err == nil {
		t.Error("caminho com $ devia ser recusado")
	}
}

func TestPapelAgentCommandLigadoGravaArquivo(t *testing.T) {
	papeisTestDir(t)
	if _, err := papeisSave(papeisConfig{Enabled: true, Papeis: papeisModelos()}); err != nil {
		t.Fatal(err)
	}
	got, err := papelAgentCommand("claude", "revisor", "", "pwsh")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(got, `"`)
	j := strings.LastIndex(got, `"`)
	if i < 0 || j <= i {
		t.Fatalf("sem caminho: %q", got)
	}
	b, err := os.ReadFile(got[i+1 : j])
	if err != nil || !strings.Contains(string(b), "## Papel: Revisor") {
		t.Fatalf("arquivo do papel: %v %q", err, b)
	}
	// sem papel, sem repo e sem nota: nada a injetar
	if got, _ := papelAgentCommand("codex", "", `C:\x`, "pwsh"); got != "codex" {
		t.Fatalf("sem instrução mudou o comando: %q", got)
	}
	// WSL: caminho Linux
	if runtime.GOOS == "windows" {
		got, _ := papelAgentCommand("claude", "revisor", "/home/u", "wsl.ubuntu")
		if !strings.Contains(got, `"/mnt/`) {
			t.Fatalf("WSL sem /mnt: %q", got)
		}
	}
}

func TestPapelExcludeAdd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "info", "exclude")
	if err := papelExcludeAdd(p); err != nil {
		t.Fatal(err)
	}
	if err := papelExcludeAdd(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Count(string(b), ".beth/") != 1 {
		t.Fatalf("exclude: %q", b)
	}
	q := filepath.Join(t.TempDir(), "exclude")
	_ = os.WriteFile(q, []byte("*.log"), 0o644)
	_ = papelExcludeAdd(q)
	b, _ = os.ReadFile(q)
	if !strings.HasPrefix(string(b), "*.log\n#") {
		t.Fatalf("quebra de linha antes: %q", b)
	}
}

func TestPapelNoteFile(t *testing.T) {
	list := []byte(`{"panes":[
		{"pane_id":1,"cwd":"file://wsl.localhost/Ubuntu/home/u/p","kind":"wsl"},
		{"pane_id":2,"cwd":"/home/u/q","kind":"wsl","wsl":true,"wsl_distro":"Debian"},
		{"pane_id":3,"cwd":"/mnt/k/repo","kind":"wsl","wsl":true,"wsl_distro":"Debian"},
		{"pane_id":4,"cwd":"file:///C:/mcu/repo","kind":"pwsh"}
	]}`)
	want := map[int]string{
		1: `\\wsl.localhost\Ubuntu\home\u\p\.beth\notas.md`,
		2: `\\wsl.localhost\Debian\home\u\q\.beth\notas.md`,
		3: `K:\repo\.beth\notas.md`,
	}
	if runtime.GOOS == "windows" {
		want[4] = `C:\mcu\repo\.beth\notas.md`
	}
	for pane, w := range want {
		got, err := papelNoteFile(list, pane)
		if err != nil || got != w {
			t.Errorf("pane %d: %q %v", pane, got, err)
		}
	}
	if _, err := papelNoteFile(list, 9); err == nil {
		t.Error("pane inexistente")
	}
}

func TestLauncherPapelValidado(t *testing.T) {
	if _, err := cleanLaunchers([]Launcher{{Name: "c", ShellID: "pwsh", Command: "claude", Role: "Revisor!"}}); err == nil {
		t.Fatal("papel inválido aceito")
	}
	out, err := cleanLaunchers([]Launcher{{Name: "c", ShellID: "pwsh", Command: "claude", Role: "revisor"}})
	if err != nil || out[0].Role != "revisor" {
		t.Fatal(out, err)
	}
}
