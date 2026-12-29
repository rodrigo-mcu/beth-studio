package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	// as respostas de verdade que já apareceram
	rtrSilk402  = `{"type":"error","error":{"type":"billing_error","message":"You have used your plan's usage until %s."}}`
	rtrCheapRef = `{"type":"error","error":{"type":"invalid_request_error","message":"messages.4.content.0.tool_result.content.0: tool_reference blocks are not supported by this model"}}`
	rtrCheapImg = `{"type":"error","error":{"type":"invalid_request_error","message":"model deepseek-v4.1-flash-1214-uncensored does not support image input: is not supported"}}`
	rtrBadSign  = "{\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"messages.1.content.0: Invalid `signature` in `thinking` block\"}}"
	rtrSSEOK    = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\"}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
)

func rtrSays(status int, body string, h ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i+1 < len(h); i += 2 {
			w.Header().Set(h[i], h[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func rtrSSE(body string, end func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
		w.(http.Flusher).Flush()
		if end != nil {
			end(w, r)
		}
	}
}

func (l *rtrLab) auto(a rtrAuto) {
	l.t.Helper()
	cstMust(l.t, rtrChange(func(c *rtrCfg) error { c.Auto = a; return nil }))
}

// ask manda um pedido da conversa e diz quem respondeu ("a", "b", ou o texto do erro).
func (l *rtrLab) ask(session string, h ...string) (int, string) {
	l.t.Helper()
	na, nb := l.a.n(), l.b.n()
	st, out, _ := l.do("/v1/messages", `{"model":"flash","messages":[]}`, append([]string{"X-Claude-Code-Session-Id", session}, h...)...)
	if st == 200 {
		if l.b.n() > nb {
			return st, "b"
		} else if l.a.n() > na {
			return st, "a"
		}
	}
	return st, out
}

func (l *rtrLab) want(session, who string, h ...string) {
	l.t.Helper()
	if st, got := l.ask(session, h...); got != who {
		l.t.Fatalf("respondeu %d %q, queria %q", st, got, who)
	}
}

// later adianta o relógio da memória.
func (l *rtrLab) later(d time.Duration) {
	l.srv.proxy.mem.mu.Lock()
	defer l.srv.proxy.mem.mu.Unlock()
	was := l.srv.proxy.mem.now
	l.srv.proxy.mem.now = func() time.Time { return was().Add(d) }
}

func (l *rtrLab) mem() *rtrMemData { return rtrMemRead(l.dir) }

func (l *rtrLab) order(o rtrOrder) {
	l.t.Helper()
	b, _ := json.Marshal(o)
	if st, out, _ := l.do("/beth/memoria", string(b)); st != 204 {
		l.t.Fatalf("%d %s", st, out)
	}
}

func rtrSilkBody(until time.Time) string {
	return fmt.Sprintf(rtrSilk402, until.UTC().Format("2006-01-02T15:04:05.000Z"))
}

func TestClaudeRouterJudge(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	silk := time.Date(2027, 1, 16, 20, 15, 42, 0, time.UTC)
	for _, c := range []struct {
		status int
		body   string
		after  string
		want   rtrVerdict
	}{
		{402, `{"error":{"message":"You have used your plan's usage until 2027-01-16T20:15:42.000Z"}}`, "", rtrVerdict{"sem_credito", true, true, silk}},
		{402, `{"error":"x"}`, "", rtrVerdict{"sem_credito", true, true, time.Time{}}},
		{402, `{"error":{"message":"Quota for this model is over"}}`, "", rtrVerdict{"sem_credito", true, false, time.Time{}}},
		{402, `{"error":{"message":"no credits left for kimi-k3"}}`, "", rtrVerdict{"sem_credito", true, false, time.Time{}}},
		{400, `{"error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the API"}}`, "", rtrVerdict{"sem_credito", true, true, time.Time{}}},
		{429, `{"error":{"message":"insufficient balance"}}`, "", rtrVerdict{"sem_credito", true, true, time.Time{}}},
		{429, `{"error":{"message":"rate"}}`, "30", rtrVerdict{"limite", true, false, now.Add(30 * time.Second)}},
		{429, `{"error":{"message":"weekly limit"}}`, "7200", rtrVerdict{"sem_credito", true, true, now.Add(2 * time.Hour)}},
		{429, `{"error":{"message":"rate"}}`, "Tue, 29 Dec 2026 12:01:00 GMT", rtrVerdict{"limite", true, false, now.Add(time.Minute)}},
		{429, `{"error":{"message":"until 2099-01-01T00:00:00Z"}}`, "-3", rtrVerdict{"limite", true, false, time.Time{}}},
		{401, `{}`, "", rtrVerdict{"recusada", true, true, time.Time{}}},
		{404, `{"error":{"message":"model kimi-k3 not found"}}`, "", rtrVerdict{"modelo", true, false, time.Time{}}},
		{400, `{"error":{"code":"model_not_found","message":"x"}}`, "", rtrVerdict{"modelo", true, false, time.Time{}}},
		{529, `não é json`, "", rtrVerdict{"servidor", true, false, time.Time{}}},
		// o pedido é que foi recusado: não gira a lista
		{400, rtrCheapRef, "", rtrVerdict{Why: "formato"}},
		{400, rtrCheapImg, "", rtrVerdict{Why: "formato"}},
		{400, rtrBadSign, "", rtrVerdict{Why: "formato"}},
		{400, `{"error":{"message":"prompt is too long: 300000 tokens > 200000"}}`, "", rtrVerdict{Why: "formato"}},
		{400, `{"error":{"message":"bad field"},"request":{"text":"insufficient balance, model not found"}}`, "", rtrVerdict{Why: "formato"}},
		{403, `{"error":{"message":"blocked"}}`, "", rtrVerdict{Why: "recusada"}},
		{413, `{}`, "", rtrVerdict{Why: "formato"}},
	} {
		h := http.Header{}
		if c.after != "" {
			h.Set("Retry-After", c.after)
		}
		got := rtrJudge(c.status, h, []byte(c.body), "kimi-k3", now)
		if got.Why != c.want.Why || got.Out != c.want.Out || got.Account != c.want.Account || !got.Until.Equal(c.want.Until) {
			t.Errorf("%d %s\n%+v\nqueria %+v", c.status, c.body, got, c.want)
		}
	}
	if d := rtrRestFor(rtrVerdict{Why: "sem_credito"}, 40, now); d != 6*time.Hour {
		t.Error(d)
	}
	if d := rtrRestFor(rtrVerdict{Why: "servidor"}, 1, now); d != 2*time.Minute {
		t.Error(d)
	}
}

func TestClaudeRouterCreditSwitch(t *testing.T) {
	l := newRtrLab(t)
	l.want("s1", "a")
	until := time.Now().Add(18 * 24 * time.Hour)
	l.a.set(rtrSays(402, rtrSilkBody(until)))
	na := l.a.n()
	l.want("s1", "b") // o Claude não vê erro nenhum
	if _, b := l.b.last(); !strings.Contains(string(b), `"vend/flash-b"`) {
		t.Errorf("o nome do modelo não mudou: %s", b)
	}
	for i := 0; i < 3; i++ {
		l.want("s1", "b")
		l.want(fmt.Sprint("nova", i), "b")
	}
	if n := l.a.n() - na; n != 1 {
		t.Errorf("%d pedidos a quem está sem crédito", n)
	}
	d := l.mem()
	if len(d.Rests) != 1 || d.Rests[0].Model != "" || d.Rests[0].Until/1000 != until.Unix() || len(d.Events) != 1 {
		t.Fatalf("%+v", d)
	}
	e := d.Events[0]
	if e.Kind != "troca" || e.To != l.idb || e.Failed[0].Provider != l.ida || e.Failed[0].Why != "sem_credito" {
		t.Errorf("%+v", e)
	}
	// o descanso vale para a conta: outro modelo dela também espera
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models = append(c.Models, rtrModel{ID: "so-a", Name: "Só A", Routes: []rtrRoute{{Provider: l.ida, Model: "so-a"}, {Provider: l.idb, Model: "b2"}}})
		return nil
	}))
	na = l.a.n()
	if st, _, _ := l.do("/v1/messages", `{"model":"so-a"}`); st != 200 || l.a.n() != na {
		t.Error("o outro modelo da mesma conta foi tentado")
	}
	// sobrevive ao reinício, e a conversa continua onde estava
	l.restart()
	l.want("s1", "b")
	if l.a.n() != na {
		t.Error("o descanso se perdeu no reinício")
	}
	rows := l.rows(3)
	if r := rows[1]; r.Why != "sem_credito" || r.Provider != l.ida || r.Try != 0 || r.Switched || r.Status != 402 {
		t.Errorf("%+v", r)
	}
	if r := rows[2]; r.Why != "" || r.Provider != l.idb || r.Try != 2 || !r.Switched || r.From != l.ida || r.FromWhy != "sem_credito" || r.Used != "vend/flash-b" {
		t.Errorf("%+v", r)
	}
	if r := l.rows(5); r[3].Switched || !r[4].Switched || r[4].Try != 0 { // na conversa: já trocada; a nova começa fora do preferido
		t.Errorf("%+v\n%+v", r[3], r[4])
	}
	// a pessoa trocou a chave: o descanso era da anterior
	l.a.set(nil)
	_, err := cstSave(cstProvider{ID: l.ida, Name: "Alfa", BaseURL: l.a.URL, cstModels: cstModels{Main: "flash-a[1m]", Haiku: "so-a"}}, cstFakeA+"-2")
	cstMust(t, err)
	l.want("s9", "a")
	l.want("s1", "b")
}

