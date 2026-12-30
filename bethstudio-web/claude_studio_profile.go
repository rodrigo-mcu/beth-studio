package main

// claude_studio_profile.go — a pasta do perfil do Claude Studio: ler e regravar o
// settings.json, o arquivo da chave e o comando `claude-studio`, no Windows, no WSL e no
// Mac/Linux.
//
// Trava: só se escreve em ~/.claude-silk ou ~/.claude-studio, e só se o caminho de verdade
// (depois dos atalhos) não cair em ~/.claude. Vale no Go e, no WSL, no script que grava.
//
// No WSL a gravação passa por wsl.exe com o conteúdo na entrada padrão: pelo caminho de rede
// não dá para criar um arquivo 0600. A chave nunca vai na linha de comando.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	cstProfileSilk = ".claude-silk"
	cstProfileOwn  = ".claude-studio"
	cstCommandName = "claude-studio"
	cstCommandMark = "beth-studio:claude-studio"
)

func cstProfileOK(name string) bool { return name == cstProfileSilk || name == cstProfileOwn }

var errCstProfile = errors.New("o Claude Studio só grava na pasta própria dele, nunca em ~/.claude")

// --- settings.json, sem perder a ordem nem o resto ----------------------------------

type jsonObj struct {
	keys []string
	vals map[string]json.RawMessage
}

func parseJSONObj(b []byte) (*jsonObj, error) {
	o := &jsonObj{vals: map[string]json.RawMessage{}}
	b = bytes.TrimSpace(stripBOM(b))
	if len(b) == 0 {
		return o, nil
	}
	bad := errors.New("o settings.json do perfil não é um JSON válido: nada foi alterado")
	if !json.Valid(b) || b[0] != '{' {
		return nil, bad
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	_, _ = dec.Token()
	for dec.More() {
		t, err := dec.Token()
		k, ok := t.(string)
		var raw json.RawMessage
		if err != nil || !ok || dec.Decode(&raw) != nil {
			return nil, bad
		}
		if _, dup := o.vals[k]; !dup {
			o.keys = append(o.keys, k)
		}
		o.vals[k] = raw
	}
	return o, nil
}

func (o *jsonObj) set(k string, raw json.RawMessage) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = raw
}

func (o *jsonObj) del(k string) {
	if _, ok := o.vals[k]; !ok {
		return
	}
	delete(o.vals, k)
	for i := range o.keys {
		if o.keys[i] == k {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			return
		}
	}
}

func jsonStr(s string) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return bytes.TrimSpace(b.Bytes())
}

func (o *jsonObj) str(k string) string {
	var s string
	if json.Unmarshal(o.vals[k], &s) != nil {
		// número ou booleano solto em env: o texto dele
		if raw := string(o.vals[k]); raw != "" && raw != "null" && raw[0] != '{' && raw[0] != '[' {
			return raw
		}
		return ""
	}
	return s
}

func (o *jsonObj) setStr(k, v string) {
	if _, ok := o.vals[k]; ok && o.str(k) == v {
		return
	}
	o.set(k, jsonStr(v))
}

