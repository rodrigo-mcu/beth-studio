package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testGroupStore(t *testing.T) *groupStore {
	t.Helper()
	return openGroupStore(filepath.Join(t.TempDir(), agentGroupsFile), t.Logf)
}

func gm(i int) groupMember {
	return groupMember{Agent: "claude", Name: fmt.Sprint("agente ", i), Side: "windows", Kind: "cmd", ShellID: "cmd",
		Cwd: `C:\p` + fmt.Sprint(i), Session: rqSID(i), SessionAt: 100, Host: "1@1", Pane: i}
}

func mustGroup(t *testing.T, s *groupStore, name string, ms ...groupMember) string {
	t.Helper()
	id, err := s.Create(name, ms, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestGroupStoreCadastro(t *testing.T) {
	s := testGroupStore(t)
	if s.Any() {
		t.Fatal("começa vazio")
	}
	if _, err := os.Stat(s.path); err == nil {
		t.Fatal("sem grupo não há arquivo")
	}
	a := mustGroup(t, s, "  Loja \n nova ", gm(0), gm(1))
	b := mustGroup(t, s, "Site")
	if s.Snapshot().Groups[0].Name != "Loja nova" {
		t.Fatalf("nome: %q", s.Snapshot().Groups[0].Name)
	}
	for _, bad := range []string{"", "  ", "site", strings.Repeat("x", 61)} {
		if _, err := s.Create(bad, nil, time.Now()); err == nil {
			t.Fatalf("nome %q não vale", bad)
		}
	}
	// um agente, um grupo: entrar no outro tira deste, e quem ele coordenava fica solto
	ms := s.Snapshot().Groups[0].Members
	if err := s.SetCoordinator(a, ms[1].ID, ms[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(b, []groupMember{gm(0), gm(0)}); err != nil {
		t.Fatal(err)
	}
	d := s.Snapshot()
	if len(d.Groups[0].Members) != 1 || d.Groups[0].Members[0].Coordinator != "" || len(d.Groups[1].Members) != 1 {
		t.Fatalf("%+v", d)
	}
	if err := s.Rename(b, "loja nova"); err == nil {
		t.Fatal("nome repetido")
	}
	if err := s.Rename(b, "Portal"); err != nil {
		t.Fatal(err)
	}
	// gravado a cada mudança
	again := openGroupStore(s.path, t.Logf)
	if got := fmt.Sprint(again.Snapshot()); got != fmt.Sprint(s.Snapshot()) {
		t.Fatalf("disco: %s", got)
	}
	if err := s.Delete(a); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Of(rqSID(1)); ok || s.Delete(a) == nil {
		t.Fatal("grupo apagado")
	}
}

func TestGroupStoreCoordenadorSemVolta(t *testing.T) {
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0), gm(1), gm(2))
	m := s.Snapshot().Groups[0].Members
	if s.SetCoordinator(g, m[1].ID, m[0].ID) != nil || s.SetCoordinator(g, m[2].ID, m[1].ID) != nil {
		t.Fatal("cadeia normal")
	}
	if s.SetCoordinator(g, m[0].ID, m[2].ID) == nil || s.SetCoordinator(g, m[0].ID, m[0].ID) == nil || s.SetCoordinator(g, m[0].ID, "nada") == nil {
		t.Fatal("volta, si mesmo ou desconhecido não valem")
	}
	if s.SetCoordinator(g, m[1].ID, "") != nil {
		t.Fatal("tirar o coordenador")
	}
}

// O arquivo aceita bridge_only sem migração, e ele sobrevive às outras mudanças.
func TestGroupStoreBridgeOnly(t *testing.T) {
	s := testGroupStore(t)
	mustGroup(t, s, "G", gm(0))
	b, _ := os.ReadFile(s.path)
	if strings.Contains(string(b), "bridge_only") {
		t.Fatal("ausente = desligado")
	}
	if r, ok := s.Of(rqSID(0)); !ok || r.BridgeOnly {
		t.Fatal("desligado por padrão")
	}
	b = []byte(strings.Replace(string(b), `"name": "G"`, `"name": "G", "bridge_only": true`, 1))
	if err := os.WriteFile(s.path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	s = openGroupStore(s.path, t.Logf)
	id := s.Snapshot().Groups[0].ID
	if err := s.Rename(id, "H"); err != nil {
		t.Fatal(err)
	}
	if r, ok := openGroupStore(s.path, t.Logf).Of(rqSID(0)); !ok || !r.BridgeOnly || r.GroupName != "H" {
		t.Fatalf("%+v %v", r, ok)
	}
}

func TestGroupStoreArquivoRuim(t *testing.T) {
	p := filepath.Join(t.TempDir(), agentGroupsFile)
	for _, raw := range []string{"{lixo", `{"version": 99, "groups": []}`} {
		if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		s := openGroupStore(p, t.Logf)
		if _, err := s.Create("G", nil, time.Now()); err == nil {
			t.Fatal("não pode gravar por cima do que não leu")
		}
		if b, _ := os.ReadFile(p); string(b) != raw {
			t.Fatalf("mudou o arquivo: %s", b)
		}
	}
}

func TestGroupFollow(t *testing.T) {
	rec := func(pane, sid int, at int64, source string) agentRecord {
		return agentRecord{Agent: "claude", SessionID: rqSID(sid), Pane: pane, Host: "1@1", Cwd: `C:\novo`, At: at, Source: source}
	}
	ended := func(r agentRecord) agentRecord { r.Ended = r.At + 1; return r }
	for _, c := range []struct {
		name    string
		recs    []agentRecord
		old     *agentRecord
		host    string
		sid     int
		pane    int
		changed bool
	}{
		{name: "nada mudou", recs: []agentRecord{rec(0, 0, 100, "")}, sid: 0, pane: 0},
		{name: "clear", recs: []agentRecord{rec(0, 5, 200, "clear")}, sid: 5, pane: 0, changed: true},
		{name: "resume com id novo", recs: []agentRecord{rec(0, 5, 200, "resume")}, sid: 5, pane: 0, changed: true},
		{name: "origem desconhecida", recs: []agentRecord{rec(0, 5, 200, "")}, sid: 5, pane: 0, changed: true},
		{name: "clear e saiu", recs: []agentRecord{ended(rec(0, 5, 200, "clear"))}, sid: 5, pane: 0, changed: true},
		{name: "outro Claude no mesmo terminal", recs: []agentRecord{rec(0, 5, 200, "startup")}, sid: 0, pane: -1, changed: true},
		{name: "conversa de outro agente do grupo", recs: []agentRecord{rec(0, 1, 200, "resume")}, sid: 0, pane: -1, changed: true},
		{name: "registro mais velho", recs: []agentRecord{rec(0, 5, 50, "clear")}, sid: 0, pane: 0},
		{name: "saiu do Claude", recs: []agentRecord{ended(rec(0, 0, 100, ""))}, sid: 0, pane: 0},
		{name: "reaberta em outro terminal", recs: []agentRecord{ended(rec(0, 0, 100, "")), rec(3, 0, 150, "resume")}, sid: 0, pane: 3, changed: true},
		{name: "clear pouco antes de o PC cair", host: "2@2", old: func() *agentRecord { r := rec(0, 5, 200, "clear"); return &r }(), sid: 5, pane: 0, changed: true},
		{name: "host novo, mesmo número, outra conversa", host: "2@2", recs: []agentRecord{rec(0, 7, 300, "clear")}, sid: 0, pane: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := testGroupStore(t)
			mustGroup(t, s, "G", gm(0))
			mustGroup(t, s, "Outro", gm(1))
			host := c.host
			if host == "" {
				host = "1@1"
			}
			in := groupFollowIn{Host: host, Recs: c.recs, Live: map[int]bool{0: true, 3: true},
				Old: func(h string, p int) (agentRecord, bool) {
					if c.old != nil && h == "1@1" && p == 0 {
						return *c.old, true
					}
					return agentRecord{}, false
				}}
			if _, err := s.Follow(in); err != nil {
				t.Fatal(err)
			}
			m := s.Snapshot().Groups[0].Members[0]
			if m.Session != rqSID(c.sid) || m.Pane != c.pane {
				t.Fatalf("sessão %s terminal %d", m.Session, m.Pane)
			}
			r, ok := s.Of(rqSID(c.sid))
			if !ok || !r.Current || r.MemberID != m.ID {
				t.Fatalf("grupo da conversa de agora: %+v %v", r, ok)
			}
			if c.sid != 0 {
				if r, ok := s.Of(rqSID(0)); !ok || r.Current || m.Prev[0] != rqSID(0) || m.Cwd != `C:\novo` {
					t.Fatalf("o id antigo ainda leva ao grupo: %+v %v %+v", r, ok, m)
				}
			}
			if again, _ := s.Follow(in); again {
				t.Fatal("a segunda passada não muda nada")
			}
		})
	}
}

func TestGroupOfSessionSemTravaNemDisco(t *testing.T) {
	s := testGroupStore(t)
	mustGroup(t, s, "G", gm(0))
	s.mu.Lock() // quem grava não atrasa a ponte
	defer s.mu.Unlock()
	done := make(chan bool, 1)
	go func() { _, ok := s.Of(rqSID(0)); done <- ok }()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("não achou")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("esperou a trava")
	}
	var none *groupStore
	if _, ok := none.Of(rqSID(0)); ok {
		t.Fatal("sem cadastro")
	}
}

// --- abrir: restauração e grupo no mesmo mundo -------------------------------

// groupWorld: terminais, registros, fila, reservas e coordenador, com relógio falso.
type groupWorld struct {
	t       *testing.T
	mu      sync.Mutex
	rq      *fakeRQ
	q       *resumeQueue
	claims  *resumeClaims
	coord   *restoreCoordinator
	store   *groupStore
	o       *groupOpener
	next    int
	spawned []paneSpec
	typed   map[string]int
	offers  map[string]resumeOffer
	live    []sessClaude
	liveErr error
	size    map[string]int64 // -1 = sem conversa
	pending string           // pasta que não existe no WSL
	onSleep func()
	onSpawn func()
	// recDelay: quanto o Claude leva para aparecer nos registros (negativo = nunca)
	recDelay time.Duration
	appear   []agentRecord
}

func newGroupWorld(t *testing.T) *groupWorld {
	w := &groupWorld{t: t, rq: newFakeRQ(), next: 100, typed: map[string]int{}, offers: map[string]resumeOffer{}, size: map[string]int64{}, recDelay: 5 * time.Second}
	w.rq.live = []int{}
	now := func() time.Time { w.rq.mu.Lock(); defer w.rq.mu.Unlock(); return w.rq.now }
	host := func() string { w.rq.mu.Lock(); defer w.rq.mu.Unlock(); return w.rq.host }
	w.claims = newResumeClaims(now)
	w.claims.host = host
	d := w.rq.deps()
	d.typeIn = func(o resumeOffer) error {
		if !w.claims.Typing(o.SessionID, o.PaneID) {
			return errSessionClaimed
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.typed[o.SessionID]++
		if w.recDelay >= 0 {
			w.appear = append(w.appear, agentRecord{Agent: "claude", SessionID: o.SessionID, Pane: o.PaneID, Host: host(), At: now().Add(w.recDelay).Unix()})
		}
		return nil
	}
	w.q = newResumeQueue(d)
	h := newCoordHarness()
	h.host = w.rq.host
	w.coord = newTestCoordinator(h)
	w.coord.decided = w.rq.host
	w.store = testGroupStore(t)
	w.o = newGroupOpener(context.Background(), w.store, groupOpenDeps{
		now: now, sleep: func(_ context.Context, d time.Duration) { w.tick(d) }, host: host,
		begin: w.coord.beginGroup, end: w.coord.endGroup,
		place: w.place,
		live:  func() ([]sessClaude, error) { return w.live, w.liveErr },
		known: func(pane int) string {
			w.rq.mu.Lock()
			defer w.rq.mu.Unlock()
			r, _ := chatRecordFor(w.rq.recs, pane)
			return r.SessionID
		},
		ensureWSL: func(context.Context, string) error { return nil },
		history: func(m groupMember) (int64, string, bool) {
			n := w.size[m.Session]
			return n, "", n >= 0
		},
		dirOK: func(p string) bool { return p != `C:\sumiu` },
		takeOffer: func(sid string) (resumeOffer, bool) {
			w.mu.Lock()
			defer w.mu.Unlock()
			o, ok := w.offers[sid]
			delete(w.offers, sid)
			return o, ok
		},
		spawn: func(_ context.Context, specs []paneSpec, _ func(string)) restoreResult {
			if w.onSpawn != nil {
				w.onSpawn()
			}
			res := restoreResult{Map: map[int]int{}}
			for _, s := range specs {
				if w.pending != "" && s.Cwd == w.pending {
					res.Pending = append(res.Pending, restorePending{PaneID: s.PaneID, Cwd: s.Cwd})
					continue
				}
				res.Map[s.PaneID] = w.spawn(s)
			}
			return res
		},
		paneLive: func(p int) bool {
			w.rq.mu.Lock()
			defer w.rq.mu.Unlock()
			for _, x := range w.rq.live {
				if x == p {
					return true
				}
			}
			return false
		},
		placed: func(j *groupJob, m groupMember, host string, pane int, _ bool) {
			_ = w.store.Placed(j.group, j.member, m.Session, host, pane, now())
		},
		enqueue:   func(host string, o resumeOffer, wait time.Duration) bool { return w.q.Add("grupo", host, o, wait) },
		itemState: w.q.ItemState, claims: w.claims, logf: t.Logf,
		turnWait: 10 * time.Minute, typeWait: 10 * time.Minute, batch: 3, gap: 8 * time.Second, shellWait: 3 * time.Second,
	})
	return w
}

func (w *groupWorld) spawn(s paneSpec) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next++
	w.spawned = append(w.spawned, s)
	w.rq.mu.Lock()
	w.rq.live = append(append([]int{}, w.rq.live...), w.next)
	w.rq.mu.Unlock()
	return w.next
}

// tick: o tempo passa, a fila anda e os Claudes digitados aparecem.
func (w *groupWorld) tick(d time.Duration) {
	w.rq.advance(d)
	w.mu.Lock()
	f := w.onSleep
	w.mu.Unlock()
	if f != nil {
		f()
	}
	w.q.Tick()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rq.mu.Lock()
	defer w.rq.mu.Unlock()
	var left []agentRecord
	for _, r := range w.appear {
		if r.At <= w.rq.now.Unix() {
			w.rq.recs = append(append([]agentRecord{}, w.rq.recs...), r)
		} else {
			left = append(left, r)
		}
	}
	w.appear = left
}

func (w *groupWorld) place(m groupMember) (string, int) {
	w.rq.mu.Lock()
	live := map[int]bool{}
	for _, p := range w.rq.live {
		live[p] = true
	}
	r, ok := openIn(w.rq.recs, live, m.Session)
	w.rq.mu.Unlock()
	if ok {
		return gpOpen, r.Pane
	}
	if p, ok := w.q.PendingSession(m.Session); ok {
		return gpResuming, p
	}
	if p, _, ok := w.claims.Active(m.Session); ok {
		return gpResuming, p
	}
	return "", -1
}

// restore: o que runRestoreJob e afterRestoreResume fazem com a receita.
func (w *groupWorld) restore(auto bool, sids ...int) {
	var run []resumeOffer
	for _, i := range sids {
		if st, _ := w.place(gm(i)); st != "" {
			continue // dropGroupSpecs
		}
		o := resumeOffer{PaneID: w.spawn(paneSpec{Cwd: gm(i).Cwd}), SessionID: rqSID(i), Agent: "claude"}
		if auto {
			run = append(run, o)
		} else {
			w.mu.Lock()
			w.offers[o.SessionID] = o
			w.mu.Unlock()
		}
	}
	if auto {
		w.q.Start("restauracao", w.rq.host, run, nil, 0, 0, 0)
	}
}

func (w *groupWorld) open(g string, force bool, members ...string) int {
	w.t.Helper()
	n, err := w.o.Open(g, members, force)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *groupWorld) onceEach(n int) {
	w.t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.typed) != n {
		w.t.Fatalf("%d conversas retomadas, quero %d: %v", len(w.typed), n, w.typed)
	}
	for sid, c := range w.typed {
		if c != 1 {
			w.t.Fatalf("conversa %s retomada %d vezes", sid, c)
		}
	}
}

