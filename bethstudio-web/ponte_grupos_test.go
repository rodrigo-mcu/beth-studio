package main

// "Ponte só dentro deste grupo" (ponte_grupos.go): a regra e cada caminho de entrega.

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPonteMayTalk(t *testing.T) {
	free, g1, g2 := ponteGroupSide{}, ponteGroupSide{Only: "1"}, ponteGroupSide{Only: "2"}
	guest1 := ponteGroupSide{Guest: []string{"1"}}
	g2in1, g1in2 := ponteGroupSide{Only: "2", Guest: []string{"1"}}, ponteGroupSide{Only: "1", Guest: []string{"2"}}
	unsure := ponteGroupSide{Unsure: true}
	for i, c := range []struct {
		a, b ponteGroupSide
		want bool
	}{
		{free, free, true}, {g1, g1, true}, {g1, free, false}, {g1, g2, false},
		{guest1, g1, true}, {guest1, free, true}, {guest1, g2, false},
		{g2in1, g1, false}, // o grupo 2 não liberou ninguém do 1
		{g2in1, g1in2, true}, {g2in1, g2, true}, {g2in1, free, false},
		{unsure, free, false}, {unsure, g1, false}, {unsure, unsure, false},
	} {
		if ponteMayTalk(c.a, c.b) != c.want || ponteMayTalk(c.b, c.a) != c.want {
			t.Errorf("%d: %+v e %+v: quero %v nos dois sentidos", i, c.a, c.b, c.want)
		}
	}
}

// grpWorld: grupo G com A e B; C e COORDENADOR fora.
type grpWorld struct {
	h          *ponteHub
	now        *time.Time
	s          *groupStore
	g          string
	a, b, c, k string
}

func grpID(i int) string { return "cc-" + rqSID(i) }

func newGrpWorld(t *testing.T) *grpWorld {
	t.Helper()
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	w := &grpWorld{s: testGroupStore(t), a: grpID(0), b: grpID(1), c: grpID(2), k: grpID(3)}
	w.h, w.now, _ = telaHub(t)
	w.g = mustGroup(t, w.s, "Segredo", gm(0), gm(1))
	w.s.changed = w.h.groupsChanged
	agentGroups.Store(w.s)
	w.h.register(w.a, "ALFA", "windows", `C:\alfa`, 1)
	w.h.register(w.b, "BETA", "wsl", "/beta", 2)
	w.h.register(w.c, "CARLOS", "windows", `C:\carlos`, 3)
	w.h.register(w.k, "COORDENADOR", "windows", `C:\coord`, 4)
	return w
}

func (w *grpWorld) only(t *testing.T, on bool) {
	t.Helper()
	if err := w.s.SetBridgeOnly(w.g, on); err != nil {
		t.Fatal(err)
	}
}

// barred: o envio é recusado, sem nada na fila nem nome do outro lado.
func (w *grpWorld) barred(t *testing.T, from, to string) {
	t.Helper()
	n := len(w.h.track)
	_, err := w.h.send(from, to, "assunto")
	if err == nil {
		t.Fatalf("passou de %s para %q", from, to)
	}
	if len(w.h.track) != n {
		t.Fatalf("ficou na fila: %s -> %q", from, to)
	}
	msg := strings.Replace(err.Error(), fmt.Sprintf("%q", to), "", 1)
	theirs := []string{"ALFA", "BETA", "alfa", "beta", "Segredo"}
	if from == w.a || from == w.b {
		theirs = []string{"CARLOS", "COORDENADOR", "carlos", "coord"}
	}
	for _, s := range theirs {
		if strings.Contains(msg, s) {
			t.Fatalf("o erro revela %q: %s", s, err)
		}
	}
}

func (w *grpWorld) ok(t *testing.T, from, to string) ponteMsg {
	t.Helper()
	return telaSend(t, w.h, from, to, "assunto")
}

func TestPonteGrupoDesligadoNadaMuda(t *testing.T) {
	w := newGrpWorld(t)
	w.ok(t, w.a, "CARLOS")
	w.ok(t, w.c, "BETA")
	if ponteGroupsOn() || len(w.h.listFor(w.c)) != 4 || w.h.retained != nil {
		t.Fatal("desligada, a opção não muda nada")
	}
	if _, err := w.h.send(w.c, "ninguem-x", "x"); err == nil || !strings.HasPrefix(err.Error(), "ninguém responde por") {
		t.Fatalf("%v", err)
	}
}

func TestPonteGrupoEnvio(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	w.ok(t, w.a, "BETA")
	w.ok(t, w.b, "alfa") // resposta
	w.ok(t, w.c, "COORDENADOR")
	for _, to := range []string{"ALFA", "alfa", "@ALFA", w.a, rqSID(0), "agente ALFA", "alf", "BETA", "wsl", w.b} {
		w.barred(t, w.c, to)
	}
	w.barred(t, w.a, "CARLOS")
	w.barred(t, w.b, w.c)
	w.barred(t, w.k, "ALFA") // o COORDENADOR não tem passe livre
	// o destino que não existe dá o mesmo texto do barrado
	_, e1 := w.h.send(w.c, "ALFA", "x")
	_, e2 := w.h.send(w.c, "NADA", "x")
	if strings.ReplaceAll(e1.Error(), "ALFA", "NADA") != e2.Error() {
		t.Fatalf("o erro revela quem existe:\n%s\n%s", e1, e2)
	}
	// ausente: também não guarda
	w.h.bye(w.a)
	w.barred(t, w.c, "ALFA")
	// apelido
	if _, err := w.h.setName(w.b, "BETA NOVO"); err != nil {
		t.Fatal(err)
	}
	w.barred(t, w.c, "BETA")
}

