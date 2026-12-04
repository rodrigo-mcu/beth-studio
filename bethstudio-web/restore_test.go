package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRestoreEnv struct {
	mu       sync.Mutex
	order    []int          // pane ids antigos, na ordem em que chegaram ao Spawn
	cwds     map[int]string // cwd com que cada um foi aberto
	failFor  map[int]error  // falha por id antigo
	next     int            // próximo id novo
	progress []restoreProgress
	cur, max int32

	// fluxo do init do WSL
	cfg                  map[string]WSLInitCfg // configuração por distro (chave exata, como nos specs)
	initBlock            bool                  // o init nunca termina (só o ctx o encerra)
	inits                []string
	initHome             map[string]int // distro -> pane antigo passado como terminal do init (-1 = nenhum)
	onInit               func(distro string)
	initOut              initOutcome
	events               []string // "spawn:<id>", "init:<distro>", "wsl_down:<distro>", na ordem
	sawWindowsBeforeInit bool

	// a distro não subiu (AskWSLDown)
	wslDownAnswers []bool              // respostas em ordem (acabou: "Desistir")
	wslDownBlock   bool                // a pergunta nunca é respondida (só o ctx a encerra)
	onWSLDown      func(distro string) // chamado antes de responder
	wslDownWaited  []time.Duration
}

func (e *fakeRestoreEnv) AskWSLDown(ctx context.Context, d string, waited time.Duration) (bool, error) {
	e.mu.Lock()
	e.events = append(e.events, "wsl_down:"+d)
	e.wslDownWaited = append(e.wslDownWaited, waited)
	block, fn := e.wslDownBlock, e.onWSLDown
	retry := false
	if len(e.wslDownAnswers) > 0 {
		retry = e.wslDownAnswers[0]
		e.wslDownAnswers = e.wslDownAnswers[1:]
	}
	e.mu.Unlock()
	if block {
		<-ctx.Done()
		return false, ctx.Err()
	}
	if fn != nil {
		fn(d)
	}
	return retry, nil
}

func newFakeEnv() *fakeRestoreEnv {
	return &fakeRestoreEnv{cwds: map[int]string{}, failFor: map[int]error{}, next: 100,
		cfg: map[string]WSLInitCfg{}, initHome: map[string]int{}}
}

func (e *fakeRestoreEnv) Spawn(_ context.Context, s paneSpec, cwd string) (int, error) {
	c := atomic.AddInt32(&e.cur, 1)
	for {
		m := atomic.LoadInt32(&e.max)
		if c <= m || atomic.CompareAndSwapInt32(&e.max, m, c) {
			break
		}
	}
	time.Sleep(3 * time.Millisecond)
	atomic.AddInt32(&e.cur, -1)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.order = append(e.order, s.PaneID)
	e.events = append(e.events, fmt.Sprintf("spawn:%d", s.PaneID))
	e.cwds[s.PaneID] = cwd
	if err := e.failFor[s.PaneID]; err != nil {
		return 0, err
	}
	e.next++
	return e.next, nil
}

func (e *fakeRestoreEnv) InitConfig(d string) (WSLInitCfg, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.cfg[d]
	return c, ok
}

func (e *fakeRestoreEnv) hasEvent(ev string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.hasEventLocked(ev)
}

func (e *fakeRestoreEnv) hasEventLocked(ev string) bool {
	for _, x := range e.events {
		if x == ev {
			return true
		}
	}
	return false
}

func (e *fakeRestoreEnv) RunInit(ctx context.Context, d string, _ WSLInitCfg, home *paneSpec) initOutcome {
	e.mu.Lock()
	e.inits = append(e.inits, d)
	e.events = append(e.events, "init:"+d)
	e.initHome[d] = -1
	if home != nil {
		e.initHome[d] = home.PaneID
	}
	fn, out, block := e.onInit, e.initOut, e.initBlock
	e.mu.Unlock()
	// a restauração dos terminais que não são WSL não espera pelo init
	for i := 0; i < 100 && !e.hasEvent("spawn:1"); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	e.mu.Lock()
	e.sawWindowsBeforeInit = e.hasEventLocked("spawn:1")
	e.mu.Unlock()
	if block {
		<-ctx.Done()
		return initOutcome{Ran: true, Err: "cancelado", Pane: out.Pane}
	}
	if fn != nil {
		fn(d)
	}
	return out
}

func (e *fakeRestoreEnv) Progress(p restoreProgress) {
	e.mu.Lock()
	e.progress = append(e.progress, p)
	e.mu.Unlock()
}

