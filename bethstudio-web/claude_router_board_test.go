package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

var rtrNoon = time.Date(2026, 12, 29, 12, 30, 0, 0, time.Local)

func rtrDayFile(dir string, d time.Time, n int) string {
	return filepath.Join(dir, fmt.Sprintf("medidas-%s.%02d.jsonl", d.Format("2006-01-02"), n))
}

func rtrPut(t *testing.T, file string, rows ...rtrRow) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	cstMust(t, err)
	defer f.Close()
	for _, r := range rows {
		b, _ := json.Marshal(r)
		_, err = f.Write(append(b, '\n'))
		cstMust(t, err)
	}
}

// rtrOK: um pedido que deu certo: primeira resposta em ms e tokens por segundo.
func rtrOK(at time.Time, prov string, first, tps int64) rtrRow {
	return rtrRow{At: at.UnixMilli(), Provider: prov, Logical: "flash", Asked: "flash", Kind: "messages", Stream: true, Side: "windows", First: first, Gen: 1000, Out: tps, In: 10, CacheR: 100}
}

func rtrBoardCfg() *rtrCfg {
	return &rtrCfg{On: true, Models: []rtrModel{{ID: "flash", Name: "Flash", Routes: []rtrRoute{{Provider: "b"}, {Provider: "a"}}}, {ID: "pro", Name: "Pro"}}}
}

func rtrOneModel(t *testing.T, b *rtrBoard, id string) *rtrBoardModel {
	t.Helper()
	for _, m := range b.Models {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("sem o modelo %s: %+v", id, b.Models)
	return nil
}

func TestClaudeRouterBoardCounts(t *testing.T) {
	dir := t.TempDir()
	at := rtrNoon.Add(-time.Hour)
	f := rtrDayFile(dir, rtrNoon, 0)
	row := func(ch func(*rtrRow)) rtrRow { r := rtrOK(at, "a", 1000, 50); ch(&r); return r }
	rtrPut(t, f,
		rtrOK(at, "a", 1000, 50),
		// a falhou, a de novo, b atendeu: um pedido da pessoa, duas falhas de a
		row(func(r *rtrRow) { r.Why, r.First = "limite", 9 }),
		row(func(r *rtrRow) { r.Why, r.Try = "limite", 2 }),
		row(func(r *rtrRow) {
			r.Provider, r.Try, r.Switched, r.From, r.FromWhy = "b", 3, true, "a", "limite"
			r.First = 3000
		}),
		row(func(r *rtrRow) { r.Why = rtrWhyCancel }),
		row(func(r *rtrRow) { r.Kind = "count" }),
		row(func(r *rtrRow) { r.Stream, r.First = false, 7 }), // sem streaming não mede a primeira resposta
		row(func(r *rtrRow) { r.Provider, r.Why = "", rtrWhyNobody }),
		row(func(r *rtrRow) { r.Switched, r.From, r.FromWhy = true, "b", rtrMovedPick }), // escolha não é troca automática
		row(func(r *rtrRow) { r.Other, r.Switched, r.From, r.FromWhy = "pro", true, "b", "sem_credito" }),
		row(func(r *rtrRow) { r.Asked, r.Logical, r.Provider = "?", "", "" }),
	)
	h, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0)
	cstMust(t, err)
	_, _ = h.WriteString("{\"at\":12,\"prov{quebrada\n\n[]\n{\"at\":17")
	h.Close()

	b := new(rtrStore).board(dir, rtrNoon, 1, "", "", rtrBoardCfg())
	m := rtrOneModel(t, b, "flash")
	if m.Name != "Flash" || m.Asked != 6 || m.Nobody != 1 || len(m.Providers) != 2 || m.Providers[0].ID != "b" {
		t.Fatalf("%+v", m)
	}
	a := m.Providers[1]
	if a.Requests != 5 || a.Failures != 2 || a.Cancelled != 1 || a.Why["limite"] != 2 || a.First.N != 2 || a.First.V != 1000 || a.Tps.N != 3 {
		t.Errorf("%+v", a)
	}
	if a.In != 50 || a.Cached != 500 || a.Out != 250 {
		t.Errorf("tokens %+v", a)
	}
	if len(m.Moves) != 2 || m.Best["first"] != "poucos" || m.Best["fails"] != "poucos" {
		t.Errorf("%+v %+v", m.Moves, m.Best)
	}
	for _, v := range m.Moves {
		if v.N != 1 || v.Why == "limite" && (v.From != "a" || v.To != "b") || v.Why == "sem_credito" && v.Other != "pro" {
			t.Errorf("%+v", v)
		}
	}
	if p := rtrOneModel(t, b, "pro"); p.Asked != 0 || p.Instead != 1 || p.Providers[0].Requests != 1 {
		t.Errorf("%+v", p)
	}
	if len(b.Times) != 2 || !strings.HasSuffix(b.Times[0], "T11") || a.Points[0].Requests != 5 {
		t.Errorf("%v %+v", b.Times, a.Points)
	}
	js, _ := json.Marshal(b)
	if bytes.Contains(js, []byte("null")) {
		t.Errorf("null na resposta: %s", js)
	}
}

