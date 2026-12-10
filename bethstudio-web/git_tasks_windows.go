//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// setTaskCmdLine: a linha do cmd.exe exatamente como escrita (o script do
// usuário tem aspas próprias), sem janela.
func setTaskCmdLine(cmd *exec.Cmd, line string) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow, CmdLine: line}
}