func TestClaudeRouterBriefFailures(t *testing.T) {
	l := newRtrLab(t)
	l.want("s1", "a")
	// um tropeço só: repete no mesmo e a conversa não sai do lugar
	var n atomic.Int32
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(529)
			return
		}
		_, _ = io.WriteString(w, `{"type":"message","content":[]}`)
	})
	l.want("s1", "a")
	if d := l.mem(); len(d.Rests)+len(d.Events) != 0 {
		t.Errorf("%+v", d)
	}
	// falhou duas vezes: vai para o outro
	l.a.set(rtrSays(503, "x"))
	na := l.a.n()
	l.want("s1", "b")
	if l.a.n()-na != 2 {
		t.Errorf("%d tentativas", l.a.n()-na)
	}
	// só pedir para esperar 30 s não vale a repetição
	l.order(rtrOrder{Op: "tirar", Provider: l.ida, Back: true})
	l.a.set(rtrSays(429, `{}`, "Retry-After", "30"))
	na = l.a.n()
	l.want("s1", "b")
	d := l.mem()
	if l.a.n()-na != 1 || len(d.Rests) != 1 || d.Rests[0].Model != "flash-a" || d.Rests[0].Why != "limite" {
		t.Errorf("%d %+v", l.a.n()-na, d.Rests)
	}
	// fora do ar
	l.order(rtrOrder{Op: "tirar", Provider: l.ida, Back: true})
	l.a.Close()
	l.want("s2", "b")
	if d = l.mem(); d.Rests[0].Why != rtrWhyNet || d.Rests[0].Model != "" {
		t.Errorf("%+v", d.Rests)
	}
	// ninguém responde: o erro do último chega como veio, e o Claude repete sozinho
	l.b.set(rtrSays(529, `cheio`, "Retry-After", "1"))
	if st, out := l.ask("s2"); st != 529 || out != "cheio" {
		t.Errorf("%d %s", st, out)
	}
	if e := l.mem().Events; e[len(e)-1].Kind != "troca" {
		t.Errorf("avisou uma falha passageira sem troca: %+v", e[len(e)-1])
	}
	// "só tentar de novo": não troca nem põe em descanso
	l = newRtrLab(t)
	l.auto(rtrAuto{Limit: rtrRepeat})
	l.a.set(rtrSays(529, "x", "Retry-After", "2"))
	if st, _ := l.ask("s3"); st != 529 || l.b.n() != 0 || len(l.mem().Rests) != 0 {
		t.Errorf("%d %d", st, l.b.n())
	}
}

