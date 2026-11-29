//go:build !windows

package tunel

import "os/exec"

func ajustarProcesso(*exec.Cmd) {}

func prender(*exec.Cmd) (func(), error) { return func() {}, nil }
