package main

// wsl_panel.go — Configurações → WSL2: o estado de cada distro e as ações
// sobre o WSL, só a pedido do usuário no painel (nada aqui roda sozinho).
//
//	GET  /api/wsl/panel              → wslPanelView (estado; não liga distro parada)
//	POST /api/wsl/panel/action       {distro, action, reopen} → 202, roda em segundo plano
//	GET  /api/wsl/panel/log?distro=  → últimas linhas do log do limite-memoria
//	POST /api/wsl/panel/limits       {distro, python_mb, general_mb} → grava /etc/limite-memoria.conf
//
// Estados: "desligado" (não está em `wsl -l --running`), "iniciando" (o Studio
// está ligando a distro ou rodando o comando de início), "ligado" (responde) e
// "travado": listada como ligada, mas nada roda nela. Em 2026-12-15 o WSL ficou
// assim (Wsl/Service/E_UNEXPECTED em todo comando) e aparecia como ligado.
//
// Ações: iniciar (liga a distro e roda o comando de início configurado num
// terminal visível, onde aparece o UAC do Windows), parar a distro
// (`wsl --terminate`), desligar o WSL (`wsl --shutdown`) e reiniciar (desligar e
// iniciar). Os terminais WSL que fecham ficam com a receita guardada pela
// restauração de queda do WSL (restore_wsl_lost.go): ao reiniciar, reabrem sozinhos
// depois do init; ao parar, a faixa pergunta se reabre; sem "reabrir", a receita
// é descartada (a cópia em quedas-wsl/ continua para o comando `restaurar`).
// Cada ação vai para o host-life.log e o events.log com quem pediu.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	wslPanelProbeTimeout = 15 * time.Second
	wslPanelListTimeout  = 15 * time.Second
	wslPanelStopTimeout  = 90 * time.Second
	wslPanelCacheFor     = 3 * time.Second
	wslPanelKills        = 5
	wslPanelLogLines     = 200
)

// wslPlanMode: o que fazer com os terminais WSL que fecham por uma ação pedida.
type wslPlanMode int

const (
	wslPlanReopen  wslPlanMode = iota // reabrir sozinho (o WSL volta: reiniciar)
	wslPlanAsk                        // guardar e perguntar na faixa (parar/desligar)
	wslPlanDiscard                    // não reabrir
)

// wslPanelTerm: um terminal WSL aberto no Studio.
type wslPanelTerm struct {
	Pane   int    `json:"pane"`
	Distro string `json:"distro"`
	Title  string `json:"title,omitempty"`
}

type wslMount struct {
	Path   string `json:"path"`
	FS     string `json:"fs"`
	Source string `json:"source"`
}

type wslPool struct {
	Name   string `json:"name"`
	Health string `json:"health"`
}

// wslLimiter: o serviço systemd limite-memoria (mata processos que passam do limite).
type wslLimiter struct {
	Installed bool     `json:"installed"`
	Active    string   `json:"active"`  // systemctl is-active
	Enabled   string   `json:"enabled"` // systemctl is-enabled
	PythonMB  int      `json:"python_mb,omitempty"`
	GeneralMB int      `json:"general_mb,omitempty"`
	Kills     []string `json:"kills,omitempty"` // últimos encerramentos (mais novo por último)
}

type wslDistroStatus struct {
	Name      string `json:"name"`
	Default   bool   `json:"default,omitempty"`
	State     string `json:"state"`           // desligado | iniciando | ligado | travado
	Error     string `json:"error,omitempty"` // travado: o que o wsl.exe respondeu
	UptimeSec int64  `json:"uptime_sec,omitempty"`
	MemTotal  uint64 `json:"mem_total,omitempty"`
	MemAvail  uint64 `json:"mem_avail,omitempty"`
	SwapTotal uint64 `json:"swap_total,omitempty"`
	SwapFree  uint64 `json:"swap_free,omitempty"`
	// Mounts: discos montados em /mnt (fora os do Windows e do WSLg); Pools: ZFS.
	Mounts  []wslMount  `json:"mounts,omitempty"`
	ZFS     bool        `json:"zfs,omitempty"` // zpool instalado
	Pools   []wslPool   `json:"pools,omitempty"`
	Limiter *wslLimiter `json:"limiter,omitempty"`
	// Risk: sinais, no boot atual, de que o WSL está para travar (ou travou)
	Risk      *wslRisk       `json:"risk,omitempty"`
	Terminals []wslPanelTerm `json:"terminals"`
	// o comando de início configurado (Configurações → Terminais)
	InitCommand string `json:"init_command,omitempty"`
	InitEnabled bool   `json:"init_enabled,omitempty"`
}

