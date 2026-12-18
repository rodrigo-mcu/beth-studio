package main

// pane_usage.go — CPU e memória de cada terminal, para o indicador no
// cabeçalho do terminal (TerminalView) e para o "Reiniciar sessão" do agente.
//
// Em 2026-11-29 um claude.exe aberto havia 3 h, com conversa longa, gastava
// 105–130% de CPU parado (530 MB) e deixava a digitação no Studio lenta (eco
// de até 1,3 s). Depois de /exit e `claude --resume <id>` no mesmo terminal,
// com a mesma conversa, caiu para 6,6% (406 MB). O problema era o processo
// do Claude Code acumulando estado, não o contexto.
//
// Nada de varredura nova: usa a leitura de processos de 15 s (scanProcesses).
// Cada processo vai para o terminal de onde veio:
//   - Windows: o processo filho direto do bethstudio-host é o shell do
//     terminal (WEZTERM_PANE no ambiente dele); tudo abaixo vai junto;
//   - WSL e Mac: os processos com WEZTERM_PANE (agentes e o shell de login do
//     terminal) e tudo abaixo deles.
// A CPU é a diferença do tempo de CPU entre duas leituras, em % de um núcleo
// (como o top: 100% = um núcleo inteiro).

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limiares do destaque "pesado" (documentados em FEATURES.md):
//   - CPU do agente >= paneHotCPU em paneHotScans leituras seguidas (30 s) com
//     o agente ocioso (a interface sabe se ele está rodando pela tela), ou
//   - memória do processo do agente >= paneHeavyMem.
//
// Um Claude ocioso saudável fica abaixo de 10%; trabalhando, passa de 50% em
// rajadas, por isso a condição de CPU só vale com o agente parado.
const (
	paneHotCPU   = 50.0
	paneHotScans = 2
	paneHeavyMem = 1 << 30
)

// paneProcUse: um programa do terminal (somado por nome).
type paneProcUse struct {
	Name  string  `json:"name"`
	Side  string  `json:"side,omitempty"` // "wsl" quando é do Linux
	CPU   float64 `json:"cpu"`            // % de um núcleo
	Mem   uint64  `json:"mem"`
	Count int     `json:"count,omitempty"`
}

// paneAgentUse: o agente do terminal (o mais antigo).
type paneAgentUse struct {
	Agent   string  `json:"agent"` // claude, codex, ...
	Name    string  `json:"name"`  // executável
	PID     int     `json:"pid"`
	Start   int64   `json:"start"`
	Side    string  `json:"side"` // windows | wsl | mac
	Distro  string  `json:"distro,omitempty"`
	CPU     float64 `json:"cpu"`
	Mem     uint64  `json:"mem"`
	Hot     int     `json:"hot"` // leituras seguidas com CPU >= paneHotCPU
	Session string  `json:"session,omitempty"`
	Cwd     string  `json:"cwd,omitempty"`
	// Resume: o Studio sabe retomar esta sessão (hoje: Claude com id conhecido).
	Resume bool `json:"resume,omitempty"`
	// Title: o nome da sessão do agente (agent_title.go), para a interface
	// sugerir como nome da aba; TitleSource: "user" (/rename) ou "ai".
	Title       string `json:"title,omitempty"`
	TitleSource string `json:"title_source,omitempty"`
	// SessionBytes: tamanho do .jsonl da sessão do Claude; Compacts: quantas
	// compactações ele tem (CompactsKnown = contagem completa). session_handoff.go.
	SessionBytes  int64 `json:"session_bytes,omitempty"`
	Compacts      int   `json:"compacts,omitempty"`
	CompactsKnown bool  `json:"compacts_known,omitempty"`
	// LostName: o nome que a sessão tinha e a sessão atual não mostra (a cópia
	// para outra conta cria outra sessão sem o nome; session_names.go).
	LostName string `json:"lost_name,omitempty"`

	cmd      string // linha de comando (não vai para a interface)
	sessName string // Claude no Windows: "name" do registro do processo
}

// PaneUsage: o consumo de um terminal.
type PaneUsage struct {
	Pane  int           `json:"pane"`
	CPU   float64       `json:"cpu"`
	Mem   uint64        `json:"mem"`
	Procs int           `json:"procs"`
	Top   []paneProcUse `json:"top,omitempty"`
	Agent *paneAgentUse `json:"agent,omitempty"`
	// HeavyMem / HotCPU: as duas condições do destaque; a interface junta
	// HotCPU com "agente ocioso".
	HeavyMem bool `json:"heavy_mem,omitempty"`
	HotCPU   bool `json:"hot_cpu,omitempty"`
	// BigSession: o .jsonl da sessão do Claude passou do limite de
	// Configurações > Retomar sessões (retomar fica pesado; handoff).
	BigSession bool `json:"big_session,omitempty"`

	// Consoles: conhost/OpenConsole debaixo do terminal (Windows; idle_panes.go)
	Consoles int `json:"consoles,omitempty"`
}

