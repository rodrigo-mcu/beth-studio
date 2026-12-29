package main

// ponte_tela.go — a tela Ferramentas › "Mensagens da ponte": ver a conversa dos
// agentes, apagar mensagens guardadas, pausar e interromper a entrega.
//
//   - Apagar: a mensagem sai da caixa e da cópia de recuperação. Se já estava
//     com o programa do agente e o modelo ainda não leu, o programa (protocolo 3)
//     confere antes de mostrar e a descarta. O remetente vê "apagada pelo
//     usuário" em ponte_estado, sem aviso que o acorde.
//   - Pausar: as mensagens continuam sendo guardadas, não vencem, não são
//     entregues e não acordam ninguém. O que o próprio Beth Studio manda (pausa
//     combinada, pausa.go) passa: é pedido direto do usuário.
//   - Interromper: pausa a ponte inteira, e o que já estava nela não acorda
//     ninguém nem depois de retomar (espera o agente ler).
//
// As rotas /api/ponte/mensagens... são só da janela: o token que os agentes
// têm (ponte.json) abre apenas ponteAgentPaths.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// o token dos agentes
// ---------------------------------------------------------------------------

// ponteAgentPaths: tudo o que um agente usa. O resto (ligar, configurar, a tela
// das mensagens) é só da janela.
var ponteAgentPaths = map[string]bool{
	"/api/ponte/register": true, "/api/ponte/agents": true, "/api/ponte/send": true, "/api/ponte/wait": true,
	"/api/ponte/ack": true, "/api/ponte/notify": true, "/api/ponte/bye": true, "/api/ponte/nome": true,
	// ponte v2: o estado das mensagens do agente e o diagnóstico (só leitura)
	"/api/ponte/estado": true, "/api/ponte/diagnostico": true,
	// abrir e comandar agentes (o Studio recusa com a opção desligada)
	"/api/ponte/cmd": true,
}

func (s *server) ponteTokenOK(r *http.Request) bool {
	tok := r.Header.Get(tokenHeader)
	return tok != "" && s.ponteToken != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(s.ponteToken)) == 1
}

type ponteFromAgentKey struct{}

// servePonteAgent: um pedido com o token dos agentes, pela porta local.
func (s *server) servePonteAgent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !ponteAgentPaths[r.URL.Path] || r.Method != http.MethodPost {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "este token é só dos agentes da ponte: não abre esta parte do Beth Studio"})
		return
	}
	s.servePonte(w, r.WithContext(context.WithValue(r.Context(), ponteFromAgentKey{}, true)), "")
}

// ---------------------------------------------------------------------------
// pausa
// ---------------------------------------------------------------------------

// pontePause fica no ponte-caixa.json, junto das caixas.
type pontePause struct {
	All    int64            `json:"all,omitempty"`    // a ponte inteira, desde (unix ms)
	Agents map[string]int64 `json:"agents,omitempty"` // um agente, desde
	// QuietUpto: "Interromper" foi usado quando esta era a última mensagem: ela
	// e as anteriores não acordam mais ninguém.
	QuietUpto int64 `json:"quiet_upto,omitempty"`
}

func (p pontePause) clone() *pontePause {
	p.Agents = maps.Clone(p.Agents)
	if p.Agents == nil {
		p.Agents = map[string]int64{}
	}
	return &p
}

func (m *ponteBoxMsg) fromStudio() bool { return m.FromSide == ponteStudioSide }

func (h *ponteHub) pausedLocked(id string) bool {
	return h.pause.All != 0 || h.pause.Agents[id] != 0
}

func (h *ponteHub) isPaused(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pausedLocked(id)
}

// studioTopLocked: a última mensagem do próprio Studio ainda não lida (0 = não há).
func (h *ponteHub) studioTopLocked(id string) int64 {
	var top int64
	for _, m := range h.box[id] {
		if m.fromStudio() {
			top = max(top, m.ID)
		}
	}
	return top
}

// boxCallsLocked: há mensagem guardada que pode chamar o agente (acordar um
// terminal hibernado ou impedir que ele hiberne)?
func (h *ponteHub) boxCallsLocked(id string) bool {
	paused := h.pausedLocked(id)
	for _, m := range h.box[id] {
		if m.Kind == "" && !m.Got && (m.fromStudio() || (!paused && m.ID > h.pause.QuietUpto && !h.msgBarredLocked(&m, id))) {
			return true
		}
	}
	return false
}

