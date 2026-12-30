package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	folHost = "18024@1797735481"
	folOld  = "aaaaaaaa-8612-45d8-b9e4-20892cca64b8"
	folNew  = "bbbbbbbb-3855-4956-8ff3-b544d7c3fbd1"
	folCwd  = "/mnt/d/repo/video"
	folT0   = int64(1798389115) // o Claude abriu
	folRec  = int64(1798392932) // o hook gravou pela última vez
	folClr  = int64(1798481594) // o /clear
)

func folLive(pid int, sid, kind, cwd string, since int64) string {
	s := ""
	if since > 0 {
		s = fmt.Sprintf(`,"sessionSince":%d899`, since)
	}
	return fmt.Sprintf(`{"pid":%d,"sessionId":"%s","cwd":"%s","startedAt":%d408,"procStart":"1000%d","kind":"%s","name":"a \\ b"%s}`,
		pid, sid, cwd, folT0, pid, kind, s)
}

// folProc: um claude como a leitura do WSL o entrega.
func folProc(pid, ppid, pane int, tty, js string) apNode {
	n := apNode{PID: pid, PPID: ppid, Name: "claude", Cmd: "claude", Start: folT0, Cwd: folCwd, TTY: tty}
	if pane >= 0 {
		n.Pane, n.HasPane = pane, true
	}
	n.Live = parseClaudeLive(pid, fmt.Sprintf("1000%d", pid), js)
	return n
}

