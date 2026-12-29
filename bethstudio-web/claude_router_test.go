package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// rtrUp: um provedor falso; guarda os pedidos e responde com h (nil = uma resposta curta).
type rtrUp struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
	body [][]byte
	h    http.HandlerFunc
}

func newRtrUp(t *testing.T) *rtrUp {
	u := &rtrUp{}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.mu.Lock()
		u.reqs, u.body = append(u.reqs, r), append(u.body, b)
		h := u.h
		u.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"type":"message","content":[],"usage":{"input_tokens":7,"output_tokens":3}}`)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *rtrUp) set(h http.HandlerFunc) { u.mu.Lock(); u.h = h; u.mu.Unlock() }
func (u *rtrUp) n() int                 { u.mu.Lock(); defer u.mu.Unlock(); return len(u.reqs) }
func (u *rtrUp) last() (*http.Request, []byte) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.reqs[len(u.reqs)-1], u.body[len(u.body)-1]
}

const rtrTestToken = "bsr-token-falso-0001"

type rtrLab struct {
	t    *testing.T
	a, b *rtrUp
	ida  string
	idb  string
	url  string
	dir  string
	side cstSide
	home string
	srv  *rtrServer
}

// newRtrLab: dois provedores falsos com nomes diferentes para o mesmo modelo, e o proxy.
func newRtrLab(t *testing.T) *rtrLab {
	home, side := cstLab(t)
	l := &rtrLab{t: t, a: newRtrUp(t), b: newRtrUp(t), dir: dataDir(), side: side, home: home}
	var err error
	l.ida, err = cstSave(cstProvider{Name: "Alfa", BaseURL: l.a.URL, cstModels: cstModels{Main: "flash-a[1m]", Haiku: "so-a"}}, cstFakeA)
	cstMust(t, err)
	l.idb, err = cstSave(cstProvider{Name: "Beta", BaseURL: l.b.URL, cstModels: cstModels{Main: "vend/flash-b"}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, secrets.set(rtrTokenKey, rtrTestToken))
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.On, c.Port = true, 1
		c.Models = []rtrModel{{ID: "flash", Name: "Flash", Routes: []rtrRoute{{Provider: l.ida, Model: "flash-a[1m]"}, {Provider: l.idb, Model: "vend/flash-b"}}}}
		return nil
	}))
	l.restart()
	return l
}

// restart: outro processo do Router, com os mesmos arquivos.
func (l *rtrLab) restart() {
	l.srv = newRtrServer(l.dir, 1, "x", func(string, ...any) {})
	srv := httptest.NewServer(l.srv.proxy)
	l.t.Cleanup(srv.Close)
	l.url = srv.URL
}

func (l *rtrLab) req(ctx context.Context, path, body string, h ...string) *http.Request {
	l.t.Helper()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, l.url+path, strings.NewReader(body))
	cstMust(l.t, err)
	r.Header.Set("X-Api-Key", rtrTestToken)
	r.Header.Set("Authorization", "Bearer "+rtrTestToken)
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(h); i += 2 {
		r.Header.Set(h[i], h[i+1])
	}
	return r
}

func (l *rtrLab) do(path, body string, h ...string) (int, string, http.Header) {
	l.t.Helper()
	res, err := http.DefaultClient.Do(l.req(context.Background(), path, body, h...))
	cstMust(l.t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func (l *rtrLab) rows(n int) []rtrRow {
	l.t.Helper()
	var out []rtrRow
	for i := 0; i < 200; i++ { // a linha é gravada logo depois da resposta
		out = nil
		for _, f := range rtrStatsFiles(filepath.Join(l.dir, rtrDirName)) {
			b, _ := os.ReadFile(filepath.Join(l.dir, rtrDirName, f))
			for _, x := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
				var r rtrRow
				cstMust(l.t, json.Unmarshal(x, &r))
				out = append(out, r)
			}
		}
		if len(out) >= n {
			return out
		}
		time.Sleep(10 * time.Millisecond)
	}
	l.t.Fatalf("medidas: %d de %d", len(out), n)
	return nil
}

func TestClaudeRouterForwardsAsIs(t *testing.T) {
	l := newRtrLab(t)
	// espaços, ordem, campos desconhecidos e acentos: só o valor de model muda
	body := "{ \"system\":[{\"type\":\"text\",\"text\":\"a  <b> é\"}],\n \"model\" : \"flash\", \"novo_campo\":{\"z\":1.50,\"a\":[ ]},\"messages\":[{\"role\":\"user\",\"content\":\"model\"}]}"
	st, out, _ := l.do("/v1/messages?beta=true", body, "Anthropic-Beta", "x-2026,tool-search-tool-1", "Anthropic-Version", "2023-06-01", "Anthropic-Futuro", "1",
		"X-Claude-Code-Session-Id", "sess-1", "X-Claude-Code-Request-Class", "main", "X-Claude-Code-Prev-Tool-Durations", "Bash=1", "Connection", "X-Meu", "X-Meu", "1", "X-Outro", "2")
	if st != 200 || !strings.Contains(out, `"output_tokens":3`) {
		t.Fatalf("%d %s", st, out)
	}
	r, got := l.a.last()
	if want := strings.Replace(body, `"flash"`, `"flash-a"`, 1); string(got) != want {
		t.Errorf("corpo:\n%s\nesperado:\n%s", got, want)
	}
	if r.URL.String() != "/v1/messages?beta=true" || r.Header.Get("X-Api-Key") != cstFakeA || r.Header.Get("Authorization") != "Bearer "+cstFakeA {
		t.Errorf("destino ou chave: %s %v", r.URL, r.Header)
	}
	for k, want := range map[string]string{"Anthropic-Beta": "x-2026,tool-search-tool-1", "Anthropic-Version": "2023-06-01", "Anthropic-Futuro": "1", "X-Outro": "2", "X-Claude-Code-Session-Id": "sess-1",
		"X-Meu": "", "X-Claude-Code-Request-Class": "", "X-Claude-Code-Prev-Tool-Durations": ""} {
		if r.Header.Get(k) != want {
			t.Errorf("%s = %q, queria %q", k, r.Header.Get(k), want)
		}
	}
	if row := l.rows(1)[0]; row.Provider != l.ida || row.Asked != "flash" || row.Used != "flash-a" || row.Session != "sess-1" || row.Class != "main" || row.In != 7 || row.Out != 3 || row.Why != "" {
		t.Errorf("medida: %+v", row)
	}
}

func TestClaudeRouterStream(t *testing.T) {
	l := newRtrLab(t)
	chunks := []string{
		"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"cache_read_input_tokens\":90,\"output_tokens\":1}}}\n\n",
		"event: ping\ndata: {\"type\": \"ping\"}\n\n", ": comentário\n\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_de", "lta\",\"index\":0}\r\n\r\n",
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\"}\n\n",
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":0,\"output_tokens\":40}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
	}
	ack := make(chan bool)
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Anthropic-Ratelimit-Unified-Status", "ok")
		w.(http.Flusher).Flush()
		for _, c := range chunks {
			<-ack // o anterior já chegou ao cliente: nada fica guardado no caminho
			_, _ = io.WriteString(w, c)
			w.(http.Flusher).Flush()
		}
	})
	res, err := http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", `{"model":"flash","stream":true}`))
	cstMust(t, err)
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Anthropic-Ratelimit-Unified-Status") != "ok" {
		t.Errorf("cabeçalhos: %v", res.Header)
	}
	for _, c := range chunks {
		select {
		case ack <- true:
		case <-time.After(5 * time.Second):
			t.Fatal("o provedor não recebeu o aviso")
		}
		b := make([]byte, len(c))
		if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != c {
			t.Fatalf("pedaço: %q %v", b, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, err := io.ReadAll(res.Body); err != nil || len(b) != 0 {
		t.Errorf("fim: %q %v", b, err)
	}
	row := l.rows(1)[0]
	if !row.Stream || row.Why != "" || row.In != 5 || row.CacheR != 90 || row.Out != 40 || row.First < 50 || row.Gen < 15 || row.Gen >= row.Total {
		t.Errorf("medida: %+v", row)
	}
}

func TestClaudeRouterCancelAndCut(t *testing.T) {
	l := newRtrLab(t)
	gone := make(chan bool, 1)
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			gone <- true
		case <-time.After(5 * time.Second):
			gone <- false
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	res, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", `{"model":"flash","stream":true}`))
	cstMust(t, err)
	_, _ = bufio.NewReader(res.Body).ReadString('\n')
	cancel()
	res.Body.Close()
	if !<-gone {
		t.Error("o cancelamento não chegou ao provedor")
	}
	if row := l.rows(1)[0]; row.Why != rtrWhyCancel {
		t.Errorf("medida: %+v", row)
	}
	// o provedor cai no meio: o cliente vê a queda, e não um fim normal
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	})
	res, err = http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", `{"model":"flash","stream":true}`))
	cstMust(t, err)
	if b, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("a queda virou fim normal: %q", b)
	}
	res.Body.Close()
	if row := l.rows(2)[1]; row.Why != rtrWhyCut {
		t.Errorf("medida: %+v", row)
	}
}

// Sem a troca automática, o erro do provedor chega ao Claude como veio.
func TestClaudeRouterErrors(t *testing.T) {
	l := newRtrLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Auto = rtrAuto{Credit: rtrStop, Limit: rtrRepeat}; return nil }))
	for _, c := range []struct {
		status int
		body   string
		why    string
	}{
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`, "formato"},
		{429, `{"error":{"message":"rate"}}`, "limite"},
		{403, `{"error":{"message":"this content is not allowed"}}`, "recusada"},
		{529, "não é json", "servidor"},
	} {
		n := l.b.n()
		l.a.set(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "17")
			w.Header().Set("X-Should-Retry", "false")
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
		})
		st, out, h := l.do("/v1/messages", `{"model":"flash"}`)
		if st != c.status || out != c.body || h.Get("Retry-After") != "17" || h.Get("X-Should-Retry") != "false" {
			t.Errorf("%d %q %v", st, out, h)
		}
		if l.b.n() != n {
			t.Error("trocou de provedor com a troca desligada")
		}
		rows := l.rows(1)
		if row := rows[len(rows)-1]; row.Why != c.why && len(l.rows(len(rows))) > 0 {
			time.Sleep(50 * time.Millisecond)
			if rows = l.rows(1); rows[len(rows)-1].Why != c.why {
				t.Errorf("%d: motivo %q, queria %q", c.status, rows[len(rows)-1].Why, c.why)
			}
		}
	}
	// erro dentro do SSE, com status 200
	for body, want := range map[string]int{`{"type":"error","error":{"type":"overloaded_error"}}`: 500, `{"type":"error","error":{"type":"rate_limit_error"}}`: 429,
		`{"type":"error","error":{"type":"api_error","message":"insufficient balance"}}`: 402} {
		if st := rtrStreamStatus([]byte(body)); st != want {
			t.Errorf("%s: %d", body, st)
		}
	}
	// redirecionamento: nem a chave nem o token vão para outro endereço
	l.a.set(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, l.b.URL+"/v1/messages", 307) })
	n := l.b.n()
	if st, out, h := l.do("/v1/messages", `{"model":"flash"}`); st != 502 || h.Get("Location") != "" || !strings.Contains(out, "Alfa") {
		t.Errorf("%d %s", st, out)
	}
	if l.b.n() != n {
		t.Error("seguiu o redirecionamento")
	}
	l.a.Close()
	if st, out, _ := l.do("/v1/messages", `{"model":"flash"}`); st != 502 || !strings.Contains(out, `"type":"api_error"`) || strings.Contains(out, "127.0.0.1") {
		t.Errorf("provedor fora do ar: %d %s", st, out)
	}
}

