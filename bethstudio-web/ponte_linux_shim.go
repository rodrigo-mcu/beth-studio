//go:build ponteshim

package main

// ponte_linux_shim.go — a ponte de agentes como programa Linux, para os
// agentes do WSL: servidor MCP (ponte_mcp.go), CLI (ponte_cli.go) e o hook
// "ouvir sozinho" do Claude (ponte_hook.go). Só entra no build
//
//	GOOS=linux go build -tags ponteshim -o bethstudio-ponte-linux-amd64 \
//	  ponte_mcp.go ponte_cli.go ponte_comanda_client.go ponte_hook.go ponte_v2_shared.go ponte_linux_shim.go ponte_origem.go opencode_db.go hook_attended.go
//
// (build.ps1 faz isso). O Studio o instala em ~/.local/bin/bethstudio-ponte
// (ponte v2: docs/superpowers/specs/2026-12-03-ponte-v2-design.md) e os
// registros chamam esse caminho com argumentos literais. Fala com o Studio
// pela placa do WSL (ponte_wsl_listen.go). Acha o Studio sozinho:
//
//   - pasta de dados do Studio: BETHSTUDIO_PONTE_DIR (registros antigos), senão
//     ~/.config/bethstudio/ponte.conf (dir=..., gravado pelo instalador), senão
//     a busca em /mnt/c/Users/*;
//   - ponte-wsl.json dessa pasta (endereço e token); a cópia em
//     ~/.config/bethstudio/ponte-wsl.json (permissão 600) vale quando o /mnt/c
//     não responde;
//   - o endereço: o do arquivo; senão o gateway da rota padrão na mesma porta;
//     senão o 127.0.0.1 do ponte.json (rede espelhada).
//
// O token só sai de arquivo; nunca de argumento nem vai para log.
//
// Os tipos abaixo repetem os de ponte.go e ponte_caixa.go (os campos JSON
// precisam continuar iguais).

import (
	"bytes"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	ponteServerName = "beth-ponte"
	ponteFileName   = "ponte-wsl.json"
	ponteLocalFile  = "ponte.json" // o do 127.0.0.1 (rede espelhada)
	tokenHeader     = "X-BethStudio-Token"
)

// ponteBuild: preenchido pelo build.ps1 (-ldflags -X main.ponteBuild=...).
var ponteBuild = ""

type ponteMsg struct {
	ID       int64  `json:"id"`
	From     string `json:"from"`
	FromSide string `json:"from_side"`
	To       string `json:"to"`
	Text     string `json:"text"`
	At       int64  `json:"at"`
	Kind     string `json:"kind,omitempty"`
	Ref      int64  `json:"ref,omitempty"`
	State    string `json:"state,omitempty"`
	ToSeen   int64  `json:"to_seen,omitempty"`
	Dup      bool   `json:"dup,omitempty"`
	FromPC   string `json:"from_pc,omitempty"`
	Paused   bool   `json:"paused,omitempty"`
}

type ponteAgent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Side  string `json:"side"`
	Cwd   string `json:"cwd"`
	PID   int    `json:"pid"`
	Since int64  `json:"since"`
	Seen  int64  `json:"seen"`
	// nomes que o agente já teve (antes de um /rename)
	Aliases []string `json:"aliases,omitempty"`
	Tool    string   `json:"tool,omitempty"`
	Online  bool     `json:"online"`
	Stored  int      `json:"stored,omitempty"`
	Oldest  int64    `json:"oldest,omitempty"`
	Paused  bool     `json:"paused,omitempty"`
	Ver     int      `json:"ver,omitempty"`
	Bin     string   `json:"bin,omitempty"`
	As      bool     `json:"as,omitempty"`
	Unsure  bool     `json:"unsure,omitempty"`
	PC      string   `json:"pc,omitempty"`
}

type ponteDiscovery struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

var errPonteUnknown = errors.New("agente desconhecido: entre na ponte de novo")

func normSide(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), "wsl") {
		return "wsl"
	}
	return "windows"
}

func ponteFolderBase(cwd string) string {
	c := strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/")
	if i := strings.LastIndexByte(c, '/'); i >= 0 {
		c = c[i+1:]
	}
	return c
}

func randomToken() string {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// ponteLinuxConfigDir: ~/.config/bethstudio (ou $XDG_CONFIG_HOME/bethstudio).
func ponteLinuxConfigDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); strings.HasPrefix(d, "/") {
		return filepath.Join(d, "bethstudio")
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "bethstudio")
}

