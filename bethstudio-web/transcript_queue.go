package main

// transcript_queue.go — a fila do Claude Code no transcrito. Mensagem escrita com o agente
// ocupado vira {"type":"queue-operation","operation":"enqueue","content":...}; sai por "remove"
// (lida no meio do turno: a mensagem fica num attachment queued_command, ver decodeQueuedCommand),
// por "dequeue" (sem conteúdo: vira mensagem comum) ou por "popAll" (voltou para a caixa do PC).
//
// Pela fila também passam avisos automáticos (tarefas, outros agentes, prompts agendados), que
// não são da pessoa. O enqueue não diz quem escreveu: ver queueAutoText e chatQueue.
// Conteúdo nunca vai para log.

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	chatMaxQueued = 20
	// Agente parado esvazia a fila na hora (a folga cobre os hooks do fim do turno).
	chatQueueIdleMax = 2 * time.Minute
	// Arquivo sem nada novo por tanto tempo: o processo morreu no meio do turno.
	chatQueueStaleMax = 2 * time.Hour
)

// chatQueued: uma mensagem que ainda está na fila do Claude.
type chatQueued struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	TS   string `json:"ts,omitempty"`
}

type rawQueued struct {
	Type       string          `json:"type"`
	Prompt     json.RawMessage `json:"prompt"`
	SourceUUID string          `json:"source_uuid"`
	Mode       string          `json:"commandMode"`
	Origin     json.RawMessage `json:"origin"`
	HumanTurn  *bool           `json:"humanTurn"`
	IsMeta     bool            `json:"isMeta"`
	Timestamp  string          `json:"timestamp"`
}

// Avisos automáticos chegam embrulhados numa etiqueta (<task-notification>, <agent-message ...>).
var queueAutoRe = regexp.MustCompile(`^\s*<(?:[a-z]+(?:-[a-z]+)+|channel|tick)[\s>/]`)

func queueAutoText(s string) bool {
	return queueAutoRe.MatchString(s) && !strings.Contains(s, "<command-name>")
}

// queueKey: o texto sem espaços nem quebras, para casar a fila com a mensagem que saiu dela.
func queueKey(s string) string { return strings.Join(strings.Fields(cleanUserText(s)), "") }

// promptText: prompt em texto ou em blocos (texto e imagens).
func promptText(raw json.RawMessage) (text string, images int) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", 0
	}
	if raw[0] == '"' {
		_ = json.Unmarshal(raw, &text)
		return text, 0
	}
	var blocks []rawBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return "", 0
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			images++
		}
	}
	return strings.Join(parts, "\n"), images
}

// decodeQueuedCommand: se o attachment é uma mensagem da pessoa lida da fila, rec vira a
// mensagem dela. Aviso automático continua só como nó da cadeia.
func decodeQueuedCommand(rec *claudeRec, raw json.RawMessage) {
	var a rawQueued
	if len(raw) == 0 || json.Unmarshal(raw, &a) != nil || a.Type != "queued_command" {
		return
	}
	text, images := promptText(a.Prompt)
	if !queuedByPerson(a, text) {
		return
	}
	rec.Type, rec.Queued, rec.Source, rec.Images = "user", true, a.SourceUUID, images
	rec.Text, _ = clipRunes(cleanUserText(text), chatMaxText)
	if rec.TS == "" {
		rec.TS = a.Timestamp
	}
}

// queuedByPerson: origin.kind manda; sem ele (outras versões do Claude), humanTurn; sem os
// dois, o modo do comando e o texto.
func queuedByPerson(a rawQueued, text string) bool {
	if a.IsMeta || queueAutoText(text) {
		return false
	}
	var o struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(a.Origin, &o) == nil && o.Kind != "" {
		return o.Kind == "human"
	}
	if a.HumanTurn != nil {
		return *a.HumanTurn
	}
	return a.Mode == "" || a.Mode == "prompt" || a.Mode == "bash"
}

