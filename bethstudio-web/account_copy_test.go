package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func accountFixtures(t *testing.T) (one, two map[int]string, idle string) {
	t.Helper()
	one, two = map[int]string{}, map[int]string{}
	for _, c := range loadMenuFixtures(t) {
		switch {
		case strings.HasPrefix(c.Name, "conta 1:") && !strings.Contains(c.Name, "rodapé"):
			one[c.Menu.Selected] = c.Screen
		case strings.HasPrefix(c.Name, "conta 2:"):
			two[c.Menu.Selected] = c.Screen
		case c.Name == "real: sem menu: caixa vazia":
			idle = c.Screen
		}
	}
	if len(one) != 3 || len(two) != 2 || idle == "" {
		t.Fatalf("fixtures: %d %d %v", len(one), len(two), idle != "")
	}
	return one, two, idle
}

// As duas telas de conta são reconhecidas; nenhuma outra tela das fixtures é.
func TestAccountCopyStepFixtures(t *testing.T) {
	for _, c := range loadMenuFixtures(t) {
		st := accountCopyStep(claudeMenuDetect(c.Screen))
		switch {
		case strings.HasPrefix(c.Name, "conta 1:"):
			if st.Stage != 1 || st.Label != "Copy to claude3@mcu.com.br and continue" || st.Account != "claude3@mcu.com.br" {
				t.Errorf("%s: %+v", c.Name, st)
			}
		case strings.HasPrefix(c.Name, "conta 2:"):
			if st.Stage != 2 || st.Label != "Continue" || st.Account != "claude3@mcu.com.br" {
				t.Errorf("%s: %+v", c.Name, st)
			}
		default:
			if st.Stage != 0 {
				t.Errorf("%s: tela de conta por engano: %+v", c.Name, st)
			}
		}
	}
	// a tela 1 sem a opção de copiar, ou a 2 sem "Go Back", não é tela de conta
	if st := accountCopyStep(&agentMenu{Title: "This session belongs to another account", Options: []agentMenuOption{{Label: "Exit Claude Code"}, {Label: "Change login"}}}); st.Stage != 0 {
		t.Fatalf("sem copiar: %+v", st)
	}
	if st := accountCopyStep(&agentMenu{Title: "Copy this session to x@y.z?", Options: []agentMenuOption{{Label: "Continue"}, {Label: "Cancel"}}}); st.Stage != 0 {
		t.Fatalf("sem Go Back: %+v", st)
	}
}

// acctTerm: um Claude que mostra as telas reais de conta. As setas mexem o cursor (a
// tela só muda depois de lag leituras), o Enter confirma a opção do cursor.
type acctTerm struct {
	one, two map[int]string
	idle     string
	stage    int // 1, 2 ou 3 (a conversa abriu)
	sel      int
	pend     int
	lag      int
	reads    int
	frozen   bool
	keys     []string
	wrong    []string // Enter fora da opção certa
	// box: na conversa aberta, uma caixa de entrada que mostra o que foi digitado
	box     bool
	typed   string
	renamed []string // nomes confirmados com /rename + Enter
}

func (f *acctTerm) screen() string {
	if f.pend != 0 && f.reads > f.lag {
		f.sel += f.pend
		f.pend = 0
	}
	switch f.stage {
	case 1:
		return f.one[f.sel]
	case 2:
		return f.two[f.sel]
	}
	if f.box {
		return boxScreen(f.typed)
	}
	return f.idle
}

func (f *acctTerm) key(k string) {
	f.keys = append(f.keys, k)
	f.reads = 0
	if f.stage == 3 {
		if k == "\r" {
			if n, ok := strings.CutPrefix(f.typed, "/rename "); ok {
				f.renamed = append(f.renamed, n)
			}
			f.typed = ""
		} else {
			f.typed += k
		}
		return
	}
	n := 3
	if f.stage == 2 {
		n = 2
	}
	switch k {
	case keyDown:
		if !f.frozen && f.sel+f.pend < n-1 {
			f.pend++
		}
	case keyUp:
		if !f.frozen && f.sel+f.pend > 0 {
			f.pend--
		}
	case "\r":
		f.sel += f.pend
		f.pend = 0
		switch {
		case f.stage == 1 && f.sel == 2:
			f.stage, f.sel = 2, 1 // a tela 2 começa em "Go Back"
		case f.stage == 2 && f.sel == 0:
			f.stage = 3
		default:
			f.wrong = append(f.wrong, fmt.Sprintf("tela %d opção %d", f.stage, f.sel))
		}
	}
}

