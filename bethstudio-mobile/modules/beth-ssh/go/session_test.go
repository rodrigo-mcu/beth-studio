package bethssh

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const wait = 10 * time.Second

// app faz o papel do Swift.
type app struct {
	t    testing.TB
	s    *Session
	hold bool // não confirma a saída

	onKey  func(*HostKey)
	onAsk  func(*Question)
	onSign func(*SignRequest)

	mu      sync.Mutex
	out     bytes.Buffer
	total   int
	keys    []*HostKey
	asked   []*Question
	signs   int
	changed chan struct{}
	ready   chan struct{}
	closed  chan *Result
}

func newApp(t testing.TB) *app {
	return &app{t: t, changed: make(chan struct{}, 1), ready: make(chan struct{}), closed: make(chan *Result, 2)}
}

func (a *app) OnHostKey(k *HostKey) {
	a.mu.Lock()
	a.keys = append(a.keys, k)
	a.mu.Unlock()
	if a.onKey != nil {
		a.onKey(k)
	} else if k.State == HostKeyUnknown {
		k.Accept()
	}
}

func (a *app) OnQuestion(q *Question) {
	a.mu.Lock()
	a.asked = append(a.asked, q)
	a.mu.Unlock()
	if a.onAsk != nil {
		a.onAsk(q)
	} else {
		q.Cancel()
	}
}

func (a *app) OnSign(r *SignRequest) {
	a.mu.Lock()
	a.signs++
	a.mu.Unlock()
	a.onSign(r)
}
func (a *app) OnReady() { close(a.ready) }
func (a *app) OnOutput(p []byte) {
	a.mu.Lock()
	a.total += len(p)
	if a.out.Len() < 1<<20 {
		a.out.Write(p)
	}
	a.mu.Unlock()
	if !a.hold {
		a.s.Ack(len(p))
	}
	select {
	case a.changed <- struct{}{}:
	default:
	}
}
func (a *app) OnClose(r *Result) { a.closed <- r }

func (a *app) text() string { a.mu.Lock(); defer a.mu.Unlock(); return a.out.String() }

func (a *app) waitText(want string) {
	a.t.Helper()
	deadline := time.After(wait)
	for !strings.Contains(a.text(), want) {
		select {
		case <-a.changed:
		case r := <-a.closed:
			a.closed <- r
			if strings.Contains(a.text(), want) {
				return
			}
			a.t.Fatalf("fechou (%+v) antes de %q; saída: %q", *r, want, a.text())
		case <-deadline:
			a.t.Fatalf("sem %q; saída: %q", want, a.text())
		}
	}
}

func (a *app) waitReady() {
	a.t.Helper()
	select {
	case <-a.ready:
	case r := <-a.closed:
		a.t.Fatalf("fechou antes de abrir: %+v", *r)
	case <-time.After(wait):
		a.t.Fatal("não abriu")
	}
}

func (a *app) waitClose(code int) *Result {
	a.t.Helper()
	select {
	case r := <-a.closed:
		if r.Code != code {
			a.t.Fatalf("código %d, esperava %d (%s)", r.Code, code, r.Message)
		}
		if strings.Contains(r.Message, fakePassword) {
			a.t.Fatal("senha na mensagem")
		}
		return r
	case <-time.After(wait):
		a.t.Fatal("não fechou")
		return nil
	}
}

func (f *fakeServer) config() *Config {
	f.start.Do(func() { f.wg.Go(f.accept) })
	c := NewConfig()
	c.Host, c.Port, c.User = f.host, f.port, "ana"
	c.Cols, c.Rows = 100, 40
	return c
}

func (f *fakeServer) passwordConfig() *Config {
	c := f.config()
	c.SetPassword(fakePassword)
	return c
}

func (a *app) open(c *Config) *app {
	a.s = NewSession(c, a)
	a.s.Start()
	return a
}

