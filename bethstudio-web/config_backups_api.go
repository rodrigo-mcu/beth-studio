package main

// config_backups_api.go — Configurações → Cópias das configurações: lista, restauração e a
// pasta em outro disco. Só no Studio do PC: remote_gate.go recusa pelo Studio remoto, e o
// celular só enxerga as rotas da lista de phone_gate.go (recebe 404).
//
//	GET  /api/config-backups          -> lista, avisos e estado
//	POST /api/config-backups/restore  {id, confirm, sensitive_ok}
//	POST /api/config-backups/mirror   {path}   ("" desliga)
//	POST /api/config-backups/dismiss  {}       (fecha os avisos)
//
// O id é o nome de uma versão que está na lista; nunca um caminho.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const configBackupsRoute = "/api/config-backups"

type backupFileView struct {
	File      string `json:"file"`
	Label     string `json:"label"`
	Sensitive bool   `json:"sensitive,omitempty"`
	Note      string `json:"note,omitempty"` // o que acontece ao restaurar
}

type backupVersionView struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	At      string `json:"at"`
	Size    int64  `json:"size"`
	Summary string `json:"summary"`
	Place   string `json:"place"` // local | mirror
}

type mirrorView struct {
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
	At    string `json:"at,omitempty"` // última cópia que deu certo
}

type configBackupsView struct {
	Dir      string              `json:"dir"`
	Bytes    int64               `json:"bytes"`
	Error    string              `json:"error,omitempty"`
	Mirror   mirrorView          `json:"mirror"`
	Notices  []configNotice      `json:"notices"`
	Files    []backupFileView    `json:"files"`
	Versions []backupVersionView `json:"versions"`
}

// restoreNote: o que a pessoa precisa saber antes de confirmar.
func restoreNote(file string) string {
	switch file {
	case webSettingsFile:
		return "As abas e os terminais abertos ficam como estão. Aparência e voz mudam na hora; para o resto valer, reinicie o Studio."
	case secretsFile:
		return "Troca todas as senhas e chaves guardadas pelas desta cópia, inclusive a senha do celular e o código do autenticador. Reinicie o Studio depois."
	case "pane-specs.json":
		return "Não fecha nada: a faixa no alto oferece recriar os terminais desta lista que não estão abertos."
	case phoneDevicesFile:
		return "Aparelhos revogados depois desta cópia voltam a entrar. Confira a lista em Configurações → Celular."
	case dbConnectionsFile, dbQueriesFile:
		return "Se a janela Banco de dados está aberta, feche-a antes e abra de novo depois."
	case "shells.json", "pane-commands.json":
		return "Vale depois que o host reiniciar (os terminais abertos não são afetados)."
	}
	return ""
}

// webSections: nome de cada grupo de web-settings.json (sem valores).
var webSections = map[string]string{
	"default": "aparência dos terminais", "font_favorites": "fontes favoritas", "theme_favorites": "temas favoritos",
	"ui_theme": "tema da interface", "sidebar": "barra lateral", "voice": "voz e IA", "wsl_init": "início do WSL",
	"ponte": "ponte de agentes", "temp_clean": "arquivos temporários", "agent_resume": "retomar sessões",
	"agent_procs": "processos dos agentes", "cpu_hogs": "consumo de CPU", "defender_folders": "antivírus",
	"launchers": "atalhos de agentes", "shortcuts": "atalhos", "search_shortcut": "atalhos",
	"paste_image_preview": "colar imagem", "backup_dir": "pasta de cópias",
}

var summaryCache sync.Map // nome da versão -> resumo (o conteúdo de uma versão não muda)

