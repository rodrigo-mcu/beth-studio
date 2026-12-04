package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

var saoPaulo = time.FixedZone("BRT", -3*3600)

func tm(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, saoPaulo)
}

func TestCronParse(t *testing.T) {
	for _, bad := range []string{"", "* * * *", "61 * * * *", "* 24 * * *", "*/0 * * * *", "a * * * *", "5-2 * * * *", "* * 0 * *", "* * * 13 *", "1,,2 * * * *", "30 6 * jan *"} {
		if _, err := parseCron(bad); err == nil {
			t.Errorf("%q devia ser inválido", bad)
		}
	}
	for _, ok := range []string{"* * * * *", "*/15 9-17 * * 1-5", "0 8 1,15 * *", "0 0 * * 7"} {
		if _, err := parseCron(ok); err != nil {
			t.Errorf("%q devia ser válido: %v", ok, err)
		}
	}
}

func TestCronNext(t *testing.T) {
	cases := []struct {
		expr  string
		after time.Time
		want  time.Time
	}{
		{"*/15 * * * *", tm(2026, 12, 4, 10, 7), tm(2026, 12, 4, 10, 15)},
		{"*/15 * * * *", tm(2026, 12, 4, 10, 15), tm(2026, 12, 4, 10, 30)}, // estritamente depois
		{"0 9 * * *", tm(2026, 12, 4, 9, 0), tm(2026, 12, 5, 9, 0)},
		{"30 8 * * 1", tm(2026, 12, 4, 12, 0), tm(2026, 12, 7, 8, 30)},  // sexta -> segunda
		{"0 0 1 * *", tm(2026, 12, 4, 12, 0), tm(2027, 1, 1, 0, 0)},     // vira o ano
		{"0 12 29 2 *", tm(2026, 12, 4, 12, 0), tm(2028, 2, 29, 12, 0)}, // ano bissexto
		{"0 7 * * 0", tm(2026, 12, 4, 0, 0), tm(2026, 12, 6, 7, 0)},     // domingo
		{"0 7 * * 7", tm(2026, 12, 4, 0, 0), tm(2026, 12, 6, 7, 0)},     // 7 também é domingo
		{"0 8 15 * 1", tm(2026, 12, 4, 0, 0), tm(2026, 12, 7, 8, 0)},    // dia do mês OU dia da semana
		{"5-10/2 3 * * *", tm(2026, 12, 4, 3, 5), tm(2026, 12, 4, 3, 7)},
	}
	for _, c := range cases {
		spec, err := parseCron(c.expr)
		if err != nil {
			t.Fatal(c.expr, err)
		}
		got, ok := spec.next(c.after)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s depois de %v: %v, esperava %v", c.expr, c.after, got, c.want)
		}
	}
}

func TestCronNextTimezone(t *testing.T) {
	spec, _ := parseCron("0 9 * * *")
	utc := time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC) // 08:00 em São Paulo
	got, _ := spec.next(utc.In(saoPaulo))
	if want := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("9h de São Paulo = 12h UTC, veio %v", got.UTC())
	}
	tokyo := time.FixedZone("JST", 9*3600)
	got2, _ := spec.next(utc.In(tokyo)) // 20:00 em Tóquio -> 9h do dia seguinte
	if want := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC); !got2.Equal(want) {
		t.Errorf("9h de Tóquio = 00h UTC do dia seguinte, veio %v", got2.UTC())
	}
}

func TestScheduleCronExpr(t *testing.T) {
	e, err := autoSchedule{Kind: "weekly", Time: "08:05", Days: []int{1, 3}}.cronExpr()
	if err != nil || e != "5 8 * * 1,3" {
		t.Fatalf("weekly: %q %v", e, err)
	}
	e, _ = autoSchedule{Kind: "daily", Time: "23:59"}.cronExpr()
	if e != "59 23 * * *" {
		t.Fatal(e)
	}
	for _, bad := range []autoSchedule{{Kind: "daily", Time: "24:00"}, {Kind: "daily", Time: "8"}, {Kind: "weekly", Time: "08:00"}, {Kind: "weekly", Time: "08:00", Days: []int{7}}, {Kind: "x"}} {
		if _, err := bad.cronExpr(); err == nil {
			t.Errorf("%+v devia falhar", bad)
		}
	}
}

