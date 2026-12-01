package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestIsStaleCopyName(t *testing.T) {
	yes := []string{
		"bethstudio-web.exe.1795989514.running",
		"bethstudio.exe.1795989514.running",
		"BethStudio-Web.EXE.12.running",
		"bethstudio-host.exe.1.running",
		"bethstudio-tool.exe.1795989514.running",
		"openconsole.exe.1795989514.running",
		"conpty.dll.1795989514.running",
		"bethstudio-web.exe.old",
		"bethstudio-tool.exe.old",
		"bethstudio-ponte-linux-amd64.1796054951.running",
		"bethstudio-ponte-linux-arm64.1.running",
	}
	no := []string{
		"bethstudio-web.exe",
		"bethstudio-host.exe.new",
		"bethstudio-host.exe.bak",
		"bethstudio-web.exe.prev",
		"bethstudio-web.exe..running",
		"bethstudio-web.exe.abc.running",
		"bethstudio-web.exe.123.running.txt",
		"bethstudio-web.exe.123.running ",
		"x-bethstudio-web.exe.123.running",
		"bethstudio-web.log.old",
		"notepad.exe.123.running",
		"bethstudio-web.123.running",
		"bethstudio-web.exe.123.old",
		"bethstudio--web.exe.1.running",
		"LICENSE.md",
		"bethstudio-ponte-linux-amd64",
		"bethstudio-ponte-linux-amd64.new",
		"bethstudio-ponte-linux-amd64.running",
		"bethstudio-ponte-linux-x86.1.running",
	}
	for _, n := range yes {
		if !isStaleCopyName(n) {
			t.Errorf("deveria casar: %q", n)
		}
	}
	for _, n := range no {
		if isStaleCopyName(n) {
			t.Errorf("não deveria casar: %q", n)
		}
	}
}

func TestCleanStaleCopies(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{
		"bethstudio-web.exe",
		"bethstudio-web.exe.1795989514.running",
		"bethstudio.exe.1795989515.running",
		"bethstudio-tool.exe.old",
		"bethstudio-host.exe.bak",
		"bethstudio-host.exe.new",
		"LICENSE.md",
	} {
		write(n)
	}
	// Uma subpasta com nome de cópia não é tocada.
	if err := os.Mkdir(filepath.Join(dir, "bethstudio.exe.9.running"), 0o755); err != nil {
		t.Fatal(err)
	}

	removed, kept := cleanStaleCopies(dir)
	if removed != 3 || kept != 0 {
		t.Fatalf("removed=%d kept=%d, quero 3 e 0", removed, kept)
	}
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	sort.Strings(left)
	want := []string{"LICENSE.md", "bethstudio-host.exe.bak", "bethstudio-host.exe.new", "bethstudio-web.exe", "bethstudio.exe.9.running"}
	if len(left) != len(want) {
		t.Fatalf("sobrou %v, quero %v", left, want)
	}
	for i := range want {
		if left[i] != want[i] {
			t.Fatalf("sobrou %v, quero %v", left, want)
		}
	}

	if r, k := cleanStaleCopies(filepath.Join(dir, "nao-existe")); r != 0 || k != 0 {
		t.Fatalf("pasta ausente: %d %d", r, k)
	}
}
