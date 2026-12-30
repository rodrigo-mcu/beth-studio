package main

// agent_groups_open.go — "Abrir grupo": reabre os agentes fechados, cada um na pasta dele e
// na MESMA conversa. Só acontece por clique; nada fica gravado para continuar depois.
//
// A mesma conversa nunca abre duas vezes:
//   - um agente com pedido em andamento não entra de novo (dois cliques, duas janelas);
//   - enquanto o grupo abre terminais, a restauração geral espera, e vice-versa
//     (restoreCoordinator.beginGroup);
//   - a sessão é reservada antes de conferir os processos e de abrir o terminal, e todo
//     caminho que digita `claude --resume` passa pela mesma reserva (resume_claims.go);
//   - se a restauração já deu um terminal a esta conversa (faixa "Retomar"), usa esse;
//   - na dúvida (processos ilegíveis, Claude de conversa desconhecida na mesma pasta), não abre.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	gjWaiting = "na_fila"
	gjOpening = "abrindo"
	gjDone    = "retomada"
	gjFailed  = "falhou"
)

type groupJob struct {
	group, member, sid string
	force              bool
	state, note        string // note: o que está fazendo, ou por que falhou
	canForce           bool   // falhou só pelo tamanho do histórico: "Abrir mesmo assim"
	pane               int
	at                 time.Time
}

func (j *groupJob) busy() bool { return j.state == gjWaiting || j.state == gjOpening }

type groupOpenDeps struct {
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration)
	host  func() string
	begin func(host string) bool // toma a vez da restauração
	end   func()
	// place: a conversa já está aberta, na fila ou hibernada? ("" = não)
	place func(m groupMember) (state string, pane int)
	// live: os Claudes vivos agora; nil = este sistema não sabe dizer
	live func() ([]sessClaude, error)
	// known: a conversa aberta num terminal, pelo registro ("" = não se sabe)
	known     func(pane int) string
	ensureWSL func(ctx context.Context, distro string) error
	history   func(m groupMember) (size int64, profile string, ok bool)
	dirOK     func(path string) bool // pasta do Windows ou do Mac
	// takeOffer tira da faixa a oferta desta conversa: o terminal que a restauração recriou
	takeOffer func(sid string) (resumeOffer, bool)
	spawn     func(ctx context.Context, specs []paneSpec, note func(string)) restoreResult
	paneLive  func(pane int) bool
	placed    func(j *groupJob, m groupMember, host string, pane int, fresh bool)
	enqueue   func(host string, o resumeOffer, wait time.Duration) bool
	itemState func(pane int, sid string) string
	claims    *resumeClaims
	logf      func(format string, args ...any)

	turnWait  time.Duration // quanto espera a restauração
	typeWait  time.Duration // quanto espera a fila digitar
	batch     int
	gap       time.Duration
	shellWait time.Duration // o shell novo sobe antes de se digitar nele
}

type groupOpener struct {
	d      groupOpenDeps
	store  *groupStore
	ctx    context.Context
	mu     sync.Mutex
	jobs   map[string]*groupJob // pelo id do membro: o pedido mais recente
	queue  []*groupJob
	active bool
	wg     sync.WaitGroup
}

func newGroupOpener(ctx context.Context, store *groupStore, d groupOpenDeps) *groupOpener {
	return &groupOpener{ctx: ctx, store: store, d: d, jobs: map[string]*groupJob{}}
}

