package openaibridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strconv"
)

const (
	imageGuess = 3000 // imagem cujo tamanho não se descobre
	imageMost  = 12000
	pdfGuess   = 20000
	perMessage = 6
	perTool    = 4
)

// outText é um content já convertido: uma string ou uma lista de partes.
type outText struct {
	raw   json.RawMessage
	parts []outPart
}

type outPart struct {
	Type  string          `json:"type"`
	Text  json.RawMessage `json:"text"`
	Image json.RawMessage `json:"image_url"` // no Chat, {"url":...}
	File  json.RawMessage `json:"file_data"`
}

func (t *outText) UnmarshalJSON(b []byte) error {
	if b[0] == '[' {
		return json.Unmarshal(b, &t.parts)
	}
	t.raw = append(t.raw, b...)
	return nil
}

func (t *outText) tokens() int {
	n := 0
	if isString(t.raw) {
		n = textTokens(t.raw)
	}
	for _, p := range t.parts {
		switch p.Type {
		case "input_image", "image_url":
			var u struct {
				URL json.RawMessage `json:"url"`
			}
			if json.Unmarshal(p.Image, &u) == nil {
				p.Image = u.URL
			}
			n += imageTokens(p.Image)
		case "input_file":
			n += max(pdfGuess, len(p.File)/40)
		default:
			n += textTokens(p.Text)
		}
	}
	return n
}

// EstimateTokens estima a entrada de um pedido Messages contando só o que Convert manda com as mesmas
// Options. É para quem não conta tokens: Chat, e servidores Responses sem /responses/input_tokens.
func EstimateTokens(body []byte, o Options) int {
	r, bad := convert(body, o, true)
	if bad != nil {
		return len(body) / 2
	}
	type call struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	type item struct {
		call
		Content   outText           `json:"content"`
		Output    outText           `json:"output"`
		Summary   outText           `json:"summary"`
		Encrypted string            `json:"encrypted_content"`
		Tools     []json.RawMessage `json:"tools"`
		Calls     []struct {
			Function call `json:"function"`
		} `json:"tool_calls"`
		Reasoning  json.RawMessage `json:"reasoning"`
		Reasoning2 json.RawMessage `json:"reasoning_content"`
	}
	var out struct {
		System   json.RawMessage   `json:"instructions"`
		Tools    []json.RawMessage `json:"tools"`
		Input    []item            `json:"input"`
		Messages []item            `json:"messages"`
		Text     json.RawMessage   `json:"text"`
		Format   json.RawMessage   `json:"response_format"`
	}
	if json.Unmarshal(r.Body, &out) != nil {
		return len(body) / 2
	}
	tools := func(l []json.RawMessage) (n int) {
		for _, t := range l {
			n += perTool + textTokens(t)
		}
		return n
	}
	used := func(c call) int { return textTokens([]byte(c.Arguments)) + len(c.Name)/3 }
	n := textTokens(out.System) + tools(out.Tools) + textTokens(out.Text) + textTokens(out.Format)
	for _, l := range [][]item{out.Input, out.Messages} {
		for i := range l {
			m := &l[i]
			// o raciocínio cifrado conta mais ou menos como o raciocínio
			n += perMessage + m.Content.tokens() + m.Output.tokens() + max(m.Summary.tokens(), len(m.Encrypted)/4)
			n += used(m.call) + tools(m.Tools) + textTokens(m.Reasoning) + textTokens(m.Reasoning2)
			for _, x := range m.Calls {
				n += perMessage + used(x.Function)
			}
		}
	}
	return n + n/10
}

// imageTokens lê o tamanho na data URL: quadros de 32 x 32 com o maior multiplicador da documentação (1,2).
func imageTokens(raw json.RawMessage) int {
	_, data, inline := bytes.Cut(raw, []byte(";base64,"))
	if !inline {
		return imageGuess
	}
	c, _, err := image.DecodeConfig(io.LimitReader(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(data[:len(data)-1])), 1<<20))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return imageGuess
	}
	n := ((c.Width + 31) / 32) * ((c.Height + 31) / 32)
	return min(n+n/5+1, imageMost)
}

// textTokens percorre o JSON cru. Os pesos foram conferidos com o vocabulário o200k_base.
func textTokens(raw []byte) int {
	n := 0 // em décimos de token
	for i := 0; i < len(raw); {
		c := raw[i]
		j := i + 1
		switch {
		case c == '\\' && j < len(raw):
			j++
			if raw[i+1] == 'u' {
				j = min(i+6, len(raw))
				n += 6
			}
			n += 6
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			for j < len(raw) && (raw[j] >= 'a' && raw[j] <= 'z') {
				j++
			}
			n += 9 + (j-i-1)/6*6
		case c >= '0' && c <= '9':
			for j < len(raw) && j-i < 3 && raw[j] >= '0' && raw[j] <= '9' {
				j++
			}
			n += 10
		case c == ' ':
			for j < len(raw) && raw[j] == ' ' {
				j++
			}
			if j-i > 1 {
				n += 10
			}
		case c >= 0x80:
			switch {
			case c >= 0xF0:
				j, n = i+4, n+25
			case c >= 0xE0:
				j, n = i+3, n+8
			case c >= 0xC0:
				j, n = i+2, n+5
			}
		default:
			n += 8
		}
		i = j
	}
	return n / 10
}

// ParseCount lê a resposta de POST /v1/responses/input_tokens.
func ParseCount(body []byte) (int, bool) {
	var r struct {
		N *int `json:"input_tokens"`
	}
	if json.Unmarshal(body, &r) != nil || r.N == nil || *r.N < 0 {
		return 0, false
	}
	return *r.N, true
}

// CountBody é a resposta de count_tokens para o Claude.
func CountBody(n int) []byte {
	return append(strconv.AppendInt([]byte(`{"input_tokens":`), int64(n), 10), '}')
}
