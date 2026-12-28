package main

// agent_title.go — o nome da sessão do agente de cada terminal, para o Studio
// SUGERIR como nome da aba (nunca renomeia sozinho). Vai junto do pane_usage
// (leitura de 15 s), sem varredura nova.
//
// Onde cada agente guarda o nome (conferido nesta máquina em 2026-11-29):
//   - Claude Code: no próprio .jsonl da sessão
//     (~/.claude/projects/<pasta>/<id>.jsonl), em linhas que ele repete ao
//     longo da conversa: {"type":"custom-title","customTitle":...} (o /rename),
//     {"type":"agent-name","agentName":...} e {"type":"ai-title","aiTitle":...}
//     (título que o próprio Claude dá). Versões antigas: {"type":"summary"}.
//     No Windows, ~/.claude/sessions/<pid>.json também traz "name" (com
//     "nameSource":"user") do processo vivo.
//   - Codex CLI: ~/.codex/session_index.jsonl, uma linha por nome
//     ({"id","thread_name","updated_at"}, a última vale). O id é o do
//     rollout (~/.codex/sessions/AAAA/MM/DD/rollout-...-<id>.jsonl), cuja
//     primeira linha (session_meta) tem a pasta.
//   - Cursor (cursor-agent): ~/.cursor/chats/<md5 da pasta>/<id>/meta.json,
//     com "title", "cwd" e "updatedAtMs".
//
// Lê só o fim do .jsonl do Claude (e o começo uma vez), o índice do Codex e o
// meta.json do Cursor, com cache por mtime; cada terminal é refeito no máximo
// a cada agentTitleTTL.

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// sessionTitle: o nome da sessão e de onde veio ("user" = a pessoa escolheu,
// "ai" = o agente deu).
type sessionTitle struct {
	Title  string
	Source string
}

const (
	agentTitleTTL  = 30 * time.Second
	claudeTailRead = 256 << 10
	claudeHeadRead = 256 << 10
	agentTitleMax  = 80
)

// cleanTitle: uma linha, sem espaços repetidos, no máximo agentTitleMax.
func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > agentTitleMax {
		s = strings.TrimSpace(string(r[:agentTitleMax]))
	}
	return s
}

// --- Claude Code ------------------------------------------------------------

// claudeTitleFrom acha o nome nas linhas do .jsonl (um pedaço; a primeira
// linha pode vir cortada). /rename vale mais que o título do agente.
func claudeTitleFrom(b []byte) sessionTitle {
	var custom, agentName, ai, summary string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), len(b)+1)
	for sc.Scan() {
		ln := sc.Bytes()
		if !bytes.HasPrefix(ln, []byte(`{"type":"`)) {
			continue
		}
		var e struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AgentName   string `json:"agentName"`
			AITitle     string `json:"aiTitle"`
			Summary     string `json:"summary"`
		}
		switch {
		case bytes.HasPrefix(ln, []byte(`{"type":"custom-title"`)),
			bytes.HasPrefix(ln, []byte(`{"type":"agent-name"`)),
			bytes.HasPrefix(ln, []byte(`{"type":"ai-title"`)),
			bytes.HasPrefix(ln, []byte(`{"type":"summary"`)):
		default:
			continue
		}
		if json.Unmarshal(ln, &e) != nil {
			continue
		}
		switch e.Type {
		case "custom-title":
			if t := cleanTitle(e.CustomTitle); t != "" {
				custom = t
			}
		case "agent-name":
			if t := cleanTitle(e.AgentName); t != "" {
				agentName = t
			}
		case "ai-title":
			if t := cleanTitle(e.AITitle); t != "" {
				ai = t
			}
		case "summary":
			if t := cleanTitle(e.Summary); t != "" {
				summary = t
			}
		}
	}
	// "<texto> (Branch)": o nome que o Claude dá sozinho a uma cópia para outra conta
	// ou a um /branch (session_names.go); não é nome dado pela pessoa
	switch {
	case custom != "" && !autoBranchTitle(custom):
		return sessionTitle{custom, "user"}
	case agentName != "" && !autoBranchTitle(agentName):
		return sessionTitle{agentName, "user"}
	case custom != "":
		return sessionTitle{custom, "ai"}
	case ai != "":
		return sessionTitle{ai, "ai"}
	case summary != "":
		return sessionTitle{summary, "ai"}
	}
	return sessionTitle{}
}

// mergeClaudeTitles: o fim do arquivo vale mais; o começo só completa.
func mergeClaudeTitles(tail, head sessionTitle) sessionTitle {
	if tail.Source == "user" || (tail.Title != "" && head.Source != "user") {
		return tail
	}
	if head.Title != "" {
		return head
	}
	return tail
}

