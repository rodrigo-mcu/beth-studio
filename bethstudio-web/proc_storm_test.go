package main

import (
	"strings"
	"testing"
	"time"
)

// stormTree: claude (agente) -> bash -> n cópias de name, abertas a partir de start.
func stormTree(name, cmd string, n int, start int64) []apNode {
	nodes := []apNode{
		{PID: 100, PPID: 1, Name: "claude", Start: start - 3600, Pane: 7, HasPane: true},
		{PID: 101, PPID: 100, Name: "bash", Start: start - 3000},
	}
	for i := 0; i < n; i++ {
		nodes = append(nodes, apNode{PID: 1000 + i, PPID: 101, Name: name, Cmd: cmd, Start: start + int64(i)})
	}
	return nodes
}

func TestFindStormsManyNewCopies(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes := stormTree("chatagentes", `C:\cardea\chatagentes.exe debug`, 20, now.Unix()-60)
	gs := findStorms("windows", "", nodes, memOwner(nodes, nil, map[int]string{7: "Cardea"}), now)
	if len(gs) != 1 {
		t.Fatalf("esperava 1 enxurrada, veio %d", len(gs))
	}
	g := gs[0]
	if g.Name != "chatagentes" || g.Total != 20 || g.New != 20 || len(g.PIDs) != 20 || len(g.Starts) != 20 {
		t.Fatalf("grupo errado: %+v", g)
	}
	if !strings.Contains(g.Owner, "agente claude") || g.Pane == nil || *g.Pane != 7 {
		t.Fatalf("dono errado: %q %v", g.Owner, g.Pane)
	}
	if !stormCanBrake(g) {
		t.Fatal("cópias de agente devem poder ser freadas")
	}
	if txt := stormText(g); !strings.Contains(txt, "20 cópias de chatagentes") || !strings.Contains(txt, "Cardea") {
		t.Fatalf("texto: %q", txt)
	}
}

func TestFindStormsNormalTreeAndBelowLimit(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	start := now.Unix() - 30
	nodes := []apNode{
		{PID: 100, PPID: 1, Name: "claude", Start: start},
		{PID: 101, PPID: 100, Name: "node", Start: start},
		{PID: 102, PPID: 100, Name: "git", Start: start},
		{PID: 103, PPID: 100, Name: "go", Start: start},
	}
	nodes = append(nodes, stormTree("rustc", "", 19, start)[2:]...) // 19: abaixo do limite
	if gs := findStorms("windows", "", nodes, nil, now); len(gs) != 0 {
		t.Fatalf("árvore normal virou enxurrada: %+v", gs)
	}
}

func TestFindStormsTestBinaryLowerThreshold(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes := stormTree("chatagentes.test", "", 10, now.Unix()-10)
	gs := findStorms("windows", "", nodes, nil, now)
	if len(gs) != 1 || !gs[0].Test {
		t.Fatalf("teste de Go com 10 cópias deveria ser enxurrada: %+v", gs)
	}
	// programa da pasta temporária (WSL: /tmp/go-build...)
	tmp := stormTree("worker", "/tmp/go-build123/b001/worker -x", 10, now.Unix()-10)
	if gs := findStorms("wsl", "Ubuntu", tmp, nil, now); len(gs) != 1 || !gs[0].Test {
		t.Fatalf("programa de /tmp com 10 cópias deveria ser enxurrada: %+v", gs)
	}
	// o mesmo número de um programa comum não é
	plain := stormTree("worker", `C:\tools\worker.exe`, 10, now.Unix()-10)
	if gs := findStorms("windows", "", plain, nil, now); len(gs) != 0 {
		t.Fatalf("10 cópias de programa comum não é enxurrada: %+v", gs)
	}
}

