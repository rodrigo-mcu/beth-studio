//go:build !windows

package iachat

import (
	"os/exec"
	"syscall"
)

// progHide: um grupo próprio, para encerrar o programa com o que ele abriu.
func progHide(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// progTether: se o Studio cair, a entrada do programa fecha e ele termina sozinho.
func progTether(cmd *exec.Cmd) (kill func(), err error) {
	pid := cmd.Process.Pid
	return func() { _ = syscall.Kill(-pid, syscall.SIGKILL) }, nil
}