type wslPanelJob struct {
	Action  string    `json:"action"`
	Distro  string    `json:"distro,omitempty"`
	Phase   string    `json:"phase"`
	Started time.Time `json:"started"`
}

type wslPanelResult struct {
	Action  string    `json:"action"`
	Distro  string    `json:"distro,omitempty"`
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

type wslPanelView struct {
	Supported    bool              `json:"supported"`
	Distros      []wslDistroStatus `json:"distros"`
	WSLTerminals int               `json:"wsl_terminals"`
	Busy         *wslPanelJob      `json:"busy,omitempty"`
	Last         *wslPanelResult   `json:"last,omitempty"`
	ConfigPath   string            `json:"config_path,omitempty"`
	ReadAt       time.Time         `json:"read_at"`
}

// wslPanelDeps: o mundo de fora (trocado nos testes: nenhum wsl.exe de verdade).
type wslPanelDeps struct {
	supported bool
	run       cmdRunner
	distros   func() []string // instaladas, a padrão primeiro
	defDistro func() string
	initCfg   func(distro string) (WSLInitCfg, bool)
	ensure    func(ctx context.Context, distro string) error
	runInit   func(ctx context.Context, distro string, cfg WSLInitCfg) initOutcome
	terminals func() []wslPanelTerm
	// plan: a próxima queda do WSL foi pedida (false = sem restauração no ar)
	plan       func(mode wslPlanMode) bool
	cancelPlan func()
	log        func(msg string)
	configPath func() string
	now        func() time.Time
	sleep      func(time.Duration)
}

type wslPanel struct {
	d wslPanelDeps

	mu     sync.Mutex
	job    *wslPanelJob
	last   *wslPanelResult
	cache  *wslPanelView
	risk   map[string]wslRiskCache // por distro (minúsculas)
	cached time.Time
	wg     sync.WaitGroup // ações em segundo plano (testes)
}

func newWSLPanel(d wslPanelDeps) *wslPanel {
	if d.now == nil {
		d.now = time.Now
	}
	if d.sleep == nil {
		d.sleep = time.Sleep
	}
	if d.log == nil {
		d.log = func(string) {}
	}
	return &wslPanel{d: d}
}

// --- estado ---------------------------------------------------------------

// wslProbeScript: uma ida só à distro, que imprime linhas "CHAVE valor".
// Sem aspas duplas (passa pela linha de comando do Windows até o sh).
const wslProbeScript = `echo UP $(cut -d' ' -f1 /proc/uptime)
grep -E '^(MemTotal|MemAvailable|SwapTotal|SwapFree):' /proc/meminfo
awk '$2 ~ /^\/mnt\// {print "MNT", $2, $3, $1}' /proc/mounts
if command -v zpool >/dev/null 2>&1; then echo ZFS 1; zpool list -H -o name,health 2>/dev/null | sed 's/^/POOL /'; fi
if [ -e /etc/systemd/system/limite-memoria.service ] || [ -e /lib/systemd/system/limite-memoria.service ] || [ -e /etc/limite-memoria.conf ]; then
  echo LIM 1
  echo LIMACTIVE $(systemctl is-active limite-memoria 2>/dev/null)
  echo LIMENABLED $(systemctl is-enabled limite-memoria 2>/dev/null)
  grep -E '^LIMITE_(PYTHON|GERAL)_MB=' /etc/limite-memoria.conf 2>/dev/null | sed 's/^/LIMCFG /'
  tail -n 3000 /var/log/limite-memoria.log 2>/dev/null | grep -E '^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9:]{8} .*matando' | tail -n 5 | sed 's/^/KILL /'
fi
echo END`

// os sistemas de arquivos de /mnt que não são disco do usuário
var wslMountSkipFS = map[string]bool{"9p": true, "drvfs": true, "tmpfs": true, "overlay": true, "autofs": true, "virtiofs": true, "cgroup2": true, "binfmt_misc": true}

// parseWSLProbe preenche st com a saída de wslProbeScript. ok=false: a saída não terminou (cortada).
func parseWSLProbe(out string, st *wslDistroStatus) bool {
	done := false
	for _, ln := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		key, rest, _ := strings.Cut(strings.TrimSpace(ln), " ")
		rest = strings.TrimSpace(rest)
		switch key {
		case "UP":
			if f, err := strconv.ParseFloat(rest, 64); err == nil {
				st.UptimeSec = int64(f)
			}
		case "MemTotal:", "MemAvailable:", "SwapTotal:", "SwapFree:":
			f := strings.Fields(rest)
			if len(f) == 0 {
				continue
			}
			kb, err := strconv.ParseUint(f[0], 10, 64)
			if err != nil {
				continue
			}
			b := kb * 1024
			switch key {
			case "MemTotal:":
				st.MemTotal = b
			case "MemAvailable:":
				st.MemAvail = b
			case "SwapTotal:":
				st.SwapTotal = b
			case "SwapFree:":
				st.SwapFree = b
			}
		case "MNT":
			f := strings.Fields(rest)
			if len(f) < 3 || wslMountSkipFS[f[1]] || f[2] == "none" || strings.HasPrefix(f[0], "/mnt/wsl") {
				continue
			}
			if f[1] == "zfs" { // os datasets aparecem nos pools
				continue
			}
			if len(f[0]) == 6 && f[0][5] >= 'a' && f[0][5] <= 'z' && strings.HasPrefix(f[0], "/mnt/") && f[1] != "ext4" && f[1] != "xfs" && f[1] != "btrfs" {
				continue // /mnt/c e afins
			}
			dup := false
			for _, m := range st.Mounts {
				if m.Path == f[0] {
					dup = true
				}
			}
			if !dup {
				st.Mounts = append(st.Mounts, wslMount{Path: f[0], FS: f[1], Source: f[2]})
			}
		case "ZFS":
			st.ZFS = true
		case "POOL":
			f := strings.Fields(rest)
			if len(f) >= 2 {
				st.Pools = append(st.Pools, wslPool{Name: f[0], Health: f[1]})
			}
		case "LIM":
			if st.Limiter == nil {
				st.Limiter = &wslLimiter{}
			}
			st.Limiter.Installed = true
		case "LIMACTIVE", "LIMENABLED", "LIMCFG", "KILL":
			if st.Limiter == nil {
				st.Limiter = &wslLimiter{Installed: true}
			}
			switch key {
			case "LIMACTIVE":
				st.Limiter.Active = rest
			case "LIMENABLED":
				st.Limiter.Enabled = rest
			case "LIMCFG":
				k, v, _ := strings.Cut(rest, "=")
				n, _ := strconv.Atoi(strings.TrimSpace(v))
				if k == "LIMITE_PYTHON_MB" {
					st.Limiter.PythonMB = n
				} else if k == "LIMITE_GERAL_MB" {
					st.Limiter.GeneralMB = n
				}
			case "KILL":
				if r := []rune(rest); len(r) > 240 {
					rest = string(r[:240]) + "…"
				}
				st.Limiter.Kills = append(st.Limiter.Kills, rest)
			}
		case "END":
			done = true
		}
	}
	sort.Slice(st.Mounts, func(i, j int) bool { return st.Mounts[i].Path < st.Mounts[j].Path })
	return done
}