// Open põe na fila os agentes fechados do grupo (members vazio = todos) e diz quantos.
func (o *groupOpener) Open(group string, members []string, force bool) (int, error) {
	data := o.store.Snapshot()
	g := data.group(group)
	if g == nil {
		return 0, errGroupGone
	}
	want := map[string]bool{}
	for _, id := range members {
		if g.member(id) == nil {
			return 0, errMemberGone
		}
		want[id] = true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	pending := map[string]bool{}
	for _, j := range o.jobs {
		if j.busy() {
			pending[j.sid], pending[j.member] = true, true
		}
	}
	n := 0
	for _, m := range g.Members {
		if (len(want) > 0 && !want[m.ID]) || pending[m.ID] || pending[m.Session] {
			continue
		}
		if st, _ := o.d.place(m); st != "" {
			continue
		}
		j := &groupJob{group: group, member: m.ID, sid: m.Session, force: force && want[m.ID], state: gjWaiting, note: "Na fila…", pane: -1, at: o.d.now()}
		o.jobs[m.ID] = j
		o.queue = append(o.queue, j)
		n++
	}
	if n > 0 && !o.active {
		o.active = true
		o.wg.Add(1)
		go o.run()
	}
	return n, nil
}

// Job: cópia do pedido mais recente do membro.
func (o *groupOpener) Job(member string) (groupJob, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if j := o.jobs[member]; j != nil {
		return *j, true
	}
	return groupJob{}, false
}

func (o *groupOpener) set(j *groupJob, state, note string) {
	o.mu.Lock()
	j.state, j.note, j.at = state, note, o.d.now()
	o.mu.Unlock()
}

func (o *groupOpener) fail(j *groupJob, why string) {
	o.set(j, gjFailed, why)
	o.d.logf("GRUPO agente nao aberto sessao=%s motivo=%s", shortID(j.sid), oneLine(why))
}

func (o *groupOpener) run() {
	defer o.wg.Done()
	for first := true; ; first = false {
		o.mu.Lock()
		n := min(o.d.batch, len(o.queue))
		batch := append([]*groupJob(nil), o.queue[:n]...)
		o.queue = o.queue[n:]
		if n == 0 {
			o.active = false
			o.mu.Unlock()
			return
		}
		o.mu.Unlock()
		if !first {
			o.d.sleep(o.ctx, o.d.gap)
		}
		o.openBatch(batch)
	}
}

// groupWork: um agente do lote em andamento.
type groupWork struct {
	j        *groupJob
	m        groupMember
	profile  string
	pane     int
	fresh    bool // terminal novo (falta o shell subir)
	reserved bool
}

func (o *groupOpener) openBatch(jobs []*groupJob) {
	ctx := o.ctx
	host, ok := o.takeTurn(ctx, jobs)
	if !ok {
		for _, j := range jobs {
			o.fail(j, "A restauração dos terminais ainda não terminou. Tente de novo depois dela.")
		}
		return
	}
	works := o.place(ctx, host, jobs)
	o.d.end() // os terminais já existem: a restauração geral pode seguir
	defer func() {
		for _, w := range works {
			o.d.claims.Release(w.m.Session) // o que foi digitado continua valendo
		}
	}()
	var typed []*groupWork
	for _, w := range works {
		offer := resumeOffer{PaneID: w.pane, OldPane: w.m.Pane, Title: w.m.Name, Cwd: w.m.Cwd, Agent: "claude", SessionID: w.m.Session,
			SessionCwd: w.m.Cwd, Kind: w.m.Kind, Profile: w.profile}
		wait := time.Duration(0)
		if w.fresh {
			wait = o.d.shellWait
		}
		o.set(w.j, gjOpening, "Retomando a conversa…")
		if !o.d.enqueue(host, offer, wait) {
			o.fail(w.j, "Esta conversa já está sendo retomada.")
			continue
		}
		typed = append(typed, w)
	}
	deadline := o.d.now().Add(o.d.typeWait)
	for len(typed) > 0 {
		var left []*groupWork
		for _, w := range typed {
			switch st := o.d.itemState(w.pane, w.m.Session); st {
			case rqQueued, rqTyping:
				if o.d.now().After(deadline) || ctx.Err() != nil {
					o.fail(w.j, "A retomada não saiu da fila a tempo.")
					continue
				}
				left = append(left, w)
			case rqDone:
				o.set(w.j, gjDone, "")
			default:
				o.fail(w.j, groupQueueReason(st))
			}
		}
		if typed = left; len(typed) > 0 {
			o.d.sleep(ctx, 500*time.Millisecond)
		}
	}
}

func groupQueueReason(st string) string {
	switch st {
	case rqAlive:
		return "Esta conversa já está aberta ou sendo retomada em outro terminal."
	case rqBusy:
		return "O terminal já tem um agente rodando."
	case rqGone:
		return "O terminal fechou antes de a conversa ser retomada."
	case rqFailed:
		return "Não consegui digitar o comando no terminal."
	}
	return "O host dos terminais reiniciou no meio. Abra o grupo de novo."
}

// takeTurn espera a restauração geral decidir e terminar.
func (o *groupOpener) takeTurn(ctx context.Context, jobs []*groupJob) (string, bool) {
	deadline := o.d.now().Add(o.d.turnWait)
	for {
		if host := o.d.host(); host != "" && o.d.begin(host) {
			return host, true
		}
		if ctx.Err() != nil || !o.d.now().Before(deadline) {
			return "", false
		}
		for _, j := range jobs {
			o.set(j, gjWaiting, "Esperando a restauração dos terminais terminar…")
		}
		o.d.sleep(ctx, time.Second)
	}
}

// place dá um terminal a cada agente do lote; o que não pode abrir fica com o motivo.
// Quem volta na lista tem a sessão reservada para o terminal dele.
func (o *groupOpener) place(ctx context.Context, host string, jobs []*groupJob) []*groupWork {
	var works []*groupWork
	drop := func(w *groupWork, why string) {
		if w.reserved {
			o.d.claims.Release(w.m.Session)
		}
		o.fail(w.j, why)
	}
	for _, j := range jobs {
		m, ok := o.store.Member(j.group, j.member)
		if !ok {
			o.fail(j, "O agente saiu do grupo.")
			continue
		}
		o.mu.Lock()
		j.sid = m.Session // a conversa pode ter trocado enquanto esperava
		o.mu.Unlock()
		o.set(j, gjOpening, "Conferindo a conversa…")
		if st, pane := o.d.place(m); st != "" { // abriu enquanto esperava a vez
			o.mu.Lock()
			j.pane = pane
			o.mu.Unlock()
			o.set(j, gjDone, "")
			continue
		}
		if !o.d.claims.Reserve(m.Session) {
			o.fail(j, groupQueueReason(rqAlive))
			continue
		}
		works = append(works, &groupWork{j: j, m: m, pane: -1, reserved: true})
	}
	// cada filtro devolve o motivo ("" = segue)
	keep := func(f func(w *groupWork) string) {
		var left []*groupWork
		for _, w := range works {
			if why := f(w); why != "" {
				drop(w, why)
			} else {
				left = append(left, w)
			}
		}
		works = left
	}

	ensured := map[string]string{}
	keep(func(w *groupWork) string {
		if w.m.Kind != "wsl" {
			return ""
		}
		why, seen := ensured[w.m.Distro]
		if !seen {
			o.set(w.j, gjOpening, "Ligando o WSL…")
			if err := o.d.ensureWSL(ctx, w.m.Distro); err != nil {
				why = "O WSL não respondeu: " + oneLine(err.Error())
			}
			ensured[w.m.Distro] = why
		}
		return why
	})
	if len(works) == 0 {
		return nil
	}

	// com as sessões reservadas ninguém mais as abre: esta leitura vale até o fim
	live, err := o.liveNow(ctx)
	keep(func(w *groupWork) string {
		if err != nil {
			return "Não consegui conferir se a conversa já está aberta. Tente de novo."
		}
		return o.aliveReason(live, w.m)
	})
	keep(func(w *groupWork) string {
		size, profile, ok := o.d.history(w.m)
		if !ok {
			return "A conversa não foi encontrada. Ela pode ter sido apagada, ou fechada antes da primeira mensagem."
		}
		if size > resumeBigHistory && !w.j.force {
			o.mu.Lock()
			w.j.canForce = true
			o.mu.Unlock()
			return fmt.Sprintf("A conversa é muito grande (%d MB) e pode usar muita memória ao abrir.", size>>20)
		}
		w.profile = profile
		if w.m.Kind != "wsl" && !o.d.dirOK(w.m.Cwd) {
			return "A pasta não existe mais: " + w.m.Cwd
		}
		return ""
	})

	var specs []paneSpec
	bySpec := map[int]*groupWork{}
	for i, w := range works {
		if of, ok := o.d.takeOffer(w.m.Session); ok && of.Reason != rqUnsure && o.d.paneLive(of.PaneID) {
			w.pane = of.PaneID
			continue
		}
		id := -(i + 2) // número só deste pedido
		bySpec[id] = w
		w.fresh = true
		o.set(w.j, gjOpening, "Abrindo o terminal…")
		specs = append(specs, paneSpec{PaneID: id, ShellID: w.m.ShellID, Kind: w.m.Kind, Distro: w.m.Distro, Cwd: w.m.Cwd, Title: w.m.Name, Order: i})
	}
	if len(specs) > 0 {
		res := o.d.spawn(ctx, specs, func(s string) {
			for _, w := range bySpec {
				o.set(w.j, gjOpening, s)
			}
		})
		why := map[int]string{}
		for _, f := range res.Failed {
			why[f.PaneID] = "O terminal não abriu: " + oneLine(f.Reason)
		}
		for _, p := range res.Pending {
			why[p.PaneID] = "A pasta não existe no WSL: " + p.Cwd
			if p.WSLDown {
				why[p.PaneID] = "O WSL não respondeu."
			}
		}
		for id, w := range bySpec {
			if pane, ok := res.Map[id]; ok {
				w.pane = pane
			} else if why[id] == "" {
				why[id] = "O terminal não abriu."
			}
		}
		keep(func(w *groupWork) string {
			if w.pane >= 0 {
				return ""
			}
			for id, x := range bySpec {
				if x == w {
					return why[id]
				}
			}
			return "O terminal não abriu."
		})
		// a fila só digita em terminal que já está na lista do host
		for i := 0; i < 40; i++ {
			all := true
			for _, w := range works {
				all = all && o.d.paneLive(w.pane)
			}
			if all || ctx.Err() != nil {
				break
			}
			o.d.sleep(ctx, 200*time.Millisecond)
		}
	}
	keep(func(w *groupWork) string {
		if o.d.host() != host {
			return groupQueueReason(rqHostGone)
		}
		return ""
	})
	for _, w := range works {
		o.d.claims.Assign(w.m.Session, w.pane)
		o.mu.Lock()
		w.j.pane = w.pane
		o.mu.Unlock()
		o.d.placed(w.j, w.m, host, w.pane, w.fresh)
	}
	return works
}

func (o *groupOpener) liveNow(ctx context.Context) (live []sessClaude, err error) {
	if o.d.live == nil {
		return nil, nil
	}
	for i := 0; i < 3; i++ {
		if i > 0 {
			o.d.sleep(ctx, 2*time.Second)
		}
		if live, err = o.d.live(); err == nil {
			return live, nil
		}
	}
	o.d.logf("GRUPO leitura dos processos falhou: %s", oneLine(err.Error()))
	return nil, err
}

// aliveReason: algum Claude vivo está (ou pode estar) nesta conversa?
func (o *groupOpener) aliveReason(live []sessClaude, m groupMember) string {
	for _, c := range live {
		sid := c.session
		if sid == "" && c.hasPane {
			sid = o.d.known(c.pane)
		}
		if sid == m.Session || strings.Contains(c.cmd, m.Session) {
			return "Esta conversa já está aberta em outro lugar deste PC."
		}
		if sid == "" && sameCwd(c.cwd, m.Cwd) {
			return "Há um Claude aberto nesta pasta e não dá para saber qual é a conversa dele. Feche-o e tente de novo."
		}
	}
	return ""
}

// --- a restauração geral -----------------------------------------------------

// groupSessionTaken: esta conversa é de um grupo e já está aberta, sendo retomada ou
// hibernada? Fora de grupo a resposta é sempre não, e nada é lido.
func (h *hub) groupSessionTaken(sid string) bool {
	ref, ok := groupOfSession(sid)
	if !ok || !ref.Current {
		return false
	}
	m, ok := agentGroups.Load().Member(ref.GroupID, ref.MemberID)
	if !ok {
		return false
	}
	st, _ := h.groupPlace(m)
	return st != ""
}

// dropGroupSpecs tira da receita os terminais cuja conversa o grupo já abriu em outro.
func (h *hub) dropGroupSpecs(specs []paneSpec) []paneSpec {
	out := specs[:0:0]
	for _, s := range specs {
		if s.Resume != nil && !s.Resume.Ended && h.groupSessionTaken(s.Resume.SessionID) {
			lifeLog(fmt.Sprintf("restauração: terminal #%d não recriado; a conversa dele já foi aberta pelo grupo", s.PaneID))
			continue
		}
		out = append(out, s)
	}
	return out
}

// dropGroupOffers: idem, para as retomadas.
func (h *hub) dropGroupOffers(offers []resumeOffer) []resumeOffer {
	out := offers[:0:0]
	for _, o := range offers {
		if !h.groupSessionTaken(o.SessionID) {
			out = append(out, o)
		}
	}
	return out
}

// --- no Studio ---------------------------------------------------------------

const (
	gpOpen       = "aberto"
	gpResuming   = "retomando"
	gpHibernated = "hibernado"
)

func (h *hub) liveSet() map[int]bool {
	m := map[int]bool{}
	for _, p := range h.livePaneIDs() {
		m[p] = true
	}
	return m
}

// groupPlace: onde a conversa está agora, pelo que o Studio já sabe (sem ler processos).
func (h *hub) groupPlace(m groupMember) (string, int) {
	host := settings.hostID()
	if r, ok := openIn(agentRecordsFor(agentSessionsDir(), host), h.liveSet(), m.Session); ok {
		return gpOpen, r.Pane
	}
	if h.hib != nil && m.Host == host && m.Pane >= 0 {
		if st, _, ok := h.hib.EntryOf(m.Pane, m.Session); ok && (st == hibStExiting || st == hibStHibernated || st == hibStWaking) && settings.liveHas([]int{m.Pane}) {
			return gpHibernated, m.Pane
		}
	}
	if h.resumeQ != nil {
		if pane, ok := h.resumeQ.PendingSession(m.Session); ok && h.resumeQ.State().Host == host {
			return gpResuming, pane
		}
	}
	if pane, _, ok := h.claims.Active(m.Session); ok {
		return gpResuming, pane
	}
	return "", -1
}

// groupEnv: abre os terminais do grupo sem mexer na faixa da restauração. O init do WSL, se
// for preciso, usa a faixa de sempre (é lá que se responde a ele).
type groupEnv struct {
	*hubRestoreEnv
	note    func(string)
	usedBar bool
}

func (e *groupEnv) Progress(p restoreProgress) {
	if p.Message != "" {
		e.note(p.Message)
	}
}

func (e *groupEnv) RunInit(ctx context.Context, distro string, cfg WSLInitCfg, home *paneSpec) initOutcome {
	e.usedBar = true
	return e.hubRestoreEnv.RunInit(ctx, distro, cfg, home)
}

func (e *groupEnv) AskWSLDown(context.Context, string, time.Duration) (bool, error) {
	return false, nil // o motivo aparece no agente; "Abrir grupo" tenta de novo
}

// newHubGroups liga os grupos ao Studio de verdade.
func newHubGroups(ctx context.Context, h *hub) *groupOpener {
	logf := func(format string, args ...any) { eventsLog.note("studio", format, args...) }
	store := openGroupStore(filepath.Join(dataDir(), agentGroupsFile), logf)
	if store.bad != nil {
		logf("GRUPO nao li os grupos gravados (%s): a ponte fica sem separacao por grupo, e a retomada automatica vale para todos", oneLine(store.bad.Error()))
	}
	store.changed = ponte.groupsChanged
	agentGroups.Store(store)
	d := groupOpenDeps{
		now: time.Now,
		sleep: func(ctx context.Context, d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
			case <-t.C:
			}
		},
		host: settings.hostID,
		begin: func(host string) bool {
			if h.pausa != nil && h.pausa.activeNow() {
				return false
			}
			return h.restore.beginGroup(host)
		},
		end:   func() { h.restore.endGroup() },
		place: h.groupPlace,
		live:  sessLiveClaudes,
		known: func(pane int) string {
			r, _ := chatRecordFor(agentRecordsFor(agentSessionsDir(), settings.hostID()), pane)
			return r.SessionID
		},
		ensureWSL: func(ctx context.Context, distro string) error {
			if h.wslGate == nil {
				return errors.New("sem WSL neste PC")
			}
			return h.wslGate.Ensure(ctx, distro)
		},
		history: groupHistory,
		dirOK: func(p string) bool {
			st, err := os.Stat(p)
			return err == nil && st.IsDir()
		},
		takeOffer: h.takeSessionOffer,
		spawn: func(ctx context.Context, specs []paneSpec, note func(string)) restoreResult {
			env := &groupEnv{hubRestoreEnv: &hubRestoreEnv{h: h}, note: note}
			res := runRestore(ctx, specs, env, h.wslGate, len(specs))
			for _, p := range res.InitPanes {
				_, _ = settings.setPaneNames([]int{p.Pane}, p.Name)
			}
			if env.usedBar {
				h.setRestore(map[string]any{"stage": "finished", "total": 0, "done": 0, "warnings": res.Warnings, "pending": h.restore.holds.list()})
			}
			return res
		},
		paneLive: func(pane int) bool { return settings.liveHas([]int{pane}) },
		placed: func(j *groupJob, m groupMember, host string, pane int, fresh bool) {
			if fresh && !h.takeGroupPending(m.Session, pane) {
				groupIdentity(m, host, pane)
			}
			if err := store.Placed(j.group, j.member, m.Session, host, pane, time.Now()); err != nil {
				logf("GRUPO nao gravei o terminal do agente: %s", oneLine(err.Error()))
			}
		},
		enqueue: func(host string, o resumeOffer, wait time.Duration) bool {
			return h.resumeQ.Add("grupo", host, o, wait)
		},
		itemState: h.resumeQ.ItemState,
		claims:    h.claims,
		logf:      logf,
		turnWait:  10 * time.Minute, typeWait: 10 * time.Minute,
		batch: 3, gap: 8 * time.Second, shellWait: 3 * time.Second,
	}
	go h.runGroupFollow(ctx, store)
	return newGroupOpener(ctx, store, d)
}

