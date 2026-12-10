package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Telas reais (get-text --escapes dos terminais e um Claude Code novo num pty), com o
// texto pessoal trocado e os escapes como vieram.
func TestClaudeInputStateFixtures(t *testing.T) {
	b, err := os.ReadFile("testdata/claude_input_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Screen string `json:"screen"`
		Kind   string `json:"kind"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, c := range cases {
		kind, text := claudeInputState(c.Screen)
		kinds[c.Kind]++
		if kind != c.Kind || text != c.Text {
			t.Errorf("%s: %s %q, esperava %s %q", c.Name, kind, text, c.Kind, c.Text)
		}
	}
	if kinds["suggestion"] < 3 || kinds["draft"] < 2 || kinds["empty"] < 3 {
		t.Fatalf("poucos casos: %v", kinds)
	}
}

// A fixture da hibernação também: caixa "parada" nunca tem rascunho, e o texto
// digitado de lá é rascunho aqui.
func TestClaudeInputStateHibFixtures(t *testing.T) {
	b, err := os.ReadFile("frontend/tests/fixtures/hib_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Screen string `json:"screen"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"sugestão esmaecida na caixa":              {"suggestion", "Explique o módulo de testes"},
		"texto normal na caixa":                    {"draft", "texto digitado pela metade"},
		"sugestão Try":                             {"empty", ""},
		"caixa vazia ❯":                            {"empty", ""},
		"continuação":                              {"draft", "segunda linha"},
		"com cores (SGR), texto digitado":          {"draft", "me explica isso"},
		"pedido de permissão":                      {"empty", ""},
		"cor com 2 nos parâmetros não é esmaecido": {"draft", "texto em cor escura"},
	}
	seen := 0
	for _, c := range cases {
		w, ok := want[c.Name]
		if !ok {
			continue
		}
		seen++
		if kind, text := claudeInputState(c.Screen); kind != w[0] || text != w[1] {
			t.Errorf("%s: %s %q, esperava %s %q", c.Name, kind, text, w[0], w[1])
		}
	}
	if seen != len(want) {
		t.Fatalf("achou %d de %d casos", seen, len(want))
	}
}

func screenEvent(pane int, text string, offset int) []byte {
	b, _ := json.Marshal(map[string]any{"ev": "screen", "pane_id": pane, "text": text, "offset": offset})
	return b
}

// drain: os eventos claude_input que o cliente recebeu.
func drainClaudeInput(c *client) []map[string]any {
	var out []map[string]any
	for {
		select {
		case m := <-c.out:
			var ev map[string]any
			if json.Unmarshal(m, &ev) == nil && ev["ev"] == "claude_input" {
				out = append(out, ev)
			}
		case <-time.After(20 * time.Millisecond):
			return out
		}
	}
}

const ciSuggest = "─────────────────── s ─\n\x1b[39m❯ \x1b(B\x1b[0;2mroda os testes\x1b(B\x1b[0m\n──────────────────────\n  ? for shortcuts"
const ciDraft = "─────────────────── s ─\n\x1b[39m❯ meu texto\n──────────────────────\n  ? for shortcuts"

// Só o celular que olha um terminal de Claude recebe, e só quando muda.
func TestClaudeInputSentToPhoneOnly(t *testing.T) {
	h, _ := newWatchHub()
	h.paneAgentMap = map[int]string{4: "claude", 5: "codex"}
	pc, phone := h.add(), h.add()
	phone.phone = true
	drainClaudeInput(pc)
	drainClaudeInput(phone)
	h.setWatch(pc, []int{4, 5})
	h.setWatch(phone, []int{4, 5})

	h.fromBridge(screenEvent(4, ciSuggest, 0))
	got := drainClaudeInput(phone)
	if len(got) != 1 || got[0]["kind"] != "suggestion" || got[0]["text"] != "roda os testes" || got[0]["pane_id"] != float64(4) {
		t.Fatalf("celular recebeu %v", got)
	}
	if got := drainClaudeInput(pc); len(got) != 0 {
		t.Fatalf("o Studio no PC não recebe: %v", got)
	}
	// mesma caixa de novo (a tela mudou em outro lugar): nada
	h.fromBridge(screenEvent(4, ciSuggest+"\n", 0))
	if got := drainClaudeInput(phone); len(got) != 0 {
		t.Fatalf("repetiu: %v", got)
	}
	// rascunho
	h.fromBridge(screenEvent(4, ciDraft, 0))
	if got := drainClaudeInput(phone); len(got) != 1 || got[0]["kind"] != "draft" || got[0]["text"] != "meu texto" {
		t.Fatalf("rascunho: %v", got)
	}
	// terminal que não é de Claude
	h.fromBridge(screenEvent(5, ciSuggest, 0))
	if got := drainClaudeInput(phone); len(got) != 0 {
		t.Fatalf("codex: %v", got)
	}
	// deixa de olhar e volta: recebe de novo (da tela guardada)
	h.setWatch(phone, []int{5})
	h.setWatch(phone, []int{4, 5})
	if got := drainClaudeInput(phone); len(got) != 1 || got[0]["kind"] != "draft" {
		t.Fatalf("ao voltar: %v", got)
	}
	// rolado para o histórico: não muda nada
	h.fromBridge(screenEvent(4, "linhas antigas", 30))
	if got := drainClaudeInput(phone); len(got) != 0 {
		t.Fatalf("histórico: %v", got)
	}
}

func TestClaudeInputClip(t *testing.T) {
	long := strings.Repeat("a", claudeInputMaxRunes+10)
	if got := claudeInputClip(long); len([]rune(got)) != claudeInputMaxRunes {
		t.Fatalf("len = %d", len([]rune(got)))
	}
}
