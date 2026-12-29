package main

import (
	"bytes"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestResumeClaims(t *testing.T) {
	now := time.Unix(1000, 0)
	host := "1@1"
	c := newResumeClaims(func() time.Time { return now })
	c.host = func() string { return host }
	const a, b = "sessao-a", "sessao-b"
	if !c.Reserve(a) || c.Reserve(a) {
		t.Fatal("só a primeira reserva passa")
	}
	if c.Typing(a, 5) {
		t.Fatal("reservada, ainda sem terminal: ninguém digita")
	}
	c.Assign(a, 7)
	if c.Typing(a, 5) || !c.Typing(a, 7) || c.Typing(a, 7) {
		t.Fatal("só o terminal da reserva digita, e uma vez")
	}
	c.Release(a)
	if c.Reserve(a) || c.Typing(a, 9) {
		t.Fatal("Release não solta o que já foi digitado")
	}
	now = now.Add(resumeClaimTTL)
	if !c.Reserve(a) {
		t.Fatal("depois do prazo quem manda é o registro")
	}
	c.Release(a)
	if !c.Typing(b, 1) {
		t.Fatal("sem reserva: pode")
	}
	c.Drop(b, 2)
	if c.Reserve(b) {
		t.Fatal("Drop de outro terminal não vale")
	}
	c.Drop(b, 1)
	if !c.Typing(b, 3) {
		t.Fatal("a digitação falhou: livre")
	}
	host = "2@2"
	if !c.Typing(b, 1) {
		t.Fatal("host novo: os terminais do outro não existem mais")
	}
	c.over = func(sid string, pane int, _ time.Time) bool { return pane == 1 }
	if !c.Reserve(b) {
		t.Fatal("terminal fechado: livre")
	}
}

func TestResumeClaimsConcorrente(t *testing.T) {
	c := newResumeClaims(time.Now)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c.Typing("s", i) {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d digitaram, quero 1", won)
	}
}

type lockedBuf struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}
func (b *lockedBuf) Close() error { return nil }

// Todo caminho que retoma passa por resumeIn: dois ao mesmo tempo, em terminais diferentes,
// digitam uma vez só.
func TestResumeInNuncaDigitaDuasVezes(t *testing.T) {
	h := newHub(false)
	buf := &lockedBuf{}
	h.bridge = &bridge{hub: h, stdin: buf}
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = h.resumeIn(resumeOffer{PaneID: 10 + i, SessionID: testSID, Agent: "claude", Kind: "cmd"}, "")
		}()
	}
	wg.Wait()
	ok := 0
	for _, e := range errs {
		if e == nil {
			ok++
		} else if !errors.Is(e, errSessionClaimed) {
			t.Fatal(e)
		}
	}
	if n := bytes.Count(buf.Bytes(), []byte(testSID)); ok != 1 || n != 1 {
		t.Fatalf("ok=%d digitados=%d", ok, n)
	}
}

func TestResumeInFalhaLiberaASessao(t *testing.T) {
	h := newHub(false)
	h.bridge = &bridge{hub: h} // sem ponte
	o := resumeOffer{PaneID: 10, SessionID: testSID, Agent: "claude", Kind: "cmd"}
	if h.resumeIn(o, "") == nil {
		t.Fatal("sem ponte")
	}
	h.bridge.stdin = &lockedBuf{}
	if err := h.resumeIn(o, ""); err != nil {
		t.Fatal(err)
	}
}

// Dois cliques em "Retomar todas": a mesma oferta não sai duas vezes.
func TestTakeResumeOffersConcorrente(t *testing.T) {
	h := newHub(false)
	for i := 0; i < 20; i++ {
		h.resumeList = append(h.resumeList, resumeOffer{PaneID: i, SessionID: rqSID(i)})
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := h.takeResumeOffers(nil, true, true, false)
			mu.Lock()
			n += len(got)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if n != 20 {
		t.Fatalf("saíram %d ofertas, quero 20", n)
	}
}

func TestResumeQueueAddEStart(t *testing.T) {
	f := newFakeRQ()
	q := newResumeQueue(f.deps())
	of := rqOffers(3)
	if !q.Add("grupo", f.host, of[0], 3*time.Second) || q.Add("grupo", f.host, resumeOffer{PaneID: 9, SessionID: rqSID(0)}, 0) {
		t.Fatal("a mesma sessão entra uma vez")
	}
	q.Tick()
	if len(f.typed) != 0 {
		t.Fatal("o shell novo ainda está subindo")
	}
	// uma restauração termina com a mesma sessão em outro terminal, e mais uma
	q.Start("restauracao", f.host, []resumeOffer{{PaneID: 8, SessionID: rqSID(0)}, of[1]}, nil, 0, 0, 0)
	f.advance(4 * time.Second)
	q.Tick()
	if got := f.typedPanes(); len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("digitados %v, quero [0 1]", got)
	}
	if q.ItemState(0, rqSID(0)) != rqDone || q.ItemState(8, rqSID(0)) != "" {
		t.Fatal("situação por terminal e sessão")
	}
	if _, ok := q.PendingSession(rqSID(0)); ok {
		t.Fatal("já saiu da fila")
	}
	// a faixa guardada não some com um Add
	q.SetOffers(f.host, of[2:])
	q.Add("grupo", f.host, resumeOffer{PaneID: 5, SessionID: rqSID(5)}, 0)
	if st := q.State(); len(st.Offers) != 1 {
		t.Fatalf("faixa: %+v", st.Offers)
	}
	// host novo: os itens do antigo saem
	f.host = "9@9"
	q.Add("grupo", f.host, resumeOffer{PaneID: 1, SessionID: rqSID(6)}, 0)
	if st := q.State(); st.Host != "9@9" || len(st.Items) != 1 {
		t.Fatalf("host novo: %+v", st)
	}
}

// A fila muda enquanto o Tick digita: a situação vai para o item certo.
func TestResumeQueueStartNoMeioDoTick(t *testing.T) {
	f := newFakeRQ()
	d := f.deps()
	var q *resumeQueue
	inner := d.typeIn
	d.typeIn = func(o resumeOffer) error {
		if o.PaneID == 0 {
			q.Start("restauracao", f.host, []resumeOffer{{PaneID: 7, SessionID: rqSID(7)}}, nil, 0, 0, time.Hour)
		}
		return inner(o)
	}
	q = newResumeQueue(d)
	q.Start("grupo", f.host, rqOffers(2), nil, 0, 0, 0)
	q.Tick()
	if q.ItemState(0, rqSID(0)) != rqDone || q.ItemState(1, rqSID(1)) != rqDone || q.ItemState(7, rqSID(7)) != rqQueued {
		t.Fatalf("%+v", q.State().Items)
	}
}

func TestResumeQueueSessaoReservadaPorOutro(t *testing.T) {
	f := newFakeRQ()
	d := f.deps()
	d.typeIn = func(resumeOffer) error { return errSessionClaimed }
	q := newResumeQueue(d)
	q.Start("restauracao", f.host, rqOffers(1), nil, 0, 0, 0)
	q.Tick()
	if f.results[rqSID(0)] != rqAlive {
		t.Fatalf("%v", f.results)
	}
}

func TestRemoteBlockedAgentGroups(t *testing.T) {
	for _, p := range []string{agentGroupsRoute, agentGroupsRoute + "/abrir"} {
		if !remoteBlocked(p, http.MethodGet) || !remoteBlocked(p, http.MethodPost) {
			t.Fatal("os grupos são só do PC: " + p)
		}
	}
}