// noLeak confere que as goroutines voltaram ao número de antes.
func noLeak(t *testing.T) {
	t.Helper()
	before := runtime.NumGoroutine()
	t.Cleanup(func() {
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if runtime.NumGoroutine() <= before {
				return
			}
			if time.Now().After(end) {
				buf := make([]byte, 1<<16)
				t.Fatalf("goroutines: %d -> %d\n%s", before, runtime.NumGoroutine(), buf[:runtime.Stack(buf, true)])
			}
		}
	})
}

func TestShell(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	a := newApp(t).open(f.passwordConfig())
	a.waitReady()
	a.waitText("size:100x40")
	if f.terms[0] != "xterm-256color" {
		t.Fatal(f.terms)
	}
	// acentos e bytes de controle passam intactos, e quem chamou pode reusar o buffer
	in := []byte("olá\x1b[A\x00\xff")
	if !a.s.Send(in) {
		t.Fatal("Send recusou")
	}
	clear(in)
	a.waitText("olá\x1b[A\x00\xff")
	for i := 1; i <= 50; i++ {
		a.s.Resize(100+i, 40)
	}
	a.waitText("size:150x40")
	if !strings.Contains(a.s.Algorithms(), "kex=mlkem768x25519-sha256") {
		t.Fatal(a.s.Algorithms())
	}
	a.s.Send([]byte("exit 7"))
	if r := a.waitClose(CloseExit); r.ExitStatus != 7 {
		t.Fatal(r.ExitStatus)
	}
	if a.s.Send([]byte("x")) {
		t.Fatal("aceitou entrada depois do fim")
	}
	a.s.Close()
	a.s.Resize(1, 1)
	a.s.Probe(10)
	if len(a.closed) != 0 {
		t.Fatal("OnClose duas vezes")
	}
}

func TestCommandAndMissingExitStatus(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	c := f.passwordConfig()
	c.Command = "tmux new -A -s beth"
	a := newApp(t).open(c)
	a.waitText("cmd:tmux new -A -s beth")
	a.waitClose(CloseExit)

	a = newApp(t).open(f.passwordConfig())
	a.waitText("pronto")
	a.s.Send([]byte("die"))
	if r := a.waitClose(CloseExit); r.ExitStatus != -1 {
		t.Fatal(r.ExitStatus)
	}
}

