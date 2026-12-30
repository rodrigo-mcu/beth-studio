package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Os testes com o Claude Code de verdade e o Router, sem janela (ConPTY), com servidores falsos,
// chaves falsas e pastas temporárias.
//
//	BETHSTUDIO_TEST_CLAUDE=C:\caminho\claude.exe go test -run TestClaudeRouterLive -v .

type rtrLiveCall struct {
	srv, model, key, q  string // q: a última pergunta que está no pedido
	hist                int
	defer_, ref, thinks bool
	status              int
}

type rtrLive struct {
	t     *testing.T
	mu    sync.Mutex
	calls []rtrLiveCall
	out   strings.Builder
	pty   caProc
	fail  map[string]http.HandlerFunc // por servidor: responde isto no lugar da resposta normal
	slow  chan bool                   // segura a resposta de PERGUNTA-LENTA
	busy  chan bool
	home  string
	prof  string
	work  string
	tool  string
}

func newRtrLive(t *testing.T) *rtrLive {
	if os.Getenv("BETHSTUDIO_TEST_CLAUDE") == "" {
		t.Skip("defina BETHSTUDIO_TEST_CLAUDE")
	}
	home, _ := cstLab(t)
	t.Setenv("SILK_FALSA", cstFakeA)
	l := &rtrLive{t: t, home: home, prof: filepath.Join(home, ".claude-silk"), work: filepath.Join(home, "proj"), slow: make(chan bool), busy: make(chan bool, 1)}
	l.tool = filepath.Join(t.TempDir(), "com espaço", "bethstudio-tool.exe")
	l.build("v1")
	return l
}

func (l *rtrLive) build(v string) {
	l.t.Helper()
	_ = os.Rename(l.tool, l.tool+".running")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.buildTime="+v, "-o", l.tool, ".").CombinedOutput(); err != nil {
		l.t.Fatalf("%v %s", err, out)
	}
}

// server: um provedor falso. Assina o raciocínio com o próprio nome e recusa o de outro, como os
// servidores que conferem a assinatura.
func (l *rtrLive) server(name, key string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/v1/messages") {
			w.WriteHeader(404)
			return
		}
		var b struct {
			Model    string            `json:"model"`
			Messages []json.RawMessage `json:"messages"`
			Stream   bool              `json:"stream"`
		}
		_ = json.Unmarshal(raw, &b)
		c := rtrLiveCall{srv: name, model: b.Model, key: "errada", status: 200}
		if r.Header.Get("X-Api-Key") == key || r.Header.Get("Authorization") == "Bearer "+key {
			c.key = "certa"
		}
		seen, all := map[string]bool{}, ""
		for _, m := range b.Messages {
			all += string(m)
			for _, q := range rtrQRe.FindAllString(string(m), -1) {
				if !seen[q] {
					seen[q], c.q = true, q
				}
			}
		}
		c.hist = len(seen)
		c.defer_, c.ref = strings.Contains(string(raw), `"defer_loading"`), strings.Contains(all, `"type":"tool_reference"`)
		c.thinks = strings.Contains(all, `"signature"`)
		if m := regexp.MustCompile(`"signature":\s*"assinado-([^"]*)"`).FindStringSubmatch(all); m != nil && m[1] != name || strings.Contains(all, `"oaib1.`) {
			c.status = 400
		}
		l.mu.Lock()
		l.calls = append(l.calls, c)
		l.mu.Unlock()
		if strings.Contains(r.URL.Path, "count_tokens") {
			_, _ = io.WriteString(w, `{"input_tokens":10}`)
			return
		}
		l.mu.Lock()
		h := l.fail[name]
		l.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		if c.status == 400 {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, "{\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"messages.1.content.0: Invalid `signature` in `thinking` block\"}}")
			return
		}
		if !b.Stream {
			_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(typ, d string) {
			fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, d)
			w.(http.Flusher).Flush()
		}
		ev("message_start", `,"message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":1}}`)
		if c.q == "PERGUNTA-BUSCA" && !strings.Contains(all, "toolu_busca") && strings.Contains(string(raw), `"ToolSearch"`) {
			ev("content_block_start", `,"index":0,"content_block":{"type":"tool_use","id":"toolu_busca","name":"ToolSearch","input":{}}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"select:WebFetch\",\"max_results\":1}"}`)
			ev("content_block_stop", `,"index":0`)
			ev("message_delta", `,"delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":3}`)
			ev("message_stop", "")
			return
		}
		ev("content_block_start", `,"index":0,"content_block":{"type":"thinking","thinking":"","signature":""}`)
		ev("content_block_delta", `,"index":0,"delta":{"type":"thinking_delta","thinking":"hum"}`)
		ev("content_block_delta", `,"index":0,"delta":{"type":"signature_delta","signature":"assinado-`+name+`"}`)
		ev("content_block_stop", `,"index":0`)
		ev("content_block_start", `,"index":1,"content_block":{"type":"text","text":""}`)
		if c.q == "PERGUNTA-LENTA" {
			ev("content_block_delta", `,"index":1,"delta":{"type":"text_delta","text":"comecei "}`)
			select {
			case l.busy <- true:
			default:
			}
			<-l.slow
		}
		ev("content_block_delta", `,"index":1,"delta":{"type":"text_delta","text":"RESPOSTA-`+strings.TrimPrefix(c.q, "PERGUNTA-")+`-DE-`+name+`"}`)
		ev("content_block_stop", `,"index":1`)
		ev("message_delta", `,"delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":3}`)
		ev("message_stop", "")
	}))
	l.t.Cleanup(s.Close)
	return s
}

