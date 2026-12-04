package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const (
	bgSessA = "a988f9dd-40f9-4e59-9115-8f4bcd920aa5" // tarefa em segundo plano
	bgSessB = "b1b1b1b1-40f9-4e59-9115-8f4bcd920aa5"
	bgOwn   = "f20cd81a-3526-44ee-b011-d56229ee1bfd" // sessão própria do cliente do terminal
)

type bgFixture struct {
	dir string
}

func newBgFixture(t *testing.T) *bgFixture {
	f := &bgFixture{dir: t.TempDir()}
	os.MkdirAll(filepath.Join(f.dir, "daemon", "attach-journal"), 0o755)
	return f
}

func (f *bgFixture) journal(t *testing.T, name string, pid int, start int64, startedAt int64, loaded, inj, rend int, asString bool) {
	t.Helper()
	var ps any = start
	if asString {
		ps = fmt.Sprint(start)
	}
	b, _ := json.Marshal(map[string]any{"gestureId": name, "pid": pid, "procStart": ps, "startedAtEpochMs": startedAt,
		"msgsLoaded": loaded, "msgsInJsonl": inj, "msgsRenderedAtFirstPaint": rend, "via": "cold"})
	os.WriteFile(filepath.Join(f.dir, "daemon", "attach-journal", name+".json"), b, 0o644)
}

type bgWorker struct {
	sid               string
	loaded, inj, rend int
}

func (f *bgFixture) roster(t *testing.T, ws ...bgWorker) {
	t.Helper()
	workers := map[string]any{}
	for _, w := range ws {
		workers[w.sid[:8]] = map[string]any{"sessionId": w.sid, "pid": 1, "ptyAuth": "segredo-falso",
			"firedInteractiveMarks": []any{
				map[string]any{"kind": "content_paint", "msgsLoaded": w.loaded, "msgsInJsonl": w.inj, "msgsRenderedAtFirstPaint": w.rend},
				map[string]any{"kind": "prompt_idle"},
			}}
	}
	b, _ := json.Marshal(map[string]any{"proto": 1, "workers": workers})
	os.WriteFile(filepath.Join(f.dir, "daemon", "roster.json"), b, 0o644)
}

func (f *bgFixture) deps(clients ...bgClient) bgDeps {
	return bgDeps{
		clients: func(pane int) []bgClient {
			if pane == 5 {
				return clients
			}
			return nil
		},
		claudeDir: func() string { return f.dir },
	}
}

func TestBgAttachedSessionLinksClientToTheJob(t *testing.T) {
	f := newBgFixture(t)
	f.journal(t, "g1", 12044, 134408685649990530, 100, 455, 455, 454, true)
	f.roster(t, bgWorker{bgSessA, 455, 455, 454}, bgWorker{bgSessB, 10, 10, 9})
	for _, c := range []struct {
		name string
		pane int
		cl   bgClient
		want string
	}{
		{"cliente do terminal", 5, bgClient{12044, 134408685649990530}, bgSessA},
		{"outro terminal", 6, bgClient{12044, 134408685649990530}, ""},
		{"pid reciclado (hora de criação diferente)", 5, bgClient{12044, 134408685649990999}, ""},
		{"outro pid", 5, bgClient{999, 134408685649990530}, ""},
	} {
		got, ok := bgAttachedSession(c.pane, f.deps(c.cl))
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v", c.name, got, ok)
		}
	}
	// procStart como número no diário também vale
	f.journal(t, "g1", 12044, 134408685649990530, 100, 455, 455, 454, false)
	if got, _ := bgAttachedSession(5, f.deps(bgClient{12044, 134408685649990530})); got != bgSessA {
		t.Fatalf("procStart numérico: %q", got)
	}
}

func TestBgAttachedSessionNeverGuesses(t *testing.T) {
	f := newBgFixture(t)
	c := bgClient{12044, 77}
	// contagens que nenhuma tarefa viva tem
	f.journal(t, "g1", 12044, 77, 100, 455, 455, 454, true)
	f.roster(t, bgWorker{bgSessA, 1, 1, 1})
	if got, ok := bgAttachedSession(5, f.deps(c)); ok {
		t.Fatalf("sem tarefa casando: %q", got)
	}
	// duas tarefas com as mesmas contagens: ambíguo
	f.roster(t, bgWorker{bgSessA, 455, 455, 454}, bgWorker{bgSessB, 455, 455, 454})
	if got, ok := bgAttachedSession(5, f.deps(c)); ok {
		t.Fatalf("ambíguo: %q", got)
	}
	// sem roster / sem diário / sem cliente
	os.Remove(filepath.Join(f.dir, "daemon", "roster.json"))
	if _, ok := bgAttachedSession(5, f.deps(c)); ok {
		t.Fatal("sem roster")
	}
	if _, ok := bgAttachedSession(5, f.deps()); ok {
		t.Fatal("sem cliente")
	}
	if _, ok := bgAttachedSession(5, bgDeps{}); ok {
		t.Fatal("desligado")
	}
	// id malicioso no roster nunca vira sessão
	f.roster(t, bgWorker{"../../etc/passwd", 455, 455, 454})
	if _, ok := bgAttachedSession(5, f.deps(c)); ok {
		t.Fatal("id inválido")
	}
}

