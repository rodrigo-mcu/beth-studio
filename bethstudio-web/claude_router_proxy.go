package main

// claude_router_proxy.go — o servidor do Beth Studio Router. Para o Claude, só o formato dele (um
// provedor da API da OpenAI é traduzido em claude_router_openai.go):
//
//	POST /v1/messages, /v1/messages/count_tokens   repassa ao provedor escolhido
//	GET  /v1/models, /v1/models/<id>               os modelos lógicos
//	GET  /beth/status, POST /beth/encerrar         para o Studio e para a versão nova
//	POST /beth/memoria                             o Studio tira um provedor do descanso etc.
//
// Todo pedido precisa do token do Router. Cabeçalhos e corpo passam como lista aberta, como pede
// https://code.claude.com/docs/en/llm-gateway-protocol: mudam o endereço, a chave, o nome do
// modelo e o ajuste do servidor. A resposta é entregue pedaço a pedaço, e o erro do provedor vai
// com o status e o texto dele, porque o Claude Code se recupera lendo esse texto.
//
// Quando um provedor não atende e nada foi entregue ainda, o pedido vai para o próximo da lista da
// pessoa (claude_router_auto.go). Depois do primeiro byte não há troca.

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

	"bethstudio-web/internal/openaibridge"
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
	// Flights: cada pedido em andamento e quem o atende (claude_router_live.go); nil = versão anterior
	Flights []rtrFlight `json:"flights"`
	WSL     string      `json:"wsl,omitempty"` // o endereço na placa do WSL
	WSLErr  string      `json:"wsl_err,omitempty"`
}

const rtrApp = "beth-studio-router"

