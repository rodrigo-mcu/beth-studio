package main

// agent_resume_queue.go — as retomadas pendentes ("claude --resume" a digitar
// nos terminais recriados) e a faixa "Retomar" ficam num arquivo durável
// (<dados>\retomadas.json), para um Studio reaberto continuar de onde parou.
//
// Em 2026-12-03 a pausa combinada retomava 34 sessões em lotes; o Studio foi
// reiniciado pela bandeja depois de 21 e o novo Studio não retomou mais
// nenhuma: a fila só existia na memória do Studio antigo. Agora:
//   - a fila (terminal novo, terminal antigo, sessão) é gravada antes de começar
//     e a cada item; cada item passa por "digitando" antes de o comando ir ao
//     terminal;
//   - o Studio reaberto, no mesmo host, continua os que estão na fila; um item
//     que estava "digitando" (não se sabe se o Enter foi) não é digitado de novo:
//     vai para a faixa com o motivo;
//   - antes de digitar, confere: o terminal ainda existe, a sessão não está viva
//     em outro terminal (registro do hook) e o terminal não tem um agente
//     rodando (registro do hook ou leitura dos processos feita depois do início
//     da fila). Nesses casos não digita nada;
//   - host diferente do da fila: os terminais da fila já não existem; descarta.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Situação de cada item da fila.
const (
	rqQueued   = "fila"
	rqTyping   = "digitando"
	rqDone     = "retomada"
	rqFailed   = "falhou"
	rqAlive    = "ja_viva"          // a sessão já roda em algum terminal
	rqBusy     = "terminal_ocupado" // o terminal já tem um agente
	rqGone     = "terminal_sumiu"
	rqUnsure   = "incerta" // o Studio fechou no meio da digitação
	rqHostGone = "host_mudou"
)

type resumeQueueItem struct {
	resumeOffer
	State string `json:"state"`
	At    int64  `json:"at,omitempty"`
	// After: não digitar antes disto (o shell do terminal novo ainda está subindo)
	After int64 `json:"after,omitempty"`
	// From: a origem deste item (resumeQueueState.Source é a da última entrega); só o que
	// veio sozinho (rqAuto) espera "Abrir grupo"
	From string `json:"from,omitempty"`
}

func (it resumeQueueItem) pending() bool { return it.State == rqQueued || it.State == rqTyping }

type resumeQueueState struct {
	Host      string `json:"host"`
	Source    string `json:"source"` // pausa | restauracao | restauracao_pedida | grupo
	CreatedAt int64  `json:"created_at"`
	BatchSize int    `json:"batch_size,omitempty"` // 0 = todos de uma vez
	GapMs     int64  `json:"gap_ms,omitempty"`
	NextAt    int64  `json:"next_at,omitempty"`
	// Items: o que o Studio digita sozinho; Offers: a faixa (o que ficou para a pessoa)
	Items  []resumeQueueItem `json:"items"`
	Offers []resumeOffer     `json:"offers"`
	// Waiting: terminais recriados de membros de grupo, para "Abrir grupo" (agent_groups_hold.go)
	Waiting []resumeOffer `json:"waiting,omitempty"`
}

type resumeQueueDeps struct {
	now  func() time.Time
	save func(b []byte) error
	load func() ([]byte, bool)
	// hostID: "" enquanto não se sabe
	hostID func() string
	// livePanes: terminais do host; ok=false enquanto a lista não chegou
	livePanes func() ([]int, bool)
	records   func(host string) []agentRecord
	// paneAgents: o agente de cada terminal pela leitura dos processos e quando ela foi feita
	paneAgents func() (map[int]string, time.Time)
	typeIn     func(o resumeOffer) error
	showOffers func(o []resumeOffer)
	// onResult: avisa a pausa (sessão, situação)
	onResult func(sid, state string)
	logf     func(format string, args ...any)
	// held: a conversa é de um grupo (com o id de agora); nil = sem grupos
	held func(o resumeOffer) (resumeOffer, bool)
}