func TestClaudeRouterContentDoesNotRotate(t *testing.T) {
	l := newRtrLab(t)
	for _, b := range []string{rtrCheapRef, rtrCheapImg, rtrBadSign, `{"error":{"message":"prompt is too long"}}`} {
		l.a.set(rtrSays(400, b))
		if st, out := l.ask("s1"); st != 400 || out != b {
			t.Errorf("%d %s", st, out)
		}
	}
	// nome solto: a pessoa não pôs outros provedores na lista dele
	l.a.set(rtrSays(402, `{"error":"x"}`))
	rtrNoteList(l.idb, []rtrListed{{ID: "so-a"}}, nil, time.Now())
	if st, out, _ := l.do("/v1/messages", `{"model":"so-a"}`); st != 402 || out != `{"error":"x"}` {
		t.Errorf("%d %s", st, out)
	}
	// a contagem de tokens não troca nem põe ninguém em descanso
	if st, _, _ := l.do("/v1/messages/count_tokens", `{"model":"flash"}`); st != 402 {
		t.Error(st)
	}
	if l.b.n() != 0 || len(l.mem().Rests) != 0 {
		t.Errorf("%d pedidos ao outro, %+v", l.b.n(), l.mem())
	}
}

func TestClaudeRouterStaysAndComesBack(t *testing.T) {
	l := newRtrLab(t)
	l.want("s1", "a")
	l.a.set(rtrSays(402, `{}`))
	l.want("s1", "b")
	l.a.set(nil)
	l.later(16 * time.Minute) // o descanso acabou
	l.want("s1", "b")         // a conversa não perde o cache
	l.want("s1", "b", "X-Claude-Code-Agent-Id", "ag1")
	l.want("s2", "a") // a próxima conversa volta ao preferido
	l.want("s2", "a", "X-Claude-Code-Agent-Id", "ag1")
	if len(l.mem().Rests) != 0 {
		t.Error("respondeu e continuou em descanso")
	}
	l.auto(rtrAuto{Back: rtrBackNow})
	l.want("s1", "a")
	rows := l.rows(8)
	if r := rows[len(rows)-1]; !r.Switched || r.From != l.idb || r.FromWhy != rtrMovedBack {
		t.Errorf("%+v", r)
	}
	l.auto(rtrAuto{})
	// a pessoa muda a prioridade: vale no pedido seguinte de todas as conversas
	rtrSwapFirst(t)
	l.want("s1", "b")
	l.want("s2", "b")
	rtrSwapFirst(t)
	l.want("s1", "a")
	// falhar de novo logo depois é o mesmo acontecimento, e o descanso cresce
	l.a.set(rtrSays(402, `{}`))
	l.want("s1", "b")
	n := len(l.mem().Events)
	for i := 0; i < 3; i++ {
		l.later(7 * time.Hour / 2)
		l.want(fmt.Sprint("x", i), "b")
	}
	d := l.mem()
	if len(d.Events) != n || d.Rests[0].Tries < 2 {
		t.Errorf("%d avisos, %+v", len(d.Events)-n, d.Rests)
	}
}