func (w *groupWorld) job(i int) groupJob {
	w.t.Helper()
	j, ok := w.o.Job(w.store.Snapshot().Groups[0].Members[i].ID)
	if !ok {
		w.t.Fatal("sem pedido")
	}
	return j
}

func TestAbrirGrupoEmLotesUmaVezCada(t *testing.T) {
	w := newGroupWorld(t)
	var ms []groupMember
	for i := 0; i < 7; i++ {
		ms = append(ms, gm(i))
	}
	g := mustGroup(t, w.store, "G", ms...)
	maxBatch, last := 0, 0
	w.onSleep = func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if d := len(w.spawned) - last; d > maxBatch {
			maxBatch = d
		}
		last = len(w.spawned)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := 0; i < 5; i++ { // cliques repetidos e duas janelas
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, _ := w.o.Open(g, nil, false)
			mu.Lock()
			total += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	w.o.wg.Wait()
	if total != 7 || len(w.spawned) != 7 || maxBatch > 3 {
		t.Fatalf("pedidos=%d terminais=%d maior lote=%d", total, len(w.spawned), maxBatch)
	}
	w.onceEach(7)
	for i, m := range w.store.Snapshot().Groups[0].Members {
		if w.job(i).state != gjDone || m.Host != w.rq.host || m.Pane <= 100 {
			t.Fatalf("%+v %+v", w.job(i), m)
		}
	}
	w.tick(10 * time.Second)
	if w.open(g, false) != 0 {
		t.Fatal("tudo aberto: nada a fazer")
	}
}

func TestAbrirGrupoLogoDepoisSemRegistro(t *testing.T) {
	w := newGroupWorld(t)
	w.recDelay = -1 // o Claude ainda não apareceu nos registros
	g := mustGroup(t, w.store, "G", gm(0))
	w.open(g, false)
	w.o.wg.Wait()
	if w.open(g, false) != 0 {
		t.Fatal("recém-retomada conta como aberta")
	}
	w.onceEach(1)
}

func TestAbrirGrupoDepoisDaRestauracao(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprint("sozinha=", auto), func(t *testing.T) {
			w := newGroupWorld(t)
			g := mustGroup(t, w.store, "G", gm(0), gm(1))
			w.restore(auto, 0, 1)
			w.open(g, false)
			w.o.wg.Wait()
			w.tick(time.Second)
			w.onceEach(2)
			if len(w.spawned) != 2 {
				t.Fatalf("%d terminais: o grupo devia usar os que a restauração recriou", len(w.spawned))
			}
		})
	}
}