// wslErrText: o que o wsl.exe disse num erro (ele escreve no stdout, às vezes em UTF-16).
func wslErrText(out []byte, err error) string {
	parts := []string{}
	if t := cleanWSLText(out); t != "" {
		parts = append(parts, t)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if t := cleanWSLText(ee.Stderr); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 && err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "não respondeu no prazo"
		}
		parts = append(parts, err.Error())
	}
	s := strings.Join(parts, " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

func cleanWSLText(b []byte) string {
	t := strings.ReplaceAll(decodeMaybeUTF16(b), "\x00", "")
	return strings.Join(strings.Fields(t), " ")
}

func (p *wslPanel) runningDistros(ctx context.Context) ([]string, error) {
	out, err := p.d.run(ctx, wslPanelListTimeout, "wsl.exe", "-l", "--running", "-q")
	if err != nil {
		// sem distro ligada o wsl.exe sai com erro e uma frase: não é falha
		if names := parseWSLRunningNames(out); len(names) == 0 {
			return nil, nil
		}
	}
	return parseWSLRunningNames(out), nil
}

// probe lê o estado de uma distro já ligada. Nunca liga uma distro parada.
func (p *wslPanel) probe(ctx context.Context, distro string) (wslDistroStatus, error) {
	st := wslDistroStatus{Name: distro}
	out, err := p.d.run(ctx, wslPanelProbeTimeout, "wsl.exe", "-d", distro, "--exec", "sh", "-c", wslProbeScript)
	if err != nil {
		return st, errors.New(wslErrText(out, err))
	}
	if !parseWSLProbe(string(out), &st) {
		return st, errors.New("a resposta veio cortada")
	}
	return st, nil
}

// Status: o estado de todas as distros. A leitura fica guardada por 3 s (várias telas abertas).
func (p *wslPanel) Status(ctx context.Context) wslPanelView {
	p.mu.Lock()
	if p.cache != nil && p.d.now().Sub(p.cached) < wslPanelCacheFor {
		v := *p.cache
		v.Busy, v.Last = p.job, p.last
		p.mu.Unlock()
		return v
	}
	p.mu.Unlock()
	v := p.read(ctx)
	p.mu.Lock()
	p.cache, p.cached = &v, p.d.now()
	v.Busy, v.Last = p.job, p.last
	p.mu.Unlock()
	return v
}

func (p *wslPanel) invalidate() {
	p.mu.Lock()
	p.cache = nil
	p.mu.Unlock()
}

func (p *wslPanel) read(ctx context.Context) wslPanelView {
	v := wslPanelView{Supported: p.d.supported, ReadAt: p.d.now(), Distros: []wslDistroStatus{}}
	if p.d.configPath != nil {
		v.ConfigPath = p.d.configPath()
	}
	if !p.d.supported {
		return v
	}
	installed := p.d.distros()
	def := ""
	if p.d.defDistro != nil {
		def = p.d.defDistro()
	}
	if def == "" && len(installed) > 0 {
		def = installed[0]
	}
	running, _ := p.runningDistros(ctx)
	isRunning := map[string]bool{}
	for _, r := range running {
		isRunning[strings.ToLower(r)] = true
	}
	terms := []wslPanelTerm{}
	if p.d.terminals != nil {
		terms = p.d.terminals()
	}
	v.WSLTerminals = len(terms)
	p.mu.Lock()
	job := p.job
	p.mu.Unlock()
	// as distros ligadas respondem ao mesmo tempo (uma travada não segura as outras)
	type res struct {
		st  wslDistroStatus
		err error
	}
	results := make([]res, len(installed))
	var wg sync.WaitGroup
	for i, d := range installed {
		if !isRunning[strings.ToLower(d)] {
			continue
		}
		wg.Add(1)
		go func(i int, d string) {
			defer wg.Done()
			st, err := p.probe(ctx, d)
			if err == nil {
				st.Risk = p.riskFor(ctx, d, st.UptimeSec)
			} else {
				st.Risk = p.lastRisk(d) // travado: o que se viu antes de parar de responder
			}
			results[i] = res{st, err}
		}(i, d)
	}
	wg.Wait()
	for i, d := range installed {
		st := results[i].st
		st.Name = d
		st.Default = strings.EqualFold(d, def)
		starting := job != nil && (job.Action == "start" || job.Action == "restart") && strings.EqualFold(job.Distro, d)
		switch {
		case !isRunning[strings.ToLower(d)]:
			st = wslDistroStatus{Name: d, Default: st.Default, State: "desligado"}
			if starting {
				st.State = "iniciando"
			}
		case results[i].err != nil:
			st = wslDistroStatus{Name: d, Default: st.Default, State: "travado", Error: results[i].err.Error(), Risk: st.Risk}
			if starting {
				st.State = "iniciando"
			}
		case starting:
			st.State = "iniciando"
		default:
			st.State = "ligado"
		}
		st.Terminals = []wslPanelTerm{}
		for _, t := range terms {
			if strings.EqualFold(t.Distro, d) {
				st.Terminals = append(st.Terminals, t)
			}
		}
		if p.d.initCfg != nil {
			if c, ok := p.d.initCfg(d); ok {
				st.InitCommand, st.InitEnabled = c.Command, c.Enabled && strings.TrimSpace(c.Command) != ""
			}
		}
		v.Distros = append(v.Distros, st)
	}
	return v
}

// --- risco de travar --------------------------------------------------------
//
// Antes de o WSL travar (Wsl/Service/E_UNEXPECTED em todo wsl.exe), o log do
// boot mostra: "hv_vmbus: ring alloc: order-7 contiguous failed, using vzalloc"
// (memória fragmentada), "ERROR: No buffer space available @telemetry.cpp"
// (ENOBUFS no hv_sock) e o OOM killer ("Out of memory: Killed process").
// Lido sem sudo (dmesg e o journal do usuário); com `sudo -n` sem senha, o
// journal inteiro do boot. A leitura vale por 1 min (não pesa a cada 5 s).

const wslRiskEvery = time.Minute

const wslRiskScript = `t=/tmp/.bethstudio-risco.$$
if sudo -n true 2>/dev/null; then echo SRC journal; sudo -n journalctl -b -q --no-pager -n 50000 >$t 2>/dev/null; else echo SRC dmesg; { dmesg 2>/dev/null; journalctl -b -q --no-pager -n 50000 2>/dev/null; } >$t; fi
grep -oE 'contiguous failed|No buffer space available|Out of memory: Killed process' $t | sort | uniq -c | sed 's/^ */RISKN /'
grep -E 'contiguous failed|No buffer space available|Out of memory: Killed process' $t | tail -n 3 | cut -c1-240 | sed 's/^/RISK /'
rm -f $t
echo END`

type wslRiskSignal struct {
	Kind  string `json:"kind"` // vmbus | enobufs | oom
	Label string `json:"label"`
	Count int    `json:"count"`
}

type wslRisk struct {
	Signals  []wslRiskSignal `json:"signals"`
	Examples []string        `json:"examples,omitempty"`
	Source   string          `json:"source,omitempty"` // journal | dmesg
}

type wslRiskCache struct {
	at     time.Time
	uptime int64
	risk   *wslRisk
}

var wslRiskKinds = []struct{ match, kind, label string }{
	{"contiguous failed", "vmbus", "memória fragmentada (hv_vmbus: contiguous failed)"},
	{"No buffer space available", "enobufs", "sem buffer no hv_sock (No buffer space available)"},
	{"Out of memory: Killed process", "oom", "OOM killer matou processos"},
}

// parseWSLRisk: nil quando não há sinal nenhum.
func parseWSLRisk(out string) *wslRisk {
	r := &wslRisk{}
	for _, ln := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		key, rest, _ := strings.Cut(strings.TrimSpace(ln), " ")
		switch key {
		case "SRC":
			r.Source = strings.TrimSpace(rest)
		case "RISKN":
			n, what, _ := strings.Cut(strings.TrimSpace(rest), " ")
			c, _ := strconv.Atoi(n)
			for _, k := range wslRiskKinds {
				if strings.TrimSpace(what) == k.match && c > 0 {
					r.Signals = append(r.Signals, wslRiskSignal{Kind: k.kind, Label: k.label, Count: c})
				}
			}
		case "RISK":
			r.Examples = append(r.Examples, strings.TrimSpace(rest))
		}
	}
	if len(r.Signals) == 0 {
		return nil
	}
	sort.Slice(r.Signals, func(i, j int) bool { return r.Signals[i].Kind < r.Signals[j].Kind })
	return r
}

