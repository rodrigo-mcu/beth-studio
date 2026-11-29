//go:build !windows

package main

import "net/http"

const (
	adminShellFlag       = "--admin-shell"
	adminShellServerFlag = "--admin-shell-server"
)

func adminShellClientMain([]string) int { return 1 }
func adminShellServerMain([]string) int { return 1 }

func (s *server) serveAdminShell(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "só no Windows"})
}
