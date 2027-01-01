package main

// sysmon_wsl.go — os processos do WSL2 que mais pesam AGORA (Gerenciador de
// tarefas). A cada 5 s, com o painel aberto, um único comando por distro lê
// /proc/<pid>/stat de todos os processos e devolve pid, pai, início, tempo de
// CPU e memória. A CPU é a diferença do tempo entre duas coletas: o `pcpu` do
// ps é a média desde que o processo nasceu e não serve para "agora".
//
// A coleta anterior vai para o comando pela entrada padrão, para o awk saber
// quem mais gastou desde então e ler linha de comando e pasta só desses e dos
// maiores em memória. Assim basta um wsl.exe, e nada é gravado na distro.
// Só usa sh, cat, awk, head, tr e ls, como existem no BusyBox.
//
// A linha de comando passa por maskArgs (secret_args.go) antes de sair daqui e
// nunca vai para log.

import (
	"bufio"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	wslTopN        = 15   // maiores em CPU e maiores em RAM (também no script)
	wslGroupMin    = 3    // a partir de quantos iguais existe a soma por programa
	wslGroupKids   = 8    // processos de cada soma mandados para a tela
	wslMaxRows     = 150  // teto da lista mandada para a tela
	wslArgsMax     = 600  // bytes lidos de cada linha de comando (também no script)
	wslUserHZ      = 100  // USER_HZ: fixo na ABI do Linux em x86 e ARM
	wslPageSize    = 4096 // o kernel do WSL2 usa páginas de 4 KB
	wslMaxGap      = 60.0 // s: com a coleta anterior mais velha que isso, a média não é "agora"
	wslProbeOutMax = 1 << 20
)

// wslTopScript: memória, disco, carga e swap (parseDistroProbe) e, depois da
// linha PROCS, os processos (parseWSLProcs).
const wslTopScript = `free -b; df -B1 -P / 2>/dev/null || df -P /; cat /proc/loadavg /proc/swaps 2>/dev/null; ` +
	`for z in /sys/block/zram*; do test -r $z/mm_stat && echo ZRAM ${z##*/} $(cat $z/mm_stat); done; ` +
	`up=; cpus=; read -r up x < /proc/uptime; read -r cpus < /sys/devices/system/cpu/online; echo "PROCS ${up:--} ${cpus:--} $$"; ` +
	`o=$({ cat; echo =; cat /proc/[0-9]*/stat 2>/dev/null; } | awk -v N=15 '
function ins(v,p,V,P,  j){if((N in V)&&v<=V[N])return;for(j=N-1;j>0&&(!(j in V)||V[j]<v);j--)if(j in V){V[j+1]=V[j];P[j+1]=P[j]}V[j+1]=v;P[j+1]=p}
!s{if($1=="=")s=1;else{b[$1" "$2]=$3;h=1}next}
{if(!match($0,/^[0-9]+ \(.*\) /))next;r=substr($0,RLENGTH+1);a=index($0,"(");p=substr($0,1,a-2);c=substr($0,a+1,RLENGTH-a-2);if(split(r,f," ")<22)next
t=f[12]+f[13];k=p" "f[20];printf "P %s %s %s %.0f %s %s\n",p,f[2],f[20],t,f[22],c
d=(k in b)?t-b[k]:t;if(d>0)ins(d,p,cv,cp);if(f[22]+0>0)ins(f[22]+0,p,mv,mp)}
END{for(i=1;i<=N;i++){if(i in cp)u[cp[i]];if(i in mp)u[mp[i]]}l="PICK";for(p in u)l=l" "p;print l}'); ` +
	`printf '%s\n' "$o"; c=; d=; for p in ${o##*PICK}; do c="$c /proc/$p/cmdline"; d="$d /proc/$p/cwd"; done; ` +
	`echo CWDS; ls -ldn $d /dev/null 2>/dev/null; echo ARGS; head -v -c 600 $c /dev/null 2>/dev/null | tr '\000' '\001'; echo; echo END`