// fillBoxLocked: o que a caixa do agente tem, para as listas.
func (h *ponteHub) fillBoxLocked(a *ponteAgent) {
	a.Stored, a.Oldest, a.Paused = 0, 0, h.pausedLocked(a.ID)
	for _, m := range h.box[a.ID] {
		if m.Kind == "" && !m.Got && !h.msgBarredLocked(&m, a.ID) {
			a.Stored++
			if a.Oldest == 0 || m.At < a.Oldest {
				a.Oldest = m.At
			}
		}
	}
}

// oldestUnread: a hora da mensagem mais antiga que o agente ainda não leu (0 =
// não há). O id pode ser o do hook ("cc-<sessão>").
func (h *ponteHub) oldestUnread(id string) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.findForSessionLocked(id)
	if a == nil {
		return 0
	}
	paused := h.pausedLocked(a.ID)
	var at int64
	for _, m := range h.box[a.ID] {
		if m.Kind == "" && (!paused || m.fromStudio()) && !h.msgBarredLocked(&m, a.ID) && (at == 0 || m.At < at) {
			at = m.At
		}
	}
	return at
}

// fixWakeLocked: depois de apagar ou retomar, a sessão só é acordada se sobrou
// mensagem que ela não leu.
func (h *ponteHub) fixWakeLocked(a *ponteAgent, again bool) {
	inBox := map[int64]bool{}
	var first, top int64
	see := func(id int64) {
		if id <= h.pause.QuietUpto {
			return
		}
		top = max(top, id)
		if first == 0 || id < first {
			first = id
		}
	}
	for _, m := range h.box[a.ID] {
		inBox[m.ID] = true
		if m.Kind == "" && !m.Resent && !h.msgBarredLocked(&m, a.ID) {
			see(m.ID)
		}
	}
	for _, t := range h.track { // entregue ao programa do agente e já fora da caixa
		if t.ToID == a.ID && t.State == "entregue" && !inBox[t.ID] && !h.barredLocked(t.FromID, t.ToID) {
			see(t.ID)
		}
	}
	if !again {
		a.lastSent = min(a.lastSent, top)
		return
	}
	a.lastSent, a.wokeFor, a.wakes = top, 0, 0
	if first != 0 && first <= a.lastRead {
		a.lastRead = first - 1
	}
}

// resumeLocked: a entrega ao agente voltou. O tempo parado não conta no prazo.
func (h *ponteHub) resumeLocked(id string) {
	now := h.now().UnixMilli()
	q := h.box[id]
	for i := range q {
		q[i].Base = now
		if q[i].Got {
			q[i].GotAt = now
		}
	}
	a := h.agents[id]
	if a == nil {
		return
	}
	if !a.transient {
		h.redeliverLocked(id, a.PID)
	}
	h.fixWakeLocked(a, true)
}

// kickAllLocked acorda as esperas (a pausa mudou).
func (h *ponteHub) kickAllLocked() {
	for _, a := range h.agents {
		select {
		case a.wake <- struct{}{}:
		default:
		}
	}
	select {
	case h.redeKick <- struct{}{}:
	default:
	}
}