func rtrSwapFirst(t *testing.T) {
	t.Helper()
	cstMust(t, rtrChange(func(c *rtrCfg) error { r := c.Models[0].Routes; r[0], r[1] = r[1], r[0]; return nil }))
}

func TestClaudeRouterAskAndStop(t *testing.T) {
	l := newRtrLab(t)
	l.auto(rtrAuto{Credit: rtrAsk})
	l.a.set(rtrSays(402, rtrSilkBody(time.Now().Add(48*time.Hour))))
	for i := 0; i < 3; i++ {
		st, out := l.ask("s1")
		if st != 400 || !strings.Contains(out, "Alfa está sem crédito") || !strings.Contains(out, "Escolha no Beth Studio quem continua com Flash") {
			t.Fatalf("%d %s", st, out)
		}
	}
	s, err := rtrSnapNow()
	cstMust(t, err)
	d := l.mem()
	asks := s.asks(d, time.Now())
	if l.b.n() != 0 || len(d.Events) != 1 || d.Events[0].Kind != "pergunta" || len(asks) != 1 || asks[0].From != l.ida || len(asks[0].Options) != 1 || asks[0].Options[0] != l.idb || asks[0].Until == 0 {
		t.Fatalf("%d %+v %+v", l.b.n(), d.Events, asks)
	}
	l.order(rtrOrder{Op: "escolha", Logical: "flash", To: l.idb})
	l.want("s1", "b")
	l.want("s2", "b")
	if len(s.asks(l.mem(), time.Now())) != 0 {
		t.Error("a pergunta continuou na tela")
	}
	// o escolhido também ficou sem crédito, e não há mais ninguém
	l.b.set(rtrSays(402, `{}`))
	if st, out := l.ask("s1"); st != 400 || !strings.Contains(out, "nenhum outro provedor") {
		t.Errorf("%d %s", st, out)
	}
	// o crédito voltou sem o Studio saber: quem é o único caminho é tentado assim mesmo
	l.b.set(nil)
	l.want("s1", "b")

	// parar e avisar, só neste modelo
	l = newRtrLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Auto = &rtrAuto{Credit: rtrStop}; return nil }))
	l.a.set(rtrSays(402, `{}`))
	for i := 0; i < 2; i++ {
		if st, out := l.ask("s1"); st != 400 || !strings.Contains(out, "Você pediu para parar") {
			t.Errorf("%d %s", st, out)
		}
	}
	if e := l.mem().Events; len(e) != 1 || e[0].Kind != "parou" || l.b.n() != 0 {
		t.Errorf("%+v %d", e, l.b.n())
	}
	l.a.set(nil)
	l.want("s1", "a")
	if len(l.mem().Rests) != 0 {
		t.Error("não saiu do descanso")
	}
}