func TestHostKey(t *testing.T) {
	noLeak(t)
	_, ed := newSigner(t, "ed25519")
	_, ed2 := newSigner(t, "ed25519")
	_, ec := newSigner(t, "ecdsa")
	_, rs := newSigner(t, "rsa")
	line := func(f *fakeServer, k ssh.Signer) string {
		return fmt.Sprintf("# comentário\n[%s]:%d %s", f.host, f.port, ssh.MarshalAuthorizedKey(k.PublicKey()))
	}

	t.Run("primeira vez, depois igual", func(t *testing.T) {
		f := newServer(t, ed)
		a := newApp(t).open(f.passwordConfig())
		a.waitReady()
		k := a.keys[0]
		if len(a.keys) != 1 || k.State != HostKeyUnknown || k.Fingerprint != ssh.FingerprintSHA256(ed.PublicKey()) {
			t.Fatalf("%+v", *k)
		}
		a.s.Close()
		a.waitClose(CloseUser)
		c := f.passwordConfig()
		c.KnownHosts = k.Line // o que o app guarda serve na próxima
		a = newApp(t).open(c)
		a.waitReady()
		if len(a.keys) != 1 || a.keys[0].State != HostKeySame {
			t.Fatalf("%+v", *a.keys[0])
		}
		a.s.Close()
		a.waitClose(CloseUser)
	})
	t.Run("recusada", func(t *testing.T) {
		f := newServer(t, ed)
		asked := false
		f.cfg.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { asked = true; return nil, nil }
		a := newApp(t)
		a.onKey = func(k *HostKey) { k.Reject(); k.Accept() } // vale a primeira resposta
		a.open(f.passwordConfig()).waitClose(CloseHostKeyRejected)
		if asked {
			t.Fatal("a senha saiu antes de confirmar o servidor")
		}
	})
	for name, saved := range map[string]ssh.Signer{"mudou": ed2, "mudou de tipo": rs} {
		t.Run(name, func(t *testing.T) {
			f := newServer(t, ed)
			asked := false
			f.cfg.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { asked = true; return nil, nil }
			c := f.passwordConfig()
			c.KnownHosts = line(f, saved)
			a := newApp(t)
			a.onKey = func(k *HostKey) { k.Accept() } // aceitar não pode adiantar
			a.open(c).waitClose(CloseHostKeyChanged)
			k := a.keys[0]
			if asked || k.State != HostKeyChanged || k.SavedFingerprint != ssh.FingerprintSHA256(saved.PublicKey()) {
				t.Fatalf("asked=%v %+v", asked, *k)
			}
		})
	}
	t.Run("servidor com várias chaves usa a salva", func(t *testing.T) {
		for _, saved := range []ssh.Signer{ed, ec, rs} {
			f := newServer(t, ed, ec, rs)
			c := f.passwordConfig()
			c.KnownHosts = line(f, saved)
			a := newApp(t).open(c)
			a.waitReady()
			if a.keys[0].State != HostKeySame || a.keys[0].KeyType != saved.PublicKey().Type() {
				t.Fatalf("%+v", *a.keys[0])
			}
			a.s.Close()
			a.waitClose(CloseUser)
		}
	})
	t.Run("linha estragada não vira servidor novo", func(t *testing.T) {
		f := newServer(t, ed)
		c := f.passwordConfig()
		c.KnownHosts = "host ssh-ed25519 !!!"
		newApp(t).open(c).waitClose(CloseProtocol)
	})
	t.Run("nova troca de chaves não pergunta de novo", func(t *testing.T) {
		f := newServer(t, ed)
		f.cfg.RekeyThreshold = 64 << 10
		f.handle = func(ch ssh.Channel, _ string, _ <-chan [2]uint32) uint32 {
			io.Copy(ch, io.LimitReader(zeros{}, 2<<20))
			return 0
		}
		a := newApp(t).open(f.passwordConfig())
		a.waitClose(CloseExit)
		if len(a.keys) != 1 || a.total != 2<<20 {
			t.Fatalf("perguntas=%d bytes=%d", len(a.keys), a.total)
		}
	})
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func (f *fakeServer) onlyKey(pub ssh.PublicKey) {
	f.cfg.PasswordCallback = nil
	f.cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if bytes.Equal(k.Marshal(), pub.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("no")
	}
}

func TestPrivateKeys(t *testing.T) {
	noLeak(t)
	for _, kind := range []string{"ed25519", "rsa", "ecdsa", "ecdsa384"} {
		for _, pass := range []string{"", "frase falsa"} {
			t.Run(kind+"/"+pass, func(t *testing.T) {
				k, signer := newSigner(t, kind)
				f := newServer(t)
				f.onlyKey(signer.PublicKey())
				c := f.config()
				pem := keyPEM(t, k, pass)
				if pass != "" {
					if got := c.AddPrivateKey(pem, ""); got != KeyNeedsPassphrase {
						t.Fatal(got)
					}
					if got := c.AddPrivateKey(pem, "outra"); got != KeyWrongPassphrase {
						t.Fatal(got)
					}
				}
				if got := c.AddPrivateKey(pem, pass); got != KeyOK {
					t.Fatal(got)
				}
				a := newApp(t).open(c)
				a.waitReady()
				a.s.Close()
				a.waitClose(CloseUser)
			})
		}
	}
	if got := NewConfig().AddPrivateKey([]byte("lixo"), ""); got != KeyInvalid {
		t.Fatal(got)
	}
}

// A chave do Secure Enclave, feita aqui por uma P-256 comum.
func TestExternalSigner(t *testing.T) {
	noLeak(t)
	raw, signer := newSigner(t, "ecdsa")
	priv := raw.(*ecdsa.PrivateKey)
	x963, err := priv.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	line, err := PublicLineP256(x963, "iPhone\nda Ana")
	if err != nil || strings.Contains(line, "\n") || !strings.HasSuffix(line, " iPhone da Ana") {
		t.Fatal(line, err)
	}
	if pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line)); err != nil || !bytes.Equal(pub.Marshal(), signer.PublicKey().Marshal()) {
		t.Fatal(err)
	}
	if NewConfig().AddExternalP256(x963[:64]) == nil {
		t.Fatal("aceitou chave estragada")
	}
	sign := func(r *SignRequest) {
		sum := sha256.Sum256(r.Data)
		der, _ := ecdsa.SignASN1(rand.Reader, priv, sum[:])
		r.Reply(der)
		clear(der) // a memória do Swift não vale depois da chamada
	}
	open := func(f *fakeServer, fn func(*SignRequest)) *app {
		c := f.config()
		if err := c.AddExternalP256(x963); err != nil {
			t.Fatal(err)
		}
		a := newApp(t)
		a.onSign = func(r *SignRequest) { go fn(r) }
		return a.open(c)
	}
	f := newServer(t)
	f.onlyKey(signer.PublicKey())
	a := open(f, sign)
	a.waitReady()
	if a.signs != 1 {
		t.Fatal("Face ID pedido", a.signs, "vezes")
	}
	a.s.Close()
	a.waitClose(CloseUser)

	open(f, func(r *SignRequest) { r.Cancel() }).waitClose(CloseCancelled)
	a = open(f, func(r *SignRequest) { r.Reply([]byte("lixo")) })
	a.onAsk = nil
	if r := a.waitCloseAny(); r.Code == CloseExit {
		t.Fatal("aceitou assinatura estragada")
	}

	// chave que o servidor não conhece: nem pede o Face ID
	other := newServer(t)
	_, unknown := newSigner(t, "ecdsa")
	other.onlyKey(unknown.PublicKey())
	a = open(other, sign)
	a.waitClose(CloseAuth)
	if a.signs != 0 {
		t.Fatal("pediu Face ID sem precisar")
	}
}

