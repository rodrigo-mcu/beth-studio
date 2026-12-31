package main

// claude_accounts.go — várias contas Claude logadas no Studio (Configurações ›
// Contas de IA), cada uma com o percentual das janelas de 5 h e da semana.
//
// Login (um por vez, prazo de 10 min; o link tem de aparecer em 30 s):
//   - roda `claude setup-token` num pseudoterminal com HOME e CLAUDE_CONFIG_DIR
//     numa pasta temporária (0700, apagada no fim) e sem as variáveis
//     ANTHROPIC_* / CLAUDE_* do Studio;
//   - pega o link .../oauth/authorize?... (no texto ou no hyperlink OSC 8) e o
//     mostra na página, com o botão para abrir no navegador;
//   - a pessoa cola o código; ele vai para o pseudoterminal. Se o navegador já
//     estiver logado, o Claude recebe a autorização sozinho (callback local) e
//     imprime o token sem mostrar o link: o token vale em qualquer passo;
//   - se o Claude sair sem token (ou o link não vier no prazo), a página mostra
//     o erro com as últimas linhas da tela (sem token) e o events.log o código
//     de saída e o motivo;
//   - o token de longa duração impresso pelo Claude vai direto para o cofre do
//     sistema (claude_accounts_vault_*.go) e nunca para JSON aberto, log, URL
//     ou resposta HTTP; o processo (e o que ele abriu) é encerrado.
//
// Uso de cada conta: uma chamada mínima do próprio CLI, só com o token no
// ambiente do filho (CLAUDE_CODE_OAUTH_TOKEN), HOME temporário, sem
// ferramentas, sem MCP, sem sessão gravada, modelo haiku, stdin "ok". Da saída
// stream-json vale só a linha {"type":"rate_limit_event",...}: status e as
// janelas unifiedWindows.five_hour / seven_day (utilization 0..1, resetsAt em
// segundos). Cache de 10 min por conta; "Atualizar" força (no mínimo 30 s
// entre leituras). Sem o evento: "uso indisponível".
//
// O apelido e a data de cada conta ficam em claude-accounts.json (sem token).

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	caFile         = "claude-accounts.json"
	caLoginTimeout = 10 * time.Minute
	caTailLines    = 8
	caUsageTTL     = 10 * time.Minute
	caForceMin     = 30 * time.Second
	caProbeTimeout = 60 * time.Second
	caMaxAccounts  = 20
	caOutCap       = 512 << 10
)

// --- cofre --------------------------------------------------------------------------

// caVault guarda o token de cada conta no cofre do sistema. Trocável nos testes.
type caVault interface {
	Get(id string) (string, error)
	Set(id, token string) error
	Delete(id string) error
	Name() string
}

var caTokens caVault = newCAVault()

func caVaultKey(id string) string { return "claude-account:" + id }

// caSecretsVault: o cofre do Studio (secrets.dat): DPAPI no Windows, arquivo 0600
// no Mac e no Linux quando não há cofre melhor.
type caSecretsVault struct{}

func (caSecretsVault) Get(id string) (string, error) {
	k, _ := secrets.get(caVaultKey(id), nil)
	if k == "" {
		return "", errors.New("token não encontrado no cofre")
	}
	return k, nil
}
func (caSecretsVault) Set(id, tok string) error { return secrets.set(caVaultKey(id), tok) }
func (caSecretsVault) Delete(id string) error   { return secrets.set(caVaultKey(id), "") }
func (caSecretsVault) Name() string {
	if runtime.GOOS == "windows" {
		return "cofre do Windows (DPAPI)"
	}
	return "arquivo protegido (0600)"
}

// --- lista de contas (sem token) -------------------------------------------------------

type caMeta struct {
	ID      string `json:"id"`
	Nick    string `json:"nick"`
	AddedAt int64  `json:"added_at"`
}

var caStore = struct {
	mu   sync.Mutex
	path func() string
}{path: func() string { return filepath.Join(dataDir(), caFile) }}

func caLoad() []caMeta {
	b, err := os.ReadFile(caStore.path())
	if err != nil {
		return nil
	}
	var f struct {
		Accounts []caMeta `json:"accounts"`
	}
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	out := f.Accounts[:0]
	for _, a := range f.Accounts {
		if caIDRe.MatchString(a.ID) {
			out = append(out, a)
		}
	}
	return out
}

func caSave(list []caMeta) error {
	if list == nil {
		list = []caMeta{}
	}
	b, err := json.MarshalIndent(map[string]any{"accounts": list}, "", "  ")
	if err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Dir(caStore.path()), 0o700)
	return writeDurable(caStore.path(), b)
}

var caIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

func caNewID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// caCleanNick: apelido de 1 a 40 caracteres visíveis.
func caCleanNick(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("dê um apelido à conta (ex.: trabalho, pessoal)")
	}
	if len([]rune(s)) > 40 {
		return "", errors.New("apelido com no máximo 40 caracteres")
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", errors.New("apelido inválido")
		}
	}
	return s, nil
}

func caFind(list []caMeta, id string) int {
	for i, a := range list {
		if a.ID == id {
			return i
		}
	}
	return -1
}