func TestBgAttachedSessionUsesNewestAttachOfTheClient(t *testing.T) {
	f := newBgFixture(t)
	f.journal(t, "g1", 12044, 77, 100, 10, 10, 9, true)     // primeira anexação (tarefa B)
	f.journal(t, "g2", 12044, 77, 200, 455, 455, 454, true) // a mais recente (tarefa A)
	f.roster(t, bgWorker{bgSessA, 455, 455, 454}, bgWorker{bgSessB, 10, 10, 9})
	if got, _ := bgAttachedSession(5, f.deps(bgClient{12044, 77})); got != bgSessA {
		t.Fatalf("%q", got)
	}
}

// ---- no chat -----------------------------------------------------------------------------

func TestChatShowsTheBackgroundSessionWhenTheTerminalRecordHasNoConversation(t *testing.T) {
	h := newChatHarness(t)
	f := newBgFixture(t)
	f.journal(t, "g1", 12044, 77, 100, 3, 3, 3, true)
	f.roster(t, bgWorker{bgSessA, 3, 3, 3})
	h.c.deps.bg = f.deps(bgClient{12044, 77})
	// o hook gravou: terminal 5 -> sessão própria do cliente (sem arquivo); tarefa em segundo plano com pane -1
	h.recs = []agentRecord{
		{SessionID: bgOwn, Pane: 5, At: 200, Agent: "claude", Side: "windows", Host: "h", Cwd: `C:\proj`},
		{SessionID: bgSessA, Pane: -1, At: 100, Agent: "claude", Side: "windows", Host: "h", Cwd: `C:\proj`},
	}
	proj := filepath.Join(h.dir, ".claude", "projects", "p")
	os.MkdirAll(proj, 0o755)
	writeLines(t, filepath.Join(proj, bgSessA+".jsonl"), userStr("u1", "", "conversa da tarefa"))

	r := h.c.Poll(chatPollReq{Pane: 5})
	if r.State != chatStOK || r.Session != bgSessA || len(r.Items) != 1 || r.Items[0].Text != "conversa da tarefa" {
		t.Fatalf("%+v", r)
	}
	if st := h.c.State(); st.Panes["5"].Session != bgSessA {
		t.Fatalf("estado deveria apontar a tarefa: %+v", st.Panes)
	}
	// a visão escolhida fica guardada pela sessão que está na tela
	if err := h.c.SetView(5, "chat"); err != nil {
		t.Fatal(err)
	}
	if st := h.c.State(); st.Panes["5"].View != "chat" {
		t.Fatalf("%+v", st.Panes)
	}
}

func TestChatKeepsTheTerminalRecordWhenItHasAConversation(t *testing.T) {
	h := newChatHarness(t)
	f := newBgFixture(t)
	f.journal(t, "g1", 12044, 77, 100, 3, 3, 3, true)
	f.roster(t, bgWorker{bgSessA, 3, 3, 3})
	h.c.deps.bg = f.deps(bgClient{12044, 77})
	h.session(t, 5, bgOwn, userStr("u1", "", "minha conversa"))
	r := h.c.Poll(chatPollReq{Pane: 5})
	if r.State != chatStOK || r.Session != bgOwn {
		t.Fatalf("%+v", r)
	}
}

func TestChatWithoutLinkDoesNotGuessAndExplains(t *testing.T) {
	h := newChatHarness(t)
	// terminal 5: registro sem conversa; há outra sessão aberta, sem terminal, na mesma pasta, mas nada confirma
	h.recs = []agentRecord{
		{SessionID: bgOwn, Pane: 5, At: 100, Agent: "claude", Side: "windows", Host: "h", Cwd: `C:\proj`},
		{SessionID: bgSessA, Pane: -1, At: 200, Agent: "claude", Side: "windows", Host: "h", Cwd: `c:/proj/`},
	}
	proj := filepath.Join(h.dir, ".claude", "projects", "p")
	os.MkdirAll(proj, 0o755)
	writeLines(t, filepath.Join(proj, bgSessA+".jsonl"), userStr("u1", "", "x"))
	r := h.c.Poll(chatPollReq{Pane: 5})
	if r.State != chatStSwapped || r.Session != bgOwn || len(r.Items) != 0 {
		t.Fatalf("%+v", r)
	}
	// sem registro nenhum no terminal, mas com sessão aberta sem terminal: "sem_terminal"
	if r := h.c.Poll(chatPollReq{Pane: 9}); r.State != chatStNoTerminal {
		t.Fatalf("%q", r.State)
	}
	// sem nada
	h.recs = nil
	if r := h.c.Poll(chatPollReq{Pane: 9}); r.State != chatStNoSession {
		t.Fatalf("%q", r.State)
	}
	// registro sem conversa e nenhuma outra sessão: continua "sem_arquivo"
	h.recs = []agentRecord{{SessionID: bgOwn, Pane: 5, At: 100, Agent: "claude", Side: "windows", Host: "h", Cwd: `C:\proj`}}
	h.now = h.now.Add(chatRetryEvery + 1)
	if r := h.c.Poll(chatPollReq{Pane: 5}); r.State != chatStNoFile {
		t.Fatalf("%q", r.State)
	}
}
