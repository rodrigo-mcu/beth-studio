package iachat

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
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	antKey = "sk-ant-" + "api03-chave-de-mentira-000000000000"
	oaiKey = "sk-proj-chave_de_mentira_000000000000"
	sonnet = "claude-sonnet-5-6"
	conv1  = "conversa-0001"
)

// fake: provedor de mentira. do responde ao pedido n (1, 2, ...).
type fake struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	heads  []http.Header
}

func (f *fake) calls() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }

func newFake(t *testing.T, do func(n int, w http.ResponseWriter, r *http.Request)) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, string(b))
		f.heads = append(f.heads, r.Header.Clone())
		n := len(f.bodies)
		f.mu.Unlock()
		do(n, w, r)
	}))
	t.Cleanup(func() { f.CloseClientConnections(); f.Close() })
	return f
}

func sse(w http.ResponseWriter, data ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, d := range data {
		fmt.Fprintf(w, "event: x\ndata: %s\n\n", d)
		w.(http.Flusher).Flush()
	}
}

const antStart = `{"type":"message_start","message":{"usage":{"input_tokens":100,"output_tokens":1}}}`

func antText(s string) string {
	b, _ := json.Marshal(s)
	return `{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":` + string(b) + `}}`
}

func antEnd(stop string, out int) []string {
	return []string{fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"output_tokens":%d}}`, stop, out), `{"type":"message_stop"}`}
}

func antOK(w http.ResponseWriter, text string) {
	sse(w, append([]string{antStart, `{"type":"ping"}`, `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"segredo"}}`, antText(text)}, antEnd("end_turn", 50)...)...)
}

type rig struct {
	t     *testing.T
	dir   string
	keys  map[string]string
	gone  map[string]bool
	logs  strings.Builder
	usage []Usage
	full  func(path string) bool // true = o disco recusa
	mu    sync.Mutex
	base  string
	now   time.Time
	e     *Engine
}

func (r *rig) deps() Deps {
	return Deps{
		Dir: r.dir,
		Write: func(p string, b []byte) error {
			r.mu.Lock()
			full := r.full != nil && r.full(p)
			r.mu.Unlock()
			if full {
				return errors.New("disco cheio")
			}
			if err := os.WriteFile(p+".tmp-web-1", b, 0o600); err != nil {
				return err
			}
			// no Windows a troca falha enquanto alguém lê o arquivo; a gravação de verdade também insiste
			err := os.Rename(p+".tmp-web-1", p)
			for i := 0; i < 50 && errors.Is(err, os.ErrPermission); i++ {
				time.Sleep(2 * time.Millisecond)
				err = os.Rename(p+".tmp-web-1", p)
			}
			return err
		},
		Key:     func(p string) string { r.mu.Lock(); defer r.mu.Unlock(); return r.keys[p] },
		Alive:   func(d string) bool { r.mu.Lock(); defer r.mu.Unlock(); return !r.gone[d] },
		OnUsage: func(u Usage) { r.mu.Lock(); r.usage = append(r.usage, u); r.mu.Unlock() },
		Logf:    func(f string, a ...any) { r.mu.Lock(); fmt.Fprintf(&r.logs, f+"\n", a...); r.mu.Unlock() },
		Now:     func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		Base:    map[string]string{"anthropic": r.base, "openai": r.base, "deepinfra": r.base, "groq": r.base, "mistral": r.base, "minimax": r.base},
		Flush:   5 * time.Millisecond, SaveEvery: 10 * time.Millisecond, PollWait: 300 * time.Millisecond,
		Idle: 2 * time.Second, RetryGap: 5 * time.Millisecond,
	}
}

func (r *rig) set(f func()) { r.mu.Lock(); f(); r.mu.Unlock() }

func (r *rig) open() *Engine {
	r.t.Helper()
	e, err := Open(r.deps())
	if err != nil {
		r.t.Fatal(err)
	}
	r.e = e
	return e
}

// newRig: ligado, com as duas chaves e a permissão do aparelho "cel1".
func newRig(t *testing.T, base string) *rig {
	t.Helper()
	r := &rig{t: t, dir: filepath.Join(t.TempDir(), "conversas-ia"), base: base, keys: map[string]string{"anthropic": antKey, "openai": oaiKey},
		gone: map[string]bool{}, now: time.Date(2027, 1, 10, 12, 0, 0, 0, time.Local)}
	e := r.open()
	if err := e.SetConfig(Config{On: true, LimitUSD: 5}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"anthropic", "openai"} {
		if err := e.SetConsent("cel1", p, true); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func msg(id, text string, rev int) SendReq {
	return SendReq{ID: id, Rev: rev, Text: text, Provider: "anthropic", Model: sonnet}
}

func (r *rig) send(q SendReq) SendRes {
	r.t.Helper()
	res, err := r.e.Send("cel1", conv1, q)
	if err != nil {
		r.t.Fatalf("envio recusado: %s %s", err.Code, err.Msg)
	}
	return res
}

func (r *rig) refuse(q SendReq, code string) *Error {
	r.t.Helper()
	_, err := r.e.Send("cel1", conv1, q)
	if err == nil || err.Code != code {
		r.t.Fatalf("esperava recusa %q, veio %+v", code, err)
	}
	return err
}

// wait busca os eventos como o app, até o fim. Devolve o texto montado e a resposta final.
func (r *rig) wait(reply string) (string, Message) {
	r.t.Helper()
	text, last := "", 0
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		p, err := r.e.Poll(context.Background(), reply, last)
		if err != nil {
			r.t.Fatal(err)
		}
		if p.Restart {
			text = p.Msg.Text
			if p.End {
				return text, *p.Msg
			}
		}
		for _, ev := range p.Events {
			if ev.N != last+1 {
				r.t.Fatalf("evento %d depois do %d", ev.N, last)
			}
			last = ev.N
			text += ev.Text
			if ev.Type == "fim" {
				return text, *ev.Msg
			}
		}
		if p.Restart {
			last = p.Last
		}
	}
	r.t.Fatal("a resposta não terminou")
	return "", Message{}
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for i := 0; i < 1000; i++ {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("não aconteceu: " + what)
}

func (r *rig) spent() Spend { return r.e.Catalog("cel1", false).Spend }

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

func TestConversationAnthropic(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, _ *http.Request) { antOK(w, fmt.Sprintf("resposta %d", n)) })
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "Olá", 0))
	text, m := r.wait(a.Reply)
	if text != "resposta 1" || m.Text != text || m.State != StDone || m.In != 100 || m.Out != 50 || m.Estimate {
		t.Fatalf("%q %+v", text, m)
	}
	if !near(m.CostUSD, (100*2+50*10)/1e6) {
		t.Fatalf("custo %v", m.CostUSD)
	}
	b := r.send(msg("envio-0002", "E agora?", a.Rev))
	r.wait(b.Reply)
	if s := r.spent(); !near(s.SpentUSD, 2*m.CostUSD) || s.ReservedUSD != 0 || s.Month != "2027-01" {
		t.Fatalf("gasto %+v", s)
	}
	h := f.heads[1]
	if h.Get("x-api-key") != antKey || h.Get("Authorization") != "" || h.Get("anthropic-version") == "" {
		t.Fatalf("cabeçalhos %v", h)
	}
	want := `"messages":[{"role":"user","content":"Olá"},{"role":"assistant","content":"resposta 1"},{"role":"user","content":"E agora?"}]`
	if !strings.Contains(f.bodies[1], want) || strings.Contains(f.bodies[1], "temperature") || strings.Contains(f.bodies[1], "tools") {
		t.Fatalf("corpo %s", f.bodies[1])
	}
	if len(r.usage) != 2 || r.usage[0].Model != sonnet {
		t.Fatalf("uso %+v", r.usage)
	}
}

func TestConversationOpenAI(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Errorf("rota %s", r.URL.Path)
		}
		sse(w, `{"type":"response.created","response":{"usage":null}}`, `{"type":"response.output_text.delta","delta":"oi "}`, `{"type":"response.novo","x":1}`, `{"type":"response.output_text.delta","delta":"você"}`,
			`{"type":"response.incomplete","response":{"incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":1000,"output_tokens":10,"input_tokens_details":{"cached_tokens":600,"cache_write_tokens":300}}}}`)
	})
	r := newRig(t, f.URL)
	q := msg("envio-0001", "Olá", 0)
	q.Provider, q.Model = "openai", "gpt-6.2-sol"
	text, m := r.wait(r.send(q).Reply)
	if text != "oi você" || m.State != StDone || m.Note != "tamanho" {
		t.Fatalf("%q %+v", text, m)
	}
	if want := (100*2 + 600*0.10 + 300*2.50 + 10*10) / 1e6; !near(m.CostUSD, want) {
		t.Fatalf("custo %v, esperava %v", m.CostUSD, want)
	}
	if h := f.heads[0]; h.Get("Authorization") != "Bearer "+oaiKey || h.Get("x-api-key") != "" || h.Get("originator") != "" {
		t.Fatalf("cabeçalhos %v", h)
	}
	if !strings.Contains(f.bodies[0], `"store":false`) {
		t.Fatalf("corpo %s", f.bodies[0])
	}
}

// Repetir o mesmo envio, ao mesmo tempo ou depois, dá uma chamada só.
func TestSameSendIsOneCall(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		time.Sleep(30 * time.Millisecond)
		antOK(w, "uma vez")
	})
	r := newRig(t, f.URL)
	ids := make([]string, 5)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := r.e.Send("cel1", conv1, msg("envio-0001", "Olá", 0))
			if err != nil {
				t.Errorf("repetição recusada: %s", err.Code)
				return
			}
			ids[i] = res.Reply
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("respostas diferentes: %v", ids)
		}
	}
	r.wait(ids[0])
	r.refuse(msg("envio-0001", "Outro texto", 0), "id_usado")
	r.open() // o Studio reiniciou: o id continua valendo
	if res := r.send(msg("envio-0001", "Olá", 0)); !res.Again || res.Reply != ids[0] {
		t.Fatalf("depois do reinício: %+v", res)
	}
	if f.calls() != 1 {
		t.Fatalf("%d chamadas", f.calls())
	}
}

// O PC fecha no meio: a resposta vira "interrompida" com o texto parcial, conta como gasta e não se repete.
func TestRestartInTheMiddle(t *testing.T) {
	hold := make(chan struct{})
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		sse(w, antStart, antText("metade"))
		<-hold
	})
	defer close(hold)
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "Olá", 0))
	file := filepath.Join(r.dir, convFile(conv1))
	r.until("texto parcial no disco", func() bool { b, _ := os.ReadFile(file); return strings.Contains(string(b), "metade") })
	reserved := r.spent().ReservedUSD
	old := r.e
	r.set(func() { r.full = func(string) bool { return false } })
	r.open() // como um processo novo lendo o que ficou no disco
	text, m := r.wait(a.Reply)
	if text != "metade" || m.State != StInterrupted || !m.Maybe || m.Code != "pc_fechou" {
		t.Fatalf("%q %+v", text, m)
	}
	if s := r.spent(); !near(s.SpentUSD, reserved) || s.ReservedUSD != 0 {
		t.Fatalf("gasto %+v, reserva era %v", s, reserved)
	}
	// o app tinha recebido mais eventos do que o PC novo conhece
	if p, _ := r.e.Poll(context.Background(), a.Reply, 7); !p.Restart || !p.End || p.Msg.Text != "metade" {
		t.Fatalf("%+v", p)
	}
	if f.calls() != 1 {
		t.Fatalf("%d chamadas", f.calls())
	}
	old.Delete(conv1) // encerra o job antigo
}

func TestRestartInEachState(t *testing.T) {
	for st, charged := range map[string]bool{StAccepted: false, StCalling: true, StReceiving: true} {
		r := newRig(t, "http://127.0.0.1:1")
		id := conv1 + ".aa"
		c := Conversation{ID: conv1, Rev: 1, Messages: []Message{{ID: "envio-0001", Role: "pessoa", Text: "Olá"}, {ID: id, Role: "modelo", State: st, Req: "envio-0001"}}}
		if err := r.e.save(&c); err != nil {
			t.Fatal(err)
		}
		_ = r.e.write(ledgerFile, ledger{Months: map[string]micros{}, Reserves: map[string]reserve{id: {"2027-01", 70_000}, "sumiu.bb": {"2027-01", 1_000}}})
		r.open()
		_, m := r.wait(id)
		want := 0.001 // a reserva sem dono conta
		if charged {
			want += 0.07
		}
		if m.State != StInterrupted || m.Maybe != charged || !near(r.spent().SpentUSD, want) {
			t.Fatalf("%s: %+v gasto %+v", st, m, r.spent())
		}
	}
}

func TestStop(t *testing.T) {
	closed := make(chan struct{})
	f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		sse(w, antStart, antText("começo"))
		<-r.Context().Done()
		close(closed)
	})
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "Olá", 0))
	r.until("primeiro texto", func() bool { p, _ := r.e.Poll(context.Background(), a.Reply, 0); return len(p.Events) > 0 })
	r.refuse(msg("envio-0002", "outra", a.Rev), "ocupada")
	if err := r.e.Stop(a.Reply); err != nil {
		t.Fatal(err)
	}
	text, m := r.wait(a.Reply)
	if text != "começo" || m.State != StStopped || !m.Maybe || m.CostUSD <= 0 {
		t.Fatalf("%q %+v", text, m)
	}
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("a conexão com o provedor continuou aberta")
	}
	if err := r.e.Stop(a.Reply); err != nil { // de novo: sem efeito
		t.Fatal(err)
	}
	r.send(msg("envio-0003", "segue", a.Rev))
}

func TestLimitBlocksBeforeCalling(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { antOK(w, "ok") })
	r := newRig(t, f.URL)
	_ = r.e.SetConfig(Config{On: true, LimitUSD: 0.17}) // cabe uma resposta máxima (0,16 + entrada), não duas
	r.send(msg("envio-0001", "Olá", 0))
	_, err := r.e.Send("cel1", "conversa-0002", msg("envio-0002", "Olá", 0)) // a reserva aberta conta
	if err == nil || err.Code != "limite" || err.Status != http.StatusPaymentRequired {
		t.Fatalf("%+v", err)
	}
	if _, err := r.e.Get("conversa-0002"); err == nil {
		t.Fatal("a conversa recusada ficou gravada")
	}
	r.until("fim", func() bool { return r.spent().ReservedUSD == 0 })
	_ = r.e.SetConfig(Config{On: true, LimitUSD: 0})
	c, _ := r.e.Get(conv1)
	if x := r.refuse(msg("envio-0003", "Olá", c.Rev), "limite"); x.Data["maximo_usd"].(float64) < 0.16 {
		t.Fatalf("%+v", x.Data)
	}
	if f.calls() != 1 {
		t.Fatalf("%d chamadas", f.calls())
	}
	// mês novo, conta nova
	_ = r.e.SetConfig(Config{On: true, LimitUSD: 0.17})
	r.set(func() { r.now = r.now.AddDate(0, 1, 0) })
	r.send(msg("envio-0004", "Olá", c.Rev))
}

// O custo real nunca passa da reserva, mesmo com a maior resposta.
func TestReserveCoversWorstCase(t *testing.T) {
	for _, p := range providers {
		for _, m := range p.Models {
			for _, n := range []int{1, 90_000, 110_000, MaxHistory} {
				h := []turn{{true, strings.Repeat("a", n)}}
				for _, in := range []int{1, n, maxIn(h)} {
					for _, u := range []usage{{in: in, out: MaxOutput}, {in: in, write: in, out: MaxOutput}, {in: in, cached: in, out: MaxOutput}} {
						if c := m.cost(u); c > m.maxCost(h) {
							t.Fatalf("%s %+v: %d > %d", m.ID, u, c, m.maxCost(h))
						}
					}
				}
			}
		}
	}
}

func TestProviderErrors(t *testing.T) {
	leak := `{"error":{"type":"invalid_request_error","message":"bad key ` + antKey + ` and sk-ant-api03-****0000 here"}}`
	for _, c := range []struct {
		name, body, retry string
		status            int
		code, state       string
		calls             int
		maybe             bool
	}{
		{"chave", leak, "", 401, "chave", StFailed, 1, false},
		{"pedido com a chave no texto", leak, "", 400, "pedido", StFailed, 1, false},
		{"sem saldo", `{"error":{"type":"billing_error","message":"x"}}`, "", 402, "saldo", StFailed, 1, false},
		{"429 sem espera", `{"error":{"type":"rate_limit_error"}}`, "", 429, "muitos_pedidos", StFailed, 1, false},
		{"429 com espera", `{"error":{"type":"rate_limit_error"}}`, "1", 429, "muitos_pedidos", StFailed, 2, false},
		{"429 com espera longa", `{"error":{"type":"rate_limit_error"}}`, "900", 429, "muitos_pedidos", StFailed, 1, false},
		{"429 de saldo", `{"error":{"type":"insufficient_quota","code":"credit_balance_exhausted"}}`, "1", 429, "saldo", StFailed, 1, false},
		{"sobrecarga", `{"error":{"type":"overloaded_error"}}`, "", 529, "sobrecarga", StFailed, 1, false},
		{"erro do servidor", `x`, "", 500, "servidor", StInterrupted, 1, true},
		{"desvio", ``, "", 307, "formato", StFailed, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
				if c.retry != "" {
					w.Header().Set("Retry-After", c.retry)
				}
				if c.status == 307 {
					w.Header().Set("Location", "/outro")
				}
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			})
			r := newRig(t, f.URL)
			_, m := r.wait(r.send(msg("envio-0001", "texto secreto", 0)).Reply)
			if m.Code != c.code || m.State != c.state || m.Maybe != c.maybe || f.calls() != c.calls {
				t.Fatalf("%+v, %d chamadas", m, f.calls())
			}
			if s := r.spent(); (s.SpentUSD > 0) != c.maybe || s.ReservedUSD != 0 {
				t.Fatalf("gasto %+v", s)
			}
			disk, _ := os.ReadFile(filepath.Join(r.dir, convFile(conv1)))
			r.set(func() {
				for _, s := range []string{string(disk), m.Err, r.logs.String()} {
					if strings.Contains(s, antKey) || strings.Contains(s, "sk-ant") {
						t.Fatalf("a chave vazou: %s", s)
					}
				}
				if strings.Contains(r.logs.String(), "texto secreto") {
					t.Fatal("o texto foi para o log")
				}
			})
		})
	}
}

func TestRetryAfter429Works(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		antOK(w, "depois da espera")
	})
	r := newRig(t, f.URL)
	if text, m := r.wait(r.send(msg("envio-0001", "Olá", 0)).Reply); m.State != StDone || text != "depois da espera" {
		t.Fatalf("%q %+v", text, m)
	}
}

// Caiu depois de o pedido sair: nunca repete, avisa que pode ter cobrado e conta a reserva inteira.
func TestProviderDrops(t *testing.T) {
	cut := func(w http.ResponseWriter) {
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
	}
	for name, do := range map[string]func(w http.ResponseWriter){
		"antes de responder": cut,
		"no meio":            func(w http.ResponseWriter) { sse(w, antStart, antText("meta")); cut(w) },
		"sem o fim":          func(w http.ResponseWriter) { sse(w, antStart, antText("meta")) },
		"erro no meio": func(w http.ResponseWriter) {
			sse(w, antStart, antText("meta"), `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { do(w) })
			r := newRig(t, f.URL)
			a := r.send(msg("envio-0001", "Olá", 0))
			reserved := r.spent().ReservedUSD + r.spent().SpentUSD
			text, m := r.wait(a.Reply)
			if m.State != StInterrupted || !m.Maybe || f.calls() != 1 || (name != "antes de responder" && text != "meta") {
				t.Fatalf("%q %+v, %d chamadas", text, m, f.calls())
			}
			if s := r.spent(); !near(s.SpentUSD, reserved) {
				t.Fatalf("gasto %+v, reserva %v", s, reserved)
			}
		})
	}
}

