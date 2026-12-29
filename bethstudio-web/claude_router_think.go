package main

// claude_router_think.go — o raciocínio num servidor que não entende o "adaptive" do Claude Code
// (fixedThinking no catálogo): o pedido vai com "enabled" e um limite fixo.
//
// Com "enabled" o servidor pode recusar um histórico que aceitava antes. A recusa é tratada no mesmo
// pedido: uma segunda forma (sem os blocos antigos de raciocínio, ou com o limite mínimo, se o que não
// coube foi a soma com a resposta) e, se ela também não serve, o pedido como o Claude mandou. A forma aceita fica na
// memória e vale nos próximos pedidos da conversa: cada recusa custa mandar a conversa inteira.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// O que a medida diz do ajuste (rtrRow.Think). Vazio = o pedido não pedia raciocínio, ou não coube.
const (
	rtrThinkOn      = "ligado"
	rtrThinkCut     = "sem_antigos"  // ligado, sem blocos antigos de raciocínio
	rtrThinkLow     = "limite_menor" // ligado, com o limite mínimo
	rtrThinkRefused = "recusado"     // respondeu sem o ajuste
	rtrThinkOff     = "pausado"      // nem tentou: esta conversa foi recusada há pouco

	rtrThinkMin     = 1024
	rtrThinkOffFor  = 30 * time.Minute // depois disto tenta de novo; dobra a cada recusa seguida
	rtrThinkOffMost = 4 * time.Hour
	rtrThinkAge     = 7 * 24 * time.Hour
	rtrMaxThinks    = 300
	rtrMaxSigns     = 50_000
)

// rtrThink: a forma aceita numa conversa. Só marcas (hash), nada do conteúdo.
type rtrThink struct {
	// Cut: o último bloco a tirar; todos os anteriores saem também, menos os de Keep. Um corte fixo, e
	// não "os desconhecidos de agora", para o corpo ser o mesmo em todo pedido (cache do provedor).
	// Fora do histórico (depois do /compact), não tira nada.
	Cut  string   `json:"cut,omitempty"`
	Keep []string `json:"keep,omitempty"`
	// Low: limite mínimo. Ele e Off acabam quando o pedido encolhe para menos de 2/3 de Size
	Low  bool `json:"low,omitempty"`
	Size int  `json:"size,omitempty"`
	// Off: sem o ajuste até este momento (ms). Tries: recusas seguidas
	Off   int64 `json:"off,omitempty"`
	Tries int   `json:"tries,omitempty"`
	At    int64 `json:"at"`
}

func rtrHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p)) + ":" + p))
	}
	return hex.EncodeToString(h.Sum(nil)[:9])
}

// rtrSignOf: a assinatura de um bloco, para saber quem o fez. O pedido não diz de que servidor veio
// cada mensagem; só dá para ter certeza dos blocos que passaram por este processo.
func rtrSignOf(sign string) string { return rtrHash("s", sign) }

// --- o corpo --------------------------------------------------------------------------------

// rtrFields percorre os campos de um objeto JSON com a posição de cada valor.
func rtrFields(b []byte, f func(k string, start, end int)) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	for dec.More() {
		t, err := dec.Token()
		k, ok := t.(string)
		var raw json.RawMessage
		if err != nil || !ok || dec.Decode(&raw) != nil {
			return false
		}
		end := int(dec.InputOffset())
		f(k, end-len(raw), end)
	}
	return true
}

// rtrThinkBudget: quanto raciocinar em cada esforço do Claude Code.
var rtrThinkBudget = map[string]int{"low": 2048, "medium": 8192, "high": 16384, "xhigh": 24576, "max": 32768}

type rtrEdit struct {
	from, to int
	b        []byte
}

