package main

// cpu_hogs.go — "Consumo alto de CPU".
//
// Um processo que fica gastando pelo menos um núcleo inteiro por muito tempo
// (padrão: 1 núcleo por 10 min) deixa o PC e o Studio lentos sem a pessoa
// saber de onde vem. Em 2026-11-29 um wsl.exe de um terminal travou num laço e
// gastou 2 núcleos por 41 h; o Studio demorava 3 s para ecoar uma tecla.
//
// A cada leitura de processos (runAgentProcs, 15 s) o Studio calcula a CPU de
// cada processo do Windows e das distros do WSL já ligadas. Quem passa do
// limite pelo tempo configurado vai para o sino da barra de abas e para um
// aviso na bandeja, com o terminal do Studio de onde ele veio quando se sabe.
// Nada é encerrado sem a pessoa pedir.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CPUHog: um processo com consumo alto, para o sino e a API.
type CPUHog struct {
	ID      string  `json:"id"`
	Side    string  `json:"side"` // windows | wsl
	Distro  string  `json:"distro,omitempty"`
	PID     int     `json:"pid"`
	Name    string  `json:"name"`
	Cmd     string  `json:"cmd,omitempty"`
	CPU     float64 `json:"cpu"`   // núcleos, média recente
	Since   int64   `json:"since"` // unix (s): desde quando está alto
	Mem     uint64  `json:"mem"`
	Pane    *int    `json:"pane,omitempty"` // terminal do Studio de onde veio
	Title   string  `json:"title,omitempty"`
	Started int64   `json:"started"`
	// Kind "mem": fuga de memória (mem_leak.go); "storm": muitas cópias do
	// mesmo programa (proc_storm.go); "orphans": órfãos do mesmo comando
	// acumulando (proc_orphans.go; Mem = soma); vazio = CPU.
	Kind   string `json:"kind,omitempty"`
	Growth uint64 `json:"growth,omitempty"` // bytes a mais em memLeakWindow
	Owner  string `json:"owner,omitempty"`  // terminal ou agente dono
	Count  int    `json:"count,omitempty"`  // "storm": cópias vivas
	New    int    `json:"new,omitempty"`    // "storm": abertas em stormWindow
	Label  string `json:"label,omitempty"`  // "orphans": comando resumido
}

// alertHogs junta os avisos de segurança (enxurradas e órfãos acumulando,
// depois fugas de memória) na frente dos de CPU.
func alertHogs(storms, leaks, cpu []CPUHog) []CPUHog {
	orphans := orphanPiles.list()
	out := make([]CPUHog, 0, len(storms)+len(orphans)+len(leaks)+len(cpu))
	out = append(out, storms...)
	out = append(out, orphans...)
	out = append(out, leaks...)
	return append(out, cpu...)
}

// CPUHogSettings: Configurações > Consumo alto de CPU.
type CPUHogSettings struct {
	Off     bool    `json:"off,omitempty"`
	Cores   float64 `json:"cores,omitempty"`   // limite em núcleos
	Minutes int     `json:"minutes,omitempty"` // tempo acima do limite
}

func (c CPUHogSettings) normalized() CPUHogSettings {
	if c.Cores < 0.5 || c.Cores > 64 {
		c.Cores = 1
	}
	if c.Minutes < 2 || c.Minutes > 24*60 {
		c.Minutes = 10
	}
	return c
}

func (st *settingsStore) cpuHogs() CPUHogSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.CPUHogs == nil {
		return CPUHogSettings{}.normalized()
	}
	return st.s.CPUHogs.normalized()
}

func (st *settingsStore) setCPUHogs(c CPUHogSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	c = c.normalized()
	st.s.CPUHogs = &c
	return st.saveLocked()
}

