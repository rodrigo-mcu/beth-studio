package main

// claude_studio_api.go — /api/claude-studio. Só no PC (remote_gate.go).
//
//	GET  /api/claude-studio                -> cstView
//	GET  /api/claude-studio/panes          -> cstPanesView (os terminais abertos neste perfil)
//	POST /api/claude-studio/save {provider, key}    -> cstView + {id}
//	POST /api/claude-studio/remove {id}             -> cstView
//	POST /api/claude-studio/test {id, side}         -> cstView + {test}
//	POST /api/claude-studio/use {id, side, force}   -> cstView; 409 {error, code} se o teste falhar
//	POST /api/claude-studio/undo {side}             -> cstView
//	POST /api/claude-studio/install {side}          -> cstView
//	POST /api/claude-studio/options {side, no_mouse?, mode?} -> cstView
//	POST /api/claude-studio/open {side}             -> {pane_id}
//	POST /api/claude-studio/balance {}              -> cstView
//	GET  /api/claude-studio/usage                   -> cstUsageView
//	     /api/claude-studio/spend, /spend-key       -> claude_studio_spend.go
//	     /api/claude-studio/router...               -> claude_router_api.go
//
// Nenhuma resposta leva chave, nem o apiKeyHelper do perfil (que pode ter uma dentro).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type cstSideView struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Running bool   `json:"running"`
	Exists  bool   `json:"exists"`
	Profile string `json:"profile"` // ~/.claude-silk
	Error   string `json:"error,omitempty"`
	// Provider: o id em uso; "" = nenhum (perfil sem endereço próprio)
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	Context   int    `json:"context,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
	Pinned    string `json:"pinned,omitempty"`
	Terminals []int  `json:"terminals"`
	CanUndo   bool   `json:"can_undo,omitempty"`
	Command   string `json:"command"` // "" | ours | other
	// Router: o perfil usa o Beth Studio Router (claude_router_studio.go)
	Router bool `json:"router,omitempty"`
	// Options: o mouse e o modo de permissão do perfil; nil = não deu para ler
	Options *cstOptions `json:"options,omitempty"`
}

type cstProviderView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Catalog  string   `json:"catalog,omitempty"`
	BaseURL  string   `json:"base_url"`
	API      string   `json:"api,omitempty"`     // cstProvider.API
	Reasons  string   `json:"reasons,omitempty"` // cstProvider.Reasons
	HasKey   bool     `json:"has_key"`
	KeySides []string `json:"helper_sides"` // lados em que vale o comando que o perfil já tinha
	Test     *cstTest `json:"test,omitempty"`
	Balance  string   `json:"balance,omitempty"`
	NoBal    string   `json:"balance_note,omitempty"`
	Panel    bool     `json:"panel,omitempty"` // tem painel de uso (claude_studio_spend.go)
	cstModels
}

type cstView struct {
	Sides     []cstSideView     `json:"sides"`
	Providers []cstProviderView `json:"providers"`
	Catalog   []cstCatalogItem  `json:"catalog"`
	ID        string            `json:"id,omitempty"`
	Test      *cstTest          `json:"test,omitempty"`
	Error     string            `json:"error,omitempty"`
}

func cstProviderViews(d cstStoreData) []cstProviderView {
	out := []cstProviderView{}
	for _, p := range d.Providers {
		v := cstProviderView{ID: p.ID, Name: p.Name, Catalog: p.Catalog, BaseURL: p.BaseURL, API: p.API, Reasons: p.Reasons, HasKey: cstKey(p.ID) != "", KeySides: []string{}, Test: p.Test, cstModels: p.cstModels, Panel: cstPanelOf(p) != nil}
		for s := range p.Helpers {
			v.KeySides = append(v.KeySides, s)
		}
		cstBalances.Lock()
		b := cstBalances.m[cstBalanceKey(p)]
		v.Balance, v.NoBal = b.Text, b.Note
		cstBalances.Unlock()
		out = append(out, v)
	}
	return out
}

// cstTerminals: os terminais abertos com o Claude neste perfil.
func cstTerminals(s cstSide, recs []agentRecord, live map[int]bool) []int {
	out := []int{}
	if s.Home == "" || s.Profile == "" {
		return out
	}
	norm := func(p string) string { return strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/") }
	want := norm(s.dir())
	for pane := range live {
		r, ok := chatRecordFor(recs, pane)
		if !ok || (r.Side == "wsl") != (s.Kind == "wsl") {
			continue
		}
		if p := norm(r.Profile); p == want || (s.Kind == "windows" && strings.EqualFold(p, want)) {
			out = append(out, pane)
		}
	}
	sort.Ints(out)
	return out
}

func (h *hub) cstLive() map[int]bool {
	h.mu.Lock()
	raw := h.lastList
	h.mu.Unlock()
	var ev struct {
		Panes []struct {
			ID int `json:"pane_id"`
		} `json:"panes"`
	}
	_ = json.Unmarshal(raw, &ev)
	out := map[int]bool{}
	for _, p := range ev.Panes {
		out[p.ID] = true
	}
	return out
}

// cstRecords: trocável nos testes.
var cstRecords = func() []agentRecord { return agentRecordsFor(agentSessionsDir(), settings.hostID()) }

// cstReadSide: o provedor em uso num lado (importa para o cadastro o que ainda não está nele).
func cstReadSide(s cstSide) (id string, cfg cstCfg, err error) {
	if err := s.usable(); err != nil || !s.Exists {
		return "", cfg, err
	}
	b, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return "", cfg, err
	}
	if cfg, err = cstReadCfg(b); err != nil {
		return "", cfg, err
	}
	id, err = cstImport(s.ID, cfg)
	return id, cfg, err
}

func (h *hub) cstState(ctx context.Context) cstView {
	v := cstView{Sides: []cstSideView{}, Providers: []cstProviderView{}, Catalog: cstCatalog}
	recs, live := cstRecords(), h.cstLive()
	for _, s := range cstSides(ctx) {
		sv := cstSideView{ID: s.ID, Label: s.Label, Running: s.Running, Exists: s.Exists, Profile: "~/" + s.Profile, Error: s.Err, Terminals: []int{}}
		if s.Running && s.Err == "" {
			id, cfg, err := cstReadSide(s)
			if err != nil {
				sv.Error = err.Error()
			}
			sv.Provider, sv.Model, sv.Context, sv.Pinned = id, cfg.full().Main, cfg.Context, cfg.Pinned
			if p, err := cst.provider(id); err == nil {
				helper, _ := cstHelperFor(p, s)
				sv.Stale = cstStale(cfg, p, helper)
			}
			sv.Router = cfg.router()
			if s.Exists {
				if b, err := s.fs.read(s.Profile + "/settings.json"); err == nil {
					if o, err := cstReadOptions(b); err == nil {
						sv.Options = &o
					}
				}
			}
			sv.Terminals = cstTerminals(s, recs, live)
			prev, _ := s.fs.read(s.Profile + "/" + cstPrevFile)
			sv.CanUndo = len(prev) > 0
			if sv.Command, err = s.fs.command(ctx); err != nil && sv.Error == "" {
				sv.Error = err.Error()
			}
		}
		v.Sides = append(v.Sides, sv)
	}
	d, err := cst.load()
	if err != nil {
		v.Error = err.Error()
	}
	v.Providers = cstProviderViews(d)
	return v
}

// --- os terminais deste perfil (chat e cabeçalho) -----------------------------------

type cstPane struct {
	Side     string `json:"side"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	Context  int    `json:"context,omitempty"`
	Router   bool   `json:"router,omitempty"`
}

