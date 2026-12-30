package main

// ponte_comanda.go — a ponte que abre e comanda agentes (o lado do Studio).
// Desenho: docs/superpowers/specs/2026-12-10-ponte-comanda-agentes-design.md.
//
// Um agente (pelo servidor MCP ou pelo CLI da ponte) pede ao Studio para abrir
// outro agente num terminal novo, ler a tela dele, escrever nele, esperar ele
// ficar pronto e fechá-lo. Desligado por padrão. Ler, escrever e esperar valem
// só para agentes que o chamador abriu (a menos que o usuário libere
// "qualquer agente"); fechar vale só para esses, sempre. Este arquivo é o
// coordenador, sem nada do hub; ponte_comanda_wire.go liga ao Studio.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ponteCmdMaxPerOwner = 4
	ponteCmdMaxText     = 20_000
	ponteCmdMaxLines    = 400
	ponteCmdDefLines    = 40
	ponteCmdMaxScreen   = 64 << 10
	// ponteCmdGrace: um terminal recém-aberto pode ainda não estar na lista.
	ponteCmdGrace = 30 * time.Second
	// ponteCmdFreshReady: logo depois de colar um texto, "pronto" só vale
	// depois de ver "rodando" ou passado este tempo (o pronto de antes do prompt).
	ponteCmdFreshReady = 20 * time.Second
	ponteCmdStudio     = "studio"
)

// ponteCmdTools: as ferramentas que a ponte abre e o comando de cada uma.
var ponteCmdTools = map[string]string{
	"claude":   "claude",
	"codex":    "codex",
	"cursor":   "cursor-agent",
	"gemini":   "gemini",
	"opencode": "opencode",
	"grok":     "grok",
}

var ponteCmdNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// ponteCaller: quem pede. ID = id na ponte ("studio" = a pessoa, pela tela).
type ponteCaller struct {
	ID   string
	Name string
	Pane int // -1 = não sabe
	Side string
}

// ponteChild: um agente aberto pela ponte.
type ponteChild struct {
	Pane      int    `json:"pane"`
	Owner     string `json:"-"`
	OwnerName string `json:"owner_name"`
	OwnerPane int    `json:"-"`
	Name      string `json:"name"`
	Tool      string `json:"tool"`
	Cwd       string `json:"cwd"`
	Side      string `json:"side"`
	Depth     int    `json:"depth"`
	At        int64  `json:"at"`
	// sentAt: quando o último texto foi colado; sawRunning: viu "rodando" depois
	sentAt     time.Time
	sawRunning bool
}

type ponteOpenReq struct {
	Tool   string
	Cwd    string
	Prompt string
	Name   string
	Side   string // windows | wsl ("" = pela pasta)
	Distro string
}

type ponteCmdDeps struct {
	now      func() time.Time
	settings func() PonteSettings
	// spawn abre um terminal no lado/pasta e devolve o número dele
	spawn func(ctx context.Context, side, distro, cwd string) (pane int, shell string, err error)
	// typeLine digita uma linha no shell e Enter
	typeLine func(pane int, line string) error
	// waitAgent espera o processo do agente aparecer no terminal
	waitAgent func(ctx context.Context, pane int, tool string) error
	// paste cola o texto (bracketed paste) e dá Enter
	paste func(pane int, text string) error
	// renamed: o texto colado era um /rename (nil = ninguém quer saber)
	renamed func(pane int, name string)
	screen  func(pane int) (string, error)
	// phase: running | waiting | ready | "" (não sabe)
	phase func(pane int) string
	// alive: o terminal ainda existe
	alive func(pane int) bool
	// agentAt: o agente reconhecido no terminal ("" = nenhum)
	agentAt func(pane int) string
	kill    func(pane int) error
	// barred: um grupo de ponte fechada separa o chamador do agente deste terminal
	// (ponte_grupos.go). nil = nunca
	barred func(cl ponteCaller, pane int) bool
	// seat: quem pede é de um grupo de ponte fechada? Guarda o lugar do agente novo no mesmo
	// grupo, antes de abrir o terminal (agent_groups_pending.go); nil = não é, abre como sempre
	seat func(cl ponteCaller, tool, name string) (*ponteCmdSeat, error)
	logf func(format string, args ...any)
	// async roda o resto da abertura em segundo plano (testes: síncrono)
	async func(f func())
	// agentPatience: quanto a abertura espera o agente antes de responder
	agentPatience time.Duration
}

