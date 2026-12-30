package main

// "Abrir um agente novo" no grupo (agent_groups_new.go): entra pelo terminal, some com o motivo se
// não subir, e nem a pasta nem o nome viram comando.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type newWorld struct {
	*pendWorld
	d      groupNewDeps
	sides  []cstSide
	spawns []string // lado|distro|pasta
	typed  []string
	names  map[int]string
	killed []int
	fail   error // spawn
	noType error
}

func newNewWorld(t *testing.T) *newWorld {
	w := &newWorld{pendWorld: newPendWorld(t), names: map[int]string{}}
	w.only(t, false)
	home := t.TempDir()
	w.sides = []cstSide{
		cstFill(cstSide{ID: "windows", Kind: "windows", Label: "Windows", Running: true, Home: home, fs: cstLocalFS{home}}),
		{ID: "wsl:Debian", Kind: "wsl", Distro: "Debian", Label: "WSL Debian"},
	}
	if runtime.GOOS != "windows" {
		w.sides[0].ID, w.sides[0].Kind = "local", "local"
	}
	w.d = groupNewDeps{
		sides: func(context.Context) []cstSide { return w.sides },
		gate: &wslGate{now: time.Now, sleep: func(time.Duration) {}, run: func(context.Context, time.Duration, string, ...string) ([]byte, error) {
			return nil, nil
		}},
		spawn: func(_ context.Context, side, distro, cwd string) (int, string, error) {
			if w.fail != nil {
				return 0, "", w.fail
			}
			w.spawns = append(w.spawns, side+"|"+distro+"|"+cwd)
			w.live(0, 1, 2, 3, 20)
			if side == "wsl" {
				return 20, "bash", nil
			}
			return 20, "pwsh", nil
		},
		live:  func(int) bool { return true },
		name:  func(p int, n string) { w.names[p] = n },
		typed: func(_ int, l string) error { w.typed = append(w.typed, l); return w.noType },
		kill:  func(p int) { w.killed = append(w.killed, p) },
		async: func(f func()) { f() },
		sleep: func(time.Duration) {},
	}
	return w
}

func (w *newWorld) here() string { return w.sides[0].ID }

func (w *newWorld) add(t *testing.T, r groupNewReq) (int, string) {
	t.Helper()
	r.Group = w.g
	if r.Place == "" {
		r.Place = w.here()
	}
	if r.Cwd == "" {
		r.Cwd = t.TempDir()
	}
	pane, id, _, err := openNewAgent(context.Background(), w.s, w.d, r)
	if err != nil {
		t.Fatal(err)
	}
	return pane, id
}

func (w *newWorld) seen(agent string) {
	w.hub.mu.Lock()
	w.hub.paneAgentMap, w.hub.paneAgentAt = map[int]string{20: agent}, w.now
	w.hub.mu.Unlock()
}

func (w *newWorld) lost() []groupLost {
	return w.s.Lost(w.g, w.host, func(int) bool { return true })
}

func TestNovoAgenteEntraPeloTerminal(t *testing.T) {
	for _, closed := range []bool{false, true} {
		w := newNewWorld(t)
		w.only(t, closed)
		dir := t.TempDir()
		pane, id := w.add(t, groupNewReq{Cwd: dir, Name: "  Revisor \n novo "})
		if pane != 20 || len(w.typed) != 1 || w.names[20] != "Revisor novo" {
			t.Fatalf("%d %q %v", pane, w.typed, w.names)
		}
		v := w.hub.pendingViews(w.group(), w.host)
		if len(v) != 1 || v[0].ID != id || v[0].State != "abrindo" || v[0].Pane != 20 || v[0].Name != "Revisor novo" || v[0].Coordinator != "" {
			t.Fatalf("%+v", v)
		}
		// outro Claude na mesma pasta e com o mesmo nome não toma o lugar
		w.now = w.now.Add(2 * time.Second)
		writeTestRecord(t, agentRecord{Agent: "claude", SessionID: rqSID(8), Pane: 2, Host: w.host, Cwd: dir, Source: "startup", At: w.now.Unix()})
		w.follow()
		if w.member(8) != nil || len(w.group().Pending) != 1 {
			t.Fatal("entrou pela pasta")
		}
		if closed {
			if s, _ := w.hub.pontePaneSide(20); s.Only != w.g {
				t.Fatalf("o novo ainda não é do grupo fechado: %+v", s)
			}
		}
		w.rec(t, 9, 20, "startup")
		w.follow()
		m := w.member(9)
		if m == nil || m.ID != id || m.Pane != 20 || m.Name != "Revisor novo" || m.NameByBridge || m.Coordinator != "" || len(w.group().Pending) != 0 {
			t.Fatalf("%+v %+v", m, w.group().Pending)
		}
		if closed {
			w.h.register(grpID(9), "Revisor novo", "windows", dir, 90)
			if _, err := w.h.send(w.a, "Revisor novo", "oi"); err != nil {
				t.Fatal(err)
			}
			w.refuse(t, w.c, "Revisor novo")
		}
		if len(w.lost()) != 0 {
			t.Fatal(w.lost())
		}
	}
}

