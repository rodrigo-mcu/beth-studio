package main

// agent_resume_follow.go — a sessão atual do Claude de cada terminal WSL, mesmo
// quando o hook do "Retomar sessões" não roda.
//
// O registro terminal -> sessão (agent_resume.go) só mudava pelo hook, que é um
// .exe chamado de dentro do WSL. Com a interop do WSL quebrada ("Exec format
// error"), um /clear deixava o chat, o "ouvir" e a retomada na conversa antiga
// (2026-12-28). O próprio Claude grava a sessão atual em
// ~/.claude/sessions/<pid>.json e a troca no /clear e no /resume. A leitura de
// processos de 15 s (agent_procs_windows.go) já vê o pid e o WEZTERM_PANE de cada
// Claude e só entra em distro ligada: ela traz também esse arquivo.
//
// Nada é adivinhado. Só vale o Claude interativo que é o único do terminal, vivo
// (pid e hora de criação conferem), aberto neste host e na pasta do registro ou do
// terminal; e só se a sessão dele começou depois do que está gravado.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// apLinuxInteropScript: o WSL ainda abre programas do Windows? Calado quando não
// dá para saber ou quando a pessoa desligou no wsl.conf.
const apLinuxInteropScript = `; b=/proc/sys/fs/binfmt_misc; if [ -e $b/status ]; then if [ -e $b/WSLInterop ] || [ -e $b/WSLInterop-late ]; then echo INTEROP 1; elif ! grep -qiE '^ *enabled *= *false' /etc/wsl.conf 2>/dev/null; then echo INTEROP 0; fi; fi`

// claudeLive: o que interessa de ~/.claude/sessions/<pid>.json de um Claude vivo.
type claudeLive struct {
	SessionID string
	Kind      string // interactive | bg
	Print     bool   // claude -p / SDK: o Claude também o grava como "interactive"
	Cwd       string
	Profile   string // CLAUDE_CONFIG_DIR, se não é o padrão
	Since     int64  // unix (s): quando esta sessão começou neste processo
	Switched  bool   // o mesmo processo trocou de sessão (/clear, /resume)
}

// parseClaudeLive lê o arquivo de sessão do processo pid, criado em ticks (campo 22
// do /proc/<pid>/stat). nil se o arquivo é de outro processo que teve o mesmo pid.
func parseClaudeLive(pid int, ticks, js string) *claudeLive {
	var r struct {
		PID       flexInt `json:"pid"`
		SessionID string  `json:"sessionId"`
		Kind      string  `json:"kind"`
		// aqui o Claude grava o dele, não o herdado do ambiente (cli | sdk-cli)
		Entrypoint string  `json:"entrypoint"`
		Cwd        string  `json:"cwd"`
		ProcStart  flexInt `json:"procStart"`
		StartedAt  flexInt `json:"startedAt"`
		Since      flexInt `json:"sessionSince"` // só depois de uma troca no mesmo processo
	}
	if json.Unmarshal([]byte(js), &r) != nil || int(r.PID) != pid || !agentSessionIDRe.MatchString(r.SessionID) {
		return nil
	}
	if t, err := strconv.ParseInt(ticks, 10, 64); err != nil || t <= 0 || t != int64(r.ProcStart) {
		return nil
	}
	since, switched := int64(r.Since), r.Since > 0
	if !switched {
		since = int64(r.StartedAt)
	}
	return &claudeLive{SessionID: r.SessionID, Kind: r.Kind, Print: isSDKEntrypoint(r.Entrypoint), Cwd: r.Cwd, Since: since / 1000, Switched: switched}
}

// followPane: um terminal da lista do Studio.
type followPane struct {
	WSL bool
	Cwd string
}

func followPanes(list []byte) map[int]followPane {
	var ev struct {
		Panes []struct {
			ID   int    `json:"pane_id"`
			Cwd  string `json:"cwd"`
			Kind string `json:"kind"`
		} `json:"panes"`
	}
	out := map[int]followPane{}
	if json.Unmarshal(list, &ev) != nil {
		return out
	}
	for _, p := range ev.Panes {
		fp := followPane{WSL: p.Kind == "wsl"}
		if fp.WSL {
			fp.Cwd = wslLinuxCwd(p.Cwd)
		}
		out[p.ID] = fp
	}
	return out
}

type followChange struct {
	Pane     int
	From, To string
}

// followSlack: folga entre os relógios do WSL e do Windows (s).
const followSlack = 30

