package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// bridgeSink guarda o que o Studio manda à ponte.
type bridgeSink struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (s *bridgeSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *bridgeSink) Close() error { return nil }

func (s *bridgeSink) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

var _ io.WriteCloser = (*bridgeSink)(nil)

func lateSpawnHub(t *testing.T) (*hub, *bridgeSink) {
	t.Helper()
	tempDiag(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	old := settings
	settings = &settingsStore{}
	settings.load(dir)
	t.Cleanup(func() { settings = old })
	h := newHub(false)
	sink := &bridgeSink{}
	h.bridge = newBridge("x", h)
	h.bridge.stdin = sink
	return h, sink
}

// requestID: o id do último spawn que chegou à ponte.
func requestID(t *testing.T, sink *bridgeSink) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		lines := strings.Split(strings.TrimSpace(sink.text()), "\n")
		var m struct {
			Op    string `json:"op"`
			ReqID string `json:"request_id"`
		}
		if json.Unmarshal([]byte(lines[len(lines)-1]), &m) == nil && m.Op == "spawn" {
			return m.ReqID
		}
	}
	t.Fatal("o pedido não chegou à ponte")
	return ""
}

func spawnedLine(id string, pane int) []byte {
	return []byte(fmt.Sprintf(`{"ev":"spawned","request_id":%q,"pane_id":%d,"tab_id":1,"window_id":1}`, id, pane))
}

// Quem pediu desistiu: conta como falha e pode pedir outro igual. O atrasado é fechado, uma
// vez só, e não vira um terminal repetido.
func TestSpawnThatAnswersTooLateIsClosed(t *testing.T) {
	h, sink := lateSpawnHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := (&hubRestoreEnv{h: h}).Spawn(ctx, paneSpec{Kind: "cmd", ShellID: "cmd"}, "")
		done <- err
	}()
	id := requestID(t, sink)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("tinha que desistir")
	}
	h.fromBridge(spawnedLine(id, 41))
	if !strings.Contains(sink.text(), `"op":"kill"`) || !strings.Contains(sink.text(), `"pane_id":41`) {
		t.Fatalf("o terminal atrasado ficou aberto: %s", sink.text())
	}
	h.fromBridge(spawnedLine(id, 42))
	if strings.Contains(sink.text(), `"pane_id":42`) {
		t.Fatal("fechou um terminal que não era o atrasado")
	}
}

func TestSpawnSlowButInTimeIsKept(t *testing.T) {
	h, sink := lateSpawnHub(t)
	type out struct {
		pane int
		err  error
	}
	done := make(chan out, 1)
	go func() {
		p, err := (&hubRestoreEnv{h: h}).Spawn(context.Background(), paneSpec{Kind: "cmd", ShellID: "cmd"}, "")
		done <- out{p, err}
	}()
	id := requestID(t, sink)
	time.Sleep(50 * time.Millisecond)
	h.fromBridge(spawnedLine(id, 7))
	if r := <-done; r.err != nil || r.pane != 7 {
		t.Fatalf("%+v", r)
	}
	if strings.Contains(sink.text(), `"op":"kill"`) {
		t.Fatal("fechou um terminal bom")
	}
}

// A resposta e a desistência ao mesmo tempo: ou fica com quem pediu, ou é fechada.
func TestSpawnAnswerAndGiveUpAtOnce(t *testing.T) {
	for i := 0; i < 50; i++ {
		h, sink := lateSpawnHub(t)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := (&hubRestoreEnv{h: h}).Spawn(ctx, paneSpec{Kind: "cmd", ShellID: "cmd"}, "")
			done <- err
		}()
		id := requestID(t, sink)
		go cancel()
		h.fromBridge(spawnedLine(id, 9))
		err := <-done
		killed := strings.Contains(sink.text(), `"op":"kill"`)
		if (err == nil) == killed {
			t.Fatalf("erro=%v, fechado=%v", err, killed)
		}
		cancel()
	}
}

func TestSpawnErrorAfterGivingUpIsNotShown(t *testing.T) {
	h, _ := lateSpawnHub(t)
	ch := h.awaitSpawn("rsx")
	if _, ok := h.giveUpSpawn("rsx", ch); ok {
		t.Fatal("ainda não havia resposta")
	}
	c := h.add()
	for len(c.out) > 0 {
		<-c.out
	}
	h.fromBridge([]byte(`{"ev":"error","message":"spawn cmd (request rsx): falhou"}`))
	for len(c.out) > 0 {
		if m := string(<-c.out); strings.Contains(m, "rsx") {
			t.Fatal(m)
		}
	}
}

func TestSpawnFailsAtOnceWhenTheBridgeDies(t *testing.T) {
	h, sink := lateSpawnHub(t)
	done := make(chan error, 1)
	go func() {
		_, err := (&hubRestoreEnv{h: h}).Spawn(context.Background(), paneSpec{Kind: "cmd", ShellID: "cmd"}, "")
		done <- err
	}()
	requestID(t, sink)
	h.bridgeGone()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("sem ponte não há terminal")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("esperou a resposta de uma ponte que caiu")
	}
}

func TestRestoreRequestIDsAreUniqueAcrossEnvs(t *testing.T) {
	h, sink := lateSpawnHub(t)
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		before := len(sink.text())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = (&hubRestoreEnv{h: h}).Spawn(ctx, paneSpec{Kind: "cmd", ShellID: "cmd"}, "")
		}()
		for end := time.Now().Add(5 * time.Second); len(sink.text()) == before && time.Now().Before(end); {
			time.Sleep(2 * time.Millisecond)
		}
		id := requestID(t, sink)
		if seen[id] {
			t.Fatalf("id repetido: %s", id)
		}
		seen[id] = true
		cancel()
		<-done
	}
}
