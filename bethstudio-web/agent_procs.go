package main

// agent_procs.go — "Processos deixados pelos agentes".
//
// Um agente (Claude Code) que roda um comando pelo shell (npm run dev, build,
// Chrome headless, servidor) às vezes o deixa rodando. A cada minuto o Studio
// olha a árvore de processos do Windows e de cada distro do WSL que já está
// rodando (nunca liga uma parada), acha os processos iniciados por comando de
// um agente e, os que passaram do tempo (padrão 30 min), vão para uma faixa
// no Studio e para um aviso na bandeja, com Encerrar, Ignorar e Lembrar em 1 h.
// Nada é encerrado sem a pessoa pedir.
//
// "Iniciado por comando do agente": descendente do agente por um shell
// (claude -> bash -> npm -> node). Filhos diretos do agente que não são shell
// são servidores MCP e ficam de fora, assim como os hooks do Beth Studio e o
// que tiver "mcp" na linha de comando. Um processo visto assim continua na
// lista quando o agente sai (fica órfão), enquanto o mesmo processo existir.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// --- modelo neutro (Windows e Linux) -------------------------------------

// apNode: um processo, do Windows ou do Linux.
type apNode struct {
	PID, PPID int
	Name      string // nome do executável, minúsculo, sem .exe
	Cmd       string
	Start     int64   // unix (s)
	CPUSec    float64 // tempo de CPU acumulado (s)
	Mem       uint64  // bytes
	Cwd       string  // só do agente, quando se sabe
	Pane      int     // WEZTERM_PANE do processo (só dos agentes), se HasPane
	HasPane   bool
	TTY       string      // Linux: o terminal do agente (/dev/pts/N); vazio = sem terminal
	Session   string      // Windows: a sessão do claude no registro do próprio Claude
	SessName  string      // Windows: o nome que a pessoa deu à sessão (registro do Claude)
	Live      *claudeLive // WSL: a sessão atual do claude, pelo registro dele (agent_resume_follow.go)
	Held      []codexHeld // Codex: as conversas que o processo mantém abertas (chat_agents.go)
	OtherData bool        // OpenCode com os dados fora da pasta padrão (chat_agents.go)
}

// apKey identifica um processo sem confundir PIDs reciclados.
type apKey struct {
	Side   string // windows | wsl
	Distro string
	PID    int
	Start  int64
}

func (k apKey) id() string {
	return fmt.Sprintf("%s|%s|%d|%d", k.Side, k.Distro, k.PID, k.Start)
}

var apShells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "fish": true, "pwsh": true, "powershell": true}

// apSkip: nunca são "deixados pelo agente".
func apSkip(n apNode) bool {
	switch n.Name {
	case "claude", "claude.exe", "conhost", "openconsole", "node-pty", "winpty-agent",
		"wsl": // o wsl.exe só repassa: o comando aparece do lado do WSL, com a CPU de verdade
		return true
	}
	if strings.HasPrefix(n.Name, "bethstudio") {
		return true // hooks e ferramentas do próprio Studio (ponte-hook, agent-hook)
	}
	return strings.Contains(strings.ToLower(n.Cmd), "mcp")
}

func apIsAgent(n apNode) bool { return n.Name == "claude" }

// apIsWSLExec: no WSL, o shell de um comando mandado do Windows com
// `wsl.exe -e bash -lc "..."` (o jeito de um agente do Windows rodar algo no
// Linux). Ele é filho de um Relay(N) do /init, não de um claude, e por isso
// não era visto: um `find /` de horas ficava fora da faixa. Os terminais do
// Studio também nascem do Relay, mas como shell interativo (-bash), sem -c.
func apIsWSLExec(n apNode, parent apNode) bool {
	if !apShells[n.Name] || !strings.HasPrefix(parent.Name, "relay(") {
		return false
	}
	f := strings.Fields(n.Cmd)
	hasC := false
	for _, a := range f[min(1, len(f)):] {
		if !strings.HasPrefix(a, "-") {
			break
		}
		if strings.Contains(a, "c") && !strings.HasPrefix(a, "--") {
			hasC = true
		}
	}
	if !hasC {
		return false
	}
	low := strings.ToLower(n.Cmd)
	return !strings.Contains(low, "vscode-server") && !strings.Contains(low, "cursor-server")
}

