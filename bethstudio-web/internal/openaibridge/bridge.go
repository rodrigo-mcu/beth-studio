// Package openaibridge traduz entre a API Messages da Anthropic (a que o Claude Code fala) e as duas
// APIs de texto da OpenAI: Responses, a principal, e Chat Completions, para servidores "compatíveis
// com OpenAI" que só têm essa.
//
// É puro: não abre rede, não grava nada e não guarda estado entre pedidos. Quem chama manda o Body
// ao provedor e passa os bytes da resposta pelo Stream (ou por Response, sem streaming).
//
// Desenho e fontes: docs/superpowers/specs/2026-12-29-router-openai-design.md.
package openaibridge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// API é o formato que o provedor fala.
type API int

const (
	Responses API = iota // POST /v1/responses
	Chat                 // POST /v1/chat/completions
)

// Reasoning diz se o modelo raciocina: muda os campos que ele aceita.
type Reasoning int

const (
	ReasoningAuto Reasoning = iota // OpenAI e Responses: pelo nome do modelo; Chat de outros: não
	ReasoningOn
	ReasoningOff
)

// Options é o que o pedido não diz sobre o provedor. O zero serve para a OpenAI pela Responses.
type Options struct {
	API   API
	Model string // o nome no provedor; vazio = o do pedido
	Echo  string // o nome que a resposta mostra; vazio = o do pedido

	// Origin identifica provedor e conta (qualquer texto estável). O raciocínio cifrado só volta a
	// quem o criou: outro o recusaria. Vai no pedido ao Claude só como resumo criptográfico.
	Origin string

	Official   bool   // é a própria OpenAI: no Chat, usa max_completion_tokens e store:false
	Server     Server // só na Responses: um servidor com regras próprias (subq.go)
	Reasoning  Reasoning
	NoSummary  bool // não pede o resumo do raciocínio (a OpenAI pode exigir verificação da conta)
	AppendTool bool // Responses: ferramenta adiada só entra quando o Claude a carrega (additional_tools)
	MaxOutput  int  // teto de saída do modelo; 0 = sem teto
}

// path é o endereço depois de /v1.
func (a API) path() string {
	if a == Chat {
		return "/chat/completions"
	}
	return "/responses"
}

var versionRe = regexp.MustCompile(`/v\d+(?:alpha|beta)?\d*(?:/openai)?$`)

// URL junta o endereço do cadastro e um caminho como "/models", com ou sem /v1 no cadastro.
func URL(base, path string) string {
	base = strings.TrimRight(base, "/")
	if !versionRe.MatchString(base) {
		base += "/v1"
	}
	return base + path
}

var notTextRe = regexp.MustCompile(`(?i)embed|tts|whisper|transcri|audio|realtime|image|dall-e|sora|moderation|babbage|davinci|-instruct|rerank|(?:^|-)live(?:-|$)`)

// TextModel: um palpite, pelo nome, para esconder da lista o que não conversa (voz, imagem...).
func TextModel(id string) bool { return !notTextRe.MatchString(id) }

var gptRe = regexp.MustCompile(`(?i)(?:^|[/:])gpt-(\d+)(?:\.(\d+))?`)

