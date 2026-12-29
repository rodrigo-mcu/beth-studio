package main

// A recusa do raciocínio e a recuperação dela (claude_router_think.go), com servidores falsos.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func thinkOf(sign string) lm {
	return lm{"type": "thinking", "thinking": "", "signature": sign}
}

func thinkBody(ms []lm, max int) string {
	return fmt.Sprintf(`{"model":"flash","max_tokens":%d,"thinking":{"type":"adaptive"},"messages":%s}`, max, loopJSON(ms))
}

// thinkUp: um servidor que confere o histórico só com "enabled".
type thinkUp struct {
	mu    sync.Mutex
	seen  []string
	n     int
	check func(b string) string // o motivo da recusa; vazio = aceita
}

func (u *thinkUp) take() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.seen
	u.seen = nil
	return s
}

func (u *thinkUp) serve(l *rtrLab) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, raw := l.a.last()
		b := string(raw)
		u.mu.Lock()
		u.seen = append(u.seen, b)
		u.n++
		n := u.n
		u.mu.Unlock()
		if why := u.check(b); why != "" {
			e, _ := json.Marshal(lm{"type": "error", "error": lm{"type": "invalid_request_error", "message": why}})
			rtrSays(400, string(e))(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, d := range []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":5}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"daqui-%d"}}`, n),
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, "event: x\ndata: "+d+"\n\n")
		}
	}
}

func thinkLog(l *rtrLab) string {
	b, _ := os.ReadFile(filepath.Join(l.dir, rtrDirName, "router.log"))
	return string(b)
}

func thinkLab(t *testing.T, check func(string) string) (*rtrLab, *thinkUp) {
	l := newRtrLab(t)
	fixedCatalog(t, l.a.URL)
	l.srv.proxy.logf = rtrLogger(l.dir)
	u := &thinkUp{check: check}
	l.a.set(u.serve(l))
	return l, u
}

// Hipótese 1: com "enabled", o servidor confere a assinatura de cada bloco do histórico.
func TestClaudeRouterThinkForeignBlocks(t *testing.T) {
	l, u := thinkLab(t, func(b string) string {
		var q struct {
			Messages []struct{ Content json.RawMessage }
		}
		_ = json.Unmarshal([]byte(b), &q)
		for i, m := range q.Messages {
			if s := string(m.Content); s == "[]" || s == `""` {
				return "mensagem vazia"
			}
			if strings.Contains(b, `"enabled"`) && strings.Contains(string(m.Content), "de-outro") {
				return fmt.Sprintf("messages.%d.content.0: Invalid `signature` in `thinking` block near 'o paciente Fulano' (key %s)", i, cstFakeA)
			}
		}
		return ""
	})
	ms := []lm{loopPerson("o paciente Fulano"),
		loopMsg("assistant", thinkOf("de-outro-1"), loopUse("t1", "Bash", lm{"command": "ls"})), loopMsg("user", loopRes("t1", "x")),
		loopMsg("assistant", thinkOf("de-outro-2")), // só o bloco: ficaria vazia
		loopMsg("user", loopText("segue")),
		loopMsg("assistant", thinkOf("de-outro-3"), loopText("  ")),
		loopPerson("de novo")}
	send := func(h ...string) {
		t.Helper()
		if st, out, _ := l.do("/v1/messages", thinkBody(ms, 32000), append([]string{"X-Claude-Code-Session-Id", "s1"}, h...)...); st != 200 {
			t.Fatal(st, out)
		}
	}
	send()
	seen := u.take()
	if len(seen) != 2 || !strings.Contains(seen[1], `"enabled"`) || strings.Contains(seen[1], "de-outro") || strings.Count(seen[1], "(no content)") != 2 {
		t.Fatalf("%q", seen)
	}
	// o resto fica byte a byte
	b := func(n int) string {
		return fmt.Sprintf(`{"signature":"de-outro-%d","thinking":"","type":"thinking"}`, n)
	}
	const blank = `{"text":"  ","type":"text"}`
	if want := strings.NewReplacer(b(1)+",", "", b(2), `{"type":"text","text":"(no content)"}`, b(3)+","+blank, `{"type":"text","text":"(no content)"}`).Replace(seen[0]); seen[1] != want {
		t.Fatalf("%s\n%s", seen[1], want)
	}
	first := seen[1]
	log := thinkLog(l)
	for _, bad := range []string{"Fulano", "paciente", cstFakeA, "de-outro"} {
		if strings.Contains(log, bad) {
			t.Errorf("%q foi ao log: %s", bad, log)
		}
	}
	for _, want := range []string{"status=400", "messages.1.content.0", "Invalid `signature` in `thinking` block", "blocos=3 deste_provedor=0", "forma=sem_antigos blocos_tirados=3"} {
		if !strings.Contains(log, want) {
			t.Errorf("falta %q no log: %s", want, log)
		}
	}
	// os pedidos seguintes vão direto, com o mesmo começo (cache) e com os blocos novos deste servidor
	prev := first
	for i := 1; i <= 3; i++ {
		id := fmt.Sprint("n", i)
		ms = append(ms, loopMsg("assistant", thinkOf(fmt.Sprintf("daqui-%d", i+1)), loopUse(id, "Bash", lm{"command": id})), loopMsg("user", loopRes(id, "y")))
		if i == 2 { // o Router reiniciou no meio
			l.restart()
		}
		send()
		if seen = u.take(); len(seen) != 1 {
			t.Fatalf("repetiu a recusa: %d", len(seen))
		}
		if !strings.HasPrefix(seen[0], strings.TrimSuffix(prev, "]}")) || strings.Count(seen[0], "daqui-") != i {
			t.Fatalf("o corpo não é estável:\n%s\n%s", prev, seen[0])
		}
		prev = seen[0]
	}
	// depois do /compact o corte não existe mais, e nada sai
	ms = []lm{loopPerson("resumo"), loopMsg("assistant", thinkOf("daqui-9"), loopText("a")), loopPerson("b")}
	send()
	if seen = u.take(); len(seen) != 1 || !strings.Contains(seen[0], "daqui-9") {
		t.Fatalf("%q", seen)
	}
	got := []string{}
	for _, r := range l.rows(5) {
		got = append(got, r.Think)
	}
	if fmt.Sprint(got) != "[sem_antigos sem_antigos sem_antigos sem_antigos ligado]" {
		t.Error(got)
	}
}

