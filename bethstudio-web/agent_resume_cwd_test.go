package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A retomada entra na pasta onde a sessão começou: `claude --resume` procura a
// conversa pela pasta do projeto, e o terminal pode estar noutra.
func TestResumeUsesSessionStartFolder(t *testing.T) {
	old := sessionStartCwd
	sessionStartCwd = func(string) string { return `C:\repo\do-jsonl` }
	t.Cleanup(func() { sessionStartCwd = old })

	specs := []paneSpec{
		{PaneID: 1, Kind: "wsl", Cwd: "/home/u"},
		{PaneID: 2, Kind: "powershell", Cwd: `C:\Users\u`},
		{PaneID: 3, Kind: "cmd", Cwd: `C:\x`},
	}
	recs := []agentRecord{
		{Agent: "claude", SessionID: "aaaaaaaa-1111", Pane: 1, Cwd: "/mnt/c/mcu/repo/app", Side: "wsl", At: 1},
		{Agent: "claude", SessionID: "bbbbbbbb-2222", Pane: 2, Cwd: `C:\mcu\repo\beth`, Side: "windows", At: 1},
		{Agent: "claude", SessionID: "cccccccc-3333", Pane: 3, Side: "windows", At: 1}, // sem pasta no registro
	}
	specs = attachAgentSessions(specs, recs)
	if specs[0].Resume.Cwd != "/mnt/c/mcu/repo/app" {
		t.Fatalf("receita: %+v", specs[0].Resume)
	}
	offers := resumeOffers(specs, map[int]int{1: 11, 2: 12, 3: 13})
	want := map[int]string{
		11: "cd '/mnt/c/mcu/repo/app' && ",
		12: `Set-Location -LiteralPath 'C:\mcu\repo\beth'; `,
		13: `cd /d "C:\repo\do-jsonl" && `, // do .jsonl
	}
	for _, o := range offers {
		if got := resumeCdPrefix(o.Kind, o.SessionCwd, o.Cwd); got != want[o.PaneID] {
			t.Fatalf("pane %d: %q", o.PaneID, got)
		}
	}
	// mesma pasta, lado trocado, aspas: nada antes do comando
	for _, c := range [][3]string{
		{"wsl", "/home/u/", "/home/u"},
		{"wsl", `C:\x`, "/home"},
		{"powershell", "/home/u", `C:\`},
		{"powershell", `C:\it's`, `C:\`},
		{"other", `C:\x`, `C:\`},
	} {
		if got := resumeCdPrefix(c[0], c[1], c[2]); got != "" {
			t.Fatalf("%v: %q", c, got)
		}
	}
}

func TestJsonlFirstCwd(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(p, []byte(`{"type":"summary"}`+"\n"+`{"type":"user","cwd":"C:\\mcu\\repo\\beth"}`+"\n"), 0o600)
	if got := jsonlFirstCwd(p); got != `C:\mcu\repo\beth` {
		t.Fatalf("%q", got)
	}
}
