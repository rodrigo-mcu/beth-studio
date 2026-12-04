package main

// automations.go — automações agendadas (docs/superpowers/specs/2026-12-04-automacoes-agendadas-design.md).
//
// O usuário cadastra um prompt para rodar em horário fixo; no horário o Studio
// abre (ou reaproveita) um terminal com o agente e digita o prompt. Opcional e
// desligado por padrão. Este arquivo é o modelo, o cron e o coordenador, sem
// nada do hub; automations_wire.go liga ao Studio e à API.
//
// Segurança: o prompt é só texto do usuário e só é enviado depois que o
// processo do agente é reconhecido no terminal (nunca cai num shell); nada
// que saia de um agente é executado; o log guarda só id, nome, hora e
// resultado.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	autoTick          = 20 * time.Second
	autoGrace         = 90 * time.Second // acima disso desde a última olhada = Studio parado/PC dormindo
	autoMaxItems      = 50
	autoMaxHistory    = 100
	autoMaxPrompt     = 8000
	autoDefaultPerHr  = 6
	autoMaxPerHr      = 60
	autoMaxCatchupMin = 1440
	autoSaveEvery     = 5 * time.Minute
	autoPrecheckTime  = 30
	autoPrecheckMax   = 120
)

// --- cron ------------------------------------------------------------------

type cronSpec struct {
	min, hour, dom, month, dow uint64
	domStar, dowStar           bool
}

func parseCronField(f string, lo, hi int, dow bool) (uint64, bool, error) {
	var bits uint64
	star := false
	for _, part := range strings.Split(f, ",") {
		if part == "" {
			return 0, false, errors.New("campo vazio")
		}
		step := 1
		rng := part
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return 0, false, fmt.Errorf("passo inválido em %q", part)
			}
			step, rng = n, part[:i]
		}
		a, b := lo, hi
		switch {
		case rng == "*":
			if step == 1 && len(strings.Split(f, ",")) == 1 {
				star = true
			}
		case strings.Contains(rng, "-"):
			p := strings.SplitN(rng, "-", 2)
			x, e1 := strconv.Atoi(p[0])
			y, e2 := strconv.Atoi(p[1])
			if e1 != nil || e2 != nil {
				return 0, false, fmt.Errorf("intervalo inválido %q", rng)
			}
			a, b = x, y
		default:
			x, err := strconv.Atoi(rng)
			if err != nil {
				return 0, false, fmt.Errorf("valor inválido %q", rng)
			}
			a, b = x, x
			if step != 1 || strings.Contains(part, "/") {
				b = hi // "5/10" = de 5 até o fim, de 10 em 10
			}
		}
		if a < lo || b > hi || a > b {
			return 0, false, fmt.Errorf("%q fora de %d-%d", part, lo, hi)
		}
		for v := a; v <= b; v += step {
			bits |= 1 << uint(v)
		}
	}
	if dow && bits&(1<<7) != 0 { // 7 também é domingo
		bits = bits&^(1<<7) | 1
	}
	return bits, star, nil
}

func parseCron(expr string) (cronSpec, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return cronSpec{}, errors.New("o cron precisa de 5 campos: minuto hora dia-do-mês mês dia-da-semana")
	}
	var c cronSpec
	var err error
	if c.min, _, err = parseCronField(f[0], 0, 59, false); err != nil {
		return c, fmt.Errorf("minuto: %w", err)
	}
	if c.hour, _, err = parseCronField(f[1], 0, 23, false); err != nil {
		return c, fmt.Errorf("hora: %w", err)
	}
	if c.dom, c.domStar, err = parseCronField(f[2], 1, 31, false); err != nil {
		return c, fmt.Errorf("dia do mês: %w", err)
	}
	if c.month, _, err = parseCronField(f[3], 1, 12, false); err != nil {
		return c, fmt.Errorf("mês: %w", err)
	}
	if c.dow, c.dowStar, err = parseCronField(f[4], 0, 7, true); err != nil {
		return c, fmt.Errorf("dia da semana: %w", err)
	}
	return c, nil
}

