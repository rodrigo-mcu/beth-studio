package openaibridge

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustConvert(t *testing.T, body string, o Options) (*Request, map[string]any) {
	t.Helper()
	r, bad := Convert([]byte(body), o)
	if bad != nil {
		t.Fatalf("Convert: %v", bad)
	}
	return r, decode(t, r.Body)
}

func decode(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("JSON inválido: %v\n%s", err, b)
	}
	return m
}

// same compara um valor com o JSON esperado, sem olhar a ordem das chaves.
func same(t *testing.T, what string, got any, want string) {
	t.Helper()
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: esperado inválido: %v", what, err)
	}
	if !reflect.DeepEqual(got, w) {
		g, _ := json.MarshalIndent(got, "", " ")
		t.Errorf("%s\nveio: %s\nesperado: %s", what, g, want)
	}
}

const convo = `{
 "model":"gpt-6.1-sol","max_tokens":32000,"stream":true,"temperature":1,
 "metadata":{"user_id":"{\"session_id\":\"sessao-falsa\"}"},
 "thinking":{"type":"adaptive"},"output_config":{"effort":"high"},
 "context_management":{"edits":[]},
 "system":[
  {"type":"text","text":"x-anthropic-billing-header: cc_version=0.0.0;"},
  {"type":"text","text":"Você é \"útil\".\nSempre.","cache_control":{"type":"ephemeral"}}],
 "tools":[
  {"name":"Read","description":"lê","input_schema":{"type":"object","properties":{"p":{"type":"string"}},"required":["p"]}},
  {"name":"mcp__x__y","description":"adiada","defer_loading":true,"input_schema":{"type":"object"}},
  {"type":"advisor_20260301","name":"advisor"}],
 "tool_choice":{"type":"auto","disable_parallel_tool_use":true},
 "messages":[
  {"role":"user","content":"oi"},
  {"role":"assistant","content":[
    {"type":"thinking","thinking":"de outro","signature":"EqQBfalso"},
    {"type":"text","text":"Vou ler."},
    {"type":"tool_use","id":"toolu_1","name":"Read","input":{"p":"a\"b"}},
    {"type":"tool_use","id":"toolu_2","name":"Read","input":{}}]},
  {"role":"user","content":[
    {"type":"text","text":"lembrete"},
    {"type":"tool_result","tool_use_id":"toolu_2","is_error":true,"content":"falhou"},
    {"type":"tool_result","tool_use_id":"toolu_1","content":[
      {"type":"text","text":"veja"},
      {"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]}]},
  {"role":"system","content":"mudou algo"},
  {"role":"assistant","content":[{"type":"text","text":"Pronto."}]},
  {"role":"user","content":[{"type":"text","text":"e agora?","cache_control":{"type":"ephemeral"}}]}
 ]}`

func TestResponsesRequest(t *testing.T) {
	r, m := mustConvert(t, convo, Options{Model: "gpt-6.1-sol"})
	same(t, "input", m["input"], `[
	 {"type":"message","role":"developer","content":[{"type":"input_text","text":"Você é \"útil\".\nSempre."}]},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"oi"}]},
	 {"type":"message","role":"assistant","content":"Vou ler.","phase":"commentary"},
	 {"type":"function_call","call_id":"toolu_1","name":"Read","arguments":"{\"p\":\"a\\\"b\"}"},
	 {"type":"function_call","call_id":"toolu_2","name":"Read","arguments":"{}"},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"lembrete"}]},
	 {"type":"function_call_output","call_id":"toolu_2","output":"[tool error]\n\nfalhou"},
	 {"type":"function_call_output","call_id":"toolu_1","output":[
	   {"type":"input_text","text":"veja"},{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]},
	 {"type":"message","role":"developer","content":[{"type":"input_text","text":"mudou algo"}]},
	 {"type":"message","role":"assistant","content":"Pronto.","phase":"final_answer"},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"e agora?"}]}]`)
	same(t, "tools", m["tools"], `[
	 {"type":"function","name":"Read","description":"lê","strict":false,"parameters":{"type":"object","properties":{"p":{"type":"string"}},"required":["p"]}},
	 {"type":"function","name":"mcp__x__y","description":"adiada","strict":false,"parameters":{"type":"object","properties":{}}}]`)
	delete(m, "input")
	delete(m, "tools")
	same(t, "ajustes", any(m), `{"model":"gpt-6.1-sol","max_output_tokens":32000,"stream":true,"store":false,
	 "reasoning":{"effort":"high"},"include":["reasoning.encrypted_content"],"tool_choice":"auto","parallel_tool_calls":false}`)
	for _, w := range []string{"thinking", "context_management", "tool advisor_20260301"} {
		if !strings.Contains(strings.Join(r.Dropped, "|"), w) {
			t.Errorf("Dropped sem %q: %v", w, r.Dropped)
		}
	}
	if strings.Contains(string(r.Body), "sessao-falsa") {
		t.Error("o metadata.user_id saiu para a OpenAI")
	}
}

