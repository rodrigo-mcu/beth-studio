package main

// restore_coord.go — decide QUANDO restaurar e mantém a receita dos
// terminais em dia. Chamado a cada lista da bridge, antes do reconcile:
//
//   - host novo (outro processo), lista vazia e receita aproveitável: congela
//     o reconcile e dispara a restauração;
//   - caso contrário, grava a receita (com debounce), sem nunca sobrescrever
//     com lista vazia de um host que acabou de subir.

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

type coordDeps struct {
	hostID     func() string
	now        func() time.Time
	loadSpecs  func() (specsFile, bool)
	saveSpecs  func(specsFile) error
	buildSpecs func(list []byte) []paneSpec
	freeze     func(on bool)
	// active: false quando a GUI antiga supervisiona o host
	active func() bool
	// start roda a restauração (em goroutine própria) e chama finished() no fim
	start func(file specsFile)
	// marcador da restauração em andamento (restore-pending-recipe.json): se o
	// Studio sair no meio, o próximo continua de onde parou. Opcionais (testes antigos).
	loadMarker  func() (specsFile, bool)
	saveMarker  func(specsFile) error
	clearMarker func()
	// WSL que caiu com o host no ar (restore_wsl_lost.go). Opcionais.
	wslCrashed func(lost []paneSpec) (distro string, crashed bool)
	askReopen  func(distro string, n int)
	// saveQueda grava a receita dos terminais da queda e devolve o caminho
	saveQueda func(distro string, f specsFile) string
	wslAuto    func() bool
	// Receita de outro host que não vai ser restaurada sozinha (restore_saved.go). Opcionais.
	archiveSpecs func(specsFile) error
	askSaved     func(n int, host string)
}

type pendingSave struct {
	list []byte
	host string
}

type restoreCoordinator struct {
	d coordDeps

	// tempos; os testes zeram
	saveDelay      time.Duration // lista com terminais
	emptySaveDelay time.Duration // lista vazia: espera para não gravar um vazio passageiro
	minRewrite     time.Duration // mesma estrutura: no maximo uma gravacao por esse tempo
	// A identidade do host (host.pid) pode demorar a existir depois que o host sobe, e a ponte
	// so' emite outra lista quando algo muda (uma lista vazia continua igual): reavalia sozinho.
	retryDelay time.Duration
	maxRetries int

	mu      sync.Mutex
	wsl     wslLostState
	saved   savedState
	resumed bool // já tentou continuar uma restauração interrompida
	// keepMarker: terminais WSL cuja distro não subiu ficaram guardados; o marcador
	// fica com eles (e só eles) para um Studio seguinte não os perder (holdMarker).
	keepMarker bool
	markerHost string
	lastNote   string // ultima decisao registrada no log (nao repete a cada lista)
	lastWhy    string // idem, no events.log (restore_why.go)
	retries    int    // reavaliacoes feitas esperando a identidade do host
	pendFrozen bool   // o reconcile foi congelado so' esperando a identidade do host
	running    bool
	// decided: o host para o qual já se decidiu se há o que restaurar; missed: a última
	// lista que chegou com "Abrir grupo" ocupando a vez da restauração (beginGroup)
	decided    string
	missed     []byte
	missedHost string
	// held: a pausa combinada está reiniciando o host; a lista que encolhe
	// enquanto ele fecha não vira receita nem restauração (pausa.go)
	held     bool
	timer    *time.Timer
	pend     pendingSave
	lastKey  string
	lastSave time.Time
	wg       sync.WaitGroup
	// carry: pasta de trabalho de terminais WSL restaurados que abriram quebrados
	// (id novo -> pasta); a receita a mantem em vez de gravar o "/" que eles informam.
	carry map[int]string
	// holds: terminais que não abriram porque a pasta não existe; a receita os guarda
	// (restore_pending.go) para um host que caia não os perder.
	holds pendingSet
}

// setCarry guarda as pastas a preservar depois de uma restauracao.
func (c *restoreCoordinator) setCarry(m map[int]string) {
	c.mu.Lock()
	c.carry = m
	c.mu.Unlock()
}

