package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const profSID = "63450e42-d667-4e86-8de9-3ec07cb25527"

func profJSONL(t *testing.T, home, dir, sid string, age time.Duration) string {
	t.Helper()
	p := filepath.Join(home, dir, "projects", "-repo", sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	_ = os.Chtimes(p, at, at)
	return p
}

func TestFindSessionFileInProfiles(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".claude-code-router"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, ".claude-router-profiles"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte("{}"), 0o644)
	find := func(profile, sid string) string { return findSessionFile(globFiles, home, nil, profile, sid) }
	if p := find("", profSID); p != "" {
		t.Fatalf("achou %q sem haver conversa", p)
	}
	profJSONL(t, home, ".claude-max3", "aaaaaaaa-1111", 0) // outra sessão, mais nova: nunca vale
	silk := profJSONL(t, home, ".claude-silk", profSID, time.Hour)
	if p := find("", profSID); p != silk {
		t.Fatalf("silk: %q", p)
	}
	// entre dois perfis, o mais novo; com o perfil do processo conhecido, o dele
	sid2 := "bbbbbbbb-2222"
	old2 := profJSONL(t, home, ".claude-max1", sid2, time.Hour)
	new2 := profJSONL(t, home, ".claude2", sid2, time.Minute)
	if p := find("", sid2); p != new2 {
		t.Fatalf("mais novo: %q", p)
	}
	if p := find(filepath.Join(home, ".claude-max1"), sid2); p != old2 {
		t.Fatalf("do processo: %q", p)
	}
	// a pasta padrão tem prioridade, salvo com o perfil conhecido
	sid3 := "cccccccc-3333"
	other := profJSONL(t, home, ".claude-silk", sid3, 0)
	def := profJSONL(t, home, ".claude", sid3, time.Hour)
	if p := find("", sid3); p != def {
		t.Fatalf("padrão: %q", p)
	}
	if p := find(filepath.Join(home, ".claude-silk"), sid3); p != other {
		t.Fatalf("perfil conhecido: %q", p)
	}
	if p := find(filepath.Join(home, ".claude-sumiu"), sid3); p != def {
		t.Fatalf("perfil que sumiu: %q", p)
	}
	if p := find("", `..\..\segredo`); p != "" {
		t.Fatalf("id malicioso: %q", p)
	}
}

