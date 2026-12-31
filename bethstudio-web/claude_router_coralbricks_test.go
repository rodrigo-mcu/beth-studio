package main

// A Coral Bricks atrás do Router: um servidor falso com a lista, os endereços e os erros que o
// inference.coralbricks.ai devolveu sem chave em 31/12/2026, e o saldo e o erro 503 da documentação.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Os nomes da lista pública, na ordem dela: o primeiro é o mais caro.
var coralNames = []string{"deepseek-v4.1-flash-fast", "deepseek-v4.1-flash", "deepseek-v4.1-flash-value", "qwen4-35b-a3b", "qwen4-35b-a3b-value", "qwen4-35b-a3b-fast",
	"qwen4-35b-a3b-abliterated", "qwen4-35b-a3b-abliterated-value", "qwen4-35b-a3b-abliterated-fast", "deepseek-v4.1-flash-abliterated", "deepseek-v4.1-flash-abliterated-value",
	"deepseek-v4.1-flash-abliterated-fast", "glm-5.4-value", "glm-5.4-abliterated-value"}

func coralList(prefix string) string {
	var rows []string
	for _, n := range coralNames {
		rows = append(rows, `{"id":"`+prefix+n+`","object":"model","owned_by":"coralbricks","name":"`+n+` (nome)","type":"chat","context_length":1048576,"max_output_tokens":393216,"endpoints":["chat/completions"],"capabilities":{"tools":true,"reasoning":true}}`)
	}
	return `{"object":"list","contract_version":"2.0","data":[` + strings.Join(rows, ",") + `]}`
}

type coralFake struct {
	*httptest.Server
	mu     sync.Mutex
	prefix string // o que a lista põe antes de cada nome
	full   bool   // sem lugar para mais um pedido
	path   string
	body   string
}

