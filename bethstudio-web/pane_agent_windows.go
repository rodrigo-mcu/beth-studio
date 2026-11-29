//go:build windows

package main

// pane_agent_windows.go — o agente de um terminal ainda roda? E encerrar à
// força (só depois de a pessoa confirmar). Usado pelo "Reiniciar sessão"
// (pane_clear.go). Sempre confere a hora de início: PID reciclado não conta.

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

func agentAlive(a paneAgentUse) bool {
	if a.Side == "wsl" {
		return linuxAgentAlive(a)
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(a.PID))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	if ev, _ := windows.WaitForSingleObject(h, 0); ev == windows.WAIT_OBJECT_0 {
		return false // já terminou
	}
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return false
	}
	return apAbs(apUnix(c.Nanoseconds()/100+116444736000000000)-a.Start) <= 3
}

func agentKill(a paneAgentUse) error {
	if a.Side == "wsl" {
		return linuxAgentKill(a)
	}
	if a.PID <= 4 || a.PID == os.Getpid() || a.PID == int(hostPIDFromFile()) || strings.HasPrefix(a.Name, "bethstudio") {
		return errors.New("este processo não é do agente")
	}
	if !agentAlive(a) {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(a.PID))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func linuxAgentAlive(a paneAgentUse) bool {
	if !safeDistroName(a.Distro) || a.PID <= 1 {
		return false
	}
	o, err := runHiddenOutput(5*time.Second, system32("wsl.exe"), "-d", a.Distro, "-e", "sh", "-c",
		"echo $(date +%s) $(ps -o etimes= -p "+strconv.Itoa(a.PID)+" 2>/dev/null)")
	if err != nil {
		return true // sem resposta: não dá para dizer que saiu
	}
	f := strings.Fields(string(o))
	if len(f) < 2 {
		return false
	}
	now, e1 := strconv.ParseInt(f[0], 10, 64)
	et, e2 := strconv.ParseInt(f[1], 10, 64)
	return e1 == nil && e2 == nil && apAbs(now-et-a.Start) <= 3
}

func linuxAgentKill(a paneAgentUse) error {
	if !safeDistroName(a.Distro) || a.PID <= 1 {
		return errors.New("processo inválido")
	}
	if !linuxAgentAlive(a) {
		return nil
	}
	p := strconv.Itoa(a.PID)
	_, err := runHiddenOutput(10*time.Second, system32("wsl.exe"), "-d", a.Distro, "-e", "sh", "-c",
		"kill -TERM "+p+" 2>/dev/null; sleep 2; kill -KILL "+p+" 2>/dev/null; exit 0")
	return err
}
