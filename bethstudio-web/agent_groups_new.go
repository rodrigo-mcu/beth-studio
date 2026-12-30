package main

// agent_groups_new.go — "Abrir um agente novo" dentro de um grupo: um terminal novo, na pasta
// escolhida, com o Claude já no grupo (pergunta 41, aprovada em 2026-12-30).
//
//	GET  /api/agent-groups/novo?grupo=G   onde abrir: lados, pastas sugeridas e quais Claudes
//	POST /api/agent-groups/novo           {group, place, cwd, name, claude} -> {pane, id, name}
//
// O agente entra no grupo pelo TERMINAL aberto aqui, nunca por pasta ou nome: o lugar dele é um
// pendente como o de quem é aberto pela ponte (agent_groups_pending.go), mas sem Opener, e vira
// membro com o mesmo id quando o gancho registra a conversa naquele terminal. Se o Claude não
// sobe, o pendente sai e a tela diz por quê (groupLost).
//
// A pasta vai como argumento ao host e nunca entra no comando; o nome só entra entre aspas.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	// groupNewLate: sem Claude no terminal depois disto, o lugar é desfeito
	groupNewLate = 2 * time.Minute
	// groupNewBlind: idem, quando a leitura dos processos não está respondendo
	groupNewBlind = 5 * time.Minute
	// groupLostKeep: por quanto tempo a tela ainda conta que um agente não subiu
	groupLostKeep = 15 * time.Minute
	groupNewDirs  = 6
	groupProfile  = "perfil:"
)

// groupClaudeBin: o programa digitado. Trocado só na compilação de teste (-ldflags -X), porque o
// terminal usa o PATH do Windows e `claude` abriria o de verdade.
var groupClaudeBin = "claude"

type groupClaude struct {
	ID    string `json:"id"` // "" = claude | claude-studio | perfil:<pasta>
	Label string `json:"label"`
	dir   string // o perfil ("" = o padrão)
}

// groupNewPlace: um lado em que dá para abrir o agente.
type groupNewPlace struct {
	ID      string        `json:"id"` // windows | wsl:<distro> | local
	Label   string        `json:"label"`
	Side    string        `json:"side"` // windows | wsl | local
	Distro  string        `json:"distro,omitempty"`
	Folder  string        `json:"folder"`
	Folders []string      `json:"folders"`
	Claudes []groupClaude `json:"claudes"`
	Claude  string        `json:"claude"`
}

type groupNewReq struct{ Group, Place, Cwd, Name, Claude string }

type groupNewDeps struct {
	sides func(ctx context.Context) []cstSide
	gate  wslReady
	spawn func(ctx context.Context, side, distro, cwd string) (pane int, shell string, err error)
	live  func(pane int) bool
	name  func(pane int, name string)
	typed func(pane int, line string) error
	kill  func(pane int)
	async func(f func())
	sleep func(d time.Duration)
}

func (h *hub) groupNewDeps() groupNewDeps {
	return groupNewDeps{
		sides: cstSides, gate: h.wslGate, spawn: h.ponteCmdSpawn,
		live: func(pane int) bool { return settings.liveHas([]int{pane}) },
		name: func(pane int, name string) { _, _ = settings.setPaneNames([]int{pane}, name) },
		typed: func(pane int, line string) error {
			// o shell novo ainda está subindo (perfil do PowerShell, login do bash)
			time.Sleep(1200 * time.Millisecond)
			return h.typeLine(pane, line)
		},
		kill: func(pane int) {
			if h.bridge != nil {
				lifeLog(fmt.Sprintf("grupos: encerrar o terminal #%d, aberto agora e ainda vazio: o agente novo não pôde entrar no grupo", pane))
				_ = h.bridge.write(map[string]any{"op": "kill", "pane_id": pane})
			}
		},
		async: func(f func()) { go f() },
		sleep: time.Sleep,
	}
}

// --- onde abrir -----------------------------------------------------------------

func memberPlace(m groupMember) string {
	switch {
	case m.Kind == "wsl":
		return "wsl:" + m.Distro
	case runtime.GOOS == "windows":
		return "windows"
	}
	return "local"
}

// groupMost: o valor mais comum; no empate, o que aparece primeiro.
func groupMost(l []string) string {
	n, best := map[string]int{}, ""
	for _, v := range l {
		n[v]++
	}
	for i, v := range l {
		if i == 0 || n[v] > n[best] {
			best = v
		}
	}
	return best
}

