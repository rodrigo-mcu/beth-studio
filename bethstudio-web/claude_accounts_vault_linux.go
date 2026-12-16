//go:build linux

package main

// claude_accounts_vault_linux.go — no Linux o token de cada conta Claude vai
// para o chaveiro da sessão (libsecret, pelo `secret-tool`, com o token no
// stdin). Sem secret-tool ou sem chaveiro (servidor sem sessão gráfica), fica no
// cofre do Studio, um arquivo 0600.

import (
	"errors"
	"os/exec"
	"strings"
)

const caSecretService = "bethstudio-claude-account"

type caLinuxVault struct{}

func newCAVault() caVault { return caLinuxVault{} }

func caHasSecretTool() bool { _, err := exec.LookPath("secret-tool"); return err == nil }

func (caLinuxVault) Name() string {
	if caHasSecretTool() {
		return "chaveiro do sistema (libsecret), ou arquivo 0600 sem ele"
	}
	return "arquivo protegido (0600)"
}

func (caLinuxVault) Get(id string) (string, error) {
	if caHasSecretTool() {
		if out, err := exec.Command("secret-tool", "lookup", "service", caSecretService, "account", id).Output(); err == nil {
			if t := strings.TrimSpace(string(out)); t != "" {
				return t, nil
			}
		}
	}
	return caSecretsVault{}.Get(id)
}

func (caLinuxVault) Set(id, tok string) error {
	if caHasSecretTool() {
		cmd := exec.Command("secret-tool", "store", "--label=Beth Studio - conta Claude", "service", caSecretService, "account", id)
		cmd.Stdin = strings.NewReader(tok)
		if cmd.Run() == nil {
			return nil
		}
	}
	if err := (caSecretsVault{}).Set(id, tok); err != nil {
		return errors.New("não consegui gravar o token")
	}
	return nil
}

func (caLinuxVault) Delete(id string) error {
	if caHasSecretTool() {
		_ = exec.Command("secret-tool", "clear", "service", caSecretService, "account", id).Run()
	}
	return caSecretsVault{}.Delete(id)
}
