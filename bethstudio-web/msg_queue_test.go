package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// fakes do mqCoord: relógio manual, disco em memória, envio gravado, log gravado.
type mqFake struct {
	now   time.Time
	disk  []byte
	sent  []string
	panes []int
	logs  []string
	fail  error
	sid   map[int]string
	n     int
}

func newMQ(t *testing.T) (*mqCoord, *mqFake) {
	t.Helper()
	f := &mqFake{now: time.Unix(1_700_000_000, 0), sid: map[int]string{}}
	return f.coord(), f
}

func (f *mqFake) coord() *mqCoord {
	return newMQCoord(mqDeps{
		now:  func() time.Time { return f.now },
		save: func(b []byte) error { f.disk = append([]byte(nil), b...); return nil },
		load: func() ([]byte, bool) { return f.disk, f.disk != nil },
		send: func(pane int, text string) error {
			if f.fail != nil {
				return f.fail
			}
			f.panes = append(f.panes, pane)
			f.sent = append(f.sent, text)
			return nil
		},
		sessionOf: func(pane int) string { return f.sid[pane] },
		logf:      func(format string, args ...any) { f.logs = append(f.logs, strings.TrimSpace(format)) },
		newID: func() string {
			f.n++
			return string(rune('a' + f.n))
		},
	})
}

func rep(pane int, phase string) []mqPaneReport {
	return []mqPaneReport{{Pane: pane, Phase: phase, Tool: "claude", Kind: "wsl", Distro: "Ubuntu", Cwd: "/home/x/proj"}}
}

// tick: um relatório da janela (a cada ~1,5 s).
func (f *mqFake) tick(c *mqCoord, pane int, phase string) {
	f.now = f.now.Add(1500 * time.Millisecond)
	c.Report(rep(pane, phase))
}

func TestMQNaoEnviaDesligado(t *testing.T) {
	c, f := newMQ(t)
	c.Report(rep(1, "ready"))
	if _, err := c.Add(1, "oi"); err == nil {
		t.Fatal("fila desligada deveria recusar")
	}
	f.tick(c, 1, "ready")
	if len(f.sent) != 0 {
		t.Fatal("enviou com a fila desligada")
	}
}

func TestMQOcupadoDepoisProntoEnvia(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "running"))
	if _, err := c.Add(1, "primeira"); err != nil {
		t.Fatal(err)
	}
	c.Add(1, "segunda")
	f.tick(c, 1, "running")
	f.tick(c, 1, "running")
	if len(f.sent) != 0 {
		t.Fatal("enviou com o agente ocupado")
	}
	f.tick(c, 1, "ready")
	if len(f.sent) != 0 {
		t.Fatal("enviou no primeiro relatório pronto (precisa estabilizar)")
	}
	f.tick(c, 1, "ready")
	if len(f.sent) != 1 || f.sent[0] != "primeira" || f.panes[0] != 1 {
		t.Fatalf("enviados: %v", f.sent)
	}
	// uma de cada vez: sem ficar ocupado de novo, a segunda não sai
	for i := 0; i < 5; i++ {
		f.tick(c, 1, "ready")
	}
	if len(f.sent) != 1 {
		t.Fatalf("enviou a segunda sem o agente ficar ocupado: %v", f.sent)
	}
	f.tick(c, 1, "running")
	f.tick(c, 1, "ready")
	f.tick(c, 1, "ready")
	if len(f.sent) != 2 || f.sent[1] != "segunda" {
		t.Fatalf("enviados: %v", f.sent)
	}
	if v := c.View(1); len(v.Items) != 0 {
		t.Fatalf("fila deveria esvaziar: %+v", v)
	}
}

