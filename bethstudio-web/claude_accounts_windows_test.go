//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ConPTY de verdade: um processo que sai sem link (o `claude setup-token` da
// 2ª vez no bug de 16/12) tem de virar erro com o código de saída, e não ficar
// parado em "starting" (o ConPTY não dá fim de leitura quando o processo sai).
func TestClaudeLoginConPTYEarlyExit(t *testing.T) {
	caTestSetup(t)
	old, oldPath := caStartPTY, caClaudePath
	caStartPTY = startCAPTY
	t.Cleanup(func() { caStartPTY, caClaudePath = old, oldPath })
	// um .cmd no lugar do claude (recebe "setup-token" e ignora)
	dir := t.TempDir()
	script := filepath.Join(dir, "falso.cmd")
	if err := os.WriteFile(script, []byte("@echo off\r\necho Opening browser to sign in...\r\necho Error: falha falsa\r\nexit /b 7\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	caClaudePath = func() string { return script }
	if _, err := caLoginStart("x"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var v *caLoginView
	for time.Now().Before(deadline) {
		if v = caLoginCurrent(); v != nil && v.State != "starting" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if v == nil || v.State != "error" {
		t.Fatalf("estado: %+v", v)
	}
	if !strings.Contains(v.Error, "código de saída 7") {
		t.Fatalf("erro: %q", v.Error)
	}
	if !strings.Contains(strings.Join(v.Tail, "\n"), "Error: falha falsa") {
		t.Fatalf("últimas linhas: %q", v.Tail)
	}
}
