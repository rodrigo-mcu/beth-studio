package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ponte_mac.go: as partes puras rodam em qualquer sistema (o CI do Linux e do
// Windows); o caminho Unix de verdade (HTTP + ponte.json 0600) é o mesmo do Linux.

func TestPonteMacSideNormalizesAndResolves(t *testing.T) {
	for _, s := range []string{"mac", "MAC", " macos "} {
		if got := normSide(s); got != ponteMacSide {
			t.Fatalf("normSide(%q) = %q", s, got)
		}
	}
	if normSide("wsl") != "wsl" || normSide("") != "windows" || normSide("windows") != "windows" {
		t.Fatal("mudou os lados antigos")
	}
	h := newPonteHub()
	win := h.register("", "windows-beth", "windows", `C:\beth`, 1)
	mac := h.register("", "mac-api", "mac", "/Users/brian/api", 2)
	if mac.Side != ponteMacSide {
		t.Fatalf("lado: %+v", mac)
	}
	m, err := h.send(win.ID, "mac", "oi do windows")
	if err != nil || m.To != "mac-api" || m.FromSide != "windows" {
		t.Fatalf("para=mac: %+v %v", m, err)
	}
	if m, err := h.send(mac.ID, "windows", "oi do mac"); err != nil || m.To != "windows-beth" || m.FromSide != ponteMacSide {
		t.Fatalf("do mac: %+v %v", m, err)
	}
	// "mac" não acha um agente do WSL
	h2 := newPonteHub()
	w := h2.register("", "wsl-x", "wsl", "/home/x", 3)
	if _, err := h2.send(w.ID, "mac", "?"); err == nil {
		t.Fatal("para=mac achou alguém sem agente do Mac")
	}
}

func TestPonteMacDetectSideFlag(t *testing.T) {
	t.Setenv("WSL_DISTRO_NAME", "")
	if got := ponteDetectSide("mac", "/Users/brian/repo"); got != ponteMacSide {
		t.Fatalf("--lado mac: %q", got)
	}
	if got := ponteDefaultName(ponteMacSide, "/Users/brian/Beth"); got != "mac-beth" {
		t.Fatalf("nome: %q", got)
	}
}

func TestPonteMacToolAndCommand(t *testing.T) {
	app := "/Applications/Beth Studio.app/Contents/MacOS"
	has := func(p string) bool { return p == app+"/bethstudio-tool" }
	if got := ponteMacToolIn(app+"/Beth Studio", has); got != app+"/bethstudio-tool" {
		t.Fatalf("tool: %q", got)
	}
	none := func(string) bool { return false }
	if got := ponteMacToolIn(app+"/Beth Studio", none); got != app+"/Beth Studio" {
		t.Fatalf("sem tool usa o próprio Studio: %q", got)
	}
	if ponteMacToolIn("", has) != "" {
		t.Fatal("sem executável")
	}
	cmd := ponteMacCommand(app + "/bethstudio-tool")
	want := "claude mcp add --scope user beth-ponte -- '" + app + "/bethstudio-tool' ponte-mcp --lado mac"
	if cmd != want {
		t.Fatalf("comando:\n%s\n%s", cmd, want)
	}
	if !strings.Contains(ponteMacCommand(""), "/Applications/Beth Studio.app/") {
		t.Fatal("comando sem caminho padrão")
	}
	if ponteMacPathProblem("/private/var/folders/x/AppTranslocation/ABC/d/Beth Studio.app/Contents/MacOS/bethstudio-tool") == "" {
		t.Fatal("App Translocation passou")
	}
	if ponteMacPathProblem(app+"/bethstudio-tool") != "" || ponteMacPathNote(app+"/bethstudio-tool") != "" {
		t.Fatal("Aplicativos acusou problema")
	}
	if ponteMacPathNote("/Volumes/Beth Studio/Beth Studio.app/Contents/MacOS/bethstudio-tool") == "" {
		t.Fatal("DMG sem aviso")
	}
}

func TestPonteMacFindsClaudeOutsideFinderPATH(t *testing.T) {
	home := "/Users/brian"
	noLook := func(string) (string, error) { return "", errors.New("não está no PATH") }
	set := func(ps ...string) func(string) bool {
		return func(p string) bool {
			for _, x := range ps {
				if filepath.ToSlash(p) == x {
					return true
				}
			}
			return false
		}
	}
	noGlob := func(string) ([]string, error) { return nil, nil }
	if got := ponteMacClaudeIn(home, func(string) (string, error) { return "/x/claude", nil }, set(), noGlob); got != "/x/claude" {
		t.Fatalf("PATH primeiro: %q", got)
	}
	if got := filepath.ToSlash(ponteMacClaudeIn(home, noLook, set("/opt/homebrew/bin/claude", home+"/.local/bin/claude"), noGlob)); got != home+"/.local/bin/claude" {
		t.Fatalf("instalador nativo antes do Homebrew: %q", got)
	}
	if got := filepath.ToSlash(ponteMacClaudeIn(home, noLook, set("/opt/homebrew/bin/claude"), noGlob)); got != "/opt/homebrew/bin/claude" {
		t.Fatalf("Homebrew: %q", got)
	}
	nvm := []string{home + "/.nvm/versions/node/v20.1.0/bin/claude", home + "/.nvm/versions/node/v22.3.0/bin/claude"}
	glob := func(string) ([]string, error) { return nvm, nil }
	if got := filepath.ToSlash(ponteMacClaudeIn(home, noLook, set(nvm...), glob)); got != nvm[1] {
		t.Fatalf("nvm: %q", got)
	}
	if ponteMacClaudeIn(home, noLook, set(), noGlob) != "" {
		t.Fatal("achou claude inexistente")
	}
	p := ponteMacPATH("/Users/brian/.nvm/versions/node/v22/bin/claude", "")
	if !strings.HasPrefix(filepath.ToSlash(p), "/Users/brian/.nvm/versions/node/v22/bin:/opt/homebrew/bin:") || !strings.HasSuffix(p, "/usr/bin:/bin:/usr/sbin:/sbin") {
		t.Fatalf("PATH: %q", p)
	}
}

// Registrar, Verificar, Remover e "ouvir sozinho" no Mac, sem rodar o claude.
func TestPonteSetupMac(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	tool := "/Applications/Beth Studio.app/Contents/MacOS/bethstudio-tool"
	oldTool, oldClaude, oldRun := ponteMacTool, ponteMacClaude, ponteRun
	t.Cleanup(func() { ponteMacTool, ponteMacClaude, ponteRun = oldTool, oldClaude, oldRun })
	ponteMacTool = func() string { return tool }
	ponteMacClaude = func() string { return "/opt/homebrew/bin/claude" }
	var calls [][]string
	ponteRun = func(_ context.Context, name string, args ...string) (string, error) {
		calls = append(calls, append([]string{name}, args...))
		return "ok", nil
	}
	ok, _, err := ponteSetup(context.Background(), "mac", "", "add")
	if !ok || err != nil {
		t.Fatalf("add: %v %v", ok, err)
	}
	last := strings.Join(calls[len(calls)-1], "|")
	if !strings.HasPrefix(last, "/usr/bin/env|PATH=/opt/homebrew/bin:") ||
		!strings.HasSuffix(last, "|/opt/homebrew/bin/claude|mcp|add|--scope|user|beth-ponte|--|"+tool+"|ponte-mcp|--lado|mac") {
		t.Fatalf("add rodou: %s", last)
	}
	if ok, _, _ := ponteSetup(context.Background(), "mac", "", "check"); !ok {
		t.Fatal("check")
	}
	if !strings.Contains(strings.Join(calls[len(calls)-1], " "), "mcp get beth-ponte") {
		t.Fatalf("check rodou: %v", calls[len(calls)-1])
	}
	// "ouvir sozinho": o settings.json do Claude do Mac
	if on, _, err := ponteSetup(context.Background(), "mac", "", "hook-add"); !on || err != nil {
		t.Fatalf("hook-add: %v %v", on, err)
	}
	b, err := os.ReadFile(filepath.Join(cfg, "settings.json"))
	if err != nil || !strings.Contains(string(b), `\"`+tool+`\" ponte-hook`) {
		t.Fatalf("settings.json: %s %v", b, err)
	}
	if on, _, _ := ponteSetup(context.Background(), "mac", "", "hook-check"); !on {
		t.Fatal("hook-check")
	}
	if on, _, _ := ponteSetup(context.Background(), "mac", "", "hook-remove"); on {
		t.Fatal("hook-remove")
	}
	// app numa cópia temporária: não grava um registro que some
	ponteMacTool = func() string { return "/private/var/folders/AppTranslocation/X/Beth Studio.app/Contents/MacOS/bethstudio-tool" }
	if ok, _, err := ponteSetup(context.Background(), "mac", "", "add"); ok || err == nil {
		t.Fatal("registrou com App Translocation")
	}
	// fora do Mac: recusa
	ponteMacTool = func() string { return "" }
	if _, _, err := ponteSetup(context.Background(), "mac", "", "add"); err == nil {
		t.Fatal("registro do Mac fora do Mac")
	}
}

// Dois agentes do Mac pela ponte, de ponta a ponta (HTTP + ponte.json, o
// mesmo caminho do Studio do Mac).
func TestPonteMacMCPEndToEnd(t *testing.T) {
	oldDelay := ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { ponteRegisterDelay = oldDelay })
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("CLAUDE_PID", "")
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "")
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	old := ponte
	ponte = newPonteHub()
	t.Cleanup(func() { ponte = old })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: newServer("tok", port, "", newHub(false))}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	ponteSetAddr(dir, "http://127.0.0.1:"+itoa(port), "tok")
	t.Cleanup(ponteUnpublish)

	a := startMCP(t, "--nome", "mac-a", "--lado", "mac", "--sessao", "e2e-mac-a")
	b := startMCP(t, "--nome", "win-b", "--sessao", "e2e-win-b")
	a.init(t)
	b.init(t)
	deadline := time.Now().Add(3 * time.Second)
	for len(ponte.list()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(ponte.list()); n != 2 {
		t.Fatalf("agentes na ponte: %d", n)
	}
	if r := b.call(t, "ponte_enviar", map[string]any{"para": "mac", "mensagem": "build passou?"}); !strings.Contains(r, "Enviada a mac-a") {
		t.Fatalf("enviar para mac: %s", r)
	}
	if got := a.call(t, "ponte_aguardar", map[string]any{"segundos": 2}); !strings.Contains(got, "build passou?") {
		t.Fatalf("mac recebeu: %s", got)
	}
	if got := b.call(t, "ponte_agentes", map[string]any{}); !strings.Contains(got, "mac-a (mac") {
		t.Fatalf("agentes: %s", got)
	}
}