func readPart(path string, n int64, fromEnd bool) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := int64(0)
	if fromEnd && st.Size() > n {
		off = st.Size() - n
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(f, n))
	if !fromEnd && int64(len(b)) == n {
		if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
			b = b[:i] // a última linha veio cortada
		}
	}
	return b
}

type fileTitleCache struct {
	mod  time.Time
	size int64
	t    sessionTitle
	head *sessionTitle // começo do arquivo (lido uma vez)
}

type agentTitleState struct {
	mu        sync.Mutex
	claudeLoc map[string]claudeLoc // id da sessão -> arquivo
	files     map[string]*fileTitleCache
	codexIdx  map[string]*codexIndexCache
	codexMeta map[string]codexRollout // rollout -> id e pasta (não muda)
	panes     map[string]paneTitleCache
}

type claudeLoc struct {
	path string
	at   time.Time
}

type codexIndexCache struct {
	mod   time.Time
	size  int64
	names map[string]string
}

type codexRollout struct {
	ID, Cwd string
}

type paneTitleCache struct {
	at time.Time
	t  sessionTitle
}

var agentTitles = &agentTitleState{
	claudeLoc: map[string]claudeLoc{},
	files:     map[string]*fileTitleCache{},
	codexIdx:  map[string]*codexIndexCache{},
	codexMeta: map[string]codexRollout{},
	panes:     map[string]paneTitleCache{},
}

// claudeFile: o .jsonl da sessão nas pastas home (procura de novo a cada
// minuto quando não acha).
func (s *agentTitleState) claudeFile(homes []string, id string) string {
	if l, ok := s.claudeLoc[id]; ok {
		if l.path != "" {
			if _, err := os.Stat(l.path); err == nil {
				return l.path
			}
		} else if time.Since(l.at) < time.Minute {
			return ""
		}
	}
	found := ""
	for _, h := range homes {
		if m, _ := filepath.Glob(filepath.Join(h, ".claude", "projects", "*", id+".jsonl")); len(m) > 0 {
			found = m[0]
			break
		}
	}
	if found == "" { // outro perfil (claude_profiles.go)
		var more []string
		for _, h := range homes {
			for _, p := range claudeProfileGlobs {
				more = append(more, globFiles(filepath.Join(h, p, "projects", "*", id+".jsonl"))...)
			}
		}
		found = newestFile(more)
	}
	s.claudeLoc[id] = claudeLoc{path: found, at: time.Now()}
	return found
}

// claudeTitle: o nome da sessão do Claude pelo id.
func (s *agentTitleState) claudeTitle(homes []string, id string) sessionTitle {
	if !agentSessionIDRe.MatchString(id) {
		return sessionTitle{}
	}
	p := s.claudeFile(homes, id)
	if p == "" {
		return sessionTitle{}
	}
	st, err := os.Stat(p)
	if err != nil {
		return sessionTitle{}
	}
	c := s.files[p]
	if c != nil && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		return c.t
	}
	if c == nil {
		c = &fileTitleCache{}
		s.files[p] = c
	}
	tail := claudeTitleFrom(readPart(p, claudeTailRead, true))
	if tail.Source != "user" && c.head == nil {
		h := claudeTitleFrom(readPart(p, claudeHeadRead, false))
		c.head = &h
	}
	t := tail
	if c.head != nil {
		t = mergeClaudeTitles(tail, *c.head)
	}
	c.mod, c.size, c.t = st.ModTime(), st.Size(), t
	return t
}

// --- Codex ------------------------------------------------------------------

// codexIndexNames: id -> nome, de ~/.codex/session_index.jsonl (a última
// linha de cada id vale).
func codexIndexNames(b []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e struct {
			ID   string `json:"id"`
			Name string `json:"thread_name"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.ID == "" {
			continue
		}
		if t := cleanTitle(e.Name); t != "" {
			out[e.ID] = t
		} else {
			delete(out, e.ID)
		}
	}
	return out
}

func (s *agentTitleState) codexNames(home string) map[string]string {
	p := filepath.Join(home, ".codex", "session_index.jsonl")
	st, err := os.Stat(p)
	if err != nil || st.Size() > 8<<20 {
		return nil
	}
	c := s.codexIdx[p]
	if c != nil && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		return c.names
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	c = &codexIndexCache{mod: st.ModTime(), size: st.Size(), names: codexIndexNames(b)}
	s.codexIdx[p] = c
	return c.names
}

var codexCwdRe = regexp.MustCompile(`"cwd":"((?:[^"\\]|\\.)*)"`)

