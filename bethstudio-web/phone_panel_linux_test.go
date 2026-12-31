//go:build linux

package main

import "testing"

func TestPhonePanelCPUTotal(t *testing.T) {
	b, n, ok := parseCPUTotal("cpu  10 0 10 70 10 0 0 0 5 5\ncpu0 1 1 1 1\n")
	if !ok || b != 20 || n != 100 {
		t.Fatal(b, n, ok)
	}
	if _, _, ok := parseCPUTotal("intr 1 2"); ok {
		t.Fatal("linha errada")
	}
}
