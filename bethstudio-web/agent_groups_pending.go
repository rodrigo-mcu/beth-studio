package main

// agent_groups_pending.go — o agente que um membro de um grupo com "Ponte só dentro deste
// grupo" abre pela ponte entra sozinho no mesmo grupo, coordenado por quem o abriu.
//
// A conversa dele só é conhecida quando o Claude sobe e o gancho a registra. Até lá o
// TERMINAL é pendente do grupo, e isso fica gravado em agent-groups.json antes de se digitar
// qualquer coisa nele: se o Studio reiniciar no meio, continua valendo. Enquanto há um
// pendente:
//   - comandar o terminal segue a regra do grupo (hub.pontePaneSide);
//   - uma conversa nova na ponte que ninguém sabe em qual terminal está pode ser a dele, e não
//     fala com ninguém (ponteSideOfSessions). O registro dela em outro terminal a libera;
//   - quem entra no grupo é a conversa registrada NAQUELE terminal, nunca por nome ou pasta.
//
// Não há prazo que libere: o pendente dura até a conversa ser registrada ou o terminal fechar.
// Se demora, quem abriu é avisado (pontePendingLate).
//
// O agente que a PESSOA abre no grupo usa o mesmo lugar guardado, em qualquer grupo e com prazo
// (agent_groups_new.go).

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
)

const (
	// pendingGone: por quanto tempo o terminal tem de estar fechado para o pendente sair. O
	// recém-aberto ainda não está na lista, e o registro de quem fechou pode chegar depois.
	pendingGone = 30 * time.Second
	// pontePendingLate: sem registro depois disto, avisa quem abriu
	pontePendingLate = 2 * time.Minute
)

// groupPending: um lugar guardado no grupo.
type groupPending struct {
	ID     string `json:"id"`
	Opener string `json:"opener"` // o membro que pediu; "" = a pessoa (agent_groups_new.go)
	At     int64  `json:"at"`     // unix ms, antes de o terminal abrir
	// Member: o que já se sabe dele; falta a sessão. Pane -1 = o terminal ainda não abriu
	Member groupMember `json:"member"`
}

func pendingKey(host string, pane int) string { return fmt.Sprintf("%s#%d", host, pane) }

// waitsIn: o grupo fechado tem um terminal pendente?
func (ix *groupIndex) waitsIn(group string) bool {
	for _, g := range ix.pending {
		if g == group {
			return true
		}
	}
	return false
}

func (s *groupStore) seenElsewhere(sid string) bool {
	if s == nil || sid == "" {
		return false
	}
	m := s.elsewhere.Load()
	return m != nil && (*m)[sid]
}

func (s *groupStore) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// dropUnbound: o Studio parou entre guardar o lugar e abrir o terminal; nada foi digitado.
func (d *agentGroupsData) dropUnbound() {
	for i := range d.Groups {
		g := &d.Groups[i]
		g.Pending = slices.DeleteFunc(g.Pending, func(p groupPending) bool { return p.Member.Pane < 0 })
	}
}

// takePending tira o pendente do grupo dele.
func (d *agentGroupsData) takePending(id string) (g *agentGroup, p groupPending, ok bool) {
	for i := range d.Groups {
		g := &d.Groups[i]
		if at := slices.IndexFunc(g.Pending, func(p groupPending) bool { return p.ID == id }); at >= 0 {
			p := g.Pending[at]
			g.Pending = slices.Delete(g.Pending, at, at+1)
			return g, p, true
		}
	}
	return nil, groupPending{}, false
}

