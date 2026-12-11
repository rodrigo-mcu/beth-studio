package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// O sino de "terminei" não segura a hibernação; pedido de permissão segura.
func TestHibPaneWaiting(t *testing.T) {
	h := newHub(false)
	if h.paneWaiting(3) {
		t.Fatal("sem aviso")
	}
	h.agents[3] = []byte(`{"ev":"agent","pane_id":3,"waiting":true,"reason":"bell","detail":""}`)
	if h.paneWaiting(3) {
		t.Fatal("sino sem texto é o fim do turno")
	}
	h.agents[3] = []byte(`{"ev":"agent","pane_id":3,"waiting":true,"reason":"toast","detail":"Claude Code: Claude needs your permission to use Bash"}`)
	if !h.paneWaiting(3) {
		t.Fatal("pedido de permissão segura")
	}
	h.agents[3] = []byte(`não é json`)
	if !h.paneWaiting(3) {
		t.Fatal("ilegível: dúvida")
	}
}

// Quem olha: primeiro plano em qualquer página; celular e Studio remoto mesmo em segundo plano.
func TestHibPaneViewed(t *testing.T) {
	h, _ := newWatchHub()
	pc := h.add()
	h.setWatch(pc, []int{1, 5}, 5)
	if !h.paneViewed(1) || h.paneViewed(5) || h.paneViewed(9) {
		t.Fatal("janela principal: 1 na tela, 5 em segundo plano")
	}
	phone := h.add()
	phone.phone = true
	h.setWatch(phone, []int{5}, 5)
	if !h.paneViewed(5) {
		t.Fatal("o celular acompanhando conta")
	}
}

// --- linha de comando --------------------------------------------------------

func TestHibClaudeFlags(t *testing.T) {
	cases := []struct {
		cmd  string
		keep string
		bad  bool
	}{
		{`"C:\Users\r\.local\bin\claude.exe" --dangerously-skip-permissions --model opus`, "--dangerously-skip-permissions|--model opus", false},
		{`"C:\Program Files\nodejs\node.exe" "C:\Users\r\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\cli.js" --model=sonnet`, "--model sonnet", false},
		{`claude --resume 0123abcd-1111-2222-3333-444455556666 --permission-mode acceptEdits`, "--permission-mode acceptEdits", false},
		{`claude -r abcdef12 -c --fork-session --session-id abc12345 faça isso`, "", false},
		{`claude "corrija o bug" --verbose`, "--verbose", false},
		{`claude -- --model x`, "", false},
		{`/usr/bin/node /usr/lib/node_modules/@anthropic-ai/claude-code/cli.js --add-dir /home/u/x`, "--add-dir /home/u/x", false},
		{`claude --append-system-prompt oi`, "", true}, // opção desconhecida
		{`claude --model "opus 4"`, "", true},          // valor com espaço
		{`claude --add-dir C:\Users\r\x`, "", true},    // barra invertida: não repete
		{`claude -p resumo`, "", true},                 // modo não interativo
		{`node server.js --model x`, "", true},         // não é o claude
		{`claude --model`, "", true},                   // sem valor
	}
	for _, c := range cases {
		keep, why := hibClaudeFlags(c.cmd)
		if (why != "") != c.bad {
			t.Errorf("%q: why=%q, esperava bad=%v", c.cmd, why, c.bad)
			continue
		}
		if got := strings.Join(keep, "|"); !c.bad && got != c.keep {
			t.Errorf("%q: keep=%q, esperava %q", c.cmd, got, c.keep)
		}
	}
}

