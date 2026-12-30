package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- pane -> transcrito ---------------------------------------------------------------

func TestPaneToTranscriptRecordRules(t *testing.T) {
	recs := []agentRecord{
		{SessionID: "aaaaaaaa-1111", Pane: 3, At: 10},
		{SessionID: "bbbbbbbb-2222", Pane: 3, At: 20},
		{SessionID: "cccccccc-3333", Pane: 3, At: 30, Ended: 99}, // encerrada: não vale
		{SessionID: "dddddddd-4444", Pane: -1, At: 40},           // sem pane (só pasta): não vale
		{SessionID: "../../etc/x", Pane: 5, At: 50},              // id malicioso
	}
	r, ok := chatRecordFor(recs, 3)
	if !ok || r.SessionID != "bbbbbbbb-2222" {
		t.Fatalf("pane 3: %+v %v", r, ok)
	}
	for _, p := range []int{-1, 5, 9} {
		if _, ok := chatRecordFor(recs, p); ok {
			t.Fatalf("pane %d não deveria ter chat", p)
		}
	}
}

func fakePaths(files map[string]string, distros []string) (chatPathDeps, *[]string) {
	var globs []string
	return chatPathDeps{
		home:           func() string { return `C:\Users\teste` },
		runningDistros: func() []string { return distros },
		glob: func(p string) []string {
			globs = append(globs, p)
			for pat, res := range files {
				if p == pat {
					return []string{res}
				}
			}
			return nil
		},
	}, &globs
}

func TestPaneToTranscriptWindows(t *testing.T) {
	sid := "aaaaaaaa-1111"
	pat := filepath.Join(`C:\Users\teste`, ".claude", "projects", "*", sid+".jsonl")
	d, _ := fakePaths(map[string]string{pat: "ACHADO.jsonl"}, nil)
	p, st := chatResolvePath(agentRecord{SessionID: sid, Pane: 1, Side: "windows"}, d)
	if st != chatStOK || p != "ACHADO.jsonl" {
		t.Fatalf("%q %q", p, st)
	}
	d, _ = fakePaths(nil, nil)
	if _, st := chatResolvePath(agentRecord{SessionID: sid, Pane: 1}, d); st != chatStNoFile {
		t.Fatalf("estado %q", st)
	}
}

