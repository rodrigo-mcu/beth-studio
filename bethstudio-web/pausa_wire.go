package main

// pausa_wire.go — liga a pausa combinada (pausa.go) ao Studio de verdade:
// ponte, receita, supervisor, restauração e as rotas /api/pausa (só no PC).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func pausaStatePath() string { return filepath.Join(dataDir(), "pausa-combinada.json") }
func pausaDir() string       { return filepath.Join(dataDir(), "pausa") }

// pausaHistStat: o .jsonl da sessão só do lado do agente (no Windows não
// precisa olhar o WSL, e o contrário).
func pausaHistStat(sid, side string) (int64, bool) {
	if !agentSessionIDRe.MatchString(sid) {
		return 0, false
	}
	home := windowsHomeDir()
	var distros []string
	if side == "wsl" {
		home = ""
		distros = listWSLDistros()
	}
	for _, g := range sessionHistoryGlobs(home, distros, sid) {
		if m, _ := filepath.Glob(g); len(m) > 0 {
			if st, err := os.Stat(m[0]); err == nil {
				return st.Size(), true
			}
		}
	}
	return 0, false
}

// pausaFileTime: o arquivo existe? No WSL, pelo caminho de rede de cada
// distro (com prazo: um WSL parado não pode travar a pausa).
func pausaFileTime(side, p string) (time.Time, bool) {
	if p == "" {
		return time.Time{}, false
	}
	stat := func(q string) (time.Time, bool) {
		st, err := os.Stat(q)
		if err != nil || st.IsDir() {
			return time.Time{}, false
		}
		return st.ModTime(), true
	}
	if side != "wsl" && !strings.HasPrefix(p, "/") {
		return stat(p)
	}
	type res struct {
		t  time.Time
		ok bool
	}
	ch := make(chan res, 1)
	go func() {
		for _, d := range listWSLDistros() {
			if !safeDistroName(d) {
				continue
			}
			if t, ok := stat(`\\wsl.localhost\` + d + strings.ReplaceAll(p, "/", `\`)); ok {
				ch <- res{t, true}
				return
			}
		}
		ch <- res{}
	}()
	select {
	case r := <-ch:
		return r.t, r.ok
	case <-time.After(3 * time.Second):
		return time.Time{}, false
	}
}

// pendingHostNew: os .new que a próxima subida do host vai aplicar.
func pendingHostNew() []string {
	exe, err := hostExePath()
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range hostLockedFiles {
		if st, err := os.Stat(filepath.Join(filepath.Dir(exe), n+".new")); err == nil && st.Mode().IsRegular() {
			out = append(out, n+".new")
		}
	}
	return out
}

// flushNow: grava a receita agora (sem esperar o debounce).
func (c *restoreCoordinator) flushNow() {
	c.mu.Lock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.mu.Unlock()
	c.flush()
}

// pausaRestartHost: encerra o host pelo caminho oficial, regrava a receita
// copiada e sobe outro pelo supervisor (que aplica os .new). Devolve as
// trocas aplicadas.
func (h *hub) pausaRestartHost(f specsFile) ([]string, error) {
	if h.sup == nil {
		return nil, errors.New("esta janela não supervisiona o host")
	}
	ctl := h.sup.ctl
	pend := pendingHostNew()
	if h.restore != nil {
		h.restore.hold(true)
		defer h.restore.hold(false)
	}
	h.sup.Hold(true)
	released := false
	defer func() {
		if !released {
			h.sup.Hold(false)
		}
	}()
	lifeLog("pausa combinada: encerrando o host para reiniciar (confirmado pelo usuário)")
	if err := ctl.RequestQuit("Studio — Reiniciar com pausa combinada (confirmado pelo usuário)"); err != nil && ctl.Running() {
		lifeLog("pausa combinada: o host não aceitou o pedido de saída: " + err.Error())
		return nil, err
	}
	deadline := time.Now().Add(15 * time.Second)
	for ctl.Running() && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if ctl.Running() {
		return nil, errors.New("o host não saiu em 15 s")
	}
	if len(f.Specs) > 0 {
		f.SavedAt = time.Now().Format(time.RFC3339)
		if err := saveSpecs(specsPath(), f); err != nil {
			lifeLog("pausa combinada: não regravei a receita: " + err.Error())
		}
	}
	if h.restore != nil {
		h.restore.hold(false)
	}
	h.sup.Hold(false)
	released = true
	h.sup.Retry() // sobe o host (Start aplica os .new) e zera o limitador de quedas
	deadline = time.Now().Add(60 * time.Second)
	for !ctl.Running() && time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond)
		h.sup.Tick()
	}
	if !ctl.Running() {
		return pend, errors.New("o host não voltou em 60 s; o supervisor continua tentando")
	}
	var applied []string
	for _, n := range pend {
		if _, err := os.Stat(filepath.Join(filepath.Dir(mustHostExe()), n)); err != nil {
			applied = append(applied, n)
		}
	}
	lifeLog(fmt.Sprintf("pausa combinada: host reiniciado (%d atualizações aplicadas)", len(applied)))
	return applied, nil
}

func mustHostExe() string {
	p, _ := hostExePath()
	return p
}

// newHubPausa monta a pausa com as dependências de verdade.
func newHubPausa(h *hub) *pausaCoord {
	d := pausaDeps{
		now: time.Now,
		save: func(b []byte) error {
			return writeDurableWithBackup(pausaStatePath(), b)
		},
		load: func() ([]byte, bool) {
			b, err := os.ReadFile(pausaStatePath())
			if err != nil {
				return nil, false
			}
			if !json.Valid(stripBOM(b)) {
				if bak, ok := recoverFromBackup(pausaStatePath(), errors.New("ilegível"), json.Valid); ok {
					return bak, true
				}
				return nil, false
			}
			return stripBOM(b), true
		},
		archive: func(id string, b []byte) {
			_ = os.MkdirAll(pausaDir(), 0o755)
			_ = writeDurable(filepath.Join(pausaDir(), "pausa-"+id+".json"), b)
		},
		hostID:  settings.hostID,
		records: func(host string) []agentRecord { return agentRecordsFor(agentSessionsDir(), host) },
		ponteFind: func(sid string) (ponteAgent, bool) {
			if !settings.ponte().Enabled {
				return ponteAgent{}, false
			}
			return ponte.findSession(sid)
		},
		ponteSend: func(id, text string) error {
			_, err := ponte.sendFromStudio(id, text)
			return err
		},
		histStat:  pausaHistStat,
		fileTime:  pausaFileTime,
		livePanes: h.livePaneIDs,
		flushRecipe: func() {
			if h.restore != nil {
				h.restore.flushNow()
			}
		},
		recipe: func() (specsFile, bool) { return loadSpecs(specsPath()) },
		copyRecipe: func(f specsFile, id string) (string, error) {
			if err := os.MkdirAll(pausaDir(), 0o755); err != nil {
				return "", err
			}
			p := filepath.Join(pausaDir(), "receita-"+id+".json")
			return p, saveSpecs(p, f)
		},
		pendingNew:  pendingHostNew,
		restartHost: h.pausaRestartHost,
		resumeIn: func(o resumeOffer) error {
			return h.resumeIn(o, settings.agentResume().Command)
		},
		setOffers: h.setResumeOffers,
		startResume: func(run, rest []resumeOffer) {
			// lotes de 3, 8 s entre lotes, 3 s antes do primeiro (o shell novo ainda sobe)
			h.startResumeQueue("pausa", run, rest, pausaBatchSize, 8*time.Second, 3*time.Second)
		},
		logf: func(format string, args ...any) {
			eventsLog.note("studio", format, args...)
		},
	}
	return newPausaCoord(d)
}

// runPausa: avança a pausa a cada 2 s e recebe as respostas a "Beth Studio".
func (h *hub) runPausa(ctx context.Context) {
	if h.pausa == nil {
		return
	}
	ponte.setStudioInbox(h.pausa.Reply)
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			ponte.setStudioInbox(nil)
			return
		case <-t.C:
			h.pausa.Tick()
		}
	}
}

// pausaView: o estado e o que a janela precisa saber.
type pausaView struct {
	pausaState
	Blockers     int    `json:"blockers"`
	PonteOn      bool   `json:"ponte_on"`
	ResumeMode   string `json:"resume_mode"`
	Supervised   bool   `json:"supervised"`
	RemainingSec int64  `json:"remaining_sec"`
}

func (h *hub) pausaViewNow() pausaView {
	st := h.pausa.State()
	v := pausaView{pausaState: st, Blockers: st.blockers(), PonteOn: settings.ponte().Enabled,
		ResumeMode: settings.agentResume().Mode, Supervised: h.sup != nil}
	if st.Stage == pausaWaiting {
		if r := (st.Deadline - time.Now().UnixMilli()) / 1000; r > 0 {
			v.RemainingSec = r
		}
	}
	if v.Agents == nil {
		v.Agents = []pausaAgent{}
	}
	return v
}

// servePausa:
//
//	GET  /api/pausa                       -> pausaView
//	POST /api/pausa/start   {minutes, panes:[{pane,phase,label,cwd}]}
//	POST /api/pausa/phases  {phases:{pane:phase}}
//	POST /api/pausa/more | /cancel | /close
//	POST /api/pausa/skip    {pane}
//	POST /api/pausa/accept  {pane}  (-1 = receita)
//	POST /api/pausa/restart {confirm:true}
func (s *server) servePausa(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A pausa combinada só existe no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil || h.pausa == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/pausa")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, h.pausaViewNow())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if h.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		Minutes int            `json:"minutes"`
		Panes   []pausaPane    `json:"panes"`
		Phases  map[int]string `json:"phases"`
		Pane    int            `json:"pane"`
		Confirm bool           `json:"confirm"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
	}
	var err error
	switch path {
	case "/start":
		_, err = h.pausa.Start(body.Minutes, body.Panes)
	case "/phases":
		h.pausa.Phases(body.Phases)
	case "/more":
		err = h.pausa.More()
	case "/skip":
		err = h.pausa.Skip(body.Pane)
	case "/accept":
		err = h.pausa.Accept(body.Pane)
	case "/cancel":
		err = h.pausa.Cancel()
	case "/close":
		err = h.pausa.Close()
	case "/restart":
		if !body.Confirm {
			err = errors.New("falta a confirmação do usuário")
			break
		}
		if st := h.pausa.State(); st.Stage != pausaConfirm || st.blockers() > 0 {
			err = errPausaStage
			if st.Stage == pausaConfirm {
				err = errPausaBlock
			}
			break
		}
		// o reinício leva de segundos a um minuto (PC lento): a resposta não espera
		go func() { _ = h.pausa.Restart() }()
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		code := http.StatusConflict
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, h.pausaViewNow())
}