func TestProviderSilent(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		sse(w, antStart)
		<-r.Context().Done()
	})
	r := newRig(t, f.URL)
	r.e.d.Idle = 50 * time.Millisecond
	if _, m := r.wait(r.send(msg("envio-0001", "Olá", 0)).Reply); m.State != StInterrupted || !m.Maybe {
		t.Fatalf("%+v", m)
	}
}

func TestCannotConnect(t *testing.T) {
	r := newRig(t, "http://127.0.0.1:1")
	_, m := r.wait(r.send(msg("envio-0001", "Olá", 0)).Reply)
	if m.State != StFailed || m.Code != "rede" || m.Maybe || r.spent().SpentUSD != 0 {
		t.Fatalf("%+v %+v", m, r.spent())
	}
}

// Conta de assinatura, chave de outro provedor e nada: nenhuma chamada sai.
func TestOnlyAPIKeys(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { antOK(w, "não devia") })
	r := newRig(t, f.URL)
	for _, c := range []struct{ provider, key string }{
		{"anthropic", ""},
		{"anthropic", "sk-ant-" + "oat01-token-do-plano-000000000000"},
		{"anthropic", "sk-ant-" + "ort01-token-de-renovar-00000000"},
		{"anthropic", "sk-ant-" + "admin01-chave-de-administracao"},
		{"anthropic", "sk-ant-" + "sid01-cookie-de-sessao-0000000"},
		{"anthropic", oaiKey},
		{"openai", "eyJhbGciOiJSUzI1NiJ9." + "eyJhdWQiOiJjaGF0Z3B0In0.assinatura"},
		{"openai", antKey},
		{"openai", "sk-ant-" + "oat01-token-do-plano-000000000000"},
		{"openai", "sk-or-v1-chave-do-openrouter-00000000"},
		{"openai", "sk-admin-chave-de-administracao-0000"},
	} {
		r.set(func() { r.keys = map[string]string{c.provider: c.key} })
		q := msg("envio-0001", "Olá", 0)
		q.Provider, q.Model = c.provider, providerOf(c.provider).Models[0].ID
		x := r.refuse(q, "provedor")
		if c.key != "" && strings.Contains(x.Msg, c.key) {
			t.Fatalf("a credencial aparece no erro: %s", x.Msg)
		}
		if got := r.e.Catalog("cel1", false); len(got.Providers) != 0 || len(got.Unavailable) != map[bool]int{true: 0, false: 1}[c.key == ""] || len(got.Accepted) != 6 {
			t.Fatalf("%s apareceu para uso: %+v", c.provider, got)
		}
	}
	r.set(func() {
		r.keys = map[string]string{"anthropic": antKey, "openai": oaiKey, "codex": "x", "claude": "x", "grok-build": "x"}
	})
	for _, p := range []string{"codex", "claude", "grok-build", "openrouter", "ollama", "custom", ""} {
		q := msg("envio-0001", "Olá", 0)
		q.Provider = p
		r.refuse(q, "provedor")
	}
	q := msg("envio-0001", "Olá", 0)
	q.Model = "modelo-uncensored"
	r.refuse(q, "modelo")
	if f.calls() != 0 {
		t.Fatalf("%d chamadas", f.calls())
	}
}

