package iachat

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Origens que respondem pelo PROGRAMA OFICIAL da pessoa (Claude Code ou Codex), instalado e logado neste PC
// (decisão do Rodrigo, 2027-01-01). O Studio abre o programa sem modificação, escondido, numa pasta vazia,
// só com a web e os servidores MCP da pessoa (tools.go), e conversa com ele pela entrada e saída padrão. O token do login nunca é lido aqui.
//
// O programa fica aberto enquanto a pessoa está na conversa (medido: a segunda mensagem sai em 0,01 s, contra
// 0,13 s abrindo um por mensagem; e o `codex exec` só entrega a resposta pronta, sem ir aparecendo). Nada é
// gravado por ele: ao voltar depois, o histórico guardado no PC vai junto da primeira mensagem.

// Tipos de origem (Source.Kind).
const (
	KindPlan = "conta"    // conta logada: gasta a cota da assinatura
	KindKey  = "provedor" // provedor do Claude Studio: gasta o saldo ou o plano da pessoa lá
)

const (
	progClaude = "claude"
	progCodex  = "codex"

	maxProcs     = 3 // maxActive respondendo e um de folga
	progOpenWait = 30 * time.Second
)

// Command: como abrir o programa para uma conversa. Env é o ambiente inteiro.
type Command struct {
	Path string
	Args []string
	Env  []string
	Dir  string
	// Ponte: a identidade desta conversa na ponte de agentes. No Claude ela vai em Env; o Codex não repassa o
	// ambiente aos servidores MCP e a recebe pela configuração.
	Ponte string
	// Done é chamado uma vez, quando o programa acabou ou não abriu.
	Done func()
}

// Source: uma origem deste PC. Os modelos vêm do próprio programa ou do cadastro da pessoa.
type Source struct {
	ID      string // não muda entre uma abertura e outra do Studio
	Name    string
	Company string
	Privacy string
	// SiteOnly: Privacy é só o site da empresa; ninguém conferiu a política dela
	SiteOnly bool
	Spend    string // onde a pessoa vê o uso
	Notices  []string
	Kind     string
	Program  string // progClaude | progCodex
	Uses     string // o que a conversa gasta, numa frase
	Why      string // por que não dá para usar agora; "" = dá
	Models   []Model
	// Command recebe o modelo escolhido. Chamado fora das travas do motor.
	Command func(m Model) (Command, error)
}

// progError: por que o programa não respondeu, em palavras.
type progError struct{ code, msg string }

func (e *progError) Error() string { return e.msg }

// ---------------------------------------------------------------- processo

type proc struct {
	in    io.WriteCloser
	lines chan []byte // fecha quando o programa sai
	pid   int
	once  sync.Once
	kill  func()
	gone  chan struct{} // fechado por close
	errs  *tail
}

// ownPIDs: os programas abertos por aqui, para o Studio não os tratar como agentes de um terminal.
var ownPIDs sync.Map

// OwnPID diz se o processo é de uma conversa com IA.
func OwnPID(pid int) bool { _, ok := ownPIDs.Load(pid); return ok }

// tail guarda o começo do que o programa reclamou; só para reconhecer versão antiga, nunca vai para o log.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := 4096 - len(t.b); n > 0 {
		t.b = append(t.b, p[:min(n, len(p))]...)
	}
	return len(p), nil
}

