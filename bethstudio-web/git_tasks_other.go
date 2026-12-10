//go:build !windows

package main

import "os/exec"

func setTaskCmdLine(*exec.Cmd, string) {}
