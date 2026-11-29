package main

// mem_leak.go — fuga de memória: um processo que cresce sem parar (um agente
// com bug, um subprocesso dele, um teste). Em 2026-11-29 o PC travou duas
// vezes com o Rodrigo fora do escritório: a memória comprometida esgotou sem
// ninguém usar o PC.
//
//   - fuga = cresceu memLeakGrowth em memLeakWindow, ou passou de memLeakBig;
//   - entra no alerta de consumo (CPUHog com Kind "mem"): bandeja, barra de
//     abas do Studio e a página do celular, com Encerrar;
//   - freio de emergência (pedido do Rodrigo): com a memória do Windows em
//     memBrakePct, ou a do WSL abaixo de wslBrakeAvailPct livre, o Studio
//     encerra sozinho o processo de fuga que mais cresceu, desde que seja de
//     um terminal do Studio ou de um agente (nunca o próprio Studio, nunca um
//     programa da pessoa aberto fora dos terminais).

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	memLeakWindow    = 10 * time.Minute
	memLeakGrowth    = 2 << 30
	memLeakBig       = 8 << 30
	memBrakePct      = 95
	wslBrakeAvailPct = 3
)

type memSample struct {
	at    time.Time
	bytes uint64
}

type memLeakMonitor struct {
	mu      sync.Mutex
	series  map[apKey][]memSample
	items   map[apKey]CPUHog
	alerted map[apKey]bool
}

var memLeaks = &memLeakMonitor{series: map[apKey][]memSample{}, items: map[apKey]CPUHog{}, alerted: map[apKey]bool{}}

// memLeakSkip: contas do sistema e a VM do WSL (os processos de lá entram um por um).
func memLeakSkip(name string) bool {
	switch strings.ToLower(strings.TrimSuffix(name, ".exe")) {
	case "system", "idle", "registry", "memory compression", "vmmem", "vmmemwsl", "secure system":
		return true
	}
	return false
}

// update recebe a leitura de um lado (bytes por processo: privada no Windows,
// RSS no Linux) e devolve as fugas novas. owner diz de quem é (terminal ou
// agente); "" = programa da pessoa fora dos terminais.
func (m *memLeakMonitor) update(side, distro string, nodes []apNode, bytes func(apNode) uint64, owner func(apNode) (string, *int), now time.Time) (fresh []CPUHog) {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[apKey]bool{}
	for _, n := range nodes {
		if memLeakSkip(n.Name) || n.PID <= 4 {
			continue
		}
		k := apKey{Side: side, Distro: distro, PID: n.PID, Start: n.Start}
		seen[k] = true
		b := bytes(n)
		s := append(m.series[k], memSample{now, b})
		for len(s) > 1 && now.Sub(s[0].at) > memLeakWindow+time.Minute {
			s = s[1:]
		}
		m.series[k] = s
		var growth uint64
		if len(s) > 1 && now.Sub(s[0].at) >= memLeakWindow-2*time.Minute && b > s[0].bytes {
			growth = b - s[0].bytes
		}
		if growth < memLeakGrowth && b < memLeakBig {
			delete(m.items, k)
			continue
		}
		label, pane := owner(n)
		it := CPUHog{ID: "mem|" + k.id(), Kind: "mem", Side: side, Distro: distro, PID: n.PID, Name: n.Name, Cmd: n.Cmd,
			Mem: b, Growth: growth, Since: s[0].at.Unix(), Started: n.Start, Owner: label, Pane: pane}
		m.items[k] = it
		if !m.alerted[k] {
			m.alerted[k] = true
			fresh = append(fresh, it)
		}
	}
	for k := range m.series {
		if k.Side == side && k.Distro == distro && !seen[k] {
			delete(m.series, k)
			delete(m.items, k)
			delete(m.alerted, k)
		}
	}
	return fresh
}

func (m *memLeakMonitor) list() []CPUHog {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]CPUHog, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Growth > out[j].Growth || (out[i].Growth == out[j].Growth && out[i].Mem > out[j].Mem) })
	return out
}

func (m *memLeakMonitor) drop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, it := range m.items {
		if it.ID == id {
			delete(m.items, k)
		}
	}
}

func (m *memLeakMonitor) find(id string) (CPUHog, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.ID == id {
			return it, true
		}
	}
	return CPUHog{}, false
}

// brakeCandidate: a fuga de um lado que mais cresceu e que pode ser encerrada
// sozinha (de um terminal ou de um agente, nunca do Studio).
func brakeCandidate(items []CPUHog, side string) (CPUHog, bool) {
	var best CPUHog
	found := false
	for _, it := range items {
		if it.Side != side || it.Owner == "" || strings.HasPrefix(strings.ToLower(it.Name), "bethstudio") {
			continue
		}
		if !found || it.Growth > best.Growth || (it.Growth == best.Growth && it.Mem > best.Mem) {
			best, found = it, true
		}
	}
	return best, found
}

func memLeakText(it CPUHog) string {
	where := ""
	if it.Owner != "" {
		where = " (" + it.Owner + ")"
	} else if it.Side == "wsl" {
		where = " (WSL " + it.Distro + ")"
	}
	grow := ""
	if it.Growth > 0 {
		grow = fmt.Sprintf(", cresceu %s em %d min", gbText(it.Growth), int(memLeakWindow/time.Minute))
	}
	return fmt.Sprintf("%s (PID %d)%s usa %s%s", it.Name, it.PID, where, gbText(it.Mem), grow)
}

// memOwner: o dono de um processo para o aviso e para o freio: o terminal do
// Studio (WEZTERM_PANE do processo de topo) ou o agente; "" se não for de terminal nem de agente.
func memOwner(nodes []apNode, paneOf func(apNode) (int, bool), titles map[int]string) func(apNode) (string, *int) {
	byPID := map[int]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	return func(n apNode) (string, *int) {
		cur := n
		for i := 0; i < 40; i++ {
			if apIsAgent(cur) || agentOfNode(cur) != "" {
				if cur.HasPane {
					p := cur.Pane
					return "agente " + cur.Name + " no terminal " + paneTitle(titles, p), &p
				}
				l := "agente " + cur.Name
				if cur.Cwd != "" {
					l += " em " + ponteFolderBase(cur.Cwd)
				}
				return l, nil
			}
			p, ok := byPID[cur.PPID]
			if !ok || p.PID == cur.PID || p.Start > cur.Start+2 {
				if apOrphanKind(cur) != "" {
					return "sobra de agente", nil
				}
				return "", nil
			}
			if strings.HasPrefix(p.Name, "bethstudio-host") && paneOf != nil {
				if pn, ok := paneOf(cur); ok {
					return "terminal " + paneTitle(titles, pn), &pn
				}
				return "terminal do Studio", nil
			}
			cur = p
		}
		return "", nil
	}
}

func paneTitle(titles map[int]string, p int) string {
	if t := titles[p]; t != "" {
		return t
	}
	return strconv.Itoa(p)
}
