package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHostExitMeaning(t *testing.T) {
	for code, want := range map[uint32]string{
		0: "normal", 1: "TerminateProcess", 0xC0000005: "violação", 0xC0000409: "Rust",
		0xC000012D: "memória virtual", 0xC0000142: "DLL", 0x1234: "desconhecido",
	} {
		if got := hostExitMeaning(code); !strings.Contains(got, want) {
			t.Errorf("0x%X: %q sem %q", code, got, want)
		}
	}
}

func TestHostExitLine(t *testing.T) {
	st := hostExitState{OK: true, Procs: 690, Consoles: 139, CommitUsed: 60 << 30, CommitLimit: 80 << 30, RAMAvail: 2 << 30, RAMTotal: 16 << 30}
	got := hostExitLine(17588, 0xC0000142, time.Date(2026, 11, 30, 13, 16, 19, 0, time.Local), st)
	for _, w := range []string{"pid 17588", "0xC0000142", "690 processos", "139 consoles", "commit", "75%", "RAM livre"} {
		if !strings.Contains(got, w) {
			t.Errorf("linha sem %q: %s", w, got)
		}
	}
}

// processo falso: este mesmo binário de teste, que espera o stdin fechar e sai com 7.
func TestHostExitHelperProcess(t *testing.T) {
	if os.Getenv("BETHSTUDIO_TEST_FAKE_HOST") != "1" {
		return
	}
	buf := make([]byte, 1)
	_, _ = os.Stdin.Read(buf)
	os.Exit(7)
}

func TestHostWatchLogsExitCodeOfFakeProcess(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=TestHostExitHelperProcess")
	cmd.Env = append(os.Environ(), "BETHSTUDIO_TEST_FAKE_HOST=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }() // só o processo que o teste criou
	pid := uint32(cmd.Process.Pid)

	var mu sync.Mutex
	var lines []string
	w := &hostWatch{wait: waitProcessExit, logf: func(s string) { mu.Lock(); lines = append(lines, s); mu.Unlock() },
		state: func() hostExitState { return hostExitState{OK: true, Procs: 5} }, pidFile: func() uint32 { return pid }}
	w.ensure()
	w.ensure() // o mesmo pid não ganha segundo vigia
	time.Sleep(200 * time.Millisecond)
	_ = in.Close()
	_ = cmd.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(lines)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 1 || !strings.Contains(lines[0], "0x00000007") || !strings.Contains(lines[0], "5 processos") {
		t.Fatalf("linhas: %q", lines)
	}
}

func TestOpenHostStderrRotates(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "host-stderr.log")
	if err := os.WriteFile(p, make([]byte, hostStderrMax+1), 0o644); err != nil {
		t.Fatal(err)
	}
	f := openHostStderr(dir)
	if f == nil {
		t.Fatal("não abriu")
	}
	_, _ = f.WriteString("panic: x\n")
	f.Close()
	if st, err := os.Stat(filepath.Join(dir, "host-stderr.1.log")); err != nil || st.Size() <= hostStderrMax {
		t.Fatalf("sem rotação: %v", err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "panic: x") || len(b) > 4096 {
		t.Fatalf("log novo: %q", b)
	}
}