func caNickTaken(list []caMeta, nick, except string) bool {
	for _, a := range list {
		if a.ID != except && strings.EqualFold(a.Nick, nick) {
			return true
		}
	}
	return false
}

// --- o executável e o ambiente do filho -----------------------------------------------

// caClaudePath acha o claude (PATH ou os lugares dos instaladores). Trocável nos testes.
var caClaudePath = func() string {
	if p := claudeExe(); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	cands := []string{filepath.Join(home, ".local", "bin", "claude"), filepath.Join(home, ".claude", "local", "claude"), "/opt/homebrew/bin/claude", "/usr/local/bin/claude"}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// caChildEnv: o ambiente do Studio sem nada que escolha conta, chave ou pasta do
// Claude, mais o HOME temporário e os extras.
func caChildEnv(home string, extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		u := strings.ToUpper(k)
		if u == "CLAUDE_CODE_GIT_BASH_PATH" {
			env = append(env, kv)
			continue
		}
		if strings.HasPrefix(u, "ANTHROPIC_") || strings.HasPrefix(u, "CLAUDE") || u == "HOME" || u == "USERPROFILE" ||
			u == "DISABLE_AUTOUPDATER" || u == "WEZTERM_PANE" || u == "BROWSER" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"),
		"DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_TELEMETRY=1")
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+home)
	}
	return append(env, extra...)
}

// caTempHome: pasta 0700 para um filho; remove() apaga tudo (com novas
// tentativas: no Windows o processo recém-encerrado ainda segura arquivos).
func caTempHome() (dir string, remove func(), err error) {
	dir, err = os.MkdirTemp("", "bsca-")
	if err != nil {
		return "", nil, err
	}
	_ = os.Chmod(dir, 0o700)
	_ = os.MkdirAll(filepath.Join(dir, ".claude"), 0o700)
	return dir, func() {
		for i := 0; i < 20; i++ {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}, nil
}

// --- leitura da tela do login ---------------------------------------------------------

var (
	caOSC8Re       = regexp.MustCompile(`\x1b\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\)`)
	caOSCRe        = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	caCSIRe        = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	caESCRe        = regexp.MustCompile(`\x1b[@-Z\\-_]`)
	caLinkRe       = regexp.MustCompile(`https://[A-Za-z0-9.\-]+(?::\d+)?/[^\s"'<>\x00-\x1f]*oauth/authorize\?[^\s"'<>\x00-\x1f]+`)
	caTokenRe      = regexp.MustCompile(`sk-ant-oat\d{2}-[A-Za-z0-9_\-]{40,}`)
	caTokenStartRe = regexp.MustCompile(`sk-ant-oat\d{2}-`)
	caCodeRe       = regexp.MustCompile(`^[A-Za-z0-9_\-#.~]{8,1000}$`)
)

// caStripANSI: o texto visível (sem CSI, OSC e outros escapes).
func caStripANSI(s string) string {
	s = caOSCRe.ReplaceAllString(s, "")
	s = caCSIRe.ReplaceAllString(s, "")
	s = caESCRe.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "\r", "")
}

// caFindLink: o link de autorização. O hyperlink OSC 8 vem inteiro mesmo com o
// texto quebrado na tela; sem ele, o texto visível.
func caFindLink(raw string) string {
	for _, m := range caOSC8Re.FindAllStringSubmatch(raw, -1) {
		if u := caValidLink(m[1]); u != "" {
			return u
		}
	}
	if m := caLinkRe.FindString(caStripANSI(raw)); m != "" {
		return caValidLink(m)
	}
	return ""
}

func caValidLink(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "https" || u.Host == "" || !strings.HasSuffix(u.Path, "/oauth/authorize") || u.RawQuery == "" {
		return ""
	}
	return u.String()
}

