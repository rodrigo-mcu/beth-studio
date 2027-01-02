package main

// agent_procs_windows.go — coleta (a cada minuto) e encerramento dos
// "Processos deixados pelos agentes" (agent_procs.go).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"bethstudio-web/internal/iachat"
)

const apEvery = time.Minute

// filetime (100 ns desde 1601) -> unix (s)
func apUnix(ft int64) int64 { return (ft - 116444736000000000) / 10000000 }

var apCmdCache = struct {
	sync.Mutex
	m map[procKey]string
}{m: map[procKey]string{}}

// apCmdline: a linha de comando (ProcessCommandLineInformation, Windows 8.1+).
func apCmdline(p *procInfo) string {
	k := p.key()
	apCmdCache.Lock()
	if c, ok := apCmdCache.m[k]; ok {
		apCmdCache.Unlock()
		return c
	}
	apCmdCache.Unlock()
	c := ""
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID); err == nil {
		buf := make([]byte, 8<<10)
		var ret uint32
		const processCommandLineInformation = 60
		if windows.NtQueryInformationProcess(h, processCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &ret) == nil {
			us := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
			if us.Length > 0 && us.Buffer != nil {
				c = windows.UTF16PtrToString(us.Buffer)
				if n := int(us.Length / 2); n < len(c) {
					c = c[:n]
				}
			}
		}
		_ = windows.CloseHandle(h)
	}
	apCmdCache.Lock()
	if len(apCmdCache.m) > 4000 {
		apCmdCache.m = map[procKey]string{}
	}
	apCmdCache.m[k] = c
	apCmdCache.Unlock()
	return c
}

func apWindowsNodes() ([]apNode, map[int]*procInfo, error) {
	ps, err := readProcesses()
	if err != nil {
		return nil, nil, err
	}
	byPID := map[int]*procInfo{}
	for _, p := range ps {
		byPID[int(p.PID)] = p
	}
	name := func(p *procInfo) string { return strings.TrimSuffix(strings.ToLower(p.Name), ".exe") }
	// pasta de cada claude.exe: o registro de sessões do próprio Claude
	// (cada processo no seu perfil: CLAUDE_CONFIG_DIR do ambiente dele)
	regs := map[string]map[int]claudeSession{}
	regOf := func(p *procInfo) claudeSession {
		dir := apConfigEnv(p)
		if dir == "" {
			h := windowsHomeDir()
			if h == "" {
				return claudeSession{}
			}
			dir = filepath.Join(h, ".claude")
		}
		m, ok := regs[dir]
		if !ok {
			m = map[int]claudeSession{}
			for _, s := range readClaudeSessions(filepath.Join(dir, "sessions")) {
				m[s.PID] = s
			}
			regs[dir] = m
		}
		return m[int(p.PID)]
	}
	nodes := make([]apNode, 0, len(ps))
	for _, p := range ps {
		if iachat.OwnPID(int(p.PID)) || iachat.OwnPID(int(p.PPID)) { // conversa com IA do celular: não é de terminal
			continue
		}
		n := apNode{PID: int(p.PID), PPID: int(p.PPID), Name: name(p), Start: apUnix(p.Created), CPUSec: float64(p.CPUTime) / 1e7, Mem: p.WS}
		// linha de comando só de quem é filho de shell (os candidatos) e dos
		// runtimes de JavaScript (Codex, Grok... rodam em node): poucos
		if par, ok := byPID[int(p.PPID)]; ok && apShells[name(par)] {
			n.Cmd = apCmdline(p)
		} else if !ok || par.Created > p.Created {
			// órfão: a linha de comando diz se é sobra de agente (apOrphanKind)
			n.Cmd = apCmdline(p)
		} else if n.Name == "node" || n.Name == "bun" || n.Name == "deno" || agentOfNode(n) != "" {
			// runtimes de JavaScript e os próprios agentes (para separar o
			// servidor em segundo plano, ex. "codex app-server", da sessão)
			n.Cmd = apCmdline(p)
		}
		if n.Name == "claude" {
			s := regOf(p)
			n.Cwd, n.Session = s.Cwd, s.SessionID
			if s.NameSource == "user" {
				n.SessName = s.Name
			}
		}
		// o terminal de cada agente: WEZTERM_PANE no ambiente do processo
		if agentOfNode(n) != "" {
			if pn, ok := apPaneEnv(p); ok {
				n.Pane, n.HasPane = pn, true
			}
		}
		nodes = append(nodes, n)
	}
	return nodes, byPID, nil
}

