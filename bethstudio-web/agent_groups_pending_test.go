package main

// O agente aberto pela ponte por um membro de grupo fechado entra no grupo dele
// (agent_groups_pending.go), e nada passa enquanto a conversa não é conhecida.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// pendWorld: grpWorld (A e B no grupo fechado, nos terminais 0 e 1; CARLOS e COORDENADOR fora,
// em 2 e 3) com o hub de verdade; só abrir terminal e digitar são de mentira.
type pendWorld struct {
	*grpWorld
	hub  *hub
	cmd  *ponteCmdCoord
	f    *fakeCmdEnv
	host string
	now  time.Time
}

var pendA = ponteCaller{Name: "ALFA", Pane: 0, Side: "windows"}

func newPendWorld(t *testing.T) *pendWorld {
	t.Helper()
	w := &pendWorld{grpWorld: newGrpWorld(t)}
	withTestSettings(t, "7", 0, 1, 2, 3)
	old := ponte
	ponte = w.h
	t.Cleanup(func() { ponte = old })
	w.hub, w.host, w.now = newHub(false), settings.hostID(), time.Now()
	w.s.now = func() time.Time { return w.now }
	w.h.now = func() time.Time { return w.now }
	for i := 0; i < 4; i++ {
		w.rec(t, i, i, "")
	}
	w.cmd, w.f = newFakeCmd(t)
	w.f.next = 19 // o primeiro terminal novo é o 20
	w.cmd.d.barred, w.cmd.d.seat = w.hub.ponteCmdBarred, w.hub.ponteCmdSeat
	w.only(t, true)
	w.live(0, 1, 2, 3)
	w.now = w.now.Add(time.Second)
	return w
}

func (w *pendWorld) live(panes ...int) {
	var l []string
	for _, p := range panes {
		l = append(l, fmt.Sprintf(`{"pane_id":%d}`, p))
	}
	w.hub.mu.Lock()
	w.hub.lastList = []byte(`{"panes":[` + strings.Join(l, ",") + `]}`)
	w.hub.mu.Unlock()
}

func (w *pendWorld) rec(t *testing.T, sid, pane int, source string) {
	t.Helper()
	writeTestRecord(t, agentRecord{Agent: "claude", SessionID: rqSID(sid), Pane: pane, Host: w.host, Cwd: `C:\novo`, Side: "windows", Source: source, At: w.now.Unix()})
}

func (w *pendWorld) caller(id string, pane int) ponteCaller {
	cl := pendA
	cl.ID, cl.Pane = id, pane
	return cl
}

func (w *pendWorld) open(t *testing.T) (ponteChild, string) {
	t.Helper()
	ch, note, err := w.cmd.Open(context.Background(), w.caller(w.a, 0), ponteOpenReq{Tool: "claude", Cwd: `C:\novo`, Prompt: "assunto", Name: "filho"})
	if err != nil {
		t.Fatal(err)
	}
	w.live(0, 1, 2, 3, ch.Pane)
	w.now = w.now.Add(time.Second)
	return ch, note
}

func (w *pendWorld) group() agentGroup {
	d := w.s.Snapshot()
	return *d.group(w.g)
}

func (w *pendWorld) member(sid int) *groupMember {
	g := w.group()
	for i := range g.Members {
		if g.Members[i].Session == rqSID(sid) {
			return &g.Members[i]
		}
	}
	return nil
}

func (w *pendWorld) follow() { w.hub.groupFollow(w.s) }

func (w *pendWorld) refuse(t *testing.T, from, to string) {
	t.Helper()
	n := len(w.h.track)
	if _, err := w.h.send(from, to, "assunto"); err == nil || len(w.h.track) != n {
		t.Fatalf("passou de %s para %q (%v)", from, to, err)
	}
}

