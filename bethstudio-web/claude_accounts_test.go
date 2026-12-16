package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Valores obviamente falsos: nenhum teste faz login nem gasta cota.
var caFakeToken = "sk-ant-" + "oat01-" + strings.Repeat("FAKE", 22) + "_test-only-AA"

type caFakeVault struct {
	mu sync.Mutex
	m  map[string]string
}

func (v *caFakeVault) Get(id string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if t, ok := v.m[id]; ok {
		return t, nil
	}
	return "", errors.New("não está")
}
func (v *caFakeVault) Set(id, t string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.m[id] = t
	return nil
}
func (v *caFakeVault) Delete(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, id)
	return nil
}
func (v *caFakeVault) Name() string { return "falso" }

func init() {
	// Nenhum teste deste pacote chega ao cofre, ao claude ou ao claude-accounts.json reais.
	dir, _ := os.MkdirTemp("", "bsca-test-")
	caStore.path = func() string { return filepath.Join(dir, caFile) }
	caTokens = &caFakeVault{m: map[string]string{}}
	caClaudePath = func() string { return "claude-falso" }
	caRunProbe = func(context.Context, string, string) ([]byte, error) {
		return nil, errors.New("sem chamada real nos testes")
	}
	caStartPTY = func(string, []string, []string, string) (caProc, error) {
		return nil, errors.New("sem pseudoterminal real nos testes")
	}
}

// caTestSetup: lista e cofre vazios, só para este teste.
func caTestSetup(t *testing.T) *caFakeVault {
	t.Helper()
	dir := t.TempDir()
	oldPath, oldVault, oldNow := caStore.path, caTokens, caNow
	v := &caFakeVault{m: map[string]string{}}
	caStore.path = func() string { return filepath.Join(dir, caFile) }
	caTokens = v
	caUsageCache.mu.Lock()
	caUsageCache.m = map[string]*caUsageState{}
	caUsageCache.mu.Unlock()
	t.Cleanup(func() {
		caLoginCancel()
		caLogin.mu.Lock()
		caLogin.cur = nil
		caLogin.mu.Unlock()
		caStore.path, caTokens, caNow = oldPath, oldVault, oldNow
	})
	return v
}

func TestParseRateLimitEvent(t *testing.T) {
	out := []byte(`{"type":"system","subtype":"init"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","resetsAt":1797800400,"rateLimitType":"seven_day","unifiedWindows":{"five_hour":{"utilization":0.42,"resetsAt":1797700000,"status":"allowed"},"seven_day":{"utilization":0.871,"resetsAt":1797800400,"status":"allowed_warning"}}}}
{"type":"result","is_error":false}
`)
	u, ok := parseRateLimitEvent(out, 1797600000)
	if !ok {
		t.Fatal("evento não lido")
	}
	if u.Status != "allowed_warning" || len(u.Windows) != 2 {
		t.Fatalf("status/janelas: %+v", u)
	}
	if w := u.Windows[0]; w.Key != "5h" || int(w.UsedPct+0.5) != 42 || w.ResetsAt != 1797700000 || w.Idle {
		t.Fatalf("5 h: %+v", w)
	}
	if w := u.Windows[1]; w.Key != "semana" || int(w.UsedPct*10+0.5) != 871 || w.ResetsAt != 1797800400 {
		t.Fatalf("semana: %+v", w)
	}
}

func TestParseRateLimitEventOnlyWeekAndExhausted(t *testing.T) {
	// formato real: sem five_hour quando a janela de 5 h ainda não começou
	out := []byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","unifiedWindows":{"seven_day":{"utilization":1,"resetsAt":1797800400,"status":"rejected"}}}}`)
	u, ok := parseRateLimitEvent(out, 1797600000)
	if !ok || u.Status != "exhausted" {
		t.Fatalf("esgotada: %+v %v", u, ok)
	}
	if !u.Windows[0].Idle || u.Windows[1].UsedPct != 100 {
		t.Fatalf("janelas: %+v", u.Windows)
	}
	// janela que já renovou desde a leitura
	u, _ = parseRateLimitEvent(out, 1797800401)
	if !u.Windows[1].Expired || u.Windows[1].UsedPct != 0 {
		t.Fatalf("renovada: %+v", u.Windows[1])
	}
}

