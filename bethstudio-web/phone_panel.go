package main

// phone_panel.go — o Painel da página do celular. Quatro consultas, só GET e só com a sessão do
// celular (phone_gate.go):
//
//	GET /api/phone/painel/agentes  o que cada agente aberto está fazendo
//	GET /api/phone/painel/grupos   os grupos de agentes, com a situação de cada um
//	GET /api/phone/painel/contas   cotas das contas de IA e saldos dos provedores por API
//	GET /api/phone/painel/pc       CPU, RAM, disco e WSL2
//
// Nada aqui abre processo. Agentes, grupos e WSL2 saem do que o Studio já leu. Contas: vale a
// última leitura do Studio; só quando ela passa de panelReadEvery o celular pede outra, em segundo
// plano, e as APIs seguem as próprias esperas (aaAPIRead, cstBalanceTTL). Para o celular vão só
// nomes, números e motivos: nem chave, nem token, nem endereço, nem pasta, nem comando.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	phonePanelRoute = "/api/phone/painel/"
	// panelReadEvery: com uma leitura mais nova que isto, o celular não pede outra
	panelReadEvery = 10 * time.Minute
	// panelPendingEvery: o mesmo, quando a última saiu com uma conta ainda sendo lida
	panelPendingEvery = 30 * time.Second
)

func (s *server) servePhonePanel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	now := time.Now()
	switch strings.TrimPrefix(r.URL.Path, phonePanelRoute) {
	case "agentes":
		writeJSON(w, http.StatusOK, s.hub.panelAgents(now))
	case "grupos":
		v, err := s.hub.panelGroups(now)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, v)
	case "contas":
		writeJSON(w, http.StatusOK, panelAccounts(now))
	case "pc":
		writeJSON(w, http.StatusOK, panelPC(now))
	default:
		http.NotFound(w, r)
	}
}

// --- agentes -----------------------------------------------------------------------

type panelAgent struct {
	// State: trabalhando | esperando | parado | hibernado | aberto (não se sabe)
	State string `json:"state"`
	Since int64  `json:"since,omitempty"` // ms; 0 = não se sabe desde quando
}

type panelAgentsView struct {
	Now    int64                 `json:"now"`
	ReadAt int64                 `json:"read_at,omitempty"` // a leitura dos processos que diz onde há agente
	Panes  map[string]panelAgent `json:"panes"`
}

func panelState(phase string) string {
	switch phase {
	case "running":
		return "trabalhando"
	case "waiting":
		return "esperando"
	case "ready":
		return "parado"
	}
	return "aberto"
}

func (h *hub) panelAgents(now time.Time) panelAgentsView {
	v := panelAgentsView{Now: now.Unix(), Panes: map[string]panelAgent{}}
	agents, at := h.paneAgentsNow()
	if !at.IsZero() {
		v.ReadAt = at.Unix()
	}
	live, hooks := h.liveSet(), agentFaseList()
	for pane := range agents {
		if live[pane] {
			phase, since := h.ponteDestPhaseIn(hooks, pane)
			v.Panes[strconv.Itoa(pane)] = panelAgent{panelState(phase), since}
		}
	}
	if h.hib == nil {
		return v
	}
	for pane, e := range h.hib.View().Panes { // dormindo: não há processo do agente no terminal
		if n, err := strconv.Atoi(pane); err == nil && live[n] && (e.State == hibStHibernated || e.State == hibStExiting || e.State == hibStWaking) {
			v.Panes[pane] = panelAgent{State: "hibernado"}
		}
	}
	return v
}

// --- grupos ------------------------------------------------------------------------

type panelMember struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Where string `json:"where,omitempty"` // Windows, WSL Ubuntu
	Lead  string `json:"lead,omitempty"`  // o nome de quem o coordena
	State string `json:"state"`           // os de groupMemberView
	Note  string `json:"note,omitempty"`
	Pane  int    `json:"pane"` // -1 = sem terminal
}

type panelGroup struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Members []panelMember `json:"members"`
}

type panelGroupsView struct {
	Now    int64        `json:"now"`
	Groups []panelGroup `json:"groups"`
}

