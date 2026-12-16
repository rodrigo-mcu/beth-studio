//go:build !windows

package main

// claude_accounts_unix.go — o pseudoterminal do login das contas Claude no Mac
// e no Linux: o `script` do sistema abre o pseudoterminal (sem dependência
// nova), o `stty` o deixa largo e o processo roda no próprio grupo, encerrado
// inteiro no fim.

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

func caIgnoreInterrupt() { signal.Ignore(os.Interrupt) }

func caProbeProcAttr(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func caKillProbe(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
	}
}

// caShQuote: 'texto' para o sh.
func caShQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

type caScriptPTY struct {
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      io.ReadCloser
	killOnce sync.Once
}

func startCAPTY(exe string, args []string, env []string, dir string) (caProc, error) {
	inner := "stty cols 1000 rows 60 2>/dev/null; exec " + caShQuote(exe)
	for _, a := range args {
		inner += " " + caShQuote(a)
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("script", "-q", "/dev/null", "/bin/sh", "-c", inner)
	} else {
		cmd = exec.Command("script", "-q", "-f", "-e", "-c", inner, "/dev/null")
	}
	cmd.Env, cmd.Dir = env, dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &caScriptPTY{cmd: cmd, in: in, out: out}, nil
}

func (p *caScriptPTY) Read(b []byte) (int, error)  { return p.out.Read(b) }
func (p *caScriptPTY) Write(b []byte) (int, error) { return p.in.Write(b) }

// Kill: TERM para o grupo (o script encerra o filho), KILL depois de 1 s.
func (p *caScriptPTY) Kill() {
	p.killOnce.Do(func() {
		pid := p.cmd.Process.Pid
		_ = p.in.Close()
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		go func() {
			time.Sleep(time.Second)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}()
	})
}

// Exited: nil, o fim da leitura do `script` já marca a saída.
func (p *caScriptPTY) Exited() <-chan struct{} { return nil }

func (p *caScriptPTY) Wait() (int, error) {
	err := p.cmd.Wait()
	if p.cmd.ProcessState != nil {
		return p.cmd.ProcessState.ExitCode(), err
	}
	return -1, err
}