type fakeGate struct {
	mu        sync.Mutex
	ensured   []string
	ensureErr map[string]error
	dirOK     map[string]bool // chave "distro|path"
	waited    []string
	checked   []string // DirExists: "distro|path"
}

func newFakeGate() *fakeGate {
	return &fakeGate{ensureErr: map[string]error{}, dirOK: map[string]bool{}}
}

func (g *fakeGate) Ensure(_ context.Context, d string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensured = append(g.ensured, d)
	return g.ensureErr[d]
}

func (g *fakeGate) DirExists(_ context.Context, d, p string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checked = append(g.checked, d+"|"+p)
	return g.dirOK[d+"|"+p]
}

func (g *fakeGate) BootID(_ context.Context, d string) string { return "boot-1" }

func (g *fakeGate) WaitDir(_ context.Context, d, p string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waited = append(g.waited, d+"|"+p)
	return g.dirOK[d+"|"+p]
}

func specsForTest() []paneSpec {
	return []paneSpec{
		{PaneID: 1, Kind: "powershell", ShellID: "powershell", Cwd: `C:\work`, Order: 0},
		{PaneID: 2, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "/home/dev", Order: 1},
		{PaneID: 3, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "/mnt/data/app", Order: 2},
		{PaneID: 4, Kind: "wsl", ShellID: "wsl.default", Distro: "Ubuntu", Cwd: "/srv", Order: 3},
		{PaneID: 5, Kind: "ssh", Tool: &toolSpec{Kind: "ssh", ID: "abc"}, Order: 4},
	}
}

func TestRunRestoreSpawnsInOrderAndMapsIDs(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Debian|/mnt/data/app"], gate.dirOK["Ubuntu|/srv"] = true, true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(res.Failed) != 0 || len(res.Map) != 5 {
		t.Fatalf("resultado = %+v", res)
	}
	for i, id := range []int{1, 2, 3, 4, 5} {
		if env.order[i] != id {
			t.Fatalf("ordem de spawn = %v, quero [1 2 3 4 5]", env.order)
		}
	}
	if res.Map[1] != 101 || res.Map[5] != 105 {
		t.Fatalf("mapa = %v", res.Map)
	}
}

func TestRunRestoreEnsuresEachDistroOnce(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Debian|/mnt/data/app"], gate.dirOK["Ubuntu|/srv"] = true, true, true
	runRestore(context.Background(), specsForTest(), env, gate, 2)
	if len(gate.ensured) != 2 {
		t.Fatalf("Ensure chamado para %v, quero uma vez por distro (Debian e Ubuntu)", gate.ensured)
	}
}

func TestRunRestoreOneFailureDoesNotStopTheOthers(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Debian|/mnt/data/app"], gate.dirOK["Ubuntu|/srv"] = true, true, true
	env.failFor[2] = errors.New("spawn: shell desconhecido")
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(res.Failed) != 1 || res.Failed[0].PaneID != 2 || res.Failed[0].Reason == "" {
		t.Fatalf("falhas = %+v, quero só o 2 com motivo", res.Failed)
	}
	if len(res.Map) != 4 {
		t.Fatalf("mapa = %v, quero 4 terminais recriados", res.Map)
	}
	if _, ok := res.Map[2]; ok {
		t.Fatal("o terminal que falhou não pode estar no mapa")
	}
}

// A distro que não sobe não derruba os terminais dela: o usuário desiste e eles
// ficam guardados (pendentes), nunca como falhos; os outros abrem normalmente.
func TestRunRestoreDistroThatNeverStartsKeepsItsTerminalsPending(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.ensureErr["Debian"] = errors.New("a distro Debian não respondeu em 60 s")
	gate.dirOK["Ubuntu|/srv"] = true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(res.Failed) != 0 {
		t.Fatalf("nenhum terminal pode falhar porque a distro não subiu: %+v", res.Failed)
	}
	pend := map[int]restorePending{}
	for _, p := range res.Pending {
		pend[p.PaneID] = p
	}
	if len(pend) != 2 || !pend[2].WSLDown || !pend[3].WSLDown || !pend[2].Keep {
		t.Fatalf("os da Debian (2 e 3) deveriam ficar guardados: %+v", res.Pending)
	}
	if !env.hasEvent("wsl_down:Debian") {
		t.Fatal("a faixa deveria perguntar se tenta de novo")
	}
	for _, id := range []int{1, 4, 5} {
		if _, ok := res.Map[id]; !ok {
			t.Fatalf("o terminal %d deveria ter sido recriado: %v", id, res.Map)
		}
	}
}