func newCoralFake(t *testing.T) *coralFake {
	f := &coralFake{prefix: "coralbricks/"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.path, f.body = r.URL.Path, string(b)
		prefix, full := f.prefix, f.full
		f.mu.Unlock()
		says := func(status int, body string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
		var m struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.Unmarshal(b, &m)
		claude := strings.HasPrefix(r.URL.Path, "/v1/messages")
		switch {
		case !claude && r.URL.Path != "/v1/models" && r.URL.Path != "/v1/quota":
			says(404, `{"error":{"message":"Not Found","type":"invalid_request_error","param":null,"code":"not_found"}}`)
		case r.Header.Get("Authorization") != "Bearer "+cstFakeA && claude:
			says(401, `{"type":"error","error":{"type":"authentication_error","message":"invalid api key — keys look like 'cb_…' (older keys 'ak_…')"}}`)
		case r.Header.Get("Authorization") != "Bearer "+cstFakeA:
			says(401, `{"error":{"message":"invalid api key — keys look like 'cb_…' (older keys 'ak_…')","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`)
		case r.URL.Path == "/v1/models":
			says(200, coralList(prefix))
		case r.URL.Path == "/v1/quota":
			says(200, `{"object":"credits","currency":"USD","balance":34.14,"balance_cents":3420,"pending_charge_cents":6}`)
		case r.URL.Path == "/v1/messages/count_tokens":
			says(200, `{"input_tokens":7}`)
		case !slices.Contains(coralNames, m.Model): // só os nomes da documentação
			says(404, `{"type":"error","error":{"type":"not_found_error","message":"model not found"}}`)
		case full:
			says(503, `{"type":"error","error":{"type":"api_error","message":"no capacity for model '`+m.Model+`' within 120s; retry shortly"}}`)
		case m.Stream:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, rtrSSEOK)
		default:
			says(200, `{"id":"msg_1","type":"message","role":"assistant","model":"`+m.Model+`","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *coralFake) set(prefix string, full bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prefix, f.full = prefix, full
}

func (f *coralFake) last() (path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.path, f.body
}

func TestClaudeCoralBricksCatalog(t *testing.T) {
	c := cstServerOf("https://inference.coralbricks.ai/v1") // o endereço que o site mostra também serve
	if c == nil || c.ID != "coralbricks" || c.API != "" || c.Context != 1048576 || !c.noToolSearch || c.fixedThinking || c.Privacy == "" ||
		!slices.Equal(c.balance, []string{"https://inference.coralbricks.ai/v1/quota"}) {
		t.Fatalf("%+v", c)
	}
	main, tips := c.Main, c.Suggestions
	f := newCoralFake(t)
	cstLab(t)
	pickCatalog(t, "coralbricks", f.URL, "")
	for i := range cstCatalog {
		if cstCatalog[i].ID == "coralbricks" {
			cstCatalog[i].balance = []string{f.URL + "/v1/quota"}
		}
	}
	in := cstProvider{Name: "Coral Bricks", Catalog: "coralbricks", BaseURL: f.URL + "/v1"}
	for _, prefix := range []string{"coralbricks/", ""} { // com chave, a lista pode vir de um jeito ou do outro
		f.set(prefix, false)
		first, ms, err := rtrFirstModel(context.Background(), in, cstFakeA)
		cstMust(t, err)
		var ids []string
		for _, m := range ms {
			if ids = append(ids, m.ID); m.Context != 1048576 || m.Unfit != "" {
				t.Errorf("%+v", m)
			}
		}
		if first != main || !slices.Equal(ids, coralNames) {
			t.Errorf("%q: %s %v", prefix, first, ids)
		}
		for _, n := range tips {
			if !slices.Contains(ids, n) {
				t.Errorf("%s não está em %v", n, ids)
			}
		}
	}
	if _, _, err := rtrFirstModel(context.Background(), in, cstFakeB); err == nil || !strings.Contains(err.Error(), "recusou a chave") {
		t.Errorf("%v", err)
	}
	in.Main = main
	id, err := cstSave(in, cstFakeA)
	cstMust(t, err)
	p, _ := cst.provider(id)
	if r := cstProbe(context.Background(), p, cstFakeA, main); !r.OK {
		t.Errorf("%+v", r)
	}
	if r := cstProbe(context.Background(), p, cstFakeB, main); r.OK || r.Code != "recusada" {
		t.Errorf("%+v", r)
	}
	cstFetchBalance(context.Background(), p, cstFakeA, true)
	if b, _ := cstBalanceNow(p); b.Text != "saldo US$ 34,14" || b.value == nil || *b.value != 34.14 {
		t.Errorf("%+v", b)
	}
}

func TestClaudeCoralBricksForward(t *testing.T) {
	l, f := newRtrLab(t), newCoralFake(t)
	pickCatalog(t, "coralbricks", f.URL, "")
	id, err := cstSave(cstProvider{Name: "Coral Bricks", Catalog: "coralbricks", BaseURL: f.URL, cstModels: cstModels{Main: "deepseek-v4.1-flash-value"}}, cstFakeA)
	cstMust(t, err)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes[0] = rtrRoute{Provider: id, Model: "deepseek-v4.1-flash-value"}
		return nil
	}))
	body := `{"model":"flash","stream":true,"thinking":{"type":"adaptive"},"tools":[{"name":"A","defer_loading":true}],"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"tool_reference","tool_name":"A"}]}]}]}`
	st, out, _ := l.do("/v1/messages", body)
	path, sent := f.last()
	if st != 200 || out != rtrSSEOK || path != "/v1/messages" || !strings.Contains(sent, `"model":"deepseek-v4.1-flash-value"`) || !strings.Contains(sent, `"thinking":{"type":"adaptive"}`) {
		t.Errorf("%d %s\n%s %s", st, out, path, sent)
	}
	if strings.Contains(sent, `"tool_reference"`) || strings.Contains(sent, "defer_loading") {
		t.Errorf("a busca de ferramentas foi: %s", sent)
	}
	if st, out, _ := l.do("/v1/messages/count_tokens", `{"model":"flash","messages":[]}`); st != 200 || out != `{"input_tokens":7}` {
		t.Errorf("contagem: %d %s", st, out)
	}
	// sem lugar no "-value": a conversa segue no próximo da fila
	f.set("", true)
	l.b.set(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, rtrSSEOK)
	})
	if st, out, _ := l.do("/v1/messages", body); st != 200 || out != rtrSSEOK || l.b.n() != 1 {
		t.Errorf("não trocou de provedor: %d %s %d", st, out, l.b.n())
	}
}
