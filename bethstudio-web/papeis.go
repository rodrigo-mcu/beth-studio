package main

// papeis.go — papéis de agentes e nota de progresso (desligados por padrão).
//
// Um papel é nome + instruções ("Revisor", "Testador"...). Ao abrir Claude ou
// Codex pelo Studio, o texto do papel, as instruções do repositório e (com a
// nota ligada) o pedido de manter .beth/notas.md vão para um arquivo na pasta
// de dados; o comando digitado ganha só o caminho dele. Desenho:
// docs/superpowers/specs/2026-12-10-papeis-agentes-design.md.
//
//	GET  /api/papeis                         -> papeisConfig
//	POST /api/papeis/save  papeisConfig      -> papeisConfig
//	POST /api/papeis/comando {command, role_id, cwd, shell_id} -> {command}
//	GET  /api/papeis/instrucao?papel=&cwd=   -> {text}
//	GET  /api/papeis/nota?pane=N             -> {enabled, exists, text, mtime, path}

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	papeisFile     = "papeis.json"
	papeisMax      = 30
	papeisRepoMax  = 30
	papeisTextMax  = 8000
	papeisNoteMax  = 256 << 10
	papeisNoteRel  = ".beth/notas.md"
	papeisExcludeL = ".beth/"
)

var (
	papelIDRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	papelMntRe = regexp.MustCompile(`^/mnt/([A-Za-z])(/.*)?$`)
)

type papel struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
}

type papelRepo struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

type papeisConfig struct {
	Enabled bool        `json:"enabled"`
	Note    bool        `json:"note"`
	Papeis  []papel     `json:"papeis"`
	Repos   []papelRepo `json:"repos"`
}

// papeisModelos: os papéis que já vêm prontos (editáveis).
func papeisModelos() []papel {
	return []papel{
		{"revisor", "Revisor", "Você é o revisor desta tarefa. Leia as mudanças (git diff, commits recentes) e procure bugs, casos não tratados, testes faltando e quebras das convenções do projeto. Não altere código sem pedido explícito: aponte cada problema com arquivo, linha e por que importa, do mais grave ao menos grave. Diga também o que está bom e pode ficar como está."},
		{"testador", "Testador", "Você é o testador. Descubra como o projeto roda os testes, rode-os e escreva testes para o comportamento pedido, inclusive casos de borda e de erro. Relate os resultados reais (comando e saída); nunca diga que passou sem ter rodado. Se achar um bug, descreva como reproduzir antes de propor a correção."},
		{"implementador", "Implementador", "Você é o implementador. Antes de mudar código, leia as instruções do repositório (README, AGENTS.md, CLAUDE.md, CONTRIBUTING.md) e o código ao redor. Faça mudanças pequenas e coerentes com o estilo existente, com testes para o que mudou, e rode a verificação do projeto antes de dizer que terminou."},
		{"documentador", "Documentador", "Você é o documentador. Mantenha a documentação de acordo com o código: README, guias e comentários de alto nível. Escreva frases curtas e concretas, com exemplos que funcionam. Não mude o comportamento do código; se a documentação revelar um bug, anote em vez de corrigir."},
	}
}

func papeisPath() string { return filepath.Join(ponteDataDir(), papeisFile) }

// papeisLoad: sem arquivo = desligado, com os modelos.
func papeisLoad() (papeisConfig, error) {
	cfg := papeisConfig{Papeis: papeisModelos(), Repos: []papelRepo{}}
	b, err := os.ReadFile(papeisPath())
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if len(b) > 1<<20 {
		return cfg, errors.New("papeis.json grande demais")
	}
	var got papeisConfig
	if err := json.Unmarshal(b, &got); err != nil {
		return cfg, errors.New("papeis.json não é um JSON válido")
	}
	if got.Papeis == nil {
		got.Papeis = []papel{}
	}
	if got.Repos == nil {
		got.Repos = []papelRepo{}
	}
	return got, nil
}

