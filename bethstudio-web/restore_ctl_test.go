package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- WSL desligado / travado, sem tocar no WSL de verdade (runner falso) ----

// WSL desligado: a distro nem aparece em `wsl -l --running`. Caiu.
func TestWSLCrashedWhenDistroStopped(t *testing.T) {
	calls := 0
	run := func(_ context.Context, _ time.Duration, name string, args ...string) ([]byte, error) {
		calls++
		key := name + " " + strings.Join(args, " ")
		if strings.HasPrefix(key, "wsl.exe -l --running -q") {
			return []byte(""), nil
		}
		t.Fatalf("com a distro parada não pode rodar nada nela (ligaria a distro): %s", key)
		return nil, nil
	}
	if !newWSLGate(run).Crashed(context.Background(), "Debian") {
		t.Fatal("a distro parada caiu")
	}
	if calls != 1 {
		t.Fatalf("só a lista das distros rodando: %d chamadas", calls)
	}
}

// ---- a queda guarda a receita em quedas-wsl/ e pergunta de novo depois de outra restauração ----

func TestWSLCrashSavesQuedaFileAndPendingCopy(t *testing.T) {
	h, c, asked := wslLostHarness(true)
	dir := t.TempDir()
	var savedPath string
	c.d.saveQueda = func(distro string, f specsFile) string {
		savedPath = saveQuedaFile(dir, distro, f, time.Date(2026, 12, 15, 6, 48, 41, 0, time.Local))
		return savedPath
	}
	h.built = append([]paneSpec(nil), h.file.Specs...)
	c.onList([]byte(listWSL3))
	c.waitIdle()
	c.onList([]byte(listWSLGone))
	c.waitIdle()
	if len(*asked) != 1 {
		t.Fatalf("devia perguntar: %v", *asked)
	}
	if savedPath == "" {
		t.Fatal("a receita da queda devia ir para quedas-wsl/")
	}
	f, ok := loadSpecs(savedPath)
	if !ok || len(f.Specs) != 2 {
		t.Fatalf("a receita guardada devia ter os 2 terminais WSL: %+v", f)
	}
	if distro, n := c.pendingWSL(); distro != "Debian" || n != 2 {
		t.Fatalf("pendente: %s %d", distro, n)
	}
	names := quedaFiles(dir)
	if len(names) != 1 || quedaLabel(names[0]) != "Queda do WSL debian em 15/12 06:48" {
		t.Fatalf("arquivos/rótulo: %v %q", names, quedaLabel(names[0]))
	}
	// a página de início e o comando enxergam a queda como lista
	found := false
	for _, s := range listSources(dir) {
		if strings.HasPrefix(s.id, "queda:") && len(s.file.Specs) == 2 {
			found = true
		}
	}
	if !found {
		t.Fatal("listSources devia trazer a queda")
	}
	// reabrir recria só os WSL, mantendo o layout dos outros (KeepLayout)
	if !c.reopenWSLOpt(true) {
		t.Fatal("reabrir devia começar")
	}
	c.waitIdle()
	if len(h.started) != 1 || !h.started[0].KeepLayout || !h.started[0].Retomar || len(h.started[0].Specs) != 2 {
		t.Fatalf("reabrir: %+v", h.started)
	}
	if _, n := c.pendingWSL(); n != 0 {
		t.Fatal("depois de reabrir não há pendente")
	}
}

func TestQuedaFilesKeepNewest(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	f := specsFile{HostID: "h", Specs: []paneSpec{{PaneID: 1, Kind: "wsl"}}}
	for i := 0; i < quedasKeep+3; i++ {
		saveQuedaFile(dir, "Debian", f, base.Add(time.Duration(i)*time.Hour))
	}
	names := quedaFiles(dir)
	if len(names) != quedasKeep {
		t.Fatalf("devia guardar %d, tem %d", quedasKeep, len(names))
	}
	if !strings.Contains(names[0], base.Add(time.Duration(quedasKeep+2)*time.Hour).Format("20060102-150405")) {
		t.Fatalf("a mais nova primeiro: %v", names[0])
	}
}

func TestWSLDownText(t *testing.T) {
	title, text := wslDownText("Debian", 35)
	if title != "O WSL Debian caiu: 35 terminais fecharam" || !strings.HasPrefix(text, "Restaurar?") {
		t.Fatalf("%q %q", title, text)
	}
	if title, _ := wslDownText("Debian", 1); title != "O WSL Debian caiu: 1 terminal fechou" {
		t.Fatal(title)
	}
}

