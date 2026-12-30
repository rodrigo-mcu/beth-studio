package main

// claude_profiles.go — o Claude Code aberto com outro perfil (CLAUDE_CONFIG_DIR em
// ~/.claude-silk, ~/.claude-max3, ...): onde está a conversa dele e como retomá-la.
//
// Até 2026-12-28 o Studio só procurava a conversa em ~/.claude: um terminal com outro
// perfil não tinha chat, nome nem retomada. Os nomes de pasta são os que "Uso e custos"
// já reconhece (ai_accounts.go). A pasta padrão vale primeiro, menos quando se sabe o
// perfil do processo; entre dois perfis com a mesma sessão, vale o arquivo mais novo.
//
// Só o caminho da pasta é guardado e digitado; chaves e tokens ficam nos arquivos do
// próprio perfil e nunca são lidos aqui.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// claudeProfileGlobs: `[+-9]` vai de "+" a "9" e cobre "-" e os números (o filepath.Match
// não aceita "-" solto numa classe). Arquivo ou pasta sem projects não casa com o resto.
var claudeProfileGlobs = []string{".claude[+-9]*", "claude[+-9]*"}

var claudeProfileNameRe = regexp.MustCompile(`^\.?claude[-0-9][^/\\]*$`)

// claudeProfileDir: dir é a pasta de um perfil que não é o padrão, e dá para escrevê-la
// num comando sem o shell interpretar nada? Devolve "" quando não.
func claudeProfileDir(dir string) string {
	dir = strings.TrimRight(strings.TrimSpace(dir), `/\`)
	win := len(dir) >= 3 && dir[1] == ':' && (dir[2] == '\\' || dir[2] == '/')
	if len(dir) > 300 || !(win || strings.HasPrefix(dir, "/")) || strings.ContainsAny(dir, "'\"`$%!;&|<>^*?[]()\r\n\t\x00") {
		return ""
	}
	norm := strings.ReplaceAll(dir, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return ""
		}
	}
	if !claudeProfileNameRe.MatchString(norm[strings.LastIndex(norm, "/")+1:]) {
		return ""
	}
	return dir
}