func (a *app) waitCloseAny() *Result {
	a.t.Helper()
	select {
	case r := <-a.closed:
		return r
	case <-time.After(wait):
		a.t.Fatal("não fechou")
		return nil
	}
}

func TestPasswordQuestions(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	c := f.config()
	c.SetPassword("errada")
	a := newApp(t)
	a.onAsk = func(q *Question) { q.Reply(fakePassword) }
	a.open(c).waitReady()
	if len(a.asked) != 1 || !a.asked[0].Retry || a.asked[0].Kind != QuestionPassword {
		t.Fatalf("%+v", a.asked)
	}
	a.s.Close()
	a.waitClose(CloseUser)

	a = newApp(t)
	a.onAsk = func(q *Question) { q.Reply("errada") }
	a.open(f.config()).waitClose(CloseAuth)
	if len(a.asked) != 3 {
		t.Fatal(len(a.asked))
	}
	newApp(t).open(f.config()).waitClose(CloseCancelled)
}

func TestTwoFactor(t *testing.T) {
	noLeak(t)
	raw, signer := newSigner(t, "ed25519")
	kbd := func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
		ans, err := ask("Acesso", "Digite os dados", []string{"Password: ", "Verification code: "}, []bool{false, true})
		if err != nil || len(ans) != 2 || ans[0] != fakePassword || ans[1] != "123456" {
			return nil, errors.New("no")
		}
		return nil, nil
	}
	f := newServer(t)
	f.onlyKey(signer.PublicKey())
	byKey := f.cfg.PublicKeyCallback
	f.cfg.PublicKeyCallback = func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if _, err := byKey(m, k); err != nil {
			return nil, err
		}
		return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{KeyboardInteractiveCallback: kbd}}
	}
	c := f.passwordConfig()
	c.AddPrivateKey(keyPEM(t, raw, ""), "")
	a := newApp(t)
	a.onAsk = func(q *Question) { q.Reply("123456") }
	a.open(c).waitReady()
	q := a.asked[0]
	if len(a.asked) != 1 || q.Kind != QuestionInteractive || !q.Echo || q.Prompt != "Verification code: " || q.Title != "Acesso" {
		t.Fatalf("%+v", *q)
	}
	a.s.Close()
	a.waitClose(CloseUser)
}

