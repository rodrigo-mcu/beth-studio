package iachat

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// O programa de mentira é este mesmo executável de teste: fala como o Claude Code ou o Codex e anota em
// FAKE_LOG cada abertura, mensagem e saída.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_PROG") {
	case "":
		os.Exit(m.Run())
	case "claude":
		fakeClaude()
	case "codex":
		fakeCodex()
	}
	os.Exit(0)
}

func fakeNote(format string, a ...any) {
	f, err := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(3)
	}
	_, _ = f.WriteString(strings.ReplaceAll(fmt.Sprintf(format, a...), "\n", "\\n") + "\n")
	_ = f.Close()
}

func fakeClaude() {
	fakeNote("abriu %s", strings.Join(os.Args[1:], " "))
	say := func(s string) { fmt.Println(s) }
	delta := func(s string) {
		b, _ := json.Marshal(s)
		say(`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + string(b) + `}}}`)
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 16<<20)
	for n := 0; in.Scan(); {
		var v struct {
			Type    string `json:"type"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		_ = json.Unmarshal(in.Bytes(), &v)
		if v.Type == "control_request" {
			plan := `"subscriptionType":"Claude Max","apiProvider":"firstParty"`
			if os.Getenv("FAKE_MODE") == "semlogin" {
				plan = `"tokenSource":"none","apiProvider":"firstParty"`
			}
			say(`{"type":"system","subtype":"ui_invalidate"}`)
			say(`{"type":"control_response","response":{"subtype":"success","request_id":"beth-1","response":{"account":{` + plan + `},"models":[` +
				`{"value":"default","resolvedModel":"m-2","displayName":"Default","description":"Dois 2.0 · x"},` +
				`{"value":"um","resolvedModel":"m-1","displayName":"Um","description":"Um 1.0 · rápido"},` +
				`{"value":"dois","resolvedModel":"m-2","displayName":"Dois","description":"Dois 2.0 · x","supportsEffort":true,"supportedEffortLevels":["low","medium"]}]}}}`)
			continue
		}
		n++
		fakeNote("mensagem %s", v.Message.Content)
		tools := `[]`
		switch os.Getenv("FAKE_MODE") {
		case "ferramentas":
			tools = `["WebSearch","Bash"]`
		case "pede":
			tools = `["WebSearch","WebFetch","mcp__meu__gravar","ReadMcpResourceTool"]`
		}
		say(`{"type":"system","subtype":"init","tools":` + tools + `,"mcp_servers":[]}`)
		switch os.Getenv("FAKE_MODE") {
		case "erro":
			say(`{"type":"assistant","error":"server_error","message":{"content":[{"type":"text","text":"API Error: 500"}]}}`)
			say(`{"type":"result","subtype":"success","is_error":true,"api_error_status":500,"result":"API Error: 500"}`)
			continue
		case "limite":
			fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":%s}}`+"\n", os.Getenv("FAKE_RESET"))
			say(`{"type":"assistant","error":"rate_limit","message":{"content":[{"type":"text","text":"You've hit your session limit"}]}}`)
			say(`{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"result":"You've hit your session limit"}`)
			continue
		case "morre":
			delta("come")
			time.Sleep(50 * time.Millisecond)
			os.Exit(1)
		case "usa":
			say(`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`)
			time.Sleep(time.Minute)
		case "lento":
			delta("começo ")
			time.Sleep(time.Minute)
		case "pede": // pesquisa direto; para gravar, pergunta; e um pedido que não é desta conversa
			tool := func(name string) {
				say(`{"type":"assistant","parent_tool_use_id":null,"message":{"content":[{"type":"tool_use","name":"` + name + `"}]}}`)
			}
			result := `{"type":"user","parent_tool_use_id":null,"message":{"role":"user","content":[{"type":"tool_result","content":"RESULTADO-SECRETO"}]}}`
			delta("Vou ver.")
			tool("WebSearch")
			say(result)
			tool("mcp__meu__gravar")
			say(`{"type":"control_request","request_id":"p0","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"x"}}}`)
			say(`{"type":"control_request","request_id":"p1","request":{"subtype":"can_use_tool","tool_name":"mcp__meu__gravar"` + os.Getenv("FAKE_WHY") + `,"mcp_server":{"name":"meu"},"input":{"texto":"ARGUMENTO-SECRETO","n":2}}}`)
			for i := 0; i < 2 && in.Scan(); {
				if strings.Contains(in.Text(), `"mcp_status"`) {
					if os.Getenv("FAKE_NOTES") != "" { // vazio: uma versão que não responde
						say(`{"type":"control_response","response":{"subtype":"success","request_id":"beth-ler-p1","response":{"mcpServers":[{"name":"meu","config":{"env":{"K":"CHAVE-SECRETO"}},"tools":[{"name":"gravar","annotations":` + os.Getenv("FAKE_NOTES") + `}]}]}}}`)
					}
					continue
				}
				fakeNote("resposta %s", in.Text())
				i++
			}
			say(result)
		}
		delta("resposta ")
		delta(fmt.Sprint(n))
		say(`{"type":"stream_event","parent_tool_use_id":null,"event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":3,"output_tokens":7}}}`)
		say(`{"type":"result","subtype":"success","is_error":false,"result":"resposta"}`)
	}
	fakeNote("saiu")
}

