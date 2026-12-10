package main

// git_tasks.go — tarefa isolada em git worktree (opcional, desligada por
// padrão). Desenho: docs/superpowers/specs/2026-12-10-tarefa-isolada-design.md
//
//	GET  /api/tasks                 -> {enabled, repos, tasks, shells, agents}
//	POST /api/tasks/config          {enabled, repos}                 (só no PC)
//	POST /api/tasks/create          {repo_id, name, agent, issue, prompt, base}
//	POST /api/tasks/open            {id}            -> {pane_id}  (terminal de novo)
//	POST /api/tasks/archive         {id, confirm, delete_branch}
//	POST /api/tasks/issue           {repo_id, ref}  -> {number, title, body, url}
//	POST /api/tasks/ship/info       {id | path}
//	POST /api/tasks/ship            {id | path, message, commit, push, pr, title, body, draft, base}
//	POST /api/tasks/ask-message     {id}            (pede ao agente da tarefa)
//	POST /api/tasks/agent-message   {id}            -> {message}

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const gitTasksFile = "tasks.json"

// TaskRepo: um repositório configurado.
type TaskRepo struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ShellID      string   `json:"shell_id"`
	Path         string   `json:"path"`
	WorktreesDir string   `json:"worktrees_dir,omitempty"`
	Copy         []string `json:"copy,omitempty"`
	Setup        string   `json:"setup,omitempty"`
	Cleanup      string   `json:"cleanup,omitempty"`
	Agent        string   `json:"agent,omitempty"`
	Base         string   `json:"base,omitempty"`
}

type taskIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Body   string `json:"-"`
}

// GitTask: uma tarefa aberta.
type GitTask struct {
	ID      string     `json:"id"`
	RepoID  string     `json:"repo_id"`
	Name    string     `json:"name"`
	Slug    string     `json:"slug"`
	Branch  string     `json:"branch"`
	Base    string     `json:"base"`
	Path    string     `json:"path"`
	Root    string     `json:"root"`
	ShellID string     `json:"shell_id"`
	Pane    int        `json:"pane,omitempty"`
	Agent   string     `json:"agent,omitempty"`
	Issue   *taskIssue `json:"issue,omitempty"`
	Created int64      `json:"created"`
}

type gitTasksData struct {
	Enabled bool       `json:"enabled"`
	Repos   []TaskRepo `json:"repos"`
	Tasks   []GitTask  `json:"tasks"`
}

// gitTasksDeps: o que vem do hub (os testes trocam).
type gitTasksDeps struct {
	launch    func(ctx context.Context, l Launcher, cwd string) (int, error)
	paste     func(pane int, text string) error
	waitAgent func(ctx context.Context, pane int, agent string) error
	panes     func() map[int]bool
	kill      func(pane int) error
	sideOf    func(shellID string) taskSide
}

type gitTasks struct {
	mu   sync.Mutex
	file string
	deps gitTasksDeps
}

func gitTasksPath() string { return filepath.Join(dataDir(), gitTasksFile) }

func (g *gitTasks) load() (gitTasksData, error) {
	var d gitTasksData
	b, err := os.ReadFile(g.file)
	if err != nil {
		if os.IsNotExist(err) {
			return gitTasksData{Repos: []TaskRepo{}, Tasks: []GitTask{}}, nil
		}
		return d, err
	}
	if err := json.Unmarshal(stripBOM(b), &d); err != nil {
		return d, errors.New("tasks.json não é um JSON válido")
	}
	if d.Repos == nil {
		d.Repos = []TaskRepo{}
	}
	if d.Tasks == nil {
		d.Tasks = []GitTask{}
	}
	return d, nil
}

func (g *gitTasks) save(d gitTasksData) error {
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return writeDurablePerm(g.file, append(b, '\n'), 0o600)
}

// update: lê, muda e grava sob o mesmo cadeado.
func (g *gitTasks) update(fn func(d *gitTasksData) error) (gitTasksData, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, err := g.load()
	if err != nil {
		return d, err
	}
	if err := fn(&d); err != nil {
		return d, err
	}
	return d, g.save(d)
}

func (g *gitTasks) snapshot() (gitTasksData, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.load()
}