type resumeQueue struct {
	d  resumeQueueDeps
	mu sync.Mutex
	st resumeQueueState
	// reopened: a fila veio do disco (Studio reaberto); espera a leitura dos
	// processos para saber quais terminais já têm agente
	reopened  bool
	openedAt  time.Time
	published bool // a faixa guardada já foi mostrada neste Studio
	busy      bool
	waiting   atomic.Bool // há Waiting: lido a cada tecla, sem a trava
}

// resumeQueueWaitProcs: quanto o Studio reaberto espera a primeira leitura dos processos.
const resumeQueueWaitProcs = 60 * time.Second

func newResumeQueue(d resumeQueueDeps) *resumeQueue {
	q := &resumeQueue{d: d, openedAt: d.now()}
	b, ok := d.load()
	if !ok {
		return q
	}
	var st resumeQueueState
	if json.Unmarshal(b, &st) != nil {
		return q
	}
	q.st = st
	q.waiting.Store(len(st.Waiting) > 0)
	pending, unsure := 0, 0
	for i := range q.st.Items {
		it := &q.st.Items[i]
		if it.From == "" { // gravada por um Studio que não anotava a origem de cada item
			it.From = st.Source
		}
		switch it.State {
		case rqQueued:
			pending++
		case rqTyping:
			// não se sabe se o comando chegou ao terminal: não digita de novo
			it.State = rqUnsure
			q.usedLocked(it.PaneID) // pode ter um comando pela metade: "Abrir grupo" não digita nele
			o := it.resumeOffer
			o.Reason = rqUnsure
			q.st.Offers = append(q.st.Offers, o)
			unsure++
		}
	}
	if pending > 0 || unsure > 0 {
		q.reopened = true
		d.logf("RETOMAR continua origem=%s pendentes=%d incertas=%d (Studio reaberto)", st.Source, pending, unsure)
		q.persistLocked()
	}
	return q
}

func (q *resumeQueue) persistLocked() {
	b, err := json.MarshalIndent(q.st, "", " ")
	if err != nil {
		return
	}
	if err := q.d.save(b); err != nil {
		q.d.logf("RETOMAR falha ao gravar a fila")
	}
}

// Start: uma restauração (ou a pausa) terminou; `run` é digitado sozinho,
// `band` vai para a faixa. Substitui a fila anterior, menos o que ainda está na fila
// neste mesmo host ("Abrir grupo" ou outra restauração): esses terminais continuam
// existindo, e a sessão que já está na fila não entra de novo.
func (q *resumeQueue) Start(source, host string, run, band []resumeOffer, batch int, gap, first time.Duration) {
	q.mu.Lock()
	now := q.d.now()
	st := resumeQueueState{Host: host, Source: source, CreatedAt: now.UnixMilli(), BatchSize: batch, GapMs: gap.Milliseconds(),
		NextAt: now.Add(first).UnixMilli(), Offers: append([]resumeOffer{}, band...)}
	inQueue := map[string]bool{}
	if q.st.Host == host {
		st.Waiting = q.st.Waiting
		for _, it := range q.st.Items {
			if it.pending() {
				st.Items = append(st.Items, it)
				inQueue[it.SessionID] = true
			}
		}
	}
	var dup []string
	for _, o := range run {
		if inQueue[o.SessionID] {
			dup = append(dup, o.SessionID)
			continue
		}
		st.Items = append(st.Items, resumeQueueItem{resumeOffer: o, State: rqQueued, From: source})
	}
	q.st = st
	q.waiting.Store(len(st.Waiting) > 0)
	q.reopened = false
	q.published = true
	q.persistLocked()
	offers := append([]resumeOffer{}, q.st.Offers...)
	q.mu.Unlock()
	q.d.logf("RETOMAR fila origem=%s digitar=%d na_faixa=%d", source, len(run), len(band))
	for range dup {
		q.d.logf("RETOMAR pulada motivo=ja_na_fila")
	}
	q.d.showOffers(offers)
}

