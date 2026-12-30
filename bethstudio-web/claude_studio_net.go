package main

// claude_studio_net.go — testar um provedor (uma chamada curta a /v1/messages, no formato que
// o Claude Code usa) e ler o saldo. A chave só vai no cabeçalho, só ao servidor do provedor;
// redirecionamento não é seguido.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var cstHTTP = &http.Client{
	Timeout:       60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

const cstTestTokens = 16 // alguns servidores recusam menos que isso

func cstHeaders(h http.Header, key string) {
	// o Claude Code manda o valor do apiKeyHelper nos dois
	h.Set("Authorization", "Bearer "+key)
	h.Set("X-Api-Key", key)
	h.Set("User-Agent", "beth-studio")
}

func cstUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// cstProbeAll testa todos os modelos ao mesmo tempo; vale o primeiro erro, na ordem deles.
func cstProbeAll(ctx context.Context, p cstProvider, key string) cstTest {
	seen := map[string]bool{}
	var names []string
	for _, n := range p.names() {
		if n = strings.TrimSuffix(n, "[1m]"); !seen[n] { // o Claude tira o [1m] antes de pedir
			seen[n] = true
			names = append(names, n)
		}
	}
	res := make([]cstTest, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i] = cstProbe(ctx, p, key, n)
		}()
	}
	wg.Wait()
	for _, r := range res {
		if !r.OK {
			return r
		}
	}
	msg := "O modelo respondeu."
	if len(names) > 1 {
		msg = fmt.Sprintf("Os %d modelos responderam.", len(names))
	}
	return cstTest{OK: true, Code: "ok", Msg: msg, At: time.Now().Unix()}
}

func cstProbe(ctx context.Context, p cstProvider, key, model string) cstTest {
	t := cstTest{At: time.Now().Unix()}
	fail := func(code, msg string) cstTest {
		t.Code, t.Msg = code, msg
		return t
	}
	body := rtrAskBody(model)
	if to := (rtrTarget{P: p, Model: model, Key: key}); to.api() != "" {
		code, msg := cstProbeOpenAI(ctx, to, body)
		t.OK = code == "ok"
		return fail(code, msg)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return fail("rede", "Endereço inválido.")
	}
	cstHeaders(req.Header, key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("X-Claude-Code-Session-Id", cstUUID()) // o OpenCode Go exige uma sessão
	res, err := cstHTTP.Do(req)
	if err != nil {
		return fail("rede", cstNetErr(err))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	code, msg := cstClassify(res.StatusCode, b, model)
	if code == "ok" {
		t.OK = true
	} else if d := cstProviderSays(b, key); d != "" {
		msg += " O servidor disse: " + d
	}
	return fail(code, msg)
}

func cstNetErr(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "O servidor demorou demais para responder."
	}
	var de *net.DNSError
	if errors.As(err, &de) {
		return "Não achei esse endereço na internet. Confira se está escrito certo."
	}
	return "Não consegui conectar ao servidor do provedor."
}

var (
	cstNoCreditRe = regexp.MustCompile(`(?i)insufficient|out of credit|no credit|credit balance|not enough (?:credit|balance|funds)|payment required|top.?up|exceeded your current quota|billing`)
	cstNoModelRe  = regexp.MustCompile(`(?i)(?:model|modelo).{0,160}(?:not[ _]found|not exist|unknown|invalid|not supported|unsupported|not available|no provider|not allowed)|(?:unknown|invalid|unsupported|no such)[ _]model|not_found_error.{0,60}model|model_not_found`)
	cstMaskedRe   = regexp.MustCompile(`\S*\*{2,}\S*`)
)

// cstClassify: o que a resposta quer dizer, em português.
func cstClassify(status int, b []byte, model string) (code, msg string) {
	text := string(b)
	switch {
	case status == 200:
		var r struct {
			Type    string            `json:"type"`
			Content []json.RawMessage `json:"content"`
		}
		if json.Unmarshal(b, &r) == nil && (r.Type == "message" || r.Content != nil) {
			return "ok", ""
		}
		return "formato", "O endereço respondeu, mas não no formato do Claude (Anthropic Messages). Confira o endereço."
	case status >= 300 && status < 400:
		return "formato", "O endereço manda para outro lugar. Use o endereço final da API."
	case status == 402 || (status != 401 && status < 500 && cstNoCreditRe.MatchString(text)):
		return "sem_credito", "A conta desse provedor está sem crédito."
	case status == 401:
		return "recusada", "O provedor recusou a chave. Confira se ela é desse provedor e ainda vale."
	case (status == 400 || status == 403 || status == 404 || status == 422) && cstNoModelRe.MatchString(text):
		return "modelo", fmt.Sprintf("O provedor não tem o modelo %q para esta chave.", model)
	case status == 403:
		return "recusada", "A chave foi aceita, mas não tem permissão para isto (plano, limite ou modelo)."
	case status == 404 || status == 405:
		return "formato", "Esse endereço não tem a API no formato do Claude. Confira o endereço."
	case status == 429:
		return "limite", "O provedor está no limite de uso desta chave agora. Espere um pouco e teste de novo."
	case status >= 500:
		return "servidor", fmt.Sprintf("O provedor está com problema agora (erro %d). Tente de novo.", status)
	}
	return "formato", fmt.Sprintf("O provedor não aceitou o pedido no formato do Claude (erro %d).", status)
}

// cstProviderSays: a mensagem de erro do provedor, curta e sem a chave nem pedaços dela.
func cstProviderSays(b []byte, key string) string {
	var r struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  string          `json:"detail"`
	}
	if json.Unmarshal(b, &r) != nil {
		return ""
	}
	msg := firstStr(r.Message, r.Detail)
	var o struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(r.Error, &o) == nil && o.Message != "" {
		msg = o.Message
	} else {
		var s string
		if json.Unmarshal(r.Error, &s) == nil && s != "" {
			msg = s
		}
	}
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "(chave)")
	}
	return redactText(cstMaskedRe.ReplaceAllString(msg, "(chave)"))
}

