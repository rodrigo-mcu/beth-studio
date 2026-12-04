//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

// runAutoPrecheck: o comando do usuário no cmd, sem janela; a saída é descartada.
func runAutoPrecheck(ctx context.Context, a Automation) (int, error) {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow,
		CmdLine: `cmd.exe /S /C "` + a.Precheck.Command + `"`}
	if d := windowsCwd(a.Cwd); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			cmd.Dir = d
		}
	}
	return autoExitCode(cmd.Run())
}
