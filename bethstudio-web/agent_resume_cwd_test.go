package main

import "testing"

// 2026-11-29: terminais WSL abertos em "/" (disco ainda não montado, ou
// `cd pasta && claude --resume` numa linha só) gravavam "/" na receita, e a
// restauração seguinte os abria fora da pasta da sessão.
func TestAttachAgentSessionsFixesRootCwd(t *testing.T) {
	specs := []paneSpec{
		{PaneID: 3, Kind: "wsl", Cwd: "/"},
		{PaneID: 4, Kind: "wsl", Cwd: "/mnt/kingston/outra/"},
		{PaneID: 5, Kind: "pwsh", Cwd: `C:\x\`},
	}
	recs := []agentRecord{
		{Agent: "claude", SessionID: "a", Pane: 3, Side: "wsl", Cwd: "/mnt/kingston/mcu/repo/mobi", At: 10},
		{Agent: "claude", SessionID: "b", Pane: 4, Side: "wsl", Cwd: "/mnt/kingston/mcu/repo/infra", At: 10},
		{Agent: "claude", SessionID: "c", Pane: 5, Side: "windows", Cwd: `C:\y`, At: 10},
	}
	out := attachAgentSessions(specs, recs)
	if out[0].Cwd != "/mnt/kingston/mcu/repo/mobi" {
		t.Fatalf("pasta \"/\" devia virar a da sessão: %q", out[0].Cwd)
	}
	if out[1].Cwd != "/mnt/kingston/outra/" {
		t.Fatalf("pasta de verdade fica como está: %q", out[1].Cwd)
	}
	if out[2].Cwd != `C:\x\` {
		t.Fatalf("Windows não muda: %q", out[2].Cwd)
	}
}
