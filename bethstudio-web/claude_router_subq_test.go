package main

// A SubQ atrás do Router: um servidor falso que recusa tudo o que a documentação dela não lista
// (docs.subq.ai, lida em 30/12/2026) e responde no formato dos exemplos de lá.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const subqModels = `{"object":"list","data":[{"id":"subq-savant-1.4","name":"SubQ Savant 1.4","object":"model","created":0,"owned_by":"subquadratic"},{"id":"subq-savant-latest","name":"SubQ Savant Latest","object":"model","created":0},{"id":"subq-snap-1.3","name":"SubQ Snap 1.3","object":"model","created":0},{"id":"subq-snap-latest","name":"SubQ Snap Latest","object":"model","created":0},{"id":"subq-savant-1.5","name":"subq-savant-1.5","object":"model","created":0}]}`

var rtrQRe = regexp.MustCompile(`PERGUNTA-[A-Z0-9]+`) // também dos testes ao vivo

type subqFake struct {
	*httptest.Server
	mu      sync.Mutex
	refused []string // o que ele não aceitou
	bodies  []string
	think   time.Duration                // quanto "raciocina"
	call    func(q string) []string      // os argumentos das chamadas a Read para esta pergunta
	small   bool                         // gasta o limite todo no raciocínio
	fail    func() (int, string, string) // status, corpo e Retry-After no lugar da resposta
}

func subqOnly(what string, m map[string]any, keys ...string) string {
	for k := range m {
		if !slices.Contains(keys, k) {
			return what + ": campo não documentado: " + k
		}
	}
	return ""
}

var subqDataRe = regexp.MustCompile(`^data:image/(?:png|jpeg|webp);base64,`)

// subqCheck: por que a SubQ recusaria este pedido; "" = aceita.
func subqCheck(b map[string]any) string {
	if s := subqOnly("pedido", b, "model", "input", "instructions", "tools", "tool_choice", "reasoning", "max_output_tokens", "stream", "text", "prompt_cache_key", "store"); s != "" {
		return s
	}
	if m, _ := b["model"].(string); !strings.HasPrefix(m, "subq-savant-") {
		return "modelo: " + m
	}
	if _, ok := b["instructions"].(string); b["instructions"] != nil && !ok {
		return "instructions não é texto"
	}
	if c := b["tool_choice"]; c != nil && c != "auto" && c != "none" {
		return fmt.Sprint("tool_choice: ", c)
	}
	if n, ok := b["max_output_tokens"].(float64); b["max_output_tokens"] != nil && (!ok || n < 16) {
		return "max_output_tokens"
	}
	if b["store"] != false {
		return "store: a conversa ficaria guardada lá"
	}
	if r, ok := b["reasoning"].(map[string]any); ok {
		if s := subqOnly("reasoning", r, "effort"); s != "" {
			return s
		}
		if e := r["effort"]; e != "low" && e != "high" && e != "max" {
			return fmt.Sprint("esforço: ", e)
		}
	}
	if x, ok := b["text"].(map[string]any); ok {
		f, _ := x["format"].(map[string]any)
		if s := subqOnly("text.format", f, "type", "name", "strict", "schema"); s != "" || f["type"] != "json_schema" {
			return "text.format: " + s
		}
	}
	tools, _ := b["tools"].([]any)
	for _, t := range tools {
		t := t.(map[string]any)
		if s := subqOnly("ferramenta", t, "type", "name", "description", "parameters", "strict"); s != "" || t["type"] != "function" {
			return "ferramenta: " + s
		}
	}
	input, _ := b["input"].([]any)
	if len(input) == 0 {
		return "input vazio"
	}
	open := map[string]bool{}
	for i, x := range input {
		x, at := x.(map[string]any), fmt.Sprintf("input[%d]", i)
		if len(open) > 0 && x["type"] != "function_call" && x["type"] != "function_call_output" {
			return at + ": veio antes dos resultados das ferramentas"
		}
		switch x["type"] {
		case "message":
			if s := subqOnly(at, x, "type", "role", "content"); s != "" {
				return s
			}
			parts, list := x["content"].([]any)
			if _, text := x["content"].(string); x["role"] == "assistant" && text {
				continue
			}
			if x["role"] != "user" || !list {
				return at + fmt.Sprint(": papel ", x["role"])
			}
			for _, p := range parts {
				p := p.(map[string]any)
				url, _ := p["image_url"].(string)
				data, _ := p["file_data"].(string)
				switch {
				case p["type"] == "input_text" && subqOnly("", p, "type", "text") == "":
				case p["type"] == "input_image" && subqOnly("", p, "type", "image_url") == "" && subqDataRe.MatchString(url):
				case p["type"] == "input_file" && subqOnly("", p, "type", "filename", "file_data") == "" && strings.HasPrefix(data, "data:application/pdf;base64,"):
				default:
					return at + fmt.Sprint(": parte ", p["type"], " ", url)
				}
			}
		case "reasoning":
			enc, _ := x["encrypted_content"].(string)
			if s := subqOnly(at, x, "type", "id", "summary", "encrypted_content"); s != "" || !strings.HasPrefix(enc, "rt1.") || i+1 >= len(input) {
				return at + ": raciocínio " + s
			}
		case "function_call":
			if s := subqOnly(at, x, "type", "call_id", "name", "arguments"); s != "" {
				return s
			}
			open[x["call_id"].(string)] = true
		case "function_call_output":
			id, _ := x["call_id"].(string)
			if _, text := x["output"].(string); !text || !open[id] || subqOnly(at, x, "type", "call_id", "output") != "" {
				return at + ": resultado"
			}
			delete(open, id)
		default:
			return at + fmt.Sprint(": tipo ", x["type"])
		}
	}
	if len(open) > 0 {
		return "chamada sem resultado"
	}
	return ""
}

