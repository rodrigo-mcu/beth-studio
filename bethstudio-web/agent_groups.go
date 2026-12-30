package main

// agent_groups.go — grupos de agentes: o cadastro (<dados>\agent-groups.json) e o
// acompanhamento da conversa de cada agente. Abrir o grupo: agent_groups_open.go; rotas:
// agent_groups_api.go. Decisões: docs/superpowers/specs/2026-12-29-grupos-de-agentes-design.md.
//
// O agente é a CONVERSA (a sessão do Claude), não o terminal, cujo número muda a cada
// host. A conversa troca de id durante o uso (/clear, /resume, retomada com id novo), então
// o membro guarda também o terminal onde ela foi vista por último: quando o registro
// daquele terminal (agent_resume.go) passa a mostrar outra sessão, o membro vai junto. Um
// Claude novo aberto depois ("startup") não é continuação: só fica com o lugar do membro pelo
// nome que a pessoa deu (agent_groups_return.go).
//
// Cada conversa está em um grupo só. Nada da conversa é gravado aqui.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	agentGroupsFile    = "agent-groups.json"
	agentGroupsVersion = 1
	agMaxGroups        = 50
	agMaxMembers       = 60
	agNameMax          = 60
	agMaxPrev          = 8
)

// groupMember: um agente do grupo e o que é preciso para reabri-lo.
type groupMember struct {
	ID    string `json:"id"`
	Agent string `json:"agent"` // "claude"
	Name  string `json:"name,omitempty"`
	// NameByBridge: quem escolheu o nome foi um agente, pela ponte; não serve para reconhecê-lo
	NameByBridge bool   `json:"name_by_bridge,omitempty"`
	Side         string `json:"side"` // windows | wsl
	// Kind e ShellID: o shell do terminal (paneSpec)
	Kind    string `json:"kind"`
	ShellID string `json:"shell_id"`
	Distro  string `json:"distro,omitempty"`
	// Cwd: a pasta em que a conversa começou; `claude --resume` só a acha a partir dela
	Cwd     string `json:"cwd"`
	Session string `json:"session"`
	// SessionAt: unix (s) do registro que deu Session; registro mais velho não a troca
	SessionAt int64 `json:"session_at"`
	// Prev: ids que esta mesma conversa já teve, o mais novo por último (groupOfSession)
	Prev    []string `json:"previous_sessions,omitempty"`
	Profile string   `json:"profile,omitempty"` // CLAUDE_CONFIG_DIR, se não é o padrão
	// Coordinator: o id do membro que coordena este ("" = ninguém)
	Coordinator string `json:"coordinator,omitempty"`
	// Host e Pane: onde a conversa foi vista por último (Pane -1 = o terminal é de outro agora)
	Host string `json:"host,omitempty"`
	Pane int    `json:"pane"`
	// Left: unix (s) de quando a conversa deixou de estar aberta neste Host (0 = aberta, ou não se sabe)
	Left int64 `json:"left_at,omitempty"`
}

type agentGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	// BridgeOnly: a ponte só funciona dentro deste grupo (ponte_grupos.go). Ausente = desligado.
	BridgeOnly bool `json:"bridge_only,omitempty"`
	// Guests: agentes de fora que a pessoa liberou para falar com o grupo quando BridgeOnly
	// está ligado. São acompanhados pela conversa, como os membros, e podem ser de outro grupo.
	Guests  []groupMember `json:"bridge_guests,omitempty"`
	Members []groupMember `json:"members"`
	// Pending: agentes abertos por um membro pela ponte, ou pela pessoa aqui, cuja conversa ainda não é conhecida
	// (agent_groups_pending.go)
	Pending []groupPending `json:"bridge_pending,omitempty"`
	// Removed: conversas que a pessoa tirou do grupo; não voltam pelo nome
	Removed []string `json:"removed_sessions,omitempty"`
}

type agentGroupsData struct {
	Version int          `json:"version"`
	Groups  []agentGroup `json:"groups"`
}

