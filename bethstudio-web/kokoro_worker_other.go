//go:build !windows

package main

import "os/exec"

// Só há pacote testado para o Windows: nos outros sistemas a opção não aparece (kokoro.go).
const kokoroSupported = false

func runKokoroWorker(string) int { return 1 }

func hideKokoroWindow(*exec.Cmd) {}
