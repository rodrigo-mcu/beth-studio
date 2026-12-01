package main

import (
	"testing"
	"time"
)

// A gravação segura a trava enquanto espera o disco; quem lê a ponte não espera junto.
func TestSpawnedMapDoesNotWaitForASave(t *testing.T) {
	st := &settingsStore{}
	st.load(t.TempDir())
	st.spawnedMap()
	st.mu.Lock()
	defer st.mu.Unlock()
	done := make(chan struct{})
	go func() { st.spawnedMap(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("spawnedMap esperou a trava")
	}
}
