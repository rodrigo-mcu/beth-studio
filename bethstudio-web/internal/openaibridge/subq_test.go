package openaibridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

var subqOpts = Options{Model: "subq-savant-1.5", Origin: "conta", Server: ServerSubQ}

func TestSubQRequest(t *testing.T) {
	r, m := mustConvert(t, convo, subqOpts)
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if got := strings.Join(keys, " "); got != "input instructions max_output_tokens model prompt_cache_key reasoning store stream tool_choice tools" {
		t.Errorf("campos: %s", got)
	}
	same(t, "instructions", m["instructions"], `"Você é \"útil\".\nSempre."`)
	same(t, "reasoning", m["reasoning"], `{"effort":"high"}`)
	if m["store"] != false || m["tool_choice"] != "auto" || m["max_output_tokens"] != 32000.0 {
		t.Errorf("%v %v %v", m["store"], m["tool_choice"], m["max_output_tokens"])
	}
	// os resultados logo depois das chamadas; a imagem e o aviso do meio, depois deles
	same(t, "input", m["input"], `[
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"oi"}]},
	 {"type":"message","role":"assistant","content":"Vou ler."},
	 {"type":"function_call","call_id":"toolu_1","name":"Read","arguments":"{\"p\":\"a\\\"b\"}"},
	 {"type":"function_call","call_id":"toolu_2","name":"Read","arguments":"{}"},
	 {"type":"function_call_output","call_id":"toolu_2","output":"[tool error]\n\nfalhou"},
	 {"type":"function_call_output","call_id":"toolu_1","output":"veja\n\n(the image of this result is in the next message)"},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"lembrete"},{"type":"input_image","image_url":"data:image/png;base64,AAAA"}]},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"<system-reminder>\nmudou algo\n</system-reminder>"}]},
	 {"type":"message","role":"assistant","content":"Pronto."},
	 {"type":"message","role":"user","content":[{"type":"input_text","text":"e agora?"}]}]`)
	if !slices.Contains(r.Dropped, "disable_parallel_tool_use") {
		t.Errorf("Dropped: %v", r.Dropped)
	}
	// a chave do cache é a mesma na conversa toda, e não é o id
	_, m2 := mustConvert(t, strings.Replace(convo, `"e agora?"`, `"outra"`, 1), subqOpts)
	if k := m["prompt_cache_key"]; k != m2["prompt_cache_key"] || strings.Contains(fmt.Sprint(k), "sessao") {
		t.Errorf("prompt_cache_key: %v %v", k, m2["prompt_cache_key"])
	}
}

func TestSubQEffort(t *testing.T) {
	const msg = `"messages":[{"role":"user","content":"x"}]`
	for _, c := range []struct {
		in, want string
		tokens   float64
	}{
		{`"output_config":{"effort":"low"},"thinking":{"type":"adaptive"}`, `{"effort":"low"}`, 900},
		{`"output_config":{"effort":"medium"},"thinking":{"type":"adaptive"}`, `{"effort":"high"}`, 900},
		{`"output_config":{"effort":"xhigh"},"thinking":{"type":"adaptive"}`, `{"effort":"max"}`, 900},
		{`"output_config":{"effort":"max"},"thinking":{"type":"adaptive"}`, `{"effort":"max"}`, 900},
		{`"output_config":{"effort":"novo"},"thinking":{"type":"adaptive"}`, `{"effort":"high"}`, 900},
		{`"thinking":{"type":"adaptive","display":"summarized"}`, `null`, 900},
		{`"thinking":{"type":"enabled","budget_tokens":8000}`, `{"effort":"high"}`, 900},
		{`"thinking":{"type":"disabled"}`, `{"effort":"low"}`, 900 + subqRoom},
		{`"temperature":0.2,"top_p":0.5`, `{"effort":"low"}`, 900 + subqRoom},
	} {
		o := subqOpts
		o.Reasoning = ReasoningOff // não há como desligar
		_, m := mustConvert(t, `{"model":"x","max_tokens":900,`+c.in+`,`+msg+`}`, o)
		same(t, c.in, m["reasoning"], c.want)
		if m["max_output_tokens"] != c.tokens || m["temperature"] != nil || m["top_p"] != nil || m["include"] != nil {
			t.Errorf("%s: %v", c.in, m)
		}
	}
}

