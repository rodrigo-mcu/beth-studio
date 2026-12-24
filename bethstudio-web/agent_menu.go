package main

// agent_menu.go — menus de escolha dos agentes como botões no celular.
//
// Quando a tela de um agente mostra um menu (lista com cursor, setas e Enter), o
// detector daquele agente (claude_menu.go; um por agente, para o Codex entrar depois)
// devolve título, opções e qual está no cursor. O celular que olha o terminal recebe
//
//	{"ev":"agent_menu","pane_id":N,"menu":{…}|null}
//
// só quando muda (mesma regra do claude_input.go: nenhuma leitura de tela a mais, roda
// sobre a tela que a ponte já manda ao celular).
//
// Tocar numa opção manda {"op":"menu_pick","pane_id":N,"index":i,"data":"rótulo"}. O
// servidor relê o menu da última tela, acha a opção pelo rótulo (se a lista rolou, o
// índice muda), manda as setas uma a uma, relê a tela até o cursor estar nela e só
// então manda o Enter. Se o cursor não chega lá, nada é confirmado. Não usa o número
// da opção: no pedido de permissão e na pergunta de seleção o número confirma na hora,
// mas em outros menus só move o cursor; setas + releitura valem para todos.
// "kind":"move" só leva o cursor, sem Enter (a opção de escrever a resposta: o texto vem do
// campo do celular). "kind":"more_down"/"more_up" só rola a lista (setas além da última/primeira opção).
// Resposta: {"ev":"menu_pick","pane_id":N,"ok":bool,"error":"…","label":"…"}.

import (
	"encoding/json"
	"errors"
	"sync"
	"time"
)

type agentMenuOption struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Num    int    `json:"num,omitempty"`
	Group  string `json:"group,omitempty"`
}

type agentMenu struct {
	// "menu" ou "permission" (pedido de permissão do agente)
	Kind      string            `json:"kind"`
	Title     string            `json:"title"`
	Question  string            `json:"question,omitempty"`
	Context   []string          `json:"context,omitempty"`
	Options   []agentMenuOption `json:"options"`
	Selected  int               `json:"selected"`
	Numbered  bool              `json:"numbered,omitempty"`
	MoreAbove int               `json:"more_above,omitempty"`
	MoreBelow int               `json:"more_below,omitempty"`
	Hint      string            `json:"hint,omitempty"`
}

// agentMenuDetectors: um detector por agente (nome de agent_ident.go).
var agentMenuDetectors = map[string]func(sgr string) *agentMenu{
	"claude": claudeMenuDetect,
}

func detectAgentMenu(agent, sgr string) *agentMenu {
	if det := agentMenuDetectors[agent]; det != nil {
		return det(sgr)
	}
	return nil
}

