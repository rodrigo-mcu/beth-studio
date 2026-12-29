//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// rtrSupported: a opção aparece neste sistema. No Windows ela inclui os terminais do WSL.
const rtrSupported = true

// rtrSpawn inicia o Router separado do Studio: fechar ou reiniciar o Studio não o derruba.
// Trocável nos testes.
var rtrSpawn = func(tool string) error {
	c := exec.Command(tool, rtrFlag)
	c.Dir = dataDir() // e não a pasta do programa, para não a prender
	c.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("não consegui iniciar o %s: %w", filepath.Base(tool), err)
	}
	go func() { _ = c.Wait() }()
	return nil
}

var rtrMirroredRe = regexp.MustCompile(`(?im)^\s*networkingMode\s*=\s*mirrored\s*$`)

// rtrWSLIP: o endereço deste computador visto pelo WSL; "" = a placa do WSL não existe agora.
// Trocável nos testes.
var rtrWSLIP = func() string {
	if ip := wslHostIP(); ip != "" {
		return ip
	}
	if b, err := os.ReadFile(filepath.Join(windowsHomeDir(), ".wslconfig")); err == nil && rtrMirroredRe.Match(b) {
		return "127.0.0.1"
	}
	return ""
}

func rtrRuleName(port int) string { return "Beth Studio Router - WSL " + strconv.Itoa(port) }

// rtrFirewallScript: a regra de entrada, só a porta do Router e só da rede do WSL (como a da
// ponte, ponteWSLFirewallScript).
func rtrFirewallScript(port int) string {
	n := psQuote(rtrRuleName(port))
	return "$ErrorActionPreference='Stop'\n" +
		"try {\n" +
		"  Get-NetFirewallRule -DisplayName " + n + " -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n" +
		"  New-NetFirewallRule -DisplayName " + n + " -Direction Inbound -Action Allow -Protocol TCP" +
		" -LocalPort " + strconv.Itoa(port) + " -RemoteAddress 172.16.0.0/12 -Profile Any | Out-Null\n" +
		"  exit 0\n" +
		"} catch { exit 3 }\n"
}

// rtrFirewallOK: a regra existe. Sem ela, escutar na placa do WSL abriria o aviso do firewall do
// Windows, e uma recusa ali bloquearia o programa. Trocável nos testes.
var rtrFirewallOK = func(port int) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\FirewallRules`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return false
	}
	for _, n := range names {
		v, _, err := k.GetStringValue(n)
		if err == nil && strings.Contains(v, "|Name="+rtrRuleName(port)+"|") && strings.Contains(v, "|Active=TRUE|") && strings.Contains(v, "|Action=Allow|") {
			return true
		}
	}
	return false
}
