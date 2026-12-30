package main

// claude_router_openai.go — os provedores que falam a API da OpenAI (Responses ou Chat Completions).
// O pedido do Claude é traduzido na ida e a resposta na volta, por internal/openaibridge; o resto do
// Router só vê o formato do Claude. Desenho: docs/superpowers/specs/2026-12-29-router-openai-design.md.
//
// Um provedor assim só funciona pelo Router: o Claude Code sozinho não fala com ele. Por isso nenhum
// perfil pode apontar direto para um (cstNotDirect, directOpenAI).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"bethstudio-web/internal/openaibridge"
)

// Os valores de cstProvider.API. Vazio = a API da Anthropic.
const (
	cstAPIResponses = "openai"
	cstAPIChat      = "openai-chat"
)

func (p cstProvider) openai() bool { return p.API != "" }

// api: o formato que este destino fala; vazio = o da Anthropic. É o único lugar do Router que decide
// isso para um pedido.
func (t rtrTarget) api() string { return t.P.API }

func (t rtrTarget) bridge() openaibridge.Options {
	o := openaibridge.Options{Model: t.Model, Official: cstHost(t.P.BaseURL) == "api.openai.com", MaxOutput: t.P.Output,
		// o raciocínio cifrado só vale na conta que o criou
		Origin: t.P.ID + "|" + strconv.Itoa(t.P.KeyRev)}
	if t.api() == cstAPIChat {
		o.API = openaibridge.Chat
	}
	if c := cstServerOf(t.P.BaseURL); c != nil {
		o.Server = c.server
	}
	switch t.P.Reasons {
	case "yes":
		o.Reasoning = openaibridge.ReasoningOn
	case "no":
		o.Reasoning = openaibridge.ReasoningOff
	}
	return o
}

var (
	// rtrPingEvery: sem nada para entregar neste tempo, o Claude recebe um ping: a OpenAI não manda.
	rtrPingEvery = 15 * time.Second
	// rtrSilentMost: sem nenhum byte do provedor neste tempo, a conexão morreu. Sem isto, os nossos
	// pings esconderiam a queda do Claude. É o prazo dos programas da própria OpenAI.
	rtrSilentMost = 10 * time.Minute
	rtrCountWait  = 5 * time.Second
)

const (
	rtrMaxWhole  = 64 << 20               // uma resposta inteira, sem streaming
	rtrDrainWait = 200 * time.Millisecond // depois do fim, para a conexão poder ser usada de novo
)

// rtrOpenAIHeaders: cabeçalhos novos. Os do Claude levariam à OpenAI os ids da conversa.
func rtrOpenAIHeaders(h http.Header, key string, stream bool) {
	h.Set("Authorization", "Bearer "+key)
	h.Set("Accept", "application/json")
	if stream {
		h.Set("Accept", "text/event-stream")
	}
	h.Set("Accept-Encoding", "identity") // comprimida, a resposta chegaria em blocos
	h.Set("User-Agent", "beth-studio")
}

func rtrOpenAIRequest(ctx context.Context, t rtrTarget, c *openaibridge.Request) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openaibridge.URL(t.P.BaseURL, c.Path), bytes.NewReader(c.Body))
	if err != nil {
		return nil, errors.New("endereço inválido")
	}
	if h := cstHeadersFor("", t.P); h != "" {
		n, v, _ := strings.Cut(h, ":")
		req.Header.Set(strings.TrimSpace(n), strings.TrimSpace(v))
	}
	rtrOpenAIHeaders(req.Header, t.Key, c.Stream)
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// --- os erros -------------------------------------------------------------------------------

// rtrBridgeVerdict: o que um erro traduzido quer dizer, com as regras de rtrJudge.
func rtrBridgeVerdict(e *openaibridge.Error, model string, now time.Time) rtrVerdict {
	v := rtrVerdict{Why: string(e.Kind)}
	if e.RetryAfter > 0 {
		v.Until = now.Add(e.RetryAfter)
	}
	switch e.Kind {
	case openaibridge.KindCredit:
		v.Out, v.Account = true, rtrAccountWide(e.Code+" "+e.Message, model)
	case openaibridge.KindAuth: // 403 pode ser recusa do conteúdo
		v.Out = e.Status == http.StatusUnauthorized
		v.Account = v.Out
	case openaibridge.KindRate, openaibridge.KindServer, openaibridge.KindModel:
		v.Out = true
	default:
		v.Why = "formato"
	}
	return v
}

