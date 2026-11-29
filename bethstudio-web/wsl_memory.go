//go:build windows

package main

// wsl_memory.go — Configurações → Terminais → WSL → Memória do WSL.
//
// Lê e grava o teto de memória da VM do WSL (memory= na seção [wsl2] do
// %USERPROFILE%\.wslconfig, com uma cópia antes). "Salvar e reiniciar"
// derruba o WSL (wsl --shutdown, a única forma de o teto novo valer) e o
// Studio reabre sozinho os terminais WSL pela restauração de queda do WSL
// (restore_wsl_lost.go): init-wsl2, as mesmas pastas e as sessões.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var wslMemLineRe = regexp.MustCompile(`(?i)^\s*memory\s*=\s*(\d+)\s*(GB|MB)?\s*$`)

func wslConfigPath() string {
	if h := windowsHomeDir(); h != "" {
		return filepath.Join(h, ".wslconfig")
	}
	return ""
}

// wslConfigMemoryGB: o memory= da seção [wsl2] (0 = não configurado).
func wslConfigMemoryGB(text string) int {
	sec := ""
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			sec = strings.ToLower(t)
			continue
		}
		if sec != "[wsl2]" {
			continue
		}
		if m := wslMemLineRe.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[1])
			if strings.EqualFold(m[2], "MB") {
				return n / 1024
			}
			return n
		}
	}
	return 0
}

// setWSLConfigMemory troca (ou acrescenta na [wsl2]) o memory= e mantém o resto.
func setWSLConfigMemory(text string, gb int) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	sec, wsl2At, done := "", -1, false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			sec = strings.ToLower(t)
			if sec == "[wsl2]" {
				wsl2At = i
			}
			continue
		}
		if sec == "[wsl2]" && !done && wslMemLineRe.MatchString(t) {
			lines[i] = fmt.Sprintf("memory=%dGB", gb)
			done = true
		}
	}
	if !done {
		line := fmt.Sprintf("memory=%dGB", gb)
		if wsl2At >= 0 {
			lines = append(lines[:wsl2At+1], append([]string{line}, lines[wsl2At+1:]...)...)
		} else {
			lines = append([]string{"[wsl2]", line, ""}, lines...)
		}
	}
	return strings.Join(lines, "\r\n")
}

type wslMemoryView struct {
	ConfiguredGB int     `json:"configured_gb"`        // .wslconfig
	EffectiveGB  float64 `json:"effective_gb"`         // MemTotal da VM agora (0 = não lido)
	HostGB       float64 `json:"host_gb"`              // RAM do PC
	AvailGB      float64 `json:"avail_gb,omitempty"`   // MemAvailable do Linux
	Distro       string  `json:"distro,omitempty"`
	Path         string  `json:"path"`
}

func wslMemoryStatus() wslMemoryView {
	v := wslMemoryView{Path: wslConfigPath()}
	if b, err := os.ReadFile(v.Path); err == nil {
		v.ConfiguredGB = wslConfigMemoryGB(string(b))
	}
	var st SysStat
	readMemory(&st)
	v.HostGB = float64(st.RAMTotal) / (1 << 30)
	wslMemNow.Range(func(k, val any) bool {
		m := val.(linuxMemInfo)
		v.Distro, v.EffectiveGB, v.AvailGB = k.(string), float64(m.Total)/(1<<30), float64(m.Avail)/(1<<30)
		return false
	})
	return v
}

// serveWSLMemory: GET → wslMemoryView; POST {gb, restart} grava e, com restart,
// reinicia o WSL (os terminais WSL reabrem sozinhos).
func (s *server) serveWSLMemory(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, wslMemoryStatus())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use GET ou POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub != nil && s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		GB      int  `json:"gb"`
		Restart bool `json:"restart"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	st := wslMemoryStatus()
	max := int(st.HostGB) - 8
	if body.GB < 4 || (max > 4 && body.GB > max) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("use de 4 a %d GB (deixe pelo menos 8 GB para o Windows)", max)})
		return
	}
	if err := writeWSLConfigMemory(st.Path, body.GB); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	lifeLog(fmt.Sprintf("memória do WSL: %d GB no .wslconfig (era %d GB)", body.GB, st.ConfiguredGB))
	msg := fmt.Sprintf("Gravado: %d GB. Vale quando o WSL reiniciar.", body.GB)
	if body.Restart {
		if err := s.hub.restartWSLForMemory(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "gravado, mas não consegui reiniciar o WSL: " + err.Error()})
			return
		}
		msg = fmt.Sprintf("Gravado: %d GB. O WSL está reiniciando; os terminais WSL reabrem sozinhos nas mesmas pastas.", body.GB)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg, "status": wslMemoryStatus()})
}

func writeWSLConfigMemory(path string, gb int) error {
	if path == "" {
		return errors.New("não achei a pasta do usuário")
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(old) > 0 {
		_ = os.WriteFile(path+".bak-studio", old, 0o644)
	}
	return writeAtomic(path, []byte(setWSLConfigMemory(string(old), gb)))
}

// restartWSLForMemory: a próxima queda do WSL é planejada (reabre sem
// perguntar) e o WSL é desligado.
func (h *hub) restartWSLForMemory() error {
	if h.restore == nil {
		return errors.New("restauração indisponível")
	}
	h.restore.planWSLRestart()
	if _, err := runHiddenOutput(60*time.Second, system32("wsl.exe"), "--shutdown"); err != nil {
		h.restore.cancelWSLRestart()
		return err
	}
	return nil
}
