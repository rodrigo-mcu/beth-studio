package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePausa: o mundo de fora da pausa, em memória.
type fakePausa struct {
	mu        sync.Mutex
	now       time.Time
	host      string
	saved     []byte
	recs      []agentRecord
	ponte     map[string]ponteAgent // sid -> agente
	sent      []string              // "id|texto"
	sendErr   map[string]bool
	hist      map[string]int64
	files     map[string]time.Time
	live      []int
	recipe    specsFile
	haveRec   bool
	restarted []specsFile
	restartE  error
	resumed   []int
	offers    []resumeOffer
	logs      []string
	sleeps    int
	archived  int
}

func (f *fakePausa) deps() pausaDeps {
	return pausaDeps{
		now: func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now },
		save: func(b []byte) error {
			f.mu.Lock()
			f.saved = append([]byte(nil), b...)
			f.mu.Unlock()
			return nil
		},
		load: func() ([]byte, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.saved, f.saved != nil
		},
		archive: func(string, []byte) { f.archived++ },
		hostID:  func() string { f.mu.Lock(); defer f.mu.Unlock(); return f.host },
		records: func(string) []agentRecord { return f.recs },
		ponteFind: func(sid string) (ponteAgent, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			a, ok := f.ponte[sid]
			return a, ok
		},
		ponteSend: func(id, text string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.sendErr[id] {
				return errors.New("falhou")
			}
			f.sent = append(f.sent, id+"|"+text)
			return nil
		},
		histStat: func(sid, side string) (int64, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			n, ok := f.hist[sid]
			return n, ok
		},
		fileTime: func(side, p string) (time.Time, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			t, ok := f.files[p]
			return t, ok
		},
		livePanes:   func() []int { return f.live },
		flushRecipe: func() {},
		recipe:      func() (specsFile, bool) { return f.recipe, f.haveRec },
		copyRecipe:  func(specsFile, string) (string, error) { return `C:\dados\pausa\receita.json`, nil },
		pendingNew:  func() []string { return []string{"bethstudio-host.exe.new"} },
		restartHost: func(sf specsFile) ([]string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.restarted = append(f.restarted, sf)
			if f.restartE != nil {
				return nil, f.restartE
			}
			f.host = "200@2"
			return []string{"bethstudio-host.exe.new"}, nil
		},
		resumeIn: func(o resumeOffer) error {
			f.mu.Lock()
			f.resumed = append(f.resumed, o.PaneID)
			f.mu.Unlock()
			return nil
		},
		setOffers: func(o []resumeOffer) { f.mu.Lock(); f.offers = o; f.mu.Unlock() },
		logf: func(format string, args ...any) {
			f.mu.Lock()
			f.logs = append(f.logs, format)
			f.mu.Unlock()
		},
		sleep:        func(time.Duration) { f.mu.Lock(); f.sleeps++; f.mu.Unlock() },
		batchGap:     time.Millisecond,
		firstDelay:   time.Millisecond,
		continueWait: 10 * time.Minute,
	}
}

const (
	sidA = "aaaaaaaa-1111-2222-3333-444444444444"
	sidB = "bbbbbbbb-1111-2222-3333-444444444444"
	sidC = "cccccccc-1111-2222-3333-444444444444"
	sidD = "dddddddd-1111-2222-3333-444444444444"
)

