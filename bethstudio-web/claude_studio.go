package main

// claude_studio.go — "Claude Studio": os provedores de API de um Claude Code de pasta
// própria (~/.claude-silk ou, sem ela, ~/.claude-studio). O Claude padrão (~/.claude)
// nunca é tocado: a trava fica em claude_studio_profile.go.
//
// Trocar regrava só as chaves do provedor no settings.json do perfil. O Claude Code relê o
// arquivo sozinho: a próxima pergunta da sessão aberta já vai ao provedor novo, com o
// histórico (testado no 2.1.358). O que ele só lê no início é `model`.
//
// Chaves: ficam no cofre (secrets_store.go). O Claude as recebe por apiKeyHelper: no Windows,
// `bethstudio-tool.exe claude-studio-key <id>`; no WSL, Mac e Linux, `cat` de um arquivo 0600
// dentro da pasta do perfil. Nunca voltam para a interface nem vão para log ou erro.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"bethstudio-web/internal/openaibridge"
)

const (
	cstFile    = "claude-studio.json"
	cstKeyFlag = "claude-studio-key"
	cstMaxProv = 40
)

var (
	cstIDRe    = regexp.MustCompile(`^p[0-9a-f]{12}$`)
	cstModelRe = regexp.MustCompile(`^[A-Za-z0-9~@][A-Za-z0-9._/:@~\[\]-]{0,119}$`)
)

// cstModels: os modelos de um provedor. Vazio = usa o principal (Small = o Haiku).
type cstModels struct {
	Main    string `json:"main"`
	Opus    string `json:"opus,omitempty"`
	Sonnet  string `json:"sonnet,omitempty"`
	Haiku   string `json:"haiku,omitempty"`
	Fable   string `json:"fable,omitempty"`
	Small   string `json:"small,omitempty"`
	Context int    `json:"context,omitempty"` // tokens; 0 = o Claude decide
	Output  int    `json:"output,omitempty"`
	// Compact: com quantos tokens o Claude resume a conversa sozinho; 0 = o padrão dele
	// (claude_studio_compact.go)
	Compact int `json:"compact,omitempty"`
}

func (m cstModels) full() cstModels {
	or := func(v *string, d string) {
		if *v == "" {
			*v = d
		}
	}
	or(&m.Opus, m.Main)
	or(&m.Sonnet, m.Main)
	or(&m.Haiku, m.Main)
	or(&m.Fable, m.Opus)
	or(&m.Small, m.Haiku)
	m.Compact = cstCompactFor(m.Compact, m.Context)
	return m
}

// names: os modelos sem repetir, o principal primeiro.
func (m cstModels) names() []string {
	m = m.full()
	var out []string
	seen := map[string]bool{"": true}
	for _, n := range []string{m.Main, m.Opus, m.Sonnet, m.Haiku, m.Fable, m.Small} {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// cstTest: o resultado do último teste.
type cstTest struct {
	OK   bool   `json:"ok"`
	Code string `json:"code"`
	Msg  string `json:"msg"`
	At   int64  `json:"at"`
}

type cstProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Catalog string `json:"catalog,omitempty"`
	BaseURL string `json:"base_url"`
	// API: o formato que ele fala: vazio = Anthropic, "openai" = Responses, "openai-chat" = Chat
	// Completions. Os dois últimos, só pelo Router (claude_router_openai.go).
	API string `json:"api,omitempty"`
	// Reasons: o modelo raciocina? vazio = pelo nome, "yes", "no". Só com a API da OpenAI.
	Reasons string `json:"reasons,omitempty"`
	cstModels
	// KeyRev muda a cada chave digitada: vai no comando do apiKeyHelper, para o Claude
	// aberto não usar a chave antiga que ele guarda por alguns minutos.
	KeyRev int `json:"key_rev,omitempty"`
	// Helpers: o apiKeyHelper que o perfil já tinha, por lado (provedor importado). Pode ter
	// a chave escrita dentro: não sai deste arquivo.
	Helpers map[string]string `json:"helpers,omitempty"`
	// Picker: a lista do /model que o perfil já tinha (importado).
	Picker json.RawMessage `json:"picker,omitempty"`
	// KeySides: os lados que têm o arquivo da chave.
	KeySides []string `json:"key_sides,omitempty"`
	Test     *cstTest `json:"test,omitempty"`
	// CompactSeen: o Compact deste cadastro já é escolha da pessoa, ou já passou por cstMigrateCompact
	CompactSeen bool `json:"compact_seen,omitempty"`
}

type cstStoreData struct {
	Providers []cstProvider `json:"providers"`
	// Uses: as trocas, para dizer de qual provedor foi cada resposta (claude_studio_usage.go).
	Uses []cstUseMark `json:"uses,omitempty"`
}

// cstCatalogItem: um provedor pronto. Os modelos e o contexto vêm das páginas oficiais ou do
// /v1/models de cada um (28/12/2026); o que não se confirmou fica vazio.
type cstCatalogItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	BaseURL     string   `json:"base_url"`
	Suggestions []string `json:"suggestions,omitempty"`
	KeyHint     string   `json:"key_hint,omitempty"`
	Note        string   `json:"note,omitempty"`
	Privacy     string   `json:"privacy,omitempty"`
	// API: como em cstProvider. Com um valor, este servidor só é atendido assim, e a tela não pergunta
	API string `json:"api,omitempty"`
	cstModels
	balance []string // "POST https://…" quando o servidor não aceita GET
	// noToolSearch: recusa os blocos "tool_reference" da busca de ferramentas do Claude Code
	// (erro 400; Compute Cheap, visto em 29/12/2026, e NanoGPT, em 30/12)
	noToolSearch bool
	// fixedThinking: não entende o raciocínio "adaptive" do Claude Code e responde sem raciocinar;
	// só liga com "enabled" e budget_tokens (Compute Cheap, 29/12/2026: docs/features)
	fixedThinking bool
	// header: "nome: valor" que este servidor precisa receber em todo pedido
	header string
	// details: a lista pública com o tipo e os limites de cada modelo, quando a outra não os traz
	details string
	// listPrefix: a lista de modelos põe isto antes do nome que a documentação manda usar
	listPrefix string
	// known: o que a lista de modelos não diz e a documentação diz. ID é o começo do nome.
	known []rtrListed
	// server: as regras próprias dele na API da OpenAI
	server openaibridge.Server
	// panel: a API em que ele publica o uso da conta (claude_studio_spend.go); nil = não publica
	panel *cstPanel
}

