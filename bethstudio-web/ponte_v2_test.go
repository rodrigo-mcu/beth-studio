package main

// Testes da ponte v2 (docs/superpowers/specs/2026-12-03-ponte-v2-design.md):
// entrega garantida, reenvio idempotente, aviso de atraso, diagnóstico,
// descoberta do Studio pelo programa Linux e registro nativo no WSL.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func ponteV2Hub(t *testing.T) (*ponteHub, *time.Time, *[]string) {
	t.Helper()
	h := newPonteHub()
	now := ponteTestClock(h)
	var mu sync.Mutex
	var logs []string
	h.logf = func(format string, args ...any) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	return h, now, &logs
}

func ponteBoxOf(h *ponteHub, id string) []ponteBoxMsg {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ponteBoxMsg(nil), h.box[id]...)
}

// O /wait do protocolo 2 não tira da caixa: o que não foi confirmado volta; o
// confirmado fica até a leitura. A quem está ligado não vai aviso.
func TestPonteV2ConfirmaReentregaELeitura(t *testing.T) {
	h, now, logs := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, err := h.send(a.ID, "B", "oi")
	if err != nil || m.State != "enviada" {
		t.Fatalf("envio: %+v %v", m, err)
	}
	ctx := context.Background()
	q, _ := h.waitV2(ctx, b.ID, 2, 0, nil)
	if len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("primeira oferta: %+v", q)
	}
	// logo depois, sem confirmação: ainda "em voo", não repete
	if q, _ := h.waitV2(ctx, b.ID, 2, 0, nil); len(q) != 0 {
		t.Fatalf("repetiu em voo: %+v", q)
	}
	// a resposta se perdeu: passado o prazo, volta
	*now = now.Add(ponteInFlight + time.Second)
	if q, _ := h.waitV2(ctx, b.ID, 2, 0, nil); len(q) != 1 {
		t.Fatalf("não reentregou: %+v", q)
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "PONTE REENTREGA msg=#") {
		t.Fatalf("sem PONTE REENTREGA no log: %q", *logs)
	}
	// confirmou: entregue, continua na caixa até ler
	if q, _ := h.waitV2(ctx, b.ID, 2, 0, []int64{m.ID}); len(q) != 0 {
		t.Fatalf("confirmada voltou: %+v", q)
	}
	if box := ponteBoxOf(h, b.ID); len(box) != 1 || !box[0].Got {
		t.Fatalf("caixa depois de confirmar: %+v", box)
	}
	if e := h.estado(a.ID); len(e) != 1 || e[0].State != "entregue" {
		t.Fatalf("estado entregue: %+v", e)
	}
	h.ack(b.ID, m.ID)
	if box := ponteBoxOf(h, b.ID); len(box) != 0 {
		t.Fatalf("lida ficou na caixa: %+v", box)
	}
	if e := h.estado(a.ID); len(e) != 1 || e[0].State != "lida" {
		t.Fatalf("estado lida: %+v", e)
	}
	if box := ponteBoxOf(h, a.ID); len(box) != 0 {
		t.Fatalf("destino ligado gerou aviso: %+v", box)
	}
}

// Entregue a um processo que morreu antes de o modelo ler: o processo novo
// do mesmo agente recebe de novo.
func TestPonteV2ProcessoNovoRecebeDeNovo(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, _ := h.send(a.ID, "B", "oi")
	ctx := context.Background()
	h.waitV2(ctx, b.ID, 2, 0, nil)
	h.waitV2(ctx, b.ID, 2, 0, []int64{m.ID})
	b2 := h.register("cc-b", "B", "wsl", "/b", 3) // /mcp, --resume, Claude reaberto
	q, err := h.waitV2(ctx, b2.ID, 3, 0, nil)
	if err != nil || len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("processo novo: %+v %v", q, err)
	}
}

// A leitura pode chegar antes da confirmação (o modelo leu enquanto o laço
// ainda não tinha confirmado): sai da caixa e vira lida.
func TestPonteV2LeituraAntesDaConfirmacao(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, _ := h.send(a.ID, "B", "oi")
	h.waitV2(context.Background(), b.ID, 2, 0, nil)
	h.ack(b.ID, m.ID)
	if box := ponteBoxOf(h, b.ID); len(box) != 0 {
		t.Fatalf("caixa: %+v", box)
	}
	if e := h.estado(a.ID); len(e) != 1 || e[0].State != "lida" {
		t.Fatalf("estado: %+v", e)
	}
	// e a leitura não tira o que nunca foi oferecido
	m2, _ := h.send(a.ID, "B", "outra")
	h.ack(b.ID, m2.ID)
	if box := ponteBoxOf(h, b.ID); len(box) != 1 {
		t.Fatalf("leitura tirou mensagem não oferecida: %+v", box)
	}
}

