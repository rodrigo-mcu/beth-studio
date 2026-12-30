package main

// agent_commands.go — a lista do botão "/" no chat do celular: os comandos do agente
// (embutidos) mais os comandos e skills do projeto e do usuário.
//
//	GET /api/phone/commands?pane_id=N -> {"agent":"claude","commands":[…]}
//
// Claude Code: os embutidos vêm da lista do próprio Claude Code 2.1.345 (a lista do "/"
// numa sessão real, sem os de plugins); o projeto e o usuário vêm de
// .claude/commands/*.md (e uma subpasta) e .claude/skills/*/SKILL.md na pasta do
// terminal e em ~/.claude. Nome e descrição vêm do frontmatter (description,
// argument-hint; skill: name, description; user-invocable: false fica de fora).
//
// Envio ("send"): "now" = o celular manda o comando com Enter na hora (só abre um menu
// ou mostra algo, sem argumento); "box" = vai para a caixa de texto do celular para a
// pessoa completar e tocar em Enviar (aceita argumento, ou apaga/encerra algo, como
// /clear e /exit). Comando e skill do projeto/usuário vão sempre para a caixa.

import (
	"bufio"
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type agentCommand struct {
	Name   string `json:"name"` // com a barra: "/mcp"
	Desc   string `json:"desc"`
	Source string `json:"source"`         // builtin | project | user
	Hint   string `json:"hint,omitempty"` // argument-hint
	Send   string `json:"send"`           // now | box
}

// claudeBuiltins: nome, descrição curta em português, envio.
var claudeBuiltins = []agentCommand{
	{Name: "/mcp", Desc: "Servidores MCP: ver, reconectar, ligar e desligar", Send: "now"},
	{Name: "/model", Desc: "Trocar o modelo (ou /model nome)", Send: "now"},
	{Name: "/compact", Desc: "Resumir a conversa para liberar contexto (instruções opcionais)", Send: "box"},
	{Name: "/clear", Desc: "Começar uma conversa nova, com o contexto vazio", Send: "box"},
	{Name: "/resume", Desc: "Retomar uma conversa anterior", Send: "now"},
	{Name: "/context", Desc: "O que está ocupando o contexto", Send: "now"},
	{Name: "/usage", Desc: "Custo da sessão, uso do plano e atividade", Send: "now"},
	{Name: "/config", Desc: "Configurações", Send: "now"},
	{Name: "/permissions", Desc: "Regras de permissão (permitir, perguntar, negar)", Send: "now"},
	{Name: "/memory", Desc: "Editar o CLAUDE.md e a memória", Send: "now"},
	{Name: "/help", Desc: "Ajuda e comandos", Send: "now"},
	{Name: "/init", Desc: "Criar o CLAUDE.md do projeto", Send: "box"},
	{Name: "/effort", Desc: "Nível de esforço do modelo", Send: "now"},
	{Name: "/status", Desc: "Versão, conta, modelo e servidores MCP", Send: "now"},
	{Name: "/list-agents", Desc: "Subagentes e outras sessões do Claude", Send: "now"},
	{Name: "/tasks", Desc: "Tarefas em segundo plano desta sessão", Send: "now"},
	{Name: "/skills", Desc: "Skills disponíveis", Send: "now"},
	{Name: "/plugin", Desc: "Plugins do Claude Code", Send: "now"},
	{Name: "/hooks", Desc: "Hooks configurados", Send: "now"},
	{Name: "/theme", Desc: "Tema de cores", Send: "now"},
	{Name: "/output-style", Desc: "Estilo das respostas", Send: "now"},
	{Name: "/plan", Desc: "Ligar o modo de plano ou ver o plano", Send: "now"},
	{Name: "/rewind", Desc: "Voltar o código ou a conversa a um ponto anterior", Send: "now"},
	{Name: "/diff", Desc: "Painel com as mudanças não commitadas", Send: "now"},
	{Name: "/doctor", Desc: "Verificar a instalação e corrigir problemas", Send: "now"},
	{Name: "/export", Desc: "Exportar a conversa para arquivo ou área de transferência", Send: "box"},
	{Name: "/copy", Desc: "Copiar a última resposta", Send: "now"},
	{Name: "/rename", Desc: "Renomear a conversa", Send: "box"},
	{Name: "/add-dir", Desc: "Adicionar uma pasta de trabalho", Send: "box"},
	{Name: "/btw", Desc: "Pergunta paralela sem interromper o trabalho", Send: "box"},
	{Name: "/goal", Desc: "Objetivo que o Claude confere antes de parar", Send: "box"},
	{Name: "/loop", Desc: "Repetir um pedido ou comando num intervalo", Send: "box"},
	{Name: "/schedule", Desc: "Tarefas agendadas na nuvem", Send: "box"},
	{Name: "/branch", Desc: "Criar um ramo desta conversa", Send: "box"},
	{Name: "/fork", Desc: "Copiar a conversa para um agente em segundo plano", Send: "box"},
	{Name: "/recap", Desc: "Resumo de uma linha da sessão", Send: "now"},
	{Name: "/code-review", Desc: "Revisar as mudanças (code review)", Send: "box"},
	{Name: "/security-review", Desc: "Revisão de segurança das mudanças", Send: "box"},
	{Name: "/simplify", Desc: "Limpar o código alterado sem mudar o comportamento", Send: "box"},
	{Name: "/fast", Desc: "Ligar ou desligar o modo rápido", Send: "now"},
	{Name: "/autocompact", Desc: "Quando o contexto é resumido sozinho", Send: "now"},
	{Name: "/keybindings", Desc: "Atalhos de teclado", Send: "now"},
	{Name: "/statusline", Desc: "Configurar a linha de status", Send: "box"},
	{Name: "/terminal-setup", Desc: "Conferir a configuração do terminal", Send: "now"},
	{Name: "/ide", Desc: "Integração com IDEs", Send: "now"},
	{Name: "/reload-skills", Desc: "Recarregar as skills do disco", Send: "now"},
	{Name: "/reload-plugins", Desc: "Recarregar os plugins", Send: "now"},
	{Name: "/remote-control", Desc: "Controlar a sessão pelo celular ou navegador", Send: "now"},
	{Name: "/privacy-settings", Desc: "Configurações de privacidade", Send: "now"},
	{Name: "/feedback", Desc: "Mandar comentário ou relatar um bug", Send: "box"},
	{Name: "/login", Desc: "Entrar com a conta Anthropic", Send: "box"},
	{Name: "/logout", Desc: "Sair da conta Anthropic", Send: "box"},
	{Name: "/exit", Desc: "Fechar o Claude Code", Send: "box"},
}

// agentCommandSets: os embutidos de cada agente (o Codex entra aqui depois).
var agentCommandSets = map[string][]agentCommand{
	"claude": claudeBuiltins,
}

// claudeCommandDirs: onde o Claude Code lê comandos e skills (projeto primeiro).
type commandDir struct {
	root   string // a pasta que contém .claude
	source string
	config string // a própria pasta de configuração (perfil com CLAUDE_CONFIG_DIR), no lugar de root/.claude
}

// listAgentCommands: embutidos + projeto + usuário, sem repetir nome (o primeiro vence:
// projeto antes de usuário; um comando do projeto com o nome de um embutido some, como
// no Claude Code, que dá preferência ao embutido).
func listAgentCommands(agent string, dirs []commandDir) []agentCommand {
	builtins := agentCommandSets[agent]
	out := make([]agentCommand, 0, len(builtins)+16)
	seen := map[string]bool{}
	for _, c := range builtins {
		c.Source = "builtin"
		out = append(out, c)
		seen[c.Name] = true
	}
	if agent != "claude" {
		return out
	}
	var extra []agentCommand
	for _, d := range dirs {
		base := d.config
		if base == "" && d.root != "" {
			base = filepath.Join(d.root, ".claude")
		}
		if base == "" {
			continue
		}
		for _, c := range readClaudeCommandDir(base, d.source) {
			if seen[c.Name] {
				continue
			}
			seen[c.Name] = true
			extra = append(extra, c)
		}
	}
	sort.SliceStable(extra, func(i, j int) bool {
		if extra[i].Source != extra[j].Source {
			return extra[i].Source == "project"
		}
		return extra[i].Name < extra[j].Name
	})
	return append(out, extra...)
}

const maxCommandFiles = 300

func readClaudeCommandDir(base, source string) []agentCommand {
	var out []agentCommand
	cmds := filepath.Join(base, "commands")
	var files []string
	if m, _ := filepath.Glob(filepath.Join(cmds, "*.md")); m != nil {
		files = append(files, m...)
	}
	if m, _ := filepath.Glob(filepath.Join(cmds, "*", "*.md")); m != nil {
		files = append(files, m...)
	}
	for i, f := range files {
		if i >= maxCommandFiles {
			break
		}
		name := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		if !commandNameOK(name) {
			continue
		}
		fm, body := readFrontmatter(f)
		desc := fm["description"]
		if desc == "" {
			desc = firstLine(body)
		}
		out = append(out, agentCommand{Name: "/" + name, Desc: clipDesc(desc), Source: source, Hint: fm["argument-hint"], Send: "box"})
	}
	skills, _ := filepath.Glob(filepath.Join(base, "skills", "*", "SKILL.md"))
	for i, f := range skills {
		if i >= maxCommandFiles {
			break
		}
		fm, body := readFrontmatter(f)
		if strings.EqualFold(fm["user-invocable"], "false") {
			continue
		}
		name := fm["name"]
		if name == "" {
			name = filepath.Base(filepath.Dir(f))
		}
		if !commandNameOK(name) {
			continue
		}
		desc := fm["description"]
		if desc == "" {
			desc = firstLine(body)
		}
		out = append(out, agentCommand{Name: "/" + name, Desc: clipDesc(desc), Source: source, Hint: fm["argument-hint"], Send: "box"})
	}
	return out
}

func commandNameOK(n string) bool {
	if n == "" || len(n) > 80 {
		return false
	}
	for _, r := range n {
		if !(r == '-' || r == '_' || r == ':' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// readFrontmatter: os campos simples (chave: valor) do bloco --- do começo do arquivo
// e o resto. Lê no máximo 64 KiB.
func readFrontmatter(path string) (map[string]string, string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ""
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := f.Read(buf)
	text := strings.ReplaceAll(string(bytes.TrimPrefix(buf[:n], []byte("\ufeff"))), "\r\n", "\n")
	fm := map[string]string{}
	if !strings.HasPrefix(text, "---\n") {
		return fm, text
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return fm, text
	}
	sc := bufio.NewScanner(strings.NewReader(rest[:end]))
	key := ""
	for sc.Scan() {
		line := sc.Text()
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && key != "" {
			// continuação (description: > ou | em várias linhas)
			v := strings.TrimSpace(line)
			if fm[key] == "" {
				fm[key] = v
			} else if v != "" {
				fm[key] += " " + v
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			key = ""
			continue
		}
		key = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if v == ">" || v == "|" || v == ">-" || v == "|-" {
			v = ""
		}
		fm[key] = unquoteYAML(v)
	}
	body := rest[end+4:]
	return fm, body
}

func unquoteYAML(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"') {
		if u, err := strconv.Unquote(v); err == nil {
			return u
		}
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
	}
	return v
}

func firstLine(body string) string {
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))
		if l != "" {
			return l
		}
	}
	return ""
}

func clipDesc(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		return string(r[:159]) + "…"
	}
	return s
}

