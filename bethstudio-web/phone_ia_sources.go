package main

// phone_ia_sources.go — de onde a "Conversa com IA" do celular pode responder sem chave de API nova: a conta
// logada no Claude Code, a conta logada no Codex e os provedores do Claude Studio. Tudo pelo programa oficial
// já instalado (internal/iachat/prog.go), com a web e os servidores MCP que a pessoa já tem. O token do login nunca é lido aqui: quem diz se há login, quais são
// os modelos e a cota é o próprio programa, numa pergunta que não gasta nada.
//
// Conta guardada no Studio por token (claude_accounts.go) não entra: dependeria do token. Entram o login do
// programa e os dos outros perfis dele (CLAUDE_CONFIG_DIR, CODEX_HOME).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"bethstudio-web/internal/iachat"
)

const (
	iaProgDir   = "programas" // dentro de conversas-ia
	iaProbeTTL  = 5 * time.Minute
	iaProbeWait = 4 * time.Second // quanto o primeiro catálogo espera
	iaProbeMax  = 40 * time.Second
	// iaListAll: até quantos modelos de um provedor cabem na lista comum; acima disso, só os escolhidos
	iaListAll = 60
)

// iaProg: um login de um programa.
type iaProg struct {
	id, name string
	codex    bool
	command  func(model, effort string) (iachat.Command, error)
	notices  []string
}

type iaProbed struct {
	p   iachat.Probe
	err error
	at  time.Time
}

// iaSourceSet guarda o que os programas responderam, para a lista sair na hora.
type iaSourceSet struct {
	mu     sync.Mutex
	find   func() []iaProg // trocável nos testes
	studio func() []iachat.Source
	probed map[string]iaProbed
	list   []iachat.Source
	busy   chan struct{} // pergunta em andamento
	done   time.Time
}

var iaSrc = &iaSourceSet{find: iaFindPrograms, studio: iaStudioSources}

func (s *iaSourceSet) now() []iachat.Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list
}

// refresh relê o cadastro e, de tempos em tempos, pergunta aos programas em segundo plano. Só a primeira vez
// espera um pouco: sem isso a lista apareceria vazia.
func (s *iaSourceSet) refresh(wait time.Duration, empty func(id string, until time.Time)) {
	studio := s.studio()
	s.mu.Lock()
	first := s.done.IsZero()
	if s.busy == nil && (first || time.Since(s.done) > iaProbeTTL) {
		s.busy = make(chan struct{})
		go s.probe(empty)
	}
	busy := s.busy
	s.mu.Unlock()
	if first && busy != nil {
		select {
		case <-busy:
		case <-time.After(wait):
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.accounts(), studio...)
}

// stale: o login ou a cota pode ter mudado; a próxima lista pergunta de novo.
func (s *iaSourceSet) stale() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done.IsZero() {
		s.done = time.Unix(1, 0)
	}
}

func (s *iaSourceSet) probe(empty func(string, time.Time)) {
	progs := s.find()
	out := map[string]iaProbed{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, g := range progs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, stop := context.WithTimeout(context.Background(), iaProbeMax)
			defer stop()
			r := iaProbed{at: time.Now()}
			var c iachat.Command
			if c, r.err = g.command("", ""); r.err == nil {
				if g.codex {
					r.p, r.err = iachat.ProbeCodex(ctx, c)
				} else {
					r.p, r.err = iachat.ProbeClaude(ctx, c)
				}
			}
			if r.err != nil {
				log.Printf("ia: %s não respondeu: %v", g.id, r.err)
			} else if g.codex && empty != nil {
				empty(g.id, r.p.Empty)
			}
			mu.Lock()
			out[g.id] = r
			mu.Unlock()
		}()
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.probed, s.done = out, time.Now()
	studio := s.list[min(len(s.list), s.count()):]
	s.list = append(s.accountsOf(progs), studio...)
	close(s.busy)
	s.busy = nil
}

// count: quantas das origens da lista são contas (elas vêm na frente).
func (s *iaSourceSet) count() (n int) {
	for _, x := range s.list {
		if x.Kind == iachat.KindPlan {
			n++
		}
	}
	return n
}

// accounts: as contas que já estavam na lista. Com a trava.
func (s *iaSourceSet) accounts() []iachat.Source {
	n := s.count()
	return s.list[:n:n]
}

