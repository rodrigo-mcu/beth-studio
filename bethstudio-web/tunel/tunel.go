// Package tunel liga e desliga o túnel da Cloudflare (cloudflared) que dá ao conector MCP um endereço público.
// O cloudflared é um programa à parte (não vai no instalador): o Beth Studio o procura no PATH e nos caminhos do winget e,
// se não achar, a tela mostra o comando de instalação. Dois modos: rápido (trycloudflare.com, sem conta, endereço novo a
// cada vez) e nomeado (túnel do dono, token pela variável TUNNEL_TOKEN, nunca na linha de comando).
// O processo filho morre junto com o Beth Studio (Job Object no Windows). Plano: docs/planos/2026-11-25-conector-claude-mcp.md (3.1).
package tunel

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Modo do túnel.
type Modo string

const (
	ModoRapido  Modo = "rapido"
	ModoNomeado Modo = "nomeado"
)

// ComandoWinget: o que a tela mostra quando o cloudflared não está instalado.
const ComandoWinget = "winget install --id Cloudflare.cloudflared"

// Erros para o dono.
var (
	ErrSemCloudflared = errors.New("o cloudflared não está instalado: " + ComandoWinget)
	ErrSemToken       = errors.New("salve o token do túnel antes de ligar o túnel com nome")
	ErrHostInvalido   = errors.New("o nome público é só o endereço, sem https:// nem barra (ex.: celular.exemplo.com.br)")
)

// Estado do túnel para a tela.
type Estado struct {
	Ligado     bool   `json:"ligado"`
	Conectando bool   `json:"conectando"`
	Modo       Modo   `json:"modo,omitempty"`
	Host       string `json:"host,omitempty"` // nome público já confirmado
	Erro       string `json:"erro,omitempty"` // frase para o dono
	Exe        string `json:"exe,omitempty"`  // caminho do cloudflared achado ("" = não instalado)
	Baixando   bool   `json:"baixando,omitempty"`
	ErroBaixar string `json:"erro_baixar,omitempty"` // frase para o dono
}

var (
	reHostRapido = regexp.MustCompile(`(?i)https://([a-z0-9][a-z0-9-]*)\.trycloudflare\.com`)
	reHostNome   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// LerLinha olha uma linha do stderr do cloudflared. No modo rápido, devolve o host do túnel quando a linha o traz; no
// nomeado, o ok é a conexão registrada ("Registered tunnel connection") e o host vem vazio (é o que o dono digitou).
func LerLinha(linha string, modo Modo) (host string, ok bool) {
	switch modo {
	case ModoRapido:
		m := reHostRapido.FindStringSubmatch(linha)
		if m == nil || strings.EqualFold(m[1], "api") { // api.trycloudflare.com aparece em mensagem de erro
			return "", false
		}
		return strings.ToLower(m[1]) + ".trycloudflare.com", true
	case ModoNomeado:
		return "", strings.Contains(linha, "Registered tunnel connection")
	}
	return "", false
}

// HostValido: o nome público de um túnel com nome (só o endereço).
func HostValido(h string) bool {
	return len(h) <= 253 && reHostNome.MatchString(strings.ToLower(h))
}

// MontarComando: os argumentos e o ambiente do cloudflared. O token do túnel nomeado vai SÓ no ambiente
// (TUNNEL_TOKEN); um TUNNEL_TOKEN herdado é tirado antes.
func MontarComando(modo Modo, porta int, token string, ambiente []string) (args, env []string) {
	for _, e := range ambiente {
		if !strings.HasPrefix(strings.ToUpper(e), "TUNNEL_TOKEN=") {
			env = append(env, e)
		}
	}
	if modo == ModoNomeado {
		return []string{"tunnel", "--no-autoupdate", "run"}, append(env, "TUNNEL_TOKEN="+token)
	}
	return []string{"tunnel", "--no-autoupdate", "--url", "http://127.0.0.1:" + strconv.Itoa(porta)}, env
}

// Candidatos: onde procurar o cloudflared além do PATH, na ordem (o do Beth Studio, Program Files, winget).
func Candidatos(getenv func(string) string) []string {
	var out []string
	local := getenv("LOCALAPPDATA")
	if local != "" {
		out = append(out, filepath.Join(local, "bethstudio-web", "cloudflared", "cloudflared.exe"))
	}
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if d := getenv(v); d != "" {
			out = append(out, filepath.Join(d, "cloudflared", "cloudflared.exe"))
		}
	}
	if local != "" {
		out = append(out, filepath.Join(local, "Microsoft", "WinGet", "Links", "cloudflared.exe"))
		pacotes, _ := filepath.Glob(filepath.Join(local, "Microsoft", "WinGet", "Packages", "Cloudflare.cloudflared_*", "cloudflared.exe"))
		sort.Strings(pacotes)
		out = append(out, pacotes...)
	}
	return out
}

