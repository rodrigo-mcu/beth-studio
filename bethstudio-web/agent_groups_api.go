package main

// agent_groups_api.go — /api/agent-groups: a tela "Grupos de agentes". Só no PC: o celular e
// o Studio remoto não passam daqui (remote_gate.go, phone_gate.go).
//
//	GET  /api/agent-groups[?abertos=1]   grupos com a situação de cada agente; abertos=1
//	                                     traz também os agentes abertos, para escolher
//	GET  /api/agent-groups/mapa...       o mapa em tela cheia (agent_map_api.go)
//	GET, POST /api/agent-groups/novo     "Abrir um agente novo" (agent_groups_new.go)
//	POST /api/agent-groups/criar         {name, panes}
//	POST /api/agent-groups/renomear      {group, name}
//	POST /api/agent-groups/apagar        {group}
//	POST /api/agent-groups/adicionar     {group, panes}
//	POST /api/agent-groups/remover       {group, member}
//	POST /api/agent-groups/coordenador   {group, member, coordinator}
//	POST /api/agent-groups/ponte         {group, on}     "Ponte só dentro deste grupo"
//	POST /api/agent-groups/liberar       {group, panes}  quem de fora pode falar com o grupo
//	POST /api/agent-groups/bloquear      {group, member} tira um liberado
//	POST /api/agent-groups/abrir         {group, members, force}

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
)

const agentGroupsRoute = "/api/agent-groups"

type groupMemberView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Side        string `json:"side"`
	Distro      string `json:"distro,omitempty"`
	Cwd         string `json:"cwd"`
	Coordinator string `json:"coordinator,omitempty"`
	// State: fechado | abrindo | falhou | hibernado | trabalhando | esperando | parado |
	// aberto (não se sabe o que está fazendo) | entrando (aberto pela ponte, ainda sem
	// conversa registrada: só em Pending e no mapa)
	State string `json:"state"`
	// Note: o que está sendo feito, ou por que não abriu
	Note     string `json:"note,omitempty"`
	CanForce bool   `json:"can_force,omitempty"`
	Pane     int    `json:"pane"` // -1 = sem terminal
}

type groupView struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Members []groupMemberView `json:"members"`
	// Pending: abertos pela ponte por um membro (o coordenador), ou pela pessoa aqui, ainda
	// entrando no grupo
	Pending []groupMemberView `json:"pending,omitempty"`
	// Lost: os que a pessoa abriu aqui e não subiram
	Lost []groupLost `json:"lost,omitempty"`
	// BridgeOnly: a ponte só funciona dentro do grupo; Guests: quem de fora foi liberado
	BridgeOnly bool             `json:"bridge_only,omitempty"`
	Guests     []groupGuestView `json:"guests,omitempty"`
}

type groupGuestView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Side   string `json:"side"`
	Distro string `json:"distro,omitempty"`
	Cwd    string `json:"cwd"`
	Pane   int    `json:"pane"` // -1 = fechado
	// Other: o grupo dele, também fechado, que não deixa passar ninguém deste grupo
	Other string `json:"other,omitempty"`
}

// pendingViews: os agentes abertos pela ponte que ainda não têm conversa registrada
// (agent_groups_pending.go), sob quem os abriu, e os que a pessoa abriu.
func (h *hub) pendingViews(g agentGroup, host string) []groupMemberView {
	var out []groupMemberView
	for _, p := range g.Pending {
		m := p.Member
		v := groupMemberView{ID: p.ID, Name: m.Name, Side: m.Side, Distro: m.Distro, Cwd: m.Cwd, Coordinator: p.Opener, State: "entrando", Pane: -1}
		if v.Name == "" {
			v.Name = "Agente novo"
		}
		if m.Host == host {
			v.Pane = m.Pane
		}
		if p.Opener == "" {
			v.State, v.Note = "abrindo", "Esperando o Claude abrir…"
			if agents, _ := h.paneAgentsNow(); v.Pane < 0 {
				v.Note = "Abrindo o terminal…"
			} else if agents[v.Pane] == "claude" {
				v.Note = "O Claude abriu. Se ele fez uma pergunta, responda no terminal."
			}
		}
		out = append(out, v)
	}
	return out
}

// groupLost: ver groupStore.Lost.
func (h *hub) groupLost(group string) []groupLost {
	return agentGroups.Load().Lost(group, settings.hostID(), func(pane int) bool { return settings.liveHas([]int{pane}) })
}

// guestViews: os liberados de um grupo, como a tela mostra.
func (h *hub) guestViews(g agentGroup) []groupGuestView {
	var out []groupGuestView
	for _, m := range g.Guests {
		v := groupGuestView{ID: m.ID, Name: groupLabel(m.Name, m.Cwd), Side: m.Side, Distro: m.Distro, Cwd: m.Cwd, Pane: -1}
		if place, pane := h.groupPlace(m); place == gpOpen {
			v.Pane = pane
		}
		guest, _ := ponteSideOfSessions(m.Session)
		if guest.Only != "" && guest.Only != g.ID && !slices.ContainsFunc(g.Members, func(x groupMember) bool {
			s, _ := ponteSideOfSessions(x.Session)
			return ponteMayEnter(s, guest)
		}) {
			ref, _ := groupOfSession(m.Session)
			v.Other = ref.GroupName
		}
		out = append(out, v)
	}
	return out
}

