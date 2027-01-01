package bethssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const (
	// outputWindow: bytes entregues e ainda não confirmados por Ack. Cheio, o Go
	// para de ler e a janela do SSH segura o servidor: a memória não cresce.
	outputWindow = 512 << 10
	// inputLimit: bytes digitados ou colados à espera da rede.
	inputLimit = 4 << 20
	// keepAliveMisses: keepalives sem resposta até dar a conexão por perdida.
	keepAliveMisses = 3
	maxQuestions    = 3
)

// Por que a sessão acabou (Result.Code).
const (
	CloseExit            = 0 // o shell ou comando terminou; veja ExitStatus
	CloseUser            = 1 // Session.Close
	CloseLost            = 2 // a conexão caiu depois de aberta
	CloseTimeout         = 3 // o prazo acabou antes de abrir
	CloseNetwork         = 4 // não conectou: endereço, porta, rede
	CloseHostKeyChanged  = 5
	CloseHostKeyRejected = 6
	CloseAuth            = 7 // usuário, senha ou chave recusados
	CloseCancelled       = 8 // a pessoa cancelou uma pergunta ou o Face ID
	CloseProtocol        = 9 // o servidor respondeu algo que não serve
)

// Result diz como a sessão terminou.
type Result struct {
	Code       int
	ExitStatus int    // só em CloseExit; -1 se o servidor não informou
	Signal     string // se um sinal encerrou o processo, sem "SIG"
	Message    string // técnico, para o log
}

// closeError leva um código até o Result.
type closeError struct {
	code int
	msg  string
}

func (e *closeError) Error() string { return e.msg }

// Session é uma conexão com um terminal. Não se reabre: crie outra.
type Session struct {
	cfg      *Config
	delegate Delegate
	addr     string // host:porta

	ctx    context.Context
	cancel context.CancelCauseFunc
	start  sync.Once

	watchdog *watchdog
	known    []ssh.PublicKey // só a goroutine do handshake mexe

	out window

	mu     sync.Mutex
	client *ssh.Client
	ready  bool
	input  []byte
	size   [2]int // colunas, linhas
	resize bool
	algos  string
	wake   chan struct{} // há entrada ou tamanho novo
}

func NewSession(cfg *Config, delegate Delegate) *Session {
	c := *cfg
	s := &Session{
		cfg: &c, delegate: delegate,
		addr: net.JoinHostPort(strings.Trim(c.Host, "[] "), strconv.Itoa(orDefault(c.Port, 22))),
		size: [2]int{orDefault(c.Cols, 80), orDefault(c.Rows, 24)},
		wake: make(chan struct{}, 1),
	}
	s.ctx, s.cancel = context.WithCancelCause(context.Background())
	s.out.free = make(chan struct{}, 1)
	return s
}

// Start conecta em segundo plano e volta na hora. OnClose sempre chega.
func (s *Session) Start() {
	s.start.Do(func() {
		go func() {
			r := s.run()
			s.cancel(&closeError{CloseUser, "finished"})
			s.delegate.OnClose(r)
		}()
	})
}

// Close encerra em qualquer etapa e volta na hora.
func (s *Session) Close() { s.cancel(&closeError{CloseUser, "closed by the app"}) }

// Send enfileira o que foi digitado ou colado. false = não está aberta ou a fila encheu.
func (s *Session) Send(data []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.ctx.Err() != nil || len(s.input)+len(data) > inputLimit {
		return false
	}
	s.input = append(s.input, data...)
	s.poke()
	return true
}

// Resize muda o tamanho do terminal. Vários seguidos viram um só, o último.
func (s *Session) Resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.size != [2]int{cols, rows} {
		s.size, s.resize = [2]int{cols, rows}, true
		s.poke()
	}
}

func (s *Session) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Ack confirma n bytes de OnOutput já desenhados.
func (s *Session) Ack(n int) { s.out.ack(n) }

// Algorithms: o que foi negociado, para a tela de detalhes e o log.
func (s *Session) Algorithms() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.algos
}

// Probe confere a conexão ao voltar do segundo plano: sem resposta em
// timeoutMs, a sessão termina com CloseLost. Volta na hora.
func (s *Session) Probe(timeoutMs int) {
	s.mu.Lock()
	cl := s.client
	s.mu.Unlock()
	if cl == nil || s.ctx.Err() != nil {
		return
	}
	go func() {
		if !alive(s.ctx, cl, time.Duration(orDefault(timeoutMs, 3000))*time.Millisecond) {
			s.cancel(&closeError{CloseLost, "no answer to the probe"})
		}
	}()
}

