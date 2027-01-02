package iachat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Uma chamada ao provedor, com streaming. Sem ferramentas, sem arquivos, sem instruções escondidas.

const maxEventBytes = 8 << 20

var (
	errIdle = errors.New("o provedor parou de responder")
	errStop = errors.New("parada pela pessoa")
	errGone = errors.New("aparelho desconectado ou conversa apagada")
)

// outcome: como a chamada terminou.
type outcome struct {
	state string
	note  string
	code  string
	msg   string
	usage *usage
	in    int // tokens de entrada que o provedor já tinha informado quando parou
	// sent: o pedido chegou a sair. charge: sem usage, o provedor pode ter cobrado.
	sent   bool
	charge bool
	retry  time.Duration // 429 com espera indicada (0 = não repetir)
	until  time.Time     // código "cota": quando ela volta
}

func (e *Engine) call(ctx context.Context, p *Provider, m *Model, key string, hist []turn, onText func(string)) (o outcome) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(e.d.Idle, func() { cancel(errIdle) })
	defer idle.Stop()

	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	msgs := make([]msg, len(hist))
	for i, t := range hist {
		msgs[i] = msg{"assistant", t.text}
		if t.user {
			msgs[i].Role = "user"
		}
	}
	base := p.base
	if b := e.d.Base[p.ID]; b != "" {
		base = b
	}
	var path string
	var body map[string]any
	head := http.Header{"Content-Type": {"application/json"}, "Accept": {"text/event-stream"}}
	switch p.ID {
	case "anthropic":
		path = "/messages"
		body = map[string]any{"model": m.ID, "max_tokens": MaxOutput, "stream": true, "messages": msgs}
		head.Set("x-api-key", key)
		head.Set("anthropic-version", "2026-10-21")
	case "openai":
		path = "/responses"
		// store: false = a OpenAI não guarda a resposta para consulta pela API
		body = map[string]any{"model": m.ID, "max_output_tokens": MaxOutput, "stream": true, "store": false, "input": msgs}
		head.Set("Authorization", "Bearer "+key)
	default:
		if p.chat == nil {
			return outcome{state: StFailed, code: "provedor", msg: "Provedor desconhecido."}
		}
		path = "/chat/completions"
		body = chatBody(p, m, hist)
		head.Set("Authorization", "Bearer "+key)
	}
	b, err := json.Marshal(body)
	if err != nil {
		return outcome{state: StFailed, code: "pedido", msg: "Não deu para montar o pedido."}
	}
	var sent atomic.Bool
	tctx := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	req, err := http.NewRequestWithContext(tctx, http.MethodPost, base+path, bytes.NewReader(b))
	if err != nil {
		return outcome{state: StFailed, code: "pedido", msg: "Não deu para montar o pedido."}
	}
	req.Header = head
	res, err := e.client.Do(req)
	if err != nil {
		return cutOutcome(ctx, p, sent.Load(), false)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if c := context.Cause(ctx); errors.Is(c, errStop) || errors.Is(c, errGone) {
			o := cutOutcome(ctx, p, true, false)
			o.charge = false // o provedor já tinha recusado
			return o
		}
		return httpOutcome(p, res.StatusCode, res.Header, b, key)
	}

	if p.chat != nil && strings.Contains(res.Header.Get("Content-Type"), "json") {
		// recusa com status 200 (MiniMax): o motivo vem no corpo
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if x, ok := chatError(b); ok {
			o := x.outcome(p, key, false)
			o.sent = true
			return o
		}
		return httpOutcome(p, res.StatusCode, res.Header, b, key)
	}

	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), maxEventBytes)
	r := reader{p: p, onText: onText}
	for sc.Scan() {
		idle.Reset(e.d.Idle)
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		if end := r.event([]byte(data), key); end != nil {
			end.sent = true
			return *end
		}
	}
	if end := r.eof(); end != nil && ctx.Err() == nil && sc.Err() == nil {
		end.sent = true
		return *end
	}
	// acabou sem o evento final
	o = cutOutcome(ctx, p, true, true)
	o.in = r.u.in
	return o
}

// cutOutcome: a conexão acabou sem resposta completa. Com o pedido já enviado, não se repete.
func cutOutcome(ctx context.Context, p *Provider, sent, started bool) outcome {
	o := outcome{sent: sent, charge: sent}
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errStop), errors.Is(cause, errGone):
		o.state = StStopped
	case !sent:
		o.state, o.code, o.msg = StFailed, "rede", "O PC não conseguiu conectar a "+p.Name+". Nada foi cobrado."
	case started:
		o.state, o.code, o.msg = StInterrupted, "cortada", "A resposta de "+p.Name+" foi cortada no meio."
	default:
		o.state, o.code, o.msg = StInterrupted, "sem_resposta", p.Name+" recebeu o pedido e não respondeu."
	}
	return o
}

