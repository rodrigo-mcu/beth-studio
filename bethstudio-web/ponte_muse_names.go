//go:build windows

package main

// ponte_muse_names.go — o nome ATUAL da sessão do Muse, lido pelo Studio.
//
// O Muse abre a sessão com um nome automático (aqua-carina, polished-columba)
// e a pessoa troca depois. O nome que vale fica em
// ~/.local/share/muse/session-index.db, coluna logged_session_name, e só
// entra na ponte se o último rename gravado tiver origem user.
// O processo da ponte que já está aberto não relê isso (e um build antigo
// nem tem ponte_renomear). O Studio lê, como já lê o /rename do Claude, e
// troca o nome na ponte. O nome anterior continua como apelido.
//
// MUSE_SESSION_ID só acha a linha da sessão. Não é o nome mostrado, e duas
// sessões na mesma pasta continuam sendo dois agentes.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ponteMuseCacheTTL = 8 * time.Second
	ponteMuseFailTTL  = 30 * time.Second
	ponteMuseEnvMax   = 256 << 10
)

// ponteMuseName: o logged_session_name da sessão deste agente. "" se não achar.
// Variável para os testes.
var ponteMuseName = ponteMuseNameLive

var ponteMuseSnaps = struct {
	mu sync.Mutex
	m  map[string]ponteMuseSnap
}{m: map[string]ponteMuseSnap{}}

type ponteMuseSnap struct {
	at    time.Time
	names map[string]string
	bad   bool
}

func ponteMuseNameLive(r ponteNameReq) string {
	if r.PID <= 1 {
		return ""
	}
	env := ponteMuseEnviron(r)
	sid := strings.TrimSpace(env["MUSE_SESSION_ID"])
	if !validSessionID(sid) {
		return ""
	}
	db := ponteMuseDBPath(env)
	if db == "" {
		return ""
	}
	distro := ""
	if strings.HasPrefix(db, "/") {
		distro = wslDistroFromPath(r.Cwd)
		if distro == "" {
			distro = readDefaultWSLDistro()
		}
		if !safeDistroName(distro) || !ponteSafeMuseDB(db) {
			return ""
		}
	}
	return strings.TrimSpace(ponteMuseCached(distro, db)[sid])
}

func ponteMuseCached(distro, db string) map[string]string {
	key := distro + "|" + db
	ponteMuseSnaps.mu.Lock()
	s, ok := ponteMuseSnaps.m[key]
	ponteMuseSnaps.mu.Unlock()
	ttl := ponteMuseCacheTTL
	if ok && s.bad {
		ttl = ponteMuseFailTTL
	}
	if ok && time.Since(s.at) < ttl {
		return s.names
	}
	names, err := ponteMuseLoad(distro, db)
	if names == nil {
		names = map[string]string{}
	}
	ponteMuseSnaps.mu.Lock()
	ponteMuseSnaps.m[key] = ponteMuseSnap{at: time.Now(), names: names, bad: err != nil}
	ponteMuseSnaps.mu.Unlock()
	return names
}

func ponteMuseLoad(distro, db string) (map[string]string, error) {
	if strings.HasPrefix(db, "/") {
		return ponteMuseQueryWSL(distro, db)
	}
	return ponteReadMuseIndex(db)
}

// ponteMuseDBPath: o session-index.db a partir do ambiente do processo.
func ponteMuseDBPath(env map[string]string) string {
	if env == nil {
		return ""
	}
	if x := strings.TrimSpace(env["XDG_DATA_HOME"]); x != "" {
		if strings.HasPrefix(x, "/") {
			return strings.TrimRight(x, "/") + "/muse/session-index.db"
		}
		return filepath.Join(x, "muse", "session-index.db")
	}
	if h := strings.TrimSpace(env["HOME"]); strings.HasPrefix(h, "/") {
		return strings.TrimRight(h, "/") + "/.local/share/muse/session-index.db"
	}
	if h := strings.TrimSpace(env["USERPROFILE"]); h != "" {
		return filepath.Join(h, ".local", "share", "muse", "session-index.db")
	}
	if h := strings.TrimSpace(env["LOCALAPPDATA"]); h != "" {
		return filepath.Join(h, "muse", "session-index.db")
	}
	return ""
}

