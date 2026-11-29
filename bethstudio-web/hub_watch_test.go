package main

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
)

// watchRecorder grava os pedidos "watch" que a ponte receberia.
type watchRecorder struct {
	mu   sync.Mutex
	reqs []map[string]any
}

func (w *watchRecorder) Write(p []byte) (int, error) {
	var m map[string]any
	if err := json.Unmarshal(p, &m); err != nil {
		return 0, err
	}
	if m["op"] == "watch" {
		w.mu.Lock()
		w.reqs = append(w.reqs, m)
		w.mu.Unlock()
	}
	return len(p), nil
}

func (w *watchRecorder) Close() error { return nil }

func (w *watchRecorder) last(t *testing.T) (string, string) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.reqs) == 0 {
		t.Fatal("nenhum watch enviado")
	}
	m := w.reqs[len(w.reqs)-1]
	return fmt.Sprint(m["pane_ids"]), fmt.Sprint(m["background_ids"])
}

func newWatchHub() (*hub, *watchRecorder) {
	h := newHub(false)
	br := newBridge("fake.exe", h)
	h.bridge = br
	w := &watchRecorder{}
	br.stdin = w
	return h, w
}

// Agentes de outras abas vão como background_ids: a ponte os consulta um
// por vez e a tecla do terminal visível não espera por eles.
func TestWatchSendsBackgroundPanes(t *testing.T) {
	h, w := newWatchHub()
	c := h.add()
	h.setWatch(c, []int{1, 5, 7}, 5, 7, 99) // 99 não está em ids: ignorado
	ids, bg := w.last(t)
	if ids != "[1 5 7]" || bg != "[5 7]" {
		t.Fatalf("watch = %s bg = %s", ids, bg)
	}
	// Sem segundo plano o campo some (igual ao pedido antigo).
	h.setWatch(c, []int{1})
	ids, bg = w.last(t)
	if ids != "[1]" || bg != "<nil>" {
		t.Fatalf("watch = %s bg = %s", ids, bg)
	}
}

// Um pane visível em qualquer página fica em primeiro plano.
func TestWatchForegroundWinsAcrossClients(t *testing.T) {
	h, w := newWatchHub()
	a, b := h.add(), h.add()
	h.setWatch(a, []int{1, 5}, 5)
	h.setWatch(b, []int{5}) // a janela destacada mostra o 5
	ids, bg := w.last(t)
	if ids != "[1 5]" || bg != "<nil>" {
		t.Fatalf("watch = %s bg = %s", ids, bg)
	}
	h.remove(b)
	ids, bg = w.last(t)
	if ids != "[1 5]" || bg != "[5]" {
		t.Fatalf("depois de fechar a janela: watch = %s bg = %s", ids, bg)
	}
}

// Só a mudança de segundo plano já gera um pedido novo.
func TestWatchBackgroundChangeIsSent(t *testing.T) {
	h, w := newWatchHub()
	c := h.add()
	h.setWatch(c, []int{1, 5})
	h.setWatch(c, []int{1, 5}, 5)
	if _, bg := w.last(t); bg != "[5]" {
		t.Fatalf("bg = %s", bg)
	}
}