// três agentes rodando (A e B na ponte, C fora dela) e um pronto (D)
func newFakePausa() *fakePausa {
	return &fakePausa{
		now:  time.Date(2026, 12, 2, 14, 30, 0, 0, time.Local),
		host: "100@1",
		recs: []agentRecord{
			{SessionID: sidA, Pane: 1, Side: "windows", Cwd: `C:\proj\a`},
			{SessionID: sidB, Pane: 2, Side: "wsl", Cwd: "/home/u/b"},
			{SessionID: sidC, Pane: 3, Side: "windows", Cwd: `C:\proj\c`},
			{SessionID: sidD, Pane: 4, Side: "windows", Cwd: `C:\proj\d`},
		},
		ponte: map[string]ponteAgent{
			sidA: {ID: "cc-" + sidA, PID: 11},
			sidB: {ID: "cc-" + sidB, PID: 12},
			sidD: {ID: "cc-" + sidD, PID: 14},
		},
		hist:    map[string]int64{sidA: 100, sidB: 100, sidC: 100, sidD: 100},
		files:   map[string]time.Time{},
		live:    []int{1, 2, 3, 4},
		haveRec: true,
		recipe: specsFile{HostID: "100@1", Specs: []paneSpec{
			{PaneID: 1}, {PaneID: 2}, {PaneID: 3}, {PaneID: 4},
		}},
	}
}

func pausaPanes() []pausaPane {
	return []pausaPane{
		{Pane: 1, Phase: "running", Label: "A"},
		{Pane: 2, Phase: "running", Label: "B"},
		{Pane: 3, Phase: "running", Label: "C (Codex)"},
		{Pane: 4, Phase: "ready", Label: "D"},
		{Pane: 5, Phase: "none", Label: "shell"},
	}
}

func agentOf(st pausaState, pane int) pausaAgent {
	for _, a := range st.Agents {
		if a.Pane == pane {
			return a
		}
	}
	return pausaAgent{}
}

func TestPausaStartNotifiesOnlyRunningAgentsOnTheBridge(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	st, err := c.Start(5, pausaPanes())
	if err != nil {
		t.Fatal(err)
	}
	if st.Stage != pausaWaiting || len(st.Agents) != 4 {
		t.Fatalf("etapa %s, %d agentes", st.Stage, len(st.Agents))
	}
	if a := agentOf(st, 1); !a.Notified || a.Status != agTerminando || a.Handoff != `C:\proj\a\HANDOFF-beth-studio-20261202-1430-aaaaaaaa.md` {
		t.Fatalf("A: %+v", a)
	}
	if a := agentOf(st, 2); a.Handoff != "/home/u/b/HANDOFF-beth-studio-20261202-1430-bbbbbbbb.md" || a.Side != "wsl" {
		t.Fatalf("B (WSL): %+v", a)
	}
	if a := agentOf(st, 3); a.Notified || a.Status != agSemPonte {
		t.Fatalf("C fora da ponte: %+v", a)
	}
	if a := agentOf(st, 4); a.Notified || a.Status != agParado {
		t.Fatalf("D pronto não recebe nada: %+v", a)
	}
	if len(f.sent) != 2 {
		t.Fatalf("mensagens: %v", f.sent)
	}
	for _, m := range f.sent {
		if !strings.Contains(m, "a pedido do usuário") || !strings.Contains(m, `ponte_enviar(para="Beth Studio", mensagem="PRONTO `+st.Code+`")`) ||
			!strings.Contains(m, "não apague nem sobrescreva") || strings.Contains(m, "cc-"+sidD) {
			t.Fatalf("pedido: %q", m)
		}
	}
	if _, err := c.Start(5, pausaPanes()); !errors.Is(err, errPausaBusy) {
		t.Fatalf("segundo clique: %v", err)
	}
}

