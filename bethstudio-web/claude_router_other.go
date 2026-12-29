//go:build !windows

package main

import "errors"

// No Mac e no Linux o Router ainda não é oferecido: falta conferir o processo separado, a troca
// de versão e o apiKeyHelper nesses sistemas. O resto do código é o mesmo e compila.
const rtrSupported = false

var rtrSpawn = func(string) error { return errors.New("o Router ainda só existe no Windows") }

var rtrWSLIP = func() string { return "" }

func rtrFirewallScript(int) string { return "" }

var rtrFirewallOK = func(int) bool { return false }
