package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	cxOld = "01900000-0000-7000-8000-000000000001"
	cxNew = "01900000-0000-7000-8000-000000000002"
	cxSub = "01900000-0000-7000-8000-000000000003"
)

func lockOf(home, id string, at int64) codexHeld {
	return codexHeld{Path: filepath.Join(home, "thread-writer-locks", id+".lock"), MTime: at}
}

func writeRollout(t *testing.T, home, id string, src any, lines ...string) string {
	t.Helper()
	day, ok := codexIDDay(id)
	if !ok {
		t.Fatal("id sem dia")
	}
	dir := filepath.Join(home, "sessions", day.Format("2006"), day.Format("01"), day.Format("02"))
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "rollout-x-"+id+".jsonl")
	writeLines(t, p, append([]string{cxRec("session_meta", cxm{"id": id, "source": src})}, lines...)...)
	return p
}

func TestCodexCurrentThread(t *testing.T) {
	home := t.TempDir()
	old := writeRollout(t, home, cxOld, "cli")
	writeRollout(t, home, cxSub, cxm{"subagent": "review"})
	cur := func(h ...codexHeld) chatFound {
		return codexCurrent(chatLiveAgent{Agent: "codex", Side: "windows", Held: h}, globFiles, codexRolloutHead)
	}
	if f := cur(lockOf(home, cxOld, 1)); f.state != chatStOK || f.session != cxOld || f.path != old {
		t.Fatalf("%+v", f)
	}
	// /new: a trava mais nova ainda sem arquivo é a conversa nova, nunca a antiga
	if f := cur(lockOf(home, cxOld, 1), lockOf(home, cxNew, 2)); f.state != chatStNoFile || f.session != cxNew {
		t.Fatalf("%+v", f)
	}
	// subagente aberto depois não toma o lugar
	if f := cur(lockOf(home, cxOld, 1), lockOf(home, cxSub, 3)); f.session != cxOld {
		t.Fatalf("%+v", f)
	}
	// /resume da antiga: a trava dela fica mais nova
	if f := cur(lockOf(home, cxOld, 5), lockOf(home, cxNew, 2)); f.session != cxOld {
		t.Fatalf("%+v", f)
	}
	writeRollout(t, home, cxNew, "cli")
	if f := cur(lockOf(home, cxOld, 5), lockOf(home, cxNew, 5)); f.state != chatStAmbiguous {
		t.Fatalf("mesma hora: %+v", f)
	}
	if f := cur(); f.state != chatStAmbiguous || f.session != "" {
		t.Fatalf("sem prova: %+v", f)
	}
	// versão sem travas: só com uma conversa aberta
	r := codexHeld{Path: old}
	if f := cur(r); f.session != cxOld {
		t.Fatalf("%+v", f)
	}
	r2 := codexHeld{Path: codexFindRollout(globFiles, home, cxNew)}
	if f := cur(r, r2); f.state != chatStAmbiguous {
		t.Fatalf("%+v", f)
	}
}

func TestChatLiveAgentsRefusals(t *testing.T) {
	n := func(pid, ppid, pane int, name, cmd string) apNode {
		return apNode{PID: pid, PPID: ppid, Name: name, Cmd: cmd, Start: int64(100 + pid), Pane: pane, HasPane: pane >= 0, TTY: "/dev/pts/1"}
	}
	held := []codexHeld{{Path: "x"}}
	child := n(3, 2, 1, "codex", "/x/codex")
	child.Held = held
	bg := n(21, 1, 6, "opencode", "opencode")
	bg.TTY = "/dev/null"
	nodes := []apNode{
		n(2, 1, 1, "node", "node /x/bin/codex.js"), child, // casca do npm e o programa
		n(4, 1, 2, "codex", "codex"), n(5, 1, 2, "codex", "codex"), // dois no mesmo terminal
		n(6, 1, 3, "claude", "claude"), n(7, 6, 3, "codex", "codex"), // o do terminal é o Claude
		n(8, 1, -1, "codex", "codex"), // sem terminal
		n(9, 1, 4, "codex", "codex exec fazer"),
		n(10, 1, 5, "opencode", "opencode /pasta --session "+ocA), n(11, 10, 5, "codex", "codex"),
		n(20, 1, 6, "opencode", "opencode"), bg,
	}
	got, any := chatLiveAgents(nodes, "wsl", "D")
	if len(got) != 3 || got[1].Agent != "codex" || len(got[1].Held) != 1 || got[5].Arg != ocA || got[5].Agent != "opencode" || got[6].PID != 20 {
		t.Fatalf("%+v", got)
	}
	if !any[2] || !any[3] || !any[4] {
		t.Fatalf("%+v", any)
	}
}

