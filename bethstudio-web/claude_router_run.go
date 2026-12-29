package main

// claude_router_run.go — o processo do Router: `bethstudio-tool.exe claude-studio-router`.
//
// A porta é a trava: só um processo escuta nela. Quem chega e encontra a porta ocupada pergunta
// quem é, com o token: o mesmo programa -> sai; uma versão anterior -> pede para ela encerrar.
// Ela solta a porta na hora, termina os pedidos em andamento e sai; a nova escuta em seguida.
// Um programa que não conhece o token é outro programa: nada é feito.
//
// Ele sai sozinho quando a opção é desligada, e não depende do Studio para continuar.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	rtrFlag      = "claude-studio-router"
	rtrDrainMax  = 30 * time.Minute
	rtrStartWait = 10 * time.Second
)

// rtrExeMark: identifica o programa no disco. A atualização renomeia o que está em uso e põe o
// novo com o mesmo nome, então a marca do mesmo caminho muda.
func rtrExeMark(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano())
}

// rtrLocal: fala com o Router deste computador, sem o proxy de rede do sistema.
var rtrLocal = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

var (
	errRtrDown    = errors.New("o Router não está rodando")
	errRtrForeign = errors.New("outro programa está usando a porta do Router")
)

func rtrBase(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

func rtrCall(ctx context.Context, method string, port int, path, token string) (*http.Response, error) {
	return rtrCallBody(ctx, method, port, path, token, nil)
}

func rtrCallBody(ctx context.Context, method string, port int, path, token string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rtrBase(port)+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", token)
	return rtrLocal.Do(req)
}

// rtrTell pede ao Router uma mudança na memória dele (claude_router_mem.go).
func rtrTell(ctx context.Context, port int, token string, o rtrOrder) error {
	b, _ := json.Marshal(o)
	res, err := rtrCallBody(ctx, http.MethodPost, port, "/beth/memoria", token, bytes.NewReader(b))
	if err != nil {
		return errRtrDown
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return errors.New("o Router não aceitou o pedido")
	}
	return nil
}

func rtrStatus(ctx context.Context, port int, token string) (rtrInfo, error) {
	var i rtrInfo
	res, err := rtrCall(ctx, http.MethodGet, port, "/beth/status", token)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return i, errRtrForeign // aceita a conexão e não responde
		}
		return i, errRtrDown
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&i) != nil || i.App != rtrApp {
		return i, errRtrForeign
	}
	return i, nil
}

type rtrServer struct {
	proxy   *rtrProxy
	load    *rtrLoader
	port    int
	logf    func(string, ...any)
	stop    chan struct{}
	stopOne sync.Once

	mu     sync.Mutex
	srvs   []*http.Server
	wslIP  string
	wslErr string
	wslSrv *http.Server
}

func newRtrServer(dir string, port int, mark string, logf func(string, ...any)) *rtrServer {
	s := &rtrServer{load: newRtrLoader(dir), port: port, logf: logf, stop: make(chan struct{})}
	st := &rtrStats{dir: filepath.Join(dir, rtrDirName)}
	since := time.Now().Unix()
	s.proxy = &rtrProxy{snap: s.load.get, mem: newRtrMem(dir), client: rtrClient(), record: st.add, logf: logf, quit: s.quit, info: func() rtrInfo {
		i := rtrInfo{App: rtrApp, PID: os.Getpid(), Build: buildTime, Exe: mark, Since: since}
		s.mu.Lock()
		if i.WSLErr = s.wslErr; s.wslIP != "" && s.wslSrv != nil {
			i.WSL = "http://" + net.JoinHostPort(s.wslIP, strconv.Itoa(s.port))
		}
		s.mu.Unlock()
		return i
	}}
	s.proxy.side = s.side
	return s
}

// side: de que lado um pedido veio, pelo endereço deste computador em que ele chegou. O WSL entra
// pela placa dele, que é uma só para todas as distros; na rede espelhada, pelo mesmo do Windows.
func (s *rtrServer) side(r *http.Request) string {
	if runtime.GOOS != "windows" {
		return "local"
	}
	a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return ""
	}
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return ""
	}
	s.mu.Lock()
	wsl := s.wslIP
	s.mu.Unlock()
	var distros []string
	for id, x := range s.load.get().cfg.Sides {
		if strings.HasPrefix(id, "wsl:") && x != nil && x.Applied {
			distros = append(distros, id)
		}
	}
	switch ip := net.ParseIP(h); {
	case ip == nil:
		return ""
	case wsl != "" && wsl != "127.0.0.1" && h == wsl:
		if len(distros) == 1 {
			return distros[0]
		}
		return rtrSideWSL
	case !ip.IsLoopback():
		return ""
	case wsl == "127.0.0.1" && len(distros) > 0:
		return rtrSideMix
	}
	return "windows"
}

func (s *rtrServer) quit() { s.stopOne.Do(func() { close(s.stop) }) }

