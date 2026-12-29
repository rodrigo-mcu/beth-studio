//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

func ocHelperCmd(string) (*exec.Cmd, error) { return nil, errors.New("só no Windows") }
