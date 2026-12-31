package main

// claude_router_live.go — quem está atendendo agora. O proxy guarda só na memória os pedidos em
// andamento (GET /beth/status); o Studio junta com a escolha do próximo pedido e com as medidas:
//
//	GET /api/claude-studio/router/live -> rtrLiveView
//
// Leve de propósito: a página pergunta a cada poucos segundos enquanto está visível.

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"
)

const (
	rtrMaxFlights = 60 // o status inteiro cabe em 64 KB (rtrStatus)
	rtrMaxRecent  = 5
	rtrRecentAge  = 24 * time.Hour
)

// rtrFlight: um pedido em andamento, na tentativa atual. Sem texto da conversa.
type rtrFlight struct {
	At       int64  `json:"at"` // quando o pedido chegou, ms desde 1970
	Provider string `json:"provider"`
	Model    string `json:"model"`           // o modelo pedido, com o id de rtrModel quando ele tem um
	Other    string `json:"other,omitempty"` // o que está respondendo no lugar dele
	Side     string `json:"side,omitempty"`
	From     string `json:"from,omitempty"` // neste pedido a conversa saiu de From, pelo motivo Why
	Why      string `json:"why,omitempty"`
}

type rtrFlights struct {
	mu   sync.Mutex
	last int64
	m    map[int64]rtrFlight
}

func (f *rtrFlights) begin() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last++
	return f.last
}

// to: a tentativa que começa agora. Repetir no mesmo provedor não apaga de onde o pedido veio.
func (f *rtrFlights) to(id, at int64, r *rtrRow) {
	x := rtrFlight{At: at, Provider: r.Provider, Model: rtrAskedOf(r), Other: r.Other, Side: r.Side}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Switched {
		x.From, x.Why = r.From, r.FromWhy
	} else if old := f.m[id]; old.Provider == x.Provider {
		x.From, x.Why = old.From, old.Why
	}
	if f.m == nil {
		f.m = map[int64]rtrFlight{}
	}
	f.m[id] = x
}

func (f *rtrFlights) end(id int64) {
	f.mu.Lock()
	delete(f.m, id)
	f.mu.Unlock()
}

// list: do mais antigo para o mais novo; nunca nil (nil no status = uma versão que não sabe dizer).
func (f *rtrFlights) list() []rtrFlight {
	f.mu.Lock()
	out := make([]rtrFlight, 0, len(f.m))
	for _, x := range f.m {
		out = append(out, x)
	}
	f.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].At < out[j].At || out[i].At == out[j].At && out[i].Provider+out[i].Model < out[j].Provider+out[j].Model
	})
	return out[:min(len(out), rtrMaxFlights)]
}

// --- o que já aconteceu ---------------------------------------------------------------------

// rtrLast: quem deu a última resposta de um modelo.
type rtrLast struct {
	Provider string `json:"provider"`
	At       int64  `json:"at"` // s
}

// rtrSwitchView: uma troca recente; as iguais ficam juntas.
type rtrSwitchView struct {
	Model string `json:"model"`
	From  string `json:"from"`
	To    string `json:"to"`
	Why   string `json:"why"`
	Other string `json:"other,omitempty"`
	N     int    `json:"n"`
	At    int64  `json:"at"` // a última, em s
}