func (l *rtrLive) open(env string) {
	t := l.t
	cstWrite(t, filepath.Join(l.work, "x.txt"), "x")
	cstWrite(t, filepath.Join(l.prof, "settings.json"), `{"apiKeyHelper":"echo %SILK_FALSA%","env":{`+env+`,"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC":"1"},"model":"sonnet"}`)
	trust := map[string]any{"hasTrustDialogAccepted": true}
	cj, _ := json.Marshal(map[string]any{"hasCompletedOnboarding": true, "theme": "dark", "projects": map[string]any{l.work: trust, strings.ReplaceAll(l.work, `\`, "/"): trust}})
	cstWrite(t, filepath.Join(l.prof, ".claude.json"), string(cj))
	l.start()
}

// start abre o Claude com o perfil como está.
func (l *rtrLive) start() {
	t := l.t
	t.Helper()
	var e []string
	for _, kv := range os.Environ() {
		u := strings.ToUpper(kv)
		if strings.HasPrefix(u, "ANTHROPIC") || strings.HasPrefix(u, "CLAUDE") || strings.HasPrefix(u, "WEZTERM") || strings.HasPrefix(u, "USERPROFILE=") || strings.HasPrefix(u, "HOME=") {
			continue
		}
		e = append(e, kv)
	}
	pty, err := startCAPTY(os.Getenv("BETHSTUDIO_TEST_CLAUDE"), nil, append(e, "CLAUDE_CONFIG_DIR="+l.prof, "SILK_FALSA="+cstFakeA, "USERPROFILE="+l.home, "HOME="+l.home), l.work)
	cstMust(t, err)
	l.pty = pty
	t.Cleanup(func() { pty.Kill(); _, _ = pty.Wait() })
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := pty.Read(buf)
			l.mu.Lock()
			l.out.Write(buf[:n])
			l.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	time.Sleep(8 * time.Second)
}

func (l *rtrLive) mark() int { l.mu.Lock(); defer l.mu.Unlock(); return l.out.Len() }

// screen: o que a tela escreveu depois de from, sem os códigos e os espaços.
func (l *rtrLive) screen(from int) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := regexp.MustCompile(`\x1b\[[0-9;?<>=]*[a-zA-Z]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`).ReplaceAllString(l.out.String()[from:], "")
	return strings.Join(strings.Fields(s), "")
}

func (l *rtrLive) keys(s string) {
	_, _ = l.pty.Write([]byte(s))
	time.Sleep(900 * time.Millisecond)
	_, _ = l.pty.Write([]byte("\r"))
}

func (l *rtrLive) until(from int, want string, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if strings.Contains(l.screen(from), want) {
			return true
		}
	}
	return false
}

// ask pergunta e confere quem respondeu na tela; devolve os pedidos dessa pergunta.
func (l *rtrLive) ask(q, srv string) []rtrLiveCall {
	l.t.Helper()
	from := l.mark()
	l.keys("PERGUNTA-" + q)
	if !l.until(from, "RESPOSTA-"+q+"-DE-"+srv, 25*time.Second) {
		s := l.screen(from)
		l.dump()
		l.t.Fatalf("%s não foi respondida por %s. Tela: %s", q, srv, s[max(0, len(s)-1500):])
	}
	time.Sleep(1500 * time.Millisecond)
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []rtrLiveCall
	for _, c := range l.calls {
		if c.key != "certa" {
			l.t.Errorf("chave errada: %+v", c)
		}
		if c.q == "PERGUNTA-"+q {
			out = append(out, c)
		}
	}
	l.t.Logf("%s: %+v", q, out)
	return out
}

func (l *rtrLive) dump() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.calls {
		l.t.Logf("%+v", c)
	}
}

func (l *rtrLive) picker() string {
	s := ""
	for i := 0; i < 3 && !strings.Contains(s, "Selectmodel"); i++ {
		_, _ = l.pty.Write([]byte("\x15")) // limpa a linha
		time.Sleep(time.Second)
		from := l.mark()
		_, _ = l.pty.Write([]byte("/model"))
		time.Sleep(2 * time.Second)
		_, _ = l.pty.Write([]byte("\r"))
		l.until(from, "esctocancel", 6*time.Second)
		s = l.screen(from)
		_, _ = l.pty.Write([]byte("\x1b"))
		time.Sleep(3 * time.Second)
	}
	return s
}

func rtrSwap(t *testing.T) {
	cstMust(t, rtrChange(func(c *rtrCfg) error { r := c.Models[0].Routes; r[0], r[1] = r[1], r[0]; return nil }))
}

func TestClaudeRouterLive(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	ctx := context.Background()
	a, b := l.server("A", cstFakeA), l.server("B", cstFakeB)
	cstCatalog = append(cstCatalog, cstCatalogItem{ID: "falso", BaseURL: b.URL, noToolSearch: true})
	defer func() { cstCatalog = cstCatalog[:len(cstCatalog)-1] }()
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	l.ask("UM", "A")

	// liga com a sessão aberta
	idb, err := cstSave(cstProvider{Name: "Beta", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b"}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, rtrTurnOn(ctx))
	time.Sleep(4 * time.Second)
	l.ask("DOIS", "A")
	if b := rtrBoardOf(filepath.Join(dataDir(), rtrDirName), time.Now(), 1); len(b.Models) == 0 {
		t.Error("a sessão aberta não passou pelo Router")
	}
	busca := l.ask("BUSCA", "A")
	last := busca[len(busca)-1]
	t.Logf("tool search atrás do Router: defer_loading=%v tool_reference=%v", last.defer_, last.ref)

	// a lista do /model, e a mudança dela com a sessão aberta
	s := l.picker()
	t.Logf("/model: %s", s[max(0, len(s)-900):])
	if !strings.Contains(s, "ModeloA") || !strings.Contains(s, "Atendidopor") {
		t.Error("o /model não mostra os modelos do Router")
	}
	if strings.Contains(s, "Sonnet") || strings.Contains(s, "Opus") {
		t.Log("AVISO: os modelos de fábrica aparecem no /model")
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes = append(c.Models[0].Routes, rtrRoute{Provider: idb, Model: "modelo-b"})
		c.Models = append(c.Models, rtrModel{ID: "novo-x", Name: "Novissimo", Routes: []rtrRoute{{Provider: idb, Model: "novo-x"}}})
		return nil
	}))
	rtrSyncSides(ctx)
	time.Sleep(4 * time.Second)
	s = l.picker()
	t.Logf("a lista muda com a sessão aberta: %v", strings.Contains(s, "Novissimo"))
	t.Logf("/model: %s", s[max(0, len(s)-900):])

	// troca manual, com o raciocínio assinado pelo outro servidor
	rtrSwap(t)
	for _, c := range l.ask("TRES", "B") {
		if c.model != "modelo-b" || c.defer_ || c.ref {
			t.Errorf("%+v", c)
		}
		if c.status == 200 && c.hist < 4 {
			t.Errorf("perdeu o histórico: %+v", c)
		}
	}
	rtrSwap(t)
	l.ask("QUATRO", "A")

	// desliga com a sessão aberta
	cstMust(t, rtrTurnOff(ctx))
	time.Sleep(4 * time.Second)
	before := rtrLiveRows(t)
	l.ask("CINCO", "A")
	if rtrLiveRows(t) != before {
		t.Error("ainda passa pelo Router depois de desligar")
	}
	l.dump()
}

func (l *rtrLive) set(srv string, h http.HandlerFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail == nil {
		l.fail = map[string]http.HandlerFunc{}
	}
	l.fail[srv] = h
}

// TestClaudeRouterLiveSwitch: a troca automática no meio de uma conversa do Claude Code de verdade.
func TestClaudeRouterLiveSwitch(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	ctx := context.Background()
	a, b := l.server("A", cstFakeA), l.server("B", cstFakeB)
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	idb, err := cstSave(cstProvider{Name: "Beta", BaseURL: b.URL, cstModels: cstModels{Main: "modelo-b"}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, rtrTurnOn(ctx))
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes = append(c.Models[0].Routes, rtrRoute{Provider: idb, Model: "modelo-b"})
		return nil
	}))
	time.Sleep(4 * time.Second)
	l.ask("UM", "A")
	noErr := func(from int) {
		t.Helper()
		if s := l.screen(from); strings.Contains(s, "APIError") || strings.Contains(s, "Retrying") || strings.Contains(s, "semcr") {
			t.Errorf("a pessoa viu um erro: %s", s[max(0, len(s)-800):])
		}
	}
	// o crédito acaba no meio da conversa
	l.set("A", rtrSays(402, rtrSilkBody(time.Now().Add(18*24*time.Hour))))
	from := l.mark()
	for _, c := range l.ask("DOIS", "B") {
		if c.srv == "B" && c.status == 200 && c.hist < 2 {
			t.Errorf("perdeu o histórico: %+v", c)
		}
	}
	l.ask("TRES", "B")
	noErr(from)
	// volta, e o outro cai: erro 529 repetido
	l.set("A", nil)
	c, _ := rtrLoad()
	token, _ := secrets.get(rtrTokenKey, nil)
	cstMust(t, rtrTell(ctx, c.Port, token, rtrOrder{Op: "tirar", Provider: c.Models[0].Routes[0].Provider, Back: true}))
	from = l.mark()
	l.ask("QUATRO", "A")
	l.set("A", rtrSays(529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`))
	l.ask("CINCO", "B")
	noErr(from)
	d := rtrMemRead(dataDir())
	if len(d.Events) != 2 {
		t.Errorf("avisos: %+v", d.Events)
	}
	// perguntar: o Claude mostra o erro na hora e a conversa continua depois da escolha
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Auto.Credit = rtrAsk
		r := c.Models[0].Routes
		r[0], r[1] = r[1], r[0]
		return nil
	}))
	cstMust(t, rtrTell(ctx, c.Port, token, rtrOrder{Op: "tirar", Provider: c.Models[0].Routes[0].Provider}))
	l.set("A", nil)
	l.set("B", rtrSays(402, `{"error":{"message":"Payment required"}}`))
	from = l.mark()
	t0 := time.Now()
	l.keys("PERGUNTA-SEIS")
	if !l.until(from, "Escolha", 20*time.Second) {
		s := l.screen(from)
		t.Fatalf("a pergunta não apareceu: %s", s[max(0, len(s)-1500):])
	}
	n := 0
	l.mu.Lock()
	for _, c := range l.calls {
		if c.q == "PERGUNTA-SEIS" {
			n++
		}
	}
	l.mu.Unlock()
	s := l.screen(from)
	t.Logf("perguntou em %v, %d pedidos. Tela: %s", time.Since(t0), n, s[max(0, len(s)-600):])
	cstMust(t, rtrTell(ctx, c.Port, token, rtrOrder{Op: "escolha", Logical: c.Models[0].ID, To: c.Models[0].Routes[0].Provider}))
	time.Sleep(2 * time.Second)
	l.ask("SETE", "A")
	l.dump()
	cstMust(t, rtrTurnOff(ctx))
}

