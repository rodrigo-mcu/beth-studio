package main

// claude_router_board.go — a leitura das medidas: o painel da aba Estatísticas e o último pedido de cada lado:
//
//	GET /api/claude-studio/router/stats?dias=1|7|30&model=<id>&side=<lado> -> rtrBoard
//
// Os arquivos só crescem: cada um é lido uma vez e, depois, só o que foi acrescentado. As linhas
// ficam na memória sem texto (rtrCell) enquanto alguém pergunta; rtrIdle depois da última pergunta
// são soltas. Nada roda sozinho.

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	rtrIdle    = 3 * time.Minute
	rtrReaders = 4 // arquivos lidos ao mesmo tempo
	// Para dizer quem foi melhor: medidas (tempo, velocidade) e tentativas (falhas) de cada um.
	rtrMinSample = 20
	rtrMinTried  = 30
	rtrZ         = 1.96 // 95% de confiança
)

// Os lados que não são um cstSide.ID: a conexão não diz mais do que isto.
const (
	rtrSideWSL = "wsl"         // do WSL, com mais de uma distro ligada ao Router
	rtrSideMix = "windows+wsl" // a rede espelhada do WSL chega pelo mesmo endereço do Windows
)

const (
	rtrFirstTry = 1 << iota // a primeira tentativa: uma por pedido da pessoa
	rtrIsCount              // contagem de tokens: só prova que o lado passa por aqui
	rtrIsOther              // respondeu no lugar de outro modelo
	rtrIsSwitch
)

// rtrCell: uma linha das medidas. Os uint16 são posições em rtrStore.names.
type rtrCell struct {
	at                    int64
	model, asked          uint16 // quem respondeu e o pedido (diferem com rtrIsOther)
	provider, side        uint16
	why, from, fromWhy    uint16
	flags                 uint8
	first                 uint32  // ms; 0 = não medida
	tps                   float32 // 0 = não medida
	in, read, write, sent uint32
}

type rtrStoreFile struct {
	day   string
	off   int64 // até onde foi lido, sempre no fim de uma linha
	cells []rtrCell
	used  time.Time
}

type rtrStore struct {
	mu    sync.Mutex
	files map[string]*rtrStoreFile
	idle  *time.Timer
	read  int64 // bytes já lidos, para os testes

	nameMu sync.Mutex
	names  []string
	ids    map[string]uint16
}

var rtrReader = &rtrStore{}

func rtrStatsDir() string { return filepath.Join(dataDir(), rtrDirName) }

func (s *rtrStore) id(name string) uint16 {
	s.nameMu.Lock()
	defer s.nameMu.Unlock()
	if i, ok := s.ids[name]; ok {
		return i
	}
	if len(s.names) > math.MaxUint16 {
		return 0
	}
	s.names = append(s.names, name)
	s.ids[name] = uint16(len(s.names) - 1)
	return s.ids[name]
}

func (s *rtrStore) reset() {
	s.files, s.names, s.ids = map[string]*rtrStoreFile{}, []string{""}, map[string]uint16{"": 0}
}

// load deixa na memória os dias from..to (AAAA-MM-DD) e devolve os arquivos deles, em ordem. O
// dono de s.mu é quem chama.
func (s *rtrStore) load(dir, from, to string, now time.Time) []*rtrStoreFile {
	if s.files == nil {
		s.reset()
	}
	if s.idle == nil {
		s.idle = time.AfterFunc(rtrIdle, func() {
			s.mu.Lock()
			s.files, s.idle = nil, nil
			s.mu.Unlock()
		})
	} else {
		s.idle.Reset(rtrIdle)
	}
	var out []*rtrStoreFile
	var wg sync.WaitGroup
	slots := make(chan struct{}, rtrReaders)
	seen := map[string]bool{}
	for _, n := range rtrStatsFiles(dir) {
		day := rtrStatsRe.FindStringSubmatch(n)[1]
		if day < from || day > to {
			continue
		}
		path := filepath.Join(dir, n)
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		seen[path] = true
		f := s.files[path]
		if f == nil || st.Size() < f.off {
			f = &rtrStoreFile{day: day}
			s.files[path] = f
		}
		f.used = now
		out = append(out, f)
		if st.Size() == f.off {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			s.tail(path, f)
		}()
	}
	wg.Wait()
	for p, f := range s.files { // apagados do disco, ou de um período que ninguém mais vê
		if !seen[p] && now.Sub(f.used) > rtrIdle || f.day >= from && f.day <= to && !seen[p] {
			delete(s.files, p)
		}
	}
	return out
}