var cstCatalog = []cstCatalogItem{
	{ID: "silk", Name: "Silk", BaseURL: "https://api.silkcompute.com", KeyHint: "sk-…",
		cstModels:   cstModels{Main: "deepseek-v4.1-flash-1214-uncensored", Opus: "kimi-k3.1-pro-uncensored", Fable: "kimi-k3.1-pro-uncensored", Haiku: "qwen4-35b-a3b-uncensored", Context: 1048576, Output: 32000},
		Suggestions: []string{"deepseek-v4.1-flash-1214-uncensored", "kimi-k3.1-pro-uncensored", "glm-5.4-uncensored", "glm-5.3-flash-uncensored", "qwen4-35b-a3b-uncensored", "hy4-uncensored"},
		balance:     []string{"https://api.silkcompute.com/v1/balance"}},
	{ID: "malibu", Name: "Malibu", BaseURL: "https://api.malibu.tech", KeyHint: "mp_…",
		cstModels:   cstModels{Main: "deepseek-v4.1-flash-1214", Context: 1048576},
		Suggestions: []string{"deepseek-v4.1-flash-1214", "deepseek-v4.1-flash", "glm-5.4", "kimi-k3.1-pro"},
		Privacy:     "Parte das rotas roda em máquinas da comunidade, e o dono da máquina pode ver o conteúdo. Não mande dados confidenciais por elas.",
		balance:     []string{"https://api.malibu.tech/v1/balance"}},
	{ID: "opencheap", Name: "OpenCheap", BaseURL: "https://api.opencheap.si",
		cstModels:   cstModels{Main: "deepseek-v4.1-flash-1214", Context: 1048576},
		Suggestions: []string{"deepseek-v4.1-flash-1214", "glm-5.4", "kimi-k3.1-pro", "claude-sonnet-5.6", "claude-opus-5.6", "claude-haiku-5.5"},
		Privacy:     "A política deles pede para não mandar dados pessoais ou confidenciais. Parte dos pedidos vai a vendedores independentes.",
		balance:     []string{"https://app.opencheap.si/v1/balance", "https://app.opencheap.si/api/v1/balance"},
		panel: &cstPanel{api: "https://app.opencheap.si/api/v1", site: "https://opencheap.si/overview", keysURL: "https://opencheap.si/keys", keyWhere: "API keys › Agents",
			keyStart: "kl_rs_", modelKey: "kl_live_"}},
	{ID: "nano-gpt", Name: "NanoGPT", BaseURL: "https://api.nano-gpt.com/api",
		cstModels:   cstModels{Main: "arnict/deepseek-v4.1-flash-1214-uncensored", Context: 1048576},
		Suggestions: []string{"arnict/deepseek-v4.1-flash-1214-uncensored", "deepseek/deepseek-v4.1-flash-1214", "z-ai/glm-5.4-uncensored"},
		Note:        "Pré-pago. Um modelo sem censura com \"deepseek/\" no começo do nome pode ir a rotas sem desconto de cache, que saem bem mais caras; o \"arnict/\" tem uma rota só.",
		balance:     []string{"POST https://api.nano-gpt.com/api/check-balance"}, details: "https://api.nano-gpt.com/api/v1/models?detailed=true", noToolSearch: true},
	{ID: "compute-cheap", Name: "Compute Cheap", BaseURL: "https://inference.compute.cheap/anthropic", KeyHint: "cck_…",
		cstModels:   cstModels{Main: "deepseek-v4.1-flash-1214-uncensored", Context: 1048576, Compact: cstCompactCheap},
		Suggestions: []string{"deepseek-v4.1-flash-1214-uncensored", "kimi-k3.1-pro", "glm-5.3"},
		Note:        "Pré-pago. As imagens da conversa são ignoradas: o modelo só lê texto. Kimi K3.1 Pro e GLM 5.3 só funcionam depois de pedir acesso no site deles.",
		balance:     []string{"https://inference.compute.cheap/v1/me/usage?limit=1"}, noToolSearch: true, fixedThinking: true,
		// o modelo só lê texto: sem isto, uma imagem no histórico faz recusar a conversa toda
		header: "x-compute-cheap-require-media: false"},
	{ID: "opencode-go", Name: "OpenCode Go", BaseURL: "https://opencode.ai/inference/go/anthropic",
		cstModels:   cstModels{Main: "qwen3.8-max", Haiku: "qwen3.8-flash", Context: 1000000},
		Suggestions: []string{"qwen3.8-max", "qwen4-max", "minimax-m3", "minimax-m4", "qwen3.8-flash", "claude-haiku-5-5"},
		Note:        "Precisa da assinatura Go. A documentação diz que todos os modelos de texto atendem no formato do Claude; o Studio ainda não conferiu cada um.",
		balance:     []string{aaOpencodeURL}, details: "https://opencode.ai/inference/go/v1/models"},
	{ID: "opencode-zen", Name: "OpenCode Zen", BaseURL: "https://opencode.ai/inference/anthropic",
		cstModels:   cstModels{Main: "claude-sonnet-5-6", Opus: "claude-opus-5-6", Haiku: "claude-haiku-5-5", Fable: "claude-fable-5-2", Context: 1000000},
		Suggestions: []string{"claude-sonnet-5-6", "claude-opus-5-6", "claude-fable-5-2", "claude-haiku-5-5", "qwen3.8-flash"},
		Note:        "Pago por uso. Os modelos gratuitos do Zen só funcionam dentro do OpenCode.",
		details:     "https://opencode.ai/inference/v1/models"},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/anthropic", KeyHint: "sk-…",
		cstModels:   cstModels{Main: "deepseek-flash[1m]", Haiku: "deepseek-flash", Context: 1000000},
		Suggestions: []string{"deepseek-flash[1m]", "deepseek-flash", "deepseek-v4-pro"},
		balance:     []string{"https://api.deepseek.com/user/balance"}},
	{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api", KeyHint: "sk-or-…",
		cstModels:   cstModels{Main: "~anthropic/claude-sonnet-latest[1m]", Opus: "~anthropic/claude-opus-latest[1m]", Haiku: "~anthropic/claude-haiku-latest"},
		Suggestions: []string{"~anthropic/claude-sonnet-latest[1m]", "~anthropic/claude-opus-latest[1m]", "~anthropic/claude-haiku-latest"},
		balance:     []string{"https://openrouter.ai/api/v1/key"}},
	{ID: "zai", Name: "Z.ai", BaseURL: "https://api.z.ai/api/anthropic",
		cstModels:   cstModels{Main: "glm-5.4[1m]", Haiku: "glm-5.3-flash[1m]", Context: 1000000},
		Suggestions: []string{"glm-5.4[1m]", "glm-5.3-flash[1m]"}},
	{ID: "kimi", Name: "Kimi", BaseURL: "https://api.moonshot.ai/anthropic", KeyHint: "sk-…",
		cstModels:   cstModels{Main: "kimi-k3[1m]", Context: 1000000},
		Suggestions: []string{"kimi-k3[1m]", "kimi-k3.1-pro"},
		balance:     []string{"https://api.moonshot.ai/v1/users/me/balance"}},
	// docs.subq.ai, 30/12/2026. Sem saldo: não há endereço documentado para isso
	{ID: "subq", Name: "SubQ", BaseURL: "https://api.subq.ai", KeyHint: "sk-…", API: cstAPIResponses, server: openaibridge.ServerSubQ,
		cstModels:   cstModels{Main: "subq-savant-1.5", Context: 4000000},
		Suggestions: []string{"subq-savant-1.5", "subq-savant-1.4", "subq-savant-latest"},
		Note:        "Contexto de 4 milhões de tokens. Pago por uso ou por plano. O modelo sempre raciocina antes de responder, então o primeiro texto pode demorar.",
		known:       []rtrListed{{ID: "subq-savant", Context: 4000000}, {ID: "subq-snap", Unfit: rtrKinds["decision"]}}},
	// jatevo.ai/app/start (aba Claude Code), /v1/models, /privacy e /terms, 30/12/2026. Sem saldo: nenhum
	// endereço documentado, e /v1/balance, /v1/credits e /v1/usage dão 404. Eles não dizem se aceitam a
	// busca de ferramentas: fica fora por precaução, até um teste com chave
	{ID: "jatevo", Name: "Jatevo", BaseURL: "https://jatevo.ai",
		cstModels:    cstModels{Main: "deepseek-v4.1-flash-1214", Context: 1048576},
		Suggestions:  []string{"deepseek-v4.1-flash-1214", "deepseek-v4.1-flash-1214-thinking"},
		Note:         "Pré-pago. O \"deepseek-v4.1-flash-1214\" responde sem raciocinar; o que termina em \"-thinking\" raciocina antes, com o mesmo preço por token.",
		Privacy:      "A política deles diz que não guardam o texto das conversas, mas os pedidos vão a outras empresas, que seguem as próprias regras e podem guardar. Não mande dados confidenciais.",
		noToolSearch: true},
	// coralbricks.ai: /docs.md, /docs/claude-code, /content/pricing.md, /privacy e /v1/models, 31/12/2026.
	// A lista lida sem chave traz "coralbricks/" antes de cada nome; a documentação usa os nomes sem isso.
	// Eles não dizem se aceitam a busca de ferramentas (fora por precaução) nem o raciocínio "adaptive":
	// só "enabled" está documentado. fixedThinking só depois de um teste com chave
	{ID: "coralbricks", Name: "Coral Bricks", BaseURL: "https://inference.coralbricks.ai", KeyHint: "cb_…",
		cstModels:   cstModels{Main: "deepseek-v4.1-flash-value", Context: 1048576},
		Suggestions: []string{"deepseek-v4.1-flash-value", "deepseek-v4.1-flash", "deepseek-v4.1-flash-fast", "deepseek-v4.1-flash-abliterated-value", "glm-5.4-value"},
		Note:        "Pré-pago. O final do nome diz o preço e a velocidade: \"-value\" é o mais barato, mas pode esperar até 2 minutos ou recusar quando estão cheios; sem final é o padrão; \"-fast\" é o mais rápido e o mais caro. \"abliterated\" é sem censura.",
		Privacy:     "Por padrão eles guardam as conversas por até 30 dias, e dizem que não treinam modelos com elas. Para não guardarem, o dono da conta liga Zero Data Retention no site deles.",
		balance:     []string{"https://inference.coralbricks.ai/v1/quota"}, listPrefix: "coralbricks/", noToolSearch: true},
}