func newRestoreCoordinator(d coordDeps) *restoreCoordinator {
	return &restoreCoordinator{d: d, saveDelay: 2 * time.Second, emptySaveDelay: 15 * time.Second, minRewrite: 60 * time.Second,
		retryDelay: time.Second, maxRetries: 30}
}

func countPanes(list []byte) int {
	n := 0
	var ev struct {
		Panes []struct{} `json:"panes"`
	}
	if jsonUnmarshal(list, &ev) == nil {
		n = len(ev.Panes)
	}
	return n
}

// structKey: o que muda a receita de verdade (título muda toda hora com o spinner dos agentes).
func structKey(specs []paneSpec) string {
	var b strings.Builder
	for _, s := range specs {
		tool := ""
		if s.Tool != nil {
			tool = s.Tool.Kind + ":" + s.Tool.ID
		}
		resume := ""
		if s.Resume != nil { // sessão do Claude nova ou encerrada também regrava a receita na hora
			resume = s.Resume.SessionID + strconv.FormatBool(s.Resume.Ended)
		}
		fmt.Fprintf(&b, "%d|%s|%s|%s|%s|%s;", s.PaneID, s.ShellID, s.Distro, s.Cwd, tool, resume)
	}
	return b.String()
}

// hold: true segura a receita (nenhuma gravação nem decisão) durante o
// reinício combinado; false solta.
func (c *restoreCoordinator) hold(on bool) {
	c.mu.Lock()
	c.held = on
	if on && c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
}

func (c *restoreCoordinator) onList(list []byte) {
	if !c.d.active() {
		return
	}
	c.mu.Lock()
	if c.held {
		c.mu.Unlock()
		return
	}
	if c.running {
		c.missed, c.missedHost = append([]byte(nil), list...), c.d.hostID()
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	panes := countPanes(list)
	host := c.d.hostID()
	noteHostID(host)
	file, have := c.d.loadSpecs()
	restore := have && shouldRestore(file, host, panes, c.d.now())
	c.note(panes, host, file, have, restore)
	c.noteWhy(panes, host, file, have, restore)
	if host == "" {
		// Sem a identidade do host nao da' para decidir. Se ha uma receita aproveitavel e o host
		// esta vazio, o reconcile NAO pode rodar (apagaria o layout): congela e reavalia.
		if have && panes == 0 && len(file.Specs) > 0 && recentSpecs(file, c.d.now()) {
			c.mu.Lock()
			first := !c.pendFrozen
			c.pendFrozen = true
			c.mu.Unlock()
			if first {
				c.d.freeze(true)
			}
		}
		c.retryLater(list)
		return
	}
	c.mu.Lock()
	wasPending := c.pendFrozen
	c.retries = 0
	c.mu.Unlock()
	// Restauração interrompida (o Studio saiu no meio, em 2026-11-29 depois de
	// recriar 1 de 27): recria o que ainda falta, uma vez por processo.
	if !restore {
		if rest, ok := c.interrupted(list); ok {
			file = rest
			restore = true
		}
	}
	if restore {
		c.mu.Lock()
		if c.running {
			c.missed, c.missedHost = append([]byte(nil), list...), host
			c.mu.Unlock()
			return
		}
		c.running = true
		c.decided = host
		c.resumed = true // o marcador gravado logo abaixo é desta restauração, não de uma interrompida
		// a receita em disco continua sendo a do host antigo até a próxima gravação, e um
		// terminal WSL novo ainda não informou a pasta: sem isto a faixa oferecia de novo
		// o que acabou de ser recriado (restore_saved.go)
		c.saved.markSeen(file.HostID)
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
		}
		c.mu.Unlock()
		c.mu.Lock()
		c.pendFrozen = false // o job de restauracao passa a ser o dono do congelamento
		c.mu.Unlock()
		c.d.freeze(true)
		if c.d.saveMarker != nil {
			if err := c.d.saveMarker(file); err != nil {
				log.Printf("restore: não gravei o marcador da restauração: %v", err)
			}
		}
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.d.start(file)
		}()
		return
	}
	// receita de outro host que não vai ser restaurada sozinha: guarda antes de a
	// gravação normal (logo abaixo) a substituir, e pergunta se recria os que faltam
	c.checkSaved(file, have, host, panes, list)
	c.mu.Lock()
	c.decided = host
	c.mu.Unlock()
	if wasPending { // era so' espera pela identidade: nada a restaurar, libera o reconcile
		c.mu.Lock()
		c.pendFrozen = false
		c.mu.Unlock()
		c.d.freeze(false)
	}
	if c.wslWatch(list, host) {
		return // terminais WSL sumiram: a receita espera a conferência (o WSL caiu?)
	}
	c.scheduleSave(list, host, panes)
}