type cstPanesView struct {
	Panes     map[int]cstPane `json:"panes"`
	Providers []cstPaneProv   `json:"providers"`
}

// cstPaneProv: uma opção do seletor do terminal.
type cstPaneProv struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Model string   `json:"model"`
	Sides []string `json:"sides,omitempty"` // vazio = qualquer lado (chave no cofre)
	NoKey bool     `json:"no_key,omitempty"`
	API   string   `json:"api,omitempty"` // da OpenAI: só pelo Router, não dá para escolher aqui
}

var cstPanesCache struct {
	sync.Mutex
	at time.Time
	v  cstPanesView
}

func cstPanesReset() {
	cstPanesCache.Lock()
	cstPanesCache.at = time.Time{}
	cstPanesCache.Unlock()
}

func (h *hub) cstPanes(ctx context.Context) cstPanesView {
	cstPanesCache.Lock()
	defer cstPanesCache.Unlock()
	if time.Since(cstPanesCache.at) < 5*time.Second && cstPanesCache.v.Panes != nil {
		return cstPanesCache.v
	}
	v := cstPanesView{Panes: map[int]cstPane{}, Providers: []cstPaneProv{}}
	recs, live := cstRecords(), h.cstLive()
	found := false
	for _, r := range recs { // sem nenhum terminal assim, nada é lido (nem o WSL consultado)
		if r.Ended == 0 && live[r.Pane] && (strings.HasSuffix(r.Profile, cstProfileSilk) || strings.HasSuffix(r.Profile, cstProfileOwn)) {
			found = true
			break
		}
	}
	if found {
		for _, s := range cstSides(ctx) {
			panes := cstTerminals(s, recs, live)
			if len(panes) == 0 {
				continue
			}
			id, cfg, err := cstReadSide(s)
			if err != nil {
				continue
			}
			p, _ := cst.provider(id)
			name := p.Name
			if cfg.router() {
				name = rtrName
			}
			for _, n := range panes {
				v.Panes[n] = cstPane{Side: s.ID, Provider: id, Name: name, Context: cfg.Context, Router: cfg.router()}
			}
		}
		if d, err := cst.load(); err == nil {
			for _, p := range d.Providers {
				o := cstPaneProv{ID: p.ID, Name: p.Name, Model: p.full().Main, API: p.API}
				if cstKey(p.ID) == "" {
					for s := range p.Helpers {
						o.Sides = append(o.Sides, s)
					}
					o.NoKey = len(o.Sides) == 0
				}
				v.Providers = append(v.Providers, o)
			}
		}
	}
	cstPanesCache.at, cstPanesCache.v = time.Now(), v
	return v
}

