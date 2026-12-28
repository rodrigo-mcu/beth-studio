package main

// limit_continue.go — "Continuar agentes parados pelo limite" e "Fechar sozinho o menu de limite".
//
// Quando o limite de uso acaba, o Claude Code para e pode abrir um menu:
//
//	What do you want to do?
//	  ❯ 1. Stop and wait for limit to reset
//	    2. Request more usage            (e, conforme a conta: Wait here, then continue
//	                                      automatically…, Upgrade…, Switch model…)
//
// O usuário resolve o limite num terminal (outra conta, uso extra) e os outros ficam
// parados. A ação percorre os Claudes parados pelo limite, um por vez: fecha o menu
// escolhendo "Stop and wait…", cola "continue", confere na caixa e dá Enter.
//
// As outras opções compram uso, trocam o modelo ou o plano. Por isso a escolha é pelo
// texto, com o menuPicker (agent_menu.go): seta, releitura e só então Enter. Sem a opção
// na tela, nada é apertado. A ordem e o número das opções mudam por conta e por versão.
//
// A opção (limit_menu_close no web-settings.json, desligada por padrão) só fecha o menu;
// nunca manda "continue". O mesmo vigia responde à tela de troca de conta quando a opção
// dela está ligada (account_move.go). O texto da tela não vai para log.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	limitStopText = "Stop and wait for limit to reset"
	limitSay      = "continue"
	limitPoll     = 200 * time.Millisecond
	limitBoxWait  = 8 * time.Second // o menu fecha e a caixa de entrada volta
	limitEchoWait = 4 * time.Second // o texto colado aparece na caixa; o Enter a esvazia
	limitAfter    = 4 * time.Second // depois do Enter: o limite ainda vale?
	limitGap      = 2 * time.Second // entre um terminal e o próximo

	limitAutoEvery = 10 * time.Second
	limitAutoBatch = 8 // terminais lidos por vez, em rodízio
	limitAutoTries = 2 // por aparição do menu
)

// Por que um terminal fica de fora.
const (
	limWhyNotClaude  = "não há Claude neste terminal"
	limWhyHibernated = "está hibernado ou acordando"
	limWhyNoScreen   = "não consegui ler a tela (sem resposta, ou rolada para cima)"
	limWhyNoStop     = "o menu de limite não tem a opção “" + limitStopText + "”"
	limWhyAsking     = "espera uma resposta ou permissão sua"
	limWhyWorking    = "está trabalhando"
	limWhyNoBox      = "não achei a caixa de entrada do Claude na tela"
	limWhyTyped      = "há texto digitado na caixa do Claude"
	limWhyNone       = "não está parado pelo limite"
	limWhyBusy       = "outra ação está em andamento neste terminal"
	limWhyStill      = "o limite ainda vale: o Claude parou de novo"
	limWhyMenuStays  = "o menu não fechou"
	limWhyNoEcho     = "o texto não apareceu na caixa; não dei Enter (confira a caixa)"
	limWhyNotSent    = "o texto continua na caixa; o Enter não foi aceito"
	limWhyWrite      = "não consegui escrever no terminal"
	limWhyAccount    = "pede confirmação da troca de conta"
	limWhyAPIKey     = "pede confirmação para usar uma chave de API, cobrada por consumo"
	limWhyNoContinue = "a tela de troca de conta não tem a opção de continuar"
	limWhyUnsure     = "respondi à troca de conta, mas não vi o “continue” na conversa; confira"
)

