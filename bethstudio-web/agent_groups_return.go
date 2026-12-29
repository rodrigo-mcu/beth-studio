package main

// agent_groups_return.go — o agente que saiu e voltou numa conversa NOVA retoma o lugar dele no
// grupo pelo nome (decisão do Rodrigo, 2026-12-29).
//
// Follow segue a conversa; um Claude aberto do zero é outra, e o membro ficava fechado. Quando a
// conversa de um membro (ou liberado) não está mais aberta e um Claude vivo tem o mesmo nome, ele
// fica com o mesmo membro: id, coordenador, coordenados, lugar no mapa e liberações. A conversa
// antiga vai para Prev e continua reconhecida.
//
// Só vale o nome que a PESSOA deu ao terminal, à aba ou à sessão (Given). Na dúvida nada muda, e
// o motivo vai uma vez para o log.

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// agMaxRemoved: quantas conversas tiradas à mão cada grupo lembra.
const agMaxRemoved = 200

var groupGenericNameRe = regexp.MustCompile(`^(claude( code)?|agente?|terminal|aba|tab|janela|shell|(windows )?powershell|pwsh|cmd|prompt( de comando)?|command prompt|(git )?bash|zsh|sh|wsl2?|linux|windows|sem nome|nov[ao]( aba| terminal)?)?\s*#?\d*$`)

// groupNameKey: o nome para comparar; "" = vazio ou genérico, não identifica ninguém.
func groupNameKey(name, distro string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	if groupGenericNameRe.MatchString(k) || strings.EqualFold(k, distro) {
		return ""
	}
	return k
}

// rename: o nome que o agente mostra agora. O nome que veio da ponte continua sendo dela mesmo
// depois de virar o nome do terminal ("Abrir grupo").
func (m *groupMember) rename(in groupFollowIn, pane int) {
	if in.Name == nil {
		return
	}
	if n := strings.TrimSpace(in.Name(pane, m.Session)); n != "" && (n != m.Name || !m.NameByBridge) {
		m.Name, m.NameByBridge = n, in.Given != nil && in.Given(pane, m.Session) == ""
	}
}

// forget lembra que a pessoa tirou este agente do grupo.
func (g *agentGroup) forget(m groupMember) {
	g.Removed = append(append(slices.Clone(g.Removed), m.Prev...), m.Session)
	if n := len(g.Removed); n > agMaxRemoved {
		g.Removed = g.Removed[n-agMaxRemoved:]
	}
}

// welcome: a pessoa o pôs de novo.
func (g *agentGroup) welcome(sid string) {
	g.Removed = slices.DeleteFunc(g.Removed, func(x string) bool { return x == sid })
}

// groupSeat: o lugar de um agente em um grupo, como membro ou liberado.
type groupSeat struct {
	group string
	guest bool
	m     groupMember
}

func (s groupSeat) knows(sid string) bool {
	return s.m.Session == sid || slices.Contains(s.m.Prev, sid)
}

// sameAgent: a mesma conversa em dois lugares (membro de um grupo e liberado em outro).
func (s groupSeat) sameAgent(o groupSeat) bool { return s.knows(o.m.Session) || o.knows(s.m.Session) }

