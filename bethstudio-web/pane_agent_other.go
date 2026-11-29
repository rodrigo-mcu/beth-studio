//go:build !windows && !darwin

package main

import "errors"

func agentAlive(paneAgentUse) bool { return false }

func agentKill(paneAgentUse) error { return errors.New("só no Windows e no Mac") }