// Add põe uma retomada no fim da fila, sem mexer no que já está nela nem na faixa.
// false: esta sessão já está na fila.
func (q *resumeQueue) Add(source, host string, o resumeOffer, wait time.Duration) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.d.now()
	if q.st.Host != "" && q.st.Host != host {
		q.st = resumeQueueState{} // terminais de outro host já não existem
		q.waiting.Store(false)
	}
	pending := false
	for _, it := range q.st.Items {
		if it.pending() {
			if it.SessionID == o.SessionID {
				return false
			}
			pending = true
		}
	}
	q.st.Host = host
	if !pending && !q.busy {
		var keep []resumeQueueItem // o que acabou de ser digitado ainda interessa a um Studio reaberto
		for _, it := range q.st.Items {
			if it.State == rqDone && now.Sub(time.UnixMilli(it.At)) < resumeClaimTTL {
				keep = append(keep, it)
			}
		}
		q.st.Items, q.st.Source, q.st.CreatedAt = keep, source, now.UnixMilli()
	}
	it := resumeQueueItem{resumeOffer: o, State: rqQueued, From: source}
	if wait > 0 {
		it.After = now.Add(wait).UnixMilli()
	}
	q.st.Items = append(q.st.Items, it)
	q.persistLocked()
	return true
}

// ItemState: a situação da última retomada desta sessão neste terminal ("" = não está na fila).
func (q *resumeQueue) ItemState(pane int, sid string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if it := q.itemLocked(pane, sid); it != nil {
		return it.State
	}
	return ""
}

// itemLocked acha o item pelo terminal e pela sessão: a posição muda quando Start ou Add
// mexem na fila enquanto o Tick digita.
func (q *resumeQueue) itemLocked(pane int, sid string) *resumeQueueItem {
	for i := len(q.st.Items) - 1; i >= 0; i-- {
		if it := &q.st.Items[i]; it.PaneID == pane && it.SessionID == sid {
			return it
		}
	}
	return nil
}

// PendingSession: o terminal em que esta sessão está para ser retomada.
func (q *resumeQueue) PendingSession(sid string) (int, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, it := range q.st.Items {
		if it.pending() && it.SessionID == sid {
			return it.PaneID, true
		}
	}
	return 0, false
}

// SetOffers: a faixa mudou (a pessoa retomou ou esqueceu uma oferta).
func (q *resumeQueue) SetOffers(host string, offers []resumeOffer) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if host != "" && q.st.Host != "" && q.st.Host != host {
		q.st = resumeQueueState{Host: host}
		q.waiting.Store(false)
	}
	if q.st.Host == "" {
		q.st.Host = host
	}
	q.st.Offers = append([]resumeOffer{}, offers...)
	q.published = true
	q.persistLocked()
}

// Pending: itens ainda na fila.
func (q *resumeQueue) Pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, it := range q.st.Items {
		if it.State == rqQueued || it.State == rqTyping {
			n++
		}
	}
	return n
}

// State: cópia (testes e tela).
func (q *resumeQueue) State() resumeQueueState {
	q.mu.Lock()
	defer q.mu.Unlock()
	st := q.st
	st.Items = append([]resumeQueueItem(nil), q.st.Items...)
	st.Offers = append([]resumeOffer(nil), q.st.Offers...)
	return st
}

// check: por que não digitar neste terminal ("" = pode).
func (q *resumeQueue) check(host string, o resumeOffer, live map[int]bool, createdAt int64) string {
	if live != nil && !live[o.PaneID] {
		return rqGone
	}
	for _, r := range q.d.records(host) {
		if r.Ended != 0 {
			continue
		}
		// registro aberto de um terminal que já não existe (o WSL caiu com o host
		// vivo e o Claude não chegou a gravar o fim): não é uma sessão viva
		if r.Pane >= 0 && live != nil && !live[r.Pane] {
			continue
		}
		if r.SessionID == o.SessionID {
			return rqAlive
		}
		if r.Pane == o.PaneID {
			return rqBusy
		}
	}
	if q.d.paneAgents != nil {
		if m, at := q.d.paneAgents(); at.UnixMilli() > createdAt && m[o.PaneID] != "" {
			return rqBusy
		}
	}
	return ""
}