// recent: as últimas respostas de cada modelo e as trocas das últimas 24 horas, a mais nova primeiro.
func (s *rtrStore) recent(dir string, now time.Time) (map[string]rtrLast, []rtrSwitchView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	since := now.Add(-rtrRecentAge).UnixMilli()
	last := map[uint16]*rtrCell{}
	moves := map[[5]uint16]*rtrSwitchView{}
	for _, f := range s.load(dir, now.Add(-rtrRecentAge).Format("2006-01-02"), now.Format("2006-01-02"), now) {
		for i := range f.cells {
			c := &f.cells[i]
			if c.at < since || c.flags&rtrIsCount != 0 || c.provider == 0 || c.asked == 0 {
				continue
			}
			if c.why == 0 && (last[c.asked] == nil || c.at >= last[c.asked].at) {
				last[c.asked] = c
			}
			if c.flags&rtrIsSwitch == 0 {
				continue
			}
			k := [5]uint16{c.asked, c.from, c.provider, c.fromWhy}
			other := ""
			if c.flags&rtrIsOther != 0 {
				k[4], other = c.model, s.names[c.model]
			}
			if moves[k] == nil {
				moves[k] = &rtrSwitchView{Model: s.names[c.asked], From: s.names[c.from], To: s.names[c.provider], Why: s.names[c.fromWhy], Other: other}
			}
			moves[k].N++
			moves[k].At = max(moves[k].At, c.at/1000)
		}
	}
	by := map[string]rtrLast{}
	for id, c := range last {
		by[s.names[id]] = rtrLast{s.names[c.provider], c.at / 1000}
	}
	out := []rtrSwitchView{}
	for _, m := range moves {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		return x.At > y.At || x.At == y.At && x.Model+x.From+x.To+x.Why < y.Model+y.From+y.To+y.Why
	})
	return by, out[:min(len(out), rtrMaxRecent)]
}

// --- o retrato ------------------------------------------------------------------------------

// rtrLiveModel: para onde vai o próximo pedido de uma conversa nova.
type rtrLiveModel struct {
	ID string `json:"id"`
	// Provider: vazio = ninguém pode receber. Other: ele responde com este outro modelo.
	Provider string `json:"provider"`
	Other    string `json:"other,omitempty"`
	// Rest: Provider está em descanso por este motivo até Until (s). Only: recebe assim mesmo, porque
	// não há outro livre ou a pessoa pediu para não trocar sozinho.
	Rest  string   `json:"rest,omitempty"`
	Until int64    `json:"until,omitempty"`
	Only  bool     `json:"only,omitempty"`
	Ask   bool     `json:"ask,omitempty"`
	Stop  bool     `json:"stop,omitempty"`
	Last  *rtrLast `json:"last,omitempty"`
}

type rtrLiveView struct {
	On      bool  `json:"on"`
	Running bool  `json:"running"`
	Now     int64 `json:"now"` // s
	Active  int64 `json:"active"`
	// Flights: null = o Router em uso é de uma versão que não diz
	Flights  []rtrFlight     `json:"flights"`
	Models   []rtrLiveModel  `json:"models"`
	Switches []rtrSwitchView `json:"switches"`
}

func rtrLiveNow(ctx context.Context) (rtrLiveView, error) {
	now := time.Now()
	v := rtrLiveView{Now: now.Unix(), Models: []rtrLiveModel{}, Switches: []rtrSwitchView{}}
	c, err := rtrLoad()
	if err != nil || !c.On {
		return v, err
	}
	s, err := rtrSnapOf(c)
	if err != nil {
		return v, err
	}
	v.On = true
	if i, err := rtrStatus(ctx, c.Port, s.token); err == nil {
		v.Running, v.Active, v.Flights = true, i.Active, i.Flights
	}
	last, moves := rtrReader.recent(rtrStatsDir(), now)
	v.Switches = moves
	mem := rtrMemRead(dataDir())
	for _, m := range c.Models {
		x := rtrLiveModel{ID: m.ID}
		if k := s.pick(mem, m.ID, "", nil, now); k.T != nil {
			x.Provider, x.Only, x.Ask, x.Stop = k.T.P.ID, k.Last, k.Ask, k.Stop
			if k.T.Logical != m.ID {
				x.Other = k.T.Logical
			}
			if r := mem.rest(s, *k.T, now); r != nil {
				x.Rest, x.Until = r.Why, r.Until/1000
			}
		}
		if l, ok := last[m.ID]; ok {
			x.Last = &l
		}
		v.Models = append(v.Models, x)
	}
	return v, nil
}

func serveRtrLive(w http.ResponseWriter, r *http.Request) {
	v, err := rtrLiveNow(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, v)
}
