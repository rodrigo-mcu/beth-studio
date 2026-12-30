package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const pickKimi = "kimi-k3.1-pro-uncensored"

// pickLab: o cadastro de verdade, com servidores falsos: Compute Cheap (1 modelo), OpenCode Go (42), OpenCheap
// (756) e Silk (10), e o Router já ligado com os modelos da Silk.
type pickLab struct {
	t                      *testing.T
	cheap, oc, open, silk  *rtrUp
	pCheap, pOC, pOp, pSlk string
	s                      *server
	home                   string
}

func pickList(items ...string) string { return `{"data":[` + strings.Join(items, ",") + `]}` }
func pickIDs(ids ...string) string {
	var out []string
	for _, id := range ids {
		out = append(out, `{"id":"`+id+`"}`)
	}
	return pickList(out...)
}

func pickOpenIDs() []string {
	ids := []string{"DeepSeek-V4.1-Flash-1214-Uncensored", pickKimi, "glm-5.4", "deepseek-v4.1-flash", "kimi-k3.1-pro"}
	for i := len(ids); i < 756; i++ {
		ids = append(ids, fmt.Sprintf("vendor-%d/model-%d-chat", i%40, i))
	}
	return ids
}

func pickSilkIDs() []string {
	return []string{"deepseek-v4.1-flash-1214-uncensored", pickKimi, "glm-5.4-uncensored", "glm-5.3-flash-uncensored", "qwen4-35b-a3b-uncensored", "hy4-uncensored", "s-7", "s-8", "s-9", "s-10"}
}

// As duas listas do OpenCode Go, no feitio das de verdade.
func pickGo() (names []string, plain, public string) {
	names = []string{"deepseek-v4.1-flash", "glm-5.4", "gpt-6-luna", "kimi-k3.1-pro", "jev-1.16", "text-embedding-3-small", "qwen3.8-max"}
	pub := []string{
		`{"id":"deepseek-v4.1-flash","type":"chat","limit":{"context":1000000,"output":384000},"api":{"chat-completions":{"base_url":"x"}}}`,
		`{"id":"glm-5.4","type":"chat","limit":{"context":1000000,"output":131072},"api":{"chat-completions":{"base_url":"x"}}}`,
		`{"id":"gpt-6-luna","type":"chat","limit":{"context":1050000,"input":922000,"output":128000},"api":{"responses":{"base_url":"x"}}}`,
		`{"id":"kimi-k3.1-pro","type":"chat","limit":{"context":1048576,"output":1048576},"api":{"chat-completions":{"base_url":"x"}}}`,
		`{"id":"jev-1.16","type":"decision","api":{"systemone":{"base_url":"x"}}}`,
		`{"id":"text-embedding-3-small","type":"embedding","limit":{"context":8192},"api":{"embeddings":{"base_url":"x"}}}`,
		`{"id":"qwen3.8-max","type":"chat","limit":{"context":1000000,"output":131072},"api":{"messages":{"base_url":"x"}}}`,
	}
	for i := len(names); i < 42; i++ {
		names = append(names, fmt.Sprintf("go-%d", i))
		pub = append(pub, fmt.Sprintf(`{"id":"go-%d","type":"chat","limit":{"context":200000,"output":32000},"api":{"messages":{}}}`, i))
	}
	var items []string
	for _, n := range names {
		items = append(items, `{"type":"model","id":"`+n+`","display_name":"`+strings.ToUpper(n)+`"}`)
	}
	return names, pickList(items...), pickList(pub...)
}

func pickCatalog(t testing.TB, id, base, details string) {
	was := cstCatalog
	cstCatalog = append([]cstCatalogItem(nil), was...)
	for i := range cstCatalog {
		if cstCatalog[i].ID == id {
			cstCatalog[i].BaseURL, cstCatalog[i].details, cstCatalog[i].balance = base, details, nil
		}
	}
	t.Cleanup(func() { cstCatalog = was })
}

