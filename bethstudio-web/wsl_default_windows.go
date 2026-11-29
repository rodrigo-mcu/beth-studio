//go:build windows

package main

import (
	"context"

	"golang.org/x/sys/windows/registry"
)

// DefaultDistro: o nome da distro padrão do WSL (a do "wsl.default"), lido do
// registro do usuário; "" se não houver.
func (g *wslGate) DefaultDistro(context.Context) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	guid, _, err := k.GetStringValue("DefaultDistribution")
	if err != nil || guid == "" {
		return ""
	}
	d, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss\`+guid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer d.Close()
	name, _, err := d.GetStringValue("DistributionName")
	if err != nil {
		return ""
	}
	return name
}
