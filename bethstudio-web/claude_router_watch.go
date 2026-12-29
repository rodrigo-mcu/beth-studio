package main

// claude_router_watch.go — o Studio e a troca automática: os avisos do que o Router fez, o saldo de
// quem está sem crédito, "Tentar agora" e a escolha da pessoa. O Router decide e lembra; aqui só se
// lê a memória dele (claude_router_mem.go) e se pede a ele o que mudar.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// rtrNotice: o aviso do Studio (balão do Windows e "Avisos recentes"). Trocável nos testes.
var rtrNotice = trayBalloon

// rtrNoticeAct: o mesmo aviso, com uma ação ao clicar nele.
var rtrNoticeAct = trayBalloonAct

// rtrHub: o Studio que vigia o Router, para achar o terminal de uma conversa.
var rtrHub atomic.Pointer[hub]

var rtrTold struct {
	sync.Mutex
	at int64 // o último já mostrado por este Studio
}

const rtrOldEvent = 24 * time.Hour

// rtrTellEvents mostra o que ainda não foi avisado, uma vez cada.
func rtrTellEvents(ctx context.Context, s *rtrSnap, d *rtrMemData, now time.Time) {
	rtrTold.Lock()
	defer rtrTold.Unlock()
	last := int64(0)
	for _, e := range d.Events {
		if e.ID <= d.Told {
			continue
		}
		last = e.ID
		if e.At <= rtrTold.at {
			continue
		}
		rtrTold.at = e.At
		if now.UnixMilli()-e.At > rtrOldEvent.Milliseconds() {
			continue
		}
		why := ""
		if len(e.Failed) > 0 {
			why = e.Failed[0].Why
		}
		eventsLog.note("studio", "CLAUDE_ROUTER aviso tipo=%s motivo=%s", e.Kind, why)
		h := rtrHub.Load()
		if pane, _ := h.rtrTerminal(e.Session); pane >= 0 {
			rtrNoticeAct(rtrName, s.eventText(e, now)+" Clique para ir ao terminal.", func() { h.rtrGoTerminal(pane) })
			continue
		}
		rtrNotice(rtrName, s.eventText(e, now))
	}
	if last > 0 {
		_ = rtrTell(ctx, s.cfg.Port, s.token, rtrOrder{Op: "avisado", ID: last})
	}
}

func (s *rtrSnap) provName(id string) string {
	if p := s.provider(id); p != nil {
		return p.Name
	}
	return "um provedor removido"
}

func (s *rtrSnap) modelName(id string) string {
	if m := s.cfg.model(id); m != nil {
		return m.Name
	}
	return id
}

// eventText: de qual para qual provedor, e por quê.
func (s *rtrSnap) eventText(e rtrEvent, now time.Time) string {
	if e.Kind == rtrEventLoop || e.Kind == rtrEventPaused {
		_, name := rtrHub.Load().rtrTerminal(e.Session)
		return s.loopEventText(e, name)
	}
	var parts []string
	for _, f := range e.Failed {
		t := s.provName(f.Provider) + " " + firstStr(rtrWhyText[f.Why], "não atendeu")
		if f.Why == "sem_credito" && f.Until > now.UnixMilli() {
			t += " (nova tentativa " + rtrUntilText(f.Until, now) + ")"
		}
		parts = append(parts, t)
	}
	msg := strings.Join(parts, "; ") + ". "
	model := s.modelName(e.Logical)
	switch {
	case e.Kind == "troca" && e.Other != "":
		return msg + "Nenhum outro provedor pode atender " + model + ": agora responde o " + s.modelName(e.Other) + ", em " + s.provName(e.To) + "."
	case e.Kind == "troca":
		return msg + model + " agora é atendido por " + s.provName(e.To) + "."
	case e.Kind == "pergunta":
		return msg + "Escolha quem continua com " + model + " em Configurações > IA e voz > Claude Studio."
	}
	return msg + model + " parou de responder. Veja Configurações > IA e voz > Claude Studio."
}

var rtrBalancing sync.Mutex

// rtrWatchBalance consulta o saldo de quem está sem crédito e conta ao Router; se ele subiu, o
// descanso acaba. Uma consulta por provedor a cada 10 minutos, e uma logo no começo do descanso.
func rtrWatchBalance(ctx context.Context, s *rtrSnap, d *rtrMemData, now time.Time) {
	if !rtrBalancing.TryLock() {
		return
	}
	defer rtrBalancing.Unlock()
	seen := map[string]bool{}
	for i := range d.Rests {
		r := &d.Rests[i]
		p := s.provider(r.Provider)
		if r.Why != "sem_credito" || p == nil || seen[p.ID] || !r.live(s, now) || s.keys[p.ID] == "" || len(cstBalanceURLs(*p)) == 0 {
			continue
		}
		seen[p.ID] = true
		old, ok := cstBalanceNow(*p)
		if ok && !cstBalanceDue(*p) && (r.Balance != nil || old.At*1000 >= r.Since) {
			if r.Balance == nil && old.value != nil { // lido antes de o Router saber
				_ = rtrTell(ctx, s.cfg.Port, s.token, rtrOrder{Op: "saldo", Provider: p.ID, Balance: *old.value})
			}
			continue
		}
		cstFetchBalance(ctx, *p, s.keys[p.ID], true)
		if v, _ := cstBalanceNow(*p); v.value != nil {
			_ = rtrTell(ctx, s.cfg.Port, s.token, rtrOrder{Op: "saldo", Provider: p.ID, Balance: *v.value})
		}
	}
}

