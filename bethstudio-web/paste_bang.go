package main

// paste_bang.go — o texto que o Studio cola num agente nunca começa com "!".
//
// "!" no começo da caixa é o atalho de shell do Claude Code e do Codex: o resto da mensagem é
// executado como comando. O link de imagem do Studio (![image](caminho)) começa com "!", então
// uma mensagem com a imagem na frente era executada em vez de enviada (30/12/2026).
//
// Medido com os programas de verdade (Claude Code 2.1.358 e codex-cli 0.149.0): um espaço ou uma
// quebra de linha na frente bastam para o Claude, mas o Codex apara o começo e executa do mesmo
// jeito. Texto na frente ("Imagem: ") serve para os dois, e o link continua inteiro.
//
// Toda colagem (terminal, chat, fila, celular, automações, Falar) passa por bridge.write, onde
// isto entra. Só o link do Studio muda: o "!comando" que a pessoa escreve segue como está. O
// frontend desconta o prefixo ao mostrar a miniatura e ao casar o envio com a conversa
// (chatImages.ts e shared/outbox.ts: IMAGE_LEAD).

import (
	"encoding/json"
	"regexp"
	"strings"
)

const pasteImageLead = "Imagem: "

// O link que markdownImageLink monta: sempre "image" e um caminho local absoluto.
var studioImageStart = regexp.MustCompile(`^\s*!\[image\]\((?:[A-Za-z]:/|/)`)

// safePaste: o pedido "paste" com o texto que não vira comando. Outros pedidos voltam iguais.
func (h *hub) safePaste(v any) any {
	m, ok := v.(map[string]any)
	if !ok || m["op"] != "paste" {
		return v
	}
	data, _ := m["data"].(string)
	if !studioImageStart.MatchString(data) {
		return v
	}
	lead := pasteImageLead
	if pane, ok := m["pane_id"].(int); ok && h.claudeHasDraft(pane) {
		lead = " " // já há texto na caixa do Claude: a imagem entra no meio dele
	}
	out := make(map[string]any, len(m))
	for k, x := range m {
		out[k] = x
	}
	out["data"] = lead + strings.TrimLeft(data, " \t\r\n")
	return out
}

// claudeHasDraft: a última tela mostra texto digitado na caixa do Claude. Tela velha não faz
// mal: o espaço também evita o modo shell dele.
func (h *hub) claudeHasDraft(pane int) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	raw, claude := h.screens[pane], h.paneAgentMap[pane] == "claude"
	h.mu.Unlock()
	if raw == nil || !claude {
		return false
	}
	var ev struct {
		Text   string `json:"text"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal(raw, &ev) != nil || ev.Offset > 0 {
		return false
	}
	kind, _ := claudeInputState(ev.Text)
	return kind == claudeInputDraft
}

// spokenText: a transcrição não começa com "!" (ninguém dita o atalho de shell).
func spokenText(s string) string { return strings.TrimLeft(s, "! \t\r\n") }