func rtrLiveRows(t *testing.T) int {
	n := 0
	for _, f := range rtrStatsFiles(filepath.Join(dataDir(), rtrDirName)) {
		b, _ := os.ReadFile(filepath.Join(dataDir(), rtrDirName, f))
		n += strings.Count(string(b), "\n")
	}
	return n
}

// TestClaudeRouterLiveUpdate: o programa de verdade, em outro processo, trocado no meio de uma resposta.
func TestClaudeRouterLiveUpdate(t *testing.T) {
	l := newRtrLive(t)
	oldTool, oldKeep, oldFW, oldPort := ponteToolPath, rtrKeep, rtrFirewallOK, rtrPort
	rtrPort = 18990
	ponteToolPath = func() string { return l.tool }
	rtrKeep = &rtrKeeper{lim: newRestartLimiter(5, 10*time.Minute)}
	rtrFirewallOK = func(int) bool { return false }
	ctx := context.Background()
	a := l.server("A", cstFakeA)
	defer func() { ponteToolPath, rtrKeep, rtrFirewallOK, rtrPort = oldTool, oldKeep, oldFW, oldPort }()
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	cstMust(t, rtrTurnOn(ctx))
	c, _ := rtrLoad()
	token, _ := secrets.get(rtrTokenKey, nil)
	quit := func() {
		_ = rtrChange(func(c *rtrCfg) error { c.On = false; return nil })
		for i := 0; i < 100; i++ {
			if _, err := rtrStatus(ctx, c.Port, token); err != nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Error("o proxy não saiu")
	}
	defer quit()
	one, err := rtrStatus(ctx, c.Port, token)
	cstMust(t, err)
	time.Sleep(4 * time.Second)
	l.ask("UM", "A")
	from := l.mark()
	l.keys("PERGUNTA-LENTA")
	<-l.busy
	l.build("v2")
	cstMust(t, rtrKeep.ensure(ctx))
	two, err := rtrStatus(ctx, c.Port, token)
	cstMust(t, err)
	if one.PID == two.PID || two.PID == 0 {
		t.Fatalf("não trocou: %+v %+v", one, two)
	}
	time.Sleep(3 * time.Second)
	close(l.slow)
	if !l.until(from, "RESPOSTA-LENTA-DE-A", 15*time.Second) {
		t.Error("a resposta em andamento foi cortada")
	}
	time.Sleep(2 * time.Second)
	l.ask("DEPOIS", "A")
	for _, c := range l.calls {
		if c.q == "PERGUNTA-LENTA" && c.hist == 2 && c.status != 200 {
			t.Errorf("%+v", c)
		}
	}
	t.Logf("pid %d -> %d", one.PID, two.PID)
	for i := 0; i < 50; i++ { // a versão antiga terminou
		if err := os.Remove(l.tool + ".running"); err == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Error("a versão antiga continuou aberta")
}

// TestClaudeRouterLiveLoop: o Claude Code de verdade com um modelo que repete a mesma chamada. O
// Router pausa, o Claude mostra o motivo e não insiste, e uma mensagem nova o faz voltar.
func TestClaudeRouterLiveLoop(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	ctx := context.Background()
	var mu sync.Mutex
	looping, n, wait := true, 0, time.Duration(0)
	var last []byte
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "count_tokens") {
			_, _ = io.WriteString(w, `{"input_tokens":10}`)
			return
		}
		mu.Lock()
		loop := looping && strings.Contains(string(raw), `"Bash"`)
		if loop {
			n++
			last = raw
		}
		id, d := n, wait
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		// ids diferentes: com o mesmo, o Claude Code junta os turnos num só
		ev := func(typ, d string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, d) }
		ev("message_start", `,"message":{"id":"msg_`+fmt.Sprint(time.Now().UnixNano())+`","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":1}}`)
		stop := "end_turn"
		if loop {
			time.Sleep(d)
			stop = "tool_use"
			ev("content_block_start", fmt.Sprintf(`,"index":0,"content_block":{"type":"tool_use","id":"toolu_%d","name":"Bash","input":{}}`, id))
			ev("content_block_delta", `,"index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"echo repetido\",\"description\":\"tentativa `+fmt.Sprint(id)+`\"}"}`)
		} else {
			ev("content_block_start", `,"index":0,"content_block":{"type":"text","text":""}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"VOLTEI-AO-TRABALHO"}`)
		}
		ev("content_block_stop", `,"index":0`)
		ev("message_delta", `,"delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":3}`)
		ev("message_stop", "")
	}))
	t.Cleanup(a.Close)
	count := func() int { mu.Lock(); defer mu.Unlock(); return n }
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	cstMust(t, rtrTurnOn(ctx))
	time.Sleep(4 * time.Second)
	tail := func(from int) string { s := l.screen(from); return s[max(0, len(s)-900):] }

	from := l.mark()
	l.keys("faca a tarefa")
	if !l.until(from, "foirepetida15vezes", 90*time.Second) {
		t.Fatalf("não pausou (%d pedidos). Tela: %s", count(), tail(from))
	}
	if count() != rtrLoopStop {
		t.Errorf("pedidos ao provedor: %d, queria %d", count(), rtrLoopStop)
	}
	time.Sleep(20 * time.Second)
	if count() != rtrLoopStop || strings.Contains(l.screen(from), "Retrying") {
		t.Errorf("insistiu: %d. Tela: %s", count(), tail(from))
	}
	paused := 0
	for _, r := range rtrLiveWhy(t) {
		if r == rtrWhyLoop {
			paused++
		}
	}
	t.Logf("pausas medidas: %d. Tela: %s", paused, tail(from))
	// com um 400 o Claude Code ainda tenta 3 variações do pedido, em milésimos, e para; nada sai daqui
	if paused < 1 || paused > 4 {
		t.Errorf("o Claude insistiu: %d pedidos pausados", paused)
	}
	if e := rtrMemRead(dataDir()).Events; len(e) != 2 || e[0].Kind != rtrEventLoop || e[1].Kind != rtrEventPaused {
		t.Errorf("avisos: %+v", e)
	}
	mu.Lock()
	looping = false
	mu.Unlock()
	from = l.mark()
	l.keys("continue de outro jeito")
	if !l.until(from, "VOLTEI-AO-TRABALHO", 30*time.Second) {
		t.Fatalf("não voltou: %s", tail(from))
	}

	// uma mensagem escrita com o agente trabalhando também recomeça a conta
	mu.Lock()
	looping, n, wait = true, 0, 1500*time.Millisecond
	mu.Unlock()
	from = l.mark()
	l.keys("outra tarefa")
	for i := 0; i < 300 && count() < 9; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	l.keys("PERGUNTA-MEIO")
	at := count()
	pauses := func() (k int) {
		for _, e := range rtrMemRead(dataDir()).Events {
			if e.Kind == rtrEventPaused {
				k++
			}
		}
		return k
	}
	for i := 0; i < 600 && pauses() < 2; i++ {
		time.Sleep(200 * time.Millisecond)
	}
	if pauses() != 2 {
		t.Fatalf("não pausou de novo: %s", tail(from))
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("mensagem no pedido ~%d, pausou depois de %d", at, n)
	if n <= rtrLoopStop+5 {
		t.Errorf("a mensagem no meio não recomeçou a conta: %d", n)
		var b struct{ Messages []json.RawMessage }
		_ = json.Unmarshal(last, &b)
		for _, m := range b.Messages {
			if strings.Contains(string(m), "PERGUNTA-MEIO") {
				t.Logf("%.700s", m)
			}
		}
	}
	cstMust(t, rtrTurnOff(ctx))
}

