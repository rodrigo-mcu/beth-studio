package main

// Incidente de 2026-12-04: "Encerrar tudo", reinício do PC (boot 10:43:02), Studio
// aberto às 10:44:22, restauração às 10:44:41 com 39 terminais (34 WSL Debian). A
// Debian não respondeu em 60 s, os 34 terminais WSL foram marcados como falhos, a
// receita foi regravada só com os 5 pwsh e o init-wsl2 nunca foi oferecido. A WSL
// respondeu normalmente uns minutos depois.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// coldWSL: o wsl.exe de uma VM fria. `--exec true` falha até upAfter (0 = nunca sobe).
type coldWSL struct {
	mu      sync.Mutex
	clk     time.Time
	start   time.Time
	upAfter time.Duration
	up      bool
	dirs    map[string]bool // pastas Linux que existem
	execs   int             // tentativas de `--exec true`
	calls   []string
}

func newColdWSL(upAfter time.Duration) *coldWSL {
	t0 := time.Date(2026, 12, 4, 10, 44, 41, 0, time.UTC)
	return &coldWSL{clk: t0, start: t0, upAfter: upAfter, dirs: map[string]bool{}}
}

func (f *coldWSL) run(_ context.Context, _ time.Duration, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if f.upAfter > 0 && f.clk.Sub(f.start) >= f.upAfter {
		f.up = true
	}
	switch {
	case strings.HasPrefix(key, "wsl.exe -l --running -q"):
		if f.up {
			return []byte("Debian\r\n"), nil
		}
		return nil, nil
	case strings.Contains(key, "--exec true"):
		f.execs++
		f.clk = f.clk.Add(5 * time.Second) // cada wsl.exe numa VM fria demora
		if !f.up {
			return nil, errors.New("exit status 1")
		}
		return nil, nil
	case strings.Contains(key, "--exec test -d"):
		if f.up && f.dirs[args[len(args)-1]] {
			return nil, nil
		}
		return nil, errors.New("exit status 1")
	case strings.Contains(key, "boot_id"):
		return []byte("b1\n"), nil
	}
	return nil, errors.New("comando inesperado: " + key)
}

// coldGate: o gate de verdade sobre o wsl.exe falso, com o Windows ligado há 1 min.
func coldGate(f *coldWSL) *wslGate {
	g := newWSLGate(f.run)
	g.now = func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.clk }
	g.sleep = func(d time.Duration) { f.mu.Lock(); f.clk = f.clk.Add(d); f.mu.Unlock() }
	g.uptime = func() time.Duration { return time.Minute + 39*time.Second }
	return g
}

func incidentSpecs() []paneSpec {
	return []paneSpec{
		{PaneID: 0, Kind: "pwsh", ShellID: "pwsh", Cwd: `C:\repo`, Order: 0},
		{PaneID: 1, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "/home/dev", Order: 1},
		{PaneID: 2, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "/mnt/kingston/mcu", Order: 2},
		{PaneID: 3, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "/mnt/kingston/mcu", Order: 3},
		{PaneID: 4, Kind: "pwsh", ShellID: "pwsh", Cwd: `C:\mcu`, Order: 4},
	}
}

// A Debian demora 90 s para responder logo depois do boot: a restauração espera
// (uma vez para a distro, não por terminal), depois pergunta o init porque o disco
// não está montado, roda o init e só então abre os terminais WSL.
func TestRestoreColdWSLAfterBootWaitsThenRunsInitBeforeWSLTerminals(t *testing.T) {
	f := newColdWSL(90 * time.Second)
	f.dirs["/home/dev"] = true // /mnt/kingston só existe depois do init
	env := newFakeEnv()
	env.cfg["Debian"] = initCfg()
	env.askRun["Debian"] = true
	env.onInit = func(string) { f.mu.Lock(); f.dirs["/mnt/kingston/mcu"] = true; f.mu.Unlock() }

	res := runRestore(context.Background(), incidentSpecs(), env, coldGate(f), 3)

	if len(res.Failed) != 0 || len(res.Pending) != 0 || len(res.Map) != 5 {
		t.Fatalf("todos deveriam abrir: %+v", res)
	}
	if env.hasEvent("wsl_down:Debian") {
		t.Fatal("a distro subiu dentro do prazo de logo depois do boot: nada a perguntar")
	}
	if f.execs > 20 {
		t.Fatalf("`wsl --exec true` rodou %d vezes: o Ensure é um só para a distro", f.execs)
	}
	ask, initAt, firstWSL := -1, -1, -1
	for i, ev := range env.events {
		switch {
		case ev == "ask:Debian" && ask < 0:
			ask = i
		case ev == "init:Debian" && initAt < 0:
			initAt = i
		case (ev == "spawn:1" || ev == "spawn:2" || ev == "spawn:3") && firstWSL < 0:
			firstWSL = i
		}
	}
	if ask < 0 || initAt < 0 || firstWSL < initAt {
		t.Fatalf("a pergunta e o init vêm antes dos terminais WSL: %v", env.events)
	}
	msg := ""
	for _, p := range env.progress {
		if p.Stage == "wsl" {
			msg = p.Message
			break
		}
	}
	if !strings.Contains(msg, "5 min") {
		t.Fatalf("a faixa deveria dizer que a espera pode levar até 5 min: %q", msg)
	}
}

