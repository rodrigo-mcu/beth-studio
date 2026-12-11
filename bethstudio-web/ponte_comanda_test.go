package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCmdEnv: terminais de mentira (nenhum terminal real é aberto).
type fakeCmdEnv struct {
	mu      sync.Mutex
	set     PonteSettings
	next    int
	alive   map[int]bool
	agents  map[int]string
	typed   map[int][]string
	pasted  map[int][]string
	phases  map[int]string
	killed  []int
	logs    []string
	now     time.Time
	spawnCw []string
}

func newFakeCmd(t *testing.T) (*ponteCmdCoord, *fakeCmdEnv) {
	t.Helper()
	f := &fakeCmdEnv{set: PonteSettings{Enabled: true, Comandar: true}, next: 10, alive: map[int]bool{}, agents: map[int]string{},
		typed: map[int][]string{}, pasted: map[int][]string{}, phases: map[int]string{}, now: time.Unix(1_800_000_000, 0)}
	old := ponteCmdPoll
	ponteCmdPoll = time.Millisecond
	t.Cleanup(func() { ponteCmdPoll = old })
	c := newPonteCmdCoord(ponteCmdDeps{
		now:      func() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.now },
		settings: func() PonteSettings { f.mu.Lock(); defer f.mu.Unlock(); return f.set },
		spawn: func(ctx context.Context, side, distro, cwd string) (int, string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.next++
			f.alive[f.next] = true
			f.spawnCw = append(f.spawnCw, side+"|"+distro+"|"+cwd)
			sh := "pwsh"
			if side == "wsl" {
				sh = "bash"
			}
			return f.next, sh, nil
		},
		typeLine: func(pane int, line string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.typed[pane] = append(f.typed[pane], line)
			return nil
		},
		waitAgent: func(ctx context.Context, pane int, tool string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.agents[pane] = tool
			return nil
		},
		paste: func(pane int, text string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.pasted[pane] = append(f.pasted[pane], text)
			return nil
		},
		screen: func(pane int) (string, error) {
			return fmt.Sprintf("linha 1\nlinha 2 do #%d\nlinha 3\n\n\n", pane), nil
		},
		phase: func(pane int) string { f.mu.Lock(); defer f.mu.Unlock(); return f.phases[pane] },
		alive: func(pane int) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.alive[pane] },
		agentAt: func(pane int) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.agents[pane]
		},
		kill: func(pane int) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.killed = append(f.killed, pane)
			delete(f.alive, pane)
			return nil
		},
		logf: func(format string, args ...any) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.logs = append(f.logs, fmt.Sprintf(format, args...))
		},
		async:         func(fn func()) { fn() },
		agentPatience: time.Second,
	})
	return c, f
}

var (
	callerA = ponteCaller{ID: "cc-a", Name: "agente-a", Pane: 1, Side: "windows"}
	callerB = ponteCaller{ID: "cc-b", Name: "agente-b", Pane: 2, Side: "windows"}
)

func TestPonteCmdOffByDefault(t *testing.T) {
	c, f := newFakeCmd(t)
	f.set.Comandar = false
	if _, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "codex", Cwd: `C:\repo`}); !errors.Is(err, errPonteCmdOff) {
		t.Fatalf("desligado abriu: %v", err)
	}
	if _, _, err := c.Screen(callerA, "11", 10); !errors.Is(err, errPonteCmdOff) {
		t.Fatalf("desligado leu: %v", err)
	}
	if (PonteSettings{}).Comandar || (PonteSettings{}).ComandarQualquer || (PonteSettings{}).ComandarEncadear {
		t.Fatal("o padrão tem que ser desligado")
	}
}

