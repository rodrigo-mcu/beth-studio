package main

// ponte_historico.go — o histórico local da ponte, para a tela Ferramentas ›
// "Mensagens da ponte" (ponte_tela.go). A caixa (ponte_caixa.go) apaga o texto
// quando o agente lê; aqui fica uma cópia por até 7 dias, num arquivo separado
// (<dados>\ponte-historico.json, só deste usuário), com teto de tamanho.
//
// Nunca é entregue a um agente e não atrasa a entrega: tudo fica em memória,
// sob a trava do hub, e o arquivo é regravado no máximo a cada ponteHistEvery.
// Um texto que parece ter segredo não entra (fica só "não guardado").

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ponteHistName     = "ponte-historico.json"
	ponteHistTTL      = 7 * 24 * time.Hour
	ponteHistMax      = 3000
	ponteHistMaxBytes = 2 << 20 // texto guardado
	ponteHistMaxText  = 20_000  // de cada mensagem
	ponteHistEvery    = 15 * time.Second
)

// ponteHistMsg: uma mensagem no histórico.
type ponteHistMsg struct {
	ID       int64  `json:"id"`
	From     string `json:"from"`
	FromID   string `json:"from_id,omitempty"`
	FromSide string `json:"from_side,omitempty"`
	FromPC   string `json:"from_pc,omitempty"`
	To       string `json:"to"`
	ToID     string `json:"to_id,omitempty"`
	At       int64  `json:"at"`
	// State: enviada | guardada | entregue | lida | venceu | recusada | apagada
	State   string `json:"state"`
	StateAt int64  `json:"state_at,omitempty"` // quando chegou ao estado final
	Text    string `json:"text,omitempty"`
	Cut     bool   `json:"cut,omitempty"`    // o texto foi cortado em ponteHistMaxText
	Secret  bool   `json:"secret,omitempty"` // parecia ter senha: texto não guardado
}

func ponteFinalState(s string) bool {
	return s == "lida" || s == "venceu" || s == "recusada" || s == "apagada"
}

// ponteHist: tudo sob h.mu, menos save (um arquivo de cada vez).
type ponteHist struct {
	path     string
	on       func() bool // nil = ligado
	m        map[int64]*ponteHistMsg
	dirty    bool
	lastSave time.Time
	save     sync.Mutex
}

type ponteHistFile struct {
	Version  int             `json:"version"`
	Messages []*ponteHistMsg `json:"messages"`
}

func ponteCutText(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max], true
}

// openHist lê o arquivo e passa a guardar. Chamado depois de openStore, antes
// do primeiro pedido. O que já está na caixa entra também.
func (h *ponteHub) openHist(path string, on func() bool) error {
	hi := &ponteHist{path: path, on: on, m: map[int64]*ponteHistMsg{}}
	var f ponteHistFile
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(stripBOM(b), &f)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hist = hi
	if err == nil {
		for _, m := range f.Messages {
			if m != nil && m.ID > 0 {
				hi.m[m.ID] = m
				h.seq = max(h.seq, m.ID) // um id novo nunca repete um do histórico
			}
		}
	}
	for id, q := range h.box {
		for _, m := range q {
			if hi.m[m.ID] == nil {
				h.histAddLocked(m.ponteMsg, m.FromID, id, "guardada", ponteLooksSecret(m.Text) != "")
			}
		}
	}
	h.histTrimLocked(h.now().UnixMilli())
	return err
}

// histAddLocked: a mensagem foi aceita (não os avisos da ponte).
func (h *ponteHub) histAddLocked(m ponteMsg, fromID, toID, state string, secret bool) {
	hi := h.hist
	if hi == nil || m.Kind != "" || (hi.on != nil && !hi.on()) {
		return
	}
	e := &ponteHistMsg{ID: m.ID, From: m.From, FromID: fromID, FromSide: m.FromSide, FromPC: m.FromPC,
		To: m.To, ToID: toID, At: m.At, State: state, Secret: secret}
	if !secret {
		e.Text, e.Cut = ponteCutText(m.Text, ponteHistMaxText)
	}
	hi.m[m.ID] = e
	hi.dirty = true
}