// cstServerOf: o item do catálogo que é deste servidor, também num provedor cadastrado à mão.
func cstServerOf(base string) *cstCatalogItem {
	for i := range cstCatalog {
		if cstHost(cstCatalog[i].BaseURL) == cstHost(base) {
			return &cstCatalog[i]
		}
	}
	return nil
}

func cstHost(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(p.Host)
}

// cstCatalogOf: o item do catálogo, só enquanto o endereço for do mesmo servidor.
func cstCatalogOf(p cstProvider) *cstCatalogItem {
	for i := range cstCatalog {
		if c := &cstCatalog[i]; c.ID == p.Catalog && cstHost(c.BaseURL) == cstHost(p.BaseURL) {
			return c
		}
	}
	return nil
}

// cstCleanURL: o endereço base, sem o /v1/messages que o Claude põe sozinho.
func cstCleanURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || len(s) > 300 || strings.ContainsAny(s, " \t\r\n\"'`\\") {
		return "", errors.New("endereço inválido: use algo como https://api.exemplo.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("o endereço não pode levar usuário, senha nem parâmetros")
	}
	h := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "::1")) {
		return "", errors.New("use https:// (http só para um servidor neste computador)")
	}
	out := strings.TrimRight(s, "/")
	for _, suf := range []string{"/v1/messages", "/v1"} {
		out = strings.TrimSuffix(out, suf)
	}
	return strings.TrimRight(out, "/"), nil
}