// rtrFixThinking troca o raciocínio "adaptive" por um com limite fixo e tira os blocos antigos que a
// forma manda. O limite sai do esforço e deixa pelo menos metade de max_tokens para a resposta. O
// resto fica byte a byte. ok = false: nada mudou, porque o pedido não é adaptive, não há espaço, ou uma
// ferramenta é obrigatória (não combina com "enabled"). cut = quantos blocos saíram.
func rtrFixThinking(b []byte, form rtrThink) (out []byte, cut int, ok bool) {
	if !bytes.Contains(b, []byte(`"adaptive"`)) {
		return b, 0, false
	}
	var at [2]int
	var msgs []byte
	msgsAt, room, seen := 0, 0, 0
	var kind, choice struct {
		Type string `json:"type"`
	}
	var conf struct {
		Effort string `json:"effort"`
	}
	if !rtrFields(b, func(k string, start, end int) {
		switch raw := b[start:end]; k {
		case "thinking":
			seen++
			_ = json.Unmarshal(raw, &kind)
			at = [2]int{start, end}
		case "max_tokens":
			_ = json.Unmarshal(raw, &room)
		case "output_config":
			_ = json.Unmarshal(raw, &conf)
		case "tool_choice":
			_ = json.Unmarshal(raw, &choice)
		case "messages":
			msgs, msgsAt = raw, start
		}
	}) {
		return b, 0, false
	}
	n := rtrThinkBudget[conf.Effort]
	if n == 0 {
		n = rtrThinkBudget["medium"]
	}
	if form.Low {
		n = rtrThinkMin
	}
	if n = min(n, room/2); seen != 1 || kind.Type != "adaptive" || n < rtrThinkMin || choice.Type == "any" || choice.Type == "tool" {
		return b, 0, false
	}
	edits := []rtrEdit{{at[0], at[1], []byte(`{"type":"enabled","budget_tokens":` + strconv.Itoa(n) + `}`)}}
	if form.Cut != "" {
		var e []rtrEdit
		e, cut = rtrCutThinking(rtrThoughts(msgs), form)
		for _, x := range e {
			edits = append(edits, rtrEdit{x.from + msgsAt, x.to + msgsAt, x.b})
		}
	}
	slices.SortFunc(edits, func(a, b rtrEdit) int { return a.from - b.from })
	out = make([]byte, 0, len(b)+64)
	last := 0
	for _, e := range edits {
		out = append(append(out, b[last:e.from]...), e.b...)
		last = e.to
	}
	return append(out, b[last:]...), cut, true
}

// rtrThought: um bloco de raciocínio do histórico.
type rtrThought struct {
	msg  *rtrThoughtMsg
	n    int    // a posição dele na mensagem
	mark string // reconhece este bloco entre pedidos
	sign string // rtrSignOf; vazio = sem assinatura
	turn bool   // do turno em andamento: depois da última mensagem da pessoa
}

type rtrThoughtMsg struct {
	from, to int      // a lista content, dentro de messages
	blocks   [][]byte // na ordem
	blank    []bool   // texto em branco: sozinho, não pode ir
}

// rtrThoughts: os blocos de raciocínio do histórico, do mais antigo ao mais novo.
func rtrThoughts(msgs []byte) (out []rtrThought) {
	next, turn := rtrFromEnd(msgs), true
	for raw := next(); raw != nil; raw = next() {
		thinks := bytes.Contains(raw, []byte(`thinking"`))
		if !thinks && !turn {
			continue
		}
		role, c := "", [2]int{}
		if !rtrFields(raw, func(k string, start, end int) {
			switch k {
			case "role":
				_ = json.Unmarshal(raw[start:end], &role)
			case "content":
				c = [2]int{start, end}
			}
		}) {
			continue
		}
		content := raw[c[0]:c[1]]
		if role != "assistant" {
			for _, b := range rtrBlocks(content) {
				if role == "user" && b.Type == "text" && rtrPersonText(b.Text) {
					turn = false
				}
			}
			continue
		}
		if !thinks || len(content) == 0 || content[0] != '[' {
			continue
		}
		from := cap(msgs) - cap(raw) + c[0]
		m := &rtrThoughtMsg{from: from, to: from + len(content)}
		each := rtrFromEnd(content)
		for b := each(); b != nil; b = each() {
			m.blocks = append(m.blocks, b)
		}
		slices.Reverse(m.blocks)
		var mine []rtrThought
		id := "" // o que mais há na mensagem: distingue blocos sem assinatura
		for i, raw := range m.blocks {
			var b struct {
				Type, Text, ID, Thinking, Signature, Data string
			}
			_ = json.Unmarshal(raw, &b)
			m.blank = append(m.blank, b.Type == "text" && strings.TrimSpace(b.Text) == "")
			if b.Type != "thinking" && b.Type != "redacted_thinking" {
				id += "|" + b.ID + b.Text
				continue
			}
			t := rtrThought{msg: m, n: i, turn: turn, mark: b.Signature + "|" + b.Thinking + "|" + b.Data}
			if s := firstStr(b.Signature, b.Data); s != "" {
				t.sign = rtrSignOf(s)
			}
			mine = append(mine, t)
		}
		for i := len(mine) - 1; i >= 0; i-- {
			mine[i].mark = rtrHash("m", mine[i].mark, id)
			out = append(out, mine[i])
		}
	}
	slices.Reverse(out)
	return out
}

