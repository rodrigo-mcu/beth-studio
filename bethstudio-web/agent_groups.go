package main

// agent_groups.go — grupos de agentes: o cadastro (<dados>\agent-groups.json) e o
// acompanhamento da conversa de cada agente. Abrir o grupo: agent_groups_open.go; rotas:
// agent_groups_api.go. Decisões: docs/superpowers/specs/2026-12-29-grupos-de-agentes-design.md.
//
// O agente é a CONVERSA (a sessão do Claude), não o terminal, cujo número muda a cada
// host. A conversa troca de id durante o uso (/clear, /resume, retomada com id novo), então
// o membro guarda também o terminal onde ela foi vista por último: quando o registro
// daquele terminal (agent_resume.go) passa a mostrar outra sessão, o membro vai junto. Um
// Claude novo aberto depois no mesmo terminal ("startup") não é continuação, e não troca.
//
// Cada conversa está em um grupo só. Nada da conversa é gravado aqui.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	Side  string `json:"side"` // windows | wsl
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
}

type agentGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	// BridgeOnly: a ponte só funciona dentro deste grupo. Ausente = desligado. Ainda sem
	// efeito nem tela: a ponte vai consultá-lo por groupOfSession.
	BridgeOnly bool          `json:"bridge_only,omitempty"`
	Members    []groupMember `json:"members"`
}

type agentGroupsData struct {
	Version int          `json:"version"`
	Groups  []agentGroup `json:"groups"`
}

func (d agentGroupsData) clone() agentGroupsData {
	out := agentGroupsData{Version: d.Version, Groups: make([]agentGroup, len(d.Groups))}
	for i, g := range d.Groups {
		g.Members = append([]groupMember{}, g.Members...)
		for j := range g.Members {
			g.Members[j].Prev = append([]string(nil), g.Members[j].Prev...)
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

func (g *agentGroup) member(id string) *groupMember {
	for i := range g.Members {
		if g.Members[i].ID == id {
			return &g.Members[i]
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

type groupStore struct {
	path string
	mu   sync.Mutex
	d    agentGroupsData
	bad  error // o arquivo existe e não deu para ler: nada é gravado por cima
	// idx: sessão -> grupo. Imutável; cada mudança publica outro mapa.
	idx atomic.Pointer[map[string]groupRef]
	// settled: terminais de hosts antigos já conferidos neste Studio (o registro não muda mais)
	settled map[string]bool
	logf    func(format string, args ...any)
}

// agentGroups: o cadastro do Studio; nil nos modos sem supervisor.
var agentGroups atomic.Pointer[groupStore]

// groupOfSession: o grupo do agente desta sessão. Não lê disco nem toma trava: pode ser
// chamada a cada mensagem da ponte. Vale também para os ids que a conversa já teve, porque o
// servidor da ponte de um Claude guarda o id com que ele abriu, mesmo depois de um /clear.
func groupOfSession(sid string) (groupRef, bool) { return agentGroups.Load().Of(sid) }

func (s *groupStore) Of(sid string) (groupRef, bool) {
	if s == nil || sid == "" {
		return groupRef{}, false
	}
	m := s.idx.Load()
	if m == nil {
		return groupRef{}, false
	}
	r, ok := (*m)[sid]
	return r, ok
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
	s := &groupStore{path: path, d: agentGroupsData{Version: agentGroupsVersion}, settled: map[string]bool{}, logf: logf}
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
	s.idx.Store(&m)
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
		if len(g.Members) >= agMaxMembers {
			return fmt.Errorf("limite de %d agentes por grupo", agMaxMembers)
		}
		m.ID, m.Coordinator, m.Prev = groupNewID("a"), "", nil
		g.Members = append(g.Members, m)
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
		if !g.drop(member) {
			return errMemberGone
		}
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
		m.Host, m.Pane, m.SessionAt = host, pane, now.Unix()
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
	// Name: o nome que a pessoa deu ao terminal ou à sessão ("" = nenhum)
	Name func(pane int, sid string) string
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
		from, to      groupMember
	}
	current := map[string]bool{}
	for _, g := range d.Groups {
		for _, m := range g.Members {
			current[m.Session] = true
		}
	}
	var moves []move
	for _, g := range d.Groups {
		for _, m := range g.Members {
			old := m
			key := fmt.Sprintf("%s#%d#%s", m.Host, m.Pane, m.Session)
			if r, ok := openIn(in.Recs, in.Live, m.Session); ok {
				m.Host, m.Pane = in.Host, r.Pane
				if r.At > m.SessionAt {
					m.SessionAt = r.At
				}
				if p := claudeProfileDir(r.Profile); p != "" {
					m.Profile = p
				}
				if in.Name != nil {
					if n := in.Name(r.Pane, m.Session); n != "" {
						m.Name = n
					}
				}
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
						m.Pane = -1 // o terminal agora é de outra conversa
					} else {
						m.Prev = append(append([]string(nil), m.Prev...), m.Session)
						if len(m.Prev) > agMaxPrev {
							m.Prev = m.Prev[len(m.Prev)-agMaxPrev:]
						}
						m.Session, m.SessionAt, m.Profile = r.SessionID, r.At, claudeProfileDir(r.Profile)
						if r.Cwd != "" {
							m.Cwd = r.Cwd
						}
						current[m.Session] = true
					}
				}
			}
			if !sameMember(old, m) {
				moves = append(moves, move{g.ID, m.ID, old, m})
			}
		}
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
		a.Profile == b.Profile && a.Name == b.Name && a.Cwd == b.Cwd
}