func newPickLab(t *testing.T) *pickLab {
	home, _ := cstLab(t)
	l := &pickLab{t: t, cheap: newRtrUp(t), oc: newRtrUp(t), open: newRtrUp(t), silk: newRtrUp(t), home: home, s: &server{hub: newHub(false)}}
	l.cheap.set(rtrSays(200, pickIDs("deepseek-v4.1-flash-1214-uncensored")))
	l.open.set(rtrSays(200, pickIDs(pickOpenIDs()...)))
	l.silk.set(rtrSays(200, pickIDs(pickSilkIDs()...)))
	_, plain, public := pickGo()
	l.oc.set(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/go/anthropic/v1/models" && r.Header.Get("X-Api-Key") == cstFakeB:
			_, _ = io.WriteString(w, plain)
		case r.URL.Path == "/go/v1/models" && r.Header.Get("X-Api-Key") == "" && r.Header.Get("Authorization") == "":
			_, _ = io.WriteString(w, public)
		default:
			w.WriteHeader(401)
		}
	})
	pickCatalog(t, "opencode-go", l.oc.URL+"/go/anthropic", l.oc.URL+"/go/v1/models")
	add := func(name, catalog, url, key string, m cstModels) string {
		id, err := cstSave(cstProvider{Name: name, Catalog: catalog, BaseURL: url, cstModels: m}, key)
		cstMust(t, err)
		return id
	}
	flash := "deepseek-v4.1-flash-1214-uncensored"
	l.pCheap = add("Compute Cheap", "", l.cheap.URL, cstFakeA, cstModels{Main: flash, Context: 1048576, Compact: cstCompactCheap})
	l.pOC = add("OpenCode Go", "opencode-go", l.oc.URL+"/go/anthropic", cstFakeB, cstModels{Main: "qwen3.8-max", Context: 1000000})
	l.pOp = add("OpenCheap", "", l.open.URL, cstFakeA, cstModels{Main: "deepseek-v4.1-flash", Context: 1048576})
	l.pSlk = add("Silk", "", l.silk.URL, cstFakeA, cstModels{Main: flash, Opus: pickKimi, Context: 1048576, Output: 32000})
	cstMust(t, secrets.set(rtrTokenKey, rtrTestToken))
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.On, c.Port = true, 1
		c.Models = []rtrModel{
			{ID: flash, Name: "Flash", Context: 1048576, Output: 32000, Routes: []rtrRoute{{Provider: l.pSlk, Model: flash}}},
			{ID: pickKimi, Name: "Kimi", Context: 1048576, Routes: []rtrRoute{{Provider: l.pSlk, Model: pickKimi}}},
		}
		c.Ignored = []string{pickKimi + "|" + l.pOp + "|" + pickKimi} // "não é o mesmo"
		return nil
	}))
	return l
}

func (l *pickLab) call(path, body string) (int, rtrView, string) {
	l.t.Helper()
	m := "POST"
	if body == "" {
		m = "GET"
	}
	r := httptest.NewRequest(m, "/api/claude-studio"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	l.s.serveClaudeStudio(w, r, "")
	var v rtrView
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	return w.Code, v, w.Body.String()
}

func (l *pickLab) pick(add, remove []string) (int, rtrView, string) {
	l.t.Helper()
	b, _ := json.Marshal(map[string]any{"add": add, "remove": remove})
	return l.call("/router/pick", string(b))
}

// queue: os provedores de um modelo, na ordem.
func (l *pickLab) queue(id string) string {
	l.t.Helper()
	c, err := rtrLoad()
	cstMust(l.t, err)
	m := c.model(id)
	if m == nil {
		return "(não há)"
	}
	d, _ := cst.load()
	var out []string
	for _, r := range m.Routes {
		name := d.find(r.Provider).Name
		if r.Off {
			name += "(off)"
		}
		out = append(out, name)
	}
	return strings.Join(out, " > ")
}

func (l *pickLab) save(id string, f func(*rtrModel)) {
	l.t.Helper()
	c, _ := rtrLoad()
	m := *c.model(id)
	m.Routes = append([]rtrRoute{}, m.Routes...)
	f(&m)
	cstMust(l.t, rtrSaveModel(m, false))
}

func pickWant(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%q, queria %q", got, want)
	}
}

