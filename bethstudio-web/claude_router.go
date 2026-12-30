package main

// claude_router.go — "Beth Studio Router": o proxy local do Claude Studio (etapa 1 de
// docs/superpowers/specs/2026-12-29-claude-studio-proxy-design.md). Aqui ficam os dados e a
// escolha do provedor, usados pelo proxy (claude_router_proxy.go) e pelo Studio.
//
// O proxy é outro processo (claude_router_run.go) e só LÊ estes arquivos; quem grava é o Studio:
//
//	claude-studio-router.json   ligado, porta, modelos e prioridade
//	claude-studio-modelos.json  o /v1/models de cada provedor, com a data
//	claude-studio.json          os provedores (claude_studio.go)
//	secrets.dat                 as chaves e o token do proxy
//
// Desligado (o padrão), nenhum arquivo é criado e nenhum processo roda.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	rtrFile      = "claude-studio-router.json"
	rtrListsFile = "claude-studio-modelos.json"
	rtrID        = "router" // no lugar do id do provedor, no perfil
	rtrName      = "Beth Studio Router"
	rtrTokenKey  = "claude-studio:" + rtrID // no cofre
	rtrMaxModels = 200
	rtrMaxRoutes = 20
)

// rtrPort: a primeira porta tentada (47920 e 47931 são da ponte). Trocável nos testes, para não
// disputar a do Router em uso neste PC.
var rtrPort = 47941

// rtrRoute: um provedor que atende um modelo, e o nome do modelo nele.
type rtrRoute struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Off      bool   `json:"off,omitempty"`
}

// rtrModel: o modelo lógico, o que a pessoa vê no /model. Routes em ordem de prioridade.
type rtrModel struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Hidden  bool       `json:"hidden,omitempty"`
	Context int        `json:"context,omitempty"`
	Output  int        `json:"output,omitempty"`
	Compact int        `json:"compact,omitempty"` // com quantos tokens o Claude resume; 0 = pelos provedores (rtrCompact)
	Routes  []rtrRoute `json:"routes"`
	// Auto: as opções da troca automática só deste modelo; vazio = as gerais.
	Auto *rtrAuto `json:"auto,omitempty"`
}

// rtrSide: os modelos lógicos com que o Claude abre num lado, e se o perfil dele já aponta
// para o proxy.
type rtrSide struct {
	cstModels
	Applied bool `json:"applied,omitempty"`
}

type rtrCfg struct {
	On   bool `json:"on"`
	Port int  `json:"port,omitempty"`
	// TokenRev vai no comando da chave: um token novo não fica preso no cache do Claude.
	TokenRev int `json:"token_rev,omitempty"`
	// WSL: escutar também na placa do WSL (só depois da regra do firewall).
	WSL    bool                `json:"wsl,omitempty"`
	Models []rtrModel          `json:"models"`
	Sides  map[string]*rtrSide `json:"sides,omitempty"`
	// Auto: o que fazer quando um provedor não atende (claude_router_auto.go).
	Auto rtrAuto `json:"auto"`
	// Loop: o agente que repete a mesma chamada (claude_router_loop.go): pausar (o padrão), avisar, desligado.
	Loop string `json:"loop,omitempty"`
	// Fit: a conversa que não cabe mais no provedor (claude_router_fit.go): compactar (o padrão), desligado.
	Fit string `json:"fit,omitempty"`
	// Seeded: "provedor|modelo" que já virou modelo lógico uma vez (apagado não volta).
	Seeded []string `json:"seeded,omitempty"`
	// Ignored: "modelo|provedor|nome" que a pessoa recusou; nome "*" = tirou o provedor da fila
	// (claude_router_pick.go).
	Ignored []string `json:"ignored,omitempty"`
}

// rtrListed: um modelo publicado pelo provedor.
type rtrListed struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Context int    `json:"context,omitempty"`
	Output  int    `json:"output,omitempty"`
	// Unfit: por que ele não serve para conversar, pelo que a própria lista informa
	Unfit string `json:"unfit,omitempty"`
}