func (h *hub) panelGroups(now time.Time) (panelGroupsView, error) {
	v := panelGroupsView{Now: now.Unix(), Groups: []panelGroup{}}
	store := agentGroups.Load()
	if h.groups == nil || store == nil {
		return v, errors.New("Os grupos de agentes não estão disponíveis neste modo do Studio.")
	}
	host := settings.hostID()
	for _, g := range store.Snapshot().Groups {
		out := panelGroup{ID: g.ID, Name: g.Name, Members: []panelMember{}}
		var ms []groupMemberView
		names := map[string]string{}
		for _, m := range g.Members {
			x := h.groupMemberView(m, now)
			names[x.ID] = x.Name
			ms = append(ms, x)
		}
		for _, m := range append(ms, h.pendingViews(g, host)...) {
			out.Members = append(out.Members, panelMember{ID: m.ID, Name: m.Name, Where: panelWhere(m.Side, m.Distro),
				Lead: names[m.Coordinator], State: m.State, Note: redactText(m.Note), Pane: m.Pane})
		}
		v.Groups = append(v.Groups, out)
	}
	return v, nil
}

func panelWhere(side, distro string) string {
	switch side {
	case "windows":
		return "Windows"
	case "wsl":
		return strings.TrimSpace("WSL " + distro)
	}
	return ""
}

// --- contas ------------------------------------------------------------------------

type panelAccount struct {
	Tool    string  `json:"tool"`
	Label   string  `json:"label"` // como no cartão do Studio: o e-mail ou, sem ele, o perfil
	Profile string  `json:"profile,omitempty"`
	Where   string  `json:"where,omitempty"`
	Plan    string  `json:"plan,omitempty"`
	Active  bool    `json:"active,omitempty"`
	Windows []aaWin `json:"windows,omitempty"`
	At      int64   `json:"at,omitempty"`
	Error   string  `json:"error,omitempty"` // por que não há leitura, ou por que a última falhou
	Status  string  `json:"status,omitempty"`
	Pending bool    `json:"pending,omitempty"`
	NoLogin bool    `json:"no_login,omitempty"`
}

type panelBalance struct {
	Name string `json:"name"`
	Text string `json:"text,omitempty"` // "" = sem saldo informado
	Note string `json:"note,omitempty"` // o motivo
	At   int64  `json:"at,omitempty"`
}

type panelAccountsView struct {
	Now      int64          `json:"now"`
	At       int64          `json:"at,omitempty"` // a última vez que o Studio reuniu as contas
	Reading  bool           `json:"reading,omitempty"`
	Accounts []panelAccount `json:"accounts"`
	Balances []panelBalance `json:"balances"`
	// BalancesError: o cadastro de provedores não pôde ser lido
	BalancesError string `json:"balances_error,omitempty"`
}

// panelRead: a leitura que o celular pediu, à parte da que o Studio guarda (aaState): esta não
// relê as contas guardadas, porque isso abriria o Claude.
var panelRead struct {
	sync.Mutex
	resp    aaResp
	last    time.Time // a última tentativa com as contas
	lastBal time.Time // e com os saldos
	running bool
}

// panelRefresh: trocável nos testes.
var panelRefresh = func(now time.Time, accounts, balances bool) {
	if accounts {
		r := collectAIAccountsWith(aaHomesIn(wslRunningSeen(now, wslMeterStale)), dataDir(), now, false, func(bool) []aaAccount { return caStoredCards() })
		panelRead.Lock()
		panelRead.resp = r
		panelRead.Unlock()
	}
	if !balances {
		return
	}
	d, err := cst.load()
	if err != nil {
		return
	}
	for _, p := range d.Providers {
		if len(cstBalanceURLs(p)) > 0 && cstBalanceDue(p) {
			cstFetchBalance(context.Background(), p, cstKey(p.ID), false) // sem chave no cofre, não faz nada
		}
	}
}

// panelForget: uma conta foi ocultada ou removida no PC.
func panelForget() {
	panelRead.Lock()
	panelRead.resp, panelRead.last = aaResp{}, time.Time{}
	panelRead.Unlock()
}

// aaPeek: a última resposta das contas, sem ler nada. busy = o Studio está lendo agora.
func aaPeek() (r aaResp, busy bool) {
	if !aaState.mu.TryLock() {
		return aaResp{}, true
	}
	defer aaState.mu.Unlock()
	return aaState.resp, false
}