// LinuxProc: um processo de uma distro. CPU nil = ainda não medida.
type LinuxProc struct {
	PID  int      `json:"pid"`
	RSS  uint64   `json:"rss"`
	CPU  *float64 `json:"cpu,omitempty"` // % de todos os núcleos da VM, desde a coleta anterior
	Age  int64    `json:"age"`           // s desde que nasceu
	Comm string   `json:"comm"`          // nome no kernel: a chave da soma por programa
	Name string   `json:"name"`          // o programa (node, claude, python3...)
	Args string   `json:"args,omitempty"`
	Cmd  string   `json:"cmd,omitempty"` // linha inteira (até 500 caracteres), sem segredos
	Cwd  string   `json:"cwd,omitempty"`
	Pane *int     `json:"pane,omitempty"` // o terminal do Studio
}

// LinuxProg: a soma de todos os processos de mesmo nome, inclusive os que não
// estão na lista.
type LinuxProg struct {
	Comm  string   `json:"comm"`
	Name  string   `json:"name"`
	Count int      `json:"count"`
	RSS   uint64   `json:"rss"`
	CPU   *float64 `json:"cpu,omitempty"`
}

type wslKey struct {
	PID   int
	Start uint64 // ticks desde que a VM ligou
}

type wslRaw struct {
	wslKey
	PPID  int
	Ticks uint64
	RSS   uint64
	Comm  string
	Args  []string
	Cut   bool // a linha de comando passou de wslArgsMax
	Cwd   string
}

type wslProbe struct {
	Uptime float64
	CPUs   int
	Self   int // o sh da própria coleta
	Procs  []wslRaw
	Whole  bool // a lista de processos chegou inteira (a saída pode ser cortada pelo prazo)
}

// parseCPUList: "0-23", "0-3,8-11" ou "0".
func parseCPUList(s string) int {
	n := 0
	for _, r := range strings.Split(s, ",") {
		a, b, ranged := strings.Cut(strings.TrimSpace(r), "-")
		x, e1 := strconv.Atoi(a)
		if e1 != nil {
			continue
		}
		y := x
		if ranged {
			var e2 error
			if y, e2 = strconv.Atoi(b); e2 != nil || y < x {
				continue
			}
		}
		n += y - x + 1
	}
	return n
}

// splitWSLProbe separa a parte do parseDistroProbe da parte dos processos.
func splitWSLProbe(s string) (sys, procs string) {
	if strings.HasPrefix(s, "PROCS ") {
		return "", s
	}
	if i := strings.Index(s, "\nPROCS "); i >= 0 {
		return s[:i+1], s[i+1:]
	}
	return s, ""
}

