package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// QR code para o app nativo (bethstudio-mobile): bethstudio://pair?domain=&token=,
// o mesmo token de uso único do link do navegador, e /api/phone/resume, que
// troca a sessão guardada no cofre do app pelo cookie do WebView.

func appPairing(t *testing.T, srv *server) (domain, tok string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/phone/devices/pairing", strings.NewReader(`{"app":true}`))
	rec := httptest.NewRecorder()
	srv.servePhoneDevices(rec, r, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pairing %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "bethstudio://pair?") || out["app"] != true {
		t.Fatalf("link do app: %v", out)
	}
	if qr, _ := out["qr"].(string); !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Fatal("sem QR")
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(link, "senha") || u.Query().Get("password") != "" {
		t.Fatal("senha no link")
	}
	return u.Query().Get("domain"), u.Query().Get("token")
}

func sessionCookie(rec *httptest.ResponseRecorder) string {
	for _, c := range rec.Result().Cookies() {
		if c.Name == phoneCookie {
			return c.Value
		}
	}
	return ""
}

func TestAppPairLinkCarriesDomainAndOneUseToken(t *testing.T) {
	srv, a := newGateServer(t)
	domain, tok := appPairing(t, srv)
	if domain != testDomain || len(tok) < 43 {
		t.Fatalf("domínio %q token %d", domain, len(tok))
	}
	if a.pairPending() != 1 {
		t.Fatal("link não ficou pendente")
	}
	rec := postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, "")
	sess := sessionCookie(rec)
	if rec.Code != http.StatusOK || sess == "" {
		t.Fatalf("resgate %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token reusado: %d", rec.Code)
	}
}

func TestAppPairLinkExpires(t *testing.T) {
	srv, a := newGateServer(t)
	clk := &fakeClock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	a.now = clk.now
	_, tok := appPairing(t, srv)
	clk.t = clk.t.Add(pairTTL + time.Second)
	if rec := postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token vencido: %d", rec.Code)
	}
	if len(a.deviceViews()) != 0 {
		t.Fatal("aparelho criado com token vencido")
	}
}

func TestBrowserPairLinkUnchanged(t *testing.T) {
	if got := phonePairLink("beth.exemplo.com", "abc", false); got != "https://beth.exemplo.com/#pair=abc" {
		t.Fatal(got)
	}
	if got := phonePairLink("beth.exemplo.com", "abc", true); got != "bethstudio://pair?domain=beth.exemplo.com&token=abc" {
		t.Fatal(got)
	}
}

func TestResumeSetsCookieForValidSession(t *testing.T) {
	srv, a := newGateServer(t)
	tok, _, _ := a.pairCreate()
	sess := sessionCookie(postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, ""))
	if sess == "" {
		t.Fatal("sem sessão")
	}
	rec := postJSON(srv, "/api/phone/resume", `{"token":"`+sess+`"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resume %d %s", rec.Code, rec.Body.String())
	}
	var ck *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == phoneCookie {
			ck = c
		}
	}
	if ck == nil || ck.Value != sess || !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie: %+v", ck)
	}
	if len(a.deviceViews()) != 1 {
		t.Fatal("resume criou aparelho novo")
	}
}

func TestResumeRefusesUnknownOrRevokedSession(t *testing.T) {
	srv, a := newGateServer(t)
	if rec := postJSON(srv, "/api/phone/resume", `{"token":"sessao-inventada-aaaaaaaaaaaaaaaa"}`, ""); rec.Code != http.StatusUnauthorized || sessionCookie(rec) != "" {
		t.Fatalf("sessão inventada: %d", rec.Code)
	}
	if rec := postJSON(srv, "/api/phone/resume", `{"token":""}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("vazio: %d", rec.Code)
	}
	tok, _, _ := a.pairCreate()
	sess := sessionCookie(postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, ""))
	a.revokeAllDevices()
	if rec := postJSON(srv, "/api/phone/resume", `{"token":"`+sess+`"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revogado: %d", rec.Code)
	}
}

func TestResumeNeedsOrigin(t *testing.T) {
	srv, a := newGateServer(t)
	tok, _, _ := a.pairCreate()
	sess := sessionCookie(postJSON(srv, "/api/phone/pair", `{"token":"`+tok+`"}`, ""))
	r := httptest.NewRequest(http.MethodPost, "/api/phone/resume", strings.NewReader(`{"token":"`+sess+`"}`))
	r.Header.Set("Origin", "https://outro.exemplo.com")
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, r)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("origem errada: %d", rec.Code)
	}
}

func TestResumeLocksAfterManyWrongTries(t *testing.T) {
	srv, _ := newGateServer(t)
	locked := false
	for i := 0; i < 30; i++ {
		rec := postJSON(srv, "/api/phone/resume", `{"token":"errada-`+strings.Repeat("x", i+20)+`"}`, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "desconectado") {
			locked = true
			break
		}
	}
	if !locked {
		t.Fatal("erros seguidos não travaram o IP")
	}
}

func TestDeviceNameForNativeApp(t *testing.T) {
	for ua, want := range map[string]string{
		"BethStudioApp/0.2.6 (iPhone)":  "iPhone — app Beth Studio",
		"BethStudioApp/0.2.6 (Android)": "Android — app Beth Studio",
	} {
		if got := deviceNameFromUA(ua); got != want {
			t.Fatalf("%q: %q", ua, got)
		}
	}
}