func TestPonteV2UIDNaoDuplica(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m1, err := h.sendUID(a.ID, 1, "B", "oi", "u-123")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := h.sendUID(a.ID, 1, "B", "oi", "u-123")
	if err != nil || m2.ID != m1.ID || !m2.Dup || m2.To != "B" {
		t.Fatalf("reenvio: %+v %v", m2, err)
	}
	if box := ponteBoxOf(h, b.ID); len(box) != 1 {
		t.Fatalf("duplicou: %+v", box)
	}
	// outro remetente com o mesmo uid não colide
	c := h.register("cc-c", "C", "windows", `C:\c`, 3)
	if m3, _ := h.sendUID(c.ID, 3, "B", "oi", "u-123"); m3.Dup || m3.ID == m1.ID {
		t.Fatalf("uid de outro remetente: %+v", m3)
	}
	if ponteValidUID("a b") || ponteValidUID(strings.Repeat("x", 65)) || !ponteValidUID("abc_DEF-09") {
		t.Fatal("ponteValidUID")
	}
}

// Ainda não entregue depois do prazo: um aviso ao remetente e PONTE ATRASO;
// quando chega, o remetente sabe (o recibo deixa de ser quieto).
func TestPonteV2AvisoDeAtraso(t *testing.T) {
	h, now, logs := ponteV2Hub(t)
	h.late = 10 * time.Minute
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, _ := h.send(a.ID, "B", "oi") // B ligado, mas o cliente dele não confirma
	*now = now.Add(11 * time.Minute)
	h.register("cc-a", "A", "windows", `C:\a`, 1) // A segue vivo; B some (sem sinal)
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	h.mu.Unlock()
	av := ponteBoxOf(h, a.ID)
	if len(av) != 1 || av[0].Kind != "aviso" || av[0].State != "atrasada" || av[0].Ref != m.ID || !strings.Contains(av[0].Text, "ainda não foi entregue") {
		t.Fatalf("aviso de atraso: %+v", av)
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "PONTE ATRASO msg=#") {
		t.Fatalf("sem PONTE ATRASO: %q", *logs)
	}
	// uma vez só
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	h.mu.Unlock()
	if av := ponteBoxOf(h, a.ID); len(av) != 1 {
		t.Fatalf("avisou de novo: %+v", av)
	}
	// A lê o aviso; B volta e confirma: A recebe "entregue"
	q, _ := h.waitV2(context.Background(), a.ID, 1, 0, nil)
	h.ack(a.ID, q[len(q)-1].ID)
	b2 := h.register("cc-b", "B", "wsl", "/b", 5)
	h.waitV2(context.Background(), b2.ID, 5, 0, nil)
	h.waitV2(context.Background(), b2.ID, 5, 0, []int64{m.ID})
	av = ponteBoxOf(h, a.ID)
	if len(av) != 1 || av[0].State != "entregue" {
		t.Fatalf("depois do atraso, entregue: %+v", av)
	}
	if e := h.estado(a.ID); e[0].State != "entregue" || !e[0].Late {
		t.Fatalf("estado: %+v", e)
	}
	_ = b
}

// Cliente antigo (sem v:2): continua como antes (tira na hora).
func TestPonteV2ClienteAntigoContinua(t *testing.T) {
	h, _, _ := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	m, _ := h.send(a.ID, "B", "oi")
	q, _ := h.waitAs(context.Background(), b.ID, 2, 0)
	if len(q) != 1 || len(ponteBoxOf(h, b.ID)) != 0 {
		t.Fatalf("antigo: %+v", q)
	}
	h.ack(b.ID, m.ID)
	if e := h.estado(a.ID); e[0].State != "lida" {
		t.Fatalf("estado: %+v", e)
	}
}

func TestPonteV2RecusaVaiAoLogSemTexto(t *testing.T) {
	h, _, logs := ponteV2Hub(t)
	a := h.register("cc-a", "A", "windows", `C:\a`, 1)
	if _, err := h.send(a.ID, "ninguem-aqui", "texto secreto da conversa"); err == nil {
		t.Fatal("enviou para ninguém")
	}
	all := strings.Join(*logs, "\n")
	if !strings.Contains(all, "PONTE ENVIO-RECUSADO") || strings.Contains(all, "texto secreto") {
		t.Fatalf("log: %q", all)
	}
}

