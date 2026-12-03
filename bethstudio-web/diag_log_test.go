package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempDiag troca os dois logs por outros numa pasta do teste e devolve a leitura deles.
func tempDiag(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	oldF, oldE := freezeLog, eventsLog
	freezeLog = &diagLog{file: "freeze.log", dir: func() string { return dir }}
	eventsLog = &diagLog{file: "events.log", dir: func() string { return dir }}
	t.Cleanup(func() {
		freezeLog.flush(time.Second)
		eventsLog.flush(time.Second)
		freezeLog, eventsLog = oldF, oldE
	})
	return func() string {
		freezeLog.flush(2 * time.Second)
		eventsLog.flush(2 * time.Second)
		a, _ := os.ReadFile(filepath.Join(dir, "freeze.log"))
		b, _ := os.ReadFile(filepath.Join(dir, "events.log"))
		return string(a) + string(b)
	}
}

func TestSlowOpWritesTheStartWhileItLasts(t *testing.T) {
	read := tempDiag(t)
	done := slowOp(60*time.Millisecond, "etapa=%s bytes=%d", "teste", 7)
	time.Sleep(200 * time.Millisecond)
	if got := read(); !strings.Contains(got, "LENTO INICIO") || !strings.Contains(got, "etapa=teste bytes=7") || strings.Contains(got, "LENTO FIM") {
		t.Fatalf("durante a parada: %q", got)
	}
	done()
	got := read()
	if !strings.Contains(got, "LENTO FIM") || !strings.Contains(got, " studio sessao="+studioSession+" ") || !strings.Contains(got, " host_id=") {
		t.Fatalf("no fim: %q", got)
	}
	slowOp(time.Minute, "etapa=rapida")()
	if strings.Contains(read(), "rapida") {
		t.Fatal("etapa rápida não vai para o log")
	}
}

func TestLateText(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 49, 0, 0, time.Local)
	tick := 500 * time.Millisecond
	if s := lateText(t0, t0.Add(600*time.Millisecond), 600*time.Millisecond, true, tick); s != "" {
		t.Fatal(s)
	}
	if s := lateText(t0, t0.Add(10*time.Second), 10*time.Second, true, tick); !strings.HasPrefix(s, "VIGIA ATRASADO inicio=2026-12-01 12:49:00.000 ms=9500") {
		t.Fatal(s)
	}
	if s := lateText(t0, t0.Add(time.Hour), time.Second, true, tick); !strings.HasPrefix(s, "SUSPENSO") {
		t.Fatal(s)
	}
}

func TestDiagLogLimitAndRotation(t *testing.T) {
	dir := t.TempDir()
	l := &diagLog{file: "x.log", dir: func() string { return dir }}
	now := time.Now()
	var many []diagLine
	for i := 0; i < diagLogPerMinute+30; i++ {
		many = append(many, diagLine{now, "linha\n"})
	}
	if n := strings.Count(l.limit(many, 0), "\n"); n != diagLogPerMinute {
		t.Fatalf("passou do teto: %d", n)
	}
	if s := l.limit([]diagLine{{now.Add(2 * time.Minute), "nova\n"}}, 3); !strings.Contains(s, "SUPRIMIDAS linhas=33") || !strings.HasSuffix(s, "nova\n") {
		t.Fatal(s)
	}
	l.append(strings.Repeat("x", diagLogMax+1))
	l.append("depois\n")
	if b, _ := os.ReadFile(filepath.Join(dir, "x.log")); string(b) != "depois\n" {
		t.Fatalf("não girou: %d bytes", len(b))
	}
	if st, err := os.Stat(filepath.Join(dir, "x.1.log")); err != nil || st.Size() <= diagLogMax {
		t.Fatal("o anterior se perdeu")
	}
}

