package main

// "Compactar ao chegar em" no cadastro e no perfil (claude_studio_compact.go).

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compactOf(t *testing.T, b []byte) (window, mark any) {
	t.Helper()
	var m map[string]any
	cstMust(t, json.Unmarshal(b, &m))
	env, _ := m["env"].(map[string]any)
	return m[cstCompactKey], env[envCompactMark]
}

func TestClaudeStudioCompactProfile(t *testing.T) {
	prov := func(url string, n int) cstProvider {
		return cstProvider{ID: "p0123456789ab", BaseURL: url, cstModels: cstModels{Main: "m", Context: 1048576, Compact: n}}
	}
	a, b, none := prov("https://a.example", 800000), prov("https://b.example", 300000), prov("https://c.example", 0)
	apply := func(old []byte, p cstProvider) []byte {
		t.Helper()
		next, err := cstApply(old, p, "ajuda")
		cstMust(t, err)
		c, err := cstReadCfg(next)
		cstMust(t, err)
		if cstStale(c, p, "ajuda") || c.Compact != p.Compact {
			t.Errorf("lido de volta: %+v", c)
		}
		if again, _ := cstApply(next, p, "ajuda"); string(again) != string(next) {
			t.Errorf("aplicar de novo mudou:\n%s\n%s", next, again)
		}
		return next
	}
	want := func(b []byte, window, mark any) {
		t.Helper()
		if w, m := compactOf(t, b); w != window || m != mark {
			t.Errorf("%v %v, queria %v %v\n%s", w, m, window, mark, b)
		}
	}
	for name, mine := range map[string]any{`{"modelSettings":{"m":{"autoCompactWindow":250000}}}`: nil, `{"autoCompactWindow":500000}`: 500000.0} {
		start := []byte(name)
		x := apply(start, a)
		want(x, 800000.0, map[bool]string{true: "800000:", false: "800000:500000"}[mine == nil])
		if strings.Contains(name, "modelSettings") != strings.Contains(string(x), "250000") {
			t.Errorf("o /autocompact da pessoa mudou: %s", x)
		}
		x = apply(x, b)
		want(x, 300000.0, map[bool]string{true: "300000:", false: "300000:500000"}[mine == nil])
		want(apply(x, none), mine, nil)
		// "Voltar" e desligar o Router
		back, err := cstRestore(x, start)
		cstMust(t, err)
		want(back, mine, nil)
		again, err := cstRestore(back, x)
		cstMust(t, err)
		want(again, 300000.0, map[bool]string{true: "300000:", false: "300000:500000"}[mine == nil])
	}
	// escrito à mão por cima do nosso: fica, também depois de sair do provedor
	x := []byte(strings.Replace(string(apply([]byte(`{}`), a)), `"autoCompactWindow": 800000`, `"autoCompactWindow": 600000`, 1))
	x = apply(x, a)
	want(x, 600000.0, "800000:")
	want(apply(x, b), 300000.0, "300000:600000")
	want(apply(x, none), 600000.0, nil)
	// a variável da pessoa segue só limitada ao contexto
	v, _ := cstApply([]byte(`{"env":{"CLAUDE_CODE_AUTO_COMPACT_WINDOW":"900000"}}`), cstProvider{BaseURL: "https://a.example", cstModels: cstModels{Main: "m", Context: 400000, Compact: 300000}}, "")
	if !strings.Contains(string(v), `"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "400000"`) {
		t.Errorf("%s", v)
	}
	want(v, 300000.0, "300000:")
	for _, c := range [][3]int{{0, 0, 0}, {800000, 0, 800000}, {800000, 1048576, 800000}, {800000, 262144, 262144}, {800000, 65536, 0}, {99999, 0, 0}} {
		if got := (cstModels{Main: "m", Context: c[1], Compact: c[0]}).full().Compact; got != c[2] {
			t.Errorf("%v: %d", c, got)
		}
	}
}

