package main

// proc_orphans.go — órfãos acumulando: o mesmo comando, com o pai já morto,
// juntando cópias devagar. Em 2026-12-15 havia 85 powershell.exe órfãos
// (~6 GB), todos `powershell.exe -STA ... -File ...\wsl-clip-image.ps1`: um
// serviço do WSL abria um por queda do WSL e nenhum saía. Nenhum aviso viu:
//
//   - "muitas cópias" (proc_storm.go) só conta as abertas nos últimos 2 min;
//   - "processos deixados pelos agentes" só olha as árvores dos terminais;
//   - o aviso do total de processos diz "quem mais abriu" por terminal e
//     agente, e o resto cai em "Windows e outros programas", que não aparece.
//
// Aqui, na mesma leitura de 15 s (sem varredura nova): no Windows, processos
// cujo pai já saiu (PPID ausente, ou reciclado por um processo mais novo),
// agrupados por nome + linha de comando; com orphanPileMin cópias ou mais
// vira aviso (CPUHog Kind "orphans"): bandeja, Studio, aba Início e celular,
// com "Encerrar os órfãos" (só os órfãos daquele comando, com confirmação).
// Só Windows: no Linux todo órfão é adotado pelo init (PPID 1), igual aos
// serviços, e não dá para separar.

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	orphanPileMin    = 5                // cópias órfãs do mesmo comando para avisar
	orphanAlertAgain = 6 * time.Hour    // repete o balão (se ainda estiver lá)
	orphanAlertJump  = 10               // ou antes, se cresceu isso desde o último
	orphanParentSlop = int64(2)         // s: o pai pode ter nascido até 2 s depois (relógio)
	orphanCmdMax     = 70               // tamanho do comando resumido
	orphanHeld       = 6 * time.Hour    // Ignorar
	orphanSnooze     = 1 * time.Hour    // Lembrar em 1 h
	orphanMinAge     = 30 * time.Second // processo recém-nascido ainda pode ser adotado/visto
)

// orphanSkip: nunca entram (sistema, Studio, e programas que vivem sem pai
// por natureza). O resto do sistema fica de fora por não ter linha de
// comando legível (processo protegido) ou por ter o pai vivo.
var orphanSkip = map[string]bool{
	"system": true, "idle": true, "registry": true, "memory compression": true, "secure system": true,
	"smss": true, "csrss": true, "wininit": true, "winlogon": true, "services": true, "lsass": true,
	"lsaiso": true, "svchost": true, "fontdrvhost": true, "dwm": true, "explorer": true, "sihost": true,
	"taskhostw": true, "ctfmon": true, "userinit": true, "logonui": true, "spoolsv": true,
	"searchindexer": true, "msmpeng": true, "audiodg": true, "dllhost": true, "wudfhost": true,
	"bethstudio": true, "bethstudio-web": true, "bethstudio-host": true, "bethstudio-tool": true,
	"wslservice": true, "vmmem": true, "vmmemwsl": true, "vmcompute": true,
}

func orphanSkipName(name string) bool {
	return orphanSkip[name] || strings.HasPrefix(name, "bethstudio")
}

type orphanGroup struct {
	Key    string // nome + comando normalizado
	Name   string
	Cmd    string // linha de comando de exemplo
	Short  string // comando resumido
	Count  int
	Mem    uint64
	PIDs   []int
	Starts []int64
	Oldest int64
}

func orphanCmdKey(name, cmd string) string {
	return name + "\x00" + strings.Join(strings.Fields(strings.ToLower(cmd)), " ")
}

// orphanParentDead: o pai já saiu (ou o PID dele foi reusado por um processo
// mais novo que o filho).
func orphanParentDead(n apNode, byPID map[int]apNode) bool {
	if n.PPID <= 0 {
		return false
	}
	p, ok := byPID[n.PPID]
	return !ok || p.Start > n.Start+orphanParentSlop
}

