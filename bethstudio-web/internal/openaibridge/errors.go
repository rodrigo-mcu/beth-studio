package openaibridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind é o que o erro quer dizer. Os textos são os motivos do Router (rtrVerdict.Why), menos
// KindContext, que lá é "formato".
type Kind string

const (
	KindCredit   Kind = "sem_credito"
	KindRate     Kind = "limite"
	KindAuth     Kind = "recusada"
	KindModel    Kind = "modelo"
	KindServer   Kind = "servidor"
	KindFormat   Kind = "formato"
	KindContext  Kind = "contexto"
	KindEndpoint Kind = "endereco" // o servidor não tem esta API: cadastrar como Chat, por exemplo
)

// Error é um erro no formato da Anthropic.
type Error struct {
	Kind       Kind
	Status     int
	Type       string
	Message    string
	Code       string        // o error.code da OpenAI
	RetryAfter time.Duration // 0 = o provedor não disse
	NoRetry    bool          // repetir igual não resolve
}

func (e *Error) Error() string { return e.Type + ": " + e.Message }

// Body é o corpo que o Claude Code espera.
func (e *Error) Body() []byte {
	b := append([]byte(nil), `{"type":"error","error":{"type":`...)
	b = appendString(b, e.Type)
	b = append(b, `,"message":`...)
	b = appendString(b, strings.ToValidUTF8(e.Message, "\uFFFD"))
	return append(b, "}}"...)
}

// Header põe os cabeçalhos do erro. Os outros da OpenAI (x-ratelimit-*, x-request-id) o Claude não lê.
func (e *Error) Header() http.Header {
	h := http.Header{"Content-Type": {"application/json"}}
	if e.RetryAfter > 0 {
		h.Set("Retry-After", strconv.Itoa(int(math.Ceil(e.RetryAfter.Seconds()))))
	}
	if e.NoRetry {
		h.Set("X-Should-Retry", "false")
	}
	return h
}

func badRequest(msg string) *Error {
	return &Error{Kind: KindFormat, Status: 400, Type: "invalid_request_error", Message: msg, NoRetry: true}
}

func serverError(status int, msg string) *Error {
	typ := "api_error"
	if status == 529 {
		typ = "overloaded_error"
	}
	return &Error{Kind: KindServer, Status: status, Type: typ, Message: msg}
}

var creditCodes = map[string]bool{
	"insufficient_quota": true, "credit_balance_exhausted": true, "billing_not_active": true, "billing_hard_limit_reached": true,
	"organization_spend_limit_exceeded": true, "project_spend_limit_exceeded": true, "api_key_spend_limit_exceeded": true,
	"organization_usage_limit_exceeded": true,
}

