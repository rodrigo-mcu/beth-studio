package main

// settings_window.go — Configurações em janela própria do Windows (opcional: quem abre é o
// botão da caixa de Configurações; a caixa dentro do Studio continua sendo o padrão).
//
// O mecanismo é o do terminal destacado (--term): um processo `bethstudio-web.exe --settings`
// só com a janela, que navega no servidor do Studio que o abriu. Diferença: ele usa o MESMO
// perfil do WebView2 do Studio. Assim o Chromium do Studio atende as duas janelas (mais dois
// processos, não uma árvore nova de WebView2) e o localStorage é um só: a preferência trocada
// numa janela chega à outra (frontend/src/lib/settingsWindow.ts).
//
//	GET  /api/settings/window -> {open, section}
//	POST /api/settings/window {"action":"open","section":"aparencia"}   abre, ou traz a que existe
//	POST /api/settings/window {"action":"studio","what":"parados"}      a janela pede algo ao Studio
//	POST /api/settings/window {"action":"stats"}                        abre, ou traz, as Estatísticas do Router
//
// As Estatísticas do Router (Ferramentas) usam o mesmo mecanismo numa segunda janela: outro título,
// outra página (mode=routerstats), outra posição lembrada.
//
// Avisos para as páginas (ui_open): "config:<seção>" abre a caixa no Studio; "config-janela:<seção>"
// troca a seção da janela; "config-janela-fechou"; "config-janela-falhou:<seção>";
// "config-abrir:<seção>" abre as Configurações onde a pessoa as usa (caixa ou janela);
// "estatisticas-janela-falhou".

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

const (
	settingsWindowTitle = "Configurações"
	settingsWinW        = 1180
	settingsWinH        = 820
	settingsWinMinW     = 720
	settingsWinMinH     = 480
	statsWindowTitle    = "Estatísticas do Router"
	// statsSection: no lugar da seção, pede a janela das Estatísticas
	statsSection = "@estatisticas"
)

var settingsSectionRe = regexp.MustCompile(`^[a-z][a-z-]{0,30}$`)

// settingsWin: a janela de Configurações vista pelo Studio. No máximo uma.
type settingsWin struct {
	mu      sync.Mutex
	proc    termProc
	section string
}

// studioTerminalRe: "vá até este terminal".
var studioTerminalRe = regexp.MustCompile(`^terminal:\d{1,9}$`)

// startSettingsWindow abre o processo da janela; onExit(falhou) roda quando ele termina.
// Trocado nos testes.
var startSettingsWindow = launchSettingsWindow

func (w *settingsWin) state() (open bool, section string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.proc != nil, w.section
}

// open abre a janela na seção, ou traz a que já existe e troca a seção dela.
func (w *settingsWin) open(s *server, section string) error {
	w.mu.Lock()
	w.section = section
	if p := w.proc; p != nil {
		w.mu.Unlock()
		p.Focus()
		if section != statsSection {
			s.hub.broadcast(map[string]any{"ev": "ui_open", "what": "config-janela:" + section})
		}
		return nil
	}
	defer w.mu.Unlock()
	p, err := startSettingsWindow(s, section, func(failed bool) { w.exited(s, failed) })
	if err != nil {
		return err
	}
	w.proc = p
	return nil
}

func (w *settingsWin) exited(s *server, failed bool) {
	w.mu.Lock()
	w.proc = nil
	section := w.section
	w.mu.Unlock()
	if section == statsSection {
		if failed {
			s.hub.broadcast(map[string]any{"ev": "ui_open", "what": "estatisticas-janela-falhou"})
		}
		return
	}
	what := "config-janela-fechou"
	if failed {
		what = "config-janela-falhou:" + section
	}
	s.hub.broadcast(map[string]any{"ev": "ui_open", "what": what})
}

// close: o Studio está saindo.
func (w *settingsWin) close() {
	w.mu.Lock()
	p := w.proc
	w.mu.Unlock()
	if p != nil {
		p.Kill()
	}
}

func (s *server) serveSettingsWindow(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a janela separada existe só no computador"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		open, section := s.hub.settingsWin.state()
		writeJSON(w, http.StatusOK, map[string]any{"open": open, "section": section})
		return
	case http.MethodPost:
	default:
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action  string `json:"action"`
		Section string `json:"section"`
		What    string `json:"what"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	switch req.Action {
	case "open":
		if !settingsSectionRe.MatchString(req.Section) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "seção inválida"})
			return
		}
		if err := s.hub.settingsWin.open(s, req.Section); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	case "stats":
		if err := s.hub.statsWin.open(s, statsSection); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	case "studio":
		what := req.What
		if what == "config" || what == "config-abrir" {
			if !settingsSectionRe.MatchString(req.Section) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "seção inválida"})
				return
			}
			what += ":" + req.Section
		} else if what != "parados" && what != "pausa" && !studioTerminalRe.MatchString(what) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido desconhecido"})
			return
		}
		frontStudioWindow()
		s.hub.broadcast(map[string]any{"ev": "ui_open", "what": what})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ação desconhecida"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- tamanho e posição lembrados ---------------------------------------------

// winPlace: retângulo da janela restaurada (pixels) e se estava maximizada.
type winPlace struct {
	X   int  `json:"x"`
	Y   int  `json:"y"`
	W   int  `json:"w"`
	H   int  `json:"h"`
	Max bool `json:"max"`
}

func settingsPlaceFile() string { return filepath.Join(dataDir(), "settings-window.json") }
func statsPlaceFile() string    { return filepath.Join(dataDir(), "router-stats-window.json") }

func loadWinPlace(path string) (winPlace, bool) {
	var p winPlace
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &p) != nil || p.W <= 0 || p.H <= 0 {
		return winPlace{}, false
	}
	return p, true
}

func saveWinPlace(path string, p winPlace) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return writeDurablePerm(path, append(b, '\n'), 0o644)
}

// fitWinPlace põe a janela ao alcance: work é a área útil (x, y, largura, altura) do monitor mais
// perto do lugar salvo. Se um pedaço bom da barra do título ainda aparece nele, a posição fica como
// estava (janela entre dois monitores); senão, inclusive com o monitor desligado, ela volta inteira.
func fitWinPlace(p winPlace, work [4]int, minW, minH int) winPlace {
	const gripW, gripH = 160, 40
	wx, wy, ww, wh := work[0], work[1], work[2], work[3]
	p.W, p.H = max(p.W, minW), max(p.H, minH)
	seen := min(p.X+p.W, wx+ww) - max(p.X, wx)
	if seen >= gripW && p.Y >= wy && p.Y+gripH <= wy+wh {
		return p
	}
	p.W, p.H = min(p.W, ww), min(p.H, wh)
	p.X = min(max(p.X, wx), wx+ww-p.W)
	p.Y = min(max(p.Y, wy), wy+wh-p.H)
	return p
}