type apiError struct {
	Type    string `json:"type"`
	Code    any    `json:"code"`
	Message string `json:"message"`
}

func (e apiError) has(words ...string) bool {
	code, _ := e.Code.(string)
	s := strings.ToLower(e.Type + " " + code + " " + e.Message)
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// noMoney: falta de saldo ou limite de gasto no site do provedor. Repetir não adianta.
func (e apiError) noMoney() bool {
	return e.has("insufficient_quota", "credit_balance", "credit balance", "spend_limit", "spend limit", "spend cap", "usage_limit", "usage limit", "billing", "insufficient balance", "insufficient_balance", "insufficient credit")
}

func (e apiError) tooLong() bool {
	return e.has("context_length", "context length", "maximum context", "context window")
}

func httpOutcome(p *Provider, status int, h http.Header, body []byte, key string) outcome {
	var b struct {
		Error apiError `json:"error"`
	}
	_ = json.Unmarshal(body, &b)
	retry := func() time.Duration {
		if s, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After"))); err == nil && s >= 0 {
			return time.Duration(max(s, 1)) * time.Second
		}
		return 0
	}
	if p.chat != nil {
		x, _ := chatError(body)
		b.Error = x.apiError
		if x.num >= 1000 { // o código da MiniMax diz mais do que o status
			if o := x.outcome(p, key, false); !o.charge {
				o.sent = true
				if o.code == "muitos_pedidos" {
					o.retry = retry()
				}
				return o
			}
		}
	}
	o := outcome{state: StFailed, sent: true}
	set := func(code, msg string) { o.code, o.msg = code, msg }
	switch {
	case status == http.StatusUnauthorized:
		set("chave", p.Name+" recusou a chave de API. Confira em Configurações → Provedores de IA, no PC.")
	case status == http.StatusPaymentRequired || (status < 500 && b.Error.noMoney()):
		set("saldo", "Sem saldo ou no limite de gasto em "+p.Name+".")
	case status == http.StatusForbidden:
		set("chave", p.Name+" não deixa esta chave usar o modelo.")
	case status == http.StatusTooManyRequests:
		set("muitos_pedidos", p.Name+" pediu para esperar: muitos pedidos agora.")
		o.retry = retry()
	case status == http.StatusNotFound:
		set("modelo", p.Name+" não encontrou este modelo para a sua chave.")
	case status == http.StatusRequestEntityTooLarge || (status == http.StatusBadRequest && b.Error.tooLong()):
		set("conversa_longa", "A conversa ficou grande demais para "+p.Name+".")
	case status == 503 || status == 529:
		set("sobrecarga", p.Name+" está sobrecarregado agora.")
	case status >= 500:
		// erro de gateway ou prazo: o modelo pode ter trabalhado
		o.state, o.charge = StInterrupted, true
		set("servidor", p.Name+" deu erro no servidor ("+strconv.Itoa(status)+").")
	case status >= 300 && status < 400:
		set("formato", p.Name+" mandou para outro endereço; o PC não seguiu, para não entregar a chave.")
	case status >= 200 && status < 300:
		o.state, o.charge = StInterrupted, true
		set("formato", p.Name+" respondeu num formato inesperado.")
	default:
		msg := p.Name + " não aceitou o pedido (" + strconv.Itoa(status) + ")."
		if d := scrub(b.Error.Message, key); d != "" {
			msg += " " + d
		}
		set("pedido", msg)
	}
	return o
}

var keyLikeRe = regexp.MustCompile(`(?i)\b(?:sk|ak|key)-[A-Za-z0-9_*.\-]{4,}|\bgsk_[A-Za-z0-9*.]{4,}|\b[A-Za-z0-9]{32,}\b|eyJ[A-Za-z0-9_\-.]{10,}`)

// scrub: o texto de erro do provedor sem a chave, nem inteira nem em parte, e curto.
func scrub(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "(chave)")
	}
	return oneLine(keyLikeRe.ReplaceAllString(s, "(chave)"), 240)
}

// reader: os eventos do provedor viram texto e um fim.
type reader struct {
	p      *Provider
	onText func(string)
	any    bool
	note   string
	u      usage
	final  bool // u veio do evento final
	chat   chatState
}

func (r *reader) text(s string) {
	if s != "" {
		r.any = r.any || strings.TrimSpace(s) != ""
		r.onText(s)
	}
}

func (r *reader) done() *outcome {
	o := &outcome{state: StDone, note: r.note}
	if r.final {
		u := r.u
		o.usage = &u
	} else {
		o.charge = true
	}
	if !r.any && r.note == "" {
		o.state, o.code, o.msg = StFailed, "vazia", r.p.Name+" terminou sem escrever nada."
	}
	return o
}

