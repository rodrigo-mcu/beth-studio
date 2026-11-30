package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Amostras fictícias nos formatos achados em 2026-11-29 (agent_title.go).

func TestClaudeTitleFromPrefersRename(t *testing.T) {
	b := []byte(`ux":"linha cortada no começo do pedaço"}
{"type":"ai-title","aiTitle":"Ajuste do terminal","sessionId":"s1"}
{"parentUuid":"x","type":"user","message":{"content":"{\"type\":\"custom-title\",\"customTitle\":\"falso\"}"}}
{"type":"custom-title","customTitle":"  MEU   PROJETO ","sessionId":"s1"}
{"type":"agent-name","agentName":"MEU PROJETO","sessionId":"s1"}
{"type":"ai-title","aiTitle":"Outro título","sessionId":"s1"}
`)
	got := claudeTitleFrom(b)
	if got.Title != "MEU PROJETO" || got.Source != "user" {
		t.Fatalf("got %+v", got)
	}
}

func TestClaudeTitleFromAIAndSummary(t *testing.T) {
	got := claudeTitleFrom([]byte(`{"type":"ai-title","aiTitle":"Primeiro"}
{"type":"ai-title","aiTitle":"Consumo de CPU"}
`))
	if got.Title != "Consumo de CPU" || got.Source != "ai" {
		t.Fatalf("got %+v", got)
	}
	got = claudeTitleFrom([]byte(`{"type":"summary","summary":"Resumo antigo","leafUuid":"u"}` + "\n"))
	if got.Title != "Resumo antigo" || got.Source != "ai" {
		t.Fatalf("summary: %+v", got)
	}
	if got := claudeTitleFrom([]byte(`{"type":"user","message":{}}` + "\n")); got.Title != "" {
		t.Fatalf("sem título: %+v", got)
	}
}

func TestMergeClaudeTitles(t *testing.T) {
	user := sessionTitle{"NOME", "user"}
	ai := sessionTitle{"auto", "ai"}
	if got := mergeClaudeTitles(ai, user); got != user {
		t.Fatalf("o /rename do começo vale mais que o título automático: %+v", got)
	}
	if got := mergeClaudeTitles(user, ai); got != user {
		t.Fatalf("%+v", got)
	}
	if got := mergeClaudeTitles(sessionTitle{}, ai); got != ai {
		t.Fatalf("%+v", got)
	}
}

func TestCleanTitle(t *testing.T) {
	if got := cleanTitle(" a\n b\t c "); got != "a b c" {
		t.Fatalf("%q", got)
	}
	if got := cleanTitle(strings.Repeat("é", 200)); len([]rune(got)) != agentTitleMax {
		t.Fatalf("%d", len([]rune(got)))
	}
}

