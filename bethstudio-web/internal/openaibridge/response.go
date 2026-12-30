package openaibridge

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Usage é o consumo como a Anthropic o conta: In é só a entrada nova, sem o que veio do cache nem o
// que foi gravado nele. Na OpenAI, os três vêm somados.
type Usage struct {
	In, CacheRead, CacheWrite, Out int
	Reasoning                      int // parte de Out
}

type blockKind int

const (
	textBlock blockKind = iota
	thinkBlock
	toolBlock
)

// sink recebe os blocos já em ordem, um de cada vez.
type sink interface {
	start(k blockKind, id, name string)
	text(k blockKind, s string)
	sign(sig string)
	stop()
}

type blockKey struct{ item, part int }

type block struct {
	kind     blockKind
	key      blockKey
	id, name string
	buf      []byte // o que chegou enquanto outro bloco estava aberto; conta em machine.held
	got      int    // bytes recebidos
	done     bool
	sig      string
	json     jsonEnd
	hold     string // fim do texto que pode ser o começo de uma stop sequence
	srcID    string // o id e o nome de quem mandou, para o Chat separar chamadas com o mesmo índice
	srcName  string
	parts    []int
	partAt   int
}

// maxHeld: o máximo guardado, somando todos os blocos que esperam a vez.
const maxHeld = 64 << 20

// machine põe os pedaços da OpenAI na ordem que a Anthropic usa: um bloco aberto por vez. O que
// chega de outro bloco no meio espera a vez dele; é só isso que fica na memória.
type machine struct {
	r     *Request
	out   sink
	queue []*block
	ids   map[string]bool
	said  map[int]bool // itens da Responses com algum texto já recebido

	tools   int
	refused bool
	refusal strings.Builder
	stopSeq string // a stop sequence que apareceu; dali em diante nada mais sai
	usage   Usage
	removed int
	reason  string
	held    int
	bad     *Error // defeito do servidor achado ao juntar os pedaços; quem chama confere
}

func newMachine(r *Request, out sink) *machine {
	return &machine{r: r, out: out, ids: map[string]bool{}, said: map[int]bool{}}
}

func (m *machine) find(kind blockKind, key blockKey) *block {
	for i := len(m.queue) - 1; i >= 0; i-- {
		if b := m.queue[i]; b.kind == kind && b.key == key && !b.done {
			return b
		}
	}
	return nil
}

func (m *machine) open(b *block) *block {
	if m.stopSeq != "" {
		b.done = true // veio depois da stop sequence: nada dele sai
		return b
	}
	if b.kind == toolBlock {
		m.tools++
		b.srcID, b.srcName = b.id, b.name
		if b.id = toClaudeID(b.id); m.ids[b.id] {
			b.id = toClaudeID("") // o servidor repetiu o id nesta resposta
		}
		m.ids[b.id] = true
		if full, ok := m.r.names[b.name]; ok {
			b.name = full
		}
	}
	m.queue = append(m.queue, b)
	if len(m.queue) == 1 {
		m.out.start(b.kind, b.id, b.name)
	}
	return b
}

func (m *machine) add(b *block, s string) {
	if s == "" || b.done {
		return
	}
	b.got += len(s)
	stopped := false
	switch b.kind {
	case toolBlock:
		b.json.feed(s)
	case textBlock:
		if len(m.r.stop) > 0 {
			s, stopped = m.scanStop(b, s)
		}
	}
	m.emit(b, s)
	if stopped {
		m.cutAfter(b)
	}
}

// cutAfter termina a resposta em b, onde apareceu a stop sequence. Os blocos anteriores a ele continuam
// recebendo: uma ferramenta que ainda está chegando não pode sair pela metade.
func (m *machine) cutAfter(b *block) {
	i := slices.Index(m.queue, b)
	for _, x := range m.queue[i+1:] {
		x.done = true
		m.held -= len(x.buf)
		x.buf = nil
	}
	m.queue = m.queue[:i+1]
	m.finish(b)
}