// chSkip: o que não adianta avisar (contas do próprio Windows).
func chSkip(n apNode) bool {
	if n.PID <= 4 {
		return true // Idle e System
	}
	switch n.Name {
	case "system", "idle", "registry", "memory compression", "secure system", "vmmem", "vmmemwsl":
		return true // o vmmem é a soma do WSL; os processos de lá aparecem um por um
	}
	return false
}

type chTrack struct {
	cpuSec  float64
	at      time.Time
	ewma    float64 // núcleos, média móvel (~1 min)
	since   time.Time
	alerted bool
}

type cpuHogMonitor struct {
	mu    sync.Mutex
	track map[apKey]*chTrack
	holds map[apKey]time.Time // ignorado (zero = para sempre) ou lembrar depois
	items map[apKey]CPUHog
}

var cpuHogs = &cpuHogMonitor{track: map[apKey]*chTrack{}, holds: map[apKey]time.Time{}, items: map[apKey]CPUHog{}}

// chEWMA: peso da leitura nova para uma média de ~1 min com leituras a cada dt.
func chEWMA(dt time.Duration) float64 {
	a := dt.Seconds() / 60
	if a > 1 {
		a = 1
	}
	return a
}

// update recebe a leitura de um lado e devolve os itens que acabaram de passar
// do limite (para o aviso da bandeja). pane diz de que terminal veio um
// processo do Windows (0, false quando não se sabe).
func (m *cpuHogMonitor) update(side, distro string, nodes []apNode, now time.Time, cfg CPUHogSettings, pane func(apNode) (int, bool)) (fresh []CPUHog) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[apKey]bool{}
	limit := time.Duration(cfg.Minutes) * time.Minute
	for _, n := range nodes {
		if chSkip(n) {
			continue
		}
		k := apKey{Side: side, Distro: distro, PID: n.PID, Start: n.Start}
		seen[k] = true
		t := m.track[k]
		if t == nil {
			m.track[k] = &chTrack{cpuSec: n.CPUSec, at: now}
			continue
		}
		dt := now.Sub(t.at)
		if dt <= 0 {
			continue
		}
		cores := (n.CPUSec - t.cpuSec) / dt.Seconds()
		if cores < 0 {
			cores = 0
		}
		a := chEWMA(dt)
		t.ewma = a*cores + (1-a)*t.ewma
		t.cpuSec, t.at = n.CPUSec, now
		switch {
		case t.ewma >= cfg.Cores:
			if t.since.IsZero() {
				t.since = now
			}
		case t.ewma < cfg.Cores*0.8: // folga para não piscar na borda
			t.since, t.alerted = time.Time{}, false
			delete(m.items, k)
		}
		if t.since.IsZero() || now.Sub(t.since) < limit {
			continue
		}
		if h, held := m.holds[k]; held && (h.IsZero() || now.Before(h)) {
			continue
		}
		it := CPUHog{ID: k.id(), Side: side, Distro: distro, PID: n.PID, Name: n.Name, Cmd: n.Cmd,
			CPU: round1(t.ewma), Since: t.since.Unix(), Mem: n.Mem, Started: n.Start}
		if pane != nil {
			if p, ok := pane(n); ok {
				it.Pane = &p
			}
		}
		m.items[k] = it
		if !t.alerted {
			t.alerted = true
			fresh = append(fresh, it)
		}
	}
	for k := range m.track {
		if k.Side == side && k.Distro == distro && !seen[k] {
			delete(m.track, k)
			delete(m.items, k)
			delete(m.holds, k)
		}
	}
	return fresh
}

// dropSide: a distro parou; os itens dela somem.
func (m *cpuHogMonitor) keepSides(alive map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.track {
		if k.Side == "wsl" && !alive[k.Distro] {
			delete(m.track, k)
			delete(m.items, k)
		}
	}
}

func (m *cpuHogMonitor) list() []CPUHog {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]CPUHog, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CPU != out[j].CPU {
			return out[i].CPU > out[j].CPU
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *cpuHogMonitor) find(id string) (CPUHog, apKey, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, it := range m.items {
		if it.ID == id {
			return it, k, true
		}
	}
	return CPUHog{}, apKey{}, false
}

