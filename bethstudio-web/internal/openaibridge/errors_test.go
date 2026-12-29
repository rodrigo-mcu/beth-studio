package openaibridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Cópia das regras de rtrJudge (claude_router_auto.go) e de rtrStreamStatus (claude_router_proxy.go),
// para provar que o que sai daqui é classificado certo por eles. Se mudarem lá, atualize aqui.
var (
	judgeCredit  = regexp.MustCompile(`(?i)credit balance|insufficient[ _](?:\w+[ _])?(?:balance|credits?|funds|quota)|out of credits?|no credits? (?:left|remaining|available)|not enough (?:credits?|balance|funds)|payment[ _]required|exceeded your current quota|used (?:up )?(?:all )?(?:of )?your plan|usage limit (?:reached|exceeded)|quota[ _]exceeded|billing_error`)
	judgeModel   = regexp.MustCompile(`(?i)model_not_found|\b(?:unknown|invalid|no such|unsupported) model\b|\bmodel\b.{0,140}(?:not[ _]found|do(?:es)? not exist|doesn't exist|no longer available|not available|is not supported|has been (?:removed|retired))|not_found_error.{0,60}model`)
	judgeContent = regexp.MustCompile(`(?i)messages[.\[]|content[ _]?(?:block|polic|filter)|tool_|\btools?\b|image|thinking|signature|too long|context (?:length|window)|max_tokens`)
	judgeDate    = regexp.MustCompile(`(?i)(?:until|reset|renew|available|again|retry)[^0-9]{0,40}(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
)

func judgeText(body []byte) string {
	var r struct {
		Error struct{ Type, Message string }
	}
	_ = json.Unmarshal(body, &r)
	return r.Error.Type + "  " + r.Error.Message
}

// judgeWait: rtrWhen, só com as formas de Retry-After que Error.Header escreve.
func judgeWait(h http.Header, body []byte) time.Duration {
	n, _ := strconv.Atoi(h.Get("Retry-After"))
	d := time.Duration(n) * time.Second
	if m := judgeDate.FindSubmatch(body); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, string(m[1])); err == nil {
			d = max(d, time.Until(t))
		}
	}
	return d
}

func judge(status int, h http.Header, body []byte) string {
	text := judgeText(body)
	switch {
	case status == 402:
		return "sem_credito"
	case status == 400 || status == 403 || status == 404 || status == 422:
		if !judgeContent.MatchString(text) {
			if judgeCredit.MatchString(text) {
				return "sem_credito"
			}
			if judgeModel.MatchString(text) {
				return "modelo"
			}
		}
		if status == 403 {
			return "recusada"
		}
		return "formato"
	case status == 401:
		return "recusada"
	case status == 429:
		if judgeCredit.MatchString(text) || judgeWait(h, body) >= 10*time.Minute {
			return "sem_credito"
		}
		return "limite"
	case status == 408 || status >= 500:
		return "servidor"
	}
	return "formato"
}

// streamJudge: rtrStreamStatus, para o erro que chega dentro do stream.
func streamJudge(body []byte) int {
	typ, _, _ := strings.Cut(judgeText(body), " ")
	status := map[string]int{"rate_limit_error": 429, "authentication_error": 401, "permission_error": 403, "billing_error": 402,
		"not_found_error": 404, "invalid_request_error": 400, "request_too_large": 413}[typ]
	if status == 0 {
		status = 500
	}
	if status != 400 && judgeCredit.MatchString(judgeText(body)) {
		status = 402
	}
	return status
}

func why(k Kind) string {
	if k == KindContext || k == KindEndpoint {
		return "formato"
	}
	return string(k)
}

func TestErrors(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		kind   Kind
		out    int
		typ    string
		has    string
		stream Kind // no stream, se for outro; "-" = só existe com o status HTTP
	}{
		{"cota", 429, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","type":"insufficient_quota","param":null,"code":"insufficient_quota"}}`, KindCredit, 402, "billing_error", "quota", ""},
		{"saldo", 429, `{"error":{"message":"Balance depleted","type":"insufficient_quota","code":"credit_balance_exhausted"}}`, KindCredit, 402, "billing_error", "", ""},
		{"teto do projeto", 429, `{"error":{"message":"Limit reached","type":"insufficient_quota","code":"project_spend_limit_exceeded"}}`, KindCredit, 402, "billing_error", "", ""},
		{"saldo de outro servidor", 402, `{"error":{"message":"Insufficient Balance","type":"unknown_error"}}`, KindCredit, 402, "billing_error", "", ""},
		{"por minuto", 429, `{"error":{"message":"Rate limit reached for gpt-x in organization org-falsa on tokens per min (TPM): Limit 30000, Used 29000, Requested 2000. Please try again in 2.5s.","type":"tokens","code":"rate_limit_exceeded"}}`, KindRate, 429, "rate_limit_error", "", ""},
		{"rápido demais", 429, `{"error":{"message":"Slow down","type":"rate_limit_error","code":"slow_down"}}`, KindRate, 429, "rate_limit_error", "", ""},
		{"chave", 401, `{"error":{"message":"Incorrect API key provided: sk-fal*****so.","type":"invalid_request_error","code":"invalid_api_key"}}`, KindAuth, 401, "authentication_error", "", ""},
		{"chave com 400", 400, `{"error":"Incorrect API key provided"}`, KindAuth, 401, "authentication_error", "", ""},
		{"país", 403, `{"error":{"message":"Country, region, or territory not supported","type":"request_forbidden","code":"unsupported_country_region_territory"}}`, KindAuth, 403, "permission_error", "", KindFormat},
		{"contexto", 400, `{"error":{"message":"Your input exceeds the context window of this model. Please adjust your input and try again.","type":"invalid_request_error","param":"input","code":"context_length_exceeded"}}`, KindContext, 400, "invalid_request_error", "prompt is too long: ", ""},
		{"contexto com números", 400, `{"error":{"message":"This model's maximum context length is 128,000 tokens. However, your messages resulted in 130500 tokens.","type":"invalid_request_error","code":"context_length_exceeded"}}`, KindContext, 400, "invalid_request_error", "prompt is too long: 130500 tokens > 128000 maximum", ""},
		{"contexto sem código", 400, `{"object":"error","message":"This model's maximum context length is 8192 tokens."}`, KindContext, 400, "invalid_request_error", "prompt is too long", ""},
		{"modelo", 404, `{"error":{"message":"The model 'gpt-inventado' does not exist or you do not have access to it.","type":"invalid_request_error","code":"model_not_found"}}`, KindModel, 404, "not_found_error", "model", ""},
		{"modelo com 403", 403, `{"error":{"message":"Project proj_falso does not have access to gpt-inventado","code":"model_not_found"}}`, KindModel, 404, "not_found_error", "", ""},
		{"parâmetro", 400, `{"error":{"message":"Unsupported parameter: for this model 'temperature' is not supported.","type":"invalid_request_error","param":"temperature","code":"unsupported_parameter"}}`, KindFormat, 400, "invalid_request_error", "", ""},
		{"esforço", 400, `{"error":{"message":"Unsupported value: 'max' is not supported with this model.","type":"invalid_request_error","param":"reasoning.effort","code":"unsupported_value"}}`, KindFormat, 400, "invalid_request_error", "does not support the effort parameter", ""},
		{"raciocínio cifrado", 400, `{"error":{"message":"The encrypted content could not be verified.","type":"invalid_request_error","code":"invalid_encrypted_content"}}`, KindFormat, 400, "invalid_request_error", "capability_rejected: thinking_signature", ""},
		{"sem Responses", 404, `404 page not found`, KindEndpoint, 404, "not_found_error", "address", "-"},
		{"sobrecarga", 503, `{"error":{"message":"Overloaded","type":"service_unavailable_error","code":"server_is_overloaded"}}`, KindServer, 529, "overloaded_error", "", ""},
		{"interno", 500, `{"error":{"message":"The server had an error","type":"server_error"}}`, KindServer, 500, "api_error", "", ""},
		{"página", 502, `<html>bad gateway</html>`, KindServer, 502, "api_error", "HTTP 502", "-"},
		{"grande", 413, ``, KindFormat, 413, "request_too_large", "", "-"},
		// falta de crédito ou pressa, com as mesmas palavras
		{"cota sem código", 429, `{"error":{"message":"Quota exceeded for metric generate_requests"}}`, KindCredit, 402, "billing_error", "Quota", ""},
		{"plano", 429, `{"error":{"message":"Usage limit reached for 5 hour. Your limit will reset later."}}`, KindCredit, 402, "billing_error", "", ""},
		{"cota por minuto", 429, `{"error":{"message":"Quota exceeded for quota metric 'Requests' and limit 'Requests per minute'","type":"rate_limit_error"}}`, KindRate, 429, "rate_limit_error", "per minute", ""},
		{"cota que volta logo", 429, `{"error":{"message":"You exceeded your current quota. Please retry in 22.6s.","code":429}}`, KindRate, 429, "rate_limit_error", "", ""},
		{"saldo com hora de voltar", 429, `{"error":{"message":"Insufficient balance, please retry in 20s"}}`, KindCredit, 402, "billing_error", "", ""},
		{"tokens por minuto", 429, `{"error":{"message":"Rate limit reached: too many tokens per minute. Please try again in 2s.","type":"tokens","code":"rate_limit_exceeded"}}`, KindRate, 429, "rate_limit_error", "", ""},
		{"interno que fala de contexto", 500, `{"error":{"message":"failed to allocate the context window","type":"server_error"}}`, KindServer, 500, "api_error", "", ""},
		// o nome do modelo não pode mudar o que o Router lê
		{"modelo thinking", 404, `{"error":{"message":"The model 'kimi-k2-thinking' does not exist","code":"model_not_found"}}`, KindModel, 404, "not_found_error", "model not found", ""},
		{"modelo image", 404, `{"error":{"message":"The model 'gpt-image-9' does not exist","type":"not_found_error"}}`, KindModel, 404, "not_found_error", "model not found", ""},
		// raciocínio que não está guardado lá
		{"item sumiu", 404, `{"error":{"message":"Item with id 'rs_1' not found. Items are not persisted when ` + "`store`" + ` is set to false.","type":"invalid_request_error","param":"input","code":null}}`, KindFormat, 400, "invalid_request_error", "capability_rejected: thinking_signature", ""},
		{"item sem o seguinte", 400, `{"error":{"message":"Item 'rs_1' of type 'reasoning' was provided without its required following item.","type":"invalid_request_error"}}`, KindFormat, 400, "invalid_request_error", "capability_rejected: thinking_signature", ""},
		{"outro 404", 404, `{"error":{"message":"Item with id 'msg_1' not found.","type":"invalid_request_error"}}`, KindEndpoint, 404, "not_found_error", "address", KindFormat},
		// só com max_tokens passa do contexto
		{"max_tokens vLLM", 400, `{"error":{"message":"'max_tokens' or 'max_completion_tokens' is too large: 32000. This model's maximum context length is 32768 tokens and your request has 5000 input tokens (32000 > 32768 - 5000).","type":"BadRequestError","code":400}}`, KindContext, 400, "invalid_request_error", overflow(5000, 32000, 32768), ""},
		{"max_tokens vLLM novo", 400, `{"error":{"message":"You passed 5000 input tokens and requested 32000 output tokens. However, the model's context length is only 32768 tokens, resulting in a maximum input length of 768 tokens. Please reduce the length of the input prompt.","code":400}}`, KindContext, 400, "invalid_request_error", overflow(5000, 32000, 32768), ""},
		{"max_tokens OpenAI", 400, `{"error":{"message":"This model's maximum context length is 128,000 tokens. However, you requested 140000 tokens (20000 in the messages, 120000 in the completion). Please reduce the length of the messages or completion.","code":"context_length_exceeded"}}`, KindContext, 400, "invalid_request_error", overflow(20000, 120000, 128000), ""},
		{"max_tokens em parcelas", 400, `{"error":{"message":"This endpoint's maximum context length is 131072 tokens. However, you requested about 150000 tokens (25000 of text input, 5000 of tool input, 120000 in the output).","code":400}}`, KindContext, 400, "invalid_request_error", overflow(30000, 120000, 131072), ""},
		{"entrada já não cabe", 400, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 10000 tokens (9000 in the messages, 1000 in the completion).","code":"context_length_exceeded"}}`, KindContext, 400, "invalid_request_error", "prompt is too long: 9000 tokens > 8192 maximum", ""},
		{"sem a divisão", 400, `{"error":{"message":"This model's maximum context length is 8192 tokens. However, you requested 10000 tokens.","code":"context_length_exceeded"}}`, KindContext, 400, "invalid_request_error", "prompt is too long: 10000 tokens > 8192 maximum", ""},
		{"max_tokens sozinho", 400, `{"error":{"message":"max_tokens (64000) exceeds the maximum token limit of 8192","type":"invalid_request_error"}}`, KindFormat, 400, "invalid_request_error", "max_tokens (64000)", ""},
	} {
		e := ConvertError(c.status, http.Header{}, []byte(c.body))
		if e.Kind != c.kind || e.Status != c.out || e.Type != c.typ || !strings.Contains(e.Message, c.has) {
			t.Errorf("%s: %+v", c.name, e)
		}
		if !json.Valid(e.Body()) {
			t.Errorf("%s: corpo inválido", c.name)
		}
		if got := judge(e.Status, e.Header(), e.Body()); got != why(c.kind) {
			t.Errorf("%s: o Router leria %q, e é %q: %s", c.name, got, why(c.kind), e.Body())
		}
		if c.stream == "-" {
			continue
		}
		// o mesmo erro, agora como evento no meio do fluxo
		want := c.kind
		if c.stream != "" {
			want = c.stream
		}
		for _, api := range []API{Responses, Chat} {
			s := request(t, Options{API: api}, "").NewStream()
			out := string(s.Feed([]byte("data: " + c.body + "\n\n")))
			g := readClaude(t, []byte(out))
			if s.Err() == nil || g.Err == nil {
				t.Errorf("%s no stream: não virou erro: %q", c.name, out)
				continue
			}
			if s.Err().Kind != want {
				t.Errorf("%s no stream: %+v", c.name, s.Err())
			}
			_, data, _ := strings.Cut(strings.TrimSpace(out), "data: ")
			if got := judge(streamJudge([]byte(data)), nil, []byte(data)); got != why(want) {
				t.Errorf("%s no stream: o Router leria %q, e é %q: %s", c.name, got, why(want), data)
			}
		}
	}
}