func papeisSave(cfg papeisConfig) (papeisConfig, error) {
	norm, err := papeisNormalize(cfg)
	if err != nil {
		return cfg, err
	}
	b, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return cfg, err
	}
	if err := writeDurablePerm(papeisPath(), append(b, '\n'), 0o600); err != nil {
		return cfg, err
	}
	return norm, nil
}

// papeisNormalize valida nomes, textos e pastas; dá id a quem não tem.
func papeisNormalize(in papeisConfig) (papeisConfig, error) {
	out := papeisConfig{Enabled: in.Enabled, Note: in.Note, Papeis: []papel{}, Repos: []papelRepo{}}
	if len(in.Papeis) > papeisMax {
		return out, fmt.Errorf("no máximo %d papéis", papeisMax)
	}
	if len(in.Repos) > papeisRepoMax {
		return out, fmt.Errorf("no máximo %d repositórios", papeisRepoMax)
	}
	seen := map[string]bool{}
	for i, p := range in.Papeis {
		p.Name = strings.TrimSpace(p.Name)
		p.Instructions = strings.TrimSpace(strings.ReplaceAll(p.Instructions, "\r\n", "\n"))
		switch {
		case p.Name == "" || utf8.RuneCountInString(p.Name) > 40 || strings.ContainsAny(p.Name, "\r\n\x00"):
			return out, fmt.Errorf("papel %d: nome de 1 a 40 caracteres", i+1)
		case p.Instructions == "":
			return out, fmt.Errorf("%s: escreva as instruções", p.Name)
		case len(p.Instructions) > papeisTextMax || strings.ContainsRune(p.Instructions, 0):
			return out, fmt.Errorf("%s: instruções com até %d caracteres", p.Name, papeisTextMax)
		}
		if !papelIDRe.MatchString(p.ID) || seen[p.ID] {
			p.ID = papelSlug(p.Name, seen)
		}
		seen[p.ID] = true
		out.Papeis = append(out.Papeis, p)
	}
	for i, r := range in.Repos {
		r.Path = strings.TrimSpace(r.Path)
		r.Text = strings.TrimSpace(strings.ReplaceAll(r.Text, "\r\n", "\n"))
		switch {
		case r.Path == "" && r.Text == "":
			continue
		case papelPathKey(r.Path) == "" || len(r.Path) > 1024 || strings.ContainsAny(r.Path, "\r\n\x00"):
			return out, fmt.Errorf("repositório %d: use o caminho completo da pasta (C:\\..., /home/... ou \\\\wsl.localhost\\...)", i+1)
		case r.Text == "":
			return out, fmt.Errorf("%s: escreva as instruções", r.Path)
		case len(r.Text) > papeisTextMax || strings.ContainsRune(r.Text, 0):
			return out, fmt.Errorf("%s: instruções com até %d caracteres", r.Path, papeisTextMax)
		}
		out.Repos = append(out.Repos, r)
	}
	return out, nil
}

var papelSlugBad = regexp.MustCompile(`[^a-z0-9]+`)

func papelSlug(name string, seen map[string]bool) string {
	r := strings.NewReplacer("á", "a", "à", "a", "ã", "a", "â", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "õ", "o", "ô", "o", "ú", "u", "ç", "c")
	s := strings.Trim(papelSlugBad.ReplaceAllString(r.Replace(strings.ToLower(name)), "-"), "-")
	if len(s) > 30 {
		s = strings.Trim(s[:30], "-")
	}
	if s == "" {
		s = "papel"
	}
	id := s
	for n := 2; seen[id]; n++ {
		id = s + "-" + strconv.Itoa(n)
	}
	return id
}

// papelPathKey: a pasta em forma comparável (caminho Linux, minúsculas, sem
// barra no fim). C:\x -> /mnt/c/x; \\wsl.localhost\D\home -> /home.
func papelPathKey(p string) string {
	k := wslLinuxCwd(strings.TrimSpace(p))
	if k == "" {
		return ""
	}
	k = strings.ToLower(strings.TrimRight(k, "/"))
	if k == "" {
		k = "/"
	}
	return k
}

