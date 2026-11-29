package main

import (
	"testing"
	"time"
)

func TestPaneUsageWindowsAndWSL(t *testing.T) {
	win := []apNode{
		{PID: 10, PPID: 1, Name: "bethstudio-host", Start: 100},
		{PID: 20, PPID: 10, Name: "pwsh", Start: 200},
		{PID: 21, PPID: 20, Name: "claude", Start: 300, CPUSec: 0, Mem: 500 << 20},
		{PID: 22, PPID: 21, Name: "node", Start: 310, CPUSec: 0, Mem: 100 << 20},
		{PID: 30, PPID: 10, Name: "wsl", Start: 200, Mem: 10 << 20},
		{PID: 40, PPID: 1, Name: "explorer", Start: 50, Mem: 200 << 20},
	}
	paneOf := func(n apNode) (int, bool) {
		switch n.PID {
		case 20:
			return 3, true
		case 30:
			return 4, true
		}
		return 0, false
	}
	linux := []apNode{
		{PID: 500, PPID: 1, Name: "bash", Cmd: "-bash", Start: 250, HasPane: true, Pane: 4},
		{PID: 501, PPID: 500, Name: "claude", Start: 260, Mem: 1200 << 20, HasPane: true, Pane: 4},
	}
	tr := &paneUsageTracker{cpu: map[apKey]paneCPUSample{}, hot: map[apKey]int{}}
	sides := func(w, l []apNode) []paneSide {
		return []paneSide{
			{Side: "windows", Nodes: w, At: paneAtWindows(paneOf, 10)},
			{Side: "wsl", Distro: "Ubuntu", Nodes: l, At: paneAtEnv},
		}
	}
	now := time.Unix(1000, 0)
	sess := func(pane int, a apNode, _ string) (string, string) {
		if pane == 3 {
			return "abcdef12-3456", "C:/x"
		}
		return "", ""
	}
	m := tr.update(sides(win, linux), now, nil, sess)
	if len(m) != 2 {
		t.Fatalf("terminais: %v", m)
	}
	if m[3].Procs != 3 || m[3].Mem != 600<<20 || m[3].Agent == nil || m[3].Agent.PID != 21 {
		t.Fatalf("terminal 3: %+v", m[3])
	}
	if !m[3].Agent.Resume || m[3].Agent.Session != "abcdef12-3456" || m[3].Agent.Cwd != "C:/x" {
		t.Fatalf("sessão: %+v", m[3].Agent)
	}
	if m[4].Procs != 3 || m[4].Agent == nil || m[4].Agent.Side != "wsl" || !m[4].HeavyMem || m[4].Agent.Resume {
		t.Fatalf("terminal 4: %+v", m[4])
	}
	// segunda leitura: claude gastou 15 s de CPU em 15 s = 100%
	win[2].CPUSec = 15
	win[3].CPUSec = 3
	m = tr.update(sides(win, linux), now.Add(15*time.Second), nil, sess)
	if m[3].Agent.CPU != 100 || m[3].CPU != 120 || m[3].Agent.Hot != 1 || m[3].HotCPU {
		t.Fatalf("CPU: %+v %+v", m[3], m[3].Agent)
	}
	if m[3].Top[0].Name != "claude" {
		t.Fatalf("top: %+v", m[3].Top)
	}
	win[2].CPUSec = 30
	m = tr.update(sides(win, linux), now.Add(30*time.Second), nil, sess)
	if m[3].Agent.Hot != 2 || !m[3].HotCPU {
		t.Fatalf("quente: %+v", m[3].Agent)
	}
	// parou de gastar: zera
	m = tr.update(sides(win, linux), now.Add(45*time.Second), nil, sess)
	if m[3].Agent.Hot != 0 || m[3].HotCPU {
		t.Fatalf("esfriou: %+v", m[3].Agent)
	}
	if _, ok := tr.get(3); !ok {
		t.Fatal("get")
	}
	// só os terminais da lista deste Studio
	m = tr.update(sides(win, linux), now.Add(60*time.Second), func(p int) bool { return p == 4 }, sess)
	if _, ok := m[3]; ok || len(m) != 1 {
		t.Fatalf("keep: %v", m)
	}
	if _, ok := tr.get(3); ok {
		t.Fatal("get de terminal fora da lista")
	}
}

