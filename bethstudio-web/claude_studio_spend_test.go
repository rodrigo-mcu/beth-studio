package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Chaves falsas, só para os testes.
const (
	spendFakeRead  = "kl_rs_falsa-leitura-1111"
	spendFakeWrite = "kl_rs_falsa-escrita-2222"
	spendFakeOther = "kl_rs_falsa-sem-escopo-3333"
	spendFakeModel = "kl_live_falsa-modelos-4444"
)

type spendLab struct {
	mu    sync.Mutex
	calls []string // método, caminho e parâmetros
	down  int      // status que o servidor passa a devolver
	bad   string   // corpo de /usage no lugar do certo
	id    string
	base  string // o Studio
	log   string
}

func (l *spendLab) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.calls
	l.calls = nil
	return out
}

// newSpendLab: o OpenCheap do catálogo com a API do painel num servidor falso, e as rotas do Studio.
func newSpendLab(t *testing.T) *spendLab {
	t.Helper()
	cstLab(t)
	l := &spendLab{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.calls = append(l.calls, r.Method+" "+r.URL.RequestURI())
		fail := func(st int, code string) {
			w.WriteHeader(st)
			_, _ = fmt.Fprintf(w, `{"error":{"code":%q,"message":"disse %s","requestId":"r"}}`, code, r.Header.Get("Authorization"))
		}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != "":
			fail(400, "invalid_request")
		case l.down == 302:
			http.Redirect(w, r, "/outro-lugar", http.StatusFound)
		case l.down != 0:
			fail(l.down, "internal")
		case key == spendFakeOther:
			fail(403, "insufficient_scope")
		case key != spendFakeRead && key != spendFakeWrite:
			fail(401, "invalid_key")
		case r.URL.Path == "/api/v1/whoami":
			_, _ = io.WriteString(w, map[bool]string{true: `{"scope":"write"}`, false: `{"scope":"read"}`}[key == spendFakeWrite])
		case r.URL.Path == "/api/v1/balance":
			_, _ = io.WriteString(w, `{"balanceUsd":25.741,"currency":"USD"}`)
		case r.URL.Path == "/api/v1/usage" && l.bad != "":
			_, _ = io.WriteString(w, l.bad)
		case r.URL.Path == "/api/v1/usage":
			_, _ = io.WriteString(w, `{"days":7,"totals":{"requests":12,"tokens":3400,"spendUsd":1.5},
				"byDay":[{"day":"2026-12-30","requests":2,"tokens":400,"spendUsd":0.5},{"day":"2026-12-31","requests":10,"tokens":3000,"spendUsd":1}],
				"byModel":[{"model":"m-1","requests":12,"tokens":3400,"spendUsd":1.5}],
				"byKey":[{"keyId":"k1","name":"default","requests":11,"tokens":3000,"spendUsd":1.4},{"keyId":"k2","name":null,"requests":1,"tokens":400,"spendUsd":0.1}]}`)
		default:
			fail(404, "not_found")
		}
	}))
	t.Cleanup(srv.Close)
	pn := cstCatalogByID(t, "opencheap").panel
	old, oldBal := pn.api, cstBalanceURLs
	pn.api, cstBalanceURLs = srv.URL+"/api/v1", func(cstProvider) []string { return nil }
	t.Cleanup(func() { pn.api, cstBalanceURLs = old, oldBal })

	id, err := cstSave(cstProvider{Name: "OpenCheap", Catalog: "opencheap", BaseURL: "https://api.opencheap.si", cstModels: cstModels{Main: "m-1"}}, spendFakeModel)
	cstMust(t, err)
	l.id = id
	s := &server{hub: &hub{}}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serveClaudeStudio(w, r, "") }))
	t.Cleanup(web.Close)
	l.base = web.URL + "/api/claude-studio"
	return l
}

func cstCatalogByID(t *testing.T, id string) *cstCatalogItem {
	t.Helper()
	for i := range cstCatalog {
		if cstCatalog[i].ID == id {
			return &cstCatalog[i]
		}
	}
	t.Fatal("sem " + id)
	return nil
}

// ask: GET com body "" ou POST. Nenhuma resposta pode levar uma chave.
func (l *spendLab) ask(t *testing.T, path, body string) (int, cstSpendView, string) {
	t.Helper()
	var res *http.Response
	var err error
	if body == "" {
		res, err = http.Get(l.base + path)
	} else {
		res, err = http.Post(l.base+path, "application/json", strings.NewReader(body))
	}
	cstMust(t, err)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if strings.Contains(string(b), "falsa-") {
		t.Fatalf("%s: a resposta leva uma chave: %s", path, b)
	}
	var v cstSpendView
	_ = json.Unmarshal(b, &v)
	return res.StatusCode, v, string(b)
}

func (l *spendLab) save(t *testing.T, key string) (int, cstSpendView, string) {
	t.Helper()
	return l.ask(t, "/spend-key?dias=7", fmt.Sprintf(`{"id":%q,"key":%q}`, l.id, key))
}

