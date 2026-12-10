package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func fastUIListen(t *testing.T) {
	t.Helper()
	tries, pause := uiListenTries, uiListenPause
	uiListenTries, uiListenPause = 2, 10*time.Millisecond
	t.Cleanup(func() { uiListenTries, uiListenPause = tries, pause })
}

func portOf(ln net.Listener) int { return ln.Addr().(*net.TCPAddr).Port }

func TestListenUIRemembersPort(t *testing.T) {
	fastUIListen(t)
	dir := t.TempDir()
	ln, err := listenUI(dir, "", 0, true, true)
	if err != nil {
		t.Fatal(err)
	}
	first := portOf(ln)
	if got := readUIPort(uiPortFile(dir, "")); got != first {
		t.Fatalf("arquivo = %d, porta = %d", got, first)
	}
	ln.Close()

	ln2, err := listenUI(dir, "", 0, true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ln2.Close()
	if portOf(ln2) != first {
		t.Fatalf("reabriu em %d, esperava a lembrada %d", portOf(ln2), first)
	}
}

func TestListenUIBusyPortSingleRewrites(t *testing.T) {
	fastUIListen(t)
	dir := t.TempDir()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if err := writeUIPort(uiPortFile(dir, "db"), portOf(busy)); err != nil {
		t.Fatal(err)
	}
	ln, err := listenUI(dir, "db", 0, true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if portOf(ln) == portOf(busy) {
		t.Fatal("abriu na porta ocupada")
	}
	if got := readUIPort(uiPortFile(dir, "db")); got != portOf(ln) {
		t.Fatalf("janela única: a porta nova devia ser a lembrada (%d), arquivo = %d", portOf(ln), got)
	}
}

func TestListenUIBusyPortMultiKeepsFile(t *testing.T) {
	fastUIListen(t)
	dir := t.TempDir()
	first, err := listenUI(dir, "editor", 0, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := listenUI(dir, "editor", 0, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if portOf(second) == portOf(first) {
		t.Fatal("duas janelas na mesma porta")
	}
	if got := readUIPort(uiPortFile(dir, "editor")); got != portOf(first) {
		t.Fatalf("o segundo editor trocou a porta lembrada: %d", got)
	}
}

func TestListenUIFlagAndNoRemember(t *testing.T) {
	dir := t.TempDir()
	ln, err := listenUI(dir, "", 0, false, true)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	if _, err := os.Stat(uiPortFile(dir, "")); !os.IsNotExist(err) {
		t.Fatal("sem janela não devia gravar a porta")
	}
	// --port manda, e não grava.
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	p := portOf(free)
	free.Close()
	_ = writeUIPort(uiPortFile(dir, ""), 1234)
	ln, err = listenUI(dir, "", p, true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if portOf(ln) != p {
		t.Fatalf("--port %d ignorado: %d", p, portOf(ln))
	}
	if got := readUIPort(uiPortFile(dir, "")); got != 1234 {
		t.Fatalf("--port não devia regravar: %d", got)
	}
}

func TestReadUIPortRejectsJunk(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"", "abc", "80", "70000", "\x00\x00"} {
		_ = os.WriteFile(uiPortFile(dir, ""), []byte(v), 0o644)
		if got := readUIPort(uiPortFile(dir, "")); got != 0 {
			t.Fatalf("%q -> %d", v, got)
		}
	}
	_ = os.WriteFile(uiPortFile(dir, ""), []byte(" 64266\r\n"), 0o644)
	if got := readUIPort(uiPortFile(dir, "")); got != 64266 {
		t.Fatalf("64266 -> %d", got)
	}
}

func TestUIPrefsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_800_000_000, 0)
	code, v := handleUIPrefs(dir, "main", http.MethodGet, nil, now)
	if code != 200 || len(v.(uiPrefsFile).Items) != 0 {
		t.Fatalf("vazio: %d %+v", code, v)
	}
	code, _ = handleUIPrefs(dir, "main", http.MethodPost, strings.NewReader(`{"items":{"bethstudio.limitMeter":"1"}}`), now)
	if code != 200 {
		t.Fatalf("post: %d", code)
	}
	_, v = handleUIPrefs(dir, "main", http.MethodGet, nil, now)
	f := v.(uiPrefsFile)
	if f.Items["bethstudio.limitMeter"] != "1" || f.At != now.Unix() {
		t.Fatalf("get: %+v", f)
	}
	// Uma página vazia não apaga a cópia boa.
	_, _ = handleUIPrefs(dir, "main", http.MethodPost, strings.NewReader(`{"items":{}}`), now)
	_, v = handleUIPrefs(dir, "main", http.MethodGet, nil, now)
	if v.(uiPrefsFile).Items["bethstudio.limitMeter"] != "1" {
		t.Fatal("cópia apagada por página vazia")
	}
	// Perfis separados.
	_, v = handleUIPrefs(dir, "db", http.MethodGet, nil, now)
	if len(v.(uiPrefsFile).Items) != 0 {
		t.Fatal("perfil db leu o main")
	}
}

func TestUIPrefsRejects(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	if code, _ := handleUIPrefs(dir, "main", http.MethodPost, strings.NewReader(`nada`), now); code != 400 {
		t.Fatalf("json ruim: %d", code)
	}
	if code, _ := handleUIPrefs(dir, "main", http.MethodPost, strings.NewReader(`{"items":{"":"x"}}`), now); code != 400 {
		t.Fatalf("chave vazia: %d", code)
	}
	if code, _ := handleUIPrefs(dir, "main", http.MethodDelete, nil, now); code != 405 {
		t.Fatalf("delete: %d", code)
	}
	for _, p := range []string{"", "../x", "MAIN", "abcdefghijklmn"} {
		if uiPrefsProfileRe.MatchString(p) {
			t.Fatalf("perfil %q aceito", p)
		}
	}
	s := &server{}
	w := &fakeRW{h: http.Header{}}
	r, _ := http.NewRequest(http.MethodGet, "/api/ui-prefs?p=main", nil)
	s.serveUIPrefs(w, r, "remoto")
	if w.code != http.StatusForbidden {
		t.Fatalf("remoto: %d", w.code)
	}
}

type fakeRW struct {
	h    http.Header
	code int
}

func (f *fakeRW) Header() http.Header         { return f.h }
func (f *fakeRW) Write(b []byte) (int, error) { return len(b), nil }
func (f *fakeRW) WriteHeader(c int)           { f.code = c }