func TestAbrirGrupoAntesDaRestauracao(t *testing.T) {
	w := newGroupWorld(t)
	g := mustGroup(t, w.store, "G", gm(0), gm(1))
	w.open(g, false)
	w.o.wg.Wait()
	w.restore(true, 0, 1, 2) // receita guardada, com a conversa 2 fora do grupo
	w.tick(time.Second)
	w.onceEach(3)
	if len(w.spawned) != 3 {
		t.Fatalf("%d terminais", len(w.spawned))
	}
}

func TestAbrirGrupoEsperaARestauracaoTerminar(t *testing.T) {
	w := newGroupWorld(t)
	g := mustGroup(t, w.store, "G", gm(0), gm(1))
	w.coord.mu.Lock()
	w.coord.running = true
	w.coord.mu.Unlock()
	n := 0
	w.onSleep = func() {
		if n++; n == 5 { // no meio da espera a restauração termina e põe as duas na fila
			if len(w.spawned) != 0 {
				t.Error("o grupo abriu terminal durante a restauração")
			}
			w.restore(true, 0, 1)
			w.coord.finished()
		}
	}
	w.open(g, false)
	w.o.wg.Wait()
	w.tick(10 * time.Second)
	w.onceEach(2)
	if len(w.spawned) != 2 {
		t.Fatalf("%d terminais", len(w.spawned))
	}
}

