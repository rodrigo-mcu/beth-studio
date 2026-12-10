package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUIBootInjection(t *testing.T) {
	dir := t.TempDir()
	old := settings
	settings = &settingsStore{}
	settings.load(dir)
	defer func() { settings = old }()

	// sem cache: nada injetado, fundo neutro para o WebView2
	if bootStyle(settings.uiCSS()) != "" || webviewBackground(nil) != "FF1E1E1E" {
		t.Fatal("defaults")
	}
	bad := []UICSS{
		{Vars: map[string]string{"bg-body": "1 2"}, Bg: "#ffffff"},
		{Vars: map[string]string{"bg body;}": "1 2 3"}, Bg: "#ffffff"},
		{Vars: map[string]string{"bg-body": "1 2 3"}, Bg: "red</style>"},
	}
	for i, u := range bad {
		if err := settings.setUICSS(u); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	if err := settings.setUICSS(UICSS{Vars: map[string]string{"bg-body": "247 247 244", "text-1": "15 23 41"}, Bg: "#F7F7F4"}); err != nil {
		t.Fatal(err)
	}
	st2 := &settingsStore{}
	st2.load(dir)
	css := bootStyle(st2.uiCSS())
	if !strings.Contains(css, "--bt-bg-body:247 247 244;") || !strings.Contains(css, "background:#F7F7F4") {
		t.Fatalf("css = %s", css)
	}
	if webviewBackground(st2.uiCSS()) != "FFF7F7F4" {
		t.Fatal("webview bg")
	}
	// o index.html servido ja' traz o <style> no <head>
	h := newHub(true)
	srv := newServer("tok", 5555, "", h)
	req := httptest.NewRequest("GET", "http://127.0.0.1:5555/?t=tok", nil)
	req.Host = "127.0.0.1:5555"
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)
	body := rr.Body.String()
	if rr.Code != 200 || !strings.Contains(body, `<style id="bt-boot">`) || strings.Index(body, "bt-boot") > strings.Index(body, "</head>") {
		t.Fatalf("index: %d %s", rr.Code, body[:min(300, len(body))])
	}
}

// O <img> do preview não manda o header. O cookie tem que nascer no primeiro
// HTML (?t=) e, sozinho, abrir /api/local-file. Token errado não grava cookie.
func TestIndexTokenSetsCookieForImages(t *testing.T) {
	dir := t.TempDir()
	old := settings
	settings = &settingsStore{}
	settings.load(dir)
	defer func() { settings = old }()

	h := newHub(true)
	srv := newServer("tok", 5555, "", h)
	get := func(raw string, c *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", raw, nil)
		req.Host = "127.0.0.1:5555"
		if c != nil {
			req.AddCookie(c)
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}
	page := get("http://127.0.0.1:5555/?t=tok", nil)
	if page.Code != 200 {
		t.Fatalf("index: %d", page.Code)
	}
	var cookie *http.Cookie
	for _, c := range page.Result().Cookies() {
		if c.Name == "bethstudio_web_5555" && c.Value == "tok" && c.HttpOnly && c.SameSite == http.SameSiteStrictMode {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("sem cookie de sessão: %v", page.Result().Cookies())
	}
	bad := get("http://127.0.0.1:5555/?t=errado", nil)
	if len(bad.Result().Cookies()) != 0 {
		t.Fatalf("token errado gravou cookie: %v", bad.Result().Cookies())
	}

	img := filepath.Join(t.TempDir(), "foto.png")
	if err := os.WriteFile(img, []byte("PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	u := "http://127.0.0.1:5555/api/local-file?path=" + url.QueryEscape(img)
	if got := get(u, nil); got.Code != 401 {
		t.Fatalf("imagem sem cookie: %d", got.Code)
	}
	ok := get(u, cookie)
	if ok.Code != 200 || ok.Header().Get("Content-Type") != "image/png" || ok.Body.String() != "PNG" {
		t.Fatalf("imagem com cookie: %d %q %q", ok.Code, ok.Header().Get("Content-Type"), ok.Body.String())
	}
}
