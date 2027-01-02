package iachat

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Chaves de mentira, em pedaços por causa da trava de segredos do repositório.
var chatKeys = map[string]string{
	"deepinfra": strings.Repeat("Di0x", 8),
	"groq":      "gsk" + "_" + strings.Repeat("Gq0x", 12),
	"mistral":   strings.Repeat("Mi0x", 8),
	"minimax":   "sk-" + "api-" + strings.Repeat("Mm0x", 10),
}

func chatRig(t *testing.T, f *fake) *rig {
	r := newRig(t, f.URL)
	r.set(func() { r.keys = chatKeys })
	for p := range chatKeys {
		if err := r.e.SetConsent("cel1", p, true); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func chatMsg(provider string) SendReq {
	return SendReq{ID: "envio-0001", Text: "Olá", Provider: provider, Model: providerOf(provider).Models[0].ID}
}

func raw(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	for _, l := range lines {
		_, _ = io.WriteString(w, l+"\n\n")
		w.(http.Flusher).Flush()
	}
}

// Uma resposta inteira de cada um, no formato da documentação dele: o raciocínio some do texto e entra no custo.
func TestChatEachProvider(t *testing.T) {
	for _, c := range []struct {
		provider, body, notBody string
		lines                   []string
		cost                    usage
	}{
		{"deepinfra", `"stream_options":{"include_usage":true}`, `include_reasoning`, []string{
			`data: {"choices":[{"delta":{"role":"assistant","content":"","reasoning_content":"segredo"},"finish_reason":null}]}`,
			`data: {"choices":[{"delta":{"content":"oi "},"finish_reason":null}],"usage":null}`,
			`data: {"choices":[{"delta":{"content":"você"},"finish_reason":null}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":400}}}`,
			`data: [DONE]`,
		}, usage{in: 1000, cached: 400, out: 50}},
		{"groq", `"include_reasoning":false`, `"max_tokens"`, []string{
			`data: {"choices":[{"delta":{"role":"assistant","reasoning":"segredo"},"finish_reason":null}],"x_groq":{"id":"req_1"}}`,
			`data: {"choices":[{"delta":{"content":"oi você"},"finish_reason":null}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"x_groq":{"id":"req_1","usage":{"prompt_tokens":1000,"completion_tokens":50}}}`,
			`data: [DONE]`,
		}, usage{in: 1000, out: 50}},
		{"mistral", `"reasoning_effort":"medium"`, `stream_options`, []string{
			`data: {"choices":[{"delta":{"role":"assistant","content":[{"type":"thinking","thinking":[{"type":"text","text":"segredo"}]}]},"finish_reason":null}],"usage":null}`,
			`data: {"choices":[{"delta":{"content":[{"type":"thinking","thinking":[],"closed":true},{"type":"text","text":"oi "}]},"finish_reason":null}]}`,
			`data: {"choices":[{"delta":{"content":"você"},"finish_reason":null}]}`,
			`data: {"choices":[{"delta":{"content":""},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"total_tokens":1050,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":0}}}`,
			`data: [DONE]`,
		}, usage{in: 1000, out: 50}},
		{"minimax", `"max_completion_tokens":16000`, `"max_tokens"`, []string{
			`data: {"choices":[{"index":0,"delta":{"reasoning_content":"segredo"}}],"usage":null,"base_resp":{"status_code":0}}`,
			`data: {"choices":[{"index":0,"delta":{"content":"oi você"}}],"usage":null}`,
			`data: {"choices":[{"finish_reason":"stop","index":0,"delta":{"content":""}}],"usage":null}`,
			// o raciocínio só no total também é saída
			`data: {"choices":[],"usage":{"total_tokens":1050,"prompt_tokens":1000,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":114}}}`,
			`data: [DONE]`,
		}, usage{in: 1000, cached: 114, out: 50}},
	} {
		t.Run(c.provider, func(t *testing.T) {
			f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("rota %s", r.URL.Path)
				}
				raw(w, c.lines...)
			})
			r := chatRig(t, f)
			text, m := r.wait(r.send(chatMsg(c.provider)).Reply)
			if text != "oi você" || m.State != StDone || m.Estimate || m.Note != "" {
				t.Fatalf("%q %+v", text, m)
			}
			if want := toUSD(providerOf(c.provider).Models[0].cost(c.cost)); !near(m.CostUSD, want) || m.Out != 50 {
				t.Fatalf("custo %v, esperava %v (%+v)", m.CostUSD, want, m)
			}
			if h := f.heads[0]; h.Get("Authorization") != "Bearer "+chatKeys[c.provider] || h.Get("x-api-key") != "" {
				t.Fatal("cabeçalho de outro provedor")
			}
			if b := f.bodies[0]; !strings.Contains(b, c.body) || strings.Contains(b, c.notBody) || strings.Contains(b, "temperature") || strings.Contains(b, "tools") {
				t.Fatalf("corpo %s", b)
			}
			r.until("conversa livre", func() bool { return r.spent().ReservedUSD == 0 })
			if b, _ := os.ReadFile(filepath.Join(r.dir, convFile(conv1))); strings.Contains(string(b), "segredo") {
				t.Fatal("o raciocínio foi guardado")
			}
		})
	}
}

