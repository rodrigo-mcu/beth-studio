package main

import (
	"path/filepath"
	"strings"
	"testing"
)

type savedHarness struct {
	*coordHarness
	archived []specsFile
	asked    []int
}

func newSavedCoordinator(h *coordHarness) (*restoreCoordinator, *savedHarness) {
	sh := &savedHarness{coordHarness: h}
	d := h.deps()
	d.archiveSpecs = func(f specsFile) error { sh.mu.Lock(); sh.archived = append(sh.archived, f); sh.mu.Unlock(); return nil }
	d.askSaved = func(n int, host string) { sh.mu.Lock(); sh.asked = append(sh.asked, n); sh.mu.Unlock() }
	c := newRestoreCoordinator(d)
	c.saveDelay, c.emptySaveDelay, c.minRewrite = 0, 0, 0
	c.retryDelay, c.maxRetries = 0, 0
	return c, sh
}

// 2026-12-01: o host novo já tinha um terminal quando a lista do host anterior foi lida.
// Antes a gravação seguinte a trocava pela do host novo e os 38 terminais se perdiam.
func TestSavedRecipeFromOtherHostIsArchivedAndOffered(t *testing.T) {
	h := newCoordHarness() // o host atual tem o terminal 1 (cmd em C:\a)
	h.setFile("54580@1", 5,
		paneSpec{PaneID: 0, ShellID: "cmd", Kind: "cmd", Cwd: `C:\a`},
		paneSpec{PaneID: 2, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x"},
		paneSpec{PaneID: 3, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/y"})
	c, sh := newSavedCoordinator(h)
	c.onList([]byte(listTwo))
	c.waitIdle()
	if len(h.started) != 0 {
		t.Fatal("com o host em uso não pode restaurar sozinho")
	}
	if len(sh.archived) != 1 || sh.archived[0].HostID != "54580@1" || len(sh.archived[0].Specs) != 3 {
		t.Fatalf("a receita do host anterior tinha que ser guardada antes de a gravação a trocar: %+v", sh.archived)
	}
	if len(sh.asked) != 1 || sh.asked[0] != 2 {
		t.Fatalf("pergunta = %v; queria oferecer os 2 que faltam (o cmd em C:\\a já existe)", sh.asked)
	}
	// lista seguinte: não pergunta de novo nem guarda de novo
	c.onList([]byte(listTwo))
	c.waitIdle()
	if len(sh.archived) != 1 || len(sh.asked) != 1 {
		t.Fatalf("repetiu: arquivou %d, perguntou %d", len(sh.archived), len(sh.asked))
	}
	if !c.restoreSaved() {
		t.Fatal("restoreSaved não começou")
	}
	c.waitIdle()
	if len(h.started) != 1 || len(h.started[0].Specs) != 2 || !h.started[0].KeepLayout || h.started[0].HostID != "54580@1" {
		t.Fatalf("restauração = %+v", h.started)
	}
	if c.restoreSaved() {
		t.Fatal("a mesma oferta não pode rodar duas vezes")
	}
}

func TestSavedRecipeFromSameHostIsNotOffered(t *testing.T) {
	h := newCoordHarness()
	h.setFile("200@2", 1, paneSpec{PaneID: 9, ShellID: "cmd", Kind: "cmd", Cwd: `C:\z`})
	c, sh := newSavedCoordinator(h)
	c.onList([]byte(listTwo))
	c.waitIdle()
	if len(sh.archived) != 0 || len(sh.asked) != 0 {
		t.Fatalf("receita do próprio host não é de outro host: %+v %v", sh.archived, sh.asked)
	}
}

func TestOldSavedRecipeIsArchivedButNotOffered(t *testing.T) {
	h := newCoordHarness()
	h.setFile("100@1", 24*8, paneSpec{PaneID: 2, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x"})
	c, sh := newSavedCoordinator(h)
	c.onList([]byte(listEmpty))
	c.waitIdle()
	if len(sh.archived) != 1 {
		t.Fatal("receita antiga de outro host também tem que ficar guardada")
	}
	if len(sh.asked) != 0 || len(h.started) != 0 {
		t.Fatal("receita com mais de 7 dias não é oferecida")
	}
}

func TestDiscardSavedForgetsTheOffer(t *testing.T) {
	h := newCoordHarness()
	h.setFile("54580@1", 1, paneSpec{PaneID: 2, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x"})
	c, _ := newSavedCoordinator(h)
	c.onList([]byte(listTwo))
	c.waitIdle()
	c.discardSaved()
	if c.restoreSaved() {
		t.Fatal("depois de descartar não há o que restaurar")
	}
}

func TestArchivedSpecsPathIsSafe(t *testing.T) {
	p := archivedSpecsPath(`C:\d`, `54580@1796055381`)
	if filepath.Base(p) != "pane-specs.54580_1796055381.json" {
		t.Fatalf("nome = %s", p)
	}
	if b := filepath.Base(archivedSpecsPath(`C:\d`, `..\..\x:y`)); strings.ContainsAny(b, `\/:`) || !strings.HasPrefix(b, "pane-specs.") {
		t.Fatalf("nome inseguro: %s", b)
	}
}

// Logo depois de uma restauração a receita em disco ainda é a do host antigo, e o
// terminal WSL novo ainda não informou a pasta: não pode oferecer recriá-lo de novo.
func TestSavedRecipeIsNotOfferedRightAfterItsOwnRestore(t *testing.T) {
	h := newCoordHarness()
	h.setFile("54580@1", 1, paneSpec{PaneID: 2, ShellID: "wsl.default", Kind: "wsl", Cwd: "/mnt/x"})
	c, sh := newSavedCoordinator(h)
	c.onList([]byte(listEmpty))
	c.waitIdle()
	c.finished()
	c.onList([]byte(listTwo))
	c.waitIdle()
	if len(h.started) != 1 || len(sh.asked) != 0 {
		t.Fatalf("restaurou %d vez(es) e ofereceu de novo: %v", len(h.started), sh.asked)
	}
}

// Receita guardada com o host já em uso: o número do pendente é o de outro terminal, aberto
// agora. Ele não pode levar o nome nem a aparência desse outro.
func TestSavedPendingDoesNotTakeAnotherTerminalsName(t *testing.T) {
	base := &remapBase{
		names: map[string]*PaneName{"2": {Name: "terminal de hoje"}},
		panes: map[string]*PaneAppearance{"2": {}},
	}
	mk := func() []restorePending { return []restorePending{{PaneID: 2}} }
	p := mk()
	pendingIdentity(p, base, specsFile{HostID: "54580@1", KeepLayout: true})
	if p[0].Name != nil || p[0].Look != nil || p[0].OldHost != "54580@1" {
		t.Fatalf("herdou de outro terminal: %+v", p[0])
	}
	p = mk()
	pendingIdentity(p, base, specsFile{HostID: "54580@1"})
	if p[0].Name == nil || p[0].Look == nil {
		t.Fatalf("na restauração normal o nome e a aparência voltam: %+v", p[0])
	}
}

func TestSavedPendingsJoinTheExistingOnes(t *testing.T) {
	var ps pendingSet
	ps.set([]restorePending{{PaneID: 2, OldHost: "a"}, {PaneID: 3, OldHost: "a"}})
	ps.merge([]restorePending{{PaneID: 2, OldHost: "b"}, {PaneID: 9, OldHost: "b"}})
	seen := map[int]bool{}
	for _, p := range ps.list() {
		if seen[p.PaneID] {
			t.Fatalf("id repetido: %+v", ps.list())
		}
		seen[p.PaneID] = true
	}
	if len(seen) != 4 {
		t.Fatalf("perdeu um pendente: %+v", ps.list())
	}
}