func rtrLiveWhy(t *testing.T) (out []string) {
	for _, f := range rtrStatsFiles(filepath.Join(dataDir(), rtrDirName)) {
		b, _ := os.ReadFile(filepath.Join(dataDir(), rtrDirName, f))
		for _, x := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var r rtrRow
			cstMust(t, json.Unmarshal([]byte(x), &r))
			out = append(out, r.Why)
		}
	}
	return out
}

// TestClaudeRouterLiveFit: o Claude Code de verdade com uma conversa que não cabe mais no provedor. O
// Router responde sem enviar, o Claude compacta sozinho e termina a tarefa. Depois, o número do cadastro
// (autoCompactWindow) faz uma sessão nova compactar antes do limite, e o /autocompact continua valendo. O
// Claude só lê a chave ao abrir: a sessão que já estava aberta não muda.
func TestClaudeRouterLiveFit(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	ctx := context.Background()
	var mu sync.Mutex
	tokens, tool, n := 5, false, 0
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "count_tokens") {
			_, _ = io.WriteString(w, `{"input_tokens":10}`)
			return
		}
		mu.Lock()
		n++
		sum := strings.Contains(string(raw), "Your task is to create a detailed summary")
		if sum { // depois do resumo a conversa é pequena
			tokens = 5
		}
		id, in, use := n, tokens, false
		if tool && strings.Contains(string(raw), `"Read"`) {
			tool, use = false, true
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(typ, d string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, d) }
		ev("message_start", fmt.Sprintf(`,"message":{"id":"msg_%d","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":%d,"output_tokens":1}}`, id, in))
		stop := "end_turn"
		if use {
			stop = "tool_use"
			p, _ := json.Marshal(fmt.Sprintf(`{"file_path":%q}`, filepath.Join(l.work, "grande.txt")))
			ev("content_block_start", fmt.Sprintf(`,"index":0,"content_block":{"type":"tool_use","id":"toolu_%d","name":"Read","input":{}}`, id))
			ev("content_block_delta", `,"index":0,"delta":{"type":"input_json_delta","partial_json":`+string(p)+`}`)
		} else {
			ev("content_block_start", `,"index":0,"content_block":{"type":"text","text":""}`)
			text := fmt.Sprintf("FEITO-%d", id)
			if sum {
				text = "<summary>RESUMO-FALSO da conversa</summary>"
			}
			ev("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"`+text+`"}`)
		}
		ev("content_block_stop", `,"index":0`)
		ev("message_delta", `,"delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":3}`)
		ev("message_stop", "")
	}))
	t.Cleanup(a.Close)
	set := func(in int, use bool) { mu.Lock(); tokens, tool = in, use; mu.Unlock() }
	cstWrite(t, filepath.Join(l.work, "grande.txt"), strings.Repeat("uma linha de texto comum para ler aqui\n", 1200))
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	cstMust(t, rtrTurnOn(ctx))
	// o Claude supõe 1 milhão; o cadastro do provedor diz 120 mil
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Context = 1_000_000; return nil }))
	cstMust(t, cst.change(func(d *cstStoreData) error { d.Providers[0].Context = 120_000; return nil }))
	rtrSyncSides(ctx)
	time.Sleep(4 * time.Second)
	rows := func(from int) (out []string) {
		for _, f := range rtrStatsFiles(rtrStatsDir()) {
			b, _ := os.ReadFile(filepath.Join(rtrStatsDir(), f))
			for _, x := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				var r rtrRow
				cstMust(t, json.Unmarshal([]byte(x), &r))
				if r.Class != "auxiliary" {
					out = append(out, strings.TrimSpace(r.Class+" "+r.Why))
				}
			}
		}
		return out[min(from, len(out)):]
	}
	ask := func(q string) []string {
		t.Helper()
		was := len(rows(0))
		l.keys(q)
		time.Sleep(12 * time.Second)
		got := rows(was)
		t.Logf("%s: %v", q, got)
		return got
	}
	ask("primeira pergunta")
	set(119_000, false)
	ask("segunda pergunta")
	set(119_000, true)
	got := strings.Join(ask("leia o arquivo"), ",")
	if strings.Count(got, rtrWhyFit) != 1 || !strings.Contains(got, "main "+rtrWhyFit+",compaction,main") {
		t.Errorf("trava e compactação: %s", got)
	}

	cstMust(t, cst.change(func(d *cstStoreData) error { d.Providers[0].Context, d.Providers[0].Compact = 0, 150_000; return nil }))
	rtrSyncSides(ctx)
	l.pty.Kill()
	l.start()
	time.Sleep(2 * time.Second)
	set(5, false)
	ask("uma pergunta pequena") // com uma troca só, o Claude não tem o que resumir
	set(200_000, false)
	ask("terceira pergunta")
	if got = strings.Join(ask("quarta pergunta"), ","); !strings.Contains(got, "compaction") {
		t.Errorf("com 150 mil no cadastro e 200 mil de conversa, não compactou: %s", got)
	}
	l.keys("/autocompact 900k")
	time.Sleep(4 * time.Second)
	b, _ := os.ReadFile(filepath.Join(l.prof, "settings.json"))
	if !strings.Contains(string(b), "900000") || !strings.Contains(string(b), `"autoCompactWindow": 150000`) {
		t.Errorf("o /autocompact não gravou a escolha da pessoa: %s", b)
	}
	set(200_000, false)
	ask("quinta pergunta")
	if got = strings.Join(ask("sexta pergunta"), ","); strings.Contains(got, "compaction") {
		t.Errorf("o /autocompact da pessoa não valeu: %s", got)
	}
	cstMust(t, rtrTurnOff(ctx))
}

