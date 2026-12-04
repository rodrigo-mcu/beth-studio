package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const startOld = "77300@1796273196"
const startNow = "9752@1796391862"

func evLine(host, text string) string {
	return "2026-12-04 11:21:42.557 pid=21716 host_id=" + host + " studio sessao=371cd7ef " + text
}

// O caso de 2026-12-04: a restauração recriou os terminais do host anterior em duas vezes
// (10:46 e 11:21) e o events.log guarda o mapa era→agora de cada uma.
func TestParseRestoreErasJoinsRunsOfThisHost(t *testing.T) {
	lines := []string{
		evLine(startOld, "RESTAURA terminal era=5 tipo=wsl resultado=recriado agora=50"), // outro host: não conta
		evLine(startOld, "RESTAURA terminou receita_de=1@1 terminais=1 recriados=1 falharam=0 pendentes=0"),
		evLine(startNow, "RESTAURA terminal era=6 tipo=wsl resultado=recriado agora=1"),
		evLine(startNow, "RESTAURA terminal era=16 tipo=wsl resultado=falhou motivo=x"),
		evLine(startNow, "RESTAURA terminou receita_de="+startOld+" terminais=39 recriados=5 falharam=34 pendentes=0"),
		evLine(startNow, "RESTAURA decisao=continuar motivo=anterior_interrompida faltam=34"),
		evLine(startNow, "RESTAURA terminal era=16 tipo=wsl resultado=recriado agora=6"),
		evLine(startNow, "RESTAURA sessao pane=6 agente=claude resultado=retomada era=16"),
		evLine(startNow, "RESTAURA terminou receita_de="+startOld+" terminais=34 recriados=34 falharam=0 pendentes=0"),
		"linha estranha",
	}
	e := parseRestoreEras(lines, startNow)
	m := e.maps[startOld]
	if m[6] != 1 || m[16] != 6 || len(m) != 2 {
		t.Fatalf("mapa = %v", m)
	}
	if _, ok := e.maps["1@1"]; ok {
		t.Fatal("linhas de outro host não podem entrar no mapa deste")
	}
	if e.last == nil || e.last.Recreated != 34 || e.last.Total != 34 || e.last.From != startOld {
		t.Fatalf("última = %+v", e.last)
	}
	for _, l := range e.log {
		if l.Text == "" || strings.HasPrefix(l.Text, "sessao ") || strings.HasPrefix(l.Text, "terminal ") {
			t.Fatalf("o resumo não leva as linhas de cada terminal: %+v", e.log)
		}
	}
}

func startLeafNode(pane int, host, title string) *LayoutNode {
	return &LayoutNode{Type: "leaf", Pane: pane, HostID: host, Title: title}
}

func TestMapStartLayoutUsesRestoreMapThenTitle(t *testing.T) {
	l := &WebLayout{Tabs: []LayoutTab{
		{ID: "a", Name: "COORDENADOR", Root: startLeafNode(1, startOld, "✳ COORDENADOR")},
		{ID: "b", Root: &LayoutNode{Type: "split", Dir: "row", Sizes: []float64{0.5, 0.5}, Children: []*LayoutNode{
			startLeafNode(16, startOld, "✳ ERP"),
			startLeafNode(99, startOld, "✳ SUMIU"),
		}}},
		{ID: "c", Root: startLeafNode(3, startNow, "aqui")},
		{ID: "d"}, // aba vazia: fica de fora
	}}
	live := map[int]paneMeta{
		3:  {title: "aqui"},
		6:  {title: "⠂ ERP"},
		7:  {title: "⠐ COORDENADOR"},
		40: {title: "outro"},
	}
	eras := map[string]map[int]int{startOld: {16: 6}}
	tabs := mapStartLayout(l, live, startNow, eras)
	if len(tabs) != 3 {
		t.Fatalf("abas = %d", len(tabs))
	}
	if lf := tabs[0].Leaves[0]; lf.Pane != 7 || lf.How != "titulo" {
		t.Fatalf("COORDENADOR = %+v (o título sem o indicador do agente)", lf)
	}
	if lf := tabs[1].Leaves[0]; lf.Pane != 6 || lf.How != "restaurado" {
		t.Fatalf("ERP = %+v", lf)
	}
	if lf := tabs[1].Leaves[1]; lf.Pane != -1 {
		t.Fatalf("o que não está no host fica -1: %+v", lf)
	}
	if tabs[1].Root.Children[0].Pane != 6 || tabs[1].Root.Children[0].HostID != startNow || !tabs[1].Root.Children[1].Gone {
		t.Fatalf("árvore = %+v %+v", tabs[1].Root.Children[0], tabs[1].Root.Children[1])
	}
	if lf := tabs[2].Leaves[0]; lf.Pane != 3 || lf.How != "host" {
		t.Fatalf("mesmo host = %+v", lf)
	}
	// a organização gravada não pode ser alterada
	if l.Tabs[1].Root.Children[0].Pane != 16 {
		t.Fatal("mapStartLayout alterou o layout de origem")
	}
}

