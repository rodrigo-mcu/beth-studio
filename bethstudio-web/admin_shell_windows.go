//go:build windows

package main

// admin_shell_windows.go — "PowerShell (administrador)" numa aba do Studio.
//
// O host não é administrador, e o Windows não deixa um ConPTY comum rodar um
// processo elevado. Então a aba roda `bethstudio-tool.exe --admin-shell <shell>`
// (o cliente, sem privilégio), que pede o UAC para abrir uma segunda cópia
// elevada, `--admin-shell-server`. Essa cópia cria o seu próprio ConPTY com o
// shell elevado e conversa com o cliente por um pipe com nome:
//
//   - o cliente cria o pipe (só o usuário e o SYSTEM têm acesso, uma instância,
//     sem rede) e passa o nome, o próprio PID e um segredo aleatório na linha de
//     comando do servidor. Um processo sem privilégio não lê a linha de comando
//     de um processo elevado, então o segredo não vaza;
//   - o servidor confere que quem criou o pipe é o PID combinado e é o mesmo
//     bethstudio-tool.exe (ninguém consegue se passar pelo cliente e mandar
//     comandos ao shell elevado), e manda o segredo;
//   - o cliente confere que quem conectou é elevado, é o mesmo exe e sabe o
//     segredo (ninguém consegue se passar pelo shell e ler o que se digita).
//
// Depois disso só passam quadros: tipo (1 byte), tamanho (uint32) e dados.
// 1 = bytes do teclado ou da tela, 2 = novo tamanho (colunas, linhas), 3 = o
// shell saiu (código).

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	adminShellFlag       = "--admin-shell"
	adminShellServerFlag = "--admin-shell-server"

	asData   = 1
	asResize = 2
	asExit   = 3
)

// adminShells: o que pode ser aberto como administrador (nunca um comando livre).
var adminShells = map[string]string{
	"powershell": `WindowsPowerShell\v1.0\powershell.exe`,
	"pwsh":       "",
	"cmd":        "cmd.exe",
}

func adminShellPath(kind string) (string, error) {
	switch kind {
	case "powershell", "cmd":
		p := system32(adminShells[kind]) // ex. System32/WindowsPowerShell/v1.0/powershell.exe
		if !fileExists(p) {
			return "", errors.New(p + " não existe")
		}
		return p, nil
	case "pwsh":
		for _, d := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432")} {
			if d == "" {
				continue
			}
			p := filepath.Join(d, "PowerShell", "7", "pwsh.exe")
			if fileExists(p) {
				return p, nil
			}
		}
		return "", errors.New("PowerShell 7 (pwsh) não está instalado")
	}
	return "", errors.New("shell desconhecido")
}

func asWriteFrame(w io.Writer, mu *sync.Mutex, typ byte, payload []byte) error {
	hdr := make([]byte, 5, 5+len(payload))
	hdr[0] = typ
	binary.LittleEndian.PutUint32(hdr[1:], uint32(len(payload)))
	mu.Lock()
	defer mu.Unlock()
	_, err := w.Write(append(hdr, payload...))
	return err
}

func asReadFrame(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	n := binary.LittleEndian.Uint32(hdr[1:])
	if n > 1<<20 {
		return 0, nil, errors.New("quadro grande demais")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return 0, nil, err
	}
	return hdr[0], b, nil
}

// handleFile: um Handle como io.ReadWriter (ReadFile/WriteFile síncronos).
type handleFile struct{ h windows.Handle }

func (f handleFile) Read(p []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(f.h, p, &n, nil)
	if err == nil && n == 0 && len(p) > 0 {
		return 0, io.EOF
	}
	if err == windows.ERROR_BROKEN_PIPE {
		return int(n), io.EOF
	}
	return int(n), err
}

func (f handleFile) Write(p []byte) (int, error) {
	var n uint32
	err := windows.WriteFile(f.h, p, &n, nil)
	return int(n), err
}

func processImage(pid uint32) (string, windows.Handle, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", 0, err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		windows.CloseHandle(h)
		return "", 0, err
	}
	return windows.UTF16ToString(buf[:n]), h, nil
}