func TestPonteV2ReconexaoVaiAoLog(t *testing.T) {
	h, now, logs := ponteV2Hub(t)
	b := h.register("cc-b", "B", "wsl", "/b", 2)
	*now = now.Add(ponteStale + time.Second)
	h.list() // B cai (sem sinal)
	*now = now.Add(time.Minute)
	h.register(b.ID, "B", "wsl", "/b", 2)
	if !strings.Contains(strings.Join(*logs, "\n"), "PONTE RECONEXAO agente=b lado=wsl") {
		t.Fatalf("log: %q", *logs)
	}
}

// ---------------------------------------------------------------------------
// diagnóstico
// ---------------------------------------------------------------------------

func TestPonteDiagnose(t *testing.T) {
	in := ponteDiagInput{
		Enabled: true,
		Native:  true, WSLUp: true,
		Terms: []ponteTermAgent{
			{Side: "windows", Tool: "claude", PID: 100, Pane: 1, Cwd: `C:\repo\a`},
			{Side: "wsl", Distro: "Debian", Tool: "grok", PID: 200, Pane: 2, Cwd: "/home/u/b"},
			{Side: "wsl", Distro: "Debian", Tool: "claude", PID: 300, Pane: 3, Cwd: "/home/u/c"},
			{Side: "wsl", Distro: "Debian", Tool: "codex", PID: 400, Pane: 4, Cwd: "/home/u/d"},
			{Side: "windows", Tool: "cursor", PID: 500, Pane: 5, Cwd: `C:\e`},
		},
		Agents: []ponteDiagAgent{
			{Name: "A", Side: "windows", Tool: "claude", ClaudePID: 100, Ver: 2},
			{Name: "GROK-B", Side: "wsl", Tool: "grok", PPID: 999, Cwd: "/home/u/b", Ver: 0}, // pela pasta; versão antiga
		},
		Reg: map[string]ponteRegState{
			ponteRegKey("wsl", "Debian", "claude"): {"broken", `o lançador foi gravado com as variáveis vazias (exec "")`},
			ponteRegKey("wsl", "Debian", "codex"):  {"old", "registro antigo: usa o bethstudio-tool.exe do Windows pelo interop"},
		},
	}
	v := ponteDiagnose(in)
	if v.Summary != "Ponte: 2 de 5 agentes conectados" || v.Total != 5 || v.Connected != 2 {
		t.Fatalf("resumo: %+v", v)
	}
	by := map[int]ponteDiagItem{}
	for _, it := range v.Items {
		by[it.Pane] = it
	}
	if by[1].Code != "ok" || by[1].Name != "A" {
		t.Fatalf("pelo pid: %+v", by[1])
	}
	if by[2].Code != "old_version" || !by[2].OK || by[2].Name != "GROK-B" || by[2].Fix != "setup" {
		t.Fatalf("versão antiga: %+v", by[2])
	}
	// cliente antigo no Windows: reabrir a sessão, não "Registrar de novo"
	win := ponteDiagnose(ponteDiagInput{Enabled: true, Terms: in.Terms[:1],
		Agents: []ponteDiagAgent{{Name: "A", Side: "windows", Tool: "claude", ClaudePID: 100, Ver: 0}}})
	if it := win.Items[0]; it.Code != "old_version" || it.Fix != "" || !strings.Contains(it.Reason, "feche e abra a sessão") {
		t.Fatalf("versão antiga no Windows: %+v", it)
	}
	if by[3].Code != "reg_broken" || by[3].Fix != "setup" || !strings.Contains(by[3].Reason, `exec ""`) {
		t.Fatalf("estragado: %+v", by[3])
	}
	if by[4].Code != "reg_old" || by[4].Fix != "setup" {
		t.Fatalf("antigo: %+v", by[4])
	}
	if by[5].Code != "mcp_not_connected" || by[5].Fix != "" {
		t.Fatalf("não conectou: %+v", by[5])
	}
	if v.Items[0].OK {
		t.Fatalf("os de fora vêm primeiro: %+v", v.Items)
	}
	// porta do WSL fechada: quem é do WSL e está fora é "hub inacessível"
	in.WSLUp, in.WSLErr = false, ""
	v = ponteDiagnose(in)
	for _, it := range v.Items {
		if it.Pane == 3 && (it.Code != "hub_unreachable" || it.Fix != "firewall") {
			t.Fatalf("hub: %+v", it)
		}
	}
	if len(v.Notes) == 0 {
		t.Fatal("sem nota da porta do WSL")
	}
	// desligada
	in.Enabled = false
	if v := ponteDiagnose(in); v.Summary != "Ponte: desligada" || v.Items[0].Code != "ponte_off" {
		t.Fatalf("desligada: %+v", v)
	}
	if s := ponteDiagSummary(1, 1, true); s != "Ponte: 1 de 1 agente conectado" {
		t.Fatal(s)
	}
	txt := ponteDiagText(ponteDiagnose(ponteDiagInput{Enabled: true, Terms: in.Terms[:1]}))
	if !strings.Contains(txt, "Ponte: 0 de 1 agente conectado") || !strings.Contains(txt, "claude (windows, pasta a)") {
		t.Fatalf("texto: %s", txt)
	}
}