func folWrite(t *testing.T, dir string, r agentRecord) {
	t.Helper()
	b, _ := json.Marshal(r)
	if err := os.WriteFile(agentRecordFile(dir, r.Host, r.Pane), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func folRead(dir string, pane int) (r agentRecord) {
	b, _ := os.ReadFile(agentRecordFile(dir, folHost, pane))
	_ = json.Unmarshal(b, &r)
	return r
}

func folRecord(pane int) agentRecord {
	return agentRecord{Agent: "claude", SessionID: folOld, Pane: pane, Host: folHost, Cwd: folCwd, Side: "wsl", At: folRec}
}

func TestFollowClaudeSession(t *testing.T) {
	pts := "/dev/pts/115"
	cur := func(pid, pane int, sid string) apNode {
		return folProc(pid, 1, pane, pts, folLive(pid, sid, "interactive", folCwd, folClr))
	}
	panes := map[int]followPane{34: {WSL: true, Cwd: folCwd}, 35: {WSL: true, Cwd: folCwd}}
	cases := []struct {
		name  string
		rec   func(*agentRecord) bool // false = sem registro
		nodes []apNode
		want  string // sessão do terminal 34 depois
	}{
		{"clear sem o hook", nil, []apNode{cur(10, 34, folNew)}, folNew},
		{"dois terminais na mesma pasta", nil, []apNode{cur(10, 34, folOld), cur(11, 35, folNew)}, folOld},
		{"bg não conta nem atrapalha", nil, []apNode{cur(10, 34, folNew),
			folProc(12, 1, 34, "/dev/pts/9", folLive(12, "cccccccc-3855-4956-8ff3-b544d7c3fbd1", "bg", folCwd, folClr))}, folNew},
		{"claude -p digitado no próprio terminal", nil, []apNode{folProc(10, 1, 34, pts,
			strings.Replace(folLive(10, folNew, "interactive", folCwd, folClr), `"kind"`, `"entrypoint":"sdk-cli","kind"`, 1))}, folOld},
		{"interativo com entrypoint", nil, []apNode{folProc(10, 1, 34, pts,
			strings.Replace(folLive(10, folNew, "interactive", folCwd, folClr), `"kind"`, `"entrypoint":"cli","kind"`, 1))}, folNew},
		{"só bg", nil, []apNode{folProc(12, 1, 34, pts, folLive(12, folNew, "bg", folCwd, folClr))}, folOld},
		{"claude aberto por outro claude", nil, []apNode{cur(10, 34, folOld),
			{PID: 20, PPID: 10, Name: "bash"}, folProc(21, 20, 34, pts, folLive(21, folNew, "interactive", folCwd, folClr))}, folOld},
		{"claude -p solto, sem terminal", nil, []apNode{cur(10, 34, folOld),
			folProc(21, 1, 34, "/dev/null", folLive(21, folNew, "interactive", folCwd, folClr))}, folOld},
		{"dois claudes no mesmo terminal (tmux)", nil, []apNode{cur(10, 34, folNew), cur(11, 34, folOld)}, folOld},
		{"segundo claude sem registro legível", nil, []apNode{cur(10, 34, folNew), folProc(11, 1, 34, pts, "")}, folOld},
		{"registro mais novo", func(r *agentRecord) bool { r.At = folClr + 1; return true }, []apNode{cur(10, 34, folNew)}, folOld},
		{"sem sessionSince vale a abertura", nil, []apNode{folProc(10, 1, 34, pts, folLive(10, folNew, "interactive", folCwd, 0))}, folOld},
		{"claude novo no terminal, sem o hook", func(r *agentRecord) bool { r.At = folT0 - 500; return true },
			[]apNode{folProc(10, 1, 34, pts, folLive(10, folNew, "interactive", folCwd, 0))}, folNew},
		{"terminal sem registro", func(*agentRecord) bool { return false }, []apNode{cur(10, 34, folNew)}, folNew},
		{"SessionEnd gravado, SessionStart não", func(r *agentRecord) bool { r.Ended = folClr; return true }, []apNode{cur(10, 34, folNew)}, folNew},
		{"outra pasta (terminal de outro host)", nil, []apNode{folProc(10, 1, 34, pts, folLive(10, folNew, "interactive", "/outra", folClr))}, folOld},
		{"pid reciclado", nil, []apNode{func() apNode {
			n := cur(10, 34, folNew)
			n.Live = parseClaudeLive(10, "777", folLive(10, folNew, "interactive", folCwd, folClr))
			return n
		}()}, folOld},
		{"claude de antes deste host", nil, []apNode{func() apNode { n := cur(10, 34, folNew); n.Start = 1797000000; return n }()}, folOld},
		{"sem WEZTERM_PANE", nil, []apNode{cur(10, -1, folNew)}, folOld},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			r := folRecord(34)
			has := c.rec == nil || c.rec(&r)
			if has {
				folWrite(t, dir, r)
			}
			before := folRead(dir, 34)
			ch := followClaudeSessions(dir, folHost, map[string][]apNode{"Debian": c.nodes}, panes)
			got := folRead(dir, 34)
			if got.SessionID != c.want {
				t.Fatalf("terminal 34 ficou em %q, esperado %q (%v)", got.SessionID, c.want, ch)
			}
			if c.want == folOld && got != before {
				t.Fatalf("mexeu no registro: %+v -> %+v", before, got)
			}
			if c.want == folNew {
				if got.Ended != 0 || got.Pane != 34 || got.Host != folHost || got.Side != "wsl" || got.Cwd != folCwd || got.Agent != "claude" {
					t.Fatalf("registro %+v", got)
				}
				if again := followClaudeSessions(dir, folHost, map[string][]apNode{"Debian": c.nodes}, panes); len(again) != 0 {
					t.Fatalf("gravou de novo sem mudança: %v", again)
				}
			}
		})
	}
}

// O /resume troca a sessão no mesmo processo, para uma conversa antiga; e o
// terminal que não está na lista do Studio não ganha registro.
func TestFollowClaudeResumeAndUnknownPane(t *testing.T) {
	dir := t.TempDir()
	folWrite(t, dir, folRecord(34))
	n := folProc(10, 1, 34, "/dev/pts/1", folLive(10, folNew, "interactive", folCwd, folClr))
	if ch := followClaudeSessions(dir, folHost, map[string][]apNode{"D": {n}}, map[int]followPane{1: {WSL: true}}); len(ch) != 0 {
		t.Fatalf("terminal fora da lista: %v", ch)
	}
	panes := map[int]followPane{34: {WSL: true}}
	followClaudeSessions(dir, folHost, map[string][]apNode{"D": {n}}, panes)
	back := folProc(10, 1, 34, "/dev/pts/1", folLive(10, folOld, "interactive", folCwd, folClr+60))
	followClaudeSessions(dir, folHost, map[string][]apNode{"D": {back}}, panes)
	if r := folRead(dir, 34); r.SessionID != folOld || r.At != folClr+60 {
		t.Fatalf("/resume não acompanhado: %+v", r)
	}
	// o chat e a retomada leem o registro corrigido na hora, sem esperar o cache
	if recs := agentRecordsFor(dir, folHost); len(recs) != 1 || recs[0].SessionID != folOld {
		t.Fatalf("leitura %+v", recs)
	}
}