// A restauração não começa enquanto o grupo abre terminais; a lista que chegou nesse meio
// tempo é tratada depois.
func TestRestauracaoEsperaOGrupo(t *testing.T) {
	h := newCoordHarness()
	h.setFile("100@1", 1, paneSpec{PaneID: 1, ShellID: "cmd", Kind: "cmd"})
	c := newTestCoordinator(h)
	if c.beginGroup("200@2") {
		t.Fatal("ainda não se sabe se há o que restaurar neste host")
	}
	h.mu.Lock()
	h.host = "100@1"
	h.mu.Unlock()
	c.onList([]byte(listTwo))
	if !c.beginGroup("100@1") || c.beginGroup("100@1") {
		t.Fatal("um grupo por vez")
	}
	h.mu.Lock()
	h.host = "300@3" // o host caiu enquanto o grupo abria
	h.mu.Unlock()
	c.onList([]byte(listEmpty))
	c.waitIdle()
	if len(h.started) != 0 {
		t.Fatal("restaurou por cima do grupo")
	}
	c.endGroup()
	c.waitIdle()
	if len(h.started) != 1 {
		t.Fatalf("a restauração devia ter começado: %d", len(h.started))
	}
	if c.beginGroup("300@3") {
		t.Fatal("restaurando: o grupo espera")
	}
}