// --- saldo -------------------------------------------------------------------------

type cstBalance struct {
	Text string `json:"text"`
	Note string `json:"note"` // por que não há saldo para mostrar
	At   int64  `json:"at"`
	// value: o mesmo saldo em número, para saber se subiu; nil = o provedor não informa um
	value *float64
}

var cstBalances = struct {
	sync.Mutex
	m map[string]cstBalance
}{m: map[string]cstBalance{}}

const cstBalanceTTL = 10 * time.Minute

// cstBalanceURLs: trocável nos testes.
var cstBalanceURLs = func(p cstProvider) []string {
	if c := cstCatalogOf(p); c != nil {
		return c.balance
	}
	return nil
}

func cstBalanceKey(p cstProvider) string { return p.ID + "#" + strconv.Itoa(p.KeyRev) }

// cstBalanceDue: já passou o prazo da última consulta.
func cstBalanceDue(p cstProvider) bool {
	cstBalances.Lock()
	defer cstBalances.Unlock()
	old, ok := cstBalances.m[cstBalanceKey(p)]
	return !ok || time.Since(time.Unix(old.At, 0)) >= cstBalanceTTL
}

func cstBalanceNow(p cstProvider) (cstBalance, bool) {
	cstBalances.Lock()
	defer cstBalances.Unlock()
	b, ok := cstBalances.m[cstBalanceKey(p)]
	return b, ok
}

// cstRefreshBalance consulta o saldo com a chave do cofre ou, no provedor que veio do perfil,
// com a chave que o comando dele devolve.
func cstRefreshBalance(ctx context.Context, p cstProvider, sides []cstSide) {
	if len(cstBalanceURLs(p)) == 0 || !cstBalanceDue(p) {
		return
	}
	key := cstKey(p.ID)
	for _, s := range sides {
		if key != "" {
			break
		}
		if p.Helpers[s.ID] != "" && s.usable() == nil {
			if k, err := s.fs.runHelper(ctx, p.Helpers[s.ID]); err == nil && cstKeyOK(k) == nil {
				key = k
			}
		}
	}
	if key == "" {
		if len(p.Helpers) > 0 {
			cstBalances.Lock()
			cstBalances.m[cstBalanceKey(p)] = cstBalance{Note: "não consegui ler a chave pelo comando do perfil", At: time.Now().Unix()}
			cstBalances.Unlock()
		}
		return
	}
	cstFetchBalance(ctx, p, key, true)
}

