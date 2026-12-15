package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const clipCmd = `powershell.exe -STA -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File \\wsl.localhost\Debian\mnt\kingston\mcu\repo\agents-skills\scripts\wsl-clip-image.ps1 -Dir C:\Users\Rodrigo\AppData\Local\Temp\wsl-clip`

// O caso de 15/12/2026: 85 powershell.exe órfãos (pai wslhost já morto),
// abertos um por queda do WSL ao longo de dias, ~70 MB cada.
func orphanFixture(now time.Time) []apNode {
	t := now.Unix()
	nodes := []apNode{
		{PID: 4, PPID: 0, Name: "system", Start: t - 900000},
		{PID: 700, PPID: 4, Name: "services", Cmd: `C:\Windows\system32\services.exe`, Start: t - 900000},
		{PID: 900, PPID: 700, Name: "svchost", Cmd: `C:\Windows\system32\svchost.exe -k netsvcs`, Start: t - 900000},
		// wslhost vivo com o powershell atual (pai vivo: não é órfão)
		{PID: 5000, PPID: 900, Name: "wslhost", Cmd: `wslhost.exe`, Start: t - 3600},
		{PID: 5001, PPID: 5000, Name: "powershell", Cmd: clipCmd, Start: t - 3590, Mem: 80 << 20},
	}
	for i := 0; i < 85; i++ {
		// pais (wslhost) mortos: PPIDs que não existem mais, abertos ao longo de 5 dias
		nodes = append(nodes, apNode{PID: 10000 + i, PPID: 60000 + i, Name: "powershell", Cmd: clipCmd,
			Start: t - int64(i)*5000 - 100, Mem: 72 << 20})
	}
	// PID do pai reciclado por um processo mais novo: ainda é órfão
	nodes = append(nodes, apNode{PID: 61000, PPID: 0, Name: "notepad", Cmd: "notepad.exe", Start: t - 60},
		apNode{PID: 20000, PPID: 61000, Name: "powershell", Cmd: clipCmd, Start: t - 7200, Mem: 72 << 20})
	// 4 órfãos de outro comando: abaixo do limite
	for i := 0; i < 4; i++ {
		nodes = append(nodes, apNode{PID: 30000 + i, PPID: 70000 + i, Name: "node", Cmd: "node server.js", Start: t - 600, Mem: 50 << 20})
	}
	// órfãos que nunca entram: Studio, sistema, sem linha de comando, recém-nascidos
	for i := 0; i < 6; i++ {
		nodes = append(nodes,
			apNode{PID: 40000 + i, PPID: 80000 + i, Name: "bethstudio-tool", Cmd: "bethstudio-tool.exe ponte-mcp", Start: t - 600},
			apNode{PID: 41000 + i, PPID: 81000 + i, Name: "csrss", Cmd: "csrss.exe", Start: t - 600},
			apNode{PID: 42000 + i, PPID: 82000 + i, Name: "secret", Cmd: "", Start: t - 600},
			apNode{PID: 43000 + i, PPID: 83000 + i, Name: "fresh", Cmd: "fresh.exe", Start: t - 5},
		)
	}
	return nodes
}

func TestFindOrphanPilesClipPowershell(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	gs := findOrphanPiles(orphanFixture(now), now)
	if len(gs) != 1 {
		t.Fatalf("grupos = %d, quero 1: %+v", len(gs), gs)
	}
	g := gs[0]
	if g.Name != "powershell" || g.Count != 86 {
		t.Fatalf("grupo = %s ×%d, quero powershell ×86 (85 + o do PID reciclado; o de pai vivo fica fora)", g.Name, g.Count)
	}
	for _, pid := range g.PIDs {
		if pid == 5001 {
			t.Fatal("o powershell com pai vivo entrou como órfão")
		}
	}
	if want := uint64(86 * 72 << 20); g.Mem != want {
		t.Fatalf("memória = %d, quero %d", g.Mem, want)
	}
	if g.Short != "powershell wsl-clip-image.ps1" {
		t.Fatalf("resumo = %q", g.Short)
	}
	txt := orphanText(g)
	if txt != "86 cópias órfãs de powershell wsl-clip-image.ps1 (quem abriu já saiu), 6,0 GB" {
		t.Fatalf("texto = %q", txt)
	}
}

// Independente da janela de 2 min do aviso de "muitas cópias": a enxurrada
// não vê estes órfãos, o detector de órfãos vê.
func TestOrphansSlowPileMissedByStorm(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes := orphanFixture(now)
	if gs := findStorms("windows", "", nodes, nil, now); len(gs) != 0 {
		t.Fatalf("a enxurrada passou a ver os órfãos lentos (%d grupos); o teste deixou de mostrar a lacuna", len(gs))
	}
	if gs := findOrphanPiles(nodes, now); len(gs) != 1 {
		t.Fatalf("órfãos = %d grupos", len(gs))
	}
}

