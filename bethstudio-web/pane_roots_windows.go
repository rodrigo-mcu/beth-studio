//go:build windows

package main

import (
	"os/exec"
	"sync"

	"golang.org/x/sys/windows"
)

// rootArgv: o programa raiz de um terminal. A linha de comando inteira só onde ela diz
// mais que o nome (a distro do WSL, o perfil do bethstudio-tool); dos outros, só o
// executável, que é o que vai para o tipo.
func rootArgv(n apNode, p *procInfo) []string {
	if p == nil {
		return nil
	}
	switch n.Name {
	case "wsl", "bethstudio-tool":
		if argv, err := windows.DecomposeCommandLine(apCmdline(p)); err == nil && len(argv) > 0 {
			return argv
		}
	case "bash", "sh": // o Git Bash se reconhece pela pasta
		if img, h, err := processImage(p.PID); err == nil {
			windows.CloseHandle(h)
			return []string{img}
		}
	}
	return []string{n.Name + ".exe"}
}

// defaultWindowsShell: PowerShell 7 se houver, senão o do Windows.
var defaultWindowsShell = sync.OnceValue(func() string {
	if _, err := exec.LookPath("pwsh.exe"); err == nil {
		return "pwsh"
	}
	return "powershell"
})