func TestClaudeStudioSpend(t *testing.T) {
	l := newSpendLab(t)
	url := "/spend?dias=7&id=" + l.id

	// sem a chave: nada é consultado lá, e não há medida nenhuma ainda
	st, v, _ := l.ask(t, url, "")
	if st != 200 || v.HasKey || !v.Measured || v.Data != nil || v.Error != "" || v.KeyStart != "kl_rs_" || v.KeysURL == "" || v.Site == "" {
		t.Fatalf("%d %+v", st, v)
	}
	if c := l.seen(); len(c) != 0 {
		t.Fatalf("consultou sem chave: %v", c)
	}

	// guardar testa antes e já devolve o painel
	st, v, body := l.save(t, "  "+spendFakeRead+"\n")
	if st != 200 || !v.HasKey || v.Measured || v.Warn != "" || v.Data == nil {
		t.Fatalf("%d %s", st, body)
	}
	want := &cstSpend{
		Total:  cstSpendRow{"", 12, 3400, 1.5},
		Days:   []cstSpendRow{{"2026-12-30", 2, 400, 0.5}, {"2026-12-31", 10, 3000, 1}},
		Models: []cstSpendRow{{"m-1", 12, 3400, 1.5}},
		Keys:   []cstSpendRow{{"default", 11, 3000, 1.4}, {"", 1, 400, 0.1}},
	}
	if !reflect.DeepEqual(v.Data, want) || v.Balance != "US$ 25,74" || v.Days != 7 {
		t.Fatalf("%+v %q", v.Data, v.Balance)
	}
	l.seen()

	// no mesmo minuto não consulta de novo; outro período, sim
	l.ask(t, url, "")
	if c := l.seen(); len(c) != 0 {
		t.Fatalf("sem cache: %v", c)
	}
	l.ask(t, strings.Replace(url, "dias=7", "dias=30", 1), "")
	if c := strings.Join(l.seen(), " "); !strings.Contains(c, "/api/v1/usage?days=30") || strings.Contains(c, "POST") {
		t.Fatal(c)
	}

	// a falha diz o motivo e cai para as medidas daqui
	for down, code := range map[int]string{500: "servidor", 429: "limite", 401: "recusada", 302: "formato"} {
		cstSpendForget(l.id)
		l.down = down
		if _, v, _ = l.ask(t, url, ""); v.Code != code || v.Error == "" || !v.Measured || !v.HasKey {
			t.Errorf("%d: %+v", down, v)
		}
	}
	for _, c := range l.seen() {
		if strings.Contains(c, "outro-lugar") {
			t.Error("seguiu o redirecionamento com a chave")
		}
	}
	l.down = 0
	for _, bad := range []string{"<html>", "{}", `{"totals":{}}`} {
		l.bad = bad
		if _, v, _ = l.ask(t, url, ""); v.Code != "formato" {
			t.Errorf("%s: %+v", bad, v)
		}
	}
	l.bad = ""

	// o cofre guarda; o cadastro não
	b, err := os.ReadFile(cstPath())
	cstMust(t, err)
	if strings.Contains(string(b), "kl_rs_") || cstPanelKey(l.id) != spendFakeRead || cstKey(l.id) != spendFakeModel {
		t.Error("a chave saiu do lugar")
	}

	// remover não mexe na chave dos modelos
	if st, v, _ = l.save(t, ""); st != 200 || v.HasKey || !v.Measured || cstPanelKey(l.id) != "" || cstKey(l.id) != spendFakeModel {
		t.Fatalf("%d %+v", st, v)
	}
}

func TestClaudeStudioSpendKeyRefused(t *testing.T) {
	l := newSpendLab(t)
	for _, c := range []struct{ key, code, says string }{
		{spendFakeModel, "outra_chave", "chave dos modelos"},
		{"sk-qualquer", "outra_chave", "começa com kl_rs_"},
	} {
		st, _, body := l.save(t, c.key)
		if st != 409 || !strings.Contains(body, c.code) || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d %s", c.key, st, body)
		}
	}
	if c := l.seen(); len(c) != 0 {
		t.Errorf("mandou uma chave que não serve: %v", c)
	}
	for key, code := range map[string]string{"kl_rs_falsa-desconhecida": "recusada", spendFakeOther: "escopo"} {
		if st, _, body := l.save(t, key); st != 409 || !strings.Contains(body, code) || !strings.Contains(body, "não foi guardada") {
			t.Errorf("%s: %d %s", key, st, body)
		}
	}
	if cstPanelKey(l.id) != "" {
		t.Error("guardou uma chave recusada")
	}
	// sem rede
	pn := cstCatalogByID(t, "opencheap").panel
	api := pn.api
	pn.api = "http://127.0.0.1:1"
	if st, _, body := l.save(t, spendFakeRead); st != 409 || !strings.Contains(body, `"rede"`) {
		t.Errorf("sem rede: %d %s", st, body)
	}
	pn.api = api
	// a que também escreve entra, com aviso; a errada depois não apaga a boa
	if st, v, _ := l.save(t, spendFakeWrite); st != 200 || !strings.Contains(v.Warn, "mudar a conta") {
		t.Errorf("%d %+v", st, v)
	}
	l.save(t, "kl_rs_falsa-desconhecida")
	if cstPanelKey(l.id) != spendFakeWrite {
		t.Error("perdeu a chave boa")
	}
	for _, c := range l.seen() {
		if !strings.HasPrefix(c, "GET ") {
			t.Error(c)
		}
	}
}

