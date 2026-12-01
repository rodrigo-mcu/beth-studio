package main

// diag_log.go — freeze.log (paradas) e events.log (ações, conexões, restauração, erros).
//
// Mesma linha e mesmos limites do lado Rust (upstream-wezterm/wtinator/src/freeze_log.rs):
//
//	2026-12-01 12:50:29.123 pid=7380 host_id=27728@1764600000 studio sessao=a1b2c3d4 TEXTO
//
// A hora é a do fato; quem grava é uma goroutine própria, então disco lento não segura quem
// notou. 512 KB e um arquivo anterior, no máximo 120 linhas por minuto por arquivo (o resto
// é contado). Só nomes fixos, ids, contagens e tempos: nunca conteúdo de terminal, teclas,
// linhas de comando, títulos, caminhos nem segredos.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	diagLogMax       = 512 << 10
	diagLogPerMinute = 120
	diagStamp        = "2006-01-02 15:04:05.000"
	// diagSessionEnv leva a sessão à ponte (só a ela: não chega aos terminais).
	diagSessionEnv = "BETHSTUDIO_SESSION"
)

// studioSession: identifica esta execução do Studio em todos os logs.
var studioSession = func() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()

// curHostID: o host de agora ("pid@hora"), sem ler arquivo a cada linha.
var curHostID atomic.Value

func noteHostID(id string) {
	if id != "" {
		curHostID.Store(id)
	}
}

func hostIDText() string {
	if v, ok := curHostID.Load().(string); ok {
		return v
	}
	return "-"
}

type diagLine struct {
	at   time.Time
	text string
}

type diagLog struct {
	file string
	dir  func() string

	once    sync.Once
	queue   chan diagLine
	lost    atomic.Int64
	pending atomic.Int64 // linhas ainda não gravadas
	recent  []time.Time
	dropped int64
}

var (
	freezeLog = &diagLog{file: "freeze.log", dir: dataDir}
	eventsLog = &diagLog{file: "events.log", dir: dataDir}
)

func diagHead(at time.Time, role string) string {
	return fmt.Sprintf("%s pid=%d host_id=%s %s sessao=%s ", at.Format(diagStamp), os.Getpid(), hostIDText(), role, studioSession)
}

// note nunca bloqueia.
func (l *diagLog) note(role, format string, args ...any) {
	l.once.Do(func() {
		l.queue = make(chan diagLine, 256)
		go l.run()
	})
	now := time.Now()
	x := diagLine{now, diagHead(now, role) + oneLine(fmt.Sprintf(format, args...)) + "\n"}
	l.pending.Add(1)
	select {
	case l.queue <- x:
	default:
		l.pending.Add(-1)
		l.lost.Add(1)
	}
}

// flush espera o que já foi pedido ir para o disco (saída do Studio e testes).
func (l *diagLog) flush(max time.Duration) {
	for end := time.Now().Add(max); l.pending.Load() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
}

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 600 {
		s = string(r[:600]) + "…"
	}
	return s
}

func (l *diagLog) run() {
	for first := range l.queue {
		lines := []diagLine{first}
		for more := true; more; {
			select {
			case x := <-l.queue:
				lines = append(lines, x)
			default:
				more = false
			}
		}
		l.append(l.limit(lines, l.lost.Swap(0)))
		l.pending.Add(-int64(len(lines)))
	}
}

// limit: o que cabe no teto por minuto; o resto vira uma contagem.
func (l *diagLog) limit(lines []diagLine, lost int64) string {
	l.dropped += lost
	var b strings.Builder
	for _, x := range lines {
		for len(l.recent) > 0 && x.at.Sub(l.recent[0]) > time.Minute {
			l.recent = l.recent[1:]
		}
		if len(l.recent) >= diagLogPerMinute {
			l.dropped++
			continue
		}
		l.recent = append(l.recent, x.at)
		if l.dropped > 0 {
			fmt.Fprintf(&b, "%sSUPRIMIDAS linhas=%d\n", diagHead(x.at, "studio"), l.dropped)
			l.dropped = 0
		}
		b.WriteString(x.text)
	}
	return b.String()
}