func TestClaudeRouterToken(t *testing.T) {
	l := newRtrLab(t)
	for _, h := range [][2]string{{"", ""}, {"X-Api-Key", "errado"}, {"Authorization", "Bearer errado"}, {"Authorization", rtrTestToken}, {"X-Api-Key", cstFakeA}} {
		for _, p := range []string{"/v1/messages", "/v1/models", "/beth/status", "/beth/encerrar", "/"} {
			for _, m := range []string{"GET", "POST", "HEAD"} {
				r, _ := http.NewRequest(m, l.url+p, strings.NewReader(`{"model":"flash"}`))
				if h[0] != "" {
					r.Header.Set(h[0], h[1])
				}
				res, err := http.DefaultClient.Do(r)
				cstMust(t, err)
				res.Body.Close()
				if res.StatusCode != 401 {
					t.Errorf("%s %s com %q: %d", m, p, h, res.StatusCode)
				}
			}
		}
	}
	if l.a.n()+l.b.n() != 0 {
		t.Error("um pedido sem token chegou ao provedor")
	}
	for _, h := range [][2]string{{"X-Api-Key", rtrTestToken}, {"Authorization", "Bearer " + rtrTestToken}} {
		r, _ := http.NewRequest("GET", l.url+"/v1/models", nil)
		r.Header.Set(h[0], h[1])
		res, err := http.DefaultClient.Do(r)
		cstMust(t, err)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Errorf("token certo em %s: %d", h[0], res.StatusCode)
		}
	}
	if rtrTokenOK(httptest.NewRequest("GET", "/", nil), "") {
		t.Error("sem token configurado, aceitou")
	}
}