func (s *rtrStore) tail(path string, f *rtrStoreFile) {
	h, err := os.Open(path)
	if err != nil {
		return
	}
	defer h.Close()
	b, err := io.ReadAll(io.NewSectionReader(h, f.off, 2*rtrStatsFile))
	if err != nil {
		return
	}
	b = b[:bytes.LastIndexByte(b, '\n')+1] // a última linha pode estar pela metade
	f.off += int64(len(b))
	s.nameMu.Lock()
	s.read += int64(len(b))
	s.nameMu.Unlock()
	if f.cells == nil {
		f.cells = make([]rtrCell, 0, bytes.Count(b, []byte("\n")))
	}
	known := map[string]uint16{}
	id := func(n string) uint16 {
		i, ok := known[n]
		if !ok {
			i = s.id(n)
			known[strings.Clone(n)] = i
		}
		return i
	}
	for len(b) > 0 {
		line, rest, _ := bytes.Cut(b, []byte("\n"))
		b = rest
		var r rtrRow
		if len(line) > 64<<10 || json.Unmarshal(line, &r) != nil || r.At <= 0 {
			continue
		}
		f.cells = append(f.cells, rtrCellOf(&r, id))
	}
}

func rtrU32(n int64) uint32 { return uint32(min(max(n, 0), math.MaxUint32)) }

// rtrAskedOf: o modelo pedido: o id de rtrModel, ou o nome solto em minúsculas.
func rtrAskedOf(r *rtrRow) string {
	if r.Logical != "" {
		return r.Logical
	}
	return strings.ToLower(r.Asked)
}

func rtrCellOf(r *rtrRow, id func(string) uint16) rtrCell {
	c := rtrCell{at: r.At, asked: id(rtrAskedOf(r)), provider: id(r.Provider), side: id(r.Side), why: id(r.Why),
		in: rtrU32(r.In), read: rtrU32(r.CacheR), write: rtrU32(r.CacheW), sent: rtrU32(r.Out)}
	c.model = c.asked
	if r.Other != "" {
		c.model = id(r.Other)
		c.flags |= rtrIsOther
	}
	if r.Try == 0 {
		c.flags |= rtrFirstTry
	}
	if r.Kind != "messages" {
		c.flags |= rtrIsCount
	}
	if r.Switched {
		c.flags |= rtrIsSwitch
		c.from, c.fromWhy = id(r.From), id(r.FromWhy)
	}
	if r.Why == "" && r.Kind == "messages" {
		if r.Stream && r.First > 0 { // sem streaming, a primeira resposta é a resposta inteira
			c.first = rtrU32(r.First)
		}
		if r.Out >= rtrMinTokens && r.Gen >= rtrMinGenMS {
			c.tps = float32(float64(r.Out) * 1000 / float64(r.Gen))
		}
	}
	return c
}

// --- de que lado vem ------------------------------------------------------------------------

// lastSeen: a hora (ms) do último pedido de cada lado em 7 dias; "" = as medidas sem o lado.
func (s *rtrStore) lastSeen(dir string, now time.Time) map[string]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	last := map[string]int64{}
	for _, f := range s.load(dir, now.AddDate(0, 0, -6).Format("2006-01-02"), now.Format("2006-01-02"), now) {
		for i := range f.cells {
			if c := &f.cells[i]; c.at > last[s.names[c.side]] {
				last[s.names[c.side]] = c.at
			}
		}
	}
	return last
}