// ponteDataDirSource: a pasta de dados do Studio no Windows, vista do Linux, e
// de onde ela veio (diagnóstico).
func ponteDataDirSource() (dir, from string) {
	if d := os.Getenv("BETHSTUDIO_PONTE_DIR"); d != "" {
		return d, "variável BETHSTUDIO_PONTE_DIR"
	}
	if cd := ponteLinuxConfigDir(); cd != "" {
		if b, err := os.ReadFile(filepath.Join(cd, "ponte.conf")); err == nil {
			if d := ponteParseConf(b)["dir"]; strings.HasPrefix(d, "/") {
				return d, filepath.Join(cd, "ponte.conf")
			}
		}
	}
	// sem configuração: a pasta de dados mais recente de algum usuário do Windows
	m, _ := filepath.Glob("/mnt/c/Users/*/AppData/Roaming/bethstudio/" + ponteFileName)
	sort.Slice(m, func(i, j int) bool {
		a, _ := os.Stat(m[i])
		b, _ := os.Stat(m[j])
		return a != nil && b != nil && a.ModTime().After(b.ModTime())
	})
	if len(m) > 0 {
		return filepath.Dir(m[0]), "busca em /mnt/c/Users"
	}
	return ".", "nenhuma"
}

func ponteDataDir() string {
	d, _ := ponteDataDirSource()
	return d
}

// ponteReadDisc lê um arquivo de descoberta.
func ponteReadDisc(p string) (ponteDiscovery, bool) {
	var d ponteDiscovery
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &d) != nil || d.URL == "" || d.Token == "" {
		return d, false
	}
	return d, true
}

// ponteCachePath: a cópia local (600) do ponte-wsl.json.
func ponteCachePath() string {
	if cd := ponteLinuxConfigDir(); cd != "" {
		return filepath.Join(cd, ponteFileName)
	}
	return ""
}

// ponteWriteCache grava a cópia local com permissão 600 (só se mudou).
func ponteWriteCache(d ponteDiscovery) {
	p := ponteCachePath()
	if p == "" {
		return
	}
	b, _ := json.Marshal(d)
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		_ = os.Chmod(p, 0o600)
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
	}
}

// ponteLinuxDiscover: endereço e token do Studio (ver o começo do arquivo).
func ponteLinuxDiscover() (ponteDiscovery, error) {
	dir, _ := ponteDataDirSource()
	d, ok := ponteReadDisc(filepath.Join(dir, ponteFileName))
	if ok {
		ponteWriteCache(d)
	} else if d, ok = ponteReadDisc(ponteCachePath()); !ok {
		return d, errors.New("o Beth Studio não está aberto, a ponte está desligada ou a ponte do WSL pelo Linux não está ligada (Configurações > Ponte de agentes)")
	}
	local, _ := ponteReadDisc(filepath.Join(dir, ponteLocalFile))
	gw := ""
	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		gw = ponteParseRouteGateway(string(b))
	}
	cands := ponteDiscCandidates(d.URL, gw, "")
	if local.URL != "" && local.Token == d.Token {
		cands = ponteDiscCandidates(d.URL, gw, local.URL)
	}
	if u := ponteFirstReachable(cands, 1500*time.Millisecond); u != "" {
		d.URL = u
	}
	return d, nil
}

func ponteClientDiscover(file string) func() (ponteDiscovery, error) {
	if os.Getenv("BETHSTUDIO_PONTE_FILE") != "" {
		return nil // testes e diagnóstico: o arquivo dado
	}
	return ponteLinuxDiscover
}

func ponteBinDesc() string {
	exe, _ := os.Executable()
	d := "programa Linux da ponte"
	if exe != "" {
		d += " " + exe
	}
	if ponteBuild != "" {
		d += ", build " + ponteBuild
	}
	return d
}

