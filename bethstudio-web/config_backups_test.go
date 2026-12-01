package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type backupClock struct{ t time.Time }

func (c *backupClock) now() time.Time { return c.t }

// withConfigDir: pasta de dados, configurações, cofre e cópias só deste teste.
func withConfigDir(t *testing.T) (string, *backupClock) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	clock := &backupClock{time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)}
	oldB, oldS, oldK, oldP, oldR := configBackups, settings, secrets, phone, remote
	configBackups = newBackupManager(clock.now)
	settings, secrets = &settingsStore{}, &secretStore{}
	phone = &phoneAuth{dir: dir, now: time.Now}
	remote = &remoteAuth{sessions: map[string]*remoteSession{}}
	settings.load(dir)
	secrets.load(dir)
	t.Cleanup(func() {
		configBackups, settings, secrets, phone, remote = oldB, oldS, oldK, oldP, oldR
		eventsLog.flush(2 * time.Second) // o log grava na pasta do teste
	})
	return dir, clock
}

func versionsOf(t *testing.T, dir, file string) []backupVersion {
	t.Helper()
	list, err := listBackups(backupsDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	var out []backupVersion
	for _, v := range list {
		if v.File == file {
			out = append(out, v)
		}
	}
	return out
}

func fakeVersion(file string, at time.Time, score int, size int64) backupVersion {
	data := []byte(fmt.Sprintf("%s %s", file, at))
	v, ok := parseBackupName(backupName(file, at, data, score))
	if !ok {
		panic("nome de teste inválido")
	}
	v.Size = size
	return v
}

func dropped(list []backupVersion) map[string]bool {
	m := map[string]bool{}
	for _, v := range list {
		m[v.Name] = true
	}
	return m
}

func TestBackupRotationKeepsTenAndThirtyDays(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 2, 0, 0, time.Local)
	var list []backupVersion
	for d := 0; d < 60; d++ {
		for i := 0; i < 3; i++ {
			list = append(list, fakeVersion(webSettingsFile, now.AddDate(0, 0, -d).Add(-time.Duration(i)*time.Minute), 3, 100))
		}
	}
	fullest := fakeVersion(webSettingsFile, now.AddDate(0, 0, -90), 9, 100)
	list = append(list, fullest)
	drop := dropped(backupsToDrop(list, now, 1<<30))
	// 30 dias (a última de cada) + as 6 que só entram pelas "10 últimas" + a mais completa
	if kept := len(list) - len(drop); kept != 37 {
		t.Fatalf("ficaram %d versões", kept)
	}
	if drop[fullest.Name] || drop[list[0].Name] {
		t.Fatal("a mais completa e a mais nova nunca saem")
	}
	// determinística: a ordem de entrada não importa
	rev := make([]backupVersion, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		rev = append(rev, list[i])
	}
	if again := dropped(backupsToDrop(rev, now, 1<<30)); len(again) != len(drop) {
		t.Fatalf("rotação mudou com a ordem: %d e %d", len(again), len(drop))
	}
}

func TestBackupRotationTerminalsOnlyLast(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	var list []backupVersion
	for d := 0; d < 40; d++ {
		list = append(list, fakeVersion("pane-specs.json", now.AddDate(0, 0, -d), 5, 100))
	}
	if drop := backupsToDrop(list, now, 1<<30); len(list)-len(drop) != backupKeepLast {
		t.Fatalf("ficaram %d", len(list)-len(drop))
	}
}

func TestBackupRotationTotalLimit(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	var list []backupVersion
	for d := 0; d < 8; d++ {
		list = append(list, fakeVersion(sshHostsFile, now.AddDate(0, 0, -d), 2, 100))
		list = append(list, fakeVersion(webSettingsFile, now.AddDate(0, 0, -d), 2, 100))
	}
	drop := dropped(backupsToDrop(list, now, 500))
	if len(drop) != 11 || drop[list[0].Name] || drop[list[1].Name] {
		t.Fatalf("limite total: saíram %d", len(drop))
	}
	// nem um limite absurdo tira a mais nova de cada arquivo
	if drop := backupsToDrop(list, now, 1); len(drop) != 14 {
		t.Fatalf("saíram %d", len(drop))
	}
}

