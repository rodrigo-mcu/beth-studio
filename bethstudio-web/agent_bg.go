package main

// agent_bg.go — o terminal que mostra uma sessão do Claude "em segundo plano".
//
// O Claude Code (2.1.x) pode rodar uma sessão como tarefa do daemon dele (`claude --bg`,
// `/bg`): o processo vive fora da árvore do terminal (pai: `claude --bg-pty-host`, filho do
// daemon), sem WEZTERM_PANE, e o hook do Retomar sessões a grava com pane -1. O terminal
// onde a pessoa a vê é outro `claude`, interativo, que se anexou à tarefa: o registro do
// terminal (pane N) continua apontando para a sessão própria desse cliente, que quase
// nunca tem conversa gravada (2026-12-04: chat do "BETH-STUDIO (2)" em "sem_arquivo").
//
// A ligação vem dos arquivos do próprio Claude, só leitura:
//   - ~/.claude/daemon/attach-journal/*.json: cada anexação, com o pid e a hora de criação
//     do cliente e quantas mensagens ele carregou;
//   - ~/.claude/daemon/roster.json: as tarefas vivas, com as marcas de pintura de cada
//     anexação (as mesmas três contagens).
//
// Só vale quando o cliente é identificado com certeza (pid + hora de criação, nada de "o
// mais recente da pasta") e as três contagens do diário casam com UMA tarefa viva.
// Nunca se lê o conteúdo da conversa nem os campos de autenticação do daemon.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// bgClient: um claude.exe do terminal (pid e hora de criação em FILETIME).
type bgClient struct {
	PID   int
	Start int64
}

type bgDeps struct {
	clients   func(pane int) []bgClient
	claudeDir func() string
}

// flexInt lê um inteiro que o Claude grava ora como número, ora como texto.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt(n)
	return nil
}

type bgPaint struct {
	Loaded   int `json:"msgsLoaded"`
	InJSONL  int `json:"msgsInJsonl"`
	Rendered int `json:"msgsRenderedAtFirstPaint"`
}

type bgJournalEntry struct {
	PID     flexInt `json:"pid"`
	Start   flexInt `json:"procStart"`
	StartAt flexInt `json:"startedAtEpochMs"`
	bgPaint
}

type bgRosterFile struct {
	Workers map[string]struct {
		SessionID string `json:"sessionId"`
		Marks     []struct {
			Kind string `json:"kind"`
			bgPaint
		} `json:"firedInteractiveMarks"`
	} `json:"workers"`
}

func readSmallJSON(path string, v any) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() > 256<<10 {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(stripBOM(b), v) == nil
}

// bgAttachedSession: a sessão em segundo plano que o terminal `pane` mostra, se der para
// afirmar. false = não há ligação confirmada (o chamador não adivinha).
func bgAttachedSession(pane int, d bgDeps) (string, bool) {
	if d.clients == nil || d.claudeDir == nil {
		return "", false
	}
	dir := d.claudeDir()
	if dir == "" {
		return "", false
	}
	clients := d.clients(pane)
	if len(clients) == 0 {
		return "", false
	}
	// a anexação mais recente de cada cliente do terminal
	var best *bgJournalEntry
	files, _ := filepath.Glob(filepath.Join(dir, "daemon", "attach-journal", "*.json"))
	for _, f := range files {
		var e bgJournalEntry
		if !readSmallJSON(f, &e) || e.Loaded <= 0 {
			continue
		}
		for _, c := range clients {
			if int64(e.PID) == int64(c.PID) && int64(e.Start) == c.Start && (best == nil || e.StartAt >= best.StartAt) {
				e := e
				best = &e
			}
		}
	}
	if best == nil {
		return "", false
	}
	var roster bgRosterFile
	if !readSmallJSON(filepath.Join(dir, "daemon", "roster.json"), &roster) {
		return "", false
	}
	found := ""
	for _, w := range roster.Workers {
		if !agentSessionIDRe.MatchString(w.SessionID) {
			continue
		}
		for _, m := range w.Marks {
			if m.Kind == "content_paint" && m.bgPaint == best.bgPaint {
				if found != "" && found != w.SessionID {
					return "", false // duas tarefas casam: não dá para saber qual
				}
				found = w.SessionID
			}
		}
	}
	return found, found != ""
}