type rtrProxy struct {
	snap    func() *rtrSnap
	mem     *rtrMem
	client  *http.Client
	record  func(rtrRow)
	logf    func(string, ...any) // router.log
	info    func() rtrInfo
	side    func(*http.Request) string // de que lado o pedido veio; nil = não sabe
	quit    func()                     // encerra depois dos pedidos em andamento
	active  atomic.Int64
	flights rtrFlights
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
		i.Active, i.Flights = p.active.Load(), p.flights.list()
		writeJSON(w, http.StatusOK, i)
	case path == "/beth/encerrar" && r.Method == http.MethodPost && rtrLoopback(r):
		w.WriteHeader(http.StatusNoContent)
		p.quit()
	case path == "/beth/memoria" && r.Method == http.MethodPost && rtrLoopback(r):
		var o rtrOrder
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&o) != nil || !p.mem.order(o) {
			rtrFail(w, http.StatusBadRequest, "invalid_request_error", "pedido inválido.", false)
			return
		}
		w.WriteHeader(http.StatusNoContent)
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
	base := rtrRow{At: t0.UnixMilli(), Kind: "messages", Session: rtrIDText(r.Header.Get("X-Claude-Code-Session-Id")),
		Agent: rtrIDText(r.Header.Get("X-Claude-Code-Agent-Id")), Class: rtrIDText(r.Header.Get("X-Claude-Code-Request-Class"))}
	if strings.HasSuffix(path, "/count_tokens") {
		base.Kind = "count"
	}
	if p.side != nil {
		base.Side = p.side(r)
	}
	note := func(row rtrRow, since time.Time) {
		row.Total = time.Since(since).Milliseconds()
		p.record(row)
	}
	refuse := func(why string, status int, typ, msg string) {
		base.Why = why
		if status != 0 {
			rtrFail(w, status, typ, msg, false)
		}
		note(base, t0)
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, rtrMaxBody))
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			refuse("formato", http.StatusRequestEntityTooLarge, "request_too_large", "o pedido passa do tamanho aceito.")
			return
		}
		refuse(rtrWhyCancel, 0, "", "")
		return
	}
	asked, from, to, msgs, err := rtrScan(body)
	if err != nil {
		refuse("formato", http.StatusBadRequest, "invalid_request_error", err.Error()+".")
		return
	}
	base.Asked = "?"
	if cstModelRe.MatchString(asked) {
		base.Asked = asked
	}
	// os subagentes levam o id da conversa que os abriu e ficam no provedor dela
	session := base.Session
	chosen := time.Now() // antes da escolha: um descanso que comece depois dela é da mesma falta
	k := p.mem.pick(s, asked, session, nil)
	base.Logical = k.Logical
	if k.T == nil {
		if k.Known {
			base.Status = http.StatusBadRequest // com 401 e 403 o Claude relê a chave e repete 10 vezes
			refuse(rtrWhyNobody, base.Status, "invalid_request_error", "nenhum provedor ligado e com chave atende o modelo "+base.Asked+". Veja Configurações > Claude Studio.")
		} else {
			base.Status = http.StatusNotFound
			refuse(rtrWhyNobody, base.Status, "not_found_error", "nenhum provedor cadastrado tem o modelo "+base.Asked+". Escolha outro com /model.")
		}
		return
	}
	// o agente que repete a mesma chamada (claude_router_loop.go): avisa e, depois, não manda
	if mode := s.cfg.loop(); mode != rtrLoopOff && base.Kind == "messages" && rtrLoopClass(base.Class) {
		l := rtrLoopOf(msgs)
		pause := mode == rtrLoopPause && l.N >= rtrLoopStop
		sub := base.Agent != "" || base.Class == "subagent" || base.Class == "workflow"
		if kind := p.mem.looped(session+"|"+base.Agent, l, pause); kind != "" {
			p.mem.event(rtrEvent{Kind: kind, Logical: firstStr(k.Logical, base.Asked), Session: session, Sub: sub, Tool: l.Tool, N: l.N})
		}
		if pause {
			base.Status, base.Repeat = http.StatusBadRequest, l.N // com 400 o Claude mostra o motivo e não repete
			refuse(rtrWhyLoop, base.Status, "invalid_request_error", l.text(sub))
			return
		}
	}
	// só um modelo da lista da pessoa troca de provedor; a contagem de tokens não decide nada
	auto := k.Logical != "" && base.Kind == "messages"
	stream := rtrWantsStream(body)
	gate := p.newGate(r, s, &base)
	tried, repeated := map[string]bool{}, map[string]bool{}
	var fails []rtrFailed // os acontecimentos novos deste pedido, para um aviso só
	tell := func(kind string, t *rtrTarget) {
		if len(fails) == 0 {
			return
		}
		e := rtrEvent{Kind: kind, Logical: k.Logical, Failed: fails}
		if t != nil {
			if e.To = t.P.ID; t.Logical != k.Logical {
				e.Other = t.Logical
			}
		}
		fails = nil
		p.mem.event(e)
	}
	// o que vai acontecer no próximo pedido, quando este não chega a uma resposta
	tellNext := func() {
		if len(fails) == 0 {
			return
		}
		switch n := p.mem.pick(s, asked, session, nil); {
		case n.Ask:
			tell("pergunta", nil)
		case n.T != nil && !n.Last:
			tell("troca", n.T)
		default:
			lasting := false
			for _, f := range fails {
				lasting = lasting || rtrLasting(f.Why)
			}
			if lasting { // o passageiro sem outro provedor o próprio Claude mostra e repete
				tell("parou", nil)
			}
		}
	}
	prev, prevWhy := k.From, k.Why
	flight := p.flights.begin()
	defer p.flights.end(flight)
	for n := 1; ; n++ {
		t := *k.T
		key := t.key()
		row := base
		if n > 1 {
			row.Try = n
		}
		row.Provider, row.Used = t.P.ID, t.Model
		if t.Logical != k.Logical {
			row.Other = t.Logical
		}
		if prev != "" && (prev != t.P.ID || row.Other != "") {
			row.Switched, row.From, row.FromWhy = true, prev, prevWhy
		}
		prev, prevWhy = "", ""
		began := time.Now()
		row.At = began.UnixMilli()
		if row.Kind == "messages" { // a contagem de tokens não é uma resposta
			p.flights.to(flight, base.At, &row)
		}

		more := false // há para onde ir se este falhar
		if auto {
			tried[key] = true
			next := p.mem.pick(s, asked, session, tried)
			more = next.T != nil
			delete(tried, key)
		}
		out := rtrSetModel(body, asked, from, to, t.Model)
		if t.api() == "" { // a Anthropic recusaria o raciocínio que veio da OpenAI
			out = openaibridge.StripReasoning(out)
		} else if base.Kind == "count" {
			p.countTokens(w, r, t, out, &row)
			note(row, began)
			return
		}
		var ans *rtrAns
		var bad *rtrBad
		if base.Kind == "messages" && t.api() == "" && cstFixedThinking(t.P) { // cada tentativa com o ajuste do seu provedor
			ans, bad, row.Think = p.sendThinking(r, path, t, out, t.P.ID+"|"+session+"|"+base.Agent, auto, more && stream, gate.at(t, &row))
		} else if bad = gate.at(t, &row).stop(out, t.api(), true); bad == nil {
			ans, bad = p.send(r, path, t, out, auto, more && stream)
			gate.learn(bad)
		}
		if ans != nil {
			row.Status = ans.res.StatusCode
			if auto {
				p.mem.served(s, t, session, k.Logical, began)
				tell("troca", &t)
			}
			broke := p.relay(w, r, ans, t, &row)
			gate.measure()
			if broke != nil && auto && broke.Out && !(rtrBrief(broke.Why) && k.Auto.Limit == rtrRepeat) {
				// quebrou no meio: o erro já foi ao Claude, e o próximo pedido vai a outro
				if f, first := p.mem.failed(s, t, *broke, chosen); first {
					fails = append(fails, f)
				}
				tellNext()
			}
			note(row, began)
			if row.Why == rtrWhyCut && !ans.ended {
				panic(http.ErrAbortHandler) // o Claude precisa ver que a conexão caiu, e não um fim normal
			}
			return
		}
		row.Status, row.Why = bad.status, bad.v.Why
		note(row, began)
		if bad.gone {
			tellNext()
			return
		}
		brief := rtrBrief(bad.v.Why)
		if !auto || !bad.v.Out || brief && k.Auto.Limit == rtrRepeat {
			tellNext()
			bad.write(w)
			return
		}
		// um tropeço rápido não justifica perder o cache da conversa: repete uma vez no mesmo
		if wait := rtrPause(bad.v, time.Since(began)); brief && more && !repeated[key] && wait > 0 {
			repeated[key] = true
			if !rtrSleep(r.Context(), wait) {
				tellNext()
				return
			}
			continue
		}
		f, first := p.mem.failed(s, t, bad.v, chosen)
		if first {
			fails = append(fails, f)
		}
		tried[key] = true
		again := time.Now()
		next := p.mem.pick(s, asked, session, tried)
		if next.T != nil && n < rtrMaxTries && time.Since(t0) < rtrMaxTime && r.Context().Err() == nil {
			prev, prevWhy = t.P.ID, bad.v.Why
			next.Logical = k.Logical
			k, chosen = next, again
			continue
		}
		tellNext()
		if r.Context().Err() != nil {
			return
		}
		if rtrLasting(bad.v.Why) || next.Ask {
			rtrFail(w, http.StatusBadRequest, "invalid_request_error", s.stopText(next, k.Logical, f, time.Now()), false)
			return
		}
		bad.write(w)
		return
	}
}