// Claude aberto com papel (papeis.go): hiberna e volta com o mesmo arquivo; arquivo
// fora da pasta de papéis do Studio ou com caractere perigoso não hiberna.
func TestHibClaudeFlagsPapel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "papeis")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldDir := hibPapeisDir
	hibPapeisDir = func() string { return dir }
	t.Cleanup(func() { hibPapeisDir = oldDir })
	name := "i-0123456789abcdef.md"
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte("# papel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sid := "0123abcd-1111-2222-3333-444455556666"

	// o comando como o "Papéis" digita (papelCommandWith)
	cmd, err := papelCommandWith("claude --dangerously-skip-permissions", file)
	if err != nil {
		t.Fatal(err)
	}
	keep, why := hibClaudeFlags(cmd)
	if why != "" {
		t.Fatalf("%q: não devia recusar: %s", cmd, why)
	}
	want := `--append-system-prompt-file "` + file + `"|--dangerously-skip-permissions`
	if got := strings.Join(keep, "|"); got != want {
		t.Fatalf("keep=%q, esperava %q", got, want)
	}
	got, err := hibResumeCommand("", sid, keep)
	if err != nil || got != "claude --resume "+sid+` --append-system-prompt-file "`+file+`" --dangerously-skip-permissions` {
		t.Fatalf("retomada = %q, %v", got, err)
	}
	// forma com "=" e sem aspas (ps do Linux)
	if keep, why := hibClaudeFlags("claude --append-system-prompt-file=" + file); why != "" || len(keep) != 1 {
		t.Fatalf("forma com =: keep=%v why=%q", keep, why)
	}

	// WSL: /mnt/<letra>/... da mesma pasta (só no Windows, onde a pasta é C:\...)
	if runtime.GOOS == "windows" {
		wsl := wslLinuxCwd(dir) + "/" + name
		cmd, _ := papelCommandWith("claude", wsl)
		keep, why := hibClaudeFlags("/usr/bin/node /usr/lib/node_modules/@anthropic-ai/claude-code/cli.js " + strings.TrimPrefix(cmd, "claude "))
		if why != "" || len(keep) != 1 || keep[0] != `--append-system-prompt-file "`+wsl+`"` {
			t.Fatalf("WSL %q: keep=%v why=%q", wsl, keep, why)
		}
	}

	sep := string(filepath.Separator)
	up := dir + sep + ".." + sep + "papeis" + sep + name
	bad := []string{
		`claude --append-system-prompt-file "` + filepath.Join(t.TempDir(), name) + `"`,            // outra pasta
		`claude --append-system-prompt-file "` + filepath.Join(dir, "i-0123456789ABCDEF.md") + `"`, // nome fora do padrão
		`claude --append-system-prompt-file "` + filepath.Join(dir, "outro.md") + `"`,              // nome fora do padrão
		`claude --append-system-prompt-file "` + filepath.Join(dir, "i-ffffffffffffffff.md") + `"`, // não existe
		`claude --append-system-prompt-file "` + up + `"`,                                          // ".." no caminho
		`claude --append-system-prompt-file "` + filepath.Join(dir, "$(x)", name) + `"`,            // caractere de shell
		`claude --append-system-prompt-file`,                                                       // sem valor
		`claude --append-system-prompt-file ` + name,                                               // sem pasta
		`claude --append-system-prompt-file "/mnt/c/outra/papeis/` + name + `"`,                    // WSL, outra pasta
	}
	for _, c := range bad {
		if keep, why := hibClaudeFlags(c); why == "" {
			t.Errorf("%q: devia recusar (keep=%v)", c, keep)
		}
	}
	// o texto inline continua recusado
	if _, why := hibClaudeFlags(`claude --append-system-prompt oi`); why == "" {
		t.Error("--append-system-prompt com texto devia recusar")
	}
}

func TestHibResumeCommand(t *testing.T) {
	sid := "0123abcd-1111-2222-3333-444455556666"
	got, err := hibResumeCommand("", sid, []string{"--model opus", "--dangerously-skip-permissions"})
	if err != nil || got != "claude --resume "+sid+" --model opus --dangerously-skip-permissions" {
		t.Fatalf("comando = %q, %v", got, err)
	}
	// o modelo da pessoa já tem a opção: não repete
	got, _ = hibResumeCommand("claude --dangerously-skip-permissions --resume {id}", sid, []string{"--dangerously-skip-permissions", "--model opus"})
	if got != "claude --dangerously-skip-permissions --resume "+sid+" --model opus" {
		t.Fatalf("comando = %q", got)
	}
	if _, err := hibResumeCommand("", "x y", nil); err == nil {
		t.Fatal("id inválido devia falhar")
	}
}

func TestHibShellKeeps(t *testing.T) {
	cases := []struct {
		name, cmd string
		ok        bool
	}{
		{"pwsh", `"C:\Program Files\PowerShell\7\pwsh.exe"`, true},
		{"pwsh", `pwsh.exe -NoLogo -NoExit -Command claude`, true},
		{"pwsh", `pwsh.exe -Command claude`, false},
		{"powershell", `powershell.exe -File x.ps1`, false},
		{"cmd", `cmd.exe /k claude`, true},
		{"cmd", `cmd.exe /c claude`, false},
		{"cmd", `C:\Windows\system32\cmd.exe`, true},
		{"bash", `-bash`, true},
		{"bash", `/bin/bash --login -i`, true},
		{"bash", `bash -lc claude`, false},
		{"bash", `bash run.sh`, false},
		{"bash", ``, false}, // sem linha de comando: dúvida
		{"node", `node`, false},
		{"relay(1)", `/init`, false},
	}
	for _, c := range cases {
		if got := hibShellKeeps(c.name, c.cmd); got != c.ok {
			t.Errorf("%s %q = %v, esperava %v", c.name, c.cmd, got, c.ok)
		}
	}
}

