package main

import (
	"encoding/json"
	"testing"
	"time"
)

func rootsFixture() []apNode {
	return []apNode{
		{PID: 10, PPID: 1, Name: "bethstudio-host", Start: 100},
		{PID: 11, PPID: 10, Name: "openconsole", Start: 200},
		{PID: 20, PPID: 10, Name: "powershell", Start: 200},
		{PID: 21, PPID: 20, Name: "claude", Start: 300},
		{PID: 30, PPID: 10, Name: "wsl", Start: 200},
		{PID: 31, PPID: 30, Name: "wsl", Start: 201},
		{PID: 40, PPID: 10, Name: "cmd", Start: 50}, // nasceu antes do host: PID reciclado
		{PID: 99, PPID: 1, Name: "bethstudio-host", Start: 100},
		{PID: 98, PPID: 99, Name: "cmd", Start: 200}, // de outro host
	}
}

func fixtureRoots() map[int][]string {
	pane := map[int]int{11: 5, 20: 10, 21: 10, 30: 3, 31: 3, 40: 7, 98: 10}
	paneOf := func(n apNode) (int, bool) { p, ok := pane[n.PID]; return p, ok }
	return rootPrograms(rootsFixture(), paneAtWindows(paneOf, 10), func(n apNode) []string {
		if n.Name == "wsl" {
			return []string{"wsl.exe", "-d", "Debian"}
		}
		return []string{n.Name + ".exe"}
	})
}

func TestRootProgramsAreTheDirectChildrenOfOurHost(t *testing.T) {
	got := fixtureRoots()
	if len(got) != 2 || got[10][0] != "powershell.exe" || got[3][2] != "Debian" {
		t.Fatalf("%v", got)
	}
}

func TestRootProgramBeatsTitleAndStaleGUI(t *testing.T) {
	roots := fixtureRoots()
	stale := map[int][]string{10: {"wsl.exe", "-d", "Ubuntu"}, 3: {"wsl.exe", "-d", "Velha"}}
	argv := paneArgv(stale, roots)
	if k := classifyPane(10, "✳ Corrigir o cmd.exe", "", argv, nil); k.Kind != "powershell" || !k.Agent {
		t.Fatalf("%+v", k)
	}
	if k := classifyPane(3, "x", "", argv, nil); k.Kind != "wsl" || k.Distro != "Debian" {
		t.Fatalf("%+v", k)
	}
	// só o nome do programa: a distro do arquivo continua valendo
	if a := paneArgv(stale, map[int][]string{3: {"wsl.exe"}}); len(a[3]) != 3 {
		t.Fatalf("%v", a[3])
	}
	// o que o Studio abriu continua sendo o que ele sabe
	if k := classifyPane(10, "x", "", argv, map[int]string{10: "cmd"}); k.Kind != "cmd" {
		t.Fatalf("%+v", k)
	}
}

func TestPaneRootStoreIsPerHost(t *testing.T) {
	var s paneRootStore
	if s.note("", map[int][]string{1: {"cmd.exe"}}) || s.get("") != nil {
		t.Fatal("sem identidade do host não vale")
	}
	if !s.note("a", map[int][]string{1: {"cmd.exe"}}) || s.note("a", map[int][]string{1: {"cmd.exe"}}) {
		t.Fatal("mudou / não mudou")
	}
	if !s.note("a", map[int][]string{2: {"pwsh.exe"}}) || len(s.get("a")) != 2 {
		t.Fatal("o que já se sabia fica")
	}
	if s.get("b") != nil {
		t.Fatal("outro host")
	}
	s.note("b", map[int][]string{9: {"cmd.exe"}})
	if len(s.get("b")) != 1 {
		t.Fatal("host novo começa do zero")
	}
}

