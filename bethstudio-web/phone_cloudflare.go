package main

// Celular pelo túnel da Cloudflare, sem VPS (o mesmo código do Cardea, em
// tunel/). O dono digita o token de API e o endereço (ex.: celular.dominio);
// o Studio cria o túnel e o DNS pela API, baixa o cloudflared oficial (com a
// assinatura da Cloudflare conferida) e o mantém rodando. O cloudflared liga
// do PC para fora e entrega cada pedido numa porta só deste PC (127.0.0.1),
// atendida por servePhonePublic: senha, pareamento e aparelhos continuam
// aqui, como no caminho pelo bethstudio-proxy.
//
// Segredos (cofre DPAPI): phone_mode=cloudflare, phone_domain (o endereço),
// phone_cf_tunnel (token do túnel), phone_cf_ids (ids do que foi criado, para
// remover), phone_cf_port e, só se o dono pedir, phone_cf_api (token de API).

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"bethstudio-web/tunel"
)

const phoneModeCloudflare = "cloudflare"

type phoneCFState struct {
	mu      sync.Mutex
	busy    bool
	step    string
	err     string
	ready   bool
	notes   []string
	cancel  context.CancelFunc
	g       *tunel.Gerente
	ln      net.Listener
	srv     *http.Server
	baseCtx context.Context
	s       *server
}

var phoneCF = &phoneCFState{}

func phoneCFMode() bool {
	m, _ := secrets.get("phone_mode", nil)
	return m == phoneModeCloudflare
}

func (c *phoneCFState) gerente() *tunel.Gerente {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.g == nil {
		c.g = tunel.Novo(appDataDir(), nil)
	}
	return c.g
}

// runPhoneCloudflare: ao abrir o Studio, religa o túnel já configurado.
func (s *server) runPhoneCloudflare(ctx context.Context) {
	phoneCF.mu.Lock()
	phoneCF.baseCtx, phoneCF.s = ctx, s
	phoneCF.mu.Unlock()
	if !phoneCFMode() {
		return
	}
	if err := phoneCF.start(); err != nil {
		log.Printf("celular (cloudflare): %v", err)
		phoneCF.mu.Lock()
		phoneCF.err = err.Error()
		phoneCF.mu.Unlock()
	}
	<-ctx.Done()
	phoneCF.stop()
}

// phoneCFHandler: o que chega pelo cloudflared. O IP do celular vem do
// Cf-Connecting-IP (o X-BethStudio-Client é do bethstudio-proxy e não vale aqui).
func phoneCFHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del("X-BethStudio-Client")
		if ip := strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip")); ip != "" && net.ParseIP(ip) != nil {
			r.Header.Set("X-BethStudio-Client", ip)
		}
		next.ServeHTTP(w, r)
	})
}

