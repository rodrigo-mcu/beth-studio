package main

// chat_agents.go — chat do agente: que conversa do Codex ou do OpenCode cada terminal mostra.
//
// O Claude diz a sessão por um hook. O Codex e o OpenCode não têm isso; vale a prova que o
// processo deixa, colhida na leitura de processos que o Studio já faz a cada 15 s:
//
//   - o terminal: WEZTERM_PANE do processo. Sem ela, com mais de um agente aberto no mesmo
//     terminal ou com agentes dos dois lados (Windows e WSL), não há chat.
//   - Codex: a trava que o processo segura (<CODEX_HOME>/thread-writer-locks/<id>.lock). O
//     /new e o /resume abrem outra e deixam a antiga aberta: vale a mais nova que não é de
//     subagente. O arquivo da conversa leva o mesmo id.
//   - OpenCode: o título que ele põe no terminal ("OC | <título da conversa>"), procurado no
//     banco dele (opencode_db.go). Dois títulos iguais na mesma pasta: não há como saber.
//
// Nunca se usa "o arquivo mais novo da pasta". Na dúvida o estado é chatStAmbiguous: melhor
// nenhuma conversa do que a de outro terminal.

import (
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	chatStAmbiguous = "sessao_ambigua" // o agente está aberto, mas não dá para saber qual conversa é a dele

	chatLiveTTL    = 90 * time.Second // sem leitura nova dos processos por este tempo: a prova não vale mais
	ocFindFresh    = 30 * time.Second // confere de novo se o título continua sendo de uma conversa só
	ocFindRetry    = 6 * time.Second
	codexFindRetry = 4 * time.Second
)

// codexHeld: um arquivo que o processo do Codex mantém aberto (trava ou conversa).
type codexHeld struct {
	Path  string
	MTime int64 // ns
}

// chatLiveAgent: o Codex ou o OpenCode aberto num terminal.
type chatLiveAgent struct {
	Agent  string
	PID    int
	Start  int64
	Side   string // windows | wsl
	Distro string
	Cwd    string
	Arg    string      // o id de conversa da linha de comando
	Held   []codexHeld // só Codex
	Other  bool        // usa outra pasta de dados: não dá para ler
}

// key identifica o processo: a escolha da visão vale para ele antes de haver conversa.
func (a chatLiveAgent) key() string {
	return a.Agent + "-" + a.Side + "-" + strconv.Itoa(a.PID) + "-" + strconv.FormatInt(a.Start, 10)
}

// chatFound: a conversa do terminal, ou o estado que explica por que não há.
type chatFound struct {
	session string
	path    string // só Codex
	state   string
}

