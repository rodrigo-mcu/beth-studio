//go:build windows

package main

// ponte_session_names.go — o nome ATUAL da sessão do Claude de cada agente da
// ponte, lido pelo Studio (ponte.go, refreshNames).
//
// O Claude Code grava cada sessão aberta em ~/.claude/sessions/<pid>.json,
// com o "name" dela; um /rename troca esse campo na hora (e guarda o anterior
// em "formerNames"). O Studio precisa do pid do Claude de cada agente:
//
//   - Windows: o servidor MCP é filho do claude.exe (processo pai).
//   - WSL, servidor Linux (bethstudio-ponte-linux-amd64): o pid do agente é o
//     do Linux; o pai, lido em \\wsl.localhost\<distro>\proc\<pid>\status, é
//     o Claude.
//   - WSL, .exe pelo interop: o pid do agente é do Windows. No Linux fica um
//     processo do interop com "ponte-mcp" na linha de comando, filho do
//     Claude, com CLAUDE_CODE_SESSION_ID no ambiente (o id do agente é
//     "cc-<esse id>"). Uma varredura de /proc (só quando falta alguém, no
//     máximo a cada ponteProcScanEvery) liga o id ao pid do Claude.
//
// Sem o registro, vale o título dado pela pessoa no .jsonl da sessão
// (custom-title do /rename, agent_title.go).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ponteProcScanEvery = 2 * time.Minute
	ponteParentRetry   = 2 * time.Minute
	ponteWSLDirsTTL    = 10 * time.Minute
	ponteNameCacheTTL  = time.Hour
)

type ponteClaudePIDCache struct {
	pid  int
	at   time.Time // quando foi procurado (pid 0: tenta de novo depois de ponteParentRetry)
	used time.Time
}

type ponteWSLDirs struct {
	dirs []string
	at   time.Time
}

var ponteNames = struct {
	mu       sync.Mutex
	claude   map[string]ponteClaudePIDCache // "<id>|<pid>" -> pid do Claude
	wslDirs  map[string]ponteWSLDirs        // distro -> pastas sessions
	scanAt   map[string]time.Time           // distro -> última varredura de /proc
	sidClaud map[string]int                 // "<distro>|<sessão>" -> pid do Claude
}{
	claude:   map[string]ponteClaudePIDCache{},
	wslDirs:  map[string]ponteWSLDirs{},
	scanAt:   map[string]time.Time{},
	sidClaud: map[string]int{},
}

// ponteRegRec: o que interessa de ~/.claude/sessions/<pid>.json.
type ponteRegRec struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name"`
	NameSource string `json:"nameSource"`
}

func ponteReadReg(dirs []string, pid int) (ponteRegRec, bool) {
	if pid <= 0 {
		return ponteRegRec{}, false
	}
	// o mesmo pid em dois perfis: vale o gravado por último
	var best ponteRegRec
	var bestAt time.Time
	found := false
	for _, d := range dirs {
		f := filepath.Join(d, strconv.Itoa(pid)+".json")
		st, err := os.Stat(f)
		if err != nil || st.IsDir() || st.Size() > 64<<10 {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var r ponteRegRec
		if json.Unmarshal(b, &r) == nil && (r.PID == 0 || r.PID == pid) && (!found || st.ModTime().After(bestAt)) {
			best, bestAt, found = r, st.ModTime(), true
		}
	}
	return best, found
}

// ponteSmallRead: arquivo pequeno (do /proc do WSL, que diz tamanho 0).
func ponteSmallRead(p string, max int64) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, max)
	n, _ := f.Read(b)
	return b[:n]
}