// O turno em andamento: ficam os blocos que são deste servidor, que ele pode exigir com as ferramentas.
func TestClaudeRouterThinkKeepsOwn(t *testing.T) {
	ms := []lm{loopPerson("a"),
		loopMsg("assistant", thinkOf("meu-velho"), loopText("x")), loopPerson("b"),
		loopMsg("assistant", thinkOf("meu-1"), loopUse("t1", "Bash", lm{})), loopMsg("user", loopRes("t1", "x")),
		loopMsg("assistant", thinkOf("alheio"), loopUse("t2", "Bash", lm{})), loopMsg("user", loopRes("t2", "x")),
		loopMsg("assistant", thinkOf("meu-2"), loopUse("t3", "Bash", lm{})), loopMsg("user", loopRes("t3", "x"))}
	mine := map[string]bool{rtrSignOf("meu-velho"): true, rtrSignOf("meu-1"): true, rtrSignOf("meu-2"): true}
	own := func(s string) bool { return mine[s] }
	left := func(f rtrThink) (out []string) {
		b, _, ok := rtrFixThinking([]byte(thinkBody(ms, 32000)), f)
		if !ok || !json.Valid(b) {
			t.Fatalf("%v %s", ok, b)
		}
		for _, s := range []string{"meu-velho", "meu-1", "alheio", "meu-2"} {
			if strings.Contains(string(b), s) {
				out = append(out, s)
			}
		}
		return out
	}
	f, ok := rtrThink{}.next([]byte(thinkBody(ms, 32000)), false, own)
	if got := left(f); !ok || fmt.Sprint(got) != "[meu-1 meu-2]" {
		t.Errorf("%v %v", ok, got)
	}
	// todos deste servidor: saem só os dos turnos anteriores
	mine[rtrSignOf("alheio")] = true
	f, ok = rtrThink{}.next([]byte(thinkBody(ms, 32000)), false, own)
	if got := left(f); !ok || fmt.Sprint(got) != "[meu-1 alheio meu-2]" {
		t.Errorf("%v %v", ok, got)
	}
	// nada mais a tirar: não há segunda forma
	if _, ok = f.next([]byte(thinkBody(ms, 32000)), false, own); ok {
		t.Error("tentaria o mesmo corpo de novo")
	}
	// redacted_thinking é reconhecido pelo conteúdo cifrado
	ms = []lm{loopPerson("a"), loopMsg("assistant", lm{"type": "redacted_thinking", "data": "alheio"}, loopText("x")), loopPerson("b")}
	f, ok = rtrThink{}.next([]byte(thinkBody(ms, 32000)), false, func(string) bool { return false })
	if got := left(f); !ok || len(got) != 0 {
		t.Errorf("%v %v", ok, got)
	}
}