func TestClaudeRouterPickReal(t *testing.T) {
	l := newPickLab(t)
	ctx := context.Background()
	flash := "deepseek-v4.1-flash-1214-uncensored"
	rtrCollect(ctx, true)
	for id, n := range map[string]int{l.pCheap: 1, l.pOC: 42, l.pOp: 756, l.pSlk: 10} {
		if x := rtrLoadLists()[id]; len(x.Models) != n || x.Err != "" {
			t.Fatalf("lista de %s: %d %s", id, len(x.Models), x.Err)
		}
	}
	// nome igual, sem diferença de maiúsculas: no fim da fila; o recusado continua fora
	pickWant(t, l.queue(flash), "Silk > Compute Cheap > OpenCheap")
	pickWant(t, l.queue(pickKimi), "Silk")
	st, v, raw := l.call("/router", "")
	if st != 200 || v.Models[0].Now != l.pSlk || v.Models[0].Context != 1048576 {
		t.Fatalf("%d %.600s", st, raw)
	}
	for _, g := range v.Suggestions {
		if g.Name == pickKimi {
			t.Error("o recusado voltou como sugestão")
		}
	}

	// marcar: uma rota por provedor, o menor contexto e a menor resposta
	st, v, raw = l.pick([]string{"GLM-5.4", "deepseek-v4.1-flash", "kimi-k3.1-pro", "gpt-6-luna"}, nil)
	if st != 200 || len(v.Models) != 6 {
		t.Fatalf("%d %.600s", st, raw)
	}
	pickWant(t, l.queue("glm-5.4"), "OpenCode Go > OpenCheap")
	for i, want := range []rtrModel{{ID: "glm-5.4", Name: "GLM 5.4", Context: 1000000}, {ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash", Context: 1000000},
		{ID: "kimi-k3.1-pro", Name: "Kimi K3.1 Pro", Context: 1048576}, {ID: "gpt-6-luna", Name: "GPT 6 Luna", Context: 922000}} {
		if m := v.Models[i+2]; m.ID != want.ID || m.Name != want.Name || m.Context != want.Context || m.Output != want.Output || m.Hidden {
			t.Errorf("%+v", m.rtrModel)
		}
	}
	// tirar e marcar no mesmo pedido; marcar de novo é dizer que é o mesmo
	if st, v, raw = l.pick([]string{pickKimi}, []string{pickKimi, "glm-5.4", "já saiu"}); st != 200 || len(v.Models) != 5 {
		t.Fatalf("%d %.600s", st, raw)
	}
	pickWant(t, l.queue(pickKimi), "OpenCheap > Silk")
	pickWant(t, l.queue("glm-5.4"), "(não há)")

	// o que não serve, o que ninguém tem, e o /model vazio: nada é gravado
	was, _ := os.ReadFile(rtrPath())
	all := []string{}
	for _, m := range v.Models {
		all = append(all, m.ID)
	}
	for _, c := range []struct {
		add, remove []string
		want        string
	}{{[]string{"glm-5.4", "jev-1.16"}, nil, "não serve"}, {[]string{"glm-5.4", "nao-ha"}, nil, "nenhum provedor"}, {[]string{"a b"}, nil, "inválido"}, {nil, all, "pelo menos um"}} {
		if st, _, raw := l.pick(c.add, c.remove); st != 400 || !strings.Contains(raw, c.want) {
			t.Errorf("%v: %d %.300s", c, st, raw)
		}
	}
	if now, _ := os.ReadFile(rtrPath()); string(now) != string(was) {
		t.Error("um pedido recusado gravou")
	}

	// 200 nomes de uma vez, com nomes compridos, e o limite
	var many []string
	for _, id := range pickOpenIDs()[5:] {
		many = append(many, id)
	}
	if st, v, raw = l.pick(many[:195], nil); st != 200 || len(v.Models) != 200 {
		t.Fatalf("%d %.300s", st, raw)
	}
	if st, _, raw = l.pick(many[195:196], nil); st != 400 || !strings.Contains(raw, "200") {
		t.Errorf("limite: %d %.300s", st, raw)
	}
	if st, v, raw = l.pick(many[195:196], many[:1]); st != 200 || len(v.Models) != 200 {
		t.Errorf("trocar um no limite: %d %.300s", st, raw)
	}
	long := make([]string, 200)
	for i := range long {
		long[i] = strings.Repeat("x", 116) + fmt.Sprint(1000+i)
	}
	if st, _, raw = l.pick(long, long); st != 400 || !strings.Contains(raw, "200") {
		t.Errorf("corpo grande: %d %.300s", st, raw)
	}
}

func TestClaudeRouterPickHiddenAndNoKey(t *testing.T) {
	l := newPickLab(t)
	rtrNoteList(l.pOp, []rtrListed{{ID: "glm-5.4", Context: 128000, Output: 8192}, {ID: "Só-Dele"}}, nil, time.Now())
	rtrNoteList(l.pOC, []rtrListed{{ID: "GLM-5.4", Context: 1000000}}, nil, time.Now())
	if st, _, raw := l.pick([]string{"glm-5.4"}, nil); st != 200 {
		t.Fatal(raw)
	}
	c, _ := rtrLoad()
	if m := c.model("glm-5.4"); m.Context != 128000 || m.Output != 8192 || m.Routes[0].Model != "GLM-5.4" {
		t.Errorf("%+v", m)
	}
	// escondido, com opções próprias e só um provedor: volta como era, com quem faltava
	l.save("glm-5.4", func(m *rtrModel) { m.Hidden, m.Context, m.Routes = true, 300000, m.Routes[:1] })
	if rtrAutoJoin(l.pOp) {
		t.Error("juntou num modelo fora do /model")
	}
	if st, _, raw := l.pick([]string{"glm-5.4"}, nil); st != 200 {
		t.Fatal(raw)
	}
	c, _ = rtrLoad()
	if m := c.model("glm-5.4"); m.Hidden || m.Context != 300000 || len(c.Models) != 3 {
		t.Errorf("%+v", m)
	}
	pickWant(t, l.queue("glm-5.4"), "OpenCode Go > OpenCheap")
	// a tela mostra de novo um escondido por /model: o mesmo
	l.save("glm-5.4", func(m *rtrModel) { m.Hidden, m.Routes = true, m.Routes[:1] })
	l.save("glm-5.4", func(m *rtrModel) { m.Hidden = false })
	pickWant(t, l.queue("glm-5.4"), "OpenCode Go > OpenCheap")
	// sem chave não entra
	cstMust(t, secrets.set(cstVaultKey(l.pOp), ""))
	if st, _, raw := l.pick([]string{"glm-5.4"}, []string{"GLM-5.4"}); st != 200 {
		t.Fatal(raw)
	}
	pickWant(t, l.queue("glm-5.4"), "OpenCode Go")
	if st, _, raw := l.pick([]string{"Só-Dele"}, nil); st != 400 || !strings.Contains(raw, "inválido") { // só ASCII
		t.Error(raw)
	}
	rtrNoteList(l.pOp, []rtrListed{{ID: "so-dele"}}, nil, time.Now())
	if st, _, raw := l.pick([]string{"so-dele"}, nil); st != 400 || !strings.Contains(raw, "falta a chave de OpenCheap") {
		t.Error(raw)
	}
}

func TestClaudeRouterAutoJoin(t *testing.T) {
	l := newPickLab(t)
	flash := "deepseek-v4.1-flash-1214-uncensored"
	ctx := context.Background()
	rtrCollect(ctx, true)
	if _, err := rtrState(ctx); err != nil { // a tela mostrou
		t.Fatal(err)
	}
	pickWant(t, l.queue(flash), "Silk > Compute Cheap > OpenCheap")
	// a ordem da pessoa e a rota desligada ficam
	l.save(flash, func(m *rtrModel) {
		m.Routes = []rtrRoute{m.Routes[1], m.Routes[0], m.Routes[2]}
		m.Routes[1].Off = true
	})
	// tirar da fila: não volta na leitura seguinte, nem como sugestão
	l.save(flash, func(m *rtrModel) { m.Routes = m.Routes[:2] })
	was, _ := os.ReadFile(rtrPath())
	rtrCollect(ctx, true)
	pickWant(t, l.queue(flash), "Compute Cheap > Silk(off)")
	if now, _ := os.ReadFile(rtrPath()); string(now) != string(was) {
		t.Error("gravou sem mudança")
	}
	s, err := rtrSnapNow()
	cstMust(t, err)
	for _, g := range s.suggestions() {
		if g.Model == flash {
			t.Errorf("sugeriu quem a pessoa tirou: %+v", g)
		}
	}
	// posto à mão de volta, a recusa acaba: tirado o modelo e lida a lista, ele entra
	l.save(flash, func(m *rtrModel) { m.Routes = append(m.Routes, rtrRoute{Provider: l.pOp, Model: flash}) })
	c, _ := rtrLoad()
	if len(c.Ignored) != 1 || !strings.HasPrefix(c.Ignored[0], pickKimi) {
		t.Errorf("%v", c.Ignored)
	}
	// tirar e marcar de novo também desfaz
	l.save(flash, func(m *rtrModel) { m.Routes = m.Routes[:1] })
	if st, _, raw := l.pick([]string{flash}, []string{flash}); st != 200 {
		t.Fatal(raw)
	}
	pickWant(t, l.queue(flash), "Compute Cheap > OpenCheap > Silk")

	// todos desligados: ninguém passa a atender sozinho
	l.save(flash, func(m *rtrModel) { m.Routes = m.Routes[:1]; m.Routes[0].Off = true })
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Ignored = nil; return nil }))
	rtrCollect(ctx, true)
	pickWant(t, l.queue(flash), "Compute Cheap(off)")
}

