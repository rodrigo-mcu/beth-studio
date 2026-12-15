//go:build !windows

package main

// Fora do Windows o nome dos avisos vem do pacote do app (app_identity_windows.go).
const studioAppID = "BethStudio.Studio"

func setStudioAppID() {}

func registerStudioAppID(dataDir string) (int, error) { _ = dataDir; return 0, nil }
