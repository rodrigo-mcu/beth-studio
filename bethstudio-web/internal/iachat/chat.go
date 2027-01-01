package iachat

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
)

// Chat Completions (DeepInfra, Groq, Mistral e MiniMax). O que muda de um para outro, conferido em 2027-01-01:
//
//	uso      DeepInfra: no pedaço do finish_reason. MiniMax: num pedaço final com choices vazio.
//	         Mistral: no último pedaço, sem precisar pedir. Groq: idem, e também em x_groq.usage.
//	fim      "[DONE]" em todos; o texto só está completo se antes veio um finish_reason.
//	pensar   DeepInfra e MiniMax: delta.reasoning_content. Groq: delta.reasoning. Mistral: delta.content vira
//	         uma lista com partes "thinking" e "text". Algum modelo pode pôr <think> no começo do texto.
//	erro     {"error": {...}} ou {"error": "..."}; Mistral {"object": "error", "message"}; DeepInfra
//	         {"detail": ...}; MiniMax base_resp.status_code, às vezes com HTTP 200.
//
// O raciocínio nunca vira resposta, mas é cobrado como saída.

func chatBody(p *Provider, m *Model, hist []turn) map[string]any {
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var msgs []msg
	for _, t := range hist {
		role := "assistant"
		if t.user {
			role = "user"
		}
		// duas seguidas da mesma pessoa (a resposta do meio falhou): há provedor que recusa
		if n := len(msgs); n > 0 && msgs[n-1].Role == role {
			msgs[n-1].Content += "\n\n" + t.text
			continue
		}
		msgs = append(msgs, msg{role, t.text})
	}
	body := map[string]any{"model": m.ID, "messages": msgs, "stream": true, p.chat.maxField: MaxOutput}
	if p.chat.usageOpt {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if m.Effort != "" {
		body["reasoning_effort"] = m.Effort
	}
	for k, v := range p.chat.extra {
		body[k] = v
	}
	return body
}

// chatErr: o erro, em qualquer dos formatos. num é o código da MiniMax.
type chatErr struct {
	apiError
	num int
}

func chatError(b []byte) (chatErr, bool) {
	var v struct {
		Error  json.RawMessage `json:"error"`
		Detail json.RawMessage `json:"detail"`
		Object string          `json:"object"`
		apiError
		Base struct {
			Code int    `json:"status_code"`
			Msg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	if json.Unmarshal(b, &v) != nil {
		return chatErr{}, false
	}
	if v.Base.Code != 0 {
		return chatErr{apiError{Message: v.Base.Msg}, v.Base.Code}, true
	}
	for _, raw := range []json.RawMessage{v.Error, v.Detail} {
		if raw = bytes.TrimSpace(raw); len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var x struct {
			apiError
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &x) != nil && json.Unmarshal(raw, &x.Message) != nil {
			x.Message = string(raw)
		}
		if x.Message == "" {
			x.Message = x.Error
		}
		return chatErr{x.apiError, trailingCode(x.Message)}, true
	}
	if v.Object == "error" {
		return chatErr{v.apiError, 0}, true
	}
	return chatErr{}, false
}

// trailingCode: a MiniMax põe o código entre parênteses no fim da mensagem: "... (2013)".
func trailingCode(s string) int {
	s = strings.TrimSpace(s)
	i := strings.LastIndexByte(s, '(')
	if i < 0 || !strings.HasSuffix(s, ")") {
		return 0
	}
	n, _ := strconv.Atoi(s[i+1 : len(s)-1])
	return n
}

// outcome de um erro que não veio como status HTTP. started: a resposta já tinha começado.
func (x chatErr) outcome(p *Provider, key string, started bool) outcome {
	o := outcome{state: StFailed}
	set := func(code, msg string) { o.code, o.msg = code, msg }
	switch {
	case x.num == 1008 || x.num == 2053 || x.num == 2056 || x.num == 2067 || x.noMoney():
		set("saldo", "Sem saldo ou no limite de gasto em "+p.Name+".")
	case x.num == 1004 || x.num == 2049 || x.has("invalid api key", "unauthorized", "authentication"):
		set("chave", p.Name+" recusou a chave de API. Confira em Configurações → Provedores de IA, no PC.")
	case x.num == 1002 || x.num == 1039 || x.num == 1041 || x.num == 1045 || (x.num >= 2045 && x.num <= 2047) || x.has("rate_limit", "rate limit"):
		set("muitos_pedidos", p.Name+" pediu para esperar: muitos pedidos agora.")
	case x.num == 2064 || x.has("overloaded", "capacity", "model busy"):
		set("sobrecarga", p.Name+" está sobrecarregado agora.")
	case x.num == 1026 || x.num == 1027:
		set("recusado", p.Name+" bloqueou o conteúdo desta mensagem ou da resposta.")
	case x.num == 2013 || x.tooLong():
		set("pedido", p.Name+" não aceitou o pedido. "+scrub(x.Message, key))
	default:
		o.state, o.charge = StInterrupted, true
		set("provedor_erro", strings.TrimSpace(p.Name+" interrompeu a resposta. "+scrub(x.Message, key)))
	}
	// depois de começar, ou bloqueada pela saída, o que já foi gerado pode ser cobrado
	if started || x.num == 1027 {
		o.charge = true
		if started {
			o.state = StInterrupted
		}
	}
	return o
}

// chatState: o que o leitor lembra entre os pedaços.
type chatState struct {
	started bool // veio algum pedaço do modelo, mesmo que só raciocínio
	finish  bool
	failed  bool // finish_reason "error"
	think   think
}

type chatUsage struct {
	In      int `json:"prompt_tokens"`
	Out     int `json:"completion_tokens"`
	Total   int `json:"total_tokens"`
	Details *struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (r *reader) takeUsage(u *chatUsage) {
	if u == nil || (u.In == 0 && u.Out == 0) {
		return
	}
	// quem conta o raciocínio só no total: a diferença é saída
	r.u = usage{in: u.In, out: max(u.Out, u.Total-u.In)}
	if u.Details != nil {
		r.u.cached = min(max(0, u.Details.Cached), u.In)
	}
	// antes do fim é só parcial (há quem mande o uso em todo pedaço)
	r.final = r.chat.finish
}

func (r *reader) chatEvent(data []byte, key string) *outcome {
	data = bytes.TrimSpace(data)
	if string(data) == "[DONE]" {
		return r.eof()
	}
	if x, ok := chatError(data); ok {
		o := x.outcome(r.p, key, r.chat.started)
		o.in = r.u.in
		return &o
	}
	var ev struct {
		Choices []struct {
			Delta struct {
				Content    json.RawMessage `json:"content"`
				Reasoning  string          `json:"reasoning"`
				Reasoning2 string          `json:"reasoning_content"`
			} `json:"delta"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Usage *chatUsage `json:"usage"`
		Groq  struct {
			Usage *chatUsage `json:"usage"`
		} `json:"x_groq"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return nil
	}
	if len(ev.Choices) > 0 {
		c := ev.Choices[0]
		s := contentText(c.Delta.Content)
		r.chat.started = r.chat.started || s != "" || c.Delta.Reasoning != "" || c.Delta.Reasoning2 != "" || len(c.Delta.Content) > 2
		r.text(r.chat.think.feed(s))
		if c.Finish != "" {
			r.chat.finish = true
			r.text(r.chat.think.end())
			switch c.Finish {
			case "length":
				r.note = "tamanho"
			case "model_length":
				r.note = "contexto"
			case "content_filter":
				r.note = "recusa"
			case "error":
				r.chat.failed = true
			}
		}
	}
	r.takeUsage(ev.Groq.Usage)
	r.takeUsage(ev.Usage)
	return nil
}

// eof: a transmissão acabou. Sem finish_reason, foi cortada (nil).
func (r *reader) eof() *outcome {
	if r.p.chat == nil || !r.chat.finish {
		return nil
	}
	if r.chat.failed {
		return r.failed(apiError{}, "")
	}
	return r.done()
}

// contentText: o texto do pedaço. Na Mistral o conteúdo pode ser uma lista; só a parte "text" é resposta.
func contentText(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	for _, p := range parts {
		if p.Type == "text" {
			s += p.Text
		}
	}
	return s
}

// think tira um bloco <think>...</think> que abre a resposta, cortado em qualquer ponto. Um <think> no meio
// do texto fica: pode ser o assunto da conversa.
type think struct {
	state int // 0 = ainda não se sabe; 1 = dentro; 2 = fora
	buf   string
}

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

func (t *think) feed(s string) string {
	if t.state == 2 {
		return s
	}
	t.buf += s
	if t.state == 0 {
		b := strings.TrimLeftFunc(t.buf, unicode.IsSpace)
		switch {
		case strings.HasPrefix(b, thinkOpen):
			t.state, t.buf = 1, b[len(thinkOpen):]
		case strings.HasPrefix(thinkOpen, b):
			return "" // ainda pode ser o começo da marca
		default:
			out := t.buf
			t.state, t.buf = 2, ""
			return out
		}
	}
	if i := strings.Index(t.buf, thinkClose); i >= 0 {
		out := strings.TrimLeftFunc(t.buf[i+len(thinkClose):], unicode.IsSpace)
		t.state, t.buf = 2, ""
		return out
	}
	if n := len(t.buf) - len(thinkClose); n > 0 { // guarda só o que pode ser metade do fim
		t.buf = t.buf[n:]
	}
	return ""
}

// end devolve o que ficou esperando. Um bloco que não fechou é raciocínio: não aparece.
func (t *think) end() string {
	out := t.buf
	if t.state == 1 || strings.TrimSpace(out) == "" {
		out = ""
	}
	t.state, t.buf = 2, ""
	return out
}
