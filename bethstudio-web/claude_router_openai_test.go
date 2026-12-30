package main

// Provedores da API da OpenAI atrás do Router (claude_router_openai.go), com servidores falsos.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bethstudio-web/internal/openaibridge"
)

// Respostas falsas nos dois formatos. O texto é OLA, e o raciocínio da Responses vem cifrado.
const (
	oaiThink = `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"CIFRADO-DA-OPENAI"}`
	oaiMsg   = `{"type":"message","id":"m1","content":[{"type":"output_text","text":"OLA"}]}`
	oaiUse   = `"usage":{"input_tokens":100,"output_tokens":9,"input_tokens_details":{"cached_tokens":60}}`
	oaiWhole = `{"id":"resp_1","object":"response","status":"completed","output":[` + oaiThink + `,` + oaiMsg + `],` + oaiUse + `}`

	chatUse   = `"usage":{"prompt_tokens":100,"completion_tokens":9,"prompt_tokens_details":{"cached_tokens":60}}`
	chatWhole = `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OLA"},"finish_reason":"stop"}],` + chatUse + `}`
	chatSSE   = `data: {"choices":[{"index":0,"delta":{"content":"OLA"}}]}` + "\n\n" + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"choices":[],` + chatUse + `}` + "\n\ndata: [DONE]\n\n"

	oaiAsk = `{"model":"flash","max_tokens":500,"stream":true,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"oi"}]}`
)

func oaiEv(typ, rest string) string {
	return "event: " + typ + "\ndata: {\"type\":\"" + typ + "\"" + rest + "}\n\n"
}

var (
	oaiBegin = oaiEv("response.created", `,"response":{"status":"in_progress"}`)
	oaiText  = oaiEv("response.output_text.delta", `,"output_index":1,"content_index":0,"delta":"OLA"`)
	oaiSSE   = oaiBegin + oaiEv("response.output_item.added", `,"output_index":0,"item":{"type":"reasoning","id":"rs_1"}`) +
		oaiEv("response.output_item.done", `,"output_index":0,"item":`+oaiThink) + oaiText +
		oaiEv("response.output_item.done", `,"output_index":1,"item":`+oaiMsg) +
		oaiEv("response.completed", `,"response":{"status":"completed",`+oaiUse+`}`)
)

// oaiLab: o newRtrLab com o primeiro provedor na API pedida. O segundo continua na da Anthropic.
func oaiLab(t *testing.T, api string) *rtrLab {
	l := newRtrLab(t)
	l.api(api, cstModels{Main: "gpt-6.1-sol"})
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes[0].Model = "gpt-6.1-sol"; return nil }))
	l.a.set(rtrSSE(oaiSSE, nil))
	l.b.set(rtrSSE(rtrSSEOK, nil))
	return l
}

func (l *rtrLab) api(api string, m cstModels) {
	l.t.Helper()
	_, err := cstSave(cstProvider{ID: l.ida, Name: "Alfa", BaseURL: l.a.URL, API: api, cstModels: m}, "")
	cstMust(l.t, err)
}

// oaiFast encurta um prazo durante o teste.
func oaiFast(t *testing.T, v *time.Duration, d time.Duration) {
	old := *v
	*v = d
	t.Cleanup(func() { *v = old })
}

// idle espera o proxy terminar: a memória é gravada logo depois da resposta.
func (l *rtrLab) idle() {
	for l.srv.proxy.active.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
}

func TestClaudeOpenAIForward(t *testing.T) {
	for _, c := range []struct{ api, sse, whole, path string }{
		{cstAPIResponses, oaiSSE, oaiWhole, "/v1/responses"},
		{cstAPIChat, chatSSE, chatWhole, "/v1/chat/completions"},
	} {
		for _, stream := range []bool{true, false} {
			for _, swap := range []bool{false, true} { // o servidor responde do outro jeito
				name := fmt.Sprint(c.api, " stream=", stream, " trocado=", swap)
				l := oaiLab(t, c.api)
				h := []string{"Content-Type", "text/event-stream", "Set-Cookie", "a=1", "X-Request-Id", "req_da_openai", "Openai-Organization", "org"}
				body := c.sse
				if stream == swap {
					h[1], body = "application/json", c.whole
				}
				l.a.set(rtrSays(200, body, h...))
				ask := strings.Replace(oaiAsk, `"stream":true`, fmt.Sprintf(`"stream":%v`, stream), 1)
				st, out, head := l.do("/v1/messages?beta=true", ask, "Anthropic-Beta", "x", "Anthropic-Version", "2023-06-01", "Cookie", "segredo=1", "User-Agent", "claude-cli/2",
					"X-Claude-Code-Session-Id", "sess-1", "X-Claude-Code-Agent-Id", "ag-1", "X-Outro", "2")
				if st != 200 || !strings.Contains(out, "OLA") || !strings.Contains(out, `"model":"gpt-6.1-sol"`) || strings.Contains(out, "event: message_stop") != stream {
					t.Fatalf("%s: %d %s", name, st, out)
				}
				want := "application/json"
				if stream {
					want = "text/event-stream; charset=utf-8"
				}
				if head.Get("Content-Type") != want || head.Get("Set-Cookie") != "" || head.Get("X-Request-Id") != "" || head.Get("Openai-Organization") != "" {
					t.Errorf("%s: cabeçalhos ao Claude: %v", name, head)
				}
				r, sent := l.a.last()
				if r.URL.String() != c.path {
					t.Errorf("%s: %s", name, r.URL)
				}
				var got []string
				for k := range r.Header {
					got = append(got, k)
				}
				slices.Sort(got)
				if strings.Join(got, " ") != "Accept Accept-Encoding Authorization Content-Length Content-Type User-Agent" || r.Header.Get("Authorization") != "Bearer "+cstFakeA || r.Header.Get("User-Agent") != "beth-studio" {
					t.Errorf("%s: cabeçalhos à OpenAI: %v", name, r.Header)
				}
				if !strings.Contains(string(sent), `"model":"gpt-6.1-sol"`) || strings.Contains(string(sent), "sess-1") || strings.Contains(string(sent), rtrTestToken) {
					t.Errorf("%s: corpo: %s", name, sent)
				}
				row := l.rows(1)[0]
				if row.In != 40 || row.CacheR != 60 || row.Out != 9 || row.Why != "" || row.Stream != stream || row.Used != "gpt-6.1-sol" || row.Provider != l.ida || l.b.n() != 0 {
					t.Errorf("%s: medida: %+v", name, row)
				}
			}
		}
	}
}

func TestClaudeOpenAIOptions(t *testing.T) {
	p := cstProvider{ID: "p000000000001", BaseURL: "https://api.openai.com", API: cstAPIResponses, KeyRev: 3, Reasons: "no", cstModels: cstModels{Output: 9000}}
	o := rtrTarget{P: p, Model: "gpt-6.1-sol"}.bridge()
	if !o.Official || o.API != openaibridge.Responses || o.Reasoning != openaibridge.ReasoningOff || o.MaxOutput != 9000 || o.Origin != "p000000000001|3" || o.AppendTool || o.NoSummary {
		t.Errorf("%+v", o)
	}
	p.API, p.Reasons, p.BaseURL = cstAPIChat, "yes", "https://api.openai.com.exemplo.test"
	if o = (rtrTarget{P: p}).bridge(); o.Official || o.API != openaibridge.Chat || o.Reasoning != openaibridge.ReasoningOn {
		t.Errorf("%+v", o)
	}
}

// A conversa vai da OpenAI para a Anthropic e volta: cada um só recebe o raciocínio que aceita.
func TestClaudeOpenAIThereAndBack(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	_, out, _ := l.do("/v1/messages", oaiAsk)
	var sign string
	for _, line := range strings.Split(out, "\n") {
		var e struct{ Delta struct{ Signature string } }
		if d, ok := strings.CutPrefix(line, "data: "); ok && json.Unmarshal([]byte(d), &e) == nil && e.Delta.Signature != "" {
			sign = e.Delta.Signature
		}
	}
	if !strings.Contains(sign, "CIFRADO-DA-OPENAI") {
		t.Fatalf("o raciocínio não veio na assinatura: %s", out)
	}
	hist := `[{"role":"user","content":"oi"},{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"` + sign + `"},{"type":"text","text":"OLA"}]},{"role":"user","content":"e agora?"}]`
	ask := `{"model":"flash","max_tokens":500,"stream":true,"thinking":{"type":"adaptive"},"messages":` + hist + `}`
	rtrSwapFirst(t)
	if st, _, _ := l.do("/v1/messages", ask); st != 200 {
		t.Fatal(st)
	}
	_, sent := l.b.last()
	if want := `[{"role":"user","content":"oi"},{"content":[{"type":"text","text":"OLA"}],"role":"assistant"},{"role":"user","content":"e agora?"}]`; !strings.Contains(string(sent), want) || strings.Contains(string(sent), "CIFRADO") {
		t.Errorf("à Anthropic: %s", sent)
	}
	if st, _, _ := l.do("/v1/messages/count_tokens", ask); st != 200 {
		t.Fatal(st)
	}
	if _, sent = l.b.last(); strings.Contains(string(sent), "CIFRADO") {
		t.Errorf("na contagem: %s", sent)
	}
	rtrSwapFirst(t)
	mixed := strings.Replace(ask, `{"role":"user","content":"e agora?"}`, `{"role":"user","content":"b"},{"role":"assistant","content":[{"type":"thinking","thinking":"hum","signature":"DA-ANTHROPIC"},{"type":"text","text":"sim"}]},{"role":"user","content":"c"}`, 1)
	l.do("/v1/messages", mixed)
	if _, sent = l.a.last(); !strings.Contains(string(sent), `"encrypted_content":"CIFRADO-DA-OPENAI"`) || strings.Contains(string(sent), "DA-ANTHROPIC") {
		t.Errorf("de volta à OpenAI: %s", sent)
	}
	// outra chave pode ser outra conta: o raciocínio da anterior não vai
	_, err := cstSave(cstProvider{ID: l.ida, Name: "Alfa", BaseURL: l.a.URL, API: cstAPIResponses, cstModels: cstModels{Main: "gpt-6.1-sol"}}, cstFakeA)
	cstMust(t, err)
	l.do("/v1/messages", mixed)
	if _, sent = l.a.last(); strings.Contains(string(sent), "CIFRADO") {
		t.Errorf("chave nova: %s", sent)
	}
}

// Quem nunca usou a OpenAI não nota nada, nem com a marca escrita num texto da conversa.
func TestClaudeOpenAIAnthropicUntouched(t *testing.T) {
	l := newRtrLab(t)
	body := `{ "model":"flash-a", "messages": [ {"role":"user", "content":"olha: \"oaib1.x\""} , {"role":"assistant","content":[ {"type":"text","text":"\"oaib1.\""} ]} ] }`
	if st, _, _ := l.do("/v1/messages", body); st != 200 {
		t.Fatal(st)
	}
	if _, got := l.a.last(); string(got) != body {
		t.Errorf("mudou: %s", got)
	}
	// o cadastro e a marca da memória também ficam como eram
	b, _ := os.ReadFile(cstPath())
	if strings.Contains(string(b), `"api"`) || strings.Contains(string(b), `"reasons"`) {
		t.Errorf("%s", b)
	}
}

// Um erro antes do primeiro conteúdo ainda troca de provedor, mesmo depois dos 2 s de rtrPeekWait.
func TestClaudeOpenAISwitchBeforeContent(t *testing.T) {
	fail := oaiEv("response.failed", `,"response":{"status":"failed","error":{"code":"server_error","message":"falhou `+cstFakeA+`"}}`)
	wait := func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(rtrPeekWait + 300*time.Millisecond)
		_, _ = io.WriteString(w, fail)
	}
	for name, h := range map[string]http.HandlerFunc{
		"na hora":       rtrSSE(oaiBegin+fail, nil),
		"depois de 2 s": rtrSSE(oaiBegin, wait),
		"caiu":          rtrSSE(oaiBegin, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
		"sem o fim":     rtrSSE(oaiBegin, nil),
		"página HTML":   rtrSays(200, "<html>manutenção</html>", "Content-Type", "text/html"),
		"HTTP 503":      rtrSays(503, `{"error":{"message":"overloaded"}}`),
	} {
		l := oaiLab(t, cstAPIResponses)
		l.a.set(h)
		if st, out, _ := l.do("/v1/messages", oaiAsk, "X-Claude-Code-Session-Id", "s"); st != 200 || out != rtrSSEOK {
			t.Errorf("%s: %d %q", name, st, out)
		}
		l.idle()
		if m := l.mem(); len(m.Rests) != 1 || m.Rests[0].Provider != l.ida || len(m.Events) != 1 || m.Events[0].Kind != "troca" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	// sem streaming também
	l := oaiLab(t, cstAPIResponses)
	l.a.set(rtrSays(200, `{"status":"failed","error":{"code":"server_error","message":"x"}}`))
	l.b.set(nil)
	if st, out, _ := l.do("/v1/messages", strings.Replace(oaiAsk, "true", "false", 1)); st != 200 || !strings.Contains(out, `"output_tokens":3`) {
		t.Errorf("%d %s", st, out)
	}
	// sozinho, o erro chega com o status e sem a chave
	l = oaiLab(t, cstAPIResponses)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes = c.Models[0].Routes[:1]; return nil }))
	l.a.set(rtrSSE(oaiBegin+fail, nil))
	if st, out, h := l.do("/v1/messages", oaiAsk); st != 500 || !strings.Contains(out, "falhou (chave)") || h.Get("Content-Type") != "application/json" {
		t.Errorf("%d %s %v", st, out, h)
	}
}

func TestClaudeOpenAIMidStream(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	// erro no meio: vai ao Claude sem a chave, e o próximo pedido vai a outro
	l.a.set(rtrSSE(oaiBegin+oaiText+oaiEv("error", `,"code":"insufficient_quota","message":"sem saldo na chave `+cstFakeA+`"`), nil))
	st, out, _ := l.do("/v1/messages", oaiAsk, "X-Claude-Code-Session-Id", "s")
	if st != 200 || !strings.Contains(out, "OLA") || !strings.Contains(out, `event: error`) || !strings.Contains(out, "billing_error") || strings.Contains(out, cstFakeA) || strings.Contains(out, "message_stop") || l.b.n() != 0 {
		t.Fatalf("%d %s", st, out)
	}
	l.idle()
	m := l.mem()
	if len(m.Rests) != 1 || m.Rests[0].Why != "sem_credito" || m.Rests[0].Model != "" {
		t.Errorf("%+v", m.Rests)
	}
	if b, _ := os.ReadFile(rtrMemPath(l.dir)); strings.Contains(string(b), cstFakeA) {
		t.Error("a chave foi para a memória")
	}
	if _, out, _ = l.do("/v1/messages", oaiAsk, "X-Claude-Code-Session-Id", "s"); out != rtrSSEOK {
		t.Errorf("%s", out)
	}
	if r := l.rows(2)[0]; r.Why != "sem_credito" {
		t.Errorf("%+v", r)
	}
	// corte: o Claude vê a conexão cair, também quando o servidor só fecha sem o evento final
	for name, end := range map[string]func(http.ResponseWriter, *http.Request){"queda": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "fim sem aviso": nil} {
		l := oaiLab(t, cstAPIResponses)
		l.a.set(rtrSSE(oaiBegin+oaiText, end))
		res, err := http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", oaiAsk))
		cstMust(t, err)
		if b, err := io.ReadAll(res.Body); err == nil || !strings.Contains(string(b), "OLA") {
			t.Errorf("%s virou fim normal: %q", name, b)
		}
		res.Body.Close()
		if r := l.rows(1)[0]; r.Why != rtrWhyCut {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestClaudeOpenAIErrors(t *testing.T) {
	quota := `{"error":{"message":"You exceeded your current quota. Key ` + cstFakeA + `","type":"insufficient_quota","code":"insufficient_quota"}}`
	l := oaiLab(t, cstAPIResponses)
	l.a.set(rtrSays(429, quota, "X-Request-Id", "req_1"))
	if st, out, _ := l.do("/v1/messages", oaiAsk); st != 200 || out != rtrSSEOK {
		t.Fatalf("%d %s", st, out)
	}
	l.idle()
	if m := l.mem(); len(m.Rests) != 1 || m.Rests[0].Why != "sem_credito" || m.Rests[0].Model != "" {
		t.Errorf("%+v", m.Rests)
	}
	// o que chega ao Claude quando não há troca, e se o provedor descansa
	for _, c := range []struct {
		status    int
		body      string
		want      int
		says, why string
		rests     bool
	}{
		{429, quota, 402, "(chave)", "sem_credito", false},
		{429, `{"error":{"message":"Rate limit reached. Please try again in 7s.","code":"rate_limit_exceeded"}}`, 429, "rate_limit_error", "limite", false},
		{401, `{"error":{"message":"Incorrect API key provided: ` + cstFakeA + `","code":"invalid_api_key"}}`, 401, "(chave)", "recusada", true},
		{404, `{"error":{"message":"The model x does not exist","code":"model_not_found"}}`, 404, "model not found", "modelo", true},
		{404, `Not Found`, 404, "does not have this address", "formato", false},
		{400, `{"error":{"message":"This model's maximum context length is 1000 tokens. However, your messages resulted in 2000 tokens.","code":"context_length_exceeded"}}`, 400, "prompt is too long: 2000 tokens > 1000 maximum", "formato", false},
	} {
		l := oaiLab(t, cstAPIResponses)
		cstMust(t, rtrChange(func(x *rtrCfg) error {
			x.Auto = rtrAuto{Limit: rtrRepeat}
			x.Models[0].Routes = x.Models[0].Routes[:1]
			return nil
		}))
		l.a.set(rtrSays(c.status, c.body, "Set-Cookie", "a=1", "X-Request-Id", "req_1", "Content-Type", "text/plain"))
		st, out, h := l.do("/v1/messages", oaiAsk)
		l.idle()
		if rtrLasting(c.why) { // sem outro provedor, o Router explica no lugar do erro
			if st != 400 || !strings.Contains(out, "Alfa") {
				t.Errorf("%s: %d %s", c.body, st, out)
			}
		} else if st != c.want || !strings.Contains(out, c.says) || h.Get("X-Request-Id") != "" || h.Get("Set-Cookie") != "" || h.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s %v", c.body, st, out, h)
		}
		if c.why == "limite" && h.Get("Retry-After") != "7" {
			t.Errorf("Retry-After: %v", h)
		}
		if strings.Contains(out, cstFakeA) {
			t.Errorf("a chave vazou: %s", out)
		}
		if r := l.rows(1)[0]; r.Why != c.why {
			t.Errorf("%s: %+v", c.body, r)
		}
		if n := len(l.mem().Rests); c.rests && n != 1 || c.why == "formato" && n != 0 {
			t.Errorf("%s: %d descansos", c.body, n)
		}
	}
	// redirecionamento
	l = oaiLab(t, cstAPIResponses)
	l.a.set(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, l.b.URL+"/v1/responses", 307) })
	if st, out, h := l.do("/v1/messages", oaiAsk); st != 502 || h.Get("Location") != "" || l.b.n() != 0 {
		t.Errorf("%d %s", st, out)
	}
	// o que não dá para converter vai ao Claude, sem enviar nada e sem trocar
	l = oaiLab(t, cstAPIResponses)
	st, out, _ := l.do("/v1/messages", `{"model":"flash","max_tokens":9,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"x"}]}`)
	l.idle()
	if st != 400 || !strings.Contains(out, "web_search") || l.a.n() != 0 || l.b.n() != 0 || len(l.mem().Rests) != 0 {
		t.Errorf("%d %s", st, out)
	}
	// uma chave com aspas, que o JSON escapa
	if got := string(rtrHideKey([]byte(`{"m":"a\"b\\c e d"}`), `a"b\c`)); got != `{"m":"(chave) e d"}` {
		t.Error(got)
	}
}

