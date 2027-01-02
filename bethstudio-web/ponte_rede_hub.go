package main

// ponte_rede_hub.go — a parte do hub da ponte que atende a ponte entre PCs
// (ponte_rede.go). Um agente de outro PC liberado para este vira um agente do
// lado "rede" (h.rede), com o nome "prefixo/NOME". A mensagem para ele entra
// na caixa dele (gravada, como para um ausente); o laço da ponte entre PCs a
// leva ao outro Studio (redeOutbox → redeForwarded) e depois acompanha o
// estado lá (redeApply). A que chega de outro PC entra pela redeDeliver.
// Desenho: docs/superpowers/specs/2026-12-15-ponte-entre-pcs-design.md.

import (
	"errors"
	"strings"
)

// ponteRedeSide: o lado dos agentes de outro PC.
const ponteRedeSide = "rede"

// redeAgent: um agente que o dono do outro PC liberou (o que /rede/v1/agentes
// devolve). Key = o id do agente lá.
type redeAgent struct {
	Key    string         `json:"key"`
	Name   string         `json:"name"`
	Tool   string         `json:"tool,omitempty"`
	Folder string         `json:"folder,omitempty"`
	Online bool           `json:"online"`
	Seen   int64          `json:"seen,omitempty"`
	Dest   *ponteDestView `json:"dest,omitempty"`
}

// ponteRedeProxyID: o id, neste Studio, do agente `rkey` do PC `peer`.
func ponteRedeProxyID(peer, rkey string) string {
	return "rd-" + ponteRedeShort(peer) + "-" + ponteHash(peer, rkey)[:12]
}

func ponteRedeShort(peer string) string {
	if len(peer) > 8 {
		return peer[:8]
	}
	return peer
}

// redeFill: os campos de um agente de outro PC.
func redeFill(a *ponteAgent, peer, prefix, pc string, r redeAgent, reachable bool) {
	a.ID = ponteRedeProxyID(peer, r.Key)
	a.Name = prefix + "/" + r.Name
	a.Side = ponteRedeSide
	a.Cwd = r.Folder
	a.Tool = r.Tool
	a.Online = reachable && r.Online
	if r.Seen > a.Seen {
		a.Seen = r.Seen
	}
	a.PC = pc
	a.peer, a.rkey = peer, r.Key
}

// redeSetAgents troca os agentes do PC `peer` pela lista que ele libera agora
// (reachable = o PC respondeu). Quem saiu da lista some, menos quem ainda tem
// mensagem guardada (fica fora da ponte até ir ou vencer).
func (h *ponteHub) redeSetAgents(peer, prefix, pc string, list []redeAgent, reachable bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	keep := map[string]bool{}
	for _, r := range list {
		if r.Key == "" || r.Name == "" {
			continue
		}
		id := ponteRedeProxyID(peer, r.Key)
		a := h.rede[id]
		if a == nil {
			a = &ponteAgent{Since: h.now().UnixMilli()}
			h.rede[id] = a
		}
		redeFill(a, peer, prefix, pc, r, reachable)
		keep[id] = true
	}
	for id, a := range h.rede {
		if a.peer != peer || keep[id] {
			continue
		}
		if len(h.box[id]) > 0 {
			a.Online = false
			continue
		}
		delete(h.rede, id)
	}
}

// redeClear: a ponte entre PCs foi desligada: os agentes de outros PCs saem
// da lista (as caixas ficam, com os mesmos ids, para quando ligar de novo).
func (h *ponteHub) redeClear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id := range h.rede {
		delete(h.rede, id)
	}
}

// redeUpsert: o remetente de uma mensagem que chegou de outro PC (pode ainda
// não estar na lista do que aquele PC libera). Devolve o id dele aqui.
func (h *ponteHub) redeUpsert(peer, prefix, pc string, r redeAgent) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := ponteRedeProxyID(peer, r.Key)
	a := h.rede[id]
	if a == nil {
		a = &ponteAgent{Since: h.now().UnixMilli()}
		h.rede[id] = a
	}
	r.Seen = h.now().UnixMilli()
	redeFill(a, peer, prefix, pc, r, true)
	return id
}