// riskFor: os sinais do boot atual (lidos de novo a cada minuto ou quando a VM reinicia).
func (p *wslPanel) riskFor(ctx context.Context, distro string, uptime int64) *wslRisk {
	key := strings.ToLower(distro)
	p.mu.Lock()
	c, ok := p.risk[key]
	p.mu.Unlock()
	if ok && p.d.now().Sub(c.at) < wslRiskEvery && uptime >= c.uptime {
		return c.risk
	}
	out, err := p.d.run(ctx, wslPanelProbeTimeout, "wsl.exe", "-d", distro, "--exec", "sh", "-c", wslRiskScript)
	if err != nil || !strings.Contains(string(out), "END") {
		return c.risk // sem leitura nova: fica a anterior
	}
	r := parseWSLRisk(string(out))
	p.mu.Lock()
	if p.risk == nil {
		p.risk = map[string]wslRiskCache{}
	}
	p.risk[key] = wslRiskCache{at: p.d.now(), uptime: uptime, risk: r}
	p.mu.Unlock()
	return r
}

func (p *wslPanel) lastRisk(distro string) *wslRisk {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.risk[strings.ToLower(distro)].risk
}

// --- ações -----------------------------------------------------------------

var errWSLPanelBusy = errors.New("outra ação do WSL ainda está em andamento")