func TestOrphanMonitorAlertsOnceAndOnGrowth(t *testing.T) {
	m := newOrphanMonitor()
	now := time.Unix(1_800_000_000, 0)
	g := orphanGroup{Key: orphanCmdKey("powershell", clipCmd), Name: "powershell", Short: "powershell wsl-clip-image.ps1", Count: 20, Mem: 1 << 30}
	if f := m.set([]orphanGroup{g}, now); len(f) != 1 {
		t.Fatalf("primeira vez: %d avisos", len(f))
	}
	if f := m.set([]orphanGroup{g}, now.Add(15*time.Second)); len(f) != 0 {
		t.Fatal("avisou de novo sem mudar nada")
	}
	g.Count = 30
	if f := m.set([]orphanGroup{g}, now.Add(time.Minute)); len(f) != 1 {
		t.Fatal("cresceu 10 e não avisou")
	}
	items := m.list()
	if len(items) != 1 || items[0].Kind != "orphans" || items[0].Count != 30 || items[0].Label != "powershell wsl-clip-image.ps1" || !strings.HasPrefix(items[0].ID, "orphans|windows|") {
		t.Fatalf("item = %+v", items)
	}
	m.hold(items[0].ID, now.Add(time.Hour))
	if f := m.set([]orphanGroup{g}, now.Add(2*time.Minute)); len(f) != 0 || len(m.list()) != 0 {
		t.Fatal("Lembrar em 1 h não tirou da lista")
	}
}

func TestKillOrphansOnlyThatGroup(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	gs := findOrphanPiles(orphanFixture(now), now)
	var killed []int
	n, err := killOrphans(gs[0], func(it CPUHog) error {
		if it.Name != "powershell" || it.Started == 0 {
			t.Fatalf("encerrando %+v", it)
		}
		if it.PID == 10003 {
			return errors.New("o processo já terminou")
		}
		killed = append(killed, it.PID)
		return nil
	})
	if err != nil || n != 85 || len(killed) != 85 {
		t.Fatalf("n=%d err=%v killed=%d", n, err, len(killed))
	}
	for _, pid := range killed {
		if pid == 5001 {
			t.Fatal("encerrou o powershell com pai vivo")
		}
	}
	if _, err := killOrphans(orphanGroup{Name: "bethstudio-host", PIDs: []int{1}, Starts: []int64{1}}, func(CPUHog) error {
		t.Fatal("tentou encerrar o host")
		return nil
	}); err == nil {
		t.Fatal("aceitou encerrar o bethstudio-host")
	}
	if _, err := killOrphans(orphanGroup{Name: "csrss", PIDs: []int{1}, Starts: []int64{1}}, func(CPUHog) error { return nil }); err == nil {
		t.Fatal("aceitou encerrar processo do sistema")
	}
}

func TestOrphanShort(t *testing.T) {
	cases := map[[2]string]string{
		{"powershell", clipCmd}: "powershell wsl-clip-image.ps1",
		{"node", `"C:\Program Files\nodejs\node.exe" C:\x\server.js --port 3`}: "node server.js",
		{"wsl", `C:\Windows\system32\wsl.exe -d Debian --cd /mnt/kingston`}:    "wsl -d Debian --cd /mnt/kingston",
		{"conhost", ""}: "conhost",
	}
	for in, want := range cases {
		if got := orphanShort(in[0], in[1]); got != want {
			t.Errorf("orphanShort(%q) = %q, quero %q", in[1], got, want)
		}
	}
	long := orphanShort("x", "x.exe "+strings.Repeat("a ", 60))
	if r := []rune(long); len(r) != orphanCmdMax || !strings.HasSuffix(long, "…") {
		t.Errorf("resumo longo = %q", long)
	}
}

// O aviso do total de processos diz o que acumula por nome + comando.
func TestProcCountNamesWhatPilesUp(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes := orphanFixture(now)
	for i := 0; len(nodes) < procsWarn+10; i++ {
		nodes = append(nodes, apNode{PID: 100000 + i, PPID: 900, Name: "app" + string(rune('a'+i%26)), Cmd: "app.exe " + strings.Repeat("x", i%7), Start: now.Unix() - 100})
	}
	w := &procCountWatch{}
	_, text, ok := w.check(nodes, now, nil, nil)
	if !ok {
		t.Fatal("não avisou")
	}
	if !strings.Contains(text, "Quem mais acumula: powershell wsl-clip-image.ps1 ×87 (") || !strings.Contains(text, "86 órfãos") {
		t.Fatalf("texto sem o que acumula: %q", text)
	}
}