// agentMenuMsg: o evento para um terminal a partir do evento "screen" da ponte.
// ok=false = não se aplica (histórico rolado, evento inválido).
func agentMenuMsg(agent string, raw []byte) (msg []byte, ok bool) {
	var ev struct {
		PaneID *int   `json:"pane_id"`
		Text   string `json:"text"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.PaneID == nil || ev.Offset > 0 {
		return nil, false
	}
	b, err := json.Marshal(map[string]any{"ev": "agent_menu", "pane_id": *ev.PaneID, "menu": detectAgentMenu(agent, ev.Text)})
	if err != nil {
		return nil, false
	}
	return b, true
}

// sendAgentMenu: como sendClaudeInput, para o menu.
func (h *hub) sendAgentMenu(raw []byte, phones []*client) {
	pane, ok := screenPaneID(raw)
	if !ok {
		return
	}
	h.mu.Lock()
	agent := h.paneAgentMap[pane]
	h.mu.Unlock()
	if agentMenuDetectors[agent] == nil {
		return
	}
	msg, ok := agentMenuMsg(agent, raw)
	if !ok {
		return
	}
	var send []*client
	h.mu.Lock()
	for _, c := range phones {
		if !c.watch[pane] {
			continue
		}
		if c.menu == nil {
			c.menu = map[int]string{}
		}
		if c.menu[pane] == string(msg) {
			continue
		}
		c.menu[pane] = string(msg)
		send = append(send, c)
	}
	h.mu.Unlock()
	for _, c := range send {
		c.enqueue(msg)
	}
}

// --- escolher uma opção --------------------------------------------------------

const (
	keyUp   = "\x1b[A"
	keyDown = "\x1b[B"
)

var (
	errMenuGone    = errors.New("O menu não está mais na tela.")
	errMenuChanged = errors.New("O menu mudou. Confira as opções e toque de novo.")
	errMenuStuck   = errors.New("O cursor não chegou à opção; nada foi confirmado.")
	errMenuBusy    = errors.New("Ainda escolhendo a opção anterior.")
	errMenuLive    = errors.New("Volte ao vivo (fim da tela) para escolher.")
)

// menuPicker: o que a escolha precisa do hub (os testes trocam).
type menuPicker struct {
	menu  func() (*agentMenu, error) // o menu da última tela
	keys  func(data string) error    // teclas para o terminal
	sleep func(time.Duration)
	// prazos
	step, wait, poll time.Duration
}

func (p menuPicker) waitFor(cond func(*agentMenu) bool) (*agentMenu, bool) {
	deadline := p.wait
	for spent := time.Duration(0); ; spent += p.poll {
		m, err := p.menu()
		if err == nil && cond(m) {
			return m, true
		}
		if spent >= deadline {
			return m, false
		}
		p.sleep(p.poll)
	}
}

func findOption(m *agentMenu, label string) int {
	if m == nil {
		return -1
	}
	for i, o := range m.Options {
		if o.Label == label {
			return i
		}
	}
	return -1
}

// pick: leva o cursor até a opção com esse rótulo (até 3 rodadas, se a lista rolar ou
// a primeira seta só tirar o foco da busca) e confirma com Enter.
func (p menuPicker) pick(label string) error {
	if err := p.moveTo(label); err != nil {
		return err
	}
	return p.keys("\r")
}

// moveTo: só leva o cursor até a opção e confere na tela.
func (p menuPicker) moveTo(label string) error {
	m, err := p.menu()
	if err != nil {
		return err
	}
	if m == nil {
		return errMenuGone
	}
	if findOption(m, label) < 0 {
		return errMenuChanged
	}
	for round := 0; ; round++ {
		at := findOption(m, label)
		if at < 0 {
			return errMenuChanged
		}
		if at == m.Selected {
			break
		}
		if round >= 3 {
			return errMenuStuck
		}
		delta, key := at-m.Selected, keyDown
		if delta < 0 {
			delta, key = -delta, keyUp
		}
		for i := 0; i < delta; i++ {
			if err := p.keys(key); err != nil {
				return err
			}
			p.sleep(p.step)
		}
		got, ok := p.waitFor(func(x *agentMenu) bool {
			i := findOption(x, label)
			return i >= 0 && i == x.Selected
		})
		if got == nil {
			return errMenuGone
		}
		m = got
		if ok {
			break
		}
	}
	return nil
}

// scroll: setas até passar da última (ou primeira) opção à vista e mais meia página,
// para a lista rolar (o Claude rola uma linha por seta depois da borda).
func (p menuPicker) scroll(down bool) error {
	m, err := p.menu()
	if err != nil {
		return err
	}
	if m == nil {
		return errMenuGone
	}
	page := len(m.Options) / 2
	if page < 1 {
		page = 1
	}
	n, key := m.Selected+page, keyUp
	if down {
		n, key = len(m.Options)-1-m.Selected+page, keyDown
	}
	for i := 0; i < n; i++ {
		if err := p.keys(key); err != nil {
			return err
		}
		p.sleep(p.step)
	}
	return nil
}

// menuLocks: uma escolha por vez em cada terminal.
var menuLocks sync.Map // pane -> *sync.Mutex

// currentMenu: o menu da última tela guardada deste terminal.
func (h *hub) currentMenu(pane int) (*agentMenu, error) {
	h.mu.Lock()
	raw := h.screens[pane]
	agent := h.paneAgentMap[pane]
	h.mu.Unlock()
	var ev struct {
		Text   string `json:"text"`
		Offset int    `json:"offset"`
	}
	if raw == nil || json.Unmarshal(raw, &ev) != nil {
		return nil, nil
	}
	if ev.Offset > 0 {
		return nil, errMenuLive
	}
	return detectAgentMenu(agent, ev.Text), nil
}

// menuPick: a operação do celular. keys manda teclas ao terminal (ponte).
func (h *hub) menuPick(pane int, kind, label string, keys func(string) error) error {
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return errMenuBusy
	}
	defer lock.Unlock()
	p := menuPicker{
		menu:  func() (*agentMenu, error) { return h.currentMenu(pane) },
		keys:  keys,
		sleep: time.Sleep,
		step:  35 * time.Millisecond,
		wait:  1500 * time.Millisecond,
		poll:  50 * time.Millisecond,
	}
	switch kind {
	case "more_down":
		return p.scroll(true)
	case "more_up":
		return p.scroll(false)
	case "move":
		return p.moveTo(label)
	}
	return p.pick(label)
}
