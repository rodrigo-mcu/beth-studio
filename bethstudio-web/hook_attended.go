package main

// hook_attended.go — os ganchos do Claude sabem se há uma pessoa na sessão.
//
// Um `claude -p` rodado de dentro do terminal de um agente (teste, script,
// /ConversaLonga) dispara os mesmos ganchos e herda o WEZTERM_PANE: o registro do
// terminal passava a ser a execução, e não a conversa da pessoa (2026-12-30).
//
// Medido com o Claude Code 2.1.358, no Windows e no WSL. O Claude põe no ambiente do
// gancho, sempre com o valor dele e nunca o herdado de um Claude pai:
//
//	CLAUDE_CODE_SESSION_ATTENDED  1 = interativa; 0 = -p, SDK e segundo plano (--bg)
//	CLAUDE_CODE_SESSION_ID        a sessão do gancho (a mesma da entrada JSON)
//
// CLAUDE_CODE_ENTRYPOINT sozinho engana: numa sessão interativa aberta de dentro de um
// `claude -p` ele continua "sdk-cli", herdado. Só serve para separar, entre as sem
// ninguém, a execução (sdk-*) da de segundo plano (cli), que é uma conversa de verdade.
//
// O .exe chamado de dentro do WSL não recebe o ambiente do Linux: vê o do wsl.exe que
// abriu o terminal, que pode ser o de OUTRO Claude. Por isso o comando do gancho no WSL
// leva os valores em --modo, e o ambiente só vale se for desta sessão. Sem saber, a
// sessão conta como interativa.

import (
	"os"
	"strings"
)

const (
	hookModeFlag = "--modo"
	// hookModeArg: expandido pelo sh que o Claude usa para rodar o gancho.
	hookModeArg = hookModeFlag + ` "$CLAUDE_CODE_SESSION_ATTENDED:$CLAUDE_CODE_ENTRYPOINT"`
)

type hookMode int

const (
	hookInteractive hookMode = iota // também quando não dá para saber
	hookBackground                  // conversa sem ninguém na frente (claude --bg)
	hookPrint                       // claude -p / SDK
)

func hookModeOf(args []string, sid string) hookMode {
	attended, entry, ok := "", "", false
	for i := 0; i+1 < len(args); i++ {
		if args[i] == hookModeFlag {
			attended, entry, ok = strings.Cut(args[i+1], ":")
		}
	}
	if !ok {
		if sid == "" || strings.TrimSpace(os.Getenv("CLAUDE_CODE_SESSION_ID")) != sid {
			return hookInteractive
		}
		attended, entry = os.Getenv("CLAUDE_CODE_SESSION_ATTENDED"), os.Getenv("CLAUDE_CODE_ENTRYPOINT")
	}
	switch {
	case strings.TrimSpace(attended) != "0":
		return hookInteractive
	case isSDKEntrypoint(entry):
		return hookPrint
	}
	return hookBackground
}

func isSDKEntrypoint(e string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(e)), "sdk")
}
