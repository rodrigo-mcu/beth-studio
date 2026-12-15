package main

// ponte_mac.go — a ponte de agentes no Mac (2026-12-15).
//
// No Mac a ponte é a mesma do Windows: o Studio publica ponte.json (endereço
// 127.0.0.1 e token, 0600) na pasta de dados (~/Library/Application
// Support/bethstudio) e o servidor MCP de cada Claude fala HTTP com ele. O
// servidor MCP é o bethstudio-tool de dentro do .app (o mesmo binário do
// Studio; Contents/MacOS/bethstudio-tool), chamado com `ponte-mcp --lado mac`.
// Os agentes deste Mac entram no lado "mac".
//
// Caminhos do Mac com "path" (barras normais em qualquer sistema).
// Sem build tag: as funções puras são testadas no Linux e no Windows.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// ponteMacToolIn: o servidor MCP ao lado do Studio (bethstudio-tool, sem
// .exe); sem ele, o próprio Studio, que também entende `ponte-mcp`.
func ponteMacToolIn(self string, exists func(string) bool) string {
	if self == "" {
		return ""
	}
	p := path.Join(path.Dir(self), "bethstudio-tool")
	if exists(p) {
		return p
	}
	return self
}

// ponteMacTool: o servidor MCP da ponte neste Mac ("" fora do Mac).
var ponteMacTool = func() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return ponteMacToolIn(self, ponteWindowsPathExists)
}

// ponteMacPathProblem: o caminho do app não serve para um registro que fica
// gravado. Com o app aberto direto do Downloads, o macOS roda uma cópia
// temporária (App Translocation) com caminho novo a cada abertura.
func ponteMacPathProblem(tool string) string {
	if strings.Contains(tool, "/AppTranslocation/") {
		return "o macOS abriu o Beth Studio de uma cópia temporária (App Translocation). Arraste o Beth Studio para a pasta Aplicativos, abra de lá e registre de novo"
	}
	return ""
}

// ponteMacPathNote: aviso (não bloqueia) para um app aberto de um disco que some.
func ponteMacPathNote(tool string) string {
	if strings.HasPrefix(tool, "/Volumes/") {
		return "Aviso: o Beth Studio está em " + path.Dir(tool) + ". Se esse disco (ou o DMG) for ejetado, a ponte para de abrir; o lugar certo é a pasta Aplicativos."
	}
	return ""
}

// ponteMacCommand: o que a pessoa cola no Terminal do Mac.
func ponteMacCommand(tool string) string {
	if tool == "" {
		tool = "/Applications/Beth Studio.app/Contents/MacOS/bethstudio-tool"
	}
	return "claude mcp add --scope user " + ponteServerName + " -- " + shSingleQuote(tool) + " " + ponteMCPFlag + " --lado " + ponteMacSide
}

// ponteMacClaudeIn acha o claude do Mac. Um app aberto pelo Finder recebe só
// /usr/bin:/bin:/usr/sbin:/sbin no PATH: olha também os lugares de cada
// instalador (nativo, Homebrew, npm, nvm, bun, volta).
func ponteMacClaudeIn(home string, look func(string) (string, error), exists func(string) bool, glob func(string) ([]string, error)) string {
	if p, err := look("claude"); err == nil && p != "" {
		return p
	}
	var cands []string
	if home != "" {
		cands = append(cands,
			path.Join(home, ".local", "bin", "claude"),
			path.Join(home, ".claude", "local", "claude"),
		)
	}
	cands = append(cands, "/opt/homebrew/bin/claude", "/usr/local/bin/claude")
	if home != "" {
		cands = append(cands,
			path.Join(home, ".npm-global", "bin", "claude"),
			path.Join(home, ".bun", "bin", "claude"),
			path.Join(home, ".volta", "bin", "claude"),
		)
		if m, _ := glob(path.Join(home, ".nvm", "versions", "node", "*", "bin", "claude")); len(m) > 0 {
			sort.Strings(m)
			cands = append(cands, m[len(m)-1])
		}
	}
	for _, c := range cands {
		if exists(c) {
			return c
		}
	}
	return ""
}

// ponteMacPATH: o PATH para rodar o claude (o claude do npm é um script
// `#!/usr/bin/env node`: o node fica na mesma pasta ou no Homebrew).
func ponteMacPATH(claude, cur string) string {
	parts := []string{path.Dir(claude), "/opt/homebrew/bin", "/usr/local/bin"}
	if cur != "" {
		parts = append(parts, cur)
	} else {
		parts = append(parts, "/usr/bin:/bin:/usr/sbin:/sbin")
	}
	return strings.Join(parts, ":")
}

var ponteMacClaude = func() string {
	home, _ := os.UserHomeDir()
	return ponteMacClaudeIn(home, exec.LookPath, ponteWindowsPathExists, filepath.Glob)
}

// ponteMacRunClaude roda o claude com o PATH acima (por /usr/bin/env, para
// os testes trocarem só o ponteRun).
func ponteMacRunClaude(ctx context.Context, claude string, args ...string) (string, error) {
	a := append([]string{"PATH=" + ponteMacPATH(claude, os.Getenv("PATH")), claude}, args...)
	return ponteRun(ctx, "/usr/bin/env", a...)
}

// ponteMacSettingsPath: o settings.json de usuário do Claude do Mac.
func ponteMacSettingsPath() (string, error) {
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		return path.Join(d, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("não achei a pasta do usuário")
	}
	return path.Join(home, ".claude", "settings.json"), nil
}