func TestMQSemOcupadoLiberaDepoisDoPrazo(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "ready"))
	c.Add(1, "a")
	c.Add(1, "b")
	f.tick(c, 1, "ready")
	f.tick(c, 1, "ready")
	if len(f.sent) != 1 {
		t.Fatalf("enviados: %v", f.sent)
	}
	f.now = f.now.Add(mqBusyWait + time.Second)
	c.Report(rep(1, "ready"))
	f.tick(c, 1, "ready")
	if len(f.sent) != 2 {
		t.Fatalf("depois do prazo deveria liberar: %v", f.sent)
	}
}

func TestMQPedidoDePermissaoBloqueia(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "waiting"))
	c.Add(1, "x")
	for i := 0; i < 6; i++ {
		f.tick(c, 1, "waiting")
	}
	if len(f.sent) != 0 {
		t.Fatal("enviou sobre o pedido de permissão")
	}
	// estado que não sabemos classificar também bloqueia
	for i := 0; i < 6; i++ {
		f.tick(c, 1, "unknown")
	}
	if len(f.sent) != 0 {
		t.Fatal("enviou em estado desconhecido")
	}
	// pronto só conta depois de estabilizar; um waiting no meio zera
	f.tick(c, 1, "ready")
	f.tick(c, 1, "waiting")
	f.tick(c, 1, "ready")
	if len(f.sent) != 0 {
		t.Fatal("enviou sem estabilizar")
	}
	f.tick(c, 1, "ready")
	if len(f.sent) != 1 {
		t.Fatalf("enviados: %v", f.sent)
	}
}

func TestMQPausa(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "ready"))
	c.Add(1, "x")
	if err := c.SetPaused(1, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		f.tick(c, 1, "ready")
	}
	if len(f.sent) != 0 {
		t.Fatal("enviou pausada")
	}
	c.SetPaused(1, false)
	f.tick(c, 1, "ready")
	if len(f.sent) != 1 {
		t.Fatalf("retomada deveria enviar: %v", f.sent)
	}
}

func TestMQEnviarAgoraRecusaPermissao(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "waiting"))
	v, _ := c.Add(1, "x")
	if err := c.SendNow(1, v.Items[0].ID); err == nil {
		t.Fatal("enviar agora sobre pedido de permissão deveria ser recusado")
	}
	c.Report(rep(1, "running"))
	if err := c.SendNow(1, v.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 || f.sent[0] != "x" {
		t.Fatalf("enviados: %v", f.sent)
	}
	if len(c.View(1).Items) != 0 {
		t.Fatal("item deveria sair da fila")
	}
}

func TestMQEditarApagarReordenar(t *testing.T) {
	c, _ := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "running"))
	c.Add(1, "um")
	c.Add(1, "dois")
	v, _ := c.Add(1, "tres")
	ids := []string{v.Items[0].ID, v.Items[1].ID, v.Items[2].ID}
	if _, err := c.Move(1, ids[2], -1); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Edit(1, ids[0], "UM"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(1, ids[1]); err != nil {
		t.Fatal(err)
	}
	got := c.View(1).Items
	if len(got) != 2 || got[0].Text != "UM" || got[1].Text != "tres" {
		t.Fatalf("fila: %+v", got)
	}
	if _, err := c.Add(1, "   "); err == nil {
		t.Fatal("texto vazio deveria ser recusado")
	}
}

func TestMQPersisteEmReinicioEPaneNovo(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	f.sid[1] = "11111111-2222-3333-4444-555555555555"
	c.Report(rep(1, "running"))
	c.Add(1, "guardada")
	// Studio reiniciou: outro coordenador lê o mesmo "disco"
	c2 := f.coord()
	if !c2.Enabled() {
		t.Fatal("a opção não sobreviveu")
	}
	// o terminal voltou com outro número, mesma sessão
	f.sid[9] = f.sid[1]
	c2.Report(rep(9, "running"))
	if v := c2.View(9); len(v.Items) != 1 || v.Items[0].Text != "guardada" {
		t.Fatalf("fila não voltou: %+v", v)
	}
	f.tick(c2, 9, "ready")
	f.tick(c2, 9, "ready")
	if len(f.sent) != 1 || f.panes[0] != 9 {
		t.Fatalf("enviados %v em %v", f.sent, f.panes)
	}
}