// procFile: "/proc/123/cwd" -> 123.
func procFile(s, file string) (int, bool) {
	s, ok := strings.CutPrefix(s, "/proc/")
	if !ok {
		return 0, false
	}
	if s, ok = strings.CutSuffix(s, "/"+file); !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

func parseWSLProcs(s string) wslProbe {
	var v wslProbe
	at := map[int]int{} // pid -> índice
	cmd := map[int]*strings.Builder{}
	var cur *strings.Builder
	part := ""
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(nil, wslProbeOutMax+1)
	for sc.Scan() {
		ln := sc.Text()
		switch part {
		case "":
			if f := strings.Fields(ln); len(f) == 4 && f[0] == "PROCS" {
				v.Uptime, _ = strconv.ParseFloat(f[1], 64)
				v.CPUs = parseCPUList(f[2])
				v.Self, _ = strconv.Atoi(f[3])
			}
			part = "procs"
		case "procs":
			if ln == "PICK" || strings.HasPrefix(ln, "PICK ") {
				v.Whole, part = true, "pick"
				continue
			}
			f := strings.SplitN(ln, " ", 7)
			if len(f) != 7 || f[0] != "P" {
				continue
			}
			pid, e1 := strconv.Atoi(f[1])
			ppid, e2 := strconv.Atoi(f[2])
			start, e3 := strconv.ParseUint(f[3], 10, 64)
			ticks, e4 := strconv.ParseUint(f[4], 10, 64)
			pages, e5 := strconv.ParseUint(f[5], 10, 64)
			if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil {
				continue
			}
			at[pid] = len(v.Procs)
			v.Procs = append(v.Procs, wslRaw{wslKey: wslKey{pid, start}, PPID: ppid, Ticks: ticks, RSS: pages * wslPageSize, Comm: wslText(f[6])})
		case "pick":
			if ln == "CWDS" {
				part = "cwds"
			}
		case "cwds":
			if ln == "ARGS" {
				part = "args"
				continue
			}
			left, dir, ok := strings.Cut(ln, " -> ")
			if !ok {
				continue
			}
			if pid, ok := procFile(left[strings.LastIndexByte(left, ' ')+1:], "cwd"); ok {
				if i, ok := at[pid]; ok {
					v.Procs[i].Cwd = wslText(dir)
				}
			}
		case "args":
			// cabeçalho do head -v; um comando com quebra de linha segue no mesmo processo
			if h, ok := strings.CutPrefix(ln, "==> "); ok {
				if h, ok = strings.CutSuffix(h, " <=="); ok {
					if h == "/dev/null" {
						cur = nil
						continue
					}
					if pid, ok := procFile(h, "cmdline"); ok && cmd[pid] == nil {
						cur = &strings.Builder{}
						cmd[pid] = cur
						continue
					}
				}
			}
			if cur != nil {
				cur.WriteString(ln)
				cur.WriteByte('\n')
			}
		}
	}
	for pid, b := range cmd {
		i, ok := at[pid]
		if !ok {
			continue
		}
		raw := strings.TrimRight(b.String(), "\n") // o head põe uma linha vazia entre os arquivos
		p := &v.Procs[i]
		p.Cut = len(raw) >= wslArgsMax
		for _, a := range strings.Split(strings.TrimRight(raw, "\x01"), "\x01") {
			p.Args = append(p.Args, wslText(a))
		}
		if len(p.Args) == 1 && p.Args[0] == "" {
			p.Args = nil
		}
	}
	return v
}

// wslText: uma linha, sem caracteres de controle.
func wslText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	return strings.Join(strings.Fields(s), " ")
}

// --- CPU entre duas coletas ------------------------------------------------

// wslMeterState: a coleta anterior de uma distro.
type wslMeterState struct {
	uptime float64
	ticks  map[wslKey]uint64
	shown  map[wslKey]LinuxProc // para quando a saída é cortada antes dos comandos
}

// baseline: a coleta anterior, para a entrada padrão do script.
func (m *wslMeterState) baseline() string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	for k, t := range m.ticks {
		b.WriteString(strconv.Itoa(k.PID))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatUint(k.Start, 10))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatUint(t, 10))
		b.WriteByte('\n')
	}
	return b.String()
}

// cpuPct: % de todos os núcleos da VM desde a coleta anterior; nil = não dá
// para saber (primeira coleta, contador que voltou, VM reiniciada).
func (m *wslMeterState) cpuPct(p wslRaw, v wslProbe) *float64 {
	if m == nil || v.CPUs <= 0 {
		return nil
	}
	dt := v.Uptime - m.uptime
	if dt < 0.5 || dt > wslMaxGap {
		return nil
	}
	old, ok := m.ticks[p.wslKey]
	if !ok && float64(p.Start)/wslUserHZ < m.uptime-0.02 {
		return nil // já existia e a coleta anterior não o viu
	}
	if p.Ticks < old { // ok falso: nasceu depois da coleta anterior, old = 0
		return nil
	}
	pct := min(100, float64(p.Ticks-old)/wslUserHZ/dt/float64(v.CPUs)*100)
	pct = float64(int64(pct*100+0.5)) / 100
	return &pct
}