func TestAttributePanesRecycledPID(t *testing.T) {
	// o "pai" nasceu depois do filho: PID reciclado, não é do terminal
	nodes := []apNode{
		{PID: 10, PPID: 1, Name: "bethstudio-host", Start: 100},
		{PID: 20, PPID: 10, Name: "pwsh", Start: 200},
		{PID: 30, PPID: 20, Name: "x", Start: 150},
	}
	got := attributePanes(nodes, paneAtWindows(func(apNode) (int, bool) { return 7, true }, 0))
	if got[20] != 7 || len(got) != 1 {
		t.Fatalf("%v", got)
	}
	// outro host (de teste ou de outro Studio): não é deste
	if got := attributePanes(nodes, paneAtWindows(func(apNode) (int, bool) { return 7, true }, 99)); len(got) != 0 {
		t.Fatalf("outro host: %v", got)
	}
}

func TestSessionForPane(t *testing.T) {
	a := apNode{PID: 5, Start: 1000, Session: "fallback-123456", Cwd: "C:/y"}
	recs := []agentRecord{
		{Agent: "claude", SessionID: "old-session-1", Pane: 3, At: 500},                // de um claude anterior
		{Agent: "claude", SessionID: "ended-session1", Pane: 3, At: 1100, Ended: 1200}, // encerrada
		{Agent: "claude", SessionID: "other-pane-123", Pane: 4, At: 1100},
	}
	if id, cwd := sessionForPane(recs, 3, a); id != "fallback-123456" || cwd != "C:/y" {
		t.Fatalf("fallback: %q %q", id, cwd)
	}
	recs = append(recs, agentRecord{Agent: "claude", SessionID: "current-sess-1", Pane: 3, At: 1010, Cwd: "/home/r"})
	if id, cwd := sessionForPane(recs, 3, a); id != "current-sess-1" || cwd != "/home/r" {
		t.Fatalf("atual: %q %q", id, cwd)
	}
}

func TestCdCommand(t *testing.T) {
	cases := []struct{ kind, cur, dest, want string }{
		{"wsl", "/home/r", "/home/r/", ""},
		{"wsl", "/home/r", "/srv/app", "cd '/srv/app'"},
		{"wsl", "/home/r", `C:\x`, ""},
		{"pwsh", `C:\a`, `C:\b`, `Set-Location -LiteralPath 'C:\b'`},
		{"cmd", `C:\a`, `D:\b`, `cd /d "D:\b"`},
		{"powershell", `C:\a`, `C:\it's`, ""},
	}
	for _, c := range cases {
		if got := cdCommand(c.kind, c.cur, c.dest); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
}

func TestClearDone(t *testing.T) {
	h := newHub(false)
	ch := make(chan string, 1)
	h.clearWait = map[string]chan string{"cl1": ch}
	if !h.clearDone([]byte(`{"ev":"cleared","request_id":"cl1","pane_id":3}`), bridgeEvent{Ev: "cleared"}) {
		t.Fatal("não entregou")
	}
	if got := <-ch; got != "" {
		t.Fatalf("ok esperado, veio %q", got)
	}
	// ponte antiga: erro sem id vai para quem espera
	ch2 := make(chan string, 1)
	h.clearWait = map[string]chan string{"cl2": ch2}
	msg := "bad request: unknown variant `clear_scrollback`, expected one of `list`"
	if !h.clearDone(nil, bridgeEvent{Ev: "error", Message: msg}) {
		t.Fatal("não entregou o erro")
	}
	if got := <-ch2; got != errOldBridge.Error() {
		t.Fatalf("erro: %q", got)
	}
}