// Por lado, só os alcançáveis contam; por nome, um barrado nunca vira outro agente parecido.
func TestPonteGrupoEscolha(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	if m := w.ok(t, w.c, "windows"); m.To != "COORDENADOR" {
		t.Fatalf("lado: %+v", m)
	}
	if m := w.ok(t, w.b, "windows"); m.To != "ALFA" {
		t.Fatalf("lado, de dentro: %+v", m)
	}
	w.h.register(grpID(5), "ALF", "windows", `C:\outra`, 6) // "ALFA" contém "ALF"
	w.barred(t, w.c, "ALFA")
	// um barrado chamado "windows" não impede a escolha por lado
	w.h.register(w.a, "windows", "windows", `C:\alfa`, 1)
	if _, err := w.h.setName(w.a, "windows"); err != nil {
		t.Fatal(err)
	}
	w.h.bye(grpID(5))
	if m := w.ok(t, w.c, "windows"); m.To != "COORDENADOR" {
		t.Fatalf("%+v", m)
	}
}

func TestPonteGrupoLista(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	names := func(id string) string {
		var out []string
		for _, a := range w.h.listFor(id) {
			out = append(out, a.Name)
		}
		return strings.Join(out, " ")
	}
	if n := names(w.a); n != "ALFA BETA" {
		t.Fatal(n)
	}
	for _, id := range []string{w.c, "", "cc-desconhecido"} {
		if n := names(id); n != "CARLOS COORDENADOR" {
			t.Fatalf("%q vê %s", id, n)
		}
	}
	if len(w.h.list()) != 4 {
		t.Fatal("a tela do usuário mostra todos")
	}
}

// Identidade: /clear, volta com outro id, nome igual, comando de terminal.
func TestPonteGrupoIdentidade(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	// /clear: a sessão nova ainda não está no cadastro
	if _, err := w.h.join(ponteJoin{ID: w.a, Name: "ALFA", Side: "windows", Cwd: `C:\alfa`, PID: 1, Session: rqSID(8), Tool: "claude"}); err != nil {
		t.Fatal(err)
	}
	w.barred(t, w.a, "CARLOS")
	w.ok(t, w.a, "BETA")
	// o Claude do grupo pelo comando de terminal: não dá para saber quem é
	cli, _ := w.h.join(ponteJoin{Side: "windows", Cwd: `C:\qualquer`, PID: 50, Tool: "terminal", Transient: true})
	for _, to := range []string{"CARLOS", "BETA"} {
		if _, err := w.h.send(cli.ID, to, "x"); err == nil || !strings.Contains(err.Error(), "não sabe de qual conversa") {
			t.Fatalf("terminal -> %s: %v", to, err)
		}
	}
	// servidor sem sessão na pasta de um agente do grupo
	mcp, _ := w.h.join(ponteJoin{ID: "x1", Name: "SEM", Side: "windows", Cwd: `C:\p0`, PID: 51, Tool: "mcp"})
	if _, err := w.h.send(mcp.ID, "CARLOS", "x"); err == nil {
		t.Fatal("servidor sem sessão furou")
	}
	mcp2, _ := w.h.join(ponteJoin{ID: "x2", Name: "SEM2", Side: "windows", Cwd: `C:\longe`, PID: 52, Tool: "mcp"})
	w.ok(t, mcp2.ID, "CARLOS")
	// outra ferramenta está fora de grupo
	cx, _ := w.h.join(ponteJoin{Name: "CODEX", Side: "windows", Cwd: `C:\p0`, PID: 53, Tool: "codex"})
	w.ok(t, cx.ID, "CARLOS")
	w.barred(t, cx.ID, "BETA")
}

// Uma sessão nova com o nome e a pasta de um agente do grupo não herda a caixa dele.
func TestPonteGrupoNaoHerdaCaixa(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	w.h.bye(w.b)
	m := w.ok(t, w.a, "BETA")
	w.h.register(grpID(9), "BETA", "wsl", "/beta", 90)
	if q := waitV3(t, w.h, grpID(9), 90); len(q) != 0 {
		t.Fatalf("leu a caixa do grupo: %+v", q)
	}
	w.barred(t, grpID(9), "ALFA")
	w.h.register(w.b, "BETA", "wsl", "/beta", 91)
	if q := waitV3(t, w.h, w.b, 91); len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("o agente do grupo perdeu a mensagem: %+v", q)
	}
}