const (
	rtrMaxTries = 6               // tentativas de um pedido, contando as repetidas
	rtrMaxTime  = 3 * time.Minute // depois disto não começa outra
	rtrPeekWait = 2 * time.Second // quanto o primeiro evento é esperado antes de entregar os cabeçalhos
)

// rtrHeadWait: sem nenhum sinal do provedor neste tempo, vai para o próximo, se houver. Só na
// resposta aos pedaços: a outra só começa quando está pronta. Trocável nos testes.
var rtrHeadWait = 2 * time.Minute

// rtrPause: quanto esperar para repetir no mesmo provedor; 0 = não vale a pena.
func rtrPause(v rtrVerdict, took time.Duration) time.Duration {
	if took > 5*time.Second {
		return 0
	}
	if v.Until.IsZero() {
		return time.Second
	}
	if d := time.Until(v.Until); d <= 5*time.Second {
		return max(d, 10*time.Millisecond)
	}
	return 0
}

func rtrSleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

var rtrWhyText = map[string]string{"sem_credito": "está sem crédito ou sem cota", "recusada": "recusou a chave", "limite": "está no limite de uso",
	"servidor": "está com problema", rtrWhyNet: "não respondeu", "modelo": "não tem mais este modelo"}

func rtrUntilText(ms int64, now time.Time) string {
	t := time.UnixMilli(ms)
	if t.Sub(now) < 20*time.Hour {
		return "às " + t.Format("15:04")
	}
	return "em " + t.Format("02/01") + " às " + t.Format("15:04")
}

