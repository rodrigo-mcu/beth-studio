package tunel

// Configuração automática do túnel com nome pela API da Cloudflare.
//
// Fontes (conferidas em 2026-11-25):
//   - Criar túnel gerido remotamente por API (permissões, POST cfd_tunnel com config_src=cloudflare, PUT configurations com
//     ingress e regra final http_status:404, POST dns_records CNAME proxied para <id>.cfargotunnel.com):
//     https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/get-started/create-remote-tunnel-api/
//   - Token do túnel: GET /accounts/{account_id}/cfd_tunnel/{tunnel_id}/token
//     https://developers.cloudflare.com/api/resources/zero_trust/subresources/tunnels/subresources/cloudflared/subresources/token/
//   - Verificar token: GET /user/tokens/verify (e /accounts/{id}/tokens/verify para token de conta)
//     https://developers.cloudflare.com/api/resources/user/subresources/tokens/methods/verify/
//   - Zonas e DNS: GET /zones?name=, GET/POST/DELETE /zones/{id}/dns_records
//     https://developers.cloudflare.com/api/resources/dns/subresources/records/
//
// Permissões mínimas do token de API: Account › Cloudflare Tunnel › Edit; Zone › DNS › Edit (só na zona escolhida);
// Zone › Zone › Read.
//
// O token de API e o do túnel nunca entram em erro, log nem estado: toda mensagem é montada sem eles e passa por
// limpar() antes de sair.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// URLApiCloudflare: a base da API da Cloudflare.
const URLApiCloudflare = "https://api.cloudflare.com/client/v4"

// PrefixoTunel marca os túneis criados pelo Beth Studio (o Beth Studio só reaproveita e só apaga túneis com este prefixo).
const PrefixoTunel = "bethstudio-"

var reTokenAPI = regexp.MustCompile(`^[A-Za-z0-9_\-]{20,120}$`)

// Erros para o dono.
var (
	ErrTokenAPIFormato     = errors.New("o token de API da Cloudflare tem só letras, números, - e _ (sem espaços); copie de novo no painel")
	ErrTokenAPIInvalido    = errors.New("a Cloudflare não aceitou o token de API: ele pode estar errado, vencido ou revogado; crie outro")
	ErrCFSemPermissao      = errors.New("o token de API não tem permissão para isto; confira: Account › Cloudflare Tunnel › Edit, Zone › DNS › Edit e Zone › Zone › Read")
	ErrCFZonaNaoAchada     = errors.New("não achei a zona deste endereço na sua conta Cloudflare; confira o endereço e se o token enxerga essa zona (Zone › Zone › Read)")
	ErrCFHostSemSubdominio = errors.New("use um subdomínio (ex.: celular.seudominio.com.br), não o domínio inteiro")
	ErrCFSemApi            = errors.New("não consegui falar com a API da Cloudflare; confira a internet")
	ErrCFTempo             = errors.New("a Cloudflare demorou demais para responder")
)

// ConflitoDNSError: já existe um registro com esse nome apontando para outra coisa. Nada foi alterado.
type ConflitoDNSError struct{ Tipo, Host string }

func (e *ConflitoDNSError) Error() string {
	return fmt.Sprintf("já existe um registro %s para %s; escolha outro nome ou apague-o no painel", e.Tipo, e.Host)
}

// ParamsCF: o que a configuração automática precisa.
type ParamsCF struct {
	TokenAPI string
	Host     string
	Porta    int
	// Base e HTTP: ganchos de teste (padrão: API de verdade, cliente com timeout).
	Base string
	HTTP *http.Client
	// AoPasso: avisa o andamento (frase curta). Pode ser nil.
	AoPasso func(string)
}

// ResultadoCF: o que ficou na Cloudflare e o que o Beth Studio precisa guardar.
type ResultadoCF struct {
	ContaID    string   `json:"conta_id"`
	ZonaID     string   `json:"zona_id"`
	ZonaNome   string   `json:"zona_nome"`
	TunelID    string   `json:"tunel_id"`
	TunelNome  string   `json:"tunel_nome"`
	RegistroID string   `json:"registro_id"`
	Host       string   `json:"host"`
	TunelNovo  bool     `json:"tunel_novo"`
	TokenTunel string   `json:"-"` // nunca serializado
	Avisos     []string `json:"avisos,omitempty"`
}

// IDsCF: o que o Beth Studio criou (guardado na config), para a remoção.
type IDsCF struct {
	ContaID, ZonaID, TunelID, RegistroID, Host string
}

