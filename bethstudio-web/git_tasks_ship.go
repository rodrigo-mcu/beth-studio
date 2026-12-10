package main

// git_tasks_ship.go — commit, push e PR com um botão, e issue do GitHub/Gitea
// (git_tasks.go). O token vem do `git credential fill` do mesmo lado do git e
// nunca é gravado, logado nem devolvido.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// taskRemote: o "origin" de um repositório.
type taskRemote struct {
	Kind  string `json:"kind"` // github | gitea | ""
	Host  string `json:"host"`
	Web   string `json:"web"` // https://host[:porta]
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
}

var taskSCPRe = regexp.MustCompile(`^(?:[^@/\s]+@)?([^:/\s]+):(.+)$`)

// parseTaskRemote: https://, http://, ssh:// e git@host:dono/repo.
func parseTaskRemote(raw string) (taskRemote, bool) {
	raw = strings.TrimSpace(raw)
	var host, p, scheme string
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		scheme = u.Scheme
		host = u.Host
		p = u.Path
	} else if m := taskSCPRe.FindStringSubmatch(raw); m != nil && !strings.Contains(m[1], `\`) && len(m[1]) > 1 {
		scheme = "ssh"
		host = m[1]
		p = m[2]
	} else {
		return taskRemote{}, false
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	parts := strings.Split(p, "/")
	if len(parts) < 2 || parts[len(parts)-1] == "" || parts[len(parts)-2] == "" {
		return taskRemote{}, false
	}
	rm := taskRemote{Owner: parts[len(parts)-2], Repo: parts[len(parts)-1]}
	hostOnly := host
	if h, _, ok := strings.Cut(host, ":"); ok {
		hostOnly = h
	}
	rm.Host = hostOnly
	switch scheme {
	case "http", "https":
		rm.Web = scheme + "://" + host
	default:
		rm.Web = "https://" + hostOnly
	}
	if strings.EqualFold(hostOnly, "github.com") || strings.EqualFold(hostOnly, "www.github.com") {
		rm.Kind = "github"
		rm.Web = "https://github.com"
	} else {
		rm.Kind = "gitea"
	}
	return rm, true
}

// taskGitHubAPI: endereço da API do GitHub (os testes trocam).
var taskGitHubAPI = "https://api.github.com"

var taskHTTP = &http.Client{Timeout: 30 * time.Second}

// taskGhPath: o gh do Windows/Mac, se estiver instalado (os testes trocam).
var taskGhPath = func() string {
	p, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	return p
}

func (rm taskRemote) apiBase() string {
	if rm.Kind == "github" {
		return taskGitHubAPI
	}
	return rm.Web + "/api/v1"
}

func (rm taskRemote) compareURL(base, branch string) string {
	esc := func(s string) string { return strings.ReplaceAll(url.PathEscape(s), "%2F", "/") }
	u := fmt.Sprintf("%s/%s/%s/compare/%s...%s", rm.Web, rm.Owner, rm.Repo, esc(base), esc(branch))
	if rm.Kind == "github" {
		u += "?expand=1"
	}
	return u
}

func gitOrigin(ctx context.Context, r taskRunner, dir string) (taskRemote, error) {
	out, err := taskGit(ctx, r, dir, "remote", "get-url", "origin")
	if err != nil {
		return taskRemote{}, errors.New("o repositório não tem o remoto origin")
	}
	rm, ok := parseTaskRemote(out)
	if !ok {
		return taskRemote{}, errors.New("não reconheci o endereço do origin")
	}
	return rm, nil
}

// taskToken: a senha/token do git credential helper para o host. "" se não houver.
func taskToken(ctx context.Context, r taskRunner, dir string, rm taskRemote) string {
	proto := "https"
	if strings.HasPrefix(rm.Web, "http://") {
		proto = "http"
	}
	host := strings.TrimPrefix(strings.TrimPrefix(rm.Web, "https://"), "http://")
	in := fmt.Sprintf("protocol=%s\nhost=%s\n\n", proto, host)
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := r.run(c, dir, taskGitEnv, in, "git", "credential", "fill")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "password="); ok {
			return v
		}
	}
	return ""
}

func taskAPI(ctx context.Context, method, u, token string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}
	req.Header.Set("User-Agent", "BethStudio")
	res, err := taskHTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("sem resposta de %s", req.URL.Host)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		msg := strings.TrimSpace(e.Message)
		if msg == "" {
			msg = res.Status
		}
		return res.StatusCode, fmt.Errorf("%s respondeu %d: %s", req.URL.Host, res.StatusCode, taskTail(msg, 300))
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, fmt.Errorf("%s respondeu algo que não é JSON", req.URL.Host)
		}
	}
	return res.StatusCode, nil
}

// ---------------------------------------------------------------- issue --

var taskIssueURLRe = regexp.MustCompile(`^(https?://[^/\s]+)/([^/\s]+)/([^/\s]+)/issues/(\d+)\b`)

// taskFetchIssue: URL completa ou "#12"/"12" (usa o origin).
func taskFetchIssue(ctx context.Context, r taskRunner, dir, ref string) (taskIssue, error) {
	ref = strings.TrimSpace(ref)
	var rm taskRemote
	var num int
	if m := taskIssueURLRe.FindStringSubmatch(ref); m != nil {
		var ok bool
		rm, ok = parseTaskRemote(m[1] + "/" + m[2] + "/" + m[3])
		if !ok {
			return taskIssue{}, errors.New("não reconheci o link da issue")
		}
		num, _ = strconv.Atoi(m[4])
	} else {
		n, err := strconv.Atoi(strings.TrimPrefix(ref, "#"))
		if err != nil || n <= 0 {
			return taskIssue{}, errors.New("cole o link da issue ou o número (ex. #12)")
		}
		num = n
		if rm, err = gitOrigin(ctx, r, dir); err != nil {
			return taskIssue{}, err
		}
	}
	token := taskToken(ctx, r, dir, rm)
	var got struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
	}
	u := fmt.Sprintf("%s/repos/%s/%s/issues/%d", rm.apiBase(), url.PathEscape(rm.Owner), url.PathEscape(rm.Repo), num)
	if code, err := taskAPI(ctx, http.MethodGet, u, token, nil, &got); err != nil {
		if code == http.StatusNotFound {
			return taskIssue{}, fmt.Errorf("a issue #%d não foi encontrada em %s/%s (ou o token não dá acesso)", num, rm.Owner, rm.Repo)
		}
		return taskIssue{}, fmt.Errorf("não consegui buscar a issue: %v", err)
	}
	if got.Number == 0 {
		got.Number = num
	}
	if got.HTMLURL == "" {
		got.HTMLURL = fmt.Sprintf("%s/%s/%s/issues/%d", rm.Web, rm.Owner, rm.Repo, num)
	}
	return taskIssue{Number: got.Number, Title: strings.TrimSpace(got.Title), Body: got.Body, URL: got.HTMLURL}, nil
}

// ----------------------------------------------------------------- ship --

// taskShipTarget: a pasta e o lado de um pedido {id | path}.
type taskShipTarget struct {
	r    taskRunner
	dir  string
	task *GitTask
}

func (g *gitTasks) shipTarget(id, p string) (taskShipTarget, error) {
	if id != "" {
		t, err := g.taskByID(id)
		if err != nil {
			return taskShipTarget{}, err
		}
		return taskShipTarget{r: g.runnerOf(t), dir: t.Path, task: &t}, nil
	}
	p = strings.TrimSpace(p)
	if p == "" {
		return taskShipTarget{}, errors.New("falta a pasta")
	}
	side, dir := taskSideOfPath(p)
	if dir == "" {
		return taskShipTarget{}, errors.New("pasta inválida")
	}
	return taskShipTarget{r: taskRunnerFor(side), dir: dir}, nil
}

type taskFileChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// gitChanges: arquivos mudados (inclui novos), a partir da raiz.
func gitChanges(ctx context.Context, r taskRunner, dir string) ([]taskFileChange, error) {
	out, err := taskGit(ctx, r, dir, "status", "--porcelain", "-uall", "-z")
	if err != nil {
		return nil, err
	}
	var list []taskFileChange
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		xy := f[:2]
		p := f[3:]
		if strings.ContainsAny(xy, "RC") {
			i++ // o nome antigo vem no campo seguinte
		}
		if xy == "!!" {
			continue
		}
		list = append(list, taskFileChange{Path: p, Status: worktreeStatusLabel(strings.TrimSpace(xy))})
	}
	return list, nil
}