// TestClaudeRouterLiveOpenAI: o Claude Code de verdade com um provedor da API Responses: uma ferramenta vai
// e volta, com o raciocínio cifrado, um ping no meio e a mesma conversa passando pela Anthropic antes e depois.
func TestClaudeRouterLiveOpenAI(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	oaiFast(t, &rtrPingEvery, time.Second)
	ctx := context.Background()
	a := l.server("A", cstFakeA)
	var bad, last []string // o que o servidor não gostou, e os pedidos com ferramentas
	o := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.String() != "/v1/responses" {
			w.WriteHeader(404)
			return
		}
		var b struct {
			Model  string
			Stream bool
			Input  []json.RawMessage
		}
		_ = json.Unmarshal(raw, &b)
		c := rtrLiveCall{srv: "O", model: b.Model, key: "errada", status: 200, thinks: strings.Contains(string(raw), "CIFRADO-DA-OPENAI")}
		if r.Header.Get("Authorization") == "Bearer "+cstFakeB {
			c.key = "certa"
		}
		used := false // já há um resultado de ferramenta depois da última pergunta
		for _, m := range b.Input {
			if q := rtrQRe.FindAllString(string(m), -1); q != nil {
				c.q, used = q[len(q)-1], false
			}
			used = used || strings.Contains(string(m), `"function_call_output"`)
		}
		tools := strings.Contains(string(raw), `"name":"Read"`)
		l.mu.Lock()
		l.calls = append(l.calls, c)
		id := fmt.Sprint("call_", len(l.calls))
		if len(r.Header) != 6 || strings.Contains(string(raw), "assinado-A") {
			bad = append(bad, fmt.Sprint(r.Header))
		}
		if tools {
			last = append(last, string(raw))
		}
		l.mu.Unlock()
		if !b.Stream {
			_, _ = io.WriteString(w, oaiWhole)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		put := func(s string) { _, _ = io.WriteString(w, s); w.(http.Flusher).Flush() }
		put(oaiBegin + oaiEv("response.output_item.done", `,"output_index":0,"item":`+oaiThink))
		if tools && !used {
			p, _ := json.Marshal(fmt.Sprintf(`{"file_path":%q}`, filepath.Join(l.work, "x.txt")))
			put(oaiEv("response.output_item.added", `,"output_index":1,"item":{"type":"function_call","call_id":"`+id+`","name":"Read","arguments":""}`))
			put(oaiEv("response.function_call_arguments.delta", `,"output_index":1,"delta":`+string(p)))
			put(oaiEv("response.output_item.done", `,"output_index":1,"item":{"type":"function_call","call_id":"`+id+`","name":"Read","status":"completed","arguments":`+string(p)+`}`))
		} else {
			time.Sleep(3500 * time.Millisecond) // pensando
			put(oaiEv("response.output_text.delta", `,"output_index":1,"content_index":0,"delta":"RESPOSTA-`+strings.TrimPrefix(c.q, "PERGUNTA-")+`-DE-O"`))
		}
		put(oaiEv("response.completed", `,"response":{"status":"completed",`+oaiUse+`}`))
	}))
	t.Cleanup(o.Close)
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	cstWrite(t, filepath.Join(l.work, "x.txt"), "CONTEUDO-DO-ARQUIVO")
	ido, err := cstSave(cstProvider{Name: "Oa", BaseURL: o.URL, API: cstAPIResponses, cstModels: cstModels{Main: "gpt-6.1-sol"}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, rtrTurnOn(ctx))
	time.Sleep(4 * time.Second)
	l.ask("UM", "A")
	cstMust(t, rtrChange(func(c *rtrCfg) error {
		c.Models[0].Routes = append([]rtrRoute{{Provider: ido, Model: "gpt-6.1-sol"}}, c.Models[0].Routes...)
		return nil
	}))
	from := l.mark()
	if got := l.ask("DOIS", "O"); len(got) < 2 {
		t.Errorf("a ferramenta não foi e voltou: %+v", got)
	}
	l.mu.Lock()
	if n := len(last); n == 0 || !strings.Contains(last[n-1], "CONTEUDO-DO-ARQUIVO") || !strings.Contains(last[n-1], "CIFRADO-DA-OPENAI") || !strings.Contains(last[n-1], "PERGUNTA-UM") {
		t.Errorf("a volta da ferramenta: %d pedidos", n)
	}
	if len(bad) > 0 {
		t.Errorf("foi à OpenAI o que não devia: %v", bad)
	}
	l.mu.Unlock()
	rtrSwap(t)
	for _, c := range l.ask("TRES", "A") {
		if c.status != 200 {
			t.Errorf("a Anthropic recebeu o raciocínio da OpenAI: %+v", c)
		}
	}
	rtrSwap(t)
	if got := l.ask("QUATRO", "O"); !got[0].thinks {
		t.Errorf("a OpenAI não recebeu de volta o raciocínio dela: %+v", got)
	}
	if s := l.screen(from); strings.Contains(s, "APIError") || strings.Contains(s, "Retrying") {
		t.Errorf("a pessoa viu um erro: %s", s[max(0, len(s)-800):])
	}
	for _, why := range rtrLiveWhy(t) {
		if why != "" && why != rtrWhyCancel {
			t.Errorf("medida com falha: %s", why)
		}
	}
	l.dump()
	cstMust(t, rtrTurnOff(ctx))
}

