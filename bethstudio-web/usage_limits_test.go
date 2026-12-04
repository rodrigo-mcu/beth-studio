package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const cxLine = `{"timestamp":"2026-11-30T22:46:31.813Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":{"used_percent":9,"window_minutes":300,"resets_at":1796084483},"secondary":{"used_percent":12.5,"window_minutes":10080,"resets_at":1796147882},"plan_type":"plus"}}}`

func TestParseCodexLine(t *testing.T) {
	s, ok := parseCodexLine([]byte(cxLine))
	if !ok || s.Primary.UsedPct != 9 || s.Primary.WindowMin != 300 || s.Second.UsedPct != 12.5 || s.Second.ResetsAt != 1796147882 || s.Plan != "plus" {
		t.Fatalf("%+v %v", s, ok)
	}
	if s.At != time.Date(2026, 11, 30, 22, 46, 31, 0, time.UTC).Unix() {
		t.Fatal("timestamp", s.At)
	}
	for _, bad := range []string{``, `{"type":"event_msg"`, cxLine[:80], `{"payload":{"type":"agent_message","rate_limits":null}}`,
		`{"payload":{"type":"token_count","rate_limits":null}}`} {
		if _, ok := parseCodexLine([]byte(bad)); ok {
			t.Fatalf("aceitou %q", bad)
		}
	}
}

func TestLastCodexSampleSkipsPartialAndNull(t *testing.T) {
	old := strings.Replace(cxLine, `"used_percent":9`, `"used_percent":3`, 1)
	data := old + "\n" + cxLine + "\n" + `{"payload":{"type":"token_count","rate_limits":null}}` + "\n" + cxLine[:60]
	s, ok := lastCodexSample([]byte(data))
	if !ok || s.Primary.UsedPct != 9 {
		t.Fatalf("%+v %v", s, ok)
	}
	if _, ok := lastCodexSample([]byte("lixo\n")); ok {
		t.Fatal("sem amostra deveria falhar")
	}
}

func TestNormWindow(t *testing.T) {
	w := &ulWin{UsedPct: 71, ResetsAt: 1000}
	if n := normWindow(w, 999); n.Expired || n.UsedPct != 71 {
		t.Fatalf("%+v", n)
	}
	if n := normWindow(w, 1000); !n.Expired || n.UsedPct != 0 {
		t.Fatalf("%+v", n)
	}
	if w.UsedPct != 71 || w.Expired {
		t.Fatal("alterou o original")
	}
	if normWindow(nil, 1) != nil {
		t.Fatal("nil")
	}
}

func TestTailBytesDropsCutLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.jsonl")
	body := strings.Repeat("x", 500) + "\n" + cxLine + "\n"
	os.WriteFile(p, []byte(body), 0o600)
	b, err := tailBytes(p, int64(len(cxLine))+10)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lastCodexSample(b); !ok {
		t.Fatalf("%q", b)
	}
	b, _ = tailBytes(p, 10) // cai no meio da linha: nada completo
	if len(b) != 0 {
		t.Fatalf("%q", b)
	}
}

func TestCodexRootEntryPicksNewestAndClassifies(t *testing.T) {
	root := t.TempDir()
	day := filepath.Join(root, "sessions", "2026", "11", "30")
	os.MkdirAll(day, 0o755)
	older := strings.Replace(cxLine, `"2026-11-30T22:46:31.813Z"`, `"2026-11-30T10:00:00.000Z"`, 1)
	older = strings.Replace(older, `"used_percent":9`, `"used_percent":1`, 1)
	os.WriteFile(filepath.Join(day, "rollout-a.jsonl"), []byte(older+"\n"), 0o600)
	os.WriteFile(filepath.Join(day, "rollout-b.jsonl"), []byte(cxLine+"\n"+cxLine[:50]), 0o600)
	os.WriteFile(filepath.Join(day, "notes.txt"), []byte("x"), 0o600)
	now := int64(1796084483 - 600)
	e, ok := codexRootEntry(root, "Windows", now)
	if !ok || e.Short == nil || e.Long == nil || e.Short.UsedPct != 9 || e.Long.UsedPct != 12.5 || !e.Exact || e.Provider != "codex" {
		t.Fatalf("%+v %v", e, ok)
	}
	// janela de 5h já renovada, a semanal não
	e, _ = codexRootEntry(root, "Windows", 1796084483+10)
	if !e.Short.Expired || e.Short.UsedPct != 0 || e.Long.Expired {
		t.Fatalf("%+v %+v", e.Short, e.Long)
	}
	if _, ok := codexRootEntry(t.TempDir(), "x", now); ok {
		t.Fatal("raiz vazia")
	}
}

func TestParseClaudeTap(t *testing.T) {
	js := `{"account":"default","ts":1000,"five_hour":{"used_percentage":23.5,"resets_at":2000},"seven_day":{"used_percentage":41.2,"resets_at":900}}`
	e, ok := parseClaudeTap([]byte(js), 1500)
	if !ok || e.Short.UsedPct != 23.5 || e.Short.WindowMin != 300 || e.Short.Expired || !e.Long.Expired || !e.Exact || e.At != 1000 {
		t.Fatalf("%+v %v", e, ok)
	}
	for _, bad := range []string{`{`, `{"account":"x"}`, ``} {
		if _, ok := parseClaudeTap([]byte(bad), 1); ok {
			t.Fatalf("aceitou %q", bad)
		}
	}
}

func TestClaudeTapEntriesReadsPerAccount(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "claude-limits-default.json"), []byte(`{"account":"default","ts":1,"five_hour":{"used_percentage":10,"resets_at":99999}}`), 0o600)
	os.WriteFile(filepath.Join(d, "claude-limits-work.json"), []byte(`{"account":"work","ts":1,"seven_day":{"used_percentage":50,"resets_at":99999}}`), 0o600)
	os.WriteFile(filepath.Join(d, "claude-limits-bad.json"), []byte(`{`), 0o600)
	es := claudeTapEntries(d, 5)
	if len(es) != 2 || es[0].Account != "default" || es[1].Account != "work" || es[1].Long.UsedPct != 50 {
		t.Fatalf("%+v", es)
	}
}

func TestLimitLogLineHasOnlyNumbers(t *testing.T) {
	got := limitLogLine(ulEntry{Provider: "claude"}, "5h", &ulWin{UsedPct: 71.9})
	if got != "LIMITE claude 5h=71%" {
		t.Fatal(got)
	}
	got = limitLogLine(ulEntry{Provider: "claude", Account: "work"}, "sem", &ulWin{UsedPct: 3})
	if got != "LIMITE claude(work) sem=3%" {
		t.Fatal(got)
	}
}
