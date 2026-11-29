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
	distro   string
	lastList []byte
	host     string
	planned  time.Time // reinício do WSL pedido pelo Studio (memória): reabre sem perguntar
}

// planWSLRestart: a próxima queda do WSL (nos próximos 2 min) foi pedida.
func (c *restoreCoordinator) planWSLRestart() {
	c.mu.Lock()
	c.wsl.planned = c.d.now()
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
	if w.checking || w.pending != nil {
		w.prevWSL = cur
		c.mu.Unlock()
		return true
	}
	var gone []int
	for id := range w.prevWSL {
		if !cur[id] {
			gone = append(gone, id)
		}
	}
	w.prevWSL = cur
	if len(gone) == 0 {
		c.mu.Unlock()
		return false
	}
	file, ok := c.d.loadSpecs()
	var lost []paneSpec
	if ok {
		for _, s := range file.Specs {
			for _, id := range gone {
				if s.PaneID == id && s.Kind == "wsl" {
					lost = append(lost, s)
				}
			}
		}
	}
	if len(lost) == 0 {
		c.mu.Unlock()
		return false
	}
	w.checking = true
	c.mu.Unlock()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		distro, crashed := c.d.wslCrashed(lost)
		c.mu.Lock()
		w.checking = false
		if !crashed {
			list, host := w.lastList, w.host
			c.mu.Unlock()
			c.scheduleSave(list, host, countPanes(list)) // fechou de propósito: grava normalmente
			return
		}
		w.pending, w.distro = lost, distro
		planned := !w.planned.IsZero() && c.d.now().Sub(w.planned) < 2*time.Minute
		w.planned = time.Time{}
		c.mu.Unlock()
		log.Printf("restore: o WSL %s caiu; %d terminais fecharam", distro, len(lost))
		lifeLog("o WSL " + distro + " caiu; " + strconv.Itoa(len(lost)) + " terminais WSL fecharam; a receita deles foi guardada")
		if planned || (c.d.wslAuto != nil && c.d.wslAuto()) {
			c.reopenWSL()
			return
		}
		if c.d.askReopen != nil {
			c.d.askReopen(distro, len(lost))
		}
	}()
	return true
}

// reopenWSL: recria os terminais WSL perdidos (resposta "reabrir").
func (c *restoreCoordinator) reopenWSL() bool {
	c.mu.Lock()
	lost := c.wsl.pending
	c.wsl.pending = nil
	if len(lost) == 0 || c.running {
		c.mu.Unlock()
		return false
	}
	c.running = true
	host := c.wsl.host
	c.wsl.prevWSL = nil // a próxima lista recomeça a conta (os ids antigos já foram tratados)
	c.mu.Unlock()
	file := specsFile{Version: specsVersion, SavedAt: c.d.now().Format(time.RFC3339), HostID: host, Specs: lost}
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
	list, host := c.wsl.lastList, c.wsl.host
	c.mu.Unlock()
	lifeLog("terminais WSL perdidos descartados pelo usuário")
	if list != nil {
		c.scheduleSave(list, host, countPanes(list))
	}
}