// setPause pausa ou retoma a ponte inteira (agent "") ou um agente. interrupt:
// a ponte inteira, e o que já está nela deixa de acordar.
func (h *ponteHub) setPause(agent string, on, interrupt bool) error {
	h.mu.Lock()
	if agent != "" && h.agents[agent] == nil && h.known[agent] == nil && h.rede[agent] == nil && h.pause.Agents[agent] == 0 && len(h.box[agent]) == 0 {
		h.mu.Unlock()
		return errors.New("este agente não está mais na lista da ponte")
	}
	was := map[string]bool{}
	for id := range h.box {
		was[id] = h.pausedLocked(id)
	}
	for id := range h.agents {
		was[id] = h.pausedLocked(id)
	}
	now := h.now().UnixMilli()
	switch {
	case agent == "" && (on || interrupt):
		if h.pause.All == 0 {
			h.pause.All = now
		}
		if interrupt {
			h.pause.QuietUpto = h.seq
		}
	case agent == "":
		h.pause.All = 0
	case on:
		if h.pause.Agents[agent] == 0 {
			h.pause.Agents[agent] = now
		}
	default:
		delete(h.pause.Agents, agent)
	}
	for id, w := range was {
		if w && !h.pausedLocked(id) {
			h.resumeLocked(id)
		}
	}
	h.kickAllLocked()
	h.dirtyLocked()
	h.logLocked("PONTE pausa alvo=%s ligada=%v interromper=%v", cmpOr(ponteShortID(agent), "todos"), on || interrupt, interrupt)
	snap := h.snapshotLocked()
	h.mu.Unlock()
	return h.saveSnapshot(snap)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// moveScreenLocked: a caixa de `from` passou para `to`: a pausa vai junto (uma
// sessão nova não fura a pausa do agente) e o histórico acompanha.
func (h *ponteHub) moveScreenLocked(from, to string) {
	if at := h.pause.Agents[from]; at != 0 {
		h.pause.Agents[to] = at
		delete(h.pause.Agents, from)
	}
	if h.hist == nil {
		return
	}
	for _, e := range h.hist.m {
		if e.ToID == from {
			e.ToID, h.hist.dirty = to, true
		}
		if e.FromID == from {
			e.FromID, h.hist.dirty = to, true
		}
	}
}

// ackIDs: o programa do agente (protocolo 3) vai mostrar ao modelo as mensagens
// `ids`. Devolve as que não deve mostrar: drop = apagadas pelo usuário; hold =
// entrega pausada ou retida pelo grupo (guarda até retomar). `free` são as do próprio Studio. O
// resto fica lido.
func (h *ponteHub) ackIDs(id string, upto int64, ids, free []int64) (drop, hold []int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	paused := h.pausedLocked(id)
	read := map[int64]bool{}
	for _, m := range ids {
		switch {
		case h.erased[m] != 0 || h.cliRead[m]:
			drop = append(drop, m)
		case paused && !slices.Contains(free, m):
			hold = append(hold, m)
		case !slices.Contains(free, m) && h.holdLocked(id, m):
			hold = append(hold, m)
		default:
			read[m] = true
		}
	}
	if len(hold) > 0 {
		h.readMatchLocked(id, func(m int64) bool { return read[m] })
		if a := h.agents[id]; a != nil && !paused {
			h.fixWakeLocked(a, false)
		}
		return drop, hold
	}
	if a := h.agents[id]; a != nil && upto > a.lastRead {
		a.lastRead = upto
	}
	h.readLocked(id, upto)
	return drop, nil
}

// ---------------------------------------------------------------------------
// apagar
// ---------------------------------------------------------------------------

// ponteEraseSel: o que apagar. IDs, ou tudo de um agente, ou tudo de antes de
// Before. History: também as já encerradas (lidas, vencidas...) do histórico.
type ponteEraseSel struct {
	IDs     []int64
	Agent   string
	Before  int64
	History bool
	// Waiting: só as ainda não entregues (sem outro critério, as de todos)
	Waiting bool
}

// ponteEraseResult: quantas de cada tipo (a mesma conta antes e depois).
type ponteEraseResult struct {
	Waiting   int `json:"waiting"`   // guardadas, ainda não entregues
	Delivered int `json:"delivered"` // entregues ao programa do agente, ainda não lidas
	// OldClient: das entregues ou oferecidas, as que estão com um programa antigo
	// da ponte, que não confere antes de mostrar: o agente ainda pode vê-las
	OldClient int `json:"old_client"`
	Notices   int `json:"notices"` // avisos da ponte
	History   int `json:"history"` // só no histórico
	Remote    int `json:"remote"`  // já foram para outro PC: não dá para apagar daqui
}

// erase apaga (ou só conta, com dry). O erro é do disco: a mensagem já saiu da
// memória e a gravação é tentada de novo.
func (h *ponteHub) erase(sel ponteEraseSel, dry bool) (ponteEraseResult, error) {
	var res ponteEraseResult
	ids := map[int64]bool{}
	for _, id := range sel.IDs {
		ids[id] = true
	}
	match := func(id int64, to string, at int64) bool {
		if len(ids) > 0 && !ids[id] || sel.Agent != "" && to != sel.Agent || sel.Before > 0 && at >= sel.Before {
			return false
		}
		return len(ids) > 0 || sel.Agent != "" || sel.Before > 0 || sel.Waiting // nunca "tudo" por engano
	}
	h.mu.Lock()
	h.histSyncLocked()
	now := h.now().UnixMilli()
	seen := map[int64]bool{}
	touched := map[string]bool{}
	oldClient := func(to string) bool {
		a := h.agents[to]
		return a != nil && a.Ver < 3
	}
	mark := func(id int64, to string) {
		if dry {
			return
		}
		touched[to] = true
		h.erased[id] = now
		if t := h.track[id]; t != nil {
			t.State, t.Done = "apagada", now
		}
		h.histStateLocked(id, "apagada")
	}
	for to, q := range h.box {
		out := make([]ponteBoxMsg, 0, len(q))
		for _, m := range q {
			t := h.track[m.ID]
			if !match(m.ID, to, m.At) || (t != nil && t.pending) || (sel.Waiting && (m.Got || m.Kind != "")) {
				seen[m.ID] = true
				out = append(out, m)
				continue
			}
			seen[m.ID] = true
			if h.redeSending[m.ID] {
				res.Remote++
				out = append(out, m)
				continue
			}
			switch {
			case m.Kind != "":
				res.Notices++
			case m.Got:
				res.Delivered++
			default:
				res.Waiting++
			}
			if m.Kind == "" && (m.Got || m.SentAt != 0) && oldClient(to) {
				res.OldClient++
			}
			if h.hist != nil && h.hist.m[m.ID] == nil {
				// a tela mostra que houve uma mensagem apagada, sem o texto
				c := m.ponteMsg
				c.Text = ""
				if !dry {
					h.histAddLocked(c, m.FromID, to, "guardada", false)
				}
			}
			mark(m.ID, to)
		}
		if !dry {
			if len(out) == 0 {
				delete(h.box, to)
			} else {
				h.box[to] = out
			}
		}
	}
	// fora da caixa e ainda não lidas: com o programa do agente, ou em outro PC
	for id, t := range h.track {
		if sel.Waiting || seen[id] || t.Done != 0 || t.pending || !match(id, t.ToID, t.At) {
			continue
		}
		seen[id] = true
		if strings.HasPrefix(t.ToID, "rd-") {
			res.Remote++
			continue
		}
		res.Delivered++
		if oldClient(t.ToID) {
			res.OldClient++
		}
		mark(id, t.ToID)
	}
	if sel.History && !sel.Waiting && h.hist != nil {
		for id, e := range h.hist.m {
			if !seen[id] && ponteFinalState(e.State) && match(id, e.ToID, e.At) {
				res.History++
				if !dry {
					delete(h.hist.m, id)
					h.hist.dirty = true
				}
			}
		}
	}
	if dry {
		h.mu.Unlock()
		return res, nil
	}
	for id := range touched {
		if a := h.agents[id]; a != nil {
			h.fixWakeLocked(a, false)
		}
	}
	h.dirtyLocked()
	h.logLocked("PONTE apagadas guardadas=%d entregues=%d avisos=%d historico=%d outro_pc=%d", res.Waiting, res.Delivered, res.Notices, res.History, res.Remote)
	var snap *ponteSnap
	if h.store != nil {
		snap = h.snapshotLocked()
		h.store.mu.Lock()
		h.store.bakGen = snap.gen
		h.store.mu.Unlock()
	}
	h.mu.Unlock()
	return res, errors.Join(h.saveSnapshot(snap), h.flushHist(true))
}

// ---------------------------------------------------------------------------
// a tela
// ---------------------------------------------------------------------------

type ponteTelaAgent struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Side   string `json:"side"`
	Tool   string `json:"tool,omitempty"`
	PC     string `json:"pc,omitempty"`
	Cwd    string `json:"cwd,omitempty"`
	Online bool   `json:"online"`
	Seen   int64  `json:"seen,omitempty"`
	Paused int64  `json:"paused,omitempty"` // este agente, desde (não a ponte inteira)
	Stored int    `json:"stored"`           // guardadas, não entregues
	Unread int    `json:"unread"`           // entregues, não lidas
	Oldest int64  `json:"oldest,omitempty"` // a mais antiga das duas
	// Twin: este está fora e outro agente com o mesmo nome está ligado (as
	// mensagens novas vão para ele; as daqui não): id e pasta dele
	Twin    string `json:"twin,omitempty"`
	TwinCwd string `json:"twin_cwd,omitempty"`
	// TwinSame: os dois dizem atender a mesma conversa do Claude
	TwinSame bool `json:"twin_same,omitempty"`
	// Dup: há outro agente com este nome (ligado ou não)
	Dup bool `json:"dup,omitempty"`
}