// recentSpecs: a receita ainda vale (menos de 7 dias).
func recentSpecs(f specsFile, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, f.SavedAt)
	return err == nil && now.Sub(t) <= specsMaxAge
}

// retryLater reavalia a mesma lista daqui a pouco (a identidade do host ainda nao existe).
// Esgotadas as tentativas, libera o reconcile para o Studio nao ficar congelado.
func (c *restoreCoordinator) retryLater(list []byte) {
	c.mu.Lock()
	c.retries++
	n := c.retries
	pend := c.pendFrozen
	c.mu.Unlock()
	if n > c.maxRetries {
		if pend {
			c.mu.Lock()
			c.pendFrozen = false
			c.mu.Unlock()
			c.d.freeze(false)
		}
		return
	}
	cp := append([]byte(nil), list...)
	c.wg.Add(1)
	time.AfterFunc(c.retryDelay, func() {
		defer c.wg.Done()
		c.onList(cp)
	})
}

// note registra no log a decisao, so' quando algo muda: e' o que explica "por que nao restaurou?".
func (c *restoreCoordinator) note(panes int, host string, f specsFile, have, restore bool) {
	if panes != 0 && !restore {
		return // caso comum (host com terminais): sem barulho
	}
	n := fmt.Sprintf("restore: lista com %d terminais; host atual %q; receita %s (host %q, %d terminais, salva %s); restaurar=%v",
		panes, host, map[bool]string{true: "lida", false: "ausente ou ilegivel"}[have], f.HostID, len(f.Specs), f.SavedAt, restore)
	c.mu.Lock()
	same := n == c.lastNote
	c.lastNote = n
	c.mu.Unlock()
	if !same {
		log.Print(n)
	}
}

func (c *restoreCoordinator) scheduleSave(list []byte, host string, panes int) {
	delay := c.saveDelay
	if panes == 0 {
		delay = c.emptySaveDelay
	}
	c.mu.Lock()
	if c.timer != nil {
		if panes == 0 {
			c.mu.Unlock() // já há uma gravação a caminho; um vazio não a adia nem a substitui
			return
		}
		c.timer.Stop() // chegou lista com terminais: vale mais que um vazio pendente
		c.timer = nil
	}
	c.pend = pendingSave{list: append([]byte(nil), list...), host: host}
	if delay <= 0 {
		c.mu.Unlock()
		c.flush()
		return
	}
	c.timer = time.AfterFunc(delay, c.flush)
	c.mu.Unlock()
}

// resave: o tipo de algum terminal mudou sem a lista mudar (pane_roots.go). Monta de novo
// a receita da última lista agendada.
func (c *restoreCoordinator) resave() {
	c.mu.Lock()
	p, running := c.pend, c.running
	c.mu.Unlock()
	if running || p.host == "" || p.host != c.d.hostID() || countPanes(p.list) == 0 {
		return
	}
	c.scheduleSave(p.list, p.host, countPanes(p.list))
}

