package tunel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Baixar o cloudflared (para quem não tem winget). O arquivo só vai para o destino depois de a assinatura Authenticode
// valer e o assinante ser a Cloudflare; antes disso fica num arquivo temporário na mesma pasta, apagado se for recusado.

const (
	// URLCloudflared: a única origem. A tela não manda URL nenhuma.
	URLCloudflared = "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe"
	// AssinanteCloudflare: o nome do certificado que assina o cloudflared.exe.
	AssinanteCloudflare = "Cloudflare, Inc."

	maxBytesCloudflared = 150 << 20
)

// Erros para o dono (frases; nada de caminho nem de URL).
var (
	ErrAssinatura    = errors.New("o arquivo baixado foi recusado: a assinatura digital não confere com a Cloudflare, Inc.")
	ErrBaixarOcupado = errors.New("já está baixando o cloudflared")
)

// OpcoesBaixar: tudo o que os testes trocam. Os zeros valem o padrão de produção.
type OpcoesBaixar struct {
	URL     string
	Destino string
	// AceitarHTTP: só para teste (httptest). Em produção só https.
	AceitarHTTP bool
	Cliente     *http.Client
	// Verificar confere o arquivo (caminho, assinante esperado). nil = VerificarAssinatura (WinVerifyTrust).
	Verificar func(caminho, assinante string) error
	MaxBytes  int64
}

// politicaRedirecionamento: só https e no máximo 5 saltos (o GitHub redireciona para o armazenamento dele).
func politicaRedirecionamento(aceitarHTTP bool) func(*http.Request, []*http.Request) error {
	return func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("redirecionamentos demais")
		}
		if r.URL.Scheme != "https" && !aceitarHTTP {
			return errors.New("redirecionamento para endereço sem https")
		}
		return nil
	}
}

// Baixar baixa, confere e instala o cloudflared em o.Destino.
func Baixar(ctx context.Context, o OpcoesBaixar) error {
	if o.URL == "" {
		o.URL = URLCloudflared
	}
	if !strings.HasPrefix(o.URL, "https://") && !o.AceitarHTTP {
		return errors.New("só é aceito endereço https")
	}
	if o.Destino == "" {
		return errors.New("sem pasta de destino")
	}
	if o.Verificar == nil {
		o.Verificar = VerificarAssinatura
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = maxBytesCloudflared
	}
	cli := o.Cliente
	if cli == nil {
		cli = &http.Client{Timeout: 5 * time.Minute, CheckRedirect: politicaRedirecionamento(o.AceitarHTTP)}
	}
	dir := filepath.Dir(o.Destino)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("não foi possível criar a pasta do cloudflared")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.URL, nil)
	if err != nil {
		return errors.New("endereço de download inválido")
	}
	resp, err := cli.Do(req)
	if err != nil {
		return errors.New("não foi possível baixar o cloudflared (sem internet ou o GitHub não respondeu)")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("o download respondeu %d", resp.StatusCode)
	}
	if resp.ContentLength > o.MaxBytes {
		return errors.New("o arquivo é grande demais")
	}
	tmp, err := os.CreateTemp(dir, "cloudflared-baixando-*.exe")
	if err != nil {
		return errors.New("não foi possível gravar o arquivo baixado")
	}
	tmpNome := tmp.Name()
	pronto := false
	defer func() {
		if !pronto {
			_ = os.Remove(tmpNome)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, o.MaxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return errors.New("o download foi interrompido")
	}
	if n > o.MaxBytes {
		return errors.New("o arquivo é grande demais")
	}
	if err := o.Verificar(tmpNome, AssinanteCloudflare); err != nil {
		return ErrAssinatura
	}
	// troca: o antigo (se houver) sai do caminho primeiro; em uso, a troca falha com frase clara
	if err := os.Rename(tmpNome, o.Destino); err != nil {
		if rerr := os.Remove(o.Destino); rerr != nil && !os.IsNotExist(rerr) {
			return errors.New("o cloudflared atual está em uso; desligue o túnel e tente de novo")
		}
		if err := os.Rename(tmpNome, o.Destino); err != nil {
			return errors.New("não foi possível instalar o cloudflared")
		}
	}
	pronto = true
	return nil
}

// Baixar (do Gerente) baixa o cloudflared em segundo plano e volta logo: o estado fica "baixando" até terminar. Falha vira
// frase em Estado.ErroBaixar. Uma baixada por vez.
func (g *Gerente) Baixar(ctx context.Context) error {
	g.mu.Lock()
	if g.est.Baixando {
		g.mu.Unlock()
		return ErrBaixarOcupado
	}
	g.mu.Unlock()
	g.mudar(func(e *Estado) { e.Baixando, e.ErroBaixar = true, "" })
	go func() {
		_, err := g.baixar(ctx)
		g.mudar(func(e *Estado) {
			e.Baixando = false
			if err != nil {
				e.ErroBaixar = err.Error()
			}
			e.Exe = "" // a próxima leitura procura de novo
		})
	}()
	return nil
}

// baixarPadrao: do GitHub para o primeiro candidato (%LOCALAPPDATA%\Beth Studio\cloudflared\cloudflared.exe).
func baixarPadrao(ctx context.Context) (string, error) {
	cs := Candidatos(os.Getenv)
	if len(cs) == 0 {
		return "", errors.New("não achei a pasta local do Windows para guardar o cloudflared")
	}
	return cs[0], Baixar(ctx, OpcoesBaixar{Destino: cs[0]})
}