func TestPonteGrupoLiberados(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	if err := w.s.Allow(w.g, []groupMember{gm(3), gm(3), gm(0)}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.s.Snapshot().Groups[0].Guests); n != 1 {
		t.Fatalf("liberados: %d (repetido e membro não entram)", n)
	}
	w.ok(t, w.k, "ALFA")
	w.ok(t, w.b, "COORDENADOR")
	w.ok(t, w.k, "CARLOS") // continua falando com os de fora
	w.barred(t, w.c, "ALFA")
	// o nome não dá acesso
	if _, err := w.h.setName(w.c, "COORDENADOR"); err != nil {
		t.Fatal(err)
	}
	w.barred(t, w.c, "BETA")
	w.h.bye(w.k)
	w.h.register(grpID(9), "COORDENADOR", "windows", `C:\coord`, 90) // mesma pasta e nome, outra conversa
	w.barred(t, grpID(9), "ALFA")
	w.h.register(w.k, "COORDENADOR", "windows", `C:\coord`, 4)
	// a conversa trocou de sessão no mesmo terminal: segue liberada
	_, err := w.s.Follow(groupFollowIn{Host: "1@1", Live: map[int]bool{3: true}, Recs: []agentRecord{{Agent: "claude", SessionID: rqSID(7), Pane: 3, Host: "1@1", At: 200, Source: "clear"}}})
	if err != nil || w.s.Snapshot().Groups[0].Guests[0].Session != rqSID(7) {
		t.Fatalf("não acompanhou: %v %+v", err, w.s.Snapshot().Groups[0].Guests)
	}
	w.h.register(grpID(7), "COORD 7", "windows", `C:\coord`, 70)
	w.ok(t, grpID(7), "ALFA")
	w.ok(t, w.k, "ALFA") // o servidor que ainda usa o id de antes
	// de outro grupo fechado: só com a permissão dos dois
	g2 := mustGroup(t, w.s, "Outro", func() groupMember { m := gm(3); m.Session = rqSID(7); return m }())
	if err := w.s.SetBridgeOnly(g2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.send(grpID(7), "ALFA", "x"); err == nil {
		t.Fatal("o outro grupo não liberou")
	}
	if err := w.s.Allow(g2, []groupMember{gm(0)}); err != nil {
		t.Fatal(err)
	}
	w.ok(t, grpID(7), "ALFA")
	w.barred(t, w.b, w.k) // BETA não foi liberado no outro
	// tirar a liberação
	d := w.s.Snapshot().Groups[0]
	if err := w.s.Disallow(w.g, d.Guests[0].ID); err != nil || w.s.Disallow(w.g, "nada") == nil {
		t.Fatal(err)
	}
	if _, err := w.h.send(grpID(7), "ALFA", "x"); err == nil {
		t.Fatal("continuou liberado")
	}
	if got := fmt.Sprint(openGroupStore(w.s.path, t.Logf).Snapshot()); got != fmt.Sprint(w.s.Snapshot()) {
		t.Fatal("o disco difere")
	}
}

// Um Claude novo no terminal do liberado não herda o acesso.
func TestPonteGrupoLiberadoTerminalReusado(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	if err := w.s.Allow(w.g, []groupMember{gm(3)}); err != nil {
		t.Fatal(err)
	}
	_, _ = w.s.Follow(groupFollowIn{Host: "1@1", Live: map[int]bool{3: true}, Recs: []agentRecord{{Agent: "claude", SessionID: rqSID(9), Pane: 3, Host: "1@1", At: 200, Source: "startup"}}})
	w.h.register(grpID(9), "NOVO", "windows", `C:\coord`, 90)
	w.barred(t, grpID(9), "ALFA")
}

// O que já estava na caixa quando a opção foi ligada.
func TestPonteGrupoRetem(t *testing.T) {
	w := newGrpWorld(t)
	m := w.ok(t, w.c, "BETA")
	in := w.ok(t, w.a, "BETA")
	w.only(t, true)
	if q := waitV3(t, w.h, w.b, 2); len(q) != 1 || q[0].ID != in.ID {
		t.Fatalf("protocolo 3: %+v", q)
	}
	waitV3(t, w.h, w.b, 2, in.ID)
	w.h.ack(w.b, in.ID)
	if q, _ := w.h.waitAs(context.Background(), w.b, 2, 0); len(q) != 0 {
		t.Fatalf("cliente antigo recebeu: %+v", q)
	}
	if _, n := w.h.wakeCheck(w.b); n != 0 || w.h.pendingForSession(rqSID(1)) || w.h.oldestUnread(w.b) != 0 {
		t.Fatal("a retida acordou o agente")
	}
	if u := w.h.unreadSince(w.now.Add(time.Hour).UnixMilli()); len(u) != 0 {
		t.Fatalf("leia a ponte: %+v", u)
	}
	p := w.h.telaMsgs(ponteTelaQuery{Agent: w.b, State: "guardada"})
	if len(p.Messages) != 1 || !p.Messages[0].Held || p.Messages[0].Text != "assunto" || w.h.telaAgents().Held != 1 {
		t.Fatalf("a tela não mostra a retida: %+v", p)
	}
	*w.now = w.now.Add(time.Hour)
	w.h.tick()
	if e := w.h.estado(w.c); len(e) != 1 || !e[0].Paused || e[0].Dest != nil || len(ponteBoxOf(w.h, w.c)) != 0 {
		t.Fatalf("estado: %+v", e)
	}
	w.only(t, false)
	if _, n := w.h.wakeCheck(w.b); n != 1 {
		t.Fatal("solta: devia acordar")
	}
	if q := waitV3(t, w.h, w.b, 2); len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("não entregou ao desligar: %+v", q)
	}
}

