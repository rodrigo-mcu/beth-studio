package main

import (
	"sync"
	"testing"
)

const listWSL3 = `{"ev":"list","panes":[{"pane_id":1,"kind":"pwsh"},{"pane_id":2,"kind":"wsl"},{"pane_id":3,"kind":"wsl"}]}`
const listWSLGone = `{"ev":"list","panes":[{"pane_id":1,"kind":"pwsh"}]}`

func wslLostHarness(crashed bool) (*coordHarness, *restoreCoordinator, *[]string) {
	h := newCoordHarness()
	h.setFile("200@2", 0,
		paneSpec{PaneID: 1, Kind: "pwsh", Cwd: `C:\a`},
		paneSpec{PaneID: 2, Kind: "wsl", Cwd: "/mnt/k/a"},
		paneSpec{PaneID: 3, Kind: "wsl", Cwd: "/mnt/k/b"},
	)
	var mu sync.Mutex
	var asked []string
	d := h.deps()
	d.wslCrashed = func(lost []paneSpec) (string, bool) { return "Debian", crashed }
	d.askReopen = func(distro string, n int) { mu.Lock(); asked = append(asked, distro); mu.Unlock() }
	c := newRestoreCoordinator(d)
	c.saveDelay, c.emptySaveDelay, c.minRewrite = 0, 0, 0
	return h, c, &asked
}

// O WSL caiu: a receita não perde os terminais WSL e a faixa pergunta.
func TestWSLCrashKeepsRecipeAndAsks(t *testing.T) {
	h, c, asked := wslLostHarness(true)
	h.built = append([]paneSpec(nil), h.file.Specs...) // a receita gravada da lista com os 3 terminais
	c.onList([]byte(listWSL3))
	c.waitIdle()
	saves := len(h.saved)
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	if len(*asked) != 1 || (*asked)[0] != "Debian" {
		t.Fatalf("devia perguntar: %v", *asked)
	}
	for _, f := range h.saved[saves:] {
		if len(f.Specs) < 3 {
			t.Fatalf("a receita não pode perder os terminais WSL: %+v", f.Specs)
		}
	}
	if !c.reopenWSL() {
		t.Fatal("reabrir devia começar a restauração")
	}
	c.waitIdle()
	if len(h.started) != 1 || len(h.started[0].Specs) != 2 || h.started[0].Specs[0].Kind != "wsl" {
		t.Fatalf("devia recriar só os 2 terminais WSL: %+v", h.started)
	}
}

// Abas fechadas de propósito (o WSL continua no ar): grava normalmente, sem perguntar.
func TestWSLTabsClosedOnPurposeSaves(t *testing.T) {
	h, c, asked := wslLostHarness(false)
	h.built = []paneSpec{{PaneID: 1, Kind: "pwsh", Cwd: `C:\a`}}
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	if len(*asked) != 0 {
		t.Fatal("não devia perguntar")
	}
	last := h.saved[len(h.saved)-1]
	if len(last.Specs) != 1 {
		t.Fatalf("a receita devia ficar sem os WSL fechados: %+v", last.Specs)
	}
}

// "Não reabrir": a receita volta a ser gravada sem eles.
func TestWSLCrashDiscard(t *testing.T) {
	h, c, _ := wslLostHarness(true)
	h.built = []paneSpec{{PaneID: 1, Kind: "pwsh", Cwd: `C:\a`}}
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	c.discardWSL()
	c.waitIdle()
	if last := h.saved[len(h.saved)-1]; len(last.Specs) != 1 {
		t.Fatalf("depois de descartar a receita fica sem eles: %+v", last.Specs)
	}
	if c.reopenWSL() {
		t.Fatal("nada a reabrir depois de descartar")
	}
}

// 2026-12-15: os 35 terminais WSL fecharam em 0,2 s, em várias listas da ponte. Só os
// da primeira lista entravam na receita guardada; os que sumiam enquanto o Studio
// conferia o WSL se perdiam.
func TestWSLCrashKeepsPanesGoneWhileChecking(t *testing.T) {
	h := newCoordHarness()
	h.setFile("200@2", 0,
		paneSpec{PaneID: 1, Kind: "pwsh", Cwd: `C:\a`},
		paneSpec{PaneID: 2, Kind: "wsl", Cwd: "/mnt/k/a"},
		paneSpec{PaneID: 3, Kind: "wsl", Cwd: "/mnt/k/b"},
	)
	h.built = append([]paneSpec(nil), h.file.Specs...)
	release := make(chan struct{})
	var lostN int
	d := h.deps()
	d.wslCrashed = func(lost []paneSpec) (string, bool) { <-release; return "Debian", true }
	d.askReopen = func(distro string, n int) { lostN = n }
	c := newRestoreCoordinator(d)
	c.saveDelay, c.emptySaveDelay, c.minRewrite = 0, 0, 0
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.onList([]byte(`{"ev":"list","panes":[{"pane_id":1,"kind":"pwsh"},{"pane_id":3,"kind":"wsl"}]}`))
	c.onList([]byte(listWSLGone)) // o 3 sai enquanto o Studio confere o WSL
	close(release)
	c.waitIdle()
	if lostN != 2 {
		t.Fatalf("a faixa devia contar os 2 terminais WSL perdidos, contou %d", lostN)
	}
	if !c.reopenWSL() {
		t.Fatal("reabrir devia começar a restauração")
	}
	c.waitIdle()
	if len(h.started) != 1 || len(h.started[0].Specs) != 2 {
		t.Fatalf("devia recriar os 2 terminais WSL: %+v", h.started)
	}
}