func TestPonteCmdOpenTypesCommandAndPastesPrompt(t *testing.T) {
	c, f := newFakeCmd(t)
	ch, note, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "codex", Cwd: `C:\repo\x`, Prompt: "revise o diff", Name: "rev"})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Pane != 11 || ch.Name != "rev" || ch.Tool != "codex" || ch.Side != "windows" || ch.Depth != 1 || ch.OwnerName != "agente-a" {
		t.Fatalf("filho: %+v", ch)
	}
	if !strings.Contains(note, "O agente está aberto e recebeu o prompt") {
		t.Fatalf("nota: %s", note)
	}
	line := f.typed[11][0]
	if !strings.Contains(line, "$env:BETHSTUDIO_PONTE_NOME='rev'") || !strings.HasSuffix(line, "; codex") || !strings.Contains(line, "Env:CLAUDE_CODE_CHILD_SESSION") {
		t.Fatalf("linha digitada: %s", line)
	}
	if got := f.pasted[11]; len(got) != 1 || got[0] != "revise o diff" {
		t.Fatalf("prompt colado: %v", got)
	}
	if c.Label(11) != "agente-a" || c.Label(99) != "" {
		t.Fatal("rótulo de quem abriu")
	}
	for _, l := range f.logs {
		if strings.Contains(l, "revise o diff") {
			t.Fatalf("o prompt foi para o log: %s", l)
		}
	}
	if !strings.Contains(strings.Join(f.logs, "\n"), "PONTE_CMD op=abrir dono=cc-a terminal=11 ferramenta=codex") {
		t.Fatalf("log: %v", f.logs)
	}
}

func TestPonteCmdWSLLaunchLine(t *testing.T) {
	l := ponteCmdLaunchLine("bash", "claude", "filho-1")
	for _, want := range []string{"env -u CLAUDECODE -u CLAUDE_CODE_CHILD_SESSION", "BETHSTUDIO_PONTE_NOME='filho-1'", "WSLENV=", " claude"} {
		if !strings.Contains(l, want) {
			t.Fatalf("falta %q em %s", want, l)
		}
	}
	if l := ponteCmdLaunchLine("cmd", "cursor", "x"); !strings.HasSuffix(l, "& cursor-agent") {
		t.Fatalf("cmd: %s", l)
	}
}

func TestPonteCmdValidation(t *testing.T) {
	c, _ := newFakeCmd(t)
	cases := []ponteOpenReq{
		{Tool: "rm", Cwd: `C:\x`},
		{Tool: "codex", Cwd: ""},
		{Tool: "codex", Cwd: `relativa`},
		{Tool: "codex", Cwd: `C:\x`, Name: "com espaço"},
		{Tool: "codex", Cwd: `C:\x'; rm -rf /`},
		{Tool: "codex", Cwd: `C:\x`, Side: "wsl"},
		{Tool: "codex", Cwd: `C:\x`, Prompt: strings.Repeat("a", ponteCmdMaxText+1)},
	}
	for _, r := range cases {
		if _, _, err := c.Open(context.Background(), callerA, r); err == nil {
			t.Fatalf("aceitou %+v", r)
		}
	}
	if s, cwd, err := ponteCmdSide("", "/home/r/repo"); err != nil || s != "wsl" || cwd != "/home/r/repo" {
		t.Fatalf("wsl: %s %s %v", s, cwd, err)
	}
}

func TestPonteCmdLimitPerCaller(t *testing.T) {
	c, _ := newFakeCmd(t)
	for i := 0; i < ponteCmdMaxPerOwner; i++ {
		if _, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`}); err == nil || !strings.Contains(err.Error(), "máximo") {
		t.Fatalf("passou do limite: %v", err)
	}
	// o limite é por chamador
	if _, _, err := c.Open(context.Background(), callerB, ponteOpenReq{Tool: "claude", Cwd: `C:\r`}); err != nil {
		t.Fatal(err)
	}
}

func TestPonteCmdDepth(t *testing.T) {
	c, f := newFakeCmd(t)
	ch, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`, Name: "filho"})
	if err != nil {
		t.Fatal(err)
	}
	// o filho (pelo terminal) não abre outro
	child := ponteCaller{ID: "cc-filho", Name: "x", Pane: ch.Pane}
	if _, _, err := c.Open(context.Background(), child, ponteOpenReq{Tool: "codex", Cwd: `C:\r`}); err == nil || !strings.Contains(err.Error(), "não abre outro") {
		t.Fatalf("filho abriu: %v", err)
	}
	// nem pelo nome na ponte ("filho 2"), sem saber o terminal
	byName := ponteCaller{ID: "cc-filho", Name: "filho 2", Pane: -1}
	if _, _, err := c.Open(context.Background(), byName, ponteOpenReq{Tool: "codex", Cwd: `C:\r`}); err == nil {
		t.Fatal("filho (pelo nome) abriu")
	}
	// com "Agente aberto pode abrir outro": um nível a mais, não dois
	f.set.ComandarEncadear = true
	g, _, err := c.Open(context.Background(), child, ponteOpenReq{Tool: "codex", Cwd: `C:\r`})
	if err != nil || g.Depth != 2 {
		t.Fatalf("neto: %+v %v", g, err)
	}
	grand := ponteCaller{ID: "cc-neto", Pane: g.Pane}
	if _, _, err := c.Open(context.Background(), grand, ponteOpenReq{Tool: "codex", Cwd: `C:\r`}); err == nil {
		t.Fatal("bisneto abriu")
	}
}

