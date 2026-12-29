package main

// wsl_meter.go — memória da VM do WSL2 para o terceiro medidor da barra
// lateral (pinguim). Não abre wsl.exe: reaproveita a leitura de /proc/meminfo
// que a varredura de processos (scanProcesses, a cada 15 s) já guarda em
// wslMemNow, e a lista de distros ligadas da mesma varredura.

import (
	"sort"
	"sync"
	"time"
)

// WSLLite: o que o medidor do WSL mostra. Todas as distros rodam na mesma VM,
// então Used/Total são da VM (MemTotal − MemAvailable sobre MemTotal).
type WSLLite struct {
	Measured bool     `json:"measured"` // false = a varredura ainda não rodou
	Running  bool     `json:"running"`
	Distros  []string `json:"distros,omitempty"`
	Used     uint64   `json:"used"`  // bytes
	Total    uint64   `json:"total"` // bytes
	Load     uint32   `json:"load"`  // %
}

// wslMeterStale: sem varredura nova há mais que isso, o valor não vale mais.
const wslMeterStale = 90 * time.Second

var (
	wslMeterMu      sync.Mutex
	wslMeterRunning []string
	wslMeterAt      time.Time
)

// noteWSLMeter: chamado pela varredura com as distros ligadas naquele momento.
func noteWSLMeter(running []string, now time.Time) {
	wslMeterMu.Lock()
	wslMeterRunning = append([]string(nil), running...)
	wslMeterAt = now
	wslMeterMu.Unlock()
}

// wslLiteNow: o medidor a partir da última varredura.
func wslLiteNow(now time.Time) *WSLLite {
	wslMeterMu.Lock()
	running, at := wslMeterRunning, wslMeterAt
	wslMeterMu.Unlock()
	if at.IsZero() || now.Sub(at) > wslMeterStale {
		return &WSLLite{}
	}
	return wslLiteFrom(running, func(d string) (linuxMemInfo, bool) {
		v, ok := wslMemNow.Load(d)
		if !ok {
			return linuxMemInfo{}, false
		}
		return v.(linuxMemInfo), true
	})
}

// wslLiteFrom: as distros ligadas e a memória lida de cada uma. A VM é uma
// só; vale a leitura com o maior MemTotal (todas deveriam ser iguais).
func wslLiteFrom(running []string, mem func(string) (linuxMemInfo, bool)) *WSLLite {
	v := &WSLLite{Measured: true}
	if len(running) == 0 {
		return v
	}
	v.Distros = append([]string(nil), running...)
	sort.Strings(v.Distros)
	var best linuxMemInfo
	for _, d := range v.Distros {
		if m, ok := mem(d); ok && m.Total > best.Total {
			best = m
		}
	}
	if best.Total == 0 {
		// ligada, mas a memória ainda não foi lida
		v.Measured = false
		v.Running = true
		return v
	}
	v.Running = true
	v.Total = best.Total
	if best.Avail < best.Total {
		v.Used = best.Total - best.Avail
	}
	v.Load = uint32((v.Used*100 + v.Total/2) / v.Total)
	return v
}

// wslRunningSeen: as distros que a última varredura viu ligadas, se ela é recente. Não abre
// processo.
func wslRunningSeen(now time.Time, fresh time.Duration) []string {
	wslMeterMu.Lock()
	defer wslMeterMu.Unlock()
	if wslMeterAt.IsZero() || now.Sub(wslMeterAt) > fresh {
		return nil
	}
	return append([]string(nil), wslMeterRunning...)
}
