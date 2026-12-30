package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cstUseJSON(id, model string, at time.Time, in, out, read, write int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"requestId":"r%s","message":{"id":"m%s","model":%q,"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`+"\n",
		at.UTC().Format(time.RFC3339Nano), id, id, model, in, out, read, write)
}

func TestClaudeStudioUsageCountsByProvider(t *testing.T) {
	home, side := cstLab(t)
	cstMust(t, cst.change(func(d *cstStoreData) error {
		d.Providers = []cstProvider{
			{ID: "pa", Name: "A", cstModels: cstModels{Main: "modelo-a"}},
			{ID: "pb", Name: "B", cstModels: cstModels{Main: "opencheap/modelo-b"}},
		}
		return nil
	}))
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	dir := filepath.Join(home, side.Profile, "projects", "pasta")
	one := filepath.Join(dir, "s1.jsonl")
	cstWrite(t, one,
		`{"type":"user","message":{"content":"falando de \"usage\" e \"assistant\""}}`+"\n"+
			cstUseJSON("1", "modelo-a", now.Add(-time.Hour), 10, 1, 100, 5)+
			cstUseJSON("1", "modelo-a", now.Add(-time.Hour), 10, 20, 100, 5)+ // a mesma resposta, agora completa
			cstUseJSON("2", "modelo-a", now.AddDate(0, 0, -3), 1, 2, 3, 4)+
			cstUseJSON("3", "modelo-a", now.AddDate(0, 0, -40), 1000, 1000, 0, 0)+ // fora do período
			cstUseJSON("4", "<synthetic>", now, 0, 0, 0, 0)+
			cstUseJSON("5", "desconhecido", now, 7, 7, 0, 0))
	// uma conversa copiada repete respostas; a de subagente fica numa subpasta
	cstWrite(t, filepath.Join(dir, "s2.jsonl"), cstUseJSON("2", "modelo-a", now.AddDate(0, 0, -3), 1, 2, 3, 4))
	cstWrite(t, filepath.Join(dir, "s1", "subagents", "a.jsonl"), cstUseJSON("6", "modelo-b", now, 3, 4, 0, 0))

	v, err := cstUsageNow(context.Background(), now)
	cstMust(t, err)
	if got := v.Providers["pa"]; got.Today != (cstTokens{1, 10, 20, 100, 5}) || got.Total != (cstTokens{2, 11, 22, 103, 9}) {
		t.Fatalf("A: %+v", got)
	}
	if v.Providers["pb"].Total != (cstTokens{1, 3, 4, 0, 0}) || v.Other.Total != (cstTokens{1, 7, 7, 0, 0}) || len(v.Missing) != 0 {
		t.Fatalf("B %+v outros %+v faltam %v", v.Providers["pb"], v.Other, v.Missing)
	}

	// o arquivo cresce: uma linha pela metade só conta quando termina
	line := cstUseJSON("7", "modelo-a", now, 1, 1, 0, 0)
	add := func(s string) {
		f, err := os.OpenFile(one, os.O_APPEND|os.O_WRONLY, 0)
		cstMust(t, err)
		_, err = f.WriteString(s)
		cstMust(t, err)
		cstMust(t, f.Close())
	}
	for i, want := range []int64{2, 3} {
		add([]string{line[:40], line[40:]}[i])
		v, err = cstUsageNow(context.Background(), now)
		cstMust(t, err)
		if got := v.Providers["pa"].Total.Requests; got != want {
			t.Fatalf("parte %d: %d, esperado %d", i, got, want)
		}
	}
	cstMust(t, os.Remove(one))
	if v, _ = cstUsageNow(context.Background(), now); v.Providers["pa"].Total.Requests != 1 {
		t.Fatalf("conversa apagada ainda conta: %+v", v.Providers["pa"])
	}
}

func TestClaudeStudioUsagePace(t *testing.T) {
	loc := time.FixedZone("meia hora", 5*3600+1800) // a hora do relógio não é múltipla de 3600
	now := time.Date(2026, 12, 29, 15, 10, 30, 0, loc)
	var u cstUsage
	for _, at := range []time.Time{
		now, now.Add(-59 * time.Second), now.Add(-60 * time.Second), now.Add(-59 * time.Minute), now.Add(-time.Hour),
		time.Date(2026, 12, 20, 9, 5, 1, 0, loc), time.Date(2026, 12, 20, 9, 5, 59, 0, loc), time.Date(2026, 12, 20, 9, 5, 9, 0, loc), time.Date(2026, 12, 20, 9, 59, 0, 0, loc),
	} {
		u.add(cstUseRec{at: at.Unix()}, now.Unix(), now.Unix())
	}
	u.peaks(loc)
	if u.LastMinute != 2 || u.LastHour != 4 {
		t.Fatalf("último minuto %d, última hora %d", u.LastMinute, u.LastHour)
	}
	if u.PeakMinute != (cstPeak{3, time.Date(2026, 12, 20, 9, 5, 0, 0, loc).Unix()}) || u.PeakHour != (cstPeak{4, time.Date(2026, 12, 20, 9, 0, 0, 0, loc).Unix()}) {
		t.Fatalf("picos %+v %+v", u.PeakMinute, u.PeakHour)
	}
}

