package main

// ponte_registro.go — o registro da ponte no Claude Code (~/.claude.json, chave
// mcpServers.beth-ponte) no Windows e no WSL: o lançador do WSL em arquivo,
// conferir se o registro está estragado e a cópia de segurança antes de
// registrar de novo.
//
// Defeito de 2026-12-03: o registro do WSL no modo "servidor Linux" ficou com
// `sh -c 'src=; shift ... exec "" ""'` e todo servidor da ponte no WSL morria
// (`exec: : Permission denied`, CONNECTION_CLOSED). Causa provada: o Studio
// mandava o `claude mcp add` por `wsl.exe -d D -- bash -lic <script>`; sem
// --exec o wsl.exe passa a linha de comando pelo shell de login, e o script ia
// entre aspas duplas (o Go cita assim um argumento com espaço), então o shell
// de fora expandia $1, $HOME, $(sha256sum ...) e "$@" antes do bash de dentro.
// Agora: (1) o wsl.exe vai com --exec; (2) o registro não tem nenhum $ (o
// lançador está num arquivo); (3) a tela e o Studio ao abrir conferem o
// registro e oferecem "Registrar de novo" (só por clique).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ponteLauncherName: o lançador do servidor Linux, na pasta de dados do Studio
// (no WSL: /mnt/c/Users/<u>/AppData/Roaming/bethstudio/...).
const ponteLauncherName = "bethstudio-ponte-launch.sh"

// ponteWriteLauncher grava o lançador em dir (só se mudou; troca atômica, com
// LF: o sh do Linux lê este arquivo).
func ponteWriteLauncher(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("pasta de dados vazia")
	}
	p := filepath.Join(dir, ponteLauncherName)
	if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, []byte(ponteLinuxLauncher)) {
		return p, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(ponteLinuxLauncher), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return p, nil
}

// ponteArgsLiteral: o registro só pode ter texto literal. Um $ ou uma crase
// pode ser expandido por algum shell no caminho (ou pelo Claude Code, que
// expande ${...} nos argumentos de um servidor MCP).
func ponteArgsLiteral(s string) error {
	if strings.ContainsAny(s, "$`") {
		return fmt.Errorf("o registro da ponte teria $ ou ` (%s): mova o Beth Studio ou a pasta de dados para um caminho sem esses caracteres", s)
	}
	return nil
}

// ponteRunWSLScript roda um script no bash de login interativo da distro (o
// PATH do nvm costuma vir do .bashrc), sem passar pelo shell do wsl.exe.
func ponteRunWSLScript(ctx context.Context, distro, script string) (string, error) {
	return ponteRun(ctx, "wsl.exe", "-d", distro, "--exec", "bash", "-lic", script)
}

// ---------------------------------------------------------------------------
// ler e conferir o registro
// ---------------------------------------------------------------------------

type ponteMCPEntry struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// ponteReadMCPEntry: o servidor beth-ponte no escopo de usuário de um
// ~/.claude.json. found=false se o arquivo ou a entrada não existem.
func ponteReadMCPEntry(path string) (e ponteMCPEntry, found bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return e, false, nil
		}
		return e, false, err
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return e, false, fmt.Errorf("não consegui ler %s: %w", path, err)
	}
	raw, ok := doc.MCPServers[ponteServerName]
	if !ok {
		return e, false, nil
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return e, true, nil // entrada que nem é um objeto: o diagnóstico acusa comando vazio
	}
	return e, true, nil
}

// ponteDiagnoseEntry: "" se o registro parece bom; senão, o problema em
// português. exists confere um caminho absoluto do lado do registro (nil = não
// confere).
func ponteDiagnoseEntry(e ponteMCPEntry, exists func(string) bool) string {
	all := append([]string{e.Command}, e.Args...)
	if strings.TrimSpace(e.Command) == "" {
		return "o comando do servidor está vazio"
	}
	for _, a := range all {
		if strings.Contains(a, `exec ""`) || strings.HasPrefix(a, "src=;") {
			return `o lançador foi gravado com as variáveis vazias (exec ""): o servidor da ponte morre ao abrir`
		}
	}
	for _, a := range e.Args {
		if strings.TrimSpace(a) == "" {
			return "o registro tem um argumento vazio"
		}
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(e.Command, `\`, "/")))
	isShell := base == "sh" || base == "bash" || base == "dash"
	if isShell && len(e.Args) > 0 && e.Args[0] == "-c" {
		return "o registro está na forma antiga (o script inteiro dentro do registro, que pode ser estragado por expansão de $)"
	}
	for _, a := range all {
		if strings.ContainsAny(a, "$`") {
			return "o registro tem $ ou ` nos argumentos, que podem ser expandidos antes de chegar ao servidor"
		}
	}
	for k, v := range e.Env {
		if strings.TrimSpace(v) == "" {
			return "a variável " + k + " do registro está vazia"
		}
		if strings.ContainsAny(v, "$`") {
			return "a variável " + k + " do registro tem $ ou `"
		}
	}
	if exists == nil {
		return ""
	}
	if ponteAbsPath(e.Command) && !exists(e.Command) {
		return "o comando do registro não existe: " + e.Command
	}
	if isShell {
		// sh <lançador> <servidor> ...
		names := []string{"o lançador", "o servidor da ponte"}
		for i := 0; i < len(e.Args) && i < 2; i++ {
			if ponteAbsPath(e.Args[i]) && !exists(e.Args[i]) {
				return names[i] + " do registro não existe: " + e.Args[i]
			}
		}
	}
	return ""
}