// rtrList: a última lista boa de um provedor. Uma falha muda só Tried e Err.
type rtrList struct {
	At     int64       `json:"at,omitempty"`
	Tried  int64       `json:"tried,omitempty"`
	Err    string      `json:"err,omitempty"`
	Models []rtrListed `json:"models,omitempty"`
}

type rtrLists map[string]rtrList

func rtrPath() string      { return filepath.Join(dataDir(), rtrFile) }
func rtrListsPath() string { return filepath.Join(dataDir(), rtrListsFile) }

var rtrMu sync.Mutex // os dois arquivos do Router (só o Studio grava)

func rtrUsable(b []byte) bool {
	var c rtrCfg
	return json.Unmarshal(stripBOM(b), &c) == nil
}

func rtrLoadLocked() (rtrCfg, error) {
	var c rtrCfg
	b, err := os.ReadFile(rtrPath())
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, errors.New("não consegui ler a configuração do Router")
	}
	if !rtrUsable(b) {
		good, ok := recoverOrKeep(rtrPath(), errors.New("JSON inválido"), rtrUsable)
		if !ok {
			return c, errors.New(rtrFile + " está ilegível; ele não será sobrescrito")
		}
		b = good
	}
	_ = json.Unmarshal(stripBOM(b), &c)
	return c, nil
}

func rtrLoad() (rtrCfg, error) {
	rtrMu.Lock()
	defer rtrMu.Unlock()
	return rtrLoadLocked()
}

// rtrChange altera e grava; com um erro de f (errRtrSame incluído), nada é gravado.
func rtrChange(f func(*rtrCfg) error) error {
	rtrMu.Lock()
	defer rtrMu.Unlock()
	c, err := rtrLoadLocked()
	if err != nil {
		return err
	}
	if c.Sides == nil {
		c.Sides = map[string]*rtrSide{}
	}
	if err := f(&c); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(rtrPath()); err == nil && rtrUsable(old) {
		_ = writeDurablePerm(rtrPath()+".bak", old, 0o600)
	}
	return writeDurablePerm(rtrPath(), append(b, '\n'), 0o600)
}

func rtrLoadLists() rtrLists {
	l := rtrLists{}
	if b, err := os.ReadFile(rtrListsPath()); err == nil {
		_ = json.Unmarshal(b, &l) // ilegível: a próxima coleta refaz
	}
	return l
}

func (c *rtrCfg) model(id string) *rtrModel {
	for i := range c.Models {
		if strings.EqualFold(c.Models[i].ID, id) {
			return &c.Models[i]
		}
	}
	return nil
}

// rtrBare: o nome como o Claude o manda no pedido (ele tira o [1m] antes).
func rtrBare(m string) string {
	if n := len(m) - len("[1m]"); n > 0 && strings.EqualFold(m[n:], "[1m]") {
		return m[:n]
	}
	return m
}

func rtrSame(a, b string) bool { return strings.EqualFold(rtrBare(a), rtrBare(b)) }

// --- a escolha do provedor -----------------------------------------------------------

// rtrSnap: tudo o que o proxy precisa para um pedido, lido de uma vez.
type rtrSnap struct {
	cfg   rtrCfg
	provs []cstProvider
	keys  map[string]string // id do provedor -> chave
	lists rtrLists
	token string
}

func (s *rtrSnap) provider(id string) *cstProvider {
	for i := range s.provs {
		if s.provs[i].ID == id {
			return &s.provs[i]
		}
	}
	return nil
}

// rtrTarget: para onde uma tentativa vai.
type rtrTarget struct {
	P     cstProvider
	Model string // o nome nesse provedor
	Key   string
	// Logical: o modelo da lista a que ele pertence
	Logical string
}

