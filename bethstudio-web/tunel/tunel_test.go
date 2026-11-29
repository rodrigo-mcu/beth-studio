package tunel

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLerLinhaRapidoAchaOHost(t *testing.T) {
	banner := []string{
		"2026-11-25T10:00:00Z INF Thank you for trying Cloudflare Tunnel. Doing so, without a Cloudflare account, is a quick way to experiment.",
		"2026-11-25T10:00:01Z INF Requesting new quick Tunnel on trycloudflare.com...",
		"2026-11-25T10:00:02Z INF +--------------------------------------------------------------------------------------------+",
		"2026-11-25T10:00:02Z INF |  Your quick Tunnel has been created! Visit it at (it may take some time to be reachable):  |",
		"2026-11-25T10:00:02Z INF |  https://Gato-Azul-123.trycloudflare.com                                                    |",
	}
	var host string
	for _, l := range banner {
		if h, ok := LerLinha(l, ModoRapido); ok {
			host = h
		}
	}
	if host != "gato-azul-123.trycloudflare.com" {
		t.Fatalf("host = %q", host)
	}
	// o endereço da API da Cloudflare, que aparece em mensagem de erro, não é o túnel
	if h, ok := LerLinha("ERR failed to request quick Tunnel: Post \"https://api.trycloudflare.com/tunnel\": dial tcp: lookup", ModoRapido); ok {
		t.Fatalf("api.trycloudflare.com virou host: %q", h)
	}
	if _, ok := LerLinha("INF Registered tunnel connection connIndex=0", ModoRapido); ok {
		t.Fatal("no rápido, só o endereço conta")
	}
}

func TestLerLinhaNomeadoPrecisaDoRegistro(t *testing.T) {
	if _, ok := LerLinha("INF Starting tunnel tunnelID=abc", ModoNomeado); ok {
		t.Fatal("ainda não registrou")
	}
	if _, ok := LerLinha("INF Registered tunnel connection connIndex=0 connection=abc location=gru01", ModoNomeado); !ok {
		t.Fatal("Registered tunnel connection deveria contar")
	}
	if _, ok := LerLinha("INF Your quick Tunnel https://x.trycloudflare.com", ModoNomeado); ok {
		t.Fatal("no nomeado o host é o que o dono digitou")
	}
}

func TestMontarComandoNaoPoeOTokenNoArgv(t *testing.T) {
	const token = "eyJ-token-secreto-de-teste"
	args, env := MontarComando(ModoNomeado, 48760, token, []string{"PATH=x", "TUNNEL_TOKEN=velho"})
	if strings.Contains(strings.Join(args, " "), token) || strings.Join(args, " ") != "tunnel --no-autoupdate run" {
		t.Fatalf("argv = %v", args)
	}
	achou := 0
	for _, e := range env {
		if strings.HasPrefix(e, "TUNNEL_TOKEN=") {
			achou++
			if e != "TUNNEL_TOKEN="+token {
				t.Fatalf("env = %q", e)
			}
		}
	}
	if achou != 1 {
		t.Fatalf("TUNNEL_TOKEN apareceu %d vezes", achou)
	}
	args, env = MontarComando(ModoRapido, 48760, "", []string{"TUNNEL_TOKEN=herdado", "A=b"})
	if strings.Join(args, " ") != "tunnel --no-autoupdate --url http://127.0.0.1:48760" {
		t.Fatalf("argv rápido = %v", args)
	}
	for _, e := range env {
		if strings.HasPrefix(e, "TUNNEL_TOKEN=") {
			t.Fatalf("o rápido não herda token: %v", env)
		}
	}
}

func TestHostValido(t *testing.T) {
	for h, ok := range map[string]bool{"celular.exemplo.com.br": true, "a-b.exemplo.com": true, "": false, "https://x.com": false, "x.com/mcp": false,
		"semponto": false, "x .com": false, "-x.com": false, "x.com:8080": false} {
		if HostValido(h) != ok {
			t.Errorf("HostValido(%q) = %v", h, !ok)
		}
	}
}

