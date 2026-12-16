package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func freshTyping(t *testing.T) {
	t.Helper()
	old := typing
	typing = &typingMeter{}
	t.Cleanup(func() { typing = old })
}

func TestTypingMeterOffRecordsNothing(t *testing.T) {
	freshTyping(t)
	now := time.Now()
	typing.keyWritten(3, now, now)
	if typing.screen(3, 100, now) {
		t.Fatal("desligada, nenhuma tela é eco")
	}
	typing.setOn(true, now)
	g := typing.take(now)
	if g.Input.N != 0 || g.Trip.N != 0 || len(g.Top) != 0 {
		t.Fatalf("desligada não mede: %+v", g)
	}
}

func TestTypingMeterKeyToEcho(t *testing.T) {
	freshTyping(t)
	t0 := time.Now()
	typing.setOn(true, t0)
	typing.keyWritten(3, t0, t0.Add(2*time.Millisecond))
	typing.keyWritten(3, t0.Add(5*time.Millisecond), t0.Add(6*time.Millisecond)) // ainda sem eco: não reinicia
	if typing.screen(5, 4000, t0.Add(8*time.Millisecond)) {
		t.Fatal("tela de outro terminal não é eco")
	}
	if !typing.screen(3, 1000, t0.Add(12*time.Millisecond)) {
		t.Fatal("a tela seguinte do terminal é o eco")
	}
	if typing.screen(3, 1000, t0.Add(40*time.Millisecond)) {
		t.Fatal("só a primeira tela depois da tecla")
	}
	g := typing.take(t0.Add(time.Second))
	if g.Input.N != 2 || g.Input.Max != 2 {
		t.Fatalf("entrada: %+v", g.Input)
	}
	if g.Trip.N != 1 || g.Trip.P50 != 10 {
		t.Fatalf("ida e volta conta da primeira tecla escrita: %+v", g.Trip)
	}
	if len(g.Top) != 2 || g.Top[0].Pane != 5 || g.Top[0].Bytes != 4000 || g.Top[1].Screens != 2 {
		t.Fatalf("quem despejou: %+v", g.Top)
	}
	if g2 := typing.take(t0.Add(2 * time.Second)); g2.Input.N != 0 || len(g2.Top) != 0 {
		t.Fatalf("take zera o período: %+v", g2)
	}
}

func TestTypingMeterNoEchoAfterGiveUp(t *testing.T) {
	freshTyping(t)
	t0 := time.Now()
	typing.setOn(true, t0)
	typing.keyWritten(1, t0, t0)
	if g := typing.take(t0.Add(time.Second)); g.NoEcho != 0 {
		t.Fatalf("1 s ainda espera: %+v", g)
	}
	if g := typing.take(t0.Add(4 * time.Second)); g.NoEcho != 1 {
		t.Fatalf("3 s sem tela: sem eco: %+v", g)
	}
}

func TestTypingMeterEchoOutOnlyForMarkedMessage(t *testing.T) {
	freshTyping(t)
	typing.setOn(true, time.Now())
	c := &client{out: make(chan []byte, 8)}
	other := []byte(`{"ev":"screen","pane_id":5}`)
	echo := []byte(`{"ev":"screen","pane_id":3}`)
	c.out <- other
	c.markEcho(echo, time.Now().Add(-7*time.Millisecond))
	c.echoWritten(other)
	if g := typing.take(time.Now()); g.Out.N != 0 || g.QueueMax != 1 {
		t.Fatalf("outra mensagem não mede; fila tinha 1: %+v", g)
	}
	c.markEcho(echo, time.Now().Add(-7*time.Millisecond))
	c.echoWritten(echo)
	c.echoWritten(echo) // a mesma marca só conta uma vez
	g := typing.take(time.Now())
	if g.Out.N != 1 || g.Out.P50 < 7 {
		t.Fatalf("saída do eco: %+v", g.Out)
	}
}

func TestTypingReportIsReadable(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	p := &typingPage{
		WindowS: 60, Keys: 40, Total: typingStats{N: 40, P50: 12, P95: 48, Max: 210},
		LongCount: 3, LongMs: 400, LongMax: 190, Renderer: "webgl",
		Worst: []typingPageWorst{{At: now.UnixMilli(), Pane: 3, Total: 210, Input: 0.4, Wait: 20, Draw: 190, LongMs: 180,
			Top: []paneDump{{Pane: 7, Bytes: 3 << 20, Screens: 60}}}},
	}
	g := typingGo{Trip: typingStats{N: 40, P50: 8, P95: 30, Max: 90}, QueueMax: 4, Top: []paneDump{{Pane: 7, Bytes: 50 << 20, Screens: 1800}}}
	txt := typingReport(now, p, g)
	for _, want := range []string{
		"Medição da digitação (60 s)",
		"tecla → tela desenhada: p50 12, p95 48, máx 210 ms (40)",
		"3 tarefas longas",
		"desenho: webgl",
		"ida e volta na ponte (ponte + host + programa): p50 8,0, p95 30, máx 90 ms",
		"terminal 7 50,0 MB (1800 telas)",
		"10:00:00 210 ms no terminal 3",
		"despejando nos 2 s antes: terminal 7 3,0 MB",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("falta %q em:\n%s", want, txt)
		}
	}
}

func TestTypingMeterAPIWritesLog(t *testing.T) {
	freshTyping(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/typing-meter", strings.NewReader(body))
		w := httptest.NewRecorder()
		serveTypingMeter(w, r)
		return w
	}
	if w := post(`{"on":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"on":true`) {
		t.Fatalf("ligar: %d %s", w.Code, w.Body)
	}
	if w := post(`{"on":true,"page":{"window_s":60,"keys":2,"total":{"n":2,"p50":5,"p95":9,"max":9}}}`); !strings.Contains(w.Body.String(), "Medição da digitação") {
		t.Fatalf("resumo: %s", w.Body)
	}
	if w := post(`{"on":false}`); !strings.Contains(w.Body.String(), `"on":false`) {
		t.Fatalf("desligar: %s", w.Body)
	}
	if typing.active() {
		t.Fatal("desligou")
	}
	raw, err := os.ReadFile(typingLogPath())
	b := string(raw)
	if err != nil || !strings.Contains(b, "tecla → tela desenhada: p50 5,0") {
		t.Fatalf("typing-latency.log: %v %q", err, b)
	}
}

// A tecla chega à ponte mesmo com a saída parada: o hub preso (trava ocupada
// por uma tela enorme) e a página sem ler (fila cheia) não seguram a entrada.
func TestInputNotBlockedByOutput(t *testing.T) {
	h, f, s := newScriptHub(false)
	c := h.add()
	for len(c.out) < cap(c.out) {
		c.out <- []byte(`{"ev":"screen"}`)
	}
	h.mu.Lock() // a saída segura a trava do hub
	done := make(chan struct{})
	go func() {
		s.handle(c, clientRequest{Op: "send", PaneID: intp(3), Data: strp("a")}, func(string) {})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		h.mu.Unlock()
		t.Fatal("a tecla esperou a saída")
	}
	h.mu.Unlock()
	if last := f.last(); last["op"] != "send" || last["data"] != "a" {
		t.Fatalf("a tecla não chegou à ponte: %v", last)
	}
}