// PrimeiroExistente: o primeiro caminho que é um arquivo.
func PrimeiroExistente(cs []string) string {
	for _, c := range cs {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// EsperaDeReligar: quanto esperar depois da n-ésima queda seguida (0 = a primeira): 10 s, 30 s, 60 s, depois 5 min.
func EsperaDeReligar(n int) time.Duration {
	esperas := []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second}
	if n >= 0 && n < len(esperas) {
		return esperas[n]
	}
	return 5 * time.Minute
}

type processo interface {
	Stderr() io.Reader
	Wait() error
	Matar()
}

// Gerente liga, vigia e desliga o cloudflared.
type Gerente struct {
	dirLogs string
	aoMudar func(Estado)

	mu     sync.Mutex
	est    Estado
	cancel context.CancelFunc
	feito  chan struct{}

	// ganchos dos testes
	localizar     func() string
	lancar        func(ctx context.Context, exe string, args, env []string) (processo, error)
	esperas       func(n int) time.Duration
	limiteConexao time.Duration
	baixar        func(ctx context.Context) (string, error)

	recusado    [32]byte // resumo do token que a Cloudflare recusou (só vale com temRecusado)
	temRecusado bool
}

// Novo: dirLogs é onde fica o cloudflared.log (cortado em 1 MB); aoMudar é chamado a cada mudança de estado (pode ser nil).
func Novo(dirLogs string, aoMudar func(Estado)) *Gerente {
	return &Gerente{dirLogs: dirLogs, aoMudar: aoMudar, localizar: localizarPadrao, lancar: lancarReal, esperas: EsperaDeReligar,
		limiteConexao: 30 * time.Second, baixar: baixarPadrao}
}

func localizarPadrao() string {
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p
	}
	return PrimeiroExistente(Candidatos(os.Getenv))
}

// Localizar: o caminho do cloudflared ("" = não instalado).
func (g *Gerente) Localizar() string { return g.localizar() }

// Estado: o estado de agora, com o caminho do cloudflared (o que a tela precisa para mostrar o comando de instalação).
func (g *Gerente) Estado() Estado {
	g.mu.Lock()
	e := g.est
	g.mu.Unlock()
	if e.Exe == "" {
		e.Exe = g.localizar()
	}
	return e
}

// mudar muda o estado e avisa (fora do trava).
func (g *Gerente) mudar(f func(*Estado)) {
	g.mu.Lock()
	f(&g.est)
	e := g.est
	g.mu.Unlock()
	if g.aoMudar != nil {
		g.aoMudar(e)
	}
}

