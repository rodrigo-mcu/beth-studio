package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type menuFixture struct {
	Name   string `json:"name"`
	Screen string `json:"screen"`
	Menu   *struct {
		Kind      string   `json:"kind"`
		Title     string   `json:"title"`
		Question  string   `json:"question"`
		Selected  int      `json:"selected"`
		Labels    []string `json:"labels"`
		MoreBelow int      `json:"more_below"`
		Numbered  bool     `json:"numbered"`
	} `json:"menu"`
}

func loadMenuFixtures(t *testing.T) []menuFixture {
	t.Helper()
	b, err := os.ReadFile("testdata/claude_menu_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []menuFixture
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

// Telas reais de um Claude Code 2.1.345 num terminal isolado (get-text --escapes, os
// escapes como vieram; caminhos pessoais trocados).
func TestClaudeMenuFixtures(t *testing.T) {
	menus, none := 0, 0
	for _, c := range loadMenuFixtures(t) {
		m := claudeMenuDetect(c.Screen)
		if c.Menu == nil {
			none++
			if m != nil {
				t.Errorf("%s: achou menu %q %v", c.Name, m.Title, m.Options)
			}
			continue
		}
		menus++
		if m == nil {
			t.Errorf("%s: não achou o menu", c.Name)
			continue
		}
		var labels []string
		for _, o := range m.Options {
			labels = append(labels, o.Label)
		}
		w := c.Menu
		if m.Kind != w.Kind || m.Title != w.Title || m.Question != w.Question || m.Selected != w.Selected ||
			m.MoreBelow != w.MoreBelow || m.Numbered != w.Numbered || !reflect.DeepEqual(labels, w.Labels) {
			t.Errorf("%s:\n got %s %q %q sel=%d more=%d num=%v %q\nwant %s %q %q sel=%d more=%d num=%v %q", c.Name,
				m.Kind, m.Title, m.Question, m.Selected, m.MoreBelow, m.Numbered, labels,
				w.Kind, w.Title, w.Question, w.Selected, w.MoreBelow, w.Numbered, w.Labels)
		}
	}
	if menus < 10 || none < 4 {
		t.Fatalf("poucos casos: %d menus, %d sem menu", menus, none)
	}
}

// Detalhes que a fixture resume em rótulos.
func TestClaudeMenuDetails(t *testing.T) {
	byName := map[string]*agentMenu{}
	for _, c := range loadMenuFixtures(t) {
		byName[c.Name] = claudeMenuDetect(c.Screen)
	}
	mcp := byName["real: /mcp lista de servidores"]
	if mcp == nil || mcp.Options[0].Group != "User MCPs (C:\\Users\\usuario\\.claude.json)" || mcp.Options[4].Group != "claude.ai" || mcp.Options[0].Detail != "504 tools" {
		t.Fatalf("/mcp: %+v", mcp)
	}
	model := byName["real: /model numerado"]
	if model == nil || model.Options[1].Num != 2 || model.Options[1].Detail != "For complex work and everyday tasks" || model.Options[5].Label != "▸ More models" {
		t.Fatalf("/model: %+v", model)
	}
	ask := byName["real: pergunta de seleção (AskUserQuestion)"]
	if ask == nil || ask.Options[0].Detail != "A cor azul" || ask.Kind != "menu" {
		t.Fatalf("pergunta: %+v", ask)
	}
	perm := byName["real: pedido de permissão do Bash"]
	if perm == nil || !reflect.DeepEqual(perm.Context, []string{"Create test folder", "mkdir pasta-teste-menu"}) {
		t.Fatalf("permissão: %+v", perm)
	}
	cfg := byName["real: /config com foco na busca"]
	for _, o := range cfg.Options {
		if strings.HasPrefix(o.Label, "Thinking can't") {
			t.Fatalf("/config: aviso virou opção")
		}
	}
}

// As telas da caixa de entrada (sugestão, rascunho, vazia) não são menu; a de "menu de
// escolha, sem a caixa" é.
func TestClaudeMenuOtherFixtures(t *testing.T) {
	b, err := os.ReadFile("testdata/claude_input_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Screen string `json:"screen"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	sawMenu := false
	for _, c := range cases {
		m := claudeMenuDetect(c.Screen)
		if strings.Contains(c.Name, "menu de escolha") { // "Exit and stop tasks / Move to background / Stay"
			sawMenu = true
			if m == nil || len(m.Options) != 3 || m.Options[2].Label != "Stay" || m.Selected != 0 {
				t.Errorf("%s: %+v", c.Name, m)
			}
			continue
		}
		if m != nil {
			t.Errorf("%s: achou menu %+v", c.Name, m)
		}
	}
	if !sawMenu {
		t.Fatal("sem o caso do menu")
	}
	b, err = os.ReadFile("frontend/tests/fixtures/hib_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	cases = nil
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		m := claudeMenuDetect(c.Screen)
		if m != nil && strings.Contains(c.Name, "caixa") {
			t.Errorf("%s: achou menu %+v", c.Name, m)
		}
	}
}

// --- escolha ---------------------------------------------------------------------

// fakeMenuTerm: um menu que anda com as setas (o terminal só "redesenha" depois de lag
// leituras) e some com o Enter.
type fakeMenuTerm struct {
	labels []string
	sel    int
	keys   []string
	lag    int // leituras até a tela mostrar a seta
	reads  int
	pend   int
	frozen bool // as setas não mexem (cursor preso)
	gone   bool
}

func (f *fakeMenuTerm) menu() (*agentMenu, error) {
	if f.gone {
		return nil, nil
	}
	f.reads++
	if f.pend != 0 && f.reads > f.lag {
		f.sel += f.pend
		f.pend = 0
	}
	m := &agentMenu{Kind: "menu", Selected: f.sel}
	for _, l := range f.labels {
		m.Options = append(m.Options, agentMenuOption{Label: l})
	}
	return m, nil
}

func (f *fakeMenuTerm) key(k string) error {
	f.keys = append(f.keys, k)
	switch k {
	case keyDown:
		if !f.frozen && f.sel+f.pend < len(f.labels)-1 {
			f.pend++
		}
	case keyUp:
		if !f.frozen && f.sel+f.pend > 0 {
			f.pend--
		}
	case "\r":
		f.gone = true
	}
	f.reads = 0
	return nil
}

func (f *fakeMenuTerm) picker() menuPicker {
	return menuPicker{menu: f.menu, keys: f.key, sleep: func(time.Duration) {}, wait: 10, poll: 1}
}

func TestMenuPickArrowsThenEnter(t *testing.T) {
	f := &fakeMenuTerm{labels: []string{"a", "b", "c", "d"}, sel: 1, lag: 3}
	if err := f.picker().pick("d"); err != nil {
		t.Fatal(err)
	}
	if want := []string{keyDown, keyDown, "\r"}; !reflect.DeepEqual(f.keys, want) {
		t.Fatalf("teclas %q", f.keys)
	}
	f = &fakeMenuTerm{labels: []string{"a", "b", "c"}, sel: 2}
	if err := f.picker().pick("a"); err != nil || !reflect.DeepEqual(f.keys, []string{keyUp, keyUp, "\r"}) {
		t.Fatalf("%v %q", err, f.keys)
	}
	// já no cursor: só Enter
	f = &fakeMenuTerm{labels: []string{"a", "b"}, sel: 0}
	if err := f.picker().pick("a"); err != nil || !reflect.DeepEqual(f.keys, []string{"\r"}) {
		t.Fatalf("%v %q", err, f.keys)
	}
}

// "Escrever outra resposta": o cursor vai até a opção e nada é confirmado.
func TestMenuMoveWithoutEnter(t *testing.T) {
	f := &fakeMenuTerm{labels: []string{"a", "b", "Type something else"}, sel: 0, lag: 2}
	if err := f.picker().moveTo("Type something else"); err != nil || !reflect.DeepEqual(f.keys, []string{keyDown, keyDown}) {
		t.Fatalf("%v %q", err, f.keys)
	}
}

func TestMenuPickNoEnterWhenStuckOrChanged(t *testing.T) {
	f := &fakeMenuTerm{labels: []string{"a", "b", "c"}, sel: 0, frozen: true}
	if err := f.picker().pick("c"); !errors.Is(err, errMenuStuck) {
		t.Fatalf("err = %v", err)
	}
	for _, k := range f.keys {
		if k == "\r" {
			t.Fatalf("mandou Enter com o cursor fora da opção: %q", f.keys)
		}
	}
	f = &fakeMenuTerm{labels: []string{"a", "b"}, sel: 0}
	if err := f.picker().pick("z"); !errors.Is(err, errMenuChanged) || len(f.keys) != 0 {
		t.Fatalf("%v %q", err, f.keys)
	}
	f = &fakeMenuTerm{labels: []string{"a", "b"}, gone: true}
	if err := f.picker().pick("a"); !errors.Is(err, errMenuGone) || len(f.keys) != 0 {
		t.Fatalf("%v %q", err, f.keys)
	}
}

func TestMenuScroll(t *testing.T) {
	f := &fakeMenuTerm{labels: []string{"a", "b", "c", "d", "e"}, sel: 1}
	if err := f.picker().scroll(true); err != nil || len(f.keys) != 5 || f.keys[0] != keyDown { // 3 até a última + 2
		t.Fatalf("%v %q", err, f.keys)
	}
	f = &fakeMenuTerm{labels: []string{"a", "b", "c"}, sel: 1}
	if err := f.picker().scroll(false); err != nil || len(f.keys) != 2 || f.keys[0] != keyUp { // 1 até a primeira + 1
		t.Fatalf("%v %q", err, f.keys)
	}
}

// O celular que olha um terminal de Claude recebe o menu quando ele muda (e null quando some).
// "Ouvir": quem começa a ler avisa as janelas deste PC; celular e Studio remoto não recebem.
func TestListeningReachesOnlyLocalWindows(t *testing.T) {
	h, _ := newWatchHub()
	h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	pc, phone, remote := h.add(), h.add(), h.add()
	phone.phone = true
	remote.remote = "chave"
	got := func(c *client) bool {
		for {
			select {
			case m := <-c.out:
				if string(m) == `{"ev":"listening","from":"abc"}` {
					return true
				}
			case <-time.After(20 * time.Millisecond):
				return false
			}
		}
	}
	rec := httptest.NewRecorder()
	(&server{hub: h}).serveChat(rec, httptest.NewRequest(http.MethodPost, "/api/chat/listening", strings.NewReader(`{"from":"abc"}`)), "")
	if rec.Code != http.StatusOK || !got(pc) || got(phone) || got(remote) {
		t.Fatalf("aviso: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAgentMenuSentToPhone(t *testing.T) {
	var menuScreen, idleScreen string
	for _, c := range loadMenuFixtures(t) {
		switch c.Name {
		case "real: /mcp submenu do servidor":
			menuScreen = c.Screen
		case "real: sem menu: caixa vazia":
			idleScreen = c.Screen
		}
	}
	if menuScreen == "" || idleScreen == "" {
		t.Fatal("fixtures")
	}
	drain := func(c *client) []map[string]any {
		var out []map[string]any
		for {
			select {
			case m := <-c.out:
				var ev map[string]any
				if json.Unmarshal(m, &ev) == nil && ev["ev"] == "agent_menu" {
					out = append(out, ev)
				}
			case <-time.After(20 * time.Millisecond):
				return out
			}
		}
	}
	h, _ := newWatchHub()
	h.paneAgentMap = map[int]string{4: "claude", 5: "codex"}
	pc, phone := h.add(), h.add()
	phone.phone = true
	h.setWatch(pc, []int{4, 5})
	h.setWatch(phone, []int{4, 5})
	drain(pc)
	drain(phone)

	h.fromBridge(screenEvent(4, menuScreen, 0))
	got := drain(phone)
	if len(got) != 1 || got[0]["menu"] == nil {
		t.Fatalf("celular: %v", got)
	}
	if m := got[0]["menu"].(map[string]any); m["title"] != "beth-ponte" || m["selected"] != float64(0) {
		t.Fatalf("menu: %v", m)
	}
	if got := drain(pc); len(got) != 0 {
		t.Fatalf("PC: %v", got)
	}
	h.fromBridge(screenEvent(4, menuScreen, 0))
	if got := drain(phone); len(got) != 0 {
		t.Fatalf("repetiu: %v", got)
	}
	h.fromBridge(screenEvent(4, idleScreen, 0))
	if got := drain(phone); len(got) != 1 || got[0]["menu"] != nil {
		t.Fatalf("sumiu: %v", got)
	}
	h.fromBridge(screenEvent(5, menuScreen, 0))
	if got := drain(phone); len(got) != 0 {
		t.Fatalf("codex: %v", got)
	}
	// menu da tela guardada para a escolha
	h.fromBridge(screenEvent(4, menuScreen, 0))
	if m, err := h.currentMenu(4); err != nil || m == nil || m.Options[1].Label != "Reconnect" {
		t.Fatalf("currentMenu: %+v %v", m, err)
	}
	// e para o "Ouvir" do Studio do PC, sem o chat ligado
	h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	ask := func(remote string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		(&server{hub: h}).serveChat(rec, httptest.NewRequest(http.MethodPost, "/api/chat/menu", strings.NewReader(`{"pane":4}`)), remote)
		return rec
	}
	if rec := ask(""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Reconnect"`) {
		t.Fatalf("menu para ouvir: %d %s", rec.Code, rec.Body.String())
	}
	if rec := ask("chave"); rec.Code != http.StatusForbidden {
		t.Fatalf("remoto: %d", rec.Code)
	}
	h.fromBridge(screenEvent(4, "antigo", 12))
	if rec := ask(""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"menu":null`) {
		t.Fatalf("rolado, para ouvir: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := h.currentMenu(4); !errors.Is(err, errMenuLive) {
		t.Fatalf("rolado: %v", err)
	}
}
