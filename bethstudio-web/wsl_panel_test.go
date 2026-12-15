package main

// Testes do painel do WSL: nenhum wsl.exe de verdade roda aqui (runner falso).

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

const probeOut = `UP 3725.40
MemTotal:       28672000 kB
MemAvailable:   20480000 kB
SwapTotal:       8388608 kB
SwapFree:        8000000 kB
MNT /mnt/wslg/distro ext4 /dev/sdb
MNT /mnt/wslg/doc overlay none
MNT /mnt/hdmcu01 autofs systemd-1
MNT /mnt/kingston autofs systemd-1
MNT /mnt/kingston ext4 /dev/sdc1
MNT /mnt/c 9p drvfs
MNT /mnt/raiz zfs raiz
ZFS 1
POOL raiz ONLINE
POOL hddev DEGRADED
LIM 1
LIMACTIVE active
LIMENABLED enabled
LIMCFG LIMITE_PYTHON_MB=6144
LIMCFG LIMITE_GERAL_MB=10240
KILL 2026-12-15 10:26:10 matando PID 1519 (python3, dono rodrigo) com 7009 MB > limite 6144 MB: python3 -c
END
`

func TestParseWSLProbe(t *testing.T) {
	var st wslDistroStatus
	if !parseWSLProbe(probeOut, &st) {
		t.Fatal("a saída estava completa")
	}
	if st.UptimeSec != 3725 || st.MemTotal != 28672000*1024 || st.MemAvail != 20480000*1024 || st.SwapTotal != 8388608*1024 || st.SwapFree != 8000000*1024 {
		t.Fatalf("memória/uptime: %+v", st)
	}
	if len(st.Mounts) != 1 || st.Mounts[0].Path != "/mnt/kingston" || st.Mounts[0].FS != "ext4" {
		t.Fatalf("só o disco de verdade (não autofs, wslg, 9p nem zfs): %+v", st.Mounts)
	}
	if !st.ZFS || len(st.Pools) != 2 || st.Pools[1].Health != "DEGRADED" {
		t.Fatalf("pools: %+v", st.Pools)
	}
	l := st.Limiter
	if l == nil || !l.Installed || l.Active != "active" || l.Enabled != "enabled" || l.PythonMB != 6144 || l.GeneralMB != 10240 || len(l.Kills) != 1 {
		t.Fatalf("limite-memoria: %+v", l)
	}
	var cut wslDistroStatus
	if parseWSLProbe("UP 1\nMemTotal: 10 kB\n", &cut) {
		t.Fatal("sem END a resposta veio cortada")
	}
}

type panelFakeWSL struct {
	mu      sync.Mutex
	calls   []string
	running []string
	probe   func(distro string) ([]byte, error)
	fail    map[string]error // por comando ("--shutdown", "--shutdown --force", "--terminate")
	block   chan struct{}    // segura o --shutdown/--terminate
	risk    string           // saída do wslRiskScript
}

func (f *panelFakeWSL) run(_ context.Context, _ time.Duration, name string, args ...string) ([]byte, error) {
	cmd := strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	running := append([]string(nil), f.running...)
	f.mu.Unlock()
	if name != "wsl.exe" {
		return nil, errors.New("só wsl.exe")
	}
	switch {
	case cmd == "-l --running -q":
		if len(running) == 0 {
			return []byte("Não há distribuições em execução.\r\n"), errors.New("exit status 1")
		}
		return []byte(strings.Join(running, "\r\n") + "\r\n"), nil
	case strings.HasPrefix(cmd, "--shutdown") || strings.HasPrefix(cmd, "--terminate"):
		if f.block != nil {
			<-f.block
		}
		if err := f.fail[cmd]; err != nil {
			return []byte("Wsl/Service/E_UNEXPECTED"), err
		}
		if strings.HasPrefix(cmd, "--shutdown") {
			f.mu.Lock()
			f.running = nil
			f.mu.Unlock()
		}
		return nil, nil
	case strings.Contains(cmd, "--exec sh -c t=/tmp/.bethstudio-risco"):
		return []byte(f.risk), nil
	case strings.Contains(cmd, "--exec sh -c echo UP"):
		d := args[1]
		if f.probe != nil {
			return f.probe(d)
		}
		return []byte(probeOut), nil
	}
	return nil, nil
}