// Tick: digita o próximo lote quando chega a hora. Chamado a cada segundo (bloqueia
// enquanto digita: cada terminal leva uns 300 ms).
func (q *resumeQueue) Tick() {
	q.mu.Lock()
	if q.busy {
		q.mu.Unlock()
		return
	}
	host := q.d.hostID()
	if host == "" {
		q.mu.Unlock()
		return
	}
	if q.st.Host != "" && q.st.Host != host {
		lost := q.dropOldHostLocked(host)
		q.mu.Unlock()
		q.tellLost(lost)
		return
	}
	// antes de qualquer espera: "Abrir grupo" não pode achar que a conversa já está voltando
	if q.holdLocked() {
		q.published = false
	}
	if !q.published && len(q.st.Offers) > 0 {
		// Studio reaberto: a faixa guardada volta
		q.published = true
		offers := append([]resumeOffer{}, q.st.Offers...)
		q.mu.Unlock()
		q.d.showOffers(offers)
		q.mu.Lock()
	}
	q.published = true
	now := q.d.now()
	var batch []resumeOffer
	for _, it := range q.st.Items {
		if it.State == rqQueued && now.UnixMilli() >= it.After {
			batch = append(batch, it.resumeOffer)
			if q.st.BatchSize > 0 && len(batch) >= q.st.BatchSize {
				break
			}
		}
	}
	if len(batch) == 0 || now.UnixMilli() < q.st.NextAt {
		q.mu.Unlock()
		return
	}
	liveList, ok := q.d.livePanes()
	if !ok {
		q.mu.Unlock()
		return
	}
	if q.reopened && q.d.paneAgents != nil {
		if _, at := q.d.paneAgents(); !at.After(q.openedAt) && now.Sub(q.openedAt) < resumeQueueWaitProcs {
			q.mu.Unlock()
			return // espera a leitura dos processos (quem já tem claude rodando)
		}
	}
	live := map[int]bool{}
	for _, p := range liveList {
		live[p] = true
	}
	q.busy = true
	createdAt := q.st.CreatedAt
	q.mu.Unlock()

	setState := func(o resumeOffer, state string) bool {
		q.mu.Lock()
		defer q.mu.Unlock()
		it := q.itemLocked(o.PaneID, o.SessionID)
		if it == nil {
			return false // a fila foi trocada (host novo)
		}
		it.State, it.At = state, q.d.now().UnixMilli()
		q.persistLocked()
		return true
	}
	for _, o := range batch {
		q.mu.Lock()
		var offers []resumeOffer
		if q.holdLocked() { // entrou num grupo enquanto o lote era digitado
			offers = append(offers, q.st.Offers...)
		}
		it := q.itemLocked(o.PaneID, o.SessionID)
		skip := it != nil && it.State == rqGroup
		q.mu.Unlock()
		if offers != nil {
			q.d.showOffers(offers)
		}
		if skip {
			continue
		}
		state := q.check(host, o, live, createdAt)
		if state == "" {
			// antes de digitar: um Studio que feche agora não digita de novo
			if !setState(o, rqTyping) {
				continue
			}
			state = rqDone
			if err := q.d.typeIn(o); errors.Is(err, errSessionClaimed) {
				state = rqAlive
			} else if err != nil {
				state = rqFailed
			}
		} else {
			q.d.logf("RETOMAR pulada pane=%d era=%d motivo=%s", o.PaneID, o.OldPane, state)
		}
		setState(o, state)
		q.d.onResult(o.SessionID, state)
	}

	q.mu.Lock()
	q.busy = false
	q.st.NextAt = q.d.now().Add(time.Duration(q.st.GapMs) * time.Millisecond).UnixMilli()
	left := 0
	n := map[string]int{}
	for _, it := range q.st.Items {
		n[it.State]++
		if it.State == rqQueued {
			left++
		}
	}
	if left == 0 {
		q.d.logf("RETOMAR concluida origem=%s retomadas=%d falharam=%d ja_vivas=%d ocupados=%d sumiram=%d incertas=%d",
			q.st.Source, n[rqDone], n[rqFailed], n[rqAlive], n[rqBusy], n[rqGone], n[rqUnsure])
	}
	q.persistLocked()
	q.mu.Unlock()
}