// apRunningDistros: só as distros que já estão rodando (nunca liga uma parada).
func apRunningDistros() []string {
	o, err := runHiddenOutput(3*time.Second, system32("wsl.exe"), "-l", "--running", "-q")
	names := parseWSLRunningNames(o)
	if err != nil && len(names) == 0 {
		return nil
	}
	var out []string
	for _, n := range names {
		if safeDistroName(n) && !wslHelperDistro(n) {
			out = append(out, n)
		}
	}
	return out
}

func apLinuxNodes(distro string) ([]apNode, error) {
	// confere de novo logo antes: `wsl -d X` ligaria uma distro que acabou de parar
	still := false
	for _, d := range apRunningDistros() {
		still = still || d == distro
	}
	if !still {
		return nil, errors.New("parada")
	}
	o, err := runHiddenOutput(10*time.Second, system32("wsl.exe"), "-d", distro, "-e", "sh", "-c", apLinuxScript+apLinuxInteropScript+apLinuxMemScript)
	if err != nil && len(o) == 0 {
		return nil, err
	}
	if m, ok := parseLinuxMem(string(o)); ok {
		wslMemNow.Store(distro, m)
	}
	nodes := parseLinuxProcs(string(o))
	feedInterop(distro, string(o), nodes)
	return nodes, nil
}

// apIdentEvery: de quanto em quanto tempo a etiqueta do agente de cada
// terminal é atualizada. O monitor de processos esquecidos usa a mesma leitura
// uma vez por minuto.
const apIdentEvery = 15 * time.Second

// runAgentProcs: lê os processos (Windows e WSL já ligados) a cada 15 s para
// as etiquetas de agente e, a cada minuto, alimenta o monitor de processos.
func (h *hub) runAgentProcs(ctx context.Context) {
	t := time.NewTimer(8 * time.Second) // deixa o Studio subir primeiro
	defer t.Stop()
	var lastMonitor time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		h.scanProcesses(&lastMonitor)
		t.Reset(apIdentEvery)
	}
}