// caFindToken: o token de longa duração impresso depois do código. O Claude
// desenha a tela com uns 80 colunas: o token (mais de 100 caracteres) pode vir
// quebrado em linhas seguidas, que são juntadas enquanto a linha seguinte for só
// de caracteres de token (a frase depois dele tem espaços e vem após uma linha
// em branco).
//
// Só aceita o token quando o que vem depois dele já chegou (uma linha que não é
// de token, terminada); final=true aceita também o fim da saída.
func caFindToken(raw string, final bool) string {
	text := caStripANSI(raw)
	loc := caTokenStartRe.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	isTok := func(r byte) bool {
		return r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	var tok strings.Builder
	rest := text[loc[0]:]
	for {
		n := 0
		for n < len(rest) && isTok(rest[n]) {
			n++
		}
		tok.WriteString(rest[:n])
		rest = strings.TrimLeft(rest[n:], " \t")
		if rest == "" && !final {
			return "" // o resto ainda não chegou
		}
		if !strings.HasPrefix(rest, "\n") {
			break
		}
		line, _, complete := strings.Cut(rest[1:], "\n")
		if !complete && !final {
			return ""
		}
		line = strings.TrimSpace(line)
		ok := line != ""
		for i := 0; ok && i < len(line); i++ {
			ok = isTok(line[i])
		}
		if !ok {
			break
		}
		rest = strings.TrimLeft(rest[1:], " \t")
	}
	if t := tok.String(); caTokenRe.MatchString(t) && caTokenRe.FindString(t) == t {
		return t
	}
	return ""
}

// --- sessão de login ---------------------------------------------------------------------

// caProc: o processo do login num pseudoterminal.
type caProc interface {
	io.Reader
	io.Writer
	Kill() // encerra o processo e o que ele abriu
	// Wait espera terminar e devolve o código de saída (-1 = desconhecido).
	Wait() (int, error)
	// Exited fecha quando o processo sai. nil: o fim da leitura já diz isso (o
	// ConPTY do Windows não dá fim de leitura enquanto o pseudoconsole existe).
	Exited() <-chan struct{}
}

// caLinkTimeout: prazo para o link (ou o token) aparecer. Trocável nos testes.
var caLinkTimeout = 30 * time.Second

// caExitDrain: depois que o processo sai, quanto esperar o resto da tela.
var caExitDrain = 2 * time.Second

// caStartPTY abre exe+args num pseudoterminal largo (o link e o token numa linha só).
var caStartPTY = startCAPTY

type caLoginSess struct {
	mu       sync.Mutex
	Nick     string
	State    string // starting | link | code | done | error | canceled
	URL      string
	Err      string
	Tail     []string // últimas linhas da tela quando dá erro (sem token)
	ID       string   // conta criada (done)
	started  time.Time
	deadline time.Time
	proc     caProc
	out      []byte
	codeAt   int // tamanho de out quando o código foi enviado
	finish   chan struct{}
}

type caLoginView struct {
	Nick     string   `json:"nick"`
	State    string   `json:"state"`
	URL      string   `json:"url,omitempty"`
	Error    string   `json:"error,omitempty"`
	Tail     []string `json:"tail,omitempty"`
	ID       string   `json:"id,omitempty"`
	Started  int64    `json:"started"`
	Deadline int64    `json:"deadline"`
}

var caLogin = struct {
	mu  sync.Mutex
	cur *caLoginSess
}{}

func (s *caLoginSess) view() *caLoginView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &caLoginView{Nick: s.Nick, State: s.State, URL: s.URL, Error: s.Err, Tail: append([]string(nil), s.Tail...), ID: s.ID, Started: s.started.Unix(), Deadline: s.deadline.Unix()}
}

func (s *caLoginSess) active() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.State == "starting" || s.State == "link" || s.State == "code"
}

// caLoginStart começa um login. Só um por vez.
func caLoginStart(nick string) (*caLoginView, error) {
	nick, err := caCleanNick(nick)
	if err != nil {
		return nil, err
	}
	caStore.mu.Lock()
	list := caLoad()
	caStore.mu.Unlock()
	if len(list) >= caMaxAccounts {
		return nil, fmt.Errorf("no máximo %d contas", caMaxAccounts)
	}
	if caNickTaken(list, nick, "") {
		return nil, errors.New("já existe uma conta com esse apelido")
	}
	exe := caClaudePath()
	if exe == "" {
		return nil, errors.New("o Claude Code (comando claude) não foi encontrado neste computador")
	}
	caLogin.mu.Lock()
	defer caLogin.mu.Unlock()
	if c := caLogin.cur; c != nil && c.active() {
		return nil, errors.New("já há um login em andamento: conclua ou cancele o anterior")
	}
	home, remove, err := caTempHome()
	if err != nil {
		return nil, err
	}
	p, err := caStartPTY(exe, []string{"setup-token"}, caChildEnv(home), home)
	if err != nil {
		remove()
		return nil, fmt.Errorf("não consegui abrir o Claude: %v", err)
	}
	now := time.Now()
	s := &caLoginSess{Nick: nick, State: "starting", started: now, deadline: now.Add(caLoginTimeout), proc: p, finish: make(chan struct{})}
	caLogin.cur = s
	eventsLog.note("studio", "CONTAS claude login iniciado")
	go s.run(remove)
	return s.view(), nil
}

