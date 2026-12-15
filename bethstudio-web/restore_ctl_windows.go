//go:build windows

package main

// restore_ctl_windows.go — o canal local do comando `restaurar` (restore_ctl.go).
//
// Modelo de segurança:
//   - named pipe \\.\pipe\bethstudio-ctl-<hash da pasta de dados + host de teste>,
//     só local (PIPE_REJECT_REMOTE_CLIENTS: nada pela rede, nem SMB);
//   - a DACL dá acesso SÓ ao usuário do Windows que roda o Studio (D:P(A;;GA;;;<SID>)):
//     outro usuário do PC não abre o canal; processo de baixa integridade (navegador
//     em sandbox) também não, pelo rótulo de integridade média padrão do objeto;
//   - o primeiro pipe é criado com FILE_FLAG_FIRST_PIPE_INSTANCE: se alguém criou
//     esse nome antes, o Studio não atende (e registra) em vez de dividir o nome;
//   - o Studio confere o dono do processo do outro lado (o mesmo SID) e registra o
//     PID e o programa, lidos do sistema;
//   - o comando confere que quem criou o pipe é um processo do mesmo usuário (um
//     usuário diferente não consegue se passar pelo Studio) e abre com
//     SECURITY_IDENTIFICATION (o Studio não age em nome do comando);
//   - não há token: o canal só existe para quem já é o usuário. O token da página
//     continua só na página, e o canal só aceita restaurar (nada de digitar em
//     terminal, ler tela ou mexer em configuração).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ctlPipePath() string { return `\\.\pipe\` + ctlChannelName() }

// ctlUserSID: o SID do usuário deste processo.
func ctlUserSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// processUserSID: o SID do dono do processo pid.
func processUserSID(pid uint32) (string, error) {
	ph, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(ph)
	var tok windows.Token
	if err := windows.OpenProcessToken(ph, windows.TOKEN_QUERY, &tok); err != nil {
		return "", err
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// ctlListen cria o canal e atende até ctx acabar. Erro: o canal não pôde ser criado.
func ctlListen(ctx context.Context, serve func(rw io.ReadWriter, peer ctlPeer)) error {
	sid, err := ctlUserSID()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + sid + ")")
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name := windows.StringToUTF16Ptr(ctlPipePath())
	mk := func(first bool) (windows.Handle, error) {
		flags := uint32(windows.PIPE_ACCESS_DUPLEX)
		if first {
			flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
		}
		return windows.CreateNamedPipe(name, flags,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
			windows.PIPE_UNLIMITED_INSTANCES, 64<<10, 64<<10, 0, sa)
	}
	h, err := mk(true)
	if err != nil {
		return fmt.Errorf("canal %s: %w", ctlPipePath(), err)
	}
	// ConnectNamedPipe bloqueia: no fim, uma conexão de mentira o solta
	go func() {
		<-ctx.Done()
		if c, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0); err == nil {
			windows.CloseHandle(c)
		}
	}()
	go func() {
		for {
			err := windows.ConnectNamedPipe(h, nil)
			if ctx.Err() != nil {
				windows.CloseHandle(h)
				return
			}
			if err != nil && err != windows.ERROR_PIPE_CONNECTED {
				windows.CloseHandle(h)
			} else {
				go ctlHandle(h, sid, serve)
			}
			for {
				h, err = mk(false)
				if err == nil {
					break
				}
				if ctx.Err() != nil {
					return
				}
				log.Printf("ctl: não criei a próxima instância do canal: %v", err)
				time.Sleep(time.Second)
			}
		}
	}()
	return nil
}

func ctlHandle(h windows.Handle, sid string, serve func(rw io.ReadWriter, peer ctlPeer)) {
	defer windows.CloseHandle(h)
	defer windows.DisconnectNamedPipe(h)
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(h, &pid); err != nil {
		return
	}
	peer := ctlPeer{PID: int(pid)}
	if img, ph, err := processImage(pid); err == nil {
		windows.CloseHandle(ph)
		peer.Exe = img
	}
	if got, err := processUserSID(pid); err != nil || got != sid {
		eventsLog.note("studio", "COMANDO_LOCAL recusado %s motivo=outro_usuario", peerLog(peer))
		return
	}
	serve(handleFile{h}, peer)
	_ = windows.FlushFileBuffers(h)
}

// ctlTrustServer: os testes do canal rodam o servidor no próprio processo de teste.
// O Studio é o bethstudio-web.exe (ou a cópia renomeada durante a instalação:
// bethstudio-web.<n>.running, bethstudio-web.exe.old).
var ctlTrustServer = func(img string) bool {
	b := strings.ToLower(filepath.Base(img))
	if !strings.HasPrefix(b, "bethstudio-web.") || strings.Contains(b, ".test") {
		return false
	}
	return strings.HasSuffix(b, ".exe") || strings.HasSuffix(b, ".running") || strings.HasSuffix(b, ".old")
}

type ctlConn struct{ handleFile }

func (c ctlConn) Close() error { return windows.CloseHandle(c.h) }

var errCtlNoStudio = errors.New("o Beth Studio não está aberto (ou é uma versão sem o comando restaurar): abra pela bandeja e tente de novo")

// ctlDial abre o canal do Studio deste usuário e confere quem está do outro lado.
func ctlDial() (io.ReadWriteCloser, error) {
	name := windows.StringToUTF16Ptr(ctlPipePath())
	var h windows.Handle
	var err error
	for i := 0; i < 50; i++ {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err != windows.ERROR_PIPE_BUSY {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		if err == windows.ERROR_FILE_NOT_FOUND {
			return nil, errCtlNoStudio
		}
		return nil, fmt.Errorf("não consegui abrir o canal do Studio: %v", err)
	}
	var spid uint32
	if err := windows.GetNamedPipeServerProcessId(h, &spid); err != nil {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("canal sem dono: %v", err)
	}
	mine, err := ctlUserSID()
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	got, err := processUserSID(spid)
	img, ph, ierr := processImage(spid)
	if ierr == nil {
		windows.CloseHandle(ph)
	}
	if err != nil || got != mine || ierr != nil || !ctlTrustServer(img) {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("quem atende o canal não é o Beth Studio deste usuário (pid %d, %s); nada foi enviado", spid, img)
	}
	return ctlConn{handleFile{h}}, nil
}

// wslMemRead: a memória do Linux da distro, se ela já está rodando (nunca liga uma parada).
func wslMemRead(distro string) (linuxMemInfo, bool) {
	running := false
	for _, d := range apRunningDistros() {
		running = running || strings.EqualFold(d, distro)
	}
	if !running {
		return linuxMemInfo{}, false
	}
	o, err := runHiddenOutput(10*time.Second, system32("wsl.exe"), "-d", distro, "-e", "sh", "-c", "true"+apLinuxMemScript)
	if err != nil && len(o) == 0 {
		return linuxMemInfo{}, false
	}
	m, ok := parseLinuxMem(string(o))
	if ok {
		wslMemNow.Store(distro, m)
	}
	return m, ok
}