func (h *hub) scanProcesses(lastMonitor *time.Time) {
	now := time.Now()
	win, winByPID, werr := apWindowsNodes()
	running := apRunningDistros()
	linux := map[string][]apNode{}
	for _, d := range running {
		if nodes, err := apLinuxNodes(d); err == nil {
			linux[d] = nodes
		}
	}
	noteWSLMeter(running, now) // medidor do WSL na barra lateral (wsl_meter.go)
	noteWSLScan(linux, now)    // terminal de cada processo e os 3 maiores (sysmon_wsl.go)
	if werr == nil {
		noteWSLVMCPU(win, now) // Painel do celular (phone_panel.go)
	}
	// etiquetas: um mapa só para os dois lados (os ids de terminal são do host)
	h.mu.Lock()
	list := h.lastList
	h.mu.Unlock()

	feedFollowSessions(linux, list) // a sessão atual do Claude no WSL, sem depender do hook
	if werr == nil {
		noteAgentData(win, winByPID, now)
	}
	if h.chat != nil {
		h.chat.live.feed(win, linux, running) // a conversa do Codex e do OpenCode (chat_agents.go)
	}

	agents := paneAgents(win, nil)
	cwds := wslPaneCwds(list)
	for _, nodes := range linux {
		for k, v := range paneAgents(nodes, cwds) {
			if _, ok := agents[k]; !ok {
				agents[k] = v
			}
		}
	}

	h.mu.Lock()
	h.adminPanes = adminShellPanes(win, winByPID)
	h.mu.Unlock()
	h.publishPaneAgents(agents)
	// hibernar agentes parados (hibernate.go): só com a leitura completa dos dois lados
	h.feedHibernate(win, werr == nil, func(pid int) string {
		if p := winByPID[pid]; p != nil {
			return apCmdline(p)
		}
		return ""
	}, linux, len(running), now)
	ponteNoteTerminals(win, linux) // diagnóstico da ponte (ponte_diag.go)
	winPane := func(n apNode) (int, bool) {
		if p := winByPID[n.PID]; p != nil && apUnix(p.Created) == n.Start {
			return apPaneEnv(p)
		}
		return 0, false
	}
	h.feedCPUHogs(win, werr == nil, linux, winPane)
	// CPU e memória de cada terminal (pane_usage.go)
	var sides []paneSide
	if werr == nil {
		at := paneAtWindows(winPane, ourHostPID())
		sides = append(sides, paneSide{Side: "windows", Nodes: win, At: at})
		// o shell de cada terminal (pane_roots.go)
		if host := settings.hostID(); host != "" && ourHostPID() > 0 {
			roots := rootPrograms(win, at, func(n apNode) []string { return rootArgv(n, winByPID[n.PID]) })
			if paneRoots.note(host, roots) {
				h.refreshKinds(false)
				if h.restore != nil {
					h.restore.resave()
				}
			}
		}
	}
	for d, nodes := range linux {
		sides = append(sides, paneSide{Side: "wsl", Distro: d, Nodes: nodes, At: paneAtEnv})
	}
	h.feedPaneUsage(sides, now)
	if werr == nil {
		var st SysStat
		readMemory(&st)
		if title, text, ok := lowMemory.check(st.CommitUsed, st.CommitLimit, winByPID, now); ok {
			trayBalloon(title, text)
			lifeLog("memória: " + text)
		}
		homeNoteScan(win, winByPID, st, now) // aba Início: sem leitura nova
	}
	// memória por agente (Windows e WSL) e a memória de dentro do WSL
	titles := h.paneTitles()
	paneLabel := func(a apNode, where string) string {
		l := "agente " + a.Name
		if a.HasPane {
			if t := titles[a.Pane]; t != "" {
				return l + " no terminal " + t
			}
			return l + " no terminal " + strconv.Itoa(a.Pane)
		}
		if a.Cwd != "" {
			return l + " em " + ponteFolderBase(a.Cwd) + where
		}
		return l + where
	}
	var use []agentMem
	if werr == nil {
		use = append(use, agentMemUse(win, func(a apNode) string { return paneLabel(a, "") })...)
	}
	for d, nodes := range linux {
		use = append(use, agentMemUse(nodes, func(a apNode) string { return paneLabel(a, " (WSL)") })...)
		if v, ok := wslMemNow.Load(d); ok {
			if title, text, ok := checkWSLMem(d, v.(linuxMemInfo), nodes, now); ok {
				trayBalloon(title, text)
				lifeLog("memória do WSL: " + text)
			}
		}
	}
	if title, text, ok := checkAgentMem(use, now); ok {
		trayBalloon(title, text)
		lifeLog("memória por agente: " + text)
	}
	h.memLeakScan(win, winByPID, werr == nil, linux, titles, now)
	h.stormScan(win, winByPID, werr == nil, linux, titles, now)
	h.orphanScan(win, werr == nil, now) // órfãos do mesmo comando acumulando (proc_orphans.go)

	cfg := settings.agentProcs()
	if cfg.Off || now.Sub(*lastMonitor) < apEvery-time.Second {
		return
	}
	*lastMonitor = now
	minutes := cfg.Minutes
	var fresh []AgentProc
	var items []AgentProc
	if werr == nil {
		items, fresh = agentProcs.update("windows", "", win, now, minutes)
	}
	for _, d := range running {
		nodes, ok := linux[d]
		if !ok {
			continue
		}
		var f []AgentProc
		items, f = agentProcs.update("wsl", d, nodes, now, minutes)
		fresh = append(fresh, f...)
	}
	// distro que parou: os itens dela somem
	agentProcs.mu.Lock()
	alive := map[string]bool{"": true}
	for _, d := range running {
		alive[d] = true
	}
	var keep []AgentProc
	for _, it := range agentProcs.items {
		if it.Side == "windows" || alive[it.Distro] {
			keep = append(keep, it)
		}
	}
	agentProcs.items = keep
	agentProcs.mu.Unlock()
	items = agentProcs.list()
	if cfg.autoKill() {
		for _, it := range autoKillOrphans(items, now, func(it AgentProc) error { return apKill(it, nil) }) {
			lifeLog(fmt.Sprintf("processos de agente: encerrado sozinho %s (PID %d, %s%s), sobra de agente que já saiu, rodando %s",
				it.Name, it.PID, it.Side, apWhere(it), runningForText(it.Started, now)))
			agentProcs.drop(it.ID, 0)
		}
		items = agentProcs.list()
	}
	h.publishAgentProcs(items)
	if len(fresh) > 0 {
		title, text := apAlertText(fresh, minutes)
		trayBalloon(title, text)
	}
}

