package main

// proc_storm.go — enxurrada de processos: o mesmo programa ganhando muitas
// cópias novas em pouco tempo. Em 2026-11-29 o teste chatagentes.test.exe do
// Cardea se chamou em laço (`chatagentes.test.exe debug ...`, `... models`),
// centenas de cópias de 50 MB, até a memória do Windows acabar; nenhum
// processo sozinho crescia, então o detector de fuga (mem_leak.go) não via.
//
//   - enxurrada = stormNew cópias novas do mesmo programa em stormWindow,
//     ainda vivas (stormNewTest para testes de Go e programas da pasta
//     temporária); programas que normalmente têm muitas cópias ficam de fora;
//   - entra no alerta de consumo (CPUHog Kind "storm"): bandeja, Studio e
//     celular, com Encerrar todas;
//   - freio: com stormBrake cópias ou mais e ainda nascendo, o Studio encerra
//     todas sozinho se forem de agente, de terminal do Studio ou de teste
//     temporário (pedido do Rodrigo).

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	stormWindow  = 2 * time.Minute
	stormNew     = 20
	stormNewTest = 10
	stormBrake   = 50
)

// stormSkip: programas que normalmente têm muitas cópias.
var stormSkip = map[string]bool{
	"wsl": true, "wslhost": true, "wslrelay": true, "conhost": true, "openconsole": true, "svchost": true,
	"chrome": true, "msedge": true, "msedgewebview2": true, "brave": true, "firefox": true,
	"runtimebroker": true, "bethstudio-tool": true, "bethstudio-web": true, "bethstudio-host": true,
	"sh": true, "bash": true, "zsh": true, // shells: os comandos de dentro é que contam
	"kworker": true, "systemd": true,
	// o systemd-udevd cria workers curtos a cada canal vmbus/hv_sock que o wsl.exe
	// abre e fecha (~288 eventos por minuto com o WSL saudável): "64 cópias de
	// (udev-worker)" era falso alarme (2026-12-15)
	"(udev-worker)": true, "udev-worker": true, "systemd-udevd": true,
}