type ponteTelaView struct {
	Enabled   bool             `json:"enabled"`
	PausedAll int64            `json:"paused_all"`
	History   bool             `json:"history"`
	HistCount int              `json:"history_count"`
	Agents    []ponteTelaAgent `json:"agents"`
	// Held: guardadas que um grupo de ponte fechada retém (ponte_grupos.go)
	Held int `json:"held,omitempty"`
}

func (h *ponteHub) telaAgents() ponteTelaView {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	by := map[string]*ponteTelaAgent{}
	add := func(a *ponteAgent, online bool) {
		by[a.ID] = &ponteTelaAgent{ID: a.ID, Name: a.Name, Side: a.Side, Tool: a.Tool, PC: a.PC, Cwd: a.Cwd,
			Online: online, Seen: a.Seen, Paused: h.pause.Agents[a.ID]}
	}
	for _, k := range h.known {
		add(k.agent(), false)
	}
	for _, a := range h.rede {
		add(a, a.Online)
	}
	for _, a := range h.agents {
		add(a, true)
	}
	inBox := map[int64]bool{}
	retained := 0
	old := func(a *ponteTelaAgent, at int64) {
		if a.Oldest == 0 || at < a.Oldest {
			a.Oldest = at
		}
	}
	for id, q := range h.box {
		if by[id] == nil { // a caixa de quem não está em lista nenhuma (outro PC, desligado)
			name := ""
			for _, m := range q {
				if m.Kind == "" {
					name = m.To
				}
			}
			side := ""
			if strings.HasPrefix(id, "rd-") {
				side = ponteRedeSide
			}
			by[id] = &ponteTelaAgent{ID: id, Name: cmpOr(name, ponteShortID(id)), Side: side, Paused: h.pause.Agents[id]}
		}
		for _, m := range q {
			inBox[m.ID] = true
			if m.Kind != "" {
				continue
			}
			if m.Got {
				by[id].Unread++
			} else {
				by[id].Stored++
				if h.msgBarredLocked(&m, id) {
					retained++
				}
			}
			old(by[id], m.At)
		}
	}
	for id, t := range h.track {
		if a := by[t.ToID]; a != nil && t.State == "entregue" && !inBox[id] {
			a.Unread++
			old(a, t.At)
		}
	}
	names := map[string]int{}
	live := map[string]*ponteAgent{}
	for _, a := range by {
		if a.Side != ponteRedeSide {
			names[normKey(a.Name)]++
		}
	}
	for _, a := range h.agents {
		live[normKey(a.Name)] = a
	}
	for _, a := range by {
		if a.Side == ponteRedeSide || names[normKey(a.Name)] < 2 {
			continue
		}
		a.Dup = true
		if t := live[normKey(a.Name)]; t != nil && !a.Online && t.ID != a.ID {
			a.Twin, a.TwinCwd = t.ID, t.Cwd
			sid := h.sessionOfLocked(a.ID)
			a.TwinSame = sid != "" && sid == h.sessionOfLocked(t.ID)
		}
	}
	v := ponteTelaView{Held: retained, PausedAll: h.pause.All, Agents: make([]ponteTelaAgent, 0, len(by))}
	if h.hist != nil {
		v.HistCount = len(h.hist.m)
	}
	for _, a := range by {
		v.Agents = append(v.Agents, *a)
	}
	sort.Slice(v.Agents, func(i, j int) bool {
		a, b := v.Agents[i], v.Agents[j]
		if (a.Stored+a.Unread > 0) != (b.Stored+b.Unread > 0) {
			return a.Stored+a.Unread > 0
		}
		if a.Online != b.Online {
			return a.Online
		}
		if x, y := strings.ToLower(a.Name), strings.ToLower(b.Name); x != y {
			return x < y
		}
		return a.ID < b.ID
	})
	return v
}

