package main

import (
	"strings"
	"testing"
	"time"
)

func idleTestIn(now time.Time) idleIn {
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	return idleIn{
		Now: now,
		Panes: []PaneLite{
			{ID: 1, Title: "shell velho", CWD: `C:\a`, Kind: "pwsh", KindLabel: "PowerShell"},
			{ID: 2, Title: "claude trabalhando", CWD: `C:\b`, Kind: "pwsh"},
			{ID: 3, Title: "claude parado", CWD: `C:\c`, Kind: "pwsh"},
			{ID: 4, Title: "wsl", CWD: "/home/x", Kind: "wsl"},
			{ID: 5, Title: "hibernado", CWD: `C:\e`, Kind: "pwsh"},
			{ID: 6, Title: "codex esperando", CWD: `C:\f`, Kind: "pwsh"},
			{ID: 7, Title: "sem leitura", CWD: `C:\g`, Kind: "cmd"},
		},
		Usage: map[int]PaneUsage{
			1: {Pane: 1, Procs: 3, Consoles: 1, Mem: 10 << 20},
			2: {Pane: 2, Procs: 12, Mem: 500 << 20, Agent: &paneAgentUse{Agent: "claude"}},
			3: {Pane: 3, Procs: 8, Consoles: 2, Mem: 400 << 20, Agent: &paneAgentUse{Agent: "claude"}},
			4: {Pane: 4, Procs: 2, Mem: 5 << 20},
			5: {Pane: 5, Procs: 1, Mem: 2 << 20},
			6: {Pane: 6, Procs: 4, Mem: 100 << 20, Agent: &paneAgentUse{Agent: "codex"}},
		},
		Quiet: map[int]paneQuietMark{
			1: {Last: now.Add(-5 * time.Hour), Exact: true},
			2: {Last: now, Exact: true},
			3: {Last: now.Add(-10 * time.Minute), Exact: true},
			4: {Last: now.Add(-30 * time.Minute)}, // o Studio só viu desde então
			6: {Last: now.Add(-time.Hour), Exact: true},
		},
		Phase: func(pane int) (string, int64) {
			switch pane {
			case 2:
				return "running", ms(time.Minute)
			case 3:
				return "ready", ms(2 * time.Hour)
			case 6:
				return "waiting", ms(45 * time.Minute)
			}
			return "", 0
		},
		Hib: func(pane int) (string, int64, bool) {
			if pane == 5 {
				return hibStHibernated, ms(3 * time.Hour), true
			}
			return "", 0, false
		},
		HibBlock: func(pane int) string {
			if pane == 3 {
				return ""
			}
			return "só o Claude hiberna"
		},
	}
}

func TestIdlePanesOrdemEEstados(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	list := buildIdlePanes(idleTestIn(now))
	var order []int
	for _, p := range list {
		order = append(order, p.Pane)
	}
	// parado há mais tempo primeiro (5 h, 3 h, 2 h, 45 min, 30 min), depois quem
	// não se sabe desde quando, e o agente trabalhando no fim
	want := []int{1, 5, 3, 6, 4, 7, 2}
	if len(order) != len(want) {
		t.Fatalf("ordem %v, queria %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("ordem %v, queria %v", order, want)
		}
	}
	by := map[int]IdlePane{}
	for _, p := range list {
		by[p.Pane] = p
	}
	checks := []struct {
		pane        int
		state, what string
	}{
		{1, idleStParado, "PowerShell"},
		{2, idleStTrabalhando, "Claude"},
		{3, idleStParado, "Claude"},
		{4, idleStParado, "WSL"},
		{5, idleStHibernado, "shell"},
		{6, idleStEsperando, "Codex"},
		{7, idleStParado, "shell"},
	}
	for _, c := range checks {
		if by[c.pane].State != c.state || by[c.pane].What != c.what {
			t.Errorf("terminal %d: %s/%s, queria %s/%s", c.pane, by[c.pane].State, by[c.pane].What, c.state, c.what)
		}
	}
	if !by[3].Hibernate || by[3].HibWhy != "" {
		t.Errorf("o Claude parado pode hibernar: %+v", by[3])
	}
	if by[6].Hibernate || by[6].HibWhy == "" {
		t.Errorf("o Codex não hiberna e diz por quê: %+v", by[6])
	}
	if by[1].Hibernate || by[1].HibWhy != "" {
		t.Errorf("shell sem agente não tem hibernar: %+v", by[1])
	}
	if !by[4].AtLeast || by[1].AtLeast {
		t.Errorf("at_least: wsl %v, shell %v", by[4].AtLeast, by[1].AtLeast)
	}
	if by[3].Procs != 8 || by[3].Consoles != 2 || by[3].Mem != 400<<20 {
		t.Errorf("contagem do terminal 3: %+v", by[3])
	}
	if by[7].Since != 0 || by[7].Procs != 0 {
		t.Errorf("terminal sem leitura: %+v", by[7])
	}
}