// --- no Studio ---------------------------------------------------------------

func resumeQueuePath() string { return filepath.Join(dataDir(), "retomadas.json") }

func newHubResumeQueue(h *hub) *resumeQueue {
	paneAgents := h.paneAgentsNow
	if hostID() != "" {
		// host de teste (BETHSTUDIO_HOST_ID): a leitura dos processos não separa os
		// terminais deste host dos do host de sempre (o WEZTERM_PANE é só um número);
		// confere só pelos registros do hook, que são por host
		paneAgents = nil
	}
	q := newResumeQueue(resumeQueueDeps{
		now:  time.Now,
		save: func(b []byte) error { return writeDurableWithBackup(resumeQueuePath(), b) },
		load: func() ([]byte, bool) {
			b, err := os.ReadFile(resumeQueuePath())
			if err != nil {
				return nil, false
			}
			if !json.Valid(stripBOM(b)) {
				if bak, ok := recoverFromBackup(resumeQueuePath(), errors.New("ilegível"), json.Valid); ok {
					return bak, true
				}
				return nil, false
			}
			return stripBOM(b), true
		},
		hostID: settings.hostID,
		livePanes: func() ([]int, bool) {
			ids := h.livePaneIDs()
			return ids, ids != nil
		},
		records:    func(host string) []agentRecord { return agentRecordsFor(agentSessionsDir(), host) },
		paneAgents: paneAgents,
		typeIn: func(o resumeOffer) error {
			return h.resumeIn(o, settings.agentResume().Command)
		},
		showOffers: h.publishResumeOffers,
		onResult: func(sid, state string) {
			if h.pausa != nil {
				h.pausa.ResumeResult(sid, state)
			}
		},
		logf: func(format string, args ...any) { eventsLog.note("studio", format, args...) },
		held: groupHeld,
	})
	// o que o Studio anterior acabou de digitar: o Claude pode ainda não ter aparecido
	for _, it := range q.st.Items {
		if at := time.UnixMilli(it.At); it.State == rqDone && time.Since(at) < resumeClaimTTL {
			h.claims.Mark(it.SessionID, it.PaneID, at)
		}
	}
	return q
}

// newHubClaims: as reservas (resume_claims.go) ligadas ao host e aos terminais de verdade.
func newHubClaims() *resumeClaims {
	c := newResumeClaims(time.Now)
	c.host = settings.hostID
	c.over = func(sid string, pane int, at time.Time) bool {
		// a lista de terminais pode estar atrasada em relação a um que acabou de abrir
		if time.Since(at) > 10*time.Second && !settings.liveHas([]int{pane}) {
			return true
		}
		r, ok := recordAt(agentRecordsFor(agentSessionsDir(), settings.hostID()), pane)
		return ok && r.SessionID == sid && r.Ended > at.Unix()
	}
	return c
}

// resumeBlocked: a mesma conferência da fila, para o "Retomar" da faixa.
func (h *hub) resumeBlocked(o resumeOffer) string {
	if h.resumeQ == nil {
		return ""
	}
	if _, _, busy := h.claims.Active(o.SessionID); busy {
		return rqAlive
	}
	if _, queued := h.resumeQ.PendingSession(o.SessionID); queued {
		return rqAlive
	}
	var live map[int]bool
	if ids := h.livePaneIDs(); ids != nil {
		live = map[int]bool{}
		for _, p := range ids {
			live[p] = true
		}
	}
	h.resumeQ.mu.Lock()
	since := h.resumeQ.st.CreatedAt
	h.resumeQ.mu.Unlock()
	return h.resumeQ.check(settings.hostID(), o, live, since)
}

// runResumeQueue: avança a fila a cada segundo.
func (h *hub) runResumeQueue(ctx context.Context) {
	if h.resumeQ == nil {
		return
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.resumeQ.Tick()
		}
	}
}