// A Debian nunca sobe: os terminais WSL ficam guardados (nunca falhos), a faixa
// pergunta "não subiu em 5 min", "Tentar de novo" roda o Ensure outra vez e
// "Desistir" guarda os terminais. Os pwsh abrem sem esperar a resposta.
func TestRestoreWSLNeverUpKeepsTerminalsPendingAndAsks(t *testing.T) {
	f := newColdWSL(0)
	env := newFakeEnv()
	env.cfg["Debian"] = initCfg()
	env.wslDownAnswers = []bool{true, false} // "Tentar de novo", depois "Desistir"

	res := runRestore(context.Background(), incidentSpecs(), env, coldGate(f), 3)

	if len(res.Failed) != 0 {
		t.Fatalf("nenhum terminal pode falhar porque a distro não subiu: %+v", res.Failed)
	}
	if _, ok := res.Map[0]; !ok {
		t.Fatalf("os pwsh abrem mesmo sem o WSL: %v", res.Map)
	}
	if _, ok := res.Map[4]; !ok {
		t.Fatalf("os pwsh abrem mesmo sem o WSL: %v", res.Map)
	}
	if len(res.Pending) != 3 {
		t.Fatalf("os 3 terminais WSL ficam guardados: %+v", res.Pending)
	}
	for _, p := range res.Pending {
		if !p.WSLDown || !p.Keep || p.Spec.Cwd == "" {
			t.Fatalf("pendente sem a marca de WSL fora do ar ou sem a receita: %+v", p)
		}
	}
	if len(env.wslDownWaited) != 2 || env.wslDownWaited[0] != 5*time.Minute {
		t.Fatalf("perguntou %v; quero duas perguntas (uma por tentativa) dizendo 5 min", env.wslDownWaited)
	}
	if env.hasEvent("ask:Debian") || env.hasEvent("init:Debian") {
		t.Fatal("o init não roda numa distro que não subiu")
	}
	sawDown := false
	for _, p := range env.progress {
		if p.Stage == "wsl_down" && p.Distro == "Debian" && p.TimeoutSec == 300 {
			sawDown = true
		}
	}
	if !sawDown {
		t.Fatalf("falta o estágio wsl_down com o tempo esperado: %+v", env.progress)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "não subiu") {
		t.Fatalf("o resumo diz que o WSL não subiu: %v", res.Warnings)
	}
}

// "Tentar de novo" depois que a distro subiu: segue para a pergunta do init e abre.
func TestRestoreWSLDownRetrySucceedsThenAsksInit(t *testing.T) {
	f := newColdWSL(0)
	env := newFakeEnv()
	env.cfg["Debian"] = initCfg()
	env.askRun["Debian"] = true
	env.wslDownAnswers = []bool{true}
	env.onWSLDown = func(string) { f.mu.Lock(); f.upAfter = time.Nanosecond; f.dirs["/home/dev"] = true; f.mu.Unlock() }
	env.onInit = func(string) { f.mu.Lock(); f.dirs["/mnt/kingston/mcu"] = true; f.mu.Unlock() }

	res := runRestore(context.Background(), incidentSpecs(), env, coldGate(f), 3)

	if len(res.Failed) != 0 || len(res.Pending) != 0 || len(res.Map) != 5 {
		t.Fatalf("depois de subir, todos abrem: %+v", res)
	}
	if !env.hasEvent("ask:Debian") || !env.hasEvent("init:Debian") {
		t.Fatalf("a pergunta do init roda depois que a distro sobe: %v", env.events)
	}
}

