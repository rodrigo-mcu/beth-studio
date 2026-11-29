//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestWSLConfigMemory(t *testing.T) {
	text := "[wsl2]\r\nkernel=C:\\\\k\\\\bzImage\r\n# comentario memory=99GB\r\nmemory=26GB\r\nswap=0\r\n\r\n[experimental]\r\nmemory=1GB\r\n"
	if got := wslConfigMemoryGB(text); got != 26 {
		t.Fatalf("leu %d", got)
	}
	out := setWSLConfigMemory(text, 20)
	if wslConfigMemoryGB(out) != 20 {
		t.Fatalf("não gravou:\n%s", out)
	}
	for _, keep := range []string{"kernel=C:", "# comentario memory=99GB", "swap=0", "[experimental]", "memory=1GB"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("perdeu %q:\n%s", keep, out)
		}
	}
	if strings.Count(out, "memory=20GB") != 1 {
		t.Fatalf("uma linha só:\n%s", out)
	}
	// sem memory= na [wsl2]: acrescenta
	out = setWSLConfigMemory("[wsl2]\nswap=0\n", 16)
	if wslConfigMemoryGB(out) != 16 || !strings.Contains(out, "swap=0") {
		t.Fatalf("acrescentar:\n%s", out)
	}
	// sem arquivo
	if wslConfigMemoryGB(setWSLConfigMemory("", 12)) != 12 {
		t.Fatal("arquivo novo")
	}
	if wslConfigMemoryGB("[wsl2]\nmemory=8192MB\n") != 8 {
		t.Fatal("MB")
	}
}

// Reinício pedido pelo Studio: reabre sem perguntar.
func TestPlannedWSLRestartReopensWithoutAsking(t *testing.T) {
	h, c, asked := wslLostHarness(true)
	h.built = append([]paneSpec(nil), h.file.Specs...)
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.planWSLRestart()
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	if len(*asked) != 0 {
		t.Fatal("reinício planejado não pergunta")
	}
	if len(h.started) != 1 || len(h.started[0].Specs) != 2 {
		t.Fatalf("devia reabrir os 2 WSL: %+v", h.started)
	}
}