// Parecidos não se juntam, dois modelos não se fundem, e o que não conversa não entra.
func TestClaudeRouterAutoJoinLimits(t *testing.T) {
	l := newPickLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models = []rtrModel{
			{ID: "glm-5.4", Name: "A", Routes: []rtrRoute{{Provider: l.pSlk, Model: "glm-5.4"}}},
			{ID: "glm-5.4@" + l.pOp, Name: "B", Hidden: true, Routes: []rtrRoute{{Provider: l.pOp, Model: "GLM-5.4"}}},
			{ID: "meu", Name: "C", Routes: []rtrRoute{{Provider: l.pSlk, Model: "x-1"}}},
			{ID: "y-1", Name: "D", Routes: []rtrRoute{{Provider: l.pSlk, Model: "y-1"}}},
		}
		return nil
	}))
	rtrNoteList(l.pOp, []rtrListed{{ID: "glm-5.4"}, {ID: "X-1"}, {ID: "y-1", Unfit: "só imagem"}}, nil, time.Now())
	rtrNoteList(l.pOC, []rtrListed{{ID: "glm-5.4-1214"}, {ID: "vend/x-1"}, {ID: "MEU"}}, nil, time.Now())
	if !rtrAutoJoin(l.pOp, l.pOC) {
		t.Fatal("não juntou")
	}
	pickWant(t, l.queue("glm-5.4"), "Silk")
	pickWant(t, l.queue("glm-5.4@"+l.pOp), "OpenCheap")
	pickWant(t, l.queue("meu"), "Silk > OpenCode Go > OpenCheap") // pelo id e pelo nome de uma rota
	pickWant(t, l.queue("y-1"), "Silk")
	if rtrAutoJoin() || rtrAutoJoin(l.pOp, l.pOC) {
		t.Error("mudou de novo")
	}
	_, v, _ := l.call("/router", "")
	if v.Lists[l.pOp].Unfit["y-1"] != "só imagem" {
		t.Errorf("%+v", v.Lists[l.pOp])
	}
	for _, g := range v.Suggestions {
		if g.Name == "y-1" {
			t.Error("sugeriu o que não conversa")
		}
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.On = false; return nil }))
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[3].Routes[0].Model = "vend/x-1"; return nil }))
	if rtrAutoJoin(l.pOC) {
		t.Error("juntou com o Router desligado")
	}
}