func TestNovoAgenteQueNaoSobe(t *testing.T) {
	w := newNewWorld(t)
	w.add(t, groupNewReq{Name: "Ana"})
	n := len(w.group().Members)
	// com o Claude aberto não há prazo: ele pode estar com uma pergunta na tela
	w.now = w.now.Add(10 * time.Minute)
	w.seen("claude")
	w.follow()
	if v := w.hub.pendingViews(w.group(), w.host); len(v) != 1 || !strings.Contains(v[0].Note, "responda no terminal") {
		t.Fatalf("%+v", v)
	}
	w.seen("")
	w.follow()
	l := w.lost()
	if len(w.group().Pending) != 0 || len(w.group().Members) != n || len(l) != 1 || l[0].Pane != 20 || !strings.Contains(l[0].Text, "“Ana” não entrou no grupo. O Claude não apareceu") {
		t.Fatalf("%+v %+v", w.group(), l)
	}
	w.now = w.now.Add(groupLostKeep)
	if len(w.lost()) != 0 {
		t.Fatal("o aviso não sai nunca")
	}

	// ainda no prazo, espera; sem leitura de processos, espera mais
	w.add(t, groupNewReq{})
	w.now = w.now.Add(time.Minute)
	w.follow()
	w.now = w.now.Add(2 * time.Minute)
	w.follow()
	if len(w.group().Pending) != 1 {
		t.Fatal("desistiu sem ter lido os processos")
	}
	w.now = w.now.Add(3 * time.Minute)
	w.follow()
	if len(w.group().Pending) != 0 || len(w.lost()) != 1 {
		t.Fatal("não desistiu")
	}

	// o Studio reabre com um agente que espera uma resposta há muito tempo: não o perde
	w.add(t, groupNewReq{})
	w.hub.mu.Lock()
	w.hub.paneAgentAt = time.Time{}
	w.hub.mu.Unlock()
	w.now = w.now.Add(time.Hour)
	w.s.opened = w.now
	w.now = w.now.Add(5 * time.Second)
	w.follow()
	if len(w.group().Pending) != 1 {
		t.Fatal("desistiu ao reabrir, sem ter lido os processos")
	}

	// terminal fechado
	w = newNewWorld(t)
	w.add(t, groupNewReq{})
	w.live(0, 1, 2, 3)
	w.follow()
	w.now = w.now.Add(pendingGone)
	w.follow()
	if l := w.lost(); len(w.group().Pending) != 0 || len(l) != 1 || !strings.Contains(l[0].Text, "fechou") {
		t.Fatalf("%+v", l)
	}
	// não deu para digitar
	w = newNewWorld(t)
	w.noType = errors.New("ponte caiu")
	w.add(t, groupNewReq{})
	if len(w.group().Pending) != 0 || len(w.lost()) != 1 {
		t.Fatal(w.lost())
	}
}

func TestNovoAgenteRecusas(t *testing.T) {
	w := newNewWorld(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "arquivo")
	cstWrite(t, file, "x")
	for _, r := range []groupNewReq{
		{Group: "gsumiu", Place: w.here(), Cwd: dir},
		{Group: w.g, Place: "wsl:Outra", Cwd: dir},
		{Group: w.g, Place: w.here(), Cwd: ""},
		{Group: w.g, Place: w.here(), Cwd: filepath.Join(dir, "nao-existe")},
		{Group: w.g, Place: w.here(), Cwd: file},
		{Group: w.g, Place: w.here(), Cwd: "relativa"},
		{Group: w.g, Place: w.here(), Cwd: dir + "\nrm"},
		{Group: w.g, Place: w.here(), Cwd: dir, Claude: groupProfile + `C:\Users\x\.claude-outro`},
		{Group: w.g, Place: w.here(), Cwd: dir, Claude: "calc.exe"},
		{Group: w.g, Place: "wsl:Debian", Cwd: `\\wsl.localhost\Ubuntu\home\x`},
		{Group: w.g, Place: "wsl:Debian", Cwd: "relativa"},
	} {
		if _, _, _, err := openNewAgent(context.Background(), w.s, w.d, r); err == nil {
			t.Errorf("aceitou %+v", r)
		}
	}
	w.fail = errors.New("sem host")
	if _, _, _, err := openNewAgent(context.Background(), w.s, w.d, groupNewReq{Group: w.g, Place: w.here(), Cwd: dir}); err == nil || !strings.Contains(err.Error(), "sem host") {
		t.Fatal(err)
	}
	if len(w.spawns)+len(w.typed)+len(w.group().Pending)+len(w.killed) != 0 {
		t.Fatalf("%v %v %+v", w.spawns, w.typed, w.group().Pending)
	}
	// o grupo some enquanto o terminal abre: o terminal vazio é fechado
	w.fail = nil
	spawn := w.d.spawn
	w.d.spawn = func(ctx context.Context, a, b, c string) (int, string, error) {
		_ = w.s.Delete(w.g)
		return spawn(ctx, a, b, c)
	}
	if _, _, _, err := openNewAgent(context.Background(), w.s, w.d, groupNewReq{Group: w.g, Place: w.here(), Cwd: dir}); !errors.Is(err, errGroupGone) || !slices.Equal(w.killed, []int{20}) || len(w.typed) != 0 {
		t.Fatalf("%v %v %v", err, w.killed, w.typed)
	}
}