var (
	codexLockRe    = regexp.MustCompile(`[/\\]thread-writer-locks[/\\]([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.lock$`)
	codexRolloutRe = regexp.MustCompile(`[/\\]rollout-[^/\\]*-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.jsonl$`)
	// chatKeyRe: o que pode ser chave de visão gravada (id de sessão de qualquer agente, ou
	// a chave de um processo).
	chatKeyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,79}$`)
)

// agentBatch: subcomandos que não abrem a tela do agente (rodam e saem, ou são servidor).
var agentBatch = map[string]map[string]bool{
	"codex": {"exec": true, "e": true, "review": true, "login": true, "logout": true, "mcp": true, "apply": true, "a": true,
		"cloud": true, "sandbox": true, "debug": true, "completion": true, "update": true, "features": true, "proto": true},
	"opencode": {"run": true, "serve": true, "web": true, "attach": true, "auth": true, "models": true, "upgrade": true,
		"uninstall": true, "stats": true, "export": true, "import": true, "github": true, "pr": true, "session": true,
		"db": true, "agent": true, "mcp": true, "acp": true, "debug": true, "service": true},
}

// agentArgs: a linha de comando depois do nome do programa (ou do script, com node).
func agentArgs(agent, cmd string) []string {
	f := splitCmdline(cmd)
	for i, t := range f {
		base := strings.ToLower(path.Base(strings.ReplaceAll(t, `\`, "/")))
		base = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".js"), ".mjs")
		if base == agent {
			return f[i+1:]
		}
	}
	return nil
}

// splitCmdline separa por espaços, respeitando aspas duplas.
func splitCmdline(s string) []string {
	var out []string
	var b strings.Builder
	in, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			in, has = !in, true
		case !in && (r == ' ' || r == '\t'):
			if has {
				out = append(out, b.String())
			}
			b.Reset()
			has = false
		default:
			b.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, b.String())
	}
	return out
}

func agentIsBatch(agent, cmd string) bool {
	for _, a := range agentArgs(agent, cmd) {
		if !strings.HasPrefix(a, "-") {
			return agentBatch[agent][a]
		}
	}
	return false
}

// ocArgSession: o id de `opencode -s <id>` ("" = não tem).
func ocArgSession(cmd string) string {
	f := agentArgs("opencode", cmd)
	for i, a := range f {
		v := ""
		if (a == "-s" || a == "--session") && i+1 < len(f) {
			v = f[i+1]
		} else if s, ok := strings.CutPrefix(a, "--session="); ok {
			v = s
		}
		if ocSessionRe.MatchString(v) {
			return v
		}
	}
	return ""
}

// chatLiveAgents: os terminais deste lado em que o agente é um Codex ou um OpenCode só. O
// segundo mapa são todos os terminais com algum agente neste lado.
func chatLiveAgents(nodes []apNode, side, distro string) (map[int]chatLiveAgent, map[int]bool) {
	byPID := map[int]apNode{}
	for _, n := range nodes {
		byPID[n.PID] = n
	}
	byPane := map[int][]apNode{}
	for _, n := range nodes {
		if n.HasPane && agentOfNode(n) != "" {
			byPane[n.Pane] = append(byPane[n.Pane], n)
		}
	}
	// above: o agente mais próximo acima deste processo, no mesmo terminal
	above := func(n apNode) (apNode, bool) {
		for i := 0; i < 40; i++ {
			p, ok := byPID[n.PPID]
			if !ok || p.PID == n.PID || p.Start > n.Start+2 {
				return apNode{}, false
			}
			if n = p; agentOfNode(p) != "" {
				return p, true
			}
		}
		return apNode{}, false
	}
	out, any := map[int]chatLiveAgent{}, map[int]bool{}
	for pane, ags := range byPane {
		any[pane] = true
		var roots []apNode
		for _, n := range ags {
			if side == "wsl" && !strings.HasPrefix(n.TTY, "/dev/pts/") {
				continue // sem terminal: ficou em segundo plano
			}
			if _, ok := above(n); !ok {
				roots = append(roots, n)
			}
		}
		if len(roots) != 1 {
			continue
		}
		n := roots[0]
		agent := agentOfNode(n)
		if (agent != "codex" && agent != "opencode") || agentIsBatch(agent, n.Cmd) {
			continue
		}
		la := chatLiveAgent{Agent: agent, PID: n.PID, Start: n.Start, Side: side, Distro: distro, Cwd: n.Cwd, Held: n.Held, Other: n.OtherData}
		if agent == "opencode" {
			la.Arg = ocArgSession(n.Cmd)
		}
		// instalado pelo npm: o node é só a casca, e quem segura os arquivos é o filho
		for _, c := range ags {
			if c.PPID == n.PID && c.PID != n.PID && agentOfNode(c) == agent && n.Name != agent {
				la.Held = append(la.Held, c.Held...)
				la.Other = la.Other || c.OtherData
			}
		}
		out[pane] = la
	}
	return out, any
}

// ---- Codex ---------------------------------------------------------------------------

// codexIDDay: a pasta do dia em que a conversa nasceu, pelo próprio id (UUID v7).
func codexIDDay(id string) (time.Time, bool) {
	if len(id) < 15 || id[14] != '7' {
		return time.Time{}, false
	}
	ms, err := strconv.ParseInt(id[:8]+id[9:13], 16, 64)
	return time.UnixMilli(ms), err == nil
}

// codexFindRollout acha o arquivo da conversa pelo id: na pasta do dia dele (e nas vizinhas,
// por causa do fuso), ou em todas quando o id não diz o dia.
func codexFindRollout(glob func(string) []string, home, id string) string {
	name := "rollout-*-" + id + ".jsonl"
	day, ok := codexIDDay(id)
	if !ok {
		if m := glob(filepath.Join(home, "sessions", "*", "*", "*", name)); len(m) == 1 {
			return m[0]
		}
		return ""
	}
	for _, d := range []int{0, -1, 1} {
		t := day.AddDate(0, 0, d)
		if m := glob(filepath.Join(home, "sessions", t.Format("2006"), t.Format("01"), t.Format("02"), name)); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

func (a chatLiveAgent) local(p string) string {
	if a.Side == "wsl" {
		return `\\wsl.localhost\` + a.Distro + strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

// codexCurrent: a conversa que este Codex mostra. head diz o id e se é de subagente.
func codexCurrent(a chatLiveAgent, glob func(string) []string, head func(string) (string, bool, bool)) chatFound {
	type thread struct {
		id, home, path string
		at             int64
	}
	locks := map[string]*thread{}
	rollouts := map[string]string{}
	for _, h := range a.Held {
		if m := codexLockRe.FindStringSubmatchIndex(h.Path); m != nil {
			id := h.Path[m[2]:m[3]]
			if t := locks[id]; t == nil || h.MTime > t.at {
				locks[id] = &thread{id: id, home: h.Path[:m[0]], at: h.MTime}
			}
		} else if m := codexRolloutRe.FindStringSubmatch(h.Path); m != nil {
			rollouts[m[1]] = a.local(h.Path)
		}
	}
	if len(locks) == 0 {
		// versão sem travas: serve se houver uma conversa só aberta que não seja de subagente
		var only []chatFound
		for id, p := range rollouts {
			if _, sub, ok := head(p); ok && !sub {
				only = append(only, chatFound{session: id, path: p, state: chatStOK})
			}
		}
		if len(only) == 1 {
			return only[0]
		}
		return chatFound{state: chatStAmbiguous}
	}
	list := make([]*thread, 0, len(locks))
	for _, t := range locks {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at > list[j].at })
	for i, t := range list {
		if t.path = rollouts[t.id]; t.path == "" {
			t.path = codexFindRollout(glob, a.local(t.home), t.id)
		}
		if t.path == "" { // conversa nova: o arquivo nasce na primeira mensagem
			return chatFound{session: t.id, state: chatStNoFile}
		}
		_, sub, ok := head(t.path)
		if !ok {
			return chatFound{session: t.id, state: chatStNoFile}
		}
		if sub {
			continue
		}
		if i+1 < len(list) && list[i+1].at == t.at {
			return chatFound{state: chatStAmbiguous} // duas travas da mesma hora
		}
		return chatFound{session: t.id, path: t.path, state: chatStOK}
	}
	return chatFound{state: chatStAmbiguous}
}

// ---- o que está aberto agora -------------------------------------------------------------

type chatLiveDeps struct {
	now    func() time.Time
	titles func() map[int]string // o título que o programa pôs em cada terminal
	ask    func(side, distro string) ocAsk
	glob   func(string) []string
}

type chatLiveFound struct {
	key  string // processo e, no OpenCode, o título
	at   time.Time
	busy bool
	f    chatFound
}

type chatLive struct {
	mu    sync.Mutex
	deps  chatLiveDeps
	sides map[string]chatLiveSide
	found map[int]*chatLiveFound
	heads map[string]bool // conversa do Codex -> é de subagente (não muda)
}

type chatLiveSide struct {
	at    time.Time
	panes map[int]chatLiveAgent
	any   map[int]bool
}

func newChatLive(d chatLiveDeps) *chatLive {
	return &chatLive{deps: d, sides: map[string]chatLiveSide{}, found: map[int]*chatLiveFound{}, heads: map[string]bool{}}
}

// feed recebe a leitura dos processos: win == nil e distro ausente de linux = a leitura
// falhou (vale a anterior até vencer). distros são as ligadas; a parada sai na hora.
func (l *chatLive) feed(win []apNode, linux map[string][]apNode, distros []string) {
	if l == nil {
		return
	}
	now := l.deps.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if win != nil {
		p, any := chatLiveAgents(win, "windows", "")
		l.sides["windows"] = chatLiveSide{now, p, any}
	}
	keep := map[string]bool{"windows": true}
	for _, d := range distros {
		keep["wsl|"+d] = true
		if nodes, ok := linux[d]; ok {
			p, any := chatLiveAgents(nodes, "wsl", d)
			l.sides["wsl|"+d] = chatLiveSide{now, p, any}
		}
	}
	for k := range l.sides {
		if !keep[k] {
			delete(l.sides, k)
		}
	}
	for pane := range l.found {
		if _, _, ok := l.agentLocked(pane, now); !ok {
			delete(l.found, pane)
		}
	}
}

// agentLocked: o agente deste terminal e quando foi visto. Com agentes em mais de um lado no
// mesmo terminal (um Claude do Windows que chamou um Codex do WSL), nenhum.
func (l *chatLive) agentLocked(pane int, now time.Time) (chatLiveAgent, time.Time, bool) {
	var a chatLiveAgent
	var at time.Time
	sides, ok := 0, false
	for _, s := range l.sides {
		if now.Sub(s.at) > chatLiveTTL || !s.any[pane] {
			continue
		}
		sides++
		if v, has := s.panes[pane]; has {
			a, at, ok = v, s.at, true
		}
	}
	return a, at, ok && sides == 1
}

func (l *chatLive) agent(pane int) (chatLiveAgent, time.Time, bool) {
	if l == nil {
		return chatLiveAgent{}, time.Time{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.agentLocked(pane, l.deps.now())
}

func (l *chatLive) panes() []int {
	if l == nil {
		return nil
	}
	now := l.deps.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[int]bool{}
	var out []int
	for _, s := range l.sides {
		for p := range s.panes {
			if _, _, ok := l.agentLocked(p, now); ok && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// find: a conversa deste terminal. wait = procura agora se for preciso (a consulta do chat
// aberto); sem wait devolve a última resposta e procura ao fundo (a lista de terminais).
func (l *chatLive) find(pane int, a chatLiveAgent, wait bool) chatFound {
	key, title := a.key(), ""
	if a.Agent == "opencode" {
		title = strings.TrimSpace(l.deps.titles()[pane])
		for _, pre := range []string{"Administrator: ", "Administrador: "} {
			title = strings.TrimPrefix(title, pre)
		}
		key += "|" + title
	} else {
		for _, h := range a.Held {
			key += "|" + h.Path + "@" + strconv.FormatInt(h.MTime, 36)
		}
	}
	now := l.deps.now()
	l.mu.Lock()
	e := l.found[pane]
	if e == nil {
		e = &chatLiveFound{f: chatFound{state: ""}}
		l.found[pane] = e
	}
	fresh := codexFindRetry
	if a.Agent == "opencode" {
		if fresh = ocFindRetry; e.f.state == chatStOK {
			fresh = ocFindFresh
		}
	} else if e.f.state == chatStOK {
		fresh = 24 * time.Hour // a trava é a prova; mudou, muda a chave
	}
	if e.key == key && now.Sub(e.at) < fresh {
		f := e.f
		l.mu.Unlock()
		return f
	}
	old := e.f
	if !wait && e.busy {
		l.mu.Unlock()
		return old
	}
	e.busy = true
	l.mu.Unlock()
	look := func() chatFound {
		f := l.look(a, title)
		l.mu.Lock()
		e.key, e.at, e.f, e.busy = key, l.deps.now(), f, false
		l.mu.Unlock()
		return f
	}
	if wait {
		return look()
	}
	go look()
	return old
}

func (l *chatLive) look(a chatLiveAgent, title string) chatFound {
	if a.Other {
		return chatFound{state: chatStAmbiguous}
	}
	if a.Agent == "codex" {
		return codexCurrent(a, l.deps.glob, func(p string) (string, bool, bool) {
			l.mu.Lock()
			sub, ok := l.heads[p]
			l.mu.Unlock()
			if ok {
				return "", sub, true
			}
			id, sub, ok := codexRolloutHead(p)
			if ok {
				l.mu.Lock()
				l.heads[p] = sub
				l.mu.Unlock()
			}
			return id, sub, ok
		})
	}
	_, home, ok := ocTitleOf(title)
	if !ok {
		return chatFound{state: chatStAmbiguous}
	}
	r, err := l.deps.ask(a.Side, a.Distro)(ocReq{Op: "find", Title: title, Dir: a.Cwd, Arg: a.Arg})
	switch {
	case err != nil || r.Err == "leitura":
		return chatFound{state: chatStError}
	case ocSessionRe.MatchString(r.Found):
		return chatFound{session: r.Found, state: chatStOK}
	case r.Err == "sem_banco" || home:
		return chatFound{state: chatStNoFile} // tela inicial: a conversa nasce na primeira mensagem
	}
	return chatFound{state: chatStAmbiguous}
}

// record: o registro deste terminal quando o agente dele é o Codex ou o OpenCode. Um Claude
// que se registrou aqui depois da última leitura dos processos vale mais (a pessoa trocou de
// agente); a próxima leitura desempata.
func (l *chatLive) record(pane int, claude agentRecord, has, wait bool) (agentRecord, bool) {
	a, at, ok := l.agent(pane)
	if !ok || (has && claude.At > at.Unix()) {
		return agentRecord{}, false
	}
	f := l.find(pane, a, wait)
	return agentRecord{Agent: a.Agent, SessionID: f.session, Pane: pane, Cwd: a.Cwd, Side: a.Side, At: a.Start,
		distro: a.Distro, path: f.path, state: f.state, proc: a.key()}, true
}
