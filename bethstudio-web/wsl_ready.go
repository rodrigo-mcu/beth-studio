package main

// wsl_ready.go — antes de abrir um terminal WSL, esperar o WSL ficar pronto:
// a distro respondendo e a pasta existindo. wsl.exe sobe a distro sozinho, mas
// na pressa de restaurar vários terminais ao mesmo tempo ele corre contra a
// VM fria: os que perdem a corrida fecham ou caem em "/". O comando de
// inicialização do usuário (init-wsl2) NÃO roda aqui: ele roda por um fluxo
// guiado, num terminal visível, na restauração (restore_init.go).

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	wslEnsureTimeout = 60 * time.Second
	// Logo depois de o Windows ligar, a primeira VM do WSL demora bem mais: em
	// 2026-12-04 a Debian não respondeu nos 60 s (o Windows tinha ligado 1 min
	// antes) e respondeu normalmente uns minutos depois.
	wslEnsureColdTimeout = 5 * time.Minute
	wslColdBootWindow    = 10 * time.Minute
	wslDirTimeout        = 30 * time.Second
	wslCmdTimeout        = 20 * time.Second
)

// windowsUptime: há quanto tempo o Windows ligou (0 = não se sabe).
func windowsUptime() time.Duration {
	b := bootTime()
	if b.IsZero() {
		return 0
	}
	return time.Since(b)
}

// ensureLimitFor: quanto Ensure espera a distro, conforme o tempo desde que o Windows ligou.
func ensureLimitFor(uptime time.Duration) time.Duration {
	if uptime > 0 && uptime < wslColdBootWindow {
		return wslEnsureColdTimeout
	}
	return wslEnsureTimeout
}

// limitText: "5 min" (minutos inteiros) ou "60 s".
func limitText(d time.Duration) string {
	if d >= 2*time.Minute && d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	return fmt.Sprintf("%d s", int(d/time.Second))
}

// cmdRunner executa um programa sem janela, com limite de tempo.
type cmdRunner func(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error)

// wslDistroForShell: a distro de um shell WSL do Studio. Vazio se não dá para saber.
func wslDistroForShell(shellID, distro string, installed []string, def string) string {
	if distro != "" {
		return distro
	}
	if shellID == "wsl.default" {
		return def
	}
	name := strings.TrimPrefix(shellID, "wsl.")
	for _, d := range installed {
		if strings.EqualFold(d, name) {
			return d
		}
	}
	return ""
}

// spawnErrorWithRequest: mensagem no formato que a interface reconhece
// ("spawn x (request r1): ..."), para o terminal pendente falhar com o motivo.
func spawnErrorWithRequest(reqID string, err error) string {
	return fmt.Sprintf("spawn wsl (request %s): %v", reqID, err)
}

type wslGate struct {
	run    cmdRunner
	now    func() time.Time
	sleep  func(time.Duration)
	uptime func() time.Duration // há quanto tempo o Windows ligou (0 = não se sabe)
}

func newWSLGate(run cmdRunner) *wslGate {
	return &wslGate{run: run, now: time.Now, sleep: time.Sleep, uptime: windowsUptime}
}

// EnsureLimit: quanto Ensure espera agora (mais logo depois de o Windows ligar).
func (g *wslGate) EnsureLimit() time.Duration {
	var up time.Duration
	if g.uptime != nil {
		up = g.uptime()
	}
	return ensureLimitFor(up)
}

func (g *wslGate) running(ctx context.Context, distro string) bool {
	out, err := g.run(ctx, wslCmdTimeout, "wsl.exe", "-l", "--running", "-q")
	if err != nil {
		return false
	}
	for _, n := range parseWSLRunningNames(out) {
		if strings.EqualFold(n, distro) {
			return true
		}
	}
	return false
}

// BootID: identifica o boot da VM do WSL (muda quando ela reinicia); "" se não deu para ler.
func (g *wslGate) BootID(ctx context.Context, distro string) string {
	out, err := g.run(ctx, wslCmdTimeout, "wsl.exe", "-d", distro, "--exec", "cat", "/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Ensure deixa a distro rodando; err: a distro não subiu no prazo (EnsureLimit).
func (g *wslGate) Ensure(ctx context.Context, distro string) error {
	if g.running(ctx, distro) {
		return nil
	}
	limit := g.EnsureLimit()
	deadline := g.now().Add(limit)
	wait := time.Second
	var last error
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, e := g.run(ctx, wslCmdTimeout, "wsl.exe", "-d", distro, "--exec", "true"); e == nil {
			return nil
		} else {
			last = e
		}
		if !g.now().Before(deadline) {
			return fmt.Errorf("a distro %s não respondeu em %s: %v", distro, limitText(limit), last)
		}
		g.sleep(wait)
		if wait < 5*time.Second {
			wait += time.Second
		}
	}
}

// DirExists confere uma vez, sem esperar, se a pasta Linux existe. Pasta vazia
// ou "~" conta como existente (não depende de montagem).
func (g *wslGate) DirExists(ctx context.Context, distro, path string) bool {
	if path == "" || path == "~" {
		return true
	}
	_, err := g.run(ctx, wslCmdTimeout, "wsl.exe", "-d", distro, "--exec", "test", "-d", path)
	return err == nil
}

// WaitDir espera a pasta Linux existir (até 30 s). Pasta vazia ou "~" não espera.
func (g *wslGate) WaitDir(ctx context.Context, distro, path string) bool {
	if path == "" || path == "~" {
		return true
	}
	deadline := g.now().Add(wslDirTimeout)
	for {
		if ctx.Err() != nil {
			return false
		}
		if _, err := g.run(ctx, wslCmdTimeout, "wsl.exe", "-d", distro, "--exec", "test", "-d", path); err == nil {
			return true
		}
		if !g.now().Before(deadline) {
			return false
		}
		g.sleep(time.Second)
	}
}

// Crashed: a distro parou, não responde, ou subiu de novo há menos de 3 min (a
// VM do WSL reiniciou). Usado para saber se terminais WSL fecharam juntos por
// queda do WSL ou porque alguém fechou as abas. Não liga uma distro parada.
//
// Em 2026-12-15 o WSL ficou sem memória e travou: `wsl -l --running` ainda
// listava a Debian, mas nada rodava nela (E_UNEXPECTED). Antes, o erro aqui
// contava como "não caiu", e a receita perdia os terminais WSL.
func (g *wslGate) Crashed(ctx context.Context, distro string) bool {
	if !g.running(ctx, distro) {
		return true
	}
	out, err := g.run(ctx, wslCmdTimeout, "wsl.exe", "-d", distro, "--exec", "cat", "/proc/uptime")
	if err != nil {
		return true // listada, mas não responde: travou
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return true
	}
	up, err := strconv.ParseFloat(f[0], 64)
	return err == nil && up < 180
}
