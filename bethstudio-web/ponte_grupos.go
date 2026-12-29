package main

// ponte_grupos.go — "Ponte só dentro deste grupo" (agent_groups.go): quem pode falar com quem.
// Desenho: docs/superpowers/specs/2026-12-29-grupos-de-agentes-design.md.
//
// A regra é uma só, ponteMayTalk; o resto deste arquivo descobre o lado de cada agente e
// retém o que já estava na caixa quando a opção foi ligada. Quem barra é o Studio, em cada
// caminho de entrega; o cliente da ponte nos agentes não muda. Sem grupo com a opção
// ligada nada aqui roda (ponteGroupsOn).
//
// O agente é reconhecido pela conversa (a sessão do Claude), nunca pelo nome. É uma
// separação de assuntos, não uma barreira contra um programa mal-intencionado do mesmo
// usuário: o token da ponte é um só, e quem o tem diz de qual sessão é.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ponteGroupSide: o que a regra precisa saber de um agente.
type ponteGroupSide struct {
	Only  string   // o grupo dele, se a ponte é só dentro do grupo ("" = livre)
	Guest []string // os grupos fechados em que a pessoa o liberou
	// Unsure: um Claude que não diz qual é a conversa dele: pode ser de um grupo fechado
	// ou um que acabou de abrir, sem se saber em qual terminal (Only começa com ponteNewcomer)
	Unsure bool
}

// ponteNewcomer: enquanto um terminal aberto por um grupo fechado espera a conversa dele, a
// conversa nova que ninguém sabe onde está pode ser ela: não fala com ninguém, nem com outra
// na mesma situação, nem herda a caixa de um agente de mesmo nome (adoptableLocked).
const ponteNewcomer = "?"

// ponteMayEnter: o lado de `to` deixa `from` passar?
func ponteMayEnter(from, to ponteGroupSide) bool {
	return !to.Unsure && (to.Only == "" || from.Only == to.Only || slices.Contains(from.Guest, to.Only))
}

// ponteMayTalk: a regra. Cada um dos dois lados tem de deixar o outro passar; por isso ela
// vale igual nos dois sentidos, e o liberado que é de outro grupo fechado só fala com quem
// o grupo dele também liberou.
func ponteMayTalk(a, b ponteGroupSide) bool { return ponteMayEnter(a, b) && ponteMayEnter(b, a) }

// ponteGroupsOn: algum grupo está com a ponte fechada? (sem trava nem disco)
func ponteGroupsOn() bool { return agentGroups.Load().index().only }

// ponteSideOfSessions: o lado de quem atende a primeira destas sessões que os grupos conhecem.
// false = nenhuma; aí o lado diz se a conversa pode ser de um terminal pendente.
func ponteSideOfSessions(sids ...string) (ponteGroupSide, bool) {
	store := agentGroups.Load()
	ix := store.index()
	for _, sid := range sids {
		if sid == "" {
			continue
		}
		ref, member := ix.refs[sid]
		guest := ix.guests[sid]
		if !member && len(guest) == 0 {
			continue
		}
		s := ponteGroupSide{Guest: guest}
		if ref.BridgeOnly {
			s.Only = ref.GroupID
		}
		return s, true
	}
	if ix.since > 0 {
		first := ""
		for _, sid := range sids {
			if store.seenElsewhere(sid) {
				return ponteGroupSide{}, false
			}
			if first == "" {
				first = sid
			}
		}
		if first != "" {
			return ponteGroupSide{Only: ponteNewcomer + first, Unsure: true}, false
		}
	}
	return ponteGroupSide{}, false
}

// sinceLocked: quando o agente apareceu na ponte pela primeira vez (0 = não se sabe).
func (h *ponteHub) sinceLocked(id string) int64 {
	if a := h.agents[id]; a != nil {
		return a.Since
	}
	if k := h.known[id]; k != nil {
		return k.Since
	}
	return 0
}