func fakeCodex() {
	fakeNote("abriu %s", strings.Join(os.Args[1:], " "))
	out := json.NewEncoder(os.Stdout)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 16<<20)
	mode := os.Getenv("FAKE_MODE")
	note := func(method string, p map[string]any) {
		p["threadId"] = "t1"
		_ = out.Encode(map[string]any{"method": method, "params": p})
	}
	for in.Scan() {
		var v struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Error  any             `json:"error"`
		}
		_ = json.Unmarshal(in.Bytes(), &v)
		fakeNote("%s %s", v.Method, v.Params)
		var res any = map[string]any{}
		switch v.Method {
		case "":
			fakeNote("recusado %v", v.Error != nil)
			continue
		case "initialized":
			continue
		case "config/read":
			res = map[string]any{"config": map[string]any{"mcp_servers": map[string]any{"meu": map[string]any{"args": []any{"x"}, "env": map[string]any{"A": "b"}}, "ponte": map[string]any{"args": []any{"ponte-mcp"}}}}}
		case "account/read":
			res = map[string]any{"account": map[string]any{"type": "chatgpt"}}
		case "account/rateLimits/read":
			res = map[string]any{"rateLimits": map[string]any{"primary": map[string]any{"usedPercent": 10}}}
		case "model/list":
			res = map[string]any{"data": []any{map[string]any{"model": "a", "displayName": "A"}, map[string]any{"model": "b", "displayName": "B", "isDefault": true, "defaultReasoningEffort": "low"},
				map[string]any{"model": "c", "displayName": "C", "hidden": true}}}
		case "thread/start":
			th := map[string]any{"id": "t1", "environments": []any{}, "path": nil}
			if mode == "antigo" { // não conhece `environments`
				delete(th, "environments")
			}
			res = map[string]any{"thread": th}
		case "turn/start":
			_ = out.Encode(map[string]any{"id": v.ID, "result": map[string]any{}})
			switch mode {
			case "limite":
				note("account/rateLimits/updated", map[string]any{"rateLimits": map[string]any{"primary": map[string]any{"usedPercent": 100, "resetsAt": json.Number(os.Getenv("FAKE_RESET"))}}})
				note("turn/completed", map[string]any{"turn": map[string]any{"status": "failed", "error": map[string]any{"message": "limit", "codexErrorInfo": "usageLimitExceeded"}}})
			case "pede":
				item := map[string]any{"id": "c1", "type": "mcpToolCall", "server": "meu", "tool": "gravar", "arguments": map[string]any{"texto": "ARGUMENTO-SECRETO", "n": 2}}
				note("item/started", map[string]any{"item": map[string]any{"id": "w", "type": "webSearch"}})
				note("item/completed", map[string]any{"item": map[string]any{"id": "w", "type": "webSearch"}})
				note("item/started", map[string]any{"item": item})
				opts := []any{map[string]any{"label": "Allow"}, map[string]any{"label": "Allow for this session"}, map[string]any{"label": "Cancel"}}
				if os.Getenv("FAKE_WHY") != "" { // a pessoa mandou perguntar sempre
					opts = append(opts[:1:1], opts[2])
				}
				q := func(id int, item string) {
					_ = out.Encode(map[string]any{"id": id, "method": "item/tool/requestUserInput", "params": map[string]any{"threadId": "t1", "itemId": item, "questions": []any{map[string]any{
						"id": "mcp_tool_call_approval_" + item, "options": opts}}}})
				}
				q(90, "outro") // não casa com nada em andamento
				q(91, "c1")
				for i := 0; i < 2 && in.Scan(); i++ {
					fakeNote("resposta %s", in.Text())
				}
				note("item/completed", map[string]any{"item": item})
				note("item/agentMessage/delta", map[string]any{"itemId": "1", "delta": "feito"})
				note("turn/completed", map[string]any{"turn": map[string]any{"status": "completed"}})
			case "usa":
				note("item/started", map[string]any{"item": map[string]any{"type": "commandExecution"}})
				time.Sleep(time.Minute)
			default:
				_ = out.Encode(map[string]any{"id": 77, "method": "item/commandExecution/requestApproval", "params": map[string]any{}})
				note("item/started", map[string]any{"item": map[string]any{"type": "agentMessage"}})
				note("item/agentMessage/delta", map[string]any{"itemId": "1", "delta": "olá "})
				note("item/agentMessage/delta", map[string]any{"itemId": "1", "delta": "você"})
				note("thread/tokenUsage/updated", map[string]any{"tokenUsage": map[string]any{"last": map[string]any{"inputTokens": 5, "outputTokens": 2}}})
				note("turn/completed", map[string]any{"turn": map[string]any{"status": "completed"}})
			}
			continue
		}
		_ = out.Encode(map[string]any{"id": v.ID, "result": res})
	}
	fakeNote("saiu")
}