// ponteProcPPid: o pai de um processo do Linux, por /proc/<pid>/status.
func ponteProcPPid(root string, pid int) int {
	if pid <= 0 {
		return 0
	}
	b := ponteSmallRead(root+`\proc\`+strconv.Itoa(pid)+`\status`, 4096)
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PPid:"); ok {
			p, _ := strconv.Atoi(strings.TrimSpace(v))
			return p
		}
	}
	return 0
}

// ponteScanInterop: varre /proc do WSL atrás dos servidores da ponte e liga o
// id da sessão (CLAUDE_CODE_SESSION_ID no ambiente) ao pid do Claude (o pai).
func ponteScanInterop(root string) map[string]int {
	out := map[string]int{}
	// um processo que some no meio da listagem pode dar erro: vale o que veio
	ents, _ := os.ReadDir(root + `\proc`)
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 {
			continue
		}
		dir := root + `\proc\` + e.Name()
		if !strings.HasPrefix(string(ponteSmallRead(dir+`\comm`, 64)), "bethstudio") {
			continue
		}
		if !strings.Contains(string(ponteSmallRead(dir+`\cmdline`, 4096)), "ponte-mcp") {
			continue
		}
		sid := ""
		for _, kv := range strings.Split(string(ponteSmallRead(dir+`\environ`, 256<<10)), "\x00") {
			if v, ok := strings.CutPrefix(kv, "CLAUDE_CODE_SESSION_ID="); ok {
				sid = strings.TrimSpace(v)
				break
			}
		}
		if !validSessionID(sid) {
			continue
		}
		if pp := ponteProcPPid(root, pid); pp > 1 {
			out[sid] = pp
		}
	}
	return out
}

func ponteWSLSessionDirs(distro string) []string {
	ponteNames.mu.Lock()
	c, ok := ponteNames.wslDirs[distro]
	ponteNames.mu.Unlock()
	if ok && time.Since(c.at) < ponteWSLDirsTTL && len(c.dirs) > 0 {
		return c.dirs
	}
	var dirs []string
	for _, d := range claudeSessionDirs("wsl", `\\wsl.localhost\`+distro) {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			dirs = append(dirs, d)
		}
	}
	ponteNames.mu.Lock()
	ponteNames.wslDirs[distro] = ponteWSLDirs{dirs: dirs, at: time.Now()}
	ponteNames.mu.Unlock()
	return dirs
}

// ponteAgentSessionID: o id da sessão do Claude que o agente atende.
func ponteAgentSessionID(r ponteNameReq) string {
	if validSessionID(r.Session) {
		return r.Session
	}
	if s := strings.TrimPrefix(r.ID, "cc-"); s != r.ID && validSessionID(s) {
		return s
	}
	return ""
}

// ponteLookupMu: uma busca de cada vez. Depois de o Studio reiniciar, todos os
// servidores entram juntos na ponte; sem isto, a busca de um agente pelo
// interop via a varredura de /proc "já feita" (a de outro agente, ainda em
// andamento), não achava o pid do Claude e só tentava de novo 2 min depois
// (defeito de 2026-11-29, controladoras-e2 / M4013).
var ponteLookupMu sync.Mutex

// variáveis para os testes
var (
	ponteScanFn    = ponteScanInterop
	ponteWSLDirsFn = ponteWSLSessionDirs
)

// ponteSessionLookup: o nome atual da sessão do agente.
// No Muse, o nome vem do próprio Muse (ponte_muse_names.go): ele troca o
// nome da sessão depois de aberto, e o processo da ponte que já está rodando
// não manda o nome novo. Nos outros, vale o registro do Claude.
func ponteSessionLookup(r ponteNameReq) ponteNameInfo {
	if r.Tool == "muse" {
		if n := strings.TrimSpace(ponteMuseName(r)); n != "" {
			return ponteNameInfo{Name: n, User: true}
		}
		return ponteNameInfo{}
	}
	ponteLookupMu.Lock()
	defer ponteLookupMu.Unlock()
	key := r.ID + "|" + strconv.Itoa(r.PID)
	now := time.Now()
	sid := ponteAgentSessionID(r)
	var dirs []string
	var homes []string
	cpid := 0
	wslKey := "" // "<distro>|<sessão>" do servidor pelo interop

	ponteNames.mu.Lock()
	for k, c := range ponteNames.claude {
		if now.Sub(c.used) > ponteNameCacheTTL {
			delete(ponteNames.claude, k)
		}
	}
	cached, have := ponteNames.claude[key]
	ponteNames.mu.Unlock()
	if have && cached.pid > 0 {
		cpid = cached.pid
	}
	retry := !have || (cached.pid == 0 && now.Sub(cached.at) > ponteParentRetry)

	if r.Side != "wsl" {
		dirs = claudeSessionDirs("windows", "")
		homes = agentHomes("windows", "")
		if cpid == 0 && retry && r.PID > 0 {
			cpid = windowsParentPID(r.PID)
			cached.at = now
		}
	} else {
		distro := wslDistroFromPath(r.Cwd)
		if distro == "" {
			distro = readDefaultWSLDistro()
		}
		if distro == "" || !safeDistroName(distro) {
			return ponteNameInfo{}
		}
		root := `\\wsl.localhost\` + distro
		dirs = ponteWSLDirsFn(distro)
		homes = agentHomes("wsl", distro)
		if cpid == 0 && retry {
			cached.at = now
			if strings.HasPrefix(r.Cwd, "/") {
				// servidor Linux: o pid do agente é do Linux, o pai é o Claude
				// (confere que o pid ainda é o do servidor da ponte)
				if r.PID > 1 && strings.HasPrefix(string(ponteSmallRead(root+`\proc\`+strconv.Itoa(r.PID)+`\comm`, 64)), "bethstudio") {
					cpid = ponteProcPPid(root, r.PID)
				}
			} else if sid != "" {
				wslKey = distro + "|" + sid
				ponteNames.mu.Lock()
				cpid = ponteNames.sidClaud[wslKey]
				scan := cpid == 0 && now.Sub(ponteNames.scanAt[distro]) > ponteProcScanEvery
				if scan {
					ponteNames.scanAt[distro] = now
				}
				ponteNames.mu.Unlock()
				if scan {
					found := ponteScanFn(root)
					ponteNames.mu.Lock()
					for s, p := range found {
						ponteNames.sidClaud[distro+"|"+s] = p
					}
					cpid = found[sid]
					ponteNames.mu.Unlock()
				}
			}
		}
	}

	rec, ok := ponteReadReg(dirs, cpid)
	ponteNames.mu.Lock()
	if !ok && cpid > 0 {
		// o Claude morreu ou o pid era outro: procura de novo depois
		cpid, cached.at = 0, now
		if wslKey != "" {
			delete(ponteNames.sidClaud, wslKey)
		}
	}
	cached.pid, cached.used = cpid, now
	ponteNames.claude[key] = cached
	ponteNames.mu.Unlock()

	if ok && strings.TrimSpace(rec.Name) != "" {
		return ponteNameInfo{Name: rec.Name, User: rec.NameSource == "user"}
	}
	// sem o registro: o título que a pessoa deu (/rename) no .jsonl da sessão
	if s := sid; s != "" {
		if ok && rec.SessionID != "" {
			s = rec.SessionID
		}
		agentTitles.mu.Lock()
		t := agentTitles.claudeTitle(homes, s)
		agentTitles.mu.Unlock()
		if t.Source == "user" && t.Title != "" {
			return ponteNameInfo{Name: t.Title, User: true}
		}
	}
	return ponteNameInfo{}
}
