package main

// O raciocínio com um servidor que não entende "adaptive": no Router (rtrFixThinking) e no perfil
// direto (claude_studio_thinking.go).

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixedCatalog(t *testing.T, base string) {
	was := cstCatalog
	cstCatalog = append(append([]cstCatalogItem(nil), was...), cstCatalogItem{ID: "falso", BaseURL: base, fixedThinking: true})
	t.Cleanup(func() { cstCatalog = was })
}

func TestClaudeRouterFixThinking(t *testing.T) {
	const ad = `{"type":"adaptive","display":"omitted"}`
	mk := func(think, rest string) string {
		return `{"model":"m",  "messages":[{"role":"user","content":"\"adaptive\" <é>"}],"thinking":` + think + `, ` + rest + `"stream":true}`
	}
	for name, c := range map[string]struct{ in, rest, want string }{
		"medium":              {ad, `"max_tokens":32000,"output_config":{"effort":"medium"},`, `8192`},
		"low":                 {ad, `"output_config":{"effort":"low"},"max_tokens":32000,`, `2048`},
		"high, metade":        {ad, `"max_tokens":32000,"output_config":{"effort":"high"},`, `16000`},
		"max":                 {ad, `"max_tokens":128000,"output_config":{"effort":"max"},`, `32768`},
		"sem esforço":         {ad, `"max_tokens":32000,`, `8192`},
		"esforço novo":        {ad, `"max_tokens":32000,"output_config":{"effort":"ultra"},`, `8192`},
		"no limite":           {ad, `"max_tokens":2048,`, `1024`},
		"não cabe":            {ad, `"max_tokens":2047,`, ``},
		"sem max_tokens":      {ad, ``, ``},
		"desligado":           {`{"type":"disabled"}`, `"max_tokens":32000,`, ``},
		"já fixo":             {`{"type":"enabled","budget_tokens":5000}`, `"max_tokens":32000,`, ``},
		"ferramenta forçada":  {ad, `"max_tokens":32000,"tool_choice":{"type":"tool","name":"x"},`, ``},
		"qualquer ferramenta": {ad, `"max_tokens":32000,"tool_choice":{"type":"any"},`, ``},
		"ferramenta livre":    {ad, `"max_tokens":32000,"tool_choice":{"type":"auto"},`, `8192`},
	} {
		in := mk(c.in, c.rest)
		out, _, ok := rtrFixThinking([]byte(in), rtrThink{})
		want := in
		if c.want != "" {
			want = mk(`{"type":"enabled","budget_tokens":`+c.want+`}`, c.rest)
		}
		if ok != (c.want != "") || string(out) != want {
			t.Errorf("%s: %v\n%s\n%s", name, ok, out, want)
		}
	}
	for _, in := range []string{`{"model":"m","max_tokens":32000,"messages":["adaptive"]}`, `"adaptive"`, `{"thinking":"adaptive"`, ``} {
		if out, _, ok := rtrFixThinking([]byte(in), rtrThink{}); ok || string(out) != in {
			t.Errorf("mudou %s", in)
		}
	}
	if !cstFixedThinking(cstProvider{BaseURL: "https://inference.compute.cheap/anthropic"}) || cstFixedThinking(cstProvider{BaseURL: "https://api.silkcompute.com"}) {
		t.Error("o ajuste é só do Compute Cheap")
	}
}

