package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Transcritos SINTÉTICOS: textos e valores obviamente falsos; nenhuma conversa real.

func jl(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func userStr(uuid, parent, text string) string {
	return jl(map[string]any{"type": "user", "uuid": uuid, "parentUuid": nilIfEmpty(parent), "timestamp": "2026-01-01T00:00:00Z",
		"message": map[string]any{"role": "user", "content": text}})
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func asstBlock(uuid, parent, msgID, stop string, blocks ...map[string]any) string {
	m := map[string]any{"id": msgID, "role": "assistant", "content": blocks}
	if stop != "" {
		m["stop_reason"] = stop
	} else {
		m["stop_reason"] = nil
	}
	return jl(map[string]any{"type": "assistant", "uuid": uuid, "parentUuid": nilIfEmpty(parent), "message": m})
}

func txt(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
func toolUse(id, name string, in map[string]any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": in}
}

func toolResultLine(uuid, parent, toolID, out string, isErr bool) string {
	return jl(map[string]any{"type": "user", "uuid": uuid, "parentUuid": parent,
		"message": map[string]any{"role": "user", "content": []map[string]any{
			{"type": "tool_result", "tool_use_id": toolID, "content": out, "is_error": isErr}}}})
}

func decodeAll(t *testing.T, lines ...string) []claudeRec {
	t.Helper()
	var recs []claudeRec
	var seq int64
	for _, l := range lines {
		r, st := decodeClaudeLine([]byte(l), seq)
		seq += int64(len(l)) + 1
		if st == decOK {
			recs = append(recs, r)
		}
	}
	return recs
}

func TestClaudeDecodeStringAndBlocks(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "pergunta de teste"),
		jl(map[string]any{"type": "user", "uuid": "u2", "parentUuid": "u1",
			"message": map[string]any{"role": "user", "content": []map[string]any{{"type": "text", "text": "bloco um"}, {"type": "image", "source": map[string]any{}}}}}),
	)
	if len(recs) != 2 || recs[0].Text != "pergunta de teste" || recs[1].Text != "bloco um" || recs[1].Images != 1 {
		t.Fatalf("recs=%+v", recs)
	}
}

func TestClaudeAssistantMergesByMessageID(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "faz isso"),
		asstBlock("a1", "u1", "msg_1", "", map[string]any{"type": "thinking", "thinking": "pensando"}),
		asstBlock("a2", "a1", "msg_1", "", txt("primeira parte")),
		asstBlock("a3", "a2", "msg_1", "end_turn", txt("segunda parte")),
	)
	items, phase := chatBuild(recs, chatBuildOpts{})
	if len(items) != 2 {
		t.Fatalf("items=%d %+v", len(items), items)
	}
	a := items[1]
	if a.ID != "msg_1" || len(a.Blocks) != 2 || a.Blocks[0].Text != "primeira parte" || !a.Done {
		t.Fatalf("assistente: %+v", a)
	}
	if phase != "ready" {
		t.Fatalf("fase %q", phase)
	}
	// pensamento só com "atividade interna"
	items, _ = chatBuild(recs, chatBuildOpts{Internal: true})
	if len(items[1].Blocks) != 3 || items[1].Blocks[0].Kind != "thinking" {
		t.Fatalf("interno: %+v", items[1].Blocks)
	}
}

func TestClaudeToolUsePairedWithResult(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "lista"),
		asstBlock("a1", "u1", "msg_1", "tool_use", toolUse("tool_X1", "Bash", map[string]any{"command": "ls -la", "description": "lista"})),
		toolResultLine("u2", "a1", "tool_X1", "arquivo-falso.txt", false),
	)
	items, phase := chatBuild(recs, chatBuildOpts{})
	if len(items) != 2 { // o tool_result não vira fala da pessoa
		t.Fatalf("items=%d", len(items))
	}
	b := items[1].Blocks[0]
	if b.Kind != "tool" || b.Tool != "Bash" || b.Brief != "ls -la" || !b.HasRes || b.Result != "arquivo-falso.txt" || b.Pending {
		t.Fatalf("bloco: %+v", b)
	}
	if phase != "busy" {
		t.Fatalf("fase %q (resultado entregue, agente ainda vai responder)", phase)
	}
	// sem resultado: pendente e ocupado
	items, phase = chatBuild(recs[:2], chatBuildOpts{})
	if !items[1].Blocks[0].Pending || phase != "busy" {
		t.Fatalf("pendente: %+v fase %q", items[1].Blocks[0], phase)
	}
}