func (m *machine) emit(b *block, s string) {
	switch {
	case s == "":
	case len(m.queue) > 0 && m.queue[0] == b:
		m.out.text(b.kind, s)
	case m.held+len(s) > maxHeld:
		m.bad = serverError(502, "the provider sent too much data out of order")
	default:
		m.held += len(s)
		b.buf = append(b.buf, s...)
	}
}

// scanStop: a Responses não tem stop, e o Chat não diz qual sequência parou a resposta. O corte é
// feito aqui: segura o fim do texto que ainda pode ser o começo de uma delas.
func (m *machine) scanStop(b *block, s string) (out string, stopped bool) {
	s = b.hold + s
	b.hold = ""
	at, which := -1, ""
	for _, q := range m.r.stop {
		if i := strings.Index(s, q); i >= 0 && (at < 0 || i < at) {
			at, which = i, q
		}
	}
	if at >= 0 {
		m.stopSeq = which
		return s[:at], true
	}
	keep := 0
	for _, q := range m.r.stop {
		for n := min(len(q)-1, len(s)); n > keep; n-- {
			if strings.HasSuffix(s, q[:n]) {
				keep = n
				break
			}
		}
	}
	b.hold = s[len(s)-keep:]
	return s[:len(s)-keep], false
}

// finish fecha um bloco; os seguintes saem quando chega a vez deles.
func (m *machine) finish(b *block) {
	if b.done {
		return
	}
	if b.hold != "" {
		m.emit(b, b.hold)
		b.hold = ""
	}
	b.done = true
	for len(m.queue) > 0 && m.queue[0].done {
		h := m.queue[0]
		if h.kind == thinkBlock {
			if h.got == 0 {
				m.out.text(thinkBlock, "") // como a Anthropic faz quando não mostra o texto
			}
			if h.sig == "" { // marca o bloco como nosso, para StripReasoning achá-lo
				h.sig = signature{id: "none"}.encode(m.r.o.origin())
			}
			m.out.sign(h.sig)
		}
		m.out.stop()
		m.queue = m.queue[1:]
		if len(m.queue) == 0 {
			return
		}
		n := m.queue[0]
		m.out.start(n.kind, n.id, n.name)
		if len(n.buf) > 0 {
			m.out.text(n.kind, string(n.buf))
			m.held -= len(n.buf)
			n.buf = nil
		}
	}
}

func (m *machine) closeAll() {
	for len(m.queue) > 0 {
		m.finish(m.queue[0])
	}
}

// end fecha a resposta. Um fim normal com uma ferramenta pela metade é erro, e o bloco dela não é
// fechado: o Claude poderia executá-la.
func (m *machine) end(reason string) *Error {
	cut := false
	for _, b := range m.queue {
		if b.kind != toolBlock || b.done {
			continue
		}
		switch {
		case b.got == 0 && reason == "end_turn": // sem argumentos: o Claude espera um objeto
			m.add(b, "{}")
		case b.got == 0 || b.json.open():
			if reason == "end_turn" {
				return serverError(502, "the provider ended the response in the middle of a tool call")
			}
			cut = true
		}
	}
	if m.bad != nil {
		return m.bad
	}
	if cut { // a resposta parou antes de chegar à stop sequence
		m.stopSeq = ""
	}
	m.closeAll()
	switch {
	case m.stopSeq != "":
		reason = "stop_sequence"
	case reason == "end_turn" && m.refused:
		reason = "refusal"
	case reason == "end_turn" && m.tools > 0:
		reason = "tool_use"
	}
	m.reason = reason
	return nil
}

func (m *machine) refuse(s string) {
	m.refused = true
	if m.refusal.Len() < 4<<10 {
		m.refusal.WriteString(s)
	}
}

