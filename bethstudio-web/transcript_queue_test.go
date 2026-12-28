package main

import (
	"strings"
	"testing"
	"time"
)

// Fila do Claude: textos inventados, no formato dos registros reais.

const qTS = "2026-01-01T00:00:10Z"

func qop(op, content string) string {
	m := map[string]any{"type": "queue-operation", "operation": op, "timestamp": qTS, "sessionId": "s"}
	if content != "" {
		m["content"] = content
	}
	return jl(m)
}

func qcmd(uuid, parent string, a map[string]any) string {
	a["type"] = "queued_command"
	return jl(map[string]any{"type": "attachment", "uuid": uuid, "parentUuid": parent, "timestamp": qTS, "attachment": a})
}

func humanCmd(uuid, parent string, prompt any) string {
	return qcmd(uuid, parent, map[string]any{"prompt": prompt, "source_uuid": "src-" + uuid, "commandMode": "prompt",
		"origin": map[string]any{"kind": "human"}, "humanTurn": true})
}

func queueTexts(q []chatQueued) string {
	var s []string
	for _, e := range q {
		s = append(s, e.Text)
	}
	return strings.Join(s, "|")
}

func TestQueuedCommandIsUserMessageInOrder(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "comece"),
		asstBlock("a1", "u1", "m1", "tool_use", toolUse("t1", "Bash", map[string]any{"command": "ls"})),
		qop("enqueue", "mais uma coisa"),
		toolResultLine("r1", "a1", "t1", "ok", false),
		qop("remove", "mais uma coisa"),
		humanCmd("q1", "r1", "mais uma coisa"),
		asstBlock("a2", "q1", "m2", "end_turn", txt("feito")),
	)
	items, phase := chatBuild(recs, chatBuildOpts{})
	if len(items) != 4 || items[2].Kind != "user" || items[2].Text != "mais uma coisa" || items[2].TS != qTS || items[3].Kind != "assistant" || phase != "ready" {
		t.Fatalf("%+v %s", items, phase)
	}
	if q, _ := chatQueue(recs); len(q) != 0 {
		t.Fatalf("ainda na fila: %+v", q)
	}
}

func TestQueuedCommandHidesAutomatic(t *testing.T) {
	kind := func(k string) map[string]any { return map[string]any{"kind": k} }
	for name, a := range map[string]map[string]any{
		"tarefa":        {"prompt": "<task-notification>fim</task-notification>", "commandMode": "task-notification", "origin": kind("task-notification")},
		"outro agente":  {"prompt": "<agent-message from=\"x\">oi</agent-message>", "commandMode": "prompt", "origin": kind("peer"), "isMeta": true},
		"continuação":   {"prompt": "continue", "commandMode": "prompt", "origin": kind("auto-continuation")},
		"sem origem":    {"prompt": "<task-notification>fim</task-notification>"},
		"humanTurn não": {"prompt": "texto", "commandMode": "prompt", "humanTurn": false},
		"modo tarefa":   {"prompt": "texto", "commandMode": "task-notification"},
	} {
		recs := decodeAll(t, userStr("u1", "", "oi"), qcmd("q1", "u1", a), asstBlock("a1", "q1", "m1", "end_turn", txt("ok")))
		if items, _ := chatBuild(recs, chatBuildOpts{}); len(items) != 2 {
			t.Fatalf("%s apareceu: %+v", name, items)
		}
	}
}

func TestQueuedCommandTolerant(t *testing.T) {
	// versão sem origin/humanTurn, prompt em blocos com imagem
	recs := decodeAll(t, userStr("u1", "", "oi"), qcmd("q1", "u1", map[string]any{"prompt": []map[string]any{
		{"type": "text", "text": "veja"}, {"type": "image", "source": map[string]any{}}}}))
	items, _ := chatBuild(recs, chatBuildOpts{})
	if len(items) != 2 || items[1].Text != "veja" || items[1].Images != 1 {
		t.Fatalf("%+v", items)
	}
	// campos com tipo inesperado não derrubam a conversa
	recs = decodeAll(t, userStr("u1", "", "oi"), qcmd("q1", "u1", map[string]any{"prompt": 5, "origin": "x"}), userStr("u2", "q1", "dois"))
	if items, _ := chatBuild(recs, chatBuildOpts{}); len(items) != 2 {
		t.Fatalf("%+v", items)
	}
}

func TestQueuedCommandNeverDuplicates(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "oi"),
		humanCmd("q1", "u1", "de novo"),
		qcmd("q2", "q1", map[string]any{"prompt": "de novo", "source_uuid": "src-q1", "origin": map[string]any{"kind": "human"}}),
		userStr("src-q3", "q2", "comum"),
		humanCmd("q3", "src-q3", "comum"),
		humanCmd("q4", "q3", "de novo"), // a pessoa repetiu: fica
	)
	items, _ := chatBuild(recs, chatBuildOpts{})
	var got []string
	for _, it := range items {
		got = append(got, it.Text)
	}
	if strings.Join(got, "|") != "oi|de novo|comum|de novo" {
		t.Fatalf("%v", got)
	}
}

