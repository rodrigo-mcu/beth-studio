//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPonteMuseLookupRenomeiaDepoisDoInicio(t *testing.T) {
	old := ponteMuseName
	nome := "sprint-dois"
	var visto ponteNameReq
	ponteMuseName = func(r ponteNameReq) string {
		visto = r
		return nome
	}
	t.Cleanup(func() { ponteMuseName = old })

	h := newPonteHub()
	a, err := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 7})
	if err != nil || a.Name != "muse-mobi-server" {
		t.Fatalf("início: %+v %v", a, err)
	}
	h.refreshNames(true)
	if visto.Tool != "muse" || visto.PID != 7 || visto.ID != a.ID {
		t.Fatalf("pedido: %+v", visto)
	}
	got := agentByID(h, a.ID)
	if got.Name != "sprint-dois" || !got.hasAliasLocked("muse-mobi-server") {
		t.Fatalf("depois do nome da sessão: %q apelidos %v", got.Name, got.Aliases)
	}

	nome = "muse-video-ia"
	h.refreshNames(true)
	got = agentByID(h, a.ID)
	if got.Name != "muse-video-ia" || !got.hasAliasLocked("sprint-dois") || !got.hasAliasLocked("muse-mobi-server") {
		t.Fatalf("segundo nome: %q apelidos %v", got.Name, got.Aliases)
	}

	nome = ""
	h.refreshNames(true)
	if n := agentByID(h, a.ID).Name; n != "muse-video-ia" {
		t.Fatalf("nome sumiu: %q", n)
	}

	again, _ := h.join(ponteJoin{ID: a.ID, Name: "muse-mobi-server", Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 7})
	if again.Name != "muse-video-ia" {
		t.Fatalf("servidor antigo desfez: %q", again.Name)
	}
}

func TestPonteReadMuseIndex(t *testing.T) {
	dir := t.TempDir()
	path := dir + `\session-index.db`
	db, err := openSQLite(DBConnConfig{File: path, CreateFile: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`create table sessions (session_id text, session_name text, logged_session_name text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`insert into sessions (session_id, session_name, logged_session_name) values (?, ?, ?), (?, ?, ?)`,
		"01a24e4d-teste", nil, "sprint-dois", "01a24e4d-auto", nil, "aqua-carina"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	auth := ponteMuseAuthorityPath(path)
	if err := os.MkdirAll(filepath.Dir(auth), 0o755); err != nil {
		t.Fatal(err)
	}
	adb, err := openSQLite(DBConnConfig{File: auth, CreateFile: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec(`create table session_name_operations_v2 (session_id text, source text, state text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec(`insert into session_name_operations_v2 (session_id, source, state) values (?, ?, ?), (?, ?, ?), (?, ?, ?)`,
		"01a24e4d-teste", "automatic", "committed",
		"01a24e4d-teste", "user", "committed",
		"01a24e4d-auto", "automatic", "committed"); err != nil {
		t.Fatal(err)
	}
	if err := adb.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := ponteReadMuseIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	_, auto := m["01a24e4d-auto"]
	if m["01a24e4d-teste"] != "sprint-dois" || auto || len(m) != 1 {
		t.Fatalf("índice: %#v", m)
	}
}

func TestPonteMuseDBPathELinhas(t *testing.T) {
	if got := ponteMuseDBPath(map[string]string{"HOME": "/home/rodrigo"}); got != "/home/rodrigo/.local/share/muse/session-index.db" {
		t.Fatalf("home: %q", got)
	}
	if got := ponteMuseDBPath(map[string]string{"XDG_DATA_HOME": "/tmp/dados", "HOME": "/home/rodrigo"}); got != "/tmp/dados/muse/session-index.db" {
		t.Fatalf("xdg: %q", got)
	}
	if ponteSafeMuseDB("/home/rodrigo/.local/share/muse/session-index.db") != true {
		t.Fatal("caminho bom")
	}
	if ponteSafeMuseDB("/home/rodrigo/.local/share/muse/../session-index.db") || ponteSafeMuseDB("/etc/passwd") {
		t.Fatal("caminho ruim")
	}
	env := ponteParseEnviron([]byte("MUSE_SESSION_ID=abc\x00HOME=/home/rodrigo\x00OUTRO=1\x00"))
	if env["MUSE_SESSION_ID"] != "abc" || env["HOME"] != "/home/rodrigo" || env["OUTRO"] != "1" {
		t.Fatalf("environ: %#v", env)
	}
	lines := ponteParseMuseLines([]byte("01a24e4d-teste\tsprint-dois\n\nsem-tab\n"))
	if lines["01a24e4d-teste"] != "sprint-dois" || len(lines) != 1 {
		t.Fatalf("linhas: %#v", lines)
	}
	if ponteFilterMuseEnv(env)["OUTRO"] != "" {
		t.Fatal("filtro")
	}
	if strings.TrimSpace(ponteFilterMuseEnv(nil)["HOME"]) != "" {
		t.Fatal("nil")
	}
}