// groupIdentity: o terminal novo recebe o nome, a aparência e o lugar na aba do antigo.
func groupIdentity(m groupMember, host string, pane int) {
	sameLive := m.Host == host && settings.liveHas([]int{m.Pane})
	if m.Pane >= 0 && m.Host != "" && !sameLive { // o antigo ainda aberto fica com o que é dele
		settings.carryIdentity(m.Host, host, map[int]int{m.Pane: pane}, map[int]string{m.Pane: m.Name}, false)
	}
	if n := settings.paneNamesCopy()[fmt.Sprint(pane)]; (n == nil || n.Name == "") && m.Name != "" {
		_, _ = settings.setPaneNames([]int{pane}, m.Name)
	}
}

// groupHistory procura a conversa só no lado do agente: procurar em toda distro ligaria as
// que estão paradas.
func groupHistory(m groupMember) (int64, string, bool) {
	home, distros := windowsHomeDir(), []string(nil)
	if m.Kind == "wsl" {
		home, distros = "", []string{m.Distro}
	}
	p := findSessionFile(globFiles, home, distros, m.Profile, m.Session)
	if p == "" {
		return 0, "", false
	}
	st, err := os.Stat(p)
	if err != nil {
		return 0, "", false
	}
	return st.Size(), claudeProfileOf(p), true
}