func TestBackupLayoutIsThrottledSettingsAreNot(t *testing.T) {
	dir, clock := withConfigDir(t)
	p := filepath.Join(dir, webSettingsFile)
	write := func(shortcut string, tab int) {
		t.Helper()
		if err := writeDurable(p, []byte(fmt.Sprintf(`{"shortcuts":{"search":%q},"sidebar":{"width":%d},"layout":{"v":%d}}`, shortcut, 200+tab, tab))); err != nil {
			t.Fatal(err)
		}
		clock.t = clock.t.Add(time.Second)
	}
	for i := 0; i < 5; i++ {
		write("Ctrl+F", i)
	}
	if n := len(versionsOf(t, dir, webSettingsFile)); n != 1 {
		t.Fatalf("só o layout mudou: %d versões", n)
	}
	write("Ctrl+G", 5)
	if n := len(versionsOf(t, dir, webSettingsFile)); n != 2 {
		t.Fatalf("configuração mudou: %d versões", n)
	}
	clock.t = clock.t.Add(backupMinGap)
	write("Ctrl+G", 6)
	if n := len(versionsOf(t, dir, webSettingsFile)); n != 3 {
		t.Fatalf("depois do intervalo: %d versões", n)
	}
	// outro processo (sem estado na memória) com o mesmo conteúdo não repete a versão
	b, _ := os.ReadFile(p)
	newBackupManager(clock.now).saved(p, b)
	if n := len(versionsOf(t, dir, webSettingsFile)); n != 3 {
		t.Fatalf("versão repetida: %d", n)
	}
}

func TestBackupNeverKeepsEmptyOrBroken(t *testing.T) {
	dir, clock := withConfigDir(t)
	p := filepath.Join(dir, sshHostsFile)
	good := []byte(`{"version":1,"hosts":[{"id":"00000000000000aa","name":"falso","host":"203.0.113.9"}]}`)
	if err := writeDurable(p, good); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		clock.t = clock.t.Add(time.Hour)
		for _, bad := range [][]byte{[]byte(`{"version":1,"hosts":[]}`), make([]byte, 300), nil, []byte(`{`)} {
			if err := writeDurable(p, bad); err != nil {
				t.Fatal(err)
			}
		}
	}
	vs := versionsOf(t, dir, sshHostsFile)
	if len(vs) != 1 {
		t.Fatalf("%d versões", len(vs))
	}
	if b, err := readBackup(vs[0]); err != nil || !bytes.Equal(b, good) {
		t.Fatalf("%v %s", err, b)
	}
	// web-settings.json recém-zerado (só abas) também não é uma versão
	if err := writeDurable(filepath.Join(dir, webSettingsFile), []byte(`{"version":2,"default":{},"panes":{},"font_favorites":null,"layout":{"v":2}}`)); err != nil {
		t.Fatal(err)
	}
	if n := len(versionsOf(t, dir, webSettingsFile)); n != 0 {
		t.Fatalf("padrão virou versão: %d", n)
	}
}