type acctHarness struct {
	w     *acctWatch
	now   time.Time
	on    bool
	terms map[int]*acctTerm
	reads []int
	logs  []string
	life  []string
	warns []string
}

func newAcctHarness(terms map[int]*acctTerm) *acctHarness {
	h := &acctHarness{now: time.Unix(1_800_000_000, 0), on: true, terms: terms}
	h.w = newAcctWatch(acctDeps{
		enabled: func() bool { return h.on },
		now:     func() time.Time { return h.now },
		read: func(panes []int) map[int]string {
			out := map[int]string{}
			for _, p := range panes {
				h.reads = append(h.reads, p)
				if f := h.terms[p]; f != nil {
					f.reads++
					out[p] = f.screen()
				}
			}
			return out
		},
		keys: func(pane int, data string) error {
			h.terms[pane].key(data)
			return nil
		},
		sleep: func(time.Duration) {},
		logf:  func(format string, args ...any) { h.logs = append(h.logs, fmt.Sprintf(format, args...)) },
		life:  func(s string) { h.life = append(h.life, s) },
		warn:  func(title, text string) { h.warns = append(h.warns, title+": "+text) },
		wait:  10,
		poll:  1,
		spawn: func(func()) {},
	})
	return h
}

func (h *acctHarness) ticks(n int) {
	for i := 0; i < n; i++ {
		h.w.Tick()
		h.now = h.now.Add(accountCopyPoll)
	}
}

// A sequência inteira, com o cursor começando em cada opção da tela 1: setas até
// "Copy to … and continue", Enter; na tela 2, seta para cima até "Continue", Enter.
func TestAccountCopySequence(t *testing.T) {
	one, two, idle := accountFixtures(t)
	want := map[int][]string{
		0: {keyDown, keyDown, "\r", keyUp, "\r"},
		1: {keyDown, "\r", keyUp, "\r"},
		2: {"\r", keyUp, "\r"},
	}
	for start, keys := range want {
		f := &acctTerm{one: one, two: two, idle: idle, stage: 1, sel: start, lag: 2}
		h := newAcctHarness(map[int]*acctTerm{7: f})
		h.w.Watch(7, "retomar", "")
		h.ticks(4)
		if f.stage != 3 || len(f.wrong) > 0 {
			t.Fatalf("cursor em %d: tela %d, Enter errado %v, teclas %q", start, f.stage, f.wrong, f.keys)
		}
		if !reflect.DeepEqual(f.keys, keys) {
			t.Fatalf("cursor em %d: teclas %q, queria %q", start, f.keys, keys)
		}
		if len(h.logs) != 2 || !strings.Contains(h.logs[0], "pane=7 tela=1 conta=claude3@mcu.com.br origem=retomar escolha=copiar_e_continuar resultado=ok") ||
			!strings.Contains(h.logs[1], "tela=2 conta=claude3@mcu.com.br origem=retomar escolha=continuar resultado=ok") {
			t.Fatalf("events.log: %q", h.logs)
		}
		if len(h.life) != 2 || !strings.Contains(h.life[1], "copiada para claude3@mcu.com.br") {
			t.Fatalf("host-life: %q", h.life)
		}
		if len(h.w.panes) != 0 {
			t.Fatalf("o terminal continua em observação")
		}
	}
	// a tela 2 já com o cursor em "Continue": só Enter
	f := &acctTerm{one: one, two: two, idle: idle, stage: 2, sel: 0}
	h := newAcctHarness(map[int]*acctTerm{3: f})
	h.w.Watch(3, "acordar", "")
	h.ticks(2)
	if f.stage != 3 || !reflect.DeepEqual(f.keys, []string{"\r"}) {
		t.Fatalf("tela 2 em Continue: %d %q", f.stage, f.keys)
	}
}

