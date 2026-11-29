package main

// sysmon_lite.go — GET /api/sysmon/lite: só CPU e RAM do sistema, para o
// medidor da barra lateral. É barato (sem lista de processos): a CPU é a
// média desde a consulta anterior; a primeira resposta mede 200 ms.

import (
	"net/http"
	"sync"
	"time"
)

type SysLite struct {
	OK       bool    `json:"ok"`
	CPU      float64 `json:"cpu"`       // % da máquina inteira
	RAMUsed  uint64  `json:"ram_used"`  // bytes
	RAMTotal uint64  `json:"ram_total"` // bytes
	RAMLoad  uint32  `json:"ram_load"`  // %
	// WSL: memória da VM do WSL2 (wsl_meter.go). Só no Windows; nil = sem medidor.
	WSL *WSLLite `json:"wsl,omitempty"`
}

var sysLiteMu sync.Mutex

func serveSysLite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "use GET", http.StatusMethodNotAllowed)
		return
	}
	sysLiteMu.Lock()
	v := readSysLite(time.Now())
	sysLiteMu.Unlock()
	writeJSON(w, http.StatusOK, v)
}
