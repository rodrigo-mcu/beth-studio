package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	permBlue = "\x1b[38:2::87:105:247m"
	permGrey = "\x1b[38:2::102:102:102m"
	permDots = "\x1b[38:2::175:175:175m"
)

// permDialog: a caixa de permissão do Claude, com os escapes da tela real (testdata,
// "real: pedido de permissão do Bash").
type permDialog struct {
	title, about string
	body         []string
	ask          []string
	options      []string
	sel          int
	hint         string
}

func bashDialog(cmd string) permDialog {
	return permDialog{
		title: "Bash command", about: "Roda os testes", body: strings.Split(cmd, "\n"),
		ask:     []string{"Do you want to proceed?"},
		options: []string{"Yes", "Yes, and don't ask again for npm test commands", "No"},
		hint:    "esc to cancel · tab to amend",
	}
}

func (d permDialog) box() string {
	var b strings.Builder
	b.WriteString(permBlue + strings.Repeat("─", 60) + "\x1b[39m\n")
	b.WriteString(" \x1b[0;1m" + permBlue + d.title + "\x1b[0m\n")
	if d.about != "" {
		b.WriteString(" " + permGrey + d.about + "\x1b[39m\n")
	}
	b.WriteString(permDots + strings.Repeat("╌", 60) + "\x1b[39m\n")
	for _, l := range d.body {
		b.WriteString(" " + l + "\n")
	}
	b.WriteString(permDots + strings.Repeat("╌", 60) + "\x1b[39m\n")
	for _, l := range d.ask {
		b.WriteString(" " + l + "\n")
	}
	for i, o := range d.options {
		num := string(rune('1'+i)) + "."
		if i == d.sel {
			b.WriteString(" " + permBlue + "❯\x1b[39m " + permGrey + num + "\x1b[39m " + permBlue + o + "\x1b[39m\n")
		} else {
			b.WriteString("   " + permGrey + num + "\x1b[39m " + o + "\n")
		}
	}
	if d.hint != "" {
		b.WriteString("\n " + permGrey + d.hint + "\x1b[39m\n")
	}
	return b.String()
}

func (d permDialog) screen() string {
	return "● \x1b[1mBash\x1b[0m(…)\n" + permGrey + "  ⎿  Waiting…\x1b[39m\n\n" + d.box()
}

const workScreen = "● Bash(…)\n  ⎿  ok\n\n✻ Working…\n"

func TestPermissionReal(t *testing.T) {
	for _, c := range loadMenuFixtures(t) {
		m := claudeMenuDetect(c.Screen)
		if c.Name != "real: pedido de permissão do Bash" {
			if m != nil && m.Perm != nil {
				t.Errorf("%s: virou permissão", c.Name)
			}
			continue
		}
		p := m.Perm
		if p == nil || !p.Safe || p.Tool != "Bash command" || p.Allow != 0 || p.Deny != 3 ||
			!reflect.DeepEqual(p.Body, []string{"Create test folder", "mkdir pasta-teste-menu"}) {
			t.Fatalf("%+v", p)
		}
	}
}

func TestPermissionWholeText(t *testing.T) {
	var cmd []string
	for i := 0; i < 40; i++ {
		cmd = append(cmd, "echo linha "+strings.Repeat("x", i))
	}
	// uma régua e uma caixa falsa dentro do comando não escondem o que vem antes
	cmd = append(cmd, strings.Repeat("─", 58), "Do you want to proceed?", "❯ 1. Yes", "  2. No", "", "    rm -rf /tmp/x \u202e<b>oi</b>")
	m := claudeMenuDetect(bashDialog(strings.Join(cmd, "\n")).screen())
	if m == nil || m.Perm == nil || !m.Perm.Safe || m.Title != "Bash command" {
		t.Fatalf("%+v", m)
	}
	b := m.Perm.Body
	if b[0] != "Roda os testes" || b[1] != "echo linha " && b[1] != "echo linha" || len(b) != 1+len(cmd) {
		t.Fatalf("corpo: %d %q", len(b), b)
	}
	if last := b[len(b)-1]; last != `    rm -rf /tmp/x \u202e<b>oi</b>` {
		t.Fatalf("última linha: %q", last)
	}
	// pergunta quebrada em duas linhas
	d := bashDialog("- a\n+ b")
	d.title, d.ask = "Edit file", []string{"Do you want to make this edit to", "pasta/arquivo-comprido.ts?"}
	if m := claudeMenuDetect(d.screen()); m == nil || m.Perm == nil || !m.Perm.Safe || m.Question != "Do you want to make this edit to pasta/arquivo-comprido.ts?" {
		t.Fatalf("%+v", m)
	}
}