// groupCandidate: um agente aberto que pode entrar num grupo.
type groupCandidate struct {
	Pane   int    `json:"pane"`
	Name   string `json:"name"`
	Side   string `json:"side"`
	Distro string `json:"distro,omitempty"`
	Cwd    string `json:"cwd"`
	Group  string `json:"group,omitempty"` // id do grupo em que já está
}

func groupLabel(name, cwd string) string {
	if name != "" {
		return name
	}
	if b := path.Base(strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/")); b != "." && b != "/" {
		return b
	}
	return "Claude"
}

// groupAppearWait: depois de digitado, quanto o Claude tem para aparecer.
const groupAppearWait = 90 * time.Second

func (h *hub) groupMemberView(m groupMember, now time.Time) groupMemberView {
	v := groupMemberView{ID: m.ID, Name: groupLabel(m.Name, m.Cwd), Side: m.Side, Distro: m.Distro, Cwd: m.Cwd,
		Coordinator: m.Coordinator, State: "fechado", Pane: -1}
	place, pane := h.groupPlace(m)
	if place == gpOpen {
		v.Pane = pane
		switch h.ponteCmdPhase(pane) {
		case "running":
			v.State = "trabalhando"
		case "waiting":
			v.State = "esperando"
		case "ready":
			v.State = "parado"
		default:
			v.State = "aberto"
		}
		return v
	}
	if place == gpHibernated {
		v.State, v.Pane = "hibernado", pane
		return v
	}
	j, has := h.groups.Job(m.ID)
	if has && j.busy() {
		v.State, v.Note, v.Pane = "abrindo", j.note, j.pane
		return v
	}
	if place == gpResuming && !(has && j.state == gjDone && now.Sub(j.at) >= groupAppearWait) {
		v.State, v.Note, v.Pane = "abrindo", "Retomando a conversa…", pane
		return v
	}
	switch {
	case has && j.sid == m.Session && j.state == gjFailed:
		v.State, v.Note, v.CanForce = "falhou", j.note, j.canForce
	case has && j.sid == m.Session && j.state == gjDone && j.pane >= 0 && h.groupNeverAppeared(j, m):
		v.State, v.Pane = "falhou", j.pane
		v.Note = "O comando foi digitado, mas o Claude não apareceu. Veja o terminal."
	}
	return v
}

// groupNeverAppeared: o comando foi digitado, o terminal continua lá e nenhum Claude foi
// visto nele. Se apareceu e a pessoa saiu depois, ou se o host caiu, não é falha.
func (h *hub) groupNeverAppeared(j groupJob, m groupMember) bool {
	host := settings.hostID()
	if j.pane < 0 || m.Pane != j.pane || m.Host != host || !settings.liveHas([]int{j.pane}) {
		return false
	}
	_, seen := recordAt(agentRecordsFor(agentSessionsDir(), host), j.pane)
	return !seen
}

// groupCandidates: os terminais com um Claude de conversa conhecida.
func (h *hub) groupCandidates() ([]groupCandidate, map[int]groupMember) {
	host := settings.hostID()
	recs := agentRecordsFor(agentSessionsDir(), host)
	names := settings.paneNamesCopy()
	list, members := []groupCandidate{}, map[int]groupMember{}
	for _, s := range h.haveSpecs() {
		r, ok := chatRecordFor(recs, s.PaneID)
		if !ok || !r.isClaude() || s.Tool != nil || r.Cwd == "" {
			continue
		}
		m := groupMemberFrom(s, r, host)
		m.Name = groupAgentName(names, host, s.PaneID, r.SessionID)
		m.NameByBridge = m.Name != "" && groupNameGiven(names, host, s.PaneID, r.SessionID) == ""
		members[s.PaneID] = m
		c := groupCandidate{Pane: s.PaneID, Name: groupLabel(m.Name, m.Cwd), Side: m.Side, Distro: m.Distro, Cwd: m.Cwd}
		if ref, ok := groupOfSession(r.SessionID); ok && ref.Current {
			c.Group = ref.GroupID
		}
		list = append(list, c)
	}
	return list, members
}

// groupMemberFrom: o que é preciso guardar para reabrir o agente deste terminal.
func groupMemberFrom(s paneSpec, r agentRecord, host string) groupMember {
	m := groupMember{Agent: "claude", Side: r.Side, Kind: s.Kind, ShellID: s.ShellID, Distro: s.Distro, Cwd: r.Cwd,
		Session: r.SessionID, SessionAt: r.At, Profile: claudeProfileDir(r.Profile), Host: host, Pane: s.PaneID}
	// o Claude pode estar do outro lado do shell (um `wsl` digitado no PowerShell): o que vale
	// é onde a conversa está
	switch {
	case r.Side == "wsl" && s.Kind != "wsl":
		m.Kind, m.ShellID, m.Distro = "wsl", "wsl.default", ""
	case r.Side == "windows" && s.Kind == "wsl":
		m.ShellID, m.Distro = defaultWindowsShell(), ""
		m.Kind = m.ShellID
	}
	if m.Kind == "wsl" && m.Distro == "" {
		m.Distro = defaultWSLDistro()
	}
	return m
}