// returnByName: chamada no fim de Follow, já com as conversas de agora.
func (s *groupStore) returnByName(in groupFollowIn) (bool, error) {
	if in.Given == nil || len(in.Live) == 0 { // lista vazia: o Studio ainda não falou com o host
		return false, nil
	}
	now := s.clock().Unix()
	open := map[string]agentRecord{}
	for _, r := range in.Recs {
		if x, ok := openIn(in.Recs, in.Live, r.SessionID); ok {
			open[r.SessionID] = x
		}
	}
	d := s.Snapshot()
	var all []groupSeat
	pending := map[int]bool{}
	for _, g := range d.Groups {
		for _, m := range g.Members {
			all = append(all, groupSeat{g.ID, false, m})
		}
		for _, m := range g.Guests {
			all = append(all, groupSeat{g.ID, true, m})
		}
		for _, p := range g.Pending {
			if p.Member.Host == in.Host {
				pending[p.Member.Pane] = true
			}
		}
	}

	key := func(name string, m groupMember) string {
		n := groupNameKey(name, m.Distro)
		if n == "" {
			return ""
		}
		return m.Side + "|" + strings.ToLower(m.Distro) + "|" + n
	}
	seats, vacant := map[string][]groupSeat{}, map[string]bool{}
	names := map[string]bool{} // só o nome, para não procurar o lugar de quem não interessa
	var left []groupSeat       // saíram agora: grava quando
	s.mu.Lock()
	seen := map[string]int64{}
	for i := range all {
		x := &all[i]
		_, is := open[x.m.Session]
		if is {
			seen[x.m.Session] = now
		} else if at, ok := s.seen[x.m.Session]; ok {
			seen[x.m.Session] = at
		}
		k := key(x.m.Name, x.m)
		if k == "" || x.m.NameByBridge {
			continue
		}
		if !is {
			vacant[k], names[groupNameKey(x.m.Name, x.m.Distro)] = true, true
			if x.m.Host == in.Host && x.m.Left == 0 {
				if r, ok := recordAt(in.Recs, x.m.Pane); ok && r.SessionID == x.m.Session && r.Ended > 0 {
					x.m.Left = r.Ended
				} else {
					if x.m.Left = seen[x.m.Session]; x.m.Left == 0 {
						x.m.Left = now
					}
					left = append(left, *x)
				}
			}
		}
		seats[k] = append(seats[k], *x)
	}
	s.seen = seen
	s.mu.Unlock()

	type arrival struct {
		r agentRecord
		m groupMember
	}
	live := map[string][]arrival{}
	if len(vacant) > 0 {
		for _, r := range open {
			given := in.Given(r.Pane, r.SessionID)
			if !names[groupNameKey(given, "")] {
				continue
			}
			m, ok := groupMember{Side: r.Side, Cwd: r.Cwd, Session: r.SessionID, SessionAt: r.At, Host: in.Host, Pane: r.Pane}, true
			if in.Place != nil {
				m, ok = in.Place(r)
			}
			if k := key(given, m); ok && k != "" {
				live[k] = append(live[k], arrival{r, m})
			}
		}
	}

	var back []groupSeat // o lugar como estava; to: como fica
	to := map[string]groupMember{}
	for k := range vacant {
		mine, l := seats[k], live[k]
		sid := "" // quem chegou: um Claude com este nome que não é a conversa de agora de ninguém
		for _, a := range l {
			if n := a.r.SessionID; (sid == "" || n < sid) && !slices.ContainsFunc(all, func(x groupSeat) bool { return x.m.Session == n }) {
				sid = n
			}
		}
		if sid == "" {
			continue
		}
		skip := func(why string) { s.returnLog(sid, why) }
		if slices.ContainsFunc(mine, func(x groupSeat) bool { return !x.sameAgent(mine[0]) }) {
			skip("ha dois agentes nos grupos com o mesmo nome")
			continue
		}
		if len(l) > 1 {
			skip("ha dois Claudes abertos com o mesmo nome")
			continue
		}
		a := l[0]
		old := false // é uma conversa que este mesmo agente já teve
		other := false
		for _, x := range all {
			if x.knows(sid) {
				if x.sameAgent(mine[0]) {
					old = true
				} else {
					other = true
				}
			}
		}
		if other || pending[a.r.Pane] {
			skip("o Claude com o mesmo nome ja esta em um grupo")
			continue
		}
		here := false // outra conversa dele continua aberta
		for o := range open {
			here = here || o != sid && slices.ContainsFunc(mine, func(x groupSeat) bool { return x.knows(o) })
		}
		if here {
			continue
		}
		if !old && a.r.Source != "startup" && a.r.Source != "resume" {
			skip("nao se sabe quando o Claude com o mesmo nome abriu") // /clear: podia já estar ali
			continue
		}
		for _, x := range mine {
			if x.m.Session == sid {
				continue
			}
			if !old && x.m.Host == in.Host && a.r.At < x.m.Left {
				skip("o Claude com o mesmo nome ja estava aberto antes de o agente sair")
				continue
			}
			if slices.Contains(d.group(x.group).Removed, sid) {
				skip("a pessoa tirou do grupo o Claude com o mesmo nome")
				continue
			}
			if in.Held != nil {
				if why := in.Held(x.m, a.r.Pane); why != "" {
					skip("a conversa anterior ainda pode voltar (" + why + ")")
					continue
				}
			}
			m := x.m
			m.Prev = append(slices.DeleteFunc(slices.Clone(m.Prev), func(p string) bool { return p == sid }), m.Session)
			if n := len(m.Prev); n > agMaxPrev {
				m.Prev = m.Prev[n-agMaxPrev:]
			}
			m.Session, m.SessionAt, m.Profile = sid, a.r.At, claudeProfileDir(a.r.Profile)
			m.Host, m.Pane, m.Left = in.Host, a.r.Pane, 0
			if a.m.Kind != "" {
				m.Kind, m.ShellID = a.m.Kind, a.m.ShellID
			}
			if a.r.Cwd != "" {
				m.Cwd = a.r.Cwd
			}
			m.rename(in, a.r.Pane)
			back, to[x.group+x.m.ID] = append(back, x), m
		}
	}
	if len(back)+len(left) == 0 {
		return false, nil
	}
	var done []groupMember
	err := s.mutate(func(d *agentGroupsData) error {
		at := func(x groupSeat) *groupMember {
			g := d.group(x.group)
			if g == nil {
				return nil
			}
			l := g.Members
			if x.guest {
				l = g.Guests
			}
			if m := findMember(l, x.m.ID); m != nil && m.Session == x.m.Session {
				return m
			}
			return nil // mudou enquanto se lia
		}
		for _, x := range left {
			if m := at(x); m != nil {
				m.Left = x.m.Left
			}
		}
		for _, x := range back {
			if m := at(x); m != nil {
				n := to[x.group+x.m.ID]
				n.Coordinator = m.Coordinator
				*m = n
				done = append(done, n)
			}
		}
		return nil
	})
	if err == nil && s.logf != nil {
		for _, m := range done {
			s.logf("GRUPO o agente voltou em outra conversa, pelo nome pane=%d %s -> %s", m.Pane, shortID(m.Prev[len(m.Prev)-1]), shortID(m.Session))
		}
	}
	return err == nil, err
}