func cstClean(p *cstProvider) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 40 || strings.ContainsAny(p.Name, "\r\n\x00") {
		return errors.New("dê um nome de 1 a 40 caracteres")
	}
	u, err := cstCleanURL(p.BaseURL)
	if err != nil {
		return err
	}
	p.BaseURL = u
	if !containsStr([]string{"", cstAPIResponses, cstAPIChat}, p.API) {
		return errors.New("tipo de API desconhecido")
	}
	if c := cstServerOf(p.BaseURL); c != nil && c.API != "" {
		p.API, p.Reasons = c.API, ""
	}
	if !p.openai() {
		p.Reasons = ""
	}
	if !containsStr([]string{"", "yes", "no"}, p.Reasons) {
		return errors.New("em O modelo raciocina, escolha automático, sim ou não")
	}
	for _, m := range []*string{&p.Main, &p.Opus, &p.Sonnet, &p.Haiku, &p.Fable, &p.Small} {
		if *m = strings.TrimSpace(*m); *m != "" && !cstModelRe.MatchString(*m) {
			return errors.New("nome de modelo inválido: use o nome exato que o provedor publica")
		}
	}
	if p.Main == "" {
		return errors.New("escreva o modelo principal")
	}
	if p.Context != 0 && (p.Context < 1000 || p.Context > 20_000_000) {
		return errors.New("contexto inválido: use o número de tokens (ex.: 200000) ou deixe em branco")
	}
	if p.Output != 0 && (p.Output < 256 || p.Output > 2_000_000) {
		return errors.New("limite de resposta inválido: use o número de tokens ou deixe em branco")
	}
	return cstCompactOK(p.Compact, p.Context)
}

