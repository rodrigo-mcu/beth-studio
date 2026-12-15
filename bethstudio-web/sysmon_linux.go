package main

// sysmon_linux.go — Gerenciador de tarefas no Linux: RAM/CPU do sistema,
// processos do Beth Studio e CPU/RAM de cada terminal (árvore sob o host),
// lidos do /proc. Sem GPU e sem WSL.

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// linuxClkTck: USER_HZ do /proc/<pid>/stat (100 em todo Linux comum).
const linuxClkTck = 100

type sampler struct {
	prevCPU map[uint32]int64 // utime+stime em ticks
	prevAt  time.Time
	ncpu    int
	hist    []float64
	stable  map[procKey]paneMatch
}

func newSampler() *sampler {
	return &sampler{
		prevCPU: map[uint32]int64{},
		ncpu:    runtime.NumCPU(),
		stable:  map[procKey]paneMatch{},
	}
}

func (s *sampler) close() {}

func (s *sampler) prime(panes func() []PaneLite) {
	_ = s.sample(func() []PaneLite { return nil })
	time.Sleep(250 * time.Millisecond)
	_ = s.sample(panes)
	s.hist = nil
}

func (s *sampler) sample(panes func() []PaneLite) *SysmonSnapshot {
	start := time.Now()
	snap := &SysmonSnapshot{At: start}
	readLinuxMemory(&snap.System)
	snap.System.UptimeSec = linuxUptime()
	if s.ncpu <= 0 {
		s.ncpu = runtime.NumCPU()
	}
	procs := readLinuxProcesses(start)
	snap.System.Procs = len(procs)

	dt := start.Sub(s.prevAt)
	next := map[uint32]int64{}
	for _, p := range procs {
		next[p.PID] = p.CPUTime
		if old, ok := s.prevCPU[p.PID]; ok && !s.prevAt.IsZero() && dt > 50*time.Millisecond {
			delta := float64(p.CPUTime-old) / linuxClkTck
			if delta < 0 {
				delta = 0
			}
			p.CPU = delta / (dt.Seconds() * float64(s.ncpu)) * 100
		}
	}
	s.prevCPU, s.prevAt = next, start

	var sysCPU float64
	for _, p := range procs {
		sysCPU += p.CPU
	}
	if sysCPU > 100 {
		sysCPU = 100
	}
	snap.System.CPU = round1(sysCPU)
	snap.CPUHistory = s.pushHist(snap.System.CPU)

	var root unix.Statfs_t
	if unix.Statfs("/", &root) == nil && root.Blocks > 0 {
		bsize := uint64(root.Bsize)
		snap.Disk = DiskStat{Drive: "/", Total: root.Blocks * bsize, Free: root.Bavail * bsize}
	}
	snap.GPU = GPUStat{Available: false, Note: "GPU detalhada ainda não no Linux"}

	tree := buildTree(procs)
	host := findLinuxHost(procs, tree)
	paneList := []PaneLite{}
	if panes != nil {
		paneList = panes()
	}
	snap.Terminals, snap.Match, s.stable = buildTerminals(tree, host, paneList, map[procKey]string{}, s.stable)
	if snap.Match.Note == "" {
		snap.Match.Note = "no Linux a associação terminal↔processo usa a ordem sob o host (sem título de console)"
	}
	snap.BethStudio = buildBethStudioLinux(procs, host)
	snap.WSL = WSLStat{Note: "WSL só no Windows"}
	snap.SampleMs = float64(time.Since(start).Milliseconds())
	return snap
}

func (s *sampler) pushHist(v float64) []float64 {
	s.hist = append(s.hist, round1(v))
	if len(s.hist) > 60 {
		s.hist = s.hist[len(s.hist)-60:]
	}
	out := make([]float64, len(s.hist))
	copy(out, s.hist)
	return out
}

func hostPIDFromFile() uint32 {
	b, err := os.ReadFile(hostPidPath())
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	return uint32(v)
}

func findLinuxHost(procs []*procInfo, tree *procTree) *procInfo {
	want := hostPIDFromFile()
	var hosts []*procInfo
	for _, p := range procs {
		if p.Name == "bethstudio-host" {
			hosts = append(hosts, p)
			if p.PID == want {
				return p
			}
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	best := hosts[0]
	for _, h := range hosts[1:] {
		if len(tree.children[h.PID]) > len(tree.children[best.PID]) {
			best = h
		}
	}
	return best
}

// readLinuxMemory: MemTotal e MemAvailable do /proc/meminfo.
func readLinuxMemory(st *SysStat) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	var total, avail uint64
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		}
	}
	if avail > total {
		avail = total
	}
	st.RAMTotal, st.RAMAvail, st.RAMUsed = total, avail, total-avail
	if total > 0 {
		st.RAMLoad = uint32(st.RAMUsed * 100 / total)
	}
}

func linuxUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

// parseProcStat lê /proc/<pid>/stat: nome (entre parênteses, pode ter
// espaços), ppid, utime+stime e starttime (ticks desde o boot).
func parseProcStat(b []byte) (name string, ppid int, cpu, startTicks int64, ok bool) {
	s := string(b)
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r < l {
		return "", 0, 0, 0, false
	}
	name = s[l+1 : r]
	f := strings.Fields(s[r+1:])
	// f[0]=state f[1]=ppid ... f[11]=utime f[12]=stime ... f[19]=starttime
	if len(f) < 20 {
		return "", 0, 0, 0, false
	}
	ppid, _ = strconv.Atoi(f[1])
	ut, _ := strconv.ParseInt(f[11], 10, 64)
	stt, _ := strconv.ParseInt(f[12], 10, 64)
	startTicks, _ = strconv.ParseInt(f[19], 10, 64)
	return name, ppid, ut + stt, startTicks, true
}

func readLinuxProcesses(now time.Time) []*procInfo {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	boot := now.Unix() - linuxUptime()
	page := uint64(os.Getpagesize())
	var list []*procInfo
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join("/proc", e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		name, ppid, cpu, startTicks, ok := parseProcStat(b)
		if !ok {
			continue
		}
		var rss uint64
		if m, err := os.ReadFile(filepath.Join(dir, "statm")); err == nil {
			if f := strings.Fields(string(m)); len(f) > 1 {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				rss = v * page
			}
		}
		list = append(list, &procInfo{
			PID: uint32(pid), PPID: uint32(ppid), Name: name,
			Created: boot + startTicks/linuxClkTck, // segundos unix (ordem: mais antigo = menor)
			CPUTime: cpu,
			WS:      rss, PrivateWS: rss, Private: rss,
		})
	}
	return list
}

// buildBethStudioLinux: host, Studio, ponte (cli bridge) e CLI solto.
// O nome do /proc/<pid>/stat tem no máximo 15 letras.
func buildBethStudioLinux(all []*procInfo, host *procInfo) []BethProc {
	var out []BethProc
	for _, p := range all {
		switch p.Name {
		case "bethstudio-host":
			role, label := "host", "Host (bethstudio-host)"
			if host != nil && p.PID != host.PID {
				role, label = "other-host", "Outro host (bethstudio-host)"
			}
			out = append(out, BethProc{Role: role, Label: label, ProcStat: p.stat()})
		case "bethstudio-web":
			out = append(out, BethProc{Role: "studio", Label: "Studio (servidor)", ProcStat: p.stat()})
		case "bethstudio":
			out = append(out, BethProc{Role: "bridge", Label: "Ponte (bethstudio cli bridge)", ProcStat: p.stat()})
		}
	}
	return out
}
