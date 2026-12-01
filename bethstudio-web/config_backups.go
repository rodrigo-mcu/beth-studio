package main

// config_backups.go — histórico de cópias das configurações (pasta <dados>\backups).
//
// Cada gravação durável de um arquivo da lista abaixo, com conteúdo diferente e não vazio,
// vira uma versão: as 10 últimas por arquivo e a última de cada dia por 30 dias. Arquivo
// vazio, padrão ou ilegível nunca vira versão, então não expulsa uma boa; e a versão mais
// nova e a mais completa de cada arquivo nunca são apagadas. O que muda o tempo todo (abas,
// painéis, lista de terminais) gera no máximo uma versão a cada 10 minutos.
//
// O nome da versão é só deste código: <arquivo>.<data UTC>-<sha256>-<tamanho lógico>.bkp. A
// rotação e a restauração só mexem em arquivos comuns com esse nome, direto na pasta.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	backupDirName  = "backups"
	mirrorSubdir   = "bethstudio-backups"
	backupKeepLast = 10
	backupKeepDays = 30
	backupMinGap   = 10 * time.Minute
	backupMaxOne   = 16 << 20
	backupMaxTotal = 64 << 20
	backupStamp    = "20060102-150405.000"
	backupSweep    = 30 * time.Minute
)

// backupKind: um arquivo com cópias.
type backupKind struct {
	File  string
	Label string
	// Key: a parte que conta (lista ou mapa). "" = o arquivo inteiro é a lista.
	Key string
	// Unit: o que se conta, no plural ("12 hosts").
	Unit string
	// Volatile: muda o tempo todo; sempre no máximo uma versão a cada backupMinGap.
	Volatile bool
	// LastOnly: sem a versão diária (só as últimas).
	LastOnly bool
	// Sensitive: só restaura com uma confirmação separada.
	Sensitive bool
}

var backupKinds = []backupKind{
	{File: webSettingsFile, Label: "Configurações do Studio (voz, IA, aparência, atalhos)", Unit: "grupos de opções"},
	{File: secretsFile, Label: "Senhas e chaves (cofre cifrado)", Sensitive: true},
	{File: "pane-specs.json", Label: "Lista de terminais", Key: "specs", Unit: "terminais", Volatile: true, LastOnly: true},
	{File: sshHostsFile, Label: "Hosts SSH", Key: "hosts", Unit: "hosts"},
	{File: dbConnectionsFile, Label: "Conexões do Banco de dados", Key: "connections", Unit: "conexões"},
	{File: dbQueriesFile, Label: "Consultas salvas do Banco de dados", Key: "saved", Unit: "consultas"},
	{File: "shells.json", Label: "Shells próprios", Unit: "shells"},
	{File: "pane-commands.json", Label: "Comandos dos terminais", Key: "panes", Unit: "terminais", Volatile: true},
	{File: phoneDevicesFile, Label: "Celulares pareados", Key: "devices", Unit: "aparelhos", Sensitive: true},
	{File: guiFavFile, Label: "Temas favoritos", Unit: "temas"},
}

func backupKindOf(file string) *backupKind {
	for i := range backupKinds {
		if backupKinds[i].File == file {
			return &backupKinds[i]
		}
	}
	return nil
}

// webVolatile: chaves de web-settings.json que mudam sem a pessoa mexer em configuração.
var webVolatile = []string{"version", "layout", "panes", "spawned", "ui_css", "pane_names"}

// sidebarVolatile: idem, dentro de "sidebar" (arrastar e recolher a barra).
var sidebarVolatile = []string{"collapsed", "width", "view", "files_width"}

func emptyJSON(raw json.RawMessage) bool {
	switch string(bytes.TrimSpace(raw)) {
	case "", "null", "{}", "[]", `""`, "0", "false":
		return true
	}
	return false
}

// webSettingsCore: as configurações de verdade, sem abas, painéis e vazios.
func webSettingsCore(b []byte) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(stripBOM(b), &m) != nil {
		return nil
	}
	for _, k := range webVolatile {
		delete(m, k)
	}
	if raw, ok := m["sidebar"]; ok {
		var s map[string]json.RawMessage
		if json.Unmarshal(raw, &s) == nil {
			for _, k := range sidebarVolatile {
				delete(s, k)
			}
			m["sidebar"], _ = json.Marshal(s)
		}
	}
	for k, v := range m {
		if emptyJSON(v) {
			delete(m, k)
		}
	}
	return m
}