// apKill encerra a árvore do comando do agente que contém o processo
// (apKillRoot: o pipeline inteiro, não só o estágio listado), conferindo que é
// o mesmo processo da lista (PID reciclado não é encerrado).
func apKill(it AgentProc, _ []apNode) error {
	if it.Side == "wsl" {
		return apKillLinux(it)
	}
	nodes, byPID, err := apWindowsNodes()
	if err != nil {
		return err
	}
	root, ok := byPID[it.PID]
	if !ok || apAbs(apUnix(root.Created)-it.Started) > 3 {
		return errors.New("o processo já terminou")
	}
	self := os.Getpid()
	host := int(hostPIDFromFile())
	var firstErr error
	for _, pid := range apSubtree(nodes, apKillRoot(nodes, it.PID)) {
		if pid == self || pid == host || pid <= 4 {
			continue
		}
		p := byPID[pid]
		if p == nil || isConsoleHost(p.Name) || strings.HasPrefix(strings.ToLower(p.Name), "bethstudio") {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			if firstErr == nil && pid == it.PID {
				firstErr = err
			}
			continue
		}
		// confere a hora de criação de novo antes de encerrar
		var c, e, k, u windows.Filetime
		if windows.GetProcessTimes(h, &c, &e, &k, &u) == nil && int64(c.Nanoseconds()/100)+116444736000000000 != p.Created {
			_ = windows.CloseHandle(h)
			continue
		}
		if err := windows.TerminateProcess(h, 1); err != nil && firstErr == nil && pid == it.PID {
			firstErr = err
		}
		_ = windows.CloseHandle(h)
	}
	if firstErr != nil {
		return fmt.Errorf("não consegui encerrar: %w", firstErr)
	}
	return nil
}

func apKillLinux(it AgentProc) error {
	if !safeDistroName(it.Distro) {
		return errors.New("distro inválida")
	}
	nodes, err := apLinuxNodes(it.Distro)
	if err != nil {
		return fmt.Errorf("o WSL %s não respondeu: %w", it.Distro, err)
	}
	var root *apNode
	for i := range nodes {
		if nodes[i].PID == it.PID {
			root = &nodes[i]
		}
	}
	if root == nil || apAbs(root.Start-it.Started) > 3 {
		return errors.New("o processo já terminou")
	}
	var pids []string
	for _, pid := range apSubtree(nodes, apKillRoot(nodes, it.PID)) {
		if pid > 1 {
			pids = append(pids, strconv.Itoa(pid))
		}
	}
	list := strings.Join(pids, " ")
	// TERM primeiro; o que não sair em 3 s leva KILL
	script := "kill -TERM " + list + " 2>/dev/null; sleep 3; kill -KILL " + list + " 2>/dev/null; exit 0"
	if _, err := runHiddenOutput(15*time.Second, system32("wsl.exe"), "-d", it.Distro, "-e", "sh", "-c", script); err != nil {
		return fmt.Errorf("não consegui encerrar no WSL: %w", err)
	}
	return nil
}

// serveWSLRunning: GET /api/wsl/running -> {running: [...]}. As telas que
// conferem algo dentro do WSL sozinhas só fazem isso nas distros já ligadas.
func serveWSLRunning(w http.ResponseWriter, _ *http.Request) {
	r := apRunningDistros()
	if r == nil {
		r = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"running": r})
}

// chKill: encerra só o processo de consumo alto (Windows), conferindo que é o
// mesmo (PID reciclado não é encerrado). No WSL, só avisa.
func chKill(it CPUHog, _ apKey) error {
	if it.Side != "windows" {
		return chKillLinux(it)
	}
	if it.PID <= 4 || it.PID == os.Getpid() || it.PID == int(hostPIDFromFile()) || strings.HasPrefix(it.Name, "bethstudio") {
		return errors.New("este processo é do Beth Studio ou do Windows e não é encerrado por aqui")
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(it.PID))
	if err != nil {
		return fmt.Errorf("não consegui encerrar: %w", err)
	}
	defer windows.CloseHandle(h)
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil || apUnix(int64(c.Nanoseconds()/100)+116444736000000000) != it.Started {
		return errors.New("o processo já terminou")
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("não consegui encerrar: %w", err)
	}
	return nil
}

