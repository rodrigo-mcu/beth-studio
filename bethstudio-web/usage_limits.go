package main

// usage_limits.go — medidor dos limites das contas Claude e Codex (opt-in na
// interface; sem a interface pedindo, nada aqui roda).
//
// Fontes, todas LOCAIS e sem login:
//   - Codex: os eventos token_count de ~/.codex/sessions/**/rollout-*.jsonl
//     trazem rate_limits (primary/secondary: used_percent, window_minutes,
//     resets_at). Leitura só do fim do arquivo mais recente (Windows e WSL por
//     \\wsl.localhost, só distros que já rodam). Dado EXATO, do servidor.
//   - Claude Code: o JSON que o statusline recebe traz rate_limits.five_hour e
//     seven_day (used_percentage, resets_at). Um trecho no statusline grava
//     claude-limits-<conta>.json na pasta de dados; aqui só lemos esse arquivo.
//     Dado EXATO, mas só atualiza quando alguma sessão da conta responde.
//
// Nunca abre credenciais, nunca chama API de fornecedor, nunca copia texto de
// conversa: só números. O events.log recebe só porcentagens.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type ulWin struct {
	UsedPct   float64 `json:"used_pct"`
	WindowMin int     `json:"window_min,omitempty"`
	ResetsAt  int64   `json:"resets_at"`
	// Expired: a janela já renovou desde a última leitura (used_pct vira 0 e o
	// valor novo ainda não foi observado).
	Expired bool `json:"expired,omitempty"`
}

type ulEntry struct {
	Provider string `json:"provider"` // claude | codex
	Account  string `json:"account,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Source   string `json:"source"` // de onde veio, para a dica
	Exact    bool   `json:"exact"`  // false = estimativa
	At       int64  `json:"at"`     // quando o dado foi gerado (unix)
	Short    *ulWin `json:"five_hour,omitempty"`
	Long     *ulWin `json:"week,omitempty"`
}

type ulResp struct {
	Now     int64     `json:"now"`
	Entries []ulEntry `json:"entries"`
	Notes   []string  `json:"notes,omitempty"`
}

// normWindow aplica a matemática da janela: renovada (agora >= resets_at) zera.
func normWindow(w *ulWin, now int64) *ulWin {
	if w == nil {
		return nil
	}
	c := *w
	if c.UsedPct < 0 {
		c.UsedPct = 0
	}
	if c.ResetsAt > 0 && now >= c.ResetsAt {
		c.Expired = true
		c.UsedPct = 0
	}
	return &c
}

// --- Codex ----------------------------------------------------------------------

type codexSample struct {
	At      int64
	Plan    string
	Primary *ulWin
	Second  *ulWin
}

type codexLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string `json:"type"`
		RateLimits *struct {
			PlanType string `json:"plan_type"`
			Primary  *struct {
				Used float64 `json:"used_percent"`
				Win  int     `json:"window_minutes"`
				Rst  int64   `json:"resets_at"`
			} `json:"primary"`
			Secondary *struct {
				Used float64 `json:"used_percent"`
				Win  int     `json:"window_minutes"`
				Rst  int64   `json:"resets_at"`
			} `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

// parseCodexLine lê uma linha de rollout. ok=false: não é token_count com
// rate_limits, ou a linha está truncada.
func parseCodexLine(line []byte) (codexSample, bool) {
	if !bytes.Contains(line, []byte(`"rate_limits"`)) {
		return codexSample{}, false
	}
	var l codexLine
	if json.Unmarshal(line, &l) != nil || l.Payload.Type != "token_count" || l.Payload.RateLimits == nil {
		return codexSample{}, false
	}
	rl := l.Payload.RateLimits
	if rl.Primary == nil && rl.Secondary == nil {
		return codexSample{}, false
	}
	s := codexSample{Plan: rl.PlanType}
	if t, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
		s.At = t.Unix()
	}
	if rl.Primary != nil {
		s.Primary = &ulWin{UsedPct: rl.Primary.Used, WindowMin: rl.Primary.Win, ResetsAt: rl.Primary.Rst}
	}
	if rl.Secondary != nil {
		s.Second = &ulWin{UsedPct: rl.Secondary.Used, WindowMin: rl.Secondary.Win, ResetsAt: rl.Secondary.Rst}
	}
	return s, true
}

// lastCodexSample varre as linhas COMPLETAS de trás para frente e devolve a
// última amostra com rate_limits.
func lastCodexSample(data []byte) (codexSample, bool) {
	lines := bytes.Split(data, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if s, ok := parseCodexLine(bytes.TrimSpace(lines[i])); ok {
			return s, true
		}
	}
	return codexSample{}, false
}

