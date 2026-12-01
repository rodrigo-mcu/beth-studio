//go:build windows

package main

import (
	"slices"
	"testing"
	"time"
)

// O PID do Studio que iniciou o host foi reaproveitado por um programa de um
// terminal: a árvore tem de terminar e não pode incluir o que não é do host.
func TestHostTreeComPIDDoPaiReciclado(t *testing.T) {
	procs := []*procInfo{
		{PID: 4, PPID: 8, Created: 100, Name: "bethstudio-host.exe"},
		{PID: 10, PPID: 4, Created: 200, Name: "pwsh.exe"},
		{PID: 12, PPID: 10, Created: 300, Name: "bash.exe"},
		{PID: 8, PPID: 12, Created: 400, Name: "node.exe"},
		{PID: 20, PPID: 4, Created: 90, Name: "explorer.exe"},
		{PID: 30, PPID: 1, Created: 50, Name: "chrome.exe"},
	}
	done := make(chan []uint32, 1)
	go func() {
		tree, err := hostTreeOf(4, procs)
		if err != nil {
			t.Error(err)
		}
		var got []uint32
		for _, p := range tree {
			got = append(got, p.PID)
		}
		done <- got
	}()
	select {
	case got := <-done:
		slices.Sort(got)
		if !slices.Equal(got, []uint32{4, 8, 10, 12}) {
			t.Fatalf("árvore: %v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a árvore não terminou")
	}
	if _, err := hostTreeOf(30, procs); err == nil {
		t.Fatal("aceitou um processo que não é o host")
	}
}

// O host, os consoles e os programas do Beth Studio nunca entram no teto; os
// shells e os netos entram, mesmo com o PID do pai do host reciclado.
func TestLimitTargets(t *testing.T) {
	procs := []*procInfo{
		{PID: 4, PPID: 8, Created: 100, Name: "bethstudio-host.exe"},
		{PID: 9, PPID: 4, Created: 150, Name: "OpenConsole.exe"},
		{PID: 10, PPID: 4, Created: 200, Name: "pwsh.exe"},
		{PID: 11, PPID: 4, Created: 210, Name: "conhost.exe"},
		{PID: 12, PPID: 10, Created: 300, Name: "bash.exe"},
		{PID: 13, PPID: 12, Created: 310, Name: "CONHOST.EXE"},
		{PID: 8, PPID: 12, Created: 400, Name: "node.exe"}, // era o pai do host
		{PID: 14, PPID: 4, Created: 410, Name: "bethstudio-tool.exe"},
		{PID: 15, PPID: 14, Created: 420, Name: "ssh.exe"},
		{PID: 16, PPID: 10, Created: 430, Name: "BethStudio-Web.exe"},
		{PID: 17, PPID: 16, Created: 440, Name: "msedgewebview2.exe"},
		{PID: 18, PPID: 17, Created: 450, Name: "msedgewebview2.exe"},
		{PID: 19, PPID: 9, Created: 460, Name: "wsl.exe"},
		{PID: 20, PPID: 13, Created: 470, Name: "bethstudio.exe"},
		{PID: 30, PPID: 1, Created: 50, Name: "chrome.exe"},
	}
	tree, err := hostTreeOf(4, procs)
	if err != nil {
		t.Fatal(err)
	}
	var got []uint32
	for _, p := range limitTargets(tree) {
		got = append(got, p.PID)
	}
	slices.Sort(got)
	if !slices.Equal(got, []uint32{8, 10, 12, 15, 19}) {
		t.Fatalf("no teto: %v", got)
	}
}
