package main

import "testing"

func TestPaneFromAncestors(t *testing.T) {
	parents := map[int]int{100: 90, 90: 80, 80: 70, 70: 60} // hook <- claude <- pwsh <- host
	panes := map[int]int{80: 5}                             // só o shell tem WEZTERM_PANE
	parentOf := func(p int) (int, bool) { v, ok := parents[p]; return v, ok }
	paneOf := func(p int) (int, bool) { v, ok := panes[p]; return v, ok }

	if n, ok := paneFromAncestors(100, parentOf, paneOf); !ok || n != 5 {
		t.Fatalf("shell do terminal: %d %v", n, ok)
	}
	// o próprio hook não conta (ele já foi consultado pela variável de ambiente)
	panes = map[int]int{100: 9}
	if _, ok := paneFromAncestors(100, parentOf, paneOf); ok {
		t.Fatal("o hook não é ancestral dele mesmo")
	}
	// o ancestral mais próximo vence
	panes = map[int]int{80: 5, 70: 7}
	if n, _ := paneFromAncestors(100, parentOf, paneOf); n != 5 {
		t.Fatalf("mais próximo: %d", n)
	}
	// sessão em segundo plano: a cadeia acaba (pai morto) sem terminal -> -1
	parents = map[int]int{100: 90, 90: 80}
	panes = map[int]int{}
	if n, ok := paneFromAncestors(100, parentOf, paneOf); ok || n != -1 {
		t.Fatalf("sem terminal: %d %v", n, ok)
	}
	// ciclo e pids de sistema não prendem
	parents = map[int]int{100: 90, 90: 100}
	if _, ok := paneFromAncestors(100, parentOf, paneOf); ok {
		t.Fatal("ciclo")
	}
	parents = map[int]int{100: 4}
	panes = map[int]int{4: 3}
	if _, ok := paneFromAncestors(100, parentOf, paneOf); ok {
		t.Fatal("pid de sistema")
	}
}