func TestChatFindsProfileOnWSL(t *testing.T) {
	want := `\\wsl.localhost\Debian\home\*\.claude[+-9]*\projects\*\` + profSID + ".jsonl"
	hit := `\\wsl.localhost\Debian\home\u\.claude-silk\projects\x\` + profSID + ".jsonl"
	d, _ := fakePaths(map[string]string{want: hit}, []string{"Debian"})
	if p, st := chatResolvePath(agentRecord{SessionID: profSID, Pane: 52, Side: "wsl"}, d); st != chatStOK || p != hit {
		t.Fatalf("%q %q", p, st)
	}
	// com o perfil no registro, vai direto nele
	direct := `\\wsl.localhost\Debian\home\u\.claude-silk\projects\*\` + profSID + ".jsonl"
	d, globs := fakePaths(map[string]string{direct: hit}, []string{"Debian"})
	rec := agentRecord{SessionID: profSID, Pane: 52, Side: "wsl", Profile: "/home/u/.claude-silk"}
	if p, st := chatResolvePath(rec, d); st != chatStOK || p != hit || len(*globs) != 1 {
		t.Fatalf("%q %q %v", p, st, *globs)
	}
	// distro parada: nada é aberto
	d, globs = fakePaths(nil, nil)
	if _, st := chatResolvePath(rec, d); st != chatStWSLDown || len(*globs) != 0 {
		t.Fatalf("%q %v", st, *globs)
	}
}

func TestClaudeProfileOf(t *testing.T) {
	for in, want := range map[string]string{
		"/home/u/.claude-silk/projects/-r/x.jsonl":                       "/home/u/.claude-silk",
		"/home/u/.claude/projects/-r/x.jsonl":                            "",
		`C:\Users\u\.claude-silk\projects\C--r\x.jsonl`:                  `C:\Users\u\.claude-silk`,
		`\\wsl.localhost\Debian\home\u\.claude-silk\projects\-r\x.jsonl`: "/home/u/.claude-silk",
		`\\wsl$\wsl\root\.claude2\projects\-r\x.jsonl`:                   "/root/.claude2",
		`\\wsl.localhost\Debian\home\u\.claude\projects\-r\x.jsonl`:      "",
		"/home/u/.claude-silk/outra/-r/x.jsonl":                          "",
		"/home/u/.claude-a';rm x/projects/-r/x.jsonl":                    "",
		"/home/u/.claude-$(id)/projects/-r/x.jsonl":                      "",
		"/home/u/../.claude-x/projects/-r/x.jsonl":                       "",
		"": "", "x.jsonl": "",
	} {
		if got := claudeProfileOf(in); got != want {
			t.Errorf("%q -> %q, queria %q", in, got, want)
		}
	}
}

func TestResumeCommandKeepsProfile(t *testing.T) {
	cmd := "claude --resume " + profSID
	lin, win := "/home/u/.claude-silk", `C:\Users\u\.claude-silk`
	for _, c := range []struct{ kind, prof, want string }{
		{"wsl", lin, "CLAUDE_CONFIG_DIR='" + lin + "' " + cmd},
		{"gitbash", win, "CLAUDE_CONFIG_DIR='C:/Users/u/.claude-silk' " + cmd},
		{"pwsh", win, "$env:CLAUDE_CONFIG_DIR='" + win + "'; " + cmd + "; $env:CLAUDE_CONFIG_DIR=$null"},
		{"cmd", win, `set "CLAUDE_CONFIG_DIR=` + win + `" && ` + cmd + ` & set "CLAUDE_CONFIG_DIR="`},
		{"wsl", "", cmd}, {"wsl", win, cmd}, {"cmd", lin, cmd}, {"", win, cmd},
		{"wsl", "/home/u/.claude-x'; rm", cmd}, {"wsl", "/home/u/.claude", cmd},
	} {
		if got := withClaudeProfile(cmd, c.kind, c.prof); got != c.want {
			t.Errorf("%s %s: %s", c.kind, c.prof, got)
		}
	}
	own := "CLAUDE_CONFIG_DIR=/x claude --resume y"
	if got := withClaudeProfile(own, "wsl", lin); got != own {
		t.Error(got)
	}
}

func TestLinuxProcsProfileAndRecord(t *testing.T) {
	js := folLive(10, folOld, "interactive", folCwd, folClr)
	out := "NOW 1798482000\n10 1 92885 50 1000 claude claude --resume x\n" +
		"AG 10 34 /dev/pts/115 " + folCwd + "\nCF 10 /home/u/.claude-silk\nSS 10 100010 " + js + "\n"
	ns := parseLinuxProcs(out)
	if len(ns) != 1 || ns[0].Live == nil || ns[0].Live.Profile != "/home/u/.claude-silk" {
		t.Fatalf("%+v", ns)
	}
	// a mesma sessão, sem o perfil no registro: só o perfil é completado
	dir := t.TempDir()
	folWrite(t, dir, folRecord(34))
	panes := map[int]followPane{34: {WSL: true, Cwd: folCwd}}
	if ch := followClaudeSessions(dir, folHost, map[string][]apNode{"Debian": ns}, panes); len(ch) != 0 {
		t.Fatalf("%+v", ch)
	}
	want := folRecord(34)
	want.Profile = "/home/u/.claude-silk"
	if r := folRead(dir, 34); r != want {
		t.Fatalf("%+v", r)
	}
	if got := recordedProfile(dir, folOld); got != want.Profile {
		t.Fatalf("%q", got)
	}
	if !strings.Contains(apLinuxScript, "CLAUDE_CONFIG_DIR") {
		t.Fatal("o script não lê o perfil do processo")
	}
}

func TestAgentHookRecordsProfile(t *testing.T) {
	var in struct {
		Transcript string `json:"transcript_path"`
	}
	_ = json.Unmarshal([]byte(`{"transcript_path":"/home/u/.claude-silk/projects/-r/`+profSID+`.jsonl"}`), &in)
	if claudeProfileOf(in.Transcript) != "/home/u/.claude-silk" {
		t.Fatal(in)
	}
}

func TestTitleFromProfile(t *testing.T) {
	home := t.TempDir()
	p := profJSONL(t, home, ".claude-silk", profSID, 0)
	_ = os.WriteFile(p, []byte(`{"type":"custom-title","customTitle":"NEUROTEC"}`+"\n"), 0o644)
	s := &agentTitleState{claudeLoc: map[string]claudeLoc{}, files: map[string]*fileTitleCache{}}
	if got := s.claudeTitle([]string{home}, profSID); got.Title != "NEUROTEC" {
		t.Fatalf("%+v", got)
	}
}

func TestSessionRecordNewestPID(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	w := func(dir, sid string, age time.Duration) {
		f := filepath.Join(dir, "77.json")
		_ = os.WriteFile(f, []byte(`{"pid":77,"sessionId":"`+sid+`"}`), 0o644)
		_ = os.Chtimes(f, time.Now().Add(-age), time.Now().Add(-age))
	}
	w(a, "velha-aaaa", time.Hour)
	w(b, "nova-bbbb", 0)
	if r, ok := ponteSessionRecord([]string{a, b}, 77, ""); !ok || r.SessionID != "nova-bbbb" {
		t.Fatalf("%+v", r)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", b)
	if d := claudeOwnSessionDirs(a); len(d) != 2 || d[0] != filepath.Join(b, "sessions") {
		t.Fatal(d)
	}
}

// Conferência só leitura com os terminais reais: BETHSTUDIO_PROFILE_RECORDS = cópia de
// agent-sessions. Nada do conteúdo é impresso.
func TestProfileRealData(t *testing.T) {
	src := os.Getenv("BETHSTUDIO_PROFILE_RECORDS")
	if src == "" {
		t.Skip("sem dados reais")
	}
	files, _ := filepath.Glob(filepath.Join(src, os.Getenv("BETHSTUDIO_PROFILE_PREFIX")+"*.json"))
	distros := chatRunningDistros()
	same, diff := 0, 0
	for _, f := range files {
		var r agentRecord
		b, _ := os.ReadFile(f)
		if json.Unmarshal(b, &r) != nil || r.Ended != 0 || r.Pane < 0 {
			continue
		}
		home, ds := windowsHomeDir(), []string(nil)
		if r.Side == "wsl" {
			home, ds = "", distros
		}
		before := ""
		for _, g := range sessionHistoryGlobs(home, ds, r.SessionID) {
			if m := globFiles(g); len(m) > 0 {
				before = m[0]
				break
			}
		}
		t0 := time.Now()
		p, st := chatResolvePath(r, defaultChatPathDeps())
		d1 := time.Since(t0)
		if p == before && p != "" {
			same++
			continue
		}
		diff++
		t0 = time.Now()
		_, _ = chatResolvePath(r, defaultChatPathDeps())
		t.Logf("terminal %d %s: antes=%q agora=%q estado=%s tempo=%v depois=%v perfil=%q", r.Pane, r.Side, before, p, st, d1, time.Since(t0), claudeProfileOf(p))
		if p == "" {
			continue
		}
		t0 = time.Now()
		tail := newClaudeTail(p, chatBuildOpts{})
		_, _, err := tail.refresh()
		model := ""
		if tail.usage != nil {
			model = tail.usage.Model
		}
		t.Logf("  abre em %v lido=%dKB itens=%d linhas=%d ignoradas=%d erro=%v modelo=%s", time.Since(t0), tail.readBytes>>10, len(tail.items), tail.lines, tail.skipped, err, model)
	}
	t.Logf("iguais=%d outros=%d", same, diff)
}

// O caminho achado na pasta padrão também fica guardado: no WSL cada procura passa pela rede, pasta por pasta.
func TestFindSessionFileRemembersTheDefaultFolder(t *testing.T) {
	sid := "cccccccc-0000-4000-8000-000000000077"
	f := filepath.Join(t.TempDir(), sid+".jsonl")
	if err := os.WriteFile(f, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	n := 0
	glob := func(string) []string { n++; return []string{f} }
	for i := 0; i < 3; i++ {
		if p := findSessionFile(glob, "", []string{"DistroFalsa"}, "", sid); p != f {
			t.Fatalf("achou %q", p)
		}
	}
	if n != 1 {
		t.Fatalf("procurou %d vezes", n)
	}
	// apagado: procura de novo em vez de devolver o caminho antigo
	_ = os.Remove(f)
	if p := findSessionFile(func(string) []string { return nil }, "", []string{"DistroFalsa"}, "", sid); p != "" {
		t.Fatalf("arquivo apagado: %q", p)
	}
}