// Reserve guarda no grupo do membro `opener` o lugar de um agente que ele vai abrir. "" = o
// grupo deixou de ter a ponte fechada: o agente novo é como qualquer outro.
func (s *groupStore) Reserve(group, opener, name string) (string, error) {
	id := groupNewID("n")
	err := s.mutate(func(d *agentGroupsData) error {
		g := d.group(group)
		if g == nil || !g.BridgeOnly {
			id = ""
			return nil
		}
		if g.member(opener) == nil {
			return errors.New("você não está mais no grupo; nada foi aberto")
		}
		if len(g.Members)+len(g.Pending) >= agMaxMembers {
			return fmt.Errorf("o seu grupo já tem o máximo de %d agentes, e o agente novo entraria nele; nada foi aberto. Avise o usuário", agMaxMembers)
		}
		g.Pending = append(g.Pending, groupPending{ID: id, Opener: opener, At: s.clock().UnixMilli(),
			Member: groupMember{Agent: "claude", Name: name, Pane: -1}})
		return nil
	})
	return id, err
}

// Bind: o terminal do lugar guardado abriu. m: o terminal (lado, shell, pasta, host, número).
func (s *groupStore) Bind(id string, m groupMember) error {
	return s.mutate(func(d *agentGroupsData) error {
		for i := range d.Groups {
			for j := range d.Groups[i].Pending {
				if p := &d.Groups[i].Pending[j]; p.ID == id {
					m.Agent, m.Name = p.Member.Agent, p.Member.Name
					p.Member = m
					if p.Opener == "" { // o prazo conta do terminal aberto; ligar o WSL demora
						p.At = s.clock().UnixMilli()
					}
					return nil
				}
			}
		}
		return errGroupGone
	})
}

// Release desiste do lugar guardado.
func (s *groupStore) Release(id string) {
	_ = s.mutate(func(d *agentGroupsData) error {
		if _, _, ok := d.takePending(id); !ok {
			return errGroupGone // nada a gravar
		}
		return nil
	})
}

// pendingState: o pendente ainda espera? E a conversa de quem o abriu ("" = saiu do grupo).
func (s *groupStore) pendingState(id string) (waiting bool, opener string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.Groups {
		g := &s.d.Groups[i]
		for _, p := range g.Pending {
			if p.ID == id {
				if m := g.member(p.Opener); m != nil {
					opener = m.Session
				}
				return true, opener
			}
		}
	}
	return false, ""
}

// settlePending põe no grupo os pendentes cuja conversa já foi registrada no terminal deles, e
// tira os de terminal fechado. Chamada a cada acompanhamento (Follow) e quando uma conversa
// desconhecida entra na ponte.
func (s *groupStore) settlePending(in groupFollowIn) {
	now := s.clock()
	var list []groupPending
	s.mu.Lock()
	for _, g := range s.d.Groups {
		for _, p := range g.Pending {
			if p.Member.Pane >= 0 {
				list = append(list, p)
			}
		}
	}
	if len(list) == 0 {
		s.dead, s.told = nil, nil
	}
	s.mu.Unlock()
	if len(list) == 0 {
		s.elsewhere.Store(nil)
		return
	}
	mine := map[string]bool{}
	for _, p := range list {
		mine[pendingKey(p.Member.Host, p.Member.Pane)] = true
	}
	for _, p := range list {
		if r, ok := pendingRecord(in, p); ok {
			s.pendingLog(p.ID, s.joinPending(in, p, r))
			continue
		}
		if s.pendingGoneAt(in, p, now) {
			if p.Opener == "" {
				s.lose(p.ID, "O terminal fechou antes de o Claude abrir.")
				continue
			}
			s.logPane("GRUPO o terminal aberto pela ponte fechou sem registrar a conversa pane=%d", p.Member.Pane)
			s.Release(p.ID)
			continue
		}
		if p.Opener == "" {
			if why := p.newLate(in, now, s.opened); why != "" {
				s.lose(p.ID, why)
			}
			continue
		}
		if now.Sub(time.UnixMilli(p.At)) >= pontePendingLate {
			s.pendingLog(p.ID, errors.New("a conversa do agente aberto pela ponte ainda nao foi registrada; ele segue isolado"))
		}
	}
	// as conversas que estão em outro terminal não são de pendente nenhum
	seen := map[string]bool{}
	for _, r := range in.Recs {
		if r.Pane >= 0 && !mine[pendingKey(in.Host, r.Pane)] {
			seen[r.SessionID] = true
		}
	}
	if old := s.elsewhere.Load(); old == nil || !maps.Equal(*old, seen) {
		s.elsewhere.Store(&seen)
		if s.changed != nil && s.index().since > 0 {
			s.changed()
		}
	}
}

