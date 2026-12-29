package main

// A conversa que não cabe mais no provedor (claude_router_fit.go), com servidores falsos.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fitUp mede o pedido: 1 token a cada 4 bytes de texto, como o Router supõe, mais base. Recusa o que
// passa de max (0 = aceita tudo).
type fitUp struct {
	base, max int64
	thinks    bool // conta os blocos de raciocínio quando vem "enabled"
	cached    bool // quase tudo veio do cache
}

func (f *fitUp) count(b []byte) int64 {
	s := rtrShapeOf(b)
	n := f.base + int64(s.Text/4)
	if f.thinks && strings.Contains(string(b), `"enabled"`) {
		n += int64(s.Think / 4)
	}
	return n
}

func (f *fitUp) serve(u *rtrUp) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, b := u.last()
		n := f.count(b)
		if f.max > 0 && n > f.max {
			rtrSays(400, fmt.Sprintf(`{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long: %d tokens > %d maximum"}}`, n, f.max))(w, r)
			return
		}
		in, read := n, int64(0)
		if f.cached {
			in, read = 10, n-10
		}
		rtrSays(200, fmt.Sprintf(`{"type":"message","content":[],"usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":3}}`, in, read))(w, r)
	}
}

// fitTalk: uma conversa que cresce.
type fitTalk struct {
	l     *rtrLab
	ms    []lm
	class string
	n     int
	extra string // campos do pedido
}

func (c *fitTalk) grow(bytes int) {
	c.n++
	c.ms = append(c.ms, loopMsg("assistant", loopText(fmt.Sprint("parte ", c.n))), loopPerson(strings.Repeat("x", bytes)))
}

func (c *fitTalk) send(h ...string) (int, string) {
	c.l.t.Helper()
	st, out, _ := c.l.do("/v1/messages", `{"model":"flash",`+c.extra+`"messages":`+loopJSON(c.ms)+`}`,
		append([]string{"X-Claude-Code-Session-Id", "s1", "X-Claude-Code-Request-Class", firstStr(c.class, "main")}, h...)...)
	for c.l.srv.proxy.active.Load() > 0 { // a medida é guardada logo depois da resposta
		time.Sleep(time.Millisecond)
	}
	return st, out
}

func fitLab(t *testing.T, context int) (*rtrLab, *fitUp, *fitTalk) {
	l := newRtrLab(t)
	l.srv.proxy.logf = rtrLogger(l.dir)
	l.context(context)
	f := &fitUp{base: 1000}
	l.a.set(f.serve(l.a))
	return l, f, &fitTalk{l: l, ms: []lm{loopPerson("começo")}}
}

func (l *rtrLab) context(n int) {
	cstMust(l.t, cst.change(func(d *cstStoreData) error { d.find(l.ida).Context = n; return nil }))
	l.restart()
	l.srv.proxy.logf = rtrLogger(l.dir)
}