func (t *tail) has(words ...string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.ToLower(string(t.b))
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func startProc(c Command) (p *proc, err error) {
	done := c.Done
	if done == nil {
		done = func() {}
	}
	defer func() {
		if err != nil {
			done()
		}
	}()
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env, cmd.Dir = c.Env, c.Dir
	progHide(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p = &proc{in: in, lines: make(chan []byte, 64), gone: make(chan struct{}), errs: &tail{}}
	cmd.Stderr = p.errs
	cmd.WaitDelay = 2 * time.Second // um neto com a saída aberta não prende o Wait
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	kill, err := progTether(cmd)
	if err != nil { // sem garantia de encerrar depois, não fica aberto
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	p.pid, p.kill = cmd.Process.Pid, kill
	ownPIDs.Store(p.pid, true)
	go func() {
		r := bufio.NewReaderSize(out, 64<<10)
		for {
			b, err := readLine(r)
			if len(b) > 0 {
				select {
				case p.lines <- b:
				case <-p.gone:
				}
			}
			if err != nil {
				break
			}
		}
		_ = cmd.Wait()
		p.close()
		ownPIDs.Delete(p.pid)
		done()
		close(p.lines)
	}()
	return p, nil
}

// readLine: uma linha inteira; maior que o limite, é jogada fora.
func readLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	big := false
	for {
		b, err := r.ReadSlice('\n')
		if big = big || len(out)+len(b) > maxEventBytes; !big {
			out = append(out, b...)
		} else {
			out = nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return out, err
		}
	}
}

func (p *proc) close() {
	p.once.Do(func() {
		close(p.gone)
		_ = p.in.Close()
		p.kill()
	})
}

func (p *proc) alive() bool {
	select {
	case <-p.gone:
		return false
	default:
		return true
	}
}

func (p *proc) send(b []byte) error {
	_, err := p.in.Write(append(b, '\n'))
	return err
}

var errExited = errors.New("o programa fechou")

// next: a próxima linha. Com ctx encerrado, a causa dele.
func (p *proc) next(ctx context.Context) ([]byte, error) {
	select {
	case b, ok := <-p.lines:
		if !ok {
			return nil, errExited
		}
		return b, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// ---------------------------------------------------------------- conversa aberta

// talker: como falar com cada programa.
type talker interface {
	open(ctx context.Context, p *proc) error
	// ask manda a última mensagem e acompanha até o fim. fresh: o programa ainda não viu nada da conversa.
	ask(ctx context.Context, p *proc, hist []turn, fresh bool, to sink) outcome
}

func newTalker(p *Provider, m *Model, c Command) talker {
	if p.src.Program == progCodex {
		return &codexTalker{prov: p, model: *m, dir: c.Dir, ponte: c.Ponte}
	}
	return &claudeTalker{prov: p}
}

type session struct {
	conv, src, model string
	seen             string // soma do que o programa já tem na memória
	busy             bool
	used             time.Time
	p                *proc
	t                talker
	ready            chan struct{}
	err              error // só depois de ready
	// allowed: as ferramentas que a pessoa permitiu até esta conversa fechar. Só na memória, some com o programa.
	allowed sync.Map
}

type pool struct {
	grace, max time.Duration // sem ninguém na conversa; sem mensagem nenhuma
	logf       func(string, ...any)

	mu     sync.Mutex
	list   []*session
	here   map[string]time.Time // conversa -> última vez que o aparelho a leu
	sweeps bool
	closed bool
}

func newPool(grace, max time.Duration, logf func(string, ...any)) *pool {
	return &pool{grace: grace, max: max, logf: logf, here: map[string]time.Time{}}
}

func sumHist(h []turn) string {
	if len(h) == 0 {
		return ""
	}
	s := sha256.New()
	for _, t := range h {
		fmt.Fprintf(s, "%v:%d:%s|", t.user, len(t.text), t.text)
	}
	return hex.EncodeToString(s.Sum(nil))
}

// drop tira da lista e encerra. Com a trava.
func (l *pool) drop(s *session) {
	for i, x := range l.list {
		if x == s {
			l.list = append(l.list[:i:i], l.list[i+1:]...)
			break
		}
	}
	go func() { // abrindo ainda: espera saber o que encerrar
		<-s.ready
		if s.p != nil {
			s.p.close()
		}
	}()
}

// take devolve a conversa aberta que serve, ou abre outra. Com warm, só deixa pronta (nil = não precisa).
func (l *pool) take(conv string, prov *Provider, m *Model, hist []turn, warm bool) (*session, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, false
	}
	before := sumHist(hist[:max(0, len(hist)-1)])
	for _, s := range append([]*session(nil), l.list...) {
		if s.conv != conv {
			continue
		}
		if s.busy || warm {
			return nil, false
		}
		dead := false
		select {
		case <-s.ready:
			dead = s.err != nil || !s.p.alive()
		default:
		}
		if !dead && s.src == prov.ID && s.model == m.ID && (s.seen == "" || s.seen == before) {
			s.busy = true
			return s, s.seen == ""
		}
		l.drop(s)
	}
	for len(l.list) >= maxProcs {
		var old *session
		for _, s := range l.list {
			if !s.busy && (old == nil || s.used.Before(old.used)) {
				old = s
			}
		}
		if old == nil {
			if warm {
				return nil, false
			}
			break // não acontece: no máximo maxActive respondem ao mesmo tempo
		}
		l.drop(old)
	}
	s := &session{conv: conv, src: prov.ID, model: m.ID, busy: !warm, used: time.Now(), ready: make(chan struct{})}
	l.list = append(l.list, s)
	go l.open(s, prov, *m)
	l.sweep()
	return s, true
}

func (l *pool) open(s *session, prov *Provider, m Model) {
	start := time.Now()
	defer close(s.ready)
	c, err := prov.src.Command(m)
	if err == nil {
		s.t = newTalker(prov, &m, c)
		s.p, err = startProc(c)
	}
	if err != nil {
		l.logf("ia: %s não abriu: %v", prov.src.Program, err)
		s.err = &progError{"programa", "O PC não conseguiu abrir o programa de " + prov.Name + "."}
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), progOpenWait)
	defer stop()
	if err := s.t.open(ctx, s.p); err != nil {
		if s.p.errs.has("unknown option", "unexpected argument", "unrecognized") {
			err = &progError{"versao", "A versão do programa de " + prov.Name + " neste PC é antiga. Atualize-o e tente de novo."}
		}
		var pe *progError
		if !errors.As(err, &pe) {
			pe = &progError{"programa", "O programa de " + prov.Name + " não respondeu no PC."}
		}
		s.err = pe
		s.p.close()
		return
	}
	l.logf("ia: %s aberto em %d ms", prov.src.Program, time.Since(start).Milliseconds())
}

// give devolve a conversa. seen "" = não serve mais.
func (l *pool) give(s *session, seen string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s.busy, s.used, s.seen = false, time.Now(), seen
	if seen == "" || l.closed {
		l.drop(s)
	}
	l.sweep()
}

// sweep fecha o que ninguém usa. Roda só enquanto há programa aberto. Com a trava.
func (l *pool) sweep() {
	if l.sweeps || len(l.list) == 0 {
		return
	}
	l.sweeps = true
	time.AfterFunc(max(l.grace/10, time.Millisecond), func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.sweeps = false
		now := time.Now()
		for _, s := range append([]*session(nil), l.list...) {
			last := s.used
			if h := l.here[s.conv]; h.After(last) {
				last = h
			}
			if !s.busy && (now.Sub(last) > l.grace || now.Sub(s.used) > l.max) {
				l.drop(s)
			}
		}
		for c, t := range l.here {
			if now.Sub(t) > l.grace {
				delete(l.here, c)
			}
		}
		l.sweep()
	})
}

// arrive anota que a pessoa está na conversa; true = acabou de entrar.
func (l *pool) arrive(conv string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, was := l.here[conv]
	l.here[conv] = time.Now()
	return !was || time.Since(t) > l.grace
}

// forget fecha o programa de uma conversa ("" = todas). O que está respondendo é encerrado por quem o usa.
func (l *pool) forget(conv string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range append([]*session(nil), l.list...) {
		if !s.busy && (conv == "" || s.conv == conv) {
			l.drop(s)
		}
	}
}

// shut encerra tudo, na hora.
func (l *pool) shut() {
	l.mu.Lock()
	l.closed = true
	all := append([]*session(nil), l.list...)
	l.list = nil
	l.mu.Unlock()
	for _, s := range all {
		<-s.ready
		if s.p != nil {
			s.p.close()
		}
	}
}

func (l *pool) ask(ctx context.Context, conv string, prov *Provider, m *Model, hist []turn, idle time.Duration, to sink) outcome {
	s, fresh := l.take(conv, prov, m, hist, false)
	if s == nil {
		return outcome{state: StFailed, code: "ocupada", msg: "Espere a resposta anterior terminar."}
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		l.give(s, "")
		return cutOutcome(ctx, prov, false, false)
	}
	if s.err != nil {
		var pe *progError
		errors.As(s.err, &pe)
		l.give(s, "")
		return outcome{state: StFailed, code: pe.code, msg: pe.msg}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	watch := &idler{t: time.AfterFunc(idle, func() { cancel(errIdle) }), d: idle}
	defer watch.t.Stop()
	// parar é encerrar o programa: nada continua gerando por trás
	defer context.AfterFunc(ctx, s.p.close)()

	var text strings.Builder
	onText := to.text
	to.text = func(t string) {
		text.WriteString(t)
		onText(t)
	}
	to.ask = func(ctx context.Context, a Ask) (bool, string) {
		if _, ok := s.allowed.Load(a.key); ok && a.Session {
			return true, ""
		}
		d := to.decide(ctx, a)
		watch.t.Reset(watch.d) // quem demorou foi a pessoa
		if d.session {
			s.allowed.Store(a.key, true)
		}
		return d.ok, d.why
	}
	o := s.t.ask(withIdler(ctx, watch), s.p, hist, fresh, to)
	o.sent, o.charge = true, false
	seen := ""
	if o.state == StDone {
		if strings.TrimSpace(text.String()) != "" {
			hist = append(append([]turn(nil), hist...), turn{text: text.String()})
		}
		seen = sumHist(hist)
	}
	l.give(s, seen)
	return o
}

// idler: o prazo sem novidade recomeça a cada linha do programa.
type idler struct {
	t *time.Timer
	d time.Duration
}

type idlerKey struct{}

func withIdler(ctx context.Context, i *idler) context.Context {
	return context.WithValue(ctx, idlerKey{}, i)
}

// line: a próxima linha durante uma resposta.
func (p *proc) line(ctx context.Context) ([]byte, error) {
	b, err := p.next(ctx)
	if i, ok := ctx.Value(idlerKey{}).(*idler); ok && err == nil {
		i.t.Reset(i.d)
	}
	if err != nil && ctx.Err() != nil { // parar fecha o programa: a causa é a parada, não a saída
		err = context.Cause(ctx)
	}
	return b, err
}

// progCut: a resposta acabou sem o aviso de fim.
func progCut(err error, name string, started bool) outcome {
	o := outcome{state: StFailed}
	if started {
		o.state = StInterrupted
	}
	switch {
	case errors.Is(err, errStop), errors.Is(err, errGone):
		o.state = StStopped
	case errors.Is(err, errIdle), errors.Is(err, context.DeadlineExceeded):
		o.code, o.msg = "sem_resposta", name+" parou de responder."
	default:
		o.code, o.msg = "programa", "O programa de "+name+" fechou no PC antes de terminar a resposta."
	}
	return o
}

// untilText: "às 15:00" hoje, "em 03/01, às 15:00" em outro dia.
func untilText(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Format("20060102") == now.Format("20060102") {
		return "às " + t.Format("15:04")
	}
	return "em " + t.Format("02/01") + ", às " + t.Format("15:04")
}

// quota: o que acabou. week: a cota da semana. model: só a deste modelo; os outros da conta continuam.
type quota struct {
	until       time.Time // zero = o programa não disse quando volta
	week, model bool
}

const otherSource = " Para continuar já, escolha outra origem ou outro modelo na lista."

func quotaOutcome(p *Provider, q quota, started bool) outcome {
	o := outcome{state: StFailed, code: "cota", until: q.until}
	if started {
		o.state = StInterrupted
	}
	what := "A cota"
	if q.week {
		what = "A cota da semana"
	}
	if q.model {
		what, o.until = what+" deste modelo", time.Time{} // a origem continua valendo
	}
	o.msg = what + " de " + p.Name + " acabou"
	if q.until.IsZero() {
		o.msg += " por enquanto."
	} else {
		o.msg += ". Volta " + untilText(q.until, time.Now()) + "."
	}
	o.msg += otherSource
	return o
}

var (
	resetsRe     = regexp.MustCompile(`(?i)\bresets\s+(?:([a-z]{3})[a-z]*\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*([ap]m)(?:\s*\(([A-Za-z_/+\-0-9]+)\))?`)
	modelLimitRe = regexp.MustCompile(`(?i)\b(?:opus|sonnet|haiku|fable) limit\b`)
)

// resetsAt: a hora escrita pelo Claude Code, "resets Jan 6, 9pm" ou "resets 3pm (America/Sao_Paulo)". Sem
// fuso, é a do PC. Zero = não entendi.
func resetsAt(s string, now time.Time) time.Time {
	m := resetsRe.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}
	}
	if m[6] != "" {
		// no Windows pode não haver a lista de fusos; o programa escreve o do PC, que é o de now
		if loc, err := time.LoadLocation(m[6]); err == nil {
			now = now.In(loc)
		}
	}
	h, _ := strconv.Atoi(m[3])
	min, _ := strconv.Atoi(m[4])
	if h < 1 || h > 12 || min > 59 {
		return time.Time{}
	}
	if h %= 12; strings.EqualFold(m[5], "pm") {
		h += 12
	}
	if m[1] == "" {
		t := time.Date(now.Year(), now.Month(), now.Day(), h, min, 0, 0, now.Location())
		if t.Before(now) {
			t = t.AddDate(0, 0, 1)
		}
		return t
	}
	mon, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
	day, _ := strconv.Atoi(m[2])
	if err != nil || day < 1 || day > 31 {
		return time.Time{}
	}
	t := time.Date(now.Year(), mon.Month(), day, h, min, 0, 0, now.Location())
	if t.Before(now.AddDate(0, -6, 0)) { // dezembro falando de janeiro
		t = t.AddDate(1, 0, 0)
	}
	return t
}