func TestClaudeRouterBoardBest(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	run := func(na, nb int, fa, fb, ta, tb int64, bad int) map[string]string {
		dir := t.TempDir()
		var rows []rtrRow
		add := func(p string, n int, f, tps int64) {
			for range n {
				rows = append(rows, rtrOK(rtrNoon, p, f*(50+r.Int63n(100))/100, tps*(80+r.Int63n(40))/100))
			}
		}
		add("a", na, fa, ta)
		add("b", nb, fb, tb)
		for range bad {
			x := rtrOK(rtrNoon, "b", 0, 0)
			x.Why = "servidor"
			rows = append(rows, x)
		}
		rtrPut(t, rtrDayFile(dir, rtrNoon, 0), rows...)
		return rtrOneModel(t, new(rtrStore).board(dir, rtrNoon, 1, "", "", rtrBoardCfg()), "flash").Best
	}
	if b := run(300, 300, 1000, 2500, 40, 80, 40); b["first"] != "a" || b["worst"] != "a" || b["tps"] != "b" || b["fails"] != "a" {
		t.Errorf("%v", b)
	}
	if b := run(300, 300, 1000, 1000, 50, 50, 1); b["first"] != "igual" || b["tps"] != "igual" || b["fails"] != "igual" {
		t.Errorf("%v", b)
	}
	if b := run(300, 5, 1000, 9000, 40, 80, 0); b["first"] != "poucos" || b["fails"] != "poucos" {
		t.Errorf("%v", b)
	}
	if b := run(40, 40, 1000, 9000, 40, 80, 0); b["first"] != "a" || b["worst"] != "poucos" { // 40 pedidos não dizem a pior de cada 20
		t.Errorf("%v", b)
	}
	if b := run(300, 0, 1000, 0, 40, 0, 0); b["first"] != "unico" {
		t.Errorf("%v", b)
	}
}

func TestClaudeRouterQuantile(t *testing.T) {
	v := []float32{}
	for i := 1; i <= 200; i++ {
		v = append(v, float32(i))
	}
	if s := rtrQuantile(v, 0.5); s.V != 100.5 || !s.OK || s.Lo != 86 || s.Hi != 115 {
		t.Errorf("%+v", s)
	}
	if s := rtrQuantile(v, 0.95); s.V != 190 || !s.OK {
		t.Errorf("%+v", s)
	}
	if s := rtrQuantile(v[:20], 0.95); s.V != 19 || s.OK {
		t.Errorf("%+v", s)
	}
	if s := rtrQuantile(nil, 0.5); s.N != 0 || s.OK {
		t.Errorf("%+v", s)
	}
}

