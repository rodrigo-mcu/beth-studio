package main

// claude_router_body.go — o que o proxy muda no pedido (o nome do modelo e o que o servidor não
// aceita) e o que ele mede na resposta. O resto do corpo passa byte a byte: a ordem e os espaços
// contam para o cache do provedor e para a assinatura do raciocínio.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

var errRtrBody = errors.New("o pedido não é um JSON com o campo model")

// rtrScan acha o modelo pedido, onde ele está escrito no corpo e a lista de mensagens.
func rtrScan(b []byte) (model string, start, end int, msgs []byte, err error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", 0, 0, nil, errRtrBody
	}
	found := false
	for dec.More() {
		k, err := dec.Token()
		var raw json.RawMessage
		if err != nil || dec.Decode(&raw) != nil {
			return "", 0, 0, nil, errRtrBody
		}
		if k == "messages" {
			msgs = raw
		}
		if k != "model" {
			continue
		}
		end = int(dec.InputOffset())
		start = end - len(raw)
		// "model" repetido: servidores diferentes podem ler um ou o outro
		if found || json.Unmarshal(raw, &model) != nil || model == "" || start < 0 || !bytes.Equal(b[start:end], raw) {
			return "", 0, 0, nil, errRtrBody
		}
		found = true
	}
	if _, err := dec.Token(); err != nil || !found {
		return "", 0, 0, nil, errRtrBody
	}
	if _, err := dec.Token(); err != io.EOF { // sobra depois do objeto
		return "", 0, 0, nil, errRtrBody
	}
	return model, start, end, msgs, nil
}

// rtrSetModel troca só o nome do modelo; o mesmo nome devolve o corpo intacto.
func rtrSetModel(b []byte, was string, start, end int, model string) []byte {
	if was == model {
		return b
	}
	v := jsonStr(model)
	out := make([]byte, 0, len(b)+len(v))
	out = append(out, b[:start]...)
	out = append(out, v...)
	return append(out, b[end:]...)
}

// rtrNoToolSearch tira do pedido a busca de ferramentas do Claude Code, para um servidor que não
// a aceita: defer_loading nas ferramentas (elas passam a valer desde já) e os blocos
// tool_reference do histórico, que viram texto. Sem nada disso no pedido, devolve o mesmo corpo.
func rtrNoToolSearch(b []byte) []byte {
	if !bytes.Contains(b, []byte(`"defer_loading"`)) && !bytes.Contains(b, []byte(`"tool_reference"`)) {
		return b
	}
	o, err := parseJSONObj(b)
	if err != nil {
		return b
	}
	changed := false
	if raw, ok := rtrEach(o.vals["tools"], func(t *jsonObj) bool {
		if _, has := t.vals["defer_loading"]; !has {
			return false
		}
		t.del("defer_loading")
		return true
	}); ok {
		o.vals["tools"], changed = raw, true
	}
	if raw, ok := rtrEach(o.vals["messages"], func(m *jsonObj) bool {
		return rtrInner(m, func(block *jsonObj) bool {
			if block.str("type") != "tool_result" {
				return false
			}
			return rtrInner(block, func(ref *jsonObj) bool {
				if ref.str("type") != "tool_reference" {
					return false
				}
				text := "Tool loaded: " + ref.str("tool_name")
				*ref = jsonObj{keys: []string{"type", "text"}, vals: map[string]json.RawMessage{"type": jsonStr("text"), "text": jsonStr(text)}}
				return true
			})
		})
	}); ok {
		o.vals["messages"], changed = raw, true
	}
	if !changed {
		return b
	}
	return o.bytes()
}

// rtrThinkBudget: quanto raciocinar em cada esforço do Claude Code.
var rtrThinkBudget = map[string]int{"low": 2048, "medium": 8192, "high": 16384, "xhigh": 24576, "max": 32768}

// rtrFixThinking troca o raciocínio "adaptive" por um com limite fixo, para um servidor que não
// entende o primeiro (fixedThinking). O limite sai do esforço e deixa pelo menos metade de
// max_tokens para a resposta. O resto do corpo fica byte a byte. ok = false: nada mudou, porque o
// pedido não é adaptive, não há espaço, ou uma ferramenta é obrigatória (não combina com "enabled").
func rtrFixThinking(b []byte) (out []byte, ok bool) {
	if !bytes.Contains(b, []byte(`"adaptive"`)) {
		return b, false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return b, false
	}
	start, end, room := 0, 0, 0
	var kind, choice struct {
		Type string `json:"type"`
	}
	var conf struct {
		Effort string `json:"effort"`
	}
	for dec.More() {
		k, err := dec.Token()
		var raw json.RawMessage
		if err != nil || dec.Decode(&raw) != nil {
			return b, false
		}
		switch k {
		case "thinking":
			if end != 0 || json.Unmarshal(raw, &kind) != nil {
				return b, false
			}
			end = int(dec.InputOffset())
			start = end - len(raw)
		case "max_tokens":
			_ = json.Unmarshal(raw, &room)
		case "output_config":
			_ = json.Unmarshal(raw, &conf)
		case "tool_choice":
			_ = json.Unmarshal(raw, &choice)
		}
	}
	n := rtrThinkBudget[conf.Effort]
	if n == 0 {
		n = rtrThinkBudget["medium"]
	}
	if n = min(n, room/2); kind.Type != "adaptive" || n < 1024 || choice.Type == "any" || choice.Type == "tool" {
		return b, false
	}
	v := `{"type":"enabled","budget_tokens":` + strconv.Itoa(n) + `}`
	out = make([]byte, 0, len(b)+len(v))
	out = append(append(out, b[:start]...), v...)
	return append(out, b[end:]...), true
}

