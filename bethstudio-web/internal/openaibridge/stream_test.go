package openaibridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// got é o que o Claude Code teria montado a partir dos eventos.
type got struct {
	Blocks []map[string]any
	Stop   string
	Delta  map[string]any
	Usage  map[string]any
	Err    map[string]any
	Names  []string
	Done   bool
}

// readClaude confere a sequência com as regras da documentação da Anthropic e monta a mensagem.
func readClaude(t testing.TB, b []byte) got {
	t.Helper()
	var g got
	open, args := -1, ""
	for _, ev := range strings.Split(string(b), "\n\n") {
		if ev == "" {
			continue
		}
		head, data, ok := strings.Cut(ev, "\ndata: ")
		name := strings.TrimPrefix(head, "event: ")
		var e struct {
			Type    string
			Index   int
			Message map[string]any
			Block   map[string]any `json:"content_block"`
			Delta   map[string]any
			Usage   map[string]any
			Error   map[string]any
		}
		if err := json.Unmarshal([]byte(data), &e); !ok || err != nil || e.Type != name {
			t.Fatalf("evento malformado: %q (%v)", ev, err)
		}
		if g.Done || g.Err != nil {
			t.Fatalf("evento depois do fim: %s", name)
		}
		if name != "ping" {
			g.Names = append(g.Names, name)
		}
		if first := g.Names; len(first) == 1 && first[0] != "message_start" && first[0] != "error" || len(first) == 0 {
			t.Fatalf("começou com %s", name)
		}
		switch name {
		case "message_start":
			if len(g.Names) != 1 || e.Message["role"] != "assistant" || e.Message["usage"] == nil {
				t.Fatalf("message_start: %s", data)
			}
		case "content_block_start":
			if open >= 0 || e.Index != len(g.Blocks) {
				t.Fatalf("bloco %d aberto com %d ainda aberto; já houve %d", e.Index, open, len(g.Blocks))
			}
			open, args = e.Index, ""
			g.Blocks = append(g.Blocks, e.Block)
		case "content_block_delta":
			if e.Index != open {
				t.Fatalf("delta do bloco %d com o %d aberto", e.Index, open)
			}
			blk := g.Blocks[open]
			want := map[string]string{"text_delta": "text", "thinking_delta": "thinking", "signature_delta": "thinking", "input_json_delta": "tool_use"}[e.Delta["type"].(string)]
			if blk["type"] != want {
				t.Fatalf("%v num bloco %v", e.Delta["type"], blk["type"])
			}
			switch e.Delta["type"] {
			case "text_delta":
				blk["text"] = blk["text"].(string) + e.Delta["text"].(string)
			case "thinking_delta":
				blk["thinking"] = blk["thinking"].(string) + e.Delta["thinking"].(string)
			case "signature_delta":
				blk["signature"] = e.Delta["signature"]
			case "input_json_delta":
				args += e.Delta["partial_json"].(string)
			}
		case "content_block_stop":
			if e.Index != open {
				t.Fatalf("fim do bloco %d com o %d aberto", e.Index, open)
			}
			if g.Blocks[open]["type"] == "tool_use" {
				var in any
				if json.Unmarshal([]byte(args), &in) == nil {
					g.Blocks[open]["input"] = in
				} else {
					g.Blocks[open]["input"] = "cortado: " + args
				}
			}
			open = -1
		case "message_delta":
			if open >= 0 {
				t.Fatal("message_delta com bloco aberto")
			}
			g.Delta, g.Usage = e.Delta, e.Usage
			g.Stop = e.Delta["stop_reason"].(string)
		case "message_stop":
			if g.Stop == "" {
				t.Fatal("message_stop sem message_delta")
			}
			g.Done = true
		case "error":
			g.Err = e.Error
		case "ping":
		default:
			t.Fatalf("evento desconhecido: %s", name)
		}
	}
	return g
}

func request(t testing.TB, o Options, extra string) *Request {
	t.Helper()
	r, bad := Convert([]byte(`{"model":"claude-x","max_tokens":100,"stream":true,`+extra+`"messages":[{"role":"user","content":"x"}]}`), o)
	if bad != nil {
		t.Fatal(bad)
	}
	return r
}

const thinking = `"thinking":{"type":"adaptive","display":"summarized"},`

func run(t testing.TB, r *Request, sse string) (got, *Stream, error) {
	t.Helper()
	s := r.NewStream()
	out := bytes.Clone(s.Feed([]byte(sse)))
	end, err := s.Close()
	return readClaude(t, append(out, end...)), s, err
}

func sse(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		var x struct{ Type string }
		_ = json.Unmarshal([]byte(e), &x)
		if x.Type != "" {
			b.WriteString("event: " + x.Type + "\n")
		}
		b.WriteString("data: " + e + "\n\n")
	}
	return b.String()
}

const done = `{"type":"response.completed","response":{"id":"resp_falso","status":"completed","usage":{"input_tokens":12000,"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000},"output_tokens":300,"output_tokens_details":{"reasoning_tokens":120},"total_tokens":12300}}}`