func TestClaudeRouterFitStops(t *testing.T) {
	l, _, c := fitLab(t, 50_000)
	c.grow(160_000) // 41 mil tokens
	if st, out := c.send(); st != 200 {
		t.Fatal(st, out)
	}
	sent := l.a.n()
	c.grow(80_000) // passaria de 60 mil; o Router conta 3/4 disto
	st, out := c.send()
	var e struct {
		Type  string
		Error struct{ Type, Message string }
	}
	cstMust(t, json.Unmarshal([]byte(out), &e))
	var n, most int
	if _, err := fmt.Sscanf(e.Error.Message, "prompt is too long: %d tokens > %d maximum", &n, &most); err != nil || st != 400 || e.Type != "error" || e.Error.Type != "invalid_request_error" ||
		most != 50_000 || n < 53_000 || n > 61_000 {
		t.Fatal(st, out)
	}
	if l.a.n() != sent || l.b.n() != 0 {
		t.Error("foi enviado, ou trocou de provedor")
	}
	// não é falha do provedor: nem descanso, nem aviso, nem número no painel
	if m := l.mem(); len(m.Rests) != 0 || len(m.Events) != 0 {
		t.Errorf("%+v", m)
	}
	r := l.rows(2)[1]
	if r.Why != rtrWhyFit || r.Status != 400 || r.Est != int64(n) || r.Limit != 50_000 || r.Provider != l.ida {
		t.Errorf("%+v", r)
	}
	b := rtrBoardOf(rtrStatsDir(), time.Now(), 1)
	if len(b.Models) != 1 || b.Models[0].Asked != 1 || b.Models[0].Providers[0].Requests != 1 || b.Models[0].Providers[0].Failures != 0 {
		t.Errorf("%+v", b.Models)
	}
	if log := thinkLog(l); strings.Count(log, "conversa grande demais: não enviado") != 1 || strings.Contains(log, "xxx") || strings.Contains(log, cstFakeA) {
		t.Error(log)
	}
	// o que compacta passa, e outros pedidos também
	for _, class := range []string{"compaction", "auxiliary"} {
		c.class = class
		if st, _ := c.send(); st != 200 {
			t.Error(class, st)
		}
	}
	// a mesma conversa volta sem encolher: passa, quantas vezes for preciso
	c.class = "main"
	l.a.set(rtrSays(400, `{"error":{"type":"invalid_request_error","message":"messages.1: não gostei"}}`))
	for range 2 {
		n := l.a.n()
		c.send()
		if l.a.n() == n {
			t.Fatal("a conversa ficou presa")
		}
	}
}

// Quem não diz o que é, a contagem, a opção desligada e o que não tem medida ou limite.
func TestClaudeRouterFitDoubt(t *testing.T) {
	big := func(c *fitTalk) { c.grow(160_000) }
	for name, x := range map[string]struct {
		context int
		run     func(l *rtrLab, f *fitUp, c *fitTalk) (int, string)
	}{
		"sem medida": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			c.grow(400_000)
			return c.send()
		}},
		"sem limite": {0, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(400_000)
			return c.send()
		}},
		"desligado": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			cstMust(l.t, rtrChange(func(c *rtrCfg) error { c.Fit = rtrFitOff; return nil }))
			l.restart()
			big(c)
			c.send()
			c.grow(400_000)
			return c.send()
		}},
		"sem o tipo do pedido": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(80_000)
			return c.send("X-Claude-Code-Request-Class", "")
		}},
		"marcado como compactação": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(80_000)
			return c.send("X-Claude-Code-Compaction", "reactive")
		}},
		"outra conversa": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(80_000)
			return c.send("X-Claude-Code-Session-Id", "s2")
		}},
		"um subagente": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(80_000)
			return c.send("X-Claude-Code-Agent-Id", "ag1", "X-Claude-Code-Request-Class", "subagent")
		}},
		"acabou de compactar": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(80_000)
			return c.send("X-Claude-Code-Context-Compacted", "auto")
		}},
		"outro começo": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.ms[0] = loopPerson("resumo")
			c.grow(80_000)
			return c.send()
		}},
		"o provedor já aceitou mais que o limite": {30_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			c.grow(400_000)
			return c.send()
		}},
		"imagem não conta": {50_000, func(l *rtrLab, f *fitUp, c *fitTalk) (int, string) {
			big(c)
			c.send()
			img := lm{"type": "image", "source": lm{"type": "base64", "media_type": "image/png", "data": strings.Repeat("A", 3_000_000)}}
			c.ms = append(c.ms, loopMsg("assistant", loopUse("t1", "Read", lm{})), loopMsg("user", loopRes("t1", []lm{img}), img))
			return c.send()
		}},
	} {
		l, f, c := fitLab(t, x.context)
		if st, out := x.run(l, f, c); st != 200 {
			t.Errorf("%s: %d %s", name, st, out)
		}
	}
	l, _, c := fitLab(t, 50_000)
	big(c)
	c.send()
	c.grow(80_000)
	if st, _, _ := l.do("/v1/messages/count_tokens", `{"model":"flash","messages":`+loopJSON(c.ms)+`}`, "X-Claude-Code-Session-Id", "s1", "X-Claude-Code-Request-Class", "main"); st != 200 {
		t.Error("contagem:", st)
	}
}