func TestClaudeRouterThinkingPerProvider(t *testing.T) {
	l := newRtrLab(t)
	fixedCatalog(t, l.a.URL)
	// o histórico tem um turno sem raciocínio e um com o de outro servidor: passam como estão
	const tail = `"max_tokens":32000,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"1","name":"x","input":{}}]},{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"de-outro=="}]},{"role":"user","content":"oi"}]}`
	const body = `{"model":"flash","thinking":{"type":"adaptive","display":"omitted"},` + tail
	fixed := `{"model":"flash-a","thinking":{"type":"enabled","budget_tokens":8192},` + tail
	plain := strings.Replace(body, `"flash"`, `"flash-a"`, 1)
	send := func(b string, h ...string) (int, string) {
		st, out, _ := l.do("/v1/messages", b, append([]string{"X-Claude-Code-Session-Id", "s1"}, h...)...)
		return st, out
	}
	const sse = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5}}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\",\"signature\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"SEGREDO\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"abc==\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	l.a.set(rtrSSE(sse, nil))
	if st, out := send(body); st != 200 || out != sse {
		t.Fatalf("a resposta mudou: %d %q", st, out)
	}
	if _, got := l.a.last(); string(got) != fixed {
		t.Fatalf("%s", got)
	}
	// sem raciocínio pedido, nada muda; e a contagem de tokens também não
	l.a.set(nil)
	off := strings.Replace(body, `{"type":"adaptive","display":"omitted"}`, `{"type":"disabled"}`, 1)
	send(off)
	if _, got := l.a.last(); string(got) != strings.Replace(off, `"flash"`, `"flash-a"`, 1) {
		t.Fatalf("%s", got)
	}
	l.do("/v1/messages/count_tokens", body)
	if _, got := l.a.last(); string(got) != plain {
		t.Fatalf("%s", got)
	}
	// o servidor recusa o ajuste: o mesmo pedido responde, no mesmo provedor, sem aviso nem descanso
	var mu sync.Mutex
	var seen []string
	refuse := func(why string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			_, b := l.a.last()
			mu.Lock()
			seen = append(seen, string(b))
			mu.Unlock()
			if strings.Contains(string(b), `"enabled"`) {
				rtrSays(400, `{"type":"error","error":{"type":"invalid_request_error","message":"`+why+`"}}`)(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"type":"message","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":7,"output_tokens":3}}`)
		}
	}
	l.a.set(refuse("messages.1: Expected `thinking`, but found `tool_use`"))
	nb := l.b.n()
	if st, out := send(body); st != 200 {
		t.Fatal(st, out)
	}
	// a segunda tentativa tira o bloco do outro servidor, e a mensagem que ficaria vazia ganha um texto
	cut := strings.Replace(fixed, `{"type":"thinking","thinking":"","signature":"de-outro=="}`, `{"type":"text","text":"(no content)"}`, 1)
	if len(seen) != 3 || seen[0] != fixed || seen[1] != cut || seen[2] != plain {
		t.Fatalf("%q", seen)
	}
	if send(body); len(seen) != 4 || seen[3] != plain {
		t.Fatalf("insistiu no ajuste recusado: %d", len(seen))
	}
	if send(body, "X-Claude-Code-Session-Id", "outra"); len(seen) != 7 {
		t.Fatalf("a recusa de uma conversa valeu para outra: %d", len(seen))
	}
	l.later(rtrThinkOffFor + time.Minute)
	if send(body); len(seen) != 10 {
		t.Fatalf("não tentou de novo depois do prazo: %d", len(seen))
	}
	if d := l.mem(); l.b.n() != nb || len(d.Rests) != 0 || len(d.Events) != 0 {
		t.Fatalf("a recusa do ajuste virou falha do provedor: %+v", d)
	}
	// recusado com e sem o ajuste: vale o segundo erro, e o ajuste não é o culpado
	l.a.set(rtrSays(400, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long"}}`))
	if st, out := send(body, "X-Claude-Code-Session-Id", "longa"); st != 400 || !strings.Contains(out, "too long") {
		t.Fatal(st, out)
	}
	if f, off := l.srv.proxy.mem.thinkForm(l.ida+"|longa|", 1); off || f.Low {
		t.Error("culpou o ajuste por outro erro")
	}
	// troca de provedor: cada um com o seu
	l.a.set(rtrSays(402, `{}`))
	if st, _ := send(body, "X-Claude-Code-Session-Id", "troca"); st != 200 {
		t.Fatal(st)
	}
	if _, got := l.b.last(); string(got) != strings.Replace(body, `"flash"`, `"vend/flash-b"`, 1) {
		t.Fatalf("o ajuste de um provedor foi para o outro: %s", got)
	}
	// as medidas
	rows := l.rows(10)
	yes, no, think := 0, 0, map[string]int{}
	for _, r := range rows {
		if r.Thought != nil && *r.Thought {
			yes++
		} else if r.Thought != nil {
			no++
		}
		think[r.Think]++
		if r.Kind == "count" && (r.Thought != nil || r.Think != "") {
			t.Errorf("%+v", r)
		}
	}
	if yes != 1 || no != 6 || think["ligado"] != 2 || think["limite_menor"] != 1 || think["recusado"] != 3 || think["pausado"] != 1 || think["sem_antigos"] != 0 {
		t.Errorf("com raciocínio %d, sem %d, %v", yes, no, think)
	}
	for _, f := range rtrStatsFiles(filepath.Join(l.dir, rtrDirName)) {
		if b, _ := os.ReadFile(filepath.Join(l.dir, rtrDirName, f)); strings.Contains(string(b), "SEGREDO") {
			t.Error("o raciocínio foi gravado")
		}
	}
	m := &rtrMeter{}
	m.feed([]byte(`{"content":[{"type":"thinking","thinking":"x"},{"type":"text","text":"y"}],"usage":{}}`), time.Now())
	if m.end(); !m.thought {
		t.Error("resposta inteira com raciocínio")
	}
}