type clienteCF struct {
	base  string
	http  *http.Client
	token string
}

func novoClienteCF(base, token string, h *http.Client) *clienteCF {
	if base == "" {
		base = URLApiCloudflare
	}
	if h == nil {
		h = &http.Client{Timeout: 20 * time.Second}
	}
	return &clienteCF{base: strings.TrimRight(base, "/"), http: h, token: token}
}

type respCF struct {
	Success bool            `json:"success"`
	Errors  []erroCF        `json:"errors"`
	Result  json.RawMessage `json:"result"`
}
type erroCF struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// erroAPI: erro da API já traduzido. status 0 = falha de rede.
type erroAPI struct {
	status int
	codigo int
	acao   string
}

func (e *erroAPI) Error() string {
	return fmt.Sprintf("a Cloudflare recusou (%s): HTTP %d, código %d", e.acao, e.status, e.codigo)
}

// semToken devolve o próprio erro (preserva o tipo) se ele não leva o token; senão, uma cópia limpa.
func (c *clienteCF) semToken(err error) error {
	if m := c.limpar(err.Error()); m != err.Error() {
		return errors.New(m)
	}
	return err
}

func (c *clienteCF) limpar(s string) string {
	if c.token != "" {
		s = strings.ReplaceAll(s, c.token, "***")
	}
	return s
}

// chamar faz a requisição e devolve o campo result. 404 vira erroAPI{status:404} para quem quiser tratar.
func (c *clienteCF) chamar(ctx context.Context, metodo, caminho string, corpo any, acao string) (json.RawMessage, error) {
	var rd io.Reader
	if corpo != nil {
		b, _ := json.Marshal(corpo)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, c.base+caminho, rd)
	if err != nil {
		return nil, ErrCFSemApi
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var ne interface{ Timeout() bool }
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, ErrCFTempo
		}
		return nil, ErrCFSemApi
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var r respCF
	_ = json.Unmarshal(b, &r)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && (r.Success || len(r.Errors) == 0) {
		return r.Result, nil
	}
	cod := 0
	if len(r.Errors) > 0 {
		cod = r.Errors[0].Code
	}
	return nil, &erroAPI{status: resp.StatusCode, codigo: cod, acao: acao}
}

// traduzir: erro da API para a frase do dono.
func traduzir(err error, acao string) error {
	var e *erroAPI
	if !errors.As(err, &e) {
		return err
	}
	switch {
	case e.status == http.StatusUnauthorized:
		return ErrTokenAPIInvalido
	case e.status == http.StatusForbidden:
		return fmt.Errorf("%w (falhou ao %s)", ErrCFSemPermissao, acao)
	case e.status == http.StatusTooManyRequests:
		return errors.New("a Cloudflare pediu para esperar (muitas chamadas); tente de novo em um minuto")
	}
	return fmt.Errorf("a Cloudflare recusou ao %s (HTTP %d, código %d)", acao, e.status, e.codigo)
}

func (p ParamsCF) passo(s string) {
	if p.AoPasso != nil {
		p.AoPasso(s)
	}
}

// NomeDoTunel: "bethstudio-<subdomínio>" (sem repetir o prefixo se o subdomínio já começa por ele).
func NomeDoTunel(host, zona string) string {
	sub := strings.TrimSuffix(strings.TrimSuffix(host, zona), ".")
	sub = strings.ReplaceAll(sub, ".", "-")
	if strings.HasPrefix(sub, PrefixoTunel) {
		return sub
	}
	return PrefixoTunel + sub
}

type zonaCF struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Account struct {
		ID string `json:"id"`
	} `json:"account"`
}

type registroCF struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

type tunelCF struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	ConfigSrc string `json:"config_src"`
	DeletedAt string `json:"deleted_at"`
	Token     string `json:"token"`
}

// achaZona: a zona mais específica que contém o host, entre as que o token enxerga.
func (c *clienteCF) achaZona(ctx context.Context, host string) (*zonaCF, error) {
	partes := strings.Split(host, ".")
	for i := 0; i+2 <= len(partes); i++ {
		cand := strings.Join(partes[i:], ".")
		raw, err := c.chamar(ctx, http.MethodGet, "/zones?name="+url.QueryEscape(cand), nil, "procurar a zona")
		if err != nil {
			return nil, traduzir(err, "procurar a zona (Zone › Zone › Read)")
		}
		var zs []zonaCF
		if json.Unmarshal(raw, &zs) != nil {
			continue
		}
		for _, z := range zs {
			if strings.EqualFold(z.Name, cand) {
				z := z
				return &z, nil
			}
		}
	}
	return nil, ErrCFZonaNaoAchada
}