// hold: ignorar (for = 0) ou lembrar depois.
func (m *cpuHogMonitor) hold(id string, d time.Duration, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, it := range m.items {
		if it.ID != id {
			continue
		}
		if d == 0 {
			m.holds[k] = time.Time{}
		} else {
			m.holds[k] = now.Add(d)
			if t := m.track[k]; t != nil {
				t.alerted = false // avisa de novo depois do prazo
			}
		}
		delete(m.items, k)
	}
}

func (m *cpuHogMonitor) clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = map[apKey]CPUHog{}
	for _, t := range m.track {
		t.since, t.alerted = time.Time{}, false
	}
}

// --- textos e eventos --------------------------------------------------------

func coresText(c float64) string {
	s := strings.Replace(fmt.Sprintf("%.1f", c), ".", ",", 1)
	if c < 1.95 {
		return s + " núcleo"
	}
	return s + " núcleos"
}

func chWhere(it CPUHog) string {
	switch {
	case it.Title != "":
		return " no terminal " + it.Title
	case it.Side == "wsl":
		return " no WSL " + it.Distro
	}
	return ""
}

func chAlertText(fresh []CPUHog, minutes int) (title, text string) {
	if len(fresh) == 1 {
		p := fresh[0]
		return "Consumo alto de CPU",
			fmt.Sprintf("%s (PID %d)%s usa %s há mais de %d min. Abra o Beth Studio para ver.", p.Name, p.PID, chWhere(p), coresText(p.CPU), minutes)
	}
	return "Consumo alto de CPU",
		fmt.Sprintf("%d processos usam muita CPU há mais de %d min. Abra o Beth Studio para ver.", len(fresh), minutes)
}

// withTitles põe o nome do terminal do Studio em cada item que tem pane.
func withTitles(items []CPUHog, titles map[int]string) []CPUHog {
	for i := range items {
		if items[i].Pane != nil {
			items[i].Title = titles[*items[i].Pane]
		}
	}
	return items
}

func (h *hub) paneTitles() map[int]string {
	out := map[int]string{}
	for _, p := range h.sysmonPanes() {
		out[p.ID] = normalizeTitle(p.Title)
	}
	return out
}