func autoOK() Automation {
	return Automation{Name: "Revisar PRs", Prompt: "revise os PRs abertos", Agent: "claude", ShellID: "pwsh", Cwd: `C:\repo\x`,
		Schedule: autoSchedule{Kind: "every", EveryMin: 30}, Precheck: autoPrecheck{Kind: "none"}}
}

func TestCleanAutomation(t *testing.T) {
	if _, err := cleanAutomation(autoOK()); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(*Automation){
		"sem nome":       func(a *Automation) { a.Name = " " },
		"sem prompt":     func(a *Automation) { a.Prompt = "" },
		"prompt grande":  func(a *Automation) { a.Prompt = strings.Repeat("a", autoMaxPrompt+1) },
		"agente":         func(a *Automation) { a.Agent = "bash" },
		"shell":          func(a *Automation) { a.ShellID = "x y" },
		"cwd win":        func(a *Automation) { a.Cwd = "relativa" },
		"cwd wsl":        func(a *Automation) { a.ShellID = "wsl.debian"; a.Cwd = `C:\x` },
		"comando":        func(a *Automation) { a.Command = "claude\nrm -rf /" },
		"every 0":        func(a *Automation) { a.Schedule.EveryMin = 0 },
		"cron":           func(a *Automation) { a.Schedule = autoSchedule{Kind: "cron", Cron: "1 2 3"} },
		"catchup":        func(a *Automation) { a.CatchupMin = 99999 },
		"precheck vazio": func(a *Automation) { a.Precheck = autoPrecheck{Kind: "command"} },
		"precheck tipo":  func(a *Automation) { a.Precheck = autoPrecheck{Kind: "x"} },
	}
	for name, f := range bad {
		a := autoOK()
		f(&a)
		if _, err := cleanAutomation(a); err == nil {
			t.Errorf("%s: devia ser recusado", name)
		}
	}
	a := autoOK()
	a.Precheck = autoPrecheck{Kind: "command", Command: "git diff --quiet", TimeoutSec: 9999}
	got, err := cleanAutomation(a)
	if err != nil || got.Precheck.TimeoutSec != autoPrecheckMax {
		t.Errorf("prazo do precheck deve ser limitado: %+v %v", got.Precheck, err)
	}
}

func TestEvalDueEveryAndMissed(t *testing.T) {
	a := autoOK()
	now := tm(2026, 12, 4, 10, 0)
	a.LastTick = now.Add(-10 * time.Second).Unix()
	a.Anchor = now.Add(-30 * time.Minute).Unix() // venceu agora
	if d := evalAutoDue(a, now, saoPaulo); !d.Fire || d.Missed {
		t.Fatalf("devia disparar normal: %+v", d)
	}
	a.Anchor = now.Add(-29 * time.Minute).Unix()
	if d := evalAutoDue(a, now, saoPaulo); d.Fire || d.Skipped {
		t.Fatalf("ainda não venceu: %+v", d)
	}
	// Studio fechado por 5 h: perdida, sem janela => só registro, sem disparo
	a.Anchor = now.Add(-5 * time.Hour).Unix()
	a.LastTick = a.Anchor
	if d := evalAutoDue(a, now, saoPaulo); d.Fire || !d.Skipped {
		t.Fatalf("perdida sem janela não dispara: %+v", d)
	}
	a.CatchupMin = 360
	if d := evalAutoDue(a, now, saoPaulo); !d.Fire || !d.Missed {
		t.Fatalf("perdida na janela dispara uma vez: %+v", d)
	}
	a.CatchupMin = 60
	if d := evalAutoDue(a, now, saoPaulo); d.Fire || !d.Skipped {
		t.Fatalf("atraso maior que a janela: %+v", d)
	}
}

