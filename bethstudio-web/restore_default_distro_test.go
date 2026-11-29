package main

import (
	"context"
	"testing"
)

// gate com distro padrão (o "wsl.default" da receita vem sem nome de distro)
type defaultDistroGate struct {
	*fakeGate
	def string
}

func (g defaultDistroGate) DefaultDistro(context.Context) string { return g.def }

// 2026-11-29: os terminais do WSL padrão abriram sem o disco montado porque,
// sem nome de distro, a restauração pulava a conferência das pastas e o init.
func TestRestoreDefaultDistroRunsInit(t *testing.T) {
	env, fg := newFakeEnv(), newFakeGate()
	gate := defaultDistroGate{fakeGate: fg, def: "Debian"}
	env.cfg["Debian"] = initCfg()
	env.askRun["Debian"] = true
	env.onInit = func(string) { fg.mu.Lock(); fg.dirOK["Debian|/mnt/kingston/mcu/repo/mobi"] = true; fg.mu.Unlock() }
	specs := []paneSpec{{PaneID: 7, Kind: "wsl", ShellID: "wsl.default", Cwd: "/mnt/kingston/mcu/repo/mobi", Order: 0}}
	res := runRestore(context.Background(), specs, env, gate, 1)
	if len(env.asked) != 1 || env.asked[0] != "Debian" || len(env.inits) != 1 {
		t.Fatalf("devia perguntar e rodar o init da distro padrão: asked=%v inits=%v", env.asked, env.inits)
	}
	if len(fg.ensured) != 1 || fg.ensured[0] != "Debian" {
		t.Fatalf("devia esperar a distro padrão subir: %v", fg.ensured)
	}
	if len(res.Map) != 1 || len(res.Pending) != 0 {
		t.Fatalf("o terminal abre depois do init: map=%v pending=%v", res.Map, res.Pending)
	}
}
