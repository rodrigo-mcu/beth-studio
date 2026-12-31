package main

// claude_router_studio.go — o lado do Studio: iniciar e conferir o proxy, ligar e desligar o
// Router no perfil de cada lado e coletar a lista de modelos dos provedores.
//
// Ligar: guarda o settings.json de cada lado em settings.json.beth-direto e troca nele só as
// chaves do provedor. Desligar: devolve essas chaves como estavam, com ou sem o proxy de pé, e o
// proxy sai sozinho quando termina o que está em andamento.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"bethstudio-web/internal/openaibridge"
)

const (
	rtrDirectFile = "settings.json.beth-direto"
	rtrListEvery  = 6 * time.Hour
	rtrListRetry  = 30 * time.Minute
	envHints      = "CLAUDE_CODE_GATEWAY_HINT_HEADERS"
)

// rtrHelperRe: o apiKeyHelper do Router num settings.json.
var rtrHelperRe = regexp.MustCompile(`(?:\b` + cstKeyFlag + ` |/beth-studio/)` + rtrID + `\b`)

func (c cstCfg) router() bool { return rtrHelperRe.MatchString(c.Helper) }

// rtrToolIn: o programa que vira o Router, ao lado do Studio. No Mac é o bethstudio-tool do .app;
// no Linux, que não instala esse, o próprio programa do Studio, que entende o mesmo subcomando.
func rtrToolIn(self string, exists func(string) bool) string { return ponteMacToolIn(self, exists) }