// full: raciocínio, texto e duas chamadas intercaladas.
var full = sse(
	`{"type":"response.created","response":{"id":"resp_falso","status":"in_progress","usage":null}}`,
	`{"type":"response.in_progress","response":{"id":"resp_falso"}}`,
	`{"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"parcial"}}`,
	`{"type":"response.reasoning_summary_part.added","output_index":0,"summary_index":0,"part":{"type":"summary_text","text":""}}`,
	`{"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":0,"delta":"Pen"}`,
	`{"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":0,"delta":"sar"}`,
	`{"type":"response.reasoning_summary_text.done","output_index":0,"summary_index":0,"text":"Pensar"}`,
	`{"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":1,"delta":"Agir"}`,
	`{"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"CIFRADO=="}}`,
	`{"type":"response.output_item.added","output_index":1,"item":{"type":"message","id":"msg_1","role":"assistant","content":[]}}`,
	`{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"Olá \"você\" 🚀\n"}`,
	`{"type":"response.output_text.done","output_index":1,"content_index":0,"text":"Olá \"você\" 🚀\n"}`,
	`{"type":"response.output_item.done","output_index":1,"item":{"type":"message","content":[{"type":"output_text","text":"Olá \"você\" 🚀\n"}]}}`,
	`{"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"Ler","arguments":""}}`,
	`{"type":"response.output_item.added","output_index":3,"item":{"type":"function_call","id":"fc_2","call_id":"call_2","name":"Ver","arguments":""}}`,
	`{"type":"response.function_call_arguments.delta","output_index":3,"item_id":"fc_2","delta":"{\"b\":"}`,
	`{"type":"response.function_call_arguments.delta","output_index":2,"item_id":"fc_1","delta":"{\"a\":"}`,
	`{"type":"response.function_call_arguments.delta","output_index":3,"item_id":"fc_2","delta":"2}"}`,
	`{"type":"response.output_item.done","output_index":3,"item":{"type":"function_call","call_id":"call_2","name":"Ver","arguments":"{\"b\":2}"}}`,
	`{"type":"response.function_call_arguments.delta","output_index":2,"item_id":"fc_1","delta":"1}"}`,
	`{"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","call_id":"call_1","name":"Ler","arguments":"{\"a\":1}"}}`,
	done)

const fullWant = `[
 {"type":"thinking","thinking":"Pensar\n\nAgir","signature":"SIG"},
 {"type":"text","text":"Olá \"você\" 🚀\n"},
 {"type":"tool_use","id":"call_1","name":"Ler","input":{"a":1}},
 {"type":"tool_use","id":"call_2","name":"Ver","input":{"b":2}}]`

func checkBlocks(t testing.TB, blocks []map[string]any, want string) {
	t.Helper()
	b, _ := json.Marshal(blocks)
	b = regexp.MustCompile(`"signature":"[^"]*"`).ReplaceAll(b, []byte(`"signature":"SIG"`))
	var a, w any
	_ = json.Unmarshal(b, &a)
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(w)
	if !bytes.Equal(x, y) {
		t.Fatalf("blocos\nvieram:    %s\nesperados: %s", x, y)
	}
}

func TestStreamFull(t *testing.T) {
	g, s, err := run(t, request(t, Options{}, thinking), full)
	if err != nil || !g.Done || g.Stop != "tool_use" {
		t.Fatalf("%v %+v", err, g)
	}
	checkBlocks(t, g.Blocks, fullWant)
	sig, ok := parseSignature(g.Blocks[0]["signature"].(string), (&Options{}).origin())
	if !ok || sig.id != "rs_1" || sig.enc != "CIFRADO==" || fmt.Sprint(sig.split("Pensar\n\nAgir")) != "[Pensar Agir]" {
		t.Errorf("assinatura: %+v", sig)
	}
	same(t, "uso", any(g.Usage), `{"input_tokens":1000,"cache_read_input_tokens":4000,"cache_creation_input_tokens":7000,"output_tokens":300}`)
	if u := s.Usage(); u.Reasoning != 120 || u.In != 1000 {
		t.Errorf("%+v", u)
	}
}

// O cliente que não pediu raciocínio não recebe blocos thinking.
func TestStreamNoThinking(t *testing.T) {
	g, _, _ := run(t, request(t, Options{}, ""), full)
	if len(g.Blocks) != 3 || g.Blocks[0]["type"] != "text" {
		t.Errorf("%v", g.Blocks)
	}
}

func TestStreamEveryCut(t *testing.T) {
	for _, src := range []string{full, strings.ReplaceAll(full, "\n", "\r\n")} {
		for i := range len(src) + 1 {
			s := request(t, Options{}, thinking).NewStream()
			out := bytes.Clone(s.Feed([]byte(src[:i])))
			out = append(out, s.Feed([]byte(src[i:]))...)
			g := readClaude(t, out)
			if !g.Done {
				t.Fatalf("corte em %d: não terminou", i)
			}
			checkBlocks(t, g.Blocks, fullWant)
		}
	}
}