// sideLocked: o lado do agente `id` da ponte. A sessão atual vale mais; depois a do próprio
// id ("cc-<sessão>"): logo após um /clear a sessão nova ainda não está no cadastro.
func (h *ponteHub) sideLocked(id string) ponteGroupSide {
	if id == "" || strings.HasPrefix(id, "rd-") {
		return ponteGroupSide{} // o Studio, ou outro PC: fora de qualquer grupo
	}
	sess, own := h.sidsLocked(id)
	if s, ok := ponteSideOfSessions(sess, own); ok {
		return s
	} else if sess != "" || own != "" {
		if at := h.sinceLocked(id); at > 0 && at < agentGroups.Load().index().since {
			return ponteGroupSide{} // já estava na ponte antes do terminal pendente
		}
		return s
	}
	var tool, side, cwd string
	if a := h.agents[id]; a != nil {
		tool, side, cwd = a.Tool, a.Side, a.Cwd
	} else if k := h.known[id]; k != nil {
		tool, side, cwd = k.Tool, k.Side, k.Cwd
	} else {
		return ponteGroupSide{}
	}
	switch tool {
	case "claude", "terminal":
		// o comando `ponte` rodado num terminal, talvez pelo Claude de um grupo fechado
		return ponteGroupSide{Unsure: true}
	case "", "mcp":
		// servidor sem sessão: só pode ser de um grupo fechado se está na pasta de um agente dele
		return ponteGroupSide{Unsure: agentGroups.Load().index().dirs[side+"|"+ponteCwdKey(cwd)]}
	}
	return ponteGroupSide{} // Codex, Cursor...: não entram em grupos
}

func (h *ponteHub) barredLocked(from, to string) bool {
	return from != "" && from != to && ponteGroupsOn() && !ponteMayTalk(h.sideLocked(from), h.sideLocked(to))
}

// msgBarredLocked: a mensagem está na caixa de `to` e não pode ser entregue agora. O que o
// Studio manda (avisos, pausa combinada) não tem remetente e passa sempre.
func (h *ponteHub) msgBarredLocked(m *ponteBoxMsg, to string) bool {
	return m.Kind == "" && !m.fromStudio() && h.barredLocked(m.FromID, to)
}

// reachLocked: os destes agentes com quem `from` pode falar.
func (h *ponteHub) reachLocked(from string, l []*ponteAgent) []*ponteAgent {
	if !ponteGroupsOn() {
		return l
	}
	var out []*ponteAgent
	for _, a := range l {
		if !h.barredLocked(from, a.ID) {
			out = append(out, a)
		}
	}
	return out
}

// listFor: a lista que o agente `id` vê: só quem ele alcança.
func (h *ponteHub) listFor(id string) []ponteAgent {
	all := h.list()
	if !ponteGroupsOn() {
		return all
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	me := h.sideLocked(id)
	return slices.DeleteFunc(all, func(a ponteAgent) bool { return a.ID != id && !ponteMayTalk(me, h.sideLocked(a.ID)) })
}

// barred: os dois não podem falar pela ponte agora.
func (h *ponteHub) barred(from, to string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.barredLocked(from, to)
}

// refusalLocked: o erro de quem não achou o destino com algum grupo fechado (nil = nenhum).
// É o mesmo texto para o destino que não existe e para o barrado: o agente não descobre
// quem há do outro lado.
func (h *ponteHub) refusalLocked(from, target string, reach []string) error {
	if !ponteGroupsOn() {
		return nil
	}
	me := h.sideLocked(from)
	if strings.HasPrefix(me.Only, ponteNewcomer) {
		return &ponteSendErr{msg: "esta conversa acabou de abrir e a ponte ainda não sabe em qual terminal ela está; por causa de um grupo com a ponte fechada, ela espera isso para liberar. Nada foi enviado. Tente de novo em alguns segundos; se continuar, avise o usuário."}
	}
	if me.Unsure {
		if a := h.agents[from]; a != nil && a.transient {
			return &ponteSendErr{msg: "nada foi enviado: " + ponteUnsureText("ponte_enviar")}
		}
		return &ponteSendErr{msg: "a ponte não sabe de qual conversa vem este pedido, e o usuário deixou a ponte de um grupo só entre os agentes dele. Nada foi enviado. Não repita: vai falhar de novo. Avise o usuário."}
	}
	msg := fmt.Sprintf("ninguém que você alcança pela ponte responde por %q. O usuário deixou a ponte de alguns agentes só dentro do grupo deles. Nada foi enviado; se era com um deles, avise o usuário e não tente por outro caminho.", target)
	if me.Only != "" {
		msg = fmt.Sprintf("a ponte deste agente só funciona dentro do grupo dele (opção do usuário), e ninguém que ele alcança responde por %q. Nada foi enviado; se era com alguém de fora, avise o usuário e não tente por outro caminho.", target)
	}
	if me.Only != "" && agentGroups.Load().index().waitsIn(me.Only) {
		msg += " Um agente aberto por este grupo ainda está entrando nele: se era com ele, tente de novo em alguns segundos."
	}
	if len(reach) > 0 {
		msg += "\nVocê alcança:\n- " + strings.Join(reach, "\n- ")
	}
	return &ponteSendErr{msg: msg, names: reach}
}

// ---------------------------------------------------------------------------
// o que já estava na ponte quando a opção mudou: fica retido na caixa
// ---------------------------------------------------------------------------

// groupsChanged: um grupo mudou (opção, membros, liberados ou a conversa de alguém).
func (h *ponteHub) groupsChanged() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.regroupLocked()
}

