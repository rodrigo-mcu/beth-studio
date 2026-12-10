package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// Paridade com o frontend (tests/hibernate.test.ts lê o mesmo arquivo): o texto da
// ponte (com cores) passa pelo mesmo corte e pelo mesmo critério de "parado".
func TestHibScreenIdleParidade(t *testing.T) {
	b, err := os.ReadFile("frontend/tests/fixtures/hib_screens.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Screen string `json:"screen"`
		Idle   bool   `json:"idle"`
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatalf("poucos casos: %d", len(cases))
	}
	for _, c := range cases {
		if got := hibScreenIdle(hibScreenPlain(c.Screen)); got != c.Idle {
			t.Errorf("%s: idle=%v, esperava %v", c.Name, got, c.Idle)
		}
	}
}

func TestHibClaudeInputText(t *testing.T) {
	rule := strings.Repeat("─", 60)
	text, _, ok := hibClaudeInput(strings.Join([]string{"ok", rule, "> me explica isso", rule, "  ? for shortcuts"}, "\n"))
	if !ok || text != "me explica isso" {
		t.Fatalf("texto = %q ok=%v", text, ok)
	}
	if _, _, ok := hibClaudeInput("texto\n> citação\nmais"); ok {
		t.Fatal("citação sem borda não é a caixa")
	}
}

// --- coordenador: tela lida pelo Studio ---------------------------------------

const hibIdleScreen = "● pronto\n────────────────────────────\n> \n────────────────────────────\n  ? for shortcuts"
const hibBusyScreen = "● pronto\n────────────────────────────\n> \n────────────────────────────\n  1 background task · ? for help"

// a janela não tem a tela (terminal fora dos observados)
var readyNoScreen = hibReport{Pane: 7, Phase: "ready"}

func (f *hibFake) readerOn() {
	f.screens = map[int]string{7: hibIdleScreen}
}

func TestHibTelaLidaPeloStudio(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 10
	f.readerOn()
	c := f.coord()
	f.run(c, 9*time.Minute, true, readyNoScreen)
	if len(f.typed) != 0 {
		t.Fatalf("hibernou antes do prazo: %v", f.typed)
	}
	// leituras espaçadas (no máximo uma a cada hibScreenPaneGap por terminal)
	if n := len(f.reads); n < 1 || n > 3 {
		t.Fatalf("leituras = %d (%v)", n, f.reads)
	}
	before := len(f.reads)
	f.run(c, 3*time.Minute, true, readyNoScreen)
	if len(f.typed) != 1 || f.typed[0] != "7:/exit" {
		t.Fatalf("devia hibernar contando com leituras espaçadas: %v logs=%v", f.typed, f.logs)
	}
	// antes de digitar, uma leitura na hora
	if len(f.reads) == before || f.readAt[len(f.readAt)-1].Before(f.now.Add(-hibReportFresh)) {
		t.Fatalf("sem leitura final recente: %v", f.readAt)
	}
}

func TestHibSemLeitorNaoHiberna(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 5
	c := f.coord() // sem readScreens
	f.run(c, 20*time.Minute, true, readyNoScreen)
	if len(f.typed) != 0 {
		t.Fatalf("sem tela não hiberna: %v", f.typed)
	}
	if got := c.View().Blocks[hibWhyNoScreen]; got != 1 {
		t.Fatalf("bloqueios = %v", c.View().Blocks)
	}
}

func TestHibTelaOcupadaZeraORelogio(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 10
	f.readerOn()
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyNoScreen)
	f.screens[7] = hibBusyScreen
	f.run(c, 6*time.Minute, true, readyNoScreen) // a releitura (5 min) mostra ocupado
	if len(f.typed) != 0 {
		t.Fatalf("hibernou com a tela ocupada: %v", f.typed)
	}
	if got := c.View().Blocks[hibWhyScreenBusy]; got != 1 {
		t.Fatalf("bloqueios = %v", c.View().Blocks)
	}
	f.screens[7] = hibIdleScreen
	// volta a ficar parado: o relógio recomeça na leitura seguinte (até 5 min) + 10 min
	f.run(c, 9*time.Minute, true, readyNoScreen)
	if len(f.typed) != 0 {
		t.Fatalf("o relógio não recomeçou: %v", f.typed)
	}
	f.run(c, 8*time.Minute, true, readyNoScreen)
	if len(f.typed) != 1 {
		t.Fatalf("devia hibernar: %v", f.typed)
	}
}

