package main

import (
	"sync"
	"testing"
	"time"
)

// O caso de 2026-11-29: o host caiu, o Studio começou a recriar 27 terminais,
// foi reiniciado pela bandeja depois de recriar 1, e o Studio novo gravou a
// receita com 1 terminal só. Agora o marcador guarda a receita em restauração
// e o Studio seguinte recria só o que falta.
func TestCoordinatorResumesAnInterruptedRestore(t *testing.T) {
	h := newCoordHarness()
	specs := []paneSpec{
		{PaneID: 0, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x/a"},
		{PaneID: 1, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x/b"},
		{PaneID: 2, ShellID: "pwsh", Kind: "pwsh", Cwd: `C:\repo\c\`},
	}
	h.setFile("100@1", 0, specs...)

	var mu sync.Mutex
	var marker *specsFile
	cleared := 0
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
	d.clearMarker = func() { mu.Lock(); marker = nil; cleared++; mu.Unlock() }

	// 1º Studio: host novo e vazio -> restaura e grava o marcador; "morre" antes de terminar
	c1 := newRestoreCoordinator(d)
	c1.saveDelay, c1.emptySaveDelay, c1.minRewrite = 0, 0, 0
	c1.onList([]byte(listEmpty))
	c1.waitIdle()
	if len(h.started) != 1 || marker == nil || len(marker.Specs) != 3 {
		t.Fatalf("restauração: started=%d marcador=%v", len(h.started), marker)
	}

	// 2º Studio: o host tem só o primeiro terminal recriado
	h.mu.Lock()
	h.built = []paneSpec{{PaneID: 0, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x/a/"}}
	h.mu.Unlock()
	c2 := newRestoreCoordinator(d)
	c2.saveDelay, c2.emptySaveDelay, c2.minRewrite = 0, 0, 0
	c2.onList([]byte(`{"ev":"list","panes":[{"pane_id":0}]}`))
	c2.waitIdle()
	if len(h.started) != 2 {
		t.Fatalf("devia continuar a restauração: started=%d", len(h.started))
	}
	rest := h.started[1].Specs
	if len(rest) != 2 || rest[0].Cwd != "/mnt/x/b" || rest[1].Kind != "pwsh" {
		t.Fatalf("faltavam b e c: %+v", rest)
	}
	for _, s := range h.saved {
		if len(s.Specs) < 3 {
			t.Fatalf("a receita completa não pode ser sobrescrita no meio: %+v", s.Specs)
		}
	}

	// terminou: o marcador some e um 3º Studio não recria nada
	c2.finished()
	if marker != nil || cleared == 0 {
		t.Fatal("o marcador devia sumir ao terminar")
	}
	c3 := newRestoreCoordinator(d)
	c3.saveDelay, c3.emptySaveDelay, c3.minRewrite = 0, 0, 0
	c3.onList([]byte(`{"ev":"list","panes":[{"pane_id":0}]}`))
	c3.waitIdle()
	if len(h.started) != 2 {
		t.Fatal("sem marcador não há o que continuar")
	}
}

func TestInterruptedRestoreExpires(t *testing.T) {
	h := newCoordHarness()
	old := specsFile{Version: 1, HostID: "100@1", SavedAt: h.now.Add(-3 * time.Hour).Format(time.RFC3339),
		Specs: []paneSpec{{PaneID: 0, Kind: "wsl", Cwd: "/x"}}}
	cleared := false
	d := h.deps()
	d.loadMarker = func() (specsFile, bool) { return old, !cleared }
	d.saveMarker = func(specsFile) error { return nil }
	d.clearMarker = func() { cleared = true }
	c := newRestoreCoordinator(d)
	c.saveDelay, c.emptySaveDelay, c.minRewrite = 0, 0, 0
	c.onList([]byte(listTwo))
	c.waitIdle()
	if len(h.started) != 0 || !cleared {
		t.Fatalf("marcador velho: started=%d cleared=%v", len(h.started), cleared)
	}
}

func TestMissingSpecsCountsRepeats(t *testing.T) {
	a := paneSpec{Kind: "wsl", Cwd: "/m/repo"}
	got := missingSpecs([]paneSpec{a, a, {Kind: "pwsh", Cwd: `C:\x`}}, []paneSpec{{Kind: "wsl", Cwd: "/m/repo/"}})
	if len(got) != 2 || got[0].Kind != "wsl" || got[1].Kind != "pwsh" {
		t.Fatalf("got %+v", got)
	}
}