func TestPonteGrupoRetidaVence(t *testing.T) {
	w := newGrpWorld(t)
	m := w.ok(t, w.c, "BETA")
	w.only(t, true)
	*w.now = w.now.Add(ponteBoxTTL + time.Hour)
	w.h.tick()
	if len(ponteBoxOf(w.h, w.b)) != 0 || w.h.track[m.ID].State != "venceu" {
		t.Fatal("o prazo continua valendo")
	}
	if q := ponteBoxOf(w.h, w.c); len(q) != 1 || q[0].State != "venceu" {
		t.Fatalf("o remetente tem de saber: %+v", q)
	}
}

// A mensagem já estava com o programa do agente: ele confere antes de mostrar.
func TestPonteGrupoRetidaNoCliente(t *testing.T) {
	w := newGrpWorld(t)
	if _, err := w.h.join(ponteJoin{ID: w.b, Name: "BETA", Side: "wsl", Cwd: "/beta", PID: 2, Ver: 3}); err != nil {
		t.Fatal(err)
	}
	m := w.ok(t, w.c, "BETA")
	waitV3(t, w.h, w.b, 2)
	waitV3(t, w.h, w.b, 2, m.ID)
	w.only(t, true)
	in := w.ok(t, w.a, "BETA")
	waitV3(t, w.h, w.b, 2)
	waitV3(t, w.h, w.b, 2, in.ID)
	drop, hold := w.h.ackIDs(w.b, in.ID, []int64{m.ID, in.ID}, nil)
	if len(drop) != 0 || len(hold) != 1 || hold[0] != m.ID {
		t.Fatalf("drop=%v hold=%v", drop, hold)
	}
	if !w.h.clientPaused(w.b) || w.h.isPaused(w.b) {
		t.Fatal("para o programa, pausada; para o usuário, não")
	}
	if _, n := w.h.wakeCheck(w.b); n != 0 {
		t.Fatal("acordou")
	}
	in2 := w.ok(t, w.a, "BETA") // as do grupo continuam, e a leitura delas não leva a retida
	waitV3(t, w.h, w.b, 2)
	w.h.ackIDs(w.b, in2.ID, []int64{in2.ID}, nil)
	if q := ponteBoxOf(w.h, w.b); len(q) != 1 || q[0].ID != m.ID || q[0].Got {
		t.Fatalf("caixa: %+v", q)
	}
	w.only(t, false)
	if w.h.clientPaused(w.b) {
		t.Fatal("solta")
	}
	if drop, hold := w.h.ackIDs(w.b, m.ID, []int64{m.ID}, nil); len(drop)+len(hold) != 0 {
		t.Fatal("solta: pode mostrar")
	}
}

func TestPonteGrupoStudioFalaComTodos(t *testing.T) {
	w := newGrpWorld(t)
	w.only(t, true)
	if _, err := w.h.sendFromStudio(w.b, "pausa"); err != nil {
		t.Fatal(err)
	}
	if q := waitV3(t, w.h, w.b, 2); len(q) != 1 {
		t.Fatalf("%+v", q)
	}
	got := ""
	w.h.setStudioInbox(func(_, name, _ string) error { got = name; return nil })
	if _, err := w.h.setName(w.c, "studio"); err != nil { // um barrado com o nome do Studio
		t.Fatal(err)
	}
	if _, err := w.h.send(w.a, "studio", "pronto"); err != nil || got != "ALFA" {
		t.Fatalf("%v %q", err, got)
	}
}

// Outro PC está fora de qualquer grupo, mesmo liberado na ponte entre PCs.
func TestPonteGrupoRede(t *testing.T) {
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	a, b, _, _, bMobi := redeCenario(t)
	ctx := context.Background()
	sid := rqSID(0)
	x := a.h.register("cc-"+sid, "GRUPO", "windows", `C:\grupo`, 13)
	if err := a.r.setAllow(a.peer(t).ID, "name", "GRUPO", true); err != nil {
		t.Fatal(err)
	}
	a.r.refreshAllowed()
	held := telaSend(t, a.h, x.ID, "brian/MOBI-SERVER", "antes") // ainda não saiu
	b.tick(ctx)
	if redeHas(b.h.list(), "rodrigo/GRUPO") == nil {
		b.r.mu.Lock()
		b.r.lastList = map[string]time.Time{}
		b.r.mu.Unlock()
		b.tick(ctx)
	}
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	if err := s.SetBridgeOnly(g, true); err != nil {
		t.Fatal(err)
	}
	if l := a.r.redeListFor(a.peer(t)); len(l) != 1 || l[0].Name != "MOBI-SERVER" {
		t.Fatalf("o outro PC vê: %+v", l)
	}
	if _, err := a.h.send(x.ID, "brian/MOBI-SERVER", "depois"); err == nil {
		t.Fatal("saiu para outro PC")
	}
	pid := b.peer(t).ID
	a.tick(ctx)
	if len(ponteBoxOf(b.h, bMobi.ID)) != 0 || a.h.redeBegin(ponteRedeProxyID(a.peer(t).ID, bMobi.ID), held.ID) {
		t.Fatal("a retida foi para o outro PC")
	}
	// o outro PC ainda tem o agente na lista antiga: recusa como a quem não existe
	var out map[string]any
	err := b.r.call(ctx, b.peer(t).FP, a.addr(), "/rede/v1/msg", map[string]any{"uid": "u1", "from_key": bMobi.ID, "from_name": "MOBI-SERVER", "to_key": x.ID, "to_name": "GRUPO", "text": "oi"}, &out)
	if err == nil || !strings.Contains(err.Error(), errPonteRedeTarget.Error()) || len(ponteBoxOf(a.h, x.ID)) != 0 {
		t.Fatalf("entrou de outro PC: %v (%s)", err, pid)
	}
	if err := s.SetBridgeOnly(g, false); err != nil {
		t.Fatal(err)
	}
	a.tick(ctx)
	if q := ponteBoxOf(b.h, bMobi.ID); len(q) != 1 {
		t.Fatalf("desligada, a retida vai: %+v", q)
	}
}

