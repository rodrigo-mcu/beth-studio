package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Chaves falsas, só para os testes.
const (
	cstFakeA = "chave-falsa-AAAA1111"
	cstFakeB = "chave-falsa-BBBB2222"
)

// cstServer: um provedor falso. Aceita uma chave e uma lista de modelos.
func cstServer(t *testing.T, key string, models ...string) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	seen := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		*seen = append(*seen, b.Model)
		mu.Unlock()
		k := r.Header.Get("X-Api-Key")
		if r.URL.Path != "/v1/messages" || r.URL.RawQuery != "" {
			w.WriteHeader(404)
			return
		}
		if k != key || r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("X-Claude-Code-Session-Id") == "" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid key `+k+`, ends in ****`+k[max(0, len(k)-4):]+`"}}`)
			return
		}
		if !containsStr(models, b.Model) {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":{"message":"model `+b.Model+` does not exist"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"type":"message","content":[]}`)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

// cstLab: dados do Studio e pasta do usuário descartáveis.
func cstLab(t *testing.T) (home string, side cstSide) {
	t.Helper()
	data := t.TempDir()
	home = t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", data)
	secrets.load(data)
	t.Cleanup(func() { secrets.load("") })
	oldSides, oldTool, oldRecs := cstSides, ponteToolPath, cstRecords
	ponteToolPath = func() string { return `C:\Beth Studio\bethstudio-tool.exe` }
	cstRecords = func() []agentRecord { return nil }
	kind := "local"
	if runtime.GOOS == "windows" {
		kind = "windows"
	}
	cstSides = func(context.Context) []cstSide {
		return []cstSide{cstFill(cstSide{ID: "aqui", Kind: kind, Label: "Teste", Running: true, Home: home, fs: cstLocalFS{home}})}
	}
	t.Cleanup(func() { cstSides, ponteToolPath, cstRecords = oldSides, oldTool, oldRecs; cstPanesReset() })
	return home, cstSides(context.Background())[0]
}

func cstWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func cstMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestClaudeStudioApplyKeepsTheRest(t *testing.T) {
	old := `{
  "z_primeiro": 1.50,
  "apiKeyHelper": "echo $SILK_FALSA",
  "permissions": {"allow": ["Bash(a && b <c>)"]},
  "env": {"MINHA": "x", "ANTHROPIC_BASE_URL": "https://a.example", "ANTHROPIC_DEFAULT_MODEL": "velho", "ANTHROPIC_MODEL": "velho",
    "CLAUDE_CODE_MAX_OUTPUT_TOKENS": "32000", "CLAUDE_CODE_AUTO_COMPACT_WINDOW": "900000", "ANTHROPIC_API_KEY": "", "CLAUDE_CODE_USE_BEDROCK": ""},
  "model": "velho",
  "modelPicker": {"replaceBuiltInOptions": true, "options": [{"model": "velho", "label": "Velho", "behavesAs": "claude-opus-4-8"}]},
  "hooks": {}
}`
	p := cstProvider{ID: "p0123456789ab", BaseURL: "https://b.example", cstModels: cstModels{Main: "novo", Haiku: "mini", Context: 200000}}
	next, err := cstApply([]byte(old), p, "cat 'x' #r1")
	cstMust(t, err)
	s := string(next)
	for _, want := range []string{`"z_primeiro": 1.50`, `"Bash(a && b <c>)"`, `"MINHA": "x"`, `"CLAUDE_CODE_USE_BEDROCK": ""`, `"hooks": {}`,
		`"ANTHROPIC_BASE_URL": "https://b.example"`, `"ANTHROPIC_DEFAULT_OPUS_MODEL": "novo"`, `"ANTHROPIC_DEFAULT_HAIKU_MODEL": "mini"`, `"ANTHROPIC_SMALL_FAST_MODEL": "mini"`,
		`"ANTHROPIC_MODEL": "novo"`, `"model": "novo"`, `"CLAUDE_CODE_MAX_CONTEXT_TOKENS": "200000"`, `"CLAUDE_CODE_MAX_OUTPUT_TOKENS": ""`,
		`"CLAUDE_CODE_AUTO_COMPACT_WINDOW": "200000"`, `"ANTHROPIC_AUTH_TOKEN": ""`, `"apiKeyHelper": "cat 'x' #r1"`} {
		if !strings.Contains(s, want) {
			t.Errorf("faltou %s em\n%s", want, s)
		}
	}
	if strings.Contains(s, "velho") || strings.Index(s, "z_primeiro") > strings.Index(s, "permissions") {
		t.Errorf("sobrou o provedor anterior ou a ordem mudou:\n%s", s)
	}
	again, err := cstApply(next, p, "cat 'x' #r1")
	cstMust(t, err)
	if !bytes.Equal(again, next) {
		t.Error("aplicar duas vezes mudou o arquivo")
	}
	// voltar: só o que é do provedor; o que a pessoa mudou depois fica
	cur := strings.Replace(s, `"MINHA": "x"`, `"MINHA": "y"`, 1)
	back, err := cstRestore([]byte(cur), []byte(old))
	cstMust(t, err)
	a, _ := cstReadCfg([]byte(old))
	b, _ := cstReadCfg(back)
	if a.full() != b.full() || a.BaseURL != b.BaseURL || a.Helper != b.Helper || b.Pinned != "velho" || !strings.Contains(string(back), `"MINHA": "y"`) || !strings.Contains(string(back), "behavesAs") {
		t.Errorf("voltar: %s", back)
	}
	for _, bad := range []string{"{", "[]", `{"env": 3}`, "{} x"} {
		if _, err := cstApply([]byte(bad), p, "h"); err == nil {
			t.Errorf("aceitou %q", bad)
		}
	}
}

func TestClaudeStudioNeverTouchesDefaultClaude(t *testing.T) {
	home, _ := cstLab(t)
	fs := cstLocalFS{home}
	ctx := context.Background()
	std := filepath.Join(home, ".claude", "settings.json")
	cstWrite(t, std, `{"meu": true}`)
	for _, prof := range []string{".claude", "", ".", "..", ".claude/.claude-silk", ".claude-silk/../.claude", ".claude-max1", "claude"} {
		if err := fs.write(ctx, prof, "settings.json", []byte("{}"), nil, false); err == nil {
			t.Errorf("gravou em %q", prof)
		}
	}
	for _, rel := range []string{"../.claude/settings.json", "outro.json", "beth-studio/../../.claude/x.key", "beth-studio/x.key"} {
		if err := fs.write(ctx, ".claude-silk", rel, []byte("{}"), nil, false); err == nil {
			t.Errorf("gravou %q", rel)
		}
	}
	if err := (cstSide{Running: true, Profile: ".claude"}).usable(); err == nil {
		t.Error("aceitou o lado apontando para ~/.claude")
	}
	// a pasta do perfil, ou só o settings.json, como atalho para o Claude padrão
	link := filepath.Join(home, ".claude-silk")
	if err := os.Symlink(filepath.Join(home, ".claude"), link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, filepath.Join(home, ".claude")).CombinedOutput(); err != nil {
			t.Skipf("sem como criar atalho: %s", out)
		}
	}
	if err := fs.write(ctx, ".claude-silk", "settings.json", []byte("{}"), nil, false); err == nil {
		t.Error("gravou pelo atalho da pasta")
	}
	if err := os.Symlink(std, filepath.Join(home, "x")); err == nil {
		cstMust(t, os.MkdirAll(filepath.Join(home, ".claude-studio"), 0o755))
		cstMust(t, os.Symlink(std, filepath.Join(home, ".claude-studio", "settings.json")))
		if err := fs.write(ctx, ".claude-studio", "settings.json", []byte("{}"), nil, false); err == nil {
			t.Error("gravou pelo atalho do arquivo")
		}
	}
	if b, _ := os.ReadFile(std); string(b) != `{"meu": true}` {
		t.Fatalf("~/.claude mudou: %s", b)
	}
	if m, _ := filepath.Glob(filepath.Join(home, ".claude", "*")); len(m) != 1 {
		t.Fatalf("arquivos a mais em ~/.claude: %v", m)
	}
}