func TestPonteRedeFirewallTextMacAndLinux(t *testing.T) {
	if got := macAppBundleOf("/Applications/Beth Studio.app/Contents/MacOS/Beth Studio"); got != "/Applications/Beth Studio.app" {
		t.Fatalf("bundle: %q", got)
	}
	if macAppBundleOf("/usr/local/bin/bethstudio-web") != "" {
		t.Fatal("fora de .app")
	}
	on := ponteRedeFirewallText("darwin", "on", "/Applications/Beth Studio.app", 47800)
	if !strings.Contains(on, "Rede Local") || !strings.Contains(on, "--unblockapp '/Applications/Beth Studio.app'") {
		t.Fatalf("mac ligado: %s", on)
	}
	if off := ponteRedeFirewallText("darwin", "off", "", 47800); strings.Contains(off, "sudo") || !strings.Contains(off, "desligado") {
		t.Fatalf("mac desligado: %s", off)
	}
	if lin := ponteRedeFirewallText("linux", "", "", 47800); !strings.Contains(lin, "47800/tcp") {
		t.Fatalf("linux: %s", lin)
	}
}

func TestMacFirewallState(t *testing.T) {
	old := ponteRun
	t.Cleanup(func() { ponteRun = old })
	for out, want := range map[string]string{
		"Firewall is disabled. (State = 0)": "off",
		"Firewall is enabled. (State = 1)":  "on",
		"Firewall is blocking all non-essential incoming connections. (State = 2)": "on",
		"???": "",
	} {
		ponteRun = func(context.Context, string, ...string) (string, error) { return out, nil }
		if got := macFirewallState(context.Background()); got != want {
			t.Fatalf("%q -> %q, quer %q", out, got, want)
		}
	}
	ponteRun = func(context.Context, string, ...string) (string, error) { return "", errors.New("x") }
	if macFirewallState(context.Background()) != "" {
		t.Fatal("erro virou estado")
	}
}