// O caso real (terminais 10 e 33 de 2026-12-01): shell do Windows aberto pela CLI, com o
// Claude aberto e título que não diz nada.
func TestUnknownPaneEntersTheRecipe(t *testing.T) {
	list := []byte(`{"ev":"list","panes":[
 {"pane_id":10,"title":"✳ Placa nova","cwd":"file:///C:/mcu/placa"},
 {"pane_id":33,"title":"✳ Outra","cwd":""},
 {"pane_id":34,"title":"✳ No Linux","cwd":""},
 {"pane_id":35,"title":"x","cwd":""},
 {"pane_id":36,"title":"programa","cwd":""},
 {"pane_id":37,"title":"✳ Claude direto","cwd":""}]}`)
	recs := []agentRecord{
		{Agent: "claude", SessionID: "aaaaaaaa-1111", Pane: 10, Side: "windows", Cwd: `C:\mcu\placa`, At: 5},
		{Agent: "claude", SessionID: "bbbbbbbb-2222", Pane: 33, Side: "windows", Cwd: `D:\obra`, At: 5},
		{Agent: "claude", SessionID: "cccccccc-3333", Pane: 34, Side: "wsl", Cwd: "/home/dev/x", At: 5},
		{Agent: "claude", SessionID: "dddddddd-4444", Pane: 37, Side: "windows", Cwd: `C:\c`, At: 5},
	}
	kinds := func(roots map[int][]string) []byte { return enrichList(list, paneArgv(nil, roots), nil) }
	fb := func() *specFallback {
		return &specFallback{winShell: "powershell", agents: agentsByPane(recs),
			prev: map[int]paneSpec{35: {PaneID: 35, Kind: "pwsh", ShellID: "pwsh", Cwd: `E:\p`}}}
	}
	// nada se sabe do processo
	progs := map[int][]string{36: {"notepad.exe"}, 37: {"claude.exe"}}
	specs := attachAgentSessions(buildSpecsWith(kinds(progs), nil, nil, fb), recs)
	if len(specs) != 5 {
		t.Fatalf("%+v", specs)
	}
	want := map[int][3]string{
		10: {"powershell", `C:\mcu\placa`, "aaaaaaaa-1111"},
		33: {"powershell", `D:\obra`, "bbbbbbbb-2222"},
		34: {"wsl.default", "/home/dev/x", "cccccccc-3333"},
		35: {"pwsh", `E:\p`, ""}, // o que a receita deste host já dizia
		37: {"powershell", `C:\c`, "dddddddd-4444"},
	}
	for id, w := range want {
		s, ok := specByPane(specs, id)
		sid := ""
		if s.Resume != nil {
			sid = s.Resume.SessionID
		}
		if !ok || s.ShellID != w[0] || s.Cwd != w[1] || sid != w[2] {
			t.Errorf("%d: %+v (sessão %q)", id, s, sid)
		}
	}
	// com o programa raiz: o shell de verdade
	progs[10], progs[33] = []string{"cmd.exe"}, []string{"pwsh.exe"}
	specs = buildSpecsWith(kinds(progs), nil, nil, fb)
	a, _ := specByPane(specs, 10)
	b, _ := specByPane(specs, 33)
	if a.ShellID != "cmd" || a.Cwd != `C:\mcu\placa` || b.ShellID != "pwsh" {
		t.Fatalf("%+v %+v", a, b)
	}
	// fora do Windows e sem completar: como antes
	if got := buildSpecsWith(kinds(nil), nil, nil, func() *specFallback { return &specFallback{} }); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// Um ssh digitado no shell não tira o terminal da receita.
func TestTypedSSHKeepsTheShellInTheRecipe(t *testing.T) {
	list := enrichList([]byte(`{"ev":"list","panes":[{"pane_id":4,"title":"root@db-prod: ~","cwd":"file://db-prod/root"}]}`),
		map[int][]string{4: {"wsl.exe", "-d", "Debian"}}, nil)
	var ev struct {
		Panes []struct {
			Kind string `json:"kind"`
		} `json:"panes"`
	}
	if json.Unmarshal(list, &ev) != nil || ev.Panes[0].Kind != "ssh" {
		t.Fatalf("%s", list)
	}
	specs := buildSpecs(list, nil, nil)
	if len(specs) != 1 || specs[0].Kind != "wsl" || specs[0].Distro != "Debian" || specs[0].Cwd != "" {
		t.Fatalf("%+v", specs)
	}
}

func TestResaveBuildsTheLastListAgain(t *testing.T) {
	saved, host := 0, "1@1"
	c := newRestoreCoordinator(coordDeps{
		hostID:     func() string { return host },
		buildSpecs: func([]byte) []paneSpec { return []paneSpec{{PaneID: 1, Kind: "cmd", ShellID: "cmd", Order: saved}} },
		saveSpecs:  func(specsFile) error { saved++; return nil },
	})
	c.saveDelay, c.minRewrite = 0, 0
	c.d.now = time.Now
	c.resave()
	if saved != 0 {
		t.Fatal("sem lista agendada não grava")
	}
	c.scheduleSave([]byte(`{"panes":[{"pane_id":1}]}`), host, 1)
	c.resave()
	if saved != 2 {
		t.Fatalf("gravações: %d", saved)
	}
	host = "2@2"
	c.resave()
	if saved != 2 {
		t.Fatal("lista de outro host não vale")
	}
}
