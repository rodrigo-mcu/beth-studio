package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Registro da ponte no WSL de verdade, pelo mesmo caminho do Studio (wsl.exe
// --exec bash -lic), com um HOME temporário e um `claude` FALSO que só grava os
// argumentos. Nunca toca no claude real nem no ~/.claude.json real: antes de
// registrar confere que o `claude` achado é o falso. Só roda com
// BETHSTUDIO_TEST_WSL_DISTRO=<distro>.
func TestPonteWSLRealFakeClaude(t *testing.T) {
	distro := os.Getenv("BETHSTUDIO_TEST_WSL_DISTRO")
	if distro == "" || !safeDistroName(distro) {
		t.Skip("BETHSTUDIO_TEST_WSL_DISTRO não definido")
	}
	wsl := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("wsl.exe", append([]string{"-d", distro, "--exec"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("wsl %q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	home := wsl("mktemp", "-d", "/tmp/beth-ponte-teste.XXXXXX")
	if !strings.HasPrefix(home, "/tmp/beth-ponte-teste.") {
		t.Fatalf("mktemp: %q", home)
	}
	t.Cleanup(func() { _ = exec.Command("wsl.exe", "-d", distro, "--exec", "rm", "-rf", home).Run() })
	wsl("sh", "-c", `mkdir -p "$1/bin" && printf '%s\n' '#!/bin/sh' '[ "$2" = add ] || exit 0' 'for a in "$@"; do printf "%s\0" "$a"; done > "$HOME/claude-args"' > "$1/bin/claude" && chmod 755 "$1/bin/claude" && printf 'PATH="$HOME/bin:$PATH"\n' > "$1/.bash_profile" && printf '{"x":1}' > "$1/.claude.json"`, "sh", home)
	envArgs := []string{"env", "HOME=" + home, "XDG_CACHE_HOME=", "PATH=/usr/local/bin:/usr/bin:/bin"}
	if got := wsl(append(envArgs, "bash", "-lc", "command -v claude")...); got != home+"/bin/claude" {
		t.Fatalf("o claude achado não é o falso (%q): parei antes de registrar", got)
	}

	dir := t.TempDir() // em C:, visto como /mnt/c/... no WSL
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true, WSLLinux: true}); err != nil {
		t.Fatal(err)
	}
	lin := filepath.Join(dir, "bin dir", "bethstudio-ponte-linux-amd64")
	_ = os.MkdirAll(filepath.Dir(lin), 0o755)
	if err := os.WriteFile(lin, []byte("#!/bin/sh\necho \"PONTE-OK $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldTool, oldLin, oldRun := ponteToolPath, ponteLinuxPath, ponteRun
	t.Cleanup(func() { ponteToolPath, ponteLinuxPath, ponteRun = oldTool, oldLin, oldRun })
	ponteToolPath = func() string { return filepath.Join(dir, "bethstudio-tool.exe") }
	ponteLinuxPath = func() string { return lin }
	ponteRun = func(ctx context.Context, name string, args ...string) (string, error) {
		// o mesmo wsl.exe --exec bash -lic <script>, só com o HOME temporário
		if name != "wsl.exe" || len(args) != 6 || args[2] != "--exec" || args[3] != "bash" || args[4] != "-lic" {
			t.Fatalf("chamada inesperada: %s %q", name, args)
		}
		full := append([]string{"-d", distro, "--exec"}, envArgs...)
		full = append(full, "bash", "-lic", args[5])
		return oldRun(ctx, "wsl.exe", full...)
	}
	ok, out, err := ponteSetup(context.Background(), "wsl", distro, "add")
	if !ok || err != nil {
		t.Fatalf("add: %v %v %s", ok, err, out)
	}
	if !strings.Contains(out, "Cópia de segurança: "+home+"/.claude.json.antes-ponte-") {
		t.Fatalf("sem cópia de segurança: %s", out)
	}
	raw := wsl("cat", home+"/claude-args")
	args := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	dataWSL := windowsPathToWSLMount(dir)
	want := []string{"mcp", "add", "--scope", "user", "beth-ponte", "-e", "BETHSTUDIO_PONTE_DIR=" + dataWSL,
		"--", "sh", dataWSL + "/bethstudio-ponte-launch.sh", windowsPathToWSLMount(lin), "ponte-mcp", "--lado", "wsl"}
	if strings.Join(args, "\n|") != strings.Join(want, "\n|") {
		t.Fatalf("registro no WSL:\n%q\nesperado:\n%q", args, want)
	}
	// roda o que foi registrado: o lançador copia o servidor para o cache do HOME temporário e o executa
	got := wsl(append(envArgs[:3], args[8:]...)...)
	if got != "PONTE-OK ponte-mcp --lado wsl" {
		t.Fatalf("o registro não rodou o servidor: %q", got)
	}
	if n := wsl("sh", "-c", `ls "$1/.cache/bethstudio-ponte" | grep -c '^ponte-'`, "sh", home); n != "1" {
		t.Fatalf("cópia no cache: %s", n)
	}
}
