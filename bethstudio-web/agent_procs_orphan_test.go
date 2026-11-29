package main

import "testing"

// Sobras de agente no Windows cujo pai já saiu (visto em 2026-11-29: tail -F e
// grep de acompanhamento de build, abertos a cada 30 min, e bash de comando do
// Claude Code vivos desde outubro).
func TestAPCandidatesOrphans(t *testing.T) {
	nodes := []apNode{
		// bash de comando do Claude Code, órfão, com um vite embaixo
		{PID: 100, PPID: 9, Name: "bash", Start: 1000,
			Cmd: `"C:\Program Files\Git\bin\bash.exe" -c "source /c/Users/x/.claude/shell-snapshots/snapshot-bash-1-a.sh 2>/dev/null || true && eval 'npx vite'"`},
		{PID: 101, PPID: 100, Name: "node", Cmd: "node vite", Start: 1001},
		// bash de comando órfão, sozinho
		{PID: 110, PPID: 8, Name: "bash", Start: 1000,
			Cmd: `"C:\Program Files\Git\bin\bash.exe" -c "source /c/Users/x/.claude/shell-snapshots/snapshot-bash-2-b.sh && sleep 999"`},
		// tail -F e grep órfãos do Git Bash
		{PID: 120, PPID: 7, Name: "tail", Start: 1000,
			Cmd: `"C:\Program Files\Git\usr\bin\tail.exe" -n0 -F /c/Users/x/AppData/Local/Temp/claude/f0/b8/tasks/abc.output`},
		{PID: 121, PPID: 7, Name: "grep", Start: 1000, Cmd: `"C:\Program Files\Git\usr\bin\grep.exe" --line-buffered -E "FAIL"`},
		// órfãos que não são de agente: ficam de fora
		{PID: 130, PPID: 6, Name: "cmd", Start: 1000, Cmd: `"C:\Windows\System32\cmd.exe" /c "C:\Users\x\AppData\Local\whatsapp-mcp\daemon.cmd"`},
		{PID: 131, PPID: 6, Name: "csrss", Start: 1000},
		{PID: 132, PPID: 6, Name: "bash", Start: 1000, Cmd: `"C:\Program Files\Git\bin\bash.exe" --login -i`},
		// PID do pai reciclado (pai mais novo que o filho) conta como órfão
		{PID: 140, PPID: 141, Name: "tail", Start: 1000, Cmd: `C:\Program Files\Git\usr\bin\tail.exe -f x.log`},
		{PID: 141, PPID: 1, Name: "explorer", Start: 5000},
	}
	c := apCandidates(nodes)
	want := map[int]int{101: 100, 110: 110, 120: 120, 121: 121, 140: 140}
	if len(c) != len(want) {
		t.Fatalf("candidatos %v, queria %v", c, want)
	}
	for pid, owner := range want {
		if c[pid] != owner {
			t.Fatalf("pid %d: dono %d, queria %d (%v)", pid, c[pid], owner, c)
		}
	}
}
