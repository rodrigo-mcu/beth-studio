package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type nopWriteCloser struct{ *bytes.Buffer }

func (nopWriteCloser) Close() error { return nil }

// Studio de teste: API + hub com a ponte gravando em memória.
func termThemeServer(t *testing.T, file string) (post func(path string, body any) (SettingsSnapshot, int), sent *bytes.Buffer, dir string) {
	t.Helper()
	dir = t.TempDir()
	if file != "" {
		if err := os.WriteFile(filepath.Join(dir, webSettingsFile), []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	themes.mu.Lock()
	themes.themes = builtinThemes()
	themes.json = []byte("{}")
	themes.mu.Unlock()
	prev := settings
	settings = &settingsStore{}
	settings.load(dir)
	t.Cleanup(func() { settings = prev })
	settings.reconcile(listJSON(pane(1, "pwsh", "file:///c/a"), pane(2, "ssh", "file:///c/b")))

	sent = &bytes.Buffer{}
	h := &hub{bridge: &bridge{stdin: nopWriteCloser{sent}}}
	s := &server{hub: h}
	post = func(path string, body any) (SettingsSnapshot, int) {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveAPI(w, r)
		var snap SettingsSnapshot
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil {
				t.Fatal(err)
			}
		}
		return snap, w.Code
	}
	return post, sent, dir
}

func TestApplyToTerminalsDefaultsOn(t *testing.T) {
	post, _, dir := termThemeServer(t, `{"version":2,"ui_theme":{"mode":"light","vibrancy":false}}`)
	if s := settings.snapshot(); s.UITheme.TermTheme != nil {
		t.Fatalf("arquivo antigo tem de valer como ligada: %+v", s.UITheme)
	}
	if got := settings.effectiveThemeIDs(); got[1] != studioLightTermTheme {
		t.Fatalf("ligada acompanha: %v", got)
	}
	// ligada não cria campo no arquivo
	post("/api/settings/ui", map[string]any{"apply_to_terminals": true})
	post("/api/settings/ui", map[string]any{"mode": "navy"})
	b, _ := os.ReadFile(filepath.Join(dir, webSettingsFile))
	if strings.Contains(string(b), "term_theme") {
		t.Fatalf("campo novo no arquivo com a opção ligada: %s", b)
	}
}

// Desligada: nenhum tema da interface muda os terminais nem manda paleta.
func TestApplyToTerminalsOffKeepsTerminals(t *testing.T) {
	for _, c := range []struct {
		name, mode, id, want string
	}{
		{"claro", "light", "", studioLightTermTheme},
		{"fábrica", "dark", "", ""},
		{"tema", "theme", "windows_terminal_dark", "windows_terminal_dark"},
	} {
		t.Run(c.name, func(t *testing.T) {
			post, sent, dir := termThemeServer(t, "")
			if _, code := post("/api/settings/pane", map[string]any{"pane_id": 2, "theme": "vscode_dark"}); code != http.StatusOK {
				t.Fatal(code)
			}
			post("/api/settings/ui", map[string]any{"mode": c.mode, "theme_id": c.id})
			before := settings.effectiveThemeIDs()
			snap, code := post("/api/settings/ui", map[string]any{"apply_to_terminals": false})
			if code != http.StatusOK || snap.UITheme.TermTheme == nil || *snap.UITheme.TermTheme != c.want {
				t.Fatalf("desligar: %d %+v", code, snap.UITheme)
			}
			if snap.Default.Theme != "" || len(snap.Panes) != 1 || snap.Panes["2"].Theme != "vscode_dark" {
				t.Fatalf("mexeu no padrão ou no tema próprio: %+v %+v", snap.Default, snap.Panes)
			}
			sent.Reset()
			for _, m := range []map[string]any{{"mode": "light"}, {"mode": "dark"}, {"mode": "navy"},
				{"mode": "theme", "theme_id": "vscode_light"}, {"mode": "theme", "theme_id": "windows_terminal_dark"},
				{"mode": "follow"}, {"vibrancy": true}, {"vibrancy": false}, {"glass": 40}, {"mode": "dark"},
				{"apply_to_terminals": false}} {
				if _, code := post("/api/settings/ui", m); code != http.StatusOK {
					t.Fatalf("%v -> %d", m, code)
				}
				got := settings.effectiveThemeIDs()
				if got[1] != before[1] || got[1] != c.want || got[2] != "vscode_dark" {
					t.Fatalf("%v: %v, antes %v", m, got, before)
				}
				if sent.Len() != 0 {
					t.Fatalf("%v: mandou paleta ao host: %s", m, sent)
				}
			}
			// outra janela/processo lê o mesmo do arquivo
			other := &settingsStore{}
			other.load(dir)
			if u := other.snapshot().UITheme; u.TermTheme == nil || *u.TermTheme != c.want {
				t.Fatalf("no arquivo: %+v", u)
			}
			// ligar: volta a acompanhar
			post("/api/settings/ui", map[string]any{"mode": "light"})
			if snap, _ := post("/api/settings/ui", map[string]any{"apply_to_terminals": true}); snap.UITheme.TermTheme != nil {
				t.Fatalf("ligar: %+v", snap.UITheme)
			}
			if got := settings.effectiveThemeIDs(); got[1] != studioLightTermTheme || got[2] != "vscode_dark" {
				t.Fatalf("ligada de novo: %v", got)
			}
		})
	}
}

// O host recebe a paleta certa nos dois sentidos.
func TestApplyToTerminalsPalette(t *testing.T) {
	post, sent, _ := termThemeServer(t, "")
	post("/api/settings/ui", map[string]any{"mode": "light"})
	if n := strings.Count(strings.ToLower(sent.String()), `"background":"#ffffff"`); n != 2 {
		t.Fatalf("claro nos 2 terminais: %d em %s", n, sent)
	}
	post("/api/settings/ui", map[string]any{"apply_to_terminals": false})
	post("/api/settings/ui", map[string]any{"mode": "dark"})
	if n := strings.Count(sent.String(), "\n"); n != 2 {
		t.Fatalf("desligada mandou paleta: %s", sent)
	}
	post("/api/settings/ui", map[string]any{"apply_to_terminals": true})
	if n := strings.Count(sent.String(), `"background":"#1E1E1E"`); n != 2 {
		t.Fatalf("ligar manda a paleta da interface: %s", sent)
	}
}

// Ordem: tema próprio > Tema padrão > guardado; o padrão não muda a interface.
func TestApplyToTerminalsOrder(t *testing.T) {
	post, _, _ := termThemeServer(t, "")
	post("/api/settings/ui", map[string]any{"mode": "light"})
	post("/api/settings/ui", map[string]any{"apply_to_terminals": false})
	post("/api/settings/ui", map[string]any{"mode": "navy"})
	snap, _ := post("/api/settings/default", map[string]any{"theme": "windows_terminal_dark"})
	if snap.UITheme.Mode != "navy" || snap.UITheme.TermTheme == nil || *snap.UITheme.TermTheme != studioLightTermTheme {
		t.Fatalf("o padrão mexeu na interface: %+v", snap.UITheme)
	}
	post("/api/settings/pane", map[string]any{"pane_id": 2, "theme": "vscode_dark"})
	if got := settings.effectiveThemeIDs(); got[1] != "windows_terminal_dark" || got[2] != "vscode_dark" {
		t.Fatalf("ordem: %v", got)
	}
	post("/api/settings/default", map[string]any{"theme": ""})
	post("/api/settings/pane", map[string]any{"pane_id": 2, "theme": ""})
	if got := settings.effectiveThemeIDs(); got[1] != studioLightTermTheme || got[2] != studioLightTermTheme {
		t.Fatalf("sem próprio nem padrão vale o guardado: %v", got)
	}
}

// "Seguir o tema dos terminais": a opção não se aplica (nem liga nem desliga).
func TestApplyToTerminalsFollowMode(t *testing.T) {
	post, _, dir := termThemeServer(t, "")
	post("/api/settings/ui", map[string]any{"mode": "follow"})
	for _, on := range []bool{false, true} {
		if _, code := post("/api/settings/ui", map[string]any{"apply_to_terminals": on}); code != http.StatusBadRequest {
			t.Fatalf("%v aceito no modo follow: %d", on, code)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, webSettingsFile))
	if strings.Contains(string(b), "term_theme") {
		t.Fatalf("gravou: %s", b)
	}
}

// Tema guardado que não existe mais: o host recebe o de fábrica, como a tela.
func TestApplyToTerminalsMissingTheme(t *testing.T) {
	_, sent, _ := termThemeServer(t, `{"version":2,"ui_theme":{"mode":"light","vibrancy":false,"term_theme":"tema-apagado"}}`)
	h := &hub{bridge: &bridge{stdin: nopWriteCloser{sent}}}
	h.syncPalettes()
	if n := strings.Count(sent.String(), `"background":"#1E1E1E"`); n != 2 {
		t.Fatalf("fábrica: %s", sent)
	}
}

// Versão anterior do Studio: ignora o campo novo e o resto do arquivo vale.
func TestApplyToTerminalsOldStudioReads(t *testing.T) {
	post, _, dir := termThemeServer(t, "")
	post("/api/settings/ui", map[string]any{"mode": "light"})
	post("/api/settings/ui", map[string]any{"apply_to_terminals": false})
	b, _ := os.ReadFile(filepath.Join(dir, webSettingsFile))
	var old struct {
		UITheme struct {
			Mode     string `json:"mode"`
			ThemeID  string `json:"theme_id,omitempty"`
			Vibrancy bool   `json:"vibrancy"`
		} `json:"ui_theme"`
	}
	if err := json.Unmarshal(b, &old); err != nil || old.UITheme.Mode != "light" {
		t.Fatalf("%v %+v", err, old)
	}
}