func TestAbrirGrupoOfertaRetomadaAMaoNoMeio(t *testing.T) {
	w := newGroupWorld(t)
	g := mustGroup(t, w.store, "G", gm(0))
	w.restore(false, 0)
	of := w.offers[rqSID(0)]
	// a pessoa clica em "Retomar" na faixa e em "Abrir grupo" quase juntos
	w.onSpawn = func() {
		if err := w.q.d.typeIn(of); !errors.Is(err, errSessionClaimed) {
			t.Errorf("a conversa estava reservada para o grupo: %v", err)
		}
	}
	delete(w.offers, rqSID(0))
	w.open(g, false)
	w.o.wg.Wait()
	w.tick(10 * time.Second)
	w.onceEach(1)
}

func TestAbrirGrupoMotivos(t *testing.T) {
	w := newGroupWorld(t)
	ms := []groupMember{gm(0), gm(1), gm(2), gm(3), gm(4), gm(5)}
	ms[2].Cwd = `C:\sumiu`
	ms[3].Kind, ms[3].Distro, ms[3].Cwd = "wsl", "Debian", "/mnt/sumiu"
	w.size[rqSID(0)] = -1
	w.size[rqSID(1)] = 400 << 20
	w.pending = "/mnt/sumiu"
	w.live = []sessClaude{{session: rqSID(4), cwd: `C:\p4`}, {cwd: `c:/p5/`}}
	g := mustGroup(t, w.store, "G", ms...)
	w.open(g, false)
	w.o.wg.Wait()
	for i, want := range []string{"não foi encontrada", "muito grande", "não existe mais", "não existe no WSL", "já está aberta", "não dá para saber"} {
		if j := w.job(i); j.state != gjFailed || !strings.Contains(j.note, want) || j.canForce != (i == 1) {
			t.Fatalf("%d: %+v", i, j)
		}
	}
	w.onceEach(0)
	if len(w.spawned) != 0 {
		t.Fatal("nada de terminal vazio no lugar")
	}
	// "Abrir mesmo assim" só naquele agente
	id := w.store.Snapshot().Groups[0].Members[1].ID
	if w.open(g, true) != 6 {
		t.Fatal("quem falhou pode tentar de novo")
	}
	w.o.wg.Wait()
	w.onceEach(0)
	w.open(g, true, id)
	w.o.wg.Wait()
	w.onceEach(1)
}