func (d agentGroupsData) clone() agentGroupsData {
	out := agentGroupsData{Version: d.Version, Groups: make([]agentGroup, len(d.Groups))}
	for i, g := range d.Groups {
		g.Members = append([]groupMember{}, g.Members...)
		g.Guests = append([]groupMember(nil), g.Guests...)
		g.Pending = append([]groupPending(nil), g.Pending...)
		g.Removed = append([]string(nil), g.Removed...)
		for _, l := range [][]groupMember{g.Members, g.Guests} {
			for j := range l {
				l[j].Prev = append([]string(nil), l[j].Prev...)
			}
		}
		out.Groups[i] = g
	}
	return out
}

func (d *agentGroupsData) group(id string) *agentGroup {
	for i := range d.Groups {
		if d.Groups[i].ID == id {
			return &d.Groups[i]
		}
	}
	return nil
}

func (g *agentGroup) member(id string) *groupMember { return findMember(g.Members, id) }

func findMember(l []groupMember, id string) *groupMember {
	for i := range l {
		if l[i].ID == id {
			return &l[i]
		}
	}
	return nil
}

// groupRef: o grupo de um agente, para quem só precisa saber isso.
type groupRef struct {
	GroupID    string
	GroupName  string
	MemberID   string
	BridgeOnly bool
	// Current: é a conversa de agora do membro (false = um id que ela já teve)
	Current bool
}

// groupIndex: o que se consulta por sessão. Imutável; cada mudança publica outro.
type groupIndex struct {
	refs map[string]groupRef // sessão -> grupo
	// só dos grupos com a ponte fechada: sessão -> grupos que a liberaram, e as pastas dos
	// membros ("lado|pasta")
	guests map[string][]string
	dirs   map[string]bool
	only   bool // há grupo com a ponte fechada
	// terminais pendentes dos grupos fechados ("host#terminal" -> grupo) e quando o mais
	// antigo foi pedido (unix ms; 0 = nenhum)
	pending map[string]string
	since   int64
}

var noGroups = &groupIndex{}

type groupStore struct {
	path string
	mu   sync.Mutex
	d    agentGroupsData
	bad  error // o arquivo existe e não deu para ler: nada é gravado por cima
	idx  atomic.Pointer[groupIndex]
	// changed: chamado sem trava depois de uma mudança, quando há ou havia ponte fechada
	changed func()
	// settled: terminais de hosts antigos já conferidos neste Studio (o registro não muda mais)
	settled map[string]bool
	logf    func(format string, args ...any)
	// elsewhere: enquanto há pendentes, as conversas que o registro mostra em outro terminal
	elsewhere atomic.Pointer[map[string]bool]
	// dead: pendente -> desde quando o terminal dele não existe; told: o que já foi ao log
	dead map[string]time.Time
	told map[string]bool
	// seen: conversa -> última vez vista aberta; toldBack: ver returnLog (agent_groups_return.go)
	seen     map[string]int64
	toldBack map[string]bool
	lost     []groupLost      // agentes novos que não subiram (agent_groups_new.go)
	opened   time.Time        // quando este Studio leu o cadastro
	now      func() time.Time // nil = time.Now
}

// agentGroups: o cadastro do Studio; nil nos modos sem supervisor.
var agentGroups atomic.Pointer[groupStore]

// groupOfSession: o grupo do agente desta sessão. Não lê disco nem toma trava: pode ser
// chamada a cada mensagem da ponte. Vale também para os ids que a conversa já teve, porque o
// servidor da ponte de um Claude guarda o id com que ele abriu, mesmo depois de um /clear.
func groupOfSession(sid string) (groupRef, bool) { return agentGroups.Load().Of(sid) }

func (s *groupStore) Of(sid string) (groupRef, bool) {
	r, ok := s.index().refs[sid]
	return r, ok && sid != ""
}

func (s *groupStore) index() *groupIndex {
	if s != nil {
		if ix := s.idx.Load(); ix != nil {
			return ix
		}
	}
	return noGroups
}

// Any: há algum grupo? (sem trava)
func (s *groupStore) Any() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Groups) > 0
}

