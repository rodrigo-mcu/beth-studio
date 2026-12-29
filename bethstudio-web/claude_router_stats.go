package main

// claude_router_stats.go — as medidas do Router: uma linha JSON por tentativa, sem conteúdo da
// conversa, sem chave e sem token, em <dados>/claude-studio-router/medidas-AAAA-MM-DD.NN.jsonl.
// O proxy grava; o Studio lê (claude_router_board.go).

import (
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
	rtrStatsTotal = 256 << 20 // perto de 700 mil linhas: 30 dias de uso pesado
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
	rtrWhyLoop   = "laco"      // o Router pausou o agente que repetia a mesma chamada; nada foi enviado
	rtrWhyFit    = "nao_cabe"  // a conversa não cabe mais no provedor; nada foi enviado (claude_router_fit.go)
)

// rtrRow: uma tentativa. Tempos em ms.
type rtrRow struct {
	At       int64  `json:"at"` // início, ms desde 1970
	Provider string `json:"provider,omitempty"`
	Logical  string `json:"logical,omitempty"`
	Asked    string `json:"asked"`
	Used     string `json:"used,omitempty"`
	// Side: de que lado veio, pelo endereço em que o pedido chegou (rtrServer.side): windows, local,
	// wsl:<distro>, wsl ou windows+wsl. Vazio = medida de antes deste campo.
	Side    string `json:"side,omitempty"`
	Session string `json:"session,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Class   string `json:"class,omitempty"` // main, subagent, workflow, compaction, auxiliary
	Kind    string `json:"kind"`            // messages | count
	Stream  bool   `json:"stream,omitempty"`
	Status  int    `json:"status,omitempty"`
	Why     string `json:"why,omitempty"` // vazio = deu certo
	// Try: a ordem desta tentativa no pedido (vazio = a primeira). Um pedido = uma linha sem ela.
	Try int `json:"try,omitempty"`
	// Switched: nesta tentativa a conversa saiu de From, pelo motivo FromWhy: um dos de cima, ou
	// voltou (o preferido se recuperou) ou escolha (a pessoa mudou a prioridade).
	Switched bool   `json:"switched"`
	From     string `json:"from,omitempty"`
	FromWhy  string `json:"from_why,omitempty"`
	// Other: o modelo que respondeu no lugar do pedido, quando ninguém mais tinha o pedido
	Other string `json:"other,omitempty"`
	// Repeat: quantas vezes a mesma chamada se repetiu, num pedido pausado por isso
	Repeat int `json:"repeat,omitempty"`
	// Est e Limit: o tamanho calculado (tokens) e o limite do provedor, quando o pedido parecia não caber.
	// Com Why = nao_cabe ele não foi enviado; com outro, passou porque a conversa voltou sem encolher
	Est   int64 `json:"est,omitempty"`
	Limit int64 `json:"limit,omitempty"`
	// Thought: a resposta trouxe raciocínio (sem o campo: medida antiga, ou não houve resposta).
	// Think: o ajuste do raciocínio para este servidor (rtrThinkOn e os outros, claude_router_think.go).
	Thought *bool  `json:"thought,omitempty"`
	Think   string `json:"think,omitempty"`
	First   int64  `json:"first_ms,omitempty"`
	Gen     int64  `json:"gen_ms,omitempty"` // do primeiro ao último pedaço de conteúdo
	Total   int64  `json:"total_ms"`
	In      int64  `json:"in,omitempty"`
	CacheR  int64  `json:"cache_read,omitempty"`
	CacheW  int64  `json:"cache_write,omitempty"`
	Out     int64  `json:"out,omitempty"`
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

// rtrIDText: um identificador que veio num cabeçalho, curto e sem nada estranho.
func rtrIDText(s string) string {
	if len(s) > 80 || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }) {
		return ""
	}
	return s
}
