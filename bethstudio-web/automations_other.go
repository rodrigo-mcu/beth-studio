//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
)

// runAutoPrecheck: o comando do usuário no sh; a saída é descartada.
func runAutoPrecheck(ctx context.Context, a Automation) (int, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", a.Precheck.Command)
	if st, err := os.Stat(a.Cwd); a.Cwd != "" && err == nil && st.IsDir() {
		cmd.Dir = a.Cwd
	}
	return autoExitCode(cmd.Run())
}