// adminShellPanes: terminais onde roda o cliente do shell de administrador
// (bethstudio-tool --admin-shell), pelo WEZTERM_PANE do processo.
func adminShellPanes(win []apNode, byPID map[int]*procInfo) []int {
	var out []int
	for _, n := range win {
		if n.Name != "bethstudio-tool" {
			continue
		}
		p := byPID[n.PID]
		if p == nil {
			continue
		}
		cmd := n.Cmd
		if cmd == "" {
			cmd = apCmdline(p)
		}
		if !strings.Contains(cmd, adminShellFlag+" ") && !strings.HasSuffix(cmd, adminShellFlag) {
			continue
		}
		if strings.Contains(cmd, adminShellServerFlag) {
			continue
		}
		if pane, ok := apPaneEnv(p); ok {
			out = append(out, pane)
		}
	}
	sort.Ints(out)
	return out
}

// chKillLinux: encerra um processo do WSL, conferindo o nome antes (PID reciclado não).
func chKillLinux(it CPUHog) error {
	if !safeDistroName(it.Distro) || it.PID <= 1 {
		return errors.New("processo do WSL inválido")
	}
	pid := strconv.Itoa(it.PID)
	script := "c=$(cat /proc/" + pid + "/comm 2>/dev/null); [ -n \"$c\" ] || { echo gone; exit 0; }; echo \"$c\"; kill -9 " + pid
	out, err := runHiddenOutput(15*time.Second, system32("wsl.exe"), "-d", it.Distro, "-e", "sh", "-c", script)
	o := strings.TrimSpace(string(out))
	if strings.HasPrefix(o, "gone") {
		return errors.New("o processo já terminou")
	}
	if first := strings.SplitN(o, "\n", 2)[0]; !strings.EqualFold(first, it.Name) && !strings.HasPrefix(strings.ToLower(it.Name), strings.ToLower(first)) {
		return errors.New("o PID agora é de outro programa (" + first + "); nada foi encerrado")
	}
	if err != nil && !strings.Contains(o, it.Name) {
		return fmt.Errorf("não consegui encerrar: %v", err)
	}
	return nil
}

// stormKillLinux: encerra as cópias de uma enxurrada no WSL num comando só,
// conferindo o nome de cada PID antes (PID reciclado não é encerrado).
func stormKillLinux(g stormGroup) (int, error) {
	if !safeDistroName(g.Distro) || g.Name == "" || strings.ContainsAny(g.Name, "'\n\\") {
		return 0, errors.New("processo do WSL inválido")
	}
	var pids []string
	for _, pid := range g.PIDs {
		if pid > 1 {
			pids = append(pids, strconv.Itoa(pid))
		}
	}
	if len(pids) == 0 {
		return 0, errors.New("nada para encerrar")
	}
	script := "n=0; for p in " + strings.Join(pids, " ") + "; do read c < /proc/$p/comm 2>/dev/null || continue; " +
		"[ \"$c\" = '" + g.Name + "' ] && kill -9 $p 2>/dev/null && n=$((n+1)); done; echo killed $n"
	out, err := runHiddenOutput(20*time.Second, system32("wsl.exe"), "-d", g.Distro, "-e", "sh", "-c", script)
	o := strings.TrimSpace(string(out))
	i := strings.LastIndex(o, "killed ")
	if i < 0 {
		if err != nil {
			return 0, fmt.Errorf("não consegui encerrar no WSL: %w", err)
		}
		return 0, errors.New("o WSL não respondeu")
	}
	n, _ := strconv.Atoi(strings.TrimSpace(o[i+len("killed "):]))
	if n == 0 {
		return 0, errors.New("as cópias já terminaram")
	}
	return n, nil
}