// rtrHas: os nomes que um provedor atende: os digitados no cadastro e os que ele publica.
func rtrHas(p cstProvider, l rtrList, model string) (string, bool) {
	for _, n := range p.names() {
		if rtrSame(n, model) {
			return rtrBare(n), true
		}
	}
	for _, m := range l.Models {
		if rtrSame(m.ID, model) {
			return m.ID, true
		}
	}
	return "", false
}

// candidates: quem pode atender este nome, em ordem de prioridade. logical = o id do modelo
// lógico ("" = nome solto). known = alguém tem esse modelo, mesmo que não possa atender agora.
//
// Quem desta lista recebe o pedido, com os descansos e as opções da pessoa, é decidido em
// rtrSnap.pick (claude_router_auto.go).
func (s *rtrSnap) candidates(name string) (out []rtrTarget, logical string, known bool) {
	if m := s.cfg.model(rtrBare(name)); m != nil {
		for _, r := range m.Routes {
			p := s.provider(r.Provider)
			if r.Off || p == nil || s.keys[p.ID] == "" {
				continue
			}
			out = append(out, rtrTarget{*p, rtrBare(r.Model), s.keys[p.ID], m.ID})
		}
		return out, m.ID, true
	}
	for _, p := range s.provs {
		if n, ok := rtrHas(p, s.lists[p.ID], name); ok {
			known = true
			if s.keys[p.ID] != "" {
				out = append(out, rtrTarget{p, n, s.keys[p.ID], ""})
			}
		}
	}
	return out, "", known
}

func rtrKeyCopy(id string) string { return "claude-studio-router:" + id }

func (s *rtrSnap) setKeys(vault map[string]string) {
	s.keys = map[string]string{}
	for _, p := range s.provs {
		// a segunda é a chave lida pelo comando que o perfil já tinha (provedor importado)
		if k := firstStr(vault[cstVaultKey(p.ID)], vault[rtrKeyCopy(p.ID)]); k != "" {
			s.keys[p.ID] = k
		}
	}
	s.token = vault[rtrTokenKey]
}

// rtrLoader relê os arquivos quando mudam: a troca de prioridade vale no pedido seguinte. Um
// arquivo que não abre (sendo trocado, ou ilegível) deixa valendo o último bom.
type rtrLoader struct {
	dir   string
	mu    sync.Mutex
	marks map[string]rtrMark
	raw   struct {
		cfg   rtrCfg
		provs []cstProvider
		lists rtrLists
		vault map[string]string
	}
	snap *rtrSnap
}

type rtrMark struct {
	size int64
	mod  time.Time
	at   time.Time // quando foi lido
}

func newRtrLoader(dir string) *rtrLoader { return &rtrLoader{dir: dir, marks: map[string]rtrMark{}} }

// file devolve o conteúdo se mudou desde a última leitura boa. missing = o arquivo não existe.
func (l *rtrLoader) file(name string, use func(b []byte) bool) (changed bool) {
	p := filepath.Join(l.dir, name)
	st, err := os.Stat(p)
	if err != nil {
		if _, had := l.marks[name]; had && os.IsNotExist(err) && name == rtrListsFile {
			delete(l.marks, name)
			return use(nil)
		}
		return false
	}
	m, ok := l.marks[name]
	// duas gravações no mesmo instante podem ter data e tamanho iguais: um arquivo lido logo
	// depois de gravado é lido de novo
	if ok && m.size == st.Size() && m.mod.Equal(st.ModTime()) && m.at.Sub(m.mod) > 2*time.Second {
		return false
	}
	now := time.Now()
	b, err := os.ReadFile(p)
	if err != nil || !use(b) {
		return false
	}
	l.marks[name] = rtrMark{int64(len(b)), st.ModTime(), now}
	return true
}