func TestHibLeituraFinalOcupadaNaoDigita(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 7 // leituras em 15 s e 5m15s; o prazo vence em ~7m16s
	f.readerOn()
	c := f.coord()
	f.run(c, 6*time.Minute, true, readyNoScreen)
	if len(f.typed) != 0 || len(f.reads) != 2 {
		t.Fatalf("cedo demais: %v / leituras %d", f.typed, len(f.reads))
	}
	// alguém digitou na caixa entre as leituras; só a leitura final vê
	f.screens[7] = strings.Replace(hibIdleScreen, "> ", "> texto pela metade", 1)
	f.run(c, 3*time.Minute, true, readyNoScreen)
	if len(f.typed) != 0 {
		t.Fatalf("a leitura final devia segurar: %v", f.typed)
	}
	if len(f.reads) != 3 {
		t.Fatalf("esperava a leitura final (3 leituras): %v em %v", f.reads, f.readAt)
	}
}

func TestHibOutraTravaApagaALeitura(t *testing.T) {
	f := newHibFake()
	f.set.Minutes = 10
	f.readerOn()
	c := f.coord()
	f.run(c, 2*time.Minute, true, readyNoScreen)
	// o título mostra o spinner: outra trava; a leitura antiga não vale mais
	f.run(c, 3*time.Second, true, hibReport{Pane: 7, Phase: "running"})
	n := len(f.reads)
	f.run(c, 2*time.Minute+50*time.Second, true, readyNoScreen) // ~4m53s
	if len(f.reads) != n {
		t.Fatalf("releu antes do intervalo por terminal: %d -> %d", n, len(f.reads))
	}
	if got := c.View().Blocks[hibWhyNoScreen]; got != 1 {
		t.Fatalf("a leitura antiga devia ter caído: %v", c.View().Blocks)
	}
	f.run(c, 40*time.Second, true, readyNoScreen)
	if len(f.reads) != n+1 {
		t.Fatalf("devia ler de novo depois do intervalo: %d -> %d", n, len(f.reads))
	}
}

// Muitos terminais sem tela: no máximo hibScreenBatch por leitura e uma leitura a cada
// hibScreenGap.
func TestHibLeiturasLimitadas(t *testing.T) {
	f := newHibFake()
	f.readerOn()
	f.panes = map[int]hibPaneMeta{}
	procs := map[int]hibProc{}
	var reps []hibReport
	for p := 1; p <= 20; p++ {
		f.panes[p] = hibPaneMeta{Kind: "pwsh"}
		f.sess[p] = "sess-" + strings.Repeat("x", p)
		pr := idleProc()
		procs[p] = pr
		reps = append(reps, hibReport{Pane: p, Phase: "ready"})
		f.screens[p] = hibIdleScreen
	}
	c := f.coord()
	var calls []time.Time
	for i := 0; i < 120; i++ {
		f.now = f.now.Add(time.Second)
		if f.now.Unix()%15 == 0 || i == 0 {
			c.ProcsReplace(procs, f.now)
		}
		c.Report(reps)
		n := len(f.reads)
		c.Tick()
		if len(f.reads) > n {
			calls = append(calls, f.now)
			if got := len(f.reads[len(f.reads)-1]); got > hibScreenBatch {
				t.Fatalf("lote de %d", got)
			}
		}
	}
	if len(calls) < 2 {
		t.Fatalf("leituras = %v", calls)
	}
	for i := 1; i < len(calls); i++ {
		if calls[i].Sub(calls[i-1]) < hibScreenGap {
			t.Fatalf("leituras perto demais: %v", calls)
		}
	}
	total := 0
	for _, r := range f.reads {
		total += len(r)
	}
	if total != 20 {
		t.Fatalf("em 2 min devia ler os 20 uma vez só: %d", total)
	}
}

// O resumo distingue "sem leitura de tela" de "tela mostra ocupado" e conta as leituras.
func TestHibResumoLeituraDeTela(t *testing.T) {
	f := newHibFake()
	f.readerOn()
	f.screens[7] = hibBusyScreen
	c := f.coord()
	f.run(c, 2*time.Minute, true, readyNoScreen)
	line := c.summaryLocked(f.now, f.panes).line()
	if !strings.Contains(line, "tela mostra ocupado=1") || !strings.Contains(line, "leituras_tela=1") {
		t.Fatalf("linha = %q", line)
	}
	if strings.Contains(line, "background") {
		t.Fatalf("texto da tela no log: %q", line)
	}
}