// part: a parte que conta do arquivo (Key).
func (k *backupKind) part(b []byte) json.RawMessage {
	b = stripBOM(b)
	if k.Key == "" {
		return b
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m[k.Key]
}

// score: quanto o arquivo guarda; 0 = vazio, padrão ou ilegível. O cofre não é decifrado:
// conta o tamanho do blob.
func (k *backupKind) score(b []byte) int {
	n := 0
	switch {
	case k.File == secretsFile:
		if secretsBlobOK(b) {
			n = 1 + len(b)/64
		}
	case k.File == webSettingsFile:
		n = len(webSettingsCore(b))
	default:
		raw := k.part(b)
		var list []json.RawMessage
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			n = len(list)
		} else if json.Unmarshal(raw, &obj) == nil {
			n = len(obj)
		}
	}
	if n > 9999 {
		n = 9999
	}
	return n
}

// core: o que, se mudar, sempre gera uma versão. O resto respeita backupMinGap.
func (k *backupKind) core(b []byte) []byte {
	switch {
	case k.Volatile:
		return nil
	case k.File == webSettingsFile:
		out, _ := json.Marshal(webSettingsCore(b))
		return out
	case k.File == phoneDevicesFile: // sem o "último uso", que muda a cada acesso
		var f struct {
			Devices []struct {
				ID   string `json:"id"`
				Hash string `json:"hash"`
				Name string `json:"name"`
			} `json:"devices"`
		}
		_ = json.Unmarshal(stripBOM(b), &f)
		out, _ := json.Marshal(f)
		return out
	case k.File == secretsFile:
		return b
	}
	return k.part(b)
}

// --- versões no disco --------------------------------------------------------

type backupVersion struct {
	Name  string
	File  string
	At    time.Time
	Sum   string
	Score int
	Size  int64
	dir   string
}

var (
	backupNameRe = regexp.MustCompile(`^([a-z]+(?:-[a-z]+)*\.(?:json|dat))\.(\d{8}-\d{6}\.\d{3})-([0-9a-f]{16})-(\d{4})\.bkp$`)
	// temporário de uma gravação que o PC interrompeu
	staleTmpRe = regexp.MustCompile(`\.tmp-web-\d+-\d+$`)
)

func backupsDir(dataDir string) string { return filepath.Join(dataDir, backupDirName) }

func contentSum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

func backupName(file string, at time.Time, data []byte, score int) string {
	return fmt.Sprintf("%s.%s-%s-%04d.bkp", file, at.UTC().Format(backupStamp), contentSum(data), score)
}

// parseBackupName: só nomes que este código cria, de arquivos da lista.
func parseBackupName(name string) (backupVersion, bool) {
	m := backupNameRe.FindStringSubmatch(name)
	if m == nil || backupKindOf(m[1]) == nil {
		return backupVersion{}, false
	}
	at, err := time.ParseInLocation(backupStamp, m[2], time.UTC)
	if err != nil {
		return backupVersion{}, false
	}
	score, _ := strconv.Atoi(m[4])
	return backupVersion{Name: name, File: m[1], At: at, Sum: m[3], Score: score}, true
}

// plainDir: a pasta existe e é uma pasta de verdade (não um link para outro lugar).
func plainDir(dir string, create bool) error {
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && create {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, err = os.Lstat(dir)
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("a pasta de cópias não é uma pasta comum")
	}
	return nil
}

