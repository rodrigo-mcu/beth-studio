package main

// studio_linux.go — o Studio no Linux, em modo servidor: sem janela, sem
// bandeja e sem diálogos nativos. O host e o Studio rodam como serviço do
// usuário (systemd --user) e a página abre no navegador de outro PC, por um
// túnel SSH até a porta 127.0.0.1 (docs/LINUX.md). O que no Windows e no Mac
// abre algo na tela do PC responde que não há tela aqui.
//
// O cofre (secrets_store.go) no Linux é JSON num arquivo 0600, como no Mac.

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// errNoScreen: o que as ações de janela respondem no Linux.
var errNoScreen = errors.New("o Beth Studio no Linux roda sem janela (modo servidor): abra a página pelo navegador")

func fileMtime(st os.FileInfo) string { return strconv.FormatInt(st.ModTime().UnixNano(), 10) }

func serialListPorts() ([]SerialPortInfo, error) { return nil, nil }

var webviewDataName = "WebView2"

func allowForeground() {}

func sshHelperMain(string) int { return 0 }

func serialHelperMain(string) int { return 0 }

func attachParentConsole() {}

func consoleTitlesHelperMain(string) int { return 0 }

func listWSLDistros() []string { return nil }

func readDefaultWSLDistro() string { return "" }

var stdioOK = true

// Sem tela: o processo filho não tem janela para esconder.
func hideChildWindow(attr **syscall.SysProcAttr) {}

const secretsStrictKeys = false

func secretsEnvSource(string) string { return "ambiente" }

func secretsBlobOK(b []byte) bool {
	_, err := secretsDecode(b)
	return err == nil
}

func secretsEncode(keys map[string]string) ([]byte, error) { return json.Marshal(keys) }

func secretsDecode(b []byte) (map[string]string, error) {
	var keys map[string]string
	if json.Unmarshal(b, &keys) != nil || keys == nil {
		return nil, errors.New("conteúdo inesperado") // sem citar o conteúdo
	}
	return keys, nil
}

// messageBox: sem tela, o aviso vai para o log (journalctl --user -u bethstudio).
func messageBox(title, text string) { log.Printf("%s: %s", title, text) }

// openWindow: não há janela no Linux. main.go liga o modo servidor antes de
// chegar aqui; isto só responde se alguém chamar mesmo assim.
func openWindow(pageURL string, devtools bool, width, height int) error { return errNoScreen }

func nativeSaveDialog(defaultName, ext string) (string, bool, error) {
	return "", false, errNoScreen
}

func nativeOpenDialog(initialDir string) (string, bool, error) {
	return "", false, errNoScreen
}

// openWithSystem e openInSystemBrowser abririam algo na tela do servidor,
// onde ninguém olha: no modo servidor não fazem nada.
func openWithSystem(path string) error { return errNoScreen }

func openInSystemBrowser(raw string) {}

func revealDownloaded(path string) *exec.Cmd { return exec.Command("true") }

func revealInExplorer(path string, exists bool) error { return errNoScreen }

func launchSFTPWindow(hostID string) error { return errNoScreen }

func serveLocalFileCreate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "criar arquivo não está ligado neste build"})
}

func serveLocalFileOpenDialog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "abra o arquivo pela pasta da guia"})
}

func serveLocalFileReveal(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": errNoScreen.Error()})
}

func serveLocalFileSaveAs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "salvar como não está ligado neste build"})
}

func serveLocalFileWrite(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "salvar não está ligado neste build"})
}

// servePickFolder: sem a janela de pastas; a página pede o caminho digitado.
func servePickFolder(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "no Linux sem tela, digite o caminho da pasta"})
}

func waitStudioGone(pid int) {
	deadline := time.Now().Add(30 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
}

func platformDownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Downloads"), nil
}

func cleanAgentName(s string) string { return strings.TrimSpace(s) }

func normKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func claudeSessionDirs(side, cwd string) []string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return nil
	}
	return []string{filepath.Join(home, ".claude", "sessions")}
}

func claudeSessionName(dirs []string, sid string, pid int) string { return "" }

func ponteSessionLookup(r ponteNameReq) ponteNameInfo { return ponteNameInfo{} }

// ponteClaudeProcAlive: no Linux o Claude é um processo daqui; o /proc responde.
func ponteClaudeProcAlive(side, cwd string, pid int) (alive, known bool) {
	if pid <= 0 {
		return false, false
	}
	if _, err := os.Stat("/proc/1"); err != nil {
		return false, false
	}
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil, true
}

func windowsParentPID(pid int) int { return 0 }

func windowsHomeDir() string { return "" }

func ponteDataDir() string { return dataDir() }

func listFontFamilies() []FontFamily {
	out, err := exec.Command("fc-list", ":family").Output()
	if err != nil {
		return []FontFamily{{Family: "DejaVu Sans Mono"}, {Family: "monospace"}}
	}
	seen := map[string]bool{}
	var fams []FontFamily
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(strings.Split(line, ",")[0])
		if i := strings.LastIndex(name, ":"); i >= 0 {
			name = strings.TrimSpace(name[i+1:])
		}
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		fams = append(fams, FontFamily{Family: name})
	}
	return fams
}