var codexRolloutIDRe = regexp.MustCompile(`rollout-.*-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)

// codexRolloutMeta: o id e a pasta da sessão, da primeira linha do rollout.
func codexRolloutMeta(first []byte, file string) codexRollout {
	out := codexRollout{}
	if m := codexRolloutIDRe.FindStringSubmatch(filepath.Base(file)); m != nil {
		out.ID = m[1]
	}
	if i := bytes.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	var e struct {
		Type    string `json:"type"`
		Payload struct {
			ID  string `json:"id"`
			Cwd string `json:"cwd"`
		} `json:"payload"`
	}
	if json.Unmarshal(first, &e) == nil && e.Type == "session_meta" {
		if e.Payload.ID != "" {
			out.ID = e.Payload.ID
		}
		out.Cwd = e.Payload.Cwd
		return out
	}
	// linha grande demais para o pedaço lido: a pasta pelo texto
	if m := codexCwdRe.FindSubmatch(first); m != nil {
		var c string
		if json.Unmarshal(append(append([]byte{'"'}, m[1]...), '"'), &c) == nil {
			out.Cwd = c
		}
	}
	return out
}

// codexSession: a sessão do Codex que roda na pasta cwd desde start: o rollout
// mais recente dessa pasta mexido depois que o processo abriu.
func (s *agentTitleState) codexSession(home, cwd string, start int64) string {
	if cwd == "" {
		return ""
	}
	base := filepath.Join(home, ".codex", "sessions")
	from := time.Unix(start, 0).Add(-24 * time.Hour)
	best, bestMod := "", time.Time{}
	for d := from; !d.After(time.Now().Add(24 * time.Hour)); d = d.Add(24 * time.Hour) {
		dir := filepath.Join(base, d.Format("2006"), d.Format("01"), d.Format("02"))
		files, _ := filepath.Glob(filepath.Join(dir, "rollout-*.jsonl"))
		for _, f := range files {
			st, err := os.Stat(f)
			if err != nil || st.ModTime().Unix() < start-10 {
				continue
			}
			m, ok := s.codexMeta[f]
			if !ok {
				m = codexRolloutMeta(readPart(f, 32<<10, false), f)
				s.codexMeta[f] = m
			}
			if m.ID == "" || !sameCwd(m.Cwd, cwd) {
				continue
			}
			if best == "" || st.ModTime().After(bestMod) {
				best, bestMod = m.ID, st.ModTime()
			}
		}
	}
	return best
}

// --- Cursor -----------------------------------------------------------------

type cursorMeta struct {
	Title     string `json:"title"`
	Cwd       string `json:"cwd"`
	UpdatedMs int64  `json:"updatedAtMs"`
}

func cursorChatsDir(home, cwd string) string {
	sum := md5.Sum([]byte(cwd))
	return filepath.Join(home, ".cursor", "chats", hex.EncodeToString(sum[:]))
}

func readCursorMeta(p string) (cursorMeta, bool) {
	var m cursorMeta
	st, err := os.Stat(p)
	if err != nil || st.Size() > 64<<10 {
		return m, false
	}
	b, err := os.ReadFile(p)
	return m, err == nil && json.Unmarshal(b, &m) == nil
}

// cursorTitle: o chat do cursor-agent desta pasta (id da linha de comando,
// ou o mais recente mexido depois que o processo abriu).
func cursorTitle(home, cwd, id string, start int64) sessionTitle {
	if cwd == "" {
		return sessionTitle{}
	}
	dir := cursorChatsDir(home, cwd)
	if id != "" {
		if m, ok := readCursorMeta(filepath.Join(dir, id, "meta.json")); ok {
			if t := cleanTitle(m.Title); t != "" {
				return sessionTitle{t, "ai"}
			}
		}
		return sessionTitle{}
	}
	metas, _ := filepath.Glob(filepath.Join(dir, "*", "meta.json"))
	var best cursorMeta
	for _, p := range metas {
		m, ok := readCursorMeta(p)
		if !ok || m.UpdatedMs < (start-10)*1000 {
			continue
		}
		if m.UpdatedMs > best.UpdatedMs {
			best = m
		}
	}
	if t := cleanTitle(best.Title); t != "" {
		return sessionTitle{t, "ai"}
	}
	return sessionTitle{}
}

// --- linha de comando -------------------------------------------------------

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// cmdSessionID: o id que a linha de comando escolheu ("codex resume <id>",
// "cursor-agent --resume <id>" / "--resume=<id>").
func cmdSessionID(agent, cmd string) string {
	f := strings.Fields(cmd)
	for i, tok := range f {
		tok = strings.Trim(tok, `"'`)
		if v, ok := strings.CutPrefix(tok, "--resume="); ok && uuidRe.MatchString(v) {
			return v
		}
		if (tok == "--resume" || tok == "-r" || (agent == "codex" && tok == "resume")) && i+1 < len(f) {
			if v := strings.Trim(f[i+1], `"'`); uuidRe.MatchString(v) {
				return v
			}
		}
	}
	return ""
}