// regroupLocked: retém o que não pode mais ser entregue e solta o que voltou a poder. O
// prazo da mensagem continua correndo.
func (h *ponteHub) regroupLocked() {
	if !ponteGroupsOn() && len(h.retained) == 0 {
		return
	}
	now := map[int64]bool{}
	held, freed := map[string]bool{}, map[string]bool{}
	for to, q := range h.box {
		for i := range q {
			m := &q[i]
			switch {
			case h.msgBarredLocked(m, to):
				now[m.ID] = true
				h.takeBackLocked(m, to)
				if !h.retained[m.ID] {
					held[to] = true
					if t := h.track[m.ID]; t != nil {
						t.Quiet = false // quem mandou é avisado quando ela for entregue ou vencer
					}
				}
			case h.retained[m.ID]:
				freed[to] = true
			}
		}
	}
	if len(held)+len(freed) > 0 {
		h.logLocked("PONTE grupos retidas=%d", len(now))
		h.dirtyLocked()
	}
	h.retained = now
	for id := range held {
		if a := h.agents[id]; a != nil && !freed[id] {
			h.fixWakeLocked(a, false)
		}
	}
	for id := range freed {
		if a := h.agents[id]; a != nil {
			h.fixWakeLocked(a, true)
		}
	}
	if len(freed) > 0 {
		h.kickAllLocked()
	}
}

// takeBackLocked: a mensagem retida volta a "não entregue". O programa atual da ponte
// confere antes de mostrar (ackIDs); um antigo não, e o que já está com ele será lido.
func (h *ponteHub) takeBackLocked(m *ponteBoxMsg, to string) {
	if !m.Got && m.SentAt == 0 {
		return
	}
	a := h.agents[to]
	if a != nil && (a.Ver < 3 || a.transient) {
		return
	}
	if a == nil && m.Got {
		m.Resent = true
	}
	m.Got, m.GotAt, m.SentAt, m.SentPID = false, 0, 0, 0
	if t := h.track[m.ID]; t != nil && (t.State == "entregue" || t.State == "enviada") {
		t.State = "guardada"
	}
	h.dirtyLocked()
}

// holdLocked: o programa do agente tem a mensagem `m` e ia mostrá-la. true = não pode: ele
// a segura (como numa pausa) e a caixa do Studio continua com ela.
func (h *ponteHub) holdLocked(id string, m int64) bool {
	from := h.clientHeld[id][m]
	if t := h.track[m]; t != nil {
		from = t.FromID
	}
	if !h.barredLocked(from, id) {
		delete(h.clientHeld[id], m)
		return false
	}
	if h.clientHeld[id] == nil {
		h.clientHeld[id] = map[int64]string{}
	}
	h.clientHeld[id][m] = from
	for i := range h.box[id] {
		if b := &h.box[id][i]; b.ID == m {
			h.takeBackLocked(b, id)
			if h.retained == nil {
				h.retained = map[int64]bool{}
			}
			h.retained[m] = true
		}
	}
	return true
}