var (
	limitStopRe  = regexp.MustCompile(`(?i)^stop and wait for limit to reset\.?$`)
	limitOtherRe = regexp.MustCompile(`(?i)^(?:wait here, then continue automatically|request more usage)\b`)
	// a frase com que o Claude para; o "fast limit" só desliga o modo rápido
	limitLineRe = regexp.MustCompile(`(?i)you['’]ve hit your [\w '’-]{0,40}limit\b|you['’]re out of (?:extra usage|usage credits)\b|\b(?:usage|5-hour|five-hour|weekly|session|opus|sonnet) limit reached\b`)
	limitFastRe = regexp.MustCompile(`(?i)\bfast limit\b`)
	// começo de mensagem da pessoa ou do Claude: depois dela, o aviso de limite é antigo
	limitTurnRe = regexp.MustCompile(`^\s{0,2}[❯>●⏺]\s*\S`)
	limitUserRe = regexp.MustCompile(`^\s{0,2}[❯>]\s*(\S.*?)\s*$`)
	limitCmdRe  = regexp.MustCompile(`^\s{0,2}[❯>]\s*/rate-limit-options\b`)
)

// claudeLimitMenu: o menu é o de limite? label é a opção "Stop and wait…" como está na tela
// ("" = não está, ou está duas vezes).
func claudeLimitMenu(m *agentMenu) (label string, limit bool) {
	if m == nil {
		return "", false
	}
	n := 0
	for _, o := range m.Options {
		full := strings.TrimSpace(o.Label)
		// terminal estreito: o fim do rótulo vem como continuação da linha
		if limitStopRe.MatchString(full) || (strings.HasPrefix(strings.ToLower(full), "stop and wait") && limitStopRe.MatchString(full+" "+strings.TrimSpace(o.Detail))) {
			label, limit = o.Label, true
			n++
		} else if limitOtherRe.MatchString(full) {
			limit = true
		}
	}
	if n != 1 {
		label = ""
	}
	return label, limit
}

// limitHistory: a conversa na tela, sem a caixa de entrada (que também começa com ❯).
func limitHistory(plain string) []string {
	lines := strings.Split(plain, "\n")
	for i := len(lines) - 1; i > 0; i-- {
		if hibPromptLine.MatchString(lines[i]) && hibBorderLine.MatchString(lines[i-1]) {
			return lines[:i-1]
		}
	}
	return lines
}

func isLimitLine(l string) bool { return limitLineRe.MatchString(l) && !limitFastRe.MatchString(l) }

// claudeLimitStopped: a última coisa na conversa é o aviso de limite.
func claudeLimitStopped(plain string) bool {
	lines := limitHistory(plain)
	for i := len(lines) - 1; i >= 0; i-- {
		if isLimitLine(lines[i]) {
			return true
		}
		if limitTurnRe.MatchString(lines[i]) && !limitCmdRe.MatchString(lines[i]) {
			return false
		}
	}
	return false
}

// limitSaid: a última mensagem da pessoa na conversa é o "continue", sem limite depois.
func limitSaid(plain string) bool {
	lines := limitHistory(plain)
	for i := len(lines) - 1; i >= 0; i-- {
		if isLimitLine(lines[i]) {
			return false
		}
		if m := limitUserRe.FindStringSubmatch(lines[i]); m != nil {
			return m[1] == limitSay
		}
	}
	return false
}

type limitVerdict struct {
	Menu  bool   // o menu de limite está aberto
	Label string // a opção a escolher
	Move  accountMove
	Why   string // "" = dá para continuar
}

func claudeLimitVerdict(sgr string) limitVerdict {
	plain := hibScreenPlain(sgr)
	if strings.TrimSpace(plain) == "" {
		return limitVerdict{Why: limWhyNoScreen}
	}
	// o menu vem antes: o rodapé "Esc to cancel" dele parece trabalho e pedido de permissão
	m := claudeMenuDetect(sgr)
	if label, limit := claudeLimitMenu(m); limit {
		v := limitVerdict{Menu: true, Label: label}
		if label == "" {
			v.Why = limWhyNoStop
		}
		return v
	}
	if mv := claudeAccountMove(m); mv.Seen {
		return limitVerdict{Move: mv, Why: limWhyAccount}
	}
	typed, _, box := hibClaudeInput(plain)
	switch {
	case m != nil:
		return limitVerdict{Why: limWhyAsking}
	case hibScreenLooksWorking(plain):
		return limitVerdict{Why: limWhyWorking}
	case hibScreenLooksLikePrompt(plain):
		return limitVerdict{Why: limWhyAsking}
	case !box:
		return limitVerdict{Why: limWhyNoBox}
	case !claudeLimitStopped(plain):
		return limitVerdict{Why: limWhyNone}
	case typed != "" && !hibPlaceholder.MatchString(typed):
		return limitVerdict{Why: limWhyTyped}
	}
	return limitVerdict{}
}