func newSubqFake(t testing.TB) *subqFake {
	f := &subqFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *subqFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		_, _ = io.WriteString(w, subqModels)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var b map[string]any
	_ = json.Unmarshal(raw, &b)
	says := func(status int, code, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		x, _ := json.Marshal(map[string]any{"error": map[string]string{"message": msg, "type": "invalid_request_error", "code": code}})
		_, _ = w.Write(x)
	}
	why := ""
	switch {
	case r.URL.String() != "/v1/responses":
		why = "endereço " + r.URL.String()
	case !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "):
		why = "sem chave"
	default:
		why = subqCheck(b)
	}
	f.mu.Lock()
	f.bodies = append(f.bodies, string(raw))
	n := len(f.bodies)
	if why != "" {
		f.refused = append(f.refused, why)
	}
	f.mu.Unlock()
	if why != "" {
		says(400, "validation_error", why)
		return
	}
	if f.fail != nil {
		if st, body, after := f.fail(); st != 0 {
			if after != "" {
				w.Header().Set("Retry-After", after)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(st)
			_, _ = io.WriteString(w, body)
			return
		}
	}
	// a última pergunta, e se as ferramentas dela já voltaram
	q, back := "", false
	for _, x := range b["input"].([]any) {
		s, _ := json.Marshal(x)
		if m := rtrQRe.FindAllString(string(s), -1); m != nil {
			q, back = m[len(m)-1], false
		}
		back = back || strings.Contains(string(s), `"function_call_output"`)
	}
	var calls []string
	if f.call != nil && !back && strings.Contains(string(raw), `"name":"Read"`) {
		calls = f.call(q)
	}
	think := fmt.Sprintf(`{"id":"rs_%d","type":"reasoning","status":"completed","summary":[],"encrypted_content":"rt1.k1.RACIOCINIO-%d"}`, n, n)
	const use = `"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":60},"output_tokens":64,"output_tokens_details":{"reasoning_tokens":36},"total_tokens":164}`
	text := "RESPOSTA-" + strings.TrimPrefix(q, "PERGUNTA-") + "-DE-S"
	items, status, details := []string{think}, "completed", "null"
	switch {
	case f.small:
		status, details = "incomplete", `{"reason":"max_output_tokens"}`
	case len(calls) > 0:
		for i, a := range calls {
			x, _ := json.Marshal(a)
			items = append(items, fmt.Sprintf(`{"id":"fc_%d_%d","type":"function_call","status":"completed","call_id":"call_%d_%d","name":"Read","arguments":%s}`, n, i, n, i, x))
		}
	default:
		items = append(items, `{"id":"msg_1","type":"message","role":"assistant","status":"completed","phase":"final_answer","content":[{"type":"output_text","text":"`+text+`","annotations":[],"logprobs":[]}]}`)
	}
	whole := fmt.Sprintf(`{"id":"resp_1","object":"response","status":%q,"model":"m","output":[%s],%s,"error":null,"incomplete_details":%s}`, status, strings.Join(items, ","), use, details)
	if b["stream"] != true {
		time.Sleep(f.think)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, whole)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	put := func(s string) { _, _ = io.WriteString(w, s); w.(http.Flusher).Flush() }
	put(oaiEv("response.created", `,"sequence_number":0,"response":{"status":"in_progress"}`))
	put(oaiEv("response.output_item.added", `,"output_index":0,"item":{"id":"rs_1","type":"reasoning","status":"in_progress","summary":[],"content":[]}`))
	time.Sleep(f.think)
	for i, x := range items {
		if strings.Contains(x, `"type":"message"`) {
			put(oaiEv("response.output_text.delta", fmt.Sprintf(`,"item_id":"msg_1","output_index":%d,"content_index":0,"delta":%q`, i, text)))
			continue
		}
		if i > 0 {
			put(oaiEv("response.output_item.added", fmt.Sprintf(`,"output_index":%d,"item":{"type":"function_call","call_id":"call_%d_%d","name":"Read","arguments":""}`, i, n, i-1)))
			a, _ := json.Marshal(calls[i-1])
			put(oaiEv("response.function_call_arguments.delta", fmt.Sprintf(`,"output_index":%d,"delta":%s`, i, a)))
		}
		put(oaiEv("response.output_item.done", fmt.Sprintf(`,"output_index":%d,"item":%s`, i, x)))
	}
	put(oaiEv("response."+status, `,"response":`+whole))
}

func (f *subqFake) ok(t testing.TB) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.refused) > 0 {
		t.Errorf("a SubQ recusaria: %v", f.refused)
	}
}

