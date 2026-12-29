package main

// Testes da tela "Mensagens da ponte" (ponte_tela.go, ponte_historico.go).

import (
	"context"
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

func telaHub(t *testing.T) (*ponteHub, *time.Time, string) {
	t.Helper()
	h, now, _ := ponteV2Hub(t)
	dir := t.TempDir()
	if err := h.openStore(filepath.Join(dir, ponteStoreName), nil); err != nil {
		t.Fatal(err)
	}
	if err := h.openHist(filepath.Join(dir, ponteHistName), nil); err != nil {
		t.Fatal(err)
	}
	return h, now, dir
}

func telaSend(t *testing.T, h *ponteHub, from, to, text string) ponteMsg {
	t.Helper()
	m, err := h.send(from, to, text)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func telaReopen(t *testing.T, dir string, now time.Time) *ponteHub {
	t.Helper()
	h := newPonteHub()
	h.now = func() time.Time { return now }
	if err := h.openStore(filepath.Join(dir, ponteStoreName), nil); err != nil {
		t.Fatal(err)
	}
	if err := h.openHist(filepath.Join(dir, ponteHistName), nil); err != nil {
		t.Fatal(err)
	}
	return h
}

func waitV3(t *testing.T, h *ponteHub, id string, pid int, got ...int64) []ponteMsg {
	t.Helper()
	q, err := h.waitProto(context.Background(), id, pid, 0, 3, got, false)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// Apagar: sai da caixa, não volta por processo novo, reinício nem .bak; o
// remetente vê "apagada" sem aviso; a sessão não é acordada.
func TestPonteApagarNaoVolta(t *testing.T) {
	h, now, dir := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	guard := telaSend(t, h, a.ID, "B", "TEXTO-UM")
	entregue := telaSend(t, h, a.ID, "B", "TEXTO-DOIS")
	waitV3(t, h, b.ID, 2)
	waitV3(t, h, b.ID, 2, entregue.ID) // a primeira foi só oferecida
	_ = h.flush()
	dry, _ := h.erase(ponteEraseSel{Agent: b.ID}, true)
	if dry.Waiting != 1 || dry.Delivered != 1 || dry.OldClient != 2 || len(ponteBoxOf(h, b.ID)) != 2 {
		t.Fatalf("contagem: %+v", dry)
	}
	res, err := h.erase(ponteEraseSel{Agent: b.ID}, false)
	if err != nil || res != dry {
		t.Fatalf("apagar: %+v %v", res, err)
	}
	if len(ponteBoxOf(h, b.ID)) != 0 || len(ponteBoxOf(h, a.ID)) != 0 {
		t.Fatal("ficou mensagem, ou o remetente recebeu aviso")
	}
	if _, n := h.wakeCheck(b.ID); n != 0 {
		t.Fatal("acordou por mensagem apagada")
	}
	for _, e := range h.estado(a.ID) {
		if e.State != "apagada" {
			t.Fatalf("estado: %+v", e)
		}
	}
	if s := ponteEstadoText(h.estado(a.ID)); !strings.Contains(s, "apagada pelo usuário") {
		t.Fatal(s)
	}
	// o programa do agente já tinha o texto: confere antes de mostrar
	if drop, _ := h.ackIDs(b.ID, entregue.ID, []int64{guard.ID, entregue.ID}, nil); len(drop) != 2 {
		t.Fatalf("drop: %v", drop)
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if b, _ := os.ReadFile(filepath.Join(dir, f.Name())); strings.Contains(string(b), "TEXTO-") {
			t.Fatalf("o texto apagado ficou em %s", f.Name())
		}
	}
	h.register("cc-b", "B", "wsl", "/b", 3)
	if q := waitV3(t, h, b.ID, 3); len(q) != 0 {
		t.Fatalf("voltou no processo novo: %+v", q)
	}
	for _, broken := range []bool{false, true} {
		if broken {
			_ = os.WriteFile(filepath.Join(dir, ponteStoreName), []byte("{"), 0o600)
		}
		h2 := telaReopen(t, dir, *now)
		h2.register("cc-b", "B", "wsl", "/b", 4)
		if q := waitV3(t, h2, b.ID, 4); len(q) != 0 {
			t.Fatalf("voltou ao reabrir (estragado=%v): %+v", broken, q)
		}
		if h2.erased[guard.ID] == 0 {
			t.Fatal("esqueceu o que foi apagado")
		}
	}
}

func TestPonteApagarFiltros(t *testing.T) {
	h, now, _ := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	c := h.register("cc-c", "C", "wsl", "/c", 3)
	velha := telaSend(t, h, a.ID, "B", "velha")
	waitV3(t, h, b.ID, 2)
	waitV3(t, h, b.ID, 2, velha.ID)
	*now = now.Add(26 * time.Hour)
	for _, id := range []string{a.ID, b.ID, c.ID} {
		h.agents[id].Seen = now.UnixMilli()
	}
	telaSend(t, h, a.ID, "B", "nova")
	telaSend(t, h, a.ID, "C", "nova c")
	if r, _ := h.erase(ponteEraseSel{}, false); r != (ponteEraseResult{}) {
		t.Fatalf("sem critério apagou: %+v", r)
	}
	if r, _ := h.erase(ponteEraseSel{Waiting: true}, true); r.Waiting != 2 || r.Delivered != 0 {
		t.Fatalf("não entregues de todos: %+v", r)
	}
	if r, _ := h.erase(ponteEraseSel{Waiting: true, Agent: b.ID}, false); r.Waiting != 1 || r.Delivered != 0 {
		t.Fatalf("não entregues de B: %+v", r)
	}
	v := h.telaAgents()
	for _, x := range v.Agents {
		if x.ID == b.ID && (x.Stored != 0 || x.Unread != 1) || x.ID == c.ID && (x.Stored != 1 || x.Unread != 0) {
			t.Fatalf("contagem do agente: %+v", x)
		}
	}
	// antiga: já fora da caixa (24 h), mas ainda com o programa do agente
	r, _ := h.erase(ponteEraseSel{Before: now.Add(-24 * time.Hour).UnixMilli(), History: true}, false)
	if r.Delivered != 1 || r.Waiting != 0 {
		t.Fatalf("antigas: %+v", r)
	}
	if drop, _ := h.ackIDs(b.ID, velha.ID, []int64{velha.ID}, nil); len(drop) != 1 {
		t.Fatal("a antiga apagada ainda seria mostrada")
	}
	if l := h.telaMsgs(ponteTelaQuery{State: "guardada"}).Messages; len(l) != 1 || l[0].To != "C" {
		t.Fatalf("filtro não entregues: %+v", l)
	}
}

// Pausada: guarda, não entrega, não acorda, não vence; o Studio passa; a pausa
// sobrevive ao reinício e à sessão nova que assume a caixa.
func TestPontePausaERetomada(t *testing.T) {
	h, now, dir := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	antes := telaSend(t, h, a.ID, "B", "antes")
	waitV3(t, h, b.ID, 2)
	waitV3(t, h, b.ID, 2, antes.ID) // no programa do agente, não lida
	if err := h.setPause(b.ID, true, false); err != nil {
		t.Fatal(err)
	}
	m := telaSend(t, h, a.ID, "B", "durante")
	if m.State != "guardada" || !m.Paused || !strings.Contains(ponteSentText(m, ""), "entrega pausada pelo usuário") {
		t.Fatalf("envio: %+v", m)
	}
	if s := ponteEstadoText(h.estado(a.ID)); !strings.Contains(s, "guardada: entrega pausada pelo usuário") {
		t.Fatal(s)
	}
	for _, v := range []int{0, 2, 3} {
		if q, _ := h.waitProto(context.Background(), b.ID, 2, 0, v, nil, true); len(q) != 0 {
			t.Fatalf("protocolo %d entregou: %+v", v, q)
		}
	}
	if _, n := h.wakeCheck(b.ID); n != 0 {
		t.Fatal("o hook acordou")
	}
	if _, n := h.unread(b.ID); n != 0 {
		t.Fatal("unread com a entrega pausada")
	}
	if u := h.unreadSince(now.Add(time.Hour).UnixMilli()); len(u) != 0 {
		t.Fatalf("ponte_leia: %+v", u)
	}
	if h.pendingForSession("b") {
		t.Fatal("acordaria o terminal hibernado")
	}
	if drop, hold := h.ackIDs(b.ID, antes.ID, []int64{antes.ID}, nil); len(drop) != 0 || len(hold) != 1 {
		t.Fatalf("a que já estava no programa: %v %v", drop, hold)
	}
	// pedido do próprio Studio: entrega e acorda
	st, err := h.sendFromStudio(b.ID, "vamos reiniciar")
	if err != nil {
		t.Fatal(err)
	}
	if _, n := h.wakeCheck(b.ID); n != 1 {
		t.Fatal("o pedido do Studio não acordou")
	}
	if q := waitV3(t, h, b.ID, 2); len(q) != 1 || q[0].ID != st.ID {
		t.Fatalf("só o do Studio: %+v", q)
	}
	h.ackIDs(b.ID, st.ID, []int64{st.ID, antes.ID}, []int64{st.ID})
	if box := ponteBoxOf(h, b.ID); len(box) != 2 {
		t.Fatalf("ler o do Studio tirou as pausadas: %+v", box)
	}
	// 10 dias: nada vence; reinício: continua pausada
	*now = now.Add(10 * 24 * time.Hour)
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	h.mu.Unlock()
	_ = h.flush()
	h = telaReopen(t, dir, *now)
	if !h.isPaused(b.ID) || len(ponteBoxOf(h, b.ID)) != 2 {
		t.Fatalf("depois do reinício: pausada=%v caixa=%+v", h.isPaused(b.ID), ponteBoxOf(h, b.ID))
	}
	b2 := h.register("cc-b2", "B", "wsl", "/b", 9) // sessão nova assume a caixa
	h.mu.Lock()
	h.known["cc-b2"].Tool = ""
	h.mu.Unlock()
	if !h.isPaused(b2.ID) {
		t.Fatal("a sessão nova furou a pausa")
	}
	if err := h.setPause(b2.ID, false, false); err != nil {
		t.Fatal(err)
	}
	if _, n := h.wakeCheck(b2.ID); n != 1 {
		t.Fatal("retomar não acordou")
	}
	q := waitV3(t, h, b2.ID, 9)
	if len(q) != 2 || !strings.HasPrefix(q[0].Text, ponteResentPrefix) || q[1].Text != "durante" {
		t.Fatalf("retomada: %+v", q)
	}
}

func TestPonteInterromper(t *testing.T) {
	h, now, _ := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	telaSend(t, h, a.ID, "B", "velha")
	if err := h.setPause("", true, true); err != nil {
		t.Fatal(err)
	}
	if _, n := h.wakeCheck(b.ID); n != 0 || !h.isPaused(a.ID) {
		t.Fatal("não parou")
	}
	if err := h.setPause("", false, false); err != nil {
		t.Fatal(err)
	}
	if _, n := h.wakeCheck(b.ID); n != 0 || len(h.unreadSince(now.Add(time.Hour).UnixMilli())) != 0 {
		t.Fatal("a que já estava na ponte acordou depois de retomar")
	}
	if q := waitV3(t, h, b.ID, 2); len(q) != 1 {
		t.Fatalf("mas continua sendo entregue: %+v", q)
	}
	telaSend(t, h, a.ID, "B", "nova")
	if _, n := h.wakeCheck(b.ID); n != 1 {
		t.Fatal("a nova tem de acordar")
	}
}

// A espera do protocolo 3 volta na hora quando a pausa muda.
func TestPonteEsperaVoltaQuandoPausa(t *testing.T) {
	h, _, _ := telaHub(t)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	done := make(chan struct{})
	go func() {
		_, _ = h.waitProto(context.Background(), b.ID, 2, 20*time.Second, 3, nil, false)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	_ = h.setPause("", true, false)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a espera não voltou")
	}
}

func TestPonteHistorico(t *testing.T) {
	h, now, dir := telaHub(t)
	on := true
	h.hist.on = func() bool { return on }
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m := telaSend(t, h, a.ID, "B", "oi do histórico")
	waitV3(t, h, b.ID, 2)
	h.ackIDs(b.ID, m.ID, []int64{m.ID}, nil)
	seg, _ := h.sendFromStudio(b.ID, "ghp_"+strings.Repeat("a", 36))
	l := h.telaMsgs(ponteTelaQuery{Agent: b.ID}).Messages
	if len(l) != 2 || l[1].State != "lida" || l[1].Text != "oi do histórico" {
		t.Fatalf("conversa: %+v", l)
	}
	if e := h.hist.m[seg.ID]; !e.Secret || e.Text != "" {
		t.Fatalf("segredo no histórico: %+v", e)
	}
	if err := h.flushHist(true); err != nil {
		t.Fatal(err)
	}
	h2 := telaReopen(t, dir, *now)
	if l := h2.telaMsgs(ponteTelaQuery{Agent: b.ID, Q: "HISTORICO"}).Messages; len(l) != 1 {
		t.Fatalf("busca depois de reabrir: %+v", l)
	}
	on = false
	telaSend(t, h, a.ID, "B", "desligado")
	if len(h.hist.m) != 2 {
		t.Fatal("guardou com o histórico desligado")
	}
	on = true
	// tetos e prazo
	big := strings.Repeat("x", ponteHistMaxText+10)
	h.mu.Lock()
	for i := int64(1000); i < 1000+int64(ponteHistMaxBytes/ponteHistMaxText)+20; i++ {
		h.histAddLocked(ponteMsg{ID: i, At: now.UnixMilli(), Text: big}, "x", "y", "lida", false)
	}
	h.histTrimLocked(now.UnixMilli())
	total := 0
	for _, e := range h.hist.m {
		total += len(e.Text)
	}
	h.mu.Unlock()
	if total > ponteHistMaxBytes {
		t.Fatalf("teto: %d", total)
	}
	*now = now.Add(9 * 24 * time.Hour)
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	venceu := h.hist.m
	h.mu.Unlock()
	for id, e := range venceu {
		if e.State != "venceu" || e.Text != "" {
			t.Fatalf("passou do prazo: #%d %+v", id, e)
		}
	}
	if _, err := h.histClear(); err != nil {
		t.Fatal(err)
	}
	if x, _ := os.ReadFile(filepath.Join(dir, ponteHistName)); strings.Contains(string(x), "histórico") {
		t.Fatal("limpar deixou texto no arquivo")
	}
}

// A moldura traz data e idade; o cliente antigo recebe a data no texto.
func TestPonteMolduraComIdade(t *testing.T) {
	msg := func(d time.Duration) string {
		return ponteFormat(ponteMsg{From: "A", FromSide: "wsl", Text: "x", At: time.Now().Add(-d).UnixMilli()})
	}
	if f := msg(time.Minute); strings.Contains(f, "há ") || !strings.Contains(f, ", às ") {
		t.Fatalf("recente: %s", f)
	}
	if f := msg(3 * time.Hour); !strings.Contains(f, "há 3 horas") || strings.Contains(f, "desatualizada") {
		t.Fatalf("3 h: %s", f)
	}
	at := time.Now().Add(-49 * time.Hour)
	if f := msg(49 * time.Hour); !strings.Contains(f, "de "+at.Format("02/01")+" às "+at.Format("15:04")+", há 2 dias; pode estar desatualizada: confira com o usuário antes de agir") {
		t.Fatalf("2 dias: %s", f)
	}
	h, now, _ := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	h.register("cc-b", "B", "wsl", "/b", 2)
	h.bye("cc-b")
	telaSend(t, h, a.ID, "B", "pedido")
	*now = now.Add(48 * time.Hour)
	h.register("cc-b", "B", "wsl", "/b", 3)
	if q := waitV3(t, h, "cc-b", 3); len(q) != 1 || q[0].Text != "pedido" {
		t.Fatalf("cliente novo: %+v", q)
	}
	*now = now.Add(ponteInFlight + time.Second)
	q, _ := h.waitV2(context.Background(), "cc-b", 3, 0, nil)
	if len(q) != 1 || !strings.HasPrefix(q[0].Text, "[Mensagem de ") || !strings.Contains(q[0].Text, "há 2 dias; pode estar desatualizada") {
		t.Fatalf("cliente antigo: %+v", q)
	}
	if h.oldestUnread("cc-b") == 0 {
		t.Fatal("o hook não sabe a idade")
	}
}

// Caso de 28/12/2026: dois agentes com o mesmo nome, em pastas que no WSL são a
// mesma. Com um ligado, o envio pelo nome vai para ele; o que ficou no outro só
// muda de caixa quando o usuário pede.
func TestPonteNomeRepetidoPrefereLigadoEMover(t *testing.T) {
	h, _, _ := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	join := func(id, cwd string, pid int) {
		if _, err := h.join(ponteJoin{ID: id, Name: "INFRA-NET", Side: "wsl", Cwd: cwd, PID: pid, Session: "sess-1", Tool: "claude", UserName: true}); err != nil {
			t.Fatal(err)
		}
	}
	join("cc-velho", "/mnt/kingston/mcu/repo/infra/x", 2)
	h.bye("cc-velho")
	perdida := telaSend(t, h, a.ID, "INFRA-NET", "perdida")
	if perdida.State != "guardada" {
		t.Fatalf("%+v", perdida)
	}
	if _, err := h.moveBox("cc-velho", "cc-novo"); err == nil {
		t.Fatal("moveu sem haver ligado")
	}
	join("cc-novo", "/usr/local/mcu/repo/infra/x", 3)
	nova := telaSend(t, h, a.ID, "INFRA-NET", "nova")
	if box := ponteBoxOf(h, "cc-novo"); nova.State != "enviada" || len(box) != 1 {
		t.Fatalf("não preferiu o ligado: %+v %+v", nova, box)
	}
	var velho ponteTelaAgent
	for _, x := range h.telaAgents().Agents {
		if x.ID == "cc-velho" {
			velho = x
		}
	}
	if velho.Twin != "cc-novo" || !velho.Dup || !velho.TwinSame || velho.TwinCwd != "/usr/local/mcu/repo/infra/x" || velho.Stored != 1 {
		t.Fatalf("aviso de nome repetido: %+v", velho)
	}
	waitV3(t, h, "cc-novo", 3)
	h.ackIDs("cc-novo", nova.ID, []int64{nova.ID}, nil)
	if n, err := h.moveBox("cc-velho", "cc-novo"); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if _, n := h.wakeCheck("cc-novo"); n != 1 {
		t.Fatal("a movida não acordou o ligado")
	}
	if q := waitV3(t, h, "cc-novo", 3); len(q) != 1 || q[0].ID != perdida.ID {
		t.Fatalf("movida: %+v", q)
	}
	h.ackIDs("cc-novo", perdida.ID, []int64{perdida.ID}, nil)
	if e := h.estado(a.ID); e[1].State != "lida" {
		t.Fatalf("recibo da movida: %+v", e)
	}
	if _, err := h.moveBox(a.ID, "cc-novo"); err == nil {
		t.Fatal("moveu entre agentes de nomes diferentes")
	}
}

// Para outro PC: apagada ou pausada antes de sair não sai; já saindo, não apaga.
func TestPonteApagarOutroPC(t *testing.T) {
	h, _, _ := telaHub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	h.redeSetAgents("peer1", "brian", "Brian", []redeAgent{{Key: "k", Name: "X", Online: true}}, true)
	px := ponteRedeProxyID("peer1", "k")
	m1 := telaSend(t, h, a.ID, "brian/X", "um")
	_ = h.setPause("", true, false)
	if len(h.redeOutbox("peer1")) != 0 || h.redeBegin(px, m1.ID) {
		t.Fatal("saiu com a ponte pausada")
	}
	_ = h.setPause("", false, false)
	if r, _ := h.erase(ponteEraseSel{IDs: []int64{m1.ID}}, false); r.Waiting != 1 || h.redeBegin(px, m1.ID) {
		t.Fatalf("apagada saiu: %+v", r)
	}
	m2 := telaSend(t, h, a.ID, "brian/X", "dois")
	if !h.redeBegin(px, m2.ID) {
		t.Fatal("não saiu")
	}
	if r, _ := h.erase(ponteEraseSel{IDs: []int64{m2.ID}}, false); r.Remote != 1 || r.Waiting != 0 {
		t.Fatalf("saindo: %+v", r)
	}
	h.redeForwarded(px, m2.ID, "enviada")
	if r, _ := h.erase(ponteEraseSel{IDs: []int64{m2.ID}}, false); r.Remote != 1 {
		t.Fatalf("já foi: %+v", r)
	}
	if !h.redeApply(m2.ID, "apagada", nil) || h.estado(a.ID)[0].State != "apagada" || len(ponteBoxOf(h, a.ID)) != 0 {
		t.Fatal("apagada no outro PC")
	}
}

func telaHTTP(t *testing.T, tok, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, ponteAddr.url+path, strings.NewReader(body))
	req.Header.Set(tokenHeader, tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

// O token dos agentes abre só os caminhos de agente: nada da tela, nem o resto do Studio.
func TestPonteTokenDeAgenteNaoAbreATela(t *testing.T) {
	startPonteStudio(t)
	s := newServer("janela", 1, "", newHub(false)).(*server)
	if s.ponteToken == "" || s.ponteToken == s.token {
		t.Fatal("o token dos agentes tem de ser outro")
	}
	do := func(tok, method, path string) int {
		req, _ := http.NewRequest(method, "http://127.0.0.1:1"+path, strings.NewReader(`{"id":"x","name":"t","agent":"cc-b","on":true}`))
		req.Host = "127.0.0.1:1"
		req.Header.Set(tokenHeader, tok)
		w := &telaRec{h: http.Header{}}
		s.serveLocal(w, req)
		return w.code
	}
	if c := do(s.ponteToken, "POST", "/api/ponte/agents"); c != 200 {
		t.Fatalf("agente: %d", c)
	}
	for _, p := range []string{"", "/", "/conversa?id=cc-b", "/texto?id=1", "/apagar", "/pausar", "/mover", "/historico", "/../mensagens"} {
		for _, m := range []string{"GET", "POST"} {
			if c := do(s.ponteToken, m, "/api/ponte/mensagens"+p); c != http.StatusForbidden {
				t.Fatalf("%s %s com o token de agente: %d", m, p, c)
			}
			if c := do("outro", m, "/api/ponte/mensagens"+p); c != http.StatusUnauthorized {
				t.Fatalf("%s %s sem token: %d", m, p, c)
			}
		}
	}
	for _, p := range []string{"/api/ponte/enable", "/api/ponte", "/api/settings", "/api/pausa", "/api/chat", "/ws"} {
		if c := do(s.ponteToken, "POST", p); c != http.StatusForbidden {
			t.Fatalf("%s com o token de agente: %d", p, c)
		}
	}
	if c := do(s.token, "GET", "/api/ponte/mensagens"); c != 200 {
		t.Fatalf("janela: %d", c)
	}
	w := &telaRec{h: http.Header{}}
	req, _ := http.NewRequest("GET", "http://x/api/ponte/mensagens", nil)
	if s.servePonte(w, req, "celular"); w.code != http.StatusForbidden {
		t.Fatalf("remoto: %d", w.code)
	}
}

type telaRec struct {
	h    http.Header
	code int
}

func (r *telaRec) Header() http.Header { return r.h }
func (r *telaRec) WriteHeader(c int)   { r.code = c }
func (r *telaRec) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = 200
	}
	return len(b), nil
}

// De ponta a ponta com o servidor MCP de verdade: o que já estava no programa do
// agente e foi apagado não é mostrado; o pausado só depois de retomar.
func TestPonteMCPApagadaEPausada(t *testing.T) {
	old := ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { ponteRegisterDelay = old })
	startPonteStudio(t)
	a := ponte.register("cc-a", "A", "windows", `C:\a`, 1)
	p := startMCP(t, "--nome", "B", "--lado", "wsl", "--sessao", "tela-b")
	p.init(t)
	for i := 0; i < 200 && len(ponte.list()) < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	arrive := func(text string) ponteMsg { // espera chegar ao programa e ser confirmada
		m := telaSend(t, ponte, a.ID, "B", text)
		for i := 0; i < 200; i++ {
			if e := ponte.estado(a.ID); e[0].State == "entregue" {
				return m
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("não chegou ao programa")
		return m
	}
	m := arrive("APAGADA")
	if c, r := telaHTTP(t, "tok", "POST", "/api/ponte/mensagens/apagar", fmt.Sprintf(`{"ids":[%d]}`, m.ID)); c != 200 || r["delivered"] != 1.0 || r["old_client"] != 0.0 {
		t.Fatalf("apagar: %d %v", c, r)
	}
	if got := p.call(t, "ponte_aguardar", map[string]any{"segundos": 1}); strings.Contains(got, "APAGADA") || !strings.Contains(got, "Nenhuma mensagem") {
		t.Fatalf("mostrou a apagada: %s", got)
	}
	arrive("RETIDA")
	if c, _ := telaHTTP(t, "tok", "POST", "/api/ponte/mensagens/pausar", `{"on":true}`); c != 200 {
		t.Fatal(c)
	}
	if got := p.call(t, "ponte_aguardar", map[string]any{"segundos": 1}); strings.Contains(got, "RETIDA") || !strings.Contains(got, "pausou a entrega") {
		t.Fatalf("pausada: %s", got)
	}
	if c, _ := telaHTTP(t, "tok", "POST", "/api/ponte/mensagens/pausar", `{"on":false}`); c != 200 {
		t.Fatal(c)
	}
	if got := p.call(t, "ponte_aguardar", map[string]any{"segundos": 5}); !strings.Contains(got, "RETIDA") {
		t.Fatalf("retomada: %s", got)
	}
	if e := ponte.estado(a.ID); e[0].State != "lida" {
		t.Fatalf("estado: %+v", e[0])
	}
}

// Envio, espera, pausa, apagar e a tela ao mesmo tempo (para o -race).
func TestPonteTelaConcorrente(t *testing.T) {
	h, _, _ := telaHub(t)
	h.now = time.Now
	h.register("cc-a", "A", "windows", `C:\a`, 1)
	h.register("cc-b", "B", "wsl", "/b", 2)
	var wg sync.WaitGroup
	run := func(f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				f(i)
			}
		}()
	}
	run(func(int) { _, _ = h.send("cc-a", "B", "oi") })
	run(func(int) {
		q, _ := h.waitProto(context.Background(), "cc-b", 2, 0, 3, nil, false)
		var ids []int64
		for _, m := range q {
			ids = append(ids, m.ID)
		}
		if len(ids) > 0 {
			h.ackIDs("cc-b", ids[len(ids)-1], ids, nil)
		}
	})
	run(func(i int) { _ = h.setPause("", i%2 == 0, i%10 == 0) })
	run(func(int) { _, _ = h.erase(ponteEraseSel{Agent: "cc-b"}, false) })
	run(func(int) { h.telaAgents(); h.telaMsgs(ponteTelaQuery{Q: "oi"}); _ = h.flush(); _ = h.flushHist(true) })
	run(func(int) { h.notifyWait(context.Background(), "cc-b", 0); h.estado("cc-a"); h.tick() })
	wg.Wait()
}

// A busca: texto, remetente, destino e número; sem maiúsculas nem acentos;
// palavras em qualquer ordem; com os filtros e a página em volta de uma mensagem.
func TestPonteBusca(t *testing.T) {
	h, now, _ := telaHub(t)
	a := h.register("cc-a", "MOBI-SERVER", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	longa := telaSend(t, h, a.ID, "B", strings.Repeat("ção ", 2000)+"a CONFIGURAÇÃO do relé mudou "+strings.Repeat("fim ", 2000))
	waitV3(t, h, b.ID, 2)
	h.ackIDs(b.ID, longa.ID, []int64{longa.ID}, nil) // lida: só no histórico
	*now = now.Add(25 * time.Hour)
	a.Seen, b.Seen = now.UnixMilli(), now.UnixMilli()
	h.agents[a.ID].Seen, h.agents[b.ID].Seen = now.UnixMilli(), now.UnixMilli()
	nova := telaSend(t, h, b.ID, "MOBI-SERVER", "configuracao nova do portão")
	find := func(q ponteTelaQuery) (ids []int64) {
		for _, m := range h.telaMsgs(q).Messages {
			ids = append(ids, m.ID)
		}
		return
	}
	is := func(name string, got []int64, want ...int64) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: %v, esperado %v", name, got, want)
		}
	}
	is("acento e ordem", find(ponteTelaQuery{Q: "RELE configuracao"}), longa.ID)
	is("dos dois lados", find(ponteTelaQuery{Q: "configuração"}), nova.ID, longa.ID)
	is("remetente ou destino com texto", find(ponteTelaQuery{Q: "mobi-server PORTAO"}), nova.ID)
	is("número", find(ponteTelaQuery{Q: fmt.Sprintf("#%d", longa.ID)}), longa.ID)
	is("falta uma palavra", find(ponteTelaQuery{Q: "configuracao inexistente"}))
	is("não entregues", find(ponteTelaQuery{Q: "configuracao", State: "guardada"}), nova.ID)
	is("antigas", find(ponteTelaQuery{Q: "configuracao", Before: now.Add(-24 * time.Hour).UnixMilli()}), longa.ID)
	m := h.telaMsgs(ponteTelaQuery{Q: "rele"}).Messages[0]
	if !strings.HasPrefix(m.Text, "…") || !strings.Contains(m.Text, "CONFIGURAÇÃO do relé") || len(m.Text) > 600 || !m.Cut {
		t.Fatalf("trecho: %q", m.Text)
	}
	if full, _ := h.telaText(longa.ID); len(full) < 10000 {
		t.Fatal("o texto inteiro sumiu")
	}
	if f, _ := ponteFold("AC\u0327A\u0303O", false); f != "acao" {
		t.Fatalf("acento solto: %q", f)
	}
}