// final escreve stop_reason, stop_sequence e stop_details.
func (m *machine) final(b []byte) []byte {
	b = append(b, `"stop_reason":`...)
	b = appendString(b, m.reason)
	b = append(b, `,"stop_sequence":`...)
	if m.stopSeq != "" {
		b = appendString(b, m.stopSeq)
	} else {
		b = append(b, "null"...)
	}
	if m.reason == "refusal" {
		b = append(b, `,"stop_details":{"type":"refusal","category":null,"explanation":`...)
		if m.refusal.Len() > 0 {
			b = appendString(b, m.refusal.String())
		} else {
			b = append(b, "null"...)
		}
		b = append(b, '}')
	}
	return b
}

func (u Usage) json(b []byte) []byte {
	b = append(b, `{"input_tokens":`...)
	b = strconv.AppendInt(b, int64(u.In), 10)
	b = append(b, `,"cache_creation_input_tokens":`...)
	b = strconv.AppendInt(b, int64(u.CacheWrite), 10)
	b = append(b, `,"cache_read_input_tokens":`...)
	b = strconv.AppendInt(b, int64(u.CacheRead), 10)
	b = append(b, `,"output_tokens":`...)
	b = strconv.AppendInt(b, int64(u.Out), 10)
	return append(b, '}')
}

// jsonEnd acompanha um JSON que chega aos pedaços e diz se o objeto já fechou.
type jsonEnd struct {
	depth    int
	str, esc bool
	seen     bool
}

func (j *jsonEnd) feed(s string) {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case j.esc:
			j.esc = false
		case j.str:
			if c == '\\' {
				j.esc = true
			} else if c == '"' {
				j.str = false
			}
		case c == '"':
			j.str = true
		case c == '{' || c == '[':
			j.depth++
			j.seen = true
		case c == '}' || c == ']':
			j.depth--
		}
	}
}

func (j *jsonEnd) closed() bool { return j.seen && j.depth <= 0 && !j.str }

// open: algo começou e não terminou. Um "null" não está aberto nem fechado.
func (j *jsonEnd) open() bool { return j.str || j.depth > 0 }

// --- Responses --------------------------------------------------------------------------

type outItem struct {
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	ID        string     `json:"id"`
	CallID    string     `json:"call_id"`
	Name      string     `json:"name"`
	Arguments string     `json:"arguments"`
	Encrypted string     `json:"encrypted_content"`
	Summary   []textPart `json:"summary"`
	Content   []textPart `json:"content"`
}

type textPart struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Refusal string `json:"refusal"`
}