// apCandidates: os processos iniciados por comando de um agente. Para cada
// filho do agente que é shell, desce pelos shells e pega o primeiro processo
// que não é shell em cada ramo (a árvore dele vai junto ao encerrar).
// Devolve também o agente de cada um.
func apCandidates(nodes []apNode) map[int]int {
	byPID := map[int]apNode{}
	kids := map[int][]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	for _, n := range nodes {
		if p, ok := byPID[n.PPID]; ok && n.PPID != n.PID && p.Start <= n.Start+2 {
			kids[n.PPID] = append(kids[n.PPID], n)
		}
	}
	out := map[int]int{} // pid -> pid do agente (ou do shell do wsl.exe)
	// Órfãos (o pai já não existe): o shell de comando do Claude Code e os
	// utilitários do Git Bash que um agente deixou (tail -F de saída de tarefa,
	// grep --line-buffered). O Windows não encerra os filhos quando o pai sai.
	for _, n := range nodes {
		if p, ok := byPID[n.PPID]; ok && p.Start <= n.Start+2 {
			continue
		}
		switch apOrphanKind(n) {
		case "shell":
			before := len(out)
			apWalkShell(n, n.PID, kids, out, 0)
			if len(out) == before && len(kids[n.PID]) == 0 {
				out[n.PID] = n.PID // o próprio shell, parado sem filhos
			}
		case "tool":
			out[n.PID] = n.PID
		}
	}
	for _, a := range nodes {
		if !apIsAgent(a) {
			if apIsWSLExec(a, byPID[a.PPID]) {
				apWalkShell(a, a.PID, kids, out, 0)
			}
			continue
		}
		for _, c := range kids[a.PID] {
			if apShells[c.Name] {
				apWalkShell(c, a.PID, kids, out, 0)
			}
		}
	}
	return out
}

// apWalkShell desce pelos shells a partir de sh e marca, em cada ramo, o
// primeiro processo que não é shell como iniciado por owner.
func apWalkShell(sh apNode, owner int, kids map[int][]apNode, out map[int]int, depth int) {
	if depth > 8 {
		return
	}
	for _, c := range kids[sh.PID] {
		switch {
		case apShells[c.Name]:
			apWalkShell(c, owner, kids, out, depth+1)
		case apSkip(c):
		default:
			out[c.PID] = owner
		}
	}
}

