package main

// restore_wire.go — liga a restauração ao hub, à bridge e às configurações:
// espera pelo evento `spawned`, emite o progresso para a interface e, no fim,
// remapeia o layout. A decisão fica em restore_coord.go e restore.go.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var spawnErrReqRe = regexp.MustCompile(`\(request ([A-Za-z0-9_-]+)\)`)

type spawnResult struct {
	PaneID int
	Err    string
}

// awaitSpawn registra uma espera pelo resultado do spawn com esse request_id.
func (h *hub) awaitSpawn(reqID string) chan spawnResult {
	ch := make(chan spawnResult, 1)
	h.mu.Lock()
	if h.spawnWait == nil {
		h.spawnWait = map[string]chan spawnResult{}
	}
	h.spawnWait[reqID] = ch
	h.mu.Unlock()
	return ch
}

func (h *hub) dropSpawnWait(reqID string) {
	h.mu.Lock()
	delete(h.spawnWait, reqID)
	h.mu.Unlock()
}

// spawnPatience: quanto se espera o host abrir um terminal. Com o PC muito ocupado uma
// abertura passou de 40 s (2026-12-01) e o host abre um de cada vez (patch 0217).
var spawnPatience = 10 * time.Minute

// giveUpSpawn desiste de um pedido já enviado. Se a resposta já chegou, devolve-a. Senão o
// pedido fica marcado: o terminal que ele ainda abrir é fechado ao aparecer
// (lateSpawn), porque quem pediu conta como falha e pode pedir outro igual.
func (h *hub) giveUpSpawn(reqID string, ch chan spawnResult) (spawnResult, bool) {
	h.mu.Lock()
	_, waiting := h.spawnWait[reqID]
	if waiting {
		delete(h.spawnWait, reqID)
		if h.spawnGivenUp == nil {
			h.spawnGivenUp = map[string]bool{}
		}
		h.spawnGivenUp[reqID] = true
	}
	h.mu.Unlock()
	if waiting {
		return spawnResult{}, false
	}
	return <-ch, true // notifySpawn já o tirou da espera: a entrega está feita ou a caminho
}

// lateSpawn: a resposta é de um pedido de que se desistiu? (uma vez só)
func (h *hub) lateSpawn(reqID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	late := h.spawnGivenUp[reqID]
	delete(h.spawnGivenUp, reqID)
	return late
}

// notifySpawn entrega o resultado a quem espera; false se ninguém espera.
func (h *hub) notifySpawn(reqID string, r spawnResult) bool {
	h.mu.Lock()
	ch := h.spawnWait[reqID]
	delete(h.spawnWait, reqID)
	h.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- r:
	default:
	}
	return true
}

// spawnErrRequestID: o request_id de "spawn <shell> (request r1): erro".
func spawnErrRequestID(msg string) string {
	if m := spawnErrReqRe.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return ""
}

// setRestore guarda e transmite o estado da restauração para a interface.
func (h *hub) setRestore(ev map[string]any) {
	ev["ev"] = "restore"
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	h.mu.Lock()
	h.restoreMsg = b
	cs := h.clientsLocked()
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
}

// restoreSeq: um só para todos os hubRestoreEnv. Cada um começava em 1, e a resposta
// atrasada de um pedido podia ser entregue a outro com o mesmo número.
var restoreSeq atomic.Int64

// hubRestoreEnv: o restoreEnv de verdade (spawn pela bridge).
type hubRestoreEnv struct {
	h *hub

	lastMu sync.Mutex
	last   restoreProgress // o último progresso, para o relógio do init repetir total e feitos
}

func (e *hubRestoreEnv) lastProgress() restoreProgress {
	e.lastMu.Lock()
	defer e.lastMu.Unlock()
	return e.last
}