func TestPonteTermAgentsOnePerPane(t *testing.T) {
	nodes := []apNode{
		{PID: 10, Name: "claude", Start: 1, Pane: 7, HasPane: true, Cwd: "/x"},
		{PID: 11, Name: "codex", Start: 2, Pane: 7, HasPane: true}, // chamado pelo Claude: o terminal é do Claude
		{PID: 12, Name: "grok", Start: 3, TTY: "/dev/pts/4", Cwd: "/y"},
		{PID: 13, Name: "gemini", Start: 4, Pane: 8, HasPane: true}, // a ponte não atende
		{PID: 14, Name: "codex", Start: 5, Cwd: "/z"},               // sem terminal
	}
	got := ponteTermAgents(nodes, "wsl", "Debian")
	if len(got) != 2 || got[0].PID != 10 || got[0].Pane != 7 || got[1].PID != 12 || got[1].Pane != -1 || got[1].Distro != "Debian" {
		t.Fatalf("%+v", got)
	}
	if w := ponteTermAgents(nodes, "windows", ""); len(w) != 1 {
		t.Fatalf("windows só com WEZTERM_PANE: %+v", w)
	}
}

func TestPonteRegCheckSide(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "") // Muse e OpenCode não podem ler o ~/.config de verdade
	home := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(home, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude.json", `{"mcpServers":{"beth-ponte":{"command":"/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe","args":["ponte-mcp","--lado","wsl"]}}}`)
	write(".grok/config.toml", ponteTomlBlock("/home/u/.local/bin/bethstudio-ponte", []string{"ponte-mcp", "--lado", "wsl", "--ferramenta", "grok"}))
	write(".codex/config.toml", ponteTomlBlock("/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe", []string{"ponte-mcp"}))
	m := ponteRegCheckSide("wsl", home, true, nil)
	if m["claude"].State != "old" || m["grok"].State != "ok" || m["codex"].State != "old" || m["cursor"].State != "missing" {
		t.Fatalf("%+v", m)
	}
	// sem o modo Linux, o .exe é o registro certo
	if m := ponteRegCheckSide("wsl", home, false, nil); m["claude"].State != "ok" || m["codex"].State != "ok" {
		t.Fatalf("modo antigo: %+v", m)
	}
}

func TestPonteWSLEntryOutdated(t *testing.T) {
	if s := ponteWSLEntryOutdated(ponteMCPEntry{Command: "/home/u/.local/bin/bethstudio-ponte", Args: []string{"ponte-mcp"}}); s != "" {
		t.Fatal(s)
	}
	if s := ponteWSLEntryOutdated(ponteMCPEntry{Command: "sh", Args: []string{"/mnt/c/x/bethstudio-ponte-launch.sh", "/mnt/c/x/bethstudio-ponte-linux-amd64"}}); !strings.Contains(s, "lançador") {
		t.Fatal(s)
	}
	if s := ponteWSLEntryOutdated(ponteMCPEntry{Command: "/mnt/c/x/bethstudio-tool.exe"}); !strings.Contains(s, "interop") {
		t.Fatal(s)
	}
}

// ---------------------------------------------------------------------------
// descoberta (programa Linux) e registro nativo
// ---------------------------------------------------------------------------

