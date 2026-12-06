package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRQ: o mundo de fora da fila de retomadas, em memória (o "disco" sobrevive
// a um Studio reaberto: basta montar outra fila com as mesmas deps).
type fakeRQ struct {
	mu      sync.Mutex
	now     time.Time
	host    string
	saved   []byte
	live    []int
	recs    []agentRecord
	agents  map[int]string
	agentAt time.Time
	typed   []resumeOffer
	shown   [][]resumeOffer
	results map[string]string
	logs    []string
}

func newFakeRQ() *fakeRQ {
	return &fakeRQ{now: time.Date(2026, 12, 3, 1, 46, 58, 0, time.Local), host: "77300@1796273196",
		live: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, results: map[string]string{}}
}

func (f *fakeRQ) deps() resumeQueueDeps {
	return resumeQueueDeps{
		now:  func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now },
		save: func(b []byte) error { f.mu.Lock(); f.saved = append([]byte(nil), b...); f.mu.Unlock(); return nil },
		load: func() ([]byte, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.saved, f.saved != nil
		},
		hostID:    func() string { f.mu.Lock(); defer f.mu.Unlock(); return f.host },
		livePanes: func() ([]int, bool) { f.mu.Lock(); defer f.mu.Unlock(); return f.live, f.live != nil },
		records:   func(string) []agentRecord { f.mu.Lock(); defer f.mu.Unlock(); return f.recs },
		paneAgents: func() (map[int]string, time.Time) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.agents, f.agentAt
		},
		typeIn: func(o resumeOffer) error {
			f.mu.Lock()
			f.typed = append(f.typed, o)
			f.mu.Unlock()
			return nil
		},
		showOffers: func(o []resumeOffer) { f.mu.Lock(); f.shown = append(f.shown, o); f.mu.Unlock() },
		onResult:   func(sid, st string) { f.mu.Lock(); f.results[sid] = st; f.mu.Unlock() },
		logf: func(format string, args ...any) {
			f.mu.Lock()
			f.logs = append(f.logs, format)
			f.mu.Unlock()
		},
	}
}

func (f *fakeRQ) advance(d time.Duration) { f.mu.Lock(); f.now = f.now.Add(d); f.mu.Unlock() }

func (f *fakeRQ) typedPanes() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for _, o := range f.typed {
		out = append(out, o.PaneID)
	}
	return out
}

func rqSID(i int) string {
	return strings.Repeat(string(rune('a'+i)), 8) + "-1111-2222-3333-444444444444"
}

func rqOffers(n int) []resumeOffer {
	var out []resumeOffer
	for i := 0; i < n; i++ {
		out = append(out, resumeOffer{PaneID: i, OldPane: 30 + i, SessionID: rqSID(i), Agent: "claude"})
	}
	return out
}