func TestParseLinuxProcsCodexFiles(t *testing.T) {
	ns := parseLinuxProcs("NOW 1000\n 5 1 10 0 100 codex codex\nAG 5 7 /dev/pts/3 /x\nCX 5 1700000000.5 /h/.codex/thread-writer-locks/" + cxOld + ".lock\nOX 5\n")
	if len(ns) != 1 || len(ns[0].Held) != 1 || ns[0].Held[0].MTime != 1700000000500000000 || !ns[0].OtherData || ns[0].Pane != 7 {
		t.Fatalf("%+v", ns)
	}
}

type liveHarness struct {
	*chatHarness
	titles map[int]string
	asked  int
	find   ocResp
	fail   error
	db     string
}

func newLiveHarness(t *testing.T) *liveHarness {
	h := &liveHarness{chatHarness: newChatHarness(t), titles: map[int]string{}}
	h.c.live = newChatLive(chatLiveDeps{
		now: func() time.Time { return h.now }, titles: func() map[int]string { return h.titles }, glob: globFiles,
		ask: func(side, distro string) ocAsk {
			return func(r ocReq) (ocResp, error) {
				if r.Op == "find" {
					h.asked++
					return h.find, h.fail
				}
				return ocQuery(h.db, r), nil
			}
		},
	})
	return h
}

func (h *liveHarness) codex(held ...codexHeld) {
	h.c.live.feed([]apNode{{PID: 50, PPID: 1, Name: "codex", Cmd: "codex", Start: h.now.Unix() - 60, Pane: 3, HasPane: true, Held: held}}, nil, nil)
}

func TestChatCodexPollNewThreadAndViews(t *testing.T) {
	h := newLiveHarness(t)
	home := t.TempDir()
	now := h.now.UTC().Format(time.RFC3339)
	line := func(s string) string { return strings.Replace(s, "2030-01-02T03:04:05.000Z", now, 1) }
	writeRollout(t, home, cxOld, "cli", line(cxEvent("task_started", nil)), line(cxMsg("user", "um")), line(cxMsg("assistant", "resposta")))
	// um registro velho do Claude neste terminal não aparece no lugar do Codex
	h.session(t, 3, "11111111-2222-3333-4444-555555555555", `{}`)
	h.recs[0].At = h.now.Unix() - 1000
	h.codex(lockOf(home, cxOld, 1))
	p := h.c.Poll(chatPollReq{Pane: 3})
	if p.State != chatStOK || p.Agent != "codex" || p.Session != cxOld || len(p.Items) != 2 || p.Phase != "busy" {
		t.Fatalf("%+v", p)
	}
	if q := h.c.Poll(chatPollReq{Pane: 3, Session: p.Session, Epoch: p.Epoch, Since: p.Rev}); q.Reset || len(q.Items) != 0 {
		t.Fatalf("nada mudou, mas veio %+v", q)
	}
	if l := h.c.Last(3); l.Text != "resposta" {
		t.Fatalf("%+v", l)
	}
	if err := h.c.SetView(3, "chat"); err != nil {
		t.Fatal(err)
	}
	// /new no mesmo terminal: sai a conversa antiga, fica a escolha da visão
	h.codex(lockOf(home, cxOld, 1), lockOf(home, cxNew, 2))
	if p := h.c.Poll(chatPollReq{Pane: 3}); p.State != chatStNoFile || p.Session != cxNew || len(p.Items) != 0 {
		t.Fatalf("%+v", p)
	}
	if s := h.c.State().Panes["3"]; s.View != "chat" || s.Agent != "codex" || s.Session != cxNew {
		t.Fatalf("%+v", s)
	}
	h.now = h.now.Add(5 * time.Second)
	writeRollout(t, home, cxNew, "cli", line(cxMsg("user", "novo")))
	if p := h.c.Poll(chatPollReq{Pane: 3}); p.State != chatStOK || len(p.Items) != 1 || p.Items[0].Text != "novo" {
		t.Fatalf("%+v", p)
	}
	// o Codex saiu e um Claude entrou: o registro novo dele vale na hora
	h.recs[0].At = h.now.Unix() + 1
	if _, ok := h.c.live.record(3, h.recs[0], true, false); ok {
		t.Fatal("o Codex que saiu tapou o Claude novo")
	}
	h.c.live.feed([]apNode{}, nil, nil)
	if s := h.c.State().Panes["3"]; s.Agent != "" {
		t.Fatalf("%+v", s)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "resposta") || strings.Contains(l, "novo") {
			t.Fatalf("conteúdo no log: %s", l)
		}
	}
}

