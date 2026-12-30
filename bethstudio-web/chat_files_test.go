package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestChatFilePath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("caminhos do Windows")
	}
	asked := 0
	on := func() []string { asked++; return []string{"Debian"} }
	for _, c := range []struct {
		raw, kind string
		err       error
	}{
		{`C:\Minha pasta\nota 1.pdf`, "pdf", nil},
		{`C:/x/a.PNG`, "image", nil},
		{`\\wsl.localhost\Debian\mnt\kingston\a.pdf`, "pdf", nil},
		{`\\wsl$\debian\home\u\v.mp4`, "video", nil},
		{`\\wsl.localhost\Parada\a.pdf`, "", errChatFileWSL},
		{`\\servidor\pasta\a.pdf`, "", errChatFileNetwork},
		{`\\wsl.localhost.mal.com\p\a.pdf`, "", errChatFileNetwork},
		{`\\wsl.localhost@80\p\a.pdf`, "", errChatFileNetwork},
		{`\\?\C:\x\a.pdf`, "", errChatFileNetwork},
		{`\\.\C:\x\a.pdf`, "", errChatFileNetwork},
		{`C:\x\virus.exe:a.pdf`, "", errChatFileNetwork},
		{`C:\x\a.exe`, "", errChatFileType},
		{`C:\x\a.pdf.lnk`, "", errChatFileType},
		{`C:\x\a.html`, "", errChatFileType},
		{`C:\x\a.ps1`, "", errChatFileType},
		{`C:\x\a.pdf.`, "", errChatFileType},
		{`C:\x\a.txt`, "", errChatFileType},
	} {
		_, kind, err := chatFilePath(c.raw, on)
		if kind != c.kind || err != c.err {
			t.Errorf("%s: %q %v, esperava %q %v", c.raw, kind, err, c.kind, c.err)
		}
	}
	for _, raw := range []string{`C:\a\..\x.pdf`, `x.pdf`, `http://site/x.pdf`, `file:///C:/x.pdf`, "C:\\a\x00.pdf", ""} {
		if p, _, err := chatFilePath(raw, on); err == nil {
			t.Errorf("%q passou: %s", raw, p)
		}
	}
	asked = 0
	_, _, _ = chatFilePath(`C:\x\a.pdf`, on)
	if asked != 0 {
		t.Error("arquivo do Windows não precisa perguntar pelo WSL")
	}
}

func TestChatMediaContent(t *testing.T) {
	for _, c := range []struct {
		kind, name, head string
		want             bool
	}{
		{"pdf", "a.pdf", "%PDF-1.7\n", true},
		{"pdf", "a.pdf", "MZ\x90\x00programa", false},
		{"pdf", "a.pdf", "<html>", false},
		{"image", "a.png", "\x89PNG\r\n\x1a\n0000", true},
		{"image", "a.jpg", "\xff\xd8\xff\xe0", true},
		{"image", "a.png", "<svg onload=x>", false},
		{"image", "a.svg", "<?xml version='1.0'?><svg>", true},
		{"image", "a.svg", "texto", false},
		{"video", "a.mp4", "\x00\x00\x00\x20ftypisom0000", true},
		{"video", "a.mkv", "\x1a\x45\xdf\xa3resto", true},
		{"video", "a.avi", "RIFF\x00\x00\x00\x00AVI LIST", true},
		{"audio", "a.wav", "RIFF\x00\x00\x00\x00WAVEfmt ", true},
		{"audio", "a.mp3", "ID3\x04", true},
		{"audio", "a.mp3", "\xff\xfb\x90\x00", true},
		{"audio", "a.opus", "OggS", true},
		{"video", "a.mp4", "MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00", false},
		{"video", "a.mp4", "oi", false},
	} {
		if got := chatMediaContent(c.kind, c.name, []byte(c.head)); got != c.want {
			t.Errorf("%s %q: %v", c.name, c.head, got)
		}
	}
}

