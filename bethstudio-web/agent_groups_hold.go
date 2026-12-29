package main

// agent_groups_hold.go — depois de reiniciar, os agentes de um grupo esperam "Abrir grupo"
// (decisão do Rodrigo, 2026-12-29).
//
// O que acontece SOZINHO (restauração automática com "Retomar sessões" no automático, e a fila
// que ela deixou gravada) não retoma a conversa de um membro. O que a pessoa PEDE (faixa,
// `restaurar`, página de início, reinício pedido do WSL, pausa combinada) vale para todos:
// specsFile.Asked e a origem de cada item da fila dizem qual é o caso.
//
// O terminal do membro é recriado como o dos outros: assim ficam o lugar na aba, o nome e a
// aparência. A fila durável guarda qual terminal é de qual conversa (Waiting), com qualquer
// opção de "Retomar sessões" e mesmo se a oferta for esquecida, e "Abrir grupo" digita nele em
// vez de abrir outro. Se a pessoa já usou esse terminal, ele é dela: o grupo abre um novo.

import "strings"

// Origem de uma retomada na fila.
const (
	rqAuto  = "restauracao"        // sozinha
	rqAsked = "restauracao_pedida" // a pessoa pediu a restauração
)

// rqGroup: a conversa é de um grupo e espera "Abrir grupo" (situação na fila e motivo na faixa).
const rqGroup = "grupo"

// waitUsed: a pessoa já usou o terminal guardado (resumeOffer.Reason em Waiting).
const waitUsed = "usado"

// groupAgentAt: o membro cuja conversa rodava no terminal oldPane da receita. A receita pode
// ter ficado com um id que a conversa já trocou (/clear logo antes da queda): vale se o
// terminal é o do membro, porque a pessoa pode ter reaberto a conversa antiga em outro.
func groupAgentAt(sid string, oldPane int) (groupMember, bool) {
	ref, ok := groupOfSession(sid)
	if !ok {
		return groupMember{}, false
	}
	m, ok := agentGroups.Load().Member(ref.GroupID, ref.MemberID)
	return m, ok && (m.Session == sid || m.Pane == oldPane)
}

// groupHeld: esta retomada é de um membro de grupo? Devolve-a com a conversa de agora.
func groupHeld(o resumeOffer) (resumeOffer, bool) {
	m, ok := groupAgentAt(o.SessionID, o.OldPane)
	if ok && m.Session != o.SessionID {
		o.SessionID, o.SessionCwd, o.Profile = m.Session, m.Cwd, m.Profile
	}
	return o, ok
}

// groupCurrentSpecs põe a receita e os grupos de acordo sobre a conversa de cada membro.
func (h *hub) groupCurrentSpecs(specs []paneSpec) []paneSpec {
	store := agentGroups.Load()
	if !store.Any() {
		return specs
	}
	h.groupFollow(store) // o grupo pode não ter visto a última troca antes da queda
	out := append([]paneSpec(nil), specs...)
	for i, s := range out {
		if s.Resume == nil {
			continue
		}
		if m, ok := groupAgentAt(s.Resume.SessionID, s.PaneID); ok && m.Session != s.Resume.SessionID {
			r := *s.Resume
			r.SessionID, r.Cwd = m.Session, m.Cwd
			out[i].Resume = &r
		}
	}
	return out
}

// noteGroupTerminals guarda quais terminais recriados são de membros de grupo.
func (h *hub) noteGroupTerminals(specs []paneSpec, m map[int]int) {
	if h.resumeQ == nil || !agentGroups.Load().Any() {
		return
	}
	var mine []paneSpec
	for _, s := range specs {
		if s.Resume != nil {
			if _, ok := groupAgentAt(s.Resume.SessionID, s.PaneID); ok {
				mine = append(mine, s)
			}
		}
	}
	if offers := resumeOffers(mine, m); len(offers) > 0 {
		h.resumeQ.AddWaiting(settings.hostID(), offers)
	}
}

// attachGroupWaiting põe na receita a conversa que ainda espera "Abrir grupo": sem isso, outra
// queda antes do clique recriaria um terminal sem dono, e o grupo abriria mais um.
func (h *hub) attachGroupWaiting(specs []paneSpec) []paneSpec {
	if h.resumeQ == nil || !h.resumeQ.waiting.Load() {
		return specs
	}
	at := map[int]resumeOffer{}
	for _, o := range h.resumeQ.WaitingFor(settings.hostID()) {
		at[o.PaneID] = o
	}
	for i := range specs {
		if o, ok := at[specs[i].PaneID]; ok && specs[i].Resume == nil {
			specs[i].Resume = &resumeSpec{Agent: o.Agent, SessionID: o.SessionID, Ended: o.Ended, Cwd: o.SessionCwd}
		}
	}
	return specs
}

