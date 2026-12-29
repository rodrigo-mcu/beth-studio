package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// holdWorld: o hub de verdade (restauração, fila durável, reservas, faixa e "Abrir grupo")
// com um host de mentira, que abre terminais e guarda o que foi digitado em cada um.
type holdWorld struct {
	t     *testing.T
	h     *hub
	mu    sync.Mutex
	next  int
	input map[int]string
	skew  time.Duration
}

func (w *holdWorld) Close() error { return nil }

func (w *holdWorld) Write(b []byte) (int, error) {
	for _, line := range bytes.Split(b, []byte("\n")) {
		var m struct {
			Op   string `json:"op"`
			Req  string `json:"request_id"`
			Pane int    `json:"pane_id"`
			Data string `json:"data"`
		}
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		w.mu.Lock()
		switch m.Op {
		case "spawn":
			w.next++
			id := w.next
			go func() { w.setLive(id); w.h.notifySpawn(m.Req, spawnResult{PaneID: id}) }()
		case "send":
			w.input[m.Pane] += m.Data
		}
		w.mu.Unlock()
	}
	return len(b), nil
}

func (w *holdWorld) setLive(add ...int) {
	settings.mu.Lock()
	if settings.live == nil {
		settings.live = map[int]paneMeta{}
	}
	for _, p := range add {
		settings.live[p] = paneMeta{}
	}
	var l []string
	for p := range settings.live {
		l = append(l, fmt.Sprintf(`{"pane_id":%d,"kind":"cmd"}`, p))
	}
	settings.mu.Unlock()
	w.h.mu.Lock()
	w.h.lastList = []byte(`{"ev":"list","panes":[` + strings.Join(l, ",") + `]}`)
	w.h.mu.Unlock()
}

func newHoldWorld(t *testing.T, mode string) *holdWorld {
	t.Helper()
	withTestSettings(t, "7")
	prev, stat := agentGroups.Load(), sessionHistoryStat
	sessionHistoryStat = func(string) (int64, bool) { return 10, true }
	t.Cleanup(func() { agentGroups.Store(prev); sessionHistoryStat = stat })
	agentGroups.Store(nil)
	if err := settings.setAgentResume(AgentResumeSettings{Mode: mode}); err != nil {
		t.Fatal(err)
	}
	w := &holdWorld{t: t, next: 100, input: map[int]string{}}
	w.reopenStudio()
	return w
}

// reopenStudio: outro Studio, no mesmo host e com os mesmos arquivos.
func (w *holdWorld) reopenStudio() {
	h := newHub(false)
	w.h = h
	h.bridge = &bridge{hub: h, stdin: w}
	h.resumeQ = newHubResumeQueue(h)
	h.resumeQ.d.now = func() time.Time { return time.Now().Add(w.skew) }
	h.resumeQ.openedAt = time.Now().Add(-time.Hour)
	h.resumeQ.d.paneAgents = nil
	h.restore = newHubRestore(h)
	h.restore.decided = settings.hostID()
	if agentGroups.Load() != nil {
		w.groupsOn()
	}
	w.setLive()
}