func TestChatFinishReasons(t *testing.T) {
	for reason, want := range map[string][2]string{
		"length": {StDone, "tamanho"}, "model_length": {StDone, "contexto"}, "content_filter": {StDone, "recusa"},
		"tool_calls": {StDone, ""}, "error": {StInterrupted, ""},
	} {
		f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			raw(w, `data: {"choices":[{"delta":{"content":"x"},"finish_reason":"`+reason+`"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`, `data: [DONE]`)
		})
		r := chatRig(t, f)
		if _, m := r.wait(r.send(chatMsg("mistral")).Reply); m.State != want[0] || m.Note != want[1] || m.Estimate {
			t.Fatalf("%s: %+v", reason, m)
		}
	}
}

// Só raciocínio até o teto: a pessoa vê o motivo, não o raciocínio.
func TestChatOnlyReasoning(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		raw(w, `data: {"choices":[{"delta":{"content":"<think>segredo sem fim"}}]}`, `data: {"choices":[{"delta":{},"finish_reason":"length"}]}`,
			`data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":16000}}`, `data: [DONE]`)
	})
	r := chatRig(t, f)
	if text, m := r.wait(r.send(chatMsg("minimax")).Reply); text != "" || m.Note != "tamanho" || m.Out != 16000 {
		t.Fatalf("%q %+v", text, m)
	}
}

func TestThinkFilter(t *testing.T) {
	for in, want := range map[string]string{
		"<think>a <b> c</think>\n\nresposta":  "resposta",
		"\n <think>a</think>resposta":         "resposta",
		"<think>nunca fecha":                  "",
		"<thin":                               "<thin",
		"use a marca <think> no texto":        "use a marca <think> no texto",
		"<think></think>ok </think> continua": "ok </think> continua",
		"  recuo":                             "  recuo",
		"ação":                                "ação",
	} {
		for size := 1; size <= len(in); size++ { // cortado em qualquer ponto
			var k think
			out := ""
			for i := 0; i < len(in); i += size {
				out += k.feed(in[i:min(len(in), i+size)])
			}
			if out += k.end(); strings.TrimLeft(out, "\n") != want {
				t.Fatalf("%q de %d em %d: %q", in, size, size, out)
			}
		}
	}
}