func TestAbrirGrupoNaDuvidaNaoAbre(t *testing.T) {
	w := newGroupWorld(t)
	w.liveErr = errors.New("negado")
	g := mustGroup(t, w.store, "G", gm(0))
	w.open(g, false)
	w.o.wg.Wait()
	if w.job(0).state != gjFailed || len(w.spawned) != 0 {
		t.Fatalf("%+v", w.job(0))
	}
	// um Claude da mesma pasta cuja conversa o registro conhece não atrapalha
	w.liveErr = nil
	w.live = []sessClaude{{cwd: `C:\p0`, pane: 50, hasPane: true}}
	w.rq.recs = []agentRecord{{Agent: "claude", SessionID: rqSID(9), Pane: 50}}
	w.open(g, false)
	w.o.wg.Wait()
	w.onceEach(1)
}

func TestAbrirGrupoHostCaiNoMeio(t *testing.T) {
	w := newGroupWorld(t)
	g := mustGroup(t, w.store, "G", gm(0))
	w.onSpawn = func() { w.rq.mu.Lock(); w.rq.host = "2@2"; w.rq.mu.Unlock() }
	w.open(g, false)
	w.o.wg.Wait()
	if j := w.job(0); j.state != gjFailed || !strings.Contains(j.note, "reiniciou") {
		t.Fatalf("%+v", j)
	}
	w.onceEach(0)
}

