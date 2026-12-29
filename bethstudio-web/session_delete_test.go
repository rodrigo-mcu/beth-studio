package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const delSID = "bbbbbbbb-aaaa-bbbb-cccc-00000000000b"

// delFixture: uma conversa antiga com pasta própria, no terminal 4.
func delFixture(t *testing.T) (*fixture, sessSearchDeps, string) {
	t.Helper()
	f := &fixture{dir: t.TempDir()}
	f.writeSession(t, ".claude", "proj-a", delSID, convUser+"\n")
	proj := filepath.Join(f.dir, ".claude", "projects", "proj-a")
	writeFile(t, filepath.Join(proj, delSID, "tool-results", "a.txt"), "resultado")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(proj, delSID+".jsonl"), old, old); err != nil {
		t.Fatal(err)
	}
	f.records = []agentRecord{{SessionID: delSID, Pane: 4, Side: "windows", Cwd: "C:/work/x", At: 1}}
	d := f.deps()
	d.claudes = func() ([]sessClaude, error) { return nil, nil }
	return f, d, proj
}

func fileThere(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestSessaoApagarEDesfazer(t *testing.T) {
	_, d, proj := delFixture(t)
	var tr sessTrash
	undo, err := tr.apagar(d, delSID, 4)
	if err != nil {
		t.Fatal(err)
	}
	if fileThere(filepath.Join(proj, delSID+".jsonl")) || fileThere(filepath.Join(proj, delSID)) {
		t.Fatal("a conversa continua na pasta do projeto")
	}
	if !fileThere(filepath.Join(proj, "memory", "MEMORY.md")) {
		t.Fatal("a memória do projeto não podia sair")
	}
	got, _ := filepath.Glob(filepath.Join(proj, "..", "..", sessTrashName, delSID+"_*", delSID+".jsonl"))
	if len(got) != 1 {
		t.Fatalf("na lixeira: %v", got)
	}
	if err := tr.desfazer(d, undo); err != nil {
		t.Fatal(err)
	}
	if !fileThere(filepath.Join(proj, delSID+".jsonl")) || !fileThere(filepath.Join(proj, delSID, "tool-results", "a.txt")) {
		t.Fatal("desfazer não devolveu tudo")
	}
	if tr.desfazer(d, undo) == nil {
		t.Fatal("desfazer duas vezes devia dar erro")
	}
}

func TestSessaoApagarRecusa(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*sessSearchDeps, string)
		sid    string
		pane   int
		want   string
	}{
		"ativa":                       {func(d *sessSearchDeps, _ string) { d.claudes = delLive(sessClaude{session: delSID}) }, delSID, 4, "ativa"},
		"ativa pela linha de comando": {func(d *sessSearchDeps, _ string) { d.claudes = delLive(sessClaude{cmd: "claude --resume " + delSID}) }, delSID, 4, "ativa"},
		"claude desconhecido no terminal": {func(d *sessSearchDeps, _ string) {
			d.claudes = delLive(sessClaude{pane: 4, hasPane: true})
		}, delSID, 4, "ativa"},
		"claude desconhecido na pasta": {func(d *sessSearchDeps, _ string) { d.claudes = delLive(sessClaude{cwd: `c:\work\X\`}) }, delSID, 4, "ativa"},
		"hibernada":                    {func(d *sessSearchDeps, _ string) { d.hibernated = func(int, string) bool { return true } }, delSID, 4, "hibernada"},
		"sem leitura dos processos": {func(d *sessSearchDeps, _ string) {
			d.claudes = func() ([]sessClaude, error) { return nil, errors.New("WSL mudo") }
		}, delSID, 4, "confirmar"},
		"plataforma sem leitura": {func(d *sessSearchDeps, _ string) { d.claudes = nil }, delSID, 4, "Windows"},
		"gravada agora": {func(_ *sessSearchDeps, jsonl string) {
			now := time.Now()
			_ = os.Chtimes(jsonl, now, now)
		}, delSID, 4, "menos de um minuto"},
		"outro terminal": {nil, delSID, 5, "busque de novo"},
		"id inventado":   {nil, `..\..\x`, 4, "busque de novo"},
	} {
		t.Run(name, func(t *testing.T) {
			_, d, proj := delFixture(t)
			jsonl := filepath.Join(proj, delSID+".jsonl")
			if c.change != nil {
				c.change(&d, jsonl)
			}
			var tr sessTrash
			_, err := tr.apagar(d, c.sid, c.pane)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("erro = %v, esperava %q", err, c.want)
			}
			if !fileThere(jsonl) || !fileThere(filepath.Join(proj, delSID)) {
				t.Fatal("recusou, mas mexeu na conversa")
			}
		})
	}
}

func delLive(c ...sessClaude) func() ([]sessClaude, error) {
	return func() ([]sessClaude, error) { return c, nil }
}

// Outro Claude, com sessão conhecida, na mesma pasta ou terminal não prende esta.
func TestSessaoEstadoOutroClaude(t *testing.T) {
	rec := agentRecord{SessionID: delSID, Pane: 4, Cwd: "/k/x"}
	other := []sessClaude{{session: "cccccccc-aaaa-bbbb-cccc-00000000000c", pane: 4, hasPane: true, cwd: "/k/x"}}
	if s := sessState(sessSearchDeps{}, other, rec, true); s != sessStIdle {
		t.Fatalf("estado %q", s)
	}
}

func TestBuscaMostraEstadoEEncerradas(t *testing.T) {
	f, d, _ := delFixture(t)
	ended := "dddddddd-aaaa-bbbb-cccc-00000000000d"
	f.writeSession(t, ".claude", "proj-b", ended, convUser+"\n")
	f.records = append(f.records, agentRecord{SessionID: ended, Pane: 9, Side: "windows", Cwd: "C:/b", At: 1, Ended: 2})
	d.claudes = delLive(sessClaude{session: delSID})
	req := sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Conversa: true}}
	res, err := searchSessions(d, req)
	if err != nil || len(res.Groups) != 1 || res.Groups[0].State != sessStActive || res.Groups[0].CanDelete || !res.Groups[0].Open {
		t.Fatalf("só as abertas: %+v %v", res, err)
	}
	req.Closed = true
	res, _ = searchSessions(d, req)
	if len(res.Groups) != 2 || res.Panes != 1 || res.Closed != 1 {
		t.Fatalf("com as encerradas: %+v", res)
	}
	for _, g := range res.Groups {
		if g.Session == ended && (g.State != sessStClosed || !g.CanDelete || g.Open) {
			t.Fatalf("encerrada: %+v", g)
		}
	}
	// sem a leitura dos processos não há estado nem botão de apagar
	d.claudes = func() ([]sessClaude, error) { return nil, errors.New("x") }
	res, _ = searchSessions(d, req)
	for _, g := range res.Groups {
		if g.State != "" || g.CanDelete {
			t.Fatalf("sem leitura: %+v", g)
		}
	}
}

func TestLixeiraSoLimpaOQueEDela(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_900_000_000, 0)
	velha, nova := delSID+"_1800000000", delSID+"_1899990000"
	writeFile(t, filepath.Join(dir, velha, sessTrashInfo), "{}")
	writeFile(t, filepath.Join(dir, nova, sessTrashInfo), "{}")
	writeFile(t, filepath.Join(dir, "minhas-coisas", sessTrashInfo), "{}")
	writeFile(t, filepath.Join(dir, "eeeeeeee_1800000000", "sem-origem.txt"), "x")
	sessPurgeTrash(dir, now)
	if fileThere(filepath.Join(dir, velha)) {
		t.Fatal("a de mais de 30 dias devia sair")
	}
	for _, n := range []string{nova, "minhas-coisas", "eeeeeeee_1800000000"} {
		if !fileThere(filepath.Join(dir, n)) {
			t.Fatalf("%s não podia sair", n)
		}
	}
}