func (f *panelFakeWSL) called(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

type panelHarness struct {
	f       *panelFakeWSL
	p       *wslPanel
	mu      sync.Mutex
	plans   []wslPlanMode
	cancels int
	ensured []string
	inits   []string
	logs    []string
	terms   []wslPanelTerm
	initCfg WSLInitCfg
}

func newPanelHarness() *panelHarness {
	h := &panelHarness{f: &panelFakeWSL{running: []string{"Debian"}, fail: map[string]error{}}}
	h.initCfg = WSLInitCfg{Enabled: true, Command: "init-wsl2 --normal", TimeoutSec: 300}
	h.terms = []wslPanelTerm{{Pane: 2, Distro: "Debian", Title: "claude"}, {Pane: 3, Distro: "Debian"}, {Pane: 5, Distro: "Ubuntu"}}
	h.p = newWSLPanel(wslPanelDeps{
		supported: true,
		run:       h.f.run,
		distros:   func() []string { return []string{"Debian", "Ubuntu"} },
		defDistro: func() string { return "Debian" },
		initCfg: func(d string) (WSLInitCfg, bool) {
			if d == "Debian" {
				return h.initCfg, true
			}
			return WSLInitCfg{}, false
		},
		ensure: func(_ context.Context, d string) error {
			h.mu.Lock()
			h.ensured = append(h.ensured, d)
			h.mu.Unlock()
			return nil
		},
		runInit: func(_ context.Context, d string, c WSLInitCfg) initOutcome {
			h.mu.Lock()
			h.inits = append(h.inits, d+":"+c.Command)
			h.mu.Unlock()
			return initOutcome{Ran: true}
		},
		terminals: func() []wslPanelTerm { return h.terms },
		plan: func(m wslPlanMode) bool {
			h.mu.Lock()
			h.plans = append(h.plans, m)
			h.mu.Unlock()
			return true
		},
		cancelPlan: func() { h.mu.Lock(); h.cancels++; h.mu.Unlock() },
		log:        func(m string) { h.mu.Lock(); h.logs = append(h.logs, m); h.mu.Unlock() },
		sleep:      func(time.Duration) {},
	})
	return h
}

func (h *panelHarness) status() wslPanelView {
	h.p.invalidate()
	return h.p.Status(context.Background())
}

func TestWSLPanelStates(t *testing.T) {
	h := newPanelHarness()
	v := h.status()
	if len(v.Distros) != 2 || v.WSLTerminals != 3 {
		t.Fatalf("%+v", v)
	}
	deb, ubu := v.Distros[0], v.Distros[1]
	if deb.State != "ligado" || !deb.Default || len(deb.Terminals) != 2 || deb.MemTotal == 0 || deb.InitCommand != "init-wsl2 --normal" || !deb.InitEnabled {
		t.Fatalf("Debian: %+v", deb)
	}
	if ubu.State != "desligado" || len(ubu.Terminals) != 1 {
		t.Fatalf("Ubuntu: %+v", ubu)
	}
	if h.f.called("-d Ubuntu") {
		t.Fatal("o painel nunca pode ligar uma distro parada só para ler o estado")
	}

	// listada como ligada, mas não responde: travado (2026-12-15)
	h.f.probe = func(string) ([]byte, error) {
		return []byte("Catastrophic failure\r\nError code: Wsl/Service/E_UNEXPECTED\r\n"), errors.New("exit status 4294967295")
	}
	v = h.status()
	if v.Distros[0].State != "travado" || !strings.Contains(v.Distros[0].Error, "E_UNEXPECTED") {
		t.Fatalf("devia ser travado: %+v", v.Distros[0])
	}
	// resposta cortada também
	h.f.probe = func(string) ([]byte, error) { return []byte("UP 12\n"), nil }
	if v = h.status(); v.Distros[0].State != "travado" {
		t.Fatalf("cortada: %+v", v.Distros[0])
	}
	// nada ligado
	h.f.running = nil
	if v = h.status(); v.Distros[0].State != "desligado" {
		t.Fatalf("%+v", v.Distros[0])
	}
}

func TestWSLPanelTerminateAsksOrDiscards(t *testing.T) {
	for _, reopen := range []bool{true, false} {
		h := newPanelHarness()
		if _, err := h.p.Act("terminate", "debian", reopen, "teste"); err != nil {
			t.Fatal(err)
		}
		h.p.wg.Wait()
		if !h.f.called("--terminate Debian") {
			t.Fatalf("devia parar a Debian: %v", h.f.calls)
		}
		want := wslPlanDiscard
		if reopen {
			want = wslPlanAsk
		}
		if len(h.plans) != 1 || h.plans[0] != want {
			t.Fatalf("reopen=%v plano %v", reopen, h.plans)
		}
		if len(h.ensured) != 0 {
			t.Fatal("parar não liga de novo")
		}
		if v := h.status(); v.Last == nil || !v.Last.OK || v.Busy != nil {
			t.Fatalf("%+v", v.Last)
		}
		if len(h.logs) != 2 || !strings.Contains(h.logs[0], "pedido por teste") || !strings.Contains(h.logs[0], "2 terminais WSL fecham") {
			t.Fatalf("log: %v", h.logs)
		}
	}
}

func TestWSLPanelNoTerminalsNoPlan(t *testing.T) {
	h := newPanelHarness()
	h.terms = nil
	_, _ = h.p.Act("shutdown", "", true, "teste")
	h.p.wg.Wait()
	if len(h.plans) != 0 || !h.f.called("--shutdown") {
		t.Fatalf("planos %v chamadas %v", h.plans, h.f.calls)
	}
}

// Reiniciar com terminais e "reabrir": a restauração religa (init) e reabre; o painel não liga sozinho.
func TestWSLPanelRestartReopenUsesRestore(t *testing.T) {
	h := newPanelHarness()
	_, _ = h.p.Act("restart", "Debian", true, "teste")
	h.p.wg.Wait()
	if len(h.plans) != 1 || h.plans[0] != wslPlanReopen || !h.f.called("--shutdown") {
		t.Fatalf("planos %v chamadas %v", h.plans, h.f.calls)
	}
	if len(h.ensured) != 0 || len(h.inits) != 0 {
		t.Fatal("a restauração é quem liga e roda o init")
	}
}

// Reiniciar sem reabrir: descarta os terminais, desliga, liga e roda o comando de início.
func TestWSLPanelRestartNoReopenStartsAndInits(t *testing.T) {
	h := newPanelHarness()
	_, _ = h.p.Act("restart", "Debian", false, "teste")
	h.p.wg.Wait()
	if len(h.plans) != 1 || h.plans[0] != wslPlanDiscard {
		t.Fatalf("%v", h.plans)
	}
	if len(h.ensured) != 1 || len(h.inits) != 1 || h.inits[0] != "Debian:init-wsl2 --normal" {
		t.Fatalf("ensure %v init %v", h.ensured, h.inits)
	}
}

func TestWSLPanelStartWithoutInit(t *testing.T) {
	h := newPanelHarness()
	h.initCfg.Enabled = false
	_, _ = h.p.Act("start", "Debian", false, "teste")
	h.p.wg.Wait()
	if len(h.ensured) != 1 || len(h.inits) != 0 || len(h.plans) != 0 {
		t.Fatalf("ensure %v init %v planos %v", h.ensured, h.inits, h.plans)
	}
}

// Travado: --shutdown falha, tenta --force; se tudo falhar, desfaz o plano.
func TestWSLPanelShutdownForceAndCancel(t *testing.T) {
	h := newPanelHarness()
	h.f.fail["--shutdown"] = errors.New("exit status 1")
	_, _ = h.p.Act("shutdown", "", true, "teste")
	h.p.wg.Wait()
	if !h.f.called("--shutdown --force") || h.cancels != 0 || !h.p.last.OK {
		t.Fatalf("devia forçar: %v %+v", h.f.calls, h.p.last)
	}
	h2 := newPanelHarness()
	h2.f.fail["--shutdown"] = errors.New("exit status 1")
	h2.f.fail["--shutdown --force"] = errors.New("exit status 1")
	_, _ = h2.p.Act("shutdown", "", true, "teste")
	h2.p.wg.Wait()
	if h2.cancels != 1 || h2.p.last.OK || !strings.Contains(h2.p.last.Message, "E_UNEXPECTED") {
		t.Fatalf("%d %+v", h2.cancels, h2.p.last)
	}
}

func TestWSLPanelOneActionAtATime(t *testing.T) {
	h := newPanelHarness()
	h.f.block = make(chan struct{})
	if _, err := h.p.Act("shutdown", "", false, "teste"); err != nil {
		t.Fatal(err)
	}
	if v := h.status(); v.Busy == nil || v.Busy.Action != "shutdown" {
		t.Fatalf("%+v", v.Busy)
	}
	if _, err := h.p.Act("start", "Debian", false, "teste"); !errors.Is(err, errWSLPanelBusy) {
		t.Fatalf("devia recusar: %v", err)
	}
	close(h.f.block)
	h.p.wg.Wait()
	if _, err := h.p.Act("nada", "Debian", false, "teste"); err == nil {
		t.Fatal("ação desconhecida")
	}
	if _, err := h.p.Act("start", "Arch", false, "teste"); err == nil {
		t.Fatal("distro não instalada")
	}
}

func TestWSLPanelStartingState(t *testing.T) {
	h := newPanelHarness()
	h.f.running = nil
	release := make(chan struct{})
	h.p.d.ensure = func(context.Context, string) error { <-release; return nil }
	_, _ = h.p.Act("start", "Debian", false, "teste")
	if v := h.status(); v.Distros[0].State != "iniciando" {
		t.Fatalf("%+v", v.Distros[0])
	}
	close(release)
	h.p.wg.Wait()
}

func TestWSLPanelSetLimits(t *testing.T) {
	h := newPanelHarness()
	if err := h.p.SetLimits(context.Background(), "Debian", 100, 10240, "teste"); err == nil {
		t.Fatal("limite baixo demais")
	}
	if err := h.p.SetLimits(context.Background(), "Ubuntu", 6144, 10240, "teste"); err == nil {
		t.Fatal("Ubuntu está desligada")
	}
	if err := h.p.SetLimits(context.Background(), "Debian", 4096, 8192, "teste"); err != nil {
		t.Fatal(err)
	}
	if !h.f.called("-d Debian -u root --exec sh -c") {
		t.Fatalf("%v", h.f.calls)
	}
	last := h.f.calls[len(h.f.calls)-1]
	if !strings.Contains(last, "LIMITE_PYTHON_MB=4096") || !strings.Contains(last, "LIMITE_GERAL_MB=8192") || !strings.Contains(last, "systemctl restart limite-memoria") {
		t.Fatal(last)
	}
}

// A restauração respeita o plano do painel: "parar" pergunta mesmo com reabrir sozinho; "não reabrir" descarta.
func TestWSLPlannedStopModes(t *testing.T) {
	h, c, asked := wslLostHarness(true)
	h.built = append([]paneSpec(nil), h.file.Specs...)
	c.d.wslAuto = func() bool { return true }
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.planWSLStop(wslPlanAsk)
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	if len(*asked) != 1 || len(h.started) != 0 {
		t.Fatalf("devia perguntar e não reabrir: %v %d", *asked, len(h.started))
	}

	h2, c2, asked2 := wslLostHarness(true)
	h2.built = []paneSpec{{PaneID: 1, Kind: "pwsh", Cwd: `C:\a`}}
	c2.onList([]byte(listWSL3))
	c2.waitIdle()
	c2.planWSLStop(wslPlanDiscard)
	c2.onList([]byte(listWSLGone))
	c2.waitIdle()
	if len(*asked2) != 0 || len(h2.started) != 0 {
		t.Fatal("descartar: nem pergunta nem reabre")
	}
	if _, n := c2.wsl.distro, len(c2.wsl.pending); n != 0 {
		t.Fatal("a receita pendente devia sair")
	}

	h3, c3, asked3 := wslLostHarness(true)
	h3.built = append([]paneSpec(nil), h3.file.Specs...)
	c3.onList([]byte(listWSL3))
	c3.waitIdle()
	c3.planWSLStop(wslPlanReopen)
	c3.onList([]byte(listWSLGone))
	c3.waitIdle()
	if len(*asked3) != 0 || len(h3.started) != 1 {
		t.Fatalf("reiniciar reabre sozinho: %v %d", *asked3, len(h3.started))
	}
}

func TestParseWSLRisk(t *testing.T) {
	if parseWSLRisk("SRC dmesg\nEND\n") != nil {
		t.Fatal("sem sinal não é risco")
	}
	r := parseWSLRisk("SRC journal\nRISKN 12 contiguous failed\nRISKN 1 No buffer space available\nRISKN 2 Out of memory: Killed process\nRISK x\nEND\n")
	if r == nil || len(r.Signals) != 3 || r.Signals[2].Kind != "vmbus" || r.Signals[2].Count != 12 || r.Source != "journal" || len(r.Examples) != 1 {
		t.Fatalf("%+v", r)
	}
}

// O risco aparece no ligado e fica no travado (o que se viu antes de parar de responder).
func TestWSLPanelRisk(t *testing.T) {
	h := newPanelHarness()
	h.f.risk = "SRC dmesg\nRISKN 3 contiguous failed\nEND\n"
	v := h.status()
	if v.Distros[0].Risk == nil || v.Distros[0].Risk.Signals[0].Count != 3 {
		t.Fatalf("%+v", v.Distros[0].Risk)
	}
	h.f.probe = func(string) ([]byte, error) { return []byte("Wsl/Service/E_UNEXPECTED"), errors.New("exit status 1") }
	v = h.status()
	if v.Distros[0].State != "travado" || v.Distros[0].Risk == nil {
		t.Fatalf("%+v", v.Distros[0])
	}
}