// --- processos ---------------------------------------------------------------

func hibNodes(extra ...apNode) []apNode {
	base := []apNode{
		{PID: 10, PPID: 1, Name: "pwsh", Cmd: `pwsh.exe -NoLogo`, Start: 1000},
		{PID: 20, PPID: 10, Name: "claude", Cmd: `"C:\bin\claude.exe" --model opus`, Start: 1100, HasPane: true, Pane: 7, Session: "sess-aaaa1111"},
		{PID: 21, PPID: 20, Name: "conhost", Start: 1100},
		{PID: 22, PPID: 20, Name: "node", Cmd: "node mcp-server.js", Start: 1105},     // MCP que subiu junto
		{PID: 23, PPID: 20, Name: "cmd", Cmd: "cmd /c npx -y @x/server", Start: 1106}, // MCP por cmd /c
		{PID: 24, PPID: 23, Name: "node", Cmd: "node npx-cli.js", Start: 1107},
		{PID: 25, PPID: 20, Name: "bethstudio-tool", Cmd: "bethstudio-tool ponte-hook", Start: 5000}, // gancho do Studio
	}
	return append(base, extra...)
}

func TestHibProcFactsIdle(t *testing.T) {
	m := hibProcFacts(hibNodes(), "windows", nil)
	p, ok := m[7]
	if !ok || p.Agent != "claude" || p.Count != 1 || !p.ParentOK || p.Busy || p.Session != "sess-aaaa1111" {
		t.Fatalf("fatos = %+v", p)
	}
}

func TestHibProcFactsBusy(t *testing.T) {
	cases := map[string][]apNode{
		"comando no bash":         {{PID: 30, PPID: 20, Name: "bash", Cmd: "bash -c npm test", Start: 6000}, {PID: 31, PPID: 30, Name: "node", Start: 6000}},
		"shell sozinho":           {{PID: 30, PPID: 20, Name: "bash", Cmd: "bash -c 'while :; do :; done'", Start: 6000}},
		"outro agente":            {{PID: 30, PPID: 20, Name: "codex", Cmd: "codex", Start: 6000}},
		"filho tardio":            {{PID: 30, PPID: 20, Name: "rg", Cmd: "rg x", Start: 6000}},
		"cmd tardio com programa": {{PID: 30, PPID: 20, Name: "cmd", Cmd: "cmd /c npm run dev", Start: 6000}, {PID: 31, PPID: 30, Name: "node", Start: 6000}},
	}
	for name, extra := range cases {
		if p := hibProcFacts(hibNodes(extra...), "windows", nil)[7]; !p.Busy {
			t.Errorf("%s: devia estar ocupado", name)
		}
	}
	// shell que só embrulha o gancho do Studio não conta
	hook := []apNode{{PID: 30, PPID: 20, Name: "bash", Cmd: "bash -c hook", Start: 6000}, {PID: 31, PPID: 30, Name: "bethstudio-tool", Start: 6000}}
	if p := hibProcFacts(hibNodes(hook...), "windows", nil)[7]; p.Busy {
		t.Fatal("o gancho do Studio não é atividade")
	}
}

func TestHibProcFactsParent(t *testing.T) {
	// terminal aberto direto no claude (o pai é o host): sair fecharia o terminal
	nodes := []apNode{{PID: 20, PPID: 5, Name: "claude", Cmd: "claude", Start: 1100, HasPane: true, Pane: 7}, {PID: 5, PPID: 1, Name: "bethstudio-host", Start: 900}}
	if p := hibProcFacts(nodes, "windows", nil)[7]; p.ParentOK {
		t.Fatal("pai que não é shell não volta ao shell")
	}
	// o pai sem linha de comando no nó: cmdOf busca
	nodes = []apNode{{PID: 10, PPID: 1, Name: "pwsh", Start: 1000}, {PID: 20, PPID: 10, Name: "claude", Cmd: "claude", Start: 1100, HasPane: true, Pane: 7}}
	if p := hibProcFacts(nodes, "windows", nil)[7]; p.ParentOK {
		t.Fatal("sem a linha de comando do pai: dúvida")
	}
	if p := hibProcFacts(nodes, "windows", func(int) string { return "pwsh.exe -NoLogo" })[7]; !p.ParentOK {
		t.Fatal("cmdOf devia resolver o pai")
	}
	// dois claudes no terminal
	two := hibNodes(apNode{PID: 40, PPID: 30, Name: "claude", Cmd: "claude", Start: 7000, HasPane: true, Pane: 7})
	if p := hibProcFacts(two, "windows", nil)[7]; p.Count != 2 || p.PID != 20 {
		t.Fatalf("dois agentes = %+v", p)
	}
}