// backupSummary: o que a versão contém, sem nenhum valor.
func backupSummary(v backupVersion) string {
	if v.File == secretsFile {
		return "cofre (o conteúdo não é mostrado)"
	}
	if v.File != webSettingsFile {
		k := backupKindOf(v.File)
		return fmt.Sprintf("%d %s", v.Score, k.Unit)
	}
	if s, ok := summaryCache.Load(v.Name); ok {
		return s.(string)
	}
	b, err := readBackup(v)
	if err != nil {
		return "cópia estragada"
	}
	seen := map[string]bool{}
	var names []string
	for key := range webSettingsCore(b) {
		n := webSections[key]
		if n == "" {
			n = "outras opções"
		}
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Strings(names)
	s := strings.Join(names, ", ")
	summaryCache.Store(v.Name, s)
	return s
}

func (m *backupManager) mirrorRoot() string {
	m.mirrorMu.Lock()
	defer m.mirrorMu.Unlock()
	return m.mirrorDir
}

// allBackups: as versões da pasta de dados e, quando existe, as da pasta extra.
func (m *backupManager) allBackups(dataDir string) (local, mirror []backupVersion, err error) {
	local, err = listBackups(backupsDir(dataDir))
	if root := m.mirrorRoot(); root != "" {
		mirror, _ = listBackups(filepath.Join(root, mirrorSubdir))
	}
	return local, mirror, err
}

func (m *backupManager) view(dataDir string) configBackupsView {
	v := configBackupsView{Dir: backupsDir(dataDir), Notices: readConfigNotices(dataDir), Versions: []backupVersionView{}}
	if v.Notices == nil {
		v.Notices = []configNotice{}
	}
	for _, k := range backupKinds {
		v.Files = append(v.Files, backupFileView{File: k.File, Label: k.Label, Sensitive: k.Sensitive, Note: restoreNote(k.File)})
	}
	local, mirror, err := m.allBackups(dataDir)
	seen := map[string]bool{}
	add := func(list []backupVersion, place string) {
		for _, b := range list {
			if seen[b.Name] {
				continue
			}
			seen[b.Name] = true
			v.Versions = append(v.Versions, backupVersionView{ID: b.Name, File: b.File, At: b.At.Format(time.RFC3339), Size: b.Size, Summary: backupSummary(b), Place: place})
		}
	}
	add(local, "local")
	add(mirror, "mirror")
	sort.SliceStable(v.Versions, func(i, j int) bool { return v.Versions[i].ID[len(v.Versions[i].File):] > v.Versions[j].ID[len(v.Versions[j].File):] })
	for _, b := range local {
		v.Bytes += b.Size
	}
	m.mu.Lock()
	v.Error = m.err
	m.mu.Unlock()
	if err != nil {
		v.Error = "não consegui ler a pasta de cópias: " + fileErrText(err)
	}
	m.mirrorMu.Lock()
	v.Mirror = mirrorView{Path: m.mirrorDir, Error: m.mirrorErr}
	if !m.mirrorAt.IsZero() {
		v.Mirror.At = m.mirrorAt.Format(time.RFC3339)
	}
	m.mirrorMu.Unlock()
	return v
}

// find: só um nome que está na lista.
func (m *backupManager) find(dataDir, id string) (backupVersion, error) {
	if _, ok := parseBackupName(id); ok {
		local, mirror, _ := m.allBackups(dataDir)
		for _, v := range append(local, mirror...) {
			if v.Name == id {
				return v, nil
			}
		}
	}
	return backupVersion{}, errors.New("cópia não encontrada")
}

// keepBeforeRestore guarda a versão atual antes de uma restauração. A que não tem como virar
// cópia (ilegível ou vazia) fica ao lado, como .corrupt-<data>.
func keepBeforeRestore(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("não consegui ler o arquivo atual; nada foi alterado: %s", fileErrText(err))
	}
	name := filepath.Base(path)
	if k := backupKindOf(name); k != nil && k.score(b) > 0 && validConfig(name, b) {
		err = configBackups.keep(path, b, true)
	} else {
		err = writeDurablePerm(corruptName(path), b, filePerm(path))
	}
	if err != nil {
		return fmt.Errorf("não consegui guardar a versão atual; nada foi alterado: %s", fileErrText(err))
	}
	return nil
}