// ---- nomes: a receita guarda, a recriação leva, o comando reaplica ----

func TestAttachPaneNamesAndTab(t *testing.T) {
	names := map[string]*PaneName{"5": {Name: "ERP"}, "6": {Name: "VELHO", GoneSince: "2026-12-01T00:00:00Z"}}
	l := &WebLayout{Tabs: []LayoutTab{{ID: "a", Name: "Servidores", Root: &LayoutNode{Type: "leaf", Pane: 5}}}}
	got := attachPaneNames([]paneSpec{{PaneID: 5}, {PaneID: 6}}, names, l)
	if got[0].Name != "ERP" || got[0].Tab != "Servidores" || got[1].Name != "" {
		t.Fatalf("%+v", got)
	}
}

func TestCarryIdentityMovesNameLookAndLeaf(t *testing.T) {
	s := &webSettings{
		PaneNames: map[string]*PaneName{
			"77": {Name: "CONCORRENTES", HostID: "h1", GoneSince: "2026-12-15T06:50:10Z"},
			"90": {Name: "DE OUTRO HOST", HostID: "h9"},
		},
		Panes: map[string]*PaneAppearance{"77": {HostID: "h1"}},
		Layout: &WebLayout{Tabs: []LayoutTab{{ID: "t", Name: "Pesquisa", Root: &LayoutNode{Type: "split", Children: []*LayoutNode{
			{Type: "leaf", Pane: 77, HostID: "h1", Gone: true},
			{Type: "leaf", Pane: 3, HostID: "h1"},
		}}}}},
	}
	m := map[int]int{77: 121, 90: 122, 111: 123}
	got := carryIdentityLocked(s, "h1", "h1", m, map[int]string{111: "INTEROP-JURIDICO"}, false, time.Now())
	if got.Names != 2 || got.Looks != 1 || got.Leaves != 1 {
		t.Fatalf("carry: %+v", got)
	}
	if n := s.PaneNames["121"]; n == nil || n.Name != "CONCORRENTES" || n.GoneSince != "" {
		t.Fatalf("nome não passou: %+v", n)
	}
	if s.PaneNames["77"] != nil {
		t.Fatal("o nome antigo devia sair")
	}
	if s.PaneNames["122"] != nil || s.PaneNames["90"] == nil {
		t.Fatal("nome de outro host não pode ser herdado")
	}
	if n := s.PaneNames["123"]; n == nil || n.Name != "INTEROP-JURIDICO" {
		t.Fatalf("o nome da receita devia valer: %+v", n)
	}
	leaf := s.Layout.Tabs[0].Root.Children[0]
	if leaf.Pane != 121 || leaf.Gone {
		t.Fatalf("a folha devia voltar a mostrar o terminal novo: %+v", leaf)
	}
	// de novo: nada muda (não duplica, não troca nome que já existe)
	s.PaneNames["123"].Name = "ESCOLHIDO DEPOIS"
	if again := carryIdentityLocked(s, "h1", "h1", m, map[int]string{111: "INTEROP-JURIDICO"}, false, time.Now()); again != (identityCarry{}) {
		t.Fatalf("segunda vez não devia mudar nada: %+v", again)
	}
	if s.PaneNames["123"].Name != "ESCOLHIDO DEPOIS" {
		t.Fatal("sem --forcar não troca o nome que o terminal já tem")
	}
	carryIdentityLocked(s, "h1", "h1", map[int]int{111: 123}, map[int]string{111: "INTEROP-JURIDICO"}, true, time.Now())
	if s.PaneNames["123"].Name != "INTEROP-JURIDICO" {
		t.Fatal("com força troca")
	}
}