// --- transcrito ----------------------------------------------------------------

func hibJL(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func hibAsst(uuid, stop string) string {
	var sr any
	if stop != "" {
		sr = stop
	}
	return hibJL(map[string]any{"type": "assistant", "uuid": uuid, "message": map[string]any{"id": "m" + uuid, "stop_reason": sr, "content": []any{map[string]any{"type": "text", "text": "ok"}}}})
}

func hibUser(uuid, text string) string {
	return hibJL(map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"content": text}})
}

func TestHibTurnEnded(t *testing.T) {
	join := func(l ...string) []byte { return []byte(strings.Join(l, "\n") + "\n") }
	if !hibTurnEnded(join(hibUser("u1", "oi"), hibAsst("a1", "end_turn")), true) {
		t.Fatal("end_turn no fim = turno acabou")
	}
	if hibTurnEnded(join(hibUser("u1", "oi"), hibAsst("a1", "tool_use")), true) {
		t.Fatal("tool_use no fim = turno aberto")
	}
	if hibTurnEnded(join(hibAsst("a1", "end_turn"), hibUser("u2", "mais")), true) {
		t.Fatal("pergunta no fim = turno aberto")
	}
	if hibTurnEnded(join(hibUser("u1", "oi"), hibAsst("a1", "")), true) {
		t.Fatal("sem stop_reason: dúvida")
	}
	sys := hibJL(map[string]any{"type": "system", "subtype": "turn_duration", "durationMs": 10})
	if !hibTurnEnded(join(hibUser("u1", "oi"), hibAsst("a1", ""), sys), true) {
		t.Fatal("turn_duration = turno acabou")
	}
	side := hibJL(map[string]any{"type": "user", "uuid": "s1", "isSidechain": true, "message": map[string]any{"content": "sub"}})
	noise := hibJL(map[string]any{"type": "file-history-snapshot"})
	if !hibTurnEnded(join(hibAsst("a1", "end_turn"), side, noise), true) {
		t.Fatal("subagente e ruído depois do fim não contam")
	}
	// tail cortado: a primeira linha é ignorada
	if hibTurnEnded([]byte(`"stop_reason":"end_turn"}}`+"\n"), false) {
		t.Fatal("linha cortada não vale")
	}
	if hibTurnEnded(nil, true) {
		t.Fatal("vazio não é fim de turno")
	}
}

// --- regra -------------------------------------------------------------------

func goodFacts() hibFacts {
	return hibFacts{
		Settings: HibernateSettings{On: true, Minutes: 30},
		Proc:     &hibProc{Agent: "claude", Count: 1, Cmd: "claude --model opus", ParentOK: true, Session: "sess-aaaa1111"},
		ProcAge:  10 * time.Second,
		Report:   &hibReport{Pane: 7, Phase: "ready", Idle: true, Screen: true},
		Screen:   &hibScr{Idle: true, Window: true},
		Session:  "sess-aaaa1111",
		Live:     true,
	}
}