func TestClaudeOpenAIPing(t *testing.T) {
	oaiFast(t, &rtrPingEvery, 150*time.Millisecond)
	l := oaiLab(t, cstAPIResponses)
	go1 := make(chan bool)
	l.a.set(rtrSSE(oaiBegin, func(w http.ResponseWriter, r *http.Request) {
		<-go1
		_, _ = io.WriteString(w, strings.TrimPrefix(oaiSSE, oaiBegin))
	}))
	res, err := http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", oaiAsk))
	cstMust(t, err)
	defer res.Body.Close()
	got := ""
	b := make([]byte, 4096)
	for strings.Count(got, "event: ping") < 2 {
		n, err := res.Body.Read(b)
		cstMust(t, err)
		got += string(b[:n])
	}
	if !strings.HasPrefix(got, "event: message_start") {
		t.Errorf("%s", got)
	}
	close(go1)
	rest, err := io.ReadAll(res.Body)
	if got += string(rest); err != nil || strings.Count(got, "event: message_start") != 1 || !strings.Contains(got, "OLA") || !strings.HasSuffix(got, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n") {
		t.Errorf("%v %s", err, got)
	}
	// calado demais: a conexão morreu, e os nossos pings não podem esconder isso
	oaiFast(t, &rtrSilentMost, 500*time.Millisecond)
	l = oaiLab(t, cstAPIResponses)
	l.a.set(rtrSSE(oaiBegin, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	t0 := time.Now()
	res, err = http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", oaiAsk))
	cstMust(t, err)
	if b, err := io.ReadAll(res.Body); err == nil || time.Since(t0) > 5*time.Second {
		t.Errorf("%v %s", time.Since(t0), b)
	}
	res.Body.Close()
}

// Um provedor que não fecha a conexão depois do fim não segura o Claude, e o cancelamento chega a ele.
func TestClaudeOpenAIEndAndCancel(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	gone := make(chan bool, 1)
	hang := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			gone <- true
		case <-time.After(10 * time.Second):
			gone <- false
		}
	}
	l.a.set(rtrSSE(oaiSSE, hang))
	t0 := time.Now()
	if st, out, _ := l.do("/v1/messages", oaiAsk); st != 200 || !strings.Contains(out, "message_stop") || time.Since(t0) > 3*time.Second || !<-gone {
		t.Errorf("%d %v", st, time.Since(t0))
	}
	l.a.set(rtrSSE(oaiBegin, hang))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	if _, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", oaiAsk)); err == nil {
		t.Error("não foi cancelado")
	}
	if !<-gone {
		t.Error("o cancelamento não chegou ao provedor")
	}
	if r := l.rows(2)[1]; r.Why != rtrWhyCancel || l.b.n() != 0 || len(l.mem().Rests) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestClaudeOpenAICount(t *testing.T) {
	oaiFast(t, &rtrCountWait, 300*time.Millisecond)
	l := oaiLab(t, cstAPIResponses)
	est := openaibridge.EstimateTokens([]byte(oaiAsk), openaibridge.Options{Model: "gpt-6.1-sol"})
	for name, c := range map[string]struct {
		h    http.HandlerFunc
		want int
	}{
		"conta":         {rtrSays(200, `{"object":"response.input_tokens","input_tokens":1234}`), 1234},
		"sem endereço":  {rtrSays(404, `Not Found`), est},
		"sem crédito":   {rtrSays(429, `{"error":{"code":"insufficient_quota"}}`), est},
		"outro formato": {rtrSays(200, `<html>`), est},
		"demora": {func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		}, est},
	} {
		l.a.set(c.h)
		st, out, h := l.do("/v1/messages/count_tokens?beta=true", oaiAsk)
		if want := fmt.Sprintf(`{"input_tokens":%d}`, c.want); st != 200 || out != want || h.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d %s, queria %s", name, st, out, want)
		}
		if r, _ := l.a.last(); r.URL.String() != "/v1/responses/input_tokens" || r.Header.Get("X-Api-Key") != "" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
	}
	l.idle()
	if len(l.mem().Rests) != 0 || l.b.n() != 0 {
		t.Errorf("a contagem mexeu no provedor: %+v", l.mem())
	}
	if r := l.rows(5)[4]; r.Kind != "count" || r.Status != 200 || r.Why != "" {
		t.Errorf("%+v", r)
	}
	l.api(cstAPIChat, cstModels{Main: "gpt-6.1-sol"})
	n := l.a.n()
	if st, out, _ := l.do("/v1/messages/count_tokens", oaiAsk); st != 200 || !strings.HasPrefix(out, `{"input_tokens":`) || l.a.n() != n {
		t.Errorf("chat: %d %s", st, out)
	}
}