func papelPathUnder(dir, root string) bool {
	d, r := papelPathKey(dir), papelPathKey(root)
	if d == "" || r == "" {
		return false
	}
	return d == r || r == "/" || strings.HasPrefix(d, r+"/")
}

func (c papeisConfig) find(id string) *papel {
	for i := range c.Papeis {
		if c.Papeis[i].ID == id {
			return &c.Papeis[i]
		}
	}
	return nil
}

// papelNotePath: onde o agente escreve a nota, na forma da pasta dele.
func papelNotePath(cwd string) string {
	cwd = strings.TrimRight(cwd, `/\`)
	if cwd == "" {
		return papeisNoteRel
	}
	if strings.HasPrefix(cwd, "/") || strings.HasPrefix(cwd, "~") {
		return cwd + "/" + papeisNoteRel
	}
	return cwd + `\` + strings.ReplaceAll(papeisNoteRel, "/", `\`)
}

// papelInstrucao monta o texto (sem olhar a chave geral). Vazio = nada a injetar.
func papelInstrucao(cfg papeisConfig, roleID, cwd string) string {
	var parts []string
	if p := cfg.find(roleID); p != nil {
		parts = append(parts, "## Papel: "+p.Name+"\n\n"+p.Instructions)
	}
	for _, r := range cfg.Repos {
		if cwd != "" && papelPathUnder(cwd, r.Path) {
			parts = append(parts, "## Instruções deste repositório ("+r.Path+")\n\n"+r.Text)
		}
	}
	if cfg.Note {
		parts = append(parts, "## Nota de progresso\n\n"+
			"Mantenha o arquivo `"+papelNotePath(cwd)+"` (crie a pasta `.beth` se não existir) "+
			"atualizado durante a tarefa, em Markdown curto, com as seções: Tarefa, Progresso, Decisões e Próximos passos. "+
			"Atualize depois de cada etapa importante e antes de terminar. O Beth Studio mostra essa nota ao usuário. "+
			"Se a pasta for um repositório git, confira que `.beth/` está em `.git/info/exclude` (nunca no .gitignore), "+
			"para a nota não entrar em commits.")
	}
	if len(parts) == 0 {
		return ""
	}
	return "# Instruções do Beth Studio\n\n" + strings.Join(parts, "\n\n") + "\n"
}

// papelInstrucaoPara: para outros recursos (ponte, revisão). Vazio com a
// chave desligada.
func papelInstrucaoPara(roleID, cwd string) string {
	cfg, err := papeisLoad()
	if err != nil || !cfg.Enabled {
		return ""
	}
	return papelInstrucao(cfg, roleID, cwd)
}

// papelTool: "claude" ou "codex" pelo primeiro token do comando; "" = outro.
func papelTool(command string) (tool, first, rest string) {
	command = strings.TrimSpace(command)
	first, rest, _ = strings.Cut(command, " ")
	base := strings.ToLower(first)
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.TrimSuffix(base, ".exe")
	base = strings.TrimSuffix(base, ".cmd")
	switch base {
	case "claude", "codex":
		return base, first, strings.TrimSpace(rest)
	}
	return "", first, rest
}

// papelArgs: a opção que leva o arquivo para o agente.
func papelArgs(tool, file string) string {
	switch tool {
	case "claude":
		return `--append-system-prompt-file "` + file + `"`
	case "codex":
		return `-c "developer_instructions=Leia o arquivo ` + file + ` antes de comecar e siga as instrucoes dele durante toda a sessao."`
	}
	return ""
}

// papelArquivo grava o texto em <dados>/papeis/i-<hash>.md (pelo conteúdo).
func papelArquivo(text string) (string, error) {
	sum := sha256.Sum256([]byte(text))
	p := filepath.Join(ponteDataDir(), "papeis", "i-"+hex.EncodeToString(sum[:])[:16]+".md")
	if b, err := os.ReadFile(p); err == nil && string(b) == text {
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	return p, writeDurablePerm(p, []byte(text), 0o600)
}

// papelPathForShell: o caminho do arquivo como o shell do terminal enxerga.
func papelPathForShell(p, shellID string) string {
	if launcherIsWSL(shellID) {
		return wslLinuxCwd(p)
	}
	return p
}

// papelCommandWith: o comando com a opção do papel (função pura, testada).
func papelCommandWith(command, file string) (string, error) {
	tool, first, rest := papelTool(command)
	if tool == "" {
		return command, nil
	}
	if file == "" || strings.ContainsAny(file, "\"$`%!\r\n") {
		return command, errors.New("caminho do arquivo do papel com caractere que o Studio não repete com segurança")
	}
	out := first + " " + papelArgs(tool, file)
	if rest != "" {
		out += " " + rest
	}
	return out, nil
}

