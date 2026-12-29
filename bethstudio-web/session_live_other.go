//go:build !windows

package main

// No Mac a leitura de processos não diz a sessão de cada Claude: a busca não mostra o estado
// e não apaga.
var sessLiveClaudes func() ([]sessClaude, error)
