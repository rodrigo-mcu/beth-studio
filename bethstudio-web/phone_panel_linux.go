//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var panelCPU struct {
	sync.Mutex
	busy, total uint64
	at          time.Time
	pct         float64
	ok          bool
}

// parseCPUTotal: a linha "cpu" de /proc/stat (user nice system idle iowait irq softirq steal).
func parseCPUTotal(s string) (busy, total uint64, ok bool) {
	line, _, _ := strings.Cut(s, "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	for i, x := range f[1:min(len(f), 9)] {
		n, err := strconv.ParseUint(x, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		total += n
		if i != 3 && i != 4 {
			busy += n
		}
	}
	return busy, total, true
}

func panelCPUNow() *float64 {
	c := &panelCPU
	c.Lock()
	defer c.Unlock()
	read := func() (uint64, uint64, bool) {
		b, _ := os.ReadFile("/proc/stat")
		return parseCPUTotal(string(b))
	}
	if time.Since(c.at) > time.Minute { // a média vale desde a consulta anterior; a primeira mede 200 ms
		if b, t, ok := read(); ok {
			c.busy, c.total, c.at, c.ok = b, t, time.Now(), false
			time.Sleep(200 * time.Millisecond)
		}
	}
	if b, t, ok := read(); ok && t > c.total && b >= c.busy {
		c.pct = round1(float64(b-c.busy) / float64(t-c.total) * 100)
		c.busy, c.total, c.at, c.ok = b, t, time.Now(), true
	}
	if !c.ok {
		return nil
	}
	v := c.pct
	return &v
}

func panelPC(now time.Time) panelPCView {
	var st SysStat
	readLinuxMemory(&st)
	return panelPCView{Now: now.Unix(), OS: "linux", CPU: panelCPUNow(), RAMUsed: st.RAMUsed, RAMTotal: st.RAMTotal, Disk: panelRootDisk()}
}