// --- cadastro ---------------------------------------------------------------------

type cstStore struct {
	mu sync.Mutex // cadastro
	op sync.Mutex // uma operação que grava no perfil por vez
}

var cst cstStore

func cstPath() string { return filepath.Join(dataDir(), cstFile) }

func cstUsable(b []byte) bool {
	var d cstStoreData
	return json.Unmarshal(stripBOM(b), &d) == nil
}

func (c *cstStore) loadLocked() (cstStoreData, error) {
	var d cstStoreData
	b, err := os.ReadFile(cstPath())
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, errors.New("não consegui ler o cadastro de provedores")
	}
	if !cstUsable(b) {
		good, ok := recoverOrKeep(cstPath(), errors.New("JSON inválido"), cstUsable)
		if !ok {
			return d, errors.New(cstFile + " está ilegível; ele não será sobrescrito")
		}
		b = good
	}
	_ = json.Unmarshal(stripBOM(b), &d)
	return d, nil
}

func (c *cstStore) load() (cstStoreData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loadLocked()
}

// change altera o cadastro e grava (0600: um apiKeyHelper importado pode ter a chave).
func (c *cstStore) change(f func(*cstStoreData) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, err := c.loadLocked()
	if err != nil {
		return err
	}
	if err := f(&d); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(cstPath()); err == nil && cstUsable(old) {
		_ = writeDurablePerm(cstPath()+".bak", old, 0o600)
	}
	return writeDurablePerm(cstPath(), append(b, '\n'), 0o600)
}

func (d *cstStoreData) find(id string) *cstProvider {
	for i := range d.Providers {
		if d.Providers[i].ID == id {
			return &d.Providers[i]
		}
	}
	return nil
}

func (c *cstStore) provider(id string) (cstProvider, error) {
	d, err := c.load()
	if err != nil {
		return cstProvider{}, err
	}
	if p := d.find(id); p != nil {
		return *p, nil
	}
	return cstProvider{}, errors.New("esse provedor não existe mais")
}

func cstVaultKey(id string) string { return "claude-studio:" + id }

func cstKey(id string) string {
	k, _ := secrets.get(cstVaultKey(id), nil)
	return k
}

func cstKeyOK(k string) error {
	if len(k) < 4 || len(k) > 4096 {
		return errors.New("chave inválida")
	}
	for _, r := range k {
		if r <= ' ' || r > '~' { // o Claude recusa o que não for uma palavra ASCII
			return errors.New("chave inválida: ela tem espaço ou caractere estranho")
		}
	}
	return nil
}

var errCstOtherHost = errors.New("o endereço mudou de servidor: digite a chave desse servidor")