func TestMQChavePorReceitaSemSessaoEMigra(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "running"))
	c.Add(1, "antes do id")
	// a sessão ficou conhecida depois: a fila da receita passa para a da sessão
	f.sid[1] = "aaaaaaaa-2222-3333-4444-555555555555"
	c.Report(rep(1, "running"))
	if v := c.View(1); len(v.Items) != 1 || !strings.HasPrefix(v.Key, "sid:") {
		t.Fatalf("migração: %+v", v)
	}
	// terminal sem sessão, de outra pasta, tem outra fila
	other := []mqPaneReport{{Pane: 2, Phase: "running", Tool: "codex", Kind: "powershell", Cwd: `C:\outra`}}
	c.Report(other)
	if len(c.View(2).Items) != 0 {
		t.Fatal("fila de outro terminal vazou")
	}
}

func TestMQLogSemTexto(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "ready"))
	const segredo = "TEXTO-PRIVADO-DE-TESTE"
	c.Add(1, segredo)
	c.SetPaused(1, true)
	c.SetPaused(1, false)
	f.tick(c, 1, "ready")
	f.tick(c, 1, "ready")
	if len(f.logs) == 0 {
		t.Fatal("sem log")
	}
	for _, l := range f.logs {
		if strings.Contains(l, segredo) || !strings.HasPrefix(l, "FILA ") {
			t.Fatalf("log inválido: %q", l)
		}
	}
	if len(f.sent) != 1 {
		t.Fatalf("enviados: %v", f.sent)
	}
}

func TestMQFalhaNoEnvioMantemItem(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "ready"))
	c.Add(1, "x")
	f.fail = errors.New("ponte fora")
	f.tick(c, 1, "ready")
	f.tick(c, 1, "ready")
	if len(c.View(1).Items) != 1 {
		t.Fatal("item perdido depois de falha de envio")
	}
	f.fail = nil
	f.tick(c, 1, "ready")
	if len(f.sent) != 1 {
		t.Fatalf("enviados: %v", f.sent)
	}
}

func TestMQLimites(t *testing.T) {
	c, _ := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "running"))
	if _, err := c.Add(1, strings.Repeat("a", mqMaxText+1)); err == nil {
		t.Fatal("texto enorme deveria ser recusado")
	}
	for i := 0; i < mqMaxItems; i++ {
		if _, err := c.Add(1, "m"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Add(1, "m"); err == nil {
		t.Fatal("fila cheia deveria recusar")
	}
	if _, err := c.Add(77, "m"); err == nil {
		t.Fatal("terminal desconhecido deveria recusar")
	}
}

// O chat precisa saber se a mensagem saiu da fila porque foi mandada ou porque alguém a apagou.
func TestMQVistaDizQualFoiMandada(t *testing.T) {
	c, f := newMQ(t)
	c.SetEnabled(true)
	c.Report(rep(1, "running"))
	v, _ := c.Add(1, "um")
	id := v.Items[0].ID
	v, _ = c.Add(1, "dois")
	if v, _ = c.Delete(1, v.Items[1].ID); v.Sent != nil {
		t.Fatalf("apagar não é mandar: %+v", v.Sent)
	}
	f.tick(c, 1, "ready")
	f.tick(c, 1, "ready")
	v = c.View(1)
	if len(f.sent) != 1 || v.Sent == nil || v.Sent.ID != id || v.Sent.At != f.now.UnixMilli() {
		t.Fatalf("mandadas %v, vista %+v", f.sent, v.Sent)
	}
}

func TestMQComandoDeUmaPalavra(t *testing.T) {
	for s, want := range map[string]bool{"/compact": true, " /compact\n": true, "/ponte:x": true, "/tmp/x": false, "/rename nome": false, "oi": false, "/": false} {
		if mqOneWordCommand(s) != want {
			t.Errorf("%q: esperava %v", s, want)
		}
	}
}
