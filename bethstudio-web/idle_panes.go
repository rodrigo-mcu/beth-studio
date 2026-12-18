package main

// idle_panes.go — "Terminais parados": o destino do aviso de processos demais
// (cpu_hogs.go, procCountWatch). O aviso só dizia números; a pessoa não sabia o
// que fechar. A lista mostra cada terminal do host, há quanto tempo está parado,
// quantos processos e consoles a árvore dele tem e a memória, com Hibernar (o
// mesmo mecanismo de "Hibernar agentes parados", hibernate.go) e Fechar (a
// janela confirma e manda o kill, como "Encerrar terminal…").
//
// Nada de varredura nova: o consumo vem da leitura de processos de 15 s
// (pane_usage.go), a fase do agente é a mesma da fila de mensagens e da ponte
// (ponteDestPhase) e o "parado desde" de um shell é a última leitura em que a
// árvore dele gastou CPU. Nada é fechado nem hibernado sem pedido.

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// paneActiveCPU: % de um núcleo (soma da árvore do terminal) a partir do qual
// a leitura conta como atividade. Um shell parado fica em 0; um Claude parado
// abaixo de 10%, por isso o agente usa a fase e não a CPU.
const paneActiveCPU = 3.0

// paneQuietMark: a última leitura em que o terminal gastou CPU. Exact = false:
// desde que o Studio passou a ver o terminal sem atividade (pode ser antes).
type paneQuietMark struct {
	Last  time.Time
	Exact bool
}

type paneQuietTracker struct {
	mu sync.Mutex
	m  map[int]paneQuietMark
}

var paneQuiet = &paneQuietTracker{m: map[int]paneQuietMark{}}

// note: chamado a cada leitura do consumo por terminal.
func (t *paneQuietTracker) note(m map[int]PaneUsage, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for pn, u := range m {
		q, seen := t.m[pn]
		switch {
		case u.CPU >= paneActiveCPU:
			q = paneQuietMark{Last: now, Exact: true}
		case !seen:
			q = paneQuietMark{Last: now}
		}
		t.m[pn] = q
	}
	for pn := range t.m {
		if _, ok := m[pn]; !ok {
			delete(t.m, pn)
		}
	}
}

func (t *paneQuietTracker) all() map[int]paneQuietMark {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[int]paneQuietMark, len(t.m))
	for k, v := range t.m {
		out[k] = v
	}
	return out
}

// Estados de uma linha.
const (
	idleStParado      = "parado"
	idleStEsperando   = "esperando"   // o agente espera uma resposta sua
	idleStTrabalhando = "trabalhando" // não sugerir fechar
	idleStHibernado   = "hibernado"
)

// idleRecentWork: um agente sem fase conhecida que gastou CPU há menos que
// isto conta como trabalhando.
const idleRecentWork = 2 * time.Minute

// IdlePane: uma linha da lista.
type IdlePane struct {
	Pane      int    `json:"pane"`
	Title     string `json:"title"`
	Cwd       string `json:"cwd"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kind_label,omitempty"`
	What      string `json:"what"`            // Claude, Codex, WSL, PowerShell...
	Agent     string `json:"agent,omitempty"` // claude, codex... ("" = sem agente)
	State     string `json:"state"`
	Since     int64  `json:"since"`              // unix ms do começo do estado (0 = não sabe)
	AtLeast   bool   `json:"at_least,omitempty"` // Since é só o mínimo (o Studio não viu antes)
	Procs     int    `json:"procs"`
	Consoles  int    `json:"consoles"`
	Mem       uint64 `json:"mem"`
	// Hibernate: dá para hibernar agora; HibWhy: por que não (só agentes).
	Hibernate bool   `json:"hibernate"`
	HibWhy    string `json:"hib_why,omitempty"`
}

// ProcsAlertView: o aviso de processos demais que ainda vale (para o sino).
type ProcsAlertView struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	Urgent bool   `json:"urgent"`
	At     int64  `json:"at"`
}

// IdleList: a resposta de GET /api/parados.
type IdleList struct {
	At       int64           `json:"at"`
	Procs    int             `json:"procs"`    // processos no Windows (última leitura)
	Consoles int             `json:"consoles"` // conhost + OpenConsole
	Panes    []IdlePane      `json:"panes"`
	Alert    *ProcsAlertView `json:"alert"`
}

// idleIn: tudo o que a lista olha, já coletado (os testes montam à mão).
type idleIn struct {
	Now   time.Time
	Panes []PaneLite
	Usage map[int]PaneUsage
	Quiet map[int]paneQuietMark
	// Phase: running | waiting | ready | "" e desde quando (unix ms)
	Phase func(pane int) (string, int64)
	// Hib: estado de hibernação do terminal (hibernate.go)
	Hib func(pane int) (state string, at int64, ok bool)
	// HibBlock: por que não dá para hibernar à mão ("" = dá)
	HibBlock func(pane int) string
}

func idleWhat(p PaneLite, agent string) string {
	switch agent {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	case "":
	default:
		return upperFirst(agent)
	}
	if p.Kind == "wsl" {
		return "WSL"
	}
	if p.KindLabel != "" {
		return p.KindLabel
	}
	return "shell"
}

