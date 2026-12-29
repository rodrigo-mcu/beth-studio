package main

// restore_wsl_lost.go — o WSL caiu, o host não. Os terminais WSL fecham juntos
// e, antes, a receita passava a valer sem eles em 2 s: ninguém os recriava
// (a restauração só roda quando o host inteiro é novo).
//
// Agora, quando terminais WSL somem de uma vez da lista, o coordenador segura a
// gravação da receita e confere se o WSL caiu de verdade (a distro parou, ou
// subiu de novo há menos de 3 min). Se caiu, guarda a receita desses terminais
// e pergunta na faixa da restauração: "reabrir e retomar as sessões?". Ao
// reabrir, a mesma restauração de sempre liga o WSL, pergunta pelo init
// (init-wsl2), recria só esses terminais e retoma as sessões dos agentes.
// Fechar abas de propósito não conta: o WSL continua no ar.

import (
	"log"
	"strconv"
	"time"
)

// wslLost é guardado em restoreCoordinator (campos em restore_coord.go).
type wslLostState struct {
	prevWSL  map[int]bool // terminais WSL da última lista
	checking bool         // conferindo se o WSL caiu
	pending  []paneSpec   // receita dos terminais perdidos, esperando a resposta
	// late: os que sumiram enquanto o Studio conferia o WSL. Numa queda os terminais
	// fecham em várias listas seguidas (em 2026-12-15, 35 em 0,2 s) e só os da primeira
	// entravam na receita guardada.
	late     []paneSpec
	distro   string
	lastList []byte
	host     string
	planned  time.Time // reinício do WSL pedido pelo Studio (memória): reabre sem perguntar
	// quedaFile: a cópia em disco da receita guardada (quedas-wsl/), para o comando
	// `restaurar` e a página de início acharem mesmo depois de "não reabrir"
	quedaFile string
	// plannedMode: o que fazer com a queda pedida (painel do WSL, wsl_panel.go)
	plannedMode wslPlanMode
}

// planWSLRestart: a próxima queda do WSL (nos próximos 2 min) foi pedida.
func (c *restoreCoordinator) planWSLRestart() {
	c.mu.Lock()
	c.wsl.planned = c.d.now()
	c.wsl.plannedMode = wslPlanReopen
	c.mu.Unlock()
}

// planWSLStop: a próxima queda (nos próximos 2 min) foi pedida no painel do WSL:
// reabrir sozinho, guardar e perguntar, ou descartar os terminais.
func (c *restoreCoordinator) planWSLStop(mode wslPlanMode) {
	c.mu.Lock()
	c.wsl.planned = c.d.now()
	c.wsl.plannedMode = mode
	c.mu.Unlock()
}

func (c *restoreCoordinator) cancelWSLRestart() {
	c.mu.Lock()
	c.wsl.planned = time.Time{}
	c.mu.Unlock()
}

// wslWatch: chamado a cada lista (host conhecido, sem restauração). Devolve
// true quando a gravação da receita deve esperar.
func (c *restoreCoordinator) wslWatch(list []byte, host string) bool {
	if c.d.wslCrashed == nil {
		return false
	}
	cur := map[int]bool{}
	for _, p := range panesFromList(list) {
		if p.Kind == "wsl" {
			cur[p.ID] = true
		}
	}
	c.mu.Lock()
	w := &c.wsl
	w.lastList, w.host = append([]byte(nil), list...), host
	var gone []int
	for id := range w.prevWSL {
		if !cur[id] {
			gone = append(gone, id)
		}
	}
	if w.checking || w.pending != nil {
		// a receita ainda não foi regravada: os que somem agora também vão para a receita guardada
		late := c.lostSpecs(gone)
		if w.checking {
			w.late = append(w.late, late...)
		} else {
			w.pending = append(w.pending, late...)
		}
		w.prevWSL = cur
		grew := !w.checking && len(late) > 0
		c.mu.Unlock()
		if grew {
			c.saveQuedaNow()
		}
		return true
	}
	w.prevWSL = cur
	if len(gone) == 0 {
		c.mu.Unlock()
		return false
	}
	lost := c.lostSpecs(gone)
	if len(lost) == 0 {
		c.mu.Unlock()
		return false
	}
	w.checking, w.late = true, nil
	c.mu.Unlock()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		distro, crashed := c.d.wslCrashed(lost)
		c.mu.Lock()
		w.checking = false
		lost = append(lost, w.late...)
		w.late = nil
		if !crashed {
			list, host := w.lastList, w.host
			c.mu.Unlock()
			c.scheduleSave(list, host, countPanes(list)) // fechou de propósito: grava normalmente
			return
		}
		w.pending, w.distro = lost, distro
		planned := !w.planned.IsZero() && c.d.now().Sub(w.planned) < 2*time.Minute
		mode := w.plannedMode
		w.planned, w.plannedMode = time.Time{}, wslPlanReopen
		c.mu.Unlock()
		c.saveQuedaNow()
		log.Printf("restore: o WSL %s caiu; %d terminais fecharam", distro, len(lost))
		lifeLog("o WSL " + distro + " caiu; " + strconv.Itoa(len(lost)) + " terminais WSL fecharam; a receita deles foi guardada")
		if planned && mode == wslPlanDiscard {
			c.discardWSL() // "não reabrir" no painel do WSL
			return
		}
		if planned && mode == wslPlanAsk {
			// parou de propósito: não religa sozinho (nem com "reabrir sozinho" ligado)
			if c.d.askReopen != nil {
				c.d.askReopen(distro, len(lost))
			}
			return
		}
		if planned || (c.d.wslAuto != nil && c.d.wslAuto()) {
			if c.reopenLost(false, planned) { // "reabrir sozinho" não é pedido da pessoa
				return
			}
			// a vez está ocupada: pergunta na faixa em vez de perder os terminais
		}
		if c.d.askReopen != nil {
			c.d.askReopen(distro, len(lost))
		}
	}()
	return true
}

