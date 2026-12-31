package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func panelGet(srv *server, what, cookie string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, phoneReq(http.MethodGet, phonePanelRoute+what, cookie))
	return rec
}

func panelReset(t *testing.T) {
	t.Helper()
	clear := func() {
		for i := 0; ; i++ { // a leitura em segundo plano não pode passar para outro teste
			panelRead.Lock()
			run := panelRead.running
			panelRead.Unlock()
			if !run || i > 1000 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		aaState.mu.Lock()
		aaState.resp, aaState.at = aaResp{}, time.Time{}
		aaState.mu.Unlock()
		panelRead.Lock()
		panelRead.resp, panelRead.last, panelRead.lastBal = aaResp{}, time.Time{}, time.Time{}
		panelRead.Unlock()
		cstBalances.Lock()
		cstBalances.m = map[string]cstBalance{}
		cstBalances.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func TestPhonePanelNeedsSessionAndOnlyReads(t *testing.T) {
	tok := withPhoneSession(t)
	panelReset(t)
	old := panelRefresh
	panelRefresh = func(time.Time, bool, bool) {}
	t.Cleanup(func() { panelRefresh = old })
	srv := &server{hub: newHub(false)}
	for _, p := range []string{"agentes", "grupos", "contas", "pc"} {
		for _, bad := range []string{"", "sessao-inventada"} {
			if rec := panelGet(srv, p, bad); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "{") {
				t.Errorf("%s com a sessão %q: %d %s", p, bad, rec.Code, rec.Body)
			}
		}
		rec := httptest.NewRecorder()
		srv.servePhonePublic(rec, phoneReq(http.MethodPost, phonePanelRoute+p, tok))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: %d", p, rec.Code)
		}
	}
	for _, p := range []string{"", "outra", "contas/chave"} {
		if rec := panelGet(srv, p, tok); rec.Code != http.StatusNotFound {
			t.Errorf("%q: %d", p, rec.Code)
		}
	}
	// sem o cadastro de grupos (Studio em outro modo): o motivo, não uma lista vazia
	if rec := panelGet(srv, "grupos", tok); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "grupos de agentes") {
		t.Errorf("grupos: %d %s", rec.Code, rec.Body)
	}
}