func TestAbrirGrupoDesisteSeARestauracaoNaoTermina(t *testing.T) {
	w := newGroupWorld(t)
	w.coord.running = true
	g := mustGroup(t, w.store, "G", gm(0))
	w.open(g, false)
	w.o.wg.Wait()
	if w.job(0).state != gjFailed || len(w.spawned) != 0 {
		t.Fatalf("%+v", w.job(0))
	}
	w.coord.finished()
	w.open(g, false)
	w.o.wg.Wait()
	w.onceEach(1)
}

// --- no hub --------------------------------------------------------------------

func TestRestauracaoNaoRecriaConversaDoGrupo(t *testing.T) {
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	h := newHub(false)
	specs := []paneSpec{
		{PaneID: 1, Resume: &resumeSpec{Agent: "claude", SessionID: rqSID(0)}},
		{PaneID: 2, Resume: &resumeSpec{Agent: "claude", SessionID: rqSID(1)}},
		{PaneID: 3},
	}
	offers := rqOffers(2)
	h.claims.Typing(rqSID(0), 70)
	h.claims.Typing(rqSID(1), 71)
	agentGroups.Store(nil)
	if len(h.dropGroupSpecs(specs)) != 3 || len(h.dropGroupOffers(offers)) != 2 {
		t.Fatal("sem grupo nada muda")
	}
	s := testGroupStore(t)
	mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	if got := h.dropGroupSpecs(specs); len(got) != 2 || got[0].PaneID != 2 {
		t.Fatalf("%+v", got)
	}
	if got := h.dropGroupOffers(offers); len(got) != 1 || got[0].SessionID != rqSID(1) {
		t.Fatalf("%+v", got)
	}
	h.claims.Drop(rqSID(0), 70)
	if len(h.dropGroupSpecs(specs)) != 3 {
		t.Fatal("fechada: a restauração recria como sempre")
	}
}

func TestAgentGroupsAPI(t *testing.T) {
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	h := newHub(false)
	srv := &server{hub: h}
	do := func(method, p, body, remote string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.serveAgentGroups(rec, httptest.NewRequest(method, agentGroupsRoute+p, strings.NewReader(body)), remote)
		return rec
	}
	if do("GET", "", "", "").Code != http.StatusServiceUnavailable {
		t.Fatal("sem supervisor")
	}
	h.groups = newGroupOpener(context.Background(), s, groupOpenDeps{now: time.Now})
	if do("GET", "", "", "celular").Code != http.StatusForbidden {
		t.Fatal("remoto")
	}
	if b := do("GET", "", "", "").Body.String(); !strings.Contains(b, `"state":"fechado"`) || strings.Contains(b, rqSID(0)) || strings.Contains(b, "bridge_only") {
		t.Fatal(b)
	}
	if b := do("POST", "/renomear", `{"group":"`+g+`","name":"Novo"}`, "").Body.String(); !strings.Contains(b, `"ok":true`) || s.Snapshot().Groups[0].Name != "Novo" {
		t.Fatal(b)
	}
	if b := do("POST", "/criar", `{"name":"X","panes":[77]}`, "").Body.String(); !strings.Contains(b, `"ok":false`) || len(s.Snapshot().Groups) != 1 {
		t.Fatal(b)
	}
	if do("POST", "/nada", `{}`, "").Code != http.StatusNotFound || do("POST", "/apagar", `{`, "").Code != http.StatusBadRequest {
		t.Fatal("pedido ruim")
	}
	h.readOnly = true
	if do("POST", "/apagar", `{"group":"`+g+`"}`, "").Code != http.StatusForbidden {
		t.Fatal("somente leitura")
	}
}