func TestEvalDueCronMissed(t *testing.T) {
	a := autoOK()
	a.Schedule = autoSchedule{Kind: "daily", Time: "09:00"}
	a.LastTick = tm(2026, 12, 4, 8, 59).Unix() + 40
	now := tm(2026, 12, 4, 9, 0).Add(20 * time.Second)
	d := evalAutoDue(a, now, saoPaulo)
	if !d.Fire || d.Missed || !d.Sched.Equal(tm(2026, 12, 4, 9, 0)) {
		t.Fatalf("normal: %+v", d)
	}
	// Studio fechado 3 dias: três 9h perdidas, uma só execução e a mais recente
	a.LastTick = tm(2026, 12, 1, 12, 0).Unix()
	a.CatchupMin = 1440
	now = tm(2026, 12, 4, 10, 0)
	d = evalAutoDue(a, now, saoPaulo)
	if !d.Fire || !d.Missed || !d.Sched.Equal(tm(2026, 12, 4, 9, 0)) {
		t.Fatalf("catchup deve pegar só a mais recente: %+v", d)
	}
	a.CatchupMin = 30 // 9h está a 60 min
	if d = evalAutoDue(a, now, saoPaulo); d.Fire || !d.Skipped {
		t.Fatalf("fora da janela: %+v", d)
	}
	a.CatchupMin = 0
	if d = evalAutoDue(a, now, saoPaulo); d.Fire || !d.Skipped {
		t.Fatalf("sem janela: %+v", d)
	}
	a.LastTick = tm(2026, 12, 4, 9, 30).Unix()
	if d = evalAutoDue(a, tm(2026, 12, 4, 15, 0), saoPaulo); d.Fire || d.Skipped {
		t.Fatalf("nada perdido: %+v", d)
	}
}

// --- coordenador -------------------------------------------------------------

type autoRig struct {
	mu      sync.Mutex
	now     time.Time
	saved   []byte
	panes   []autoPane
	urgent  bool
	preCode int
	preErr  error
	launchN int
	pasted  []string
	waitErr error
	launchE error
	pasteE  error
	seq     int
	c       *autoCoord
	logs    []string
}

func newRig(t *testing.T) *autoRig {
	r := &autoRig{now: tm(2026, 12, 4, 10, 0)}
	r.c = newAutoCoord(autoDeps{
		now:    func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		loc:    saoPaulo,
		save:   func(b []byte) error { r.mu.Lock(); r.saved = append([]byte(nil), b...); r.mu.Unlock(); return nil },
		load:   func() ([]byte, bool) { return r.saved, r.saved != nil },
		urgent: func() bool { return r.urgent },
		panes:  func() []autoPane { return r.panes },
		launch: func(ctx context.Context, a Automation) (int, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.launchN++
			return 40 + r.launchN, r.launchE
		},
		waitAgent: func(ctx context.Context, pane int, agent string) error { return r.waitErr },
		paste: func(pane int, text string) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.pasted = append(r.pasted, fmt.Sprintf("%d:%s", pane, text))
			return r.pasteE
		},
		precheck: func(ctx context.Context, a Automation) (int, error) { return r.preCode, r.preErr },
		logf: func(f string, args ...any) {
			r.mu.Lock()
			r.logs = append(r.logs, fmt.Sprintf(f, args...))
			r.mu.Unlock()
		},
		newID: func() string { r.mu.Lock(); defer r.mu.Unlock(); r.seq++; return fmt.Sprintf("%04d", r.seq) },
	})
	return r
}