func openGroupStore(path string, logf func(string, ...any)) *groupStore {
	s := &groupStore{path: path, d: agentGroupsData{Version: agentGroupsVersion}, settled: map[string]bool{}, logf: logf, opened: time.Now()}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		s.bad = err
	default:
		usable := func(b []byte) bool { return json.Unmarshal(stripBOM(b), new(agentGroupsData)) == nil }
		if !usable(b) {
			bak, ok := recoverOrKeep(path, errors.New("ilegível"), usable)
			if !ok {
				s.bad = errors.New("ilegível")
				break
			}
			b = bak
		}
		var d agentGroupsData
		if err := json.Unmarshal(stripBOM(b), &d); err != nil {
			s.bad = err
			break
		}
		if d.Version > agentGroupsVersion {
			s.bad = fmt.Errorf("gravado por um Beth Studio mais novo (versão %d)", d.Version)
			break
		}
		s.d = d.clone()
		s.d.Version = agentGroupsVersion
		s.d.dropUnbound()
	}
	s.reindexLocked()
	return s
}

func (s *groupStore) reindexLocked() {
	m := map[string]groupRef{}
	// primeiro os ids antigos; a conversa de agora de alguém sempre vale mais
	for _, current := range []bool{false, true} {
		for _, g := range s.d.Groups {
			for _, x := range g.Members {
				ref := groupRef{GroupID: g.ID, GroupName: g.Name, MemberID: x.ID, BridgeOnly: g.BridgeOnly, Current: current}
				if current {
					m[x.Session] = ref
					continue
				}
				for _, p := range x.Prev {
					m[p] = ref
				}
			}
		}
	}
	ix := &groupIndex{refs: m, guests: map[string][]string{}, dirs: map[string]bool{}, pending: map[string]string{}}
	defer s.idx.Store(ix)
	for _, g := range s.d.Groups {
		if !g.BridgeOnly {
			continue
		}
		ix.only = true
		for _, x := range g.Members {
			ix.dirs[x.Side+"|"+ponteCwdKey(x.Cwd)] = true
		}
		for _, p := range g.Pending {
			if p.Member.Pane < 0 {
				continue // o terminal ainda não abriu
			}
			ix.pending[pendingKey(p.Member.Host, p.Member.Pane)] = g.ID
			ix.dirs[p.Member.Side+"|"+ponteCwdKey(p.Member.Cwd)] = true
			if ix.since == 0 || p.At < ix.since {
				ix.since = p.At
			}
		}
		for _, x := range g.Guests {
			for _, sid := range append([]string{x.Session}, x.Prev...) {
				if !slices.Contains(ix.guests[sid], g.ID) {
					ix.guests[sid] = append(ix.guests[sid], g.ID)
				}
			}
		}
	}
	if !ix.only {
		return
	}
	// uma conversa pode ser membro de um grupo e liberada em outro, e só um dos dois ter visto
	// a troca de sessão: o id antigo vale o mesmo que o de agora nos dois
	for _, g := range s.d.Groups {
		for _, x := range append(slices.Clone(g.Members), g.Guests...) {
			for _, p := range x.Prev {
				if ref, ok := m[x.Session]; ok {
					if _, has := m[p]; !has {
						ref.Current = false
						m[p] = ref
					}
				}
				if l := ix.guests[x.Session]; len(ix.guests[p]) == 0 && len(l) > 0 {
					ix.guests[p] = l
				}
			}
		}
	}
}

// Snapshot: cópia do cadastro.
func (s *groupStore) Snapshot() agentGroupsData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.clone()
}

// Member: cópia do membro como está agora.
func (s *groupStore) Member(group, id string) (groupMember, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.d.group(group); g != nil {
		if m := g.member(id); m != nil {
			return *m, true
		}
	}
	return groupMember{}, false
}

// mutate muda uma cópia, grava e só então a põe em uso: se a gravação falhar, a tela e o
// disco continuam iguais.
func (s *groupStore) mutate(f func(d *agentGroupsData) error) error {
	was := s.index().only
	err := s.mutateLocking(f)
	if err == nil && s.changed != nil && (was || s.index().only) {
		s.changed()
	}
	return err
}

func (s *groupStore) mutateLocking(f func(d *agentGroupsData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bad != nil {
		return fmt.Errorf("não consegui ler os grupos gravados (%s: %v); nada foi alterado", agentGroupsFile, s.bad)
	}
	d := s.d.clone()
	if err := f(&d); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if err := writeDurableWithBackup(s.path, b); err != nil {
		return fmt.Errorf("não consegui gravar os grupos: %w", err)
	}
	s.d = d
	s.reindexLocked()
	return nil
}

var (
	errGroupGone  = errors.New("este grupo não existe mais")
	errMemberGone = errors.New("este agente não está mais no grupo")
)

func cleanGroupName(name string) (string, error) {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, name)), " ")
	if name == "" {
		return "", errors.New("dê um nome ao grupo")
	}
	if utf8.RuneCountInString(name) > agNameMax {
		return "", fmt.Errorf("nome grande demais (até %d letras)", agNameMax)
	}
	return name, nil
}

