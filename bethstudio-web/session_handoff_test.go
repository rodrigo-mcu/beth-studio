package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func waitIdle(t *testing.T, s *sessionSizeState) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s.mu.Lock()
		busy := s.busy
		s.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("contagem não terminou")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSessionSizeCountsCompactsIncrementally(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "abcdef12-0000.jsonl")
	line := `{"type":"user","message":"fala de \"subtype\":\"compact_boundary\" no texto"}` + "\n"
	boundary := `{"type":"system","subtype":"compact_boundary","compactMetadata":{}}` + "\n"
	var b strings.Builder
	for i := 0; i < 3000; i++ { // passa de um pedaço (1 MB): fronteira no meio
		b.WriteString(strings.Repeat("x", 400) + line)
		if i%1000 == 999 {
			b.WriteString(boundary)
		}
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	old, oldPause := claudeSessionPath, sessionCountPause
	claudeSessionPath = func(side, distro, id string) string { return p }
	sessionCountPause = 0
	defer func() { claudeSessionPath, sessionCountPause = old, oldPause }()

	s := &sessionSizeState{files: map[string]*sessFile{}}
	now := time.Unix(1000, 0)
	// abaixo do limite: só o tamanho, sem contar
	info := s.lookup("windows", "", "abcdef12-0000", 1<<40, now)
	if info.Size != int64(b.Len()) || info.Known {
		t.Fatalf("abaixo do limite: %+v", info)
	}
	info = s.lookup("windows", "", "abcdef12-0000", 1, now)
	waitIdle(t, s)
	info = s.lookup("windows", "", "abcdef12-0000", 1, now)
	if !info.Known || info.Compacts != 3 {
		t.Fatalf("contagem: %+v", info)
	}
	// cresce: só o pedaço novo é lido (cortando o marcador no meio do append)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(boundary[:20])
	f.Close()
	info = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(time.Minute))
	waitIdle(t, s)
	f, _ = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(boundary[20:])
	f.Close()
	_ = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(2*time.Minute))
	waitIdle(t, s)
	info = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(2*time.Minute))
	if info.Compacts != 4 || !info.Known {
		t.Fatalf("depois de crescer: %+v", info)
	}
	// dentro do TTL não olha o disco de novo
	_ = os.WriteFile(p, []byte("x"), 0o600)
	if info = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(2*time.Minute+time.Second)); info.Size == 1 {
		t.Fatal("olhou o disco dentro do TTL")
	}
	// trocado (menor): zera a contagem
	info = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(5*time.Minute))
	waitIdle(t, s)
	info = s.lookup("windows", "", "abcdef12-0000", 1, now.Add(5*time.Minute))
	if info.Size != 1 || info.Compacts != 0 {
		t.Fatalf("arquivo trocado: %+v", info)
	}
}

func TestApplySessionSizes(t *testing.T) {
	m := map[int]PaneUsage{
		1: {Pane: 1, Agent: &paneAgentUse{Agent: "claude", Session: "abcdef12-1", Resume: true, Side: "wsl", Distro: "Ubuntu"}},
		2: {Pane: 2, Agent: &paneAgentUse{Agent: "codex"}},
		3: {Pane: 3, Agent: &paneAgentUse{Agent: "claude", Session: "abcdef12-3", Resume: true}},
	}
	look := func(side, distro, id string) sessionInfo {
		if id == "abcdef12-1" && side == "wsl" && distro == "Ubuntu" {
			return sessionInfo{Size: 1400 << 20, Compacts: 54, Known: true}
		}
		return sessionInfo{Size: 50 << 20}
	}
	out := applySessionSizes(m, 200<<20, time.Now(), look)
	if !out[1].BigSession || out[1].Agent.Compacts != 54 || !out[1].Agent.CompactsKnown || out[1].Agent.SessionBytes != 1400<<20 {
		t.Fatalf("1: %+v %+v", out[1], out[1].Agent)
	}
	if out[2].BigSession || out[2].Agent.SessionBytes != 0 {
		t.Fatalf("codex não entra: %+v", out[2])
	}
	if out[3].BigSession || out[3].Agent.SessionBytes != 50<<20 {
		t.Fatalf("3: %+v", out[3])
	}
	if m[1].Agent.SessionBytes != 0 {
		t.Fatal("mexeu no original")
	}
}