// O caso de 2026-12-03: a fila da pausa em lotes de 3; o Studio é reiniciado no
// meio; o Studio novo continua de onde parou, sem digitar de novo o que já foi,
// sem retomar sessão já viva e sem digitar em terminal que já tem agente.
func TestResumeQueueStudioReabertoContinuaSemDuplicar(t *testing.T) {
	f := newFakeRQ()
	q := newResumeQueue(f.deps())
	band := []resumeOffer{{PaneID: 9, OldPane: 33, SessionID: rqSID(9), HistoryMB: 1339, Reason: "grande"}}
	q.Start("pausa", f.host, rqOffers(7), band, 3, 8*time.Second, 3*time.Second)
	if len(f.shown) != 1 || len(f.shown[0]) != 1 || f.shown[0][0].Reason != "grande" {
		t.Fatalf("faixa: %+v", f.shown)
	}
	q.Tick() // antes dos 3 s: nada
	if len(f.typedPanes()) != 0 {
		t.Fatal("digitou antes do atraso inicial")
	}
	f.advance(3 * time.Second)
	q.Tick()
	if got := f.typedPanes(); len(got) != 3 || got[0] != 0 || got[2] != 2 {
		t.Fatalf("primeiro lote: %v", got)
	}
	f.advance(2 * time.Second)
	q.Tick() // dentro do intervalo entre lotes
	if len(f.typedPanes()) != 3 {
		t.Fatal("não respeitou o intervalo entre lotes")
	}

	// o Studio fecha aqui (pela bandeja). Enquanto isso a pessoa retoma a sessão 4
	// à mão noutro terminal e abre um claude no terminal 5.
	f.mu.Lock()
	f.recs = []agentRecord{{SessionID: rqSID(4), Pane: 8}}
	f.typed = nil
	f.shown = nil
	f.mu.Unlock()
	f.advance(10 * time.Second)

	q2 := newResumeQueue(f.deps())
	if q2.Pending() != 4 {
		t.Fatalf("pendentes depois de reaberto: %d", q2.Pending())
	}
	q2.Tick()
	if len(f.typedPanes()) != 0 {
		t.Fatal("digitou antes da leitura dos processos do Studio novo")
	}
	if len(f.shown) != 1 || len(f.shown[0]) != 1 || f.shown[0][0].PaneID != 9 {
		t.Fatalf("a faixa guardada volta no Studio reaberto: %+v", f.shown)
	}
	f.mu.Lock()
	f.agents = map[int]string{5: "claude"}
	f.agentAt = f.now.Add(time.Second)
	f.mu.Unlock()
	f.advance(2 * time.Second)
	q2.Tick()
	f.advance(9 * time.Second)
	q2.Tick()
	got := f.typedPanes()
	if len(got) != 2 || got[0] != 3 || got[1] != 6 {
		t.Fatalf("Studio reaberto digitou %v (esperado 3 e 6)", got)
	}
	st := q2.State()
	want := map[int]string{0: rqDone, 1: rqDone, 2: rqDone, 3: rqDone, 4: rqAlive, 5: rqBusy, 6: rqDone}
	for _, it := range st.Items {
		if want[it.PaneID] != it.State {
			t.Fatalf("terminal %d: %s (esperado %s)", it.PaneID, it.State, want[it.PaneID])
		}
		if it.OldPane != 30+it.PaneID {
			t.Fatalf("mapa antigo -> novo perdido: %+v", it)
		}
	}
	if f.results[rqSID(4)] != rqAlive || f.results[rqSID(5)] != rqBusy {
		t.Fatalf("resultados: %v", f.results)
	}
	// um terceiro Studio não digita nada de novo
	f.mu.Lock()
	f.typed = nil
	f.mu.Unlock()
	q3 := newResumeQueue(f.deps())
	f.advance(time.Minute)
	q3.Tick()
	if q3.Pending() != 0 || len(f.typedPanes()) != 0 {
		t.Fatal("repetiu a fila")
	}
}

// Fechou no meio da digitação: não se sabe se o Enter foi; não digita de novo.
func TestResumeQueueDigitandoViraIncertaNaFaixa(t *testing.T) {
	f := newFakeRQ()
	q := newResumeQueue(f.deps())
	q.Start("restauracao", f.host, rqOffers(2), nil, 0, 0, 0)
	q.mu.Lock()
	q.st.Items[0].State = rqTyping
	q.persistLocked()
	q.mu.Unlock()
	q2 := newResumeQueue(f.deps())
	st := q2.State()
	if st.Items[0].State != rqUnsure || len(st.Offers) != 1 || st.Offers[0].Reason != rqUnsure || st.Offers[0].PaneID != 0 {
		t.Fatalf("%+v", st)
	}
	f.advance(2 * time.Minute) // sem leitura de processos: segue depois do prazo
	q2.Tick()
	if got := f.typedPanes(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("digitou %v", got)
	}
}