// A conexão que cai em qualquer byte: a sequência continua válida e nunca parece um fim normal.
func TestStreamEveryDrop(t *testing.T) {
	last := strings.LastIndex(full, "}") // com o JSON final inteiro, falta só a linha em branco
	for i := range last {
		g, s, err := run(t, request(t, Options{}, thinking), full[:i])
		if !errors.Is(err, ErrCut) || g.Done || s.Done() {
			t.Fatalf("queda em %d: %v %+v", i, err, g)
		}
	}
}

func TestStreamPing(t *testing.T) {
	s := request(t, Options{}, thinking).NewStream()
	if s.Feed([]byte(sse(`{"type":"response.created","response":{}}`))) != nil {
		t.Error("o começo tem de esperar o primeiro conteúdo")
	}
	out := bytes.Clone(s.Ping())
	i := strings.Index(full, "event: response.reasoning_summary_text.done")
	out = append(out, s.Feed([]byte(full[:i]))...)
	out = append(out, s.Ping()...)
	out = append(out, s.Feed([]byte(full[i:]))...)
	if g := readClaude(t, out); !g.Done || strings.Count(string(out), "event: ping") != 2 {
		t.Error("ping no meio quebrou a sequência")
	}
	if s.Ping() != nil {
		t.Error("ping depois do fim")
	}
}

func TestStreamEnds(t *testing.T) {
	text := `{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"abc"}`
	refusal := `{"type":"response.refusal.delta","output_index":0,"content_index":0,"delta":"Não posso."}`
	added := `{"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","call_id":"c","name":"X","arguments":""}}`
	incomplete := func(why string) string {
		return `{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"` + why + `"},"usage":{"input_tokens":5,"output_tokens":7}}}`
	}
	for _, c := range []struct {
		name, sse, stop string
		blocks          int
	}{
		{"normal", sse(text, done), "end_turn", 1},
		{"cortada", sse(text, incomplete("max_output_tokens")), "max_tokens", 1},
		{"cortada na ferramenta", sse(text, added, `{"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"a"}`, incomplete("max_output_tokens")), "max_tokens", 2},
		{"filtro", sse(text, incomplete("content_filter")), "refusal", 1},
		{"recusa", sse(refusal, done), "refusal", 1},
		{"ferramenta sem argumentos", sse(added, `{"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"c","name":"X","arguments":""}}`, done), "tool_use", 1},
		{"só o item inteiro", sse(`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","content":[{"type":"output_text","text":"abc"}]}}`, done), "end_turn", 1},
		{"sem linha event e sem separar", "data: " + text + "\ndata: " + done + "\n\n", "end_turn", 1},
		{"vazia", sse(done), "end_turn", 0},
	} {
		g, _, err := run(t, request(t, Options{}, ""), c.sse)
		if err != nil || g.Stop != c.stop || len(g.Blocks) != c.blocks {
			t.Errorf("%s: %v %s %v", c.name, err, g.Stop, g.Blocks)
		}
		if c.name == "ferramenta sem argumentos" {
			same(t, c.name, g.Blocks[0]["input"], `{}`)
		}
		if c.name == "recusa" {
			same(t, c.name, g.Delta["stop_details"], `{"type":"refusal","category":null,"explanation":"Não posso."}`)
		}
	}
}

func TestStreamErrors(t *testing.T) {
	text := `{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"abc"}`
	for _, c := range []struct{ name, sse, typ string }{
		{"antes", sse(`{"type":"response.created"}`, `{"type":"response.failed","response":{"status":"failed","error":{"code":"rate_limit_exceeded","message":"Rate limit reached"}}}`), "rate_limit_error"},
		{"no meio", sse(text, `{"type":"error","code":"server_error","message":"falhou","param":null}`), "api_error"},
		{"aninhado", sse(text, `{"type":"error","error":{"type":"insufficient_quota","code":"credit_balance_exhausted","message":"sem saldo"}}`), "billing_error"},
		{"contexto", sse(`{"type":"error","code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}`), "invalid_request_error"},
		{"ilegível", "data: {quebrado\n\n", "api_error"},
	} {
		g, s, err := run(t, request(t, Options{}, ""), c.sse+sse(text, done))
		if err != nil || g.Err["type"] != c.typ || g.Done || s.Err() == nil {
			t.Errorf("%s: %v %v", c.name, err, g.Err)
		}
		if c.name == "antes" && g.Names[0] != "error" {
			t.Error("o erro tem de ser o primeiro evento, para o Router poder trocar")
		}
	}
}