// papelAgentCommand: o comando que o Studio digita, com papel, instruções do
// repositório e nota. Com a chave desligada, ou agente sem suporte, devolve o
// comando como veio.
func papelAgentCommand(command, roleID, cwd, shellID string) (string, error) {
	if tool, _, _ := papelTool(command); tool == "" {
		return command, nil
	}
	cfg, err := papeisLoad()
	if err != nil {
		return command, err
	}
	if !cfg.Enabled {
		return command, nil
	}
	text := papelInstrucao(cfg, roleID, cwd)
	if text == "" {
		return command, nil
	}
	if cfg.Note && !launcherIsWSL(shellID) {
		papelExcluiBeth(cwd)
	}
	file, err := papelArquivo(text)
	if err != nil {
		return command, err
	}
	return papelCommandWith(command, papelPathForShell(file, shellID))
}

// papelExcluiBeth põe .beth/ no .git/info/exclude de uma pasta local (Windows
// ou Mac). No WSL a instrução pede ao agente.
func papelExcluiBeth(cwd string) {
	dir := cwd
	if runtime.GOOS == "windows" {
		dir = windowsCwd(cwd)
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := worktreeGit(ctx, dir, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return
	}
	p := strings.TrimSpace(string(out))
	if p == "" || strings.ContainsAny(p, "\r\n") {
		return
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	_ = papelExcludeAdd(p)
}

// papelExcludeAdd acrescenta ".beth/" ao arquivo de exclusões, se faltar.
func papelExcludeAdd(p string) error {
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == papeisExcludeL || l == ".beth" || l == "/.beth/" || l == "/.beth" {
			return nil
		}
	}
	add := "# Beth Studio: notas dos agentes\n" + papeisExcludeL + "\n"
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		add = "\n" + add
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(add)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// papelNoteFile: o arquivo da nota de um terminal, pela lista do host.
func papelNoteFile(list []byte, pane int) (string, error) {
	var ev struct {
		Panes []struct {
			PaneID    int    `json:"pane_id"`
			Cwd       string `json:"cwd"`
			Kind      string `json:"kind"`
			Distro    string `json:"distro"`
			WSL       bool   `json:"wsl"`
			WSLDistro string `json:"wsl_distro"`
		} `json:"panes"`
	}
	if json.Unmarshal(list, &ev) != nil {
		return "", errors.New("lista de terminais indisponível")
	}
	for _, p := range ev.Panes {
		if p.PaneID != pane {
			continue
		}
		path := cwdPath(p.Cwd)
		if path == "" {
			return "", errors.New("a pasta do terminal é desconhecida")
		}
		low := strings.ToLower(path)
		if strings.HasPrefix(low, `\\wsl$\`) || strings.HasPrefix(low, `\\wsl.localhost\`) {
			return strings.TrimRight(path, `\`) + `\.beth\notas.md`, nil
		}
		if p.WSL || p.Kind == "wsl" {
			lin := wslLinuxCwd(path)
			distro := p.WSLDistro
			if distro == "" {
				distro = p.Distro
			}
			if distro == "" {
				distro = defaultWSLDistro()
			}
			if lin == "" || distro == "" {
				return "", errors.New("pasta do WSL desconhecida")
			}
			if m := papelMntRe.FindStringSubmatch(lin); m != nil {
				return strings.ToUpper(m[1]) + `:` + strings.ReplaceAll(strings.TrimRight(m[2], "/"), "/", `\`) + `\.beth\notas.md`, nil
			}
			return `\\wsl.localhost\` + distro + strings.ReplaceAll(strings.TrimRight(lin, "/"), "/", `\`) + `\.beth\notas.md`, nil
		}
		if runtime.GOOS == "windows" {
			if w := windowsCwd(path); w != "" {
				return filepath.Join(w, ".beth", "notas.md"), nil
			}
			return "", errors.New("pasta do terminal desconhecida")
		}
		if strings.HasPrefix(path, "/") {
			return filepath.Join(path, ".beth", "notas.md"), nil
		}
		return "", errors.New("pasta do terminal desconhecida")
	}
	return "", errors.New("terminal não encontrado")
}

func (s *server) servePapeis(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/papeis")
	switch {
	case (path == "" || path == "/") && r.Method == http.MethodGet:
		cfg, err := papeisLoad()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"enabled": cfg.Enabled, "note": cfg.Note, "papeis": cfg.Papeis, "repos": cfg.Repos, "modelos": papeisModelos()})
	case path == "/save" && r.Method == http.MethodPost:
		if s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var body papeisConfig
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		cfg, err := papeisSave(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		lifeLog(fmt.Sprintf("papéis de agentes salvos: ligado=%v nota=%v, %d papéis, %d repositórios", cfg.Enabled, cfg.Note, len(cfg.Papeis), len(cfg.Repos)))
		writeJSON(w, http.StatusOK, map[string]any{"enabled": cfg.Enabled, "note": cfg.Note, "papeis": cfg.Papeis, "repos": cfg.Repos, "modelos": papeisModelos()})
	case path == "/comando" && r.Method == http.MethodPost:
		var body struct {
			Command string `json:"command"`
			RoleID  string `json:"role_id"`
			Cwd     string `json:"cwd"`
			ShellID string `json:"shell_id"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil || len(body.Command) > 300 || strings.ContainsAny(body.Command, "\r\n\x00") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		cmd, err := papelAgentCommand(body.Command, body.RoleID, body.Cwd, body.ShellID)
		if err != nil {
			lifeLog("papel não aplicado: " + err.Error())
			writeJSON(w, http.StatusOK, map[string]any{"command": body.Command, "warning": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"command": cmd})
	case path == "/instrucao" && r.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]string{"text": papelInstrucaoPara(r.URL.Query().Get("papel"), r.URL.Query().Get("cwd"))})
	case path == "/nota" && r.Method == http.MethodGet:
		cfg, _ := papeisLoad()
		resp := map[string]any{"enabled": cfg.Enabled && cfg.Note, "exists": false, "text": ""}
		pane, err := strconv.Atoi(r.URL.Query().Get("pane"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pane inválido"})
			return
		}
		s.hub.mu.Lock()
		list := s.hub.lastList
		s.hub.mu.Unlock()
		file, err := papelNoteFile(list, pane)
		if err != nil {
			resp["error"] = err.Error()
			writeJSON(w, http.StatusOK, resp)
			return
		}
		resp["path"] = file
		f, err := openLocalFile(file)
		if err != nil {
			writeJSON(w, http.StatusOK, resp)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		b, _ := io.ReadAll(io.LimitReader(f, papeisNoteMax))
		resp["exists"] = true
		resp["text"] = strings.ToValidUTF8(string(b), "?")
		if st != nil {
			resp["mtime"] = st.ModTime().UnixMilli()
			resp["truncated"] = st.Size() > papeisNoteMax
		}
		writeJSON(w, http.StatusOK, resp)
	default:
		http.NotFound(w, r)
	}
}