func (c *clienteCF) registros(ctx context.Context, zona, nome string) ([]registroCF, error) {
	raw, err := c.chamar(ctx, http.MethodGet, "/zones/"+zona+"/dns_records?name="+url.QueryEscape(nome)+"&per_page=100", nil, "ler o DNS")
	if err != nil {
		return nil, traduzir(err, "ler o DNS (Zone › DNS › Edit)")
	}
	var rs []registroCF
	_ = json.Unmarshal(raw, &rs)
	return rs, nil
}

type regraIngress struct {
	Hostname      string          `json:"hostname,omitempty"`
	Path          string          `json:"path,omitempty"`
	Service       string          `json:"service"`
	OriginRequest json.RawMessage `json:"originRequest,omitempty"`
}

// ConfigurarAutomatico faz tudo pela API, na ordem que não deixa o DNS apontar para um túnel sem rota. Nada é alterado
// se o DNS tiver conflito (o DNS é verificado antes de criar qualquer coisa).
func ConfigurarAutomatico(ctx context.Context, p ParamsCF) (*ResultadoCF, error) {
	p.TokenAPI = strings.TrimSpace(p.TokenAPI)
	p.Host = strings.ToLower(strings.TrimSpace(p.Host))
	if !reTokenAPI.MatchString(p.TokenAPI) {
		return nil, ErrTokenAPIFormato
	}
	if !HostValido(p.Host) {
		return nil, ErrHostInvalido
	}
	if p.Porta <= 0 || p.Porta > 65535 {
		return nil, errors.New("porta do conector inválida")
	}
	c := novoClienteCF(p.Base, p.TokenAPI, p.HTTP)
	res, err := configurar(ctx, c, p)
	if err != nil {
		return nil, c.semToken(err)
	}
	return res, nil
}

