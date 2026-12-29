package main

// chat_opencode.go — chat do agente: a conversa do OpenCode, montada nos mesmos itens que a
// janela já desenha. Quem lê o banco é opencode_db.go: direto no Windows, e por um processo
// de dentro da distro no WSL (chat_opencode_wsl.go).

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

const ocWindowMsgs = 120 // mensagens da partida e de cada "Mostrar anteriores"

type ocAsk func(ocReq) (ocResp, error)

// ocTail: o leitor de uma sessão. As partes de uma mensagem são regravadas enquanto ela é
// escrita; por isso segue a hora da última mexida (Since), não o fim de um arquivo.
type ocTail struct {
	claudeTail
	ask     ocAsk
	session string
	limit   int
	since   int64
	stamp   string
	msgs    map[string]ocMsg
	order   []string
	more    bool
	busy    *bool
	now     func() time.Time
}

func newOCTail(session string, ask ocAsk, o chatBuildOpts, now func() time.Time) *ocTail {
	return &ocTail{claudeTail: claudeTail{opts: o, epoch: 1}, ask: ask, session: session, limit: ocWindowMsgs, msgs: map[string]ocMsg{}, now: now}
}

func (t *ocTail) base() *claudeTail { return &t.claudeTail }
func (t *ocTail) hasOlder() bool    { return t.more && t.limit < ocMaxLimit }

func (t *ocTail) refresh() (changed, reloaded bool, err error) {
	r, err := t.ask(ocReq{Op: "read", Session: t.session, Limit: t.limit, Since: t.since, Stamp: t.stamp})
	switch {
	case err != nil:
		return false, false, err
	case r.Err == "sem_banco" || r.Missing:
		return false, false, os.ErrNotExist
	case r.Err != "":
		return false, false, errors.New(r.Err)
	case r.Same:
		return false, false, nil
	}
	reloaded = !t.started
	t.started = true
	msgs := make(map[string]ocMsg, len(r.Order))
	for _, id := range r.Order {
		if m, ok := t.msgs[id]; ok {
			msgs[id] = m
		}
	}
	for _, m := range r.Msgs {
		msgs[m.ID] = m
	}
	t.msgs, t.order, t.more, t.busy = msgs, r.Order, r.More, r.Busy
	if r.Since != t.since {
		t.lastMod = t.now()
	}
	t.since, t.stamp, t.lines = r.Since, r.Stamp, len(r.Order)
	t.queue = nil
	var last int64
	for _, m := range t.msgs {
		last = max(last, m.Seq)
	}
	for i, q := range r.Queue { // o celular lê do id a posição, comparável à das mensagens
		t.queue = append(t.queue, chatQueued{ID: "q" + strconv.FormatInt(last+1+int64(i), 10), Text: q.Text, TS: ocTime(q.TS)})
	}
	items, phase, usage := ocBuild(t.order, t.msgs, t.busy, t.opts)
	t.usage = usage
	return t.mark(items, phase, reloaded), reloaded, nil
}

// older alarga a janela e a lê inteira de novo.
func (t *ocTail) older() (bool, error) {
	if !t.hasOlder() {
		return false, nil
	}
	limit, since, stamp := t.limit, t.since, t.stamp
	t.limit, t.since, t.stamp = min(t.limit+ocWindowMsgs, ocMaxLimit), 0, ""
	changed, _, err := t.refresh()
	if err != nil {
		t.limit, t.since, t.stamp = limit, since, stamp
	}
	return changed, err
}

func ocTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// ocBuild monta os itens, a fase e os tokens da última resposta.
func ocBuild(order []string, msgs map[string]ocMsg, busy *bool, o chatBuildOpts) ([]chatItem, string, *chatCtxUsage) {
	var items []chatItem
	var usage *chatCtxUsage
	phase := ""
	for _, id := range order {
		m, ok := msgs[id]
		if !ok {
			continue
		}
		it := chatItem{ID: m.ID, Seq: m.Seq, TS: ocTime(m.TS)}
		switch m.Kind {
		case "idle":
			phase = "ready"
			continue
		case "user":
			var texts []string
			for _, p := range m.Parts {
				switch p.Kind {
				case "text":
					texts = append(texts, p.Text)
				case "image":
					it.Images++
				}
			}
			if it.Text = strings.Join(texts, "\n"); strings.TrimSpace(it.Text) == "" {
				if it.Images == 0 {
					continue // só marcas do próprio OpenCode (compactar, arquivo lido)
				}
				it.Text = "[imagem]"
			}
			it.Kind = "user"
			phase = "busy"
		case "compaction":
			it.Kind, it.Text = "separator", "Conversa compactada"
			for _, p := range m.Parts {
				if p.Kind == "text" {
					it.Detail, _ = clipRunes(p.Text, chatMaxResult)
				}
			}
		case "assistant":
			it.Kind = "assistant"
			for _, p := range m.Parts {
				switch p.Kind {
				case "text":
					it.Blocks = append(it.Blocks, chatBlock{Kind: "text", Text: p.Text})
				case "reasoning":
					if o.Internal {
						t, _ := clipRunes(p.Text, chatMaxThinking)
						it.Blocks = append(it.Blocks, chatBlock{Kind: "thinking", Text: t})
					}
				case "tool":
					it.Blocks = append(it.Blocks, ocToolBlocks(p)...)
				}
			}
			if m.Err != "" {
				it.Blocks = append(it.Blocks, chatBlock{Kind: "text", Text: "Erro: " + m.Err})
			}
			// a resposta que só chamou ferramentas continua noutra mensagem
			it.Done = m.Done && m.Finish != "tool-calls"
			if phase = "busy"; it.Done {
				phase = "ready"
			}
			if m.Tokens > 0 {
				usage = &chatCtxUsage{Tokens: m.Tokens, Output: m.Output, Model: m.Model}
			}
			if len(it.Blocks) == 0 {
				continue
			}
		default:
			continue
		}
		items = append(items, it)
	}
	if busy != nil { // o OpenCode 2 diz
		if phase = "ready"; *busy {
			phase = "busy"
		}
	}
	if phase != "busy" {
		for i := range items {
			for j := range items[i].Blocks {
				items[i].Blocks[j].Pending = false
			}
		}
	}
	return items, phase, usage
}

// ocToolBlocks: a ferramenta com o nome e a entrada que a janela já sabe desenhar.
func ocToolBlocks(p ocPart) []chatBlock {
	done := func(b chatBlock) chatBlock {
		b.Kind, b.Result, b.Big = "tool", p.Text, p.Big
		b.HasRes, b.Err, b.Pending = p.Status != "running", p.Status == "error", p.Status == "running"
		return b
	}
	var in map[string]any
	_ = json.Unmarshal(p.Input, &in)
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := in[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	file := str("filePath", "path", "file_path")
	other := func(tool string) []chatBlock {
		return []chatBlock{done(chatBlock{Tool: tool, Brief: toolBrief(p.Input), Input: chatClipInput(p.Input)})}
	}
	withFile := func(tool string, texts map[string]any) []chatBlock {
		size := 0
		for _, v := range texts {
			s, _ := v.(string)
			size += len(s)
		}
		if size > chatMaxInput { // cortado: a conta de linhas mentiria
			texts = map[string]any{"patch_cut": true}
		}
		texts["file_path"] = file
		return []chatBlock{done(chatBlock{Tool: tool, Brief: file, Input: chatInputJSON(texts)})}
	}
	switch p.Tool {
	case "bash", "shell":
		return []chatBlock{done(chatBlock{Tool: "Bash", Brief: chatOneLine(str("command")), Input: chatClipInput(p.Input)})}
	case "execute":
		return []chatBlock{done(chatBlock{Tool: "Bash", Brief: chatOneLine(str("code")), Input: chatClipInput(p.Input)})}
	case "edit":
		m := map[string]any{"old_string": str("oldString"), "new_string": str("newString")}
		if all, _ := in["replaceAll"].(bool); all {
			m["replace_all"] = true
		}
		return withFile("Edit", m)
	case "write":
		return withFile("Write", map[string]any{"content": str("content")})
	case "apply_patch", "patch":
		patch := str("patchText", "patch", "input")
		var out []chatBlock
		for _, f := range codexPatchFiles(patch) {
			body := f[1]
			if len(patch) > chatMaxInput {
				body = patch
			}
			b := codexEdit("", f[0], body)
			out = append(out, done(chatBlock{Tool: b.Name, Brief: b.Brief, Input: b.Input}))
		}
		if len(out) > 0 {
			return out
		}
		return other("Edit")
	case "read":
		return []chatBlock{done(chatBlock{Tool: "Read", Brief: file, Input: chatClipInput(p.Input)})}
	case "grep":
		return other("Grep")
	case "glob":
		return other("Glob")
	case "list":
		return other("LS")
	case "webfetch":
		return other("WebFetch")
	case "websearch":
		return other("WebSearch")
	case "task", "subagent":
		return other("Task")
	case "todowrite":
		return other("TodoWrite")
	case "skill":
		return other("Skill")
	}
	return other(p.Tool)
}