// stopText: o que a pessoa lê no Claude quando ninguém atendeu por falta de crédito ou de chave.
func (s *rtrSnap) stopText(k rtrPick, logical string, f rtrFailed, now time.Time) string {
	prov, why := f.Provider, f.Why
	if k.From != "" && k.Why != "" {
		prov, why = k.From, k.Why
	}
	name, model := prov, logical
	if p := s.provider(prov); p != nil {
		name = p.Name
	}
	if m := s.cfg.model(logical); m != nil {
		model = m.Name
	}
	const where = "Configurações > IA e voz > Claude Studio"
	msg := name + " " + firstStr(rtrWhyText[why], "não atendeu")
	if f.Provider == prov && f.Until > now.UnixMilli() && why == "sem_credito" {
		msg += " (nova tentativa " + rtrUntilText(f.Until, now) + ")"
	}
	switch {
	case k.Ask:
		return msg + ". Escolha no Beth Studio quem continua com " + model + " (" + where + ") e envie a mensagem de novo."
	case k.Stop:
		return msg + ". Você pediu para parar neste caso. Para continuar, ponha crédito ou troque o provedor de " + model + " em " + where + "."
	}
	return msg + ", e nenhum outro provedor pode atender " + model + " agora. Ponha crédito, ou inclua outro provedor em " + where + "."
}

// rtrBad: uma tentativa que falhou antes de qualquer byte ir para o Claude.
type rtrBad struct {
	v      rtrVerdict
	status int
	head   http.Header
	body   []byte
	gone   bool   // o Claude desistiu
	own    string // não houve resposta do provedor: o texto é nosso
	retry  bool
}

// write entrega o erro do provedor como veio: o Claude Code se recupera lendo o texto dele.
func (b *rtrBad) write(w http.ResponseWriter) {
	if b.own != "" {
		rtrFail(w, b.status, "api_error", b.own, b.retry)
		return
	}
	for k, v := range b.head {
		w.Header()[k] = v
	}
	w.WriteHeader(b.status)
	_, _ = w.Write(b.body)
}

// rtrAns: um provedor que começou a responder.
type rtrAns struct {
	res    *http.Response
	sent   time.Time
	head   []byte // o que já foi lido para ver o primeiro evento
	chunks <-chan []byte
	err    *error // por que chunks fechou; ler só depois disso
	ended  bool   // a resposta chegou ao fim normal
	close  func()
	// bad: o erro que a API da OpenAI mandou no meio; ler só depois do evento error (rtrTranslate)
	bad **openaibridge.Error
}

// rtrPump lê o corpo em outra goroutine, para o primeiro evento poder ser esperado com prazo. Os
// dois blocos se alternam: quem recebe um termina com ele antes de pedir o próximo.
func rtrPump(body io.Reader, done <-chan struct{}) (<-chan []byte, *error) {
	ch, last := make(chan []byte), new(error)
	go func() {
		defer close(ch)
		var bufs [2][32 << 10]byte
		for i := 0; ; i ^= 1 {
			n, err := body.Read(bufs[i][:])
			if n > 0 {
				select {
				case ch <- bufs[i][:n]:
				case <-done:
					*last = io.ErrUnexpectedEOF
					return
				}
			}
			if err != nil {
				*last = err
				return
			}
		}
	}()
	return ch, last
}