const novoNomeRuim = "Zé’s \"A\" 'b' & $(calc) `x` ; %PATH% !! | > ‘é’ \\"

// Pastas com tudo o que um shell interpretaria: vão inteiras ao host e nunca ao comando.
func TestNovoAgentePastaEstranha(t *testing.T) {
	w := newNewWorld(t)
	dir := filepath.Join(t.TempDir(), "a 'b' & $(calc); `x` ção")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w.add(t, groupNewReq{Cwd: dir, Name: "x"})
	lin := "/home/a \"b\" 'c' & $(calc); `x` ção"
	w.add(t, groupNewReq{Place: "wsl:Debian", Cwd: lin, Name: "x"})
	if w.spawns[0] != "windows||"+dir || w.spawns[1] != "wsl|Debian|"+lin {
		t.Fatalf("%q", w.spawns)
	}
	for _, l := range w.typed {
		if strings.Contains(l, "calc") {
			t.Fatalf("a pasta foi para o comando: %s", l)
		}
	}
	// sem nome, vale o da pasta, com aspas
	w.add(t, groupNewReq{Cwd: dir})
	if l := w.typed[2]; !strings.Contains(l, "='a ''b'' & $(calc); `x` ção'; ") || strings.Contains(l, "--name") {
		t.Fatal(l)
	}
}

// O WSL de verdade nunca é chamado: só o executor falso.
func TestNovoAgenteWSL(t *testing.T) {
	w := newNewWorld(t)
	var calls [][]string
	up, exists := true, true
	w.d.gate = &wslGate{now: time.Now, sleep: func(time.Duration) {}, run: func(_ context.Context, _ time.Duration, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		switch {
		case args[0] == "-l" && up:
			return []byte("Debian\n"), nil
		case args[0] == "-l":
			return nil, nil
		case slices.Contains(args, "test") && !exists:
			return nil, errors.New("1")
		}
		return nil, nil
	}}
	w.sides[1].Running = true
	w.sides[1].Err = "sem leitura" // não procura perfis no caminho de rede
	cwd := "/home/u/$(x); 'y' \"z\" & ção"
	w.add(t, groupNewReq{Place: "wsl:Debian", Cwd: cwd + "/", Name: "Ana Lúcia"})
	if last := calls[len(calls)-1]; !reflect.DeepEqual(last, []string{"wsl.exe", "-d", "Debian", "--exec", "test", "-d", cwd}) {
		t.Fatalf("%q", last)
	}
	if want := "env -u CLAUDECODE -u CLAUDE_CODE_CHILD_SESSION -u CLAUDE_CODE_SESSION_ID BETHSTUDIO_PONTE_NOME='Ana Lúcia' " +
		"WSLENV=\"${WSLENV:+$WSLENV:}BETHSTUDIO_PONTE_NOME\" claude --name 'Ana Lúcia'"; w.typed[0] != want {
		t.Fatalf("%s", w.typed[0])
	}
	p := w.group().Pending[0].Member
	if p.Kind != "wsl" || p.ShellID != "wsl.default" || p.Distro != "Debian" || p.Side != "wsl" || p.Cwd != cwd {
		t.Fatalf("%+v", p)
	}
	exists = false
	if _, _, _, err := openNewAgent(context.Background(), w.s, w.d, groupNewReq{Group: w.g, Place: "wsl:Debian", Cwd: "/nada"}); err == nil || !strings.Contains(err.Error(), "não existe no WSL: /nada") {
		t.Fatal(err)
	}
	if len(w.spawns) != 1 {
		t.Fatal(w.spawns)
	}
	// parado: é ligado antes de conferir a pasta
	up, exists, calls = false, true, nil
	w.sides[1].Running = false
	w.add(t, groupNewReq{Place: "wsl:Debian", Cwd: `C:\mcu\x`})
	if !slices.ContainsFunc(calls, func(c []string) bool { return slices.Contains(c, "true") }) || w.spawns[1] != "wsl|Debian|/mnt/c/mcu/x" {
		t.Fatalf("%q %q", calls, w.spawns)
	}
}

