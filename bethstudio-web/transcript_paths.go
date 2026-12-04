package main

// transcript_paths.go — chat nativo: do terminal (pane) ao .jsonl da sessão do Claude.
//
// Só vale o que o hook do "Retomar" gravou (agentRecord com session_id e o pane): nada de
// "o arquivo mais novo da pasta". O arquivo vem de sessionHistoryGlobs (nunca de caminho
// enviado pela janela) e o id passa por agentSessionIDRe. No WSL, pelo caminho de rede
// (\\wsl.localhost), sem wsl.exe no caminho quente; abrir esse caminho liga a distro
// parada, então só se lê com a distro rodando.

import (
	"context"
	"path/filepath"
	"sync"
	"time"
)

// Estados de um terminal para o chat.
const (
	chatStOK         = "ok"
	chatStNoSession  = "sem_sessao"     // o hook ainda não gravou a sessão deste terminal
	chatStNoFile     = "sem_arquivo"    // sessão conhecida, conversa ainda não gravada (ou não achada)
	chatStWSLDown    = "wsl_parada"     // a distro do terminal não está ligada
	chatStNoTerminal = "sem_terminal"   // há sessão aberta, mas o hook a gravou sem terminal (pane -1) e nada a liga a este
	chatStSwapped    = "sessao_trocada" // o terminal registrou uma sessão sem conversa e há outra mais nova na pasta, sem terminal
	chatStLimit      = "limite"         // já há leitores demais abertos
	chatStError      = "erro"
)

// chatRecordFor: a sessão aberta deste terminal (registro com pane, não encerrado, o mais novo).
func chatRecordFor(recs []agentRecord, pane int) (agentRecord, bool) {
	var best agentRecord
	found := false
	for _, r := range recs {
		if r.Pane != pane || r.Pane < 0 || r.Ended != 0 || !agentSessionIDRe.MatchString(r.SessionID) {
			continue
		}
		if !found || r.At >= best.At {
			best, found = r, true
		}
	}
	return best, found
}

type chatPathDeps struct {
	home           func() string
	runningDistros func() []string
	glob           func(pattern string) []string
	wslHome        func(distro string) string // $HOME da distro como caminho de rede, se o glob padrão não achar
}

func globFiles(pattern string) []string {
	m, _ := filepath.Glob(pattern)
	return m
}

// chatResolvePath devolve o caminho do .jsonl da sessão do registro, ou "" e o estado.
func chatResolvePath(rec agentRecord, d chatPathDeps) (string, string) {
	sid := rec.SessionID
	if !agentSessionIDRe.MatchString(sid) {
		return "", chatStNoSession
	}
	if rec.Side == "wsl" {
		distros := d.runningDistros()
		if len(distros) == 0 {
			return "", chatStWSLDown
		}
		for _, g := range sessionHistoryGlobs("", distros, sid) {
			if m := d.glob(g); len(m) > 0 {
				return m[0], chatStOK
			}
		}
		if d.wslHome != nil {
			for _, dist := range distros {
				if h := d.wslHome(dist); h != "" {
					if m := d.glob(filepath.Join(h, ".claude", "projects", "*", sid+".jsonl")); len(m) > 0 {
						return m[0], chatStOK
					}
				}
			}
		}
		return "", chatStNoFile
	}
	home := d.home()
	if home == "" {
		return "", chatStNoFile
	}
	for _, g := range sessionHistoryGlobs(home, nil, sid) {
		if m := d.glob(g); len(m) > 0 {
			return m[0], chatStOK
		}
	}
	return "", chatStNoFile
}

// distros ligadas, guardadas por 60 s (consulta a wsl.exe: só ao abrir o chat de um terminal WSL).
var chatDistroCache struct {
	mu sync.Mutex
	at time.Time
	v  []string
}

func chatRunningDistros() []string {
	chatDistroCache.mu.Lock()
	defer chatDistroCache.mu.Unlock()
	if time.Since(chatDistroCache.at) < 60*time.Second {
		return chatDistroCache.v
	}
	chatDistroCache.v = ponteDiagDistros()
	chatDistroCache.at = time.Now()
	return chatDistroCache.v
}

func defaultChatPathDeps() chatPathDeps {
	return chatPathDeps{
		home:           windowsHomeDir,
		runningDistros: chatRunningDistros,
		glob:           globFiles,
		wslHome: func(distro string) string {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			h, err := ponteWSLHomeCached(ctx, distro)
			if err != nil {
				return ""
			}
			return h
		},
	}
}
