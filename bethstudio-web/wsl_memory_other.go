//go:build !windows

package main

import "net/http"

func (s *server) serveWSLMemory(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "só no Windows"})
}
