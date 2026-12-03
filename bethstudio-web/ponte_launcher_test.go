package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// O registro do WSL não pode executar o servidor direto do /mnt/c: no WSL2 um
// executável trocado com o mesmo nome, enquanto a versão velha ainda roda,
// herda páginas velhas do cache e morre com SIGSEGV (2026-11-30). Ver
// ponteLinuxLauncher. Desde 2026-12-03 o lançador é um arquivo e o registro só
// tem caminhos literais (nenhum $).
func TestPonteWSLCommandRunsThroughLauncher(t *testing.T) {
	sh := needSh(t)
	cmd := ponteWSLLinuxCommand("/mnt/c/Users/u/AppData/Roaming/bethstudio", "/mnt/c/Users/Public/Beth Studio/bethstudio-ponte-linux-amd64")
	// roda o comando de verdade pelo sh, com um "claude" que só imprime os argumentos
	out, err := exec.Command(sh, "-c", `claude() { for a in "$@"; do printf '%s\0' "$a"; done; }; `+cmd).Output()
	if err != nil {
		t.Fatalf("sh: %v", err)
	}
	args := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	want := []string{"mcp", "add", "--scope", "user", "beth-ponte", "-e", "BETHSTUDIO_PONTE_DIR=/mnt/c/Users/u/AppData/Roaming/bethstudio",
		"--", "sh", "/mnt/c/Users/u/AppData/Roaming/bethstudio/bethstudio-ponte-launch.sh",
		"/mnt/c/Users/Public/Beth Studio/bethstudio-ponte-linux-amd64", "ponte-mcp", "--lado", "wsl"}
	if strings.Join(args, "\n|") != strings.Join(want, "\n|") {
		t.Fatalf("argumentos do claude mcp add:\n%q\nesperado:\n%q", args, want)
	}
	for _, a := range args {
		if strings.ContainsAny(a, "$`") {
			t.Fatalf("argumento do registro com $ ou crase: %q", a)
		}
	}
}

// O lançador (arquivo) copia o servidor para um nome que depende do conteúdo,
// roda a cópia com os mesmos argumentos, troca de cópia quando o arquivo muda
// e apaga as versões velhas.
func TestPonteLinuxLauncherCopiesByContent(t *testing.T) {
	sh := needSh(t)
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sem sha256sum")
	}
	dir := t.TempDir()
	launcher, err := ponteWriteLauncher(filepath.Join(dir, "dados"))
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, "cache")
	src := filepath.Join(dir, "mnt", "bethstudio-ponte-linux-amd64")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(version string) string {
		t.Helper()
		body := "#!/bin/sh\necho \"" + version + "|$0|$*\"\n"
		if err := os.WriteFile(src, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		c := exec.Command(sh, filepath.ToSlash(launcher), filepath.ToSlash(src), "ponte-mcp", "--lado", "wsl")
		c.Env = append(os.Environ(), "XDG_CACHE_HOME="+filepath.ToSlash(cache))
		var stderr bytes.Buffer
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			t.Fatalf("lançador (%s): %v %s", version, err, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	re := regexp.MustCompile(`^(v\d)\|(.*)/bethstudio-ponte/ponte-([0-9a-f]{16})\|ponte-mcp --lado wsl$`)
	first := run("v1")
	m := re.FindStringSubmatch(first)
	if m == nil || m[1] != "v1" {
		t.Fatalf("não rodou a cópia do cache: %q", first)
	}
	if again := run("v1"); again != first {
		t.Fatalf("mesmo conteúdo, outra cópia: %q x %q", again, first)
	}
	second := run("v2")
	m2 := re.FindStringSubmatch(second)
	if m2 == nil || m2[1] != "v2" || m2[3] == m[3] {
		t.Fatalf("conteúdo novo não ganhou cópia nova: %q (antes %q)", second, first)
	}
	for _, v := range []string{"v3", "v4", "v5", "v6"} {
		if got := run(v); !strings.HasPrefix(got, v+"|") {
			t.Fatalf("rodou a versão errada: %q", got)
		}
	}
	ents, err := os.ReadDir(filepath.Join(cache, "bethstudio-ponte"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 4 {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf("esperava a atual mais 3 cópias, achei %v", names)
	}
}

// O lançador é gravado com LF (o sh do Linux lê o arquivo) e só quando muda.
func TestPonteWriteLauncherOnlyWhenChanged(t *testing.T) {
	dir := t.TempDir()
	p, err := ponteWriteLauncher(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != ponteLinuxLauncher || bytes.Contains(b, []byte("\r")) || !strings.HasPrefix(string(b), "#!/bin/sh\n") {
		t.Fatalf("conteúdo do lançador: %q", b)
	}
	if err := os.WriteFile(p, []byte("velho"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ponteWriteLauncher(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != ponteLinuxLauncher {
		t.Fatal("não regravou o lançador mudado")
	}
	if _, err := os.Stat(p + ".tmp"); err == nil {
		t.Fatal("sobrou o .tmp")
	}
}

func needSh(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sem sh no PATH")
	}
	return sh
}
