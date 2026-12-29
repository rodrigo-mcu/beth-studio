package main

// chat_agents_windows.go — que travas de conversa cada Codex do Windows segura.
//
// O Windows não diz os arquivos abertos de um processo sem varrer todas as alças, mas diz os
// processos que usam um arquivo (FileProcessIdsUsingFileInformation). A pergunta custa ~40 ms;
// por isso a resposta fica guardada: o Codex recria a trava quando a pega, então com a mesma
// hora de gravação os donos são os mesmos.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ntQueryInformationFile = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryInformationFile")
	codexLockNameRe        = regexp.MustCompile(`^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\.lock$`)
)

const codexLockSettle = 30 * time.Second // trava recém-criada: pergunta de novo

type codexLockOwners struct {
	mod  int64
	at   time.Time
	pids map[int]bool
}

var codexLocks = struct {
	sync.Mutex
	m map[string]codexLockOwners
}{m: map[string]codexLockOwners{}}

// filePIDs: os processos com este arquivo aberto.
func filePIDs(path string) (map[int]bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	const fileProcessIdsUsingFileInformation = 47
	buf := make([]uintptr, 512) // [0] = quantos (32 bits), depois os PIDs
	var iosb [2]uintptr
	r, _, _ := ntQueryInformationFile.Call(uintptr(h), uintptr(unsafe.Pointer(&iosb[0])), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf))*unsafe.Sizeof(buf[0]), fileProcessIdsUsingFileInformation)
	if r != 0 {
		return nil, windows.NTStatus(r)
	}
	out := map[int]bool{}
	for i := 0; i < int(uint32(buf[0])) && i+1 < len(buf); i++ {
		out[int(buf[i+1])] = true
	}
	return out, nil
}

// codexHeldBy: as travas de home seguradas por cada um destes processos.
func codexHeldBy(home string, pids map[int]int64, now time.Time) map[int][]codexHeld {
	dir := filepath.Join(home, "thread-writer-locks")
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	codexLocks.Lock()
	defer codexLocks.Unlock()
	out := map[int][]codexHeld{}
	seen := map[string]bool{}
	for _, e := range es {
		if !codexLockNameRe.MatchString(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Stat(p) // a hora da pasta pode estar atrasada
		if err != nil {
			continue
		}
		seen[p] = true
		mod := fi.ModTime()
		o, ok := codexLocks.m[p]
		if !ok || o.mod != mod.UnixNano() || o.at.Sub(mod) < codexLockSettle {
			owners, err := filePIDs(p)
			if err != nil {
				continue
			}
			o = codexLockOwners{mod: mod.UnixNano(), at: now, pids: owners}
			codexLocks.m[p] = o
		}
		for pid := range o.pids {
			if start, ok := pids[pid]; ok && mod.Unix() >= start-2 { // PID reciclado não herda trava velha
				out[pid] = append(out[pid], codexHeld{Path: p, MTime: mod.UnixNano()})
			}
		}
	}
	for p := range codexLocks.m {
		if filepath.Dir(p) == dir && !seen[p] {
			delete(codexLocks.m, p)
		}
	}
	return out
}

type agentDataEnv struct {
	home  string // CODEX_HOME
	other bool   // OpenCode com os dados noutra pasta
}

var agentDataCache = struct {
	sync.Mutex
	m map[procKey]agentDataEnv
}{m: map[procKey]agentDataEnv{}}

func agentDataOf(p *procInfo, agent string) agentDataEnv {
	k := p.key()
	agentDataCache.Lock()
	defer agentDataCache.Unlock()
	v, ok := agentDataCache.m[k]
	if !ok {
		if agent == "codex" {
			v.home, _ = readProcessEnvVar(p.PID, "CODEX_HOME")
			if v.home = strings.TrimSpace(v.home); v.home == "" {
				if h := windowsHomeDir(); h != "" {
					v.home = filepath.Join(h, ".codex")
				}
			}
			v.home = filepath.Clean(v.home)
		} else {
			for _, name := range []string{"XDG_DATA_HOME", "OPENCODE_DB"} {
				s, _ := readProcessEnvVar(p.PID, name)
				v.other = v.other || strings.TrimSpace(s) != ""
			}
		}
		if len(agentDataCache.m) > 1000 {
			agentDataCache.m = map[procKey]agentDataEnv{}
		}
		agentDataCache.m[k] = v
	}
	return v
}

// noteAgentData completa os nós do Codex e do OpenCode com terminal (chat_agents.go).
func noteAgentData(nodes []apNode, byPID map[int]*procInfo, now time.Time) {
	homes := map[string]map[int]int64{}
	at := map[int]int{}
	for i, n := range nodes {
		if !n.HasPane {
			continue
		}
		agent := agentOfNode(n)
		p := byPID[n.PID]
		if p == nil || (agent != "codex" && agent != "opencode") {
			continue
		}
		d := agentDataOf(p, agent)
		if agent == "opencode" {
			nodes[i].OtherData = d.other
			continue
		}
		if homes[d.home] == nil {
			homes[d.home] = map[int]int64{}
		}
		homes[d.home][n.PID] = n.Start
		at[n.PID] = i
	}
	for home, pids := range homes {
		for pid, held := range codexHeldBy(home, pids, now) {
			nodes[at[pid]].Held = held
		}
	}
}

// ocHelperCmd: o leitor do banco do OpenCode dentro da distro. O programa roda da cópia no
// disco do Linux (o lançador da ponte cuida disso), nunca direto do /mnt/c.
func ocHelperCmd(distro string) (*exec.Cmd, error) {
	lin := ponteLinuxPath()
	if lin == "" {
		return nil, errors.New("falta o bethstudio-ponte-linux-amd64 ao lado do Studio")
	}
	on := false
	for _, d := range apRunningDistros() { // `wsl -d` ligaria uma distro parada
		on = on || d == distro
	}
	if !on {
		return nil, errors.New("distro parada")
	}
	sh, err := ponteWriteLauncher(dataDir())
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(system32("wsl.exe"), "-d", distro, "--exec", "sh", windowsPathToWSLMount(sh), windowsPathToWSLMount(lin), ocReaderFlag)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd, nil
}