func TestChatRequest(t *testing.T) {
	r, m := mustConvert(t, convo, Options{API: Chat, Model: "modelo-local"})
	same(t, "messages", m["messages"], `[
	 {"role":"system","content":"Você é \"útil\".\nSempre."},
	 {"role":"user","content":"oi"},
	 {"role":"assistant","content":"Vou ler.","tool_calls":[
	   {"id":"toolu_1","type":"function","function":{"name":"Read","arguments":"{\"p\":\"a\\\"b\"}"}},
	   {"id":"toolu_2","type":"function","function":{"name":"Read","arguments":"{}"}}]},
	 {"role":"tool","tool_call_id":"toolu_2","content":"[tool error]\n\nfalhou"},
	 {"role":"tool","tool_call_id":"toolu_1","content":"veja\n\n(the image of this result is in the next message)"},
	 {"role":"user","content":[
	   {"type":"text","text":"lembrete"},
	   {"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}},
	   {"type":"text","text":"<system-reminder>\nmudou algo\n</system-reminder>"}]},
	 {"role":"assistant","content":"Pronto."},
	 {"role":"user","content":"e agora?"}]`)
	delete(m, "messages")
	delete(m, "tools")
	same(t, "ajustes", any(m), `{"model":"modelo-local","max_tokens":32000,"stream":true,"temperature":1,
	 "stream_options":{"include_usage":true},"tool_choice":"auto","parallel_tool_calls":false}`)
	if r.Path != "/chat/completions" {
		t.Error(r.Path)
	}
	_, m = mustConvert(t, convo, Options{API: Chat, Official: true, Reasoning: ReasoningOn})
	if m["max_completion_tokens"] != 32000.0 || m["store"] != false || m["reasoning_effort"] != "high" || m["temperature"] != nil {
		t.Errorf("Chat da OpenAI: %v", m)
	}
}

func TestBrokenHistory(t *testing.T) {
	body := `{"model":"gpt-6-luna","max_tokens":10,"messages":[
	 {"role":"user","content":[{"type":"tool_result","tool_use_id":"sumiu","content":"solto"}]},
	 {"role":"assistant","content":[{"type":"tool_use","id":"a","name":"X","input":{}}]},
	 {"role":"user","content":"parei"}]}`
	_, m := mustConvert(t, body, Options{})
	in := m["input"].([]any)
	same(t, "solto", in[0], `{"type":"message","role":"user","content":[{"type":"input_text","text":"[result of an earlier tool call]"},{"type":"input_text","text":"solto"}]}`)
	same(t, "sem resultado", in[len(in)-1], `{"type":"function_call_output","call_id":"a","output":"(interrupted: no result)"}`)
	if m["max_output_tokens"] != float64(10+thinkRoom) {
		t.Errorf("sem folga para o raciocínio: %v", m["max_output_tokens"])
	}
	// no Chat o resultado tem de vir logo depois da chamada, antes do texto
	_, m = mustConvert(t, body, Options{API: Chat})
	l := m["messages"].([]any)
	if a, b := l[2].(map[string]any)["role"], l[3].(map[string]any)["role"]; a != "tool" || b != "user" {
		t.Errorf("ordem no Chat: %v, %v", a, b)
	}
}

func TestToolIDs(t *testing.T) {
	for _, id := range []string{"call_abc", "functions.Bash:0", "çã 1", "oaix_x", "toolu_01"} {
		c := toClaudeID(id)
		if !goodID.MatchString(c) || toOpenAIID(c) != id {
			t.Errorf("%q -> %q -> %q", id, c, toOpenAIID(c))
		}
	}
	long := strings.Repeat("x", 200)
	if a := toOpenAIID(long); len(a) > maxOutID || a != toOpenAIID(long) {
		t.Errorf("id longo: %q", a)
	}
}

