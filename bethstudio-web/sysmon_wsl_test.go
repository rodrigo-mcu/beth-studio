package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// wslOut monta a saída da parte dos processos: cada linha "pid pai início ticks páginas nome".
func wslOut(uptime string, procs []string, tail string) string {
	return "PROCS " + uptime + " 0-3 900\nP " + strings.Join(procs, "\nP ") + "\n" + tail
}

func wslFind(top []LinuxProc, pid int) *LinuxProc {
	for i := range top {
		if top[i].PID == pid {
			return &top[i]
		}
	}
	return nil
}

const wslTail = "PICK 10 11 12\nCWDS\n" +
	"crw-rw-rw- 1 0 0 1, 3 Jan  1 10:00 /dev/null\n" +
	"lrwxrwxrwx 1 1000 1000 0 Jan  1 10:00 /proc/10/cwd -> /home/ana/meu projeto\n" +
	"ls: cannot read symbolic link '/proc/12/cwd': Permission denied\n" +
	"lrwxrwxrwx 1 0 0 0 Jan  1 10:00 /proc/12/cwd\n" +
	"ARGS\n==> /proc/10/cmdline <==\n/usr/bin/node\x01/home/ana/app/node_modules/.bin/vite\x01--port\x015173\x01\n" +
	"==> /proc/11/cmdline <==\nbash\x01-c\x01linha um\n==> isto não é cabeçalho\nlinha três\x01\n" +
	"==> /proc/12/cmdline <==\n\n==> /dev/null <==\n\nEND\n"

func TestWSLParseProcs(t *testing.T) {
	sys, rest := splitWSLProbe("Mem: 1 2 3\n0.1 0.2 0.3 1/2 3\n" + wslOut("1000.50", []string{
		"1 0 2 50 100 systemd", "10 1 5000 700 2000 MainThread", "11 10 6000 1 10 nome (com) espaço)", "12 1 9 3 0 kworker/u8:1",
		"lixo", "13 1 x 3 0 quebrado",
	}, wslTail))
	if sys != "Mem: 1 2 3\n0.1 0.2 0.3 1/2 3\n" {
		t.Fatalf("parte do sistema: %q", sys)
	}
	v := parseWSLProcs(rest)
	if !v.Whole || v.CPUs != 4 || v.Uptime != 1000.5 || v.Self != 900 || len(v.Procs) != 4 {
		t.Fatalf("probe: %+v", v)
	}
	p := v.Procs[1]
	if p.PID != 10 || p.PPID != 1 || p.Start != 5000 || p.Ticks != 700 || p.RSS != 2000*4096 || p.Cwd != "/home/ana/meu projeto" || len(p.Args) != 4 {
		t.Fatalf("node: %+v", p)
	}
	if name, short, _ := describeArgs(p.Comm, p.Args, p.Cut); name != "node" || short != "…/.bin/vite --port 5173" {
		t.Fatalf("resumo: %q %q", name, short)
	}
	p = v.Procs[2]
	if p.Comm != "nome (com) espaço)" || len(p.Args) != 3 || p.Args[2] != "linha um ==> isto não é cabeçalho linha três" {
		t.Fatalf("nome e comando com quebra de linha: %+v", p)
	}
	if p = v.Procs[3]; p.Cwd != "" || p.Args != nil {
		t.Fatalf("sem permissão e sem comando: %+v", p)
	}
	for in, want := range map[string]int{"0-23": 24, "0": 1, "0-3,8-11": 8, "-": 0, "": 0, "3-1": 0} {
		if got := parseCPUList(in); got != want {
			t.Errorf("parseCPUList(%q) = %d, quero %d", in, got, want)
		}
	}
	// distro sem awk: só a memória
	if v := parseWSLProcs("PROCS 5.0 0-3 900\n\nCWDS\nARGS\n\nEND\n"); v.Whole || len(v.Procs) != 0 {
		t.Fatalf("sem awk: %+v", v)
	}
}

