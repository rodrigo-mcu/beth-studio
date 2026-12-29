//go:build windows

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A porta da placa do WSL só atende os caminhos de agente, com o token.
func TestPonteWSLHandlerOnlyAgentRoutesWithToken(t *testing.T) {
	withTempSettings(t)
	if err := settings.setPonte(PonteSettings{Enabled: true, WSLLinux: true}); err != nil {
		t.Fatal(err)
	}
	s := &server{token: "token-da-janela", ponteToken: "segredo-de-teste"}
	h := s.ponteWSLHandler()
	call := func(method, path, tok string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(`{"id":"x","name":"t","side":"wsl"}`))
		if tok != "" {
			r.Header.Set(tokenHeader, tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := call("POST", "/api/ponte/agents", ""); c != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", c)
	}
	if c := call("POST", "/api/ponte/agents", "token-da-janela"); c != http.StatusUnauthorized {
		t.Fatalf("o token da janela não vale na porta do WSL: %d", c)
	}
	if c := call("POST", "/api/ponte/agents", "errado"); c != http.StatusUnauthorized {
		t.Fatalf("token errado: %d", c)
	}
	for _, p := range []string{"/api/ponte/setup", "/api/ponte/enable", "/api/ponte", "/api/settings", "/ws", "/api/ponte/wsl-linux", "/api/ponte/mensagens", "/api/ponte/mensagens/apagar"} {
		if c := call("POST", p, "segredo-de-teste"); c != http.StatusNotFound {
			t.Fatalf("%s devia ficar fora da porta do WSL: %d", p, c)
		}
	}
	if c := call("GET", "/api/ponte/agents", "segredo-de-teste"); c != http.StatusNotFound {
		t.Fatalf("GET: %d", c)
	}
	if c := call("POST", "/api/ponte/agents", "segredo-de-teste"); c != http.StatusOK {
		t.Fatalf("agents com token: %d", c)
	}
}

func TestPonteWSLFirewallScriptIsNarrow(t *testing.T) {
	sc := ponteWSLFirewallScript()
	for _, want := range []string{"-Direction Inbound", "-LocalPort 47920", "-RemoteAddress 172.16.0.0/12", "-Protocol TCP"} {
		if !strings.Contains(sc, want) {
			t.Fatalf("regra sem %q:\n%s", want, sc)
		}
	}
}