func TestHibBlock(t *testing.T) {
	if why := hibBlock(goodFacts()); why != "" {
		t.Fatalf("devia poder: %s", why)
	}
	mods := map[string]func(*hibFacts){
		"desligado":      func(f *hibFacts) { f.Settings.On = false },
		"nunca":          func(f *hibFacts) { f.Never = true },
		"fora da lista":  func(f *hibFacts) { f.Live = false },
		"sem agente":     func(f *hibFacts) { f.Proc = nil },
		"codex":          func(f *hibFacts) { f.Proc.Agent = "codex" },
		"claude off":     func(f *hibFacts) { f.Settings.NoClaude = true },
		"dois agentes":   func(f *hibFacts) { f.Proc.Count = 2 },
		"proc velho":     func(f *hibFacts) { f.ProcAge = 2 * time.Minute },
		"sem sessão":     func(f *hibFacts) { f.Session = "" },
		"sessão trocada": func(f *hibFacts) { f.Proc.Session = "sess-bbbb2222" },
		"pai":            func(f *hibFacts) { f.Proc.ParentOK = false },
		"filhos":         func(f *hibFacts) { f.Proc.Busy = true },
		"sem relatório":  func(f *hibFacts) { f.Report = nil },
		"relatório velho": func(f *hibFacts) {
			f.ReportAge = time.Minute
		},
		"rodando":       func(f *hibFacts) { f.Report.Phase = "running" },
		"permissão":     func(f *hibFacts) { f.Report.Phase = "waiting" },
		"tela não conf": func(f *hibFacts) { f.Screen.Idle = false },
		"sem leitura":   func(f *hibFacts) { f.Screen = nil },
		"aguardando":    func(f *hibFacts) { f.Waiting = true },
		"na tela":       func(f *hibFacts) { f.Viewed = true },
		"fila":          func(f *hibFacts) { f.Queued = true },
		"ponte":         func(f *hibFacts) { f.PontePending = true },
		"opção estranha": func(f *hibFacts) {
			f.Proc.Cmd = "claude --append-system-prompt x"
		},
	}
	for name, mod := range mods {
		f := goodFacts()
		mod(&f)
		if hibBlock(f) == "" {
			t.Errorf("%s: devia bloquear", name)
		}
	}
}

func TestHibDeepBlock(t *testing.T) {
	ok := hibDeep{HistOK: true, HistSize: 10 << 20, TurnEnded: true, IdleFor: 31 * time.Minute}
	if why := hibDeepBlock(ok, 30); why != "" {
		t.Fatal(why)
	}
	for name, d := range map[string]hibDeep{
		"sem conversa": {HistSize: 1, TurnEnded: true, IdleFor: time.Hour},
		"grande":       {HistOK: true, HistSize: hibBigHistory + 1, TurnEnded: true, IdleFor: time.Hour},
		"turno aberto": {HistOK: true, HistSize: 1, IdleFor: time.Hour},
		"gravou agora": {HistOK: true, HistSize: 1, TurnEnded: true, IdleFor: 5 * time.Minute},
	} {
		if hibDeepBlock(d, 30) == "" {
			t.Errorf("%s: devia bloquear", name)
		}
	}
}

// --- coordenador -------------------------------------------------------------

type hibFake struct {
	now      time.Time
	set      HibernateSettings
	host     string
	panes    map[int]hibPaneMeta
	sess     map[int]string
	viewed   map[int]bool
	waiting  bool
	queued   bool
	ponte    bool
	inUse    bool
	deep     hibDeep
	typed    []string
	sendErr  error
	disk     []byte
	logs     []string
	life     []string
	deepRuns int
	screens  map[int]string // nil = sem leitor de tela
	reads    [][]int
	readAt   []time.Time
}

func newHibFake() *hibFake {
	return &hibFake{
		now:    time.Unix(1_800_000_000, 0),
		set:    HibernateSettings{On: true, Minutes: 30},
		host:   "100@1",
		panes:  map[int]hibPaneMeta{7: {Kind: "pwsh", Cwd: `C:\proj`}},
		sess:   map[int]string{7: "sess-aaaa1111"},
		viewed: map[int]bool{},
		deep:   hibDeep{HistOK: true, HistSize: 1 << 20, TurnEnded: true, IdleFor: time.Hour},
	}
}

func (f *hibFake) coord() *hibCoord {
	return newHibCoord(hibDeps{
		now:      func() time.Time { return f.now },
		settings: func() HibernateSettings { return f.set.normalized() },
		hostID:   func() string { return f.host },
		panes:    func() map[int]hibPaneMeta { return f.panes },
		session: func(pane int) (string, string) {
			if s := f.sess[pane]; s != "" {
				return s, `C:\proj`
			}
			return "", ""
		},
		sessionInUse: func(string, int) bool { return f.inUse },
		viewed:       func(p int) bool { return f.viewed[p] },
		waiting:      func(int) bool { return f.waiting },
		queued:       func(string) bool { return f.queued },
		pontePending: func(string) bool { return f.ponte },
		deep: func(int, string) hibDeep {
			f.deepRuns++
			return f.deep
		},
		resumeTmpl:  func() string { return "" },
		readScreens: f.readScreens(),
		sendLine: func(pane int, text string) error {
			if f.sendErr != nil {
				return f.sendErr
			}
			f.typed = append(f.typed, fmt.Sprintf("%d:%s", pane, text))
			return nil
		},
		save: func(b []byte) error { f.disk = append([]byte(nil), b...); return nil },
		load: func() ([]byte, bool) { return f.disk, f.disk != nil },
		logf: func(format string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(format, args...)) },
		life: func(m string) { f.life = append(f.life, m) },
	})
}