func TestWSLCPUNow(t *testing.T) {
	a := parseWSLProcs(wslOut("1000", []string{"10 1 100 5000 10 node", "11 1 100 800 10 volta", "12 1 100 70 10 reusado", "13 1 100 40 10 parado"}, "PICK\n"))
	top, _, m := (*wslMeterState)(nil).step(a, nil)
	for _, p := range top {
		if p.CPU != nil {
			t.Fatalf("primeira coleta com número: %+v", p)
		}
	}
	if b, _ := json.Marshal(top[0]); strings.Contains(string(b), `"cpu"`) {
		t.Fatalf("JSON da primeira coleta: %s", b)
	}
	b := parseWSLProcs(wslOut("1005", []string{
		"10 1 100 6000 10 node",       // 10 s de CPU em 5 s de 4 núcleos = 50%
		"11 1 100 700 10 volta",       // contador voltou
		"12 1 100300 100 10 reusado",  // mesmo PID, outro processo: 1 s desde que nasceu = 5%
		"13 1 100 40 10 parado",       // 0%
		"14 1 200 90000 10 não visto", // antigo, mas a coleta anterior não o viu
		"900 1 100400 50 10 sh", "901 900 100400 50 10 awk",
	}, "PICK\n"))
	top, _, m2 := m.step(b, nil)
	want := map[int]float64{10: 50, 12: 5, 13: 0}
	for _, p := range top {
		w, ok := want[p.PID]
		if ok != (p.CPU != nil) || ok && math.Abs(*p.CPU-w) > 0.01 {
			t.Errorf("pid %d: cpu %v, quero %v (%v)", p.PID, p.CPU, w, ok)
		}
	}
	if top[0].PID != 10 || wslFind(top, 900) != nil || wslFind(top, 901) != nil || wslFind(top, 14) == nil {
		t.Fatalf("ordem, ou a própria coleta na lista: %+v", top)
	}
	// VM reiniciada e coleta velha demais: sem número
	for _, up := range []string{"20", "1100", "1005.1"} {
		c := parseWSLProcs(wslOut(up, []string{"10 1 100 7000 10 node"}, "PICK\n"))
		if top, _, _ := m2.step(c, nil); top[0].CPU != nil {
			t.Errorf("uptime %s: %v", up, *top[0].CPU)
		}
	}
	// nunca passa de 100%
	c := parseWSLProcs(wslOut("1010", []string{"10 1 100 99000 10 node"}, "PICK\n"))
	if top, _, _ := m2.step(c, nil); *top[0].CPU != 100 {
		t.Errorf("teto: %v", *top[0].CPU)
	}
	if got := m.baseline(); !strings.Contains(got, "10 100 5000\n") || strings.Count(got, "\n") != 4 {
		t.Errorf("baseline: %q", got)
	}
	if (*wslMeterState)(nil).baseline() != "" {
		t.Error("baseline da primeira coleta")
	}
}

func TestWSLOutputCut(t *testing.T) {
	full := wslOut("1000", []string{"1 0 2 50 100 systemd", "10 1 5000 700 2000 MainThread", "11 10 6000 1 10 bash"}, wslTail)
	for i := range full { // nenhum corte trava nem vira lista inteira antes da hora
		if v := parseWSLProcs(full[:i]); v.Whole && !strings.Contains(full[:i], "\nPICK") {
			t.Fatalf("corte em %d virou lista inteira", i)
		}
	}
	_, _, m := (*wslMeterState)(nil).step(parseWSLProcs(full), nil)
	// cortada depois da lista: nome e pasta vêm da coleta anterior
	cut := wslOut("1005", []string{"10 1 5000 800 2000 MainThread"}, "PICK 10\nCWDS\n")
	top, _, _ := m.step(parseWSLProcs(cut), nil)
	if top[0].Name != "node" || top[0].Cwd != "/home/ana/meu projeto" || top[0].CPU == nil {
		t.Fatalf("corte nos comandos: %+v", top[0])
	}
}

func TestWSLTopUnionAndPrograms(t *testing.T) {
	var a, b []string
	for i := range 40 { // gastam CPU, pouca memória
		a = append(a, fmt.Sprintf("%d 1 100 0 1 cpu%d", 100+i, i))
		b = append(b, fmt.Sprintf("%d 1 100 %d 1 cpu%d", 100+i, 10+i, i))
	}
	for i := range 40 { // memória, sem CPU
		s := fmt.Sprintf("%d 1 100 5 %d mem%d", 200+i, 1000+i, i)
		a, b = append(a, s), append(b, s)
	}
	for i := range 50 { // muitos iguais, cada um pequeno
		a = append(a, fmt.Sprintf("%d 1 100 0 2 MainThread", 300+i))
		b = append(b, fmt.Sprintf("%d 1 100 4 2 MainThread", 300+i))
	}
	tail := "PICK 300\nCWDS\nARGS\n==> /proc/300/cmdline <==\nnode\x01a.js\x01\n\n==> /dev/null <==\n\nEND\n"
	_, _, m := (*wslMeterState)(nil).step(parseWSLProcs(wslOut("1000", a, tail)), nil)
	top, progs, _ := m.step(parseWSLProcs(wslOut("1005", b, tail)), nil)
	n := map[string]int{}
	for _, p := range top {
		n[strings.TrimRight(p.Comm, "0123456789")]++
	}
	if n["cpu"] != 15 || n["mem"] != 15 || n["MainThread"] != wslGroupKids {
		t.Fatalf("união: %v", n)
	}
	// 50 × 4 ticks = 2 s em 5 s de 4 núcleos = 10%, com todos, não só os da lista
	if len(progs) != 1 || progs[0].Name != "node" || progs[0].Count != 50 || progs[0].RSS != 100*4096 || math.Abs(*progs[0].CPU-10) > 0.01 {
		t.Fatalf("soma: %+v", progs)
	}
}