// projectCommandDirs: a pasta do terminal e as de cima até a raiz do repositório (a que tem
// .git), como o Claude Code procura. Fora de um repositório, só a pasta do terminal.
func projectCommandDirs(cwd string) []commandDir {
	if cwd == "" {
		return nil
	}
	dirs := []commandDir{{root: cwd, source: "project"}}
	for dir, i := cwd, 0; i < 12; i++ {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dirs
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
		dirs = append(dirs, commandDir{root: dir, source: "project"})
	}
	return dirs[:1]
}

// claudeUserDir: a pasta da pessoa. Com outro perfil (claude_profiles.go) o Claude lê os
// comandos e skills dele, e não os de ~/.claude.
func claudeUserDir(home, profile, distro string) commandDir {
	if profile != "" && distro != "" && strings.HasPrefix(profile, "/") {
		profile = `\\wsl.localhost\` + distro + strings.ReplaceAll(profile, "/", `\`)
	}
	return commandDir{root: home, source: "user", config: profile}
}

// paneProfile: o perfil do Claude aberto neste terminal ("" = o padrão).
func (h *hub) paneProfile(pane int) string {
	if h.chat == nil {
		return ""
	}
	rec, ok := chatRecordFor(h.chat.deps.records(), pane)
	if !ok || !rec.isClaude() {
		return ""
	}
	return claudeProfileDir(rec.Profile)
}

// paneCommandDirs: as pastas do projeto e a da pessoa. No WSL, pelo caminho
// \\wsl.localhost\distro\… (a pasta da pessoa de lá vem da ponte).
func (h *hub) paneCommandDirs(pane int) []commandDir {
	var cwd, kind string
	for _, p := range h.sysmonPanes() {
		if p.ID == pane {
			cwd, kind = p.CWD, p.Kind
		}
	}
	deps := defaultChatPathDeps()
	profile := h.paneProfile(pane)
	if wsl, distro := paneWSL(PaneKind{Kind: kind}, cwd); wsl && distro != "" {
		var dirs []commandDir
		lin := wslLinuxCwd(cwd)
		if p := cwdPath(cwd); lin == "" && strings.HasPrefix(p, "/") {
			lin = p
		}
		if lin != "" {
			dirs = projectCommandDirs(`\\wsl.localhost\` + distro + strings.ReplaceAll(lin, "/", `\`))
		}
		home := ""
		if profile == "" {
			home = deps.wslHome(distro)
		}
		return append(dirs, claudeUserDir(home, profile, distro))
	}
	return append(projectCommandDirs(windowsCwd(cwd)), claudeUserDir(deps.home(), profile, ""))
}

func (s *server) serveAgentCommands(w http.ResponseWriter, r *http.Request) {
	pane, err := strconv.Atoi(r.URL.Query().Get("pane_id"))
	if err != nil || pane < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pane_id inválido"})
		return
	}
	s.hub.mu.Lock()
	agent := s.hub.paneAgentMap[pane]
	s.hub.mu.Unlock()
	if agent == "" {
		agent = r.URL.Query().Get("agent") // a página reconheceu pela tela
	}
	if agentCommandSets[agent] == nil {
		writeJSON(w, http.StatusOK, map[string]any{"agent": agent, "commands": []agentCommand{}})
		return
	}
	var dirs []commandDir
	if agent == "claude" {
		dirs = s.hub.paneCommandDirs(pane)
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent": agent, "commands": listAgentCommands(agent, dirs)})
}