func TestOffConsentAndBlocked(t *testing.T) {
	r := newRig(t, "http://127.0.0.1:1")
	if _, err := r.e.Send("cel2", conv1, msg("envio-0001", "Olá", 0)); err == nil || err.Code != "consentimento" {
		t.Fatalf("outro aparelho: %+v", err)
	}
	_ = r.e.SetConsent("cel1", "anthropic", false)
	r.refuse(msg("envio-0001", "Olá", 0), "consentimento")
	_ = r.e.SetConsent("cel1", "anthropic", true)
	r.open() // a permissão fica gravada
	_ = r.e.SetConfig(Config{On: true, LimitUSD: 5, Blocked: map[string]bool{"anthropic": true}})
	r.refuse(msg("envio-0001", "Olá", 0), "provedor")
	_ = r.e.SetConfig(Config{LimitUSD: 5})
	r.refuse(msg("envio-0001", "Olá", 0), "desligado")
	if c := r.e.Catalog("cel1", false); c.On || len(c.Providers) != 0 {
		t.Fatalf("%+v", c)
	}
	fresh, err := Open(Deps{Dir: t.TempDir(), Key: func(string) string { return "" }})
	if err != nil || !fresh.Config().On || fresh.Config().LimitUSD != 5 {
		t.Fatalf("o padrão não é ligado com US$ 5: %+v %v", fresh.Config(), err)
	}
}

