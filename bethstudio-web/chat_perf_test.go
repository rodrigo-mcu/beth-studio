package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Conversa sintética do tamanho das reais (dezenas de MB), para medir o chat. Nada aqui é de uma conversa de verdade.

var perfWords = strings.Fields("o arquivo da rotina que grava parcela estava com data errada e por isso relatório contrato cliente teste servidor painel janela rolagem mensagem agente terminal resposta consulta banco índice coluna valor novo antigo limite cache leitura escrita erro correção versão")

func perfText(r *rand.Rand, n int) string {
	var b strings.Builder
	for b.Len() < n {
		w := perfWords[r.Intn(len(perfWords))]
		switch r.Intn(28) {
		case 0:
			w = "**" + w + "**"
		case 1:
			w = "`src/lib/" + w + ".ts`"
		case 2:
			w = "docs/" + w + "/tela.png"
		case 3:
			w += "."
		case 4:
			w = "`" + w + "()`"
		}
		b.WriteString(w + " ")
	}
	return strings.TrimSpace(b.String()) + "."
}

func perfAnswer(r *rand.Rand) string {
	var b strings.Builder
	b.WriteString("**Pronto.** " + perfText(r, 260) + "\n\n")
	for i := 0; i < 3+r.Intn(6); i++ {
		b.WriteString("- **" + perfWords[r.Intn(len(perfWords))] + ":** " + perfText(r, 60+r.Intn(160)) + "\n")
	}
	b.WriteString("\n### Detalhes\n\n" + perfText(r, 300+r.Intn(900)) + "\n\n")
	if r.Intn(2) == 0 {
		b.WriteString("```ts\n")
		for i := 0; i < 8+r.Intn(40); i++ {
			fmt.Fprintf(&b, "  const v%d = await ler(\"%s\", { limite: %d }); // %s\n", i, perfWords[r.Intn(len(perfWords))], r.Intn(999), perfWords[r.Intn(len(perfWords))])
		}
		b.WriteString("```\n\n")
	}
	if r.Intn(3) == 0 {
		b.WriteString("| Tela | Uso | Efeito |\n| --- | --- | --- |\n")
		for i := 0; i < 4+r.Intn(8); i++ {
			b.WriteString("| " + perfText(r, 12) + " | " + perfText(r, 20) + " | " + perfText(r, 40) + " |\n")
		}
		b.WriteString("\n")
	}
	return b.String() + perfText(r, 200)
}

