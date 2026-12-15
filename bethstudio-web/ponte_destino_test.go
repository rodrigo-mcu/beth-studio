package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Caso de 15/12/2026: o destino leu, não respondeu e ficou parado no prompt
// esperando o usuário. O remetente passa a ver isso em ponte_estado.
func TestPonteEstadoLidaSemRespostaDizOTerminalDoDestino(t *testing.T) {
	h := newPonteHub()
	now := ponteTestClock(h)
	a := h.register("cc-sessao-a", "COORD", "windows", `C:\repo\a`, 20)
	b := h.register("cc-sessao-b", "VIDEO-IA", "wsl", "/repo/video", 30)
	var asked []string
	idle := now.Add(3 * time.Minute).UnixMilli()
	h.setDest(func(sid string) (ponteDestView, bool) {
		asked = append(asked, sid)
		if sid == "sessao-b" {
			return ponteDestView{State: "pronto", Since: idle, Pane: 187}, true
		}
		return ponteDestView{}, false
	})
	m, err := h.send(a.ID, "VIDEO-IA", "treina o detector?")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := h.waitAs(context.Background(), b.ID, 30, 0)
	if len(q) != 1 {
		t.Fatalf("entrega: %+v", q)
	}
	*now = now.Add(2 * time.Minute)
	h.ack(b.ID, q[0].ID)

	e := h.estado(a.ID)
	if len(e) != 1 || e[0].State != "lida" || e[0].ReadAt == 0 || e[0].ReplyAt != 0 || e[0].Dest == nil || e[0].Dest.State != "pronto" || e[0].Dest.Pane != 187 {
		t.Fatalf("estado: %+v (dest %+v)", e, e[0].Dest)
	}
	txt := ponteEstadoText(e)
	if !strings.Contains(txt, "sem resposta") || !strings.Contains(txt, "VIDEO-IA está parado no prompt desde") ||
		!strings.Contains(txt, "esperando o usuário: não está trabalhando no seu pedido") {
		t.Fatalf("texto: %s", txt)
	}
	u := ponteUnansweredText(e, *now)
	if !strings.HasPrefix(u, "Sem resposta ainda:") || !strings.Contains(u, "#") || !strings.Contains(u, "parado no prompt") {
		t.Fatalf("aguardar: %q", u)
	}

	// respondeu: sai o estado do terminal, entra a hora da resposta
	*now = now.Add(5 * time.Minute)
	a = h.register("cc-sessao-a", "COORD", "windows", `C:\repo\a`, 20) // seguem ligados
	b = h.register("cc-sessao-b", "VIDEO-IA", "wsl", "/repo/video", 30)
	if _, err := h.send(b.ID, "COORD", "fica para depois porque a velocidade vem antes"); err != nil {
		t.Fatal(err)
	}
	asked = nil
	e = h.estado(a.ID)
	if len(e) != 1 || e[0].ID != m.ID || e[0].ReplyAt == 0 || e[0].Dest != nil || len(asked) != 0 {
		t.Fatalf("depois da resposta: %+v asked=%v", e, asked)
	}
	if txt := ponteEstadoText(e); !strings.Contains(txt, "respondeu às") || strings.Contains(txt, "parado") {
		t.Fatalf("texto com resposta: %s", txt)
	}
	if u := ponteUnansweredText(e, *now); u != "" {
		t.Fatalf("aguardar com resposta: %q", u)
	}
	// a resposta do destino é a mensagem dele: a do remetente original continua sem Dest
	if e := h.estado(b.ID); len(e) != 1 || e[0].State != "enviada" || e[0].Dest != nil {
		t.Fatalf("estado do destino: %+v", e)
	}
}

func TestPonteEstadoSemStudioNaoInventa(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a := h.register("cc-s1", "A", "windows", `C:\a`, 1)
	b := h.register("cc-s2", "B", "windows", `C:\b`, 2)
	if _, err := h.send(a.ID, "B", "x"); err != nil {
		t.Fatal(err)
	}
	q, _ := h.waitAs(context.Background(), b.ID, 2, 0)
	h.ack(b.ID, q[0].ID)
	e := h.estado(a.ID)
	if len(e) != 1 || e[0].Dest != nil {
		t.Fatalf("%+v", e)
	}
	if txt := ponteEstadoText(e); !strings.HasSuffix(txt, ", sem resposta") {
		t.Fatalf("%s", txt)
	}
	if u := ponteUnansweredText(e, time.Now()); u != "" {
		t.Fatalf("aguardar sem Studio: %q", u)
	}
}

