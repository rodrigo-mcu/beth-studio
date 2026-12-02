//go:build windows

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// Com um host de verdade (de teste, isolado): BETHSTUDIO_TEST_ROOTS_HOST=<pid do host> e
// BETHSTUDIO_TEST_ROOTS_WANT="0=powershell,1=cmd". Só lê processos.
func TestLiveRootProgramsOfARunningHost(t *testing.T) {
	pid, err := strconv.Atoi(os.Getenv("BETHSTUDIO_TEST_ROOTS_HOST"))
	if err != nil {
		t.Skip("sem host de teste")
	}
	win, byPID, err := apWindowsNodes()
	if err != nil {
		t.Fatal(err)
	}
	winPane := func(n apNode) (int, bool) {
		if p := byPID[n.PID]; p != nil && apUnix(p.Created) == n.Start {
			return apPaneEnv(p)
		}
		return 0, false
	}
	roots := rootPrograms(win, paneAtWindows(winPane, pid), func(n apNode) []string { return rootArgv(n, byPID[n.PID]) })
	t.Logf("programas raiz: %v", roots)
	for _, kv := range strings.Split(os.Getenv("BETHSTUDIO_TEST_ROOTS_WANT"), ",") {
		id, kind, _ := strings.Cut(kv, "=")
		n, _ := strconv.Atoi(id)
		// título que não diz nada, como com o Claude aberto
		if k := classifyPane(n, "✳ Placa nova", "", paneArgv(nil, roots), nil); k.Kind != kind {
			t.Errorf("terminal %d: %s, esperado %s", n, k.Kind, kind)
		}
	}
}
