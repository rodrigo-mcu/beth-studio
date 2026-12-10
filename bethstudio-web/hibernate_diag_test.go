package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// --- resumo dos bloqueios (diagnóstico) ----------------------------------------

func TestHibProcFactsBusyKids(t *testing.T) {
	extra := []apNode{
		{PID: 30, PPID: 20, Name: "bash", Cmd: "bash -c 'npm test'", Start: 6000}, {PID: 31, PPID: 30, Name: "node", Start: 6000},
		{PID: 32, PPID: 20, Name: "node", Cmd: "node /home/u/segredo/mcp.js", Start: 6000},
		{PID: 33, PPID: 20, Name: "node", Cmd: "node outro.js", Start: 6001},
	}
	p := hibProcFacts(hibNodes(extra...), "windows", nil)[7]
	if !p.Busy {
		t.Fatal("devia estar ocupado")
	}
	if got := strings.Join(p.BusyKids, ","); got != "bash,node,node" {
		t.Fatalf("filhos = %q", got)
	}
	if p := hibProcFacts(hibNodes(), "windows", nil)[7]; len(p.BusyKids) != 0 {
		t.Fatalf("parado não tem filho ativo: %v", p.BusyKids)
	}
}

func TestHibSummarize(t *testing.T) {
	panes := []hibSumPane{
		{Block: "filhos ativos", Kids: []string{"node", "node", "bash"}},
		{Block: "filhos ativos", Kids: []string{"node", `C:\x\evil name.exe`}},
		{Block: "na tela"},
		{Block: "opção que o Studio não conhece: --append-system-prompt"},
		{Block: "valor que o Studio não repete com segurança em --add-dir"},
		{Block: "opção sem valor: C:\\caminho com espaço"},
		{Block: ""},                             // ok, sem conferência funda ainda
		{Block: "", Counting: 12 * time.Minute}, // contando
		{Block: "", Counting: 31 * time.Minute, Deep: "conversa gravada há pouco"},
		{Hibernating: true},
	}
	s := hibSummarize(40, 9, panes)
	if s.Terminals != 40 || s.Agents != 9 || s.OK != 3 || s.Counting != 2 || s.OldestMin != 31 || s.InHib != 1 {
		t.Fatalf("números = %+v", s)
	}
	want := map[string]int{
		"filhos ativos": 2, "na tela": 1,
		"opção que o Studio não conhece: --append-system-prompt":   1,
		"valor que o Studio não repete com segurança em --add-dir": 1,
		"opção sem valor": 1,
	}
	if fmt.Sprint(s.Blocks) != fmt.Sprint(want) {
		t.Fatalf("bloqueios = %v", s.Blocks)
	}
	if fmt.Sprint(s.Kids) != fmt.Sprint(map[string]int{"node": 3, "bash": 1, "outro": 1}) {
		t.Fatalf("filhos = %v", s.Kids)
	}
	if fmt.Sprint(s.Deep) != fmt.Sprint(map[string]int{"conversa gravada há pouco": 1}) {
		t.Fatalf("fundo = %v", s.Deep)
	}
	line := s.line()
	for _, w := range []string{"HIBERNA resumo terminais=40 com_agente=9 candidatos_ok=3 contando=2 contando_mais_antigo_min=31 hibernados=1",
		"bloqueios: filhos ativos=2 ", "filhos: node=3 bash=1 outro=1", "fundo: conversa gravada há pouco=1"} {
		if !strings.Contains(line, w) {
			t.Fatalf("linha sem %q: %s", w, line)
		}
	}
	for _, bad := range []string{`C:\`, "evil", "caminho", "espaço"} {
		if strings.Contains(line, bad) {
			t.Fatalf("linha com conteúdo %q: %s", bad, line)
		}
	}
	if e := hibSummarize(0, 0, nil).line(); !strings.Contains(e, "bloqueios: nenhum") {
		t.Fatalf("vazio: %s", e)
	}
}

func TestHibResumoNoLog(t *testing.T) {
	f := newHibFake()
	f.viewed[7] = true // na tela: nunca hiberna
	c := f.coord()
	count := func() (n int, last string) {
		for _, l := range f.logs {
			if strings.HasPrefix(l, "HIBERNA resumo") {
				n++
				last = l
			}
		}
		return
	}
	f.run(c, 50*time.Second, true, readyIdle)
	if n, _ := count(); n != 0 {
		t.Fatalf("resumo cedo demais: %v", f.logs)
	}
	f.run(c, 20*time.Second, true, readyIdle)
	n, last := count()
	if n != 1 || !strings.Contains(last, "com_agente=1") || !strings.Contains(last, "na tela=1") {
		t.Fatalf("resumo de 1 min: %d %q", n, last)
	}
	if v := c.View(); v.Blocks["na tela"] != 1 || v.Diag == nil || v.Diag.Agents != 1 {
		t.Fatalf("view = %+v", v)
	}
	f.run(c, 9*time.Minute, true, readyIdle)
	if n, _ := count(); n != 1 {
		t.Fatalf("resumo antes de 10 min: %d", n)
	}
	f.run(c, 2*time.Minute, true, readyIdle)
	if n, _ := count(); n != 2 {
		t.Fatalf("resumo de 10 min: %d", n)
	}
	// desligado: nada no log nem na view
	f.set.On = false
	f.run(c, 30*time.Minute, true, readyIdle)
	if n, _ := count(); n != 2 {
		t.Fatalf("desligado e ainda resume: %d", n)
	}
	if v := c.View(); v.Blocks != nil || v.Diag != nil {
		t.Fatalf("desligado mostra diagnóstico: %+v", v)
	}
}