var (
	// As duas juntas são rtrNoCreditRe, do Router. creditRe é sempre falta de crédito; quotaRe também serve
	// a um limite por minuto (o Gemini diz "quota exceeded" nos dois casos): decide quem diz quando volta.
	creditRe  = regexp.MustCompile(`(?i)credit balance|insufficient[ _](?:\w+[ _])?(?:balance|credits?|funds|quota)|out of credits?|no credits? (?:left|remaining|available)|not enough (?:credits?|balance|funds)|payment[ _]required|billing_error`)
	quotaRe   = regexp.MustCompile(`(?i)exceeded your current quota|used (?:up )?(?:all )?(?:of )?your plan|usage limit (?:reached|exceeded)|quota[ _]exceeded`)
	minuteRe  = regexp.MustCompile(`(?i)per[ _-]?(?:minute|second)|\b[RT]PM\b`)
	contextRe = regexp.MustCompile(`(?i)context (?:window|length|size)|maximum context|(?:prompt|input|request) is too long|too many (?:input )?tokens|exceeds? (?:the )?(?:model'?s? )?(?:maximum |max )?(?:input )?token limit`)
	keyRe     = regexp.MustCompile(`(?i)(?:incorrect|invalid) api[ _-]?key`)
	noModelRe = regexp.MustCompile(`(?i)\bmodel\b.{0,140}(?:not found|do(?:es)? not exist|doesn't exist|no longer available)|\b(?:unknown|no such) model\b`)
	// rtrContentRe, do Router: com uma destas palavras ele não lê "o modelo não existe". O nome do modelo
	// pode ter uma ("kimi-k2-thinking").
	contentRe = regexp.MustCompile(`(?i)messages[.\[]|content[ _]?(?:block|polic|filter)|tool_|\btools?\b|image|thinking|signature|too long|context (?:length|window)|max_tokens`)
	// o raciocínio devolvido não está guardado lá, ou veio sem o que o acompanhava
	lostItemRe = regexp.MustCompile("(?i)\\bitem (?:with id )?['\"`]?rs_|items are not persisted when ['\"`]?store")
	// textos que o Router leria como "o modelo não existe" quando só um ajuste foi recusado
	likeModelRe = regexp.MustCompile(`(?i)\bmodel\b`)

	maxCtxRe = regexp.MustCompile(`(?i)(?:maximum context length|context (?:window|length|size)|limit)[^0-9]{0,30}([0-9][0-9,]{2,})`)
	gotCtxRe = regexp.MustCompile(`(?i)(?:resulted in|requested|contains?|has|got)[^0-9]{0,40}([0-9][0-9,]{2,})`)
	totalRe  = regexp.MustCompile(`(?i)requested (?:about )?([0-9][0-9,]*) tokens`)
	inputRe  = regexp.MustCompile(`(?i)([0-9][0-9,]*)(?: tokens)? (?:(?:in|from|of) (?:the |your )?(?:text )?(?:input|messages|prompt)|(?:input|prompt) tokens)`)
	outputRe = regexp.MustCompile(`(?i)([0-9][0-9,]*)(?: tokens)? (?:(?:in|for|of) (?:the |your )?(?:completion|output)|(?:completion|output) tokens)`)
	maxOutRe = regexp.MustCompile("(?i)max_(?:\\w+_)?tokens['\"`]?(?: is too large)?[ :=(]{1,3}([0-9][0-9,]*)")
	// max_tokens acima do que o modelo escreve: o contexto não tem culpa, e compactar não resolve
	onlyOutRe = regexp.MustCompile(`(?i)max_(?:\w+_)?tokens`)
	promptRe  = regexp.MustCompile(`(?i)context|prompt|input|messages`)
	limitRe   = regexp.MustCompile(`(?i)limit:? ([0-9][0-9,]*)`)
	askedRe   = regexp.MustCompile(`(?i)requested:? ([0-9][0-9,]*)`)
	// códigos de erro do stream que falam do pedido; os outros são do servidor
	requestCodeRe = regexp.MustCompile(`^(?:invalid_|unsupported_|image_|empty_image|failed_to_download_image|context_length|string_above|data_residency)|policy`)

	againRe = regexp.MustCompile(`(?i)(?:try again|retry) in ([0-9][0-9.hms]*)`)
	// rtrDateRe2, do Router
	untilRe = regexp.MustCompile(`(?i)(?:until|reset|renew|available|again|retry)[^0-9]{0,40}(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
)

func number(re *regexp.Regexp, s string) int {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	return n
}

type openAIError struct {
	Type    string `json:"type"`
	Code    any    `json:"code"`
	Param   string `json:"param"`
	Message string `json:"message"`
}

func (e *openAIError) code() string {
	s, _ := e.Code.(string)
	return s
}

// readError aceita {"error":{...}}, {"error":"texto"}, {"message":...}, {"detail":...} e a lista que
// alguns servidores mandam.
func readError(b []byte) openAIError {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var l []json.RawMessage
		if json.Unmarshal(b, &l) == nil && len(l) > 0 {
			b = l[0]
		}
	}
	var r struct {
		Error  json.RawMessage `json:"error"`
		Detail json.RawMessage `json:"detail"`
	}
	var e openAIError
	if json.Unmarshal(b, &r) != nil {
		if len(b) > 0 && b[0] != '<' { // uma página HTML não ajuda ninguém
			e.Message = string(b[:min(len(b), 300)])
		}
		return e
	}
	for _, raw := range []json.RawMessage{r.Error, r.Detail, b} {
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			e.Message = s
			return e
		}
		var x openAIError
		_ = json.Unmarshal(raw, &x) // um campo de tipo inesperado não estraga os outros
		if x.Message != "" || x.code() != "" {
			return x
		}
	}
	return e
}

// longWait é rtrLongWait, do Router: um limite que demora isto é cota esgotada, e não pressa.
const longWait = 10 * time.Minute

// contextText escolhe entre os dois textos com que o Claude Code se recupera. Se a entrada sozinha cabe,
// e só com max_tokens passa do limite, ele repete com um max_tokens menor; a frase tem de ser esta, com
// os três números (overflow = true). Em qualquer dúvida vai "prompt is too long", que o faz compactar:
// pode ser à toa, mas o pedido encolhe, e outro texto deixaria a conversa parada.
func contextText(msg string) (text string, overflow bool) {
	most, in, out := number(maxCtxRe, msg), number(inputRe, msg), number(outputRe, msg)
	if out == 0 {
		out = number(maxOutRe, msg)
	}
	total := number(totalRe, msg)
	if out > 0 && total > out {
		in = total - out // a entrada pode vir em parcelas (texto, ferramentas)
	}
	if in > 0 && out > 0 && in < most && in+out > most {
		return fmt.Sprintf("input length and `max_tokens` exceed context limit: %d + %d > %d, decrease input length or `max_tokens` and try again", in, out, most), true
	}
	if in == 0 {
		in = number(gotCtxRe, msg)
	}
	if most > 0 && in > most {
		return fmt.Sprintf("prompt is too long: %d tokens > %d maximum", in, most), false
	}
	return "prompt is too long: " + msg, false
}

// ConvertError traduz uma resposta de erro (status 400 ou mais).
func ConvertError(status int, h http.Header, body []byte) *Error {
	return classify(status, h, readError(body))
}

// classify: status 0 = o erro veio dentro do stream.
func classify(status int, h http.Header, in openAIError) *Error {
	code, msg := in.code(), strings.TrimSpace(in.Message)
	inStream, unknown := status == 0, false
	if inStream {
		status = streamStatus(code, in.Type)
		if n, ok := in.Code.(float64); ok && n >= 400 && n < 600 { // alguns servidores põem o status em code
			status = int(n)
		}
		// nem código nem tipo: só o texto pode dizer o que houve
		if unknown = status == 0; unknown {
			status = 500
		}
	}
	if msg == "" {
		if msg = code; msg == "" {
			msg = fmt.Sprintf("the provider answered with HTTP %d and no explanation", status)
		}
	}
	e := &Error{Status: status, Code: code, Message: msg, RetryAfter: retryAfter(h, msg)}
	set := func(k Kind, status int, typ string) *Error {
		e.Kind, e.Status, e.Type = k, status, typ
		return e
	}
	never := func(k Kind, status int, typ string) *Error {
		e.NoRetry, e.RetryAfter = true, 0
		return set(k, status, typ)
	}
	refused := unknown || status == 400 || status == 413 || status == 422
	// no stream vale até num erro 5xx: lá o Router também decide pelo texto (rtrStreamStatus)
	readable := inStream || status < 500
	credit := status == 402 || creditCodes[code] || creditCodes[in.Type] || readable && creditRe.MatchString(msg)
	if !credit && readable && quotaRe.MatchString(msg) {
		if credit = !minuteRe.MatchString(msg) && (e.RetryAfter == 0 || e.RetryAfter >= longWait); !credit {
			status, refused, unknown = 429, false, false
			e.Message = quotaRe.ReplaceAllString(msg, "rate limit reached") // o Router leria falta de crédito
		}
	}
	switch {
	case credit:
		return never(KindCredit, 402, "billing_error")
	case status == 401 || code == "invalid_api_key" || refused && keyRe.MatchString(msg):
		return never(KindAuth, 401, "authentication_error")
	case code == "context_length_exceeded" || refused && contextRe.MatchString(msg) && !(onlyOutRe.MatchString(msg) && !promptRe.MatchString(msg)):
		text, overflow := contextText(msg)
		if e.Message = text; overflow {
			e.RetryAfter = 0
			return set(KindContext, 400, "invalid_request_error") // o Claude Code repete, com outro max_tokens
		}
		return never(KindContext, 400, "invalid_request_error")
	case code == "invalid_encrypted_content" || (refused || status == 404) && lostItemRe.MatchString(msg):
		// com este texto o Claude Code tira o raciocínio antigo e repete uma vez
		e.Message = "capability_rejected: thinking_signature. Invalid `signature` in `thinking` block: " + msg
		return set(KindFormat, 400, "invalid_request_error")
	case code == "model_not_found" || (unknown || status < 429) && noModelRe.MatchString(msg):
		if e.Message = "model not found: " + msg; contentRe.MatchString(msg) {
			e.Message = "model not found: the provider does not have it, or this key has no access to it"
		}
		return never(KindModel, 404, "not_found_error")
	case status == 403:
		return never(KindAuth, 403, "permission_error")
	case (status == 404 || status == 405) && !inStream:
		e.Message = "the provider does not have this address (" + msg + "). Check the address and the API format in its settings"
		return never(KindEndpoint, 404, "not_found_error")
	case status == 413:
		return never(KindFormat, 413, "request_too_large")
	case status == 429:
		if most, got := number(limitRe, msg), number(askedRe, msg); most > 0 && got > most {
			// um pedido maior que o limite por minuto inteiro nunca passa nesta conta
			return never(KindRate, 429, "rate_limit_error")
		}
		e.NoRetry = h.Get("X-Should-Retry") == "false"
		if e.RetryAfter >= longWait { // para o Claude continua um limite, com a hora de voltar
			return set(KindCredit, 429, "rate_limit_error")
		}
		return set(KindRate, 429, "rate_limit_error")
	case status == 503 || status == 529 || code == "server_is_overloaded":
		e.NoRetry = h.Get("X-Should-Retry") == "false"
		return set(KindServer, 529, "overloaded_error")
	case status >= 500 || status == 408 || status == 409:
		e.NoRetry = h.Get("X-Should-Retry") == "false"
		return set(KindServer, max(status, 500), "api_error")
	}
	if p := in.Param; p == "reasoning.effort" || p == "reasoning_effort" || p == "reasoning" || strings.Contains(msg, "reasoning.effort") || strings.Contains(msg, "reasoning_effort") {
		// o Claude Code reconhece esta frase e repete sem o esforço
		e.Message = "This model does not support the effort parameter. " + msg
	}
	if likeModelRe.MatchString(e.Message) {
		e.Message += " (the provider refused a request setting, not the model or its tools)"
	}
	return never(KindFormat, 400, "invalid_request_error")
}

// streamStatus: o status que o erro teria fora do stream; 0 = ele não diz.
func streamStatus(code, typ string) int {
	switch {
	case code == "rate_limit_exceeded" || code == "slow_down" || typ == "rate_limit_error":
		return 429
	case code == "server_is_overloaded" || typ == "service_unavailable_error" || typ == "overloaded_error":
		return 529
	case typ == "invalid_request_error" || requestCodeRe.MatchString(code):
		return 400
	case typ == "authentication_error":
		return 401
	case typ == "permission_error":
		return 403
	case typ == "not_found_error":
		return 404
	case code == "" && (typ == "" || typ == "error"):
		return 0
	}
	return 500
}

// retryAfter segue a ordem da documentação: retry-after-ms, Retry-After e, na falta, o texto. Os
// x-ratelimit-reset-* não servem para isso.
func retryAfter(h http.Header, msg string) time.Duration {
	const most = 62 * 24 * time.Hour
	ok := func(d time.Duration) bool { return d > 0 && d < most }
	if n, err := strconv.ParseFloat(strings.TrimSpace(h.Get("Retry-After-Ms")), 64); err == nil && n < float64(most/time.Millisecond) {
		if d := time.Duration(n * float64(time.Millisecond)); ok(d) {
			return d
		}
	}
	v := strings.TrimSpace(h.Get("Retry-After"))
	if n, err := strconv.ParseFloat(v, 64); err == nil && n < most.Seconds() {
		if d := time.Duration(n * float64(time.Second)); ok(d) {
			return d
		}
	} else if t, err := http.ParseTime(v); err == nil && ok(time.Until(t)) {
		return time.Until(t)
	}
	if m := againRe.FindStringSubmatch(msg); m != nil {
		if d, err := time.ParseDuration(strings.TrimRight(m[1], ".")); err == nil && ok(d) {
			return d
		}
	}
	if m := untilRe.FindStringSubmatch(msg); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, m[1]); err == nil && ok(time.Until(t)) {
			return time.Until(t)
		}
	}
	return 0
}