func panelAccounts(now time.Time) panelAccountsView {
	best, busy := aaPeek()
	d, derr := cst.load()
	due := false
	for _, p := range d.Providers {
		due = due || len(cstBalanceURLs(p)) > 0 && cstBalanceDue(p)
	}
	panelRead.Lock()
	if panelRead.resp.Now > best.Now {
		best = panelRead.resp
	}
	wait := panelReadEvery
	for _, a := range best.Accounts {
		if a.Pending {
			wait = panelPendingEvery
		}
	}
	readAcc := !busy && now.Sub(time.Unix(best.Now, 0)) >= wait && now.Sub(panelRead.last) >= wait
	readBal := due && now.Sub(panelRead.lastBal) >= panelReadEvery
	if !panelRead.running && (readAcc || readBal) {
		panelRead.running = true
		if readAcc {
			panelRead.last = now
		}
		if readBal {
			panelRead.lastBal = now
		}
		go func() {
			defer func() {
				panelRead.Lock()
				panelRead.running = false
				panelRead.Unlock()
			}()
			panelRefresh(now, readAcc, readBal)
		}()
	}
	reading := busy || panelRead.running
	panelRead.Unlock()

	v := panelAccountsView{Now: now.Unix(), At: best.Now, Reading: reading, Accounts: []panelAccount{}, Balances: []panelBalance{}}
	for _, a := range aaDropHidden(best.Accounts, aaHiddenSet()) {
		x := panelAccount{Tool: a.Tool, Label: a.Email, Where: a.Where, Plan: a.Plan, Active: a.Active, Windows: aaExpireWins(a.Windows, now.Unix()),
			At: a.At, Error: redactText(a.NoData), Status: a.Status, Pending: a.Pending, NoLogin: a.NoLogin && !a.Stored && !a.AlsoStored}
		if x.Label == "" {
			x.Label = a.Label
		}
		if a.Profile != "padrão" && a.Profile != x.Label {
			x.Profile = a.Profile
		}
		v.Accounts = append(v.Accounts, x)
	}
	if derr != nil {
		v.BalancesError = "O PC não conseguiu ler o cadastro de provedores."
	}
	for _, p := range d.Providers {
		v.Balances = append(v.Balances, panelBalanceOf(p, reading))
	}
	return v
}

func panelBalanceOf(p cstProvider, reading bool) panelBalance {
	v := panelBalance{Name: p.Name}
	if b, ok := cstBalanceNow(p); ok {
		v.Text, v.Note, v.At = b.Text, redactText(b.Note), b.At
		return v
	}
	switch {
	case len(cstBalanceURLs(p)) == 0:
		v.Note = "o provedor não publica o saldo"
	case reading:
		v.Note = "lendo o saldo…"
	default:
		v.Note = "ainda sem leitura; abra o Claude Studio no PC"
	}
	return v
}

// --- PC ----------------------------------------------------------------------------

type panelDisk struct {
	Name  string `json:"name"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

type panelWSL struct {
	WSLLite
	CPU *float64 `json:"cpu,omitempty"` // % da máquina inteira
	At  int64    `json:"at,omitempty"`
	// os 3 processos que mais pesam, só nome e números (sysmon_wsl.go)
	TopCPU []wslTopProc `json:"top_cpu,omitempty"`
	TopMem []wslTopProc `json:"top_mem,omitempty"`
}

type panelPCView struct {
	Now      int64      `json:"now"`
	OS       string     `json:"os"`            // windows | darwin | linux
	CPU      *float64   `json:"cpu,omitempty"` // % da máquina inteira; ausente = não medido
	RAMUsed  uint64     `json:"ram_used,omitempty"`
	RAMTotal uint64     `json:"ram_total,omitempty"`
	Disk     *panelDisk `json:"disk,omitempty"`
	WSL      *panelWSL  `json:"wsl,omitempty"` // só no Windows
}

// procCPUMeter: a CPU de alguns processos entre duas varreduras que o Studio já faz.
type procCPUMeter struct {
	mu   sync.Mutex
	prev map[apKey]float64
	at   time.Time
	pct  float64
	ok   bool
}

func (m *procCPUMeter) note(nodes []apNode, now time.Time, cores int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next, used, both := map[apKey]float64{}, 0.0, false
	for _, n := range nodes {
		k := apKey{PID: n.PID, Start: n.Start}
		next[k] = n.CPUSec
		if old, ok := m.prev[k]; ok {
			both = true
			used += max(0, n.CPUSec-old)
		}
	}
	dt := now.Sub(m.at).Seconds()
	m.ok = both && cores > 0 && dt >= 1 && dt <= wslMeterStale.Seconds()
	if m.ok {
		m.pct = round1(min(100, used/dt/float64(cores)*100))
	}
	m.prev, m.at = next, now
}

func (m *procCPUMeter) value(now time.Time) *float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ok || now.Sub(m.at) > wslMeterStale {
		return nil
	}
	v := m.pct
	return &v
}
