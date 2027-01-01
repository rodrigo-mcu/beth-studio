package bethssh

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/asn1"
	"errors"
	"io"
	"math/big"
	"sync"

	"golang.org/x/crypto/ssh"
)

// Delegate é implementado pelo app. As chamadas vêm de goroutines do Go, nunca
// da thread principal, e têm de voltar logo (sem esperar a pessoa).
type Delegate interface {
	// OnHostKey: a chave do servidor. Só HostKeyUnknown espera resposta.
	OnHostKey(key *HostKey)
	// OnQuestion: senha ou pergunta do servidor (2FA).
	OnQuestion(q *Question)
	// OnSign: assinar com a chave externa (Secure Enclave).
	OnSign(r *SignRequest)
	// OnReady: o terminal está aberto.
	OnReady()
	// OnOutput: bytes do terminal. data só vale durante a chamada. Depois de
	// desenhar, chame Session.Ack(len): sem isso a saída para em outputWindow.
	OnOutput(data []byte)
	// OnClose: fim, uma vez só, e nada mais chega depois.
	OnClose(r *Result)
}

// reply guarda uma resposta única; a segunda é ignorada.
type reply[T any] struct {
	once sync.Once
	ch   chan T
}

func newReply[T any]() *reply[T] { return &reply[T]{ch: make(chan T, 1)} }

func (r *reply[T]) send(v T) { r.once.Do(func() { r.ch <- v }) }

func (r *reply[T]) wait(ctx context.Context) (T, error) {
	select {
	case v := <-r.ch:
		return v, nil
	case <-ctx.Done():
		var zero T
		return zero, context.Cause(ctx)
	}
}

// Estados da chave do servidor.
const (
	HostKeyUnknown = 0 // primeira vez: Accept ou Reject
	HostKeySame    = 1 // igual à salva: só informa
	HostKeyChanged = 2 // MUDOU: a conexão já foi recusada, só informa
)

// HostKey é a chave que o servidor apresentou.
type HostKey struct {
	State            int
	Address          string // como no known_hosts: host ou [host]:porta
	KeyType          string
	Fingerprint      string // SHA256:...
	SavedFingerprint string // em HostKeyChanged
	Line             string // linha para guardar em Config.KnownHosts depois de aceitar

	answer *reply[bool]
}

func (h *HostKey) Accept() { h.answer.send(true) }
func (h *HostKey) Reject() { h.answer.send(false) }

// Tipos de pergunta.
const (
	QuestionPassword    = 0 // a senha da conta
	QuestionInteractive = 1 // texto do servidor em Prompt (ex.: código 2FA)
)

// Question é um texto a perguntar. Echo false = campo de senha.
type Question struct {
	Kind        int
	Title       string // do servidor; trate como texto de terceiro
	Instruction string // idem
	Prompt      string // idem
	Echo        bool
	Retry       bool // a resposta anterior foi recusada

	answer *reply[*string]
}

func (q *Question) Reply(text string) { q.answer.send(&text) }
func (q *Question) Cancel()           { q.answer.send(nil) }

// SignRequest pede a assinatura ECDSA P-256 com SHA-256 de Data.
type SignRequest struct {
	PublicKey []byte // X9.63, a mesma de AddExternalP256
	Data      []byte // a mensagem inteira, sem hash

	answer *reply[[]byte]
}

// Reply recebe a assinatura em DER (o formato do SecKeyCreateSignature).
func (r *SignRequest) Reply(der []byte) { r.answer.send(bytes.Clone(der)) }

// Cancel: a pessoa recusou o Face ID ou a chave não existe mais.
func (r *SignRequest) Cancel() { r.answer.send(nil) }

var errCancelled = errors.New("cancelled by the user")

// externalSigner assina por Delegate.OnSign.
type externalSigner struct {
	s    *Session
	x963 []byte
	pub  ssh.PublicKey
}

func (e *externalSigner) PublicKey() ssh.PublicKey { return e.pub }

func (e *externalSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	r := &SignRequest{PublicKey: bytes.Clone(e.x963), Data: bytes.Clone(data), answer: newReply[[]byte]()}
	der, err := ask(e.s, r.answer, func() { e.s.delegate.OnSign(r) })
	if err != nil {
		return nil, err
	}
	if len(der) == 0 {
		return nil, e.s.userCancelled()
	}
	var sig struct{ R, S *big.Int }
	if rest, err := asn1.Unmarshal(der, &sig); err != nil || len(rest) != 0 {
		return nil, errors.New("external signature is not DER")
	}
	// Confere aqui: uma assinatura errada vira erro claro, não "acesso negado".
	k := e.pub.(ssh.CryptoPublicKey).CryptoPublicKey().(*ecdsa.PublicKey)
	sum := sha256.Sum256(data)
	if !ecdsa.Verify(k, sum[:], sig.R, sig.S) {
		return nil, errors.New("external signature does not match the key")
	}
	return &ssh.Signature{Format: ssh.KeyAlgoECDSA256, Blob: ssh.Marshal(sig)}, nil
}