func sameProfile(a, b string) bool {
	norm := func(p string) string { return strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/") }
	a, b = norm(a), norm(b)
	return a == b || (!strings.HasPrefix(a, "/") && strings.EqualFold(a, b))
}

// groupClaudes: os Claudes deste lado: o de sempre, o claude-studio (se o comando é o do Studio) e
// os outros perfis com login. ms: os agentes do grupo neste lado. O WSL parado não é ligado.
func groupClaudes(ctx context.Context, s cstSide, ms []groupMember) []groupClaude {
	out := []groupClaude{{Label: "claude"}}
	add := func(c groupClaude) {
		if c.dir != "" && !slices.ContainsFunc(out, func(x groupClaude) bool { return sameProfile(x.dir, c.dir) }) {
			out = append(out, c)
		}
	}
	profile := func(dir string) {
		if dir = claudeProfileDir(dir); dir != "" {
			add(groupClaude{groupProfile + dir, strings.TrimPrefix(groupLabel("", dir), "."), dir})
		}
	}
	if s.Running && s.Err == "" && s.fs != nil {
		if st, err := s.fs.command(ctx); err == nil && st == "ours" {
			add(groupClaude{cstCommandName, cstCommandName, s.dir()})
		}
		home := s.Home
		if s.Kind == "wsl" {
			home = `\\wsl.localhost\` + s.Distro + strings.ReplaceAll(s.Home, "/", `\`)
		}
		for _, p := range aaClaudeProfiles(home, "") {
			switch {
			case p.Default:
			case s.Kind == "wsl":
				profile(wslLinuxCwd(p.Dir))
			default:
				profile(p.Dir)
			}
		}
	}
	for _, m := range ms {
		profile(m.Profile)
	}
	return out
}

func sideMembers(g agentGroup, place string) []groupMember {
	return slices.DeleteFunc(slices.Clone(g.Members), func(m groupMember) bool { return memberPlace(m) != place })
}

// groupNewPlaces: onde dá para abrir, e o lado sugerido (o da maioria do grupo).
func groupNewPlaces(ctx context.Context, d groupNewDeps, g agentGroup, open []paneSpec) ([]groupNewPlace, string) {
	out := []groupNewPlace{}
	for _, s := range d.sides(ctx) {
		if s.Kind == "wsl" && !distroRe.MatchString(s.Distro) {
			continue
		}
		p := groupNewPlace{ID: s.ID, Label: s.Label, Side: s.Kind, Distro: s.Distro, Folders: []string{}}
		ms := sideMembers(g, s.ID)
		var dirs, claudes []string
		show := map[string]string{} // a pasta como foi escrita primeiro
		for _, m := range ms {
			k := ponteCwdKey(m.Cwd)
			if k == "" {
				continue
			}
			if show[k] == "" {
				show[k] = m.Cwd
			}
			dirs = append(dirs, k)
		}
		if len(dirs) > 0 {
			p.Folder = show[groupMost(dirs)]
			p.Folders = append(p.Folders, p.Folder)
		}
		for _, k := range dirs {
			if !slices.Contains(p.Folders, show[k]) {
				p.Folders = append(p.Folders, show[k])
			}
		}
		for _, x := range open { // as dos terminais abertos
			if dir, err := url.PathUnescape(x.Cwd); err == nil { // o host manda file://…, com %20
				x.Cwd = dir
			}
			if k := ponteCwdKey(x.Cwd); k != "" && x.Tool == nil && memberPlace(groupMember{Kind: x.Kind, Distro: x.Distro}) == s.ID && show[k] == "" {
				show[k] = x.Cwd
				p.Folders = append(p.Folders, x.Cwd)
			}
		}
		p.Folders = p.Folders[:min(len(p.Folders), groupNewDirs)]
		p.Claudes = groupClaudes(ctx, s, ms)
		for _, m := range ms {
			at := slices.IndexFunc(p.Claudes, func(c groupClaude) bool { return sameProfile(c.dir, m.Profile) })
			claudes = append(claudes, p.Claudes[max(at, 0)].ID)
		}
		p.Claude = groupMost(claudes)
		out = append(out, p)
	}
	var at []string
	for _, m := range g.Members {
		if id := memberPlace(m); slices.ContainsFunc(out, func(p groupNewPlace) bool { return p.ID == id }) {
			at = append(at, id)
		}
	}
	best := groupMost(at)
	if best == "" && len(out) > 0 {
		best = out[0].ID
	}
	return out, best
}

// --- abrir ----------------------------------------------------------------------

// groupNewDir confere a pasta antes de abrir qualquer coisa. No WSL, liga a distro se preciso.
func groupNewDir(ctx context.Context, gate wslReady, side cstSide, cwd string) (string, error) {
	cwd = strings.TrimSpace(cwd)
	switch {
	case cwd == "":
		return "", errors.New("escolha a pasta")
	case len(cwd) > 1024 || strings.ContainsFunc(cwd, unicode.IsControl):
		return "", errors.New("pasta inválida")
	}
	if distro := side.Distro; side.Kind == "wsl" {
		if d := wslDistroFromUNC(cwd); d != "" && !strings.EqualFold(d, distro) {
			return "", fmt.Errorf("esta pasta é do WSL %s, não do %s", d, distro)
		}
		lin := wslLinuxCwd(cwd)
		if lin == "" {
			return "", errors.New("no WSL a pasta é um caminho Linux (/home/..., /mnt/c/...)")
		}
		lin = path.Clean(lin)
		if gate == nil {
			return "", errors.New("sem WSL neste PC")
		}
		if err := gate.Ensure(ctx, distro); err != nil {
			return "", fmt.Errorf("o WSL não respondeu: %s", oneLine(err.Error()))
		}
		// recém-ligado, o que é montado (/mnt/...) pode demorar a aparecer
		look := gate.WaitDir
		if side.Running {
			look = gate.DirExists
		}
		if !look(ctx, distro, lin) {
			return "", fmt.Errorf("a pasta não existe no WSL: %s", lin)
		}
		return lin, nil
	}
	if side.Kind == "windows" {
		w := windowsCwd(cwd)
		if w == "" {
			return "", errors.New(`no Windows a pasta começa com a unidade (C:\...)`)
		}
		cwd = w
	} else if !filepath.IsAbs(cwd) {
		return "", errors.New("escreva o caminho inteiro da pasta")
	}
	cwd = filepath.Clean(cwd)
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		return "", fmt.Errorf("a pasta não existe: %s", cwd)
	}
	return cwd, nil
}

// groupNewName: o nome do agente em uma linha; vazio = o da pasta.
func groupNewName(name, cwd string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, name)), " ")
	if name == "" {
		name = groupLabel("", cwd)
	}
	if r := []rune(name); len(r) > agNameMax {
		name = strings.TrimSpace(string(r[:agNameMax]))
	}
	return name
}

// groupLaunchLine: a linha digitada no shell novo. O nome vai na variável da ponte e, quando dá
// para escrevê-lo como argumento sem risco, também no --name (fica na conversa e volta com ela).
func groupLaunchLine(shell string, c groupClaude, name string) string {
	kind := "wsl" // sintaxe POSIX: WSL, Mac e Linux
	if shell == "pwsh" || shell == "powershell" || shell == "cmd" {
		kind = shell
	}
	cmd := groupClaudeBin
	if c.ID == cstCommandName {
		cmd = cstCommandName
	}
	if q, ok := nameArg(kind, name); ok {
		cmd += " --name " + q
	}
	if strings.HasPrefix(c.ID, groupProfile) {
		cmd = withClaudeProfile(cmd, kind, c.dir)
	}
	return agentLaunchLine(shell, cmd, name)
}

// openNewAgent abre o terminal e guarda o lugar do agente no grupo. Volta com o terminal aberto; o
// Claude sobe depois, e a tela acompanha pelo pendente.
func openNewAgent(ctx context.Context, store *groupStore, d groupNewDeps, r groupNewReq) (pane int, id, name string, err error) {
	data := store.Snapshot()
	g := data.group(r.Group)
	if g == nil {
		return -1, "", "", errGroupGone
	}
	var side *cstSide
	for _, s := range d.sides(ctx) {
		if s.ID == r.Place {
			side = &s
		}
	}
	if side == nil || (side.Kind == "wsl" && !distroRe.MatchString(side.Distro)) {
		return -1, "", "", errors.New("escolha onde abrir")
	}
	if settings.hostID() == "" {
		return -1, "", "", errors.New("o Studio ainda não reconheceu o host dos terminais. Tente de novo em alguns segundos")
	}
	list := groupClaudes(ctx, *side, sideMembers(*g, side.ID)) // só o que o próprio Studio achou
	at := slices.IndexFunc(list, func(c groupClaude) bool { return c.ID == r.Claude })
	if at < 0 {
		return -1, "", "", errors.New("este Claude não está mais disponível. Escolha outro")
	}
	cwd, err := groupNewDir(ctx, d.gate, *side, r.Cwd)
	if err != nil {
		return -1, "", "", err
	}
	name = groupNewName(r.Name, cwd)
	spawnSide := side.Kind
	if spawnSide == "local" {
		spawnSide = "windows" // fora do Windows, ponteCmdSpawn usa o shell do sistema
	}
	m := groupMember{Agent: "claude", Name: name, Side: spawnSide, Distro: side.Distro, Cwd: cwd, Pane: -1}
	if id, err = store.ReserveNew(r.Group, m); err != nil {
		return -1, "", "", err
	}
	pane, shell, err := d.spawn(ctx, spawnSide, side.Distro, cwd)
	if err != nil {
		store.Release(id)
		return -1, "", "", fmt.Errorf("o terminal não abriu: %s", oneLine(err.Error()))
	}
	m.Host, m.Pane, m.Kind, m.ShellID = settings.hostID(), pane, shell, shell
	if spawnSide == "wsl" {
		m.Kind, m.ShellID = "wsl", "wsl.default"
	}
	if err = store.Bind(id, m); err != nil { // sem isto gravado o agente nasceria fora do grupo
		store.Release(id)
		d.kill(pane)
		return -1, "", "", fmt.Errorf("o agente não pôde entrar no grupo, e por isso não foi aberto: %w", err)
	}
	for i := 0; i < 40 && !d.live(pane); i++ { // o nome só fica em terminal que já está na lista
		d.sleep(200 * time.Millisecond)
	}
	d.name(pane, name)
	line := groupLaunchLine(shell, list[at], name)
	d.async(func() {
		if err := d.typed(pane, line); err != nil {
			store.lose(id, "Não consegui digitar o comando no terminal. Ele continua aberto.")
		}
	})
	return pane, id, name, nil
}

// --- o lugar guardado --------------------------------------------------------------

// ReserveNew guarda o lugar de um agente que a pessoa vai abrir (Opener vazio).
func (s *groupStore) ReserveNew(group string, m groupMember) (string, error) {
	id := groupNewID("n")
	return id, s.mutate(func(d *agentGroupsData) error {
		g := d.group(group)
		if g == nil {
			return errGroupGone
		}
		if len(g.Members)+len(g.Pending) >= agMaxMembers {
			return fmt.Errorf("limite de %d agentes por grupo", agMaxMembers)
		}
		g.Pending = append(g.Pending, groupPending{ID: id, At: s.clock().UnixMilli(), Member: m})
		return nil
	})
}

// groupLost: um agente aberto pela pessoa que não entrou no grupo. Só em memória.
type groupLost struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Pane  int    `json:"pane"` // -1 = o terminal não existe mais
	group string
	host  string
	at    time.Time
}

// lose desfaz o lugar guardado e deixa o motivo para a tela.
func (s *groupStore) lose(id, why string) {
	var l groupLost
	err := s.mutate(func(d *agentGroupsData) error {
		g, p, ok := d.takePending(id)
		if !ok {
			return errMemberGone // já entrou, ou o grupo foi apagado
		}
		l = groupLost{ID: id, Text: fmt.Sprintf("“%s” não entrou no grupo. %s", p.Member.Name, why), Pane: p.Member.Pane, group: g.ID, host: p.Member.Host, at: s.clock()}
		return nil
	})
	if err != nil {
		return
	}
	s.logPane("GRUPO o agente novo nao entrou no grupo pane=%d", l.Pane)
	s.mu.Lock()
	s.lost = append(s.lost, l)
	s.mu.Unlock()
}

// Lost: os agentes novos deste grupo que não subiram há pouco. live: o terminal ainda existe?
func (s *groupStore) Lost(group, host string, live func(pane int) bool) []groupLost {
	now := s.clock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lost = slices.DeleteFunc(s.lost, func(l groupLost) bool { return now.Sub(l.at) >= groupLostKeep })
	var out []groupLost
	for _, l := range s.lost {
		if l.group != group {
			continue
		}
		if l.host != host || !live(l.Pane) {
			l.Pane = -1
		}
		out = append(out, l)
	}
	return out
}

// newLate: por que desistir deste agente novo ("" = ainda espera). Com o Claude vivo no terminal
// não há prazo: ele pode estar com uma pergunta na tela (confiar na pasta, entrar na conta).
func (p groupPending) newLate(in groupFollowIn, now, opened time.Time) string {
	age := now.Sub(time.UnixMilli(p.At))
	if age < groupNewLate {
		return ""
	}
	if in.Agent != nil {
		agent, at := in.Agent(p.Member.Pane)
		if agent == "claude" {
			return ""
		}
		// o Studio que acabou de abrir ainda não leu os processos
		if now.Sub(at) > time.Minute && min(age, now.Sub(opened)) < groupNewBlind {
			return ""
		}
	}
	return "O Claude não apareceu no terminal. Veja lá o que aconteceu."
}