func rtrBridgeBad(e *openaibridge.Error, t rtrTarget) *rtrBad {
	x := *e
	if t.Key != "" { // alguns provedores repetem a chave recusada no erro
		x.Message = strings.ReplaceAll(x.Message, t.Key, "(chave)")
	}
	return &rtrBad{status: x.Status, head: x.Header(), body: x.Body(), v: rtrBridgeVerdict(&x, t.Model, time.Now())}
}

// rtrHideKey tira a chave de um evento de erro já montado.
func rtrHideKey(b []byte, key string) []byte {
	if key == "" {
		return b
	}
	b = bytes.ReplaceAll(b, []byte(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(key)), []byte("(chave)"))
	return bytes.ReplaceAll(b, []byte(key), []byte("(chave)"))
}

// --- a resposta -----------------------------------------------------------------------------

// translate troca a resposta do provedor pela do formato do Claude, inclusive os cabeçalhos. Uma
// resposta inteira é lida até o fim aqui.
func (a *rtrAns) translate(c *openaibridge.Request, t rtrTarget, done <-chan struct{}, note func(string, ...any)) *rtrBad {
	a.res.StatusCode = http.StatusOK
	if c.Stream {
		a.res.Header = http.Header{"Content-Type": {"text/event-stream; charset=utf-8"}, "Cache-Control": {"no-cache"}}
		a.chunks, a.err, a.bad = rtrTranslate(c.NewStream(), a.chunks, a.err, t.Key, done, note)
		return nil
	}
	a.res.Header = http.Header{"Content-Type": {"application/json"}}
	var b []byte
	for x := range a.chunks {
		if b = append(b, x...); len(b) > rtrMaxWhole {
			return rtrCutBefore(t)
		}
	}
	if *a.err != io.EOF {
		return rtrCutBefore(t)
	}
	out, _, bad := c.Response(b)
	if bad != nil {
		return rtrBridgeBad(bad, t)
	}
	one := make(chan []byte, 1)
	one <- out
	close(one)
	a.chunks = one
	return nil
}

func rtrCutBefore(t rtrTarget) *rtrBad {
	return &rtrBad{v: rtrVerdict{Why: rtrWhyNet, Out: true, Account: true}, status: http.StatusBadGateway, own: t.P.Name + ": a conexão caiu antes da resposta.", retry: true}
}

// errRtrSilent: o provedor emudeceu no meio da resposta (rtrSilentMost).
var errRtrSilent = errors.New("o provedor parou de mandar dados")

// rtrTranslate passa os bytes do provedor pelo tradutor, na única goroutine que o usa. Um erro do
// provedor sai como evento error e fica em bad, que só pode ser lido depois desse evento. last =
// io.EOF quando a resposta chegou ao fim; ler só depois de out fechar.
func rtrTranslate(s *openaibridge.Stream, raw <-chan []byte, rawErr *error, key string, done <-chan struct{}, note func(string, ...any)) (out <-chan []byte, last *error, bad **openaibridge.Error) {
	ch := make(chan []byte)
	last, bad = new(error), new(*openaibridge.Error)
	go func() {
		defer close(ch)
		defer func() { // um defeito do tradutor derruba esta resposta, e não o Router
			if x := recover(); x != nil {
				*last = io.ErrUnexpectedEOF
				what := fmt.Sprintf("%T", x) // o valor pode ter um pedaço da conversa
				if e, ok := x.(runtime.Error); ok {
					what = e.Error()
				}
				st := debug.Stack()
				note("defeito no tradutor da API da OpenAI: %s em %s", what, strings.Join(strings.Fields(string(st[:min(len(st), 4<<10)])), " "))
			}
		}()
		*last = io.ErrUnexpectedEOF
		tick := time.NewTimer(rtrPingEvery)
		defer tick.Stop()
		// emit entrega uma cópia: o tradutor reaproveita o bloco dele. false = ninguém mais espera
		emit := func(b []byte) bool {
			if *bad == nil && s.Err() != nil {
				*bad, b = s.Err(), rtrHideKey(b, key)
			}
			if len(b) > 0 {
				select {
				case ch <- bytes.Clone(b):
				case <-done:
					return false
				}
				tick.Reset(rtrPingEvery)
			}
			if s.Done() {
				*last = io.EOF
				tick.Reset(rtrDrainWait)
			}
			return true
		}
		heard := time.Now()
		var whole []byte // JSON no lugar do SSE
		started := false
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !s.Done() && time.Since(heard) > rtrSilentMost {
					*last = errRtrSilent
					return
				}
				if s.Done() || !emit(s.Ping()) {
					return
				}
			case c, ok := <-raw:
				switch heard = time.Now(); {
				case s.Done(): // o que sobra depois do fim
					if !ok {
						return
					}
				case !ok && whole != nil:
					if *rawErr == io.EOF {
						emit(s.FeedWhole(whole))
					}
					return
				case !ok:
					b, _ := s.Close()
					emit(b)
					return
				case whole != nil || !started && openaibridge.Whole(c):
					if whole = append(whole, c...); len(whole) > rtrMaxWhole {
						return
					}
				default:
					started = started || len(bytes.TrimSpace(c)) > 0
					if !emit(s.Feed(c)) {
						return
					}
				}
			}
		}
	}()
	return ch, last, bad
}

