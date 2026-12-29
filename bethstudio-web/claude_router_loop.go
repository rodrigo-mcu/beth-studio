package main

// claude_router_loop.go — o agente que repete a mesma chamada de ferramenta com o mesmo resultado
// (visto com modelos pequenos e contexto cheio: 92 e 188 vezes seguidas). O Router avisa na 8ª e
// pausa na 15ª, para não gastar crédito à toa.
//
// A contagem sai do histórico do próprio pedido, lido do fim para o começo: não há estado a perder,
// e cada subagente tem a sua. Uma mensagem da pessoa zera. Nada do conteúdo é gravado: só o nome da
// ferramenta e o número.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Os valores da opção. Vazio = o padrão, avisar e pausar.
const (
	rtrLoopPause = "pausar"
	rtrLoopTell  = "avisar"
	rtrLoopOff   = "desligado"

	rtrLoopWarn = 8  // avisa
	rtrLoopStop = 15 // pausa

	rtrEventLoop   = "laco"
	rtrEventPaused = "laco_pausa"
)

func (c *rtrCfg) loop() string {
	if c.Loop == rtrLoopTell || c.Loop == rtrLoopOff {
		return c.Loop
	}
	return rtrLoopPause
}

// rtrLoopClass: os pedidos do trabalho do agente. O /compact e os auxiliares (título, resumo)
// nunca são contados nem barrados.
func rtrLoopClass(class string) bool {
	return class == "" || class == "main" || class == "subagent" || class == "workflow"
}

// rtrLoop: as últimas chamadas do histórico, se são iguais.
type rtrLoop struct {
	N    int
	Tool string
	sig  [sha256.Size]byte
}

type rtrBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	UseID   string          `json:"tool_use_id"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

// rtrLoopOf conta quantas vezes seguidas, até rtrLoopStop, o fim do histórico repete o mesmo turno:
// as mesmas ferramentas, com a mesma entrada e o mesmo resultado. msgs = a lista "messages".
func rtrLoopOf(msgs []byte) (l rtrLoop) {
	next := rtrFromEnd(msgs)
	var uses []rtrBlock // as chamadas do turno que está sendo lido
	results := map[string]rtrBlock{}
	// turn fecha o turno lido; false = a sequência acabou
	turn := func() bool {
		sig, ok := rtrTurnSig(uses, results)
		if !ok || l.N > 0 && sig != l.sig {
			return false
		}
		if l.N == 0 {
			l.sig, l.Tool = sig, rtrToolNames(uses)
		}
		l.N++
		uses, results = nil, map[string]rtrBlock{}
		return l.N < rtrLoopStop
	}
	for raw := next(); raw != nil; raw = next() {
		var m struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return l
		}
		blocks := rtrBlocks(m.Content)
		switch m.Role {
		case "assistant":
			var u []rtrBlock
			for _, b := range blocks {
				if b.Type == "tool_use" {
					u = append(u, b)
				}
			}
			if len(u) == 0 && len(uses) == 0 {
				return l // terminou o turno falando: o que vem depois é outro assunto
			}
			uses = append(u, uses...)
		case "user":
			if len(uses) > 0 && !turn() {
				return l
			}
			for _, b := range blocks {
				if b.Type == "text" && rtrPersonText(b.Text) || b.Type == "tool_result" && rtrPersonNote(b.Content) {
					return l
				}
				if b.Type == "tool_result" {
					results[b.UseID] = b
				}
			}
		default: // o Claude Code põe avisos dele como "system" no meio da conversa
			for _, b := range blocks {
				if b.Type == "text" && rtrPersonNoteRe.MatchString(b.Text) {
					return l
				}
			}
		}
	}
	if len(uses) > 0 {
		turn()
	}
	return l
}

func rtrBlocks(raw json.RawMessage) []rtrBlock {
	var s string
	if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &s) == nil {
		return []rtrBlock{{Type: "text", Text: s}}
	}
	var bs []rtrBlock
	_ = json.Unmarshal(raw, &bs)
	return bs
}

// rtrTurnSig resume um turno: as chamadas, na ordem, com a entrada e o resultado. ok = false:
// falta um resultado, ou alguma delas espera de propósito.
func rtrTurnSig(uses []rtrBlock, results map[string]rtrBlock) (sig [sha256.Size]byte, ok bool) {
	if len(uses) == 0 {
		return sig, false
	}
	h := sha256.New()
	for _, u := range uses {
		r, has := results[u.ID]
		if !has {
			return sig, false
		}
		in := map[string]any{}
		_ = json.Unmarshal(u.Input, &in)
		if rtrWaits(u.Name, in) {
			return sig, false
		}
		if _, shell := in["command"].(string); shell {
			delete(in, "description") // só o comentário do comando
		}
		b, _ := json.Marshal(in)
		fmt.Fprintf(h, "%q %d %t\n", u.Name, len(b), r.IsError)
		h.Write(b)
		for _, t := range rtrResultParts(r.Content) {
			fmt.Fprintf(h, "\n%d\n%s", len(t), t)
		}
	}
	return [sha256.Size]byte(h.Sum(nil)), true
}

// rtrResultParts: o resultado sem o que o Claude Code acrescenta: os avisos dele e a marca de cache.
func rtrResultParts(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{strings.TrimSpace(rtrAutoRe.ReplaceAllString(s, ""))}
	}
	var bs []map[string]any
	_ = json.Unmarshal(raw, &bs)
	var out []string
	for _, b := range bs {
		if t, ok := b["text"].(string); ok && b["type"] == "text" {
			if t = strings.TrimSpace(rtrAutoRe.ReplaceAllString(t, "")); t != "" {
				out = append(out, t)
			}
			continue
		}
		delete(b, "cache_control")
		j, _ := json.Marshal(b)
		out = append(out, string(j))
	}
	return out
}

// --- a pessoa ou um aviso automático ------------------------------------------------------

var (
	rtrAutoRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>|<task-notification>.*?</task-notification>`)
	// o que a pessoa escreve com o agente trabalhando chega dentro de um aviso do Claude Code
	rtrPersonNoteRe = regexp.MustCompile(`(?:^|<system-reminder>)\s*The user sent (?:a|a new|the following) message`)
)