// paneSide: a leitura de um lado (Windows, uma distro do WSL, o Mac).
type paneSide struct {
	Side   string
	Distro string
	Nodes  []apNode
	// At decide o terminal de um processo olhando só ele e o pai:
	// found = é o processo raiz de um terminal; stop = parar de subir.
	At func(cur, parent apNode, hasParent bool) (pane int, found, stop bool)
}

// paneAtEnv: lados em que o terminal vem só do WEZTERM_PANE (WSL, Mac).
func paneAtEnv(cur, _ apNode, _ bool) (int, bool, bool) {
	if cur.HasPane {
		return cur.Pane, true, false
	}
	return 0, false, false
}

// paneAtWindows: o filho direto do host é o shell do terminal. hostPID > 0:
// só o host deste Studio (um host de teste ou de outro Studio tem os mesmos
// números de terminal). O WEZTERM_PANE de cada processo não basta pelo mesmo
// motivo: vale só o do filho do nosso host.
func paneAtWindows(paneOf func(apNode) (int, bool), hostPID int) func(cur, parent apNode, hasParent bool) (int, bool, bool) {
	return func(cur, parent apNode, hasParent bool) (int, bool, bool) {
		if hasParent && strings.HasPrefix(parent.Name, "bethstudio-host") && parent.Start <= cur.Start+2 {
			if hostPID > 0 && parent.PID != hostPID {
				return 0, false, true
			}
			if paneOf != nil {
				if pn, ok := paneOf(cur); ok {
					return pn, true, false
				}
			}
			return 0, false, true
		}
		return 0, false, false
	}
}

// attributePanes: PID -> terminal (só os processos que são de algum terminal).
func attributePanes(nodes []apNode, at func(cur, parent apNode, hasParent bool) (int, bool, bool)) map[int]int {
	byPID := make(map[int]apNode, len(nodes))
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	memo := make(map[int]int, len(nodes)) // -1 = de nenhum terminal
	for _, n := range nodes {
		var chain []int
		cur := n
		res := -1
		for depth := 0; depth < 40; depth++ {
			if v, ok := memo[cur.PID]; ok {
				res = v
				break
			}
			chain = append(chain, cur.PID)
			p, ok := byPID[cur.PPID]
			if ok && (p.PID == cur.PID || p.Start > cur.Start+2) {
				ok = false // PID reciclado: o "pai" nasceu depois
			}
			pn, found, stop := at(cur, p, ok)
			if found {
				res = pn
				break
			}
			if stop || !ok {
				break
			}
			cur = p
		}
		for _, pid := range chain {
			memo[pid] = res
		}
	}
	out := map[int]int{}
	for pid, pn := range memo {
		if pn >= 0 {
			out[pid] = pn
		}
	}
	return out
}

type paneCPUSample struct {
	sec float64
	at  time.Time
}

// paneUsageTracker guarda o tempo de CPU da leitura anterior de cada
// processo e quantas leituras seguidas o agente de cada terminal ficou quente.
type paneUsageTracker struct {
	mu   sync.Mutex
	cpu  map[apKey]paneCPUSample
	hot  map[apKey]int
	last map[int]PaneUsage
}

var paneUsage = &paneUsageTracker{cpu: map[apKey]paneCPUSample{}, hot: map[apKey]int{}, last: map[int]PaneUsage{}}

