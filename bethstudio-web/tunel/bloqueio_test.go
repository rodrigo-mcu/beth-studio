package tunel

import "testing"

func TestBloqueioLocal(t *testing.T) {
	sim := []string{
		`failed to request quick Tunnel: Post "https://api.trycloudflare.com/tunnel": dial tcp 104.16.230.132:443: connectex: Foi feita uma tentativa de acesso a um soquete de uma maneira que é proibida pelas permissões de acesso.`,
		`dial tcp 198.41.200.23:7844: connectex: An attempt was made to access a socket in a way forbidden by its access permissions.`,
	}
	for _, l := range sim {
		if !BloqueioLocal(l) {
			t.Errorf("devia ver bloqueio local: %q", l)
		}
	}
	if BloqueioLocal(`ERR Failed to dial a quic connection error="timeout: no recent network activity"`) {
		t.Error("timeout de rede não é bloqueio local")
	}
}
