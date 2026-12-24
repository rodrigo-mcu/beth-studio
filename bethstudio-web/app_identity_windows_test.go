//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func makeShortcut(t *testing.T, lnk, target string) {
	t.Helper()
	ps := "$s=(New-Object -ComObject WScript.Shell).CreateShortcut('" + lnk + "'); $s.TargetPath='" + target + "'; $s.Save()"
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

// O atalho do Studio ganha o AppUserModelID (uma vez); atalho de outro programa não.
func TestStampShortcutAppID(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bethstudio-web.exe")
	other := filepath.Join(dir, "outro.exe")
	_ = os.WriteFile(exe, []byte("x"), 0o644)
	_ = os.WriteFile(other, []byte("x"), 0o644)
	lnk := filepath.Join(dir, "BethStudio.lnk")
	lnk2 := filepath.Join(dir, "Outro.lnk")
	makeShortcut(t, lnk, exe)
	makeShortcut(t, lnk2, other)
	if id, err := shortcutAppID(lnk); err != nil || id != "" {
		t.Fatalf("antes: %q %v", id, err)
	}
	ok, err := stampShortcutAppID(lnk, studioAppID, isStudioTarget)
	if err != nil || !ok {
		t.Fatalf("stamp: %v %v", ok, err)
	}
	if id, err := shortcutAppID(lnk); err != nil || id != studioAppID {
		t.Fatalf("depois: %q %v", id, err)
	}
	if ok, err := stampShortcutAppID(lnk, studioAppID, isStudioTarget); err != nil || ok {
		t.Fatalf("segunda vez não grava: %v %v", ok, err)
	}
	if ok, _ := stampShortcutAppID(lnk2, studioAppID, isStudioTarget); ok {
		t.Fatal("atalho de outro programa não pode ganhar o ID")
	}
	if id, _ := shortcutAppID(lnk2); id != "" {
		t.Fatalf("outro: %q", id)
	}
}

// Ler o atalho enquanto o Go troca goroutines de thread: sem prender a thread, o COM falhava às
// vezes ("CoInitialize não foi chamado", "Função incorreta"). Uma leitura por vez, como no Studio.
func TestShortcutAppIDKeepsThread(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bethstudio-web.exe")
	_ = os.WriteFile(exe, []byte("x"), 0o644)
	lnk := filepath.Join(dir, "BethStudio.lnk")
	makeShortcut(t, lnk, exe)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ { // só para o agendador ter com quem trocar
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					time.Sleep(time.Microsecond)
				}
			}
		}()
	}
	bad := 0
	for i := 0; i < 1500; i++ {
		done := make(chan error)
		go func() { // goroutine nova: pilha pequena
			_, err := shortcutAppID(lnk)
			done <- err
		}()
		if err := <-done; err != nil {
			bad++
			t.Logf("leitura %d: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()
	if bad > 0 {
		t.Fatalf("%d leituras falharam", bad)
	}
}

func TestRegisterAppIDKey(t *testing.T) {
	id := "BethStudio.Teste" + strings.ReplaceAll(t.Name(), "/", "")
	defer registry.DeleteKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+id)
	if err := registerAppIDKey(id, "Beth Studio", `C:\x\bethstudio.ico`); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+id, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	name, _, _ := k.GetStringValue("DisplayName")
	icon, _, _ := k.GetStringValue("IconUri")
	if name != "Beth Studio" || icon != `C:\x\bethstudio.ico` {
		t.Fatalf("%q %q", name, icon)
	}
	if len(studioIcon) < 1000 {
		t.Fatal("o ícone do Studio devia estar embutido")
	}
}
