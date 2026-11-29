//go:build windows

package tunel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Arquivo sem assinatura (o próprio binário de teste do Go não é assinado) é recusado pela conferência de verdade.
func TestVerificarAssinaturaRecusaArquivoSemAssinatura(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := VerificarAssinatura(exe, AssinanteCloudflare); err == nil {
		t.Fatal("binário sem assinatura foi aceito")
	}
	texto := filepath.Join(t.TempDir(), "falso.exe")
	_ = os.WriteFile(texto, []byte("MZ nao sou um exe de verdade"), 0o644)
	if err := VerificarAssinatura(texto, AssinanteCloudflare); err == nil {
		t.Fatal("arquivo falso foi aceito")
	}
}

// Fim a fim com a conferência de verdade: servidor falso entrega um arquivo sem assinatura; nada chega ao destino.
func TestBaixarComConferenciaDeVerdadeRecusaSemAssinatura(t *testing.T) {
	srv, _ := servidorDeArquivo(t, "MZ arquivo sem assinatura nenhuma", 200)
	destino := filepath.Join(t.TempDir(), "cloudflared", "cloudflared.exe")
	err := Baixar(context.Background(), OpcoesBaixar{URL: srv.URL, Destino: destino, AceitarHTTP: true})
	if !errors.Is(err, ErrAssinatura) {
		t.Fatalf("erro = %v", err)
	}
	if _, e := os.Stat(destino); e == nil {
		t.Fatal("arquivo sem assinatura foi para o destino")
	}
}

// Arquivo assinado de verdade (o Chrome, se estiver instalado): a assinatura vale, mas só o assinante certo passa.
func TestVerificarAssinaturaConfereOAssinante(t *testing.T) {
	chrome := `C:\Program Files\Google\Chrome\Application\chrome.exe`
	if _, err := os.Stat(chrome); err != nil {
		t.Skip("Chrome não está instalado neste computador")
	}
	if err := VerificarAssinatura(chrome, "Google LLC"); err != nil {
		t.Fatalf("assinante certo recusado: %v", err)
	}
	err := VerificarAssinatura(chrome, AssinanteCloudflare)
	if err == nil || !strings.Contains(err.Error(), "assinante") {
		t.Fatalf("assinante errado aceito ou erro estranho: %v", err)
	}
}
