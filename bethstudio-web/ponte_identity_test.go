package main

// Identidade na ponte: o hook "ouvir sozinho" e o ponte_aguardar precisam
// falar da mesma fila, mesmo numa sessão retomada (--resume) e com um servidor
// órfão do Claude anterior ainda vivo (defeito de 2026-11-29, mcu-simlab).

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// (c) pasta Linux no servidor Linux: o nome é só a última pasta.
func TestPonteLinuxFolderNameHasNoBackslashes(t *testing.T) {
	for cwd, want := range map[string]string{
		"/usr/local/mcu/repo/infra/mcu-simlab":             "wsl-mcu-simlab",
		"/usr/local/mcu/repo/infra/mcu-simlab/":            "wsl-mcu-simlab",
		`\\wsl.localhost\Debian\home\u\Meu-Repo`:           "wsl-meu-repo",
		"/":                                                "wsl",
		"":                                                 "wsl",
		`\\wsl.localhost\Debian\mnt\kingston\mcu\repo\SIM`: "wsl-sim",
	} {
		if got := ponteDefaultName("wsl", cwd); got != want {
			t.Errorf("ponteDefaultName(%q) = %q, quero %q", cwd, got, want)
		}
	}
	if got := ponteDefaultName("windows", `C:\`); got != "windows" {
		t.Errorf("raiz do Windows: %q", got)
	}
	// servidor Linux antigo ainda manda o caminho inteiro: o Studio corrige
	h := newPonteHub()
	a := h.register("cc-x", `wsl-\usr\local\mcu\repo\infra\mcu-simlab`, "wsl", "/usr/local/mcu/repo/infra/mcu-simlab", 1)
	if a.Name != "wsl-mcu-simlab" {
		t.Fatalf("nome no Studio: %q", a.Name)
	}
	if got := ponteFixFolderName("MOBI VMS", "wsl"); got != "MOBI VMS" {
		t.Fatalf("nome escolhido mudou: %q", got)
	}
}

// (a)+(d) Sessão retomada: o servidor novo (id do ambiente) declara a sessão
// atual; o órfão que atendia essa sessão sai da ponte, a fila e o nome passam
// para o novo, e o hook (id da sessão atual) acha o novo.
func TestPonteResumedSessionTakesOverOrphan(t *testing.T) {
	h := newPonteHub()
	orphan, err := h.join(ponteJoin{ID: "cc-atual", Name: "LAB-SIM-INTEROP", Side: "wsl", Cwd: `\\wsl.localhost\Debian\mnt\x\mcu-simlab`, PID: 45092})
	if err != nil {
		t.Fatal(err)
	}
	other := h.register("", "BETH", "windows", "", 9)
	// uma mensagem o órfão já puxou para a caixa dele (ninguém vai ler) ...
	if _, err := h.send(other.ID, "LAB-SIM-INTEROP", "perdida"); err != nil {
		t.Fatal(err)
	}
	if m, _ := h.wait(context.Background(), orphan.ID, 10*time.Millisecond); len(m) != 1 {
		t.Fatalf("órfão não puxou: %+v", m)
	}
	// ... e outra ainda está na fila do Studio
	if _, err := h.send(other.ID, "LAB-SIM-INTEROP", "na fila"); err != nil {
		t.Fatal(err)
	}

	novo, err := h.join(ponteJoin{ID: "cc-ambiente", Name: "wsl-mcu-simlab", Side: "wsl", Cwd: "/usr/local/mcu/repo/infra/mcu-simlab", PID: 2336492, Session: "atual"})
	if err != nil {
		t.Fatal(err)
	}
	if novo.Name != "LAB-SIM-INTEROP" {
		t.Fatalf("o novo devia herdar o nome que os outros usam: %q", novo.Name)
	}
	if l := h.list(); len(l) != 2 {
		t.Fatalf("entrada duplicada continuou: %+v", l)
	}
	// o hook procura pela sessão atual e acha o novo, com a mensagem da fila
	if reg, n := h.unread("cc-atual"); !reg || n != 1 {
		t.Fatalf("hook: registered=%v unread=%d", reg, n)
	}
	m, err := h.waitAs(context.Background(), novo.ID, 2336492, 10*time.Millisecond)
	if err != nil || len(m) != 1 || m[0].Text != "na fila" {
		t.Fatalf("fila herdada: %+v %v", m, err)
	}
	h.ack(novo.ID, m[0].ID)
	if _, n := h.unread("cc-atual"); n != 0 {
		t.Fatal("lida e o hook ainda vê não lida")
	}
	// o órfão não volta nem recebe mais nada
	if _, err := h.join(ponteJoin{ID: "cc-atual", Name: "LAB-SIM-INTEROP", Side: "wsl", PID: 45092}); !errors.Is(err, errPonteSuperseded) {
		t.Fatalf("órfão entrou de novo: %v", err)
	}
	if _, err := h.waitAs(context.Background(), "cc-atual", 45092, time.Millisecond); !errors.Is(err, errPonteSuperseded) {
		t.Fatalf("órfão esperando: %v", err)
	}
	// mensagens pelo nome chegam ao novo
	if dst, err := h.send(other.ID, "LAB-SIM-INTEROP", "oi"); err != nil || dst.To != "LAB-SIM-INTEROP" {
		t.Fatalf("envio pelo nome: %+v %v", dst, err)
	}
	if m, _ := h.wait(context.Background(), novo.ID, 10*time.Millisecond); len(m) != 1 || m[0].Text != "oi" {
		t.Fatalf("novo não recebeu: %+v", m)
	}
}

// Outra sessão que só tem o mesmo id antigo (ex. retomou a sessão em outro
// terminal) não derruba um agente que já declarou outra sessão atual.
func TestPonteSessionTakeoverOnlyForSameCurrentSession(t *testing.T) {
	h := newPonteHub()
	a, _ := h.join(ponteJoin{ID: "cc-s1", Name: "A", Side: "wsl", PID: 1, Session: "s2"}) // /clear: agora s2
	b, err := h.join(ponteJoin{ID: "cc-s3", Name: "B", Side: "wsl", PID: 2, Session: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.list()) != 2 {
		t.Fatalf("derrubou quem não devia: %+v", h.list())
	}
	h.mu.Lock()
	gotS1, gotS2 := h.findForSessionLocked("cc-s1").ID, h.findForSessionLocked("cc-s2").ID
	h.mu.Unlock()
	if gotS1 != b.ID || gotS2 != a.ID {
		t.Fatalf("hook s1 -> %s (quero %s), s2 -> %s (quero %s)", gotS1, b.ID, gotS2, a.ID)
	}
}

// (d) Mesmo id, processo novo: o antigo (órfão) para de receber.
func TestPonteSameIDNewProcessRetiresOld(t *testing.T) {
	h := newPonteHub()
	h.register("cc-s", "x", "wsl", "", 100)
	h.register("cc-s", "x", "wsl", "", 200)
	if _, err := h.waitAs(context.Background(), "cc-s", 100, time.Millisecond); !errors.Is(err, errPonteSuperseded) {
		t.Fatalf("processo antigo: %v", err)
	}
	if _, err := h.waitAs(context.Background(), "cc-s", 200, time.Millisecond); err != nil {
		t.Fatalf("processo novo: %v", err)
	}
	if _, err := h.join(ponteJoin{ID: "cc-s", Name: "x", Side: "wsl", PID: 100}); !errors.Is(err, errPonteSuperseded) {
		t.Fatalf("antigo voltou: %v", err)
	}
	// servidor antigo que não manda pid continua funcionando
	if _, err := h.wait(context.Background(), "cc-s", time.Millisecond); err != nil {
		t.Fatalf("sem pid: %v", err)
	}
}

// (b) O hook não acorda a sessão sem fim pela mesma mensagem que ninguém lê.
func TestPonteHookWakeIsBounded(t *testing.T) {
	h := newPonteHub()
	a := h.register("cc-w", "alvo", "wsl", "", 1)
	b := h.register("", "rem", "windows", "", 2)
	if _, n := h.wakeCheck(a.ID); n != 0 {
		t.Fatal("sem mensagem acordou")
	}
	m, _ := h.send(b.ID, "alvo", "x")
	var got []int
	for i := 0; i < 4; i++ {
		_, n := h.wakeCheck(a.ID)
		got = append(got, n)
	}
	if got[0] != 1 || got[1] != 1 || got[2] != 0 || got[3] != 0 {
		t.Fatalf("acordou %v (máximo %d vezes)", got, ponteMaxWakes)
	}
	// mensagem nova acorda de novo; lida, não acorda mais
	m2, _ := h.send(b.ID, "alvo", "y")
	if _, n := h.wakeCheck(a.ID); n != 1 {
		t.Fatal("mensagem nova não acordou")
	}
	h.ack(a.ID, m2.ID)
	if _, n := h.wakeCheck(a.ID); n != 0 {
		t.Fatal("lida continuou acordando")
	}
	_ = m
	// a contagem não afeta quem só consulta (unread)
	h.send(b.ID, "alvo", "z")
	for i := 0; i < 5; i++ {
		if _, n := h.unread(a.ID); n != 1 {
			t.Fatal("unread mudou com consultas")
		}
	}
}

func TestPonteSessionRecordAndClaudePID(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("4242.json", `{"pid":4242,"sessionId":"atual","name":"LAB-SIM"}`)
	write("18825.json", `{"pid":18825,"sessionId":"velha","name":"OUTRA"}`)
	write("lixo.json", `{`)
	if r, ok := ponteSessionRecord([]string{dir}, 4242, "env"); !ok || r.SessionID != "atual" || r.Name != "LAB-SIM" {
		t.Fatalf("pelo pid: %+v %v", r, ok)
	}
	if _, ok := ponteSessionRecord([]string{dir}, 7, "velha"); ok {
		t.Fatal("com pid, não pode cair na varredura por id (o id do ambiente pode ser velho)")
	}
	if r, ok := ponteSessionRecord([]string{dir}, 0, "velha"); !ok || r.PID != 18825 {
		t.Fatalf("pelo id: %+v %v", r, ok)
	}
	if _, ok := ponteSessionRecord([]string{dir}, 0, ""); ok {
		t.Fatal("sem pid e sem id achou algo")
	}

	t.Setenv("CLAUDE_PID", "")
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "/run/user/1000/cc-socks/2333324.sock")
	if p := ponteClaudePID("wsl"); p != 2333324 {
		t.Fatalf("pid pelo socket: %d", p)
	}
	t.Setenv("CLAUDE_PID", "55")
	if p := ponteClaudePID("wsl"); p != 55 {
		t.Fatalf("CLAUDE_PID: %d", p)
	}
	if r := ponteWSLRoot(`\\wsl.localhost\Debian\mnt\x`); r != `\\wsl.localhost\Debian` {
		t.Fatalf("raiz do WSL: %q", r)
	}
	if ponteClaudeAlive("windows", `C:\x`, 5) != nil || ponteClaudeAlive("wsl", `C:\x`, 0) != nil {
		t.Fatal("sem como saber, não pode decidir que morreu")
	}
}

// De ponta a ponta: o servidor MCP recebe um id no ambiente, mas o registro do
// Claude (pelo pid) diz que a sessão atual é outra (--resume). O hook, com o id
// da sessão atual, acorda com a mensagem e o ponte_aguardar a lê; com a caixa
// vazia, ponte_aguardar também limpa o "tem mensagem".
func TestPonteHookAndAguardarShareIdentityAfterResume(t *testing.T) {
	startPonteStudio(t)
	oldPoll, oldRetry, oldReg := ponteHookPoll, ponteHookRetry, ponteHookRegisterWait
	ponteHookPoll, ponteHookRetry, ponteHookRegisterWait = 300, 50*time.Millisecond, 3*time.Second
	t.Cleanup(func() { ponteHookPoll, ponteHookRetry, ponteHookRegisterWait = oldPoll, oldRetry, oldReg })
	oldDelay := ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { ponteRegisterDelay = oldDelay })

	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	sdir := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdir, "4242.json"), []byte(`{"pid":4242,"sessionId":"retomada-1","name":"LAB-SIM"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PID", "4242")

	me := startMCP(t, "--lado", "windows", "--sessao", "ambiente-1")
	me.init(t)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if reg, _ := ponte.unread("cc-retomada-1"); reg {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if reg, _ := ponte.unread("cc-retomada-1"); !reg {
		t.Fatalf("o hook (sessão atual) não acha o agente: %+v", ponte.list())
	}
	l := ponte.list()
	if len(l) != 1 || l[0].ID != "cc-ambiente-1" || l[0].Name != "LAB-SIM" || l[0].Session != "retomada-1" {
		t.Fatalf("agente: %+v", l)
	}

	other := ponte.register("", "remetente", "windows", "", 9)
	if _, err := ponte.send(other.ID, "LAB-SIM", "olá"); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if c := ponteHookMain(nil, strings.NewReader(`{"session_id":"retomada-1","hook_event_name":"Stop"}`), &stderr); c != 2 {
		t.Fatalf("hook não acordou: %d %q", c, stderr.String())
	}
	if got := me.call(t, "ponte_aguardar", map[string]any{"segundos": 3}); !strings.Contains(got, "olá") {
		t.Fatalf("ponte_aguardar não leu a mensagem que o hook anunciou: %s", got)
	}
	if _, n := ponte.unread("cc-retomada-1"); n != 0 {
		t.Fatal("lida e continua como não lida")
	}

	// ack perdido: a mensagem já está lida na caixa do servidor, o Studio não
	// sabe. ponte_aguardar com a caixa vazia limpa o marcador.
	ponte.mu.Lock()
	ponte.agents["cc-ambiente-1"].lastRead = 0
	ponte.mu.Unlock()
	if _, n := ponte.unread("cc-retomada-1"); n != 1 {
		t.Fatal("preparação do teste")
	}
	if got := me.call(t, "ponte_aguardar", map[string]any{"segundos": 0}); !strings.Contains(got, "Nenhuma mensagem") {
		t.Fatalf("caixa vazia: %s", got)
	}
	if _, n := ponte.unread("cc-retomada-1"); n != 0 {
		t.Fatal("caixa vazia lida e o hook ainda veria mensagem")
	}
}