func (f *subqFake) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[len(f.bodies)-1]
}

// subqLab: o newRtrLab com a SubQ no lugar do primeiro provedor.
func subqLab(t *testing.T) (*rtrLab, *subqFake) {
	l, f := newRtrLab(t), newSubqFake(t)
	pickCatalog(t, "subq", f.URL, "")
	// a API pedida é outra: vale a do servidor
	id, err := cstSave(cstProvider{Name: "SubQ", Catalog: "subq", BaseURL: f.URL + "/v1", API: cstAPIChat, Reasons: "no", cstModels: cstModels{Main: "subq-savant-1.5", Context: 4_000_000}}, cstFakeA)
	cstMust(t, err)
	l.ida = id
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes[0] = rtrRoute{Provider: id, Model: "subq-savant-1.5"}
		return nil
	}))
	l.b.set(rtrSSE(rtrSSEOK, nil))
	return l, f
}

func TestClaudeSubQCatalog(t *testing.T) {
	c := cstServerOf("https://api.subq.ai/v1")
	if c == nil || c.ID != "subq" || c.API != cstAPIResponses || c.Main != "subq-savant-1.5" || c.Context != 4_000_000 || len(c.balance) != 0 {
		t.Fatalf("%+v", c)
	}
	b, _ := json.Marshal(c)
	if !strings.Contains(string(b), `"api":"openai"`) || strings.Contains(string(b), "known") {
		t.Errorf("%s", b)
	}
	for _, x := range cstCatalog { // os outros continuam sem formato próprio
		if x.ID != "subq" && (x.API != "" || x.server != 0 || x.known != nil || rtrTarget{P: cstProvider{BaseURL: x.BaseURL}}.bridge().Server != 0) {
			t.Errorf("%s: %+v", x.ID, x)
		}
	}
	f := newSubqFake(t)
	cstLab(t)
	pickCatalog(t, "subq", f.URL, "")
	id, err := cstSave(cstProvider{Name: "SubQ", BaseURL: f.URL, cstModels: cstModels{Main: "subq-savant-1.5"}}, cstFakeA)
	cstMust(t, err)
	p, _ := cst.provider(id)
	if p.API != cstAPIResponses {
		t.Errorf("cadastrado à mão: %+v", p)
	}
	ms, err := rtrFetchModels(context.Background(), p, cstFakeA)
	cstMust(t, err)
	if len(ms) != 5 {
		t.Fatalf("%+v", ms)
	}
	for _, m := range ms {
		savant := strings.HasPrefix(m.ID, "subq-savant")
		if savant != (m.Context == 4_000_000) || savant != (m.Unfit == "") {
			t.Errorf("%+v", m)
		}
	}
	if got := rtrLabel("subq-savant-1.5"); got != "SubQ Savant 1.5" {
		t.Error(got)
	}
}

