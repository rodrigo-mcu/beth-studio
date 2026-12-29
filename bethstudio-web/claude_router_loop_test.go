package main

// O agente que repete a mesma chamada (claude_router_loop.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type lm = map[string]any

func loopUse(id, tool string, in lm) lm {
	return lm{"type": "tool_use", "id": id, "name": tool, "input": in}
}
func loopRes(id string, content any) lm {
	return lm{"type": "tool_result", "tool_use_id": id, "content": content}
}
func loopText(s string) lm            { return lm{"type": "text", "text": s} }
func loopMsg(role string, c ...lm) lm { return lm{"role": role, "content": c} }
func loopPerson(s string) lm          { return lm{"role": "user", "content": s} }
func loopJSON(ms []lm) string         { b, _ := json.Marshal(ms); return string(b) }
func loopTurn(i int, cmd, out string) []lm {
	id := fmt.Sprintf("toolu_%d", i)
	return []lm{loopMsg("assistant", loopText("tento de novo"), loopUse(id, "Bash", lm{"command": cmd})), loopMsg("user", loopRes(id, out))}
}

// loopRun: n vezes a mesma chamada, depois de uma pergunta da pessoa.
func loopRun(n int) []lm {
	ms := []lm{loopPerson("faça a tarefa")}
	for i := 0; i < n; i++ {
		ms = append(ms, loopTurn(i, `echo "a\" ]}"`, `saída "com aspas\" e ]}`)...)
	}
	return ms
}

func TestClaudeRouterLoopCount(t *testing.T) {
	add := func(ms []lm, more ...lm) []lm { return append(ms, more...) }
	many := func(n int, f func(i int) []lm) []lm {
		ms := []lm{loopPerson("oi")}
		for i := 0; i < n; i++ {
			ms = append(ms, f(i)...)
		}
		return ms
	}
	last := func(ms []lm, more ...lm) []lm { // junta blocos na última mensagem (o último resultado)
		m := ms[len(ms)-1]
		m["content"] = append(m["content"].([]lm), more...)
		return ms
	}
	reminder := "<system-reminder>\nlembrete automático\n</system-reminder>"
	cases := map[string]struct {
		ms   []lm
		n    int
		tool string
	}{
		"vazio":                                {nil, 0, ""},
		"uma":                                  {loopRun(1), 1, "Bash"},
		"oito":                                 {loopRun(8), 8, "Bash"},
		"para em 15":                           {loopRun(40), 15, "Bash"},
		"mensagem da pessoa zera":              {add(loopRun(20), loopPerson("continue")), 0, ""},
		"depois da pessoa conta de novo":       {add(append(loopRun(20), loopPerson("continue")), loopTurn(99, `echo "a\" ]}"`, `saída "com aspas\" e ]}`)...), 1, "Bash"},
		"pessoa junto do resultado":            {last(loopRun(9), loopText("pare com isso")), 0, ""},
		"lembrete junto do resultado não zera": {last(loopRun(9), loopText(reminder)), 9, "Bash"},
		"lembrete em mensagem própria":         {add(loopRun(9), loopMsg("user", loopText(reminder))), 9, "Bash"},
		"aviso system do Claude Code":          {add(loopRun(9), loopMsg("system", loopText("lembrete"))), 9, "Bash"},
		"pessoa durante o trabalho":            {add(loopRun(9), loopMsg("system", loopText("The user sent a new message while you were working:\npare"))), 0, ""},
		"pessoa dentro do lembrete":            {last(loopRun(9), loopText("<system-reminder>\nThe user sent a new message while you were working:\npare\n</system-reminder>")), 0, ""},
		"resultado muda":                       {many(12, func(i int) []lm { return loopTurn(i, "ls", fmt.Sprint(i)) }), 1, "Bash"},
		"entrada muda":                         {many(12, func(i int) []lm { return loopTurn(i, fmt.Sprint("ls ", i), "x") }), 1, "Bash"},
		"só o comentário muda": {many(9, func(i int) []lm {
			id := fmt.Sprint(i)
			return []lm{loopMsg("assistant", loopUse(id, "Bash", lm{"command": "ls", "description": id})), loopMsg("user", loopRes(id, "x"))}
		}), 9, "Bash"},
		"marca de cache e lembrete no resultado": {many(9, func(i int) []lm {
			id := fmt.Sprint(i)
			b := loopText("x")
			if i%2 == 0 {
				b["cache_control"] = lm{"type": "ephemeral"}
				b["text"] = "x\n" + reminder
			}
			return []lm{loopMsg("assistant", loopUse(id, "Read", lm{"file_path": "a"})), loopMsg("user", loopRes(id, []lm{b}))}
		}), 9, "Read"},
		"em paralelo, o turno inteiro": {many(9, func(i int) []lm {
			a, b := fmt.Sprint("a", i), fmt.Sprint("b", i)
			return []lm{loopMsg("assistant", loopUse(a, "Read", lm{"f": 1}), loopUse(b, "mcp__x__ver", lm{})), loopMsg("user", loopRes(b, "2"), loopRes(a, "1"))}
		}), 9, "Read, ver"},
		"em paralelo, uma muda": {many(9, func(i int) []lm {
			a, b := fmt.Sprint("a", i), fmt.Sprint("b", i)
			return []lm{loopMsg("assistant", loopUse(a, "Read", lm{"f": 1}), loopUse(b, "Read", lm{"f": 2})), loopMsg("user", loopRes(a, "1"), loopRes(b, fmt.Sprint(i)))}
		}), 1, "Read"},
		"sleep":                    {many(20, func(i int) []lm { return loopTurn(i, "sleep 30; cat x", "x") }), 0, ""},
		"echo waiting":             {many(20, func(i int) []lm { return loopTurn(i, "echo waiting", "waiting") }), 0, ""},
		"echo de outra coisa":      {many(20, func(i int) []lm { return loopTurn(i, "echo pronto", "pronto") }), 15, "Bash"},
		"nome parecido com espera": {many(20, func(i int) []lm { return loopTurn(i, "cat waitlist.txt", "x") }), 15, "Bash"},
		"ferramenta de espera": {many(20, func(i int) []lm {
			id := fmt.Sprint(i)
			return []lm{loopMsg("assistant", loopUse(id, "mcp__beth-ponte__ponte_aguardar", lm{})), loopMsg("user", loopRes(id, "nada"))}
		}), 0, ""},
	}
	for name, c := range cases {
		l := rtrLoopOf([]byte(loopJSON(c.ms)))
		if l.N != c.n || c.n > 0 && l.Tool != c.tool {
			t.Errorf("%s: %d %q, queria %d %q", name, l.N, l.Tool, c.n, c.tool)
		}
	}
	for _, bad := range []string{``, `[`, `"x"`, `null`, `[1,2]`, `{}`, `["a"]`, `[{"role":5}]`, `]`, `"]`} {
		rtrLoopOf([]byte(bad)) // não pode cair
	}
}