// TestClaudeRouterLiveSubQ: o Claude Code de verdade abre com a SubQ (claude_router_subq_test.go), lê um
// texto e uma imagem, e nenhum pedido dele, nem os auxiliares, leva algo que ela recusaria.
func TestClaudeRouterLiveSubQ(t *testing.T) {
	l := newRtrLive(t)
	rtrFakeProcess(t)
	ponteToolPath = func() string { return l.tool }
	oaiFast(t, &rtrPingEvery, time.Second)
	ctx := context.Background()
	a, f := l.server("A", cstFakeA), newSubqFake(t)
	pickCatalog(t, "subq", f.URL, "")
	f.think = 2500 * time.Millisecond
	f.call = func(q string) []string {
		var out []string
		for _, n := range map[string][]string{"PERGUNTA-UM": {"x.txt", "y.txt"}, "PERGUNTA-DOIS": {"x.png"}}[q] {
			out = append(out, fmt.Sprintf(`{"file_path":%q}`, filepath.Join(l.work, n)))
		}
		return out
	}
	l.open(`"ANTHROPIC_BASE_URL":"` + a.URL + `","ANTHROPIC_DEFAULT_MODEL":"modelo-a","ANTHROPIC_DEFAULT_SONNET_MODEL":"modelo-a","ANTHROPIC_DEFAULT_OPUS_MODEL":"modelo-a","ANTHROPIC_DEFAULT_HAIKU_MODEL":"modelo-a"`)
	l.pty.Kill() // o Claude lê o contexto ao abrir
	cstWrite(t, filepath.Join(l.work, "x.txt"), "CONTEUDO-X")
	cstWrite(t, filepath.Join(l.work, "y.txt"), "CONTEUDO-Y")
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	cstWrite(t, filepath.Join(l.work, "x.png"), string(png))
	_, err := cstSave(cstProvider{Name: "SubQ", Catalog: "subq", BaseURL: f.URL, cstModels: cstModels{Main: "subq-savant-1.5", Context: 4_000_000}}, cstFakeB)
	cstMust(t, err)
	cstMust(t, rtrTurnOn(ctx))
	if c, _ := rtrLoad(); c.model("subq-savant-1.5") == nil {
		cstMust(t, rtrPickModels([]string{"subq-savant-1.5"}, nil))
	}
	cstMust(t, rtrSetStart("aqui", "subq-savant-1.5", "subq-savant-1.5"))
	rtrSyncSides(ctx)
	if b, _ := os.ReadFile(filepath.Join(l.prof, "settings.json")); !strings.Contains(string(b), `"CLAUDE_CODE_MAX_CONTEXT_TOKENS": "4000000"`) {
		t.Fatalf("o perfil: %s", b)
	}
	l.start()
	work := func() (out string) { // o último pedido com ferramentas; os outros são auxiliares
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, b := range f.bodies {
			if strings.Contains(b, `"name":"Read"`) {
				out = b
			}
		}
		return out
	}
	from := l.mark()
	l.ask("UM", "S")
	if s := work(); !strings.Contains(s, "CONTEUDO-X") || !strings.Contains(s, "CONTEUDO-Y") || !strings.Contains(s, "rt1.k1.RACIOCINIO") {
		t.Errorf("a volta das ferramentas: %.2000s", s)
	}
	l.ask("DOIS", "S")
	if s := work(); !strings.Contains(s, "data:image/png;base64,") {
		t.Errorf("a imagem não foi: %.2000s", s)
	}
	l.ask("TRES", "S")
	f.ok(t)
	keys := map[string]bool{}
	f.mu.Lock()
	for _, b := range f.bodies {
		var x struct {
			Key       string `json:"prompt_cache_key"`
			Reasoning struct{ Effort string }
			Max       int `json:"max_output_tokens"`
			Tools     []json.RawMessage
		}
		_ = json.Unmarshal([]byte(b), &x)
		keys[x.Key] = true
		t.Logf("%d bytes, esforço %q, saída %d, %d ferramentas", len(b), x.Reasoning.Effort, x.Max, len(x.Tools))
	}
	f.mu.Unlock()
	if len(keys) != 1 || keys[""] {
		t.Errorf("a chave do cache mudou na conversa: %v", keys)
	}
	if s := l.screen(from); strings.Contains(s, "APIError") || strings.Contains(s, "Retrying") {
		t.Errorf("a pessoa viu um erro: %s", s[max(0, len(s)-800):])
	}
	at := l.mark()
	l.keys("/context")
	if !l.until(at, "/4m", 15*time.Second) {
		s := l.screen(at)
		t.Errorf("o Claude não supõe 4 milhões: %s", s[max(0, len(s)-1500):])
	}
	for _, why := range rtrLiveWhy(t) {
		if why != "" && why != rtrWhyCancel {
			t.Errorf("medida com falha: %s", why)
		}
	}
	cstMust(t, rtrTurnOff(ctx))
}