func TestClaudeSubQForward(t *testing.T) {
	l, f := subqLab(t)
	f.call = func(string) []string { return []string{`{"file_path":"a"}`, `{"file_path":"b"}`} }
	const tools = `"tools":[{"name":"Read","description":"lê","input_schema":{"type":"object","properties":{"file_path":{"type":"string"}}}}]`
	for _, stream := range []bool{true, false} {
		head := fmt.Sprintf(`{"model":"flash","max_tokens":32000,"stream":%v,"thinking":{"type":"adaptive","display":"summarized"},"output_config":{"effort":"medium"},"temperature":1,"metadata":{"user_id":"u_s1"},"system":[{"type":"text","text":"regras"}],%s,"messages":[{"role":"user","content":"PERGUNTA-UM"}`, stream, tools)
		st, out, _ := l.do("/v1/messages", head+`]}`)
		if st != 200 || strings.Count(out, `"tool_use"`) < 2 {
			t.Fatalf("stream=%v: %d %s", stream, st, out)
		}
		m := regexp.MustCompile(`"signature":"(oaib1[^"]+)"`).FindStringSubmatch(out)
		ids := regexp.MustCompile(`"id":"(call_[^"]+)"`).FindAllStringSubmatch(out, -1)
		if m == nil || len(ids) != 2 {
			t.Fatalf("%s", out)
		}
		st, out, _ = l.do("/v1/messages", head+fmt.Sprintf(`,{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":%q},{"type":"tool_use","id":%q,"name":"Read","input":{"file_path":"a"}},{"type":"tool_use","id":%q,"name":"Read","input":{"file_path":"b"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]},{"type":"tool_result","tool_use_id":%q,"content":"ok"},{"type":"text","text":"segue"}]}]}`, m[1], ids[0][1], ids[1][1], ids[0][1], ids[1][1]))
		if st != 200 || !strings.Contains(out, "RESPOSTA-UM-DE-S") {
			t.Fatalf("stream=%v: %d %s", stream, st, out)
		}
		if s := f.last(); !strings.Contains(s, "rt1.k1.RACIOCINIO") || !strings.Contains(s, `"prompt_cache_key"`) || !strings.Contains(s, `"effort":"high"`) || !strings.Contains(s, "data:image/png;base64,AAAA") {
			t.Errorf("%s", s)
		}
	}
	for _, r := range l.rows(4) {
		if r.Why != "" || r.In != 40 || r.CacheR != 60 || r.Provider != l.ida {
			t.Errorf("%+v", r)
		}
	}
	f.ok(t)
	// a contagem não gasta um pedido que ela não atende
	n := len(f.bodies)
	if st, out, _ := l.do("/v1/messages/count_tokens", `{"model":"flash","messages":[{"role":"user","content":"oi"}]}`); st != 200 || !strings.Contains(out, "input_tokens") || len(f.bodies) != n {
		t.Errorf("%d %s", st, out)
	}
	if l.b.n() != 0 {
		t.Error("trocou de provedor")
	}
}

// Ela pensa muito antes do primeiro texto: os prazos não a dão como caída.
func TestClaudeSubQSlow(t *testing.T) {
	oaiFast(t, &rtrPingEvery, 100*time.Millisecond)
	oaiFast(t, &rtrHeadWait, 300*time.Millisecond)
	l, f := subqLab(t)
	f.think = 900 * time.Millisecond
	st, out, _ := l.do("/v1/messages", oaiAsk)
	if st != 200 || strings.Count(out, "event: ping") < 3 || !strings.Contains(out, "RESPOSTA-") || !strings.Contains(out, "message_stop") || l.b.n() != 0 {
		t.Errorf("%d %s", st, out)
	}
	l.idle()
	if m := l.mem(); len(m.Rests) != 0 {
		t.Errorf("descansou: %+v", m.Rests)
	}
	f.ok(t)
}