var wslActionLabel = map[string]string{
	"start":     "iniciar",
	"terminate": "parar a distro",
	"shutdown":  "desligar o WSL",
	"restart":   "reiniciar o WSL",
}

func (p *wslPanel) findDistro(name string) (string, bool) {
	for _, d := range p.d.distros() {
		if strings.EqualFold(d, name) {
			return d, true
		}
	}
	return "", false
}

// closing: os terminais WSL que a ação fecha.
func (p *wslPanel) closing(action, distro string) []wslPanelTerm {
	if p.d.terminals == nil || action == "start" {
		return nil
	}
	var out []wslPanelTerm
	for _, t := range p.d.terminals() {
		if action != "terminate" || strings.EqualFold(t.Distro, distro) {
			out = append(out, t)
		}
	}
	return out
}

// Act começa uma ação em segundo plano. who: quem pediu (vai para os logs).
func (p *wslPanel) Act(action, distro string, reopen bool, who string) (string, error) {
	if !p.d.supported {
		return "", errors.New("o painel do WSL só existe no Windows")
	}
	if _, ok := wslActionLabel[action]; !ok {
		return "", errors.New("ação desconhecida")
	}
	if action != "shutdown" {
		d, ok := p.findDistro(distro)
		if !ok || !distroRe.MatchString(d) {
			return "", fmt.Errorf("distro %q não está instalada", distro)
		}
		distro = d
	} else if distro != "" {
		if d, ok := p.findDistro(distro); ok {
			distro = d
		}
	}
	p.mu.Lock()
	if p.job != nil {
		p.mu.Unlock()
		return "", errWSLPanelBusy
	}
	p.job = &wslPanelJob{Action: action, Distro: distro, Phase: "começando", Started: p.d.now()}
	p.cache = nil
	p.mu.Unlock()

	closing := p.closing(action, distro)
	p.note(fmt.Sprintf("WSL: %s pedido por %s (distro %s, %d terminais WSL fecham, reabrir=%v)", wslActionLabel[action], who, orDash(distro), len(closing), reopen),
		"WSL acao=%s distro=%s quem=%s fecha=%d reabrir=%v", action, orDash(distro), who, len(closing), reopen)

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		ok, msg := p.do(action, distro, reopen, len(closing))
		p.mu.Lock()
		p.job = nil
		p.last = &wslPanelResult{Action: action, Distro: distro, OK: ok, Message: msg, At: p.d.now()}
		p.cache = nil
		p.mu.Unlock()
		p.note(fmt.Sprintf("WSL: %s (%s): %s", wslActionLabel[action], orDash(distro), msg),
			"WSL acao=%s distro=%s fim ok=%v msg=%s", action, orDash(distro), ok, msg)
	}()
	switch action {
	case "start":
		return "Iniciando " + distro + ".", nil
	case "terminate":
		return "Parando " + distro + ".", nil
	case "shutdown":
		return "Desligando o WSL.", nil
	}
	return "Reiniciando o WSL.", nil
}

