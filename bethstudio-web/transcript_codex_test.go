package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Todos os textos daqui são inventados.

func cxRec(typ string, payload any) string {
	b, _ := json.Marshal(map[string]any{"timestamp": "2030-01-02T03:04:05.000Z", "type": typ, "payload": payload})
	return string(b)
}

type cxm = map[string]any

func cxMsg(role, text string, extra ...any) string {
	kind := "input_text"
	if role == "assistant" {
		kind = "output_text"
	}
	p := cxm{"type": "message", "role": role, "content": []cxm{{"type": kind, "text": text}}}
	for i := 0; i+1 < len(extra); i += 2 {
		p[extra[i].(string)] = extra[i+1]
	}
	return cxRec("response_item", p)
}

func cxEvent(typ string, extra cxm) string {
	p := cxm{"type": typ}
	for k, v := range extra {
		p[k] = v
	}
	return cxRec("event_msg", p)
}

func cxBuild(t *testing.T, internal bool, lines ...string) ([]chatItem, string, *chatCtxUsage) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tail := newCodexTail(p, chatBuildOpts{Internal: internal})
	if _, _, err := tail.refresh(); err != nil {
		t.Fatal(err)
	}
	if tail.skipped != 0 {
		t.Fatalf("linhas ignoradas por erro: %d", tail.skipped)
	}
	return tail.items, tail.phase, tail.usage
}

func TestCodexConversation(t *testing.T) {
	lines := []string{
		cxRec("session_meta", cxm{"id": "x", "source": "cli"}),
		cxEvent("task_started", cxm{"model_context_window": 200000}),
		cxRec("turn_context", cxm{"model": "gpt-teste", "cwd": "/x"}),
		cxMsg("developer", "instrução do programa"),
		cxMsg("user", "<environment_context>\n<cwd>/x</cwd></environment_context>"),
		cxMsg("user", "# AGENTS.md instructions for /x\nregras"),
		cxMsg("user", "conserte a soma"),
		cxEvent("user_message", cxm{"message": "conserte a soma"}),
		cxRec("response_item", cxm{"type": "reasoning", "summary": []cxm{{"type": "summary_text", "text": "pensando"}}, "encrypted_content": "CIFRADO"}),
		cxMsg("assistant", "Vou olhar.", "phase", "commentary"),
		cxEvent("agent_message", cxm{"message": "Vou olhar."}),
		cxRec("response_item", cxm{"type": "function_call", "name": "exec_command", "call_id": "c1", "arguments": `{"cmd":"go test ./...","workdir":"/x"}`}),
		cxRec("response_item", cxm{"type": "function_call_output", "call_id": "c1", "output": "Process exited with code 1\nOutput:\nFAIL"}),
		cxRec("response_item", cxm{"type": "custom_tool_call", "name": "apply_patch", "call_id": "c2", "input": "*** Begin Patch\n*** Update File: a.go\n@@\n-x\n+y\n*** Add File: b.go\n+z\n*** End Patch"}),
		cxRec("response_item", cxm{"type": "custom_tool_call_output", "call_id": "c2", "output": `{"output":"Success","metadata":{"exit_code":0}}`}),
		cxEvent("token_count", cxm{"info": cxm{"last_token_usage": cxm{"input_tokens": 1234, "output_tokens": 5}, "model_context_window": 100000}}),
	}
	items, phase, u := cxBuild(t, false, lines...)
	if len(items) != 4 || phase != "busy" {
		t.Fatalf("itens=%d fase=%q", len(items), phase)
	}
	if items[0].Kind != "user" || items[0].Text != "conserte a soma" {
		t.Fatalf("pessoa: %+v", items[0])
	}
	if b := items[2].Blocks[0]; b.Tool != "Bash" || b.Brief != "go test ./..." || !b.Err || !b.HasRes || b.Pending {
		t.Fatalf("comando: %+v", b)
	}
	ed := items[3].Blocks
	if len(ed) != 2 || ed[0].Brief != "a.go" || ed[1].Brief != "b.go" || ed[0].Err || !ed[1].HasRes {
		t.Fatalf("edição: %+v", ed)
	}
	var in struct {
		File  string `json:"file_path"`
		Patch string `json:"patch"`
	}
	if json.Unmarshal([]byte(ed[0].Input), &in) != nil || in.File != "a.go" || in.Patch != "@@\n-x\n+y\n" {
		t.Fatalf("entrada: %q", ed[0].Input)
	}
	if u == nil || u.Tokens != 1234 || u.Limit != 100000 || u.Model != "gpt-teste" {
		t.Fatalf("tokens: %+v", u)
	}
	items, phase, _ = cxBuild(t, true, append(lines, cxMsg("assistant", "Pronto.", "phase", "final_answer"), cxEvent("task_complete", nil))...)
	if len(items) != 6 || items[1].Blocks[0].Kind != "thinking" || !items[5].Done || phase != "ready" {
		t.Fatalf("fim: %d itens, fase %q", len(items), phase)
	}
	if b, _ := json.Marshal(items); strings.Contains(string(b), "CIFRADO") {
		t.Fatal("o raciocínio cifrado apareceu")
	}
}

func TestCodexUserKindsImagesAndAnswers(t *testing.T) {
	blocks := []codexContent{{"input_text", "<image name=[Image #1]>"}, {"input_image", ""}, {"input_text", "</image>"}, {"input_text", "veja"}, {"input_text", "lembrete do programa"}}
	kinds := []string{"user.image", "user.image", "user.image", "user.text", "goal.internal_context"}
	if s, n := codexUserText(blocks, kinds); s != "veja" || n != 1 {
		t.Fatalf("%q %d", s, n)
	}
	if s, _ := codexUserText([]codexContent{{"input_text", "<send_user_message_question_reply>sim</send_user_message_question_reply>"}}, nil); s != "sim" {
		t.Fatalf("resposta: %q", s)
	}
	if s, _ := codexUserText([]codexContent{{"input_text", "<div>meu html</div>"}}, nil); s != "<div>meu html</div>" {
		t.Fatalf("html da pessoa sumiu: %q", s)
	}
}

