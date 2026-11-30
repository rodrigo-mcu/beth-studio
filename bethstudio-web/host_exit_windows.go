package main

import (
	"time"

	"golang.org/x/sys/windows"
)

// waitProcessExit espera o processo pid sair e devolve o código de saída. O
// handle só tem consulta e espera: não encerra o processo.
func waitProcessExit(pid uint32) (uint32, time.Time, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return 0, time.Time{}, false
	}
	defer windows.CloseHandle(h)
	if ev, err := windows.WaitForSingleObject(h, windows.INFINITE); err != nil || ev != windows.WAIT_OBJECT_0 {
		return 0, time.Time{}, false
	}
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return 0, time.Time{}, false
	}
	var c, e, k, u windows.Filetime
	var exited time.Time
	if windows.GetProcessTimes(h, &c, &e, &k, &u) == nil {
		exited = time.Unix(0, e.Nanoseconds())
	}
	return code, exited, true
}

// systemExitState: processos, consoles e memória do Windows agora.
func systemExitState() hostExitState {
	var st SysStat
	readMemory(&st)
	out := hostExitState{CommitUsed: st.CommitUsed, CommitLimit: st.CommitLimit, RAMAvail: st.RAMAvail, RAMTotal: st.RAMTotal, OK: st.RAMTotal > 0}
	if ps, err := readProcesses(); err == nil {
		out.OK = true
		out.Procs = len(ps)
		for _, p := range ps {
			if isConsoleHost(p.Name) {
				out.Consoles++
			}
		}
	}
	return out
}
