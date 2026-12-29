package main

// claude_router_proxy.go — o servidor do Beth Studio Router. Só o formato do Claude:
//
//	POST /v1/messages, /v1/messages/count_tokens   repassa ao provedor escolhido
//	GET  /v1/models, /v1/models/<id>               os modelos lógicos
//	GET  /beth/status, POST /beth/encerrar         para o Studio e para a versão nova
//
// Todo pedido precisa do token do Router. Cabeçalhos e corpo passam como lista aberta, como pede
// https://code.claude.com/docs/en/llm-gateway-protocol: mudam o endereço, a chave, o nome do
// modelo e o ajuste do servidor. A resposta é entregue pedaço a pedaço, e o erro do provedor vai
// com o status e o texto dele, porque o Claude Code se recupera lendo esse texto.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"strings"
	"sync/atomic"
	"time"
)

const (
	rtrMaxBody = 128 << 20
	rtrMaxErr  = 1 << 20
)

type rtrInfo struct {
	App    string `json:"app"` // "beth-studio-router"
	PID    int    `json:"pid"`
	Build  string `json:"build"`
	Exe    string `json:"exe"` // rtrExeMark: muda quando o programa é trocado
	Since  int64  `json:"since"`
	Active int64  `json:"active"`
	WSL    string `json:"wsl,omitempty"` // o endereço na placa do WSL
	WSLErr string `json:"wsl_err,omitempty"`
}

const rtrApp = "beth-studio-router"

type rtrProxy struct {
	snap   func() *rtrSnap
	client *http.Client
	record func(rtrRow)
	info   func() rtrInfo
	quit   func() // encerra depois dos pedidos em andamento
	active atomic.Int64
}

func rtrClient() *http.Client {
	return &http.Client{
		// sem prazo total: uma resposta pode levar muitos minutos, e o Claude cuida do dele
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 20 * time.Second,
			ForceAttemptHTTP2:   true,
			DisableCompression:  true,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// rtrFail: um erro do próprio Router, no formato do Claude.
func rtrFail(w http.ResponseWriter, status int, typ, msg string, retry bool) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Should-Retry", fmt.Sprint(retry))
	w.WriteHeader(status)
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": rtrName + ": " + msg}})
	_, _ = w.Write(b)
}

func rtrTokenOK(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	ok := subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Api-Key")), []byte(token)) == 1
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		ok = subtle.ConstantTimeCompare([]byte(auth[7:]), []byte(token)) == 1 || ok
	}
	return ok
}

func rtrLoopback(r *http.Request) bool {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(h)
	return err == nil && ip != nil && ip.IsLoopback()
}

func (p *rtrProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s := p.snap()
	if !rtrTokenOK(r, s.token) {
		rtrFail(w, http.StatusUnauthorized, "authentication_error", "token recusado. Abra Configurações > Claude Studio no Beth Studio e clique em Aplicar.", false)
		return
	}
	path := strings.TrimRight(r.URL.Path, "/")
	switch {
	case path == "/beth/status" && r.Method == http.MethodGet:
		i := p.info()
		i.Active = p.active.Load()
		writeJSON(w, http.StatusOK, i)
	case path == "/beth/encerrar" && r.Method == http.MethodPost && rtrLoopback(r):
		w.WriteHeader(http.StatusNoContent)
		p.quit()
	case (path == "/v1/messages" || path == "/v1/messages/count_tokens") && r.Method == http.MethodPost:
		p.active.Add(1)
		defer p.active.Add(-1)
		p.forward(w, r, s, path)
	case (path == "/v1/models" || strings.HasPrefix(path, "/v1/models/")) && r.Method == http.MethodGet:
		rtrServeModels(w, s, strings.TrimPrefix(strings.TrimPrefix(path, "/v1/models"), "/"))
	case r.Method == http.MethodHead: // o Claude aquece a conexão ao abrir
		w.WriteHeader(http.StatusOK)
	default:
		rtrFail(w, http.StatusNotFound, "not_found_error", "este endereço não existe aqui.", false)
	}
}

func rtrServeModels(w http.ResponseWriter, s *rtrSnap, id string) {
	type row struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Name    string `json:"display_name"`
		Desc    string `json:"description"`
		Created string `json:"created_at"`
	}
	mk := func(m rtrModel) row {
		return row{"model", m.ID, m.Name, rtrServedBy(m, s.provs), "1970-01-01T00:00:00Z"}
	}
	if id != "" {
		if m := s.cfg.model(rtrBare(id)); m != nil {
			writeJSON(w, http.StatusOK, mk(*m))
			return
		}
		rtrFail(w, http.StatusNotFound, "not_found_error", "o modelo "+id+" não existe.", false)
		return
	}
	data := []row{}
	for _, m := range s.cfg.visible() {
		data = append(data, mk(m))
	}
	out := map[string]any{"data": data, "has_more": false, "first_id": nil, "last_id": nil}
	if n := len(data); n > 0 {
		out["first_id"], out["last_id"] = data[0].ID, data[n-1].ID
	}
	writeJSON(w, http.StatusOK, out)
}

