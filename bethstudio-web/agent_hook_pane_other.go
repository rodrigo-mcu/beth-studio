//go:build !windows

package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// hookPaneFromProcessTree: o terminal pelo ambiente dos pais do hook (Linux/WSL, via /proc).
func hookPaneFromProcessTree() (int, bool) {
	parentOf := func(pid int) (int, bool) {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return 0, false
		}
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			return 0, false
		}
		f := strings.Fields(s[i+1:]) // estado, ppid, ...
		if len(f) < 2 {
			return 0, false
		}
		ppid, err := strconv.Atoi(f[1])
		return ppid, err == nil
	}
	paneOf := func(pid int) (int, bool) {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
		if err != nil {
			return 0, false
		}
		for _, kv := range bytes.Split(b, []byte{0}) {
			if v, ok := bytes.CutPrefix(kv, []byte("WEZTERM_PANE=")); ok {
				n, err := strconv.Atoi(strings.TrimSpace(string(v)))
				return n, err == nil && n >= 0
			}
		}
		return 0, false
	}
	return paneFromAncestors(os.Getpid(), parentOf, paneOf)
}