func (e *hubRestoreEnv) Progress(p restoreProgress) {
	e.lastMu.Lock()
	e.last = p
	e.lastMu.Unlock()
	e.h.setRestore(map[string]any{
		"stage": p.Stage, "total": p.Total, "done": p.Done, "distro": p.Distro, "message": p.Message, "missing": p.Missing,
		"pane": p.Pane, "timeout_sec": p.TimeoutSec,
	})
}

// InitConfig: o init que o usuário configurou para a distro (Configurações > Terminais > WSL).
func (e *hubRestoreEnv) InitConfig(distro string) (WSLInitCfg, bool) {
	return settings.wslInitFor(distro)
}

func (e *hubRestoreEnv) Spawn(ctx context.Context, s paneSpec, cwd string) (int, error) {
	if e.h.bridge == nil {
		return 0, errBridgeDown
	}
	reqID := fmt.Sprintf("rs%d", restoreSeq.Add(1))
	var msg map[string]any
	var shell string
	if s.Tool != nil {
		m, sh, err := toolSpawnMessage(s.Tool.Kind, s.Tool.ID, reqID, nil)
		if err != nil {
			return 0, err
		}
		msg, shell = m, sh
	} else {
		if !shellIDRe.MatchString(s.ShellID) {
			return 0, fmt.Errorf("shell_id inválido: %q", s.ShellID)
		}
		msg = map[string]any{"op": "spawn", "shell_id": s.ShellID, "request_id": reqID}
		shell = s.ShellID
		if cwd != "" {
			msg["cwd"] = cwd
		}
		if s.Kind == "wsl" && distroRe.MatchString(s.Distro) {
			msg["distro"] = s.Distro
		}
	}
	ch := e.h.awaitSpawn(reqID)
	defer e.h.dropSpawnWait(reqID)
	e.h.noteSpawn(reqID, shell)
	if err := e.h.bridge.write(msg); err != nil {
		return 0, err
	}
	answer := func(r spawnResult) (int, error) {
		if r.Err != "" {
			return 0, fmt.Errorf("%s", r.Err)
		}
		return r.PaneID, nil
	}
	giveUp := func(err error) (int, error) {
		if r, ok := e.h.giveUpSpawn(reqID, ch); ok {
			return answer(r)
		}
		return 0, err
	}
	t := time.NewTimer(spawnPatience)
	defer t.Stop()
	select {
	case r := <-ch:
		return answer(r)
	case <-t.C:
		return giveUp(fmt.Errorf("o host não respondeu ao pedido de abrir o terminal em %d s", int(spawnPatience.Seconds())))
	case <-ctx.Done():
		return giveUp(ctx.Err())
	}
}

var distroRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// restoreMarkerPath: a receita da restauração em andamento (some ao terminar).
func restoreMarkerPath() string { return filepath.Join(dataDir(), "restore-pending-recipe.json") }