func (c *restoreCoordinator) flush() {
	c.mu.Lock()
	c.timer = nil
	p := c.pend
	running := c.running || c.held
	c.mu.Unlock()
	if running || p.host == "" {
		return
	}
	var specs []paneSpec
	if countPanes(p.list) > 0 {
		specs = append([]paneSpec(nil), c.d.buildSpecs(p.list)...)
		c.mu.Lock()
		applyCarry(specs, c.carry)
		c.mu.Unlock()
	}
	specs = append(specs, c.holds.recipeSpecs(len(specs))...)
	key := p.host + "#" + structKey(specs)
	now := c.d.now()
	c.mu.Lock()
	if key == c.lastKey && now.Sub(c.lastSave) < c.minRewrite {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	f := specsFile{Version: specsVersion, SavedAt: now.Format(time.RFC3339), HostID: p.host, Specs: specs}
	if err := c.d.saveSpecs(f); err != nil {
		return
	}
	c.mu.Lock()
	c.lastKey, c.lastSave = key, now
	c.mu.Unlock()
}

// finished: a restauração terminou (com ou sem falhas); volta a gravar a receita.
// O marcador some, a não ser que guarde terminais WSL cuja distro não subiu (holdMarker).
func (c *restoreCoordinator) finished() {
	c.mu.Lock()
	c.running = false
	c.lastKey = ""
	keep := c.keepMarker
	c.mu.Unlock()
	if c.d.clearMarker != nil && !keep {
		c.d.clearMarker()
	}
}

// beginGroup: "Abrir grupo" vai abrir terminais. Só depois de decidido se há o que
// restaurar neste host (um terminal novo num host vazio impediria a restauração) e com
// ninguém restaurando; até endGroup nenhuma restauração começa. Sem marcador em disco: um
// grupo pela metade não continua sozinho no Studio seguinte.
func (c *restoreCoordinator) beginGroup(host string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if host == "" || c.running || c.held || c.pendFrozen || c.wsl.checking || c.decided != host {
		return false
	}
	c.running = true
	c.missed = nil
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	return true
}

// endGroup devolve a vez e trata a lista que chegou nesse meio-tempo: a ponte só manda
// outra quando algo muda, e o host pode ter caído enquanto o grupo abria.
func (c *restoreCoordinator) endGroup() {
	c.mu.Lock()
	c.running = false
	c.lastKey = ""
	list, host := c.missed, c.missedHost
	c.missed = nil
	pend := c.pend
	c.mu.Unlock()
	switch cur := c.d.hostID(); {
	case list != nil && (host == cur || host == ""):
		c.onList(list)
	case list == nil && pend.host != "" && pend.host == cur:
		c.scheduleSave(pend.list, pend.host, countPanes(pend.list)) // a gravação que beginGroup parou
	}
}

// holdMarker: a distro não subiu e os terminais WSL dela ficaram guardados. O
// marcador passa a ter só eles: se o Studio sair antes de abri-los, o próximo
// recria o que falta em vez de gravar a receita sem eles (2026-12-04).
func (c *restoreCoordinator) holdMarker(host string, specs []paneSpec) {
	if c.d.saveMarker == nil || len(specs) == 0 {
		return
	}
	f := specsFile{Version: specsVersion, SavedAt: c.d.now().Format(time.RFC3339), HostID: host, Specs: specs}
	if err := c.d.saveMarker(f); err != nil {
		log.Printf("restore: não gravei o marcador dos terminais WSL guardados: %v", err)
		return
	}
	c.mu.Lock()
	c.keepMarker, c.markerHost = true, host
	c.mu.Unlock()
}

// syncHeldMarker: a lista de pendentes mudou (abriu, descartou). O marcador
// acompanha os terminais WSL ainda guardados e some quando não sobra nenhum.
func (c *restoreCoordinator) syncHeldMarker(list []restorePending) {
	c.mu.Lock()
	keep, host, running := c.keepMarker, c.markerHost, c.running
	c.mu.Unlock()
	if !keep || running {
		return
	}
	var specs []paneSpec
	for _, p := range list {
		if p.WSLDown {
			specs = append(specs, p.Spec)
		}
	}
	if len(specs) > 0 {
		c.holdMarker(host, specs)
		return
	}
	c.mu.Lock()
	c.keepMarker = false
	c.mu.Unlock()
	if c.d.clearMarker != nil {
		c.d.clearMarker()
	}
}

// wslDownSpecs: as receitas dos pendentes cuja distro não subiu.
func wslDownSpecs(list []restorePending) []paneSpec {
	var out []paneSpec
	for _, p := range list {
		if p.WSLDown {
			out = append(out, p.Spec)
		}
	}
	return out
}

// markerMaxAge: depois disso uma restauração interrompida não é retomada (a
// pessoa já pode ter fechado terminais de propósito).
const markerMaxAge = 2 * time.Hour

// interrupted: há uma restauração que não terminou (o marcador ficou). Devolve
// a receita só com os terminais que ainda não existem neste host.
func (c *restoreCoordinator) interrupted(list []byte) (specsFile, bool) {
	if c.d.loadMarker == nil {
		return specsFile{}, false
	}
	c.mu.Lock()
	if c.resumed {
		c.mu.Unlock()
		return specsFile{}, false
	}
	c.resumed = true
	c.mu.Unlock()
	m, ok := c.d.loadMarker()
	if !ok {
		return specsFile{}, false // o caso comum: nenhuma restauração ficou pela metade
	}
	eventsLog.note("studio", "RESTAURA leu arquivo=restore-pending-recipe.json receita_de=%s terminais=%d salva=%s", orDash(m.HostID), len(m.Specs), orDash(m.SavedAt))
	t, err := time.Parse(time.RFC3339, m.SavedAt)
	if err != nil || c.d.now().Sub(t) > markerMaxAge {
		eventsLog.note("studio", "RESTAURA decisao=nao_continuar motivo=marcador_antigo")
		if c.d.clearMarker != nil {
			c.d.clearMarker()
		}
		return specsFile{}, false
	}
	var have []paneSpec
	if countPanes(list) > 0 {
		have = c.d.buildSpecs(list)
	}
	rest := missingSpecs(m.Specs, have)
	if len(rest) == 0 {
		eventsLog.note("studio", "RESTAURA decisao=nao_continuar motivo=nada_falta")
		if c.d.clearMarker != nil {
			c.d.clearMarker()
		}
		return specsFile{}, false
	}
	eventsLog.note("studio", "RESTAURA decisao=continuar motivo=anterior_interrompida faltam=%d", len(rest))
	log.Printf("restore: a restauração anterior não terminou; recriando os %d terminais que faltam", len(rest))
	lifeLog(fmt.Sprintf("restauração anterior interrompida; recriando os %d terminais que faltam", len(rest)))
	m.Specs = rest
	return m, true
}

// specKey: o que identifica um terminal da receita entre dois hosts.
func specKey(s paneSpec) string {
	cwd := strings.ToLower(strings.TrimRight(strings.ReplaceAll(s.Cwd, `\`, "/"), "/"))
	tool := ""
	if s.Tool != nil {
		tool = s.Tool.Kind + ":" + s.Tool.ID
	}
	return s.Kind + "|" + strings.ToLower(s.Distro) + "|" + cwd + "|" + tool
}

// missingSpecs: os da receita que ainda não têm um terminal igual (contando repetidos).
// Primeiro o mesmo terminal (mesmo número e mesma receita): com dois terminais na
// mesma pasta, o que ainda está aberto não pode "contar" pelo outro (o que faltava
// voltava com a identidade do que ficou, sem o nome dele).
func missingSpecs(want, have []paneSpec) []paneSpec {
	count := map[string]int{}
	byPane := map[int]string{}
	for _, h := range have {
		count[specKey(h)]++
		byPane[h.PaneID] = specKey(h)
	}
	same := make([]bool, len(want))
	for i, w := range want {
		k := specKey(w)
		if byPane[w.PaneID] == k && count[k] > 0 {
			count[k]--
			same[i] = true
			delete(byPane, w.PaneID)
		}
	}
	var out []paneSpec
	for i, w := range want {
		if same[i] {
			continue
		}
		k := specKey(w)
		if count[k] > 0 {
			count[k]--
			continue
		}
		out = append(out, w)
	}
	return out
}

// waitIdle espera as goroutines de restauração (testes).
func (c *restoreCoordinator) waitIdle() { c.wg.Wait() }
