package main

// phone_chat.go — chat nativo para o celular. O celular já está autenticado (servePhoneAuthed);
// aqui só se libera a LEITURA da conversa de um terminal: poll, older e close, e dos arquivos
// que o agente citou nela (files, phone_files.go). Trocar a visão
// (/api/chat/view, padrão, mostrar pensamento) continua só no Studio do PC: o celular guarda a
// escolha dele no próprio aparelho. Nunca vai caminho de arquivo nem texto da conversa a log.

import (
	"encoding/json"
	"net/http"
)

func (s *server) servePhoneChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	h := s.hub
	if h == nil || h.chat == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	if r.URL.Path == "/api/phone/chat/files" {
		s.servePhoneFiles(w, r)
		return
	}
	var body chatPollReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.Pane < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	switch r.URL.Path {
	case "/api/phone/chat/poll":
		writeJSON(w, http.StatusOK, h.chat.Poll(body))
	case "/api/phone/chat/older":
		writeJSON(w, http.StatusOK, h.chat.Older(body.Pane))
	case "/api/phone/chat/questions":
		writeJSON(w, http.StatusOK, h.chat.Questions(body.Pane))
	case "/api/phone/chat/close":
		h.chat.Close(body.Pane)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		http.NotFound(w, r)
	}
}
