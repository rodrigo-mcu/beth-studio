package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteDurableWithBackupKeepsLastGoodVersion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	for _, v := range []string{`{"v":1}`, `{"v":2}`, `{"v":3}`} {
		if err := writeDurableWithBackup(p, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(p); string(b) != `{"v":3}` {
		t.Fatalf("principal = %s", b)
	}
	if b, _ := os.ReadFile(p + ".bak"); string(b) != `{"v":2}` {
		t.Fatalf(".bak = %s", b)
	}
	if _, err := os.Stat(p + ".tmp-web"); !os.IsNotExist(err) {
		t.Fatal("o temporário ficou no disco")
	}
}

// O arquivo de 2026-12-01: o tamanho foi para o disco, o conteúdo não (só zeros).
func TestWriteDurableWithBackupNeverBacksUpGarbage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	_ = writeDurableWithBackup(p, []byte(`{"v":1}`))
	_ = writeDurableWithBackup(p, []byte(`{"v":2}`))
	if err := os.WriteFile(p, make([]byte, 1068), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = writeDurableWithBackup(p, []byte(`{"v":3}`))
	if b, _ := os.ReadFile(p + ".bak"); string(b) != `{"v":1}` {
		t.Fatalf("a cópia boa foi trocada pelo arquivo estragado: %q", b)
	}
}

func TestLoadSpecsFallsBackToBackupWhenZeroed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "pane-specs.json")
	good := specsFile{Version: 1, SavedAt: time.Now().Format(time.RFC3339), HostID: "54580@1",
		Specs: []paneSpec{{PaneID: 2, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x"}}}
	if err := saveSpecs(p, good); err != nil {
		t.Fatal(err)
	}
	if err := saveSpecs(p, specsFile{HostID: "54580@1", SavedAt: good.SavedAt, Specs: append(good.Specs, paneSpec{PaneID: 3, Kind: "pwsh", ShellID: "pwsh"})}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.Repeat([]byte{0}, 300), 0o644); err != nil {
		t.Fatal(err)
	}
	f, ok := loadSpecs(p)
	if !ok || f.HostID != "54580@1" || len(f.Specs) != 1 || f.Specs[0].PaneID != 2 {
		t.Fatalf("loadSpecs = %+v, %v; queria a cópia .bak", f, ok)
	}
	// o estragado fica guardado e a cópia boa volta para o lugar
	m, _ := filepath.Glob(p + ".corrupt-*")
	if len(m) != 1 {
		t.Fatalf("arquivo estragado não foi guardado: %v", m)
	}
	if f2, ok := loadSpecs(p); !ok || len(f2.Specs) != 1 {
		t.Fatalf("a cópia não voltou para o lugar: %+v %v", f2, ok)
	}
	life, _ := os.ReadFile(filepath.Join(dataDir(), "host-life.log"))
	if !strings.Contains(string(life), "usei a cópia pane-specs.json.bak") {
		t.Fatalf("host-life.log sem o registro: %s", life)
	}
}

func TestLoadSpecsGarbageWithoutBackupIsKeptAside(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pane-specs.json")
	if err := os.WriteFile(p, make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadSpecs(p); ok {
		t.Fatal("arquivo só de zeros foi aceito")
	}
	if m, _ := filepath.Glob(p + ".corrupt-*"); len(m) != 1 {
		t.Fatalf("o arquivo ilegível tem que ficar guardado: %v", m)
	}
}

func TestSettingsLoadFallsBackToBackup(t *testing.T) {
	dir := t.TempDir()
	st := &settingsStore{}
	st.load(dir)
	st.mu.Lock()
	st.s.Layout = &WebLayout{V: 2, Active: "a", Tabs: []LayoutTab{{ID: "a", Name: "COORDENADOR"}}}
	if err := st.saveLocked(); err != nil {
		t.Fatal(err)
	}
	st.s.Layout.Tabs[0].Name = "ERP"
	if err := st.saveLocked(); err != nil {
		t.Fatal(err)
	}
	st.mu.Unlock()
	p := filepath.Join(dir, webSettingsFile)
	if err := os.WriteFile(p, make([]byte, 1068), 0o644); err != nil {
		t.Fatal(err)
	}
	st2 := &settingsStore{}
	st2.load(dir)
	if st2.s.Layout == nil || len(st2.s.Layout.Tabs) != 1 || st2.s.Layout.Tabs[0].Name != "COORDENADOR" {
		t.Fatalf("layout = %+v; queria o da cópia .bak", st2.s.Layout)
	}
}

func TestSessionHistoryGlobsUseUNCPaths(t *testing.T) {
	g := sessionHistoryGlobs(`C:\Users\x`, []string{"Debian", "bad name"}, "33accf28-2dcc")
	var wsl []string
	for _, p := range g {
		if strings.Contains(strings.ToLower(p), "wsl") {
			wsl = append(wsl, p)
		}
	}
	if len(wsl) != 4 {
		t.Fatalf("globs do WSL = %v", wsl)
	}
	for _, p := range wsl {
		if !strings.HasPrefix(p, `\\wsl.localhost\Debian\`) && !strings.HasPrefix(p, `\\wsl$\Debian\`) {
			t.Fatalf("caminho de rede inválido (precisa começar com duas barras): %q", p)
		}
		if !strings.HasSuffix(p, `\33accf28-2dcc.jsonl`) {
			t.Fatalf("glob sem o id: %q", p)
		}
	}
}
