package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// As telas deste arquivo são MONTADAS: ninguém capturou ainda o menu de limite num terminal
// de verdade. Os textos vêm das cadeias do claude.exe de 27/12/2026; as cores e a
// disposição seguem as telas reais de testdata/claude_menu_screens.json.

const (
	limAccent = "\x1b[38:2::87:105:247m"
	limGray   = "\x1b[38:2::102:102:102m"
	limOff    = "\x1b[39m"
	limWait   = "Wait here, then continue automatically at 3pm"
	limBuy    = "Request more usage"
)

var limRule = strings.Repeat("─", 60)

const limLine = "  ⎿  You've hit your session limit · resets 3pm (America/Sao_Paulo)"

type limStyle struct{ numbered, footer bool }

func limitMenuScreen(st limStyle, sel int, opts ...string) string {
	var b strings.Builder
	b.WriteString("❯ arruma o teste\n\n" + limLine + "\n\n" + limGray + limRule + "\n" + limOff)
	b.WriteString("  \x1b[1mWhat do you want to do?\x1b[0m\n\n")
	for i, o := range opts {
		if st.numbered {
			o = fmt.Sprintf("%d. %s", i+1, o)
		}
		if i == sel {
			b.WriteString("  " + limAccent + "❯" + limOff + " " + limAccent + o + limOff + "\n")
		} else {
			b.WriteString("    " + o + "\n")
		}
	}
	if st.footer {
		b.WriteString("\n  " + limGray + "Enter to confirm · Esc to cancel" + limOff + "\n")
	}
	return b.String()
}

func limitBox(history, typed string) string {
	return history + "\n\n" + limRule + "\n❯ " + typed + "\n" + limRule + "\n  ? for shortcuts\n"
}

func TestLimitMenuFound(t *testing.T) {
	for _, st := range []limStyle{{true, true}, {false, true}, {true, false}, {false, false}} {
		for sel := 0; sel < 3; sel++ {
			m := claudeMenuDetect(limitMenuScreen(st, sel, limWait, limBuy, limitStopText))
			label, limit := claudeLimitMenu(m)
			if !limit || label != limitStopText {
				t.Errorf("%+v cursor %d: %q %v (%+v)", st, sel, label, limit, m)
			}
		}
	}
	// terminal estreito: o rótulo quebra em duas linhas
	m := claudeMenuDetect(limitMenuScreen(limStyle{true, true}, 0, "Upgrade your plan", "Stop and wait for limit to\n       reset"))
	if label, limit := claudeLimitMenu(m); !limit || label != "Stop and wait for limit to" {
		t.Errorf("quebrado: %q %v", label, limit)
	}
}

// "Wait here, then continue automatically" é outra opção: o menu é de limite, sem escolha.
func TestLimitMenuWithoutStop(t *testing.T) {
	m := claudeMenuDetect(limitMenuScreen(limStyle{true, true}, 0, limWait, limBuy))
	if label, limit := claudeLimitMenu(m); !limit || label != "" {
		t.Fatalf("%q %v", label, limit)
	}
	for _, o := range []string{"Stop and wait", "Don't stop and wait for limit to reset", "Stop and wait for limit to reset then upgrade"} {
		m := &agentMenu{Options: []agentMenuOption{{Label: o}, {Label: limBuy}}}
		if label, _ := claudeLimitMenu(m); label != "" {
			t.Errorf("escolheria %q", o)
		}
	}
	// duas iguais: dúvida, não escolhe
	if label, _ := claudeLimitMenu(&agentMenu{Options: []agentMenuOption{{Label: limitStopText}, {Label: limitStopText}}}); label != "" {
		t.Error("escolheu com duas opções iguais")
	}
}

// Nenhuma tela real de outro menu vira menu de limite.
func TestLimitMenuNotOthers(t *testing.T) {
	for _, c := range loadMenuFixtures(t) {
		if _, limit := claudeLimitMenu(claudeMenuDetect(c.Screen)); limit {
			t.Errorf("%s virou menu de limite", c.Name)
		}
	}
}

