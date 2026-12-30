package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	hatMain  = "aaaaaaaa-0000-4000-8000-000000000001" // a conversa da pessoa
	hatOther = "bbbbbbbb-0000-4000-8000-000000000002" // a que veio de dentro dela
)

// hatEnv: o ambiente que o Claude dá ao gancho (medido no 2.1.358).
func hatEnv(t *testing.T, sid, attended, entry string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", sid)
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", attended)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", entry)
	t.Setenv("CLAUDE_CODE_CHILD_SESSION", "1") // igual em todos: não serve de sinal
}

func TestHookModeOf(t *testing.T) {
	cases := []struct {
		name                 string
		envSID, envAtt, envE string
		args                 []string
		want                 hookMode
	}{
		{"interativa", hatMain, "1", "cli", nil, hookInteractive},
		{"claude -p", hatMain, "0", "sdk-cli", nil, hookPrint},
		{"SDK", hatMain, "0", "sdk-ts", nil, hookPrint},
		{"interativa aberta de dentro de um -p", hatMain, "1", "sdk-cli", nil, hookInteractive},
		{"segundo plano", hatMain, "0", "cli", nil, hookBackground},
		{"Claude antigo, sem a variável", hatMain, "", "sdk-cli", nil, hookInteractive},
		{"ambiente de outro Claude (.exe chamado do WSL)", hatOther, "0", "sdk-cli", []string{"--lado", "wsl"}, hookInteractive},
		{"WSL: -p", hatOther, "1", "cli", []string{"--lado", "wsl", "--modo", "0:sdk-cli"}, hookPrint},
		{"WSL: interativa", hatOther, "0", "sdk-cli", []string{"--lado", "wsl", "--modo", "1:cli"}, hookInteractive},
		{"WSL: Claude antigo", hatOther, "0", "sdk-cli", []string{"--lado", "wsl", "--modo", ":"}, hookInteractive},
		{"WSL: segundo plano", hatOther, "1", "cli", []string{"--modo", "0:cli"}, hookBackground},
		{"--modo sem valor", hatOther, "0", "sdk-cli", []string{"--modo"}, hookInteractive},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hatEnv(t, c.envSID, c.envAtt, c.envE)
			if got := hookModeOf(c.args, hatMain); got != c.want {
				t.Fatalf("modo %d, esperado %d", got, c.want)
			}
		})
	}
}

func TestAgentHookKeepsInteractiveSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_HOST_ID", "")
	t.Setenv("WEZTERM_PANE", "7")
	if err := os.WriteFile(filepath.Join(dir, "host.pid"), []byte("4242"), 0o644); err != nil {
		t.Fatal(err)
	}
	host, sess := hostIDIn(dir), filepath.Join(dir, "agent-sessions")
	file := agentRecordFile(sess, host, 7)
	hook := func(args []string, sid, ev string) {
		b, _ := json.Marshal(map[string]string{"session_id": sid, "cwd": `C:\p`, "hook_event_name": ev, "source": "startup"})
		agentHookMain(args, bytes.NewReader(b))
	}
	check := func(when, sid string, ended bool) {
		t.Helper()
		if r, ok := readAgentRecord(file); !ok || r.SessionID != sid || (r.Ended != 0) != ended || r.Pane != 7 {
			t.Fatalf("%s: registro do terminal %+v", when, r)
		}
	}
	count := func() int {
		fs, _ := filepath.Glob(filepath.Join(sess, "*.json"))
		return len(fs)
	}
	print := func(args []string, sid string) {
		hook(args, sid, "SessionStart")
		hook(args, sid, "SessionEnd")
	}

	// terminal sem nenhuma conversa: o -p também não vira a conversa dele
	hatEnv(t, hatOther, "0", "sdk-cli")
	print(nil, hatOther)
	if n := count(); n != 0 {
		t.Fatalf("o claude -p deixou %d registro(s)", n)
	}

	hatEnv(t, hatMain, "1", "cli")
	hook(nil, hatMain, "SessionStart")
	check("interativa", hatMain, false)

	hatEnv(t, hatOther, "0", "sdk-cli")
	print(nil, hatOther)
	check("depois do -p", hatMain, false)

	// `claude -p --resume` com o id da própria conversa aberta não a encerra
	hatEnv(t, hatMain, "0", "sdk-cli")
	print(nil, hatMain)
	check("depois do -p --resume", hatMain, false)

	// WSL: o ambiente é o de quem abriu o terminal; vale o --modo
	hatEnv(t, hatMain, "1", "cli")
	print([]string{"--lado", "wsl", "--modo", "0:sdk-cli"}, hatOther)
	check("depois do -p no WSL", hatMain, false)

	// segundo plano: guardado à parte, sem tomar o terminal, e encerrado no lugar certo
	hatEnv(t, hatOther, "0", "cli")
	hook(nil, hatOther, "SessionStart")
	check("durante o --bg", hatMain, false)
	if n := count(); n != 2 {
		t.Fatalf("o --bg devia ter registro próprio: %d arquivo(s)", n)
	}
	hatEnv(t, hatMain, "1", "cli")
	hook(nil, hatMain, "SessionEnd")
	check("pessoa saiu", hatMain, true)
	hatEnv(t, hatOther, "0", "cli")
	hook(nil, hatOther, "SessionEnd")
	check("fim do --bg", hatMain, true)
	fs, _ := filepath.Glob(filepath.Join(sess, "*-s-"+hatOther+".json"))
	if len(fs) != 1 {
		t.Fatalf("registro do --bg: %v", fs)
	}
	if r, ok := readAgentRecord(fs[0]); !ok || r.Ended == 0 || r.Pane != -1 {
		t.Fatalf("o --bg devia estar encerrado: %+v", r)
	}

	// a pessoa saiu e rodou um -p: a retomada continua com a conversa dela
	hatEnv(t, "cccccccc-0000-4000-8000-000000000003", "0", "sdk-cli")
	print(nil, "cccccccc-0000-4000-8000-000000000003")
	check("-p depois de sair", hatMain, true)

	// interativa nova, aberta de dentro de um -p (entrypoint herdado): registra
	hatEnv(t, hatOther, "1", "sdk-cli")
	hook(nil, hatOther, "SessionStart")
	check("interativa com entrypoint herdado", hatOther, false)
}

// Um `claude -p --resume <id>` não toma a vez do gancho da conversa aberta; sozinho,
// continua ouvindo como antes.
func TestPonteHookPrintKeepsTurn(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TEMP", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("BETHSTUDIO_PONTE_FILE", filepath.Join(tmp, "nao-existe.json"))
	run := func(attended, entry string) string {
		hatEnv(t, hatMain, attended, entry)
		var errOut bytes.Buffer
		if c := ponteHookMain(nil, strings.NewReader(`{"session_id":"`+hatMain+`"}`), &errOut); c != 0 {
			t.Fatalf("saiu %d", c)
		}
		b, _ := os.ReadFile(ponteHookGenFile(hatMain))
		return string(b)
	}
	p1 := run("0", "sdk-cli")
	p2 := run("0", "sdk-cli")
	if p1 == "" || p1 == p2 {
		t.Fatalf("o -p sozinho devia assumir a vez: %q %q", p1, p2)
	}
	i1 := run("1", "cli")
	if i1 == p2 || strings.HasSuffix(i1, ponteHookPrintGen) {
		t.Fatalf("a interativa devia assumir a vez: %q", i1)
	}
	if got := run("0", "sdk-cli"); got != i1 {
		t.Fatalf("o -p tomou a vez da conversa aberta: %q -> %q", i1, got)
	}
	if got := run("0", "cli"); got == i1 {
		t.Fatal("a sessão em segundo plano devia assumir a vez")
	}
}