// run lê a tela até o token, o fim do processo ou o prazo.
func (s *caLoginSess) run(remove func()) {
	readDone := make(chan struct{})
	found := make(chan struct{})
	go func() {
		// lê até o fim mesmo depois do token: o pseudoterminal só fecha com a
		// saída drenada
		defer close(readDone)
		buf := make([]byte, 16<<10)
		got := false
		for {
			n, err := s.proc.Read(buf)
			if n > 0 && !got && s.feed(buf[:n]) {
				got = true
				close(found)
			}
			if err != nil {
				return
			}
		}
	}()
	timer := time.NewTimer(time.Until(s.deadline))
	defer timer.Stop()
	linkTimer := time.NewTimer(caLinkTimeout)
	defer linkTimer.Stop()
	exited := s.proc.Exited()
	why := ""
wait:
	for {
		select {
		case <-readDone:
			why = "saída do Claude terminou"
			break wait
		case <-found:
			why = "token recebido"
			break wait
		case <-exited:
			// o processo saiu sozinho: o resto da tela ainda pode estar a caminho
			why = "o Claude encerrou"
			select {
			case <-found:
				why = "token recebido"
			case <-readDone:
			case <-time.After(caExitDrain):
			}
			break wait
		case <-linkTimer.C:
			s.mu.Lock()
			late := s.State == "starting"
			s.mu.Unlock()
			if late {
				why = "sem link no prazo"
				s.failTail(fmt.Sprintf("o Claude não mostrou o link de autorização em %d s; tente de novo", int(caLinkTimeout/time.Second)))
				break wait
			}
		case <-timer.C:
			why = "prazo de 10 min"
			s.fail("o prazo de 10 minutos acabou; comece de novo")
			break wait
		case <-s.finish:
			why = "cancelado"
			break wait
		}
	}
	s.proc.Kill()
	select {
	case <-readDone:
	case <-time.After(5 * time.Second):
	}
	s.finalToken()
	code := -1
	waitDone := make(chan struct{})
	go func() { code, _ = s.proc.Wait(); close(waitDone) }()
	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
	}
	s.mu.Lock()
	if s.State == "starting" || s.State == "link" || s.State == "code" {
		switch {
		case s.State == "code":
			s.Err = "o Claude não entregou o token: o código pode estar errado ou vencido; tente de novo"
		case s.State == "link":
			s.Err = "o Claude encerrou antes de receber o código; tente de novo"
		default:
			s.Err = "o Claude encerrou antes de mostrar o link"
		}
		select {
		case <-waitDone:
			if code >= 0 {
				s.Err += fmt.Sprintf(" (código de saída %d)", code)
			}
		default:
		}
		s.Tail = caTail(s.out)
		s.State = "error"
	}
	for i := range s.out {
		s.out[i] = 0
	}
	s.out = nil
	state := s.State
	s.mu.Unlock()
	remove()
	codeTxt := "?"
	select {
	case <-waitDone:
		codeTxt = fmt.Sprint(code)
	default:
	}
	eventsLog.note("studio", "CONTAS claude login fim estado=%s saida=%s motivo=%s", state, codeTxt, why)
}

// failTail: erro com as últimas linhas da tela.
func (s *caLoginSess) failTail(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State == "starting" || s.State == "link" || s.State == "code" {
		s.State, s.Err, s.Tail = "error", msg, caTail(s.out)
	}
}

