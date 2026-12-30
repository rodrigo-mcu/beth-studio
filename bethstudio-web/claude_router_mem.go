package main

// claude_router_mem.go — o que o Router lembra entre pedidos: quem está em descanso e até quando,
// em que provedor cada conversa está, a escolha da pessoa e os avisos que o Studio ainda não deu.
//
// Fica em <dados>/claude-studio-router/memoria.json e sobrevive ao reinício. Só o proxy grava (a
// versão antiga e a nova, durante uma atualização); o Studio lê e pede as mudanças ao proxy. Sem
// texto de conversa, mensagem de erro nem chave.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	rtrMemFile   = "memoria.json"
	rtrMaxSticks = 1000
	rtrStickAge  = 3 * 24 * time.Hour
	rtrMaxEvents = 50
	// rtrSameFail: falhar de novo até este tempo depois do descanso é o mesmo acontecimento
	rtrSameFail = 6 * time.Hour
)

// rtrRest: um provedor em descanso. Tempos em ms desde 1970.
type rtrRest struct {
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"` // vazio = a conta toda
	With     string `json:"with"`            // o modelo do pedido que falhou, para testar
	Why      string `json:"why"`
	Since    int64  `json:"since"`
	Until    int64  `json:"until"`
	Tries    int    `json:"tries,omitempty"`
	// Mark muda com a chave, o endereço ou a API: o descanso era do cadastro antigo.
	Mark string `json:"mark"`
	// Balance: o saldo visto durante o descanso. Se subir, ele acaba.
	Balance *float64 `json:"balance,omitempty"`
}

// rtrStick: onde uma conversa está.
type rtrStick struct {
	Provider string `json:"provider"`
	Logical  string `json:"logical"`
	First    string `json:"first"` // o preferido da pessoa na hora: se ela mudar, vale o novo
	Set      int64  `json:"set"`
	Used     int64  `json:"used"`
}

// rtrAnswer: enquanto From estiver sem crédito, To atende este modelo.
type rtrAnswer struct {
	Logical string `json:"logical"`
	From    string `json:"from"`
	To      string `json:"to"`
}

type rtrFailed struct {
	Provider string `json:"provider"`
	Why      string `json:"why"`
	Until    int64  `json:"until,omitempty"`
}

// rtrEvent: um acontecimento para o Studio avisar.
type rtrEvent struct {
	ID      int64       `json:"id"`
	At      int64       `json:"at"`
	Kind    string      `json:"kind"` // troca | pergunta | parou | laco | laco_pausa
	Logical string      `json:"logical"`
	Failed  []rtrFailed `json:"failed"`
	To      string      `json:"to,omitempty"`
	Other   string      `json:"other,omitempty"` // o outro modelo, quando a troca foi de modelo
	// do agente que repete a mesma chamada (claude_router_loop.go)
	Session string `json:"session,omitempty"`
	Sub     bool   `json:"sub,omitempty"` // foi um subagente dela
	Tool    string `json:"tool,omitempty"`
	N       int    `json:"n,omitempty"`
}

type rtrMemData struct {
	Rests   []rtrRest           `json:"rests,omitempty"`
	Sticks  map[string]rtrStick `json:"sticks,omitempty"`
	Answers []rtrAnswer         `json:"answers,omitempty"`
	Events  []rtrEvent          `json:"events,omitempty"`
	LastID  int64               `json:"last_id,omitempty"`
	Told    int64               `json:"told,omitempty"`
	// Think: provedor|conversa|subagente -> a forma do raciocínio que ele aceita (claude_router_think.go)
	Think map[string]rtrThink `json:"think,omitempty"`
	// Limits: provedor|modelo -> o tamanho máximo que ele informou numa recusa (claude_router_fit.go)
	Limits map[string]rtrLimit `json:"limits,omitempty"`
}

func rtrStickKey(session, logical string) string { return session + "|" + logical }

