package main

// perf_defender_folders.go — exclusões do Defender para as PASTAS DE TRABALHO
// (repositórios e caches de build), além das duas pastas do próprio Studio
// (perf_defender.go). Compilar e testar grava milhares de arquivos, e o exame
// em tempo real de cada um pesa: em 2026-11-29 o Defender usava 2 núcleos
// enquanto um go test rodava.
//
// O Studio sugere as pastas onde os terminais trabalham e os caches de Go,
// npm, pnpm e Rust; a pessoa marca, ou escolhe outra pasta, e confirma. Um só
// UAC para todas. O Windows só mostra a lista de exclusões a um administrador,
// então o Studio guarda as que ele mesmo adicionou, para poder removê-las.
//
// Pastas largas demais (raiz de disco, Windows, Arquivos de Programas, a pasta
// do usuário, Downloads, Área de Trabalho, Documentos, a pasta temporária) são
// recusadas: excluir uma delas desliga o antivírus onde ele mais importa.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type workFolder struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Added bool   `json:"added"` // já foi adicionada pelo Studio
}

func (st *settingsStore) defenderFolders() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.s.DefenderFolders...)
}

func (st *settingsStore) setDefenderFolders(list []string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	sort.Strings(list)
	st.s.DefenderFolders = list
	return st.saveLocked()
}

