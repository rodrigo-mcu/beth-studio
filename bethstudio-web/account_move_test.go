package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Telas MONTADAS com as cadeias do Claude Code 2.1.358; o título e a ordem das opções não
// foram vistos num terminal de verdade. Contas fictícias.

const (
	mvNew    = "nova@exemplo.test"
	mvAlways = "Continue, and don't ask again for " + mvNew
	mvOnce   = "Continue"
	mvLogin  = "Change login"
	mvExit   = "Exit Claude Code"
)

func moveScreen(st limStyle, title string, sel int, opts ...string) string {
	var b strings.Builder
	b.WriteString(limGray + limRule + "\n" + limOff)
	if title != "" {
		b.WriteString("  \x1b[1m" + title + "\x1b[0m\n\n")
	}
	b.WriteString("  Started as    antiga@exemplo.test\n  Using         " + mvNew + "\n\n")
	b.WriteString("  " + limGray + "Its organization's admins may be able to read it." + limOff + "\n\n")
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

func TestAccountMoveFound(t *testing.T) {
	for _, st := range []limStyle{{true, true}, {false, true}, {true, false}, {false, false}} {
		for _, title := range []string{"Continue this session as " + mvNew + "?", ""} {
			for sel := 0; sel < 4; sel++ {
				mv := claudeAccountMove(claudeMenuDetect(moveScreen(st, title, sel, mvExit, mvLogin, mvOnce, mvAlways)))
				if !mv.Seen || mv.Always != mvAlways || mv.Once != mvOnce || mv.APIKey {
					t.Errorf("%+v %q cursor %d: %+v", st, title, sel, mv)
				}
			}
		}
	}
	// rótulo quebrado em terminal estreito
	mv := claudeAccountMove(claudeMenuDetect(moveScreen(limStyle{true, true}, "", 0, mvExit, "Continue, and don't ask again for\n       "+mvNew)))
	if mv.Always != "Continue, and don't ask again for" || mv.Once != "" {
		t.Errorf("quebrado: %+v", mv)
	}
}

func TestAccountMoveNotOthers(t *testing.T) {
	for _, c := range loadMenuFixtures(t) {
		if mv := claudeAccountMove(claudeMenuDetect(c.Screen)); mv.Seen {
			t.Errorf("%s virou troca de conta: %+v", c.Name, mv)
		}
	}
	for i, m := range []*agentMenu{
		{Title: "Deploy", Options: []agentMenuOption{{Label: mvOnce}, {Label: mvExit}}},            // sem "Started as"
		{Title: "Started as root", Options: []agentMenuOption{{Label: mvOnce}, {Label: "Cancel"}}}, // "Continue" de outra pergunta
		{Title: "Pick", Options: []agentMenuOption{{Label: mvAlways}, {Label: mvExit}}},            // sem cabeçalho
		{Title: "Started as x", Options: []agentMenuOption{{Label: mvLogin}, {Label: mvExit}}},     // nada para continuar
	} {
		if mv := claudeAccountMove(m); mv.Always != "" || mv.Once != "" {
			t.Errorf("caso %d: %+v", i, mv)
		}
	}
}

func TestAccountMoveChoice(t *testing.T) {
	for _, c := range []struct {
		mv         accountMove
		label, why string
	}{
		{accountMove{Seen: true, Always: mvAlways, Once: mvOnce}, mvAlways, ""},
		{accountMove{Seen: true, Once: mvOnce}, mvOnce, ""},
		{accountMove{Seen: true}, "", limWhyNoContinue},
		{accountMove{Seen: true, Always: mvAlways, APIKey: true}, "", limWhyAPIKey},
	} {
		if l, w := c.mv.choice(); l != c.label || w != c.why {
			t.Errorf("%+v: %q %q", c.mv, l, w)
		}
	}
	scr := strings.Replace(moveScreen(limStyle{true, true}, "", 0, mvExit, mvAlways), "Using         "+mvNew, "Using         an API key", 1)
	if mv := claudeAccountMove(claudeMenuDetect(scr)); !mv.APIKey {
		t.Errorf("chave de API não reconhecida: %+v", mv)
	}
}

// moveTerm: a tela de conta aparece por cima do que o limTerm mostra.
type moveTerm struct {
	limTerm
	opts2     []string
	cur       int
	asking    bool
	afterSend bool // aparece depois do Enter do "continue"
	giveBack  bool // o texto volta para a caixa depois da resposta
	lose      bool // o texto some: nem na caixa nem na conversa
	picked    []string
}

func (f *moveTerm) screen() string {
	if f.asking {
		return moveScreen(limStyle{true, true}, "Continue this session as "+mvNew+"?", f.cur, f.opts2...)
	}
	return f.limTerm.screen()
}

func (f *moveTerm) key(k string) {
	if !f.asking {
		before := f.hist
		typed := f.box
		f.limTerm.keys(k)
		if k == "\r" && f.afterSend && typed != "" {
			f.afterSend, f.asking = false, true
			if f.giveBack || f.lose {
				f.hist, f.box = before, ""
			}
			if f.giveBack {
				f.box = typed
			}
		}
		return
	}
	switch {
	case k == keyDown && !f.frozen:
		f.cur = min(f.cur+1, len(f.opts2)-1)
	case k == keyUp && !f.frozen:
		f.cur = max(f.cur-1, 0)
	case k == "\r":
		f.picked = append(f.picked, f.opts2[f.cur])
		f.asking = false
	}
}

type moveHarness struct {
	limHarness
	keep bool
	term *moveTerm
}

func newMoveHarness(f *moveTerm, keep bool) *moveHarness {
	h := &moveHarness{limHarness: *newLimHarness(map[int]*limTerm{}), keep: keep, term: f}
	h.agents[1] = "claude"
	return h
}

func (h *moveHarness) deps() limitDeps {
	d := h.limHarness.deps()
	d.keep = func() bool { return h.keep }
	d.read = func(ids []int) map[int]string {
		h.reads = append(h.reads, ids...)
		return map[int]string{1: h.term.screen()}
	}
	d.keys = func(_ int, k string) error { h.term.key(k); return nil }
	d.paste = func(_ int, s string) error { h.term.paste(s); return nil }
	return d
}

func runMove(t *testing.T, f *moveTerm, keep bool) limitItem {
	t.Helper()
	r := newLimitRunner(newMoveHarness(f, keep).deps())
	r.Start([]int{1})
	return r.View().Items[0]
}

func moveOpts() []string { return []string{mvExit, mvLogin, mvOnce, mvAlways} }

func TestContinueAccountScreenBefore(t *testing.T) {
	f := &moveTerm{limTerm: limTerm{hist: limLine}, opts2: moveOpts(), asking: true}
	if it := runMove(t, f, false); it.State != "fora" || it.Why != limWhyAccount || len(f.picked)+len(f.pastes) != 0 {
		t.Fatalf("desligada: %+v %q", it, f.picked)
	}
	if it := runMove(t, f, true); it.State != "ok" || strings.Join(f.picked, "|") != mvAlways || len(f.pastes) != 1 {
		t.Fatalf("ligada: %+v %q %q", it, f.picked, f.pastes)
	}
	// respondeu, mas o Claude não estava parado pelo limite: nada de "continue"
	f = &moveTerm{limTerm: limTerm{hist: "● Pronto."}, opts2: moveOpts(), asking: true}
	if it := runMove(t, f, true); it.Why != limWhyNone || len(f.pastes) != 0 {
		t.Fatalf("sem limite: %+v %q", it, f.pastes)
	}
}

func TestContinueAccountScreenAfter(t *testing.T) {
	mk := func() *moveTerm {
		return &moveTerm{limTerm: limTerm{hist: limLine}, opts2: moveOpts(), afterSend: true}
	}
	f := mk()
	if it := runMove(t, f, false); it.Why != limWhyAccount || len(f.picked) != 0 {
		t.Fatalf("desligada: %+v %q", it, f.picked)
	}
	f = mk() // já foi enviado: não repete
	if it := runMove(t, f, true); it.State != "ok" || len(f.pastes) != 1 || len(f.enters) != 1 {
		t.Fatalf("enviado: %+v pastes=%q enters=%q", it, f.pastes, f.enters)
	}
	f = mk() // voltou para a caixa: só falta o Enter
	f.giveBack = true
	if it := runMove(t, f, true); it.State != "ok" || len(f.pastes) != 1 || len(f.enters) != 2 {
		t.Fatalf("na caixa: %+v pastes=%q enters=%q", it, f.pastes, f.enters)
	}
	f = mk() // sumiu: não sabe, não repete
	f.lose = true
	if it := runMove(t, f, true); it.State != "fora" || it.Why != limWhyUnsure || len(f.pastes) != 1 {
		t.Fatalf("sumiu: %+v %q", it, f.pastes)
	}
}

func TestLimitListAccountScreen(t *testing.T) {
	f := &moveTerm{opts2: moveOpts(), asking: true}
	if l := newLimitRunner(newMoveHarness(f, false).deps()).List(); l[0].Why != limWhyAccount || !l[0].Account {
		t.Fatalf("%+v", l)
	}
	if l := newLimitRunner(newMoveHarness(f, true).deps()).List(); l[0].Why != "" || !l[0].Account {
		t.Fatalf("%+v", l)
	}
}

func TestAutoAccountKeep(t *testing.T) {
	run := func(f *moveTerm, keep, auto bool, n int) *moveHarness {
		h := newMoveHarness(f, keep)
		h.auto = auto
		a := newLimitAuto(newLimitRunner(h.deps()))
		for i := 0; i < n; i++ {
			a.Tick()
		}
		return h
	}
	f := &moveTerm{opts2: moveOpts(), asking: true}
	if run(f, false, true, 4); len(f.picked) != 0 {
		t.Fatalf("só o menu de limite ligado respondeu à conta: %q", f.picked)
	}
	if run(f, true, false, 1); len(f.picked) != 0 {
		t.Fatal("respondeu na primeira leitura")
	}
	if run(f, true, false, 3); strings.Join(f.picked, "|") != mvAlways {
		t.Fatalf("%q", f.picked)
	}
	f = &moveTerm{opts2: []string{mvExit, mvOnce}, asking: true}
	if run(f, true, false, 3); strings.Join(f.picked, "|") != mvOnce {
		t.Fatalf("só Continue: %q", f.picked)
	}
	f = &moveTerm{opts2: []string{mvExit, mvAlways}, asking: true, limTerm: limTerm{frozen: true}}
	if h := run(f, true, false, 8); len(f.picked) != 0 || len(h.warns) != 1 || strings.Contains(h.warns[0], "@") {
		t.Fatalf("cursor parado: %q %q", f.picked, h.warns)
	}
	// só a conta ligada: não mexe no menu de limite
	f = &moveTerm{limTerm: limTerm{menu: true, opts: []string{limitStopText, limBuy}}}
	if run(f, true, false, 4); len(f.enters) != 0 {
		t.Fatalf("fechou o menu de limite: %q", f.enters)
	}
}

// --- "Ao retomar, aceitar copiar a conversa" (a opção antiga) diante da tela nova ---------

func resumeMove(f *moveTerm, copyOn, keep bool) (warns, logs []string) {
	now := time.Unix(1_800_000_000, 0)
	w := newAcctWatch(acctDeps{
		enabled: func() bool { return copyOn },
		keep:    func() bool { return keep },
		now:     func() time.Time { return now },
		read:    func([]int) map[int]string { return map[int]string{1: f.screen()} },
		keys:    func(_ int, k string) error { f.key(k); return nil },
		sleep:   func(time.Duration) {},
		logf:    func(s string, a ...any) { logs = append(logs, fmt.Sprintf(s, a...)) },
		life:    func(s string) { logs = append(logs, s) },
		warn:    func(_, s string) { warns = append(warns, s) },
		spawn:   func(func()) {},
	})
	w.Watch(1, "teste", "")
	for i := 0; i < 5; i++ {
		w.Tick()
	}
	return warns, logs
}

func TestResumeCopyOptionOnMoveScreen(t *testing.T) {
	f := &moveTerm{opts2: moveOpts(), asking: true}
	warns, logs := resumeMove(f, true, false)
	if strings.Join(f.picked, "|") != mvOnce || len(warns) != 0 {
		t.Fatalf("com Continue simples: %q %q", f.picked, warns)
	}
	f = &moveTerm{opts2: []string{mvExit, mvLogin, mvAlways}, asking: true}
	warns, more := resumeMove(f, true, false)
	if len(f.picked) != 0 || len(warns) != 1 {
		t.Fatalf("sem Continue simples: %q %q", f.picked, warns)
	}
	for _, l := range append(append(logs, more...), warns...) {
		if strings.Contains(l, "exemplo.test") {
			t.Errorf("conta no log: %s", l)
		}
	}
	// com a opção nova ligada, quem responde é o vigia dela
	f = &moveTerm{opts2: moveOpts(), asking: true}
	if warns, _ := resumeMove(f, true, true); len(f.picked) != 0 || len(warns) != 0 {
		t.Fatalf("os dois responderam: %q %q", f.picked, warns)
	}
}

func TestAccountKeepSetting(t *testing.T) {
	prev := settings
	settings = &settingsStore{}
	settings.load(t.TempDir())
	t.Cleanup(func() { settings = prev })
	if settings.agentResume().AccountKeep {
		t.Fatal("ligada por padrão")
	}
	s := &server{hub: newHub(false)}
	post := func(body string) {
		w := httptest.NewRecorder()
		s.serveAgentResume(w, httptest.NewRequest(http.MethodPost, "/api/agent-resume/settings", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	post(`{"mode":"ask","account_keep":true}`)
	post(`{"mode":"ask","account_copy":true}`) // página antiga não desliga
	if a := settings.agentResume(); !a.AccountKeep || !a.AccountCopy {
		t.Fatalf("%+v", a)
	}
	post(`{"mode":"ask","account_keep":false}`)
	if settings.agentResume().AccountKeep {
		t.Fatal("não desligou")
	}
}