// stormScan: muitas cópias novas do mesmo programa (proc_storm.go) dos dois
// lados; avisa e, com stormBrake cópias ainda nascendo, encerra todas.
func (h *hub) stormScan(win []apNode, winByPID map[int]*procInfo, winOK bool, linux map[string][]apNode, titles map[int]string, now time.Time) {
	paneFn := func(n apNode) (int, bool) {
		if p := winByPID[n.PID]; p != nil && apUnix(p.Created) == n.Start {
			return apPaneEnv(p)
		}
		return 0, false
	}
	changed := false
	quiet := stormQuiet.quiet(now)
	handle := func(side, distro string, gs []stormGroup) {
		gs = quietFilter(gs, quiet)
		var keep []stormGroup
		for _, g := range gs {
			if g.Total >= stormBrake && stormCanBrake(g) {
				n, err := killStorm(g)
				if err != nil {
					lifeLog("freio de cópias: não consegui encerrar " + stormText(g) + ": " + err.Error())
					keep = append(keep, g)
					continue
				}
				text := fmt.Sprintf("O Beth Studio encerrou %d cópias de %s porque abriram %d em %d min.", n, g.Name, g.New, int(stormWindow/time.Minute))
				if g.Owner != "" {
					text = fmt.Sprintf("O Beth Studio encerrou %d cópias de %s (%s) porque abriram %d em %d min.", n, g.Name, g.Owner, g.New, int(stormWindow/time.Minute))
				}
				trayBalloon("Muitos processos: cópias encerradas", text)
				lifeLog("freio de cópias: " + text)
				procStorms.drop(stormID(g))
				changed = true
				continue
			}
			keep = append(keep, g)
		}
		before := len(procStorms.list())
		for _, g := range procStorms.set(side, distro, keep, now) {
			text := stormText(g)
			trayBalloon("Muitos processos iguais", text+". Encerre pelo Beth Studio ou pelo celular.")
			lifeLog("muitas cópias: " + text)
			changed = true
		}
		if before != 0 || len(keep) != 0 {
			changed = true // a contagem muda a cada leitura
		}
	}
	if winOK {
		handle("windows", "", findStorms("windows", "", win, memOwner(win, paneFn, titles), now))
	}
	alive := map[string]bool{}
	for d, nodes := range linux {
		alive[d] = true
		handle("wsl", d, findStorms("wsl", d, nodes, memOwner(nodes, nil, titles), now))
	}
	procStorms.keepDistros(alive)
	if changed {
		h.publishCPUHogs(withTitles(cpuHogs.list(), titles))
	}
}

// memLeakScan: fugas de memória (mem_leak.go) dos dois lados e o freio de emergência.
func (h *hub) memLeakScan(win []apNode, winByPID map[int]*procInfo, winOK bool, linux map[string][]apNode, titles map[int]string, now time.Time) {
	paneFn := func(n apNode) (int, bool) {
		if p := winByPID[n.PID]; p != nil && apUnix(p.Created) == n.Start {
			return apPaneEnv(p)
		}
		return 0, false
	}
	var fresh []CPUHog
	if winOK {
		private := func(n apNode) uint64 {
			if p := winByPID[n.PID]; p != nil {
				return p.Private
			}
			return n.Mem
		}
		fresh = append(fresh, memLeaks.update("windows", "", win, private, memOwner(win, paneFn, titles), now)...)
	}
	for d, nodes := range linux {
		fresh = append(fresh, memLeaks.update("wsl", d, nodes, func(n apNode) uint64 { return n.Mem }, memOwner(nodes, nil, titles), now)...)
	}
	changed := len(fresh) > 0
	for _, it := range fresh {
		text := memLeakText(it)
		trayBalloon("Fuga de memória", text+". Encerre pelo Beth Studio ou pelo celular.")
		lifeLog("fuga de memória: " + text)
	}
	// freio de emergência
	brake := func(side, why string) {
		it, ok := brakeCandidate(memLeaks.list(), side)
		if !ok {
			return
		}
		if err := chKill(it, apKey{}); err != nil {
			lifeLog("freio de memória: não consegui encerrar " + memLeakText(it) + ": " + err.Error())
			return
		}
		text := "O Beth Studio encerrou " + memLeakText(it) + " porque " + why + "."
		trayBalloon("Memória: processo encerrado", text)
		lifeLog("freio de memória: " + text)
		memLeaks.drop(it.ID)
		changed = true
	}
	if winOK {
		var st SysStat
		readMemory(&st)
		if st.CommitLimit > 0 && st.CommitUsed*100 >= st.CommitLimit*memBrakePct {
			brake("windows", fmt.Sprintf("a memória do Windows chegou a %d%%", st.CommitUsed*100/st.CommitLimit))
		}
	}
	for d := range linux {
		if v, ok := wslMemNow.Load(d); ok {
			if m := v.(linuxMemInfo); m.Total > 0 && m.Avail*100 < m.Total*wslBrakeAvailPct {
				brake("wsl", "o WSL "+d+" ficou com "+gbText(m.Avail)+" livres")
			}
		}
	}
	if changed {
		h.publishCPUHogs(withTitles(cpuHogs.list(), titles))
	}
}