func TestPonteDestFor(t *testing.T) {
	recs := []agentRecord{
		{SessionID: "s-old", Pane: 5, At: 100, Ended: 150},
		{SessionID: "s1", Pane: 7, At: 100, Ended: 120}, // encerrada antes...
		{SessionID: "s1", Pane: 9, At: 90},              // ...a aberta vale mais
		{SessionID: "s-hib", Pane: 11, At: 100},
		{SessionID: "s-gone", Pane: 13, At: 100},
		{SessionID: "s-exit", Pane: 15, At: 100, Ended: 200},
	}
	live := map[int]hibPaneMeta{5: {}, 7: {}, 9: {}, 11: {}, 15: {}}
	phases := map[int]string{9: "ready"}
	d := ponteDestDeps{
		records: func() []agentRecord { return recs },
		hibEntry: func(pane int, sid string) (string, int64, bool) {
			if pane == 11 {
				return hibStHibernated, 4242, true
			}
			return "", 0, false
		},
		live:  func() map[int]hibPaneMeta { return live },
		phase: func(pane int) (string, int64) { return phases[pane], 777 },
	}
	cases := []struct {
		sid, state string
		pane       int
		since      int64
		ok         bool
	}{
		{"s1", "pronto", 9, 777, true},
		{"s-hib", "hibernado", 11, 4242, true},
		{"s-gone", "fechado", 13, 0, true},
		{"s-exit", "saiu", 15, 200_000, true},
		{"desconhecida", "", 0, 0, false},
		{"", "", 0, 0, false},
	}
	for _, c := range cases {
		v, ok := ponteDestFor(d, c.sid)
		if ok != c.ok || v.State != c.state || (ok && (v.Pane != c.pane || v.Since != c.since)) {
			t.Errorf("%s: %+v %v", c.sid, v, ok)
		}
	}
	for ph, want := range map[string]string{"waiting": "esperando", "running": "trabalhando", "unknown": ""} {
		phases[9] = ph
		v, ok := ponteDestFor(d, "s1")
		if v.State != want || ok != (want != "") {
			t.Errorf("fase %s: %+v %v", ph, v, ok)
		}
	}
}

func TestPonteInstrucoesPedemRespostaSempre(t *testing.T) {
	if !strings.Contains(ponteInstructions, "RESPONDA SEMPRE ao remetente com ponte_enviar") ||
		!strings.Contains(ponteInstructions, "Responder só ao usuário no seu terminal não conta") {
		t.Fatal("instruções sem a regra de responder sempre")
	}
	f := ponteFormat(ponteMsg{From: "A", FromSide: "wsl", Text: "x", At: time.Now().UnixMilli()})
	if !strings.Contains(f, "Responda sempre ao remetente") {
		t.Fatalf("moldura: %s", f)
	}
}

// Aviso da aba Início (opcional): lida há mais de 10 min, sem resposta, destino
// esperando o usuário. Trabalhando não avisa.
func TestPonteUnansweredAvisoDaAbaInicio(t *testing.T) {
	h := newPonteHub()
	now := ponteTestClock(h)
	a := h.register("cc-sa", "COORD", "windows", `C:\a`, 1)
	b := h.register("cc-sb", "VIDEO-IA", "wsl", "/v", 2)
	state := "pronto"
	h.setDest(func(sid string) (ponteDestView, bool) {
		if sid == "sb" {
			return ponteDestView{State: state, Since: now.UnixMilli(), Pane: 187}, true
		}
		return ponteDestView{}, false
	})
	if _, err := h.send(a.ID, "VIDEO-IA", "pedido"); err != nil {
		t.Fatal(err)
	}
	q, _ := h.waitAs(context.Background(), b.ID, 2, 0)
	h.ack(b.ID, q[0].ID)
	if l := h.unanswered(ponteUnansweredAfter); len(l) != 0 {
		t.Fatalf("cedo demais: %+v", l)
	}
	*now = now.Add(11 * time.Minute)
	l := h.unanswered(ponteUnansweredAfter)
	if len(l) != 1 || l[0].From != "COORD" || l[0].To != "VIDEO-IA" || l[0].Dest.Pane != 187 {
		t.Fatalf("lista: %+v", l)
	}
	txt := ponteUnansweredNotice(l[0])
	if !strings.Contains(txt, "VIDEO-IA (terminal #187) leu às") || !strings.Contains(txt, "esperando você") || !strings.Contains(txt, "COORD ainda espera") {
		t.Fatalf("aviso: %s", txt)
	}
	state = "trabalhando"
	if l := h.unanswered(ponteUnansweredAfter); len(l) != 1 || ponteUnansweredNotice(l[0]) != "" {
		t.Fatalf("trabalhando avisou: %+v", l)
	}
}