func TestChatCodexTurnFromBeforeProcessIsNotBusy(t *testing.T) {
	h := newLiveHarness(t)
	home := t.TempDir()
	old := h.now.Add(-time.Hour).UTC().Format(time.RFC3339)
	writeRollout(t, home, cxOld, "cli", strings.Replace(cxMsg("user", "caiu no meio"), "2030-01-02T03:04:05.000Z", old, 1))
	h.codex(lockOf(home, cxOld, 1))
	if p := h.c.Poll(chatPollReq{Pane: 3}); p.Phase != "ready" {
		t.Fatalf("fase %q", p.Phase)
	}
}

func TestChatOpenCodeByTitle(t *testing.T) {
	h := newLiveHarness(t)
	path, db := ocFixture(t, true)
	h.db = path
	ocExec(t, db, "insert into session_v2 values('"+ocA+"',null,'/x','Soma',1,10,1,5,null)",
		`insert into session_message values('m1','`+ocA+`','user',1,1,1,'{"text":"oi"}')`)
	h.titles[4] = "OC | Soma"
	h.find = ocResp{Found: ocA}
	feed := func() {
		h.c.live.feed(nil, map[string][]apNode{"D": {{PID: 9, PPID: 1, Name: "opencode", Cmd: "opencode", Start: h.now.Unix() - 9, Pane: 4, HasPane: true, TTY: "/dev/pts/2", Cwd: "/x"}}}, []string{"D"})
	}
	feed()
	for i := 0; i < 5; i++ {
		if p := h.c.Poll(chatPollReq{Pane: 4}); p.State != chatStOK || p.Session != ocA || len(p.Items) != 1 || p.Agent != "opencode" {
			t.Fatalf("%+v", p)
		}
	}
	if h.asked != 1 {
		t.Fatalf("procurou a sessão %d vezes", h.asked)
	}
	for _, c := range []struct {
		title string
		find  ocResp
		err   error
		want  string
	}{
		{"OC | Outra", ocResp{Many: true}, nil, chatStAmbiguous},
		{"OC | Sumiu", ocResp{}, nil, chatStAmbiguous},
		{"OpenCode", ocResp{}, nil, chatStNoFile},
		{"vim", ocResp{Found: ocA}, nil, chatStAmbiguous},
		{"OC | Falha", ocResp{}, errors.New("x"), chatStError},
	} {
		h.titles[4], h.find, h.fail = c.title, c.find, c.err
		if p := h.c.Poll(chatPollReq{Pane: 4}); p.State != c.want || len(p.Items) != 0 || p.Session != "" {
			t.Fatalf("%s: %+v", c.title, p)
		}
	}
	if s := h.c.State().Panes["4"]; s.View != "terminal" || s.Agent != "opencode" {
		t.Fatalf("sem conversa, o padrão não pode tapar o terminal: %+v", s)
	}
	// a distro parou: some na hora, sem ler nada dela
	h.c.live.feed(nil, nil, nil)
	if _, ok := h.c.State().Panes["4"]; ok {
		t.Fatal("terminal de distro parada continua no chat")
	}
}

func TestChatLiveBothSidesRefuse(t *testing.T) {
	h := newLiveHarness(t)
	h.c.live.feed([]apNode{{PID: 1, Name: "claude", Pane: 4, HasPane: true}},
		map[string][]apNode{"D": {{PID: 9, Name: "codex", Cmd: "codex", Pane: 4, HasPane: true, TTY: "/dev/pts/2"}}}, []string{"D"})
	if _, _, ok := h.c.live.agent(4); ok {
		t.Fatal("o Codex chamado por um Claude do outro lado virou o do terminal")
	}
	h.now = h.now.Add(chatLiveTTL + time.Second)
	if len(h.c.live.panes()) != 0 {
		t.Fatal("prova vencida ainda vale")
	}
}