func TestFindStormsSkipNames(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var nodes []apNode
	for _, name := range []string{"conhost", "msedgewebview2", "bash", "svchost", "bethstudio-tool", "(udev-worker)"} {
		for i := 0; i < 60; i++ {
			nodes = append(nodes, apNode{PID: 5000 + len(nodes), PPID: 1, Name: name, Start: now.Unix() - 5})
		}
	}
	if gs := findStorms("windows", "", nodes, nil, now); len(gs) != 0 {
		t.Fatalf("nomes de stormSkip não contam: %+v", gs)
	}
}

func TestFindStormsOldCopiesNotNew(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	old := now.Unix() - int64((stormWindow+time.Minute)/time.Second)
	nodes := stormTree("worker", "", 40, old) // 40 antigas
	nodes = append(nodes, stormTree("worker", "", 5, now.Unix()-10)[2:]...)
	for i := range nodes[42:] {
		nodes[42+i].PID = 9000 + i
	}
	gs := findStorms("windows", "", nodes, nil, now)
	if len(gs) != 0 {
		t.Fatalf("cópias antigas não contam como novas: %+v", gs)
	}
}

func TestStormCanBrake(t *testing.T) {
	cases := []struct {
		g    stormGroup
		want bool
	}{
		{stormGroup{Name: "chatagentes", Owner: "agente claude"}, true},
		{stormGroup{Name: "chatagentes.test", Test: true}, true},
		{stormGroup{Name: "worker"}, false}, // programa da pessoa fora dos terminais
		{stormGroup{Name: "bethstudio-tool", Owner: "agente claude", Test: true}, false},
		{stormGroup{Name: "bethstudio-host", Owner: "terminal 3"}, false},
	}
	for _, c := range cases {
		if got := stormCanBrake(c.g); got != c.want {
			t.Errorf("stormCanBrake(%+v) = %v, esperava %v", c.g, got, c.want)
		}
	}
	if _, err := killStorm(stormGroup{Name: "bethstudio-web", Side: "windows", PIDs: []int{1234}, Starts: []int64{1}}); err == nil {
		t.Fatal("killStorm nunca encerra o Beth Studio")
	}
}

func TestStormMonitorSetHoldAndMerge(t *testing.T) {
	m := newStormMonitor()
	now := time.Unix(1_800_000_000, 0)
	g := stormGroup{Name: "worker", Side: "windows", Total: 30, New: 25, PIDs: []int{1}, Starts: []int64{1}, Owner: "agente claude"}
	fresh := m.set("windows", "", []stormGroup{g}, now)
	if len(fresh) != 1 {
		t.Fatalf("primeira vez deve avisar: %d", len(fresh))
	}
	if fresh = m.set("windows", "", []stormGroup{g}, now.Add(15*time.Second)); len(fresh) != 0 {
		t.Fatal("não avisa de novo a cada leitura")
	}
	items := m.list()
	if len(items) != 1 || items[0].Kind != "storm" || items[0].Count != 30 || items[0].New != 25 || items[0].ID != "storm|windows||worker" {
		t.Fatalf("item errado: %+v", items)
	}
	merged := alertHogs(items, []CPUHog{{ID: "mem|x", Kind: "mem"}}, []CPUHog{{ID: "cpu"}})
	if len(merged) != 3 || merged[0].Kind != "storm" || merged[1].Kind != "mem" || merged[2].ID != "cpu" {
		t.Fatalf("ordem da junção: %+v", merged)
	}
	// a distro que parou some; Windows fica
	m.set("wsl", "Ubuntu", []stormGroup{{Name: "x", Side: "wsl", Distro: "Ubuntu"}}, now)
	m.keepDistros(map[string]bool{})
	if len(m.list()) != 1 {
		t.Fatalf("keepDistros: %+v", m.list())
	}
	// Ignorar: fora da lista até a hora
	m.hold("storm|windows||worker", now.Add(time.Hour))
	m.set("windows", "", []stormGroup{g}, now.Add(time.Minute))
	if len(m.list()) != 0 {
		t.Fatal("ignorado não volta antes da hora")
	}
	m.set("windows", "", []stormGroup{g}, now.Add(2*time.Hour))
	if len(m.list()) != 1 {
		t.Fatal("depois da hora volta")
	}
}