func TestPendenteEntraNoGrupo(t *testing.T) {
	w := newPendWorld(t)
	ch, note := w.open(t)
	if !strings.Contains(note, "assim que a conversa dele for registrada") || len(w.group().Pending) != 1 {
		t.Fatalf("%q %+v", note, w.group())
	}
	if got := w.f.pasted[ch.Pane]; len(got) != 1 || got[0] != "assunto" {
		t.Fatalf("o prompt se perdeu: %v", got)
	}
	// o filho entra na ponte antes do registro: isolado, dos dois lados
	kid := grpID(5)
	w.h.register(kid, "filho", "windows", `C:\novo`, 60)
	for _, to := range []string{"CARLOS", "ALFA", "wsl", "COORDENADOR"} {
		w.refuse(t, kid, to)
	}
	w.refuse(t, w.c, "filho")
	if _, err := w.h.send(w.a, "filho", "x"); err == nil || !strings.Contains(err.Error(), "ainda está entrando") {
		t.Fatalf("quem abriu precisa saber que é só esperar: %v", err)
	}
	if _, err := w.h.send(w.c, "filho", "x"); strings.Contains(err.Error(), "entrando") {
		t.Fatalf("revela a quem é de fora: %v", err)
	}
	if l := w.h.listFor(w.c); len(l) != 2 {
		t.Fatalf("CARLOS vê o filho: %+v", l)
	}
	// pelo terminal: quem abriu comanda; de fora não, mesmo com "qualquer agente"
	w.f.set.ComandarQualquer = true
	ref := fmt.Sprint(ch.Pane)
	if _, err := w.cmd.Write(w.caller(w.a, 0), ref, "oi"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.cmd.Screen(w.caller(w.a, 0), "filho", 5); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := w.cmd.Wait(context.Background(), w.caller(w.a, 0), ref, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.cmd.Screen(w.caller(w.c, 2), ref, 5); err != errPonteCmdGroup {
		t.Fatalf("de fora leu: %v", err)
	}
	w.f.alive[2], w.f.agents[2] = true, "claude"
	if _, err := w.cmd.Write(w.caller(kid, ch.Pane), "2", "vaza"); err != errPonteCmdGroup {
		t.Fatalf("o filho escreveu fora: %v", err)
	}
	// o registro chega
	w.rec(t, 5, ch.Pane, "startup")
	w.follow()
	m, a := w.member(5), w.member(0)
	if m == nil || m.Coordinator != a.ID || m.Pane != ch.Pane || m.Host != w.host || m.ShellID != "pwsh" || m.Cwd != `C:\novo` || m.Name == "" || len(w.group().Pending) != 0 {
		t.Fatalf("%+v", w.group())
	}
	w.ok(t, kid, "ALFA")
	w.ok(t, w.a, "filho")
	w.refuse(t, kid, "CARLOS")
	w.refuse(t, w.c, "filho")
	if _, err := w.cmd.Write(w.caller(w.a, 0), ref, "oi"); err != nil {
		t.Fatalf("depois de entrar: %v", err)
	}
	// saiu do Claude: quem abriu ainda lê a tela
	writeTestRecord(t, agentRecord{Agent: "claude", SessionID: rqSID(5), Pane: ch.Pane, Host: w.host, At: w.now.Unix(), Ended: w.now.Unix()})
	if _, _, err := w.cmd.Screen(w.caller(w.a, 0), ref, 5); err != nil {
		t.Fatalf("depois de sair: %v", err)
	}
}

// A lista de registros é relida a cada 3 s: entre um e outro, quem abriu continua alcançando.
func TestPendenteListaVelha(t *testing.T) {
	w := newPendWorld(t)
	ch, _ := w.open(t)
	cached := agentRecordsFor(agentSessionsDir(), w.host)
	w.rec(t, 5, ch.Pane, "startup")
	agentRecCache.mu.Lock()
	agentRecCache.at, agentRecCache.host, agentRecCache.recs = time.Now(), w.host, cached
	agentRecCache.mu.Unlock()
	w.follow()
	if w.member(5) == nil {
		t.Fatal("não leu o registro novo")
	}
	if w.hub.ponteCmdBarred(w.caller(w.a, 0), ch.Pane) || !w.hub.ponteCmdBarred(w.caller(w.c, 2), ch.Pane) {
		t.Fatal("a lista velha mudou quem alcança o terminal")
	}
}

// Outra conversa nova com o mesmo nome e a mesma pasta, em outro terminal.
func TestPendenteMesmoNomeOutroTerminal(t *testing.T) {
	w := newPendWorld(t)
	// um ausente de fora, com a caixa cheia, com o nome e a pasta que o filho terá
	w.h.register(grpID(8), "filho", "windows", `C:\novo`, 80)
	w.h.bye(grpID(8))
	w.ok(t, w.c, "filho")
	w.now = w.now.Add(time.Second)
	ch, _ := w.open(t)
	kid, twin := grpID(5), grpID(6)
	w.h.register(kid, "filho", "windows", `C:\novo`, 60)
	if q := waitV3(t, w.h, kid, 60); len(q) != 0 {
		t.Fatalf("leu a caixa de um agente de fora: %+v", q)
	}
	if q := ponteBoxOf(w.h, grpID(8)); len(q) != 1 {
		t.Fatal("tomou a caixa de um agente de fora")
	}
	w.h.register(twin, "filho", "windows", `C:\novo`, 61)
	w.refuse(t, twin, "CARLOS") // ainda não se sabe qual dos dois é
	if ponteMayTalk(sideOf(w, kid), sideOf(w, twin)) {
		t.Fatal("dois desconhecidos se falam")
	}
	w.live(0, 1, 2, 3, 4, ch.Pane)
	w.rec(t, 6, 4, "startup") // o de fora está no terminal 4
	w.follow()
	if w.member(6) != nil || len(w.group().Pending) != 1 {
		t.Fatalf("entrou no grupo por nome ou pasta: %+v", w.group())
	}
	w.ok(t, twin, "CARLOS")
	w.refuse(t, twin, "ALFA")
	w.refuse(t, kid, "CARLOS") // o outro continua sem se saber
	w.rec(t, 5, ch.Pane, "startup")
	w.follow()
	if w.member(5) == nil {
		t.Fatal("o filho não entrou")
	}
	w.refuse(t, kid, "CARLOS")
	w.refuse(t, twin, "ALFA")
}

func sideOf(w *pendWorld, id string) ponteGroupSide {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	return w.h.sideLocked(id)
}

// Quem já estava na ponte não é afetado pela espera, mesmo sem registro.
func TestPendenteNaoAtrapalhaOsOutros(t *testing.T) {
	w := newPendWorld(t)
	w.h.register(grpID(9), "ANTIGO", "wsl", "/x", 90) // WSL sem o gancho
	w.now = w.now.Add(time.Second)
	w.open(t)
	w.ok(t, grpID(9), "CARLOS")
	w.ok(t, w.c, "ANTIGO")
	cx, _ := w.h.join(ponteJoin{Name: "CODEX", Side: "windows", Cwd: `C:\longe`, PID: 53, Tool: "codex"})
	w.ok(t, cx.ID, "CARLOS")
}

// O Studio reinicia entre abrir e registrar: continua pendente, e o filho entra depois.
func TestPendenteStudioReinicia(t *testing.T) {
	w := newPendWorld(t)
	ch, _ := w.open(t)
	if _, err := w.s.Reserve(w.g, w.member(0).ID, "x"); err != nil { // e um lugar cujo terminal não abriu
		t.Fatal(err)
	}
	s2 := openGroupStore(w.s.path, t.Logf)
	s2.changed = w.h.groupsChanged
	agentGroups.Store(s2)
	w.s = s2
	if len(w.group().Pending) != 1 {
		t.Fatalf("%+v", w.group().Pending)
	}
	kid := grpID(5)
	w.h.register(kid, "filho", "windows", `C:\novo`, 60)
	w.refuse(t, kid, "CARLOS")
	w.rec(t, 5, ch.Pane, "startup")
	w.follow()
	if w.member(5) == nil {
		t.Fatal("não entrou depois do reinício")
	}
	w.refuse(t, kid, "CARLOS")
}

func TestPendenteSemRegistro(t *testing.T) {
	w := newPendWorld(t)
	ch, _ := w.open(t)
	kid := grpID(5)
	w.h.register(kid, "filho", "windows", `C:\novo`, 60)
	// horas numa pergunta da tela: o prazo não o solta, e quem abriu fica sabendo
	for i := 0; i < 5; i++ {
		w.now = w.now.Add(time.Hour)
		w.h.register(kid, "filho", "windows", `C:\novo`, 60)
		w.h.register(w.a, "ALFA", "windows", `C:\alfa`, 1)
		w.h.register(w.c, "CARLOS", "windows", `C:\carlos`, 3)
		w.follow()
		w.refuse(t, kid, "CARLOS")
	}
	pontePendingWarn(w.s, w.group().Pending[0].ID, ch.Pane)
	if q := ponteBoxOf(w.h, w.a); len(q) != 1 || !strings.Contains(q[0].Text, fmt.Sprintf("#%d", ch.Pane)) {
		t.Fatalf("quem abriu não foi avisado: %+v", q)
	}
	// o terminal fecha; o registro de saída ainda pode chegar
	w.live(0, 1, 2, 3)
	w.follow()
	if len(w.group().Pending) != 1 {
		t.Fatal("saiu cedo demais")
	}
	w.live() // sem falar com o host não se conclui nada
	w.now = w.now.Add(time.Hour)
	delete(w.s.dead, w.group().Pending[0].ID)
	w.follow()
	if len(w.group().Pending) != 1 {
		t.Fatal("concluiu que fechou sem ter a lista")
	}
	w.live(0, 1, 2, 3)
	w.follow()
	w.now = w.now.Add(pendingGone + time.Second)
	w.follow()
	if len(w.group().Pending) != 0 || len(w.group().Members) != 2 {
		t.Fatalf("%+v", w.group())
	}
}

// O host cai logo depois de registrar: o membro entra pelo registro do host antigo.
func TestPendenteHostCai(t *testing.T) {
	w := newPendWorld(t)
	ch, _ := w.open(t)
	w.rec(t, 5, ch.Pane, "startup")
	_, err := w.s.Follow(groupFollowIn{Host: "8@8", Old: func(host string, pane int) (agentRecord, bool) {
		return readAgentRecord(agentRecordFile(agentSessionsDir(), host, pane))
	}})
	if err != nil || w.member(5) == nil {
		t.Fatalf("%v %+v", err, w.group())
	}
}

func TestPendenteGrupoMudaNaEspera(t *testing.T) {
	t.Run("grupo apagado", func(t *testing.T) {
		w := newPendWorld(t)
		ch, _ := w.open(t)
		w.h.register(grpID(5), "filho", "windows", `C:\novo`, 60)
		if err := w.s.Delete(w.g); err != nil {
			t.Fatal(err)
		}
		w.rec(t, 5, ch.Pane, "startup")
		w.follow()
		w.ok(t, grpID(5), "CARLOS")
	})
	t.Run("ponte aberta", func(t *testing.T) {
		w := newPendWorld(t)
		ch, _ := w.open(t)
		w.h.register(grpID(5), "filho", "windows", `C:\novo`, 60)
		w.only(t, false)
		w.ok(t, grpID(5), "CARLOS")
		w.rec(t, 5, ch.Pane, "startup")
		w.follow()
		if w.member(5) == nil {
			t.Fatal("foi aberto para o grupo: entra nele")
		}
	})
	t.Run("quem abriu saiu", func(t *testing.T) {
		w := newPendWorld(t)
		ch, _ := w.open(t)
		if err := w.s.Remove(w.g, w.member(0).ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := w.cmd.Screen(w.caller(w.a, 0), fmt.Sprint(ch.Pane), 5); err != errPonteCmdGroup {
			t.Fatalf("de fora do grupo leu: %v", err)
		}
		w.rec(t, 5, ch.Pane, "startup")
		w.follow()
		if m := w.member(5); m == nil || m.Coordinator != "" {
			t.Fatalf("%+v", m)
		}
		if _, err := w.cmd.Close(w.caller(w.a, 0), fmt.Sprint(ch.Pane)); err != nil {
			t.Fatalf("fechar o que abriu: %v", err)
		}
	})
	t.Run("a pessoa já o pôs em outro grupo", func(t *testing.T) {
		w := newPendWorld(t)
		ch, _ := w.open(t)
		m := gm(5)
		m.Pane, m.Host = ch.Pane, w.host
		g2 := mustGroup(t, w.s, "Outro", m)
		w.rec(t, 5, ch.Pane, "startup")
		w.follow()
		if ref, _ := groupOfSession(rqSID(5)); ref.GroupID != g2 || len(w.group().Pending) != 0 {
			t.Fatalf("%+v", ref)
		}
	})
}

func TestPendenteRecusas(t *testing.T) {
	w := newPendWorld(t)
	opens := func() int { return len(w.f.spawnCw) }
	try := func(cl ponteCaller, tool string) error {
		_, _, err := w.cmd.Open(context.Background(), cl, ponteOpenReq{Tool: tool, Cwd: `C:\novo`, Prompt: "assunto"})
		return err
	}
	if err := try(w.caller(w.a, 0), "codex"); !errors.Is(err, errPonteSeatTool) {
		t.Fatal(err)
	}
	cli, _ := w.h.join(ponteJoin{Side: "windows", Cwd: `C:\q`, PID: 50, Tool: "terminal", Transient: true})
	if err := try(w.caller(cli.ID, -1), "claude"); !errors.Is(err, errPonteSeatWho) {
		t.Fatal(err)
	}
	if opens() != 0 {
		t.Fatal("abriu terminal")
	}
	// grupo cheio, contando os que ainda estão entrando
	var ms []groupMember
	for i := 0; i < agMaxMembers-3; i++ {
		m := gm(0)
		m.Session, m.Pane = fmt.Sprintf("%08d-1111-2222-3333-444444444444", i), 100+i
		ms = append(ms, m)
	}
	if err := w.s.Add(w.g, ms); err != nil {
		t.Fatal(err)
	}
	if err := try(w.caller(w.a, 0), "claude"); err != nil {
		t.Fatal(err)
	}
	if err := try(w.caller(w.b, 1), "claude"); err == nil || !strings.Contains(err.Error(), "máximo de 60") || opens() != 1 {
		t.Fatalf("%v (%d)", err, opens())
	}
	if err := w.s.Add(w.g, []groupMember{gm(3)}); err == nil {
		t.Fatal("tomou o lugar guardado")
	}
	// de fora, e liberado de fora: abre como sempre, sem entrar no grupo nem herdar nada
	if err := w.s.Allow(w.g, []groupMember{gm(3)}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{w.c, w.k} {
		if err := try(w.caller(id, 2), "codex"); err != nil {
			t.Fatal(err)
		}
	}
	if g := w.group(); len(g.Pending) != 1 || len(g.Guests) != 1 {
		t.Fatalf("%+v", g)
	}
	// o comando no terminal de um agente do grupo é dele
	if err := w.s.Remove(w.g, w.group().Members[5].ID); err != nil {
		t.Fatal(err)
	}
	if err := try(w.caller(cli.ID, 1), "claude"); err != nil || len(w.group().Pending) != 2 {
		t.Fatalf("%v", err)
	}
	// o recém-aberto ainda não abre outro
	if _, err := w.hub.ponteCmdSeat(w.caller(grpID(5), 20), "claude", "x"); !errors.Is(err, errPonteSeatSelf) {
		t.Fatal(err)
	}
}

func TestPendenteFalhaAoAbrir(t *testing.T) {
	w := newPendWorld(t)
	req := ponteOpenReq{Tool: "claude", Cwd: `C:\novo`, Prompt: "assunto"}
	spawn := w.cmd.d.spawn
	w.cmd.d.spawn = func(context.Context, string, string, string) (int, string, error) {
		return 0, "", errors.New("sem host")
	}
	if _, _, err := w.cmd.Open(context.Background(), w.caller(w.a, 0), req); err == nil || len(w.group().Pending) != 0 {
		t.Fatalf("%v %+v", err, w.group().Pending)
	}
	// não deu para gravar o lugar: fecha o terminal vazio, sem digitar nada
	w.cmd.d.spawn = func(ctx context.Context, a, b, c string) (int, string, error) {
		w.s.mu.Lock()
		w.s.bad = errors.New("disco")
		w.s.mu.Unlock()
		return spawn(ctx, a, b, c)
	}
	_, _, err := w.cmd.Open(context.Background(), w.caller(w.a, 0), req)
	if err == nil || len(w.f.killed) != 1 || len(w.f.typed) != 0 || len(w.f.pasted) != 0 || len(w.cmd.List(nil)) != 0 {
		t.Fatalf("%v killed=%v typed=%v", err, w.f.killed, w.f.typed)
	}
}

// Em grupo com a ponte aberta nada muda.
func TestPendenteGrupoAberto(t *testing.T) {
	w := newPendWorld(t)
	w.only(t, false)
	_, note := w.open(t)
	if len(w.group().Pending) != 0 || strings.Contains(note, "grupo") {
		t.Fatalf("%q %+v", note, w.group())
	}
}