func TestEmptyNeverReplacesGoodBak(t *testing.T) {
	dir, _ := withConfigDir(t)
	p := filepath.Join(dir, "pane-specs.json")
	for _, v := range []string{`{"specs":[{"pane_id":1}]}`, `{"specs":[]}`, `{"specs":[],"saved_at":"x"}`} {
		if err := writeDurableWithBackup(p, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(p + ".bak"); !strings.Contains(string(b), "pane_id") {
		t.Fatalf(".bak = %s", b)
	}
}

// O que aconteceu em 2026-12-01, com a .bak também estragada.
func TestSettingsZeroedWithZeroedBakUsesHistory(t *testing.T) {
	dir, _ := withConfigDir(t)
	if _, err := settings.setShortcut("search", "Ctrl+K"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, webSettingsFile)
	for _, f := range []string{p, p + ".bak"} {
		if err := os.WriteFile(f, make([]byte, 1068), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := &settingsStore{}
	st.load(dir)
	if st.s.Shortcuts["search"] != "Ctrl+K" {
		t.Fatalf("configurações perdidas: %+v", st.s.Shortcuts)
	}
	if m, _ := filepath.Glob(p + ".corrupt-*"); len(m) != 1 {
		t.Fatalf("ilegível não foi guardado: %v", m)
	}
	n := readConfigNotices(dir)
	if len(n) != 1 || n[0].File != webSettingsFile || !strings.Contains(n[0].Text, "cópia de") {
		t.Fatalf("aviso: %+v", n)
	}
	life, _ := os.ReadFile(filepath.Join(dir, "host-life.log"))
	if !strings.Contains(string(life), "usei a cópia "+backupDirName+"/") {
		t.Fatalf("host-life.log: %s", life)
	}
	if err := clearConfigNotices(dir); err != nil || len(readConfigNotices(dir)) != 0 {
		t.Fatal("aviso não fechou")
	}
}

func TestSettingsZeroedWithoutCopiesWarns(t *testing.T) {
	dir, _ := withConfigDir(t)
	if err := os.WriteFile(filepath.Join(dir, webSettingsFile), make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	(&settingsStore{}).load(dir)
	if n := readConfigNotices(dir); len(n) != 1 || !strings.Contains(n[0].Text, "não havia cópia boa") {
		t.Fatalf("começou do zero calado: %+v", n)
	}
}

func TestDamagedBackupIsNotUsed(t *testing.T) {
	dir, _ := withConfigDir(t)
	p := filepath.Join(dir, sshHostsFile)
	_ = writeDurable(p, []byte(`{"hosts":[{"id":"aa"}]}`))
	v := versionsOf(t, dir, sshHostsFile)[0]
	// JSON válido, mas não o que foi guardado
	if err := os.WriteFile(filepath.Join(v.dir, v.Name), []byte(`{"hosts":[{"id":"bb"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readBackup(v); err == nil {
		t.Fatal("cópia estragada aceita")
	}
}

func TestUnreadableVaultIsNeverOverwritten(t *testing.T) {
	dir, _ := withConfigDir(t)
	p := filepath.Join(dir, secretsFile)
	garbage := make([]byte, 700)
	if err := os.WriteFile(p, garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	secrets.load(dir)
	if secrets.hasKeys() {
		t.Fatal("cofre ilegível com chaves")
	}
	if err := secrets.set("deepinfra", "chave-falsa-0001"); err == nil {
		t.Fatal("gravou por cima do cofre ilegível")
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, garbage) {
		t.Fatal("secrets.dat mudou")
	}
	m, _ := filepath.Glob(p + ".corrupt-*")
	if len(m) != 1 {
		t.Fatalf("cópia à parte: %v", m)
	}
	if b, _ := os.ReadFile(m[0]); !bytes.Equal(b, garbage) {
		t.Fatal("a cópia à parte não é o original")
	}
}

func TestUnreadableVaultRecoversFromCopies(t *testing.T) {
	for _, zeroBak := range []bool{false, true} {
		t.Run(fmt.Sprint(zeroBak), func(t *testing.T) {
			dir, clock := withConfigDir(t)
			p := filepath.Join(dir, secretsFile)
			for i := 1; i <= 3; i++ {
				clock.t = clock.t.Add(time.Minute)
				if err := secrets.set(fmt.Sprintf("p%d", i), "chave-falsa"); err != nil {
					t.Fatal(err)
				}
			}
			_ = os.WriteFile(p, make([]byte, 700), 0o600)
			if zeroBak {
				_ = os.WriteFile(p+".bak", make([]byte, 700), 0o600)
			}
			s := &secretStore{}
			s.load(dir)
			if k, _ := s.get("p2", nil); k != "chave-falsa" {
				t.Fatal("chave perdida")
			}
			if err := s.set("p4", "chave-falsa-4"); err != nil {
				t.Fatal(err)
			}
			if k, _ := s.get("p1", nil); k != "chave-falsa" {
				t.Fatal("gravar depois de recuperar perdeu as outras chaves")
			}
			if len(readConfigNotices(dir)) == 0 {
				t.Fatal("sem aviso")
			}
		})
	}
}

func TestVaultMidRunDamageKeepsMemoryAndRecovers(t *testing.T) {
	dir, _ := withConfigDir(t)
	_ = secrets.set("p1", "chave-falsa")
	_ = os.WriteFile(filepath.Join(dir, secretsFile), make([]byte, 700), 0o600)
	if k, _ := secrets.get("p1", nil); k != "chave-falsa" {
		t.Fatal("a leitura falhou e a memória se perdeu")
	}
}

func TestSecretsBackupHasNoPlainText(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("no Mac o cofre é um arquivo 0600")
	}
	dir, _ := withConfigDir(t)
	if err := secrets.set("deepinfra", "chave-falsa-9876"); err != nil {
		t.Fatal(err)
	}
	if len(versionsOf(t, dir, secretsFile)) == 0 {
		t.Fatal("sem cópia do cofre")
	}
	raw, _ := os.ReadFile(filepath.Join(dir, secretsFile))
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("chave-falsa")) {
				t.Errorf("texto claro em %s", p)
			}
		}
		return nil
	})
	if b, err := readBackup(versionsOf(t, dir, secretsFile)[0]); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("a cópia não é o blob do arquivo")
	}
	view, _ := json.Marshal(configBackups.view(dir))
	if bytes.Contains(view, []byte("chave-falsa")) {
		t.Fatal("texto claro na lista")
	}
}

func TestConcurrentWritesLeaveOneWholeFile(t *testing.T) {
	dir, _ := withConfigDir(t)
	p := filepath.Join(dir, dbQueriesFile)
	doc := func(i int) []byte {
		return []byte(fmt.Sprintf(`{"saved":[{"id":"%d","sql":%q}]}`, i, strings.Repeat("x", 2000)))
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for n := 0; n < 5; n++ {
				if err := writeDurable(p, doc(i)); err != nil {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	if !bytes.Equal(b, doc(0)) && !bytes.Equal(b, doc(1)) {
		t.Fatalf("arquivo misturado: %.60s", b)
	}
	if m, _ := filepath.Glob(p + ".tmp-web*"); len(m) != 0 {
		t.Fatalf("temporários sobraram: %v", m)
	}
}

// Disco cheio, sem permissão… na pasta de cópias: a gravação segue e a falha aparece.
func TestBackupFailureDoesNotFailTheWrite(t *testing.T) {
	dir, _ := withConfigDir(t)
	if err := os.WriteFile(backupsDir(dir), []byte("não é pasta"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, sshHostsFile)
	data := []byte(`{"hosts":[{"id":"aa"}]}`)
	if err := writeDurable(p, data); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !bytes.Equal(b, data) {
		t.Fatal("a gravação se perdeu")
	}
	if v := configBackups.view(dir); v.Error == "" {
		t.Fatal("falha sem aviso")
	}
	if b, _ := os.ReadFile(backupsDir(dir)); string(b) != "não é pasta" {
		t.Fatal("mexeu no que não é dele")
	}
}

func TestRotationOnlyTouchesItsOwnFiles(t *testing.T) {
	dir, clock := withConfigDir(t)
	p := filepath.Join(dir, "pane-specs.json")
	_ = writeDurable(p, []byte(`{"specs":[{"pane_id":0}]}`))
	mine := filepath.Join(backupsDir(dir), "minhas-notas.txt")
	_ = os.WriteFile(mine, []byte("x"), 0o644)
	_ = os.Mkdir(filepath.Join(backupsDir(dir), "pane-specs.json.20200101-000000.000-0123456789abcdef-0001.bkp"), 0o755)
	for i := 1; i <= 14; i++ {
		clock.t = clock.t.Add(backupMinGap + time.Second)
		_ = writeDurable(p, []byte(fmt.Sprintf(`{"specs":[{"pane_id":%d}]}`, i)))
	}
	if n := len(versionsOf(t, dir, "pane-specs.json")); n != backupKeepLast {
		t.Fatalf("%d versões", n)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatal("apagou um arquivo que não é cópia")
	}
}

func TestBackupNamesRefused(t *testing.T) {
	dir, _ := withConfigDir(t)
	_ = writeDurable(filepath.Join(dir, sshHostsFile), []byte(`{"hosts":[{"id":"aa"}]}`))
	good := versionsOf(t, dir, sshHostsFile)[0].Name
	for _, id := range []string{"", "..", `..\` + good, "../" + good, `C:\x\` + good, good + "\x00", good + ".exe", "secrets.dat", "outro.json" + good[len(sshHostsFile):], strings.ToUpper(good)} {
		if _, err := configBackups.find(dir, id); err == nil {
			t.Errorf("aceito: %q", id)
		}
	}
	if _, err := configBackups.find(dir, good); err != nil {
		t.Fatal(err)
	}
}

func backupsCall(s *server, method, path, remoteKey, body string) (int, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.route(w, r, remoteKey)
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func TestBackupRoutesOnlyOnThePC(t *testing.T) {
	withConfigDir(t)
	tok := withPhoneSession(t)
	s := &server{hub: newHub(false)}
	for _, p := range []string{configBackupsRoute, configBackupsRoute + "/restore", configBackupsRoute + "/mirror", configBackupsRoute + "/dismiss", configBackupsRoute + "/x"} {
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			if !remoteBlocked(p, m) {
				t.Errorf("%s %s aberto no Studio remoto", m, p)
			}
			if code, _ := backupsCall(s, m, p, "chave-remota", "{}"); code != http.StatusForbidden {
				t.Errorf("remoto: %s %s = %d", m, p, code)
			}
			rec := httptest.NewRecorder()
			s.servePhonePublic(rec, phoneReq(m, p, tok))
			if rec.Code != http.StatusNotFound {
				t.Errorf("celular: %s %s = %d", m, p, rec.Code)
			}
		}
	}
	ro := &server{hub: newHub(true)}
	if code, _ := backupsCall(ro, http.MethodPost, configBackupsRoute+"/dismiss", "", "{}"); code != http.StatusForbidden {
		t.Errorf("somente leitura: %d", code)
	}
	// a porta local continua exigindo o token
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:5555"+configBackupsRoute, nil)
	newServer("tok", 5555, "", newHub(false)).ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("sem token: %d", rec.Code)
	}
}

func TestRestoreSettingsKeepsOpenTabsAndCurrentVersion(t *testing.T) {
	dir, clock := withConfigDir(t)
	if _, err := settings.setShortcut("search", "Ctrl+K"); err != nil {
		t.Fatal(err)
	}
	old := versionsOf(t, dir, webSettingsFile)[0].Name
	clock.t = clock.t.Add(time.Minute)
	if _, err := settings.setShortcut("search", "Ctrl+J"); err != nil {
		t.Fatal(err)
	}
	settings.mu.Lock()
	settings.s.Layout = &WebLayout{V: 2, Active: "a", Tabs: []LayoutTab{{ID: "a", Name: "AGORA"}}}
	_ = settings.saveLocked()
	settings.mu.Unlock()
	clock.t = clock.t.Add(time.Minute)

	s := &server{hub: newHub(false)}
	url := configBackupsRoute + "/restore"
	if code, _ := backupsCall(s, http.MethodPost, url, "", fmt.Sprintf(`{"id":%q}`, old)); code != http.StatusBadRequest {
		t.Fatalf("sem confirmar: %d", code)
	}
	if code, _ := backupsCall(s, http.MethodPost, url, "", `{"id":"../../secrets.dat","confirm":true}`); code != http.StatusNotFound {
		t.Fatalf("nome malicioso: %d", code)
	}
	code, m := backupsCall(s, http.MethodPost, url, "", fmt.Sprintf(`{"id":%q,"confirm":true}`, old))
	if code != http.StatusOK || m["restart"] != true {
		t.Fatalf("%d %v", code, m)
	}
	st := &settingsStore{}
	st.load(dir)
	if st.s.Shortcuts["search"] != "Ctrl+K" {
		t.Fatalf("não restaurou: %v", st.s.Shortcuts)
	}
	if st.s.Layout == nil || len(st.s.Layout.Tabs) != 1 || st.s.Layout.Tabs[0].Name != "AGORA" {
		t.Fatalf("perdeu as abas de agora: %+v", st.s.Layout)
	}
	found := false
	for _, v := range versionsOf(t, dir, webSettingsFile) {
		if b, err := readBackup(v); err == nil && strings.Contains(string(b), "Ctrl+J") && strings.Contains(string(b), "AGORA") {
			found = true
		}
	}
	if !found {
		t.Fatal("a versão de antes da restauração não foi guardada")
	}
}

func TestRestoreVaultNeedsSecondConfirmation(t *testing.T) {
	dir, clock := withConfigDir(t)
	_ = secrets.set("p1", "chave-falsa-1")
	old := versionsOf(t, dir, secretsFile)[0].Name
	clock.t = clock.t.Add(time.Minute)
	_ = secrets.set("p1", "chave-falsa-2")
	s := &server{hub: newHub(false)}
	url := configBackupsRoute + "/restore"
	if code, _ := backupsCall(s, http.MethodPost, url, "", fmt.Sprintf(`{"id":%q,"confirm":true}`, old)); code != http.StatusBadRequest {
		t.Fatalf("sem a segunda confirmação: %d", code)
	}
	if k, _ := secrets.get("p1", nil); k != "chave-falsa-2" {
		t.Fatal("mudou sem confirmar")
	}
	if code, m := backupsCall(s, http.MethodPost, url, "", fmt.Sprintf(`{"id":%q,"confirm":true,"sensitive_ok":true}`, old)); code != http.StatusOK {
		t.Fatalf("%d %v", code, m)
	}
	if k, _ := secrets.get("p1", nil); k != "chave-falsa-1" {
		t.Fatal("não restaurou")
	}
}

func TestMirrorDir(t *testing.T) {
	dir, clock := withConfigDir(t)
	other := t.TempDir()
	for _, bad := range []string{"relativa", dir, filepath.Join(dir, "sub"), filepath.Join(other, "nao-existe"), `\\servidor\pasta`, "//servidor/pasta"} {
		if _, err := checkMirrorDir(bad, dir); err == nil {
			t.Errorf("aceita: %q", bad)
		}
	}
	p, err := checkMirrorDir(other, dir)
	if err != nil || p != filepath.Clean(other) {
		t.Fatalf("%q %v", p, err)
	}
	if settings.s.BackupDir != "" || configBackups.mirrorRoot() != "" {
		t.Fatal("tem de vir desligada")
	}
	m := newBackupManager(clock.now)
	m.setMirror(other)
	m.mirrorData = dir
	data := []byte(`{"hosts":[{"id":"aa"}]}`)
	job := mirrorJob{file: sshHostsFile, name: backupName(sshHostsFile, clock.t, data, 1), data: data, perm: 0o644, now: clock.t}
	m.mirrorNow(job)
	if list, _ := listBackups(filepath.Join(other, mirrorSubdir)); len(list) != 1 || m.mirrorErr != "" {
		t.Fatalf("%v %q", list, m.mirrorErr)
	}
	// o disco sumiu: erro visível, um aviso só, e a pasta não é recriada
	gone := filepath.Join(other, "disco")
	m.setMirror(gone)
	m.mirrorNow(job)
	m.mirrorNow(job)
	if m.mirrorErr == "" || len(readConfigNotices(dir)) != 1 {
		t.Fatalf("%q %v", m.mirrorErr, readConfigNotices(dir))
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatal("recriou a pasta do disco que sumiu")
	}
}

func TestDevicesUnreadableAreNotRestoredAlone(t *testing.T) {
	dir, _ := withConfigDir(t)
	p := filepath.Join(dir, phoneDevicesFile)
	good := []byte(`{"devices":[{"id":"aa","hash":"hash-falso","name":"falso","created":"2026-12-01T00:00:00Z","last_used":"2026-12-01T00:00:00Z"}],"pairs":[]}`)
	if err := writeDurable(p, good); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(p, make([]byte, 200), 0o600)
	phone.loadDevices()
	if n := len(phone.deviceViews()); n != 0 {
		t.Fatalf("aparelho revogado poderia voltar: %d", n)
	}
	if len(readConfigNotices(dir)) != 1 {
		t.Fatal("sem aviso")
	}
	v := versionsOf(t, dir, phoneDevicesFile)[0]
	b, _ := readBackup(v)
	if err := phone.restoreDevices(p, b); err != nil {
		t.Fatal(err)
	}
	if n := len(phone.deviceViews()); n != 1 {
		t.Fatalf("restauração explícita: %d aparelhos", n)
	}
}

func TestOfferSpecsOnlyMissingTerminals(t *testing.T) {
	asked := 0
	c := newRestoreCoordinator(coordDeps{
		buildSpecs: func([]byte) []paneSpec { return []paneSpec{{Kind: "pwsh", Cwd: `C:\a`}} },
		askSaved:   func(n int, _ string) { asked = n },
	})
	f := specsFile{HostID: "1@1", Specs: []paneSpec{{Kind: "pwsh", Cwd: `C:\a`}, {Kind: "pwsh", Cwd: `C:\b`}}}
	if n, err := c.offerSpecs(f, []byte(`{}`)); n != 1 || err != nil || asked != 1 {
		t.Fatalf("%d %v %d", n, err, asked)
	}
	c.running = true
	if _, err := c.offerSpecs(f, []byte(`{}`)); err == nil {
		t.Fatal("ofereceu no meio de uma restauração")
	}
}

func TestCorruptNamesDoNotCollide(t *testing.T) {
	old := corruptStamp
	corruptStamp = func() string { return "20261201-000000" }
	defer func() { corruptStamp = old }()
	p := filepath.Join(t.TempDir(), "x.json")
	a := corruptName(p)
	if err := os.WriteFile(a, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b := corruptName(p); b == a {
		t.Fatal(b)
	}
}

// Sem conseguir guardar o ilegível à parte, a cópia boa não é usada: a próxima chave salva
// passaria por cima dele.
func TestUnreadableVaultThatCannotBeKeptIsNotReplaced(t *testing.T) {
	withConfigDir(t)
	s := secrets
	if err := s.set("a", "valor-falso-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.set("b", "valor-falso-2"); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Repeat([]byte{0}, 300)
	if err := os.WriteFile(s.path(), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	old := corruptStamp
	corruptStamp = func() string { return "\x00" } // nem renomear nem copiar dá certo
	err := s.set("c", "valor-falso-3")
	corruptStamp = old
	if err == nil {
		t.Fatal("gravou por cima do cofre ilegível")
	}
	if now, _ := os.ReadFile(s.path()); !bytes.Equal(now, bad) {
		t.Fatal("o cofre ilegível foi trocado")
	}
	// podendo guardá-lo, recupera e grava
	if err := s.set("c", "valor-falso-3"); err != nil {
		t.Fatal(err)
	}
	if !alreadyAside(s.path(), bad) {
		t.Fatal("o ilegível não foi guardado")
	}
}