func (f rtrThink) cuts(ts []rtrThought) []rtrThought {
	at := slices.IndexFunc(ts, func(t rtrThought) bool { return t.mark == f.Cut })
	if f.Cut == "" || at < 0 {
		return nil
	}
	var out []rtrThought
	for _, t := range ts[:at+1] {
		if !slices.Contains(f.Keep, t.mark) {
			out = append(out, t)
		}
	}
	return out
}

func rtrCutThinking(ts []rtrThought, f rtrThink) (edits []rtrEdit, n int) {
	drop := map[*rtrThoughtMsg]map[int]bool{}
	var order []*rtrThoughtMsg
	cut := f.cuts(ts)
	for _, t := range cut {
		if drop[t.msg] == nil {
			drop[t.msg] = map[int]bool{}
			order = append(order, t.msg)
		}
		drop[t.msg][t.n] = true
	}
	for _, m := range order {
		var kept [][]byte
		empty := true
		for i, b := range m.blocks {
			if !drop[m][i] {
				kept = append(kept, b)
				empty = empty && m.blank[i]
			}
		}
		if empty { // uma mensagem vazia é recusada; o texto é o do próprio Claude Code
			kept = [][]byte{[]byte(`{"type":"text","text":"(no content)"}`)}
		}
		edits = append(edits, rtrEdit{m.from, m.to, slices.Concat([]byte("["), bytes.Join(kept, []byte(",")), []byte("]"))})
	}
	return edits, len(cut)
}

// next: a forma a tentar depois de uma recusa. low = o limite mínimo resolve. Senão, o corte
// no último bloco que não se sabe ser deste provedor; do turno em andamento ficam os que são dele, que
// o servidor pode exigir junto das ferramentas. Se todos são dele, saem os dos turnos anteriores.
func (f rtrThink) next(body []byte, low bool, own func(sign string) bool) (rtrThink, bool) {
	if low {
		if f.Low {
			return f, false
		}
		f.Low, f.Size = true, len(body)
		return f, true
	}
	var msgs []byte
	rtrFields(body, func(k string, start, end int) {
		if k == "messages" {
			msgs = body[start:end]
		}
	})
	ts := rtrThoughts(msgs)
	gone := map[string]bool{}
	for _, t := range f.cuts(ts) {
		gone[t.mark] = true
	}
	last := -1
	for i, t := range ts {
		if !gone[t.mark] && !own(t.sign) {
			last = i
		}
	}
	if last < 0 {
		for i, t := range ts {
			if !gone[t.mark] && !t.turn {
				last = i
			}
		}
	}
	if last < 0 {
		return f, false
	}
	f.Cut, f.Keep = ts[last].mark, nil
	for _, t := range ts[:last] {
		if t.turn && own(t.sign) && !gone[t.mark] {
			f.Keep = append(f.Keep, t.mark)
		}
	}
	return f, true
}

// --- o envio --------------------------------------------------------------------------------

var rtrTooBigRe = regexp.MustCompile(`(?i)too long|too many tokens|too large|context.{0,20}(?:length|window|size|limit)|max(?:imum)?[ _](?:context|tokens|input|total|new)|budget_tokens|token limit|exceed\S*.{0,40}(?:tokens|context|length)|reduce the (?:length|input|prompt)`)

// rtrPromptRe: só o histórico já passa do limite, e um limite menor de raciocínio não ajuda. Com "enabled"
// o Compute Cheap conta os blocos antigos de raciocínio, que sem ele não conta: em 29/12, a mesma
// conversa tinha 920 mil tokens sem o ajuste e 1.202 mil com ele.
var rtrPromptRe = regexp.MustCompile(`(?i)(?:prompt|input|messages|conversation|history)\b.{0,20}too (?:long|large)`)

func rtrRefused(b *rtrBad) bool {
	return b != nil && !b.gone && b.own == "" && (b.v.Why == "formato" || b.v.Why == "modelo")
}

func (b *rtrBad) text() string {
	if e, _ := rtrFirstEvent(b.body); e != nil { // o erro veio dentro do SSE
		return rtrErrText(e)
	}
	return rtrErrText(b.body)
}

