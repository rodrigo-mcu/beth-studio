package main

import (
	"strings"
	"testing"
	"time"
)

func TestMemLeakGrowthAndBig(t *testing.T) {
	m := &memLeakMonitor{series: map[apKey][]memSample{}, items: map[apKey]CPUHog{}, alerted: map[apKey]bool{}}
	t0 := time.Unix(1_000_000, 0)
	own := func(n apNode) (string, *int) {
		if n.Name == "node" {
			return "agente claude no terminal CARDEA", nil
		}
		return "", nil
	}
	mem := map[int]uint64{10: 1 << 30, 20: 500 << 20, 30: 9 << 30}
	nodes := []apNode{{PID: 10, Name: "node", Start: 1}, {PID: 20, Name: "chrome", Start: 1}, {PID: 30, Name: "vmmem", Start: 1}}
	by := func(n apNode) uint64 { return mem[n.PID] }
	var fresh []CPUHog
	for i := 0; i <= 40; i++ { // 10 min, a cada 15 s
		mem[10] += 64 << 20 // cresce ~2,5 GB em 10 min
		fresh = append(fresh, m.update("windows", "", nodes, by, own, t0.Add(time.Duration(i)*15*time.Second))...)
	}
	if len(fresh) != 1 || fresh[0].Name != "node" || fresh[0].Kind != "mem" || fresh[0].Growth < 2<<30 {
		t.Fatalf("devia achar a fuga do node (e não o vmmem): %+v", fresh)
	}
	if !strings.Contains(memLeakText(fresh[0]), "CARDEA") {
		t.Fatalf("texto: %s", memLeakText(fresh[0]))
	}
	// processo enorme parado (> 8 GB) também conta
	mem[20] = 9 << 30
	f := m.update("windows", "", nodes, by, own, t0.Add(11*time.Minute))
	if len(f) != 1 || f[0].Name != "chrome" {
		t.Fatalf("acima de 8 GB: %+v", f)
	}
	// freio: só quem tem dono (terminal/agente)
	it, ok := brakeCandidate(m.list(), "windows")
	if !ok || it.Name != "node" {
		t.Fatalf("o freio deve escolher o node do agente, não o chrome sem dono: %+v", it)
	}
}

func TestBrakeNeverStudio(t *testing.T) {
	items := []CPUHog{{Side: "windows", Name: "bethstudio-web.exe", Owner: "terminal X", Growth: 9 << 30}}
	if _, ok := brakeCandidate(items, "windows"); ok {
		t.Fatal("o freio nunca encerra o Studio")
	}
}