func TestClaudeSubQProbeAndErrors(t *testing.T) {
	l, f := subqLab(t)
	p, _ := cst.provider(l.ida)
	probe := func() cstTest { return cstProbe(context.Background(), p, cstFakeA, "subq-savant-1.5") }
	if r := probe(); !r.OK {
		t.Errorf("%+v", r)
	}
	if s := f.last(); !strings.Contains(s, `"effort":"low"`) || !strings.Contains(s, fmt.Sprint(`"max_output_tokens":`, 16+16384)) {
		t.Errorf("o teste: %s", s)
	}
	f.small = true // o limite acabou no raciocínio: ela funciona
	if r := probe(); !r.OK {
		t.Errorf("incompleta: %+v", r)
	}
	f.ok(t)
	e := func(code, msg string) string {
		return fmt.Sprintf(`{"error":{"message":%q,"type":"invalid_request_error","code":%q}}`, msg, code)
	}
	for _, c := range []struct {
		st                int
		body, after, want string
	}{
		{403, e("model_not_allowed", "Your API key or organization doesn't have access to the model."), "", "modelo"},
		{402, e("insufficient_credits", "The organization is out of credits."), "", "sem_credito"},
		{401, e("invalid_api_key", "Missing or invalid authentication."), "", "recusada"},
		{429, e("rate_limit_exceeded", "Rate limit reached for Savant models: Limit 500, Used 500, Requested 1. Please try again in 23s."), "23", "limite"},
	} {
		l, f := subqLab(t)
		p, _ = cst.provider(l.ida)
		f.fail = func() (int, string, string) { return c.st, c.body, c.after }
		if r := probe(); r.OK || r.Code != c.want {
			t.Errorf("%d: %+v", c.st, r)
		}
		// e no uso, quem tem outro provedor na fila segue nele
		n := len(f.bodies)
		if st, out, _ := l.do("/v1/messages", oaiAsk); st != 200 || out != rtrSSEOK || len(f.bodies) == n {
			t.Errorf("%d: %d %s", c.st, st, out)
		}
		l.idle()
		if m := l.mem(); len(m.Rests) != 1 || m.Rests[0].Why != c.want {
			t.Errorf("%d: %+v", c.st, m.Rests)
		}
		f.ok(t)
	}
}

// O contexto de 4 milhões vai ao perfil só quando o modelo de início é da SubQ, e a trava usa esse número.
func TestClaudeSubQContext(t *testing.T) {
	l, _ := subqLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models = append(c.Models, rtrModel{ID: "outro", Name: "Outro", Context: 1_000_000, Routes: []rtrRoute{{Provider: l.idb, Model: "vend/flash-b"}}})
		return nil
	}))
	cstMust(t, rtrPickModels([]string{"subq-savant-1.5"}, []string{"flash"}))
	c, _ := rtrLoad()
	m := c.model("subq-savant-1.5")
	if m == nil || m.Context != 4_000_000 || m.Output != 0 {
		t.Fatalf("%+v", m)
	}
	for main, want := range map[string]string{"subq-savant-1.5": "4000000", "outro": "1000000"} {
		c.Sides = map[string]*rtrSide{"x": {cstModels: cstModels{Main: main}}}
		b, err := rtrApply([]byte(`{}`), c, nil, rtrSideModels(c, "x"), "http://127.0.0.1:1", "echo x")
		cstMust(t, err)
		var s struct {
			Env     map[string]string
			Compact int `json:"autoCompactWindow"`
		}
		cstMust(t, json.Unmarshal(b, &s))
		if s.Env[envContext] != want || s.Compact != 0 {
			t.Errorf("%s: %s", main, b)
		}
	}
	s, err := rtrSnapNow()
	cstMust(t, err)
	p, _ := cst.provider(l.ida)
	if n := l.srv.proxy.mem.limit(s, rtrTarget{P: p, Model: "subq-savant-1.5", Logical: "subq-savant-1.5"}); n != 4_000_000 {
		t.Errorf("limite %d", n)
	}
	if n := rtrLimitOf("prompt is too long: 4100000 tokens > 4000000 maximum"); n != 4_000_000 {
		t.Errorf("%d", n)
	}
	if err := cstUse(context.Background(), l.ida, l.side, false); err == nil {
		t.Error("foi direto ao perfil")
	}
}