// taskSecretFile: nomes que nunca entram num commit pelo botão.
func taskSecretFile(p string) bool {
	b := strings.ToLower(path.Base(strings.ReplaceAll(p, `\`, "/")))
	switch b {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "credentials.json", ".netrc", "_netrc", ".git-credentials", ".pgpass":
		return true
	}
	if b == ".env" || strings.HasPrefix(b, ".env.") {
		for _, ok := range []string{".example", ".sample", ".template", ".dist"} {
			if strings.HasSuffix(b, ok) {
				return false
			}
		}
		return true
	}
	for _, ext := range []string{".p12", ".pfx", ".cer", ".p8", ".pem", ".key", ".keystore", ".jks", ".mobileprovision", ".provisionprofile"} {
		if strings.HasSuffix(b, ext) {
			return true
		}
	}
	return false
}

// taskSuggestMessage: mensagem sem IA, a partir da lista de arquivos.
func taskSuggestMessage(changes []taskFileChange) string {
	if len(changes) == 0 {
		return ""
	}
	verb := func(st string) string {
		switch st {
		case "novo", "adicionado":
			return "Adiciona"
		case "apagado":
			return "Remove"
		case "renomeado":
			return "Renomeia"
		}
		return "Atualiza"
	}
	if len(changes) == 1 {
		return verb(changes[0].Status) + " " + changes[0].Path
	}
	same := verb(changes[0].Status)
	dirs := map[string]bool{}
	var order []string
	for _, c := range changes {
		if verb(c.Status) != same {
			same = "Atualiza"
		}
		d := path.Dir(c.Path)
		if d == "." {
			d = path.Base(c.Path)
		} else if i := strings.Index(d, "/"); i > 0 {
			d = d[:i]
		}
		if !dirs[d] {
			dirs[d] = true
			order = append(order, d)
		}
	}
	head := fmt.Sprintf("%s %d arquivos", same, len(changes))
	if len(order) <= 3 {
		head += " em " + strings.Join(order, ", ")
	}
	var b strings.Builder
	b.WriteString(head + "\n\n")
	for i, c := range changes {
		if i == 20 {
			fmt.Fprintf(&b, "- e mais %d\n", len(changes)-20)
			break
		}
		fmt.Fprintf(&b, "- %s: %s\n", c.Status, c.Path)
	}
	return strings.TrimSpace(b.String())
}

type taskShipInfo struct {
	Root      string           `json:"root"`
	Branch    string           `json:"branch"`
	Base      string           `json:"base"`
	Changes   []taskFileChange `json:"changes"`
	Secrets   []string         `json:"secrets"`
	Suggested string           `json:"suggested"`
	Remote    *taskRemote      `json:"remote,omitempty"`
	State     taskGitState     `json:"state"`
	AgentPane int              `json:"agent_pane,omitempty"`
	TaskID    string           `json:"task_id,omitempty"`
	TaskName  string           `json:"task_name,omitempty"`
}

// gitDefaultBase: a branch padrão do origin (main se não souber).
func gitDefaultBase(ctx context.Context, r taskRunner, dir string) string {
	if out, err := taskGit(ctx, r, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if b := strings.TrimPrefix(strings.TrimSpace(out), "origin/"); b != "" {
			return b
		}
	}
	for _, b := range []string{"main", "master"} {
		if gitBranchExists(ctx, r, dir, b) {
			return b
		}
	}
	return "main"
}

func (g *gitTasks) shipInfo(ctx context.Context, id, p string) (taskShipInfo, error) {
	var info taskShipInfo
	tg, err := g.shipTarget(id, p)
	if err != nil {
		return info, err
	}
	root, err := gitRoot(ctx, tg.r, tg.dir)
	if err != nil {
		return info, err
	}
	info.Root = root
	info.Branch = gitCurrentBranch(ctx, tg.r, root)
	if tg.task != nil {
		info.TaskID = tg.task.ID
		info.TaskName = tg.task.Name
		info.Base = tg.task.Base
		if g.deps.panes != nil && tg.task.Pane > 0 && tg.task.Agent != "" && g.deps.panes()[tg.task.Pane] {
			info.AgentPane = tg.task.Pane
		}
	}
	if info.Base == "" || info.Base == "HEAD" || info.Base == info.Branch {
		info.Base = gitDefaultBase(ctx, tg.r, root)
	}
	if info.Changes, err = gitChanges(ctx, tg.r, root); err != nil {
		return info, err
	}
	if info.Changes == nil {
		info.Changes = []taskFileChange{}
	}
	info.Secrets = []string{}
	for _, c := range info.Changes {
		if c.Status != "apagado" && taskSecretFile(c.Path) {
			info.Secrets = append(info.Secrets, c.Path)
		}
	}
	info.Suggested = taskSuggestMessage(info.Changes)
	if rm, err := gitOrigin(ctx, tg.r, root); err == nil {
		info.Remote = &rm
	}
	info.State = gitState(ctx, tg.r, root, info.Base)
	return info, nil
}

type taskShipReq struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Message string `json:"message"`
	Commit  bool   `json:"commit"`
	Push    bool   `json:"push"`
	PR      bool   `json:"pr"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
	Base    string `json:"base"`
}

type taskShipResp struct {
	Committed  string   `json:"committed,omitempty"`
	Pushed     bool     `json:"pushed"`
	PRURL      string   `json:"pr_url,omitempty"`
	PRExisted  bool     `json:"pr_existed,omitempty"`
	CompareURL string   `json:"compare_url,omitempty"`
	Warnings   []string `json:"warnings"`
}

func (g *gitTasks) ship(ctx context.Context, req taskShipReq) (taskShipResp, error) {
	resp := taskShipResp{Warnings: []string{}}
	tg, err := g.shipTarget(req.ID, req.Path)
	if err != nil {
		return resp, err
	}
	r := tg.r
	root, err := gitRoot(ctx, r, tg.dir)
	if err != nil {
		return resp, err
	}
	branch := gitCurrentBranch(ctx, r, root)
	if (req.Push || req.PR) && branch == "" {
		return resp, errors.New("o repositório não está numa branch (HEAD solto)")
	}
	base := strings.TrimSpace(req.Base)
	if base == "" && tg.task != nil {
		base = tg.task.Base
	}
	if base == "" || base == "HEAD" {
		base = gitDefaultBase(ctx, r, root)
	}
	if !taskRefOK(base) {
		return resp, errors.New("branch base inválida")
	}
	if req.PR && branch == base {
		return resp, fmt.Errorf("você está na própria branch base (%s): o PR precisa de outra branch", base)
	}

	if req.Commit {
		msg := strings.TrimSpace(strings.ReplaceAll(req.Message, "\r\n", "\n"))
		if msg == "" {
			return resp, errors.New("escreva a mensagem do commit")
		}
		changes, err := gitChanges(ctx, r, root)
		if err != nil {
			return resp, err
		}
		if len(changes) > 0 {
			if _, err := taskGit(ctx, r, root, "add", "-A"); err != nil {
				return resp, err
			}
			staged, err := taskGit(ctx, r, root, "diff", "--cached", "--name-only", "--diff-filter=d", "-z")
			if err != nil {
				return resp, err
			}
			var bad []string
			for _, f := range strings.Split(staged, "\x00") {
				if f != "" && taskSecretFile(f) {
					bad = append(bad, f)
				}
			}
			if len(bad) > 0 {
				_, _ = taskGit(ctx, r, root, "reset", "-q")
				return resp, fmt.Errorf("parece segredo e não vai para o commit: %s. Tire o arquivo da pasta ou ponha no .gitignore", strings.Join(bad, ", "))
			}
			cctx, cancel := context.WithTimeout(ctx, 5*time.Minute) // ganchos de pre-commit
			out, err := r.run(cctx, root, taskGitEnv, msg+"\n", "git", "commit", "-F", "-")
			cancel()
			if err != nil {
				_, _ = taskGit(ctx, r, root, "reset", "-q")
				return resp, taskGitErr([]string{"commit"}, out, err)
			}
			if sha, err := taskGit(ctx, r, root, "rev-parse", "--short", "HEAD"); err == nil {
				resp.Committed = strings.TrimSpace(sha)
			}
		} else {
			resp.Warnings = append(resp.Warnings, "nada para commitar")
		}
	}

	var rm taskRemote
	if req.Push || req.PR {
		if rm, err = gitOrigin(ctx, r, root); err != nil {
			return resp, err
		}
	}
	if req.Push {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		_, err := taskGit(pctx, r, root, "push", "-u", "origin", "refs/heads/"+branch+":refs/heads/"+branch)
		cancel()
		if err != nil {
			return resp, err
		}
		resp.Pushed = true
	}
	if req.PR {
		resp.CompareURL = rm.compareURL(base, branch)
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = strings.SplitN(strings.TrimSpace(req.Message), "\n", 2)[0]
		}
		if title == "" && tg.task != nil {
			title = tg.task.Name
		}
		if title == "" {
			title = branch
		}
		body := strings.TrimSpace(req.Body)
		if tg.task != nil && tg.task.Issue != nil && !strings.Contains(body, fmt.Sprintf("#%d", tg.task.Issue.Number)) {
			if body != "" {
				body += "\n\n"
			}
			body += fmt.Sprintf("Closes #%d", tg.task.Issue.Number)
		}
		u, existed, err := taskCreatePR(ctx, r, root, rm, base, branch, title, body, req.Draft)
		if err != nil {
			resp.Warnings = append(resp.Warnings, err.Error()+". Use o link para criar o PR no site.")
		} else {
			resp.PRURL = u
			resp.PRExisted = existed
		}
	}
	return resp, nil
}

// taskCreatePR: gh (GitHub, no Windows/Mac), senão a API com o token do git.
func taskCreatePR(ctx context.Context, r taskRunner, dir string, rm taskRemote, base, branch, title, body string, draft bool) (string, bool, error) {
	if rm.Kind == "github" && !r.side().WSL {
		if gh := taskGhPath(); gh != "" {
			args := []string{gh, "pr", "create", "--title", title, "--body", body, "--base", base, "--head", branch}
			if draft {
				args = append(args, "--draft")
			}
			out, err := r.run(ctx, dir, []string{"GH_PROMPT_DISABLED=1"}, "", args...)
			if err == nil {
				lines := strings.Fields(strings.TrimSpace(out))
				if len(lines) > 0 && strings.HasPrefix(lines[len(lines)-1], "http") {
					return lines[len(lines)-1], false, nil
				}
			}
			// sem login no gh: tenta a API abaixo
		}
	}
	token := taskToken(ctx, r, dir, rm)
	if token == "" {
		return "", false, fmt.Errorf("sem token do git para %s", rm.Host)
	}
	api := rm.apiBase()
	pulls := fmt.Sprintf("%s/repos/%s/%s/pulls", api, url.PathEscape(rm.Owner), url.PathEscape(rm.Repo))
	var got struct {
		HTMLURL string `json:"html_url"`
	}
	payload := map[string]any{"title": title, "body": body, "head": branch, "base": base}
	if rm.Kind == "github" {
		payload["draft"] = draft
	} else if draft {
		payload["title"] = "WIP: " + title
	}
	code, err := taskAPI(ctx, http.MethodPost, pulls, token, payload, &got)
	if err == nil && got.HTMLURL != "" {
		return got.HTMLURL, false, nil
	}
	// já existe um PR aberto dessa branch: devolve o link dele
	if code == http.StatusUnprocessableEntity || code == http.StatusConflict {
		var list []struct {
			HTMLURL string `json:"html_url"`
			Head    struct {
				Ref string `json:"ref"`
			} `json:"head"`
		}
		q := pulls + "?state=open"
		if rm.Kind == "github" {
			q += "&head=" + url.QueryEscape(rm.Owner+":"+branch)
		}
		if _, e2 := taskAPI(ctx, http.MethodGet, q, token, nil, &list); e2 == nil {
			for _, p := range list {
				if p.Head.Ref == branch && p.HTMLURL != "" {
					return p.HTMLURL, true, nil
				}
			}
		}
	}
	if err == nil {
		err = errors.New("a API não devolveu o link do PR")
	}
	return "", false, fmt.Errorf("não consegui criar o PR: %v", err)
}

// --------------------------------------------------- mensagem do agente --

// taskMsgFile: o arquivo onde o agente grava a mensagem (fora do commit).
func taskMsgFile(ctx context.Context, r taskRunner, dir string) (string, error) {
	out, err := taskGit(ctx, r, dir, "rev-parse", "--path-format=absolute", "--git-path", "beth-commit-msg.txt")
	if err != nil {
		return "", err
	}
	p := strings.TrimSpace(out)
	if !r.side().WSL {
		p = filepath.FromSlash(p)
	}
	return p, nil
}

func taskAskPrompt(file string) string {
	return "Escreva em pt-BR uma mensagem de commit para as mudanças ainda não commitadas desta pasta " +
		"(primeira linha curta dizendo o que mudou, depois uma linha em branco e o porquê) e grave só a " +
		"mensagem, sem comentários, no arquivo " + file + " . Não faça o commit nem o push."
}

func (g *gitTasks) askMessage(ctx context.Context, id string) error {
	t, err := g.taskByID(id)
	if err != nil {
		return err
	}
	if t.Agent == "" || t.Pane == 0 || g.deps.panes == nil || !g.deps.panes()[t.Pane] {
		return errors.New("o terminal da tarefa com o agente não está aberto")
	}
	r := g.runnerOf(t)
	f, err := taskMsgFile(ctx, r, t.Path)
	if err != nil {
		return err
	}
	_ = r.removeFile(ctx, f)
	if g.deps.paste == nil {
		return errors.New("o Studio não está ligado ao host")
	}
	return g.deps.paste(t.Pane, taskAskPrompt(f))
}

func (g *gitTasks) agentMessage(ctx context.Context, id string) (string, error) {
	t, err := g.taskByID(id)
	if err != nil {
		return "", err
	}
	r := g.runnerOf(t)
	f, err := taskMsgFile(ctx, r, t.Path)
	if err != nil {
		return "", err
	}
	s, err := r.readFile(ctx, f)
	if err != nil {
		return "", nil
	}
	if len(s) > 20000 {
		s = s[:20000]
	}
	return strings.TrimSpace(s), nil
}
