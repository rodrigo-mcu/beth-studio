package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestWSLTopLive roda a coleta numa distro que JÁ está ligada (só leitura),
// com cada awk que existir nela e, por fim, só com o BusyBox:
//
//	$env:BETHSTUDIO_TEST_WSL_DISTRO='Debian'; go test -run WSLTopLive -v .
func TestWSLTopLive(t *testing.T) {
	distro := os.Getenv("BETHSTUDIO_TEST_WSL_DISTRO")
	if distro == "" {
		t.Skip("defina BETHSTUDIO_TEST_WSL_DISTRO")
	}
	if !slices.Contains(apRunningDistros(), distro) {
		t.Skip("distro parada")
	}
	bb := ""
	for _, c := range []string{"head", "tr", "ls", "cat", "df", "free", "awk"} {
		bb += c + "(){ busybox " + c + ` "$@"; }; `
	}
	for name, run := range map[string][]string{
		"padrão":  {"sh", "-c", wslTopScript},
		"mawk":    {"sh", "-c", `awk(){ mawk "$@"; }; ` + wslTopScript},
		"busybox": {"busybox", "sh", "-c", bb + wslTopScript},
	} {
		var m *wslMeterState
		for i := range 2 {
			if i > 0 {
				time.Sleep(3 * time.Second)
			}
			at := time.Now()
			o, err := runHiddenInput(10*time.Second, m.baseline(), wslProbeOutMax, system32("wsl.exe"), append([]string{"-d", distro, "-e"}, run...)...)
			took := time.Since(at)
			sys, rest := splitWSLProbe(string(o))
			mem, disk, load := parseDistroProbe(sys)
			v := parseWSLProcs(rest)
			if mem == nil || disk == nil || load == nil || !v.Whole || v.CPUs == 0 || len(v.Procs) < 3 || !strings.HasSuffix(string(o), "END\n") {
				t.Fatalf("%s: err=%v mem=%v disk=%v load=%v inteira=%v cpus=%d procs=%d", name, err, mem != nil, disk != nil, load, v.Whole, v.CPUs, len(v.Procs))
			}
			top, progs, next := m.step(v, nil)
			m = next
			cmds, dirs, cpus := 0, 0, 0
			for _, p := range top {
				if p.Cmd != "" {
					cmds++
				}
				if p.Cwd != "" {
					dirs++
				}
				if p.CPU != nil {
					cpus++
				}
			}
			t.Logf("%s, coleta %d: %d ms, %d processos, %d na tela (%d com comando, %d com pasta, %d com CPU), %d somas, saída %d bytes, entrada %d bytes",
				name, i+1, took.Milliseconds(), len(v.Procs), len(top), cmds, dirs, cpus, len(progs), len(o), len(next.baseline()))
			if cmds == 0 || dirs == 0 || (i > 0) != (cpus > 0) {
				t.Errorf("%s: faltou dado", name)
			}
		}
	}
}

// TestWSLSlowStateLive: o caminho do painel (maybeWSL), em duas coletas.
func TestWSLSlowStateLive(t *testing.T) {
	distro := os.Getenv("BETHSTUDIO_TEST_WSL_DISTRO")
	if distro == "" || !slices.Contains(apRunningDistros(), distro) {
		t.Skip("defina BETHSTUDIO_TEST_WSL_DISTRO com uma distro ligada")
	}
	s := &slowState{}
	read := func() WSLDistro {
		s.maybeWSL(true)
		for range 200 {
			time.Sleep(50 * time.Millisecond)
			s.mu.Lock()
			busy, list := s.wslBusy, s.wsl
			s.mu.Unlock()
			if busy {
				continue
			}
			for _, d := range list {
				if d.Name == distro {
					return d
				}
			}
		}
		t.Fatal("a coleta não terminou")
		return WSLDistro{}
	}
	a := read()
	time.Sleep(5100 * time.Millisecond)
	b := read()
	if a.Error != "" || b.Error != "" || len(a.Top) == 0 || a.Top[0].CPU != nil || len(b.Top) == 0 || b.Top[0].CPU == nil || b.Cores == 0 {
		t.Fatalf("erros %q %q, listas %d e %d, núcleos %d", a.Error, b.Error, len(a.Top), len(b.Top), b.Cores)
	}
	sum := 0.0
	for _, p := range b.Top {
		sum += *p.CPU
	}
	t.Logf("%d processos na tela, os mais pesados somam %.1f%% dos %d núcleos", len(b.Top), sum, b.Cores)
}
