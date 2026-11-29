package main

import (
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

func TestTooManyProcsWarnsOncePerHour(t *testing.T) {
	w := &procCountWatch{}
	now := time.Unix(1_000_000, 0)
	few := make([]apNode, 100)
	if _, _, ok := w.check(few, now); ok {
		t.Fatal("100 processos não avisa")
	}
	many := make([]apNode, 300)
	for i := 0; i < 110; i++ {
		many[i].Name = "conhost"
	}
	if _, text, ok := w.check(many, now); !ok || text == "" {
		t.Fatal("110 consoles devia avisar")
	}
	if _, _, ok := w.check(many, now.Add(30*time.Minute)); ok {
		t.Fatal("no máximo uma vez por hora")
	}
	if _, _, ok := w.check(many, now.Add(61*time.Minute)); !ok {
		t.Fatal("depois de 1 h avisa de novo")
	}
}
