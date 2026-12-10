package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// A página abre com ?t=<token>. Esse primeiro pedido tem de deixar o cookie
// da porta: o <img src="/api/local-file?..."> do painel de pré-visualização
// (e o link de baixar) não mandam o header do token. Sem o cookie, a figura
// dava 401 e o painel dizia "Não foi possível mostrar a imagem" para um
// arquivo que existia (Rodrigo, 2026-12-10; regressão de e57d946e, que passou
// a servir a página antes de olhar o token).
func TestPageWithTokenSetsCookieForImagePreview(t *testing.T) {
	srv := newServer("tok", 5555, "", newHub(false))

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:5555/?t=tok", nil))
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "bethstudio_web_5555" {
			cookie = c
		}
	}
	if cookie == nil || cookie.Value != "tok" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("página com ?t= não deixou o cookie da porta: %+v", rec.Result().Cookies())
	}

	png := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nfake"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:5555/api/local-file?path="+url.QueryEscape(png), nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("imagem com o cookie da página: HTTP %d %s", rec.Code, rec.Body.String())
	}
}

// Token errado ou ausente não ganha cookie, e a página continua abrindo
// (o WebKit do macOS pede o HTML e os assets sem token).
func TestPageWithoutTokenNoCookie(t *testing.T) {
	srv := newServer("tok", 5555, "", newHub(false))
	for _, u := range []string{"http://127.0.0.1:5555/", "http://127.0.0.1:5555/?t=errado"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if n := len(rec.Result().Cookies()); n != 0 {
			t.Fatalf("%s: %d cookie(s) sem token válido", u, n)
		}
	}
}
