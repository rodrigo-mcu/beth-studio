package main

import (
	"fmt"
	"testing"
	"time"
)

func resetHomeState() {
	homeState.mu.Lock()
	homeState.pc, homeState.scanAt, homeState.notices = homePC{}, time.Time{}, nil
	homeState.mu.Unlock()
}

func TestHomeTopMemSumsByNameBiggestFirst(t *testing.T) {
	procs := map[int]*procInfo{
		1: {Name: "chrome.exe", Private: 300 << 20},
		2: {Name: "Chrome.exe", Private: 200 << 20},
		3: {Name: "vmmem", Private: 8 << 30},
		4: {Name: "node.exe", Private: 100 << 20},
		5: nil,
	}
	got := homeTopMem(procs, 2)
	if len(got) != 2 {
		t.Fatalf("esperava 2, veio %d", len(got))
	}
	if got[0].Name != "vmmem" || got[1].Count != 2 || got[1].Bytes != 500<<20 {
		t.Fatalf("ordem ou soma errada: %+v", got)
	}
}

func TestHomeNoteScanCountsConsoles(t *testing.T) {
	resetHomeState()
	defer resetHomeState()
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.Local)
	win := []apNode{{Name: "conhost"}, {Name: "openconsole"}, {Name: "bash"}, {Name: "conhost"}}
	homeNoteScan(win, map[int]*procInfo{}, SysStat{CommitUsed: 40, CommitLimit: 80, RAMAvail: 10, RAMTotal: 64}, now)
	v := homeSnapshot(now.Add(30 * time.Second))
	if !v.PC.Measured || v.PC.Procs != 4 || v.PC.Consoles != 3 || v.PC.CommitLimit != 80 {
		t.Fatalf("contagem errada: %+v", v.PC)
	}
	if v.Limits.CrashProcs != 676 || v.Limits.CrashConsoles != 122 || v.Limits.ProcsUrgent != procsUrgent {
		t.Fatalf("limites errados: %+v", v.Limits)
	}
	// varredura parada: a contagem não vale mais
	if v := homeSnapshot(now.Add(homeScanStale + time.Second)); v.PC.Measured {
		t.Fatalf("contagem velha continuou valendo: %+v", v.PC)
	}
}

func TestHomeNoticesNewestFirstAndCapped(t *testing.T) {
	resetHomeState()
	defer resetHomeState()
	base := time.Date(2026, 12, 15, 9, 0, 0, 0, time.Local)
	noteNoticeAt("", "  ", base) // vazio não entra
	for i := 0; i < homeNoticesMax+5; i++ {
		noteNoticeAt(fmt.Sprintf("aviso %d", i), "texto", base.Add(time.Duration(i)*time.Minute))
	}
	v := homeSnapshot(base.Add(time.Hour))
	if len(v.Notices) != homeNoticesMax {
		t.Fatalf("esperava %d avisos, veio %d", homeNoticesMax, len(v.Notices))
	}
	if v.Notices[0].Title != fmt.Sprintf("aviso %d", homeNoticesMax+4) || v.Notices[len(v.Notices)-1].Title != "aviso 5" {
		t.Fatalf("ordem errada: primeiro %q, último %q", v.Notices[0].Title, v.Notices[len(v.Notices)-1].Title)
	}
}
