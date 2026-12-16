//go:build windows

package main

// claude_accounts_windows.go — o pseudoterminal (ConPTY) do login das contas
// Claude e o cofre do token (secrets.dat, DPAPI do usuário). O processo nasce
// suspenso dentro de um Job com KILL_ON_JOB_CLOSE: fechar o Job encerra o
// claude e tudo o que ele abriu.

import (
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func newCAVault() caVault { return caSecretsVault{} }

func caIgnoreInterrupt() { signal.Ignore(os.Interrupt) }

func caProbeProcAttr(cmd *exec.Cmd) { hideChildWindow(&cmd.SysProcAttr) }

func caKillProbe(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

type caConPTY struct {
	hpc      windows.Handle
	inW      windows.Handle
	outR     windows.Handle
	proc     windows.Handle
	job      windows.Handle
	killOnce sync.Once
	waitOnce sync.Once
	exited   chan struct{} // fecha quando o processo sai
	code     int           // código de saída (vale depois de exited)
}

// caEnvBlock: o bloco de ambiente UTF-16 ordenado ("k=v\0...\0\0").
func caEnvBlock(env []string) *uint16 {
	sorted := append([]string(nil), env...)
	sort.Slice(sorted, func(i, j int) bool { return strings.ToUpper(sorted[i]) < strings.ToUpper(sorted[j]) })
	var b []uint16
	for _, kv := range sorted {
		if strings.ContainsRune(kv, 0) {
			continue
		}
		b = append(b, utf16.Encode([]rune(kv))...)
		b = append(b, 0)
	}
	b = append(b, 0, 0)
	return &b[0]
}

func startCAPTY(exe string, args []string, env []string, dir string) (caProc, error) {
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	p := &caConPTY{inW: inW, outR: outR}
	fail := func(err error) (caProc, error) {
		windows.CloseHandle(inR)
		windows.CloseHandle(outW)
		p.close()
		return nil, err
	}
	// largo: o link e o token cabem numa linha (o Claude quebra o texto na largura)
	if err := windows.CreatePseudoConsole(windows.Coord{X: 1000, Y: 60}, inR, outW, 0, &p.hpc); err != nil {
		return fail(err)
	}
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	inR, outW = 0, 0
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fail(err)
	}
	p.job = job
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return fail(err)
	}
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(err)
	}
	defer attrs.Delete()
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(p.hpc), unsafe.Sizeof(p.hpc)); err != nil {
		return fail(err)
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = windows.InvalidHandle, windows.InvalidHandle, windows.InvalidHandle
	cmdline := syscall.EscapeArg(exe)
	for _, a := range args {
		cmdline += " " + syscall.EscapeArg(a)
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, windows.StringToUTF16Ptr(cmdline), nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT|windows.CREATE_SUSPENDED,
		caEnvBlock(env), windows.StringToUTF16Ptr(dir), &si.StartupInfo, &pi); err != nil {
		return fail(err)
	}
	p.proc = pi.Process
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		windows.CloseHandle(pi.Thread)
		return fail(err)
	}
	_, _ = windows.ResumeThread(pi.Thread)
	windows.CloseHandle(pi.Thread)
	// o ConPTY não dá fim de leitura quando o processo sai (só quando o
	// pseudoconsole fecha): quem avisa a saída é a espera no processo
	p.exited, p.code = make(chan struct{}), -1
	go func() {
		_, _ = windows.WaitForSingleObject(p.proc, windows.INFINITE)
		var c uint32
		if windows.GetExitCodeProcess(p.proc, &c) == nil {
			p.code = int(c)
		}
		close(p.exited)
	}()
	return p, nil
}

func (p *caConPTY) Read(b []byte) (int, error) {
	var n uint32
	if err := windows.ReadFile(p.outR, b, &n, nil); err != nil {
		return int(n), err
	}
	if n == 0 {
		return 0, os.ErrClosed
	}
	return int(n), nil
}

func (p *caConPTY) Write(b []byte) (int, error) {
	var n uint32
	err := windows.WriteFile(p.inW, b, &n, nil)
	return int(n), err
}

// Kill fecha o Job (encerra a árvore) e o pseudoterminal.
func (p *caConPTY) Kill() {
	p.killOnce.Do(func() {
		if p.job != 0 {
			_ = windows.TerminateJobObject(p.job, 1)
		}
		if p.hpc != 0 {
			windows.ClosePseudoConsole(p.hpc)
			p.hpc = 0
		}
	})
}

func (p *caConPTY) Exited() <-chan struct{} { return p.exited }

// Wait espera o processo sair e fecha o resto (a espera em startCAPTY é a única
// que usa o handle do processo até aqui).
func (p *caConPTY) Wait() (int, error) {
	<-p.exited
	p.waitOnce.Do(p.close)
	return p.code, nil
}

func (p *caConPTY) close() {
	if p.hpc != 0 {
		windows.ClosePseudoConsole(p.hpc)
		p.hpc = 0
	}
	for _, h := range []*windows.Handle{&p.inW, &p.outR, &p.proc, &p.job} {
		if *h != 0 {
			windows.CloseHandle(*h)
			*h = 0
		}
	}
}