// Ninguém responde (o job acaba): os terminais WSL ficam pendentes, não falhos.
func TestRestoreWSLDownUnansweredStaysPending(t *testing.T) {
	f := newColdWSL(0)
	env := newFakeEnv()
	env.wslDownBlock = true
	gate := coldGate(f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for !env.hasEvent("wsl_down:Debian") {
			time.Sleep(2 * time.Millisecond)
		}
		cancel()
	}()
	res := runRestore(ctx, incidentSpecs(), env, gate, 3)
	if len(res.Failed) != 0 {
		t.Fatalf("falhas: %+v", res.Failed)
	}
	n := 0
	for _, p := range res.Pending {
		if p.WSLDown {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("os 3 WSL ficam pendentes com a marca de WSL fora do ar: %+v", res.Pending)
	}
}

// No coordenador: depois de "Desistir", a receita não é regravada só com os pwsh e
// o marcador fica com os terminais WSL, para o próximo Studio recriá-los.
func TestCoordinatorKeepsRecipeAndMarkerWhenWSLNeverCameUp(t *testing.T) {
	h := newCoordHarness()
	specs := incidentSpecs()
	h.setFile("77300@1", 1, specs...)
	var mu sync.Mutex
	var marker *specsFile
	d := h.deps()
	d.loadMarker = func() (specsFile, bool) {
		mu.Lock()
		defer mu.Unlock()
		if marker == nil {
			return specsFile{}, false
		}
		return *marker, true
	}
	d.saveMarker = func(f specsFile) error { mu.Lock(); marker = &f; mu.Unlock(); return nil }
	d.clearMarker = func() { mu.Lock(); marker = nil; mu.Unlock() }
	var c *restoreCoordinator
	d.start = func(file specsFile) {
		// o que runRestoreJob faz, com a Debian que nunca sobe e "Desistir"
		defer c.finished()
		env := newFakeEnv()
		res := runRestore(context.Background(), file.Specs, env, coldGate(newColdWSL(0)), 3)
		c.holds.set(res.Pending)
		c.holdMarker(file.HostID, wslDownSpecs(res.Pending))
	}
	c = newRestoreCoordinator(d)
	c.saveDelay, c.emptySaveDelay, c.minRewrite = 0, 0, 0
	c.onList([]byte(listEmpty))
	c.waitIdle()

	mu.Lock()
	m := marker
	mu.Unlock()
	if m == nil || len(m.Specs) != 3 {
		t.Fatalf("o marcador fica com os 3 terminais WSL: %+v", m)
	}
	// o host agora tem só os 2 pwsh
	h.mu.Lock()
	h.built = []paneSpec{specs[0], specs[4]}
	h.mu.Unlock()
	c.onList([]byte(listTwo))
	c.waitIdle()
	h.mu.Lock()
	last := h.file
	h.mu.Unlock()
	if len(last.Specs) != 5 {
		t.Fatalf("a receita não pode perder os terminais WSL guardados: %d terminais (%+v)", len(last.Specs), last.Specs)
	}

	// o próximo Studio (mesmo host, 2 pwsh) recria os WSL que faltam
	c2 := newRestoreCoordinator(d)
	c2.saveDelay, c2.emptySaveDelay, c2.minRewrite = 0, 0, 0
	started := 0
	d2 := d
	d2.start = func(file specsFile) {
		started = len(file.Specs)
		c2.finished()
	}
	c2.d = d2
	c2.onList([]byte(listTwo))
	c2.waitIdle()
	if started != 3 {
		t.Fatalf("o Studio seguinte deveria recriar os 3 WSL guardados, recriou %d", started)
	}
}

// Os pendentes abriram (ou foram descartados): o marcador some.
func TestSyncHeldMarkerClearsWhenNoWSLDownLeft(t *testing.T) {
	h := newCoordHarness()
	cleared := 0
	saved := 0
	d := h.deps()
	d.saveMarker = func(specsFile) error { saved++; return nil }
	d.clearMarker = func() { cleared++ }
	c := newRestoreCoordinator(d)
	c.holdMarker("77300@1", []paneSpec{{PaneID: 1, Kind: "wsl", Distro: "Debian"}, {PaneID: 2, Kind: "wsl", Distro: "Debian"}})
	c.finished()
	if cleared != 0 {
		t.Fatal("finished não apaga o marcador que guarda terminais WSL")
	}
	c.syncHeldMarker([]restorePending{{PaneID: 2, WSLDown: true, Spec: paneSpec{PaneID: 2, Kind: "wsl"}}})
	if saved != 2 || cleared != 0 {
		t.Fatalf("um ainda guardado: regrava o marcador (saved=%d cleared=%d)", saved, cleared)
	}
	c.syncHeldMarker(nil)
	if cleared != 1 {
		t.Fatal("nenhum guardado: o marcador some")
	}
	c.finished()
	if cleared != 2 {
		t.Fatal("depois disso, finished volta a apagar o marcador")
	}
}
