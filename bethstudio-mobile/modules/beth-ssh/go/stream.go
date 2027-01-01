package bethssh

import (
	"context"
	"io"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// window limita os bytes entregues e ainda não desenhados.
type window struct {
	write sync.Mutex // um OnOutput por vez (stdout e stderr)

	mu      sync.Mutex
	pending int
	free    chan struct{}
}

func (w *window) hold()    { w.write.Lock() }
func (w *window) release() { w.write.Unlock() }

func (w *window) ack(n int) {
	if n <= 0 {
		return
	}
	w.mu.Lock()
	w.pending = max(0, w.pending-n)
	w.mu.Unlock()
	select {
	case w.free <- struct{}{}:
	default:
	}
}

// reserve espera haver espaço e conta n bytes.
func (w *window) reserve(ctx context.Context, n int) error {
	for {
		w.mu.Lock()
		if w.pending < outputWindow {
			w.pending += n
			w.mu.Unlock()
			return nil
		}
		w.mu.Unlock()
		select {
		case <-w.free:
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

type outputWriter struct{ s *Session }

func (o outputWriter) Write(p []byte) (int, error) {
	w := &o.s.out
	w.write.Lock()
	defer w.write.Unlock()
	if err := w.reserve(o.s.ctx, len(p)); err != nil {
		return 0, err
	}
	o.s.delegate.OnOutput(p)
	return len(p), nil
}

// writeLoop manda tamanho e teclas, nesta ordem, fora da thread do app.
func (s *Session) writeLoop(ctx context.Context, stdin io.Writer, sess *ssh.Session) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}
		s.mu.Lock()
		data, size, resize := s.input, s.size, s.resize
		s.input, s.resize = nil, false
		s.mu.Unlock()
		if resize {
			if sess.WindowChange(size[1], size[0]) != nil {
				return
			}
		}
		if len(data) > 0 {
			if _, err := stdin.Write(data); err != nil {
				return
			}
		}
	}
}

func (s *Session) keepAliveLoop(ctx context.Context, cl *ssh.Client) {
	every := s.cfg.keepAlive()
	t := time.NewTicker(every)
	defer t.Stop()
	for misses := 0; ; {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if alive(ctx, cl, every) {
			misses = 0
		} else if misses++; misses >= keepAliveMisses {
			s.cancel(&closeError{CloseLost, "no answer to keepalive"})
			return
		}
	}
}

// alive manda um keepalive e espera qualquer resposta. A goroutine que fica à
// espera termina quando a conexão fecha.
func alive(ctx context.Context, cl *ssh.Client, wait time.Duration) bool {
	done := make(chan error, 1)
	go func() {
		_, _, err := cl.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case err := <-done:
		return err == nil
	case <-t.C:
		return false
	case <-ctx.Done():
		return true // a sessão já está acabando por outro motivo
	}
}

// watchdog é o prazo até o terminal abrir; para enquanto a pessoa responde.
type watchdog struct {
	mu   sync.Mutex
	d    time.Duration
	t    *time.Timer
	done bool
}

func newWatchdog(d time.Duration, fire func()) *watchdog {
	return &watchdog{d: d, t: time.AfterFunc(d, fire)}
}

func (w *watchdog) pause() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.t.Stop()
}

func (w *watchdog) resume() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.t.Reset(w.d)
	}
}

func (w *watchdog) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
	w.t.Stop()
}
