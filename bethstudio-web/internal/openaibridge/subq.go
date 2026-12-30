package openaibridge

import (
	"encoding/json"
	"net/http"
)

// Server é um servidor que fala a Responses, mas só aceita parte dela. O zero é a OpenAI e quem a segue.
type Server int

const (
	// ServerSubQ: https://docs.subq.ai/endpoints/responses-api/, lida em 2026-12-30. Só vai o que ela
	// lista. O que muda em relação à OpenAI:
	//   - as instruções vão em instructions; developer não é citado, e um aviso no meio vira texto da pessoa;
	//   - sempre raciocina, com esforço low, high ou max; o raciocínio vem cifrado sem pedir (include), e
	//     não há resumo (reasoning.summary);
	//   - tool_choice só auto ou none, sem parallel_tool_calls;
	//   - o resultado de uma ferramenta é só texto; imagem PNG, JPEG ou WebP e PDF, dentro do pedido;
	//   - prompt_cache_key igual na conversa toda aproveita mais o cache;
	//   - não tem /responses/input_tokens.
	ServerSubQ Server = iota + 1
)

// subqRoom: o raciocínio gasta do max_output_tokens, e eles recomendam mais de 16 mil.
const subqRoom = 16384

func (c *converter) subq() bool { return c.o.Server == ServerSubQ && c.o.API == Responses }

// subqEffort: a documentação diz que minimal, medium e xhigh rodam como low, high e max.
func subqEffort(effort string, think bool) string {
	switch effort {
	case "low", "minimal", "none":
		return "low"
	case "max", "xhigh":
		return "max"
	case "":
		if !think { // tarefas pequenas do Claude Code: sem isto valeria high, bem mais lento
			return "low"
		}
		return "" // o padrão deles, high
	}
	return "high"
}

// resultsFirst põe os resultados de ferramenta antes do resto da mensagem, logo depois das chamadas.
func resultsFirst(l []inBlock) []inBlock {
	var out, rest []inBlock
	for _, b := range l {
		if b.Type == "tool_result" {
			out = append(out, b)
		} else {
			rest = append(rest, b)
		}
	}
	return append(out, rest...)
}

// subqForce: não há como obrigar uma ferramenta; o pedido vai em texto, no fim, sem mexer no cache.
func (c *converter) subqForce() {
	ch := c.in.ToolChoice
	if ch == nil || c.count || ch.Type != "any" && ch.Type != "tool" {
		return
	}
	c.drop("tool_choice " + ch.Type)
	what := "one of the available tools"
	if ch.Type == "tool" {
		what = "the tool " + c.toolName(ch.Name)
	}
	c.later = append(c.later, piece{quoted("<system-reminder>\nAnswer this turn by calling " + what + ".\n</system-reminder>"), "text"})
}

// openReasoning marca, no lugar do conteúdo cifrado, um raciocínio que veio aberto: o texto está no próprio
// bloco e volta em content, como eles pedem.
const openReasoning = "-"

// writeOpenReasoning escreve um raciocínio que veio aberto.
func (c *converter) writeOpenReasoning(s signature, text string) {
	c.item()
	c.b = append(c.b, `{"type":"reasoning","id":`...)
	c.b = appendString(c.b, s.id)
	c.b = append(c.b, `,"summary":[],"content":[`...)
	for i, p := range s.split(text) {
		if i > 0 {
			c.b = append(c.b, ',')
		}
		c.b = append(c.b, `{"type":"reasoning_text","text":`...)
		c.b = appendString(c.b, p)
		c.b = append(c.b, '}')
	}
	c.b = append(c.b, "]}"...)
}

// ConvertError traduz a resposta de erro deste pedido.
func (r *Request) ConvertError(status int, h http.Header, body []byte) *Error {
	in := readError(body)
	if r.o.Server == ServerSubQ && in.code() == "model_not_allowed" { // vem com 403, mas a chave serve
		in.Code = "model_not_found"
	}
	return classify(status, h, in)
}

// inlineImage: a imagem vai como está? A SubQ não aceita GIF nem endereço.
func (c *converter) inlineImage(s inSource, inline bool) bool {
	if c.subq() {
		return inline && imageTypes[s.Media] && s.Media != "image/gif"
	}
	return inline && imageTypes[s.Media] || s.Type == "url" && s.URL != ""
}

// instructions escreve as instruções fora do input.
func (c *converter) instructions(texts []json.RawMessage) {
	if len(texts) > 0 {
		c.key("instructions")
		c.b = appendJoined(c.b, texts)
	}
}