func TestParseRateLimitEventMissing(t *testing.T) {
	for _, s := range []string{"", `{"type":"result"}`, `{"type":"rate_limit_event"}`, "lixo\n{"} {
		if _, ok := parseRateLimitEvent([]byte(s), 1); ok {
			t.Fatalf("leu evento em %q", s)
		}
	}
}

const caFakeLink = "https://claude.ai/oauth/authorize?code=true&client_id=00000000-fake&response_type=code&redirect_uri=https%3A%2F%2Fexample.invalid%2Fcallback&scope=user%3Ainference&code_challenge=FAKE&code_challenge_method=S256&state=FAKESTATE"

func TestFindLinkInText(t *testing.T) {
	screen := "\x1b[?25l\x1b[2J\x1b[H\x1b[1mWelcome\x1b[0m\r\n Browser didn't open? Use the url below to sign in:\r\n\r\n\x1b[38;5;246m" + caFakeLink + "\x1b[39m\r\n\r\n Paste code here if prompted > \x1b[7m \x1b[27m"
	if got := caFindLink(screen); got != caFakeLink {
		t.Fatalf("link: %q", got)
	}
	if caFindLink("https://example.invalid/nada?x=1") != "" {
		t.Fatal("aceitou link que não é de autorização")
	}
	if caFindLink("http://claude.ai/oauth/authorize?x=1") != "" {
		t.Fatal("aceitou http")
	}
}

func TestFindLinkOSC8(t *testing.T) {
	// texto visível quebrado no meio; o OSC 8 traz o link inteiro
	half := len(caFakeLink) / 2
	screen := "Sign in:\r\n\x1b]8;id=1;" + caFakeLink + "\x1b\\" + caFakeLink[:half] + "\r\n" + caFakeLink[half:] + "\x1b]8;;\x1b\\\r\n"
	if got := caFindLink(screen); got != caFakeLink {
		t.Fatalf("OSC 8 (ST): %q", got)
	}
	screen = "\x1b]8;;" + caFakeLink + "\x07clique aqui\x1b]8;;\x07"
	if got := caFindLink(screen); got != caFakeLink {
		t.Fatalf("OSC 8 (BEL): %q", got)
	}
}

func TestFindToken(t *testing.T) {
	screen := "\x1b[32m✓ Long-lived authentication token created successfully!\x1b[0m\r\n\r\nYour OAuth token (valid for 1 year):\r\n\r\n\x1b[1m" + caFakeToken + "\x1b[22m\r\n\r\nStore this token securely."
	if got := caFindToken(screen, false); got != caFakeToken {
		t.Fatalf("token: %q", got)
	}
	if caFindToken("sk-ant-oat01-curto\r\n\r\nx\r\n", true) != "" {
		t.Fatal("aceitou token curto")
	}
}

func TestFindTokenWrapped(t *testing.T) {
	// a tela do Claude tem ~80 colunas: o token vem em duas linhas
	a, b := caFakeToken[:78], caFakeToken[78:]
	screen := "Your OAuth token (valid for 1 year):\r\n\x1b[78X\r\n " + a + "\r\n " + b + "\x1b[16X\r\n\x1b[78X\r\n Store this token securely. You won't be able to see it again.\r\n"
	if got := caFindToken(screen, false); got != caFakeToken {
		t.Fatalf("token quebrado: %q", got)
	}
	// só a primeira linha chegou: espera
	if got := caFindToken("token:\r\n "+a, false); got != "" {
		t.Fatalf("aceitou token pela metade: %q", got)
	}
	if got := caFindToken("token:\r\n "+a+"\r\n "+b[:5], false); got != "" {
		t.Fatalf("aceitou token pela metade (2): %q", got)
	}
	// o processo acabou logo depois do token
	if got := caFindToken("token:\r\n "+a+"\r\n "+b, true); got != caFakeToken {
		t.Fatalf("fim da saída: %q", got)
	}
}

