package tunel

import (
	"context"
	"io"
)

// ProcessoDeTeste: o que um cloudflared falso precisa ter (usado pelos testes de outros pacotes).
type ProcessoDeTeste interface {
	Stderr() io.Reader
	Wait() error
	Matar()
}

// DefinirGanchosDeTeste troca a busca e o lançamento do cloudflared por falsos. Só para testes.
func (g *Gerente) DefinirGanchosDeTeste(localizar func() string, lancar func(ctx context.Context, exe string, args, env []string) (ProcessoDeTeste, error)) {
	g.localizar = localizar
	g.lancar = func(ctx context.Context, exe string, args, env []string) (processo, error) {
		return lancar(ctx, exe, args, env)
	}
}