func TestSubQToolsAndFiles(t *testing.T) {
	const tools = `"tools":[{"name":"A","input_schema":{"type":"object"}},{"name":"B","defer_loading":true,"input_schema":{"type":"object"}}]`
	o := subqOpts
	o.AppendTool = true
	for choice, want := range map[string]string{`{"type":"any"}`: "one of the available tools", `{"type":"tool","name":"B"}`: "the tool B"} {
		_, m := mustConvert(t, `{"model":"x","max_tokens":9,`+tools+`,"tool_choice":`+choice+`,"messages":[{"role":"user","content":"x"}]}`, o)
		b, _ := json.Marshal(m["input"])
		if m["tool_choice"] != "auto" || len(m["tools"].([]any)) != 2 || !strings.Contains(string(b), want) {
			t.Errorf("%s: %v %s", choice, m["tool_choice"], b)
		}
	}
	// a retirada sai da lista; a que entra no meio vai em tools
	_, m := mustConvert(t, `{"model":"x","max_tokens":9,`+tools+`,"messages":[{"role":"user","content":"x"},{"role":"system","content":[
	 {"type":"tool_removal","tool":{"type":"tool_reference","name":"A"}},
	 {"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"C","input_schema":{"type":"object"}}}}]}]}`, o)
	b, _ := json.Marshal(m)
	if n := len(m["tools"].([]any)); n != 2 || strings.Contains(string(b), `"name":"A"`) || strings.Contains(string(b), "additional_tools") || strings.Contains(string(b), "allowed_tools") {
		t.Errorf("%s", b)
	}
	// GIF e endereços não são aceitos: vai um aviso
	r, m := mustConvert(t, `{"model":"x","max_tokens":9,"messages":[{"role":"user","content":[
	 {"type":"image","source":{"type":"base64","media_type":"image/gif","data":"AA"}},
	 {"type":"image","source":{"type":"url","url":"https://x/a.png"}},
	 {"type":"document","source":{"type":"url","url":"https://x/a.pdf"}},
	 {"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"QQ=="}}]}]}`, o)
	b, _ = json.Marshal(m)
	if bytes.Count(b, []byte("omitted")) != 3 || !bytes.Contains(b, []byte(`"file_data":"data:application/pdf;base64,QQ=="`)) || bytes.Contains(b, []byte("https://")) || len(r.Dropped) == 0 {
		t.Errorf("%s", b)
	}
	// chamada sem resultado e resultado sem chamada: nada entre as chamadas e os resultados delas
	_, m = mustConvert(t, `{"model":"x","max_tokens":9,"messages":[{"role":"user","content":"x"},
	 {"role":"assistant","content":[{"type":"tool_use","id":"a","name":"A","input":{}},{"type":"tool_use","id":"b","name":"A","input":{}}]},
	 {"role":"user","content":[{"type":"text","text":"nota"},{"type":"tool_result","tool_use_id":"zz","content":"solto"},{"type":"tool_result","tool_use_id":"b","content":"ok"}]}]}`, o)
	var kinds []string
	for _, x := range m["input"].([]any) {
		kinds = append(kinds, x.(map[string]any)["type"].(string))
	}
	if got := strings.Join(kinds, " "); got != "message function_call function_call function_call_output message function_call_output" &&
		got != "message function_call function_call function_call_output function_call_output message" {
		t.Errorf("%s", got)
	}
	if _, bad := ConvertCount([]byte(convo), subqOpts); bad == nil {
		t.Error("a SubQ não conta tokens")
	}
	with, without := EstimateTokens([]byte(convo), subqOpts), EstimateTokens([]byte(strings.Replace(convo, `Sempre.`, ``, 1)), subqOpts)
	if with <= without {
		t.Errorf("as instruções não entram na estimativa: %d %d", with, without)
	}
}