func TestRunRestoreNonWSLNeverTouchesTheGate(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	specs := []paneSpec{
		{PaneID: 1, Kind: "powershell", ShellID: "powershell", Cwd: `C:\x`},
		{PaneID: 2, Kind: "wsl", ShellID: "wsl.default", Distro: "", Cwd: "/home/x"}, // distro desconhecida: sem gate
	}
	runRestore(context.Background(), specs, env, gate, 1)
	if len(gate.ensured) != 0 || len(gate.waited) != 0 {
		t.Fatalf("gate usado sem necessidade: ensure=%v wait=%v", gate.ensured, gate.waited)
	}
	if env.cwds[2] != "/home/x" {
		t.Fatalf("sem gate a pasta é mantida: %q", env.cwds[2])
	}
}

func TestRunRestoreProgressIsMonotonicAndEndsComplete(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Debian|/mnt/data/app"], gate.dirOK["Ubuntu|/srv"] = true, true, true
	env.failFor[3] = errors.New("falhou")
	runRestore(context.Background(), specsForTest(), env, gate, 3)
	if len(env.progress) == 0 {
		t.Fatal("sem progresso")
	}
	last := -1
	for _, p := range env.progress {
		if p.Total != 5 {
			t.Fatalf("Total = %d, quero 5: %+v", p.Total, p)
		}
		if p.Done < last {
			t.Fatalf("progresso andou para trás: %v", env.progress)
		}
		last = p.Done
	}
	if last != 5 {
		t.Fatalf("o progresso deveria terminar em 5 de 5, terminou em %d", last)
	}
}

func TestRunRestoreProgressMentionsWaitingForWSL(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"] = true
	runRestore(context.Background(), []paneSpec{specsForTest()[1]}, env, gate, 1)
	found := false
	for _, p := range env.progress {
		if p.Stage == "wsl" && p.Distro == "Debian" {
			found = true
		}
	}
	if !found {
		t.Fatalf("faltou o progresso 'aguardando o WSL (Debian)': %v", env.progress)
	}
}

func TestRunRestoreRespectsTheParallelLimit(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	var specs []paneSpec
	for i := 1; i <= 12; i++ {
		specs = append(specs, paneSpec{PaneID: i, Kind: "cmd", ShellID: "cmd", Order: i})
	}
	runRestore(context.Background(), specs, env, gate, 3)
	if env.max > 3 || env.max < 1 {
		t.Fatalf("máximo de spawns simultâneos = %d, quero entre 1 e 3", env.max)
	}
	if len(env.order) != 12 {
		t.Fatalf("spawns = %d, quero 12", len(env.order))
	}
}

func TestRunRestoreCancelledBeforeStartDoesNothing(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := runRestore(ctx, specsForTest(), env, gate, 2)
	if len(env.order) != 0 || len(res.Map) != 0 {
		t.Fatalf("cancelado: não deveria abrir nada (abriu %v)", env.order)
	}
}

func TestRestoreFailureReasonKeepsTitle(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.failFor[1] = fmt.Errorf("spawn: %w", errors.New("timeout"))
	specs := []paneSpec{{PaneID: 1, Kind: "cmd", ShellID: "cmd", Title: "build"}}
	res := runRestore(context.Background(), specs, env, gate, 1)
	if len(res.Failed) != 1 || res.Failed[0].Title != "build" {
		t.Fatalf("falha deve levar o título para a interface: %+v", res.Failed)
	}
}

// --- fluxo do init do WSL (sem pergunta, terminal de inicialização, pendentes) ---

func initCfg() WSLInitCfg { return WSLInitCfg{Enabled: true, Command: "init-wsl2", TimeoutSec: 300} }

func evIndex(env *fakeRestoreEnv, ev string) int {
	env.mu.Lock()
	defer env.mu.Unlock()
	for i, x := range env.events {
		if x == ev {
			return i
		}
	}
	return -1
}

func TestRestoreAllDirsOKNoInit(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Debian|/mnt/data/app"], gate.dirOK["Ubuntu|/srv"] = true, true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 0 {
		t.Fatalf("com todas as pastas presentes não roda init: inits=%v", env.inits)
	}
	if len(res.Map) != 5 || len(res.Pending) != 0 {
		t.Fatalf("resultado = %+v", res)
	}
}

