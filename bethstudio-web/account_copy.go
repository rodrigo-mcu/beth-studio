package main

// account_copy.go — "Ao retomar, aceitar copiar a conversa para a conta logada".
//
// Quando a conta do Claude Code é trocada (a outra estourou o limite semanal) e o Studio
// retoma uma conversa começada na conta antiga, o Claude mostra duas telas seguidas que
// travam a retomada até alguém responder (15/12/2026):
//
//	This session belongs to another account          <- tela 1 (sem rodapé)
//	Started as    another account
//	Logged in as  claude3@mcu.com.br
//	  ❯ Exit Claude Code                              <- o cursor pode estar em qualquer uma
//	    Change login
//	    Copy to claude3@mcu.com.br and continue
//
//	Copy this session to claude3@mcu.com.br?          <- tela 2
//	Continuing this conversation in a new account shares its history, ...
//	    Continue
//	  ❯ Go Back                                       <- o cursor começa aqui
//	enter to confirm · esc to cancel
//
// Com a opção ligada (agent_resume.account_copy no web-settings.json; desligada por
// padrão), cada terminal em que o Studio acabou de digitar o comando de retomar
// (restauração, queda do WSL, `restaurar terminais`, acordar da hibernação, Retomar,
// Reiniciar sessão) fica em observação por accountCopyWindow. Nesse tempo, se a tela 1
// aparecer, o Studio escolhe "Copy to … and continue"; se a tela 2 aparecer, "Continue".
// A escolha é a do celular (agent_menu.go): setas uma a uma, releitura da tela até o
// cursor estar na opção, só então Enter. Se o cursor não chegar, nada é confirmado e o
// Studio avisa (bandeja e events.log). Terminal que o Studio não retomou nunca é tocado.
//
// O nome da sessão (session_names.go): a cópia cria outra sessão, com o nome
// automático "<primeira mensagem> (Branch)". Quando o Studio lembra o nome da sessão
// retomada, o terminal fica em observação por accountRenameWindow (mesmo com a opção
// desligada: aí a pessoa responde às telas). Depois de uma tela de conta, com a caixa
// de entrada vazia e o Claude parado por accountRenameSettle, se o título do terminal
// não mostra o nome, o Studio digita `/rename <nome>` (typeRename: confere a caixa
// antes do Enter). Ocupado: espera; nunca digita por cima de texto.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	accountCopyWindow = 2 * time.Minute
	accountCopyPoll   = 2 * time.Second
	// caixa de entrada do Claude à vista por este tempo seguido: a retomada terminou
	// sem perguntar a conta; o terminal sai da observação antes do prazo
	accountCopyIdle = 15 * time.Second
	// tentativas por tela antes de desistir e avisar
	accountCopyTries = 2
	// observação para reaplicar o nome depois da cópia, e o tempo parado antes do /rename
	accountRenameWindow = 10 * time.Minute
	accountRenameSettle = 4 * time.Second
)

var (
	claudeAccountOwnerRe = regexp.MustCompile(`(?i)\bbelongs to another account\b`)
	claudeAccountCopyRe  = regexp.MustCompile(`^Copy to (\S+) and continue$`)
	claudeAccountAskRe   = regexp.MustCompile(`^Copy this session to (\S+)\?$`)
)

// accountStep: o que fazer numa tela. Stage 0 = não é tela de conta.
type accountStep struct {
	Stage   int    // 1: "belongs to another account"; 2: "Copy this session to …?"
	Label   string // a opção a escolher
	Account string // a conta para onde a conversa vai
}

// accountCopyStep: a tela de conta que o menu mostra, se for uma.
func accountCopyStep(m *agentMenu) accountStep {
	if m == nil {
		return accountStep{}
	}
	head := append([]string{m.Title, m.Question}, m.Context...)
	for _, h := range head {
		if mm := claudeAccountAskRe.FindStringSubmatch(strings.TrimSpace(h)); mm != nil {
			cont, back := "", false
			for _, o := range m.Options {
				switch strings.ToLower(o.Label) {
				case "continue":
					cont = o.Label
				case "go back":
					back = true
				}
			}
			if cont != "" && back {
				return accountStep{Stage: 2, Label: cont, Account: mm[1]}
			}
			return accountStep{}
		}
	}
	owner := false
	for _, h := range head {
		if claudeAccountOwnerRe.MatchString(h) {
			owner = true
			break
		}
	}
	if !owner {
		return accountStep{}
	}
	for _, o := range m.Options {
		if mm := claudeAccountCopyRe.FindStringSubmatch(o.Label); mm != nil {
			return accountStep{Stage: 1, Label: o.Label, Account: mm[1]}
		}
	}
	return accountStep{}
}

// claudeAccountMenu: o menu é uma das telas de conta (o detector aceita a tela 1
// sem rodapé por causa disto).
func claudeAccountMenu(m *agentMenu) bool {
	return accountCopyStep(m).Stage > 0 || claudeAccountMove(m).Seen
}

// --- observação depois da retomada ---------------------------------------------

