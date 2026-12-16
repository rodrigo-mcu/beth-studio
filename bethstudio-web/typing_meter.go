package main

// Medição da digitação (opcional, desligada por padrão; Configurações ›
// Terminais › Desempenho). A página liga e, a cada minuto, manda o resumo
// dela (tecla → tela desenhada, tarefas longas, quem despejava). O Go junta o
// que mediu do lado dele e grava um bloco legível em
// %APPDATA%\bethstudio\typing-latency.log.
//
// Do lado do Go, por tecla (op "send"):
//   - entrada: da mensagem lida do WebSocket até a linha escrita na ponte;
//   - ida e volta: da linha escrita até a próxima tela daquele terminal vinda
//     da ponte (ponte + host + programa);
//   - saída: dessa tela até ela ser escrita no socket da página, e quantas
//     mensagens esperavam na fila da página (len(c.out)) quando ela entrou.
//
// E, no período, quanto cada terminal mandou de tela (bytes e telas).
// Nunca grava texto de terminal: só números e ids.
//
// Desligada, custa um atomic.Load por tecla e por tela.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// a página reenvia a cada minuto; sem notícia dela, desliga sozinho
	typingMeterLease = 3 * time.Minute
	// tecla sem tela nova depois disso: não conta (senha, seta no fim da linha)
	typingEchoGiveUp = 3 * time.Second
	typingMaxSamples = 20000
	typingLogMax     = 1 << 20
)

type typingMeter struct {
	until atomic.Int64 // unix nano; 0 = desligada

	mu       sync.Mutex
	since    time.Time
	pending  map[int]time.Time
	inMs     []float64
	rtMs     []float64
	outMs    []float64
	noEcho   int
	queueMax int
	bytes    map[int]int64
	screens  map[int]int
	last     string
}

var typing = &typingMeter{}

// echoMark: a tela de eco de uma tecla, na fila de um cliente. O escritor do
// socket reconhece a mesma fatia (mesmo ponteiro) e mede a saída.
type echoMark struct {
	ptr   *byte
	at    time.Time
	queue int
}

func (t *typingMeter) active() bool {
	u := t.until.Load()
	return u != 0 && time.Now().UnixNano() < u
}

func (t *typingMeter) setOn(on bool, now time.Time) {
	if !on {
		t.until.Store(0)
		t.mu.Lock()
		t.resetLocked(now)
		t.mu.Unlock()
		return
	}
	if !t.active() {
		t.mu.Lock()
		t.resetLocked(now)
		t.mu.Unlock()
	}
	t.until.Store(now.Add(typingMeterLease).UnixNano())
}

func (t *typingMeter) resetLocked(now time.Time) {
	t.since = now
	t.pending = map[int]time.Time{}
	t.inMs, t.rtMs, t.outMs = nil, nil, nil
	t.noEcho, t.queueMax = 0, 0
	t.bytes = map[int]int64{}
	t.screens = map[int]int{}
}

func addSample(s []float64, v float64) []float64 {
	if len(s) >= typingMaxSamples {
		return s
	}
	return append(s, v)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// keyWritten: a tecla de `pane` foi escrita na ponte; `read` = quando a
// mensagem saiu do WebSocket.
func (t *typingMeter) keyWritten(pane int, read, written time.Time) {
	if !t.active() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.resetLocked(written)
	}
	t.inMs = addSample(t.inMs, ms(written.Sub(read)))
	if _, ok := t.pending[pane]; !ok {
		t.pending[pane] = written
	}
}

// screen: uma tela de `pane` chegou da ponte. true = é o eco de uma tecla.
func (t *typingMeter) screen(pane, size int, now time.Time) bool {
	if !t.active() {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.resetLocked(now)
	}
	t.bytes[pane] += int64(size)
	t.screens[pane]++
	at, ok := t.pending[pane]
	if !ok {
		return false
	}
	delete(t.pending, pane)
	t.rtMs = addSample(t.rtMs, ms(now.Sub(at)))
	return true
}

// queued: a tela de eco entrou na fila de um cliente com `n` mensagens à frente.
func (t *typingMeter) queued(n int) {
	t.mu.Lock()
	if n > t.queueMax {
		t.queueMax = n
	}
	t.mu.Unlock()
}

// sentOut: a tela de eco foi escrita no socket da página.
func (t *typingMeter) sentOut(d time.Duration) {
	if !t.active() {
		return
	}
	t.mu.Lock()
	t.outMs = addSample(t.outMs, ms(d))
	t.mu.Unlock()
}