// update calcula o consumo por terminal. session dá a sessão conhecida do
// agente (Claude) do terminal, "" se não souber.
//
// keep diz quais terminais entram (os da lista deste Studio; nil = todos).
func (t *paneUsageTracker) update(sides []paneSide, now time.Time, keep func(pane int) bool, session func(pane int, a apNode, side string) (id, cwd string)) map[int]PaneUsage {
	t.mu.Lock()
	defer t.mu.Unlock()
	type acc struct {
		u     PaneUsage
		by    map[string]*paneProcUse
		agent *apNode
		aSide paneSide
	}
	panes := map[int]*acc{}
	seen := map[apKey]bool{}
	cpuOf := map[apKey]float64{}
	for _, s := range sides {
		owner := attributePanes(s.Nodes, s.At)
		for _, n := range s.Nodes {
			k := apKey{Side: s.Side, Distro: s.Distro, PID: n.PID, Start: n.Start}
			seen[k] = true
			cpu := 0.0
			if prev, ok := t.cpu[k]; ok {
				if dt := now.Sub(prev.at).Seconds(); dt > 0 && n.CPUSec >= prev.sec {
					cpu = (n.CPUSec - prev.sec) / dt * 100
				}
			}
			t.cpu[k] = paneCPUSample{sec: n.CPUSec, at: now}
			cpuOf[k] = cpu
			pn, ok := owner[n.PID]
			if !ok || (keep != nil && !keep(pn)) {
				continue
			}
			a := panes[pn]
			if a == nil {
				a = &acc{u: PaneUsage{Pane: pn}, by: map[string]*paneProcUse{}}
				panes[pn] = a
			}
			a.u.CPU += cpu
			a.u.Mem += n.Mem
			a.u.Procs++
			if n.Name == "conhost" || n.Name == "openconsole" {
				a.u.Consoles++
			}
			side := ""
			if s.Side == "wsl" {
				side = "wsl"
			}
			key := side + "|" + n.Name
			p := a.by[key]
			if p == nil {
				p = &paneProcUse{Name: n.Name, Side: side}
				a.by[key] = p
			}
			p.CPU += cpu
			p.Mem += n.Mem
			p.Count++
			if agentOfNode(n) != "" && (a.agent == nil || n.Start < a.agent.Start) {
				nn := n
				a.agent, a.aSide = &nn, s
			}
		}
	}
	for k := range t.cpu {
		if !seen[k] {
			delete(t.cpu, k)
		}
	}
	hotSeen := map[apKey]bool{}
	out := make(map[int]PaneUsage, len(panes))
	for pn, a := range panes {
		var top []paneProcUse
		for _, p := range a.by {
			p.CPU = round1(p.CPU)
			if p.Count == 1 {
				p.Count = 0
			}
			top = append(top, *p)
		}
		sort.Slice(top, func(i, j int) bool {
			if top[i].CPU != top[j].CPU {
				return top[i].CPU > top[j].CPU
			}
			if top[i].Mem != top[j].Mem {
				return top[i].Mem > top[j].Mem
			}
			return top[i].Name < top[j].Name
		})
		if len(top) > 4 {
			top = top[:4]
		}
		a.u.Top = top
		a.u.CPU = round1(a.u.CPU)
		if a.agent != nil {
			n := *a.agent
			k := apKey{Side: a.aSide.Side, Distro: a.aSide.Distro, PID: n.PID, Start: n.Start}
			cpu := cpuOf[k]
			hot := 0
			if cpu >= paneHotCPU {
				hot = t.hot[k] + 1
			}
			t.hot[k] = hot
			hotSeen[k] = true
			au := &paneAgentUse{Agent: agentOfNode(n), Name: n.Name, PID: n.PID, Start: n.Start, Side: a.aSide.Side,
				Distro: a.aSide.Distro, CPU: round1(cpu), Mem: n.Mem, Hot: hot, Cwd: n.Cwd, cmd: n.Cmd, sessName: n.SessName}
			if session != nil && au.Agent == "claude" {
				if id, cwd := session(pn, n, a.aSide.Side); id != "" {
					au.Session, au.Resume = id, true
					if cwd != "" {
						au.Cwd = cwd
					}
				}
			}
			a.u.Agent = au
			a.u.HeavyMem = n.Mem >= paneHeavyMem
			a.u.HotCPU = hot >= paneHotScans
		}
		out[pn] = a.u
	}
	for k := range t.hot {
		if !hotSeen[k] {
			delete(t.hot, k)
		}
	}
	t.last = out
	return out
}

// withTitles põe o nome da sessão no agente de cada terminal (cópias: a
// leitura anterior pode estar com outra goroutine).
func (t *paneUsageTracker) withTitles(titles map[int]sessionTitle) map[int]PaneUsage {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[int]PaneUsage, len(t.last))
	for pn, u := range t.last {
		if tt, ok := titles[pn]; ok && u.Agent != nil {
			a := *u.Agent
			a.Title, a.TitleSource = tt.Title, tt.Source
			u.Agent = &a
		}
		out[pn] = u
	}
	t.last = out
	return out
}

// withLostNames: observa o nome da sessão de cada Claude (session_names.go) e marca
// os terminais cuja sessão perdeu o nome.
func (t *paneUsageTracker) withLostNames(store *sessionNameStore) map[int]PaneUsage {
	t.mu.Lock()
	defer t.mu.Unlock()
	seen := map[int]paneNameSeen{}
	for pn, u := range t.last {
		if a := u.Agent; a != nil && a.Agent == "claude" && a.Session != "" {
			seen[pn] = paneNameSeen{Session: a.Session, Title: a.Title, Source: a.TitleSource}
		}
	}
	lost := store.Observe(seen)
	out := make(map[int]PaneUsage, len(t.last))
	for pn, u := range t.last {
		if u.Agent != nil && (u.Agent.LostName != "" || lost[pn] != "") {
			a := *u.Agent
			a.LostName = lost[pn]
			u.Agent = &a
		}
		out[pn] = u
	}
	t.last = out
	return out
}

