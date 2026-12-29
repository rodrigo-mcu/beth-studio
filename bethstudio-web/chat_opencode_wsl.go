package main

// chat_opencode_wsl.go — o leitor do banco do OpenCode dentro do WSL: o programa Linux da
// ponte (opencode_db.go, `opencode-leitor`) fica aberto enquanto algum chat o usa e responde
// um pedido por linha. Um processo por distro, fechado depois de ocHelperIdle sem pedidos.
// Nunca liga uma distro parada. Conteúdo nunca vai para log.

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sync"
	"time"
)

const (
	ocHelperIdle  = 60 * time.Second
	ocHelperWait  = 10 * time.Second // resposta de um pedido (o primeiro inclui abrir o programa)
	ocHelperRetry = 15 * time.Second // depois de uma falha ao abrir
)

type ocHelper struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	idle   *time.Timer
	failed time.Time
	start  func() (*exec.Cmd, error) // trocável nos testes
}

var ocHelpers struct {
	mu sync.Mutex
	m  map[string]*ocHelper
}

func ocHelperFor(distro string) *ocHelper {
	ocHelpers.mu.Lock()
	defer ocHelpers.mu.Unlock()
	h := ocHelpers.m[distro]
	if h == nil {
		if ocHelpers.m == nil {
			ocHelpers.m = map[string]*ocHelper{}
		}
		h = &ocHelper{start: func() (*exec.Cmd, error) { return ocHelperCmd(distro) }}
		ocHelpers.m[distro] = h
	}
	return h
}

func (h *ocHelper) openLocked() error {
	if h.cmd != nil {
		return nil
	}
	if !h.failed.IsZero() && time.Since(h.failed) < ocHelperRetry {
		return errors.New("leitor do WSL indisponível")
	}
	h.failed = time.Now()
	cmd, err := h.start()
	if err != nil {
		return err
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	h.cmd, h.in, h.out, h.failed = cmd, in, bufio.NewReaderSize(out, 64<<10), time.Time{}
	return nil
}

// closeLocked: sem entrada o leitor sai sozinho; se não sair, é encerrado.
func (h *ocHelper) closeLocked() {
	if h.cmd == nil {
		return
	}
	cmd := h.cmd
	_ = h.in.Close()
	h.cmd, h.in, h.out = nil, nil, nil
	go func() {
		t := time.AfterFunc(3*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		t.Stop()
	}()
}

func (h *ocHelper) ask(req ocReq) (ocResp, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.openLocked(); err != nil {
		return ocResp{}, err
	}
	if h.idle != nil {
		h.idle.Stop()
	}
	b, _ := json.Marshal(req)
	type answer struct {
		line []byte
		err  error
	}
	ch := make(chan answer, 1)
	in, out := h.in, h.out
	go func() {
		if _, err := in.Write(append(b, '\n')); err != nil {
			ch <- answer{nil, err}
			return
		}
		line, err := out.ReadBytes('\n')
		ch <- answer{line, err}
	}()
	var r ocResp
	var err error
	t := time.NewTimer(ocHelperWait)
	defer t.Stop()
	select {
	case a := <-ch:
		if err = a.err; err == nil {
			err = json.Unmarshal(a.line, &r)
		}
	case <-t.C:
		err = errors.New("o leitor do WSL não respondeu")
	}
	if err != nil {
		h.closeLocked()
		h.failed = time.Now()
		return ocResp{}, err
	}
	h.idle = time.AfterFunc(ocHelperIdle, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.closeLocked()
	})
	return r, nil
}

// ocAskFor: como perguntar ao banco do lado deste terminal.
func ocAskFor(side, distro string) ocAsk {
	if side == "wsl" {
		return ocHelperFor(distro).ask
	}
	return func(req ocReq) (ocResp, error) {
		home := windowsHomeDir()
		if home == "" {
			return ocResp{Err: "sem_banco"}, nil
		}
		return ocQuery(ocDefaultDB(home), req), nil
	}
}