func TestPonteGrupoComandar(t *testing.T) {
	c, f := newFakeCmd(t)
	f.set.ComandarQualquer = true
	f.alive[5], f.agents[5] = true, "claude"
	wall := false
	c.d.barred = func(cl ponteCaller, pane int) bool { return wall }
	me := ponteCaller{ID: "a", Name: "A", Pane: 1}
	ch, _, err := c.Open(context.Background(), me, ponteOpenReq{Tool: "claude", Cwd: `C:\x`})
	if err != nil {
		t.Fatal(err)
	}
	wall = true
	child := fmt.Sprint(ch.Pane)
	for _, ref := range []string{"5", child} {
		if _, err := c.Write(me, ref, "oi"); err != errPonteCmdGroup {
			t.Fatalf("escrever em %s: %v", ref, err)
		}
		if _, _, err := c.Screen(me, ref, 10); err != errPonteCmdGroup {
			t.Fatalf("ler %s: %v", ref, err)
		}
		if _, _, _, err := c.Wait(context.Background(), me, ref, 0); err != errPonteCmdGroup {
			t.Fatalf("esperar %s: %v", ref, err)
		}
	}
	if len(f.pasted[5]) != 0 {
		t.Fatal("colou")
	}
	if _, _, err := c.Open(context.Background(), ponteCaller{ID: ponteCmdStudio, Pane: -1}, ponteOpenReq{Tool: "claude", Cwd: `C:\x`}); err != nil {
		t.Fatalf("a pessoa pela tela: %v", err)
	}
	if _, err := c.Close(me, child); err != nil {
		t.Fatalf("fechar o que abriu: %v", err)
	}
}

func TestPonteGrupoComandarPeloTerminal(t *testing.T) {
	w := newGrpWorld(t)
	withTestSettings(t, "7", 0, 2)
	old := ponte
	ponte = w.h
	t.Cleanup(func() { ponte = old })
	h, host := newHub(false), settings.hostID()
	for _, i := range []int{0, 1, 2} {
		writeTestRecord(t, agentRecord{Agent: "claude", SessionID: rqSID(i), Pane: i, Host: host, At: 10})
	}
	if h.ponteCmdBarred(ponteCaller{ID: w.c, Pane: 2}, 0) {
		t.Fatal("desligada")
	}
	w.only(t, true)
	cli, _ := w.h.join(ponteJoin{Side: "windows", Cwd: `C:\q`, PID: 50, Tool: "terminal", Transient: true})
	for i, c := range []struct {
		cl   ponteCaller
		pane int
		want bool
	}{
		{ponteCaller{ID: w.c, Pane: 2}, 0, true}, {ponteCaller{ID: w.a, Pane: 0}, 1, false}, {ponteCaller{ID: w.a, Pane: 0}, 2, true},
		{ponteCaller{ID: cli.ID, Pane: 0}, 2, true}, {ponteCaller{ID: cli.ID, Pane: 0}, 1, false}, {ponteCaller{ID: cli.ID, Pane: -1}, 2, true},
	} {
		if h.ponteCmdBarred(c.cl, c.pane) != c.want {
			t.Errorf("%d: quero %v", i, c.want)
		}
	}
}

// Pelas rotas HTTP, como os clientes já instalados chamam (sem nenhum campo novo).
func TestPonteGrupoHTTPeMCP(t *testing.T) {
	prevG, prevD := agentGroups.Load(), ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { agentGroups.Store(prevG); ponteRegisterDelay = prevD })
	startPonteStudio(t)
	s := testGroupStore(t)
	g := mustGroup(t, s, "Segredo", gm(0))
	s.changed = ponte.groupsChanged
	agentGroups.Store(s)
	ponte.register(grpID(2), "CARLOS", "windows", `C:\carlos`, 3)
	p := startMCP(t, "--nome", "ALFA", "--lado", "wsl", "--sessao", rqSID(0))
	p.init(t)
	for i := 0; i < 200 && len(ponte.list()) < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	m := telaSend(t, ponte, grpID(2), "ALFA", "DE-FORA")
	for i := 0; i < 200 && ponte.estado(grpID(2))[0].State != "entregue"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.SetBridgeOnly(g, true); err != nil {
		t.Fatal(err)
	}
	if txt := p.call(t, "ponte_aguardar", map[string]any{"segundos": 1}); strings.Contains(txt, "DE-FORA") || strings.Contains(txt, "CARLOS") {
		t.Fatalf("o agente viu a retida: %s", txt)
	}
	if txt := p.call(t, "ponte_agentes", map[string]any{}); strings.Contains(txt, "CARLOS") || !strings.Contains(txt, "ALFA") {
		t.Fatal(txt)
	}
	if txt := p.call(t, "ponte_enviar", map[string]any{"para": "CARLOS", "mensagem": "x"}); !strings.Contains(txt, "só funciona dentro do grupo") {
		t.Fatal(txt)
	}
	if err := s.SetBridgeOnly(g, false); err != nil {
		t.Fatal(err)
	}
	if txt := p.call(t, "ponte_aguardar", map[string]any{"segundos": 30}); strings.Count(txt, "DE-FORA") != 1 {
		t.Fatalf("solta, a #%d devia aparecer uma vez: %s", m.ID, txt)
	}
}

