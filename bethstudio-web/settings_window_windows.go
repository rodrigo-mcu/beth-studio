//go:build windows

package main

// settings_window_windows.go — o processo da janela de Configurações (settings_window.go).

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	settingsAppUserID       = "BethStudio.Settings"
	statsAppUserID          = "BethStudio.RouterStats"
	wmGetMinMaxInfo         = 0x0024
	monitorDefaultToNearest = 2
	swShowNormal            = 1
	swShowMinimized         = 2
	wpfRestoreToMaximized   = 2
)

var (
	procFindWindowExW      = user32.NewProc("FindWindowExW")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procMonitorFromRect    = user32.NewProc("MonitorFromRect")
	procGetMonitorInfoW    = user32.NewProc("GetMonitorInfoW")
)

type windowPlacement struct {
	Length, Flags, ShowCmd uint32
	Min, Max               winPoint
	Normal                 winRect
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work winRect
	Flags         uint32
}

type minMaxInfo struct{ Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack winPoint }

// statsPageMode: a página das Estatísticas do Router (frontend/src/main.tsx).
const statsPageMode = "routerstats"

// --- no Studio ---------------------------------------------------------------

type settingsWinProc struct {
	cmd   *exec.Cmd
	title string
	done  chan struct{}
}

func (p *settingsWinProc) hwnd() uintptr {
	return processWindow("BethStudioWeb", p.title, uint32(p.cmd.Process.Pid))
}

func (p *settingsWinProc) Focus() {
	if h := p.hwnd(); h != 0 { // ainda abrindo: ela aparece sozinha e pergunta a seção
		allowForeground()
		bringToFront(h)
	}
}

// Kill pede para fechar (a janela grava a posição) e só depois encerra o processo.
func (p *settingsWinProc) Kill() {
	if h := p.hwnd(); h != 0 {
		_, _, _ = procPostMessageW.Call(h, wmClose, 0, 0)
		select {
		case <-p.done:
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
	_ = p.cmd.Process.Kill()
}

// processWindow: a janela de classe e título dados que é do processo pid (pode haver outro
// Studio aberto, de teste, com uma janela de mesmo título).
func processWindow(class, title string, pid uint32) uintptr {
	c, _ := windows.UTF16PtrFromString(class)
	t, _ := windows.UTF16PtrFromString(title)
	var h uintptr
	for {
		h, _, _ = procFindWindowExW.Call(0, h, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)))
		if h == 0 {
			return 0
		}
		var owner uint32
		_, _, _ = procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&owner)))
		if owner == pid {
			return h
		}
	}
}

func launchSettingsWindow(s *server, section string, onExit func(failed bool)) (termProc, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	title, page := settingsWindowTitle, "settings&sec="+url.QueryEscape(section)
	if section == statsSection {
		title, page = statsWindowTitle, statsPageMode
	}
	cmd := exec.Command(self, "--settings")
	cmd.Dir = filepath.Dir(self)
	cmd.Env = append(os.Environ(),
		termEnvURL+"="+fmt.Sprintf("%s/?t=%s&mode=%s", s.origin, s.token, page))
	allowForeground()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000 | 0x00000008 | 0x00000200, // CREATE_NO_WINDOW | DETACHED | NEW_GROUP
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("não foi possível abrir a janela %s: %w", title, err)
	}
	p := &settingsWinProc{cmd: cmd, title: title, done: make(chan struct{})}
	started := time.Now()
	go func() {
		err := cmd.Wait()
		close(p.done)
		// saiu com erro logo ao abrir (ex.: o WebView2 recusou): a página volta para a caixa
		onExit(err != nil && time.Since(started) < 20*time.Second)
	}()
	log.Printf("%s: janela aberta (pid %d)", title, cmd.Process.Pid)
	return p, nil
}

// frontStudioWindow: a janela de Configurações pediu algo que aparece no Studio.
func frontStudioWindow() { showStudioWindow() }

// --- processo da janela (--settings) -----------------------------------------

func runSettingsMode(devtools bool) {
	pageURL := os.Getenv(termEnvURL)
	if pageURL == "" {
		fatal("--settings só é aberto pelo Studio (falta a URL)")
	}
	_ = os.Unsetenv(termEnvURL)
	attachParentConsole()
	logClose := setupLog()
	defer logClose()
	settings.load(dataDir())

	// webviewDataName fica o do Studio: o mesmo perfil, o mesmo Chromium
	title, appID, path := settingsWindowTitle, settingsAppUserID, settingsPlaceFile()
	if u, err := url.Parse(pageURL); err == nil && u.Query().Get("mode") == statsPageMode {
		title, appID, path = statsWindowTitle, statsAppUserID, statsPlaceFile()
	}
	windowTitle = title
	if p, err := windows.UTF16PtrFromString(appID); err == nil {
		_, _, _ = procSetAppID.Call(uintptr(unsafe.Pointer(p)))
	}
	go exitWithParent()

	windowMinW, windowMinH = settingsWinMinW, settingsWinMinH
	windowOpening = func(hwnd uintptr) {
		if p, ok := loadWinPlace(path); ok {
			placeWindow(hwnd, p)
		}
	}
	windowPlaced = func(hwnd uintptr) {
		if p, ok := readWindowPlace(hwnd); ok {
			if err := saveWinPlace(path, p); err != nil {
				log.Printf("configurações: posição da janela: %v", err)
			}
		}
	}
	if err := openWindow(pageURL, devtools, settingsWinW, settingsWinH); err != nil {
		log.Printf("configurações: %v", err)
		logClose()
		os.Exit(1) // o Studio abre a caixa no lugar
	}
}

// exitWithParent: o Studio que abriu esta janela terminou (saiu ou caiu); ela não serve mais.
func exitWithParent() {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(os.Getppid()))
	if err != nil {
		os.Exit(0)
	}
	_, _ = windows.WaitForSingleObject(h, windows.INFINITE)
	log.Printf("configurações: o Studio terminou, fechando a janela")
	os.Exit(0)
}

func readWindowPlace(hwnd uintptr) (winPlace, bool) {
	wp := windowPlacement{}
	wp.Length = uint32(unsafe.Sizeof(wp))
	if ok, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp))); ok == 0 {
		return winPlace{}, false
	}
	r := wp.Normal
	return winPlace{
		X: int(r.Left), Y: int(r.Top), W: int(r.Right - r.Left), H: int(r.Bottom - r.Top),
		Max: wp.ShowCmd == swMaximize || wp.ShowCmd == swShowMinimized && wp.Flags&wpfRestoreToMaximized != 0,
	}, true
}

func placeWindow(hwnd uintptr, p winPlace) {
	rc := winRect{int32(p.X), int32(p.Y), int32(p.X + p.W), int32(p.Y + p.H)}
	mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rc)), monitorDefaultToNearest)
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return
	}
	w := mi.Work
	p = fitWinPlace(p, [4]int{int(w.Left), int(w.Top), int(w.Right - w.Left), int(w.Bottom - w.Top)}, settingsWinMinW, settingsWinMinH)
	wp := windowPlacement{ShowCmd: swShowNormal, Normal: winRect{int32(p.X), int32(p.Y), int32(p.X + p.W), int32(p.Y + p.H)}}
	if p.Max {
		wp.ShowCmd = swMaximize
	}
	wp.Length = uint32(unsafe.Sizeof(wp))
	_, _, _ = procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
}
