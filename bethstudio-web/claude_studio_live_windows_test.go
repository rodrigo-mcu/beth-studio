package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestClaudeStudioLive: a troca com um Claude Code de verdade ABERTO, no Windows, sem janela
// (ConPTY), com servidores falsos, chaves falsas e pastas temporárias.
//
//	BETHSTUDIO_TEST_CLAUDE=C:\caminho\claude.exe go test -run TestClaudeStudioLive -v .
func TestClaudeStudioLive(t *testing.T) {
	claude := os.Getenv("BETHSTUDIO_TEST_CLAUDE")
	if claude == "" {
		t.Skip("defina BETHSTUDIO_TEST_CLAUDE")
	}
	home, _ := cstLab(t)
	tool := filepath.Join(t.TempDir(), "com espaço", "bethstudio-tool.exe")
	if out, err := exec.Command("go", "build", "-o", tool, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	ponteToolPath = func() string { return tool }

	type call struct {
		srv, model, key string
		hist            []string
	}
	var mu sync.Mutex
	var calls []call
	mk := func(name, key string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/v1/messages") {
				w.WriteHeader(404)
				return
			}
			var b struct {
				Model    string          `json:"model"`
				Messages json.RawMessage `json:"messages"`
				Stream   bool            `json:"stream"`
			}
			_ = json.Unmarshal(raw, &b)
			c := call{srv: name, model: b.Model, key: "errada"}
			if r.Header.Get("X-Api-Key") == key || r.Header.Get("Authorization") == "Bearer "+key {
				c.key = "certa"
			}
			for _, q := range []string{"PERGUNTA1", "PERGUNTA2"} {
				if strings.Contains(string(b.Messages), q) {
					c.hist = append(c.hist, q)
				}
			}
			mu.Lock()
			calls = append(calls, c)
			mu.Unlock()
			if strings.Contains(r.URL.Path, "count_tokens") {
				_, _ = io.WriteString(w, `{"input_tokens":10}`)
				return
			}
			if !b.Stream {
				_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			ev := func(typ, d string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, d) }
			ev("message_start", `,"message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":1}}`)
			ev("content_block_start", `,"index":0,"content_block":{"type":"text","text":""}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"resposta de `+name+`"}`)
			ev("content_block_stop", `,"index":0`)
			ev("message_delta", `,"delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}`)
			ev("message_stop", "")
		}))
		t.Cleanup(s.Close)
		return s
	}
	a, b := mk("A", cstFakeA), mk("B", cstFakeB)
	prof := filepath.Join(home, ".claude-silk")
	work := filepath.Join(home, "proj")
	cstWrite(t, filepath.Join(work, "x.txt"), "x")
	cstWrite(t, filepath.Join(prof, "settings.json"), `{"apiKeyHelper":"echo %SILK_FALSA%","env":{"ANTHROPIC_BASE_URL":"`+a.URL+`","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a","CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":"1"},"model":"sonnet"}`)
	trust := map[string]any{"hasTrustDialogAccepted": true}
	cj, _ := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark", "projects": map[string]any{work: trust, strings.ReplaceAll(work, `\`, "/"): trust}})
	cstWrite(t, filepath.Join(prof, ".claude.json"), string(cj))

	var env []string
	for _, kv := range os.Environ() {
		u := strings.ToUpper(kv)
		if strings.HasPrefix(u, "ANTHROPIC") || strings.HasPrefix(u, "CLAUDE") || strings.HasPrefix(u, "WEZTERM") || strings.HasPrefix(u, "USERPROFILE=") || strings.HasPrefix(u, "HOME=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "CLAUDE_CONFIG_DIR="+prof, "SILK_FALSA="+cstFakeA, "USERPROFILE="+home, "HOME="+home)
	pty, err := startCAPTY(claude, nil, env, work)
	cstMust(t, err)
	defer func() { pty.Kill(); _, _ = pty.Wait() }()
	var out strings.Builder
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := pty.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	waitCall := func(srv, q string) bool {
		for i := 0; i < 60; i++ {
			mu.Lock()
			for _, c := range calls {
				if c.srv == srv && strings.Contains(strings.Join(c.hist, " "), q) {
					mu.Unlock()
					time.Sleep(2 * time.Second)
					return true
				}
			}
			mu.Unlock()
			time.Sleep(250 * time.Millisecond)
		}
		return false
	}
	ask := func(q string) {
		_, _ = pty.Write([]byte(q))
		time.Sleep(time.Second)
		_, _ = pty.Write([]byte("\r"))
	}
	dump := func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range calls {
			t.Logf("%+v", c)
		}
		s := out.String()
		t.Logf("tela: %q", s[max(0, len(s)-3000):])
	}
	time.Sleep(10 * time.Second)
	ask("PERGUNTA1")
	if !waitCall("A", "PERGUNTA1") {
		dump()
		t.Fatal("a primeira pergunta não chegou ao provedor A")
	}
	id, err := cstSave(cstProvider{Name: "B", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b"}}, cstFakeB)
	cstMust(t, err)
	side := cstSides(context.Background())[0]
	cstMust(t, cstUse(context.Background(), id, side, false))
	time.Sleep(4 * time.Second)
	ask("PERGUNTA2")
	ok := waitCall("B", "PERGUNTA2")
	dump()
	if !ok {
		t.Fatal("a sessão aberta não foi para o provedor B")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, c := range calls {
		if c.key != "certa" {
			t.Errorf("chave errada em %s", c.srv)
		}
		if c.srv == "B" && len(c.hist) > 0 && (c.model != "modelo-b" || len(c.hist) != 2) {
			t.Errorf("sem o histórico ou com o modelo velho: %+v", c)
		}
	}
}