// A trava da conversa grande demais compara o corpo do Claude com o que a OpenAI mediu.
func TestClaudeOpenAIFit(t *testing.T) {
	l := oaiLab(t, cstAPIChat)
	l.api(cstAPIChat, cstModels{Main: "gpt-6.1-sol", Context: 50_000})
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		_, b := l.a.last()
		rtrSays(200, fmt.Sprintf(`{"choices":[{"index":0,"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":%d,"completion_tokens":3}}`, 1000+len(b)/4))(w, r)
	})
	c := &fitTalk{l: l, ms: []lm{loopPerson("começo")}}
	c.grow(160_000)
	if st, out := c.send(); st != 200 {
		t.Fatal(st, out)
	}
	n := l.a.n()
	c.grow(80_000)
	if st, out := c.send(); st != 400 || !strings.Contains(out, "prompt is too long: ") || l.a.n() != n || l.b.n() != 0 {
		t.Errorf("%d %s", st, out)
	}
	// o limite que ele informa numa recusa também vale
	l.a.set(rtrSays(400, `{"error":{"message":"maximum context length is 45000 tokens. However, your messages resulted in 61000 tokens.","code":"context_length_exceeded"}}`))
	c.send()
	if x := l.mem().Limits[l.ida+"|gpt-6.1-sol"]; x.Max != 45000 {
		t.Errorf("%+v", l.mem().Limits)
	}
	// mudou a API: o limite e o descanso eram da outra
	s, err := rtrSnapNow()
	cstMust(t, err)
	to, _, _ := s.candidates("flash")
	was := l.srv.proxy.mem.limit(s, to[0])
	l.srv.proxy.mem.failed(s, to[0], rtrVerdict{Why: "sem_credito", Out: true, Account: true}, time.Now())
	l.api(cstAPIResponses, cstModels{Main: "gpt-6.1-sol", Context: 50_000})
	s, err = rtrSnapNow()
	cstMust(t, err)
	if to, _, _ = s.candidates("flash"); was != 45000 || l.srv.proxy.mem.limit(s, to[0]) != 50_000 || l.mem().rest(s, to[0], time.Now()) != nil {
		t.Errorf("%d: a memória da outra API ficou", was)
	}
}