func TestStartLayoutsDedupesAndSkipsCurrent(t *testing.T) {
	mk := func(tabs ...LayoutTab) []byte {
		b, _ := json.Marshal(map[string]any{"layout": &WebLayout{Tabs: tabs, Active: tabs[0].ID}})
		return b
	}
	seven := mk(LayoutTab{ID: "a", Name: "COORDENADOR", Root: startLeafNode(1, startOld, "x")}, LayoutTab{ID: "b", Root: startLeafNode(2, startOld, "y")})
	empty := mk(LayoutTab{ID: "z"})
	cur := &WebLayout{Tabs: []LayoutTab{{ID: "q", Root: startLeafNode(5, startNow, "q")}}}
	curB, _ := json.Marshal(map[string]any{"layout": cur})
	t0 := time.Date(2026, 12, 4, 13, 0, 0, 0, time.UTC)
	srcs := []layoutSource{
		{id: "old", at: t0, data: seven},
		{id: "older", at: t0.Add(-time.Hour), data: seven},
		{id: "empty", at: t0.Add(time.Hour), data: empty},
		{id: "cur", at: t0.Add(2 * time.Hour), data: curB},
		{id: "bad", at: t0.Add(3 * time.Hour), data: []byte("{")},
	}
	out := startLayouts(srcs, cur, map[int]paneMeta{}, startNow, nil)
	if len(out) != 1 || out[0].ID != "old" || len(out[0].Tabs) != 2 || out[0].Terminals != 2 || out[0].Found != 0 || out[0].Host != startOld {
		t.Fatalf("organizações = %+v", out)
	}
}

func TestStartListsMissingAndChoose(t *testing.T) {
	a := paneSpec{PaneID: 1, ShellID: "wsl.default", Kind: "wsl", Distro: "Ubuntu", Cwd: "/mnt/a"}
	b := paneSpec{PaneID: 2, ShellID: "cmd", Kind: "cmd", Cwd: `C:\b`, Resume: &resumeSpec{SessionID: "s"}}
	c := paneSpec{PaneID: 3, ShellID: "cmd", Kind: "cmd", Cwd: `C:\c`}
	old := specsFile{HostID: startOld, SavedAt: "2026-12-04T09:31:49-03:00", Specs: []paneSpec{a, b, c}}
	srcs := []listSource{{"backup:1", "Cópia", old}, {"backup:2", "Cópia", old}, {"current", "Agora", specsFile{HostID: startNow, Specs: []paneSpec{a}}}}
	have := []paneSpec{{PaneID: 10, Kind: "wsl", Distro: "ubuntu", Cwd: "/mnt/a/"}}
	ls := startLists(srcs, have)
	if len(ls) != 2 {
		t.Fatalf("a mesma lista duas vezes conta uma: %+v", ls)
	}
	if ls[0].Total != 3 || len(ls[0].Missing) != 2 || ls[0].Missing[0].Pane != 2 || !ls[0].Missing[0].Agent {
		t.Fatalf("faltam = %+v", ls[0].Missing)
	}
	if len(ls[1].Missing) != 0 {
		t.Fatalf("a lista de agora não tem o que faltar: %+v", ls[1].Missing)
	}
	got := chooseSpecs(ls[0], have, []int{3, 1})
	if len(got) != 1 || got[0].PaneID != 3 {
		t.Fatalf("escolhidos = %+v (o 1 já está no host)", got)
	}
}

func TestListSourcesReadsDiskFiles(t *testing.T) {
	dir := t.TempDir()
	w := func(name string, f specsFile) {
		b, _ := json.Marshal(f)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := []paneSpec{{PaneID: 1, Kind: "cmd", ShellID: "cmd"}}
	w("pane-specs.json", specsFile{HostID: startNow, Specs: s})
	w("pane-specs.before-restore.json", specsFile{HostID: startNow, Specs: s})
	w("pane-specs.54580_1.json", specsFile{HostID: "54580@1", Specs: s})
	w("restore-pending-recipe.json", specsFile{HostID: startOld, Specs: s})
	var ids []string
	for _, x := range listSources(dir) {
		ids = append(ids, x.id)
	}
	want := []string{"marker", "file:pane-specs.54580_1.json", "before", "current"}
	if len(ids) != len(want) {
		t.Fatalf("listas = %v", ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("listas = %v; queria %v", ids, want)
		}
	}
}

func TestHostStarted(t *testing.T) {
	at, ok := hostStarted(startNow)
	if !ok || at.Unix() != 1796391862 {
		t.Fatalf("início = %v %v", at, ok)
	}
	if _, ok := hostStarted("sem-arroba"); ok {
		t.Fatal("host_id sem @ não tem início")
	}
}

func TestRecreateChosenRunsKeptRestore(t *testing.T) {
	h := newCoordHarness()
	c, _ := newSavedCoordinator(h)
	specs := []paneSpec{{PaneID: 7, ShellID: "cmd", Kind: "cmd", Cwd: `C:\x`}}
	if c.recreateChosen(startOld, nil) {
		t.Fatal("sem terminais não começa")
	}
	if !c.recreateChosen(startOld, specs) {
		t.Fatal("não começou")
	}
	c.waitIdle()
	if len(h.started) != 1 || !h.started[0].KeepLayout || h.started[0].HostID != startOld || len(h.started[0].Specs) != 1 {
		t.Fatalf("restauração = %+v", h.started)
	}
}
