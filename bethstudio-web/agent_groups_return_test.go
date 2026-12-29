package main

// O agente que sai e volta numa conversa nova retoma o lugar dele no grupo pelo nome que a
// pessoa deu (agent_groups_return.go).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// retWorld: o grupo "G" com 0 (BACKEND), 1 (coordenado por 0) e 2 (coordena 0), todos abertos.
type retWorld struct {
	t      *testing.T
	s      *groupStore
	g      string
	ids    []string
	now    int64
	recs   map[int]agentRecord
	names  map[int]string
	bridge map[int]bool // o nome deste terminal veio de um agente
	held   string
	distro string
	logs   []string
}

func newRetWorld(t *testing.T) *retWorld {
	t.Helper()
	w := &retWorld{t: t, s: testGroupStore(t), now: 100, recs: map[int]agentRecord{}, names: map[int]string{0: "Backend"}, bridge: map[int]bool{}}
	w.s.logf = func(f string, a ...any) { w.logs = append(w.logs, fmt.Sprintf(f, a...)) }
	w.s.now = func() time.Time { return time.Unix(w.now, 0) }
	w.g = mustGroup(t, w.s, "G", gm(0), gm(1), gm(2))
	for _, m := range w.group().Members {
		w.ids = append(w.ids, m.ID)
	}
	for _, c := range [][2]int{{1, 0}, {0, 2}} {
		if err := w.s.SetCoordinator(w.g, w.ids[c[0]], w.ids[c[1]]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.s.SetBridgeOnly(w.g, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		w.start(i, i, "startup")
	}
	w.follow()
	w.now = 200
	return w
}

func (w *retWorld) group() agentGroup { d := w.s.Snapshot(); return *d.group(w.g) }
func (w *retWorld) m() groupMember    { m, _ := w.s.Member(w.g, w.ids[0]); return m }

func (w *retWorld) start(pane, sid int, source string) {
	w.recs[pane] = agentRecord{Agent: "claude", SessionID: rqSID(sid), Pane: pane, Host: "1@1", Cwd: `C:\outra`, Side: "windows", Source: source, At: w.now}
}

func (w *retWorld) end(pane int) { r := w.recs[pane]; r.Ended = w.now; w.recs[pane] = r }

func (w *retWorld) in() groupFollowIn {
	in := groupFollowIn{Host: "1@1", Live: map[int]bool{99: true},
		Name:  func(p int, _ string) string { return w.names[p] },
		Given: func(p int, _ string) string { return map[bool]string{false: w.names[p]}[w.bridge[p]] },
		Place: func(r agentRecord) (groupMember, bool) {
			return groupMember{Agent: "claude", Side: r.Side, Kind: "pwsh", ShellID: "pwsh", Distro: w.distro, Cwd: r.Cwd, Session: r.SessionID, SessionAt: r.At, Host: r.Host, Pane: r.Pane}, true
		},
		Held: func(groupMember, int) string { return w.held }}
	for p, r := range w.recs {
		in.Recs, in.Live[p] = append(in.Recs, r), true
	}
	return in
}

func (w *retWorld) follow() {
	w.t.Helper()
	if _, err := w.s.Follow(w.in()); err != nil {
		w.t.Fatal(err)
	}
}

// back: a conversa sid está no lugar de 0, com tudo o que era dele.
func (w *retWorld) back(sid, pane int) {
	w.t.Helper()
	g, m := w.group(), w.m()
	if m.Session != rqSID(sid) || m.Pane != pane || m.Coordinator != w.ids[2] || g.member(w.ids[1]).Coordinator != w.ids[0] || len(g.Members) != 3 || !g.BridgeOnly {
		w.t.Fatalf("não voltou: %+v\nlog %v", g, w.logs)
	}
	if m.Cwd != `C:\outra` || m.ShellID != "pwsh" || slices.Contains(m.Prev, m.Session) {
		w.t.Fatalf("%+v", m)
	}
	now, _ := w.s.Of(rqSID(sid))
	old, ok := w.s.Of(rqSID(0))
	if !now.Current || now.MemberID != w.ids[0] || !ok || old.MemberID != w.ids[0] || (sid != 0 && old.Current) {
		w.t.Fatalf("%+v %+v", now, old)
	}
	if again, _ := w.s.Follow(w.in()); again {
		w.t.Fatal("a segunda passada não muda nada")
	}
}

func (w *retWorld) stays(why string) {
	w.t.Helper()
	w.follow()
	if m := w.m(); m.Session != rqSID(0) {
		w.t.Fatalf("%s: não podia trocar: %+v", why, m)
	}
	if ref, ok := w.s.Of(rqSID(5)); ok && ref.GroupID == w.g && ref.MemberID != w.ids[1] {
		w.t.Fatalf("%s: entrou: %+v", why, ref)
	}
}

func TestVoltaMesmoTerminal(t *testing.T) {
	w := newRetWorld(t)
	w.start(0, 5, "startup")
	w.follow()
	w.back(5, 0)
	// e de novo, com a terceira conversa: as duas anteriores continuam reconhecidas
	w.now = 300
	w.start(0, 6, "startup")
	w.follow()
	w.back(6, 0)
	if r, ok := w.s.Of(rqSID(5)); !ok || r.MemberID != w.ids[0] || r.Current {
		t.Fatalf("%+v", r)
	}
}

func TestVoltaOutroTerminal(t *testing.T) {
	for _, source := range []string{"startup", "resume"} {
		w := newRetWorld(t)
		w.end(0)
		w.follow()
		w.now = 210
		w.start(7, 5, source)
		w.names[7] = "  BACKEND "
		w.follow()
		w.back(5, 7)
	}
	// o terminal antigo foi fechado sem registrar a saída
	w := newRetWorld(t)
	delete(w.recs, 0)
	w.now = 203
	w.start(7, 5, "startup") // antes de o grupo notar que ele fechou
	w.names[7] = "backend"
	w.now = 205
	w.follow()
	w.back(5, 7)
}

// O nome dado depois de abrir também vale.
func TestVoltaNomeDadoDepois(t *testing.T) {
	w := newRetWorld(t)
	w.end(0)
	w.now = 210
	w.start(7, 5, "startup")
	w.stays("sem nome")
	w.names[7] = "Backend"
	w.follow()
	w.back(5, 7)
}

func TestVoltaRecusada(t *testing.T) {
	for name, set := range map[string]func(w *retWorld){
		"outro nome":        func(w *retWorld) { w.names[7] = "Backend 2" },
		"nome do agente":    func(w *retWorld) { w.bridge[7] = true },
		"outro lado":        func(w *retWorld) { r := w.recs[7]; r.Side = "wsl"; w.recs[7] = r },
		"outra distro":      func(w *retWorld) { w.distro = "Debian" },
		"clear":             func(w *retWorld) { w.start(7, 5, "clear") },
		"já saiu":           func(w *retWorld) { w.end(7) },
		"retomada em curso": func(w *retWorld) { w.held = "na fila" },
		"aberto antes de o membro sair": func(w *retWorld) {
			r := w.recs[7]
			r.At = 150
			w.recs[7] = r
		},
		"dois vivos": func(w *retWorld) { w.start(8, 6, "startup"); w.names[8] = "backend" },
		"dois membros": func(w *retWorld) {
			w.names[1] = "BACKEND"
		},
		"dois membros fechados": func(w *retWorld) {
			w.names[7], w.names[1] = "", "BACKEND"
			w.follow()
			w.end(1)
			w.names[7] = "Backend"
		},
		"conversa antiga de outro agente": func(w *retWorld) {
			w.s.mu.Lock()
			w.s.d.Groups[0].Members[1].Prev = []string{rqSID(6), rqSID(5)}
			w.s.reindexLocked()
			w.s.mu.Unlock()
		},
		"membro de outro grupo": func(w *retWorld) { mustGroup(w.t, w.s, "Outro", gm(5)) },
		"liberado em outro": func(w *retWorld) {
			id := mustGroup(w.t, w.s, "Outro", gm(6))
			if err := w.s.Allow(id, []groupMember{gm(5)}); err != nil {
				w.t.Fatal(err)
			}
		},
		"pendente": func(w *retWorld) {
			id, err := w.s.Reserve(w.g, w.ids[1], "filho")
			if err != nil {
				w.t.Fatal(err)
			}
			// o registro ainda é de antes do pedido: ele segue pendente
			if err := w.s.Bind(id, groupMember{Side: "windows", Host: "1@1", Pane: 7}); err != nil {
				w.t.Fatal(err)
			}
			w.s.mu.Lock()
			w.s.d.Groups[0].Pending[0].At = 9_000_000
			w.s.mu.Unlock()
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newRetWorld(t)
			w.end(0)
			w.follow()
			w.now = 210
			w.start(7, 5, "startup")
			w.names[7] = "Backend"
			set(w)
			w.stays(name)
			n := len(w.logs)
			w.follow()
			w.follow()
			if len(w.logs) != n {
				t.Fatalf("repete o log: %v", w.logs)
			}
		})
	}
}

func TestVoltaAmbiguoSeResolve(t *testing.T) {
	w := newRetWorld(t)
	w.end(0)
	w.follow()
	w.now = 210
	w.start(7, 5, "startup")
	w.start(8, 6, "startup")
	w.names[7], w.names[8] = "Backend", "Backend"
	w.stays("dois")
	if !slices.ContainsFunc(w.logs, func(s string) bool { return strings.Contains(s, "mesmo nome") }) {
		t.Fatalf("sem log: %v", w.logs)
	}
	for _, l := range w.logs {
		if strings.Contains(strings.ToLower(l), "backend") {
			t.Fatalf("o log não leva o nome: %s", l)
		}
	}
	w.end(8)
	w.follow()
	w.back(5, 7)
}

// Aberto, o membro não perde o lugar para um homônimo.
func TestVoltaMembroAberto(t *testing.T) {
	w := newRetWorld(t)
	w.start(7, 5, "startup")
	w.names[7] = "Backend"
	w.stays("aberto")
	if w.m().Pane != 0 {
		t.Fatal("saiu do lugar")
	}
}

// Host novo (o PC reiniciou): sem retomada em andamento, vale o mesmo.
func TestVoltaHostNovo(t *testing.T) {
	w := newRetWorld(t)
	w.now = 250
	w.recs = map[int]agentRecord{}
	w.start(3, 5, "startup")
	r := w.recs[3]
	r.Host = "2@2"
	w.recs[3] = r
	w.names = map[int]string{3: "Backend"}
	in := w.in()
	in.Host, in.Held = "2@2", func(groupMember, int) string { return "restaurando" }
	for i := 0; i < 2; i++ {
		if _, err := w.s.Follow(in); err != nil {
			t.Fatal(err)
		}
		if got := w.m().Session; got != rqSID(i*5) {
			t.Fatalf("volta %d: %s", i, got)
		}
		in.Held = nil
	}
}

func TestVoltaLiberado(t *testing.T) {
	w := newRetWorld(t)
	guest := gm(3)
	guest.Name = "Revisor"
	if err := w.s.Allow(w.g, []groupMember{guest}); err != nil {
		t.Fatal(err)
	}
	id := w.group().Guests[0].ID
	w.start(3, 3, "")
	w.names[3] = "Revisor"
	w.follow()
	w.now = 300
	w.start(3, 5, "startup")
	w.follow()
	g := w.group()
	if len(g.Guests) != 1 || g.Guests[0].ID != id || g.Guests[0].Session != rqSID(5) || len(g.Members) != 3 {
		t.Fatalf("%+v", g.Guests)
	}
	for _, sid := range []int{3, 5} {
		if l := w.s.index().guests[rqSID(sid)]; !slices.Contains(l, w.g) {
			t.Fatalf("perdeu a liberação: %d", sid)
		}
	}
}

// O mesmo agente é membro de um grupo e liberado em outro: volta aos dois lugares.
func TestVoltaMembroELiberado(t *testing.T) {
	w := newRetWorld(t)
	other := mustGroup(t, w.s, "Outro", gm(6))
	if err := w.s.Allow(other, []groupMember{w.m()}); err != nil {
		t.Fatal(err)
	}
	w.start(0, 5, "startup")
	w.follow()
	w.back(5, 0)
	d := w.s.Snapshot()
	if got := d.group(other).Guests[0].Session; got != rqSID(5) {
		t.Fatalf("liberado ficou em %s", got)
	}
}

// A conversa antiga reaberta com a nova viva: o lugar é da nova; a antiga é reconhecida como o
// mesmo agente. Se a nova sai, a antiga, com o mesmo nome, retoma o lugar.
func TestVoltaConversaAntigaReaberta(t *testing.T) {
	w := newRetWorld(t)
	w.start(0, 5, "startup")
	w.follow()
	w.back(5, 0)
	w.now = 300
	w.start(7, 0, "resume")
	w.names[7] = "Backend"
	w.follow()
	w.back(5, 0)
	w.now = 400
	w.end(0)
	w.follow()
	w.back(0, 7)
	if m := w.m(); !slices.Equal(m.Prev, []string{rqSID(5)}) {
		t.Fatalf("%v", m.Prev)
	}
}

// Com a antiga aberta sob outro nome, um terceiro homônimo não toma o lugar: o agente está ali.
func TestVoltaAntigaAbertaSeguraOLugar(t *testing.T) {
	w := newRetWorld(t)
	w.start(0, 5, "startup")
	w.follow()
	w.now = 300
	w.start(7, 0, "resume")
	w.now = 400
	w.end(0)
	w.now = 410
	w.start(8, 6, "startup")
	w.names[8] = "Backend"
	w.follow()
	if m := w.m(); m.Session != rqSID(5) {
		t.Fatalf("%+v", m)
	}
}

func TestVoltaTiradoNaoVolta(t *testing.T) {
	// sobrou outro membro fechado com o mesmo nome; o tirado continua aberto
	w := newRetWorld(t)
	w.end(0)
	w.follow()
	w.now = 210
	w.start(7, 5, "startup")
	x := gm(5)
	x.Name, x.Pane = "Backend", 7
	if err := w.s.Add(w.g, []groupMember{x}); err != nil {
		t.Fatal(err)
	}
	g := w.group()
	if err := w.s.Remove(w.g, g.Members[3].ID); err != nil {
		t.Fatal(err)
	}
	w.names[7] = "Backend"
	w.stays("tirado")
	// vale depois de reabrir o Studio
	w.s = openGroupStore(w.s.path, w.s.logf)
	w.stays("tirado, Studio reaberto")
	// a pessoa o pôs de novo: entra, e a lembrança some
	if err := w.s.Add(w.g, []groupMember{x}); err != nil {
		t.Fatal(err)
	}
	if n := w.group(); len(n.Members) != 4 || len(n.Removed) != 0 {
		t.Fatalf("%+v", n)
	}
	// sem outro lugar com o nome, tirar basta
	w = newRetWorld(t)
	if err := w.s.Remove(w.g, w.ids[0]); err != nil {
		t.Fatal(err)
	}
	w.start(0, 5, "startup")
	w.follow()
	if _, ok := w.s.Of(rqSID(5)); ok || len(w.group().Members) != 2 {
		t.Fatal("voltou")
	}
}

// O nome escolhido por quem abriu pela ponte não é da pessoa, nem depois de virar o nome do
// terminal ("Abrir grupo").
func TestVoltaNomeDaPonte(t *testing.T) {
	w := newRetWorld(t)
	id, err := w.s.Reserve(w.g, w.ids[0], "filho")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.Bind(id, groupMember{Side: "windows", Host: "1@1", Pane: 6}); err != nil {
		t.Fatal(err)
	}
	w.start(6, 6, "startup")
	w.follow()
	kid := func() groupMember { return w.group().Members[3] }
	if kid().Name != "filho" {
		t.Fatalf("%+v", kid())
	}
	w.names[6] = "filho"
	w.follow()
	w.now = 300
	w.start(6, 7, "startup")
	w.follow()
	if kid().Session != rqSID(6) {
		t.Fatal("voltou por um nome que a pessoa não deu")
	}
	// a pessoa deu um nome: daí em diante ele volta
	w.now = 400
	w.start(6, 6, "resume")
	w.names[6] = "Testes"
	w.follow()
	w.now = 500
	w.start(6, 7, "startup")
	w.follow()
	if kid().Session != rqSID(7) {
		t.Fatalf("%+v", kid())
	}
}

func TestVoltaNomeGenerico(t *testing.T) {
	for _, n := range []string{"", " ", "claude", "Claude Code", "CLAUDE 2", "Terminal #3", "powershell", "Windows PowerShell", "cmd", "bash", "Aba 1", "Ubuntu", "7", "wsl"} {
		if groupNameKey(n, "Ubuntu") != "" {
			t.Errorf("%q é genérico", n)
		}
	}
	for _, n := range []string{"ERP", "beth-studio", "Claude ERP", "api 2", "Ubuntu docs"} {
		if groupNameKey(" "+n+" ", "Ubuntu") != strings.ToLower(n) {
			t.Errorf("%q vale", n)
		}
	}
}

// --- com o hub de verdade ------------------------------------------------------

func (w *pendWorld) named(pane int, name string) {
	settings.mu.Lock()
	settings.live[pane] = paneMeta{}
	settings.mu.Unlock()
	if _, err := settings.setPaneNames([]int{pane}, name); err != nil {
		panic(err)
	}
}

func newBackWorld(t *testing.T) *pendWorld {
	w := newPendWorld(t)
	w.hub.restore = newHubRestore(w.hub)
	w.hub.restore.decided = w.host
	w.named(0, "ALFA")
	w.follow()
	w.now = w.now.Add(10 * time.Second)
	return w
}

// A conversa nova entra na ponte já reconhecida: não há um instante em que ela fale com quem
// é de fora, mesmo com a lista de registros de até 3 s atrás.
func TestVoltaPonteFechada(t *testing.T) {
	w := newBackWorld(t)
	// a lista guardada ainda é a de antes do Claude novo
	agentRecCache.mu.Lock()
	recs := agentRecCache.recs
	agentRecCache.mu.Unlock()
	w.live(1, 2, 3, 9)
	w.follow() // o terminal dele fechou
	w.named(9, "alfa")
	w.now = w.now.Add(time.Second)
	w.rec(t, 5, 9, "startup")
	agentRecCache.mu.Lock()
	agentRecCache.at, agentRecCache.host, agentRecCache.recs = time.Now(), w.host, recs
	agentRecCache.mu.Unlock()
	w.hub.groupFollowNew(w.s) // o que o /register faz
	kid := grpID(5)
	w.h.register(kid, "alfa", "windows", `C:\novo`, 60)
	w.refuse(t, kid, "CARLOS")
	w.refuse(t, w.c, kid)
	w.ok(t, kid, "BETA")
	if m := w.member(5); m == nil || m.Pane != 9 {
		t.Fatalf("%+v", w.group())
	}
	// a conversa antiga reaberta continua do lado de dentro
	w.h.register(w.a, "ALFA velho", "windows", `C:\alfa`, 61)
	w.refuse(t, w.a, "CARLOS")
}

// O nome guardado de um terminal de outro host não é o deste.
func TestVoltaNomeDeOutroHost(t *testing.T) {
	names := map[string]*PaneName{"4": {Name: "ALFA", HostID: "velho@1"}, "5": {Name: "BETA", HostID: "novo@2"}}
	if n := groupAgentName(names, "novo@2", 4, rqSID(8)); n != "" {
		t.Fatal(n)
	}
	if n := groupAgentName(names, "novo@2", 5, rqSID(8)); n != "BETA" {
		t.Fatal(n)
	}
}

// Enquanto a conversa antiga ainda pode voltar, ninguém toma o lugar dela.
func TestVoltaEsperaRetomada(t *testing.T) {
	spec := []paneSpec{{PaneID: 0, Resume: &resumeSpec{SessionID: rqSID(0)}}}
	offer := resumeOffer{PaneID: 2, SessionID: rqSID(0), Agent: "claude"}
	for name, set := range map[string]func(w *pendWorld) func(){
		"sendo digitada": func(w *pendWorld) func() {
			w.hub.claims.Mark(rqSID(0), 2, time.Now())
			return func() { w.hub.claims.Drop(rqSID(0), 2) }
		},
		"na faixa": func(w *pendWorld) func() {
			w.hub.resumeList = []resumeOffer{offer}
			return func() { w.hub.resumeList = nil }
		},
		"restaurando": func(w *pendWorld) func() {
			w.hub.restore.running = true
			return func() { w.hub.restore.running = false }
		},
		"host sem decisão": func(w *pendWorld) func() {
			w.hub.restore.decided = ""
			return func() { w.hub.restore.decided = w.host }
		},
		"queda do WSL sem resposta": func(w *pendWorld) func() {
			w.hub.restore.wsl.pending = spec
			return func() { w.hub.restore.wsl.pending = nil }
		},
		"receita de outro host": func(w *pendWorld) func() {
			w.hub.restore.saved.specs = spec
			return func() { w.hub.restore.saved.specs = nil }
		},
		"esperando a pasta": func(w *pendWorld) func() {
			w.hub.restore.holds.add(restorePending{PaneID: 70, Spec: spec[0]})
			return func() { w.hub.restore.holds.take(70) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newBackWorld(t)
			free := set(w)
			w.live(1, 2, 3, 9)
			w.named(9, "ALFA")
			w.rec(t, 5, 9, "startup")
			w.follow()
			if w.member(5) != nil {
				t.Fatal("tomou o lugar de quem ainda volta")
			}
			free()
			w.follow()
			if w.member(5) == nil {
				t.Fatalf("não voltou depois: %+v", w.group())
			}
		})
	}
	// o terminal guardado para ela é o mesmo em que a pessoa abriu a nova: já não vai voltar ali
	w := newBackWorld(t)
	w.hub.resumeList = []resumeOffer{{PaneID: 9, SessionID: rqSID(0), Agent: "claude"}}
	w.live(1, 2, 3, 9)
	w.named(9, "ALFA")
	w.rec(t, 5, 9, "startup")
	w.follow()
	if w.member(5) == nil {
		t.Fatal("a oferta do próprio terminal não segura")
	}
}

// Um /rename digitado por outro agente não é nome dado pela pessoa.
func TestVoltaRenamePelaPonte(t *testing.T) {
	old := sessionNames
	sessionNames = &sessionNameStore{dir: t.TempDir(), logf: t.Logf}
	defer func() { sessionNames = old }()
	seen := func(name string) {
		sessionNames.Observe(map[int]paneNameSeen{4: {Session: rqSID(4), Title: name, Source: "user"}})
	}
	c, _ := newFakeCmd(t)
	c.d.renamed = func(pane int, name string) { sessionNames.ByAgent(rqSID(pane), name) }
	c.noteRename(4, "  /rename ALFA \nresto")
	seen("ALFA")
	if sessionNames.Name(rqSID(4)) != "ALFA" || sessionNames.Given(rqSID(4)) != "" {
		t.Fatal("nome dado por agente")
	}
	sessionNames.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
	seen("ALFA") // renovado depois de um dia: continua do agente
	if sessionNames.Given(rqSID(4)) != "" {
		t.Fatal("virou nome da pessoa")
	}
	seen("GAMA") // a pessoa deu outro
	if sessionNames.Given(rqSID(4)) != "GAMA" {
		t.Fatal("o da pessoa vale")
	}
	c.noteRename(5, "leia o /rename ALFA")
	c.noteRename(5, "/rename")
	if sessionNames.Name(rqSID(5)) != "" {
		t.Fatal("não era um /rename")
	}
}

// O programa da ponte pode subir antes de o gancho registrar a conversa: o envio confere de novo,
// nos dois sentidos.
func TestVoltaRegistroDepoisDaPonte(t *testing.T) {
	for _, out := range []bool{true, false} {
		w := newBackWorld(t)
		if err := settings.setPonte(PonteSettings{Enabled: true}); err != nil {
			t.Fatal(err)
		}
		w.hub.groups = &groupOpener{}
		w.live(1, 2, 3, 9)
		w.follow()
		w.named(9, "ALFA")
		w.h.register(grpID(5), "novo", "windows", `C:\novo`, 60)
		w.now = w.now.Add(time.Second)
		w.rec(t, 5, 9, "startup")
		from, to := grpID(5), "CARLOS"
		if !out {
			from, to = w.c, "novo"
		}
		b, _ := json.Marshal(map[string]any{"id": from, "to": to, "text": "assunto"})
		r := httptest.NewRequest("POST", "/api/ponte/send", bytes.NewReader(b))
		rec := httptest.NewRecorder()
		(&server{hub: w.hub}).servePonte(rec, r, "")
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "ponte") || w.member(5) == nil {
			t.Fatalf("%v: %d %s", out, rec.Code, rec.Body)
		}
	}
}