// pendingRecord: a conversa registrada no terminal do pendente depois de ele ser pedido. A
// encerrada também vale: ela tem o assunto do grupo e pode ser retomada em outro lugar.
func pendingRecord(in groupFollowIn, p groupPending) (agentRecord, bool) {
	var r agentRecord
	ok := false
	if in.Old != nil { // direto do arquivo: a lista pode ter até 3 s
		r, ok = in.Old(p.Member.Host, p.Member.Pane)
	} else if p.Member.Host == in.Host {
		r, ok = recordAt(in.Recs, p.Member.Pane)
	}
	return r, ok && r.isClaude() && r.Pane == p.Member.Pane && r.Host == p.Member.Host &&
		r.At >= p.At/1000 && agentSessionIDRe.MatchString(r.SessionID)
}

func (s *groupStore) joinPending(in groupFollowIn, p groupPending, r agentRecord) error {
	m := groupMemberFrom(paneSpec{PaneID: p.Member.Pane, Kind: p.Member.Kind, ShellID: p.Member.ShellID, Distro: p.Member.Distro}, r, p.Member.Host)
	if m.Side == "" {
		m.Side = p.Member.Side
	}
	if m.Cwd == "" {
		m.Cwd = p.Member.Cwd
	}
	m.Name, m.NameByBridge = p.Member.Name, p.Opener != "" // na ponte, quem o escolheu foi o agente que abriu
	if p.Member.Host == in.Host {
		m.rename(in, m.Pane)
	}
	joined := false
	err := s.mutate(func(d *agentGroupsData) error {
		g, p, ok := d.takePending(p.ID)
		if !ok {
			return nil // o grupo foi apagado
		}
		for _, x := range d.Groups {
			if slices.ContainsFunc(x.Members, func(o groupMember) bool { return o.Session == m.Session }) {
				return nil // a pessoa já o pôs num grupo: vale a escolha dela
			}
		}
		if err := d.put(g.ID, []groupMember{m}); err != nil {
			return err
		}
		if p.Opener == "" { // o cartão do mapa é o mesmo, no mesmo lugar
			g.Members[len(g.Members)-1].ID = p.ID
		} else if g.member(p.Opener) != nil { // quem abriu pode ter saído do grupo
			g.Members[len(g.Members)-1].Coordinator = p.Opener
		}
		joined = true
		return nil
	})
	if joined && err == nil {
		if p.Opener == "" {
			s.logPane("GRUPO o agente novo entrou no grupo pane=%d", m.Pane)
		} else {
			s.logPane("GRUPO o agente aberto pela ponte entrou no grupo de quem o abriu pane=%d", m.Pane)
		}
	}
	return err
}

