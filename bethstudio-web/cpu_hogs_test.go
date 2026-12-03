package main

import (
	"strings"
	"testing"
	"time"
)

func chMon() *cpuHogMonitor {
	return &cpuHogMonitor{track: map[apKey]*chTrack{}, holds: map[apKey]time.Time{}, items: map[apKey]CPUHog{}}
}

// feed simula leituras a cada 15 s de um processo gastando `cores` núcleos.
func chFeed(m *cpuHogMonitor, t0 time.Time, from, to time.Duration, cores float64, cpu *float64, cfg CPUHogSettings) (fresh []CPUHog) {
	for d := from; d <= to; d += 15 * time.Second {
		if d > from {
			*cpu += cores * 15
		}
		n := apNode{PID: 1234, Name: "wsl", Start: 100, CPUSec: *cpu}
		fresh = append(fresh, m.update("windows", "", []apNode{n}, t0.Add(d), cfg, func(apNode) (int, bool) { return 3, true })...)
	}
	return fresh
}

func TestCPUHogAlertsAfterMinutes(t *testing.T) {
	m := chMon()
	cfg := CPUHogSettings{}.normalized() // 1 núcleo, 10 min
	t0 := time.Unix(1_000_000, 0)
	cpu := 0.0
	if f := chFeed(m, t0, 0, 8*time.Minute, 2, &cpu, cfg); len(f) != 0 {
		t.Fatalf("avisou cedo demais: %+v", f)
	}
	f := chFeed(m, t0, 8*time.Minute+15*time.Second, 13*time.Minute, 2, &cpu, cfg)
	if len(f) != 1 {
		t.Fatalf("devia avisar uma vez, avisou %d", len(f))
	}
	if f[0].Pane == nil || *f[0].Pane != 3 || f[0].CPU < 1.5 {
		t.Fatalf("item errado: %+v", f[0])
	}
	if len(m.list()) != 1 {
		t.Fatal("o item devia ficar na lista")
	}
	// segue alto: não avisa de novo
	if f := chFeed(m, t0, 13*time.Minute+15*time.Second, 20*time.Minute, 2, &cpu, cfg); len(f) != 0 {
		t.Fatalf("avisou de novo: %d", len(f))
	}
	// cai: some da lista
	chFeed(m, t0, 20*time.Minute+15*time.Second, 25*time.Minute, 0, &cpu, cfg)
	if len(m.list()) != 0 {
		t.Fatal("devia sair da lista quando a CPU cai")
	}
}

func TestCPUHogShortBurstIsQuiet(t *testing.T) {
	m := chMon()
	cfg := CPUHogSettings{}.normalized()
	t0 := time.Unix(1_000_000, 0)
	cpu := 0.0
	chFeed(m, t0, 0, 5*time.Minute, 3, &cpu, cfg)
	chFeed(m, t0, 5*time.Minute+15*time.Second, 8*time.Minute, 0, &cpu, cfg)
	if f := chFeed(m, t0, 8*time.Minute+15*time.Second, 15*time.Minute, 3, &cpu, cfg); len(f) != 0 {
		t.Fatal("rajadas separadas não somam")
	}
}

func TestCPUHogIgnoreAndSnooze(t *testing.T) {
	m := chMon()
	cfg := CPUHogSettings{}.normalized()
	t0 := time.Unix(1_000_000, 0)
	cpu := 0.0
	f := chFeed(m, t0, 0, 11*time.Minute, 2, &cpu, cfg)
	if len(f) != 1 {
		t.Fatalf("esperava 1 aviso, veio %d", len(f))
	}
	m.hold(f[0].ID, time.Hour, t0.Add(11*time.Minute))
	if f := chFeed(m, t0, 11*time.Minute+15*time.Second, 60*time.Minute, 2, &cpu, cfg); len(f) != 0 || len(m.list()) != 0 {
		t.Fatal("lembrar em 1 h: não devia avisar antes")
	}
	if f := chFeed(m, t0, 60*time.Minute+15*time.Second, 75*time.Minute, 2, &cpu, cfg); len(f) != 1 {
		t.Fatal("depois de 1 h devia avisar de novo")
	}
	m.hold(m.list()[0].ID, 0, t0.Add(75*time.Minute))
	if f := chFeed(m, t0, 75*time.Minute+15*time.Second, 200*time.Minute, 2, &cpu, cfg); len(f) != 0 {
		t.Fatal("ignorado não avisa mais")
	}
}

