package main

// restore.go — recria os terminais de uma receita (pane_specs.go) num host
// novo. A parte de decisão e ordem fica aqui, sem Win32 nem bridge: o spawner
// e o gate do WSL entram por interfaces e são trocados nos testes.
//
// Terminal WSL cuja pasta não existe (o WSL ainda não montou o disco): se a
// distro tem comando de inicialização configurado e ligado, a restauração NÃO
// pergunta: abre um terminal WSL da distro (na home), digita o comando nele,
// espera terminar e só então abre os outros terminais dessa distro. O terminal
// do init fica aberto, como um terminal qualquer (o processo do Rodrigo:
// "inicia um wsl2, dentro desse terminal roda o init-wsl2 e mantém o terminal
// aberto"). O que ainda não tiver pasta NÃO abre: vira pendente
// (restorePending) e a receita o guarda, em vez de abrir na home e perder a
// pasta de trabalho.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// restoreEnv: o que a restauração precisa do mundo de fora.
type restoreEnv interface {
	// Spawn recria um terminal e devolve o id novo. cwd já foi conferido.
	Spawn(ctx context.Context, s paneSpec, cwd string) (newPane int, err error)
	Progress(p restoreProgress)
	// InitConfig: o init configurado para a distro (nome como no spec).
	InitConfig(distro string) (WSLInitCfg, bool)
	// RunInit roda o init num terminal WSL visível e espera terminar, sem
	// perguntar. home: o terminal da receita (WSL na home) que vira o terminal
	// do init; nil abre um terminal novo. O terminal nunca é fechado.
	RunInit(ctx context.Context, distro string, cfg WSLInitCfg, home *paneSpec) initOutcome
	// AskWSLDown: a distro não subiu no prazo; pergunta se tenta de novo e
	// bloqueia até a resposta (ou até ctx acabar). retry=false é "Desistir".
	AskWSLDown(ctx context.Context, distro string, waited time.Duration) (retry bool, err error)
}

// wslReady: o gate do WSL (wsl_ready.go implementa).
type wslReady interface {
	Ensure(ctx context.Context, distro string) error
	WaitDir(ctx context.Context, distro, path string) bool
	DirExists(ctx context.Context, distro, path string) bool
	BootID(ctx context.Context, distro string) string
}

// initOutcome: como terminou o terminal de inicialização.
type initOutcome struct {
	Ran          bool
	ExitCode     int
	Err          string
	ClosedByUser bool
	// TimedOut: o init passou do tempo máximo e o usuário mandou abrir os
	// terminais assim mesmo (a restauração pergunta antes; não abre sozinha).
	TimedOut bool
	// Limit: o tempo máximo que valeu (para o resumo dizer "não terminou em 5 min").
	Limit time.Duration
	// Pane: o terminal do init (0 = não abriu). Fica aberto em qualquer desfecho.
	Pane int
}

// warning: o aviso para o resumo da restauração ("" = nada a avisar). O tempo
// esgotado não vira aviso solto: entra no próprio resumo (restoreResult.NoInit).
func (o initOutcome) warning(distro string) string {
	switch {
	case o.TimedOut:
		return ""
	case o.Err != "":
		return fmt.Sprintf("O init do WSL (%s) falhou: %s", distro, o.Err)
	}
	return ""
}

type restoreProgress struct {
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	Stage   string `json:"stage"` // start | wsl | wsl_down | dirs | init | init_timeout | spawn | done
	Distro  string `json:"distro,omitempty"`
	Message string `json:"message,omitempty"`
	// Missing: as pastas que faltam (estágio init).
	Missing []string `json:"missing,omitempty"`
	// Pane: o terminal do init (estágios init e init_timeout), para "Ver o terminal do init".
	Pane int `json:"pane,omitempty"`
	// TimeoutSec: o tempo máximo do init (estágio init_timeout) ou quanto se
	// esperou a distro subir (estágio wsl_down).
	TimeoutSec int `json:"timeout_sec,omitempty"`
}

// restoreNoInit: a distro cujos terminais abriram sem esperar o init, porque
// ele não terminou no tempo máximo e o usuário mandou abrir assim mesmo.
type restoreNoInit struct {
	Distro     string `json:"distro"`
	TimeoutSec int    `json:"timeout_sec"`
}