// A tela salva um modelo que ela leu antes de um provedor entrar sozinho: ele não se perde.
func TestClaudeRouterPickRaces(t *testing.T) {
	l := newPickLab(t)
	ctx := context.Background()
	flash := "deepseek-v4.1-flash-1214-uncensored"
	c, _ := rtrLoad()
	old := *c.model(flash) // o que a tela tem
	rtrCollect(ctx, true)
	old.Name = "Meu nome"
	cstMust(t, rtrSaveModel(old, false))
	pickWant(t, l.queue(flash), "Silk > Compute Cheap > OpenCheap")
	if _, err := rtrState(ctx); err != nil {
		t.Fatal(err)
	}
	cstMust(t, rtrSaveModel(old, false)) // agora ela viu: é a pessoa que tira
	pickWant(t, l.queue(flash), "Silk")

	var wg sync.WaitGroup
	names := pickOpenIDs()[10:50]
	for _, n := range names {
		wg.Add(2)
		go func() { defer wg.Done(); cstMust(t, rtrPickModels([]string{n}, nil)) }()
		go func() { defer wg.Done(); rtrAutoJoin(l.pOp, l.pSlk) }()
	}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rtrCollect(ctx, true)
			if _, err := rtrState(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	c, _ = rtrLoad()
	if len(c.Models) != 2+len(names) {
		t.Errorf("%d modelos", len(c.Models))
	}
	for _, m := range c.Models {
		seen := map[string]bool{}
		for _, r := range m.Routes {
			if seen[r.Provider] {
				t.Errorf("repetido: %+v", m)
			}
			seen[r.Provider] = true
		}
	}

	// a resposta de antes da troca da chave não vale
	p, _ := cst.provider(l.pSlk)
	at := rtrLoadLists()[l.pSlk]
	l.silk.set(func(w http.ResponseWriter, r *http.Request) {
		_, err := cstSave(p, cstFakeB)
		cstMust(t, err)
		w.WriteHeader(401)
	})
	if rtrRead(ctx, p, cstFakeA) || rtrLoadLists()[l.pSlk].Err != at.Err {
		t.Error("guardou a resposta da chave antiga")
	}
}

func TestClaudeRouterUnfit(t *testing.T) {
	ms, _, err := rtrParseList([]byte(pickList(
		`{"id":"a","type":"model"}`, `{"id":"b","type":"embedding"}`, `{"id":"c","api":{"images":{}}}`, `{"id":"d","type":"chat","api":{"chat-completions":{}}}`,
		`{"id":"e","api":{"responses":{}}}`, `{"id":"f","type":7,"api":"x","limit":3}`, `{"id":"g","type":"novidade"}`, `{"id":"h","api":{"url":"x"}}`, `{"id":"text-embedding-3"}`,
		`{"id":"i","type":"language","limit":{"context":5000,"output":100}}`, `{"id":"j","context_length":9000,"limit":{"context":4000,"output":2000}}`)))
	cstMust(t, err)
	got := ""
	for _, m := range ms {
		got += fmt.Sprintf("%s:%s:%d:%d ", m.ID, m.Unfit, m.Context, m.Output)
	}
	pickWant(t, got, "a::0:0 b:só embedding:0:0 c:não conversa:0:0 d::0:0 e::0:0 f::0:0 g:não conversa:0:0 h::0:0 text-embedding-3::0:0 i::5000:0 j::9000:2000 ")
}

func TestClaudeRouterOpenCodeDetails(t *testing.T) {
	l := newPickLab(t)
	ctx := context.Background()
	rtrCollect(ctx, true)
	at := func(id string) rtrListed {
		for _, m := range rtrLoadLists()[l.pOC].Models {
			if m.ID == id {
				return m
			}
		}
		return rtrListed{}
	}
	check := func() {
		t.Helper()
		if m := at("deepseek-v4.1-flash"); m.Context != 1000000 || m.Output != 384000 || m.Unfit != "" || m.Name != "DEEPSEEK-V4.1-FLASH" {
			t.Errorf("%+v", m)
		}
		if at("gpt-6-luna").Unfit != "" || at("jev-1.16").Unfit != "só decisão, sem conversa" || at("text-embedding-3-small").Unfit != "só embedding" {
			t.Errorf("%+v %+v", at("gpt-6-luna"), at("jev-1.16"))
		}
	}
	check()
	if l.oc.n() != 2 {
		t.Errorf("%d pedidos", l.oc.n())
	}
	// a pública falha: vale a normal, com os detalhes guardados
	_, plain, _ := pickGo()
	l.oc.set(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/go/anthropic/v1/models" {
			w.WriteHeader(500)
			return
		}
		_, _ = io.WriteString(w, plain)
	})
	rtrCollect(ctx, true)
	check()
	if x := rtrLoadLists()[l.pOC]; x.Err != "" || len(x.Models) != 42 {
		t.Errorf("%d %s", len(x.Models), x.Err)
	}
	for _, c := range cstCatalog {
		if c.details != "" && !strings.HasPrefix(c.ID, "opencode-") && c.ID != "nano-gpt" {
			t.Error(c.ID)
		}
	}
}