func TestChatErrors(t *testing.T) {
	secret := chatKeys["groq"]
	for _, c := range []struct {
		name, provider string
		status         int
		retry, body    string
		code           string
		maybe          bool
		calls          int
	}{
		{"chave", "groq", 401, "", `{"error":{"message":"Invalid API Key","type":"invalid_request_error","code":"invalid_api_key"}}`, "chave", false, 1},
		{"429 com espera", "groq", 429, "1", `{"error":{"message":"Rate limit reached","type":"tokens","code":"rate_limit_exceeded"}}`, "muitos_pedidos", false, 2},
		{"limite de gasto", "groq", 400, "", `{"error":{"message":"API access blocked: spend limit reached"}}`, "saldo", false, 1},
		{"contexto", "groq", 400, "", `{"error":{"message":"Please reduce the length","code":"context_length_exceeded"}}`, "conversa_longa", false, 1},
		{"pedido, com a chave no texto", "groq", 400, "", `{"error":{"message":"bad ` + secret + `"}}`, "pedido", false, 1},
		{"sem saldo", "deepinfra", 402, "", `{"detail":{"error":"balance"}}`, "saldo", false, 1},
		{"cheio", "deepinfra", 429, "", `{"detail":{"error":"Model busy, retry later"}}`, "muitos_pedidos", false, 1},
		{"escopo", "deepinfra", 403, "", `{"detail":{"error":"this API key does not have the 'inference' scope"}}`, "chave", false, 1},
		{"capacidade", "mistral", 503, "", `{"object":"error","message":"Not enough capacity available for this request"}`, "sobrecarga", false, 1},
		{"validação", "mistral", 422, "", `{"object":"error","message":"Invalid model","type":"invalid_request"}`, "pedido", false, 1},
		{"sem saldo com 200", "minimax", 200, "", `{"base_resp":{"status_code":1008,"status_msg":"insufficient balance"}}`, "saldo", false, 1},
		{"chave com 200", "minimax", 200, "", `{"base_resp":{"status_code":2049,"status_msg":"invalid api key"}}`, "chave", false, 1},
		{"sem saldo com 500", "minimax", 500, "", `{"type":"error","error":{"type":"api_error","message":"insufficient balance (1008)"}}`, "saldo", false, 1},
		{"muitos pedidos", "minimax", 429, "", `{"error":{"message":"rate limit (1002)"}}`, "muitos_pedidos", false, 1},
		{"conteúdo de entrada", "minimax", 200, "", `{"base_resp":{"status_code":1026,"status_msg":"sensitive"}}`, "recusado", false, 1},
		{"conteúdo de saída", "minimax", 200, "", `{"base_resp":{"status_code":1027,"status_msg":"sensitive"}}`, "recusado", true, 1},
		{"erro do servidor", "minimax", 500, "", `{"error":{"message":"unknown error (1000)"}}`, "servidor", true, 1},
		{"desvio", "deepinfra", 307, "", ``, "formato", false, 1},
		{"resposta que não é fluxo", "deepinfra", 200, "", `{"choices":[]}`, "formato", true, 1},
	} {
		t.Run(c.provider+" "+c.name, func(t *testing.T) {
			f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if c.retry != "" {
					w.Header().Set("Retry-After", c.retry)
				}
				if c.status == 307 {
					w.Header().Set("Location", "/outro")
				}
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			})
			r := chatRig(t, f)
			_, m := r.wait(r.send(chatMsg(c.provider)).Reply)
			if m.Code != c.code || m.Maybe != c.maybe || f.calls() != c.calls {
				t.Fatalf("%+v, %d chamadas", m, f.calls())
			}
			if (r.spent().SpentUSD > 0) != c.maybe || r.spent().ReservedUSD != 0 {
				t.Fatalf("gasto %+v", r.spent())
			}
			if strings.Contains(m.Err, chatKeys[c.provider]) {
				t.Fatal("a chave aparece no erro")
			}
		})
	}
}