func rtrInner(o *jsonObj, f func(*jsonObj) bool) bool {
	raw, ok := rtrEach(o.vals["content"], f)
	if ok {
		o.vals["content"] = raw
	}
	return ok
}

// rtrEach aplica f a cada objeto de uma lista; os que f não muda ficam como estão.
func rtrEach(raw json.RawMessage, f func(*jsonObj) bool) (json.RawMessage, bool) {
	if len(raw) == 0 || raw[0] != '[' {
		return raw, false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return raw, false
	}
	changed := false
	for i, it := range items {
		if len(it) == 0 || it[0] != '{' {
			continue
		}
		o, err := parseJSONObj(it)
		if err == nil && f(o) {
			items[i], changed = o.bytes(), true
		}
	}
	if !changed {
		return raw, false
	}
	var b bytes.Buffer
	b.WriteByte('[')
	for i, it := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(it)
	}
	b.WriteByte(']')
	return b.Bytes(), true
}

// rtrDropBetas tira do anthropic-beta os valores da busca de ferramentas.
func rtrDropBetas(v string) string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		x = strings.TrimSpace(x)
		if l := strings.ToLower(x); x != "" && !strings.Contains(l, "tool-search") && !strings.HasPrefix(l, "advanced-tool-use") {
			out = append(out, x)
		}
	}
	return strings.Join(out, ",")
}

// rtrWantsStream: o Claude pediu a resposta aos pedaços.
func rtrWantsStream(b []byte) bool {
	var r struct {
		Stream bool `json:"stream"`
	}
	return json.Unmarshal(b, &r) == nil && r.Stream
}

// --- medir a resposta -------------------------------------------------------------------

type rtrUsage struct {
	In    *int64 `json:"input_tokens"`
	Out   *int64 `json:"output_tokens"`
	Read  *int64 `json:"cache_read_input_tokens"`
	Write *int64 `json:"cache_creation_input_tokens"`
}

type rtrBlockType struct {
	Type string `json:"type"`
}

func (b rtrBlockType) thinks() bool { return b.Type == "thinking" || b.Type == "redacted_thinking" }

const rtrMaxLine = 1 << 20

// rtrMeter lê a resposta enquanto ela passa; não segura nem muda nada.
type rtrMeter struct {
	stream bool
	buf    []byte
	skip   bool // linha grande demais: ignora até o fim dela
	// first e last: o primeiro e o último pedaço de conteúdo (o ping não conta)
	first, last          time.Time
	in, out, read, write int64
	done                 bool // chegou ao message_stop
	thought              bool // veio um bloco de raciocínio
	errBody              []byte
}

func (m *rtrMeter) feed(b []byte, now time.Time) {
	if !m.stream {
		if len(m.buf)+len(b) <= 8<<20 {
			m.buf = append(m.buf, b...)
		} else {
			m.skip = true
		}
		return
	}
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		part := b
		if i >= 0 {
			part, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		if !m.skip {
			m.buf = append(m.buf, part...)
			if len(m.buf) > rtrMaxLine {
				m.skip = true
			}
		}
		if i < 0 {
			return
		}
		if !m.skip {
			m.line(bytes.TrimRight(m.buf, "\r"), now)
		}
		m.buf, m.skip = m.buf[:0], false
	}
}

func (m *rtrMeter) line(l []byte, now time.Time) {
	d, ok := bytes.CutPrefix(l, []byte("data:"))
	if !ok {
		return
	}
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Usage rtrUsage `json:"usage"`
		} `json:"message"`
		Usage rtrUsage     `json:"usage"`
		Block rtrBlockType `json:"content_block"`
	}
	if json.Unmarshal(d, &e) != nil {
		return
	}
	switch e.Type {
	case "content_block_start":
		m.thought = m.thought || e.Block.thinks()
	case "content_block_delta":
		if m.first.IsZero() {
			m.first = now
		}
		m.last = now
	case "message_start":
		m.usage(e.Message.Usage)
	case "message_delta":
		m.usage(e.Usage)
	case "message_stop":
		m.done = true
	case "error":
		m.errBody = append([]byte(nil), bytes.TrimSpace(d)...)
	}
}

func (m *rtrMeter) usage(u rtrUsage) {
	for _, x := range []struct {
		to *int64
		v  *int64
	}{{&m.in, u.In}, {&m.out, u.Out}, {&m.read, u.Read}, {&m.write, u.Write}} {
		if x.v != nil && *x.v > 0 { // alguns servidores repetem com zero no fim
			*x.to = *x.v
		}
	}
}

// end fecha a conta de uma resposta que chegou inteira.
func (m *rtrMeter) end() {
	if m.stream {
		if len(m.buf) > 0 && !m.skip {
			m.line(m.buf, time.Now())
		}
		return
	}
	var r struct {
		Usage   rtrUsage       `json:"usage"`
		Content []rtrBlockType `json:"content"`
	}
	if !m.skip && json.Unmarshal(m.buf, &r) == nil {
		m.usage(r.Usage)
		for _, c := range r.Content {
			m.thought = m.thought || c.thinks()
		}
	}
	m.done = true
}