func TestStopSequence(t *testing.T) {
	delta := func(s string) string {
		b, _ := json.Marshal(s)
		return `{"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":` + string(b) + `}`
	}
	r := request(t, Options{}, `"stop_sequences":["</fim>","PARE"],`)
	g, _, _ := run(t, r, sse(delta("um </f"), delta("oi </fi"), delta("m> resto"), delta("mais"), done))
	if g.Stop != "stop_sequence" || g.Delta["stop_sequence"] != "</fim>" || g.Blocks[0]["text"] != "um </foi " || g.Usage["output_tokens"] != 300.0 {
		t.Errorf("%+v", g)
	}
	g, _, _ = run(t, r, sse(delta("quase </fi"), done))
	if g.Stop != "end_turn" || g.Blocks[0]["text"] != "quase </fi" {
		t.Errorf("%+v", g)
	}
}

func chunk(delta, finish string) string {
	if finish == "" {
		finish = "null"
	} else {
		finish = `"` + finish + `"`
	}
	return "data: {\"id\":\"chatcmpl-falso\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":" + delta + ",\"finish_reason\":" + finish + "}],\"usage\":null}\n\n"
}

const chatUsage = "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":9,\"prompt_tokens_details\":{\"cached_tokens\":60}}}\n\n"

var chatFull = chunk(`{"role":"assistant","content":""}`, "") +
	chunk(`{"reasoning_content":"hm"}`, "") + chunk(`{"content":"Vou "}`, "") + chunk(`{"content":"ver"}`, "") +
	chunk(`{"tool_calls":[{"index":0,"id":"functions.Ler:0","type":"function","function":{"name":"Ler","arguments":""}}]}`, "") +
	chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"a\":"}}]}`, "") +
	chunk(`{"tool_calls":[{"index":1,"id":"c2","function":{"name":"Ver","arguments":"{\"b\""}}]}`, "") +
	chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"1}"}},{"index":1,"function":{"arguments":":2}"}}]}`, "") +
	chunk(`{}`, "tool_calls") + chatUsage + "data: [DONE]\n\n"

const chatWant = `[{"type":"thinking","thinking":"hm","signature":"SIG"},{"type":"text","text":"Vou ver"},
 {"type":"tool_use","id":"oaix_ZnVuY3Rpb25zLkxlcjow","name":"Ler","input":{"a":1}},{"type":"tool_use","id":"c2","name":"Ver","input":{"b":2}}]`

func TestChatStream(t *testing.T) {
	r := request(t, Options{API: Chat}, thinking)
	g, _, err := run(t, r, chatFull)
	if err != nil || g.Stop != "tool_use" {
		t.Fatalf("%v %+v", err, g)
	}
	checkBlocks(t, g.Blocks, chatWant)
	same(t, "uso", any(g.Usage), `{"input_tokens":40,"cache_read_input_tokens":60,"cache_creation_input_tokens":0,"output_tokens":9}`)

	// o raciocínio volta ao mesmo servidor, no mesmo campo, enquanto ele usa ferramentas
	content, _ := json.Marshal(g.Blocks)
	_, m := mustConvert(t, `{"model":"m","max_tokens":9,"messages":[{"role":"user","content":"x"},{"role":"assistant","content":`+string(content)+`}]}`, Options{API: Chat})
	a := m["messages"].([]any)[1].(map[string]any)
	if a["reasoning_content"] != "hm" || a["tool_calls"].([]any)[0].(map[string]any)["id"] != "functions.Ler:0" {
		t.Errorf("%v", a)
	}

	for name, c := range map[string]struct {
		sse, stop string
		n         int
		err       error
	}{
		"sem DONE":        {chunk(`{"content":"a"}`, "stop"), "end_turn", 1, nil},
		"cortada":         {chunk(`{"content":"a"}`, "length") + "data: [DONE]\n\n", "max_tokens", 1, nil},
		"filtro":          {chunk(`{"content":"a"}`, "content_filter") + "data: [DONE]\n\n", "refusal", 1, nil},
		"queda":           {chunk(`{"content":"a"}`, ""), "", 1, ErrCut},
		"mesmo índice":    {chunk(`{"tool_calls":[{"index":0,"id":"a","function":{"name":"X","arguments":"{}"}}]}`, "") + chunk(`{"tool_calls":[{"index":0,"id":"b","function":{"name":"Y","arguments":"{}"}}]}`, "tool_calls") + "data: [DONE]\n\n", "tool_use", 2, nil},
		"id repetido":     {chunk(`{"tool_calls":[{"index":0,"id":"a","function":{"name":"X","arguments":"{}"}},{"index":1,"id":"a","function":{"name":"Y"}}]}`, "stop") + "data: [DONE]\n\n", "tool_use", 2, nil},
		"DONE sem motivo": {chunk(`{"content":"a"}`, "") + "data: [DONE]\n\n", "", 1, ErrCut},
	} {
		g, _, err := run(t, r, c.sse)
		if err != c.err || g.Stop != c.stop || len(g.Blocks) != c.n {
			t.Errorf("%s: %v %q %v", name, err, g.Stop, g.Blocks)
		}
		if c.n == 2 && g.Blocks[0]["id"] == g.Blocks[1]["id"] {
			t.Errorf("%s: ids iguais", name)
		}
	}
	g, _, _ = run(t, r, chunk(`{"content":"a"}`, "")+"data: {\"error\":{\"message\":\"Insufficient balance\",\"code\":402}}\n\n")
	if g.Err["type"] != "billing_error" {
		t.Errorf("erro no meio: %v", g.Err)
	}
}

