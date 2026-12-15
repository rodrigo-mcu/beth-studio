//go:build !windows

package main

import "context"

// Fora do Windows não há bandeja.
func runTrayWhenFree(ctx context.Context, h *hub, sup *supervisor, ctl hostCtl) {
	_, _, _, _ = ctx, h, sup, ctl
}

func stopTray() {}

func trayBalloon(title, text string) { _, _ = title, text }

func trayBalloonAct(title, text string, onClick func()) { _, _, _ = title, text, onClick }

// wslAlertOpen: fora do Windows não há aviso da bandeja para clicar.
func wslAlertOpen() {}