func TestNovoAgenteNome(t *testing.T) {
	for in, want := range map[string]string{
		"": "projeto", " \r\n\t": "projeto", "a\r\nb\x1b[0m": "a b [0m", strings.Repeat("é", 80): strings.Repeat("é", agNameMax),
	} {
		if got := groupNewName(in, `C:\x\projeto`); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	// o nome com aspas nunca vai como argumento: um claude.cmd o passaria ao cmd
	for _, sh := range []string{"pwsh", "powershell", "bash", "sh", "cmd"} {
		l := groupLaunchLine(sh, groupClaude{}, novoNomeRuim)
		if !strings.HasSuffix(l, " claude") || strings.ContainsAny(l, "\r\n") {
			t.Errorf("%s: %s", sh, l)
		}
		if sh == "cmd" && strings.Contains(l, "calc") {
			t.Errorf("cmd: %s", l)
		}
	}
	if _, ok := nameArg("powershell", "D’Ávila"); ok {
		t.Error("a aspa curva fecha o texto no PowerShell")
	}
	c := groupClaude{ID: groupProfile + `C:\Users\u\.claude-max`, dir: `C:\Users\u\.claude-max`}
	if l := groupLaunchLine("pwsh", c, "Ana"); !strings.HasSuffix(l, `$env:CLAUDE_CONFIG_DIR='C:\Users\u\.claude-max'; claude --name 'Ana'; $env:CLAUDE_CONFIG_DIR=$null`) {
		t.Error(l)
	}
	c.dir = "/home/u/.claude-max"
	if l := groupLaunchLine("bash", c, "Ana"); !strings.HasSuffix(l, ` CLAUDE_CONFIG_DIR='/home/u/.claude-max' claude --name 'Ana'`) {
		t.Error(l)
	}
	if l := groupLaunchLine("bash", groupClaude{ID: cstCommandName, dir: "/home/u/.claude-studio"}, "Ana"); !strings.HasSuffix(l, " claude-studio --name 'Ana'") {
		t.Error(l)
	}
}

// Os shells de verdade leem a linha: o nome chega inteiro, nada é executado e as variáveis do
// Claude de quem abriu não passam.
func TestNovoAgenteLinhaNosShells(t *testing.T) {
	env := append(os.Environ(), "CLAUDECODE=1", "CLAUDE_CODE_CHILD_SESSION=1", "CLAUDE_CODE_SESSION_ID=vazou")
	run := func(name, script string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		out := filepath.Join(t.TempDir(), "saida.txt")
		cmd := exec.CommandContext(ctx, name, append(args, script)...)
		cmd.Env = append(env, "SAIDA="+filepath.ToSlash(out))
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, b)
		}
		b, _ := os.ReadFile(out)
		if got := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")); got != "["+novoNomeRuim+"][]" {
			t.Errorf("%s: %q", name, got)
		}
	}
	old := groupClaudeBin
	t.Cleanup(func() { groupClaudeBin = old })
	ran := 0
	for _, ps := range []string{"powershell", "pwsh"} {
		if p, err := exec.LookPath(ps); err == nil && runtime.GOOS == "windows" {
			groupClaudeBin = "claude"
			run(p, `function claude { [IO.File]::WriteAllText($env:SAIDA, "[$($env:BETHSTUDIO_PONTE_NOME)][$($env:CLAUDECODE)$($env:CLAUDE_CODE_CHILD_SESSION)$($env:CLAUDE_CODE_SESSION_ID)]") }; `+
				groupLaunchLine("powershell", groupClaude{}, novoNomeRuim), "-NoProfile", "-NonInteractive", "-Command")
			ran++
		}
	}
	// nunca o bash do System32, que é o WSL
	sh := `C:\Program Files\Git\bin\bash.exe`
	if runtime.GOOS != "windows" {
		sh, _ = exec.LookPath("bash")
	}
	if _, err := os.Stat(sh); err == nil {
		fake := filepath.Join(t.TempDir(), "falso.sh")
		cstWrite(t, fake, `printf '[%s][%s]' "$BETHSTUDIO_PONTE_NOME" "$CLAUDECODE$CLAUDE_CODE_CHILD_SESSION$CLAUDE_CODE_SESSION_ID" > "$SAIDA"`)
		groupClaudeBin = "sh '" + filepath.ToSlash(fake) + "'"
		run(sh, groupLaunchLine("bash", groupClaude{}, novoNomeRuim), "-c")
		ran++
	}
	if ran == 0 {
		t.Skip("nenhum shell")
	}
}