// sendThinking: send com o ajuste do raciocínio. how vai para a medida. g confere o tamanho só antes do
// primeiro envio: depois de uma recusa, é o provedor quem decide.
func (p *rtrProxy) sendThinking(r *http.Request, path string, t rtrTarget, body []byte, who string, peek, limited bool, g *rtrGate) (ans *rtrAns, bad *rtrBad, how string) {
	form, off := p.mem.thinkForm(who, len(body))
	refused := false
	for n := 0; n < 2; n++ {
		b, cut, ok := rtrFixThinking(body, form)
		if !ok {
			break
		}
		if off {
			how = rtrThinkOff
			break
		}
		if how = rtrThinkOn; cut > 0 {
			how = rtrThinkCut
		} else if form.Low {
			how = rtrThinkLow
		}
		if bad = g.stop(b, "enabled|"+form.Cut, !refused); bad != nil {
			return nil, bad, ""
		}
		ans, bad = p.send(r, path, t, b, true, limited)
		g.learn(bad)
		if !rtrRefused(bad) {
			if refused && ans != nil {
				p.mem.setThink(who, form)
				p.note("raciocínio aceito: provedor=%s forma=%s blocos_tirados=%d", t.P.ID, how, cut)
			}
			return ans, bad, how
		}
		refused = true
		text := bad.text()
		size := rtrTooBigRe.MatchString(text)
		all, mine := p.mem.countThoughts(t.P.ID, body)
		p.note("raciocínio recusado: provedor=%s status=%d forma=%s corpo=%dKB blocos=%d deste_provedor=%d tirados=%d tamanho=%t motivo=%q",
			t.P.ID, bad.status, how, len(body)>>10, all, mine, cut, size, rtrCleanErr(text, body, t.Key, r.Header.Get("X-Api-Key")))
		if form, ok = form.next(body, size && !rtrPromptRe.MatchString(text), p.mem.own(t.P.ID)); !ok {
			break
		}
	}
	// como o Claude mandou
	if bad = g.stop(body, "", !refused); bad != nil {
		return nil, bad, ""
	}
	ans, bad = p.send(r, path, t, body, peek, limited)
	g.learn(bad)
	if refused && ans != nil { // sem resposta também sem o ajuste, a culpa não era dele
		how = rtrThinkRefused
		p.mem.thinkOff(who, len(body))
	}
	return ans, bad, how
}

func (p *rtrProxy) note(format string, a ...any) {
	if p.logf != nil {
		p.logf(format, a...)
	}
}

// --- o motivo da recusa, limpo ----------------------------------------------------------------

// rtrErrWords: as palavras de um erro de API que podem ir ao log mesmo estando também na conversa.
var rtrErrWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an and any are as at be because been before both but by can cannot could did does each either
		expected extra field fields final first follow following for found from given got greater had has have if in inside instead into invalid is it its last
		least less long longer lower many match max maximum may min minimum missing more most must need next no non not of on one only or other
		out over per please previous provide provided reached reduce remove request requested require required requires same see set should
		since so start starts such supported than that the their them then there these they this those to too total try type unexpected
		unknown unsupported up upstream use used using valid value values was were when where which while with within without would you your
		adaptive api assistant auto bad blocks block body budget budget_tokens cache_control chat code completion completions content context
		count data decode decrypt deepseek different disabled effort empty enabled encrypted error errors exceed exceeded exceeds failed failure format generate
		history id ids input int integer invalid_request_error json key length limit list message messages mode model modified number object original
		output output_config parameter parse parsing pass passed permitted preceded prompt provider reasoning reasoning_content redacted_thinking
		reject rejected response result results role schema server signature signatures signed size stream string system temperature text
		thinking token tokens tool tool_calls tool_choice tool_result tool_use tools top_k top_p turn unable user validate validation verify verification
		window array back contain contains cryptographic latest corresponding immediately after support max_tokens doesn http`) {
		m[w] = true
	}
	return m
}()

var (
	rtrWordRe  = regexp.MustCompile(`(?:messages|content)[.\[]\d{1,6}\b|[\pL\pN_]+`)
	rtrQuoteRe = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|“[^”]*”|'[^']*'")
	rtrPlaceRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+|\S+@\S+|[a-z]:[\\/]\S*`)
	rtrDotsRe  = regexp.MustCompile(`…(?:[^\pL\pN]*…)+`)
)

