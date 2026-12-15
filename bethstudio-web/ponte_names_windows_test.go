package main

import (
	"strings"
	"testing"
)

func TestWSLDistroFromPathAndDirs(t *testing.T) {
	for in, want := range map[string]string{
		`\\wsl.localhost\Debian\home\rodrigo`: "Debian",
		`\\wsl$\Ubuntu-22.04\root`:            "Ubuntu-22.04",
		`//wsl.localhost/Debian/mnt/x`:        "Debian",
		`C:\mcu\repo`:                         "",
		``:                                    "",
	} {
		if got := wslDistroFromPath(in); got != want {
			t.Errorf("%q -> %q, quer %q", in, got, want)
		}
	}
	t.Setenv("WSL_DISTRO_NAME", "")
	if d := claudeSessionDirs("wsl", `C:\sem\distro`); d != nil {
		t.Fatalf("sem distro não pode chutar pasta: %v", d)
	}
	d := claudeSessionDirs("wsl", `\\wsl.localhost\Debian\mnt\kingston`)
	if len(d) == 0 || !strings.HasPrefix(d[len(d)-1], `\\wsl.localhost\Debian\root`) {
		t.Fatalf("pastas do WSL: %v", d)
	}
	if d := claudeSessionDirs("wsl", `\\wsl.localhost\De bian;x\a`); d != nil && len(d) > 0 {
		for _, p := range d {
			if strings.Contains(p, ";") {
				t.Fatalf("distro com caracteres estranhos aceita: %v", d)
			}
		}
	}
}