func TestPausaHandoffNameDoesNotOverwrite(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 5, 0, 0, time.Local)
	taken := map[string]bool{`C:\p\HANDOFF-beth-studio-20261202-0905-aaaaaaaa.md`: true, `C:\p\HANDOFF-beth-studio-20261202-0905-aaaaaaaa-2.md`: true}
	got := handoffName(`C:\p\`, "windows", sidA, at, func(_, p string) bool { return taken[p] })
	if got != `C:\p\HANDOFF-beth-studio-20261202-0905-aaaaaaaa-3.md` {
		t.Fatal(got)
	}
	if handoffName("", "windows", sidA, at, nil) != "" {
		t.Fatal("sem pasta: o agente escolhe")
	}
}

func TestPausaReplyProntoAdvancesToConfirm(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	if err := c.Reply("cc-"+sidA, "A", "PRONTO"); !errors.Is(err, errPonteNoStudioAsk) {
		t.Fatalf("sem pausa: %v", err)
	}
	_, _ = c.Start(5, pausaPanes())
	f.hist[sidA], f.hist[sidB] = 200, 300 // gravaram o handoff e responderam
	if err := c.Reply("cc-"+sidA, "A", "pronto, gravei o handoff"); err != nil {
		t.Fatal(err)
	}
	if err := c.Reply("cc-"+sidC, "C", "PRONTO"); err == nil {
		t.Fatal("agente que não foi avisado não entra")
	}
	if err := c.Skip(3); err != nil { // C (sem ponte): continuar sem esse
		t.Fatal(err)
	}
	if st := c.State(); st.Stage != pausaWaiting {
		t.Fatalf("B ainda terminando: %s", st.Stage)
	}
	if err := c.Reply("cc-"+sidB, "B", "PRONTO"); err != nil {
		t.Fatal(err)
	}
	st := c.State()
	if st.Stage != pausaConfirm || st.RecipeCopy == "" || st.blockers() != 0 || len(st.PendingNew) != 1 {
		t.Fatalf("depois de todos prontos: %+v", st)
	}
	for _, l := range f.logs {
		if strings.Contains(l, "gravei") {
			t.Fatal("o texto da resposta não vai para o log")
		}
	}
}

func TestPausaDeadlineMoreAndHandoffFile(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	_, _ = c.Start(5, pausaPanes()[:2])
	f.now = f.now.Add(6 * time.Minute)
	c.Tick()
	if a := agentOf(c.State(), 1); a.Status != agSemResposta {
		t.Fatalf("prazo passou: %+v", a)
	}
	if err := c.More(); err != nil {
		t.Fatal(err)
	}
	if a := agentOf(c.State(), 1); a.Status != agTerminando {
		t.Fatalf("esperar mais: %+v", a)
	}
	// A gravou o handoff e parou (fase pronto na tela), sem responder
	f.files[agentOf(c.State(), 1).Handoff] = f.now
	c.Tick()
	if a := agentOf(c.State(), 1); a.Status != agTerminando {
		t.Fatal("arquivo sem a fase parada ainda não conta")
	}
	c.Phases(map[int]string{1: "ready"})
	c.Tick()
	if a := agentOf(c.State(), 1); a.Status != agProntoArq {
		t.Fatalf("handoff + pronto: %+v", a)
	}
	// resposta tardia de B depois de "continuar sem esse" ainda marca pronto
	_ = c.Skip(2)
	if st := c.State(); st.Stage != pausaConfirm {
		t.Fatalf("todos resolvidos: %s", st.Stage)
	}
	if err := c.Reply("cc-"+sidB, "B", "PRONTO"); err != nil || agentOf(c.State(), 2).Status != agPronto {
		t.Fatalf("resposta tardia: %v %+v", err, agentOf(c.State(), 2))
	}
}

func TestPausaRedBlocksUntilUserDecides(t *testing.T) {
	f := newFakePausa()
	delete(f.hist, sidD)                // "Transcript saving is off": sem .jsonl
	f.recipe.Specs = f.recipe.Specs[:3] // o terminal 4 ficou fora da receita
	c := newPausaCoord(f.deps())
	_, _ = c.Start(5, pausaPanes())
	_ = c.Reply("cc-"+sidA, "A", "PRONTO") // A respondeu mas o .jsonl não mudou
	f.hist[sidB] = 500
	_ = c.Reply("cc-"+sidB, "B", "PRONTO")
	_ = c.Skip(3)
	st := c.State()
	if st.Stage != pausaConfirm {
		t.Fatal(st.Stage)
	}
	if agentOf(st, 1).Hist != histNotGrown || agentOf(st, 4).Hist != histMissing || agentOf(st, 2).Hist != histOK {
		t.Fatalf("conversas: %+v", st.Agents)
	}
	if len(st.RecipeMissing) != 1 || st.RecipeMissing[0] != 4 || st.blockers() != 3 {
		t.Fatalf("vermelhos: %+v %d", st.RecipeMissing, st.blockers())
	}
	if err := c.Restart(); !errors.Is(err, errPausaBlock) || len(f.restarted) != 0 {
		t.Fatalf("reiniciou com vermelho: %v", err)
	}
	_ = c.Accept(1)
	_ = c.Accept(4)
	_ = c.Accept(-1)
	if c.State().blockers() != 0 {
		t.Fatal("decididos")
	}
}

func TestPausaCancelReleasesOnlyNotified(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	_, _ = c.Start(5, pausaPanes())
	f.sent = nil
	if err := c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 2 || !strings.Contains(f.sent[0], "cancelado") {
		t.Fatalf("liberados: %v", f.sent)
	}
	if c.State().Stage != pausaCancelled {
		t.Fatal(c.State().Stage)
	}
	if _, err := c.Start(5, pausaPanes()); err != nil {
		t.Fatalf("depois de cancelar pode começar outra: %v", err)
	}
}

func readyToConfirm(t *testing.T, f *fakePausa, c *pausaCoord) {
	t.Helper()
	_, _ = c.Start(5, pausaPanes())
	f.hist[sidA], f.hist[sidB] = 300, 300
	_ = c.Reply("cc-"+sidA, "A", "PRONTO")
	_ = c.Reply("cc-"+sidB, "B", "PRONTO")
	_ = c.Skip(3)
	if c.State().Stage != pausaConfirm {
		t.Fatal(c.State().Stage)
	}
}

func TestPausaRestartResumeAndContinue(t *testing.T) {
	f := newFakePausa()
	f.hist[sidD] = resumeBigHistory + 1 // D: sessão gigante, fica na faixa
	c := newPausaCoord(f.deps())
	readyToConfirm(t, f, c)
	if err := c.Restart(); err != nil {
		t.Fatal(err)
	}
	if len(f.restarted) != 1 || len(f.restarted[0].Specs) != 4 {
		t.Fatalf("reinício com a receita copiada: %+v", f.restarted)
	}
	if st := c.State(); st.Stage != pausaResuming || st.HostAfter != "200@2" || len(st.Applied) != 1 {
		t.Fatalf("depois do reinício: %+v", st)
	}
	if c.Restart() == nil {
		t.Fatal("dois cliques: o segundo reinício é recusado")
	}
	offers := []resumeOffer{
		{PaneID: 11, OldPane: 1, SessionID: sidA},
		{PaneID: 12, OldPane: 2, SessionID: sidB},
		{PaneID: 13, OldPane: 3, SessionID: sidC},
		{PaneID: 14, OldPane: 4, SessionID: sidD},
		{PaneID: 15, OldPane: 9, SessionID: "eeeeeeee-1111", Ended: true}, // fora da pausa
	}
	if !c.resumingNow() || !c.TakeOffers(offers) {
		t.Fatal("a pausa assume as ofertas")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.resumed)
		f.mu.Unlock()
		if n == 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.mu.Lock()
	if len(f.resumed) != 3 || len(f.offers) != 2 {
		t.Fatalf("retomados %v, na faixa %+v", f.resumed, f.offers)
	}
	f.sent = nil
	f.mu.Unlock()
	// o servidor antigo (mesmo pid) ainda na ponte: não recebe o "continue"
	c.Tick()
	if len(f.sent) != 0 {
		t.Fatalf("continue para o servidor órfão: %v", f.sent)
	}
	f.mu.Lock()
	f.ponte[sidA] = ponteAgent{ID: "cc-" + sidA, PID: 21}
	f.mu.Unlock()
	c.Tick()
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "reiniciamos") || !strings.Contains(f.sent[0], "HANDOFF-beth-studio") {
		t.Fatalf("continue: %v", f.sent)
	}
	if c.State().Stage != pausaResuming {
		t.Fatal("B ainda não voltou")
	}
	f.now = f.now.Add(11 * time.Minute)
	c.Tick()
	st := c.State()
	if st.Stage != pausaDone || agentOf(st, 2).Continue != "nao_voltou" || agentOf(st, 1).Continue != "enviado" || agentOf(st, 4).Continue != "" {
		t.Fatalf("fim: %+v", st)
	}
	if err := c.Close(); err != nil || f.archived != 1 || c.State().Stage != pausaNone {
		t.Fatalf("fechar: %v", err)
	}
}

func TestPausaRestartFailureGoesBackToConfirm(t *testing.T) {
	f := newFakePausa()
	f.restartE = errors.New("o host não saiu em 15 s")
	c := newPausaCoord(f.deps())
	readyToConfirm(t, f, c)
	if err := c.Restart(); err == nil {
		t.Fatal("deveria falhar")
	}
	if st := c.State(); st.Stage != pausaConfirm || !strings.Contains(st.Error, "15 s") {
		t.Fatalf("%+v", st)
	}
}

func TestPausaSurvivesStudioRestart(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	_, _ = c.Start(5, pausaPanes())
	// Studio reaberto na espera: continua esperando, com o mesmo prazo
	c2 := newPausaCoord(f.deps())
	if st := c2.State(); st.Stage != pausaWaiting || st.Deadline != c.State().Deadline || len(st.Agents) != 4 {
		t.Fatalf("reaberto: %+v", st)
	}
	f.hist[sidA], f.hist[sidB] = 300, 300
	_ = c2.Reply("cc-"+sidA, "A", "PRONTO")
	_ = c2.Reply("cc-"+sidB, "B", "PRONTO")
	_ = c2.Skip(3)
	// reaberto no meio do reinício, host ainda o mesmo: volta à confirmação
	c2.mu.Lock()
	c2.st.Stage = pausaRestarting
	c2.persistLocked()
	c2.mu.Unlock()
	if st := newPausaCoord(f.deps()).State(); st.Stage != pausaConfirm {
		t.Fatalf("host igual: %s", st.Stage)
	}
	// host já mudou: vai para a retomada
	f.host = "300@3"
	if st := newPausaCoord(f.deps()).State(); st.Stage != pausaResuming || agentOf(st, 1).Continue != "esperando" {
		t.Fatalf("host novo: %+v", st)
	}
}

func TestPausaHostFellWhileWaiting(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	_, _ = c.Start(5, pausaPanes())
	f.host = "999@9" // caiu e o supervisor subiu outro
	if !c.resumingNow() {
		t.Fatal("a restauração de sempre entrega as ofertas à pausa")
	}
	st := c.State()
	if !st.HostFell || st.Stage != pausaResuming {
		t.Fatalf("%+v", st)
	}
}

func TestPausaSendFailureMeansNoBridge(t *testing.T) {
	f := newFakePausa()
	f.sendErr = map[string]bool{"cc-" + sidA: true}
	c := newPausaCoord(f.deps())
	st, _ := c.Start(5, pausaPanes())
	if a := agentOf(st, 1); a.Status != agSemPonte || a.Notified {
		t.Fatalf("%+v", a)
	}
}

// --- ponte: o Studio como remetente e destino ------------------------------

func TestPonteStudioSenderAndInbox(t *testing.T) {
	h := newPonteHub()
	a, err := h.join(ponteJoin{ID: "cc-" + sidA, Name: "MOBI", Side: "windows", PID: 1, Session: sidA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.send(a.ID, "Beth Studio", "PRONTO"); !errors.Is(err, errPonteNoStudioAsk) {
		t.Fatalf("sem pausa: %v", err)
	}
	var got []string
	h.setStudioInbox(func(id, name, text string) error {
		got = append(got, id+"|"+name+"|"+text)
		return nil
	})
	for _, to := range []string{"Beth Studio", "beth-studio", "@studio"} {
		if _, err := h.send(a.ID, to, "PRONTO"); err != nil {
			t.Fatal(to, err)
		}
	}
	if len(got) != 3 || got[0] != "cc-"+sidA+"|MOBI|PRONTO" {
		t.Fatalf("inbox: %v", got)
	}
	m, err := h.sendFromStudio("cc-"+sidA, "vamos reiniciar")
	if err != nil {
		t.Fatal(err)
	}
	if m.From != ponteStudioName || m.FromSide != ponteStudioSide {
		t.Fatalf("remetente: %+v", m)
	}
	if reg, n := h.unread("cc-" + sidA); !reg || n != 1 {
		t.Fatal("a mensagem do Studio conta como não lida (o hook acorda a sessão)")
	}
	txt := ponteFormat(m)
	if !strings.Contains(txt, "Beth Studio (o programa), enviada a pedido do usuário") || strings.Contains(txt, "outro agente") {
		t.Fatalf("moldura: %q", txt)
	}
	if ag, ok := h.findSession(sidA); !ok || ag.ID != "cc-"+sidA {
		t.Fatal("findSession")
	}
	if _, err := h.sendFromStudio("cc-"+sidB, "x"); err == nil {
		t.Fatal("agente fora da ponte")
	}
}

// --- seguros do reinício -----------------------------------------------------

func TestSupervisorHeldDoesNotStartHost(t *testing.T) {
	ctl := &fakeHostCtl{}
	s, _, _ := newTestSupervisor(t, ctl)
	s.Hold(true)
	s.Tick()
	if ctl.starts != 0 {
		t.Fatal("segurado, o supervisor não sobe o host")
	}
	s.Hold(false)
	s.Tick()
	if ctl.starts != 1 {
		t.Fatalf("solto, sobe: %d", ctl.starts)
	}
}

func TestCoordinatorHeldIgnoresShrinkingList(t *testing.T) {
	h := newCoordHarness()
	c := newTestCoordinator(h)
	c.hold(true)
	c.onList([]byte(listTwo))
	c.onList([]byte(listEmpty))
	c.waitIdle()
	if len(h.saved) != 0 || len(h.started) != 0 {
		t.Fatalf("segurado: gravou %d, restaurou %d", len(h.saved), len(h.started))
	}
	c.hold(false)
	h.setFile("100@1", 1, paneSpec{PaneID: 1, ShellID: "cmd", Kind: "cmd"})
	c.onList([]byte(listEmpty))
	c.waitIdle()
	if len(h.started) != 1 {
		t.Fatal("solto, o host novo e vazio é restaurado")
	}
}

func TestPausaStaleProntoFromEarlierPausaIgnored(t *testing.T) {
	f := newFakePausa()
	c := newPausaCoord(f.deps())
	st, _ := c.Start(5, pausaPanes())
	if len(st.Code) != 4 {
		t.Fatalf("número da pausa: %q", st.Code)
	}
	other := "0000"
	if st.Code == other {
		other = "1111"
	}
	if err := c.Reply("cc-"+sidA, "A", "PRONTO "+other); err == nil || agentOf(c.State(), 1).Status != agTerminando {
		t.Fatal("PRONTO de outra pausa não conta")
	}
	if err := c.Reply("cc-"+sidA, "A", "PRONTO "+st.Code); err != nil || agentOf(c.State(), 1).Status != agPronto {
		t.Fatal("PRONTO com o número certo conta")
	}
	if r, _ := replyReady("pronto", st.Code); !r {
		t.Fatal("sem número também vale")
	}
	if r, _ := replyReady("ainda não", st.Code); r {
		t.Fatal("sem PRONTO não vale")
	}
}