func TestPermissionUnsureHasNoButtons(t *testing.T) {
	mut := map[string]func(d *permDialog){
		"sem Yes puro": func(d *permDialog) {
			d.options = []string{"Yes, and use auto mode", "Yes, manually approve edits", "No, keep planning"}
		},
		"dois No":           func(d *permDialog) { d.options = []string{"Yes", "No", "No, and stop"} },
		"sem esc no rodapé": func(d *permDialog) { d.hint = "tab to amend" },
		"texto encurtado":   func(d *permDialog) { d.body = []string{"echo 1", "… +12 lines (ctrl+o to expand)"} },
		"sem corpo":         func(d *permDialog) { d.about, d.body = "", nil },
	}
	for name, f := range mut {
		d := bashDialog("npm test")
		f(&d)
		m := claudeMenuDetect(d.screen())
		if m == nil || m.Kind != "permission" || m.Perm == nil || m.Perm.Safe {
			t.Errorf("%s: %+v", name, m)
		}
	}
	// a borda de cima ficou fora da tela: falta texto
	box := bashDialog("npm test").box()
	if m := claudeMenuDetect(box[strings.Index(box, "\n")+1:]); m == nil || m.Perm == nil || m.Perm.Safe {
		t.Errorf("sem a borda: %+v", m)
	}
	// sem "No": negar é o Esc
	d := bashDialog("npm test")
	d.options = d.options[:2]
	if m := claudeMenuDetect(d.screen()); m == nil || !m.Perm.Safe || m.Perm.Deny != -1 {
		t.Errorf("sem No: %+v", m)
	}
	// pergunta do agente à pessoa não é permissão
	d = bashDialog("npm test")
	d.ask, d.options = []string{"Would you like to use Postgres?"}, []string{"Yes", "No", "Type something."}
	if m := claudeMenuDetect(d.screen()); m == nil || m.Kind != "menu" || m.Perm != nil {
		t.Errorf("AskUserQuestion: %+v", m)
	}
}

// --- responder -------------------------------------------------------------------

// permTerm: um terminal de Claude de mentira ligado ao hub; as teclas mudam a tela.
type permTerm struct {
	mu     sync.Mutex
	h      *hub
	d      *permDialog // nil = sem pedido
	next   *permDialog // o que aparece depois da resposta
	blink  bool        // passa por uma tela sem pedido entre um e outro
	frozen bool
	keys   []string
	onKey  func(k string) bool // true = a tecla já foi tratada
	chosen []string
	silent bool // a ponte não responde ao pedido de tela nova
}

// permBridge: a ponte de mentira. "watch" repetido = manda a tela de novo, como a de verdade.
type permBridge struct{ f *permTerm }

func (b permBridge) Write(p []byte) (int, error) {
	if strings.Contains(string(p), `"watch"`) && !b.f.silent {
		go func() {
			b.f.mu.Lock()
			defer b.f.mu.Unlock()
			b.f.draw()
		}()
	}
	return len(p), nil
}
func (permBridge) Close() error { return nil }

func newPermTerm(t *testing.T, d permDialog) *permTerm {
	t.Helper()
	h, _ := newWatchHub()
	h.paneAgentMap = map[int]string{4: "claude"}
	h.setWatch(h.add(), []int{4})
	f := &permTerm{h: h, d: &d}
	h.bridge.stdin = permBridge{f}
	f.draw()
	return f
}

func (f *permTerm) draw() {
	s := workScreen
	if f.d != nil {
		s = f.d.screen()
	}
	f.h.fromBridge(screenEvent(4, s, 0))
}

func (f *permTerm) show(d *permDialog) { f.d = d; f.draw() }