// ponteCmdSeat: o lugar guardado no grupo para o agente que vai abrir.
type ponteCmdSeat struct {
	// bind: o terminal abriu; chamado antes de digitar qualquer coisa nele
	bind   func(pane int, shell, side, distro, cwd string) error
	cancel func()
	// joined: a conversa dele já é conhecida e está no grupo?
	joined func() bool
}

func (s *ponteCmdSeat) note() string {
	switch {
	case s == nil:
		return ""
	case s.joined():
		return ". Ele está no seu grupo, coordenado por você"
	}
	return ". Ele entra no seu grupo assim que a conversa dele for registrada; até lá ninguém fala com ele pela ponte, mas você já pode ler a tela dele e escrever nele"
}

type ponteCmdCoord struct {
	mu       sync.Mutex
	d        ponteCmdDeps
	children map[int]*ponteChild
	seq      int
}

var (
	errPonteCmdOff     = errors.New("abrir e comandar agentes está desligado (Configurações > Ponte de agentes > Abrir e comandar agentes)")
	errPonteCmdNotMine = errors.New("este agente não foi aberto por você pela ponte; só o usuário pode liberar comandar qualquer agente (Configurações > Ponte de agentes)")
	errPonteCmdGroup   = errors.New("o usuário deixou a ponte de alguns agentes só dentro do grupo deles, e isso separa você desse agente. Nada foi feito; avise o usuário e não tente por outro caminho")
	errPonteCmdUnknown = errors.New("não achei esse agente: use o número do terminal que ponte_abrir_agente devolveu, ou o nome dado ao abrir")
)

func newPonteCmdCoord(d ponteCmdDeps) *ponteCmdCoord {
	if d.logf == nil {
		d.logf = func(string, ...any) {}
	}
	if d.async == nil {
		d.async = func(f func()) { go f() }
	}
	if d.agentPatience <= 0 {
		d.agentPatience = 40 * time.Second
	}
	return &ponteCmdCoord{d: d, children: map[int]*ponteChild{}}
}

func (c *ponteCmdCoord) on() bool { return c.d.settings().Comandar }

// pruneLocked: tira os terminais que não existem mais (fora do tempo de graça).
func (c *ponteCmdCoord) pruneLocked(now time.Time) {
	for p, ch := range c.children {
		if now.Sub(time.UnixMilli(ch.At)) < ponteCmdGrace {
			continue
		}
		if !c.d.alive(p) {
			delete(c.children, p)
		}
	}
}

// owns: o chamador abriu este agente? (mesmo id na ponte, ou o mesmo terminal)
func (ch *ponteChild) ownedBy(cl ponteCaller) bool {
	if cl.ID != "" && ch.Owner == cl.ID {
		return true
	}
	return cl.ID != ponteCmdStudio && ch.Owner != ponteCmdStudio && cl.Pane >= 0 && ch.OwnerPane == cl.Pane
}

// parentOfLocked: o agente aberto que é o próprio chamador (pelo terminal ou
// pelo nome na ponte: "N" ou "N 2").
func (c *ponteCmdCoord) parentOfLocked(cl ponteCaller) *ponteChild {
	if cl.ID == ponteCmdStudio {
		return nil
	}
	if cl.Pane >= 0 {
		if ch := c.children[cl.Pane]; ch != nil {
			return ch
		}
	}
	n := strings.ToLower(strings.TrimSpace(cl.Name))
	if n == "" {
		return nil
	}
	for _, ch := range c.children {
		cn := strings.ToLower(ch.Name)
		if n == cn || strings.HasPrefix(n, cn+" ") {
			return ch
		}
	}
	return nil
}

func ponteCmdCommand(tool string) (string, bool) {
	cmd, ok := ponteCmdTools[strings.ToLower(strings.TrimSpace(tool))]
	return cmd, ok
}

// ponteCmdLaunchLine: a linha digitada no shell novo. Tira as variáveis do
// Claude (uma sessão aberta de dentro de outra não grava a conversa) e põe o
// nome na ponte.
func ponteCmdLaunchLine(shell, tool, name string) string {
	cmd, _ := ponteCmdCommand(tool)
	return agentLaunchLine(shell, cmd, name)
}

var psQuoteRe = regexp.MustCompile(`['‘’‚‛]`)

// psSingle: texto entre aspas simples no PowerShell, que aceita também as curvas como aspas.
func psSingle(s string) string {
	return "'" + psQuoteRe.ReplaceAllString(s, "$0$0") + "'"
}

