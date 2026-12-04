package main

import (
	"path/filepath"
	"strings"
)

// bgClaudeClients: os claude.exe do Windows que estão no terminal `pane` (WEZTERM_PANE no
// ambiente deles), com a hora de criação que o diário de anexações do Claude também grava.
func bgClaudeClients(pane int) []bgClient {
	ps, err := readProcesses()
	if err != nil {
		return nil
	}
	var out []bgClient
	for _, p := range ps {
		if !strings.EqualFold(p.Name, "claude.exe") {
			continue
		}
		if pn, ok := apPaneEnv(p); ok && pn == pane {
			out = append(out, bgClient{PID: int(p.PID), Start: p.Created})
		}
	}
	return out
}

func defaultBgDeps() bgDeps {
	return bgDeps{
		clients: bgClaudeClients,
		claudeDir: func() string {
			if h := windowsHomeDir(); h != "" {
				return filepath.Join(h, ".claude")
			}
			return ""
		},
	}
}