func TestCPUHogSkipsSystemAndOff(t *testing.T) {
	if !chSkip(apNode{PID: 4, Name: "system"}) || !chSkip(apNode{PID: 900, Name: "vmmem"}) || chSkip(apNode{PID: 900, Name: "wsl"}) {
		t.Fatal("chSkip errado")
	}
	c := CPUHogSettings{Cores: 0, Minutes: 0}.normalized()
	if c.Cores != 1 || c.Minutes != 10 {
		t.Fatalf("padrão errado: %+v", c)
	}
}

func TestCPUHogAlertText(t *testing.T) {
	p := 3
	title, text := chAlertText([]CPUHog{{Name: "wsl", PID: 1217988, CPU: 2, Pane: &p, Title: "M2989-AJUSTES"}}, 10)
	if title == "" || text != "wsl (PID 1217988) no terminal M2989-AJUSTES usa 2,0 núcleos há mais de 10 min. Abra o Beth Studio para ver." {
		t.Fatalf("texto: %q", text)
	}
}

func TestTooManyProcsWarnsEvery4hOrWhenItGrows(t *testing.T) {
	w := &procCountWatch{}
	now := time.Unix(1_000_000, 0)
	few := make([]apNode, 100)
	if _, _, ok := w.check(few, now, nil, nil); ok {
		t.Fatal("100 processos não avisa")
	}
	many := make([]apNode, 300)
	for i := 0; i < 110; i++ {
		many[i] = apNode{PID: 1000 + i, PPID: 1, Name: "conhost", Start: 10}
	}
	if title, text, ok := w.check(many, now, nil, nil); !ok || text == "" || title != "Processos demais abertos" {
		t.Fatalf("110 consoles devia avisar (atenção): %q", title)
	}
	if _, _, ok := w.check(many, now.Add(61*time.Minute), nil, nil); ok {
		t.Fatal("atenção: não repete em 1 h")
	}
	more := append(append([]apNode{}, many...), make([]apNode, 50)...)
	if _, _, ok := w.check(more, now.Add(62*time.Minute), nil, nil); !ok {
		t.Fatal("subiu 50: avisa antes das 4 h")
	}
	if _, _, ok := w.check(more, now.Add(62*time.Minute+4*time.Hour), nil, nil); !ok {
		t.Fatal("depois de 4 h avisa de novo")
	}
}

func TestTooManyProcsUrgentAt650(t *testing.T) {
	w := &procCountWatch{}
	now := time.Unix(1_000_000, 0)
	if _, _, ok := w.check(make([]apNode, 600), now, nil, nil); !ok {
		t.Fatal("600: atenção")
	}
	title, text, ok := w.check(make([]apNode, 660), now.Add(time.Minute), nil, nil)
	if !ok || title != "Risco de travar: processos demais" || !strings.Contains(text, "676") {
		t.Fatalf("660 logo depois do aviso de atenção devia dar o urgente: %v %q %q", ok, title, text)
	}
	if _, _, ok := w.check(make([]apNode, 660), now.Add(20*time.Minute), nil, nil); ok {
		t.Fatal("urgente: no máximo a cada 30 min")
	}
	if _, _, ok := w.check(make([]apNode, 660), now.Add(32*time.Minute), nil, nil); !ok {
		t.Fatal("urgente: de novo depois de 30 min")
	}
}