// decodeQueueOp: um registro queue-operation. Só guarda o que pode ser da pessoa.
func decodeQueueOp(line []byte, rec claudeRec) (claudeRec, decodeStatus) {
	var v struct {
		Operation string          `json:"operation"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(line, &v) != nil {
		return claudeRec{}, decIgnored
	}
	text, _ := promptText(v.Content)
	switch v.Operation {
	case "enqueue", "remove":
		if strings.TrimSpace(text) == "" || queueAutoText(text) {
			return claudeRec{}, decIgnored
		}
	case "dequeue", "popAll":
		text = ""
	default:
		return claudeRec{}, decIgnored
	}
	rec.Type, rec.Sub, rec.UUID, rec.Parent = "queue", v.Operation, "", ""
	rec.Text, _ = clipRunes(unwrapPasted(text), chatMaxText)
	return rec, decOK
}

// scheduledPrompt: o texto que o próprio agente agendou; quando a hora chega ele entra na fila
// como se fosse digitado.
func scheduledPrompt(tool string, input json.RawMessage) string {
	if tool != "CronCreate" && tool != "ScheduleWakeup" {
		return ""
	}
	var in struct {
		Prompt string `json:"prompt"`
	}
	_ = json.Unmarshal(input, &in)
	return queueKey(in.Prompt)
}

// chatQueue: o que entrou na fila e ainda não saiu, na ordem do arquivo. compact: hora da
// última compactação (que também grava um SessionStart; ver chatQueueAlive).
func chatQueue(recs []claudeRec) (out []chatQueued, compact string) {
	type entry struct {
		chatQueued
		key string
	}
	var q []entry
	auto := map[string]bool{} // prompts que já apareceram como automáticos
	drop := func(match func(string) bool) bool {
		for i := range q {
			if match(q[i].key) {
				q = append(q[:i], q[i+1:]...)
				return true
			}
		}
		return false
	}
	slash := func(k string) bool { return strings.HasPrefix(k, "/") }
	dequeued := 0 // quantas saíram desde a última mensagem comum
	for _, r := range recs {
		if r.Sidechain {
			continue
		}
		if r.Scheduled != "" {
			auto[r.Scheduled] = true
		}
		switch r.Type {
		case "queue":
			k := queueKey(r.Text)
			switch r.Sub {
			case "enqueue":
				q = append(q, entry{chatQueued{ID: "q" + strconv.FormatInt(r.Seq, 10), Text: r.Text, TS: r.TS}, k})
			case "remove":
				drop(func(e string) bool { return e == k })
			case "dequeue":
				dequeued++
				drop(slash) // comando de barra pode sair sem deixar mensagem igual
			case "popAll":
				q = nil
			}
		case "system":
			if r.Sub == "compact_boundary" {
				compact = r.TS
			}
		case "user":
			if r.Summary {
				compact = r.TS
				continue
			}
			k := queueKey(r.Text)
			if k == "" {
				continue // resultado de ferramenta
			}
			if r.Meta {
				auto[k] = true
			}
			left := drop(func(e string) bool { return e == k })
			if !left { // várias da fila podem sair juntas numa mensagem só
				for i := 0; i < max(1, dequeued); i++ {
					left = drop(func(e string) bool { return e != "" && strings.Contains(k, e) }) || left
				}
			}
			if !left && dequeued == 0 && !r.Meta && !r.Queued {
				// a pessoa escreveu direto ao agente parado: a fila estava vazia
				q = nil
			}
			dequeued = 0
		}
	}
	for _, e := range q {
		if auto[e.key] {
			continue
		}
		out = append(out, e.chatQueued)
	}
	if len(out) > chatMaxQueued {
		out = out[len(out)-chatMaxQueued:]
	}
	return out, compact
}

// chatQueueAlive tira da fila o que ninguém mais vai ler:
//   - o agente está parado há mais de chatQueueIdleMax (parado, ele esvazia a fila na hora);
//   - o arquivo não muda há mais de chatQueueStaleMax (o processo morreu no meio do turno);
//   - a mensagem é de antes do último início da sessão (fechada e retomada), a não ser que esse
//     início seja o de uma compactação, que mantém a fila.
func chatQueueAlive(q []chatQueued, compact, phase string, lastWrite, now time.Time, started int64) []chatQueued {
	quiet := now.Sub(lastWrite)
	if len(q) == 0 || quiet > chatQueueStaleMax || (phase != "busy" && quiet > chatQueueIdleMax) {
		return nil
	}
	var out []chatQueued
	ct, cerr := time.Parse(time.RFC3339, compact)
	for _, e := range q {
		ts, err := time.Parse(time.RFC3339, e.TS)
		if err == nil && ts.Unix() < started && !(cerr == nil && ct.After(ts)) {
			continue
		}
		out = append(out, e)
	}
	return out
}
