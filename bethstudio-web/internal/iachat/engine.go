package iachat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Usage: uma chamada paga, para o relatório de uso de IA do Studio. Sem texto.
type Usage struct {
	Provider, Model string
	In, Out         int
	CostUSD         float64
	Rates           Rates
	Estimated, OK   bool
	Code            string
	Took            time.Duration
}

// Deps: o que vem de fora. Os tempos em zero usam o padrão.
type Deps struct {
	Dir   string
	Write func(path string, b []byte) error // gravação atômica, só para o dono
	// Key: a chave guardada no cofre. Nunca de variável de ambiente nem de conta com login.
	Key     func(provider string) string
	Alive   func(device string) bool
	OnUsage func(Usage)
	Logf    func(format string, a ...any)
	Now     func() time.Time
	Client  *http.Client
	// Sources: as origens que respondem pelo programa oficial deste PC (prog.go). Não pode demorar.
	Sources func() []Source
	Base    map[string]string // endereço do provedor de mentira; só nos testes

	Flush, SaveEvery, PollWait, Idle, MaxRun, Keep, RetryGap time.Duration
	// Grace: quanto o programa fica aberto depois que a pessoa sai da conversa. Rest: o mesmo, com a pessoa na
	// tela sem mandar nada.
	Grace, Rest time.Duration
	// AskWait: quanto um pedido de permissão espera a pessoa. Tem de ser menor que Idle.
	AskWait time.Duration
}

// Config: o que a pessoa escolhe no PC. Vem ligada (Rodrigo, 2027-01-01): quem conectou o celular já usa o PC por
// ele, e sem chave de API ou sem aceitar o aviso do provedor nada é enviado.
type Config struct {
	On       bool            `json:"ligado"`
	LimitUSD float64         `json:"limite_usd"`
	Blocked  map[string]bool `json:"bloqueados,omitempty"` // provedores que não podem ser usados no chat
}

type consent struct {
	At      int64 `json:"em"`
	Version int   `json:"versao"`
}

type tombstone struct {
	ID string `json:"id"`
	At int64  `json:"em"`
}

const (
	configFile    = "config.json"
	consentFile   = "consentimentos.json"
	deletedFile   = "apagadas.json"
	maxTombstones = 2000
)

type Engine struct {
	d      Deps
	client *http.Client
	pool   *pool

	mu        sync.Mutex
	cfg       Config
	ledger    ledger
	ledgerErr error
	consents  map[string]map[string]consent // aparelho -> provedor
	deleted   []tombstone
	list      map[string]Summary   // todas as conversas, sem o texto
	active    map[string]*job      // conversa -> resposta em andamento
	jobs      map[string]*job      // resposta -> em andamento ou recém-terminada
	empty     map[string]time.Time // origem sem cota -> quando volta
}

// job: uma resposta sendo recebida. Os campos são da trava do Engine.
type job struct {
	conv    *Conversation
	id      string
	device  string
	prov    *Provider
	model   *Model
	key     string
	hist    []turn
	max     micros
	cancel  context.CancelCauseFunc
	dropped bool // a conversa foi apagada: nada mais é gravado
	dirty   bool // há texto que ainda não foi para o disco

	pending strings.Builder // texto que ainda não virou evento
	events  []Event
	changed chan struct{} // fechado a cada novidade
	ended   time.Time     // zero = em andamento

	canAsk   bool // o app sabe mostrar um pedido de permissão
	using    string
	asks     map[string]*waiting
	answered time.Time // última resposta da pessoa a um pedido
}

func def(d *time.Duration, v time.Duration) {
	if *d == 0 {
		*d = v
	}
}

// Open lê as conversas e fecha o que ficou no meio: resposta interrompida não é repetida.
func Open(d Deps) (*Engine, error) {
	def(&d.Flush, 250*time.Millisecond)
	def(&d.SaveEvery, 2*time.Second)
	def(&d.PollWait, 20*time.Second)
	def(&d.Idle, 3*time.Minute)
	def(&d.MaxRun, 20*time.Minute)
	def(&d.Keep, 2*time.Minute)
	def(&d.RetryGap, time.Second)
	def(&d.Grace, 3*time.Minute)
	def(&d.Rest, 15*time.Minute)
	def(&d.AskWait, 2*time.Minute)
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logf == nil {
		d.Logf = func(string, ...any) {}
	}
	if d.OnUsage == nil {
		d.OnUsage = func(Usage) {}
	}
	if d.Client == nil {
		d.Client = &http.Client{}
	}
	e := &Engine{d: d, pool: newPool(d.Grace, d.Rest, d.Logf), empty: map[string]time.Time{}, cfg: Config{On: true, LimitUSD: DefaultLimitUSD}, consents: map[string]map[string]consent{},
		list: map[string]Summary{}, active: map[string]*job{}, jobs: map[string]*job{}}
	c := *d.Client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // seguir levaria a chave
	e.client = &c
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(d.Dir, 0o700)
	// configuração ou consentimento ilegível: volta ao mais seguro (desligado, sem permissão)
	if e.read(configFile, &e.cfg) != nil {
		e.cfg = Config{LimitUSD: DefaultLimitUSD}
	}
	if e.read(consentFile, &e.consents) != nil || e.consents == nil {
		e.consents = map[string]map[string]consent{}
	}
	if err := e.read(deletedFile, &e.deleted); err != nil {
		e.deleted = nil
		d.Logf("ia: %s ilegível", deletedFile)
	}
	if e.ledger, e.ledgerErr = readLedger(d.Dir); e.ledgerErr != nil {
		d.Logf("ia: %v", e.ledgerErr) // sem saber o gasto, nada é enviado
	}
	files, _ := filepath.Glob(filepath.Join(d.Dir, "c-*.json"))
	known := map[string]bool{}
	for _, f := range files {
		c, err := readConv(f)
		if err != nil {
			d.Logf("ia: conversa ilegível, deixada de lado: %s", filepath.Base(f))
			continue
		}
		if e.isDeleted(c.ID) { // o PC caiu entre anotar e apagar
			e.removeFiles(c.ID)
			continue
		}
		e.recover(c, known)
		e.list[c.ID] = c.summary()
	}
	e.settleOrphans(known)
	return e, nil
}