func TestPhonePanelAccounts(t *testing.T) {
	tok := withPhoneSession(t)
	cstLab(t)
	vault := caTestSetup(t)
	aaReset()
	panelReset(t)
	home := t.TempDir()
	t.Setenv("BETHSTUDIO_AI_ACCOUNTS_HOME", home)
	now := time.Now()
	aaWrite(t, filepath.Join(home, ".claude.json"), aaClaudeJSON("u1", "pessoa@exemplo.com", "Max 20x"))
	aaWrite(t, filepath.Join(home, ".claude", ".credentials.json"), aaCreds(now.Add(time.Hour)))
	aaWrite(t, filepath.Join(home, ".grok", "auth.json"), `{"https://auth.x.ai::id":{"key":"segredo-grok","email":"grok@exemplo.com"}}`)
	// uma conta guardada no Studio, que só o Claude sabe ler: o celular não o abre
	vault.m["0123456789abcdef"] = caFakeToken
	cstMust(t, caSave([]caMeta{{ID: "0123456789abcdef", Nick: "reserva", AddedAt: 1}}))
	oldProbe := caRunProbe
	caRunProbe = func(context.Context, string, string) ([]byte, error) { t.Error("abriu o Claude"); return nil, nil }

	var usage, balance int32
	oldFetch, oldURLs := aaFetch, cstBalanceURLs
	aaFetch = func(context.Context, string) (int, []byte, time.Duration, error) {
		atomic.AddInt32(&usage, 1)
		return 200, []byte(`{"five_hour":{"utilization":42,"resets_at":"2099-12-15T20:00:00Z"},"seven_day":{"utilization":91,"resets_at":"2099-12-17T08:00:00Z"}}`), 0, nil
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&balance, 1)
		_, _ = io.WriteString(w, `{"balance_usd":12.5}`)
	}))
	cstBalanceURLs = func(p cstProvider) []string {
		if p.Name == "Com saldo" {
			return []string{up.URL}
		}
		return nil
	}
	t.Cleanup(func() { panelReset(t); up.Close(); aaFetch, cstBalanceURLs, caRunProbe = oldFetch, oldURLs, oldProbe })
	for _, n := range []string{"Com saldo", "Sem saldo"} {
		_, err := cstSave(cstProvider{Name: n, BaseURL: "https://api.exemplo.com/" + strings.ReplaceAll(n, " ", ""), cstModels: cstModels{Main: "m-1"}}, cstFakeA)
		cstMust(t, err)
	}

	srv := &server{hub: newHub(false)}
	get := func() (v panelAccountsView) {
		t.Helper()
		rec := panelGet(srv, "contas", tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		for _, secret := range []string{"tok-falso", "r-falso", "segredo-grok", cstFakeA, caFakeToken, "0123456789abcdef", "api.exemplo.com", filepath.Base(home)} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("a resposta leva %q: %s", secret, rec.Body)
			}
		}
		cstMust(t, json.Unmarshal(rec.Body.Bytes(), &v))
		return v
	}
	// a primeira não espera a rede: diz que está lendo
	v := get()
	if !v.Reading || len(v.Accounts) != 0 || len(v.Balances) != 2 || v.Balances[0].Text != "" || v.Balances[0].Note == "" {
		t.Fatalf("%+v", v)
	}
	for i := 0; v.Reading && i < 400; i++ {
		time.Sleep(10 * time.Millisecond)
		v = get()
	}
	by := map[string]panelAccount{}
	for _, a := range v.Accounts {
		by[a.Label] = a
	}
	c := by["pessoa@exemplo.com"]
	if len(v.Accounts) != 3 || c.Plan != "Max 20x" || len(c.Windows) != 2 || c.Windows[0].UsedPct != 42 || c.Windows[0].ResetsAt == 0 || c.At == 0 || !c.Active || c.Error != "" {
		t.Fatalf("%+v", v.Accounts)
	}
	if g := by["grok@exemplo.com"]; g.Windows != nil || g.Error == "" {
		t.Fatalf("sem cota tem de vir o motivo: %+v", g)
	}
	if r := by["reserva"]; r.Windows != nil || !strings.Contains(r.Error, "ainda sem leitura") {
		t.Fatalf("%+v", r)
	}
	if b := v.Balances[0]; !strings.HasPrefix(b.Text, "saldo ") || !strings.Contains(b.Text, "12") || b.At == 0 {
		t.Fatalf("%+v", b)
	}
	if b := v.Balances[1]; b.Text != "" || b.Note != "o provedor não publica o saldo" {
		t.Fatalf("sem saldo não é zero: %+v", b)
	}
	// abrir de novo não consulta ninguém
	for i := 0; i < 5; i++ {
		if get().Reading {
			t.Fatal("leu de novo")
		}
	}
	if u, b := atomic.LoadInt32(&usage), atomic.LoadInt32(&balance); u != 1 || b != 1 {
		t.Fatalf("consultas: contas %d, saldos %d", u, b)
	}
}

// A leitura que o PC acabou de fazer serve; o celular não pede outra.
func TestPhonePanelUsesTheStudiosReading(t *testing.T) {
	cstLab(t)
	panelReset(t)
	old := panelRefresh
	var asked int32
	panelRefresh = func(time.Time, bool, bool) { atomic.AddInt32(&asked, 1) }
	t.Cleanup(func() { panelRefresh = old })
	now := time.Now()
	set := func(at time.Time, a ...aaAccount) {
		aaState.mu.Lock()
		aaState.resp = aaResp{Now: at.Unix(), Accounts: a}
		aaState.mu.Unlock()
	}
	set(now.Add(-9*time.Minute), aaAccount{Tool: "codex", Label: "codex", Profile: "padrão", At: 5, Windows: []aaWin{{Key: "5h", UsedPct: 80, ResetsAt: now.Unix() - 1}}})
	v := panelAccounts(now)
	if v.Reading || atomic.LoadInt32(&asked) != 0 || v.At != now.Add(-9*time.Minute).Unix() || len(v.Accounts) != 1 {
		t.Fatalf("%+v pedidos=%d", v, asked)
	}
	if w := v.Accounts[0].Windows[0]; !w.Expired || w.UsedPct != 0 {
		t.Fatalf("a janela já renovou: %+v", w)
	}
	set(now.Add(-11 * time.Minute))
	if v = panelAccounts(now); !v.Reading {
		t.Fatal("leitura velha: pede outra")
	}
	// o Studio está lendo agora (segura a trava): não espera por ele
	aaState.mu.Lock()
	done := make(chan panelAccountsView, 1)
	go func() { done <- panelAccounts(now) }()
	select {
	case v = <-done:
		if !v.Reading {
			t.Error("tem de dizer que está lendo")
		}
	case <-time.After(5 * time.Second):
		t.Error("ficou esperando o Studio")
	}
	aaState.mu.Unlock()
}