// buildIdlePanes monta e ordena a lista: mais tempo parado primeiro, os que não
// se sabe desde quando depois, e "trabalhando" no fim.
func buildIdlePanes(in idleIn) []IdlePane {
	out := make([]IdlePane, 0, len(in.Panes))
	for _, p := range in.Panes {
		u := in.Usage[p.ID]
		it := IdlePane{Pane: p.ID, Title: normalizeTitle(p.Title), Cwd: p.CWD, Kind: p.Kind, KindLabel: p.KindLabel,
			Procs: u.Procs, Consoles: u.Consoles, Mem: u.Mem}
		if u.Agent != nil {
			it.Agent = u.Agent.Agent
		}
		it.What = idleWhat(p, it.Agent)
		q, hasQ := in.Quiet[p.ID]
		quiet := func() {
			if hasQ {
				it.Since, it.AtLeast = q.Last.UnixMilli(), !q.Exact
			}
		}
		hibState := ""
		if in.Hib != nil {
			if st, at, ok := in.Hib(p.ID); ok {
				switch st {
				case hibStExiting, hibStHibernated, hibStWaking:
					hibState, it.Since = idleStHibernado, at
				}
			}
		}
		switch {
		case hibState != "":
			it.State = hibState
		case it.Agent != "":
			phase, since := "", int64(0)
			if in.Phase != nil {
				phase, since = in.Phase(p.ID)
			}
			switch phase {
			case "running":
				it.State = idleStTrabalhando
				it.Since = since
			case "waiting", "ready":
				it.State = idleStParado
				if phase == "waiting" {
					it.State = idleStEsperando
				}
				if since > 0 {
					it.Since = since
				} else {
					quiet()
				}
			default:
				it.State = idleStParado
				if hasQ && q.Exact && in.Now.Sub(q.Last) < idleRecentWork {
					it.State = idleStTrabalhando
				}
				quiet()
			}
			if it.State != idleStTrabalhando && in.HibBlock != nil {
				it.HibWhy = in.HibBlock(p.ID)
				it.Hibernate = it.HibWhy == ""
			}
		default:
			it.State = idleStParado
			quiet()
		}
		out = append(out, it)
	}
	sortIdlePanes(out)
	return out
}

func sortIdlePanes(list []IdlePane) {
	rank := func(p IdlePane) int {
		switch {
		case p.State == idleStTrabalhando:
			return 2
		case p.Since == 0:
			return 1
		}
		return 0
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra < rb
		}
		if a.Since != b.Since && rank(a) == 0 {
			return a.Since < b.Since // parado há mais tempo primeiro
		}
		return a.Pane < b.Pane
	})
}

// idleList: a lista do Studio agora.
func (h *hub) idleList(now time.Time) IdleList {
	procs, consoles, _ := tooManyProcs.counts()
	in := idleIn{Now: now, Panes: h.sysmonPanes(), Usage: paneUsage.snapshot(), Quiet: paneQuiet.all(), Phase: h.ponteDestPhase}
	if h.hib != nil {
		in.Hib = func(pane int) (string, int64, bool) { return h.hib.EntryOf(pane, "") }
		in.HibBlock = func(pane int) string {
			phase, _ := h.ponteDestPhase(pane)
			return h.hib.ManualBlock(pane, phase)
		}
	} else {
		in.HibBlock = func(int) string { return "esta janela não supervisiona o host" }
	}
	return IdleList{At: now.UnixMilli(), Procs: procs, Consoles: consoles, Panes: buildIdlePanes(in), Alert: tooManyProcs.alertView()}
}

// publishProcsAlert: o sino do Studio (só quando o aviso muda).
func (h *hub) publishProcsAlert() {
	b, err := json.Marshal(map[string]any{"ev": "procs_alert", "alert": tooManyProcs.alertView()})
	if err != nil {
		return
	}
	h.mu.Lock()
	if string(b) == string(h.procsAlertMsg) {
		h.mu.Unlock()
		return
	}
	h.procsAlertMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// serveIdlePanes:
//
//	GET  /api/parados                    -> IdleList
//	POST /api/parados/hibernate {pane}   -> {ok, error}
//	POST /api/parados/dismiss            -> tira o aviso do sino (até o próximo)
//
// Fechar não passa por aqui: a janela confirma no painel e manda o mesmo kill de
// "Encerrar terminal…" (frontend/src/lib/killFlow.ts).
func (s *server) serveIdlePanes(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Os terminais parados se veem só no Studio deste computador."})
		return
	}
	h := s.hub
	sub := strings.TrimPrefix(r.URL.Path, "/api/parados")
	if sub == "" || sub == "/" {
		writeJSON(w, http.StatusOK, h.idleList(time.Now()))
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if h.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		Pane int `json:"pane"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	switch sub {
	case "/dismiss":
		tooManyProcs.dismiss()
		h.publishProcsAlert()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "/hibernate":
		var err error
		if h.hib == nil {
			err = errors.New("esta janela não supervisiona o host")
		} else {
			phase, _ := h.ponteDestPhase(body.Pane)
			err = h.hib.HibernateNow(body.Pane, phase)
		}
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lifeLog("terminais parados: hibernar o terminal #" + strconv.Itoa(body.Pane) + " a pedido do usuário")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		http.NotFound(w, r)
	}
}