// Duas telas na mesma conversa: as duas acompanham a mesma resposta, e só uma escrita passa.
func TestTwoScreens(t *testing.T) {
	step := make(chan struct{})
	f := newFake(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		if n > 1 {
			antOK(w, "b")
			return
		}
		sse(w, antStart, antText("um "))
		<-step
		sse(w, append([]string{antText("dois")}, antEnd("end_turn", 2)...)...)
	})
	r := newRig(t, f.URL)
	_ = r.e.SetConsent("cel2", "anthropic", true)
	a := r.send(msg("envio-0001", "Olá", 0))
	got := make(chan string, 2)
	for range 2 {
		go func() { text, _ := r.wait(a.Reply); got <- text }()
	}
	time.Sleep(20 * time.Millisecond)
	close(step)
	if x, y := <-got, <-got; x != "um dois" || y != x {
		t.Fatalf("%q %q", x, y)
	}
	errs := make(chan *Error, 2)
	for i, d := range []string{"cel1", "cel2"} {
		go func() {
			_, err := r.e.Send(d, conv1, msg(fmt.Sprintf("envio-001%d", i), "ao mesmo tempo", a.Rev))
			errs <- err
		}()
	}
	x, y := <-errs, <-errs
	if (x == nil) == (y == nil) {
		t.Fatalf("as duas escritas: %v %v", x, y)
	}
	if x == nil {
		x = y
	}
	if x.Status != http.StatusConflict {
		t.Fatalf("%+v", x)
	}
}