// rtrFirstEvent: o primeiro evento de um SSE. ok = já dá para decidir; e = ele é um erro.
func rtrFirstEvent(b []byte) (e []byte, ok bool) {
	for {
		l, rest, full := bytes.Cut(b, []byte("\n"))
		if !full {
			return nil, len(b) > 64<<10
		}
		if d, is := bytes.CutPrefix(bytes.TrimRight(l, "\r"), []byte("data:")); is {
			var t struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(d, &t) == nil && t.Type == "error" {
				return bytes.TrimSpace(d), true
			}
			return nil, true
		}
		b = rest
	}
}

// send faz uma tentativa. Volta com a resposta que começou, ou com a falha.
func (p *rtrProxy) send(r *http.Request, path string, t rtrTarget, body []byte, peek, limited bool) (*rtrAns, *rtrBad) {
	ctx, cancel := context.WithCancel(r.Context())
	var conv *openaibridge.Request // nil = o provedor fala o formato do Claude
	var req *http.Request
	var err error
	if t.api() == "" {
		req, err = rtrRequest(ctx, r, path, t, body)
	} else {
		var bad *openaibridge.Error
		if conv, bad = openaibridge.Convert(body, t.bridge()); bad != nil {
			cancel()
			return nil, rtrBridgeBad(bad, t)
		}
		req, err = rtrOpenAIRequest(ctx, t, conv)
	}
	if err != nil {
		cancel()
		return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyNet}, status: http.StatusBadGateway, own: t.P.Name + ": " + err.Error() + "."}
	}
	var late atomic.Bool
	var timer *time.Timer
	if limited {
		timer = time.AfterFunc(rtrHeadWait, func() { late.Store(true); cancel() })
		defer timer.Stop()
	}
	sent := time.Now()
	res, err := p.client.Do(req)
	if err != nil {
		cancel()
		if r.Context().Err() != nil {
			return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyCancel}, gone: true}
		}
		// só o motivo em português: o erro do Go traz o endereço inteiro
		msg := cstNetErr(err)
		if late.Load() {
			msg = "O servidor demorou demais para responder."
		}
		return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyNet, Out: true, Account: true}, status: http.StatusBadGateway, own: t.P.Name + ": " + msg, retry: true}
	}
	if conv != nil && timer != nil { // abaixo, a espera pelo primeiro evento pode ser longa
		timer.Stop()
	}
	done := make(chan struct{})
	quit := func() { close(done); cancel(); _ = res.Body.Close() }
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		quit()
		// seguir levaria a chave, e devolver faria o Claude levar o token do Router
		return nil, &rtrBad{v: rtrVerdict{Why: "formato"}, status: http.StatusBadGateway, own: t.P.Name + " manda para outro endereço. Confira o endereço no cadastro."}
	}
	failed := func(status int, b []byte) *rtrBad {
		h := http.Header{}
		rtrCopyHeaders(h, res.Header, rtrDropRes)
		// alguns provedores repetem a chave recusada no erro
		for k, vs := range h {
			for i := range vs {
				h[k][i] = strings.ReplaceAll(vs[i], t.Key, "(chave)")
			}
		}
		b = bytes.ReplaceAll(b, []byte(t.Key), []byte("(chave)"))
		h.Del("Content-Length")
		return &rtrBad{status: status, head: h, body: b, v: rtrJudge(status, res.Header, b, t.Model, time.Now())}
	}
	if res.StatusCode >= 400 {
		b, err := io.ReadAll(io.LimitReader(res.Body, rtrMaxErr))
		quit()
		if err != nil && r.Context().Err() != nil {
			return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyCancel}, status: res.StatusCode, gone: true}
		}
		if len(b) == rtrMaxErr { // cortado: o fim pode ser um pedaço da chave
			b = b[:len(b)-min(len(b), len(t.Key))]
		}
		if conv != nil { // a chave sai antes: o tradutor encurta o texto
			return nil, rtrBridgeBad(conv.ConvertError(res.StatusCode, res.Header, rtrHideKey(b, t.Key)), t)
		}
		return nil, failed(res.StatusCode, b)
	}
	a := &rtrAns{res: res, sent: sent, close: quit}
	a.chunks, a.err = rtrPump(res.Body, done)
	var enough <-chan time.Time
	if conv != nil {
		if bad := a.translate(conv, t, done, p.note); bad != nil {
			quit()
			if r.Context().Err() != nil {
				return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyCancel}, status: res.StatusCode, gone: true}
			}
			return nil, bad
		}
	}
	if conv == nil && !peek || !rtrIsSSE(res) {
		return a, nil
	}
	// alguns servidores dão o erro como primeiro evento, com status 200: ainda dá para trocar. Com a
	// API da OpenAI a espera acaba no primeiro conteúdo ou no primeiro ping (rtrPingEvery)
	if conv == nil {
		wait := time.NewTimer(rtrPeekWait)
		defer wait.Stop()
		enough = wait.C
	}
	for {
		select {
		case c, ok := <-a.chunks:
			if !ok {
				quit()
				if r.Context().Err() != nil {
					return nil, &rtrBad{v: rtrVerdict{Why: rtrWhyCancel}, status: res.StatusCode, gone: true}
				}
				return nil, rtrCutBefore(t)
			}
			a.head = append(a.head, c...)
			e, ok := rtrFirstEvent(a.head)
			if e != nil {
				quit()
				if conv != nil {
					return nil, rtrBridgeBad(*a.bad, t)
				}
				bad := failed(res.StatusCode, a.head)
				bad.v = rtrJudge(rtrStreamStatus(e), res.Header, e, t.Model, time.Now())
				return nil, bad
			}
			if ok {
				return a, nil
			}
		case <-enough:
			return a, nil
		}
	}
}