// Erro e corte no meio, em cada jeito de avisar: nunca repete e conta a reserva inteira.
func TestChatBreaksInTheMiddle(t *testing.T) {
	part := `data: {"choices":[{"delta":{"content":"meta"}}]}`
	for name, c := range map[string]struct {
		lines []string
		code  string
	}{
		"corte":                {[]string{part}, "cortada"},
		"[DONE] sem fim":       {[]string{part, `data: [DONE]`}, "cortada"},
		"erro em objeto":       {[]string{part, `data: {"error":{"message":"boom"}}`}, "provedor_erro"},
		"erro em texto":        {[]string{part, "event: error\ndata: {\"error\":\"boom\"}"}, "provedor_erro"},
		"limite":               {[]string{part, `data: {"error":{"type":"rate_limit_exceeded","message":"x"}}`}, "muitos_pedidos"},
		"erro da MiniMax":      {[]string{part, `data: {"choices":[],"base_resp":{"status_code":1008,"status_msg":"insufficient balance"}}`}, "saldo"},
		"depois de raciocinar": {[]string{`data: {"choices":[{"delta":{"reasoning_content":"segredo"}}]}`, `data: {"error":{"message":"boom"}}`}, "provedor_erro"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { raw(w, c.lines...) })
			r := chatRig(t, f)
			a := r.send(chatMsg("minimax"))
			text, m := r.wait(a.Reply)
			if m.State != StInterrupted || m.Code != c.code || !m.Maybe || f.calls() != 1 || strings.Contains(text, "segredo") {
				t.Fatalf("%q %+v, %d chamadas", text, m, f.calls())
			}
			q := chatMsg("minimax")
			if most := toUSD(providerOf("minimax").model(q.Model).maxCost([]turn{{true, q.Text}})); !near(r.spent().SpentUSD, most) {
				t.Fatalf("gasto %+v, reserva %v", r.spent(), most)
			}
		})
	}
}

// Acabou direito, mas sem dizer o uso: a resposta vale e o gasto é contado para mais.
func TestChatWithoutUsage(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		raw(w, `data: {"choices":[{"delta":{"content":"oi"},"finish_reason":"stop"}]}`)
	})
	r := chatRig(t, f)
	if text, m := r.wait(r.send(chatMsg("mistral")).Reply); text != "oi" || m.State != StDone || !m.Maybe || m.CostUSD <= 0 {
		t.Fatalf("%q %+v", text, m)
	}
}

// A resposta que falhou deixa duas mensagens seguidas da pessoa: vão juntas.
func TestChatJoinsSameRole(t *testing.T) {
	p := providerOf("mistral")
	b, _ := json.Marshal(chatBody(p, &p.Models[0], []turn{{true, "a"}, {true, "b"}, {false, "c"}, {true, "d"}})["messages"])
	if string(b) != `[{"role":"user","content":"a\n\nb"},{"role":"assistant","content":"c"},{"role":"user","content":"d"}]` {
		t.Fatalf("%s", b)
	}
}

// Cada provedor só aceita o formato dele. DeepInfra e Mistral não têm prefixo: entre as duas não há como saber.
func TestChatKeyFormats(t *testing.T) {
	all := map[string]string{"anthropic": antKey, "openai": oaiKey}
	for p, k := range chatKeys {
		all[p] = k
	}
	same := func(a, b string) bool {
		plain := map[string]bool{"deepinfra": true, "mistral": true}
		return a == b || (plain[a] && plain[b])
	}
	for _, p := range providers {
		for from, k := range all {
			if ok := apiKeyProblem(p.ID, k) == ""; ok != same(p.ID, from) {
				t.Fatalf("chave de %s em %s: aceita=%v", from, p.ID, ok)
			}
		}
		for _, bad := range []string{"", "x", "eyJ" + strings.Repeat("hbGciOi", 8), "jwt:" + "eyJ" + strings.Repeat("hbGciOi", 8),
			"sk-" + "ant-oat01-" + strings.Repeat("0", 40), "sk-" + "cp-" + strings.Repeat("0", 40), "sk-" + "st-" + strings.Repeat("0", 40), chatKeys["mistral"] + " x"} {
			why := apiKeyProblem(p.ID, bad)
			if why == "" || (len(bad) > 3 && strings.Contains(why, bad)) {
				t.Fatalf("%s aceitou ou mostrou uma credencial que não serve", p.ID)
			}
		}
	}
	if why := apiKeyProblem("minimax", "sk-"+"cp-"+strings.Repeat("0", 40)); !strings.Contains(why, "M Plan") {
		t.Fatal(why)
	}
}

