package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestServerTokenIsKept(t *testing.T) {
	dir := t.TempDir()
	a := serverToken(dir)
	if !validServerToken(a) {
		t.Fatalf("token inválido: %q", a)
	}
	if b := serverToken(dir); b != a {
		t.Fatal("o token mudou entre duas aberturas")
	}
	p := filepath.Join(dir, serverTokenFile)
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Fatalf("permissão do token: %v", st.Mode().Perm())
		}
	}
	// arquivo estragado: troca por um novo
	_ = os.WriteFile(p, []byte("lixo\n"), 0o600)
	if c := serverToken(dir); c == a || !validServerToken(c) {
		t.Fatalf("token estragado não foi trocado: %q", c)
	}
}

func TestServerURLFile(t *testing.T) {
	dir := t.TempDir()
	url := "http://127.0.0.1:47830/?t=" + strings.Repeat("0", 48) // valor falso
	p, err := writeServerURL(dir, url)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.TrimSpace(string(b)) != url {
		t.Fatalf("conteúdo: %q", b)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Fatalf("permissão: %v", st.Mode().Perm())
		}
	}
	removeServerURL(dir)
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("o arquivo do endereço ficou")
	}
}
