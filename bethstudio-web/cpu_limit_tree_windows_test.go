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
		got, err := hostTreeOf(4, procs)
		if err != nil {
			t.Error(err)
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