func TestPonteCmdOnlyOwnUnlessAllowed(t *testing.T) {
	c, f := newFakeCmd(t)
	ch, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`, Name: "meu"})
	if err != nil {
		t.Fatal(err)
	}
	ref := fmt.Sprint(ch.Pane)
	if _, txt, err := c.Screen(callerA, ref, 2); err != nil || txt != fmt.Sprintf("linha 2 do #%d\nlinha 3", ch.Pane) {
		t.Fatalf("dono leu: %q %v", txt, err)
	}
	if _, txt, err := c.Screen(callerA, "meu", 0); err != nil || !strings.Contains(txt, "linha 1") {
		t.Fatalf("pelo nome: %q %v", txt, err)
	}
	if _, _, err := c.Screen(callerB, ref, 5); !errors.Is(err, errPonteCmdNotMine) {
		t.Fatalf("outro leu: %v", err)
	}
	if _, err := c.Write(callerB, ref, "oi"); !errors.Is(err, errPonteCmdNotMine) {
		t.Fatalf("outro escreveu: %v", err)
	}
	if !strings.Contains(strings.Join(f.logs, "\n"), "dono=cc-b terminal="+ref+" resultado=recusado") {
		t.Fatalf("recusa fora do log: %v", f.logs)
	}
	// terminal do usuário (não aberto pela ponte), com agente
	f.alive[3], f.agents[3] = true, "claude"
	if _, _, err := c.Screen(callerA, "3", 5); !errors.Is(err, errPonteCmdNotMine) {
		t.Fatalf("leu terminal do usuário: %v", err)
	}
	f.set.ComandarQualquer = true
	if _, _, err := c.Screen(callerB, ref, 5); err != nil {
		t.Fatalf("qualquer: %v", err)
	}
	if _, err := c.Write(callerB, "3", "oi"); err != nil {
		t.Fatalf("qualquer escrever: %v", err)
	}
	// terminal sem agente continua fora
	f.alive[4] = true
	if _, _, err := c.Screen(callerB, "4", 5); err == nil {
		t.Fatal("leu terminal sem agente")
	}
	// fechar: nunca o terminal do usuário nem o de outro, mesmo com "qualquer"
	if _, err := c.Close(callerB, "3"); err == nil {
		t.Fatal("fechou terminal do usuário")
	}
	if _, err := c.Close(callerB, ref); err == nil {
		t.Fatal("fechou o agente de outro")
	}
	if p, err := c.Close(callerA, ref); err != nil || p != ch.Pane {
		t.Fatalf("dono fechar: %v", err)
	}
	if len(f.killed) != 1 || f.killed[0] != ch.Pane {
		t.Fatalf("encerrados: %v", f.killed)
	}
}

func TestPonteCmdWaitIgnoresReadyBeforePrompt(t *testing.T) {
	c, f := newFakeCmd(t)
	ch, _, err := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`, Prompt: "faça x"})
	if err != nil {
		t.Fatal(err)
	}
	ref := fmt.Sprint(ch.Pane)
	f.phases[ch.Pane] = "ready" // o pronto de antes do prompt
	if _, ph, done, err := c.Wait(context.Background(), callerA, ref, 20*time.Millisecond); err != nil || done {
		t.Fatalf("aceitou o pronto antigo: %s %v %v", ph, done, err)
	}
	f.mu.Lock()
	f.phases[ch.Pane] = "running"
	f.mu.Unlock()
	if _, _, done, _ := c.Wait(context.Background(), callerA, ref, 10*time.Millisecond); done {
		t.Fatal("rodando não é pronto")
	}
	f.mu.Lock()
	f.phases[ch.Pane] = "ready"
	f.mu.Unlock()
	if _, ph, done, _ := c.Wait(context.Background(), callerA, ref, 10*time.Millisecond); !done || ph != "ready" {
		t.Fatalf("pronto depois de rodar: %s %v", ph, done)
	}
	// esperando o usuário vale na hora
	c.markSent(ch.Pane)
	f.mu.Lock()
	f.phases[ch.Pane] = "waiting"
	f.mu.Unlock()
	if _, ph, done, _ := c.Wait(context.Background(), callerA, ref, 10*time.Millisecond); !done || ph != "waiting" {
		t.Fatalf("esperando: %s %v", ph, done)
	}
	// passado o prazo, pronto vale mesmo sem ver rodando
	c.markSent(ch.Pane)
	f.mu.Lock()
	f.phases[ch.Pane] = "ready"
	f.now = f.now.Add(ponteCmdFreshReady + time.Second)
	f.mu.Unlock()
	if _, _, done, _ := c.Wait(context.Background(), callerA, ref, 10*time.Millisecond); !done {
		t.Fatal("pronto depois do prazo")
	}
}

