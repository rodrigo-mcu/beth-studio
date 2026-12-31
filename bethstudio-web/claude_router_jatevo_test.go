package main

// A Jatevo atrás do Router: um servidor falso com a lista de modelos, os endereços e os erros que o
// jatevo.ai devolveu sem chave em 30/12/2026.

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

const jatevoModels = `{"object": "list", "data": [
 {"id": "deepseek-v4.1-flash-1214", "object": "model", "created": 0, "owned_by": "deepseek", "name": "DeepSeek V4.1 Flash 1214 Standard", "context_length": 1048576, "max_output_tokens": 393216, "pricing": {"input_usd_per_million": "0.015", "cached_input_usd_per_million": "0.0003", "output_usd_per_million": "0.06"}, "max_input_tokens": 1048576, "default_output_tokens": 131072, "default_reasoning_effort": "none", "top_provider": {"context_length": 1048576, "max_completion_tokens": 393216}, "supported_reasoning_efforts": ["none"]},
 {"id": "deepseek-v4.1-flash-1214-thinking", "object": "model", "created": 0, "owned_by": "deepseek", "name": "DeepSeek V4.1 Flash 1214 Thinking", "context_length": 1048576, "max_output_tokens": 393216, "pricing": {"input_usd_per_million": "0.015", "cached_input_usd_per_million": "0.0003", "output_usd_per_million": "0.06"}, "max_input_tokens": 1048576}]}`

type jatevoFake struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	paths  []string
}

func newJatevoFake(t *testing.T) *jatevoFake {
	f := &jatevoFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.paths, f.bodies = append(f.paths, r.URL.Path), append(f.bodies, string(b))
		f.mu.Unlock()
		says := func(status int, body string) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
		var m struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		_ = json.Unmarshal(b, &m)
		switch {
		case r.URL.Path == "/v1/models":
			says(200, jatevoModels)
		case r.URL.Path != "/v1/messages":
			says(404, `{"error": {"message": "There's no `+r.URL.Path+` here.", "type": "invalid_request_error", "code": "not_found"}}`)
		case r.Header.Get("Authorization") != "Bearer "+cstFakeA:
			says(401, `{"type": "error", "error": {"type": "authentication_error", "message": "Missing API key. Send it as 'x-api-key: <key>' or 'Authorization: Bearer <key>'."}}`)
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

func (f *jatevoFake) last() (path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.paths[len(f.paths)-1], f.bodies[len(f.bodies)-1]
}

func TestClaudeJatevoCatalog(t *testing.T) {
	c := cstServerOf("https://jatevo.ai/v1") // o endereço que o site mostra também serve
	if c == nil || c.ID != "jatevo" || c.API != "" || c.Context != 1048576 || len(c.balance) != 0 || !c.noToolSearch || c.Privacy == "" {
		t.Fatalf("%+v", c)
	}
	base, catalogBase := "https://jatevo.ai", c.BaseURL
	if u, err := cstCleanURL(base + "/v1"); err != nil || u != catalogBase {
		t.Errorf("%s %v", u, err)
	}
	main, tips := c.Main, c.Suggestions
	f := newJatevoFake(t)
	cstLab(t)
	pickCatalog(t, "jatevo", f.URL, "")
	id, err := cstSave(cstProvider{Name: "Jatevo", Catalog: "jatevo", BaseURL: f.URL + "/v1", cstModels: cstModels{Main: main}}, cstFakeA)
	cstMust(t, err)
	p, _ := cst.provider(id)
	ms, err := rtrFetchModels(context.Background(), p, cstFakeA)
	cstMust(t, err)
	var ids []string
	for _, m := range ms {
		if ids = append(ids, m.ID); m.Context != 1048576 || m.Unfit != "" {
			t.Errorf("%+v", m)
		}
	}
	for _, n := range append([]string{main}, tips...) { // só o que a lista deles traz
		if !slices.Contains(ids, n) {
			t.Errorf("%s não está em %v", n, ids)
		}
	}
	if r := cstProbe(context.Background(), p, cstFakeA, main); !r.OK {
		t.Errorf("%+v", r)
	}
	if r := cstProbe(context.Background(), p, cstFakeB, main); r.OK || r.Code != "recusada" {
		t.Errorf("%+v", r)
	}
}

func TestClaudeJatevoForward(t *testing.T) {
	l, f := newRtrLab(t), newJatevoFake(t)
	pickCatalog(t, "jatevo", f.URL, "")
	id, err := cstSave(cstProvider{Name: "Jatevo", Catalog: "jatevo", BaseURL: f.URL, cstModels: cstModels{Main: "deepseek-v4.1-flash-1214"}}, cstFakeA)
	cstMust(t, err)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes[0] = rtrRoute{Provider: id, Model: "deepseek-v4.1-flash-1214-thinking"}
		return nil
	}))
	body := `{"model":"flash","stream":true,"thinking":{"type":"adaptive"},"tools":[{"name":"A","defer_loading":true}],"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"tool_reference","tool_name":"A"}]}]}]}`
	st, out, _ := l.do("/v1/messages", body)
	path, sent := f.last()
	if st != 200 || out != rtrSSEOK || path != "/v1/messages" || !strings.Contains(sent, `"model":"deepseek-v4.1-flash-1214-thinking"`) || !strings.Contains(sent, `"thinking":{"type":"adaptive"}`) {
		t.Errorf("%d %s\n%s %s", st, out, path, sent)
	}
	if strings.Contains(sent, `"tool_reference"`) || strings.Contains(sent, "defer_loading") {
		t.Errorf("a busca de ferramentas foi: %s", sent)
	}
	// eles não têm a contagem de tokens: o Claude recebe o 404 e o provedor segue na fila
	if st, _, _ := l.do("/v1/messages/count_tokens", `{"model":"flash","messages":[]}`); st != 404 {
		t.Errorf("contagem: %d", st)
	}
	if st, out, _ := l.do("/v1/messages", body); st != 200 || out != rtrSSEOK || l.b.n() != 0 {
		t.Errorf("trocou de provedor: %d %s", st, out)
	}
	l.idle()
	if m := l.mem(); len(m.Rests) != 0 {
		t.Errorf("descansou: %+v", m.Rests)
	}
}