// pendingGoneAt: o terminal do pendente fechou há mais de pendingGone?
func (s *groupStore) pendingGoneAt(in groupFollowIn, p groupPending, now time.Time) bool {
	gone := p.Member.Host != in.Host
	if !gone && len(in.Live) > 0 { // lista vazia: o Studio ainda não falou com o host
		gone = !in.Live[p.Member.Pane]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !gone {
		delete(s.dead, p.ID)
		return false
	}
	if s.dead == nil {
		s.dead = map[string]time.Time{}
	}
	if _, ok := s.dead[p.ID]; !ok {
		s.dead[p.ID] = now
	}
	return now.Sub(s.dead[p.ID]) >= pendingGone
}

func (s *groupStore) logPane(format string, pane int) {
	if s.logf != nil {
		s.logf(format, pane)
	}
}

// pendingLog: o mesmo pendente não repete o aviso a cada volta.
func (s *groupStore) pendingLog(id string, err error) {
	if err == nil || s.logf == nil {
		return
	}
	key := id + err.Error()
	s.mu.Lock()
	again := s.told[key]
	if s.told == nil {
		s.told = map[string]bool{}
	}
	s.told[key] = true
	s.mu.Unlock()
	if !again {
		s.logf("GRUPO agente aberto pela ponte: %s", oneLine(err.Error()))
	}
}

// --- a ponte que abre agentes (ponte_comanda.go) -------------------------------

var (
	errPonteSeatWho  = errors.New("a ponte não sabe de qual conversa vem este pedido, e o usuário deixou a ponte de um grupo só entre os agentes dele. Nada foi aberto; use a ferramenta ponte_abrir_agente do próprio agente, ou avise o usuário")
	errPonteSeatSelf = errors.New("você acabou de ser aberto e ainda está entrando no grupo de quem o abriu. Nada foi aberto; tente de novo em alguns segundos")
	errPonteSeatTool = errors.New("a ponte deste agente só funciona dentro do grupo dele (opção do usuário), o agente novo entraria nesse grupo, e por enquanto só o Claude Code entra em grupos. Nada foi aberto; use ferramenta claude ou avise o usuário")
	errPonteSeatHost = errors.New("o Studio ainda não reconheceu o host dos terminais, e sem isso o agente novo não entraria no seu grupo. Nada foi aberto; tente de novo em alguns segundos")
)

// ponteCmdSeat: o lugar do agente novo no grupo de quem pede. nil sem erro = quem pede não é de
// um grupo de ponte fechada (um liberado de fora também não): abre como sempre.
func (h *hub) ponteCmdSeat(cl ponteCaller, tool, name string) (*ponteCmdSeat, error) {
	if !ponteGroupsOn() {
		return nil, nil
	}
	me, ref := h.ponteCmdWho(cl)
	switch {
	case me.Unsure:
		return nil, errPonteSeatWho
	case me.Only == "":
		return nil, nil
	case ref.MemberID == "":
		return nil, errPonteSeatSelf
	case tool != "claude":
		return nil, errPonteSeatTool
	case settings.hostID() == "":
		return nil, errPonteSeatHost
	}
	store := agentGroups.Load()
	id, err := store.Reserve(ref.GroupID, ref.MemberID, name)
	if err != nil || id == "" {
		return nil, err
	}
	return &ponteCmdSeat{
		cancel: func() { store.Release(id) },
		bind: func(pane int, shell, side, distro, cwd string) error {
			m := groupMember{Side: side, Kind: shell, ShellID: shell, Distro: distro, Cwd: cwd, Host: settings.hostID(), Pane: pane}
			if side == "wsl" {
				m.Kind, m.ShellID = "wsl", "wsl.default"
			} else if shell == "sh" { // fora do Windows (ponteCmdSpawn)
				if ss := h.shellsList(); len(ss) > 0 {
					m.ShellID = ss[0].ID
				}
			}
			if err := store.Bind(id, m); err != nil && !errors.Is(err, errGroupGone) {
				return err // grupo apagado agora: o agente novo é como qualquer outro
			}
			time.AfterFunc(pontePendingLate, func() { pontePendingWarn(store, id, pane) })
			return nil
		},
		joined: func() bool {
			h.groupFollow(store)
			waiting, _ := store.pendingState(id)
			return !waiting
		},
	}, nil
}

// pontePendingWarn avisa quem abriu que o agente continua sem conversa registrada.
func pontePendingWarn(store *groupStore, id string, pane int) {
	waiting, opener := store.pendingState(id)
	if !waiting || opener == "" {
		return
	}
	_, _ = ponte.sendFromStudio("cc-"+opener, fmt.Sprintf("O agente que você abriu no terminal #%d ainda não entrou no seu grupo: a conversa dele não foi registrada. "+
		"Ele pode estar esperando uma confirmação na tela (veja com ponte_ler_tela), ou o registro de sessões do Claude pode estar desligado. "+
		"Enquanto isso ninguém fala com ele pela ponte; você pode ler a tela dele, escrever nele e fechá-lo.", pane))
}