// agentLaunchLine: ponteCmdLaunchLine com qualquer comando e qualquer nome de uma linha.
func agentLaunchLine(shell, cmd, name string) string {
	switch {
	case shell == "pwsh" || shell == "powershell":
		return "Remove-Item Env:CLAUDECODE,Env:CLAUDE_CODE_CHILD_SESSION,Env:CLAUDE_CODE_SESSION_ID -ErrorAction Ignore; $env:BETHSTUDIO_PONTE_NOME=" + psSingle(name) + "; " + cmd
	case shell == "cmd":
		if _, ok := nameArg("cmd", name); !ok {
			name = ""
		}
		return "set CLAUDECODE=& set CLAUDE_CODE_CHILD_SESSION=& set CLAUDE_CODE_SESSION_ID=& set BETHSTUDIO_PONTE_NOME=" + name + "& " + cmd
	default: // bash, zsh (WSL, Git Bash, Mac)
		return "env -u CLAUDECODE -u CLAUDE_CODE_CHILD_SESSION -u CLAUDE_CODE_SESSION_ID BETHSTUDIO_PONTE_NOME=" + shSingleQuote(name) +
			" WSLENV=\"${WSLENV:+$WSLENV:}BETHSTUDIO_PONTE_NOME\" " + cmd
	}
}

// ponteCmdSide: o lado pela pasta (Linux = WSL) e a pasta validada.
func ponteCmdSide(side, cwd string) (string, string, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "", "", errors.New("informe a pasta")
	}
	if len(cwd) > 1024 || strings.ContainsAny(cwd, "\x00\r\n'\"`$") {
		return "", "", errors.New("pasta inválida")
	}
	if side == "" {
		if strings.HasPrefix(cwd, "/") || strings.HasPrefix(cwd, "~") {
			side = "wsl"
		} else {
			side = "windows"
		}
	}
	switch side {
	case "wsl":
		if !strings.HasPrefix(cwd, "/") && !strings.HasPrefix(cwd, "~") {
			return "", "", errors.New("no WSL a pasta é um caminho Linux (/home/..., /mnt/c/...)")
		}
	case "windows":
		w := windowsCwd(cwd)
		if w == "" {
			if strings.HasPrefix(cwd, "/") {
				return side, cwd, nil // Mac/Linux: caminho local
			}
			return "", "", errors.New(`no Windows a pasta começa com a unidade (C:\...)`)
		}
		cwd = w
	default:
		return "", "", errors.New("lado inválido (windows ou wsl)")
	}
	return side, cwd, nil
}

func ponteFolderShort(p string) string {
	b := ponteFolderBase(p)
	if b == "" {
		return "?"
	}
	return b
}