func TestRedoKeepsTheOldOne(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, _ *http.Request) { antOK(w, fmt.Sprintf("versão %d", n)) })
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "Olá", 0))
	r.wait(a.Reply)
	q := msg("envio-0002", "", a.Rev)
	q.Redo = a.Reply
	b := r.send(q)
	r.wait(b.Reply)
	c, _ := r.e.Get(conv1)
	if len(c.Messages) != 3 || !c.Messages[1].Replaced || c.Messages[1].Text != "versão 1" || c.Messages[2].Text != "versão 2" || c.Messages[2].ReplyTo != "envio-0001" {
		t.Fatalf("%+v", c.Messages)
	}
	if strings.Contains(f.bodies[1], "versão 1") {
		t.Fatal("a resposta trocada foi ao provedor")
	}
	q.ID, q.Rev = "envio-0003", b.Rev // só a última
	r.refuse(q, "revisao")
}

func TestDeleteForReal(t *testing.T) {
	gone := make(chan struct{})
	f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		sse(w, antStart, antText("segredo da conversa"))
		<-r.Context().Done()
		close(gone)
	})
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "segredo da pessoa", 0))
	r.until("texto", func() bool { p, _ := r.e.Poll(context.Background(), a.Reply, 0); return len(p.Events) > 0 })
	_ = os.WriteFile(filepath.Join(r.dir, convFile(conv1)+".tmp-web-9"), []byte("segredo"), 0o600) // sobra de uma queda
	if err := r.e.Delete(conv1); err != nil {
		t.Fatal(err)
	}
	<-gone
	r.until("fim do gasto", func() bool { return r.spent().ReservedUSD == 0 })
	time.Sleep(30 * time.Millisecond)
	if r.spent().SpentUSD <= 0 {
		t.Fatal("o gasto sumiu com a conversa")
	}
	files, _ := os.ReadDir(r.dir)
	for _, x := range files {
		b, _ := os.ReadFile(filepath.Join(r.dir, x.Name()))
		if strings.Contains(string(b), "segredo") {
			t.Fatalf("sobrou texto em %s", x.Name())
		}
	}
	if _, err := r.e.Poll(context.Background(), a.Reply, 0); err == nil || err.Code != "apagada" {
		t.Fatalf("%+v", err)
	}
	// um envio atrasado de outro aparelho não a traz de volta
	r.refuse(msg("envio-0001", "segredo da pessoa", 0), "apagada")
	r.open()
	r.refuse(msg("envio-0009", "x", 0), "apagada")
	if l, _, del := r.e.List(0, 50); len(l) != 0 || len(del) != 1 {
		t.Fatalf("%v %v", l, del)
	}
}