func TestWholeResponse(t *testing.T) {
	r := request(t, Options{Echo: "modelo-logico"}, thinking)
	b, u, bad := r.Response([]byte(`{"id":"resp_falso","status":"completed","error":null,"output":[
	 {"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"Z"},
	 {"type":"message","role":"assistant","content":[{"type":"output_text","text":"oi \"x\""}]},
	 {"type":"function_call","call_id":"c1","name":"X","arguments":"{\"a\":1}"},
	 {"type":"function_call","call_id":"c2","name":"Y","arguments":"{quebrado}"}],
	 "usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":4},"output_tokens":3}}`))
	if bad != nil {
		t.Fatal(bad)
	}
	m := decode(t, b)
	if m["stop_reason"] != "tool_use" || m["model"] != "modelo-logico" || m["type"] != "message" || u.In != 6 || u.CacheRead != 4 {
		t.Errorf("%s", b)
	}
	l := m["content"].([]any)
	same(t, "texto", l[1], `{"type":"text","text":"oi \"x\""}`)
	same(t, "ferramenta", l[2], `{"type":"tool_use","id":"c1","name":"X","input":{"a":1}}`)
	same(t, "quebrada", l[3].(map[string]any)["input"], `{"invalid_arguments":"{quebrado}"}`)

	c := request(t, Options{API: Chat}, "")
	b, _, bad = c.Response([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"oi","refusal":null,"tool_calls":[{"id":"a","type":"function","function":{"name":"X","arguments":""}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
	if bad != nil {
		t.Fatal(bad)
	}
	same(t, "chat", decode(t, b)["content"], `[{"type":"text","text":"oi"},{"type":"tool_use","id":"a","name":"X","input":{}}]`)

	for _, x := range []struct {
		r    *Request
		body string
		typ  string
	}{{r, `{"status":"failed","error":{"code":"server_error","message":"x"}}`, "api_error"}, {r, `<html>`, "api_error"}, {r, `{}`, "api_error"},
		{c, `{"error":{"message":"sem saldo","type":"insufficient_quota"}}`, "billing_error"}, {c, `{"choices":[]}`, "api_error"}} {
		if _, _, bad := x.r.Response([]byte(x.body)); bad == nil || bad.Type != x.typ {
			t.Errorf("%s: %v", x.body, bad)
		}
	}
}

func toolItem(out int, name string) string {
	return fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"type":"function_call","call_id":"c%d","name":"%s","arguments":""}}`, out, out, name)
}

func toolArgs(out int, args string) string {
	b, _ := json.Marshal(args)
	return fmt.Sprintf(`{"type":"response.function_call_arguments.delta","output_index":%d,"delta":%s}`, out, b)
}

func toolDone(out int, status, args string) string {
	b, _ := json.Marshal(args)
	return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":{"type":"function_call","status":"%s","call_id":"c%d","name":"X","arguments":%s}}`, out, status, out, b)
}

const cutShort = `{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`

// O provedor que desiste no meio, ou que termina com uma ferramenta pela metade, nunca parece um fim
// normal, e o bloco da ferramenta não é fechado.
func TestInterrupted(t *testing.T) {
	c, r := request(t, Options{API: Chat}, ""), request(t, Options{}, "")
	const end = "data: [DONE]\n\n"
	half := chunk(`{"tool_calls":[{"index":0,"id":"a","function":{"name":"X","arguments":"{\"a\":\"b"}}]}`, "")
	for _, x := range []struct {
		name string
		r    *Request
		sse  string
		typ  string
	}{
		{"sem recurso", c, chunk(`{"content":"meia"}`, "insufficient_system_resource") + end, "overloaded_error"},
		{"sem recurso na ferramenta", c, half + chunk(`{}`, "insufficient_system_resource") + end, "overloaded_error"},
		{"abortada", c, chunk(`{"content":"meia"}`, "aborted") + end, "api_error"},
		{"error", c, chunk(`{"content":"meia"}`, "error") + end, "api_error"},
		{"Chat, ferramenta aberta", c, half + chunk(`{}`, "tool_calls") + end, "api_error"},
		{"Chat, ferramenta aberta sem DONE", c, half + chunk(`{}`, "stop"), "api_error"},
		{"Responses, ferramenta aberta", r, sse(toolItem(0, "X"), toolArgs(0, `{"a":`), done), "api_error"},
		{"Responses, item pronto e aberto", r, sse(toolItem(0, "X"), toolDone(0, "completed", `{"a":`), done), "api_error"},
	} {
		g, s, err := run(t, x.r, x.sse)
		if err != nil || g.Done || g.Err["type"] != x.typ || s.Err() == nil || s.Err().Kind != KindServer {
			t.Errorf("%s: %v %+v", x.name, err, g)
		}
		if strings.Contains(x.name, "ferramenta") && g.Names[len(g.Names)-2] == "content_block_stop" {
			t.Errorf("%s: fechou o bloco", x.name)
		}
	}
	g, _, err := run(t, c, half+chunk(`{}`, "length")+end)
	if err != nil || g.Stop != "max_tokens" || g.Blocks[0]["input"] != `cortado: {"a":"b` {
		t.Errorf("length: %v %+v", err, g)
	}
	for _, x := range []struct {
		r    *Request
		body string
	}{
		{c, `{"choices":[{"message":{"content":"meia"},"finish_reason":"insufficient_system_resource"}]}`},
		{c, `{"choices":[{"message":{"content":"meia"},"finish_reason":"aborted"}]}`},
		{c, `{"choices":[{"message":{"content":"meia"},"finish_reason":"error"}]}`},
		{c, `{"choices":[{"message":{"tool_calls":[{"id":"a","function":{"name":"X","arguments":"{\"a\":"}}]},"finish_reason":"tool_calls"}]}`},
		{r, `{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"X","arguments":"{\"a\":"}]}`},
	} {
		if b, _, bad := x.r.Response([]byte(x.body)); bad == nil || bad.Kind != KindServer {
			t.Errorf("%s: %s %v", x.body, b, bad)
		}
	}
}

// Cortada antes dos argumentos, a ferramenta não vira uma chamada completa com {}.
func TestCutBeforeArguments(t *testing.T) {
	r, c := request(t, Options{}, ""), request(t, Options{API: Chat}, "")
	for _, status := range []string{"incomplete", ""} {
		g, _, err := run(t, r, sse(toolItem(0, "X"), toolDone(0, status, ""), cutShort))
		if err != nil || g.Stop != "max_tokens" || g.Blocks[0]["input"] != "cortado: " {
			t.Errorf("%q: %v %+v", status, err, g)
		}
	}
	for _, status := range []string{"completed", ""} {
		g, _, err := run(t, r, sse(toolItem(0, "X"), toolDone(0, status, ""), done))
		if err != nil || g.Stop != "tool_use" {
			t.Fatalf("%q: %v %+v", status, err, g)
		}
		same(t, "sem argumentos", g.Blocks[0]["input"], `{}`)
	}
	for _, x := range []struct {
		r    *Request
		body string
	}{
		{r, `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"function_call","status":"incomplete","call_id":"c","name":"X","arguments":""}]}`},
		{c, `{"choices":[{"message":{"tool_calls":[{"id":"a","function":{"name":"X","arguments":""}}]},"finish_reason":"length"}]}`},
	} {
		b, _, bad := x.r.Response([]byte(x.body))
		if bad != nil {
			t.Fatal(bad)
		}
		m := decode(t, b)
		same(t, "cortada", m["content"].([]any)[0].(map[string]any)["input"], `{"invalid_arguments":""}`)
		if m["stop_reason"] != "max_tokens" {
			t.Errorf("%s", b)
		}
	}
}

// Mistral: o content é uma lista, com o raciocínio no meio.
func TestChatContentList(t *testing.T) {
	src := chunk(`{"content":[{"type":"thinking","thinking":[{"type":"text","text":"h"}]}]}`, "") +
		chunk(`{"content":[{"type":"thinking","thinking":"m"},{"type":"text","text":"o"}]}`, "") +
		chunk(`{"content":"i"}`, "stop") + "data: [DONE]\n\n"
	g, _, err := run(t, request(t, Options{API: Chat}, thinking), src)
	if err != nil || g.Stop != "end_turn" {
		t.Fatalf("%v %+v", err, g)
	}
	checkBlocks(t, g.Blocks, `[{"type":"thinking","thinking":"hm","signature":"SIG"},{"type":"text","text":"oi"}]`)
	g, _, _ = run(t, request(t, Options{API: Chat}, ""), src)
	checkBlocks(t, g.Blocks, `[{"type":"text","text":"oi"}]`)

	b, _, bad := request(t, Options{API: Chat}, "").Response([]byte(`{"choices":[{"message":{"content":[{"type":"text","text":"oi"},{"type":"refusal","refusal":" não"}]},"finish_reason":"stop"}]}`))
	if bad != nil {
		t.Fatal(bad)
	}
	if m := decode(t, b); m["stop_reason"] != "refusal" || m["content"].([]any)[0].(map[string]any)["text"] != "oi não" {
		t.Errorf("%s", b)
	}
}

// Servidores que não numeram nem identificam as chamadas em paralelo.
func TestChatCallsWithoutID(t *testing.T) {
	call := func(head, name, args string) string {
		b, _ := json.Marshal(args)
		return chunk(`{"tool_calls":[{`+head+`"function":{"name":"`+name+`","arguments":`+string(b)+`}}]}`, "")
	}
	end := chunk(`{}`, "tool_calls") + "data: [DONE]\n\n"
	for name, x := range map[string]struct{ sse, want string }{
		"mesmo índice":     {call(`"index":0,"id":"",`, "Ler", `{"a":1}`) + call(`"index":0,"id":"",`, "Ver", `{"b":2}`), `[["Ler",{"a":1}],["Ver",{"b":2}]]`},
		"sem índice":       {call("", "Ler", `{"a":1}`) + call("", "Ver", `{"b":2}`), `[["Ler",{"a":1}],["Ver",{"b":2}]]`},
		"mesma ferramenta": {call("", "Ler", `{"a":1}`) + call("", "Ler", `{"a":2}`), `[["Ler",{"a":1}],["Ler",{"a":2}]]`},
		"sem argumentos":   {call("", "Ler", "") + call("", "Ver", `{"b":2}`), `[["Ler",{}],["Ver",{"b":2}]]`},
		"nome repetido":    {call(`"index":0,"id":"a",`, "Ler", `{"a"`) + call(`"index":0,"id":"a",`, "Ler", `:1}`) + call(`"index":0,"id":"a",`, "Ler", ""), `[["Ler",{"a":1}]]`},
		"em pedaços":       {call("", "Ler", `{"a"`) + call("", "", `:1}`), `[["Ler",{"a":1}]]`},
	} {
		g, _, err := run(t, request(t, Options{API: Chat}, ""), x.sse+end)
		if err != nil || g.Stop != "tool_use" {
			t.Errorf("%s: %v %+v", name, err, g)
			continue
		}
		var l []any
		for _, b := range g.Blocks {
			l = append(l, []any{b["name"], b["input"]})
		}
		same(t, name, l, x.want)
	}
}

// A stop sequence corta o que vem depois dela, e não uma ferramenta anterior que ainda está chegando.
func TestStopSequenceKeepsEarlierTool(t *testing.T) {
	r := request(t, Options{}, `"stop_sequences":["PARE"],`)
	text := `{"type":"response.output_text.delta","output_index":1,"content_index":0,"delta":"xPAREy"}`
	begin := sse(toolItem(0, "X"), toolArgs(0, `{"a":`), toolItem(2, "Y"), toolArgs(2, `{}`), text)
	g, _, err := run(t, r, sse(toolItem(0, "X"), toolArgs(0, `{"a":`), text, toolItem(2, "Y"), toolArgs(2, `{}`), toolArgs(0, `1}`), toolDone(0, "completed", `{"a":1}`), done))
	if err != nil || g.Stop != "stop_sequence" || g.Delta["stop_sequence"] != "PARE" {
		t.Fatalf("%v %+v", err, g)
	}
	checkBlocks(t, g.Blocks, `[{"type":"tool_use","id":"c0","name":"X","input":{"a":1}},{"type":"text","text":"x"}]`)

	// a resposta acabou antes de a ferramenta anterior chegar inteira
	g, _, _ = run(t, r, begin+sse(cutShort))
	if g.Stop != "max_tokens" || g.Delta["stop_sequence"] != nil {
		t.Errorf("%+v", g)
	}
	if g, _, _ = run(t, r, begin+sse(done)); g.Done || g.Err["type"] != "api_error" {
		t.Errorf("%+v", g)
	}
}

// Com um bloco parado, o que espera a vez tem limite, somando todos os blocos.
func TestHeldLimit(t *testing.T) {
	s := request(t, Options{}, "").NewStream()
	s.Feed([]byte(sse(toolItem(0, "A"), toolItem(1, "B"), toolItem(2, "C"))))
	mega := strings.Repeat("x", 1<<20)
	one, two := []byte(sse(toolArgs(1, mega))), []byte(sse(toolArgs(2, mega)))
	for i := range 32 {
		s.Feed(one)
		if s.Feed(two); s.Done() {
			t.Fatalf("parou cedo: %d", i)
		}
	}
	out := string(s.Feed(one))
	if s.Err() == nil || s.Err().Kind != KindServer || !strings.Contains(out, "out of order") {
		t.Errorf("%v %.200s", s.Err(), out)
	}

	// o que já saiu não conta mais
	s = request(t, Options{}, "").NewStream()
	for i := range 80 {
		s.Feed([]byte(sse(toolItem(2*i, "A"), toolItem(2*i+1, "B"), toolArgs(2*i+1, `"`+mega+`"`), toolArgs(2*i, `{}`), toolDone(2*i, "completed", `{}`), toolDone(2*i+1, "completed", "x"))))
	}
	if s.Err() != nil || s.m.held != 0 {
		t.Errorf("%v, ainda conta %d", s.Err(), s.m.held)
	}
}

// Queda no Chat em qualquer byte. Depois do finish_reason ela é aceita de propósito: há servidor que não
// manda [DONE]. Só o consumo pode faltar.
func TestChatEveryDrop(t *testing.T) {
	last := strings.Index(chatFull, chatUsage) - len("\n\n") // o fim do JSON que traz o finish_reason
	for i := range len(chatFull) + 1 {
		g, _, err := run(t, request(t, Options{API: Chat}, thinking), chatFull[:i])
		if i < last {
			if !errors.Is(err, ErrCut) || g.Done || g.Err != nil {
				t.Fatalf("queda em %d: %v %+v", i, err, g)
			}
			continue
		}
		if err != nil || g.Stop != "tool_use" {
			t.Fatalf("queda em %d, depois do finish_reason: %v %+v", i, err, g)
		}
		checkBlocks(t, g.Blocks, chatWant)
	}
}

// Cortes em qualquer byte, em vários pedaços: o resultado é o mesmo de uma vez só.
func FuzzStreamCuts(f *testing.F) {
	f.Add([]byte{1, 7, 200, 3}, false)
	f.Add([]byte{0, 0, 90}, true)
	f.Fuzz(func(t *testing.T, cuts []byte, chat bool) {
		src, want, o := full, fullWant, Options{}
		if chat {
			src, want, o = chatFull, chatWant, Options{API: Chat}
		}
		s := request(t, o, thinking).NewStream()
		var out []byte
		for rest := []byte(src); len(rest) > 0; {
			n := len(rest)
			if len(cuts) > 0 {
				n, cuts = min(n, int(cuts[0])), cuts[1:]
			}
			out = append(out, s.Feed(rest[:n])...)
			rest = rest[n:]
		}
		end, err := s.Close()
		if g := readClaude(t, append(out, end...)); err != nil || !g.Done {
			t.Fatal("não terminou", err)
		} else {
			checkBlocks(t, g.Blocks, want)
		}
	})
}

// Bytes quaisquer: nunca quebra, e o que sai é sempre uma sequência válida.
func FuzzStreamGarbage(f *testing.F) {
	f.Add([]byte(full), 100, false)
	f.Add([]byte(chatFull), 7, true)
	f.Fuzz(func(t *testing.T, b []byte, at int, chat bool) {
		o := Options{}
		if chat {
			o.API = Chat
		}
		at = max(0, min(at, len(b)))
		s := request(t, o, thinking+`"stop_sequences":["ver","🚀"],`).NewStream()
		out := bytes.Clone(s.Feed(b[:at]))
		out = append(out, s.Feed(b[at:])...)
		end, err := s.Close()
		g := readClaude(t, append(out, end...))
		if (err == nil) != (g.Done || g.Err != nil) {
			t.Fatalf("fim incoerente: %v %+v", err, g)
		}
	})
}

// Um servidor pode mandar JSON a quem pediu SSE, e o contrário.
func TestWrongShape(t *testing.T) {
	for _, c := range []struct {
		api        API
		whole, sse string
	}{
		{Responses, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"oi"}]},{"type":"function_call","call_id":"c1","name":"Bash","arguments":"{\"a\":1}","status":"completed"}],"usage":{"input_tokens":9,"output_tokens":2}}`,
			"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"delta\":\"oi\"}\n\n" +
				"data: {\"type\":\"response.output_item.done\",\"output_index\":1,\"item\":{\"type\":\"function_call\",\"call_id\":\"c1\",\"name\":\"Bash\",\"arguments\":\"{\\\"a\\\":1}\",\"status\":\"completed\"}}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":9,\"output_tokens\":2}}}\n\n"},
		{Chat, `{"choices":[{"index":0,"message":{"content":"oi","tool_calls":[{"id":"c1","function":{"name":"Bash","arguments":"{\"a\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"oi\"}}]}\n\n" +
				"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"function\":{\"name\":\"Bash\",\"arguments\":\"{\\\"a\\\":1}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
				"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"},
	} {
		r, bad := Convert([]byte(`{"model":"m","max_tokens":9,"messages":[{"role":"user","content":"x"}]}`), Options{API: c.api})
		if bad != nil {
			t.Fatal(bad)
		}
		if !Whole([]byte(" \n"+c.whole)) || Whole([]byte(c.sse)) {
			t.Error("Whole")
		}
		s := r.NewStream()
		g := readClaude(t, append(append([]byte(nil), s.Ping()...), s.FeedWhole([]byte(c.whole))...))
		if !g.Done || g.Stop != "tool_use" || len(g.Blocks) != 2 || !s.Done() || s.Err() != nil {
			t.Errorf("%+v", g)
		}
		for _, body := range []string{c.whole, c.sse} {
			b, u, bad := r.Response([]byte(body))
			if bad != nil || !strings.Contains(string(b), `"text":"oi"`) || !strings.Contains(string(b), `"input":{"a":1}`) || !strings.Contains(string(b), `"stop_reason":"tool_use"`) || u.In != 9 || u.Out != 2 {
				t.Errorf("%s %+v %v", b, u, bad)
			}
		}
		if _, _, bad := r.Response([]byte(c.sse[:len(c.sse)/3])); bad == nil || bad.Kind != KindServer {
			t.Errorf("cortado: %v", bad)
		}
		s = r.NewStream()
		if g := readClaude(t, s.FeedWhole([]byte(`{"error":{"code":"insufficient_quota","message":"x"}}`))); g.Err == nil || s.Err().Kind != KindCredit {
			t.Errorf("%+v", g)
		}
	}
}