// cstFetchBalance lê o saldo, quando o provedor publica um. A falha vira uma nota no cartão.
func cstFetchBalance(ctx context.Context, p cstProvider, key string, force bool) {
	urls := cstBalanceURLs(p)
	if len(urls) == 0 || key == "" {
		return
	}
	id := cstBalanceKey(p)
	cstBalances.Lock()
	old, ok := cstBalances.m[id]
	cstBalances.Unlock()
	if ok && !force && time.Since(time.Unix(old.At, 0)) < cstBalanceTTL {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	text, note := "", ""
	var value *float64
	why := func(s string) {
		if note == "" { // o primeiro endereço é o principal
			note = s
		}
	}
	for _, u := range urls {
		method := http.MethodGet
		if v, post := strings.CutPrefix(u, "POST "); post {
			method, u = http.MethodPost, v
		}
		req, err := http.NewRequestWithContext(ctx, method, u, nil)
		if err != nil {
			continue
		}
		cstHeaders(req.Header, key)
		res, err := cstHTTP.Do(req)
		if err != nil {
			why("o provedor não respondeu")
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		_ = res.Body.Close()
		if res.StatusCode == 200 {
			if text = cstBalanceText(p.Catalog, b); text != "" {
				note, value = "", cstBalanceValue(p.Catalog, b)
				break
			}
			why("o provedor não informou um saldo para esta chave")
		} else {
			why(fmt.Sprintf("o provedor recusou a consulta (HTTP %d)", res.StatusCode))
		}
	}
	cstBalances.Lock()
	cstBalances.m[id] = cstBalance{Text: text, Note: note, At: time.Now().Unix(), value: value}
	cstBalances.Unlock()
}

func cstMoney(v float64, cur string) string {
	s := strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1)
	switch cur {
	case "", "USD":
		return "US$ " + s
	case "CNY":
		return "¥ " + s
	}
	return s + " " + cur
}

// cstPlanText: o que resta do plano mensal da Silk, que é gasto antes dos créditos.
func cstPlanText(v any, cur string) string {
	p, _ := v.(map[string]any)
	left, ok := p["remaining"].(float64)
	if !ok {
		return ""
	}
	out := " e plano com " + cstMoney(left, cur)
	if s, _ := p["resets_at"].(string); s != "" {
		if at, err := time.Parse(time.RFC3339, s); err == nil {
			out += " até " + at.Local().Format("02/01")
		}
	}
	return out
}

// cstBalanceValue: quanto a conta ainda pode gastar, só para comparar com a leitura anterior. O
// OpenCode Go informa a parte usada de cada período, que não serve para isso.
func cstBalanceValue(catalog string, b []byte) *float64 {
	var r struct {
		Infos []struct {
			Total string `json:"total_balance"`
		} `json:"balance_infos"`
		Wallet struct {
			Nano string `json:"spendableNanocredits"`
		} `json:"wallet"`
		Plan struct {
			Left float64 `json:"remaining"`
		} `json:"plan"`
	}
	if catalog == "opencode-go" || json.Unmarshal(b, &r) != nil {
		return nil
	}
	total, ok := 0.0, false
	add := func(s string, by float64) {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			total, ok = total+v/by, true
		}
	}
	switch catalog {
	case "deepseek":
		for _, i := range r.Infos {
			add(i.Total, 1)
		}
	case "compute-cheap":
		add(r.Wallet.Nano, 1e9)
	default:
		var o map[string]any
		_ = json.Unmarshal(b, &o)
		if d, is := o["data"].(map[string]any); is {
			o = d
		}
		for _, k := range []string{"limit_remaining", "balanceUsd", "balance_usd", "usd_balance", "available_balance_usd", "available_balance", "balance"} {
			if v, has := o[k]; has && v != nil {
				if add(fmt.Sprint(v), 1); ok {
					break
				}
			}
		}
		if ok {
			total += r.Plan.Left
		}
	}
	if !ok {
		return nil
	}
	return &total
}

// cstBalanceText: o saldo para mostrar; "" quando o formato não é um conhecido.
func cstBalanceText(catalog string, b []byte) string {
	switch catalog {
	case "opencode-go":
		wins, ok := parseOpencodeUsage(b, time.Now().Unix())
		if !ok {
			return ""
		}
		var parts []string
		for _, w := range wins {
			parts = append(parts, fmt.Sprintf("%s %.0f%%", strings.ToLower(w.Label), w.UsedPct))
		}
		return "usado: " + strings.Join(parts, ", ")
	case "deepseek":
		var r struct {
			Infos []struct {
				Currency string `json:"currency"`
				Total    string `json:"total_balance"`
			} `json:"balance_infos"`
		}
		_ = json.Unmarshal(b, &r)
		var parts []string
		for _, i := range r.Infos {
			if v, err := strconv.ParseFloat(i.Total, 64); err == nil {
				parts = append(parts, cstMoney(v, i.Currency))
			}
		}
		if len(parts) == 0 {
			return ""
		}
		return "saldo " + strings.Join(parts, " e ")
	case "compute-cheap":
		var r struct {
			Wallet struct {
				Nano string `json:"spendableNanocredits"` // 1.000.000.000 = US$ 1
			} `json:"wallet"`
		}
		_ = json.Unmarshal(b, &r)
		v, err := strconv.ParseFloat(r.Wallet.Nano, 64)
		if err != nil {
			return ""
		}
		return "saldo " + cstMoney(v/1e9, "USD")
	case "openrouter":
		var r struct {
			Data struct {
				Remaining *float64 `json:"limit_remaining"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &r) != nil || r.Data.Remaining == nil {
			return "" // chave sem limite próprio: o saldo da conta não vem por aqui
		}
		return "limite da chave: restam " + cstMoney(*r.Data.Remaining, "USD")
	}
	// {balanceUsd}, {data:{available_balance}}, {balance_usd}... só campos com nome de saldo
	var o map[string]any
	if json.Unmarshal(b, &o) != nil {
		return ""
	}
	if d, ok := o["data"].(map[string]any); ok {
		o = d
	}
	cur, _ := o["currency"].(string)
	for _, k := range []string{"balanceUsd", "balance_usd", "usd_balance", "available_balance_usd", "available_balance", "balance"} {
		var v float64
		switch x := o[k].(type) {
		case float64:
			v = x
		case string:
			f, err := strconv.ParseFloat(x, 64)
			if err != nil {
				continue
			}
			v = f
		default:
			continue
		}
		return "saldo " + cstMoney(v, strings.ToUpper(cur)) + cstPlanText(o["plan"], strings.ToUpper(cur))
	}
	return ""
}