func (r *autoRig) add(t *testing.T, mut func(*Automation)) Automation {
	a := autoOK()
	a.Enabled = true
	if mut != nil {
		mut(&a)
	}
	got, err := r.c.Save(a)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (r *autoRig) advance(d time.Duration) { r.mu.Lock(); r.now = r.now.Add(d); r.mu.Unlock() }

func (r *autoRig) lastRun() autoRun {
	h := r.c.View().History
	if len(h) == 0 {
		return autoRun{}
	}
	return h[0]
}

func TestAutoOffByDefault(t *testing.T) {
	r := newRig(t)
	if r.c.View().Enabled {
		t.Fatal("o interruptor global começa desligado")
	}
	a := r.add(t, nil)
	r.advance(time.Hour)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 0 || len(r.c.View().History) != 0 {
		t.Fatal("com o interruptor desligado nada roda")
	}
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "interruptor") {
		t.Fatalf("manual também respeita o interruptor: %+v", got)
	}
}

func TestAutoFiresOnceAndPastes(t *testing.T) {
	r := newRig(t)
	a := r.add(t, nil)
	_ = r.c.SetEnabled(true, 0)
	r.advance(20 * time.Second)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 0 {
		t.Fatal("ainda não venceu")
	}
	r.advance(30 * time.Minute)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 1 || len(r.pasted) != 1 || r.pasted[0] != "41:revise os PRs abertos" {
		t.Fatalf("launch=%d pasted=%v", r.launchN, r.pasted)
	}
	if got := r.lastRun(); got.Result != "ok" || got.Trigger != "agenda" || got.AutoID != a.ID {
		t.Fatalf("%+v", got)
	}
	r.advance(10 * time.Second)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 1 {
		t.Fatal("não pode repetir")
	}
	for _, l := range r.logs {
		if strings.Contains(l, "revise os PRs") {
			t.Fatalf("prompt no log: %s", l)
		}
	}
}

func TestAutoRestartDoesNotBurst(t *testing.T) {
	r := newRig(t)
	r.add(t, func(a *Automation) { a.Schedule = autoSchedule{Kind: "every", EveryMin: 1}; a.CatchupMin = 600 })
	_ = r.c.SetEnabled(true, 0)
	// Studio fechado por 8 h; o novo Studio carrega o arquivo
	r.advance(8 * time.Hour)
	r.c = newAutoCoord(r.c.d)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 1 || r.lastRun().Trigger != "perdida" {
		t.Fatalf("no máximo uma execução perdida: launch=%d %+v", r.launchN, r.lastRun())
	}
}

func TestAutoLock(t *testing.T) {
	r := newRig(t)
	a := r.add(t, nil)
	_ = r.c.SetEnabled(true, 0)
	block := make(chan struct{})
	r.c.d.waitAgent = func(ctx context.Context, pane int, agent string) error { <-block; return nil }
	done := make(chan autoRun)
	go func() { done <- r.c.Run(context.Background(), a.ID, "manual") }()
	for i := 0; i < 400; i++ {
		if len(r.c.View().Running) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	got := r.c.Run(context.Background(), a.ID, "agenda")
	if got.Result != "pulada" || !strings.Contains(got.Detail, "em execução") {
		t.Fatalf("segunda execução simultânea deve ser pulada: %+v", got)
	}
	close(block)
	if first := <-done; first.Result != "ok" {
		t.Fatalf("%+v", first)
	}
	if len(r.c.View().Running) != 0 {
		t.Fatal("a trava deve soltar")
	}
}

func TestAutoHourlyLimit(t *testing.T) {
	r := newRig(t)
	a := r.add(t, nil)
	_ = r.c.SetEnabled(true, 3)
	for i := 0; i < 3; i++ {
		if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "ok" {
			t.Fatalf("%d: %+v", i, got)
		}
	}
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "por hora") {
		t.Fatalf("limite: %+v", got)
	}
	r.advance(61 * time.Minute)
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "ok" {
		t.Fatalf("depois de uma hora volta: %+v", got)
	}
	if r.c.SetEnabled(true, 0) != nil || r.c.SetEnabled(true, 999) == nil {
		t.Fatal("limite por hora validado")
	}
}