// Com o histórico no teto (3000 mensagens, 2 MB), a busca continua rápida, e a
// conversa abre no ponto certo.
func TestPonteBuscaNoTetoERapida(t *testing.T) {
	h, now, _ := telaHub(t)
	body := strings.Repeat("configuração do módulo ", ponteHistMaxBytes/ponteHistMax/26)
	h.mu.Lock()
	for i := int64(1); i <= ponteHistMax; i++ {
		h.histAddLocked(ponteMsg{ID: i, At: now.UnixMilli(), From: "A", To: "B", Text: body}, "cc-a", "cc-b", "lida", false)
	}
	h.hist.m[7].Text += "agulha"
	h.histTrimLocked(now.UnixMilli())
	n := len(h.hist.m)
	h.mu.Unlock()
	if n < ponteHistMax*9/10 {
		t.Fatalf("o histórico não ficou cheio: %d", n)
	}
	start := time.Now()
	p := h.telaMsgs(ponteTelaQuery{Q: "AGULHA modulo"})
	pior := h.telaMsgs(ponteTelaQuery{Q: "modulo configuracao"})
	took := time.Since(start) / 2
	t.Logf("%d mensagens: %v por busca", n, took)
	if len(p.Messages) != 1 || p.Messages[0].ID != 7 || pior.Total != n || len(pior.Messages) != ponteTelaMax || !pior.More {
		t.Fatalf("resultado: %d; %d de %d", len(p.Messages), len(pior.Messages), pior.Total)
	}
	if took > time.Second {
		t.Fatalf("lenta: %v", took)
	}
	c := h.telaMsgs(ponteTelaQuery{Agent: "cc-b", Around: 1000})
	if !c.Newer || !c.More || c.Messages[0].ID != 1050 || c.Messages[50].ID != 1000 {
		t.Fatalf("em volta: %d..., mais novas %v", c.Messages[0].ID, c.Newer)
	}
	next := h.telaMsgs(ponteTelaQuery{Agent: "cc-b", Upto: c.Messages[len(c.Messages)-1].ID - 1})
	if next.Messages[0].ID != c.Messages[len(c.Messages)-1].ID-1 {
		t.Fatal("a página seguinte pulou")
	}
}
