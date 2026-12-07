package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// O texto que estava gravado no ~/.claude.json do WSL em 2026-12-03 (o
// lançador com todas as variáveis expandidas para vazio pelo shell do wsl.exe).
const ponteBrokenLauncherArg = "src=; shift\nd=; [ -n \"\" ] || d=/home/rodrigo/.cache; d=/bethstudio-ponte\nh=\nb=/ponte-\n" +
	"if [ -n \"\" ] && { [ -x \"\" ] || { mkdir -p \"\" && cp \"\" \".12345\" && chmod 755 \".12345\" && mv -f \".12345\" \"\"; }; }; then\n" +
	"  ls -1t \"\" | grep '^ponte-[0-9a-f]*$' | grep -v \"^ponte-$\" | tail -n +4 | while read -r o; do rm -f \"/\"; done\n" +
	"  exec \"\" \"\"\nfi\nrm -f \".12345\"\nexec \"\" \"\""

// Nenhum registro que o Studio grava tem $ ou crase: Claude (Windows, WSL pelo
// interop e WSL pelo servidor Linux) e Codex/Grok/Cursor nos dois lados.
func TestPonteRegistrationsHaveNoDollar(t *testing.T) {
	tool := `C:\Users\Public\BethStudio\bethstudio-tool.exe`
	check := func(what, s string) {
		t.Helper()
		// "$schema" é chave de JSON do OpenCode, não expansão de shell.
		s = strings.ReplaceAll(s, `"$schema"`, `"schema"`)
		if strings.ContainsAny(s, "$`") {
			t.Fatalf("%s tem $ ou crase: %q", what, s)
		}
	}
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	lin := filepath.Join(dir, "bethstudio-ponte-linux-amd64")
	oldLin := ponteLinuxPath
	ponteLinuxPath = func() string { return lin }
	t.Cleanup(func() { ponteLinuxPath = oldLin })
	for _, linux := range []bool{false, true} {
		if err := settings.setPonte(PonteSettings{Enabled: true, WSLLinux: linux}); err != nil {
			t.Fatal(err)
		}
		win, wsl, wslPush, winPush := ponteCommands(tool)
		for _, c := range []string{win, wsl, wslPush, winPush} {
			check("comando do Claude", c)
		}
		// ponte v2: instala o programa Linux e registra ~/.local/bin/bethstudio-ponte direto
		if linux && (!strings.Contains(wsl, ponteInstallerName) || !strings.Contains(wsl, "-- ~/.local/bin/bethstudio-ponte ponte-mcp --lado wsl") || strings.Contains(wsl, "sh -c")) {
			t.Fatalf("modo Linux sem o programa instalado: %s", wsl)
		}
	}
	for _, ft := range ponteOtherTools {
		for _, side := range []string{"windows", "wsl"} {
			cmd, args := ponteToolCmd(ft.ID, side, tool)
			check(ft.ID+" "+side+" comando", cmd)
			for _, a := range args {
				check(ft.ID+" "+side+" argumento", a)
			}
			check(ft.ID+" "+side+" hook", ponteToolHookCmd(ft.ID, side, tool))
			check(ft.ID+" "+side+" manual", ponteToolManual(ft.ID, side, tool))
		}
	}
	if err := ponteArgsLiteral("/mnt/c/Users/a$b/x"); err == nil {
		t.Fatal("caminho com $ passou")
	}
}

func TestPonteDiagnoseEntry(t *testing.T) {
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	broken := ponteMCPEntry{Command: "sh", Args: []string{"-c", ponteBrokenLauncherArg, "bethstudio-ponte",
		"/mnt/c/Users/Public/BethStudio/bethstudio-ponte-linux-amd64", "ponte-mcp", "--lado", "wsl"},
		Env: map[string]string{"BETHSTUDIO_PONTE_DIR": "/mnt/c/Users/u/AppData/Roaming/bethstudio"}}
	good := ponteMCPEntry{Command: "sh", Args: []string{"/mnt/c/Users/u/AppData/Roaming/bethstudio/bethstudio-ponte-launch.sh",
		"/mnt/c/Users/Public/BethStudio/bethstudio-ponte-linux-amd64", "ponte-mcp", "--lado", "wsl"},
		Env: map[string]string{"BETHSTUDIO_PONTE_DIR": "/mnt/c/Users/u/AppData/Roaming/bethstudio"}}
	intactOld := ponteMCPEntry{Command: "sh", Args: []string{"-c", "src=$1; shift\nexec \"$src\" \"$@\"", "bethstudio-ponte", "/x", "ponte-mcp"}}
	winOK := ponteMCPEntry{Type: "stdio", Command: `C:\Users\Public\BethStudio\bethstudio-tool.exe`, Args: []string{"ponte-mcp"}}
	cases := []struct {
		name   string
		e      ponteMCPEntry
		exists func(string) bool
		want   string // trecho do problema ("" = bom)
	}{
		{"o estragado de 03/12", broken, yes, `exec ""`},
		{"o novo", good, yes, ""},
		{"o novo sem o lançador", good, func(p string) bool { return !strings.HasSuffix(p, ".sh") }, "o lançador do registro não existe"},
		{"o novo sem o servidor", good, func(p string) bool { return strings.HasSuffix(p, ".sh") }, "o servidor da ponte do registro não existe"},
		{"forma antiga inteira", intactOld, yes, "forma antiga"},
		{"Windows bom", winOK, yes, ""},
		{"Windows sem o programa", winOK, no, "o comando do registro não existe"},
		{"comando vazio", ponteMCPEntry{}, yes, "comando do servidor está vazio"},
		{"argumento vazio", ponteMCPEntry{Command: "/usr/bin/x", Args: []string{"ponte-mcp", ""}}, yes, "argumento vazio"},
		{"cifrão", ponteMCPEntry{Command: "/usr/bin/x", Args: []string{"$HOME/x"}}, yes, "$"},
		{"variável vazia", ponteMCPEntry{Command: "/usr/bin/x", Env: map[string]string{"BETHSTUDIO_PONTE_DIR": ""}}, yes, "BETHSTUDIO_PONTE_DIR"},
	}
	for _, c := range cases {
		got := ponteDiagnoseEntry(c.e, c.exists)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q (esperava %q)", c.name, got, c.want)
		}
	}
}