func (h *hub) publishCPUHogs(items []CPUHog) {
	if items == nil {
		items = []CPUHog{}
	}
	items = alertHogs(procStorms.list(), memLeaks.list(), items) // enxurradas e fugas de memória primeiro
	b, err := json.Marshal(map[string]any{"ev": "cpu_hogs", "items": items})
	if err != nil {
		return
	}
	h.mu.Lock()
	h.cpuHogsMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// feedCPUHogs: chamado a cada leitura de processos (agent_procs_*.go).
func (h *hub) feedCPUHogs(win []apNode, winOK bool, linux map[string][]apNode, pane func(apNode) (int, bool)) {
	cfg := settings.cpuHogs()
	if cfg.Off {
		return
	}
	now := time.Now()
	if winOK {
		if title, text, ok := tooManyProcs.check(win, now, h.paneTitles(), pane); ok {
			// clicar no aviso abre o Studio na lista "Terminais parados" (idle_panes.go)
			trayBalloonAct(title, text+" "+procsAlertClick, procsAlertOpen)
			lifeLog("processos: " + text)
		}
		h.publishProcsAlert()
	}
	var fresh []CPUHog
	if winOK {
		fresh = append(fresh, cpuHogs.update("windows", "", win, now, cfg, pane)...)
	}
	alive := map[string]bool{}
	for d, nodes := range linux {
		alive[d] = true
		fresh = append(fresh, cpuHogs.update("wsl", d, nodes, now, cfg, nil)...)
	}
	cpuHogs.keepSides(alive)
	titles := h.paneTitles()
	h.publishCPUHogs(withTitles(cpuHogs.list(), titles))
	if len(fresh) > 0 {
		title, text := chAlertText(withTitles(fresh, titles), cfg.Minutes)
		trayBalloon(title, text)
		lifeLog("consumo alto: " + text)
	}
}

// --- API -----------------------------------------------------------------------

// GET  /api/cpu-hogs                  -> {items, settings}
// POST /api/cpu-hogs/kill    {id}     (só Windows: o processo, conferindo o início)
// POST /api/cpu-hogs/ignore  {id}
// POST /api/cpu-hogs/snooze  {id}     (1 h)
// POST /api/cpu-hogs/settings {off, cores, minutes}
func (s *server) serveCPUHogs(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/cpu-hogs")
	if sub == "" || sub == "/" {
		writeJSON(w, http.StatusOK, map[string]any{"items": withTitles(alertHogs(procStorms.list(), memLeaks.list(), cpuHogs.list()), s.hub.paneTitles()), "settings": settings.cpuHogs()})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	if sub == "/settings" {
		var body CPUHogSettings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		if err := settings.setCPUHogs(body); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		cpuHogs.clear()
		s.hub.publishCPUHogs(nil)
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings.cpuHogs()})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	if strings.HasPrefix(body.ID, "storm|") { // muitas cópias do mesmo programa (proc_storm.go)
		g, ok := procStorms.find(body.ID)
		switch {
		case !ok:
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "essas cópias não estão mais na lista"})
			return
		case sub == "/kill":
			n, err := killStorm(g)
			if err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			lifeLog(fmt.Sprintf("muitas cópias: encerradas %d a pedido do usuário: %s", n, stormText(g)))
			procStorms.drop(body.ID)
		case sub == "/snooze":
			procStorms.hold(body.ID, time.Now().Add(time.Hour))
		case sub == "/ignore":
			procStorms.hold(body.ID, time.Now().Add(6*time.Hour))
		default:
			http.NotFound(w, r)
			return
		}
		s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if strings.HasPrefix(body.ID, "orphans|") { // órfãos acumulando (proc_orphans.go)
		action := strings.TrimPrefix(sub, "/")
		if action != "kill" && action != "snooze" && action != "ignore" {
			http.NotFound(w, r)
			return
		}
		if err := orphanAction(body.ID, action, "a pedido do usuário"); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if strings.HasPrefix(body.ID, "mem|") { // fuga de memória (mem_leak.go)
		it, ok := memLeaks.find(body.ID)
		switch {
		case !ok:
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "esse processo não está mais na lista"})
			return
		case sub == "/kill":
			if err := chKill(it, apKey{}); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			lifeLog("fuga de memória: encerrado a pedido do usuário: " + memLeakText(it))
		}
		memLeaks.drop(body.ID)
		s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	switch sub {
	case "/ignore":
		cpuHogs.hold(body.ID, 0, time.Now())
	case "/snooze":
		cpuHogs.hold(body.ID, time.Hour, time.Now())
	case "/kill":
		it, k, ok := cpuHogs.find(body.ID)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "esse processo não está mais na lista"})
			return
		}
		if err := chKill(it, k); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lifeLog(fmt.Sprintf("consumo alto: encerrado %s (PID %d, %s) a pedido do usuário", it.Name, it.PID, it.Side))
		cpuHogs.hold(body.ID, 0, time.Now())
	default:
		http.NotFound(w, r)
		return
	}
	s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- processos demais ---------------------------------------------------------
//
// Em 2026-11-29 o PC tinha 676 processos, 95 conhost e 27 OpenConsole; o
// Windows ficou sem memória para janelas de console (programas falhando com
// 0xc0000142), o host morreu e depois o PC travou. O aviso vem antes disso.