func (p *wslPanel) note(life, format string, args ...any) {
	p.d.log(life)
	eventsLog.note("studio", format, args...)
}

func (p *wslPanel) phase(s string) {
	p.mu.Lock()
	if p.job != nil {
		p.job.Phase = s
	}
	p.cache = nil
	p.mu.Unlock()
}

func (p *wslPanel) do(action, distro string, reopen bool, closing int) (bool, string) {
	switch action {
	case "start":
		return p.start(distro)
	case "terminate":
		mode := p.planFor(reopen, false, closing)
		p.phase("parando a distro")
		if err := p.stop("--terminate", distro); err != nil {
			p.cancel(mode)
			return false, "não consegui parar " + distro + ": " + err.Error()
		}
		return true, stoppedText(distro+" parou", closing, reopen, mode)
	case "shutdown":
		mode := p.planFor(reopen, false, closing)
		p.phase("desligando o WSL")
		if err := p.shutdown(); err != nil {
			p.cancel(mode)
			return false, "não consegui desligar o WSL: " + err.Error()
		}
		return true, stoppedText("O WSL foi desligado", closing, reopen, mode)
	case "restart":
		mode := p.planFor(reopen, true, closing)
		p.phase("desligando o WSL")
		if err := p.shutdown(); err != nil {
			p.cancel(mode)
			return false, "não consegui desligar o WSL: " + err.Error()
		}
		if mode == wslPlanReopen && closing > 0 {
			// a restauração liga o WSL, roda o comando de início e reabre os terminais
			return true, fmt.Sprintf("O WSL foi desligado. O Studio liga de novo, roda o comando de início e reabre os %d terminais WSL (acompanhe na faixa da restauração).", closing)
		}
		p.d.sleep(2 * time.Second)
		ok, msg := p.start(distro)
		return ok, "O WSL foi desligado. " + msg
	}
	return false, "ação desconhecida"
}

// planFor: avisa a restauração antes de fechar os terminais. -1 = nada planejado.
func (p *wslPanel) planFor(reopen, restart bool, closing int) wslPlanMode {
	if closing == 0 || p.d.plan == nil {
		return -1
	}
	mode := wslPlanDiscard
	if reopen {
		mode = wslPlanAsk
		if restart {
			mode = wslPlanReopen
		}
	}
	if !p.d.plan(mode) {
		return -1
	}
	return mode
}

func (p *wslPanel) cancel(mode wslPlanMode) {
	if mode >= 0 && p.d.cancelPlan != nil {
		p.d.cancelPlan()
	}
}

func stoppedText(head string, closing int, reopen bool, mode wslPlanMode) string {
	switch {
	case closing == 0:
		return head + "."
	case mode == wslPlanAsk:
		return fmt.Sprintf("%s. A receita dos %d terminais WSL ficou guardada: a faixa da restauração pergunta se reabre (o WSL liga de novo ao reabrir).", head, closing)
	case mode == wslPlanDiscard && !reopen:
		return fmt.Sprintf("%s. Os %d terminais WSL fecharam e não vão ser reabertos.", head, closing)
	}
	return fmt.Sprintf("%s. %d terminais WSL fecharam.", head, closing)
}