func configurar(ctx context.Context, c *clienteCF, p ParamsCF) (*ResultadoCF, error) {
	p.passo("Verificando o token de API…")
	// token de usuário; token de conta usa outra rota, conferida depois que a conta é conhecida
	_, errUser := c.chamar(ctx, http.MethodGet, "/user/tokens/verify", nil, "verificar o token")

	p.passo("Procurando a zona do endereço…")
	z, err := c.achaZona(ctx, p.Host)
	if err != nil {
		return nil, err
	}
	if z.Account.ID == "" {
		return nil, ErrCFZonaNaoAchada
	}
	if errUser != nil {
		// token de conta (account-owned): confere pela rota da conta
		if _, e2 := c.chamar(ctx, http.MethodGet, "/accounts/"+z.Account.ID+"/tokens/verify", nil, "verificar o token"); e2 != nil {
			var ea *erroAPI
			if errors.As(e2, &ea) && ea.status == http.StatusUnauthorized {
				return nil, ErrTokenAPIInvalido
			}
			// outro erro: a zona foi lida com o token, então ele vale; segue
		}
	}
	if !strings.EqualFold(z.Status, "active") && z.Status != "" {
		return nil, errors.New("a zona " + z.Name + " ainda não está ativa na Cloudflare")
	}
	if p.Host == strings.ToLower(z.Name) {
		return nil, ErrCFHostSemSubdominio
	}
	res := &ResultadoCF{ContaID: z.Account.ID, ZonaID: z.ID, ZonaNome: z.Name, Host: p.Host}
	res.TunelNome = NomeDoTunel(p.Host, strings.ToLower(z.Name))

	// 1) DNS: só olha (conflito para antes de criar qualquer coisa)
	p.passo("Conferindo o DNS…")
	exist, err := c.registros(ctx, z.ID, p.Host)
	if err != nil {
		return nil, err
	}
	res.Avisos = append(res.Avisos, c.avisoCuringa(ctx, z, p.Host)...)

	// 2) túnel: reaproveita o do Beth Studio com este nome ou cria
	p.passo("Preparando o túnel…")
	tn, err := c.tunelNosso(ctx, res.ContaID, res.TunelNome)
	if err != nil {
		return nil, err
	}
	alvo := ""
	if tn != nil {
		alvo = tn.ID + ".cfargotunnel.com"
	}
	// conflito: qualquer registro com este nome que não seja um CNAME para o túnel do Beth Studio
	var reaproveitar *registroCF
	for i, r := range exist {
		if !strings.EqualFold(r.Name, p.Host) {
			continue
		}
		if tn != nil && strings.EqualFold(r.Type, "CNAME") && strings.EqualFold(strings.TrimSuffix(r.Content, "."), alvo) {
			reaproveitar = &exist[i]
			continue
		}
		return nil, &ConflitoDNSError{Tipo: strings.ToUpper(r.Type), Host: p.Host}
	}
	if tn == nil {
		raw, err := c.chamar(ctx, http.MethodPost, "/accounts/"+res.ContaID+"/cfd_tunnel", map[string]string{"name": res.TunelNome, "config_src": "cloudflare"}, "criar o túnel")
		if err != nil {
			return nil, traduzir(err, "criar o túnel (Account › Cloudflare Tunnel › Edit)")
		}
		var novo tunelCF
		if json.Unmarshal(raw, &novo) != nil || novo.ID == "" {
			return nil, errors.New("resposta inesperada da Cloudflare ao criar o túnel")
		}
		tn = &novo
		res.TunelNovo = true
	}
	res.TunelID = tn.ID

	// 3) ingress: mantém as outras regras de um túnel reaproveitado; a nossa vem primeiro; a final é http_status:404
	p.passo("Gravando a rota do túnel…")
	if err := c.gravarIngress(ctx, res, p); err != nil {
		return nil, err
	}

	// 4) DNS
	if reaproveitar != nil {
		res.RegistroID = reaproveitar.ID
		if !reaproveitar.Proxied {
			res.Avisos = append(res.Avisos, "O registro DNS já existia sem o proxy da Cloudflare ligado; deixei como estava.")
		}
	} else {
		p.passo("Criando o registro DNS…")
		raw, err := c.chamar(ctx, http.MethodPost, "/zones/"+z.ID+"/dns_records",
			map[string]any{"type": "CNAME", "name": p.Host, "content": res.TunelID + ".cfargotunnel.com", "proxied": true, "ttl": 1}, "criar o DNS")
		if err != nil {
			var ea *erroAPI
			if errors.As(err, &ea) && ea.status == http.StatusBadRequest {
				return nil, &ConflitoDNSError{Tipo: "DNS", Host: p.Host}
			}
			return nil, traduzir(err, "criar o registro DNS (Zone › DNS › Edit)")
		}
		var r registroCF
		if json.Unmarshal(raw, &r) != nil || r.ID == "" {
			return nil, errors.New("resposta inesperada da Cloudflare ao criar o DNS")
		}
		res.RegistroID = r.ID
	}

	// 5) token do túnel
	p.passo("Pegando o token do túnel…")
	raw, err := c.chamar(ctx, http.MethodGet, "/accounts/"+res.ContaID+"/cfd_tunnel/"+res.TunelID+"/token", nil, "pegar o token do túnel")
	if err != nil {
		return nil, traduzir(err, "pegar o token do túnel (Account › Cloudflare Tunnel › Edit)")
	}
	var tok string
	if json.Unmarshal(raw, &tok) != nil || !tokenValido(tok) {
		return nil, errors.New("a Cloudflare devolveu um token de túnel que o Beth Studio não reconhece")
	}
	res.TokenTunel = tok
	return res, nil
}

// avisoCuringa: um registro *.dominio não conflita (o específico tem precedência); só avisa.
func (c *clienteCF) avisoCuringa(ctx context.Context, z *zonaCF, host string) []string {
	partes := strings.Split(host, ".")
	for i := 1; i+1 < len(partes); i++ {
		anc := strings.Join(partes[i:], ".")
		if !strings.HasSuffix(anc, strings.ToLower(z.Name)) {
			break
		}
		rs, err := c.registros(ctx, z.ID, "*."+anc)
		if err != nil {
			return nil
		}
		for _, r := range rs {
			if strings.EqualFold(r.Name, "*."+anc) {
				return []string{"Existe um registro curinga (*." + anc + "); ele continua valendo para os outros nomes, e o registro específico de " + host + " tem precedência."}
			}
		}
	}
	return nil
}