func (o *jsonObj) bytes() []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonStr(k))
		b.WriteByte(':')
		b.Write(o.vals[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}

func (o *jsonObj) pretty() []byte {
	var out bytes.Buffer
	_ = json.Indent(&out, o.bytes(), "", "  ")
	out.WriteByte('\n')
	return out.Bytes()
}

const (
	envBase    = "ANTHROPIC_BASE_URL"
	envContext = "CLAUDE_CODE_MAX_CONTEXT_TOKENS"
	envOutput  = "CLAUDE_CODE_MAX_OUTPUT_TOKENS"
	envCompact = "CLAUDE_CODE_AUTO_COMPACT_WINDOW"
	envSearch  = "ENABLE_TOOL_SEARCH"
	envHeaders = "ANTHROPIC_CUSTOM_HEADERS"
	envFixed   = "CLAUDE_CODE_DISABLE_ADAPTIVE_THINKING"
	envBudget  = "MAX_THINKING_TOKENS"
)

// cstEnvKeys: as variáveis que são do provedor. O resto de env fica como está.
var cstEnvKeys = []string{envBase, "ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", envContext, envOutput,
	"ANTHROPIC_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL", envCompact, envSearch, envHeaders, envHints, envFixed, envBudget, "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}

// cstTopKeys: as chaves de fora de env que são do provedor.
var cstTopKeys = []string{"apiKeyHelper", "model", "modelPicker", "modelOverrides"}

// cstCfg: o provedor que um settings.json descreve.
type cstCfg struct {
	BaseURL string
	Helper  string
	// InlineKey: a chave escrita direto em env. Só vai para o cofre.
	InlineKey string
	// Pinned: `model` com o nome completo de um modelo (não opus, sonnet...).
	Pinned string
	Picker json.RawMessage
	// Search: ENABLE_TOOL_SEARCH
	Search string
	// Headers: ANTHROPIC_CUSTOM_HEADERS
	Headers string
	// Thinking: o perfil está com o ajuste do raciocínio (cstThinkSet)
	Thinking bool
	cstModels
}

func cstEnv(o *jsonObj) (*jsonObj, error) {
	raw := o.vals["env"]
	if len(raw) == 0 || string(raw) == "null" {
		return &jsonObj{vals: map[string]json.RawMessage{}}, nil
	}
	return parseJSONObj(raw)
}

var cstAliasRe = regexp.MustCompile(`(?i)^(default|best|opusplan|opus|sonnet|haiku|fable)(\[1m\])?$`)

func firstStr(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func cstReadCfg(b []byte) (cstCfg, error) {
	var c cstCfg
	o, err := parseJSONObj(b)
	if err != nil {
		return c, err
	}
	e, err := cstEnv(o)
	if err != nil {
		return c, err
	}
	c.BaseURL, c.Helper = e.str(envBase), o.str("apiKeyHelper")
	c.InlineKey = firstStr(e.str("ANTHROPIC_AUTH_TOKEN"), e.str("ANTHROPIC_API_KEY"))
	c.Opus, c.Sonnet = e.str("ANTHROPIC_DEFAULT_OPUS_MODEL"), e.str("ANTHROPIC_DEFAULT_SONNET_MODEL")
	c.Haiku, c.Fable = e.str("ANTHROPIC_DEFAULT_HAIKU_MODEL"), e.str("ANTHROPIC_DEFAULT_FABLE_MODEL")
	c.Small = e.str("ANTHROPIC_SMALL_FAST_MODEL")
	c.Main = firstStr(e.str("ANTHROPIC_DEFAULT_MODEL"), e.str("ANTHROPIC_MODEL"), c.Sonnet, c.Opus)
	c.Context, _ = strconv.Atoi(e.str(envContext))
	c.Output, _ = strconv.Atoi(e.str(envOutput))
	c.Search, c.Headers = e.str(envSearch), e.str(envHeaders)
	if m := o.str("model"); m != "" && !cstAliasRe.MatchString(m) {
		c.Pinned = m
	}
	c.Compact = cstCompactRead(e)
	cstThinkRead(o, e, &c)
	if p := o.vals["modelPicker"]; len(p) > 0 && p[0] == '{' {
		c.Picker = append(json.RawMessage(nil), p...)
	}
	return c, nil
}

// cstApply põe o provedor no settings.json. Variável que não vale mais fica vazia, e não
// apagada: a sessão aberta já a leu e só um valor novo a substitui.
func cstApply(old []byte, p cstProvider, helper string) ([]byte, error) {
	if p.openai() {
		return nil, errCstOpenAI
	}
	o, err := parseJSONObj(old)
	if err != nil {
		return nil, err
	}
	e, err := cstEnv(o)
	if err != nil {
		return nil, err
	}
	cstThinkClear(o, e)
	m, think := cstThinkModels(p)
	num := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	// "false" também tira os blocos que já estão no histórico da conversa. Ao sair do provedor
	// que não os aceita, vazio = o padrão do Claude; fora disso, é escolha da pessoa.
	if cstNoToolSearch(p) {
		e.setStr(envSearch, "false")
	} else if e.str(envSearch) == "false" && cstNoToolSearch(cstProvider{BaseURL: e.str(envBase)}) {
		e.setStr(envSearch, "")
	}
	if was := e.str(envHeaders); cstHeadersFor(was, p) != was {
		e.setStr(envHeaders, cstHeadersFor(was, p))
	}
	if e.str(envHints) != "" && rtrHelperRe.MatchString(o.str("apiKeyHelper")) { // só o Router as pede
		e.setStr(envHints, "")
	}
	e.setStr(envBase, p.BaseURL)
	e.setStr("ANTHROPIC_DEFAULT_MODEL", m.Main)
	e.setStr("ANTHROPIC_DEFAULT_OPUS_MODEL", m.Opus)
	e.setStr("ANTHROPIC_DEFAULT_SONNET_MODEL", m.Sonnet)
	e.setStr("ANTHROPIC_DEFAULT_HAIKU_MODEL", m.Haiku)
	e.setStr("ANTHROPIC_DEFAULT_FABLE_MODEL", m.Fable)
	e.setStr("ANTHROPIC_SMALL_FAST_MODEL", m.Small)
	for k, v := range map[string]string{envContext: num(m.Context), envOutput: num(m.Output)} {
		if _, has := e.vals[k]; has || v != "" {
			e.setStr(k, v)
		}
	}
	// escolhas da pessoa que levam o nome de um modelo do provedor anterior
	for _, k := range []string{"ANTHROPIC_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"} {
		if v := e.str(k); v != "" && !cstAliasRe.MatchString(v) && !containsStr(m.names(), v) {
			e.setStr(k, m.Main)
		}
	}
	if w, _ := strconv.Atoi(e.str(envCompact)); w > 0 && m.Context > 0 && w > m.Context {
		e.setStr(envCompact, num(m.Context))
	}
	cstCompactSet(o, e, m.Compact)
	if v := o.str("model"); v != "" && !cstAliasRe.MatchString(v) && !containsStr(m.names(), v) {
		o.setStr("model", m.Main)
	}
	// com uma chave no ambiente o Claude não chama o apiKeyHelper
	e.setStr("ANTHROPIC_API_KEY", "")
	e.setStr("ANTHROPIC_AUTH_TOKEN", "")
	o.setStr("apiKeyHelper", helper)
	o.set("env", e.bytes())
	if len(o.vals["modelPicker"]) > 0 {
		o.set("modelPicker", cstThinkPicker(p, think))
	}
	if think {
		cstThinkSet(o, e, p)
		o.set("env", e.bytes())
	}
	return o.pretty(), nil
}

// cstNoToolSearch: pelo servidor, para valer também num provedor cadastrado à mão.
func cstNoToolSearch(p cstProvider) bool {
	for _, c := range cstCatalog {
		if c.noToolSearch && cstHost(c.BaseURL) == cstHost(p.BaseURL) {
			return true
		}
	}
	return false
}

// cstHeadersFor: os cabeçalhos extras com o deste servidor e sem os dos outros do catálogo.
// Os que a pessoa pôs ficam.
func cstHeadersFor(cur string, p cstProvider) string {
	name := func(l string) string {
		n, _, _ := strings.Cut(l, ":")
		return strings.ToLower(strings.TrimSpace(n))
	}
	ours, add := map[string]bool{}, ""
	for _, c := range cstCatalog {
		if c.header != "" {
			ours[name(c.header)] = true
			if cstHost(c.BaseURL) == cstHost(p.BaseURL) {
				add = c.header
			}
		}
	}
	var out []string
	for _, l := range strings.Split(cur, "\n") {
		if strings.TrimSpace(l) != "" && !ours[name(l)] {
			out = append(out, l)
		}
	}
	if add != "" {
		out = append(out, add)
	}
	return strings.Join(out, "\n")
}

// cstPicker: a lista do /model com os modelos do provedor.
func cstPicker(p cstProvider) json.RawMessage {
	if len(p.Picker) > 0 {
		return p.Picker
	}
	type row struct {
		Model string `json:"model"`
		Label string `json:"label"`
	}
	rows := []row{}
	for _, n := range p.names() {
		rows = append(rows, row{n, n})
	}
	b, _ := json.Marshal(map[string]any{"replaceBuiltInOptions": true, "options": rows})
	return b
}

// cstRestore devolve ao arquivo atual só o que é do provedor, como estava em prev.
func cstRestore(cur, prev []byte) ([]byte, error) {
	c, err := parseJSONObj(cur)
	if err != nil {
		return nil, err
	}
	p, err := parseJSONObj(prev)
	if err != nil {
		return nil, err
	}
	ce, err := cstEnv(c)
	if err != nil {
		return nil, err
	}
	pe, err := cstEnv(p)
	if err != nil {
		return nil, err
	}
	for _, k := range cstTopKeys {
		if v, ok := p.vals[k]; ok {
			c.set(k, v)
		} else {
			c.del(k)
		}
	}
	for _, k := range cstEnvKeys {
		if v, ok := pe.vals[k]; ok {
			ce.set(k, v)
		} else if _, has := ce.vals[k]; has {
			ce.setStr(k, "")
		}
	}
	cstCompactSet(c, ce, cstCompactRead(pe))
	if _, had := c.vals["env"]; had || len(ce.keys) > 0 {
		c.set("env", ce.bytes())
	}
	return c.pretty(), nil
}

// cstStale: o perfil está neste provedor, mas o cadastro mudou depois.
func cstStale(cfg cstCfg, p cstProvider, helper string) bool {
	return strings.TrimRight(cfg.BaseURL, "/") != p.BaseURL || cfg.full() != p.full() || (helper != "" && cfg.Helper != helper) ||
		(cstNoToolSearch(p) && cfg.Search != "false") || cstThinkWanted(p) != cfg.Thinking || cstHeadersFor(cfg.Headers, p) != cfg.Headers
}

// --- lados ------------------------------------------------------------------------

// cstSide: onde há um perfil: o Windows, cada distro do WSL, ou este Mac/Linux.
type cstSide struct {
	ID      string // windows | wsl:<distro> | local
	Kind    string // windows | wsl | local
	Distro  string
	Label   string
	Running bool
	Home    string // como o Claude desse lado vê
	Profile string // nome da pasta
	Exists  bool
	Err     string
	fs      cstFS
}

func (s cstSide) linuxPath(rel string) string { return strings.TrimRight(s.Home, "/") + "/" + rel }

// dir: a pasta do perfil, como o Claude desse lado a vê.
func (s cstSide) dir() string {
	if s.Kind == "windows" {
		return filepath.Join(s.Home, s.Profile)
	}
	return s.linuxPath(s.Profile)
}

func (s cstSide) usable() error {
	switch {
	case !s.Running:
		return fmt.Errorf("%s está desligado. Ligue-o e tente de novo", s.Label)
	case s.Err != "":
		return errors.New(s.Err)
	case !cstProfileOK(s.Profile):
		return errCstProfile
	}
	return nil
}

// cstFS: ler e gravar na pasta do usuário de um lado. rel usa "/".
type cstFS interface {
	isDir(rel string) bool
	read(rel string) ([]byte, error) // arquivo que não existe = vazio
	// write grava profile/rel de uma vez. want != nil: só se o conteúdo ainda for esse.
	// private: 0600; senão, as permissões do arquivo que já existe.
	write(ctx context.Context, profile, rel string, data []byte, want *[]byte, private bool) error
	command(ctx context.Context) (state string, err error) // "" | ours | other
	install(ctx context.Context) error
	runHelper(ctx context.Context, cmd string) (string, error)
}

// cstSides: trocável nos testes (que usam pastas temporárias).
var cstSides = func(ctx context.Context) []cstSide {
	home := windowsHomeDir()
	if runtime.GOOS != "windows" {
		if home == "" { // no Linux, windowsHomeDir não responde
			home, _ = os.UserHomeDir()
		}
		label := "Este computador"
		if runtime.GOOS == "darwin" {
			label = "Este Mac"
		}
		return []cstSide{cstFill(cstSide{ID: "local", Kind: "local", Label: label, Running: true, Home: home, fs: cstLocalFS{home}})}
	}
	out := []cstSide{cstFill(cstSide{ID: "windows", Kind: "windows", Label: "Windows", Running: true, Home: home, fs: cstLocalFS{home}})}
	distros := listWSLDistros()
	// BETHSTUDIO_CST_NO_WSL=1: um Studio de teste não lê nem importa o perfil real do WSL
	if len(distros) == 0 || os.Getenv("BETHSTUDIO_CST_NO_WSL") == "1" {
		return out
	}
	running := chatRunningDistros()
	for _, d := range distros {
		s := cstSide{ID: "wsl:" + d, Kind: "wsl", Distro: d, Label: "WSL " + d, Running: containsStr(running, d), Profile: cstProfileSilk}
		if s.Running { // o caminho de rede ligaria uma distro parada
			unc, err := ponteWSLHomeCached(ctx, d)
			if err != nil {
				s.Err = err.Error()
			} else {
				s.Home = strings.ReplaceAll(strings.TrimPrefix(unc, `\\wsl.localhost\`+d), `\`, "/")
				s.fs = cstWSLFS{distro: d, unc: unc}
				s = cstFill(s)
			}
		}
		out = append(out, s)
	}
	return out
}

// cstFill escolhe a pasta: a do claude-silk, se já existe; senão a própria.
func cstFill(s cstSide) cstSide {
	s.Profile, s.Exists = cstProfileOwn, false
	for _, n := range []string{cstProfileSilk, cstProfileOwn} {
		if s.fs.isDir(n) {
			s.Profile, s.Exists = n, true
			break
		}
	}
	return s
}

func cstSideByID(ctx context.Context, id string) (cstSide, error) {
	for _, s := range cstSides(ctx) {
		if s.ID == id {
			return s, nil
		}
	}
	return cstSide{}, errors.New("escolha onde trocar: esse lado não existe neste computador")
}

const cstMaxFile = 4 << 20

func cstReadFile(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("não consegui ler a pasta do perfil")
	}
	if st.Size() > cstMaxFile {
		return nil, errors.New("o settings.json do perfil é grande demais: nada foi alterado")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("não consegui ler o settings.json do perfil")
	}
	return b, nil
}

var (
	errCstChanged = errors.New("o settings.json mudou enquanto a troca era feita. Tente de novo")
	errCstForeign = errors.New("já existe um " + cstCommandName + " em ~/.local/bin que não é do Beth Studio. Nada foi alterado")
)

func cstRelOK(rel string) bool {
	return rel == "settings.json" || rel == cstPrevFile || rel == rtrDirectFile || cstKeyFileRe.MatchString(rel)
}

var cstKeyFileRe = regexp.MustCompile(`^beth-studio/(?:p[0-9a-f]{12}|` + rtrID + `)\.key$`)

// --- este computador (Windows, Mac, Linux) -------------------------------------------

type cstLocalFS struct{ home string }

func (f cstLocalFS) path(rel string) string { return filepath.Join(f.home, filepath.FromSlash(rel)) }

func (f cstLocalFS) isDir(rel string) bool {
	st, err := os.Stat(f.path(rel))
	return err == nil && st.IsDir()
}

func (f cstLocalFS) read(rel string) ([]byte, error) { return cstReadFile(f.path(rel)) }

// cstRealPath: o caminho sem atalhos (symlink e, no Windows, junction). A parte que ainda não
// existe é posta no fim.
func cstRealPath(p string) string {
	p = filepath.Clean(p)
	if r, err := cstFinalPath(p); err == nil {
		return r
	}
	up := filepath.Dir(p)
	if up == p {
		return p
	}
	return filepath.Join(cstRealPath(up), filepath.Base(p))
}

func cstInside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (f cstLocalFS) write(_ context.Context, profile, rel string, data []byte, want *[]byte, private bool) error {
	if !cstProfileOK(profile) || !cstRelOK(rel) {
		return errCstProfile
	}
	dir, std := cstRealPath(f.path(profile)), cstRealPath(f.path(".claude"))
	if cstInside(dir, std) || cstInside(std, dir) {
		return errCstProfile
	}
	path := f.path(profile + "/" + rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errors.New("não consegui criar a pasta do perfil")
	}
	dir = cstRealPath(f.path(profile)) // agora existe
	if _, err := os.Lstat(path); err == nil {
		path = cstRealPath(path)
	} else {
		path = filepath.Join(cstRealPath(filepath.Dir(path)), filepath.Base(path))
	}
	if !cstInside(path, dir) || cstInside(path, std) {
		return errors.New("o settings.json do perfil é um atalho para outra pasta. Nada foi alterado")
	}
	if want != nil {
		if now, err := cstReadFile(path); err != nil || !bytes.Equal(now, *want) {
			return errCstChanged
		}
	}
	perm := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil && !private {
		perm = st.Mode().Perm() | 0o600
	}
	if err := writeDurablePerm(path, data, perm); err != nil {
		return errors.New("não consegui gravar na pasta do perfil")
	}
	return nil
}

func (f cstLocalFS) commandFiles() map[string]string {
	if runtime.GOOS == "windows" {
		return map[string]string{cstCommandName + ".cmd": cstCommandCmd, cstCommandName: cstCommandSh}
	}
	return map[string]string{cstCommandName: cstCommandSh}
}

func (f cstLocalFS) command(context.Context) (string, error) {
	state := "ours"
	for name := range f.commandFiles() {
		p := f.path(".local/bin/" + name)
		if _, err := os.Lstat(p); err != nil {
			if state == "ours" {
				state = ""
			}
			continue
		}
		if b, err := os.ReadFile(p); err != nil || !bytes.Contains(b, []byte(cstCommandMark)) {
			state = "other"
		}
	}
	return state, nil
}

func (f cstLocalFS) install(ctx context.Context) error {
	if st, _ := f.command(ctx); st == "other" {
		return errCstForeign
	}
	for name, body := range f.commandFiles() {
		if err := writeDurablePerm(f.path(".local/bin/"+name), []byte(body), 0o755); err != nil {
			return errors.New("não consegui gravar em ~/.local/bin")
		}
	}
	return nil
}

func (f cstLocalFS) runHelper(ctx context.Context, cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = cstCmdExe(ctx, cmd)
	} else {
		c = exec.CommandContext(ctx, "sh", "-c", cmd)
	}
	out, err := c.Output()
	k := strings.TrimSpace(string(out))
	if err != nil || strings.Contains(k, "%") && strings.Contains(cmd, k) {
		return "", errors.New("sem chave") // variável que não existe volta como %NOME%
	}
	return k, nil
}

// --- WSL --------------------------------------------------------------------------

type cstWSLFS struct{ distro, unc string }

func (f cstWSLFS) path(rel string) string { return f.unc + `\` + strings.ReplaceAll(rel, "/", `\`) }

func (f cstWSLFS) isDir(rel string) bool {
	st, err := os.Stat(f.path(rel))
	return err == nil && st.IsDir()
}

func (f cstWSLFS) read(rel string) ([]byte, error) { return cstReadFile(f.path(rel)) }

// cstRunWSL roda um script do sh na distro, com stdin. Trocável nos testes.
var cstRunWSL = func(ctx context.Context, distro string, stdin []byte, script string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "wsl.exe", append([]string{"-d", distro, "--exec", "sh", "-c", script, "beth-studio"}, args...)...)
	hideChildWindow(&c.SysProcAttr)
	c.Stdin = bytes.NewReader(stdin)
	out, err := c.Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return string(out), ee.ExitCode(), nil
	}
	if err != nil {
		return "", -1, errors.New("não consegui falar com o WSL")
	}
	return string(out), 0, nil
}

// cstWriteScript: $1 perfil, $2 arquivo, $3 sha256 esperado ("-" = tanto faz, "novo" = não
// pode existir), $4 private|keep, $5 tamanho. O conteúdo vem na entrada padrão.
const cstWriteScript = `set -eu
umask 077
case "$1" in .claude-silk|.claude-studio) ;; *) exit 21;; esac
d="$HOME/$1"
f="$d/$2"
std=$(readlink -f "$HOME/.claude")
rd=$(readlink -f "$d")
case "$rd/" in "$std"/*) exit 21;; esac
case "$std/" in "$rd"/*) exit 21;; esac
mkdir -p "$(dirname "$f")"
rf=$(readlink -f "$f")
case "$rf" in "$rd"/*) ;; *) exit 22;; esac
case "$3" in
-) ;;
novo) [ ! -s "$rf" ] || exit 23;;
*) [ -f "$rf" ] && [ "$(sha256sum < "$rf" | cut -c1-64)" = "$3" ] || exit 23;;
esac
m=600
if [ "$4" = keep ] && [ -f "$rf" ]; then m=$(stat -c %a "$rf"); fi
t="$rf.beth-tmp"
cat > "$t"
[ "$(wc -c < "$t")" -eq "$5" ] || exit 24
chmod "$m" "$t"
mv -f "$t" "$rf"
`

func (f cstWSLFS) write(ctx context.Context, profile, rel string, data []byte, want *[]byte, private bool) error {
	if !cstProfileOK(profile) || !cstRelOK(rel) {
		return errCstProfile
	}
	sum, mode := "-", "keep"
	if want != nil {
		if sum = "novo"; len(*want) > 0 {
			h := sha256.Sum256(*want)
			sum = hex.EncodeToString(h[:])
		}
	}
	if private {
		mode = "private"
	}
	_, code, err := cstRunWSL(ctx, f.distro, data, cstWriteScript, profile, rel, sum, mode, strconv.Itoa(len(data)))
	switch {
	case err != nil:
		return err
	case code == 0:
		return nil
	case code == 21:
		return errCstProfile
	case code == 22:
		return errors.New("o settings.json do perfil é um atalho para outra pasta. Nada foi alterado")
	case code == 23:
		return errCstChanged
	}
	return fmt.Errorf("não consegui gravar na pasta do perfil no WSL (código %d)", code)
}

const cstCommandScript = `set -eu
f="$HOME/.local/bin/claude-studio"
s=
if [ -e "$f" ] || [ -L "$f" ]; then
  s=other
  if [ -f "$f" ] && grep -q 'beth-studio:claude-studio' "$f"; then s=ours; fi
fi
if [ "$1" = ver ]; then echo "estado=$s"; exit 0; fi
[ "$s" != other ] || exit 23
mkdir -p "$HOME/.local/bin"
cat > "$f.beth-tmp"
chmod 755 "$f.beth-tmp"
mv -f "$f.beth-tmp" "$f"
`

func (f cstWSLFS) command(ctx context.Context) (string, error) {
	out, code, err := cstRunWSL(ctx, f.distro, nil, cstCommandScript, "ver")
	if err != nil || code != 0 {
		return "", errors.New("não consegui falar com o WSL")
	}
	_, st, _ := strings.Cut(out, "estado=")
	return strings.TrimSpace(st), nil
}

func (f cstWSLFS) install(ctx context.Context) error {
	_, code, err := cstRunWSL(ctx, f.distro, []byte(cstCommandSh), cstCommandScript, "instalar")
	switch {
	case err != nil:
		return err
	case code == 23:
		return errCstForeign
	case code != 0:
		return errors.New("não consegui gravar em ~/.local/bin no WSL")
	}
	return nil
}

// runHelper: num bash interativo, porque a variável com a chave costuma estar no .bashrc.
// A chave sai entre duas marcas (o .bashrc pode escrever outras coisas).
func (f cstWSLFS) runHelper(ctx context.Context, cmd string) (string, error) {
	const script = `exec bash -ic 'printf "\n@beth@"; eval "$1"; printf "@beth@\n"' beth-studio "$1" 2>/dev/null`
	out, code, err := cstRunWSL(ctx, f.distro, nil, script, cmd)
	parts := strings.Split(out, "@beth@")
	if err != nil || code != 0 || len(parts) < 3 {
		return "", errors.New("sem chave")
	}
	return strings.TrimSpace(parts[1]), nil
}

// --- o comando claude-studio ----------------------------------------------------------

const cstCommandSh = `#!/bin/sh
# beth-studio:claude-studio - Claude Code com o provedor escolhido no Beth Studio.
# Usa a pasta do claude-silk, se ela existir; o claude de sempre (~/.claude) nao muda.
unset ANTHROPIC_UNIX_SOCKET CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR
d="$HOME/.claude-silk"
[ -d "$d" ] || d="$HOME/.claude-studio"
if command -v cygpath >/dev/null 2>&1; then d=$(cygpath -w "$d"); fi
CLAUDE_CONFIG_DIR="$d" exec claude "$@"
`

var cstCommandCmd = strings.ReplaceAll(`@echo off
rem beth-studio:claude-studio - Claude Code com o provedor escolhido no Beth Studio.
rem Usa a pasta do claude-silk, se ela existir; o claude de sempre nao muda.
setlocal
set "CLAUDE_CONFIG_DIR=%USERPROFILE%\.claude-silk"
if not exist "%CLAUDE_CONFIG_DIR%\" set "CLAUDE_CONFIG_DIR=%USERPROFILE%\.claude-studio"
set "ANTHROPIC_UNIX_SOCKET="
set "CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR="
if exist "%~dp0claude.exe" goto local
call claude %*
exit /b %ERRORLEVEL%
:local
"%~dp0claude.exe" %*
exit /b %ERRORLEVEL%
`, "\n", "\r\n")
