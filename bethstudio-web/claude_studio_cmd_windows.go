//go:build windows

package main

import (
	"context"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// cstCmdExe: o comando como o Claude o roda no Windows (cmd /d /s /c "..."), sem janela. A
// linha vai crua: as aspas do comando não são reescritas.
func cstCmdExe(ctx context.Context, cmd string) *exec.Cmd {
	c := exec.CommandContext(ctx, "cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: `cmd.exe /d /s /c "` + cmd + `"`}
	return c
}

// cstFinalPath: o caminho de verdade. filepath.EvalSymlinks não segue junction.
func cstFinalPath(p string) (string, error) {
	n, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(n, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	c, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	out := windows.UTF16ToString(buf[:min(int(c), len(buf))])
	if rest, ok := strings.CutPrefix(out, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(out, `\\?\`), nil
}