func (l *diagLog) append(text string) {
	dir := l.dir()
	if dir == "" || text == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, l.file)
	if st, err := os.Stat(p); err == nil && st.Size() > diagLogMax {
		old := strings.TrimSuffix(p, ".log") + ".1.log"
		_ = os.Remove(old)
		if os.Rename(p, old) != nil && st.Size() > 4*diagLogMax {
			return // a troca não funciona: não cresce para sempre
		}
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(text)
}

// --- mensagens de erro -------------------------------------------------------

var redactRules = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile("\"[^\"]*\"|`[^`]*`|«[^»]*»|“[^”]*”|'[^']*'"), "<texto>"},
	{regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`), "<url>"},
	{regexp.MustCompile(`\\\\[^\s:]+`), "<caminho>"},
	// até ": " ou o fim: um caminho do Windows pode ter espaço
	{regexp.MustCompile(`(?i)\b[a-z]:[\\/].*?(: |$)`), "<caminho>$1"},
	{regexp.MustCompile(`(^|[\s(=:])[~.]*/[^\s:,)]+`), "$1<caminho>"},
	{regexp.MustCompile(`(?i)\b(authorization|bearer|token|senha|password|passwd|pwd|secret|api[_-]?key)\b\s*[:=]?\s*\S+`), "<oculto>"},
	{regexp.MustCompile(`\S+@\S+`), "<endereco>"},
	{regexp.MustCompile(`[A-Za-z0-9+/_=-]{20,}`), "<oculto>"},
}

// redactText: texto de erro sem o que ele cita (textos entre aspas, caminhos, endereços e
// sequências longas). Uma linha, até 200 caracteres.
func redactText(s string) string {
	s = oneLine(s)
	for _, r := range redactRules {
		s = r.re.ReplaceAllString(s, r.to)
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// --- agrupar repetições ------------------------------------------------------

// actions: ações do usuário e conexões. saveErrors: falhas de leitura e gravação.
var (
	actions    = newGrouper(5*time.Second, func(s string) { eventsLog.note("studio", "%s", s) })
	saveErrors = newGrouper(time.Minute, func(s string) { eventsLog.note("studio", "%s", s) })
)

// noteFileError: falha de leitura ou gravação de um arquivo do Studio; só o nome dele.
func noteFileError(what, path string, err error) {
	name := filepath.Base(path)
	saveErrors.add(what+name, fmt.Sprintf("ERRO %s arquivo=%s erro=%s", what, name, redactText(fileErrText(err))), 0)
}

// fileErrText: o motivo, sem o caminho que o Go põe na frente.
func fileErrText(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Op + ": " + pe.Err.Error()
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Op + ": " + le.Err.Error()
	}
	return err.Error()
}

// grouper junta repetições da mesma ação (resize contínuo, colagens seguidas) numa linha
// só: a primeira sai na hora; as seguintes, com a contagem, quando a janela acaba.
type grouper struct {
	window time.Duration
	out    func(text string)

	mu   sync.Mutex
	open map[string]*groupState
}

type groupState struct {
	n     int
	bytes int
	last  string
}

func newGrouper(window time.Duration, out func(string)) *grouper {
	return &grouper{window: window, out: out, open: map[string]*groupState{}}
}

// add: key agrupa, text é a linha, bytes soma (0 = não se aplica).
func (g *grouper) add(key, text string, bytes int) {
	g.mu.Lock()
	if st := g.open[key]; st != nil {
		st.n++
		st.bytes += bytes
		st.last = text
		g.mu.Unlock()
		return
	}
	if len(g.open) >= 256 {
		g.mu.Unlock()
		return
	}
	g.open[key] = &groupState{}
	g.mu.Unlock()
	g.out(text)
	time.AfterFunc(g.window, func() {
		g.mu.Lock()
		st := g.open[key]
		delete(g.open, key)
		g.mu.Unlock()
		if st == nil || st.n == 0 {
			return
		}
		sum := ""
		if st.bytes > 0 {
			sum = fmt.Sprintf(" bytes_somados=%d", st.bytes)
		}
		g.out(fmt.Sprintf("%s repetiu=%d em_s=%d%s", st.last, st.n, int(g.window.Seconds()), sum))
	})
}
