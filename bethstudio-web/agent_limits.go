package main

// agent_limits.go — limites para o que os agentes deixam rodando (2026-11-29:
// a memória do PC esgotou com o WSL no teto e centenas de processos de agentes
// e testes esquecidos; o Rodrigo pediu para o Studio limitar).
//
//   - sobras de agente (o agente já saiu) são encerradas sozinhas depois de
//     apAutoKillAfter, com registro; um agente vivo nunca é tocado;
//   - um agente que, somado a tudo que abriu, passa de agentMemWarn ganha um
//     aviso com o terminal e o que mais pesa;
//   - a memória de dentro do WSL (MemAvailable do Linux) quase no fim também
//     avisa, com os programas que mais usam lá dentro.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	apAutoKillAfter = 15 * time.Minute
	agentMemWarn    = 4 << 30 // por agente, com tudo que ele abriu
	wslAvailWarnPct = 10      // MemAvailable abaixo disso do total
)

// --- sobras encerradas sozinhas --------------------------------------------------

// autoKillOrphans encerra os itens órfãos (o agente já saiu) que rodam há mais
// de apAutoKillAfter. Devolve o que encerrou.
func autoKillOrphans(items []AgentProc, now time.Time, kill func(AgentProc) error) []AgentProc {
	var done []AgentProc
	for _, it := range items {
		if !it.Orphan || it.Via != "" || now.Unix()-it.Started < int64(apAutoKillAfter/time.Second) {
			continue
		}
		if kill(it) == nil {
			done = append(done, it)
		}
	}
	return done
}

// --- memória por agente -------------------------------------------------------------

type agentMem struct {
	Key   string
	Label string
	Bytes uint64
	Top   []string
}

// agentMemUse soma a memória de cada agente e de tudo que ele abriu (pelo pai).
// label dá o nome do agente para o aviso.
func agentMemUse(nodes []apNode, label func(agent apNode) string) []agentMem {
	byPID := map[int]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	owner := func(n apNode) (apNode, bool) {
		cur := n
		for i := 0; i < 40; i++ {
			if apIsAgent(cur) || agentOfNode(cur) != "" {
				return cur, true
			}
			p, ok := byPID[cur.PPID]
			if !ok || p.PID == cur.PID || p.Start > cur.Start+2 {
				return apNode{}, false
			}
			cur = p
		}
		return apNode{}, false
	}
	type acc struct {
		agent apNode
		total uint64
		by    map[string]uint64
	}
	groups := map[int]*acc{}
	for _, n := range nodes {
		a, ok := owner(n)
		if !ok {
			continue
		}
		g := groups[a.PID]
		if g == nil {
			g = &acc{agent: a, by: map[string]uint64{}}
			groups[a.PID] = g
		}
		g.total += n.Mem
		g.by[n.Name] += n.Mem
	}
	var out []agentMem
	for _, g := range groups {
		type kv struct {
			k string
			v uint64
		}
		var parts []kv
		for k, v := range g.by {
			parts = append(parts, kv{k, v})
		}
		sort.Slice(parts, func(i, j int) bool { return parts[i].v > parts[j].v })
		var top []string
		for i := 0; i < len(parts) && i < 3; i++ {
			top = append(top, fmt.Sprintf("%s %s", parts[i].k, gbText(parts[i].v)))
		}
		out = append(out, agentMem{Key: strconv.Itoa(g.agent.PID) + "@" + strconv.FormatInt(g.agent.Start, 10),
			Label: label(g.agent), Bytes: g.total, Top: top})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	return out
}

func gbText(b uint64) string {
	return strings.Replace(fmt.Sprintf("%.1f GB", float64(b)/(1<<30)), ".", ",", 1)
}

type hourlyWatch struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (w *hourlyWatch) allow(key string, now time.Time, every time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		w.last = map[string]time.Time{}
	}
	if t, ok := w.last[key]; ok && now.Sub(t) < every {
		return false
	}
	w.last[key] = now
	return true
}

var agentMemAlerts = &hourlyWatch{}

// checkAgentMem: avisa (uma vez por hora por agente) quem passou de agentMemWarn.
func checkAgentMem(use []agentMem, now time.Time) (title, text string, ok bool) {
	for _, a := range use {
		if a.Bytes < agentMemWarn || !agentMemAlerts.allow(a.Key, now, time.Hour) {
			continue
		}
		return "Um agente está usando muita memória",
			fmt.Sprintf("O %s usa %s com o que abriu (%s). Feche o que ele não precisa mais (navegador, servidor, testes) ou peça para ele encerrar.",
				a.Label, gbText(a.Bytes), strings.Join(a.Top, "; ")), true
	}
	return "", "", false
}

// --- memória de dentro do WSL --------------------------------------------------------

type linuxMemInfo struct {
	Total, Avail, SwapTotal, SwapFree uint64 // bytes
}

// apLinuxMemScript: uma linha MEM com a memória do Linux (kB), junto da leitura de processos.
const apLinuxMemScript = `; awk '/^MemTotal:|^MemAvailable:|^SwapTotal:|^SwapFree:/{v[$1]=$2} END{print "MEM", v["MemTotal:"], v["MemAvailable:"], v["SwapTotal:"], v["SwapFree:"]}' /proc/meminfo`

func parseLinuxMem(out string) (linuxMemInfo, bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 5 || f[0] != "MEM" {
			continue
		}
		var v [4]uint64
		for i := range v {
			n, err := strconv.ParseUint(f[i+1], 10, 64)
			if err != nil {
				return linuxMemInfo{}, false
			}
			v[i] = n * 1024
		}
		return linuxMemInfo{Total: v[0], Avail: v[1], SwapTotal: v[2], SwapFree: v[3]}, v[0] > 0
	}
	return linuxMemInfo{}, false
}

var wslMemAlerts = &hourlyWatch{}

// checkWSLMem: a memória disponível do Linux abaixo de wslAvailWarnPct.
func checkWSLMem(distro string, m linuxMemInfo, nodes []apNode, now time.Time) (title, text string, ok bool) {
	if m.Total == 0 || m.Avail*100 >= m.Total*wslAvailWarnPct || !wslMemAlerts.allow(distro, now, 30*time.Minute) {
		return "", "", false
	}
	by := map[string]uint64{}
	count := map[string]int{}
	for _, n := range nodes {
		by[n.Name] += n.Mem
		count[n.Name]++
	}
	type kv struct {
		k string
		v uint64
	}
	var parts []kv
	for k, v := range by {
		parts = append(parts, kv{k, v})
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].v > parts[j].v })
	var top []string
	for i := 0; i < len(parts) && i < 5; i++ {
		s := parts[i].k + " " + gbText(parts[i].v)
		if count[parts[i].k] > 1 {
			s = fmt.Sprintf("%s (%d) %s", parts[i].k, count[parts[i].k], gbText(parts[i].v))
		}
		top = append(top, s)
	}
	swap := ""
	if m.SwapTotal > 0 {
		swap = fmt.Sprintf(", swap %s livre de %s", gbText(m.SwapFree), gbText(m.SwapTotal))
	}
	return "Memória do WSL quase no fim",
		fmt.Sprintf("No WSL %s restam %s de %s%s. Quem mais usa: %s.", distro, gbText(m.Avail), gbText(m.Total), swap, strings.Join(top, "; ")),
		true
}

// wslMemNow: a última memória lida de cada distro (apLinuxNodes).
var wslMemNow sync.Map