// writePerfTranscript grava um .jsonl sintético de pelo menos size bytes e devolve o fim da cadeia (uuid).
func writePerfTranscript(t testing.TB, path string, size int64, seed int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := rand.New(rand.NewSource(seed))
	at := time.Now().Add(-30 * time.Hour)
	parent, n, wrote := "", 0, int64(0)
	line := func(typ string, msg map[string]any) {
		n++
		at = at.Add(4 * time.Second)
		id := fmt.Sprintf("s%d-%08d", seed, n)
		m := map[string]any{"type": typ, "uuid": id, "timestamp": at.UTC().Format(time.RFC3339Nano), "sessionId": "sintetica", "cwd": `C:\exemplo`, "version": "2.0.0"}
		if parent != "" {
			m["parentUuid"] = parent
		}
		for k, v := range msg {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		k, _ := f.Write(append(b, '\n'))
		wrote += int64(k)
		parent = id
	}
	asst := func(stop string, blocks ...map[string]any) {
		var s any
		if stop != "" {
			s = stop
		}
		line("assistant", map[string]any{"message": map[string]any{"id": fmt.Sprintf("m%d-%d", seed, n), "role": "assistant", "model": "claude-sonnet-5-6", "stop_reason": s, "content": blocks,
			"usage": map[string]any{"input_tokens": 3, "cache_read_input_tokens": 559000, "output_tokens": 700}}})
	}
	tools := []string{"Read", "Edit", "Bash", "Bash", "Grep", "Read"}
	for wrote < size {
		at = at.Add(3 * time.Minute)
		line("user", map[string]any{"message": map[string]any{"role": "user", "content": perfText(r, 60+r.Intn(400))}})
		for i, k := 0, 4+r.Intn(26); i < k; i++ {
			if r.Intn(4) == 0 {
				asst("", map[string]any{"type": "text", "text": perfText(r, 80+r.Intn(300))})
			}
			name, id := tools[r.Intn(len(tools))], fmt.Sprintf("t%d-%d", seed, n)
			in := map[string]any{"file_path": fmt.Sprintf(`C:\exemplo\src\lib\m%d.ts`, r.Intn(60))}
			switch name {
			case "Edit":
				in["old_string"], in["new_string"] = perfText(r, 300)+"\n"+perfText(r, 200), perfText(r, 300)+"\n"+perfText(r, 400)
			case "Bash":
				in = map[string]any{"command": "npm test -- " + perfText(r, 60)}
			case "Grep":
				in = map[string]any{"pattern": perfWords[r.Intn(len(perfWords))]}
			}
			asst("tool_use", map[string]any{"type": "tool_use", "id": id, "name": name, "input": in})
			res := 200 + r.Intn(3500)
			if r.Intn(40) == 0 {
				res = 60000
			}
			line("user", map[string]any{"message": map[string]any{"role": "user", "content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": perfText(r, res), "is_error": r.Intn(25) == 0}}}})
		}
		asst("end_turn", map[string]any{"type": "text", "text": perfAnswer(r)})
	}
}

// Dados da página dev/chat-perf.html: BETH_CHAT_PERF_DIR=<pasta> go test -run TestChatPerfFixtures
func TestChatPerfFixtures(t *testing.T) {
	dir := os.Getenv("BETH_CHAT_PERF_DIR")
	if dir == "" {
		t.Skip("só quando pedido")
	}
	for i := int64(1); i <= 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("conversa%d.jsonl", i))
		writePerfTranscript(t, p, 17<<20, i)
		tail := newClaudeTail(p, chatBuildOpts{})
		if _, _, err := tail.refresh(); err != nil {
			t.Fatal(err)
		}
		first := len(tail.items)
		for k := 0; k < 3; k++ { // o que se acumula com o chat aberto por horas
			_, _ = tail.older()
		}
		r := &chatReader{pane: int(i), session: fmt.Sprintf("s%d", i), tail: tail}
		snap := chatSnapshot(r, chatPollReq{}, true, time.Now())
		b, _ := json.Marshal(snap)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("poll%d.json", i)), b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("conversa %d: partida %d itens; na página %d itens, %d KB", i, first, len(tail.items), len(b)>>10)
	}
}

func BenchmarkChatTail(b *testing.B) {
	p := filepath.Join(b.TempDir(), "c.jsonl")
	writePerfTranscript(b, p, 17<<20, 1)
	b.Run("partida", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			tail := newClaudeTail(p, chatBuildOpts{})
			if _, _, err := tail.refresh(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("mensagem-nova", func(b *testing.B) {
		tail := newClaudeTail(p, chatBuildOpts{})
		if _, _, err := tail.refresh(); err != nil {
			b.Fatal(err)
		}
		for k := 0; k < 3; k++ {
			_, _ = tail.older()
		}
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			b.Fatal(err)
		}
		defer f.Close()
		parent := tail.recs[len(tail.recs)-1].UUID
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			id := fmt.Sprintf("n%d-%d", b.N, i)
			fmt.Fprintf(f, `{"type":"assistant","uuid":"%s","parentUuid":"%s","timestamp":"2026-12-30T10:00:00Z","message":{"id":"%s","role":"assistant","content":[{"type":"text","text":"passo"}]}}`+"\n", id, parent, id)
			parent = id
			if _, _, err := tail.refresh(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