func sameFolder(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func under(p, root string) bool {
	if root == "" {
		return false
	}
	p, root = strings.ToLower(filepath.Clean(p)), strings.ToLower(filepath.Clean(root))
	return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, `\`)+`\`)
}

// validWorkFolder: só pasta que existe, com caminho completo, e não larga demais.
func validWorkFolder(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" || !filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) {
		return "", errors.New("use o caminho completo de uma pasta deste PC")
	}
	p = filepath.Clean(p)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return "", errors.New(p + " não é uma pasta que existe")
	}
	if len(p) <= 3 { // C:\
		return "", errors.New("não dá para excluir um disco inteiro")
	}
	home, _ := os.UserHomeDir()
	exact := []string{home, os.Getenv("ProgramData"), os.Getenv("PUBLIC"),
		filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"), filepath.Join(home, "Documents"),
		filepath.Join(home, "AppData"), os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA"), os.TempDir()}
	for _, x := range exact {
		if x != "" && sameFolder(p, x) {
			return "", errors.New(p + " é larga demais: escolha uma pasta dentro dela")
		}
	}
	for _, x := range []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"),
		filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop")} {
		if under(p, x) {
			return "", errors.New(p + " fica numa pasta que o antivírus precisa examinar")
		}
	}
	return p, nil
}

// paneWinFolder: file:///C:/mcu/repo/mobi/ -> C:\mcu\repo\mobi (só Windows).
func paneWinFolder(cwd string) string {
	u, err := url.Parse(cwd)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := strings.TrimPrefix(u.Path, "/")
	if len(p) < 3 || p[1] != ':' {
		return ""
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// workRoot: a pasta "de projetos" de um caminho: até 3 níveis (C:\mcu\repo).
func workRoot(p string) string {
	parts := strings.Split(p, `\`)
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, `\`)
}

// workFolderSuggestions: onde os terminais trabalham + caches de build.
func workFolderSuggestions(panes []PaneLite, added []string) []workFolder {
	var out []workFolder
	seen := map[string]bool{}
	add := func(label, p string) {
		if p == "" {
			return
		}
		v, err := validWorkFolder(p)
		if err != nil {
			// já excluída por fora (ex. pela Segurança do Windows): aparece para poder remover
			for _, a := range added {
				if sameFolder(a, p) {
					v, err = filepath.Clean(p), nil
				}
			}
		}
		if err != nil || seen[strings.ToLower(v)] {
			return
		}
		seen[strings.ToLower(v)] = true
		w := workFolder{Label: label, Path: v}
		for _, a := range added {
			if sameFolder(a, v) {
				w.Added = true
			}
		}
		out = append(out, w)
	}
	for _, d := range defenderPaths() {
		add(d.Label, d.Path)
	}
	roots := map[string]bool{}
	for _, pn := range panes {
		if f := paneWinFolder(pn.CWD); f != "" {
			roots[workRoot(f)] = true
		}
	}
	keys := make([]string, 0, len(roots))
	for k := range roots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add("Projetos dos terminais", k)
	}
	home, _ := os.UserHomeDir()
	local := os.Getenv("LOCALAPPDATA")
	if gc := os.Getenv("GOCACHE"); gc != "" {
		add("Cache de build do Go", gc)
	} else if local != "" {
		add("Cache de build do Go", filepath.Join(local, "go-build"))
	}
	if home != "" {
		add("Módulos do Go", filepath.Join(home, "go", "pkg", "mod"))
		add("Rust (cargo)", filepath.Join(home, ".cargo"))
	}
	if local != "" {
		add("Cache do npm", filepath.Join(local, "npm-cache"))
		add("Pacotes do pnpm", filepath.Join(local, "pnpm", "store"))
	}
	for _, a := range added {
		add("Outra pasta excluída", a)
	}
	return out
}

// POST /api/perf/defender/folders {paths, remove, confirm}
func (s *server) servePerfDefenderFolders(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if msg := s.perfBlocked(remoteKey); msg != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": msg})
		return
	}
	var body struct {
		Paths   []string `json:"paths"`
		Remove  bool     `json:"remove"`
		Confirm bool     `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || !body.Confirm {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Confirme para continuar. Nada foi alterado."})
		return
	}
	if len(body.Paths) == 0 || len(body.Paths) > 50 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Escolha de 1 a 50 pastas."})
		return
	}
	var paths []string
	for _, p := range body.Paths {
		if body.Remove {
			// remover: qualquer pasta com caminho completo (tirar uma exclusão só aumenta a proteção)
			if !filepath.IsAbs(p) || strings.ContainsAny(p, "\r\n'") {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "caminho inválido. Nada foi alterado."})
				return
			}
			paths = append(paths, filepath.Clean(p))
			continue
		}
		v, err := validWorkFolder(p)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error() + ". Nada foi alterado."})
			return
		}
		paths = append(paths, v)
	}
	st := defenderStatus()
	if !st.Supported || !st.Defender {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "O botão automático só funciona com o Windows Defender. Nada foi alterado."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	code, err := perfElevate(ctx, defenderScript(paths, body.Remove))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Não consegui pedir a permissão de administrador."})
		return
	}
	msg, status := defenderOutcome(code, body.Remove)
	if status != http.StatusOK {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	list := settings.defenderFolders()
	if body.Remove {
		var keep []string
		for _, a := range list {
			gone := false
			for _, p := range paths {
				if sameFolder(a, p) {
					gone = true
				}
			}
			if !gone {
				keep = append(keep, a)
			}
		}
		list = keep
		msg = "Exclusões removidas. O Defender volta a examinar essas pastas."
	} else {
		for _, p := range paths {
			dup := false
			for _, a := range list {
				if sameFolder(a, p) {
					dup = true
				}
			}
			if !dup {
				list = append(list, p)
			}
		}
		msg = "Pronto: o Defender não examina mais essas pastas em tempo real."
	}
	_ = settings.setDefenderFolders(list)
	excludedNow(true)
	lifeLog("defender: " + map[bool]string{true: "removidas", false: "adicionadas"}[body.Remove] + " exclusões de pasta: " + strings.Join(paths, "; "))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// parseDefenderLog: linhas "A|pasta" / "R|pasta" em ordem -> pastas excluídas.
func parseDefenderLog(out string) []string {
	state := map[string]string{} // minúsculas -> como veio
	order := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if len(l) < 3 || l[1] != '|' {
			continue
		}
		p := strings.TrimSpace(l[2:])
		k := strings.ToLower(filepath.Clean(p))
		switch l[0] {
		case 'A':
			if _, ok := state[k]; !ok {
				order = append(order, k)
			}
			state[k] = p
		case 'R':
			delete(state, k)
		}
	}
	var res []string
	for _, k := range order {
		if p, ok := state[k]; ok {
			res = append(res, p)
		}
	}
	return res
}

var defenderLogCache struct {
	sync.Mutex
	at   time.Time
	list []string
	ok   bool
}

// excludedNow: o que o log do Defender mostra (cache de 15 s) somado ao que o
// Studio adicionou.
func excludedNow(fresh bool) []string {
	defenderLogCache.Lock()
	if fresh || time.Since(defenderLogCache.at) > 15*time.Second {
		defenderLogCache.list, defenderLogCache.ok = perfDefenderLog()
		defenderLogCache.at = time.Now()
	}
	list := append([]string(nil), defenderLogCache.list...)
	ok := defenderLogCache.ok
	defenderLogCache.Unlock()
	if !ok {
		list = nil
	}
	for _, a := range settings.defenderFolders() {
		dup := false
		for _, x := range list {
			if sameFolder(a, x) {
				dup = true
			}
		}
		if !dup && ok {
			continue // o log é a fonte: se ele não mostra, alguém tirou por fora
		}
		if !dup {
			list = append(list, a)
		}
	}
	return list
}

var perfDefenderLog = defenderLogExclusions