// Open abre um agente. Responde quando o agente aparece (ou depois de
// agentPatience: aí o prompt é colado em segundo plano quando ele aparecer).
func (c *ponteCmdCoord) Open(ctx context.Context, cl ponteCaller, r ponteOpenReq) (ponteChild, string, error) {
	if !c.on() {
		return ponteChild{}, "", errPonteCmdOff
	}
	tool := strings.ToLower(strings.TrimSpace(r.Tool))
	if _, ok := ponteCmdCommand(tool); !ok {
		return ponteChild{}, "", fmt.Errorf("ferramenta desconhecida %q (use claude, codex, cursor, gemini, opencode ou grok)", r.Tool)
	}
	side, cwd, err := ponteCmdSide(strings.ToLower(strings.TrimSpace(r.Side)), r.Cwd)
	if err != nil {
		return ponteChild{}, "", err
	}
	if utf8.RuneCountInString(r.Prompt) > ponteCmdMaxText || strings.ContainsRune(r.Prompt, 0) {
		return ponteChild{}, "", fmt.Errorf("prompt de até %d caracteres", ponteCmdMaxText)
	}
	name := strings.TrimSpace(r.Name)
	if name != "" && !ponteCmdNameRe.MatchString(name) {
		return ponteChild{}, "", errors.New("nome: até 40 letras, números, '.', '_' ou '-' (sem espaço)")
	}
	now := c.d.now()
	c.mu.Lock()
	c.pruneLocked(now)
	n := 0
	for _, ch := range c.children {
		if ch.ownedBy(cl) {
			n++
		}
	}
	if n >= ponteCmdMaxPerOwner {
		c.mu.Unlock()
		c.d.logf("PONTE_CMD op=abrir dono=%s resultado=recusado motivo=limite", cl.ID)
		return ponteChild{}, "", fmt.Errorf("você já tem %d agentes abertos pela ponte (o máximo); feche um com ponte_fechar_agente", n)
	}
	depth := 1
	if p := c.parentOfLocked(cl); p != nil {
		depth = p.Depth + 1
	}
	maxDepth := 1
	if c.d.settings().ComandarEncadear {
		maxDepth = 2
	}
	if depth > maxDepth {
		c.mu.Unlock()
		c.d.logf("PONTE_CMD op=abrir dono=%s resultado=recusado motivo=profundidade nivel=%d", cl.ID, depth)
		return ponteChild{}, "", errors.New("um agente aberto pela ponte não abre outro (o usuário pode liberar um nível a mais em Configurações > Ponte de agentes)")
	}
	c.seq++
	if name == "" {
		name = fmt.Sprintf("%s-%d", tool, c.seq)
	}
	c.mu.Unlock()

	var seat *ponteCmdSeat
	if c.d.seat != nil && cl.ID != ponteCmdStudio {
		if seat, err = c.d.seat(cl, tool, name); err != nil {
			c.d.logf("PONTE_CMD op=abrir dono=%s ferramenta=%s resultado=recusado motivo=grupo", cl.ID, tool)
			return ponteChild{}, "", err
		}
	}
	pane, shell, err := c.d.spawn(ctx, side, r.Distro, cwd)
	if err != nil {
		if seat != nil {
			seat.cancel()
		}
		c.d.logf("PONTE_CMD op=abrir dono=%s ferramenta=%s pasta=%s resultado=falhou motivo=%s", cl.ID, tool, ponteFolderShort(cwd), redactText(err.Error()))
		return ponteChild{}, "", fmt.Errorf("não abri o terminal: %v", err)
	}
	if seat != nil {
		if err := seat.bind(pane, shell, side, r.Distro, cwd); err != nil {
			// sem isto gravado o agente nasceria fora do grupo; o terminal ainda está vazio
			seat.cancel()
			c.d.logf("PONTE_CMD op=abrir dono=%s terminal=%d resultado=falhou motivo=grupo", cl.ID, pane)
			if kerr := c.d.kill(pane); kerr != nil {
				return ponteChild{}, "", fmt.Errorf("abri o terminal #%d, mas não consegui pô-lo no seu grupo (%v) nem fechá-lo (%v); nada foi digitado nele", pane, err, kerr)
			}
			return ponteChild{}, "", fmt.Errorf("não consegui pôr o agente novo no seu grupo, e por isso não o abri: %v", err)
		}
	}
	ownerName := cl.Name
	if cl.ID == ponteCmdStudio {
		ownerName = "você"
	}
	ch := &ponteChild{Pane: pane, Owner: cl.ID, OwnerName: ownerName, OwnerPane: cl.Pane, Name: name, Tool: tool, Cwd: cwd, Side: side,
		Depth: depth, At: c.d.now().UnixMilli()}
	c.mu.Lock()
	c.children[pane] = ch
	c.mu.Unlock()
	c.d.logf("PONTE_CMD op=abrir dono=%s terminal=%d ferramenta=%s pasta=%s nivel=%d resultado=aberto", cl.ID, pane, tool, ponteFolderShort(cwd), depth)
	if err := c.d.typeLine(pane, ponteCmdLaunchLine(shell, tool, name)); err != nil {
		return *ch, "", fmt.Errorf("abri o terminal #%d, mas não consegui iniciar o agente: %v", pane, err)
	}
	prompt := r.Prompt
	done := make(chan error, 1)
	c.d.async(func() {
		wctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := c.d.waitAgent(wctx, pane, tool)
		if err == nil && strings.TrimSpace(prompt) != "" {
			if err = c.d.paste(pane, prompt); err == nil && cl.ID != ponteCmdStudio {
				c.noteRename(pane, prompt)
			}
			c.markSent(pane)
		}
		if err != nil {
			c.d.logf("PONTE_CMD op=prompt terminal=%d resultado=falhou motivo=%s", pane, redactText(err.Error()))
		}
		done <- err
	})
	t := time.NewTimer(c.d.agentPatience)
	defer t.Stop()
	select {
	case err := <-done:
		if err != nil {
			return *ch, "", fmt.Errorf("abri o terminal #%d, mas o agente não apareceu: %v", pane, err)
		}
		if strings.TrimSpace(prompt) == "" {
			return *ch, "O agente está aberto, sem prompt inicial" + seat.note(), nil
		}
		return *ch, "O agente está aberto e recebeu o prompt" + seat.note(), nil
	case <-t.C:
		return *ch, "O terminal está aberto; o agente ainda está subindo e o prompt vai quando ele aparecer" + seat.note(), nil
	case <-ctx.Done():
		return *ch, "O terminal está aberto; o prompt vai quando o agente aparecer" + seat.note(), nil
	}
}