// recover: respostas que estavam em andamento quando o Studio fechou.
func (e *Engine) recover(c *Conversation, known map[string]bool) {
	changed := false
	for i := range c.Messages {
		m := &c.Messages[i]
		if !running(m.State) {
			continue
		}
		known[m.ID] = true
		called := m.State != StAccepted // "aceita": nunca chegou a chamar
		m.State, m.Code, m.Err = StInterrupted, "pc_fechou", "O Beth Studio do PC fechou no meio da resposta."
		if !called {
			m.Err = "O Beth Studio do PC fechou antes de enviar. Nada foi cobrado."
		}
		var cost micros
		if r, ok := e.ledger.Reserves[m.ID]; ok && called {
			cost = r.Max
		}
		if !m.Quota {
			m.Maybe, m.Estimate, m.CostUSD = called, called, toUSD(cost)
		}
		e.settle(m.ID, cost)
		changed = true
	}
	if changed {
		if err := e.save(c); err != nil {
			e.d.Logf("ia: não gravei a recuperação de uma conversa: %v", err)
		}
	}
}

// settleOrphans: reserva sem resposta conhecida (conversa apagada no meio, por exemplo). Na dúvida, conta
// como gasta: errar para mais não fura o limite.
func (e *Engine) settleOrphans(known map[string]bool) {
	for id, r := range e.ledger.clone().Reserves {
		if !known[id] {
			e.settle(id, r.Max)
		}
	}
}

// ---------------------------------------------------------------- disco

