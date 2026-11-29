//go:build windows

package main

import "time"

var (
	liteCPU    cpuPerf
	liteCPUAt  time.Time
	liteCPUVal float64
)

func sumCPU() (cpuPerf, bool) {
	var a cpuPerf
	cur := readCPUTimes()
	if len(cur) == 0 {
		return a, false
	}
	for _, c := range cur {
		a.Idle += c.Idle
		a.Kernel += c.Kernel
		a.User += c.User
	}
	return a, true
}

// readSysLite: chamado com sysLiteMu travado.
func readSysLite(now time.Time) SysLite {
	var st SysStat
	readMemory(&st)
	v := SysLite{OK: st.RAMTotal > 0, RAMUsed: st.RAMUsed, RAMTotal: st.RAMTotal, RAMLoad: st.RAMLoad, WSL: wslLiteNow(now)}
	if liteCPUAt.IsZero() || now.Sub(liteCPUAt) > time.Minute {
		if a, ok := sumCPU(); ok {
			liteCPU, liteCPUAt = a, now
			time.Sleep(200 * time.Millisecond)
			now = time.Now()
		}
	}
	// Duas consultas muito próximas: devolve a última medida.
	if now.Sub(liteCPUAt) < 150*time.Millisecond {
		v.CPU = liteCPUVal
		return v
	}
	if b, ok := sumCPU(); ok {
		liteCPUVal = round1(cpuBusy(liteCPU, b))
		liteCPU, liteCPUAt = b, now
	}
	v.CPU = liteCPUVal
	return v
}
