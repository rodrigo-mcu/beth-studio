package main

// git_tasks_api.go — rotas /api/tasks* (git_tasks.go) e a ligação com o hub.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

var (
	gitTasksOnce sync.Once
	gitTasksInst *gitTasks
)

func newHubGitTasks(h *hub) *gitTasks {
	return &gitTasks{
		file: gitTasksPath(),
		deps: gitTasksDeps{
			launch: h.launch,
			paste:  h.pastePrompt,
			waitAgent: func(ctx context.Context, pane int, agent string) error {
				return h.waitAgentIn(ctx, pane, agent, autoAgentWait)
			},
			panes: func() map[int]bool {
				h.mu.Lock()
				list := h.lastList
				h.mu.Unlock()
				out := map[int]bool{}
				for _, p := range panesFromList(list) {
					out[p.ID] = true
				}
				return out
			},
			kill: func(pane int) error {
				if h.readOnly {
					return errors.New("modo somente leitura")
				}
				if h.bridge == nil {
					return errBridgeDown
				}
				lifeLog(fmt.Sprintf("tarefa arquivada: fecha o terminal #%d (confirmado pela pessoa)", pane))
				return h.bridge.write(map[string]any{"op": "kill", "pane_id": pane})
			},
			sideOf: taskSideOfShell,
		},
	}
}

// taskSideOfShell: o shell do repositório decide onde o git roda.
func taskSideOfShell(shellID string) taskSide {
	if !launcherIsWSL(shellID) {
		return taskSide{}
	}
	return taskSide{WSL: true, Distro: wslDistroForShell(shellID, "", listWSLDistros(), defaultWSLDistro())}
}

func (s *server) gitTasks() *gitTasks {
	gitTasksOnce.Do(func() { gitTasksInst = newHubGitTasks(s.hub) })
	return gitTasksInst
}

func taskErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

func (s *server) serveGitTasks(w http.ResponseWriter, r *http.Request) {
	g := s.gitTasks()
	if r.URL.Path == "/api/tasks" {
		if r.Method != http.MethodGet {
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		d, err := g.snapshot()
		if err != nil {
			taskErr(w, err)
			return
		}
		views := []taskView{}
		if d.Enabled && r.URL.Query().Get("light") == "" {
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			_, views, err = g.list(ctx)
			cancel()
			if err != nil {
				taskErr(w, err)
				return
			}
		}
		agents := []string{}
		for id := range taskAgentCmd {
			agents = append(agents, id)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": d.Enabled, "repos": d.Repos, "tasks": views,
			"shells": shellViews(s.hub.shellsList()), "agents": agents,
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly && r.URL.Path != "/api/tasks/ship/info" && r.URL.Path != "/api/tasks/agent-message" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	dec := func(v any) bool {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(v) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return false
		}
		return true
	}
	switch r.URL.Path {
	case "/api/tasks/config":
		var body struct {
			Enabled bool       `json:"enabled"`
			Repos   []TaskRepo `json:"repos"`
		}
		if !dec(&body) {
			return
		}
		repos, err := cleanTaskRepos(body.Repos)
		if err != nil {
			taskErr(w, err)
			return
		}
		d, err := g.update(func(d *gitTasksData) error {
			d.Enabled = body.Enabled
			d.Repos = repos
			return nil
		})
		if err != nil {
			taskErr(w, err)
			return
		}
		lifeLog(fmt.Sprintf("tarefas isoladas: ligado=%v, %d repositórios", d.Enabled, len(d.Repos)))
		writeJSON(w, http.StatusOK, map[string]any{"enabled": d.Enabled, "repos": d.Repos})
	case "/api/tasks/create":
		var body taskCreateReq
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), taskScriptTimeout+2*time.Minute)
		defer cancel()
		resp, err := g.create(ctx, body)
		if err != nil {
			taskErr(w, err)
			return
		}
		lifeLog(fmt.Sprintf("tarefa %s criada (%s), terminal #%d", resp.Task.ID, resp.Task.Branch, resp.PaneID))
		writeJSON(w, http.StatusOK, resp)
	case "/api/tasks/open":
		var body struct {
			ID string `json:"id"`
		}
		if !dec(&body) {
			return
		}
		t, err := g.taskByID(body.ID)
		if err != nil {
			taskErr(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		pane, err := g.openPane(ctx, t, "")
		if err != nil {
			taskErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane_id": pane, "name": t.Name})
	case "/api/tasks/archive":
		var body taskArchiveReq
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), taskScriptTimeout+time.Minute)
		defer cancel()
		resp, err := g.archive(ctx, body)
		if err != nil {
			taskErr(w, err)
			return
		}
		if resp.NeedConfirm {
			writeJSON(w, http.StatusOK, resp) // nada foi apagado: a tela mostra o que se perde
			return
		}
		lifeLog(fmt.Sprintf("tarefa %s arquivada", body.ID))
		writeJSON(w, http.StatusOK, resp)
	case "/api/tasks/issue":
		var body struct {
			RepoID string `json:"repo_id"`
			Ref    string `json:"ref"`
		}
		if !dec(&body) {
			return
		}
		d, err := g.snapshot()
		if err != nil {
			taskErr(w, err)
			return
		}
		repo, ok := g.repoByID(d, body.RepoID)
		if !ok {
			taskErr(w, errors.New("escolha um repositório configurado"))
			return
		}
		side := g.deps.sideOf(repo.ShellID)
		rp, err := taskRepoPath(side, repo.Path)
		if err != nil {
			taskErr(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		is, err := taskFetchIssue(ctx, taskRunnerFor(side), rp, body.Ref)
		if err != nil {
			taskErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"number": is.Number, "title": is.Title, "body": is.Body, "url": is.URL})
	case "/api/tasks/ship/info":
		var body struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		info, err := g.shipInfo(ctx, body.ID, body.Path)
		if err != nil {
			taskErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, info)
	case "/api/tasks/ship":
		var body taskShipReq
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Minute)
		defer cancel()
		resp, err := g.ship(ctx, body)
		if err != nil {
			taskErr(w, err)
			return
		}
		lifeLog(fmt.Sprintf("commit/push/PR pelo Studio: commit=%v push=%v pr=%v", resp.Committed != "", resp.Pushed, resp.PRURL != ""))
		writeJSON(w, http.StatusOK, resp)
	case "/api/tasks/ask-message":
		var body struct {
			ID string `json:"id"`
		}
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := g.askMessage(ctx, body.ID); err != nil {
			taskErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "/api/tasks/agent-message":
		var body struct {
			ID string `json:"id"`
		}
		if !dec(&body) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		msg, err := g.agentMessage(ctx, body.ID)
		if err != nil {
			taskErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": msg})
	default:
		http.NotFound(w, r)
	}
}