func (d *agentGroupsData) nameTaken(name, except string) bool {
	for _, g := range d.Groups {
		if g.ID != except && strings.EqualFold(g.Name, name) {
			return true
		}
	}
	return false
}

func groupNewID(prefix string) string { return prefix + randomToken()[:12] }

// Create cria o grupo, já com os agentes escolhidos.
func (s *groupStore) Create(name string, members []groupMember, now time.Time) (string, error) {
	name, err := cleanGroupName(name)
	if err != nil {
		return "", err
	}
	id := groupNewID("g")
	err = s.mutate(func(d *agentGroupsData) error {
		if len(d.Groups) >= agMaxGroups {
			return fmt.Errorf("limite de %d grupos", agMaxGroups)
		}
		if d.nameTaken(name, "") {
			return errors.New("já há um grupo com esse nome")
		}
		d.Groups = append(d.Groups, agentGroup{ID: id, Name: name, CreatedAt: now.Unix(), Members: []groupMember{}})
		return d.put(id, members)
	})
	return id, err
}

// SetBridgeOnly liga ou desliga "Ponte só dentro deste grupo". Os liberados ficam guardados.
func (s *groupStore) SetBridgeOnly(id string, on bool) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		g.BridgeOnly = on
		return nil
	})
}

// Allow libera agentes de fora para falar com o grupo.
func (s *groupStore) Allow(id string, guests []groupMember) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		for _, m := range guests {
			if !agentSessionIDRe.MatchString(m.Session) {
				return errors.New("não sei qual é a conversa deste agente")
			}
			g.welcome(m.Session)
			same := func(x groupMember) bool { return x.Session == m.Session }
			if slices.ContainsFunc(g.Members, same) || slices.ContainsFunc(g.Guests, same) {
				continue
			}
			if len(g.Guests) >= agMaxMembers {
				return fmt.Errorf("limite de %d agentes de fora por grupo", agMaxMembers)
			}
			m.ID, m.Coordinator, m.Prev = groupNewID("l"), "", nil
			g.Guests = append(g.Guests, m)
		}
		return nil
	})
}

func (s *groupStore) Disallow(id, guest string) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		if x := findMember(g.Guests, guest); x != nil {
			g.forget(*x)
		}
		n := len(g.Guests)
		g.Guests = slices.DeleteFunc(g.Guests, func(x groupMember) bool { return x.ID == guest })
		if len(g.Guests) == n {
			return errors.New("este agente não está mais entre os liberados")
		}
		return nil
	})
}

func (s *groupStore) Rename(id, name string) error {
	name, err := cleanGroupName(name)
	if err != nil {
		return err
	}
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		if d.nameTaken(name, id) {
			return errors.New("já há um grupo com esse nome")
		}
		g.Name = name
		return nil
	})
}

// Delete apaga só o cadastro: terminais e conversas ficam.
func (s *groupStore) Delete(id string) error {
	return s.mutate(func(d *agentGroupsData) error {
		for i := range d.Groups {
			if d.Groups[i].ID == id {
				d.Groups = append(d.Groups[:i:i], d.Groups[i+1:]...)
				return nil
			}
		}
		return errGroupGone
	})
}

func (s *groupStore) Add(id string, members []groupMember) error {
	return s.mutate(func(d *agentGroupsData) error { return d.put(id, members) })
}

// put põe os agentes no grupo e os tira de onde estavam (um agente, um grupo).
func (d *agentGroupsData) put(id string, members []groupMember) error {
	for _, m := range members {
		if d.group(id) == nil {
			return errGroupGone
		}
		if !agentSessionIDRe.MatchString(m.Session) {
			return errors.New("não sei qual é a conversa deste agente")
		}
		d.group(id).welcome(m.Session)
		already := false
		for i := range d.Groups {
			g := &d.Groups[i]
			for _, x := range g.Members {
				if x.Session != m.Session {
					continue
				}
				if g.ID == id {
					already = true
				} else {
					g.drop(x.ID)
				}
				break
			}
		}
		if already {
			continue
		}
		g := d.group(id)
		if len(g.Members)+len(g.Pending) >= agMaxMembers {
			return fmt.Errorf("limite de %d agentes por grupo", agMaxMembers)
		}
		m.ID, m.Coordinator, m.Prev = groupNewID("a"), "", nil
		g.Members = append(g.Members, m)
		g.Guests = slices.DeleteFunc(g.Guests, func(x groupMember) bool { return x.Session == m.Session })
	}
	return nil
}