func ponteAbsPath(p string) bool {
	return strings.HasPrefix(p, "/") || (len(p) >= 3 && isASCIILetter(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/'))
}

// ponteWSLPathExists confere um caminho absoluto do WSL a partir do Windows:
// /mnt/<d>/... vira <D>:\...; o resto vai pelo \\wsl.localhost\<distro>.
func ponteWSLPathExists(distro string) func(string) bool {
	return func(p string) bool {
		if w := ponteWSLMountToWindows(p); w != "" {
			_, err := os.Stat(w)
			return err == nil
		}
		if !strings.HasPrefix(p, "/") || !safeDistroName(distro) {
			return true // não dá para conferir: não acusa
		}
		_, err := os.Stat(`\\wsl.localhost\` + distro + strings.ReplaceAll(p, "/", `\`))
		return err == nil
	}
}

// ponteWSLMountToWindows: /mnt/c/a/b -> C:\a\b ("" se não é um /mnt/<letra>).
func ponteWSLMountToWindows(p string) string {
	if len(p) < 6 || !strings.HasPrefix(p, "/mnt/") || !isASCIILetter(p[5]) || (len(p) > 6 && p[6] != '/') {
		return ""
	}
	return strings.ToUpper(p[5:6]) + `:\` + strings.ReplaceAll(strings.TrimPrefix(p[6:], "/"), "/", `\`)
}

func ponteWindowsPathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ponteClaudeJSONPathWindows: o ~/.claude.json do Claude do Windows.
func ponteClaudeJSONPathWindows() string {
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		return filepath.Join(d, ".claude.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".claude.json")
}

// ponteWSLHomeUNC: a pasta do usuário padrão da distro, vista do Windows.
func ponteWSLHomeUNC(ctx context.Context, distro string) (string, error) {
	if !safeDistroName(distro) {
		return "", errors.New("distro do WSL inválida")
	}
	out, err := ponteRun(ctx, "wsl.exe", "-d", distro, "--exec", "sh", "-c", "printf %s \"$HOME\"")
	home := strings.TrimSpace(ponteCleanBashNoise(out))
	if err != nil || !strings.HasPrefix(home, "/") || strings.ContainsAny(home, "\r\n") {
		return "", errors.New("não consegui descobrir a pasta do usuário no WSL")
	}
	return `\\wsl.localhost\` + distro + strings.ReplaceAll(home, "/", `\`), nil
}

// ponteWSLHomes: o $HOME já descoberto de cada distro (conferências
// automáticas: um wsl.exe a menos a cada vez).
var ponteWSLHomes struct {
	mu sync.Mutex
	m  map[string]ponteHomeEntry
}

type ponteHomeEntry struct {
	unc string
	at  time.Time
}

// ponteWSLHomeCached: ponteWSLHomeUNC guardado por 30 min (só para as
// conferências automáticas; Registrar sempre pergunta de novo).
func ponteWSLHomeCached(ctx context.Context, distro string) (string, error) {
	ponteWSLHomes.mu.Lock()
	e, ok := ponteWSLHomes.m[distro]
	ponteWSLHomes.mu.Unlock()
	if ok && time.Since(e.at) < 30*time.Minute {
		return e.unc, nil
	}
	unc, err := ponteWSLHomeUNC(ctx, distro)
	if err != nil {
		return "", err
	}
	ponteWSLHomes.mu.Lock()
	if ponteWSLHomes.m == nil {
		ponteWSLHomes.m = map[string]ponteHomeEntry{}
	}
	ponteWSLHomes.m[distro] = ponteHomeEntry{unc, time.Now()}
	ponteWSLHomes.mu.Unlock()
	return unc, nil
}

// ponteRegProblemWSLHome: ponteRegProblemFor do WSL com o $HOME já conhecido.
func ponteRegProblemWSLHome(home, distro string) (problem string, found bool, err error) {
	e, found, err := ponteReadMCPEntry(home + `\.claude.json`)
	if err != nil || !found {
		return "", found, err
	}
	return ponteDiagnoseEntry(e, ponteWSLPathExists(distro)), true, nil
}

// ponteRegProblemFor lê o registro do lado e diz o que está estragado.
// found=false: não há registro (ou não deu para ler).
func ponteRegProblemFor(ctx context.Context, target, distro string) (problem string, found bool, err error) {
	var path string
	var exists func(string) bool
	switch target {
	case "windows":
		path = ponteClaudeJSONPathWindows()
		exists = ponteWindowsPathExists
	case ponteMacSide: // ponte_mac.go: o ~/.claude.json do próprio Mac
		path = ponteClaudeJSONPathWindows()
		exists = ponteWindowsPathExists
	case "wsl":
		home, herr := ponteWSLHomeUNC(ctx, distro)
		if herr != nil {
			return "", false, herr
		}
		return ponteRegProblemWSLHome(home, distro)
	default:
		return "", false, errors.New("destino inválido")
	}
	if path == "" {
		return "", false, errors.New("não achei o ~/.claude.json")
	}
	e, found, err := ponteReadMCPEntry(path)
	if err != nil || !found {
		return "", found, err
	}
	return ponteDiagnoseEntry(e, exists), true, nil
}

// ---------------------------------------------------------------------------
// cópia de segurança antes de registrar
// ---------------------------------------------------------------------------

func ponteBackupStamp(t time.Time) string { return t.Format("20060102-150405") }

// ponteBackupClaudeJSON copia o ~/.claude.json do Windows para
// .claude.json.antes-ponte-<data> antes do `claude mcp add`. Volta a frase
// para a saída ("" se não havia arquivo).
func ponteBackupClaudeJSON(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	dst := path + ".antes-ponte-" + ponteBackupStamp(time.Now())
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		return "Não consegui guardar a cópia de segurança do .claude.json: " + err.Error()
	}
	return "Cópia de segurança: " + dst
}

// ponteWSLBackupScript: o trecho do script do WSL que copia o ~/.claude.json
// (cp -p mantém o dono e as permissões). Roda dentro do bash (--exec).
func ponteWSLBackupScript(t time.Time) string {
	dst := "$HOME/.claude.json.antes-ponte-" + ponteBackupStamp(t)
	return `if [ -f "$HOME/.claude.json" ]; then cp -p "$HOME/.claude.json" "` + dst + `" && echo "Cópia de segurança: ` + dst + `"; fi; `
}

func ponteJoinOut(out, extra string) string {
	switch {
	case extra == "":
		return out
	case out == "":
		return extra
	}
	return extra + "\n" + out
}

// ---------------------------------------------------------------------------
// problemas achados (para a faixa do Studio e a tela da ponte)
// ---------------------------------------------------------------------------

type ponteRegProblem struct {
	Target  string `json:"target"`
	Distro  string `json:"distro,omitempty"`
	Problem string `json:"problem"`
}

var ponteReg struct {
	mu   sync.Mutex
	list []ponteRegProblem
}

func ponteRegSet(target, distro, problem string) {
	ponteReg.mu.Lock()
	defer ponteReg.mu.Unlock()
	for i, p := range ponteReg.list {
		if p.Target == target && p.Distro == distro {
			ponteReg.list[i].Problem = problem
			return
		}
	}
	ponteReg.list = append(ponteReg.list, ponteRegProblem{Target: target, Distro: distro, Problem: problem})
}

func ponteRegClear(target, distro string) {
	ponteReg.mu.Lock()
	defer ponteReg.mu.Unlock()
	keep := ponteReg.list[:0]
	for _, p := range ponteReg.list {
		if !(p.Target == target && p.Distro == distro) {
			keep = append(keep, p)
		}
	}
	ponteReg.list = keep
}

func ponteRegList() []ponteRegProblem {
	ponteReg.mu.Lock()
	defer ponteReg.mu.Unlock()
	return append([]ponteRegProblem{}, ponteReg.list...)
}

// ponteRegRecord guarda (ou limpa) o resultado de uma conferência.
func ponteRegRecord(target, distro, problem string, found bool, err error) {
	if err != nil {
		return
	}
	if found && problem != "" {
		ponteRegSet(target, distro, problem)
		return
	}
	ponteRegClear(target, distro)
}

// ponteRegStartupCheck: ao abrir, com a ponte ligada, confere o registro no
// Windows e nas distros que já estão rodando (nunca liga uma parada). Só lê:
// o reparo é o botão "Registrar de novo".
func ponteRegStartupCheck(ctx context.Context) {
	if !settings.ponte().Enabled {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(20 * time.Second):
	}
	p, found, err := ponteRegProblemFor(ctx, "windows", "")
	ponteRegRecord("windows", "", p, found, err)
	for _, d := range ponteRunningDistros() {
		if ctx.Err() != nil {
			return
		}
		// leitura nova: a distro pode ter parado (o wsl.exe -d e o
		// \\wsl.localhost a ligariam de novo)
		if !ponteDistroRunning(d) {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		home, herr := ponteWSLHomeCached(c, d) // um wsl.exe só por distro
		if herr != nil {
			cancel()
			continue
		}
		p, found, err := ponteRegProblemWSLHome(home, d)
		// ponte v2: o programa Linux já instalado acompanha o do Studio
		ponteWSLUpdateInstalled(c, d, home)
		cancel()
		ponteRegRecord("wsl", d, p, found, err)
	}
	// diagnóstico da tela da ponte (ponte_diag.go): a primeira conferência
	ponteRegCheckAll(ctx)
}
