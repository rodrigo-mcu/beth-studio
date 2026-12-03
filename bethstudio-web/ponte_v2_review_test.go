package main

// Testes dos achados da revisão da ponte v2 (caixa cheia de entregues,
// reentrega em massa, gravação, conferência dos registros, porta do WSL,
// recibo pendente).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// entrega e confirma n mensagens de `size` caracteres de a para b
func ponteSendConfirm(t *testing.T, h *ponteHub, a, b *ponteAgent, pid, n, size int) []int64 {
	t.Helper()
	var ids []int64
	ctx := context.Background()
	for i := 0; i < n; i++ {
		m, err := h.send(a.ID, b.Name, strings.Repeat("x", size-1)+string(rune('a'+i%26)))
		if err != nil {
			t.Fatalf("envio %d: %v", i+1, err)
		}
		h.waitV2(ctx, b.ID, pid, 0, nil)
		h.waitV2(ctx, b.ID, pid, 0, []int64{m.ID})
		ids = append(ids, m.ID)
	}
	return ids
}

// 44 mensagens de 190 KB entregues e não lidas não enchem a ponte de todos.
func TestPonteRevisaoEntreguesNaoEnchemBytes(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	c := h.register("cc-c", "C", "windows", `C:\c`, 3)
	ponteSendConfirm(t, h, a, b, 2, 44, 190_000)
	if _, err := h.send(a.ID, "B", strings.Repeat("y", 190_000)); err != nil {
		t.Fatalf("45ª para B: %v", err)
	}
	if _, err := h.send(c.ID, "A", "oi"); err != nil {
		t.Fatalf("outro agente: %v", err)
	}
	got := 0
	for _, m := range ponteBoxOf(h, b.ID) {
		if m.Got {
			got++
		}
	}
	if got > ponteRedeliverMax {
		t.Fatalf("guardou %d entregues (máx. %d)", got, ponteRedeliverMax)
	}
}

// 100 pequenas entregues e não lidas: a 101ª entra.
func TestPonteRevisaoEntreguesNaoEnchemContagem(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	ponteSendConfirm(t, h, a, b, 2, 100, 10)
	if _, err := h.send(a.ID, "B", "a 101ª"); err != nil {
		t.Fatalf("101ª: %v", err)
	}
}

// Processo novo recebe de novo no máximo ponteRedeliverMax, marcadas
// "(reenvio)", uma vez só, sem acordar a sessão; e não depois de 24 h.
func TestPonteRevisaoReentregaLimitada(t *testing.T) {
	h, now, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	h.ack(b.ID, 0)
	ids := ponteSendConfirm(t, h, a, b, 2, 44, 100)
	h.ack(b.ID, 0)
	b2 := h.register("cc-b", "B", "wsl", "/b", 3)
	if reg, n := h.wakeCheck(b2.ID); !reg || n != 0 {
		t.Fatalf("o hook acordou por mensagens já entregues: %v %d", reg, n)
	}
	q, _ := h.waitV2(context.Background(), b2.ID, 3, 0, nil)
	if len(q) != ponteRedeliverMax {
		t.Fatalf("reentregou %d (máx. %d)", len(q), ponteRedeliverMax)
	}
	for _, m := range q {
		if !strings.HasPrefix(m.Text, "(reenvio") {
			t.Fatalf("sem a marca de reenvio: %q", m.Text[:20])
		}
	}
	if q[len(q)-1].ID != ids[len(ids)-1] {
		t.Fatalf("não são as mais novas: %d", q[len(q)-1].ID)
	}
	var got []int64
	for _, m := range q {
		got = append(got, m.ID)
	}
	h.waitV2(context.Background(), b2.ID, 3, 0, got)
	// outro processo: as já reentregues uma vez não voltam
	b3 := h.register("cc-b", "B", "wsl", "/b", 4)
	if q, _ := h.waitV2(context.Background(), b3.ID, 4, 0, nil); len(q) != 0 {
		t.Fatalf("reentregou de novo: %d", len(q))
	}
	// entregue há mais de 24 h: sai da caixa
	m, _ := h.send(a.ID, "B", "velha")
	h.waitV2(context.Background(), b3.ID, 4, 0, nil)
	h.waitV2(context.Background(), b3.ID, 4, 0, []int64{m.ID})
	*now = now.Add(ponteGotKeep + time.Minute)
	h.register("cc-a", "A", "windows", `C:\a`, 1)
	h.register("cc-b", "B", "wsl", "/b", 4)
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	h.mu.Unlock()
	for _, bm := range ponteBoxOf(h, b3.ID) {
		if bm.ID == m.ID {
			t.Fatal("entregue há mais de 24 h ficou na caixa")
		}
	}
}

