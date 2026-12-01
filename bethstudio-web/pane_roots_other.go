//go:build !windows

package main

// defaultWindowsShell: fora do Windows a receita não completa terminal desconhecido.
func defaultWindowsShell() string { return "" }