func TestClaudeOpenAIModels(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	l.a.set(rtrSays(200, `{"object":"list","data":[{"id":"gpt-6.1-sol","object":"model"},{"id":"text-embedding-3","object":"model"},{"id":"gpt-image-2"},{"id":"o4-mini"}]}`))
	for _, base := range []string{l.a.URL, l.a.URL + "/v1"} {
		ms, err := rtrFetchModels(context.Background(), cstProvider{BaseURL: base, API: cstAPIChat}, cstFakeA)
		if err != nil || len(ms) != 2 || ms[0].ID != "gpt-6.1-sol" || ms[1].ID != "o4-mini" {
			t.Errorf("%+v %v", ms, err)
		}
		if r, _ := l.a.last(); r.URL.String() != "/v1/models" || r.Header.Get("Authorization") != "Bearer "+cstFakeA || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Anthropic-Version") != "" {
			t.Errorf("%s %v", r.URL, r.Header)
		}
	}
	l.a.set(rtrSays(200, `{"data":[{"id":"whisper-1"}]}`))
	if _, err := rtrFetchModels(context.Background(), cstProvider{BaseURL: l.a.URL, API: cstAPIChat}, cstFakeA); err == nil {
		t.Error("lista só de áudio")
	}
}

func TestClaudeOpenAIProbe(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	ctx := context.Background()
	for _, c := range []struct {
		api, body, code, says string
		status                int
	}{
		{cstAPIResponses, oaiWhole, "ok", "", 200},
		{cstAPIResponses, `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`, "ok", "", 200},
		{cstAPIChat, chatWhole, "ok", "", 200},
		{cstAPIChat, oaiWhole, "formato", "Chat Completions", 200},
		{cstAPIResponses, `<html>`, "formato", "tipo de API", 200},
		{cstAPIResponses, `Not Found`, "formato", "tipo de API", 404},
		{cstAPIResponses, `{"error":{"message":"bad key ` + cstFakeA + `"}}`, "recusada", "(chave)", 401},
		{cstAPIResponses, `{"error":{"code":"insufficient_quota","message":"x"}}`, "sem_credito", "crédito", 429},
		{cstAPIResponses, `{"error":{"code":"model_not_found","message":"no"}}`, "modelo", "gpt-6.1-sol", 404},
		{cstAPIResponses, `{"error":{"code":"rate_limit_exceeded","message":"slow"}}`, "limite", "Espere", 429},
		{cstAPIResponses, ``, "servidor", "problema", 503},
		{cstAPIResponses, ``, "formato", "outro lugar", 302},
	} {
		l.a.set(rtrSays(c.status, c.body))
		got := cstProbe(ctx, cstProvider{BaseURL: l.a.URL, API: c.api}, cstFakeA, "gpt-6.1-sol")
		if got.Code != c.code || got.OK != (c.code == "ok") || !strings.Contains(got.Msg, c.says) || strings.Contains(got.Msg, cstFakeA) {
			t.Errorf("%s %d %s: %+v", c.api, c.status, c.body, got)
		}
		r, b := l.a.last()
		if want := map[string]string{cstAPIResponses: "/v1/responses", cstAPIChat: "/v1/chat/completions"}[c.api]; r.URL.String() != want || !json.Valid(b) || r.Header.Get("X-Claude-Code-Session-Id") != "" {
			t.Errorf("%s %s %v", r.URL, b, r.Header)
		}
	}
}