// stormTestLike: teste de Go ou programa rodando da pasta temporária.
func stormTestLike(n apNode) bool {
	low := strings.ToLower(strings.ReplaceAll(n.Cmd, `\`, "/"))
	return strings.HasSuffix(n.Name, ".test") || strings.Contains(low, "/go-build") ||
		strings.Contains(low, "/appdata/local/temp/") || strings.HasPrefix(low, "/tmp/")
}

// stormQuietGrace: depois de uma restauração (ou de uma retomada de sessão), as
// cópias de agente e de WSL são filhas dos terminais recriados, não enxurrada.
const stormQuietGrace = 3 * time.Minute

// stormQuiet: restauração em andamento ou terminada há menos de stormQuietGrace.
// Em 2026-11-30 a restauração de 37 terminais retomou 25 sessões do Claude de
// uma vez e o Studio avisou "25 cópias de claude / mobichat-mcp / sessionleader".
type stormQuietGate struct {
	mu     sync.Mutex
	active int
	until  time.Time
}

var stormQuiet = &stormQuietGate{}

func (q *stormQuietGate) begin() {
	q.mu.Lock()
	q.active++
	q.mu.Unlock()
}

// end: a restauração acabou; a folga conta daqui.
func (q *stormQuietGate) end(now time.Time) {
	q.mu.Lock()
	if q.active > 0 {
		q.active--
	}
	q.until = now.Add(stormQuietGrace)
	q.mu.Unlock()
}

// touch: uma sessão foi retomada agora; estende a folga.
func (q *stormQuietGate) touch(now time.Time) {
	q.mu.Lock()
	if t := now.Add(stormQuietGrace); t.After(q.until) {
		q.until = t
	}
	q.mu.Unlock()
}

func (q *stormQuietGate) quiet(now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.active > 0 || now.Before(q.until)
}

// quietFilter: em período de restauração, só ficam as enxurradas de teste
// temporário (o freio dessas continua valendo).
func quietFilter(gs []stormGroup, quiet bool) []stormGroup {
	if !quiet {
		return gs
	}
	var out []stormGroup
	for _, g := range gs {
		if g.Test {
			out = append(out, g)
		}
	}
	return out
}

type stormGroup struct {
	Name    string
	Side    string
	Distro  string
	Total   int
	New     int
	PIDs    []int
	Starts  []int64
	Owner   string
	Pane    *int
	Test    bool
	Example string
}

// findStorms agrupa por nome os processos de um lado e devolve as enxurradas.
func findStorms(side, distro string, nodes []apNode, owner func(apNode) (string, *int), now time.Time) []stormGroup {
	groups := map[string]*stormGroup{}
	cut := now.Add(-stormWindow).Unix()
	for _, n := range nodes {
		if stormSkip[n.Name] || n.PID <= 4 {
			continue
		}
		g := groups[n.Name]
		if g == nil {
			g = &stormGroup{Name: n.Name, Side: side, Distro: distro, Example: n.Cmd}
			groups[n.Name] = g
		}
		g.Total++
		g.PIDs = append(g.PIDs, n.PID)
		g.Starts = append(g.Starts, n.Start)
		if n.Start >= cut {
			g.New++
		}
		if stormTestLike(n) {
			g.Test = true
		}
		if g.Owner == "" && owner != nil {
			g.Owner, g.Pane = owner(n)
		}
	}
	var out []stormGroup
	for _, g := range groups {
		limit := stormNew
		if g.Test {
			limit = stormNewTest
		}
		if g.New >= limit {
			out = append(out, *g)
		}
	}
	return out
}

func stormText(g stormGroup) string {
	where := ""
	if g.Owner != "" {
		where = " (" + g.Owner + ")"
	} else if g.Side == "wsl" {
		where = " (WSL " + g.Distro + ")"
	}
	return fmt.Sprintf("%d cópias de %s%s, %d abertas nos últimos %d min", g.Total, g.Name, where, g.New, int(stormWindow/time.Minute))
}

// stormCanBrake: o freio só encerra o que é de agente, de terminal ou teste temporário.
func stormCanBrake(g stormGroup) bool {
	return !strings.HasPrefix(g.Name, "bethstudio") && (g.Owner != "" || g.Test)
}

type stormMonitor struct {
	mu      sync.Mutex
	items   map[string]CPUHog
	groups  map[string]stormGroup
	alerted map[string]time.Time
	held    map[string]time.Time // Ignorar: fora da lista até essa hora (o freio continua valendo)
}

var procStorms = newStormMonitor()

func newStormMonitor() *stormMonitor {
	return &stormMonitor{items: map[string]CPUHog{}, groups: map[string]stormGroup{}, alerted: map[string]time.Time{}, held: map[string]time.Time{}}
}

func stormID(g stormGroup) string { return "storm|" + g.Side + "|" + g.Distro + "|" + g.Name }

// set troca as enxurradas de um lado; devolve as novas (para o aviso).
func (m *stormMonitor) set(side, distro string, gs []stormGroup, now time.Time) (fresh []stormGroup) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.alerted {
		if now.Sub(t) > time.Hour {
			delete(m.alerted, id)
		}
	}
	for id, t := range m.held {
		if now.After(t) {
			delete(m.held, id)
		}
	}
	for id, g := range m.groups {
		if g.Side == side && g.Distro == distro {
			delete(m.groups, id)
			delete(m.items, id)
		}
	}
	for _, g := range gs {
		id := stormID(g)
		if t, ok := m.held[id]; ok && now.Before(t) {
			continue
		}
		delete(m.held, id)
		m.groups[id] = g
		m.items[id] = CPUHog{ID: id, Kind: "storm", Side: g.Side, Distro: g.Distro, Name: g.Name, Cmd: g.Example,
			Owner: g.Owner, Pane: g.Pane, Count: g.Total, New: g.New, Since: now.Add(-stormWindow).Unix()}
		if t, ok := m.alerted[id]; !ok || now.Sub(t) > 30*time.Minute {
			m.alerted[id] = now
			fresh = append(fresh, g)
		}
	}
	return fresh
}

func (m *stormMonitor) list() []CPUHog {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]CPUHog, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
	return out
}

func (m *stormMonitor) find(id string) (stormGroup, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[id]
	return g, ok
}

func (m *stormMonitor) drop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.groups, id)
	delete(m.items, id)
}

// keepDistros tira as enxurradas das distros do WSL que pararam.
func (m *stormMonitor) keepDistros(alive map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, g := range m.groups {
		if g.Side == "wsl" && !alive[g.Distro] {
			delete(m.groups, id)
			delete(m.items, id)
		}
	}
}

// hold tira da lista até until (Ignorar / Adiar); o freio continua valendo.
func (m *stormMonitor) hold(id string, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.groups, id)
	delete(m.items, id)
	m.held[id] = until
}

// killStorm encerra todas as cópias (conferindo cada uma, PID reciclado não).
// No WSL vai tudo num comando só (um wsl.exe por cópia seria lento demais).
func killStorm(g stormGroup) (int, error) {
	if strings.HasPrefix(g.Name, "bethstudio") {
		return 0, fmt.Errorf("o Beth Studio não é encerrado por aqui")
	}
	if g.Side == "wsl" {
		return stormKillLinux(g)
	}
	n := 0
	var last error
	for i, pid := range g.PIDs {
		it := CPUHog{Side: g.Side, Distro: g.Distro, PID: pid, Name: g.Name, Started: g.Starts[i]}
		if err := chKill(it, apKey{}); err != nil {
			last = err
			continue
		}
		n++
	}
	if n == 0 && last != nil {
		return 0, last
	}
	return n, nil
}