type restoreFailure struct {
	PaneID int    `json:"pane_id"`
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
}

// restorePending: terminal WSL que não abriu porque a pasta dele não existe.
type restorePending struct {
	PaneID int    `json:"pane_id"`
	Title  string `json:"title,omitempty"`
	Distro string `json:"distro"`
	Cwd    string `json:"cwd"`
	Keep   bool   `json:"keep,omitempty"` // "Guardar": para de tentar sozinho
	// WSLDown: não abriu porque a distro não subiu (não por falta de pasta).
	WSLDown bool     `json:"wsl_down,omitempty"`
	Spec    paneSpec `json:"-"`
	// OldHost: o host que tinha o terminal; é o HostID da folha encerrada dele no layout.
	OldHost string `json:"-"`
	// Name e Look: o nome de aba e a aparência que o terminal tinha (indexados pelo id antigo,
	// que se perde); voltam para o terminal novo quando ele abre.
	Name *PaneName       `json:"-"`
	Look *PaneAppearance `json:"-"`
}

type restoreResult struct {
	Map      map[int]int // id antigo -> id novo
	Failed   []restoreFailure
	Pending  []restorePending
	Warnings []string
	NoInit   []restoreNoInit
	// InitPanes: terminais abertos para o init que não vieram da receita (ganham o nome de aba do comando).
	InitPanes []restoreInitPane
}

type restoreInitPane struct {
	Pane int
	Name string
}