// ponteSetupMac: Registrar | Verificar | Remover e o "ouvir sozinho" no
// Claude Code deste Mac.
func ponteSetupMac(ctx context.Context, action string) (bool, string, error) {
	tool := ponteMacTool()
	if tool == "" {
		return false, "", errors.New("o registro do lado Mac só existe no Beth Studio do Mac")
	}
	if strings.HasPrefix(action, "hook-") {
		op := strings.TrimPrefix(action, "hook-")
		if op == "add" {
			if p := ponteMacPathProblem(tool); p != "" {
				return false, "", errors.New(p)
			}
		}
		path, err := ponteMacSettingsPath()
		if err != nil {
			return false, "", err
		}
		on, msg, err := ponteHookApply(path, op, ponteHookCommand(tool, false))
		if err != nil {
			return false, "", err
		}
		if op == "check" {
			if on {
				msg = "Ligado neste Mac."
			} else {
				msg = "Desligado neste Mac."
			}
		}
		return on, msg + "\n(" + path + ")", nil
	}
	c := ponteMacClaude()
	if c == "" {
		return false, "", errors.New("não achei o Claude Code neste Mac (comando claude). Instale-o ou cole o comando à mão no Terminal.")
	}
	switch action {
	case "check":
		out, err := ponteMacRunClaude(ctx, c, "mcp", "get", ponteServerName)
		return err == nil, out, nil
	case "remove":
		out, err := ponteMacRunClaude(ctx, c, "mcp", "remove", "--scope", "user", ponteServerName)
		return false, out, err
	case "add":
		if p := ponteMacPathProblem(tool); p != "" {
			return false, "", errors.New(p)
		}
		if err := ponteArgsLiteral(tool); err != nil {
			return false, "", err
		}
		bak := ponteBackupClaudeJSON(ponteClaudeJSONPathWindows())
		_, _ = ponteMacRunClaude(ctx, c, "mcp", "remove", "--scope", "user", ponteServerName)
		out, err := ponteMacRunClaude(ctx, c, "mcp", "add", "--scope", "user", ponteServerName, "--", tool, ponteMCPFlag, "--lado", ponteMacSide)
		if err == nil {
			ponteRegClear(ponteMacSide, "")
		}
		return err == nil, ponteJoinOut(ponteJoinOut(out, bak), ponteMacPathNote(tool)), err
	}
	return false, "", errors.New("ação inválida")
}

// ---------------------------------------------------------------------------
// ponte entre PCs: firewall e Rede Local do macOS
// ---------------------------------------------------------------------------

// macAppBundle: o .app em que o Studio roda ("" fora de um .app).
func macAppBundle() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return macAppBundleOf(self)
}

func macAppBundleOf(exe string) string {
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i > 0 {
		return exe[:i+len(".app")]
	}
	return ""
}

// macFirewallState: "on" | "off" | "" (não sei), pelo socketfilterfw (sem sudo).
func macFirewallState(ctx context.Context) string {
	out, err := ponteRun(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate")
	if err != nil {
		return ""
	}
	l := strings.ToLower(out)
	// "Firewall is disabled. (State = 0)" / "Firewall is enabled. (State = 1)"
	// ("disabled" contém "enabled": o desligado vem primeiro)
	switch {
	case strings.Contains(l, "disabled") || strings.Contains(l, "state = 0"):
		return "off"
	case strings.Contains(l, "enabled") || strings.Contains(l, "state = 1") || strings.Contains(l, "state = 2"):
		return "on"
	}
	return ""
}

// ponteRedeFirewallText: o que fazer fora do Windows para os outros PCs
// alcançarem a ponte (o botão do Windows cria a regra sozinho).
func ponteRedeFirewallText(goos, fw, app string, port int) string {
	p := strconv.Itoa(port)
	if goos == "darwin" {
		t := "No Mac não há regra para criar. Na primeira vez, o macOS pergunta se o Beth Studio pode encontrar dispositivos na rede local: responda Permitir (se respondeu Não: Ajustes do Sistema › Privacidade e Segurança › Rede Local › Beth Studio)."
		switch fw {
		case "on":
			if app == "" {
				app = "/Applications/Beth Studio.app"
			}
			t += " O firewall do macOS está ligado: quando ele perguntar se o Beth Studio aceita conexões de entrada, responda Permitir. Se não perguntar, no Terminal: sudo /usr/libexec/ApplicationFirewall/socketfilterfw --add " + shSingleQuote(app) + " && sudo /usr/libexec/ApplicationFirewall/socketfilterfw --unblockapp " + shSingleQuote(app) + ". Depois de atualizar o app, o macOS pode perguntar de novo."
		case "off":
			t += " O firewall do macOS está desligado: nada mais a fazer."
		}
		return t
	}
	return "Neste sistema o Studio não mexe no firewall. Se houver um (ufw, firewalld), libere a porta " + p + "/tcp e a " + strconv.Itoa(ponteRedeUDPPort) + "/udp só para a rede local."
}

// ponteLinuxSelfCommand: o registro à mão no Studio do Linux (o mesmo do
// install-bethstudio-linux.sh --ponte); "" fora do Linux.
func ponteLinuxSelfCommand() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	return "claude mcp add --scope user " + ponteServerName + " -- " + shSingleQuote(self) + " " + ponteMCPFlag
}
