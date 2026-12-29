//go:build !windows

package main

import (
	"context"
	"os/exec"
	"path/filepath"
)

func cstCmdExe(ctx context.Context, cmd string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", cmd)
}

func cstFinalPath(p string) (string, error) { return filepath.EvalSymlinks(p) }