func TestClaudeRouterBoardDaysAndFilters(t *testing.T) {
	dir := t.TempDir()
	day := func(d int) time.Time { return rtrNoon.AddDate(0, 0, d) }
	for _, d := range []int{-30, -29, -7, -6, -1, 0} {
		r := rtrOK(day(d), "a", 1000, 50)
		if d == -1 {
			r.Side = "wsl:Debian"
		}
		if d < -1 {
			r.Side = "" // arquivo de antes do campo
		}
		rtrPut(t, rtrDayFile(dir, day(d), 0), r)
	}
	s := new(rtrStore)
	count := func(days int, model, side string) int {
		n := 0
		for _, m := range s.board(dir, rtrNoon, days, model, side, rtrBoardCfg()).Models {
			n += m.Asked
		}
		return n
	}
	for _, x := range []struct {
		days        int
		model, side string
		want        int
	}{{1, "", "", 1}, {7, "", "", 3}, {30, "", "", 5}, {30, "flash", "", 5}, {30, "pro", "", 0}, {30, "", "windows", 1}, {30, "", "wsl:Debian", 1}, {30, "", "?", 3}} {
		if n := count(x.days, x.model, x.side); n != x.want {
			t.Errorf("%+v: %d", x, n)
		}
	}
	b := s.board(dir, rtrNoon, 30, "pro", "windows", rtrBoardCfg())
	if len(b.AllSides) != 3 || len(b.AllModels) != 1 || b.AllModels[0].Name != "Flash" || b.Since != day(-30).Format("2006-01-02") {
		t.Errorf("%+v", b)
	}
	if b := s.board(dir, rtrNoon, 7, "", "", rtrBoardCfg()); len(b.Times) != 7 || b.Models[0].Providers[0].Points[5].Requests != 1 {
		t.Errorf("%+v", b.Times)
	}
	// virou o dia: o que era hoje é ontem, e o painel de hoje fica vazio até o próximo pedido
	next := day(0).Add(12 * time.Hour)
	if b := s.board(dir, next, 1, "", "", rtrBoardCfg()); len(b.Models) != 0 || len(b.Times) != 0 {
		t.Errorf("%+v", b)
	}
	if last := s.lastSeen(dir, next); last["windows"] != day(0).UnixMilli() || last[""] != 0 {
		t.Errorf("%v", last)
	}
	// começou antes da meia-noite e terminou depois: está no arquivo do dia em que começou
	late := time.Date(2026, 12, 29, 23, 59, 59, 0, time.Local)
	rtrPut(t, rtrDayFile(dir, late, 0), rtrOK(late, "a", 1, 50))
	if b := s.board(dir, next, 7, "", "", rtrBoardCfg()); b.Models[0].Providers[0].Points[len(b.Times)-2].Requests != 2 {
		t.Errorf("%v %+v", b.Times, b.Models[0].Providers[0].Points)
	}
}

func TestClaudeRouterBoardIncremental(t *testing.T) {
	dir := t.TempDir()
	f := rtrDayFile(dir, rtrNoon, 0)
	s := new(rtrStore)
	n := func() int {
		b := s.board(dir, rtrNoon, 1, "", "", rtrBoardCfg())
		if len(b.Models) == 0 {
			return 0
		}
		return b.Models[0].Asked
	}
	if n() != 0 {
		t.Error("sem arquivo")
	}
	rtrPut(t, f, rtrOK(rtrNoon, "a", 1, 50), rtrOK(rtrNoon, "a", 1, 50))
	st, _ := os.Stat(f)
	if n() != 2 || n() != 2 || s.read != st.Size() {
		t.Errorf("leu %d de %d", s.read, st.Size())
	}
	// uma linha pela metade espera o resto dela
	b, _ := json.Marshal(rtrOK(rtrNoon, "a", 1, 50))
	h, _ := os.OpenFile(f, os.O_APPEND|os.O_WRONLY, 0)
	defer h.Close()
	_, _ = h.Write(b[:30])
	if n() != 2 {
		t.Error("contou a metade")
	}
	_, _ = h.Write(append(b[30:], '\n'))
	if n() != 3 {
		t.Error("perdeu a linha")
	}
	rtrPut(t, rtrDayFile(dir, rtrNoon, 1), rtrOK(rtrNoon, "a", 1, 50))
	if n() != 4 {
		t.Error("o segundo arquivo do dia")
	}
	cstMust(t, os.Remove(rtrDayFile(dir, rtrNoon, 1)))
	if n() != 3 {
		t.Error("o arquivo apagado")
	}
}