// Todos os campos do contrato com a tela, e o que uma mudança de API invalida.
func TestClaudeOpenAIRecord(t *testing.T) {
	home, _ := cstLab(t)
	h := newHub(false)
	s := &server{hub: h}
	post := func(body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/claude-studio/save", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, r, "")
		var v map[string]any
		cstMust(t, json.Unmarshal(w.Body.Bytes(), &v))
		return w.Code, v
	}
	prov := func(id, rest string) string {
		return `{"key":"` + cstFakeA + `","provider":{"id":"` + id + `","name":"Oa","base_url":"https://api.openai.com/v1","main":"gpt-6.1-sol"` + rest + `}}`
	}
	for _, bad := range []string{`,"api":"gemini"`, `,"api":"openai","reasons":"talvez"`} {
		if st, v := post(prov("", bad)); st != 400 || v["error"] == "" {
			t.Errorf("%s: %d %v", bad, st, v)
		}
	}
	st, v := post(prov("", `,"api":"openai","reasons":"yes","output":9000`))
	if st != 200 {
		t.Fatal(st, v)
	}
	id := v["id"].(string)
	if p := v["providers"].([]any)[0].(map[string]any); p["api"] != "openai" || p["reasons"] != "yes" || p["base_url"] != "https://api.openai.com" || p["output"] != 9000.0 {
		t.Errorf("%v", p)
	}
	learn := func() {
		cstNoteTest(id, cstTest{OK: true, Code: "ok"})
		rtrNoteList(id, []rtrListed{{ID: "x"}}, nil, time.Now())
	}
	for _, c := range []struct {
		rest       string
		test, list bool
		reasons    string
	}{
		{`,"api":"openai","reasons":"yes","output":9000`, false, true, "yes"}, // com chave nova o teste cai; a lista fica
		{`,"api":"openai","reasons":"no","output":9000`, false, true, "no"},
		{`,"api":"openai-chat","reasons":"no","output":9000`, false, false, "no"},
		{`,"reasons":"no","output":9000`, false, false, ""}, // de volta à Anthropic
	} {
		learn()
		if st, v := post(prov(id, c.rest)); st != 200 {
			t.Fatal(st, v)
		}
		p, err := cst.provider(id)
		cstMust(t, err)
		if _, has := rtrLoadLists()[id]; (p.Test != nil) != c.test || has != c.list || p.Reasons != c.reasons {
			t.Errorf("%s: %+v lista=%v", c.rest, p, has)
		}
	}
	// salvar igual e sem chave não perde o teste
	learn()
	if st, _ := post(strings.Replace(prov(id, `,"output":9000`), cstFakeA, "", 1)); st != 200 {
		t.Fatal(st)
	}
	if p, _ := cst.provider(id); p.Test == nil {
		t.Error("perdeu o teste à toa")
	}
	if apiLevel != 4 {
		t.Error(apiLevel)
	}

	// o seletor do terminal também diz a API
	if st, _ := post(prov(id, `,"api":"openai"`)); st != 200 {
		t.Fatal(st)
	}
	cstWrite(t, filepath.Join(home, ".claude-studio", "settings.json"), `{}`)
	side := cstSides(context.Background())[0]
	rec := agentRecord{Pane: 7, Profile: side.dir()}
	cstRecords = func() []agentRecord { return []agentRecord{rec} }
	h.lastList = []byte(`{"panes":[{"pane_id":7}]}`)
	cstPanesReset()
	b, _ := json.Marshal(h.cstPanes(context.Background()))
	if !strings.Contains(string(b), `"api":"openai"`) {
		t.Errorf("%s", b)
	}
}