func (c cronSpec) dayOK(t time.Time) bool {
	d := c.dom&(1<<uint(t.Day())) != 0
	w := c.dow&(1<<uint(t.Weekday())) != 0
	switch {
	case c.domStar && c.dowStar:
		return true
	case c.domStar:
		return w
	case c.dowStar:
		return d
	default:
		return d || w // cron clássico: os dois restritos combinam com OU
	}
}

// next: o primeiro horário estritamente depois de after que casa, no fuso do after.
func (c cronSpec) next(after time.Time) (time.Time, bool) {
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for t.Before(limit) {
		if c.month&(1<<uint(t.Month())) == 0 {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.dayOK(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if c.hour&(1<<uint(t.Hour())) == 0 {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if c.min&(1<<uint(t.Minute())) == 0 {
			t = t.Add(time.Minute)
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

// --- modelo ----------------------------------------------------------------

type autoSchedule struct {
	Kind     string `json:"kind"` // cron | every | daily | weekly
	Cron     string `json:"cron,omitempty"`
	EveryMin int    `json:"every_min,omitempty"`
	Time     string `json:"time,omitempty"` // HH:MM
	Days     []int  `json:"days,omitempty"` // 0 = domingo ... 6 = sábado
}

type autoPrecheck struct {
	Kind       string `json:"kind"` // none | command | folder_free | agent_idle
	Command    string `json:"command,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

type Automation struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Enabled    bool         `json:"enabled"`
	Prompt     string       `json:"prompt"`
	Agent      string       `json:"agent"`
	ShellID    string       `json:"shell_id"`
	Cwd        string       `json:"cwd,omitempty"`
	Command    string       `json:"command,omitempty"`
	Reuse      bool         `json:"reuse,omitempty"`
	Schedule   autoSchedule `json:"schedule"`
	Precheck   autoPrecheck `json:"precheck"`
	CatchupMin int          `json:"catchup_min,omitempty"`
	LastTick   int64        `json:"last_tick,omitempty"`
	Anchor     int64        `json:"anchor,omitempty"` // "every": de quando contar o próximo
}

type autoRun struct {
	ID      string `json:"id"`
	AutoID  string `json:"auto_id"`
	Name    string `json:"name"`
	At      int64  `json:"at"`
	Trigger string `json:"trigger"` // agenda | perdida | manual
	Result  string `json:"result"`  // ok | pulada | falhou
	Detail  string `json:"detail,omitempty"`
	Pane    int    `json:"pane,omitempty"`
}

type autoFile struct {
	Enabled    bool         `json:"enabled"`
	MaxPerHour int          `json:"max_per_hour"`
	Items      []Automation `json:"items"`
	History    []autoRun    `json:"history"`
}

func autoHasAgent(id string) bool {
	for _, a := range agentIDs {
		if a == id {
			return true
		}
	}
	return false
}

// autoAgentCommand: a linha que inicia o agente.
func autoAgentCommand(a Automation) string {
	if a.Command != "" {
		return a.Command
	}
	if a.Agent == "cursor" {
		return "cursor-agent"
	}
	return a.Agent
}

// cronExpr: o cron equivalente (só para cron, daily e weekly).
func (s autoSchedule) cronExpr() (string, error) {
	switch s.Kind {
	case "cron":
		return strings.TrimSpace(s.Cron), nil
	case "daily", "weekly":
		p := strings.SplitN(s.Time, ":", 2)
		if len(p) != 2 {
			return "", errors.New("horário no formato HH:MM")
		}
		h, e1 := strconv.Atoi(p[0])
		m, e2 := strconv.Atoi(p[1])
		if e1 != nil || e2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return "", errors.New("horário no formato HH:MM")
		}
		dow := "*"
		if s.Kind == "weekly" {
			if len(s.Days) == 0 {
				return "", errors.New("escolha ao menos um dia da semana")
			}
			var ds []string
			for _, d := range s.Days {
				if d < 0 || d > 6 {
					return "", errors.New("dia da semana inválido")
				}
				ds = append(ds, strconv.Itoa(d))
			}
			dow = strings.Join(ds, ",")
		}
		return fmt.Sprintf("%d %d * * %s", m, h, dow), nil
	}
	return "", errors.New("tipo de agenda inválido")
}

// cleanAutomation valida e normaliza uma automação (id e last_tick são do coordenador).
func cleanAutomation(a Automation) (Automation, error) {
	a.Name = strings.TrimSpace(a.Name)
	a.Cwd = strings.TrimSpace(a.Cwd)
	a.Command = strings.TrimSpace(a.Command)
	a.ShellID = strings.TrimSpace(a.ShellID)
	a.Prompt = strings.TrimSpace(strings.ReplaceAll(a.Prompt, "\r\n", "\n"))
	switch {
	case a.Name == "" || utf8.RuneCountInString(a.Name) > 60:
		return a, errors.New("nome de 1 a 60 caracteres")
	case a.Prompt == "":
		return a, errors.New("escreva o prompt")
	case utf8.RuneCountInString(a.Prompt) > autoMaxPrompt || strings.ContainsRune(a.Prompt, 0):
		return a, fmt.Errorf("prompt de até %d caracteres", autoMaxPrompt)
	case !autoHasAgent(a.Agent):
		return a, errors.New("escolha o agente")
	case !shellIDRe.MatchString(a.ShellID):
		return a, errors.New("escolha o shell")
	case len(a.Cwd) > 1024 || strings.ContainsAny(a.Cwd, "\x00\r\n"):
		return a, errors.New("pasta inválida")
	case len(a.Command) > 300 || strings.ContainsAny(a.Command, "\x00\r\n"):
		return a, errors.New("o comando do agente tem que ser uma linha só, até 300 caracteres")
	case a.CatchupMin < 0 || a.CatchupMin > autoMaxCatchupMin:
		return a, fmt.Errorf("janela de execução perdida de 0 a %d minutos", autoMaxCatchupMin)
	}
	if launcherIsWSL(a.ShellID) && a.Cwd != "" && !strings.HasPrefix(a.Cwd, "/") && !strings.HasPrefix(a.Cwd, "~") {
		return a, errors.New("no WSL a pasta é um caminho Linux (/home/..., /mnt/c/...)")
	}
	if !launcherIsWSL(a.ShellID) && a.Cwd != "" && windowsCwd(a.Cwd) == "" && !strings.HasPrefix(a.Cwd, "/") {
		return a, errors.New(`no Windows a pasta começa com a unidade (C:\...)`)
	}
	switch a.Schedule.Kind {
	case "every":
		if a.Schedule.EveryMin < 1 || a.Schedule.EveryMin > 7*24*60 {
			return a, errors.New("a cada N minutos: de 1 a 10080")
		}
	case "cron", "daily", "weekly":
		expr, err := a.Schedule.cronExpr()
		if err != nil {
			return a, err
		}
		if _, err := parseCron(expr); err != nil {
			return a, err
		}
	default:
		return a, errors.New("tipo de agenda inválido")
	}
	switch a.Precheck.Kind {
	case "", "none":
		a.Precheck = autoPrecheck{Kind: "none"}
	case "command":
		a.Precheck.Command = strings.TrimSpace(a.Precheck.Command)
		if a.Precheck.Command == "" || len(a.Precheck.Command) > 500 || strings.ContainsAny(a.Precheck.Command, "\x00\r\n") {
			return a, errors.New("precheck: um comando de uma linha, até 500 caracteres")
		}
		if a.Precheck.TimeoutSec <= 0 {
			a.Precheck.TimeoutSec = autoPrecheckTime
		}
		if a.Precheck.TimeoutSec > autoPrecheckMax {
			a.Precheck.TimeoutSec = autoPrecheckMax
		}
	case "folder_free", "agent_idle":
		a.Precheck.Command, a.Precheck.TimeoutSec = "", 0
	default:
		return a, errors.New("precheck inválido")
	}
	return a, nil
}

// --- quando disparar --------------------------------------------------------

type autoDue struct {
	Fire    bool
	Missed  bool // dispara por ser uma execução perdida dentro da janela
	Skipped bool // havia execução perdida fora da janela (só vira registro)
	Sched   time.Time
}

// evalAutoDue: decide, sem efeitos, se a automação deve disparar agora. Dispara
// no máximo uma vez: no atraso (Studio parado ou PC dormindo) vale só a
// ocorrência mais recente e só dentro de catchup_min.
func evalAutoDue(a Automation, now time.Time, loc *time.Location) autoDue {
	now = now.In(loc)
	last := time.Unix(a.LastTick, 0).In(loc)
	if a.LastTick == 0 {
		return autoDue{}
	}
	catch := time.Duration(a.CatchupMin) * time.Minute
	late := now.Sub(last) > autoGrace
	if a.Schedule.Kind == "every" {
		anchor := a.Anchor
		if anchor == 0 {
			anchor = a.LastTick
		}
		sched := time.Unix(anchor, 0).In(loc).Add(time.Duration(a.Schedule.EveryMin) * time.Minute)
		if now.Before(sched) {
			return autoDue{}
		}
		if now.Sub(sched) <= autoGrace {
			return autoDue{Fire: true, Sched: sched}
		}
		if catch > 0 && now.Sub(sched) <= catch {
			return autoDue{Fire: true, Missed: true, Sched: sched}
		}
		return autoDue{Skipped: true, Sched: sched}
	}
	expr, err := a.Schedule.cronExpr()
	if err != nil {
		return autoDue{}
	}
	c, err := parseCron(expr)
	if err != nil {
		return autoDue{}
	}
	if !late {
		if occ, ok := c.next(last); ok && !occ.After(now) {
			return autoDue{Fire: true, Sched: occ}
		}
		return autoDue{}
	}
	// atraso: a ocorrência mais recente depois da última olhada
	first, ok := c.next(last)
	if !ok || first.After(now) {
		return autoDue{}
	}
	if catch <= 0 {
		return autoDue{Skipped: true, Sched: first}
	}
	from := now.Add(-catch)
	if from.Before(last) {
		from = last
	}
	var best time.Time
	for t, ok := c.next(from.Add(-time.Minute)); ok && !t.After(now); t, ok = c.next(t) {
		if t.After(last) {
			best = t
		}
	}
	if best.IsZero() {
		return autoDue{Skipped: true, Sched: first}
	}
	return autoDue{Fire: true, Missed: true, Sched: best}
}

// autoNextRun: a próxima execução prevista (0 = nenhuma), para a tela.
func autoNextRun(a Automation, now time.Time, loc *time.Location) int64 {
	now = now.In(loc)
	if a.Schedule.Kind == "every" {
		anchor := a.Anchor
		if anchor == 0 {
			anchor = a.LastTick
		}
		if anchor == 0 {
			anchor = now.Unix()
		}
		t := time.Unix(anchor, 0).Add(time.Duration(a.Schedule.EveryMin) * time.Minute)
		if t.Before(now) {
			t = now
		}
		return t.Unix()
	}
	expr, err := a.Schedule.cronExpr()
	if err != nil {
		return 0
	}
	c, err := parseCron(expr)
	if err != nil {
		return 0
	}
	if t, ok := c.next(now); ok {
		return t.Unix()
	}
	return 0
}

// --- coordenador -------------------------------------------------------------

type autoPane struct {
	ID      int
	Cwd     string // já normalizada (autoNormCwd)
	Agent   string // agente reconhecido no terminal ("" = nenhum)
	Waiting bool   // o agente está esperando mensagem
}

type autoDeps struct {
	now  func() time.Time
	loc  *time.Location
	save func(b []byte) error
	load func() ([]byte, bool)
	// urgent: o total de processos do PC está em nível urgente
	urgent func() bool
	panes  func() []autoPane
	// launch abre o terminal e inicia o agente (a.Command); devolve o terminal
	launch func(ctx context.Context, a Automation) (int, error)
	// waitAgent espera o processo do agente aparecer no terminal
	waitAgent func(ctx context.Context, pane int, agent string) error
	// paste digita o prompt no terminal (colagem + Enter)
	paste func(pane int, text string) error
	// precheck roda o comando do usuário; devolve o código de saída
	precheck func(ctx context.Context, a Automation) (int, error)
	readOnly func() bool
	logf     func(format string, args ...any)
	newID    func() string
}

type autoCoord struct {
	mu        sync.Mutex
	d         autoDeps
	f         autoFile
	running   map[string]bool
	lastSaved time.Time
	wg        sync.WaitGroup
}

func newAutoCoord(d autoDeps) *autoCoord {
	if d.loc == nil {
		d.loc = time.Local
	}
	c := &autoCoord{d: d, running: map[string]bool{}}
	c.f = autoFile{MaxPerHour: autoDefaultPerHr}
	if b, ok := d.load(); ok {
		var f autoFile
		if json.Unmarshal(b, &f) == nil {
			c.f = f
		}
	}
	if c.f.MaxPerHour < 1 || c.f.MaxPerHour > autoMaxPerHr {
		c.f.MaxPerHour = autoDefaultPerHr
	}
	if c.f.Items == nil {
		c.f.Items = []Automation{}
	}
	if c.f.History == nil {
		c.f.History = []autoRun{}
	}
	c.lastSaved = d.now()
	return c
}

func (c *autoCoord) saveLocked() error {
	b, err := json.MarshalIndent(c.f, "", "  ")
	if err != nil {
		return err
	}
	c.lastSaved = c.d.now()
	return c.d.save(b)
}

func (c *autoCoord) logf(format string, args ...any) {
	if c.d.logf != nil {
		c.d.logf(format, args...)
	}
}

type autoView struct {
	Enabled    bool             `json:"enabled"`
	MaxPerHour int              `json:"max_per_hour"`
	Items      []Automation     `json:"items"`
	History    []autoRun        `json:"history"`
	Running    []string         `json:"running"`
	Next       map[string]int64 `json:"next"`
}

func (c *autoCoord) View() autoView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := autoView{Enabled: c.f.Enabled, MaxPerHour: c.f.MaxPerHour, Items: append([]Automation{}, c.f.Items...),
		Running: []string{}, Next: map[string]int64{}}
	for i := len(c.f.History) - 1; i >= 0 && len(v.History) < 50; i-- {
		v.History = append(v.History, c.f.History[i]) // mais recente primeiro
	}
	if v.History == nil {
		v.History = []autoRun{}
	}
	for id := range c.running {
		v.Running = append(v.Running, id)
	}
	sort.Strings(v.Running)
	now := c.d.now()
	for _, a := range c.f.Items {
		if c.f.Enabled && a.Enabled {
			if n := autoNextRun(a, now, c.d.loc); n > 0 {
				v.Next[a.ID] = n
			}
		}
	}
	return v
}

func (c *autoCoord) SetEnabled(on bool, perHour int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if perHour != 0 {
		if perHour < 1 || perHour > autoMaxPerHr {
			return fmt.Errorf("limite por hora de 1 a %d", autoMaxPerHr)
		}
		c.f.MaxPerHour = perHour
	}
	if on && !c.f.Enabled {
		// religar não dispara o que ficou para trás: recomeça a contar de agora
		now := c.d.now().Unix()
		for i := range c.f.Items {
			c.f.Items[i].LastTick, c.f.Items[i].Anchor = now, now
		}
	}
	c.f.Enabled = on
	c.logf("automações: interruptor global %v", on)
	return c.saveLocked()
}

// Save cria (id vazio) ou atualiza uma automação.
func (c *autoCoord) Save(in Automation) (Automation, error) {
	a, err := cleanAutomation(in)
	if err != nil {
		return a, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	idx := -1
	for i := range c.f.Items {
		if c.f.Items[i].ID == in.ID && in.ID != "" {
			idx = i
		}
	}
	now := c.d.now().Unix()
	if idx < 0 {
		if len(c.f.Items) >= autoMaxItems {
			return a, fmt.Errorf("no máximo %d automações", autoMaxItems)
		}
		a.ID = "a" + c.d.newID()
		a.LastTick, a.Anchor = now, now
		c.f.Items = append(c.f.Items, a)
	} else {
		old := c.f.Items[idx]
		a.ID, a.LastTick, a.Anchor = old.ID, old.LastTick, old.Anchor
		if !old.Schedule.equal(a.Schedule) {
			a.LastTick, a.Anchor = now, now // agenda nova: conta de agora
		}
		if !old.Enabled && a.Enabled {
			a.LastTick, a.Anchor = now, now
		}
		c.f.Items[idx] = a
	}
	c.logf("automações: salva %s (%s)", a.ID, a.Name)
	return a, c.saveLocked()
}

func (s autoSchedule) equal(o autoSchedule) bool {
	return s.Kind == o.Kind && s.Cron == o.Cron && s.EveryMin == o.EveryMin && s.Time == o.Time && sameInts(s.Days, o.Days)
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (c *autoCoord) Delete(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.f.Items {
		if c.f.Items[i].ID == id {
			c.f.Items = append(c.f.Items[:i], c.f.Items[i+1:]...)
			c.logf("automações: apagada %s", id)
			return c.saveLocked()
		}
	}
	return errors.New("essa automação não existe mais")
}

func (c *autoCoord) Toggle(id string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.f.Items {
		if c.f.Items[i].ID == id {
			if on && !c.f.Items[i].Enabled {
				now := c.d.now().Unix()
				c.f.Items[i].LastTick, c.f.Items[i].Anchor = now, now
			}
			c.f.Items[i].Enabled = on
			return c.saveLocked()
		}
	}
	return errors.New("essa automação não existe mais")
}

func (c *autoCoord) ClearHistory() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.f.History = []autoRun{}
	return c.saveLocked()
}

func (c *autoCoord) find(id string) (Automation, bool) {
	for _, a := range c.f.Items {
		if a.ID == id {
			return a, true
		}
	}
	return Automation{}, false
}

// Tick: um passo do agendador. Cada disparo roda em sua própria goroutine.
func (c *autoCoord) Tick(ctx context.Context) {
	c.mu.Lock()
	if !c.f.Enabled {
		c.mu.Unlock()
		return
	}
	now := c.d.now()
	type job struct {
		id      string
		trigger string
	}
	var jobs []job
	dirty := false
	for i := range c.f.Items {
		a := &c.f.Items[i]
		if !a.Enabled {
			continue
		}
		due := evalAutoDue(*a, now, c.d.loc)
		a.LastTick = now.Unix()
		switch {
		case due.Fire:
			a.Anchor = now.Unix()
			dirty = true
			t := "agenda"
			if due.Missed {
				t = "perdida"
			}
			jobs = append(jobs, job{a.ID, t})
		case due.Skipped:
			a.Anchor = now.Unix()
			dirty = true
			c.addRunLocked(autoRun{AutoID: a.ID, Name: a.Name, Trigger: "perdida", Result: "pulada",
				Detail: "execução perdida (Studio fechado ou PC dormindo) fora da janela"})
		}
	}
	if dirty || now.Sub(c.lastSaved) >= autoSaveEvery {
		_ = c.saveLocked()
	}
	c.mu.Unlock()
	for _, j := range jobs {
		j := j
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.Run(ctx, j.id, j.trigger)
		}()
	}
}

func (c *autoCoord) addRunLocked(r autoRun) autoRun {
	r.ID = c.d.newID()
	r.At = c.d.now().Unix()
	c.f.History = append(c.f.History, r)
	if len(c.f.History) > autoMaxHistory {
		c.f.History = append([]autoRun(nil), c.f.History[len(c.f.History)-autoMaxHistory:]...)
	}
	c.logf("automações: %s (%s) %s %s: %s", r.AutoID, r.Name, r.Trigger, r.Result, r.Detail)
	return r
}

func (c *autoCoord) finish(a Automation, trigger, result, detail string, pane int) autoRun {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.running, a.ID)
	r := c.addRunLocked(autoRun{AutoID: a.ID, Name: a.Name, Trigger: trigger, Result: result, Detail: detail, Pane: pane})
	_ = c.saveLocked()
	return r
}

// startedLastHour: execuções que realmente começaram na última hora.
func (c *autoCoord) startedLastHourLocked() int {
	cut := c.d.now().Add(-time.Hour).Unix()
	n := 0
	for _, r := range c.f.History {
		if r.At >= cut && (r.Result == "ok" || r.Result == "falhou") {
			n++
		}
	}
	return n
}

// Run executa uma automação agora (agenda, perdida ou manual) e registra o resultado.
func (c *autoCoord) Run(ctx context.Context, id, trigger string) autoRun {
	c.mu.Lock()
	a, ok := c.find(id)
	if !ok {
		c.mu.Unlock()
		return autoRun{Result: "falhou", Detail: "automação não existe mais"}
	}
	skip := func(why string) autoRun {
		r := c.addRunLocked(autoRun{AutoID: a.ID, Name: a.Name, Trigger: trigger, Result: "pulada", Detail: why})
		_ = c.saveLocked()
		c.mu.Unlock()
		return r
	}
	switch {
	case !c.f.Enabled:
		return skip("o interruptor global de automações está desligado")
	case c.d.readOnly != nil && c.d.readOnly():
		return skip("modo somente leitura")
	case c.running[a.ID]:
		return skip("já está em execução")
	case c.d.urgent != nil && c.d.urgent():
		return skip("processos do PC em nível urgente")
	case c.startedLastHourLocked() >= c.f.MaxPerHour:
		return skip(fmt.Sprintf("limite de %d execuções por hora", c.f.MaxPerHour))
	}
	c.running[a.ID] = true
	c.mu.Unlock()

	// precheck
	panes := c.d.panes()
	switch a.Precheck.Kind {
	case "command":
		cctx, cancel := context.WithTimeout(ctx, time.Duration(a.Precheck.TimeoutSec)*time.Second)
		code, err := c.d.precheck(cctx, a)
		cancel()
		if err != nil {
			return c.skipRunning(a, trigger, "precheck não pôde rodar: "+shortErr(err))
		}
		if code != 0 {
			return c.skipRunning(a, trigger, fmt.Sprintf("precheck saiu com código %d", code))
		}
	case "folder_free":
		for _, p := range panes {
			if autoSameCwd(p.Cwd, a.Cwd) {
				return c.skipRunning(a, trigger, fmt.Sprintf("a pasta está em uso pelo terminal #%d", p.ID))
			}
		}
	case "agent_idle":
		for _, p := range panes {
			if p.Agent == a.Agent && autoSameCwd(p.Cwd, a.Cwd) && !p.Waiting {
				return c.skipRunning(a, trigger, fmt.Sprintf("o agente do terminal #%d está ocupado", p.ID))
			}
		}
	}

	pane := -1
	if a.Reuse {
		for _, p := range panes {
			if p.Agent == a.Agent && p.Waiting && autoSameCwd(p.Cwd, a.Cwd) {
				pane = p.ID
				break
			}
		}
	}
	if pane < 0 {
		p, err := c.d.launch(ctx, a)
		if err != nil {
			return c.finish(a, trigger, "falhou", "não abriu o terminal: "+shortErr(err), 0)
		}
		pane = p
		if err := c.d.waitAgent(ctx, pane, a.Agent); err != nil {
			// o prompt NÃO é digitado: sem o agente no terminal ele cairia num shell
			return c.finish(a, trigger, "falhou", "o agente não iniciou: "+shortErr(err), pane)
		}
	}
	if err := c.d.paste(pane, a.Prompt); err != nil {
		return c.finish(a, trigger, "falhou", "não enviou o prompt: "+shortErr(err), pane)
	}
	return c.finish(a, trigger, "ok", fmt.Sprintf("prompt enviado ao terminal #%d", pane), pane)
}

func (c *autoCoord) skipRunning(a Automation, trigger, why string) autoRun {
	return c.finish(a, trigger, "pulada", why, 0)
}

// Wait espera as execuções em andamento (testes).
func (c *autoCoord) Wait() { c.wg.Wait() }

func shortErr(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// autoNormCwd: caminho comparável (barras iguais, minúsculas, sem barra final).
func autoNormCwd(p string) string {
	p = strings.ReplaceAll(cwdPath(p), `\`, "/")
	p = strings.TrimRight(p, "/")
	return strings.ToLower(p)
}

func autoSameCwd(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return autoNormCwd(a) == autoNormCwd(b)
}

// autoExitCode: código de saída de um comando (erro de execução vira erro).
func autoExitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return -1, err
}