// redeDropPeer: o pareamento acabou. Os agentes daquele PC saem da ponte e o
// que ainda não tinha ido vira "recusada" com o motivo; o que já tinha ido e
// estava em andamento também (o estado não vai mais chegar).
func (h *ponteHub) redeDropPeer(peer, why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, a := range h.rede {
		if a.peer != peer {
			continue
		}
		delete(h.box, id)
		for _, t := range h.track {
			if t.ToID == id && t.Done == 0 && t.State != "lida" {
				t.Why = why
				defer h.noticeLocked(t, "recusada")
			}
		}
		delete(h.rede, id)
	}
	h.dirtyLocked()
}

// redeOut: uma mensagem esperando para ir a outro PC.
type redeOut struct {
	Proxy, RKey, ToName string
	Msg                 ponteMsg
	FromID              string
	FromName            string
	FromTool, FromCwd   string
}

// redeOutbox: o que está na caixa dos agentes do PC `peer` e ainda não foi
// (já gravado no disco; avisos não vão).
func (h *ponteHub) redeOutbox(peer string) []redeOut {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []redeOut
	for id, a := range h.rede {
		if a.peer != peer || h.pausedLocked(id) {
			continue
		}
		for _, m := range h.box[id] {
			if m.Kind != "" {
				continue
			}
			if t := h.track[m.ID]; (t != nil && t.pending) || h.msgBarredLocked(&m, id) {
				continue
			}
			o := redeOut{Proxy: id, RKey: a.rkey, ToName: a.Name, Msg: m.ponteMsg, FromID: m.FromID, FromName: m.From}
			if f := h.agents[m.FromID]; f != nil {
				o.FromTool, o.FromCwd = f.Tool, f.Cwd
			} else if k := h.known[m.FromID]; k != nil {
				o.FromTool, o.FromCwd = k.Tool, k.Cwd
			}
			out = append(out, o)
		}
	}
	return out
}

// redeBegin: a mensagem vai sair para o outro PC agora. false = não deve mais ir
// (o usuário a apagou, pausou a entrega ou fechou o grupo depois que a lista foi montada).
func (h *ponteHub) redeBegin(proxy string, id int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pausedLocked(proxy) {
		return false
	}
	for _, m := range h.box[proxy] {
		if m.ID == id && !h.msgBarredLocked(&m, proxy) {
			h.redeSending[id] = true
			return true
		}
	}
	return false
}

// redeAbort: não saiu (o outro PC está fora do ar): continua guardada.
func (h *ponteHub) redeAbort(id int64) {
	h.mu.Lock()
	delete(h.redeSending, id)
	h.mu.Unlock()
}

// redeForwarded: o outro PC aceitou e gravou a mensagem `id`: o texto sai
// daqui; fica o recibo, com o estado de lá (enviada ou guardada).
func (h *ponteHub) redeForwarded(proxy string, id int64, state string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.redeSending, id)
	h.dropMsgLocked(proxy, id)
	if t := h.track[id]; t != nil && (state == "enviada" || state == "guardada") && t.State != state {
		t.State = state
	}
	h.dirtyLocked()
}

// redeFail: o outro PC recusou a mensagem `id` (ou o remetente não está mais
// liberado): sai da caixa e o remetente recebe o motivo.
func (h *ponteHub) redeFail(proxy string, id int64, why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.redeSending, id)
	h.dropMsgLocked(proxy, id)
	if t := h.track[id]; t != nil && t.Done == 0 {
		t.Why = why
		h.noticeLocked(t, "recusada")
	}
	h.dirtyLocked()
}

// redeApply: o estado da mensagem `id` no outro PC. Avisa o remetente como
// numa mensagem local (entregue, lida, venceu).
func (h *ponteHub) redeApply(id int64, state string, dest *ponteDestView) (final bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.track[id]
	if t == nil || t.State == "apagada" {
		return true
	}
	if dest != nil {
		c := *dest
		t.RDest = &c
	} else {
		t.RDest = nil
	}
	switch state {
	case "entregue":
		if t.State == "enviada" || t.State == "guardada" {
			h.noticeLocked(t, "entregue")
		}
	case "lida", "venceu":
		if t.State != state {
			h.noticeLocked(t, state)
		}
	case "apagada": // o dono de lá apagou antes de ser lida: só o estado, sem aviso
		t.State, t.Done = state, h.now().UnixMilli()
		h.dirtyLocked()
	case "enviada", "guardada":
		if t.State != state && (t.State == "enviada" || t.State == "guardada") {
			t.State = state
			h.dirtyLocked()
		}
	}
	return t.Done != 0
}