func TestClaudeRouterOtherModel(t *testing.T) {
	l := newRtrLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes = c.Models[0].Routes[:1]
		c.Models = append(c.Models, rtrModel{ID: "glm", Name: "GLM", Routes: []rtrRoute{{Provider: l.idb, Model: "glm-b"}}})
		return nil
	}))
	l.a.set(rtrSays(402, `{}`))
	if st, out := l.ask("s1"); st != 400 || !strings.Contains(out, "nenhum outro provedor pode atender Flash") || l.b.n() != 0 {
		t.Fatalf("trocou de modelo sem ninguém pedir: %d %s", st, out)
	}
	l.auto(rtrAuto{Nobody: rtrOther, Other: "glm"})
	l.want("s1", "b")
	if _, b := l.b.last(); !strings.Contains(string(b), `"glm-b"`) {
		t.Errorf("%s", b)
	}
	rows := l.rows(2)
	if r := rows[len(rows)-1]; r.Logical != "flash" || r.Other != "glm" || !r.Switched {
		t.Errorf("%+v", r)
	}
	v, err := rtrState(context.Background())
	cstMust(t, err)
	if v.Models[0].Now != l.idb || v.Models[0].NowModel != "glm" || v.Auto.Nobody != rtrOther || len(v.Rests) != 1 || len(v.Rests[0].Models) != 1 {
		t.Errorf("%+v %+v", v.Models[0], v.Rests)
	}
	// o outro modelo foi apagado, ou é ele mesmo: não há outro
	c, _ := rtrLoad()
	c.Auto.Other = "sumiu"
	if a := c.auto(&c.Models[0]); a.Nobody != rtrStop {
		t.Errorf("%+v", a)
	}
	if rtrCleanAuto(&c, &rtrAuto{Nobody: rtrOther, Other: "FLASH"}, "flash") == nil || rtrCleanAuto(&c, &rtrAuto{Credit: "repetir"}, "") == nil {
		t.Error("aceitou opção inválida")
	}
}

func TestClaudeRouterModelGone(t *testing.T) {
	l := newRtrLab(t)
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		if _, b := l.a.last(); strings.Contains(string(b), "flash-a") {
			rtrSays(404, `{"error":{"message":"model flash-a not found"}}`)(w, r)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	})
	l.want("s1", "b")
	if st, _, _ := l.do("/v1/messages", `{"model":"so-a"}`); st != 200 {
		t.Errorf("tirou a conta toda: %d", st)
	}
	d := l.mem()
	if len(d.Rests) != 1 || d.Rests[0].Model != "flash-a" || d.Rests[0].Why != "modelo" {
		t.Fatalf("%+v", d.Rests)
	}
	// a lista foi lida de novo e o modelo está lá
	l.a.set(nil)
	rtrNoteList(l.ida, []rtrListed{{ID: "outro"}}, nil, time.Now().Add(5*time.Second))
	l.want("s2", "b")
	rtrNoteList(l.ida, []rtrListed{{ID: "flash-a"}}, nil, time.Now().Add(6*time.Second))
	l.want("s3", "a")
}