func (c *clienteCF) tunelNosso(ctx context.Context, conta, nome string) (*tunelCF, error) {
	raw, err := c.chamar(ctx, http.MethodGet, "/accounts/"+conta+"/cfd_tunnel?is_deleted=false&name="+url.QueryEscape(nome), nil, "listar túneis")
	if err != nil {
		return nil, traduzir(err, "listar os túneis (Account › Cloudflare Tunnel › Edit)")
	}
	var ts []tunelCF
	_ = json.Unmarshal(raw, &ts)
	for _, t := range ts {
		if t.Name == nome && t.DeletedAt == "" {
			if !strings.HasPrefix(t.Name, PrefixoTunel) {
				return nil, errors.New("já existe um túnel chamado " + nome + " que não é do Beth Studio; escolha outro endereço")
			}
			if t.ConfigSrc != "" && t.ConfigSrc != "cloudflare" {
				return nil, errors.New("o túnel " + nome + " é gerido por arquivo local, não pelo painel; escolha outro endereço")
			}
			t := t
			return &t, nil
		}
	}
	return nil, nil
}

func (c *clienteCF) gravarIngress(ctx context.Context, res *ResultadoCF, p ParamsCF) error {
	caminho := "/accounts/" + res.ContaID + "/cfd_tunnel/" + res.TunelID + "/configurations"
	servico := "http://127.0.0.1:" + strconv.Itoa(p.Porta)
	regras := []regraIngress{{Hostname: p.Host, Service: servico, OriginRequest: json.RawMessage(`{}`)}}
	if !res.TunelNovo {
		if raw, err := c.chamar(ctx, http.MethodGet, caminho, nil, "ler a rota"); err == nil {
			var cfg struct {
				Config struct {
					Ingress []regraIngress `json:"ingress"`
				} `json:"config"`
			}
			if json.Unmarshal(raw, &cfg) == nil {
				for _, r := range cfg.Config.Ingress {
					if r.Hostname == "" || strings.EqualFold(r.Hostname, p.Host) {
						continue // a regra final e a nossa antiga saem; a final volta abaixo
					}
					regras = append(regras, r)
				}
			}
		}
	}
	regras = append(regras, regraIngress{Service: "http_status:404"})
	_, err := c.chamar(ctx, http.MethodPut, caminho, map[string]any{"config": map[string]any{"ingress": regras}}, "gravar a rota")
	if err != nil {
		return traduzir(err, "gravar a rota do túnel (Account › Cloudflare Tunnel › Edit)")
	}
	return nil
}

// ConferirDeFora espera o túnel ficar saudável (pela API) e confere que https://<host>/manifest.webmanifest
// devolve o manifesto do Beth Studio. urlConferencia/espera são ganchos de teste (nil/0 = padrão: https e 90 s).
func ConferirDeFora(ctx context.Context, p ParamsCF, ids IDsCF, urlConferencia string, espera time.Duration, intervalo time.Duration) error {
	if espera <= 0 {
		espera = 90 * time.Second
	}
	if intervalo <= 0 {
		intervalo = 2 * time.Second
	}
	if urlConferencia == "" {
		urlConferencia = "https://" + ids.Host + "/manifest.webmanifest"
	}
	c := novoClienteCF(p.Base, strings.TrimSpace(p.TokenAPI), p.HTTP)
	limite := time.Now().Add(espera)
	pausa := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(intervalo):
			return nil
		}
	}
	saudavel := false
	for !saudavel {
		raw, err := c.chamar(ctx, http.MethodGet, "/accounts/"+ids.ContaID+"/cfd_tunnel/"+ids.TunelID, nil, "ver o túnel")
		if err == nil {
			var t tunelCF
			if json.Unmarshal(raw, &t) == nil && t.Status == "healthy" {
				saudavel = true
				break
			}
		} else {
			var ea *erroAPI
			if errors.As(err, &ea) && (ea.status == 401 || ea.status == 403) {
				return errors.New(c.limpar(traduzir(err, "ver o túnel").Error()))
			}
		}
		if time.Now().After(limite) {
			return errors.New("o túnel não ficou saudável na Cloudflare a tempo; veja a mensagem do túnel e tente de novo")
		}
		if err := pausa(); err != nil {
			return err
		}
	}
	cli := p.HTTP
	if cli == nil {
		cli = &http.Client{Timeout: 10 * time.Second}
	}
	for {
		if achou := conferirURL(ctx, cli, urlConferencia); achou {
			return nil
		}
		if time.Now().After(limite) {
			return errors.New("o túnel está no ar, mas https://" + ids.Host + " ainda não devolve o Beth Studio (o DNS pode demorar alguns minutos); tente ligar de novo daqui a pouco")
		}
		if err := pausa(); err != nil {
			return err
		}
	}
}