func TestGrouperJoinsRepeats(t *testing.T) {
	out := make(chan string, 10)
	g := newGrouper(80*time.Millisecond, func(s string) { out <- s })
	for i := 0; i < 20; i++ {
		g.add("k", "ACAO resize pane=1", 2)
	}
	if s := <-out; s != "ACAO resize pane=1" {
		t.Fatal(s)
	}
	if s := <-out; s != "ACAO resize pane=1 repetiu=19 em_s=0 bytes_somados=38" {
		t.Fatal(s)
	}
	select {
	case s := <-out:
		t.Fatal(s)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestLogRouteHasNoUserData(t *testing.T) {
	for in, want := range map[string]string{
		"/api/settings/ui":                    "/api/settings/ui",
		"/api/notes/read":                     "/api/notes/read",
		"/api/ssh/0123456789abcdef/connect":   "/api/ssh/*/connect",
		"/api/term/open/C:/Users/fulano/x":    "/api/term/open/*",
		"/assets/index-abc.js":                "arquivo",
		"/qualquer/coisa":                     "arquivo",
		"/ws":                                 "/ws",
		"/api/phone/aparelho-do-fulano-silva": "/api/phone/*",
	} {
		if got := logRoute(in); got != want {
			t.Errorf("%s: %s, queria %s", in, got, want)
		}
	}
}

func TestWatchHTTPNotesServerErrorsAndPanics(t *testing.T) {
	read := tempDiag(t)
	req := httptest.NewRequest("POST", "/api/settings/ui?t="+fakeTok, strings.NewReader("CONTEUDO-FALSO"))
	watchHTTP(httptest.NewRecorder(), req, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 503) })
	func() {
		defer func() { _ = recover() }()
		watchHTTP(httptest.NewRecorder(), req, func(http.ResponseWriter, *http.Request) {
			panic(`abrindo C:\Users\fulano\segredo.txt: token=` + fakeTok)
		})
		t.Error("o panic tinha que continuar")
	}()
	got := read()
	if !strings.Contains(got, "ERRO http rota=/api/settings/ui metodo=POST status=503") || !strings.Contains(got, "ERRO panic rota=/api/settings/ui") || !strings.Contains(got, "diag_log_test.go:") {
		t.Fatalf("%s", got)
	}
	assertClean(t, got)
}

// Token falso de teste, montado em tempo de execução para o gitleaks não
// confundir com uma chave de verdade.
var fakeTok = strings.Join([]string{"SEGREDO", "FALSO", "123"}, "-")

// O que nunca pode aparecer em log nenhum.
var fakeSecrets = []string{fakeTok, "CONTEUDO-FALSO", "senha-falsa", "fulano", "sk-falsa", "rm -rf", "titulo falso"}

func assertClean(t *testing.T, text string) {
	t.Helper()
	for _, s := range fakeSecrets {
		if strings.Contains(text, s) {
			t.Errorf("%q chegou ao log:\n%s", s, text)
		}
	}
}

func TestRedactText(t *testing.T) {
	for _, in := range []string{
		`open C:\Users\fulano\Meus docs\a.txt: access denied`,
		`open \\wsl.localhost\Debian\home\fulano\x: no such file`,
		`stat /home/fulano/segredo: not found`,
		`Unexpected token in "CONTEUDO-FALSO titulo falso" at 3`,
		`GET https://fulano:senha-falsa@host/x?t=` + fakeTok + ` failed`,
		`senha: senha-falsa`, `token=` + fakeTok, `Authorization: ` + fakeTok,
		`key sk-falsa-0123456789abcdef0123456789`,
		"`rm -rf /` falhou", `'rm -rf x'`, `fulano@example.com recusou`,
	} {
		assertClean(t, redactText(in))
	}
	if s := redactText(`open C:\a\b.txt: Acesso negado.`); s != "open <caminho>: Acesso negado." {
		t.Errorf("perdeu o motivo: %q", s)
	}
	if s := redactText("a\nb"); s != "a b" {
		t.Errorf("%q", s)
	}
}

func TestPageEventsCarryNoContent(t *testing.T) {
	read := tempDiag(t)
	pane := 3
	evil := `CONTEUDO-FALSO "titulo falso" C:\Users\fulano\x token=` + fakeTok
	var events []pageEvent
	for _, k := range []string{"laco", "tarefa", "ws_lento", "ws_mudo", "ws_caiu", "ws_abriu", "erro", "fetch", "ativo", "ditado", evil} {
		events = append(events, pageEvent{Kind: k, Mode: evil, Start: 1764600000000, MS: 1234, Pane: &pane, Bytes: 9,
			Route: "/api/notes/read?f=CONTEUDO-FALSO", Name: evil, Place: evil, Msg: `"CONTEUDO-FALSO" token=` + fakeTok + ` em C:\Users\fulano\x`})
	}
	b, _ := json.Marshal(map[string]any{"events": events})
	req := httptest.NewRequest("POST", "/api/log/event", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	servePageEvent(rec, req)
	if rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	got := read()
	assertClean(t, got)
	for _, want := range []string{"pagina sessao=", "PARADA PAGINA janela=main", "WS SEM RESPOSTA", "ACAO ditado janela=main pane=3 bytes=9", "ERRO fetch janela=main rota=/api/notes/read status=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em\n%s", want, got)
		}
	}
	if n := strings.Count(got, "\n"); n != 10 {
		t.Errorf("%d linhas; o tipo desconhecido não entra", n)
	}
}

func TestBootTimeIsInThePast(t *testing.T) {
	if b := bootTime(); !b.IsZero() && (b.After(time.Now()) || time.Since(b) > 400*24*time.Hour) {
		t.Fatal(b)
	}
}

// Custo por tecla: slowOp em volta da escrita na ponte.
func BenchmarkSlowOp(b *testing.B) {
	for i := 0; i < b.N; i++ {
		slowOp(time.Hour, "etapa=%s bytes=%d", "x", i)()
	}
}