type acctDeps struct {
	enabled func() bool
	// keep: a opção de account_move.go está ligada (nil = não); o vigia dela responde à tela nova
	keep func() bool
	now  func() time.Time
	// read: a tela de agora (com escapes) dos terminais pedidos; quem não veio sumiu
	read  func(panes []int) map[int]string
	keys  func(pane int, data string) error
	sleep func(time.Duration)
	logf  func(format string, args ...any)
	life  func(string)
	warn  func(title, text string)
	// prazos do picker
	step, wait, poll time.Duration
	// spawn: roda o laço (nil = goroutine; os testes chamam Tick à mão)
	spawn func(func())
	// nameOf: o nome lembrado da sessão (nil = não reaplica nome)
	nameOf func(sid string) string
	// title: o título do terminal agora (nil = não confere antes do /rename)
	title func(pane int) string
}

type acctPane struct {
	source    string
	until     time.Time
	pickUntil time.Time // até quando o Studio responde às telas
	idleSince time.Time // caixa de entrada à vista desde
	done1     bool      // a tela 1 já foi respondida
	fails     map[int]int
	name      string // nome da sessão a reaplicar depois da cópia ("" = nenhum)
	copySeen  bool   // uma tela de conta apareceu (a sessão foi ou vai ser copiada)
}

type acctWatch struct {
	d       acctDeps
	mu      sync.Mutex
	panes   map[int]*acctPane
	running bool
}

func newAcctWatch(d acctDeps) *acctWatch {
	return &acctWatch{d: d, panes: map[int]*acctPane{}}
}

// Watch: o Studio acabou de digitar o comando de retomar a sessão sid neste terminal.
func (w *acctWatch) Watch(pane int, source, sid string) {
	if w == nil {
		return
	}
	name := ""
	if w.d.nameOf != nil && sid != "" {
		name = w.d.nameOf(sid)
	}
	if !w.d.enabled() && name == "" {
		return
	}
	now := w.d.now()
	until := now.Add(accountCopyWindow)
	if name != "" {
		until = now.Add(accountRenameWindow)
	}
	w.mu.Lock()
	w.panes[pane] = &acctPane{source: source, until: until, pickUntil: now.Add(accountCopyWindow), fails: map[int]int{}, name: name}
	start := !w.running
	w.running = true
	w.mu.Unlock()
	if !start {
		return
	}
	if w.d.spawn != nil {
		w.d.spawn(w.loop)
		return
	}
	go w.loop()
}

func (w *acctWatch) loop() {
	for {
		w.d.sleep(accountCopyPoll)
		if !w.Tick() {
			return
		}
	}
}