// Ligar começa a ligar o túnel e volta logo: o estado fica "conectando" até o cloudflared dizer o endereço (30 s no
// máximo; senão "não respondeu"). Já ligado, não faz nada. tokenNomeado e hostNomeado só valem no modo nomeado.
func (g *Gerente) Ligar(ctx context.Context, modo Modo, porta int, tokenNomeado, hostNomeado string) error {
	if modo != ModoRapido && modo != ModoNomeado {
		return errors.New("modo de túnel desconhecido")
	}
	hostNomeado = strings.ToLower(strings.TrimSpace(hostNomeado))
	if modo == ModoNomeado {
		if tokenNomeado == "" {
			return ErrSemToken
		}
		g.mu.Lock()
		recusado := g.temRecusado && g.recusado == resumo(tokenNomeado)
		g.mu.Unlock()
		if recusado {
			return ErrTokenRecusado
		}
		if !HostValido(hostNomeado) {
			return ErrHostInvalido
		}
	}
	exe := g.localizar()
	if exe == "" {
		return ErrSemCloudflared
	}
	g.mu.Lock()
	if g.cancel != nil {
		g.mu.Unlock()
		return nil
	}
	ctx, cancelar := context.WithCancel(ctx)
	feito := make(chan struct{})
	g.cancel, g.feito = cancelar, feito
	g.mu.Unlock()
	g.mudar(func(e *Estado) { *e = Estado{Conectando: true, Modo: modo, Exe: exe} })
	go func() {
		defer close(feito)
		g.laco(ctx, exe, modo, porta, tokenNomeado, hostNomeado)
	}()
	return nil
}

// EsquecerRecusa: o dono salvou um token de novo; o túnel com nome pode ligar outra vez.
func (g *Gerente) EsquecerRecusa() {
	g.mu.Lock()
	g.temRecusado = false
	g.mu.Unlock()
}

// Desligar encerra o cloudflared e espera o laço acabar. Pode ser chamado a qualquer hora.
func (g *Gerente) Desligar() {
	g.mu.Lock()
	cancelar, feito := g.cancel, g.feito
	g.cancel, g.feito = nil, nil
	g.mu.Unlock()
	if cancelar == nil {
		return
	}
	cancelar()
	<-feito
	g.mudar(func(e *Estado) { *e = Estado{Exe: e.Exe} })
}