func TestClaudeToolResultErrorAndBigAndList(t *testing.T) {
	big := strings.Repeat("x", chatMaxResult+500)
	l := jl(map[string]any{"type": "user", "uuid": "u2", "parentUuid": "a1",
		"message": map[string]any{"role": "user", "content": []map[string]any{
			{"type": "tool_result", "tool_use_id": "t1", "is_error": true, "content": []map[string]any{{"type": "text", "text": big}}}}}})
	recs := decodeAll(t,
		userStr("u0", "", "oi"),
		asstBlock("a1", "u0", "m1", "tool_use", toolUse("t1", "Read", map[string]any{"file_path": "/tmp/falso"})),
		l)
	items, _ := chatBuild(recs, chatBuildOpts{})
	b := items[1].Blocks[0]
	if !b.Err || !b.Big || len(b.Result) > chatMaxResult+8 {
		t.Fatalf("err=%v big=%v len=%d", b.Err, b.Big, len(b.Result))
	}
}

func TestClaudeTurnDurationEndsTurn(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "x"),
		asstBlock("a1", "u1", "m1", "tool_use", txt("vou rodar")),
		jl(map[string]any{"type": "system", "subtype": "turn_duration", "uuid": "s1", "parentUuid": "a1", "durationMs": 1234}),
	)
	_, phase := chatBuild(recs, chatBuildOpts{})
	if phase != "ready" {
		t.Fatalf("fase %q", phase)
	}
}

func TestClaudeCompactBoundaryAndSummary(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "antes"),
		asstBlock("a1", "u1", "m1", "end_turn", txt("resposta antes")),
		jl(map[string]any{"type": "system", "subtype": "compact_boundary", "uuid": "c1", "parentUuid": nil, "logicalParentUuid": "a1"}),
		jl(map[string]any{"type": "user", "uuid": "u2", "parentUuid": "c1", "isCompactSummary": true,
			"message": map[string]any{"role": "user", "content": "resumo falso da conversa"}}),
		userStr("u3", "u2", "depois"),
	)
	items, _ := chatBuild(recs, chatBuildOpts{})
	var kinds []string
	for _, it := range items {
		kinds = append(kinds, it.Kind)
	}
	if strings.Join(kinds, ",") != "user,assistant,separator,user" {
		t.Fatalf("tipos %v", kinds)
	}
	if items[2].Detail != "resumo falso da conversa" || items[3].Text != "depois" {
		t.Fatalf("separador %+v", items[2])
	}
}

func TestClaudeHiddenAndNoise(t *testing.T) {
	recs := decodeAll(t,
		jl(map[string]any{"type": "file-history-snapshot", "messageId": "x"}),
		jl(map[string]any{"type": "queue-operation", "operation": "enqueue"}),
		userStr("u1", "", "visível"),
		jl(map[string]any{"type": "attachment", "uuid": "t1", "parentUuid": "u1", "attachment": map[string]any{"type": "hook_success"}}),
		jl(map[string]any{"type": "user", "uuid": "m1", "parentUuid": "t1", "isMeta": true, "message": map[string]any{"role": "user", "content": "contexto injetado"}}),
		asstBlock("a1", "m1", "mm", "end_turn", txt("ok")),
	)
	items, _ := chatBuild(recs, chatBuildOpts{})
	if len(items) != 2 || items[0].Text != "visível" {
		t.Fatalf("items=%+v", items) // attachment e isMeta ocultos, cadeia passa por eles
	}
}

func TestClaudeBadLineAndHugeLine(t *testing.T) {
	if _, st := decodeClaudeLine([]byte(`{"type":"user", quebrado`), 0); st != decBad {
		t.Fatalf("linha inválida: %v", st)
	}
	huge := []byte(strings.Repeat("a", chatMaxLine+10))
	if _, st := decodeClaudeLine(huge, 0); st != decTooBig {
		t.Fatalf("linha enorme: %v", st)
	}
}

func TestClaudeSlashCommandText(t *testing.T) {
	recs := decodeAll(t, userStr("u1", "", "<command-name>/clear</command-name>\n<command-args></command-args>"))
	if recs[0].Text != "/clear" {
		t.Fatalf("texto %q", recs[0].Text)
	}
}