// tailBytes lê até max bytes do fim. Se não começou no zero, descarta a
// primeira linha (cortada no meio).
func tailBytes(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := st.Size() - max
	if off < 0 {
		off = 0
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		} else {
			b = nil
		}
	}
	return b, nil
}

// sample de um arquivo, com cache por (tamanho, mtime): arquivo parado não é relido.
type codexFileKey struct {
	size  int64
	mtime int64
}
type codexFileVal struct {
	key codexFileKey
	s   codexSample
	ok  bool
}

var (
	codexCacheMu sync.Mutex
	codexCache   = map[string]codexFileVal{}
)

const codexTailBytes = 256 << 10

func codexFileSample(path string, st os.FileInfo) (codexSample, bool) {
	k := codexFileKey{st.Size(), st.ModTime().UnixNano()}
	codexCacheMu.Lock()
	if v, ok := codexCache[path]; ok && v.key == k {
		codexCacheMu.Unlock()
		return v.s, v.ok
	}
	codexCacheMu.Unlock()
	b, err := tailBytes(path, codexTailBytes)
	var s codexSample
	ok := false
	if err == nil {
		s, ok = lastCodexSample(b)
	}
	codexCacheMu.Lock()
	if len(codexCache) > 64 {
		codexCache = map[string]codexFileVal{}
	}
	codexCache[path] = codexFileVal{k, s, ok}
	codexCacheMu.Unlock()
	return s, ok
}

// newestRollouts: os n rollouts mais recentes de <root>/sessions/AAAA/MM/DD,
// descendo só os diretórios mais novos (sem varrer o histórico todo).
func newestRollouts(root string, n int) []string {
	type item struct {
		p string
		t int64
	}
	var found []item
	ls := func(dir string) []os.DirEntry {
		es, err := os.ReadDir(dir)
		if err != nil {
			return nil
		}
		sort.Slice(es, func(i, j int) bool { return es[i].Name() > es[j].Name() })
		return es
	}
	base := filepath.Join(root, "sessions")
	days := 0
walk:
	for _, y := range ls(base) {
		if !y.IsDir() {
			continue
		}
		for _, m := range ls(filepath.Join(base, y.Name())) {
			if !m.IsDir() {
				continue
			}
			for _, d := range ls(filepath.Join(base, y.Name(), m.Name())) {
				if !d.IsDir() {
					continue
				}
				dir := filepath.Join(base, y.Name(), m.Name(), d.Name())
				for _, e := range ls(dir) {
					if e.IsDir() || !strings.HasPrefix(e.Name(), "rollout-") || !strings.HasSuffix(e.Name(), ".jsonl") {
						continue
					}
					if info, err := e.Info(); err == nil {
						found = append(found, item{filepath.Join(dir, e.Name()), info.ModTime().UnixNano()})
					}
				}
				days++
				if days >= 3 && len(found) > 0 || days >= 6 {
					break walk
				}
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].t > found[j].t })
	if len(found) > n {
		found = found[:n]
	}
	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.p
	}
	return out
}

// codexRootEntry: a amostra mais recente de uma raiz ~/.codex.
func codexRootEntry(root, where string, now int64) (ulEntry, bool) {
	var best codexSample
	have := false
	for _, p := range newestRollouts(root, 6) {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		s, ok := codexFileSample(p, st)
		if ok && (!have || s.At > best.At) {
			best, have = s, true
		}
	}
	if !have {
		return ulEntry{}, false
	}
	e := ulEntry{Provider: "codex", Plan: best.Plan, Source: "sessões do Codex (" + where + ")", Exact: true, At: best.At}
	for _, w := range []*ulWin{best.Primary, best.Second} {
		if w == nil {
			continue
		}
		n := normWindow(w, now)
		if n.WindowMin >= 1440 {
			e.Long = n
		} else {
			e.Short = n
		}
	}
	return e, true
}

var (
	limitsDistrosMu sync.Mutex
	limitsDistrosAt time.Time
	limitsDistros   []string
)

// limitsRunningDistros: distros rodando, com cache de 2 min (wsl.exe fora do caminho quente).
func limitsRunningDistros(now time.Time) []string {
	limitsDistrosMu.Lock()
	defer limitsDistrosMu.Unlock()
	if now.Sub(limitsDistrosAt) < 2*time.Minute {
		return limitsDistros
	}
	limitsDistros = ponteRunningDistros()
	limitsDistrosAt = now
	return limitsDistros
}