func idleProc() hibProc {
	return hibProc{Agent: "claude", Count: 1, Cmd: `"C:\bin\claude.exe" --dangerously-skip-permissions --model opus`, ParentOK: true, Side: "windows"}
}

// passa o tempo de 1 em 1 s, com relatório da janela e (a cada 15 s) leitura de processos.
// Para logo depois de o Studio digitar alguma coisa.
func (f *hibFake) run(c *hibCoord, d time.Duration, agent bool, report hibReport) {
	end := f.now.Add(d)
	typed := len(f.typed)
	for f.now.Before(end) && len(f.typed) == typed {
		f.now = f.now.Add(time.Second)
		if f.now.Unix()%15 == 0 {
			m := map[int]hibProc{}
			if agent {
				m[7] = idleProc()
			}
			c.ProcsReplace(m, f.now)
		}
		if agent {
			c.Report([]hibReport{report})
		}
		c.Tick()
	}
}

var readyIdle = hibReport{Pane: 7, Phase: "ready", Idle: true, Screen: true}

func (f *hibFake) readScreens() func([]int) map[int]string {
	return func(ids []int) map[int]string {
		if f.screens == nil {
			return nil
		}
		f.reads = append(f.reads, append([]int(nil), ids...))
		f.readAt = append(f.readAt, f.now)
		out := map[int]string{}
		for _, id := range ids {
			if s, ok := f.screens[id]; ok {
				out[id] = s
			}
		}
		return out
	}
}

func TestHibCicloCompleto(t *testing.T) {
	f := newHibFake()
	c := f.coord()
	f.run(c, 29*time.Minute, true, readyIdle)
	if len(f.typed) != 0 {
		t.Fatalf("hibernou antes do prazo: %v", f.typed)
	}
	f.run(c, 2*time.Minute, true, readyIdle)
	if len(f.typed) != 1 || f.typed[0] != "7:/exit" {
		t.Fatalf("digitou %v", f.typed)
	}
	if !c.InputBlocked(7) {
		t.Fatal("saindo: a digitação da pessoa fica bloqueada")
	}
	// gravou antes de digitar
	if !strings.Contains(string(f.disk), `"saindo"`) {
		t.Fatalf("estado não gravado: %s", f.disk)
	}
	// o agente saiu, mas o gancho ainda não fechou a sessão: espera
	f.run(c, 20*time.Second, false, readyIdle)
	if v := c.View(); v.Panes["7"].State != hibStExiting {
		t.Fatalf("estado = %+v logs=%v", v.Panes["7"], f.logs)
	}
	f.sess[7] = "" // SessionEnd
	f.run(c, 16*time.Second, false, readyIdle)
	if v := c.View(); v.Panes["7"].State != hibStHibernated || v.Count != 1 {
		t.Fatalf("estado = %+v", v)
	}
	if len(f.life) != 1 || !strings.Contains(f.life[0], "sess-aaa") || strings.Contains(f.life[0], "sess-aaaa1111") {
		t.Fatalf("host-life = %v", f.life)
	}
	// ninguém olhando: continua hibernado
	f.run(c, 5*time.Minute, false, readyIdle)
	if len(f.typed) != 1 {
		t.Fatalf("digitou sem motivo: %v", f.typed)
	}
	// a pessoa abre o terminal: retoma com as opções originais
	f.viewed[7] = true
	f.run(c, 3*time.Second, false, readyIdle)
	if len(f.typed) != 2 || f.typed[1] != "7:claude --resume sess-aaaa1111 --dangerously-skip-permissions --model opus" {
		t.Fatalf("retomada = %v", f.typed)
	}
	if v := c.View(); v.Panes["7"].State != hibStWaking || !c.InputBlocked(7) {
		t.Fatalf("estado = %+v", v.Panes["7"])
	}
	f.sess[7] = "sess-aaaa1111"
	f.run(c, 20*time.Second, true, readyIdle)
	if v := c.View(); len(v.Panes) != 0 || c.InputBlocked(7) {
		t.Fatalf("devia ter voltado: %+v", v)
	}
	for _, l := range f.logs {
		if strings.Contains(l, "opus") || strings.Contains(l, "sess-aaaa1111") {
			t.Fatalf("log com conteúdo: %q", l)
		}
	}
}