func TestPonteReadMCPEntryAndWSLPaths(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".claude.json")
	if _, found, err := ponteReadMCPEntry(p); found || err != nil {
		t.Fatalf("sem arquivo: %v %v", found, err)
	}
	doc := map[string]any{
		"numStartups": 3,
		"mcpServers": map[string]any{
			"outro":      map[string]any{"command": "x"},
			"beth-ponte": map[string]any{"type": "stdio", "command": "sh", "args": []string{"-c", ponteBrokenLauncherArg, "bethstudio-ponte"}, "env": map[string]string{"A": "b"}},
		},
	}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	e, found, err := ponteReadMCPEntry(p)
	if err != nil || !found || e.Command != "sh" || len(e.Args) != 3 || e.Env["A"] != "b" {
		t.Fatalf("%+v %v %v", e, found, err)
	}
	if !strings.Contains(ponteDiagnoseEntry(e, nil), `exec ""`) {
		t.Fatal("não acusou o estragado lido do arquivo")
	}
	for in, want := range map[string]string{"/mnt/c/Users/x/a.sh": `C:\Users\x\a.sh`, "/mnt/d": `D:\`, "/mnt/wsl/x": "", "/home/u": ""} {
		if got := ponteWSLMountToWindows(in); got != want {
			t.Errorf("%s -> %q, esperava %q", in, got, want)
		}
	}
}

// "Registrar de novo" no WSL: vai por wsl.exe --exec (sem o shell do wsl.exe),
// grava o lançador, guarda a cópia do .claude.json e registra só caminhos
// literais. O script gerado roda num sh de verdade com um claude falso; e,
// para provar que não depende do --exec, também passado por um shell de fora
// entre aspas duplas (o que o wsl.exe fazia).
func TestPonteSetupWSLAddRepairs(t *testing.T) {
	sh := needSh(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true, WSLLinux: true}); err != nil {
		t.Fatal(err)
	}
	oldTool, oldLin, oldRun := ponteToolPath, ponteLinuxPath, ponteRun
	t.Cleanup(func() { ponteToolPath, ponteLinuxPath, ponteRun = oldTool, oldLin, oldRun })
	ponteToolPath = func() string { return `C:\Users\Public\BethStudio\bethstudio-tool.exe` }
	ponteLinuxPath = func() string { return `C:\Users\Public\BethStudio\bethstudio-ponte-linux-amd64` }
	// ponte v2: primeiro o instalador do programa Linux (wsl.exe --exec sh
	// <instalador> <programa> <pasta>), depois o `claude mcp add` com o caminho
	// que ele devolveu
	var calls [][]string
	ponteRun = func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, append([]string{name}, args...))
		if len(calls) == 1 {
			return "Programa da ponte instalado: /home/u/.local/bin/bethstudio-ponte\nBETHSTUDIO_PONTE_BIN=/home/u/.local/bin/bethstudio-ponte", nil
		}
		return "", nil
	}
	ponteRegSet("wsl", "Debian", "estragado")
	ok, out, err := ponteSetup(context.Background(), "wsl", "Debian", "add")
	if !ok || err != nil || !strings.Contains(out, "Programa da ponte instalado") || strings.Contains(out, "BETHSTUDIO_PONTE_BIN") {
		t.Fatalf("add: %v %q %v", ok, out, err)
	}
	if len(calls) != 2 {
		t.Fatalf("chamadas: %q", calls)
	}
	inst := calls[0]
	wantInst := []string{"wsl.exe", "-d", "Debian", "--exec", "sh", windowsPathToWSLMount(dir) + "/" + ponteInstallerName,
		"/mnt/c/Users/Public/BethStudio/bethstudio-ponte-linux-amd64", windowsPathToWSLMount(dir)}
	if strings.Join(inst, "|") != strings.Join(wantInst, "|") {
		t.Fatalf("instalador:\n%q\nesperado\n%q", inst, wantInst)
	}
	gotArgs := calls[1]
	if len(gotArgs) != 7 || gotArgs[0] != "wsl.exe" || gotArgs[3] != "--exec" || gotArgs[4] != "bash" || gotArgs[5] != "-lic" {
		t.Fatalf("chamada do wsl.exe: %q", gotArgs)
	}
	if len(ponteRegList()) != 0 {
		t.Fatalf("o aviso não saiu depois do reparo: %+v", ponteRegList())
	}
	if b, err := os.ReadFile(filepath.Join(dir, ponteInstallerName)); err != nil || string(b) != ponteLinuxInstaller {
		t.Fatalf("instalador não gravado na pasta de dados: %v", err)
	}
	script := gotArgs[6]
	if strings.Contains(script, "BETHSTUDIO_PONTE_DIR") || strings.Contains(script, "bethstudio-tool") {
		t.Fatalf("registro v2 com variável ou .exe: %s", script)
	}
	wantReg := []string{"mcp", "add", "--scope", "user", "beth-ponte", "--", "/home/u/.local/bin/bethstudio-ponte", "ponte-mcp", "--lado", "wsl"}
	run := func(how string, wrap func(string) []string) {
		t.Helper()
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"x":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		logf := filepath.ToSlash(filepath.Join(home, "claude-args"))
		// claude falso: um script no PATH que só grava os argumentos do "add"
		bin := filepath.Join(home, "bin")
		_ = os.MkdirAll(bin, 0o755)
		fake := "#!/bin/sh\n[ \"$2\" = add ] || exit 0\nfor a in \"$@\"; do printf '%s\\0' \"$a\"; done > '" + logf + "'\n"
		if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		c := exec.Command(sh, wrap(script)...)
		c.Env = append(os.Environ(), "HOME="+filepath.ToSlash(home), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", how, err, out)
		}
		b, err := os.ReadFile(logf)
		if err != nil {
			t.Fatalf("%s: o claude falso não foi chamado: %s", how, out)
		}
		args := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
		if strings.Join(args, "\n|") != strings.Join(wantReg, "\n|") {
			t.Fatalf("%s: registro\n%q\nesperado\n%q", how, args, wantReg)
		}
		baks, _ := filepath.Glob(filepath.Join(home, ".claude.json.antes-ponte-*"))
		if len(baks) != 1 {
			t.Fatalf("%s: cópia de segurança: %v (%s)", how, baks, out)
		}
	}
	run("--exec", func(s string) []string { return []string{"-c", s} })
	run("shell de fora (sem --exec)", func(s string) []string {
		return []string{"-c", `sh -c "` + strings.ReplaceAll(s, `"`, `\"`) + `"`}
	})
}

// Verificar: com o registro estragado gravado, a tela recebe o problema e o
// Studio guarda o aviso; o `claude mcp get` não roda.
func TestPonteCheckReportsBrokenRegistration(t *testing.T) {
	startPonteStudio(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	doc := map[string]any{"mcpServers": map[string]any{"beth-ponte": map[string]any{"command": "sh", "args": []string{"-c", ponteBrokenLauncherArg}}}}
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(cfg, ".claude.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	oldRun := ponteRun
	t.Cleanup(func() { ponteRun = oldRun; ponteRegClear("windows", "") })
	ponteRun = func(context.Context, string, ...string) (string, error) {
		t.Error("não devia rodar nada com o registro estragado")
		return "", nil
	}
	post := func(path string, body map[string]any) map[string]any {
		bs, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", ponteAddr.url+"/api/ponte"+path, bytes.NewReader(bs))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(tokenHeader, ponteAddr.tok)
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	r := post("/setup", map[string]any{"target": "windows", "action": "check"})
	if r["ok"] != false || !strings.Contains(r["problem"].(string), `exec ""`) {
		t.Fatalf("check: %+v", r)
	}
	req, _ := http.NewRequest("GET", ponteAddr.url+"/api/ponte/registro", nil)
	req.Header.Set(tokenHeader, ponteAddr.tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var reg struct {
		Problems []ponteRegProblem `json:"problems"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&reg)
	if len(reg.Problems) != 1 || reg.Problems[0].Target != "windows" {
		t.Fatalf("aviso: %+v", reg)
	}
}

func TestPonteBackupClaudeJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".claude.json")
	if msg := ponteBackupClaudeJSON(p); msg != "" {
		t.Fatalf("sem arquivo: %q", msg)
	}
	_ = os.WriteFile(p, []byte(`{"a":1}`), 0o600)
	msg := ponteBackupClaudeJSON(p)
	baks, _ := filepath.Glob(p + ".antes-ponte-*")
	if len(baks) != 1 || !strings.Contains(msg, baks[0]) {
		t.Fatalf("%q %v", msg, baks)
	}
	if b, _ := os.ReadFile(baks[0]); string(b) != `{"a":1}` {
		t.Fatal(string(b))
	}
}