func TestClaudeOpenAINeverDirect(t *testing.T) {
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	ctx := context.Background()
	up := newRtrUp(t)
	file := filepath.Join(home, ".claude-studio", "settings.json")
	cstWrite(t, file, `{"permissions":{"allow":["Read"]}}`)
	side := cstSides(ctx)[0]
	cfg := func() cstCfg {
		b, _ := os.ReadFile(file)
		c, err := cstReadCfg(b)
		cstMust(t, err)
		return c
	}
	save := func(id, name, api, key string) (string, error) {
		return cstSave(cstProvider{ID: id, Name: name, BaseURL: up.URL, API: api, cstModels: cstModels{Main: "m-" + name}}, key)
	}
	oa, err := save("", "oa", cstAPIResponses, cstFakeA)
	cstMust(t, err)
	an, err := save("", "an", "", cstFakeB)
	cstMust(t, err)
	an2, err := save("", "an2", "", cstFakeB)
	cstMust(t, err)

	was, _ := os.ReadFile(file)
	for _, force := range []bool{false, true} {
		if err := cstUse(ctx, oa, side, force); !errors.Is(err, errCstOpenAI) || !strings.Contains(err.Error(), "Router") {
			t.Fatalf("%v", err)
		}
	}
	if now, _ := os.ReadFile(file); string(now) != string(was) || up.n() != 0 {
		t.Error("a recusa mexeu no perfil ou testou o provedor")
	}
	if _, err := cstApply([]byte(`{}`), cstProvider{API: cstAPIChat}, "h"); !errors.Is(err, errCstOpenAI) {
		t.Error(err)
	}

	// em uso direto: não muda de API. Fora de uso, muda, mas o Voltar não o traz de volta
	cstMust(t, cstUse(ctx, an, side, false))
	if _, err := save(an, "an", cstAPIChat, ""); err == nil || !strings.Contains(err.Error(), "em uso direto") {
		t.Fatalf("%v", err)
	}
	if p, _ := cst.provider(an); p.API != "" {
		t.Fatal("mudou")
	}
	cstMust(t, cstUse(ctx, an2, side, false))
	_, err = save(an, "an", cstAPIChat, "")
	cstMust(t, err)
	if err := cstUndo(ctx, side); !errors.Is(err, errCstOpenAI) || !strings.Contains(cfg().Helper, an2) {
		t.Fatalf("%v %+v", err, cfg())
	}

	// com o Router ligado, a cópia do modo direto também conta
	up.set(rtrSays(200, `{"data":[]}`))
	cstMust(t, rtrTurnOn(ctx))
	if _, err := save(an2, "an2", cstAPIResponses, ""); err == nil || !strings.Contains(err.Error(), "for desligado") {
		t.Fatalf("%v", err)
	}
	cstMust(t, rtrTurnOff(ctx))
	if c := cfg(); c.router() || !strings.Contains(c.Helper, an2) || c.BaseURL != up.URL {
		t.Fatalf("%+v", c)
	}
	// e se ela apontar para um mesmo assim (um cadastro mudado à mão), o perfil fica sem provedor
	cstMust(t, rtrTurnOn(ctx))
	cstMust(t, cst.change(func(d *cstStoreData) error { d.find(an2).API = cstAPIResponses; return nil }))
	if err := rtrTurnOff(ctx); !errors.Is(err, errRtrNoDirect) {
		t.Fatalf("%v", err)
	}
	if c := cfg(); c.router() || c.BaseURL != "" || c.Helper != "" {
		t.Fatalf("%+v", c)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), `"Read"`) {
		t.Errorf("%s", b)
	}
	if c, _ := rtrLoad(); c.On || c.applied() {
		t.Error("o Router ficou ligado")
	}

	// só provedores da OpenAI, num perfil novo: liga, atende e desliga
	cstMust(t, cst.change(func(d *cstStoreData) error {
		d.Providers = slices.DeleteFunc(d.Providers, func(p cstProvider) bool { return p.ID != oa })
		return nil
	}))
	_ = os.Remove(rtrPath())
	up.set(rtrSSE(oaiSSE, nil))
	cstMust(t, rtrTurnOn(ctx))
	c := cfg()
	if !c.router() || c.Main != "m-oa" {
		t.Fatalf("%+v", c)
	}
	token, _ := secrets.get(rtrTokenKey, nil)
	r, _ := http.NewRequest("POST", c.BaseURL+"/v1/messages", strings.NewReader(strings.Replace(oaiAsk, "flash", "m-oa", 1)))
	r.Header.Set("X-Api-Key", token)
	res, err := http.DefaultClient.Do(r)
	cstMust(t, err)
	if b, _ := io.ReadAll(res.Body); !strings.Contains(string(b), "OLA") {
		t.Errorf("%s", b)
	}
	res.Body.Close()
	cstMust(t, rtrTurnOff(ctx))
	if c := cfg(); c.router() || c.BaseURL != "" {
		t.Errorf("%+v", c)
	}
}