func TestParseLinuxProcsClaudeLive(t *testing.T) {
	js := folLive(10, folNew, "interactive", folCwd, folClr)
	out := "NOW 1798482000\n" +
		"10 1 92885 50 1000 claude claude --resume x\n" +
		"AG 10 34 /dev/pts/115 " + folCwd + "\n" +
		"SS 10 100010 " + js + "\nINTEROP 0\n"
	ns := parseLinuxProcs(out)
	if len(ns) != 1 || ns[0].Live == nil || ns[0].Live.SessionID != folNew || !ns[0].HasPane {
		t.Fatalf("%+v", ns)
	}
	if ns[0].Session != "" {
		t.Fatal("Session é só do Windows")
	}
}

func TestInteropWatch(t *testing.T) {
	var w interopWatch
	agents := []apNode{{Name: "claude", HasPane: true, Pane: 3}}
	down, up, unknown := "NOW 1\nINTEROP 0\n", "NOW 1\nINTEROP 1\n", "NOW 1\n"
	steps := []struct {
		out   string
		nodes []apNode
		want  bool
	}{
		{up, agents, false}, {down, agents, false}, {down, agents, true}, {down, agents, false},
		{unknown, agents, false}, {down, agents, false}, // sem resposta não rearma
		{up, agents, false}, {down, agents, false}, {down, nil, false}, {down, agents, true},
	}
	for i, s := range steps {
		if _, text, got := w.note("Debian", s.out, s.nodes); got != s.want || (got && !strings.Contains(text, "Debian")) {
			t.Fatalf("passo %d: %v %q", i, got, text)
		}
	}
	title, text, _ := interopNotice("Debian")
	if len([]rune(title)) > 63 || len([]rune(text)) > 255 {
		t.Fatalf("não cabe no aviso do Windows: %d/%d", len([]rune(title)), len([]rune(text)))
	}
}

// Conferência com dados reais, só leitura: BETHSTUDIO_FOLLOW_PROCS (saída de
// apLinuxScript), _RECORDS (cópia de agent-sessions), _HOST e _PANES (lista).
func TestFollowRealData(t *testing.T) {
	procs := os.Getenv("BETHSTUDIO_FOLLOW_PROCS")
	if procs == "" {
		t.Skip("sem dados reais")
	}
	raw, err := os.ReadFile(procs)
	if err != nil {
		t.Fatal(err)
	}
	host, dir := os.Getenv("BETHSTUDIO_FOLLOW_HOST"), t.TempDir()
	files, _ := filepath.Glob(filepath.Join(os.Getenv("BETHSTUDIO_FOLLOW_RECORDS"), "*.json"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		_ = os.WriteFile(filepath.Join(dir, filepath.Base(f)), b, 0o644)
	}
	nodes := parseLinuxProcs(string(raw))
	panes, live := map[int]followPane{}, 0
	for _, n := range nodes {
		if n.HasPane {
			panes[n.Pane] = followPane{WSL: true}
		}
		if n.Live != nil {
			live++
		}
	}
	t0 := time.Now()
	for _, c := range followClaudeSessions(dir, host, map[string][]apNode{"Debian": nodes}, panes) {
		t.Logf("MUDOU terminal %d: %s -> %s", c.Pane, c.From, c.To)
	}
	t.Logf("registros=%d claudes com sessão=%d terminais=%d em %s", len(files), live, len(panes), time.Since(t0))
}
