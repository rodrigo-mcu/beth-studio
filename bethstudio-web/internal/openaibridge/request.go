package openaibridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Request é um pedido pronto para o provedor, com o que a volta precisa saber.
type Request struct {
	Path    string // depois de /v1; use URL(base, Path)
	Body    []byte
	Stream  bool
	Dropped []string // o que não tem equivalente e ficou de fora, sem conteúdo; para diagnóstico

	o     Options
	echo  string
	names map[string]string // nome encurtado -> o que o Claude conhece
	stop  []string
	think bool // o Claude pediu raciocínio e aceita blocos thinking
}

type inRequest struct {
	Model      string            `json:"model"`
	System     json.RawMessage   `json:"system"`
	Messages   []inMessage       `json:"messages"`
	Tools      []json.RawMessage `json:"tools"`
	ToolChoice *struct {
		Type     string `json:"type"`
		Name     string `json:"name"`
		OneAtime bool   `json:"disable_parallel_tool_use"`
	} `json:"tool_choice"`
	MaxTokens   int             `json:"max_tokens"`
	Stop        []string        `json:"stop_sequences"`
	Stream      bool            `json:"stream"`
	Temperature *float64        `json:"temperature"`
	TopP        *float64        `json:"top_p"`
	TopK        json.RawMessage `json:"top_k"`
	Thinking    *struct {
		Type    string `json:"type"`
		Budget  int    `json:"budget_tokens"`
		Display string `json:"display"`
	} `json:"thinking"`
	Output *struct {
		Effort string          `json:"effort"`
		Format json.RawMessage `json:"format"`
	} `json:"output_config"`
	Format   json.RawMessage `json:"output_format"`
	Metadata struct {
		User string `json:"user_id"`
	} `json:"metadata"`
	Context    json.RawMessage `json:"context_management"`
	MCP        json.RawMessage `json:"mcp_servers"`
	Container  json.RawMessage `json:"container"`
	Safeguards json.RawMessage `json:"safeguards"`
}

type inMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Output  *struct {
		Effort string `json:"effort"`
	} `json:"output_config"` // só nas mensagens system
}

