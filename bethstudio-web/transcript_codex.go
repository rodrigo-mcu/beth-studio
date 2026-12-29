package main

// transcript_codex.go — chat do agente: decodifica a conversa que o Codex grava em
// ~/.codex/sessions/AAAA/MM/DD/rollout-<hora>-<id>.jsonl. Usa o mesmo leitor da cauda do
// Claude (transcript_tail.go): só muda como a linha é lida e como a conversa é montada.
//
// O arquivo diz a mesma coisa de dois jeitos: response_item (o que vai ao modelo) e event_msg
// (o que a tela do Codex mostra). A conversa sai dos response_item, que existem em todas as
// versões; dos event_msg só vêm o começo e o fim do turno, os tokens, o desfazer e as edições
// de arquivo feitas de dentro de um "exec" (que não têm response_item próprio).
//
// Só leitura, e nada do conteúdo vai para log. O raciocínio cifrado (encrypted_content) é ignorado.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type codexRollLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type codexPayload struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Phase     string          `json:"phase"`
	Content   json.RawMessage `json:"content"`
	Summary   json.RawMessage `json:"summary"`
	Name      string          `json:"name"`
	Namespace string          `json:"namespace"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Action    json.RawMessage `json:"action"`
	CallID    string          `json:"call_id"`
	Output    json.RawMessage `json:"output"`
	Meta      struct {
		Kinds []string `json:"content_item_kinds"`
	} `json:"internal_chat_message_metadata_passthrough"`

	// turn_context, compacted e event_msg
	Model    string          `json:"model"`
	Message  string          `json:"message"`
	NumTurns int64           `json:"num_turns"`
	Window   int64           `json:"model_context_window"`
	Error    json.RawMessage `json:"error"`
	Item     json.RawMessage `json:"item"`
	Info     *struct {
		Last struct {
			Input  int64 `json:"input_tokens"`
			Output int64 `json:"output_tokens"`
		} `json:"last_token_usage"`
		Window int64 `json:"model_context_window"`
	} `json:"info"`
}

// codexAutoRe: textos que o Codex põe no lugar da pessoa (ambiente, objetivo, interrupção...):
// sempre embrulhados numa etiqueta com "_" ou "-" no nome.
var codexAutoRe = regexp.MustCompile(`^\s*<(?:[a-z]+(?:[_-][a-z]+)+|INSTRUCTIONS|skill)[\s>]`)

var (
	codexImageTagRe = regexp.MustCompile(`^\s*(?:<image\b[^>]*>|</image>)\s*$`)
	codexReplyRe    = regexp.MustCompile(`</?send_user_message_question_reply>`)
	codexExitRe     = regexp.MustCompile(`(?m)^(?:Process exited with code|Exit code:) (-?\d+)`)
	codexPatchRe    = regexp.MustCompile(`(?m)^\*\*\* (?:Add|Update|Delete) File: (.+?)\s*$`)
	codexCmdRe      = regexp.MustCompile(`\b(?:cmd|command)["']?\s*:\s*("(?:\\.|[^"\\])*")`)
)

// codexUserText: o que a pessoa escreveu (sem o que o Codex injeta) e quantas imagens.
func codexUserText(blocks []codexContent, kinds []string) (string, int) {
	var parts []string
	images := 0
	for i, b := range blocks {
		if b.Type == "input_image" {
			images++
			continue
		}
		t := b.Text
		if codexImageTagRe.MatchString(t) {
			continue
		}
		// a resposta da pessoa a uma pergunta do Codex vem numa etiqueta, mas é dela
		if strings.HasPrefix(strings.TrimSpace(t), "<send_user_message_question_reply>") {
			parts = append(parts, strings.TrimSpace(codexReplyRe.ReplaceAllString(t, "")))
			continue
		}
		if cmd := between(t, "<user_shell_command>", "</user_shell_command>"); cmd != "" { // "!comando"
			if c := strings.TrimSpace(between(cmd, "<command>", "</command>")); c != "" {
				parts = append(parts, "!"+c)
			}
			continue
		}
		if i < len(kinds) { // as versões novas dizem o que é de quem
			if strings.HasPrefix(kinds[i], "user.") {
				parts = append(parts, t)
			}
			continue
		}
		if codexAutoRe.MatchString(t) || strings.HasPrefix(strings.TrimSpace(t), "# AGENTS.md instructions") {
			continue
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, "\n"), images
}

// codexTool: a ferramenta com o nome e a entrada que a janela já sabe desenhar. Só uma edição
// de vários arquivos vira mais de um bloco (um por arquivo).
func codexTool(id, name, ns string, raw json.RawMessage) []claudeBlock {
	if patch, ok := codexPatchOf(name, raw); ok {
		var out []claudeBlock
		for _, f := range codexPatchFiles(patch) {
			out = append(out, codexEdit(id, f[0], f[1]))
		}
		if len(out) == 0 {
			out = append(out, codexEdit(id, "", patch))
		}
		return out
	}
	b := claudeBlock{Kind: "tool_use", ToolID: id}
	b.Name, b.Brief, b.Input = codexCall(name, ns, raw)
	return []claudeBlock{b}
}

// codexText: argumentos que vêm como texto: o JSON de dentro dele, ou o texto livre.
func codexText(raw json.RawMessage) (json.RawMessage, string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return raw, ""
	}
	var text string
	_ = json.Unmarshal(raw, &text)
	if t := strings.TrimSpace(text); strings.HasPrefix(t, "{") && json.Valid([]byte(t)) {
		return json.RawMessage(t), ""
	}
	return nil, text
}

// codexPatchOf: o patch desta chamada (apply_patch, ou o comando de shell que o chama).
func codexPatchOf(name string, raw json.RawMessage) (string, bool) {
	obj, text := codexText(raw)
	var a struct {
		Input   string          `json:"input"`
		Patch   string          `json:"patch"`
		Cmd     json.RawMessage `json:"cmd"`
		Command json.RawMessage `json:"command"`
	}
	_ = json.Unmarshal(obj, &a)
	if name == "apply_patch" {
		return text + a.Input + a.Patch, true
	}
	if name == "exec" { // JavaScript: o patch está dentro de um texto dele, com escapes
		return "", false
	}
	cmd := codexCommand(a.Cmd) + codexCommand(a.Command)
	return cmd, strings.Contains(cmd, "*** Begin Patch")
}

func codexCall(name, ns string, raw json.RawMessage) (tool, brief, input string) {
	raw, text := codexText(raw)
	switch name {
	case "exec_command", "shell_command", "shell", "local_shell", "container.exec":
		var a struct {
			Cmd     json.RawMessage `json:"cmd"`
			Command json.RawMessage `json:"command"`
		}
		_ = json.Unmarshal(raw, &a)
		cmd := codexCommand(a.Cmd)
		if cmd == "" {
			cmd = codexCommand(a.Command)
		}
		return "Bash", chatOneLine(cmd), chatInputJSON(map[string]any{"command": cmd})
	case "exec": // modo código: um JavaScript que chama as ferramentas
		brief = text
		if m := codexCmdRe.FindStringSubmatch(text); m != nil {
			var s string
			if json.Unmarshal([]byte(m[1]), &s) == nil {
				brief = s
			}
		}
		return "Bash", chatOneLine(brief), chatInputJSON(map[string]any{"command": text})
	case "web_search", "web_search_call":
		return "WebSearch", toolBrief(raw), chatClipInput(raw)
	case "view_image":
		return "Read", toolBrief(raw), chatClipInput(raw)
	}
	if ns != "" {
		name = ns + "." + name
	}
	if raw == nil {
		return name, chatOneLine(text), chatInputJSON(map[string]any{"input": text})
	}
	return name, toolBrief(raw), chatClipInput(raw)
}

func codexCommand(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	_ = json.Unmarshal(raw, &list)
	if len(list) == 3 && strings.HasPrefix(list[1], "-") && strings.HasSuffix(list[1], "c") { // bash -lc "..."
		return list[2]
	}
	return strings.Join(list, " ")
}

// codexPatchFiles: cada arquivo do patch e o trecho dele.
func codexPatchFiles(patch string) [][2]string {
	var out [][2]string
	at := codexPatchRe.FindAllStringSubmatchIndex(patch, -1)
	for i, m := range at {
		end := len(patch)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		body := strings.TrimPrefix(strings.TrimPrefix(patch[m[1]:end], "\r"), "\n")
		if k := strings.Index(body, "*** End Patch"); k >= 0 {
			body = body[:k]
		}
		out = append(out, [2]string{patch[m[2]:m[3]], body})
	}
	return out
}

// codexEdit: a edição de um arquivo. "patch" são as linhas do diff (a janela as desenha como
// as edições do Claude, que vêm em trecho antigo e trecho novo).
func codexEdit(id, path, patch string) claudeBlock {
	in := map[string]any{"patch": patch}
	if path != "" {
		in["file_path"] = path
	}
	if len(patch) > chatMaxInput {
		in = map[string]any{"file_path": path, "patch_cut": true} // cortado, a conta de linhas mentiria
	}
	return claudeBlock{Kind: "tool_use", ToolID: id, Name: "Edit", Brief: path, Input: chatInputJSON(in)}
}

func codexChangeLines(kind, diff, content string) string {
	if diff != "" || content == "" {
		return diff
	}
	sign := "+"
	if kind == "delete" {
		sign = "-"
	}
	return sign + strings.ReplaceAll(strings.TrimSuffix(content, "\n"), "\n", "\n"+sign)
}

func chatOneLine(s string) string {
	s, _ = clipRunes(strings.Join(strings.Fields(s), " "), chatMaxSummary)
	return s
}

func chatClipInput(raw json.RawMessage) string {
	s, _ := clipRunes(string(raw), chatMaxInput)
	return s
}

// chatInputJSON corta os textos antes de montar o JSON, para ele nunca ficar partido no meio.
func chatInputJSON(m map[string]any) string {
	for k, v := range m {
		if s, ok := v.(string); ok {
			m[k], _ = clipRunes(s, chatMaxInput)
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(m)
	return strings.TrimSpace(b.String())
}

// codexOutput: o resultado de uma ferramenta em texto, e se ela falhou.
func codexOutput(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var bs []codexContent
		_ = json.Unmarshal(raw, &bs)
		var parts []string
		for _, b := range bs {
			if b.Text != "" {
				parts = append(parts, b.Text)
			} else if strings.Contains(b.Type, "image") {
				parts = append(parts, "[imagem]")
			}
		}
		s = strings.Join(parts, "\n")
	}
	var old struct { // versões antigas: um JSON dentro do texto
		Output   *string `json:"output"`
		Metadata struct {
			ExitCode int `json:"exit_code"`
		} `json:"metadata"`
	}
	if strings.HasPrefix(s, "{") && json.Unmarshal([]byte(s), &old) == nil && old.Output != nil {
		return *old.Output, old.Metadata.ExitCode != 0
	}
	head := s
	if len(head) > 600 {
		head = head[:600]
	}
	m := codexExitRe.FindStringSubmatch(head)
	return s, m != nil && m[1] != "0"
}

// decodeCodexLine decodifica uma linha do rollout. O tipo do registro (Type) é user, assistant,
// system (Sub: turn_start, turn_end, rollback, compact_boundary), usage ou other (só o modelo).
func decodeCodexLine(line []byte, seq int64) (claudeRec, decodeStatus) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return claudeRec{}, decIgnored
	}
	if len(line) > chatMaxLine {
		return claudeRec{}, decTooBig
	}
	var l codexRollLine
	if json.Unmarshal(line, &l) != nil {
		return claudeRec{}, decBad
	}
	switch l.Type {
	case "response_item", "event_msg", "turn_context", "compacted":
	default:
		return claudeRec{}, decIgnored
	}
	var p codexPayload
	if json.Unmarshal(l.Payload, &p) != nil {
		return claudeRec{}, decBad
	}
	rec := claudeRec{Seq: seq, UUID: "c" + strconv.FormatInt(seq, 10), TS: l.Timestamp}
	sys := func(sub string) (claudeRec, decodeStatus) {
		rec.Type, rec.Sub = "system", sub
		return rec, decOK
	}
	switch l.Type {
	case "turn_context":
		if p.Model == "" {
			return claudeRec{}, decIgnored
		}
		rec.Type, rec.Model = "other", p.Model
		return rec, decOK
	case "compacted":
		rec.Text, _ = clipRunes(p.Message, chatMaxResult)
		return sys("compact_boundary")
	case "event_msg":
		return decodeCodexEvent(rec, p)
	}
	switch p.Type {
	case "message":
		var blocks []codexContent
		_ = json.Unmarshal(p.Content, &blocks)
		switch p.Role {
		case "user":
			t, images := codexUserText(blocks, p.Meta.Kinds)
			if strings.TrimSpace(t) == "" && images == 0 {
				return claudeRec{}, decIgnored
			}
			rec.Type, rec.Images = "user", images
			rec.Text, _ = clipRunes(t, chatMaxText)
			return rec, decOK
		case "assistant":
			var parts []string
			for _, b := range blocks {
				if strings.TrimSpace(b.Text) != "" {
					parts = append(parts, b.Text)
				}
			}
			if len(parts) == 0 {
				return claudeRec{}, decIgnored
			}
			t, _ := clipRunes(strings.Join(parts, "\n\n"), chatMaxText)
			rec.Type, rec.Stop = "assistant", p.Phase
			rec.Blocks = []claudeBlock{{Kind: "text", Text: t}}
			return rec, decOK
		}
		return claudeRec{}, decIgnored // developer, system: instruções do programa
	case "reasoning":
		var sum []codexContent
		_ = json.Unmarshal(p.Summary, &sum)
		var parts []string
		for _, b := range sum {
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		if len(parts) == 0 {
			return claudeRec{}, decIgnored
		}
		t, _ := clipRunes(strings.Join(parts, "\n\n"), chatMaxThinking)
		rec.Type, rec.Blocks = "assistant", []claudeBlock{{Kind: "thinking", Text: t}}
		return rec, decOK
	case "function_call", "custom_tool_call", "local_shell_call", "web_search_call", "tool_search_call":
		args, name := p.Arguments, p.Name
		if p.Type == "custom_tool_call" {
			args = p.Input
		}
		if len(p.Action) > 0 {
			args = p.Action
		}
		if name == "" {
			name = strings.TrimSuffix(p.Type, "_call")
		}
		rec.Type, rec.Blocks = "assistant", codexTool(p.CallID, name, p.Namespace, args)
		return rec, decOK
	case "function_call_output", "custom_tool_call_output":
		t, bad := codexOutput(p.Output)
		t, big := clipRunes(t, chatMaxResult)
		rec.Type = "user"
		rec.Blocks = []claudeBlock{{Kind: "tool_result", ToolID: p.CallID, Text: t, Err: bad, Big: big}}
		return rec, decOK
	}
	return claudeRec{}, decIgnored
}

func decodeCodexEvent(rec claudeRec, p codexPayload) (claudeRec, decodeStatus) {
	sys := func(sub string) (claudeRec, decodeStatus) {
		rec.Type, rec.Sub = "system", sub
		return rec, decOK
	}
	switch p.Type {
	case "task_started":
		rec.Usage.Window = p.Window
		return sys("turn_start")
	case "task_complete", "turn_aborted":
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(p.Error, &e)
		rec.Text, _ = clipRunes(strings.TrimSpace(e.Message), chatMaxResult)
		return sys("turn_end")
	case "thread_rolled_back":
		rec.DurMS = p.NumTurns
		return sys("rollback")
	case "token_count":
		if p.Info == nil || p.Info.Last.Input <= 0 {
			return claudeRec{}, decIgnored
		}
		rec.Type = "usage"
		rec.Usage = claudeUsage{Input: p.Info.Last.Input, Output: p.Info.Last.Output, Window: p.Info.Window}
		return rec, decOK
	case "item_completed":
		var it struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Status  string `json:"status"`
			Changes map[string]struct {
				Diff    string `json:"unified_diff"`
				Type    string `json:"type"`
				Content string `json:"content"` // arquivo novo ou apagado: o texto inteiro
			} `json:"changes"`
		}
		if json.Unmarshal(p.Item, &it) != nil || it.Type != "FileChange" || len(it.Changes) == 0 {
			return claudeRec{}, decIgnored
		}
		paths := make([]string, 0, len(it.Changes))
		for f := range it.Changes {
			paths = append(paths, f)
		}
		sort.Strings(paths)
		rec.Type, rec.Source = "assistant", it.ID // Source: a chamada, se a edição tem response_item próprio
		for _, f := range paths {
			b := codexEdit(it.ID, f, codexChangeLines(it.Changes[f].Type, it.Changes[f].Diff, it.Changes[f].Content))
			b.Err = it.Status == "failed" || it.Status == "declined"
			rec.Blocks = append(rec.Blocks, b)
		}
		return rec, decOK
	}
	return claudeRec{}, decIgnored
}

// codexBuild monta os itens e a fase a partir dos registros, em ordem de arquivo. Cada mensagem
// e cada ação é um item (a janela junta as vizinhas): o id é a posição da linha e não muda.
func codexBuild(recs []claudeRec, o chatBuildOpts) ([]chatItem, string) {
	var items []chatItem
	phase := ""
	calls := map[string]bool{} // chamadas com response_item próprio
	toolAt := map[string]int{} // chamada -> item
	for _, r := range recs {
		for _, b := range r.Blocks {
			if b.Kind == "tool_use" && r.Source == "" && b.ToolID != "" {
				calls[b.ToolID] = true
			}
		}
	}
	lastText := func() int { // a última resposta em texto depois da última mensagem da pessoa
		for i := len(items) - 1; i >= 0 && items[i].Kind == "assistant"; i-- {
			if len(items[i].Blocks) > 0 && items[i].Blocks[0].Kind == "text" {
				return i
			}
		}
		return -1
	}
	for _, r := range recs {
		switch r.Type {
		case "user":
			if len(r.Blocks) > 0 { // resultado de ferramenta
				for _, b := range r.Blocks {
					if i, ok := toolAt[b.ToolID]; ok && i < len(items) {
						for j := range items[i].Blocks { // mais de um: edição de vários arquivos
							blk := &items[i].Blocks[j]
							blk.Result, blk.HasRes, blk.Err, blk.Big, blk.Pending = b.Text, true, b.Err, b.Big, false
						}
					}
				}
				continue
			}
			txt := r.Text
			if strings.TrimSpace(txt) == "" {
				txt = "[imagem]"
			}
			items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "user", Text: txt, Images: r.Images, TS: r.TS})
			phase = "busy"
		case "assistant":
			if r.Source != "" && calls[r.Source] {
				continue // a edição já aparece na chamada dela
			}
			it := chatItem{ID: r.UUID, Seq: r.Seq, Kind: "assistant", TS: r.TS, Done: r.Stop == "final_answer"}
			for _, b := range r.Blocks {
				switch b.Kind {
				case "text":
					it.Blocks = append(it.Blocks, chatBlock{Kind: "text", Text: b.Text})
				case "thinking":
					if o.Internal {
						it.Blocks = append(it.Blocks, chatBlock{Kind: "thinking", Text: b.Text})
					}
				case "tool_use":
					done := r.Source != "" // FileChange: já é o resultado
					it.Blocks = append(it.Blocks, chatBlock{Kind: "tool", Tool: b.Name, Brief: b.Brief, Input: b.Input, Pending: !done, HasRes: done, Err: b.Err, toolID: b.ToolID})
					if !done && b.ToolID != "" {
						toolAt[b.ToolID] = len(items)
					}
				}
			}
			if len(it.Blocks) == 0 {
				continue
			}
			items = append(items, it)
			if phase == "" {
				phase = "busy" // a janela começou no meio do turno
			}
		case "system":
			switch r.Sub {
			case "turn_start":
				phase = "busy"
			case "turn_end":
				phase = "ready"
				if r.Text != "" {
					items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "assistant", TS: r.TS, Blocks: []chatBlock{{Kind: "text", Text: "Erro: " + r.Text}}})
				}
				if i := lastText(); i >= 0 {
					items[i].Done = true
				}
				for i := range items { // sem resultado depois do fim do turno: foi interrompida
					for j := range items[i].Blocks {
						items[i].Blocks[j].Pending = false
					}
				}
			case "rollback":
				n := r.DurMS
				cut := len(items)
				for cut > 0 && n > 0 {
					cut--
					if items[cut].Kind == "user" {
						n--
					}
				}
				items = items[:cut]
			case "compact_boundary":
				items = append(items, chatItem{ID: r.UUID, Seq: r.Seq, Kind: "separator", Text: "Conversa compactada", Detail: r.Text, TS: r.TS})
			}
		}
	}
	return items, phase
}

// codexUsage: os tokens da última resposta, com a janela que o próprio Codex informa, e o modelo.
func codexUsage(recs []claudeRec) *chatCtxUsage {
	var u *chatCtxUsage
	model := ""
	for i := len(recs) - 1; i >= 0 && (u == nil || model == ""); i-- {
		r := recs[i]
		if r.Type == "usage" && u == nil {
			u = &chatCtxUsage{Tokens: r.Usage.Input, Output: r.Usage.Output, Limit: r.Usage.Window}
		}
		if r.Type == "other" && model == "" {
			model = r.Model
		}
	}
	if u != nil {
		u.Model = model
	}
	return u
}

func newCodexTail(path string, o chatBuildOpts) *claudeTail {
	t := newClaudeTail(path, o)
	t.codex = true
	return t
}

// codexRolloutHead lê o começo do rollout: o id da conversa e se ela é de um subagente.
func codexRolloutHead(path string) (id string, sub, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, false
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(io.LimitReader(f, 4<<20), 64<<10).ReadBytes('\n')
	if err != nil {
		return "", false, false
	}
	var l struct {
		Type    string `json:"type"`
		Payload struct {
			ID           string          `json:"id"`
			Source       json.RawMessage `json:"source"`
			ThreadSource string          `json:"thread_source"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "session_meta" {
		return "", false, false
	}
	src := bytes.TrimSpace(l.Payload.Source)
	sub = l.Payload.ThreadSource == "subagent" || (len(src) > 0 && src[0] == '{')
	return l.Payload.ID, sub, l.Payload.ID != ""
}
