//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// Um arquivo aberto sem FILE_SHARE_DELETE (como um exe em execução) não pode
// ser apagado: a limpeza conta como "em uso", não falha e não mexe nele.
func TestCleanStaleCopiesSkipsLockedFile(t *testing.T) {
	dir := t.TempDir()
	locked := filepath.Join(dir, "bethstudio-web.exe.1795989514.running")
	free := filepath.Join(dir, "bethstudio.exe.1795989515.running")
	for _, p := range []string{locked, free} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	name, _ := windows.UTF16PtrFromString(locked)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}

	removed, kept := cleanStaleCopies(dir)
	if removed != 1 || kept != 1 {
		windows.CloseHandle(h)
		t.Fatalf("removed=%d kept=%d, quero 1 e 1", removed, kept)
	}
	if _, err := os.Stat(locked); err != nil {
		t.Fatalf("o arquivo em uso sumiu: %v", err)
	}
	if _, err := os.Stat(free); !os.IsNotExist(err) {
		t.Fatalf("o arquivo livre ficou: %v", err)
	}

	windows.CloseHandle(h)
	if removed, kept := cleanStaleCopies(dir); removed != 1 || kept != 0 {
		t.Fatalf("depois de soltar: removed=%d kept=%d", removed, kept)
	}
}