func (r *reader) failed(e apiError, key string) *outcome {
	o := &outcome{state: StInterrupted, code: "provedor_erro", charge: true}
	if r.final {
		u := r.u
		o.usage, o.charge = &u, false
	}
	o.msg = r.p.Name + " interrompeu a resposta."
	switch {
	case e.noMoney():
		o.code, o.msg = "saldo", "Sem saldo ou no limite de gasto em "+r.p.Name+"."
	case e.has("overloaded", "server_is_overloaded"):
		o.code, o.msg = "sobrecarga", r.p.Name+" ficou sobrecarregado no meio da resposta."
	case e.has("rate_limit"):
		o.code, o.msg = "muitos_pedidos", r.p.Name+" interrompeu: muitos pedidos agora."
	default:
		if d := scrub(e.Message, key); d != "" {
			o.msg += " " + d
		}
	}
	return o
}

// event trata um "data:". nil = continua. Evento desconhecido é ignorado, como as duas APIs pedem.
func (r *reader) event(data []byte, key string) *outcome {
	if r.p.chat != nil {
		return r.chatEvent(data, key)
	}
	if r.p.ID == "anthropic" {
		return r.anthropic(data, key)
	}
	return r.openai(data, key)
}

type anthropicUsage struct {
	In     *int `json:"input_tokens"`
	Cached *int `json:"cache_read_input_tokens"`
	Write  *int `json:"cache_creation_input_tokens"`
	Out    *int `json:"output_tokens"`
}

func (r *reader) anthropic(data []byte, key string) *outcome {
	var ev struct {
		Type    string `json:"type"`
		Message struct {
			Usage anthropicUsage `json:"usage"`
		} `json:"message"`
		Block struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content_block"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Stop string `json:"stop_reason"`
		} `json:"delta"`
		Usage *anthropicUsage `json:"usage"`
		Error apiError        `json:"error"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return nil
	}
	// os números são acumulados: o último vale. input_tokens não inclui o cache.
	take := func(u anthropicUsage) {
		plain := r.u.in - r.u.cached - r.u.write
		for _, f := range []struct {
			from *int
			to   *int
		}{{u.In, &plain}, {u.Cached, &r.u.cached}, {u.Write, &r.u.write}, {u.Out, &r.u.out}} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
		r.u.in = plain + r.u.cached + r.u.write
	}
	switch ev.Type {
	case "message_start":
		take(ev.Message.Usage)
	case "content_block_start":
		if ev.Block.Type == "text" {
			r.text(ev.Block.Text)
		}
	case "content_block_delta":
		if ev.Delta.Type == "text_delta" {
			r.text(ev.Delta.Text)
		}
	case "message_delta":
		if ev.Usage != nil && ev.Usage.Out != nil {
			take(*ev.Usage)
			r.final = true
		}
		switch ev.Delta.Stop {
		case "max_tokens":
			r.note = "tamanho"
		case "model_context_window_exceeded":
			r.note = "contexto"
		case "refusal":
			r.note = "recusa"
		}
	case "message_stop":
		return r.done()
	case "error":
		return r.failed(ev.Error, key)
	}
	return nil
}

func (r *reader) openai(data []byte, key string) *outcome {
	var ev struct {
		Type     string `json:"type"`
		Delta    any    `json:"delta"`
		Code     any    `json:"code"`
		Message  string `json:"message"`
		Response struct {
			Error      *apiError `json:"error"`
			Incomplete *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Usage *struct {
				In      int `json:"input_tokens"`
				Out     int `json:"output_tokens"`
				Details struct {
					Cached int `json:"cached_tokens"`
					Write  int `json:"cache_write_tokens"`
				} `json:"input_tokens_details"`
			} `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return nil
	}
	if u := ev.Response.Usage; u != nil && (ev.Type == "response.completed" || ev.Type == "response.incomplete" || ev.Type == "response.failed") {
		r.u, r.final = usage{in: u.In, cached: u.Details.Cached, write: u.Details.Write, out: u.Out}, true
	}
	switch ev.Type {
	case "response.output_text.delta", "response.refusal.delta":
		s, _ := ev.Delta.(string)
		r.text(s)
	case "response.completed":
		return r.done()
	case "response.incomplete":
		r.note = "tamanho"
		if ev.Response.Incomplete != nil && ev.Response.Incomplete.Reason == "content_filter" {
			r.note = "recusa"
		}
		return r.done()
	case "response.failed":
		if ev.Response.Error != nil {
			return r.failed(*ev.Response.Error, key)
		}
		return r.failed(apiError{}, key)
	case "error":
		return r.failed(apiError{Code: ev.Code, Message: ev.Message}, key)
	}
	return nil
}