func (h *ponteHub) histStateLocked(id int64, state string) {
	if h.hist == nil {
		return
	}
	if e := h.hist.m[id]; e != nil && e.State != state {
		e.State = state
		if ponteFinalState(state) {
			e.StateAt = h.now().UnixMilli()
		}
		if state == "apagada" {
			e.Text, e.Cut, e.Secret = "", false, false
		}
		h.hist.dirty = true
	}
}

// histSyncLocked: o estado de cada mensagem em andamento, pelo recibo (que
// fica um dia depois do estado final) ou pela caixa (mensagem do Studio).
func (h *ponteHub) histSyncLocked() {
	if h.hist == nil {
		return
	}
	for id, e := range h.hist.m {
		if ponteFinalState(e.State) {
			continue
		}
		if t := h.track[id]; t != nil {
			h.histStateLocked(id, t.State)
			if t.Done != 0 {
				e.StateAt = t.Done
			}
			continue
		}
		for _, m := range h.box[e.ToID] {
			if m.ID == id && m.Got {
				h.histStateLocked(id, "entregue")
			}
		}
	}
}

// histTrimLocked: prazo de 7 dias e tetos. O que venceu ou foi apagado agora
// fica mais um dia, sem o texto velho, para a tela mostrar o que houve.
func (h *ponteHub) histTrimLocked(now int64) {
	hi := h.hist
	if hi == nil {
		return
	}
	h.histSyncLocked() // o que acabou de vencer
	inBox := map[int64]bool{}
	for _, q := range h.box {
		for _, m := range q {
			inBox[m.ID] = true
		}
	}
	cut, day := now-ponteHistTTL.Milliseconds(), now-(24*time.Hour).Milliseconds()
	var list []*ponteHistMsg
	total := 0
	for id, e := range hi.m {
		if e.At < cut && !inBox[id] {
			if e.StateAt < day {
				delete(hi.m, id)
				hi.dirty = true
				continue
			}
			if e.Text != "" {
				e.Text, e.Cut, hi.dirty = "", false, true
			}
		}
		list = append(list, e)
		total += len(e.Text)
	}
	if len(list) <= ponteHistMax && total <= ponteHistMaxBytes {
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	n := len(list)
	for _, e := range list {
		if n <= ponteHistMax && total <= ponteHistMaxBytes {
			break
		}
		delete(hi.m, e.ID)
		n--
		total -= len(e.Text)
		hi.dirty = true
	}
}

// histClear apaga o histórico (não a caixa: o que está guardado continua).
func (h *ponteHub) histClear() (int, error) {
	h.mu.Lock()
	n := 0
	if h.hist != nil {
		n = len(h.hist.m)
		h.hist.m = map[int64]*ponteHistMsg{}
		h.hist.dirty = true
	}
	h.mu.Unlock()
	return n, h.flushHist(true)
}

// flushHist grava se mudou (no máximo a cada ponteHistEvery, salvo force).
func (h *ponteHub) flushHist(force bool) error {
	h.mu.Lock()
	hi := h.hist
	h.mu.Unlock()
	if hi == nil {
		return nil
	}
	hi.save.Lock() // antes da cópia: uma cópia velha nunca é gravada por cima de uma nova
	defer hi.save.Unlock()
	h.mu.Lock()
	h.histSyncLocked()
	if !hi.dirty || (!force && h.now().Sub(hi.lastSave) < ponteHistEvery) {
		h.mu.Unlock()
		return nil
	}
	f := ponteHistFile{Version: 1, Messages: make([]*ponteHistMsg, 0, len(hi.m))}
	for _, e := range hi.m {
		cp := *e
		f.Messages = append(f.Messages, &cp)
	}
	hi.dirty, hi.lastSave = false, h.now()
	h.mu.Unlock()
	sort.Slice(f.Messages, func(i, j int) bool { return f.Messages[i].ID < f.Messages[j].ID })
	b, err := json.Marshal(f)
	if err == nil {
		err = writeDurablePerm(hi.path, b, 0o600)
	}
	if err != nil {
		h.mu.Lock()
		hi.dirty = true
		h.mu.Unlock()
	}
	return err
}