// inBlock guarda os textos como vieram no JSON: são copiados sem decodificar, e o que é igual no
// pedido seguinte continua igual, como o cache do provedor precisa.
type inBlock struct {
	Type      string          `json:"type"`
	Text      json.RawMessage `json:"text"`
	Thinking  json.RawMessage `json:"thinking"`
	Signature string          `json:"signature"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	ToolName  string          `json:"tool_name"`
	Title     string          `json:"title"`
	Context   json.RawMessage `json:"context"`
	Tool      json.RawMessage `json:"tool"`   // tool_addition e tool_removal
	Source    json.RawMessage `json:"source"` // objeto; em search_result, um texto
}

type inSource struct {
	Type  string          `json:"type"`
	Media string          `json:"media_type"`
	Data  json.RawMessage `json:"data"`
	URL   string          `json:"url"`
}

type inTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description json.RawMessage `json:"description"`
	Schema      json.RawMessage `json:"input_schema"`
	Defer       bool            `json:"defer_loading"`
}

const (
	// thinkRoom: sem raciocínio pedido, max_tokens do Claude é só o texto visível; na OpenAI o
	// raciocínio que o modelo faz mesmo assim gasta do mesmo limite.
	thinkRoom = 4096
	minOutput = 16 // o menor max_output_tokens aceito
)

type converter struct {
	*Request
	in      *inRequest
	turns   []turn
	model   string
	version int
	reasons bool
	count   bool
	b       []byte

	first   bool // a lista atual está vazia
	user    bool // Responses: uma mensagem user está aberta
	parts   [][]byte
	pending []string // chamadas ainda sem resultado, em ordem
	later   []piece  // SubQ: o que espera os resultados das ferramentas para entrar
	turn    int      // a última mensagem da pessoa; o raciocínio do Chat só volta depois dela
	effort  string
	update  string // esforço que começa neste turno, ainda não escrito

	tools  map[string]*tool
	order  []*tool
	server map[string]string // ferramentas que rodam na Anthropic: nome -> tipo
	loaded [][]byte          // definições a escrever como additional_tools no fim do turno
}

// turn junta as mensagens seguidas do mesmo papel, como a Anthropic faz. Sem isso, o resultado de
// uma chamada feita em duas mensagens pareceria faltar.
type turn struct {
	role   string
	l      []inBlock
	effort string // system: o que a mensagem pede; user: o que passa a valer nela
}

// tool é uma ferramenta e o que o histórico fez com ela.
type tool struct {
	name string
	def  []byte // a que vai em tools
	last []byte // a que vale agora
	wait bool   // adiada: o modelo ainda não a conhece
	late bool   // entrou por additional_tools; não vai em tools
	out  bool   // retirada por tool_removal
}

// Convert traduz um pedido de POST /v1/messages. O erro, se houver, é para o Claude como está.
func Convert(body []byte, o Options) (*Request, *Error) { return convert(body, o, false) }

// ConvertCount traduz um pedido de POST /v1/messages/count_tokens para POST /v1/responses/input_tokens,
// que só a Responses tem. No Chat, e onde esse endereço não existir, use EstimateTokens.
func ConvertCount(body []byte, o Options) (*Request, *Error) {
	if o.API != Responses || o.Server == ServerSubQ {
		return nil, &Error{Kind: KindEndpoint, Status: 404, Type: "not_found_error", Message: "this provider has no token counting", NoRetry: true}
	}
	return convert(body, o, true)
}

func convert(body []byte, o Options, count bool) (*Request, *Error) {
	var in inRequest
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, badRequest("the request is not valid: " + err.Error())
	}
	c := &converter{Request: &Request{Path: o.API.path(), Stream: in.Stream, o: o, names: map[string]string{}}, in: &in, count: count}
	if c.model = o.Model; c.model == "" {
		c.model = in.Model
	}
	if c.echo = o.Echo; c.echo == "" {
		c.echo = in.Model
	}
	if c.model == "" {
		return nil, badRequest("model: Field required")
	}
	c.version = gptVersion(c.model)
	c.reasons = o.reasons(c.model)
	if c.subq() {
		c.version, c.reasons = 0, true
	}
	c.think = in.Thinking != nil && in.Thinking.Type != "disabled"
	for _, s := range in.Stop {
		if s != "" {
			c.stop = append(c.stop, s)
		}
	}
	if count {
		c.Path, c.Stream = "/responses/input_tokens", false
	}
	if in.Output != nil {
		c.effort = in.Output.Effort
	}
	if err := c.readTurns(); err != nil {
		return nil, err
	}
	c.note("top_k", in.TopK)
	c.note("context_management", in.Context)
	c.note("mcp_servers", in.MCP)
	c.note("container", in.Container)
	c.note("safeguards", in.Safeguards)

	c.b = make([]byte, 0, len(body)+len(body)/16+4096)
	c.b = append(c.b, `{"model":`...)
	c.b = appendString(c.b, c.model)
	if err := c.readTools(); err != nil {
		return nil, err
	}
	if err := c.writeMessages(); err != nil {
		return nil, err
	}
	if err := c.writeTools(); err != nil { // depois das mensagens, que podem pôr e tirar ferramentas
		return nil, err
	}
	c.settings()
	c.b = append(c.b, '}')
	c.Body = c.b
	return c.Request, nil
}

func (c *converter) note(name string, raw json.RawMessage) {
	if len(raw) > 0 && string(raw) != "null" {
		c.drop(name)
	}
}

func (c *converter) drop(name string) {
	if !slices.Contains(c.Dropped, name) {
		c.Dropped = append(c.Dropped, name)
	}
}

func (c *converter) key(name string) {
	c.b = append(c.b, ',', '"')
	c.b = append(c.b, name...)
	c.b = append(c.b, '"', ':')
}

// readTurns lê as mensagens e acha onde cada mudança de esforço começa a valer.
func (c *converter) readTurns() *Error {
	for i, m := range c.in.Messages {
		at := "messages." + strconv.Itoa(i)
		l, ok := blocks(m.Content)
		if !ok {
			return badRequest(at + ".content: not valid")
		}
		t := turn{role: m.Role, l: l}
		switch m.Role {
		case "system", "developer":
			t.role = "system"
			if m.Output != nil {
				t.effort = m.Output.Effort
			}
		case "user", "assistant":
			if n := len(c.turns); n > 0 && c.turns[n-1].role == m.Role {
				c.turns[n-1].l = append(c.turns[n-1].l, l...)
				continue
			}
		default:
			return badRequest(at + ": unexpected role")
		}
		c.turns = append(c.turns, t)
	}
	// o esforço vale na mensagem da pessoa logo antes do aviso; se não houver, na próxima
	last, next, now := -1, "", c.effort
	for i := range c.turns {
		t := &c.turns[i]
		if t.role == "system" {
			switch {
			case t.effort == "":
			case last >= 0 && fresh(c.turns[last]):
				c.turns[last].effort, now = t.effort, t.effort
			default:
				next = t.effort
			}
			continue
		}
		last = i
		if t.role == "user" && !hasResult(t.l) {
			c.turn = i
		}
		if next != "" && fresh(*t) {
			t.effort, now, next = next, next, ""
		}
	}
	if !c.updates() {
		c.effort = now
	}
	return nil
}

// updates: o modelo aceita mudar o esforço no meio da conversa sem perder o cache.
func (c *converter) updates() bool { return c.o.API == Responses && c.reasons && c.version >= 600 }

// fresh: a pessoa disse algo novo; só resultado de ferramenta não conta.
func fresh(t turn) bool {
	return t.role == "user" && slices.ContainsFunc(t.l, func(b inBlock) bool { return b.Type != "tool_result" })
}

// hasResult: o texto ao lado de um resultado é lembrete do Claude Code.
func hasResult(l []inBlock) bool {
	return slices.ContainsFunc(l, func(b inBlock) bool { return b.Type == "tool_result" })
}

// --- ajustes ----------------------------------------------------------------------------

func (c *converter) settings() {
	in, chat := c.in, c.o.API == Chat
	c.format()
	if c.reasons {
		effort := c.effort
		if effort == "" && in.Thinking != nil {
			switch b := in.Thinking.Budget; {
			case !c.think:
				effort = "low" // "none" é recusado por vários modelos atuais
			case b == 0:
			case b < 4096:
				effort = "low"
			case b < 16384:
				effort = "medium"
			default:
				effort = "high"
			}
		}
		if chat && effort == "max" {
			effort = "xhigh" // o maior que o Chat aceita
		}
		if c.subq() {
			effort = subqEffort(effort, c.think)
		}
		summary := c.think && !c.o.NoSummary && !c.subq() && in.Thinking.Display == "summarized"
		switch {
		case chat && effort != "":
			c.key("reasoning_effort")
			c.b = appendString(c.b, effort)
		case !chat && (effort != "" || summary):
			c.key("reasoning")
			c.b = append(c.b, '{')
			if effort != "" {
				c.b = append(c.b, `"effort":`...)
				c.b = appendString(c.b, effort)
			}
			if summary {
				if effort != "" {
					c.b = append(c.b, ',')
				}
				c.b = append(c.b, `"summary":"auto"`...)
			}
			c.b = append(c.b, '}')
		}
	}
	if c.count {
		return
	}
	if n := in.MaxTokens; n > 0 {
		switch {
		case !c.reasons || c.think:
		case c.subq():
			n += subqRoom
		default:
			n += thinkRoom
		}
		n = max(n, minOutput)
		if c.o.MaxOutput > 0 {
			n = min(n, c.o.MaxOutput)
		}
		switch {
		case !chat:
			c.key("max_output_tokens")
		case c.o.Official:
			c.key("max_completion_tokens")
		default:
			c.key("max_tokens")
		}
		c.b = strconv.AppendInt(c.b, int64(n), 10)
	}
	// um modelo que raciocina recusa temperature e top_p
	for _, x := range []struct {
		name string
		v    *float64
	}{{"temperature", in.Temperature}, {"top_p", in.TopP}} {
		switch {
		case x.v == nil:
		case c.reasons:
			if *x.v != 1 {
				c.drop(x.name)
			}
		default:
			c.key(x.name)
			c.b = strconv.AppendFloat(c.b, *x.v, 'g', -1, 64)
		}
	}
	if !chat || c.o.Official {
		c.key("store")
		c.b = append(c.b, "false"...)
	}
	if !chat {
		if c.reasons && !c.subq() {
			c.key("include")
			c.b = append(c.b, `["reasoning.encrypted_content"]`...)
		}
		// só ajuda antes do gpt-5.6; dele em diante, separaria o cache de cada conversa
		if in.Metadata.User != "" && (c.version > 0 && c.version < 506 || c.subq()) {
			h := sha256.Sum256([]byte("beth-cache|" + in.Metadata.User))
			c.key("prompt_cache_key")
			c.b = appendString(c.b, hex.EncodeToString(h[:16]))
		}
	}
	if c.Stream {
		c.key("stream")
		c.b = append(c.b, "true"...)
		if chat {
			c.key("stream_options")
			c.b = append(c.b, `{"include_usage":true}`...)
		}
	}
}

func (c *converter) format() {
	raw := c.in.Format
	if c.in.Output != nil && len(c.in.Output.Format) > 0 {
		raw = c.in.Output.Format
	}
	var f struct {
		Type   string          `json:"type"`
		Schema json.RawMessage `json:"schema"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil || f.Type != "json_schema" || len(f.Schema) == 0 {
		return
	}
	// strict exigiria todos os campos obrigatórios; o esquema do Claude pode não ser assim
	if c.o.API == Chat {
		c.key("response_format")
		c.b = append(c.b, `{"type":"json_schema","json_schema":{"name":"answer","strict":false,"schema":`...)
		c.b = append(c.b, f.Schema...)
		c.b = append(c.b, "}}"...)
		return
	}
	c.key("text")
	c.b = append(c.b, `{"format":{"type":"json_schema","name":"answer","strict":false,"schema":`...)
	c.b = append(c.b, f.Schema...)
	c.b = append(c.b, "}}"...)
}

// --- ferramentas ------------------------------------------------------------------------

// appends: a ferramenta pode entrar no meio do input, sem mexer em tools e no cache.
func (c *converter) appends() bool {
	return c.o.API == Responses && !c.subq() && (c.o.AppendTool || c.version >= 504)
}

func serverTool(typ string) *Error {
	return badRequest("tools: " + typ + " runs on Anthropic's servers and this provider does not have it")
}

func (c *converter) readTools() *Error {
	c.tools, c.server = map[string]*tool{}, map[string]string{}
	server := ""
	for _, raw := range c.in.Tools {
		var t inTool
		if json.Unmarshal(raw, &t) != nil {
			return badRequest("tools: a tool definition is not valid")
		}
		if !c.declare(t, false) {
			server = t.Type
		}
	}
	if server != "" && len(c.order) == 0 && !c.count {
		return serverTool(server) // sem isto o modelo responderia de memória como se tivesse pesquisado
	}
	return nil
}

// declare registra uma ferramenta; false = ela roda na Anthropic. late: veio no meio da conversa.
func (c *converter) declare(t inTool, late bool) bool {
	if t.Type != "" && t.Type != "custom" {
		c.server[t.Name] = t.Type
		c.drop("tool " + t.Type)
		return false
	}
	def := c.toolDef(t)
	x := c.tools[t.Name]
	known := x != nil
	if !known {
		x = &tool{name: t.Name, def: def}
		c.tools[t.Name], c.order = x, append(c.order, x)
	}
	same := bytes.Equal(x.last, def)
	x.last, x.out = def, false
	switch {
	case t.Defer && !known && c.o.AppendTool && c.appends():
		x.wait = true
	case same && !x.wait:
	case late && c.appends():
		x.late = x.late || !known || x.wait
		x.wait = false
		c.loaded = append(c.loaded, def)
	default:
		x.def, x.wait = def, false
	}
	return true
}

// load apresenta ao modelo uma ferramenta adiada.
func (c *converter) load(x *tool) {
	if x.wait {
		x.wait, x.late = false, true
		c.loaded = append(c.loaded, x.last)
	}
}

// change trata tool_addition e tool_removal.
func (c *converter) change(b inBlock) {
	var ref struct {
		Type       string          `json:"type"`
		Name       string          `json:"name"`
		Definition json.RawMessage `json:"definition"`
	}
	_ = json.Unmarshal(b.Tool, &ref)
	if b.Type == "tool_addition" && ref.Type == "tool_definition" {
		var t inTool
		if json.Unmarshal(ref.Definition, &t) != nil || t.Name == "" && (t.Type == "" || t.Type == "custom") {
			c.drop(b.Type)
			return
		}
		c.declare(t, true)
		return
	}
	x := c.tools[ref.Name]
	switch {
	case x == nil || ref.Type != "tool_reference": // da Anthropic, de um servidor MCP dela ou não declarada
		c.drop(b.Type + " " + ref.Type)
	case b.Type == "tool_removal":
		x.out = true
	default:
		x.out = false
		c.load(x)
	}
}

// flushLoaded escreve as ferramentas que entraram neste turno.
func (c *converter) flushLoaded() {
	if len(c.loaded) == 0 {
		return
	}
	c.item()
	c.b = append(c.b, `{"type":"additional_tools","role":"developer","tools":`...)
	c.list(c.loaded)
	c.b = append(c.b, '}')
	c.loaded = nil
}

func (c *converter) list(l [][]byte) {
	c.b = append(c.b, '[')
	for i, d := range l {
		if i > 0 {
			c.b = append(c.b, ',')
		}
		c.b = append(c.b, d...)
	}
	c.b = append(c.b, ']')
}

func (c *converter) writeTools() *Error {
	ch, chat := c.in.ToolChoice, c.o.API == Chat
	if ch != nil && ch.Type == "tool" && !c.count {
		x := c.tools[ch.Name]
		switch {
		case x == nil && c.server[ch.Name] != "":
			return serverTool(c.server[ch.Name])
		case x == nil || x.out:
			return badRequest("tool_choice: the tool " + ch.Name + " is not available")
		}
		x.wait = false // escolhida antes de carregada: vai em tools
	}
	// allowed_tools tira a ferramenta sem mexer em tools, que é o começo do cache. Os servidores
	// compatíveis com o Chat podem não conhecê-lo: neles, ela sai da lista.
	keep := (!chat || c.o.Official) && !c.subq()
	limited := false
	var defs, names [][]byte
	for _, x := range c.order {
		if x.wait {
			continue
		}
		if !x.late && (keep || !x.out) {
			defs = append(defs, x.def)
		}
		if x.out {
			limited = keep
		} else {
			names = append(names, c.toolRef(x.name))
		}
	}
	if len(defs) > 0 {
		c.key("tools")
		c.list(defs)
	}
	mode := ""
	if ch != nil {
		if mode = map[string]string{"any": "required", "none": "none", "tool": "tool"}[ch.Type]; mode == "" {
			mode = "auto"
		}
	}
	if len(names) == 0 {
		if mode == "required" && !c.count {
			return badRequest("tool_choice: any needs at least one available tool")
		}
		if limited {
			c.key("tool_choice")
			c.b = append(c.b, `"none"`...)
		}
		return nil
	}
	if c.subq() && (mode == "tool" || mode == "required") {
		mode = "auto" // subqForce pede em texto
	}
	switch {
	case mode == "tool":
		if x := c.tools[ch.Name]; x != nil && !x.out && !x.wait { // na contagem pode faltar
			c.key("tool_choice")
			c.b = append(c.b, c.toolRef(ch.Name)...)
		}
	case limited && mode != "none":
		if mode == "" {
			mode = "auto"
		}
		c.key("tool_choice")
		c.b = append(c.b, `{"type":"allowed_tools",`...)
		if chat {
			c.b = append(c.b, `"allowed_tools":{`...)
		}
		c.b = append(c.b, `"mode":"`+mode+`","tools":`...)
		c.list(names)
		c.b = append(c.b, '}')
		if chat {
			c.b = append(c.b, '}')
		}
	case mode != "":
		c.key("tool_choice")
		c.b = appendString(c.b, mode)
	}
	switch {
	case ch == nil || !ch.OneAtime:
	case c.subq():
		c.drop("disable_parallel_tool_use")
	default:
		c.key("parallel_tool_calls")
		c.b = append(c.b, "false"...)
	}
	return nil
}

// toolRef cita uma ferramenta em tool_choice.
func (c *converter) toolRef(name string) []byte {
	b := []byte(`{"type":"function",`)
	if c.o.API == Chat {
		b = append(b, `"function":{`...)
	}
	b = appendString(append(b, `"name":`...), c.toolName(name))
	if c.o.API == Chat {
		b = append(b, '}')
	}
	return append(b, '}')
}

func (c *converter) toolDef(t inTool) []byte {
	b := []byte(`{"type":"function",`)
	if c.o.API == Chat {
		b = append(b, `"function":{`...)
	}
	b = append(b, `"name":`...)
	b = appendString(b, c.toolName(t.Name))
	if isString(t.Description) {
		b = append(b, `,"description":`...)
		b = append(b, t.Description...)
	}
	b = append(b, `,"parameters":`...)
	b = append(b, toolSchema(t.Schema)...)
	if c.o.API == Chat {
		return append(b, "}}"...)
	}
	return append(b, `,"strict":false}`...) // sem isto a Responses tenta o modo estrito sozinha
}

// toolSchema: a OpenAI quer um objeto com properties e sem combinações na raiz. Tirá-las só deixa o
// esquema mais largo: quem confere a entrada é o Claude Code.
func toolSchema(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	changed := false
	for _, k := range []string{"anyOf", "oneOf", "allOf", "not", "enum"} {
		if _, has := m[k]; has {
			delete(m, k)
			changed = true
		}
	}
	if string(m["type"]) != `"object"` {
		m["type"], changed = json.RawMessage(`"object"`), true
	}
	if p := m["properties"]; len(p) == 0 || p[0] != '{' {
		m["properties"], changed = json.RawMessage(`{}`), true
	}
	if !changed {
		return raw
	}
	b, err := json.Marshal(m) // chaves em ordem: o mesmo esquema dá sempre os mesmos bytes
	if err != nil {
		return raw
	}
	return b
}

// toolName encurta, sempre do mesmo jeito, o nome que passa do limite, e lembra o original.
func (c *converter) toolName(name string) string {
	most := 128
	if c.o.API == Chat {
		most = 64
	}
	if len(name) <= most && goodID.MatchString(name) {
		return name
	}
	h := sha256.Sum256([]byte(name))
	clean := []byte(name[:min(len(name), most-9)])
	for i, x := range clean {
		if !(x >= 'a' && x <= 'z' || x >= 'A' && x <= 'Z' || x >= '0' && x <= '9' || x == '_' || x == '-') {
			clean[i] = '_'
		}
	}
	short := string(clean) + "_" + hex.EncodeToString(h[:4])
	c.names[short] = name
	return short
}

// --- mensagens --------------------------------------------------------------------------

func isString(raw json.RawMessage) bool { return len(raw) >= 2 && raw[0] == '"' }

// filled: uma string JSON com algum texto.
func filled(raw json.RawMessage) bool { return isString(raw) && len(raw) > 2 }

func quoted(s string) json.RawMessage { return appendString(nil, s) }

// blocks lê um content, que pode ser uma string ou uma lista.
func blocks(raw json.RawMessage) ([]inBlock, bool) {
	if isString(raw) {
		return []inBlock{{Type: "text", Text: raw}}, true
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	var l []inBlock
	return l, json.Unmarshal(raw, &l) == nil
}

func (c *converter) writeMessages() *Error {
	c.first = true
	chat := c.o.API == Chat
	sys, ok := blocks(c.in.System)
	if !ok {
		return badRequest("system: not valid")
	}
	if c.subq() {
		c.instructions(c.systemTexts(sys))
		sys = nil
	}
	if chat {
		c.key("messages")
	} else {
		c.key("input")
	}
	c.b = append(c.b, '[')
	c.system(sys, true)
	for i, t := range c.turns {
		switch t.role {
		case "system":
			c.system(t.l, false)
			if len(c.pending) == 0 {
				c.endLater()
			}
		case "assistant":
			c.settle()
			c.endUser()
			c.assistant(t.l, i > c.turn)
		case "user":
			if t.effort != "" && c.updates() {
				c.update = t.effort
			}
			if c.subq() {
				t.l = resultsFirst(t.l)
			}
			for _, b := range t.l {
				c.userBlock(b)
			}
			if !chat {
				c.endUser()
			}
		}
		c.flushLoaded()
	}
	c.settle()
	if c.subq() {
		c.subqForce()
	}
	c.endUser()
	c.b = append(c.b, ']')
	return nil
}

// endLater escreve o que esperava os resultados.
func (c *converter) endLater() {
	for _, p := range c.later {
		c.part(p.v, p.kind)
	}
	c.later = nil
}

func (c *converter) endUser() {
	c.endLater()
	c.flushUser()
}

func (c *converter) item() {
	if !c.first {
		c.b = append(c.b, ',')
	}
	c.first = false
}

// system: as instruções vão numa mensagem developer no começo do input, e não em instructions, que
// do gpt-6.2 em diante a OpenAI põe depois da conversa e cobra sem cache.
func (c *converter) system(l []inBlock, top bool) {
	texts := c.systemTexts(l)
	if len(texts) == 0 {
		return
	}
	if c.o.API == Chat || c.subq() {
		if !top { // muitos servidores só aceitam system na primeira posição
			for _, t := range texts {
				v := joinText("<system-reminder>\n", t, "\n</system-reminder>")
				if c.subq() {
					c.later = append(c.later, piece{v, "text"})
				} else {
					c.part(v, "text")
				}
			}
			return
		}
		c.item()
		c.b = append(c.b, `{"role":"system","content":`...)
		c.b = appendJoined(c.b, texts)
		c.b = append(c.b, '}')
		return
	}
	c.flushUser()
	c.item()
	c.b = append(c.b, `{"type":"message","role":"developer","content":[`...)
	for i, t := range texts {
		if i > 0 {
			c.b = append(c.b, ',')
		}
		c.b = append(c.b, `{"type":"input_text","text":`...)
		c.b = append(c.b, t...)
		c.b = append(c.b, '}')
	}
	c.b = append(c.b, "]}"...)
}

// systemTexts: os textos das instruções; as ferramentas que entram ou saem são anotadas.
func (c *converter) systemTexts(l []inBlock) (texts []json.RawMessage) {
	for _, b := range l {
		switch b.Type {
		case "text":
		case "tool_addition", "tool_removal":
			c.change(b)
			continue
		default:
			c.drop("system " + b.Type)
			continue
		}
		// a identificação do Claude Code só serve à Anthropic e muda a cada conversa
		if !filled(b.Text) || bytes.HasPrefix(b.Text, []byte(`"x-anthropic-billing-header:`)) {
			continue
		}
		texts = append(texts, b.Text)
	}
	return texts
}

func joinText(before string, raw json.RawMessage, after string) json.RawMessage {
	b := append(make([]byte, 0, len(raw)+len(before)+len(after)+8), '"')
	b = appendEscaped(b, before)
	b = append(b, raw[1:len(raw)-1]...)
	b = appendEscaped(b, after)
	return append(b, '"')
}

// appendJoined junta strings JSON numa só, sem decodificar.
func appendJoined(b []byte, l []json.RawMessage) []byte {
	b = append(b, '"')
	for i, t := range l {
		if i > 0 {
			b = append(b, `\n\n`...)
		}
		b = append(b, t[1:len(t)-1]...)
	}
	return append(b, '"')
}

// part acrescenta à mensagem da pessoa. kind text recebe uma string JSON; raw, a parte pronta.
func (c *converter) part(v json.RawMessage, kind string) {
	if c.o.API == Chat {
		if kind == "text" {
			v = append(append([]byte(`{"type":"text","text":`), v...), '}')
		}
		c.parts = append(c.parts, v)
		return
	}
	if !c.user {
		if c.update != "" { // entra antes da mensagem; o que veio antes continua no cache
			c.item()
			c.b = append(c.b, `{"type":"configuration_update","reasoning":{"effort":`...)
			c.b = appendString(c.b, c.update)
			c.b = append(c.b, "}}"...)
			c.update = ""
		}
		c.item()
		c.b = append(c.b, `{"type":"message","role":"user","content":[`...)
		c.user = true
	} else {
		c.b = append(c.b, ',')
	}
	if kind == "text" {
		c.b = append(c.b, `{"type":"input_text","text":`...)
		c.b = append(c.b, v...)
		c.b = append(c.b, '}')
		return
	}
	c.b = append(c.b, v...)
}

// flushUser fecha a mensagem da pessoa. No Chat ela junta tudo o que houve entre duas respostas,
// porque os resultados de ferramenta têm de vir logo depois da chamada.
func (c *converter) flushUser() {
	if c.user {
		c.b = append(c.b, "]}"...)
		c.user = false
	}
	if len(c.parts) == 0 {
		return
	}
	c.item()
	c.b = append(c.b, `{"role":"user","content":`...)
	const head = `{"type":"text","text":`
	var texts []json.RawMessage
	for _, p := range c.parts {
		if t, ok := bytes.CutPrefix(p, []byte(head)); ok {
			texts = append(texts, json.RawMessage(t[:len(t)-1]))
		}
	}
	if len(texts) == len(c.parts) { // há servidor que só aceita content como texto
		c.b = appendJoined(c.b, texts)
	} else {
		for i, p := range c.parts {
			c.b = append(c.b, "[,"[min(i, 1)])
			c.b = append(c.b, p...)
		}
		c.b = append(c.b, ']')
	}
	c.b = append(c.b, '}')
	c.parts = nil
}

func (c *converter) userBlock(b inBlock) {
	if b.Type != "tool_result" {
		for _, v := range c.pieces(b) {
			c.part(v.v, v.kind)
		}
		return
	}
	id := toOpenAIID(b.ToolUseID)
	l, ok := blocks(b.Content)
	if !ok {
		l = []inBlock{{Type: "text", Text: quoted("(unreadable result)")}}
	}
	var ps []piece
	for _, x := range l {
		if x.Type == "tool_reference" {
			if t := c.tools[x.ToolName]; t != nil {
				c.load(t)
			}
		}
		ps = append(ps, c.pieces(x)...)
	}
	if b.IsError { // a OpenAI não tem campo para isto
		ps = append([]piece{{quoted("[tool error]"), "text"}}, ps...)
	}
	i := slices.Index(c.pending, id)
	if i < 0 {
		// resultado sem chamada (histórico cortado): a OpenAI recusaria o pedido inteiro
		ps = append([]piece{{quoted("[result of an earlier tool call]"), "text"}}, ps...)
		if c.subq() {
			c.later = append(c.later, ps...)
			return
		}
		for _, p := range ps {
			c.part(p.v, p.kind)
		}
		return
	}
	c.pending = slices.Delete(c.pending, i, i+1)
	c.result(id, ps)
}

// result escreve o resultado de uma chamada.
func (c *converter) result(id string, ps []piece) {
	var texts []json.RawMessage
	for _, p := range ps {
		if p.kind == "text" {
			texts = append(texts, p.v)
		}
	}
	plain := len(texts) == len(ps)
	if len(ps) == 0 {
		texts = []json.RawMessage{quoted("(no output)")}
	}
	if !plain && (c.o.API == Chat || c.subq()) {
		// o resultado só leva texto: a imagem vai na mensagem seguinte
		texts = append(texts, quoted("(the image of this result is in the next message)"))
	}
	if c.subq() {
		for _, p := range ps {
			if p.kind != "text" {
				c.later = append(c.later, p)
			}
		}
		plain = true
	}
	if c.o.API == Chat {
		c.item()
		c.b = append(c.b, `{"role":"tool","tool_call_id":`...)
		c.b = appendString(c.b, id)
		c.b = append(c.b, `,"content":`...)
		c.b = appendJoined(c.b, texts)
		c.b = append(c.b, '}')
		for _, p := range ps {
			if p.kind != "text" {
				c.part(p.v, p.kind)
			}
		}
		return
	}
	c.flushUser()
	c.item()
	c.b = append(c.b, `{"type":"function_call_output","call_id":`...)
	c.b = appendString(c.b, id)
	c.b = append(c.b, `,"output":`...)
	if plain {
		c.b = appendJoined(c.b, texts)
	} else {
		for i, p := range ps {
			c.b = append(c.b, "[,"[min(i, 1)])
			if p.kind == "text" {
				c.b = append(c.b, `{"type":"input_text","text":`...)
				c.b = append(c.b, p.v...)
				c.b = append(c.b, '}')
			} else {
				c.b = append(c.b, p.v...)
			}
		}
		c.b = append(c.b, ']')
	}
	c.b = append(c.b, '}')
}

// settle responde às chamadas que ficaram sem resultado (a pessoa interrompeu): sem isso, erro 400.
func (c *converter) settle() {
	l := c.pending
	c.pending = nil
	for _, id := range l {
		c.result(id, []piece{{quoted("(interrupted: no result)"), "text"}})
	}
}

type piece struct {
	v    json.RawMessage
	kind string // text = string JSON; raw = a parte pronta
}

var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true}

// pieces converte um bloco de conteúdo. O que não tem equivalente vira um aviso em texto, para o
// modelo saber que havia algo ali.
func (c *converter) pieces(b inBlock) []piece {
	text := func(s string) []piece { return []piece{{quoted(s), "text"}} }
	switch b.Type {
	case "text":
		if !filled(b.Text) {
			return nil
		}
		return []piece{{b.Text, "text"}}
	case "tool_reference":
		return text("Tool loaded: " + b.ToolName)
	case "image", "document":
		var s inSource
		_ = json.Unmarshal(b.Source, &s)
		chat := c.o.API == Chat
		inline := s.Type == "base64" && filled(s.Data)
		if b.Type == "image" && c.inlineImage(s, inline) {
			var v []byte
			if chat {
				v = append(v, `{"type":"image_url","image_url":{"url":`...)
			} else {
				v = append(v, `{"type":"input_image","image_url":`...)
			}
			v = c.dataURL(v, s, inline)
			if chat {
				v = append(v, '}')
			}
			return []piece{{append(v, '}'), "raw"}}
		}
		if b.Type == "document" {
			about := aboutDocument(b)
			switch {
			case s.Type == "text" && filled(s.Data):
				return append(about, piece{s.Data, "text"})
			case s.Type == "content":
				var in struct {
					Content json.RawMessage `json:"content"`
				}
				_ = json.Unmarshal(b.Source, &in)
				return append(about, c.inner(in.Content)...)
			case !chat && inline && s.Media == "application/pdf":
				name := b.Title
				if name == "" {
					name = "document"
				}
				if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
					name += ".pdf" // sem a extensão a OpenAI pode não reconhecer o formato
				}
				v := appendString([]byte(`{"type":"input_file","filename":`), name)
				v = c.dataURL(append(v, `,"file_data":`...), s, true)
				return append(about, piece{append(v, '}'), "raw"})
			case !chat && !c.subq() && s.Type == "url" && s.URL != "":
				v := appendString([]byte(`{"type":"input_file","file_url":`), s.URL)
				return append(about, piece{append(v, '}'), "raw"})
			}
		}
		c.drop(b.Type + " " + s.Type)
		return text("[" + b.Type + " omitted: this provider does not accept it]")
	case "search_result":
		var src string
		_ = json.Unmarshal(b.Source, &src)
		return append(text("[search result] "+b.Title+" "+src), c.inner(b.Content)...)
	case "server_tool_use", "mcp_tool_use":
		return text("[" + b.Name + " was called on the previous provider: " + string(b.Input) + "]")
	case "thinking", "redacted_thinking":
		return nil
	}
	if strings.HasSuffix(b.Type, "_tool_result") {
		// o conteúdo cifrado só serve à Anthropic; fica o que dá para ler
		head := "[" + b.Type + "]"
		if b.IsError {
			head += " [tool error]"
		}
		return []piece{{appendJoined(nil, readable([]json.RawMessage{quoted(head)}, b.Content, 0)), "text"}}
	}
	c.drop("block " + b.Type)
	return nil
}