func TestPasswordPrompt(t *testing.T) {
	for q, want := range map[string]bool{
		"Password: ": true, "(ana@srv) Password:": true, "Senha:": true,
		"One-time password (OATH):": false, "Verification code:": false, "Código:": false, "New password:": false,
	} {
		if isPasswordPrompt(q) != want {
			t.Error(q)
		}
	}
}

// muteServer aceita a conexão e não diz nada.
func muteServer(t *testing.T, greeting string) *Config {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var conns []net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, greeting)
			conns = append(conns, c)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-done
		for _, c := range conns {
			c.Close()
		}
	})
	c := NewConfig()
	c.Host, c.Port, c.User = "127.0.0.1", ln.Addr().(*net.TCPAddr).Port, "ana"
	return c
}

func TestTimeoutAndCancel(t *testing.T) {
	noLeak(t)
	for _, greeting := range []string{"", "SSH-2.0-mudo\r\n"} {
		c := muteServer(t, greeting)
		c.TimeoutMs = 150
		start := time.Now()
		newApp(t).open(c).waitClose(CloseTimeout)
		if d := time.Since(start); d > 2*time.Second {
			t.Fatal("prazo demorou", d)
		}
		c.TimeoutMs = 60000
		a := newApp(t).open(c)
		time.Sleep(50 * time.Millisecond)
		start = time.Now()
		a.s.Close()
		a.waitClose(CloseUser)
		if d := time.Since(start); d > time.Second {
			t.Fatal("cancelar demorou", d)
		}
	}

	// quem responde devagar não perde a conexão pelo prazo
	f := newServer(t)
	c := f.passwordConfig()
	c.TimeoutMs = 400
	a := newApp(t)
	a.onKey = func(k *HostKey) { go func() { time.Sleep(900 * time.Millisecond); k.Accept() }() }
	a.open(c).waitReady()
	a.s.Close()
	a.waitClose(CloseUser)

	// fechar com a pergunta aberta, e responder depois
	asked := make(chan *HostKey, 1)
	a = newApp(t)
	a.onKey = func(k *HostKey) { asked <- k }
	a.open(f.passwordConfig())
	k := <-asked
	a.s.Close()
	a.waitClose(CloseUser)
	k.Accept()

	// fechar antes de começar
	a = newApp(t)
	a.s = NewSession(f.passwordConfig(), a)
	a.s.Close()
	a.s.Start()
	a.waitClose(CloseUser)
}

func TestNetworkErrors(t *testing.T) {
	noLeak(t)
	c := muteServer(t, "")
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	c.Port = ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	newApp(t).open(c).waitClose(CloseNetwork)
	newApp(t).open(NewConfig()).waitClose(CloseNetwork)
	c = muteServer(t, "HTTP/1.1 400 Bad Request\r\n\r\n"+strings.Repeat("x", 1<<16))
	newApp(t).open(c).waitClose(CloseProtocol)
}

func TestConnectionLost(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	a := newApp(t).open(f.passwordConfig())
	a.waitText("pronto")
	f.dropAll()
	a.waitClose(CloseLost)

	// a rede some sem avisar: o keepalive percebe
	f = newServer(t)
	c := f.passwordConfig()
	c.KeepAliveMs = 60
	a = newApp(t).open(c)
	a.waitText("pronto")
	time.Sleep(400 * time.Millisecond) // viva: vários keepalives respondidos
	if len(a.closed) != 0 {
		t.Fatal("caiu com a conexão boa")
	}
	f.freezeAll()
	a.waitClose(CloseLost)

	// a volta do segundo plano não espera o keepalive
	f = newServer(t)
	a = newApp(t).open(f.passwordConfig())
	a.waitText("pronto")
	a.s.Probe(2000)
	time.Sleep(100 * time.Millisecond)
	if len(a.closed) != 0 {
		t.Fatal("Probe derrubou a conexão boa")
	}
	f.freezeAll()
	start := time.Now()
	a.s.Probe(150)
	a.waitClose(CloseLost)
	if time.Since(start) > 2*time.Second {
		t.Fatal("Probe demorou")
	}
}