// As listas de verdade, já baixadas: BETHSTUDIO_TEST_OPENCODE=<pasta com go_o.json e zen_o.json>.
func TestClaudeRouterOpenCodeFiles(t *testing.T) {
	dir := os.Getenv("BETHSTUDIO_TEST_OPENCODE")
	if dir == "" {
		t.Skip("sem as listas")
	}
	for f, want := range map[string][2]int{"go_o.json": {42, 8}, "zen_o.json": {145, 52}} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		cstMust(t, err)
		ms, _, err := rtrParseList(b)
		cstMust(t, err)
		bad := 0
		for _, m := range ms {
			if m.Unfit != "" {
				bad++
			}
		}
		if len(ms) != want[0] || bad != want[1] {
			t.Errorf("%s: %d modelos, %d não conversam", f, len(ms), bad)
		}
	}
}

func (l *pickLab) wait(id string) rtrList {
	l.t.Helper()
	for i := 0; i < 300; i++ {
		_, busy := rtrReading.Load(id)
		if x := rtrLoadLists()[id]; !busy && x.Tried > 0 {
			return x
		}
		time.Sleep(10 * time.Millisecond)
	}
	l.t.Fatal("a lista não foi lida")
	return rtrList{}
}

func (l *pickLab) saveProvider(body string) (int, string, string) {
	l.t.Helper()
	st, _, raw := l.call("/save", body)
	var v cstView
	_ = json.Unmarshal([]byte(raw), &v)
	return st, v.ID, raw
}

func TestClaudeRouterNewProvider(t *testing.T) {
	l := newPickLab(t)
	up := newRtrUp(t)
	up.set(rtrSays(200, pickIDs("text-embedding-3", "novo-1", pickKimi)))
	n := func() int { c, _ := rtrLoad(); return len(c.Models) }
	body := func(id, main, key string) string {
		return fmt.Sprintf(`{"provider":{"id":%q,"name":"Novo","base_url":%q,"main":%q},"key":%q}`, id, up.URL, main, key)
	}
	// com o modelo escrito: uma leitura da lista, nada novo no /model, e entra na fila de quem tem o mesmo nome
	st, id, raw := l.saveProvider(body("", "digitado", cstFakeA))
	if st != 200 {
		t.Fatal(raw)
	}
	l.wait(id)
	rtrCollect(context.Background(), false) // o laço do Studio
	if up.n() != 1 {
		t.Errorf("%d leituras da lista", up.n())
	}
	if n() != 2 {
		t.Errorf("entrou sozinho no /model: %d", n())
	}
	for i := 0; i < 100 && l.queue(pickKimi) == "Silk"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	pickWant(t, l.queue(pickKimi), "Silk > Novo")
	// nem ao ligar o Router de novo
	d, _ := cst.load()
	cstMust(t, rtrChange(func(c *rtrCfg) error { rtrSeed(c, d.Providers[4:], nil); return nil }))
	if n() != 2 {
		t.Error("entrou ao ligar de novo")
	}
	// o digitado aparece como publicado, e dá para marcar
	_, v, _ := l.call("/router", "")
	if x := v.Lists[id]; len(x.Models) != 4 || x.Models[0].ID != "digitado" {
		t.Errorf("%+v", x)
	}
	if st, _, raw := l.pick([]string{"digitado"}, nil); st != 200 {
		t.Error(raw)
	}
	// provedor sem lista
	up.set(rtrSays(404, `{}`))
	st, id2, raw := l.saveProvider(body("", "sem-lista", cstFakeA))
	if st != 200 {
		t.Fatal(raw)
	}
	l.wait(id2)
	_, v, _ = l.call("/router", "")
	if x := v.Lists[id2]; x.Error == "" || len(x.Models) != 1 || x.Models[0].ID != "sem-lista" {
		t.Errorf("%+v", x)
	}
	if st, v, raw = l.pick([]string{"SEM-LISTA"}, nil); st != 200 || v.Models[len(v.Models)-1].ID != "sem-lista" {
		t.Error(raw)
	}
}

