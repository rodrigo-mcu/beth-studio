package main

// session_search_api.go — rota de "Buscar nas sessões".
//
//	POST /api/busca-sessoes {term, fold, word, regex, scopes{...}} -> sessSearchResult
//	POST /api/busca-sessoes/apagar {session, pane}    -> {undo}  (session_delete.go)
//	POST /api/busca-sessoes/desfazer {undo}           -> {ok}
//
// Só no Studio deste computador (nunca pelo Studio remoto nem pelo token de agente da ponte):
// devolve conteúdo de sessão, que é privado. O termo e os trechos não vão para log.

import (
	"encoding/json"
	"net/http"
)

func (s *server) serveSessionSearch(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A busca nas sessões só existe no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path != "/api/busca-sessoes" {
		s.serveSessionDelete(w, r, defaultSessSearchDeps(h))
		return
	}
	var req sessSearchReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	res, err := searchSessions(defaultSessSearchDeps(h), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) serveSessionDelete(w http.ResponseWriter, r *http.Request, d sessSearchDeps) {
	var req struct {
		Session string `json:"session"`
		Pane    int    `json:"pane"`
		Undo    string `json:"undo"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	out := map[string]any{"ok": true}
	var err error
	switch r.URL.Path {
	case "/api/busca-sessoes/apagar":
		out["undo"], err = sessionTrash.apagar(d, req.Session, req.Pane)
	case "/api/busca-sessoes/desfazer":
		err = sessionTrash.desfazer(d, req.Undo)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	d.logf("SESSAO %s sessao=%s terminal=%d", r.URL.Path[len("/api/busca-sessoes/"):], sid8(req.Session), req.Pane)
	writeJSON(w, http.StatusOK, out)
}
