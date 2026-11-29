package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func withTempSecrets(t *testing.T) {
	t.Helper()
	old := secrets
	secrets = &secretStore{}
	secrets.load(t.TempDir())
	t.Cleanup(func() { secrets = old })
	if err := secrets.set("teste", "x"); err != nil {
		t.Skipf("cofre indisponível neste ambiente: %v", err)
	}
}

func TestPhoneCFModeConfigured(t *testing.T) {
	withTempSecrets(t)
	a := &phoneAuth{dir: t.TempDir()}
	_ = secrets.set("phone_domain", "celular.exemplo.com")
	_ = secrets.set("phone_password_hash", "$2a$04$abcdefghijklmnopqrstuuJ4f0kPpH0a8m5cM2H9yQf0bq3c1m2a")
	a.load()
	if _, ok := a.configured(); ok {
		t.Fatal("sem linha do proxy e sem túnel não pode contar como configurado")
	}
	_ = secrets.set("phone_mode", phoneModeCloudflare)
	a.load()
	if d, ok := a.configured(); !ok || d != "celular.exemplo.com" {
		t.Fatalf("túnel da Cloudflare: %q %v", d, ok)
	}
	if !phoneCFMode() {
		t.Fatal("phoneCFMode")
	}
}

func TestPhoneCFHandlerClientIP(t *testing.T) {
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = phoneClientIP(r) })
	wrap := phoneCFHandler(h)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-BethStudio-Client", "6.6.6.6") // forjado
	wrap.ServeHTTP(httptest.NewRecorder(), r)
	if got != "127.0.0.1" {
		t.Fatalf("sem Cf-Connecting-Ip: %q", got)
	}
	r.Header.Set("Cf-Connecting-Ip", "200.1.2.3")
	wrap.ServeHTTP(httptest.NewRecorder(), r)
	if got != "200.1.2.3" {
		t.Fatalf("com Cf-Connecting-Ip: %q", got)
	}
}

func TestPhoneCFOnlyOnPC(t *testing.T) {
	if !remoteBlocked("/api/phone/cloudflare", http.MethodPost) {
		t.Fatal("/api/phone/cloudflare precisa ser só do PC")
	}
}
