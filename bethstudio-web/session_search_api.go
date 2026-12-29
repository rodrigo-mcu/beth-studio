package main

// session_search_api.go — rota de "Buscar nas sessões".
//
//	POST /api/busca-sessoes {term, fold, word, regex, scopes{...}} -> sessSearchResult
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