// step calcula a tela desta coleta e guarda a base da próxima. paneOf diz o
// terminal de um processo (nil = não se sabe).
func (m *wslMeterState) step(v wslProbe, paneOf func(wslRaw) *int) (top []LinuxProc, progs []LinuxProg, next *wslMeterState) {
	next = &wslMeterState{uptime: v.Uptime, ticks: make(map[wslKey]uint64, len(v.Procs)), shown: map[wslKey]LinuxProc{}}
	byPID := make(map[int]wslRaw, len(v.Procs))
	for _, p := range v.Procs {
		next.ticks[p.wslKey] = p.Ticks
		byPID[p.PID] = p
	}
	own := func(p wslRaw) bool { // a própria coleta não entra na conta
		for range 4 {
			if p.PID == v.Self {
				return true
			}
			par, ok := byPID[p.PPID]
			if !ok {
				return false
			}
			p = par
		}
		return false
	}
	type item struct {
		raw wslRaw
		cpu *float64
	}
	val := func(c *float64) float64 {
		if c == nil {
			return -1
		}
		return *c
	}
	var all []item
	groups := map[string][]int{}
	for _, p := range v.Procs {
		if v.Self > 0 && own(p) {
			continue
		}
		groups[p.Comm] = append(groups[p.Comm], len(all))
		all = append(all, item{p, m.cpuPct(p, v)})
	}
	pick := map[int]bool{}
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	first := func(idx []int, n int, more func(a, b item) bool, keep func(item) bool) {
		sort.SliceStable(idx, func(i, j int) bool { return more(all[idx[i]], all[idx[j]]) })
		for _, i := range idx {
			if n == 0 || len(pick) >= wslMaxRows {
				return
			}
			if keep(all[i]) {
				pick[i] = true
				n--
			}
		}
	}
	moreCPU := func(a, b item) bool {
		if x, y := val(a.cpu), val(b.cpu); x != y {
			return x > y
		}
		return a.raw.RSS > b.raw.RSS
	}
	moreRSS := func(a, b item) bool { return a.raw.RSS > b.raw.RSS }
	first(order, wslTopN, moreCPU, func(x item) bool { return val(x.cpu) > 0 })
	first(order, wslTopN, moreRSS, func(x item) bool { return x.raw.RSS > 0 })

	// soma por programa: os que aparecem na lista e os que só pesam juntos
	sum := map[string]*LinuxProg{}
	var many []*LinuxProg
	for comm, idx := range groups {
		if len(idx) < wslGroupMin {
			continue
		}
		g := &LinuxProg{Comm: comm, Name: comm, Count: len(idx)}
		for _, i := range idx {
			g.RSS += all[i].raw.RSS
			if c := all[i].cpu; c != nil {
				if g.CPU == nil {
					g.CPU = new(float64)
				}
				*g.CPU += *c
			}
		}
		if g.RSS == 0 && val(g.CPU) <= 0 {
			continue
		}
		sum[comm] = g
		many = append(many, g)
	}
	want := map[string]bool{}
	for i := range pick {
		want[all[i].raw.Comm] = true
	}
	for _, more := range []func(a, b *LinuxProg) bool{
		func(a, b *LinuxProg) bool { return val(a.CPU) > val(b.CPU) },
		func(a, b *LinuxProg) bool { return a.RSS > b.RSS },
	} {
		sort.Slice(many, func(i, j int) bool {
			if more(many[i], many[j]) != more(many[j], many[i]) {
				return more(many[i], many[j])
			}
			return many[i].Comm < many[j].Comm
		})
		for _, g := range many[:min(wslTopN, len(many))] {
			want[g.Comm] = true
		}
	}
	for _, g := range many {
		if want[g.Comm] {
			first(groups[g.Comm], wslGroupKids, moreCPU, func(item) bool { return true })
		}
	}

	for i := range pick {
		x := all[i]
		p := LinuxProc{PID: x.raw.PID, RSS: x.raw.RSS, CPU: x.cpu, Age: max(0, int64(v.Uptime-float64(x.raw.Start)/wslUserHZ)), Comm: x.raw.Comm, Cwd: maskKnown(x.raw.Cwd)}
		p.Name, p.Args, p.Cmd = describeArgs(x.raw.Comm, x.raw.Args, x.raw.Cut)
		if m != nil && len(x.raw.Args) == 0 && x.raw.Cwd == "" {
			if old, ok := m.shown[x.raw.wslKey]; ok && old.Comm == p.Comm {
				p.Name, p.Args, p.Cmd, p.Cwd = old.Name, old.Args, old.Cmd, old.Cwd
			}
		}
		if paneOf != nil {
			p.Pane = paneOf(x.raw)
		}
		next.shown[x.raw.wslKey] = p
		top = append(top, p)
	}
	sort.Slice(top, func(i, j int) bool {
		if a, b := val(top[i].CPU), val(top[j].CPU); a != b {
			return a > b
		}
		if top[i].RSS != top[j].RSS {
			return top[i].RSS > top[j].RSS
		}
		return top[i].PID < top[j].PID
	})
	named := map[string]bool{}
	for _, p := range top { // o nome do programa vem do maior que tem linha de comando
		if g := sum[p.Comm]; g != nil && p.Cmd != "" && !named[p.Comm] {
			g.Name, named[p.Comm] = p.Name, true
		}
	}
	for i := range top {
		if g := sum[top[i].Comm]; g != nil && top[i].Cmd == "" {
			top[i].Name = g.Name
		}
	}
	for comm, g := range sum {
		if want[comm] {
			if g.CPU != nil {
				*g.CPU = min(100, float64(int64(*g.CPU*100+0.5))/100)
			}
			progs = append(progs, *g)
		}
	}
	sort.Slice(progs, func(i, j int) bool { return progs[i].Comm < progs[j].Comm })
	return top, progs, next
}