func TestAutoPrecheck(t *testing.T) {
	r := newRig(t)
	a := r.add(t, func(a *Automation) { a.Precheck = autoPrecheck{Kind: "command", Command: "git diff --quiet"} })
	_ = r.c.SetEnabled(true, 0)
	r.preCode = 1
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "código 1") || r.launchN != 0 {
		t.Fatalf("%+v", got)
	}
	r.preErr = errors.New("não achei o cmd")
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "pulada" || r.launchN != 0 {
		t.Fatalf("%+v", got)
	}
	r.preErr, r.preCode = nil, 0
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "ok" {
		t.Fatalf("%+v", got)
	}
	r.c.mu.Lock()
	n := r.c.startedLastHourLocked()
	r.c.mu.Unlock()
	if n != 1 {
		t.Fatalf("só a que rodou conta no limite por hora: %d", n)
	}
}

func TestAutoPrecheckFolderAndIdle(t *testing.T) {
	r := newRig(t)
	free := r.add(t, func(a *Automation) { a.Precheck = autoPrecheck{Kind: "folder_free"} })
	idle := r.add(t, func(a *Automation) { a.Name = "b"; a.Precheck = autoPrecheck{Kind: "agent_idle"} })
	_ = r.c.SetEnabled(true, 20)
	r.panes = []autoPane{{ID: 3, Cwd: autoNormCwd(`C:\repo\x\`), Agent: "claude", Waiting: false}}
	if got := r.c.Run(context.Background(), free.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "em uso") {
		t.Fatalf("folder_free: %+v", got)
	}
	if got := r.c.Run(context.Background(), idle.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "ocupado") {
		t.Fatalf("agent_idle ocupado: %+v", got)
	}
	r.panes[0].Waiting = true
	if got := r.c.Run(context.Background(), idle.ID, "manual"); got.Result != "ok" {
		t.Fatalf("agent_idle ocioso: %+v", got)
	}
	r.panes = []autoPane{{ID: 4, Cwd: "/outra", Agent: "claude"}}
	if got := r.c.Run(context.Background(), free.ID, "manual"); got.Result != "ok" {
		t.Fatalf("pasta livre: %+v", got)
	}
}

func TestAutoReuseAndAgentGuard(t *testing.T) {
	r := newRig(t)
	a := r.add(t, func(a *Automation) { a.Reuse = true })
	_ = r.c.SetEnabled(true, 20)
	r.panes = []autoPane{{ID: 7, Cwd: autoNormCwd(`c:\REPO\x`), Agent: "claude", Waiting: true}}
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "ok" || got.Pane != 7 || r.launchN != 0 {
		t.Fatalf("reaproveita o terminal parado: %+v launches=%d", got, r.launchN)
	}
	r.panes[0].Waiting = false // ocupado: abre um novo
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Pane != 41 || r.launchN != 1 {
		t.Fatalf("%+v", got)
	}
	// o agente não sobe: o prompt NÃO pode ser digitado
	r.waitErr = errors.New("não apareceu claude")
	n := len(r.pasted)
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "falhou" || len(r.pasted) != n {
		t.Fatalf("sem agente nada é digitado: %+v", got)
	}
	r.waitErr, r.launchE = nil, errors.New("host fora")
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "falhou" || !strings.Contains(got.Detail, "host fora") {
		t.Fatalf("%+v", got)
	}
	r.launchE, r.pasteE = nil, errors.New("ponte caiu")
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "falhou" {
		t.Fatalf("%+v", got)
	}
}

func TestAutoUrgentProcessesBlock(t *testing.T) {
	r := newRig(t)
	a := r.add(t, nil)
	_ = r.c.SetEnabled(true, 0)
	r.urgent = true
	if got := r.c.Run(context.Background(), a.ID, "manual"); got.Result != "pulada" || !strings.Contains(got.Detail, "urgente") || r.launchN != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestProcCountWatchUrgent(t *testing.T) {
	w := &procCountWatch{}
	now := time.Now()
	if w.Urgent(now) {
		t.Fatal("começa sem urgência")
	}
	var win []apNode
	for i := 0; i < procsUrgent; i++ {
		win = append(win, apNode{PID: i + 1, Name: "x"})
	}
	w.check(win, now, nil, func(apNode) (int, bool) { return 0, false })
	if !w.Urgent(now.Add(time.Minute)) || w.Urgent(now.Add(4*time.Minute)) {
		t.Fatal("urgente por 3 minutos depois da leitura")
	}
}

func TestAutoPersistenceAndHistoryCap(t *testing.T) {
	r := newRig(t)
	a := r.add(t, nil)
	_ = r.c.SetEnabled(true, 60)
	r.c.mu.Lock()
	for i := 0; i < autoMaxHistory+30; i++ {
		r.c.addRunLocked(autoRun{AutoID: a.ID, Name: a.Name, Result: "pulada", Detail: "x"})
	}
	_ = r.c.saveLocked()
	r.c.mu.Unlock()
	c2 := newAutoCoord(r.c.d)
	v := c2.View()
	if !v.Enabled || len(v.Items) != 1 || v.MaxPerHour != 60 {
		t.Fatalf("%+v", v)
	}
	if len(c2.f.History) != autoMaxHistory {
		t.Fatalf("histórico limitado: %d", len(c2.f.History))
	}
	if err := c2.Delete(a.ID); err != nil || c2.Delete(a.ID) == nil {
		t.Fatal("apagar")
	}
}

func TestAutoReenableDoesNotCatchUp(t *testing.T) {
	r := newRig(t)
	r.add(t, func(a *Automation) { a.CatchupMin = 1440 })
	_ = r.c.SetEnabled(true, 0)
	_ = r.c.SetEnabled(false, 0)
	r.advance(10 * time.Hour)
	_ = r.c.SetEnabled(true, 0)
	r.advance(20 * time.Second)
	r.c.Tick(context.Background())
	r.c.Wait()
	if r.launchN != 0 {
		t.Fatal("religar o interruptor recomeça a contar de agora")
	}
}

func TestServeAutomationsAPI(t *testing.T) {
	r := newRig(t)
	s := &server{hub: &hub{autos: r.c}}
	call := func(method, path, body, remote string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		s.serveAutomations(w, req, remote)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := call("GET", "/api/automations", "", "chave"); code != http.StatusForbidden {
		t.Fatalf("o Studio remoto não mexe nas automações: %d", code)
	}
	code, v := call("GET", "/api/automations", "", "")
	if code != 200 || v["enabled"] != false {
		t.Fatalf("começa desligado: %d %v", code, v)
	}
	if code, _ := call("GET", "/api/automations/save", "", ""); code != http.StatusMethodNotAllowed {
		t.Fatalf("salvar só por POST: %d", code)
	}
	item := `{"item":{"name":"x","prompt":"oi","agent":"claude","shell_id":"pwsh","schedule":{"kind":"daily","time":"09:00"}}}`
	if code, _ := call("POST", "/api/automations/save", item, ""); code != 200 {
		t.Fatalf("salvar: %d", code)
	}
	if code, out := call("POST", "/api/automations/save", `{"item":{"name":""}}`, ""); code != http.StatusConflict || out["error"] == nil {
		t.Fatalf("inválida: %d %v", code, out)
	}
	if code, out := call("POST", "/api/automations/enabled", `{"enabled":true,"max_per_hour":4}`, ""); code != 200 || out["enabled"] != true || out["max_per_hour"] != float64(4) {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := call("POST", "/api/automations/nada", `{}`, ""); code != http.StatusNotFound {
		t.Fatalf("rota desconhecida: %d", code)
	}
}
