package main

// ponte_wsl_native.go — ponte v2: o programa Linux da ponte instalado no WSL
// em ~/.local/bin/bethstudio-ponte e os registros (Claude, hook do Claude,
// Codex, Grok, Cursor) chamando esse caminho direto, com argumentos literais:
// sem `sh -c`, sem `$`, sem o bethstudio-tool.exe do Windows pelo interop.
// Desenho: docs/superpowers/specs/2026-12-03-ponte-v2-design.md, seção 1.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ponteInstallerName: o instalador, na pasta de dados do Studio (como o lançador).
const ponteInstallerName = "bethstudio-ponte-install.sh"

// ponteWSLBinHint: o caminho do programa para quem registra à mão.
const ponteWSLBinHint = "~/.local/bin/" + ponteLinuxBinName

// ponteLinuxInstaller: copia o programa Linux da ponte (que fica ao lado do
// Studio, no /mnt/c) para ~/.local/bin/bethstudio-ponte só se mudou, com um
// nome temporário e `mv` (quem roda a versão velha continua com o arquivo
// velho), e grava ~/.config/bethstudio/ponte.conf (onde está a pasta de dados
// do Studio) e a cópia do ponte-wsl.json com permissão 600. Roda com
// `wsl.exe --exec sh <este arquivo> <programa> <pasta de dados>`: os $ daqui
// são do sh que lê o arquivo, nunca de um shell no caminho.
const ponteLinuxInstaller = `#!/bin/sh
# Beth Studio: instala o programa Linux da ponte de agentes (gravado pelo
# Studio; não edite: ele é regravado).
# Uso: sh <este arquivo> <programa no /mnt/c> <pasta de dados do Studio no /mnt/c>
set -e
src=$1
dir=$2
[ -f "$src" ] || { echo "programa da ponte não encontrado: $src" >&2; exit 4; }
bin=$HOME/.local/bin
conf=${XDG_CONFIG_HOME:-$HOME/.config}/bethstudio
mkdir -p "$bin" "$conf"
chmod 700 "$conf"
dst=$bin/bethstudio-ponte
new=$(sha256sum < "$src" | cut -c1-64)
old=
if [ -f "$dst" ]; then old=$(sha256sum < "$dst" | cut -c1-64); fi
if [ "$new" != "$old" ]; then
  cp "$src" "$dst.new.$$"
  chmod 755 "$dst.new.$$"
  mv -f "$dst.new.$$" "$dst"
  echo "Programa da ponte instalado: $dst"
fi
umask 077
printf 'dir=%s\n' "$dir" > "$conf/ponte.conf.tmp"
mv -f "$conf/ponte.conf.tmp" "$conf/ponte.conf"
if [ -f "$dir/ponte-wsl.json" ]; then
  cp "$dir/ponte-wsl.json" "$conf/ponte-wsl.json.tmp"
  chmod 600 "$conf/ponte-wsl.json.tmp"
  mv -f "$conf/ponte-wsl.json.tmp" "$conf/ponte-wsl.json"
fi
echo "BETHSTUDIO_PONTE_BIN=$dst"
`

// ponteWriteInstaller grava o instalador em dir (só se mudou; LF).
func ponteWriteInstaller(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("pasta de dados vazia")
	}
	p := filepath.Join(dir, ponteInstallerName)
	if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, []byte(ponteLinuxInstaller)) {
		return p, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(ponteLinuxInstaller), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return p, nil
}

// ponteNativeWSL: o WSL usa o programa Linux da ponte (há o programa ao lado
// do Studio e a opção "Agentes do WSL pelo Linux" está ligada: é ela que abre
// a porta na placa do WSL).
func ponteNativeWSL() bool {
	return ponteLinuxPath() != "" && settings.ponte().WSLLinux
}

// ponteInstallArgs: os argumentos do wsl.exe para rodar o instalador (todos
// literais, com --exec).
func ponteInstallArgs(distro, installer, lin, data string) []string {
	return []string{"-d", distro, "--exec", "sh", windowsPathToWSLMount(installer), windowsPathToWSLMount(lin), windowsPathToWSLMount(data)}
}

// ponteParseInstalled: o caminho que o instalador disse ("" se não disse).
func ponteParseInstalled(out string) string {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "BETHSTUDIO_PONTE_BIN="); ok {
			return v
		}
	}
	return ""
}