func TestCodexRollbackCompactAbort(t *testing.T) {
	items, phase, _ := cxBuild(t, false,
		cxMsg("user", "um"), cxMsg("assistant", "r1"), cxEvent("task_complete", nil),
		cxMsg("user", "dois"), cxMsg("assistant", "r2"), cxEvent("task_complete", nil),
		cxEvent("thread_rolled_back", cxm{"num_turns": 1}),
		cxRec("compacted", cxm{"message": "resumo"}),
		cxMsg("user", "três"),
		cxRec("response_item", cxm{"type": "function_call", "name": "shell", "call_id": "z", "arguments": `{"command":["bash","-lc","sleep 9"]}`}),
		cxEvent("turn_aborted", cxm{"reason": "interrupted"}))
	var got []string
	for _, it := range items {
		s := it.Kind + ":" + it.Text
		for _, b := range it.Blocks {
			s += b.Text + b.Brief
			if b.Pending {
				t.Fatal("ferramenta interrompida ficou em andamento")
			}
		}
		got = append(got, s)
	}
	if want := "user:um|assistant:r1|separator:Conversa compactada|user:três|assistant:sleep 9"; strings.Join(got, "|") != want || phase != "ready" {
		t.Fatalf("%v fase=%q", got, phase)
	}
}

func TestCodexTurnErrorShows(t *testing.T) {
	items, phase, _ := cxBuild(t, false, cxMsg("user", "x"), cxEvent("task_complete", cxm{"error": cxm{"message": "sem rede"}}))
	if len(items) != 2 || items[1].Blocks[0].Text != "Erro: sem rede" || phase != "ready" {
		t.Fatalf("%+v %q", items, phase)
	}
}

func TestCodexNestedFileChangeOnlyOnce(t *testing.T) {
	fc := func(id string) string {
		return cxEvent("item_completed", cxm{"item": cxm{"type": "FileChange", "id": id, "status": "completed", "changes": cxm{"/x/a.go": cxm{"type": "add", "content": "um\ndois\n"}}}})
	}
	items, _, _ := cxBuild(t, false, cxMsg("user", "x"),
		cxRec("response_item", cxm{"type": "custom_tool_call", "name": "apply_patch", "call_id": "p1", "input": "*** Begin Patch\n*** Add File: a.go\n+um\n*** End Patch"}), fc("p1"), fc("outro"))
	if len(items) != 3 {
		t.Fatalf("itens=%d", len(items))
	}
	if !strings.Contains(items[2].Blocks[0].Input, `+um\n+dois`) {
		t.Fatalf("%q", items[2].Blocks[0].Input)
	}
}

func TestCodexRolloutHeadSubagent(t *testing.T) {
	for i, c := range []struct {
		src any
		sub bool
	}{{"cli", false}, {cxm{"subagent": cxm{"thread_spawn": cxm{}}}, true}} {
		p := filepath.Join(t.TempDir(), fmt.Sprint(i))
		_ = os.WriteFile(p, []byte(cxRec("session_meta", cxm{"id": "abc", "source": c.src})+"\n"), 0o600)
		if id, sub, ok := codexRolloutHead(p); !ok || id != "abc" || sub != c.sub {
			t.Fatalf("%d: %q %v %v", i, id, sub, ok)
		}
	}
}

// TestCodexRealCounts: BETHSTUDIO_CODEX_REAL=<pasta sessions>; só imprime contagens.
func TestCodexRealCounts(t *testing.T) {
	root := os.Getenv("BETHSTUDIO_CODEX_REAL")
	if root == "" {
		t.Skip("sem BETHSTUDIO_CODEX_REAL")
	}
	files, _ := filepath.Glob(filepath.Join(root, "*", "*", "*", "rollout-*.jsonl"))
	c := map[string]int{}
	for _, f := range files {
		c["arquivos"]++
		_, sub, ok := codexRolloutHead(f)
		if !ok {
			c["sem cabeçalho"]++
		}
		if sub {
			c["subagente"]++
		}
		tail := newCodexTail(f, chatBuildOpts{Internal: true})
		if _, _, err := tail.refresh(); err != nil {
			c["erro"]++
			continue
		}
		// a conversa inteira de uma vez (a janela a lê em trechos)
		tail.recs, tail.lines, tail.skipped = nil, 0, 0
		b, err := os.ReadFile(f)
		if err != nil {
			c["erro"]++
			continue
		}
		tail.recs = tail.decodeLines(b, 0)
		tail.rebuild(true)
		c["linhas"] += tail.lines
		c["puladas"] += tail.skipped
		c["fase "+tail.phase]++
		if tail.usage != nil && tail.usage.Limit > 0 {
			c["com janela"]++
		}
		seen := map[string]bool{}
		for _, it := range tail.items {
			c["item "+it.Kind]++
			if seen[it.ID] {
				c["id repetido"]++
			}
			seen[it.ID] = true
			if it.Kind == "user" && codexAutoRe.MatchString(it.Text) {
				c["pessoa com etiqueta"]++
			}
			for _, b := range it.Blocks {
				c["bloco "+b.Kind]++
				if b.Kind == "tool" {
					c["ferramenta "+b.Tool]++
					if b.Tool == "Edit" && !json.Valid([]byte(b.Input)) {
						c["edição com JSON partido"]++
					}
				}
			}
		}
	}
	t.Log(c)
}