func rtrIsSSE(res *http.Response) bool {
	return strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream")
}

// relay entrega a resposta do provedor ao Claude e mede. Devolve o erro que veio no meio dela.
func (p *rtrProxy) relay(w http.ResponseWriter, r *http.Request, a *rtrAns, t rtrTarget, row *rtrRow) *rtrVerdict {
	defer a.close()
	rtrCopyHeaders(w.Header(), a.res.Header, rtrDropRes)
	m := &rtrMeter{stream: rtrIsSSE(a.res)}
	row.Stream = m.stream
	w.WriteHeader(a.res.StatusCode)
	flush := func() {}
	if f, ok := w.(http.Flusher); ok {
		flush = f.Flush
	}
	put := func(b []byte) bool {
		if _, err := w.Write(b); err != nil {
			row.Why = rtrWhyCancel
			return false
		}
		flush()
		m.feed(b, time.Now())
		return true
	}
	flush()
	ok := len(a.head) == 0 || put(a.head)
	for ok {
		c, more := <-a.chunks
		if !more {
			a.ended = *a.err == io.EOF
			break
		}
		ok = put(c)
	}
	if a.ended {
		m.end()
	}
	row.In, row.Out, row.CacheR, row.CacheW = m.in, m.out, m.read, m.write
	if a.res.StatusCode == http.StatusOK && row.Kind == "messages" {
		row.Thought = &m.thought
		if cstFixedThinking(t.P) {
			p.mem.learn(t.P.ID, m.signs)
		}
	}
	if !m.first.IsZero() {
		row.First = max(1, m.first.Sub(a.sent).Milliseconds())
		row.Gen = m.last.Sub(m.first).Milliseconds()
	}
	switch {
	case row.Why != "":
	case r.Context().Err() != nil && !m.done:
		row.Why = rtrWhyCancel
	case m.errBody != nil:
		v := rtrJudge(rtrStreamStatus(m.errBody), a.res.Header, m.errBody, t.Model, time.Now())
		if a.bad != nil {
			v = rtrBridgeVerdict(*a.bad, t.Model, time.Now())
		}
		row.Why = v.Why
		return &v
	case !m.done:
		row.Why = rtrWhyCut
		if *a.err == errRtrSilent { // sem isto, a repetição voltaria a ele sem fim
			return &rtrVerdict{Why: rtrWhyNet, Out: true, Account: true}
		}
	}
	return nil
}

// rtrStreamStatus: o status que um erro dentro do SSE teria (ele chega com status 200).
func rtrStreamStatus(b []byte) int {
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
	if status != 400 && rtrNoCreditRe.MatchString(rtrErrText(b)) {
		status = 402
	}
	return status
}