func TestGroupMemberFrom(t *testing.T) {
	withDefaultDistro(t, "Debian")
	r := agentRecord{Side: "wsl", Cwd: "/w", SessionID: rqSID(0), At: 5}
	if m := groupMemberFrom(paneSpec{PaneID: 3, Kind: "powershell", ShellID: "powershell"}, r, "1@1"); m.Kind != "wsl" || m.ShellID != "wsl.default" || m.Distro != "Debian" || m.Cwd != "/w" {
		t.Fatalf("%+v", m)
	}
	if m := groupMemberFrom(paneSpec{Kind: "wsl", ShellID: "wsl.default", Distro: "Ubuntu"}, r, "1@1"); m.Distro != "Ubuntu" {
		t.Fatalf("%+v", m)
	}
}

// "O Claude não apareceu" só quando nenhum foi visto no terminal, neste host.
func TestGrupoClaudeNaoApareceu(t *testing.T) {
	withTestSettings(t, "7", 5)
	h := newHub(false)
	host := settings.hostID()
	h.groups = newGroupOpener(context.Background(), nil, groupOpenDeps{})
	m := gm(0)
	m.ID, m.Host, m.Pane = "a", host, 5
	h.groups.jobs["a"] = &groupJob{member: "a", sid: m.Session, state: gjDone, pane: 5, at: time.Now().Add(-2 * time.Minute)}
	if v := h.groupMemberView(m, time.Now()); v.State != "falhou" || v.Pane != 5 {
		t.Fatalf("%+v", v)
	}
	old := m
	old.Host = "1@1" // o host caiu depois
	if v := h.groupMemberView(old, time.Now()); v.State != "fechado" {
		t.Fatalf("%+v", v)
	}
	writeTestRecord(t, agentRecord{Agent: "claude", SessionID: m.Session, Pane: 5, Host: host, At: 10, Ended: 20})
	if v := h.groupMemberView(m, time.Now()); v.State != "fechado" {
		t.Fatalf("abriu e a pessoa saiu: %+v", v)
	}
}

// withTestSettings: um Studio com este host (host.pid) e estes terminais.
func withTestSettings(t *testing.T, pid string, panes ...int) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_HOST_ID", "")
	prev := settings
	settings = &settingsStore{}
	settings.load(dir)
	t.Cleanup(func() { settings = prev })
	if err := os.WriteFile(filepath.Join(dir, "host.pid"), []byte(pid), 0o644); err != nil {
		t.Fatal(err)
	}
	settings.live = map[int]paneMeta{}
	for _, p := range panes {
		settings.live[p] = paneMeta{}
	}
	agentRecCache.mu.Lock()
	agentRecCache.at = time.Time{}
	agentRecCache.mu.Unlock()
}

func writeTestRecord(t *testing.T, r agentRecord) {
	t.Helper()
	b, _ := json.Marshal(r)
	_ = os.MkdirAll(agentSessionsDir(), 0o755)
	if err := os.WriteFile(agentRecordFile(agentSessionsDir(), r.Host, r.Pane), b, 0o644); err != nil {
		t.Fatal(err)
	}
	agentRecCache.mu.Lock()
	agentRecCache.at = time.Time{}
	agentRecCache.mu.Unlock()
}
