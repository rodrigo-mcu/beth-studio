package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestPhoneFileSecret(t *testing.T) {
	for _, p := range []string{`C:\p\.env`, `C:\p\.env.local`, `C:\p\chave.pem`, `C:\u\.ssh\config`, `\\wsl.localhost\D\home\u\.aws\config`, `C:\p\senhas.txt`,
		`C:\p\my-password.md`, `C:\p\client_secret.json`, `C:\u\credenciais-apple\leia.txt`, `C:\p\token.json`, `C:\p\id_ed25519.pub`, `C:\u\.claude.json`,
		`C:\p\api-key.txt`, filepath.Join(dataDir(), "web-settings.json"), ``} {
		if !phoneFileSecret(p) {
			t.Errorf("%s deveria ficar no PC", p)
		}
	}
	for _, p := range []string{`A:\mnt\kingston\videos-divulgacao\eclusa-t3962\eclusa-t3962-em-pe.mp4`, `C:\p\design-tokens.css`, `C:\p\README.md`, `C:\p\teclado.pdf`, `C:\p\monkey.png`} {
		if phoneFileSecret(p) {
			t.Errorf("%s deveria abrir", p)
		}
	}
}

func TestPhoneFileCandidates(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("caminhos do Windows")
	}
	on := func() []string { return []string{"Debian"} }
	win := []commandDir{{root: `C:\proj`, source: "project"}, {root: `C:\Users\u`, source: "user"}}
	wsl := []commandDir{{root: `\\wsl.localhost\Debian\srv\app`, source: "project"}, {root: `\\wsl.localhost\Debian\home\u`, source: "user"}}
	for _, c := range []struct {
		raw  string
		dirs []commandDir
		want string
	}{
		{`A:\mnt\k\v.mp4`, wsl, `A:\mnt\k\v.mp4`},
		{`C:/x/v.mp4`, win, `C:\x\v.mp4`},
		{`/mnt/kingston/v.mp4`, wsl, `\\wsl.localhost\Debian\mnt\kingston\v.mp4`},
		{`/mnt/c/x/v.mp4`, wsl, `C:\x\v.mp4`},
		{`/c/x/v.mp4`, win, `C:\x\v.mp4`},
		{`docs/a.pdf`, win, `C:\proj\docs/a.pdf`},
		{`./a.pdf`, wsl, `\\wsl.localhost\Debian\srv\app\a.pdf`},
		{`~/a.pdf`, wsl, `\\wsl.localhost\Debian\home\u\a.pdf`},
		{`\\wsl$\Debian\a.pdf`, win, `\\wsl$\Debian\a.pdf`},
		{`\\wsl$\Parada\a.pdf`, win, ``},
		{`\\servidor\pasta\a.pdf`, win, ``}, // a rede mandaria a identificação do usuário
		{`//servidor/pasta/a.pdf`, wsl, ``},
		{`\\?\C:\x\a.pdf`, win, ``},
		{`https://site/a.pdf`, win, ``},
		{`a.txt:fluxo`, win, ``},
	} {
		got := phoneFileCandidates(c.raw, c.dirs, on)
		if (c.want == "") != (len(got) == 0) || (c.want != "" && got[0] != c.want) {
			t.Errorf("%s: %q, esperava %q", c.raw, got, c.want)
		}
	}
	if got := phoneFileCandidates(`C:\x\meu%20v.mp4`, win, on); len(got) != 2 || got[1] != `C:\x\meu v.mp4` {
		t.Errorf("%%20: %q", got)
	}
}