// rtrCleanErr: o motivo de uma recusa para o log: curto, sem a chave e sem o que o servidor repetiu da
// conversa. Fora do vocabulário de erros de API, uma palavra só passa se for comum (sem algarismos,
// curta) ou um número pequeno, não estiver entre aspas e não aparecer no pedido.
func rtrCleanErr(text string, body []byte, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			text = strings.ReplaceAll(text, s, "…")
		}
	}
	text = strings.ToValidUTF8(text[:min(len(text), 2<<10)], "…")
	text = rtrPlaceRe.ReplaceAllString(cstMaskedRe.ReplaceAllString(text, "…"), "…")
	var low []byte
	words := func(s string, quoted bool) string {
		return rtrWordRe.ReplaceAllStringFunc(s, func(w string) string {
			l := strings.ToLower(w)
			if rtrErrWords[l] || strings.ContainsAny(l, ".[") { // ou a posição de um bloco
				return w
			}
			number := len(l) <= 7 && strings.Trim(l, "0123456789") == "" // contagem de tokens
			if quoted || len(l) > 20 || !number && strings.ContainsAny(l, "0123456789_") || strings.ContainsFunc(l, func(r rune) bool { return r > 127 }) {
				return "…"
			}
			for _, s := range secrets {
				if len(l) > 3 && strings.Contains(strings.ToLower(s), l) {
					return "…"
				}
			}
			if low == nil {
				low = bytes.ToLower(body)
			}
			if bytes.Contains(low, []byte(l)) {
				return "…"
			}
			return w
		})
	}
	text = words(rtrQuoteRe.ReplaceAllStringFunc(text, func(s string) string { return words(s, true) }), false)
	text = rtrDotsRe.ReplaceAllString(strings.Join(strings.Fields(text), " "), "…")
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300]) + "…"
	}
	return text
}

// --- a memória ------------------------------------------------------------------------------

func (m *rtrMem) learn(provider string, signs []string) {
	if len(signs) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.signs == nil {
		m.signs = map[string]map[string]bool{}
	}
	if s := m.signs[provider]; s == nil || len(s) > rtrMaxSigns {
		m.signs[provider] = map[string]bool{}
	}
	for _, s := range signs {
		m.signs[provider][s] = true
	}
}

// own: o bloco com esta assinatura foi feito por este provedor (só se passou por este processo).
func (m *rtrMem) own(provider string) func(string) bool {
	return func(sign string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return sign != "" && m.signs[provider][sign]
	}
}

func (m *rtrMem) countThoughts(provider string, body []byte) (all, mine int) {
	own := m.own(provider)
	rtrFields(body, func(k string, start, end int) {
		if k != "messages" {
			return
		}
		for _, t := range rtrThoughts(body[start:end]) {
			if all++; own(t.sign) {
				mine++
			}
		}
	})
	return all, mine
}

// thinkForm: a forma desta conversa, para um pedido deste tamanho. off = ainda não é hora de tentar.
func (m *rtrMem) thinkForm(who string, size int) (f rtrThink, off bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	f, ok := m.d.Think[who]
	if !ok {
		return f, false
	}
	now := m.now().UnixMilli()
	small := (f.Low || f.Off > 0) && size < f.Size/3*2
	if small {
		f.Low, f.Off, f.Tries, f.Size = false, 0, 0, 0
	}
	if small || now-f.At > time.Hour.Milliseconds() { // ainda em uso
		f.At = now
		m.d.Think[who] = f
		m.save()
	}
	return f, f.Off > now && f.Size > 0 // sem Size: uma recusa da versão que não tirava os blocos no "prompt too long"
}

func (m *rtrMem) setThink(who string, f rtrThink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	f.At, f.Off, f.Tries = m.now().UnixMilli(), 0, 0
	m.putThink(who, f)
}

// thinkOff: nenhuma forma serviu. O corte guardado fica: ele pode voltar a servir.
func (m *rtrMem) thinkOff(who string, size int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	f, now := m.d.Think[who], m.now()
	f.Off = now.Add(min(rtrThinkOffFor<<min(f.Tries, 5), rtrThinkOffMost)).UnixMilli()
	f.Tries++
	f.At, f.Size = now.UnixMilli(), size
	m.putThink(who, f)
}

func (m *rtrMem) putThink(who string, f rtrThink) {
	if m.d.Think == nil {
		m.d.Think = map[string]rtrThink{}
	}
	m.d.Think[who] = f
	m.save()
}

func (m *rtrMem) pruneThink(now time.Time) {
	var keys []string
	for k, f := range m.d.Think {
		if now.UnixMilli()-f.At > rtrThinkAge.Milliseconds() {
			delete(m.d.Think, k)
			continue
		}
		keys = append(keys, k)
	}
	if n := len(keys) - rtrMaxThinks; n > 0 {
		slices.SortFunc(keys, func(a, b string) int { return int(m.d.Think[a].At - m.d.Think[b].At) })
		for _, k := range keys[:n] {
			delete(m.d.Think, k)
		}
	}
}