// drop tira o membro; quem ele coordenava fica sem coordenador.
func (g *agentGroup) drop(id string) bool {
	kept := make([]groupMember, 0, len(g.Members))
	for _, m := range g.Members {
		if m.ID == id {
			continue
		}
		if m.Coordinator == id {
			m.Coordinator = ""
		}
		kept = append(kept, m)
	}
	gone := len(kept) != len(g.Members)
	g.Members = kept
	return gone
}

func (s *groupStore) Remove(id, member string) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		x := g.member(member)
		if x == nil {
			return errMemberGone
		}
		g.forget(*x)
		g.drop(member)
		return nil
	})
}

// SetCoordinator: quem coordena o membro ("" = ninguém). Não aceita volta (A coordena B
// que coordena A).
func (s *groupStore) SetCoordinator(id, member, coord string) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		m := g.member(member)
		if m == nil {
			return errMemberGone
		}
		for at, n := coord, 0; at != ""; n++ {
			up := g.member(at)
			if up == nil {
				return errMemberGone
			}
			if at == member || n > len(g.Members) {
				return errors.New("um agente não pode coordenar a si mesmo, nem por meio de outro")
			}
			at = up.Coordinator
		}
		m.Coordinator = coord
		return nil
	})
}

// Placed: "Abrir grupo" pôs a conversa neste terminal.
func (s *groupStore) Placed(id, member, sid, host string, pane int, now time.Time) error {
	return s.mutate(func(d *agentGroupsData) error {
		g := d.group(id)
		if g == nil {
			return errGroupGone
		}
		m := g.member(member)
		if m == nil || m.Session != sid {
			return errMemberGone
		}
		m.Host, m.Pane, m.SessionAt, m.Left = host, pane, now.Unix(), 0
		return nil
	})
}

// --- acompanhar a conversa ---------------------------------------------------

// groupFollowIn: o que se sabe agora dos terminais.
type groupFollowIn struct {
	Host string
	Recs []agentRecord // deste host
	Live map[int]bool
	// Old: o registro de um terminal de outro host (o que caiu)
	Old func(host string, pane int) (agentRecord, bool)
	// Name: o nome do terminal ou da sessão ("" = nenhum)
	Name func(pane int, sid string) string
	// Given, Place e Held: a volta pelo nome (agent_groups_return.go). Given: só o nome dado pela
	// pessoa; Place: o terminal de um registro; Held: por que a conversa do membro ainda pode voltar
	Given func(pane int, sid string) string
	Place func(r agentRecord) (groupMember, bool)
	Held  func(m groupMember, pane int) string
	// Agent: o agente visto no terminal e quando os processos foram lidos (agent_groups_new.go)
	Agent func(pane int) (string, time.Time)
}

// openIn: o terminal vivo em que a sessão está aberta, pelo registro.
func openIn(recs []agentRecord, live map[int]bool, sid string) (agentRecord, bool) {
	var best agentRecord
	found := false
	for _, r := range recs {
		if r.SessionID == sid && r.Ended == 0 && r.Pane >= 0 && live[r.Pane] && r.isClaude() && (!found || r.At >= best.At) {
			best, found = r, true
		}
	}
	return best, found
}

// recordAt: o registro do terminal, aberto ou encerrado.
func recordAt(recs []agentRecord, pane int) (agentRecord, bool) {
	var best agentRecord
	found := false
	for _, r := range recs {
		if r.Pane == pane && r.isClaude() && (!found || r.At >= best.At) {
			best, found = r, true
		}
	}
	return best, found
}

// Follow leva cada membro para a conversa e o terminal de agora. Grava só se algo mudou.
func (s *groupStore) Follow(in groupFollowIn) (changed bool, err error) {
	if in.Host == "" {
		return false, nil
	}
	s.settlePending(in)
	changed, err = s.followSessions(in)
	if err != nil {
		return changed, err
	}
	back, err := s.returnByName(in)
	return changed || back, err
}