func TestHandoffTexts(t *testing.T) {
	day := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)
	p, err := handoffFile(`C:\mcu\repo\x\`, "1e9c7959-d61c-4b76", day)
	if err != nil || p != `C:\mcu\repo\x\HANDOFF-beth-studio-2026-12-03-1e9c7959.md` {
		t.Fatalf("windows: %q %v", p, err)
	}
	p, err = handoffFile("/home/u/proj", "1e9c7959-d61c-4b76", day)
	if err != nil || p != "/home/u/proj/HANDOFF-beth-studio-2026-12-03-1e9c7959.md" {
		t.Fatalf("wsl: %q %v", p, err)
	}
	if _, err := handoffFile("", "1e9c7959-d61c", day); err == nil {
		t.Fatal("sem pasta")
	}
	if _, err := handoffFile("/a\nb", "1e9c7959-d61c", day); err == nil {
		t.Fatal("quebra de linha na pasta")
	}
	if _, err := handoffFile("/a", "../x", day); err == nil {
		t.Fatal("sessão inválida")
	}
	if got := handoffPrompt("/a/H.md"); got != "Grave agora em /a/H.md onde parou, pendências e decisões, sem segredos e sem commit, e responda PRONTO." {
		t.Fatal(got)
	}
	if got := handoffNext("/a/H.md"); got != "Leia /a/H.md e continue de onde parou." {
		t.Fatal(got)
	}
}

func TestScreenSaysDone(t *testing.T) {
	prompt := "> Grave agora em /home/u/p/HANDOFF.md onde parou, pendências e decisões, sem segredos e sem commit, e responda\n  PRONTO."
	if screenSaysDone(prompt) {
		t.Fatal("o próprio pedido não vale")
	}
	for _, s := range []string{prompt + "\n\n● PRONTO", prompt + "\n⏺ PRONTO.", "● **PRONTO**\n\n>"} {
		if !screenSaysDone(s) {
			t.Fatalf("não viu: %q", s)
		}
	}
	if screenSaysDone("● PRONTO para gravar?") {
		t.Fatal("frase com PRONTO no meio")
	}
}

func TestHandoffLocalPathAndWritten(t *testing.T) {
	if got := handoffLocalPath(`C:\x\H.md`, "windows", ""); got != `C:\x\H.md` {
		t.Fatal(got)
	}
	if runtime.GOOS == "windows" {
		if got := handoffLocalPath("/home/u/H.md", "wsl", "Ubuntu"); got != `\\wsl.localhost\Ubuntu\home\u\H.md` {
			t.Fatal(got)
		}
	}
	if got := handoffLocalPath("/home/u/H.md", "wsl", "bad name"); got != "" {
		t.Fatal(got)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "H.md")
	since := time.Now()
	if handoffWritten(p, since) {
		t.Fatal("não existe")
	}
	_ = os.WriteFile(p, []byte("x"), 0o600)
	if !handoffWritten(p, since) {
		t.Fatal("existe")
	}
	old := since.Add(-time.Hour)
	_ = os.Chtimes(p, old, old)
	if handoffWritten(p, since) {
		t.Fatal("arquivo velho não vale")
	}
}

func TestBigSessionMBNormalized(t *testing.T) {
	if got := (AgentResumeSettings{}).normalized().BigSessionMB; got != 200 {
		t.Fatal(got)
	}
	if got := (AgentResumeSettings{BigSessionMB: 3}).normalized().BigSessionMB; got != 10 {
		t.Fatal(got)
	}
	if got := (AgentResumeSettings{BigSessionMB: 500}).normalized().BigSessionMB; got != 500 {
		t.Fatal(got)
	}
}