func TestLimitVerdict(t *testing.T) {
	menu := limitMenuScreen(limStyle{true, true}, 0, limitStopText, limBuy)
	perm := ""
	for _, c := range loadMenuFixtures(t) {
		if c.Name == "real: pedido de permissão do Bash" {
			perm = c.Screen
		}
	}
	cases := []struct {
		name, screen string
		why          string
		menu         bool
	}{
		{"menu aberto", menu, "", true},
		{"menu sem a opção", limitMenuScreen(limStyle{true, true}, 0, limWait, limBuy), limWhyNoStop, true},
		{"parado no aviso", limitBox("❯ arruma\n\n"+limLine, ""), "", false},
		{"aviso + /rate-limit-options", limitBox("❯ arruma\n"+limLine+"\n\n❯ /rate-limit-options\n  ⎿  dispensado", ""), "", false},
		{"limite de gasto do mês", limitBox("  ⎿  You've hit your monthly spend limit · /usage-credits to raise it", ""), "", false},
		{"sem créditos", limitBox("  ⎿  You're out of usage credits · /usage-credits to buy more", ""), "", false},
		{"sugestão na caixa", limitBox(limLine, `Try "fix lint errors"`), "", false},
		{"texto digitado", limitBox(limLine, "espera aí"), limWhyTyped, false},
		{"trabalhando", limitBox(limLine+"\n\n✻ Thinking… (3s · esc to interrupt)", ""), limWhyWorking, false},
		{"permissão", perm, limWhyAsking, false},
		{"sem limite", limitBox("● Pronto.", ""), limWhyNone, false},
		{"limite antigo, já respondeu", limitBox(limLine+"\n\n❯ continue\n\n● Terminei tudo.", ""), limWhyNone, false},
		{"limite do modo rápido não para", limitBox("  ⎿  You've hit your fast limit", ""), limWhyNone, false},
		{"parou de novo depois do continue", limitBox(limLine+"\n\n❯ continue\n"+limLine, ""), "", false},
		{"sem caixa", "PS C:\\>", limWhyNoBox, false},
		{"tela vazia", "", limWhyNoScreen, false},
	}
	for _, c := range cases {
		v := claudeLimitVerdict(c.screen)
		if v.Why != c.why || v.Menu != c.menu {
			t.Errorf("%s: %+v, queria %q menu=%v", c.name, v, c.why, c.menu)
		}
	}
}

// limTerm: um Claude parado no menu (ou na caixa), que reage às teclas.
type limTerm struct {
	opts   []string
	sel    int
	menu   bool
	box    string
	hist   string
	frozen bool // as setas não andam
	deaf   bool // a caixa não mostra o texto colado
	stuck  bool // o Enter não tira o texto da caixa
	again  bool // o limite ainda vale: o menu volta
	enters []string
	pastes []string
}

func (f *limTerm) screen() string {
	if f.menu {
		return limitMenuScreen(limStyle{true, true}, f.sel, f.opts...)
	}
	return limitBox(f.hist, f.box)
}

func (f *limTerm) keys(k string) {
	switch {
	case k == keyDown && f.menu && !f.frozen:
		f.sel = min(f.sel+1, len(f.opts)-1)
	case k == keyUp && f.menu && !f.frozen:
		f.sel = max(f.sel-1, 0)
	case k == "\r" && f.menu:
		f.enters = append(f.enters, f.opts[f.sel])
		f.menu = false
	case k == "\r":
		f.enters = append(f.enters, "caixa:"+f.box)
		if f.stuck {
			return
		}
		f.hist, f.box = f.hist+"\n\n❯ "+f.box, ""
		if f.again {
			f.menu = true
		} else {
			f.hist += "\n\n✻ Thinking… (esc to interrupt)"
		}
	}
}

func (f *limTerm) paste(s string) {
	f.pastes = append(f.pastes, s)
	if !f.deaf {
		f.box += s
	}
}

type limHarness struct {
	terms  map[int]*limTerm
	agents map[int]string
	order  []string // o que foi escrito, por terminal
	reads  []int
	sleeps time.Duration
	auto   bool
	warns  []string
	block  map[int]bool
}