func (s *groupStore) followSessions(in groupFollowIn) (changed bool, err error) {
	s.mu.Lock()
	empty := len(s.d.Groups) == 0 || s.bad != nil
	d := s.d.clone()
	settled := map[string]bool{}
	for k := range s.settled {
		settled[k] = true
	}
	s.mu.Unlock()
	if empty {
		return false, nil
	}
	type move struct {
		group, member string
		guest         bool
		from, to      groupMember
	}
	var moves []move
	// follow leva os agentes de uma lista; current = as conversas que já têm dono nela
	follow := func(g agentGroup, l []groupMember, guest bool, current map[string]bool) {
		for _, m := range l {
			old := m
			key := fmt.Sprintf("%s#%d#%s", m.Host, m.Pane, m.Session)
			if guest {
				key = g.ID + "#" + key // o mesmo agente pode estar em mais de uma lista
			}
			if r, ok := openIn(in.Recs, in.Live, m.Session); ok {
				m.Host, m.Pane, m.Left = in.Host, r.Pane, 0
				if r.At > m.SessionAt {
					m.SessionAt = r.At
				}
				if p := claudeProfileDir(r.Profile); p != "" {
					m.Profile = p
				}
				m.rename(in, r.Pane)
			} else if m.Pane >= 0 && m.Host != "" {
				var r agentRecord
				if m.Host == in.Host {
					r, ok = recordAt(in.Recs, m.Pane)
				} else if in.Old != nil && !settled[key] {
					r, ok = in.Old(m.Host, m.Pane)
					settled[key] = true
				}
				if ok && r.SessionID != m.Session && r.At >= m.SessionAt && agentSessionIDRe.MatchString(r.SessionID) {
					if r.Source == "startup" || current[r.SessionID] {
						m.Pane, m.Left = -1, r.At // o terminal agora é de outra conversa
					} else {
						m.Prev = append(append([]string(nil), m.Prev...), m.Session)
						if len(m.Prev) > agMaxPrev {
							m.Prev = m.Prev[len(m.Prev)-agMaxPrev:]
						}
						m.Session, m.SessionAt, m.Profile, m.Left = r.SessionID, r.At, claudeProfileDir(r.Profile), 0
						if r.Cwd != "" {
							m.Cwd = r.Cwd
						}
						current[m.Session] = true
					}
				}
			}
			if !sameMember(old, m) {
				moves = append(moves, move{g.ID, m.ID, guest, old, m})
			}
		}
	}
	current := map[string]bool{}
	for _, g := range d.Groups {
		for _, m := range g.Members {
			current[m.Session] = true
		}
	}
	for _, g := range d.Groups {
		follow(g, g.Members, false, current)
	}
	for _, g := range d.Groups {
		mine := map[string]bool{}
		for _, m := range g.Guests {
			mine[m.Session] = true
		}
		follow(g, g.Guests, true, mine)
	}
	s.mu.Lock()
	s.settled = settled
	s.mu.Unlock()
	if len(moves) == 0 {
		return false, nil
	}
	err = s.mutate(func(d *agentGroupsData) error {
		for _, mv := range moves {
			g := d.group(mv.group)
			if g == nil {
				continue
			}
			m := g.member(mv.member)
			if mv.guest {
				m = findMember(g.Guests, mv.member)
			}
			if m == nil || m.Session != mv.from.Session || m.Host != mv.from.Host || m.Pane != mv.from.Pane {
				continue // mudou enquanto se lia
			}
			coord := m.Coordinator
			*m = mv.to
			m.Coordinator = coord
			if mv.from.Session != mv.to.Session && s.logf != nil {
				s.logf("GRUPO conversa do agente trocou pane=%d %s -> %s", m.Pane, shortID(mv.from.Session), shortID(mv.to.Session))
			}
		}
		return nil
	})
	return err == nil, err
}

func sameMember(a, b groupMember) bool {
	return a.Session == b.Session && a.Host == b.Host && a.Pane == b.Pane && a.SessionAt == b.SessionAt &&
		a.Profile == b.Profile && a.Name == b.Name && a.Cwd == b.Cwd &&
		a.Left == b.Left && a.NameByBridge == b.NameByBridge
}