// ponteLocalDiag: descoberta, token e os registros deste usuário no WSL.
func ponteLocalDiag(c *ponteClient) []ponteDiagLine {
	var out []ponteDiagLine
	dir, from := ponteDataDirSource()
	if _, err := os.Stat(filepath.Join(dir, ponteFileName)); err == nil {
		out = append(out, ponteDiagLine{true, "pasta de dados do Studio: " + dir + " (" + from + ")"})
	} else {
		out = append(out, ponteDiagLine{false, "não achei o " + ponteFileName + " em " + dir + " (" + from + "): o Studio está fechado, a ponte desligada ou \"Agentes do WSL pelo Linux\" desligado"})
	}
	if p := ponteCachePath(); p != "" {
		if st, err := os.Stat(p); err == nil {
			if st.Mode().Perm()&0o077 != 0 {
				out = append(out, ponteDiagLine{false, fmt.Sprintf("a cópia do token em %s tem permissão %o (deveria ser 600)", p, st.Mode().Perm())})
			} else {
				out = append(out, ponteDiagLine{true, "cópia do token: " + p + " (permissão 600)"})
			}
		}
	}
	if b, err := os.ReadFile("/proc/net/route"); err == nil {
		if gw := ponteParseRouteGateway(string(b)); gw != "" {
			out = append(out, ponteDiagLine{true, "gateway da rota padrão: " + gw})
		}
	}
	home, _ := os.UserHomeDir()
	self := filepath.Join(home, ".local", "bin", ponteLinuxBinName)
	if _, err := os.Stat(self); err != nil {
		out = append(out, ponteDiagLine{false, "o programa da ponte não está em " + self + ": use \"Registrar de novo\" no Studio"})
	}
	// registros: o nosso aponta para o programa Linux?
	check := func(what, path, text string) {
		switch {
		case text == "":
			return
		case strings.Contains(text, "bethstudio-tool.exe"):
			out = append(out, ponteDiagLine{false, what + " (" + path + "): registro antigo, pelo bethstudio-tool.exe do Windows: use \"Registrar de novo\""})
		case strings.Contains(text, "bethstudio-ponte-launch.sh") || strings.Contains(text, "bethstudio-ponte-linux-amd64"):
			out = append(out, ponteDiagLine{false, what + " (" + path + "): registro antigo (lançador no /mnt/c): use \"Registrar de novo\""})
		case strings.Contains(text, "/"+ponteLinuxBinName):
			out = append(out, ponteDiagLine{true, what + ": registrado com o programa Linux"})
		}
	}
	if b, err := os.ReadFile(filepath.Join(home, ".claude.json")); err == nil {
		var doc struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(b, &doc) == nil {
			if raw, ok := doc.MCPServers[ponteServerName]; ok {
				t := string(raw)
				if strings.Contains(t, `exec \"\"`) || strings.Contains(t, `src=;`) {
					out = append(out, ponteDiagLine{false, "Claude (~/.claude.json): registro estragado (exec \"\"): use \"Registrar de novo\""})
				} else {
					check("Claude", "~/.claude.json", t)
				}
			} else {
				out = append(out, ponteDiagLine{false, "Claude (~/.claude.json): a ponte não está registrada"})
			}
		}
	}
	for _, f := range []struct{ what, rel string }{
		{"Codex", ".codex/config.toml"}, {"Grok", ".grok/config.toml"}, {"Cursor", ".cursor/mcp.json"},
		{"Muse", ".config/muse/settings.json"},
		{"OpenCode", ".config/opencode/opencode.jsonc"}, {"OpenCode", ".config/opencode/opencode.json"},
		{"plugin do OpenCode", ".config/opencode/plugins/beth-ponte.js"},
		{"hook do Claude", ".claude/settings.json"},
	} {
		if b, err := os.ReadFile(filepath.Join(home, f.rel)); err == nil && strings.Contains(string(b), "ponte") {
			t := string(b)
			// só o trecho da ponte
			if i := strings.Index(t, "beth-ponte"); i >= 0 && f.rel != ".claude/settings.json" {
				end := i + 600
				if end > len(t) {
					end = len(t)
				}
				t = t[i:end]
			} else if f.rel == ".claude/settings.json" {
				if i := strings.Index(t, "ponte-hook"); i >= 0 {
					s := i - 300
					if s < 0 {
						s = 0
					}
					t = t[s : i+10]
				} else {
					t = ""
				}
			}
			check(f.what, "~/"+f.rel, t)
		}
	}
	return out
}

// O Studio troca o nome do agente pelo da sessão do Claude quando o acha; aqui
// o nome vem da pasta.
func claudeSessionDirs(side, cwd string) []string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return nil
	}
	return claudeOwnSessionDirs(home)
}

func claudeSessionName(dirs []string, sid string, pid int) string { return "" }

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case ponteCLIFlag:
			os.Exit(ponteCLIMain(args[1:], os.Stdin, os.Stdout, os.Stderr))
		case ponteHookFlag:
			os.Exit(ponteHookMain(args[1:], os.Stdin, os.Stderr))
		case "--version", "versao", "versão":
			fmt.Printf("%s (protocolo %d)\n", ponteBinDesc(), ponteProtoVersion)
			os.Exit(0)
		case ocReaderFlag: // chat do OpenCode: só leitura do banco dele (opencode_db.go)
			home, err := os.UserHomeDir()
			if err != nil {
				os.Exit(1)
			}
			os.Exit(ocServe(ocDefaultDB(home), os.Stdin, os.Stdout))
		case ponteMCPFlag:
			args = args[1:]
		}
	}
	os.Exit(ponteMCPMain(args, os.Stdin, os.Stdout))
}
