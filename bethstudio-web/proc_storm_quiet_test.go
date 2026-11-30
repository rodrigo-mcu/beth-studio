package main

import (
	"testing"
	"time"
)

func TestStormQuietDuringAndAfterRestore(t *testing.T) {
	q := &stormQuietGate{}
	now := time.Date(2026, 11, 30, 13, 16, 0, 0, time.Local)
	if q.quiet(now) {
		t.Fatal("quieto sem restauração")
	}
	q.begin()
	if !q.quiet(now.Add(10 * time.Minute)) {
		t.Fatal("restauração em andamento é sempre quieta")
	}
	q.end(now.Add(time.Minute))
	if !q.quiet(now.Add(time.Minute + 2*time.Minute)) {
		t.Fatal("até 3 min depois do fim ainda é quieto")
	}
	if q.quiet(now.Add(time.Minute + stormQuietGrace + time.Second)) {
		t.Fatal("depois da folga volta a avisar")
	}
	q.touch(now.Add(10 * time.Minute)) // sessão retomada estende
	if !q.quiet(now.Add(12 * time.Minute)) {
		t.Fatal("retomada estende a folga")
	}
}

func TestQuietFilterKeepsOnlyTempTestStorms(t *testing.T) {
	gs := []stormGroup{{Name: "claude", Owner: "terminal"}, {Name: "sessionleader", Side: "wsl"}, {Name: "x.test", Test: true}}
	if got := quietFilter(gs, true); len(got) != 1 || got[0].Name != "x.test" {
		t.Fatalf("quieto: %+v", got)
	}
	if got := quietFilter(gs, false); len(got) != 3 {
		t.Fatalf("fora da folga: %+v", got)
	}
}

func TestFindStormsRestoreScenarioIsSilentWhileQuiet(t *testing.T) {
	now := time.Now()
	var nodes []apNode
	for i := 0; i < 25; i++ {
		nodes = append(nodes, apNode{PID: 1000 + i, Name: "claude", Start: now.Unix() - 5, Cmd: "claude --resume x"})
	}
	gs := findStorms("wsl", "Debian", nodes, func(apNode) (string, *int) { return "terminal", nil }, now)
	if len(gs) != 1 {
		t.Fatalf("sem a folga a enxurrada existe: %+v", gs)
	}
	if got := quietFilter(gs, true); len(got) != 0 {
		t.Fatalf("durante a restauração não alerta nem freia: %+v", got)
	}
}