var (
	caTokenAnyRe   = regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]*`)
	caLongRunRe    = regexp.MustCompile(`[A-Za-z0-9_\-]{40,}`)
	caTokenPieceRe = regexp.MustCompile(`^[A-Za-z0-9_\-]{16,}$`)
)

// caTail: as últimas linhas visíveis da tela, sem token nem pedaço de token,
// sem os quadros do spinner e sem linhas vazias.
func caTail(out []byte) []string {
	text := caStripANSI(string(out))
	var lines []string
	afterTok := false
	for _, ln := range strings.Split(text, "\n") {
		// \b apaga o quadro anterior do spinner: fica o que vem depois
		if i := strings.LastIndexByte(ln, '\b'); i >= 0 {
			ln = ln[i+1:]
		}
		ln = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, ln)
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		// a continuação de um token quebrado na largura da tela
		cont := afterTok && caTokenPieceRe.MatchString(ln)
		afterTok = cont || caTokenAnyRe.MatchString(ln)
		if cont {
			ln = "[omitido]"
		}
		ln = caTokenAnyRe.ReplaceAllString(ln, "[token omitido]")
		ln = caLongRunRe.ReplaceAllString(ln, "[omitido]")
		if r := []rune(ln); len(r) > 200 {
			ln = string(r[:200]) + "…"
		}
		lines = append(lines, ln)
	}
	if len(lines) > caTailLines {
		lines = lines[len(lines)-caTailLines:]
	}
	return lines
}

// feed junta a saída e procura o link e o token. true = terminou.
func (s *caLoginSess) feed(b []byte) bool {
	s.mu.Lock()
	if len(s.out)+len(b) > caOutCap {
		// guarda o fim: o token chega por último
		keep := caOutCap / 2
		if len(s.out) > keep {
			s.out = append([]byte(nil), s.out[len(s.out)-keep:]...)
			s.codeAt = 0
		}
	}
	s.out = append(s.out, b...)
	if s.URL == "" {
		if u := caFindLink(string(s.out)); u != "" {
			s.URL = u
			if s.State == "starting" {
				s.State = "link"
			}
		}
	}
	// o token vale em qualquer passo: com o navegador já logado o Claude recebe
	// a autorização sozinho e imprime o token sem mostrar o link
	if s.State != "starting" && s.State != "link" && s.State != "code" {
		s.mu.Unlock()
		return false
	}
	tok := caFindToken(string(s.out[s.codeAt:]), false)
	nick := s.Nick
	s.mu.Unlock()
	if tok == "" {
		return false
	}
	id, err := caAddAccount(nick, tok)
	tok = ""
	s.mu.Lock()
	if err != nil {
		s.State, s.Err = "error", "não consegui guardar o token no cofre: "+redactText(err.Error())
	} else {
		s.State, s.ID = "done", id
	}
	s.mu.Unlock()
	return true
}

// finalToken: o processo acabou logo depois de imprimir o token (sem nada
// depois dele): aceita o que chegou, em qualquer passo.
func (s *caLoginSess) finalToken() {
	s.mu.Lock()
	if (s.State != "starting" && s.State != "link" && s.State != "code") || s.codeAt > len(s.out) {
		s.mu.Unlock()
		return
	}
	tok := caFindToken(string(s.out[s.codeAt:]), true)
	nick := s.Nick
	s.mu.Unlock()
	if tok == "" {
		return
	}
	id, err := caAddAccount(nick, tok)
	s.mu.Lock()
	if err != nil {
		s.State, s.Err = "error", "não consegui guardar o token no cofre: "+redactText(err.Error())
	} else {
		s.State, s.ID = "done", id
	}
	s.mu.Unlock()
}

func (s *caLoginSess) fail(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.State == "starting" || s.State == "link" || s.State == "code" {
		s.State, s.Err = "error", msg
	}
}

// caAddAccount guarda o token no cofre e o apelido na lista.
func caAddAccount(nick, tok string) (string, error) {
	caStore.mu.Lock()
	defer caStore.mu.Unlock()
	list := caLoad()
	id := caNewID()
	if err := caTokens.Set(id, tok); err != nil {
		return "", err
	}
	list = append(list, caMeta{ID: id, Nick: nick, AddedAt: time.Now().Unix()})
	if err := caSave(list); err != nil {
		_ = caTokens.Delete(id)
		return "", err
	}
	eventsLog.note("studio", "CONTAS claude conta adicionada id=%s", id[:6])
	return id, nil
}

// caLoginCode manda o código colado ao pseudoterminal.
func caLoginCode(code string) error {
	code = strings.TrimSpace(code)
	if !caCodeRe.MatchString(code) {
		return errors.New("código inválido: copie o código inteiro da página de autorização")
	}
	caLogin.mu.Lock()
	s := caLogin.cur
	caLogin.mu.Unlock()
	if s == nil {
		return errors.New("nenhum login em andamento")
	}
	s.mu.Lock()
	if s.State != "link" {
		st := s.State
		s.mu.Unlock()
		if st == "code" {
			return errors.New("o código já foi enviado; aguarde")
		}
		return errors.New("o login não está esperando código")
	}
	s.State = "code"
	s.codeAt = len(s.out)
	p := s.proc
	s.mu.Unlock()
	if _, err := p.Write([]byte(code)); err != nil {
		s.fail("não consegui enviar o código ao Claude")
		return err
	}
	time.Sleep(150 * time.Millisecond)
	_, _ = p.Write([]byte("\r"))
	return nil
}

func caLoginCancel() {
	caLogin.mu.Lock()
	s := caLogin.cur
	caLogin.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.State == "starting" || s.State == "link" || s.State == "code" {
		s.State = "canceled"
		select {
		case <-s.finish:
		default:
			close(s.finish)
		}
	}
	s.mu.Unlock()
}

func caLoginCurrent() *caLoginView {
	caLogin.mu.Lock()
	s := caLogin.cur
	caLogin.mu.Unlock()
	if s == nil {
		return nil
	}
	return s.view()
}

// --- uso de cada conta ----------------------------------------------------------------

// caUsage: o que o rate_limit_event diz da conta.
type caUsage struct {
	Status  string  `json:"status"` // allowed | allowed_warning | exhausted
	Windows []aaWin `json:"windows"`
	At      int64   `json:"at"`
}

// parseRateLimitEvent lê a saída stream-json e devolve o último rate_limit_event.
func parseRateLimitEvent(out []byte, now int64) (caUsage, bool) {
	type win struct {
		Util    *float64 `json:"utilization"`
		Resets  int64    `json:"resetsAt"`
		Status  string   `json:"status"`
		Present bool     `json:"-"`
	}
	var found bool
	var res caUsage
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if !bytes.Contains(line, []byte(`"rate_limit_event"`)) {
			continue
		}
		var ev struct {
			Type string `json:"type"`
			Info *struct {
				Status   string                     `json:"status"`
				Windows  map[string]json.RawMessage `json:"unifiedWindows"`
				Type     string                     `json:"rateLimitType"`
				Util     *float64                   `json:"utilization"`
				ResetsAt int64                      `json:"resetsAt"`
			} `json:"rate_limit_info"`
		}
		if json.Unmarshal(line, &ev) != nil || ev.Type != "rate_limit_event" || ev.Info == nil {
			continue
		}
		get := func(k string) *win {
			raw, ok := ev.Info.Windows[k]
			if !ok || string(raw) == "null" {
				return nil
			}
			var w win
			if json.Unmarshal(raw, &w) != nil || w.Util == nil {
				return nil
			}
			return &w
		}
		mk := func(key, label string, w *win) aaWin {
			out := aaWin{Key: key, Label: label}
			if w == nil {
				out.Idle = true
				return out
			}
			out.UsedPct = *w.Util * 100
			if out.UsedPct < 0 {
				out.UsedPct = 0
			}
			out.ResetsAt = w.Resets
			if out.ResetsAt > 0 && now >= out.ResetsAt {
				out.Expired, out.UsedPct = true, 0
			}
			return out
		}
		u := caUsage{At: now}
		switch ev.Info.Status {
		case "allowed", "allowed_warning":
			u.Status = ev.Info.Status
		default:
			u.Status = "exhausted"
		}
		five, week := get("five_hour"), get("seven_day")
		// versão sem unifiedWindows: só a janela que o evento cita
		if ev.Info.Windows == nil && ev.Info.Util != nil {
			w := &win{Util: ev.Info.Util, Resets: ev.Info.ResetsAt}
			switch ev.Info.Type {
			case "five_hour":
				five = w
			case "seven_day":
				week = w
			}
		}
		u.Windows = []aaWin{mk("5h", "5 horas", five), mk("semana", "Semana", week)}
		for _, ex := range []struct{ k, l string }{{"seven_day_opus", "Semana (Opus)"}, {"seven_day_sonnet", "Semana (Sonnet)"}} {
			if w := get(ex.k); w != nil {
				u.Windows = append(u.Windows, mk("outro", ex.l, w))
			}
		}
		res, found = u, true
	}
	return res, found
}

// caRunProbe roda a chamada mínima e devolve a saída. Trocável nos testes.
var caRunProbe = func(ctx context.Context, exe, token string) ([]byte, error) {
	home, remove, err := caTempHome()
	if err != nil {
		return nil, err
	}
	defer remove()
	ctx, cancel := context.WithTimeout(ctx, caProbeTimeout)
	defer cancel()
	cmd := exec.Command(exe, "-p", "--output-format", "stream-json", "--verbose", "--model", "haiku",
		"--system-prompt", "Responda só: ok", "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--disable-slash-commands", "--setting-sources", "project")
	cmd.Dir = home
	cmd.Env = caChildEnv(home, "CLAUDE_CODE_OAUTH_TOKEN="+token)
	cmd.Stdin = strings.NewReader("ok\n")
	var out bytes.Buffer
	cmd.Stdout = &caCapped{b: &out, max: 4 << 20}
	cmd.Stderr = io.Discard
	caProbeProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		caKillProbe(cmd)
		<-done
		err = errors.New("o Claude demorou demais para responder")
	}
	return out.Bytes(), err
}

type caCapped struct {
	b   *bytes.Buffer
	max int
}

func (c *caCapped) Write(p []byte) (int, error) {
	if c.b.Len() < c.max {
		room := c.max - c.b.Len()
		if len(p) > room {
			c.b.Write(p[:room])
		} else {
			c.b.Write(p)
		}
	}
	return len(p), nil
}

type caUsageState struct {
	usage   *caUsage
	err     string
	last    time.Time // última tentativa
	running bool
}

var caUsageCache = struct {
	mu sync.Mutex
	m  map[string]*caUsageState
	// sem: no máximo 3 chamadas ao mesmo tempo
	sem chan struct{}
}{m: map[string]*caUsageState{}, sem: make(chan struct{}, 3)}

var caNow = time.Now

// caKickUsage dispara a leitura das contas vencidas (ou de uma, forçada). Não espera.
func caKickUsage(ids []string, force bool) {
	now := caNow()
	exe := ""
	for _, id := range ids {
		caUsageCache.mu.Lock()
		st := caUsageCache.m[id]
		if st == nil {
			st = &caUsageState{}
			caUsageCache.m[id] = st
		}
		stale := st.last.IsZero() || now.Sub(st.last) >= caUsageTTL || (force && now.Sub(st.last) >= caForceMin)
		if st.running || !stale {
			caUsageCache.mu.Unlock()
			continue
		}
		st.running, st.last = true, now
		caUsageCache.mu.Unlock()
		if exe == "" {
			exe = caClaudePath()
		}
		go caProbeOne(id, exe)
	}
}

func caProbeOne(id, exe string) {
	caUsageCache.sem <- struct{}{}
	defer func() { <-caUsageCache.sem }()
	var u caUsage
	var ok bool
	var why string
	// só para teste visual (Studio isolado com contas simuladas): a saída da
	// chamada vem de <pasta>/<id>.jsonl, sem cofre e sem claude
	if d := strings.TrimSpace(os.Getenv("BETHSTUDIO_CLAUDE_PROBE_FAKE")); d != "" {
		b, _ := os.ReadFile(filepath.Join(d, id+".jsonl"))
		time.Sleep(300 * time.Millisecond)
		if u, ok = parseRateLimitEvent(b, caNow().Unix()); !ok {
			why = "uso indisponível: o Claude não informou os limites desta conta"
		}
		caUsageCache.mu.Lock()
		if st := caUsageCache.m[id]; st != nil {
			st.running = false
			if ok {
				st.usage, st.err = &u, ""
			} else {
				st.err = why
			}
		}
		caUsageCache.mu.Unlock()
		return
	}
	tok, err := caTokens.Get(id)
	switch {
	case err != nil || tok == "":
		why = "o token desta conta não está no cofre: remova e adicione de novo"
	case exe == "":
		why = "o Claude Code (comando claude) não foi encontrado"
	default:
		out, perr := caRunProbe(context.Background(), exe, tok)
		u, ok = parseRateLimitEvent(out, caNow().Unix())
		if !ok {
			why = "uso indisponível: o Claude não informou os limites desta conta"
			if perr != nil {
				why = "uso indisponível: " + redactText(perr.Error())
			}
			if bytes.Contains(out, []byte(`authentication_failed`)) || bytes.Contains(out, []byte(`"is_error":true`)) && bytes.Contains(out, []byte(`401`)) {
				why = "o token desta conta foi recusado (revogado ou vencido): remova e adicione de novo"
			}
		}
		for i := range out {
			out[i] = 0
		}
	}
	tok = ""
	caUsageCache.mu.Lock()
	st := caUsageCache.m[id]
	if st != nil {
		st.running = false
		if ok {
			st.usage, st.err = &u, ""
		} else {
			st.err = why
		}
	}
	caUsageCache.mu.Unlock()
	if !ok {
		eventsLog.note("studio", "COTAS claude guardada=%s erro=%q", id[:6], why)
	}
}

func caUsageOf(id string) (u *caUsage, why string, pending bool) {
	caUsageCache.mu.Lock()
	defer caUsageCache.mu.Unlock()
	st := caUsageCache.m[id]
	if st == nil {
		return nil, "", false
	}
	return st.usage, st.err, st.running
}

func caForget(id string) {
	caUsageCache.mu.Lock()
	delete(caUsageCache.m, id)
	caUsageCache.mu.Unlock()
}

// caSidebarAccounts: as contas guardadas no formato da lateral (ai_accounts.go).
// Só lê o cache e dispara as leituras vencidas.
func caSidebarAccounts(force bool) []aaAccount {
	caStore.mu.Lock()
	list := caLoad()
	caStore.mu.Unlock()
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, a := range list {
		ids[i] = a.ID
	}
	caKickUsage(ids, force)
	return caStoredCards()
}

// caStoredCards: as contas guardadas com o uso já lido. Não dispara leitura.
func caStoredCards() []aaAccount {
	caStore.mu.Lock()
	list := caLoad()
	caStore.mu.Unlock()
	var out []aaAccount
	for _, m := range list {
		a := aaAccount{Tool: "claude", ID: "claude/studio/" + m.ID, Profile: m.Nick, Where: "guardada no Studio", Label: m.Nick, Stored: true, StoredID: m.ID}
		// apelido que é o e-mail da conta: junta com o perfil do mesmo e-mail
		if aaEmailKey(m.Nick) != "" {
			a.Email = strings.TrimSpace(m.Nick)
		}
		u, why, pending := caUsageOf(m.ID)
		a.Pending = pending
		if u != nil {
			a.Windows, a.At, a.Source = u.Windows, u.At, "chamada mínima do Claude Code"
			if u.Status == "exhausted" {
				a.Status = "exhausted"
			} else if u.Status == "allowed_warning" {
				a.Status = "warning"
			}
		}
		if u == nil {
			if why == "" && pending {
				why = "lendo o uso…"
			} else if why == "" {
				why = "ainda sem leitura; abra Provedores de IA no PC"
			}
			a.NoData = why
		} else if why != "" {
			a.NoData = why
		}
		out = append(out, a)
	}
	return out
}

// --- API ------------------------------------------------------------------------------

type caAccountView struct {
	ID      string   `json:"id"`
	Nick    string   `json:"nick"`
	AddedAt int64    `json:"added_at"`
	Usage   *caUsage `json:"usage,omitempty"`
	Error   string   `json:"error,omitempty"`
	Pending bool     `json:"pending,omitempty"`
}

type caListResp struct {
	Now       int64           `json:"now"`
	Accounts  []caAccountView `json:"accounts"`
	Login     *caLoginView    `json:"login"`
	HasClaude bool            `json:"has_claude"`
	Vault     string          `json:"vault"`
	Terminal  bool            `json:"terminal"` // abrir terminal com a conta (só Windows)
}

func caList(probe bool) caListResp {
	caStore.mu.Lock()
	list := caLoad()
	caStore.mu.Unlock()
	if probe {
		ids := make([]string, len(list))
		for i, a := range list {
			ids[i] = a.ID
		}
		caKickUsage(ids, false)
	}
	r := caListResp{Now: caNow().Unix(), Accounts: []caAccountView{}, Login: caLoginCurrent(), HasClaude: caClaudePath() != "", Vault: caTokens.Name(), Terminal: runtime.GOOS == "windows"}
	for _, m := range list {
		v := caAccountView{ID: m.ID, Nick: m.Nick, AddedAt: m.AddedAt}
		v.Usage, v.Error, v.Pending = caUsageOf(m.ID)
		r.Accounts = append(r.Accounts, v)
	}
	sort.SliceStable(r.Accounts, func(i, j int) bool { return r.Accounts[i].AddedAt < r.Accounts[j].AddedAt })
	return r
}

func caRename(id, nick string) error {
	nick, err := caCleanNick(nick)
	if err != nil {
		return err
	}
	caStore.mu.Lock()
	defer caStore.mu.Unlock()
	list := caLoad()
	i := caFind(list, id)
	if i < 0 {
		return errors.New("conta não encontrada")
	}
	if caNickTaken(list, nick, id) {
		return errors.New("já existe uma conta com esse apelido")
	}
	list[i].Nick = nick
	return caSave(list)
}

func caRemove(id string) error {
	caStore.mu.Lock()
	defer caStore.mu.Unlock()
	list := caLoad()
	i := caFind(list, id)
	if i < 0 {
		return errors.New("conta não encontrada")
	}
	if err := caTokens.Delete(id); err != nil {
		return fmt.Errorf("não consegui apagar o token do cofre: %s", redactText(err.Error()))
	}
	list = append(list[:i], list[i+1:]...)
	caForget(id)
	eventsLog.note("studio", "CONTAS claude conta removida id=%s", id[:6])
	return caSave(list)
}

// serveClaudeAccounts: /api/claude-accounts[/…]. Só no PC (remoteKey vazio).
func serveClaudeAccounts(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "contas de IA só no computador"})
		return
	}
	bad := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	var body struct {
		ID   string `json:"id"`
		Nick string `json:"nick"`
		Code string `json:"code"`
	}
	post := func() bool {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST application/json"})
			return false
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body) != nil {
			bad(errors.New("JSON inválido"))
			return false
		}
		if body.ID != "" && !caIDRe.MatchString(body.ID) {
			bad(errors.New("conta inválida"))
			return false
		}
		return true
	}
	switch strings.TrimPrefix(r.URL.Path, "/api/claude-accounts") {
	case "", "/":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
			return
		}
		writeJSON(w, http.StatusOK, caList(r.URL.Query().Get("probe") == "1"))
	case "/login":
		if !post() {
			return
		}
		v, err := caLoginStart(body.Nick)
		if err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	case "/login/code":
		if !post() {
			return
		}
		if err := caLoginCode(body.Code); err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, caLoginCurrent())
	case "/login/open":
		if !post() {
			return
		}
		v := caLoginCurrent()
		if v == nil || v.URL == "" {
			bad(errors.New("ainda não há link"))
			return
		}
		openInSystemBrowser(v.URL)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/login/cancel":
		if !post() {
			return
		}
		caLoginCancel()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/rename":
		if !post() {
			return
		}
		if err := caRename(body.ID, body.Nick); err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, caList(false))
	case "/remove":
		if !post() {
			return
		}
		if err := caRemove(body.ID); err != nil {
			bad(err)
			return
		}
		aaInvalidate()
		writeJSON(w, http.StatusOK, caList(false))
	case "/refresh":
		if !post() {
			return
		}
		caStore.mu.Lock()
		list := caLoad()
		caStore.mu.Unlock()
		var ids []string
		for _, a := range list {
			if body.ID == "" || a.ID == body.ID {
				ids = append(ids, a.ID)
			}
		}
		caKickUsage(ids, true)
		writeJSON(w, http.StatusOK, caList(false))
	case "/terminal":
		serveClaudeAccountTerminal(w, r)
	default:
		http.NotFound(w, r)
	}
}

// --- terminal com uma conta (opcional) ----------------------------------------------------

const claudeAccountFlag = "--claude-conta"

// serveClaudeAccountTerminal: GET ?id=&shell= -> {cmd}: a linha que a aba nova
// (PowerShell ou cmd) digita para abrir o Claude com a conta. O token não vai na
// linha: bethstudio-tool.exe o lê do cofre e o põe só no ambiente do claude.
func serveClaudeAccountTerminal(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	shell := r.URL.Query().Get("shell")
	if runtime.GOOS != "windows" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "abrir terminal com a conta só no Windows por enquanto"})
		return
	}
	if !caIDRe.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conta inválida"})
		return
	}
	caStore.mu.Lock()
	ok := caFind(caLoad(), id) >= 0
	caStore.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "conta não encontrada"})
		return
	}
	dir := filepath.Dir(os.Args[0])
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	tool := filepath.Join(dir, toolHelperExe)
	if !aaExists(tool) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "bethstudio-tool.exe não encontrado"})
		return
	}
	cmd, err := caTerminalCmd(tool, shell, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"cmd": cmd})
}

func caTerminalCmd(tool, shell, id string) (string, error) {
	switch {
	case shell == "cmd":
		return `"` + tool + `" ` + claudeAccountFlag + " " + id, nil
	case strings.HasPrefix(shell, "powershell"), strings.HasPrefix(shell, "pwsh"):
		return "& '" + strings.ReplaceAll(tool, "'", "''") + "' " + claudeAccountFlag + " " + id, nil
	}
	return "", errors.New("escolha PowerShell ou Prompt de comando para abrir o Claude com uma conta guardada")
}

// claudeAccountMain: `bethstudio-tool.exe --claude-conta <id> [args do claude]`.
// Roda o claude no mesmo console, com o token da conta só no ambiente dele.
func claudeAccountMain(args []string) int {
	if len(args) < 1 || !caIDRe.MatchString(args[0]) {
		fmt.Fprintln(os.Stderr, "uso: --claude-conta <id da conta>")
		return 2
	}
	secrets.load(dataDir())
	tok, err := caTokens.Get(args[0])
	if err != nil || tok == "" {
		fmt.Fprintln(os.Stderr, "A conta não está no cofre do Beth Studio (Configurações › Contas de IA).")
		return 1
	}
	exe := caClaudePath()
	if exe == "" {
		fmt.Fprintln(os.Stderr, "O Claude Code (comando claude) não foi encontrado.")
		return 1
	}
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		u := strings.ToUpper(k)
		if strings.HasPrefix(u, "ANTHROPIC_") || u == "CLAUDE_CODE_OAUTH_TOKEN" {
			continue
		}
		env = append(env, kv)
	}
	cmd := exec.Command(exe, args[1:]...)
	cmd.Env = append(env, "CLAUDE_CODE_OAUTH_TOKEN="+tok)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	caIgnoreInterrupt()
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "Não consegui abrir o Claude:", err)
		return 1
	}
	return 0
}
