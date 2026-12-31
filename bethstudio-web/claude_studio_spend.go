package main

// claude_studio_spend.go — o painel de uso de um provedor, para quem publica isso numa API
// (cstCatalogItem.panel; hoje só o OpenCheap):
//
//	GET  /api/claude-studio/spend?id=<provedor>&dias=1|7|30 -> cstSpendView
//	POST /api/claude-studio/spend-key {id, key}             -> cstSpendView (key "" = remover)
//
// Precisa de uma chave própria, a de gerenciamento, que não é a dos modelos. Ela é testada antes
// de ser guardada, fica no cofre, só vai no cabeçalho e só ao endereço fixo do catálogo; nunca
// volta à página nem vai a log ou erro. Aqui só há GET: nada muda na conta. Sem a chave, ou quando
// a consulta falha, valem as medidas do Router (claude_router_stats.go). Nada roda sozinho.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// cstPanel: onde um provedor publica o uso da conta. Hoje com o formato do OpenCheap
// (app.opencheap.si/api/v1/openapi.json, 31/12/2026): /usage, /balance e /whoami.
type cstPanel struct {
	api      string // sem a barra no fim
	site     string // o painel deles
	keysURL  string // onde a chave é criada
	keyWhere string // o caminho até ela, no site
	keyStart string // o começo da chave de gerenciamento
	modelKey string // o começo da chave de modelos, que não serve aqui
}

const cstSpendTTL = time.Minute

type cstSpendRow struct {
	Name     string  `json:"name"` // o dia (AAAA-MM-DD), o modelo ou a chave
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	USD      float64 `json:"usd"`
}

type cstSpend struct {
	Total  cstSpendRow   `json:"total"`
	Days   []cstSpendRow `json:"days"`
	Models []cstSpendRow `json:"models"`
	Keys   []cstSpendRow `json:"keys"`
}

type cstSpendView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Days     int    `json:"days"`
	Site     string `json:"site"`
	KeysURL  string `json:"keys_url"`
	KeyWhere string `json:"key_where"`
	KeyStart string `json:"key_start"`
	HasKey   bool   `json:"has_key"`
	Balance  string `json:"balance,omitempty"`
	// Measured: os números são do Router neste PC (dias daqui, sem dinheiro), não do provedor (dias UTC)
	Measured bool      `json:"measured"`
	Data     *cstSpend `json:"data"` // nil = o Router ainda não mediu nada
	At       int64     `json:"at"`
	Error    string    `json:"error,omitempty"` // por que a consulta ao provedor falhou
	Code     string    `json:"code,omitempty"`
	// Warn: a chave recém-guardada pode mais do que ler
	Warn string `json:"warn,omitempty"`
}

func cstPanelOf(p cstProvider) *cstPanel {
	if c := cstServerOf(p.BaseURL); c != nil {
		return c.panel
	}
	return nil
}

func cstPanelVaultKey(id string) string { return cstVaultKey(id) + ":painel" }

func cstPanelKey(id string) string {
	k, _ := secrets.get(cstPanelVaultKey(id), nil)
	return k
}

// cstPanelForget apaga a chave de gerenciamento, se houver.
func cstPanelForget(id string) error {
	if cstPanelKey(id) == "" {
		return nil
	}
	return secrets.set(cstPanelVaultKey(id), "")
}

// cstPanelGet: um GET com a chave de gerenciamento. O erro é sempre um *cstError.
func cstPanelGet(ctx context.Context, name string, pn *cstPanel, key, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pn.api+path, nil)
	if err != nil {
		return &cstError{"rede", "Endereço inválido."}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "beth-studio")
	res, err := cstHTTP.Do(req) // não segue redirecionamento
	if err != nil {
		return &cstError{"rede", cstNetErr(err)}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return &cstError{"rede", cstNetErr(err)}
	}
	if res.StatusCode == 200 {
		if json.Unmarshal(b, out) != nil {
			return &cstError{"formato", name + " respondeu num formato que o Studio não conhece."}
		}
		return nil
	}
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	switch {
	case e.Error.Code == "wrong_key_type" || e.Error.Code == "customer_key":
		return &cstError{"outra_chave", "Esta não é a chave de gerenciamento do " + name + "."}
	case res.StatusCode == 401:
		return &cstError{"recusada", name + " recusou a chave de gerenciamento. Ela está errada ou foi apagada no site."}
	case res.StatusCode == 403:
		return &cstError{"escopo", "A chave de gerenciamento não tem permissão para ler o uso da conta. Crie outra com permissão de leitura (read)."}
	case res.StatusCode == 429:
		return &cstError{"limite", name + " pediu para esperar: consultas demais agora. Tente de novo em um minuto."}
	case res.StatusCode >= 500:
		return &cstError{"servidor", fmt.Sprintf("%s está com problema agora (erro %d).", name, res.StatusCode)}
	}
	return &cstError{"formato", fmt.Sprintf("%s não aceitou a consulta (erro %d).", name, res.StatusCode)}
}