func (h *hub) groupsView(now time.Time, candidates bool) map[string]any {
	out := []groupView{}
	data := agentGroups.Load().Snapshot()
	for _, g := range data.Groups {
		v := groupView{ID: g.ID, Name: g.Name, Members: []groupMemberView{}, Pending: h.pendingViews(g, settings.hostID()), Lost: h.groupLost(g.ID), BridgeOnly: g.BridgeOnly, Guests: h.guestViews(g)}
		for _, m := range g.Members {
			v.Members = append(v.Members, h.groupMemberView(m, now))
		}
		out = append(out, v)
	}
	res := map[string]any{"ok": true, "groups": out}
	if candidates {
		res["open"], _ = h.groupCandidates()
	}
	return res
}

func (s *server) serveAgentGroups(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		http.Error(w, "só no PC", http.StatusForbidden)
		return
	}
	h, store := s.hub, agentGroups.Load()
	if h.groups == nil || store == nil {
		http.Error(w, "grupos indisponíveis neste modo", http.StatusServiceUnavailable)
		return
	}
	action := strings.Trim(strings.TrimPrefix(r.URL.Path, agentGroupsRoute), "/")
	if r.Method == http.MethodGet && action == "" {
		writeJSON(w, http.StatusOK, h.groupsView(time.Now(), r.URL.Query().Get("abertos") == "1"))
		return
	}
	if r.Method == http.MethodGet && (action == "mapa" || action == "mapa/conversa") {
		s.serveAgentMap(w, r, store, action != "mapa")
		return
	}
	if r.Method == http.MethodGet && action == "novo" {
		data := store.Snapshot()
		g := data.group(r.URL.Query().Get("grupo"))
		if g == nil {
			writeJSON(w, http.StatusGone, map[string]string{"error": errGroupGone.Error()})
			return
		}
		places, best := groupNewPlaces(r.Context(), h.groupNewDeps(), *g, h.haveSpecs())
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "places": places, "place": best})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.readOnly {
		http.Error(w, "modo somente leitura", http.StatusForbidden)
		return
	}
	var b struct {
		Group       string   `json:"group"`
		Name        string   `json:"name"`
		Panes       []int    `json:"panes"`
		Member      string   `json:"member"`
		Members     []string `json:"members"`
		Coordinator string   `json:"coordinator"`
		Force       bool     `json:"force"`
		On          *bool    `json:"on"`
		Place       string   `json:"place"` // "novo"
		Cwd         string   `json:"cwd"`
		Claude      string   `json:"claude"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b) != nil {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	pick := func() ([]groupMember, error) {
		if len(b.Panes) == 0 {
			return nil, nil
		}
		_, byPane := h.groupCandidates()
		var out []groupMember
		for _, p := range b.Panes {
			m, ok := byPane[p]
			if !ok {
				return nil, fmt.Errorf("o terminal #%d não tem mais um Claude aberto", p)
			}
			out = append(out, m)
		}
		return out, nil
	}
	res := map[string]any{"ok": true}
	var err error
	switch action {
	case "criar":
		var ms []groupMember
		if ms, err = pick(); err == nil {
			res["group"], err = store.Create(b.Name, ms, time.Now())
		}
	case "renomear":
		err = store.Rename(b.Group, b.Name)
	case "apagar":
		err = store.Delete(b.Group)
	case "adicionar":
		var ms []groupMember
		if ms, err = pick(); err == nil {
			err = store.Add(b.Group, ms)
		}
	case "remover":
		err = store.Remove(b.Group, b.Member)
	case "coordenador":
		err = store.SetCoordinator(b.Group, b.Member, b.Coordinator)
	case "ponte":
		if b.On == nil {
			http.Error(w, "pedido inválido", http.StatusBadRequest)
			return
		}
		if err = store.SetBridgeOnly(b.Group, *b.On); err == nil {
			eventsLog.note("studio", "GRUPO ponte_so_no_grupo=%v", *b.On)
		}
	case "liberar":
		var ms []groupMember
		if ms, err = pick(); err == nil {
			err = store.Allow(b.Group, ms)
		}
	case "bloquear":
		err = store.Disallow(b.Group, b.Member)
	case "novo":
		// fechar a janela no meio não deixa um terminal pela metade
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
		defer cancel()
		res["pane"], res["id"], res["name"], err = openNewAgent(ctx, store, h.groupNewDeps(), groupNewReq{b.Group, b.Place, b.Cwd, b.Name, b.Claude})
	case "abrir":
		h.groupFollow(store) // a conversa pode ter trocado há instantes
		res["opening"], err = h.groups.Open(b.Group, b.Members, b.Force)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}