// rtrDropReq: o que não segue para o provedor: a credencial do Router, o que é da conexão, e as
// dicas que o Claude só manda porque o perfil do Router as pede (elas trazem nomes de ferramentas).
var rtrDropReq = map[string]bool{
	"Authorization": true, "X-Api-Key": true, "Proxy-Authorization": true, "Cookie": true, "Host": true,
	"Connection": true, "Proxy-Connection": true, "Keep-Alive": true, "Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	"Content-Length": true, "Accept-Encoding": true, "Expect": true,
	"X-Claude-Code-Request-Class": true, "X-Claude-Code-Agent-Type": true, "X-Claude-Code-Compaction": true,
	"X-Claude-Code-Context-Compacted": true, "X-Claude-Code-Prev-Tool-Durations": true, "X-Claude-Code-Prompt-Id": true,
}

var rtrDropRes = map[string]bool{
	"Connection": true, "Proxy-Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true, "Trailer": true,
	"Transfer-Encoding": true, "Upgrade": true, "Set-Cookie": true,
}

func rtrCopyHeaders(to, from http.Header, drop map[string]bool) {
	named := map[string]bool{}
	for _, v := range from.Values("Connection") {
		for _, n := range strings.Split(v, ",") {
			named[textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(n))] = true
		}
	}
	for k, vs := range from {
		if !drop[k] && !named[k] {
			to[k] = append([]string(nil), vs...)
		}
	}
}

// rtrRequest monta o pedido para um provedor: aqui ficam os ajustes de cada servidor.
func rtrRequest(ctx context.Context, r *http.Request, path string, t rtrTarget, body []byte) (*http.Request, error) {
	u := t.P.BaseURL + path
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	noSearch := cstNoToolSearch(t.P)
	if noSearch {
		body = rtrNoToolSearch(body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("endereço inválido")
	}
	rtrCopyHeaders(req.Header, r.Header, rtrDropReq)
	req.Header.Set("Accept-Encoding", "identity") // comprimida, a resposta chegaria em blocos e sem as medidas
	if noSearch && req.Header.Get("Anthropic-Beta") != "" {
		if v := rtrDropBetas(strings.Join(req.Header.Values("Anthropic-Beta"), ",")); v != "" {
			req.Header.Set("Anthropic-Beta", v)
		} else {
			req.Header.Del("Anthropic-Beta")
		}
	}
	if h := cstHeadersFor("", t.P); h != "" {
		n, v, _ := strings.Cut(h, ":")
		req.Header.Set(strings.TrimSpace(n), strings.TrimSpace(v))
	}
	// o Claude Code manda o valor do apiKeyHelper nos dois, como no modo direto
	req.Header.Set("Authorization", "Bearer "+t.Key)
	req.Header.Set("X-Api-Key", t.Key)
	return req, nil
}

func (p *rtrProxy) forward(w http.ResponseWriter, r *http.Request, s *rtrSnap, path string) {
	t0 := time.Now()
	row := rtrRow{At: t0.UnixMilli(), Kind: "messages", Session: rtrIDText(r.Header.Get("X-Claude-Code-Session-Id")),
		Agent: rtrIDText(r.Header.Get("X-Claude-Code-Agent-Id")), Class: rtrIDText(r.Header.Get("X-Claude-Code-Request-Class"))}
	if strings.HasSuffix(path, "/count_tokens") {
		row.Kind = "count"
	}
	defer func() {
		row.Total = time.Since(t0).Milliseconds()
		p.record(row)
	}()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, rtrMaxBody))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			row.Why = "formato"
			rtrFail(w, http.StatusRequestEntityTooLarge, "request_too_large", "o pedido passa do tamanho aceito.", false)
			return
		}
		row.Why = rtrWhyCancel
		return
	}
	asked, from, to, err := rtrScan(body)
	if err != nil {
		row.Why = "formato"
		rtrFail(w, http.StatusBadRequest, "invalid_request_error", err.Error()+".", false)
		return
	}
	row.Asked = "?"
	if cstModelRe.MatchString(asked) {
		row.Asked = asked
	}
	targets, logical, known := s.candidates(asked)
	row.Logical = logical
	if len(targets) == 0 {
		row.Why = rtrWhyNobody
		if known {
			row.Status = http.StatusBadRequest // com 401 e 403 o Claude relê a chave e repete 10 vezes
			rtrFail(w, row.Status, "invalid_request_error", "nenhum provedor ligado e com chave atende o modelo "+row.Asked+". Veja Configurações > Claude Studio.", false)
		} else {
			row.Status = http.StatusNotFound
			rtrFail(w, row.Status, "not_found_error", "nenhum provedor cadastrado tem o modelo "+row.Asked+". Escolha outro com /model.", false)
		}
		return
	}
	// etapa 1: só o primeiro da lista. A troca automática (etapa 2) percorre targets aqui,
	// antes de o primeiro byte ir para o Claude.
	t := targets[0]
	row.Provider, row.Used = t.P.ID, t.Model
	req, err := rtrRequest(r.Context(), r, path, t, rtrSetModel(body, asked, from, to, t.Model))
	if err != nil {
		row.Why = rtrWhyNet
		rtrFail(w, http.StatusBadGateway, "api_error", t.P.Name+": "+err.Error()+".", false)
		return
	}
	sent := time.Now()
	res, err := p.client.Do(req)
	if err != nil {
		if r.Context().Err() != nil {
			row.Why = rtrWhyCancel
			return
		}
		row.Why, row.Status = rtrWhyNet, http.StatusBadGateway
		// só o motivo em português: o erro do Go traz o endereço inteiro
		rtrFail(w, http.StatusBadGateway, "api_error", t.P.Name+": "+cstNetErr(err), true)
		return
	}
	defer res.Body.Close()
	row.Status = res.StatusCode
	p.relay(w, r, res, t, sent, &row)
}