func TestClaudeRouterSaveWithoutModel(t *testing.T) {
	l := newPickLab(t)
	up := newRtrUp(t)
	count := func() int { d, _ := cst.load(); return len(d.Providers) }
	body := func(id, url, catalog, key string) string {
		return fmt.Sprintf(`{"provider":{"id":%q,"name":"Novo","catalog":%q,"base_url":%q,"main":""},"key":%q}`, id, catalog, url, key)
	}
	fails := func(b, want string) {
		t.Helper()
		was, _ := os.ReadFile(cstPath())
		st, _, raw := l.saveProvider(b)
		if now, _ := os.ReadFile(cstPath()); st < 400 || !strings.Contains(raw, want) || string(now) != string(was) || strings.Contains(raw, cstFakeA) {
			t.Errorf("%d %.300s, queria %q", st, raw, want)
		}
	}
	up.set(rtrSays(401, `{}`))
	fails(body("", up.URL, "", cstFakeA), "recusou a chave")
	up.set(rtrSays(404, `{}`))
	fails(body("", up.URL, "", cstFakeA), "Avançado")
	up.set(rtrSays(200, pickList(`{"id":"x","type":"image"}`)))
	fails(body("", up.URL, "", cstFakeA), "Avançado")
	n := up.n()
	fails(body("", up.URL, "", ""), "chave")
	fails(body("", "http://exemplo.com", "", cstFakeA), "https")
	if up.n() != n {
		t.Error("pediu à toa")
	}

	// o primeiro que serve; a lista já fica guardada, sem outra leitura
	up.set(rtrSays(200, pickList(`{"id":"img","type":"image"}`, `{"id":"text-embedding-3"}`, `{"id":"bom"}`, `{"id":"outro"}`)))
	n = up.n()
	st, id, raw := l.saveProvider(body("", up.URL, "", cstFakeA))
	p, _ := cst.provider(id)
	if st != 200 || p.Main != "bom" || len(rtrLoadLists()[id].Models) != 4 {
		t.Fatalf("%d %+v %.300s", st, p, raw)
	}
	rtrCollect(context.Background(), false)
	if up.n() != n+1 {
		t.Errorf("%d leituras", up.n()-n)
	}
	// o padrão do catálogo, se estiver na lista
	st, id, raw = l.saveProvider(body("", l.oc.URL+"/go/anthropic", "opencode-go", cstFakeB))
	if p, _ = cst.provider(id); st != 200 || p.Main != "qwen3.8-max" {
		t.Errorf("%d %+v %.300s", st, p, raw)
	}
	// a chave guardada só vai ao servidor dela
	spy := newRtrUp(t)
	d, _ := cst.load()
	fails(body(d.Providers[4].ID, strings.Replace(spy.URL, "127.0.0.1", "localhost", 1), "", ""), "digite a chave")
	if spy.n() != 0 {
		t.Error("mandou a chave a outro servidor")
	}
	if st, _, raw = l.saveProvider(body(d.Providers[4].ID, up.URL, "", "")); st != 200 {
		t.Errorf("com a chave guardada: %.300s", raw)
	}
	// com o Router desligado, o modelo é obrigatório e nada é lido
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.On = false; return nil }))
	n = up.n()
	fails(body("", up.URL, "", cstFakeA), "escreva o modelo principal")
	if up.n() != n || count() != 6 {
		t.Errorf("%d pedidos, %d provedores", up.n()-n, count())
	}
}

// Ler a lista não segura a tela nem as gravações.
func TestClaudeRouterReadHoldsNoLock(t *testing.T) {
	l := newPickLab(t)
	up := newRtrUp(t)
	in, out := make(chan bool), make(chan bool)
	up.set(func(w http.ResponseWriter, r *http.Request) {
		in <- true
		<-out
		_, _ = io.WriteString(w, pickIDs("m"))
	})
	done := make(chan int)
	go func() {
		st, _, _ := l.saveProvider(`{"provider":{"name":"Lento","base_url":"` + up.URL + `","main":""},"key":"` + cstFakeA + `"}`)
		done <- st
	}()
	<-in
	t0 := time.Now()
	rtrNoteList(l.pOp, []rtrListed{{ID: "glm-5.4"}}, nil, time.Now())
	if st, _, raw := l.pick([]string{"glm-5.4"}, nil); st != 200 {
		t.Error(raw)
	}
	if d := time.Since(t0); d > 5*time.Second {
		t.Errorf("esperou %s", d)
	}
	close(out)
	if st := <-done; st != 200 {
		t.Error(st)
	}
}

