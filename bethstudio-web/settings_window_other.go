//go:build !windows

package main

import "errors"

// Fora do Windows a caixa de Configurações fica dentro do Studio (a página não mostra o botão).
func launchSettingsWindow(*server, string, func(failed bool)) (termProc, error) {
	return nil, errors.New("a janela separada de Configurações existe só no Windows")
}

func frontStudioWindow() {}

func runSettingsMode(bool) { fatal("a janela separada de Configurações existe só no Windows") }
