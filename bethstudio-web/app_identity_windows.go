//go:build windows

package main

// app_identity_windows.go — o nome "Beth Studio" nos avisos do Windows.
//
// Os avisos da bandeja (Shell_NotifyIcon) viram notificações do Windows com o
// nome do aplicativo que o Windows acha para o processo. Sem identidade própria,
// ele casa o caminho do exe com um atalho do menu Iniciar; depois de instalar sem
// derrubar o host, o Studio em uso roda como bethstudio-web.<n>.running, nenhum
// atalho aponta para ele e o aviso saía com o nome do arquivo (Rodrigo,
// 2026-12-15: "bethstudio-web.1796946176.running").
//
// Agora o Studio tem um AppUserModelID fixo (BethStudio.Studio):
//   - o processo da janela principal o declara antes de abrir janelas;
//   - HKCU\Software\Classes\AppUserModelId\BethStudio.Studio tem DisplayName
//     "Beth Studio" e o ícone (copiado para <dados>\ui\bethstudio.ico);
//   - os atalhos do Beth Studio (menu Iniciar, área de trabalho e os fixados na
//     barra de tarefas) ganham o mesmo ID, para o botão da janela continuar
//     junto do atalho fixado (antes, com o exe renomeado, ele já se separava).

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const studioAppID = "BethStudio.Studio"

//go:embed winres/bethstudio.ico
var studioIcon []byte

var (
	procPropVarClear  = ole32.NewProc("PropVariantClear")
	procSetStudioAUMI = windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")
)

// setStudioAppID: chamado no começo do Studio (janela principal), antes de qualquer janela.
func setStudioAppID() {
	p, err := windows.UTF16PtrFromString(studioAppID)
	if err != nil {
		return
	}
	_, _, _ = procSetStudioAUMI.Call(uintptr(unsafe.Pointer(p)))
}

// registerStudioAppID: o nome e o ícone do ID no registro do usuário, e o ID nos
// atalhos do Beth Studio. Roda em segundo plano; erro só vai para o log.
func registerStudioAppID(dataDir string) (stamped int, err error) {
	runtime.LockOSThread() // COM: o apartamento é da thread
	defer runtime.UnlockOSThread()
	icon := ""
	if dataDir != "" && len(studioIcon) > 0 {
		p := filepath.Join(dataDir, "ui", "bethstudio.ico")
		if b, e := os.ReadFile(p); e != nil || len(b) != len(studioIcon) {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if os.WriteFile(p, studioIcon, 0o644) == nil {
				icon = p
			}
		} else {
			icon = p
		}
	}
	if err = registerAppIDKey(studioAppID, "Beth Studio", icon); err != nil {
		return 0, err
	}
	for _, lnk := range studioShortcuts() {
		if ok, e := stampShortcutAppID(lnk, studioAppID, isStudioTarget); e == nil && ok {
			stamped++
		}
	}
	return stamped, nil
}

func registerAppIDKey(id, name, icon string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+id, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if cur, _, e := k.GetStringValue("DisplayName"); e != nil || cur != name {
		if err := k.SetStringValue("DisplayName", name); err != nil {
			return err
		}
	}
	if icon != "" {
		if cur, _, e := k.GetStringValue("IconUri"); e != nil || cur != icon {
			if err := k.SetStringValue("IconUri", icon); err != nil {
				return err
			}
		}
	}
	return nil
}

// isStudioTarget: o atalho abre o Beth Studio (bethstudio-web.exe).
func isStudioTarget(target string) bool {
	return strings.EqualFold(filepath.Base(target), "bethstudio-web.exe")
}

// studioShortcuts: os .lnk que podem abrir o Studio (menu Iniciar, área de trabalho, barra de tarefas).
func studioShortcuts() []string {
	var dirs []string
	if a := os.Getenv("APPDATA"); a != "" {
		dirs = append(dirs,
			filepath.Join(a, `Microsoft\Windows\Start Menu\Programs`),
			filepath.Join(a, `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`))
	}
	if u := os.Getenv("USERPROFILE"); u != "" {
		dirs = append(dirs, filepath.Join(u, "Desktop"))
	}
	var out []string
	for _, d := range dirs {
		ents, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".lnk") {
				out = append(out, filepath.Join(d, e.Name()))
			}
		}
	}
	return out
}

// --- COM: IShellLinkW, IPersistFile, IPropertyStore ----------------------------

