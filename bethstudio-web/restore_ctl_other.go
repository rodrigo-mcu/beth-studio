//go:build !windows

package main

// restore_ctl_other.go — o canal do comando `restaurar` fora do Windows: socket
// Unix na pasta de dados, com permissão só do usuário (0600). O PID de quem
// pede não é lido do sistema aqui (o log fica com "pid ?").

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
)

func ctlSocketPath() string {
	return filepath.Join(dataDir(), ctlChannelName()+".sock")
}

func ctlListen(ctx context.Context, serve func(rw io.ReadWriter, peer ctlPeer)) error {
	p := ctlSocketPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.Remove(p)
	ln, err := net.Listen("unix", p)
	if err != nil {
		return err
	}
	_ = os.Chmod(p, 0o600)
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		_ = os.Remove(p)
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				serve(c, ctlPeer{})
			}()
		}
	}()
	return nil
}

var errCtlNoStudio = errors.New("o Beth Studio não está aberto (ou é uma versão sem o comando restaurar)")

func ctlDial() (io.ReadWriteCloser, error) {
	c, err := net.Dial("unix", ctlSocketPath())
	if err != nil {
		return nil, errCtlNoStudio
	}
	return c, nil
}

func wslMemRead(distro string) (linuxMemInfo, bool) {
	_ = distro
	return linuxMemInfo{}, false
}