func TestPhonePanelAgentsAndGroups(t *testing.T) {
	tok := withPhoneSession(t)
	withTestSettings(t, "7", 1, 2, 3)
	prev := agentGroups.Load()
	t.Cleanup(func() { agentGroups.Store(prev) })
	host := settings.hostID()
	s := testGroupStore(t)
	a, b := gm(1), gm(9)
	a.Host, a.Cwd = host, `C:\segredo-da-pasta\loja`
	g := mustGroup(t, s, "Loja", a, b)
	ms := s.Snapshot().Groups[0].Members
	cstMust(t, s.SetCoordinator(g, ms[1].ID, ms[0].ID))
	writeTestRecord(t, agentRecord{Agent: "claude", Host: host, Pane: 1, SessionID: rqSID(1), Side: "windows", Cwd: `C:\p1`, At: 100})

	h := newHub(false)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h.groups = newHubGroups(ctx, h)
	agentGroups.Store(s)
	h.lastList = []byte(`{"ev":"list","panes":[{"pane_id":1},{"pane_id":2},{"pane_id":3}]}`)
	h.paneAgentMap, h.paneAgentAt = map[int]string{1: "claude", 2: "codex", 8: "claude"}, time.Now()
	h.agents[1] = []byte(`{"ev":"agent","pane_id":1,"waiting":true,"reason":"toast","detail":"Claude needs your permission"}`)
	srv := &server{hub: h}

	rec := panelGet(srv, "agentes", tok)
	var v panelAgentsView
	cstMust(t, json.Unmarshal(rec.Body.Bytes(), &v))
	if len(v.Panes) != 2 || v.Panes["1"].State != "esperando" || v.Panes["2"].State != "aberto" || v.ReadAt == 0 {
		t.Fatalf("%s", rec.Body)
	}
	rec = panelGet(srv, "grupos", tok)
	var gs panelGroupsView
	cstMust(t, json.Unmarshal(rec.Body.Bytes(), &gs))
	if len(gs.Groups) != 1 || gs.Groups[0].Name != "Loja" || len(gs.Groups[0].Members) != 2 {
		t.Fatalf("%s", rec.Body)
	}
	m := gs.Groups[0].Members
	if m[0].State != "esperando" || m[0].Pane != 1 || m[0].Where != "Windows" || m[1].State != "fechado" || m[1].Pane != -1 || m[1].Lead != "agente 1" {
		t.Fatalf("%+v", m)
	}
	if strings.Contains(rec.Body.String(), "segredo-da-pasta") || strings.Contains(rec.Body.String(), rqSID(1)) {
		t.Fatalf("pasta e conversa não vão ao celular: %s", rec.Body)
	}
}

func TestPhonePanelPC(t *testing.T) {
	tok := withPhoneSession(t)
	rec := panelGet(&server{hub: newHub(false)}, "pc", tok)
	var v panelPCView
	cstMust(t, json.Unmarshal(rec.Body.Bytes(), &v))
	if v.RAMTotal == 0 || v.RAMUsed == 0 || v.RAMUsed > v.RAMTotal || v.Disk == nil || v.Disk.Free > v.Disk.Total || v.OS == "" {
		t.Fatalf("%s", rec.Body)
	}
	if v.OS != "darwin" && (v.CPU == nil || *v.CPU < 0 || *v.CPU > 100) { // no Mac a CPU espera a varredura
		t.Fatalf("CPU: %s", rec.Body)
	}
	if (v.WSL != nil) != (v.OS == "windows") {
		t.Fatalf("WSL só no Windows: %s", rec.Body)
	}
}

func TestPhonePanelProcCPU(t *testing.T) {
	var m procCPUMeter
	t0 := time.Unix(1000, 0)
	n := func(pid int, cpu float64) apNode { return apNode{PID: pid, Start: 1, CPUSec: cpu} }
	if m.note([]apNode{n(1, 100)}, t0, 4); m.value(t0) != nil {
		t.Fatal("uma leitura só não mede")
	}
	t1 := t0.Add(15 * time.Second)
	m.note([]apNode{n(1, 130), n(2, 500)}, t1, 4) // o que apareceu agora ainda não conta
	if v := m.value(t1); v == nil || *v != 50 {
		t.Fatalf("%v", v)
	}
	if m.value(t1.Add(2*time.Minute)) != nil {
		t.Fatal("leitura velha não vale")
	}
	if m.note(nil, t1.Add(15*time.Second), 4); m.value(t1.Add(15*time.Second)) != nil {
		t.Fatal("VM desligada")
	}
}