func (s *iaSourceSet) accountsOf(progs []iaProg) []iachat.Source {
	var out []iachat.Source
	for _, g := range progs {
		r := s.probed[g.id]
		v := iachat.Source{ID: g.id, Name: g.name, Kind: iachat.KindPlan, Notices: g.notices, Models: r.p.Models, Why: r.p.Why,
			Command: func(m iachat.Model) (iachat.Command, error) { return g.command(m.ID, m.Effort) }}
		if g.codex {
			v.Program, v.Company, v.Privacy, v.Spend = "codex", "OpenAI", "https://openai.com/policies/privacy-policy/", "chatgpt.com/codex/settings/usage"
		} else {
			v.Program, v.Company, v.Privacy, v.Spend = "claude", "Anthropic, PBC", "https://www.anthropic.com/legal/privacy", "claude.ai/settings/usage"
		}
		v.Uses = "Usa a conta logada neste PC e gasta a cota da sua assinatura. Não entra no limite em dólares."
		switch {
		case r.err != nil:
			v.Why = "O programa não respondeu no PC. Atualize-o ou abra-o uma vez."
		case v.Why == "" && len(v.Models) == 0:
			v.Why = "O programa não informou nenhum modelo. Atualize-o no PC."
		}
		out = append(out, v)
	}
	return out
}

// ---------------------------------------------------------------- ambiente e pastas

func iaProgPath(parts ...string) string {
	return filepath.Join(append([]string{dataDir(), iaChatDir, iaProgDir}, parts...)...)
}

// iaEmptyDir: a pasta de trabalho, vazia e só da conversa.
func iaEmptyDir() (string, error) {
	d := iaProgPath("vazia")
	return d, os.MkdirAll(d, 0o700)
}