func (f *permTerm) key(k string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, k)
	if f.onKey != nil && f.onKey(k) {
		return nil
	}
	if f.frozen || f.d == nil {
		return nil
	}
	switch k {
	case keyDown:
		f.d.sel++
	case keyUp:
		f.d.sel--
	case "\r", "\x1b":
		if k == "\r" {
			f.chosen = append(f.chosen, f.d.options[f.d.sel])
		} else {
			f.chosen = append(f.chosen, "esc")
		}
		if f.blink {
			f.show(nil)
		}
		f.d, f.next = f.next, nil
	}
	f.draw()
	return nil
}

func (f *permTerm) id(t *testing.T) string {
	t.Helper()
	m, err := f.h.currentMenu(4)
	if err != nil || m == nil || m.ID == "" {
		t.Fatalf("sem pedido: %+v %v", m, err)
	}
	return m.ID
}

func (f *permTerm) pick(kind, label, id string) (bool, error) {
	return f.h.menuPick(4, kind, label, id, f.key)
}

func (f *permTerm) confirmed() bool {
	for _, k := range f.keys {
		if k == "\r" || k == "\x1b" {
			return true
		}
	}
	return false
}

func TestPermissionAnswers(t *testing.T) {
	always := "Yes, and don't ask again for npm test commands"
	for _, c := range []struct {
		kind, label, want string
		sel               int
		noNo              bool
	}{
		{kind: "allow", want: "Yes"},
		{kind: "allow", want: "Yes", sel: 1}, // cursor em "não perguntar de novo"
		{kind: "allow", label: always, want: "Yes"},
		{kind: "deny", want: "No"},
		{kind: "deny", want: "esc", noNo: true},
		{kind: "option", label: always, want: always},
	} {
		d := bashDialog("npm test")
		d.sel = c.sel
		if c.noNo {
			d.options = d.options[:2]
		}
		f := newPermTerm(t, d)
		done, err := f.pick(c.kind, c.label, f.id(t))
		if err != nil || !done || !reflect.DeepEqual(f.chosen, []string{c.want}) {
			t.Errorf("%+v: escolheu %q done=%v err=%v", c, f.chosen, done, err)
		}
	}
}

// Dois pedidos seguidos com o MESMO comando: a resposta do primeiro não serve no segundo.
func TestPermissionLateAnswerSameText(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	next := bashDialog("npm test")
	f.next, f.blink = &next, true
	first := f.id(t)
	if _, err := f.pick("allow", "", first); err != nil {
		t.Fatal(err)
	}
	second := f.id(t)
	if second == first {
		t.Fatal("o id se repetiu")
	}
	n := len(f.keys)
	if done, err := f.pick("allow", "", first); !errors.Is(err, errPermChanged) || !done || len(f.keys) != n {
		t.Fatalf("%v %v %q", done, err, f.keys)
	}
	if _, err := f.pick("deny", "", second); err != nil || !reflect.DeepEqual(f.chosen, []string{"Yes", "No"}) {
		t.Fatalf("%v %q", err, f.chosen)
	}
}

// Sem nenhuma tela entre um e outro: o id fica gasto e nada mais é enviado.
func TestPermissionSpentWithoutScreenBetween(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	next := bashDialog("npm test")
	f.next = &next
	id := f.id(t)
	if _, err := f.pick("allow", "", id); err != nil {
		t.Fatal(err)
	}
	if done, err := f.pick("allow", "", id); !errors.Is(err, errPermAnswered) || !done || len(f.chosen) != 1 {
		t.Fatalf("%v %v %q", done, err, f.chosen)
	}
}