var ponteCmdRenameRe = regexp.MustCompile(`^\s*/rename[ \t]+(\S[^\r\n]*)`)

// noteRename: um agente deu nome à sessão de outro; esse nome não é da pessoa (session_names.go).
func (c *ponteCmdCoord) noteRename(pane int, text string) {
	if m := ponteCmdRenameRe.FindStringSubmatch(text); m != nil && c.d.renamed != nil {
		c.d.renamed(pane, m[1])
	}
}

func (c *ponteCmdCoord) markSent(pane int) {
	c.mu.Lock()
	if ch := c.children[pane]; ch != nil {
		ch.sentAt = c.d.now()
		ch.sawRunning = false
	}
	c.mu.Unlock()
}

func (c *ponteCmdCoord) barred(cl ponteCaller, pane int) bool {
	return c.d.barred != nil && cl.ID != ponteCmdStudio && c.d.barred(cl, pane)
}

// target acha o agente pedido e confere a permissão e os grupos. Fechar o que se abriu não
// é conversa: os grupos não impedem.
func (c *ponteCmdCoord) target(cl ponteCaller, ref string, close bool) (int, *ponteChild, error) {
	pane, ch, err := c.owned(cl, ref, close)
	if err == nil && !close && c.barred(cl, pane) {
		c.d.logf("PONTE_CMD op=comandar dono=%s terminal=%d resultado=recusado motivo=grupo", cl.ID, pane)
		return 0, nil, errPonteCmdGroup
	}
	return pane, ch, err
}

// owned acha o agente pedido (número do terminal ou nome) e confere a permissão.
// close=true: só o que o chamador abriu, sempre.
func (c *ponteCmdCoord) owned(cl ponteCaller, ref string, close bool) (pane int, ch *ponteChild, err error) {
	if !c.on() {
		return 0, nil, errPonteCmdOff
	}
	ref = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ref), "#"))
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(c.d.now())
	if n, perr := strconv.Atoi(ref); perr == nil {
		pane = n
		ch = c.children[n]
	} else if ref != "" {
		low := strings.ToLower(ref)
		for p, x := range c.children {
			if strings.ToLower(x.Name) == low && x.ownedBy(cl) {
				pane, ch = p, x
				break
			}
		}
		if ch == nil {
			return 0, nil, errPonteCmdUnknown
		}
	} else {
		return 0, nil, errPonteCmdUnknown
	}
	if ch != nil && ch.ownedBy(cl) {
		return pane, ch, nil
	}
	if close || !c.d.settings().ComandarQualquer {
		c.d.logf("PONTE_CMD op=%s dono=%s terminal=%d resultado=recusado motivo=nao_e_dele", ponteCmdOpName(close), cl.ID, pane)
		return 0, nil, errPonteCmdNotMine
	}
	// "qualquer agente": só terminal que existe e tem agente
	if !c.d.alive(pane) || c.d.agentAt(pane) == "" {
		return 0, nil, errPonteCmdUnknown
	}
	return pane, nil, nil
}

func ponteCmdOpName(close bool) string {
	if close {
		return "fechar"
	}
	return "comandar"
}

// Screen: as últimas linhas da tela do agente.
func (c *ponteCmdCoord) Screen(cl ponteCaller, ref string, lines int) (int, string, error) {
	pane, _, err := c.target(cl, ref, false)
	if err != nil {
		return 0, "", err
	}
	if lines <= 0 {
		lines = ponteCmdDefLines
	}
	if lines > ponteCmdMaxLines {
		lines = ponteCmdMaxLines
	}
	txt, err := c.d.screen(pane)
	if err != nil {
		c.d.logf("PONTE_CMD op=ler_tela dono=%s terminal=%d resultado=falhou", cl.ID, pane)
		return pane, "", err
	}
	c.d.logf("PONTE_CMD op=ler_tela dono=%s terminal=%d linhas=%d resultado=ok", cl.ID, pane, lines)
	return pane, ponteLastLines(txt, lines), nil
}