// takeGroupPending: "Abrir grupo" abriu num terminal novo a conversa de um terminal que ainda
// esperava a pasta ou o WSL (restore_pending.go). Ele não abre mais; o novo herda o que é dele.
func (h *hub) takeGroupPending(sid string, pane int) bool {
	if h.restore == nil {
		return false
	}
	for _, p := range h.restore.holds.list() {
		if p.Spec.Resume == nil || p.Spec.Resume.SessionID != sid {
			continue
		}
		if _, ok := h.restore.holds.take(p.PaneID); ok {
			h.revivePending(p, pane)
			h.publishPending(h.restore.holds.list())
			return true
		}
	}
	return false
}

// --- na fila durável -----------------------------------------------------------

// holdLocked tira da fila as retomadas automáticas de quem está num grupo: vão para a faixa,
// e o terminal fica guardado para "Abrir grupo". Diz se tirou alguma.
func (q *resumeQueue) holdLocked() bool {
	if q.d.held == nil {
		return false
	}
	n := 0
	for i := range q.st.Items {
		it := &q.st.Items[i]
		if it.State != rqQueued || it.From != rqAuto {
			continue
		}
		o, ok := q.d.held(it.resumeOffer)
		if !ok {
			continue
		}
		it.State, it.At = rqGroup, q.d.now().UnixMilli()
		q.addWaitingLocked(o)
		o.Reason = rqGroup
		q.st.Offers = append(q.st.Offers, o)
		n++
	}
	if n == 0 {
		return false
	}
	q.d.logf("RETOMAR esperam_o_grupo=%d", n)
	q.persistLocked()
	return true
}

func (q *resumeQueue) addWaitingLocked(o resumeOffer) {
	var keep []resumeOffer
	for _, x := range q.st.Waiting {
		if x.PaneID != o.PaneID && x.SessionID != o.SessionID {
			keep = append(keep, x)
		}
	}
	o.Reason = ""
	q.st.Waiting = append(keep, o)
	q.waiting.Store(true)
}

// AddWaiting: a restauração recriou estes terminais, que são de membros de grupo.
func (q *resumeQueue) AddWaiting(host string, offers []resumeOffer) {
	q.mu.Lock()
	lost := q.dropOldHostLocked(host)
	q.st.Host = host
	for _, o := range offers {
		q.addWaitingLocked(o)
	}
	q.persistLocked()
	q.mu.Unlock()
	q.tellLost(lost)
}

// WaitingFor: os terminais guardados que ninguém usou, se a fila é deste host.
func (q *resumeQueue) WaitingFor(host string) (out []resumeOffer) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.st.Host != host {
		return nil
	}
	for _, o := range q.st.Waiting {
		if o.Reason != waitUsed {
			out = append(out, o)
		}
	}
	return out
}

// TakeWaiting: o terminal guardado para esta conversa. used: a pessoa já o usou.
func (q *resumeQueue) TakeWaiting(sid string) (o resumeOffer, used, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, x := range q.st.Waiting {
		if x.SessionID == sid {
			q.st.Waiting = append(q.st.Waiting[:i:i], q.st.Waiting[i+1:]...)
			q.persistLocked()
			return x, x.Reason == waitUsed, true
		}
	}
	return resumeOffer{}, false, false
}

// PaneUsed: algo foi executado neste terminal; "Abrir grupo" não digita mais nele.
func (q *resumeQueue) PaneUsed(pane int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.usedLocked(pane) {
		q.persistLocked()
	}
}

func (q *resumeQueue) usedLocked(pane int) bool {
	for i := range q.st.Waiting {
		if x := &q.st.Waiting[i]; x.PaneID == pane && x.Reason != waitUsed {
			x.Reason = waitUsed
			return true
		}
	}
	return false
}

// notePaneSend: tudo o que o Studio manda digitar passa por aqui (bridge.write). Só um Enter
// interessa, e só se há terminal guardado. Em outra goroutine: a fila grava em disco com a
// trava, e a tecla não espera.
func (h *hub) notePaneSend(v any) {
	if h == nil || h.resumeQ == nil || !h.resumeQ.waiting.Load() {
		return
	}
	m, ok := v.(map[string]any)
	if !ok || (m["op"] != "send" && m["op"] != "paste") {
		return
	}
	data, _ := m["data"].(string)
	if pane, ok := m["pane_id"].(int); ok && strings.ContainsAny(data, "\r\n") {
		go h.resumeQ.PaneUsed(pane)
	}
}

// dropOldHostLocked: os terminais da fila eram de outro host e já não existem. Devolve as
// conversas que não serão digitadas (tellLost, sem a trava).
func (q *resumeQueue) dropOldHostLocked(host string) (lost []string) {
	if q.st.Host == "" || q.st.Host == host {
		return nil
	}
	for i := range q.st.Items {
		if q.st.Items[i].State == rqQueued {
			lost = append(lost, q.st.Items[i].SessionID)
		}
	}
	if len(lost) > 0 || len(q.st.Offers) > 0 {
		q.d.logf("RETOMAR descartada motivo=host_mudou pendentes=%d na_faixa=%d", len(lost), len(q.st.Offers))
	}
	q.st = resumeQueueState{Host: host}
	q.waiting.Store(false)
	q.persistLocked()
	return lost
}

func (q *resumeQueue) tellLost(lost []string) {
	for _, sid := range lost {
		q.d.onResult(sid, rqHostGone)
	}
}