// caFakePTY: imita o `claude setup-token`: mostra o link e, depois do código e do
// Enter, o token.
type caFakePTY struct {
	mu     sync.Mutex
	r      *io.PipeReader
	w      *io.PipeWriter
	typed  bytes.Buffer
	killed atomic.Bool
	token  string
	sent   bool
}

func newCAFakePTY(token string) *caFakePTY {
	r, w := io.Pipe()
	p := &caFakePTY{r: r, w: w, token: token}
	go func() {
		_, _ = w.Write([]byte("\x1b[2J Browser didn't open? Use the url below to sign in:\r\n" + caFakeLink + "\r\n Paste code here if prompted > "))
	}()
	return p
}

func (p *caFakePTY) Read(b []byte) (int, error) { return p.r.Read(b) }
func (p *caFakePTY) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.typed.Write(b)
	done := strings.HasSuffix(p.typed.String(), "\r") && !p.sent
	if done {
		p.sent = true
	}
	p.mu.Unlock()
	if done {
		go func() {
			_, _ = p.w.Write([]byte("\r\n\x1b[32m✓\x1b[0m Long-lived authentication token created successfully!\r\nYour OAuth token (valid for 1 year):\r\n" + p.token + "\r\nStore this token securely.\r\n"))
		}()
	}
	return len(b), nil
}
func (p *caFakePTY) Kill() {
	if p.killed.CompareAndSwap(false, true) {
		_ = p.w.Close()
	}
}
func (p *caFakePTY) Wait() (int, error)      { return 0, nil }
func (p *caFakePTY) Exited() <-chan struct{} { return nil }

// caConPTYLike: imita o ConPTY do Windows: escreve a tela, o processo sai
// (Exited fecha) mas a leitura só termina quando Kill fecha o pseudoconsole.
type caConPTYLike struct {
	r      *io.PipeReader
	w      *io.PipeWriter
	exited chan struct{}
	code   int
	killed atomic.Bool
	once   sync.Once
}

func (p *caConPTYLike) exit() { p.once.Do(func() { close(p.exited) }) }

func newCAConPTYLike(screen string, code int, exit bool) *caConPTYLike {
	r, w := io.Pipe()
	p := &caConPTYLike{r: r, w: w, exited: make(chan struct{}), code: code}
	go func() {
		_, _ = w.Write([]byte(screen))
		if exit {
			p.exit()
		}
	}()
	return p
}

func (p *caConPTYLike) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *caConPTYLike) Write(b []byte) (int, error) { return len(b), nil }
func (p *caConPTYLike) Kill() {
	if p.killed.CompareAndSwap(false, true) {
		_ = p.w.Close()
		p.exit()
	}
}
func (p *caConPTYLike) Wait() (int, error)      { <-p.exited; return p.code, nil }
func (p *caConPTYLike) Exited() <-chan struct{} { return p.exited }

func caUsePTY(t *testing.T, mk func() caProc) {
	t.Helper()
	old := caStartPTY
	caStartPTY = func(string, []string, []string, string) (caProc, error) { return mk(), nil }
	t.Cleanup(func() { caStartPTY = old })
}

