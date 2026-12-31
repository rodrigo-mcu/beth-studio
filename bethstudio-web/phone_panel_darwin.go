//go:build darwin

package main

import (
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

// macCPU: a soma dos processos na varredura de 15 s (runAgentProcs).
var macCPU procCPUMeter

func noteMacCPU(nodes []apNode, now time.Time) { macCPU.note(nodes, now, runtime.NumCPU()) }

// panelPC: sem o vm_stat do Gerenciador de tarefas, que é outro processo. O nível é a % de
// memória disponível que o próprio macOS calcula (o número do memory_pressure).
func panelPC(now time.Time) panelPCView {
	v := panelPCView{Now: now.Unix(), OS: "darwin", CPU: macCPU.value(now), Disk: panelRootDisk()}
	total, err := unix.SysctlUint64("hw.memsize")
	free, err2 := unix.SysctlUint32("kern.memorystatus_level")
	if err == nil && err2 == nil && free <= 100 {
		v.RAMTotal, v.RAMUsed = total, total/100*uint64(100-free)
	}
	return v
}
