package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// gitT roda git num teste e falha se der erro.
func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// taskTestEnv: git sem configuração global nem do sistema (nenhum helper de
// credencial de verdade responde nos testes).
func taskTestEnv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git não instalado")
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[user]\n\tname = Teste\n\temail = teste@example.com\n[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("BETHSTUDIO_DATA_DIR", t.TempDir())
	oldGh, oldAPI, oldKill := taskGhPath, taskGitHubAPI, taskKillWait
	taskGhPath = func() string { return "" }
	taskKillWait = 0
	t.Cleanup(func() { taskGhPath, taskGitHubAPI, taskKillWait = oldGh, oldAPI, oldKill })
}

// newTaskRepo: repositório com um commit, .gitignore com .env e um .env.
func newTaskRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "init", "-q", "-b", "main")
	gitT(t, dir, "config", "credential.helper", "")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", ".env\n")
	write("README.md", "oi\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "inicio")
	write(".env", "SEGREDO=1\n")
	write("solto.txt", "não ignorado\n")
	return dir
}

type fakeTaskHub struct {
	mu       sync.Mutex
	launched []Launcher
	cwds     []string
	pasted   []string
	killed   []int
	open     map[int]bool
	pastedCh chan string
}

func (f *fakeTaskHub) deps() gitTasksDeps {
	return gitTasksDeps{
		launch: func(_ context.Context, l Launcher, cwd string) (int, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.launched = append(f.launched, l)
			f.cwds = append(f.cwds, cwd)
			id := 40 + len(f.launched)
			f.open[id] = true
			return id, nil
		},
		paste: func(pane int, text string) error {
			f.mu.Lock()
			f.pasted = append(f.pasted, text)
			f.mu.Unlock()
			if f.pastedCh != nil {
				f.pastedCh <- text
			}
			return nil
		},
		waitAgent: func(context.Context, int, string) error { return nil },
		panes: func() map[int]bool {
			f.mu.Lock()
			defer f.mu.Unlock()
			out := map[int]bool{}
			for k, v := range f.open {
				out[k] = v
			}
			return out
		},
		kill: func(p int) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.killed = append(f.killed, p)
			delete(f.open, p)
			return nil
		},
		sideOf: func(string) taskSide { return taskSide{} },
	}
}