func TestChatFilesServe(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pdf, fake, empty, img := put("nota 1.pdf", "%PDF-1.7 x"), put("falso.pdf", "MZ programa"), put("vazio.pdf", ""), put("qr.png", "\x89PNG\r\n\x1a\n0")
	gone := filepath.Join(dir, "sumiu.pdf")
	if err := os.Mkdir(filepath.Join(dir, "pasta.pdf"), 0o700); err != nil {
		t.Fatal(err)
	}
	var opened []string
	was := launchLocalFileDefault
	launchLocalFileDefault = func(p string) error { opened = append(opened, p); return nil }
	defer func() { launchLocalFileDefault = was }()

	h := newHub(false)
	paths, _ := fakePaths(nil, nil)
	h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, paths: paths, now: time.Now, logf: func(string, ...any) {}})
	srv := &server{hub: h}
	post := func(path, ctype string, body any, remote string) (int, map[string]json.RawMessage) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", ctype)
		w := httptest.NewRecorder()
		srv.serveChat(w, r, remote)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	const js = "application/json"
	asks := []chatFileAsk{{"a", []string{gone, pdf}}, {"b", []string{fake}}, {"c", []string{empty}}, {"d", []string{img}}, {"e", []string{gone}}, {"f", nil}, {"g", []string{filepath.Join(dir, "pasta.pdf")}}}
	code, out := post("/api/chat/files", js, map[string]any{"files": asks}, "")
	var got []chatFileInfo
	if err := json.Unmarshal(out["files"], &got); err != nil || code != http.StatusOK || len(got) != len(asks) {
		t.Fatal(code, err, got)
	}
	if got[0].Path != pdf || got[0].Kind != "pdf" || got[0].Name != "nota 1.pdf" || got[0].Size != 10 || got[3].Kind != "image" {
		t.Errorf("%+v", got)
	}
	for i, want := range []error{nil, errChatFileContent, errChatFileEmpty, nil, errChatFileMissing, errChatFileMissing, errChatFileMissing} {
		msg, state := "", "ok"
		if want != nil {
			msg, state = want.Error(), "missing"
		}
		if got[i].Raw != asks[i].Raw || got[i].State != state || got[i].Error != msg {
			t.Errorf("%s: %+v, esperava %q", asks[i].Raw, got[i], msg)
		}
	}

	for _, c := range []struct {
		path string
		code int
	}{{pdf, 200}, {fake, 404}, {gone, 404}, {img, 403}, {put("x.bat", "echo"), 404}, {`\\servidor\p\a.pdf`, 404}} {
		if code, out := post("/api/chat/files/open", js, map[string]string{"path": c.path}, ""); code != c.code || (code != 200 && len(out["error"]) == 0) {
			t.Errorf("abrir %s: %d %s", c.path, code, out["error"])
		}
	}
	if len(opened) != 1 || opened[0] != pdf {
		t.Errorf("abriu %q", opened)
	}
	if code, _ := post("/api/chat/files/open", "text/plain", map[string]string{"path": pdf}, ""); code != 400 {
		t.Error("formulário de outra página:", code)
	}
	if code, _ := post("/api/chat/files", js, map[string]any{"files": asks}, "chave"); code != 403 {
		t.Error("Studio remoto:", code)
	}
}

// WSL que não responde: a resposta sai no prazo e diz por quê.
func TestChatFilesSlow(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("caminhos do Windows")
	}
	was := chatFileWait
	chatFileWait = 50 * time.Millisecond
	defer func() { chatFileWait = was }()
	hold := make(chan struct{})
	defer close(hold)
	got := chatFilesLook([]chatFileAsk{{"a", []string{`\\wsl.localhost\Debian\a.pdf`}}}, func() []string { <-hold; return nil })
	if got[0].State != "missing" || got[0].Error != errChatFileSlow.Error() {
		t.Errorf("%+v", got)
	}
}