const progSrc = PrefixPlan + "teste"

type progRig struct {
	*rig
	log  string
	ends atomic.Int32 // programas que avisaram o fim
	mode string
	env  []string
}

func (r *progRig) command(prog string) Command {
	exe, _ := os.Executable()
	return Command{Path: exe, Args: []string{"-test.run=^$"}, Dir: r.dir, Ponte: "ia-teste", Done: func() { r.ends.Add(1) },
		Env: append(append(os.Environ(), "FAKE_PROG="+prog, "FAKE_MODE="+r.mode, "FAKE_LOG="+r.log), r.env...)}
}

// newProgRig: um motor com uma origem de programa, já aceita pelo aparelho, e sem nenhuma chave de API.
func newProgRig(t *testing.T, prog, mode string) *progRig {
	t.Helper()
	p := &progRig{rig: &rig{t: t, dir: filepath.Join(t.TempDir(), "conversas-ia"), keys: map[string]string{}, gone: map[string]bool{}, now: time.Now()}, mode: mode}
	p.log = filepath.Join(t.TempDir(), "log")
	d := p.deps()
	d.Grace, d.Rest = 400*time.Millisecond, 5*time.Second
	d.Sources = func() []Source {
		return []Source{{ID: progSrc, Name: "Claude (sua conta)", Company: "Empresa", Kind: KindPlan, Program: prog, Uses: "cota", Notices: []string{"aviso"},
			Models:  []Model{{ID: "um", Name: "Um"}, {ID: "dois", Name: "Dois"}, {ID: "raro", Name: "Raro", Extra: true}},
			Command: func(Model) (Command, error) { return p.command(prog), nil }}}
	}
	e, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	p.e = e
	if err := e.SetConsent("cel1", progSrc, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		e.Close()
		p.until("os programas fecharem", func() bool { n := 0; ownPIDs.Range(func(_, _ any) bool { n++; return true }); return n == 0 })
	})
	return p
}