// O raciocínio volta igual no turno seguinte, cifrado ou aberto.
func TestSubQReasoning(t *testing.T) {
	for _, c := range []struct{ item, want string }{
		{`{"id":"rs_019f","type":"reasoning","status":"completed","summary":[],"encrypted_content":"rt1.k1.mZ8q"}`,
			`{"type":"reasoning","id":"rs_019f","summary":[],"encrypted_content":"rt1.k1.mZ8q"}`},
		{`{"id":"rs_2","type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"um"},{"type":"reasoning_text","text":"dois"}]}`,
			`{"type":"reasoning","id":"rs_2","summary":[],"content":[{"type":"reasoning_text","text":"um"},{"type":"reasoning_text","text":"dois"}]}`},
	} {
		ask := `{"model":"x","max_tokens":9,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"x"}]}`
		r, _ := mustConvert(t, ask, subqOpts)
		out, _, bad := r.Response([]byte(`{"status":"completed","output":[` + c.item + `,{"type":"function_call","call_id":"call_1","name":"A","arguments":"{}","status":"completed"}]}`))
		if bad != nil {
			t.Fatal(bad)
		}
		content, _ := json.Marshal(decode(t, out)["content"])
		_, m := mustConvert(t, `{"model":"x","max_tokens":9,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"x"},{"role":"assistant","content":`+string(content)+`},
		 {"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"ok"}]}]}`, subqOpts)
		in := m["input"].([]any)
		same(t, "raciocínio", in[1], c.want)
		if in[2].(map[string]any)["type"] != "function_call" {
			t.Errorf("a chamada não vem logo depois: %v", in)
		}
	}
}

func TestSubQErrors(t *testing.T) {
	r, _ := mustConvert(t, convo, subqOpts)
	other, _ := mustConvert(t, convo, Options{})
	e := func(code, msg string) []byte {
		b, _ := json.Marshal(map[string]any{"error": map[string]string{"message": msg, "type": "x", "code": code}})
		return b
	}
	for _, c := range []struct {
		status  int
		code    string
		msg     string
		after   string
		want    Kind
		noRetry bool
	}{
		{402, "insufficient_credits", "The organization is out of credits.", "", KindCredit, true},
		{401, "invalid_api_key", "Missing or invalid authentication.", "", KindAuth, true},
		{403, "model_not_allowed", "Your API key or organization doesn't have access to the model.", "", KindModel, true},
		{403, "org_suspended", "The organization is suspended.", "", KindAuth, true},
		{404, "model_not_found", "No model has that ID.", "", KindModel, true},
		{400, "context_length_exceeded", "The messages plus max_tokens exceed the context window.", "", KindContext, true},
		{400, "unsupported_value", "reasoning effort none is not supported", "", KindFormat, true},
		{429, "rate_limit_exceeded", "Rate limit reached for Savant models in organization x (Start tier) on requests per min (RPM): Limit 500, Used 500, Requested 1. Please try again in 23s. See https://docs.subq.ai", "23", KindRate, false},
		{429, "rate_limit_exceeded", "Rate limit reached for Savant models in organization x (Start tier) on input tokens per min (ITPM): Limit 1,000, Used 0, Requested 2,000.", "", KindRate, true},
		{429, "model_rejected_request", "The model is receiving too many requests. Please try again in 5s.", "5", KindRate, false},
		{503, "authorization_failed", "Key lookup temporarily unavailable.", "", KindServer, false},
		{504, "model_backend_timeout", "The model did not respond in time.", "", KindServer, false},
		{529, "model_overloaded", "Overloaded.", "", KindServer, false},
	} {
		h := http.Header{}
		if c.after != "" {
			h.Set("Retry-After", c.after)
		}
		got := r.ConvertError(c.status, h, e(c.code, c.msg))
		if got.Kind != c.want || got.NoRetry != c.noRetry || c.after != "" && fmt.Sprint(int(got.RetryAfter.Seconds())) != c.after {
			t.Errorf("%d %s: %+v", c.status, c.code, got)
		}
	}
	if got := other.ConvertError(403, nil, e("model_not_allowed", "sem acesso")); got.Kind != KindAuth {
		t.Errorf("mudou para os outros: %+v", got)
	}
}