func newTestTasks(t *testing.T, repo string, mut func(r *TaskRepo)) (*gitTasks, *fakeTaskHub) {
	t.Helper()
	f := &fakeTaskHub{open: map[int]bool{}}
	g := &gitTasks{file: gitTasksPath(), deps: f.deps()}
	setup := "echo ok > preparado.txt"
	if runtime.GOOS == "windows" {
		setup = "echo ok> preparado.txt"
	}
	r := TaskRepo{ID: "r1", Name: "repo", ShellID: "powershell", Path: repo, Copy: []string{".env", "solto.txt", "falta.txt"}, Setup: setup, Agent: "claude"}
	if mut != nil {
		mut(&r)
	}
	repos, err := cleanTaskRepos([]TaskRepo{r})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.update(func(d *gitTasksData) error {
		d.Enabled = true
		d.Repos = repos
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return g, f
}

func TestTaskSlug(t *testing.T) {
	cases := map[string]string{
		"Corrigir ação do botão":     "corrigir-acao-do-botao",
		"  --Olá, Mundo!!  ":         "ola-mundo",
		"issue-12-Login quebra":      "issue-12-login-quebra",
		"!!!":                        "",
		strings.Repeat("abcde ", 20): "abcde-abcde-abcde-abcde-abcde-abcde-abcd",
	}
	for in, want := range cases {
		if got := taskSlug(in); got != want {
			t.Errorf("taskSlug(%q) = %q, quero %q", in, got, want)
		}
	}
}

func TestParseTaskRemote(t *testing.T) {
	cases := []struct {
		in                     string
		kind, web, owner, repo string
	}{
		{"https://github.com/rodrigo-mcu/beth-studio.git", "github", "https://github.com", "rodrigo-mcu", "beth-studio"},
		{"git@github.com:o/r.git", "github", "https://github.com", "o", "r"},
		{"ssh://git@git.mcu.com.br:2222/mcu/app.git", "gitea", "https://git.mcu.com.br", "mcu", "app"},
		{"https://user:senha@git.mcu.com.br/mcu/app", "gitea", "https://git.mcu.com.br", "mcu", "app"},
		{"http://127.0.0.1:3000/o/r.git", "gitea", "http://127.0.0.1:3000", "o", "r"},
	}
	for _, c := range cases {
		rm, ok := parseTaskRemote(c.in)
		if !ok || rm.Kind != c.kind || rm.Web != c.web || rm.Owner != c.owner || rm.Repo != c.repo {
			t.Errorf("parseTaskRemote(%q) = %+v %v", c.in, rm, ok)
		}
	}
	for _, bad := range []string{"", `C:\repo`, "/srv/git/repo"} {
		if _, ok := parseTaskRemote(bad); ok {
			t.Errorf("parseTaskRemote(%q) aceitou", bad)
		}
	}
}

func TestTaskSecretFileAndRel(t *testing.T) {
	for _, p := range []string{".env", "cfg/.env.local", "a/server.pem", "id_ed25519", "x.PFX", "credentials.json", "AuthKey.p8"} {
		if !taskSecretFile(p) {
			t.Errorf("%s devia parecer segredo", p)
		}
	}
	for _, p := range []string{".env.example", "README.md", "src/key.go", "keys/index.ts"} {
		if taskSecretFile(p) {
			t.Errorf("%s não é segredo", p)
		}
	}
	for _, bad := range []string{"../x", "/etc/passwd", `C:\x`, ".git/config", "*.env", ""} {
		if _, err := taskCleanRel(bad); err == nil {
			t.Errorf("taskCleanRel(%q) aceitou", bad)
		}
	}
	if c, err := taskCleanRel(`config\local.json`); err != nil || c != "config/local.json" {
		t.Errorf("taskCleanRel = %q %v", c, err)
	}
}

func TestWslTaskArgvAndRedact(t *testing.T) {
	got := strings.Join(wslTaskArgv("Ubuntu", "/home/r/app", []string{"A=1"}, "git", "status"), " ")
	if got != "-d Ubuntu --cd /home/r/app --exec env A=1 git status" {
		t.Errorf("argv = %q", got)
	}
	if s := taskRedact("fatal: https://user:tok@github.com/o/r.git falhou"); strings.Contains(s, "tok") {
		t.Errorf("token apareceu: %s", s)
	}
	if rel, ok := (wslTaskRunner{}).rel("/home/r/app", "/home/r/app/.beth-worktrees"); !ok || rel != ".beth-worktrees" {
		t.Errorf("rel = %q %v", rel, ok)
	}
	if _, ok := (wslTaskRunner{}).rel("/home/r/app", "/home/r/app2/x"); ok {
		t.Error("rel aceitou pasta vizinha")
	}
	if p, err := taskRepoPath(taskSide{WSL: true, Distro: "Ubuntu"}, `\\wsl$\Ubuntu\home\r\app`); err != nil || p != "/home/r/app" {
		t.Errorf("taskRepoPath = %q %v", p, err)
	}
	if _, err := taskRepoPath(taskSide{}, `\\wsl.localhost\Ubuntu\home\r\app`); err == nil {
		t.Error("pasta do WSL num repositório do Windows devia ser recusada")
	}
}

func TestTaskSuggestMessage(t *testing.T) {
	if m := taskSuggestMessage([]taskFileChange{{Path: "a.go", Status: "alterado"}}); m != "Atualiza a.go" {
		t.Errorf("m = %q", m)
	}
	m := taskSuggestMessage([]taskFileChange{{Path: "src/a.go", Status: "novo"}, {Path: "src/b.go", Status: "novo"}})
	if !strings.HasPrefix(m, "Adiciona 2 arquivos em src\n\n- novo: src/a.go") {
		t.Errorf("m = %q", m)
	}
}

func TestGitTaskCreateListArchive(t *testing.T) {
	taskTestEnv(t)
	repo := newTaskRepo(t)
	g, f := newTestTasks(t, repo, nil)
	ctx := context.Background()

	resp, err := g.create(ctx, taskCreateReq{RepoID: "r1", Name: "Minha Tarefa", Prompt: "comece pelo README"})
	if err != nil {
		t.Fatal(err)
	}
	task := resp.Task
	if task.Branch != "beth/minha-tarefa" || task.Slug != "minha-tarefa" || task.Base != "main" {
		t.Fatalf("tarefa = %+v", task)
	}
	if resp.PaneID != 41 || len(f.launched) != 1 || f.launched[0].Command != "claude" || f.cwds[0] != task.Path {
		t.Fatalf("terminal: pane %d %+v %v", resp.PaneID, f.launched, f.cwds)
	}
	if !strings.HasSuffix(filepath.ToSlash(task.Path), "/repo/.beth-worktrees/minha-tarefa") {
		t.Fatalf("pasta = %s", task.Path)
	}
	if b, err := os.ReadFile(filepath.Join(task.Path, ".env")); err != nil || string(b) != "SEGREDO=1\n" {
		t.Fatalf(".env não foi copiado: %v", err)
	}
	if _, err := os.Stat(filepath.Join(task.Path, "solto.txt")); err == nil {
		t.Fatal("arquivo não ignorado foi copiado")
	}
	if _, err := os.Stat(filepath.Join(task.Path, "preparado.txt")); err != nil {
		t.Fatal("o script de preparação não rodou")
	}
	warn := strings.Join(resp.Warnings, "\n")
	if !strings.Contains(warn, "solto.txt: o git não ignora") || !strings.Contains(warn, "falta.txt: não existe") {
		t.Fatalf("avisos = %v", resp.Warnings)
	}
	if got := gitT(t, repo, "rev-parse", "--abbrev-ref", "beth/minha-tarefa"); got != "beth/minha-tarefa" {
		t.Fatal("branch não criada")
	}
	if st := gitT(t, repo, "status", "--porcelain"); strings.Contains(st, ".beth-worktrees") {
		t.Fatalf("a pasta das tarefas aparece no status: %s", st)
	}
	excl, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if strings.Count(string(excl), "/.beth-worktrees/") != 1 {
		t.Fatalf("exclude = %q", excl)
	}

	// o primeiro pedido vai ao agente
	deadline := time.Now().Add(3 * time.Second)
	for {
		f.mu.Lock()
		n := len(f.pasted)
		f.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(f.pasted) != 1 || f.pasted[0] != "comece pelo README" {
		t.Fatalf("pedido colado = %v", f.pasted)
	}

	// mesmo nome: branch e pasta novas, exclude sem repetir
	resp2, err := g.create(ctx, taskCreateReq{RepoID: "r1", Name: "minha tarefa", Agent: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Task.Branch != "beth/minha-tarefa-2" || f.launched[1].Command != "" {
		t.Fatalf("segunda = %+v %+v", resp2.Task, f.launched[1])
	}
	excl, _ = os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if strings.Count(string(excl), "/.beth-worktrees/") != 1 {
		t.Fatalf("exclude repetido: %q", excl)
	}

	_, views, err := g.list(ctx)
	if err != nil || len(views) != 2 {
		t.Fatalf("list: %v %d", err, len(views))
	}
	for _, v := range views {
		if !v.State.Exists || !v.State.PaneOpen || v.RepoName != "repo" {
			t.Fatalf("estado = %+v", v)
		}
	}

	// arquivar com mudança: pede confirmação e não apaga nada
	if err := os.WriteFile(filepath.Join(task.Path, "README.md"), []byte("mudou\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ar, err := g.archive(ctx, taskArchiveReq{ID: task.ID, DeleteBranch: true})
	if err != nil {
		t.Fatal(err)
	}
	if !ar.NeedConfirm || ar.State.Dirty == 0 || !ar.State.PaneOpen || ar.Archived {
		t.Fatalf("archive sem confirmar = %+v", ar)
	}
	if _, err := os.Stat(task.Path); err != nil {
		t.Fatal("a pasta sumiu sem confirmação")
	}
	ar, err = g.archive(ctx, taskArchiveReq{ID: task.ID, DeleteBranch: true, Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if !ar.Archived || len(f.killed) != 1 || f.killed[0] != 41 {
		t.Fatalf("archive = %+v killed %v", ar, f.killed)
	}
	if _, err := os.Stat(task.Path); !os.IsNotExist(err) {
		t.Fatal("a pasta da tarefa ficou")
	}
	if out, _ := exec.Command("git", "-C", repo, "branch", "--list", "beth/minha-tarefa").Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatal("a branch ficou")
	}
	d, _ := g.snapshot()
	if len(d.Tasks) != 1 || d.Tasks[0].ID != resp2.Task.ID {
		t.Fatalf("tarefas = %+v", d.Tasks)
	}
}

func TestGitTaskCreateDisabled(t *testing.T) {
	taskTestEnv(t)
	repo := newTaskRepo(t)
	g, _ := newTestTasks(t, repo, nil)
	_, _ = g.update(func(d *gitTasksData) error { d.Enabled = false; return nil })
	if _, err := g.create(context.Background(), taskCreateReq{RepoID: "r1", Name: "x"}); err == nil || !strings.Contains(err.Error(), "desligadas") {
		t.Fatalf("err = %v", err)
	}
}

// shipRepo: tarefa criada com origin apontando para url e push para um bare.
func shipRepo(t *testing.T, originURL string, helper bool) (*gitTasks, GitTask, string) {
	t.Helper()
	repo := newTaskRepo(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitT(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	gitT(t, repo, "remote", "add", "origin", originURL)
	gitT(t, repo, "config", "remote.origin.pushurl", bare)
	gitT(t, repo, "push", "-q", "origin", "main")
	if helper {
		gitT(t, repo, "config", "--add", "credential.helper", "!f() { echo username=x; echo password=tok-123; }; f")
	}
	g, _ := newTestTasks(t, repo, func(r *TaskRepo) { r.Setup = ""; r.Copy = nil })
	resp, err := g.create(context.Background(), taskCreateReq{RepoID: "r1", Name: "Ajuste"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resp.Task.Path, "novo.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return g, resp.Task, bare
}

func TestGitTaskShipGitHub(t *testing.T) {
	taskTestEnv(t)
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/pulls" {
			auth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"html_url":"https://github.com/o/r/pull/7"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	taskGitHubAPI = srv.URL
	g, task, bare := shipRepo(t, "https://github.com/o/r.git", true)
	ctx := context.Background()

	info, err := g.shipInfo(ctx, task.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if info.Branch != "beth/ajuste" || info.Base != "main" || len(info.Changes) != 1 || info.Suggested != "Adiciona novo.txt" || info.Remote == nil || info.Remote.Kind != "github" {
		t.Fatalf("info = %+v", info)
	}
	resp, err := g.ship(ctx, taskShipReq{ID: task.ID, Message: "Adiciona novo.txt", Commit: true, Push: true, PR: true, Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Committed == "" || !resp.Pushed || resp.PRURL != "https://github.com/o/r/pull/7" {
		t.Fatalf("resp = %+v", resp)
	}
	if auth != "token tok-123" || got["head"] != "beth/ajuste" || got["base"] != "main" || got["draft"] != true || got["title"] != "Adiciona novo.txt" {
		t.Fatalf("pedido = %v auth=%q", got, auth)
	}
	if out := gitT(t, filepath.Dir(bare), "--git-dir", bare, "log", "-1", "--format=%s", "beth/ajuste"); out != "Adiciona novo.txt" {
		t.Fatalf("remoto = %q", out)
	}
	if strings.Contains(strings.Join(resp.Warnings, " "), "tok-123") {
		t.Fatal("token nos avisos")
	}
}

func TestGitTaskShipRefusesSecretAndBase(t *testing.T) {
	taskTestEnv(t)
	g, task, _ := shipRepo(t, "https://github.com/o/r.git", false)
	if err := os.WriteFile(filepath.Join(task.Path, "server.pem"), []byte("-----BEGIN-----\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := g.ship(context.Background(), taskShipReq{ID: task.ID, Message: "x", Commit: true})
	if err == nil || !strings.Contains(err.Error(), "server.pem") {
		t.Fatalf("err = %v", err)
	}
	if staged := gitT(t, task.Path, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("ficou preparado: %s", staged)
	}
	if n := gitT(t, task.Path, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("commit feito: %s", n)
	}
	// PR a partir da própria base é recusado
	_, err = g.ship(context.Background(), taskShipReq{Path: task.Root, PR: true, Base: "main"})
	if err == nil || !strings.Contains(err.Error(), "própria branch base") {
		t.Fatalf("err = %v", err)
	}
}

func TestGitTaskShipNoTokenGivesCompareLink(t *testing.T) {
	taskTestEnv(t)
	g, task, _ := shipRepo(t, "https://git.mcu.com.br/mcu/app.git", false)
	resp, err := g.ship(context.Background(), taskShipReq{ID: task.ID, Message: "m", Commit: true, Push: true, PR: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.PRURL != "" || resp.CompareURL != "https://git.mcu.com.br/mcu/app/compare/main...beth/ajuste" {
		t.Fatalf("resp = %+v", resp)
	}
	if !strings.Contains(strings.Join(resp.Warnings, " "), "sem token") {
		t.Fatalf("avisos = %v", resp.Warnings)
	}
}

func TestGitTaskGiteaExistingPRAndIssue(t *testing.T) {
	taskTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/o/r/pulls":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"pull request already exists"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/o/r/pulls":
			_, _ = w.Write([]byte(`[{"html_url":"http://x/o/r/pulls/1","head":{"ref":"outra"}},{"html_url":"http://x/o/r/pulls/2","head":{"ref":"beth/ajuste"}}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/o/r/issues/12":
			_, _ = w.Write([]byte(`{"number":12,"title":"Login quebra","body":"passos","html_url":"http://x/o/r/issues/12"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g, task, _ := shipRepo(t, srv.URL+"/o/r.git", true)
	resp, err := g.ship(context.Background(), taskShipReq{ID: task.ID, Message: "m", Commit: true, PR: true, Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.PRURL != "http://x/o/r/pulls/2" || !resp.PRExisted {
		t.Fatalf("resp = %+v", resp)
	}
	is, err := taskFetchIssue(context.Background(), localTaskRunner{}, task.Path, "#12")
	if err != nil || is.Title != "Login quebra" || is.Body != "passos" || is.Number != 12 {
		t.Fatalf("issue = %+v %v", is, err)
	}
	p := taskIssuePrompt(is, "")
	if !strings.HasPrefix(p, "Resolva a issue #12: Login quebra\nhttp://x/o/r/issues/12") || !strings.Contains(p, "passos") {
		t.Fatalf("prompt = %q", p)
	}
}

func TestGitTaskCreateFromGitHubIssue(t *testing.T) {
	taskTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/issues/5" {
			_, _ = w.Write([]byte(`{"number":5,"title":"Botão some no Mac","body":"detalhes","html_url":"https://github.com/o/r/issues/5"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	taskGitHubAPI = srv.URL
	repo := newTaskRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/o/r.git")
	g, f := newTestTasks(t, repo, func(r *TaskRepo) { r.Setup = ""; r.Copy = nil })
	f.pastedCh = make(chan string, 1)
	resp, err := g.create(context.Background(), taskCreateReq{RepoID: "r1", Issue: "https://github.com/o/r/issues/5"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Task.Branch != "beth/issue-5-botao-some-no-mac" || resp.Task.Issue == nil || resp.Task.Issue.Number != 5 {
		t.Fatalf("tarefa = %+v", resp.Task)
	}
	select {
	case p := <-f.pastedCh:
		if !strings.HasPrefix(p, "Resolva a issue #5: Botão some no Mac") {
			t.Fatalf("prompt = %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("o pedido da issue não foi colado")
	}
	if _, err := g.create(context.Background(), taskCreateReq{RepoID: "r1", Issue: "https://github.com/o/r/issues/99"}); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Fatalf("issue inexistente: %v", err)
	}
}

func TestGitTasksConfigOnlyOnPC(t *testing.T) {
	if !remoteBlocked("/api/tasks/config", http.MethodPost) {
		t.Fatal("configurar repositórios e scripts pelo Studio remoto devia ser recusado")
	}
	if remoteBlocked("/api/tasks", http.MethodGet) {
		t.Fatal("a lista de tarefas pode ser lida no Studio remoto")
	}
}
