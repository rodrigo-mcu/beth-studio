//go:build !windows

package main

import "time"

// Fora do Windows o medidor da barra lateral não aparece (ok=false).
func readSysLite(time.Time) SysLite { return SysLite{} }