type outResponse struct {
	Status     string       `json:"status"`
	Error      *openAIError `json:"error"`
	Incomplete *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage *struct {
		Input   int `json:"input_tokens"`
		Output  int `json:"output_tokens"`
		Details struct {
			Cached  int `json:"cached_tokens"`
			Written int `json:"cache_write_tokens"`
		} `json:"input_tokens_details"`
		OutDetails struct {
			Reasoning int `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	} `json:"usage"`
	Transformed []struct {
		Action string `json:"action"`
	} `json:"input_transformations"`
}

type outEvent struct {
	Type     string       `json:"type"`
	Item     *outItem     `json:"item"`
	Out      int          `json:"output_index"`
	Part     int          `json:"content_index"`
	Summary  int          `json:"summary_index"`
	Delta    string       `json:"delta"`
	Response *outResponse `json:"response"`
}

func usageOf(in, cached, written, out, reasoning int) Usage {
	return Usage{In: max(0, in-cached-written), CacheRead: cached, CacheWrite: written, Out: out, Reasoning: reasoning}
}

// closeText fecha os textos abertos do mesmo item, quando outra parte começa.
func (m *machine) closeText(item int) {
	for i := 0; i < len(m.queue); i++ {
		if b := m.queue[i]; b.kind == textBlock && b.key.item == item && !b.done {
			m.finish(b)
			i = -1 // finish encurta a fila
		}
	}
}

func (m *machine) textAt(item, part int) *block {
	m.said[item] = true
	key := blockKey{item, part}
	b := m.find(textBlock, key)
	if b == nil {
		m.closeText(item)
		b = m.open(&block{kind: textBlock, key: key})
	}
	return b
}

func (m *machine) thinkAt(item int) *block {
	key := blockKey{item: item}
	b := m.find(thinkBlock, key)
	if b == nil {
		b = m.open(&block{kind: thinkBlock, key: key})
	}
	return b
}

// think acrescenta ao resumo do raciocínio, guardando onde cada parte termina.
func (m *machine) think(b *block, part int, s string) {
	if s == "" {
		return
	}
	if len(b.parts) == 0 {
		b.parts, b.partAt = []int{0}, part
	} else if part != b.partAt {
		b.parts, b.partAt = append(b.parts, 0), part
		m.add(b, partSep)
	}
	b.parts[len(b.parts)-1] += len(s)
	m.add(b, s)
}

func (m *machine) event(e *outEvent) (over bool, bad *Error) {
	key := blockKey{item: e.Out}
	switch e.Type {
	case "response.output_item.added":
		if e.Item == nil {
			return
		}
		switch e.Item.Type {
		case "function_call":
			b := m.open(&block{kind: toolBlock, key: key, id: e.Item.CallID, name: e.Item.Name})
			m.add(b, e.Item.Arguments)
		case "reasoning":
			if m.r.think {
				m.thinkAt(e.Out)
			}
		}
	case "response.output_text.delta":
		m.add(m.textAt(e.Out, e.Part), e.Delta)
	case "response.refusal.delta":
		m.refuse(e.Delta)
		m.add(m.textAt(e.Out, e.Part), e.Delta)
	case "response.function_call_arguments.delta":
		if b := m.find(toolBlock, key); b != nil {
			m.add(b, e.Delta)
		}
	case "response.reasoning_summary_text.delta":
		if m.r.think {
			m.think(m.thinkAt(e.Out), e.Summary, e.Delta)
		}
	case "response.reasoning_text.delta": // modelos abertos, que mostram o raciocínio
		if m.r.think {
			m.think(m.thinkAt(e.Out), e.Part, e.Delta)
		}
	case "response.output_item.done":
		if e.Item != nil {
			m.itemDone(e.Out, e.Item)
		}
	case "response.completed", "response.incomplete", "response.failed", "response.cancelled":
		if e.Response == nil {
			e.Response = &outResponse{}
		}
		if e.Response.Status == "" {
			e.Response.Status = strings.TrimPrefix(e.Type, "response.")
		}
		return true, m.response(e.Response)
	}
	return
}

// itemDone fecha um item. O que não veio em pedaços sai daqui, do item inteiro.
func (m *machine) itemDone(out int, it *outItem) {
	key := blockKey{item: out}
	switch it.Type {
	case "function_call":
		b := m.find(toolBlock, key)
		if b == nil {
			b = m.open(&block{kind: toolBlock, key: key, id: it.CallID, name: it.Name})
		}
		if b.got == 0 {
			switch {
			case strings.TrimSpace(it.Arguments) != "":
				m.add(b, it.Arguments)
			case it.Status == "completed":
				m.add(b, "{}")
			}
		}
		// vazia ou com o JSON aberto: só o fim da resposta diz se ela foi cortada
		if b.got > 0 && !b.json.open() {
			m.finish(b)
		}
	case "reasoning":
		if !m.r.think {
			return
		}
		b := m.thinkAt(out)
		if b.got == 0 {
			l := it.Summary
			if len(l) == 0 {
				l = it.Content
			}
			for i, p := range l {
				m.think(b, i, p.Text)
			}
		}
		if it.Encrypted != "" && goodID.MatchString(it.ID) {
			b.sig = signature{id: it.ID, parts: b.parts, enc: it.Encrypted}.encode(m.r.o.origin())
		} else if m.r.o.Server == ServerSubQ && b.got > 0 && goodID.MatchString(it.ID) {
			b.sig = signature{id: it.ID, parts: b.parts, enc: openReasoning}.encode(m.r.o.origin())
		}
		m.finish(b)
	case "message":
		if !m.said[out] {
			for i, p := range it.Content {
				if p.Refusal != "" {
					m.refuse(p.Refusal)
				}
				m.add(m.textAt(out, i), p.Text+p.Refusal)
			}
		}
		m.closeText(out)
	}
}

func (m *machine) response(r *outResponse) *Error {
	if u := r.Usage; u != nil {
		m.usage = usageOf(u.Input, u.Details.Cached, u.Details.Written, u.Output, u.OutDetails.Reasoning)
	}
	for _, t := range r.Transformed {
		if t.Action == "removed" {
			m.removed++
		}
	}
	switch r.Status {
	case "failed", "cancelled":
		var in openAIError
		if r.Error != nil {
			in = *r.Error
		}
		if in.Message == "" {
			in.Message = "the provider " + r.Status + " the response"
		}
		return classify(0, nil, in)
	case "incomplete":
		if r.Incomplete != nil && r.Incomplete.Reason == "content_filter" {
			return m.end("refusal")
		}
		return m.end("max_tokens")
	}
	return m.end("end_turn")
}

// --- Chat Completions -------------------------------------------------------------------

type chatMessage struct {
	Content    chatContent `json:"content"`
	Refusal    string      `json:"refusal"`
	Reasoning  string      `json:"reasoning"`
	Reasoning2 string      `json:"reasoning_content"`
	Calls      []chatCall  `json:"tool_calls"`
}

// chatContent é um texto ou, em alguns servidores (Mistral), uma lista de partes, com o raciocínio
// no meio delas.
type chatContent []chatPart

type chatPart struct {
	kind    blockKind
	refused bool
	text    string
}

func (c *chatContent) UnmarshalJSON(b []byte) error {
	*c = nil
	if len(b) == 0 || b[0] != '[' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s != "" {
			*c = chatContent{{kind: textBlock, text: s}}
		}
		return nil
	}
	var l []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		Refusal  string          `json:"refusal"`
		Thinking json.RawMessage `json:"thinking"` // texto ou lista de textos
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	for _, p := range l {
		switch p.Type {
		case "thinking":
			var s string
			var parts []textPart
			if json.Unmarshal(p.Thinking, &s) != nil && json.Unmarshal(p.Thinking, &parts) == nil {
				for _, x := range parts {
					s += x.Text
				}
			}
			*c = append(*c, chatPart{kind: thinkBlock, text: s})
		case "refusal":
			*c = append(*c, chatPart{refused: true, text: p.Refusal})
		default:
			*c = append(*c, chatPart{text: p.Text})
		}
	}
	return nil
}

type chatCall struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"` // texto; alguns servidores mandam o objeto
	} `json:"function"`
}

func (c *chatCall) args() string {
	var s string
	if len(c.Function.Arguments) == 0 || string(c.Function.Arguments) == "null" {
		return ""
	}
	if json.Unmarshal(c.Function.Arguments, &s) == nil {
		return s
	}
	return string(c.Function.Arguments)
}

type chatChunk struct {
	Choices []struct {
		Index   int          `json:"index"`
		Delta   *chatMessage `json:"delta"`
		Message *chatMessage `json:"message"`
		Finish  string       `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Prompt     int `json:"prompt_tokens"`
		Completion int `json:"completion_tokens"`
		Hit        int `json:"prompt_cache_hit_tokens"` // DeepSeek
		Details    struct {
			Cached  int `json:"cached_tokens"`
			Written int `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`
		OutDetails struct {
			Reasoning int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// chat trata um pedaço, ou a resposta inteira. Devolve o finish_reason, se veio.
func (m *machine) chat(c *chatChunk) (finish string) {
	if u := c.Usage; u != nil {
		m.usage = usageOf(u.Prompt, max(u.Details.Cached, u.Hit), u.Details.Written, u.Completion, u.OutDetails.Reasoning)
	}
	for _, ch := range c.Choices {
		if ch.Index != 0 {
			continue
		}
		d := ch.Delta
		if d == nil {
			d = ch.Message
		}
		if d != nil {
			field, s := "reasoning_content", d.Reasoning2
			if s == "" {
				field, s = "reasoning", d.Reasoning
			}
			if s != "" && m.r.think {
				b := m.chatTail(thinkBlock)
				b.sig = signature{field: field}.encode(m.r.o.origin())
				m.add(b, s)
			}
			for _, p := range d.Content {
				if p.text == "" || p.kind == thinkBlock && !m.r.think {
					continue
				}
				if p.refused {
					m.refuse(p.text)
				}
				// o raciocínio em lista fica sem campo na assinatura: a ida não sabe devolvê-lo assim
				m.add(m.chatTail(p.kind), p.text)
			}
			if d.Refusal != "" {
				m.refuse(d.Refusal)
				m.add(m.chatTail(textBlock), d.Refusal)
			}
			for i := range d.Calls {
				m.chatCall(&d.Calls[i], i, ch.Message != nil && ch.Delta == nil)
			}
		}
		if ch.Finish != "" {
			finish = ch.Finish
		}
	}
	return finish
}

// chatTail: o último bloco, se for deste tipo; senão, um novo depois dele.
func (m *machine) chatTail(k blockKind) *block {
	if n := len(m.queue); n > 0 && m.queue[n-1].kind == k && !m.queue[n-1].done {
		return m.queue[n-1]
	}
	m.settleChat()
	return m.open(&block{kind: k})
}

// settleChat fecha o que certamente acabou: texto, raciocínio e chamada com o JSON completo.
func (m *machine) settleChat() {
	for _, b := range append([]*block(nil), m.queue...) {
		if b.kind != toolBlock || b.json.closed() {
			m.finish(b)
		}
	}
}

func (m *machine) chatCall(c *chatCall, i int, whole bool) {
	if c.Index != nil {
		i = *c.Index
	}
	key := blockKey{item: i}
	b, args, name := m.find(toolBlock, key), c.args(), c.Function.Name
	// alguns servidores repetem o índice 0 (ou não o mandam) em chamadas diferentes, até sem id
	if b != nil && name != "" && (c.ID != "" && c.ID != b.srcID || c.ID == "" && name != b.srcName ||
		b.json.closed() && strings.TrimSpace(args) != "") {
		b = nil
	}
	if b == nil {
		if name == "" {
			return // sobra de uma chamada já fechada
		}
		m.settleChat()
		b = m.open(&block{kind: toolBlock, key: key, id: c.ID, name: name})
	}
	m.add(b, args)
	if whole && b.got > 0 && !b.json.open() { // senão, end decide
		m.finish(b)
	}
}

// chatReason: o stop_reason, ou o erro, quando o servidor diz que desistiu no meio.
func chatReason(finish string) (string, *Error) {
	switch finish {
	case "length":
		return "max_tokens", nil
	case "content_filter":
		return "refusal", nil
	case "insufficient_system_resource": // DeepSeek
		return "", serverError(529, "the provider interrupted the response: it is out of capacity")
	case "aborted", "error":
		return "", serverError(502, "the provider interrupted the response (finish_reason: "+finish+")")
	}
	return "end_turn", nil
}

// --- resposta inteira -------------------------------------------------------------------

type bodySink struct {
	b    []byte
	args []byte
	kind blockKind
}

func (s *bodySink) start(k blockKind, id, name string) {
	if len(s.b) > 0 {
		s.b = append(s.b, ',')
	}
	s.kind, s.args = k, nil
	switch k {
	case textBlock:
		s.b = append(s.b, `{"type":"text","text":"`...)
	case thinkBlock:
		s.b = append(s.b, `{"type":"thinking","thinking":"`...)
	case toolBlock:
		s.b = append(s.b, `{"type":"tool_use","id":`...)
		s.b = appendString(s.b, id)
		s.b = append(s.b, `,"name":`...)
		s.b = appendString(s.b, name)
		s.b = append(s.b, `,"input":`...)
	}
}

func (s *bodySink) text(k blockKind, t string) {
	if k == toolBlock {
		s.args = append(s.args, t...)
		return
	}
	s.b = appendEscaped(s.b, t)
}

func (s *bodySink) sign(sig string) {
	s.b = append(s.b, `","signature":"`...)
	s.b = appendEscaped(s.b, sig)
}

func (s *bodySink) stop() {
	if s.kind != toolBlock {
		s.b = append(s.b, `"}`...)
		return
	}
	var obj map[string]json.RawMessage
	switch {
	case json.Unmarshal(s.args, &obj) == nil && obj != nil:
		s.b = append(s.b, s.args...)
	default: // argumentos inválidos: a ferramenta recusa, e o modelo vê o que mandou
		s.b = append(s.b, `{"invalid_arguments":`...)
		s.b = appendString(s.b, s.args)
		s.b = append(s.b, '}')
	}
	s.b = append(s.b, '}')
}

// Response traduz uma resposta inteira (sem streaming), com status 200. Aceita também o SSE de um
// servidor que o manda sem ninguém pedir.
func (r *Request) Response(body []byte) ([]byte, Usage, *Error) {
	out := &bodySink{}
	m := newMachine(r, out)
	var bad *Error
	if Whole(body) {
		bad = r.whole(m, body)
	} else {
		s := &Stream{r: r, m: m} // os blocos vão para out; os eventos que ele monta não são usados
		s.Feed(body)
		if _, err := s.Close(); err != nil {
			bad = serverError(502, "the provider closed the connection before the end of the answer")
		} else {
			bad = s.err
		}
	}
	if bad != nil {
		return nil, m.usage, bad
	}
	b := append([]byte(nil), `{"id":"msg_`...)
	b = append(b, randomHex(12)...)
	b = append(b, `","type":"message","role":"assistant","model":`...)
	b = appendString(b, r.echo)
	b = append(b, `,"content":[`...)
	b = append(b, out.b...)
	b = append(b, "],"...)
	b = m.final(b)
	b = append(b, `,"usage":`...)
	b = m.usage.json(b)
	return append(b, '}'), m.usage, nil
}

// Whole diz, pelo começo de uma resposta, se ela vem inteira (JSON, ou uma página HTML) e não em SSE.
// O Content-Type não basta: há servidor que o manda errado.
func Whole(start []byte) bool {
	start = bytes.TrimLeft(start, " \t\r\n")
	return len(start) > 0 && (start[0] == '{' || start[0] == '[' || start[0] == '<')
}

// whole passa uma resposta inteira pela machine.
func (r *Request) whole(m *machine, body []byte) *Error {
	broken := &Error{Kind: KindServer, Status: 502, Type: "api_error", Message: "the provider's answer is not in the expected format"}
	if r.o.API == Chat {
		var c chatChunk
		if json.Unmarshal(body, &c) != nil {
			return broken
		}
		if len(c.Error) > 0 && string(c.Error) != "null" {
			return classify(0, nil, readError(body))
		}
		if len(c.Choices) == 0 {
			return broken
		}
		reason, bad := chatReason(m.chat(&c))
		if bad != nil {
			return bad
		}
		return m.end(reason)
	}
	var x struct {
		outResponse
		Output []outItem `json:"output"`
	}
	if json.Unmarshal(body, &x) != nil || x.Status == "" && x.Output == nil && x.Error == nil {
		return broken
	}
	if x.Status == "" && x.Error != nil {
		x.Status = "failed"
	}
	for i := range x.Output {
		m.itemDone(i, &x.Output[i])
	}
	return m.response(&x.outResponse)
}
