//go:build darwin

package main

// claude_accounts_vault_darwin.go — no Mac o token de cada conta Claude fica no
// Keychain do usuário (item genérico, serviço caKeychainService). O token entra
// pelo stdin do `security -i`, nunca na linha de comando.

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

const caKeychainService = "Beth Studio - conta Claude"

type caKeychainVault struct{}

func newCAVault() caVault { return caKeychainVault{} }

func (caKeychainVault) Name() string { return "Keychain do macOS" }

func (caKeychainVault) Get(id string) (string, error) {
	out, err := exec.Command("security", "find-generic-password", "-s", caKeychainService, "-a", id, "-w").Output()
	if err != nil {
		return "", errors.New("token não encontrado no Keychain")
	}
	return strings.TrimSpace(string(out)), nil
}

func (caKeychainVault) Set(id, tok string) error {
	if strings.ContainsAny(tok, "\"\\\r\n") {
		return errors.New("token inválido")
	}
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader("add-generic-password -U -s \"" + caKeychainService + "\" -a " + id + " -w \"" + tok + "\"\n")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil || errb.Len() > 0 {
		return errors.New("o Keychain recusou gravar o token")
	}
	return nil
}

func (caKeychainVault) Delete(id string) error {
	_ = exec.Command("security", "delete-generic-password", "-s", caKeychainService, "-a", id).Run()
	return nil
}
