package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// rtrLiveLab: o laboratório com o Studio perguntando ao proxy de verdade.
func rtrLiveLab(t *testing.T) *rtrLab {
	l := newRtrLab(t)
	rtrPortOf(t, l)
	return l
}

func rtrPortOf(t *testing.T, l *rtrLab) {
	t.Helper()
	u, err := url.Parse(l.url)
	cstMust(t, err)
	port, _ := strconv.Atoi(u.Port())
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Port = port; return nil }))
}

func rtrLiveModelOf(t *testing.T, v rtrLiveView, id string) rtrLiveModel {
	t.Helper()
	for _, m := range v.Models {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("sem %s: %+v", id, v.Models)
	return rtrLiveModel{}
}

func TestClaudeRouterLiveFlights(t *testing.T) {
	l := rtrLiveLab(t)
	ctx := context.Background()
	v, err := rtrLiveNow(ctx)
	cstMust(t, err)
	if !v.On || !v.Running || v.Flights == nil || len(v.Flights) != 0 || len(v.Switches) != 0 {
		t.Fatalf("parado: %+v", v)
	}
	if m := rtrLiveModelOf(t, v, "flash"); m.Provider != l.ida || m.Rest != "" || m.Only || m.Last != nil {
		t.Fatalf("parado: %+v", m)
	}
	// Alfa sem crédito; Beta segura a resposta
	in, out := make(chan bool), make(chan bool)
	l.a.set(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(402) })
	l.b.set(func(w http.ResponseWriter, _ *http.Request) {
		in <- true
		<-out
		_, _ = io.WriteString(w, `{"type":"message","content":[]}`)
	})
	done := make(chan int)
	go func() {
		res, err := http.DefaultClient.Do(l.req(ctx, "/v1/messages", `{"model":"flash"}`, "X-Claude-Code-Session-Id", "s1"))
		if err != nil {
			done <- 0
			return
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		done <- res.StatusCode
	}()
	<-in
	v, err = rtrLiveNow(ctx)
	cstMust(t, err)
	if len(v.Flights) != 1 {
		t.Fatalf("em andamento: %+v", v.Flights)
	}
	if f := v.Flights[0]; f.Provider != l.idb || f.Model != "flash" || f.From != l.ida || f.Why != "sem_credito" || f.At == 0 {
		t.Errorf("em andamento: %+v", f)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), cstFakeA) || strings.Contains(string(b), cstFakeB) || strings.Contains(string(b), rtrTestToken) {
		t.Error("a resposta leva um segredo")
	}
	out <- true
	if st := <-done; st != 200 {
		t.Fatalf("resposta %d", st)
	}
	l.rows(2)
	v, err = rtrLiveNow(ctx)
	cstMust(t, err)
	m := rtrLiveModelOf(t, v, "flash")
	if len(v.Flights) != 0 || m.Provider != l.idb || m.Last == nil || m.Last.Provider != l.idb {
		t.Errorf("depois: %+v %+v", v.Flights, m)
	}
	if len(v.Switches) != 1 || v.Switches[0].From != l.ida || v.Switches[0].To != l.idb || v.Switches[0].Why != "sem_credito" || v.Switches[0].N != 1 {
		t.Errorf("trocas: %+v", v.Switches)
	}
}

// Com um provedor só, em descanso, o Router continua mandando os pedidos a ele: a tela tem de dizer.
func TestClaudeRouterLiveOnlyProviderResting(t *testing.T) {
	l := rtrLiveLab(t)
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.Models[0].Routes = c.Models[0].Routes[:1]; return nil }))
	l.restart()
	rtrPortOf(t, l)
	l.a.set(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	_, _, _ = l.do("/v1/messages", `{"model":"flash"}`)
	v, err := rtrLiveNow(context.Background())
	cstMust(t, err)
	if m := rtrLiveModelOf(t, v, "flash"); m.Provider != l.ida || m.Rest != "servidor" || !m.Only || m.Until <= v.Now {
		t.Errorf("%+v", m)
	}
}