// Dois níveis (2026-12-03): o PC do Rodrigo vive entre 620 e 660 processos,
// e o aviso de hora em hora virou ruído. "Atenção" (550/100) avisa no máximo
// a cada 4 h, ou antes se o total subiu 50 desde o último aviso; "urgente"
// (650/120, perto do travamento de 29/11) avisa já, no máximo a cada 30 min.
const (
	procsWarn      = 550 // processos no Windows
	consolesWarn   = 100 // conhost + OpenConsole
	procsUrgent    = 650
	consolesUrgent = 120
	procsWarnEvery = 4 * time.Hour
	procsWarnJump  = 50 // processos a mais que antecipam o aviso de atenção
	procsUrgEvery  = 30 * time.Minute
)

const agentProcsWarn = 40 // processos debaixo de um mesmo agente

// procsAlertClick: o fim do texto do aviso do Windows (o clique abre a lista).
const procsAlertClick = "Clique para ver os terminais parados."

type procCountWatch struct {
	mu        sync.Mutex
	last      map[string]time.Time // por aviso (total ou agente): no máximo um por hora
	lastCount int                  // processos no último aviso de total
	urgentAt  time.Time            // última leitura em nível urgente (automações agendadas)
	// a última leitura e o aviso que ainda vale para o sino do Studio (idle_panes.go):
	// fica até a contagem baixar ou a pessoa dispensar
	procs, consoles int
	countAt         time.Time
	alert           *ProcsAlertView
}

// counts: processos e consoles da última leitura.
func (w *procCountWatch) counts() (procs, consoles int, at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.procs, w.consoles, w.countAt
}

func (w *procCountWatch) alertView() *ProcsAlertView {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.alert == nil {
		return nil
	}
	a := *w.alert
	return &a
}

// dismiss: "Dispensar" no sino (volta no próximo aviso).
func (w *procCountWatch) dismiss() {
	w.mu.Lock()
	w.alert = nil
	w.mu.Unlock()
}

func (w *procCountWatch) setAlert(title, text string, urgent bool, now time.Time) {
	w.mu.Lock()
	w.alert = &ProcsAlertView{Title: title, Text: text, Urgent: urgent, At: now.UnixMilli()}
	w.mu.Unlock()
}

// Urgent: o total de processos esteve em nível urgente nos últimos 3 minutos.
func (w *procCountWatch) Urgent(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.urgentAt.IsZero() && now.Sub(w.urgentAt) < 3*time.Minute
}

var tooManyProcs = &procCountWatch{}

// procOwner: de quem é um grupo de processos.
type procOwner struct {
	Key      string
	Label    string
	Agent    bool
	Procs    int
	Consoles int
}

// procRoots: o topo de uma cadeia que não é sobra (Windows e programas normais).
var procRoots = map[string]bool{"system": true, "smss": true, "wininit": true, "csrss": true, "services": true,
	"winlogon": true, "explorer": true, "svchost": true, "lsass": true, "registry": true, "idle": true, "memory compression": true}