// rtrMarkOf: reconhece a chave e o endereço de um provedor sem revelar nenhum dos dois.
func (s *rtrSnap) markOf(p cstProvider) string {
	h := hmac.New(sha256.New, []byte(s.token))
	fmt.Fprintf(h, "%s\n%s", p.BaseURL, s.keys[p.ID])
	if p.openai() { // o que se aprendeu pela outra API não vale nesta
		fmt.Fprintf(h, "\n%s", p.API)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func (r *rtrRest) covers(provider, model string) bool {
	return r.Provider == provider && (r.Model == "" || strings.EqualFold(r.Model, model))
}

// live: o descanso ainda vale para o cadastro e a lista de modelos de agora.
func (r *rtrRest) live(s *rtrSnap, now time.Time) bool {
	p := s.provider(r.Provider)
	if p == nil || r.Until <= now.UnixMilli() || r.Mark != s.markOf(*p) {
		return false
	}
	if l := s.lists[r.Provider]; r.Why == "modelo" && l.At*1000 > r.Since { // lida depois: o modelo está lá?
		_, has := rtrHas(cstProvider{}, l, r.Model)
		return !has
	}
	return true
}

// rest: o descanso que impede esta tentativa; o que demora mais, se houver dois.
func (d *rtrMemData) rest(s *rtrSnap, t rtrTarget, now time.Time) *rtrRest {
	var out *rtrRest
	for i := range d.Rests {
		r := &d.Rests[i]
		if r.covers(t.P.ID, t.Model) && r.live(s, now) && (out == nil || r.Until > out.Until) {
			out = r
		}
	}
	return out
}

func (d *rtrMemData) answer(logical, from string) string {
	for _, a := range d.Answers {
		if a.Logical == logical && a.From == from {
			return a.To
		}
	}
	return ""
}

func rtrMemPath(dir string) string { return filepath.Join(dir, rtrDirName, rtrMemFile) }

// rtrMemRead: a memória como está no disco. Ilegível ou ausente = vazia.
func rtrMemRead(dir string) *rtrMemData {
	d := &rtrMemData{}
	if b, err := os.ReadFile(rtrMemPath(dir)); err == nil && json.Unmarshal(b, d) != nil {
		d = &rtrMemData{}
	}
	return d
}

// rtrMem: a memória dentro do proxy.
type rtrMem struct {
	dir   string
	now   func() time.Time
	mu    sync.Mutex
	d     *rtrMemData
	mark  rtrMark
	dirty bool
	loops map[string]rtrLooped       // o laço já avisado de cada conversa|subagente
	signs map[string]map[string]bool // provedor -> assinaturas de raciocínio que ele mandou (rtrSignOf)
	fits  map[string]rtrFit          // conversa|subagente -> o último tamanho medido (claude_router_fit.go)
}

func newRtrMem(dir string) *rtrMem {
	return &rtrMem{dir: dir, now: time.Now, d: &rtrMemData{Sticks: map[string]rtrStick{}}}
}

// sync relê o arquivo se o outro processo (a versão que está saindo ou entrando) o mudou.
func (m *rtrMem) sync() {
	st, err := os.Stat(rtrMemPath(m.dir))
	if err != nil || m.mark.size == st.Size() && m.mark.mod.Equal(st.ModTime()) {
		return
	}
	m.d = rtrMemRead(m.dir)
	if m.d.Sticks == nil {
		m.d.Sticks = map[string]rtrStick{}
	}
	m.mark = rtrMark{size: st.Size(), mod: st.ModTime()}
}

// save grava sem fsync: perder o último segundo numa queda de energia só custa uma tentativa.
func (m *rtrMem) save() {
	m.dirty = false
	now := m.now()
	for k, v := range m.d.Sticks {
		if now.UnixMilli()-v.Used > rtrStickAge.Milliseconds() {
			delete(m.d.Sticks, k)
		}
	}
	if len(m.d.Sticks) > rtrMaxSticks {
		keys := make([]string, 0, len(m.d.Sticks))
		for k := range m.d.Sticks {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return m.d.Sticks[keys[i]].Used < m.d.Sticks[keys[j]].Used })
		for _, k := range keys[:len(keys)-rtrMaxSticks*9/10] {
			delete(m.d.Sticks, k)
		}
	}
	var rests []rtrRest
	for _, r := range m.d.Rests {
		if now.UnixMilli()-r.Until < rtrSameFail.Milliseconds() {
			rests = append(rests, r)
		}
	}
	m.d.Rests = rests
	m.pruneAnswers()
	m.pruneThink(now)
	if n := len(m.d.Events) - rtrMaxEvents; n > 0 {
		m.d.Events = append([]rtrEvent(nil), m.d.Events[n:]...)
	}
	b, err := json.Marshal(m.d)
	if err != nil {
		return
	}
	p := rtrMemPath(m.dir)
	tmp := fmt.Sprintf("%s.tmp-%d-%d", p, os.Getpid(), tmpSeq.Add(1))
	if os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	if os.WriteFile(tmp, b, 0o600) != nil || replaceFile(tmp, p) != nil {
		_ = os.Remove(tmp)
		return
	}
	if st, err := os.Stat(p); err == nil {
		m.mark = rtrMark{size: st.Size(), mod: st.ModTime()}
	}
}

// pruneAnswers: a escolha vale enquanto o provedor que ela substitui estiver sem crédito.
func (m *rtrMem) pruneAnswers() {
	var out []rtrAnswer
	for _, a := range m.d.Answers {
		for _, r := range m.d.Rests {
			if r.Provider == a.From && rtrLasting(r.Why) {
				out = append(out, a)
				break
			}
		}
	}
	m.d.Answers = out
}

func (m *rtrMem) pick(s *rtrSnap, name, session string, tried map[string]bool) rtrPick {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	return s.pick(m.d, name, session, tried, m.now())
}

// failed põe o provedor em descanso. first = é um acontecimento novo, que merece aviso; pedidos
// simultâneos e novas tentativas durante a mesma falta não são. chosen = antes de o pedido escolhê-lo.
func (m *rtrMem) failed(s *rtrSnap, t rtrTarget, v rtrVerdict, chosen time.Time) (f rtrFailed, first bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	now := m.now()
	model := t.Model
	if v.Account {
		model = ""
	}
	mark := s.markOf(t.P)
	r := rtrRest{Provider: t.P.ID, Model: model, With: t.Model, Why: v.Why, Since: now.UnixMilli(), Mark: mark}
	at := -1
	for i, x := range m.d.Rests {
		if x.Provider == r.Provider && strings.EqualFold(x.Model, r.Model) {
			at = i
		}
	}
	first = true
	if at >= 0 {
		x := m.d.Rests[at]
		if x.Mark == mark && rtrLasting(x.Why) == rtrLasting(v.Why) && now.UnixMilli()-x.Until < rtrSameFail.Milliseconds() {
			first = false
			r.Tries, r.Balance = x.Tries+1, x.Balance
			if x.Since >= chosen.UnixMilli() && x.Until > now.UnixMilli() { // outro pedido ao mesmo tempo já contou
				return rtrFailed{t.P.ID, x.Why, x.Until}, false
			}
		}
	}
	r.Until = now.Add(rtrRestFor(v, r.Tries, now)).UnixMilli()
	if at >= 0 {
		m.d.Rests[at] = r
	} else {
		m.d.Rests = append(m.d.Rests, r)
	}
	m.save()
	return rtrFailed{t.P.ID, r.Why, r.Until}, first
}

// served: o provedor respondeu. Sai do descanso (se o pedido é mais novo que ele) e a conversa
// fica nele.
func (m *rtrMem) served(s *rtrSnap, t rtrTarget, session, logical string, began time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	var out []rtrRest
	for _, r := range m.d.Rests {
		if !r.covers(t.P.ID, t.Model) || r.Since > began.UnixMilli() {
			out = append(out, r)
		}
	}
	if len(out) != len(m.d.Rests) {
		m.d.Rests, m.dirty = out, true
	}
	if lm := s.cfg.model(logical); lm != nil && logical != "" && session != "" {
		now := m.now().UnixMilli()
		k := rtrStickKey(session, logical)
		n := rtrStick{Provider: t.P.ID, Logical: t.Logical, First: lm.firstRoute(), Set: now, Used: now}
		x, ok := m.d.Sticks[k]
		switch same := ok && x.Provider == n.Provider && x.Logical == n.Logical && x.First == n.First; {
		case same:
			m.dirty = m.dirty || now-x.Used > time.Hour.Milliseconds()
			x.Used = now
			m.d.Sticks[k] = x
		case !ok || x.Set <= began.UnixMilli(): // um pedido antigo que terminou agora não desfaz a troca
			m.d.Sticks[k], m.dirty = n, true
		}
	}
	if m.dirty {
		m.save()
	}
}

func (m *rtrMem) event(e rtrEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	m.d.LastID++
	e.ID, e.At = m.d.LastID, m.now().UnixMilli()
	if n := len(m.d.Events); n > 0 { // nunca dois na mesma hora: o Studio usa a hora para não repetir
		e.At = max(e.At, m.d.Events[n-1].At+1)
	}
	m.d.Events = append(m.d.Events, e)
	m.save()
}

// rtrOrder: o que o Studio pede ao proxy (POST /beth/memoria).
type rtrOrder struct {
	Op       string  `json:"op"` // tirar | saldo | escolha | avisado
	Provider string  `json:"provider,omitempty"`
	Balance  float64 `json:"balance,omitempty"`
	Logical  string  `json:"logical,omitempty"`
	To       string  `json:"to,omitempty"`
	ID       int64   `json:"id,omitempty"`
	// Back (tirar): as conversas que saíram dele voltam no próximo pedido.
	Back bool `json:"back,omitempty"`
}

func (m *rtrMem) order(o rtrOrder) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	drop := func(only func(rtrRest) bool) {
		var out []rtrRest
		for _, r := range m.d.Rests {
			if r.Provider != o.Provider || !only(r) {
				out = append(out, r)
			}
		}
		m.d.Rests = out
	}
	switch o.Op {
	case "tirar":
		drop(func(rtrRest) bool { return true })
		if o.Back {
			for k, v := range m.d.Sticks {
				if v.First == o.Provider && v.Provider != o.Provider {
					delete(m.d.Sticks, k)
				}
			}
		}
	case "saldo":
		up := false
		for i := range m.d.Rests {
			r := &m.d.Rests[i]
			if r.Provider != o.Provider || r.Why != "sem_credito" {
				continue
			}
			if r.Balance != nil && o.Balance > *r.Balance+0.009 {
				up = true
			} else if r.Balance == nil || o.Balance < *r.Balance {
				v := o.Balance
				r.Balance = &v
			}
		}
		if up {
			drop(func(r rtrRest) bool { return r.Why == "sem_credito" })
		}
	case "escolha":
		// vale para todos os que estão sem crédito e vinham antes dele
		var out []rtrAnswer
		for _, a := range m.d.Answers {
			if a.Logical != o.Logical {
				out = append(out, a)
			}
		}
		seen := map[string]bool{o.To: true}
		for _, r := range m.d.Rests {
			if rtrLasting(r.Why) && !seen[r.Provider] {
				seen[r.Provider] = true
				out = append(out, rtrAnswer{o.Logical, r.Provider, o.To})
			}
		}
		m.d.Answers = out
	case "avisado":
		m.d.Told = max(m.d.Told, min(o.ID, m.d.LastID))
	default:
		return false
	}
	m.save()
	return true
}