func TestPonteDiscoveryHelpers(t *testing.T) {
	route := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t0000F0AC\t00000000\t0001\t0\t0\t0\t00F0FFFF\t0\t0\t0\n" +
		"eth0\t00000000\t01F013AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"
	if gw := ponteParseRouteGateway(route); gw != "172.19.240.1" {
		t.Fatalf("gateway: %q", gw)
	}
	if gw := ponteParseRouteGateway("Iface\tDestination\tGateway\n"); gw != "" {
		t.Fatal(gw)
	}
	conf := ponteParseConf([]byte("# x\ndir=/mnt/c/Users/u/AppData/Roaming/bethstudio\r\n"))
	if conf["dir"] != "/mnt/c/Users/u/AppData/Roaming/bethstudio" {
		t.Fatalf("%+v", conf)
	}
	c := ponteDiscCandidates("http://172.19.240.1:47920", "172.19.240.1", "http://127.0.0.1:5000")
	if strings.Join(c, " ") != "http://172.19.240.1:47920 http://127.0.0.1:5000" {
		t.Fatalf("%q", c)
	}
	c = ponteDiscCandidates("http://172.20.0.1:47920", "172.30.0.1", "")
	if strings.Join(c, " ") != "http://172.20.0.1:47920 http://172.30.0.1:47920" {
		t.Fatalf("%q", c)
	}
	if !ponteCmdIsOurs(`'/home/u/.local/bin/bethstudio-ponte' ponte-hook`) || !ponteCmdIsOurs(`"C:/x/bethstudio-tool.exe" ponte-hook`) || ponteCmdIsOurs("/usr/bin/beth-ponte") {
		t.Fatal("ponteCmdIsOurs")
	}
}

// O instalador (sh) põe o programa em ~/.local/bin, grava ponte.conf e a
// cópia do token, e só troca o programa quando ele muda.
func TestPonteLinuxInstallerScript(t *testing.T) {
	sh := needSh(t)
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sem sha256sum")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	data := filepath.Join(root, "data")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(data, 0o755)
	src := filepath.Join(root, "bethstudio-ponte-linux-amd64")
	_ = os.WriteFile(src, []byte("#!/bin/sh\necho v1\n"), 0o755)
	// valor obviamente falso, montado na hora
	fake := "tok-" + strings.Repeat("0", 8)
	_ = os.WriteFile(filepath.Join(data, ponteWSLFileName), []byte(`{"url":"http://172.19.240.1:47920","token":"`+fake+`","pid":1}`), 0o600)
	inst, err := ponteWriteInstaller(data)
	if err != nil {
		t.Fatal(err)
	}
	run := func() string {
		t.Helper()
		c := exec.Command(sh, filepath.ToSlash(inst), filepath.ToSlash(src), filepath.ToSlash(data))
		c.Env = append(os.Environ(), "HOME="+filepath.ToSlash(home), "XDG_CONFIG_HOME=")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("instalador: %v %s", err, out)
		}
		return string(out)
	}
	out := run()
	bin := ponteParseInstalled(out)
	if !strings.HasSuffix(bin, "/.local/bin/bethstudio-ponte") || !strings.Contains(out, "instalado") {
		t.Fatalf("saída: %s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".local", "bin", "bethstudio-ponte")); string(b) != "#!/bin/sh\necho v1\n" {
		t.Fatalf("programa: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".config", "bethstudio", "ponte.conf")); !strings.Contains(string(b), "dir="+filepath.ToSlash(data)) {
		t.Fatalf("ponte.conf: %q", b)
	}
	cache := filepath.Join(home, ".config", "bethstudio", ponteWSLFileName)
	if b, _ := os.ReadFile(cache); !strings.Contains(string(b), fake) {
		t.Fatalf("cópia do token: %q", b)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(cache); st.Mode().Perm() != 0o600 {
			t.Fatalf("permissão: %o", st.Mode().Perm())
		}
	}
	// de novo, sem mudança: não reinstala
	if out := run(); strings.Contains(out, "instalado") {
		t.Fatalf("reinstalou sem mudança: %s", out)
	}
	if strings.Contains(ponteLinuxInstaller, "\r") {
		t.Fatal("instalador com CR")
	}
}

// Registrar o Grok no WSL no modo Linux: instala e grava o caminho do programa
// Linux, sem .exe, sem $; troca o registro antigo (.exe) pelo novo.
func TestPonteToolSetupWSLNative(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true, WSLLinux: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.setPonte(PonteSettings{}) })
	home := t.TempDir()
	oldHome, oldInst, oldTool, oldLin := ponteToolHome, ponteToolInstall, ponteToolPath, ponteLinuxPath
	t.Cleanup(func() { ponteToolHome, ponteToolInstall, ponteToolPath, ponteLinuxPath = oldHome, oldInst, oldTool, oldLin })
	ponteToolHome = func(context.Context, string, string) (string, error) { return home, nil }
	installs := 0
	ponteToolInstall = func(context.Context, string) (string, string, error) {
		installs++
		return "/home/u/.local/bin/bethstudio-ponte", "Programa da ponte instalado: /home/u/.local/bin/bethstudio-ponte", nil
	}
	ponteToolPath = func() string { return `C:\Users\Public\BethStudio\bethstudio-tool.exe` }
	ponteLinuxPath = func() string { return `C:\Users\Public\BethStudio\bethstudio-ponte-linux-amd64` }
	// registro antigo, pelo .exe
	old := ponteTomlBlock("/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe", []string{"ponte-mcp", "--lado", "wsl", "--ferramenta", "grok"})
	_ = os.MkdirAll(filepath.Join(home, ".grok"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".grok", "config.toml"), []byte("[outro]\nx = 1\n\n"+old), 0o600)
	ok, out, err := ponteSetupTool(context.Background(), "grok", "wsl", "Debian", "add")
	if !ok || err != nil || installs != 1 || !strings.Contains(out, "instalado") {
		t.Fatalf("add: %v %q %v", ok, out, err)
	}
	b, _ := os.ReadFile(filepath.Join(home, ".grok", "config.toml"))
	s := string(b)
	if !strings.Contains(s, "command = '/home/u/.local/bin/bethstudio-ponte'") || strings.Contains(s, "bethstudio-tool") || !strings.Contains(s, "[outro]") || strings.Count(s, ponteTomlBegin) != 1 {
		t.Fatalf("config.toml:\n%s", s)
	}
	hb, _ := os.ReadFile(filepath.Join(home, ".grok", "hooks", "beth-ponte.json"))
	if !strings.Contains(string(hb), "'/home/u/.local/bin/bethstudio-ponte' ponte inicio --lado wsl --ferramenta grok") || strings.ContainsAny(string(hb), "$`") {
		t.Fatalf("hook: %s", hb)
	}
	if ok, _, _ := ponteSetupTool(context.Background(), "grok", "wsl", "Debian", "check"); !ok {
		t.Fatal("check depois do registro")
	}
	if m := ponteRegCheckSide("wsl", home, true, nil); m["grok"].State != "ok" {
		t.Fatalf("diagnóstico: %+v", m["grok"])
	}
	// Remover reconhece o registro do programa Linux como nosso
	if _, _, err := ponteSetupTool(context.Background(), "grok", "wsl", "Debian", "remove"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".grok", "config.toml")); strings.Contains(string(b), "beth-ponte") {
		t.Fatalf("não removeu: %s", b)
	}
}