func (g *Gerente) laco(ctx context.Context, exe string, modo Modo, porta int, token, hostNomeado string) {
	for tentativa := 0; ; {
		conectou, motivo, fatal := g.umaVez(ctx, exe, modo, porta, token, hostNomeado)
		if ctx.Err() != nil {
			return
		}
		if fatal {
			// token recusado: para de tentar e só religa com outro token
			g.mu.Lock()
			g.recusado, g.temRecusado = resumo(token), true
			g.cancel, g.feito = nil, nil
			g.mu.Unlock()
			g.mudar(func(e *Estado) {
				e.Ligado, e.Conectando, e.Host, e.Erro = false, false, "", ErrTokenRecusado.Error()
			})
			return
		}
		if conectou {
			tentativa = 0
		}
		espera := g.esperas(tentativa)
		tentativa++
		g.mudar(func(e *Estado) {
			e.Ligado, e.Conectando, e.Host = false, true, ""
			e.Erro = motivo + "; tentando de novo em " + strconv.Itoa(int(espera.Round(time.Second).Seconds())) + " s"
			if espera < time.Second {
				e.Erro = motivo + "; tentando de novo"
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
}

// umaVez roda o cloudflared até ele sair. Devolve se chegou a conectar e a frase do motivo da saída.
func (g *Gerente) umaVez(ctx context.Context, exe string, modo Modo, porta int, token, hostNomeado string) (conectou bool, motivo string, fatal bool) {
	motivo = "o túnel caiu"
	args, env := MontarComando(modo, porta, token, os.Environ())
	p, err := g.lancar(ctx, exe, args, env)
	if err != nil {
		return false, "não foi possível iniciar o cloudflared", false
	}
	log := abrirLog(g.dirLogs, token)
	defer log.fechar()
	achou := make(chan string, 1)
	recusou := make(chan struct{}, 1)
	bloqueado := make(chan struct{}, 1)
	leu := make(chan struct{})
	go func() {
		defer close(leu)
		sc := bufio.NewScanner(p.Stderr())
		sc.Buffer(make([]byte, 64<<10), 256<<10)
		enviado := false
		for sc.Scan() {
			linha := sc.Text()
			log.linha(linha)
			if BloqueioLocal(linha) {
				select {
				case bloqueado <- struct{}{}:
				default:
				}
			}
			if modo == ModoNomeado && ErroFatalDeToken(linha) {
				select {
				case recusou <- struct{}{}:
				default:
				}
			}
			if enviado {
				continue
			}
			if h, ok := LerLinha(linha, modo); ok {
				if modo == ModoNomeado {
					h = hostNomeado
				}
				enviado = true
				achou <- h
			}
		}
	}()
	saiu := make(chan struct{})
	go func() { _ = p.Wait(); close(saiu) }()
	limite := time.NewTimer(g.limiteConexao)
	defer limite.Stop()
	semResposta := limite.C
	barrado := false
loop:
	for {
		select {
		case <-bloqueado:
			barrado = true
			msg := MsgBloqueioLocal + exe
			g.mudar(func(e *Estado) { e.Erro = msg })
		case h := <-achou:
			semResposta = nil
			conectou = true
			g.mudar(func(e *Estado) { e.Ligado, e.Conectando, e.Host, e.Erro = true, false, h, "" })
		case <-semResposta:
			semResposta = nil
			motivo = "o túnel não respondeu; confira a internet"
			if modo == ModoRapido {
				motivo = "o túnel rápido não respondeu; confira a internet"
			}
			if barrado {
				motivo = MsgBloqueioLocal + exe
			}
			g.mudar(func(e *Estado) { e.Erro = motivo })
			p.Matar()
		case <-recusou:
			fatal = true
			p.Matar()
		case <-ctx.Done():
			p.Matar()
			break loop
		case <-saiu:
			break loop
		}
	}
	<-saiu
	<-leu
	if !fatal {
		select {
		case <-recusou:
			fatal = !conectou
		default:
		}
	}
	return conectou, motivo, fatal
}

// --- cloudflared.log ---

const tetoLog = 1 << 20

type arquivoLog struct {
	f     *os.File
	token string
}

func abrirLog(dir, token string) *arquivoLog {
	if dir == "" {
		return &arquivoLog{}
	}
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "cloudflared.log")
	if st, err := os.Stat(p); err == nil && st.Size() > tetoLog {
		_ = os.Remove(p + ".old")
		_ = os.Rename(p, p+".old")
	}
	f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	return &arquivoLog{f: f, token: token}
}

// linha grava uma linha do cloudflared, sem o token (se ele aparecer, vira ***).
func (l *arquivoLog) linha(s string) {
	if l.f == nil {
		return
	}
	if l.token != "" {
		s = strings.ReplaceAll(s, l.token, "***")
	}
	_, _ = l.f.WriteString(s + "\n")
}

func (l *arquivoLog) fechar() {
	if l.f != nil {
		_ = l.f.Close()
	}
}

// --- processo de verdade ---

type procReal struct {
	cmd    *exec.Cmd
	stderr io.Reader
	solta  func()
}

func (p *procReal) Stderr() io.Reader { return p.stderr }
func (p *procReal) Wait() error {
	err := p.cmd.Wait()
	if p.solta != nil {
		p.solta()
	}
	return err
}
func (p *procReal) Matar() {
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

func lancarReal(ctx context.Context, exe string, args, env []string) (processo, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout = nil, nil
	ajustarProcesso(cmd)
	er, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	solta, err := prender(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	return &procReal{cmd: cmd, stderr: er, solta: solta}, nil
}

// DirLogs: a pasta onde o cloudflared.log é gravado (a pasta local da instância).
func (g *Gerente) DirLogs() string { return g.dirLogs }