// O Claude sai sem mostrar o link (a 2ª vez do bug de 16/12): a página mostra
// o erro com as últimas linhas, sem token, e dá para tentar de novo.
func TestClaudeLoginProcessExitsEarly(t *testing.T) {
	caTestSetup(t)
	oldDrain := caExitDrain
	caExitDrain = 50 * time.Millisecond
	t.Cleanup(func() { caExitDrain = oldDrain })
	var fake *caConPTYLike
	caUsePTY(t, func() caProc {
		fake = newCAConPTYLike("\x1b[2J Welcome to Claude Code\r\n Opening browser to sign in…\r\n\x1b[31mError: port 54545 in use\x1b[0m\r\n", 3, true)
		return fake
	})
	if _, err := caLoginStart("x"); err != nil {
		t.Fatal(err)
	}
	v := caWaitState(t, "error")
	if !strings.Contains(v.Error, "antes de mostrar o link") || !strings.Contains(v.Error, "código de saída 3") {
		t.Fatalf("erro: %q", v.Error)
	}
	if len(v.Tail) == 0 || v.Tail[len(v.Tail)-1] != "Error: port 54545 in use" {
		t.Fatalf("últimas linhas: %q", v.Tail)
	}
	if !fake.killed.Load() {
		t.Fatal("o pseudoconsole não foi fechado")
	}
	if _, err := caLoginStart("x"); err != nil {
		t.Fatalf("tentar de novo: %v", err)
	}
}

// O link não aparece no prazo: erro claro, processo encerrado.
func TestClaudeLoginLinkTimeout(t *testing.T) {
	caTestSetup(t)
	old := caLinkTimeout
	caLinkTimeout = 100 * time.Millisecond
	t.Cleanup(func() { caLinkTimeout = old })
	var fake *caConPTYLike
	caUsePTY(t, func() caProc {
		fake = newCAConPTYLike("Welcome to Claude Code\r\n", 0, false)
		return fake
	})
	if _, err := caLoginStart("x"); err != nil {
		t.Fatal(err)
	}
	v := caWaitState(t, "error")
	if !strings.Contains(v.Error, "não mostrou o link") || len(v.Tail) != 1 {
		t.Fatalf("erro: %+v", v)
	}
	if !fake.killed.Load() {
		t.Fatal("processo não encerrado")
	}
}

// Navegador já logado: o Claude recebe a autorização sozinho e imprime o token
// sem mostrar o link (o que o claude real fez na reprodução). O token vale.
func TestClaudeLoginTokenWithoutLink(t *testing.T) {
	vault := caTestSetup(t)
	oldDrain := caExitDrain
	caExitDrain = 50 * time.Millisecond
	t.Cleanup(func() { caExitDrain = oldDrain })
	caUsePTY(t, func() caProc {
		return newCAConPTYLike(" Opening browser to sign in…✢\b*\b·Finishing sign-in… ✢\b\r\n✔ Long-lived authentication token created\r\nYour OAuth token (valid for 1 year):\r\n"+
			caFakeToken+"\r\nStore this token securely. You won't be able to see it again.\r\n", 0, true)
	})
	if _, err := caLoginStart("auto"); err != nil {
		t.Fatal(err)
	}
	v := caWaitState(t, "done")
	if got, _ := vault.Get(v.ID); got != caFakeToken {
		t.Fatal("token não foi para o cofre")
	}
	// token no fim da saída, sem nada depois, e o processo sai
	caTestSetup(t)
	caUsePTY(t, func() caProc { return newCAConPTYLike("Your OAuth token (valid for 1 year):\r\n"+caFakeToken, 0, true) })
	if _, err := caLoginStart("fim"); err != nil {
		t.Fatal(err)
	}
	caWaitState(t, "done")
}

func TestClaudeTailHidesToken(t *testing.T) {
	half := len(caFakeToken) / 2
	out := "a\r\n\x1b[1mtoken:\x1b[0m " + caFakeToken[:half] + "\r\n" + caFakeToken[half:] + "\r\n✢\b*\bfim\r\n"
	tail := caTail([]byte(out))
	j := strings.Join(tail, "|")
	if strings.Contains(j, "FAKE") || strings.Contains(j, "sk-ant") {
		t.Fatalf("token nas linhas: %q", tail)
	}
	if tail[len(tail)-1] != "fim" {
		t.Fatalf("spinner: %q", tail)
	}
}