// run faz tudo e só volta quando as goroutines da sessão acabaram.
func (s *Session) run() *Result {
	var wg sync.WaitGroup
	defer wg.Wait()

	s.watchdog = newWatchdog(s.cfg.timeout(), func() { s.cancel(&closeError{CloseTimeout, "timed out"}) })
	defer s.watchdog.stop()

	if s.cfg.Host == "" || s.cfg.User == "" {
		return &Result{Code: CloseNetwork, Message: "missing host or user"}
	}
	conn, err := (&net.Dialer{}).DialContext(s.ctx, "tcp", s.addr)
	if err != nil {
		return s.failure(err, CloseNetwork)
	}
	// Daqui em diante, cancelar fecha o socket, e isso solta qualquer leitura ou escrita.
	over := make(chan struct{})
	defer close(over)
	wg.Go(func() {
		select {
		case <-s.ctx.Done():
		case <-over:
		}
		conn.Close()
	})

	cc, err := s.clientConfig()
	if err != nil {
		return s.failure(err, CloseProtocol)
	}
	sc, chans, reqs, err := ssh.NewClientConn(conn, s.addr, cc)
	if err != nil {
		return s.failure(err, CloseProtocol)
	}
	client := ssh.NewClient(sc, chans, reqs)
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return s.failure(err, CloseProtocol)
	}
	defer sess.Close()
	stdin, err := sess.StdinPipe()
	if err != nil {
		return s.failure(err, CloseProtocol)
	}
	sess.Stdout, sess.Stderr = outputWriter{s}, outputWriter{s}

	s.mu.Lock()
	size := s.size
	s.resize = false
	s.mu.Unlock()
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 38400, ssh.TTY_OP_OSPEED: 38400}
	if err := sess.RequestPty("xterm-256color", size[1], size[0], modes); err != nil {
		return s.failure(fmt.Errorf("pty: %w", err), CloseProtocol)
	}

	// A saída pode chegar junto com a resposta do pedido: OnReady vem antes dela.
	s.out.hold()
	if s.cfg.Command != "" {
		err = sess.Start(s.cfg.Command)
	} else {
		err = sess.Shell()
	}
	if err != nil {
		s.out.release()
		return s.failure(fmt.Errorf("shell: %w", err), CloseProtocol)
	}
	s.watchdog.stop()
	s.mu.Lock()
	s.client, s.ready = client, true
	if m, ok := client.Conn.(ssh.AlgorithmsConnMetadata); ok {
		a := m.Algorithms()
		s.algos = fmt.Sprintf("kex=%s hostkey=%s cipher=%s mac=%s", a.KeyExchange, a.HostKey, a.Read.Cipher, a.Read.MAC)
	}
	s.mu.Unlock()
	s.delegate.OnReady()
	s.out.release()

	serving, stopServing := context.WithCancel(s.ctx)
	wg.Go(func() { s.writeLoop(serving, stdin, sess) })
	wg.Go(func() { s.keepAliveLoop(serving, client) })

	err = sess.Wait()
	stopServing()
	s.mu.Lock()
	s.ready = false
	s.mu.Unlock()
	return s.finished(err)
}

// finished traduz o fim de uma sessão que abriu.
func (s *Session) finished(err error) *Result {
	var exit *ssh.ExitError
	var missing *ssh.ExitMissingError
	switch {
	case err == nil:
		return &Result{Code: CloseExit}
	case errors.As(err, &exit):
		return &Result{Code: CloseExit, ExitStatus: exit.ExitStatus(), Signal: exit.Signal()}
	case s.ctx.Err() != nil:
		return s.failure(err, CloseLost)
	case errors.As(err, &missing):
		// Canal fechado sem código: com a conexão ainda viva, foi o servidor que encerrou.
		if alive(s.ctx, s.client, time.Second) {
			return &Result{Code: CloseExit, ExitStatus: -1, Message: err.Error()}
		}
	}
	return s.failure(err, CloseLost)
}

// failure: o cancelamento (app, prazo, pergunta) vale mais que o erro que ele provocou.
func (s *Session) failure(err error, code int) *Result {
	var ce *closeError
	if s.ctx.Err() != nil && errors.As(context.Cause(s.ctx), &ce) {
		return &Result{Code: ce.code, ExitStatus: -1, Message: ce.msg}
	}
	if errors.As(err, &ce) {
		return &Result{Code: ce.code, ExitStatus: -1, Message: ce.msg}
	}
	if strings.Contains(err.Error(), "unable to authenticate") {
		code = CloseAuth
	}
	return &Result{Code: code, ExitStatus: -1, Message: err.Error()}
}

func (s *Session) userCancelled() error {
	s.cancel(&closeError{CloseCancelled, errCancelled.Error()})
	return errCancelled
}

// ask entrega um pedido ao app e espera a resposta com o prazo parado.
func ask[T any](s *Session, r *reply[T], deliver func()) (T, error) {
	s.watchdog.pause()
	defer s.watchdog.resume()
	deliver()
	return r.wait(s.ctx)
}

func (s *Session) clientConfig() (*ssh.ClientConfig, error) {
	known, err := knownKeys(s.cfg.KnownHosts, s.addr)
	if err != nil {
		return nil, err
	}
	s.known = known
	algos := ssh.SupportedAlgorithms() // sem SHA-1 em assinatura, sem CBC
	return &ssh.ClientConfig{
		Config:            ssh.Config{KeyExchanges: algos.KeyExchanges, Ciphers: algos.Ciphers, MACs: algos.MACs},
		User:              s.cfg.User,
		ClientVersion:     "SSH-2.0-BethStudio",
		HostKeyAlgorithms: hostKeyAlgorithms(known, algos.HostKeys),
		HostKeyCallback:   s.checkHostKey,
		Auth:              s.authMethods(),
	}, nil
}

