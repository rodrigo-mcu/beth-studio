//go:build windows

package main

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestAdminShellFrames(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	if err := asWriteFrame(&buf, &mu, asData, []byte("dir\r")); err != nil {
		t.Fatal(err)
	}
	if err := asWriteFrame(&buf, &mu, asResize, []byte{120, 0, 30, 0}); err != nil {
		t.Fatal(err)
	}
	typ, b, err := asReadFrame(&buf)
	if err != nil || typ != asData || string(b) != "dir\r" {
		t.Fatalf("dados: %d %q %v", typ, b, err)
	}
	typ, b, err = asReadFrame(&buf)
	if err != nil || typ != asResize || len(b) != 4 {
		t.Fatalf("tamanho: %d %v %v", typ, b, err)
	}
	if _, _, err := asReadFrame(bytes.NewReader([]byte{1, 0, 0, 0, 0x10})); err == nil {
		t.Fatal("quadro gigante devia falhar")
	}
}

func TestAdminShellOnlyKnownShells(t *testing.T) {
	s := &server{}
	for id, want := range map[string]int{"powershell": 200, "cmd": 200, "wsl": 400, "bash%3B%20calc": 400} {
		w := httptest.NewRecorder()
		s.serveAdminShell(w, httptest.NewRequest("GET", "/api/admin-shell?shell="+id, nil))
		if w.Code != want && !(want == 200 && w.Code == 500) { // 500: sem bethstudio-tool.exe ao lado do teste
			t.Errorf("%s: %d", id, w.Code)
		}
		if w.Code == 200 && !strings.Contains(w.Body.String(), "--admin-shell") {
			t.Errorf("%s: %s", id, w.Body.String())
		}
	}
	if _, err := adminShellPath("notepad"); err == nil {
		t.Fatal("só shells conhecidos")
	}
}
