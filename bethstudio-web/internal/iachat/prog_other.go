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
	return func() {
		// o Codex põe cada servidor MCP num grupo próprio: o grupo daqui não os alcança
		kids := progTree(pid)
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		for _, k := range kids {
			_ = syscall.Kill(k, syscall.SIGKILL)
		}
	}, nil
}

// progTree: os descendentes do processo.
func progTree(pid int) []int {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	return progKids(string(out), pid)
}