// --- chave do servidor ---

func knownKeys(text, addr string) ([]ssh.PublicKey, error) {
	want := knownhosts.Normalize(addr)
	var keys []ssh.PublicKey
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		marker, hosts, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
		if err != nil {
			// Ignorar uma linha estragada faria um servidor conhecido parecer novo.
			return nil, errors.New("known_hosts has an invalid line")
		}
		if marker == "" && slices.Contains(hosts, want) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// hostKeyAlgorithms pede primeiro os tipos já salvos: um servidor com várias
// chaves responde com a conhecida. Os outros continuam na lista, para que um
// servidor que só tem outro tipo apareça como "mudou", e não como erro de algoritmo.
func hostKeyAlgorithms(known []ssh.PublicKey, supported []string) []string {
	var plain, first, rest []string
	for _, a := range supported {
		if !strings.Contains(a, "-cert-") { // certificados de servidor: não nesta versão
			plain = append(plain, a)
		}
	}
	for _, a := range plain {
		match := slices.ContainsFunc(known, func(k ssh.PublicKey) bool {
			return k.Type() == a || (k.Type() == ssh.KeyAlgoRSA && strings.HasPrefix(a, "rsa-sha2-"))
		})
		if match {
			first = append(first, a)
		} else {
			rest = append(rest, a)
		}
	}
	return append(first, rest...)
}

// checkHostKey roda no handshake e em cada troca de chaves da mesma conexão.
func (s *Session) checkHostKey(_ string, _ net.Addr, key ssh.PublicKey) error {
	h := &HostKey{
		Address: knownhosts.Normalize(s.addr), KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key),
		Line: knownhosts.Line([]string{s.addr}, key), answer: newReply[bool](),
	}
	wire := key.Marshal()
	rekey := s.isReady()
	for _, k := range s.known {
		if bytes.Equal(k.Marshal(), wire) {
			if !rekey {
				h.State = HostKeySame
				s.delegate.OnHostKey(h)
			}
			return nil
		}
	}
	if len(s.known) > 0 {
		h.State, h.SavedFingerprint = HostKeyChanged, ssh.FingerprintSHA256(s.known[0])
		s.delegate.OnHostKey(h)
		err := &closeError{CloseHostKeyChanged, "host key changed"}
		s.cancel(err)
		return err
	}
	ok, err := ask(s, h.answer, func() { s.delegate.OnHostKey(h) })
	if err != nil {
		return err
	}
	if !ok {
		err := &closeError{CloseHostKeyRejected, "host key rejected"}
		s.cancel(err)
		return err
	}
	s.known = append(s.known, key)
	return nil
}

func (s *Session) isReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready
}

// --- login ---

func (s *Session) authMethods() []ssh.AuthMethod {
	var methods []ssh.AuthMethod
	signers := slices.Clone(s.cfg.signers)
	for _, x := range s.cfg.external {
		if pub, err := p256(x); err == nil {
			signers = append(signers, &externalSigner{s, x, pub})
		}
	}
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}

	saved, asked := s.cfg.password, 0
	password := func() (string, error) {
		if p := saved; p != "" {
			saved = ""
			asked++
			return p, nil
		}
		if asked >= maxQuestions {
			return "", &closeError{CloseAuth, "password refused"}
		}
		asked++
		return s.question(&Question{Kind: QuestionPassword, Retry: asked > 1})
	}
	interactive := func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		answers := make([]string, len(questions))
		for i, q := range questions {
			var err error
			if !echos[i] && isPasswordPrompt(q) {
				answers[i], err = password()
			} else {
				answers[i], err = s.question(&Question{
					Kind: QuestionInteractive, Title: name, Instruction: instruction, Prompt: q, Echo: echos[i],
				})
			}
			if err != nil {
				return nil, err
			}
		}
		return answers, nil
	}
	return append(methods,
		ssh.RetryableAuthMethod(ssh.PasswordCallback(password), maxQuestions),
		ssh.RetryableAuthMethod(ssh.KeyboardInteractive(interactive), maxQuestions))
}

// isPasswordPrompt: "Password:", "user@host's password:", "Senha:". Um texto
// que fale também em código ou "one-time" é 2FA e vai para a pessoa.
func isPasswordPrompt(q string) bool {
	q = strings.ToLower(q)
	for _, w := range []string{"one-time", "one time", "otp", "code", "token", "código", "new "} {
		if strings.Contains(q, w) {
			return false
		}
	}
	return strings.Contains(q, "password") || strings.Contains(q, "senha")
}

func (s *Session) question(q *Question) (string, error) {
	q.answer = newReply[*string]()
	a, err := ask(s, q.answer, func() { s.delegate.OnQuestion(q) })
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", s.userCancelled()
	}
	return *a, nil
}
