//go:build !windows

package main

import "context"

// Fora do Windows não há bandeja.
func runTrayWhenFree(ctx context.Context, h *hub, sup *supervisor, ctl hostCtl) {
	_, _, _, _ = ctx, h, sup, ctl
}

func stopTray() {}

// Sem bandeja, o aviso ainda vai para a aba Início (home_page.go).
func trayBalloon(title, text string) { noteNotice(title, text) }

func trayBalloonAct(title, text string, onClick func()) {
	_ = onClick
	noteNotice(title, text)
}

// wslAlertOpen: fora do Windows não há aviso da bandeja para clicar.
func wslAlertOpen() {}

// procsAlertOpen: idem para o aviso de processos demais.
func procsAlertOpen() {}