func TestResumeQueueHostNovoDescarta(t *testing.T) {
	f := newFakeRQ()
	q := newResumeQueue(f.deps())
	q.Start("restauracao", f.host, rqOffers(2), []resumeOffer{{PaneID: 7, SessionID: rqSID(7)}}, 0, 0, 0)
	f.mu.Lock()
	f.host = "999@9"
	f.mu.Unlock()
	q2 := newResumeQueue(f.deps())
	q2.Tick()
	if len(f.typedPanes()) != 0 || q2.Pending() != 0 || len(q2.State().Offers) != 0 {
		t.Fatalf("host novo: %+v", q2.State())
	}
	if f.results[rqSID(0)] != rqHostGone {
		t.Fatalf("%v", f.results)
	}
}

func TestResumeQueueTerminalSumiu(t *testing.T) {
	f := newFakeRQ()
	f.live = []int{1}
	q := newResumeQueue(f.deps())
	q.Start("restauracao", f.host, rqOffers(2), nil, 0, 0, 0)
	q.Tick()
	if got := f.typedPanes(); len(got) != 1 || got[0] != 1 || q.State().Items[0].State != rqGone {
		t.Fatalf("%v %+v", got, q.State())
	}
}

// Pausa + fila: o caso de 2026-12-03 de ponta a ponta. A sessão gigante e a sem
// conversa ficam na faixa com o motivo; o Studio reaberto termina a retomada e a
// pausa recebe os resultados.
func TestPausaComFilaDuravelSobreviveAoStudioReaberto(t *testing.T) {
	f := newFakePausa()
	f.hist[sidD] = resumeBigHistory + 100<<20
	fq := newFakeRQ()
	fq.host = "200@2"
	fq.live = []int{11, 12, 13, 14, 15}
	var c *pausaCoord
	var q *resumeQueue
	wire := func() {
		d := f.deps()
		qd := fq.deps()
		qd.onResult = func(sid, st string) { c.ResumeResult(sid, st) }
		q = newResumeQueue(qd)
		d.startResume = func(run, rest []resumeOffer) { q.Start("pausa", fq.host, run, rest, 3, 8*time.Second, 3*time.Second) }
		c = newPausaCoord(d)
	}
	wire()
	readyToConfirm(t, f, c)
	if err := c.Restart(); err != nil {
		t.Fatal(err)
	}
	// D (gigante) estava parado; as ofertas chegam já classificadas pela restauração
	offers := classifyOffers([]resumeOffer{
		{PaneID: 11, OldPane: 1, SessionID: sidA},
		{PaneID: 12, OldPane: 2, SessionID: sidB},
		{PaneID: 13, OldPane: 3, SessionID: sidC},
		{PaneID: 14, OldPane: 4, SessionID: sidD},
	}, func(sid string) (int64, bool) {
		if sid == sidC {
			return 0, false // C: sem conversa gravada
		}
		n, ok := f.hist[sid]
		return n, ok
	}, func(string) {})
	if !c.TakeOffers(offers) {
		t.Fatal("a pausa assume")
	}
	st := q.State()
	if len(st.Items) != 2 || len(st.Offers) != 2 {
		t.Fatalf("fila %+v", st)
	}
	for _, o := range st.Offers {
		if (o.SessionID == sidD && (o.Reason != "grande" || o.HistoryMB == 0)) || (o.SessionID == sidC && o.Reason != "sem_conversa") {
			t.Fatalf("faixa sem o motivo: %+v", o)
		}
	}
	if a := agentOf(c.State(), 3); a.Resume != "sem_conversa" {
		t.Fatalf("C: %+v", a)
	}
	// o Studio fecha antes do primeiro lote
	fq.advance(time.Second)
	wire()
	if c.State().Stage != pausaResuming || q.Pending() != 2 {
		t.Fatalf("reaberto: %s %d", c.State().Stage, q.Pending())
	}
	fq.mu.Lock()
	fq.agentAt = fq.now.Add(time.Second)
	fq.mu.Unlock()
	fq.advance(5 * time.Second)
	q.Tick()
	if got := fq.typedPanes(); len(got) != 2 || got[0] != 11 || got[1] != 12 {
		t.Fatalf("digitou %v", got)
	}
	cs := c.State()
	if agentOf(cs, 1).Resume != "retomado" || agentOf(cs, 2).Resume != "retomado" || agentOf(cs, 4).Resume != "grande" {
		t.Fatalf("pausa: %+v", cs.Agents)
	}
	for _, o := range fq.typed {
		if o.SessionID == sidD || o.SessionID == sidC {
			t.Fatal("retomou a gigante ou a sem conversa")
		}
	}
}