// describeArgs: o programa, os argumentos resumidos e a linha inteira, já sem
// segredos.
func describeArgs(comm string, argv []string, cut bool) (name, short, full string) {
	if len(argv) == 0 {
		return comm, "", ""
	}
	argv = append([]string(nil), argv...)
	if cut { // o fim pode ser metade de um segredo
		last := &argv[len(argv)-1]
		*last = (*last)[:strings.LastIndexByte(*last, ' ')+1] + "…"
	}
	argv = maskArgs(argv)
	// processo que trocou o próprio título ("nginx: worker process") tem um argumento só
	head, rest, _ := strings.Cut(argv[0], " ")
	name = strings.TrimSuffix(path.Base(strings.TrimPrefix(head, "-")), ":")
	if name == "" || name == "." || name == "/" || name == "…" || strings.Contains(name, secretMask) {
		name = comm
	}
	var parts []string
	if rest != "" {
		parts = append(parts, rest)
	}
	for _, a := range argv[1:] {
		parts = append(parts, shortPath(a))
	}
	return name, cutRunes(strings.Join(parts, " "), 140), cutRunes(strings.Join(argv, " "), 500)
}

// shortPath: "/home/x/app/node_modules/.bin/vite" -> "…/.bin/vite".
func shortPath(a string) string {
	if !strings.HasPrefix(a, "/") || strings.Contains(a, " ") {
		return a
	}
	f := strings.Split(strings.TrimRight(a, "/"), "/")
	if len(f) < 4 {
		return a
	}
	return "…/" + strings.Join(f[len(f)-2:], "/")
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// --- de qual terminal é o processo -----------------------------------------

// wslScan: a última varredura de 15 s (scanProcesses), que já lê o
// WEZTERM_PANE dos agentes e dos shells de cada terminal. Só guarda a lista: a
// conta é feita quando alguém pede.
type wslScan struct {
	nodes []apNode
	at    time.Time
	prev  []apNode
	prevT time.Time
}

var (
	wslScanMu sync.Mutex
	wslScans  = map[string]wslScan{}
)

func noteWSLScan(linux map[string][]apNode, now time.Time) {
	wslScanMu.Lock()
	defer wslScanMu.Unlock()
	next := make(map[string]wslScan, len(linux))
	for d, nodes := range linux {
		old := wslScans[d]
		next[d] = wslScan{nodes: nodes, at: now, prev: old.nodes, prevT: old.at}
	}
	wslScans = next
}

func wslScanOf(distro string, now time.Time) (wslScan, bool) {
	wslScanMu.Lock()
	defer wslScanMu.Unlock()
	s, ok := wslScans[distro]
	return s, ok && now.Sub(s.at) <= wslMeterStale
}

// wslPaneFinder: o terminal de cada processo, pelo próprio ou por quem o abriu
// (um processo mais novo que a varredura herda o do pai).
func wslPaneFinder(nodes []apNode, v wslProbe, now time.Time) func(wslRaw) *int {
	panes := attributePanes(nodes, paneAtEnv)
	born := make(map[int]int64, len(panes))
	for _, n := range nodes {
		if _, ok := panes[n.PID]; ok {
			born[n.PID] = n.Start
		}
	}
	byPID := make(map[int]wslRaw, len(v.Procs))
	for _, p := range v.Procs {
		byPID[p.PID] = p
	}
	return func(p wslRaw) *int {
		for range 40 {
			unix := now.Unix() - int64(v.Uptime-float64(p.Start)/wslUserHZ)
			if s, ok := born[p.PID]; ok && apAbs(s-unix) <= 3 {
				pane := panes[p.PID]
				return &pane
			}
			par, ok := byPID[p.PPID]
			if !ok || par.PID == p.PID || par.Start > p.Start {
				return nil
			}
			p = par
		}
		return nil
	}
}

// --- os 3 maiores, para o Painel do celular ---------------------------------

// wslTopProc: só nome e números (phone_panel.go: o celular não recebe comando nem pasta).
type wslTopProc struct {
	Name string   `json:"name"`
	CPU  *float64 `json:"cpu,omitempty"` // % da máquina inteira, como a CPU do WSL2 no Painel
	Mem  uint64   `json:"mem"`
}

// wslTop3: os maiores das duas últimas varreduras de 15 s; não lê nada.
func wslTop3(now time.Time, cores int) (byCPU, byMem []wslTopProc) {
	wslScanMu.Lock()
	scans := make([]wslScan, 0, len(wslScans))
	for _, s := range wslScans {
		scans = append(scans, s)
	}
	wslScanMu.Unlock()
	var all []wslTopProc
	for _, s := range scans {
		if now.Sub(s.at) > wslMeterStale {
			continue
		}
		dt := s.at.Sub(s.prevT).Seconds()
		old := map[int]apNode{}
		if dt >= 1 && dt <= wslMeterStale.Seconds() {
			for _, n := range s.prev {
				old[n.PID] = n
			}
		}
		for _, n := range s.nodes {
			p := wslTopProc{Name: wslNodeName(n), Mem: n.Mem}
			if o, ok := old[n.PID]; ok && cores > 0 && apAbs(o.Start-n.Start) <= 3 && n.CPUSec >= o.CPUSec {
				c := round1(min(100, (n.CPUSec-o.CPUSec)/dt/float64(cores)*100))
				p.CPU = &c
			}
			all = append(all, p)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Mem > all[j].Mem })
	for _, p := range all {
		if p.Mem > 0 && len(byMem) < 3 {
			byMem = append(byMem, p)
		}
		if p.CPU != nil && *p.CPU > 0 {
			byCPU = append(byCPU, p)
		}
	}
	sort.SliceStable(byCPU, func(i, j int) bool { return *byCPU[i].CPU > *byCPU[j].CPU })
	return byCPU[:min(3, len(byCPU))], byMem
}

// wslNodeName: o node se chama "MainThread" no kernel; o nome vem do executável.
func wslNodeName(n apNode) string {
	if n.Name != "mainthread" && n.Name != "node-mainthread" {
		return cutRunes(maskKnown(n.Name), 40)
	}
	f := strings.Fields(n.Cmd)
	if len(f) == 0 {
		return n.Name
	}
	return cutRunes(maskKnown(path.Base(f[0])), 40)
}