func TestClaudeStudioDirectThinking(t *testing.T) {
	fixedCatalog(t, "http://fixo.test/api")
	fix := cstProvider{ID: "p1", BaseURL: "http://fixo.test/api", cstModels: cstModels{Main: "flash", Haiku: "mini", Context: 1048576, Output: 32000}}
	other := cstProvider{ID: "p2", BaseURL: "http://outro.test", cstModels: cstModels{Main: "flash", Context: 1048576}}
	const start = `{"modelOverrides":{"claude-opus-4-7":"meu"},"env":{"X":"1"},"model":"flash","modelPicker":{"options":[]},"permissions":{"a":1}}`
	read := func(b []byte) (cstCfg, map[string]any, map[string]any) {
		t.Helper()
		c, err := cstReadCfg(b)
		cstMust(t, err)
		var m map[string]any
		cstMust(t, json.Unmarshal(b, &m))
		return c, m, m["env"].(map[string]any)
	}
	on, err := cstApply([]byte(start), fix, "ajuda")
	cstMust(t, err)
	c, m, e := read(on)
	ov := m["modelOverrides"].(map[string]any)
	if ov["claude-sonnet-4-6"] != "flash" || ov["claude-opus-4-7"] != "meu" || e[envFixed] != "1" || e[envBudget] != "8192" ||
		e["ANTHROPIC_DEFAULT_MODEL"] != "flash[1m]" || e["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "mini" || m["model"] != "flash[1m]" || !strings.Contains(string(on), `"model": "flash[1m]"`) {
		t.Fatalf("%s", on)
	}
	if strings.Contains(string(cstThinkPicker(fix, true)), `"model":"flash"`) || !strings.Contains(string(cstThinkPicker(fix, true)), `"model":"flash[1m]"`) {
		t.Errorf("%s", cstThinkPicker(fix, true))
	}
	// lido de volta, é o mesmo provedor do cadastro
	if !c.Thinking || c.full() != fix.full() || c.Pinned != "flash" || cstStale(c, fix, "ajuda") {
		t.Fatalf("%+v", c)
	}
	if again, _ := cstApply(on, fix, "ajuda"); string(again) != string(on) {
		t.Errorf("aplicar de novo mudou:\n%s\n%s", on, again)
	}
	// o perfil de antes desta versão aparece como desatualizado
	oldCfg := c
	oldCfg.Thinking = false
	if !cstStale(oldCfg, fix, "ajuda") {
		t.Error("o perfil sem o ajuste devia pedir para aplicar")
	}
	// sai para outro provedor: nada do ajuste fica valendo, e o que era da pessoa fica
	off, err := cstApply(on, other, "ajuda")
	cstMust(t, err)
	c, m, e = read(off)
	ov = m["modelOverrides"].(map[string]any)
	if c.Thinking || len(ov) != 1 || ov["claude-opus-4-7"] != "meu" || e[envFixed] != "" || e[envBudget] != "" || e["ANTHROPIC_DEFAULT_MODEL"] != "flash" || m["model"] != "flash" || cstStale(c, other, "ajuda") {
		t.Fatalf("%s", off)
	}
	// "Voltar"
	back, err := cstRestore(on, []byte(start))
	cstMust(t, err)
	if _, m, _ = read(back); len(m["modelOverrides"].(map[string]any)) != 1 {
		t.Errorf("%s", back)
	}
	// o limite da pessoa fica, na entrada e na saída
	mine, _ := cstApply([]byte(`{"env":{"MAX_THINKING_TOKENS":"4000"}}`), fix, "")
	mine, _ = cstApply(mine, other, "")
	if _, _, e = read(mine); e[envBudget] != "4000" {
		t.Errorf("%s", mine)
	}
	// janela menor, ou resposta curta: fica como estava
	for _, p := range []cstModels{{Main: "k", Context: 262144}, {Main: "k", Output: 8192}} {
		b, _ := cstApply([]byte(`{}`), cstProvider{BaseURL: fix.BaseURL, cstModels: p}, "")
		if c, m, _ := read(b); c.Thinking || m["modelOverrides"] != nil || c.Main != "k" {
			t.Errorf("%s", b)
		}
	}
	// o modelo do Opus, quando é outro
	fix.Opus = "grande[1m]"
	b, _ := cstApply([]byte(`{}`), fix, "")
	if c, m, e := read(b); c.full() != fix.full() || e["ANTHROPIC_DEFAULT_OPUS_MODEL"] != "grande[1m]" || m["modelOverrides"].(map[string]any)[cstThinkOther] != "grande[1m]" {
		t.Errorf("%s", b)
	}
}