// --- a contagem -----------------------------------------------------------------------------

// countTokens responde ao count_tokens: o número do provedor, se ele contar logo; senão, a estimativa.
// Uma falha aqui não diz nada sobre o provedor.
func (p *rtrProxy) countTokens(w http.ResponseWriter, r *http.Request, t rtrTarget, body []byte, row *rtrRow) {
	n, ok := 0, false
	if c, bad := openaibridge.ConvertCount(body, t.bridge()); bad == nil { // no Chat, sempre volta erro
		n, ok = p.askCount(r.Context(), t, c)
	}
	if r.Context().Err() != nil {
		row.Why = rtrWhyCancel
		return
	}
	if !ok {
		n = openaibridge.EstimateTokens(body, t.bridge())
	}
	row.Status = http.StatusOK
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(openaibridge.CountBody(n))
}

func (p *rtrProxy) askCount(ctx context.Context, t rtrTarget, c *openaibridge.Request) (int, bool) {
	ctx, cancel := context.WithTimeout(ctx, rtrCountWait)
	defer cancel()
	req, err := rtrOpenAIRequest(ctx, t, c)
	if err != nil {
		return 0, false
	}
	res, err := p.client.Do(req)
	if err != nil {
		return 0, false
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return 0, false
	}
	return openaibridge.ParseCount(b)
}

// --- o teste do cadastro --------------------------------------------------------------------