// findOrphanPiles agrupa os órfãos do Windows por nome + comando e devolve os
// grupos com orphanPileMin cópias ou mais (mais memória primeiro).
func findOrphanPiles(nodes []apNode, now time.Time) []orphanGroup {
	byPID := make(map[int]apNode, len(nodes))
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	cut := now.Add(-orphanMinAge).Unix()
	groups := map[string]*orphanGroup{}
	for _, n := range nodes {
		if n.PID <= 4 || n.Cmd == "" || n.Start > cut || orphanSkipName(n.Name) || !orphanParentDead(n, byPID) {
			continue
		}
		k := orphanCmdKey(n.Name, n.Cmd)
		g := groups[k]
		if g == nil {
			g = &orphanGroup{Key: k, Name: n.Name, Cmd: n.Cmd, Short: orphanShort(n.Name, n.Cmd), Oldest: n.Start}
			groups[k] = g
		}
		g.Count++
		g.Mem += n.Mem
		g.PIDs = append(g.PIDs, n.PID)
		g.Starts = append(g.Starts, n.Start)
		if n.Start < g.Oldest {
			g.Oldest = n.Start
		}
	}
	var out []orphanGroup
	for _, g := range groups {
		if g.Count >= orphanPileMin {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mem != out[j].Mem {
			return out[i].Mem > out[j].Mem
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// cmdArgs separa uma linha de comando do Windows em argumentos (aspas duplas).
func cmdArgs(cmd string) []string {
	var out []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range cmd {
		switch {
		case r == '"':
			quoted = !quoted
			has = true
		case (r == ' ' || r == '\t') && !quoted:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}

var orphanScriptExt = map[string]bool{".ps1": true, ".py": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true,
	".sh": true, ".bat": true, ".cmd": true, ".vbs": true, ".jar": true, ".exe": true}

// orphanShort resume o comando: o programa e o script que ele roda, se houver
// ("powershell wsl-clip-image.ps1"); senão o programa e o começo dos argumentos.
func orphanShort(name, cmd string) string {
	args := cmdArgs(cmd)
	if len(args) > 1 {
		for _, a := range args[1:] {
			p := strings.ReplaceAll(a, `\`, "/")
			if orphanScriptExt[strings.ToLower(path.Ext(p))] {
				return name + " " + path.Base(p)
			}
		}
		rest := strings.Join(args[1:], " ")
		s := name + " " + rest
		if r := []rune(s); len(r) > orphanCmdMax {
			s = string(r[:orphanCmdMax-1]) + "…"
		}
		return s
	}
	return name
}

func gbShort(b uint64) string {
	if b >= 1<<30 {
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(b)/(1<<30)), ".", ",", 1)
	}
	return fmt.Sprintf("%d MB", b>>20)
}

func orphanText(g orphanGroup) string {
	return fmt.Sprintf("%d cópias órfãs de %s (quem abriu já saiu), %s", g.Count, g.Short, gbShort(g.Mem))
}

func orphanID(g orphanGroup) string {
	s := sha1.Sum([]byte(g.Key))
	return "orphans|windows|" + hex.EncodeToString(s[:6])
}

type orphanMonitor struct {
	mu      sync.Mutex
	items   map[string]CPUHog
	groups  map[string]orphanGroup
	alerted map[string]orphanAlert
	held    map[string]time.Time
}

type orphanAlert struct {
	at    time.Time
	count int
}

var orphanPiles = newOrphanMonitor()

func newOrphanMonitor() *orphanMonitor {
	return &orphanMonitor{items: map[string]CPUHog{}, groups: map[string]orphanGroup{}, alerted: map[string]orphanAlert{}, held: map[string]time.Time{}}
}

// set troca os grupos; devolve os que merecem balão agora.
func (m *orphanMonitor) set(gs []orphanGroup, now time.Time) (fresh []orphanGroup) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.held {
		if now.After(t) {
			delete(m.held, id)
		}
	}
	m.items = map[string]CPUHog{}
	m.groups = map[string]orphanGroup{}
	seen := map[string]bool{}
	for _, g := range gs {
		id := orphanID(g)
		seen[id] = true
		if t, ok := m.held[id]; ok && now.Before(t) {
			continue
		}
		m.groups[id] = g
		m.items[id] = CPUHog{ID: id, Kind: "orphans", Side: "windows", Name: g.Name, Cmd: g.Cmd, Label: g.Short,
			Count: g.Count, Mem: g.Mem, Since: g.Oldest, Started: g.Oldest}
		a, ok := m.alerted[id]
		if !ok || now.Sub(a.at) >= orphanAlertAgain || g.Count >= a.count+orphanAlertJump {
			m.alerted[id] = orphanAlert{at: now, count: g.Count}
			fresh = append(fresh, g)
		}
	}
	for id := range m.alerted {
		if !seen[id] {
			delete(m.alerted, id) // sumiu: se voltar, avisa de novo
		}
	}
	return fresh
}

func (m *orphanMonitor) list() []CPUHog {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]CPUHog, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mem > out[j].Mem })
	return out
}

func (m *orphanMonitor) find(id string) (orphanGroup, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[id]
	return g, ok
}

func (m *orphanMonitor) drop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.groups, id)
	delete(m.items, id)
}

func (m *orphanMonitor) hold(id string, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.groups, id)
	delete(m.items, id)
	m.held[id] = until
}

// killOrphans encerra só as cópias órfãs do grupo; chKill confere o início de
// cada PID (PID reciclado não) e recusa o Beth Studio.
func killOrphans(g orphanGroup, kill func(CPUHog) error) (int, error) {
	if orphanSkipName(g.Name) {
		return 0, fmt.Errorf("%s não é encerrado por aqui", g.Name)
	}
	n := 0
	var last error
	for i, pid := range g.PIDs {
		if err := kill(CPUHog{Side: "windows", PID: pid, Name: g.Name, Started: g.Starts[i]}); err != nil {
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

// orphanAction: Encerrar os órfãos / Ignorar / Lembrar em 1 h (Studio e celular).
func orphanAction(id, action, who string) error {
	g, ok := orphanPiles.find(id)
	if !ok {
		return fmt.Errorf("esses órfãos não estão mais na lista")
	}
	switch action {
	case "kill":
		n, err := killOrphans(g, func(it CPUHog) error { return chKill(it, apKey{}) })
		if err != nil {
			return err
		}
		lifeLog(fmt.Sprintf("órfãos: encerrados %d %s: %s", n, who, orphanText(g)))
		orphanPiles.drop(id)
	case "snooze":
		orphanPiles.hold(id, time.Now().Add(orphanSnooze))
	case "ignore":
		orphanPiles.hold(id, time.Now().Add(orphanHeld))
	default:
		return fmt.Errorf("ação desconhecida")
	}
	return nil
}

// orphanScan: chamado na leitura de 15 s (agent_procs_windows.go).
func (h *hub) orphanScan(win []apNode, winOK bool, now time.Time) {
	if !winOK {
		return
	}
	before := len(orphanPiles.list())
	fresh := orphanPiles.set(findOrphanPiles(win, now), now)
	for _, g := range fresh {
		text := orphanText(g)
		trayBalloon("Processos órfãos acumulando", text+". Encerre pelo Beth Studio ou pelo celular.")
		lifeLog("órfãos: " + text)
	}
	if before != 0 || len(orphanPiles.list()) != 0 {
		h.publishCPUHogs(withTitles(cpuHogs.list(), h.paneTitles()))
	}
}

// --- quem mais acumula (aviso do total de processos) -------------------------

// cmdPile: processos com o mesmo nome + comando, vivos ou órfãos.
type cmdPile struct {
	Short   string
	Count   int
	Orphans int
	Mem     uint64
}

// cmdPiles: os n grupos de nome + comando com mais cópias (pelo menos
// orphanPileMin), para o aviso do total de processos dizer o que acumula.
func cmdPiles(nodes []apNode, n int) []cmdPile {
	byPID := make(map[int]apNode, len(nodes))
	for _, x := range nodes {
		byPID[x.PID] = x
	}
	type acc struct {
		cmdPile
		key string
	}
	by := map[string]*acc{}
	for _, x := range nodes {
		if x.PID <= 4 || x.Cmd == "" || x.Name == "svchost" {
			continue
		}
		k := orphanCmdKey(x.Name, x.Cmd)
		a := by[k]
		if a == nil {
			a = &acc{key: k, cmdPile: cmdPile{Short: orphanShort(x.Name, x.Cmd)}}
			by[k] = a
		}
		a.Count++
		a.Mem += x.Mem
		if !orphanSkipName(x.Name) && orphanParentDead(x, byPID) {
			a.Orphans++
		}
	}
	list := make([]*acc, 0, len(by))
	for _, a := range by {
		if a.Count >= orphanPileMin {
			list = append(list, a)
		}
	}
	sort.Slice(list, func(i, j int) bool { // órfãos primeiro: é o que sobra
		if list[i].Orphans != list[j].Orphans {
			return list[i].Orphans > list[j].Orphans
		}
		if list[i].Count != list[j].Count {
			return list[i].Count > list[j].Count
		}
		return list[i].key < list[j].key
	})
	var out []cmdPile
	for i := 0; i < len(list) && i < n; i++ {
		out = append(out, list[i].cmdPile)
	}
	return out
}

func cmdPileText(p cmdPile) string {
	s := fmt.Sprintf("%s ×%d (%s", p.Short, p.Count, gbShort(p.Mem))
	if p.Orphans == p.Count {
		s += ", todos órfãos"
	} else if p.Orphans > 0 {
		s += fmt.Sprintf(", %d órfãos", p.Orphans)
	}
	return s + ")"
}