func TestClaudeRouterStreamSwitch(t *testing.T) {
	l := newRtrLab(t)
	l.b.set(rtrSSE(rtrSSEOK, nil))
	body := `{"model":"flash","stream":true}`
	reset := func() { l.order(rtrOrder{Op: "tirar", Provider: l.ida}) }
	for name, h := range map[string]http.HandlerFunc{
		"erro no primeiro evento": rtrSSE("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\"}}\n\n", nil),
		"crédito, com status 200": rtrSSE(": oi\n\ndata: {\"type\":\"error\",\"error\":{\"type\":\"billing_error\"}}\n\n", nil),
		"caiu sem mandar nada":    rtrSSE("", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
	} {
		reset()
		l.a.set(h)
		if st, out, _ := l.do("/v1/messages", body); st != 200 || out != rtrSSEOK {
			t.Errorf("%s: %d %q", name, st, out)
		}
	}
	// já começou: não troca, o erro é repassado, e o próximo pedido vai a outro
	reset()
	nb := l.b.n()
	mid := "data: {\"type\":\"message_start\"}\n\ndata: {\"type\":\"content_block_delta\"}\n\ndata: {\"type\":\"error\",\"error\":{\"type\":\"billing_error\"}}\n\n"
	l.a.set(rtrSSE(mid, nil))
	if _, out, _ := l.do("/v1/messages", body); out != mid || l.b.n() != nb {
		t.Errorf("%q", out)
	}
	if _, out, _ := l.do("/v1/messages", body); out != rtrSSEOK {
		t.Errorf("%q", out)
	}
	// não dá sinal de vida
	old := rtrHeadWait
	rtrHeadWait = 200 * time.Millisecond
	defer func() { rtrHeadWait = old }()
	reset()
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	t0 := time.Now()
	if st, out, _ := l.do("/v1/messages", body); st != 200 || out != rtrSSEOK || time.Since(t0) > 4*time.Second {
		t.Errorf("%d %q em %v", st, out, time.Since(t0))
	}
}

func TestClaudeRouterCancelDuringSwitch(t *testing.T) {
	l := newRtrLab(t)
	hit := make(chan bool, 9)
	l.a.set(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503); hit <- true })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-hit; time.Sleep(100 * time.Millisecond); cancel() }()
	if _, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", `{"model":"flash"}`)); err == nil {
		t.Fatal("não foi cancelado")
	}
	time.Sleep(1300 * time.Millisecond)
	if l.a.n() != 1 || l.b.n() != 0 {
		t.Errorf("continuou depois do cancelamento: %d %d", l.a.n(), l.b.n())
	}
}

func TestClaudeRouterTriesAreLimited(t *testing.T) {
	l := newRtrLab(t)
	ups := []*rtrUp{}
	var rs []rtrRoute
	for i := 0; i < 9; i++ {
		u := newRtrUp(t)
		u.set(rtrSays(402, `{}`))
		id, err := cstSave(cstProvider{Name: fmt.Sprint("P", i), BaseURL: u.URL, cstModels: cstModels{Main: "m"}}, cstFakeA)
		cstMust(t, err)
		ups, rs = append(ups, u), append(rs, rtrRoute{Provider: id, Model: "m"})
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes = rs; return nil }))
	if st, _ := l.ask("s"); st != 400 {
		t.Error(st)
	}
	n := 0
	for _, u := range ups {
		n += u.n()
	}
	if n != rtrMaxTries || len(l.mem().Events) != 1 {
		t.Errorf("%d tentativas, %d avisos", n, len(l.mem().Events))
	}
}

func TestClaudeRouterManyAtOnce(t *testing.T) {
	l := newRtrLab(t)
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		rtrSays(402, `{}`)(w, r)
	})
	var wg sync.WaitGroup
	var bad atomic.Int32
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := http.DefaultClient.Do(l.req(context.Background(), "/v1/messages", `{"model":"flash"}`, "X-Claude-Code-Session-Id", fmt.Sprint("s", i%5)))
			if err != nil {
				t.Log(err)
				bad.Add(1)
				return
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != 200 {
				t.Logf("%d %s", res.StatusCode, b)
				bad.Add(1)
			}
		}()
	}
	wg.Wait()
	d := l.mem()
	if bad.Load() != 0 || len(d.Events) != 1 || len(d.Rests) != 1 || d.Rests[0].Tries != 0 {
		t.Errorf("%d erros, %+v", bad.Load(), d)
	}
	for k, s := range d.Sticks {
		if s.Provider != l.idb {
			t.Errorf("%s ficou em %s", k, s.Provider)
		}
	}
}

// Dois processos (a versão que sai e a que entra) com a mesma memória.
func TestClaudeRouterTwoVersionsShareMemory(t *testing.T) {
	l := newRtrLab(t)
	old := l.srv.proxy.mem
	l.a.set(rtrSays(402, `{}`))
	l.restart()
	l.want("s1", "b")
	s := l.srv.load.get()
	if p := old.pick(s, "flash", "s1", nil); p.T == nil || p.T.P.ID != l.idb {
		t.Errorf("a versão antiga não viu: %+v", p)
	}
	old.order(rtrOrder{Op: "tirar", Provider: l.ida, Back: true})
	l.a.set(nil)
	l.want("s1", "a")
	// ilegível: começa do zero, sem parar
	cstMust(t, os.WriteFile(rtrMemPath(l.dir), []byte("{"), 0o600))
	l.want("s1", "a")
	l.want("s4", "a")
}

