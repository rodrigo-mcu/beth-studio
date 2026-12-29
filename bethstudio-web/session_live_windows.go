package main

import "fmt"

// sessLiveClaudes lê agora os Claudes vivos no Windows e nas distros ligadas. Qualquer lado
// que não dê para ler é erro: sem ele não se sabe se uma sessão está parada.
func sessLiveClaudes() ([]sessClaude, error) {
	win, _, err := apWindowsNodes()
	if err != nil {
		return nil, err
	}
	linux := map[string][]apNode{}
	for _, d := range apRunningDistros() {
		nodes, err := apLinuxNodes(d)
		if err != nil {
			return nil, fmt.Errorf("WSL %s: %w", d, err)
		}
		if len(nodes) == 0 {
			return nil, fmt.Errorf("WSL %s: leitura vazia", d)
		}
		linux[d] = nodes
	}
	return sessClaudes(win, linux), nil
}