func TestClaudeRouterLiveOldOrOff(t *testing.T) {
	newRtrLab(t)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"app":"beth-studio-router","active":2}`) // antes de flights existir
	}))
	defer old.Close()
	rtrPortOf(t, &rtrLab{url: old.URL})
	v, err := rtrLiveNow(context.Background())
	cstMust(t, err)
	if !v.Running || v.Active != 2 || v.Flights != nil {
		t.Errorf("versão anterior: %+v", v)
	}
	cstMust(t, rtrChange(func(c *rtrCfg) error { c.On = false; return nil }))
	rec := httptest.NewRecorder()
	serveRtrLive(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if b := rec.Body.String(); rec.Code != 200 || !strings.Contains(b, `"on":false`) || !strings.Contains(b, `"models":[]`) || !strings.Contains(b, `"flights":null`) {
		t.Errorf("desligado: %d %s", rec.Code, b)
	}
}

func TestClaudeRouterFlightsList(t *testing.T) {
	f := &rtrFlights{}
	id := f.begin()
	f.to(id, 5, &rtrRow{Provider: "b", Asked: "Solto", Switched: true, From: "a", FromWhy: "limite"})
	f.to(id, 5, &rtrRow{Provider: "b", Asked: "Solto", Try: 3}) // repetiu no mesmo: a origem fica
	if x := f.list(); len(x) != 1 || x[0].From != "a" || x[0].Model != "solto" {
		t.Errorf("%+v", x)
	}
	for i := int64(0); i < 200; i++ {
		f.to(f.begin(), 1000-i, &rtrRow{Provider: strings.Repeat("p", 40), Logical: strings.Repeat("m", 200), Other: strings.Repeat("o", 200), Side: strings.Repeat("s", 60), From: strings.Repeat("p", 40)})
	}
	x := f.list()
	b, _ := json.Marshal(x)
	if len(x) != rtrMaxFlights || x[0].At != 5 || x[1].At > x[2].At || len(b) > 60<<10 {
		t.Errorf("%d pedidos, %d bytes", len(x), len(b))
	}
	f.end(id)
	if f.list()[0].At == 5 {
		t.Error("terminou e continua na lista")
	}
}

func TestClaudeRouterRecentSwitches(t *testing.T) {
	dir := t.TempDir()
	at := rtrNoon.Add(-time.Hour)
	mk := func(at time.Time, ch func(*rtrRow)) rtrRow { r := rtrOK(at, "a", 1000, 50); ch(&r); return r }
	rtrPut(t, rtrDayFile(dir, rtrNoon.AddDate(0, 0, -1), 0),
		mk(rtrNoon.Add(-25*time.Hour), func(r *rtrRow) { r.Provider, r.Switched, r.From, r.FromWhy = "velho", true, "a", "rede" }), // mais de 24 h
		mk(rtrNoon.Add(-20*time.Hour), func(r *rtrRow) { r.Provider, r.Switched, r.From, r.FromWhy = "b", true, "a", "limite" }))
	rtrPut(t, rtrDayFile(dir, rtrNoon, 0),
		mk(at.Add(time.Minute), func(r *rtrRow) { r.Provider, r.Switched, r.From, r.FromWhy = "b", true, "a", "limite" }),
		mk(at, func(r *rtrRow) { r.Switched, r.From, r.FromWhy = true, "b", rtrMovedBack }), // terminou depois, começou antes
		mk(at.Add(2*time.Minute), func(r *rtrRow) { r.Provider, r.Why = "c", "servidor" }),  // falhou: não é a última resposta
		mk(at.Add(3*time.Minute), func(r *rtrRow) { r.Provider, r.Kind = "d", "count" }))
	last, moves := new(rtrStore).recent(dir, rtrNoon)
	if l := last["flash"]; l.Provider != "b" || l.At != at.Add(time.Minute).Unix() {
		t.Errorf("última: %+v", l)
	}
	if len(moves) != 2 || moves[0].To != "b" || moves[0].N != 2 || moves[0].At != at.Add(time.Minute).Unix() || moves[1].Why != rtrMovedBack {
		t.Errorf("trocas: %+v", moves)
	}
	if last, moves := new(rtrStore).recent(filepath.Join(dir, "nada"), rtrNoon); len(last) != 0 || moves == nil {
		t.Error("sem medidas")
	}
	_ = os.Remove(dir)
}
