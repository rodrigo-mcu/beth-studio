//go:build windows

package main

import (
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

// wslVMCPU: a CPU da VM do WSL2, pelo processo dela na varredura de 15 s (scanProcesses).
var wslVMCPU procCPUMeter

func noteWSLVMCPU(win []apNode, now time.Time) {
	var vm []apNode
	for _, n := range win {
		if n.Name == "vmmem" || n.Name == "vmmemwsl" {
			vm = append(vm, n)
		}
	}
	wslVMCPU.note(vm, now, runtime.NumCPU())
}

func panelPC(now time.Time) panelPCView {
	sysLiteMu.Lock()
	l := readSysLite(now)
	sysLiteMu.Unlock()
	v := panelPCView{Now: now.Unix(), OS: "windows", RAMUsed: l.RAMUsed, RAMTotal: l.RAMTotal}
	if l.OK {
		v.CPU = &l.CPU
	}
	var caller, total, free uint64
	if root, err := windows.UTF16PtrFromString(`C:\`); err == nil && windows.GetDiskFreeSpaceEx(root, &caller, &total, &free) == nil {
		v.Disk = &panelDisk{"C:", total, free}
	}
	if l.WSL != nil {
		v.WSL = &panelWSL{WSLLite: *l.WSL}
		if l.WSL.Running {
			v.WSL.CPU = wslVMCPU.value(now)
			v.WSL.TopCPU, v.WSL.TopMem = wslTop3(now, runtime.NumCPU())
		}
		wslMeterMu.Lock()
		if !wslMeterAt.IsZero() {
			v.WSL.At = wslMeterAt.Unix()
		}
		wslMeterMu.Unlock()
	}
	return v
}