// Um agente que abre programas para testar e não fecha: aviso com o terminal dele.
func TestTooManyProcsNamesTheAgent(t *testing.T) {
	nodes := []apNode{
		{PID: 4, Name: "system", Start: 1},
		{PID: 100, PPID: 4, Name: "bethstudio-host", Start: 5},
		{PID: 110, PPID: 100, Name: "pwsh", Start: 6},
		{PID: 120, PPID: 110, Name: "claude", Start: 7, HasPane: true, Pane: 9},
		{PID: 130, PPID: 120, Name: "bash", Start: 8},
	}
	for i := 0; i < 45; i++ {
		nodes = append(nodes, apNode{PID: 1000 + i, PPID: 130, Name: "conhost", Start: 9})
	}
	nodes = append(nodes, apNode{PID: 2000, PPID: 77, Name: "tail", Start: 9, Cmd: `C:\Program Files\Git\usr\bin\tail.exe -F x`}) // sobra de agente
	nodes = append(nodes, apNode{PID: 2001, PPID: 78, Name: "chrome", Start: 9, Cmd: `C:\chrome.exe`})                            // órfão comum
	owners := procOwners(nodes, map[int]string{9: "CARDEA"}, nil)
	if owners[0].Label != "agente claude no terminal CARDEA" || owners[0].Procs != 47 || owners[0].Consoles != 45 {
		t.Fatalf("dono: %+v", owners[0])
	}
	found := false
	for _, o := range owners {
		if o.Key == "orphan" && o.Procs == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("órfão: %+v", owners)
	}
	w := &procCountWatch{}
	title, text, ok := w.check(nodes, time.Unix(1_000_000, 0), map[int]string{9: "CARDEA"}, nil)
	if !ok || title != "Processos demais num terminal" || !strings.Contains(text, "CARDEA") {
		t.Fatalf("aviso: %v %q %q", ok, title, text)
	}
}

// Terminal WSL: o agente roda no Linux; no Windows os processos ficam sob o
// wsl.exe do terminal, e o aviso diz qual terminal.
func TestProcOwnersGroupsByTerminal(t *testing.T) {
	nodes := []apNode{
		{PID: 100, PPID: 4, Name: "bethstudio-host", Start: 5},
		{PID: 200, PPID: 100, Name: "wsl", Start: 6},
		{PID: 201, PPID: 200, Name: "wsl", Start: 7},
		{PID: 202, PPID: 201, Name: "conhost", Start: 8},
		{PID: 300, PPID: 100, Name: "pwsh", Start: 6},
	}
	paneOf := func(n apNode) (int, bool) {
		switch n.PID {
		case 200:
			return 3, true
		case 300:
			return 4, true
		}
		return 0, false
	}
	owners := procOwners(nodes, map[int]string{3: "MOBI-LINUX"}, paneOf)
	if owners[0].Label != "terminal MOBI-LINUX" || owners[0].Procs != 3 || owners[0].Consoles != 1 {
		t.Fatalf("%+v", owners)
	}
}

func TestLowMemoryNamesTopUsers(t *testing.T) {
	w := &memWatch{}
	procs := map[int]*procInfo{
		1: {PID: 1, Name: "vmmem", Private: 28 << 30},
		2: {PID: 2, Name: "node.exe", Private: 1 << 30},
		3: {PID: 3, Name: "node.exe", Private: 1 << 30},
		4: {PID: 4, Name: "simplewall.exe", Private: 2 << 30},
	}
	now := time.Unix(1_000_000, 0)
	if _, _, ok := w.check(50<<30, 80<<30, procs, now); ok {
		t.Fatal("62% não avisa")
	}
	title, text, ok := w.check(70<<30, 80<<30, procs, now)
	if !ok || title == "" || !strings.Contains(text, "vmmem 28.0 GB") || !strings.Contains(text, "node.exe (2) 2.0 GB") {
		t.Fatalf("aviso: %q", text)
	}
	if _, _, ok := w.check(70<<30, 80<<30, procs, now.Add(10*time.Minute)); ok {
		t.Fatal("no máximo a cada 30 min")
	}
}