// Só modelos com preço, de um endereço oficial por HTTPS; nada sem filtro.
func TestCatalogIsSane(t *testing.T) {
	for _, p := range providers {
		if !strings.HasPrefix(p.base, "https://") || !strings.HasPrefix(p.Privacy, "https://") || len(p.Models) < 2 || len(p.Models) > 3 {
			t.Fatalf("%+v", p)
		}
		if (p.chat != nil) != (p.Consent == 2 && len(p.Notices) > 1) {
			t.Fatalf("%s: avisos do consentimento", p.ID)
		}
		for _, m := range p.Models {
			if m.Short.In <= 0 || m.Short.Out <= 0 || m.Short.Cached <= 0 || m.Short.Write < m.Short.In || m.maxHistory() < 300_000 {
				t.Fatalf("%s: %+v", m.ID, m)
			}
			if l := strings.ToLower(m.ID + m.Name); strings.Contains(l, "uncensored") || strings.Contains(l, "abliterated") {
				t.Fatal(m.ID)
			}
		}
	}
}

// Quem já aceitou Anthropic e OpenAI continua valendo; os novos pedem a versão com os avisos deles.
func TestConsentVersions(t *testing.T) {
	f := newFake(t, func(int, http.ResponseWriter, *http.Request) {})
	r := newRig(t, f.URL)
	_ = os.WriteFile(filepath.Join(r.dir, consentFile), []byte(`{"cel1":{"anthropic":{"em":1,"versao":1},"mistral":{"em":1,"versao":1}}}`), 0o600)
	r.set(func() { r.keys = map[string]string{"anthropic": antKey, "mistral": chatKeys["mistral"]} })
	r.open()
	for _, p := range r.e.Catalog("cel1", false).Providers {
		if p.Consent != (p.ID == "anthropic") || (len(p.Notices) > 0) != (p.ID == "mistral") || p.Version != r.e.ConsentVersionOf(p.ID) {
			t.Fatalf("%+v", p)
		}
	}
	r.refuse(chatMsg("mistral"), "consentimento")
}

func TestHistoryFitsTheModel(t *testing.T) {
	r := newRig(t, "http://127.0.0.1:1")
	r.set(func() { r.keys = chatKeys })
	for _, p := range []string{"groq", "mistral"} {
		_ = r.e.SetConsent("cel1", p, true)
	}
	c := Conversation{ID: conv1, Rev: 4}
	for i := range 4 {
		c.Messages = append(c.Messages, Message{ID: "mensagem-" + string(rune('0'+i)), Role: "pessoa", Text: strings.Repeat("a", 90_000)})
	}
	_ = r.e.save(&c)
	q := chatMsg("groq")
	q.Rev = 4
	if x := r.refuse(q, "conversa_longa"); !strings.Contains(x.Msg, "Escolha outro") {
		t.Fatal(x.Msg)
	}
	q = chatMsg("mistral")
	q.Rev = 4
	if res := r.send(q); !res.Warn {
		t.Fatal("não avisou que está quase cheia")
	}
}

// A chave nova da Mistral tem prefixo próprio; ela não serve nos outros provedores.
func TestChaveNovaDaMistral(t *testing.T) {
	key := "mstrl" + "_" + strings.Repeat("Falsa000", 4) + "_" + "abc123"
	if why := apiKeyProblem("mistral", key); why != "" {
		t.Fatal(why)
	}
	for _, p := range []string{"deepinfra", "groq", "openai", "minimax", "anthropic"} {
		if apiKeyProblem(p, key) == "" {
			t.Errorf("%s aceitou chave da Mistral", p)
		}
	}
}