// clientPausedLocked: a pausa como o programa do agente a vê. Enquanto ele segura uma
// mensagem retida pelo grupo, para ele a entrega está pausada: é o que a versão já
// instalada entende, e ela devolve a mensagem quando isto acaba.
func (h *ponteHub) clientPausedLocked(id string) bool {
	if h.pausedLocked(id) {
		return true
	}
	for m, from := range h.clientHeld[id] {
		if h.erased[m] == 0 && h.barredLocked(from, id) {
			return true
		}
	}
	return false
}

func (h *ponteHub) clientPaused(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clientPausedLocked(id)
}

// refLocked: o membro de grupo que o agente `id` da ponte é (vazio = nenhum).
func (h *ponteHub) refLocked(id string) groupRef {
	sess, own := h.sidsLocked(id)
	for _, sid := range []string{sess, own} {
		if ref, ok := groupOfSession(sid); ok {
			return ref
		}
	}
	return groupRef{}
}

// sidsLocked: a sessão atual do agente e a do próprio id ("cc-<sessão>").
func (h *ponteHub) sidsLocked(id string) (sess, own string) {
	if s, ok := strings.CutPrefix(id, "cc-"); ok {
		own, _, _ = strings.Cut(s, "~") // "~": o id de um conflito de sessão
	}
	return h.sessionOfLocked(id), own
}

// ---------------------------------------------------------------------------
// o comando `ponte` rodado pelo próprio agente (ponte_origem.go)
// ---------------------------------------------------------------------------

// caller: o agente que rodou um comando de terminal: o que está ligado com este Claude e cujo
// servidor da ponte é filho dele ("" = nenhum, ou mais de um). Os dois pids têm de bater: o
// mesmo número pode existir em outra distro.
func (h *ponteHub) caller(pid int, procs []int, bin string) string {
	if pid <= 0 {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	out := ""
	for id, a := range h.agents {
		if a.transient || a.claudePID != pid || a.PID <= 0 || a.Bin != bin || !slices.Contains(procs, a.PID) {
			continue
		}
		if out != "" {
			return ""
		}
		out = id
	}
	return out
}

func (h *ponteHub) unsure(id string) bool {
	if !ponteGroupsOn() {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sideLocked(id).Unsure
}

// waitCaller: as não lidas do agente, para o comando que ele mesmo rodou. Também as que o servidor
// dele já recebeu e o modelo ainda não viu. Não tira o lugar do servidor nem gasta o sinal dele.
func (h *ponteHub) waitCaller(ctx context.Context, id string, timeout time.Duration) ([]ponteMsg, error) {
	end := time.Now().Add(timeout)
	for {
		h.mu.Lock()
		if h.agents[id] == nil {
			h.mu.Unlock()
			return nil, errPonteUnknown
		}
		out, now, paused := []ponteMsg{}, h.now().UnixMilli(), h.pausedLocked(id)
		q := h.box[id]
		for i := range q {
			m := &q[i]
			if t := h.track[m.ID]; t != nil && t.pending || paused && !m.fromStudio() || h.msgBarredLocked(m, id) {
				continue
			}
			if m.SentAt == 0 {
				m.SentAt = now // devolvida: a leitura (/ack) a tira da caixa
			}
			out = append(out, m.ponteMsg)
		}
		h.mu.Unlock()
		if len(out) > 0 || !time.Now().Before(end) {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return out, nil
		case <-time.After(min(400*time.Millisecond, time.Until(end)+time.Millisecond)):
		}
	}
}

func (h *ponteHub) callerRead(id string, upto int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cliRead == nil || len(h.cliRead) > 2000 {
		h.cliRead = map[int64]bool{}
	}
	for _, m := range h.box[id] {
		if m.ID <= upto && m.SentAt != 0 {
			h.cliRead[m.ID] = true
		}
	}
}