func (l *rtrLoader) get() *rtrSnap {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.file(rtrFile, func(b []byte) bool {
		var c rtrCfg
		if json.Unmarshal(stripBOM(b), &c) != nil {
			return false
		}
		l.raw.cfg = c
		return true
	})
	b := l.file(cstFile, func(b []byte) bool {
		var d cstStoreData
		if json.Unmarshal(stripBOM(b), &d) != nil {
			return false
		}
		l.raw.provs = d.Providers
		return true
	})
	c := l.file(rtrListsFile, func(b []byte) bool {
		v := rtrLists{}
		if b != nil && json.Unmarshal(b, &v) != nil {
			return false
		}
		l.raw.lists = v
		return true
	})
	d := l.file(secretsFile, func(b []byte) bool {
		v, err := secretsDecode(b)
		if err != nil {
			return false
		}
		l.raw.vault = v
		return true
	})
	if l.snap == nil || a || b || c || d {
		s := &rtrSnap{cfg: l.raw.cfg, provs: l.raw.provs, lists: l.raw.lists}
		s.setKeys(l.raw.vault)
		l.snap = s
	}
	return l.snap
}

// rtrSnapNow: o mesmo retrato, para o Studio (que tem o cofre aberto).
func rtrSnapNow() (*rtrSnap, error) {
	c, err := rtrLoad()
	if err != nil {
		return nil, err
	}
	return rtrSnapOf(c)
}

// rtrSnapOf: o retrato com esta configuração. Serve também dentro de rtrChange.
func rtrSnapOf(c rtrCfg) (*rtrSnap, error) {
	d, err := cst.load()
	if err != nil {
		return nil, err
	}
	s := &rtrSnap{cfg: c, provs: d.Providers, lists: rtrLoadLists()}
	v := map[string]string{}
	for _, p := range d.Providers {
		v[cstVaultKey(p.ID)] = cstKey(p.ID)
		v[rtrKeyCopy(p.ID)], _ = secrets.get(rtrKeyCopy(p.ID), nil)
	}
	v[rtrTokenKey], _ = secrets.get(rtrTokenKey, nil)
	s.setKeys(v)
	return s, nil
}

// --- nomes ------------------------------------------------------------------------------

var (
	rtrFreeRe = regexp.MustCompile(`(?i)(^|-)(uncensored|unrestricted|abliterated|unfiltered|heretic)(-|$)`)
	rtrDateRe = regexp.MustCompile(`-(?:20\d{2}-?\d{2}-?\d{2}|\d{4})$`)
	rtrSepRe  = regexp.MustCompile(`[\s_.:-]+`)
)

// rtrKeyOf: a chave de comparação de um nome: sem o prefixo do vendedor, sem data e com os
// separadores iguais. free = sem censura, que faz parte da chave: os dois nunca são sugeridos
// como o mesmo modelo.
func rtrKeyOf(name string) (base string, free bool) {
	n := strings.ToLower(rtrBare(name))
	n = strings.Trim(rtrSepRe.ReplaceAllString(n[strings.LastIndex(n, "/")+1:], "-"), "-")
	for rtrFreeRe.MatchString(n) {
		free = true
		n = strings.Trim(rtrFreeRe.ReplaceAllString(n, "-"), "-")
	}
	return rtrDateRe.ReplaceAllString(n, ""), free
}

var rtrWords = map[string]string{"deepseek": "DeepSeek", "glm": "GLM", "gpt": "GPT", "minimax": "MiniMax", "hy4": "HY4", "subq": "SubQ", "uncensored": "sem censura", "unrestricted": "sem censura", "oss": "OSS"}

// rtrLabel: "deepseek-v4.1-flash-uncensored" -> "DeepSeek V4.1 Flash sem censura".
func rtrLabel(model string) string {
	n := rtrBare(model)
	n = n[strings.LastIndex(n, "/")+1:]
	var out []string
	for _, w := range strings.FieldsFunc(n, func(r rune) bool { return r == '-' || r == '_' || r == ' ' }) {
		if s, ok := rtrWords[strings.ToLower(w)]; ok {
			out = append(out, s)
			continue
		}
		r, size := utf8.DecodeRuneInString(w)
		out = append(out, strings.ToUpper(string(r))+w[size:])
	}
	if len(out) == 0 {
		return model
	}
	return strings.Join(out, " ")
}

