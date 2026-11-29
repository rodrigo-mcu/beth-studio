//go:build darwin

package main

// pane_agent_darwin.go — o agente de um terminal ainda roda? (pane_clear.go)

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func agentAlive(a paneAgentUse) bool {
	if a.PID <= 1 {
		return false
	}
	if unix.Kill(a.PID, 0) != nil {
		return false
	}
	// confere que é o mesmo processo (PID reciclado não conta)
	nodes, err := apDarwinNodes()
	if err != nil {
		return true
	}
	for _, n := range nodes {
		if n.PID == a.PID {
			return apAbs(n.Start-a.Start) <= 3
		}
	}
	return false
}

func agentKill(a paneAgentUse) error {
	if a.PID <= 1 || a.PID == os.Getpid() {
		return errors.New("processo inválido")
	}
	if !agentAlive(a) {
		return nil
	}
	_ = unix.Kill(a.PID, unix.SIGTERM)
	time.Sleep(2 * time.Second)
	if agentAlive(a) {
		return unix.Kill(a.PID, unix.SIGKILL)
	}
	return nil
}