// Tick: uma leitura de todos os terminais em observação. false = não sobrou nenhum
// (o laço termina; o próximo Watch abre outro).
func (w *acctWatch) Tick() bool {
	now := w.d.now()
	w.mu.Lock()
	on := w.d.enabled()
	var ids []int
	for id, p := range w.panes {
		if (!on && p.name == "") || now.After(p.until) {
			delete(w.panes, id)
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		w.running = false
		w.mu.Unlock()
		return false
	}
	w.mu.Unlock()

	screens := w.d.read(ids)
	for _, id := range ids {
		sgr, ok := screens[id]
		if !ok {
			continue
		}
		w.handle(id, sgr, now)
	}
	return true
}

func (w *acctWatch) drop(pane int) {
	w.mu.Lock()
	delete(w.panes, pane)
	w.mu.Unlock()
}

func (w *acctWatch) handle(pane int, sgr string, now time.Time) {
	w.mu.Lock()
	p := w.panes[pane]
	w.mu.Unlock()
	if p == nil {
		return
	}
	m := claudeMenuDetect(sgr)
	step := accountCopyStep(m)
	if mv := claudeAccountMove(m); mv.Seen {
		p.idleSince = time.Time{}
		w.handleMove(pane, p, mv, now)
		return
	}
	if step.Stage == 0 {
		if _, _, ok := hibClaudeInput(plainText(sgr)); ok && m == nil {
			if p.idleSince.IsZero() {
				p.idleSince = now
			}
			switch {
			case p.copySeen && p.name != "":
				if now.Sub(p.idleSince) >= accountRenameSettle {
					w.rename(pane, p)
				}
			case now.Sub(p.idleSince) >= accountCopyIdle:
				w.drop(pane) // a retomada terminou sem perguntar a conta
			}
		} else {
			p.idleSince = time.Time{}
		}
		return
	}
	p.idleSince = time.Time{}
	p.copySeen = true
	if !w.d.enabled() || now.After(p.pickUntil) {
		return // opção desligada: a pessoa responde; o nome volta depois
	}

	// uma escolha por vez no terminal (o celular usa a mesma trava)
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	err := w.picker(pane).pick(step.Label)
	choice := "copiar_e_continuar"
	if step.Stage == 2 {
		choice = "continuar"
	}
	if err != nil {
		p.fails[step.Stage]++
		w.d.logf("CONTA troca pane=%d tela=%d conta=%s origem=%s escolha=%s resultado=falhou tentativa=%d motivo=%s",
			pane, step.Stage, step.Account, p.source, choice, p.fails[step.Stage], redactText(err.Error()))
		if p.fails[step.Stage] >= accountCopyTries {
			w.drop(pane)
			w.d.life(fmt.Sprintf("conta: terminal #%d pede para copiar a conversa para %s; o Studio não conseguiu escolher (%s); responda no terminal", pane, step.Account, err.Error()))
			w.d.warn("Conversa parada na troca de conta",
				fmt.Sprintf("O terminal #%d pergunta se copia a conversa para %s. O Studio não conseguiu escolher sozinho (nada foi confirmado). Responda no terminal.", pane, step.Account))
		}
		return
	}
	w.d.logf("CONTA troca pane=%d tela=%d conta=%s origem=%s escolha=%s resultado=ok", pane, step.Stage, step.Account, p.source, choice)
	if step.Stage == 1 {
		p.done1 = true
		w.d.life(fmt.Sprintf("conta: terminal #%d, conversa de outra conta; escolhido \"%s\" (%s)", pane, step.Label, p.source))
		return
	}
	w.d.life(fmt.Sprintf("conta: terminal #%d, conversa copiada para %s; escolhido \"%s\" (%s)", pane, step.Account, step.Label, p.source))
	if p.name == "" {
		w.drop(pane)
	}
}

func (w *acctWatch) picker(pane int) menuPicker {
	return menuPicker{
		menu: func() (*agentMenu, error) {
			s, ok := w.d.read([]int{pane})[pane]
			if !ok {
				return nil, nil
			}
			return claudeMenuDetect(s), nil
		},
		keys:  func(data string) error { return w.d.keys(pane, data) },
		sleep: w.d.sleep,
		step:  w.d.step,
		wait:  w.d.wait,
		poll:  w.d.poll,
	}
}

// rename: depois da cópia, devolve à sessão nova o nome da antiga (/rename), só com o
// Claude parado e a caixa vazia (typeRename). Ocupado: tenta de novo na próxima leitura.
func (w *acctWatch) rename(pane int, p *acctPane) {
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	if w.d.title != nil && sameSessionName(w.d.title(pane), p.name) {
		w.d.logf("NOME reaplicar pane=%d origem=%s resultado=ja_tem", pane, p.source)
		w.drop(pane)
		return
	}
	err := typeRename(
		func() (string, bool) { s, ok := w.d.read([]int{pane})[pane]; return s, ok },
		func(k string) error { return w.d.keys(pane, k) },
		w.d.sleep, w.d.poll, p.name)
	if errors.Is(err, errRenameBusy) {
		p.idleSince = time.Time{}
		return
	}
	w.drop(pane)
	if err != nil {
		w.d.logf("NOME reaplicar pane=%d origem=%s resultado=falhou motivo=%s", pane, p.source, redactText(err.Error()))
		w.d.warn("Nome da sessão não reaplicado",
			fmt.Sprintf("O terminal #%d perdeu o nome da sessão na cópia para a outra conta e o Studio não conseguiu reaplicar (%s). Clique no ícone do Claude na aba para tentar de novo.", pane, err.Error()))
		return
	}
	w.d.logf("NOME reaplicar pane=%d origem=%s resultado=ok", pane, p.source)
	w.d.life(fmt.Sprintf("nome: terminal #%d, a sessão copiada voltou a se chamar \"%s\" (/rename)", pane, p.name))
}

// --- ligação ao hub --------------------------------------------------------------

func (h *hub) acctWatcher() *acctWatch {
	h.acctOnce.Do(func() {
		h.acct = newAcctWatch(acctDeps{
			enabled: func() bool { return settings.agentResume().AccountCopy },
			keep:    func() bool { return settings.agentResume().AccountKeep },
			now:     time.Now,
			read:    h.paneScreensFresh,
			keys:    h.sendKeys,
			sleep:   time.Sleep,
			logf:    func(format string, args ...any) { eventsLog.note("studio", format, args...) },
			life:    lifeLog,
			warn:    trayBalloon,
			step:    60 * time.Millisecond,
			wait:    3 * time.Second,
			poll:    150 * time.Millisecond,
			nameOf:  sessionNames.Name,
			title: func(pane int) string {
				p, _ := h.paneLite(pane)
				return p.Title
			},
		})
	})
	return h.acct
}

// watchAccountCopy: chamado logo depois que o Studio digita o comando de retomar a
// sessão sid.
func (h *hub) watchAccountCopy(pane int, source, sid string) {
	if h == nil || h.readOnly {
		return
	}
	h.acctWatcher().Watch(pane, source, sid)
}

// paneScreensFresh: como paneScreensSGR, sem a cópia guardada de até 5 s (a escolha
// precisa ver a seta que acabou de mandar).
func (h *hub) paneScreensFresh(ids []int) map[int]string {
	if len(ids) == 0 {
		return map[int]string{}
	}
	h.mu.Lock()
	for _, id := range ids {
		delete(h.content.cache, id)
	}
	h.mu.Unlock()
	return h.paneScreensSGR(ids)
}