// cstPanelUsage lê o uso dos últimos dias UTC, o de hoje incluído.
func cstPanelUsage(ctx context.Context, name string, pn *cstPanel, key string, days int) (*cstSpend, error) {
	type num struct {
		Requests int64   `json:"requests"`
		Tokens   int64   `json:"tokens"`
		USD      float64 `json:"spendUsd"`
	}
	var r struct {
		Totals *num `json:"totals"`
		ByDay  []struct {
			Day string `json:"day"`
			num
		} `json:"byDay"`
		ByModel []struct {
			Model string `json:"model"`
			num
		} `json:"byModel"`
		ByKey []struct {
			Name string `json:"name"` // pode vir null
			num
		} `json:"byKey"`
	}
	if err := cstPanelGet(ctx, name, pn, key, fmt.Sprintf("/usage?days=%d", days), &r); err != nil {
		return nil, err
	}
	if r.Totals == nil || r.ByDay == nil {
		return nil, &cstError{"formato", name + " respondeu num formato que o Studio não conhece."}
	}
	row := func(name string, n num) cstSpendRow { return cstSpendRow{name, n.Requests, n.Tokens, n.USD} }
	s := &cstSpend{Total: row("", *r.Totals), Days: []cstSpendRow{}, Models: []cstSpendRow{}, Keys: []cstSpendRow{}}
	for _, x := range r.ByDay {
		s.Days = append(s.Days, row(x.Day, x.num))
	}
	for _, x := range r.ByModel {
		s.Models = append(s.Models, row(x.Model, x.num))
	}
	for _, x := range r.ByKey {
		s.Keys = append(s.Keys, row(x.Name, x.num))
	}
	return s, nil
}

// cstSpendRead: uma leitura guardada por cstSpendTTL. Vale só para a chave que a fez.
type cstSpendRead struct {
	key     string
	at      time.Time
	data    *cstSpend
	balance string
}

var cstSpendCache = struct {
	sync.Mutex
	m map[string]cstSpendRead // id#dias
}{m: map[string]cstSpendRead{}}

// cstSpendForget solta as leituras de um provedor, com a chave que elas guardam.
func cstSpendForget(id string) {
	cstSpendCache.Lock()
	defer cstSpendCache.Unlock()
	for k := range cstSpendCache.m {
		if strings.HasPrefix(k, id+"#") {
			delete(cstSpendCache.m, k)
		}
	}
}

func cstSpendFetch(ctx context.Context, p cstProvider, pn *cstPanel, key string, days int) (cstSpendRead, error) {
	at := fmt.Sprintf("%s#%d", p.ID, days)
	cstSpendCache.Lock()
	old, ok := cstSpendCache.m[at]
	cstSpendCache.Unlock()
	if ok && old.key == key && time.Since(old.at) < cstSpendTTL {
		return old, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r := cstSpendRead{key: key}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // sem o saldo, o resto do painel vale do mesmo jeito
		defer wg.Done()
		var b struct {
			USD *float64 `json:"balanceUsd"`
		}
		if cstPanelGet(ctx, p.Name, pn, key, "/balance", &b) == nil && b.USD != nil {
			r.balance = cstMoney(*b.USD, "USD")
		}
	}()
	data, err := cstPanelUsage(ctx, p.Name, pn, key, days)
	if err != nil {
		cancel()
	}
	wg.Wait()
	if err != nil {
		return r, err
	}
	r.data, r.at = data, time.Now()
	cstSpendCache.Lock()
	cstSpendCache.m[at] = r
	cstSpendCache.Unlock()
	return r, nil
}

func cstSpendOf(ctx context.Context, id string, days int) (cstSpendView, error) {
	p, err := cst.provider(id)
	if err != nil {
		return cstSpendView{}, err
	}
	pn := cstPanelOf(p)
	if pn == nil {
		return cstSpendView{}, errors.New("este provedor não publica o uso da conta")
	}
	key := cstPanelKey(id)
	v := cstSpendView{ID: id, Name: p.Name, Days: days, Site: pn.site, KeysURL: pn.keysURL, KeyWhere: pn.keyWhere, KeyStart: pn.keyStart, HasKey: key != ""}
	if key != "" {
		r, err := cstSpendFetch(ctx, p, pn, key, days)
		if err == nil {
			v.Data, v.Balance, v.At = r.data, r.balance, r.at.Unix()
			return v, nil
		}
		v.Error = err.Error()
		var ce *cstError
		if errors.As(err, &ce) {
			v.Code = ce.Code
		}
	}
	now := time.Now()
	v.Measured, v.At = true, now.Unix()
	cfg, _ := rtrLoad() // só para os nomes dos modelos
	v.Data = rtrReader.spend(rtrStatsDir(), now, days, id, &cfg)
	if mk := cstKey(id); key == "" && mk != "" && cstBalanceDue(p) { // o saldo a chave de modelos lê
		short, cancel := context.WithTimeout(ctx, 5*time.Second)
		cstFetchBalance(short, p, mk, false)
		cancel()
	}
	if b, ok := cstBalanceNow(p); ok {
		v.Balance = strings.TrimPrefix(b.Text, "saldo ")
	}
	return v, nil
}