// lostSpecs: as receitas WSL dos terminais que sumiram (receita gravada antes da queda).
// Chamado com c.mu.
func (c *restoreCoordinator) lostSpecs(gone []int) []paneSpec {
	if len(gone) == 0 {
		return nil
	}
	file, ok := c.d.loadSpecs()
	if !ok {
		return nil
	}
	var lost []paneSpec
	for _, s := range file.Specs {
		for _, id := range gone {
			if s.PaneID == id && s.Kind == "wsl" {
				lost = append(lost, s)
			}
		}
	}
	return lost
}

// reopenWSL: recria os terminais WSL perdidos (resposta "reabrir").
func (c *restoreCoordinator) reopenWSL() bool { return c.reopenWSLOpt(false) }

// reopenWSLOpt: reopenWSL com "retomar as sessões sozinho" (comando `restaurar --retomar`).
func (c *restoreCoordinator) reopenWSLOpt(retomar bool) bool { return c.reopenLost(retomar, true) }

// reopenLost: asked = a pessoa pediu (specsFile.Asked).
func (c *restoreCoordinator) reopenLost(retomar, asked bool) bool {
	c.mu.Lock()
	lost := c.wsl.pending
	if len(lost) == 0 || c.running {
		c.mu.Unlock()
		return false // ocupado (outra restauração ou "Abrir grupo"): os terminais continuam guardados
	}
	c.wsl.pending = nil
	c.wsl.quedaFile = ""
	c.running = true
	host := c.wsl.host
	c.wsl.prevWSL = nil // a próxima lista recomeça a conta (os ids antigos já foram tratados)
	c.mu.Unlock()
	// KeepLayout: o host continua em uso; só os terminais WSL voltam (com o nome e o
	// lugar na aba de cada um: restore_identity.go) e os outros ficam como estão
	file := specsFile{Version: specsVersion, SavedAt: c.d.now().Format(time.RFC3339), HostID: host, Specs: lost, KeepLayout: true, Retomar: retomar, Asked: asked}
	c.d.freeze(true)
	if c.d.saveMarker != nil {
		_ = c.d.saveMarker(file)
	}
	lifeLog("reabrindo os " + strconv.Itoa(len(lost)) + " terminais WSL depois da queda do WSL")
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.d.start(file)
	}()
	return true
}

// discardWSL: "não reabrir": a receita volta a ser gravada sem eles.
func (c *restoreCoordinator) discardWSL() {
	c.mu.Lock()
	c.wsl.pending = nil
	c.wsl.quedaFile = ""
	list, host := c.wsl.lastList, c.wsl.host
	c.mu.Unlock()
	lifeLog("terminais WSL perdidos descartados pelo usuário")
	if list != nil {
		c.scheduleSave(list, host, countPanes(list))
	}
}

// saveQuedaNow grava (ou regrava) a receita dos terminais perdidos em quedas-wsl/.
func (c *restoreCoordinator) saveQuedaNow() {
	if c.d.saveQueda == nil {
		return
	}
	c.mu.Lock()
	w := &c.wsl
	if len(w.pending) == 0 {
		c.mu.Unlock()
		return
	}
	file := specsFile{Version: specsVersion, SavedAt: c.d.now().Format(time.RFC3339), HostID: w.host, Specs: append([]paneSpec(nil), w.pending...)}
	distro, prev := w.distro, w.quedaFile
	c.mu.Unlock()
	if prev != "" {
		if err := saveSpecs(prev, file); err == nil {
			return
		}
	}
	p := c.d.saveQueda(distro, file)
	c.mu.Lock()
	w.quedaFile = p
	c.mu.Unlock()
}

// pendingWSL: a queda do WSL ainda sem resposta (distro e quantos terminais).
func (c *restoreCoordinator) pendingWSL() (string, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wsl.distro, len(c.wsl.pending)
}

// wslPendingCopy: os terminais da queda sem resposta (o comando `restaurar`).
func (c *restoreCoordinator) wslPendingCopy() (distro, host string, specs []paneSpec) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wsl.distro, c.wsl.host, append([]paneSpec(nil), c.wsl.pending...)
}

// takeWSLPending: o comando `restaurar` vai recriar a queda em lotes; a pergunta sai.
func (c *restoreCoordinator) takeWSLPending() {
	c.mu.Lock()
	c.wsl.pending = nil
	c.wsl.prevWSL = nil
	c.wsl.quedaFile = ""
	c.mu.Unlock()
}