// 2026-12-04: a pergunta do init ficou 20 min sem resposta (a faixa nem
// apareceu) e os 34 terminais WSL não abriram. Com o init ligado, a restauração
// roda o init sozinha e só depois abre os terminais WSL.
func TestRestoreMissingDirRunsInitWithoutAsking(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true // /mnt/data/app ainda não existe
	env.onInit = func(string) { gate.mu.Lock(); gate.dirOK["Debian|/mnt/data/app"] = true; gate.mu.Unlock() }
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 1 || env.inits[0] != "Debian" {
		t.Fatalf("inits=%v, quero 1 init para a Debian", env.inits)
	}
	for _, p := range env.progress {
		if p.Stage == "ask_init" {
			t.Fatalf("com o init ligado não pode haver pergunta: %+v", p)
		}
	}
	sawInit := false
	for _, p := range env.progress {
		if p.Stage == "init" && p.Distro == "Debian" && len(p.Missing) == 1 && p.Missing[0] == "/mnt/data/app" {
			sawInit = true
		}
	}
	if !sawInit {
		t.Fatalf("falta o estágio init com a pasta ausente: %+v", env.progress)
	}
	in := evIndex(env, "init:Debian")
	if in < 0 || evIndex(env, "spawn:2") < in || evIndex(env, "spawn:3") < in {
		t.Fatalf("os terminais WSL da Debian só abrem depois do init: %v", env.events)
	}
	if len(res.Pending) != 0 || len(res.Map) != 5 || env.cwds[3] != "/mnt/data/app" {
		t.Fatalf("resultado = %+v cwd3=%q", res, env.cwds[3])
	}
	if !env.sawWindowsBeforeInit {
		t.Fatal("o terminal que não é WSL deveria abrir sem esperar o init")
	}
}

// O terminal do init é um terminal WSL da receita na home: ele não abre de
// novo depois, fica no mapa (mantém o lugar no layout) e não se multiplica.
func TestRestoreInitReusesHomeTerminalOfRecipe(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	env.initOut = initOutcome{Ran: true, Pane: 900}
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	env.onInit = func(string) { gate.mu.Lock(); gate.dirOK["Debian|/mnt/data/app"] = true; gate.mu.Unlock() }
	specs := append(specsForTest(),
		paneSpec{PaneID: 6, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "~", Resume: &resumeSpec{}, Order: 5},
		paneSpec{PaneID: 7, Kind: "wsl", ShellID: "wsl.default", Distro: "Debian", Cwd: "~", Order: 6})
	res := runRestore(context.Background(), specs, env, gate, 1)
	if env.initHome["Debian"] != 7 {
		t.Fatalf("o terminal do init deveria ser o 7 (home, sem agente): %v", env.initHome)
	}
	if env.hasEvent("spawn:7") {
		t.Fatalf("o terminal do init não pode abrir de novo: %v", env.events)
	}
	if res.Map[7] != 900 || len(res.Map) != 7 || len(res.InitPanes) != 0 {
		t.Fatalf("map=%v initPanes=%v", res.Map, res.InitPanes)
	}
}

// Sem terminal na home na receita: abre um novo, que fica aberto e ganha o nome do comando.
func TestRestoreInitNewTerminalIsKeptAndNamed(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = WSLInitCfg{Enabled: true, Command: "init-wsl2 --normal", TimeoutSec: 300}
	env.initOut = initOutcome{Ran: true, Pane: 900}
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if env.initHome["Debian"] != -1 {
		t.Fatalf("sem terminal na home, o init abre um novo: %v", env.initHome)
	}
	if len(res.InitPanes) != 1 || res.InitPanes[0].Pane != 900 || res.InitPanes[0].Name != "init-wsl2" {
		t.Fatalf("InitPanes = %+v", res.InitPanes)
	}
}

func TestInitPaneName(t *testing.T) {
	for in, want := range map[string]string{"init-wsl2 --normal": "init-wsl2", "/usr/local/bin/init-wsl2": "init-wsl2", "  ": "init"} {
		if got := initPaneName(in); got != want {
			t.Fatalf("initPaneName(%q) = %q, quero %q", in, got, want)
		}
	}
}

func TestRestoreInitDoesNotFixDirStaysPending(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	env.initOut = initOutcome{Ran: true, ExitCode: 2, Err: "o comando saiu com código 2"}
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(res.Pending) != 1 || res.Pending[0].PaneID != 3 {
		t.Fatalf("pendentes = %+v", res.Pending)
	}
	if res.Pending[0].Spec.PaneID != 3 || len(res.Failed) != 0 || len(res.Map) != 4 {
		t.Fatalf("resultado = %+v", res)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("o init com erro deveria virar aviso")
	}
}