func TestWSLPaneOfProcess(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	nodes := []apNode{ // início em unix; a VM ligou 1000 s antes
		{PID: 10, PPID: 1, Name: "-bash", Start: now.Unix() - 900, Pane: 7, HasPane: true},
		{PID: 20, PPID: 10, Name: "node", Start: now.Unix() - 800},
		{PID: 30, PPID: 1, Name: "redis", Start: now.Unix() - 800},
		{PID: 40, PPID: 10, Name: "velho", Start: now.Unix() - 700},
	}
	v := parseWSLProcs(wslOut("1000", []string{"10 1 10000 1 1 bash", "20 10 20000 1 1 node", "21 20 99900 1 1 filho", "30 1 20000 1 1 redis", "40 1 99000 1 1 outro"}, "PICK\n"))
	top, _, _ := (*wslMeterState)(nil).step(v, wslPaneFinder(nodes, v, now))
	for pid, want := range map[int]int{10: 7, 20: 7, 21: 7, 30: -1, 40: -1} {
		got := -1
		if p := wslFind(top, pid); p.Pane != nil {
			got = *p.Pane
		}
		if got != want {
			t.Errorf("pid %d no terminal %d, quero %d", pid, got, want)
		}
	}
}

func TestWSLTop3ForPhone(t *testing.T) {
	t.Cleanup(func() { wslScans = map[string]wslScan{} })
	wslScans = map[string]wslScan{}
	now := time.Now()
	node := func(pid int, name, cmd string, cpu float64, mem uint64) apNode {
		return apNode{PID: pid, Name: name, Cmd: cmd, Start: 1000, CPUSec: cpu, Mem: mem}
	}
	noteWSLScan(map[string][]apNode{"Debian": {node(1, "a", "", 10, 5), node(2, "mainthread", "/usr/bin/node x --senha y", 0, 9)}}, now.Add(-10*time.Second))
	if c, m := wslTop3(now, 4); len(c) != 0 || len(m) != 2 {
		t.Fatalf("primeira varredura: %v %v", c, m)
	}
	noteWSLScan(map[string][]apNode{"Debian": {node(1, "a", "", 14, 5), node(2, "mainthread", "/usr/bin/node x --senha y", 20, 9), node(3, "b", "", 50, 1), node(4, "c", "", 1, 2)}}, now)
	c, m := wslTop3(now, 4)
	if len(c) != 2 || c[0].Name != "node" || *c[0].CPU != 50 || *c[1].CPU != 10 || len(m) != 3 || m[0].Name != "node" || m[2].Name != "c" {
		t.Fatalf("top 3: %+v %+v", c, m)
	}
	noteWSLScan(nil, now) // distro que sumiu
	if c, m := wslTop3(now, 4); len(c)+len(m) != 0 {
		t.Fatal("distro parada ainda aparece")
	}
}