func (e *Engine) read(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(e.d.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (e *Engine) write(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return e.d.Write(filepath.Join(e.d.Dir, name), b)
}

func convFile(id string) string { return "c-" + id + ".json" }

func (e *Engine) save(c *Conversation) error { return e.write(convFile(c.ID), c) }

func readConv(path string) (*Conversation, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Conversation{}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if !idRe.MatchString(c.ID) || filepath.Base(path) != convFile(c.ID) {
		return nil, errors.New("conversa com id trocado")
	}
	return c, nil
}

// removeFiles apaga de verdade: o arquivo e qualquer temporário de gravação. Não há cópia em outro lugar.
func (e *Engine) removeFiles(id string) error {
	path := filepath.Join(e.d.Dir, convFile(id))
	tmps, _ := filepath.Glob(path + ".*")
	for _, t := range tmps {
		_ = os.Remove(t)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (e *Engine) isDeleted(id string) bool {
	for _, t := range e.deleted {
		if t.ID == id {
			return true
		}
	}
	return false
}

// load: a conversa em andamento é a da memória; as outras vêm do disco a cada vez.
func (e *Engine) load(id string) (*Conversation, *Error) {
	if !idRe.MatchString(id) {
		return nil, errNotFound
	}
	if e.isDeleted(id) {
		return nil, errDeleted
	}
	if j := e.active[id]; j != nil {
		return j.conv, nil
	}
	c, err := readConv(filepath.Join(e.d.Dir, convFile(id)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, fail(http.StatusInternalServerError, "ilegivel", "O PC não conseguiu ler esta conversa.")
	}
	return c, nil
}

// settle fecha uma reserva com o custo final. Se o disco recusar, a reserva continua contando.
func (e *Engine) settle(id string, cost micros) {
	r, ok := e.ledger.Reserves[id]
	if !ok {
		return
	}
	next := e.ledger.clone()
	delete(next.Reserves, id)
	next.Months[r.Month] += cost
	if err := e.write(ledgerFile, next); err != nil {
		e.d.Logf("ia: não gravei o gasto: %v", err)
		return
	}
	e.ledger = next
}

// ---------------------------------------------------------------- consulta

type ModelView struct {
	ID        string  `json:"id"`
	Name      string  `json:"nome"`
	In        float64 `json:"entrada,omitempty"` // US$ por 1 milhão de tokens; ausente = sem preço por token aqui
	Out       float64 `json:"saida,omitempty"`
	LongAbove int     `json:"longo_acima,omitempty"`
	LongIn    float64 `json:"longo_entrada,omitempty"`
	LongOut   float64 `json:"longo_saida,omitempty"`
}

type ProviderView struct {
	ID      string      `json:"id"`
	Name    string      `json:"nome"`
	Company string      `json:"empresa"`
	Privacy string      `json:"politica"`
	Spend   string      `json:"gasto_em"`
	Consent bool        `json:"consentimento"`
	Version int         `json:"consentimento_versao"`
	Notices []string    `json:"avisos,omitempty"` // o consentimento tem de mostrar
	Models  []ModelView `json:"modelos"`
	// só nas origens do programa oficial (prog.go)
	Kind     string `json:"tipo,omitempty"`         // "conta" | "provedor"; ausente = chave de API
	Uses     string `json:"uso,omitempty"`          // o que a conversa gasta
	More     int    `json:"mais_modelos,omitempty"` // quantos só vêm na lista completa
	SiteOnly bool   `json:"so_site,omitempty"`      // politica é só o site da empresa
}

type Unavailable struct {
	ID   string `json:"id"`
	Name string `json:"nome"`
	Why  string `json:"motivo"`
}

type Spend struct {
	Month       string  `json:"mes"`
	LimitUSD    float64 `json:"limite_usd"`
	SpentUSD    float64 `json:"gasto_usd"`
	ReservedUSD float64 `json:"reservado_usd"`
}

type Catalog struct {
	Version        int            `json:"versao"`
	On             bool           `json:"ligado"`
	ConsentVersion int            `json:"consentimento_versao"`
	PricesAt       string         `json:"precos_em"`
	MaxOutput      int            `json:"resposta_max_tokens"`
	MaxText        int            `json:"texto_max"`
	Providers      []ProviderView `json:"provedores"`
	Unavailable    []Unavailable  `json:"indisponiveis"` // têm chave, mas ela não serve ou o PC bloqueou
	Accepted       []string       `json:"aceitos"`       // nomes de quem pode ser usado com uma chave de API
	Spend          Spend          `json:"gasto"`
}

func (e *Engine) spend() Spend {
	m := monthOf(e.d.Now())
	return Spend{Month: m, LimitUSD: e.cfg.LimitUSD, SpentUSD: toUSD(e.ledger.Months[m]), ReservedUSD: toUSD(e.ledger.reserved())}
}

// usable: por que o provedor não pode ser usado agora ("" = pode).
func (e *Engine) usable(p *Provider) string {
	if e.cfg.Blocked[p.ID] {
		return "Desligado para a conversa no PC."
	}
	if p.src != nil {
		if until, ok := e.empty[p.ID]; ok && e.d.Now().Before(until) {
			return "Sem cota por enquanto. Volta " + untilText(until, e.d.Now()) + "."
		}
		return p.src.Why
	}
	key := e.d.Key(p.ID)
	if key == "" {
		return "Sem chave de API guardada no PC."
	}
	return apiKeyProblem(p.ID, key)
}

func (e *Engine) hasConsent(device, provider string) bool {
	return e.consents[device][provider].Version == e.ConsentVersionOf(provider)
}

// Catalog: o que o app mostra. Com all, também os modelos que só cabem numa lista com busca.
func (e *Engine) Catalog(device string, all bool) Catalog {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := Catalog{Version: APIVersion, On: e.cfg.On, ConsentVersion: ConsentVersion, PricesAt: PricesCheckedAt, MaxOutput: MaxOutput, MaxText: MaxText,
		Providers: []ProviderView{}, Unavailable: []Unavailable{}, Accepted: []string{}, Spend: e.spend()}
	if !c.On {
		return c
	}
	var resting []string
	used := map[string]bool{}
	for _, s := range e.list {
		used[s.Provider+"|"+s.Model] = true
	}
	for _, p := range e.providers() {
		if p.src == nil {
			c.Accepted = append(c.Accepted, p.Name)
		}
		why := e.usable(p)
		// Sem cota por enquanto: vai também em `provedores`, no fim. Um app anterior não olha `indisponiveis` ao
		// escolher o modelo, e sem a origem na lista passaria a conversa para outra empresa sozinho.
		empty := why != "" && p.src != nil && p.src.Why == "" && !e.cfg.Blocked[p.ID]
		if empty {
			resting = append(resting, p.ID)
		}
		if why != "" {
			if p.src != nil || e.d.Key(p.ID) != "" { // sem chave, não é assunto da pessoa
				c.Unavailable = append(c.Unavailable, Unavailable{p.ID, p.Name, why})
			}
			if !empty {
				continue
			}
		}
		v := ProviderView{Version: p.consentVersion(), Notices: p.Notices, ID: p.ID, Name: p.Name, Company: p.Company, Privacy: p.Privacy, Spend: p.Spend, Consent: e.hasConsent(device, p.ID)}
		if p.src != nil {
			v.Kind, v.Uses, v.SiteOnly = p.src.Kind, p.src.Uses, p.src.SiteOnly
		}
		for _, m := range p.Models {
			if m.Extra && !all && !used[p.ID+"|"+m.ID] {
				v.More++
				continue
			}
			v.Models = append(v.Models, ModelView{m.ID, m.Name, m.Short.In, m.Short.Out, m.LongAbove, m.Long.In, m.Long.Out})
		}
		c.Providers = append(c.Providers, v)
	}
	sort.SliceStable(c.Providers, func(i, j int) bool { return !hasStr(resting, c.Providers[i].ID) && hasStr(resting, c.Providers[j].ID) })
	return c
}

// List: as mais novas primeiro, antes de `before` (ms; 0 = do começo). Os ids apagados vão junto para o
// aparelho apagar a cópia dele.
func (e *Engine) List(before int64, n int) (out []Summary, more bool, deleted []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out = []Summary{}
	for id, s := range e.list {
		if before == 0 || s.Updated < before {
			j := e.active[id]
			s.Running = j != nil && j.ended.IsZero()
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Updated != out[j].Updated {
			return out[i].Updated > out[j].Updated
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > n {
		// quem tem a mesma hora da última vai junto: a página seguinte começa antes dela
		cut := n
		for cut < len(out) && out[cut].Updated == out[n-1].Updated {
			cut++
		}
		more = cut < len(out)
		out = out[:cut]
	}
	deleted = []string{}
	for _, t := range e.deleted {
		deleted = append(deleted, t.ID)
	}
	return out, more, deleted
}

// view: cópia para sair da trava, sem o campo interno.
func (e *Engine) view(c *Conversation) *Conversation {
	v := *c
	v.Messages = make([]Message, len(c.Messages))
	j := e.active[c.ID]
	for i, m := range c.Messages {
		m.Sum = ""
		if running(m.State) && (j == nil || j.id != m.ID) { // a gravação do fim falhou e o arquivo ficou para trás
			m.State, m.Maybe = StInterrupted, true
		}
		v.Messages[i] = m
	}
	return &v
}

func (e *Engine) Get(id string) (*Conversation, *Error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.load(id)
	if err != nil {
		return nil, err
	}
	return e.view(c), nil
}

// ---------------------------------------------------------------- mudanças pequenas

func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return oneLine(s, maxTitle)
}

func (e *Engine) Rename(id, title string) (*Conversation, *Error) {
	title = cleanTitle(title)
	if title == "" {
		return nil, fail(http.StatusBadRequest, "pedido", "Dê um nome à conversa.")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.load(id)
	if err != nil {
		return nil, err
	}
	old := c.Title
	c.Title = title
	if e.save(c) != nil {
		c.Title = old
		return nil, fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu gravar o nome.")
	}
	e.touch(c)
	return e.view(c), nil
}

func (e *Engine) touch(c *Conversation) { e.list[c.ID] = c.summary() }

// Delete apaga a conversa do PC e para a resposta dela. O id fica anotado (só o id): um envio repetido de
// outro aparelho não a traz de volta.
func (e *Engine) Delete(id string) *Error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !idRe.MatchString(id) {
		return errNotFound
	}
	return e.deleteLocked(id)
}

func (e *Engine) deleteLocked(id string) *Error {
	disk := fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu apagar a conversa. Tente de novo.")
	if !e.isDeleted(id) {
		next := append(append([]tombstone(nil), e.deleted...), tombstone{id, e.d.Now().UnixMilli()})
		if len(next) > maxTombstones {
			next = next[len(next)-maxTombstones:]
		}
		if e.write(deletedFile, next) != nil {
			return disk
		}
		e.deleted = next
	}
	if j := e.active[id]; j != nil {
		j.dropped = true
		j.cancel(errGone)
		delete(e.active, id)
	}
	for rid, j := range e.jobs { // o texto sai da memória também
		if j.conv.ID == id {
			j.events = nil
			delete(e.jobs, rid)
			j.wake()
		}
	}
	e.pool.forget(id) // o programa também tinha o texto na memória
	delete(e.list, id)
	if err := e.removeFiles(id); err != nil {
		e.d.Logf("ia: não apaguei uma conversa: %v", err)
		return disk
	}
	return nil
}

func (e *Engine) DeleteAll() *Error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var first *Error
	ids := make([]string, 0, len(e.list))
	for id := range e.list {
		ids = append(ids, id)
	}
	for _, id := range ids {
		if err := e.deleteLocked(id); err != nil && first == nil {
			first = err
		}
	}
	// conversa ilegível não está na lista, mas também é texto da pessoa
	left, _ := filepath.Glob(filepath.Join(e.d.Dir, "c-*.json*"))
	for _, f := range left {
		if err := os.Remove(f); err != nil && first == nil {
			first = fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu apagar tudo. Tente de novo.")
		}
	}
	return first
}

func (e *Engine) SetConsent(device, provider string, yes bool) *Error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.provider(provider) == nil || device == "" {
		return fail(http.StatusBadRequest, "provedor", "Provedor desconhecido.")
	}
	next := map[string]map[string]consent{}
	for d, m := range e.consents {
		if d != device && e.d.Alive != nil && !e.d.Alive(d) {
			continue // aparelho que saiu
		}
		next[d] = map[string]consent{}
		for p, c := range m {
			next[d][p] = c
		}
	}
	if next[device] == nil {
		next[device] = map[string]consent{}
	}
	if yes {
		next[device][provider] = consent{At: e.d.Now().UnixMilli(), Version: e.ConsentVersionOf(provider)}
	} else {
		delete(next[device], provider)
	}
	if e.write(consentFile, next) != nil {
		if !yes { // retirar vale na hora, mesmo sem disco
			e.consents = next
		}
		return fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu gravar a sua escolha.")
	}
	e.consents = next
	return nil
}

func (e *Engine) Config() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

func (e *Engine) SetConfig(c Config) *Error {
	if !(c.LimitUSD >= 0 && c.LimitUSD <= 1000) { // recusa NaN também
		return fail(http.StatusBadRequest, "pedido", "O limite deve ficar entre US$ 0 e US$ 1.000.")
	}
	for id := range c.Blocked {
		// uma origem do PC pode ter sumido (programa desinstalado): o bloqueio dela não atrapalha os outros
		if e.provider(id) == nil && !progID(id) {
			return fail(http.StatusBadRequest, "provedor", "Provedor desconhecido.")
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.write(configFile, c) != nil {
		return fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu gravar a configuração.")
	}
	e.cfg = c
	e.pool.forget("") // o que foi desligado não fica aberto
	return nil
}

// AdminView: o que a tela do PC mostra.
type AdminView struct {
	On          bool            `json:"ligado"`
	Spend       Spend           `json:"gasto"`
	LedgerError string          `json:"gasto_erro,omitempty"`
	Count       int             `json:"conversas"`
	Dir         string          `json:"pasta"`
	Providers   []AdminProvider `json:"provedores"`
}

type AdminProvider struct {
	ID      string `json:"id"`
	Name    string `json:"nome"`
	Allowed bool   `json:"liberado"`
	Why     string `json:"motivo,omitempty"` // da chave; "" = serve
}

func (e *Engine) Admin() AdminView {
	e.mu.Lock()
	defer e.mu.Unlock()
	v := AdminView{On: e.cfg.On, Spend: e.spend(), Count: len(e.list), Dir: e.d.Dir}
	if e.ledgerErr != nil {
		v.LedgerError = fmt.Sprintf("O registro de gasto (%s) está ilegível: nada é enviado até o arquivo ser corrigido ou apagado e o Studio reaberto.", ledgerFile)
	}
	for _, p := range e.providers() {
		a := AdminProvider{ID: p.ID, Name: p.Name, Allowed: !e.cfg.Blocked[p.ID]}
		if p.src != nil {
			if a.Why = p.src.Uses; p.src.Why != "" {
				a.Why = p.src.Why
			}
		} else if key := e.d.Key(p.ID); key == "" {
			a.Why = "Sem chave de API guardada em Provedores de IA."
		} else {
			a.Why = apiKeyProblem(p.ID, key)
		}
		v.Providers = append(v.Providers, a)
	}
	return v
}

// DropDevices para as respostas dos aparelhos que saíram.
func (e *Engine) DropDevices(alive func(string) bool) {
	e.mu.Lock()
	var out []*job
	for _, j := range e.active {
		out = append(out, j)
	}
	e.mu.Unlock()
	for _, j := range out {
		if !alive(j.device) {
			j.cancel(errGone)
		}
	}
	e.pool.forget("")
}

// ---------------------------------------------------------------- envio

type SendReq struct {
	ID       string `json:"id"` // nasce no celular; repetir o mesmo id não envia de novo
	Rev      int    `json:"revisao"`
	Text     string `json:"texto"`
	Provider string `json:"provedor"`
	Model    string `json:"modelo"`
	Redo     string `json:"refazer"`    // gerar de novo a resposta com este id, sem texto novo
	CanAsk   bool   `json:"permissoes"` // o app mostra Permitir/Negar; um anterior não manda
}

type SendRes struct {
	Reply string `json:"resposta_id"`
	Rev   int    `json:"revisao"`
	Title string `json:"titulo"`
	Warn  bool   `json:"quase_cheia,omitempty"` // a conversa está perto do tamanho máximo
	Again bool   `json:"repetido,omitempty"`
}

func (q SendReq) sum() string {
	h := sha256.New()
	for _, s := range []string{q.Text, q.Provider, q.Model, q.Redo} {
		fmt.Fprintf(h, "%d:%s|", len(s), s)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (e *Engine) Send(device, convID string, q SendReq) (SendRes, *Error) {
	bad := func(msg string) (SendRes, *Error) { return SendRes{}, fail(http.StatusBadRequest, "pedido", msg) }
	if !idRe.MatchString(convID) || !idRe.MatchString(q.ID) || device == "" {
		return bad("Pedido inválido.")
	}
	if (q.Redo == "") == (strings.TrimSpace(q.Text) == "") || !utf8.ValidString(q.Text) {
		return bad("Pedido inválido.")
	}
	if len(q.Text) > MaxText {
		return SendRes{}, fail(http.StatusRequestEntityTooLarge, "texto_grande", "A mensagem é grande demais.")
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.sweep()
	c, lerr := e.load(convID)
	if lerr != nil && lerr != errNotFound {
		return SendRes{}, lerr
	}
	sum := q.sum()
	if c != nil {
		if m := c.byReq(q.ID); m != nil { // repetição: o que já foi aceito, mesmo que algo tenha mudado depois
			if m.Sum != sum {
				return SendRes{}, fail(http.StatusConflict, "id_usado", "Este envio já foi usado por outra mensagem.")
			}
			return SendRes{Reply: m.ID, Rev: c.Rev, Title: c.Title, Again: true}, nil
		}
	}

	// --- pode?
	if !e.cfg.On {
		return SendRes{}, fail(http.StatusForbidden, "desligado", "A conversa com IA está desligada no PC.")
	}
	p := e.provider(q.Provider)
	if p == nil {
		return SendRes{}, fail(http.StatusForbidden, "provedor", "Este provedor não serve para a conversa.")
	}
	if why := e.usable(p); why != "" {
		if _, ok := e.empty[p.ID]; ok && p.src != nil && p.src.Why == "" {
			why += otherSource
		}
		return SendRes{}, fail(http.StatusForbidden, "provedor", p.Name+": "+why)
	}
	model := p.model(q.Model)
	if model == nil {
		return SendRes{}, fail(http.StatusForbidden, "modelo", "Este modelo não está na lista aprovada.")
	}
	if !e.hasConsent(device, p.ID) {
		return SendRes{}, fail(http.StatusForbidden, "consentimento", "Falta a sua permissão para enviar texto a "+p.Name+".")
	}
	if e.d.Alive != nil && !e.d.Alive(device) {
		return SendRes{}, fail(http.StatusUnauthorized, "login", "Este aparelho foi desconectado no PC.")
	}
	if e.active[convID] != nil {
		return SendRes{}, fail(http.StatusConflict, "ocupada", "Espere a resposta terminar, ou toque em Parar.")
	}
	if len(e.active) >= maxActive {
		return SendRes{}, fail(http.StatusTooManyRequests, "muitas", "Já há duas respostas em andamento. Espere uma terminar.")
	}
	now := e.d.Now().UnixMilli()
	if c == nil {
		if q.Rev != 0 || q.Redo != "" {
			return SendRes{}, errNotFound
		}
		c = &Conversation{ID: convID, Title: oneLine(cleanTitle(q.Text), 48), Created: now}
	} else if q.Rev != c.Rev {
		x := fail(http.StatusConflict, "revisao", "A conversa mudou em outro aparelho.")
		x.Data = map[string]any{"revisao": c.Rev}
		return SendRes{}, x
	}

	// --- a conversa como vai ficar
	reply := Message{ID: convID + "." + randHex(6), Role: "modelo", At: now, Provider: p.ID, Model: model.ID, State: StAccepted, Req: q.ID, Sum: sum, Quota: p.src != nil}
	if q.Redo != "" {
		if len(c.Messages) == 0 {
			return SendRes{}, errNotFound
		}
		last := &c.Messages[len(c.Messages)-1]
		if last.ID != q.Redo || last.Role != "modelo" {
			return SendRes{}, fail(http.StatusConflict, "revisao", "Só a última resposta pode ser gerada de novo.")
		}
		last.Replaced = true
		reply.ReplyTo = last.ReplyTo
	} else {
		u := Message{ID: q.ID, Role: "pessoa", Text: q.Text, At: now}
		c.Messages = append(c.Messages, u)
		reply.ReplyTo = u.ID
	}
	hist := c.history()
	size := histBytes(hist)
	room := model.maxHistory()
	if size > room {
		msg := "A conversa ficou grande demais para continuar. Comece uma nova."
		if size <= MaxHistory {
			msg = "A conversa ficou grande demais para este modelo. Escolha outro ou comece uma nova."
		}
		return SendRes{}, fail(http.StatusRequestEntityTooLarge, "conversa_longa", msg)
	}

	// --- cabe no limite? A cota da pessoa no programa dela não é dinheiro daqui.
	if e.ledgerErr != nil && p.src == nil {
		return SendRes{}, fail(http.StatusInternalServerError, "gasto_ilegivel", "O PC não conseguiu ler o registro de gasto. Nada foi enviado.")
	}
	most := model.maxCost(hist)
	month := monthOf(e.d.Now())
	if limit := micros(e.cfg.LimitUSD * 1e6); e.ledger.Months[month]+e.ledger.reserved()+most > limit && p.src == nil {
		x := fail(http.StatusPaymentRequired, "limite", "Este envio pode passar do limite do mês. Nada foi enviado.")
		x.Data = map[string]any{"gasto": e.spend(), "maximo_usd": toUSD(most)}
		return SendRes{}, x
	}

	// --- reserva e conversa no disco ANTES de chamar
	if p.src == nil {
		next := e.ledger.clone()
		next.Reserves[reply.ID] = reserve{Month: month, Max: most}
		if err := e.write(ledgerFile, next); err != nil {
			e.d.Logf("ia: não gravei a reserva: %v", err)
			return SendRes{}, errDisk
		}
		e.ledger = next
	}
	c.Messages = append(c.Messages, reply)
	c.Rev++
	c.Updated, c.Provider, c.Model = now, p.ID, model.ID
	if err := e.save(c); err != nil {
		e.d.Logf("ia: não gravei a conversa: %v", err)
		e.settle(reply.ID, 0)
		return SendRes{}, errDisk
	}
	e.touch(c)

	ctx, cancel := context.WithCancelCause(context.Background()) // não depende da conexão do celular
	j := &job{conv: c, id: reply.ID, device: device, prov: p, model: model, key: e.keyOf(p), hist: hist, max: most, cancel: cancel, changed: make(chan struct{}), canAsk: q.CanAsk}
	e.active[convID], e.jobs[reply.ID] = j, j
	go e.run(ctx, j)
	return SendRes{Reply: reply.ID, Rev: c.Rev, Title: c.Title, Warn: size > room*3/4}, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// sweep esquece as respostas que acabaram há tempo: o texto está no arquivo.
func (e *Engine) sweep() {
	for id, j := range e.jobs {
		if !j.ended.IsZero() && e.d.Now().Sub(j.ended) > e.d.Keep {
			delete(e.jobs, id)
		}
	}
}

// Stop encerra a resposta. Já terminada: não faz nada.
func (e *Engine) Stop(reply string) *Error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if j := e.jobs[reply]; j != nil {
		j.cancel(errStop)
		return nil
	}
	_, _, err := e.reply(reply)
	return err
}

// reply acha uma resposta pelo id, que começa com o id da conversa.
func (e *Engine) reply(id string) (*Conversation, *Message, *Error) {
	conv, _, _ := strings.Cut(id, ".")
	c, err := e.load(conv)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range e.view(c).Messages {
		if m.ID == id && m.Role == "modelo" {
			return c, &m, nil
		}
	}
	return nil, nil, errNotFound
}

// Poll devolve os eventos depois de `after`. Sem novidade, espera.
func (e *Engine) Poll(ctx context.Context, reply string, after int) (Poll, *Error) {
	timer := time.NewTimer(e.d.PollWait)
	defer timer.Stop()
	for {
		e.mu.Lock()
		j := e.jobs[reply]
		if j == nil || after > len(j.events) || after < 0 {
			_, m, err := e.reply(reply)
			if err != nil {
				e.mu.Unlock()
				return Poll{}, err
			}
			p := Poll{Events: []Event{}, State: m.State, End: !running(m.State), Restart: true, Msg: m}
			if j != nil {
				p.Last = len(j.events)
				m.Text = strings.TrimSuffix(m.Text, j.pending.String()) // o resto vem nos próximos eventos
			}
			e.mu.Unlock()
			return p, nil
		}
		p := Poll{Events: append([]Event{}, j.events[after:]...), Last: len(j.events), End: !j.ended.IsZero(), State: j.conv.find(j.id).State}
		changed := j.changed
		e.mu.Unlock()
		if len(p.Events) > 0 || p.End {
			return p, nil
		}
		select {
		case <-changed:
		case <-timer.C:
			return p, nil
		case <-ctx.Done():
			return p, nil
		}
	}
}

// ---------------------------------------------------------------- a resposta

func (j *job) wake() {
	close(j.changed)
	j.changed = make(chan struct{})
}

// flush transforma o texto acumulado num evento.
func (j *job) flush() {
	if j.pending.Len() == 0 {
		return
	}
	j.events = append(j.events, Event{N: len(j.events) + 1, Type: "texto", Text: j.pending.String()})
	j.pending.Reset()
	j.wake()
}

func (e *Engine) setState(j *job, st string) error {
	m := j.conv.find(j.id)
	m.State = st
	if j.dropped {
		return nil
	}
	return e.save(j.conv)
}

func (e *Engine) onText(j *job, s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := j.conv.find(j.id)
	first := m.State != StReceiving
	m.State = StReceiving
	m.Text += s
	j.pending.WriteString(s)
	j.dirty = true
	if first {
		j.flush() // as primeiras palavras aparecem já
	}
}

// tick solta o texto em blocos e o grava de tempos em tempos, para uma queda do PC perder pouco.
func (e *Engine) tick(j *job, done <-chan struct{}) {
	flush, save := time.NewTicker(e.d.Flush), time.NewTicker(e.d.SaveEvery)
	defer flush.Stop()
	defer save.Stop()
	for {
		select {
		case <-done:
			return
		case <-flush.C:
			e.mu.Lock()
			if j.ended.IsZero() {
				j.flush()
			}
			e.mu.Unlock()
		case <-save.C:
			e.mu.Lock()
			if j.ended.IsZero() && j.dirty && !j.dropped && e.save(j.conv) == nil {
				j.dirty = false
			}
			e.mu.Unlock()
		}
	}
}

func (e *Engine) run(ctx context.Context, j *job) {
	defer j.cancel(nil)
	ctx, stop := context.WithTimeout(ctx, e.d.MaxRun)
	defer stop()
	done := make(chan struct{})
	defer close(done)

	e.mu.Lock()
	err := error(nil)
	if ctx.Err() == nil {
		err = e.setState(j, StCalling)
	}
	e.mu.Unlock()
	if err != nil {
		e.finish(j, outcome{state: StFailed, code: "disco", msg: errDisk.Msg}, 0)
		return
	}
	go e.tick(j, done)

	start := time.Now()
	var o outcome
	for dials, waits := 0, 0; ; {
		if ctx.Err() != nil {
			o = cutOutcome(ctx, j.prov, false, false)
			break
		}
		start = time.Now()
		if j.prov.src != nil {
			o = e.pool.ask(ctx, j.conv.ID, j.prov, j.model, j.hist, e.d.Idle, sink{
				text:   func(s string) { e.onText(j, s) },
				using:  func(s string) { e.onUsing(j, s) },
				decide: func(ctx context.Context, a Ask) decision { return e.onAsk(ctx, j, a) },
			})
			break
		}
		o = e.call(ctx, j.prov, j.model, j.key, j.hist, func(s string) { e.onText(j, s) })
		var gap time.Duration
		switch {
		case !o.sent && o.code == "rede" && dials < 2: // nem conectou: repetir é seguro
			dials++
			gap = e.d.RetryGap * time.Duration(dials)
		case o.code == "muitos_pedidos" && o.state == StFailed && o.retry > 0 && o.retry <= 30*time.Second && waits < 1: // recusado antes de gerar
			waits++
			gap = o.retry
		}
		if gap == 0 {
			break
		}
		select {
		case <-time.After(gap):
		case <-ctx.Done():
		}
	}
	e.finish(j, o, time.Since(start))
}

// stoppedTokensPerSec: teto da velocidade de um modelo, para estimar o que foi gerado até a pessoa parar.
const stoppedTokensPerSec = 400

// costOf: quanto contar. Com os tokens do provedor, o valor exato; sem eles, para mais.
func (j *job) costOf(o outcome, text string, took time.Duration) (cost micros, u usage, estimate bool) {
	switch {
	case o.usage != nil:
		return j.model.cost(*o.usage), *o.usage, false
	case !o.charge:
		return 0, usage{}, false
	case o.state == StStopped:
		// a conexão foi encerrada por nós: o provedor gerou no máximo isto
		u = usage{in: o.in, out: min(MaxOutput, max(len(text), int(took.Seconds()*stoppedTokensPerSec)))}
		if u.in == 0 {
			u.in = maxIn(j.hist)
		}
		return min(j.max, j.model.cost(u)), u, true
	}
	return j.max, usage{}, true // cortada: não há como saber até onde o provedor foi
}

func (e *Engine) finish(j *job, o outcome, took time.Duration) {
	e.mu.Lock()
	m := j.conv.find(j.id)
	cost, u, est := j.costOf(o, m.Text, took)
	m.State, m.Note, m.Code, m.Err = o.state, o.note, o.code, o.msg
	m.In, m.Out, m.CostUSD, m.Estimate, m.Maybe = u.in, u.out, toUSD(cost), est, est
	if o.code == "cota" && !o.until.IsZero() {
		e.empty[j.prov.ID] = o.until
	}
	j.conv.Updated = e.d.Now().UnixMilli()
	e.settle(j.id, cost)
	if !j.dropped {
		e.touch(j.conv)
	}
	unsaved := !j.dropped && e.save(j.conv) != nil
	if !unsaved {
		e.end(j)
		e.release(j)
	}
	e.mu.Unlock()

	e.d.Logf("ia: resposta %s provedor=%s modelo=%s codigo=%s custo=%.6f estimado=%v ms=%d", o.state, j.prov.ID, j.model.ID, o.code, toUSD(cost), est, took.Milliseconds())
	if cost > 0 || o.sent {
		e.d.OnUsage(Usage{Provider: j.prov.ID, Model: j.model.ID, In: u.in, Out: u.out, CostUSD: toUSD(cost), Rates: j.model.rates(u.in), Estimated: est, OK: o.state == StDone, Code: o.code, Took: took})
	}
	// disco cheio no fim: a conversa continua na memória e a gravação é tentada de novo
	for i := 1; unsaved; i++ {
		time.Sleep(min(time.Duration(i)*e.d.RetryGap, 30*time.Second))
		e.mu.Lock()
		unsaved = !j.dropped && e.save(j.conv) != nil
		if !unsaved || i == 1 {
			e.end(j) // a tela não espera o disco
		}
		if unsaved && i >= 20 {
			e.d.Logf("ia: desisti de gravar o fim de uma resposta")
			unsaved = false
		}
		if !unsaved {
			e.release(j)
		}
		e.mu.Unlock()
	}
}

// end: o último evento.
func (e *Engine) end(j *job) {
	if !j.ended.IsZero() {
		return
	}
	j.flush()
	m := *j.conv.find(j.id)
	m.Sum = ""
	j.events = append(j.events, Event{N: len(j.events) + 1, Type: "fim", Msg: &m})
	j.ended = e.d.Now()
	j.key = ""
	j.wake()
}

// release deixa a conversa livre para outro envio. Só depois de gravada: antes disso o arquivo está velho.
func (e *Engine) release(j *job) {
	if e.active[j.conv.ID] == j {
		delete(e.active, j.conv.ID)
	}
}
