package tunel

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const uuidTeste = "3f2b1c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"

// TokenDeTeste: um token sintético válido (a, t, s), em base64 padrão.
func tokenDeTeste() string {
	j := `{"a":"0123456789abcdef0123456789abcdef","t":"` + uuidTeste + `","s":"c2VncmVkby1kZS10ZXN0ZQ=="}`
	return base64.StdEncoding.EncodeToString([]byte(j))
}

func TestExtrairToken(t *testing.T) {
	tok := tokenDeTeste()
	urlTok := base64.RawURLEncoding.EncodeToString([]byte(`{"a":"ab","t":"` + uuidTeste + `","s":"??>>"}`))
	casos := []struct{ nome, entrada, quer string }{
		{"puro", tok, tok},
		{"puro com espaços", "  " + tok + "\r\n", tok},
		{"base64 url", urlTok, urlTok},
		{"service install", "cloudflared.exe service install " + tok, tok},
		{"service install aspas", `"C:\Program Files\cloudflared\cloudflared.exe" service install "` + tok + `"`, tok},
		{"tunnel run", "cloudflared tunnel run --token " + tok, tok},
		{"tunnel run igual", "cloudflared tunnel run --token=" + tok, tok},
		{"com quebras", "cloudflared.exe service install\r\n" + tok + "\r\n", tok},
		{"token quebrado em linhas", tok[:30] + "\n" + tok[30:], tok},
		{"comando com token quebrado", "cloudflared.exe service install " + tok[:30] + "\n" + tok[30:], tok},
	}
	for _, c := range casos {
		got, err := ExtrairToken(c.entrada)
		if err != nil || got != c.quer {
			t.Errorf("%s: got %q err %v", c.nome, got, err)
		}
	}
	if _, err := ExtrairToken(uuidTeste); err != ErrTokenUUID {
		t.Errorf("uuid: %v", err)
	}
	if _, err := ExtrairToken("cloudflared service install " + uuidTeste); err != ErrTokenUUID {
		t.Errorf("uuid em comando: %v", err)
	}
	if _, err := ExtrairToken("   "); err != ErrTokenVazio {
		t.Errorf("vazio: %v", err)
	}
	lixo := []string{"lixo qualquer", "eyJhIjoiYWJjIn0=", base64.StdEncoding.EncodeToString([]byte(`{"a":"x","t":"nao-uuid","s":"y"}`) ), tok[:20]}
	for _, l := range lixo {
		_, err := ExtrairToken(l)
		if err != ErrTokenLixo {
			t.Errorf("lixo %q: %v", l, err)
		}
		if err != nil && strings.Contains(err.Error(), l) {
			t.Errorf("a mensagem não pode ecoar a entrada")
		}
	}
}

func TestErroFatalDeToken(t *testing.T) {
	if !ErroFatalDeToken("2026-11-25T10:00:00Z ERR Provided Tunnel token is not valid.") {
		t.Error("deveria ser fatal")
	}
	if ErroFatalDeToken("INF Registered tunnel connection") || ErroFatalDeToken("ERR connection lost, retrying") {
		t.Error("não é fatal")
	}
}

func TestGerenteTokenRecusadoParaDeTentarERecusaOMesmoToken(t *testing.T) {
	c := novoCenario(t, `C:\falso\cloudflared.exe`)
	tok := tokenDeTeste()
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, tok, "celular.exemplo.com.br"); err != nil {
		t.Fatal(err)
	}
	p0 := c.proc(0)
	go p0.w.Write([]byte("ERR Provided Tunnel token is not valid.\n"))
	e := c.esperar(t, func(e Estado) bool { return e.Erro == ErrTokenRecusado.Error() })
	if e.Conectando || e.Ligado {
		t.Fatalf("deveria ter parado: %+v", e)
	}
	time.Sleep(60 * time.Millisecond) // várias esperas de 5 ms: não pode lançar outro
	c.mu.Lock()
	n := len(c.procs)
	c.mu.Unlock()
	if n != 1 {
		t.Fatalf("religou %d vezes", n)
	}
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, tok, "celular.exemplo.com.br"); err != ErrTokenRecusado {
		t.Fatalf("mesmo token deveria ser recusado: %v", err)
	}
	// outro token (ou salvar de novo) liga
	c.g.EsquecerRecusa()
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, tok, "celular.exemplo.com.br"); err != nil {
		t.Fatal(err)
	}
	if c.proc(1) == nil {
		t.Fatal("não ligou de novo")
	}
}