func rtrPersonText(s string) bool {
	if rtrPersonNoteRe.MatchString(s) {
		return true
	}
	s = strings.TrimSpace(rtrAutoRe.ReplaceAllString(s, ""))
	return s != "" && !strings.HasPrefix(s, "Stop hook feedback")
}

// rtrPersonNote: o Claude Code pode pôr o aviso dentro do último resultado.
func rtrPersonNote(raw json.RawMessage) bool {
	if !bytes.Contains(raw, []byte("The user sent ")) {
		return false
	}
	for _, b := range rtrBlocks(raw) {
		for _, x := range rtrAutoRe.FindAllString(b.Text, -1) {
			if rtrPersonNoteRe.MatchString(x) {
				return true
			}
		}
	}
	return false
}

// --- espera de propósito --------------------------------------------------------------------

var (
	rtrWaitToolRe = regexp.MustCompile(`(?i)aguardar|esperar|wait|sleep|monitor|poll|^(?:Bash|Task|Agent)Output$`)
	rtrWaitCmdRe  = regexp.MustCompile(`(?i)\bsleep\s*\(?\s*["']?[\d.$]|\bsleep\s+infinity|\bStart-Sleep\b|\bWait-[a-z]+|(?:^|[;&|\n({])\s*wait(?:\s|;|\)|$)` +
		`|\b(?:while|until)\b[\s\S]*\bdo\b|\bwatch\s+-|--watch\b|\btail\s+(?:-\S+\s+)*(?:-[a-z0-9]*f|--follow)|\binotifywait\b|\btimeout(?:\.exe)?\s+/t\b|\bping\s+-n\s+\d` +
		`|\b(?:docker|podman|kubectl)\s+wait\b|\bgh\s+run\s+watch\b|\bponte\b.*\b(?:esperar|aguardar)\b` +
		// "echo waiting": o agente passa o tempo até um trabalho em segundo plano avisar
		`|^\s*(?:echo|printf)\s+["']?(?:still\s+)?(?:wait|aguard|esperan)`)
)

func rtrWaits(tool string, in map[string]any) bool {
	if rtrWaitToolRe.MatchString(tool[strings.LastIndex(tool, "__")+1:]) {
		return true
	}
	cmd, _ := in["command"].(string)
	return cmd != "" && rtrWaitCmdRe.MatchString(cmd)
}

// rtrToolNames: "Bash", ou "Read, Grep" num turno com mais de uma ferramenta.
func rtrToolNames(uses []rtrBlock) string {
	var out []string
	for _, u := range uses {
		n := u.Name
		if i := strings.LastIndex(n, "__"); i >= 0 {
			n = n[i+2:]
		}
		if n = rtrIDText(n); n != "" && len(out) < 3 && !containsStr(out, n) {
			out = append(out, n)
		}
	}
	return firstStr(strings.Join(out, ", "), "ferramenta")
}