func TestHibNaoVoltaAoShell(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 7*time.Minute, true, readyIdle)
	if len(f.typed) != 1 {
		t.Fatalf("digitou %v", f.typed)
	}
	// o Claude nunca sai
	f.run(c, 70*time.Second, true, readyIdle)
	v := c.View()
	if v.Panes["7"].State != hibStFailExit || c.InputBlocked(7) {
		t.Fatalf("estado = %+v", v.Panes["7"])
	}
	// não tenta de novo nem digita mais nada
	f.run(c, 30*time.Minute, true, readyIdle)
	if len(f.typed) != 1 {
		t.Fatalf("digitou de novo: %v", f.typed)
	}
	// a pessoa olha o terminal: o aviso some e o relógio recomeça
	f.viewed[7] = true
	f.run(c, 2*time.Second, true, readyIdle)
	if len(c.View().Panes) != 0 {
		t.Fatal("o aviso devia sumir com o terminal à vista")
	}
}

func TestHibRetomadaFalha(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	f.sess[7] = ""
	f.run(c, 20*time.Second, false, readyIdle)
	if c.View().Panes["7"].State != hibStHibernated {
		t.Fatal("devia hibernar")
	}
	f.queued = true // mensagem na fila acorda
	f.run(c, time.Second, false, readyIdle)
	if len(f.typed) != 2 {
		t.Fatalf("digitou %v", f.typed)
	}
	f.run(c, 95*time.Second, false, readyIdle)
	v := c.View().Panes["7"]
	if v.State != hibStFailWake || c.InputBlocked(7) || v.Note == "" {
		t.Fatalf("estado = %+v", v)
	}
	if len(f.typed) != 2 {
		t.Fatalf("não pode digitar mais nada no shell: %v", f.typed)
	}
	if err := c.Dismiss(7); err != nil || len(c.View().Panes) != 0 {
		t.Fatalf("dispensar: %v", err)
	}
}

func TestHibSessaoEmUsoNaoDigita(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	f.sess[7] = ""
	f.run(c, 20*time.Second, false, readyIdle)
	f.inUse = true
	f.ponte = true
	f.run(c, time.Second, false, readyIdle)
	if len(f.typed) != 1 || c.View().Panes["7"].State != hibStFailWake {
		t.Fatalf("digitou %v / %+v", f.typed, c.View().Panes["7"])
	}
}

func TestHibBloqueiosZeramORelogio(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 10
	c := f.coord()
	f.run(c, 9*time.Minute, true, readyIdle)
	// um relatório "rodando" recomeça a contagem
	f.run(c, 2*time.Second, true, hibReport{Pane: 7, Phase: "running"})
	f.run(c, 9*time.Minute, true, readyIdle)
	if len(f.typed) != 0 {
		t.Fatalf("o relógio não recomeçou: %v", f.typed)
	}
	f.run(c, 2*time.Minute, true, readyIdle)
	if len(f.typed) != 1 {
		t.Fatalf("devia hibernar: %v", f.typed)
	}
}

func TestHibTranscritoBloqueia(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	f.deep.TurnEnded = false
	c := f.coord()
	f.run(c, 10*time.Minute, true, readyIdle)
	if len(f.typed) != 0 {
		t.Fatal("turno aberto no transcrito não hiberna")
	}
	// e a conferência cara não roda a cada segundo
	if f.deepRuns > 6 {
		t.Fatalf("transcrito lido %d vezes", f.deepRuns)
	}
}

func TestHibNunca(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	c.SetNever(7, true)
	f.run(c, 10*time.Minute, true, readyIdle)
	if len(f.typed) != 0 {
		t.Fatal("terminal marcado não hiberna")
	}
	// a marca vale pela sessão mesmo noutro terminal
	f.panes[8] = hibPaneMeta{Kind: "pwsh"}
	f.sess[8] = "sess-aaaa1111"
	if v := c.View(); len(v.Never) != 1 || v.Never[0] != 7 {
		t.Fatalf("never = %v", v.Never)
	}
	c.SetNever(7, false)
	f.run(c, 6*time.Minute, true, readyIdle)
	if len(f.typed) != 1 {
		t.Fatalf("desmarcado devia hibernar: %v", f.typed)
	}
}

