//go:build !windows

package main

import "os/exec"

// Só há pacote testado para o Windows: nos outros sistemas a opção não aparece (kokoro.go).
const kokoroSupported = false

func hideKokoroWindow(*exec.Cmd) {}

func kokoroArgText(text string) (string, error) { return text, nil }