// relay entrega a resposta do provedor ao Claude e mede.
func (p *rtrProxy) relay(w http.ResponseWriter, r *http.Request, res *http.Response, t rtrTarget, sent time.Time, row *rtrRow) {
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		// seguir levaria a chave, e devolver faria o Claude levar o token do Router
		row.Why = "formato"
		rtrFail(w, http.StatusBadGateway, "api_error", t.P.Name+" manda para outro endereço. Confira o endereço no cadastro.", false)
		return
	}
	rtrCopyHeaders(w.Header(), res.Header, rtrDropRes)
	if res.StatusCode >= 400 {
		b, err := io.ReadAll(io.LimitReader(res.Body, rtrMaxErr))
		if err != nil && r.Context().Err() != nil {
			row.Why = rtrWhyCancel
			return
		}
		row.Why, _ = cstClassify(res.StatusCode, b, "")
		// alguns provedores repetem a chave recusada no erro
		for k, vs := range w.Header() {
			for i := range vs {
				w.Header()[k][i] = strings.ReplaceAll(vs[i], t.Key, "(chave)")
			}
		}
		if bytes.Contains(b, []byte(t.Key)) {
			b = bytes.ReplaceAll(b, []byte(t.Key), []byte("(chave)"))
		}
		w.Header().Del("Content-Length")
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(b)
		return
	}
	m := &rtrMeter{stream: strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")}
	row.Stream = m.stream
	w.WriteHeader(res.StatusCode)
	flush := func() {}
	if f, ok := w.(http.Flusher); ok {
		flush = f.Flush
	}
	flush()
	buf := make([]byte, 32<<10)
	var err error
	for {
		var n int
		n, err = res.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				row.Why = rtrWhyCancel
				break
			}
			flush()
			m.feed(buf[:n], time.Now())
		}
		if err != nil {
			break
		}
	}
	if err == io.EOF {
		m.end()
	}
	row.In, row.Out, row.CacheR, row.CacheW = m.in, m.out, m.read, m.write
	if !m.first.IsZero() {
		row.First = max(1, m.first.Sub(sent).Milliseconds())
		row.Gen = m.last.Sub(m.first).Milliseconds()
	}
	switch {
	case row.Why != "":
	case r.Context().Err() != nil && !m.done:
		row.Why = rtrWhyCancel
	case m.errBody != nil:
		row.Why = rtrStreamWhy(m.errBody)
	case !m.done:
		row.Why = rtrWhyCut
	}
	if err != io.EOF && row.Why == rtrWhyCut {
		panic(http.ErrAbortHandler) // o Claude precisa ver que a conexão caiu, e não um fim normal
	}
}

// rtrStreamWhy: o motivo de um erro que veio no meio do SSE, já com status 200.
func rtrStreamWhy(b []byte) string {
	var e struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	status := map[string]int{"rate_limit_error": 429, "authentication_error": 401, "permission_error": 403, "billing_error": 402,
		"not_found_error": 404, "invalid_request_error": 400, "request_too_large": 413}[e.Error.Type]
	if status == 0 {
		status = 500
	}
	if cstNoCreditRe.Match(b) {
		status = 402
	}
	why, _ := cstClassify(status, b, "")
	return why
}