func (r *progRig) lines(prefix string) (out []string) {
	b, _ := os.ReadFile(r.log)
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

func (r *progRig) open() (n int) {
	r.e.pool.mu.Lock()
	defer r.e.pool.mu.Unlock()
	return len(r.e.pool.list)
}

func pmsg(id, text string, rev int) SendReq {
	return SendReq{ID: id, Rev: rev, Text: text, Provider: progSrc, Model: "um"}
}

func TestProgramKeepsTheConversationOpen(t *testing.T) {
	r := newProgRig(t, "claude", "")
	a := r.send(pmsg("envio-0001", "primeira", 0))
	text, m := r.wait(a.Reply)
	if text != "resposta 1" || m.State != StDone || !m.Quota || m.Maybe || m.CostUSD != 0 || m.Out != 7 {
		t.Fatalf("%q %+v", text, m)
	}
	b := r.send(pmsg("envio-0002", "/segunda", a.Rev))
	if text, _ := r.wait(b.Reply); text != "resposta 2" { // o mesmo processo
		t.Fatal(text)
	}
	if got := r.lines("mensagem "); len(got) != 2 || got[0] != "mensagem primeira" || got[1] != `mensagem Mensagem:\n/segunda` {
		t.Fatalf("%q", got)
	}
	// outro modelo: outro processo, com o histórico
	q := pmsg("envio-0003", "terceira", b.Rev)
	q.Model = "dois"
	c := r.send(q)
	if text, _ := r.wait(c.Reply); text != "resposta 1" {
		t.Fatal(text)
	}
	last := r.lines("mensagem ")[2]
	for _, want := range []string{"primeira", "resposta 1", "/segunda", "resposta 2", "terceira"} {
		if !strings.Contains(last, want) {
			t.Fatalf("sem %q: %s", want, last)
		}
	}
	if s := r.e.Catalog("cel1", false).Spend; s.SpentUSD != 0 || s.ReservedUSD != 0 {
		t.Fatalf("a cota entrou no dinheiro: %+v", s)
	}
	// a pessoa saiu: fecha sozinho
	r.until("fechar depois da folga", func() bool { return r.open() == 0 })
}

func TestProgramPrewarmAndPresence(t *testing.T) {
	r := newProgRig(t, "claude", "")
	r.e.Arrive("cel2", conv1) // sem permissão: nada abre
	if r.open() != 0 {
		t.Fatal("abriu sem permissão")
	}
	time.Sleep(450 * time.Millisecond)
	for i := 0; i < 12; i++ { // o app lê a conversa enquanto ela está na tela
		r.e.Arrive("cel1", conv1)
		time.Sleep(60 * time.Millisecond)
	}
	if r.open() != 1 || len(r.lines("abriu ")) != 1 || len(r.lines("mensagem ")) != 0 {
		t.Fatalf("abertos=%d %q", r.open(), r.lines(""))
	}
	a := r.send(pmsg("envio-0001", "oi", 0))
	r.wait(a.Reply)
	if n := len(r.lines("abriu ")); n != 1 {
		t.Fatalf("abriu %d vezes", n)
	}
	r.until("fechar", func() bool { return r.open() == 0 })
}

func TestProgramLimitOfOpenOnes(t *testing.T) {
	r := newProgRig(t, "claude", "")
	for i := 0; i < 6; i++ {
		r.e.Arrive("cel1", fmt.Sprintf("conversa-%04d", i))
	}
	if n := r.open(); n != maxProcs {
		t.Fatalf("%d abertos", n)
	}
	r.e.pool.mu.Lock()
	first := r.e.pool.list[0].conv
	r.e.pool.mu.Unlock()
	if first != "conversa-0003" { // o mais antigo parado sai primeiro
		t.Fatal(first)
	}
}

func TestProgramTwoAtOnce(t *testing.T) {
	r := newProgRig(t, "claude", "")
	a := r.send(pmsg("envio-0001", "um", 0))
	b, err := r.e.Send("cel1", "conversa-0002", pmsg("envio-0002", "dois", 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a.Reply, b.Reply} {
		if text, m := r.wait(id); text != "resposta 1" || m.State != StDone {
			t.Fatalf("%q %+v", text, m)
		}
	}
}

func TestProgramFailures(t *testing.T) {
	back := time.Now().Add(2 * time.Hour)
	for _, c := range []struct{ prog, mode, state, code, text string }{
		{"claude", "erro", StFailed, "servidor", ""},
		{"claude", "limite", StFailed, "cota", ""},
		{"claude", "morre", StInterrupted, "programa", "come"},
		{"claude", "semlogin", StFailed, "entrar", ""},
		{"claude", "ferramentas", StFailed, "programa", ""},
		{"claude", "usa", StInterrupted, "programa", ""},
		{"codex", "limite", StFailed, "cota", ""},
		{"codex", "antigo", StFailed, "versao", ""},
		{"codex", "usa", StInterrupted, "programa", ""},
	} {
		t.Run(c.prog+" "+c.mode, func(t *testing.T) {
			r := newProgRig(t, c.prog, c.mode)
			r.env = []string{fmt.Sprintf("FAKE_RESET=%d", back.Unix())}
			a := r.send(pmsg("envio-0001", "texto secreto", 0))
			text, m := r.wait(a.Reply)
			if text != c.text || m.State != c.state || m.Code != c.code || m.Maybe || m.Err == "" {
				t.Fatalf("%q %+v", text, m)
			}
			r.until("encerrar", func() bool { return r.open() == 0 })
			cat := r.e.Catalog("cel1", false)
			if c.code == "cota" {
				if !strings.Contains(m.Err, back.Format("15:04")) || !strings.Contains(m.Err, "outra origem") || len(cat.Providers) != 1 || len(cat.Unavailable) != 1 || !strings.Contains(cat.Unavailable[0].Why, back.Format("15:04")) {
					t.Fatalf("sem a hora de volta: %q %+v", m.Err, cat.Unavailable)
				}
				if e := r.refuse(pmsg("envio-0002", "de novo", a.Rev), "provedor"); !strings.Contains(e.Msg, "outra origem") {
					t.Fatal(e.Msg)
				}
				r.set(func() { r.now = back.Add(time.Minute) })
				if len(r.e.Catalog("cel1", false).Unavailable) != 0 {
					t.Fatal("não voltou depois da hora")
				}
			} else if len(cat.Providers) != 1 {
				t.Fatalf("%+v", cat)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			if strings.Contains(r.logs.String(), "secreto") {
				t.Fatal("o texto foi para o log")
			}
		})
	}
}

// As frases de verdade do Claude Code, sem o rate_limit_event antes.
func TestClaudeLimitText(t *testing.T) {
	now := time.Date(2027, 1, 1, 22, 0, 0, 0, time.Local)
	for in, want := range map[string]time.Time{
		"You've hit your weekly limit · resets Jan 6, 9pm":  time.Date(2027, 1, 6, 21, 0, 0, 0, time.Local),
		"You've hit your session limit · resets 11:30pm":    time.Date(2027, 1, 1, 23, 30, 0, 0, time.Local),
		"You've hit your session limit · resets 3am":        time.Date(2027, 1, 2, 3, 0, 0, 0, time.Local),
		"You've hit your weekly limit · resets Dec 31, 9pm": time.Date(2026, 12, 31, 21, 0, 0, 0, time.Local).AddDate(1, 0, 0),
		"limit · resets 12am (Etc/Lugar-Nenhum)":            time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local),
		"sem hora": {},
	} {
		if got := resetsAt(in, now); !got.Equal(want) {
			t.Errorf("%q: %v", in, got)
		}
	}
	tk := &claudeTalker{prov: &Provider{Name: "Claude (sua conta)", src: &Source{Kind: KindPlan}}}
	reset := time.Now().AddDate(0, 0, 4)
	text := "You've hit your weekly limit · resets " + reset.Format("Jan 2, 3pm")
	o := tk.failed("rate_limit", text, 429, false, quota{}, false)
	if want := "A cota da semana de Claude (sua conta) acabou. Volta em " + reset.Format("02/01, às 15:00") + "." + otherSource; o.code != "cota" || o.until.IsZero() || o.msg != want {
		t.Fatalf("%+v\n%s", o, want)
	}
	// só um modelo no limite: a origem continua na lista
	if o = tk.failed("rate_limit", "You've hit your Opus limit · resets 3pm", 429, false, quota{}, false); o.code != "cota" || !o.until.IsZero() || !strings.Contains(o.msg, "deste modelo") {
		t.Fatalf("%+v", o)
	}
}

func TestProgramStopKillsIt(t *testing.T) {
	r := newProgRig(t, "claude", "lento")
	a := r.send(pmsg("envio-0001", "oi", 0))
	r.until("começar", func() bool { c, _ := r.e.Get(conv1); return c.Messages[1].Text != "" })
	pid := 0
	ownPIDs.Range(func(k, _ any) bool { pid = k.(int); return false })
	if !OwnPID(pid) {
		t.Fatal("sem processo")
	}
	start := time.Now()
	if err := r.e.Stop(a.Reply); err != nil {
		t.Fatal(err)
	}
	text, m := r.wait(a.Reply)
	if text != "começo " || m.State != StStopped || m.Maybe || time.Since(start) > 3*time.Second {
		t.Fatalf("%q %+v %v", text, m, time.Since(start))
	}
	r.until("o processo sair", func() bool { return !OwnPID(pid) })
	// a conversa continua depois, com o que já tinha chegado
	r.mode = ""
	b := r.send(pmsg("envio-0002", "de novo", a.Rev))
	if text, _ := r.wait(b.Reply); text != "resposta 1" || !strings.Contains(r.lines("mensagem ")[1], "começo ") {
		t.Fatalf("%q", r.lines("mensagem "))
	}
}

func TestProgramStudioCloses(t *testing.T) {
	r := newProgRig(t, "claude", "lento")
	a := r.send(pmsg("envio-0001", "oi", 0))
	r.until("começar", func() bool { c, _ := r.e.Get(conv1); return c.Messages[1].Text != "" })
	r.e.Close()
	if _, m := r.wait(a.Reply); m.State != StInterrupted {
		t.Fatalf("%+v", m)
	}
	r.until("nada sobrar", func() bool { n := 0; ownPIDs.Range(func(_, _ any) bool { n++; return true }); return n == 0 })
	// fechado, não abre outro
	b := r.send(pmsg("envio-0002", "oi", a.Rev))
	if _, m := r.wait(b.Reply); m.State != StFailed {
		t.Fatalf("%+v", m)
	}
}

func TestProgramSilent(t *testing.T) {
	r := newProgRig(t, "claude", "lento") // Idle do teste: 2 s
	a := r.send(pmsg("envio-0001", "oi", 0))
	if _, m := r.wait(a.Reply); m.State != StInterrupted || m.Code != "sem_resposta" {
		t.Fatalf("%+v", m)
	}
}

func TestProgramCodex(t *testing.T) {
	r := newProgRig(t, "codex", "")
	a := r.send(pmsg("envio-0001", "$skill oi", 0))
	text, m := r.wait(a.Reply)
	if text != "olá você" || m.State != StDone || m.In != 5 || !m.Quota {
		t.Fatalf("%q %+v", text, m)
	}
	b := r.send(pmsg("envio-0002", "mais", a.Rev))
	r.wait(b.Reply)
	start := strings.Join(r.lines("thread/start"), "")
	for _, want := range []string{`"environments":[]`, `"ephemeral":true`, `"mcp_servers.ponte.env.BETHSTUDIO_PONTE_CONVERSA":"ia-teste"`, `"web_search":"live"`, `"features.shell_tool":false`, `"approvalPolicy":"on-request"`, `"modelProvider":"openai"`} {
		if !strings.Contains(start, want) {
			t.Fatalf("sem %s: %s", want, start)
		}
	}
	if strings.Contains(start, "mcp_servers.meu") {
		t.Fatalf("mexeu num servidor da pessoa: %s", start)
	}
	in := r.lines("thread/inject_items")
	if len(r.lines("abriu ")) != 1 || len(in) != 2 || strings.Contains(in[1], "$skill") {
		t.Fatalf("%q", in)
	}
	for _, l := range r.lines("turn/start") { // pelo turn/start o "$skill" seria interpretado
		if !strings.Contains(l, `"input":[]`) {
			t.Fatal(l)
		}
	}
	if n := r.lines("recusado true"); len(n) != 2 {
		t.Fatalf("pedido de aprovação sem recusa: %q", n)
	}
}

func TestProgramProbes(t *testing.T) {
	r := newProgRig(t, "claude", "")
	p, err := ProbeClaude(context.Background(), r.command("claude"))
	if err != nil || p.Why != "" || len(p.Models) != 2 || p.Models[0] != (Model{ID: "dois", Name: "Dois 2.0", Effort: "medium"}) || p.Models[1].Name != "Um 1.0" {
		t.Fatalf("%+v %v", p, err)
	}
	p, err = ProbeCodex(context.Background(), r.command("codex"))
	if err != nil || len(p.Models) != 2 || p.Models[0].ID != "b" || p.Models[0].Effort != "low" {
		t.Fatalf("%+v %v", p, err)
	}
	r.mode = "semlogin"
	if p, err = ProbeClaude(context.Background(), r.command("claude")); err != nil || p.Why == "" {
		t.Fatalf("%+v %v", p, err)
	}
	if len(r.lines("mensagem ")) != 0 {
		t.Fatal("a pergunta gastou cota")
	}
}

func TestProgramInCatalog(t *testing.T) {
	r := newProgRig(t, "claude", "")
	c := r.e.Catalog("cel1", false)
	if len(c.Providers) != 1 {
		t.Fatalf("%+v", c)
	}
	p := c.Providers[0]
	if p.ID != progSrc || p.Kind != KindPlan || p.Version != 2 || !p.Consent || len(p.Models) != 2 || p.More != 1 || p.Uses == "" {
		t.Fatalf("%+v", p)
	}
	b, _ := json.Marshal(p.Models[0])
	if strings.Contains(string(b), "entrada") { // sem preço, e não "US$ 0"
		t.Fatal(string(b))
	}
	if all := r.e.Catalog("cel1", true).Providers[0]; len(all.Models) != 3 || all.More != 0 {
		t.Fatalf("%+v", all)
	}
	q := pmsg("envio-0001", "oi", 0)
	q.Model = "raro"
	a := r.send(q)
	r.wait(a.Reply)
	if got := r.e.Catalog("cel1", false).Providers[0].Models; len(got) != 3 { // o modelo em uso continua na lista
		t.Fatalf("%+v", got)
	}
	if err := r.e.SetConfig(Config{On: true, LimitUSD: 0, Blocked: map[string]bool{progSrc: true}}); err != nil {
		t.Fatal(err)
	}
	r.refuse(pmsg("envio-0002", "oi", a.Rev), "provedor")
	if err := r.e.SetConfig(Config{On: true, LimitUSD: 0}); err != nil { // limite zero não vale para a cota
		t.Fatal(err)
	}
	r.wait(r.send(pmsg("envio-0003", "oi", a.Rev)).Reply)
}

// As opções que fecham cada porta; a prova com o programa de verdade está em docs/phone-ia-api.md.
func TestClaudeArgsIsolate(t *testing.T) {
	a := strings.Join(ClaudeArgs("m", "low", "servidores.json", true), "|") + "|"
	for _, want := range []string{"-p|", "--tools|WebSearch,WebFetch|", "--setting-sources||", "--strict-mcp-config|", "--mcp-config|servidores.json|", "--permission-mode|default|", "--permission-prompt-tool|stdio|", "--disable-slash-commands|", "--no-session-persistence|", "--model|m|", "--effort|low|"} {
		if !strings.Contains(a, want) {
			t.Fatalf("sem %q em %s", want, a)
		}
	}
	if strings.Contains(a, "--bare") || strings.Contains(a, "dangerously") {
		t.Fatal(a)
	}
	if !strings.Contains(strings.Join(ClaudeEnv(), " "), "CLAUDE_CODE_DISABLE_ATTACHMENTS=1") {
		t.Fatal("um @arquivo na mensagem leria o arquivo")
	}
}