func TestAgentGroupsAPIPonte(t *testing.T) {
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	withTestSettings(t, "7")
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	h := newHub(false)
	h.groups = newGroupOpener(context.Background(), s, groupOpenDeps{now: time.Now})
	srv := &server{hub: h}
	do := func(p, body string) (int, string) {
		rec := httptest.NewRecorder()
		srv.serveAgentGroups(rec, httptest.NewRequest("POST", agentGroupsRoute+p, strings.NewReader(body)), "")
		return rec.Code, rec.Body.String()
	}
	if code, _ := do("/ponte", `{"group":"`+g+`"}`); code != http.StatusBadRequest {
		t.Fatal("sem on")
	}
	if _, b := do("/ponte", `{"group":"`+g+`","on":true}`); !strings.Contains(b, `"ok":true`) || !ponteGroupsOn() {
		t.Fatal(b)
	}
	if _, b := do("/liberar", `{"group":"`+g+`","panes":[77]}`); !strings.Contains(b, `"ok":false`) {
		t.Fatal(b)
	}
	other := mustGroup(t, s, "H", gm(3))
	if s.SetBridgeOnly(other, true) != nil || s.Allow(g, []groupMember{gm(3)}) != nil {
		t.Fatal("preparo")
	}
	v := h.groupsView(time.Now(), false)["groups"].([]groupView)[0]
	if !v.BridgeOnly || len(v.Guests) != 1 || v.Guests[0].Other != "H" || v.Guests[0].Pane != -1 {
		t.Fatalf("%+v", v)
	}
	if _, b := do("/bloquear", `{"group":"`+g+`","member":"`+v.Guests[0].ID+`"}`); !strings.Contains(b, `"ok":true`) || len(s.Snapshot().Groups[0].Guests) != 0 {
		t.Fatal(b)
	}
}

// O diagnóstico não diz de quem é o pedido: com um grupo fechado, sem nomes nem pastas.
func TestPonteGrupoDiagnostico(t *testing.T) {
	w := newGrpWorld(t)
	old, oldS := ponte, settings.ponte()
	ponte = w.h
	t.Cleanup(func() { ponte = old; _ = settings.setPonte(oldS) })
	withTestSettings(t, "7")
	_ = settings.setPonte(PonteSettings{Enabled: true})
	ponteTerms.mu.Lock()
	prev := ponteTerms.list
	ponteTerms.list = []ponteTermAgent{{Side: "windows", Tool: "claude", Cwd: `C:\alfa`, PID: 1, Pane: 1}}
	ponteTerms.mu.Unlock()
	t.Cleanup(func() { ponteTerms.mu.Lock(); ponteTerms.list = prev; ponteTerms.mu.Unlock() })
	oldD := ponteDiagDistros
	ponteDiagDistros = func() []string { return nil }
	t.Cleanup(func() { ponteDiagDistros = oldD })
	get := func(key any) string {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/ponte/diagnostico", strings.NewReader("{}"))
		if key != nil {
			r = r.WithContext(context.WithValue(r.Context(), key, true))
		}
		(&server{hub: newHub(false)}).servePonte(rec, r, "")
		return rec.Body.String()
	}
	if b := get(ponteFromAgentKey{}); !strings.Contains(b, "ALFA") {
		t.Fatalf("desligada, como sempre: %s", b)
	}
	w.only(t, true)
	for _, k := range []any{ponteFromAgentKey{}, ponteFromWSLKey{}} {
		if b := get(k); strings.Contains(b, "ALFA") || strings.Contains(b, "alfa") || !strings.Contains(b, `"total":1`) {
			t.Fatalf("revela: %s", b)
		}
	}
	if b := get(nil); !strings.Contains(b, "ALFA") {
		t.Fatal("a janela do usuário vê tudo")
	}
}

