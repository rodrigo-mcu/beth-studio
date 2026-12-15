package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIAndSecretStore(t *testing.T) {
	enc, err := dpapiProtect([]byte("sk-teste-123456"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("sk-teste")) {
		t.Fatal("DPAPI output contains the plain key")
	}
	plain, err := dpapiUnprotect(enc)
	if err != nil || string(plain) != "sk-teste-123456" {
		t.Fatalf("roundtrip: %q %v", plain, err)
	}
	dir := withVoiceStores(t)
	if err := secrets.set("deepinfra", "chave-falsa-9876"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, secretsFile))
	if len(raw) == 0 || bytes.Contains(raw, []byte("chave-falsa")) {
		t.Fatal("secrets.dat must be encrypted")
	}
	s2 := &secretStore{}
	s2.load(dir)
	if k, src := s2.get("deepinfra", nil); k != "chave-falsa-9876" || src != "salva" {
		t.Fatalf("reload: %q %q", k, src)
	}
	t.Setenv("FAKE_GROQ_KEY_FOR_TEST", "env-key-0001")
	if k, src := s2.get("groq", []string{"FAKE_GROQ_KEY_FOR_TEST"}); k != "env-key-0001" || src != "env:FAKE_GROQ_KEY_FOR_TEST" {
		t.Fatalf("env fallback: %q %q", k, src)
	}
	if maskKey("chave-falsa-9876") != "••••9876" || maskKey("") != "" {
		t.Fatal("mask")
	}
	if err := secrets.set("deepinfra", "a\nb"); err == nil {
		t.Fatal("key with newline accepted")
	}
}