// --- ler do fim para o começo ----------------------------------------------------------------

// rtrFromEnd percorre os objetos de uma lista JSON válida, do último para o primeiro, sem passar
// pelo resto: um pedido tem vários MB, e só os últimos turnos interessam. nil = acabou.
func rtrFromEnd(list []byte) func() []byte {
	i := bytes.LastIndexByte(list, ']')
	return func() []byte {
		end, depth := 0, 0
		for i--; i > 0; i-- {
			switch list[i] {
			case '"': // vai para a aspa que abre; dentro do texto toda aspa tem barra antes
				for {
					i = bytes.LastIndexByte(list[:i], '"')
					if i < 0 {
						return nil
					}
					n := 0
					for i-n > 0 && list[i-n-1] == '\\' {
						n++
					}
					if n%2 == 0 {
						break
					}
				}
			case '}', ']':
				if depth == 0 {
					end = i + 1
				}
				depth++
			case '{', '[':
				if depth--; depth == 0 {
					return list[i:end]
				}
			}
		}
		return nil
	}
}

// --- um aviso por laço -----------------------------------------------------------------------

type rtrLooped struct {
	sig   [sha256.Size]byte
	stage int // 1 = avisado, 2 = pausado
}

// looped diz se este é um acontecimento novo ("" = não). Só na memória do processo: depois de um
// reinício do Router no meio de um laço, o aviso sai mais uma vez.
func (m *rtrMem) looped(who string, l rtrLoop, pause bool) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.N < rtrLoopWarn {
		delete(m.loops, who)
		return ""
	}
	stage, kind := 1, rtrEventLoop
	if pause {
		stage, kind = 2, rtrEventPaused
	}
	if x, ok := m.loops[who]; ok && x.sig == l.sig && x.stage >= stage {
		return ""
	}
	if m.loops == nil || len(m.loops) > 500 {
		m.loops = map[string]rtrLooped{}
	}
	m.loops[who] = rtrLooped{l.sig, stage}
	return kind
}

// loopText: o que a pessoa lê no Claude. No subagente quem lê primeiro é o agente que o abriu.
func (l rtrLoop) text(sub bool) string {
	msg := fmt.Sprintf("a mesma chamada (%s) foi repetida %d vezes com o mesmo resultado, e o pedido não foi enviado, para não gastar crédito. ", l.Tool, l.N)
	if sub {
		return msg + "Este subagente está parado: não o abra de novo com o mesmo pedido."
	}
	return msg + "Escreva uma mensagem para o agente continuar, ou use /compact se a conversa estiver grande."
}

// --- no Studio -------------------------------------------------------------------------------

// rtrTerminal: o terminal de uma conversa (-1 = não está aberto aqui) e o nome dela para a pessoa.
func (h *hub) rtrTerminal(session string) (pane int, name string) {
	pane = -1
	if h == nil || session == "" {
		return pane, ""
	}
	recs := cstRecords()
	live := h.cstLive()
	for _, r := range recs {
		if r.SessionID != session {
			continue
		}
		name = ponteFolderBase(r.Cwd)
		if x, ok := chatRecordFor(recs, r.Pane); ok && x.SessionID == session && live[r.Pane] {
			return r.Pane, firstStr(settings.paneLabels()[r.Pane], h.paneTitles()[r.Pane], name)
		}
	}
	return pane, name
}

// loopEventText: o aviso do Studio.
func (s *rtrSnap) loopEventText(e rtrEvent, name string) string {
	who := "Um agente do claude-studio"
	if name != "" {
		who = "O agente " + name
	}
	if e.Sub {
		who = "Um subagente de " + firstStr(name, "um agente do claude-studio")
	}
	msg := fmt.Sprintf("%s repetiu a mesma chamada (%s) %d vezes com o mesmo resultado.", who, e.Tool, e.N)
	switch {
	case e.Kind == rtrEventPaused && e.Sub:
		return msg + " O Router o pausou para não gastar crédito."
	case e.Kind == rtrEventPaused:
		return msg + " O Router o pausou para não gastar crédito. Escreva uma mensagem no terminal para ele continuar."
	case s.cfg.loop() == rtrLoopPause:
		return msg + fmt.Sprintf(" Se chegar a %d, o Router o pausa.", rtrLoopStop)
	}
	return msg
}

// rtrGoTerminal traz o Studio para a frente no terminal.
func (h *hub) rtrGoTerminal(pane int) {
	frontStudioWindow()
	h.broadcast(map[string]any{"ev": "ui_open", "what": fmt.Sprintf("terminal:%d", pane)})
}
