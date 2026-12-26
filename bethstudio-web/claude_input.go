package main

// claude_input.go — o que está na caixa de entrada do Claude Code, para o celular.
//
// O Claude Code mostra na caixa ("❯ …" entre as bordas ─) ou uma sugestão de próximo
// prompt apagada (esmaecida ou em cinza: hibMuted; no PC se aceita com Tab), ou o que a pessoa já digitou
// (texto normal). O celular mostra isso acima do campo de digitar para enviar com um
// toque (Composer.tsx).
//
// Mesma leitura da hibernação (hibernate_screen.go): hibDropDimInput tira o esmaecido
// da linha da caixa e hibClaudeInput acha a caixa. Sem o esmaecido sobra texto =
// rascunho; só com o esmaecido aparece texto = sugestão. O `Try "…"` (dica genérica
// da caixa vazia) não é sugestão.
//
// Custo: nenhuma leitura de tela a mais. Roda só sobre a tela que a ponte já manda
// para um celular que está olhando aquele terminal, só para terminais de Claude
// (agent_ident.go), e o evento só vai quando o estado muda para aquele celular.
//
// Evento: {"ev":"claude_input","pane_id":N,"kind":"suggestion"|"draft"|"empty","text":"…"}

import (
	"encoding/json"
	"strings"
)

const (
	claudeInputEmpty      = "empty"
	claudeInputSuggestion = "suggestion"
	claudeInputDraft      = "draft"
	// texto longo demais não é sugestão de uma linha nem rascunho que caiba no aviso
	claudeInputMaxRunes = 4000
)

// claudeInputState: o estado da caixa de entrada do Claude na tela (texto da ponte,
// com escapes SGR). Sem a caixa à vista (pedido de permissão, menu, outro programa)
// = vazio.
func claudeInputState(sgr string) (kind, text string) {
	typed, _, ok := hibClaudeInput(hibScreenPlain(sgr))
	if !ok {
		return claudeInputEmpty, ""
	}
	if typed != "" && !hibPlaceholder.MatchString(typed) {
		return claudeInputDraft, claudeInputClip(typed)
	}
	all, _, ok := hibClaudeInput(plainText(sgr))
	if !ok || all == "" || hibPlaceholder.MatchString(all) {
		return claudeInputEmpty, ""
	}
	return claudeInputSuggestion, claudeInputClip(all)
}

func claudeInputClip(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " "))
	if r := []rune(s); len(r) > claudeInputMaxRunes {
		return string(r[:claudeInputMaxRunes])
	}
	return s
}

// claudeInputMsg: o evento para o terminal, a partir do evento "screen" da ponte.
// ok=false = não se aplica (tela do histórico rolado, evento inválido).
func claudeInputMsg(raw []byte) (pane int, msg []byte, ok bool) {
	var ev struct {
		PaneID *int   `json:"pane_id"`
		Text   string `json:"text"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.PaneID == nil || ev.Offset > 0 {
		return 0, nil, false // rolado para o histórico: a caixa não está na tela
	}
	kind, text := claudeInputState(ev.Text)
	b, err := json.Marshal(map[string]any{"ev": "claude_input", "pane_id": *ev.PaneID, "kind": kind, "text": text})
	if err != nil {
		return 0, nil, false
	}
	return *ev.PaneID, b, true
}

// sendClaudeInput: depois de entregar uma tela, manda aos celulares em cs que olham o
// terminal o estado da caixa, se for um terminal de Claude e o estado mudou para eles.
func (h *hub) sendClaudeInput(raw []byte, cs []*client) {
	var phones []*client
	for _, c := range cs {
		if c.phone {
			phones = append(phones, c)
		}
	}
	if len(phones) == 0 {
		return
	}
	h.sendAgentMenu(raw, phones) // menus de escolha como botões (agent_menu.go)
	pane, ok := screenPaneID(raw)
	if !ok {
		return
	}
	h.mu.Lock()
	claude := h.paneAgentMap[pane] == "claude"
	h.mu.Unlock()
	if !claude {
		return
	}
	_, msg, ok := claudeInputMsg(raw)
	if !ok {
		return
	}
	var send []*client
	h.mu.Lock()
	for _, c := range phones {
		if !c.watch[pane] {
			continue
		}
		if c.input == nil {
			c.input = map[int]string{}
		}
		if c.input[pane] == string(msg) {
			continue
		}
		c.input[pane] = string(msg)
		send = append(send, c)
	}
	h.mu.Unlock()
	for _, c := range send {
		c.enqueue(msg)
	}
}

func screenPaneID(raw []byte) (int, bool) {
	var ev struct {
		PaneID *int `json:"pane_id"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.PaneID == nil {
		return 0, false
	}
	return *ev.PaneID, true
}