// listBackups: as versões da pasta, da mais nova para a mais velha. Pasta ausente = vazia.
func listBackups(dir string) ([]backupVersion, error) {
	if err := plainDir(dir, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []backupVersion
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		v, ok := parseBackupName(e.Name())
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		v.Size, v.dir = info.Size(), dir
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

// readBackup lê uma versão e confere o conteúdo com o nome (uma cópia estragada não serve).
func readBackup(v backupVersion) ([]byte, error) {
	p := filepath.Join(v.dir, v.Name)
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > backupMaxOne {
		return nil, errors.New("a cópia não é um arquivo comum")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if contentSum(b) != v.Sum || !validConfig(v.File, b) {
		return nil, errors.New("a cópia está estragada")
	}
	return b, nil
}

// backupsToDrop: o que a rotação apaga. Só depende da lista e da hora.
func backupsToDrop(list []backupVersion, now time.Time, maxTotal int64) []backupVersion {
	byFile := map[string][]backupVersion{}
	for _, v := range list {
		byFile[v.File] = append(byFile[v.File], v)
	}
	var drop, spare []backupVersion // spare: fica, mas pode sair se a pasta passar do limite
	var total int64
	for file, vs := range byFile {
		sort.Slice(vs, func(i, j int) bool {
			if !vs[i].At.Equal(vs[j].At) {
				return vs[i].At.After(vs[j].At)
			}
			return vs[i].Name > vs[j].Name
		})
		fullest := 0
		for i := range vs {
			if vs[i].Score > vs[fullest].Score {
				fullest = i
			}
		}
		k := backupKindOf(file)
		daily := k != nil && !k.LastOnly
		days := map[string]bool{}
		for i, v := range vs {
			day := v.At.Local().Format("20060102")
			firstOfDay := daily && !days[day] && now.Sub(v.At) < backupKeepDays*24*time.Hour
			days[day] = true
			switch {
			case i == 0 || i == fullest:
				total += v.Size
			case i < backupKeepLast || firstOfDay:
				total += v.Size
				spare = append(spare, v)
			default:
				drop = append(drop, v)
			}
		}
	}
	sort.Slice(spare, func(i, j int) bool { // da mais velha para a mais nova
		if !spare[i].At.Equal(spare[j].At) {
			return spare[i].At.Before(spare[j].At)
		}
		return spare[i].Name < spare[j].Name
	})
	for i := 0; i < len(spare) && total > maxTotal; i++ {
		total -= spare[i].Size
		drop = append(drop, spare[i])
	}
	sort.Slice(drop, func(i, j int) bool { return drop[i].Name < drop[j].Name })
	return drop
}

// storeBackup grava uma versão na pasta e roda a rotação. A mesma versão (a mais nova já
// tem esse conteúdo) não é gravada de novo.
func storeBackup(dir, file, name string, data []byte, perm os.FileMode, now time.Time) error {
	if err := plainDir(dir, true); err != nil {
		return err
	}
	list, err := listBackups(dir)
	if err != nil {
		return err
	}
	for _, v := range list {
		if v.File == file {
			if v.Sum == contentSum(data) {
				return nil
			}
			break
		}
	}
	v, ok := parseBackupName(name)
	if !ok || v.File != file {
		return errors.New("nome de cópia inválido")
	}
	if err := writeDurablePerm(filepath.Join(dir, name), data, perm); err != nil {
		return err
	}
	v.Size, v.dir = int64(len(data)), dir
	for _, old := range backupsToDrop(append(list, v), now, backupMaxTotal) {
		if err := os.Remove(filepath.Join(dir, old.Name)); err != nil {
			log.Printf("cópias: não apaguei %s: %v", old.Name, err)
		}
	}
	return nil
}

// --- gravação ----------------------------------------------------------------

type backupState struct {
	sum  string // conteúdo da última versão
	core string
	at   time.Time
}

type mirrorJob struct {
	file, name string
	data       []byte
	perm       os.FileMode
	now        time.Time
}

type backupManager struct {
	now func() time.Time

	mu    sync.Mutex
	state map[string]backupState // caminho do arquivo -> última versão
	err   string                 // última falha ao guardar uma cópia ("" = ok)

	mirrorMu   sync.Mutex
	mirrorDir  string
	mirrorErr  string
	mirrorAt   time.Time
	mirrorOnce sync.Once
	mirrorQ    chan mirrorJob
	mirrorData string // pasta de dados, para o aviso de falha
}

var configBackups = newBackupManager(time.Now)

func newBackupManager(now func() time.Time) *backupManager {
	return &backupManager{now: now, state: map[string]backupState{}, mirrorQ: make(chan mirrorJob, 64)}
}

// saved: path acabou de ser gravado com data. Nunca falha a gravação: o erro é registrado.
func (m *backupManager) saved(path string, data []byte) { _ = m.keep(path, data, false) }

// keep guarda uma versão. force ignora o intervalo do que muda o tempo todo.
func (m *backupManager) keep(path string, data []byte, force bool) error {
	k := backupKindOf(filepath.Base(path))
	if k == nil || !filepath.IsAbs(path) {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.keepLocked(k, path, data, force)
	if err != nil {
		if m.err == "" {
			lifeLog(fmt.Sprintf("cópia de %s não foi guardada: %s", k.File, redactText(fileErrText(err))))
		}
		m.err = fmt.Sprintf("não consegui guardar a cópia de %s: %s", k.File, fileErrText(err))
		noteFileError("copia", path, err)
		log.Printf("cópias: %s: %v", k.File, err)
	}
	return err
}

func (m *backupManager) keepLocked(k *backupKind, path string, data []byte, force bool) error {
	score := k.score(data)
	if score == 0 || !validConfig(k.File, data) {
		return nil
	}
	if len(data) > backupMaxOne {
		return errors.New("arquivo grande demais para guardar cópia")
	}
	dir := backupsDir(filepath.Dir(path))
	st, ok := m.state[path]
	if !ok {
		st = lastBackupState(dir, k)
	}
	sum, core := contentSum(data), contentSum(k.core(data))
	now := m.now()
	if sum == st.sum {
		m.state[path] = st
		return nil
	}
	if gap := now.Sub(st.at); !force && st.sum != "" && core == st.core && gap >= 0 && gap < backupMinGap {
		m.state[path] = st
		return nil
	}
	perm := filePerm(path)
	name := backupName(k.File, now, data, score)
	if err := storeBackup(dir, k.File, name, data, perm, now); err != nil {
		return err
	}
	m.state[path] = backupState{sum: sum, core: core, at: now}
	m.err = ""
	m.mirror(k, filepath.Dir(path), mirrorJob{file: k.File, name: name, data: append([]byte(nil), data...), perm: perm, now: now})
	return nil
}

// lastBackupState: o estado da versão mais nova que está no disco (processo que acabou de abrir).
func lastBackupState(dir string, k *backupKind) backupState {
	list, _ := listBackups(dir)
	for _, v := range list {
		if v.File != k.File {
			continue
		}
		if b, err := readBackup(v); err == nil {
			return backupState{sum: v.Sum, core: contentSum(k.core(b)), at: v.At}
		}
		return backupState{}
	}
	return backupState{}
}

// sweep guarda a versão atual de cada arquivo: os que outro programa grava (shells.json,
// pane-commands.json) e a última mudança que caiu dentro do intervalo. Também tira os
// temporários que uma queda de energia deixou (mais de um dia).
func (m *backupManager) sweep(dataDir string) {
	for i := range backupKinds {
		k := &backupKinds[i]
		p := filepath.Join(dataDir, k.File)
		if k.File == secretsFile && !secrets.hasKeys() {
			continue // vazio, ou ilegível: não é uma versão boa
		}
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > backupMaxOne {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			m.saved(p, b)
		}
	}
	for _, dir := range []string{dataDir, backupsDir(dataDir)} {
		if plainDir(dir, false) != nil {
			continue
		}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if !e.Type().IsRegular() || !staleTmpRe.MatchString(e.Name()) {
				continue
			}
			if info, err := e.Info(); err == nil && m.now().Sub(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

// start: uma passada agora e outra a cada meia hora.
func (m *backupManager) start(dataDir string) {
	m.sweep(dataDir)
	go func() {
		t := time.NewTicker(backupSweep)
		defer t.Stop()
		for range t.C {
			m.sweep(dataDir)
		}
	}()
}

// --- pasta em outro disco ----------------------------------------------------

func (m *backupManager) setMirror(dir string) {
	m.mirrorMu.Lock()
	defer m.mirrorMu.Unlock()
	if dir != m.mirrorDir {
		m.mirrorDir, m.mirrorErr, m.mirrorAt = dir, "", time.Time{}
	}
}

// mirror manda a versão para a pasta extra numa goroutine própria: um disco externo lento
// ou ausente não pode segurar a gravação das configurações. No Mac o cofre não é cifrado
// pelo sistema, então não sai da pasta de dados.
func (m *backupManager) mirror(k *backupKind, dataDir string, j mirrorJob) {
	m.mirrorMu.Lock()
	on := m.mirrorDir != ""
	m.mirrorData = dataDir
	m.mirrorMu.Unlock()
	if !on || (k.File == secretsFile && runtime.GOOS != "windows") {
		return
	}
	m.mirrorOnce.Do(func() {
		go func() {
			for j := range m.mirrorQ {
				m.mirrorNow(j)
			}
		}()
	})
	select {
	case m.mirrorQ <- j:
	default:
		m.mirrorResult(errors.New("o disco não está respondendo"))
	}
}

func (m *backupManager) mirrorNow(j mirrorJob) {
	m.mirrorMu.Lock()
	root := m.mirrorDir
	m.mirrorMu.Unlock()
	if root == "" {
		return
	}
	// a raiz tem de existir: nunca recria a pasta de um disco que sumiu
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		m.mirrorResult(errors.New("a pasta não está acessível (o disco foi retirado?)"))
		return
	}
	m.mirrorResult(storeBackup(filepath.Join(root, mirrorSubdir), j.file, j.name, j.data, j.perm, j.now))
}

func (m *backupManager) mirrorResult(err error) {
	m.mirrorMu.Lock()
	was, data := m.mirrorErr, m.mirrorData
	if err == nil {
		m.mirrorErr, m.mirrorAt = "", m.now()
	} else {
		m.mirrorErr = fileErrText(err)
	}
	m.mirrorMu.Unlock()
	if err == nil || was != "" || data == "" {
		return
	}
	lifeLog("cópias em outro disco: falhou: " + redactText(fileErrText(err)))
	addConfigNotice(data, "", "As cópias das configurações na pasta extra pararam: "+fileErrText(err)+". As cópias neste computador continuam.")
}

// mirrorLatest manda a versão mais nova de cada arquivo (a pasta extra acabou de ser ligada).
func (m *backupManager) mirrorLatest(dataDir string) {
	list, _ := listBackups(backupsDir(dataDir))
	seen := map[string]bool{}
	for _, v := range list {
		if seen[v.File] {
			continue
		}
		seen[v.File] = true
		if b, err := readBackup(v); err == nil {
			p := filepath.Join(dataDir, v.File)
			m.mirror(backupKindOf(v.File), dataDir, mirrorJob{file: v.File, name: v.Name, data: b, perm: filePerm(p), now: m.now()})
		}
	}
}

// checkMirrorDir valida a pasta escolhida: absoluta, local, existente, gravável e fora da
// pasta de dados.
func checkMirrorDir(p, dataDir string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if len(p) > 240 || strings.ContainsRune(p, 0) || !filepath.IsAbs(p) {
		return "", errors.New("informe o caminho completo de uma pasta")
	}
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return "", errors.New("use uma pasta de um disco deste computador (caminho de rede não é aceito)")
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", errors.New("a pasta não existe ou não está acessível")
	}
	inside := func(a, b string) bool {
		rel, err := filepath.Rel(b, a)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		real = p
	}
	realData, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		realData = dataDir
	}
	if inside(p, dataDir) || inside(real, realData) {
		return "", errors.New("escolha uma pasta fora da pasta de dados do Studio")
	}
	f, err := os.CreateTemp(p, "bethstudio-teste-*")
	if err != nil {
		return "", errors.New("não consigo gravar nessa pasta")
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return p, nil
}

// --- avisos para a interface -------------------------------------------------

const configNoticesFile = "config-notices.json"

// configNotice: o que aconteceu com um arquivo de configuração e a pessoa precisa saber.
type configNotice struct {
	At   string `json:"at"`
	File string `json:"file"`
	Text string `json:"text"`
}

var configNoticesMu sync.Mutex

func readConfigNotices(dir string) []configNotice {
	b, err := os.ReadFile(filepath.Join(dir, configNoticesFile))
	if err != nil {
		return nil
	}
	var out []configNotice
	_ = json.Unmarshal(b, &out)
	return out
}

// addConfigNotice: true se o aviso é novo. Fica em disco até a pessoa fechar a faixa: quem
// recuperou o arquivo pode ser outro processo, e o Studio pode fechar antes de ela ver.
func addConfigNotice(dir, file, text string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	configNoticesMu.Lock()
	defer configNoticesMu.Unlock()
	list := readConfigNotices(dir)
	for _, n := range list {
		if n.File == file && n.Text == text {
			return false
		}
	}
	list = append(list, configNotice{At: time.Now().Format(time.RFC3339), File: file, Text: text})
	if len(list) > 20 {
		list = list[len(list)-20:]
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err == nil {
		err = writeDurableRaw(filepath.Join(dir, configNoticesFile), b)
	}
	if err != nil {
		log.Printf("cópias: aviso não gravado: %v", err)
	}
	return true
}

func clearConfigNotices(dir string) error {
	configNoticesMu.Lock()
	defer configNoticesMu.Unlock()
	err := os.Remove(filepath.Join(dir, configNoticesFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