// rtrSideSeen: o último pedido de um lado (s desde 1970). shared = a conexão não diz se foi dele
// ou de outro lado do mesmo grupo.
func rtrSideSeen(last map[string]int64, s cstSide) (at int64, shared string) {
	at = last[s.ID]
	for _, k := range []string{rtrSideWSL, rtrSideMix} {
		if (s.Kind == "wsl" || s.Kind == "windows" && k == rtrSideMix) && last[k] > at {
			at, shared = last[k], k
		}
	}
	return at / 1000, shared
}

// --- o painel -------------------------------------------------------------------------------

// rtrStat: um valor e a faixa em que ele está com 95% de confiança. OK = há amostra para comparar.
type rtrStat struct {
	V  float64 `json:"v"`
	Lo float64 `json:"lo"`
	Hi float64 `json:"hi"`
	N  int     `json:"n"`
	OK bool    `json:"ok"`
}

// rtrMedian: v em ordem.
func rtrMedian(v []float32) float64 {
	n := len(v)
	switch {
	case n == 0:
		return 0
	case n%2 == 0:
		return (float64(v[n/2-1]) + float64(v[n/2])) / 2
	}
	return float64(v[n/2])
}

// rtrQuantile: v em ordem. A faixa vem das posições (não supõe curva normal).
func rtrQuantile(v []float32, q float64) rtrStat {
	n := len(v)
	s := rtrStat{N: n}
	if n == 0 {
		return s
	}
	if q == 0.5 {
		s.V = rtrMedian(v)
	} else {
		s.V = float64(v[int(math.Ceil(q*float64(n)))-1])
	}
	mid, w := float64(n)*q, rtrZ*math.Sqrt(float64(n)*q*(1-q))
	lo, hi := int(math.Floor(mid-w)), int(math.Ceil(mid+w))+1
	if s.OK = n >= rtrMinSample && lo >= 1 && hi <= n; s.OK {
		s.Lo, s.Hi = float64(v[lo-1]), float64(v[hi-1])
	}
	return s
}

// rtrPoint: um provedor numa hora ou num dia.
type rtrPoint struct {
	Requests int     `json:"r"`
	First    int64   `json:"f"`
	FirstN   int     `json:"fn"`
	Tps      float64 `json:"t"`
	TpsN     int     `json:"tn"`

	first, tps []float32
}

type rtrBoardProv struct {
	ID string `json:"id"`
	// Requests: as tentativas feitas a ele, sem as canceladas pela pessoa
	Requests  int            `json:"requests"`
	Failures  int            `json:"failures"`
	Cancelled int            `json:"cancelled"`
	Why       map[string]int `json:"why"`
	First     rtrStat        `json:"first"` // ms
	Worst     rtrStat        `json:"worst"` // a pior de cada 20
	Tps       rtrStat        `json:"tps"`
	In        int64          `json:"in"` // entrada que não veio do cache
	Cached    int64          `json:"cached"`
	Out       int64          `json:"out"`
	Points    []rtrPoint     `json:"points"`
}

// rtrMove: trocas automáticas iguais, juntas.
type rtrMove struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Why   string `json:"why"`
	Other string `json:"other,omitempty"` // o modelo que respondeu no lugar
	N     int    `json:"n"`
	Last  int64  `json:"last"` // s
}

type rtrBoardModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Asked: os pedidos da pessoa, uma vez cada, com ou sem novas tentativas
	Asked int `json:"asked"`
	// Instead: respostas dadas no lugar de outro modelo
	Instead   int             `json:"instead"`
	Nobody    int             `json:"nobody"`
	Providers []*rtrBoardProv `json:"providers"`
	Moves     []rtrMove       `json:"moves"`
	// Best: por medida (first, worst, tps, fails): o id do melhor, ou poucos | igual | unico
	Best map[string]string `json:"best"`

	provs map[uint16]*rtrBoardProv
	moves map[[4]uint16]*rtrMove
}