// apSubtree: o processo e seus descendentes (para encerrar), mais fundos primeiro.
func apSubtree(nodes []apNode, root int) []int {
	byPID := map[int]apNode{}
	kids := map[int][]int{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	for _, n := range nodes {
		if p, ok := byPID[n.PPID]; ok && n.PPID != n.PID && p.Start <= n.Start+2 {
			kids[n.PPID] = append(kids[n.PPID], n.PID)
		}
	}
	order := []int{root}
	seen := map[int]bool{root: true}
	for i := 0; i < len(order); i++ {
		for _, k := range kids[order[i]] {
			if !seen[k] {
				seen[k] = true
				order = append(order, k)
			}
		}
	}
	for i, j := 0, len(order)-1; i < j; i, j = i+1, j-1 {
		order[i], order[j] = order[j], order[i]
	}
	return order
}

// apSameCmdSec: um shell que começou até esta distância do processo é do
// mesmo comando do agente.
const apSameCmdSec = 5

// apKillRoot: de onde encerrar. Um comando do agente costuma ser um pipeline
// (bash -c 'find / | head -3'). O item da lista é um dos estágios, e os
// irmãos dele (o find) ficavam vivos quando só ele morria. Por isso sobe pelos
// shells que nasceram junto com o processo, até o shell que o agente abriu
// para o comando. Para no agente (que não é shell) e num shell mais antigo,
// que pode ser um shell persistente com outros comandos rodando.
func apKillRoot(nodes []apNode, pid int) int {
	byPID := map[int]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	cur, ok := byPID[pid]
	if !ok {
		return pid
	}
	start, root := cur.Start, pid
	for i := 0; i < 8; i++ {
		p, ok := byPID[cur.PPID]
		if !ok || p.PID == cur.PID || p.PID <= 1 || !apShells[p.Name] || apIsAgent(p) ||
			p.Start > cur.Start+2 || apAbs(p.Start-start) > apSameCmdSec {
			break
		}
		root, cur = p.PID, p
	}
	return root
}

// --- estado do monitor ----------------------------------------------------

// AgentProc: um item da faixa.
type AgentProc struct {
	ID       string  `json:"id"`
	Side     string  `json:"side"`
	Distro   string  `json:"distro,omitempty"`
	PID      int     `json:"pid"`
	Name     string  `json:"name"`
	Cmd      string  `json:"cmd,omitempty"`
	Started  int64   `json:"started"`
	CPU      float64 `json:"cpu"` // núcleos, média do último minuto
	Mem      uint64  `json:"mem"`
	AgentCwd string  `json:"agent_cwd,omitempty"`
	Orphan   bool    `json:"orphan,omitempty"` // o agente já saiu
	// Via: "wsl.exe" = comando mandado do Windows para o WSL (sem agente conhecido)
	Via string `json:"via,omitempty"`
}

type apSeen struct {
	key      apKey
	agentCwd string
	via      string
	orphan   bool // já era órfão quando foi visto (apOrphanKind)
	lastCPU  float64
	lastAt   time.Time
}

type agentProcMonitor struct {
	mu      sync.Mutex
	seen    map[string]*apSeen // processos já reconhecidos como do agente
	ignored map[string]bool
	snooze  map[string]time.Time
	items   []AgentProc
	alerted map[string]bool // já avisados na bandeja
	nodes   map[string][]apNode

	// Ignorar, Lembrar em 1 h e "já avisado" sobrevivem a reiniciar o Studio
	// (antes voltava tudo a cada reinício): ficam num arquivo, por processo.
	holdFile    string // "" = não grava (testes)
	holds       []apHold
	holdsLoaded bool
}

// apHold: o que a pessoa decidiu sobre um processo (enquanto ele existir).
type apHold struct {
	Side    string `json:"side"`
	Distro  string `json:"distro,omitempty"`
	PID     int    `json:"pid"`
	Start   int64  `json:"start"`
	Ignored bool   `json:"ignored,omitempty"`
	Until   int64  `json:"until,omitempty"` // lembrar depois (unix)
	Alerted bool   `json:"alerted,omitempty"`
}

func (h apHold) is(k apKey) bool {
	return h.Side == k.Side && h.Distro == k.Distro && h.PID == k.PID && apAbs(h.Start-k.Start) <= 3
}

func newAgentProcMonitor(holdFile string) *agentProcMonitor {
	return &agentProcMonitor{seen: map[string]*apSeen{}, ignored: map[string]bool{}, snooze: map[string]time.Time{}, alerted: map[string]bool{}, nodes: map[string][]apNode{}, holdFile: holdFile}
}

var agentProcs = newAgentProcMonitor(filepath.Join(dataDir(), "agent-procs-hold.json"))

func (m *agentProcMonitor) loadHoldsLocked() {
	if m.holdsLoaded {
		return
	}
	m.holdsLoaded = true
	if m.holdFile == "" {
		return
	}
	if b, err := os.ReadFile(m.holdFile); err == nil {
		_ = json.Unmarshal(b, &m.holds)
	}
}

func (m *agentProcMonitor) saveHoldsLocked() {
	if m.holdFile == "" {
		return
	}
	b, err := json.Marshal(m.holds)
	if err == nil {
		_ = writeAtomic(m.holdFile, b)
	}
}

// setHoldLocked atualiza (ou cria) o registro do processo e grava.
func (m *agentProcMonitor) setHoldLocked(k apKey, f func(*apHold)) {
	for i := range m.holds {
		if m.holds[i].is(k) {
			f(&m.holds[i])
			m.saveHoldsLocked()
			return
		}
	}
	h := apHold{Side: k.Side, Distro: k.Distro, PID: k.PID, Start: k.Start}
	f(&h)
	m.holds = append(m.holds, h)
	m.saveHoldsLocked()
}

// AgentProcSettings: Configurações > Processos dos agentes.
type AgentProcSettings struct {
	Off     bool `json:"off,omitempty"`
	Minutes int  `json:"minutes,omitempty"`
	// KeepOrphans: não encerrar sozinho as sobras de agente (o agente já saiu).
	// Padrão (false): encerra depois de 15 min.
	KeepOrphans bool `json:"keep_orphans,omitempty"`
}

func (a AgentProcSettings) autoKill() bool { return !a.Off && !a.KeepOrphans }

// runningForText: "2 h 10 min" desde started (unix).
func runningForText(started int64, now time.Time) string {
	m := (now.Unix() - started) / 60
	if m < 60 {
		return strconv.FormatInt(m, 10) + " min"
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func (a AgentProcSettings) normalized() AgentProcSettings {
	if a.Minutes < 5 || a.Minutes > 24*60 {
		a.Minutes = 30
	}
	return a
}

func (st *settingsStore) agentProcs() AgentProcSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.AgentProcs == nil {
		return AgentProcSettings{}.normalized()
	}
	return st.s.AgentProcs.normalized()
}

func (st *settingsStore) setAgentProcs(a AgentProcSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	a = a.normalized()
	st.s.AgentProcs = &a
	return st.saveLocked()
}

// update recebe o retrato de um lado ("windows" ou "wsl|<distro>") e
// recalcula os itens. Devolve os itens novos (para o aviso da bandeja).
func (m *agentProcMonitor) update(side, distro string, nodes []apNode, now time.Time, minutes int) (items []AgentProc, fresh []AgentProc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadHoldsLocked()
	scope := side + "|" + distro
	m.nodes[scope] = nodes
	byPID := map[int]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	cands := apCandidates(nodes)
	// esquece o que morreu (deste lado). O início no Linux vem de "agora -
	// idade" em segundos inteiros: até 3 s de diferença é o mesmo processo.
	for id, s := range m.seen {
		if s.key.Side != side || s.key.Distro != distro {
			continue
		}
		n, ok := byPID[s.key.PID]
		if !ok || apAbs(n.Start-s.key.Start) > 3 {
			delete(m.seen, id)
			delete(m.ignored, id)
			delete(m.snooze, id)
			delete(m.alerted, id)
		}
	}
	// o registro de quem já terminou some do arquivo
	var holds []apHold
	for _, h := range m.holds {
		if h.Side == side && h.Distro == distro {
			if n, ok := byPID[h.PID]; !ok || apAbs(n.Start-h.Start) > 3 {
				continue
			}
		}
		holds = append(holds, h)
	}
	if len(holds) != len(m.holds) {
		m.holds = holds
		m.saveHoldsLocked()
	}
	known := map[int]bool{}
	for _, s := range m.seen {
		if s.key.Side == side && s.key.Distro == distro {
			known[s.key.PID] = true
		}
	}
	for pid, agent := range cands {
		if known[pid] {
			continue
		}
		k := apKey{side, distro, pid, byPID[pid].Start}
		via := ""
		orphan := agent == pid || apOrphanKind(byPID[agent]) == "shell"
		if !orphan && !apIsAgent(byPID[agent]) {
			via = "wsl.exe"
		}
		m.seen[k.id()] = &apSeen{key: k, agentCwd: byPID[agent].Cwd, via: via, orphan: orphan}
		for _, h := range m.holds { // decisão de antes de reiniciar o Studio
			if h.is(k) {
				m.ignored[k.id()] = h.Ignored
				if h.Until > 0 {
					m.snooze[k.id()] = time.Unix(h.Until, 0)
				}
				m.alerted[k.id()] = h.Alerted
			}
		}
	}
	// refaz os itens deste lado, mantém os dos outros
	var keep []AgentProc
	for _, it := range m.items {
		if !(it.Side == side && it.Distro == distro) {
			keep = append(keep, it)
		}
	}
	limit := int64(minutes) * 60
	for id, s := range m.seen {
		if s.key.Side != side || s.key.Distro != distro {
			continue
		}
		n := byPID[s.key.PID]
		cpu := 0.0
		if !s.lastAt.IsZero() {
			if dt := now.Sub(s.lastAt).Seconds(); dt > 0 && n.CPUSec >= s.lastCPU {
				cpu = (n.CPUSec - s.lastCPU) / dt
			}
		}
		s.lastCPU, s.lastAt = n.CPUSec, now
		if now.Unix()-n.Start < limit || m.ignored[id] || now.Before(m.snooze[id]) {
			continue
		}
		_, agentAlive := cands[s.key.PID]
		it := AgentProc{ID: id, Side: side, Distro: distro, PID: n.PID, Name: n.Name, Cmd: apShortCmd(n.Cmd), Started: s.key.Start,
			CPU: round1(cpu), Mem: n.Mem, AgentCwd: s.agentCwd, Orphan: s.orphan || (!agentAlive && s.via == ""), Via: s.via}
		keep = append(keep, it)
		if !m.alerted[id] {
			m.alerted[id] = true
			fresh = append(fresh, it)
			m.setHoldLocked(s.key, func(h *apHold) { h.Alerted = true })
		}
	}
	sort.Slice(keep, func(i, j int) bool { return keep[i].Started < keep[j].Started })
	m.items = keep
	return append([]AgentProc(nil), keep...), fresh
}

func apAbs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func apShortCmd(c string) string {
	c = strings.Join(strings.Fields(c), " ")
	if r := []rune(c); len(r) > 300 {
		c = string(r[:300]) + "…"
	}
	return c
}

func (m *agentProcMonitor) list() []AgentProc {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]AgentProc{}, m.items...)
}