// initPaneName: o nome de aba do terminal do init ("init-wsl2 --normal" -> "init-wsl2").
func initPaneName(cmd string) string {
	f := strings.Fields(cmd)
	if len(f) == 0 {
		return "init"
	}
	n := f[0]
	if i := strings.LastIndexAny(n, `/\`); i >= 0 && i < len(n)-1 {
		n = n[i+1:]
	}
	return n
}

// initHomeSpec: o terminal da receita que serve de terminal do init: WSL da
// distro, na home, sem ferramenta nem sessão de agente para retomar.
func initHomeSpec(s paneSpec, distro string) bool {
	return s.Kind == "wsl" && strings.EqualFold(s.Distro, distro) && s.Tool == nil && s.Resume == nil &&
		(s.Cwd == "" || s.Cwd == "~")
}

// wslDirSpec: terminal WSL com pasta de trabalho de verdade (a home não depende de montagem).
func wslDirSpec(s paneSpec) bool {
	return s.Kind == "wsl" && s.Distro != "" && s.Cwd != "" && s.Cwd != "~"
}

func dirKey(distro, path string) string { return strings.ToLower(distro) + "|" + path }

// ensureLimitOf: quanto o gate espera a distro subir (60 s se ele não diz).
func ensureLimitOf(gate wslReady) time.Duration {
	if g, ok := gate.(interface{ EnsureLimit() time.Duration }); ok {
		return g.EnsureLimit()
	}
	return wslEnsureTimeout
}

// wslWaitMessage: o texto da faixa enquanto a distro sobe.
func wslWaitMessage(distro string, limit time.Duration) string {
	if limit > wslEnsureTimeout {
		return fmt.Sprintf("Aguardando o WSL (%s)… o Windows acabou de ligar e a primeira subida pode levar até %s.", distro, limitText(limit))
	}
	return fmt.Sprintf("Aguardando o WSL (%s)…", distro)
}

// runRestore recria os terminais na ordem de `Order`, até `parallel` ao mesmo
// tempo. A falha de um terminal (ou de uma distro) não interrompe os outros.
func runRestore(ctx context.Context, specs []paneSpec, env restoreEnv, gate wslReady, parallel int) restoreResult {
	if parallel < 1 {
		parallel = 1
	}
	res := restoreResult{Map: map[int]int{}}
	ordered := append([]paneSpec(nil), specs...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Order < ordered[j].Order })
	// Terminal do "WSL padrão" (sem distro na receita): usa o nome da distro
	// padrão, senão ele pulava a espera do WSL, a conferência das pastas e o
	// init (em 2026-11-29 os terminais abriram sem o disco montado).
	if dg, ok := gate.(interface{ DefaultDistro(context.Context) string }); ok {
		def := ""
		for i := range ordered {
			if ordered[i].Kind != "wsl" || ordered[i].Distro != "" {
				continue
			}
			if def == "" {
				def = dg.DefaultDistro(ctx)
				if def == "" {
					break
				}
			}
			ordered[i].Distro = def
		}
	}
	total := len(ordered)

	var mu sync.Mutex
	done := 0
	report := func(p restoreProgress, advance bool) {
		mu.Lock()
		if advance {
			done++
		}
		p.Total, p.Done = total, done
		// entrega dentro do lock: fora dele, dois terminais podiam entregar o
		// progresso fora de ordem e a barra andava para trás
		env.Progress(p)
		mu.Unlock()
	}
	fail := func(s paneSpec, reason string) {
		mu.Lock()
		res.Failed = append(res.Failed, restoreFailure{PaneID: s.PaneID, Title: s.Title, Reason: reason})
		mu.Unlock()
		report(restoreProgress{Stage: "spawn"}, true)
	}

	report(restoreProgress{Stage: "start"}, false)
	initUsed := map[int]bool{} // terminais da receita que viraram o terminal do init; sob mu

	// 1. cada distro sobe uma vez (as distros conhecidas, na ordem de aparição).
	// A que não sobe no prazo NÃO derruba os terminais dela como falhos: a faixa
	// pergunta "Tentar de novo" ou "Desistir" (2026-12-04: logo depois do boot a
	// Debian não respondeu em 60 s e os 34 terminais WSL sumiram da receita).
	down := map[string]bool{}   // lower(distro): não subiu (ainda); sob mu depois do passo 1
	gaveUp := map[string]bool{} // lower(distro): o usuário desistiu de esperar; sob mu
	var distros []string
	seen := map[string]bool{}
	for _, s := range ordered {
		if s.Kind != "wsl" || s.Distro == "" || seen[strings.ToLower(s.Distro)] {
			continue
		}
		seen[strings.ToLower(s.Distro)] = true
		distros = append(distros, s.Distro)
	}
	for _, d := range distros {
		if ctx.Err() != nil {
			break
		}
		report(restoreProgress{Stage: "wsl", Distro: d, Message: wslWaitMessage(d, ensureLimitOf(gate))}, false)
		if err := gate.Ensure(ctx, d); err != nil && ctx.Err() == nil {
			down[strings.ToLower(d)] = true
		}
	}

	// 2. as pastas de cada distro (uma conferência por pasta)
	okDir := map[string]bool{} // lido pelo ramo que abre terminais e escrito pelo da pergunta: sempre sob mu
	setOK := func(distro, path string, ok bool) {
		mu.Lock()
		okDir[dirKey(distro, path)] = ok
		mu.Unlock()
	}
	dirsOf := func(distro string) []string {
		var out []string
		have := map[string]bool{}
		for _, s := range ordered {
			if wslDirSpec(s) && strings.EqualFold(s.Distro, distro) && !have[s.Cwd] {
				have[s.Cwd] = true
				out = append(out, s.Cwd)
			}
		}
		return out
	}
	// checkDirs confere as pastas e devolve as que faltam. grace: dá uma folga
	// (até 30 s) à VM fria antes de declarar a pasta ausente.
	checkDirs := func(distro string, grace bool) []string {
		var missing []string
		dirs := dirsOf(distro)
		for i, p := range dirs {
			report(restoreProgress{Stage: "dirs", Distro: distro, Message: fmt.Sprintf("Conferindo a pasta %s (%d de %d)…", p, i+1, len(dirs))}, false)
			ok := gate.DirExists(ctx, distro, p)
			setOK(distro, p, ok)
			if !ok {
				missing = append(missing, p)
				// Com init configurado (sem folga), a primeira pasta que falta já
				// basta para perguntar: as outras ficam para depois do init. Antes
				// cada pasta de um disco desmontado esperava até 20 s e a pergunta
				// levava minutos para aparecer (2026-11-29).
				if !grace {
					for _, rest := range dirs[i+1:] {
						setOK(distro, rest, false)
						missing = append(missing, rest)
					}
					break
				}
			}
		}
		if len(missing) == 0 || !grace || ctx.Err() != nil {
			return missing
		}
		gate.WaitDir(ctx, distro, missing[0])
		var still []string
		for _, p := range missing {
			ok := gate.DirExists(ctx, distro, p)
			setOK(distro, p, ok)
			if !ok {
				still = append(still, p)
			}
		}
		return still
	}
	missingOf := map[string][]string{}
	var initNeeded []string
	for _, d := range distros {
		if ctx.Err() != nil {
			break
		}
		if down[strings.ToLower(d)] {
			continue // as pastas dela são conferidas quando (e se) ela subir
		}
		cfg, configured := env.InitConfig(d)
		runs := configured && cfg.Enabled && strings.TrimSpace(cfg.Command) != ""
		m := checkDirs(d, !runs) // com init configurado a pasta ausente já é o sinal: sem folga
		if len(m) == 0 {
			continue
		}
		missingOf[strings.ToLower(d)] = m
		if runs {
			initNeeded = append(initNeeded, d)
		}
	}

	// 3. os terminais
	spawnAll := func(list []paneSpec) {
		sem := make(chan struct{}, parallel)
		var wg sync.WaitGroup
		for _, s := range list {
			if ctx.Err() != nil {
				break
			}
			mu.Lock()
			used := initUsed[s.PaneID]
			mu.Unlock()
			if used { // já abriu como o terminal do init
				continue
			}
			if s.Kind == "wsl" && s.Distro != "" {
				mu.Lock()
				l := strings.ToLower(s.Distro)
				held := gaveUp[l] || down[l]
				if held { // a distro não subiu: o terminal fica guardado, nunca falho
					res.Pending = append(res.Pending, restorePending{PaneID: s.PaneID, Title: s.Title, Distro: s.Distro, Cwd: s.Cwd, Keep: true, WSLDown: true, Spec: s})
				}
				mu.Unlock()
				if held {
					continue
				}
			}
			if wslDirSpec(s) {
				mu.Lock()
				ok := okDir[dirKey(s.Distro, s.Cwd)]
				if !ok {
					res.Pending = append(res.Pending, restorePending{PaneID: s.PaneID, Title: s.Title, Distro: s.Distro, Cwd: s.Cwd, Spec: s})
				}
				mu.Unlock()
				if !ok {
					continue
				}
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(s paneSpec) {
				defer func() { <-sem; wg.Done() }()
				newPane, err := env.Spawn(ctx, s, s.Cwd)
				if err != nil {
					fail(s, err.Error())
					return
				}
				mu.Lock()
				res.Map[s.PaneID] = newPane
				mu.Unlock()
				report(restoreProgress{Stage: "spawn"}, true)
			}(s)
		}
		wg.Wait()
	}

	// waitWSL: a distro não subiu. Pergunta, e a cada "Tentar de novo" roda o
	// Ensure outra vez; true quando ela sobe, false quando o usuário desiste
	// (ou a restauração acaba).
	waitWSL := func(d string) bool {
		l := strings.ToLower(d)
		for {
			if ctx.Err() != nil {
				return false
			}
			limit := ensureLimitOf(gate)
			report(restoreProgress{Stage: "wsl_down", Distro: d, TimeoutSec: int(limit / time.Second)}, false)
			retry, err := env.AskWSLDown(ctx, d, limit)
			if ctx.Err() != nil {
				return false
			}
			if err != nil || !retry {
				mu.Lock()
				gaveUp[l] = true
				n := 0
				for _, s := range ordered {
					if s.Kind == "wsl" && strings.EqualFold(s.Distro, d) {
						n++
					}
				}
				res.Warnings = append(res.Warnings, fmt.Sprintf("O WSL (%s) não subiu; %d %s guardados (Continuar tentando abre quando ele responder).", d, n, map[bool]string{true: "terminal ficou", false: "terminais ficaram"}[n == 1]))
				mu.Unlock()
				return false
			}
			report(restoreProgress{Stage: "wsl", Distro: d, Message: wslWaitMessage(d, limit)}, false)
			if gate.Ensure(ctx, d) == nil {
				mu.Lock()
				delete(down, l)
				mu.Unlock()
				return true
			}
		}
	}
	// runInit: o init de uma distro com pasta faltando, SEM perguntar (2026-12-04:
	// a pergunta ficou mais de 20 min sem resposta e os 34 terminais WSL não
	// abriram). O terminal do init é um terminal WSL da receita na home, se houver
	// (assim ele não se multiplica a cada reinício); senão, um terminal novo. Ele
	// fica aberto em qualquer desfecho.
	runInit := func(d string) {
		cfg, _ := env.InitConfig(d)
		var home *paneSpec
		for i := range ordered {
			if initHomeSpec(ordered[i], d) {
				h := ordered[i]
				home = &h
				break
			}
		}
		report(restoreProgress{Stage: "init", Distro: d, Missing: missingOf[strings.ToLower(d)], Message: fmt.Sprintf("Executando o init do WSL (%s)…", d)}, false)
		out := env.RunInit(ctx, d, cfg, home)
		if out.Pane > 0 {
			mu.Lock()
			if home != nil {
				initUsed[home.PaneID] = true
				res.Map[home.PaneID] = out.Pane
			} else {
				res.InitPanes = append(res.InitPanes, restoreInitPane{Pane: out.Pane, Name: initPaneName(cfg.Command)})
			}
			mu.Unlock()
			if home != nil {
				report(restoreProgress{Stage: "spawn"}, true)
			}
		}
		mu.Lock()
		if w := out.warning(d); w != "" {
			res.Warnings = append(res.Warnings, w)
		}
		if out.TimedOut {
			res.NoInit = append(res.NoInit, restoreNoInit{Distro: d, TimeoutSec: int(out.Limit / time.Second)})
		}
		mu.Unlock()
		checkDirs(d, true) // o init costuma montar o disco: reconfere com folga
	}

	if len(initNeeded) == 0 && len(down) == 0 {
		spawnAll(ordered) // caminho comum: tudo em ordem, como sempre
	} else {
		blocked := map[string]bool{}
		for _, d := range initNeeded {
			blocked[strings.ToLower(d)] = true
		}
		for l := range down {
			blocked[l] = true
		}
		runsInit := map[string]bool{}
		for _, d := range initNeeded {
			runsInit[strings.ToLower(d)] = true
		}
		var early, late []paneSpec
		for _, s := range ordered {
			if s.Kind == "wsl" && blocked[strings.ToLower(s.Distro)] {
				late = append(late, s)
			} else {
				early = append(early, s)
			}
		}
		// o que não depende do init nem do WSL abre já, sem esperar
		var wg sync.WaitGroup
		wg.Add(1)
		go func() { defer wg.Done(); spawnAll(early) }()
		for _, d := range distros {
			if ctx.Err() != nil {
				break
			}
			l := strings.ToLower(d)
			if !blocked[l] {
				continue
			}
			mu.Lock()
			isDown := down[l]
			mu.Unlock()
			if isDown {
				if !waitWSL(d) {
					continue
				}
				// subiu: as pastas e, se faltar alguma, o init, como sempre
				cfg, configured := env.InitConfig(d)
				runs := configured && cfg.Enabled && strings.TrimSpace(cfg.Command) != ""
				m := checkDirs(d, !runs)
				if len(m) == 0 || !runs {
					continue
				}
				missingOf[l] = m
				runsInit[l] = true
			}
			if runsInit[l] {
				runInit(d)
			}
		}
		spawnAll(late)
		wg.Wait()
	}
	if ctx.Err() != nil {
		// o tempo do job acabou (ninguém respondeu, o init demorou demais) ou o
		// Studio vai sair: o que não abriu não pode sumir da receita; fica pendente
		mu.Lock()
		handled := map[int]bool{}
		for id := range res.Map {
			handled[id] = true
		}
		for _, f := range res.Failed {
			handled[f.PaneID] = true
		}
		for _, p := range res.Pending {
			handled[p.PaneID] = true
		}
		for _, s := range ordered {
			if !handled[s.PaneID] {
				wslDown := s.Kind == "wsl" && down[strings.ToLower(s.Distro)]
				res.Pending = append(res.Pending, restorePending{PaneID: s.PaneID, Title: s.Title, Distro: s.Distro, Cwd: s.Cwd, WSLDown: wslDown, Spec: s})
			}
		}
		mu.Unlock()
	} else {
		report(restoreProgress{Stage: "done"}, false)
	}
	return res
}