// --- execução ------------------------------------------------------------------

type limitDeps struct {
	agents  func() map[int]string
	name    func(pane int) string
	read    func(panes []int) map[int]string // telas de agora, com escapes; quem falta não respondeu
	keys    func(pane int, data string) error
	paste   func(pane int, text string) error
	lock    func(pane int) (unlock func(), ok bool)
	blocked func(pane int) bool // hibernando: o texto cairia no shell
	sleep   func(time.Duration)
	auto    func() bool // "Fechar sozinho o menu de limite"
	keep    func() bool // "Ao trocar de conta, continuar e não perguntar mais"
	warn    func(title, text string)
	logf    func(format string, args ...any)
	spawn   func(func())
}

// limitPane: uma linha da lista. Why "" = será continuado.
type limitPane struct {
	Pane int    `json:"pane"`
	Name string `json:"name"`
	Menu bool   `json:"menu"`
	// Account: pede confirmação da troca de conta
	Account bool `json:"account,omitempty"`
	// None: não está parado pelo limite (a janela junta esses numa linha só)
	None bool   `json:"none,omitempty"`
	Why  string `json:"why,omitempty"`
}

// limitItem: um terminal da execução. State: espera | fazendo | ok | fora.
type limitItem struct {
	Pane  int    `json:"pane"`
	Name  string `json:"name"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

type limitRun struct {
	Running bool        `json:"running"`
	Items   []limitItem `json:"items"`
}

type limitRunner struct {
	d   limitDeps
	mu  sync.Mutex
	run limitRun
}

func newLimitRunner(d limitDeps) *limitRunner { return &limitRunner{d: d} }

func (r *limitRunner) claudes() []int {
	var ids []int
	for p, a := range r.d.agents() {
		if a == "claude" {
			ids = append(ids, p)
		}
	}
	sort.Ints(ids)
	return ids
}

// List: todos os Claudes, com o motivo de quem fica de fora. Só lê.
func (r *limitRunner) List() []limitPane {
	out := []limitPane{}
	ids := r.claudes()
	if len(ids) == 0 {
		return out
	}
	screens := r.d.read(ids)
	for _, p := range ids {
		l := limitPane{Pane: p, Name: r.d.name(p)}
		if r.d.blocked(p) {
			l.Why = limWhyHibernated
		} else {
			v := claudeLimitVerdict(screens[p])
			l.Menu, l.Account, l.Why = v.Menu, v.Move.Seen, v.Why
			if l.Account && r.d.keep() {
				_, l.Why = v.Move.choice()
			}
		}
		l.None = l.Why == limWhyNone
		out = append(out, l)
	}
	return out
}

func (r *limitRunner) View() limitRun {
	r.mu.Lock()
	defer r.mu.Unlock()
	return limitRun{Running: r.run.Running, Items: append([]limitItem{}, r.run.Items...)}
}

// Start: começa uma execução nos terminais pedidos. false = já há uma em andamento.
func (r *limitRunner) Start(panes []int) bool {
	r.mu.Lock()
	if r.run.Running {
		r.mu.Unlock()
		return false
	}
	seen := map[int]bool{}
	items := []limitItem{}
	for _, p := range panes {
		if !seen[p] {
			seen[p] = true
			items = append(items, limitItem{Pane: p, Name: r.d.name(p), State: "espera"})
		}
	}
	r.run = limitRun{Running: true, Items: items}
	r.mu.Unlock()
	r.d.spawn(func() {
		defer func() {
			r.mu.Lock()
			r.run.Running = false
			r.mu.Unlock()
		}()
		wrote := false
		for i, it := range items {
			if wrote {
				r.d.sleep(limitGap)
			}
			r.set(i, "fazendo", "")
			var why string
			why, wrote = r.one(it.Pane)
			state := "ok"
			if why != "" {
				state = "fora"
			}
			r.set(i, state, why)
			r.d.logf("LIMITE continuar pane=%d resultado=%s motivo=%s", it.Pane, state, why)
		}
	})
	return true
}

func (r *limitRunner) set(i int, state, why string) {
	r.mu.Lock()
	r.run.Items[i].State, r.run.Items[i].Why = state, why
	r.mu.Unlock()
}

func (r *limitRunner) screen(pane int) string { return r.d.read([]int{pane})[pane] }

// until: relê a tela até cond valer ou o prazo acabar.
func (r *limitRunner) until(pane int, limit time.Duration, cond func(sgr string) bool) bool {
	for spent := time.Duration(0); ; spent += limitPoll {
		if cond(r.screen(pane)) {
			return true
		}
		if spent >= limit {
			return false
		}
		r.d.sleep(limitPoll)
	}
}

// limitBoxText: o texto na caixa de entrada (a sugestão apagada não conta).
func limitBoxText(sgr string) (string, bool) {
	t, _, ok := hibClaudeInput(hibScreenPlain(sgr))
	if hibPlaceholder.MatchString(t) {
		t = ""
	}
	return t, ok
}

// one: um terminal. why "" = o "continue" saiu; wrote = alguma tecla foi mandada.
func (r *limitRunner) one(pane int) (why string, wrote bool) {
	if r.d.agents()[pane] != "claude" {
		return limWhyNotClaude, false
	}
	if r.d.blocked(pane) {
		return limWhyHibernated, false
	}
	unlock, ok := r.d.lock(pane)
	if !ok {
		return limWhyBusy, false
	}
	defer unlock()
	// antes do "continue": o menu de limite e a tela de conta, em qualquer ordem
	menu := false
	for step := 0; ; step++ {
		v := claudeLimitVerdict(r.screen(pane))
		if (v.Menu && menu) || step > 2 {
			return limWhyMenuStays, wrote
		}
		if v.Move.Seen {
			if why := r.answerMove(pane, v.Move); why != "" {
				return why, true
			}
			wrote = true
			continue
		}
		if v.Why != "" && !(menu && v.Why == limWhyNone) { // o menu já provou o limite
			return v.Why, wrote
		}
		if !v.Menu {
			break
		}
		wrote = true
		if err := r.closeMenu(pane, v.Label); err != nil {
			return err.Error(), true
		}
		if !r.until(pane, limitBoxWait, func(s string) bool { return limitBoxFree(s) || claudeLimitVerdict(s).Move.Seen }) {
			return limWhyMenuStays, true
		}
		menu = true
	}
	if t, _ := limitBoxText(r.screen(pane)); t != "" {
		return limWhyTyped, wrote
	}
	if r.d.paste(pane, limitSay) != nil {
		return limWhyWrite, true
	}
	if !r.until(pane, limitEchoWait, func(s string) bool { t, _ := limitBoxText(s); return t == limitSay }) {
		return limWhyNoEcho, true
	}
	r.d.sleep(phoneEnterDelay("", limitSay)) // um Enter colado ao texto vira quebra de linha
	after, why := r.enter(pane)
	if why != "" || !after.Move.Seen {
		return why, true
	}
	// a tela de conta veio depois do Enter: responde e confere onde o "continue" foi parar
	if why := r.answerMove(pane, after.Move); why != "" {
		return why, true
	}
	s := r.screen(pane)
	if t, _ := limitBoxText(s); t == limitSay { // voltou para a caixa: só falta o Enter
		after, why = r.enter(pane)
		if why == "" && after.Move.Seen {
			why = limWhyAccount
		}
		return why, true
	}
	if plain := hibScreenPlain(s); !hibScreenLooksWorking(plain) && !limitSaid(plain) {
		return limWhyUnsure, true // não repete: pode já ter ido
	}
	return "", true
}

// enter: confirma o texto da caixa, confere que saiu e olha se o limite ainda vale.
func (r *limitRunner) enter(pane int) (after limitVerdict, why string) {
	if r.d.keys(pane, "\r") != nil {
		return after, limWhyWrite
	}
	if !r.until(pane, limitEchoWait, func(s string) bool { t, ok := limitBoxText(s); return s != "" && (!ok || t != limitSay) }) {
		return after, limWhyNotSent
	}
	r.d.sleep(limitAfter)
	after = claudeLimitVerdict(r.screen(pane))
	if after.Menu || after.Why == "" {
		return after, limWhyStill
	}
	return after, ""
}

// answerMove: responde à tela de troca de conta, só com a opção dela ligada.
func (r *limitRunner) answerMove(pane int, mv accountMove) (why string) {
	if !r.d.keep() {
		return limWhyAccount
	}
	label, why := mv.choice()
	if why != "" {
		return why
	}
	if err := r.closeMenu(pane, label); err != nil {
		return err.Error()
	}
	if !r.until(pane, limitBoxWait, func(s string) bool {
		v := claudeLimitVerdict(s)
		return !v.Move.Seen && (limitBoxFree(s) || v.Menu || v.Why == limWhyWorking)
	}) {
		return limWhyMenuStays
	}
	return ""
}

// limitBoxFree: a caixa de entrada está à vista, sem menu por cima.
func limitBoxFree(sgr string) bool {
	_, ok := limitBoxText(sgr)
	return ok && claudeMenuDetect(sgr) == nil
}

// closeMenu: leva o cursor até a opção, confere na tela e confirma.
func (r *limitRunner) closeMenu(pane int, label string) error {
	return menuPicker{
		menu:  func() (*agentMenu, error) { return claudeMenuDetect(r.screen(pane)), nil },
		keys:  func(k string) error { return r.d.keys(pane, k) },
		sleep: r.d.sleep,
		step:  60 * time.Millisecond,
		wait:  3 * time.Second,
		poll:  150 * time.Millisecond,
	}.pick(label)
}

// --- o vigia: "Fechar sozinho o menu de limite" e a troca de conta ---------------------

type limitSeen struct {
	account bool // tela de conta (senão, menu de limite)
	sel     int  // o cursor na última leitura
	tries   int
	told    bool
}

type limitAuto struct {
	r    *limitRunner
	seen map[int]*limitSeen
	next int // rodízio
}

func newLimitAuto(r *limitRunner) *limitAuto {
	return &limitAuto{r: r, seen: map[int]*limitSeen{}}
}

// batch: quem ler agora: primeiro os que já mostraram um menu, depois o rodízio.
func (a *limitAuto) batch() []int {
	alive := map[int]bool{}
	var out, rest []int
	for _, p := range a.r.claudes() {
		alive[p] = true
		if s := a.seen[p]; s != nil && !s.told && len(out) < limitAutoBatch-1 { // sobra uma vaga para o rodízio
			out = append(out, p)
		} else {
			rest = append(rest, p)
		}
	}
	for p := range a.seen {
		if !alive[p] {
			delete(a.seen, p)
		}
	}
	for n := len(rest); n > 0 && len(out) < limitAutoBatch; n-- {
		out = append(out, rest[a.next%len(rest)])
		a.next++
	}
	return out
}

// target: o que responder nesta tela com as opções ligadas (label "" e why "" = nada).
func (a *limitAuto) target(m *agentMenu, menus, accounts bool) (label, why string, account bool) {
	if menus {
		if l, _ := claudeLimitMenu(m); l != "" {
			return l, "", false
		}
	}
	if accounts {
		if mv := claudeAccountMove(m); mv.Seen {
			label, why = mv.choice()
			return label, why, true
		}
	}
	return "", "", false
}

// Tick: uma leitura. Só responde na segunda leitura seguida com o cursor no mesmo lugar:
// quem está escolhendo tem tempo.
func (a *limitAuto) Tick() {
	menus, accounts := a.r.d.auto(), a.r.d.keep()
	if !menus && !accounts {
		clear(a.seen)
		return
	}
	ids := a.batch()
	if len(ids) == 0 {
		return
	}
	screens := a.r.d.read(ids)
	for _, p := range ids {
		scr, ok := screens[p]
		if !ok || a.r.d.blocked(p) {
			continue
		}
		m := claudeMenuDetect(scr)
		label, why, account := a.target(m, menus, accounts)
		if label == "" && why == "" {
			delete(a.seen, p)
			continue
		}
		s := a.seen[p]
		if s == nil || s.account != account || (s.sel != m.Selected && s.tries == 0) {
			a.seen[p] = &limitSeen{account: account, sel: m.Selected}
			continue
		}
		if s.told {
			continue
		}
		if why != "" || s.tries >= limitAutoTries {
			s.told = true
			a.giveUp(p, account, why)
			continue
		}
		unlock, ok := a.r.d.lock(p)
		if !ok {
			continue
		}
		s.tries++
		err := a.r.closeMenu(p, label)
		unlock()
		res, detail := "ok", ""
		if err != nil {
			res, detail = "falhou", redactText(err.Error())
		}
		a.r.d.logf("LIMITE vigia pane=%d conta=%v resultado=%s tentativa=%d motivo=%s", p, account, res, s.tries, detail)
	}
}

func (a *limitAuto) giveUp(pane int, account bool, why string) {
	a.r.d.logf("LIMITE vigia pane=%d conta=%v resultado=desistiu motivo=%s", pane, account, why)
	who := fmt.Sprintf("%s (terminal #%d)", a.r.d.name(pane), pane)
	switch {
	case !account:
		a.r.d.warn("Menu de limite aberto", who+" mostra o menu de limite do Claude e o Studio não conseguiu fechar. Escolha a opção no terminal.")
	case why != "":
		a.r.d.warn("Troca de conta do Claude", who+" "+why+". Responda no terminal.")
	default:
		a.r.d.warn("Troca de conta do Claude", who+" pede confirmação da troca de conta e o Studio não conseguiu escolher. Responda no terminal.")
	}
}

func (h *hub) runLimitAuto(ctx context.Context) {
	a := newLimitAuto(h.limitRunner())
	t := time.NewTicker(limitAutoEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.Tick()
		}
	}
}

// --- ligação ao hub e rotas ------------------------------------------------------------

func (st *settingsStore) limitAutoClose() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.LimitMenuClose
}

func (st *settingsStore) setLimitAutoClose(on bool) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.LimitMenuClose = on
	return st.saveLocked()
}

// paneScrolled: a tela guardada está rolada para o histórico (não é a de agora).
func (h *hub) paneScrolled(pane int) bool {
	h.mu.Lock()
	raw := h.screens[pane]
	h.mu.Unlock()
	var ev struct {
		Offset int `json:"offset"`
	}
	return raw != nil && json.Unmarshal(raw, &ev) == nil && ev.Offset > 0
}

func (h *hub) limitRunner() *limitRunner {
	h.limitOnce.Do(func() {
		h.limit = newLimitRunner(limitDeps{
			agents: func() map[int]string { m, _ := h.paneAgentsNow(); return m },
			name: func(pane int) string {
				p, _ := h.paneLite(pane)
				if p.Title == "" {
					return fmt.Sprintf("Terminal %d", pane)
				}
				return p.Title
			},
			read: func(panes []int) map[int]string {
				m := h.paneScreensFresh(panes)
				for p := range m {
					if h.paneScrolled(p) {
						delete(m, p)
					}
				}
				return m
			},
			keys: h.sendKeys,
			paste: func(pane int, text string) error {
				if h.bridge == nil {
					return errBridgeDown
				}
				return h.bridge.write(map[string]any{"op": "paste", "pane_id": pane, "data": text})
			},
			lock:    h.lockPaneInput,
			blocked: func(pane int) bool { return h.hib != nil && h.hib.InputBlocked(pane) },
			sleep:   time.Sleep,
			auto:    func() bool { return !h.readOnly && h.bridge != nil && settings.limitAutoClose() },
			keep:    func() bool { return !h.readOnly && h.bridge != nil && settings.agentResume().AccountKeep },
			warn:    trayBalloon,
			logf:    func(format string, args ...any) { eventsLog.note("studio", format, args...) },
			spawn:   func(f func()) { go f() },
		})
	})
	return h.limit
}

// lockPaneInput: nem uma escolha de menu nem uma mensagem do celular entra no meio.
func (h *hub) lockPaneInput(pane int) (func(), bool) {
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	menu := mu.(*sync.Mutex)
	if !menu.TryLock() {
		return nil, false
	}
	lane := h.phoneMsgs.lane(pane)
	if !lane.TryLock() {
		menu.Unlock()
		return nil, false
	}
	return func() { lane.Unlock(); menu.Unlock() }, true
}

// serveLimitStopped:
//
//	GET  /api/limite-parados                        -> {auto_close, panes, run}
//	GET  /api/limite-parados/run                    -> {running, items} (não lê tela)
//	POST /api/limite-parados/run      {panes}       -> idem; 409 = já há uma em andamento
//	GET  /api/limite-parados/settings               -> {auto_close}
//	POST /api/limite-parados/settings {auto_close}
func (s *server) serveLimitStopped(w http.ResponseWriter, r *http.Request, remoteKey string) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if remoteKey != "" {
		fail(http.StatusForbidden, "Só no Studio deste computador.")
		return
	}
	h := s.hub
	sub := strings.TrimPrefix(r.URL.Path, "/api/limite-parados")
	if r.Method != http.MethodGet && r.Method != http.MethodPost || (sub == "" && r.Method != http.MethodGet) {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodPost && h.readOnly {
		fail(http.StatusForbidden, "modo somente leitura")
		return
	}
	run := h.limitRunner()
	var body struct {
		Panes []int `json:"panes"`
		Auto  *bool `json:"auto_close"`
	}
	if r.Method == http.MethodPost && json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil {
		fail(http.StatusBadRequest, "pedido inválido")
		return
	}
	switch sub {
	case "":
		writeJSON(w, http.StatusOK, map[string]any{"auto_close": settings.limitAutoClose(), "panes": run.List(), "run": run.View()})
	case "/run":
		if r.Method == http.MethodPost {
			if len(body.Panes) == 0 || len(body.Panes) > 500 {
				fail(http.StatusBadRequest, "escolha ao menos um terminal")
				return
			}
			if !run.Start(body.Panes) {
				fail(http.StatusConflict, "Já há uma continuação em andamento.")
				return
			}
		}
		writeJSON(w, http.StatusOK, run.View())
	case "/settings":
		if r.Method == http.MethodPost {
			if body.Auto == nil {
				fail(http.StatusBadRequest, "pedido inválido")
				return
			}
			if err := settings.setLimitAutoClose(*body.Auto); err != nil {
				fail(http.StatusInternalServerError, err.Error())
				return
			}
			eventsLog.note("studio", "LIMITE opcao fechar_menu=%v", *body.Auto)
		}
		writeJSON(w, http.StatusOK, map[string]bool{"auto_close": settings.limitAutoClose()})
	default:
		http.NotFound(w, r)
	}
}