func TestMatchRecreated(t *testing.T) {
	old := []paneSpec{
		{PaneID: 86, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/rxppro/", Resume: &resumeSpec{SessionID: "s86"}},
		{PaneID: 87, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/erp", Title: "✳ ERP"},
		{PaneID: 88, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/erp", Title: "✳ OUTRO"},
		{PaneID: 89, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/sozinho"},
		{PaneID: 3, Kind: "pwsh", Cwd: `C:\x`},
		{PaneID: 90, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/dois"},
	}
	live := []paneSpec{
		{PaneID: 3, Kind: "pwsh", Cwd: `C:\x`},
		{PaneID: 130, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/outra", Resume: &resumeSpec{SessionID: "s86"}},
		{PaneID: 131, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/erp", Title: "⠂ OUTRO"},
		{PaneID: 132, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/erp", Title: "⠂ ERP"},
		{PaneID: 133, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/sozinho/"},
		{PaneID: 134, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/dois"},
		{PaneID: 135, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/dois"},
	}
	m := matchRecreated(old, live)
	want := map[int]int{86: 130, 87: 132, 88: 131, 89: 133}
	for k, v := range want {
		if m[k] != v {
			t.Fatalf("%d -> %d, queria %d (%v)", k, m[k], v, m)
		}
	}
	if _, ok := m[3]; ok {
		t.Fatal("o terminal vivo com o mesmo número é o próprio")
	}
	if _, ok := m[90]; ok {
		t.Fatal("dois iguais sem título: não dá para saber qual é (nada de chute)")
	}
}

// ---- lotes ----

type fakeBatches struct {
	mu      sync.Mutex
	started [][]paneSpec
	running int // quantas conferências de busy ainda dizem "ocupado"
	mem     []linuxMemInfo
	msgs    []string
	slept   time.Duration
}

func (f *fakeBatches) deps() batchDeps {
	return batchDeps{
		start: func(b []paneSpec) bool {
			f.started = append(f.started, b)
			f.running = 2
			return true
		},
		busy: func() bool {
			if f.running > 0 {
				f.running--
				return true
			}
			return false
		},
		resumes: func() int { return 0 },
		mem: func(string) (linuxMemInfo, bool) {
			if len(f.mem) == 0 {
				return linuxMemInfo{}, false
			}
			m := f.mem[0]
			if len(f.mem) > 1 {
				f.mem = f.mem[1:]
			}
			return m, true
		},
		sleep: func(d time.Duration) { f.slept += d },
		emit:  func(s string) error { f.msgs = append(f.msgs, s); return nil },
	}
}

func tenSpecs() []paneSpec {
	var out []paneSpec
	for i := 1; i <= 10; i++ {
		out = append(out, paneSpec{PaneID: i, Kind: "wsl", Distro: "Debian"})
	}
	return out
}

func TestRunBatchesInGroups(t *testing.T) {
	f := &fakeBatches{mem: []linuxMemInfo{{Total: 100, Avail: 80}}}
	n, err := runBatches(tenSpecs(), batchOpts{lote: 4, pausa: 20 * time.Second, memMin: 20, memWait: time.Minute, maxWait: time.Hour, resumeWait: time.Minute}, f.deps())
	if err != nil || n != 10 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(f.started) != 3 || len(f.started[0]) != 4 || len(f.started[2]) != 2 {
		t.Fatalf("lotes: %v", f.started)
	}
	if f.slept < 40*time.Second {
		t.Fatalf("devia pausar entre os lotes: %s", f.slept)
	}
	if !strings.Contains(strings.Join(f.msgs, "\n"), "memória do WSL: ") {
		t.Fatalf("devia mostrar a memória: %v", f.msgs)
	}
}

func TestRunBatchesStopsOnLowMemory(t *testing.T) {
	f := &fakeBatches{mem: []linuxMemInfo{{Total: 100 << 30, Avail: 5 << 30}}}
	n, err := runBatches(tenSpecs(), batchOpts{lote: 4, memMin: 20, memWait: time.Minute, maxWait: time.Hour}, f.deps())
	if err == nil || n != 4 || len(f.started) != 1 {
		t.Fatalf("devia parar depois do primeiro lote: n=%d err=%v lotes=%d", n, err, len(f.started))
	}
	if !strings.Contains(err.Error(), "faltam 6 terminais") {
		t.Fatal(err)
	}
}

func TestRunBatchesWaitsForMemoryToRecover(t *testing.T) {
	f := &fakeBatches{mem: []linuxMemInfo{{Total: 100, Avail: 5}, {Total: 100, Avail: 5}, {Total: 100, Avail: 50}}}
	n, err := runBatches(tenSpecs()[:8], batchOpts{lote: 4, memMin: 20, memWait: 3 * time.Minute, maxWait: time.Hour}, f.deps())
	if err != nil || n != 8 || len(f.started) != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestRunBatchesBusy(t *testing.T) {
	f := &fakeBatches{}
	d := f.deps()
	d.start = func([]paneSpec) bool { return false }
	if _, err := runBatches(tenSpecs(), batchOpts{maxWait: time.Second}, d); !errors.Is(err, errStartBusy) {
		t.Fatal(err)
	}
}

// ---- linha de comando ----

func TestParseRestaurar(t *testing.T) {
	r, _, err := parseRestaurar([]string{"terminais", "--queda", "--lote", "4", "--retomar", "--panes", "86, 87"})
	if err != nil || r.Lista != "queda" || r.Lote != 4 || r.PausaS != 20 || r.MemMin != 20 || !r.Retomar || len(r.Panes) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	r, _, err = parseRestaurar([]string{"terminais", "--lista", "x", "--lote", "2", "--mem-min", "0", "--pausa", "5"})
	if err != nil || r.MemMin != 0 || r.PausaS != 5 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, _, err := parseRestaurar([]string{"terminais"}); err == nil {
		t.Fatal("sem origem é erro")
	}
	if _, _, err := parseRestaurar([]string{"abas"}); err == nil {
		t.Fatal("abas sem --layout é erro")
	}
	if _, _, err := parseRestaurar([]string{"apagar"}); err == nil {
		t.Fatal("comando desconhecido")
	}
	p := filepath.Join(t.TempDir(), "r.json")
	_ = os.WriteFile(p, []byte("\ufeff"+`{"version":1,"host_id":"h","specs":[{"pane_id":86,"kind":"wsl","name":"RXPPRO"}]}`), 0o600)
	r, _, err = parseRestaurar([]string{"nomes", "--arquivo", p, "--simular"})
	if err != nil || r.Receita == nil || r.Receita.Specs[0].Name != "RXPPRO" || !r.Simular {
		t.Fatalf("%+v %v", r, err)
	}
	if mntPathRe("/mnt/c/Users/x/r.json") != `C:\Users\x\r.json` || mntPathRe("/home/x") != "" {
		t.Fatal("caminho do WSL")
	}
}

// O cliente manda uma linha e mostra as mensagens até o "fim".
func TestCtlRunPrintsProgressAndResult(t *testing.T) {
	var out, errb bytes.Buffer
	data, _ := json.Marshal(ctlTermResult{Faltavam: []startSpec{{Pane: 86, Kind: "wsl", Distro: "Debian", Cwd: "/mnt/k/rxppro", Title: "✳ RXPPRO", Agent: true}}, Recriados: 1})
	var resp bytes.Buffer
	enc := json.NewEncoder(&resp)
	_ = enc.Encode(ctlMsg{Msg: "lote 1 de 1: recriando 1 terminais"})
	_ = enc.Encode(ctlMsg{Fim: true, OK: true, Dados: data})
	conn := &fakeConn{r: &resp}
	code := ctlRun(conn, ctlReq{Op: "terminais"}, false, &out, &errb)
	if code != 0 || !strings.Contains(out.String(), "RXPPRO") || !strings.Contains(errb.String(), "lote 1 de 1") {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errb.String())
	}
	var sent ctlReq
	if json.Unmarshal(conn.w.Bytes(), &sent) != nil || sent.Op != "terminais" || !bytes.HasSuffix(conn.w.Bytes(), []byte("\n")) {
		t.Fatalf("pedido: %q", conn.w.String())
	}
}

type fakeConn struct {
	r *bytes.Buffer
	w bytes.Buffer
}

func (c *fakeConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *fakeConn) Write(p []byte) (int, error) { return c.w.Write(p) }

// Dois terminais na mesma pasta, um ficou aberto: falta o outro (com o nome dele).
func TestMissingSpecsPrefersSamePane(t *testing.T) {
	want := []paneSpec{{PaneID: 0, Kind: "cmd", Cwd: `R:\a`, Name: "ALFA"}, {PaneID: 3, Kind: "cmd", Cwd: `R:\a`}}
	have := []paneSpec{{PaneID: 3, Kind: "cmd", Cwd: `R:\a`}}
	got := missingSpecs(want, have)
	if len(got) != 1 || got[0].PaneID != 0 || got[0].Name != "ALFA" {
		t.Fatalf("%+v", got)
	}
}