// errPonteRedeTarget: o destino não existe ou não está liberado (a mesma
// resposta para os dois: o outro PC não descobre o que não foi liberado).
var errPonteRedeTarget = errors.New("destino não liberado para este PC ou desconhecido")

// redeDeliver: uma mensagem do agente de outro PC `proxy` para o agente
// `dstID` daqui (já conferido que está liberado). O mesmo uid não duplica.
func (h *ponteHub) redeDeliver(proxy, dstID, text, uid, pc string) (ponteMsg, error) {
	if strings.TrimSpace(text) == "" {
		return ponteMsg{}, errors.New("mensagem vazia")
	}
	if len(text) > ponteMaxText+2000 {
		return ponteMsg{}, errors.New("mensagem grande demais")
	}
	if what := ponteLooksSecret(text); what != "" {
		return ponteMsg{}, errors.New("o texto parece ter um segredo (" + what + "); a ponte não leva senhas, tokens nem chaves")
	}
	if !ponteValidUID(uid) {
		uid = ""
	}
	h.mu.Lock()
	h.pruneLocked()
	from := h.rede[proxy]
	if from == nil {
		h.mu.Unlock()
		return ponteMsg{}, errPonteUnknown
	}
	if t := h.trackByUIDLocked(proxy, uid); t != nil {
		m := ponteMsg{ID: t.ID, From: from.Name, FromSide: ponteRedeSide, To: t.ToName, At: t.At, State: t.State, Dup: true}
		pending := t.pending
		h.mu.Unlock()
		if pending {
			return ponteMsg{}, errors.New("gravando: tente de novo")
		}
		return m, nil
	}
	var dst *ponteAgent
	if a := h.agents[dstID]; a != nil {
		dst = a
	} else if k := h.known[dstID]; k != nil {
		dst = k.agent()
	}
	if dst == nil || h.barredLocked(proxy, dstID) { // um grupo fechado: a mesma resposta de quem não existe
		h.mu.Unlock()
		return ponteMsg{}, errPonteRedeTarget
	}
	return h.storeLocked(proxy, from.Name, ponteRedeSide, pc, dst, text, uid)
}

// redeStateView: o estado de uma mensagem que veio de outro PC.
type redeStateView struct {
	State string         `json:"state"`
	Dest  *ponteDestView `json:"dest,omitempty"`
}

// redeStates: o estado das mensagens que o PC `peer` mandou (pelos uids). Com
// withDest, o terminal do destino (quando entregue ou lida).
func (h *ponteHub) redeStates(peer string, uids []string, withDest bool) map[string]redeStateView {
	pre := "rd-" + ponteRedeShort(peer) + "-"
	want := map[string]bool{}
	for _, u := range uids {
		want[u] = true
	}
	out := map[string]redeStateView{}
	sids := map[string]string{}
	h.mu.Lock()
	for _, t := range h.track {
		if t.UID == "" || !want[t.UID] || !strings.HasPrefix(t.FromID, pre) || t.pending {
			continue
		}
		out[t.UID] = redeStateView{State: t.State}
		if withDest && (t.State == "entregue" || t.State == "lida") {
			if sid := h.sessionOfLocked(t.ToID); sid != "" && !h.barredLocked(t.FromID, t.ToID) {
				sids[t.UID] = sid
			}
		}
	}
	dest := h.dest
	h.mu.Unlock()
	if dest != nil {
		for uid, sid := range sids {
			if d, ok := dest(sid); ok {
				v := out[uid]
				v.Dest = &d
				out[uid] = v
			}
		}
	}
	return out
}

// redeLocal: os agentes daqui (ligados e conhecidos), sem os de outro PC.
func (h *ponteHub) redeLocal() []ponteAgent {
	all := h.list()
	out := all[:0]
	for _, a := range all {
		if a.Side != ponteRedeSide && !ponteIsConversa(a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// redeDestOf: o terminal do agente `id` daqui (pela sessão do Claude).
func (h *ponteHub) redeDestOf(id string) (ponteDestView, bool) {
	h.mu.Lock()
	sid := h.sessionOfLocked(id)
	dest := h.dest
	h.mu.Unlock()
	if sid == "" || dest == nil {
		return ponteDestView{}, false
	}
	return dest(sid)
}