// cstSpendSetKey testa e guarda a chave de gerenciamento; "" remove. Se o teste falha, nada muda.
func cstSpendSetKey(ctx context.Context, id, key string) (warn string, err error) {
	p, err := cst.provider(id)
	if err != nil {
		return "", err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		defer cstSpendForget(id)
		return "", cstPanelForget(id)
	}
	pn := cstPanelOf(p)
	if pn == nil {
		return "", errors.New("este provedor não publica o uso da conta")
	}
	if strings.HasPrefix(key, pn.modelKey) {
		return "", &cstError{"outra_chave", fmt.Sprintf("Esta é a chave dos modelos (%s…), que o Studio já usa para conversar. O painel precisa da outra, a de gerenciamento, que começa com %s e é criada em %s.", pn.modelKey, pn.keyStart, pn.keyWhere)}
	}
	if err := cstKeyOK(key); err != nil {
		return "", err
	}
	if !strings.HasPrefix(key, pn.keyStart) {
		return "", &cstError{"outra_chave", fmt.Sprintf("A chave de gerenciamento do %s começa com %s. Confira se copiou a chave inteira.", p.Name, pn.keyStart)}
	}
	test, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := cstPanelUsage(test, p.Name, pn, key, 1); err != nil {
		var ce *cstError
		if errors.As(err, &ce) {
			return "", &cstError{ce.Code, "A chave não foi guardada. " + ce.Msg}
		}
		return "", err
	}
	var who struct {
		Scope string `json:"scope"`
	}
	if cstPanelGet(test, p.Name, pn, key, "/whoami", &who) == nil && who.Scope == "write" {
		warn = "A chave funciona, mas também permite mudar a conta. O Studio só lê; por segurança, prefira uma chave só de leitura (read)."
	}
	// com o cadastro preso: enquanto o teste corria, o provedor pode ter sido apagado ou mudado de servidor
	cst.mu.Lock()
	defer cst.mu.Unlock()
	d, err := cst.loadLocked()
	if err != nil {
		return "", err
	}
	if now := d.find(id); now == nil || cstPanelOf(*now) != pn {
		return "", errors.New("o provedor mudou enquanto a chave era testada; ela não foi guardada")
	}
	if err := secrets.set(cstPanelVaultKey(id), key); err != nil {
		return "", err
	}
	cstSpendForget(id)
	return warn, nil
}

func cstSpendDays(s string) int {
	if d := map[string]int{"1": 1, "7": 7, "30": 30}[s]; d != 0 {
		return d
	}
	return 7
}

// spend: o que o Router mediu de um provedor, com as mesmas contas das Estatísticas: tentativas
// sem as canceladas; tokens de entrada, de cache e de saída. nil = nenhuma medida guardada.
func (s *rtrStore) spend(dir string, now time.Time, days int, provider string, cfg *rtrCfg) *cstSpend {
	kept := rtrStatsFiles(dir)
	if len(kept) == 0 {
		return nil
	}
	const layout = "2006-01-02"
	from, today := now.AddDate(0, 0, 1-days).Format(layout), now.Format(layout)
	out := &cstSpend{Days: []cstSpendRow{}, Models: []cstSpendRow{}, Keys: []cstSpendRow{}}
	since := max(from, rtrStatsRe.FindStringSubmatch(kept[0])[1]) // antes disso não é zero: ninguém mediu
	slot := map[string]int{}
	for i := days - 1; i >= 0; i-- {
		if day := now.AddDate(0, 0, -i).Format(layout); day >= since {
			slot[day] = len(out.Days)
			out.Days = append(out.Days, cstSpendRow{Name: day})
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	models := map[uint16]*cstSpendRow{}
	files := s.load(dir, from, today, now)
	who, unknown := s.id(provider), s.id("?")
	for _, f := range files {
		day, ok := slot[f.day]
		if !ok {
			continue
		}
		for i := range f.cells {
			c := &f.cells[i]
			if c.provider != who || c.flags&rtrIsCount != 0 || c.asked == 0 || c.asked == unknown {
				continue
			}
			if w := s.names[c.why]; w == rtrWhyCancel || w == rtrWhyLoop || w == rtrWhyFit {
				continue
			}
			m := models[c.model]
			if m == nil {
				m = &cstSpendRow{Name: s.names[c.model]}
				if x := cfg.model(m.Name); x != nil {
					m.Name = x.Name
				}
				models[c.model] = m
			}
			tokens := int64(c.in) + int64(c.read) + int64(c.write) + int64(c.sent)
			for _, r := range []*cstSpendRow{&out.Total, &out.Days[day], m} {
				r.Requests++
				r.Tokens += tokens
			}
		}
	}
	for _, m := range models {
		out.Models = append(out.Models, *m)
	}
	return out
}
