//go:build ponteshim

package main

// ponte_linux_shim.go — o servidor MCP da ponte (ponte_mcp.go) como programa
// Linux, para os agentes do WSL. Só entra no build
//
//	GOOS=linux go build -tags ponteshim -o bethstudio-ponte-linux-amd64 ponte_mcp.go ponte_linux_shim.go
//
// (build.ps1 faz isso). Antes o agente do WSL rodava o bethstudio-tool.exe do
// Windows pelo interop: um processo do Windows, um console e um wslhost a mais
// por agente. Este fala com o Studio pela placa do WSL (ponte_wsl_listen.go),
// com o endereço e o token do ponte-wsl.json que o Studio grava na pasta de
// dados (BETHSTUDIO_PONTE_DIR aponta para ela, em /mnt/c/...).
//
// Os tipos abaixo repetem os de ponte.go: o teste TestPonteShimTypesMatch
// confere que os campos JSON continuam iguais.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	ponteServerName = "beth-ponte"
	ponteFileName   = "ponte-wsl.json"
	tokenHeader     = "X-BethStudio-Token"
)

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

// ponteDataDir: a pasta de dados do Studio no Windows, vista do Linux.
func ponteDataDir() string {
	if d := os.Getenv("BETHSTUDIO_PONTE_DIR"); d != "" {
		return d
	}
	// sem a variável: procura a pasta de dados de algum usuário do Windows
	m, _ := filepath.Glob("/mnt/c/Users/*/AppData/Roaming/bethstudio/" + ponteFileName)
	if len(m) > 0 {
		return filepath.Dir(m[0])
	}
	return "."
}

// O Studio troca o nome do agente pelo da sessão do Claude quando o acha; aqui
// o nome vem da pasta.
func claudeSessionDirs(side, cwd string) []string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return nil
	}
	return []string{filepath.Join(home, ".claude", "sessions")}
}

func claudeSessionName(dirs []string, sid string, pid int) string { return "" }

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == ponteCLIFlag {
		os.Exit(ponteCLIMain(args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(args) > 0 && args[0] == ponteMCPFlag {
		args = args[1:]
	}
	os.Exit(ponteMCPMain(args, os.Stdin, os.Stdout))
}