func conferirURL(ctx context.Context, cli *http.Client, u string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	resp, err := cli.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var j struct {
		Name string `json:"name"`
	}
	return json.Unmarshal(b, &j) == nil && j.Name == "Beth Studio"
}

// RemoverAutomatico apaga o registro DNS e o túnel que o Beth Studio criou, só se ainda forem os que ele criou (id, tipo,
// conteúdo e nome conferem). Devolve as frases do que foi feito e do que ficou (para o dono apagar no painel). O túnel
// local precisa estar desligado antes (o chamador desliga).
func RemoverAutomatico(ctx context.Context, p ParamsCF, ids IDsCF) (feito []string, err error) {
	p.TokenAPI = strings.TrimSpace(p.TokenAPI)
	if !reTokenAPI.MatchString(p.TokenAPI) {
		return nil, ErrTokenAPIFormato
	}
	if ids.ContaID == "" || ids.TunelID == "" {
		return nil, errors.New("o Beth Studio não tem registro de uma configuração automática para remover")
	}
	c := novoClienteCF(p.Base, p.TokenAPI, p.HTTP)
	defer func() {
		if err != nil {
			err = c.semToken(err)
		}
	}()
	esperado := ids.TunelID + ".cfargotunnel.com"
	if ids.RegistroID != "" && ids.ZonaID != "" {
		raw, e := c.chamar(ctx, http.MethodGet, "/zones/"+ids.ZonaID+"/dns_records/"+ids.RegistroID, nil, "ler o registro DNS")
		var ea *erroAPI
		switch {
		case e == nil:
			var r registroCF
			_ = json.Unmarshal(raw, &r)
			if r.ID == ids.RegistroID && strings.EqualFold(r.Type, "CNAME") && strings.EqualFold(r.Name, ids.Host) && strings.EqualFold(strings.TrimSuffix(r.Content, "."), esperado) {
				if _, e := c.chamar(ctx, http.MethodDelete, "/zones/"+ids.ZonaID+"/dns_records/"+ids.RegistroID, nil, "apagar o registro DNS"); e != nil {
					return feito, traduzir(e, "apagar o registro DNS (Zone › DNS › Edit)")
				}
				feito = append(feito, "Registro DNS de "+ids.Host+" apagado.")
			} else {
				feito = append(feito, "O registro DNS de "+ids.Host+" mudou desde que o Beth Studio o criou; não mexi. Apague-o no painel da Cloudflare (DNS) se quiser.")
			}
		case errors.As(e, &ea) && ea.status == http.StatusNotFound:
			feito = append(feito, "O registro DNS já não existia.")
		default:
			return feito, traduzir(e, "ler o registro DNS (Zone › DNS › Edit)")
		}
	}
	caminho := "/accounts/" + ids.ContaID + "/cfd_tunnel/" + ids.TunelID
	raw, e := c.chamar(ctx, http.MethodGet, caminho, nil, "ler o túnel")
	var ea *erroAPI
	switch {
	case e == nil:
		var t tunelCF
		_ = json.Unmarshal(raw, &t)
		switch {
		case t.DeletedAt != "":
			feito = append(feito, "O túnel já estava apagado.")
		case t.ID != ids.TunelID || !strings.HasPrefix(t.Name, PrefixoTunel):
			feito = append(feito, "O túnel não é mais o que o Beth Studio criou; não mexi. Apague-o no painel (Networking › Tunnels) se quiser.")
		default:
			_, _ = c.chamar(ctx, http.MethodDelete, caminho+"/connections", nil, "limpar as conexões do túnel")
			if _, e := c.chamar(ctx, http.MethodDelete, caminho, nil, "apagar o túnel"); e != nil {
				return feito, traduzir(e, "apagar o túnel (Account › Cloudflare Tunnel › Edit)")
			}
			feito = append(feito, "Túnel "+t.Name+" apagado.")
		}
	case errors.As(e, &ea) && ea.status == http.StatusNotFound:
		feito = append(feito, "O túnel já não existia.")
	default:
		return feito, traduzir(e, "ler o túnel (Account › Cloudflare Tunnel › Edit)")
	}
	return feito, nil
}

// ValidarTokenAPI: confere só o formato do token de API (sem rede). A mensagem nunca leva o token.
func ValidarTokenAPI(t string) error {
	if !reTokenAPI.MatchString(strings.TrimSpace(t)) {
		return ErrTokenAPIFormato
	}
	return nil
}