func (h *limHarness) deps() limitDeps {
	return limitDeps{
		agents: func() map[int]string { return h.agents },
		name:   func(p int) string { return fmt.Sprintf("t%d", p) },
		read: func(ids []int) map[int]string {
			out := map[int]string{}
			for _, id := range ids {
				h.reads = append(h.reads, id)
				if f := h.terms[id]; f != nil {
					out[id] = f.screen()
				}
			}
			return out
		},
		keys: func(p int, k string) error {
			h.order = append(h.order, fmt.Sprintf("%d", p))
			h.terms[p].keys(k)
			return nil
		},
		paste: func(p int, s string) error {
			h.order = append(h.order, fmt.Sprintf("%d", p))
			h.terms[p].paste(s)
			return nil
		},
		lock:    func(int) (func(), bool) { return func() {}, true },
		blocked: func(p int) bool { return h.block[p] },
		sleep:   func(d time.Duration) { h.sleeps += d },
		auto:    func() bool { return h.auto },
		keep:    func() bool { return false },
		warn:    func(_, text string) { h.warns = append(h.warns, text) },
		logf:    func(string, ...any) {},
		spawn:   func(f func()) { f() },
	}
}

func newLimHarness(terms map[int]*limTerm) *limHarness {
	h := &limHarness{terms: terms, agents: map[int]string{}, block: map[int]bool{}}
	for p := range terms {
		h.agents[p] = "claude"
	}
	return h
}

func one(t *testing.T, f *limTerm) limitItem {
	t.Helper()
	h := newLimHarness(map[int]*limTerm{1: f})
	r := newLimitRunner(h.deps())
	if !r.Start([]int{1, 1}) { // repetido na lista: um envio só
		t.Fatal("não começou")
	}
	v := r.View()
	if v.Running || len(v.Items) != 1 {
		t.Fatalf("%+v", v)
	}
	return v.Items[0]
}

func TestLimitContinueClosesMenuThenContinues(t *testing.T) {
	f := &limTerm{menu: true, opts: []string{limWait, limBuy, limitStopText}, hist: limLine}
	it := one(t, f)
	if it.State != "ok" || strings.Join(f.enters, "|") != limitStopText+"|caixa:continue" || len(f.pastes) != 1 {
		t.Fatalf("%+v enters=%q pastes=%q", it, f.enters, f.pastes)
	}
}

func TestLimitContinueAtPrompt(t *testing.T) {
	f := &limTerm{hist: limLine}
	if it := one(t, f); it.State != "ok" || strings.Join(f.enters, "|") != "caixa:continue" {
		t.Fatalf("%+v %q", it, f.enters)
	}
}

// Sem a opção, ou com o cursor preso, nenhum Enter sai.
func TestLimitContinueNeverBlindEnter(t *testing.T) {
	for name, f := range map[string]*limTerm{
		"sem a opção":    {menu: true, opts: []string{limWait, limBuy}},
		"cursor parado":  {menu: true, opts: []string{limBuy, limitStopText}, frozen: true},
		"caixa não ecoa": {hist: limLine, deaf: true},
		"texto digitado": {hist: limLine, box: "meu texto"},
	} {
		it := one(t, f)
		if it.State != "fora" || it.Why == "" || len(f.enters) != 0 {
			t.Errorf("%s: %+v enters=%q", name, it, f.enters)
		}
	}
}

func TestLimitContinueReportsNotSent(t *testing.T) {
	f := &limTerm{hist: limLine, stuck: true}
	if it := one(t, f); it.State != "fora" || len(f.enters) != 1 {
		t.Fatalf("Enter perdido: %+v %q", it, f.enters)
	}
	f = &limTerm{hist: limLine, again: true, opts: []string{limitStopText, limBuy}}
	if it := one(t, f); it.State != "fora" || it.Why != limWhyStill || len(f.pastes) != 1 {
		t.Fatalf("limite ainda vale: %+v %q", it, f.pastes)
	}
}