func (m *agentProcMonitor) find(id string) (AgentProc, []apNode, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.ID == id {
			return it, append([]apNode(nil), m.nodes[it.Side+"|"+it.Distro]...), true
		}
	}
	return AgentProc{}, nil, false
}

// drop tira da faixa: ignorar (até o processo acabar) ou lembrar depois.
func (m *agentProcMonitor) drop(id string, snoozeFor time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadHoldsLocked()
	until := time.Now().Add(snoozeFor)
	if snoozeFor > 0 {
		m.snooze[id] = until
		delete(m.alerted, id) // avisa de novo quando voltar
	} else {
		m.ignored[id] = true
	}
	if s, ok := m.seen[id]; ok {
		m.setHoldLocked(s.key, func(h *apHold) {
			if snoozeFor > 0 {
				h.Until, h.Alerted = until.Unix(), false
			} else {
				h.Ignored = true
			}
		})
	}
	var keep []AgentProc
	for _, it := range m.items {
		if it.ID != id {
			keep = append(keep, it)
		}
	}
	m.items = keep
}

// dropTree tira da faixa os outros itens da árvore que acabou de ser
// encerrada (os outros estágios do mesmo pipeline), sem esperar a próxima leitura.
func (m *agentProcMonitor) dropTree(it AgentProc, nodes []apNode) {
	gone := map[int]bool{}
	for _, pid := range apSubtree(nodes, apKillRoot(nodes, it.PID)) {
		gone[pid] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var keep []AgentProc
	for _, x := range m.items {
		if !(x.Side == it.Side && x.Distro == it.Distro && gone[x.PID]) {
			keep = append(keep, x)
		}
	}
	m.items = keep
}

// --- hub: laço e eventos ---------------------------------------------------

func (h *hub) publishAgentProcs(items []AgentProc) {
	if items == nil {
		items = []AgentProc{}
	}
	b, err := json.Marshal(map[string]any{"ev": "agent_procs", "items": items})
	if err != nil {
		return
	}
	h.mu.Lock()
	h.agentProcsMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// apAlertText: o aviso da bandeja para os itens novos.
func apAlertText(fresh []AgentProc, minutes int) (title, text string) {
	if len(fresh) == 1 {
		p := fresh[0]
		return "Processo de agente rodando há muito tempo",
			fmt.Sprintf("%s (PID %d%s) roda há mais de %d min. Abra o Beth Studio para encerrar ou ignorar.", p.Name, p.PID, apWhere(p), minutes)
	}
	return "Processos de agentes rodando há muito tempo",
		fmt.Sprintf("%d processos deixados pelos agentes rodam há mais de %d min. Abra o Beth Studio para encerrar ou ignorar.", len(fresh), minutes)
}

func apWhere(p AgentProc) string {
	if p.Side == "wsl" {
		return ", WSL " + p.Distro
	}
	return ""
}

// --- API -------------------------------------------------------------------

// GET  /api/agent-procs                 -> {items, settings}
// POST /api/agent-procs/kill   {id}
// POST /api/agent-procs/ignore {id}
// POST /api/agent-procs/snooze {id}     (1 h)
// POST /api/agent-procs/settings {off, minutes}
func (s *server) serveAgentProcs(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/agent-procs")
	if sub == "" || sub == "/" {
		writeJSON(w, http.StatusOK, map[string]any{"items": agentProcs.list(), "settings": settings.agentProcs()})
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
		var body AgentProcSettings
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		if err := settings.setAgentProcs(body); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if settings.agentProcs().Off {
			agentProcs.mu.Lock()
			agentProcs.items = nil
			agentProcs.mu.Unlock()
			s.hub.publishAgentProcs(nil)
		}
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings.agentProcs()})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	switch sub {
	case "/ignore":
		agentProcs.drop(body.ID, 0)
	case "/snooze":
		agentProcs.drop(body.ID, time.Hour)
	case "/kill":
		it, nodes, ok := agentProcs.find(body.ID)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "esse processo não está mais na lista"})
			return
		}
		if err := apKill(it, nodes); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lifeLog(fmt.Sprintf("processos de agente: encerrado %s (PID %d, %s%s) e a árvore do comando a pedido do usuário", it.Name, it.PID, it.Side, apWhere(it)))
		agentProcs.drop(body.ID, 0)
		agentProcs.dropTree(it, nodes)
	default:
		http.NotFound(w, r)
		return
	}
	s.hub.publishAgentProcs(agentProcs.list())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Linux: saída do ps ----------------------------------------------------