func TestIdlePanesAgenteSemFase(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	in := idleTestIn(now)
	in.Phase = nil
	by := map[int]IdlePane{}
	for _, p := range buildIdlePanes(in) {
		by[p.Pane] = p
	}
	// sem a fase, a CPU decide: gastou agora = trabalhando; parado há 10 min = parado
	if by[2].State != idleStTrabalhando {
		t.Errorf("terminal 2: %s", by[2].State)
	}
	if by[3].State != idleStParado || by[3].Since != now.Add(-10*time.Minute).UnixMilli() {
		t.Errorf("terminal 3: %+v", by[3])
	}
}

func TestPaneQuietNote(t *testing.T) {
	q := &paneQuietTracker{m: map[int]paneQuietMark{}}
	t0 := time.Unix(1_800_000_000, 0)
	q.note(map[int]PaneUsage{1: {CPU: 0}, 2: {CPU: 50}}, t0)
	q.note(map[int]PaneUsage{1: {CPU: 0.5}, 2: {CPU: 0}}, t0.Add(15*time.Second))
	m := q.all()
	if m[1].Last != t0 || m[1].Exact {
		t.Errorf("shell parado desde que o Studio viu: %+v", m[1])
	}
	if m[2].Last != t0 || !m[2].Exact {
		t.Errorf("última atividade: %+v", m[2])
	}
	q.note(map[int]PaneUsage{2: {CPU: 10}}, t0.Add(30*time.Second))
	m = q.all()
	if _, ok := m[1]; ok {
		t.Error("terminal fechado sai da lista")
	}
	if m[2].Last != t0.Add(30*time.Second) {
		t.Errorf("atividade nova: %+v", m[2])
	}
}

func TestProcsAlertFicaAteBaixar(t *testing.T) {
	w := &procCountWatch{}
	now := time.Unix(1_000_000, 0)
	many := make([]apNode, 660)
	title, text, ok := w.check(many, now, nil, nil)
	if !ok || title != "Risco de travar: processos demais" {
		t.Fatalf("urgente: %q", title)
	}
	a := w.alertView()
	if a == nil || !a.Urgent || a.Text != text || a.Title != title {
		t.Fatalf("o sino guarda o aviso: %+v", a)
	}
	if p, c, _ := w.counts(); p != 660 || c != 0 {
		t.Fatalf("contagem: %d %d", p, c)
	}
	// ainda alto, sem aviso novo (30 min): o sino continua
	if _, _, ok := w.check(many, now.Add(time.Minute), nil, nil); ok || w.alertView() == nil {
		t.Fatal("o sino fica enquanto a contagem está alta")
	}
	w.dismiss()
	if w.alertView() != nil {
		t.Fatal("dispensar tira o aviso")
	}
	if _, _, ok := w.check(many, now.Add(31*time.Minute), nil, nil); !ok || w.alertView() == nil {
		t.Fatal("o próximo aviso volta ao sino")
	}
	w.check(make([]apNode, 300), now.Add(32*time.Minute), nil, nil)
	if w.alertView() != nil {
		t.Fatal("a contagem baixou: o sino some")
	}
}

func TestHibernateNowManual(t *testing.T) {
	f := newHibFake()
	f.set.On = false // à mão vale com a opção desligada
	f.screens = map[int]string{7: hibIdleScreen}
	c := f.coord()
	if why := c.ManualBlock(7, "ready"); !strings.Contains(why, "sem agente") {
		t.Fatalf("sem leitura de processos: %q", why)
	}
	c.ProcsReplace(map[int]hibProc{7: idleProc()}, f.now)
	if why := c.ManualBlock(7, "running"); why != "trabalhando" {
		t.Fatalf("trabalhando: %q", why)
	}
	if why := c.ManualBlock(7, ""); why == "" {
		t.Fatal("fase desconhecida não hiberna")
	}
	f.viewed[7] = true
	if err := c.HibernateNow(7, "ready"); err == nil || !strings.Contains(err.Error(), "na tela") {
		t.Fatalf("na tela: %v", err)
	}
	f.viewed[7] = false
	f.screens[7] = strings.Replace(hibIdleScreen, "> ", "> texto pela metade", 1)
	if err := c.HibernateNow(7, "ready"); err == nil || len(f.typed) != 0 {
		t.Fatalf("texto na caixa: não digita (%v, %v)", err, f.typed)
	}
	f.screens[7] = hibIdleScreen
	if err := c.HibernateNow(7, "ready"); err != nil {
		t.Fatalf("hibernar: %v", err)
	}
	if len(f.typed) != 1 || f.typed[0] != "7:/exit" {
		t.Fatalf("digitou %v", f.typed)
	}
	if st, _, ok := c.EntryOf(7, ""); !ok || st != hibStExiting {
		t.Fatalf("estado %q", st)
	}
	if err := c.HibernateNow(7, "ready"); err == nil {
		t.Fatal("já hibernando: não digita de novo")
	}
	// volta ao shell e acorda ao abrir o terminal, como a automática
	f.now = f.now.Add(16 * time.Second)
	f.sess[7] = ""
	c.ProcsReplace(map[int]hibProc{}, f.now)
	c.Tick()
	if st, _, _ := c.EntryOf(7, ""); st != hibStHibernated {
		t.Fatalf("hibernado: %q", st)
	}
	f.viewed[7] = true
	c.Tick()
	c.Tick()
	if st, _, _ := c.EntryOf(7, ""); st != hibStWaking {
		t.Fatalf("acorda ao abrir: %q", st)
	}
}
