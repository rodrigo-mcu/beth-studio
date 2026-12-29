package main

import (
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	ocA = "ses_aaaaaaaaaaaaaaaa"
	ocB = "ses_bbbbbbbbbbbbbbbb"
)

func ocFixture(t *testing.T, v2 bool) (string, *sql.DB) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p)+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ocExec(t, db,
		"create table session(id text primary key,parent_id text,directory text,title text,time_created int,time_updated int,revert text)",
		"create table message(id text primary key,session_id text,time_created int,time_updated int,data text)",
		"create table part(id text primary key,message_id text,session_id text,time_created int,time_updated int,data text)")
	if v2 {
		ocExec(t, db,
			"create table session_v2(id text primary key,parent_id text,directory text,title text,time_created int,time_updated int,time_busy int,time_idle int,revert text)",
			"create table session_message(id text primary key,session_id text,type text,seq int,time_created int,time_updated int,data text)",
			"create table session_part(message_id text,session_id text,ordinal int,type text,time_created int,time_updated int,data text)",
			"create table session_inbox(id text primary key,session_id text,type text,payload text,time_created int)")
	}
	return p, db
}

func ocExec(t *testing.T, db *sql.DB, qs ...string) {
	t.Helper()
	for _, q := range qs {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func ocLocal(p string) ocAsk { return func(r ocReq) (ocResp, error) { return ocQuery(p, r), nil } }

func TestOpenCodeV1Conversation(t *testing.T) {
	p, db := ocFixture(t, false)
	ocExec(t, db,
		"insert into session values('"+ocA+"',null,'/x','Soma',1,10,null)",
		`insert into message values('m1','`+ocA+`',1,1,'{"role":"user"}')`,
		`insert into part values('p1','m1','`+ocA+`',1,1,'{"type":"text","text":"conserte"}')`,
		`insert into part values('p1b','m1','`+ocA+`',1,1,'{"type":"text","text":"nota do programa","synthetic":true}')`,
		`insert into message values('m2','`+ocA+`',2,2,'{"role":"assistant","modelID":"modelo-x","tokens":{"input":10,"output":3,"cache":{"read":5,"write":1}},"finish":"tool-calls","time":{"completed":3}}')`,
		`insert into part values('p2','m2','`+ocA+`',2,2,'{"type":"tool","tool":"edit","state":{"status":"completed","input":{"filePath":"/x/a.go","oldString":"a","newString":"b"},"output":"ok"}}')`,
		`insert into message values('m3','`+ocA+`',4,4,'{"role":"assistant","modelID":"modelo-x","tokens":{"input":0,"output":0,"cache":{"read":0,"write":0}},"time":{}}')`,
		`insert into part values('p3','m3','`+ocA+`',4,4,'{"type":"text","text":"Fei"}')`)
	tail := newOCTail(ocA, ocLocal(p), chatBuildOpts{}, time.Now)
	if _, _, err := tail.refresh(); err != nil {
		t.Fatal(err)
	}
	if len(tail.items) != 3 || tail.phase != "busy" || tail.items[0].Text != "conserte" || tail.usage.Tokens != 16 || tail.usage.Limit != 0 {
		t.Fatalf("%+v fase=%q", tail.items, tail.phase)
	}
	if b := tail.items[1].Blocks[0]; b.Tool != "Edit" || b.Brief != "/x/a.go" || !strings.Contains(b.Input, `"old_string":"a"`) {
		t.Fatalf("%+v", b)
	}
	rev := tail.rev
	// a parte é regravada no lugar enquanto a resposta anda
	ocExec(t, db, `update part set time_updated=5,data='{"type":"text","text":"Feito."}' where id='p3'`,
		`update message set time_updated=6,data='{"role":"assistant","modelID":"modelo-x","tokens":{"input":20,"output":4,"cache":{"read":0,"write":0}},"finish":"stop","time":{"completed":6}}' where id='m3'`)
	if ch, _, err := tail.refresh(); err != nil || !ch || tail.items[2].Blocks[0].Text != "Feito." || !tail.items[2].Done || tail.phase != "ready" {
		t.Fatalf("mudou=%v %v %+v", ch, err, tail.items)
	}
	if tail.items[0].Rev > rev || tail.items[2].Rev <= rev {
		t.Fatal("só a mensagem mexida deveria ter revisão nova")
	}
	// desfazer esconde da mensagem em diante
	ocExec(t, db, `update session set revert='{"messageID":"m2"}',time_updated=11`)
	if _, _, err := tail.refresh(); err != nil || len(tail.items) != 1 {
		t.Fatalf("%v itens=%d", err, len(tail.items))
	}
	if r := ocQuery(p, ocReq{Op: "read", Session: ocB}); !r.Missing {
		t.Fatalf("%+v", r)
	}
}

func TestOpenCodeV2ConversationQueueAndBusy(t *testing.T) {
	p, db := ocFixture(t, true)
	ocExec(t, db,
		"insert into session values('"+ocA+"',null,'/x','Velho',1,5,null)",
		"insert into session_v2 values('"+ocA+"',null,'/x','Soma',1,10,9,5,null)",
		`insert into session_message values('m1','`+ocA+`','user',1,1,1,'{"text":"oi","files":[{"mime":"image/png"}]}')`,
		`insert into session_message values('m2','`+ocA+`','assistant',2,2,2,'{"model":{"id":"mx"},"content":[{"type":"text","text":"antiga, dentro da mensagem"}],"finish":"stop","time":{"completed":2}}')`,
		`insert into session_message values('m3','`+ocA+`','compaction',3,3,3,'{"summary":"resumo","status":"completed"}')`,
		`insert into session_message values('m4','`+ocA+`','user',4,4,4,'{"text":"mais"}')`,
		`insert into session_message values('m5','`+ocA+`','assistant',5,5,5,'{"model":{"id":"mx"},"tokens":{"input":7,"output":1,"cache":{"read":0,"write":0}},"time":{}}')`,
		`insert into session_part values('m5','`+ocA+`',0,'tool',5,5,'{"type":"tool","name":"shell","state":{"status":"running","input":{"command":"ls"}}}')`,
		`insert into session_inbox values('q1','`+ocA+`','user','{"text":"na fila"}',6)`)
	tail := newOCTail(ocA, ocLocal(p), chatBuildOpts{}, time.Now)
	if _, _, err := tail.refresh(); err != nil {
		t.Fatal(err)
	}
	if len(tail.items) != 5 || tail.items[0].Images != 1 || tail.items[2].Detail != "resumo" || !tail.items[4].Blocks[0].Pending || tail.phase != "busy" {
		t.Fatalf("%+v fase=%q", tail.items, tail.phase)
	}
	if len(tail.queue) != 1 || tail.queue[0].Text != "na fila" {
		t.Fatalf("fila: %+v", tail.queue)
	}
	ocExec(t, db, "delete from session_inbox", "update session_v2 set time_idle=20")
	if _, _, err := tail.refresh(); err != nil || len(tail.queue) != 0 || tail.phase != "ready" || tail.items[4].Blocks[0].Pending {
		t.Fatalf("%v fase=%q", err, tail.phase)
	}
	// janela: mostra as últimas e, ao pedir, as anteriores
	tail = newOCTail(ocA, ocLocal(p), chatBuildOpts{}, time.Now)
	tail.limit = 2
	if _, _, err := tail.refresh(); err != nil || len(tail.items) != 2 || !tail.hasOlder() {
		t.Fatalf("%v itens=%d", err, len(tail.items))
	}
	if _, err := tail.older(); err != nil || len(tail.items) != 5 || tail.hasOlder() {
		t.Fatalf("%v itens=%d", err, len(tail.items))
	}
}

func TestOpenCodeMatchByTitle(t *testing.T) {
	long := strings.Repeat("a", 50)
	ss := []ocSession{{ocA, "Soma", "/x"}, {ocB, "Soma", "/y"}, {"ses_c", long, `C:\P\Z`}, {"ses_d", "Só aqui", "/z"}, {"ses_e", "", "/x"}}
	for _, c := range []struct {
		term, dir, arg, id string
		many               bool
	}{
		{"OC | Soma", "/x", "", ocA, false},
		{"OC | Soma", "/y/", "", ocB, false},
		{"OC | Soma", "/outra", "", "", true}, // duas e nenhuma daqui: não escolhe
		{"OC | Soma", "", ocB, ocB, false},
		{"OC | " + long[:37] + "…", `c:\p\z`, "", "ses_c", false},
		{"OC | " + long[:37] + "...", "", "", "ses_c", false},
		{"OC | Só aqui", "/x", "", "ses_d", false},
		{"OC | Nada", "/x", "", "", false},
		{"OpenCode", "/x", "", "", false},
		{"OpenCode", "/x", "ses_e", "ses_e", false},
		{"OpenCode", "/x", ocA, "", false}, // tem título: a pessoa já saiu dela
		{"bash", "/x", ocA, "", false},
	} {
		if id, many := ocMatch(ss, c.term, c.dir, c.arg); id != c.id || many != c.many {
			t.Errorf("%q em %q (%s): %q %v", c.term, c.dir, c.arg, id, many)
		}
	}
	same := []ocSession{{ocA, "Soma", "/x"}, {ocB, "Soma", "/x"}}
	if id, many := ocMatch(same, "OC | Soma", "/x", ""); id != "" || !many {
		t.Errorf("mesmo título na mesma pasta: %q %v", id, many)
	}
}

// O banco é do usuário: ler com o WAL cheio e com ele ausente não muda um byte dele.
func TestOpenCodeReadNeverChangesDatabase(t *testing.T) {
	src, db := ocFixture(t, true)
	ocExec(t, db, "insert into session_v2 values('"+ocA+"',null,'/x','Soma',1,10,1,5,null)")
	dir := t.TempDir()
	p := filepath.Join(dir, "opencode.db")
	for _, s := range []string{"", "-wal"} { // cópia com o WAL pendente e ninguém mais com ela aberta
		b, err := os.ReadFile(src + s)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p+s, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sum := func(s string) [32]byte { b, _ := os.ReadFile(p + s); return sha256.Sum256(b) }
	a, w := sum(""), sum("-wal")
	for i := 0; i < 3; i++ {
		if r := ocQuery(p, ocReq{Op: "read", Session: ocA}); r.Err != "" || r.Missing {
			t.Fatalf("%+v", r)
		}
	}
	if sum("") != a || sum("-wal") != w {
		t.Fatal("a leitura mudou o banco ou o WAL")
	}
	d, err := ocOpen(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("delete from session_v2"); err == nil {
		t.Fatal("a conexão aceitou escrever")
	}
	d.Close()

	db.Close() // fecha e junta o WAL: sobra só o .db
	b, _ := os.ReadFile(src)
	solo := filepath.Join(t.TempDir(), "opencode.db")
	_ = os.WriteFile(solo, b, 0o600)
	if r := ocQuery(solo, ocReq{Op: "read", Session: ocA}); r.Err != "" || r.Missing {
		t.Fatalf("%+v", r)
	}
	if es, _ := os.ReadDir(filepath.Dir(solo)); len(es) != 1 {
		t.Fatalf("a leitura criou arquivos ao lado do banco: %d", len(es))
	}
}

// TestOpenCodeRealCounts: BETHSTUDIO_OPENCODE_REAL=<opencode.db>; só imprime contagens.
func TestOpenCodeRealCounts(t *testing.T) {
	p := os.Getenv("BETHSTUDIO_OPENCODE_REAL")
	if p == "" {
		t.Skip("sem BETHSTUDIO_OPENCODE_REAL")
	}
	db, err := ocOpen(p)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	rows, err := db.Query("select id from session")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		ids = append(ids, s)
	}
	db.Close()
	c := map[string]int{"sessões": len(ids)}
	for _, id := range ids {
		tail := newOCTail(id, ocLocal(p), chatBuildOpts{Internal: true}, time.Now)
		tail.limit = ocMaxLimit
		if _, _, err := tail.refresh(); err != nil {
			c["erro"]++
			continue
		}
		c["mensagens"] += len(tail.order)
		c["fase "+tail.phase]++
		for _, it := range tail.items {
			c["item "+it.Kind]++
			for _, b := range it.Blocks {
				c["bloco "+b.Kind]++
			}
		}
	}
	t.Log(c)
}

func TestOpenCodeReaderServesLines(t *testing.T) {
	p, db := ocFixture(t, true)
	ocExec(t, db, "insert into session_v2 values('"+ocA+"',null,'/x','Soma',1,10,1,5,null)")
	var out strings.Builder
	in := `{"op":"find","title":"OC | Soma","dir":"/x"}` + "\nlixo\n" + `{"op":"read","session":"` + ocA + `"}` + "\n"
	if rc := ocServe(p, strings.NewReader(in), &out); rc != 0 {
		t.Fatal(rc)
	}
	l := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(l) != 3 || !strings.Contains(l[0], ocA) || !strings.Contains(l[1], "leitura") || !strings.Contains(l[2], `"stamp"`) {
		t.Fatalf("%q", l)
	}
}
