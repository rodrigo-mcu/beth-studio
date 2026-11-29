//go:build windows

package main

import (
	"encoding/binary"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O servidor do shell de administrador roda dentro do teste (sem UAC): cria o
// cmd.exe num ConPTY e conversa pelos dois pipes, como faz com o cliente da aba.
// Prova que a tela chega e o teclado volta ao mesmo tempo (o defeito de
// 2026-11-29 era um pipe só, síncrono, travado entre leitura e escrita).
func TestAdminShellServerRelays(t *testing.T) {
	asRequireElevated = false
	t.Cleanup(func() { asRequireElevated = true })

	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")(A;;GA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name := `\\.\pipe\bethstudio-admin-` + randHex(16)
	mk := func(suffix string, dir uint32) windows.Handle {
		h, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(name+suffix), dir|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 64<<10, 64<<10, 0, sa)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	pipeOut := mk("-o", windows.PIPE_ACCESS_INBOUND)
	pipeIn := mk("-i", windows.PIPE_ACCESS_OUTBOUND)
	defer windows.CloseHandle(pipeOut)
	defer func() {
		if pipeIn != 0 {
			windows.CloseHandle(pipeIn)
		}
	}()

	secret := randHex(32)
	done := make(chan int, 1)
	go func() {
		done <- adminShellServe([]string{"--pipe", name, "--client-pid", strconv.Itoa(os.Getpid()), "--secret", secret,
			"--shell", "cmd", "--cwd", os.TempDir(), "--size", "100x30"})
	}()
	for _, p := range []windows.Handle{pipeOut, pipeIn} {
		if err := windows.ConnectNamedPipe(p, nil); err != nil && err != windows.ERROR_PIPE_CONNECTED {
			t.Fatal(err)
		}
	}
	pf, pin := handleFile{pipeOut}, handleFile{pipeIn}
	got := make([]byte, len(secret))
	if _, err := io.ReadFull(pf, got); err != nil || string(got) != secret {
		t.Fatalf("segredo: %q %v", got, err)
	}

	var mu sync.Mutex
	var screen strings.Builder
	exited := make(chan uint32, 1)
	go func() {
		for {
			typ, b, err := asReadFrame(pf)
			if err != nil {
				return
			}
			switch typ {
			case asData:
				mu.Lock()
				screen.Write(b)
				mu.Unlock()
			case asExit:
				exited <- binary.LittleEndian.Uint32(b)
				return
			}
		}
	}()
	wait := func(s string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			ok := strings.Contains(screen.String(), s)
			mu.Unlock()
			if ok {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("não apareceu %q na tela: %q", s, screen.String())
	}

	var wmu sync.Mutex
	wait(">") // o prompt do cmd
	if err := asWriteFrame(pin, &wmu, asData, []byte("echo beth-admin-ok\r")); err != nil {
		t.Fatal(err)
	}
	wait("beth-admin-ok\r\n")
	if err := asWriteFrame(pin, &wmu, asResize, []byte{120, 0, 40, 0}); err != nil {
		t.Fatal(err)
	}
	if err := asWriteFrame(pin, &wmu, asData, []byte("exit 7\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-exited:
		if code != 7 {
			t.Fatalf("código de saída: %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("o shell não saiu")
	}
	// como a aba ao sair: fecha a sua ponta, e o servidor termina
	windows.CloseHandle(pipeIn)
	pipeIn = 0
	if c := <-done; c != 0 {
		t.Fatalf("servidor: %d", c)
	}
}