// takeSessionOffer: o terminal que a restauração recriou para esta conversa, da faixa ou do
// que ficou guardado para o grupo. Se a pessoa já o usou, não serve.
func (h *hub) takeSessionOffer(sid string) (resumeOffer, bool) {
	o, ok := h.takeBandOffer(sid)
	if h.resumeQ != nil {
		if w, used, has := h.resumeQ.TakeWaiting(sid); used {
			return resumeOffer{}, false
		} else if has && !ok {
			return w, true
		}
	}
	return o, ok
}

// takeBandOffer tira da faixa a oferta desta conversa.
func (h *hub) takeBandOffer(sid string) (resumeOffer, bool) {
	h.mu.Lock()
	pane, found := 0, false
	for _, o := range h.resumeList {
		if o.SessionID == sid {
			pane, found = o.PaneID, true
		}
	}
	h.mu.Unlock()
	if !found {
		return resumeOffer{}, false
	}
	for _, o := range h.takeResumeOffers([]int{pane}, false, false, false) {
		if o.SessionID == sid {
			return o, true
		}
	}
	return resumeOffer{}, false
}

const groupFollowEvery = 5 * time.Second

func (h *hub) runGroupFollow(ctx context.Context, store *groupStore) {
	t := time.NewTicker(groupFollowEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if store.Any() {
				h.groupFollow(store)
			}
		}
	}
}