// O limite real vem da recusa, vale para as outras conversas e depois de reiniciar, e cai se o provedor
// aceitar mais, ou se o endereço ou a chave mudarem.
func TestClaudeRouterFitLearns(t *testing.T) {
	l, f, c := fitLab(t, 0)
	f.max, f.cached = 50_000, true
	c.grow(200_000)
	if st, out := c.send(); st != 400 || !strings.Contains(out, "> 50000 maximum") {
		t.Fatal(st, out)
	}
	if m := l.mem().Limits; len(m) != 1 || m[l.ida+"|flash-a"].Max != 50_000 {
		t.Fatalf("%+v", m)
	}
	l.restart()
	c.ms = c.ms[:1]
	c.grow(160_000)
	if st, _ := c.send(); st != 200 {
		t.Fatal(st)
	}
	c.grow(80_000)
	n := l.a.n()
	if st, _ := c.send(); st != 400 || l.a.n() != n {
		t.Fatal("não usou o limite informado")
	}
	// encolheu, mas pouco para caber: ainda é retido; e, encolhendo de verdade, segue
	c.ms = c.ms[:3]
	c.grow(60_000)
	if st, _ := c.send(); st != 400 || l.a.n() != n {
		t.Error("encolheu 8% e ainda não cabe")
	}
	c.ms = c.ms[:3]
	c.grow(4_000)
	if st, _ := c.send(); st != 200 {
		t.Error(st)
	}
	// o provedor passou a aceitar mais
	f.max = 0
	c.grow(80_000)
	c.send()                          // retido
	if st, _ := c.send(); st != 200 { // voltou igual: passou, e foi aceito
		t.Error(st)
	}
	if m := l.mem().Limits; len(m) != 0 {
		t.Errorf("%+v", m)
	}
	c.grow(80_000)
	if st, _ := c.send(); st != 200 {
		t.Error(st)
	}

	m, s := l.srv.proxy.mem, l.srv.proxy.snap()
	tg := rtrTarget{P: *s.provider(l.ida), Model: "flash-a", Key: "k", Logical: "flash"}
	tg.P.Context = 7000
	m.setLimit(s, tg, 5000)
	if m.limit(s, tg) != 5000 {
		t.Error(m.limit(s, tg))
	}
	other := tg
	other.P.BaseURL = "https://outro.example"
	if m.limit(s, other) != 7000 {
		t.Error("o limite era do endereço antigo")
	}
	l.later(rtrLimitAge + time.Hour)
	if m.limit(s, tg) != 7000 {
		t.Error("o limite informado não venceu")
	}
	tg.Model = "nao-digitado" // o contexto do cadastro é dos modelos dele
	if m.limit(s, tg) != 0 {
		t.Error(m.limit(s, tg))
	}
	for text, want := range map[string]int64{
		"invalid_request_error prompt is too long: 1202415 tokens > 1048447 maximum": 1048447,
		"Prompt is too long: 1,202,415 tokens > 1,048,447 maximum":                   1048447,
		"prompt is too long: 10 tokens > 1048447 maximum":                            0,
		"prompt is too long":                           0,
		"prompt is too long: 9999 tokens > 12 maximum": 0,
		"This model's maximum context length is 40000 tokens. However, you requested 50000 tokens": 0,
	} {
		if got := rtrLimitOf(text); got != want {
			t.Errorf("%q: %d", text, got)
		}
	}
}