// apLinuxScript: uma linha por processo, a pasta de cada claude e a linha SS com o
// arquivo de sessão dele (só comandos internos do sh: nenhum processo a mais).
const apLinuxScript = `now=$(date +%s); echo NOW $now; ps -eo pid=,ppid=,etimes=,times=,rss=,comm=,args= 2>/dev/null; ps -eo pid=,args= 2>/dev/null | grep -iE 'claude|codex|opencode|cursor-agent|grok|gemini|muse|^ *[0-9]+ -[a-z]*sh( |$)' | while read p rest; do e=; c=; for w in $(tr '\0' '\n' < /proc/$p/environ 2>/dev/null | sed -n 's/^WEZTERM_PANE=/P/p;s/^CLAUDE_CONFIG_DIR=/C/p'); do case $w in P*) e=${w#P};; C*) c=${w#C};; esac; done; t=$(readlink /proc/$p/fd/0 2>/dev/null); echo "AG $p ${e:--} ${t:--} $(readlink /proc/$p/cwd 2>/dev/null)"; case "$rest" in *claude*) if [ -n "$c" ]; then echo "CF $p $c"; fi; f=${c:-$HOME/.claude}/sessions/$p.json; if [ -r "$f" ]; then s=; j=; { read -r s < /proc/$p/stat; read -r j < "$f"; } 2>/dev/null; set -- ${s##*) }; printf 'SS %s %s %s\n' "$p" "${20:--}" "$j"; fi;; *app-server*) ;; *codex*) ls -l /proc/$p/fd 2>/dev/null | sed -n 's/^.* -> \(.*[/]thread-writer-locks[/][0-9a-f-]*[.]lock\)$/\1/p;s/^.* -> \(.*[/]rollout-[^/]*[.]jsonl\)$/\1/p' | sort -u | while read -r x; do stat -c "CX $p %.Y %n" "$x" 2>/dev/null; done;; *opencode*) if tr '\0' '\n' < /proc/$p/environ 2>/dev/null | grep -v "^HOME=$HOME$" | grep -qE '^(HOME|XDG_DATA_HOME|OPENCODE_DB)=.'; then echo "OX $p"; fi;; esac; done`

