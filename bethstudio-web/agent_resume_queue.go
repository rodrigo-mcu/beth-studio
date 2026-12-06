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
}

type resumeQueueState struct {
	Host      string `json:"host"`
	Source    string `json:"source"` // pausa | restauracao
	CreatedAt int64  `json:"created_at"`
	BatchSize int    `json:"batch_size,omitempty"` // 0 = todos de uma vez
	GapMs     int64  `json:"gap_ms,omitempty"`
	NextAt    int64  `json:"next_at,omitempty"`
	// Items: o que o Studio digita sozinho; Offers: a faixa (o que ficou para a pessoa)
	Items  []resumeQueueItem `json:"items"`
	Offers []resumeOffer     `json:"offers"`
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
	pending, unsure := 0, 0
	for i := range q.st.Items {
		it := &q.st.Items[i]
		switch it.State {
		case rqQueued:
			pending++
		case rqTyping:
			// não se sabe se o comando chegou ao terminal: não digita de novo
			it.State = rqUnsure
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
// `band` vai para a faixa. Substitui a fila anterior (de outro host).
func (q *resumeQueue) Start(source, host string, run, band []resumeOffer, batch int, gap, first time.Duration) {
	q.mu.Lock()
	now := q.d.now()
	st := resumeQueueState{Host: host, Source: source, CreatedAt: now.UnixMilli(), BatchSize: batch, GapMs: gap.Milliseconds(),
		NextAt: now.Add(first).UnixMilli(), Offers: append([]resumeOffer{}, band...)}
	for _, o := range run {
		st.Items = append(st.Items, resumeQueueItem{resumeOffer: o, State: rqQueued})
	}
	q.st = st
	q.reopened = false
	q.published = true
	q.persistLocked()
	offers := append([]resumeOffer{}, q.st.Offers...)
	q.mu.Unlock()
	q.d.logf("RETOMAR fila origem=%s digitar=%d na_faixa=%d", source, len(run), len(band))
	q.d.showOffers(offers)
}

// SetOffers: a faixa mudou (a pessoa retomou ou esqueceu uma oferta).
func (q *resumeQueue) SetOffers(host string, offers []resumeOffer) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if host != "" && q.st.Host != "" && q.st.Host != host {
		q.st = resumeQueueState{Host: host}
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
		// os terminais da fila eram de outro host: já não existem
		var lost []string
		n := 0
		for i := range q.st.Items {
			if q.st.Items[i].State == rqQueued {
				q.st.Items[i].State = rqHostGone
				lost = append(lost, q.st.Items[i].SessionID)
				n++
			}
		}
		if n > 0 || len(q.st.Offers) > 0 {
			q.d.logf("RETOMAR descartada motivo=host_mudou pendentes=%d na_faixa=%d", n, len(q.st.Offers))
		}
		q.st = resumeQueueState{Host: host}
		q.persistLocked()
		q.mu.Unlock()
		for _, sid := range lost {
			q.d.onResult(sid, rqHostGone)
		}
		return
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
	var batch []int
	for i, it := range q.st.Items {
		if it.State == rqQueued {
			batch = append(batch, i)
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

	for _, i := range batch {
		q.mu.Lock()
		o := q.st.Items[i].resumeOffer
		q.mu.Unlock()
		state := q.check(host, o, live, createdAt)
		if state == "" {
			q.mu.Lock()
			q.st.Items[i].State = rqTyping
			q.st.Items[i].At = q.d.now().UnixMilli()
			q.persistLocked() // antes de digitar: um Studio que feche agora não digita de novo
			q.mu.Unlock()
			state = rqDone
			if err := q.d.typeIn(o); err != nil {
				state = rqFailed
			}
		} else {
			q.d.logf("RETOMAR pulada pane=%d era=%d motivo=%s", o.PaneID, o.OldPane, state)
		}
		q.mu.Lock()
		q.st.Items[i].State = state
		q.st.Items[i].At = q.d.now().UnixMilli()
		q.persistLocked()
		q.mu.Unlock()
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
	return newResumeQueue(resumeQueueDeps{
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
	})
}

// resumeBlocked: a mesma conferência da fila, para o "Retomar" da faixa.
func (h *hub) resumeBlocked(o resumeOffer) string {
	if h.resumeQ == nil {
		return ""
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