// restoreFrom troca as configurações pelas de uma cópia. As abas, a aparência e os nomes
// dos terminais abertos continuam os de agora.
func (st *settingsStore) restoreFrom(b []byte) (SettingsSnapshot, error) {
	var s webSettings
	if err := json.Unmarshal(stripBOM(b), &s); err != nil {
		return SettingsSnapshot{}, errors.New("a cópia está estragada; nada foi alterado")
	}
	return st.mutate(func() error {
		if err := keepBeforeRestore(filepath.Join(st.dir, webSettingsFile)); err != nil {
			return err
		}
		cur := st.s
		s.Version = 2
		if cur.Layout != nil {
			s.Layout = cur.Layout
		}
		if len(cur.Panes) > 0 {
			s.Panes = cur.Panes
		}
		if s.Panes == nil {
			s.Panes = map[string]*PaneAppearance{}
		}
		if len(cur.PaneNames) > 0 {
			s.PaneNames = cur.PaneNames
		}
		s.Spawned = cur.Spawned
		if cur.BackupDir != "" {
			s.BackupDir = cur.BackupDir
		}
		st.s = s
		if err := st.saveLocked(); err != nil {
			st.s = cur
			return err
		}
		return nil
	})
}

func (st *settingsStore) setBackupDir(p string) error {
	_, err := st.mutate(func() error {
		old := st.s.BackupDir
		st.s.BackupDir = p
		if err := st.saveLocked(); err != nil {
			st.s.BackupDir = old
			configBackups.setMirror(old)
			return err
		}
		return nil
	})
	return err
}

// restoreDevices troca a lista de celulares pela da cópia e derruba quem não está nela.
func (a *phoneAuth) restoreDevices(path string, b []byte) error {
	a.saveMu.Lock()
	if err := replaceConfig(path, b); err != nil {
		a.saveMu.Unlock()
		return err
	}
	a.mu.Lock()
	a.devices, a.pairs, a.devicesLoaded = nil, nil, false
	if a.dir == "" {
		a.dir = filepath.Dir(path)
	}
	a.mu.Unlock()
	a.loadDevices()
	a.saveMu.Unlock()
	a.drop()
	return nil
}

func replaceConfig(path string, b []byte) error {
	if err := keepBeforeRestore(path); err != nil {
		return err
	}
	return writeDurableWithBackup(path, b)
}

// offerSpecs: a faixa da restauração passa a oferecer os terminais da lista que não estão
// abertos (a mesma pergunta de restore_saved.go). Devolve quantos faltam.
func (c *restoreCoordinator) offerSpecs(file specsFile, list []byte) (int, error) {
	missing := missingSpecs(file.Specs, c.d.buildSpecs(list))
	if len(missing) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	if c.running || c.d.askSaved == nil {
		c.mu.Unlock()
		return 0, errors.New("há uma restauração de terminais em andamento; tente de novo quando ela terminar")
	}
	c.saved.host, c.saved.specs = file.HostID, missing
	c.mu.Unlock()
	c.d.askSaved(len(missing), file.HostID)
	return len(missing), nil
}