// aboutDocument: o título e o contexto que a pessoa deu ao documento.
func aboutDocument(b inBlock) (out []piece) {
	if b.Title != "" {
		out = append(out, piece{quoted("[document] " + b.Title), "text"})
	}
	if filled(b.Context) {
		out = append(out, piece{joinText("[document context] ", b.Context, ""), "text"})
	}
	return out
}

// readable junta os textos do resultado de uma ferramenta que rodou na Anthropic: busca, página lida,
// MCP ou execução de código.
func readable(out []json.RawMessage, raw json.RawMessage, depth int) []json.RawMessage {
	switch {
	case filled(raw):
		return append(out, raw)
	case depth > 4 || len(raw) == 0:
		return out
	case raw[0] == '[':
		var l []json.RawMessage
		_ = json.Unmarshal(raw, &l)
		for _, x := range l {
			out = readable(out, x, depth+1)
		}
		return out
	case raw[0] != '{':
		return out
	}
	var r struct {
		Title   json.RawMessage `json:"title"`
		URL     json.RawMessage `json:"url"`
		Text    json.RawMessage `json:"text"`
		Stdout  json.RawMessage `json:"stdout"`
		Stderr  json.RawMessage `json:"stderr"`
		Error   json.RawMessage `json:"error_code"`
		Content json.RawMessage `json:"content"`
		Source  json.RawMessage `json:"source"`
	}
	_ = json.Unmarshal(raw, &r)
	for _, x := range []json.RawMessage{r.Title, r.URL, r.Text, r.Stdout, r.Stderr, r.Error} {
		if filled(x) {
			out = append(out, x)
		}
	}
	var s inSource
	if json.Unmarshal(r.Source, &s) == nil && s.Type == "text" && filled(s.Data) {
		out = append(out, s.Data)
	}
	return readable(out, r.Content, depth+1)
}