// ponteLastLines: as últimas n linhas, sem as linhas vazias do fim.
func ponteLastLines(s string, n int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	ls := strings.Split(s, "\n")
	for i := range ls {
		ls[i] = strings.TrimRight(ls[i], " \t\r")
	}
	for len(ls) > 0 && ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	out := strings.Join(ls, "\n")
	if len(out) > ponteCmdMaxScreen {
		out = out[len(out)-ponteCmdMaxScreen:]
	}
	return out
}

// Write cola um texto e Enter no terminal do agente.
func (c *ponteCmdCoord) Write(cl ponteCaller, ref, text string) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 0, errors.New("texto vazio")
	}
	if utf8.RuneCountInString(text) > ponteCmdMaxText || strings.ContainsRune(text, 0) {
		return 0, fmt.Errorf("texto de até %d caracteres", ponteCmdMaxText)
	}
	pane, _, err := c.target(cl, ref, false)
	if err != nil {
		return 0, err
	}
	if err := c.d.paste(pane, text); err != nil {
		c.d.logf("PONTE_CMD op=escrever dono=%s terminal=%d resultado=falhou", cl.ID, pane)
		return pane, err
	}
	if cl.ID != ponteCmdStudio {
		c.noteRename(pane, text)
	}
	c.markSent(pane)
	c.d.logf("PONTE_CMD op=escrever dono=%s terminal=%d tamanho=%d resultado=ok", cl.ID, pane, len(text))
	return pane, nil
}

// Wait espera até `max` o agente ficar pronto ou esperando a pessoa. done=false
// = ainda rodando (o cliente chama de novo até o prazo dele).
func (c *ponteCmdCoord) Wait(ctx context.Context, cl ponteCaller, ref string, max time.Duration) (pane int, phase string, done bool, err error) {
	pane, _, err = c.target(cl, ref, false)
	if err != nil {
		return 0, "", false, err
	}
	deadline := time.Now().Add(max) // relógio real: o prazo da chamada HTTP
	for {
		phase = c.d.phase(pane)
		if !c.d.alive(pane) && c.d.now().Sub(c.childAt(pane)) > ponteCmdGrace {
			return pane, "fechado", true, nil
		}
		ok := false
		c.mu.Lock()
		ch := c.children[pane]
		switch phase {
		case "running":
			if ch != nil {
				ch.sawRunning = true
			}
		case "waiting":
			ok = true
		case "ready":
			ok = ch == nil || ch.sentAt.IsZero() || ch.sawRunning || c.d.now().Sub(ch.sentAt) >= ponteCmdFreshReady
		}
		c.mu.Unlock()
		if ok {
			return pane, phase, true, nil
		}
		if !time.Now().Before(deadline) {
			return pane, phase, false, nil
		}
		select {
		case <-ctx.Done():
			return pane, phase, false, nil
		case <-time.After(ponteCmdPoll):
		}
	}
}

// ponteCmdPoll: intervalo da espera (testes encurtam).
var ponteCmdPoll = 1500 * time.Millisecond

func (c *ponteCmdCoord) childAt(pane int) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.children[pane]; ch != nil {
		return time.UnixMilli(ch.At)
	}
	return time.Time{}
}

// Close encerra o terminal de um agente que o chamador abriu.
func (c *ponteCmdCoord) Close(cl ponteCaller, ref string) (int, error) {
	pane, ch, err := c.target(cl, ref, true)
	if err != nil {
		return 0, err
	}
	if ch == nil {
		return 0, errPonteCmdNotMine
	}
	if err := c.d.kill(pane); err != nil {
		c.d.logf("PONTE_CMD op=fechar dono=%s terminal=%d resultado=falhou", cl.ID, pane)
		return pane, err
	}
	c.mu.Lock()
	delete(c.children, pane)
	c.mu.Unlock()
	c.d.logf("PONTE_CMD op=fechar dono=%s terminal=%d resultado=fechado", cl.ID, pane)
	return pane, nil
}

// List: os agentes abertos pela ponte (para a tela e para quem chama).
func (c *ponteCmdCoord) List(cl *ponteCaller) []ponteChild {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(c.d.now())
	out := []ponteChild{}
	for _, ch := range c.children {
		if cl != nil && !ch.ownedBy(*cl) {
			continue
		}
		out = append(out, *ch)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pane < out[j].Pane })
	return out
}

// Label: "aberto por X" do terminal ("" = não foi aberto pela ponte). Não
// confere se o terminal existe (a lista que chama já é a dos que existem).
func (c *ponteCmdCoord) Label(pane int) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.children[pane]; ch != nil {
		return ch.OwnerName
	}
	return ""
}