func (p *wslPanel) stop(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), wslPanelStopTimeout)
	defer cancel()
	out, err := p.d.run(ctx, wslPanelStopTimeout, "wsl.exe", args...)
	if err != nil {
		return errors.New(wslErrText(out, err))
	}
	return nil
}

// shutdown: `wsl --shutdown`; travado, ele pode falhar: tenta `--shutdown --force` (WSL 2.x).
func (p *wslPanel) shutdown() error {
	err := p.stop("--shutdown")
	if err == nil {
		return nil
	}
	p.phase("forçando o desligamento")
	if err2 := p.stop("--shutdown", "--force"); err2 == nil {
		return nil
	}
	return err
}

// start liga a distro e roda o comando de início num terminal visível.
func (p *wslPanel) start(distro string) (bool, string) {
	p.phase("ligando " + distro)
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	if p.d.ensure == nil {
		return false, "o Studio não consegue ligar o WSL agora"
	}
	if err := p.d.ensure(ctx, distro); err != nil {
		return false, err.Error()
	}
	cfg, ok := WSLInitCfg{}, false
	if p.d.initCfg != nil {
		cfg, ok = p.d.initCfg(distro)
	}
	if !ok || !cfg.Enabled || strings.TrimSpace(cfg.Command) == "" || p.d.runInit == nil {
		return true, distro + " ligou (sem comando de início configurado)."
	}
	p.phase("rodando " + cfg.Command)
	out := p.d.runInit(ctx, distro, cfg)
	switch {
	case out.ClosedByUser:
		return true, fmt.Sprintf("%s ligou; o terminal do comando de início (%s) foi fechado antes de terminar.", distro, cfg.Command)
	case out.TimedOut:
		return true, fmt.Sprintf("%s ligou; o comando de início (%s) não terminou no tempo máximo. Veja o terminal dele.", distro, cfg.Command)
	case out.Err != "":
		return false, fmt.Sprintf("%s ligou, mas o comando de início (%s) falhou: %s. Veja o terminal dele.", distro, cfg.Command, out.Err)
	}
	return true, fmt.Sprintf("%s ligou e o comando de início (%s) terminou bem.", distro, cfg.Command)
}

// --- limite-memoria ---------------------------------------------------------

// Log: as últimas linhas do log do limite-memoria (só com a distro ligada).
func (p *wslPanel) Log(ctx context.Context, distro string) (string, error) {
	d, ok := p.findDistro(distro)
	if !ok {
		return "", fmt.Errorf("distro %q não está instalada", distro)
	}
	running, _ := p.runningDistros(ctx)
	if !containsFold(running, d) {
		return "", errors.New(d + " está desligada")
	}
	out, err := p.d.run(ctx, wslPanelProbeTimeout, "wsl.exe", "-d", d, "--exec", "tail", "-n", strconv.Itoa(wslPanelLogLines), "/var/log/limite-memoria.log")
	if err != nil {
		return "", errors.New(wslErrText(out, err))
	}
	return string(out), nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// SetLimits grava os limites em /etc/limite-memoria.conf (cópia antes) e reinicia o serviço.
func (p *wslPanel) SetLimits(ctx context.Context, distro string, pythonMB, generalMB int, who string) error {
	if pythonMB < 512 || pythonMB > 262144 || generalMB < 512 || generalMB > 262144 {
		return errors.New("use limites de 512 a 262144 MB")
	}
	d, ok := p.findDistro(distro)
	if !ok {
		return fmt.Errorf("distro %q não está instalada", distro)
	}
	running, _ := p.runningDistros(ctx)
	if !containsFold(running, d) {
		return errors.New(d + " está desligada")
	}
	script := fmt.Sprintf("f=/etc/limite-memoria.conf; [ -f $f ] || exit 3; cp $f $f.bak-studio && "+
		"sed -i -E 's/^LIMITE_PYTHON_MB=.*/LIMITE_PYTHON_MB=%d/; s/^LIMITE_GERAL_MB=.*/LIMITE_GERAL_MB=%d/' $f && "+
		"systemctl restart limite-memoria", pythonMB, generalMB)
	out, err := p.d.run(ctx, wslPanelProbeTimeout, "wsl.exe", "-d", d, "-u", "root", "--exec", "sh", "-c", script)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 3 {
			return errors.New("/etc/limite-memoria.conf não existe nessa distro")
		}
		return errors.New(wslErrText(out, err))
	}
	p.invalidate()
	p.note(fmt.Sprintf("WSL: limites do limite-memoria em %s trocados por %s (python %d MB, geral %d MB)", d, who, pythonMB, generalMB),
		"WSL limite_memoria distro=%s quem=%s python_mb=%d geral_mb=%d", d, who, pythonMB, generalMB)
	return nil
}

