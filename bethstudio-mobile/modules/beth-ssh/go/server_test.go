package bethssh

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Servidor SSH falso, em processo, só em 127.0.0.1. Chaves e senhas são geradas
// ou inventadas aqui; nada de verdade.

const fakePassword = "senha-falsa-de-teste"

type fakeServer struct {
	t      testing.TB
	cfg    *ssh.ServerConfig
	ln     net.Listener
	host   string
	port   int
	handle func(ch ssh.Channel, cmd string, sizes <-chan [2]uint32) uint32 // código de saída

	start sync.Once // atende a partir do primeiro config(), com cfg e handle já prontos

	mu    sync.Mutex
	conns []*freezableConn
	terms []string
	wg    sync.WaitGroup
}

// freezableConn finge uma rede que some sem avisar: nada mais entra nem sai.
type freezableConn struct {
	net.Conn
	mu     sync.Mutex
	frozen bool
}

func (c *freezableConn) isFrozen() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.frozen }
func (c *freezableConn) freeze()        { c.mu.Lock(); c.frozen = true; c.mu.Unlock() }
func (c *freezableConn) Write(p []byte) (int, error) {
	if c.isFrozen() {
		return len(p), nil
	}
	return c.Conn.Write(p)
}

func newSigner(t testing.TB, kind string) (any, ssh.Signer) {
	t.Helper()
	var k any
	var err error
	switch kind {
	case "ed25519":
		_, k, err = ed25519.GenerateKey(rand.Reader)
	case "rsa":
		k, err = rsa.GenerateKey(rand.Reader, 2048)
	case "ecdsa":
		k, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "ecdsa384":
		k, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return k, s
}

func keyPEM(t testing.TB, k any, passphrase string) []byte {
	t.Helper()
	var b *pem.Block
	var err error
	if passphrase == "" {
		b, err = ssh.MarshalPrivateKey(k, "teste")
	} else {
		b, err = ssh.MarshalPrivateKeyWithPassphrase(k, "teste", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(b)
}

// newServer: login por senha e um shell que devolve o que recebe.
func newServer(t testing.TB, hostKeys ...ssh.Signer) *fakeServer {
	t.Helper()
	if len(hostKeys) == 0 {
		_, s := newSigner(t, "ed25519")
		hostKeys = []ssh.Signer{s}
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if string(p) == fakePassword {
				return nil, nil
			}
			return nil, errors.New("no")
		},
	}
	for _, k := range hostKeys {
		cfg.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{t: t, cfg: cfg, ln: ln, host: "127.0.0.1", port: ln.Addr().(*net.TCPAddr).Port, handle: echoShell}
	t.Cleanup(f.close)
	return f
}

func (f *fakeServer) close() {
	f.ln.Close()
	f.dropAll()
	f.wg.Wait()
}

func (f *fakeServer) dropAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
}

func (f *fakeServer) freezeAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.freeze()
	}
}

func (f *fakeServer) accept() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		fc := &freezableConn{Conn: c}
		f.mu.Lock()
		f.conns = append(f.conns, fc)
		f.mu.Unlock()
		f.wg.Go(func() { f.serve(fc) })
	}
}

func (f *fakeServer) serve(c net.Conn) {
	defer c.Close()
	sc, chans, reqs, err := ssh.NewServerConn(c, f.cfg)
	if err != nil {
		return
	}
	f.wg.Go(func() { ssh.DiscardRequests(reqs) })
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			break
		}
		f.wg.Go(func() { f.session(ch, creqs) })
	}
	sc.Close()
}

func (f *fakeServer) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	sizes := make(chan [2]uint32, 64)
	started := false
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			n := binary.BigEndian.Uint32(r.Payload)
			f.mu.Lock()
			f.terms = append(f.terms, string(r.Payload[4:4+n]))
			f.mu.Unlock()
			rest := r.Payload[4+n:]
			sizes <- [2]uint32{binary.BigEndian.Uint32(rest), binary.BigEndian.Uint32(rest[4:])}
			r.Reply(true, nil)
		case "window-change":
			sizes <- [2]uint32{binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:])}
		case "shell", "exec":
			cmd := ""
			if r.Type == "exec" {
				cmd = string(r.Payload[4:])
			}
			r.Reply(true, nil)
			if !started {
				started = true
				f.wg.Go(func() {
					code := f.handle(ch, cmd, sizes)
					if code != noExitStatus {
						ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, code))
					}
					ch.Close()
				})
			}
		default:
			r.Reply(false, nil)
		}
	}
}

const noExitStatus = 1 << 31

// echoShell: cada tamanho novo vira "size:CxL", "exit N" sai com N, o resto é devolvido.
func echoShell(ch ssh.Channel, cmd string, sizes <-chan [2]uint32) uint32 {
	if cmd != "" {
		fmt.Fprintf(ch, "cmd:%s\n", cmd)
		return 0
	}
	fmt.Fprint(ch, "pronto\n")
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case s := <-sizes:
				fmt.Fprintf(ch, "size:%dx%d\n", s[0], s[1])
			case <-done:
				return
			}
		}
	}()
	buf := make([]byte, 4096)
	for {
		n, err := ch.Read(buf)
		if err != nil {
			return 0
		}
		in := string(buf[:n])
		var code uint32
		if _, err := fmt.Sscanf(in, "exit %d", &code); err == nil {
			return code
		}
		if strings.HasPrefix(in, "die") {
			return noExitStatus
		}
		io.WriteString(ch, in)
	}
}