// O que já foi lido ou estava em voo: nem confirmação atrasada, nem recibo, nem o estado do
// terminal do outro lado passam.
func TestPonteGrupoDepoisDeFechar(t *testing.T) {
	w := newGrpWorld(t)
	w.h.dest = func(sid string) (ponteDestView, bool) { return ponteDestView{State: "parado"}, true }
	if _, err := w.h.join(ponteJoin{ID: w.b, Name: "BETA", Side: "wsl", Cwd: "/beta", PID: 2, Ver: 3}); err != nil {
		t.Fatal(err)
	}
	read := w.ok(t, w.c, "BETA")
	waitV3(t, w.h, w.b, 2)
	waitV3(t, w.h, w.b, 2, read.ID)
	w.h.ack(w.b, read.ID)
	*w.now = w.now.Add(time.Hour)
	if e := w.h.estado(w.c); e[0].Dest == nil || len(w.h.unanswered(time.Minute)) != 1 {
		t.Fatalf("aberta, mostra o terminal do destino: %+v", e)
	}
	if _, err := w.h.join(ponteJoin{ID: w.b, Name: "BETA", Side: "wsl", Cwd: "/beta", PID: 2, Ver: 3}); err != nil {
		t.Fatal(err)
	}
	w.h.register(w.c, "CARLOS", "windows", `C:\carlos`, 3)
	fly := w.ok(t, w.c, "BETA")
	waitV3(t, w.h, w.b, 2) // oferecida, ainda sem confirmação
	w.only(t, true)
	for _, e := range w.h.estado(w.c) {
		if e.Dest != nil {
			t.Fatalf("mostra o terminal do outro lado: %+v", e)
		}
	}
	if len(w.h.unanswered(time.Minute)) != 0 {
		t.Fatal("sem resposta por causa do grupo: não é pendência")
	}
	waitV3(t, w.h, w.b, 2, fly.ID)
	if q := ponteBoxOf(w.h, w.b); len(q) != 1 || q[0].Got {
		t.Fatalf("a confirmação atrasada entregou a retida: %+v", q)
	}
	for _, a := range w.h.list() {
		if a.ID == w.b && a.Stored != 0 {
			t.Fatal("a retida conta como esperando o agente")
		}
	}
	// religar o agente não o acorda pela retida
	a, err := w.h.join(ponteJoin{ID: w.b, Name: "BETA", Side: "wsl", Cwd: "/beta", PID: 22, Ver: 3})
	if err != nil || a.lastSent >= fly.ID {
		t.Fatalf("%v %+v", err, a)
	}
	*w.now = w.now.Add(ponteBoxTTL + time.Hour)
	w.h.tick()
	if w.h.erased[fly.ID] == 0 {
		t.Fatal("vencida: o programa do agente não pode mostrá-la depois")
	}
}

// O hub recusa por si o que chega de outro PC, mesmo que a camada de rede deixe passar.
func TestPonteGrupoRedeHub(t *testing.T) {
	w := newGrpWorld(t)
	w.h.dest = func(string) (ponteDestView, bool) { return ponteDestView{State: "parado"}, true }
	peer := "0123456789abcdef"
	proxy := ponteRedeProxyID(peer, "k")
	w.h.mu.Lock()
	w.h.rede[proxy] = &ponteAgent{ID: proxy, Name: "outro/X", peer: peer, rkey: "k", PC: "Outro"}
	w.h.mu.Unlock()
	w.ok(t, w.a, "outro/X")
	if len(w.h.redeOutbox(peer)) != 1 {
		t.Fatal("aberta, vai")
	}
	uid := strings.Repeat("ab", 16)
	in, err := w.h.redeDeliver(proxy, w.b, "de fora", uid, "Outro")
	if err != nil {
		t.Fatal(err)
	}
	waitV3(t, w.h, w.b, 2)
	waitV3(t, w.h, w.b, 2, in.ID)
	w.h.ack(w.b, in.ID)
	if st := w.h.redeStates(peer, []string{uid}, true)[uid]; st.State != "lida" || st.Dest == nil {
		t.Fatalf("aberta: %+v", st)
	}
	w.only(t, true)
	if len(w.h.redeOutbox(peer)) != 0 {
		t.Fatal("a retida está na lista de saída")
	}
	if _, err := w.h.redeDeliver(proxy, w.b, "de fora", strings.Repeat("cd", 16), "Outro"); err != errPonteRedeTarget {
		t.Fatalf("entrou: %v", err)
	}
	if st := w.h.redeStates(peer, []string{uid}, true)[uid]; st.State != "lida" || st.Dest != nil {
		t.Fatalf("o outro PC vê o terminal: %+v", st)
	}
	_, err = w.h.send(w.c, "NADA", "x")
	if err == nil || !strings.Contains(err.Error(), "outro/X") {
		t.Fatalf("quem é de fora alcança o outro PC: %v", err)
	}
	if _, err = w.h.send(w.a, "NADA", "x"); err == nil || strings.Contains(err.Error(), "outro/X") {
		t.Fatalf("o erro oferece quem está barrado: %v", err)
	}
}

// ---------------------------------------------------------------------------
// o comando `ponte` rodado pelo próprio agente (ponte_origem.go)
// ---------------------------------------------------------------------------

func TestPonteOrigin(t *testing.T) {
	procs := map[int]ponteProcInfo{
		10: {5, "claude"}, 11: {10, "bethstudio-ponte"}, 12: {10, "bash"}, 13: {12, "timeout"}, 14: {13, "bethstudio-ponte"},
		20: {10, "codex"}, 21: {20, "bash"}, 22: {21, "bethstudio-ponte"}, 5: {1, "bash"},
		30: {29, "bash"}, 31: {30, "x"},
	}
	who := func(pid int, start func(int) (int64, bool)) int { c, _ := ponteOrigin(procs, pid, start); return c }
	c, kids := ponteOrigin(procs, 14, nil)
	if c != 10 || !slices.Contains(kids, 11) || len(kids) != 3 {
		t.Fatal(c, kids)
	}
	if who(22, nil) != 20 { // o Codex no meio é outra origem
		t.Fatal(who(22, nil))
	}
	if who(31, nil) != 0 || who(999, nil) != 0 {
		t.Fatal("cadeia quebrada")
	}
	// o pid do pai foi reaproveitado por um processo mais novo
	if who(14, func(p int) (int64, bool) { return map[int]int64{12: 99}[p], true }) != 0 {
		t.Fatal("aceitou um pai mais novo que o filho")
	}
	if who(14, func(int) (int64, bool) { return 0, false }) != 0 {
		t.Fatal("aceitou sem saber a hora")
	}
}