// restoreConfigBackup aplica uma versão. Devolve a mensagem e se é preciso reiniciar o Studio.
func (s *server) restoreConfigBackup(dataDir string, v backupVersion) (msg string, restart bool, err error) {
	b, err := readBackup(v)
	if err != nil {
		return "", false, errors.New("esta cópia está estragada; nada foi alterado")
	}
	path := filepath.Join(dataDir, v.File)
	msg = "Cópia restaurada."
	switch v.File {
	case webSettingsFile:
		_, err = settings.restoreFrom(b)
		restart = true
	case secretsFile:
		if err = secrets.restore(b); err == nil {
			phone.load()
			remote.load()
		}
		restart = true
	case "pane-specs.json":
		var f specsFile
		if json.Unmarshal(stripBOM(b), &f) != nil {
			return "", false, errors.New("esta cópia está estragada; nada foi alterado")
		}
		var list []byte
		if s.hub != nil {
			s.hub.mu.Lock()
			list = s.hub.lastList
			s.hub.mu.Unlock()
		}
		if s.hub == nil || s.hub.restore == nil || list == nil {
			return "", false, errors.New("o host não está pronto; tente de novo quando os terminais aparecerem")
		}
		n, oerr := s.hub.restore.offerSpecs(f, list)
		if err = oerr; n == 0 {
			msg = "Todos os terminais desta lista já estão abertos."
		} else {
			msg = fmt.Sprintf("A faixa no alto oferece recriar %d terminais desta lista.", n)
		}
	case sshHostsFile:
		sshStoreMu.Lock()
		err = replaceConfig(path, b)
		sshStoreMu.Unlock()
	case dbConnectionsFile:
		dbConns.mu.Lock()
		old := dbConns.conns
		if err = replaceConfig(path, b); err == nil {
			dbConns.loaded = false
		}
		dbConns.mu.Unlock()
		if err == nil && dbConns.onChange != nil {
			for _, c := range old {
				dbConns.onChange(c.ID)
			}
		}
	case dbQueriesFile:
		dbQueries.mu.Lock()
		if err = replaceConfig(path, b); err == nil {
			dbQueries.ok = false
		}
		dbQueries.mu.Unlock()
	case phoneDevicesFile:
		err = phone.restoreDevices(path, b)
	case guiFavFile:
		_, err = settings.mutate(func() error { return replaceConfig(path, b) })
	default: // shells.json, pane-commands.json: quem lê é o host
		err = replaceConfig(path, b)
	}
	if err != nil {
		return "", false, err
	}
	if restart {
		msg += " Reinicie o Studio para tudo valer (os terminais continuam abertos)."
	}
	when := v.At.Local().Format("2006-01-02 15:04:05")
	lifeLog(fmt.Sprintf("cópia de %s (de %s) restaurada pelo usuário", v.File, when))
	eventsLog.note("studio", "COPIAS usuario=restaurar arquivo=%s de=%s", v.File, when)
	return msg, restart, nil
}

func (s *server) serveConfigBackups(w http.ResponseWriter, r *http.Request, remoteKey string) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if remoteKey != "" {
		fail(http.StatusForbidden, "As cópias das configurações são só do Studio deste computador.")
		return
	}
	dir := dataDir()
	if r.URL.Path == configBackupsRoute {
		if r.Method != http.MethodGet {
			fail(http.StatusMethodNotAllowed, "use GET")
			return
		}
		writeJSON(w, http.StatusOK, configBackups.view(dir))
		return
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, "use POST")
		return
	}
	// só JSON: um formulário de outro site não consegue mandar este tipo
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(http.StatusUnsupportedMediaType, "use application/json")
		return
	}
	if s.hub != nil && s.hub.readOnly {
		fail(http.StatusForbidden, "modo somente leitura")
		return
	}
	var req struct {
		ID          string `json:"id"`
		Confirm     bool   `json:"confirm"`
		SensitiveOK bool   `json:"sensitive_ok"`
		Path        string `json:"path"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
		fail(http.StatusBadRequest, "JSON inválido")
		return
	}
	switch r.URL.Path {
	case configBackupsRoute + "/restore":
		v, err := configBackups.find(dir, req.ID)
		if err != nil {
			fail(http.StatusNotFound, err.Error())
			return
		}
		if !req.Confirm {
			fail(http.StatusBadRequest, "Confirme para continuar. Nada foi alterado.")
			return
		}
		if backupKindOf(v.File).Sensitive && !req.SensitiveOK {
			fail(http.StatusBadRequest, "Esta cópia guarda senhas ou acessos: precisa da segunda confirmação. Nada foi alterado.")
			return
		}
		msg, restart, err := s.restoreConfigBackup(dir, v)
		if err != nil {
			log.Printf("cópias: restaurar %s: %v", v.File, err)
			fail(http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": msg, "restart": restart, "view": configBackups.view(dir)})
	case configBackupsRoute + "/mirror":
		p, err := checkMirrorDir(req.Path, dir)
		if err != nil {
			fail(http.StatusBadRequest, err.Error())
			return
		}
		if err := settings.setBackupDir(p); err != nil {
			fail(http.StatusInternalServerError, err.Error())
			return
		}
		configBackups.mirrorLatest(dir)
		writeJSON(w, http.StatusOK, configBackups.view(dir))
	case configBackupsRoute + "/dismiss":
		if err := clearConfigNotices(dir); err != nil {
			fail(http.StatusInternalServerError, "não consegui fechar o aviso")
			return
		}
		writeJSON(w, http.StatusOK, configBackups.view(dir))
	default:
		http.NotFound(w, r)
	}
}