// parseLinuxProcs lê a saída de apLinuxScript.
func parseLinuxProcs(out string) []apNode {
	var now int64
	cwd := map[int]string{}
	paneOf := map[int]int{}
	ttyOf := map[int]string{}
	liveOf := map[int]*claudeLive{}
	profOf := map[int]string{}
	heldOf := map[int][]codexHeld{}
	otherOf := map[int]bool{}
	var nodes []apNode
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if f[0] == "NOW" && len(f) == 2 {
			now, _ = strconv.ParseInt(f[1], 10, 64)
			continue
		}
		if f[0] == "AG" && len(f) >= 3 {
			if pid, err := strconv.Atoi(f[1]); err == nil {
				if pn, err := strconv.Atoi(f[2]); err == nil && pn >= 0 {
					paneOf[pid] = pn
				}
				if len(f) >= 4 && f[3] != "-" {
					ttyOf[pid] = f[3]
				}
				if len(f) >= 5 {
					cwd[pid] = strings.Join(f[4:], " ")
				}
			}
			continue
		}
		if f[0] == "SS" {
			if p := strings.SplitN(line, " ", 4); len(p) == 4 {
				if pid, err := strconv.Atoi(p[1]); err == nil {
					liveOf[pid] = parseClaudeLive(pid, p[2], p[3])
				}
			}
			continue
		}
		if f[0] == "CF" && len(f) >= 3 {
			if pid, err := strconv.Atoi(f[1]); err == nil {
				profOf[pid] = claudeProfileDir(strings.Join(f[2:], " "))
			}
			continue
		}
		if f[0] == "CX" {
			if p := strings.SplitN(line, " ", 4); len(p) == 4 {
				if pid, err := strconv.Atoi(p[1]); err == nil {
					heldOf[pid] = append(heldOf[pid], codexHeld{Path: p[3], MTime: parseStatTime(p[2])})
				}
			}
			continue
		}
		if f[0] == "OX" && len(f) == 2 {
			if pid, err := strconv.Atoi(f[1]); err == nil {
				otherOf[pid] = true
			}
			continue
		}
		if f[0] == "CWD" && len(f) >= 3 {
			if pid, err := strconv.Atoi(f[1]); err == nil {
				cwd[pid] = strings.Join(f[2:], " ")
			}
			continue
		}
		if len(f) < 6 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		et, e3 := strconv.ParseInt(f[2], 10, 64)
		cpu, e4 := strconv.ParseFloat(f[3], 64)
		rss, e5 := strconv.ParseUint(f[4], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil {
			continue
		}
		args := strings.Join(f[6:], " ")
		name := strings.ToLower(f[5])
		// o comm do Claude nativo às vezes é o da versão ("2.1.330"): olha o args
		if base := path.Base(strings.Fields(args + " x")[0]); base == "claude" {
			name = "claude"
		}
		nodes = append(nodes, apNode{PID: pid, PPID: ppid, Name: name, Cmd: args, Start: now - et, CPUSec: cpu, Mem: rss * 1024})
	}
	for i := range nodes {
		nodes[i].Cwd = cwd[nodes[i].PID]
		nodes[i].TTY = ttyOf[nodes[i].PID]
		nodes[i].Held, nodes[i].OtherData = heldOf[nodes[i].PID], otherOf[nodes[i].PID]
		if l := liveOf[nodes[i].PID]; l != nil {
			l.Profile = profOf[nodes[i].PID]
			nodes[i].Live = l
		}
		if pn, ok := paneOf[nodes[i].PID]; ok {
			nodes[i].Pane, nodes[i].HasPane = pn, true
		}
	}
	return nodes
}