func TestClaudeStudioSwitch(t *testing.T) {
	home, side := cstLab(t)
	ctx := context.Background()
	a, _ := cstServer(t, cstFakeA, "modelo-a")
	b, seenB := cstServer(t, cstFakeB, "modelo-b", "mini-b")
	helper := "echo " + cstFakeA
	file := filepath.Join(home, ".claude-silk", "settings.json")
	orig := `{"apiKeyHelper":"` + helper + `","env":{"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a"},"permissions":{"allow":["Read"]}}`
	cstWrite(t, file, orig)
	side = cstSides(ctx)[0]
	if side.Profile != ".claude-silk" {
		t.Fatalf("pasta: %s", side.Profile)
	}
	h := newHub(false)
	v := h.cstState(ctx)
	if len(v.Providers) != 1 || v.Sides[0].Provider != v.Providers[0].ID || v.Sides[0].Stale || v.Providers[0].HasKey || len(v.Providers[0].KeySides) != 1 {
		t.Fatalf("importar: %+v", v)
	}
	if v = h.cstState(ctx); len(v.Providers) != 1 {
		t.Fatal("importou de novo")
	}
	old := v.Providers[0].ID
	if raw, _ := json.Marshal(v); strings.Contains(string(raw), cstFakeA) || strings.Contains(string(raw), "echo ") {
		t.Fatal("a chave (ou o comando dela) foi para a interface")
	}

	// chave errada: nada muda
	id, err := cstSave(cstProvider{Name: "B", BaseURL: b.URL + "/v1", cstModels: cstModels{Main: "modelo-b[1m]", Haiku: "mini-b"}}, "chave-falsa-errada")
	cstMust(t, err)
	err = cstUse(ctx, id, side, true)
	if ce, ok := err.(*cstError); !ok || ce.Code != "recusada" || strings.Contains(err.Error(), "errada") || strings.Contains(err.Error(), "****") {
		t.Fatalf("chave errada: %v", err)
	}
	if now, _ := os.ReadFile(file); string(now) != orig {
		t.Fatal("a troca recusada mexeu no arquivo")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-silk", cstPrevFile)); err == nil {
		t.Fatal("a troca recusada deixou cópia")
	}
	// modelo que não existe
	_, err = cstSave(cstProvider{ID: id, Name: "B", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b", Haiku: "nao-ha"}}, cstFakeB)
	cstMust(t, err)
	if ce, ok := cstUse(ctx, id, side, false).(*cstError); !ok || ce.Code != "modelo" || !strings.Contains(ce.Msg, "nao-ha") {
		t.Fatalf("modelo: %v", ce)
	}
	// agora vale; o [1m] não vai no pedido
	*seenB = nil
	_, err = cstSave(cstProvider{ID: id, Name: "B", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b[1m]", Haiku: "mini-b", Context: 1000000}}, "")
	cstMust(t, err)
	cstMust(t, cstUse(ctx, id, side, false))
	if len(*seenB) != 2 || strings.Contains(strings.Join(*seenB, " "), "[") {
		t.Fatalf("testou %v", *seenB)
	}
	now, _ := os.ReadFile(file)
	cfg, err := cstReadCfg(now)
	cstMust(t, err)
	if cfg.BaseURL != b.URL || cfg.Main != "modelo-b[1m]" || !strings.Contains(string(now), `"Read"`) || strings.Contains(string(now), cstFakeB) || !strings.Contains(cfg.Helper, id) {
		t.Fatalf("trocado: %s", now)
	}
	keyFile := filepath.Join(home, ".claude-silk", "beth-studio", id+".key")
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(keyFile); err == nil {
			t.Fatal("no Windows a chave fica só no cofre")
		}
		if cfg.Helper != `"C:/Beth Studio/bethstudio-tool.exe" claude-studio-key `+id+" r2" {
			t.Fatalf("helper: %s", cfg.Helper)
		}
	} else {
		st, err := os.Stat(keyFile)
		cstMust(t, err)
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("permissão da chave: %v", st.Mode())
		}
		if k, err := side.fs.runHelper(ctx, cfg.Helper); err != nil || k != cstFakeB {
			t.Fatalf("helper: %v", err)
		}
	}
	if v = h.cstState(ctx); v.Sides[0].Provider != id || v.Sides[0].Stale || !v.Sides[0].CanUndo || len(v.Providers) != 2 {
		t.Fatalf("em uso: %+v", v.Sides[0])
	}
	// o cadastro mudou depois: a página avisa
	_, err = cstSave(cstProvider{ID: id, Name: "B", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b", Context: 1000000}}, "")
	cstMust(t, err)
	if v = h.cstState(ctx); !v.Sides[0].Stale {
		t.Fatal("não avisou que o cadastro mudou")
	}
	if err := cstRemove(ctx, id, []cstSide{side}); err == nil {
		t.Fatal("apagou o provedor em uso")
	}
	// voltar ao anterior e voltar de novo
	cstMust(t, cstUndo(ctx, side))
	if v = h.cstState(ctx); v.Sides[0].Provider != old {
		t.Fatalf("voltar: %+v", v.Sides[0])
	}
	cstMust(t, cstUndo(ctx, side))
	if v = h.cstState(ctx); v.Sides[0].Provider != id {
		t.Fatalf("refazer: %+v", v.Sides[0])
	}
	// o provedor importado volta pelo comando que ele já tinha
	cstMust(t, cstUse(ctx, old, side, false))
	now, _ = os.ReadFile(file)
	if cfg, _ = cstReadCfg(now); cfg.Helper != helper || cfg.BaseURL != a.URL {
		t.Fatalf("importado: %s", now)
	}
	cstMust(t, cstRemove(ctx, id, []cstSide{side}))
	if cstKey(id) != "" {
		t.Fatal("a chave ficou no cofre")
	}
	if b, err := os.ReadFile(keyFile); err == nil && len(b) != 0 {
		t.Fatal("a chave ficou no arquivo")
	}
	if err := cstUndo(ctx, side); err == nil {
		t.Fatal("voltou para um provedor apagado")
	}
}

func TestClaudeStudioImportInlineKeyAndNewProfile(t *testing.T) {
	home, side := cstLab(t)
	ctx := context.Background()
	h := newHub(false)
	if v := h.cstState(ctx); v.Sides[0].Exists || v.Sides[0].Profile != "~/.claude-studio" || len(v.Providers) != 0 {
		t.Fatalf("sem perfil: %+v", v)
	}
	srv, _ := cstServer(t, cstFakeA, "m")
	id, err := cstSave(cstProvider{Name: "Novo", BaseURL: srv.URL, cstModels: cstModels{Main: "m"}}, cstFakeA)
	cstMust(t, err)
	cstMust(t, cstUse(ctx, id, side, false))
	if _, err := os.Stat(filepath.Join(home, ".claude-studio", "settings.json")); err != nil {
		t.Fatal("não criou o perfil")
	}
	if v := h.cstState(ctx); v.Sides[0].Provider != id || v.Sides[0].CanUndo {
		t.Fatalf("%+v", v.Sides[0])
	}
	// chave escrita em env: vai para o cofre
	cfg, _ := cstReadCfg([]byte(`{"env":{"ANTHROPIC_BASE_URL":"https://api.deepseek.com/anthropic","ANTHROPIC_AUTH_TOKEN":"` + cstFakeB + `","ANTHROPIC_MODEL":"x"}}`))
	i1, err := cstImport("aqui", cfg)
	cstMust(t, err)
	i2, _ := cstImport("aqui", cfg)
	p, _ := cst.provider(i1)
	if i1 == "" || i1 != i2 || cstKey(i1) != cstFakeB || p.Name != "DeepSeek" || p.Catalog != "deepseek" {
		t.Fatalf("inline: %q %q %+v", i1, i2, p)
	}
	if b, _ := os.ReadFile(cstPath()); strings.Contains(string(b), cstFakeB) {
		t.Fatal("a chave ficou no cadastro")
	}
	// o apiKeyHelper do Windows lê o cofre
	var out, errOut bytes.Buffer
	if code := cstKeyMain([]string{i1, "r1"}, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != cstFakeB {
		t.Fatalf("cofre: %d %s", code, errOut.String())
	}
	out.Reset()
	if code := cstKeyMain([]string{"p000000000000"}, &out, &errOut); code == 0 || out.Len() > 0 {
		t.Fatal("provedor sem chave")
	}
	// outro servidor não recebe a chave guardada
	if _, err := cstSave(cstProvider{ID: i1, Name: "x", BaseURL: "https://outro.example", cstModels: cstModels{Main: "x"}}, ""); err == nil {
		t.Fatal("a chave iria para outro servidor")
	}
}

func TestClaudeStudioChangedMeanwhile(t *testing.T) {
	home, side := cstLab(t)
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), `{"a":2}`)
	old := []byte(`{"a":1}`)
	if err := side.fs.write(context.Background(), ".claude-silk", "settings.json", []byte(`{}`), &old, false); err != errCstChanged {
		t.Fatalf("%v", err)
	}
}

func TestClaudeStudioCommand(t *testing.T) {
	home, side := cstLab(t)
	ctx := context.Background()
	if st, _ := side.fs.command(ctx); st != "" {
		t.Fatal(st)
	}
	cstMust(t, side.fs.install(ctx))
	cstMust(t, side.fs.install(ctx)) // o nosso pode ser atualizado
	if st, _ := side.fs.command(ctx); st != "ours" {
		t.Fatal(st)
	}
	mine := filepath.Join(home, ".local", "bin", "claude-studio")
	cstWrite(t, mine, "#!/bin/sh\necho meu\n")
	if err := side.fs.install(ctx); err != errCstForeign {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(mine); !strings.Contains(string(b), "echo meu") {
		t.Fatal("sobrescreveu o arquivo da pessoa")
	}
	if strings.Count(cstCommandCmd, "\n") != strings.Count(cstCommandCmd, "\r\n") || strings.Contains(cstCommandSh, "\r") {
		t.Fatal("fim de linha errado")
	}
}

func TestClaudeStudioClassify(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{200, `{"type":"message","content":[]}`, "ok"},
		{200, `<html>`, "formato"},
		{200, `{"choices":[]}`, "formato"},
		{302, ``, "formato"},
		{401, `{"type":"error","error":{"type":"authentication_error","message":"Invalid API key provided."}}`, "recusada"},
		{402, `{}`, "sem_credito"},
		{403, `{"error":{"message":"Insufficient credits"}}`, "sem_credito"},
		{429, `{"error":{"message":"You exceeded your current quota"}}`, "sem_credito"},
		{429, `{"error":{"message":"slow down"}}`, "limite"},
		{404, `{"error":{"message":"model: abc not found"}}`, "modelo"},
		{400, `{"error":{"message":"Unknown model abc"}}`, "modelo"},
		{404, `404 page not found`, "formato"},
		{400, `{"error":{"message":"messages: bad"}}`, "formato"},
		{503, `x`, "servidor"},
	} {
		if got, _ := cstClassify(c.status, []byte(c.body), "abc"); got != c.want {
			t.Errorf("%d %s: %s, esperado %s", c.status, c.body, got, c.want)
		}
	}
	if s := cstProviderSays([]byte(`{"error":{"message":"Your api key: ****alsa is invalid, `+cstFakeA+`"}}`), cstFakeA); strings.Contains(s, "alsa") || strings.Contains(s, "AAAA") {
		t.Errorf("a chave vazou: %s", s)
	}
}

func TestClaudeStudioBalanceText(t *testing.T) {
	for _, c := range [][3]string{
		{"opencheap", `{"balanceUsd":12.5,"currency":"USD"}`, "saldo US$ 12,50"},
		{"nano-gpt", `{"usd_balance":"129.46956147","nano_balance":"26.71801147","nanoDepositAddress":"nano_1x"}`, "saldo US$ 129,47"},
		{"kimi", `{"code":0,"data":{"available_balance":49.58894}}`, "saldo US$ 49,59"},
		{"deepseek", `{"balance_infos":[{"currency":"CNY","total_balance":"110.00"}]}`, "saldo ¥ 110,00"},
		{"openrouter", `{"data":{"limit_remaining":4.5}}`, "limite da chave: restam US$ 4,50"},
		{"openrouter", `{"data":{"limit_remaining":null}}`, ""},
		{"opencode-go", `{"usage":{"rolling":{"status":"ok","percent":12},"weekly":{"status":"ok","percent":3}}}`, "usado: 5 horas 12%, semana 3%"},
		{"compute-cheap", `{"wallet":{"spendableNanocredits":"12340000000","state":"active"},"usage":{}}`, "saldo US$ 12,34"},
		{"compute-cheap", `{"wallet":{}}`, ""},
		{"malibu", `{"algo":1}`, ""},
	} {
		if got := cstBalanceText(c[0], []byte(c[1])); got != c[2] {
			t.Errorf("%s: %q", c[0], got)
		}
	}
}

func TestClaudeStudioURLsAndCatalog(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.x.com/v1/messages": "https://api.x.com", "https://api.x.com/v1/": "https://api.x.com", " https://x.com/anthropic ": "https://x.com/anthropic",
		"http://127.0.0.1:8080": "http://127.0.0.1:8080", "http://x.com": "", "https://u:p@x.com": "", "https://x.com?k=1": "", "ftp://x": "", "": "", "https://x.com/'a": "",
	} {
		if got, err := cstCleanURL(in); got != want || (err != nil) != (want == "") {
			t.Errorf("%q -> %q %v", in, got, err)
		}
	}
	for _, c := range cstCatalog {
		p := cstProvider{Name: c.Name, BaseURL: c.BaseURL, Catalog: c.ID, cstModels: c.cstModels}
		if err := cstClean(&p); err != nil || p.BaseURL != c.BaseURL || cstCatalogOf(p) == nil {
			t.Errorf("%s: %v", c.ID, err)
		}
	}
	if cstCatalogOf(cstProvider{Catalog: "kimi", BaseURL: "https://outro.example"}) != nil {
		t.Error("o saldo mandaria a chave de outro servidor")
	}
}

func TestClaudeStudioPanesAndAPI(t *testing.T) {
	home, side := cstLab(t)
	cstWrite(t, filepath.Join(home, ".claude-silk", "settings.json"), `{"apiKeyHelper":"echo x","env":{"ANTHROPIC_BASE_URL":"https://api.silkcompute.com","ANTHROPIC_DEFAULT_MODEL":"m","CLAUDE_CODE_MAX_CONTEXT_TOKENS":"1048576"}}`)
	side = cstSides(context.Background())[0]
	recs := []agentRecord{
		{SessionID: "aaaaaaaa-1111", Pane: 7, Side: "windows", Profile: side.dir(), At: 1},
		{SessionID: "bbbbbbbb-1111", Pane: 8, Side: "windows", At: 1},
		{SessionID: "cccccccc-1111", Pane: 9, Side: "windows", Profile: side.dir(), At: 1},            // terminal que já fechou
		{SessionID: "dddddddd-1111", Pane: 10, Side: "windows", Profile: side.dir(), At: 1, Ended: 2}, // saiu do Claude
	}
	cstRecords = func() []agentRecord { return recs }
	h := newHub(false)
	h.lastList = []byte(`{"panes":[{"pane_id":7},{"pane_id":8},{"pane_id":10}]}`)
	s := &server{hub: h}
	do := func(method, path, body, remote string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/claude-studio"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.serveClaudeStudio(rr, r, remote)
		return rr
	}
	var pv cstPanesView
	_ = json.Unmarshal(do("GET", "/panes", "", "").Body.Bytes(), &pv)
	if len(pv.Panes) != 1 || pv.Panes[7].Name != "Silk" || pv.Panes[7].Context != 1048576 {
		t.Fatalf("panes: %+v", pv)
	}
	if rr := do("GET", "", "", "celular"); rr.Code != 403 {
		t.Fatal("abriu fora do PC")
	}
	if !remoteBlocked("/api/claude-studio/save", "POST") {
		t.Fatal("remote_gate")
	}
	rr := do("POST", "/save", `{"provider":{"name":"K","catalog":"kimi","base_url":"https://api.moonshot.ai/anthropic","main":"kimi-k3[1m]","context":1000000},"key":"`+cstFakeB+`"}`, "")
	var v cstView
	_ = json.Unmarshal(rr.Body.Bytes(), &v)
	if rr.Code != 200 || v.ID == "" || strings.Contains(rr.Body.String(), "BBBB") || len(v.Providers) != 2 || !v.Providers[1].HasKey || v.Providers[1].Context != 1000000 {
		t.Fatalf("save: %d %s", rr.Code, rr.Body)
	}
	if rr := do("POST", "/use", `{"id":"`+v.ID+`","side":"wsl:Outra"}`, ""); rr.Code != 400 {
		t.Fatalf("lado: %d", rr.Code)
	}
	// sem nenhum terminal do perfil, nem as pastas são consultadas
	recs = nil
	cstPanesReset()
	cstSides = func(context.Context) []cstSide { t.Fatal("consultou os lados à toa"); return nil }
	do("GET", "/panes", "", "")
}

// TestClaudeStudioWSLReal: os scripts de gravação numa distro de verdade, com HOME numa pasta
// temporária dela. Só com BETHSTUDIO_TEST_WSL=<distro>.
func TestClaudeStudioWSLReal(t *testing.T) {
	distro := os.Getenv("BETHSTUDIO_TEST_WSL")
	if distro == "" || runtime.GOOS != "windows" {
		t.Skip("defina BETHSTUDIO_TEST_WSL")
	}
	cstLab(t)
	ctx := context.Background()
	run := cstRunWSL
	out, code, err := run(ctx, distro, nil, "mktemp -d /tmp/beth-cst-XXXXXX")
	if err != nil || code != 0 {
		t.Fatal(out, code, err)
	}
	home := strings.TrimSpace(out)
	t.Log("pasta de teste:", home)
	cstRunWSL = func(ctx context.Context, d string, in []byte, script string, args ...string) (string, int, error) {
		return run(ctx, d, in, "HOME="+home+"; export HOME\n"+script, args...)
	}
	t.Cleanup(func() { cstRunWSL = run })
	fs := cstWSLFS{distro: distro, unc: `\\wsl.localhost\` + distro + strings.ReplaceAll(home, "/", `\`)}
	sh := func(script string) string {
		o, _, _ := cstRunWSL(ctx, distro, nil, script)
		return strings.TrimSpace(o)
	}
	sh(`mkdir "$HOME/.claude" "$HOME/.claude-silk"; echo '{"meu":1}' > "$HOME/.claude/settings.json"; echo '{"a":1}' > "$HOME/.claude-silk/settings.json"; chmod 640 "$HOME/.claude-silk/settings.json"`)
	side := cstFill(cstSide{ID: "wsl:x", Kind: "wsl", Distro: distro, Label: "WSL", Running: true, Home: home, fs: fs})
	srv, _ := cstServer(t, cstFakeA, "m")
	id, err := cstSave(cstProvider{Name: "ação", BaseURL: srv.URL, cstModels: cstModels{Main: "m"}}, cstFakeA)
	cstMust(t, err)
	cstMust(t, cstUse(ctx, id, side, false))
	b, err := side.fs.read(".claude-silk/settings.json")
	cstMust(t, err)
	cfg, err := cstReadCfg(b)
	cstMust(t, err)
	if got := sh(cfg.Helper); got != cstFakeA {
		t.Fatalf("helper %q deu %q", cfg.Helper, got)
	}
	if k, err := side.fs.runHelper(ctx, cfg.Helper); err != nil || k != cstFakeA {
		t.Fatalf("runHelper: %q %v", k, err)
	}
	if got := sh(`cd "$HOME/.claude-silk"; stat -c %a settings.json settings.json.beth-anterior beth-studio beth-studio/*.key | tr '\n' ' '`); got != "640 600 700 600" {
		t.Fatalf("permissões: %s", got)
	}
	cstMust(t, cstUndo(ctx, side))
	stale := []byte("{}")
	if err := side.fs.write(ctx, ".claude-silk", "settings.json", []byte("{}"), &stale, false); err != errCstChanged {
		t.Fatalf("mudou no meio: %v", err)
	}
	// atalho para o Claude padrão
	sh(`ln -s "$HOME/.claude" "$HOME/.claude-studio"; mv "$HOME/.claude-silk/settings.json" "$HOME/.claude-silk/s"; ln -s "$HOME/.claude/settings.json" "$HOME/.claude-silk/settings.json"`)
	for _, prof := range []string{".claude-studio", ".claude-silk"} {
		if err := side.fs.write(ctx, prof, "settings.json", []byte("{}"), nil, false); err == nil {
			t.Errorf("%s: gravou no Claude padrão", prof)
		}
	}
	if got := sh(`cat "$HOME/.claude/settings.json"; ls "$HOME/.claude" | wc -l`); got != "{\"meu\":1}\n1" {
		t.Fatalf("~/.claude: %q", got)
	}
	cstMust(t, side.fs.install(ctx))
	cstMust(t, side.fs.install(ctx))
	if st, err := side.fs.command(ctx); st != "ours" || err != nil {
		t.Fatal(st, err)
	}
	if got := sh(`cat "$HOME/.local/bin/claude-studio"`); got != strings.TrimSpace(cstCommandSh) {
		t.Fatalf("comando: %q", got)
	}
	sh(`echo outro > "$HOME/.local/bin/claude-studio"`)
	if err := side.fs.install(ctx); err != errCstForeign {
		t.Fatal(err)
	}
}

// O Compute Cheap recusa "tool_reference" (busca de ferramentas do Claude Code).
func TestClaudeStudioToolSearch(t *testing.T) {
	cheap := cstProvider{BaseURL: "https://inference.compute.cheap/anthropic", cstModels: cstModels{Main: "m"}}
	silk := cstProvider{BaseURL: "https://api.silkcompute.com", cstModels: cstModels{Main: "m"}}
	apply := func(old []byte, p cstProvider) ([]byte, cstCfg) {
		t.Helper()
		b, err := cstApply(old, p, "h")
		if err != nil {
			t.Fatal(err)
		}
		c, err := cstReadCfg(b)
		if err != nil {
			t.Fatal(err)
		}
		return b, c
	}
	first, c := apply([]byte("{}"), silk)
	if strings.Contains(string(first), "ENABLE_TOOL_SEARCH") || cstStale(c, silk, "h") {
		t.Fatalf("provedor comum não mexe na busca: %s", first)
	}
	in, c := apply(first, cheap)
	if c.Search != "false" || cstStale(c, cheap, "h") {
		t.Fatalf("Compute Cheap: %+v", c)
	}
	c.Search = ""
	if !cstStale(c, cheap, "h") {
		t.Fatal("perfil gravado antes da correção tem de pedir para aplicar de novo")
	}
	if back, err := cstRestore(in, first); err != nil || strings.Contains(string(back), `"ENABLE_TOOL_SEARCH": "false"`) {
		t.Fatalf("voltar: %v %s", err, back)
	}
	// ao sair: vazio, e não apagado, para a sessão aberta também voltar ao padrão
	if out, c := apply(in, silk); c.Search != "" || !strings.Contains(string(out), `"ENABLE_TOOL_SEARCH": ""`) {
		t.Fatalf("saindo do Compute Cheap: %s", out)
	}
	// escolha da pessoa em outro provedor fica
	for _, v := range []string{"false", "auto"} {
		if _, c := apply([]byte(`{"env":{"ANTHROPIC_BASE_URL":"https://api.silkcompute.com","ENABLE_TOOL_SEARCH":"`+v+`"}}`), silk); c.Search != v {
			t.Fatalf("%s virou %q", v, c.Search)
		}
	}
}

// O Compute Cheap recusa a conversa que tem imagem, a não ser com este cabeçalho.
func TestClaudeStudioHeaders(t *testing.T) {
	const ours = "x-compute-cheap-require-media: false"
	cheap := cstProvider{BaseURL: "https://inference.compute.cheap/anthropic", cstModels: cstModels{Main: "m"}}
	silk := cstProvider{BaseURL: "https://api.silkcompute.com", cstModels: cstModels{Main: "m"}}
	apply := func(old []byte, p cstProvider) ([]byte, cstCfg) {
		t.Helper()
		b, err := cstApply(old, p, "h")
		if err != nil {
			t.Fatal(err)
		}
		c, err := cstReadCfg(b)
		if err != nil || cstStale(c, p, "h") {
			t.Fatalf("%v %+v", err, c)
		}
		return b, c
	}
	if b, _ := apply([]byte("{}"), silk); strings.Contains(string(b), "CUSTOM_HEADERS") {
		t.Fatalf("provedor comum: %s", b)
	}
	in, c := apply([]byte(`{"env":{"ANTHROPIC_CUSTOM_HEADERS":"X-Eu: 1"}}`), cheap)
	if c.Headers != "X-Eu: 1\n"+ours {
		t.Fatalf("entrando: %q", c.Headers)
	}
	if _, c := apply(in, cheap); strings.Count(c.Headers, "compute-cheap") != 1 {
		t.Fatalf("repetiu: %q", c.Headers)
	}
	c.Headers = "X-Eu: 1"
	if !cstStale(c, cheap, "h") {
		t.Fatal("perfil sem o cabeçalho tem de pedir para aplicar de novo")
	}
	if _, c := apply(in, silk); c.Headers != "X-Eu: 1" {
		t.Fatalf("saindo: %q", c.Headers)
	}
}