// listen abre a porta local do túnel (a gravada, ou uma nova livre).
func (c *phoneCFState) listenLocked(port int) (int, error) {
	if c.ln != nil {
		return c.ln.Addr().(*net.TCPAddr).Port, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return 0, err
	}
	c.ln = ln
	c.srv = &http.Server{Handler: phoneCFHandler(http.HandlerFunc(c.s.servePhonePublic)), ReadHeaderTimeout: 20 * time.Second}
	go func(srv *http.Server, ln net.Listener) { _ = srv.Serve(ln) }(c.srv, ln)
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (c *phoneCFState) closeListenerLocked() {
	if c.srv != nil {
		_ = c.srv.Close()
	}
	c.srv, c.ln = nil, nil
}

// start: porta local + cloudflared com o token guardado.
func (c *phoneCFState) start() error {
	token, _ := secrets.get("phone_cf_tunnel", nil)
	host, _ := secrets.get("phone_domain", nil)
	portS, _ := secrets.get("phone_cf_port", nil)
	port, _ := strconv.Atoi(portS)
	if token == "" || host == "" || port <= 0 {
		return errors.New("o túnel da Cloudflare não está configurado; configure de novo")
	}
	c.mu.Lock()
	ctx := c.baseCtx
	_, err := c.listenLocked(port)
	c.mu.Unlock()
	if err != nil {
		return errors.New("a porta " + portS + " deste PC está ocupada por outro programa; configure o túnel de novo para escolher outra")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	g := c.gerente()
	if g.Localizar() == "" {
		if err := tunel.Baixar(ctx, tunel.OpcoesBaixar{Destino: tunel.Candidatos(os.Getenv)[0]}); err != nil {
			return err
		}
	}
	g.EsquecerRecusa()
	return g.Ligar(ctx, tunel.ModoNomeado, port, token, host)
}

func (c *phoneCFState) stop() {
	c.gerente().Desligar()
	c.mu.Lock()
	c.closeListenerLocked()
	c.mu.Unlock()
}

// linkView: o estado do túnel no formato de phoneSetupView.
func (c *phoneCFState) linkView() (string, string) {
	e := c.gerente().Estado()
	c.mu.Lock()
	busy, step, errS := c.busy, c.step, c.err
	c.mu.Unlock()
	switch {
	case busy:
		return "connecting", step
	case e.Ligado:
		return "up", ""
	case e.Conectando:
		return "connecting", e.Erro
	case e.Erro != "":
		return "down", e.Erro
	case errS != "":
		return "down", errS
	}
	return "down", "o túnel está desligado"
}

type phoneCFIDs struct {
	Conta, Zona, Tunel, Registro, Host string
}

// configure roda a configuração automática em segundo plano.
func (c *phoneCFState) configure(apiToken, host string, keep bool) error {
	apiToken = strings.TrimSpace(apiToken)
	if apiToken == "" {
		apiToken, _ = secrets.get("phone_cf_api", nil)
		keep = apiToken != ""
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if err := tunel.ValidarTokenAPI(apiToken); err != nil {
		return err
	}
	if !tunel.HostValido(host) {
		return errors.New("digite só o endereço, sem https:// nem barra (ex.: celular.seudominio.com.br)")
	}
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return errors.New("a configuração já está em andamento")
	}
	base := c.baseCtx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 5*time.Minute)
	c.busy, c.step, c.err, c.ready, c.notes, c.cancel = true, "Começando…", "", false, nil, cancel
	c.mu.Unlock()
	go func() {
		defer cancel()
		err := c.run(ctx, apiToken, host, keep)
		c.mu.Lock()
		c.busy, c.step, c.cancel = false, "", nil
		c.ready = err == nil
		if err != nil {
			switch {
			case errors.Is(err, context.Canceled):
				c.err = "Configuração cancelada."
			case errors.Is(err, context.DeadlineExceeded):
				c.err = "A configuração demorou demais; tente de novo (o que já foi criado é reaproveitado)."
			default:
				c.err = err.Error()
			}
			if c.g != nil {
				if e := c.g.Estado().Erro; strings.HasPrefix(e, tunel.MsgBloqueioLocal) {
					c.err = e
				}
			}
			log.Printf("celular (cloudflare): %s", c.err)
		} else {
			log.Printf("celular (cloudflare): pronto em %s", host)
		}
		c.mu.Unlock()
	}()
	return nil
}

func (c *phoneCFState) setStep(s string) {
	c.mu.Lock()
	c.step = s
	c.mu.Unlock()
}

func (c *phoneCFState) run(ctx context.Context, apiToken, host string, keep bool) error {
	// Para o caminho pelo bethstudio-proxy e o túnel antigo; a porta fica.
	c.gerente().Desligar()
	c.mu.Lock()
	portS, _ := secrets.get("phone_cf_port", nil)
	port, _ := strconv.Atoi(portS)
	got, err := c.listenLocked(port)
	if err != nil {
		got, err = c.listenLocked(0)
	}
	c.mu.Unlock()
	if err != nil {
		return errors.New("não consegui abrir uma porta local para o túnel")
	}
	port = got

	g := c.gerente()
	if g.Localizar() == "" {
		c.setStep("Baixando o cloudflared da Cloudflare…")
		if err := tunel.Baixar(ctx, tunel.OpcoesBaixar{Destino: tunel.Candidatos(os.Getenv)[0]}); err != nil {
			return err
		}
	}
	p := tunel.ParamsCF{TokenAPI: apiToken, Host: host, Porta: port, AoPasso: c.setStep}
	res, err := tunel.ConfigurarAutomatico(ctx, p)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.notes = res.Avisos
	base := c.baseCtx
	c.mu.Unlock()
	if base == nil {
		base = context.Background()
	}

	// O cloudflared vive com o Studio (base), não com esta configuração (ctx,
	// cancelado quando ela acaba). O modo só muda depois de conferido de fora:
	// se falhar, o caminho que já funcionava continua como estava.
	c.setStep("Ligando o túnel…")
	g.EsquecerRecusa()
	if err := g.Ligar(base, tunel.ModoNomeado, port, res.TokenTunel, host); err != nil {
		return c.giveBack(err)
	}
	c.setStep("Conferindo de ponta a ponta (pode levar um minuto)…")
	ids := tunel.IDsCF{ContaID: res.ContaID, ZonaID: res.ZonaID, TunelID: res.TunelID, RegistroID: res.RegistroID, Host: host}
	if err := tunel.ConferirDeFora(ctx, p, ids, "", 0, 0); err != nil {
		return c.giveBack(err)
	}

	raw, _ := json.Marshal(phoneCFIDs{res.ContaID, res.ZonaID, res.TunelID, res.RegistroID, host})
	for k, v := range map[string]string{
		"phone_cf_tunnel":   res.TokenTunel,
		"phone_cf_ids":      string(raw),
		"phone_cf_port":     strconv.Itoa(port),
		"phone_domain":      host,
		"phone_link_secret": "",
		"phone_mode":        phoneModeCloudflare,
	} {
		if err := secrets.set(k, v); err != nil {
			return errors.New("o túnel foi criado, mas não consegui guardar a configuração neste computador")
		}
	}
	if keep {
		_ = secrets.set("phone_cf_api", apiToken)
	} else {
		_ = secrets.set("phone_cf_api", "")
	}
	phone.load()
	kickPhoneLink() // o laço do proxy vê o modo novo e para
	return nil
}

// giveBack: a configuração nova falhou; desliga o túnel novo e, se o modo
// guardado já era a Cloudflare, religa o túnel que estava gravado.
func (c *phoneCFState) giveBack(err error) error {
	c.gerente().Desligar()
	if phoneCFMode() {
		if e := c.start(); e != nil {
			log.Printf("celular (cloudflare): %v", e)
		}
	}
	return err
}

// remove apaga na Cloudflare o que o Studio criou e volta ao modo sem túnel.
func (c *phoneCFState) remove(apiToken string) ([]string, error) {
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return nil, errors.New("a configuração está em andamento")
	}
	c.mu.Unlock()
	raw, _ := secrets.get("phone_cf_ids", nil)
	var ids phoneCFIDs
	_ = json.Unmarshal([]byte(raw), &ids)
	apiToken = strings.TrimSpace(apiToken)
	if apiToken == "" {
		apiToken, _ = secrets.get("phone_cf_api", nil)
	}
	c.stop()
	var feito []string
	if ids.Tunel != "" {
		if apiToken == "" {
			return nil, errors.New("digite o token de API para apagar o túnel e o DNS na Cloudflare (ou apague no painel: DNS de " + ids.Host + " e o túnel que começa com bethstudio-)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var err error
		feito, err = tunel.RemoverAutomatico(ctx, tunel.ParamsCF{TokenAPI: apiToken},
			tunel.IDsCF{ContaID: ids.Conta, ZonaID: ids.Zona, TunelID: ids.Tunel, RegistroID: ids.Registro, Host: ids.Host})
		if err != nil {
			return feito, err
		}
	}
	for _, k := range []string{"phone_cf_tunnel", "phone_cf_ids", "phone_cf_api", "phone_mode", "phone_domain"} {
		_ = secrets.set(k, "")
	}
	phone.load()
	c.mu.Lock()
	c.ready, c.err, c.notes = false, "", nil
	c.mu.Unlock()
	return feito, nil
}

// leaveForProxy: o dono colou a linha do bethstudio-proxy; o túnel para (o
// que existe na Cloudflare fica, para voltar depois).
func (c *phoneCFState) leaveForProxy() {
	if !phoneCFMode() {
		return
	}
	c.stop()
	_ = secrets.set("phone_mode", "")
}

func phoneCFView() map[string]any {
	c := phoneCF
	c.mu.Lock()
	v := map[string]any{"busy": c.busy, "step": c.step, "error": c.err, "ready": c.ready, "notes": append([]string{}, c.notes...)}
	c.mu.Unlock()
	host, _ := secrets.get("phone_domain", nil)
	api, _ := secrets.get("phone_cf_api", nil)
	ids, _ := secrets.get("phone_cf_ids", nil)
	v["active"] = phoneCFMode()
	v["created"] = ids != ""
	v["host"] = host
	v["api_token_saved"] = api != ""
	return v
}

// servePhoneCloudflare: GET estado; POST {action: configure|cancel|remove}.
func (s *server) servePhoneCloudflare(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, phoneCFView())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action   string `json:"action"`
		Token    string `json:"token"`
		Host     string `json:"host"`
		Password string `json:"password"`
		Keep     bool   `json:"keep_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	switch req.Action {
	case "configure":
		if pw := strings.TrimSpace(req.Password); pw != "" {
			if err := phone.setPassword(pw); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
		} else if !phone.hasPassword() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "crie a senha do celular"})
			return
		}
		if err := phoneCF.configure(req.Token, req.Host, req.Keep); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "cancel":
		phoneCF.mu.Lock()
		cancel := phoneCF.cancel
		phoneCF.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	case "remove":
		feito, err := phoneCF.remove(req.Token)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "done": feito})
			return
		}
		v := phoneCFView()
		v["done"] = feito
		writeJSON(w, http.StatusOK, v)
		return
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ação desconhecida"})
		return
	}
	writeJSON(w, http.StatusOK, phoneCFView())
}
