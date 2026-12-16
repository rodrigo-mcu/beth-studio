package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	sidOld = "c4f4841b-1edc-4049-9083-ff37b1f36937"
	sidNew = "630de3c9-4762-4226-af10-72ddbebd0e22"
	sidAlt = "0e0e37f2-749b-4988-b3af-96f89ae33cdf"
)

// boxScreen: um Claude parado, com a caixa de entrada mostrando text.
func boxScreen(text string) string {
	line := strings.Repeat("─", 60)
	return "● Pronto.\n\n" + line + "\n❯ " + text + "\n" + line + "\n  ? for shortcuts\n"
}

func TestBoxScreenIsIdle(t *testing.T) {
	if !hibScreenIdle(boxScreen("")) || claudeMenuDetect(boxScreen("")) != nil {
		t.Fatal("a caixa vazia de teste não parece um Claude parado")
	}
	if hibScreenIdle(boxScreen("oi")) {
		t.Fatal("com texto digitado não está parado")
	}
}

// Os nomes que o Claude dá sozinho a uma cópia (vistos em 2026-12-15) não contam como
// nome dado pela pessoa.
func TestAutoBranchTitle(t *testing.T) {
	for _, s := range []string{
		"pode fazer a o conversa longa roda em segundo plano somente com o comando fazer aqui no windows e no (Branch)",
		"olha essa mensagem do leandro via cardea (Branch 2)",
		"Branched session (Branch)",
		"Status ? (Branch)",
	} {
		if !autoBranchTitle(s) {
			t.Errorf("não reconheceu %q", s)
		}
	}
	for _, s := range []string{"BETH-STUDIO", "Branch de testes", "ERP"} {
		if autoBranchTitle(s) {
			t.Errorf("%q tomado por automático", s)
		}
	}
	if got := cleanSessionName("✳ BETH-STUDIO"); got != "BETH-STUDIO" {
		t.Fatalf("símbolo do título: %q", got)
	}
	if got := cleanSessionName("◐  MOBI   SERVER\n"); got != "MOBI SERVER" {
		t.Fatalf("espaços: %q", got)
	}
}

// O .jsonl de uma cópia: custom-title "(Branch)" é do agente; o /rename depois vale.
func TestClaudeTitleBranchIsAuto(t *testing.T) {
	branch := `{"type":"custom-title","customTitle":"pode fazer (Branch)","sessionId":"x"}` + "\n" +
		`{"type":"agent-name","agentName":"pode fazer (Branch)","sessionId":"x"}` + "\n"
	if got := claudeTitleFrom([]byte(branch)); got.Source != "ai" || got.Title != "pode fazer (Branch)" {
		t.Fatalf("cópia: %+v", got)
	}
	renamed := branch + `{"type":"custom-title","customTitle":"BETH-STUDIO","sessionId":"x"}` + "\n"
	if got := claudeTitleFrom([]byte(renamed)); got.Source != "user" || got.Title != "BETH-STUDIO" {
		t.Fatalf("depois do /rename: %+v", got)
	}
}

func newTestNameStore(t *testing.T) (*sessionNameStore, *[]string) {
	t.Helper()
	logs := &[]string{}
	return &sessionNameStore{
		dir:  t.TempDir(),
		now:  func() time.Time { return time.Unix(1_800_000_000, 0) },
		logf: func(f string, a ...any) { *logs = append(*logs, fmt.Sprintf(f, a...)) },
	}, logs
}

// A cópia para outra conta no Claude aberto: a sessão nova do mesmo terminal herda o
// nome, o terminal fica marcado até o nome voltar, e o nome sobrevive a reabrir.
func TestSessionNamesInheritOnCopy(t *testing.T) {
	s, logs := newTestNameStore(t)
	if lost := s.Observe(map[int]paneNameSeen{5: {Session: sidOld, Title: "BETH-STUDIO", Source: "user"}}); len(lost) != 0 {
		t.Fatalf("perdido sem motivo: %v", lost)
	}
	lost := s.Observe(map[int]paneNameSeen{5: {Session: sidNew, Title: "pode fazer a o conversa longa (Branch)", Source: "ai"}})
	if lost[5] != "BETH-STUDIO" || s.Name(sidNew) != "BETH-STUDIO" {
		t.Fatalf("não herdou: %v %q", lost, s.Name(sidNew))
	}
	if len(*logs) == 0 || !strings.Contains((*logs)[0], "NOME sessao herdada pane=5 de=c4f4841b para=630de3c9") {
		t.Fatalf("log: %q", *logs)
	}
	// a pessoa (ou o Studio) deu /rename: o terminal sai da marcação
	if lost := s.Observe(map[int]paneNameSeen{5: {Session: sidNew, Title: "BETH-STUDIO", Source: "user"}}); len(lost) != 0 {
		t.Fatalf("continua perdido: %v", lost)
	}
	// outro processo (Studio reiniciado) lê o arquivo
	again := &sessionNameStore{dir: s.dir}
	if again.Name(sidOld) != "BETH-STUDIO" || again.Name(sidNew) != "BETH-STUDIO" {
		t.Fatalf("arquivo: %q %q", again.Name(sidOld), again.Name(sidNew))
	}
	if _, err := os.Stat(filepath.Join(s.dir, sessionNamesFile)); err != nil {
		t.Fatal(err)
	}
}

