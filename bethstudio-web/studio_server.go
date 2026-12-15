package main

// studio_server.go — modo servidor (--server; padrão no Linux, onde não há
// janela): o Studio sobe e vigia o host como sempre, mas não abre janela nem
// bandeja. A página continua só em 127.0.0.1; de outro PC ela abre por um
// túnel SSH (docs/LINUX.md).
//
// O token da página fica guardado (studio-token, só o dono lê) para o endereço
// valer depois de reiniciar o serviço, e o endereço completo vai para
// studio-url (só o dono lê), nunca para o log.

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

const (
	serverTokenFile = "studio-token"
	serverURLFile   = "studio-url"
)

// serverToken: o token guardado em <dados>/studio-token; sem arquivo válido,
// um novo, gravado com permissão 0600.
func serverToken(dir string) string {
	p := filepath.Join(dir, serverTokenFile)
	if b, err := os.ReadFile(p); err == nil {
		if t := strings.TrimSpace(string(b)); validServerToken(t) {
			if st, err := os.Stat(p); err == nil && st.Mode().Perm()&0o077 != 0 {
				_ = os.Chmod(p, 0o600)
			}
			return t
		}
	}
	t := randomToken()
	_ = os.MkdirAll(dir, 0o700)
	_ = writeDurablePerm(p, []byte(t+"\n"), 0o600)
	return t
}

// validServerToken: 48 dígitos hex, como randomToken.
func validServerToken(t string) bool {
	if len(t) != 48 {
		return false
	}
	_, err := hex.DecodeString(t)
	return err == nil
}

// writeServerURL grava o endereço da página (com o token) para o dono abrir.
func writeServerURL(dir, url string) (string, error) {
	p := filepath.Join(dir, serverURLFile)
	return p, writeDurablePerm(p, []byte(url+"\n"), 0o600)
}

func removeServerURL(dir string) { _ = os.Remove(filepath.Join(dir, serverURLFile)) }