func TestChatQueueLifecycle(t *testing.T) {
	base := []string{userStr("u1", "", "comece"), asstBlock("a1", "u1", "m1", "", txt("indo"))}
	run := func(lines ...string) string {
		q, _ := chatQueue(decodeAll(t, append(append([]string{}, base...), lines...)...))
		return queueTexts(q)
	}
	wait := []string{qop("enqueue", "um"), qop("enqueue", "<task-notification>x</task-notification>"), qop("enqueue", "dois\nlinhas")}
	if got := run(wait...); got != "um|dois\nlinhas" {
		t.Fatalf("na fila: %q", got)
	}
	// dequeue não tem conteúdo e pode ser do aviso automático: quem tira é a mensagem comum
	if got := run(append(wait, qop("dequeue", ""))...); got != "um|dois\nlinhas" {
		t.Fatalf("dequeue: %q", got)
	}
	if got := run(append(wait, qop("dequeue", ""), userStr("u2", "a1", "dois linhas"))...); got != "um" {
		t.Fatalf("virou mensagem: %q", got)
	}
	if got := run(append(wait, qop("remove", "um"))...); got != "dois\nlinhas" {
		t.Fatalf("remove: %q", got)
	}
	if got := run(append(wait, qop("popAll", "um\ndois"))...); got != "" {
		t.Fatalf("popAll: %q", got)
	}
	// iguais: uma saída tira uma só
	if got := run(qop("enqueue", "sim"), qop("enqueue", "sim"), qop("remove", "sim")); got != "sim" {
		t.Fatalf("iguais: %q", got)
	}
	// duas numa mensagem só
	if got := run(append(wait, qop("dequeue", ""), qop("dequeue", ""), userStr("u2", "a1", "um\ndois linhas"))...); got != "" {
		t.Fatalf("juntas: %q", got)
	}
	// sessão retomada: mensagem escrita direto esvazia a fila velha
	if got := run(append(wait, userStr("u2", "a1", "voltei"))...); got != "" {
		t.Fatalf("retomada: %q", got)
	}
	// comando de barra sai no dequeue
	if got := run(qop("enqueue", "/modelo x"), qop("dequeue", "")); got != "" {
		t.Fatalf("barra: %q", got)
	}
}

func TestChatQueueSkipsScheduledPrompts(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "agende"),
		asstBlock("a1", "u1", "m1", "tool_use", toolUse("t1", "CronCreate", map[string]any{"prompt": "confira  tudo", "cron": "0 * * * *"})),
		jl(map[string]any{"type": "user", "uuid": "m9", "parentUuid": "a1", "isMeta": true, "message": map[string]any{"role": "user", "content": "outro agendado"}}),
		qop("enqueue", "confira tudo"), qop("enqueue", "outro agendado"), qop("enqueue", "meu texto"),
	)
	if q, _ := chatQueue(recs); queueTexts(q) != "meu texto" {
		t.Fatalf("%q", queueTexts(q))
	}
}

func TestChatQueueAliveRules(t *testing.T) {
	at, _ := time.Parse(time.RFC3339, qTS)
	q := []chatQueued{{ID: "q1", Text: "um", TS: qTS}}
	started := at.Unix() - 60
	for name, c := range map[string]struct {
		phase   string
		quiet   time.Duration
		started int64
		compact string
		want    int
	}{
		"ocupado":                    {"busy", time.Minute, started, "", 1},
		"ferramenta demorada":        {"busy", 90 * time.Minute, started, "", 1},
		"morreu no turno":            {"busy", 3 * time.Hour, started, "", 0},
		"fim do turno, hooks":        {"ready", 30 * time.Second, started, "", 1},
		"parado":                     {"ready", 5 * time.Minute, started, "", 0},
		"retomada depois":            {"busy", time.Second, at.Unix() + 60, "", 0},
		"compactou (SessionStart)":   {"busy", time.Second, at.Unix() + 60, "2026-01-01T00:01:00Z", 1},
		"compactação antes da queda": {"busy", time.Second, at.Unix() + 60, "2026-01-01T00:00:00Z", 0},
	} {
		if got := chatQueueAlive(q, c.compact, c.phase, at, at.Add(c.quiet), c.started); len(got) != c.want {
			t.Fatalf("%s: %d, esperado %d", name, len(got), c.want)
		}
	}
}

// Pelo poll: a fila aparece sem mexer na revisão e some quando a mensagem é lida.
func TestChatPollQueued(t *testing.T) {
	h := newChatHarness(t)
	h.now = time.Now()
	p := h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "comece"))
	h.recs[0].At = 0
	r1 := h.c.Poll(chatPollReq{Pane: 1})
	req := chatPollReq{Pane: 1, Session: r1.Session, Epoch: r1.Epoch, Since: r1.Rev}
	writeLines(t, p, qop("enqueue", "espera"))
	r2 := h.c.Poll(req)
	if len(r2.Queued) != 1 || r2.Queued[0].Text != "espera" || r2.Reset || len(r2.Items) != 0 || r2.Rev != r1.Rev {
		t.Fatalf("%+v", r2)
	}
	if o := h.c.Older(1); len(o.Queued) != 1 {
		t.Fatalf("older: %+v", o.Queued)
	}
	writeLines(t, p, qop("remove", "espera"), humanCmd("q1", "u1", "espera"))
	r3 := h.c.Poll(req)
	if len(r3.Queued) != 0 || len(r3.Items) != 1 || r3.Items[0].Text != "espera" {
		t.Fatalf("%+v", r3)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "espera") {
			t.Fatal("texto no log")
		}
	}
}