// procOwners agrupa os processos por quem os abriu: o agente (e o terminal
// dele), os terminais do Studio sem agente, as sobras sem dono (o pai já saiu)
// e o resto do Windows. Ordem: mais processos primeiro.
func procOwners(win []apNode, titles map[int]string, paneOf func(apNode) (int, bool)) []procOwner {
	byPID := map[int]apNode{}
	for _, n := range win {
		byPID[n.PID] = n
	}
	groups := map[string]*procOwner{}
	add := func(key, label string, agent bool, n apNode) {
		g := groups[key]
		if g == nil {
			g = &procOwner{Key: key, Label: label, Agent: agent}
			groups[key] = g
		}
		g.Procs++
		if n.Name == "conhost" || n.Name == "openconsole" {
			g.Consoles++
		}
	}
	for _, n := range win {
		cur := n
		placed := false
		for depth := 0; depth < 40; depth++ {
			if apIsAgent(cur) || agentOfNode(cur) != "" {
				where := "sem terminal do Studio"
				if cur.HasPane {
					where = "no terminal " + strconv.Itoa(cur.Pane)
					if t := titles[cur.Pane]; t != "" {
						where = "no terminal " + t
					}
				}
				add("agent:"+strconv.Itoa(cur.PID), "agente "+cur.Name+" "+where, true, n)
				placed = true
				break
			}
			p, ok := byPID[cur.PPID]
			if ok && strings.HasPrefix(p.Name, "bethstudio-host") && p.Start <= cur.Start+2 {
				// cur é o processo de um terminal: agrupa por terminal (os agentes do
				// WSL rodam no Linux, e no Windows só aparece o wsl.exe deles)
				if paneOf != nil {
					if pn, okp := paneOf(cur); okp {
						label := "terminal " + strconv.Itoa(pn)
						if t := titles[pn]; t != "" {
							label = "terminal " + t
						}
						add("pane:"+strconv.Itoa(pn), label, true, n)
						placed = true
						break
					}
				}
				add("host", "terminais do Studio", false, n)
				placed = true
				break
			}
			if !ok || p.PID == cur.PID || p.Start > cur.Start+2 {
				if apOrphanKind(cur) != "" && !procRoots[cur.Name] {
					add("orphan", "sobras de agentes (quem abriu já saiu)", false, n)
				} else {
					add("windows", "Windows e outros programas", false, n)
				}
				placed = true
				break
			}
			cur = p
		}
		if !placed {
			add("windows", "Windows e outros programas", false, n)
		}
	}
	out := make([]procOwner, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Procs != out[j].Procs {
			return out[i].Procs > out[j].Procs
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// allow: no máximo um aviso por hora para cada chave.
func (w *procCountWatch) allow(key string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		w.last = map[string]time.Time{}
	}
	if t, ok := w.last[key]; ok && now.Sub(t) < time.Hour {
		return false
	}
	w.last[key] = now
	return true
}

// allowTotal: o aviso do total do PC. Urgente: no máximo a cada 30 min.
// Atenção: a cada 4 h, ou antes se o total subiu procsWarnJump desde o último.
func (w *procCountWatch) allowTotal(urgent bool, count int, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		w.last = map[string]time.Time{}
	}
	key, every := "total", procsWarnEvery
	if urgent {
		key, every = "total-urgente", procsUrgEvery
	}
	t, seen := w.last[key]
	if seen && now.Sub(t) < every && !(!urgent && count >= w.lastCount+procsWarnJump) {
		return false
	}
	w.last[key] = now
	w.lastCount = count
	return true
}

// check: o total do PC perto do limite, ou um agente sozinho com processos
// demais (um agente que abre programas para testar e não os fecha).
func (w *procCountWatch) check(win []apNode, now time.Time, titles map[int]string, paneOf func(apNode) (int, bool)) (title, text string, ok bool) {
	consoles := 0
	for _, n := range win {
		if n.Name == "conhost" || n.Name == "openconsole" {
			consoles++
		}
	}
	owners := procOwners(win, titles, paneOf)
	urgent := len(win) >= procsUrgent || consoles >= consolesUrgent
	over := urgent || len(win) >= procsWarn || consoles >= consolesWarn
	for _, o := range owners {
		over = over || (o.Agent && o.Procs >= agentProcsWarn)
	}
	w.mu.Lock()
	w.procs, w.consoles, w.countAt = len(win), consoles, now
	if urgent {
		w.urgentAt = now
	}
	if !over {
		w.alert = nil // a contagem baixou: o sino some
	}
	w.mu.Unlock()
	if urgent || len(win) >= procsWarn || consoles >= consolesWarn {
		if !w.allowTotal(urgent, len(win), now) {
			return "", "", false
		}
		var top []string
		for _, o := range owners {
			if o.Key == "windows" || len(top) == 3 {
				continue
			}
			top = append(top, fmt.Sprintf("%s: %d", o.Label, o.Procs))
		}
		msg := fmt.Sprintf("%d processos e %d consoles abertos; perto disso o Windows começa a falhar e pode travar.", len(win), consoles)
		title := "Processos demais abertos"
		if urgent {
			msg = fmt.Sprintf("%d processos e %d consoles abertos: no travamento de 29/11 eram 676 e 122. Feche o que sobrou dos agentes agora.", len(win), consoles)
			title = "Risco de travar: processos demais"
		}
		if len(top) > 0 {
			msg += " Quem mais abriu: " + strings.Join(top, "; ") + "."
		}
		// o mesmo comando acumulando (órfãos primeiro): os 85 powershell.exe
		// órfãos de 15/12 caíam em "Windows e outros programas" e não apareciam
		if piles := cmdPiles(win, 3); len(piles) > 0 {
			var ps []string
			for _, p := range piles {
				ps = append(ps, cmdPileText(p))
			}
			msg += " Quem mais acumula: " + strings.Join(ps, "; ") + "."
		}
		w.setAlert(title, msg, urgent, now)
		return title, msg, true
	}
	for _, o := range owners {
		if o.Agent && o.Procs >= agentProcsWarn && w.allow(o.Key, now) {
			title := "Processos demais num terminal"
			msg := fmt.Sprintf("%s tem %d processos abertos (%d consoles). Um agente pode estar abrindo programas para testar sem fechar. Veja no Beth Studio os processos deixados pelos agentes.", upperFirst(o.Label), o.Procs, o.Consoles)
			w.setAlert(title, msg, false, now)
			return title, msg, true
		}
	}
	return "", "", false
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// --- memória comprometida quase no fim ------------------------------------------
//
// Em 2026-11-29 a memória comprometida (RAM + arquivo de paginação, 80 GB)
// ficou no limite das 15:24 às 16:10: o host do Studio morreu e depois o PC
// travou, com RAM física sobrando. O WSL (vmmem) segurava 28 GB e o resto
// estava espalhado por 676 processos. O aviso diz quem mais usa.

const memWarnPct = 85

type memWatch struct {
	mu   sync.Mutex
	last time.Time
}

var lowMemory = &memWatch{}

// memTop: os programas com mais memória privada (commit), somados por nome.
func memTop(procs map[int]*procInfo, n int) []string {
	type agg struct {
		name  string
		bytes uint64
		count int
	}
	by := map[string]*agg{}
	for _, p := range procs {
		k := strings.ToLower(p.Name)
		a := by[k]
		if a == nil {
			a = &agg{name: p.Name}
			by[k] = a
		}
		a.bytes += p.Private
		a.count++
	}
	list := make([]*agg, 0, len(by))
	for _, a := range by {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].bytes > list[j].bytes })
	var out []string
	for i := 0; i < len(list) && i < n; i++ {
		a := list[i]
		s := fmt.Sprintf("%s %.1f GB", a.name, float64(a.bytes)/(1<<30))
		if a.count > 1 {
			s = fmt.Sprintf("%s (%d) %.1f GB", a.name, a.count, float64(a.bytes)/(1<<30))
		}
		out = append(out, s)
	}
	return out
}

// check: avisa (no máximo a cada 30 min) quando o commit passa de memWarnPct.
func (w *memWatch) check(used, limit uint64, procs map[int]*procInfo, now time.Time) (title, text string, ok bool) {
	if limit == 0 || used*100 < limit*memWarnPct {
		return "", "", false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.last.IsZero() && now.Sub(w.last) < 30*time.Minute {
		return "", "", false
	}
	w.last = now
	return "Memória quase no fim",
		fmt.Sprintf("%.0f de %.0f GB de memória comprometidos (%d%%). Perto do limite o Windows começa a fechar programas e pode travar. Quem mais usa: %s.",
			float64(used)/(1<<30), float64(limit)/(1<<30), used*100/limit, strings.Join(memTop(procs, 5), "; ")),
		true
}