func loopBody(ms []lm) string { return `{"model":"flash","messages":` + loopJSON(ms) + `}` }

func TestClaudeRouterLoopPause(t *testing.T) {
	l := newRtrLab(t)
	send := func(n int, h ...string) (int, string) {
		st, out, _ := l.do("/v1/messages", loopBody(loopRun(n)), append([]string{"X-Claude-Code-Session-Id", "s1"}, h...)...)
		return st, out
	}
	events := func() []rtrEvent { return l.mem().Events }
	mode := func(m string) { cstMust(t, rtrChange(func(c *rtrCfg) error { c.Loop = m; return nil })) }
	if st, _ := send(7); st != 200 || len(events()) != 0 {
		t.Fatal(st, events())
	}
	for i := 8; i < 15; i++ {
		if st, _ := send(i); st != 200 {
			t.Fatal(i, st)
		}
	}
	if e := events(); len(e) != 1 || e[0].Kind != rtrEventLoop || e[0].N != 8 || e[0].Session != "s1" || e[0].Tool != "Bash" {
		t.Fatalf("%+v", e)
	}
	sent := l.a.n() + l.b.n()
	for i := 15; i < 18; i++ {
		st, out := send(i)
		if st != 400 || !strings.Contains(out, "invalid_request_error") || !strings.Contains(out, "Bash") || !strings.Contains(out, "Escreva uma mensagem") {
			t.Fatal(st, out)
		}
	}
	if l.a.n()+l.b.n() != sent {
		t.Fatal("o pedido pausado foi ao provedor")
	}
	if e := events(); len(e) != 2 || e[1].Kind != rtrEventPaused || e[1].N != 15 {
		t.Fatalf("%+v", e)
	}
	// nem descanso nem troca
	if d := l.mem(); len(d.Rests) != 0 {
		t.Fatalf("%+v", d.Rests)
	}
	// /compact, auxiliares e contagem passam
	for _, c := range []string{"compaction", "auxiliary"} {
		if st, out := send(20, "X-Claude-Code-Request-Class", c); st != 200 {
			t.Fatal(c, st, out)
		}
	}
	// subagente: aviso próprio
	if st, out := send(20, "X-Claude-Code-Request-Class", "subagent", "X-Claude-Code-Agent-Id", "ag1"); st != 400 || !strings.Contains(out, "subagente") {
		t.Fatal(st, out)
	}
	if e := events(); len(e) != 3 || !e[2].Sub {
		t.Fatalf("%+v", e)
	}
	// a mensagem da pessoa libera
	if st, out, _ := l.do("/v1/messages", loopBody(append(loopRun(20), loopPerson("continue"))), "X-Claude-Code-Session-Id", "s1"); st != 200 {
		t.Fatal(st, out)
	}
	mode(rtrLoopTell)
	if st, _ := send(30); st != 200 {
		t.Fatal("só avisar pausou", st)
	}
	n := len(events())
	mode(rtrLoopOff)
	if st, _ := send(30, "X-Claude-Code-Session-Id", "s2"); st != 200 || len(events()) != n {
		t.Fatal("desligado", st, len(events()), n)
	}
	// medidas: motivo próprio, fora da conta de falhas, e nada do conteúdo no disco
	var paused, total int
	for _, r := range l.rows(sent + 4) {
		total++
		if r.Why == rtrWhyLoop {
			paused++
			if r.Repeat != rtrLoopStop || r.Status != 400 {
				t.Errorf("%+v", r)
			}
		}
	}
	if paused != 4 {
		t.Fatalf("pausas medidas: %d", paused)
	}
	b := rtrBoardOf(filepath.Join(l.dir, rtrDirName), time.Now(), 1)
	j, _ := json.Marshal(b)
	if strings.Contains(string(j), `"laco"`) {
		t.Errorf("a pausa entrou no painel: %s", j)
	}
	_ = filepath.Walk(l.dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			if x, _ := os.ReadFile(p); strings.Contains(string(x), "com aspas") || strings.Contains(string(x), "tento de novo") {
				t.Errorf("conteúdo gravado em %s", p)
			}
		}
		return nil
	})
}

