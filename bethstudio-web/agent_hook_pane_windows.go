package main

import (
	"os"
	"strconv"
	"strings"
)

// hookPaneFromProcessTree: o terminal pelo ambiente dos pais do hook (Windows).
func hookPaneFromProcessTree() (int, bool) {
	ps, err := readProcesses()
	if err != nil {
		return -1, false
	}
	byPID := make(map[int]*procInfo, len(ps))
	for _, p := range ps {
		byPID[int(p.PID)] = p
	}
	parentOf := func(pid int) (int, bool) {
		p, ok := byPID[pid]
		if !ok {
			return 0, false
		}
		par, ok := byPID[int(p.PPID)]
		if !ok || par.Created > p.Created { // pai morto, ou pid reciclado
			return 0, false
		}
		return int(par.PID), true
	}
	paneOf := func(pid int) (int, bool) {
		s, found := readProcessEnvVar(uint32(pid), "WEZTERM_PANE")
		if !found {
			return 0, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(s))
		return n, err == nil && n >= 0
	}
	return paneFromAncestors(os.Getpid(), parentOf, paneOf)
}
