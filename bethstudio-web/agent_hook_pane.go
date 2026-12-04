package main

// agent_hook_pane.go — o terminal do hook quando WEZTERM_PANE não chegou ao hook.
//
// O hook herda o ambiente do Claude. Se o Claude (ou quem o abriu) tirou WEZTERM_PANE, o
// registro saía com pane -1 e o terminal ficava com a sessão antiga. O shell do terminal
// ainda tem a variável: sobe a cadeia de processos pais do hook e usa a primeira que a tem.
// Sem ancestral com a variável (sessão em segundo plano do daemon do Claude, sem terminal),
// continua -1: nada de chute.

const hookMaxAncestors = 24

// paneFromAncestors sobe de `start` (o processo do hook) pelos pais. parentOf devolve o
// pai (ok=false quando acabou, morreu ou o pid foi reciclado); paneOf lê WEZTERM_PANE do
// processo.
func paneFromAncestors(start int, parentOf func(pid int) (int, bool), paneOf func(pid int) (int, bool)) (int, bool) {
	seen := map[int]bool{start: true}
	pid := start
	for i := 0; i < hookMaxAncestors; i++ {
		parent, ok := parentOf(pid)
		if !ok || parent <= 4 || seen[parent] {
			return -1, false
		}
		seen[parent] = true
		if n, ok := paneOf(parent); ok && n >= 0 {
			return n, true
		}
		pid = parent
	}
	return -1, false
}