func samePath(a, b string) bool {
	ea, _ := filepath.EvalSymlinks(a)
	eb, _ := filepath.EvalSymlinks(b)
	if ea == "" {
		ea = a
	}
	if eb == "" {
		eb = b
	}
	return strings.EqualFold(filepath.Clean(ea), filepath.Clean(eb))
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------------------------------------------------------------- cliente --

func adminShellClientMain(args []string) int {
	kind := "powershell"
	if len(args) > 0 {
		kind = args[0]
	}
	c, err := openToolConsole()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer c.restore()
	if _, err := adminShellPath(kind); err != nil {
		return toolFail(c, err.Error())
	}
	self, err := os.Executable()
	if err != nil {
		return toolFail(c, err.Error())
	}
	c.setTitle("Administrador: " + map[string]string{"powershell": "PowerShell", "pwsh": "PowerShell 7", "cmd": "Prompt de comando"}[kind])

	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return toolFail(c, err.Error())
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")(A;;GA;;;SY)")
	if err != nil {
		return toolFail(c, err.Error())
	}
	name := `\\.\pipe\bethstudio-admin-` + randHex(16)
	secret := randHex(32)
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	// Dois pipes de mão única ("-o": servidor -> aqui; "-i": aqui -> servidor).
	mk := func(suffix string, dir uint32) (windows.Handle, error) {
		return windows.CreateNamedPipe(windows.StringToUTF16Ptr(name+suffix),
			dir|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
			1, 64<<10, 64<<10, 0, sa)
	}
	pipeOut, err := mk("-o", windows.PIPE_ACCESS_INBOUND)
	if err != nil {
		return toolFail(c, "não consegui criar o canal: "+err.Error())
	}
	defer windows.CloseHandle(pipeOut)
	pipeIn, err := mk("-i", windows.PIPE_ACCESS_OUTBOUND)
	if err != nil {
		return toolFail(c, "não consegui criar o canal: "+err.Error())
	}
	defer windows.CloseHandle(pipeIn)

	cwd, _ := os.Getwd()
	cols, rows := c.size()
	params := strings.Join([]string{
		adminShellServerFlag,
		"--pipe", syscall.EscapeArg(name),
		"--client-pid", strconv.Itoa(os.Getpid()),
		"--secret", secret,
		"--shell", kind,
		"--cwd", syscall.EscapeArg(cwd),
		"--size", fmt.Sprintf("%dx%d", cols, rows),
	}, " ")
	c.print("Pedindo permissão de administrador (UAC)…\n")
	if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(self),
		windows.StringToUTF16Ptr(params), windows.StringToUTF16Ptr(cwd), windows.SW_HIDE); err != nil {
		if err == windows.ERROR_CANCELLED {
			return toolFail(c, "Permissão recusada. Nada foi aberto como administrador.")
		}
		return toolFail(c, "não consegui pedir a permissão: "+err.Error())
	}

	connected := make(chan error, 1)
	go func() {
		for _, p := range []windows.Handle{pipeOut, pipeIn} {
			if err := windows.ConnectNamedPipe(p, nil); err != nil && err != windows.ERROR_PIPE_CONNECTED {
				connected <- err
				return
			}
		}
		connected <- nil
	}()
	select {
	case err := <-connected:
		if err != nil {
			return toolFail(c, "o shell de administrador não conectou: "+err.Error())
		}
	case <-time.After(2 * time.Minute):
		return toolFail(c, "o shell de administrador não respondeu.")
	}

	// Quem conectou: o mesmo processo nos dois pipes, elevado, o mesmo exe e com o segredo.
	var pid, pid2 uint32
	if err := windows.GetNamedPipeClientProcessId(pipeOut, &pid); err != nil {
		return toolFail(c, "canal sem dono: "+err.Error())
	}
	if err := windows.GetNamedPipeClientProcessId(pipeIn, &pid2); err != nil || pid2 != pid {
		return toolFail(c, "os dois canais não são do mesmo processo; canal fechado.")
	}
	img, ph, err := processImage(pid)
	if err != nil {
		return toolFail(c, "não consegui conferir quem conectou: "+err.Error())
	}
	var tok windows.Token
	elevated := false
	if windows.OpenProcessToken(ph, windows.TOKEN_QUERY, &tok) == nil {
		elevated = tok.IsElevated()
		tok.Close()
	}
	windows.CloseHandle(ph)
	if !elevated || !samePath(img, self) {
		return toolFail(c, "quem conectou não é o Beth Studio elevado; canal fechado.")
	}
	pf := handleFile{pipeOut} // tela e avisos <- servidor
	pin := handleFile{pipeIn} // teclado e tamanho -> servidor
	got := make([]byte, len(secret))
	if _, err := io.ReadFull(pf, got); err != nil || subtle.ConstantTimeCompare(got, []byte(secret)) != 1 {
		return toolFail(c, "segredo do canal não confere; canal fechado.")
	}
	c.print("\x1b[2J\x1b[H")

	var wmu sync.Mutex
	go func() {
		for b := range c.keys {
			if asWriteFrame(pin, &wmu, asData, b) != nil {
				return
			}
		}
	}()
	go func() {
		for range c.resized {
			cc, rr := c.size()
			p := make([]byte, 4)
			binary.LittleEndian.PutUint16(p, uint16(cc))
			binary.LittleEndian.PutUint16(p[2:], uint16(rr))
			if asWriteFrame(pin, &wmu, asResize, p) != nil {
				return
			}
		}
	}()
	for {
		typ, b, err := asReadFrame(pf)
		if err != nil {
			return toolFail(c, "A sessão de administrador terminou sem aviso (detalhes em admin-shell.log, na pasta de dados do Studio).")
		}
		switch typ {
		case asData:
			_, _ = c.Write(b)
		case asExit:
			code := 0
			if len(b) == 4 {
				code = int(binary.LittleEndian.Uint32(b))
			}
			return code
		}
	}
}