func TestPhoneFileUp(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "lab", "neuro")
	for _, p := range []string{"acesso/src/x.c", "acesso/chave.pem", "README.md", "lab/neuro/docs/a.md", "docs/a.md"} {
		f := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	dirs := []commandDir{{root: work, source: "project"}}
	none := func() []string { return nil }
	for _, c := range []struct{ raw, state, want string }{
		{"acesso/src/x.c", "ok", "acesso/src/x.c"}, // outro repositório, duas pastas acima
		{"docs/a.md", "ok", "lab/neuro/docs/a.md"}, // a pasta do terminal ganha
		{"README.md", "missing", ""},               // nome solto: seria outro arquivo
		{"acesso/../README.md", "missing", ""},     // nada de sair da pasta
		{"acesso/chave.pem", "blocked", ""},        // chave não sai nem por aqui
		{"acesso/nao-existe.md", "missing", ""},
	} {
		info, path := phoneFileLook(c.raw, dirs, none)
		want := ""
		if c.want != "" {
			want = filepath.Join(root, filepath.FromSlash(c.want))
		}
		if info.State != c.state || (want != "" && filepath.Clean(path) != want) || (want == "" && path != "") {
			t.Errorf("%s: %s %q, esperava %s %q", c.raw, info.State, path, c.state, want)
		}
	}
	if runtime.GOOS == "windows" {
		got := phoneFileUp(`\\wsl.localhost\Debian\repo\lab`, "a/b.c")
		if len(got) != 2 || got[1] != `\\wsl.localhost\Debian\a/b.c` {
			t.Errorf("raiz do WSL: %q", got)
		}
	}
}

// Percurso inteiro: só o que o agente citou, com senha, com Range, sem arquivo de chave.
func TestPhoneFilesServe(t *testing.T) {
	tok := withPhoneSession(t)
	dir := t.TempDir()
	put := func(n, body string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	video, key, user, hidden := put("v.mp4", "0123456789"), put("chave.pem", "x"), put("pessoa.txt", "x"), put("calado.txt", "x")
	gone := filepath.Join(dir, "sumiu.pdf")
	h := newHub(false)
	h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	h.chat.readers[1] = &chatReader{pane: 1, tail: &claudeTail{items: []chatItem{
		{Kind: "user", Text: "abre " + user},
		{Kind: "assistant", Blocks: []chatBlock{{Kind: "text", Text: "- `" + video + "`\n- " + key + "\n- " + gone}, {Kind: "tool", Result: hidden}}},
	}}}
	srv := &server{hub: h}
	ask := func(cookie string, pane int, paths ...string) (int, []phoneFileInfo) {
		b, _ := json.Marshal(map[string]any{"pane": pane, "paths": paths})
		rec := phoneChatPost(srv, "/api/phone/chat/files", string(b), cookie)
		var out struct{ Files []phoneFileInfo }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Files
	}
	if code, _ := ask("", 1, video); code != http.StatusUnauthorized {
		t.Fatalf("sem senha: %d", code)
	}
	_, f := ask(tok, 1, video, key, user, hidden, gone)
	if len(f) != 5 || f[0].State != "ok" || f[0].Kind != "video" || f[0].Size != 10 || f[0].ID == "" {
		t.Fatalf("vídeo: %+v", f)
	}
	for i, st := range []string{"ok", "blocked", "missing", "missing", "missing"} {
		if f[i].State != st || (i > 0 && f[i].ID != "") {
			t.Errorf("%s: %+v, esperava %s", f[i].Raw, f[i], st)
		}
	}
	if _, g := ask(tok, 2, video); g[0].State != "missing" {
		t.Fatalf("outro terminal: %+v", g)
	}
	get := func(url, cookie, rng string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: phoneCookie, Value: cookie})
		}
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		rec := httptest.NewRecorder()
		srv.servePhonePublic(rec, r)
		return rec
	}
	url := "/api/phone/file/" + f[0].ID
	if rec := get(url, "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("arquivo sem senha: %d", rec.Code)
	}
	rec := get(url, tok, "bytes=2-4")
	if b, _ := io.ReadAll(rec.Body); rec.Code != http.StatusPartialContent || string(b) != "234" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("range: %d %q %v", rec.Code, b, rec.Header())
	}
	if d := get(url+"?download=1", tok, "").Header().Get("Content-Disposition"); !strings.HasPrefix(d, "attachment") {
		t.Fatalf("download: %q", d)
	}
	for _, u := range []string{"/api/phone/file/" + strings.Repeat("a", 40), "/api/phone/file/", "/api/phone/file/../../x"} {
		if rec := get(u, tok, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", u, rec.Code)
		}
	}
}

// No Windows o registro pode marcar .mjs como text/plain; com nosniff o leitor de PDF não abriria.
func TestPhoneStaticMJS(t *testing.T) {
	h := http.FileServer(http.FS(fstest.MapFS{"assets/pdf.worker.mjs": {Data: []byte("export{}")}}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/assets/pdf.worker.mjs", nil))
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Fatalf("Content-Type %q", ct)
	}
}