func TestPaneToTranscriptWSLUsesNetworkPathAndOnlyRunningDistros(t *testing.T) {
	sid := "aaaaaaaa-1111"
	want := `\\wsl.localhost\Debian\home\*\.claude\projects\*\` + sid + ".jsonl"
	d, globs := fakePaths(map[string]string{want: `\\wsl.localhost\Debian\home\u\.claude\projects\x\s.jsonl`}, []string{"Debian"})
	p, st := chatResolvePath(agentRecord{SessionID: sid, Pane: 1, Side: "wsl"}, d)
	if st != chatStOK || !strings.HasPrefix(p, `\\wsl.localhost\Debian`) {
		t.Fatalf("%q %q", p, st)
	}
	for _, g := range *globs {
		if strings.Contains(g, "Ubuntu") {
			t.Fatalf("varreu distro que não roda: %s", g)
		}
	}
	// distro parada: nada é aberto (abrir \\wsl.localhost ligaria a distro)
	d, globs = fakePaths(nil, nil)
	if _, st := chatResolvePath(agentRecord{SessionID: sid, Pane: 1, Side: "wsl"}, d); st != chatStWSLDown || len(*globs) != 0 {
		t.Fatalf("estado %q globs=%v", st, *globs)
	}
	// fallback: $HOME real da distro quando /home/* não acha
	d, _ = fakePaths(map[string]string{filepath.Join(`\\wsl.localhost\Debian\srv\u`, ".claude", "projects", "*", sid+".jsonl"): "VIA_HOME.jsonl"}, []string{"Debian"})
	d.wslHome = func(string) string { return `\\wsl.localhost\Debian\srv\u` }
	if p, st := chatResolvePath(agentRecord{SessionID: sid, Pane: 1, Side: "wsl"}, d); st != chatStOK || p != "VIA_HOME.jsonl" {
		t.Fatalf("fallback: %q %q", p, st)
	}
}

func TestPaneToTranscriptRejectsMaliciousSession(t *testing.T) {
	d, globs := fakePaths(nil, nil)
	if _, st := chatResolvePath(agentRecord{SessionID: `..\..\segredo`, Pane: 1}, d); st != chatStNoSession || len(*globs) != 0 {
		t.Fatalf("estado %q", st)
	}
}

// ---- coordenador ---------------------------------------------------------------------

type chatHarness struct {
	c    *chatCoord
	dir  string
	recs []agentRecord
	logs []string
	mu   sync.Mutex
	now  time.Time
	save [][]byte
}

func newChatHarness(t *testing.T) *chatHarness {
	h := &chatHarness{dir: t.TempDir(), now: time.Unix(1_800_000_000, 0)}
	h.c = newChatCoord(chatDeps{
		records: func() []agentRecord { return h.recs },
		paths: chatPathDeps{
			home:           func() string { return h.dir },
			runningDistros: func() []string { return nil },
			glob:           globFiles,
		},
		now: func() time.Time { return h.now },
		logf: func(f string, a ...any) {
			h.mu.Lock()
			h.logs = append(h.logs, fmt.Sprintf(f, a...))
			h.mu.Unlock()
		},
		save: func(b []byte) error { h.save = append(h.save, b); return nil },
	})
	return h
}

func (h *chatHarness) session(t *testing.T, pane int, sid string, lines ...string) string {
	t.Helper()
	proj := filepath.Join(h.dir, ".claude", "projects", "proj")
	os.MkdirAll(proj, 0o755)
	p := filepath.Join(proj, sid+".jsonl")
	writeLines(t, p, lines...)
	h.recs = append(h.recs[:0:0], agentRecord{SessionID: sid, Pane: pane, At: h.now.Unix(), Agent: "claude"})
	return p
}

func TestChatDefaultsToTerminalAndNoReaders(t *testing.T) {
	h := newChatHarness(t)
	h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"))
	st := h.c.State()
	if st.Default != "terminal" || st.Panes["1"].View != "" || h.c.Readers() != 0 {
		t.Fatalf("estado %+v readers=%d", st, h.c.Readers())
	}
}

func TestChatPollDeltaAndSessionSwitch(t *testing.T) {
	h := newChatHarness(t)
	p := h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "um"))
	r1 := h.c.Poll(chatPollReq{Pane: 1})
	if r1.State != chatStOK || !r1.Reset || len(r1.Items) != 1 || r1.Session != "aaaaaaaa-1111" {
		t.Fatalf("%+v", r1)
	}
	req := chatPollReq{Pane: 1, Session: r1.Session, Epoch: r1.Epoch, Since: r1.Rev}
	if r := h.c.Poll(req); r.Reset || len(r.Items) != 0 {
		t.Fatalf("sem novidade: %+v", r)
	}
	writeLines(t, p, userStr("u2", "u1", "dois"))
	r2 := h.c.Poll(req)
	if r2.Reset || len(r2.Items) != 1 || r2.Items[0].Text != "dois" {
		t.Fatalf("delta: %+v", r2)
	}
	// /clear: o hook grava outra sessão no mesmo terminal
	h.session(t, 1, "bbbbbbbb-2222", userStr("n1", "", "nova conversa"))
	r3 := h.c.Poll(chatPollReq{Pane: 1, Session: r1.Session, Epoch: r2.Epoch, Since: r2.Rev})
	if !r3.Reset || r3.Session != "bbbbbbbb-2222" || len(r3.Items) != 1 || r3.Items[0].Text != "nova conversa" {
		t.Fatalf("troca de sessão: %+v", r3)
	}
}

func TestChatNoSessionNoFileStates(t *testing.T) {
	h := newChatHarness(t)
	if r := h.c.Poll(chatPollReq{Pane: 7}); r.State != chatStNoSession {
		t.Fatalf("estado %q", r.State)
	}
	h.recs = []agentRecord{{SessionID: "aaaaaaaa-1111", Pane: 7, At: 1}}
	r := h.c.Poll(chatPollReq{Pane: 7})
	if r.State != chatStNoFile {
		t.Fatalf("estado %q", r.State)
	}
	// o arquivo aparece: só é procurado de novo depois do intervalo
	proj := filepath.Join(h.dir, ".claude", "projects", "p")
	os.MkdirAll(proj, 0o755)
	writeLines(t, filepath.Join(proj, "aaaaaaaa-1111.jsonl"), userStr("u1", "", "oi"))
	if r := h.c.Poll(chatPollReq{Pane: 7}); r.State != chatStNoFile {
		t.Fatalf("antes do intervalo: %q", r.State)
	}
	h.now = h.now.Add(chatRetryEvery + time.Second)
	if r := h.c.Poll(chatPollReq{Pane: 7}); r.State != chatStOK || len(r.Items) != 1 {
		t.Fatalf("depois do intervalo: %+v", r)
	}
}

func TestChatReaderCapAndIdleSweep(t *testing.T) {
	h := newChatHarness(t)
	proj := filepath.Join(h.dir, ".claude", "projects", "p")
	os.MkdirAll(proj, 0o755)
	h.recs = nil
	for i := 0; i < chatMaxReaders+2; i++ {
		sid := fmt.Sprintf("aaaaaaaa-%04d", i)
		writeLines(t, filepath.Join(proj, sid+".jsonl"), userStr("u", "", "x"))
		h.recs = append(h.recs, agentRecord{SessionID: sid, Pane: i, At: 1})
	}
	for i := 0; i < chatMaxReaders; i++ {
		if r := h.c.Poll(chatPollReq{Pane: i}); r.State != chatStOK {
			t.Fatalf("pane %d: %q", i, r.State)
		}
	}
	if r := h.c.Poll(chatPollReq{Pane: chatMaxReaders}); r.State != chatStLimit {
		t.Fatalf("passou do teto: %q", r.State)
	}
	// parados por 30 s: descartados, e há vaga
	h.now = h.now.Add(chatIdle + time.Second)
	if r := h.c.Poll(chatPollReq{Pane: chatMaxReaders}); r.State != chatStOK {
		t.Fatalf("depois do descarte: %q", r.State)
	}
	if h.c.Readers() != 1 {
		t.Fatalf("leitores %d", h.c.Readers())
	}
	h.c.Close(chatMaxReaders)
	if h.c.Readers() != 0 {
		t.Fatal("close não fechou")
	}
}

// Sair da aba e voltar: o leitor guardado manda só o que mudou, não a conversa inteira.
func TestChatClosedReaderResumesWhereItStopped(t *testing.T) {
	h := newChatHarness(t)
	p := h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "primeira"))
	r := h.c.Poll(chatPollReq{Pane: 1})
	h.c.Close(1)
	if h.c.Readers() != 0 {
		t.Fatal("guardado não pode contar como aberto")
	}
	writeLines(t, p, userStr("u2", "u1", "segunda"))
	h.now = h.now.Add(chatIdle + time.Minute)
	back := h.c.Poll(chatPollReq{Pane: 1, Session: r.Session, Epoch: r.Epoch, Since: r.Rev})
	if back.Reset || len(back.Items) != 1 || back.Items[0].ID != "u2" {
		t.Fatalf("na volta: %+v", back)
	}
	// passado o prazo, começa do zero
	h.c.Close(1)
	h.now = h.now.Add(chatKeep + time.Minute)
	if back = h.c.Poll(chatPollReq{Pane: 1, Session: r.Session, Epoch: back.Epoch, Since: back.Rev}); !back.Reset || len(back.Items) != 2 {
		t.Fatalf("depois do prazo: %+v", back)
	}
}

func TestChatKeepsFewClosedReaders(t *testing.T) {
	h := newChatHarness(t)
	h.recs = nil
	for i := 0; i < chatMaxKept+3; i++ {
		h.session(t, i, fmt.Sprintf("aaaaaaaa-%04d", i), userStr("u", "", "x"))
		h.now = h.now.Add(time.Second)
		h.c.Poll(chatPollReq{Pane: i})
		h.c.Close(i)
	}
	if n := len(h.c.readers); n != chatMaxKept || h.c.readers[0] != nil {
		t.Fatalf("guardados %d, o mais antigo devia sair", n)
	}
}

func TestChatViewPrefsPersistBySession(t *testing.T) {
	h := newChatHarness(t)
	h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"))
	if err := h.c.SetView(1, "chat"); err != nil {
		t.Fatal(err)
	}
	if h.c.State().Panes["1"].View != "chat" {
		t.Fatal("visão não gravada")
	}
	if err := h.c.SetView(1, "xx"); err == nil {
		t.Fatal("modo inválido aceito")
	}
	if err := h.c.SetView(9, "chat"); err == nil {
		t.Fatal("terminal sem sessão aceito")
	}
	if err := h.c.SetDefault("both"); err != nil {
		t.Fatal(err)
	}
	// recarrega do que foi gravado
	last := h.save[len(h.save)-1]
	c2 := newChatCoord(chatDeps{records: func() []agentRecord { return h.recs }, now: time.Now, logf: func(string, ...any) {},
		load: func() ([]byte, bool) { return last, true }})
	st := c2.State()
	if st.Default != "both" || st.Panes["1"].View != "chat" {
		t.Fatalf("recarregado: %+v", st)
	}
	_ = h.c.SetView(1, "")
	if h.c.State().Panes["1"].View != "" {
		t.Fatal("seguir o padrão não limpou")
	}
}

func TestChatInternalPrefRebuildsReader(t *testing.T) {
	h := newChatHarness(t)
	h.session(t, 1, "aaaaaaaa-1111", userStr("u1", "", "x"),
		asstBlock("a1", "u1", "m1", "end_turn", map[string]any{"type": "thinking", "thinking": "pensamento falso"}, txt("resposta")))
	r := h.c.Poll(chatPollReq{Pane: 1})
	if len(r.Items[1].Blocks) != 1 {
		t.Fatalf("sem interno: %+v", r.Items[1].Blocks)
	}
	_ = h.c.SetInternal(true)
	r = h.c.Poll(chatPollReq{Pane: 1, Session: r.Session, Epoch: r.Epoch, Since: r.Rev})
	if !r.Reset || len(r.Items[1].Blocks) != 2 {
		t.Fatalf("com interno: %+v", r)
	}
}

// Privacidade: o log só leva contagens, ids e estados; nunca texto da conversa.
func TestChatNeverLogsContent(t *testing.T) {
	h := newChatHarness(t)
	const sentinel = "SENTINELA-SEGREDO-FALSO-12345"
	p := h.session(t, 1, "aaaaaaaa-1111",
		userStr("u1", "", sentinel+" fala"),
		asstBlock("a1", "u1", "m1", "tool_use", toolUse("t1", "Bash", map[string]any{"command": "echo " + sentinel})),
		toolResultLine("u2", "a1", "t1", sentinel+" saida", false),
		"{linha quebrada "+sentinel,
	)
	r := h.c.Poll(chatPollReq{Pane: 1})
	got, _ := jsonString(r)
	if !strings.Contains(got, sentinel) {
		t.Fatal("a janela precisa receber o texto")
	}
	writeLines(t, p, userStr("u3", "u2", sentinel+" mais"))
	h.c.Poll(chatPollReq{Pane: 1, Session: r.Session, Epoch: r.Epoch, Since: r.Rev})
	h.c.Close(1)
	if len(h.logs) == 0 {
		t.Fatal("esperava ao menos uma linha de contagem")
	}
	for _, l := range h.logs {
		if strings.Contains(l, sentinel) || strings.Contains(l, "fala") {
			t.Fatalf("conteúdo no log: %q", l)
		}
	}
}

func jsonString(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func TestChatLastReplyForInbox(t *testing.T) {
	h := newChatHarness(t)
	if r := h.c.Last(3); r.State != chatStNoSession || r.Text != "" {
		t.Fatalf("sem sessão: %+v", r)
	}
	const sentinel = "SENTINELA-INBOX-FALSA-777"
	h.session(t, 3, "aaaaaaaa-1111",
		userStr("u1", "", "faz"),
		asstBlock("a1", "u1", "m1", "end_turn", txt("primeira resposta")),
		userStr("u2", "a1", "e agora?"),
		asstBlock("a2", "u2", "m2", "tool_use", txt("Vou olhar."), toolUse("t1", "Bash", map[string]any{"command": "ls"})),
		toolResultLine("u3", "a2", "t1", "ok", false),
		asstBlock("a3", "u3", "m3", "end_turn", txt(sentinel+" pronto")),
	)
	r := h.c.Last(3)
	if r.State != chatStOK || r.Session != "aaaaaaaa-1111" || r.Text != sentinel+" pronto" {
		t.Fatalf("última resposta: %+v", r)
	}
	if h.c.Readers() != 0 {
		t.Fatalf("a prévia não pode criar leitor: %d", h.c.Readers())
	}
	for _, l := range h.logs {
		if strings.Contains(l, sentinel) {
			t.Fatalf("conteúdo no log: %q", l)
		}
	}
	long := strings.Repeat("x", chatLastMax+50) + "FIM"
	if got := chatLastText([]chatItem{{Kind: "assistant", Blocks: []chatBlock{{Kind: "text", Text: long}}}}); len([]rune(got)) != chatLastMax || !strings.HasSuffix(got, "FIM") {
		t.Fatalf("corte: %d", len(got))
	}
}