func TestHugeOutput(t *testing.T) {
	noLeak(t)
	const size = 64 << 20
	f := newServer(t)
	f.handle = func(ch ssh.Channel, _ string, _ <-chan [2]uint32) uint32 {
		io.Copy(ch, io.LimitReader(zeros{}, size))
		return 3
	}
	a := newApp(t).open(f.passwordConfig())
	if r := a.waitClose(CloseExit); r.ExitStatus != 3 || a.total != size {
		t.Fatalf("%+v bytes=%d", *r, a.total)
	}

	// tela que não desenha: a saída para no limite e fechar continua funcionando
	a = newApp(t)
	a.hold = true
	a.open(f.passwordConfig()).waitReady()
	time.Sleep(300 * time.Millisecond)
	a.mu.Lock()
	got := a.total
	a.mu.Unlock()
	if got < outputWindow || got > outputWindow+64<<10 {
		t.Fatal("entregues sem confirmação:", got)
	}
	a.s.Ack(got) // volta a andar
	time.Sleep(200 * time.Millisecond)
	a.mu.Lock()
	more := a.total
	a.mu.Unlock()
	if more <= got {
		t.Fatal("não voltou a andar")
	}
	a.s.Close()
	a.waitClose(CloseUser)
}

// Servidor que não lê: a fila de entrada tem limite e Send nunca trava.
func TestInputLimit(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	stop := make(chan struct{})
	f.handle = func(ssh.Channel, string, <-chan [2]uint32) uint32 { <-stop; return 0 }
	a := newApp(t).open(f.passwordConfig())
	a.waitReady()
	chunk := make([]byte, 1<<20)
	refused := false
	for range 20 {
		refused = refused || !a.s.Send(chunk)
	}
	if !refused {
		t.Fatal("fila sem limite")
	}
	a.s.Close()
	a.waitClose(CloseUser)
	close(stop)
}

func TestManySessions(t *testing.T) {
	noLeak(t)
	f := newServer(t)
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			a := newApp(t)
			a.s = NewSession(f.passwordConfig(), a)
			a.s.Start()
			time.Sleep(time.Duration(i) * time.Millisecond) // fecha em pontos diferentes do handshake
			a.s.Close()
			if r := a.waitCloseAny(); r.Code != CloseUser {
				t.Errorf("%+v", *r)
			}
		})
	}
	wg.Wait()
}

func BenchmarkThroughput(b *testing.B) {
	const size = 64 << 20
	f := newServer(b)
	f.handle = func(ch ssh.Channel, _ string, _ <-chan [2]uint32) uint32 {
		io.Copy(ch, io.LimitReader(zeros{}, size))
		return 0
	}
	b.SetBytes(size)
	for b.Loop() {
		a := newApp(b).open(f.passwordConfig())
		a.waitClose(CloseExit)
	}
}

// Ida e volta de uma tecla, sem rede.
func BenchmarkKeyEcho(b *testing.B) {
	f := newServer(b)
	got := make(chan struct{}, 16)
	f.handle = func(ch ssh.Channel, _ string, _ <-chan [2]uint32) uint32 { io.Copy(ch, ch); return 0 }
	a := newApp(b)
	a.open(f.passwordConfig()).waitReady()
	go func() {
		for range a.changed {
			got <- struct{}{}
		}
	}()
	for b.Loop() {
		a.s.Send([]byte("x"))
		<-got
	}
	a.s.Close()
	a.waitClose(CloseUser)
	close(a.changed)
}