// gptVersion: gpt-5.6-sol = 506; 0 = não é um gpt numerado.
func gptVersion(model string) int {
	m := gptRe.FindStringSubmatch(model)
	if m == nil {
		return 0
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	return a*100 + b
}

func (o *Options) reasons(model string) bool {
	switch o.Reasoning {
	case ReasoningOn:
		return true
	case ReasoningOff:
		return false
	}
	if o.API == Chat && !o.Official {
		return false
	}
	v := gptVersion(model)
	return !strings.Contains(strings.ToLower(model), "chatgpt") && (v == 0 || v >= 500)
}

func (o *Options) origin() string {
	h := sha256.Sum256([]byte("beth-origin|" + o.Origin))
	return hex.EncodeToString(h[:6])
}

// --- ids de ferramenta ------------------------------------------------------------------

const (
	idMark   = "oaix_" // um id que o Claude não aceitaria, guardado inteiro em base64url
	maxOutID = 64      // limite da OpenAI para call_id
)

var goodID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// toClaudeID: o id da OpenAI num formato que o Claude aceita e devolve igual.
func toClaudeID(id string) string {
	switch {
	case id == "":
		return "call_" + randomHex(12)
	case goodID.MatchString(id) && !strings.HasPrefix(id, idMark):
		return id
	}
	return idMark + base64.RawURLEncoding.EncodeToString([]byte(id))
}

// toOpenAIID desfaz toClaudeID. Um id longo de outro provedor vira sempre o mesmo id curto.
func toOpenAIID(id string) string {
	if s, ok := strings.CutPrefix(id, idMark); ok {
		if b, err := base64.RawURLEncoding.DecodeString(s); err == nil && utf8.Valid(b) {
			id = string(b)
		}
	}
	if len(id) > maxOutID {
		h := sha256.Sum256([]byte(id))
		return "call_" + hex.EncodeToString(h[:20])
	}
	return id
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// --- raciocínio -------------------------------------------------------------------------

// O raciocínio cifrado da OpenAI viaja no campo signature do bloco thinking, que o Claude Code
// guarda no histórico dele e devolve sem mexer. Nada fica no disco deste lado.
//
//	oaib1.<origem>.r.<id do item>.<tamanhos das partes do resumo>.<encrypted_content>
//	oaib1.<origem>.c.<campo do Chat onde o texto veio>
const sigMark = "oaib1."

type signature struct {
	id    string
	parts []int // tamanho de cada parte do resumo, para devolvê-lo igual
	enc   string
	field string // Chat: reasoning_content ou reasoning
}

func (s signature) encode(origin string) string {
	if s.field != "" {
		return sigMark + origin + ".c." + s.field
	}
	p := make([]string, len(s.parts))
	for i, n := range s.parts {
		p[i] = strconv.Itoa(n)
	}
	return sigMark + origin + ".r." + s.id + "." + strings.Join(p, "-") + "." + s.enc
}

func parseSignature(v, origin string) (s signature, ok bool) {
	v, ok = strings.CutPrefix(v, sigMark+origin+".")
	if !ok {
		return s, false
	}
	if f, is := strings.CutPrefix(v, "c."); is {
		s.field = f
		return s, f == "reasoning_content" || f == "reasoning"
	}
	f := strings.SplitN(v, ".", 4)
	if len(f) != 4 || f[0] != "r" || !goodID.MatchString(f[1]) || f[3] == "" {
		return s, false
	}
	s.id, s.enc = f[1], f[3]
	if f[2] != "" {
		for _, x := range strings.Split(f[2], "-") {
			n, err := strconv.Atoi(x)
			if err != nil || n < 0 {
				return s, false
			}
			s.parts = append(s.parts, n)
		}
	}
	return s, true
}

const partSep = "\n\n"

// split devolve as partes do resumo como a OpenAI as mandou.
func (s signature) split(text string) []string {
	var out []string
	rest := text
	for i, n := range s.parts {
		if i > 0 {
			var ok bool
			if rest, ok = strings.CutPrefix(rest, partSep); !ok {
				out = nil
				break
			}
		}
		if n > len(rest) {
			out = nil
			break
		}
		out, rest = append(out, rest[:n]), rest[n:]
	}
	if text != "" && (len(out) == 0 || rest != "") {
		return []string{text}
	}
	return out
}

// --- JSON -------------------------------------------------------------------------------

const hexDigits = "0123456789abcdef"

// appendEscaped escreve s dentro de uma string JSON, sem as aspas e sem passar por reflexão.
func appendEscaped[T string | []byte](b []byte, s T) []byte {
	from := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		b = append(b, s[from:i]...)
		from = i + 1
		switch c {
		case '"', '\\':
			b = append(b, '\\', c)
		case '\n':
			b = append(b, '\\', 'n')
		case '\t':
			b = append(b, '\\', 't')
		case '\r':
			b = append(b, '\\', 'r')
		default:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&15])
		}
	}
	return append(b, s[from:]...)
}

func appendString[T string | []byte](b []byte, s T) []byte {
	b = append(b, '"')
	b = appendEscaped(b, s)
	return append(b, '"')
}