// rewind: o galho abandonado não aparece; segue-se o caminho do último registro.
func TestTailLeafPath(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "primeira"),
		asstBlock("a1", "u1", "m1", "end_turn", txt("resp 1")),
		userStr("u2", "a1", "galho abandonado"),
		asstBlock("a2", "u2", "m2", "end_turn", txt("resp do galho")),
		userStr("u3", "a1", "galho novo"), // rewind: volta a partir de a1
		asstBlock("a3", "u3", "m3", "end_turn", txt("resp nova")),
	)
	items, _ := chatBuild(recs, chatBuildOpts{})
	var texts []string
	for _, it := range items {
		if it.Kind == "user" {
			texts = append(texts, it.Text)
		}
	}
	if strings.Join(texts, "|") != "primeira|galho novo" {
		t.Fatalf("falas %v", texts)
	}
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

func userTexts(items []chatItem) string {
	var s []string
	for _, it := range items {
		if it.Kind == "user" {
			s = append(s, it.Text)
		}
	}
	return strings.Join(s, "|")
}

func TestTailPartialLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p, userStr("u1", "", "um"))
	tl := newClaudeTail(p, chatBuildOpts{})
	if _, _, err := tl.refresh(); err != nil {
		t.Fatal(err)
	}
	// metade de uma linha, sem \n
	half := userStr("u2", "u1", "dois")
	f, _ := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
	f.WriteString(half[:len(half)/2])
	f.Close()
	changed, _, err := tl.refresh()
	if err != nil || changed || userTexts(tl.items) != "um" {
		t.Fatalf("parcial: changed=%v err=%v itens=%q", changed, err, userTexts(tl.items))
	}
	f, _ = os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
	f.WriteString(half[len(half)/2:] + "\n")
	f.Close()
	changed, reloaded, err := tl.refresh()
	if err != nil || !changed || reloaded || userTexts(tl.items) != "um|dois" {
		t.Fatalf("completa: changed=%v reloaded=%v err=%v itens=%q", changed, reloaded, err, userTexts(tl.items))
	}
}

func TestTailRevOnlyChangedItems(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p, userStr("u1", "", "um"), asstBlock("a1", "u1", "m1", "tool_use", toolUse("t1", "Bash", map[string]any{"command": "x"})))
	tl := newClaudeTail(p, chatBuildOpts{})
	tl.refresh()
	rev0 := tl.rev
	writeLines(t, p, toolResultLine("u2", "a1", "t1", "ok", false))
	tl.refresh()
	if tl.rev <= rev0 {
		t.Fatal("rev não subiu")
	}
	var userRev, asstRev int64
	for _, it := range tl.items {
		if it.Kind == "user" {
			userRev = it.Rev
		} else {
			asstRev = it.Rev
		}
	}
	if userRev > rev0 || asstRev != tl.rev {
		t.Fatalf("só o item do agente muda: user=%d asst=%d rev0=%d rev=%d", userRev, asstRev, rev0, tl.rev)
	}
}

func TestTailTruncatedReloads(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p, userStr("u1", "", "antigo um"), userStr("u2", "u1", "antigo dois"))
	tl := newClaudeTail(p, chatBuildOpts{})
	tl.refresh()
	ep := tl.epoch
	os.WriteFile(p, []byte(userStr("n1", "", "novo")+"\n"), 0o600)
	_, reloaded, err := tl.refresh()
	if err != nil || !reloaded || tl.epoch == ep || userTexts(tl.items) != "novo" {
		t.Fatalf("reloaded=%v err=%v epoch=%d itens=%q", reloaded, err, tl.epoch, userTexts(tl.items))
	}
}

// arquivo grande: só a cauda é lida (esparso, 96 MB de zeros antes das linhas de verdade).
func TestTailLargeFileTailOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(96 << 20); err != nil {
		t.Skip("sem arquivo esparso:", err)
	}
	f.Close()
	// o "buraco" de zeros termina numa quebra de linha
	writeLines(t, p, "")
	var lines []string
	prev := ""
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("u%d", i)
		lines = append(lines, userStr(id, prev, fmt.Sprintf("fala %d", i)))
		prev = id
	}
	writeLines(t, p, lines...)
	tl := newClaudeTail(p, chatBuildOpts{})
	if _, _, err := tl.refresh(); err != nil {
		t.Fatal(err)
	}
	if tl.readBytes > int64(tailMaxBlocks)*tailBlock+4096 {
		t.Fatalf("leu %d bytes: mais que a janela da cauda", tl.readBytes)
	}
	if !strings.HasSuffix(userTexts(tl.items), "fala 49") || !tl.hasOlder() {
		t.Fatalf("itens=%d hasOlder=%v", len(tl.items), tl.hasOlder())
	}
}