func TestRevokedDeviceStops(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, r *http.Request) {
		sse(w, antStart, antText("x"))
		<-r.Context().Done()
	})
	r := newRig(t, f.URL)
	a := r.send(msg("envio-0001", "Olá", 0))
	r.set(func() { r.gone["cel1"] = true })
	r.e.DropDevices(r.e.d.Alive)
	if _, m := r.wait(a.Reply); m.State != StStopped {
		t.Fatalf("%+v", m)
	}
	r.refuse(msg("envio-0002", "Olá", a.Rev), "login")
}

func TestDiskFull(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { antOK(w, "ok") })
	r := newRig(t, f.URL)
	for _, name := range []string{ledgerFile, convFile(conv1)} {
		r.set(func() { r.full = func(p string) bool { return filepath.Base(p) == name } })
		r.refuse(msg("envio-0001", "Olá", 0), "disco")
	}
	r.set(func() { r.full = nil })
	if f.calls() != 0 || r.spent().ReservedUSD != 0 {
		t.Fatalf("%d chamadas, %+v", f.calls(), r.spent())
	}
	// o disco enche durante a resposta: a tela recebe tudo, e a gravação acontece quando der
	var n int
	r.set(func() { r.full = func(p string) bool { n++; return n > 3 && n < 12 } })
	a := r.send(msg("envio-0001", "Olá", 0))
	if text, _ := r.wait(a.Reply); text != "ok" {
		t.Fatalf("%q", text)
	}
	r.until("gravação", func() bool {
		b, _ := os.ReadFile(filepath.Join(r.dir, convFile(conv1)))
		return strings.Contains(string(b), `"pronta"`)
	})
}

