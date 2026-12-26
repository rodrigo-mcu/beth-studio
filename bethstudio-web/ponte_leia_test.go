package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

const leiaLine = "────────────────────────────"

func leiaScreen(above, input string) string {
	return above + "\n" + leiaLine + "\n❯ " + input + "\n" + leiaLine + "\n  ? for shortcuts"
}

type leiaRig struct {
	c       *leiaCoord
	now     time.Time
	unread  []leiaUnread
	dest    ponteDestView
	scr     string
	off     bool
	sent    []int
	notices []string
}

func newLeiaRig() *leiaRig {
	r := &leiaRig{now: time.Date(2026, 12, 26, 15, 0, 0, 0, time.Local), dest: ponteDestView{State: "pronto", Pane: 7}, scr: leiaScreen("pronto", "")}
	r.unread = []leiaUnread{{ID: "cc-a", Name: "A", Session: "a", First: 1, Last: 2, N: 2}}
	r.c = &leiaCoord{st: map[string]*leiaState{}, d: leiaDeps{
		now: func() time.Time { return r.now }, unread: func(int64) []leiaUnread { return r.unread },
		dest: func(string) (ponteDestView, bool) { return r.dest, true }, off: func(string) bool { return r.off },
		claude: func(int) bool { return true }, screen: func(int) string { return r.scr },
		send:   func(p int, s string) error { r.sent = append(r.sent, p); return nil },
		notice: func(_, s string) { r.notices = append(r.notices, s) }, logf: func(string, ...any) {},
	}}
	return r
}

func (r *leiaRig) run(d time.Duration) {
	for end := r.now.Add(d); r.now.Before(end); r.now = r.now.Add(leiaEvery) {
		r.c.step()
	}
}

func TestPonteLeiaTresVezesEAviso(t *testing.T) {
	r := newLeiaRig()
	r.run(5 * time.Hour)
	if len(r.sent) != 3 || len(r.notices) != 1 || !strings.Contains(r.notices[0], "2 mensagens") {
		t.Fatalf("enviou %d avisos %v", len(r.sent), r.notices)
	}
	// mensagem nova no mesmo lote parado não recomeça
	r.unread[0].Last, r.unread[0].N = 9, 3
	r.run(time.Hour)
	if len(r.sent) != 3 {
		t.Fatal("recomeçou sem ler")
	}
	// leu tudo; chega um lote novo
	r.unread = nil
	r.run(time.Minute)
	r.unread = []leiaUnread{{ID: "cc-a", Name: "A", Session: "a", First: 10, Last: 10, N: 1}}
	r.run(time.Minute)
	if len(r.sent) != 4 {
		t.Fatalf("lote novo: %d", len(r.sent))
	}
}

func TestPonteLeiaNuncaEscreve(t *testing.T) {
	for name, set := range map[string]func(*leiaRig){
		"rascunho":     func(r *leiaRig) { r.scr = leiaScreen("ok", "texto da pessoa") },
		"permissão":    func(r *leiaRig) { r.scr = "Do you want to proceed?\n❯ 1. Yes\n  2. No\n" },
		"sem caixa":    func(r *leiaRig) { r.scr = "$ ls\n" },
		"sem tela":     func(r *leiaRig) { r.scr = "" },
		"trabalhando":  func(r *leiaRig) { r.dest.State = "trabalhando" },
		"esperando":    func(r *leiaRig) { r.dest.State = "esperando" },
		"desligado":    func(r *leiaRig) { r.off = true },
		"não é claude": func(r *leiaRig) { r.c.d.claude = func(int) bool { return false } },
	} {
		r := newLeiaRig()
		set(r)
		r.run(3 * time.Hour)
		if len(r.sent) != 0 || len(r.notices) != 0 {
			t.Errorf("%s: enviou %v avisos %v", name, r.sent, r.notices)
		}
	}
	r := newLeiaRig()
	r.dest.State = "hibernado"
	r.run(3 * time.Hour)
	if len(r.sent) != 0 || len(r.notices) != 1 {
		t.Fatalf("hibernado: %v %v", r.sent, r.notices)
	}
}