// O SessionEnd do Claude de um host que acabou de sair não marca o terminal de
// mesmo número do host novo.
func TestAgentHookSessionEndDoHostAntigoNaoSujaOHostNovo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_HOST_ID", "")
	sess := filepath.Join(dir, "agent-sessions")
	if err := os.MkdirAll(sess, 0o755); err != nil {
		t.Fatal(err)
	}
	const old = "27728@1796138489"
	big := "b80dea7c-5213-4e54-8e78-f29a227e04ba"
	b, _ := json.Marshal(agentRecord{Agent: "claude", SessionID: big, Pane: 33, Host: old, Side: "windows", At: 1})
	if err := os.WriteFile(agentRecordFile(sess, old, 33), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "host.pid"), []byte("77300"), 0o644); err != nil {
		t.Fatal(err)
	}
	host := hostIDIn(dir)
	t.Setenv("WEZTERM_PANE", "33")
	agentHookMain(nil, strings.NewReader(`{"session_id":"`+big+`","hook_event_name":"SessionEnd"}`))
	if _, err := os.Stat(agentRecordFile(sess, host, 33)); err == nil {
		t.Fatal("criou registro da sessão antiga no host novo")
	}
	var r agentRecord
	raw, _ := os.ReadFile(agentRecordFile(sess, old, 33))
	if json.Unmarshal(raw, &r) != nil || r.Ended == 0 {
		t.Fatalf("o registro do host antigo devia ficar encerrado: %+v", r)
	}
	// o terminal 33 do host novo com outra sessão aberta não é trocado por uma encerrada
	t.Setenv("WEZTERM_PANE", "33")
	agentHookMain([]string{"--lado", "wsl"}, strings.NewReader(`{"session_id":"`+testSID+`","cwd":"/k","hook_event_name":"SessionStart"}`))
	other := "11111111-2222-3333-4444-555555555555"
	agentHookMain(nil, strings.NewReader(`{"session_id":"`+other+`","hook_event_name":"SessionEnd"}`))
	raw, _ = os.ReadFile(agentRecordFile(sess, host, 33))
	r = agentRecord{}
	if json.Unmarshal(raw, &r) != nil || r.SessionID != testSID || r.Ended != 0 {
		t.Fatalf("a sessão aberta do terminal foi trocada: %+v", r)
	}
}

// 2026-12-06: o WSL caiu com o host vivo; os Claudes não gravaram o fim e os
// registros ficaram abertos. Registro aberto de terminal que já não existe não
// é sessão viva: a retomada não pode pular por "ja_viva".
func TestResumeQueueCheckRegistroDeTerminalInexistenteNaoEhViva(t *testing.T) {
	f := newFakeRQ()
	q := newResumeQueue(f.deps())
	o := resumeOffer{PaneID: 3, OldPane: 8, SessionID: rqSID(1), Agent: "claude"}
	live := map[int]bool{3: true}

	f.recs = []agentRecord{{SessionID: rqSID(1), Pane: 8}} // pane 8 não existe mais
	if got := q.check(f.host, o, live, 0); got != "" {
		t.Fatalf("registro de terminal inexistente: %q (esperado vazio)", got)
	}
	f.recs = []agentRecord{{SessionID: rqSID(1), Pane: 5}} // a sessão roda de verdade no terminal 5
	live[5] = true
	if got := q.check(f.host, o, live, 0); got != rqAlive {
		t.Fatalf("sessão aberta em terminal vivo: %q (esperado %s)", got, rqAlive)
	}
}