func TestLimitContinueSkipsOthersAndGoesOneByOne(t *testing.T) {
	h := newLimHarness(map[int]*limTerm{1: {hist: limLine}, 2: {hist: limLine}, 3: {hist: limLine}, 4: {hist: limLine}})
	h.agents[3] = "codex"
	h.block[4] = true
	r := newLimitRunner(h.deps())
	r.Start([]int{1, 2, 3, 4, 9})
	got := map[int]limitItem{}
	for _, it := range r.View().Items {
		got[it.Pane] = it
	}
	if got[1].State != "ok" || got[2].State != "ok" || got[3].Why != limWhyNotClaude || got[4].Why != limWhyHibernated || got[9].Why != limWhyNotClaude {
		t.Fatalf("%+v", got)
	}
	if s := strings.Join(h.order, ""); s != "1122" {
		t.Fatalf("intercalou: %s", s)
	}
	if h.sleeps < limitGap {
		t.Fatal("sem intervalo entre terminais")
	}
}

func TestLimitContinueSingleRun(t *testing.T) {
	h := newLimHarness(map[int]*limTerm{1: {hist: limLine}})
	d := h.deps()
	var later func()
	d.spawn = func(f func()) { later = f }
	r := newLimitRunner(d)
	if !r.Start([]int{1}) || r.Start([]int{1}) {
		t.Fatal("duas execuções ao mesmo tempo")
	}
	later()
	if len(h.terms[1].pastes) != 1 || !r.Start([]int{1}) {
		t.Fatal("não liberou depois de acabar")
	}
}

func TestLimitList(t *testing.T) {
	h := newLimHarness(map[int]*limTerm{1: {menu: true, opts: []string{limitStopText, limBuy}}, 2: {hist: limLine}, 3: {hist: "● Pronto."}, 4: {hist: limLine}})
	h.agents[4] = "codex"
	l := newLimitRunner(h.deps()).List()
	if len(l) != 3 || !l[0].Menu || l[0].Why != "" || l[1].Menu || l[1].Why != "" || l[2].Why != limWhyNone || !l[2].None || l[1].None || l[0].Name != "t1" {
		t.Fatalf("%+v", l)
	}
	if len(h.order) != 0 {
		t.Fatal("a lista escreveu num terminal")
	}
}

// --- fechar sozinho -------------------------------------------------------------

func TestLimitAutoOffCostsNothing(t *testing.T) {
	h := newLimHarness(map[int]*limTerm{1: {menu: true, opts: []string{limitStopText, limBuy}}})
	a := newLimitAuto(newLimitRunner(h.deps()))
	a.Tick()
	a.Tick()
	if len(h.reads) != 0 || len(h.order) != 0 {
		t.Fatalf("desligada leu %v e escreveu %v", h.reads, h.order)
	}
}

func TestLimitAutoClosesOnSecondLookWithoutContinue(t *testing.T) {
	f := &limTerm{menu: true, opts: []string{limBuy, limitStopText}, hist: limLine}
	h := newLimHarness(map[int]*limTerm{1: f, 2: {hist: limLine}, 3: {menu: true, opts: []string{limitStopText, limBuy}}})
	h.agents[3] = "codex"
	h.auto = true
	a := newLimitAuto(newLimitRunner(h.deps()))
	a.Tick()
	if len(f.enters) != 0 {
		t.Fatal("fechou na primeira leitura: a pessoa pode estar escolhendo")
	}
	a.Tick()
	a.Tick()
	if strings.Join(f.enters, "|") != limitStopText || len(f.pastes)+len(h.terms[2].pastes)+len(h.terms[3].enters) != 0 {
		t.Fatalf("enters=%q", f.enters)
	}
}

// A pessoa está mexendo no menu (o cursor andou): não fecha por cima dela.
func TestLimitAutoWaitsForPerson(t *testing.T) {
	f := &limTerm{menu: true, opts: []string{limWait, limBuy, limitStopText}}
	h := newLimHarness(map[int]*limTerm{1: f})
	h.auto = true
	a := newLimitAuto(newLimitRunner(h.deps()))
	a.Tick()
	f.sel = 1
	a.Tick()
	if len(f.enters) != 0 {
		t.Fatal("fechou com a pessoa escolhendo")
	}
}