func TestClaudeRouterSide(t *testing.T) {
	l := newRtrLab(t)
	l.do("/v1/messages", `{"model":"flash","messages":[]}`)
	want := "windows"
	if runtime.GOOS != "windows" {
		want = "local"
	}
	if r := l.rows(1)[0]; r.Side != want {
		t.Fatalf("%q", r.Side)
	}
	if runtime.GOOS != "windows" {
		return
	}
	sides := func(ids ...string) {
		cstMust(t, rtrChange(func(c *rtrCfg) error {
			c.Sides = map[string]*rtrSide{"windows": {Applied: true}, "wsl:Fora": {}}
			for _, id := range ids {
				c.Sides[id] = &rtrSide{Applied: true}
			}
			return nil
		}))
		l.srv.load = newRtrLoader(l.dir)
	}
	side := func(local, wsl string) string {
		l.srv.wslIP = wsl
		a := fakeAddr(local)
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		return l.srv.side(r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, a)))
	}
	sides("wsl:Debian")
	for _, x := range [][3]string{{"127.0.0.1:1", "172.20.0.1", "windows"}, {"172.20.0.1:1", "172.20.0.1", "wsl:Debian"}, {"127.0.0.1:1", "127.0.0.1", rtrSideMix}, {"192.168.0.2:1", "172.20.0.1", ""}} {
		if s := side(x[0], x[1]); s != x[2] {
			t.Errorf("%v: %q", x, s)
		}
	}
	sides("wsl:Debian", "wsl:Ubuntu")
	if s := side("172.20.0.1:1", "172.20.0.1"); s != rtrSideWSL {
		t.Error(s)
	}
	sides()
	if s := side("127.0.0.1:1", "127.0.0.1"); s != "windows" { // rede espelhada, mas nenhuma distro usa o Router
		t.Error(s)
	}
}

type fakeAddr string

func (fakeAddr) Network() string  { return "tcp" }
func (a fakeAddr) String() string { return string(a) }

func TestClaudeRouterSideSeen(t *testing.T) {
	last := map[string]int64{"windows": 5000, "wsl:Debian": 7000, rtrSideWSL: 9000}
	win, deb := cstSide{ID: "windows", Kind: "windows"}, cstSide{ID: "wsl:Debian", Kind: "wsl"}
	if at, sh := rtrSideSeen(last, win); at != 5 || sh != "" {
		t.Error(at, sh)
	}
	if at, sh := rtrSideSeen(last, deb); at != 9 || sh != rtrSideWSL {
		t.Error(at, sh)
	}
	last[rtrSideMix] = 10_000
	if at, sh := rtrSideSeen(last, win); at != 10 || sh != rtrSideMix {
		t.Error(at, sh)
	}
	if at, _ := rtrSideSeen(map[string]int64{"": 1}, win); at != 0 {
		t.Error(at)
	}
}