// rtrWatchMem: uma volta do laço do Studio.
func rtrWatchMem(ctx context.Context) {
	d := rtrMemRead(dataDir())
	if len(d.Rests) == 0 && d.Told >= d.LastID {
		return
	}
	s, err := rtrSnapNow()
	if err != nil || !s.cfg.On {
		return
	}
	now := time.Now()
	rtrTellEvents(ctx, s, d, now)
	go rtrWatchBalance(ctx, s, d, now)
}

// rtrWake: "Tentar agora". Um pedido mínimo ao provedor; se ele responder, sai do descanso, e as
// conversas que saíram dele voltam.
func rtrWake(ctx context.Context, provider, model string) error {
	s, err := rtrSnapNow()
	if err != nil {
		return err
	}
	d, now := rtrMemRead(dataDir()), time.Now()
	p := s.provider(provider)
	var rest *rtrRest
	for i := range d.Rests {
		if r := &d.Rests[i]; r.Provider == provider && strings.EqualFold(r.Model, model) && r.live(s, now) {
			rest = r
		}
	}
	if p == nil || rest == nil {
		return nil // já saiu do descanso
	}
	key := s.keys[p.ID]
	if key == "" {
		return errors.New(p.Name + " está sem chave")
	}
	if t := cstProbe(ctx, p.BaseURL, key, rest.With); !t.OK {
		return errors.New(p.Name + " ainda não atende. " + t.Msg)
	}
	return rtrTell(ctx, s.cfg.Port, s.token, rtrOrder{Op: "tirar", Provider: p.ID, Back: true})
}

// rtrTested: o teste do cadastro passou; o provedor sai do descanso.
func rtrTested(ctx context.Context, provider string) {
	for _, r := range rtrMemRead(dataDir()).Rests {
		if r.Provider != provider {
			continue
		}
		if c, err := rtrLoad(); err == nil && c.On {
			token, _ := secrets.get(rtrTokenKey, nil)
			_ = rtrTell(ctx, c.Port, token, rtrOrder{Op: "tirar", Provider: provider})
		}
		return
	}
}

// rtrChoose: a resposta da pessoa a "quem continua com este modelo?".
func rtrChoose(ctx context.Context, model, provider string) error {
	s, err := rtrSnapNow()
	if err != nil {
		return err
	}
	for _, a := range s.asks(rtrMemRead(dataDir()), time.Now()) {
		if a.Model == model && containsStr(a.Options, provider) {
			return rtrTell(ctx, s.cfg.Port, s.token, rtrOrder{Op: "escolha", Logical: model, To: provider})
		}
	}
	return errors.New("esse provedor não está mais disponível para este modelo. Veja a lista de novo")
}

// --- o que a tela mostra --------------------------------------------------------------------

type rtrRestView struct {
	Provider string   `json:"provider"`
	Model    string   `json:"model"`  // o nome nesse provedor; "" = a conta toda
	Models   []string `json:"models"` // os ids dos modelos do /model que ele deixa de atender
	Why      string   `json:"why"`
	Since    int64    `json:"since"` // segundos
	Until    int64    `json:"until"`
}

// rtrAskView: a troca que espera a escolha da pessoa.
type rtrAskView struct {
	Model   string   `json:"model"`
	From    string   `json:"from"`
	Why     string   `json:"why"`
	Until   int64    `json:"until,omitempty"`
	Options []string `json:"options"` // os provedores que podem continuar, na ordem da pessoa
}

type rtrNewsView struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
	// Pane: o terminal da conversa, se está aberto aqui
	Pane *int `json:"pane,omitempty"`
}

func (s *rtrSnap) rests(d *rtrMemData, now time.Time) []rtrRestView {
	out := []rtrRestView{}
	for i := range d.Rests {
		r := &d.Rests[i]
		if !r.live(s, now) {
			continue
		}
		v := rtrRestView{Provider: r.Provider, Model: r.Model, Models: []string{}, Why: r.Why, Since: r.Since / 1000, Until: r.Until / 1000}
		for _, m := range s.cfg.Models {
			for _, x := range m.Routes {
				if !x.Off && r.covers(x.Provider, rtrBare(x.Model)) {
					v.Models = append(v.Models, m.ID)
				}
			}
		}
		if len(v.Models) > 0 {
			out = append(out, v)
		}
	}
	return out
}

func (s *rtrSnap) asks(d *rtrMemData, now time.Time) []rtrAskView {
	out := []rtrAskView{}
	for _, m := range s.cfg.Models {
		k := s.pick(d, m.ID, "", nil, now)
		if !k.Ask {
			continue
		}
		a := rtrAskView{Model: m.ID, From: k.From, Why: k.Why, Options: []string{}}
		all, _, _ := s.candidates(m.ID)
		for _, t := range all {
			if r := d.rest(s, t, now); r == nil {
				a.Options = append(a.Options, t.P.ID)
			} else if t.P.ID == k.From {
				a.Until = r.Until / 1000
			}
		}
		out = append(out, a)
	}
	return out
}

func (s *rtrSnap) news(d *rtrMemData, now time.Time) []rtrNewsView {
	out := []rtrNewsView{}
	for i := len(d.Events) - 1; i >= 0 && len(out) < 10; i-- {
		n := rtrNewsView{At: d.Events[i].At / 1000, Text: s.eventText(d.Events[i], now)}
		if pane, _ := rtrHub.Load().rtrTerminal(d.Events[i].Session); pane >= 0 {
			n.Pane = &pane
		}
		out = append(out, n)
	}
	return out
}