func (c *converter) inner(raw json.RawMessage) (out []piece) {
	l, _ := blocks(raw)
	for _, x := range l {
		if x.Type == "text" || x.Type == "image" {
			out = append(out, c.pieces(x)...)
		}
	}
	return out
}

func (c *converter) dataURL(b []byte, s inSource, inline bool) []byte {
	if !inline {
		return appendString(b, s.URL)
	}
	b = slices.Grow(b, len(s.Data)+len(s.Media)+32)
	b = append(b, `"data:`...)
	b = append(b, s.Media...)
	b = append(b, ";base64,"...)
	return append(b, s.Data[1:]...)
}

// --- a resposta anterior do modelo --------------------------------------------------------

// noTail tira o raciocínio sem texto nem chamada depois dele: a resposta foi cortada ali, e a OpenAI
// recusa um raciocínio sozinho.
func (c *converter) noTail(l []inBlock) []inBlock {
	end := len(l)
	for ; end > 0; end-- {
		b := l[end-1]
		if b.Type == "tool_use" || slices.ContainsFunc(c.pieces(b), func(p piece) bool { return p.kind == "text" }) {
			break
		}
	}
	out := l[:end:end]
	for _, b := range l[end:] {
		if b.Type == "thinking" || b.Type == "redacted_thinking" {
			c.drop("thinking")
		} else {
			out = append(out, b)
		}
	}
	return out
}

