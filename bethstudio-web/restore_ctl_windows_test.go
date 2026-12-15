//go:build windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// O canal de verdade (named pipe): pedido, progresso, fim; o servidor lê o PID de quem
// pediu do sistema; um segundo Studio com o mesmo nome não divide o canal.
func TestCtlPipeRoundTrip(t *testing.T) {
	t.Setenv("BETHSTUDIO_DATA_DIR", t.TempDir())
	old := ctlTrustServer
	ctlTrustServer = func(string) bool { return true } // o servidor aqui é o próprio teste
	defer func() { ctlTrustServer = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	peers := make(chan ctlPeer, 4)
	serve := func(rw io.ReadWriter, p ctlPeer) {
		peers <- p
		line, _ := bufio.NewReader(rw).ReadBytes('\n')
		var req ctlReq
		_ = json.Unmarshal(line, &req)
		enc := json.NewEncoder(rw)
		_ = enc.Encode(ctlMsg{Msg: "recebi " + req.Op})
		_ = enc.Encode(ctlMsg{Fim: true, OK: true, Dados: json.RawMessage(`[]`)})
	}
	if err := ctlListen(ctx, serve); err != nil {
		t.Fatal(err)
	}
	if err := ctlListen(ctx, serve); err == nil {
		t.Fatal("o mesmo nome não pode ser criado duas vezes (FILE_FLAG_FIRST_PIPE_INSTANCE)")
	}
	for i := 0; i < 2; i++ { // mais de uma conexão seguida
		c, err := ctlDial()
		if err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		code := ctlRun(c, ctlReq{Op: "nomes"}, true, &out, &errb)
		c.Close()
		if code != 0 || !strings.Contains(errb.String(), "recebi nomes") || strings.TrimSpace(out.String()) != "[]" {
			t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
		}
		if p := <-peers; p.PID != os.Getpid() || !strings.HasSuffix(strings.ToLower(p.Exe), ".exe") {
			t.Fatalf("quem pediu: %+v", p)
		}
	}
}

// Sem Studio: erro claro (e nenhum outro canal é tentado).
func TestCtlDialNoStudio(t *testing.T) {
	t.Setenv("BETHSTUDIO_DATA_DIR", t.TempDir())
	if _, err := ctlDial(); err != errCtlNoStudio {
		t.Fatalf("err=%v", err)
	}
}

// O cliente recusa um canal servido por um programa que não é o Beth Studio.
func TestCtlDialRefusesUnknownServer(t *testing.T) {
	t.Setenv("BETHSTUDIO_DATA_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := ctlListen(ctx, func(io.ReadWriter, ctlPeer) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := ctlDial(); err == nil || !strings.Contains(err.Error(), "não é o Beth Studio") {
		t.Fatalf("err=%v", err)
	}
}

func TestCtlTrustServerNames(t *testing.T) {
	for img, want := range map[string]bool{
		`C:\Users\Public\BethStudio\bethstudio-web.exe`:                true,
		`C:\Users\Public\BethStudio\bethstudio-web.1796909520.running`: true,
		`C:\x\bethstudio-web.exe.old`:                                  true,
		`C:\x\bethstudio-web.test.exe`:                                 false,
		`C:\x\bethstudio-tool.exe`:                                     false,
		`C:\x\evil.exe`:                                                false,
	} {
		if ctlTrustServer(img) != want {
			t.Errorf("%s: %v", img, !want)
		}
	}
}
