package main

// restore_saved.go — a lista de terminais de OUTRO host nunca é sobrescrita sem cópia.
//
// A restauração automática (restore_coord.go) só roda quando o host novo está vazio. Se
// ele já tem terminais quando a receita do host anterior é lida (a pessoa abriu um antes,
// ou a receita só voltou a ser legível pela cópia .bak), a gravação seguinte do Studio
// trocava a lista antiga pela do host novo e os terminais de antes se perdiam (2026-12-01,
// depois de o PC travar e reiniciar). Agora a receita antiga é guardada em
// pane-specs.<host>.json e a faixa da restauração pergunta se recria os terminais que
// faltam, do mesmo jeito que depois de uma queda do host.

import (
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"time"
)

// savedState fica no restoreCoordinator.
type savedState struct {
	seen  map[string]bool // hosts cuja receita já foi tratada neste processo
	host  string          // host da receita oferecida
	specs []paneSpec      // terminais que faltam, esperando a resposta
}

// markSeen: true só na primeira vez para esse host. Com o lock do coordenador.
func (s *savedState) markSeen(host string) bool {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if s.seen[host] {
		return false
	}
	s.seen[host] = true
	return true
}

var unsafeHostRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// archivedSpecsPath: pane-specs.<host>.json ao lado da receita.
func archivedSpecsPath(dir, host string) string {
	return filepath.Join(dir, "pane-specs."+unsafeHostRe.ReplaceAllString(host, "_")+".json")
}

// checkSaved: chamado a cada lista quando não há restauração. A receita é de outro host,
// não está vazia e não vai ser restaurada sozinha: guarda uma cópia (antes de a gravação
// normal a substituir) e, se ainda é recente e faltam terminais, pergunta.
func (c *restoreCoordinator) checkSaved(file specsFile, have bool, host string, panes int, list []byte) {
	if !have || host == "" || file.HostID == "" || file.HostID == host || len(file.Specs) == 0 {
		return
	}
	c.mu.Lock()
	first := c.saved.markSeen(file.HostID)
	c.mu.Unlock()
	if !first {
		return
	}
	if c.d.archiveSpecs != nil {
		if err := c.d.archiveSpecs(file); err != nil {
			log.Printf("restore: não guardei a receita do host %s: %v", file.HostID, err)
		}
	}
	if !recentSpecs(file, c.d.now()) || c.d.askSaved == nil {
		eventsLog.note("studio", "RESTAURA decisao=nao_oferecer motivo=receita_antiga receita_de=%s terminais=%d salva=%s (copia guardada)", file.HostID, len(file.Specs), orDash(file.SavedAt))
		lifeLog(fmt.Sprintf("receita do host anterior %s (%d terminais) guardada à parte; antiga demais para oferecer", file.HostID, len(file.Specs)))
		return
	}
	var have2 []paneSpec
	if panes > 0 {
		have2 = c.d.buildSpecs(list)
	}
	missing := missingSpecs(file.Specs, have2)
	if len(missing) == 0 {
		eventsLog.note("studio", "RESTAURA decisao=nao_oferecer motivo=nada_falta receita_de=%s terminais=%d", file.HostID, len(file.Specs))
		return
	}
	eventsLog.note("studio", "RESTAURA decisao=oferecer receita_de=%s terminais=%d faltam=%d no_host=%d", file.HostID, len(file.Specs), len(missing), panes)
	c.mu.Lock()
	c.saved.host, c.saved.specs = file.HostID, missing
	c.mu.Unlock()
	log.Printf("restore: receita do host %s com %d terminais que faltam; perguntando", file.HostID, len(missing))
	lifeLog(fmt.Sprintf("host novo já tinha %d terminais; a receita do host anterior %s (%d terminais) foi guardada e a faixa oferece recriar os %d que faltam", panes, file.HostID, len(file.Specs), len(missing)))
	c.d.askSaved(len(missing), file.HostID)
}

// restoreSaved: resposta "Restaurar". Recria os terminais que faltam sem mexer no
// layout dos que já estão abertos e oferece retomar as sessões dos agentes.
func (c *restoreCoordinator) restoreSaved() bool {
	c.mu.Lock()
	specs, host := c.saved.specs, c.saved.host
	c.saved.specs = nil
	c.mu.Unlock()
	if !c.startKept(host, specs, "restaurar", "recriando os %d terminais guardados do host %s") {
		c.mu.Lock()
		if c.saved.specs == nil {
			c.saved.specs, c.saved.host = specs, host // ocupado: a lista continua guardada
		}
		c.mu.Unlock()
		return false
	}
	return true
}

// recreateChosen: a página de início (start_page.go) pediu para recriar estes terminais
// de uma lista guardada. Mesma restauração do "Restaurar" da faixa.
func (c *restoreCoordinator) recreateChosen(host string, specs []paneSpec) bool {
	return c.startKept(host, specs, "pagina_inicial", "página de início: recriando %d terminais da lista do host %s")
}

// startKept recria terminais com o host já em uso (KeepLayout): o layout dos abertos fica.
func (c *restoreCoordinator) startKept(host string, specs []paneSpec, who, life string) bool {
	return c.startKeptOpt(host, specs, false, who, life)
}

// startKeptOpt: startKept com "retomar as sessões sozinho" (comando `restaurar --retomar`).
func (c *restoreCoordinator) startKeptOpt(host string, specs []paneSpec, retomar bool, who, life string) bool {
	c.mu.Lock()
	if len(specs) == 0 || c.running {
		c.mu.Unlock()
		return false
	}
	c.running = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
	file := specsFile{Version: specsVersion, SavedAt: c.d.now().Format(time.RFC3339), HostID: host, Specs: specs, KeepLayout: true, Retomar: retomar, Asked: true}
	c.d.freeze(true)
	if c.d.saveMarker != nil {
		_ = c.d.saveMarker(file)
	}
	eventsLog.note("studio", "RESTAURA usuario=%s receita_de=%s terminais=%d", who, host, len(specs))
	lifeLog(fmt.Sprintf(life, len(specs), host))
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.d.start(file)
	}()
	return true
}

// discardSaved: resposta "Descartar". A cópia pane-specs.<host>.json continua no disco.
func (c *restoreCoordinator) discardSaved() {
	c.mu.Lock()
	host := c.saved.host
	c.saved.specs = nil
	c.mu.Unlock()
	eventsLog.note("studio", "RESTAURA usuario=descartar receita_de=%s", host)
	lifeLog("terminais guardados do host " + host + " descartados pelo usuário (a cópia continua em pane-specs.<host>.json)")
}