// overflow é a frase que o Claude Code procura para repetir com um max_tokens menor.
func overflow(in, out, most int) string {
	return fmt.Sprintf("input length and `max_tokens` exceed context limit: %d + %d > %d, decrease input length or `max_tokens` and try again", in, out, most)
}

// O texto do max_tokens passa pela expressão do Claude Code 2.1.358 e não proíbe repetir.
func TestOverflowText(t *testing.T) {
	claude := regexp.MustCompile("input length and `max_tokens` exceed context limit: (\\d+) \\+ (\\d+) > (\\d+)")
	e := ConvertError(400, nil, []byte(`{"error":{"message":"This model's maximum context length is 1,000 tokens. However, you requested 1,200 tokens (400 in the messages, 800 in the completion).","code":"context_length_exceeded"}}`))
	if m := claude.FindStringSubmatch(e.Message); len(m) != 4 || m[1] != "400" || m[2] != "800" || m[3] != "1000" || e.NoRetry {
		t.Errorf("%q %+v", m, e)
	}
}

// Um limite que demora: o Router o trata como cota esgotada, e Kind diz o mesmo. Para o Claude continua 429.
func TestLongWait(t *testing.T) {
	far := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	for _, c := range []struct {
		msg  string
		kind Kind
	}{
		{"Rate limit reached on requests per day (RPD): Limit 100, Used 100, Requested 1. Please try again in 14m24s.", KindCredit},
		{"Rate limit reached. Try again in 10m0s.", KindCredit},
		{"Rate limit reached. Try again in 9m59s.", KindRate},
		{"Too many requests, available again at " + far, KindCredit},
	} {
		body, _ := json.Marshal(map[string]any{"error": map[string]string{"message": c.msg, "code": "rate_limit_exceeded"}})
		e := ConvertError(429, nil, body)
		if e.Kind != c.kind || e.Status != 429 || e.Type != "rate_limit_error" || e.RetryAfter == 0 {
			t.Errorf("%s: %+v", c.msg, e)
		}
		if got := judge(e.Status, e.Header(), e.Body()); got != string(c.kind) {
			t.Errorf("%s: o Router leria %q", c.msg, got)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	rate := func(msg string) []byte {
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": msg, "code": "rate_limit_exceeded"}})
		return b
	}
	for _, c := range []struct {
		h    http.Header
		msg  string
		want time.Duration
		sent string
	}{
		{http.Header{"Retry-After-Ms": {"1500"}, "Retry-After": {"9"}}, "x", 1500 * time.Millisecond, "2"},
		{http.Header{"Retry-After": {"7"}}, "x", 7 * time.Second, "7"},
		{nil, "Please try again in 7m12s.", 432 * time.Second, "432"},
		{nil, "x", 0, ""},
	} {
		e := ConvertError(429, c.h, rate(c.msg))
		if e.RetryAfter != c.want || e.Header().Get("Retry-After") != c.sent {
			t.Errorf("%v %q: %v", c.h, c.msg, e.RetryAfter)
		}
	}
	// maior que o limite por minuto inteiro: repetir nunca resolve
	e := ConvertError(429, nil, rate("Request too large on tokens per min (TPM): Limit 30000, Requested 45000."))
	if !e.NoRetry || e.Header().Get("X-Should-Retry") != "false" || e.Kind != KindRate {
		t.Errorf("%+v", e)
	}
}