func (c *converter) assistant(l []inBlock, current bool) {
	l = c.noTail(l)
	calls := 0
	for _, b := range l {
		if b.Type == "tool_use" {
			calls++
		}
	}
	origin := c.o.origin()
	if c.o.API == Chat {
		c.assistantChat(l, calls, origin, current)
		return
	}
	for _, b := range l {
		switch b.Type {
		case "thinking":
			s, ok := parseSignature(b.Signature, origin)
			if !ok || s.enc == "" || !c.reasons {
				if b.Signature != "" {
					c.drop("thinking")
				}
				continue
			}
			var t string
			_ = json.Unmarshal(b.Thinking, &t)
			if s.enc == openReasoning {
				c.writeOpenReasoning(s, t)
				continue
			}
			c.item()
			c.b = append(c.b, `{"type":"reasoning","id":`...)
			c.b = appendString(c.b, s.id)
			c.b = append(c.b, `,"summary":[`...)
			for i, p := range s.split(t) {
				if i > 0 {
					c.b = append(c.b, ',')
				}
				c.b = append(c.b, `{"type":"summary_text","text":`...)
				c.b = appendString(c.b, p)
				c.b = append(c.b, '}')
			}
			c.b = append(c.b, `],"encrypted_content":`...)
			c.b = appendString(c.b, s.enc)
			c.b = append(c.b, '}')
		case "redacted_thinking":
			c.drop("thinking")
		case "tool_use":
			calls--
			id := toOpenAIID(b.ID)
			c.pending = append(c.pending, id)
			c.item()
			c.b = append(c.b, `{"type":"function_call","call_id":`...)
			c.b = appendString(c.b, id)
			c.b = append(c.b, `,"name":`...)
			c.b = appendString(c.b, c.toolName(b.Name))
			c.b = append(c.b, `,"arguments":`...)
			c.b = appendString(c.b, arguments(b.Input))
			c.b = append(c.b, '}')
		default:
			for _, p := range c.pieces(b) {
				if p.kind != "text" {
					c.drop("assistant " + b.Type) // a OpenAI só aceita texto na voz do modelo
					continue
				}
				c.item()
				c.b = append(c.b, `{"type":"message","role":"assistant","content":`...)
				c.b = append(c.b, p.v...)
				if c.version >= 504 { // sem phase, um recado antes da ferramenta passa por resposta final
					if calls > 0 {
						c.b = append(c.b, `,"phase":"commentary"`...)
					} else {
						c.b = append(c.b, `,"phase":"final_answer"`...)
					}
				}
				c.b = append(c.b, '}')
			}
		}
	}
}

