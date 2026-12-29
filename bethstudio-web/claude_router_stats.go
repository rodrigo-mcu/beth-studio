package main

// claude_router_stats.go — as medidas do Router: uma linha JSON por tentativa, sem conteúdo da
// conversa, sem chave e sem token, em <dados>/claude-studio-router/medidas-AAAA-MM-DD.NN.jsonl.
// O proxy grava; o Studio lê (a seção mostra o resumo; o painel da etapa 3 lerá as linhas).

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	rtrDirName    = "claude-studio-router"
	rtrStatsDays  = 31
	rtrStatsFile  = 8 << 20
	rtrStatsTotal = 64 << 20
	// resposta curta demais distorce o tok/s
	rtrMinTokens = 20
	rtrMinGenMS  = 300
)

// Por que uma tentativa falhou. Os de cstClassify (sem_credito, recusada, modelo, limite,
// servidor, formato) e mais estes.
const (
	rtrWhyNet    = "rede"      // não conectou, ou caiu antes da resposta
	rtrWhyCut    = "cortada"   // a resposta parou no meio
	rtrWhyCancel = "cancelada" // o Claude desistiu; não conta como falha
	rtrWhyNobody = "ninguem"   // nenhum provedor tem o modelo, ou o que tem está sem chave
)

// rtrRow: uma tentativa. Tempos em ms.
type rtrRow struct {
	At       int64  `json:"at"` // início, ms desde 1970
	Provider string `json:"provider,omitempty"`
	Logical  string `json:"logical,omitempty"`
	Asked    string `json:"asked"`
	Used     string `json:"used,omitempty"`
	Session  string `json:"session,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Class    string `json:"class,omitempty"` // main, subagent, workflow, compaction, auxiliary
	Kind     string `json:"kind"`            // messages | count
	Stream   bool   `json:"stream,omitempty"`
	Status   int    `json:"status,omitempty"`
	Why      string `json:"why,omitempty"` // vazio = deu certo
	// Try: a ordem desta tentativa no pedido (vazio = a primeira). Um pedido = uma linha sem ela.
	Try int `json:"try,omitempty"`
	// Switched: nesta tentativa a conversa saiu de From, pelo motivo FromWhy: um dos de cima, ou
	// voltou (o preferido se recuperou) ou escolha (a pessoa mudou a prioridade).
	Switched bool   `json:"switched"`
	From     string `json:"from,omitempty"`
	FromWhy  string `json:"from_why,omitempty"`
	// Other: o modelo que respondeu no lugar do pedido, quando ninguém mais tinha o pedido
	Other  string `json:"other,omitempty"`
	First  int64  `json:"first_ms,omitempty"`
	Gen    int64  `json:"gen_ms,omitempty"` // do primeiro ao último pedaço de conteúdo
	Total  int64  `json:"total_ms"`
	In     int64  `json:"in,omitempty"`
	CacheR int64  `json:"cache_read,omitempty"`
	CacheW int64  `json:"cache_write,omitempty"`
	Out    int64  `json:"out,omitempty"`
}

type rtrStats struct {
	dir string
	mu  sync.Mutex
	day string
	n   int
}

var rtrStatsRe = regexp.MustCompile(`^medidas-(\d{4}-\d{2}-\d{2})\.\d{2}\.jsonl$`)

func rtrStatsFiles(dir string) []string {
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		if e.Type().IsRegular() && rtrStatsRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (s *rtrStats) add(r rtrRow) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	day := time.UnixMilli(r.At).Format("2006-01-02")
	if day != s.day {
		s.day, s.n = day, 0
		s.prune(time.UnixMilli(r.At))
	}
	name := ""
	for ; s.n < 100; s.n++ {
		name = filepath.Join(s.dir, "medidas-"+day+"."+string([]byte{byte('0' + s.n/10), byte('0' + s.n%10)})+".jsonl")
		if st, err := os.Stat(name); err != nil || st.Size() < rtrStatsFile {
			break
		}
		s.prune(time.UnixMilli(r.At))
	}
	if s.n == 100 {
		return
	}
	if os.MkdirAll(s.dir, 0o700) != nil {
		return
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n')) // uma escrita só: a versão antiga pode estar terminando
	_ = f.Close()
}

// prune apaga o que passou da idade e, do mais antigo para o novo, o que passa do tamanho.
func (s *rtrStats) prune(now time.Time) {
	names := rtrStatsFiles(s.dir)
	limit := "medidas-" + now.AddDate(0, 0, -rtrStatsDays).Format("2006-01-02")
	size := make([]int64, len(names))
	var total int64
	for i, n := range names {
		if st, err := os.Stat(filepath.Join(s.dir, n)); err == nil {
			size[i] = st.Size()
			total += size[i]
		}
	}
	for i, n := range names {
		if n < limit || total > rtrStatsTotal {
			if os.Remove(filepath.Join(s.dir, n)) == nil {
				total -= size[i]
			}
		}
	}
}

// --- o resumo da seção ----------------------------------------------------------------------

// rtrSum: um provedor num período. As medianas vêm com o número de amostras.
type rtrSum struct {
	Requests int     `json:"requests"`
	Failures int     `json:"failures"`
	First    int64   `json:"first_ms"`
	FirstN   int     `json:"first_n"`
	Tps      float64 `json:"tps"`
	TpsN     int     `json:"tps_n"`
	// LastFail: a última falha do período
	LastFail string `json:"last_fail,omitempty"`
	LastAt   int64  `json:"last_at,omitempty"`

	first, tps []float64
}

func (s *rtrSum) add(r rtrRow) {
	if r.Why == rtrWhyCancel {
		return
	}
	s.Requests++
	if r.Why != "" {
		s.Failures++
		if r.At >= s.LastAt {
			s.LastFail, s.LastAt = r.Why, r.At
		}
		return
	}
	if r.First > 0 {
		s.first = append(s.first, float64(r.First))
	}
	if r.Out >= rtrMinTokens && r.Gen >= rtrMinGenMS {
		s.tps = append(s.tps, float64(r.Out)*1000/float64(r.Gen))
	}
}

func rtrMedian(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	if n := len(v); n%2 == 0 {
		return (v[n/2-1] + v[n/2]) / 2
	}
	return v[len(v)/2]
}

func (s *rtrSum) close() {
	s.First, s.FirstN = int64(rtrMedian(s.first)), len(s.first)
	s.Tps, s.TpsN = rtrMedian(s.tps), len(s.tps)
	s.first, s.tps = nil, nil
}

type rtrPeriods struct {
	Today rtrSum `json:"today"`
	Week  rtrSum `json:"week"`
}

// rtrSummary: hoje e os últimos 7 dias, por provedor.
func rtrSummary(dir string, now time.Time) map[string]*rtrPeriods {
	out := map[string]*rtrPeriods{}
	today := now.Format("2006-01-02")
	from := now.AddDate(0, 0, -6).Format("2006-01-02")
	for _, n := range rtrStatsFiles(dir) {
		day := rtrStatsRe.FindStringSubmatch(n)[1]
		if day < from || day > today {
			continue
		}
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(nil, 64<<10)
		for sc.Scan() {
			var r rtrRow
			if json.Unmarshal(sc.Bytes(), &r) != nil || r.Provider == "" || r.Kind != "messages" {
				continue
			}
			p := out[r.Provider]
			if p == nil {
				p = &rtrPeriods{}
				out[r.Provider] = p
			}
			p.Week.add(r)
			if day == today {
				p.Today.add(r)
			}
		}
		_ = f.Close()
	}
	for _, p := range out {
		p.Today.close()
		p.Week.close()
	}
	return out
}

var rtrSumCache struct {
	sync.Mutex
	at  time.Time
	dir string
	v   map[string]*rtrPeriods
}

func rtrSummaryCached() map[string]*rtrPeriods {
	rtrSumCache.Lock()
	defer rtrSumCache.Unlock()
	dir := filepath.Join(dataDir(), rtrDirName)
	if rtrSumCache.v == nil || rtrSumCache.dir != dir || time.Since(rtrSumCache.at) > 10*time.Second {
		rtrSumCache.v, rtrSumCache.dir, rtrSumCache.at = rtrSummary(dir, time.Now()), dir, time.Now()
	}
	return rtrSumCache.v
}

// rtrIDText: um identificador que veio num cabeçalho, curto e sem nada estranho.
func rtrIDText(s string) string {
	if len(s) > 80 || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) {
		return ""
	}
	return s
}