func TestClaudeStudioCompactSaveAndMigrate(t *testing.T) {
	cstLab(t)
	const cheap = "https://inference.compute.cheap/anthropic"
	cstMigrateCompact() // sem cadastro, nada é criado
	if _, err := os.Stat(cstPath()); err == nil {
		t.Fatal("criou o cadastro")
	}
	cstWrite(t, cstPath(), `{"providers":[
{"id":"p000000000001","name":"Velho","base_url":"`+cheap+`","main":"m","context":1048576,"helpers":{"aqui":"echo x"},"picker":{"a":1},"test":{"ok":true}},
{"id":"p000000000002","name":"Pequeno","base_url":"`+cheap+`","main":"k","context":262144},
{"id":"p000000000003","name":"Sem contexto","base_url":"`+cheap+`","main":"k"},
{"id":"p000000000004","name":"Outro","base_url":"https://o.example","main":"m","context":1048576}]}`)
	get := func(i string) cstProvider {
		t.Helper()
		p, err := cst.provider("p00000000000" + i)
		cstMust(t, err)
		return p
	}
	cstMigrateCompact()
	if p := get("1"); p.Compact != 800000 || p.Test == nil || len(p.Picker) == 0 || len(p.Helpers) != 1 {
		t.Errorf("%+v", p)
	}
	if get("2").Compact != 0 || get("3").Compact != 800000 || get("4").Compact != 0 {
		t.Errorf("%+v %+v %+v", get("2"), get("3"), get("4"))
	}
	before, _ := os.ReadFile(cstPath())
	cstMigrateCompact()
	if after, _ := os.ReadFile(cstPath()); string(after) != string(before) {
		t.Error("gravou de novo")
	}
	// o perfil ainda sem o número continua sendo deste provedor
	cfg, err := cstReadCfg([]byte(`{"apiKeyHelper":"echo x","env":{"ANTHROPIC_BASE_URL":"` + cheap + `","ANTHROPIC_DEFAULT_MODEL":"m","CLAUDE_CODE_MAX_CONTEXT_TOKENS":"1048576"}}`))
	cstMust(t, err)
	if id, err := cstImport("aqui", cfg); err != nil || id != "p000000000001" {
		t.Errorf("%s %v", id, err)
	}
	// a pessoa apaga o número: não volta sozinho, e só isso não derruba o teste nem a lista do /model
	p := get("1")
	p.Compact = 0
	_, err = cstSave(p, "")
	cstMust(t, err)
	cstMigrateCompact()
	if p = get("1"); p.Compact != 0 || p.Test == nil || len(p.Picker) == 0 {
		t.Errorf("%+v", p)
	}
	// salvo antes da migração, também vazio: é escolha
	id, err := cstSave(cstProvider{Name: "Novo", BaseURL: cheap, cstModels: cstModels{Main: "m"}}, "")
	cstMust(t, err)
	cstMigrateCompact()
	if p, _ := cst.provider(id); p.Compact != 0 {
		t.Errorf("%+v", p)
	}
	for _, c := range []struct {
		n, context int
		ok         bool
	}{{99999, 0, false}, {100000, 0, true}, {200000, 200000, true}, {200001, 200000, false}, {30_000_000, 0, false}, {-1, 0, false}} {
		if _, err := cstSave(cstProvider{Name: "N", BaseURL: "https://n.example", cstModels: cstModels{Main: "m", Context: c.context, Compact: c.n}}, ""); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
	for _, c := range cstCatalog {
		if (c.Compact == 800000) != (c.ID == "compute-cheap") || cstCompactOK(c.Compact, c.Context) != nil {
			t.Errorf("%s: %d", c.ID, c.Compact)
		}
	}
}

func TestClaudeRouterCompactProfile(t *testing.T) {
	provs := []cstProvider{{ID: "a", cstModels: cstModels{Main: "x", Compact: 800000}}, {ID: "b", cstModels: cstModels{Main: "x", Compact: 500000}}, {ID: "c", cstModels: cstModels{Main: "x"}}}
	m := func(own, context int, ids ...string) *rtrModel {
		x := &rtrModel{Compact: own, Context: context}
		for _, id := range ids {
			x.Routes = append(x.Routes, rtrRoute{Provider: strings.TrimPrefix(id, "-"), Off: id[0] == '-'})
		}
		return x
	}
	for i, c := range []struct {
		m    *rtrModel
		want int
	}{{m(0, 0, "a", "b", "c"), 500000}, {m(0, 0, "b", "a"), 500000}, {m(0, 0, "a", "-b"), 800000}, {m(0, 0, "c"), 0}, {m(0, 300000, "a"), 300000}, {m(0, 65536, "a"), 0},
		{m(900000, 0, "a", "b"), 900000}, {nil, 0}} {
		if got := rtrCompact(c.m, provs); got != c.want {
			t.Errorf("%d: %d, queria %d", i, got, c.want)
		}
	}

	// com o Router: o perfil recebe o número, mudar no cadastro chega nele, e desligar devolve o da pessoa
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	up := newRtrUp(t)
	ctx := context.Background()
	file := filepath.Join(home, ".claude-silk", "settings.json")
	cstWrite(t, file, `{"autoCompactWindow":450000,"apiKeyHelper":"echo `+cstFakeA+`","env":{"ANTHROPIC_BASE_URL":"`+up.URL+`","ANTHROPIC_DEFAULT_MODEL":"modelo-a"}}`)
	window := func() any {
		b, err := os.ReadFile(file)
		cstMust(t, err)
		w, _ := compactOf(t, b)
		return w
	}
	cstMust(t, rtrTurnOn(ctx))
	if window() != 450000.0 {
		t.Error(window())
	}
	d, _ := cst.load()
	set := func(n int) {
		t.Helper()
		p := d.Providers[0]
		p.Compact = n
		_, err := cstSave(p, "")
		cstMust(t, err)
		rtrSyncSides(ctx)
	}
	if set(800000); window() != 800000.0 {
		t.Error(window())
	}
	v, err := rtrState(ctx)
	cstMust(t, err)
	if v.Models[0].CompactAuto != 800000 || v.Models[0].Compact != 0 {
		t.Errorf("%+v", v.Models[0])
	}
	if set(700000); window() != 700000.0 {
		t.Error(window())
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Compact = 200000; return nil }))
	if rtrSyncSides(ctx); window() != 200000.0 {
		t.Error(window())
	}
	cstMust(t, rtrTurnOff(ctx))
	if window() != 450000.0 {
		t.Error(window())
	}
	if d, _ := cst.load(); len(d.Providers) != 1 {
		t.Errorf("o perfil virou outro provedor: %d", len(d.Providers))
	}
}
