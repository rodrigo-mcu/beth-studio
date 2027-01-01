package bethssh

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Config descreve uma conexão. Preencha, entregue a NewSession e não reutilize.
type Config struct {
	Host string
	Port int // 0 = 22
	User string

	// KnownHosts: linhas no formato known_hosts do OpenSSH (HostKey.Line).
	KnownHosts string

	// Command vazio abre o shell de login; senão executa o comando no PTY (ex.: tmux).
	Command string

	Cols int // 0 = 80
	Rows int // 0 = 24

	// TimeoutMs: prazo de conexão e de login, sem contar o tempo em que a
	// pessoa está respondendo. 0 = 20 s.
	TimeoutMs int
	// KeepAliveMs: intervalo do keepalive; 3 sem resposta derrubam a sessão. 0 = 15 s.
	KeepAliveMs int

	password string
	signers  []ssh.Signer
	external [][]byte // chaves públicas X9.63 assinadas fora
}

func NewConfig() *Config { return &Config{} }

// SetPassword guarda a senha para uma tentativa. Recusada, a próxima é perguntada.
func (c *Config) SetPassword(password string) { c.password = password }

// Erros de AddPrivateKey, para o app distinguir sem ler o texto.
const (
	KeyOK              = 0
	KeyInvalid         = 1
	KeyNeedsPassphrase = 2
	KeyWrongPassphrase = 3
)

// AddPrivateKey acrescenta uma chave OpenSSH ou PEM (Ed25519, RSA, ECDSA).
// Devolve KeyOK ou o motivo da recusa.
func (c *Config) AddPrivateKey(pem []byte, passphrase string) int {
	s, code := parseKey(pem, passphrase)
	if code == KeyOK {
		c.signers = append(c.signers, s)
	}
	return code
}

func parseKey(pem []byte, passphrase string) (ssh.Signer, int) {
	pem = bytes.Clone(pem)
	s, err := ssh.ParsePrivateKey(pem)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, KeyNeedsPassphrase
		}
		s, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(passphrase))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, KeyWrongPassphrase
		}
	}
	if err != nil {
		return nil, KeyInvalid
	}
	return s, KeyOK
}

// AddExternalP256 acrescenta uma chave P-256 que mora fora daqui (Secure
// Enclave). publicKey é o ponto X9.63 sem compressão (65 bytes). Cada
// assinatura chega em Delegate.OnSign.
func (c *Config) AddExternalP256(publicKey []byte) error {
	if _, err := p256(publicKey); err != nil {
		return err
	}
	c.external = append(c.external, bytes.Clone(publicKey))
	return nil
}

func p256(x963 []byte) (ssh.PublicKey, error) {
	k, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), x963)
	if err != nil {
		return nil, errors.New("invalid P-256 public key")
	}
	return ssh.NewPublicKey(k)
}

// PublicLineP256 devolve a linha do authorized_keys de uma chave do Secure Enclave.
func PublicLineP256(publicKey []byte, comment string) (string, error) {
	k, err := p256(publicKey)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	comment = strings.Join(strings.Fields(comment), " ") // nunca uma segunda linha
	if comment != "" {
		line += " " + comment
	}
	return line, nil
}

func orDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func (c *Config) timeout() time.Duration {
	return time.Duration(orDefault(c.TimeoutMs, 20000)) * time.Millisecond
}

func (c *Config) keepAlive() time.Duration {
	return time.Duration(orDefault(c.KeepAliveMs, 15000)) * time.Millisecond
}
