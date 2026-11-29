//go:build !windows

package tunel

import "errors"

// VerificarAssinatura: só Windows tem Authenticode; em outro sistema nada é aceito.
func VerificarAssinatura(caminho, assinante string) error {
	return errors.New("conferência de assinatura só no Windows")
}