func (h *hub) groupFollow(store *groupStore) {
	host := settings.hostID()
	if host == "" {
		return
	}
	dir := agentSessionsDir()
	names := settings.paneNamesCopy()
	agents, seen := h.paneAgentsNow()
	_, err := store.Follow(groupFollowIn{
		Host: host,
		Recs: agentRecordsFor(dir, host),
		Live: h.liveSet(),
		Old: func(host string, pane int) (agentRecord, bool) {
			return readAgentRecord(agentRecordFile(dir, host, pane))
		},
		Name:  func(pane int, sid string) string { return groupAgentName(names, host, pane, sid) },
		Given: func(pane int, sid string) string { return groupNameGiven(names, host, pane, sid) },
		Place: h.groupPlaceOf(host),
		Held:  h.groupHeldBy,
		Agent: func(pane int) (string, time.Time) { return agents[pane], seen },
	})
	if err != nil {
		store.logf("GRUPO nao gravei a conversa nova: %s", oneLine(err.Error()))
	}
}

// groupAgentName: o nome do terminal, senão o da conversa.
func groupAgentName(names map[string]*PaneName, host string, pane int, sid string) string {
	if n := groupPaneName(names, host, pane); n != "" {
		return n
	}
	return sessionNames.Name(sid)
}

// groupPaneName: o nome do terminal. O número se repete a cada host, e o nome de um terminal do
// host anterior fica guardado por dias: só vale o deste.
func groupPaneName(names map[string]*PaneName, host string, pane int) string {
	if n := names[fmt.Sprint(pane)]; n != nil && n.HostID == host && strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return ""
}