// --------------------------------------------------------------- servidor --

// asLog: admin-shell.log na pasta de dados (o servidor elevado não tem tela).
func asLog(format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(appDataDir(), "admin-shell.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s pid=%d %s\n", time.Now().Format("2006-01-02 15:04:05.000"), os.Getpid(), fmt.Sprintf(format, a...))
}

func adminShellServerMain(args []string) int {
	code := adminShellServe(args)
	asLog("servidor saiu com %d", code)
	return code
}

// asRequireElevated: só os testes desligam (o servidor roda no próprio teste).
var asRequireElevated = true

func adminShellServe(args []string) int {
	opt := map[string]string{}
	for i := 0; i+1 < len(args); i += 2 {
		opt[args[i]] = args[i+1]
	}
	if asRequireElevated && !windows.GetCurrentProcessToken().IsElevated() {
		asLog("falhou no passo 2")
		return 2
	}
	name := opt["--pipe"]
	if !strings.HasPrefix(name, `\\.\pipe\bethstudio-admin-`) {
		asLog("falhou no passo 2")
		return 2
	}
	clientPID, err := strconv.ParseUint(opt["--client-pid"], 10, 32)
	if err != nil {
		asLog("falhou no passo 2")
		return 2
	}
	shell, err := adminShellPath(opt["--shell"])
	if err != nil {
		asLog("falhou no passo 2")
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		asLog("falhou no passo 2")
		return 2
	}
	// Dois pipes de mão única: num handle síncrono do Windows, uma leitura
	// parada bloqueia a escrita no mesmo handle (a tela ficava em branco).
	// Em cada um, quem criou o pipe tem de ser o PID combinado e o mesmo exe.
	open := func(suffix string, access uint32) (windows.Handle, int) {
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(name+suffix), access, 0, nil,
			windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err != nil {
			asLog("falhou no passo 3 (%s): %v", suffix, err)
			return 0, 3
		}
		var spid uint32
		if windows.GetNamedPipeServerProcessId(h, &spid) != nil || spid != uint32(clientPID) {
			windows.CloseHandle(h)
			asLog("falhou no passo 4 (%s): pid", suffix)
			return 0, 4
		}
		img, ph, err := processImage(spid)
		if err != nil {
			windows.CloseHandle(h)
			asLog("falhou no passo 4 (%s): %v", suffix, err)
			return 0, 4
		}
		windows.CloseHandle(ph)
		if !samePath(img, self) {
			windows.CloseHandle(h)
			asLog("falhou no passo 4 (%s): exe %s", suffix, img)
			return 0, 4
		}
		return h, 0
	}
	hOut, code := open("-o", windows.GENERIC_WRITE)
	if code != 0 {
		return code
	}
	defer windows.CloseHandle(hOut)
	hIn, code := open("-i", windows.GENERIC_READ)
	if code != 0 {
		return code
	}
	defer windows.CloseHandle(hIn)
	pf := handleFile{hOut} // tela e avisos -> cliente
	pin := handleFile{hIn} // teclado e tamanho <- cliente
	if _, err := pf.Write([]byte(opt["--secret"])); err != nil {
		asLog("falhou no passo 5")
		return 5
	}

	cols, rows := 120, 30
	if a, b, ok := strings.Cut(opt["--size"], "x"); ok {
		if x, e := strconv.Atoi(a); e == nil && x > 1 && x < 1000 {
			cols = x
		}
		if y, e := strconv.Atoi(b); e == nil && y > 0 && y < 1000 {
			rows = y
		}
	}
	var inR, inW, outR, outW windows.Handle
	if windows.CreatePipe(&inR, &inW, nil, 0) != nil || windows.CreatePipe(&outR, &outW, nil, 0) != nil {
		asLog("falhou no passo 6")
		return 6
	}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inR, outW, 0, &hpc); err != nil {
		asLog("falhou no passo 6: CreatePseudoConsole: %v", err)
		return 6
	}
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		asLog("falhou no passo 6")
		return 6
	}
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hpc), unsafe.Sizeof(hpc)); err != nil {
		asLog("falhou no passo 6")
		return 6
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = windows.InvalidHandle, windows.InvalidHandle, windows.InvalidHandle
	cmdline := syscall.EscapeArg(shell)
	if strings.HasSuffix(strings.ToLower(shell), "powershell.exe") || strings.HasSuffix(strings.ToLower(shell), "pwsh.exe") {
		cmdline += " -NoLogo"
	}
	var cwdp *uint16
	if d := opt["--cwd"]; d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			cwdp = windows.StringToUTF16Ptr(d)
		}
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, windows.StringToUTF16Ptr(cmdline), nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, nil, cwdp, &si.StartupInfo, &pi); err != nil {
		attrs.Delete()
		asLog("falhou no passo 7: CreateProcess %s: %v", cmdline, err)
		return 7
	}
	attrs.Delete()
	windows.CloseHandle(pi.Thread)

	var wmu sync.Mutex
	done := make(chan struct{})
	go func() { // tela do shell -> cliente
		buf := make([]byte, 32<<10)
		for {
			var n uint32
			if err := windows.ReadFile(outR, buf, &n, nil); err != nil || n == 0 {
				close(done)
				return
			}
			if asWriteFrame(pf, &wmu, asData, buf[:n]) != nil {
				close(done)
				return
			}
		}
	}()
	go func() { // cliente -> teclado do shell / tamanho
		for {
			typ, b, err := asReadFrame(pin)
			if err != nil {
				// a aba fechou: encerra o shell elevado junto
				_ = windows.TerminateProcess(pi.Process, 1)
				return
			}
			switch typ {
			case asData:
				var n uint32
				_ = windows.WriteFile(inW, b, &n, nil)
			case asResize:
				if len(b) == 4 {
					_ = windows.ResizePseudoConsole(hpc, windows.Coord{X: int16(binary.LittleEndian.Uint16(b)), Y: int16(binary.LittleEndian.Uint16(b[2:]))})
				}
			}
		}
	}()
	_, _ = windows.WaitForSingleObject(pi.Process, windows.INFINITE)
	var exitCode uint32
	_ = windows.GetExitCodeProcess(pi.Process, &exitCode)
	windows.CloseHandle(pi.Process)
	windows.ClosePseudoConsole(hpc) // fecha a saída: o leitor termina
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	p := make([]byte, 4)
	binary.LittleEndian.PutUint32(p, exitCode)
	_ = asWriteFrame(pf, &wmu, asExit, p)
	asLog("shell saiu com %d", exitCode)
	return 0
}

// serveAdminShell: GET /api/admin-shell?shell=<id do shell da aba> -> {cmd}
// A linha que a aba nova (PowerShell ou cmd comum) digita para abrir o shell
// de administrador; ao sair dele, a aba fecha. Só o PC.
func (s *server) serveAdminShell(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("shell")
	kind := "powershell"
	switch {
	case id == "cmd":
		kind = "cmd"
	case strings.HasPrefix(id, "pwsh"):
		kind = "pwsh"
	case strings.HasPrefix(id, "powershell"):
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "só PowerShell ou cmd abrem como administrador"})
		return
	}
	if _, err := adminShellPath(kind); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	dir := filepath.Dir(os.Args[0])
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	tool := filepath.Join(dir, toolHelperExe)
	if !fileExists(tool) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "bethstudio-tool.exe não encontrado"})
		return
	}
	cmd := "& '" + strings.ReplaceAll(tool, "'", "''") + "' " + adminShellFlag + " " + kind + "; exit"
	if kind == "cmd" {
		cmd = `"` + tool + `" ` + adminShellFlag + " cmd & exit"
	}
	writeJSON(w, http.StatusOK, map[string]string{"cmd": cmd})
}