func TestTailOlderPagesBackwards(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	pad := strings.Repeat("p", 40<<10)
	var lines []string
	prev := ""
	for i := 0; i < 160; i++ { // ~6,5 MB: a partida não alcança o começo
		id := fmt.Sprintf("u%d", i)
		lines = append(lines, userStr(id, prev, fmt.Sprintf("fala %d %s", i, pad)))
		prev = id
	}
	writeLines(t, p, lines...)
	tl := newClaudeTail(p, chatBuildOpts{})
	tl.refresh()
	if !tl.hasOlder() {
		t.Fatal("deveria haver trecho anterior")
	}
	before := len(tl.items)
	for i := 0; i < 20 && tl.hasOlder(); i++ {
		if _, err := tl.older(); err != nil {
			t.Fatal(err)
		}
	}
	if len(tl.items) <= before || tl.hasOlder() || !strings.HasPrefix(tl.items[0].Text, "fala 0 ") {
		t.Fatalf("antes=%d depois=%d older=%v", before, len(tl.items), tl.hasOlder())
	}
	for i := 1; i < len(tl.items); i++ {
		if tl.items[i].Seq <= tl.items[i-1].Seq {
			t.Fatal("ordem por seq quebrada")
		}
	}
}

func TestTailBadLinesAreCountedNotFatal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	writeLines(t, p, userStr("u1", "", "bom"), "{lixo", userStr("u2", "u1", "bom 2"))
	tl := newClaudeTail(p, chatBuildOpts{})
	if _, _, err := tl.refresh(); err != nil || tl.skipped != 1 || userTexts(tl.items) != "bom|bom 2" {
		t.Fatalf("err=%v skipped=%d itens=%q", err, tl.skipped, userTexts(tl.items))
	}
}

func asstUsage(uuid, parent, msgID, model string, in, cr, cc, out int, stop string) string {
	m := map[string]any{"id": msgID, "role": "assistant", "model": model,
		"content": []map[string]any{txt("resposta de teste")},
		"usage":   map[string]any{"input_tokens": in, "cache_read_input_tokens": cr, "cache_creation_input_tokens": cc, "output_tokens": out}}
	if stop != "" {
		m["stop_reason"] = stop
	}
	return jl(map[string]any{"type": "assistant", "uuid": uuid, "parentUuid": nilIfEmpty(parent), "message": m})
}

func TestChatLastUsageSumsInputAndCache(t *testing.T) {
	recs := decodeAll(t,
		userStr("u1", "", "oi"),
		asstUsage("a1", "u1", "m1", "claude-sonnet-5-5", 10, 1000, 200, 50, "end_turn"),
		userStr("u2", "a1", "mais"),
		asstUsage("a2", "u2", "m2", "claude-sonnet-5-5", 5, 138000, 700, 80, "end_turn"),
	)
	u := chatLastUsage(recs)
	if u == nil || u.Tokens != 138705 || u.Output != 80 || u.Model != "claude-sonnet-5-5" {
		t.Fatalf("usage=%+v", u)
	}
}

func TestChatLastUsageSkipsSyntheticSidechainAndEmpty(t *testing.T) {
	if chatLastUsage(nil) != nil {
		t.Fatal("sem registros deve ser nil")
	}
	recs := decodeAll(t,
		userStr("u1", "", "oi"),
		asstUsage("a1", "u1", "m1", "claude-opus-5", 3, 4000, 0, 9, "end_turn"),
		asstUsage("a2", "a1", "m2", "<synthetic>", 0, 0, 0, 0, "stop_sequence"),
	)
	u := chatLastUsage(recs)
	if u == nil || u.Tokens != 4003 || u.Model != "claude-opus-5" {
		t.Fatalf("usage=%+v", u)
	}
	// só usuário: nada
	if chatLastUsage(decodeAll(t, userStr("u1", "", "oi"))) != nil {
		t.Fatal("sem resposta do agente deve ser nil")
	}
}

func TestChatUsageNeverCarriesContent(t *testing.T) {
	recs := decodeAll(t, userStr("u1", "", "segredo"), asstUsage("a1", "u1", "m1", "claude-sonnet-5-5", 1, 2, 3, 4, "end_turn"))
	b, _ := json.Marshal(chatLastUsage(recs))
	if strings.Contains(string(b), "resposta de teste") || strings.Contains(string(b), "segredo") {
		t.Fatalf("usage vazou conteúdo: %s", b)
	}
}