// O perfil importado (com o comando de chave que já tinha) e o WSL desligado.
func TestClaudeOpenAINeverDirectImported(t *testing.T) {
	home, side := cstLab(t)
	ctx := context.Background()
	up := newRtrUp(t)
	file := filepath.Join(home, ".claude-silk", "settings.json")
	cstWrite(t, file, `{"apiKeyHelper":"echo `+cstFakeA+`","env":{"ANTHROPIC_BASE_URL":"`+up.URL+`","ANTHROPIC_DEFAULT_MODEL":"m"}}`)
	side = cstSides(ctx)[0]
	id, _, err := cstReadSide(side)
	cstMust(t, err)
	b, err := cstSave(cstProvider{Name: "B", BaseURL: up.URL, cstModels: cstModels{Main: "m"}}, cstFakeB)
	cstMust(t, err)
	to := func(key string) error {
		p, _ := cst.provider(id)
		p.API = cstAPIResponses
		_, err := cstSave(p, key)
		return err
	}
	if err := to(""); err == nil {
		t.Fatal("mudou a API do que o perfil usa")
	}
	cstMust(t, cstUse(ctx, b, side, false))
	old := cstSides
	cstSides = func(ctx context.Context) []cstSide {
		s := old(ctx)
		s[0].Running = false
		return s
	}
	if err := to(""); err == nil || !strings.Contains(err.Error(), "não consigo ver") {
		t.Fatalf("%v", err)
	}
	cstSides = old
	cstMust(t, to(""))
	if err := cstUndo(ctx, side); !errors.Is(err, errCstOpenAI) {
		t.Fatalf("%v", err)
	}
	// a leitura de um perfil não confunde o cadastro da OpenAI com o do perfil
	cfg, err := cstReadCfg([]byte(`{"apiKeyHelper":"echo ` + cstFakeA + `","env":{"ANTHROPIC_BASE_URL":"` + up.URL + `","ANTHROPIC_DEFAULT_MODEL":"m"}}`))
	cstMust(t, err)
	if got, _ := cstImport(side.ID, cfg); got == id || got == "" {
		t.Error(got)
	}
}

// "Tentar agora" e o teste do cadastro falam o formato do provedor e o tiram do descanso.
func TestClaudeOpenAIWake(t *testing.T) {
	_, side := cstLab(t)
	rtrFakeProcess(t)
	ctx := context.Background()
	up := newRtrUp(t)
	id, err := cstSave(cstProvider{Name: "Oa", BaseURL: up.URL, API: cstAPIResponses, cstModels: cstModels{Main: "gpt-6.1-sol"}}, cstFakeA)
	cstMust(t, err)
	up.set(rtrSays(429, `{"error":{"code":"insufficient_quota","message":"x"}}`))
	cstMust(t, rtrTurnOn(ctx))
	t.Cleanup(func() { _ = rtrTurnOff(ctx) })
	c, _ := rtrLoad()
	token, _ := secrets.get(rtrTokenKey, nil)
	rest := func() {
		t.Helper()
		r, _ := http.NewRequest("POST", rtrBase(c.Port)+"/v1/messages", strings.NewReader(strings.Replace(oaiAsk, "flash", "gpt-6.1-sol", 1)))
		r.Header.Set("X-Api-Key", token)
		res, err := http.DefaultClient.Do(r)
		cstMust(t, err)
		_, _ = io.ReadAll(res.Body)
		res.Body.Close()
		if m := rtrMemRead(dataDir()); len(m.Rests) != 1 {
			t.Fatalf("%+v", m)
		}
	}
	rest()
	if err := rtrWake(ctx, id, ""); err == nil || !strings.Contains(err.Error(), "sem crédito") {
		t.Errorf("%v", err)
	}
	up.set(rtrSays(200, oaiWhole))
	cstMust(t, rtrWake(ctx, id, ""))
	if r, _ := up.last(); r.URL.Path != "/v1/responses" || len(rtrMemRead(dataDir()).Rests) != 0 {
		t.Errorf("%s %+v", r.URL, rtrMemRead(dataDir()).Rests)
	}
	up.set(rtrSays(429, `{"error":{"code":"insufficient_quota","message":"x"}}`))
	rest()
	up.set(rtrSays(200, oaiWhole))
	p, _ := cst.provider(id)
	if x := cstTestProvider(ctx, p, side); !x.OK || len(rtrMemRead(dataDir()).Rests) != 0 {
		t.Errorf("%+v", x)
	}
}

func TestClaudeOpenAIKeyCutInError(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes = c.Models[0].Routes[:1]; return nil }))
	for _, pad := range []int{300 - len(cstFakeA) + 1, 295, rtrMaxErr - 8} {
		l.a.set(rtrSays(400, strings.Repeat("x", pad)+cstFakeA+" recusada", "Content-Type", "text/plain"))
		if _, out, _ := l.do("/v1/messages", oaiAsk); strings.Contains(out, cstFakeA[:7]) || !strings.Contains(out, "xxx") {
			t.Errorf("%d: %.400s", pad, out)
		}
	}
	l.api("", cstModels{Main: "gpt-6.1-sol"})
	l.a.set(rtrSays(400, strings.Repeat("x", rtrMaxErr-8)+cstFakeA))
	if _, out, _ := l.do("/v1/messages", oaiAsk); strings.Contains(out, cstFakeA[:7]) {
		t.Errorf("%s", out[len(out)-60:])
	}
}