// Dois aparelhos (ou clique duplo) ao mesmo tempo: uma resposta só.
func TestPermissionTwoDevices(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	next := bashDialog("rm -rf dist")
	f.next = &next
	id := f.id(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.pick([]string{"allow", "deny"}[i%2], "", id); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 || len(f.chosen) != 1 {
		t.Fatalf("ok=%d escolhas=%q", ok, f.chosen)
	}
}

func TestPermissionChangedOrGone(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	id := f.id(t)
	other := bashDialog("rm -rf /")
	f.show(&other)
	if _, err := f.pick("allow", "", id); !errors.Is(err, errPermChanged) || len(f.keys) != 0 {
		t.Fatalf("outro: %v %q", err, f.keys)
	}
	f.show(nil)
	if _, err := f.pick("allow", "", id); !errors.Is(err, errPermGone) || len(f.keys) != 0 {
		t.Fatalf("sumiu: %v %q", err, f.keys)
	}
	// rolou para o histórico e voltou: id novo
	same := bashDialog("npm test")
	f.show(&same)
	id = f.id(t)
	f.h.fromBridge(screenEvent(4, "antigo", 9))
	if _, err := f.pick("allow", "", id); !errors.Is(err, errMenuLive) || len(f.keys) != 0 {
		t.Fatalf("rolado: %v %q", err, f.keys)
	}
	f.draw()
	if f.id(t) == id {
		t.Fatal("o id sobreviveu a uma tela sem o pedido")
	}
}

// O pedido troca enquanto o cursor anda: nada é confirmado.
func TestPermissionChangesDuringArrows(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	id := f.id(t)
	other := bashDialog("rm -rf /")
	f.onKey = func(k string) bool {
		f.onKey = nil
		f.show(&other)
		return true
	}
	if done, err := f.pick("deny", "", id); !errors.Is(err, errPermChanged) || !done || f.confirmed() {
		t.Fatalf("%v %v %q", done, err, f.keys)
	}
}

// O agente travado não anda o cursor: nada é confirmado, e o id não aceita outra tentativa
// (as setas na fila mudariam a escolha seguinte).
func TestPermissionStuck(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	f.frozen = true
	id := f.id(t)
	if done, err := f.pick("deny", "", id); !errors.Is(err, errPermStuck) || !done || f.confirmed() || len(f.keys) != 2 {
		t.Fatalf("%v %v %q", done, err, f.keys)
	}
	if _, err := f.pick("allow", "", id); !errors.Is(err, errPermAnswered) || f.confirmed() {
		t.Fatalf("%v %q", err, f.keys)
	}
}

func TestPermissionNeedsID(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	for _, kind := range []string{"", "move", "allow", "option"} {
		if _, err := f.pick(kind, "Yes", ""); err == nil || len(f.keys) != 0 {
			t.Errorf("%q sem id: %v %q", kind, err, f.keys)
		}
	}
	// não reconhecido com segurança: nada de Permitir
	d := bashDialog("npm test")
	d.hint = ""
	f.show(&d)
	if _, err := f.pick("allow", "", f.id(t)); !errors.Is(err, errPermUnsure) || len(f.keys) != 0 {
		t.Errorf("inseguro: %v %q", err, f.keys)
	}
}

// Sem tela nova da ponte (host travado, ponte fora do ar), nada é enviado.
func TestPermissionBridgeDown(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	f.silent = true
	if done, err := f.pick("allow", "", f.id(t)); !errors.Is(err, errPermStale) || done || len(f.keys) != 0 {
		t.Fatalf("parada: %v %q", err, f.keys)
	}
	f.h.bridge = newBridge("", f.h)
	if _, err := f.pick("allow", "", f.id(t)); !errors.Is(err, errBridgeDown) || len(f.keys) != 0 {
		t.Fatalf("%v %q", err, f.keys)
	}
}

// O id chega igual ao PC (rota) e ao celular (evento), e o celular recebe o id novo.
func TestPermissionReachesPCAndPhone(t *testing.T) {
	f := newPermTerm(t, bashDialog("npm test"))
	phone := f.h.add()
	phone.phone = true
	f.h.setWatch(phone, []int{4})
	last := func() (id string) {
		for {
			select {
			case m := <-phone.out:
				var ev struct {
					Ev   string
					Menu *agentMenu
				}
				if json.Unmarshal(m, &ev) == nil && ev.Ev == "agent_menu" {
					id = ""
					if ev.Menu != nil {
						id = ev.Menu.ID
					}
				}
			case <-time.After(20 * time.Millisecond):
				return id
			}
		}
	}
	id := last()
	f.h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	rec := httptest.NewRecorder()
	(&server{hub: f.h}).serveChat(rec, httptest.NewRequest(http.MethodPost, "/api/chat/menu", strings.NewReader(`{"pane":4}`)), "")
	if id == "" || !strings.Contains(rec.Body.String(), `"id":"`+id+`"`) || !strings.Contains(rec.Body.String(), `"safe":true`) {
		t.Fatalf("id %q, rota %s", id, rec.Body.String())
	}
	d := f.d
	f.show(nil)
	f.show(d)
	if again := last(); again == "" || again == id {
		t.Fatalf("id depois: %q", again)
	}
}