// cstShellFor: o shell de um lado para abrir o claude-studio.
func cstShellFor(s cstSide, shells []trayShell) string {
	if s.Kind == "wsl" {
		for _, sh := range shells {
			if launcherIsWSL(sh.ID) && wslDistroForShell(sh.ID, "", listWSLDistros(), defaultWSLDistro()) == s.Distro {
				return sh.ID
			}
		}
		return ""
	}
	for _, want := range []string{"pwsh", "powershell", "cmd", "login"} {
		for _, sh := range shells {
			if sh.ID == want {
				return sh.ID
			}
		}
	}
	for _, sh := range shells {
		if s.Kind == "local" && !launcherIsWSL(sh.ID) {
			return sh.ID
		}
	}
	return ""
}

func (s *server) serveClaudeStudio(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Claude Studio só no computador"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/claude-studio")
	if path == "/router" || strings.HasPrefix(path, "/router/") {
		s.serveClaudeRouter(w, r, strings.TrimPrefix(path, "/router"))
		return
	}
	if path == "" || path == "/" || path == "/panes" || path == "/usage" || path == "/spend" {
		if r.Method != http.MethodGet {
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		if path == "/panes" {
			writeJSON(w, http.StatusOK, s.hub.cstPanes(r.Context()))
			return
		}
		if path == "/spend" {
			v, err := cstSpendOf(r.Context(), r.URL.Query().Get("id"), cstSpendDays(r.URL.Query().Get("dias")))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, v)
			return
		}
		if path == "/usage" {
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			defer cancel()
			v, err := cstUsageNow(ctx, time.Now())
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, v)
			return
		}
		writeJSON(w, http.StatusOK, s.hub.cstState(r.Context()))
		return
	}
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST application/json"})
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		ID       string  `json:"id"`
		Side     string  `json:"side"`
		Force    bool    `json:"force"`
		NoMouse  *bool   `json:"no_mouse"`
		Mode     *string `json:"mode"`
		Key      string  `json:"key"`
		Provider struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Catalog string `json:"catalog"`
			BaseURL string `json:"base_url"`
			API     string `json:"api"`
			Reasons string `json:"reasons"`
			cstModels
		} `json:"provider"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	fail := func(err error) {
		var ce *cstError
		if errors.As(err, &ce) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": ce.Msg, "code": ce.Code})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	// fechar a janela no meio não interrompe uma gravação
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	side := func() (cstSide, bool) {
		sd, err := cstSideByID(ctx, body.Side)
		if err != nil {
			fail(err)
			return sd, false
		}
		return sd, true
	}
	var newID string
	var test *cstTest
	switch path {
	case "/save":
		b := body.Provider
		in := cstProvider{ID: b.ID, Name: b.Name, Catalog: b.Catalog, BaseURL: b.BaseURL, API: b.API, Reasons: b.Reasons, cstModels: b.cstModels}
		var list []rtrListed
		if c, err := rtrLoad(); err == nil && c.On && strings.TrimSpace(in.Main) == "" { // com o Router, a lista do provedor escolhe
			if in.Main, list, err = rtrFirstModel(ctx, in, body.Key); err != nil {
				fail(err)
				return
			}
		}
		id, err := cstSave(in, body.Key)
		if err != nil {
			fail(err)
			return
		}
		newID = id
		rtrProviderSaved(id, list)
	case "/remove":
		if err := cstRemove(ctx, body.ID, cstSides(ctx)); err != nil {
			fail(err)
			return
		}
	case "/test":
		p, err := cst.provider(body.ID)
		if err != nil {
			fail(err)
			return
		}
		sd, ok := side()
		if !ok {
			return
		}
		t := cstTestProvider(ctx, p, sd)
		test = &t
	case "/use", "/undo", "/install", "/options":
		sd, ok := side()
		if !ok {
			return
		}
		var err error
		switch path {
		case "/use":
			err = cstUse(ctx, body.ID, sd, body.Force)
		case "/undo":
			err = cstUndo(ctx, sd)
		case "/options":
			err = cstSaveOptions(ctx, sd, body.NoMouse, body.Mode)
		default:
			if err = sd.usable(); err == nil {
				err = sd.fs.install(ctx)
			}
		}
		if err != nil {
			fail(err)
			return
		}
	case "/open":
		sd, ok := side()
		if !ok {
			return
		}
		if st, err := sd.fs.command(ctx); err != nil || st != "ours" {
			fail(errors.New("instale o comando claude-studio antes"))
			return
		}
		shell := cstShellFor(sd, s.hub.shellsList())
		if shell == "" {
			fail(errors.New("não achei um terminal para abrir nesse lado"))
			return
		}
		pane, err := s.hub.launch(ctx, Launcher{Name: "Claude Studio", ShellID: shell, Command: cstCommandName}, "")
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane_id": pane})
		return
	case "/spend-key":
		warn, err := cstSpendSetKey(ctx, body.ID, body.Key)
		if err != nil {
			fail(err)
			return
		}
		v, err := cstSpendOf(ctx, body.ID, cstSpendDays(r.URL.Query().Get("dias")))
		if err != nil {
			fail(err)
			return
		}
		v.Warn = warn
		writeJSON(w, http.StatusOK, v)
		return
	case "/balance":
		d, err := cst.load()
		if err != nil {
			fail(err)
			return
		}
		var wg sync.WaitGroup
		sides := cstSides(ctx)
		for _, p := range d.Providers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cstRefreshBalance(ctx, p, sides)
			}()
		}
		wg.Wait()
	default:
		http.NotFound(w, r)
		return
	}
	cstPanesReset()
	v := s.hub.cstState(ctx)
	v.ID, v.Test = newID, test
	writeJSON(w, http.StatusOK, v)
}