// O cadastro ilegível não prende o perfil no Router, nem impede o Voltar.
func TestClaudeRouterOffBadStore(t *testing.T) {
	home, side := cstLab(t)
	rtrFakeProcess(t)
	ctx := context.Background()
	up := newRtrUp(t)
	file := filepath.Join(home, ".claude-studio", "settings.json")
	cstWrite(t, file, `{"env":{"ANTHROPIC_BASE_URL":"`+up.URL+`","ANTHROPIC_AUTH_TOKEN":"`+cstFakeA+`","ANTHROPIC_DEFAULT_MODEL":"antes"}}`)
	side = cstSides(ctx)[0]
	an, err := cstSave(cstProvider{Name: "an", BaseURL: up.URL, cstModels: cstModels{Main: "m"}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, cstUse(ctx, an, side, false))
	up.set(rtrSays(200, `{"data":[]}`))
	cstMust(t, rtrTurnOn(ctx))
	files, _ := filepath.Glob(cstPath() + "*")
	for _, f := range files {
		cstMust(t, os.WriteFile(f, []byte("{lixo"), 0o600))
	}
	if _, err := cst.load(); err == nil {
		t.Fatal("o cadastro devia estar ilegível")
	}
	cstMust(t, rtrTurnOff(ctx))
	read := func() cstCfg {
		b, _ := os.ReadFile(file)
		c, err := cstReadCfg(b)
		cstMust(t, err)
		return c
	}
	if c := read(); c.router() || !strings.Contains(c.Helper, an) {
		t.Fatalf("%+v", c)
	}
	cstMust(t, cstUndo(ctx, side))
	if c := read(); c.Main != "antes" || c.InlineKey != cstFakeA {
		t.Errorf("%+v", c)
	}
}

// A chave escrita no perfil não deixa rastro do lado: com ele desligado e no Router, a API não muda.
func TestClaudeOpenAINeverDirectInline(t *testing.T) {
	home, side := cstLab(t)
	rtrFakeProcess(t)
	ctx := context.Background()
	up := newRtrUp(t)
	file := filepath.Join(home, ".claude-studio", "settings.json")
	cstWrite(t, file, `{"env":{"ANTHROPIC_BASE_URL":"`+up.URL+`","ANTHROPIC_AUTH_TOKEN":"`+cstFakeA+`","ANTHROPIC_DEFAULT_MODEL":"m"}}`)
	side = cstSides(ctx)[0]
	id, _, err := cstReadSide(side)
	cstMust(t, err)
	up.set(rtrSays(200, `{"data":[]}`))
	cstMust(t, rtrTurnOn(ctx))
	old, run := cstSides, false
	cstSides = func(ctx context.Context) []cstSide { s := old(ctx); s[0].Running = run; return s }
	p, _ := cst.provider(id)
	p.API = cstAPIResponses
	if _, err := cstSave(p, ""); err == nil || !strings.Contains(err.Error(), "não consigo ver") {
		t.Errorf("%v", err)
	}
	run = true
	cstMust(t, rtrTurnOff(ctx))
	b, _ := os.ReadFile(file)
	if c, _ := cstReadCfg(b); c.router() || c.BaseURL != up.URL || c.InlineKey != cstFakeA {
		t.Errorf("%s", b)
	}
	// desligado o lado, mas fora do Router e sem uso: pode mudar
	run = false
	b2, err := cstSave(cstProvider{Name: "B", BaseURL: up.URL, cstModels: cstModels{Main: "m"}}, cstFakeB)
	cstMust(t, err)
	q, _ := cst.provider(b2)
	q.API = cstAPIResponses
	_, err = cstSave(q, "")
	cstMust(t, err)
}

// Mudo depois do nosso ping: descansa, e a repetição do Claude vai a outro. O cancelamento não conta.
func TestClaudeOpenAISilentRests(t *testing.T) {
	oaiFast(t, &rtrPingEvery, 30*time.Millisecond)
	oaiFast(t, &rtrSilentMost, 250*time.Millisecond)
	l := oaiLab(t, cstAPIResponses)
	l.a.set(rtrSSE(oaiBegin, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	ask := func(ctx context.Context) (string, error) {
		res, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", oaiAsk, "X-Claude-Code-Session-Id", "s"))
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		return string(b), err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if _, err := ask(ctx); err == nil {
		t.Fatal("devia ter sido cancelado")
	}
	l.idle()
	if row := l.rows(1)[0]; row.Why != rtrWhyCancel || len(l.mem().Rests) != 0 {
		t.Fatalf("cancelamento: %+v %+v", row, l.mem().Rests)
	}
	if out, err := ask(context.Background()); err == nil || !strings.Contains(out, "ping") {
		t.Fatalf("a queda virou fim normal: %q", out)
	}
	l.idle()
	if row := l.rows(2)[1]; row.Why != rtrWhyCut || len(l.mem().Rests) != 1 || l.mem().Rests[0].Why != rtrWhyNet || l.mem().Rests[0].Provider != l.ida {
		t.Fatalf("%+v %+v", row, l.mem().Rests)
	}
	n := l.a.n()
	if out, err := ask(context.Background()); err != nil || !strings.Contains(out, "message_stop") || l.a.n() != n || l.b.n() != 1 {
		t.Errorf("não trocou: a=%d b=%d %v %q", l.a.n()-n, l.b.n(), err, out)
	}
}

func TestClaudeOpenAICatalogHeader(t *testing.T) {
	l := oaiLab(t, cstAPIResponses)
	was := cstCatalog
	cstCatalog = append(append([]cstCatalogItem(nil), was...), cstCatalogItem{ID: "falso", BaseURL: l.a.URL, header: "x-obrigatorio: false"})
	t.Cleanup(func() { cstCatalog = was })
	if st, out, _ := l.do("/v1/messages", oaiAsk); st != 200 {
		t.Fatal(out)
	}
	if r, _ := l.a.last(); r.Header.Get("X-Obrigatorio") != "false" || r.Header.Get("Authorization") != "Bearer "+cstFakeA {
		t.Errorf("%v", r.Header)
	}
}

func TestClaudeOpenAITranslatorPanic(t *testing.T) {
	raw, done := make(chan []byte, 1), make(chan struct{})
	defer close(done)
	raw <- []byte("data: SEGREDO DA CONVERSA\n\n")
	said := ""
	end := io.EOF
	out, last, _ := rtrTranslate(nil, raw, &end, cstFakeA, done, func(f string, a ...any) { said += fmt.Sprintf(f, a...) }) // sem tradutor: panic
	for range out {
	}
	if *last != io.ErrUnexpectedEOF || !strings.Contains(said, "nil pointer") || !strings.Contains(said, "claude_router_openai.go") || strings.Contains(said, "SEGREDO") {
		t.Errorf("%v %q", *last, said)
	}
}