func TestToolChoiceAndNames(t *testing.T) {
	name := "mcp__" + strings.Repeat("servidor_", 9) + "buscar"
	body := `{"model":"m","max_tokens":9,"tools":[{"name":"` + name + `","input_schema":{"anyOf":[{"type":"object"}]}}],"tool_choice":{"type":"tool","name":"` + name + `"},"messages":[{"role":"user","content":"x"}]}`
	r, m := mustConvert(t, body, Options{API: Chat})
	short := m["tool_choice"].(map[string]any)["function"].(map[string]any)["name"].(string)
	if len(short) > 64 || r.names[short] != name {
		t.Errorf("nome curto %q (%d)", short, len(short))
	}
	same(t, "esquema", m["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)["parameters"], `{"type":"object","properties":{}}`)
	_, m = mustConvert(t, strings.Replace(body, `{"type":"tool","name":"`+name+`"}`, `{"type":"any"}`, 1), Options{})
	if m["tool_choice"] != "required" {
		t.Error(m["tool_choice"])
	}
}

func TestServerOnlyTools(t *testing.T) {
	_, bad := Convert([]byte(`{"model":"m","max_tokens":9,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"x"}]}`), Options{})
	if bad == nil || bad.Status != 400 || !strings.Contains(bad.Message, "web_search") {
		t.Fatalf("a busca sumiu sem aviso: %v", bad)
	}
}

func TestDeferredTools(t *testing.T) {
	body := `{"model":"gpt-6-sol","max_tokens":9,"tools":[
	 {"name":"ToolSearch","input_schema":{"type":"object","properties":{}}},
	 {"name":"Nota","defer_loading":true,"input_schema":{"type":"object","properties":{}}}],"messages":[
	 {"role":"user","content":"x"},
	 {"role":"assistant","content":[{"type":"tool_use","id":"t","name":"ToolSearch","input":{}}]},
	 {"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"tool_reference","tool_name":"Nota"}]}]}]}`
	_, m := mustConvert(t, body, Options{AppendTool: true})
	in := m["input"].([]any)
	if len(m["tools"].([]any)) != 1 {
		t.Error("a ferramenta adiada foi desde o começo")
	}
	same(t, "carregada", in[len(in)-1], `{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"Nota","strict":false,"parameters":{"type":"object","properties":{}}}]}`)
	_, m = mustConvert(t, body, Options{})
	if len(m["tools"].([]any)) != 2 {
		t.Error("sem AppendTool todas vão desde o começo")
	}
}

func TestSettings(t *testing.T) {
	base := `{"model":"%m","max_tokens":2000,"temperature":0.3,"top_p":0.9,"top_k":5,"stop_sequences":["</x>"],"metadata":{"user_id":"u"},
	 "output_config":{"format":{"type":"json_schema","schema":{"type":"object"}}},%t"messages":[{"role":"user","content":"x"}]}`
	conv := func(model, think string, o Options) map[string]any {
		_, m := mustConvert(t, strings.NewReplacer("%m", model, "%t", think).Replace(base), o)
		return m
	}
	m := conv("gpt-4.1", "", Options{MaxOutput: 1000})
	if m["temperature"] != 0.3 || m["top_p"] != 0.9 || m["reasoning"] != nil || m["max_output_tokens"] != 1000.0 || m["prompt_cache_key"] == nil || m["include"] != nil {
		t.Errorf("gpt-4.1: %v", m)
	}
	same(t, "formato", m["text"], `{"format":{"type":"json_schema","name":"answer","strict":false,"schema":{"type":"object"}}}`)
	m = conv("gpt-6-sol", `"thinking":{"type":"disabled"},`, Options{})
	same(t, "desligado", m["reasoning"], `{"effort":"low"}`)
	if m["temperature"] != nil || m["prompt_cache_key"] != nil || m["stop"] != nil {
		t.Errorf("gpt-6: %v", m)
	}
	m = conv("gpt-5.6", `"thinking":{"type":"enabled","budget_tokens":8000,"display":"summarized"},`, Options{})
	same(t, "orçamento", m["reasoning"], `{"effort":"medium","summary":"auto"}`)
}

func TestCountRequest(t *testing.T) {
	r, bad := ConvertCount([]byte(convo), Options{})
	if bad != nil {
		t.Fatal(bad)
	}
	m := decode(t, r.Body)
	for _, k := range []string{"max_output_tokens", "store", "stream", "include"} {
		if m[k] != nil {
			t.Errorf("a contagem não aceita %s", k)
		}
	}
	if r.Path != "/responses/input_tokens" || m["input"] == nil || m["tools"] == nil {
		t.Errorf("%s %v", r.Path, m)
	}
	if n, ok := ParseCount([]byte(`{"object":"response.input_tokens","input_tokens":11}`)); !ok || n != 11 {
		t.Error(n, ok)
	}
	if n := EstimateTokens([]byte(convo), Options{}); n < 100 || n > 5000 {
		t.Errorf("estimativa %d", n)
	}
}

func TestReasoningRoundTrip(t *testing.T) {
	o := Options{Origin: "conta-a"}
	r, bad := Convert([]byte(`{"model":"gpt-6-sol","max_tokens":9,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"x"}]}`), o)
	if bad != nil {
		t.Fatal(bad)
	}
	item := `{"type":"reasoning","id":"rs_falso","summary":[{"type":"summary_text","text":"um\n\nç"},{"type":"summary_text","text":"dois"}],"encrypted_content":"gAAA+/.=="}`
	b, _, bad := r.Response([]byte(`{"status":"completed","output":[` + item + `,{"type":"function_call","call_id":"c1","name":"X","arguments":"{}"}]}`))
	if bad != nil {
		t.Fatal(bad)
	}
	content, _ := json.Marshal(decode(t, b)["content"])
	next := `{"model":"gpt-6-sol","max_tokens":9,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"x"},{"role":"assistant","content":` + string(content) + `},{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]}]}`
	_, m := mustConvert(t, next, o)
	same(t, "raciocínio de volta", m["input"].([]any)[1], item)
	r, _ = mustConvert(t, next, Options{Origin: "conta-b"})
	if strings.Contains(string(r.Body), "gAAA") {
		t.Error("o raciocínio de uma conta foi para outra")
	}
	clean := StripReasoning([]byte(next))
	if strings.Contains(string(clean), sigMark) || !strings.Contains(string(clean), `"tool_use"`) {
		t.Errorf("StripReasoning: %s", clean)
	}
	decode(t, clean)
	if s := `{"messages":[]}`; string(StripReasoning([]byte(s))) != s {
		t.Error("mudou um corpo sem raciocínio nosso")
	}
	// a marca só num texto: nem os espaços mudam
	if s := `{"messages": [ {"role":"user", "content":"\"oaib1.x\""} , {"role":"assistant","content":[ {"type":"text","text":"\"oaib1."} ]} ]}`; string(StripReasoning([]byte(s))) != s {
		t.Errorf("mudou um corpo sem raciocínio nosso: %s", StripReasoning([]byte(s)))
	}
}

func TestURLAndModels(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.openai.com": "https://api.openai.com/v1/models", "https://api.openai.com/v1/": "https://api.openai.com/v1/models",
		"http://127.0.0.1:1234": "http://127.0.0.1:1234/v1/models", "https://x.test/v1beta/openai": "https://x.test/v1beta/openai/models"} {
		if got := URL(in, "/models"); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	for id, want := range map[string]bool{"gpt-6.3-astra": true, "o4-mini": true, "text-embedding-3": false, "gpt-image-2": false, "gpt-4o-mini-tts": false, "whisper-1": false, "olive-7b": true} {
		if TextModel(id) != want {
			t.Error(id)
		}
	}
}

// req monta um pedido: extra são campos de topo, cada um terminado em vírgula.
func req(model, extra string, msgs ...string) string {
	return `{"model":"` + model + `","max_tokens":100,` + extra + `"messages":[` + strings.Join(msgs, ",") + `]}`
}

const (
	hello  = `{"role":"user","content":"x"}`
	twoFns = `"tools":[{"name":"R","input_schema":{"type":"object","properties":{}}},{"name":"D","defer_loading":true,"input_schema":{"type":"object","properties":{}}}],`
)

func fnDef(name string) string {
	return `{"type":"function","name":"` + name + `","strict":false,"parameters":{"type":"object","properties":{}}}`
}

func change(kind, name string) string {
	return `{"role":"system","content":[{"type":"` + kind + `","tool":{"type":"tool_reference","name":"` + name + `"}}]}`
}

func inlineTool(name, desc string) string {
	return `{"role":"system","content":[{"type":"text","text":"chegou"},{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"` + name + `","description":"` + desc + `","input_schema":{"type":"object","properties":{}}}}}]}`
}

func dropped(r *Request, what string) bool {
	for _, d := range r.Dropped {
		if d == what {
			return true
		}
	}
	return false
}

func TestToolChanges(t *testing.T) {
	names := func(m map[string]any) (l []string) {
		tools, _ := m["tools"].([]any)
		for _, x := range tools {
			f := x.(map[string]any)
			if g, ok := f["function"].(map[string]any); ok {
				f = g
			}
			l = append(l, f["name"].(string))
		}
		return l
	}
	chat, official := Options{API: Chat}, Options{API: Chat, Official: true}

	// ferramenta nova: no lugar da mensagem quando o modelo aceita; senão, em tools
	body := req("gpt-6-sol", twoFns, hello, inlineTool("N", "nova"))
	_, m := mustConvert(t, body, Options{})
	in := m["input"].([]any)
	same(t, "nova", in[len(in)-1], `{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"N","description":"nova","strict":false,"parameters":{"type":"object","properties":{}}}]}`)
	if got := names(m); !reflect.DeepEqual(got, []string{"R", "D"}) || m["tool_choice"] != nil {
		t.Errorf("tools mudou: %v %v", got, m["tool_choice"])
	}
	for _, o := range []Options{chat, {Model: "gpt-4.1"}} {
		if _, m = mustConvert(t, body, o); !reflect.DeepEqual(names(m), []string{"R", "D", "N"}) {
			t.Errorf("%+v: %v", o, names(m))
		}
	}
	// a mesma definição de novo não muda nada; outra com o mesmo nome vale dali em diante
	_, m = mustConvert(t, req("gpt-6-sol", twoFns, hello, inlineTool("N", "nova"), inlineTool("N", "nova"), inlineTool("N", "outra")), Options{})
	if n := strings.Count(string(mustJSON(m["input"])), "additional_tools"); n != 2 {
		t.Errorf("%d additional_tools", n)
	}
	r, m := mustConvert(t, req("m", twoFns, hello, inlineTool("N", "nova"), inlineTool("N", "outra")), chat)
	if len(names(m)) != 3 || !strings.Contains(string(r.Body), "outra") || strings.Contains(string(r.Body), "nova") {
		t.Errorf("redefinição no Chat: %s", r.Body)
	}
	// a adiada entra pela mensagem system
	_, m = mustConvert(t, req("gpt-6-sol", twoFns, hello, change("tool_addition", "D")), Options{AppendTool: true})
	in = m["input"].([]any)
	same(t, "adiada", in[len(in)-1], `{"type":"additional_tools","role":"developer","tools":[`+fnDef("D")+`]}`)

	// retirada: allowed_tools onde a API o documenta, fora da lista nos outros servidores
	gone := req("gpt-6-sol", twoFns, hello, change("tool_removal", "R"))
	_, m = mustConvert(t, gone, Options{})
	same(t, "allowed", m["tool_choice"], `{"type":"allowed_tools","mode":"auto","tools":[{"type":"function","name":"D"}]}`)
	if len(names(m)) != 2 {
		t.Error("tirar de tools perde o cache")
	}
	_, m = mustConvert(t, strings.Replace(gone, `"tools"`, `"tool_choice":{"type":"any"},"tools"`, 1), official)
	same(t, "allowed no Chat", m["tool_choice"], `{"type":"allowed_tools","allowed_tools":{"mode":"required","tools":[{"type":"function","function":{"name":"D"}}]}}`)
	if _, m = mustConvert(t, gone, chat); !reflect.DeepEqual(names(m), []string{"D"}) || m["tool_choice"] != nil {
		t.Errorf("Chat: %v %v", names(m), m["tool_choice"])
	}
	_, m = mustConvert(t, req("gpt-6-sol", twoFns, hello, change("tool_removal", "R"), change("tool_removal", "D")), Options{})
	if m["tool_choice"] != "none" {
		t.Errorf("sem nenhuma: %v", m["tool_choice"])
	}
	for _, o := range []Options{{}, chat, official} {
		_, m = mustConvert(t, req("gpt-6-sol", twoFns, hello, change("tool_removal", "R"), change("tool_addition", "R")), o)
		if len(names(m)) != 2 || m["tool_choice"] != nil {
			t.Errorf("readição %+v: %v %v", o, names(m), m["tool_choice"])
		}
		_, bad := Convert([]byte(strings.Replace(gone, `"tools"`, `"tool_choice":{"type":"tool","name":"R"},"tools"`, 1)), o)
		if bad == nil || bad.Status != 400 {
			t.Errorf("escolheu a retirada: %v", bad)
		}
	}

	r, _ = mustConvert(t, req("gpt-6-sol", twoFns, hello, `{"role":"system","content":[{"type":"novidade"}]}`, change("tool_addition", "Z")), Options{})
	if !dropped(r, "system novidade") || !dropped(r, "tool_addition tool_reference") {
		t.Errorf("sumiu calado: %v", r.Dropped)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestSplitTurns(t *testing.T) {
	call := func(id string) string {
		return `{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"R","input":{}}]}`
	}
	res := func(id string) string {
		return `{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"RES-` + id + `"}]}`
	}
	body := req("gpt-6-sol", "", hello, call("a"), call("b"), res("a"), res("b"))
	_, m := mustConvert(t, body, Options{})
	same(t, "Responses", any(m["input"].([]any)[1:]), `[
	 {"type":"function_call","call_id":"a","name":"R","arguments":"{}"},{"type":"function_call","call_id":"b","name":"R","arguments":"{}"},
	 {"type":"function_call_output","call_id":"a","output":"RES-a"},{"type":"function_call_output","call_id":"b","output":"RES-b"}]`)
	_, m = mustConvert(t, body, Options{API: Chat})
	same(t, "Chat", any(m["messages"].([]any)[1:]), `[{"role":"assistant","content":null,"tool_calls":[
	  {"id":"a","type":"function","function":{"name":"R","arguments":"{}"}},{"id":"b","type":"function","function":{"name":"R","arguments":"{}"}}]},
	 {"role":"tool","tool_call_id":"a","content":"RES-a"},{"role":"tool","tool_call_id":"b","content":"RES-b"}]`)
}

func TestModelRules(t *testing.T) {
	_, m := mustConvert(t, req("gpt-6-sol", `"temperature":0,`, hello), Options{API: Chat, Official: true})
	if m["temperature"] != nil || m["max_completion_tokens"] != float64(100+thinkRoom) {
		t.Errorf("Chat da OpenAI com modelo que raciocina: %v", m)
	}
	_, m = mustConvert(t, req("ft:gpt-4.1-mini:org::id", `"temperature":0,`, hello), Options{})
	if m["temperature"] != 0.0 || m["include"] != nil {
		t.Errorf("modelo ajustado: %v", m)
	}
	// esforço pedido vale com o raciocínio desligado; sem pedido, low
	off := `"thinking":{"type":"disabled"},`
	_, m = mustConvert(t, req("gpt-6-sol", off+`"output_config":{"effort":"max"},`, hello), Options{})
	same(t, "desligado", m["reasoning"], `{"effort":"max"}`)
	_, m = mustConvert(t, req("gpt-6-sol", off+`"output_config":{"effort":"max"},`, hello), Options{API: Chat, Official: true})
	if m["reasoning_effort"] != "xhigh" {
		t.Errorf("Chat: %v", m["reasoning_effort"])
	}
}

func TestEffortPerMessage(t *testing.T) {
	low := `{"role":"system","content":[],"output_config":{"effort":"low"}}`
	top := `"output_config":{"effort":"high"},`
	reply := `{"role":"assistant","content":"ok"}`
	update := `{"type":"configuration_update","reasoning":{"effort":"low"}}`
	for name, msgs := range map[string][]string{
		"antes da mensagem":  {hello, reply, low, hello},
		"depois da mensagem": {hello, reply, hello, low},
	} {
		_, m := mustConvert(t, req("gpt-6-sol", top, msgs...), Options{})
		same(t, name, m["reasoning"], `{"effort":"high"}`)
		same(t, name, m["input"].([]any)[2], update)
		for _, o := range []Options{{Model: "gpt-5.5"}, {API: Chat, Official: true}} {
			r, m := mustConvert(t, req("gpt-6-sol", top, msgs...), o)
			if strings.Contains(string(r.Body), "configuration_update") || !strings.Contains(string(mustJSON([]any{m["reasoning"], m["reasoning_effort"]})), "low") {
				t.Errorf("%s: %s", name, r.Body)
			}
		}
	}
	// sem mensagem nova da pessoa, o esforço ainda não mudou
	call := `{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"R","input":{}}]}`
	result := `{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ok"}]}`
	r, m := mustConvert(t, req("gpt-5.5", top, hello, call, result, low), Options{})
	same(t, "só resultado", m["reasoning"], `{"effort":"high"}`)
	if strings.Contains(string(r.Body), "configuration_update") {
		t.Error("mudou cedo demais")
	}
}

func TestToolChoiceMissing(t *testing.T) {
	tools := strings.Replace(twoFns, `"tools":[`, `"tools":[{"type":"web_search_20250305","name":"web_search"},`, 1)
	for _, o := range []Options{{}, {API: Chat}} {
		_, bad := Convert([]byte(req("gpt-6-sol", tools+`"tool_choice":{"type":"tool","name":"web_search"},`, hello)), o)
		if bad == nil || bad.Status != 400 || !strings.Contains(bad.Message, "web_search_20250305 runs on") {
			t.Errorf("busca escolhida: %v", bad)
		}
	}
	_, m := mustConvert(t, req("gpt-6-sol", twoFns+`"tool_choice":{"type":"tool","name":"D"},`, hello), Options{AppendTool: true})
	same(t, "tools", m["tools"], `[`+fnDef("R")+`,`+fnDef("D")+`]`)
	same(t, "adiada escolhida", m["tool_choice"], `{"type":"function","name":"D"}`)
}

func TestOrphanLoadsTool(t *testing.T) {
	loaded := func(id string) string {
		return `{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":[{"type":"tool_reference","tool_name":"D"}]}]}`
	}
	call := `{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"R","input":{}}]}`
	_, m := mustConvert(t, req("gpt-6-sol", twoFns, loaded("sumiu"), call, loaded("t")), Options{AppendTool: true})
	same(t, "carregada", m["input"].([]any)[1], `{"type":"additional_tools","role":"developer","tools":[`+fnDef("D")+`]}`)
	if n := strings.Count(string(mustJSON(m["input"])), "additional_tools"); n != 1 {
		t.Errorf("%d vezes", n)
	}
}

func thinkBlockOf(s signature, text string) string {
	return `{"type":"thinking","thinking":"` + text + `","signature":"` + s.encode((&Options{}).origin()) + `"}`
}

func TestLoneReasoning(t *testing.T) {
	th := thinkBlockOf(signature{id: "rs_1", enc: "ENC"}, "")
	next := `{"role":"user","content":"continue"}`
	for _, tail := range []string{"", `,{"type":"text","text":""}`} {
		r, _ := mustConvert(t, req("gpt-6-sol", "", hello, `{"role":"assistant","content":[{"type":"text","text":"a"},`+th+tail+`]}`, next), Options{})
		if strings.Contains(string(r.Body), "ENC") || !dropped(r, "thinking") {
			t.Errorf("raciocínio sozinho: %s %v", r.Body, r.Dropped)
		}
	}
	r, _ := mustConvert(t, req("gpt-6-sol", "", hello, `{"role":"assistant","content":[`+th+`,{"type":"text","text":"a"}]}`, next), Options{})
	if !strings.Contains(string(r.Body), "ENC") || dropped(r, "thinking") {
		t.Errorf("perdeu o raciocínio bom: %s", r.Body)
	}
}

func TestEstimateFollowsConvert(t *testing.T) {
	big := `{"type":"thinking","thinking":"` + strings.Repeat("uma palavra ", 20000) + `","signature":"` + strings.Repeat("QUJD", 50000) + `"}`
	pdf := `{"role":"user","content":[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"AAAA"}}]}`
	body := []byte(req("m", "", hello, `{"role":"assistant","content":[`+big+`,{"type":"text","text":"ok"}]}`, pdf))
	if n := EstimateTokens(body, Options{API: Chat}); n > 200 {
		t.Errorf("contou o que não vai: %d", n)
	}
	if n := EstimateTokens(body, Options{}); n < pdfGuess || n > 2*pdfGuess {
		t.Errorf("PDF na Responses: %d", n)
	}
	text := strings.Repeat("uma palavra ", 5000)
	for _, o := range []Options{{}, {API: Chat}} {
		// 5.000 vezes duas palavras são de 10 a 25 mil tokens, no texto, na chamada e no resultado
		n := EstimateTokens([]byte(req("m", "", `{"role":"user","content":"`+text+`"}`,
			`{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"R","input":{"a":"`+text+`"}}]}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"`+text+`"}]}`)), o)
		if n < 30_000 || n > 75_000 {
			t.Errorf("%v: %d", o.API, n)
		}
	}
	deep := req("m", "", `{"role":"user","content":`+strings.Repeat(`[{"type":"tool_result","content":`, 2000)+`"`+strings.Repeat("a", 1<<20)+`"`+strings.Repeat("}]", 2000)+`}`)
	start := time.Now()
	EstimateTokens([]byte(deep), Options{})
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("aninhado demais: %v", d)
	}
}

func TestReadableContent(t *testing.T) {
	doc := func(title, source string) string {
		return `{"type":"document","title":"` + title + `","context":"CTX","source":` + source + `}`
	}
	msgs := []string{`{"role":"user","content":[` + doc("notas", `{"type":"text","media_type":"text/plain","data":"corpo"}`) + `,` + doc("Contrato", `{"type":"base64","media_type":"application/pdf","data":"AAAA"}`) + `]}`,
		`{"role":"assistant","content":[{"type":"mcp_tool_use","id":"m","name":"q","input":{"k":1}},
		 {"type":"mcp_tool_result","tool_use_id":"m","is_error":true,"content":[{"type":"text","text":"DADO-MCP"}]},
		 {"type":"web_fetch_tool_result","tool_use_id":"w","content":{"type":"web_fetch_result","url":"https://e.test","content":{"type":"document","title":"T","source":{"type":"text","data":"PAGINA"}}}},
		 {"type":"web_search_tool_result","tool_use_id":"s","content":[{"type":"web_search_result","title":"ACHADO","url":"https://f.test","encrypted_content":"CIFRADO"}]},
		 {"type":"bash_code_execution_tool_result","tool_use_id":"b","content":{"type":"bash_code_execution_result","stdout":"SAIDA","stderr":"","return_code":0}}]}`, hello}
	for _, o := range []Options{{}, {API: Chat}} {
		r, _ := mustConvert(t, req("gpt-6-sol", "", msgs...), o)
		for _, w := range []string{"notas", "CTX", "corpo", "[tool error]", "DADO-MCP", "https://e.test", "PAGINA", "ACHADO", "https://f.test", "SAIDA", "q was called"} {
			if !strings.Contains(string(r.Body), w) {
				t.Errorf("API %v: sumiu %q", o.API, w)
			}
		}
		if strings.Contains(string(r.Body), "CIFRADO") {
			t.Error("mandou o conteúdo cifrado")
		}
		if o.API == Responses && !strings.Contains(string(r.Body), `"filename":"Contrato.pdf"`) {
			t.Errorf("nome do PDF: %s", r.Body)
		}
	}
	s := signature{field: "reasoning_content"}
	_, m := mustConvert(t, req("m", "", hello, `{"role":"assistant","content":[`+thinkBlockOf(s, "UM")+`,{"type":"text","text":"t"},`+thinkBlockOf(s, "DOIS")+`,{"type":"tool_use","id":"a","name":"R","input":{}}]}`), Options{API: Chat})
	if got := m["messages"].([]any)[1].(map[string]any)["reasoning_content"]; got != "UM\n\nDOIS" {
		t.Errorf("raciocínio no Chat: %q", got)
	}
}

func TestUserIDStaysHere(t *testing.T) {
	const id = "sessao-falsa"
	for _, model := range []string{"gpt-4.1", "gpt-5.5", "gpt-6.1-sol", "outro"} {
		for _, api := range []API{Responses, Chat} {
			r, m := mustConvert(t, req(model, `"metadata":{"user_id":"`+id+`"},`, hello), Options{API: api, Official: true})
			if strings.Contains(string(r.Body), id) {
				t.Errorf("%s: o user_id saiu: %s", model, r.Body)
			}
			if key, _ := m["prompt_cache_key"].(string); api == Responses && model == "gpt-5.5" && len(key) != 32 {
				t.Errorf("chave de cache: %q", key)
			}
		}
	}
}

// O que já foi mandado tem de voltar com os mesmos bytes: é disso que o cache da OpenAI depende.
func TestStablePrefix(t *testing.T) {
	list := func(b []byte, key string) (l []json.RawMessage) {
		var m map[string]json.RawMessage
		if json.Unmarshal(b, &m) != nil || json.Unmarshal(m[key], &l) != nil {
			t.Fatalf("%s", b)
		}
		return l
	}
	for _, c := range []struct {
		key string
		o   Options
		th  string
	}{
		{"input", Options{}, thinkBlockOf(signature{id: "rs_1", enc: "ENC"}, "r")},
		{"input", Options{AppendTool: true}, thinkBlockOf(signature{id: "rs_1", enc: "ENC"}, "r")},
		{"messages", Options{API: Chat}, `{"type":"thinking","thinking":"de outro","signature":"Eq"}`},
	} {
		msgs := []string{
			`{"role":"user","content":[{"type":"text","text":"é <b>&\n"}]}`,
			`{"role":"assistant","content":[` + c.th + `,{"type":"text","text":"vou"},{"type":"tool_use","id":"functions.R:0","name":"R","input":{"z": 1,"a":"\u00e9"}},{"type":"tool_use","id":"b","name":"R","input":{}}]}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":[{"type":"tool_reference","tool_name":"D"}]},{"type":"tool_result","tool_use_id":"functions.R:0","is_error":true,"content":"A"},{"type":"text","text":"lembrete"}]},` + change("tool_addition", "D"),
			`{"role":"assistant","content":[` + c.th + `,{"type":"text","text":"fim"}]}`,
			`{"role":"system","content":[],"output_config":{"effort":"low"}},{"role":"user","content":"y"},` + change("tool_removal", "R"),
			`{"role":"assistant","content":"ok"}`,
			`{"role":"user","content":"z"},` + inlineTool("N", "nova"),
			`{"role":"assistant","content":"tá"}`,
			`{"role":"user","content":"w"}`,
		}
		var before []json.RawMessage
		var tools []json.RawMessage
		for n := 1; n <= len(msgs); n += 2 {
			r, bad := Convert([]byte(req("gpt-6-sol", `"system":"s",`+twoFns, msgs[:n]...)), c.o)
			if bad != nil {
				t.Fatal(bad)
			}
			now := list(r.Body, c.key)
			if len(now) <= len(before) {
				t.Fatalf("%s: %d itens depois de %d", c.key, len(now), len(before))
			}
			for i := range before {
				if string(before[i]) != string(now[i]) {
					t.Errorf("%s, %d mensagens, item %d mudou:\n%s\n%s", c.key, n, i, before[i], now[i])
				}
			}
			before = now
			if c.o.API == Responses { // nem pôr nem tirar ferramenta mexe em tools
				l := list(r.Body, "tools")
				if tools != nil && !reflect.DeepEqual(l, tools) {
					t.Errorf("tools mudou com %d mensagens", n)
				}
				tools = l
			}
		}
	}
}

func FuzzConvert(f *testing.F) {
	f.Add([]byte(convo), false)
	f.Add([]byte(convo), true)
	for _, chat := range []bool{false, true} {
		f.Add([]byte(req("gpt-6-sol", twoFns, hello, change("tool_removal", "R"), change("tool_addition", "R"), inlineTool("N", "nova"),
			`{"role":"system","content":[],"output_config":{"effort":"low"}}`, `{"role":"assistant","content":[{"type":"mcp_tool_result","content":[{"text":"x"}]}]}`)), chat)
	}
	f.Fuzz(func(t *testing.T, b []byte, chat bool) {
		o := Options{}
		if chat {
			o.API = Chat
		}
		r, bad := Convert(b, o)
		if bad == nil && !json.Valid(r.Body) {
			t.Fatalf("JSON inválido: %s", r.Body)
		}
		EstimateTokens(b, o)
		StripReasoning(b)
	})
}
