package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRestoreReasonMatchesTheRule(t *testing.T) {
	now := time.Now()
	recent, old := now.Format(time.RFC3339), now.Add(-30*24*time.Hour).Format(time.RFC3339)
	one := []paneSpec{{PaneID: 1}}
	for _, c := range []struct {
		f     specsFile
		have  bool
		host  string
		panes int
		why   string
	}{
		{specsFile{}, false, "h2", 0, "sem_receita_legivel"},
		{specsFile{HostID: "h1", SavedAt: recent}, true, "h2", 0, "receita_vazia"},
		{specsFile{HostID: "h1", SavedAt: recent, Specs: one}, true, "", 0, "host_ainda_sem_identidade"},
		{specsFile{SavedAt: recent, Specs: one}, true, "h2", 0, "receita_sem_host"},
		{specsFile{HostID: "h2", SavedAt: recent, Specs: one}, true, "h2", 0, "mesmo_host"},
		{specsFile{HostID: "h1", SavedAt: old, Specs: one}, true, "h2", 0, "receita_antiga"},
		{specsFile{HostID: "h1", SavedAt: recent, Specs: one}, true, "h2", 3, "host_ja_tem_terminais"},
		{specsFile{HostID: "h1", SavedAt: recent, Specs: one}, true, "h2", 0, "host_novo_e_vazio"},
	} {
		got, why := restoreReason(c.f, c.have, c.host, c.panes, now)
		if why != c.why || got != (c.have && shouldRestore(c.f, c.host, c.panes, now)) {
			t.Errorf("%+v: %v %s", c, got, why)
		}
	}
}

func TestRestoreResultSaysWhatHappenedToEachTerminal(t *testing.T) {
	read := tempDiag(t)
	noteRestoreResult(specsFile{HostID: "54580@1", Specs: []paneSpec{
		{PaneID: 1, Kind: "wsl", Title: "titulo falso", Cwd: "/home/fulano/x"}, {PaneID: 2, Kind: "cmd", Cwd: `C:\Users\fulano`}, {PaneID: 3, Kind: "wsl"}, {PaneID: 4, Kind: "ssh"},
	}}, restoreResult{Map: map[int]int{1: 10},
		Failed:  []restoreFailure{{PaneID: 2, Title: "titulo falso", Reason: `spawn cmd: CreateProcessW for "rm -rf" in C:\Users\fulano: negado`}},
		Pending: []restorePending{{PaneID: 3, Cwd: "/home/fulano"}}})
	got := read()
	for _, want := range []string{"era=1 tipo=wsl resultado=recriado agora=10", "era=2 tipo=cmd resultado=falhou motivo=", "era=3 tipo=wsl resultado=pendente", "era=4 tipo=ssh resultado=nao_tentado", "terminou receita_de=54580@1 terminais=4 recriados=1 falharam=1 pendentes=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em\n%s", want, got)
		}
	}
	assertClean(t, got)
}

func TestPreviousStudio(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	no := func(int) bool { return false }
	if s, _, left := previousStudio(dir, now.Add(-time.Hour), now, no); s != "anterior=limpo" || left {
		t.Fatal(s)
	}
	p := studioMarkPath(dir)
	_ = os.WriteFile(p, []byte(`{"pid":7380,"session":"a1b2c3d4","host_id":"27728@5"}`), 0o644)
	last := now.Add(-30 * time.Minute)
	_ = os.Chtimes(p, last, last)
	s, prev, left := previousStudio(dir, now.Add(-time.Hour), now, no)
	if !left || !strings.HasPrefix(s, "anterior=STUDIO_CAIU") || !strings.Contains(s, "sessao_anterior=a1b2c3d4 pid_anterior=7380") {
		t.Fatal(s)
	}
	if s, _, _ := previousStudio(dir, now.Add(-10*time.Minute), now, no); !strings.HasPrefix(s, "anterior=PC_REINICIOU") {
		t.Fatal(s)
	}
	if s, _, _ := previousStudio(dir, now.Add(-time.Hour), now, func(int) bool { return true }); !strings.HasPrefix(s, "anterior=AINDA_ABERTO") {
		t.Fatal(s)
	}
	for host, want := range map[string]string{"": "host=nenhum_no_ar", "27728@5": "host=o_mesmo_de_antes", "9@9": "host=outro (o de antes, 27728@5, acabou)"} {
		if got := hostAfter(prev, left, host); got != want {
			t.Errorf("%q: %s", host, got)
		}
	}
	// só zeros, como em 2026-12-01: continua sendo "não foi limpo"
	_ = os.WriteFile(p, make([]byte, 200), 0o644)
	if s, _, left := previousStudio(dir, now.Add(-time.Hour), now, no); !left || !strings.Contains(s, "sessao_anterior=-") {
		t.Fatal(s)
	}
}