func TestHibLimitePorMinuto(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	for p := 1; p <= 4; p++ {
		f.panes[p] = hibPaneMeta{Kind: "pwsh"}
		f.sess[p] = fmt.Sprintf("sess-%04d0000", p)
	}
	c := f.coord()
	for f.now.Unix()%15 != 0 {
		f.now = f.now.Add(time.Second)
	}
	procs := func(alive map[int]bool) map[int]hibProc {
		m := map[int]hibProc{}
		for p := 1; p <= 4; p++ {
			if alive[p] {
				m[p] = idleProc()
			}
		}
		return m
	}
	alive := map[int]bool{1: true, 2: true, 3: true, 4: true}
	exits := map[time.Time]int{}
	for i := 0; i < 9*60; i++ {
		f.now = f.now.Add(time.Second)
		if f.now.Unix()%15 == 0 {
			c.ProcsReplace(procs(alive), f.now)
		}
		var reps []hibReport
		for p := range alive {
			if alive[p] {
				reps = append(reps, hibReport{Pane: p, Phase: "ready", Idle: true, Screen: true})
			}
		}
		c.Report(reps)
		before := len(f.typed)
		c.Tick()
		if len(f.typed) > before {
			exits[f.now] = len(f.typed)
			var p int
			fmt.Sscanf(f.typed[len(f.typed)-1], "%d:", &p)
			alive[p] = false
			f.sess[p] = ""
		}
	}
	if len(f.typed) != 4 {
		t.Fatalf("hibernou %d de 4: %v", len(f.typed), f.typed)
	}
	var times []time.Time
	for tm := range exits {
		times = append(times, tm)
	}
	for _, a := range times {
		n := 0
		for _, b := range times {
			if !b.Before(a) && b.Sub(a) < time.Minute {
				n++
			}
		}
		if n > hibPerMinute {
			t.Fatalf("%d hibernações no mesmo minuto", n)
		}
	}
}

func TestHibPersisteEHostNovo(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	f.sess[7] = ""
	f.run(c, 20*time.Second, false, readyIdle)
	// Studio reaberto: continua hibernado e acorda
	c2 := f.coord()
	if !c2.InputBlocked(7) {
		t.Fatal("o estado gravado devia voltar")
	}
	f.viewed[7] = true
	f.run(c2, 3*time.Second, false, readyIdle)
	if len(f.typed) != 2 {
		t.Fatalf("digitou %v", f.typed)
	}
	// host novo: descarta (os números dos terminais mudaram)
	f.host = "200@2"
	c3 := f.coord()
	c3.Tick()
	if c3.InputBlocked(7) || len(c3.View().Panes) != 0 {
		t.Fatal("estado de outro host não vale")
	}
}

func TestHibTerminalFechado(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	delete(f.panes, 7)
	f.run(c, 2*time.Second, false, readyIdle)
	if len(c.View().Panes) != 0 {
		t.Fatal("terminal fechado sai da lista")
	}
}

func TestHibFalhaAoDigitarExit(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	f.sendErr = errors.New("ponte caiu")
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	if c.InputBlocked(7) || len(c.View().Panes) != 0 {
		t.Fatal("sem digitar, nada muda")
	}
}

func TestHibDesligadoNaoFazNada(t *testing.T) {
	f := newHibFake()
	f.set.On = false
	c := f.coord()
	f.run(c, 2*time.Hour, true, readyIdle)
	if len(f.typed) != 0 || f.deepRuns != 0 {
		t.Fatal("desligado não olha nada")
	}
}

func TestHibSettingsNormalized(t *testing.T) {
	if (HibernateSettings{}).normalized().Minutes != 30 {
		t.Fatal("padrão 30 min")
	}
	if (HibernateSettings{Minutes: 2}).normalized().Minutes != 30 || (HibernateSettings{Minutes: 45}).normalized().Minutes != 45 {
		t.Fatal("faixa 5..1440")
	}
	st := &settingsStore{}
	st.load(t.TempDir())
	if st.hibernate().On {
		t.Fatal("desligado por padrão")
	}
}

// Uma espiada de 1 s (a janela lendo a tela) não acorda; 2 s à vista acordam.
func TestHibEspiadaNaoAcorda(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyIdle)
	f.sess[7] = ""
	f.run(c, 20*time.Second, false, readyIdle)
	f.viewed[7] = true
	f.run(c, time.Second, false, readyIdle)
	f.viewed[7] = false
	f.run(c, 10*time.Second, false, readyIdle)
	if len(f.typed) != 1 || c.View().Panes["7"].State != hibStHibernated {
		t.Fatalf("acordou com uma espiada: %v", f.typed)
	}
}