// parseStatTime: "1700000000.123456789" (stat %.Y) em nanossegundos.
func parseStatTime(s string) int64 {
	sec, frac, _ := strings.Cut(strings.Replace(s, ",", ".", 1), ".")
	n, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		return 0
	}
	ns, _ := strconv.ParseInt((frac + "000000000")[:9], 10, 64)
	return n*1e9 + ns
}

// apOrphanKind: o que um processo órfão é, pela linha de comando.
// "shell" = o bash com que o Claude Code roda cada comando (fonte o snapshot
// do shell); "tool" = utilitário do Git Bash ou algo que aponta para a pasta
// temporária do Claude Code; "" = não é de agente.
func apOrphanKind(n apNode) string {
	low := strings.ToLower(strings.ReplaceAll(n.Cmd, `\`, "/"))
	if low == "" {
		return ""
	}
	// Servidor MCP de agente (node/npx ... *-mcp) ou o navegador que ele abriu
	// (Chrome/Edge de automação), órfãos: o agente caiu e eles ficaram. Com o
	// agente vivo eles não são órfãos e ficam de fora (apSkip).
	switch n.Name {
	case "node", "npx", "npm", "bun", "deno", "python", "python3", "uvx":
		if strings.Contains(low, "mcp") {
			return "tool"
		}
	case "chrome", "msedge", "chromium", "chrome-headless-shell", "headless_shell":
		if strings.Contains(low, "--remote-debugging") || strings.Contains(low, "ms-playwright") ||
			strings.Contains(low, "puppeteer") || strings.Contains(low, "agent-browser") || strings.Contains(low, "--headless") {
			return "tool"
		}
	}
	if apSkip(n) {
		return ""
	}
	if apShells[n.Name] {
		if strings.Contains(low, "/.claude/shell-snapshots/snapshot-") {
			return "shell"
		}
		return ""
	}
	if strings.Contains(low, "/git/usr/bin/") || strings.Contains(low, "/temp/claude/") {
		return "tool"
	}
	return ""
}