func TestStudioMarkIsRemovedOnACleanExit(t *testing.T) {
	read := tempDiag(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	stop := startStudioMark(context.Background(), dir)
	if _, err := os.Stat(studioMarkPath(dir)); err != nil {
		t.Fatal(err)
	}
	stop()
	if _, err := os.Stat(studioMarkPath(dir)); err == nil {
		t.Fatal("a marca ficou")
	}
	if got := read(); !strings.Contains(got, "INICIO anterior=limpo host=nenhum_no_ar boot=") || !strings.Contains(got, "FIM limpo") {
		t.Fatal(got)
	}
}

func TestFileErrorsNameTheFileOnly(t *testing.T) {
	read := tempDiag(t)
	noteFileError("gravacao", `C:\Users\fulano\AppData\Roaming\bethstudio\web-settings.json`, &os.PathError{Op: "open", Path: `C:\Users\fulano\x`, Err: errors.New("Access is denied.")})
	got := read()
	if !strings.Contains(got, "ERRO gravacao arquivo=web-settings.json erro=open: Access is denied.") {
		t.Fatal(got)
	}
	assertClean(t, got)
	// uma gravação de verdade que falha chega ao log
	bad := filepath.Join(t.TempDir(), "pasta")
	_ = os.MkdirAll(bad, 0o755)
	if writeDurable(bad, []byte("x")) == nil {
		t.Fatal("gravou por cima de uma pasta")
	}
	if got := read(); !strings.Contains(got, "ERRO gravacao arquivo=pasta erro=") {
		t.Fatal(got)
	}
}

// Nenhum caminho de log da página leva o texto selecionado nem o alvo de um link, mesmo
// que a página seja de uma versão antiga.
func TestUILogDropsTerminalContent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	var buf bytes.Buffer
	defer captureLog(&buf)()
	for _, msg := range []string{
		`menu: seleção="CONTEUDO-FALSO titulo falso" -> file C:\\Users\\fulano\\x`,
		`link osc8: alvo="https://fulano:senha-falsa@h/" kind=x`,
		`menu: clique abrir file C:\\Users\\fulano\\segredo.txt`,
		`menu: erro abrir: open C:\\Users\\fulano\\x: token=SEGREDO-FALSO-123`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/log", strings.NewReader(`{"msg":"`+strings.ReplaceAll(msg, `"`, `\"`)+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		serveUILog(rec, req)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	life, _ := os.ReadFile(filepath.Join(dir, "host-life.log"))
	assertClean(t, buf.String()+string(life))
	if !strings.Contains(string(life), "texto omitido") {
		t.Fatal(string(life))
	}
}

// Ações e conexões vão com contagens; o que foi colado nunca.
func TestActionsCarryCountsOnly(t *testing.T) {
	read := tempDiag(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	var logs bytes.Buffer
	defer captureLog(&logs)()
	h := newHub(false)
	s := newServer("SEGREDO-FALSO-123", 1, "", h).(*server)
	h.bridge = newBridge("x", h)
	c := &client{out: make(chan []byte, 64), watch: map[int]bool{}, gone: make(chan struct{})}
	pane, cols, rows := 991, 120, 40
	secret := "CONTEUDO-FALSO rm -rf senha-falsa"
	cwd := `C:\Users\fulano`
	for _, req := range []clientRequest{
		{Op: "paste", PaneID: &pane, Data: &secret}, {Op: "send", PaneID: &pane, Data: &secret},
		{Op: "resize", PaneID: &pane, Cols: &cols, Rows: &rows}, {Op: "resize", PaneID: &pane, Cols: &cols, Rows: &rows},
		{Op: "spawn", ShellID: "cmd", Cwd: &cwd}, {Op: "kill", PaneID: &pane},
	} {
		s.handle(c, req, func(string) {})
	}
	got := read()
	for _, want := range []string{"ACAO colagem pane=991 bytes=33", "ACAO resize pane=991 cols=120 linhas=40", "ACAO abrir_terminal tipo=cmd", "ACAO encerrar_terminal pane=991"} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em\n%s", want, got)
		}
	}
	if strings.Count(got, "ACAO resize") != 1 {
		t.Errorf("resize repetido não foi agrupado:\n%s", got)
	}
	life, _ := os.ReadFile(filepath.Join(dir, "host-life.log"))
	assertClean(t, got+logs.String()+string(life))
}