func TestClaudeRouterChoice(t *testing.T) {
	l := newRtrLab(t)
	ask := func(model string) (int, string) {
		st, out, _ := l.do("/v1/messages", `{"model":"`+model+`"}`)
		return st, out
	}
	// nome solto: quem tem exatamente esse modelo, digitado ou publicado
	if st, _ := ask("so-a"); st != 200 || l.a.n() != 1 {
		t.Errorf("so-a: %d", st)
	}
	rtrNoteList(l.idb, []rtrListed{{ID: "so-b-publicado"}}, nil, time.Now())
	if st, _ := ask("so-b-publicado"); st != 200 || l.b.n() != 1 {
		t.Errorf("publicado: %d", st)
	}
	if st, out := ask("nao-existe"); st != 404 || !strings.Contains(out, "nao-existe") || l.a.n()+l.b.n() != 2 {
		t.Errorf("sem dono: %d %s", st, out)
	}
	// a troca manual vale no pedido seguinte, e o [1m] não chega ao provedor
	for i := 0; i < 6; i++ {
		want, wantModel := l.a, `{"model":"flash-a"}`
		if i%2 == 1 {
			want, wantModel = l.b, `{"model":"vend/flash-b"}`
		}
		n := want.n()
		if st, _ := ask("flash"); st != 200 || want.n() != n+1 {
			t.Fatalf("pedido %d não foi para a prioridade nova", i)
		}
		if _, b := want.last(); string(b) != wantModel {
			t.Errorf("modelo: %s", b)
		}
		cstMust(t, rtrChange(func(c *rtrCfg) error {
			r := c.Models[0].Routes
			r[0], r[1] = r[1], r[0]
			return nil
		}))
	}
	// desligado no modelo, e provedor sem chave
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes[0].Off = true; return nil }))
	n := l.b.n()
	if st, _ := ask("flash[1m]"); st != 200 || l.b.n() != n+1 {
		t.Error("usou um provedor desligado")
	}
	cstMust(t, secrets.set(cstVaultKey(l.idb), ""))
	if st, out := ask("flash"); st != 400 || !strings.Contains(out, "com chave") {
		t.Errorf("sem ninguém: %d %s", st, out)
	}
	for _, bad := range []string{``, `[]`, `{"model":3}`, `{"model":"flash","model":"so-a"}`, `{"messages":[]}`, `{"model":"flash"} x`} {
		if st, _, _ := l.do("/v1/messages", bad); st != 400 {
			t.Errorf("aceitou %q: %d", bad, st)
		}
	}
	// arquivo ilegível: vale o último bom
	cstMust(t, os.WriteFile(rtrPath(), []byte("{"), 0o600))
	if st, _ := ask("so-a"); st != 200 {
		t.Errorf("configuração ilegível: %d", st)
	}
}

func TestClaudeRouterModelsAndCount(t *testing.T) {
	l := newRtrLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models = append(c.Models, rtrModel{ID: "oculto", Name: "Oculto", Hidden: true, Routes: []rtrRoute{{Provider: l.ida, Model: "oculto"}}})
		return nil
	}))
	get := func(p string) (int, string) {
		r, _ := http.NewRequest("GET", l.url+p, nil)
		r.Header.Set("X-Api-Key", rtrTestToken)
		res, err := http.DefaultClient.Do(r)
		cstMust(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if st, b := get("/v1/models?limit=1000"); st != 200 || !strings.Contains(b, `"display_name":"Flash"`) || !strings.Contains(b, "Atendido por Alfa e Beta") || strings.Contains(b, "oculto") {
		t.Errorf("%d %s", st, b)
	}
	if st, _ := get("/v1/models/flash"); st != 200 {
		t.Error(st)
	}
	if st, _ := get("/v1/models/nada"); st != 404 {
		t.Error(st)
	}
	l.a.set(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"input_tokens":12}`) })
	if st, b, _ := l.do("/v1/messages/count_tokens?beta=true", `{"model":"flash"}`); st != 200 || b != `{"input_tokens":12}` {
		t.Errorf("%d %s", st, b)
	}
	if r, _ := l.a.last(); r.URL.String() != "/v1/messages/count_tokens?beta=true" {
		t.Error(r.URL)
	}
	if l.rows(1)[0].Kind != "count" || len(rtrBoardOf(filepath.Join(l.dir, rtrDirName), time.Now(), 1).Models) != 0 {
		t.Error("a contagem de tokens entrou nas requisições")
	}
}

func TestClaudeRouterServerQuirks(t *testing.T) {
	l := newRtrLab(t)
	cstCatalog = append(cstCatalog, cstCatalogItem{ID: "falso", BaseURL: l.a.URL, noToolSearch: true, header: "x-falso-midia: false"})
	defer func() { cstCatalog = cstCatalog[:len(cstCatalog)-1] }()
	body := `{"model":"flash","tools":[{"name":"A","defer_loading":true,"input_schema":{"b":1,"a":2}},{"name":"B"}],"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"x","signature":"abc=="}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"tool_reference","tool_name":"A"}]}]},{"role":"user","content":"tool_reference"}]}`
	if st, _, _ := l.do("/v1/messages", body, "Anthropic-Beta", "a-1,advanced-tool-use-2025-11-20,b-2"); st != 200 {
		t.Fatal(st)
	}
	r, got := l.a.last()
	want := `{"model":"flash-a","tools":[{"name":"A","input_schema":{"b":1,"a":2}},{"name":"B"}],"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"x","signature":"abc=="}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"Tool loaded: A"}]}]},{"role":"user","content":"tool_reference"}]}`
	if string(got) != want || r.Header.Get("Anthropic-Beta") != "a-1,b-2" || r.Header.Get("X-Falso-Midia") != "false" {
		t.Errorf("%s\n%v", got, r.Header)
	}
	// a mesma conversa, no outro servidor, vai como o Claude mandou
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes = c.Models[0].Routes[1:]; return nil }))
	l.do("/v1/messages", body, "Anthropic-Beta", "a-1,advanced-tool-use-2025-11-20")
	r, got = l.b.last()
	if string(got) != strings.Replace(body, `"flash"`, `"vend/flash-b"`, 1) || r.Header.Get("Anthropic-Beta") != "a-1,advanced-tool-use-2025-11-20" || r.Header.Get("X-Falso-Midia") != "" {
		t.Errorf("%s\n%v", got, r.Header)
	}
}