// O hook do Claude no WSL no modo Linux chama o programa direto.
func TestPonteHookWSLNative(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"'/mnt/c/Users/Public/BethStudio/bethstudio-tool.exe' ponte-hook","asyncRewake":true}]}]}}`
	_ = os.WriteFile(path, []byte(old), 0o600)
	on, _, err := ponteHookApply(path, "add", shSingleQuote("/home/u/.local/bin/bethstudio-ponte")+" "+ponteHookMarker)
	if !on || err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "bethstudio-tool") || strings.Count(string(b), "bethstudio-ponte' ponte-hook") != 2 {
		t.Fatalf("%s", b)
	}
}

// O programa Linux da ponte não é compilado no CI: este teste compila a lista
// de arquivos do build.ps1 para Linux (um arquivo novo que ele precise e não
// esteja na lista quebra aqui, e não na instalação).
func TestPonteLinuxShimBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("sem go no PATH")
	}
	b, err := os.ReadFile("build.ps1")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`-o bethstudio-ponte-linux-amd64 ([^}]+)\}`).FindSubmatch(b)
	if m == nil {
		t.Fatal("não achei o build do programa Linux no build.ps1")
	}
	files := strings.Fields(string(m[1]))
	for _, f := range []string{"ponte_hook.go", "ponte_v2_shared.go", "ponte_linux_shim.go"} {
		if !slices.Contains(files, f) {
			t.Fatalf("o build.ps1 não leva %s: %v", f, files)
		}
	}
	out := filepath.Join(t.TempDir(), "bethstudio-ponte")
	args := append([]string{"build", "-p", "2", "-tags", "ponteshim", "-o", out}, files...)
	c := exec.Command(goBin, args...)
	c.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=")
	if o, err := c.CombinedOutput(); err != nil {
		t.Fatalf("go build (linux): %v\n%s", err, o)
	}
}
