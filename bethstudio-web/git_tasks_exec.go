package main

// git_tasks_exec.go — onde o git das tarefas roda (git_tasks.go).
//
// Repositório do Windows (ou do Mac): o git do sistema, sem janela, com os
// arquivos mexidos pelo próprio Go. Repositório do WSL: tudo dentro da
// distro (wsl.exe -d <distro> --cd <pasta> --exec …), com caminhos Linux.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// taskSide: o lado de um repositório.
type taskSide struct {
	WSL    bool
	Distro string
}

func (s taskSide) label() string {
	if s.WSL {
		return "WSL " + s.Distro
	}
	return "local"
}

// taskRunner: git, scripts e arquivos de um lado.
type taskRunner interface {
	// run: programa com argumentos, na pasta dir, com variáveis extras e entrada.
	run(ctx context.Context, dir string, env []string, stdin string, argv ...string) (string, error)
	// script: um script do usuário (cmd.exe no Windows, sh no Mac, bash no WSL).
	script(ctx context.Context, dir, script string) (string, error)
	join(elem ...string) string
	rel(base, target string) (string, bool)
	exists(ctx context.Context, p string) bool
	mkdirAll(ctx context.Context, p string) error
	copyPath(ctx context.Context, src, dst string) error
	readFile(ctx context.Context, p string) (string, error)
	removeFile(ctx context.Context, p string) error
	appendLine(ctx context.Context, file, line string) error
	side() taskSide
}

// taskRunnerFor: o executor de um lado. Variável para os testes.
var taskRunnerFor = func(s taskSide) taskRunner {
	if s.WSL {
		return wslTaskRunner{distro: s.Distro}
	}
	return localTaskRunner{}
}

// taskGitEnv: o git nunca pergunta nada (nem senha, nem editor).
var taskGitEnv = []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "GIT_EDITOR=true", "LC_ALL=C"}

func taskGit(ctx context.Context, r taskRunner, dir string, args ...string) (string, error) {
	out, err := r.run(ctx, dir, taskGitEnv, "", append([]string{"git"}, args...)...)
	if err != nil {
		return out, taskGitErr(args, out, err)
	}
	return out, nil
}

// taskGitErr: erro legível, sem usuário:senha de URLs.
func taskGitErr(args []string, out string, err error) error {
	msg := strings.TrimSpace(taskRedact(out))
	if len(msg) > 1500 {
		msg = "…" + msg[len(msg)-1500:]
	}
	verb := "git"
	if len(args) > 0 {
		verb = "git " + args[0]
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s demorou demais e foi interrompido", verb)
	}
	var ee *exec.Error
	if errors.As(err, &ee) {
		return errors.New("não achei o git neste lado (instale o git ou confira o PATH)")
	}
	if msg == "" {
		return fmt.Errorf("%s falhou: %v", verb, err)
	}
	return fmt.Errorf("%s falhou: %s", verb, msg)
}