// Hipótese 2: a conversa, a resposta e o raciocínio não cabem juntos.
func TestClaudeRouterThinkTooBig(t *testing.T) {
	const limit = 40_000
	l, u := thinkLab(t, func(b string) string {
		var q struct {
			Max      int `json:"max_tokens"`
			Thinking struct {
				Budget int `json:"budget_tokens"`
			}
		}
		_ = json.Unmarshal([]byte(b), &q)
		if n := len(b) + q.Thinking.Budget; n > limit {
			return fmt.Sprintf("This model's maximum context length is %d tokens. However, you requested %d tokens", limit, n)
		}
		return ""
	})
	ms := []lm{loopPerson(strings.Repeat("a", 35_000)), loopMsg("assistant", thinkOf("de-outro"), loopText("x")), loopPerson("b")}
	send := func() []string {
		t.Helper()
		if st, out, _ := l.do("/v1/messages", thinkBody(ms, 32000), "X-Claude-Code-Session-Id", "s1"); st != 200 {
			t.Fatal(st, out)
		}
		return u.take()
	}
	seen := send()
	if len(seen) != 2 || !strings.Contains(seen[1], `"budget_tokens":1024`) || !strings.Contains(seen[1], "de-outro") {
		t.Fatalf("%d", len(seen))
	}
	if log := thinkLog(l); !strings.Contains(log, "tamanho=true") || !strings.Contains(log, "maximum context length is 40000 tokens") {
		t.Error(log)
	}
	if seen = send(); len(seen) != 1 || !strings.Contains(seen[0], `"budget_tokens":1024`) {
		t.Fatalf("%d", len(seen))
	}
	ms[0] = loopPerson("resumo") // encolheu: o limite normal volta
	if seen = send(); len(seen) != 1 || !strings.Contains(seen[0], `"budget_tokens":8192`) {
		t.Fatalf("%q", seen)
	}
	if r := l.rows(3); r[0].Think != rtrThinkLow || r[1].Think != rtrThinkLow || r[2].Think != rtrThinkOn {
		t.Errorf("%+v", r)
	}
}

// O caso real de 29/12: com "enabled" o servidor conta também os blocos antigos, e só o histórico já
// passa do limite.
func TestClaudeRouterThinkPromptTooLong(t *testing.T) {
	l, u := thinkLab(t, func(b string) string {
		if n := strings.Count(b, `"de-outro-`); strings.Contains(b, `"enabled"`) && n > 0 {
			return fmt.Sprintf("prompt is too long: %d tokens > 1048447 maximum", 1_048_447+n)
		}
		return ""
	})
	ms := []lm{loopPerson("a")}
	for i := range 5 {
		ms = append(ms, loopMsg("assistant", thinkOf(fmt.Sprint("de-outro-", i)), loopText("x")), loopPerson("b"))
	}
	for i, sent := range []int{2, 1} { // a segunda vez já vai na forma aceita
		if st, out, _ := l.do("/v1/messages", thinkBody(ms, 32000), "X-Claude-Code-Session-Id", "s1"); st != 200 {
			t.Fatal(st, out)
		}
		seen := u.take()
		if last := seen[len(seen)-1]; len(seen) != sent || !strings.Contains(last, `"budget_tokens":8192`) || strings.Contains(last, "de-outro-") {
			t.Errorf("%d: %d envios, %s", i, len(seen), last)
		}
	}
	if log := thinkLog(l); !strings.Contains(log, "prompt is too long: 1048452 tokens > 1048447 maximum") {
		t.Error(log)
	}
	if r := l.rows(2); r[0].Think != rtrThinkCut || r[1].Think != rtrThinkCut || r[1].Thought == nil || !*r[1].Thought {
		t.Errorf("%+v", r)
	}
}

