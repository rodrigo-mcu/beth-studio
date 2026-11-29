package main

import (
	"strings"
	"testing"
	"time"
)

func TestAutoKillOnlyOldOrphans(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	items := []AgentProc{
		{ID: "a", Orphan: true, Started: now.Unix() - 20*60},                  // sobra velha: encerra
		{ID: "b", Orphan: true, Started: now.Unix() - 5*60},                   // sobra nova: espera
		{ID: "c", Orphan: false, Started: now.Unix() - 3*3600},                // agente vivo: nunca
		{ID: "d", Orphan: true, Via: "wsl.exe", Started: now.Unix() - 3*3600}, // mandado do Windows: nunca
	}
	var killed []string
	done := autoKillOrphans(items, now, func(it AgentProc) error { killed = append(killed, it.ID); return nil })
	if len(done) != 1 || len(killed) != 1 || killed[0] != "a" {
		t.Fatalf("encerrou %v", killed)
	}
}

func TestOrphanMCPAndAutomationBrowser(t *testing.T) {
	cases := map[string]apNode{
		"tool:mcp":    {Name: "node", Cmd: "node /home/x/.npm/_npx/1/node_modules/.bin/playwright-mcp"},
		"tool:chrome": {Name: "chrome", Cmd: `C:\x\chrome.exe --remote-debugging-pipe --user-data-dir=C:\Temp\ms-playwright`},
		"none:chrome": {Name: "chrome", Cmd: `"C:\Program Files\Google\Chrome\Application\chrome.exe" --flag-switches-begin`},
		"none:node":   {Name: "node", Cmd: "node server.js"},
	}
	for want, n := range cases {
		got := apOrphanKind(n)
		if (strings.HasPrefix(want, "tool") && got != "tool") || (strings.HasPrefix(want, "none") && got != "") {
			t.Errorf("%s: %q", want, got)
		}
	}
}

func TestAgentMemUseAndAlert(t *testing.T) {
	nodes := []apNode{
		{PID: 1, PPID: 0, Name: "bash", Start: 1},
		{PID: 10, PPID: 1, Name: "claude", Start: 2, Mem: 1 << 30, Cwd: "/m/repo/mobi"},
		{PID: 11, PPID: 10, Name: "node", Start: 3, Mem: 1 << 30},
		{PID: 12, PPID: 11, Name: "chrome", Start: 4, Mem: 3 << 30},
		{PID: 20, PPID: 1, Name: "vim", Start: 2, Mem: 5 << 30}, // sem agente: fora
	}
	use := agentMemUse(nodes, func(a apNode) string { return "agente " + a.Name + " em mobi" })
	if len(use) != 1 || use[0].Bytes != 5<<30 || !strings.Contains(strings.Join(use[0].Top, ";"), "chrome 3,0 GB") {
		t.Fatalf("%+v", use)
	}
	agentMemAlerts = &hourlyWatch{}
	title, text, ok := checkAgentMem(use, time.Unix(1, 0))
	if !ok || title == "" || !strings.Contains(text, "5,0 GB") {
		t.Fatalf("%q", text)
	}
	if _, _, ok := checkAgentMem(use, time.Unix(60, 0)); ok {
		t.Fatal("uma vez por hora")
	}
}

func TestWSLMemAlert(t *testing.T) {
	m, ok := parseLinuxMem("NOW 1\nMEM 20971520 1048576 16777216 8388608\n")
	if !ok || m.Total != 20<<30 || m.Avail != 1<<30 {
		t.Fatalf("%+v %v", m, ok)
	}
	wslMemAlerts = &hourlyWatch{}
	nodes := []apNode{{Name: "claude", Mem: 4 << 30}, {Name: "claude", Mem: 1 << 30}, {Name: "cc1plus", Mem: 6 << 30}}
	_, text, ok := checkWSLMem("Debian", m, nodes, time.Unix(1, 0))
	if !ok || !strings.Contains(text, "cc1plus 6,0 GB") || !strings.Contains(text, "claude (2) 5,0 GB") {
		t.Fatalf("%q", text)
	}
	if _, _, ok := checkWSLMem("Debian", linuxMemInfo{Total: 20 << 30, Avail: 10 << 30}, nodes, time.Unix(99999, 0)); ok {
		t.Fatal("com 50% livre não avisa")
	}
}