// cstSave cria ou altera um provedor. key "" = manter a que existe.
func cstSave(in cstProvider, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key != "" {
		if err := cstKeyOK(key); err != nil {
			return "", err
		}
	}
	if err := cstClean(&in); err != nil {
		return "", err
	}
	isNew := in.ID == ""
	if isNew {
		in.ID = "p" + randomToken()[:12]
	}
	if !cstIDRe.MatchString(in.ID) {
		return "", errors.New("provedor inválido")
	}
	if in.openai() && !isNew {
		if p, err := cst.provider(in.ID); err == nil && !p.openai() {
			if !cst.op.TryLock() { // nenhum perfil pode passar a usá-lo enquanto isto é conferido
				return "", errors.New("já há uma troca em andamento")
			}
			defer cst.op.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := cstNotDirect(ctx, in.ID); err != nil {
				return "", err
			}
		}
	}
	other := false // outra API ou outro servidor: a lista de modelos guardada não vale
	err := cst.change(func(d *cstStoreData) error {
		p := d.find(in.ID)
		switch {
		case p == nil && !isNew:
			return errors.New("esse provedor não existe mais")
		case p == nil:
			if len(d.Providers) >= cstMaxProv {
				return fmt.Errorf("no máximo %d provedores", cstMaxProv)
			}
			d.Providers = append(d.Providers, cstProvider{ID: in.ID, Catalog: in.Catalog})
			p = &d.Providers[len(d.Providers)-1]
		case cstHost(p.BaseURL) != cstHost(in.BaseURL) && key == "":
			// a chave de um servidor nunca vai para outro sem a pessoa digitá-la
			if len(p.Helpers) > 0 || cstKey(p.ID) != "" {
				return errCstOtherHost
			}
		}
		if cstHost(p.BaseURL) != cstHost(in.BaseURL) { // a do painel era do servidor antigo
			if err := cstPanelForget(p.ID); err != nil {
				return err
			}
			cstSpendForget(p.ID)
		}
		newAPI := p.API != in.API
		other = newAPI || cstHost(p.BaseURL) != cstHost(in.BaseURL)
		if same := p.sameModels(in.cstModels); p.BaseURL != in.BaseURL || !same || newAPI || p.Reasons != in.Reasons {
			p.Test = nil
			if !same {
				p.Picker = nil
			}
		}
		if key != "" {
			if err := secrets.set(cstVaultKey(p.ID), key); err != nil {
				return err
			}
			p.KeyRev++
			p.Test = nil
			if cstHost(p.BaseURL) != cstHost(in.BaseURL) {
				p.Helpers = nil
			}
		}
		p.Name, p.BaseURL, p.cstModels, p.CompactSeen = in.Name, in.BaseURL, in.cstModels, true
		p.API, p.Reasons = in.API, in.Reasons
		return nil
	})
	if err == nil && other {
		rtrForgetList(in.ID) // o que o Router aprendeu dele cai pela marca (markOf)
	}
	return in.ID, err
}

// cstImport: o que o perfil usa hoje vira um provedor cadastrado, com o apiKeyHelper dele.
// Devolve o id do provedor em uso ("" = o perfil não aponta para nenhum endereço).
func cstImport(side string, cfg cstCfg) (string, error) {
	if cfg.router() { // o Beth Studio Router não é um provedor
		return "", nil
	}
	if m := cstOurHelperRe.FindStringSubmatch(cfg.Helper); m != nil {
		d, err := cst.load()
		if err != nil {
			return "", err
		}
		if d.find(m[1]) != nil {
			return m[1], nil
		}
		return "", nil // provedor apagado do cadastro
	}
	base, err := cstCleanURL(cfg.BaseURL)
	if err != nil || cfg.BaseURL == "" {
		return "", nil
	}
	d, err := cst.load()
	if err != nil {
		return "", err
	}
	// um perfil só fala o formato da Anthropic
	same := func(p *cstProvider) bool { return !p.openai() && p.BaseURL == base && p.full().sameModels(cfg.full()) }
	for i := range d.Providers {
		p := &d.Providers[i]
		if same(p) && (cfg.Helper != "" && p.Helpers[side] == cfg.Helper ||
			cfg.Helper == "" && (cfg.InlineKey == "" || cstKey(p.ID) == cfg.InlineKey)) {
			return p.ID, nil
		}
	}
	var id string
	err = cst.change(func(d *cstStoreData) error {
		for i := range d.Providers {
			p := &d.Providers[i]
			// o mesmo perfil do outro lado: um provedor só, com o comando de cada lado
			if cfg.Helper != "" && len(p.Helpers) > 0 && p.Helpers[side] == "" && same(p) {
				p.Helpers[side] = cfg.Helper
				id = p.ID
				return nil
			}
		}
		if len(d.Providers) >= cstMaxProv {
			return errors.New("há provedores demais no cadastro")
		}
		p := cstProvider{ID: "p" + randomToken()[:12], Name: cstHost(base), BaseURL: base, cstModels: cfg.cstModels, Picker: cfg.Picker, CompactSeen: true}
		if utf8.RuneCountInString(p.Name) > 40 {
			p.Name = string([]rune(p.Name)[:40])
		}
		for _, c := range cstCatalog {
			if c.BaseURL == base {
				p.Catalog, p.Name = c.ID, c.Name
			}
		}
		for i := range d.Providers {
			if d.Providers[i].Name == p.Name {
				p.Name = string([]rune(p.Name)[:min(30, utf8.RuneCountInString(p.Name))]) + " (perfil)"
				break
			}
		}
		if cfg.Helper != "" {
			p.Helpers = map[string]string{side: cfg.Helper}
		} else if cfg.InlineKey != "" && cstKeyOK(cfg.InlineKey) == nil {
			if err := secrets.set(cstVaultKey(p.ID), cfg.InlineKey); err != nil {
				return err
			}
			p.KeyRev = 1
		}
		d.Providers = append(d.Providers, p)
		id = p.ID
		return nil
	})
	return id, err
}

func cstNoteTest(id string, t cstTest) {
	_ = cst.change(func(d *cstStoreData) error {
		if p := d.find(id); p != nil {
			p.Test = &t
		}
		return nil
	})
}

