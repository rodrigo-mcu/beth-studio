package tunel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func servidorDeArquivo(t *testing.T, corpo string, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(corpo))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func aceita(string, string) error { return nil }

func TestBaixarGravaOArquivoDepoisDeConferirAAssinatura(t *testing.T) {
	srv, _ := servidorDeArquivo(t, "conteudo do exe", 200)
	destino := filepath.Join(t.TempDir(), "Beth Studio", "cloudflared", "cloudflared.exe")
	var assinanteVisto string
	err := Baixar(context.Background(), OpcoesBaixar{URL: srv.URL + "/cloudflared.exe", Destino: destino, AceitarHTTP: true,
		Verificar: func(caminho, assinante string) error {
			assinanteVisto = assinante
			if b, _ := os.ReadFile(caminho); string(b) != "conteudo do exe" {
				t.Errorf("a conferência olhou outro arquivo: %q", b)
			}
			if caminho == destino {
				t.Error("a conferência deve rodar ANTES de o arquivo chegar ao destino")
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(destino); string(b) != "conteudo do exe" {
		t.Fatalf("destino = %q", b)
	}
	if assinanteVisto != AssinanteCloudflare || AssinanteCloudflare != "Cloudflare, Inc." {
		t.Fatalf("assinante conferido = %q", assinanteVisto)
	}
	sobras, _ := filepath.Glob(filepath.Join(filepath.Dir(destino), "*"))
	if len(sobras) != 1 {
		t.Fatalf("sobrou arquivo temporário: %v", sobras)
	}
}

func TestBaixarRecusaArquivoSemAssinaturaValida(t *testing.T) {
	srv, _ := servidorDeArquivo(t, "nao sou um exe assinado", 200)
	destino := filepath.Join(t.TempDir(), "cloudflared.exe")
	err := Baixar(context.Background(), OpcoesBaixar{URL: srv.URL, Destino: destino, AceitarHTTP: true,
		Verificar: func(string, string) error { return errors.New("sem assinatura") }})
	if !errors.Is(err, ErrAssinatura) {
		t.Fatalf("erro = %v, quero ErrAssinatura", err)
	}
	if _, e := os.Stat(destino); e == nil {
		t.Fatal("o arquivo recusado foi gravado no destino")
	}
	if sobras, _ := filepath.Glob(filepath.Join(filepath.Dir(destino), "*")); len(sobras) != 0 {
		t.Fatalf("sobrou o arquivo recusado: %v", sobras)
	}
	// um arquivo bom que já estava lá continua intacto
	_ = os.WriteFile(destino, []byte("antigo"), 0o755)
	_ = Baixar(context.Background(), OpcoesBaixar{URL: srv.URL, Destino: destino, AceitarHTTP: true, Verificar: func(string, string) error { return errors.New("x") }})
	if b, _ := os.ReadFile(destino); string(b) != "antigo" {
		t.Fatalf("destino antigo mudou: %q", b)
	}
}

func TestBaixarRecusaStatusRuimEArquivoGrande(t *testing.T) {
	srv, n := servidorDeArquivo(t, "x", 404)
	destino := filepath.Join(t.TempDir(), "cloudflared.exe")
	if err := Baixar(context.Background(), OpcoesBaixar{URL: srv.URL, Destino: destino, AceitarHTTP: true, Verificar: aceita}); err == nil || n.Load() != 1 {
		t.Fatalf("404: %v", err)
	}
	grande, _ := servidorDeArquivo(t, strings.Repeat("a", 100), 200)
	err := Baixar(context.Background(), OpcoesBaixar{URL: grande.URL, Destino: destino, AceitarHTTP: true, Verificar: aceita, MaxBytes: 50})
	if err == nil || !strings.Contains(err.Error(), "grande") {
		t.Fatalf("grande: %v", err)
	}
	if _, e := os.Stat(destino); e == nil {
		t.Fatal("arquivo grande demais foi gravado")
	}
}

func TestBaixarSoHTTPSNaProducao(t *testing.T) {
	srv, n := servidorDeArquivo(t, "x", 200)
	err := Baixar(context.Background(), OpcoesBaixar{URL: srv.URL, Destino: filepath.Join(t.TempDir(), "c.exe"), Verificar: aceita})
	if err == nil || n.Load() != 0 {
		t.Fatalf("http deveria ser recusado sem abrir conexão: %v", err)
	}
}

func TestRedirecionamentoSoParaHTTPSEPoucasVezes(t *testing.T) {
	https, _ := url.Parse("https://objects.githubusercontent.com/x")
	http1, _ := url.Parse("http://objects.githubusercontent.com/x")
	if politicaRedirecionamento(false)(&http.Request{URL: https}, make([]*http.Request, 2)) != nil {
		t.Fatal("https deveria passar")
	}
	if politicaRedirecionamento(false)(&http.Request{URL: http1}, make([]*http.Request, 1)) == nil {
		t.Fatal("redirecionamento para http deveria ser recusado")
	}
	if politicaRedirecionamento(false)(&http.Request{URL: https}, make([]*http.Request, 5)) == nil {
		t.Fatal("redirecionamentos demais deveriam ser recusados")
	}
}

func TestURLDoCloudflaredEFixaNoGithub(t *testing.T) {
	if URLCloudflared != "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe" {
		t.Fatalf("URL = %s", URLCloudflared)
	}
}

func TestGerenteBaixarMudaOEstado(t *testing.T) {
	g := Novo(t.TempDir(), nil)
	destino := filepath.Join(t.TempDir(), "cloudflared.exe")
	solta := make(chan struct{})
	g.baixar = func(ctx context.Context) (string, error) {
		<-solta
		return destino, nil
	}
	achado := ""
	g.localizar = func() string { return achado }
	if err := g.Baixar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e := g.Estado(); !e.Baixando {
		t.Fatalf("deveria estar baixando: %+v", e)
	}
	if err := g.Baixar(context.Background()); err == nil {
		t.Fatal("duas baixadas ao mesmo tempo")
	}
	achado = destino
	close(solta)
	for i := 0; i < 100 && g.Estado().Baixando; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if e := g.Estado(); e.Baixando || e.Exe != destino || e.ErroBaixar != "" {
		t.Fatalf("depois de baixar: %+v", e)
	}
	// falha: frase para o dono, sem caminho nem URL
	g.baixar = func(ctx context.Context) (string, error) { return "", ErrAssinatura }
	if err := g.Baixar(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && g.Estado().Baixando; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if e := g.Estado(); e.Baixando || !strings.Contains(e.ErroBaixar, "assinatura") {
		t.Fatalf("depois da falha: %+v", e)
	}
}
