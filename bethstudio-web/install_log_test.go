package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallLogRotates(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "install.log")
	if err := os.WriteFile(p, make([]byte, installLogMax+1), 0o644); err != nil {
		t.Fatal(err)
	}
	installLogTo(dir, "linha nova", time.Date(2026, 12, 1, 11, 56, 54, 0, time.Local))
	if st, err := os.Stat(filepath.Join(dir, "install.1.log")); err != nil || st.Size() <= installLogMax {
		t.Fatalf("não girou: %v", err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "2026-12-01 11:56:54.000 pid=") || !strings.Contains(string(b), "studio linha nova") {
		t.Fatalf("linha: %q", b)
	}
}

func TestInventoryTextAndDiff(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 13, 34, 48, 0, time.Local)
	prev := map[string]instStamp{
		"bethstudio-web.exe":  {Size: 42, Mod: t0},
		"bethstudio.exe":      {Size: 10, Mod: t0},
		"bethstudio-tool.exe": {Size: 5, Mod: t0},
	}
	cur := map[string]instStamp{
		"bethstudio.exe":      {Size: 11, Mod: t0.Add(time.Hour)},
		"bethstudio-tool.exe": {Size: 5, Mod: t0},
		"bethstudio-host.exe": {Size: 7, Mod: t0},
	}
	text := inventoryText(cur)
	for _, want := range []string{"bethstudio-web.exe FALTANDO", "bethstudio.exe (11 bytes, 2026-11-30 14:34:48)", "conpty.dll FALTANDO"} {
		if !strings.Contains(text, want) {
			t.Errorf("falta %q em %q", want, text)
		}
	}
	got := strings.Join(inventoryDiff(prev, cur), "\n")
	for _, want := range []string{"apareceu bethstudio-host.exe", "sumiu bethstudio-web.exe (era 42 bytes", "mudou bethstudio.exe (10 bytes"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em %q", want, got)
		}
	}
	if strings.Contains(got, "bethstudio-tool.exe") {
		t.Errorf("o que não mudou não entra: %q", got)
	}
}

func TestInstallWatchRound(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bethstudio-web.exe")
	write("bethstudio-web.exe.1795989514.running")
	write("LICENSE.md")
	lnk := filepath.Join(dir, "BethStudio.lnk")
	write("BethStudio.lnk")
	var lines []string
	w := &installWatch{dir: dir, logf: func(s string) { lines = append(lines, s) }, paths: map[string]string{"Área de Trabalho": lnk}}

	w.round()
	all := strings.Join(lines, "\n")
	for _, want := range []string{"bethstudio-web.exe (1 bytes", "bethstudio.exe FALTANDO", "Área de Trabalho existe", "limpeza: apagada " + filepath.Join(dir, "bethstudio-web.exe.1795989514.running")} {
		if !strings.Contains(all, want) {
			t.Errorf("falta %q em:\n%s", want, all)
		}
	}
	if strings.Contains(all, "LICENSE") {
		t.Errorf("arquivo que não é programa entrou: %s", all)
	}

	// segunda rodada sem mudança: nada
	lines = nil
	w.round()
	if len(lines) != 0 {
		t.Fatalf("rodada sem mudança registrou: %q", lines)
	}

	// o exe e o atalho somem: as duas coisas aparecem
	_ = os.Remove(filepath.Join(dir, "bethstudio-web.exe"))
	_ = os.Remove(lnk)
	w.round()
	all = strings.Join(lines, "\n")
	for _, want := range []string{"sumiu bethstudio-web.exe", "atalho sumiu: Área de Trabalho"} {
		if !strings.Contains(all, want) {
			t.Errorf("falta %q em:\n%s", want, all)
		}
	}
}

func TestStudioExitText(t *testing.T) {
	studioExitReason.Store("")
	if s := studioExitText(90 * time.Second); !strings.Contains(s, "sem pedido da bandeja") || !strings.Contains(s, "1m30s") {
		t.Fatalf("%q", s)
	}
	setStudioExitReason("Sair da bandeja (os terminais continuam)")
	defer studioExitReason.Store("")
	if s := studioExitText(time.Hour); !strings.Contains(s, "Sair da bandeja") {
		t.Fatalf("%q", s)
	}
	if s := studioStartText(); !strings.Contains(s, "versão "+appVersion) || !strings.Contains(s, "commit ") {
		t.Fatalf("%q", s)
	}
}