type rtrNamed struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type rtrBoard struct {
	On   bool  `json:"on"`
	Now  int64 `json:"now"`
	Days int   `json:"days"`
	// Since: o primeiro dia com medidas guardadas; vazio = nenhuma
	Since string `json:"since,omitempty"`
	// Times: as horas ("14") ou os dias ("2026-12-29") dos pontos
	Times     []string          `json:"times"`
	Models    []*rtrBoardModel  `json:"models"`
	Providers map[string]string `json:"providers"` // id -> nome
	// Todos os que têm medidas no período, sem os filtros
	AllModels []rtrNamed `json:"all_models"`
	AllSides  []rtrNamed `json:"all_sides"`
}

func (s *rtrStore) board(dir string, now time.Time, days int, model, side string, cfg *rtrCfg) *rtrBoard {
	b := &rtrBoard{On: cfg.On, Now: now.Unix(), Days: days, Times: []string{}, Models: []*rtrBoardModel{}, Providers: map[string]string{}, AllModels: []rtrNamed{}, AllSides: []rtrNamed{}}
	if fs := rtrStatsFiles(dir); len(fs) > 0 {
		b.Since = rtrStatsRe.FindStringSubmatch(fs[0])[1]
	}
	slot := map[string]int{}
	if days == 1 {
		for h := 0; h <= now.Hour(); h++ {
			b.Times = append(b.Times, now.Format("2006-01-02T")+string([]byte{byte('0' + h/10), byte('0' + h%10)}))
		}
	} else {
		for d := days - 1; d >= 0; d-- {
			slot[now.AddDate(0, 0, -d).Format("2006-01-02")] = len(b.Times)
			b.Times = append(b.Times, now.AddDate(0, 0, -d).Format("2006-01-02"))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	from := now.AddDate(0, 0, 1-days).Format("2006-01-02")
	files := s.load(dir, from, now.Format("2006-01-02"), now)
	models := map[uint16]*rtrBoardModel{}
	total, sides := map[uint16]int{}, map[uint16]bool{}
	firstSlot := len(b.Times)
	get := func(id uint16) *rtrBoardModel {
		m := models[id]
		if m == nil {
			m = &rtrBoardModel{ID: s.names[id], Name: s.names[id], provs: map[uint16]*rtrBoardProv{}, moves: map[[4]uint16]*rtrMove{}}
			models[id] = m
		}
		return m
	}
	unknown := s.id("?")
	for _, f := range files {
		for i := range f.cells {
			c := &f.cells[i]
			if c.flags&rtrIsCount != 0 || c.asked == 0 || c.asked == unknown {
				continue
			}
			if w := s.names[c.why]; w == rtrWhyLoop || w == rtrWhyFit { // o Router não enviou: nenhum provedor foi chamado
				continue
			}
			sides[c.side] = true
			total[c.model]++
			if side != "" && s.names[c.side] != side && (side != "?" || c.side != 0) {
				continue
			}
			why := s.names[c.why]
			cancelled := why == rtrWhyCancel
			if c.flags&rtrFirstTry != 0 && !cancelled && (model == "" || s.names[c.asked] == model) {
				m := get(c.asked)
				m.Asked++
				if why == rtrWhyNobody {
					m.Nobody++
				}
			}
			if w := s.names[c.fromWhy]; c.flags&rtrIsSwitch != 0 && w != rtrMovedPick && (model == "" || s.names[c.asked] == model) {
				m := get(c.asked)
				k := [4]uint16{c.from, c.provider, c.fromWhy}
				mv := &rtrMove{From: s.names[c.from], To: s.names[c.provider], Why: w}
				if c.flags&rtrIsOther != 0 {
					k[3], mv.Other = c.model, s.names[c.model]
				}
				if m.moves[k] == nil {
					m.moves[k] = mv
				}
				m.moves[k].N++
				m.moves[k].Last = max(m.moves[k].Last, c.at/1000)
			}
			if c.provider == 0 || model != "" && s.names[c.model] != model {
				continue
			}
			m := get(c.model)
			p := m.provs[c.provider]
			if p == nil {
				p = &rtrBoardProv{ID: s.names[c.provider], Why: map[string]int{}, Points: make([]rtrPoint, len(b.Times))}
				m.provs[c.provider] = p
			}
			if cancelled {
				p.Cancelled++
				continue
			}
			at := slot[f.day]
			if days == 1 {
				at = min(time.UnixMilli(c.at).In(now.Location()).Hour(), len(b.Times)-1)
			}
			firstSlot = min(firstSlot, at)
			p.Requests++
			p.Points[at].Requests++
			if c.flags&rtrIsOther != 0 {
				m.Instead++
			}
			p.In += int64(c.in) + int64(c.write)
			p.Cached += int64(c.read)
			p.Out += int64(c.sent)
			if why != "" {
				p.Failures++
				p.Why[why]++
				continue
			}
			if c.first > 0 {
				p.Points[at].first = append(p.Points[at].first, float32(c.first))
			}
			if c.tps > 0 {
				p.Points[at].tps = append(p.Points[at].tps, c.tps)
			}
		}
	}
	name := func(id string) string {
		if m := cfg.model(id); m != nil {
			return m.Name
		}
		return id
	}
	b.Times = b.Times[firstSlot:] // o vazio de antes da primeira medida não é queda de uso
	for _, m := range models {
		m.Name = name(m.ID)
		m.close(cfg, firstSlot)
		b.Models = append(b.Models, m)
	}
	sort.Slice(b.Models, func(i, j int) bool {
		x, y := b.Models[i], b.Models[j]
		if x.weight() != y.weight() {
			return x.weight() > y.weight()
		}
		return x.ID < y.ID
	})
	for id := range total {
		b.AllModels = append(b.AllModels, rtrNamed{s.names[id], name(s.names[id])})
	}
	sort.Slice(b.AllModels, func(i, j int) bool { return b.AllModels[i].Name < b.AllModels[j].Name })
	for id := range sides {
		n := s.names[id]
		b.AllSides = append(b.AllSides, rtrNamed{firstStr(n, "?"), rtrSideName(n)})
	}
	sort.Slice(b.AllSides, func(i, j int) bool { return b.AllSides[i].Name < b.AllSides[j].Name })
	return b
}

func rtrSideName(id string) string {
	switch id {
	case "":
		return "Não registrado"
	case "windows":
		return "Windows"
	case "local":
		return "Este computador"
	case rtrSideWSL:
		return "WSL (mais de uma distro)"
	case rtrSideMix:
		return "Windows ou WSL (rede espelhada)"
	}
	return "WSL " + strings.TrimPrefix(id, "wsl:")
}

func (m *rtrBoardModel) weight() int { return m.Asked + m.Instead }

// close faz as contas de um modelo e põe os provedores na ordem de prioridade.
func (m *rtrBoardModel) close(cfg *rtrCfg, firstSlot int) {
	rank := map[string]int{}
	var fit []*rtrBoardProv // entre quem a pessoa pode escolher
	if x := cfg.model(m.ID); x != nil {
		for i, r := range x.Routes {
			rank[r.Provider] = i + 1
		}
	}
	m.Providers = []*rtrBoardProv{}
	for _, p := range m.provs {
		var first, tps []float32
		for i := range p.Points {
			x := &p.Points[i]
			slices.Sort(x.first)
			slices.Sort(x.tps)
			x.First, x.FirstN = int64(rtrMedian(x.first)), len(x.first)
			x.Tps, x.TpsN = rtrMedian(x.tps), len(x.tps)
			first, tps = append(first, x.first...), append(tps, x.tps...)
			x.first, x.tps = nil, nil
		}
		p.Points = p.Points[firstSlot:]
		slices.Sort(first)
		slices.Sort(tps)
		p.First, p.Worst, p.Tps = rtrQuantile(first, 0.5), rtrQuantile(first, 0.95), rtrQuantile(tps, 0.5)
		m.Providers = append(m.Providers, p)
	}
	sort.Slice(m.Providers, func(i, j int) bool {
		x, y := rank[m.Providers[i].ID], rank[m.Providers[j].ID]
		if x == 0 {
			x = math.MaxInt
		}
		if y == 0 {
			y = math.MaxInt
		}
		return x < y || x == y && m.Providers[i].ID < m.Providers[j].ID
	})
	for _, p := range m.Providers {
		if p.Requests > 0 && (len(rank) == 0 || rank[p.ID] > 0) {
			fit = append(fit, p)
		}
	}
	low := func(get func(*rtrBoardProv) rtrStat) string { return rtrBest(fit, get, false) }
	m.Best = map[string]string{
		"first": low(func(p *rtrBoardProv) rtrStat { return p.First }),
		"worst": low(func(p *rtrBoardProv) rtrStat { return p.Worst }),
		"tps":   rtrBest(fit, func(p *rtrBoardProv) rtrStat { return p.Tps }, true),
		"fails": rtrFewestFails(fit),
	}
	m.Moves = []rtrMove{}
	for _, v := range m.moves {
		m.Moves = append(m.Moves, *v)
	}
	sort.Slice(m.Moves, func(i, j int) bool {
		x, y := m.Moves[i], m.Moves[j]
		return x.Last > y.Last || x.Last == y.Last && x.From+x.To+x.Why < y.From+y.To+y.Why
	})
	m.provs, m.moves = nil, nil
}

// rtrBest: quem foi melhor numa medida, só quando a faixa dele não encosta na de nenhum outro.
func rtrBest(ps []*rtrBoardProv, get func(*rtrBoardProv) rtrStat, high bool) string {
	if len(ps) < 2 {
		return "unico"
	}
	var win *rtrBoardProv
	n := 0
	for _, p := range ps {
		if s := get(p); s.OK {
			if n++; win == nil || high && s.V > get(win).V || !high && s.V < get(win).V {
				win = p
			}
		}
	}
	if n < 2 {
		return "poucos"
	}
	w := get(win)
	for _, p := range ps {
		if s := get(p); p != win && s.OK && (high && s.Hi >= w.Lo || !high && s.Lo <= w.Hi) {
			return "igual"
		}
	}
	return win.ID
}

// rtrFewestFails compara as taxas de falha (teste de duas proporções).
func rtrFewestFails(ps []*rtrBoardProv) string {
	if len(ps) < 2 {
		return "unico"
	}
	rate := func(p *rtrBoardProv) float64 { return float64(p.Failures) / float64(p.Requests) }
	var win *rtrBoardProv
	n := 0
	for _, p := range ps {
		if p.Requests >= rtrMinTried {
			if n++; win == nil || rate(p) < rate(win) {
				win = p
			}
		}
	}
	if n < 2 {
		return "poucos"
	}
	for _, p := range ps {
		if p == win || p.Requests < rtrMinTried {
			continue
		}
		a, b := float64(p.Requests), float64(win.Requests)
		all := float64(p.Failures+win.Failures) / (a + b)
		if sd := math.Sqrt(all * (1 - all) * (1/a + 1/b)); sd == 0 || (rate(p)-rate(win))/sd < rtrZ {
			return "igual"
		}
	}
	return win.ID
}

func serveRtrBoard(w http.ResponseWriter, r *http.Request) {
	days := map[string]int{"1": 1, "7": 7, "30": 30}[r.URL.Query().Get("dias")]
	if days == 0 {
		days = 1
	}
	c, err := rtrLoad()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	b := rtrReader.board(rtrStatsDir(), time.Now(), days, r.URL.Query().Get("model"), r.URL.Query().Get("side"), &c)
	if d, err := cst.load(); err == nil {
		for _, p := range d.Providers {
			b.Providers[p.ID] = p.Name
		}
	}
	writeJSON(w, http.StatusOK, b)
}