func (c *converter) assistantChat(l []inBlock, calls int, origin string, current bool) {
	var texts []json.RawMessage
	field := ""
	var think []json.RawMessage
	for _, b := range l {
		switch b.Type {
		case "tool_use":
		case "thinking":
			// quem raciocina no Chat pode exigir o texto de volta enquanto usa ferramentas
			if s, ok := parseSignature(b.Signature, origin); ok && current && filled(b.Thinking) {
				if s.field != "" {
					field, think = s.field, append(think, b.Thinking)
				}
			} else if !ok {
				c.drop("thinking")
			}
		default:
			for _, p := range c.pieces(b) {
				if p.kind == "text" {
					texts = append(texts, p.v)
				} else {
					c.drop("assistant " + b.Type)
				}
			}
		}
	}
	if len(texts) == 0 && calls == 0 {
		return
	}
	c.item()
	c.b = append(c.b, `{"role":"assistant","content":`...)
	if len(texts) == 0 {
		c.b = append(c.b, "null"...)
	} else {
		c.b = appendJoined(c.b, texts)
	}
	if field != "" {
		c.key(field)
		c.b = appendJoined(c.b, think)
	}
	if calls > 0 {
		c.key("tool_calls")
		n := 0
		for _, b := range l {
			if b.Type != "tool_use" {
				continue
			}
			id := toOpenAIID(b.ID)
			c.pending = append(c.pending, id)
			c.b = append(c.b, "[,"[min(n, 1)])
			n++
			c.b = append(c.b, `{"id":`...)
			c.b = appendString(c.b, id)
			c.b = append(c.b, `,"type":"function","function":{"name":`...)
			c.b = appendString(c.b, c.toolName(b.Name))
			c.b = append(c.b, `,"arguments":`...)
			c.b = appendString(c.b, arguments(b.Input))
			c.b = append(c.b, "}}"...)
		}
		c.b = append(c.b, ']')
	}
	c.b = append(c.b, '}')
}