func TestLimitAutoTwoTriesThenWarnsOnce(t *testing.T) {
	f := &limTerm{menu: true, opts: []string{limBuy, limitStopText}, frozen: true}
	h := newLimHarness(map[int]*limTerm{1: f})
	h.auto = true
	a := newLimitAuto(newLimitRunner(h.deps()))
	for i := 0; i < 8; i++ {
		a.Tick()
	}
	if len(f.enters) != 0 || len(h.warns) != 1 || a.seen[1].tries != limitAutoTries {
		t.Fatalf("enters=%q avisos=%q %+v", f.enters, h.warns, a.seen[1])
	}
	// o menu sumiu e voltou: vale de novo
	f.menu = false
	a.Tick()
	f.menu, f.frozen, f.sel = true, false, 0
	a.Tick()
	a.Tick()
	if strings.Join(f.enters, "|") != limitStopText {
		t.Fatalf("não rearmou: %q", f.enters)
	}
}

// Leitura leve: no máximo limitAutoBatch terminais por vez, em rodízio.
func TestLimitAutoReadsInTurns(t *testing.T) {
	terms := map[int]*limTerm{}
	for i := 1; i <= 20; i++ {
		terms[i] = &limTerm{hist: "● Pronto."}
	}
	h := newLimHarness(terms)
	h.auto = true
	a := newLimitAuto(newLimitRunner(h.deps()))
	seen := map[int]bool{}
	for i := 0; i < 3; i++ {
		h.reads = nil
		a.Tick()
		if len(h.reads) > limitAutoBatch {
			t.Fatalf("leu %d", len(h.reads))
		}
		for _, p := range h.reads {
			seen[p] = true
		}
	}
	if len(seen) != 20 {
		t.Fatalf("rodízio leu só %d", len(seen))
	}
}

// --- rotas e opção ---------------------------------------------------------------

func TestLimitRoutes(t *testing.T) {
	dir := t.TempDir()
	old := settings
	settings = &settingsStore{}
	settings.load(dir)
	t.Cleanup(func() { settings = old })
	h := newHub(false)
	s := &server{hub: h}
	do := func(method, url, body, remote string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.route(w, httptest.NewRequest(method, url, strings.NewReader(body)), remote)
		return w
	}
	var v struct {
		Auto  bool        `json:"auto_close"`
		Panes []limitPane `json:"panes"`
	}
	w := do(http.MethodGet, "/api/limite-parados", "", "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Auto || v.Panes == nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if w = do(http.MethodPost, "/api/limite-parados/settings", `{"auto_close":true}`, ""); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	again := &settingsStore{}
	again.load(dir)
	if !again.limitAutoClose() {
		t.Fatal("a opção não ficou gravada")
	}
	for _, c := range []struct {
		method, url, body, remote string
		code                      int
	}{
		{http.MethodGet, "/api/limite-parados", "", "remoto", 403},
		{http.MethodPost, "/api/limite-parados/run", `{"panes":[1]}`, "remoto", 403},
		{http.MethodPost, "/api/limite-parados/run", `{"panes":[]}`, "", 400},
		{http.MethodPost, "/api/limite-parados/settings", `{}`, "", 400},
		{http.MethodDelete, "/api/limite-parados/run", "", "", 405},
	} {
		if w := do(c.method, c.url, c.body, c.remote); w.Code != c.code {
			t.Errorf("%s %s: %d, queria %d", c.method, c.url, w.Code, c.code)
		}
	}
	h.readOnly = true
	if w := do(http.MethodPost, "/api/limite-parados/run", `{"panes":[1]}`, ""); w.Code != 403 {
		t.Errorf("somente leitura: %d", w.Code)
	}
}

func TestTrayLimitItem(t *testing.T) {
	items := trayMenu(nil, true, CPULimitState{}, RAMLimitState{})
	at, kill := -1, -1
	for i, it := range items {
		if it.ID == trayLimit {
			at = i
		}
		if it.ID == trayKillAll {
			kill = i
		}
	}
	if at < 0 || kill-at < 4 {
		t.Fatalf("item em %d, Encerrar tudo em %d", at, kill)
	}
	for _, it := range trayMenu(nil, false, CPULimitState{}, RAMLimitState{}) {
		if it.ID == trayLimit && !it.Grayed {
			t.Fatal("sem host o item fica cinza")
		}
	}
}