func TestDiagnoseSummary(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) { _ = os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644) }
	write("host-life.log", "2026-12-01 12:40:00.000 pid=1 host alive panes=3 main_lag_ms=1\n2026-12-01 12:49:01.000 pid=9 sessao=aa studio Studio iniciado: versão 1\n2026-11-01 00:00:00.000 pid=1 host alive panes=3\n")
	write("freeze.log", strings.Join([]string{
		"2026-12-01 12:50:19.512 pid=27728 host_id=padrao host PARADA INICIO id=1 inicio=2026-12-01 12:50:19.000 ms=512 tarefa=sessionhandler.rs:438 pedido=WriteToPane pane=2 bytes=1 tarefa_ms=512 etapa=WriteFile_pty pane=2",
		"2026-12-01 12:50:20.200 pid=27728 host_id=padrao host PARADA PC id=1 main=esperando:kernel_ou_pipe cpu_pc=12%",
		"2026-12-01 12:50:29.600 pid=27728 host_id=padrao host PARADA FIM id=1 inicio=2026-12-01 12:50:19.000 ms=10536 tarefas=1",
		"2026-12-01 12:50:29.700 pid=5 host_id=padrao ponte ECO LENTO FIM pane=2 inicio=2026-12-01 12:50:19.000 ms=10540",
		"2026-12-01 12:51:00.000 pid=27728 host_id=padrao host PARADA INICIO id=2 inicio=2026-12-01 12:50:59.500 ms=512 tarefa=outra",
	}, "\n")+"\n")
	write("events.log", strings.Join([]string{
		"2026-12-01 12:50:18.900 pid=9 host_id=x studio sessao=aa ACAO colagem pane=2 bytes=90000",
		"2026-12-01 12:50:40.000 pid=9 host_id=x studio sessao=aa ERRO http rota=/api/x metodo=GET status=500",
		"2026-12-01 12:50:41.000 pid=9 host_id=x studio sessao=aa ERRO http rota=/api/x metodo=GET status=500",
		"2026-12-01 12:50:42.000 pid=9 host_id=x studio sessao=aa RESTAURA decisao=nao_restaurar motivo=mesmo_host",
		"lixo que não é linha",
	}, "\n")+"\n")
	now := time.Date(2026, 12, 1, 13, 0, 0, 0, time.Local)
	var out bytes.Buffer
	if n := diagnose(&out, dir, now.Add(-2*time.Hour), now, false); n != 11 {
		t.Errorf("%d linhas", n)
	}
	got := out.String()
	for _, want := range []string{
		"PARADAS DO HOST: 2", "2026-12-01 12:50:19.000  durou 10536 ms\n", "etapa=WriteFile_pty", "PARADA PC id=1",
		"      2026-12-01 12:50:18.900 [evento] ACAO colagem pane=2 bytes=90000",
		"durou 512+ ms (sem FIM", "ECO E PEDIDOS LENTOS (ponte): 1", "RESTAURAÇÕES: 1", "ERROS: 1 tipos", "2x de 12:50:40 a 12:50:41",
		"Studio iniciado", "não existem: bridge-latency.log, install.log",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q em\n%s", want, got)
		}
	}
	// só leitura: nada novo na pasta
	if es, _ := os.ReadDir(dir); len(es) != 3 {
		t.Errorf("%d arquivos na pasta", len(es))
	}
	if diagnoseMain([]string{"--desde", "xx"}, &out) != 2 || diagnoseMain([]string{"--nada"}, &out) != 2 {
		t.Error("argumento ruim tinha que ser recusado")
	}
}

// captureLog desvia o log do processo durante o teste.
func captureLog(buf *bytes.Buffer) (restore func()) {
	old := log.Writer()
	log.SetOutput(buf)
	return func() { log.SetOutput(old) }
}