func TestClaudeRouterStudioSide(t *testing.T) {
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	ctx := context.Background()
	a, b := newRtrUp(t), newRtrUp(t)
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), `{}`)
	ida, err := cstSave(cstProvider{Name: "Alfa", BaseURL: a.URL, cstModels: cstModels{Main: "flash-a"}}, cstFakeA)
	cstMust(t, err)
	idb, err := cstSave(cstProvider{Name: "Beta", BaseURL: b.URL, cstModels: cstModels{Main: "flash-b"}}, cstFakeB)
	cstMust(t, err)
	oldNotice, oldURLs := rtrNotice, cstBalanceURLs
	var notes []string
	rtrNotice = func(_, text string) { notes = append(notes, text) }
	money := "10"
	bal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"balanceUsd":`+money+`}`) }))
	cstBalanceURLs = func(p cstProvider) []string {
		if p.ID == ida {
			return []string{bal.URL}
		}
		return nil
	}
	rtrTold.at = 0
	t.Cleanup(func() { bal.Close(); rtrNotice, cstBalanceURLs, rtrTold.at = oldNotice, oldURLs, 0 })
	s := &server{hub: newHub(false)}
	call := func(path, body string) (int, rtrView, string) {
		r := httptest.NewRequest("POST", "/api/claude-studio/router"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, r, "")
		var v rtrView
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v, w.Body.String()
	}
	st, v, raw := call("/on", `{}`)
	if st != 200 || v.Auto.Credit != rtrSwitch || v.Auto.Limit != rtrSwitch || v.Auto.Nobody != rtrStop || v.Auto.Back != rtrBackNew || v.Rests == nil || v.Asks == nil {
		t.Fatalf("%d %s", st, raw)
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models = []rtrModel{{ID: "flash", Name: "Flash", Routes: []rtrRoute{{Provider: ida, Model: "flash-a"}, {Provider: idb, Model: "flash-b"}}}}
		return nil
	}))
	token, _ := secrets.get(rtrTokenKey, nil)
	ask := func() int {
		r, _ := http.NewRequest("POST", rtrBase(v.Port)+"/v1/messages", strings.NewReader(`{"model":"flash"}`))
		r.Header.Set("X-Api-Key", token)
		r.Header.Set("X-Claude-Code-Session-Id", "s1")
		res, err := rtrLocal.Do(r)
		cstMust(t, err)
		res.Body.Close()
		return res.StatusCode
	}
	tick := func() {
		rtrWatchMem(ctx)
		time.Sleep(50 * time.Millisecond)
		rtrBalancing.Lock() // a consulta do saldo terminou
		rtrBalancing.Unlock()
	}
	// um aviso por acontecimento, com de onde, para onde e por quê
	a.set(rtrSays(402, `{}`))
	for i := 0; i < 3; i++ {
		if ask() != 200 {
			t.Fatal("o Claude viu o erro")
		}
		tick()
	}
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "Alfa está sem crédito ou sem cota (nova tentativa ") || !strings.HasSuffix(notes[0], "Flash agora é atendido por Beta.") {
		t.Fatalf("%q", notes)
	}
	rtrTold.at = 0 // o Studio reabriu
	if tick(); len(notes) != 1 {
		t.Errorf("repetiu depois de reabrir: %q", notes)
	}
	// "Tentar agora" sem crédito: continua em descanso, com o motivo
	if st, _, raw = call("/wake", `{"provider":"`+ida+`","name":""}`); st != 400 || !strings.Contains(raw, "Alfa ainda não atende") {
		t.Errorf("%d %s", st, raw)
	}
	_, v, _ = call("/auto", `{"auto":{}}`)
	if len(v.Rests) != 1 || v.Rests[0].Provider != ida || v.Rests[0].Model != "" || v.Rests[0].Models[0] != "flash" || v.Models[0].Now != idb || len(v.News) != 1 {
		t.Fatalf("%+v", v)
	}
	// o saldo subiu
	cstBalances.Lock()
	cstBalances.m = map[string]cstBalance{}
	cstBalances.Unlock()
	money = "25.5"
	if tick(); len(rtrMemRead(dataDir()).Rests) != 0 {
		t.Errorf("o saldo voltou e ele continua em descanso: %+v", rtrMemRead(dataDir()).Rests)
	}
	// "Tentar agora" com crédito: volta, com a conversa
	if ask() != 200 {
		t.Error("a conversa parou")
	}
	rtrMust204(t, v.Port, token, rtrOrder{Op: "tirar", Provider: ida, Back: true})
	ask()
	a.set(nil)
	if st, v, raw = call("/wake", `{"provider":"`+ida+`","name":""}`); st != 200 || len(v.Rests) != 0 {
		t.Errorf("%d %s", st, raw)
	}
	n := a.n()
	if ask(); a.n() != n+1 {
		t.Error("a conversa não voltou")
	}
	// perguntar: a escolha aparece e é respondida pela tela
	if st, v, raw = call("/auto", `{"auto":{"credit":"perguntar"}}`); st != 200 || v.Auto.Credit != rtrAsk || v.Models[0].Rule.Credit != rtrAsk {
		t.Fatalf("%d %s", st, raw)
	}
	a.set(rtrSays(402, `{}`))
	if ask() != 400 {
		t.Error("não perguntou")
	}
	if tick(); !strings.Contains(notes[len(notes)-1], "Escolha quem continua com Flash") {
		t.Errorf("%q", notes)
	}
	if _, v, _ = call("/auto", `{"auto":{"credit":"perguntar"}}`); len(v.Asks) != 1 || v.Models[0].Now != "" {
		t.Fatalf("%+v", v)
	}
	if st, _, _ = call("/answer", `{"id":"flash","provider":"`+ida+`"}`); st != 400 {
		t.Error("aceitou quem está sem crédito")
	}
	if st, v, raw = call("/answer", `{"id":"flash","provider":"`+idb+`"}`); st != 200 || len(v.Asks) != 0 || v.Models[0].Now != idb || ask() != 200 {
		t.Errorf("%d %s", st, raw)
	}
	// as opções de um modelo
	m := v.Models[0].rtrModel
	m.Auto = &rtrAuto{Credit: rtrStop}
	j, _ := json.Marshal(map[string]any{"model": m})
	if st, v, raw = call("/model", string(j)); st != 200 || v.Models[0].Rule.Credit != rtrStop || v.Auto.Credit != rtrAsk {
		t.Errorf("%d %s", st, raw)
	}
	for _, bad := range []string{`{}`, `{"auto":{"credit":"x"}}`, `{"auto":{"nobody":"outro"}}`, `{"auto":{"nobody":"outro","other":"nada"}}`} {
		if st, _, _ := call("/auto", bad); st != 400 {
			t.Errorf("aceitou %s", bad)
		}
	}
	// o teste do cartão do provedor passou: sai do descanso
	a.set(nil)
	p, _ := cst.provider(ida)
	if r := cstTestProvider(ctx, p, cstSides(ctx)[0]); !r.OK || len(rtrMemRead(dataDir()).Rests) != 0 {
		t.Errorf("%+v %+v", r, rtrMemRead(dataDir()).Rests)
	}
	if st, _, raw = call("/off", `{}`); st != 200 {
		t.Error(raw)
	}
}

func rtrMust204(t *testing.T, port int, token string, o rtrOrder) {
	t.Helper()
	cstMust(t, rtrTell(context.Background(), port, token, o))
}

func TestClaudeRouterMacAndLinux(t *testing.T) {
	mac := "/Applications/Beth Studio.app/Contents/MacOS/"
	if p := rtrToolIn(mac+"Beth Studio", func(p string) bool { return p == mac+"bethstudio-tool" }); p != mac+"bethstudio-tool" {
		t.Error(p)
	}
	if p := rtrToolIn("/home/x/bethstudio/bin/bethstudio-web", func(string) bool { return false }); p != "/home/x/bethstudio/bin/bethstudio-web" {
		t.Error(p)
	}
	// o lado do Mac e do Linux: 127.0.0.1, e o token num arquivo do perfil
	c := rtrCfg{Port: 18995, TokenRev: 2}
	s := cstSide{ID: "local", Kind: "local", Home: "/Users/ana", Profile: cstProfileOwn}
	if u, err := rtrURL(c, s); err != nil || u != "http://127.0.0.1:18995" {
		t.Error(u, err)
	}
	if h, err := rtrHelperFor(c, s); err != nil || h != "cat '/Users/ana/.claude-studio/beth-studio/router.key' #r2" {
		t.Error(h, err)
	}
	for body, want := range map[string]float64{`{"balanceUsd":3.5,"plan":{"remaining":2}}`: 5.5, `{"data":{"available_balance":"7"}}`: 7} {
		if v := cstBalanceValue("", []byte(body)); v == nil || *v != want {
			t.Errorf("%s: %v", body, v)
		}
	}
	if v := cstBalanceValue("compute-cheap", []byte(`{"wallet":{"spendableNanocredits":"2500000000"}}`)); v == nil || *v != 2.5 {
		t.Error(v)
	}
	if cstBalanceValue("", []byte(`{"x":1}`)) != nil {
		t.Error("inventou um saldo")
	}
}