func TestRestoreNoInitConfiguredGoesPending(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 0 {
		t.Fatalf("sem init configurado não roda init: %v", env.inits)
	}
	if len(res.Pending) != 1 || res.Pending[0].PaneID != 3 || env.hasEvent("spawn:3") {
		t.Fatalf("pendentes = %+v events=%v", res.Pending, env.events)
	}
}

func TestRestoreDisabledInitDoesNotRun(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = WSLInitCfg{Enabled: false, Command: "init-wsl2"}
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 0 || len(res.Pending) != 1 {
		t.Fatalf("inits=%v pendentes=%+v", env.inits, res.Pending)
	}
}

func TestRestoreTwoDistrosInitIndependently(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"], env.cfg["Ubuntu"] = initCfg(), initCfg()
	gate.dirOK["Debian|/home/dev"] = true // /mnt/data/app (Debian) e /srv (Ubuntu) ausentes
	env.onInit = func(d string) {
		if d == "Debian" {
			gate.mu.Lock()
			gate.dirOK["Debian|/mnt/data/app"] = true
			gate.mu.Unlock()
		}
	}
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 2 {
		t.Fatalf("inits=%v", env.inits)
	}
	if len(res.Pending) != 1 || res.Pending[0].PaneID != 4 || res.Pending[0].Distro != "Ubuntu" {
		t.Fatalf("só o da Ubuntu (o init não montou a pasta) fica pendente: %+v", res.Pending)
	}
	if _, ok := res.Map[3]; !ok {
		t.Fatalf("o terminal 3 (Debian) deveria ter aberto: %v", res.Map)
	}
}

func TestRestoreInitNeverEndsStopsOnCancel(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	env.initBlock = true
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan restoreResult, 1)
	go func() { done <- runRestore(ctx, specsForTest(), env, gate, 1) }()
	select {
	case <-done:
		if !env.hasEvent("spawn:1") {
			t.Fatal("o terminal que não é WSL já deveria ter aberto")
		}
		if env.hasEvent("spawn:3") || env.hasEvent("spawn:2") {
			t.Fatal("os terminais WSL não podem abrir antes do init terminar")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runRestore não terminou depois do cancelamento")
	}
}

func TestRestoreInitRunsOncePerDistro(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	gate.dirOK["Ubuntu|/srv"] = true // as pastas 2 e 3 da Debian faltam
	runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(env.inits) != 1 {
		t.Fatalf("um init por distro: %v", env.inits)
	}
}

func TestRestoreCancelKeepsUnspawnedTerminalsAsPending(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	env.initBlock = true
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true // /mnt/data/app ausente
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res := runRestore(ctx, specsForTest(), env, gate, 1)
	ids := map[int]bool{}
	for _, p := range res.Pending {
		ids[p.PaneID] = true
	}
	if !ids[2] || !ids[3] {
		t.Fatalf("os terminais da Debian (esperando o init) não podem se perder: pendentes = %+v", res.Pending)
	}
	for id := range res.Map {
		if ids[id] {
			t.Fatalf("o terminal %d abriu e também ficou pendente", id)
		}
	}
}

// O init passou do tempo e o usuário mandou abrir assim mesmo: os terminais
// abrem e o resumo diz que abriram sem esperar o init (não vira aviso solto).
func TestRestoreInitTimedOutOpenedAnywayGoesToSummary(t *testing.T) {
	env, gate := newFakeEnv(), newFakeGate()
	env.cfg["Debian"] = initCfg()
	env.initOut = initOutcome{Ran: true, TimedOut: true, Limit: 300 * time.Second}
	gate.dirOK["Debian|/home/dev"], gate.dirOK["Ubuntu|/srv"] = true, true
	env.onInit = func(string) { gate.mu.Lock(); gate.dirOK["Debian|/mnt/data/app"] = true; gate.mu.Unlock() }
	res := runRestore(context.Background(), specsForTest(), env, gate, 1)
	if len(res.Map) != 5 || len(res.Pending) != 0 {
		t.Fatalf("resultado = %+v", res)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("o tempo esgotado não deveria virar aviso solto: %v", res.Warnings)
	}
	if len(res.NoInit) != 1 || res.NoInit[0].Distro != "Debian" || res.NoInit[0].TimeoutSec != 300 {
		t.Fatalf("NoInit = %+v", res.NoInit)
	}
}