// A chave do painel sai junto com o provedor, e não acompanha a mudança de servidor.
func TestClaudeStudioSpendKeyLeaves(t *testing.T) {
	l := newSpendLab(t)
	l.save(t, spendFakeRead)
	p, err := cst.provider(l.id)
	cstMust(t, err)
	p.Name = "Outro nome"
	_, err = cstSave(p, "")
	cstMust(t, err)
	if cstPanelKey(l.id) == "" {
		t.Fatal("perdeu a chave só por mudar o nome")
	}
	p.BaseURL = "https://api.exemplo.com"
	_, err = cstSave(p, cstFakeB)
	cstMust(t, err)
	if cstPanelKey(l.id) != "" {
		t.Error("a chave ficou depois de mudar de servidor")
	}
	if st, _, body := l.ask(t, "/spend?id="+l.id, ""); st != 400 || !strings.Contains(body, "não publica") {
		t.Error(st, body)
	}
	if st, _, _ := l.save(t, spendFakeRead); st != 400 {
		t.Error("guardou num servidor sem painel", st)
	}
	d, _ := cst.load()
	if v := cstProviderViews(d); v[0].Panel {
		t.Error("oferece o painel de outro servidor")
	}

	p.BaseURL = "https://api.opencheap.si"
	_, err = cstSave(p, spendFakeModel)
	cstMust(t, err)
	d, _ = cst.load()
	if v := cstProviderViews(d); !v[0].Panel {
		t.Error("não oferece o painel")
	}
	l.save(t, spendFakeRead)
	cstMust(t, cstRemove(context.Background(), l.id, cstSides(context.Background())))
	if cstPanelKey(l.id) != "" {
		t.Error("a chave ficou depois de apagar o provedor")
	}
}

func TestClaudeStudioSpendMeasured(t *testing.T) {
	dir := t.TempDir()
	row := func(prov string, ch func(*rtrRow)) rtrRow {
		r := rtrOK(rtrNoon, prov, 1000, 50) // 10 de entrada, 100 do cache, 50 de saída
		if ch != nil {
			ch(&r)
		}
		return r
	}
	now := rtrNoon
	if (&rtrStore{}).spend(dir, now, 7, "a", rtrBoardCfg()) != nil {
		t.Fatal("sem medidas não é zero")
	}
	rtrPut(t, rtrDayFile(dir, now, 0),
		row("a", nil),
		row("a", func(r *rtrRow) { r.Logical = "pro" }),
		row("a", func(r *rtrRow) { r.Why, r.In, r.CacheR, r.Out = "limite", 0, 0, 0 }), // tentativa que falhou conta, como nas Estatísticas
		row("a", func(r *rtrRow) { r.Why = rtrWhyCancel }),
		row("a", func(r *rtrRow) { r.Kind = "count" }),
		row("b", nil))
	rtrPut(t, rtrDayFile(dir, now.AddDate(0, 0, -2), 0), row("a", nil))
	s := &rtrStore{}
	got := s.spend(dir, now, 7, "a", rtrBoardCfg())
	if got.Total != (cstSpendRow{"", 4, 480, 0}) {
		t.Fatalf("%+v", got.Total)
	}
	// os dias começam na primeira medida guardada, com o vazio do meio
	if want := []cstSpendRow{{"2026-12-27", 1, 160, 0}, {"2026-12-28", 0, 0, 0}, {"2026-12-29", 3, 320, 0}}; !reflect.DeepEqual(got.Days, want) {
		t.Fatalf("%+v", got.Days)
	}
	by := map[string]int64{}
	for _, m := range got.Models {
		by[m.Name] = m.Requests
	}
	if !reflect.DeepEqual(by, map[string]int64{"Flash": 3, "Pro": 1}) {
		t.Fatal(by)
	}
	if got = s.spend(dir, now, 1, "a", rtrBoardCfg()); got.Total.Requests != 3 || len(got.Days) != 1 {
		t.Fatalf("%+v", got)
	}
	// o mesmo total que o painel das Estatísticas mostra
	n := 0
	for _, m := range s.board(dir, now, 7, "", "", rtrBoardCfg()).Models {
		for _, p := range m.Providers {
			if p.ID == "a" {
				n += p.Requests
			}
		}
	}
	if n != 4 {
		t.Fatal(n)
	}
}

func TestClaudeStudioSpendRemoteBlocked(t *testing.T) {
	l := newSpendLab(t)
	s := &server{hub: &hub{}}
	w := httptest.NewRecorder()
	s.serveClaudeStudio(w, httptest.NewRequest("GET", "/api/claude-studio/spend?id="+l.id, nil), "celular")
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	s.hub.readOnly = true
	w = httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/claude-studio/spend-key", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	if s.serveClaudeStudio(w, r, ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
}