// claudeProfileOf: o perfil dono de um .jsonl (<perfil>/projects/<pasta>/<sessão>.jsonl),
// no caminho que o Claude usa (o do Linux, se veio pelo caminho de rede do WSL). "" = padrão.
func claudeProfileOf(jsonl string) string {
	p := strings.TrimSpace(jsonl)
	for _, pre := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if len(p) > len(pre) && strings.EqualFold(p[:len(pre)], pre) {
			_, rest, _ := strings.Cut(p[len(pre):], `\`)
			p = "/" + strings.ReplaceAll(rest, `\`, "/")
			break
		}
	}
	norm := strings.ReplaceAll(p, `\`, "/")
	for i := 0; i < 3; i++ {
		j := strings.LastIndex(norm, "/")
		if j <= 0 {
			return ""
		}
		if i == 2 && norm[j+1:] != "projects" {
			return ""
		}
		norm = norm[:j]
	}
	return claudeProfileDir(p[:len(norm)])
}

// sessionProfileGlobs: como sessionHistoryGlobs, para os outros perfis. Um grupo por
// caminho de rede: o segundo só interessa se o primeiro não achar.
func sessionProfileGlobs(home string, distros []string, sid string) [][]string {
	var out [][]string
	if home != "" {
		var g []string
		for _, p := range claudeProfileGlobs {
			g = append(g, filepath.Join(home, p, "projects", "*", sid+".jsonl"))
		}
		out = append(out, g)
	}
	for _, root := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		var g []string
		for _, d := range distros {
			if !safeDistroName(d) {
				continue
			}
			for _, p := range claudeProfileGlobs {
				g = append(g, root+d+`\home\*\`+p+`\projects\*\`+sid+".jsonl", root+d+`\root\`+p+`\projects\*\`+sid+".jsonl")
			}
		}
		if len(g) > 0 {
			out = append(out, g)
		}
	}
	return out
}

func newestFile(paths []string) string {
	best, bestAt := "", time.Time{}
	for _, p := range paths {
		st, err := os.Stat(p)
		if best == "" || (err == nil && st.ModTime().After(bestAt)) {
			best = p
			if err == nil {
				bestAt = st.ModTime()
			}
		}
	}
	return best
}

const profileHitTTL = 5 * time.Minute

type profileHit struct {
	path string
	at   time.Time
}

// profileHits: a conversa já achada num perfil (a procura lê a pasta padrão inteira antes).
var profileHits = struct {
	sync.Mutex
	m map[string]profileHit
}{m: map[string]profileHit{}}

// findSessionFile acha o .jsonl da sessão. profile: a pasta do perfil do processo, se se sabe.
func findSessionFile(glob func(string) []string, home string, distros []string, profile, sid string) string {
	if !agentSessionIDRe.MatchString(sid) {
		return ""
	}
	key := home + "|" + strings.Join(distros, ",") + "|" + profile + "|" + sid
	profileHits.Lock()
	hit, ok := profileHits.m[key]
	profileHits.Unlock()
	if ok && time.Since(hit.at) < profileHitTTL {
		if _, err := os.Stat(hit.path); err == nil {
			return hit.path
		}
	}
	keep := func(p string) string {
		profileHits.Lock()
		if len(profileHits.m) > 500 {
			profileHits.m = map[string]profileHit{}
		}
		profileHits.m[key] = profileHit{path: p, at: time.Now()}
		profileHits.Unlock()
		return p
	}
	for _, g := range profileSessionGlobs(home, distros, profile, sid) {
		if m := glob(g); len(m) > 0 {
			return keep(newestFile(m))
		}
	}
	for _, g := range sessionHistoryGlobs(home, distros, sid) {
		if m := glob(g); len(m) > 0 {
			return keep(m[0]) // no WSL a procura olha pasta por pasta pela rede (~2 ms cada): não repetir a cada abertura do chat
		}
	}
	for _, group := range sessionProfileGlobs(home, distros, sid) {
		var found []string
		for _, g := range group {
			found = append(found, glob(g)...)
		}
		if len(found) > 0 {
			return keep(newestFile(found))
		}
	}
	return ""
}

// profileSessionGlobs: a sessão dentro de um perfil conhecido.
func profileSessionGlobs(home string, distros []string, profile, sid string) []string {
	profile = claudeProfileDir(profile)
	if profile == "" {
		return nil
	}
	if !strings.HasPrefix(profile, "/") || len(distros) == 0 {
		if home == "" {
			return nil
		}
		return []string{filepath.Join(profile, "projects", "*", sid+".jsonl")}
	}
	var out []string
	for _, root := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		for _, d := range distros {
			if safeDistroName(d) {
				out = append(out, root+d+strings.ReplaceAll(profile, "/", `\`)+`\projects\*\`+sid+".jsonl")
			}
		}
	}
	return out
}

// recordedProfile: o perfil que o registro mais novo desta sessão guardou (de qualquer
// host: na retomada o registro é do host que caiu).
func recordedProfile(dir, sid string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	best := agentRecord{}
	for _, f := range files {
		var r agentRecord
		raw, err := os.ReadFile(f)
		if err != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &r) != nil || r.SessionID != sid || r.Profile == "" {
			continue
		}
		if best.SessionID == "" || r.At > best.At {
			best = r
		}
	}
	return claudeProfileDir(best.Profile)
}

// resumeProfile: o perfil em que a conversa desta sessão está. Quem manda é o arquivo:
// só existe um perfil a pôr no comando se a conversa está nele. "" = o padrão.
var resumeProfile = func(kind, sid string) string {
	home, distros := windowsHomeDir(), []string(nil)
	if kind == "wsl" {
		home, distros = "", chatRunningDistros()
	}
	return claudeProfileOf(findSessionFile(globFiles, home, distros, recordedProfile(agentSessionsDir(), sid), sid))
}

// withClaudeProfile: o comando de retomar no perfil certo, só para esse comando: depois
// dele o terminal volta a abrir o Claude de sempre.
func withClaudeProfile(cmd, kind, profile string) string {
	profile = claudeProfileDir(profile)
	if profile == "" || !claudeCommand(cmd) || strings.Contains(cmd, "CLAUDE_CONFIG_DIR") {
		return cmd
	}
	linux := strings.HasPrefix(profile, "/")
	switch {
	case kind == "wsl" && linux:
		return "CLAUDE_CONFIG_DIR='" + profile + "' " + cmd
	case kind == "gitbash" && !linux:
		return "CLAUDE_CONFIG_DIR='" + strings.ReplaceAll(profile, `\`, "/") + "' " + cmd
	case (kind == "powershell" || kind == "pwsh") && !linux:
		return "$env:CLAUDE_CONFIG_DIR='" + profile + "'; " + cmd + "; $env:CLAUDE_CONFIG_DIR=$null"
	case kind == "cmd" && !linux:
		return `set "CLAUDE_CONFIG_DIR=` + profile + `" && ` + cmd + ` & set "CLAUDE_CONFIG_DIR="`
	}
	return cmd
}