// returnLog: por que o Claude `sid` não tomou o lugar, uma vez por motivo.
func (s *groupStore) returnLog(sid, why string) {
	s.mu.Lock()
	again := s.toldBack[sid+why]
	if len(s.toldBack) > 500 || s.toldBack == nil {
		s.toldBack = map[string]bool{}
	}
	s.toldBack[sid+why] = true
	s.mu.Unlock()
	if !again && s.logf != nil {
		s.logf("GRUPO o lugar do agente que saiu ficou como estava: %s sessao=%s", why, shortID(sid))
	}
}

// --- no Studio ---------------------------------------------------------------

// groupHeldBy: a conversa deste membro ainda pode voltar sozinha ou por um clique pendente? ""
// = não. O que está guardado para o próprio terminal `pane` não conta: a pessoa já abriu outra
// conversa ali.
func (h *hub) groupHeldBy(m groupMember, pane int) string {
	if st, _ := h.groupPlace(m); st != "" {
		return st
	}
	if h.groups != nil {
		if j, ok := h.groups.Job(m.ID); ok && j.busy() {
			return "abrindo o grupo"
		}
	}
	if h.pausa != nil && h.pausa.activeNow() {
		return "pausa combinada"
	}
	h.mu.Lock()
	offers := slices.Clone(h.resumeList)
	h.mu.Unlock()
	if h.resumeQ != nil {
		offers = append(offers, h.resumeQ.WaitingFor(settings.hostID())...)
	}
	if slices.ContainsFunc(offers, func(o resumeOffer) bool { return o.SessionID == m.Session && o.PaneID != pane }) {
		return "retomada oferecida"
	}
	if h.restore != nil && h.restore.mayBring(settings.hostID(), m.Session) {
		return "restauracao"
	}
	return ""
}

// mayBring: a restauração está em curso, ainda não decidiu, ou guarda um terminal desta conversa.
func (c *restoreCoordinator) mayBring(host, sid string) bool {
	has := func(l []paneSpec) bool {
		return slices.ContainsFunc(l, func(s paneSpec) bool { return s.Resume != nil && s.Resume.SessionID == sid })
	}
	c.mu.Lock()
	busy := c.running || c.held || c.pendFrozen || c.wsl.checking || c.decided != host ||
		has(c.wsl.pending) || has(c.wsl.late) || has(c.saved.specs)
	c.mu.Unlock()
	return busy || slices.ContainsFunc(c.holds.list(), func(p restorePending) bool { return has([]paneSpec{p.Spec}) })
}

// groupPlaceOf: o terminal deste registro, como um membro o guarda. false = ainda não está na lista.
func (h *hub) groupPlaceOf(host string) func(agentRecord) (groupMember, bool) {
	var specs []paneSpec
	return func(r agentRecord) (groupMember, bool) {
		if specs == nil {
			specs = h.haveSpecs()
		}
		for _, s := range specs {
			if s.PaneID == r.Pane {
				return groupMemberFrom(s, r, host), true
			}
		}
		return groupMember{}, false
	}
}

// groupFollowNew: uma conversa desconhecida entrou na ponte, ou alguém vai enviar com um grupo
// de ponte fechada. Lê os registros agora: com a lista
// de até 3 s atrás, um agente que voltou falaria com quem é de fora até a próxima passada.
func (h *hub) groupFollowNew(store *groupStore) {
	agentRecCache.mu.Lock()
	agentRecCache.at = time.Time{}
	agentRecCache.mu.Unlock()
	h.groupFollow(store)
}

// groupNameGiven: como groupAgentName, só com o que a pessoa deu.
func groupNameGiven(names map[string]*PaneName, host string, pane int, sid string) string {
	if n := groupPaneName(names, host, pane); n != "" {
		return n
	}
	return sessionNames.Given(sid)
}