func TestClaudeRouterNoSecretsAnywhere(t *testing.T) {
	l := newRtrLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Port = 1; return nil }))
	const talk = "TEXTO-DA-CONVERSA"
	status := 401
	echo := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Eco", r.Header.Get("X-Api-Key"))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid key `+r.Header.Get("X-Api-Key")+`"},"request":"`+talk+`"}`)
	}
	l.a.set(echo)
	l.b.set(echo)
	var all strings.Builder
	st, out, h := l.do("/v1/messages", `{"model":"flash","messages":[{"role":"user","content":"`+talk+`"}]}`, "X-Claude-Code-Session-Id", "s1")
	if st != 400 || !strings.Contains(out, "recusou a chave") {
		t.Errorf("%d %s", st, out)
	}
	fmt.Fprint(&all, out, h)
	status = 418 // um erro que passa como veio, sem a chave
	_, out, h = l.do("/v1/messages", `{"model":"flash"}`)
	if !strings.Contains(out, "(chave)") || strings.Contains(out, cstFakeA) || strings.Contains(out, cstFakeB) {
		t.Error(out)
	}
	fmt.Fprint(&all, h)
	if b, _ := os.ReadFile(rtrMemPath(l.dir)); !strings.Contains(string(b), "recusada") {
		t.Errorf("memória: %s", b)
	}
	_, out, h = l.do("/v1/messages", `{"model":"`+talk+` com espaço"}`)
	l.rows(4)
	v, err := rtrState(context.Background())
	cstMust(t, err)
	b, _ := json.Marshal(v)
	all.Write(b)
	cstMust(t, filepath.Walk(l.dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() && !strings.HasPrefix(i.Name(), secretsFile) {
			b, _ := os.ReadFile(p)
			all.Write(b)
		}
		return err
	}))
	for _, s := range []string{cstFakeA, cstFakeB, rtrTestToken, talk} {
		if strings.Contains(all.String(), s) {
			t.Errorf("vazou %q", s)
		}
	}
}

func TestClaudeRouterLists(t *testing.T) {
	l := newRtrLab(t)
	page := 0
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("X-Api-Key") != cstFakeA {
			w.WriteHeader(404)
			return
		}
		page++
		if r.URL.RawQuery == "" {
			_, _ = io.WriteString(w, `{"data":[{"id":"m1"}],"has_more":true}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"m1","context_length":200000,"display_name":"M um"},{"id":"m2"},{"id":"nome ruim"},{"id":"m2"}]}`)
	})
	l.b.set(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	rtrCollect(context.Background(), false)
	ls := rtrLoadLists()
	if a := ls[l.ida]; len(a.Models) != 2 || a.Models[0].Context != 200000 || a.At == 0 || a.Err != "" {
		t.Errorf("%+v", a)
	}
	if b := ls[l.idb]; b.Err == "" || b.At != 0 {
		t.Errorf("%+v", b)
	}
	n := l.a.n()
	rtrCollect(context.Background(), false) // no prazo: não pergunta de novo
	if l.a.n() != n {
		t.Error("leu de novo antes do prazo")
	}
	l.a.set(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	rtrCollect(context.Background(), true)
	if a := rtrLoadLists()[l.ida]; len(a.Models) != 2 || a.Err == "" || a.At == 0 {
		t.Errorf("a falha apagou a lista: %+v", a)
	}
	if u := rtrListURLs("https://x.example/inference/go/anthropic"); len(u) != 2 || u[1] != "https://x.example/inference/go/v1/models" {
		t.Error(u)
	}
	for _, bad := range []string{`{}`, `x`, `{"data":[]}`} {
		if _, _, err := rtrParseList([]byte(bad)); err == nil {
			t.Errorf("aceitou %s", bad)
		}
	}
}

func TestClaudeRouterNamesAndSuggestions(t *testing.T) {
	same := func(a, b string) bool {
		x, f := rtrKeyOf(a)
		y, g := rtrKeyOf(b)
		return x == y && f == g
	}
	for _, p := range [][2]string{{"deepseek-v4.1-flash-1214", "vend/DeepSeek_v4-1-flash"}, {"glm-5.4-uncensored", "glm-5.4-unrestricted[1m]"}, {"claude-haiku-4-5-20251001", "claude-haiku-4.5"}} {
		if !same(p[0], p[1]) {
			t.Errorf("deviam ser sugeridos: %v", p)
		}
	}
	for _, p := range [][2]string{{"glm-5.4", "glm-5.4-uncensored"}, {"glm-5.4", "glm-5.3"}, {"kimi-k3", "kimi-k3.1-pro"}, {"deepseek-v4.1-flash", "deepseek-v4.1-pro"}} {
		if same(p[0], p[1]) {
			t.Errorf("não são o mesmo: %v", p)
		}
	}
	if n := rtrLabel("vend/deepseek-v4.1-flash-1214-uncensored[1m]"); n != "DeepSeek V4.1 Flash 1214 sem censura" {
		t.Error(n)
	}
	a := cstProvider{ID: "p000000000001", Name: "A", cstModels: cstModels{Main: "glm-5.4", Haiku: "x-uncensored"}}
	b := cstProvider{ID: "p000000000002", Name: "B", cstModels: cstModels{Main: "glm-5.4", Haiku: "x"}}
	s := &rtrSnap{provs: []cstProvider{a, b}, lists: rtrLists{b.ID: {Models: []rtrListed{{ID: "glm-5.4-1214"}, {ID: "x-unrestricted"}}}}, keys: map[string]string{a.ID: "x", b.ID: "x"}}
	rtrSeed(&s.cfg, s.provs, []string{b.ID})
	if len(s.cfg.Models) != 3 || s.cfg.Models[0].Routes[0].Provider != b.ID {
		t.Fatalf("%+v", s.cfg.Models)
	}
	for _, m := range s.cfg.Models {
		if len(m.Routes) != 1 {
			t.Errorf("juntou sozinho: %+v", m)
		}
	}
	got := fmt.Sprint(s.suggestions())
	if want := "[{glm-5.4 p000000000001 glm-5.4} {x-uncensored p000000000002 x-unrestricted}]"; got != want {
		t.Errorf("%s", got)
	}
	s.cfg.Ignored = []string{s.suggestions()[0].key()}
	if len(s.suggestions()) != 1 {
		t.Error("a recusada voltou")
	}
	// dois provedores com nomes diferentes para o mesmo modelo: uma pergunta só, e um só no /model
	j := &rtrSnap{provs: []cstProvider{{ID: a.ID, Name: "A", cstModels: cstModels{Main: "flash-v2"}}, {ID: b.ID, Name: "B", cstModels: cstModels{Main: "vend/flash-v2"}}}, keys: s.keys}
	rtrSeed(&j.cfg, j.provs, nil)
	j.cfg.Sides = map[string]*rtrSide{"x": {cstModels: cstModels{Main: "vend/flash-v2"}}}
	if len(j.cfg.Models) != 2 || len(j.suggestions()) != 1 {
		t.Fatalf("%+v %+v", j.cfg.Models, j.suggestions())
	}
	// nada sobre provedor sem chave nem sobre modelo fora do /model
	j.keys = map[string]string{a.ID: "x"}
	if n := len(j.suggestions()); n != 0 {
		t.Errorf("%d sugestões de um provedor sem chave", n)
	}
	j.keys = s.keys
	for i := range j.cfg.Models {
		j.cfg.Models[i].Hidden = true
	}
	if n := len(j.suggestions()); n != 0 {
		t.Errorf("%d sugestões de um modelo escondido", n)
	}
	for i := range j.cfg.Models {
		j.cfg.Models[i].Hidden = false
	}
	j.cfg.Auto = rtrAuto{Nobody: rtrOther, Other: "vend/flash-v2"}
	cstMust(t, rtrJoin(&j.cfg, j.suggestions()[0]))
	if j.cfg.Auto.Other != "flash-v2" {
		t.Error("a opção ficou apontando para o modelo que saiu")
	}
	if len(j.cfg.Models) != 1 || len(j.cfg.Models[0].Routes) != 2 || j.cfg.Sides["x"].Main != "flash-v2" || len(j.suggestions()) != 0 {
		t.Errorf("%+v", j.cfg)
	}
	n := len(s.cfg.Models)
	s.cfg.Models = s.cfg.Models[1:]
	if rtrSeed(&s.cfg, s.provs, nil); len(s.cfg.Models) != n-1 {
		t.Error("um modelo apagado voltou")
	}
}

// rtrBoardOf: o painel de uma pasta, sem filtros nem configuração.
func rtrBoardOf(dir string, now time.Time, days int) *rtrBoard {
	return new(rtrStore).board(dir, now, days, "", "", &rtrCfg{})
}

func TestClaudeRouterStats(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	s := &rtrStats{dir: dir}
	for i, day := range []int{-40, -31, -6, -3, 0} {
		cstMust(t, os.WriteFile(filepath.Join(dir, "medidas-"+now.AddDate(0, 0, day).Format("2006-01-02")+".00.jsonl"), []byte(fmt.Sprintf(`{"at":%d,"provider":"p","asked":"m","kind":"messages","why":"limite"}`+"\n", i)), 0o600))
	}
	add := func(why string, first, gen, out int64) {
		s.add(rtrRow{At: now.UnixMilli(), Provider: "p", Asked: "m", Kind: "messages", Stream: true, Why: why, First: first, Gen: gen, Out: out})
	}
	add("", 100, 1000, 50)
	add("", 300, 1000, 150)
	add("", 200, 10, 3) // curta: entra na primeira resposta, não no tok/s
	add(rtrWhyCancel, 0, 0, 0)
	add("sem_credito", 0, 0, 0)
	if n := len(rtrStatsFiles(dir)); n != 4 { // o de 40 dias saiu
		t.Errorf("%d arquivos", n)
	}
	p := rtrBoardOf(dir, now, 1).Models[0].Providers[0]
	if p.Requests != 5 || p.Failures != 2 || p.First.V != 200 || p.First.N != 3 || p.Tps.V != 100 || p.Tps.N != 2 || p.Why["sem_credito"] != 1 || p.Cancelled != 1 {
		t.Errorf("%+v", p)
	}
	if p := rtrBoardOf(dir, now, 7).Models[0].Providers[0]; p.Requests != 7 {
		t.Errorf("%+v", p)
	}
	big := filepath.Join(dir, "medidas-"+now.Format("2006-01-02")+".00.jsonl")
	cstMust(t, os.Truncate(big, rtrStatsFile+1))
	old := filepath.Join(dir, "medidas-"+now.AddDate(0, 0, -3).Format("2006-01-02")+".00.jsonl")
	cstMust(t, os.Truncate(old, rtrStatsTotal))
	add("", 1, 1, 1)
	if _, err := os.Stat(old); err == nil {
		t.Error("passou do tamanho e não apagou o antigo")
	}
	if _, err := os.Stat(strings.Replace(big, ".00.", ".01.", 1)); err != nil {
		t.Error("não abriu outro arquivo")
	}
}

// rtrFakeProcess: o processo do Router dentro do teste, com a marca do "programa" no disco.
func rtrFakeProcess(t *testing.T) (tool string, starts *int) {
	if !rtrSupported {
		t.Skip("o Router não existe neste sistema")
	}
	tool = filepath.Join(t.TempDir(), "tool.exe")
	cstMust(t, os.WriteFile(tool, []byte("v1"), 0o600))
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	oldSpawn, oldTool, oldIP, oldFW, oldReach, oldKeep, oldPort := rtrSpawn, ponteToolPath, rtrWSLIP, rtrFirewallOK, rtrReach, rtrKeep, rtrPort
	rtrPort = 18990
	starts = new(int)
	ponteToolPath = func() string { return tool }
	rtrKeep = &rtrKeeper{lim: newRestartLimiter(3, 10*time.Minute)}
	rtrFirewallOK = func(int) bool { return false }
	dir := dataDir()
	rtrSpawn = func(string) error {
		*starts++
		mark := rtrExeMark(ponteToolPath())
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := newRtrLoader(dir).get()
			if ln, err := rtrListen(ctx, s.cfg.Port, s.token, mark); err == nil && ln != nil {
				newRtrServer(dir, s.cfg.Port, mark, func(string, ...any) {}).run(ctx, ln)
			}
		}()
		return nil
	}
	t.Cleanup(func() {
		cancel()
		wg.Wait()
		rtrSpawn, ponteToolPath, rtrWSLIP, rtrFirewallOK, rtrReach, rtrKeep, rtrPort = oldSpawn, oldTool, oldIP, oldFW, oldReach, oldKeep, oldPort
	})
	return tool, starts
}

func TestClaudeRouterOnOff(t *testing.T) {
	home, side := cstLab(t)
	_, starts := rtrFakeProcess(t)
	up := newRtrUp(t)
	ctx := context.Background()
	file := filepath.Join(home, ".claude-silk", "settings.json")
	orig := `{"apiKeyHelper":"echo ` + cstFakeA + `","env":{"ANTHROPIC_BASE_URL":"` + up.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a[1m]","ENABLE_TOOL_SEARCH":"auto","MINHA":"1"},"model":"sonnet","permissions":{"allow":["Read"]}}`
	cstWrite(t, file, orig)
	side = cstSides(ctx)[0] // agora com a pasta
	std := filepath.Join(home, ".claude", "settings.json")
	cstWrite(t, std, `{"meu":1}`)
	read := func() cstCfg {
		b, _ := os.ReadFile(file)
		c, err := cstReadCfg(b)
		cstMust(t, err)
		return c
	}
	before := read()
	if _, err := rtrState(ctx); err != nil || *starts != 0 {
		t.Fatal("desligado não pode rodar nada")
	}
	if m, _ := filepath.Glob(filepath.Join(dataDir(), "claude-studio-*")); len(m) != 0 {
		t.Fatalf("desligado criou %v", m)
	}

	// o proxy não sobe: nada muda
	spawn := rtrSpawn
	rtrSpawn = func(string) error { return errors.New("não deu") }
	if err := rtrTurnOn(ctx); err == nil {
		t.Fatal("ligou sem o proxy")
	}
	if b, _ := os.ReadFile(file); string(b) != orig {
		t.Fatalf("mudou o perfil sem o proxy: %s", b)
	}
	if c, _ := rtrLoad(); c.On {
		t.Error("ficou ligado")
	}
	rtrSpawn = spawn

	// a chave está num comando que o Studio não consegue rodar: não liga
	noKey := strings.NewReplacer("echo "+cstFakeA, "echo %NAO_EXISTE_AQUI%", "modelo-a", "modelo-k").Replace(orig)
	cstWrite(t, file, noKey)
	if err := rtrTurnOn(ctx); err == nil || !strings.Contains(err.Error(), "chave") {
		t.Fatalf("ligou sem a chave do provedor: %v", err)
	}
	if b, _ := os.ReadFile(file); string(b) != noKey {
		t.Fatalf("mudou o perfil: %s", b)
	}
	d0, _ := cst.load()
	cstMust(t, cstRemove(ctx, d0.Providers[1].ID, nil))
	cstWrite(t, file, orig)

	cstMust(t, rtrTurnOn(ctx))
	c, _ := rtrLoad()
	on := read()
	raw, _ := os.ReadFile(file)
	if on.BaseURL != rtrBase(c.Port) || !on.router() || on.Main != "modelo-a" || on.Search != "auto" || !strings.Contains(string(raw), `"MINHA": "1"`) ||
		!strings.Contains(string(raw), "Atendido por") || !strings.Contains(string(raw), `"model": "sonnet"`) || strings.Contains(string(raw), cstFakeA) {
		t.Fatalf("perfil: %s", raw)
	}
	token, _ := secrets.get(rtrTokenKey, nil)
	if token == "" || strings.Contains(string(raw), token) {
		t.Error("o token está no perfil")
	}
	var out, errOut bytes.Buffer
	if cstKeyMain([]string{rtrID, "r1"}, &out, &errOut) != 0 || strings.TrimSpace(out.String()) != token {
		t.Errorf("apiKeyHelper: %q %q", out.String(), errOut.String())
	}
	// o pedido do Claude chega ao provedor com a chave que o perfil tinha
	r, _ := http.NewRequest("POST", on.BaseURL+"/v1/messages", strings.NewReader(`{"model":"modelo-a"}`))
	r.Header.Set("X-Api-Key", token)
	res, err := rtrLocal.Do(r)
	cstMust(t, err)
	res.Body.Close()
	if q, _ := up.last(); res.StatusCode != 200 || q.Header.Get("X-Api-Key") != cstFakeA {
		t.Error("não chegou com a chave certa")
	}
	// com o Router ligado o provedor não é trocado por fora, e ele não vira um provedor
	d, _ := cst.load()
	if len(d.Providers) != 1 {
		t.Fatalf("%+v", d.Providers)
	}
	if err := cstUse(ctx, d.Providers[0].ID, side, false); err == nil {
		t.Error("trocou direto com o Router ligado")
	}
	if err := cstRemove(ctx, d.Providers[0].ID, []cstSide{side}); err == nil {
		t.Error("apagou o provedor para onde o perfil volta")
	}
	// sincronizar de novo não regrava; a escolha do /model fica
	st0, _ := os.Stat(file)
	rtrSyncSides(ctx)
	if st1, _ := os.Stat(file); !st0.ModTime().Equal(st1.ModTime()) {
		t.Error("regravou sem mudança")
	}
	cstMust(t, os.WriteFile(file, bytes.Replace(raw, []byte(`"model": "sonnet"`), []byte(`"model": "modelo-a"`), 1), 0o600))
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Name = "Nome novo"; return nil }))
	rtrSyncSides(ctx)
	if raw, _ = os.ReadFile(file); !strings.Contains(string(raw), "Nome novo") || !strings.Contains(string(raw), `"model": "modelo-a"`) {
		t.Errorf("lista do /model: %s", raw)
	}
	// opção da pessoa mudada com o Router ligado
	yes := true
	cstMust(t, cstSaveOptions(ctx, side, &yes, nil))

	// desligar, com o proxy morto: devolve o modo direto
	rtrSpawn = func(string) error { return errors.New("não deu") }
	cstMust(t, rtrTurnOff(ctx))
	off := read()
	if off.BaseURL != before.BaseURL || off.Helper != before.Helper || off.cstModels != before.cstModels || off.Search != "auto" || off.Pinned != "" || off.router() || len(off.Picker) != 0 {
		t.Errorf("não voltou: %+v", off)
	}
	raw, _ = os.ReadFile(file)
	if !strings.Contains(string(raw), envNoMouse) || !strings.Contains(string(raw), `"`+envHints+`": ""`) {
		t.Errorf("%s", raw)
	}
	if b, _ := os.ReadFile(std); string(b) != `{"meu":1}` {
		t.Error("mexeu no ~/.claude")
	}
	if prev, _ := side.fs.read(".claude-silk/" + cstPrevFile); len(prev) != 0 {
		t.Error("o Router mexeu no Voltar ao anterior")
	}
	if k := rtrCopiedKey(d.Providers[0].ID); k != "" {
		t.Error("a cópia da chave ficou no cofre")
	}
	for i := 0; i < 100; i++ { // o proxy sai sozinho
		if _, err := rtrStatus(ctx, c.Port, token); errors.Is(err, errRtrDown) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("o proxy continuou rodando")
}

func TestClaudeRouterRestartAndUpdate(t *testing.T) {
	l := newRtrLab(t)
	tool, starts := rtrFakeProcess(t)
	ctx := context.Background()
	port, err := rtrFreePort()
	cstMust(t, err)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Port = port; return nil }))
	cstMust(t, rtrKeep.ensure(ctx))
	cstMust(t, rtrKeep.ensure(ctx)) // o Studio reiniciou: o mesmo processo serve
	if *starts != 1 {
		t.Fatalf("%d processos", *starts)
	}
	// um pedido em andamento atravessa a troca de versão
	go1, go2 := make(chan bool), make(chan bool)
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"ping\"}\n\n")
		w.(http.Flusher).Flush()
		go1 <- true
		<-go2
		_, _ = io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	})
	l.url = rtrBase(port)
	res, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", `{"model":"flash"}`))
	cstMust(t, err)
	defer res.Body.Close()
	<-go1
	cstMust(t, os.WriteFile(tool, []byte("versão 2"), 0o600))
	cstMust(t, rtrKeep.ensure(ctx))
	if i, err := rtrStatus(ctx, port, rtrTestToken); err != nil || i.Exe != rtrExeMark(tool) || i.Active != 0 || *starts != 2 {
		t.Errorf("a versão nova não assumiu: %+v %v", i, err)
	}
	l.a.set(nil)
	if st, _, _ := l.do("/v1/messages", `{"model":"so-a"}`); st != 200 {
		t.Errorf("a versão nova não atendeu: %d", st)
	}
	close(go2)
	if b, err := io.ReadAll(res.Body); err != nil || !strings.HasSuffix(string(b), "message_stop\"}\n\n") {
		t.Errorf("o pedido em andamento foi cortado: %q %v", b, err)
	}
	// sem laço de reabertura: no máximo 3 inícios em 10 minutos
	rtrSpawn = func(string) error { *starts++; return errors.New("quebrado") }
	cstMust(t, os.WriteFile(tool, []byte("versão três"), 0o600))
	for i := 0; i < 6; i++ {
		_ = rtrKeep.ensure(ctx)
	}
	if *starts != 3 {
		t.Errorf("%d inícios", *starts)
	}
}

func TestClaudeRouterForeignPort(t *testing.T) {
	cstLab(t)
	_, starts := rtrFakeProcess(t)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	port := other.Listener.Addr().(*net.TCPAddr).Port
	cstMust(t, secrets.set(rtrTokenKey, rtrTestToken))
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.On, c.Port = true, port; return nil }))
	if err := rtrKeep.ensure(context.Background()); !errors.Is(err, errRtrForeign) || *starts != 0 {
		t.Errorf("%v, %d inícios", err, *starts)
	}
}

func TestClaudeRouterWSLSide(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("só no Windows")
	}
	home, side := cstLab(t)
	rtrFakeProcess(t)
	up := newRtrUp(t)
	ctx := context.Background()
	wslHome := t.TempDir()
	fs := cstLocalFS{wslHome}
	running, reach := true, true
	win := cstSides
	cstSides = func(ctx context.Context) []cstSide {
		w := cstFill(cstSide{ID: "wsl:Falsa", Kind: "wsl", Distro: "Falsa", Label: "WSL Falsa", Running: running, Home: "/home/x", fs: fs})
		return append(win(ctx), w)
	}
	rtrWSLIP = func() string { return "127.0.0.2" }
	rtrReach = func(context.Context, string, string, string) bool { return reach }
	conf := `{"apiKeyHelper":"echo ` + cstFakeA + `","env":{"ANTHROPIC_BASE_URL":"` + up.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a"}}`
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), conf)
	wf := filepath.Join(wslHome, ".claude-silk", "settings.json")
	cstWrite(t, wf, conf)
	cfg := func() cstCfg { b, _ := os.ReadFile(wf); c, _ := cstReadCfg(b); return c }
	cstMust(t, rtrTurnOn(ctx))
	_ = side
	// sem a regra do firewall, o WSL fica no modo direto e a tela diz por quê
	v, err := rtrState(ctx)
	cstMust(t, err)
	if len(v.Sides) != 2 || !v.Sides[0].On || v.Sides[1].On || v.Sides[1].Code != "firewall" || cfg().router() {
		t.Fatalf("%+v", v.Sides)
	}
	rtrFirewallOK = func(int) bool { return true }
	cstMust(t, rtrOpenFirewall(ctx))
	rtrSyncSides(ctx)
	port := v.Port
	if c := cfg(); c.BaseURL != fmt.Sprintf("http://127.0.0.2:%d", port) || !strings.HasPrefix(c.Helper, "cat '/home/x/.claude-silk/beth-studio/router.key'") {
		t.Fatalf("%+v", c)
	}
	key, _ := os.ReadFile(filepath.Join(wslHome, ".claude-silk", "beth-studio", "router.key"))
	r, _ := http.NewRequest("GET", cfg().BaseURL+"/v1/models", nil)
	r.Header.Set("X-Api-Key", strings.TrimSpace(string(key)))
	res, err := rtrLocal.Do(r)
	cstMust(t, err)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Error(res.StatusCode)
	}
	// o IP da placa do WSL mudou
	rtrWSLIP = func() string { return "127.0.0.3" }
	rtrSyncSides(ctx)
	if !strings.Contains(cfg().BaseURL, "127.0.0.3") {
		t.Error(cfg().BaseURL)
	}
	// desligado agora: volta ao modo direto quando for ligado
	running = false
	cstMust(t, rtrTurnOff(ctx))
	if !cfg().router() {
		t.Error("mexeu num WSL desligado")
	}
	running = true
	rtrSyncSides(ctx)
	if c := cfg(); c.router() || c.BaseURL != up.URL {
		t.Errorf("%+v", c)
	}
	if c, _ := rtrLoad(); c.applied() {
		t.Error("ainda marcado")
	}
	if b, _ := os.ReadFile(filepath.Join(wslHome, ".claude-silk", "beth-studio", "router.key")); len(b) != 0 {
		t.Error("o token ficou no WSL")
	}
}

func TestClaudeRouterAPI(t *testing.T) {
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	a, b := newRtrUp(t), newRtrUp(t)
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), `{}`)
	ida, err := cstSave(cstProvider{Name: "Alfa", BaseURL: a.URL, cstModels: cstModels{Main: "glm-5.4", Haiku: "mini"}}, cstFakeA)
	cstMust(t, err)
	idb, err := cstSave(cstProvider{Name: "Beta", BaseURL: b.URL, cstModels: cstModels{Main: "glm-5.4"}}, cstFakeB)
	cstMust(t, err)
	s := &server{hub: newHub(false)}
	call := func(path, body string) (int, rtrView, string) {
		m := "POST"
		if body == "" {
			m = "GET"
		}
		r := httptest.NewRequest(m, "/api/claude-studio/router"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, r, "")
		var v rtrView
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v, w.Body.String()
	}
	if st, v, _ := call("", ""); st != 200 || v.On || !v.Supported {
		t.Fatalf("%d %+v", st, v)
	}
	if st, _, _ := call("/order", `{}`); st != 400 {
		t.Error("aceitou mudança com o Router desligado")
	}
	st, v, raw := call("/on", `{}`)
	if st != 200 || !v.On || !v.Running || len(v.Models) != 2 || v.Models[0].Now != ida || len(v.Suggestions) != 1 || v.Suggestions[0].Provider != idb || v.Sides[0].Main != "glm-5.4" {
		t.Fatalf("%d %s", st, raw)
	}
	m := v.Models[0].rtrModel
	m.Routes = []rtrRoute{{Provider: idb, Model: "glm-5.4"}, m.Routes[0]}
	j, _ := json.Marshal(map[string]any{"model": m})
	if st, v, raw = call("/model", string(j)); st != 200 || v.Models[0].Now != idb || len(v.Suggestions) != 0 {
		t.Fatalf("%d %s", st, raw)
	}
	if st, v, raw = call("/model", `{"new":true,"model":{"name":"Outro","routes":[{"provider":"`+ida+`","model":"outro-x"}]}}`); st != 200 || len(v.Models) != 3 || v.Models[2].ID != "outro-x" {
		t.Fatalf("%d %s", st, raw)
	}
	if st, v, raw = call("/start", `{"side":"`+v.Sides[0].ID+`","main":"outro-x","fast":"mini"}`); st != 200 || v.Sides[0].Main != "outro-x" || v.Sides[0].Fast != "mini" {
		t.Fatalf("%d %s", st, raw)
	}
	cfg, _ := cstReadCfg(func() []byte { b, _ := os.ReadFile(filepath.Join(home, ".claude-silk", "settings.json")); return b }())
	if cfg.Main != "outro-x" || cfg.Opus != "outro-x" || cfg.Haiku != "mini" {
		t.Errorf("%+v", cfg.cstModels)
	}
	if st, v, raw = call("/order", `{"ids":["mini","outro-x","glm-5.4"]}`); st != 200 || v.Models[0].ID != "mini" {
		t.Errorf("%d %s", st, raw)
	}
	for _, bad := range [][2]string{{"/order", `{"ids":["mini"]}`}, {"/order", `{"ids":["mini","mini","glm-5.4"]}`}, {"/remove", `{"id":"nada"}`}, {"/model", `{"model":{"id":"mini","name":"x","routes":[]}}`}, {"/start", `{"side":"x","main":"mini","fast":"mini"}`}} {
		if st, _, raw := call(bad[0], bad[1]); st != 400 {
			t.Errorf("%v: %d %s", bad, st, raw)
		}
	}
	if st, v, raw = call("/remove", `{"id":"outro-x"}`); st != 200 || len(v.Models) != 2 || v.Sides[0].Main != "mini" {
		t.Errorf("o modelo de início apagado cai no primeiro: %d %s", st, raw)
	}
	cs := s.hub.cstState(context.Background())
	if !cs.Sides[0].Router || cs.Sides[0].Provider != "" || cs.Sides[0].Stale {
		t.Errorf("%+v", cs.Sides[0])
	}
	if st, v, raw = call("/off", `{}`); st != 200 || v.On {
		t.Errorf("%d %s", st, raw)
	}
	w := httptest.NewRecorder()
	s.serveClaudeStudio(w, httptest.NewRequest("GET", "/api/claude-studio/router", nil), "celular")
	if w.Code != 403 {
		t.Error("aberto fora do PC")
	}
}