// Segundo login depois de "done" e de "canceled".
func TestClaudeSecondLoginAfterDoneAndCanceled(t *testing.T) {
	caTestSetup(t)
	caUsePTY(t, func() caProc { return newCAFakePTY(caFakeToken) })
	if _, err := caLoginStart("um"); err != nil {
		t.Fatal(err)
	}
	caWaitState(t, "link")
	if err := caLoginCode("FAKECODE123#FAKESTATE"); err != nil {
		t.Fatal(err)
	}
	caWaitState(t, "done")
	if _, err := caLoginStart("dois"); err != nil {
		t.Fatalf("segundo login depois de done: %v", err)
	}
	v := caWaitState(t, "link")
	if v.Nick != "dois" || v.URL != caFakeLink || v.Error != "" || v.ID != "" {
		t.Fatalf("estado não zerado: %+v", v)
	}
	caLoginCancel()
	caWaitState(t, "canceled")
	if _, err := caLoginStart("tres"); err != nil {
		t.Fatalf("depois de cancelar: %v", err)
	}
	if v := caWaitState(t, "link"); v.Nick != "tres" {
		t.Fatalf("%+v", v)
	}
}

func caWaitState(t *testing.T, want string) *caLoginView {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v := caLoginCurrent(); v != nil && v.State == want {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("estado %q não chegou (agora %+v)", want, caLoginCurrent())
	return nil
}

func TestClaudeLoginFlowWithFakes(t *testing.T) {
	vault := caTestSetup(t)
	var fake *caFakePTY
	var gotEnv []string
	var gotArgs []string
	old := caStartPTY
	caStartPTY = func(exe string, args, env []string, dir string) (caProc, error) {
		gotArgs, gotEnv = args, env
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			t.Errorf("pasta temporária: %v", err)
		}
		fake = newCAFakePTY(caFakeToken)
		return fake, nil
	}
	t.Cleanup(func() { caStartPTY = old })
	t.Setenv("ANTHROPIC_API_KEY", "fake-key-do-studio")

	if _, err := caLoginStart("trabalho"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, " ") != "setup-token" {
		t.Fatalf("args: %v", gotArgs)
	}
	for _, kv := range gotEnv {
		if strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			t.Fatal("a chave do Studio vazou para o login")
		}
	}
	// um login por vez
	if _, err := caLoginStart("outra"); err == nil {
		t.Fatal("aceitou dois logins")
	}
	v := caWaitState(t, "link")
	if v.URL != caFakeLink {
		t.Fatalf("link: %q", v.URL)
	}
	if err := caLoginCode("ab"); err == nil {
		t.Fatal("aceitou código curto")
	}
	if err := caLoginCode("FAKECODE123#FAKESTATE"); err != nil {
		t.Fatal(err)
	}
	v = caWaitState(t, "done")
	if !caIDRe.MatchString(v.ID) {
		t.Fatalf("id: %q", v.ID)
	}
	if got, _ := vault.Get(v.ID); got != caFakeToken {
		t.Fatal("token não foi para o cofre")
	}
	if !strings.HasPrefix(fake.typed.String(), "FAKECODE123#FAKESTATE") {
		t.Fatalf("digitado: %q", fake.typed.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for !fake.killed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !fake.killed.Load() {
		t.Fatal("o processo do login não foi encerrado")
	}
	b, _ := os.ReadFile(caStore.path())
	if bytes.Contains(b, []byte("sk-ant")) || !bytes.Contains(b, []byte("trabalho")) {
		t.Fatalf("claude-accounts.json: %s", b)
	}
	// a lista da página não traz token
	r := caList(false)
	if len(r.Accounts) != 1 || r.Accounts[0].Nick != "trabalho" {
		t.Fatalf("lista: %+v", r)
	}
	if bytes.Contains(mustJSON(t, r), []byte("sk-ant")) {
		t.Fatal("token na resposta")
	}
	// apelido repetido, renomear e remover
	if _, err := caLoginStart("Trabalho"); err == nil {
		t.Fatal("aceitou apelido repetido")
	}
	if err := caRename(v.ID, "pessoal"); err != nil {
		t.Fatal(err)
	}
	if err := caRemove(v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := vault.Get(v.ID); err == nil {
		t.Fatal("remover não apagou o token do cofre")
	}
	if len(caList(false).Accounts) != 0 {
		t.Fatal("conta continua na lista")
	}
}

func TestClaudeLoginCancel(t *testing.T) {
	caTestSetup(t)
	var fake *caFakePTY
	old := caStartPTY
	caStartPTY = func(string, []string, []string, string) (caProc, error) {
		fake = newCAFakePTY(caFakeToken)
		return fake, nil
	}
	t.Cleanup(func() { caStartPTY = old })
	if _, err := caLoginStart("x"); err != nil {
		t.Fatal(err)
	}
	caWaitState(t, "link")
	caLoginCancel()
	caWaitState(t, "canceled")
	deadline := time.Now().Add(3 * time.Second)
	for !fake.killed.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !fake.killed.Load() {
		t.Fatal("cancelar não encerrou o processo")
	}
	// e dá para começar outro
	if _, err := caLoginStart("y"); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeUsageCache(t *testing.T) {
	vault := caTestSetup(t)
	id, err := caAddAccount("conta", caFakeToken)
	if err != nil {
		t.Fatal(err)
	}
	_ = vault
	var calls atomic.Int32
	var gotTok atomic.Value
	old := caRunProbe
	caRunProbe = func(_ context.Context, _ string, tok string) ([]byte, error) {
		calls.Add(1)
		gotTok.Store(tok)
		return []byte(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","unifiedWindows":{"five_hour":{"utilization":0.1,"resetsAt":4000000000},"seven_day":{"utilization":0.5,"resetsAt":4000000000}}}}`), nil
	}
	t.Cleanup(func() { caRunProbe = old })
	now := time.Unix(1797600000, 0)
	caNow = func() time.Time { return now }
	wait := func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, _, p := caUsageOf(id); !p {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("leitura não terminou")
	}
	caKickUsage([]string{id}, false)
	wait()
	caKickUsage([]string{id}, false)
	wait()
	if calls.Load() != 1 {
		t.Fatalf("cache de 10 min: %d chamadas", calls.Load())
	}
	if gotTok.Load() != caFakeToken {
		t.Fatal("o token da conta não chegou à chamada")
	}
	now = now.Add(10 * time.Second)
	caKickUsage([]string{id}, true) // Atualizar logo depois: segura
	wait()
	if calls.Load() != 1 {
		t.Fatal("Atualizar antes de 30 s chamou de novo")
	}
	now = now.Add(31 * time.Second)
	caKickUsage([]string{id}, true)
	wait()
	if calls.Load() != 2 {
		t.Fatal("Atualizar depois de 30 s não chamou")
	}
	now = now.Add(11 * time.Minute)
	caKickUsage([]string{id}, false)
	wait()
	if calls.Load() != 3 {
		t.Fatal("cache vencido não releu")
	}
	u, why, _ := caUsageOf(id)
	if u == nil || why != "" || u.Windows[1].UsedPct != 50 {
		t.Fatalf("uso: %+v %q", u, why)
	}
	// na lateral
	sb := caSidebarAccounts(false)
	if len(sb) != 1 || !sb[0].Stored || sb[0].Label != "conta" || len(sb[0].Windows) != 2 || sb[0].NoData != "" {
		t.Fatalf("lateral: %+v", sb)
	}
}

func TestClaudeUsageUnavailable(t *testing.T) {
	caTestSetup(t)
	id, _ := caAddAccount("sem-evento", caFakeToken)
	old := caRunProbe
	caRunProbe = func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"type":"result","is_error":false}`), nil
	}
	t.Cleanup(func() { caRunProbe = old })
	caKickUsage([]string{id}, false)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, why, p := caUsageOf(id); !p && why != "" {
			if !strings.Contains(why, "uso indisponível") {
				t.Fatalf("motivo: %q", why)
			}
			sb := caSidebarAccounts(false)
			if len(sb) != 1 || sb[0].Windows != nil || !strings.Contains(sb[0].NoData, "indisponível") {
				t.Fatalf("lateral: %+v", sb)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("sem motivo")
}

func TestClaudeChildEnvDropsStudioKeys(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fake")
	t.Setenv("CLAUDE_CONFIG_DIR", "/fake/real")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "fake-outro")
	env := caChildEnv("/tmp/h", "CLAUDE_CODE_OAUTH_TOKEN=fake-da-conta")
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, bad := range []string{"ANTHROPIC_API_KEY=", "CLAUDE_CONFIG_DIR=/fake/real", "CLAUDE_CODE_OAUTH_TOKEN=fake-outro"} {
		if strings.Contains(joined, "\n"+bad) {
			t.Fatalf("vazou %s", bad)
		}
	}
	for _, want := range []string{"HOME=/tmp/h", "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_OAUTH_TOKEN=fake-da-conta"} {
		if !strings.Contains(joined, "\n"+want+"\n") {
			t.Fatalf("faltou %s", want)
		}
	}
}

func TestClaudeTerminalCmd(t *testing.T) {
	id := "0123456789abcdef"
	if c, _ := caTerminalCmd(`C:\B S\bethstudio-tool.exe`, "powershell", id); c != `& 'C:\B S\bethstudio-tool.exe' --claude-conta `+id {
		t.Fatalf("powershell: %s", c)
	}
	if c, _ := caTerminalCmd(`C:\B\bethstudio-tool.exe`, "cmd", id); c != `"C:\B\bethstudio-tool.exe" --claude-conta `+id {
		t.Fatalf("cmd: %s", c)
	}
	if _, err := caTerminalCmd(`x`, "wsl:Ubuntu", id); err == nil {
		t.Fatal("aceitou WSL")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Manual: BETHSTUDIO_MANUAL_CLAUDE_LINK=1 abre o `claude setup-token` de verdade
// no pseudoterminal, espera o link e encerra (nenhum login é feito).
func TestClaudeSetupTokenRealLinkManual(t *testing.T) {
	if os.Getenv("BETHSTUDIO_MANUAL_CLAUDE_LINK") != "1" {
		t.Skip("manual")
	}
	exe := claudeExe()
	if exe == "" {
		t.Skip("sem claude")
	}
	home, remove, err := caTempHome()
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	p, err := startCAPTY(exe, []string{"setup-token"}, caChildEnv(home), home)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out []byte
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 16<<10)
		for {
			n, err := p.Read(buf)
			mu.Lock()
			out = append(out, buf[:n]...)
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	link := ""
	for i := 0; i < 600 && link == ""; i++ {
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		link = caFindLink(string(out))
		mu.Unlock()
	}
	p.Kill()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("leitura não terminou depois de encerrar")
	}
	_, _ = p.Wait()
	mu.Lock()
	t.Logf("tela (sem escapes, %d bytes): %q", len(out), caStripANSI(string(out)))
	if i := bytes.Index(out, []byte("oauth/authorize")); i >= 0 && os.Getenv("BETHSTUDIO_MANUAL_RAW") == "1" {
		j := i + 900
		if j > len(out) {
			j = len(out)
		}
		t.Logf("bruto: %q", out[max(0, i-200):j])
	}
	mu.Unlock()
	if link == "" {
		t.Fatal("sem link")
	}
	u, _ := url.Parse(link)
	t.Logf("link: host=%s path=%s (%d caracteres)", u.Host, u.Path, len(link))
}