// Desligada, fora da janela ou em terminal que o Studio não retomou: nada é lido nem teclado.
func TestAccountCopyOnlyResumedPanes(t *testing.T) {
	one, two, idle := accountFixtures(t)
	mk := func() *acctTerm { return &acctTerm{one: one, two: two, idle: idle, stage: 1, sel: 0} }

	off := newAcctHarness(map[int]*acctTerm{1: mk()})
	off.on = false
	off.w.Watch(1, "retomar", "")
	off.ticks(3)
	if len(off.terms[1].keys) != 0 || len(off.reads) != 0 {
		t.Fatalf("desligada: %q %v", off.terms[1].keys, off.reads)
	}

	other := newAcctHarness(map[int]*acctTerm{1: mk(), 2: mk()})
	other.w.Watch(1, "retomar", "")
	other.ticks(4)
	if len(other.terms[2].keys) != 0 {
		t.Fatalf("mexeu no terminal que não foi retomado: %q", other.terms[2].keys)
	}
	for _, p := range other.reads {
		if p != 1 {
			t.Fatalf("leu o terminal %d", p)
		}
	}
	if other.terms[1].stage != 3 {
		t.Fatalf("o retomado não andou: %d", other.terms[1].stage)
	}

	late := newAcctHarness(map[int]*acctTerm{1: mk()})
	late.w.Watch(1, "retomar", "")
	late.now = late.now.Add(accountCopyWindow + time.Second)
	late.ticks(2)
	if len(late.terms[1].keys) != 0 || len(late.w.panes) != 0 {
		t.Fatalf("depois da janela: %q", late.terms[1].keys)
	}

	// desligar no meio da janela também para
	mid := newAcctHarness(map[int]*acctTerm{1: mk()})
	mid.w.Watch(1, "retomar", "")
	mid.on = false
	mid.ticks(2)
	if len(mid.terms[1].keys) != 0 {
		t.Fatalf("desligada no meio: %q", mid.terms[1].keys)
	}
}

// Cursor preso: nunca manda Enter; depois de accountCopyTries avisa e desiste.
func TestAccountCopyStuckWarns(t *testing.T) {
	one, two, idle := accountFixtures(t)
	f := &acctTerm{one: one, two: two, idle: idle, stage: 1, sel: 0, frozen: true}
	h := newAcctHarness(map[int]*acctTerm{9: f})
	h.w.Watch(9, "retomar", "")
	h.ticks(5)
	for _, k := range f.keys {
		if k == "\r" {
			t.Fatalf("Enter com o cursor fora da opção: %q", f.keys)
		}
	}
	if len(h.warns) != 1 || !strings.Contains(h.warns[0], "#9") || !strings.Contains(h.warns[0], "nada foi confirmado") {
		t.Fatalf("aviso: %q", h.warns)
	}
	if len(h.w.panes) != 0 || len(h.logs) != accountCopyTries || !strings.Contains(h.logs[0], "resultado=falhou") {
		t.Fatalf("%d em observação, log %q", len(h.w.panes), h.logs)
	}
}

// Retomada sem tela de conta: a caixa de entrada à vista por accountCopyIdle tira o
// terminal da observação antes do prazo.
func TestAccountCopyIdleStops(t *testing.T) {
	one, two, idle := accountFixtures(t)
	f := &acctTerm{one: one, two: two, idle: idle, stage: 3}
	h := newAcctHarness(map[int]*acctTerm{4: f})
	h.w.Watch(4, "retomar", "")
	h.ticks(int(accountCopyIdle/accountCopyPoll) + 2)
	if len(h.w.panes) != 0 || len(f.keys) != 0 {
		t.Fatalf("%d em observação, teclas %q", len(h.w.panes), f.keys)
	}
}

// A opção fica em agent_resume.account_copy (desligada por padrão) e um pedido sem o
// campo (página antiga) não a desliga.
func TestAccountCopySetting(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, webSettingsFile), []byte(`{"version":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := settings
	settings = &settingsStore{}
	settings.load(dir)
	t.Cleanup(func() { settings = prev })
	if settings.agentResume().AccountCopy {
		t.Fatal("ligada por padrão")
	}
	s := &server{hub: newHub(false)}
	post := func(body string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/agent-resume/settings", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.serveAgentResume(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s -> %d %s", body, w.Code, w.Body.String())
		}
	}
	post(`{"mode":"auto","account_copy":true}`)
	if !settings.agentResume().AccountCopy {
		t.Fatal("não ligou")
	}
	post(`{"mode":"ask"}`)
	if a := settings.agentResume(); !a.AccountCopy || a.Mode != "ask" {
		t.Fatalf("pedido sem o campo: %+v", a)
	}
	b, _ := os.ReadFile(filepath.Join(dir, webSettingsFile))
	if !strings.Contains(string(b), `"account_copy": true`) {
		t.Fatalf("web-settings.json: %s", b)
	}
	post(`{"mode":"ask","account_copy":false}`)
	if settings.agentResume().AccountCopy {
		t.Fatal("não desligou")
	}
}