// Juntar um provedor muda o "Atendido por" do /model: o perfil é gravado uma vez, e só quando mudou.
func TestClaudeRouterJoinProfile(t *testing.T) {
	home, _ := cstLab(t)
	rtrFakeProcess(t)
	a, b := newRtrUp(t), newRtrUp(t)
	a.set(rtrSays(200, pickIDs("m-1", "m-2")))
	b.set(rtrSays(500, ``))
	file := filepath.Join(home, ".claude-silk", "settings.json")
	cstWrite(t, file, `{}`)
	_, err := cstSave(cstProvider{Name: "Alfa", BaseURL: a.URL, cstModels: cstModels{Main: "m-1"}}, cstFakeA)
	cstMust(t, err)
	idb, err := cstSave(cstProvider{Name: "Beta", BaseURL: b.URL, cstModels: cstModels{Main: "x-9"}}, cstFakeB)
	cstMust(t, err)
	ctx := context.Background()
	cstMust(t, rtrTurnOn(ctx))
	defer func() { cstMust(t, rtrTurnOff(ctx)) }()
	read := func() string { x, _ := os.ReadFile(file); return string(x) }
	if s := read(); !strings.Contains(s, `"m-1"`) || !strings.Contains(s, `"x-9"`) { // a primeira vez semeia
		t.Fatal(s)
	}
	b.set(rtrSays(200, pickIDs("M-1")))
	rtrCollect(ctx, true)
	if s := read(); !strings.Contains(s, "Atendido por Alfa e Beta") {
		t.Fatal(s)
	}
	st0, _ := os.Stat(file)
	cfg0, _ := os.Stat(rtrPath())
	time.Sleep(20 * time.Millisecond)
	rtrCollect(ctx, true)
	st1, _ := os.Stat(file)
	cfg1, _ := os.Stat(rtrPath())
	if !st0.ModTime().Equal(st1.ModTime()) || !cfg0.ModTime().Equal(cfg1.ModTime()) {
		t.Error("gravou sem mudança")
	}
	_ = idb
}

// O estado de antes desta versão abre igual; e o novo abre num programa antigo sem perder nada.
func TestClaudeRouterPickOldFile(t *testing.T) {
	l := newPickLab(t)
	old := `{"on":true,"port":1,"models":[{"id":"a","name":"A","context":5000,"routes":[{"provider":"` + l.pSlk + `","model":"a"}]}],"auto":{},"seeded":["x|y"],"ignored":["a|` + l.pOp + `|a"]}`
	cstMust(t, os.WriteFile(rtrPath(), []byte(old), 0o600))
	cstMust(t, os.WriteFile(rtrListsPath(), []byte(`{"`+l.pOp+`":{"at":5,"tried":5,"models":[{"id":"a"},{"id":"b","context":2000}]}}`), 0o600))
	if rtrAutoJoin(l.pOp) {
		t.Error("juntou o recusado")
	}
	if st, _, raw := l.pick([]string{"b"}, nil); st != 200 {
		t.Fatal(raw)
	}
	l.save("b", func(m *rtrModel) { m.Routes = []rtrRoute{{Provider: l.pSlk, Model: "b"}} })
	// os campos do arquivo que o programa anterior (f413c2c) conhece
	var c struct {
		On, WSL        bool
		Port, TokenRev int
		Models         []struct {
			ID, Name, Auto           string
			Hidden                   bool
			Context, Output, Compact int
			Routes                   []rtrRoute
		}
		Sides           map[string]any
		Auto            map[string]any
		Seeded, Ignored []string
	}
	b, _ := os.ReadFile(rtrPath())
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	cstMust(t, dec.Decode(&c))
	if len(c.Models) != 2 || c.Models[0].Context != 5000 || c.Models[1].Context != 2000 || c.Seeded[0] != "x|y" || fmt.Sprint(c.Ignored) != "[a|"+l.pOp+"|a b|"+l.pOp+"|*]" {
		t.Errorf("%s", b)
	}
}

// pickBench: o estado pesado: os quatro provedores e n modelos no /model.
func pickBench(b *testing.B, n int) {
	b.Helper()
	b.Setenv("BETHSTUDIO_DATA_DIR", b.TempDir())
	secrets.load(dataDir())
	was := cstSides
	cstSides = func(context.Context) []cstSide { return nil }
	b.Cleanup(func() { secrets.load(""); cstSides = was })
	lists := [][]string{{"deepseek-v4.1-flash-1214-uncensored"}, nil, pickOpenIDs(), pickSilkIDs()}
	lists[1], _, _ = pickGo()
	var ids []string
	for i, l := range lists {
		id, err := cstSave(cstProvider{Name: fmt.Sprint("P", i), BaseURL: "https://exemplo.invalid", cstModels: cstModels{Main: l[0]}}, cstFakeA)
		if err != nil {
			b.Fatal(err)
		}
		ids = append(ids, id)
		var ms []rtrListed
		for _, x := range l {
			ms = append(ms, rtrListed{ID: x, Context: 1000000})
		}
		rtrNoteList(id, ms, nil, time.Now())
	}
	_ = rtrChange(func(c *rtrCfg) error {
		c.On, c.Port = true, 1
		for _, x := range pickOpenIDs()[:n] {
			c.Models = append(c.Models, rtrModel{ID: x, Name: x, Routes: []rtrRoute{{Provider: ids[2], Model: x}}})
		}
		return nil
	})
}

func BenchmarkClaudeRouterState(b *testing.B) {
	for _, n := range []int{3, 200} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			pickBench(b, n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if v, err := rtrState(context.Background()); err != nil || len(v.Models) != n {
					b.Fatal(err)
				}
			}
		})
	}
}