// Sessão nova sem cara de cópia (a pessoa saiu e abriu outro claude) não herda; e um
// /rename para outro nome troca o lembrado.
func TestSessionNamesNoInheritForNewSession(t *testing.T) {
	s, _ := newTestNameStore(t)
	s.Observe(map[int]paneNameSeen{5: {Session: sidOld, Title: "BETH-STUDIO", Source: "user"}})
	lost := s.Observe(map[int]paneNameSeen{5: {Session: sidAlt, Title: "Ajustar o instalador", Source: "ai"}})
	if len(lost) != 0 || s.Name(sidAlt) != "" {
		t.Fatalf("herdou sem ser cópia: %v %q", lost, s.Name(sidAlt))
	}
	s.Observe(map[int]paneNameSeen{5: {Session: sidOld, Title: "BETH-STUDIO-2", Source: "user"}})
	if s.Name(sidOld) != "BETH-STUDIO-2" {
		t.Fatalf("/rename não trocou: %q", s.Name(sidOld))
	}
	// o nome automático nunca é gravado
	s.Remember(1, sidAlt, "x (Branch)", "studio")
	if s.Name(sidAlt) != "" {
		t.Fatal("gravou o nome automático")
	}
}

func TestWithSessionName(t *testing.T) {
	prev := sessionNames
	t.Cleanup(func() { sessionNames = prev })
	sessionNames, _ = newTestNameStore(t)
	sessionNames.Remember(-1, sidOld, "BETH-STUDIO", "rename")
	sessionNames.Remember(-1, sidAlt, "Rodrigo's $HOME", "rename")
	cases := []struct{ cmd, kind, sid, want string }{
		{"claude-sem-mouse --resume " + sidOld, "pwsh", sidOld, "claude-sem-mouse --resume " + sidOld + " --name 'BETH-STUDIO'"},
		{"claude --resume " + sidOld, "wsl", sidOld, "claude --resume " + sidOld + " --name 'BETH-STUDIO'"},
		{"claude --resume " + sidOld, "cmd", sidOld, "claude --resume " + sidOld + ` --name "BETH-STUDIO"`},
		{"claude --resume " + sidOld + " --name X", "wsl", sidOld, "claude --resume " + sidOld + " --name X"},
		{"codex resume " + sidOld, "wsl", sidOld, "codex resume " + sidOld},
		{"claude --resume " + sidAlt, "wsl", sidAlt, "claude --resume " + sidAlt}, // nome inseguro: sem --name
		{"claude --resume " + sidNew, "wsl", sidNew, "claude --resume " + sidNew}, // sem nome lembrado
	}
	for _, c := range cases {
		if got := withSessionName(c.cmd, c.kind, c.sid); got != c.want {
			t.Errorf("%q (%s): %q, queria %q", c.cmd, c.kind, got, c.want)
		}
	}
}

// typeRename: só digita com a caixa vazia e o Claude parado; confere antes do Enter.
func TestTypeRename(t *testing.T) {
	run := func(screen *string, echo bool) ([]string, error) {
		var keys []string
		err := typeRename(
			func() (string, bool) { return *screen, true },
			func(k string) error {
				keys = append(keys, k)
				if echo && k != "\r" {
					*screen = boxScreen(k)
				}
				return nil
			},
			func(time.Duration) {}, 0, "✳ BETH-STUDIO")
		return keys, err
	}
	sc := boxScreen("")
	keys, err := run(&sc, true)
	if err != nil || !reflect.DeepEqual(keys, []string{"/rename BETH-STUDIO", "\r"}) {
		t.Fatalf("caixa vazia: %v %q", err, keys)
	}
	sc = boxScreen("texto da pessoa")
	if keys, err := run(&sc, true); err != errRenameBusy || len(keys) != 0 {
		t.Fatalf("com texto: %v %q", err, keys)
	}
	sc = "● Lendo arquivos… (esc to interrupt)\n" + boxScreen("")
	if keys, err := run(&sc, true); err != errRenameBusy || len(keys) != 0 {
		t.Fatalf("trabalhando: %v %q", err, keys)
	}
	// a caixa não mostrou o comando: sem Enter
	sc = boxScreen("")
	if keys, err := run(&sc, false); err == nil || len(keys) != 1 {
		t.Fatalf("sem eco: %v %q", err, keys)
	}
}

