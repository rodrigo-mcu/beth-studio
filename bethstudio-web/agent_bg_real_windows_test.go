package main

import (
	"os"
	"strconv"
	"testing"
)

// Verificação manual, só leitura, com os dados reais desta máquina:
//
//	BETH_REAL_BG_PANE=5 go test -run TestBgRealMachine -v .
//
// Imprime só ids. Sem a variável, não faz nada.
func TestBgRealMachine(t *testing.T) {
	pane, err := strconv.Atoi(os.Getenv("BETH_REAL_BG_PANE"))
	if err != nil {
		t.Skip("BETH_REAL_BG_PANE não definida")
	}
	d := defaultBgDeps()
	cl := d.clients(pane)
	t.Logf("claude no terminal %d: %+v", pane, cl)
	sid, ok := bgAttachedSession(pane, d)
	t.Logf("sessão em segundo plano ligada ao terminal %d: %q (ok=%v)", pane, sid, ok)
}

// O hook de uma sessão em segundo plano (esta, do daemon) não tem terminal: tem que dar -1.
func TestHookPaneRealMachine(t *testing.T) {
	if os.Getenv("BETH_REAL_BG_PANE") == "" {
		t.Skip("BETH_REAL_BG_PANE não definida")
	}
	n, ok := hookPaneFromProcessTree()
	t.Logf("terminal pelos processos pais deste teste: %d ok=%v", n, ok)
}