func TestClaudeStudioUsageOwner(t *testing.T) {
	d := cstStoreData{
		Providers: []cstProvider{
			{ID: "pa", cstModels: cstModels{Main: "x/igual"}},
			{ID: "pb", cstModels: cstModels{Main: "igual", Opus: "comum"}},
			{ID: "pc", cstModels: cstModels{Main: "comum"}},
		},
		Uses: []cstUseMark{{"windows", "pb", 100}, {"windows", "pc", 200}, {"wsl:Debian", "pa", 100}, {"windows", "removido", 300}},
	}
	for _, c := range []struct {
		side, model string
		at          int64
		want        string
	}{
		{"windows", "igual", 1, "pb"},   // o nome exato vale mais que o sem prefixo
		{"windows", "X/Igual", 1, "pa"}, //
		{"windows", "comum", 50, ""},    // dois provedores, e antes da primeira troca anotada
		{"windows", "comum", 150, "pb"}, //
		{"windows", "comum", 250, "pc"},
		{"windows", "outro", 250, "pc"}, // ninguém tem: o que estava em uso
		{"wsl:Debian", "outro", 250, "pa"},
		{"windows", "outro", 350, ""},
	} {
		if got := cstUsageOwner(d, c.side, c.model, c.at); got != c.want {
			t.Errorf("%s %s %d: %q, esperado %q", c.side, c.model, c.at, got, c.want)
		}
	}
}

func TestClaudeStudioBalanceKeyAndReason(t *testing.T) {
	_, side := cstLab(t)
	status, body, gotKey := 200, `{"object":"balance","currency":"usd","balance":42.5,"plan":{"remaining":3.75,"resets_at":"2026-12-31T12:00:00.000Z"}}`, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := cstBalanceURLs
	cstBalanceURLs = func(cstProvider) []string { return []string{srv.URL} }
	defer func() { cstBalanceURLs = old }()

	// a chave vem do comando que o perfil já tinha, como na Silk
	p := cstProvider{ID: "psaldo", Catalog: "silk", Helpers: map[string]string{side.ID: "echo " + cstFakeA}}
	get := func() cstBalance {
		cstBalances.Lock()
		delete(cstBalances.m, cstBalanceKey(p))
		cstBalances.Unlock()
		cstRefreshBalance(context.Background(), p, cstSides(context.Background()))
		cstBalances.Lock()
		defer cstBalances.Unlock()
		return cstBalances.m[cstBalanceKey(p)]
	}
	if b := get(); b.Text != "saldo US$ 42,50 e plano com US$ 3,75 até 31/12" || b.Note != "" || gotKey != cstFakeA {
		t.Fatalf("%+v (chave certa: %v)", b, gotKey == cstFakeA)
	}
	status, body = 401, `{"error":{"message":"`+cstFakeA+`"}}`
	if b := get(); b.Text != "" || !strings.Contains(b.Note, "401") || strings.Contains(b.Note, cstFakeA) {
		t.Fatalf("%+v", b)
	}
	status, body = 200, `{"algo":1}`
	if b := get(); b.Text != "" || b.Note == "" {
		t.Fatalf("%+v", b)
	}
	p.Helpers = map[string]string{"desligado": "echo x"}
	if b := get(); b.Text != "" || !strings.Contains(b.Note, "chave") {
		t.Fatalf("%+v", b)
	}
}

func TestClaudeStudioUsageJSONHasNoNull(t *testing.T) {
	cstLab(t)
	v, err := cstUsageNow(context.Background(), time.Now())
	cstMust(t, err)
	if b, _ := json.Marshal(v); strings.Contains(string(b), "null") {
		t.Fatalf("%s", b)
	}
}

// a NanoGPT só dá o saldo por POST
func TestClaudeStudioBalancePost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("X-Api-Key") != cstFakeA {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write([]byte(`{"usd_balance":"4.20"}`))
	}))
	defer srv.Close()
	old := cstBalanceURLs
	cstBalanceURLs = func(cstProvider) []string { return []string{"POST " + srv.URL} }
	defer func() { cstBalanceURLs = old }()
	p := cstProvider{ID: "pnano", Catalog: "nano-gpt"}
	cstFetchBalance(context.Background(), p, cstFakeA, true)
	b, _ := cstBalanceNow(p)
	if b.Text != "saldo US$ 4,20" || b.value == nil || *b.value != 4.2 {
		t.Errorf("%+v", b)
	}
}
