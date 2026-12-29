package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// relógio controlado para a caixa
func ponteTestClock(h *ponteHub) *time.Time {
	now := time.Unix(1_800_000_000, 0)
	h.now = func() time.Time { return now }
	return &now
}

func TestPonteCaixaGuardaParaAusenteEAvisaEntregueELida(t *testing.T) {
	h := newPonteHub()
	now := ponteTestClock(h)
	// o Grok entrou uma vez pelo CLI e saiu
	g, err := h.join(ponteJoin{Name: "GROK-BETH", Side: "windows", Cwd: `C:\repo\app`, Tool: "grok", PID: 10, Transient: true})
	if err != nil || !strings.HasPrefix(g.ID, "ag-") {
		t.Fatalf("grok: %+v %v", g, err)
	}
	h.byeAs(g.ID, 10)
	cl := h.register("cc-s1", "CLAUDE-A", "windows", `C:\repo\beth`, 20)

	m, err := h.send(cl.ID, "grok-beth", "pode revisar o patch?")
	if err != nil || m.State != "guardada" || m.To != "GROK-BETH" {
		t.Fatalf("guardada: %+v %v", m, err)
	}
	l := h.list()
	var seen bool
	for _, a := range l {
		if a.Name == "GROK-BETH" {
			seen = true
			if a.Online || a.Stored != 1 || a.Tool != "grok" {
				t.Fatalf("ausente na lista: %+v", a)
			}
		}
	}
	if !seen {
		t.Fatalf("ausente fora da lista: %+v", l)
	}
	// "wsl"/"windows" só valem para quem está ligado
	if _, err := h.send(cl.ID, "windows", "x"); err == nil {
		t.Fatal("lado achou um ausente")
	}

	// o Grok volta (outra chamada do CLI, mesmo nome e pasta): mesmo id, a mensagem está lá
	*now = now.Add(time.Hour)
	g2, err := h.join(ponteJoin{Name: "GROK-BETH", Side: "windows", Cwd: `c:\repo\app\`, Tool: "grok", PID: 11, Transient: true})
	if err != nil || g2.ID != g.ID || g2.Stored != 1 {
		t.Fatalf("voltou: %+v %v", g2, err)
	}
	q, _ := h.waitAs(context.Background(), g2.ID, 11, 0)
	if len(q) != 1 || !strings.HasSuffix(q[0].Text, "pode revisar o patch?") || !strings.HasPrefix(q[0].Text, "[Mensagem de ") { // cliente antigo, 1 h depois: a data vai no texto
		t.Fatalf("entrega: %+v", q)
	}
	h.ack(g2.ID, q[0].ID)
	cl = h.register("cc-s1", "CLAUDE-A", "windows", `C:
epoeth`, 20) // segue ligado
	// o remetente recebe UM aviso (entregue + lida juntos), que não acorda a sessão
	if reg, n := h.wakeCheck(cl.ID); !reg || n != 0 {
		t.Fatalf("aviso acordou a sessão: %v %d", reg, n)
	}
	av, _ := h.waitAs(context.Background(), cl.ID, 20, 0)
	if len(av) != 1 || av[0].Kind != "aviso" || av[0].State != "lida" || av[0].Ref != m.ID || strings.Contains(av[0].Text, "patch") {
		t.Fatalf("aviso: %+v", av)
	}
	if !strings.Contains(ponteFormat(av[0]), "não é mensagem de agente nem do usuário") {
		t.Fatalf("moldura do aviso: %s", ponteFormat(av[0]))
	}
	// ponte v2: o recibo final fica (sem o texto) para ponte_estado; a caixa esvazia
	if len(h.track) != 1 || h.track[m.ID].State != "lida" || h.track[m.ID].Done == 0 || len(h.box) != 0 {
		t.Fatalf("sobrou recibo ou caixa: %+v %+v", h.track, h.box)
	}
	if e := h.estado(cl.ID); len(e) != 1 || e[0].State != "lida" || e[0].ID != m.ID {
		t.Fatalf("estado: %+v", e)
	}
	// a resposta do Grok volta ao Claude ligado: "enviada" (na ponte agora)
	r, err := h.send(g2.ID, "CLAUDE-A", "revisado")
	if err != nil || r.State != "enviada" {
		t.Fatalf("resposta: %+v %v", r, err)
	}
}

func TestPonteCaixaEntregueDepoisLidaSeparados(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	cx, _ := h.join(ponteJoin{Name: "CODEX", Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 1})
	h.bye(cx.ID)
	cl := h.register("cc-s", "CL", "windows", `C:\b`, 2)
	m, _ := h.send(cl.ID, "CODEX", "oi")
	cx2, _ := h.join(ponteJoin{Name: "CODEX", Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 3})
	if _, err := h.waitAs(context.Background(), cx2.ID, 3, 0); err != nil {
		t.Fatal(err)
	}
	av, _ := h.waitAs(context.Background(), cl.ID, 2, 0)
	if len(av) != 1 || av[0].State != "entregue" {
		t.Fatalf("entregue: %+v", av)
	}
	h.ack(cx2.ID, m.ID)
	av, _ = h.waitAs(context.Background(), cl.ID, 2, 0)
	if len(av) != 1 || av[0].State != "lida" {
		t.Fatalf("lida: %+v", av)
	}
}

func TestPonteCaixaPrazoVence(t *testing.T) {
	h := newPonteHub()
	now := ponteTestClock(h)
	h.ttl = time.Hour
	g, _ := h.join(ponteJoin{Name: "G", Side: "windows", Cwd: `C:\g`, Tool: "grok", PID: 1, Transient: true})
	h.bye(g.ID)
	cl := h.register("cc-x", "CL", "windows", `C:\c`, 2)
	m, _ := h.send(cl.ID, "G", "urgente")
	*now = now.Add(2 * time.Hour)
	h.mu.Lock()
	h.purgeLocked(now.UnixMilli(), true)
	h.mu.Unlock()
	if len(h.box[g.ID]) != 0 {
		t.Fatal("mensagem vencida ficou")
	}
	av := h.box[cl.ID]
	if len(av) != 1 || av[0].State != "venceu" || av[0].Ref != m.ID {
		t.Fatalf("aviso de vencida: %+v", av)
	}
}

func TestPonteCaixaSobreviveAoReinicio(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ponteStoreName)
	h := newPonteHub()
	if err := h.openStore(path, nil); err != nil {
		t.Fatal(err)
	}
	g, _ := h.join(ponteJoin{Name: "GROK", Side: "wsl", Cwd: "/home/u/app", Tool: "grok", PID: 1, Transient: true})
	h.bye(g.ID)
	cl := h.register("cc-a", "CL", "windows", `C:\b`, 2)
	m, err := h.send(cl.ID, "GROK", "guardada antes de reiniciar")
	if err != nil {
		t.Fatal(err)
	}
	// "guardada" só depois de gravada: o arquivo já tem a mensagem
	b, _ := os.ReadFile(path)
	if !bytes.Contains(b, []byte("guardada antes de reiniciar")) {
		t.Fatal("respondeu guardada sem gravar")
	}
	// Studio reinicia: outro hub lê o mesmo arquivo
	h2 := newPonteHub()
	if err := h2.openStore(path, nil); err != nil {
		t.Fatal(err)
	}
	// o mesmo agente, agora pelo .exe pelo interop (pasta UNC): mesma identidade
	g2, err := h2.join(ponteJoin{Name: "GROK", Side: "wsl", Cwd: `\\wsl.localhost\Debian\home\u\app`, Tool: "grok", PID: 5, Transient: true})
	if err != nil || g2.ID != g.ID || g2.Stored != 1 {
		t.Fatalf("depois do reinício: %+v %v", g2, err)
	}
	q, _ := h2.waitAs(context.Background(), g2.ID, 5, 0)
	if len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("mensagem: %+v", q)
	}
	// ids continuam crescendo (não repetem os de antes)
	c2 := h2.register("cc-a", "CL", "windows", `C:\b`, 7)
	m2, _ := h2.send(g2.ID, "CL", "resposta")
	if m2.ID <= m.ID || c2.ID != "cc-a" {
		t.Fatalf("seq: %d <= %d", m2.ID, m.ID)
	}
	// arquivo ilegível: vale a .bak
	if err := h2.flush(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{lixo"), 0o600); err != nil {
		t.Fatal(err)
	}
	h3 := newPonteHub()
	if err := h3.openStore(path, nil); err != nil {
		t.Fatalf("bak: %v", err)
	}
	if len(h3.known) == 0 {
		t.Fatal("bak não foi lida")
	}
}

func TestPonteCaixaGravacaoFalhaNaoDizGuardada(t *testing.T) {
	h := newPonteHub()
	_ = h.openStore(filepath.Join(t.TempDir(), ponteStoreName), func(string, []byte) error { return fmt.Errorf("disco cheio") })
	g, _ := h.join(ponteJoin{Name: "G", Side: "windows", Cwd: `C:\g`, Tool: "grok", PID: 1, Transient: true})
	h.bye(g.ID)
	cl := h.register("cc-a", "CL", "windows", `C:\b`, 2)
	if _, err := h.send(cl.ID, "G", "x"); err == nil || !strings.Contains(err.Error(), "disco") {
		t.Fatalf("erro esperado: %v", err)
	}
	if len(h.box[g.ID]) != 0 {
		t.Fatal("ficou na caixa sem estar no disco")
	}
}

func TestPonteCaixaLimites(t *testing.T) {
	h := newPonteHub()
	g, _ := h.join(ponteJoin{Name: "G", Side: "windows", Cwd: `C:\g`, Tool: "grok", PID: 1, Transient: true})
	h.bye(g.ID)
	cl := h.register("cc-a", "CL", "windows", `C:\b`, 2)
	for i := 0; i < ponteBoxMax; i++ {
		if _, err := h.send(cl.ID, "G", "m"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := h.send(cl.ID, "G", "uma a mais"); err == nil || !strings.Contains(err.Error(), "cheia") {
		t.Fatalf("caixa cheia: %v", err)
	}
}

func TestPonteRecusaSegredo(t *testing.T) {
	h := newPonteHub()
	a := h.register("", "a", "windows", "", 1)
	h.register("", "b", "wsl", "", 2)
	fake := "gh" + "p_" + strings.Repeat("A1", 18) // valor falso montado em tempo de execução
	if _, err := h.send(a.ID, "b", "use o token "+fake); err == nil || !strings.Contains(err.Error(), "segredo") {
		t.Fatalf("segredo passou: %v", err)
	}
	pem := "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
	if ponteLooksSecret(pem) == "" || ponteLooksSecret("o arquivo C:\\chaves\\id_ed25519 está no lugar") != "" {
		t.Fatal("detector")
	}
}

// Item 3: um terminal aberto de dentro de outra sessão herdou o id dela. Os
// dois servidores estão vivos, com Claudes diferentes e vivos: não funde.
func TestPonteConflitoDeSessaoNaoFunde(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	var logs []string
	h.logf = func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }
	old := ponteClaudeAliveCheck
	ponteClaudeAliveCheck = func(side, cwd string, pid int) (bool, bool) { return pid == 100, true }
	t.Cleanup(func() { ponteClaudeAliveCheck = old })

	beth, _ := h.join(ponteJoin{ID: "cc-beth1234abcd", Name: "BETH-STUDIO", Side: "windows", Cwd: `C:\mcu\repo\mobi-lab\beth-studio`, PID: 1, Tool: "claude", ClaudePID: 100, Session: "beth1234abcd"})
	mobi, err := h.join(ponteJoin{ID: "cc-beth1234abcd", Name: "windows-mobi", Side: "windows", Cwd: `C:\mcu\repo\mobi`, PID: 2, Tool: "claude", ClaudePID: 200, Session: "mobi9999"})
	if err != nil {
		t.Fatal(err)
	}
	if mobi.ID == beth.ID || mobi.Name == "BETH-STUDIO" {
		t.Fatalf("fundiu: %+v", mobi)
	}
	// o primeiro continua na ponte, com o nome dele
	if _, err := h.waitAs(context.Background(), beth.ID, 1, 0); err != nil {
		t.Fatalf("o primeiro foi derrubado: %v", err)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "PONTE CONFLITO") || strings.Contains(logs[0], `C:\`) {
		t.Fatalf("log: %v", logs)
	}
	// mensagem a BETH-STUDIO vai ao de verdade
	m, err := h.send(mobi.ID, "BETH-STUDIO", "oi")
	if err != nil {
		t.Fatal(err)
	}
	if q, _ := h.waitAs(context.Background(), beth.ID, 1, 0); len(q) != 1 || q[0].ID != m.ID {
		t.Fatalf("destino errado: %+v", q)
	}

	// Claude do primeiro morreu (sessão retomada): o novo assume, como antes
	ponteClaudeAliveCheck = func(side, cwd string, pid int) (bool, bool) { return false, true }
	h2 := newPonteHub()
	ponteTestClock(h2)
	a, _ := h2.join(ponteJoin{ID: "cc-z", Name: "Z", Side: "windows", Cwd: `C:\z`, PID: 1, Tool: "claude", ClaudePID: 100})
	b, _ := h2.join(ponteJoin{ID: "cc-z", Name: "windows-z", Side: "windows", Cwd: `C:\z`, PID: 2, Tool: "claude", ClaudePID: 300})
	if b.ID != a.ID || b.Name != "Z" {
		t.Fatalf("retomada: %+v", b)
	}
}

func TestPonteNomeReservadoEAdocao(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a := h.register("cc-1", "MOBI", "windows", `C:\mobi`, 1)
	h.bye(a.ID)
	// sessão encerrada não reserva o nome: a outra pasta também fica "MOBI"
	o := h.register("cc-2", "MOBI", "windows", `C:\outra`, 2)
	if o.Name != "MOBI" {
		t.Fatalf("reserva de ausente: %q", o.Name)
	}
	// mensagem para MOBI, mandada por quem também se chama assim, vai ao ausente
	if m, err := h.send(o.ID, "MOBI", "para o mobi"); err != nil || m.State != "guardada" {
		t.Fatalf("guardar: %+v %v", m, err)
	}
	h.bye(o.ID)
	// sessão nova do Claude na pasta do MOBI, com o mesmo nome: herda a caixa
	n, _ := h.join(ponteJoin{ID: "cc-3", Name: "MOBI", Side: "windows", Cwd: `C:\mobi`, PID: 3, Tool: ""})
	if n.Name != "MOBI" || n.Stored != 1 {
		t.Fatalf("adoção: %+v", n)
	}
	if _, ok := h.known["cc-1"]; ok {
		t.Fatal("o cadastro antigo ficou")
	}
}

func TestPonteSessaoEncerradaNaoEmpilhaSufixo(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a, err := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 1})
	if err != nil || a.Name != "muse-mobi-server" {
		t.Fatalf("primeiro: %+v %v", a, err)
	}
	h.bye(a.ID)
	b, _ := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 2})
	if b.Name != "muse-mobi-server" {
		t.Fatalf("sozinho depois de encerrada: %q", b.Name)
	}
	c, _ := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 3})
	if c.ID == b.ID || c.Name != "muse-mobi-server 2" {
		t.Fatalf("dois ligados: %+v %+v", b, c)
	}
	h.bye(b.ID)
	h.bye(c.ID)
	d, _ := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 4})
	if d.Name != "muse-mobi-server" {
		t.Fatalf("voltou sozinho: %q id=%s", d.Name, d.ID)
	}
}

func TestPonteRenomearQualquerAgente(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a, _ := h.join(ponteJoin{Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 1})
	got, err := h.setName(a.ID, "MEU CODEX")
	if err != nil || got.Name != "MEU CODEX" || !got.hasAliasLocked("codex-r") {
		t.Fatalf("renomear: %+v %v", got, err)
	}
	again, _ := h.join(ponteJoin{ID: a.ID, Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 1})
	if again.ID != a.ID || again.Name != "MEU CODEX" {
		t.Fatalf("desfez: %+v", again)
	}
	chosen, _ := h.join(ponteJoin{ID: a.ID, Name: "OUTRO", UserName: true, Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 1})
	if chosen.ID != a.ID || chosen.Name != "OUTRO" || !chosen.hasAliasLocked("MEU CODEX") {
		t.Fatalf("escolhido: %+v", chosen)
	}
	h.bye(chosen.ID)
	live, _ := h.join(ponteJoin{Name: "OUTRO", UserName: true, Side: "windows", Cwd: `C:\outra`, Tool: "grok", PID: 3})
	if live.Name != "OUTRO" {
		t.Fatalf("encerrado não devia sufixar: %q", live.Name)
	}
	other, _ := h.join(ponteJoin{Name: "OUTRO", UserName: true, Side: "wsl", Cwd: "/z", Tool: "opencode", PID: 4})
	if other.Name != "OUTRO 2" {
		t.Fatalf("dois ligados: %q", other.Name)
	}
}

// Um agente que saiu pode voltar com outro nome no mesmo id. O nome da pasta,
// vazio ou apelido, não desfaz o que já foi escolhido.
func TestPonteReabreComNomeNovoNoMesmoID(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a, err := h.join(ponteJoin{Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 1})
	if err != nil || a.Name != "muse-mobi-server" {
		t.Fatalf("início: %+v %v", a, err)
	}
	renamed, err := h.setName(a.ID, "sprint-dois")
	if err != nil || renamed.Name != "sprint-dois" || !renamed.hasAliasLocked("muse-mobi-server") {
		t.Fatalf("renomear: %+v %v", renamed, err)
	}
	again, _ := h.join(ponteJoin{ID: a.ID, Name: "muse-mobi-server", Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 1})
	if again.ID != a.ID || again.Name != "sprint-dois" {
		t.Fatalf("nome da pasta voltou: %+v", again)
	}
	h.bye(a.ID)
	back, _ := h.join(ponteJoin{ID: a.ID, Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 2})
	if back.ID != a.ID || back.Name != "sprint-dois" {
		t.Fatalf("reabriu sem nome: %+v", back)
	}
	h.bye(back.ID)
	folder, _ := h.join(ponteJoin{ID: a.ID, Name: "muse-mobi-server", Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 3})
	if folder.Name != "sprint-dois" {
		t.Fatalf("pasta depois de sair: %q", folder.Name)
	}
	h.bye(folder.ID)
	next, _ := h.join(ponteJoin{ID: a.ID, Name: "outro", Side: "wsl", Cwd: "/repo/mobi-server", Tool: "muse", PID: 4})
	if next.ID != a.ID || next.Name != "outro" || !next.hasAliasLocked("sprint-dois") {
		t.Fatalf("nome novo: %+v", next)
	}
}

func TestPonteDoisCodexNaMesmaPasta(t *testing.T) {
	h := newPonteHub()
	ponteTestClock(h)
	a, _ := h.join(ponteJoin{Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 1})
	b, _ := h.join(ponteJoin{Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 2})
	if a.Name != "codex-r" || b.ID == a.ID || b.Name == a.Name {
		t.Fatalf("dois codex: %+v %+v", a, b)
	}
	// o CLI do mesmo agente não derruba o servidor MCP
	c, _ := h.join(ponteJoin{Side: "windows", Cwd: `C:\r`, Tool: "codex", PID: 9, Transient: true})
	if c.ID != a.ID && c.ID != b.ID {
		t.Fatalf("cli: %+v", c)
	}
	h.byeAs(c.ID, 9)
	if l := h.list(); !l[0].Online || !l[1].Online {
		t.Fatalf("cli derrubou o servidor: %+v", l)
	}
}

func TestPonteCwdKey(t *testing.T) {
	for _, c := range [][2]string{
		{`\\wsl.localhost\Debian\home\u\x\`, "/home/u/x"},
		{`\\wsl$\Ubuntu\home\u\x`, "/home/u/x"},
		{"/home/u/x/", "/home/u/x"},
		{`C:\Repo\X`, "c:/repo/x"},
	} {
		if got := ponteCwdKey(c[0]); got != c[1] {
			t.Fatalf("%q -> %q", c[0], got)
		}
	}
}

// O CLI de ponta a ponta contra o servePonte de verdade: um "Claude" (MCP)
// manda para um Grok ausente, o Grok abre a sessão pelo CLI, lê e responde.
func TestPonteCLIEndToEnd(t *testing.T) {
	oldDelay := ponteRegisterDelay
	ponteRegisterDelay = 0
	t.Cleanup(func() { ponteRegisterDelay = oldDelay })
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_PONTE_FILE", "")
	t.Setenv("CLAUDE_PID", "")
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("BETHSTUDIO_PONTE_NOME", "")
	t.Setenv("BETHSTUDIO_PONTE_FERRAMENTA", "")
	t.Setenv("GROK_SESSION_ID", "")
	t.Setenv("MUSE_SESSION_ID", "")
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.setPonte(PonteSettings{Enabled: false}) })
	old := ponte
	ponte = newPonteHub()
	_ = ponte.openStore(filepath.Join(dir, ponteStoreName), nil)
	t.Cleanup(func() { ponte = old })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: newServer("tok", port, "", newHub(false))}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	ponteSetAddr(dir, "http://127.0.0.1:"+itoa(port), "tok")
	t.Cleanup(ponteUnpublish)

	// o servidor MCP e o comando são este mesmo processo: sem isto o comando seria reconhecido como o CLAUDE-T
	snap := ponteProcSnapOS
	ponteProcSnapOS = func() map[int]ponteProcInfo { return nil }
	t.Cleanup(func() { ponteProcSnapOS = snap })
	var mu sync.Mutex
	cli := func(args ...string) (string, int) {
		mu.Lock()
		defer mu.Unlock()
		var out, errb bytes.Buffer
		code := ponteCLIMain(args, strings.NewReader(""), &out, &errb)
		return out.String() + errb.String(), code
	}
	// o Grok entra uma vez e sai
	if out, code := cli("entrar", "--nome", "GROK-T", "--ferramenta", "grok"); code != 0 || !strings.Contains(out, `"GROK-T"`) {
		t.Fatalf("entrar: %d %s", code, out)
	}
	claude := startMCP(t, "--nome", "CLAUDE-T", "--sessao", "cli-e2e")
	claude.init(t)
	if r := claude.call(t, "ponte_agentes", map[string]any{}); !strings.Contains(r, "Fora da ponte") || !strings.Contains(r, "GROK-T") {
		t.Fatalf("agentes: %s", r)
	}
	if r := claude.call(t, "ponte_enviar", map[string]any{"para": "grok-t", "mensagem": "qual o estado do build?"}); !strings.Contains(r, "Guardada para GROK-T") {
		t.Fatalf("enviar: %s", r)
	}
	if out, _ := cli("inicio", "--nome", "GROK-T", "--ferramenta", "grok", "--formato", "cursor"); !strings.Contains(out, `"additional_context"`) || !strings.Contains(out, "1 mensagem") || strings.Contains(out, "estado do build") {
		t.Fatalf("inicio: %s", out)
	}
	if out, code := cli("inicio", "--nome", "GROK-T", "--ferramenta", "grok", "--so-se-houver"); code != 0 || !strings.Contains(out, "1 mensagem") || strings.Contains(out, "estado do build") {
		t.Fatalf("so-se-houver: %d %s", code, out)
	}
	out, code := cli("ler", "--nome", "GROK-T", "--ferramenta", "grok")
	if code != 0 || !strings.Contains(out, "qual o estado do build?") || !strings.Contains(out, "NÃO é do usuário") || !strings.Contains(out, `enviar "CLAUDE-T"`) {
		t.Fatalf("ler: %d %s", code, out)
	}
	if out, code := cli("inicio", "--nome", "GROK-T", "--ferramenta", "grok", "--so-se-houver"); code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("so-se-houver vazio: %d %q", code, out)
	}
	if out, code := cli("enviar", "--nome", "GROK-T", "CLAUDE-T", "passou,", "sem", "erros"); code != 0 || !strings.Contains(out, "Enviada a CLAUDE-T") {
		t.Fatalf("responder: %d %s", code, out)
	}
	got := ""
	for i := 0; i < 5 && !(strings.Contains(got, "passou, sem erros") && strings.Contains(got, "foi lida")); i++ {
		got += claude.call(t, "ponte_aguardar", map[string]any{"segundos": 2})
	}
	if !strings.Contains(got, "passou, sem erros") || !strings.Contains(got, "foi lida") {
		t.Fatalf("claude recebeu: %s", got)
	}
	if out, _ := cli("quem", "--nome", "GROK-T"); !strings.Contains(out, "CLAUDE-T") {
		t.Fatalf("quem: %s", out)
	}
	// ponte v2: o Grok vê que a resposta foi lida; o diagnóstico responde
	if out, code := cli("estado", "--nome", "GROK-T", "--ferramenta", "grok"); code != 0 || !strings.Contains(out, "para CLAUDE-T") || !strings.Contains(out, ": lida") {
		t.Fatalf("estado: %d %s", code, out)
	}
	oldDistros := ponteDiagDistros
	ponteDiagDistros = func() []string { return nil } // nada de wsl.exe no teste
	t.Cleanup(func() { ponteDiagDistros = oldDistros })
	t.Setenv("USERPROFILE", t.TempDir()) // nem o ~ de verdade
	if out, code := cli("diagnostico"); code == 3 || !strings.Contains(out, "Ponte: nenhum agente rodando nos terminais") || !strings.Contains(out, "Studio respondeu") {
		t.Fatalf("diagnostico: %d %s", code, out)
	}
	// Studio fechado: código 3
	settings.setPonte(PonteSettings{Enabled: false})
	ponteSync(false)
	if _, code := cli("ler"); code != 3 {
		t.Fatalf("sem Studio: %d", code)
	}
}

// Um servidor que herdou o id de outra sessão não manda em nome dela.
func TestPonteSendFromForeignProcessRefused(t *testing.T) {
	h := newPonteHub()
	a := h.register("cc-dono-0001", "DONO", "windows", "", 1)
	h.register("", "outro", "windows", "", 2)
	if _, err := h.sendAs(a.ID, 99, "outro", "oi"); err != errPonteUnknown {
		t.Fatalf("processo estranho mandou: %v", err)
	}
	if _, err := h.sendAs(a.ID, 1, "outro", "oi"); err != nil {
		t.Fatalf("o dono não mandou: %v", err)
	}
}