// rtrToolPath: trocável nos testes por ponteToolPath, que no Windows é o mesmo.
func rtrToolPath() string {
	if p := ponteToolPath(); p != "" || runtime.GOOS == "windows" {
		return p
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return rtrToolIn(self, func(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() })
}

// --- o processo ----------------------------------------------------------------------------

type rtrKeeper struct {
	mu   sync.Mutex // uma conferência por vez
	lim  *restartLimiter
	st   sync.Mutex
	info rtrInfo
	err  string
	told bool // o aviso desta falha já foi dado
}

var rtrKeep = &rtrKeeper{lim: newRestartLimiter(3, 10*time.Minute)}

func (k *rtrKeeper) set(i rtrInfo, err error) error {
	k.st.Lock()
	defer k.st.Unlock()
	k.info, k.err = i, ""
	if err != nil {
		k.err = err.Error()
	} else {
		k.told = false
	}
	return err
}

func (k *rtrKeeper) now() (rtrInfo, string) {
	k.st.Lock()
	defer k.st.Unlock()
	return k.info, k.err
}

// ensure deixa o proxy de pé e na versão instalada. No máximo 3 inícios em 10 minutos.
func (k *rtrKeeper) ensure(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	c, err := rtrLoad()
	if err != nil {
		return k.set(rtrInfo{}, err)
	}
	token, _ := secrets.get(rtrTokenKey, nil)
	tool := rtrToolPath()
	mark := rtrExeMark(tool)
	if tool == "" || mark == "" {
		return k.set(rtrInfo{}, errors.New("não achei o programa do Router ao lado do Studio"))
	}
	if ponteMacPathProblem(tool) != "" { // o caminho some quando o app fecha
		return k.set(rtrInfo{}, errors.New("o macOS abriu o Beth Studio de uma cópia temporária. Arraste o Beth Studio para a pasta Aplicativos e abra de lá"))
	}
	i, err := rtrStatus(ctx, c.Port, token)
	if err == nil && i.Exe == mark {
		return k.set(i, nil)
	}
	if errors.Is(err, errRtrForeign) {
		// pode ser só um tropeço: confere de novo antes de acusar outro programa
		time.Sleep(500 * time.Millisecond)
		if i, err = rtrStatus(ctx, c.Port, token); errors.Is(err, errRtrForeign) {
			return k.set(rtrInfo{}, fmt.Errorf("%w (%d). Feche esse programa ou desligue o Router", err, c.Port))
		}
	}
	old := err == nil // há uma versão anterior atendendo
	if !k.lim.Allow(time.Now()) {
		if old {
			return k.set(i, nil) // a anterior continua servindo
		}
		return k.set(rtrInfo{}, errors.New("o Router parou várias vezes seguidas e não será reaberto sozinho. Tente de novo ou desligue-o"))
	}
	eventsLog.note("studio", "CLAUDE_ROUTER iniciar versao_anterior=%v", old)
	if err := rtrSpawn(tool); err != nil {
		return k.set(rtrInfo{}, err)
	}
	for end := time.Now().Add(rtrStartWait + 2*time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(100 * time.Millisecond) {
		if i, err = rtrStatus(ctx, c.Port, token); err == nil && i.Exe == mark {
			return k.set(i, nil)
		}
	}
	if old && err == nil {
		return k.set(i, nil)
	}
	return k.set(rtrInfo{}, errors.New("o Router não abriu"))
}

// watch: uma conferência do laço; a falha vira um aviso só.
func (k *rtrKeeper) watch(ctx context.Context) {
	err := k.ensure(ctx)
	k.st.Lock()
	tell := err != nil && !k.told
	if tell {
		k.told = true
	}
	k.st.Unlock()
	if tell {
		eventsLog.note("studio", "CLAUDE_ROUTER falhou: %v", err)
		rtrNotice(rtrName, "O claude-studio está sem resposta: "+err.Error()+". Veja Configurações > IA e voz > Claude Studio.")
	}
}

// runClaudeRouter: o laço do Studio. Sem o arquivo do Router, só confere se ele existe.
func (h *hub) runClaudeRouter(ctx context.Context) {
	if !rtrSupported {
		return
	}
	rtrHub.Store(h)
	var lastSides time.Time
	lastIP := ""
	keys := false
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		if _, err := os.Stat(rtrPath()); err == nil {
			if c, err := rtrLoad(); err == nil {
				if c.On {
					rtrKeep.watch(ctx)
					rtrWatchMem(ctx)
				}
				ip := ""
				if c.WSL {
					ip = rtrWSLIP()
				}
				if c.On || c.applied() {
					if ip != lastIP || time.Since(lastSides) > time.Minute {
						lastIP, lastSides = ip, time.Now()
						rtrSyncSides(ctx)
					}
				}
				if c.On {
					go func(first bool) {
						if first {
							rtrRefreshKeys(ctx)
						}
						rtrCollect(ctx, false)
					}(!keys)
					keys = true
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *rtrCfg) applied() bool {
	for _, s := range c.Sides {
		if s.Applied {
			return true
		}
	}
	return false
}

// --- o perfil ------------------------------------------------------------------------------------

// rtrURL: o endereço do Router visto de um lado.
func rtrURL(c rtrCfg, s cstSide) (string, error) {
	if s.Kind != "wsl" {
		return rtrBase(c.Port), nil
	}
	if !c.WSL {
		return "", &cstError{"firewall", "Falta permitir o acesso do WSL no firewall do Windows."}
	}
	ip := rtrWSLIP()
	if ip == "" {
		return "", errors.New("a placa de rede do WSL não apareceu ainda")
	}
	return "http://" + net.JoinHostPort(ip, strconv.Itoa(c.Port)), nil
}

func rtrHelperFor(c rtrCfg, s cstSide) (string, error) {
	if s.Kind == "windows" {
		tool := ponteToolPath()
		if tool == "" {
			return "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
		}
		return fmt.Sprintf(`"%s" %s %s r%d`, strings.ReplaceAll(tool, `\`, "/"), cstKeyFlag, rtrID, c.TokenRev), nil
	}
	return fmt.Sprintf("cat %s #r%d", shSingleQuote(s.linuxPath(s.Profile)+"/"+cstKeyRel(rtrID)), c.TokenRev), nil
}

// rtrPicker: a lista do /model, com os modelos de todos os provedores.
func rtrPicker(c rtrCfg, provs []cstProvider) json.RawMessage {
	type row struct {
		Model string `json:"model"`
		Label string `json:"label"`
		Desc  string `json:"description"`
	}
	rows := []row{}
	for _, m := range c.visible() {
		rows = append(rows, row{m.ID, m.Name, rtrServedBy(m, provs)})
	}
	return json.RawMessage(rtrJSON(map[string]any{"replaceBuiltInOptions": true, "options": rows}))
}

func rtrJSON(v any) []byte {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return []byte(strings.TrimSpace(b.String()))
}

// rtrApply põe o Router no settings.json. O modelo que a pessoa escolheu no /model fica, se for
// um dos modelos do Router.
func rtrApply(old []byte, c rtrCfg, provs []cstProvider, sm cstModels, base, helper string) ([]byte, error) {
	before, err := parseJSONObj(old)
	if err != nil {
		return nil, err
	}
	be, err := cstEnv(before)
	if err != nil {
		return nil, err
	}
	next, err := cstApply(old, cstProvider{ID: rtrID, BaseURL: base, cstModels: sm}, helper)
	if err != nil {
		return nil, err
	}
	o, err := parseJSONObj(next)
	if err != nil {
		return nil, err
	}
	e, err := cstEnv(o)
	if err != nil {
		return nil, err
	}
	known := func(v string) bool { return v != "" && c.model(rtrBare(v)) != nil }
	if v := before.str("model"); known(v) {
		o.setStr("model", v)
	}
	for _, k := range []string{"ANTHROPIC_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"} {
		if v := be.str(k); known(v) {
			e.setStr(k, v)
		}
	}
	e.setStr(envHints, "1") // diz ao Router o tipo do pedido; ele não repassa
	o.set("env", e.bytes())
	o.set("modelPicker", rtrPicker(c, provs))
	return o.pretty(), nil
}

// rtrSideModels: os modelos com que o Claude abre neste lado. Um que não existe mais cai no
// principal, e o principal no primeiro da lista.
func rtrSideModels(c rtrCfg, id string) cstModels {
	var m cstModels
	if s := c.Sides[id]; s != nil {
		m = s.cstModels
	}
	ok := func(v string) bool { return v != "" && c.model(rtrBare(v)) != nil }
	if !ok(m.Main) {
		m.Main = ""
		if v := c.visible(); len(v) > 0 {
			m.Main = v[0].ID
		} else if len(c.Models) > 0 {
			m.Main = c.Models[0].ID
		}
	}
	for _, p := range []*string{&m.Opus, &m.Sonnet, &m.Haiku, &m.Fable, &m.Small} {
		if !ok(*p) {
			*p = ""
		}
	}
	m.Context, m.Output, m.Compact = 0, 0, 0
	if x := c.model(rtrBare(m.Main)); x != nil {
		m.Context, m.Output = x.Context, x.Output
	}
	return m
}

// rtrSideOn põe (ou atualiza) o Router no perfil de um lado. cst.op já está preso.
func rtrSideOn(ctx context.Context, s cstSide) error {
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	d, err := cst.load()
	if err != nil {
		return err
	}
	if err := s.usable(); err != nil {
		return err
	}
	base, err := rtrURL(c, s)
	if err != nil {
		return err
	}
	helper, err := rtrHelperFor(c, s)
	if err != nil {
		return err
	}
	old, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return err
	}
	cur, err := cstReadCfg(old)
	if err != nil {
		return err
	}
	if !cur.router() { // sem a chave de quem atende o modelo de início, as sessões abertas parariam
		if err := rtrCanServe(rtrSideModels(c, s.ID).Main); err != nil {
			return err
		}
	}
	sm := rtrSideModels(c, s.ID)
	sm.Compact = rtrCompact(c.model(rtrBare(sm.Main)), d.Providers)
	next, err := rtrApply(old, c, d.Providers, sm, base, helper)
	if err != nil {
		return err
	}
	var a, b bytes.Buffer // só o espaçamento diferente (o Claude também grava aqui) não é mudança
	if json.Compact(&a, old) != nil || json.Compact(&b, next) != nil || a.String() != b.String() {
		if !cur.router() { // a cópia do modo direto: nunca de um perfil que já está no Router
			keep := old
			if len(keep) == 0 {
				keep = []byte("{}\n")
			}
			if err := s.fs.write(ctx, s.Profile, rtrDirectFile, keep, nil, true); err != nil {
				return err
			}
		}
		if s.Kind != "windows" {
			token, _ := secrets.get(rtrTokenKey, nil)
			if err := s.fs.write(ctx, s.Profile, cstKeyRel(rtrID), []byte(token+"\n"), nil, true); err != nil {
				return err
			}
		}
		if err := s.fs.write(ctx, s.Profile, "settings.json", next, &old, false); err != nil {
			return err
		}
		if !cur.router() {
			cstNoteUse(s.ID, rtrID) // daqui em diante, o Studio não adivinha o provedor pela conversa
			eventsLog.note("studio", "CLAUDE_ROUTER perfil lado=%s ligado", s.Kind)
		}
	}
	if x := c.Sides[s.ID]; x != nil && x.Applied {
		return nil
	}
	return rtrChange(func(c *rtrCfg) error {
		if c.Sides[s.ID] == nil {
			c.Sides[s.ID] = &rtrSide{cstModels: rtrSideModels(*c, s.ID)}
		}
		c.Sides[s.ID].Applied = true
		return nil
	})
}

var (
	errRtrNoCopy   = errors.New("não achei a cópia do modo direto. Escolha um provedor em Usar")
	errRtrNoDirect = errors.New("o modo direto voltaria para um provedor da API da OpenAI, que só funciona pelo Router. O perfil ficou sem provedor: escolha um em Usar")
)

func rtrCanServe(id string) error {
	s, err := rtrSnapNow()
	if err != nil {
		return err
	}
	if t, _, _ := s.candidates(id); len(t) > 0 {
		return nil
	}
	name := id
	if m := s.cfg.model(rtrBare(id)); m != nil {
		name = m.Name
		for _, r := range m.Routes {
			for _, p := range s.provs {
				if p.ID == r.Provider {
					return fmt.Errorf("não consegui ler a chave de %s, que atende %s. Abra Alterar nesse provedor, cole a chave e tente de novo", p.Name, name)
				}
			}
		}
	}
	return fmt.Errorf("nenhum provedor ligado atende %s", name)
}

// rtrSideOff devolve o perfil ao modo direto. Um perfil que a pessoa já tirou do Router fica como
// está. cst.op já está preso.
func rtrSideOff(ctx context.Context, s cstSide) error {
	var lost error
	if err := s.usable(); err != nil {
		return err
	}
	cur, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return err
	}
	cfg, err := cstReadCfg(cur)
	if err != nil {
		return err
	}
	if cfg.router() {
		prev, err := s.fs.read(s.Profile + "/" + rtrDirectFile)
		if err != nil {
			return err
		}
		if len(prev) == 0 {
			_ = rtrChange(func(c *rtrCfg) error {
				if x := c.Sides[s.ID]; x != nil {
					x.Applied = false
				}
				return nil
			})
			return errRtrNoCopy
		}
		d, _ := cst.load() // ilegível: sem a conferência, mas o perfil tem de sair do Router
		if pc, err := cstReadCfg(prev); err == nil && d.directOpenAI(s.ID, pc) != nil {
			prev, lost = []byte("{}"), errRtrNoDirect
		}
		next, err := cstRestore(cur, prev)
		if err != nil {
			return err
		}
		if err := s.fs.write(ctx, s.Profile, "settings.json", next, &cur, false); err != nil {
			return err
		}
		eventsLog.note("studio", "CLAUDE_ROUTER perfil lado=%s desligado", s.Kind)
		if id, _, err := cstReadSide(s); err == nil {
			cstNoteUse(s.ID, id)
		}
	}
	if s.Kind != "windows" {
		if b, _ := s.fs.read(s.Profile + "/" + cstKeyRel(rtrID)); len(b) > 0 {
			_ = s.fs.write(ctx, s.Profile, cstKeyRel(rtrID), nil, nil, true)
		}
	}
	if err := rtrChange(func(c *rtrCfg) error {
		if x := c.Sides[s.ID]; x != nil {
			x.Applied = false
		}
		return nil
	}); err != nil {
		return err
	}
	return lost
}

// rtrSideErrs: por que um lado ainda não está no modo pedido.
var rtrSideErrs = struct {
	sync.Mutex
	m map[string]error
}{m: map[string]error{}}

func rtrNoteSide(id string, err error) {
	rtrSideErrs.Lock()
	defer rtrSideErrs.Unlock()
	if err == nil {
		delete(rtrSideErrs.m, id)
	} else {
		rtrSideErrs.m[id] = err
	}
}

// rtrSyncSides leva cada lado ligado ao modo pedido. Um perfil que estava no Router e foi trocado à
// mão não é retomado.
func rtrSyncSides(ctx context.Context) {
	if !cst.op.TryLock() {
		return
	}
	defer cst.op.Unlock()
	rtrSyncLocked(ctx)
}

func rtrSyncLocked(ctx context.Context) {
	c, err := rtrLoad()
	if err != nil {
		return
	}
	for _, s := range cstSides(ctx) {
		x := c.Sides[s.ID]
		applied := x != nil && x.Applied
		if !s.Running || s.Err != "" || (!s.Exists && !applied) || (!c.On && !applied) {
			continue
		}
		if !c.On {
			rtrNoteSide(s.ID, rtrSideOff(ctx, s))
			continue
		}
		if applied {
			b, err := s.fs.read(s.Profile + "/settings.json")
			if err != nil {
				continue
			}
			if cfg, err := cstReadCfg(b); err != nil || !cfg.router() {
				rtrNoteSide(s.ID, &cstError{"fora", "O perfil foi mudado fora do Studio e não usa o Router."})
				continue
			}
		}
		rtrNoteSide(s.ID, rtrSideReach(ctx, c, s, applied))
	}
}

// rtrSideReach: no WSL, só muda o perfil depois de ver que a distro chega ao Router.
func rtrSideReach(ctx context.Context, c rtrCfg, s cstSide, applied bool) error {
	if s.Kind == "wsl" && !applied {
		base, err := rtrURL(c, s)
		if err != nil {
			return err
		}
		u, _ := url.Parse(base)
		if !rtrReach(ctx, s.Distro, u.Hostname(), u.Port()) {
			return &cstError{"firewall", "O WSL não alcança o Router. Permita o acesso no firewall do Windows."}
		}
	}
	if !applied {
		b, err := s.fs.read(s.Profile + "/settings.json")
		if err != nil {
			return err
		}
		if err := rtrAdopt(s, b); err != nil {
			return err
		}
	}
	return rtrSideOn(ctx, s)
}

// rtrReach: de dentro da distro, abre uma conexão com o Router. Trocável nos testes.
var rtrReach = func(ctx context.Context, distro, host, port string) bool {
	_, code, err := cstRunWSL(ctx, distro, nil, `timeout 4 bash -c "</dev/tcp/$1/$2" 2>/dev/null`, host, port)
	return err == nil && code == 0
}

// rtrAdopt: o que o perfil usa hoje entra no cadastro e vira o modelo de início deste lado.
func rtrAdopt(s cstSide, settings []byte) error {
	cfg, err := cstReadCfg(settings)
	if err != nil || cfg.router() {
		return err
	}
	id, err := cstImport(s.ID, cfg)
	if err != nil {
		return err
	}
	d, err := cst.load()
	if err != nil {
		return err
	}
	return rtrChange(func(c *rtrCfg) error {
		rtrSeed(c, d.Providers, []string{id})
		if c.Sides[s.ID] != nil {
			return nil // já escolhido antes
		}
		// o modelo lógico que leva ao mesmo modelo deste provedor, ou ao mesmo nome
		find := func(name string) string {
			if name == "" {
				return ""
			}
			for _, m := range c.Models {
				for _, r := range m.Routes {
					if r.Provider == id && rtrSame(r.Model, name) {
						return m.ID
					}
				}
			}
			if m := c.model(rtrBare(name)); m != nil {
				return m.ID
			}
			return ""
		}
		m := cfg.cstModels
		if m.Main == "" {
			if p := d.find(id); p != nil {
				m = p.cstModels
			}
		}
		c.Sides[s.ID] = &rtrSide{cstModels: cstModels{Main: find(m.Main), Opus: find(m.Opus), Sonnet: find(m.Sonnet), Haiku: find(m.Haiku), Fable: find(m.Fable), Small: find(m.Small)}}
		return nil
	})
}

// --- ligar e desligar -------------------------------------------------------------------------

// rtrCopyKeys: o provedor importado do perfil tem a chave num comando que só o Studio sabe rodar.
// O Router usa uma cópia no cofre, apagada ao desligar; o modo direto não a usa.
func rtrCopyKeys(ctx context.Context, provs []cstProvider, sides []cstSide) {
	for _, p := range provs {
		if cstKey(p.ID) != "" {
			continue
		}
		for _, s := range sides {
			h := p.Helpers[s.ID]
			if h == "" || s.usable() != nil {
				continue
			}
			k, err := s.fs.runHelper(ctx, h)
			if err != nil || cstKeyOK(k) != nil {
				continue
			}
			if old, _ := secrets.get(rtrKeyCopy(p.ID), nil); old != k {
				_ = secrets.set(rtrKeyCopy(p.ID), k)
			}
			break
		}
	}
}

// rtrFreePort: a porta fica gravada no perfil, então só é escolhida na primeira vez.
func rtrFreePort() (int, error) {
	for p := rtrPort; p < rtrPort+20; p++ {
		if ln, err := net.Listen("tcp4", rtrBase(p)[len("http://"):]); err == nil {
			_ = ln.Close()
			return p, nil
		}
	}
	return 0, errors.New("não achei uma porta livre para o Router")
}

func rtrTurnOn(ctx context.Context) error {
	if !rtrSupported {
		return errors.New("o Beth Studio Router não existe neste sistema")
	}
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	sides := cstSides(ctx)
	var first []string
	for _, s := range sides { // o que está em uso entra no cadastro
		if s.usable() == nil && s.Exists {
			b, err := s.fs.read(s.Profile + "/settings.json")
			if err != nil {
				return err
			}
			cfg, err := cstReadCfg(b)
			if err != nil {
				return err
			}
			id, err := cstImport(s.ID, cfg)
			if err != nil {
				return err
			}
			if id != "" {
				first = append(first, id)
			}
		}
	}
	d, err := cst.load()
	if err != nil {
		return err
	}
	if len(d.Providers) == 0 {
		return errors.New("cadastre um provedor antes de ligar o Router")
	}
	rtrCopyKeys(ctx, d.Providers, sides)
	if t, _ := secrets.get(rtrTokenKey, nil); t == "" {
		if err := secrets.set(rtrTokenKey, "bsr-"+randomToken()); err != nil {
			return err
		}
		c.TokenRev++
	}
	if c.Port != 0 && !c.applied() { // a porta de antes foi tomada, e nenhum perfil aponta para ela
		t, _ := secrets.get(rtrTokenKey, nil)
		if _, err := rtrStatus(ctx, c.Port, t); errors.Is(err, errRtrForeign) {
			c.Port = 0
		}
	}
	if c.Port == 0 {
		if c.Port, err = rtrFreePort(); err != nil {
			return err
		}
	}
	if err := rtrChange(func(x *rtrCfg) error {
		x.On, x.Port, x.TokenRev = true, c.Port, c.TokenRev
		x.WSL = rtrFirewallOK(c.Port)
		rtrSeed(x, d.Providers, first)
		if len(x.Models) == 0 {
			return errors.New("nenhum provedor tem um modelo")
		}
		return nil
	}); err != nil {
		return err
	}
	undo := func(err error) error {
		for _, s := range sides {
			if s.usable() == nil && s.Exists {
				_ = rtrSideOff(ctx, s)
			}
		}
		_ = rtrChange(func(x *rtrCfg) error { x.On = false; return nil })
		rtrForgetKeys(d.Providers)
		return err
	}
	rtrKeep.lim.Reset()
	if err := rtrKeep.ensure(ctx); err != nil {
		return undo(fmt.Errorf("%w. Nada mudou no perfil", err))
	}
	for _, s := range sides {
		if s.Kind == "wsl" {
			continue
		}
		b, err := s.fs.read(s.Profile + "/settings.json")
		if err == nil {
			err = rtrAdopt(s, b)
		}
		if err == nil {
			err = rtrSideOn(ctx, s)
		}
		if err != nil {
			return undo(err)
		}
		rtrNoteSide(s.ID, nil)
	}
	rtrSyncLocked(ctx) // o WSL: um lado que não deu fica no modo direto, com o motivo na tela
	eventsLog.note("studio", "CLAUDE_ROUTER ligado porta=%d", c.Port)
	return nil
}

// rtrRefreshKeys relê as chaves dos provedores importados (o comando pode ter outra agora).
func rtrRefreshKeys(ctx context.Context) {
	if d, err := cst.load(); err == nil {
		rtrCopyKeys(ctx, d.Providers, cstSides(ctx))
	}
}

func rtrForgetKeys(provs []cstProvider) {
	for _, p := range provs {
		if k, _ := secrets.get(rtrKeyCopy(p.ID), nil); k != "" {
			_ = secrets.set(rtrKeyCopy(p.ID), "")
		}
	}
}

// rtrTurnOff não depende do proxy. Um WSL desligado agora é devolvido quando for ligado.
func rtrTurnOff(ctx context.Context) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	defer cstPanesReset()
	// primeiro o perfil: enquanto ele aponta para o Router, o Router fica de pé
	var bad, lost error
	for _, s := range cstSides(ctx) {
		if x := c.Sides[s.ID]; x == nil || !x.Applied || !s.Running {
			continue
		}
		if err := rtrSideOff(ctx, s); errors.Is(err, errRtrNoCopy) || errors.Is(err, errRtrNoDirect) {
			lost = fmt.Errorf("%s: %w", s.Label, err)
		} else if err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s: %w", s.Label, err))
		}
	}
	if bad != nil {
		return bad
	}
	if err := rtrChange(func(c *rtrCfg) error { c.On = false; return nil }); err != nil {
		return err
	}
	rtrSideErrs.Lock()
	rtrSideErrs.m = map[string]error{}
	rtrSideErrs.Unlock()
	if d, err := cst.load(); err == nil {
		rtrForgetKeys(d.Providers)
	}
	_ = rtrKeep.set(rtrInfo{}, nil)
	eventsLog.note("studio", "CLAUDE_ROUTER desligado")
	return lost
}

// --- o que cada provedor tem --------------------------------------------------------------------

var rtrCollecting sync.Mutex

// rtrCollect lê o /v1/models de quem está no prazo; force = de todos. Quem foi lido entra na fila dos
// modelos de nome idêntico.
func rtrCollect(ctx context.Context, force bool) {
	if !rtrCollecting.TryLock() {
		return
	}
	defer rtrCollecting.Unlock()
	s, err := rtrSnapNow()
	if err != nil || !s.cfg.On {
		return
	}
	now := time.Now()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var read []string
	for _, p := range s.provs {
		l := s.lists[p.ID]
		due := l.Tried == 0 || now.Sub(time.Unix(l.Tried, 0)) > rtrListEvery || l.Err != "" && now.Sub(time.Unix(l.Tried, 0)) > rtrListRetry
		if _, busy := rtrReading.Load(p.ID); busy || s.keys[p.ID] == "" || !force && !due {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rtrRead(ctx, p, s.keys[p.ID]) {
				mu.Lock()
				read = append(read, p.ID)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if rtrAutoJoin(read...) {
		rtrSyncSides(ctx)
	}
}

// rtrNoteList guarda a lista; a falha não apaga a anterior.
func rtrNoteList(id string, ms []rtrListed, err error, now time.Time) {
	rtrMu.Lock()
	defer rtrMu.Unlock()
	all := rtrLoadLists()
	l := all[id]
	l.Tried, l.Err = now.Unix(), ""
	if err != nil {
		l.Err = err.Error()
	} else {
		l.At, l.Models = now.Unix(), ms
	}
	all[id] = l
	if b, err := json.Marshal(all); err == nil {
		_ = writeDurablePerm(rtrListsPath(), b, 0o600)
	}
}

// rtrForgetList: o provedor mudou de API ou de servidor, e a lista era do outro.
func rtrForgetList(id string) {
	rtrMu.Lock()
	defer rtrMu.Unlock()
	all := rtrLoadLists()
	if _, ok := all[id]; !ok {
		return
	}
	delete(all, id)
	if b, err := json.Marshal(all); err == nil {
		_ = writeDurablePerm(rtrListsPath(), b, 0o600)
	}
}

// rtrListURLs: onde procurar a lista, sempre no mesmo servidor (a chave vai junto). Vários
// provedores servem o formato do Claude em /anthropic e a lista um nível acima.
func rtrListURLs(base string) []string {
	out := []string{base + "/v1/models"}
	if u, err := url.Parse(base); err == nil && strings.HasSuffix(u.Path, "/anthropic") {
		out = append(out, strings.TrimSuffix(base, "/anthropic")+"/v1/models")
	}
	return out
}

func rtrFetchModels(ctx context.Context, p cstProvider, key string) ([]rtrListed, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	claude := func(h http.Header) {
		cstHeaders(h, key)
		h.Set("Anthropic-Version", "2023-06-01")
	}
	if p.openai() {
		ms, _, err := rtrFetchList(ctx, openaibridge.URL(p.BaseURL, "/models"), func(h http.Header) { rtrOpenAIHeaders(h, key, false) })
		out := []rtrListed{}
		for _, m := range ms {
			if openaibridge.TextModel(m.ID) {
				out = append(out, m)
			}
		}
		rtrKnown(p, out)
		if err == nil && len(out) == 0 {
			err = errors.New("a lista não tem nenhum modelo de texto")
		}
		return out, err
	}
	var last error
	for _, u := range rtrListURLs(p.BaseURL) {
		ms, more, err := rtrFetchList(ctx, u, claude)
		if err == nil && more { // paginada, como a da Anthropic
			if all, _, err := rtrFetchList(ctx, u+"?limit=1000", claude); err == nil {
				ms = all
			}
		}
		if err == nil {
			ms = rtrTrimPrefix(p, ms)
			rtrDetails(ctx, p, ms)
			return ms, nil
		}
		if last == nil || errors.Is(err, errRtrKey) {
			last = err
		}
	}
	return nil, last
}

// rtrTrimPrefix deixa os nomes como a documentação do provedor manda usar (cstCatalogItem.listPrefix).
func rtrTrimPrefix(p cstProvider, ms []rtrListed) []rtrListed {
	c := cstServerOf(p.BaseURL)
	if c == nil || c.listPrefix == "" {
		return ms
	}
	out := []rtrListed{}
	seen := map[string]bool{}
	for _, m := range ms {
		if m.ID = strings.TrimPrefix(m.ID, c.listPrefix); m.ID != "" && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	return out
}

var errRtrKey = errors.New("o provedor recusou a chave")

func rtrFetchList(ctx context.Context, u string, head func(http.Header)) ([]rtrListed, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, errors.New("endereço inválido")
	}
	head(req.Header)
	res, err := cstHTTP.Do(req)
	if err != nil {
		return nil, false, errors.New(strings.TrimSuffix(cstNetErr(err), "."))
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403:
		return nil, false, errRtrKey
	case res.StatusCode == 404 || res.StatusCode == 405:
		return nil, false, errors.New("o provedor não publica a lista de modelos")
	case res.StatusCode != 200:
		return nil, false, fmt.Errorf("o provedor respondeu com erro %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, false, errors.New("a lista não chegou inteira")
	}
	return rtrParseList(b)
}

func rtrParseList(b []byte) ([]rtrListed, bool, error) {
	type item struct {
		ID      string  `json:"id"`
		Display string  `json:"display_name"`
		Name    string  `json:"name"`
		C1      float64 `json:"context_length"`
		C2      float64 `json:"context_window"`
		C3      float64 `json:"max_input_tokens"`
		// como vierem: um campo de outro feitio não pode derrubar a lista
		Limit json.RawMessage `json:"limit"`
		Type  json.RawMessage `json:"type"`
		API   json.RawMessage `json:"api"`
	}
	var r struct {
		Data []item `json:"data"`
		More bool   `json:"has_more"`
	}
	bad := errors.New("a lista veio num formato desconhecido")
	if json.Unmarshal(b, &r) != nil && json.Unmarshal(b, &r.Data) != nil || r.Data == nil {
		return nil, false, bad
	}
	out := []rtrListed{}
	seen := map[string]bool{}
	for _, i := range r.Data {
		if !cstModelRe.MatchString(i.ID) || seen[i.ID] || len(out) >= 5000 {
			continue
		}
		seen[i.ID] = true
		var lim struct {
			Context float64 `json:"context"`
			Input   float64 `json:"input"`
			Output  float64 `json:"output"`
		}
		_ = json.Unmarshal(i.Limit, &lim)
		if lim.Input > 0 && lim.Input < lim.Context { // a conversa cabe só na parte da entrada
			lim.Context = lim.Input
		}
		l := rtrListed{ID: i.ID, Context: int(max(i.C1, i.C2, i.C3, lim.Context)), Output: int(lim.Output), Unfit: rtrUnfit(i.Type, i.API)}
		if n := firstStr(i.Display, i.Name); n != i.ID && len(n) <= 120 {
			l.Name = n
		}
		if l.Context < 1000 || l.Context > 20_000_000 {
			l.Context = 0
		}
		if l.Output < 256 || l.Output > 20_000_000 {
			l.Output = 0
		}
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, false, errors.New("a lista veio vazia")
	}
	return out, r.More, nil
}