// cstKeyMain: `bethstudio-tool.exe claude-studio-key <id> [revisão]`, o apiKeyHelper no
// Windows. Só lê o cofre (nada de recuperar ou gravar) e só escreve a chave na saída.
func cstKeyMain(args []string, out, errOut io.Writer) int {
	if len(args) < 1 || !cstIDRe.MatchString(args[0]) && args[0] != rtrID {
		fmt.Fprintln(errOut, "Beth Studio: provedor inválido")
		return 2
	}
	for i := 0; i < 5; i++ {
		if enc, err := os.ReadFile(filepath.Join(ponteDataDir(), secretsFile)); err == nil {
			if keys, err := secretsDecode(enc); err == nil {
				if k := keys[cstVaultKey(args[0])]; k != "" {
					fmt.Fprintln(out, k)
					return 0
				}
				break
			}
		}
		time.Sleep(60 * time.Millisecond) // o Studio pode estar trocando o arquivo
	}
	fmt.Fprintln(errOut, "Beth Studio: a chave deste provedor não está no cofre. Abra Configurações > Claude Studio.")
	return 1
}

// --- trocar -----------------------------------------------------------------------

// cstError: um erro com código, para a página oferecer o próximo passo.
type cstError struct{ Code, Msg string }

func (e *cstError) Error() string { return e.Msg }

// cstResolveKey: a chave para testar este provedor neste lado. ours = está no cofre.
func cstResolveKey(ctx context.Context, p cstProvider, s cstSide) (key string, ours bool, err error) {
	if k := cstKey(p.ID); k != "" {
		return k, true, nil
	}
	h := p.Helpers[s.ID]
	if h == "" {
		return "", false, &cstError{"sem_chave", "Este provedor está sem chave. Digite a chave em Editar."}
	}
	k, err := s.fs.runHelper(ctx, h)
	if err != nil || cstKeyOK(k) != nil {
		return "", false, &cstError{"nao_verificado", "Este provedor usa o comando de chave que já estava no perfil, e o Studio não conseguiu ler a chave por ele. Não deu para testar."}
	}
	return k, false, nil
}

// cstTestProvider testa cada modelo do provedor e guarda o resultado.
func cstTestProvider(ctx context.Context, p cstProvider, s cstSide) cstTest {
	key, _, err := cstResolveKey(ctx, p, s)
	if err != nil {
		t := cstTest{Code: "nao_verificado", Msg: err.Error(), At: time.Now().Unix()}
		var ce *cstError
		if errors.As(err, &ce) {
			t.Code = ce.Code
		}
		cstNoteTest(p.ID, t)
		return t
	}
	t := cstProbeAll(ctx, p, key)
	cstNoteTest(p.ID, t)
	if t.OK {
		rtrTested(ctx, p.ID)
		cstFetchBalance(ctx, p, key, true)
	}
	return t
}