// --- HTTP ------------------------------------------------------------------

func (s *server) serveWSLPanel(w http.ResponseWriter, r *http.Request) {
	p := s.hub.wslPanel()
	switch r.URL.Path {
	case "/api/wsl/panel":
		if r.Method != http.MethodGet {
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, p.Status(ctx))
	case "/api/wsl/panel/log":
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		text, err := p.Log(ctx, r.URL.Query().Get("distro"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": text})
	case "/api/wsl/panel/action", "/api/wsl/panel/limits":
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "use POST application/json", http.StatusBadRequest)
			return
		}
		if s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var req struct {
			Distro    string `json:"distro"`
			Action    string `json:"action"`
			Reopen    bool   `json:"reopen"`
			PythonMB  int    `json:"python_mb"`
			GeneralMB int    `json:"general_mb"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
			return
		}
		who := "o usuário no painel Configurações → WSL2"
		if r.URL.Path == "/api/wsl/panel/limits" {
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			if err := p.SetLimits(ctx, req.Distro, req.PythonMB, req.GeneralMB, who); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Limites gravados; o limite-memoria foi reiniciado."})
			return
		}
		msg, err := p.Act(req.Action, req.Distro, req.Reopen, who)
		if errors.Is(err, errWSLPanelBusy) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "message": msg})
	default:
		http.NotFound(w, r)
	}
}

// --- ligação com o hub -------------------------------------------------------

var (
	wslPanelOnce sync.Once
	wslPanelInst *wslPanel
)

// wslPanel: o painel do WSL deste Studio (criado na primeira vez).
func (h *hub) wslPanel() *wslPanel {
	wslPanelOnce.Do(func() {
		gate, _ := h.wslGate.(*wslGate)
		wslPanelInst = newWSLPanel(wslPanelDeps{
			supported: runtime.GOOS == "windows",
			run:       execRunner, // o mesmo wsl.exe do wslGate
			distros:   listWSLDistros,
			defDistro: readDefaultWSLDistro,
			initCfg:   settings.wslInitFor,
			ensure: func(ctx context.Context, distro string) error {
				if gate == nil {
					return errors.New("o Studio não consegue ligar o WSL agora")
				}
				return gate.Ensure(ctx, distro)
			},
			runInit: func(ctx context.Context, distro string, cfg WSLInitCfg) initOutcome {
				return (&hubRestoreEnv{h: h}).PanelInit(ctx, distro, cfg)
			},
			terminals: h.wslPanelTerms,
			plan: func(mode wslPlanMode) bool {
				if h.restore == nil {
					return false
				}
				h.restore.planWSLStop(mode)
				return true
			},
			cancelPlan: func() {
				if h.restore != nil {
					h.restore.cancelWSLRestart()
				}
			},
			log:        lifeLog,
			configPath: func() string { return filepath.Join(windowsHomeDir(), ".wslconfig") },
		})
	})
	return wslPanelInst
}

// wslPanelTerms: os terminais WSL abertos agora, com a distro de cada um.
func (h *hub) wslPanelTerms() []wslPanelTerm {
	panes := h.sysmonPanes()
	specs, _ := loadSpecs(specsPath())
	byID := map[int]paneSpec{}
	for _, s := range specs.Specs {
		byID[s.PaneID] = s
	}
	installed := listWSLDistros()
	def := readDefaultWSLDistro()
	if def == "" && len(installed) > 0 {
		def = installed[0]
	}
	out := []wslPanelTerm{}
	for _, pn := range panes {
		if pn.Kind != "wsl" {
			continue
		}
		d := def
		if s, ok := byID[pn.ID]; ok {
			if x := wslDistroForShell(s.ShellID, s.Distro, installed, def); x != "" {
				d = x
			}
		}
		out = append(out, wslPanelTerm{Pane: pn.ID, Distro: d, Title: pn.Title})
	}
	return out
}

// wslPanelInitBoot: o "Iniciar" do painel usa um marcador próprio, para não cruzar
// com uma restauração ou com o "Testar agora".
func wslPanelInitBoot(boot string) string { return boot + "-painel" }

// PanelInit: o comando de início pelo painel (o mesmo terminal visível da restauração).
func (e *hubRestoreEnv) PanelInit(ctx context.Context, distro string, cfg WSLInitCfg) initOutcome {
	boot := ""
	if g := e.h.wslGate; g != nil {
		boot = g.BootID(ctx, distro)
	}
	return runInitTerminal(ctx, &hubInitTerm{e: e, skip: make(chan struct{})}, distro, wslPanelInitBoot(boot), cfg, initHooks{})
}