func TestNovoAgenteOndeAbrir(t *testing.T) {
	w := newNewWorld(t)
	home := w.sides[0].Home
	max := filepath.Join(home, ".claude-max")
	cstWrite(t, filepath.Join(max, ".claude.json"), "{}")
	winKind := w.sides[0].Kind
	if winKind == "windows" {
		winKind = "pwsh"
	}
	g := agentGroup{Members: []groupMember{
		{Kind: "wsl", Distro: "Debian", Cwd: "/a"},
		{Kind: winKind, Cwd: `C:\um`},
		{Kind: winKind, Cwd: `C:\Dois`, Profile: max},
		{Kind: winKind, Cwd: `c:\dois\`, Profile: max},
	}}
	open := []paneSpec{{Kind: winKind, Cwd: `C:\tr%C3%AAs%20&%20x`}, {Kind: winKind, Cwd: `C:\UM`}, {Kind: "wsl", Distro: "Debian", Cwd: "/b"}, {Kind: "wsl", Distro: "Outra", Cwd: "/c"}}
	places, best := groupNewPlaces(context.Background(), w.d, g, open)
	if len(places) != 2 || best != w.here() {
		t.Fatalf("%+v %q", places, best)
	}
	p := places[0]
	if p.Folder != `C:\Dois` || !slices.Equal(p.Folders, []string{`C:\Dois`, `C:\um`, `C:\três & x`}) {
		t.Fatalf("%+v", p)
	}
	if runtime.GOOS == "windows" && (len(p.Claudes) != 2 || p.Claudes[1].Label != "claude-max" || p.Claude != p.Claudes[1].ID) {
		t.Fatalf("%+v", p)
	}
	if p := places[1]; p.Folder != "/a" || !slices.Equal(p.Folders, []string{"/a", "/b"}) || len(p.Claudes) != 1 || p.Claude != "" {
		t.Fatalf("%+v", p)
	}
	// grupo vazio: o primeiro lado, sem pasta
	places, best = groupNewPlaces(context.Background(), w.d, agentGroup{}, nil)
	if best != w.here() || places[0].Folder != "" || places[0].Folders == nil {
		t.Fatalf("%+v %q", places, best)
	}
	// o comando claude-studio entra quando é o do Studio
	w.sides[0].fs = cmdFS{w.sides[0].fs}
	places, _ = groupNewPlaces(context.Background(), w.d, agentGroup{}, nil)
	if c := places[0].Claudes; len(c) < 2 || c[1].ID != cstCommandName {
		t.Fatalf("%+v", c)
	}
}

type cmdFS struct{ cstFS }

func (cmdFS) command(context.Context) (string, error) { return "ours", nil }

func TestNovoAgenteRota(t *testing.T) {
	w := newNewWorld(t)
	w.hub.groups = newGroupOpener(context.Background(), w.s, groupOpenDeps{now: time.Now})
	old := cstSides
	cstSides = w.d.sides
	t.Cleanup(func() { cstSides = old })
	call := func(method, url, body, remote string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		(&server{hub: w.hub}).serveAgentGroups(rec, httptest.NewRequest(method, agentGroupsRoute+url, strings.NewReader(body)), remote)
		v := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return rec.Code, v
	}
	if st, v := call("GET", "/novo?grupo="+w.g, "", ""); st != 200 || len(v["places"].([]any)) != 2 {
		t.Fatal(st, v)
	}
	if st, _ := call("GET", "/novo?grupo=x", "", ""); st != 410 {
		t.Fatal(st)
	}
	body := `{"group":"` + w.g + `","place":"` + w.here() + `","cwd":"/nao/existe/mesmo"}`
	if st, v := call("POST", "/novo", body, ""); st != 200 || v["ok"] != false || v["error"] == "" {
		t.Fatal(st, v)
	}
	if st, _ := call("POST", "/novo", body, "celular"); st != 403 {
		t.Fatal(st)
	}
	w.hub.readOnly = true
	if st, _ := call("POST", "/novo", body, ""); st != 403 {
		t.Fatal(st)
	}
}