// ponteTelaMsg: uma mensagem na conversa.
type ponteTelaMsg struct {
	ponteHistMsg
	Kind    string `json:"kind,omitempty"` // "aviso" = aviso da própria ponte
	InBox   bool   `json:"in_box,omitempty"`
	Offered bool   `json:"offered,omitempty"` // guardada, e já oferecida ao programa do agente
	NoText  bool   `json:"no_text,omitempty"` // o Studio não tem mais o texto
	Held    bool   `json:"held,omitempty"`    // retida: um grupo de ponte fechada separa os dois
}

const (
	ponteTelaMax  = 400
	ponteTelaText = 3000
)

// ponteFold: minúsculas e sem acento, com o começo (em bytes) de cada letra no
// original (só quando pedem o mapa).
func ponteFold(s string, withMap bool) (string, []int) {
	var b strings.Builder
	b.Grow(len(s))
	var at []int
	for i, r := range s {
		switch {
		case r < 0x80:
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
		case r >= 0x300 && r <= 0x36f: // acento solto (texto vindo do Mac)
			continue
		default:
			r = unicode.ToLower(r)
			switch {
			case r >= 'à' && r <= 'å':
				r = 'a'
			case r == 'ç':
				r = 'c'
			case r >= 'è' && r <= 'ë':
				r = 'e'
			case r >= 'ì' && r <= 'ï':
				r = 'i'
			case r == 'ñ':
				r = 'n'
			case r >= 'ò' && r <= 'ö':
				r = 'o'
			case r >= 'ù' && r <= 'ü':
				r = 'u'
			case r == 'ý' || r == 'ÿ':
				r = 'y'
			}
		}
		n := b.Len()
		b.WriteRune(r)
		for ; withMap && n < b.Len(); n++ {
			at = append(at, i)
		}
	}
	return b.String(), at
}