func TestPonteLeiaUmPorVoltaEDepoisDeParado(t *testing.T) {
	r := newLeiaRig()
	r.unread = append(r.unread, leiaUnread{ID: "cc-b", Session: "b", First: 3, Last: 3, N: 1})
	r.dest.Since = r.now.UnixMilli()
	r.c.step()
	if len(r.sent) != 0 {
		t.Fatal("acabou de parar: a vez é do Ouvir sozinho")
	}
	r.now = r.now.Add(2 * time.Minute)
	r.c.step()
	if len(r.sent) != 1 {
		t.Fatalf("um por volta: %v", r.sent)
	}
	r.c.step()
	if len(r.sent) != 2 {
		t.Fatalf("segundo agente: %v", r.sent)
	}
}

func TestPonteLeiaEsperaOLimite(t *testing.T) {
	r := newLeiaRig()
	r.scr = leiaScreen("  ⎿  You've hit your weekly limit · resets Dec 27, 6pm (America/Sao_Paulo)", "")
	r.run(26 * time.Hour)
	if len(r.sent) != 0 || len(r.notices) != 0 {
		t.Fatalf("escreveu durante o limite: %v %v", r.sent, r.notices)
	}
	r.run(2 * time.Hour)
	if len(r.sent) == 0 {
		t.Fatal("não escreveu depois que o limite voltou")
	}
	at := func(s string) string { return leiaLimitUntil(s, r0).Format("02/01/2006 15:04") }
	for s, want := range map[string]string{
		"resets 3:30pm (America/Sao_Paulo)": "26/12/2026 15:31", "resets 3pm": "27/12/2026 15:01", "resets at 12am": "27/12/2026 00:01",
		"resets Jan 2, 9am": "02/01/2027 09:01", "sem hora": "26/12/2026 16:00",
	} {
		if got := at(s); got != want {
			t.Errorf("%q: %s, quero %s", s, got, want)
		}
	}
}

var r0 = time.Date(2026, 12, 26, 15, 0, 0, 0, time.Local)

// Telas reais: com rascunho nunca escreve; com sugestão apagada ou caixa vazia pode.
func TestPonteLeiaTelasReais(t *testing.T) {
	b, err := os.ReadFile("testdata/claude_input_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct{ Name, Screen string }
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	free := 0
	for _, s := range list {
		ok := leiaScreenFree(hibScreenPlain(s.Screen))
		if kind, _ := claudeInputState(s.Screen); ok && kind == claudeInputDraft {
			t.Errorf("%s: escreveria por cima do rascunho", s.Name)
		}
		if ok {
			free++
		}
	}
	if free == 0 {
		t.Error("nenhuma tela real foi reconhecida como livre")
	}
}

func TestPonteUnreadSince(t *testing.T) {
	h := newPonteHub()
	now := ponteTestClock(h)
	a := h.register("cc-a", "A", "windows", `C:\a`, 20)
	b := h.register("cc-b", "B", "wsl", "/b", 30)
	if _, err := h.send(a.ID, "B", "oi"); err != nil {
		t.Fatal(err)
	}
	at := func() []leiaUnread { return h.unreadSince(now.Add(-leiaAfter).UnixMilli()) }
	if len(at()) != 0 {
		t.Fatal("cedo demais")
	}
	*now = now.Add(3 * time.Minute)
	if u := at(); len(u) != 1 || u[0].ID != b.ID || u[0].Session != "b" || u[0].N != 1 {
		t.Fatalf("%+v", u)
	}
	q, _ := h.waitAs(context.Background(), b.ID, 30, 0)
	if len(at()) != 1 {
		t.Fatal("entregue e não lida ainda conta")
	}
	h.ack(b.ID, q[0].ID)
	if len(at()) != 0 {
		t.Fatal("lida não conta")
	}
}