// rtrListen pega a porta, pedindo para a versão anterior sair se for o caso. nil, nil = o mesmo
// programa já está rodando.
func rtrListen(ctx context.Context, port int, token, mark string) (net.Listener, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	var last error
	for end := time.Now().Add(rtrStartWait); time.Now().Before(end) && ctx.Err() == nil; {
		i, err := rtrStatus(ctx, port, token)
		switch {
		case err == nil && i.Exe == mark:
			return nil, nil
		case err == nil:
			if res, err := rtrCall(ctx, http.MethodPost, port, "/beth/encerrar", token); err == nil {
				_ = res.Body.Close()
			}
		case errors.Is(err, errRtrForeign):
			last = errRtrForeign
			time.Sleep(300 * time.Millisecond)
			continue
		}
		for i := 0; i < 50; i++ {
			ln, err := net.Listen("tcp4", addr)
			if err == nil {
				return ln, nil
			}
			last = err
			time.Sleep(10 * time.Millisecond)
		}
	}
	if last == nil {
		last = errRtrDown
	}
	return nil, last
}

func (s *rtrServer) newHTTP() *http.Server {
	srv := &http.Server{Handler: s.proxy, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 5 * time.Minute, ErrorLog: log.New(io.Discard, "", 0)}
	s.srvs = append(s.srvs, srv)
	return srv
}

// run atende até a opção ser desligada ou uma versão nova assumir, e termina o que está em
// andamento antes de voltar.
func (s *rtrServer) run(ctx context.Context, ln net.Listener) {
	s.mu.Lock()
	srv := s.newHTTP()
	s.mu.Unlock()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logf("a porta caiu: %v", err)
			s.quit()
		}
	}()
	s.logf("escutando em %s", ln.Addr())
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	why := "a pedido (versão nova)"
loop:
	for {
		cfg := s.load.get().cfg
		if !cfg.On || cfg.Port != s.port {
			why = "a opção foi desligada"
			break
		}
		s.wslTick(cfg.WSL)
		select {
		case <-ctx.Done():
			why = "fim do processo"
			break loop
		case <-s.stop:
			break loop
		case <-t.C:
		}
	}
	s.logf("encerrando: %s; pedidos em andamento: %d", why, s.proxy.active.Load())
	// a porta fecha primeiro; o que já começou vai até o fim
	c, cancel := context.WithTimeout(context.Background(), rtrDrainMax)
	defer cancel()
	s.mu.Lock()
	srvs := s.srvs
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, x := range srvs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if x.Shutdown(c) != nil {
				_ = x.Close()
			}
		}()
	}
	wg.Wait()
	s.logf("encerrado")
}

// wslTick mantém a escuta no IP atual da placa do WSL (muda a cada início do Windows).
func (s *rtrServer) wslTick(want bool) {
	ip := ""
	if want {
		ip = rtrWSLIP()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ip == s.wslIP && (ip == "" || s.wslSrv != nil) {
		return
	}
	if old := s.wslSrv; old != nil {
		s.wslSrv = nil
		go func() { _ = old.Close() }() // o IP antigo não existe mais
	}
	s.wslIP, s.wslErr = ip, ""
	if ip == "" || ip == "127.0.0.1" { // rede espelhada: o WSL chega pelo próprio 127.0.0.1
		return
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(s.port)))
	if err != nil {
		s.wslErr = "não consegui abrir a porta na placa do WSL"
		s.logf("wsl: %v", err)
		return
	}
	s.wslSrv = s.newHTTP()
	go func(x *http.Server) { _ = x.Serve(ln) }(s.wslSrv)
	s.logf("escutando em %s (WSL)", ln.Addr())
}

// rtrLogger: <dados>/claude-studio-router/router.log, só o que o processo fez. Nada dos
// pedidos, a não ser o motivo limpo de uma recusa do raciocínio (rtrCleanErr).
func rtrLogger(dir string) func(string, ...any) {
	p := filepath.Join(dir, rtrDirName, "router.log")
	var mu sync.Mutex
	return func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if os.MkdirAll(filepath.Dir(p), 0o700) != nil {
			return
		}
		if st, err := os.Stat(p); err == nil && st.Size() > 512<<10 {
			_ = os.Rename(p, p+".1")
		}
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(f, "%s pid=%d %s\n", time.Now().Format("2006-01-02 15:04:05"), os.Getpid(), oneLine(fmt.Sprintf(format, args...)))
		_ = f.Close()
	}
}

// rtrMain: o subcomando. Não recebe nada pela linha de comando: porta e token vêm dos arquivos.
func rtrMain(ctx context.Context) int {
	dir := dataDir()
	logf := rtrLogger(dir)
	exe, _ := os.Executable()
	mark := rtrExeMark(exe)
	cfg := newRtrLoader(dir).get()
	if !cfg.cfg.On || cfg.cfg.Port == 0 || cfg.token == "" {
		logf("não iniciado: a opção está desligada ou falta o token")
		return 0
	}
	ln, err := rtrListen(ctx, cfg.cfg.Port, cfg.token, mark)
	if err != nil {
		logf("não iniciado: porta %d: %v", cfg.cfg.Port, err)
		return 3
	}
	if ln == nil {
		return 0
	}
	newRtrServer(dir, cfg.cfg.Port, mark, logf).run(ctx, ln)
	return 0
}
