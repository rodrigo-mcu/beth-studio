package main

// pane_roots.go — o programa com que cada terminal foi aberto, visto no próprio
// processo, para o tipo do terminal e a receita da restauração.
//
// Terminal aberto pela CLI (`bethstudio.exe cli spawn`) não passa pelo Studio: o tipo
// vinha só do título, e o Claude troca o título. O terminal virava "unknown" e ficava
// fora da pane-specs.json (terminais 10 e 33 em 2026-12-01). O filho direto do host é o
// shell do terminal (WEZTERM_PANE no ambiente dele): não muda enquanto o terminal
// existe. Vem da leitura de processos que já roda a cada 15 s (scanProcesses); funciona
// com qualquer host, também o que já estava aberto.

import (
	"reflect"
	"sync"
)

type paneRootStore struct {
	mu   sync.Mutex
	host string
	m    map[int][]string // nunca alterado depois de publicado
}

var paneRoots paneRootStore

// get: terminal -> linha de comando do programa raiz, só do host `host`.
func (s *paneRootStore) get(host string) map[int][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if host == "" || s.host != host {
		return nil
	}
	return s.m
}

// note junta o que foi visto agora (o número de um terminal não se repete no mesmo
// host). Devolve se algo mudou.
func (s *paneRootStore) note(host string, seen map[int][]string) bool {
	if host == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[int][]string{}
	if s.host == host {
		for k, v := range s.m {
			next[k] = v
		}
	}
	for k, v := range seen {
		next[k] = v
	}
	if s.host == host && reflect.DeepEqual(next, s.m) {
		return false
	}
	s.host, s.m = host, next
	return true
}

// rootPrograms acha, na leitura de processos, o programa raiz de cada terminal.
// argv: a linha de comando de um processo raiz.
func rootPrograms(nodes []apNode, at func(cur, parent apNode, hasParent bool) (int, bool, bool), argv func(apNode) []string) map[int][]string {
	byPID := make(map[int]apNode, len(nodes))
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	out := map[int][]string{}
	start := map[int]int64{}
	for _, n := range nodes {
		if n.Name == "conhost" || n.Name == "openconsole" {
			continue
		}
		parent, ok := byPID[n.PPID]
		if ok && (parent.PID == n.PID || parent.Start > n.Start+2) {
			continue // PID reciclado
		}
		pane, found, _ := at(n, parent, ok)
		if !found {
			continue
		}
		if t, dup := start[pane]; dup && t <= n.Start {
			continue // o mais antigo é o shell
		}
		if a := argv(n); len(a) > 0 {
			out[pane], start[pane] = a, n.Start
		}
	}
	return out
}

// paneArgv: pane-commands.json e, por cima, o programa raiz. O arquivo é da janela
// antiga, sem conferência do host em execução: só completa (a distro do WSL).
func paneArgv(gui, roots map[int][]string) map[int][]string {
	if len(roots) == 0 {
		return gui
	}
	out := make(map[int][]string, len(gui)+len(roots))
	for k, v := range gui {
		out[k] = v
	}
	for k, v := range roots {
		if g := out[k]; len(g) > 1 && len(v) == 1 && exeBase(g[0]) == exeBase(v[0]) {
			continue
		}
		out[k] = v
	}
	return out
}

// enrichNow: enrichList com tudo o que se sabe agora dos terminais.
func enrichNow(list []byte) []byte {
	return enrichList(list, paneArgv(guiCommands.get(dataDir()), paneRoots.get(settings.hostID())), settings.spawnedMap())
}

// specFallback: o que fazer com um terminal de tipo desconhecido na receita.
type specFallback struct {
	winShell string              // shell padrão do Windows; vazio = não completa (Mac, Linux)
	prev     map[int]paneSpec    // receita anterior deste mesmo host
	agents   map[int]agentRecord // sessões de agente por terminal
}

// spec: a receita de um terminal que o tipo não resolve. "other" (um programa que não é
// shell) só entra quando há sessão de agente nele: volta como shell, com a retomada.
func (f *specFallback) spec(id int, kind, title, cwd string) (paneSpec, bool) {
	if f == nil || f.winShell == "" || (kind != "unknown" && kind != "other") {
		return paneSpec{}, false
	}
	rec, agent := f.agents[id]
	s := paneSpec{PaneID: id, Title: title}
	if kind == "unknown" {
		if p, ok := f.prev[id]; ok && p.ShellID != "" && p.Tool == nil && (p.Kind == "wsl" || windowsShells[p.Kind] != "") {
			s.ShellID, s.Kind, s.Distro, s.Cwd = p.ShellID, p.Kind, p.Distro, p.Cwd
		}
	}
	if s.Kind == "" {
		if kind == "other" && !agent {
			return paneSpec{}, false
		}
		if agent && rec.Side == "wsl" {
			s.ShellID, s.Kind = "wsl.default", "wsl"
		} else {
			s.ShellID, s.Kind = f.winShell, f.winShell
		}
		if agent {
			s.Cwd = rec.Cwd
		}
	}
	now := ""
	if s.Kind == "wsl" {
		now = wslLinuxCwd(cwd)
	} else {
		now = windowsCwd(cwd)
	}
	if now != "" {
		s.Cwd = now
	}
	return s, true
}

// agentsByPane: as sessões com terminal, a mais recente de cada um.
func agentsByPane(recs []agentRecord) map[int]agentRecord {
	out := map[int]agentRecord{}
	for _, r := range recs {
		if r.Pane < 0 {
			continue
		}
		if old, ok := out[r.Pane]; !ok || r.At >= old.At {
			out[r.Pane] = r
		}
	}
	return out
}

// previousSpecs: a receita gravada, se for do host em execução.
func previousSpecs(host string) map[int]paneSpec {
	f, ok := loadSpecs(specsPath())
	if !ok || host == "" || f.HostID != host {
		return nil
	}
	out := make(map[int]paneSpec, len(f.Specs))
	for _, s := range f.Specs {
		if s.OrigPane == 0 && s.OrigHost == "" { // pendente de outra restauração: o número não é de um terminal
			out[s.PaneID] = s
		}
	}
	return out
}