// followClaudeSessions corrige em dir o registro dos terminais cujo Claude está em
// outra sessão, e devolve o que mudou.
func followClaudeSessions(dir, host string, linux map[string][]apNode, panes map[int]followPane) []followChange {
	_, born, _ := strings.Cut(host, "@") // pid@hora em que o host subiu
	hostStart, err := strconv.ParseInt(born, 10, 64)
	if err != nil || hostStart <= 0 {
		return nil
	}
	byPane := map[int][]apNode{}
	for _, nodes := range linux {
		for _, n := range paneRootClaudes(nodes) {
			byPane[n.Pane] = append(byPane[n.Pane], n)
		}
	}
	var out []followChange
	filled := false
	for pane, ns := range byPane {
		p, known := panes[pane]
		// dois Claudes no terminal (tmux, um suspenso): não dá para saber qual é
		if !known || len(ns) != 1 {
			continue
		}
		n := ns[0]
		l := n.Live
		if l == nil || l.Kind != "interactive" || l.Print || l.Since <= 0 || n.Start < hostStart-followSlack {
			continue
		}
		file := agentRecordFile(dir, host, pane)
		var old agentRecord
		raw, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			continue // o hook pode estar gravando: fica para a próxima leitura
		}
		have := err == nil
		if have && json.Unmarshal(raw, &old) != nil {
			continue
		}
		if have && old.SessionID == l.SessionID && old.Side == "wsl" && l.Profile != "" && old.Profile != l.Profile {
			// a mesma sessão, gravada por um hook que ainda não dizia o perfil
			old.Profile = l.Profile
			if b, err := json.Marshal(old); err == nil && writeAtomic(file, b) == nil {
				filled = true
			}
			continue
		}
		if have && (old.SessionID == l.SessionID || old.At >= l.Since) {
			continue
		}
		ours := have && old.Side == "wsl"
		if !ours && !p.WSL {
			continue
		}
		// a pasta separa o terminal de mesmo número de outro host
		if !(ours && sameCwd(old.Cwd, l.Cwd)) && !sameCwd(p.Cwd, l.Cwd) {
			continue
		}
		b, err := json.Marshal(agentRecord{Agent: "claude", SessionID: l.SessionID, Pane: pane, Host: host, Cwd: l.Cwd, Side: "wsl", Profile: l.Profile, Source: liveSource(l, n.Cmd), At: l.Since})
		if err != nil || os.MkdirAll(dir, 0o755) != nil || writeAtomic(file, b) != nil {
			continue
		}
		out = append(out, followChange{Pane: pane, From: old.SessionID, To: l.SessionID})
	}
	if len(out) > 0 || filled {
		agentRecCache.mu.Lock()
		agentRecCache.recs = nil
		agentRecCache.mu.Unlock()
		sort.Slice(out, func(i, j int) bool { return out[i].Pane < out[j].Pane })
	}
	return out
}

// liveSource: como a sessão começou, no mesmo vocabulário do gancho (SessionStart).
func liveSource(l *claudeLive, cmd string) string {
	if l.Switched {
		return "clear" // /clear ou /resume: o arquivo não diz qual, e tanto faz
	}
	for _, t := range strings.Fields(cmd) {
		if t == "--resume" || t == "-r" || t == "--continue" || t == "-c" || strings.HasPrefix(t, "--resume=") {
			return "resume"
		}
	}
	return "startup"
}

// paneRootClaudes: os Claudes que a pessoa abriu num terminal do Studio. Ficam de
// fora os abertos por outro Claude, os sem terminal (claude -p solto) e as sessões
// em segundo plano, que herdam o WEZTERM_PANE.
func paneRootClaudes(nodes []apNode) []apNode {
	byPID := make(map[int]apNode, len(nodes))
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	var out []apNode
	for _, n := range nodes {
		if !n.HasPane || agentOfNode(n) != "claude" || !strings.HasPrefix(n.TTY, "/dev/pts/") {
			continue
		}
		if n.Live != nil && n.Live.Kind == "bg" {
			continue
		}
		nested := false
		p, ok := byPID[n.PPID]
		for i := 0; ok && i < 64; i++ {
			if agentOfNode(p) == "claude" {
				nested = true
				break
			}
			p, ok = byPID[p.PPID]
		}
		if !nested {
			out = append(out, n)
		}
	}
	return out
}

// feedFollowSessions: chamado a cada leitura de processos.
func feedFollowSessions(linux map[string][]apNode, list []byte) {
	short := func(s string) string {
		if len(s) > 8 {
			return s[:8]
		}
		if s == "" {
			return "nenhuma"
		}
		return s
	}
	for _, c := range followClaudeSessions(agentSessionsDir(), settings.hostID(), linux, followPanes(list)) {
		lifeLog(fmt.Sprintf("sessão do Claude no terminal %d: %s -> %s (lida do próprio Claude; o hook não avisou)", c.Pane, short(c.From), short(c.To)))
	}
}

// --- o WSL parou de abrir programas do Windows -----------------------------

// interopWatch avisa uma vez por quebra, depois de duas leituras seguidas.
type interopWatch struct {
	mu    sync.Mutex
	count map[string]int // distro -> leituras quebradas; -1 = já avisou
}

var wslInterop interopWatch

func (w *interopWatch) note(distro, out string, nodes []apNode) (title, text string, warn bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.count == nil {
		w.count = map[string]int{}
	}
	if strings.Contains(out, "\nINTEROP 1") {
		delete(w.count, distro)
		return "", "", false
	}
	if !strings.Contains(out, "\nINTEROP 0") || w.count[distro] < 0 {
		return "", "", false
	}
	w.count[distro]++
	if w.count[distro] < 2 {
		return "", "", false
	}
	for _, n := range nodes {
		if n.HasPane && agentOfNode(n) != "" { // só interessa a quem tem agente aberto ali
			w.count[distro] = -1
			return interopNotice(distro)
		}
	}
	return "", "", false
}

func interopNotice(distro string) (title, text string, warn bool) {
	return "O WSL parou de abrir programas do Windows",
		"Os terminais continuam, mas comandos .exe e avisos dos agentes falham no " + distro +
			". Para voltar, reinicie o WSL quando puder (fecha os terminais dele). O comando para consertar sem reiniciar está em host-life.log.", true
}

// interopRepair: o registro padrão do WSL, para a pessoa rodar se quiser. O Studio
// nunca o roda.
const interopRepair = `sudo sh -c 'echo ":WSLInterop:M::MZ::/init:PF" > /proc/sys/fs/binfmt_misc/register'`

func feedInterop(distro, out string, nodes []apNode) {
	if title, text, ok := wslInterop.note(distro, out, nodes); ok {
		trayBalloon(title, text)
		lifeLog("WSL " + distro + ": parou de abrir programas do Windows (WSLInterop sumiu de /proc/sys/fs/binfmt_misc). Para consertar sem reiniciar, rode dentro do WSL: " + interopRepair)
	}
}