var taskURLCredRe = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/@\s]+@`)

// taskRedact apaga "usuário:senha@" de URLs.
func taskRedact(s string) string { return taskURLCredRe.ReplaceAllString(s, "${1}***@") }

func taskCmdOutput(cmd *exec.Cmd, stdin string) (string, error) {
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if cmd.SysProcAttr == nil {
		hideChildWindow(&cmd.SysProcAttr)
	}
	err := cmd.Run()
	s := strings.ReplaceAll(out.String(), "\x00", "")
	if len(s) > 1<<20 {
		s = s[len(s)-1<<20:]
	}
	return s, err
}

// ------------------------------------------------------------- local --

type localTaskRunner struct{}

func (localTaskRunner) side() taskSide { return taskSide{} }

func (localTaskRunner) run(ctx context.Context, dir string, env []string, stdin string, argv ...string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("comando vazio")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	return taskCmdOutput(cmd, stdin)
}

func (localTaskRunner) script(ctx context.Context, dir, script string) (string, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe")
		setTaskCmdLine(cmd, `cmd.exe /S /C "`+script+`"`)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", script)
	}
	cmd.Dir = dir
	return taskCmdOutput(cmd, "")
}

func (localTaskRunner) join(elem ...string) string { return filepath.Join(elem...) }

func (localTaskRunner) rel(base, target string) (string, bool) {
	r, err := filepath.Rel(base, target)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", false
	}
	return filepath.ToSlash(r), true
}

func (localTaskRunner) exists(_ context.Context, p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (localTaskRunner) mkdirAll(_ context.Context, p string) error { return os.MkdirAll(p, 0o755) }

func (localTaskRunner) readFile(_ context.Context, p string) (string, error) {
	b, err := os.ReadFile(p)
	return string(b), err
}

func (localTaskRunner) removeFile(_ context.Context, p string) error {
	err := os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (localTaskRunner) appendLine(_ context.Context, file, line string) error {
	b, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == line {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := ""
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		prefix = "\n"
	}
	_, err = f.WriteString(prefix + line + "\n")
	return err
}

func (localTaskRunner) copyPath(_ context.Context, src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return errors.New("atalho (symlink) não é copiado")
	}
	if !st.IsDir() {
		return taskCopyFile(src, dst, st.Mode())
	}
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return taskCopyFile(p, target, info.Mode())
	})
}

func taskCopyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode.Perm()|0o200)
	if err != nil {
		if os.IsExist(err) {
			return errors.New("já existe na pasta da tarefa")
		}
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// --------------------------------------------------------------- WSL --

type wslTaskRunner struct{ distro string }

func (w wslTaskRunner) side() taskSide { return taskSide{WSL: true, Distro: w.distro} }

// wslTaskArgv: a linha do wsl.exe. Pura, testada.
func wslTaskArgv(distro, dir string, env []string, argv ...string) []string {
	out := []string{"-d", distro}
	if dir != "" {
		out = append(out, "--cd", dir)
	}
	out = append(out, "--exec")
	if len(env) > 0 {
		out = append(out, "env")
		out = append(out, env...)
	}
	return append(out, argv...)
}

func (w wslTaskRunner) run(ctx context.Context, dir string, env []string, stdin string, argv ...string) (string, error) {
	if w.distro == "" {
		return "", errors.New("não sei qual distro do WSL usar: escolha um shell WSL com nome")
	}
	cmd := exec.CommandContext(ctx, "wsl.exe", wslTaskArgv(w.distro, dir, env, argv...)...)
	return taskCmdOutput(cmd, stdin)
}

func (w wslTaskRunner) sh(ctx context.Context, script string, args ...string) (string, error) {
	return w.run(ctx, "", nil, "", append([]string{"sh", "-c", script, "sh"}, args...)...)
}

func (w wslTaskRunner) script(ctx context.Context, dir, script string) (string, error) {
	return w.run(ctx, dir, nil, "", "bash", "-lc", script)
}

func (wslTaskRunner) join(elem ...string) string { return path.Join(elem...) }

func (wslTaskRunner) rel(base, target string) (string, bool) {
	base = path.Clean(base)
	target = path.Clean(target)
	if target == base {
		return ".", true
	}
	if !strings.HasPrefix(target, strings.TrimSuffix(base, "/")+"/") {
		return "", false
	}
	return strings.TrimPrefix(target, strings.TrimSuffix(base, "/")+"/"), true
}

func (w wslTaskRunner) exists(ctx context.Context, p string) bool {
	_, err := w.sh(ctx, `test -e "$1"`, p)
	return err == nil
}

func (w wslTaskRunner) mkdirAll(ctx context.Context, p string) error {
	out, err := w.sh(ctx, `mkdir -p -- "$1"`, p)
	return taskShErr(out, err)
}

func (w wslTaskRunner) copyPath(ctx context.Context, src, dst string) error {
	out, err := w.sh(ctx, `test -L "$1" && { echo "atalho (symlink) não é copiado"; exit 1; }
test -e "$2" && { echo "já existe na pasta da tarefa"; exit 1; }
mkdir -p -- "$(dirname -- "$2")" && cp -a -- "$1" "$2"`, src, dst)
	return taskShErr(out, err)
}

func (w wslTaskRunner) readFile(ctx context.Context, p string) (string, error) {
	out, err := w.sh(ctx, `cat -- "$1"`, p)
	if err != nil {
		return "", os.ErrNotExist
	}
	return out, nil
}

func (w wslTaskRunner) removeFile(ctx context.Context, p string) error {
	out, err := w.sh(ctx, `rm -f -- "$1"`, p)
	return taskShErr(out, err)
}

func (w wslTaskRunner) appendLine(ctx context.Context, file, line string) error {
	out, err := w.sh(ctx, `mkdir -p -- "$(dirname -- "$1")"; touch -- "$1"
grep -qxF -- "$2" "$1" && exit 0
[ -s "$1" ] && [ "$(tail -c1 -- "$1" | od -An -c | tr -d ' ')" != '\n' ] && printf '\n' >> "$1"
printf '%s\n' "$2" >> "$1"`, file, line)
	return taskShErr(out, err)
}

func taskShErr(out string, err error) error {
	if err == nil {
		return nil
	}
	if m := strings.TrimSpace(out); m != "" {
		return errors.New(m)
	}
	return err
}

// taskScriptTimeout: preparação e limpeza (npm install pode demorar).
const taskScriptTimeout = 10 * time.Minute

// taskTail: o fim de uma saída, para mostrar.
func taskTail(s string, n int) string {
	s = strings.TrimSpace(taskRedact(s))
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