func TestPonteCaller(t *testing.T) {
	h, _, _ := telaHub(t)
	add := func(id string, pid, claude int, bin string) {
		if _, err := h.join(ponteJoin{ID: id, Name: id, Side: "wsl", Cwd: "/x", PID: pid, ClaudePID: claude, Bin: bin, Tool: "claude"}); err != nil {
			t.Fatal(err)
		}
	}
	add(grpID(0), 11, 10, "linux")
	if h.caller(10, []int{11, 12}, "linux") != grpID(0) {
		t.Fatal("não reconheceu")
	}
	if h.caller(10, []int{12}, "linux") != "" || h.caller(9, []int{11}, "linux") != "" || h.caller(10, []int{11}, "windows") != "" || h.caller(0, []int{11}, "linux") != "" {
		t.Fatal("reconheceu sem o par")
	}
	add(grpID(1), 11, 10, "linux") // os mesmos números em outra distro
	if h.caller(10, []int{11}, "linux") != "" {
		t.Fatal("escolheu entre dois")
	}
}

// O comando por inteiro, contra o Studio: dentro do grupo passa com a identidade do agente; fora é
// recusado; quem não é reconhecido não vê uma caixa vazia.
func TestPonteCLIComoAgente(t *testing.T) {
	prev, snap, start := agentGroups.Load(), ponteProcSnapOS, ponteProcStartOS
	t.Cleanup(func() { agentGroups.Store(prev); ponteProcSnapOS, ponteProcStartOS = snap, start })
	startPonteStudio(t)
	s := testGroupStore(t)
	g := mustGroup(t, s, "Segredo", gm(0), gm(1))
	s.changed = ponte.groupsChanged
	agentGroups.Store(s)
	for i, n := range []string{"ALFA", "BETA", "CARLOS"} {
		if _, err := ponte.join(ponteJoin{ID: grpID(i), Name: n, Side: "windows", Cwd: `C:\` + n, PID: 501 + i*10, ClaudePID: 500 + i*10, Bin: runtime.GOOS, Tool: "claude"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetBridgeOnly(g, true); err != nil {
		t.Fatal(err)
	}
	me := os.Getpid()
	from := func(claude, server int) { // quem roda o comando: claude > bash > este processo
		ponteProcSnapOS = func() map[int]ponteProcInfo {
			return map[int]ponteProcInfo{me: {70, "x"}, 70: {claude, "bash.exe"}, claude: {2, "claude.exe"}, server: {claude, "bethstudio-tool.exe"}}
		}
		ponteProcStartOS = nil
	}
	cli := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := ponteCLIMain(append(args, "--lado", "windows"), strings.NewReader(""), &out, &errb)
		return code, out.String() + errb.String()
	}
	from(500, 501) // ALFA
	if code, out := cli("enviar", "BETA", "oi do comando"); code != 0 {
		t.Fatal(code, out)
	}
	if code, out := cli("enviar", "CARLOS", "x"); code == 0 || !strings.Contains(out, "só funciona dentro do grupo") {
		t.Fatal(code, out)
	}
	if code, out := cli("quem"); code != 0 || strings.Contains(out, "CARLOS") || !strings.Contains(out, "BETA") {
		t.Fatal(code, out)
	}
	if code, out := cli("estado"); code != 0 || !strings.Contains(out, "BETA") {
		t.Fatal(code, out)
	}
	from(510, 511) // BETA lê a que o comando de ALFA mandou, uma vez, e o servidor dele não a repete
	m, _ := ponte.waitProto(context.Background(), grpID(1), 511, 0, 3, nil, false)
	if len(m) != 1 || m[0].From != "ALFA" {
		t.Fatalf("%+v", m)
	}
	if code, out := cli("ler"); code != 0 || !strings.Contains(out, "oi do comando") {
		t.Fatal(code, out)
	}
	if _, out := cli("ler"); strings.Contains(out, "oi do comando") {
		t.Fatal("leu duas vezes", out)
	}
	if drop, _ := ponte.ackIDs(grpID(1), 0, []int64{m[0].ID}, nil); len(drop) != 1 {
		t.Fatal("o servidor do agente mostraria de novo a já lida")
	}
	if a := ponte.agents[grpID(1)]; a == nil || a.PID != 511 || a.transient {
		t.Fatalf("o comando mexeu na ligação do agente: %+v", a)
	}
	// sem o par: outro programa, ou a ponte desligada na sessão. --nome não vale
	from(900, 901)
	for _, args := range [][]string{{"enviar", "BETA", "x"}, {"enviar", "BETA", "x", "--nome", "ALFA"}, {"ler"}, {"estado"}, {"quem"}, {"esperar", "--segundos", "1"}} {
		code, out := cli(args...)
		if code == 0 || !strings.Contains(out, "Não repita este comando") || !strings.Contains(out, "mcp__beth-ponte__ponte_") || strings.Contains(out, "BETA") || strings.Contains(out, "Nenhuma mensagem") {
			t.Fatal(args, code, out)
		}
	}
	// sem grupo fechado, o terminal comum continua como sempre
	if err := s.SetBridgeOnly(g, false); err != nil {
		t.Fatal(err)
	}
	if code, out := cli("enviar", "BETA", "x"); code != 0 {
		t.Fatal(code, out)
	}
}