func TestPonteRevisaoSessaoDeCanal(t *testing.T) {
	t.Setenv("BETHSTUDIO_PONTE_CANAL", "")
	if ponteChannelSession("claude\x00--resume\x00x") {
		t.Fatal("sem canal")
	}
	if !ponteChannelSession("claude\x00--dangerously-load-development-channels\x00server:beth-ponte") {
		t.Fatal("canal")
	}
	t.Setenv("BETHSTUDIO_PONTE_CANAL", "1")
	if !ponteChannelSession("") {
		t.Fatal("variável")
	}
	// entregue pelo canal = lida: o cliente manda /ack logo depois do push
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, _ := h.send(a.ID, "B", "oi")
	h.waitV2(context.Background(), b.ID, 2, 0, nil)
	h.ack(b.ID, m.ID)
	if len(ponteBoxOf(h, b.ID)) != 0 {
		t.Fatal("ficou na caixa")
	}
}

// A .bak não é regravada a cada envio.
func TestPonteRevisaoBakNoMaximoUmaVezPorMinuto(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ponteStoreName)
	h := newPonteHub()
	if err := h.openStore(path, nil); err != nil {
		t.Fatal(err)
	}
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	h.register("cc-b", "B", "wsl", "/b", 2)
	for _, txt := range []string{"primeira", "segunda", "terceira"} {
		if _, err := h.send(a.ID, "B", txt); err != nil {
			t.Fatal(err)
		}
	}
	bak, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bak), "primeira") || strings.Contains(string(bak), "segunda") {
		t.Fatalf(".bak regravada a cada envio: %s", bak)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "terceira") {
		t.Fatal("arquivo sem a última")
	}
}

// Recibo pendente: o reenvio com o mesmo uid espera a gravação; se ela
// falha, não responde "já chegou"; e a mensagem não é oferecida antes.
func TestPonteRevisaoReciboPendente(t *testing.T) {
	dir := t.TempDir()
	h := newPonteHub()
	release := make(chan error)
	var calls atomic.Int32
	if err := h.openStore(filepath.Join(dir, ponteStoreName), func(p string, b []byte) error {
		if calls.Add(1) == 1 {
			return <-release
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	var wg sync.WaitGroup
	var m1, m2 ponteMsg
	var e1, e2 error
	wg.Add(1)
	go func() { defer wg.Done(); m1, e1 = h.sendUID(a.ID, 1, "B", "oi", "u-1") }()
	for i := 0; i < 200 && calls.Load() == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if q, _ := h.waitV2(context.Background(), b.ID, 2, 0, nil); len(q) != 0 {
		t.Fatalf("ofereceu antes de gravar: %+v", q)
	}
	wg.Add(1)
	go func() { defer wg.Done(); m2, e2 = h.sendUID(a.ID, 1, "B", "oi", "u-1") }()
	time.Sleep(100 * time.Millisecond)
	release <- errors.New("disco cheio")
	wg.Wait()
	if e1 == nil {
		t.Fatalf("primeiro envio devia falhar: %+v", m1)
	}
	if e2 != nil || m2.Dup || m2.ID == m1.ID {
		t.Fatalf("reenvio respondeu Dup de mensagem desfeita: %+v %v", m2, e2)
	}
	if box := ponteBoxOf(h, b.ID); len(box) != 1 || box[0].ID != m2.ID {
		t.Fatalf("caixa: %+v", box)
	}
}

// A conferência dos registros: uma por vez; distro que parou não é tocada;
// pedido vindo do WSL nunca confere.
func TestPonteRevisaoConferenciaDosRegistros(t *testing.T) {
	t.Setenv("USERPROFILE", t.TempDir())
	oldD, oldRun := ponteDiagDistros, ponteRun
	t.Cleanup(func() { ponteDiagDistros, ponteRun = oldD, oldRun })
	var lists, runs atomic.Int32
	ponteDiagDistros = func() []string {
		if lists.Add(1) == 1 {
			time.Sleep(200 * time.Millisecond)
			return []string{"Debian"} // a lista do começo
		}
		return nil // parou durante a conferência
	}
	ponteRun = func(context.Context, string, ...string) (string, error) {
		runs.Add(1)
		return "", errors.New("não devia rodar")
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); ponteRegCheckAll(context.Background()) }()
	}
	wg.Wait()
	if n := lists.Load(); n != 2 { // uma conferência: a lista e a leitura nova da distro
		t.Fatalf("conferências sobrepostas: %d leituras", n)
	}
	if runs.Load() != 0 {
		t.Fatal("chamou o wsl.exe numa distro que parou")
	}
	// pedido do WSL: nem com full nem sem conferência guardada
	ponteRegCache.mu.Lock()
	ponteRegCache.m = nil
	ponteRegCache.mu.Unlock()
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.setPonte(PonteSettings{}) })
	lists.Store(0)
	ctx := context.WithValue(context.Background(), ponteFromWSLKey{}, true)
	if !ponteFromWSL(ctx) || ponteFromWSL(context.Background()) {
		t.Fatal("ponteFromWSL")
	}
	ponteDiagNow(ctx, true, false)
	time.Sleep(50 * time.Millisecond)
	if lists.Load() != 0 || runs.Load() != 0 {
		t.Fatal("pedido do WSL conferiu registros")
	}
}