func TestClaudeRouterThinkBackoff(t *testing.T) {
	l := newRtrLab(t)
	m := l.srv.proxy.mem
	m.setThink("p|s|", rtrThink{Cut: "x"})
	for _, d := range []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 4 * time.Hour} {
		m.thinkOff("p|s|", 900)
		l.later(d - time.Minute)
		if _, off := m.thinkForm("p|s|", 900); !off {
			t.Errorf("antes de %v", d)
		}
		l.later(2 * time.Minute)
		if f, off := m.thinkForm("p|s|", 900); off || f.Cut != "x" {
			t.Errorf("depois de %v: %+v", d, f)
		}
	}
	m.thinkOff("p|s|", 900) // encolheu, como depois do /compact: tenta já
	if f, off := m.thinkForm("p|s|", 500); off || f.Tries != 0 || f.Cut != "x" {
		t.Errorf("%+v", f)
	}
	l.later(rtrThinkAge + time.Hour)
	m.setThink("p|outra|", rtrThink{})
	if d := l.mem(); len(d.Think) != 1 {
		t.Errorf("%+v", d.Think)
	}
}

func TestClaudeRouterCleanErr(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"Senha do cofre: Tulipa99 joao@exemplo.com, telefone 5551999998888 ação 481516"}]}`)
	for in, want := range map[string]string{
		"messages.3.content.0.thinking.signature: Field required":               "messages.3.content.0.thinking.signature: Field required",
		"max_tokens (32000) + input (1040000) exceeds the limit of 1048576":     "max_tokens (32000) + input (1040000) exceeds the limit of 1048576",
		"invalid text: Senha do cofre: TULIPA99 joao@exemplo.com 5551999998888": "invalid text: …",
		"bad key " + cstFakeA + " and " + cstFakeA[:len(cstFakeA)-3]:            "bad key … and …",
		"unknown field `reasoning_content`, token limit 'Projeto Secreto'":      "unknown field `reasoning_content`, token limit '…'",
		"see https://x.test/a?k=1 for org_ab12cd at C:\\Users\\z":               "see … for … at …",
		"messages[481].content.12: Senha 481516 (900123 tokens)":                "messages[481].content.12: … (900123 tokens)",
		"decode: ação": "decode: …",
	} {
		if got := rtrCleanErr(in, body, cstFakeA); got != want {
			t.Errorf("%q\n%q, queria %q", in, got, want)
		}
	}
	if got := rtrCleanErr(strings.Repeat("field required ", 500), nil); len([]rune(got)) > 301 {
		t.Error(len(got))
	}
}

// a leitura de medidas gravadas antes dos nomes novos
func TestClaudeRouterThinkOldRows(t *testing.T) {
	for in, want := range map[string]string{`{"at":1,"think":"recusado","thought":false}`: rtrThinkRefused, `{"at":1}`: "", `{"at":1,"think":"ligado"}`: rtrThinkOn} {
		var r rtrRow
		if err := json.Unmarshal([]byte(in), &r); err != nil || r.Think != want {
			t.Errorf("%s: %v %+v", in, err, r)
		}
	}
}

// ~5,5 MB com 710 blocos antigos, como a conversa que foi recusada.
func BenchmarkClaudeRouterThinkCut(b *testing.B) {
	ms := []lm{loopPerson("oi")}
	for i := 0; i < 1000; i++ {
		x := loopTurn(i, fmt.Sprint("cat ", i), strings.Repeat("linha \"de\" código\n", 200))
		if i < 710 {
			x[0]["content"] = append([]lm{thinkOf(strings.Repeat("s", 1000) + fmt.Sprint(i))}, x[0]["content"].([]lm)...)
		}
		ms = append(ms, x...)
	}
	body := []byte(thinkBody(ms, 32000))
	f, ok := rtrThink{}.next(body, false, func(string) bool { return false })
	if !ok {
		b.Fatal()
	}
	for name, form := range map[string]rtrThink{"ligado": {}, "sem_antigos": f} {
		b.Run(fmt.Sprintf("%s/MB=%.1f", name, float64(len(body))/1e6), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, n, ok := rtrFixThinking(body, form); !ok || (n == 710) != (form.Cut != "") {
					b.Fatal(n, ok)
				}
			}
		})
	}
	b.Run("escolher a forma", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			rtrThink{}.next(body, false, func(string) bool { return false })
		}
	})
	why := "messages.1.content.0: Invalid signature for the conversation of someone else entirely"
	b.Run("limpar o motivo", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			rtrCleanErr(why, body)
		}
	})
}