var (
	clsidShellLink    = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLinkW     = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile    = windows.GUID{Data1: 0x0000010b, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPropertyStore  = windows.GUID{Data1: 0x886D8EEB, Data2: 0x8CF2, Data3: 0x4446, Data4: [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	pkeyAppUserModelI = propertyKey{FmtID: windows.GUID{Data1: 0x9F4C2855, Data2: 0x9F79, Data3: 0x4B39, Data4: [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}, PID: 5}
)

type propertyKey struct {
	FmtID windows.GUID
	PID   uint32
}

// propVariant: PROPVARIANT de 64 bits (24 bytes); só VT_LPWSTR é usado.
type propVariant struct {
	VT  uint16
	_   [3]uint16
	Val uintptr
	_   uintptr
}

const vtLPWSTR = 31

// comQI: IUnknown::QueryInterface (comCall e comRelease: webhost_windows.go, pickfolder_windows.go).
func comQI(o uintptr, iid *windows.GUID) (uintptr, error) {
	var out uintptr
	if hr := comCall(o, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); hr != 0 || out == 0 {
		return 0, syscall.Errno(hr)
	}
	return out, nil
}

// openShortcut abre o .lnk (mode: STGM_READ=0 ou STGM_READWRITE=2): o IShellLinkW e o IPersistFile.
func openShortcut(lnk string, mode uintptr) (link, pf uintptr, err error) {
	if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1 /* CLSCTX_INPROC_SERVER */, uintptr(unsafe.Pointer(&iidShellLinkW)), uintptr(unsafe.Pointer(&link))); hr != 0 || link == 0 {
		return 0, 0, syscall.Errno(hr)
	}
	pf, err = comQI(link, &iidPersistFile)
	if err != nil {
		comRelease(link)
		return 0, 0, err
	}
	p16, err := windows.UTF16PtrFromString(lnk)
	if err == nil {
		if hr := comCall(pf, 5, uintptr(unsafe.Pointer(p16)), mode); hr != 0 {
			err = syscall.Errno(hr)
		}
	}
	if err != nil {
		comRelease(pf)
		comRelease(link)
		return 0, 0, err
	}
	return link, pf, nil
}

// comInit inicia o COM e prende a goroutine à thread até o fim: o apartamento é da thread.
func comInit() func() {
	runtime.LockOSThread()
	if r, _, _ := procCoInitializeEx.Call(0, 0x2); r == 0 || r == 1 {
		return func() {
			procCoUninitialize.Call()
			runtime.UnlockOSThread()
		}
	}
	return runtime.UnlockOSThread
}

// stampShortcutAppID põe o AppUserModelID no atalho lnk, se ele abre o Studio
// (isTarget) e ainda não tem esse ID. true = gravou. Primeiro só lê: o atalho
// já certo não é aberto para escrita.
func stampShortcutAppID(lnk, id string, isTarget func(string) bool) (bool, error) {
	defer comInit()()
	target, have, err := shortcutInfo(lnk)
	if err != nil {
		return false, err
	}
	if (isTarget != nil && !isTarget(target)) || have == id {
		return false, nil
	}
	link, pf, err := openShortcut(lnk, 2)
	if err != nil {
		return false, err
	}
	defer comRelease(link)
	defer comRelease(pf)
	ps, err := comQI(link, &iidPropertyStore)
	if err != nil {
		return false, err
	}
	defer comRelease(ps)
	id16, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return false, err
	}
	v := propVariant{VT: vtLPWSTR, Val: uintptr(unsafe.Pointer(id16))}
	if hr := comCall(ps, 6, uintptr(unsafe.Pointer(&pkeyAppUserModelI)), uintptr(unsafe.Pointer(&v))); hr != 0 {
		return false, syscall.Errno(hr)
	}
	runtime.KeepAlive(id16) // v.Val é só um número para o coletor
	if hr := comCall(ps, 7); hr != 0 { // Commit
		return false, syscall.Errno(hr)
	}
	if hr := comCall(pf, 6, 0, 1); hr != 0 { // IPersistFile::Save(NULL, TRUE)
		return false, syscall.Errno(hr)
	}
	return true, nil
}

// shortcutInfo abre o atalho só para leitura: o alvo e o AppUserModelID ("" = nenhum).
func shortcutInfo(lnk string) (target, id string, err error) {
	link, pf, err := openShortcut(lnk, 0)
	if err != nil {
		return "", "", err
	}
	defer comRelease(link)
	defer comRelease(pf)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	// pfd = NULL: o Win32finddata do x/sys é 4 bytes menor que o WIN32_FIND_DATAW e
	// o GetPath escrevia por cima da pilha (no CI virou "Incorrect function").
	if hr := comCall(link, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0x4 /* SLGP_RAWPATH */); hr != 0 {
		return "", "", syscall.Errno(hr)
	}
	ps, err := comQI(link, &iidPropertyStore)
	if err != nil {
		return "", "", err
	}
	defer comRelease(ps)
	id, err = readAppID(ps)
	if err != nil {
		id = "" // sem a propriedade: trata como sem ID
	}
	return windows.UTF16ToString(buf), id, nil
}

// readAppID: IPropertyStore::GetValue(PKEY_AppUserModel_ID) ("" = nenhum).
func readAppID(ps uintptr) (string, error) {
	var cur propVariant
	if hr := comCall(ps, 5, uintptr(unsafe.Pointer(&pkeyAppUserModelI)), uintptr(unsafe.Pointer(&cur))); hr != 0 {
		return "", syscall.Errno(hr)
	}
	defer procPropVarClear.Call(uintptr(unsafe.Pointer(&cur)))
	if cur.VT != vtLPWSTR || cur.Val == 0 {
		return "", nil
	}
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(cur.Val))), nil
}

// shortcutAppID lê o AppUserModelID do atalho ("" = nenhum). Testes.
func shortcutAppID(lnk string) (string, error) {
	defer comInit()()
	_, id, err := shortcutInfo(lnk)
	return id, err
}
