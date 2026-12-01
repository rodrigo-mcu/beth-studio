package main

// page_event.go — POST /api/log/event: o que a página nota (laço de eventos parado,
// WebSocket sem resposta, erro não tratado, pedido que falhou). Só tipos conhecidos e
// números entram no log; o texto de erro passa por redactText.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type pageEvent struct {
	Kind  string `json:"kind"`
	Mode  string `json:"mode"`  // main | term | sftp | db | tasks | editor
	Start int64  `json:"start"` // ms desde 1970 (relógio da página, o mesmo PC)
	MS    int64  `json:"ms"`
	Code  int    `json:"code"`
	Pane  *int   `json:"pane"`
	Bytes int    `json:"bytes"`
	Route string `json:"route"`
	Name  string `json:"name"`
	Place string `json:"place"`
	Msg   string `json:"msg"`
}

var (
	pageModeRe  = regexp.MustCompile(`^(main|term|sftp|db|tasks|editor)$`)
	pageNameRe  = regexp.MustCompile(`^[A-Za-z]{1,40}$`)
	pagePlaceRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,60}(:\d{1,9}){0,2}$`)
)

// pageEventLine: o log e a linha; nil = tipo desconhecido.
func pageEventLine(e pageEvent) (*diagLog, string) {
	mode := "main"
	if pageModeRe.MatchString(e.Mode) {
		mode = e.Mode
	}
	pane := ""
	if e.Pane != nil && *e.Pane >= 0 {
		pane = fmt.Sprintf(" pane=%d", *e.Pane)
	}
	start := "?"
	if e.Start > 0 {
		start = time.UnixMilli(e.Start).Format(diagStamp)
	}
	when := fmt.Sprintf("janela=%s inicio=%s ms=%d", mode, start, e.MS)
	name := "?"
	if pageNameRe.MatchString(e.Name) {
		name = e.Name
	}
	switch e.Kind {
	case "laco":
		return freezeLog, "PARADA PAGINA " + when + " (o laço de eventos da página não rodou)"
	case "tarefa":
		return freezeLog, "TAREFA LONGA " + when + " origem=" + name
	case "ws_lento":
		return freezeLog, "WS LENTO " + when
	case "ws_mudo":
		return freezeLog, "WS SEM RESPOSTA " + when
	case "erro":
		place := "?"
		if pagePlaceRe.MatchString(e.Place) {
			place = e.Place
		}
		return eventsLog, fmt.Sprintf("ERRO pagina janela=%s nome=%s em=%s msg=%s", mode, name, place, redactText(e.Msg))
	case "fetch":
		route := e.Route
		if i := strings.IndexAny(route, "?#"); i >= 0 {
			route = route[:i]
		}
		return eventsLog, fmt.Sprintf("ERRO fetch janela=%s rota=%s status=%d ms=%d%s", mode, logRoute(route), e.Code, e.MS, pane)
	case "ws_caiu":
		return eventsLog, fmt.Sprintf("WS PAGINA caiu janela=%s codigo=%d aberta_ms=%d", mode, e.Code, e.MS)
	case "ws_abriu":
		return eventsLog, fmt.Sprintf("WS PAGINA abriu janela=%s", mode)
	case "ativo":
		return eventsLog, "ACAO terminal_ativo janela=" + mode + pane
	case "ditado":
		return eventsLog, fmt.Sprintf("ACAO ditado janela=%s%s bytes=%d", mode, pane, e.Bytes)
	}
	return nil, ""
}

func servePageEvent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "use POST application/json", http.StatusBadRequest)
		return
	}
	var req struct {
		Events []pageEvent `json:"events"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil || len(req.Events) > 50 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	for _, e := range req.Events {
		if l, text := pageEventLine(e); l != nil {
			l.note("pagina", "%s", text)
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