// O Claude Code de verdade, uma pergunta só, com um servidor falso: o perfil direto manda "enabled" e
// a janela continua de 1 milhão; pelo Router, o ajuste é dele e a resposta com raciocínio passa.
func TestClaudeStudioThinkingLive(t *testing.T) {
	exe := os.Getenv("BETHSTUDIO_TEST_CLAUDE")
	if exe == "" || runtime.GOOS != "windows" {
		t.Skip("defina BETHSTUDIO_TEST_CLAUDE")
	}
	l := newRtrLab(t)
	const M = "deepseek-v4.1-flash-1214-uncensored"
	type sent struct {
		Model    string
		Max      int `json:"max_tokens"`
		Thinking struct {
			Type   string
			Budget int `json:"budget_tokens"`
		}
	}
	var last sent
	l.a.set(func(w http.ResponseWriter, r *http.Request) {
		_, b := l.a.last()
		last = sent{}
		_ = json.Unmarshal(b, &last)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, d := range []string{
			`{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"PENSEI-NISSO"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"abc"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"pronto"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}}`,
			`{"type":"message_stop"}`,
		} {
			typ, _, _ := strings.Cut(strings.TrimPrefix(d, `{"type":"`), `"`)
			_, _ = io.WriteString(w, "event: "+typ+"\ndata: "+d+"\n\n")
		}
	})
	run := func(settings []byte) string {
		t.Helper()
		prof := t.TempDir()
		cstWrite(t, filepath.Join(prof, "settings.json"), string(settings))
		cmd := exec.Command(exe, "-p", "oi", "--output-format", "stream-json", "--verbose")
		cmd.Dir = t.TempDir()
		for _, kv := range os.Environ() {
			u := strings.ToUpper(kv)
			if !strings.HasPrefix(u, "ANTHROPIC") && !strings.HasPrefix(u, "CLAUDE") && !strings.HasPrefix(u, "MAX_THINKING") && !strings.HasPrefix(u, "WEZTERM") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+prof, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out[max(0, len(out)-800):])
		}
		return string(out)
	}
	p := cstProvider{ID: "p1", BaseURL: l.a.URL, cstModels: cstModels{Main: M, Context: 1048576, Output: 32000}}
	conf := func(p cstProvider, helper string) []byte {
		b, err := cstApply([]byte(`{}`), p, helper)
		cstMust(t, err)
		return b
	}
	run(conf(p, "echo falsa"))
	if last.Model != M || last.Thinking.Type != "adaptive" {
		t.Fatalf("antes: %+v (o Claude Code mudou?)", last)
	}
	fixedCatalog(t, l.a.URL)
	out := run(conf(p, "echo falsa"))
	if last.Model != M || last.Thinking.Type != "enabled" || last.Thinking.Budget != 8192 || !strings.Contains(out, `"contextWindow":1000000`) || !strings.Contains(out, "PENSEI-NISSO") {
		t.Errorf("direto: %+v\n%s", last, out[max(0, len(out)-900):])
	}
	t.Logf("direto: %+v", last)
	out = run(conf(cstProvider{ID: rtrID, BaseURL: l.url, cstModels: cstModels{Main: "flash"}}, "echo "+rtrTestToken))
	if last.Model != "flash-a" || last.Thinking.Type != "enabled" || last.Thinking.Budget < 1024 || last.Thinking.Budget >= last.Max || !strings.Contains(out, "PENSEI-NISSO") || !strings.Contains(out, "pronto") {
		t.Errorf("Router: %+v\n%s", last, out[max(0, len(out)-900):])
	}
	t.Logf("Router: %+v", last)
	for _, r := range l.rows(1) {
		if r.Class == "main" && (r.Thought == nil || !*r.Thought || r.Think != "ligado") {
			t.Errorf("%+v", r)
		}
	}
}

func BenchmarkClaudeRouterFixThinking(b *testing.B) {
	body := []byte(strings.Replace(string(loopBig(0)), `{"model"`, `{"max_tokens":32000,"thinking":{"type":"adaptive"},"model"`, 1))
	for i := 0; i < b.N; i++ {
		if _, _, ok := rtrFixThinking(body, rtrThink{}); !ok {
			b.Fatal("não mudou")
		}
	}
}