// iaCleanEnv: o ambiente do Studio sem nada que escolha conta, chave, endereço ou modelo. Uma
// ANTHROPIC_API_KEY esquecida no Windows cobraria da chave no lugar da assinatura.
func iaCleanEnv(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(strings.ToUpper(kv), "=")
		drop := k == "NODE_OPTIONS" || k == "BROWSER" || k == "RUST_LOG"
		for _, p := range []string{"ANTHROPIC_", "CLAUDE", "CODEX", "OPENAI_", "WEZTERM_", "MCP_", "DISABLE_", "ENABLE_", "MAX_THINKING", "OTEL_"} {
			drop = drop || strings.HasPrefix(k, p)
		}
		drop = drop || strings.HasPrefix(k, "BETHSTUDIO_PONTE_NOME") || k == ponteConversaEnv
		if !drop || k == "CLAUDE_CODE_GIT_BASH_PATH" {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

// trocável nos testes
var iaHome = func() string {
	if h := windowsHomeDir(); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

func iaCodexExe() string {
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	home := iaHome()
	cands := []string{filepath.Join(home, ".local", "bin", "codex"), "/opt/homebrew/bin/codex", "/usr/local/bin/codex"}
	if runtime.GOOS == "windows" {
		cands = []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenAI", "Codex", "bin", "codex.exe")}
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// ---------------------------------------------------------------- contas logadas

const iaToolsNotice = "Pode pesquisar na web e usar os servidores MCP deste PC; o que ele ler também vai para esta empresa. O que não estiver liberado no PC pede a sua permissão no chat."

// iaClaudeTools: os servidores MCP do escopo do usuário e as permissões dele. state é o .claude.json, e rules, a pasta
// do settings.json. O próprio Claude lê o .claude.json, com as chaves que houver nele: aqui só se confere se há
// servidores, porque um arquivo ilegível impediria o programa de abrir.
func iaClaudeTools(state, rules string) (mcpFile string, perms map[string]any) {
	var free []string
	if b, err := os.ReadFile(state); err == nil {
		var v struct {
			MCP map[string]struct {
				Args []string `json:"args"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal(b, &v) == nil && len(v.MCP) > 0 {
			mcpFile = state
		}
		for name, m := range v.MCP { // ler a nossa ponte não pede permissão; enviar pede
			if slices.Contains(m.Args, ponteMCPFlag) {
				for _, t := range []string{"ponte_agentes", "ponte_aguardar", "ponte_estado"} {
					free = append(free, iachat.ClaudeTool(name, t))
				}
			}
		}
	}
	b, _ := os.ReadFile(filepath.Join(rules, "settings.json"))
	return mcpFile, iachat.ClaudeRules(stripBOM(b), free...)
}

// iaPonte dá à conversa uma identidade na ponte de agentes, que some quando o programa fecha.
func iaPonte(c *iachat.Command) {
	hub := ponte
	id := hub.openConversa()
	c.Ponte, c.Done = id, func() { hub.closeConversa(id) }
	c.Env = append(c.Env, ponteConversaEnv+"="+id)
}

// iaFindPrograms: o Claude Code e o Codex deste PC, um item por login. Só olha se os arquivos existem.
func iaFindPrograms() []iaProg {
	var out []iaProg
	home := iaHome()
	if exe := caClaudePath(); exe != "" {
		add := func(id, name, state, rules string, env ...string) {
			out = append(out, iaProg{id: iachat.PrefixPlan + id, name: name,
				notices: []string{"Responde pelo Claude Code deste PC, já logado na sua conta, sem chave de API.", "Gasta a cota da sua assinatura do Claude.", iaToolsNotice},
				command: func(model, effort string) (iachat.Command, error) {
					dir, err := iaEmptyDir()
					c := iachat.Command{Path: exe, Dir: dir, Env: iaCleanEnv(append(iachat.ClaudeEnv(), env...)...)}
					if model == "" || err != nil { // só a pergunta de quem é a conta
						c.Args = iachat.ClaudeArgs("", "", "", true)
						return c, err
					}
					mcp, perms := iaClaudeTools(state, rules)
					set, err := json.Marshal(map[string]any{"permissions": perms})
					if err != nil {
						return c, err
					}
					c.Args = append(iachat.ClaudeArgs(model, effort, mcp, true), "--settings", string(set))
					iaPonte(&c)
					return c, nil
				}})
		}
		// sem CLAUDE_CONFIG_DIR: com ela, mesmo apontando para ~/.claude, o programa procura o login em outro lugar
		add("claude", "Claude (sua conta)", filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude"))
		for _, p := range aaClaudeProfiles(home, "") {
			if !p.Default && aaExists(filepath.Join(p.Dir, ".credentials.json")) {
				name := strings.TrimPrefix(p.Profile, "claude-")
				add("claude-"+iaShort(p.Profile), "Claude (sua conta, "+name+")", filepath.Join(p.Dir, ".claude.json"), p.Dir, "CLAUDE_CONFIG_DIR="+p.Dir)
			}
		}
	}
	if exe := iaCodexExe(); exe != "" {
		add := func(id, name, root string) {
			notes := []string{"Responde pelo Codex deste PC, já logado na sua conta do ChatGPT, sem chave de API.", "Gasta a cota do Codex na sua assinatura do ChatGPT.", iaToolsNotice}
			if aaExists(filepath.Join(root, "AGENTS.md")) || aaExists(filepath.Join(root, "AGENTS.override.md")) {
				notes = append(notes, "O Codex sempre envia junto as suas instruções pessoais dele (AGENTS.md).")
			}
			out = append(out, iaProg{id: iachat.PrefixPlan + id, name: name, codex: true, notices: notes,
				command: func(model, _ string) (iachat.Command, error) {
					dir, err := iaEmptyDir()
					c := iachat.Command{Path: exe, Args: iachat.CodexArgs(), Env: iaCleanEnv("CODEX_HOME=" + root), Dir: dir}
					if model != "" && err == nil {
						iaPonte(&c)
					}
					return c, err
				}})
		}
		def := filepath.Join(home, ".codex")
		if aaExists(def) {
			add("codex", "ChatGPT (sua conta)", def)
		}
		more, _ := filepath.Glob(filepath.Join(home, ".codex-*"))
		sort.Strings(more)
		for _, d := range more {
			if aaExists(filepath.Join(d, "auth.json")) {
				b := strings.TrimPrefix(filepath.Base(d), ".codex-")
				add("codex-"+iaShort(b), "ChatGPT (sua conta, "+b+")", d)
			}
		}
	}
	return out
}

func iaShort(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

// ---------------------------------------------------------------- provedores do Claude Studio

// iaStudioSources: cada provedor cadastrado, pelo mesmo Claude Code, numa pasta de configuração só da
// conversa: sem o login da pessoa e sem o perfil dos terminais.
func iaStudioSources() []iachat.Source {
	exe := caClaudePath()
	d, err := cst.load()
	if err != nil || exe == "" || len(d.Providers) == 0 {
		return nil
	}
	cfg, _ := rtrLoad() // ilegível: só faltam os modelos escolhidos no Router
	lists := rtrLoadLists()
	var out []iachat.Source
	for _, p := range d.Providers {
		host := cstHost(p.BaseURL)
		company := p.Name
		if !strings.EqualFold(p.Name, host) {
			company += " (" + host + ")"
		}
		s := iachat.Source{ID: iachat.PrefixKey + p.ID, Name: p.Name, Company: company, Kind: iachat.KindKey, Program: "claude",
			Privacy: iaSite(p.BaseURL), SiteOnly: true, Spend: strings.TrimPrefix(iaSite(p.BaseURL), "https://"), Why: iaStudioWhy(p),
			Uses:   "Usa a chave que você guardou no Claude Studio e gasta o seu saldo ou plano lá. Não entra no limite em dólares.",
			Models: iaStudioModels(p, &cfg, lists[p.ID])}
		s.Notices = []string{"Responde pelo Claude Code deste PC, com a chave que você guardou no Claude Studio.", "Gasta o seu saldo ou plano em " + p.Name + "."}
		s.Notices = append(s.Notices, strings.Replace(iaToolsNotice, "pesquisar na", "ler páginas da", 1))
		if c := cstServerOf(p.BaseURL); c != nil && c.Privacy != "" {
			s.Notices = append(s.Notices, c.Privacy)
		} else {
			s.Notices = append(s.Notices, "O Beth Studio não conferiu como esta empresa guarda ou usa o texto: veja no site dela.")
		}
		s.Command = func(m iachat.Model) (iachat.Command, error) { return iaStudioCommand(exe, p, m) }
		out = append(out, s)
	}
	return out
}

func iaStudioWhy(p cstProvider) string {
	switch {
	case p.openai():
		return "Só funciona pelo Router do Claude Studio; ainda não dá para usar aqui."
	case iaNoHelper(p):
		return "Sem chave guardada neste PC."
	case p.Test != nil && !p.Test.OK && p.Test.Code == "sem_credito":
		return "Sem crédito no último teste. Quando resolver, teste de novo no PC, em Claude Studio."
	case p.Test != nil && !p.Test.OK && (p.Test.Code == "recusada" || p.Test.Code == "formato"):
		return "Não funcionou no último teste. Veja no PC, em Claude Studio."
	}
	return ""
}

// iaSide: o lado em que o Studio roda.
func iaSide() cstSide {
	if runtime.GOOS == "windows" {
		return cstSide{ID: "windows", Kind: "windows"}
	}
	return cstSide{ID: "local", Kind: "local"}
}

func iaNoHelper(p cstProvider) bool { _, err := iaHelper(p); return err != nil }

// iaHelper: o comando com que o Claude pega a chave no cofre. A chave não passa por aqui.
func iaHelper(p cstProvider) (string, error) {
	if runtime.GOOS == "windows" || cstKey(p.ID) == "" {
		return cstHelperFor(p, iaSide())
	}
	tool := ponteToolPath()
	if tool == "" {
		return "", errors.New("não achei o programa auxiliar ao lado do Studio")
	}
	return shSingleQuote(tool) + " " + cstKeyFlag + " " + p.ID, nil
}

// iaSite: o site da empresa pelo endereço da API. É para a pessoa achar a política dela; o Studio não a leu.
func iaSite(base string) string {
	h := cstHost(base)
	name, _, err := net.SplitHostPort(h)
	if err != nil {
		name = h
	}
	part := strings.Split(name, ".")
	if net.ParseIP(name) != nil || len(part) < 2 {
		return base
	}
	n := 2
	if l := len(part); l > 2 && len(part[l-1]) == 2 && len(part[l-2]) <= 3 { // .com.br, .co.uk
		n = 3
	}
	return "https://" + strings.Join(part[len(part)-n:], ".")
}

// iaStudioModels: primeiro os do cadastro, depois os que a pessoa marcou no Router, os sugeridos e o resto do
// que o provedor publica.
func iaStudioModels(p cstProvider, cfg *rtrCfg, l rtrList) []iachat.Model {
	var out []iachat.Model
	seen := map[string]bool{}
	add := func(id string, extra bool) {
		key := strings.ToLower(rtrBare(id))
		if key == "" || seen[key] || !cstModelRe.MatchString(id) || l.unfit(id) != "" {
			return
		}
		seen[key] = true
		name := ""
		for _, m := range l.Models {
			if rtrSame(m.ID, id) {
				name = m.Name
			}
		}
		if name == "" {
			name = rtrLabel(id)
		}
		out = append(out, iachat.Model{ID: id, Name: name, Extra: extra})
	}
	for _, n := range p.names() {
		add(n, false)
	}
	for _, m := range cfg.visible() {
		for _, r := range m.Routes {
			if r.Provider == p.ID && !r.Off {
				add(r.Model, false)
			}
		}
	}
	if c := cstCatalogOf(p); c != nil {
		for _, n := range c.Suggestions {
			if _, ok := rtrHas(p, l, n); ok {
				add(n, false)
			}
		}
	}
	for _, m := range l.Models {
		add(m.ID, len(l.Models) > iaListAll)
	}
	iaTwins(out)
	return out
}

// iaTwins: dois modelos com o mesmo nome na tela ganham o id, para a pessoa saber qual é qual.
func iaTwins(ms []iachat.Model) {
	n := map[string]int{}
	for _, m := range ms {
		n[strings.ToLower(m.Name)]++
	}
	for i := range ms {
		if n[strings.ToLower(ms[i].Name)] > 1 && ms[i].Name != ms[i].ID {
			ms[i].Name += " · " + ms[i].ID
		}
	}
}

// iaStudioCommand: as mesmas configurações que o Studio põe no perfil ao trocar de provedor (cstApply), num
// arquivo só deste provedor e deste modelo.
func iaStudioCommand(exe string, p cstProvider, m iachat.Model) (iachat.Command, error) {
	var c iachat.Command
	helper, err := iaHelper(p)
	if err != nil {
		return c, err
	}
	own := false
	for _, n := range p.names() {
		own = own || n == m.ID
	}
	use := cstModels{Main: m.ID}
	if own {
		use.Context, use.Output = p.Context, p.Output
	} else {
		for _, x := range rtrLoadLists()[p.ID].Models {
			if rtrSame(x.ID, m.ID) {
				use.Context = x.Context
			}
		}
	}
	p.cstModels, p.Picker = use, nil
	set, err := cstApply(nil, p, helper)
	if err != nil {
		return c, err
	}
	cfg, err := cstReadCfg(set)
	if err != nil {
		return c, err
	}
	mcp, perms := iaClaudeTools(filepath.Join(iaHome(), ".claude.json"), filepath.Join(iaHome(), ".claude"))
	if set, err = iaWithRules(set, perms); err != nil {
		return c, err
	}
	file := iaProgPath(p.ID + "-" + iaShort(m.ID) + ".json")
	home := iaProgPath("claude")
	dir, err := iaEmptyDir()
	if err == nil {
		err = os.MkdirAll(home, 0o700)
	}
	if err == nil { // 0600: um comando de chave importado pode ter a chave escrita dentro
		err = writeDurablePerm(file, set, 0o600)
	}
	if err != nil {
		return c, errors.New("não foi possível preparar a pasta da conversa")
	}
	c = iachat.Command{Path: exe, Args: append(iachat.ClaudeArgs(cfg.Main, "", mcp, cstHost(p.BaseURL) == "api.anthropic.com"), "--settings", file), Dir: dir, Env: iaCleanEnv(append(iachat.ClaudeEnv(), "CLAUDE_CONFIG_DIR="+home)...)}
	iaPonte(&c)
	return c, nil
}

// iaWithRules põe as permissões nas configurações do provedor.
func iaWithRules(set []byte, perms map[string]any) ([]byte, error) {
	var v map[string]json.RawMessage
	err := json.Unmarshal(set, &v)
	if err == nil {
		if v["permissions"], err = json.Marshal(perms); err == nil {
			return json.Marshal(v)
		}
	}
	return nil, err
}

// iaCleanProg apaga as configurações que sobraram da última vez.
func iaCleanProg() {
	old, _ := filepath.Glob(iaProgPath("p*.json*"))
	for _, f := range old {
		_ = os.Remove(f)
	}
}