func (w *holdWorld) groupsOn() {
	ctx, cancel := context.WithCancel(context.Background())
	w.t.Cleanup(cancel)
	w.h.groups = newHubGroups(ctx, w.h)
	d := &w.h.groups.d
	d.live = nil
	d.history = func(groupMember) (int64, string, bool) { return 10, "", true }
	d.dirOK = func(string) bool { return true }
	d.shellWait, d.gap = 0, 0
	tick := make(chan struct{}, 1)
	d.sleep = func(context.Context, time.Duration) {
		select { // a fila anda enquanto o grupo espera
		case tick <- struct{}{}:
			w.tick()
			<-tick
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

// group cria um grupo com os agentes dados.
func (w *holdWorld) group(ms ...groupMember) string {
	w.t.Helper()
	if agentGroups.Load() == nil {
		w.groupsOn()
	}
	return mustGroup(w.t, agentGroups.Load(), fmt.Sprint("G", len(agentGroups.Load().Snapshot().Groups)), ms...)
}

func holdSpec(i int) paneSpec {
	return paneSpec{PaneID: i, Order: i, ShellID: "cmd", Kind: "cmd", Cwd: `C:\p` + fmt.Sprint(i), Title: fmt.Sprint("t", i),
		Resume: &resumeSpec{Agent: "claude", SessionID: rqSID(i), Cwd: `C:\p` + fmt.Sprint(i)}}
}

func holdFile(n int) specsFile {
	f := specsFile{Version: specsVersion, HostID: "1@1", SavedAt: time.Now().Format(time.RFC3339)}
	for i := 0; i < n; i++ {
		f.Specs = append(f.Specs, holdSpec(i))
	}
	return f
}

func (w *holdWorld) restore(f specsFile) { w.h.runRestoreJob(f, w.h.restore) }

func (w *holdWorld) tick() {
	w.skew += 10 * time.Second
	w.h.resumeQ.Tick()
}

// typed: as conversas retomadas, na ordem; repetida aparece duas vezes.
func (w *holdWorld) typed() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, s := range w.input {
		for i := 0; i < 10; i++ {
			for n := strings.Count(s, rqSID(i)); n > 0; n-- {
				out = append(out, fmt.Sprint(i))
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, "")
}

func (w *holdWorld) wantTyped(want, when string) {
	w.t.Helper()
	if got := w.typed(); got != want {
		w.t.Fatalf("%s: retomadas %q, quero %q", when, got, want)
	}
}

func (w *holdWorld) terminals() int { w.mu.Lock(); defer w.mu.Unlock(); return w.next - 100 }

func (w *holdWorld) band() (out []string) {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	for _, o := range w.h.resumeList {
		for i := 0; i < 10; i++ {
			if o.SessionID == rqSID(i) {
				out = append(out, strings.TrimSuffix(fmt.Sprint(i, ":", o.Reason), ":"))
			}
		}
	}
	slices.Sort(out) // os terminais abrem 3 por vez, em qualquer ordem
	return out
}

func (w *holdWorld) open(g string, want int) {
	w.t.Helper()
	n, err := w.h.groups.Open(g, nil, false)
	if err != nil || n != want {
		w.t.Fatalf("abrir: %d %v, quero %d", n, err, want)
	}
	w.h.groups.wg.Wait()
	data := agentGroups.Load().Snapshot()
	for _, m := range data.group(g).Members {
		if j, ok := w.h.groups.Job(m.ID); ok && j.state != gjDone {
			w.t.Fatalf("%s: %+v", m.Name, j)
		}
	}
}

func (w *holdWorld) post(path, body string) {
	w.t.Helper()
	rec := httptest.NewRecorder()
	(&server{hub: w.h}).serveAgentResume(rec, httptest.NewRequest("POST", "/api/agent-resume"+path, strings.NewReader(body)))
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		w.t.Fatal(rec.Body.String())
	}
}

// O pedido do Rodrigo: depois de reiniciar, com "retomar sozinho", só quem está fora de
// grupo volta; "Abrir grupo" traz os outros, no terminal que a restauração recriou.
func TestAutomaticoNaoRetomaMembroDeGrupo(t *testing.T) {
	for _, c := range []struct{ mode, alone, band string }{
		{"auto", "2", "[0:grupo 1:grupo]"},
		{"ask", "", "[0 1 2]"},
		{"off", "", "[]"},
	} {
		for _, dismiss := range []bool{false, true} {
			t.Run(fmt.Sprint(c.mode, " esquecer=", dismiss), func(t *testing.T) {
				w := newHoldWorld(t, c.mode)
				g := w.group(gm(0), gm(1))
				w.restore(holdFile(3))
				w.tick()
				w.wantTyped(c.alone, "sozinho")
				if got := fmt.Sprint(w.band()); got != c.band {
					t.Fatalf("faixa %s, quero %s", got, c.band)
				}
				for _, m := range agentGroups.Load().Snapshot().Groups[0].Members {
					if v := w.h.groupMemberView(m, time.Now()); v.State != "fechado" {
						t.Fatalf("no grupo aparece %+v", v)
					}
				}
				if dismiss && c.mode != "off" {
					w.post("/dismiss", `{"all":true}`)
				}
				w.reopenStudio() // reabrir o Studio não muda nada
				w.tick()
				w.wantTyped(c.alone, "Studio reaberto")
				w.open(g, 2)
				w.wantTyped("01"+c.alone, "Abrir grupo")
				if w.terminals() != 3 {
					t.Fatalf("%d terminais: sobrou um vazio", w.terminals())
				}
				w.tick()
				w.wantTyped("01"+c.alone, "depois")
			})
		}
	}
}

// Um terminal recriado que a pessoa passou a usar não recebe o comando do grupo.
func TestAbrirGrupoNaoDigitaEmTerminalUsado(t *testing.T) {
	w := newHoldWorld(t, "auto")
	g := w.group(gm(0), gm(1))
	w.restore(holdFile(2))
	used := w.h.resumeList[0].PaneID
	_ = w.h.bridge.write(map[string]any{"op": "send", "pane_id": used, "data": "npm run dev"})
	_ = w.h.bridge.write(map[string]any{"op": "send", "pane_id": used, "data": "\r"})
	for i := 0; i < 500 && len(w.h.resumeQ.WaitingFor(settings.hostID())) > 1; i++ {
		time.Sleep(10 * time.Millisecond) // a anotação não segura a tecla
	}
	w.open(g, 2)
	w.wantTyped("01", "Abrir grupo")
	if w.input[used] != "npm run dev\r" || w.terminals() != 3 {
		t.Fatalf("terminal usado recebeu %q; %d terminais", w.input[used], w.terminals())
	}
}

// Dois reinícios seguidos antes do clique: a receita do meio ainda sabe de quem é o terminal.
func TestDuasQuedasAntesDeAbrirOGrupo(t *testing.T) {
	for _, mode := range []string{"auto", "off"} {
		w := newHoldWorld(t, mode)
		g := w.group(gm(0), gm(1))
		w.restore(holdFile(2))
		f := specsFile{Version: specsVersion, HostID: settings.hostID(), Specs: w.h.restore.d.buildSpecs(w.h.lastList)}
		if len(f.Specs) != 2 || f.Specs[0].Resume == nil || f.Specs[1].Resume == nil {
			t.Fatalf("receita: %+v", f.Specs)
		}
		for i := range f.Specs {
			f.Specs[i].ShellID, f.Specs[i].Kind = "cmd", "cmd"
		}
		if err := os.WriteFile(filepath.Join(dataDir(), "host.pid"), []byte("8"), 0o644); err != nil {
			t.Fatal(err)
		}
		settings.mu.Lock()
		settings.live = nil
		settings.mu.Unlock()
		w.h.restore.decided = settings.hostID()
		if w.next = 100; !strings.HasPrefix(settings.hostID(), "8@") {
			t.Fatal(settings.hostID())
		}
		w.restore(f)
		w.tick()
		w.wantTyped("", "sozinho")
		w.open(g, 2)
		w.wantTyped("01", "Abrir grupo")
		if w.terminals() != 2 {
			t.Fatalf("%s: %d terminais", mode, w.terminals())
		}
	}
}

// O que a pessoa pede vale para todos.
func TestPedidoRetomaMembroDeGrupo(t *testing.T) {
	t.Run("restauração pedida, retomar sozinho", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		w.group(gm(0))
		f := holdFile(2)
		f.Asked = true
		w.restore(f)
		w.tick()
		w.wantTyped("01", "pedida")
	})
	t.Run("restaurar --retomar", func(t *testing.T) {
		w := newHoldWorld(t, "off")
		w.group(gm(0))
		f := holdFile(2)
		f.Asked, f.Retomar = true, true
		w.restore(f)
		w.tick()
		w.wantTyped("01", "comando")
	})
	t.Run("Retomar todas na faixa", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		g := w.group(gm(0), gm(1))
		w.restore(holdFile(3))
		w.tick()
		w.post("/run", `{"all":true}`)
		w.wantTyped("012", "faixa")
		w.open(g, 0)
	})
	t.Run("retomar da pausa combinada", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		w.group(gm(0), gm(1))
		w.h.pausa = newHubPausa(w.h)
		w.h.pausa.st = pausaState{Stage: pausaResuming, Agents: []pausaAgent{{Pane: 0, SessionID: rqSID(0)}, {Pane: 2, SessionID: rqSID(2)}}}
		w.restore(holdFile(3)) // a conversa 1 não estava na pausa: faixa, como sempre
		w.tick()
		w.wantTyped("02", "pausa")
		if got := fmt.Sprint(w.band()); got != "[1]" {
			t.Fatal(got)
		}
	})
}