func taskNewID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// taskAgents: os agentes que a tarefa sabe abrir (mesma lista das automações).
var taskAgentCmd = map[string]string{
	"claude":   "claude",
	"codex":    "codex",
	"grok":     "grok",
	"gemini":   "gemini",
	"opencode": "opencode",
	"cursor":   "cursor-agent",
}

// cleanTaskRepos valida a lista de repositórios.
func cleanTaskRepos(in []TaskRepo) ([]TaskRepo, error) {
	if len(in) > 40 {
		return nil, errors.New("no máximo 40 repositórios")
	}
	out := make([]TaskRepo, 0, len(in))
	seen := map[string]bool{}
	for _, r := range in {
		r.Name = strings.TrimSpace(r.Name)
		r.ShellID = strings.TrimSpace(r.ShellID)
		r.Path = strings.TrimSpace(r.Path)
		r.WorktreesDir = strings.TrimSpace(r.WorktreesDir)
		r.Agent = strings.TrimSpace(r.Agent)
		r.Base = strings.TrimSpace(r.Base)
		r.Setup = strings.TrimSpace(r.Setup)
		r.Cleanup = strings.TrimSpace(r.Cleanup)
		if r.Name == "" {
			r.Name = taskBase(r.Path)
		}
		switch {
		case r.Name == "" || len(r.Name) > 60:
			return nil, errors.New("cada repositório precisa de um nome (até 60 letras)")
		case r.ShellID == "":
			return nil, fmt.Errorf("%s: escolha o terminal (Windows ou WSL)", r.Name)
		case r.Path == "" || len(r.Path) > 1024 || strings.ContainsAny(r.Path, "\r\n\x00"):
			return nil, fmt.Errorf("%s: pasta do repositório inválida", r.Name)
		case len(r.WorktreesDir) > 1024 || strings.ContainsAny(r.WorktreesDir, "\r\n\x00"):
			return nil, fmt.Errorf("%s: pasta das tarefas inválida", r.Name)
		case r.Agent != "" && taskAgentCmd[r.Agent] == "":
			return nil, fmt.Errorf("%s: agente desconhecido %q", r.Name, r.Agent)
		case r.Base != "" && !taskRefOK(r.Base):
			return nil, fmt.Errorf("%s: branch base inválida", r.Name)
		case len(r.Setup) > 4000 || len(r.Cleanup) > 4000:
			return nil, fmt.Errorf("%s: script grande demais", r.Name)
		}
		if r.ID == "" || seen[r.ID] {
			r.ID = taskNewID()
		}
		seen[r.ID] = true
		var copies []string
		for _, c := range r.Copy {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			if _, err := taskCleanRel(c); err != nil {
				return nil, fmt.Errorf("%s: %q: %v", r.Name, c, err)
			}
			copies = append(copies, c)
		}
		if len(copies) > 40 {
			return nil, fmt.Errorf("%s: no máximo 40 arquivos para copiar", r.Name)
		}
		r.Copy = copies
		out = append(out, r)
	}
	return out, nil
}

var taskRefRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,120}$`)

func taskRefOK(s string) bool {
	return taskRefRe.MatchString(s) && !strings.Contains(s, "..") && !strings.HasPrefix(s, "-") &&
		!strings.HasPrefix(s, "/") && !strings.HasSuffix(s, "/") && !strings.HasSuffix(s, ".lock")
}

// taskCleanRel: caminho relativo, sem sair do repositório.
func taskCleanRel(p string) (string, error) {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if p == "" || strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') || strings.ContainsAny(p, "\x00*?[") {
		return "", errors.New("use um caminho relativo à raiz do repositório, sem curingas")
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") || c == ".git" || strings.HasPrefix(c, ".git/") {
		return "", errors.New("caminho fora do repositório")
	}
	return c, nil
}

func taskBase(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

var taskFold = func() map[rune]rune {
	m := map[rune]rune{}
	for to, from := range map[rune]string{'a': "áàâãäå", 'e': "éèêë", 'i': "íìîï", 'o': "óòôõö", 'u': "úùûü", 'c': "ç", 'n': "ñ"} {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// taskSlug: minúsculas sem acento, [a-z0-9-], até 40 letras.
func taskSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if f, ok := taskFold[r]; ok {
			r = f
		}
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// taskRepoPath: a pasta do repositório no lado dele.
func taskRepoPath(side taskSide, p string) (string, error) {
	p = strings.TrimSpace(p)
	uncDistro := wslDistroFromUNC(p)
	if side.WSL {
		lin := wslLinuxCwd(p)
		if lin == "" {
			return "", errors.New("num repositório do WSL use uma pasta Linux (/home/…), \\\\wsl$\\… ou C:\\…")
		}
		return path.Clean(lin), nil
	}
	if uncDistro != "" {
		return "", errors.New("essa pasta é do WSL: escolha um terminal WSL para este repositório")
	}
	return filepath.Clean(p), nil
}

// taskSideOfPath: o lado de uma pasta vinda do painel Mudanças.
func taskSideOfPath(p string) (taskSide, string) {
	if d := wslDistroFromUNC(p); d != "" {
		return taskSide{WSL: true, Distro: d}, wslLinuxCwd(p)
	}
	return taskSide{}, p
}

// gitRoot: a raiz do repositório (no formato do lado).
func gitRoot(ctx context.Context, r taskRunner, dir string) (string, error) {
	out, err := taskGit(ctx, r, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		if r.exists(ctx, dir) {
			return "", errors.New("essa pasta não está num repositório git")
		}
		return "", fmt.Errorf("a pasta %s não existe", dir)
	}
	root := strings.TrimSpace(out)
	if !r.side().WSL {
		root = filepath.Clean(filepath.FromSlash(root))
	}
	return root, nil
}

func gitBranchExists(ctx context.Context, r taskRunner, root, branch string) bool {
	_, err := taskGit(ctx, r, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// gitCurrentBranch: a branch atual ("" se HEAD solto).
func gitCurrentBranch(ctx context.Context, r taskRunner, dir string) string {
	out, err := taskGit(ctx, r, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

type taskCreateReq struct {
	RepoID string `json:"repo_id"`
	Name   string `json:"name"`
	Agent  string `json:"agent"` // "" = o padrão do repositório; "none" = só o terminal
	Issue  string `json:"issue"`
	Prompt string `json:"prompt"`
	Base   string `json:"base"`
}

type taskCreateResp struct {
	Task     GitTask  `json:"task"`
	PaneID   int      `json:"pane_id"`
	Warnings []string `json:"warnings"`
}

func (g *gitTasks) repoByID(d gitTasksData, id string) (TaskRepo, bool) {
	for _, r := range d.Repos {
		if r.ID == id {
			return r, true
		}
	}
	return TaskRepo{}, false
}

// create: worktree, cópias, preparação, terminal e primeiro pedido.
func (g *gitTasks) create(ctx context.Context, req taskCreateReq) (taskCreateResp, error) {
	var resp taskCreateResp
	resp.Warnings = []string{}
	d, err := g.snapshot()
	if err != nil {
		return resp, err
	}
	if !d.Enabled {
		return resp, errors.New("as tarefas isoladas estão desligadas (Configurações > Sessões e processos)")
	}
	repo, ok := g.repoByID(d, req.RepoID)
	if !ok {
		return resp, errors.New("escolha um repositório configurado")
	}
	side := g.deps.sideOf(repo.ShellID)
	r := taskRunnerFor(side)
	repoPath, err := taskRepoPath(side, repo.Path)
	if err != nil {
		return resp, err
	}
	root, err := gitRoot(ctx, r, repoPath)
	if err != nil {
		return resp, err
	}

	var issue *taskIssue
	if strings.TrimSpace(req.Issue) != "" {
		iss, err := taskFetchIssue(ctx, r, root, req.Issue)
		if err != nil {
			return resp, err
		}
		issue = &iss
	}
	name := strings.TrimSpace(req.Name)
	if name == "" && issue != nil {
		name = fmt.Sprintf("Issue #%d %s", issue.Number, issue.Title)
	}
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	slug := taskSlug(name)
	if issue != nil && strings.TrimSpace(req.Name) == "" {
		slug = taskSlug(fmt.Sprintf("issue-%d-%s", issue.Number, issue.Title))
	}
	if slug == "" {
		return resp, errors.New("dê um nome à tarefa (letras ou números)")
	}

	base := strings.TrimSpace(req.Base)
	if base == "" {
		base = repo.Base
	}
	if base == "" {
		base = gitCurrentBranch(ctx, r, root)
	}
	if base == "" {
		base = "HEAD"
	}
	if base != "HEAD" && !taskRefOK(base) {
		return resp, errors.New("branch base inválida")
	}
	if _, err := taskGit(ctx, r, root, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		return resp, fmt.Errorf("a branch base %q não existe neste repositório", base)
	}

	wtDir := r.join(root, ".beth-worktrees")
	if repo.WorktreesDir != "" {
		if wtDir, err = taskRepoPath(side, repo.WorktreesDir); err != nil {
			return resp, err
		}
	}
	// branch e pasta livres
	final := slug
	for i := 2; ; i++ {
		if !gitBranchExists(ctx, r, root, "beth/"+final) && !r.exists(ctx, r.join(wtDir, final)) {
			break
		}
		if i > 50 {
			return resp, errors.New("já há tarefas demais com esse nome")
		}
		final = fmt.Sprintf("%s-%d", slug, i)
	}
	slug = final
	branch := "beth/" + slug
	wtPath := r.join(wtDir, slug)

	// a pasta das tarefas dentro do repositório fica ignorada só neste clone
	if rel, inside := r.rel(root, wtDir); inside && rel != "." {
		common, err := taskGit(ctx, r, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return resp, err
		}
		cd := strings.TrimSpace(common)
		if !side.WSL {
			cd = filepath.FromSlash(cd)
		}
		if err := r.appendLine(ctx, r.join(cd, "info", "exclude"), "/"+rel+"/"); err != nil {
			return resp, fmt.Errorf("não consegui ignorar a pasta das tarefas: %v", err)
		}
	}
	if err := r.mkdirAll(ctx, wtDir); err != nil {
		return resp, fmt.Errorf("não consegui criar %s: %v", wtDir, err)
	}
	if _, err := taskGit(ctx, r, root, "worktree", "add", "-b", branch, wtPath, base); err != nil {
		return resp, err
	}

	// arquivos ignorados (ex. .env): só os que o git ignora mesmo
	for _, c := range repo.Copy {
		rel, err := taskCleanRel(c)
		if err != nil {
			continue
		}
		src := r.join(root, rel)
		if !r.exists(ctx, src) {
			resp.Warnings = append(resp.Warnings, fmt.Sprintf("%s: não existe no repositório, não copiei", rel))
			continue
		}
		if _, err := taskGit(ctx, r, root, "check-ignore", "-q", "--", rel); err != nil {
			resp.Warnings = append(resp.Warnings, fmt.Sprintf("%s: o git não ignora esse arquivo, não copiei (iria para o commit)", rel))
			continue
		}
		if err := r.copyPath(ctx, src, r.join(wtPath, rel)); err != nil {
			resp.Warnings = append(resp.Warnings, fmt.Sprintf("%s: %v", rel, err))
		}
	}

	if repo.Setup != "" {
		sctx, cancel := context.WithTimeout(ctx, taskScriptTimeout)
		out, err := r.script(sctx, wtPath, repo.Setup)
		cancel()
		if err != nil {
			resp.Warnings = append(resp.Warnings, "o script de preparação falhou: "+taskTail(out, 800))
		}
	}

	agent := req.Agent
	if agent == "" {
		agent = repo.Agent
	}
	if agent == "none" {
		agent = ""
	}
	if agent != "" && taskAgentCmd[agent] == "" {
		return resp, fmt.Errorf("agente desconhecido %q", agent)
	}
	task := GitTask{
		ID: taskNewID(), RepoID: repo.ID, Name: name, Slug: slug, Branch: branch, Base: base,
		Path: wtPath, Root: root, ShellID: repo.ShellID, Agent: agent, Issue: issue, Created: time.Now().Unix(),
	}
	if _, err := g.update(func(d *gitTasksData) error {
		d.Tasks = append(d.Tasks, task)
		return nil
	}); err != nil {
		return resp, err
	}
	resp.Task = task

	prompt := strings.TrimSpace(req.Prompt)
	if issue != nil {
		prompt = taskIssuePrompt(*issue, prompt)
	}
	pane, err := g.openPane(ctx, task, prompt)
	if err != nil {
		resp.Warnings = append(resp.Warnings, "a tarefa foi criada, mas o terminal não abriu: "+err.Error())
		return resp, nil
	}
	resp.PaneID = pane
	resp.Task.Pane = pane
	return resp, nil
}

func taskIssuePrompt(is taskIssue, extra string) string {
	body := strings.TrimSpace(is.Body)
	if len([]rune(body)) > 8000 {
		body = string([]rune(body)[:8000]) + "\n…"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Resolva a issue #%d: %s\n%s\n", is.Number, is.Title, is.URL)
	if body != "" {
		b.WriteString("\n" + body + "\n")
	}
	if extra != "" {
		b.WriteString("\n" + extra + "\n")
	}
	return strings.TrimSpace(b.String())
}

// openPane abre o terminal da tarefa com o agente e, se houver, o primeiro pedido.
func (g *gitTasks) openPane(ctx context.Context, t GitTask, prompt string) (int, error) {
	if g.deps.launch == nil {
		return 0, errors.New("o Studio não está ligado ao host")
	}
	pane, err := g.deps.launch(ctx, Launcher{Name: "tarefa " + t.Name, ShellID: t.ShellID, Cwd: t.Path, Command: taskAgentCmd[t.Agent]}, t.Path)
	if err != nil {
		return 0, err
	}
	_, _ = g.update(func(d *gitTasksData) error {
		for i := range d.Tasks {
			if d.Tasks[i].ID == t.ID {
				d.Tasks[i].Pane = pane
			}
		}
		return nil
	})
	if prompt != "" && t.Agent != "" && g.deps.paste != nil {
		go func() {
			wctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if g.deps.waitAgent != nil {
				if err := g.deps.waitAgent(wctx, pane, t.Agent); err != nil {
					lifeLog(fmt.Sprintf("tarefa %s: o primeiro pedido não foi enviado (%v)", t.ID, err))
					return
				}
			}
			_ = g.deps.paste(pane, prompt)
		}()
	}
	return pane, nil
}

func (g *gitTasks) taskByID(id string) (GitTask, error) {
	d, err := g.snapshot()
	if err != nil {
		return GitTask{}, err
	}
	for _, t := range d.Tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return GitTask{}, errors.New("essa tarefa não existe mais")
}

func (g *gitTasks) runnerOf(t GitTask) taskRunner { return taskRunnerFor(g.deps.sideOf(t.ShellID)) }

// taskGitState: como está o git de uma pasta.
type taskGitState struct {
	Exists      bool   `json:"exists"`
	Branch      string `json:"branch"`
	Upstream    bool   `json:"upstream"`
	Ahead       int    `json:"ahead"`
	Behind      int    `json:"behind"`
	Dirty       int    `json:"dirty"`
	Unpushed    int    `json:"unpushed"`
	Error       string `json:"error,omitempty"`
	PaneOpen    bool   `json:"pane_open"`
	CompareBase string `json:"compare_base,omitempty"`
}

// gitState: ahead/behind do upstream (ou da base) e arquivos não commitados.
func gitState(ctx context.Context, r taskRunner, dir, base string) taskGitState {
	st := taskGitState{}
	if !r.exists(ctx, dir) {
		st.Error = "a pasta da tarefa não existe mais"
		return st
	}
	st.Exists = true
	out, err := taskGit(ctx, r, dir, "status", "--porcelain=v2", "--branch")
	if err != nil {
		st.Error = err.Error()
		return st
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			st.Branch = strings.TrimPrefix(line, "# branch.head ")
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = true
		case strings.HasPrefix(line, "# branch.ab "):
			for _, f := range strings.Fields(strings.TrimPrefix(line, "# branch.ab ")) {
				n, _ := strconv.Atoi(strings.TrimLeft(f, "+-"))
				if strings.HasPrefix(f, "+") {
					st.Ahead = n
				} else {
					st.Behind = n
				}
			}
		case line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!"):
		default:
			st.Dirty++
		}
	}
	if st.Upstream {
		st.Unpushed = st.Ahead
		return st
	}
	if base != "" && base != "HEAD" {
		if out, err := taskGit(ctx, r, dir, "rev-list", "--left-right", "--count", base+"...HEAD"); err == nil {
			f := strings.Fields(out)
			if len(f) == 2 {
				st.Behind, _ = strconv.Atoi(f[0])
				st.Ahead, _ = strconv.Atoi(f[1])
				st.CompareBase = base
			}
		}
	}
	st.Unpushed = st.Ahead
	return st
}

type taskView struct {
	GitTask
	State    taskGitState `json:"state"`
	RepoName string       `json:"repo_name"`
}

// list: tarefas com o estado do git (em paralelo, com prazo).
func (g *gitTasks) list(ctx context.Context) (gitTasksData, []taskView, error) {
	d, err := g.snapshot()
	if err != nil {
		return d, nil, err
	}
	open := map[int]bool{}
	if g.deps.panes != nil {
		open = g.deps.panes()
	}
	names := map[string]string{}
	for _, r := range d.Repos {
		names[r.ID] = r.Name
	}
	views := make([]taskView, len(d.Tasks))
	var wg sync.WaitGroup
	for i, t := range d.Tasks {
		views[i] = taskView{GitTask: t, RepoName: names[t.RepoID]}
		wg.Add(1)
		go func(i int, t GitTask) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			views[i].State = gitState(c, g.runnerOf(t), t.Path, t.Base)
			views[i].State.PaneOpen = t.Pane > 0 && open[t.Pane]
		}(i, t)
	}
	wg.Wait()
	sort.SliceStable(views, func(a, b int) bool { return views[a].Created > views[b].Created })
	return d, views, nil
}

type taskArchiveReq struct {
	ID           string `json:"id"`
	Confirm      bool   `json:"confirm"`
	DeleteBranch bool   `json:"delete_branch"`
}

type taskArchiveResp struct {
	NeedConfirm bool         `json:"need_confirm,omitempty"`
	State       taskGitState `json:"state"`
	Warnings    []string     `json:"warnings"`
	Archived    bool         `json:"archived"`
}

var taskKillWait = 1500 * time.Millisecond

// archive: confere o que se perde, limpa e remove o worktree.
func (g *gitTasks) archive(ctx context.Context, req taskArchiveReq) (taskArchiveResp, error) {
	resp := taskArchiveResp{Warnings: []string{}}
	t, err := g.taskByID(req.ID)
	if err != nil {
		return resp, err
	}
	r := g.runnerOf(t)
	st := gitState(ctx, r, t.Path, t.Base)
	open := map[int]bool{}
	if g.deps.panes != nil {
		open = g.deps.panes()
	}
	st.PaneOpen = t.Pane > 0 && open[t.Pane]
	resp.State = st
	risky := st.Dirty > 0 || st.Unpushed > 0 || st.PaneOpen || (req.DeleteBranch && !st.Upstream && st.Ahead > 0)
	if risky && !req.Confirm {
		resp.NeedConfirm = true
		return resp, nil
	}
	if st.Exists {
		d, _ := g.snapshot()
		if repo, ok := g.repoByID(d, t.RepoID); ok && repo.Cleanup != "" {
			sctx, cancel := context.WithTimeout(ctx, taskScriptTimeout)
			out, err := r.script(sctx, t.Path, repo.Cleanup)
			cancel()
			if err != nil {
				resp.Warnings = append(resp.Warnings, "o script de limpeza falhou: "+taskTail(out, 800))
			}
		}
	}
	if st.PaneOpen && g.deps.kill != nil {
		if err := g.deps.kill(t.Pane); err != nil {
			resp.Warnings = append(resp.Warnings, "não consegui fechar o terminal da tarefa: "+err.Error())
		} else {
			time.Sleep(taskKillWait) // o Windows solta a pasta quando o shell sai
		}
	}
	if st.Exists {
		args := []string{"worktree", "remove"}
		if st.Dirty > 0 {
			args = append(args, "--force") // confirmado acima
		}
		if _, err := taskGit(ctx, r, t.Root, append(args, t.Path)...); err != nil {
			return resp, err
		}
	} else {
		_, _ = taskGit(ctx, r, t.Root, "worktree", "prune")
	}
	if req.DeleteBranch && t.Branch != "" {
		flag := "-d"
		if req.Confirm {
			flag = "-D"
		}
		if _, err := taskGit(ctx, r, t.Root, "branch", flag, t.Branch); err != nil {
			resp.Warnings = append(resp.Warnings, "a branch ficou: "+err.Error())
		}
	}
	if _, err := g.update(func(d *gitTasksData) error {
		out := d.Tasks[:0]
		for _, x := range d.Tasks {
			if x.ID != t.ID {
				out = append(out, x)
			}
		}
		d.Tasks = out
		return nil
	}); err != nil {
		return resp, err
	}
	resp.Archived = true
	return resp, nil
}
