package main

// transcript_claude.go — chat nativo (fase 1): decodifica o transcrito .jsonl do Claude Code
// (uma linha JSON por registro) e monta a conversa que a janela desenha. Só leitura: o agente
// continua no terminal. Ver docs/superpowers/specs/2026-12-04-chat-nativo-design.md.
//
// O conteúdo da conversa é privado: nada daqui vai para log (só contagens).

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	chatMaxLine     = 2 << 20 // linha maior que isto vira "(registro muito grande)"
	chatMaxText     = 64 << 10
	chatMaxThinking = 16 << 10
	chatMaxResult   = 8 << 10
	chatMaxInput    = 4 << 10
	chatMaxSummary  = 200
)

// claudeRec: um registro do .jsonl, já reduzido ao que a conversa usa.
type claudeRec struct {
	Seq       int64 // deslocamento da linha no arquivo (ordem estável, também para páginas antigas)
	UUID      string
	Parent    string
	Logical   string // logicalParentUuid (compact_boundary)
	Type      string // user | assistant | system | queue (transcript_queue.go) | other
	Sub       string // subtype de system; operação da fila
	TS        string
	Meta      bool
	Sidechain bool
	Summary   bool // isCompactSummary
	MsgID     string
	Stop      string
	Text      string // usuário: texto digitado
	Images    int
	Blocks    []claudeBlock
	DurMS     int64
	Model     string      // assistente: modelo da resposta
	Usage     claudeUsage // assistente: contagem de tokens da resposta (só números)
	Queued    bool        // usuário: mensagem lida da fila no meio do turno (transcript_queue.go)
	Source    string      // idem: uuid de origem
	Scheduled string      // assistente: prompt que o agente agendou (chave de queueKey)
}

// claudeUsage: os tokens que o Claude grava em message.usage. Só contagens, nunca conteúdo.
type claudeUsage struct {
	Input       int64
	CacheRead   int64
	CacheCreate int64
	Output      int64
	Window      int64 // só o Codex: a janela do modelo, dita por ele
}

type claudeBlock struct {
	Kind   string // text | thinking | tool_use | tool_result
	Text   string
	ToolID string
	Name   string
	Brief  string
	Input  string
	Err    bool
	Big    bool
}

// decodeStatus: o que aconteceu com a linha.
type decodeStatus int

const (
	decOK      decodeStatus = iota // registro útil (ou nó da cadeia)
	decIgnored                     // ruído conhecido, sem uuid
	decBad                         // não decodifica
	decTooBig                      // linha acima do limite
)

type rawBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type rawLine struct {
	Type              string          `json:"type"`
	UUID              string          `json:"uuid"`
	ParentUUID        *string         `json:"parentUuid"`
	LogicalParentUUID string          `json:"logicalParentUuid"`
	Timestamp         string          `json:"timestamp"`
	Subtype           string          `json:"subtype"`
	IsMeta            bool            `json:"isMeta"`
	IsSidechain       bool            `json:"isSidechain"`
	IsCompactSummary  bool            `json:"isCompactSummary"`
	DurationMs        int64           `json:"durationMs"`
	Attachment        json.RawMessage `json:"attachment"`
	Message           struct {
		ID         string          `json:"id"`
		Role       string          `json:"role"`
		StopReason *string         `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
		Model      string          `json:"model"`
		Usage      *struct {
			Input       int64 `json:"input_tokens"`
			CacheRead   int64 `json:"cache_read_input_tokens"`
			CacheCreate int64 `json:"cache_creation_input_tokens"`
			Output      int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

func clipRunes(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…", true
}

// flattenResult: conteúdo de tool_result (string ou lista de blocos) em texto.
func flattenResult(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	if raw[0] == '"' {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	}
	var blocks []rawBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			parts = append(parts, "[imagem]")
		}
	}
	return strings.Join(parts, "\n")
}

// toolBrief: uma linha para o item da ferramenta (comando, arquivo, padrão...).
func toolBrief(input json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	for _, k := range []string{"command", "file_path", "path", "pattern", "url", "query", "description", "prompt", "skill"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			s = strings.Join(strings.Fields(s), " ")
			s, _ = clipRunes(s, chatMaxSummary)
			return s
		}
	}
	return ""
}

// cleanUserText: o texto de comando de barra vira "/comando args" e o texto colado perde as
// marcas do Claude (transcript_pasted.go); o resto fica como está.
func cleanUserText(s string) string {
	if t := unwrapPasted(s); t != s {
		return t
	}
	if i := strings.Index(s, "<command-name>"); i >= 0 {
		name := between(s, "<command-name>", "</command-name>")
		args := between(s, "<command-args>", "</command-args>")
		return strings.TrimSpace(name + " " + args)
	}
	return s
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	j := strings.Index(s, b)
	if j < 0 {
		return ""
	}
	return s[:j]
}

// decodeClaudeLine decodifica uma linha. seq é o deslocamento dela no arquivo.
func decodeClaudeLine(line []byte, seq int64) (claudeRec, decodeStatus) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return claudeRec{}, decIgnored
	}
	if len(line) > chatMaxLine {
		return claudeRec{}, decTooBig
	}
	var v rawLine
	if err := json.Unmarshal(line, &v); err != nil {
		return claudeRec{}, decBad
	}
	rec := claudeRec{Seq: seq, UUID: v.UUID, Logical: v.LogicalParentUUID, TS: v.Timestamp, Sub: v.Subtype,
		Meta: v.IsMeta, Sidechain: v.IsSidechain, Summary: v.IsCompactSummary, DurMS: v.DurationMs}
	if v.ParentUUID != nil {
		rec.Parent = *v.ParentUUID
	}
	switch v.Type {
	case "user", "assistant", "system":
		rec.Type = v.Type
	default:
		if v.Type == "queue-operation" {
			return decodeQueueOp(line, rec)
		}
		// ruído sem uuid (file-history-snapshot, ai-title...) fica de fora; o que
		// tem uuid (attachment...) entra só como nó, para a cadeia parentUuid não quebrar
		if v.UUID == "" {
			return claudeRec{}, decIgnored
		}
		rec.Type = "other"
		if v.Type == "attachment" {
			decodeQueuedCommand(&rec, v.Attachment) // mensagem da pessoa lida da fila
		}
		return rec, decOK
	}
	if v.UUID == "" && rec.Type != "system" {
		return claudeRec{}, decIgnored
	}
	if rec.Type == "system" {
		return rec, decOK
	}
	rec.MsgID = v.Message.ID
	if rec.Type == "assistant" {
		rec.Model = v.Message.Model
		if u := v.Message.Usage; u != nil {
			rec.Usage = claudeUsage{Input: u.Input, CacheRead: u.CacheRead, CacheCreate: u.CacheCreate, Output: u.Output}
		}
	}
	if v.Message.StopReason != nil {
		rec.Stop = *v.Message.StopReason
	}
	content := bytes.TrimSpace(v.Message.Content)
	if len(content) == 0 {
		return rec, decOK
	}
	if content[0] == '"' {
		var s string
		_ = json.Unmarshal(content, &s)
		rec.Text, _ = clipRunes(cleanUserText(s), chatMaxText)
		return rec, decOK
	}
	var blocks []rawBlock
	if json.Unmarshal(content, &blocks) != nil {
		return rec, decOK
	}
	var texts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if rec.Type == "user" {
				texts = append(texts, b.Text)
			} else if strings.TrimSpace(b.Text) != "" {
				t, _ := clipRunes(b.Text, chatMaxText)
				rec.Blocks = append(rec.Blocks, claudeBlock{Kind: "text", Text: t})
			}
		case "image":
			rec.Images++
		case "thinking":
			if strings.TrimSpace(b.Thinking) != "" {
				t, _ := clipRunes(b.Thinking, chatMaxThinking)
				rec.Blocks = append(rec.Blocks, claudeBlock{Kind: "thinking", Text: t})
			}
		case "tool_use":
			if k := scheduledPrompt(b.Name, b.Input); k != "" {
				rec.Scheduled = k
			}
			in, _ := clipRunes(string(b.Input), chatMaxInput)
			rec.Blocks = append(rec.Blocks, claudeBlock{Kind: "tool_use", ToolID: b.ID, Name: b.Name, Brief: toolBrief(b.Input), Input: in})
		case "tool_result":
			txt, big := clipRunes(flattenResult(b.Content), chatMaxResult)
			rec.Blocks = append(rec.Blocks, claudeBlock{Kind: "tool_result", ToolID: b.ToolUseID, Text: txt, Err: b.IsError, Big: big})
		}
	}
	if rec.Type == "user" && len(texts) > 0 {
		rec.Text, _ = clipRunes(cleanUserText(strings.Join(texts, "\n")), chatMaxText)
	}
	return rec, decOK
}

// ---- montagem da conversa ----------------------------------------------------------

// chatBlock: um bloco do item do agente, como a janela recebe.
type chatBlock struct {
	Kind    string `json:"kind"` // text | thinking | tool
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Brief   string `json:"brief,omitempty"`
	Input   string `json:"input,omitempty"`
	Result  string `json:"result,omitempty"`
	HasRes  bool   `json:"has_result,omitempty"`
	Err     bool   `json:"err,omitempty"`
	Big     bool   `json:"big,omitempty"`
	Pending bool   `json:"pending,omitempty"`
	toolID  string
}

// chatItem: uma mensagem do chat. ID estável (message.id ou uuid); Seq ordena.
type chatItem struct {
	ID     string      `json:"id"`
	Seq    int64       `json:"seq"`
	Kind   string      `json:"kind"` // user | assistant | separator
	Text   string      `json:"text,omitempty"`
	Detail string      `json:"detail,omitempty"` // separador: resumo da compactação
	Images int         `json:"images,omitempty"`
	TS     string      `json:"ts,omitempty"`
	Done   bool        `json:"done,omitempty"` // assistente: terminou a resposta
	Blocks []chatBlock `json:"blocks,omitempty"`
	Rev    int64       `json:"rev"`
}

type chatBuildOpts struct{ Internal bool }

// chatBuild monta os itens e a fase ("busy" | "ready" | "") do agente a partir dos registros
// (em ordem de arquivo). Segue só o caminho do último registro (parentUuid), então um rewind
// ou galho abandonado não aparece misturado.
func chatBuild(recs []claudeRec, o chatBuildOpts) ([]chatItem, string) {
	path := chatLeafPath(recs)
	var items []chatItem
	msgIdx := map[string]int{}
	toolAt := map[string][2]int{}
	phase := ""
	seen := map[string]bool{} // mensagem lida da fila nunca repete a comum (mesmo uuid de origem)
	for _, r := range path {
		if r.Type == "user" && !r.Queued {
			seen[r.UUID] = true
		}
	}
	for _, r := range path {
		if r.Sidechain {
			continue
		}
		if r.Source != "" {
			if seen[r.Source] {
				continue
			}
			seen[r.Source] = true
		}
		switch r.Type {
		case "user":
			if r.Summary {
				detail, _ := clipRunes(r.Text, chatMaxResult)
				if n := len(items); n > 0 && items[n-1].Kind == "separator" && items[n-1].Detail == "" {
					items[n-1].Detail = detail
				} else {
					items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "separator", Text: "Conversa compactada", Detail: detail, TS: r.TS})
				}
				continue
			}
			if r.Meta {
				continue
			}
			attached := false
			for _, b := range r.Blocks {
				if b.Kind != "tool_result" {
					continue
				}
				attached = true
				if at, ok := toolAt[b.ToolID]; ok {
					blk := &items[at[0]].Blocks[at[1]]
					blk.Result, blk.HasRes, blk.Err, blk.Big, blk.Pending = b.Text, true, b.Err, b.Big, false
				}
			}
			if attached && strings.TrimSpace(r.Text) == "" {
				phase = "busy"
				continue
			}
			txt := strings.TrimSpace(r.Text)
			if txt == "" && r.Images > 0 {
				txt = "[imagem]"
			}
			if txt == "" {
				continue
			}
			items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "user", Text: r.Text, Images: r.Images, TS: r.TS})
			if strings.HasPrefix(txt, "[Request interrupted by user") {
				phase = "ready"
			} else {
				phase = "busy"
			}
		case "assistant":
			id := r.MsgID
			if id == "" {
				id = r.UUID
			}
			idx, ok := msgIdx[id]
			if !ok {
				items = append(items, chatItem{ID: id, Seq: r.Seq, Kind: "assistant", TS: r.TS})
				idx = len(items) - 1
				msgIdx[id] = idx
			}
			it := &items[idx]
			for _, b := range r.Blocks {
				switch b.Kind {
				case "text":
					it.Blocks = append(it.Blocks, chatBlock{Kind: "text", Text: b.Text})
				case "thinking":
					if o.Internal {
						it.Blocks = append(it.Blocks, chatBlock{Kind: "thinking", Text: b.Text})
					}
				case "tool_use":
					it.Blocks = append(it.Blocks, chatBlock{Kind: "tool", Tool: b.Name, Brief: b.Brief, Input: b.Input, Pending: true, toolID: b.ToolID})
					toolAt[b.ToolID] = [2]int{idx, len(it.Blocks) - 1}
				}
			}
			switch r.Stop {
			case "end_turn", "stop_sequence", "refusal", "max_tokens":
				it.Done = true
				phase = "ready"
			default:
				phase = "busy"
			}
		case "system":
			switch r.Sub {
			case "turn_duration":
				phase = "ready"
			case "compact_boundary":
				items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "separator", Text: "Conversa compactada", TS: r.TS})
			}
		}
	}
	// ferramenta sem resultado só está pendente com o turno aberto
	if phase != "busy" {
		for i := range items {
			for j := range items[i].Blocks {
				items[i].Blocks[j].Pending = false
			}
		}
	}
	return items, phase
}

// chatLeafPath: a cadeia do último registro para trás (parentUuid), do mais antigo ao mais novo.
// O compact_boundary segue o logicalParentUuid. Cadeia quebrada no meio da janela continua no
// registro anterior do arquivo.
func chatLeafPath(recs []claudeRec) []claudeRec {
	if len(recs) == 0 {
		return nil
	}
	byUUID := make(map[string]int, len(recs))
	for i, r := range recs {
		if r.UUID != "" {
			byUUID[r.UUID] = i
		}
	}
	leaf := -1
	for i := len(recs) - 1; i >= 0; i-- {
		if !recs[i].Sidechain && recs[i].UUID != "" {
			leaf = i
			break
		}
	}
	if leaf < 0 {
		return nil
	}
	onPath := map[int]bool{}
	var rev []int
	for cur := leaf; cur >= 0 && !onPath[cur]; {
		onPath[cur] = true
		rev = append(rev, cur)
		r := recs[cur]
		parent := r.Parent
		if parent == "" && r.Sub == "compact_boundary" {
			parent = r.Logical
		}
		next := -1
		if parent != "" {
			if p, ok := byUUID[parent]; ok && p < cur {
				next = p
			}
		}
		if next < 0 && parent != "" {
			// pai fora da janela: se há registro antes no arquivo, a cadeia continua nele
			for k := cur - 1; k >= 0; k-- {
				if !onPath[k] && !recs[k].Sidechain && recs[k].UUID != "" {
					next = k
					break
				}
			}
		}
		cur = next
	}
	out := make([]claudeRec, 0, len(rev))
	for i := len(rev) - 1; i >= 0; i-- {
		out = append(out, recs[rev[i]])
	}
	return out
}

// chatCtxUsage: o contexto da última resposta do agente, como a janela mostra no rodapé.
// Tokens = entrada + cache lido + cache criado (o que o modelo recebeu naquele turno).
type chatCtxUsage struct {
	Tokens int64  `json:"tokens"`
	Output int64  `json:"output,omitempty"`
	Model  string `json:"model,omitempty"`
	Limit  int64  `json:"limit,omitempty"` // a janela do modelo, só quando o próprio agente a informa
}

// chatLastUsage: a contagem da última resposta do agente no caminho da conversa (ignora
// sidechain e o modelo sintético "<synthetic>"). nil se não há nenhuma. Só números e o nome do modelo.
func chatLastUsage(recs []claudeRec) *chatCtxUsage {
	path := chatLeafPath(recs)
	for i := len(path) - 1; i >= 0; i-- {
		r := path[i]
		if r.Type != "assistant" || r.Sidechain || r.Model == "<synthetic>" {
			continue
		}
		n := r.Usage.Input + r.Usage.CacheRead + r.Usage.CacheCreate
		if n <= 0 {
			continue
		}
		return &chatCtxUsage{Tokens: n, Output: r.Usage.Output, Model: r.Model}
	}
	return nil
}