// --- Claude (arquivo gravado pelo statusline) ------------------------------------

type claudeTapFile struct {
	Account  string `json:"account"`
	TS       int64  `json:"ts"`
	FiveHour *struct {
		Used float64 `json:"used_percentage"`
		Rst  int64   `json:"resets_at"`
	} `json:"five_hour"`
	SevenDay *struct {
		Used float64 `json:"used_percentage"`
		Rst  int64   `json:"resets_at"`
	} `json:"seven_day"`
}

func parseClaudeTap(b []byte, now int64) (ulEntry, bool) {
	var f claudeTapFile
	if json.Unmarshal(b, &f) != nil || (f.FiveHour == nil && f.SevenDay == nil) {
		return ulEntry{}, false
	}
	e := ulEntry{Provider: "claude", Account: f.Account, Source: "statusline do Claude Code", Exact: true, At: f.TS}
	if f.FiveHour != nil {
		e.Short = normWindow(&ulWin{UsedPct: f.FiveHour.Used, WindowMin: 300, ResetsAt: f.FiveHour.Rst}, now)
	}
	if f.SevenDay != nil {
		e.Long = normWindow(&ulWin{UsedPct: f.SevenDay.Used, WindowMin: 10080, ResetsAt: f.SevenDay.Rst}, now)
	}
	return e, true
}

func claudeTapEntries(dir string, now int64) []ulEntry {
	files, _ := filepath.Glob(filepath.Join(dir, "claude-limits-*.json"))
	sort.Strings(files)
	var out []ulEntry
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil || len(b) > 4096 {
			continue
		}
		if e, ok := parseClaudeTap(b, now); ok {
			out = append(out, e)
		}
	}
	return out
}

// --- montagem, cache, log ---------------------------------------------------------

func collectLimits(now time.Time) ulResp {
	n := now.Unix()
	r := ulResp{Now: n}
	r.Entries = append(r.Entries, claudeTapEntries(dataDir(), n)...)
	if len(r.Entries) == 0 {
		r.Notes = append(r.Notes, "claude: sem dado — o statusline do Claude Code ainda não gravou (precisa conta Pro/Max e uma resposta na sessão)")
	}
	var best *ulEntry
	pick := func(root, where string) {
		if e, ok := codexRootEntry(root, where, n); ok && (best == nil || e.At > best.At) {
			c := e
			best = &c
		}
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		pick(filepath.Join(h, ".codex"), "Windows")
	}
	for _, d := range limitsRunningDistros(now) {
		if !safeDistroName(d) {
			continue
		}
		homes, _ := filepath.Glob(`\\wsl.localhost\` + d + `\home\*`)
		for _, h := range homes {
			pick(filepath.Join(h, ".codex"), "WSL "+d)
		}
	}
	if best != nil {
		r.Entries = append(r.Entries, *best)
	} else {
		r.Notes = append(r.Notes, "codex: nenhuma sessão com rate_limits encontrada")
	}
	return r
}

var limitsState struct {
	mu     sync.Mutex
	at     time.Time
	resp   ulResp
	bucket map[string]int
}

const limitsTTL = 15 * time.Second

func cachedLimits(now time.Time) ulResp {
	s := &limitsState
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && now.Sub(s.at) < limitsTTL {
		return s.resp
	}
	s.resp = collectLimits(now)
	s.at = now
	if s.bucket == nil {
		s.bucket = map[string]int{}
	}
	for _, e := range s.resp.Entries {
		for _, w := range []struct {
			n string
			w *ulWin
		}{{"5h", e.Short}, {"sem", e.Long}} {
			if w.w == nil {
				continue
			}
			k := e.Provider + "/" + e.Account + "/" + w.n
			b := int(w.w.UsedPct) / 5
			if old, ok := s.bucket[k]; !ok || old != b {
				s.bucket[k] = b
				eventsLog.note("studio", "%s", limitLogLine(e, w.n, w.w))
			}
		}
	}
	return s.resp
}

// limitLogLine: só provedor, janela e porcentagem.
func limitLogLine(e ulEntry, win string, w *ulWin) string {
	acc := ""
	if e.Account != "" {
		acc = "(" + e.Account + ")"
	}
	return fmt.Sprintf("LIMITE %s%s %s=%d%%", e.Provider, acc, win, int(w.UsedPct))
}

func serveUsageLimits(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}
	writeJSON(w, http.StatusOK, cachedLimits(time.Now()))
}