// markEcho: guarda a tela de eco na marca do cliente (só a última conta).
func (c *client) markEcho(msg []byte, at time.Time) {
	if len(msg) == 0 {
		return
	}
	n := len(c.out)
	typing.queued(n)
	c.echo.Store(&echoMark{ptr: &msg[0], at: at, queue: n})
}

// echoWritten: chamada pelo escritor depois de mandar `m` à página.
func (c *client) echoWritten(m []byte) {
	mk := c.echo.Load()
	if mk == nil || len(m) == 0 || &m[0] != mk.ptr {
		return
	}
	if c.echo.CompareAndSwap(mk, nil) {
		typing.sentOut(time.Since(mk.at))
	}
}

// --- resumo ----------------------------------------------------------------

type typingStats struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	Max float64 `json:"max"`
}

func statsOf(v []float64) typingStats {
	if len(v) == 0 {
		return typingStats{}
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	pick := func(q float64) float64 { return s[int(float64(len(s)-1)*q+0.5)] }
	return typingStats{N: len(s), P50: pick(0.5), P95: pick(0.95), Max: s[len(s)-1]}
}

type paneDump struct {
	Pane    int   `json:"pane"`
	Bytes   int64 `json:"bytes"`
	Screens int   `json:"screens"`
}

// typingPageWorst: um dos piores casos medidos na página.
type typingPageWorst struct {
	At     int64      `json:"at"` // ms desde 1970
	Pane   int        `json:"pane"`
	Total  float64    `json:"total"`
	Input  float64    `json:"input"`
	Wait   float64    `json:"wait"`
	Draw   float64    `json:"draw"`
	LongMs float64    `json:"long_ms"`
	Top    []paneDump `json:"top"`
}

// typingPage: o resumo que a página manda.
type typingPage struct {
	WindowS   float64           `json:"window_s"`
	Keys      int               `json:"keys"`
	NoEcho    int               `json:"no_echo"`
	Total     typingStats       `json:"total"`
	Input     typingStats       `json:"input"`
	Wait      typingStats       `json:"wait"`
	Draw      typingStats       `json:"draw"`
	LongCount int               `json:"long_count"`
	LongMs    float64           `json:"long_ms"`
	LongMax   float64           `json:"long_max"`
	Renderer  string            `json:"renderer"`
	Skipped   int               `json:"skipped"`
	Worst     []typingPageWorst `json:"worst"`
}

type typingGo struct {
	Input    typingStats
	Trip     typingStats
	Out      typingStats
	NoEcho   int
	QueueMax int
	Top      []paneDump
	Window   time.Duration
}

// take: o que o Go mediu desde o último resumo, e zera.
func (t *typingMeter) take(now time.Time) typingGo {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending == nil {
		t.resetLocked(now)
	}
	for pane, at := range t.pending {
		if now.Sub(at) >= typingEchoGiveUp {
			delete(t.pending, pane)
			t.noEcho++
		}
	}
	g := typingGo{
		Input: statsOf(t.inMs), Trip: statsOf(t.rtMs), Out: statsOf(t.outMs),
		NoEcho: t.noEcho, QueueMax: t.queueMax, Window: now.Sub(t.since),
	}
	for pane, b := range t.bytes {
		g.Top = append(g.Top, paneDump{Pane: pane, Bytes: b, Screens: t.screens[pane]})
	}
	sort.Slice(g.Top, func(i, j int) bool { return g.Top[i].Bytes > g.Top[j].Bytes })
	if len(g.Top) > 5 {
		g.Top = g.Top[:5]
	}
	pending := t.pending
	t.resetLocked(now)
	t.pending = pending // teclas ainda à espera do eco continuam valendo
	return g
}

func fmtMs(v float64) string {
	switch {
	case v >= 10:
		return fmt.Sprintf("%.0f", v)
	default:
		return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
	}
}

func fmtStats(s typingStats) string {
	if s.N == 0 {
		return "sem amostras"
	}
	return fmt.Sprintf("p50 %s, p95 %s, máx %s ms (%d)", fmtMs(s.P50), fmtMs(s.P95), fmtMs(s.Max), s.N)
}

func fmtBytes(b int64) string {
	switch {
	case b >= 1<<20:
		return strings.Replace(fmt.Sprintf("%.1f MB", float64(b)/(1<<20)), ".", ",", 1)
	case b >= 1<<10:
		return fmt.Sprintf("%d KB", b>>10)
	}
	return fmt.Sprintf("%d B", b)
}

func fmtDumps(d []paneDump, n int) string {
	var parts []string
	for i, p := range d {
		if i >= n || p.Bytes == 0 {
			break
		}
		parts = append(parts, fmt.Sprintf("terminal %d %s (%d telas)", p.Pane, fmtBytes(p.Bytes), p.Screens))
	}
	if len(parts) == 0 {
		return "nenhum"
	}
	return strings.Join(parts, "; ")
}

// typingReport: o bloco legível do período.
func typingReport(now time.Time, p *typingPage, g typingGo) string {
	var b strings.Builder
	win := g.Window.Seconds()
	if p != nil && p.WindowS > 0 {
		win = p.WindowS
	}
	fmt.Fprintf(&b, "%s Medição da digitação (%.0f s)\n", now.Format("2006-01-02 15:04:05"), win)
	if p != nil {
		fmt.Fprintf(&b, "  tecla → tela desenhada: %s\n", fmtStats(p.Total))
		fmt.Fprintf(&b, "    na página até enviar: %s\n", fmtStats(p.Input))
		fmt.Fprintf(&b, "    esperando o eco (rede local + Studio + ponte + host + programa): %s\n", fmtStats(p.Wait))
		fmt.Fprintf(&b, "    eco recebido → desenhado: %s\n", fmtStats(p.Draw))
		fmt.Fprintf(&b, "  teclas: %d (sem tela nova em 3 s: %d)\n", p.Keys, p.NoEcho)
		fmt.Fprintf(&b, "  thread principal da página: %d tarefas longas, %s ms no total, a maior %s ms; desenho: %s\n",
			p.LongCount, fmtMs(p.LongMs), fmtMs(p.LongMax), orDash(p.Renderer))
		if p.Skipped > 0 {
			fmt.Fprintf(&b, "  telas puladas na página (chegou outra antes de desenhar): %d\n", p.Skipped)
		}
	}
	fmt.Fprintf(&b, "  Studio (Go): entrada até a ponte %s\n", fmtStats(g.Input))
	fmt.Fprintf(&b, "    ida e volta na ponte (ponte + host + programa): %s\n", fmtStats(g.Trip))
	fmt.Fprintf(&b, "    eco na fila até o socket da página: %s; fila máx. %d mensagens\n", fmtStats(g.Out), g.QueueMax)
	fmt.Fprintf(&b, "  quem mais mandou tela: %s\n", fmtDumps(g.Top, 5))
	if p != nil && len(p.Worst) > 0 {
		b.WriteString("  piores casos:\n")
		for _, w := range p.Worst {
			when := time.UnixMilli(w.At).Format("15:04:05")
			fmt.Fprintf(&b, "    %s %s ms no terminal %d (enviar %s + eco %s + desenho %s); tarefas longas %s ms; despejando nos 2 s antes: %s\n",
				when, fmtMs(w.Total), w.Pane, fmtMs(w.Input), fmtMs(w.Wait), fmtMs(w.Draw), fmtMs(w.LongMs), fmtDumps(w.Top, 3))
		}
	}
	return b.String()
}

func typingLogPath() string { return filepath.Join(dataDir(), "typing-latency.log") }

func appendTypingLog(text string) {
	path := typingLogPath()
	if st, err := os.Stat(path); err == nil && st.Size() > typingLogMax {
		_ = os.Rename(path, filepath.Join(filepath.Dir(path), "typing-latency.1.log"))
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(text + "\n")
}

// serveTypingMeter: GET = estado e último resumo; POST {on, page} = liga,
// desliga ou entrega o resumo da página (o Go junta o dele e grava).
func serveTypingMeter(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	if r.Method == http.MethodPost {
		var req struct {
			On   bool        `json:"on"`
			Page *typingPage `json:"page"`
		}
		body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err := json.Unmarshal(body, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		was := typing.active()
		typing.setOn(req.On, now)
		if req.On && was && req.Page != nil {
			g := typing.take(now)
			if req.Page.Keys == 0 && g.Input.N == 0 {
				// minuto sem digitar: nada a gravar
				writeJSON(w, http.StatusOK, map[string]any{"on": true, "text": "", "file": typingLogPath()})
				return
			}
			text := typingReport(now, req.Page, g)
			appendTypingLog(text)
			typing.mu.Lock()
			typing.last = text
			typing.mu.Unlock()
		}
	} else if r.Method != http.MethodGet {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	typing.mu.Lock()
	last := typing.last
	typing.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"on": typing.active(), "text": last, "file": typingLogPath()})
}