// ponteFound: todas as palavras aparecem no texto, no remetente, no destino ou
// no número ("#16674" = só esse número, ou o texto que o cita).
func ponteFound(m *ponteTelaMsg, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	id := strconv.FormatInt(m.ID, 10)
	names, _ := ponteFold(m.From+"\n"+m.To, false)
	var text string
	folded := false
	for _, t := range terms {
		if strings.TrimPrefix(t, "#") == id || strings.Contains(names, t) {
			continue
		}
		if !folded {
			text, _ = ponteFold(m.Text, false)
			folded = true
		}
		if !strings.Contains(text, t) {
			return false
		}
	}
	return true
}

// ponteExcerpt: o trecho em volta da primeira palavra achada no texto.
func ponteExcerpt(s string, terms []string) (string, bool) {
	const before, size = 120, 500
	if len(s) <= size {
		return s, false
	}
	f, at := ponteFold(s, true)
	first := -1
	for _, t := range terms {
		if i := strings.Index(f, t); i >= 0 && (first < 0 || at[i] < first) {
			first = at[i]
		}
	}
	from := max(0, first-before)
	for from > 0 && !utf8.RuneStart(s[from]) {
		from--
	}
	out, _ := ponteCutText(s[from:], size)
	if from > 0 {
		out = "…" + out
	}
	return out, true
}

// ponteTelaQuery: a conversa de um agente (o que recebeu e o que mandou), ou de
// todos (Agent ""), com os filtros da tela.
type ponteTelaQuery struct {
	Agent  string
	Q      string // a busca: texto, remetente, destino e número
	State  string // "guardada" (não entregue), "entregue" (sem leitura confirmada) ou ""
	Before int64  // só as de antes (unix ms, 0 = todas)
	Upto   int64  // só até este número (a página seguinte, das mais antigas)
	Around int64  // a página em volta desta mensagem
}

type ponteTelaPage struct {
	Messages []ponteTelaMsg `json:"messages"` // da mais nova para a mais antiga
	Total    int            `json:"total"`
	More     bool           `json:"more"`  // há mais antigas que as desta página
	Newer    bool           `json:"newer"` // há mais novas (Around)
}