func TestPonteCmdPrunesClosedTerminals(t *testing.T) {
	c, f := newFakeCmd(t)
	ch, _, _ := c.Open(context.Background(), callerA, ponteOpenReq{Tool: "claude", Cwd: `C:\r`})
	delete(f.alive, ch.Pane)
	if len(c.List(&callerA)) != 1 {
		t.Fatal("tirou da lista dentro do tempo de graça")
	}
	f.now = f.now.Add(ponteCmdGrace + time.Second)
	if len(c.List(&callerA)) != 0 {
		t.Fatal("terminal fechado continuou na lista")
	}
}

func TestPonteLastLines(t *testing.T) {
	if got := ponteLastLines("a\r\nb  \nc\n\n", 2); got != "b\nc" {
		t.Fatalf("%q", got)
	}
}

func TestPonteReviewPrompt(t *testing.T) {
	p, err := ponteReviewPrompt("revisar", "/home/r/repo", "", "claude-repo", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"git diff --staged", "SOMENTE LEITURA", "não faça commit", `"claude-repo"`, "ponte_enviar"} {
		if !strings.Contains(p, want) {
			t.Fatalf("falta %q:\n%s", want, p)
		}
	}
	p, _ = ponteReviewPrompt("revisar", `C:\r`, "src/a b.go", "", nil, "")
	if !strings.Contains(p, `git diff -- ":/src/a b.go"`) || strings.Contains(p, "ponte_enviar") {
		t.Fatalf("arquivo:\n%s", p)
	}
	p, _ = ponteReviewPrompt("conflitos", `C:\r`, "", "", []string{"a.go", "b/c.ts"}, "rebase")
	if !strings.Contains(p, "rebase") || !strings.Contains(p, "- b/c.ts") || !strings.Contains(p, "--continue") {
		t.Fatalf("conflitos:\n%s", p)
	}
	if _, err := ponteReviewPrompt("revisar", `C:\r`, "x\"; rm", "", nil, ""); err == nil {
		t.Fatal("aceitou arquivo com aspas")
	}
	if _, err := ponteReviewPrompt("apagar", `C:\r`, "", "", nil, ""); err == nil {
		t.Fatal("modo inválido")
	}
}

func TestPonteFolderSide(t *testing.T) {
	s, d, cwd, err := ponteFolderSide(`\\wsl.localhost\Ubuntu\home\r\repo`)
	if err != nil || s != "wsl" || d != "Ubuntu" || cwd != "/home/r/repo" {
		t.Fatalf("wsl: %s %s %s %v", s, d, cwd, err)
	}
	s, _, cwd, err = ponteFolderSide(`C:\mcu\repo`)
	if err != nil || s != "windows" || cwd != `C:\mcu\repo` {
		t.Fatalf("windows: %s %s %v", s, cwd, err)
	}
	if _, _, _, err := ponteFolderSide("relativa"); err == nil {
		t.Fatal("aceitou pasta relativa")
	}
}

