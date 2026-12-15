package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseProcStat(t *testing.T) {
	// nome com espaço e parênteses: o nome vai até o último ')'
	line := "4242 (bethstudio (x) y) S 1 4242 4242 0 -1 4194560 100 0 0 0 250 50 0 0 20 0 3 0 12345 0 0\n"
	name, ppid, cpu, start, ok := parseProcStat([]byte(line))
	if !ok || name != "bethstudio (x) y" || ppid != 1 || cpu != 300 || start != 12345 {
		t.Fatalf("parse: %q %d %d %d %v", name, ppid, cpu, start, ok)
	}
	if _, _, _, _, ok := parseProcStat([]byte("1 (curto) S 0")); ok {
		t.Fatal("linha curta aceita")
	}
}

func TestLinuxSamplerReadsProc(t *testing.T) {
	s := newSampler()
	snap := s.sample(nil)
	if snap.System.RAMTotal == 0 || snap.System.Procs == 0 {
		t.Fatalf("sem memória ou processos: %+v", snap.System)
	}
	found := false
	for _, p := range readLinuxProcesses(time.Now()) {
		if int(p.PID) == os.Getpid() {
			found = true
		}
	}
	if !found {
		t.Fatal("o próprio processo não apareceu no /proc")
	}
}

func TestLinuxDataDirFollowsHost(t *testing.T) {
	t.Setenv("BETHSTUDIO_DATA_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := dataDir(), filepath.Join(home, ".config", "bethstudio"); got != want {
		t.Fatalf("dataDir %q, quer %q", got, want)
	}
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got, want := dataDir(), filepath.Join(xdg, "bethstudio"); got != want {
		t.Fatalf("dataDir com XDG %q, quer %q", got, want)
	}
}

func TestPonteSideOnLinux(t *testing.T) {
	t.Setenv("WSL_DISTRO_NAME", "")
	if s := ponteDetectSide("", "/home/rodrigo/repo"); s != "wsl" {
		t.Fatalf("lado no Linux: %q", s)
	}
}