// --- por terminal -------------------------------------------------------------

// agentTitleReq: o que se sabe do agente de um terminal.
type agentTitleReq struct {
	Pane     int
	Agent    string
	Side     string
	Distro   string
	PID      int
	Start    int64
	Session  string // Claude: id da sessão
	Cwd      string
	Cmd      string
	Fallback string // Claude no Windows: o "name" do registro do processo
	// Ambiguous: outro agente igual na mesma pasta (Codex/Cursor sem id na
	// linha de comando não dá para saber qual é qual).
	Ambiguous bool
}

func (r agentTitleReq) key() string {
	return strings.Join([]string{r.Agent, r.Side, r.Distro, r.Session, r.Cwd, r.Fallback, strconv.Itoa(r.PID), strconv.FormatInt(r.Start, 10)}, "|")
}

// agentHomes: as pastas home onde procurar (WSL: as de /home da distro).
var agentHomes = func(side, distro string) []string {
	if side == "wsl" {
		if !safeDistroName(distro) {
			return nil
		}
		m, _ := filepath.Glob(`\\wsl.localhost\` + distro + `\home\*`)
		sort.Strings(m)
		return m
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return []string{h}
	}
	return nil
}

// resolve: o nome da sessão de cada terminal (cache de agentTitleTTL).
func (s *agentTitleState) resolve(reqs []agentTitleReq, now time.Time) map[int]sessionTitle {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int]sessionTitle{}
	keep := map[string]bool{}
	for _, r := range reqs {
		k := r.key()
		keep[k] = true
		if c, ok := s.panes[k]; ok && now.Sub(c.at) < agentTitleTTL {
			if c.t.Title != "" {
				out[r.Pane] = c.t
			}
			continue
		}
		t := s.resolveOne(r)
		s.panes[k] = paneTitleCache{at: now, t: t}
		if t.Title != "" {
			out[r.Pane] = t
		}
	}
	for k := range s.panes {
		if !keep[k] {
			delete(s.panes, k)
		}
	}
	return out
}

func (s *agentTitleState) resolveOne(r agentTitleReq) sessionTitle {
	homes := agentHomes(r.Side, r.Distro)
	switch r.Agent {
	case "claude":
		t := s.claudeTitle(homes, r.Session)
		if t.Source != "user" {
			if f := cleanTitle(r.Fallback); f != "" && !autoBranchTitle(f) {
				return sessionTitle{f, "user"}
			}
		}
		return t
	case "codex":
		id := cmdSessionID("codex", r.Cmd)
		for _, h := range homes {
			sid := id
			if sid == "" && !r.Ambiguous {
				sid = s.codexSession(h, r.Cwd, r.Start)
			}
			if sid == "" {
				continue
			}
			if n := s.codexNames(h)[sid]; n != "" {
				return sessionTitle{n, "ai"}
			}
		}
	case "cursor":
		id := cmdSessionID("cursor", r.Cmd)
		if id == "" && r.Ambiguous {
			return sessionTitle{}
		}
		for _, h := range homes {
			if t := cursorTitle(h, r.Cwd, id, r.Start); t.Title != "" {
				return t
			}
		}
	}
	return sessionTitle{}
}

// markAmbiguous: Codex/Cursor iguais na mesma pasta e no mesmo lado.
func markAmbiguous(reqs []agentTitleReq) {
	n := map[string]int{}
	key := func(r agentTitleReq) string {
		return r.Agent + "|" + r.Side + "|" + r.Distro + "|" + strings.ToLower(strings.TrimRight(strings.ReplaceAll(r.Cwd, `\`, "/"), "/"))
	}
	for _, r := range reqs {
		if r.Agent == "codex" || r.Agent == "cursor" {
			n[key(r)]++
		}
	}
	for i := range reqs {
		if (reqs[i].Agent == "codex" || reqs[i].Agent == "cursor") && n[key(reqs[i])] > 1 {
			reqs[i].Ambiguous = true
		}
	}
}