func TestMaskArgs(t *testing.T) {
	// tudo aqui é inventado; "XSEGREDOX" não pode sobrar em lugar nenhum
	hide := [][]string{
		{"app", "--password", "XSEGREDOX"}, {"app", "--password=XSEGREDOX"}, {"app", "--db-password", "XSEGREDOX com espaço"},
		{"app", "--senha", "XSEGREDOX"}, {"app", "--api-key=XSEGREDOX"}, {"app", "--apiKey", "XSEGREDOX"}, {"app", "-token", "XSEGREDOX"},
		{"env", "GITHUB_TOKEN=XSEGREDOX", "app"}, {"docker", "run", "-e", "POSTGRES_PASSWORD=XSEGREDOX", "db"},
		{"docker", "run", "--env=DB_PASS=XSEGREDOX", "db"}, {"app", "AWS_SECRET_ACCESS_KEY=a/XSEGREDOX"},
		{"mysql", "-uroot", "-pXSEGREDOX"}, {"/usr/bin/mysqldump", "-p", "XSEGREDOX", "db"}, {"sshpass", "-p", "XSEGREDOX", "ssh", "h"}, {"sshpass", "-pXSEGREDOX", "ssh"},
		{"redis-cli", "-a", "XSEGREDOX"}, {"curl", "-u", "ana:XSEGREDOX", "http://h"}, {"curl", "-uana:XSEGREDOX", "http://h"}, {"curl", "-d", "k=XSEGREDOX"},
		{"curl", "-H", "Authorization: Bearer XSEGREDOX"}, {"curl", "-H", "X-Api-Key: XSEGREDOX"}, {"curl", "-H", "Cookie: a=1; sid=XSEGREDOX"},
		{"psql", "postgres://ana:XSEGREDOX@h/db"}, {"psql", "postgres://ana:a/XSEGREDOX@h/db"}, {"git", "clone", "https://XSEGREDOX@github.com/a/b"},
		{"app", "https://h/p?x=1&sig=XSEGREDOX"}, {"app", "https://h/cb#access_token=XSEGREDOX"}, {"app", `{"user":"a","password":"XSEGREDOX"}`},
		{"bash", "-c", "export TOKEN=XSEGREDOX; app"}, {"bash", "-c", `PASSWORD="um XSEGREDOX dois" app`}, {"bash", "-c", "mysql -u root -pXSEGREDOX db"},
		{"bash", "-c", "app --password XSEGREDOX --x"}, {"bash", "-c", "app --password 'a XSEGREDOX'"}, {"bash", "-c", "echo XSEGREDOX | sudo -S ls"}, {"bash", "-c", "sudo -S ls <<< XSEGREDOX"},
		{"bash", "-c", `curl -H "Authorization: Basic XSEGREDOX" http://h`}, {"docker", "login", "-u", "a", "-p", "XSEGREDOX"},
		{"app", "sk-ant-XSEGREDOX"}, {"app", "ghp_XSEGREDOX"}, {"app", "-----BEGIN PRIVATE KEY----- XSEGREDOX"}, {"app", "eyJhbGciOi.XSEGREDOX.abc"},
		{"app", "a8f3XSEGREDOX9c0d1e2f3a4b"}, {"app --password XSEGREDOX"}, {"smbclient", "-U", "ana%XSEGREDOX"},
	}
	for _, argv := range hide {
		if got := strings.Join(maskArgs(argv), " "); strings.Contains(got, "XSEGREDOX") || !strings.Contains(got, secretMask) {
			t.Errorf("%q -> %q", argv, got)
		}
	}
	keep := [][]string{
		{"node", "/home/ana/app/server.js", "--port", "5173"}, {"claude", "--model", "claude-opus-5-6", "--dangerously-skip-permissions"},
		{"codex", "--dangerously-bypass-approvals-and-sandbox", "faz isso"}, {"git", "log", "--author", "ana"}, {"app", "--max-tokens", "4096"},
		{"docker", "run", "-p", "8080:80", "web"}, {"mysql", "--port", "3306", "-P", "3307"}, {"bash", "-c", "cd /tmp && PWD=/tmp ls -la"},
		{"clang-tidy", "-p", "build", "src/main.cpp"}, {"python3", "-m", "http.server", "8000"}, {"ssh", "ana@servidor"}, {"app", "http://localhost:3000/painel"},
	}
	for _, argv := range keep {
		if got := maskArgs(argv); strings.Join(got, "|") != strings.Join(argv, "|") {
			t.Errorf("mudou sem precisar: %q -> %q", argv, got)
		}
	}
	// cortado no meio: o último pedaço não aparece
	if _, short, full := describeArgs("app", []string{"app", "--x", "metade-de-alg"}, true); strings.Contains(short+full, "metade") {
		t.Errorf("fim cortado à vista: %q", full)
	}
	if name, short, _ := describeArgs("nginx", []string{"nginx: worker process"}, false); name != "nginx" || short != "worker process" {
		t.Errorf("título trocado: %q %q", name, short)
	}
	if name, _, _ := describeArgs("2.1.330", []string{"claude"}, false); name != "claude" {
		t.Errorf("claude: %q", name)
	}
}