func ponteSafeMuseDB(p string) bool {
	if !strings.HasPrefix(p, "/") || len(p) > 400 || strings.ContainsAny(p, "\r\n\x00") {
		return false
	}
	if !strings.HasSuffix(p, "/muse/session-index.db") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// Só o nome que a pessoa deu (source user). O primeiro nome do Muse é
// automático (aqua-carina); copiá-lo trocaria todo mundo que está com o
// nome da pasta.
const ponteMusePy = `
import os, sqlite3, sys
index = sys.argv[1]
base = index.rsplit("/session-index.db", 1)[0]
auth = base + "/session-name-authority/session-names.db"
con = sqlite3.connect(index, timeout=1)
con.execute("pragma query_only=1")
names = {}
for sid, name in con.execute("select session_id, ifnull(logged_session_name, '') from sessions"):
    sid = (sid or "").strip()
    name = (name or "").strip().replace("\t", " ").replace("\n", " ").replace("\r", " ")
    if sid and name:
        names[sid] = name
con.close()
src = {}
if os.path.isfile(auth):
    a = sqlite3.connect(auth, timeout=1)
    a.execute("pragma query_only=1")
    q = "select session_id, source from session_name_operations_v2 where state='committed' order by rowid"
    for sid, source in a.execute(q):
        src[(sid or "").strip()] = (source or "").strip()
    a.close()
for sid, name in names.items():
    if src.get(sid) == "user":
        sys.stdout.write(sid + "\t" + name + "\n")
`

func ponteMuseQueryWSL(distro, linuxDB string) (map[string]string, error) {
	if !safeDistroName(distro) || !ponteSafeMuseDB(linuxDB) {
		return nil, errors.New("caminho do muse")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", "-d", distro, "--exec", "python3", "-c", ponteMusePy, linuxDB)
	hideChildWindow(&cmd.SysProcAttr)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return ponteParseMuseLines(stdout.Bytes()), nil
}

func ponteParseMuseLines(b []byte) map[string]string {
	out := map[string]string{}
	for _, line := range bytes.Split(b, []byte{'\n'}) {
		sid, name, ok := bytes.Cut(bytes.TrimSpace(line), []byte{'\t'})
		if !ok {
			continue
		}
		s, n := strings.TrimSpace(string(sid)), strings.TrimSpace(string(name))
		if validSessionID(s) && n != "" {
			out[s] = n
		}
	}
	return out
}

// ponteMuseAuthorityPath: o histórico de rename ao lado do session-index.db.
func ponteMuseAuthorityPath(indexPath string) string {
	if strings.HasPrefix(indexPath, "/") {
		base := strings.TrimSuffix(indexPath, "/session-index.db")
		return base + "/session-name-authority/session-names.db"
	}
	return filepath.Join(filepath.Dir(indexPath), "session-name-authority", "session-names.db")
}

// ponteReadMuseIndex lê o nome atual das sessões que a pessoa renomeou.
// Nome que ainda é o automático do Muse fica de fora.
func ponteReadMuseIndex(path string) (map[string]string, error) {
	if strings.ContainsAny(path, "\r\n\x00") || strings.HasPrefix(path, "/") {
		return nil, errors.New("caminho do muse")
	}
	names, err := ponteReadMuseNames(path)
	if err != nil {
		return nil, err
	}
	user, err := ponteReadMuseUserSources(ponteMuseAuthorityPath(path))
	if err != nil {
		return map[string]string{}, nil
	}
	out := map[string]string{}
	for sid, name := range names {
		if user[sid] {
			out[sid] = name
		}
	}
	return out, nil
}

func ponteReadMuseNames(path string) (map[string]string, error) {
	db, err := openSQLite(DBConnConfig{File: path, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `select session_id, logged_session_name from sessions limit 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var sid, name sql.NullString
		if err := rows.Scan(&sid, &name); err != nil {
			return nil, err
		}
		s, n := strings.TrimSpace(sid.String), strings.TrimSpace(name.String)
		if validSessionID(s) && n != "" {
			out[s] = n
		}
	}
	return out, rows.Err()
}

func ponteReadMuseUserSources(path string) (map[string]bool, error) {
	db, err := openSQLite(DBConnConfig{File: path, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `select session_id, source from session_name_operations_v2 where state = 'committed' order by rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var sid, source sql.NullString
		if err := rows.Scan(&sid, &source); err != nil {
			return nil, err
		}
		s := strings.TrimSpace(sid.String)
		if !validSessionID(s) {
			continue
		}
		out[s] = strings.TrimSpace(source.String) == "user"
	}
	return out, rows.Err()
}

var ponteMuseEnvKeys = []string{"MUSE_SESSION_ID", "HOME", "XDG_DATA_HOME", "USERPROFILE", "LOCALAPPDATA"}

func ponteMuseEnviron(r ponteNameReq) map[string]string {
	if r.PID <= 1 {
		return nil
	}
	var raw map[string]string
	if r.Side == "wsl" || strings.HasPrefix(strings.TrimSpace(r.Cwd), "/") {
		distro := wslDistroFromPath(r.Cwd)
		if distro == "" {
			distro = readDefaultWSLDistro()
		}
		if !safeDistroName(distro) {
			return nil
		}
		b := ponteSmallRead(`\\wsl.localhost\`+distro+`\proc\`+strconv.Itoa(r.PID)+`\environ`, ponteMuseEnvMax)
		raw = ponteParseEnviron(b)
	} else {
		raw = ponteWindowsEnviron(r.PID)
	}
	return ponteFilterMuseEnv(raw)
}

func ponteFilterMuseEnv(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, k := range ponteMuseEnvKeys {
		if v := raw[k]; v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ponteParseEnviron(b []byte) map[string]string {
	out := map[string]string{}
	for _, kv := range bytes.Split(b, []byte{0}) {
		k, v, ok := bytes.Cut(kv, []byte{'='})
		if !ok || len(k) == 0 {
			continue
		}
		out[string(k)] = string(v)
	}
	return out
}

// ponteWindowsEnviron lê o ambiente de outro processo (só as chaves do Muse
// ficam com o chamador). Offset lido da struct do próprio Windows, em amd64.
func ponteWindowsEnviron(pid int) map[string]string {
	if pid <= 1 || runtime.GOARCH != "amd64" {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, uint32(pid))
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	var pbi windows.PROCESS_BASIC_INFORMATION
	var ret uint32
	if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&pbi), uint32(unsafe.Sizeof(pbi)), &ret); err != nil {
		return nil
	}
	peb := uintptr(unsafe.Pointer(pbi.PebBaseAddress))
	if peb == 0 {
		return nil
	}
	var pebLayout windows.PEB
	pp, err := ponteRemotePtr(h, peb+unsafe.Offsetof(pebLayout.ProcessParameters))
	if err != nil || pp == 0 {
		return nil
	}
	var params windows.RTL_USER_PROCESS_PARAMETERS
	envAddr, err := ponteRemotePtr(h, pp+unsafe.Offsetof(params.Environment))
	if err != nil || envAddr == 0 {
		return nil
	}
	envSize, err := ponteRemotePtr(h, pp+unsafe.Offsetof(params.EnvironmentSize))
	if err != nil || envSize == 0 || envSize > ponteMuseEnvMax {
		return nil
	}
	buf := make([]byte, envSize)
	if err := ponteRemoteRead(h, envAddr, buf); err != nil {
		return nil
	}
	return ponteParseUTF16Environ(buf)
}

func ponteRemotePtr(h windows.Handle, addr uintptr) (uintptr, error) {
	var buf [8]byte
	if err := ponteRemoteRead(h, addr, buf[:]); err != nil {
		return 0, err
	}
	return uintptr(binary.LittleEndian.Uint64(buf[:])), nil
}

func ponteRemoteRead(h windows.Handle, addr uintptr, buf []byte) error {
	if len(buf) == 0 {
		return errors.New("vazio")
	}
	var n uintptr
	return windows.ReadProcessMemory(h, addr, &buf[0], uintptr(len(buf)), &n)
}

func ponteParseUTF16Environ(b []byte) map[string]string {
	if len(b) < 2 {
		return nil
	}
	if len(b)%2 == 1 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	out := map[string]string{}
	for len(u) > 0 {
		i := 0
		for i < len(u) && u[i] != 0 {
			i++
		}
		if i == 0 {
			break
		}
		s := windows.UTF16ToString(u[:i])
		if k, v, ok := strings.Cut(s, "="); ok && k != "" {
			out[k] = v
		}
		if i >= len(u) {
			break
		}
		u = u[i+1:]
	}
	return out
}