// cstHelperFor: o apiKeyHelper deste provedor neste lado (sem gravar nada).
func cstHelperFor(p cstProvider, s cstSide) (string, error) {
	if cstKey(p.ID) == "" {
		if h := p.Helpers[s.ID]; h != "" {
			return h, nil
		}
		return "", &cstError{"sem_chave", "Este provedor está sem chave. Digite a chave em Editar."}
	}
	if s.Kind == "windows" {
		tool := ponteToolPath()
		if tool == "" {
			return "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
		}
		return fmt.Sprintf(`"%s" %s %s r%d`, strings.ReplaceAll(tool, `\`, "/"), cstKeyFlag, p.ID, p.KeyRev), nil
	}
	return fmt.Sprintf("cat %s #r%d", shSingleQuote(s.linuxPath(s.Profile)+"/"+cstKeyRel(p.ID)), p.KeyRev), nil
}

func cstKeyRel(id string) string { return "beth-studio/" + id + ".key" }

// cstOurHelperRe: um apiKeyHelper escrito por este arquivo; o grupo é o id do provedor.
var cstOurHelperRe = regexp.MustCompile(`(?:\b` + cstKeyFlag + ` |/beth-studio/)(p[0-9a-f]{12})\b`)

// cstUse troca o provedor do perfil de um lado. Testa antes; se falhar, nada muda.
// force: aceita um provedor importado cuja chave o Studio não consegue ler.
func cstUse(ctx context.Context, id string, s cstSide, force bool) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	if err := rtrDirectOnly(); err != nil {
		return err
	}
	p, err := cst.provider(id)
	if err != nil {
		return err
	}
	if p.openai() {
		return errCstOpenAI
	}
	if err := s.usable(); err != nil {
		return err
	}
	old, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return err
	}
	// o que está em uso entra no cadastro antes de sair do perfil
	cfg, err := cstReadCfg(old)
	if err != nil {
		return err
	}
	if _, err := cstImport(s.ID, cfg); err != nil {
		return err
	}
	if t := cstTestProvider(ctx, p, s); !t.OK && !(force && t.Code == "nao_verificado") {
		return &cstError{t.Code, t.Msg}
	}
	helper, err := cstHelperFor(p, s)
	if err != nil {
		return err
	}
	if key := cstKey(p.ID); key != "" && s.Kind != "windows" {
		if err := s.fs.write(ctx, s.Profile, cstKeyRel(p.ID), []byte(key+"\n"), nil, true); err != nil {
			return err
		}
		_ = cst.change(func(d *cstStoreData) error {
			if q := d.find(id); q != nil && !containsStr(q.KeySides, s.ID) {
				q.KeySides = append(q.KeySides, s.ID)
			}
			return nil
		})
	}
	next, err := cstApply(old, p, helper)
	if err != nil {
		return err
	}
	if err := cstCommit(ctx, s, old, next); err != nil {
		return err
	}
	cstNoteUse(s.ID, p.ID)
	eventsLog.note("studio", "CLAUDE_STUDIO troca lado=%s catalogo=%s", s.Kind, p.Catalog)
	return nil
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

const cstPrevFile = "settings.json.beth-anterior"

// cstCommit guarda a versão atual e grava a nova, se ninguém mexeu no arquivo no meio.
func cstCommit(ctx context.Context, s cstSide, old, next []byte) error {
	if string(old) == string(next) {
		return nil
	}
	// um perfil que ficou no Router não é um "anterior" para onde voltar
	if c, _ := cstReadCfg(old); len(old) > 0 && !c.router() {
		if err := s.fs.write(ctx, s.Profile, cstPrevFile, old, nil, true); err != nil {
			return err
		}
	}
	return s.fs.write(ctx, s.Profile, "settings.json", next, &old, false)
}

// cstUndo volta o provedor ao que era antes da última troca (o resto do arquivo fica).
func cstUndo(ctx context.Context, s cstSide) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	if err := rtrDirectOnly(); err != nil {
		return err
	}
	if err := s.usable(); err != nil {
		return err
	}
	prev, err := s.fs.read(s.Profile + "/" + cstPrevFile)
	if err != nil {
		return err
	}
	if len(prev) == 0 {
		return errors.New("não há configuração anterior guardada")
	}
	cur, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return err
	}
	pc, err := cstReadCfg(prev)
	if err != nil {
		return err
	}
	if m := cstOurHelperRe.FindStringSubmatch(pc.Helper); m != nil {
		if _, err := cst.provider(m[1]); err != nil {
			return errors.New("o provedor anterior foi apagado do cadastro")
		}
	}
	d, _ := cst.load() // ilegível: sem a conferência, volta assim mesmo
	if d.directOpenAI(s.ID, pc) != nil {
		return errCstOpenAI
	}
	next, err := cstRestore(cur, prev)
	if err != nil {
		return err
	}
	if err := cstCommit(ctx, s, cur, next); err != nil {
		return err
	}
	if id, _, err := cstReadSide(s); err == nil {
		cstNoteUse(s.ID, id)
	}
	eventsLog.note("studio", "CLAUDE_STUDIO voltar lado=%s", s.Kind)
	return nil
}

// cstRemove apaga um provedor que não está em uso, com a chave dele.
func cstRemove(ctx context.Context, id string, sides []cstSide) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	p, err := cst.provider(id)
	if err != nil {
		return err
	}
	for _, s := range sides {
		if !s.Running {
			if containsStr(p.KeySides, s.ID) {
				return fmt.Errorf("%s está desligado e guarda a chave deste provedor: ligue-o e tente de novo", s.Label)
			}
			continue
		}
		b, err := s.fs.read(s.Profile + "/settings.json")
		if err != nil {
			return err
		}
		cfg, err := cstReadCfg(b)
		if err != nil {
			continue
		}
		if used, _ := cstImport(s.ID, cfg); used == id {
			return fmt.Errorf("este provedor está em uso (%s). Troque para outro antes de apagar", s.Label)
		}
	}
	if err := rtrCanDrop(id, sides); err != nil {
		return err
	}
	for _, s := range sides {
		if containsStr(p.KeySides, s.ID) {
			// o arquivo da chave fica vazio
			if err := s.fs.write(ctx, s.Profile, cstKeyRel(id), nil, nil, true); err != nil {
				return err
			}
		}
	}
	if err := secrets.set(cstVaultKey(id), ""); err != nil {
		return err
	}
	if err := rtrDrop(id); err != nil {
		return err
	}
	return cst.change(func(d *cstStoreData) error {
		if err := cstPanelForget(id); err != nil {
			return err
		}
		cstSpendForget(id)
		for i := range d.Providers {
			if d.Providers[i].ID == id {
				d.Providers = append(d.Providers[:i], d.Providers[i+1:]...)
				break
			}
		}
		return nil
	})
}