func TestWorktreeConflictPaths(t *testing.T) {
	got := worktreeConflictPaths("UU a.go\n M b.go\nAA \"c d.ts\"\n?? e\nDU f\r\n")
	if strings.Join(got, ",") != "a.go,c d.ts,f" {
		t.Fatalf("%v", got)
	}
}

// O servidor MCP de verdade contra o Studio de verdade (rotas /api/ponte/cmd),
// com o coordenador de mentira: as ferramentas só aparecem ligadas, e o outro
// agente não lê a tela do filho.
func TestPonteCmdMCPEndToEnd(t *testing.T) {
	oldDelay := ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { ponteRegisterDelay = oldDelay })
	t.Setenv("WEZTERM_PANE", "")
	startPonteStudio(t)
	c, f := newFakeCmd(t)
	f.set = PonteSettings{Enabled: true, Comandar: true}
	c.d.settings = settings.ponte
	old := ponteCmd
	ponteCmd = c
	t.Cleanup(func() { ponteCmd = old })

	listTools := func(p *mcpProc) []string {
		p.next++
		p.send(t, map[string]any{"jsonrpc": "2.0", "id": p.next, "method": "tools/list"})
		tl := p.recv(t)
		tools, _ := tl["result"].(map[string]any)["tools"].([]any)
		var names []string
		for _, x := range tools {
			names = append(names, x.(map[string]any)["name"].(string))
		}
		return names
	}
	a := startMCP(t, "--nome", "pai", "--sessao", "cmd-pai")
	a.init(t) // desligado: as 5 de sempre (init confere)
	b := startMCP(t, "--nome", "outro", "--sessao", "cmd-outro")
	b.init(t)
	if err := settings.setPonte(PonteSettings{Enabled: true, Comandar: true}); err != nil {
		t.Fatal(err)
	}
	if names := listTools(a); len(names) != 10 || !strings.Contains(strings.Join(names, ","), "ponte_abrir_agente") {
		t.Fatalf("ligado: %v", names)
	}
	r := a.call(t, "ponte_abrir_agente", map[string]any{"ferramenta": "codex", "pasta": `C:\repo`, "prompt": "olá", "nome": "filho"})
	if !strings.Contains(r, "terminal #11") || !strings.Contains(r, `"filho"`) {
		t.Fatalf("abrir: %s", r)
	}
	if r := a.call(t, "ponte_ler_tela", map[string]any{"agente": "11", "linhas": 1}); !strings.Contains(r, "linha 3") || strings.Contains(r, "linha 1") {
		t.Fatalf("ler: %s", r)
	}
	if r := b.call(t, "ponte_ler_tela", map[string]any{"agente": "11"}); !strings.Contains(r, "não foi aberto por você") {
		t.Fatalf("outro leu: %s", r)
	}
	f.mu.Lock()
	f.phases[11] = "waiting"
	f.mu.Unlock()
	if r := a.call(t, "ponte_esperar_estado", map[string]any{"agente": "filho", "segundos": 2}); !strings.Contains(r, "esperando o usuário") {
		t.Fatalf("esperar: %s", r)
	}
	if r := b.call(t, "ponte_fechar_agente", map[string]any{"agente": "11"}); !strings.Contains(r, "não foi aberto por você") {
		t.Fatalf("outro fechou: %s", r)
	}
	if r := a.call(t, "ponte_fechar_agente", map[string]any{"agente": "11"}); !strings.Contains(r, "Encerrei o terminal #11") {
		t.Fatalf("fechar: %s", r)
	}
	// desligado de novo: o Studio recusa
	settings.setPonte(PonteSettings{Enabled: true})
	if r := a.call(t, "ponte_abrir_agente", map[string]any{"ferramenta": "codex", "pasta": `C:\repo`}); !strings.Contains(r, "desligado") {
		t.Fatalf("desligado abriu: %s", r)
	}
	if names := listTools(a); len(names) != 5 {
		t.Fatalf("desligado: %v", names)
	}
}
