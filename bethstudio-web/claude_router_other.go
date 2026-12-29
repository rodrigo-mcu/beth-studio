//go:build !windows

package main

// O Router no Mac e no Linux: o mesmo programa e os mesmos arquivos do Windows. Não há WSL nem
// regra de firewall, porque ele só escuta em 127.0.0.1. O token fica num arquivo 0600 do perfil,
// lido pelo apiKeyHelper com cat, como as chaves dos provedores no modo direto.

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
)

const rtrSupported = runtime.GOOS == "darwin" || runtime.GOOS == "linux"

// rtrSpawn inicia o Router numa sessão própria: fechar ou reiniciar o Studio não o derruba (no
// Linux, o serviço usa KillMode=process, como para o host). Trocável nos testes.
var rtrSpawn = func(tool string) error {
	c := exec.Command(tool, rtrFlag)
	c.Dir = dataDir()
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("não consegui iniciar o %s: %w", filepath.Base(tool), err)
	}
	go func() { _ = c.Wait() }()
	return nil
}

var rtrWSLIP = func() string { return "" }

func rtrFirewallScript(int) string { return "" }

var rtrFirewallOK = func(int) bool { return false }