// ponteWSLInstallNative instala (ou atualiza) o programa Linux da ponte na
// distro e devolve o caminho absoluto dele (/home/u/.local/bin/bethstudio-ponte).
func ponteWSLInstallNative(ctx context.Context, distro string) (bin, out string, err error) {
	if !safeDistroName(distro) {
		return "", "", errors.New("distro do WSL inválida")
	}
	lin := ponteLinuxPath()
	if lin == "" {
		return "", "", errors.New("falta o bethstudio-ponte-linux-amd64 ao lado do Studio (reinstale)")
	}
	inst, err := ponteWriteInstaller(dataDir())
	if err != nil {
		return "", "", fmt.Errorf("não consegui gravar o instalador da ponte: %w", err)
	}
	args := ponteInstallArgs(distro, inst, lin, dataDir())
	for _, a := range args {
		if err := ponteArgsLiteral(a); err != nil {
			return "", "", err
		}
	}
	raw, err := ponteRun(ctx, "wsl.exe", args...)
	raw = ponteCleanBashNoise(raw)
	bin = ponteParseInstalled(raw)
	if err != nil || bin == "" {
		msg := strings.TrimSpace(raw)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return "", raw, fmt.Errorf("não consegui instalar o programa da ponte no WSL: %s", msg)
	}
	if !strings.HasPrefix(bin, "/") || strings.ContainsAny(bin, "\r\n") {
		return "", raw, errors.New("o instalador da ponte devolveu um caminho estranho: " + bin)
	}
	if err := ponteArgsLiteral(bin); err != nil {
		return "", raw, err
	}
	var keep []string
	for _, l := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "BETHSTUDIO_PONTE_BIN=") {
			keep = append(keep, l)
		}
	}
	return bin, strings.TrimSpace(strings.Join(keep, "\n")), nil
}

// ponteWSLClaudeAdd: o `claude mcp add` do Claude do WSL com o programa Linux
// (só texto literal).
func ponteWSLClaudeAdd(bin string) string {
	return "claude mcp add --scope user " + ponteServerName + " -- " + shSingleQuote(bin) + " ponte-mcp --lado wsl"
}

// ponteWSLManualCommand: o que a pessoa cola no terminal do WSL: instala e registra.
func ponteWSLManualCommand(dataDirWSL, linWSL string) string {
	return "sh " + shSingleQuote(dataDirWSL+"/"+ponteInstallerName) + " " + shSingleQuote(linWSL) + " " + shSingleQuote(dataDirWSL) +
		" && claude mcp add --scope user " + ponteServerName + " -- " + ponteWSLBinHint + " ponte-mcp --lado wsl"
}

// ponteWSLEntryOutdated: o registro do Claude no WSL funciona mas não é o do
// programa Linux instalado ("" = está no formato novo).
func ponteWSLEntryOutdated(e ponteMCPEntry) string {
	cmd := strings.ReplaceAll(e.Command, `\`, "/")
	if strings.HasSuffix(cmd, "/.local/bin/"+ponteLinuxBinName) {
		return ""
	}
	all := strings.ToLower(cmd + " " + strings.Join(e.Args, " "))
	switch {
	case strings.Contains(all, "bethstudio-tool"):
		return "registro antigo: usa o bethstudio-tool.exe do Windows pelo interop (lento; um processo do Windows por agente)"
	case strings.Contains(all, ponteLauncherName) || strings.Contains(all, "bethstudio-ponte-linux-amd64"):
		return "registro antigo: roda o programa do /mnt/c pelo lançador sh"
	}
	return ""
}

// ponteFileSHA: o sha256 de um arquivo ("" se não deu para ler).
func ponteFileSHA(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// ponteWSLUpdateInstalled: ao abrir o Studio, numa distro que já roda e onde
// o programa da ponte já foi instalado, atualiza-o se o do Studio mudou (um
// Studio novo traz um programa novo). Não instala onde não havia.
func ponteWSLUpdateInstalled(ctx context.Context, distro, homeUNC string) {
	if !ponteNativeWSL() || homeUNC == "" {
		return
	}
	inst := filepath.Join(homeUNC, ".local", "bin", ponteLinuxBinName)
	if _, err := os.Stat(inst); err != nil {
		return
	}
	if a, b := ponteFileSHA(inst), ponteFileSHA(ponteLinuxPath()); a == "" || b == "" || a == b {
		return
	}
	if _, _, err := ponteWSLInstallNative(ctx, distro); err != nil {
		ponte.logNow("PONTE ATUALIZAR distro=%s: %v", distro, err)
		return
	}
	ponte.logNow("PONTE ATUALIZAR distro=%s: programa Linux da ponte atualizado", distro)
}