// titleRequests: o que procurar para cada terminal com agente. A pasta do
// agente, ou a do terminal quando o processo não diz (Codex e Cursor no
// Windows).
func titleRequests(m map[int]PaneUsage, paneCwd map[int]string) []agentTitleReq {
	var reqs []agentTitleReq
	for pn, u := range m {
		a := u.Agent
		if a == nil {
			continue
		}
		r := agentTitleReq{Pane: pn, Agent: a.Agent, Side: a.Side, Distro: a.Distro, PID: a.PID, Start: a.Start,
			Session: a.Session, Cwd: a.Cwd, Cmd: a.cmd, Fallback: a.sessName}
		if r.Cwd == "" {
			r.Cwd = paneCwd[pn]
		}
		switch r.Agent {
		case "claude":
			if r.Session == "" && r.Fallback == "" {
				continue
			}
		case "codex", "cursor":
			if r.Cwd == "" {
				continue
			}
		default:
			continue // os outros agentes não guardam nome de sessão
		}
		reqs = append(reqs, r)
	}
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].Pane < reqs[j].Pane })
	markAmbiguous(reqs)
	return reqs
}

// snapshot: cópia da última leitura (idle_panes.go).
func (t *paneUsageTracker) snapshot() map[int]PaneUsage {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[int]PaneUsage, len(t.last))
	for k, v := range t.last {
		out[k] = v
	}
	return out
}

func (t *paneUsageTracker) get(pane int) (PaneUsage, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	u, ok := t.last[pane]
	return u, ok
}

// sessionForPane: a sessão do Claude que o hook (agent_resume.go) gravou para
// o terminal, se é deste processo (gravada depois que ele abriu e não
// encerrada); senão a do registro do próprio Claude (só Windows, por PID).
func sessionForPane(recs []agentRecord, pane int, a apNode) (id, cwd string) {
	var best *agentRecord
	for i := range recs {
		r := &recs[i]
		if r.Pane != pane || r.Agent != "claude" || r.Ended != 0 || r.At < a.Start-30 {
			continue
		}
		if best == nil || r.At > best.At {
			best = r
		}
	}
	if best != nil {
		return best.SessionID, best.Cwd
	}
	if agentSessionIDRe.MatchString(a.Session) {
		return a.Session, a.Cwd
	}
	return "", ""
}

// publishPaneUsage espalha {"ev":"pane_usage","panes":{"3":{...}}}.
func (h *hub) publishPaneUsage(m map[int]PaneUsage) {
	obj := make(map[string]PaneUsage, len(m))
	for k, v := range m {
		obj[strconv.Itoa(k)] = v
	}
	b, err := json.Marshal(map[string]any{"ev": "pane_usage", "panes": obj})
	if err != nil {
		return
	}
	h.mu.Lock()
	h.paneUsageMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// ourHostPID: o PID do host deste Studio (0 = não sei).
func ourHostPID() int {
	id, _, _ := strings.Cut(settings.hostID(), "@")
	n, _ := strconv.Atoi(strings.TrimSpace(id))
	return n
}

// feedPaneUsage: chamado a cada leitura de processos. Só os terminais da
// lista deste Studio (no WSL o WEZTERM_PANE de outro host repetiria números).
func (h *hub) feedPaneUsage(sides []paneSide, now time.Time) {
	recs := agentRecordsFor(agentSessionsDir(), settings.hostID())
	var known map[int]bool
	paneCwd := map[int]string{}
	if panes := h.sysmonPanes(); len(panes) > 0 {
		known = map[int]bool{}
		for _, p := range panes {
			known[p.ID] = true
			if p.Kind == "wsl" {
				paneCwd[p.ID] = wslLinuxCwd(p.CWD)
			} else {
				paneCwd[p.ID] = windowsCwd(p.CWD)
			}
		}
	}
	m := paneUsage.update(sides, now, func(pane int) bool { return known == nil || known[pane] },
		func(pane int, a apNode, _ string) (string, string) { return sessionForPane(recs, pane, a) })
	if reqs := titleRequests(m, paneCwd); len(reqs) > 0 {
		m = paneUsage.withTitles(agentTitles.resolve(reqs, now))
		m = paneUsage.withLostNames(sessionNames)
	}
	m = feedSessionSizes(m, now)
	paneQuiet.note(m, now) // "Terminais parados" (idle_panes.go)
	h.publishPaneUsage(m)
}