type rtrSuggestion struct {
	Model    string `json:"model"` // o modelo lógico
	Provider string `json:"provider"`
	Name     string `json:"name"` // o nome nesse provedor
}

func (g rtrSuggestion) key() string { return g.Model + "|" + g.Provider + "|" + g.Name }

// suggestions: provedores que parecem ter um modelo lógico, pelo nome. Só sugestão: quem junta
// é a pessoa. Nada sobre um modelo fora do /model nem sobre um provedor sem chave.
func (s *rtrSnap) suggestions() []rtrSuggestion {
	out := []rtrSuggestion{}
	type k struct {
		base string
		free bool
	}
	type listed struct {
		name string
		k    k
	}
	all := map[string][]listed{}
	for _, p := range s.provs {
		if s.keys[p.ID] == "" {
			continue
		}
		names := append([]string{}, p.names()...)
		for _, l := range s.lists[p.ID].Models {
			if l.Unfit == "" {
				names = append(names, l.ID)
			}
		}
		for _, n := range names {
			b, f := rtrKeyOf(n)
			all[p.ID] = append(all[p.ID], listed{n, k{b, f}})
		}
	}
	models := s.cfg.visible()
	for i, m := range models {
		want := map[k]bool{}
		has := map[string]bool{}
		for _, r := range m.Routes {
			b, f := rtrKeyOf(r.Model)
			want[k{b, f}] = true
			has[r.Provider] = true
		}
		for _, p := range s.provs {
			if has[p.ID] {
				continue
			}
			var names []string
			for _, n := range all[p.ID] {
				if want[n.k] {
					names = append(names, n.name)
				}
			}
			// o mesmo nome primeiro; um provedor pode publicar a versão com e sem data
			sort.SliceStable(names, func(i, j int) bool { return rtrSame(names[i], m.ID) && !rtrSame(names[j], m.ID) })
			for _, n := range names {
				g := rtrSuggestion{m.ID, p.ID, rtrBare(n)}
				if !s.cfg.refused(g) {
					if !rtrServes(models[:i], p.ID, n) { // o par inverso já foi perguntado
						out = append(out, g)
					}
					break
				}
			}
		}
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func rtrServes(ms []rtrModel, provider, name string) bool {
	for _, m := range ms {
		for _, r := range m.Routes {
			if r.Provider == provider && rtrSame(r.Model, name) {
				return true
			}
		}
	}
	return false
}

// rtrJoin põe o provedor da sugestão no fim da prioridade. O modelo lógico que só tinha esse
// provedor e esse nome sai da lista (senão o /model mostraria os dois); uma sessão que ainda usa o
// nome dele continua atendida, pelo nome solto.
func rtrJoin(c *rtrCfg, g rtrSuggestion) error {
	m := c.model(g.Model)
	if m == nil {
		return errors.New("esse modelo não existe mais")
	}
	r := rtrRoute{Provider: g.Provider, Model: rtrBare(g.Name)}
	id := m.ID
	for _, o := range m.Routes {
		if o.Provider == r.Provider {
			return errors.New("esse provedor já atende este modelo")
		}
	}
	var ms []rtrModel
	for _, o := range c.Models {
		switch {
		case o.ID == id:
			o.Routes = append(append([]rtrRoute{}, o.Routes...), r)
		case len(o.Routes) == 1 && o.Routes[0].Provider == r.Provider && rtrSame(o.Routes[0].Model, r.Model):
			for _, s := range c.Sides {
				for _, v := range []*string{&s.Main, &s.Opus, &s.Sonnet, &s.Haiku, &s.Fable, &s.Small} {
					if *v == o.ID {
						*v = id
					}
				}
			}
			continue
		}
		ms = append(ms, o)
	}
	c.Models = ms
	for _, a := range c.autos() {
		if a.Other != "" && c.model(a.Other) == nil {
			a.Other = id
		}
	}
	return nil
}

// autos: as opções gerais e as de cada modelo.
func (c *rtrCfg) autos() []*rtrAuto {
	out := []*rtrAuto{&c.Auto}
	for i := range c.Models {
		if a := c.Models[i].Auto; a != nil {
			out = append(out, a)
		}
	}
	return out
}

// rtrSeed cria um modelo lógico para cada modelo digitado no cadastro, com um provedor só.
// first = os ids dos provedores em uso, que vêm antes. Um nome que já existe em outro provedor
// não é juntado: vira sugestão.
func rtrSeed(c *rtrCfg, provs []cstProvider, first []string) {
	order := []cstProvider{}
	for pass := 0; pass < 2; pass++ {
		for _, p := range provs {
			if containsStr(first, p.ID) == (pass == 0) {
				order = append(order, p)
			}
		}
	}
	for _, p := range order {
		for _, n := range p.names() {
			mark := p.ID + "|" + rtrBare(n)
			if containsStr(c.Seeded, mark) {
				continue
			}
			c.Seeded = append(c.Seeded, mark)
			if c.model(rtrBare(n)) == nil && len(c.Models) < rtrMaxModels {
				c.Models = append(c.Models, rtrModel{ID: rtrBare(n), Name: rtrFreeName(c, rtrLabel(n)), Context: p.Context, Output: p.Output,
					Routes: []rtrRoute{{Provider: p.ID, Model: rtrBare(n)}}})
			}
		}
	}
}

// rtrFreeName: um nome que nenhum outro modelo lógico usa.
func rtrFreeName(c *rtrCfg, name string) string {
	used := func(n string) bool {
		for _, m := range c.Models {
			if strings.EqualFold(m.Name, n) {
				return true
			}
		}
		return false
	}
	out := name
	for i := 2; used(out); i++ {
		out = fmt.Sprintf("%s (%d)", name, i)
	}
	return out
}

func rtrCleanModel(m *rtrModel) error {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" || utf8.RuneCountInString(m.Name) > 60 || strings.ContainsAny(m.Name, "\r\n\x00") {
		return errors.New("dê ao modelo um nome de 1 a 60 caracteres")
	}
	if len(m.Routes) == 0 || len(m.Routes) > rtrMaxRoutes {
		return errors.New("o modelo precisa de pelo menos um provedor")
	}
	seen := map[string]bool{}
	for i := range m.Routes {
		r := &m.Routes[i]
		r.Model = rtrBare(strings.TrimSpace(r.Model))
		if !cstIDRe.MatchString(r.Provider) || !cstModelRe.MatchString(r.Model) {
			return errors.New("nome de modelo inválido: use o nome exato que o provedor publica")
		}
		if seen[r.Provider] {
			return errors.New("o mesmo provedor aparece duas vezes neste modelo")
		}
		seen[r.Provider] = true
	}
	if m.Context != 0 && (m.Context < 1000 || m.Context > 20_000_000) {
		return errors.New("contexto inválido: use o número de tokens (ex.: 200000) ou deixe em branco")
	}
	return cstCompactOK(m.Compact, m.Context)
}

// visible: os modelos do /model, na ordem da pessoa.
func (c *rtrCfg) visible() []rtrModel {
	out := []rtrModel{}
	for _, m := range c.Models {
		if !m.Hidden {
			out = append(out, m)
		}
	}
	return out
}

// rtrServedBy: "Atendido por Malibu e Silk", em ordem alfabética: mudar a prioridade não pode
// mexer no perfil.
func rtrServedBy(m rtrModel, provs []cstProvider) string {
	var names []string
	for _, p := range provs {
		for _, r := range m.Routes {
			if r.Provider == p.ID && !r.Off {
				names = append(names, p.Name)
			}
		}
	}
	sort.Strings(names)
	switch n := len(names); n {
	case 0:
		return "Sem provedor ligado"
	case 1:
		return "Atendido por " + names[0]
	default:
		return "Atendido por " + strings.Join(names[:n-1], ", ") + " e " + names[n-1]
	}
}