// Com "enabled" o servidor conta os blocos de raciocínio, e a recuperação pode tirá-los: enquanto isso
// puder resolver, o Router não trava. Quando nem sem eles cabe, trava.
func TestClaudeRouterFitThinking(t *testing.T) {
	l, f, c := fitLab(t, 50_000)
	fixedCatalog(t, l.a.URL)
	f.max, f.thinks = 50_000, true
	c.extra = `"max_tokens":32000,"thinking":{"type":"adaptive"},`
	think := func(n int) {
		c.ms = append(c.ms, loopMsg("assistant", lm{"type": "thinking", "thinking": strings.Repeat("p", n), "signature": fmt.Sprint("de-outro-", len(c.ms))}, loopText("x")), loopPerson("segue"))
	}
	think(60_000)
	c.grow(120_000) // 31 mil de texto e 15 mil de raciocínio
	if st, out := c.send(); st != 200 {
		t.Fatal(st, out)
	}
	n := l.a.n()
	c.grow(40_000) // passa do limite só por causa do raciocínio: recusa, tira os blocos e segue
	if st, out := c.send(); st != 200 || l.a.n() != n+2 {
		t.Fatal(st, out, l.a.n()-n)
	}
	r := l.rows(2)
	if r[1].Think != rtrThinkCut || r[1].Est != 0 {
		t.Errorf("%+v", r[1])
	}
	n = l.a.n()
	c.grow(80_000) // agora nem sem os blocos
	if st, out := c.send(); st != 400 || l.a.n() != n || !strings.Contains(out, "prompt is too long: ") {
		t.Fatal(st, out, l.a.n()-n)
	}
	if r = l.rows(3); r[2].Why != rtrWhyFit || r[2].Think != "" {
		t.Errorf("%+v", r[2])
	}
	if l.mem().Think[l.ida+"|s1|"].Off != 0 {
		t.Error("a trava contou como recusa do raciocínio")
	}
	// a forma mudou desde a medida: sem conta, o provedor decide
	n = l.a.n()
	c.extra = `"max_tokens":100,`
	if c.send(); l.a.n() == n {
		t.Error("travou com a medida de outra forma")
	}
}

// Depois de uma troca por falta de crédito, a trava olha o provedor novo; ela mesma nunca troca.
func TestClaudeRouterFitAfterSwitch(t *testing.T) {
	l, _, c := fitLab(t, 50_000)
	c.grow(160_000)
	c.send()
	l.a.set(rtrSays(402, `{"error":{"message":"insufficient credits"}}`))
	c.grow(20_000)
	if st, _ := c.send(); st != 200 || l.b.n() != 1 {
		t.Fatal(st, l.b.n())
	}
	c.grow(400_000) // o limite de Beta não é conhecido
	if st, _ := c.send(); st != 200 || l.b.n() != 2 {
		t.Fatal(st, l.b.n())
	}
}

func TestClaudeRouterFitAPI(t *testing.T) {
	l := newRtrLab(t)
	s := &server{hub: newHub(false)}
	post := func(body string) (int, rtrView) {
		r := httptest.NewRequest("POST", "/api/claude-studio/router/fit", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, r, "")
		var v rtrView
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	if c, _ := rtrLoad(); c.fit() != rtrFitCompact {
		t.Error("não vem ligada")
	}
	if st, v := post(`{"fit":"desligado"}`); st != 200 || v.Fit != rtrFitOff {
		t.Error(st, v.Fit)
	}
	if st, _ := post(`{"fit":"x"}`); st != 400 {
		t.Error(st)
	}
	if st, v := post(`{"fit":"compactar"}`); st != 200 || v.Fit != rtrFitCompact {
		t.Error(st, v.Fit)
	}
	_ = l
}

func TestClaudeRouterInputOf(t *testing.T) {
	for _, c := range [][4]int64{{100, 900, 50, 1050}, {1000, 900, 0, 1000}, {500, 0, 0, 500}, {0, 900, 0, 900}} {
		if got := rtrInputOf(&rtrRow{In: c[0], CacheR: c[1], CacheW: c[2]}); got != c[3] {
			t.Errorf("%v: %d", c, got)
		}
	}
}

func BenchmarkClaudeRouterFitShape(b *testing.B) {
	body := loopBig(0)
	b.SetBytes(int64(len(body)))
	for i := 0; i < b.N; i++ {
		rtrShapeOf(body)
	}
}