func cstProbeOpenAI(ctx context.Context, t rtrTarget, body []byte) (code, msg string) {
	c, bad := openaibridge.Convert(body, t.bridge())
	if bad != nil {
		return "formato", "Não consegui montar o pedido de teste."
	}
	req, err := rtrOpenAIRequest(ctx, t, c)
	if err != nil {
		return "rede", "Endereço inválido."
	}
	client := *cstHTTP
	if t.bridge().Server == openaibridge.ServerSubQ { // sempre raciocina e demora a começar
		client.Timeout = 2 * time.Minute
	}
	res, err := client.Do(req)
	if err != nil {
		return "rede", cstNetErr(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	says := cstProviderSays(b, t.Key)
	switch {
	case res.StatusCode >= 400:
		bad = c.ConvertError(res.StatusCode, res.Header, b)
	case res.StatusCode >= 300:
		return cstClassify(res.StatusCode, b, t.Model)
	default:
		_, _, bad = c.Response(b)
	}
	if bad == nil {
		return "ok", ""
	}
	name := "Responses"
	if t.api() == cstAPIChat {
		name = "Chat Completions"
	}
	switch code = rtrBridgeVerdict(bad, t.Model, time.Now()).Why; {
	case res.StatusCode < 300 && says == "":
		code, msg = "formato", "O endereço respondeu, mas não no formato da API "+name+" da OpenAI. Confira o endereço e o tipo de API."
	case bad.Kind == openaibridge.KindCredit:
		msg = "A conta desse provedor está sem crédito."
	case bad.Kind == openaibridge.KindAuth && bad.Status == http.StatusUnauthorized:
		msg = "O provedor recusou a chave. Confira se ela é desse provedor e ainda vale."
	case bad.Kind == openaibridge.KindAuth:
		msg = "A chave foi aceita, mas não tem permissão para isto (plano, limite ou modelo)."
	case bad.Kind == openaibridge.KindModel:
		msg = fmt.Sprintf("O provedor não tem o modelo %q para esta chave.", t.Model)
	case bad.Kind == openaibridge.KindEndpoint:
		msg = "Esse endereço não tem a API " + name + " da OpenAI. Confira o endereço e o tipo de API."
	case bad.Kind == openaibridge.KindRate:
		msg = "O provedor está no limite de uso desta chave agora. Espere um pouco e teste de novo."
	case bad.Kind == openaibridge.KindServer:
		msg = fmt.Sprintf("O provedor está com problema agora (erro %d). Tente de novo.", bad.Status)
	default:
		msg = fmt.Sprintf("O provedor não aceitou o pedido na API %s (erro %d).", name, bad.Status)
	}
	if says != "" {
		msg += " O servidor disse: " + says
	}
	return code, msg
}

// --- nunca direto no perfil -----------------------------------------------------------------

var errCstOpenAI = errors.New("este provedor usa a API da OpenAI e só funciona pelo Beth Studio Router. Ligue o Router em Configurações > IA e voz > Claude Studio")

// directOpenAI: o provedor da API da OpenAI para onde este perfil iria direto; nil = nenhum.
func (d *cstStoreData) directOpenAI(side string, cfg cstCfg) *cstProvider {
	if cfg.router() {
		return nil
	}
	if m := cstOurHelperRe.FindStringSubmatch(cfg.Helper); m != nil {
		if p := d.find(m[1]); p != nil && p.openai() {
			return p
		}
		return nil
	}
	base, err := cstCleanURL(cfg.BaseURL)
	if err != nil {
		return nil
	}
	var out *cstProvider
	for i := range d.Providers {
		p := &d.Providers[i]
		if p.BaseURL != base || cfg.Helper != "" && p.Helpers[side] != cfg.Helper || cfg.Helper == "" && (cfg.InlineKey == "" || cstKey(p.ID) != cfg.InlineKey) {
			continue
		}
		if !p.openai() { // o mesmo servidor também está cadastrado no formato da Anthropic
			return nil
		}
		out = p
	}
	return out
}

// cstNotDirect confere que nenhum perfil usa este provedor direto, nem voltaria para ele ao desligar o
// Router. Só depois disso ele pode passar para a API da OpenAI. cst.op já está preso.
func cstNotDirect(ctx context.Context, id string) error {
	const other = ", ou cadastre a API da OpenAI como outro provedor"
	d, err := cst.load()
	if err != nil {
		return err
	}
	p := d.find(id)
	if p == nil {
		return nil
	}
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	for _, s := range cstSides(ctx) {
		if s.usable() != nil { // não dá para ler: só importa se ele já foi usado ali
			seen := containsStr(p.KeySides, s.ID) || p.Helpers[s.ID] != ""
			// no Router, a cópia do modo direto pode ser deste: a chave escrita no perfil não deixa rastro aqui
			seen = seen || c.Sides[s.ID] != nil && c.Sides[s.ID].Applied
			for _, u := range d.Uses {
				seen = seen || u.Side == s.ID && u.Provider == id
			}
			if seen {
				return fmt.Errorf("não consigo ver se %s ainda usa este provedor: deixe-o ligado e tente de novo%s", s.Label, other)
			}
			continue
		}
		used := func(file string) (router, is bool, err error) {
			b, err := s.fs.read(s.Profile + "/" + file)
			if err != nil {
				return false, false, err
			}
			cfg, err := cstReadCfg(b)
			if err != nil {
				return false, false, err
			}
			in, err := cstImport(s.ID, cfg)
			return cfg.router(), in == id, err
		}
		router, is, err := used("settings.json")
		if err != nil {
			return err
		}
		if is {
			return fmt.Errorf("este provedor está em uso direto (%s), e a API da OpenAI só funciona pelo Beth Studio Router. Troque de provedor antes%s", s.Label, other)
		}
		if router {
			if _, is, err = used(rtrDirectFile); err != nil {
				return err
			}
			if is {
				return fmt.Errorf("%s volta para este provedor quando o Router for desligado, e a API da OpenAI só funciona pelo Router. Desligue o Router e troque de provedor antes%s", s.Label, other)
			}
		}
	}
	return nil
}

// rtrAskBody: o pedido mínimo dos testes, no formato do Claude.
func rtrAskBody(model string) []byte {
	b, _ := json.Marshal(map[string]any{"model": model, "max_tokens": cstTestTokens, "messages": []any{map[string]string{"role": "user", "content": "Oi"}}})
	return b
}
