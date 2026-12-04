//go:build !windows

package main

// Fora do Windows não há ligação: o cliente do terminal e a tarefa em segundo plano do
// Claude seguem outro caminho (sem WEZTERM_PANE nos processos do host).
func defaultBgDeps() bgDeps { return bgDeps{} }