func TestClaudeRouterLoopStudio(t *testing.T) {
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	up := newRtrUp(t)
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), `{}`)
	_, err := cstSave(cstProvider{Name: "Alfa", BaseURL: up.URL, cstModels: cstModels{Main: "flash-a"}}, cstFakeA)
	cstMust(t, err)
	s := &server{hub: newHub(false)}
	call := func(path, body string) (int, rtrView) {
		r := httptest.NewRequest("POST", "/api/claude-studio/router"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, r, "")
		var v rtrView
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	if st, v := call("/on", `{}`); st != 200 || v.Loop != rtrLoopPause {
		t.Fatal(st, v.Loop)
	}
	for _, m := range []string{rtrLoopTell, rtrLoopOff, rtrLoopPause} {
		if st, v := call("/loop", `{"loop":"`+m+`"}`); st != 200 || v.Loop != m {
			t.Fatal(m, st, v.Loop)
		}
	}
	if st, _ := call("/loop", `{"loop":"outro"}`); st != 400 {
		t.Fatal(st)
	}
	// o aviso: sem terminal aberto, só o texto
	snap := &rtrSnap{cfg: rtrCfg{}}
	for _, c := range []struct {
		e    rtrEvent
		want string
	}{
		{rtrEvent{Kind: rtrEventLoop, Tool: "Bash", N: 8}, "Se chegar a 15"},
		{rtrEvent{Kind: rtrEventPaused, Tool: "Bash", N: 15}, "Escreva uma mensagem no terminal"},
		{rtrEvent{Kind: rtrEventPaused, Tool: "Bash", N: 15, Sub: true}, "Um subagente"},
	} {
		if got := snap.eventText(c.e, time.Now()); !strings.Contains(got, c.want) || !strings.Contains(got, "(Bash)") {
			t.Error(got)
		}
	}
	for w, ok := range map[string]bool{"terminal:12": true, "terminal:": false, "terminal:1x": false, "terminal:-1": false} {
		if studioTerminalRe.MatchString(w) != ok {
			t.Error(w)
		}
	}
}