func arguments(raw json.RawMessage) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return []byte("{}")
	}
	return raw
}

// StripReasoning tira de um pedido Messages os blocos thinking que vieram deste pacote. Um servidor
// da Anthropic recusaria a assinatura deles. Sem nenhum, devolve o mesmo corpo.
func StripReasoning(body []byte) []byte {
	if !bytes.Contains(body, []byte(`"`+sigMark)) {
		return body
	}
	var top map[string]json.RawMessage
	var msgs []json.RawMessage
	if json.Unmarshal(body, &top) != nil || json.Unmarshal(top["messages"], &msgs) != nil {
		return body
	}
	out, changed := []byte{'['}, false
	for _, m := range msgs {
		if bytes.Contains(m, []byte(`"`+sigMark)) {
			var f map[string]json.RawMessage
			var l, keep []json.RawMessage
			if json.Unmarshal(m, &f) == nil && json.Unmarshal(f["content"], &l) == nil {
				for _, b := range l {
					var x struct{ Type, Signature string }
					if json.Unmarshal(b, &x) != nil || x.Type != "thinking" || !strings.HasPrefix(x.Signature, sigMark) {
						keep = append(keep, b)
					}
				}
				if len(keep) == 0 && len(l) > 0 {
					changed = true
					continue // era só raciocínio
				}
				if len(keep) < len(l) {
					changed = true
					f["content"], _ = marshalRaw(keep)
					m, _ = marshalRaw(f)
				}
			}
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(out, m...)
	}
	if !changed { // a marca estava só num texto da conversa
		return body
	}
	// só a lista muda de bytes; o resto do corpo fica como estava
	i := bytes.Index(body, top["messages"])
	if i < 0 {
		return body
	}
	out = append(out, ']')
	return slices.Concat(body[:i], out, body[i+len(top["messages"]):])
}

func marshalRaw(v any) (json.RawMessage, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}