// newHubRestore monta o coordenador de verdade para este hub.
func newHubRestore(h *hub) *restoreCoordinator {
	var c *restoreCoordinator
	d := coordDeps{
		hostID:    settings.hostID,
		now:       time.Now,
		loadSpecs: func() (specsFile, bool) { return loadSpecs(specsPath()) },
		saveSpecs: func(f specsFile) error { return saveSpecs(specsPath(), f) },
		buildSpecs: func(list []byte) []paneSpec {
			host := settings.hostID()
			recs := agentRecordsFor(agentSessionsDir(), host)
			fb := func() *specFallback {
				return &specFallback{winShell: defaultWindowsShell(), prev: previousSpecs(host), agents: agentsByPane(recs)}
			}
			// de novo: o programa raiz pode ter sido visto depois desta lista chegar
			snap := settings.snapshot()
			specs := buildSpecsWith(enrichNow(list), settings.spawnedMap(), snap.Layout, fb)
			specs = attachPaneNames(specs, settings.paneNamesCopy(), snap.Layout)
			return h.attachGroupWaiting(attachAgentSessions(specs, recs))
		},
		freeze: settings.setFrozen,
		active: func() bool {
			if h.sup == nil {
				return false
			}
			st, _ := h.sup.State()
			return st != "" && st != hostGUIManaged
		},
		start: func(file specsFile) { h.runRestoreJob(file, c) },
		// a receita que está sendo restaurada fica guardada até a restauração
		// terminar, e uma cópia da receita fica ao lado para recuperar à mão
		loadMarker: func() (specsFile, bool) { return loadSpecs(restoreMarkerPath()) },
		saveMarker: func(f specsFile) error {
			if cur, ok := loadSpecs(specsPath()); ok && len(cur.Specs) > 0 {
				_ = saveSpecs(filepath.Join(dataDir(), "pane-specs.before-restore.json"), cur)
			}
			return saveSpecs(restoreMarkerPath(), f)
		},
		clearMarker: func() {
			_ = os.Remove(restoreMarkerPath())
			_ = os.Remove(restoreMarkerPath() + ".bak") // a cópia não pode ressuscitar um marcador velho
		},
		archiveSpecs: func(f specsFile) error { return saveSpecs(archivedSpecsPath(dataDir(), f.HostID), f) },
		askSaved: func(n int, host string) {
			h.setRestore(map[string]any{"stage": "ask_saved", "total": n, "done": 0, "message": host})
		},
		wslCrashed: func(lost []paneSpec) (string, bool) {
			g, ok := h.wslGate.(*wslGate)
			if !ok {
				return "", false
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			distro := ""
			for _, s := range lost {
				if s.Distro != "" {
					distro = s.Distro
					break
				}
			}
			if distro == "" {
				if dg, ok := h.wslGate.(interface{ DefaultDistro(context.Context) string }); ok {
					distro = dg.DefaultDistro(ctx)
				}
			}
			if distro == "" || !safeDistroName(distro) {
				return "", false
			}
			return distro, g.Crashed(ctx, distro)
		},
		askReopen: func(distro string, n int) {
			h.askReopenBanner(distro, n)
			h.wslDownAlert(distro, n) // aviso do Windows e do celular (wsl_alert.go)
		},
		saveQueda: func(distro string, f specsFile) string { return saveQuedaFile(dataDir(), distro, f, time.Now()) },
		wslAuto: func() bool { return settings.agentResume().WSLAuto },
	}
	c = newRestoreCoordinator(d)
	h.pendingRetry.kick = h.startPendingRetry // "Continuar tentando" recomeça a retentativa automática
	return c
}

// runRestoreJob recria os terminais, espera os ids novos aparecerem na lista
// e remapeia o layout. Sempre descongela o reconcile ao terminar.
func (h *hub) runRestoreJob(file specsFile, c *restoreCoordinator) {
	defer c.finished()
	defer settings.setFrozen(false)
	stormQuiet.begin() // cópias dos terminais recriados não são enxurrada (proc_storm.go)
	defer func() { stormQuiet.end(time.Now()) }()
	// uma hora: a pergunta do init espera o usuário (que pode estar longe do PC) e o init tem até 30 min
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	// conversa de um grupo que já está aberta noutro terminal: não recria o antigo
	file.Specs = h.dropGroupSpecs(h.groupCurrentSpecs(file.Specs))
	log.Printf("restore: recriando %d terminais depois da queda do host", len(file.Specs))
	lifeLog(fmt.Sprintf("host novo e vazio; recriando %d terminais da receita", len(file.Specs)))
	// copia ANTES de recriar: recordSpawn apaga a aparencia do terminal antigo cujo id coincide com o novo
	base := settings.captureRemapBase()
	res := runRestore(ctx, file.Specs, &hubRestoreEnv{h: h}, h.wslGate, 3)
	// o que o terminal pendente perde com o id antigo (nome de aba, aparência) fica guardado até ele abrir
	pendingIdentity(res.Pending, base, file)
	if file.KeepLayout {
		c.holds.merge(res.Pending) // o host já em uso pode ter os pendentes dele
	} else {
		c.holds.set(res.Pending)
	}
	// um terminal WSL que abrir quebrado informa "/": a receita guarda a pasta de antes
	c.setCarry(carryCwds(file.Specs, res.Map))
	// a distro não subiu: os terminais dela ficam no marcador (finished não o apaga)
	c.holdMarker(file.HostID, wslDownSpecs(res.Pending))

	// o reconcile só pode voltar quando a lista já mostra os terminais novos
	ids := make([]int, 0, len(res.Map))
	for _, nid := range res.Map {
		ids = append(ids, nid)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && !settings.liveHas(ids) {
		time.Sleep(200 * time.Millisecond)
	}
	if !file.KeepLayout { // terminais guardados num host já em uso: o layout dos abertos fica como está
		settings.remapPanesFrom(base, res.Map, settings.hostID())
	}
	// o nome, a aparência e o lugar na aba do terminal antigo passam para o novo (restore_identity.go);
	// na restauração do host inteiro o remapeamento acima já fez isso, e só o nome da receita completa
	if file.KeepLayout {
		if got := settings.carryIdentity(file.HostID, settings.hostID(), res.Map, specNameMap(file.Specs), false); got != (identityCarry{}) {
			lifeLog(fmt.Sprintf("restauração: %d nomes, %d aparências e %d lugares em abas passados aos terminais recriados", got.Names, got.Looks, got.Leaves))
		}
	} else {
		fill := map[int]int{}
		for old, nid := range res.Map {
			if specNameMap(file.Specs)[old] != "" {
				fill[old] = nid
			}
		}
		settings.fillSpecNames(fill, specNameMap(file.Specs))
	}
	settings.parkPending(res.Pending) // a folha do pendente vai para um grupo fechado, onde o reconcile não a apaga
	// o terminal novo do init ganha o nome de aba do comando (depois do remapeamento, que refaz os nomes)
	for _, p := range res.InitPanes {
		_, _ = settings.setPaneNames([]int{p.Pane}, p.Name)
	}

	noteRestoreResult(file, res)
	lifeLog(fmt.Sprintf("restauração terminou: %d recriados, %d falharam, %d aguardando a pasta", len(res.Map), len(res.Failed), len(res.Pending)))
	h.setRestore(map[string]any{
		"stage": "finished", "total": len(file.Specs), "done": len(res.Map),
		"failed": res.Failed, "pending": res.Pending, "warnings": res.Warnings, "no_init": res.NoInit,
	})
	if len(res.Pending) > 0 {
		h.startPendingRetry()
	}
	h.afterRestoreResume(file, res.Map)
	// o WSL caiu e a pergunta ainda não foi respondida: a faixa volta a perguntar
	// (uma restauração no meio do caminho trocou o evento da faixa)
	if distro, n := c.pendingWSL(); n > 0 {
		h.askReopenBanner(distro, n)
	}
}

// pendingIdentity dá a cada pendente o host antigo, o nome de aba e a aparência que ele
// tinha. Numa receita guardada (KeepLayout) o host já está em uso e a base descreve os
// terminais DELE: o mesmo número é outro terminal, e nada é herdado.
func pendingIdentity(pending []restorePending, base *remapBase, file specsFile) {
	for i := range pending {
		p := &pending[i]
		p.OldHost = file.HostID
		// numa receita guardada só herda o que é comprovadamente do host dela (o WSL que
		// caiu no mesmo host: os números não se repetem num host)
		if n := base.names[strconv.Itoa(p.PaneID)]; n != nil && file.KeepLayout && file.HostID != "" && n.HostID == file.HostID {
			c := *n
			p.Name = &c
		}
		if !file.KeepLayout {
			if n := base.names[strconv.Itoa(p.PaneID)]; n != nil {
				c := *n
				p.Name = &c
			}
			if a := base.panes[strconv.Itoa(p.PaneID)]; a != nil {
				c := *a
				p.Look = &c
			}
		}
		p.useOrigin() // segundo reinício: volta a ser o terminal original (id, host, nome, aparência)
	}
}

// pendingDeps: o que as ações sobre terminais pendentes usam, ligado ao hub e ao Studio de verdade.
func (h *hub) pendingDeps() pendingDeps {
	env := &hubRestoreEnv{h: h}
	return pendingDeps{
		dirExists: func(ctx context.Context, distro, path string) bool {
			return h.wslGate != nil && h.wslGate.DirExists(ctx, distro, path)
		},
		open: env.Spawn,
		revive: func(p restorePending, newPane int) {
			h.revivePending(p, newPane)
			spec := p.Spec
			spec.PaneID = p.PaneID
			h.noteGroupTerminals([]paneSpec{spec}, map[int]int{p.PaneID: newPane})
		},
		discard: func(p restorePending) {
			settings.removeGoneLeaf(p.PaneID, p.OldHost)
			lifeLog(fmt.Sprintf("terminal pendente #%d descartado", p.PaneID))
		},
		defaultDir: func(distro string) string {
			c, _ := settings.wslInitFor(distro)
			return c.DefaultDir
		},
		publish: h.publishPending,
	}
}

// revivePending passa a folha, o nome e a aparência do pendente para o terminal novo.
func (h *hub) revivePending(p restorePending, newPane int) {
	host := settings.hostID()
	settings.reviveLeaf(p.PaneID, newPane, p.OldHost, host)
	settings.adoptIdentity(newPane, p.Name, p.Look, host)
	lifeLog(fmt.Sprintf("terminal pendente #%d aberto como #%d", p.PaneID, newPane))
}

// publishPending reenvia o último evento `restore` com a lista de pendentes nova.
func (h *hub) publishPending(list []restorePending) {
	h.mu.Lock()
	raw := h.restoreMsg
	h.mu.Unlock()
	ev := map[string]any{"stage": "finished"}
	if raw != nil {
		_ = json.Unmarshal(raw, &ev)
	}
	if list == nil {
		list = []restorePending{}
	}
	ev["pending"] = list
	h.setRestore(ev)
	if h.restore != nil {
		h.restore.syncHeldMarker(list)
	}
}

// startPendingRetry reconfere os pendentes a cada 15 s por 5 min (renovado a cada chamada).
func (h *hub) startPendingRetry() {
	st := &h.pendingRetry
	st.until.Store(time.Now().Add(pendingRetryWindow).UnixNano())
	if !st.running.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer st.running.Store(false)
		for {
			time.Sleep(pendingRetryEvery)
			if h.restore == nil || time.Now().UnixNano() > st.until.Load() {
				return
			}
			active := false
			for _, p := range h.restore.holds.list() {
				if !p.Keep {
					active = true
				}
			}
			if !active {
				return
			}
			// cada abertura pode demorar (spawnPatience): um prazo curto desistiria no meio
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			h.restore.holds.retryAll(ctx, h.pendingDeps())
			cancel()
		}
	}()
}

// askReopenBanner: a faixa pergunta se reabre os terminais WSL que fecharam.
func (h *hub) askReopenBanner(distro string, n int) {
	ev := map[string]any{"stage": "ask_reopen", "distro": distro, "total": n, "done": 0}
	// a última leitura de antes da queda: estava quase sem memória?
	if v, ok := wslMemNow.Load(distro); ok {
		if m := v.(linuxMemInfo); m.Total > 0 && m.Avail*100 < m.Total*15 {
			ev["low_mem"] = true
			ev["message"] = fmt.Sprintf("Antes de cair, o WSL tinha só %s livres de %s.", gbText(m.Avail), gbText(m.Total))
		}
	}
	h.setRestore(ev)
}