func TestBrokenLedgerBlocks(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { antOK(w, "ok") })
	r := newRig(t, f.URL)
	_ = os.WriteFile(filepath.Join(r.dir, ledgerFile), []byte{0, 0, 0}, 0o600)
	r.open()
	r.refuse(msg("envio-0001", "Olá", 0), "gasto_ilegivel")
	if r.e.Admin().LedgerError == "" || f.calls() != 0 {
		t.Fatal("não avisou, ou chamou")
	}
}

func TestLongConversationRefused(t *testing.T) {
	r := newRig(t, "http://127.0.0.1:1")
	big := strings.Repeat("a", 90_000)
	c := Conversation{ID: conv1, Rev: 4}
	for i := range 4 {
		c.Messages = append(c.Messages, Message{ID: fmt.Sprintf("mensagem-%d", i), Role: "pessoa", Text: big})
	}
	_ = r.e.save(&c)
	r.refuse(msg("envio-0001", big, 4), "conversa_longa")
	r.refuse(msg("envio-0001", big+big, 4), "texto_grande")
}

func TestListAndRename(t *testing.T) {
	f := newFake(t, func(_ int, w http.ResponseWriter, _ *http.Request) { antOK(w, "fim\n\n**da** conversa") })
	r := newRig(t, f.URL)
	for i := range 3 {
		res, err := r.e.Send("cel1", fmt.Sprintf("conversa-100%d", i), msg("envio-0001", fmt.Sprintf("assunto %d", i), 0))
		if err != nil {
			t.Fatal(err)
		}
		r.wait(res.Reply)
		r.until("livre", func() bool { l, _, _ := r.e.List(0, 50); return !l[0].Running })
		r.set(func() { r.now = r.now.Add(time.Minute) })
	}
	l, more, _ := r.e.List(0, 2)
	if len(l) != 2 || !more || l[0].Title != "assunto 2" || l[0].Snippet != "fim **da** conversa" {
		t.Fatalf("%+v %v", l, more)
	}
	if l, more, _ = r.e.List(l[1].Updated, 2); len(l) != 1 || more {
		t.Fatalf("%+v %v", l, more)
	}
	if c, err := r.e.Rename("conversa-1000", "  Nome\nnovo "); err != nil || c.Title != "Nome novo" {
		t.Fatalf("%+v %v", c, err)
	}
	r.open()
	if c, _ := r.e.Get("conversa-1000"); c.Title != "Nome novo" {
		t.Fatalf("%+v", c)
	}
	for _, id := range []string{"../config", "..", "conversa-1000/../x", ""} {
		if _, err := r.e.Get(id); err == nil {
			t.Fatalf("leu %q", id)
		}
	}
	_ = os.WriteFile(filepath.Join(r.dir, "c-quebrada-01.json"), []byte("texto solto"), 0o600)
	if err := r.e.DeleteAll(); err != nil || r.e.Admin().Count != 0 {
		t.Fatalf("%v %+v", err, r.e.Admin())
	}
	if left, _ := filepath.Glob(filepath.Join(r.dir, "c-*")); len(left) != 0 {
		t.Fatalf("sobrou %v", left)
	}
}