func TestClaudeTitleFileAndCache(t *testing.T) {
	home := t.TempDir()
	id := "11111111-2222-3333-4444-555555555555"
	dir := filepath.Join(home, ".claude", "projects", "C--proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".jsonl")
	// /rename só no começo, seguido de muito texto: o fim sozinho não acha
	body := `{"type":"custom-title","customTitle":"BETH","sessionId":"` + id + `"}` + "\n" +
		strings.Repeat(`{"type":"user","message":"`+strings.Repeat("x", 1000)+`"}`+"\n", 400) +
		`{"type":"ai-title","aiTitle":"Automático"}` + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &agentTitleState{claudeLoc: map[string]claudeLoc{}, files: map[string]*fileTitleCache{}, codexIdx: map[string]*codexIndexCache{}, codexMeta: map[string]codexRollout{}, panes: map[string]paneTitleCache{}}
	if got := s.claudeTitle([]string{home}, id); got.Title != "BETH" || got.Source != "user" {
		t.Fatalf("got %+v", got)
	}
	// /rename novo no fim
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"type":"custom-title","customTitle":"NOVO NOME"}` + "\n")
	f.Close()
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(p, future, future)
	if got := s.claudeTitle([]string{home}, id); got.Title != "NOVO NOME" {
		t.Fatalf("depois do /rename: %+v", got)
	}
	if got := s.claudeTitle([]string{home}, "99999999-2222-3333-4444-555555555555"); got.Title != "" {
		t.Fatalf("sessão sem arquivo: %+v", got)
	}
}

func TestCodexIndexNames(t *testing.T) {
	b := []byte(`{"id":"a","thread_name":"Primeiro nome","updated_at":"2026-11-25T21:47:09Z"}
{"id":"b","thread_name":"Verificar projeto","updated_at":"2026-11-25T21:48:13Z"}
{"id":"a","thread_name":"Nome novo","updated_at":"2026-11-26T10:00:00Z"}
quebrado
`)
	m := codexIndexNames(b)
	if m["a"] != "Nome novo" || m["b"] != "Verificar projeto" || len(m) != 2 {
		t.Fatalf("%v", m)
	}
}

func TestCodexRolloutMetaAndSession(t *testing.T) {
	home := t.TempDir()
	start := time.Now().Add(-time.Hour)
	day := filepath.Join(home, ".codex", "sessions", start.Format("2006"), start.Format("01"), start.Format("02"))
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "01a22986-2ca1-7791-9384-9a0c270bbdf6"
	other := "01a214ac-416c-7a53-afa4-7b9e2a029429"
	write := func(id, cwd string) {
		line := `{"timestamp":"2026-11-29T22:56:29.967Z","ordinal":0,"type":"session_meta","payload":{"session_id":"` + id + `","id":"` + id + `","cwd":"` + cwd + `"}}` + "\n"
		if err := os.WriteFile(filepath.Join(day, "rollout-2026-11-29T19-56-29-"+id+".jsonl"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(id, `C:\\proj\\a`)
	write(other, `C:\\proj\\b`)
	if err := os.WriteFile(filepath.Join(home, ".codex", "session_index.jsonl"), []byte(`{"id":"`+id+`","thread_name":"Revisar o Studio"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &agentTitleState{claudeLoc: map[string]claudeLoc{}, files: map[string]*fileTitleCache{}, codexIdx: map[string]*codexIndexCache{}, codexMeta: map[string]codexRollout{}, panes: map[string]paneTitleCache{}}
	if got := s.codexSession(home, `c:\proj\a\`, start.Unix()); got != id {
		t.Fatalf("sessão: %q", got)
	}
	old := agentHomes
	agentHomes = func(string, string) []string { return []string{home} }
	defer func() { agentHomes = old }()
	got := s.resolveOne(agentTitleReq{Agent: "codex", Side: "windows", Cwd: `C:\proj\a`, Start: start.Unix()})
	if got.Title != "Revisar o Studio" {
		t.Fatalf("título: %+v", got)
	}
	// dois Codex na mesma pasta: não chuta
	if got := s.resolveOne(agentTitleReq{Agent: "codex", Side: "windows", Cwd: `C:\proj\a`, Start: start.Unix(), Ambiguous: true}); got.Title != "" {
		t.Fatalf("ambíguo: %+v", got)
	}
	// com o id na linha de comando, mesmo ambíguo
	if got := s.resolveOne(agentTitleReq{Agent: "codex", Cmd: "codex resume " + id, Cwd: `C:\proj\b`, Ambiguous: true}); got.Title != "Revisar o Studio" {
		t.Fatalf("resume: %+v", got)
	}
	// sem nome no índice: nada
	if got := s.resolveOne(agentTitleReq{Agent: "codex", Cwd: `C:\proj\b`, Start: start.Unix()}); got.Title != "" {
		t.Fatalf("sem nome: %+v", got)
	}
}

func TestCodexRolloutMetaLongLine(t *testing.T) {
	first := []byte(`{"timestamp":"x","type":"session_meta","payload":{"id":"abc","cwd":"/mnt/c/proj","base_instructions":"` + strings.Repeat("y", 100))
	m := codexRolloutMeta(first, "rollout-2026-11-29T19-56-29-01a22986-2ca1-7791-9384-9a0c270bbdf6.jsonl")
	if m.Cwd != "/mnt/c/proj" || m.ID != "01a22986-2ca1-7791-9384-9a0c270bbdf6" {
		t.Fatalf("%+v", m)
	}
}

func TestCursorTitle(t *testing.T) {
	home := t.TempDir()
	cwd := "/mnt/kingston/mcu/repo/proj"
	dir := cursorChatsDir(home, cwd)
	now := time.Now()
	mk := func(id, title string, upd time.Time) {
		d := filepath.Join(dir, id)
		_ = os.MkdirAll(d, 0o755)
		js := `{"schemaVersion":1,"createdAtMs":1,"hasConversation":true,"title":"` + title + `","updatedAtMs":` + itoaMs(upd) + `,"cwd":"` + cwd + `"}`
		if err := os.WriteFile(filepath.Join(d, "meta.json"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("4aa16872-2956-4f11-a31e-5b858fd49ba1", "Chat antigo", now.Add(-48*time.Hour))
	mk("de27930c-f6ff-4eec-85d7-bb843113a00d", "Plugin DLL Limit", now)
	start := now.Add(-time.Hour).Unix()
	if got := cursorTitle(home, cwd, "", start); got.Title != "Plugin DLL Limit" {
		t.Fatalf("%+v", got)
	}
	if got := cursorTitle(home, cwd, "4aa16872-2956-4f11-a31e-5b858fd49ba1", start); got.Title != "Chat antigo" {
		t.Fatalf("--resume: %+v", got)
	}
	if got := cursorTitle(home, "/outra/pasta", "", start); got.Title != "" {
		t.Fatalf("outra pasta: %+v", got)
	}
}

func itoaMs(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

func TestCursorChatsDirIsMD5OfCwd(t *testing.T) {
	// conferido: md5("C:\mcu\repo\agents-skills") é o nome da pasta do Cursor
	if got := filepath.Base(cursorChatsDir("h", `C:\mcu\repo\agents-skills`)); got != "ba3a1a444222107487d7b9972053f851" {
		t.Fatalf("%s", got)
	}
}

func TestCmdSessionID(t *testing.T) {
	id := "01a22986-2ca1-7791-9384-9a0c270bbdf6"
	cases := map[string]string{
		"codex resume " + id:                      id,
		"node /x/codex.js resume " + id:           id,
		"cursor-agent --resume=" + id:             id,
		"cursor-agent --resume " + id:             id,
		"codex":                                   "",
		"cursor-agent --resume nao-e-um-id-valido": "",
	}
	for cmd, want := range cases {
		agent := "codex"
		if strings.HasPrefix(cmd, "cursor") {
			agent = "cursor"
		}
		if got := cmdSessionID(agent, cmd); got != want {
			t.Errorf("%q: %q", cmd, got)
		}
	}
}

func TestTitleRequestsAndAmbiguous(t *testing.T) {
	m := map[int]PaneUsage{
		1: {Pane: 1, Agent: &paneAgentUse{Agent: "claude", Session: "s1", Side: "windows"}},
		2: {Pane: 2, Agent: &paneAgentUse{Agent: "codex", Side: "wsl", Distro: "Debian", Cwd: "/p"}},
		3: {Pane: 3, Agent: &paneAgentUse{Agent: "codex", Side: "wsl", Distro: "Debian", Cwd: "/p/"}},
		4: {Pane: 4, Agent: &paneAgentUse{Agent: "cursor", Side: "windows"}},
		5: {Pane: 5, Agent: &paneAgentUse{Agent: "grok", Side: "windows", Cwd: "C:\\x"}},
		6: {Pane: 6, Agent: &paneAgentUse{Agent: "claude", Side: "wsl"}}, // sem sessão: nada
		7: {Pane: 7},
	}
	reqs := titleRequests(m, map[int]string{4: `C:\proj`})
	got := map[int]agentTitleReq{}
	for _, r := range reqs {
		got[r.Pane] = r
	}
	if len(reqs) != 4 {
		t.Fatalf("%+v", reqs)
	}
	if !got[2].Ambiguous || !got[3].Ambiguous || got[1].Ambiguous || got[4].Ambiguous {
		t.Fatalf("ambíguos: %+v", reqs)
	}
	if got[4].Cwd != `C:\proj` {
		t.Fatalf("pasta do terminal: %+v", got[4])
	}
}

func TestWithTitlesCopiesAgent(t *testing.T) {
	tr := &paneUsageTracker{cpu: map[apKey]paneCPUSample{}, hot: map[apKey]int{}, last: map[int]PaneUsage{}}
	orig := &paneAgentUse{Agent: "claude"}
	tr.last[1] = PaneUsage{Pane: 1, Agent: orig}
	tr.last[2] = PaneUsage{Pane: 2}
	out := tr.withTitles(map[int]sessionTitle{1: {"BETH", "user"}, 2: {"x", "ai"}})
	if out[1].Agent.Title != "BETH" || out[1].Agent.TitleSource != "user" || orig.Title != "" {
		t.Fatalf("%+v %+v", out[1].Agent, orig)
	}
	if out[2].Agent != nil {
		t.Fatal("terminal sem agente ganhou agente")
	}
	if u, _ := tr.get(1); u.Agent.Title != "BETH" {
		t.Fatal("get não viu o título")
	}
}