func (h *ponteHub) telaMsgs(q ponteTelaQuery) ponteTelaPage {
	agent := q.Agent
	h.mu.Lock()
	h.histSyncLocked()
	by := map[int64]ponteTelaMsg{}
	mine := func(from, to string) bool { return agent == "" || from == agent || to == agent }
	if h.hist != nil {
		for id, e := range h.hist.m {
			if mine(e.FromID, e.ToID) {
				by[id] = ponteTelaMsg{ponteHistMsg: *e, NoText: e.Text == "" && !e.Secret && e.State != "apagada"}
			}
		}
	}
	for to, box := range h.box {
		for _, m := range box {
			if !mine(m.FromID, to) || (m.Kind != "" && agent == "") {
				continue
			}
			st := "guardada"
			if m.Got {
				st = "entregue"
			}
			by[m.ID] = ponteTelaMsg{Kind: m.Kind, InBox: true, Offered: !m.Got && m.SentAt != 0, Held: !m.Got && h.msgBarredLocked(&m, to),
				ponteHistMsg: ponteHistMsg{ID: m.ID, From: m.From, FromID: m.FromID, FromSide: m.FromSide, FromPC: m.FromPC,
					To: m.To, ToID: to, At: m.At, State: st, Text: m.Text}}
			if m.Kind != "" { // o "para" do aviso é o destino da mensagem de que ele fala
				e := by[m.ID]
				e.To = h.nameOfLocked(to)
				by[m.ID] = e
			}
		}
	}
	for id, t := range h.track {
		if _, ok := by[id]; !ok && t.Done == 0 && !t.pending && mine(t.FromID, t.ToID) {
			by[id] = ponteTelaMsg{NoText: true, ponteHistMsg: ponteHistMsg{ID: id, From: h.nameOfLocked(t.FromID), FromID: t.FromID,
				To: t.ToName, ToID: t.ToID, At: t.At, State: t.State}}
		}
	}
	h.mu.Unlock()
	folded, _ := ponteFold(q.Q, false)
	terms := strings.Fields(folded)
	var p ponteTelaPage
	out := make([]ponteTelaMsg, 0, len(by))
	for _, m := range by {
		if q.State != "" && (m.State != q.State || m.Kind != "") || q.Before > 0 && m.At >= q.Before || !ponteFound(&m, terms) {
			continue
		}
		p.Total++
		if q.Upto > 0 && m.ID > q.Upto {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if q.Around > 0 {
		i := sort.Search(len(out), func(i int) bool { return out[i].ID <= q.Around })
		if from := max(0, i-50); from > 0 {
			out, p.Newer = out[from:], true
		}
	}
	if len(out) > ponteTelaMax {
		out, p.More = out[:ponteTelaMax], true
	}
	p.Messages = out
	for i := range out {
		if len(terms) > 0 {
			t, cut := ponteExcerpt(out[i].Text, terms)
			out[i].Text, out[i].Cut = t, out[i].Cut || cut
			continue
		}
		if t, cut := ponteCutText(out[i].Text, ponteTelaText); cut {
			out[i].Text, out[i].Cut = t, true
		}
	}
	return p
}

func (h *ponteHub) nameOfLocked(id string) string {
	if a := h.agents[id]; a != nil {
		return a.Name
	}
	if k := h.known[id]; k != nil {
		return k.Name
	}
	if a := h.rede[id]; a != nil {
		return a.Name
	}
	return ponteShortID(id)
}

// telaText: o texto inteiro de uma mensagem (a caixa vale mais que o histórico).
func (h *ponteHub) telaText(id int64) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, q := range h.box {
		for _, m := range q {
			if m.ID == id {
				return m.Text, true
			}
		}
	}
	if h.hist != nil && h.hist.m[id] != nil {
		return h.hist.m[id].Text, true
	}
	return "", false
}

// moveBox passa o que está guardado na caixa de um agente que está fora para o
// ligado de mesmo nome, a pedido do usuário. Só as mensagens: os dois continuam
// na lista. O que já tinha sido entregue ao processo antigo vai como "(reenvio)".
func (h *ponteHub) moveBox(from, to string) (int, error) {
	h.mu.Lock()
	h.pruneLocked()
	dst, k := h.agents[to], h.known[from]
	if dst == nil || k == nil || from == to || h.agents[from] != nil || normKey(k.Name) != normKey(dst.Name) {
		h.mu.Unlock()
		return 0, errors.New("só dá para mover de um agente fora da ponte para um ligado com o mesmo nome; atualize a lista")
	}
	var keep, move []ponteBoxMsg
	for _, m := range h.box[from] {
		t := h.track[m.ID]
		if (t != nil && t.pending) || m.FromID == to {
			keep = append(keep, m) // gravando agora, ou mandada pelo próprio destino
			continue
		}
		if m.Got {
			m.Got, m.Resent, m.Redone, m.GotAt = false, true, true, 0
		}
		m.SentPID, m.SentAt = 0, 0
		m.To = dst.Name
		move = append(move, m)
	}
	if len(move) == 0 {
		h.mu.Unlock()
		return 0, errors.New("não há mensagem guardada para mover")
	}
	if h.boxStoredLocked(to)+len(move) > ponteBoxMax {
		h.mu.Unlock()
		return 0, errors.New("não cabe na caixa de " + dst.Name + ": espere ele ler ou apague algumas")
	}
	if len(keep) > 0 {
		h.box[from] = keep
	} else {
		delete(h.box, from)
	}
	n := 0
	for _, m := range move {
		if m.Kind == "" {
			n++
		}
		if t := h.track[m.ID]; t != nil {
			t.ToID, t.ToName = to, dst.Name
		}
		if h.hist != nil && h.hist.m[m.ID] != nil {
			e := h.hist.m[m.ID]
			e.ToID, e.To, h.hist.dirty = to, dst.Name, true
		}
	}
	h.box[to] = append(h.box[to], move...)
	sort.Slice(h.box[to], func(i, j int) bool { return h.box[to][i].ID < h.box[to][j].ID })
	h.fixWakeLocked(dst, true)
	h.kickAllLocked()
	h.dirtyLocked()
	h.logLocked("PONTE CAIXA-MOVIDA de=%s para=%s mensagens=%d (pedido do usuário)", ponteShortID(from), ponteShortID(to), n)
	snap := h.snapshotLocked()
	h.mu.Unlock()
	return n, h.saveSnapshot(snap)
}

// servePonteMensagens:
//
//	GET  /api/ponte/mensagens                    os agentes, a pausa e o histórico
//	GET  /api/ponte/mensagens/conversa  as mensagens: id ("" = todas), q, state, older_ms, upto, around
//	GET  /api/ponte/mensagens/texto?id=N         o texto inteiro de uma
//	POST /api/ponte/mensagens/apagar             {ids | agent | older_ms | waiting, dry}
//	POST /api/ponte/mensagens/mover              {agent, to}  do ausente para o ligado de mesmo nome
//	POST /api/ponte/mensagens/pausar             {agent, on, interrupt}  (agent "" = a ponte inteira)
//	POST /api/ponte/mensagens/historico          {on} ou {clear: true}
func (s *server) servePonteMensagens(w http.ResponseWriter, r *http.Request, path string) {
	fromAgent, _ := r.Context().Value(ponteFromAgentKey{}).(bool)
	if fromAgent || ponteFromWSL(r.Context()) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "só a janela do Beth Studio abre as mensagens da ponte"})
		return
	}
	bad := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if r.Method == http.MethodGet {
		switch path {
		case "", "/":
			v := ponte.telaAgents()
			v.Enabled, v.History = settings.ponte().Enabled, !settings.ponte().SemHistorico
			writeJSON(w, http.StatusOK, v)
		case "/conversa":
			q := r.URL.Query()
			before := int64(0)
			if ms, _ := strconv.ParseInt(q.Get("older_ms"), 10, 64); ms > 0 {
				before = time.Now().UnixMilli() - ms
			}
			upto, _ := strconv.ParseInt(q.Get("upto"), 10, 64)
			around, _ := strconv.ParseInt(q.Get("around"), 10, 64)
			writeJSON(w, http.StatusOK, ponte.telaMsgs(ponteTelaQuery{Agent: q.Get("id"), Q: q.Get("q"), State: q.Get("state"), Before: before, Upto: upto, Around: around}))
		case "/texto":
			id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
			text, ok := ponte.telaText(id)
			if !ok {
				bad(http.StatusNotFound, "esta mensagem não está mais guardada")
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"text": text})
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if s.hub != nil && s.hub.readOnly {
		bad(http.StatusForbidden, "modo somente leitura")
		return
	}
	var body struct {
		IDs       []int64 `json:"ids"`
		Agent     string  `json:"agent"`
		To        string  `json:"to"`
		Waiting   bool    `json:"waiting"`
		OlderMS   int64   `json:"older_ms"`
		Dry       bool    `json:"dry"`
		On        *bool   `json:"on"`
		Interrupt bool    `json:"interrupt"`
		Clear     bool    `json:"clear"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
		bad(http.StatusBadRequest, "pedido inválido")
		return
	}
	switch path {
	case "/apagar":
		sel := ponteEraseSel{IDs: body.IDs, Agent: body.Agent, Waiting: body.Waiting, History: len(body.IDs) > 0 || body.OlderMS > 0}
		if body.OlderMS > 0 {
			sel.Before = time.Now().UnixMilli() - body.OlderMS
		}
		if len(sel.IDs) == 0 && sel.Agent == "" && sel.Before <= 0 && !sel.Waiting {
			bad(http.StatusBadRequest, "diga o que apagar")
			return
		}
		res, err := ponte.erase(sel, body.Dry)
		if err != nil {
			bad(http.StatusInternalServerError, "Apaguei as mensagens, mas não consegui gravar no disco ("+err.Error()+"). O Studio tenta de novo; não o feche agora.")
			return
		}
		writeJSON(w, http.StatusOK, res)
	case "/mover":
		n, err := ponte.moveBox(body.Agent, body.To)
		if err != nil {
			bad(http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"moved": n})
	case "/pausar":
		if body.On == nil && !body.Interrupt || body.Interrupt && body.Agent != "" {
			bad(http.StatusBadRequest, "pedido inválido")
			return
		}
		if err := ponte.setPause(body.Agent, body.On != nil && *body.On, body.Interrupt); err != nil {
			bad(http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/historico":
		if body.Clear {
			n, err := ponte.histClear()
			if err != nil {
				bad(http.StatusInternalServerError, "não consegui gravar: "+err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]int{"cleared": n})
			return
		}
		if body.On == nil {
			bad(http.StatusBadRequest, "pedido inválido")
			return
		}
		cur := settings.ponte()
		cur.SemHistorico = !*body.On
		if err := settings.setPonte(cur); err != nil {
			bad(http.StatusInternalServerError, err.Error())
			return
		}
		eventsLog.note("studio", "PONTE opcao historico=%v", *body.On)
		writeJSON(w, http.StatusOK, map[string]bool{"on": *body.On})
	default:
		http.NotFound(w, r)
	}
}
