package main

// ponte_v2_studio.go — as partes da ponte v2 que só existem no Studio e no
// bethstudio-tool.exe (o programa Linux tem as suas em ponte_linux_shim.go).

import (
	"os"
	"runtime"
)

// ponteClientDiscover: no Windows o cliente lê o ponte.json (c.file).
func ponteClientDiscover(file string) func() (ponteDiscovery, error) { return nil }

// ponteBinDesc: o programa que roda o CLI.
func ponteBinDesc() string {
	d := "bethstudio-tool (" + runtime.GOOS + ")"
	if buildTime != "" {
		d += ", build " + buildTime
	}
	return d
}

// ponteLocalDiag: o que dá para conferir deste lado sem o Studio.
func ponteLocalDiag(c *ponteClient) []ponteDiagLine {
	var out []ponteDiagLine
	if st, err := os.Stat(c.file); err != nil || st.IsDir() {
		out = append(out, ponteDiagLine{false, "não achei " + c.file + ": o Studio está fechado ou a ponte está desligada (Configurações > Ponte de agentes)"})
	} else {
		out = append(out, ponteDiagLine{true, "arquivo de descoberta: " + c.file})
	}
	if c.side == "wsl" && runtime.GOOS == "windows" {
		out = append(out, ponteDiagLine{false, "este agente do WSL usa o bethstudio-tool.exe do Windows pelo interop (lento e frágil): em Configurações > Ponte de agentes, ligue \"Agentes do WSL pelo Linux\" e use \"Registrar de novo\""})
	}
	return out
}