func TestCandidatosEProcurarExe(t *testing.T) {
	dir := t.TempDir()
	winget := filepath.Join(dir, "Microsoft", "WinGet", "Packages", "Cloudflare.cloudflared_Microsoft.Winget.Source_8wekyb3d8bbwe")
	if err := os.MkdirAll(winget, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(winget, "cloudflared.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"LOCALAPPDATA": dir, "ProgramFiles": filepath.Join(dir, "pf"), "ProgramFiles(x86)": filepath.Join(dir, "pf86")}
	cs := Candidatos(func(k string) string { return env[k] })
	if got := PrimeiroExistente(cs); got != exe {
		t.Fatalf("achou %q, quero %q (candidatos %v)", got, exe, cs)
	}
	// o do Beth Studio vem antes do winget
	proprio := filepath.Join(dir, "bethstudio-web", "cloudflared", "cloudflared.exe")
	_ = os.MkdirAll(filepath.Dir(proprio), 0o755)
	_ = os.WriteFile(proprio, []byte("x"), 0o755)
	if got := PrimeiroExistente(Candidatos(func(k string) string { return env[k] })); got != proprio {
		t.Fatalf("achou %q, quero o do Beth Studio", got)
	}
	if PrimeiroExistente(Candidatos(func(string) string { return "" })) != "" {
		t.Fatal("sem diretórios não acha nada")
	}
}

func TestEsperaDeReligar(t *testing.T) {
	quero := []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second, 5 * time.Minute, 5 * time.Minute}
	for i, q := range quero {
		if got := EsperaDeReligar(i); got != q {
			t.Errorf("tentativa %d = %v, quero %v", i, got, q)
		}
	}
}

// --- o Gerente, com um processo falso ---

type procFalso struct {
	w    *io.PipeWriter
	r    *io.PipeReader
	fim  chan struct{}
	once sync.Once
}

func novoProcFalso() *procFalso {
	r, w := io.Pipe()
	return &procFalso{r: r, w: w, fim: make(chan struct{})}
}
func (p *procFalso) Stderr() io.Reader { return p.r }
func (p *procFalso) Wait() error       { <-p.fim; return nil }
func (p *procFalso) Matar()            { p.cair() }
func (p *procFalso) cair()             { p.once.Do(func() { p.w.Close(); close(p.fim) }) }

type cenario struct {
	g       *Gerente
	mu      sync.Mutex
	procs   []*procFalso
	envs    [][]string
	args    [][]string
	estados []Estado
}

func novoCenario(t *testing.T, exe string) *cenario {
	t.Helper()
	c := &cenario{}
	c.g = Novo(t.TempDir(), func(e Estado) { c.mu.Lock(); c.estados = append(c.estados, e); c.mu.Unlock() })
	c.g.localizar = func() string { return exe }
	c.g.esperas = func(int) time.Duration { return 5 * time.Millisecond }
	c.g.lancar = func(_ context.Context, _ string, args, env []string) (processo, error) {
		p := novoProcFalso()
		c.mu.Lock()
		c.procs = append(c.procs, p)
		c.args = append(c.args, args)
		c.envs = append(c.envs, env)
		c.mu.Unlock()
		return p, nil
	}
	t.Cleanup(c.g.Desligar)
	return c
}

func (c *cenario) proc(n int) *procFalso {
	for i := 0; i < 400; i++ {
		c.mu.Lock()
		if len(c.procs) > n {
			p := c.procs[n]
			c.mu.Unlock()
			return p
		}
		c.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	return nil
}

func (c *cenario) esperar(t *testing.T, cond func(Estado) bool) Estado {
	t.Helper()
	for i := 0; i < 400; i++ {
		if e := c.g.Estado(); cond(e) {
			return e
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("estado nunca chegou lá: %+v", c.g.Estado())
	return Estado{}
}

func TestGerenteRapidoLigaEDesliga(t *testing.T) {
	c := novoCenario(t, `C:\falso\cloudflared.exe`)
	if err := c.g.Ligar(context.Background(), ModoRapido, 48760, "", ""); err != nil {
		t.Fatal(err)
	}
	if e := c.g.Estado(); !e.Conectando || e.Ligado {
		t.Fatalf("logo depois de ligar: %+v", e)
	}
	p := c.proc(0)
	go p.w.Write([]byte("INF |  https://gato-azul.trycloudflare.com  |\n"))
	e := c.esperar(t, func(e Estado) bool { return e.Ligado })
	if e.Host != "gato-azul.trycloudflare.com" || e.Modo != ModoRapido || e.Conectando || e.Exe == "" {
		t.Fatalf("estado = %+v", e)
	}
	c.g.Desligar()
	e = c.g.Estado()
	if e.Ligado || e.Host != "" || e.Conectando {
		t.Fatalf("depois de desligar: %+v", e)
	}
	select {
	case <-p.fim:
	default:
		t.Fatal("o processo não foi encerrado")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ultimo := c.estados[len(c.estados)-1]
	if ultimo.Ligado || ultimo.Host != "" {
		t.Fatalf("aoMudar final = %+v", ultimo)
	}
	temHost := false
	for _, e := range c.estados {
		if e.Host == "gato-azul.trycloudflare.com" {
			temHost = true
		}
	}
	if !temHost {
		t.Fatal("aoMudar nunca avisou o host")
	}
}

func TestGerenteSemCloudflaredEValidacoes(t *testing.T) {
	c := novoCenario(t, "")
	if err := c.g.Ligar(context.Background(), ModoRapido, 48760, "", ""); err != ErrSemCloudflared {
		t.Fatalf("sem exe: %v", err)
	}
	c = novoCenario(t, `C:\falso\cloudflared.exe`)
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, "", "celular.exemplo.com"); err != ErrSemToken {
		t.Fatalf("nomeado sem token: %v", err)
	}
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, "tok", "https://ruim"); err != ErrHostInvalido {
		t.Fatalf("host inválido: %v", err)
	}
	if err := c.g.Ligar(context.Background(), Modo("outro"), 48760, "", ""); err == nil {
		t.Fatal("modo desconhecido aceito")
	}
}

func TestGerenteNomeadoUsaOHostDoDonoEOTokenSoNoEnv(t *testing.T) {
	const token = "tok-secreto-de-teste-123"
	c := novoCenario(t, `C:\falso\cloudflared.exe`)
	if err := c.g.Ligar(context.Background(), ModoNomeado, 48760, token, "Celular.Exemplo.com"); err != nil {
		t.Fatal(err)
	}
	p := c.proc(0)
	// uma linha que (por azar) ecoa o token não pode ir ao arquivo de log
	go p.w.Write([]byte("INF eco " + token + "\nINF Registered tunnel connection connIndex=0\n"))
	e := c.esperar(t, func(e Estado) bool { return e.Ligado })
	if e.Host != "celular.exemplo.com" || e.Modo != ModoNomeado {
		t.Fatalf("estado = %+v", e)
	}
	c.mu.Lock()
	argv := strings.Join(c.args[0], " ")
	c.mu.Unlock()
	if strings.Contains(argv, token) {
		t.Fatal("token no argv")
	}
	c.g.Desligar()
	log, err := os.ReadFile(filepath.Join(c.g.dirLogs, "cloudflared.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), token) || !strings.Contains(string(log), "Registered tunnel connection") {
		t.Fatalf("log = %q", log)
	}
	for _, e := range c.estados {
		if strings.Contains(e.Erro+e.Host, token) {
			t.Fatal("token no estado")
		}
	}
}

func TestGerenteCaiuSozinhoReligaComEspera(t *testing.T) {
	c := novoCenario(t, `C:\falso\cloudflared.exe`)
	_ = c.g.Ligar(context.Background(), ModoRapido, 48760, "", "")
	p0 := c.proc(0)
	go p0.w.Write([]byte("INF https://um.trycloudflare.com\n"))
	c.esperar(t, func(e Estado) bool { return e.Ligado && e.Host == "um.trycloudflare.com" })
	p0.cair()
	// caiu: sem host e com a frase de erro, e depois de uma espera sobe outro (endereço novo)
	p1 := c.proc(1)
	if p1 == nil {
		t.Fatal("não religou")
	}
	go p1.w.Write([]byte("INF https://dois.trycloudflare.com\n"))
	e := c.esperar(t, func(e Estado) bool { return e.Ligado && e.Host == "dois.trycloudflare.com" })
	if e.Erro != "" {
		t.Fatalf("depois de religar o erro deveria sumir: %+v", e)
	}
	c.mu.Lock()
	viuErro := false
	for _, e := range c.estados {
		if !e.Ligado && e.Host == "" && strings.Contains(e.Erro, "caiu") {
			viuErro = true
		}
	}
	c.mu.Unlock()
	if !viuErro {
		t.Fatal("o estado de queda nunca foi avisado")
	}
}

func TestGerenteSemRespostaEm30sVira(t *testing.T) {
	c := novoCenario(t, `C:\falso\cloudflared.exe`)
	c.g.limiteConexao = 30 * time.Millisecond
	_ = c.g.Ligar(context.Background(), ModoRapido, 48760, "", "")
	c.esperar(t, func(e Estado) bool { return strings.Contains(e.Erro, "não respondeu") })
}
