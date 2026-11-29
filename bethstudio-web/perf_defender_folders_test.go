package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withTempSettings(t *testing.T) {
	t.Helper()
	prev := settings
	settings = &settingsStore{}
	settings.load(t.TempDir())
	t.Cleanup(func() { settings = prev })
}

func TestValidWorkFolder(t *testing.T) {
	ok := t.TempDir()
	proj := filepath.Join(ok, "proj")
	_ = os.Mkdir(proj, 0o755)
	if v, err := validWorkFolder(proj); err != nil || v != proj {
		t.Fatalf("pasta comum: %v %v", v, err)
	}
	home, _ := os.UserHomeDir()
	for _, bad := range []string{"", "relativa", `C:\`, home, filepath.Join(home, "Downloads"), os.TempDir(),
		os.Getenv("SystemRoot"), filepath.Join(os.Getenv("SystemRoot"), "System32"), filepath.Join(ok, "nao-existe"), `\server\share`} {
		if _, err := validWorkFolder(bad); err == nil {
			t.Errorf("devia recusar %q", bad)
		}
	}
}

func TestPaneWinFolderAndRoot(t *testing.T) {
	if got := paneWinFolder("file:///C:/mcu/repo/mobi/"); got != `C:\mcu\repo\mobi` {
		t.Fatalf("got %q", got)
	}
	if paneWinFolder("file://desktop/mnt/kingston/x/") != "" {
		t.Fatal("WSL fica de fora")
	}
	if workRoot(`C:\mcu\repo\mobi\sub`) != `C:\mcu\repo` || workRoot(`C:\x`) != `C:\x` {
		t.Fatal("workRoot")
	}
}

func TestDefenderFoldersAddRemove(t *testing.T) {
	withTempSettings(t)
	f, _, _ := newPerfFake(t)
	s := &server{}
	proj := filepath.Join(t.TempDir(), "proj")
	_ = os.Mkdir(proj, 0o755)
	body := `{"confirm":true,"paths":[` + jsonQuote(proj) + `]}`
	if code, _ := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", `{"paths":[`+jsonQuote(proj)+`]}`); code != http.StatusBadRequest || f.elevated != 0 {
		t.Fatalf("sem confirm: %d", code)
	}
	if code, m := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", body); code != http.StatusOK {
		t.Fatalf("adicionar: %d %v body=%s", code, m, body)
	}
	if !strings.Contains(f.script, "Add-MpPreference") || !strings.Contains(f.script, proj) {
		t.Fatalf("script: %s", f.script)
	}
	if l := settings.defenderFolders(); len(l) != 1 || l[0] != proj {
		t.Fatalf("lista: %v", l)
	}
	// remover: qualquer caminho completo (só aumenta a proteção); relativo não
	if code, _ := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", `{"confirm":true,"remove":true,"paths":["relativa"]}`); code != http.StatusBadRequest {
		t.Fatalf("remover relativa: %d", code)
	}
	if code, _ := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", `{"confirm":true,"remove":true,"paths":[`+jsonQuote(proj)+`]}`); code != http.StatusOK {
		t.Fatalf("remover: %d", code)
	}
	if !strings.Contains(f.script, "Remove-MpPreference") || len(settings.defenderFolders()) != 0 {
		t.Fatal("remoção")
	}
	// pasta larga: recusa sem UAC
	n := f.elevated
	home, _ := os.UserHomeDir()
	if code, _ := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", `{"confirm":true,"paths":[`+jsonQuote(home)+`]}`); code != http.StatusBadRequest || f.elevated != n {
		t.Fatalf("pasta do usuário: %d", code)
	}
	// UAC recusado: nada gravado
	f.code = defenderCancelled
	if code, _ := perfCall(s, http.MethodPost, "/api/perf/defender/folders", "", body); code != http.StatusConflict || len(settings.defenderFolders()) != 0 {
		t.Fatalf("UAC recusado: %d", code)
	}
}

func jsonQuote(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

func TestParseDefenderLog(t *testing.T) {
	got := parseDefenderLog("A|C:\\a\r\nA|C:\\b\nR|C:\\A\nA|C:\\c\nlixo\n")
	if len(got) != 2 || got[0] != `C:\b` || got[1] != `C:\c` {
		t.Fatalf("got %v", got)
	}
}