// Depois da cópia num terminal que o Studio retomou, o nome volta por /rename.
func TestAccountCopyReappliesName(t *testing.T) {
	one, two, idle := accountFixtures(t)
	names := map[string]string{sidOld: "BETH-STUDIO"}
	settle := int(accountRenameSettle/accountCopyPoll) + 2

	// opção ligada: o Studio copia e depois renomeia
	f := &acctTerm{one: one, two: two, idle: idle, stage: 1, sel: 2, box: true}
	h := newAcctHarness(map[int]*acctTerm{5: f})
	h.w.d.nameOf = func(sid string) string { return names[sid] }
	h.w.Watch(5, "retomar", sidOld)
	h.ticks(3 + settle)
	if f.stage != 3 || !reflect.DeepEqual(f.renamed, []string{"BETH-STUDIO"}) || len(h.w.panes) != 0 {
		t.Fatalf("ligada: tela %d, renomeado %q, teclas %q, %d em observação", f.stage, f.renamed, f.keys, len(h.w.panes))
	}
	if !strings.Contains(strings.Join(h.logs, "\n"), "NOME reaplicar pane=5 origem=retomar resultado=ok") {
		t.Fatalf("log: %q", h.logs)
	}

	// opção desligada: o Studio não escolhe nada; a pessoa responde; o nome volta
	g := &acctTerm{one: one, two: two, idle: idle, stage: 1, sel: 0, box: true}
	h2 := newAcctHarness(map[int]*acctTerm{5: g})
	h2.on = false
	h2.w.d.nameOf = func(sid string) string { return names[sid] }
	h2.w.Watch(5, "retomar", sidOld)
	h2.ticks(3)
	if len(g.keys) != 0 {
		t.Fatalf("desligada: teclou %q", g.keys)
	}
	g.stage = 3 // a pessoa escolheu "Copy to …" e "Continue"
	h2.ticks(settle)
	if !reflect.DeepEqual(g.keys, []string{"/rename BETH-STUDIO", "\r"}) {
		t.Fatalf("desligada, depois da pessoa: %q", g.keys)
	}

	// texto da pessoa na caixa: não digita, continua esperando
	b := &acctTerm{one: one, two: two, idle: idle, stage: 2, sel: 0, box: true}
	h3 := newAcctHarness(map[int]*acctTerm{5: b})
	h3.w.d.nameOf = func(sid string) string { return names[sid] }
	h3.w.Watch(5, "retomar", sidOld)
	h3.ticks(1)
	b.typed = "estou escrevendo"
	b.keys = nil
	h3.ticks(settle + 2)
	if len(b.keys) != 0 || len(h3.w.panes) != 1 {
		t.Fatalf("ocupado: teclas %q, %d em observação", b.keys, len(h3.w.panes))
	}

	// o título já mostra o nome: nada a digitar
	c := &acctTerm{one: one, two: two, idle: idle, stage: 2, sel: 0, box: true}
	h4 := newAcctHarness(map[int]*acctTerm{5: c})
	h4.w.d.nameOf = func(sid string) string { return names[sid] }
	h4.w.d.title = func(int) string { return "✳ BETH-STUDIO" }
	h4.w.Watch(5, "retomar", sidOld)
	h4.ticks(1 + settle)
	if !reflect.DeepEqual(c.keys, []string{"\r"}) || len(h4.w.panes) != 0 {
		t.Fatalf("já com o nome: %q", c.keys)
	}

	// sem tela de conta: a retomada guardou o nome (--name); nada é digitado
	d := &acctTerm{one: one, two: two, idle: idle, stage: 3, box: true}
	h5 := newAcctHarness(map[int]*acctTerm{5: d})
	h5.w.d.nameOf = func(sid string) string { return names[sid] }
	h5.w.Watch(5, "retomar", sidOld)
	h5.ticks(int(accountCopyIdle/accountCopyPoll) + 2)
	if len(d.keys) != 0 || len(h5.w.panes) != 0 {
		t.Fatalf("sem cópia: %q, %d em observação", d.keys, len(h5.w.panes))
	}
}