func TestClaudeRouterStatsAPI(t *testing.T) {
	l := newRtrLab(t)
	l.do("/v1/messages", `{"model":"flash","messages":[{"role":"user","content":"segredo-da-conversa"}]}`)
	l.rows(1)
	s := &server{hub: newHub(false)}
	get := func(remote string) (int, string) {
		w := httptest.NewRecorder()
		s.serveClaudeStudio(w, httptest.NewRequest("GET", "/api/claude-studio/router/stats?dias=7", nil), remote)
		return w.Code, w.Body.String()
	}
	code, body := get("")
	var b rtrBoard
	cstMust(t, json.Unmarshal([]byte(body), &b))
	if code != 200 || len(b.Models) != 1 || b.Models[0].Providers[0].ID != l.ida || b.Providers[l.ida] != "Alfa" || !b.On || b.Days != 7 {
		t.Errorf("%d %s", code, body)
	}
	for _, bad := range []string{"segredo", cstFakeA, rtrTestToken, l.a.URL} {
		if strings.Contains(body, bad) {
			t.Errorf("vazou %q", bad)
		}
	}
	if code, _ := get("celular"); code != http.StatusForbidden {
		t.Error(code)
	}
	v, err := rtrState(context.Background())
	cstMust(t, err)
	for _, x := range v.Sides {
		if x.ID != "windows" && x.ID != "local" || x.LastAt == 0 {
			t.Errorf("%+v", x)
		}
	}
	if !reflect.DeepEqual(rtrStatsFiles(rtrStatsDir()), rtrStatsFiles(filepath.Join(l.dir, rtrDirName))) {
		t.Error("outra pasta")
	}
}

// RTR_BIG=500000 mede a leitura com esse número de linhas em 30 dias.
func TestClaudeRouterBoardBig(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("RTR_BIG"))
	if n == 0 {
		t.Skip("RTR_BIG")
	}
	dir := t.TempDir()
	r := rand.New(rand.NewSource(1))
	now := time.Now()
	var total int64
	for d := range 30 {
		day := now.AddDate(0, 0, -d)
		var buf bytes.Buffer
		file := 0
		for i := range n / 30 {
			x := rtrRow{At: day.UnixMilli() - int64(i), Provider: []string{"p0e376cf26e7a", "p1a2b3c4d5e6f", "p77889900aabb"}[r.Intn(3)], Logical: "deepseek-v4.1-flash-1214-uncensored" + []string{"", "-b", "-c"}[r.Intn(3)],
				Side: "windows", Session: "63727634-03ae-4742-9050-75641d0779fe", Class: "main", Kind: "messages", Stream: true, Status: 200, First: 500 + r.Int63n(9000), Gen: 1000 + r.Int63n(9000), Total: 13653, In: r.Int63n(300000), CacheR: 900000, Out: 30 + r.Int63n(900)}
			x.Asked, x.Used = x.Logical, x.Logical
			b, _ := json.Marshal(x)
			buf.Write(append(b, '\n'))
			if buf.Len() > rtrStatsFile || i == n/30-1 {
				total += int64(buf.Len())
				cstMust(t, os.WriteFile(rtrDayFile(dir, day, file), buf.Bytes(), 0o600))
				buf.Reset()
				file++
			}
		}
	}
	mem := func() float64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc) / (1 << 20)
	}
	base := mem()
	s := new(rtrStore)
	took := func(what string, f func()) {
		t0 := time.Now()
		f()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%-28s %7.0f ms, pico %.0f MB", what, float64(time.Since(t0).Microseconds())/1000, float64(m.HeapSys)/(1<<20))
	}
	t.Logf("%d linhas, %.0f MB", n, float64(total)/(1<<20))
	took("7 dias, do zero", func() { s.board(dir, now, 7, "", "", rtrBoardCfg()) })
	took("30 dias, o que falta", func() { s.board(dir, now, 30, "", "", rtrBoardCfg()) })
	took("30 dias, de novo", func() { s.board(dir, now, 30, "", "", rtrBoardCfg()) })
	rtrPut(t, rtrDayFile(dir, now, 0), rtrOK(now, "a", 1, 50))
	took("30 dias, uma linha nova", func() { s.board(dir, now, 30, "", "", rtrBoardCfg()) })
	took("hoje", func() { s.board(dir, now, 1, "", "", rtrBoardCfg()) })
	took("último pedido de cada lado", func() { s.lastSeen(dir, now) })
	t.Logf("memória guardada: %.0f MB", mem()-base)
	runtime.KeepAlive(s)
}