func TestSemGrupoOuGruposIlegiveisTudoComoAntes(t *testing.T) {
	t.Run("sem grupo", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		w.groupsOn()
		w.restore(holdFile(3))
		w.tick()
		w.wantTyped("012", "sem grupo")
		if b, _ := os.ReadFile(resumeQueuePath()); strings.Contains(string(b), "waiting") {
			t.Fatal("nada de grupo no arquivo")
		}
	})
	t.Run("ilegível", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		if err := os.WriteFile(filepath.Join(dataDir(), agentGroupsFile), []byte(`{"version":99,"groups":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		w.groupsOn()
		w.restore(holdFile(3))
		w.tick()
		w.wantTyped("012", "ilegível")
	})
}

// A receita e o grupo podem não ter visto a mesma troca de conversa (/clear logo antes da queda).
func TestAutomaticoConversaTrocada(t *testing.T) {
	t.Run("a receita ficou com a antiga", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		m := gm(0)
		m.Session = rqSID(5)
		g := w.group(m)
		s := agentGroups.Load()
		_ = s.mutate(func(d *agentGroupsData) error { d.Groups[0].Members[0].Prev = []string{rqSID(0)}; return nil })
		w.restore(holdFile(2))
		w.tick()
		w.wantTyped("1", "sozinho")
		w.open(g, 1)
		w.wantTyped("15", "Abrir grupo")
		if w.terminals() != 2 {
			t.Fatal("terminal a mais")
		}
	})
	t.Run("o grupo ficou com a antiga", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		m := gm(0)
		m.Session = rqSID(5)
		g := w.group(m)
		writeTestRecord(t, agentRecord{Agent: "claude", SessionID: rqSID(0), Pane: 0, Host: "1@1", At: 200, Source: "clear", Cwd: `C:\p0`})
		w.restore(holdFile(2))
		w.tick()
		w.wantTyped("1", "sozinho")
		w.open(g, 1)
		w.wantTyped("01", "Abrir grupo")
	})
	t.Run("conversa antiga reaberta fora do grupo", func(t *testing.T) {
		w := newHoldWorld(t, "auto")
		m := gm(7)
		w.group(m)
		_ = agentGroups.Load().mutate(func(d *agentGroupsData) error { d.Groups[0].Members[0].Prev = []string{rqSID(0)}; return nil })
		w.restore(holdFile(1)) // terminal 0, e o membro estava no 7
		w.tick()
		w.wantTyped("0", "não é o agente do grupo")
	})
}

// --- fila durável ------------------------------------------------------------

func heldDeps(f *fakeRQ, in map[string]bool) resumeQueueDeps {
	d := f.deps()
	d.held = func(o resumeOffer) (resumeOffer, bool) { f.mu.Lock(); defer f.mu.Unlock(); return o, in[o.SessionID] }
	return d
}

func TestFilaGravadaAntesNaoRetomaMembro(t *testing.T) {
	for _, c := range []struct {
		source string
		typed  int
	}{{"restauracao", 1}, {"pausa", 3}, {"grupo", 3}} {
		t.Run(c.source, func(t *testing.T) {
			f := newFakeRQ()
			st := resumeQueueState{Host: f.host, Source: c.source, CreatedAt: 1}
			for _, o := range rqOffers(3) {
				st.Items = append(st.Items, resumeQueueItem{resumeOffer: o, State: rqQueued})
			}
			f.saved, _ = json.Marshal(st)
			q := newResumeQueue(heldDeps(f, map[string]bool{rqSID(0): true, rqSID(1): true}))
			q.Tick() // antes de esperar a leitura dos processos: "Abrir grupo" já pode abrir
			if _, ok := q.PendingSession(rqSID(0)); ok == (c.source == "restauracao") {
				t.Fatalf("na fila=%v", ok)
			}
			f.advance(2 * time.Minute)
			q.Tick()
			if len(f.typedPanes()) != c.typed {
				t.Fatalf("%v", f.typedPanes())
			}
			if c.typed == 1 {
				if last := f.shown[len(f.shown)-1]; len(last) != 2 || last[0].Reason != rqGroup {
					t.Fatalf("faixa %+v", last)
				}
				if o, _, ok := q.TakeWaiting(rqSID(1)); !ok || o.PaneID != 1 {
					t.Fatalf("o terminal dele fica guardado: %+v", o)
				}
			}
		})
	}
}

func TestEntrouNoGrupoComARetomadaAndando(t *testing.T) {
	f := newFakeRQ()
	in := map[string]bool{}
	d := heldDeps(f, in)
	typeIn := d.typeIn
	d.typeIn = func(o resumeOffer) error {
		if o.PaneID == 0 {
			f.mu.Lock()
			in[rqSID(0)], in[rqSID(2)] = true, true // o 0 já está sendo digitado; o 2 ainda não
			f.mu.Unlock()
		}
		return typeIn(o)
	}
	q := newResumeQueue(d)
	q.Start(rqAuto, f.host, rqOffers(4), nil, 0, 0, 0)
	q.Tick()
	q.Tick()
	if got := fmt.Sprint(f.typedPanes()); got != "[0 1 3]" {
		t.Fatal(got)
	}
	if q.ItemState(0, rqSID(0)) != rqDone || q.ItemState(2, rqSID(2)) != rqGroup || q.Pending() != 0 {
		t.Fatalf("%+v", q.State())
	}
	// "Abrir grupo" depois: entra na fila e é digitada, mesmo em cima da restauração automática
	q.Start(rqAuto, f.host, []resumeOffer{{PaneID: 8, SessionID: rqSID(8)}}, nil, 0, 0, time.Minute)
	if !q.Add("grupo", f.host, resumeOffer{PaneID: 2, SessionID: rqSID(2)}, 0) {
		t.Fatal("devia entrar")
	}
	f.advance(2 * time.Minute)
	q.Tick()
	if got := fmt.Sprint(f.typedPanes()); got != "[0 1 3 8 2]" {
		t.Fatal(got)
	}
}

// --- quem pediu ----------------------------------------------------------------

func TestRestauracaoSabeSeFoiPedida(t *testing.T) {
	last := func(h *coordHarness, c *restoreCoordinator) specsFile {
		c.waitIdle()
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.started) != 1 {
			t.Fatalf("%d restaurações", len(h.started))
		}
		return h.started[0]
	}
	t.Run("queda do host", func(t *testing.T) {
		h := newCoordHarness()
		h.setFile("100@1", 1, paneSpec{PaneID: 1, ShellID: "cmd", Kind: "cmd"})
		c := newTestCoordinator(h)
		c.onList([]byte(listEmpty))
		if last(h, c).Asked {
			t.Fatal("é automática")
		}
	})
	t.Run("lista guardada, página de início e comando", func(t *testing.T) {
		for _, start := range []func(c *restoreCoordinator) bool{
			func(c *restoreCoordinator) bool {
				c.saved.host, c.saved.specs = "1@1", []paneSpec{{PaneID: 1}}
				return c.restoreSaved()
			},
			func(c *restoreCoordinator) bool { return c.recreateChosen("1@1", []paneSpec{{PaneID: 1}}) },
			func(c *restoreCoordinator) bool {
				return c.startKeptOpt("1@1", []paneSpec{{PaneID: 1}}, false, "comando_local", "%d %s")
			},
		} {
			h := newCoordHarness()
			c := newTestCoordinator(h)
			if !start(c) || !last(h, c).Asked {
				t.Fatal("foi pedida")
			}
		}
	})
	t.Run("WSL", func(t *testing.T) {
		for _, x := range []struct {
			name          string
			auto, planned bool
			asked         bool
		}{{"reabrir sozinho", true, false, false}, {"reinício pedido", false, true, true}, {"clique", false, false, true}} {
			h, c, _ := wslLostHarness(true)
			h.built = append([]paneSpec(nil), h.file.Specs...)
			c.d.wslAuto = func() bool { return x.auto }
			c.onList([]byte(listWSL3))
			c.waitIdle()
			if x.planned {
				c.planWSLRestart()
			}
			c.onList([]byte(listWSLGone))
			c.waitIdle()
			if !x.auto && !x.planned && !c.reopenWSL() {
				t.Fatal("clique")
			}
			if last(h, c).Asked != x.asked {
				t.Fatal(x.name)
			}
		}
	})
	t.Run("interrompida no meio continua como era", func(t *testing.T) {
		for _, asked := range []bool{false, true} {
			h := newCoordHarness()
			h.setFile("200@2", 0, paneSpec{PaneID: 1, ShellID: "cmd", Kind: "cmd"})
			h.built = nil
			d := h.deps()
			d.loadMarker = func() (specsFile, bool) {
				f := holdFile(1)
				f.SavedAt, f.Asked = h.now.Format(time.RFC3339), asked
				b, _ := json.Marshal(f) // passa pelo disco
				var back specsFile
				return back, json.Unmarshal(b, &back) == nil
			}
			c := newRestoreCoordinator(d)
			c.onList([]byte(listTwo))
			if last(h, c).Asked != asked {
				t.Fatal(asked)
			}
		}
	})
}

// O terminal WSL que só abriu depois (a pasta demorou) também fica para o grupo; e, se o
// grupo abriu a conversa antes, ele não abre mais.
func TestTerminalPendenteDeMembro(t *testing.T) {
	w := newHoldWorld(t, "auto")
	g := w.group(gm(0), gm(1))
	pend := func(i int) restorePending {
		return restorePending{PaneID: i, OldHost: "1@1", Cwd: holdSpec(i).Cwd, Spec: holdSpec(i)}
	}
	w.h.restore.holds.set([]restorePending{pend(0), pend(1), pend(3)})
	d := w.h.pendingDeps()
	d.dirExists = func(_ context.Context, _, p string) bool { return p == holdSpec(0).Cwd }
	if w.h.restore.holds.retryAll(context.Background(), d) != 1 {
		t.Fatal("o 0 devia abrir")
	}
	w.wantTyped("", "só o terminal")
	w.open(g, 2)
	w.wantTyped("01", "Abrir grupo")
	if left := w.h.restore.holds.list(); w.terminals() != 2 || len(left) != 1 || left[0].PaneID != 3 {
		t.Fatalf("%d terminais, pendentes %+v", w.terminals(), left)
	}
}

// Acordar da hibernação é pedido da pessoa (abriu o terminal): vale para membro de grupo.
func TestHibAcordaMembroDeGrupo(t *testing.T) {
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	f := newHibFake()
	f.sess[7] = rqSID(0)
	s := testGroupStore(t)
	mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	c := f.coord()
	f.run(c, 31*time.Minute, true, readyIdle)
	f.sess[7] = ""
	f.run(c, 40*time.Second, false, readyIdle)
	if v := c.View(); v.Panes["7"].State != hibStHibernated {
		t.Fatalf("%+v %v", v.Panes["7"], f.logs)
	}
	if err := c.WakeNow(7); err != nil {
		t.Fatal(err)
	}
	if last := f.typed[len(f.typed)-1]; !strings.Contains(last, "--resume "+rqSID(0)) {
		t.Fatalf("digitou %v", f.typed)
	}
}