// O aviso acha o terminal da conversa, diz o nome dele e, clicado, vai até lá.
func TestClaudeRouterLoopTerminal(t *testing.T) {
	cstLab(t)
	h := newHub(false)
	h.lastList = []byte(`{"panes":[{"pane_id":7},{"pane_id":8}]}`)
	oldHub, oldAct, oldNotice, oldAt := rtrHub.Load(), rtrNoticeAct, rtrNotice, rtrTold.at
	t.Cleanup(func() { rtrHub.Store(oldHub); rtrNoticeAct, rtrNotice, rtrTold.at = oldAct, oldNotice, oldAt })
	rtrHub.Store(h)
	cstRecords = func() []agentRecord {
		return []agentRecord{
			{SessionID: rqSID(0), Pane: 7, At: 5, Cwd: `C:\obra`},
			{SessionID: rqSID(1), Pane: 8, At: 1, Cwd: `C:\antiga`}, // o terminal 8 já é de outra conversa
			{SessionID: rqSID(2), Pane: 8, At: 9, Cwd: `C:\nova`},
			{SessionID: rqSID(3), Pane: 9, At: 9, Cwd: `C:\fechada`},
		}
	}
	for i, want := range []int{7, -1, 8, -1, -1} {
		if p, _ := h.rtrTerminal(rqSID(i)); p != want {
			t.Errorf("%d: %d, queria %d", i, p, want)
		}
	}
	var texts []string
	var click func()
	rtrNoticeAct = func(_, s string, f func()) { texts, click = append(texts, s), f }
	rtrNotice = func(_, s string) { texts = append(texts, s) }
	now := time.Now()
	rtrTold.at = now.Add(-time.Minute).UnixMilli()
	d := &rtrMemData{Events: []rtrEvent{
		{ID: now.UnixMilli(), At: now.UnixMilli(), Kind: rtrEventPaused, Session: rqSID(0), Tool: "Bash", N: 15},
		{ID: now.UnixMilli() + 1, At: now.UnixMilli() + 1, Kind: rtrEventPaused, Session: rqSID(3), Tool: "Bash", N: 15},
	}}
	s := &rtrSnap{}
	rtrTellEvents(context.Background(), s, d, now)
	if len(texts) != 2 || !strings.Contains(texts[0], "obra") || !strings.Contains(texts[0], "Clique para ir") || strings.Contains(texts[1], "Clique") || !strings.Contains(texts[1], "fechada") {
		t.Fatalf("%q", texts)
	}
	if n := s.news(d, now); len(n) != 2 || n[0].Pane != nil || n[1].Pane == nil || *n[1].Pane != 7 {
		t.Fatalf("%+v", n)
	}
	c := h.add()
	click()
	if got := drainUIOpen(c); !strings.Contains(got, "terminal:7") {
		t.Fatal(got)
	}
}

// loopBig: um pedido de ~4 MB que termina num laço de n.
func loopBig(n int) []byte {
	ms := []lm{loopPerson("oi")}
	for i := 0; i < 1000; i++ {
		ms = append(ms, loopTurn(1000+i, fmt.Sprint("cat ", i), strings.Repeat("linha \"de\" código\n", 200))...)
	}
	for i := 0; i < n; i++ {
		ms = append(ms, loopTurn(i, "ls", strings.Repeat("saída\n", 500))...)
	}
	return []byte(loopBody(ms))
}

func BenchmarkClaudeRouterLoop(b *testing.B) {
	for _, n := range []int{0, 15} {
		body := loopBig(n)
		_, _, _, msgs, err := rtrScan(body)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("contar/laco=%d/MB=%.1f", n, float64(len(body))/1e6), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				rtrLoopOf(msgs)
			}
		})
		b.Run(fmt.Sprintf("ler o pedido/laco=%d", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_, _, _, _, _ = rtrScan(body)
			}
		})
	}
}
