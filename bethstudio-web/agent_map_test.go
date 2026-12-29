package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var mapNow = time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)

// mapLine: uma linha de resposta como o Claude grava.
func mapLine(id string, at time.Time, in, out, read, write int, block string) string {
	if block == "" {
		block = `{"type":"text","text":"ok"}`
	}
	return fmt.Sprintf(`{"type":"assistant","uuid":"u-%s-%d","timestamp":"%s","requestId":"req-%s","message":{"id":"msg-%s","role":"assistant","model":"claude-x","stop_reason":null,"content":[%s],"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`+"\n",
		id, len(block)+out, at.UTC().Format(time.RFC3339Nano), id, id, block, in, out, read, write)
}

func mapUser(uuid string, at time.Time, text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"user","uuid":"%s","timestamp":"%s","message":{"role":"user","content":%s}}`+"\n", uuid, at.UTC().Format(time.RFC3339Nano), b)
}

func mapAppend(t testing.TB, p, s string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func mapStep(t testing.TB, f *amapFile, all bool) cstTokens {
	t.Helper()
	st, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	done, err := f.sync(st, amapDay(mapNow), all, func() bool { return true })
	if err != nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
	from := amapDay(mapNow)
	if all {
		from = 0
	}
	return amapSum(from, []*amapFile{f})
}

func TestMapaContaCadaRespostaUmaVez(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	// a mesma resposta em três linhas, a primeira com a contagem ainda incompleta
	mapAppend(t, p, mapUser("1", mapNow, "oi")+
		mapLine("a", mapNow, 10, 1, 500, 20, "")+mapLine("a", mapNow, 10, 30, 500, 20, "")+mapLine("a", mapNow, 10, 30, 500, 20, "")+
		mapLine("b", mapNow, 5, 7, 600, 0, "")+
		strings.Replace(mapLine("c", mapNow, 9, 9, 9, 9, ""), "claude-x", "<synthetic>", 1)+
		`{"type":"user","uuid":"x","message":{"content":"\"assistant\" \"usage\":{}"}}`+"\n"+"{lixo \"usage\" \"assistant\"\n")
	got := mapStep(t, newAmapFile(p, true), false)
	if want := (cstTokens{Requests: 2, Input: 15, Output: 37, CacheRead: 1100, CacheWrite: 20}); got != want {
		t.Fatalf("%+v", got)
	}
}

func TestMapaLeSoOQueCresceu(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	mapAppend(t, p, mapLine("a", mapNow, 1, 1, 0, 0, ""))
	f := newAmapFile(p, true)
	mapStep(t, f, false)
	read := f.read
	mapStep(t, f, false)
	if f.read != read {
		t.Fatal("sem mudança não lê nada")
	}
	// linha pela metade: espera o resto e não conta nada pela metade
	l := mapLine("b", mapNow, 2, 2, 0, 0, "")
	mapAppend(t, p, l[:len(l)/2])
	if got := mapStep(t, f, false); got.Requests != 1 {
		t.Fatalf("%+v", got)
	}
	mapAppend(t, p, l[len(l)/2:])
	read = f.read
	if got := mapStep(t, f, false); got.Requests != 2 || got.Input != 3 {
		t.Fatalf("%+v", got)
	}
	if n := f.read - read; n > int64(len(l))+2*amapMark {
		t.Fatalf("leu %d bytes para uma linha de %d", n, len(l))
	}
}

func TestMapaArquivoTruncadoOuTrocado(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	mapAppend(t, p, mapLine("a", mapNow, 1, 1, 0, 0, "")+mapLine("b", mapNow, 1, 1, 0, 0, ""))
	f := newAmapFile(p, true)
	mapStep(t, f, false)
	write := func(s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(mapLine("c", mapNow, 7, 0, 0, 0, "")) // menor
	if got := mapStep(t, f, false); got.Requests != 1 || got.Input != 7 {
		t.Fatalf("truncado: %+v", got)
	}
	s := ""
	for i := range 5 { // maior, mas é outro arquivo
		s += mapLine(fmt.Sprint("d", i), mapNow, 1, 0, 0, 0, "")
	}
	write(s)
	if got := mapStep(t, f, false); got.Requests != 5 || got.Input != 5 {
		t.Fatalf("trocado: %+v", got)
	}
}

func TestMapaHojeParaDeLerNoDiaAnterior(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jsonl")
	pad := `{"type":"text","text":"` + strings.Repeat("x", 20<<10) + `"}`
	var s strings.Builder
	for i := range 400 { // ~8 MB de ontem
		s.WriteString(mapLine(fmt.Sprint("o", i), mapNow.AddDate(0, 0, -1), 1, 0, 0, 0, pad))
	}
	for i := range 3 {
		s.WriteString(mapLine(fmt.Sprint("h", i), mapNow, 1, 0, 0, 0, ""))
	}
	mapAppend(t, p, s.String())
	f := newAmapFile(p, true)
	if got := mapStep(t, f, false); got.Requests != 3 {
		t.Fatalf("%+v", got)
	}
	if f.read > 3*amapBlock+2*amapMark {
		t.Fatalf("leu %d", f.read)
	}
	if got := mapStep(t, f, true); got.Requests != 403 {
		t.Fatalf("conversa inteira: %+v", got)
	}
	// arquivo sem mudança desde ontem: só a última ação, nenhum passo a mais
	old := mapNow.AddDate(0, 0, -2)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	sub := newAmapFile(p, false)
	if got := mapStep(t, sub, false); got.Requests != 0 || sub.read != 0 {
		t.Fatalf("%+v leu %d", got, sub.read)
	}
}

// Linhas maiores que o bloco e que o teto: a conta é igual à de uma leitura do começo ao fim.
func TestMapaLinhasEnormes(t *testing.T) {
	defer func(b, m int64) { amapBlock, amapLineMax = b, m }(amapBlock, amapLineMax)
	amapBlock, amapLineMax = 1<<10, 8<<10
	p := filepath.Join(t.TempDir(), "a.jsonl")
	text := func(n int) string { return `{"type":"text","text":"` + strings.Repeat("y", n) + `"}` }
	big := mapUser("g", mapNow, strings.Repeat("z", 40<<10)) // acima do teto: pulada
	parts := []string{mapLine("a", mapNow, 1, 0, 0, 0, ""), big, mapLine("b", mapNow, 1, 0, 0, 0, text(5000)), big, mapLine("c", mapNow, 1, 0, 0, 0, ""), big}
	mapAppend(t, p, strings.Join(parts, ""))
	if got := mapStep(t, newAmapFile(p, true), true); got.Requests != 3 {
		t.Fatalf("de trás para a frente: %+v", got)
	}
	q := filepath.Join(t.TempDir(), "b.jsonl")
	mapAppend(t, q, mapLine("0", mapNow, 1, 0, 0, 0, ""))
	f := newAmapFile(q, true)
	mapStep(t, f, true)
	mapAppend(t, q, strings.Join(parts, "")+mapLine("d", mapNow, 1, 0, 0, 0, ""))
	if got := mapStep(t, f, true); got.Requests != 5 {
		t.Fatalf("para a frente: %+v", got)
	}
}

// Com orçamento curto, para no meio, diz que não terminou e continua de onde parou.
func TestMapaOrcamento(t *testing.T) {
	defer func(b int64) { amapBlock = b }(amapBlock)
	amapBlock = 1 << 10
	p := filepath.Join(t.TempDir(), "a.jsonl")
	for i := range 60 {
		mapAppend(t, p, mapLine(fmt.Sprint(i), mapNow, 1, 0, 0, 0, ""))
	}
	f := newAmapFile(p, true)
	st, _ := os.Stat(p)
	rounds := 0
	for done := false; !done; rounds++ {
		n := 0
		var err error
		if done, err = f.sync(st, amapDay(mapNow), true, func() bool { n++; return n <= 3 }); err != nil || rounds > 100 {
			t.Fatal(err, rounds)
		}
	}
	if rounds < 3 || amapSum(0, []*amapFile{f}).Requests != 60 {
		t.Fatalf("%d voltas %+v", rounds, amapSum(0, []*amapFile{f}))
	}
}

func TestMapaAcoes(t *testing.T) {
	tool := func(id, name, input string) string {
		return fmt.Sprintf(`{"type":"tool_use","id":"%s","name":"%s","input":%s}`, id, name, input)
	}
	p := filepath.Join(t.TempDir(), "a.jsonl")
	mapAppend(t, p, mapUser("1", mapNow, "segredo do usuário")+
		mapLine("a", mapNow, 1, 1, 0, 0, tool("t1", "Edit", `{"file_path":"C:\\x\\mapa.go","old_string":"q"}`))+
		`{"type":"user","uuid":"r1","timestamp":"2026-12-29T15:00:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"feito"}]}}`+"\n"+
		mapLine("b", mapNow, 1, 1, 0, 0, tool("t2", "Bash", `{"command":"curl -H senha123"}`))+
		`{"type":"ai-title","aiTitle":"Mapa dos agentes"}`+"\n")
	f := newAmapFile(p, true)
	mapStep(t, f, false)
	var got []string
	for _, a := range f.acts {
		got = append(got, a.Text)
	}
	if fmt.Sprint(got) != "[Recebeu um pedido Editando mapa.go Rodando um comando]" || f.pending != "t2" || f.title.Title != "Mapa dos agentes" {
		t.Fatalf("%q %q %+v", got, f.pending, f.title)
	}
	if b, _ := json.Marshal(f.acts); bytes.Contains(b, []byte("senha")) || bytes.Contains(b, []byte("segredo")) {
		t.Fatalf("texto vazou: %s", b)
	}
	mapAppend(t, p, strings.Replace(mapLine("c", mapNow, 1, 1, 0, 0, ""), `"stop_reason":null`, `"stop_reason":"end_turn"`, 1))
	mapStep(t, f, false)
	if last := f.acts[len(f.acts)-1]; last.Kind != "fim" || f.pending != "" {
		t.Fatalf("%+v", last)
	}
	for name, want := range map[string]string{"Read": "Lendo a.txt", "Grep": "Procurando nos arquivos", "mcp__beth-ponte__ponte_enviar": "Mandando mensagem a outro agente", "mcp__altium__x": "Usando altium", "Qualquer": "Usando a ferramenta Qualquer"} {
		if got := amapToolText(name, "/x/a.txt"); got != want {
			t.Fatalf("%s: %s", name, got)
		}
	}
}

type mapWorld struct {
	s       *amapStore
	home    string
	globs   int
	running []string
}

func newMapWorld(t testing.TB) *mapWorld {
	w := &mapWorld{home: t.TempDir()}
	w.s = newAmapStore()
	w.s.home = func() string { return w.home }
	w.s.glob = func(p string) []string { w.globs++; return globFiles(p) }
	w.s.running = func(time.Time) []string { return w.running }
	w.s.now = func() time.Time { return mapNow }
	return w
}

func (w *mapWorld) file(sid string) string {
	return filepath.Join(w.home, ".claude", "projects", "C--p", sid+".jsonl")
}

func TestMapaMembroComAnterioresESubagentes(t *testing.T) {
	w := newMapWorld(t)
	mapAppend(t, w.file(rqSID(0)), mapLine("a", mapNow, 1, 0, 0, 0, ""))
	// a conversa anterior tem uma resposta copiada da atual: conta uma vez
	mapAppend(t, w.file(rqSID(1)), mapLine("a", mapNow, 1, 0, 0, 0, "")+mapLine("p", mapNow, 1, 0, 0, 0, "")+mapLine("ontem", mapNow.AddDate(0, 0, -1), 1, 0, 0, 0, ""))
	mapAppend(t, filepath.Join(w.home, ".claude", "projects", "C--p", rqSID(0), "subagents", "agent-1.jsonl"), mapLine("s", mapNow, 1, 0, 0, 0, ""))
	mapAppend(t, w.file(rqSID(5)), mapLine("p", mapNow, 1, 0, 0, 0, "")+mapLine("z", mapNow, 1, 0, 0, 0, ""))
	wants := []amapWant{
		{ID: "m", Side: "windows", Sessions: []string{rqSID(0), rqSID(1), rqSID(9)}, All: true},
		{ID: "n", Side: "windows", Sessions: []string{rqSID(5)}},
		{ID: "x", Side: "windows", Sessions: []string{rqSID(7)}},
	}
	snap := w.s.refresh("g", wants)
	m := snap.Members["m"]
	if m.State != amapOK || m.Today == nil || m.Today.Requests != 3 || m.All == nil || m.All.Requests != 4 || m.Missing != 1 || m.Subagents != 1 {
		t.Fatalf("%+v %+v %+v", m, m.Today, m.All)
	}
	if n := snap.Members["n"]; n.Today == nil || n.Today.Requests != 2 || n.All != nil {
		t.Fatalf("%+v", n)
	}
	// sem arquivo: sem dados, nunca zero; e não procura de novo a cada volta
	if x := snap.Members["x"]; x.State != amapNoFile || x.Today != nil {
		t.Fatalf("%+v", x)
	}
	if !snap.Ready || snap.Today.Requests != 4 || snap.NoData != 1 { // "p" é a mesma resposta nos dois
		t.Fatalf("grupo: %+v %+v", snap, snap.Today)
	}
	n := w.globs
	w.s.refresh("g", wants)
	if w.globs != n {
		t.Fatal("procurou os arquivos de novo")
	}
}

func TestMapaNaoTocaWSLParado(t *testing.T) {
	w := newMapWorld(t)
	want := []amapWant{{ID: "m", Side: "wsl", Distro: "Debian", Sessions: []string{rqSID(0)}}}
	w.running = []string{"Ubuntu"}
	if m := w.s.refresh("g", want).Members["m"]; m.State != amapWSLDown || w.globs != 0 {
		t.Fatalf("%+v globs=%d", m, w.globs)
	}
	// já lido uma vez e a distro parou: nem Stat no caminho de rede
	w.running = []string{"Debian"}
	w.s.glob = func(p string) []string {
		if !strings.Contains(p, "Debian") {
			t.Fatalf("outra distro: %s", p)
		}
		return []string{w.file(rqSID(0))}
	}
	mapAppend(t, w.file(rqSID(0)), mapLine("a", mapNow, 1, 0, 0, 0, ""))
	if m := w.s.refresh("g", want).Members["m"]; m.Today == nil || m.Today.Requests != 1 {
		t.Fatalf("%+v", m)
	}
	w.running = nil
	stats := 0
	w.s.stat = func(p string) (os.FileInfo, error) { stats++; return os.Stat(p) }
	if m := w.s.refresh("g", want).Members["m"]; m.State != amapWSLDown || stats != 0 || m.Today == nil {
		t.Fatalf("%+v stats=%d", m, stats)
	}
}

func TestMapaSoltaAMemoria(t *testing.T) {
	w := newMapWorld(t)
	w.s.idle = 30 * time.Millisecond
	mapAppend(t, w.file(rqSID(0)), mapLine("a", mapNow, 1, 0, 0, 0, ""))
	w.s.refresh("g", []amapWant{{ID: "m", Side: "windows", Sessions: []string{rqSID(0)}}})
	for i := 0; ; i++ {
		w.s.work.Lock()
		n := len(w.s.files)
		w.s.work.Unlock()
		if n == 0 {
			return
		}
		if i > 200 {
			t.Fatal("a memória ficou")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMapaMensagens(t *testing.T) {
	who := map[string]string{"cc-A": "a", "cc-B": "b", "cc-C": "c"}
	now := mapNow.UnixMilli()
	var ms []ponteHistMsg
	add := func(from, to, state, text string, ago time.Duration) {
		ms = append(ms, ponteHistMsg{ID: int64(len(ms) + 1), FromID: from, ToID: to, State: state, Text: text, At: now - ago.Milliseconds()})
	}
	add("cc-A", "cc-B", "lida", "velha?", 8*24*time.Hour)
	add("cc-A", "cc-B", "lida", "Consegue hoje?", time.Hour)
	add("cc-B", "cc-A", "lida", "Sim.", time.Hour)
	add("cc-A", "cc-B", "lida", "Ótimo, sigo.", time.Hour)
	add("cc-C", "cc-A", "lida", "Posso enviar? Está pronto.", time.Hour)
	add("cc-A", "cc-C", "apagada", "", time.Hour)
	add("cc-A", "cc-Z", "lida", "fora do grupo?", time.Hour)
	add("cc-B", "cc-C", "lida", "veja http://x/?a=1", time.Hour)
	links := amapLinks(ms, func(id string) string { return who[id] }, now)
	if got := fmt.Sprintf("%+v", links); got != "[{A:a B:b Count:3 Open:0} {A:a B:c Count:1 Open:1} {A:b B:c Count:1 Open:0}]" {
		t.Fatal(got)
	}
	talk := amapTalk(ms, func(id string) string { return who[id] }, now, "c", "a")
	if len(talk) != 1 || talk[0].From != "c" || talk[0].To != "a" || !talk[0].Open {
		t.Fatalf("%+v", talk)
	}
}

func TestMapaAPI(t *testing.T) {
	prev, prevMap, prevPonte := agentGroups.Load(), agentMap, ponte
	t.Cleanup(func() { agentGroups.Store(prev); agentMap, ponte = prevMap, prevPonte })
	w := newMapWorld(t)
	agentMap, ponte = w.s, newPonteHub()
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0), gm(1))
	agentGroups.Store(s)
	ms := s.Snapshot().Groups[0].Members
	mapAppend(t, w.file(rqSID(0)), mapLine("a", mapNow, 1, 2, 3, 4, ""))
	if err := ponte.openHist(filepath.Join(t.TempDir(), ponteHistName), nil); err != nil {
		t.Fatal(err)
	}
	ponte.hist.m[1] = &ponteHistMsg{ID: 1, FromID: "cc-" + rqSID(0), ToID: "cc-" + rqSID(1), At: time.Now().UnixMilli(), State: "lida", Text: "TEXTO-DA-MENSAGEM?"}
	h := newHub(false)
	h.groups = newGroupOpener(context.Background(), s, groupOpenDeps{now: time.Now})
	srv := &server{hub: h}
	do := func(p, remote string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.serveAgentGroups(rec, httptest.NewRequest("GET", agentGroupsRoute+p, nil), remote)
		return rec
	}
	for _, p := range []string{"/mapa?grupo=" + g, "/mapa/conversa?grupo=" + g} {
		if do(p, "celular").Code != http.StatusForbidden {
			t.Fatal("remoto", p)
		}
		if path, _, _ := strings.Cut(p, "?"); !remoteBlocked(agentGroupsRoute+path, "GET") {
			t.Fatal("remoto aberto", p)
		}
	}
	b := do("/mapa?grupo="+g+"&agente="+ms[0].ID, "").Body.String()
	for _, want := range []string{`"requests":1`, `"input":1`, `"cache_read":3`, `"sem_arquivo"`, `"count":1`, `"open":1`, `"state":"fechado"`} {
		if !strings.Contains(b, want) {
			t.Fatalf("falta %s em %s", want, b)
		}
	}
	if strings.Contains(b, "TEXTO") || strings.Contains(b, rqSID(0)) {
		t.Fatalf("vazou: %s", b)
	}
	if b := do("/mapa/conversa?grupo="+g+"&a="+ms[1].ID+"&b="+ms[0].ID, "").Body.String(); !strings.Contains(b, "TEXTO-DA-MENSAGEM?") || strings.Contains(b, rqSID(0)) {
		t.Fatal(b)
	}
	if do("/mapa?grupo=nada", "").Code != http.StatusGone || do("/mapa/conversa?grupo="+g+"&a=x&b=y", "").Code != http.StatusGone {
		t.Fatal("desconhecido")
	}
}

// O agente aberto pela ponte aparece sob quem o abriu, sem números e sem contar como "sem dados".
func TestMapaEntrando(t *testing.T) {
	prev, prevMap, prevPonte := agentGroups.Load(), agentMap, ponte
	t.Cleanup(func() { agentGroups.Store(prev); agentMap, ponte = prevMap, prevPonte })
	w := newMapWorld(t)
	agentMap, ponte = w.s, newPonteHub()
	s := testGroupStore(t)
	g := mustGroup(t, s, "G", gm(0))
	agentGroups.Store(s)
	mapAppend(t, w.file(rqSID(0)), mapLine("a", mapNow, 1, 2, 3, 4, ""))
	opener := s.Snapshot().Groups[0].Members[0].ID
	if err := s.mutate(func(d *agentGroupsData) error {
		d.Groups[0].Pending = []groupPending{
			{ID: "n1", Opener: opener, Member: groupMember{Name: "Novo", Side: "windows", Pane: 7, Host: settings.hostID()}},
			{ID: "n2", Opener: opener, Member: groupMember{Pane: 9, Host: "outro@1"}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h := newHub(false)
	h.groups = newGroupOpener(context.Background(), s, groupOpenDeps{now: time.Now})
	rec := httptest.NewRecorder()
	(&server{hub: h}).serveAgentGroups(rec, httptest.NewRequest("GET", agentGroupsRoute+"/mapa?grupo="+g+"&agente=n1", nil), "")
	var d struct {
		Agents []amapAgentView `json:"agents"`
		NoData int             `json:"no_data"`
		Today  *cstTokens      `json:"today"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Agents) != 3 || d.NoData != 0 || d.Today == nil {
		t.Fatalf("%s", rec.Body)
	}
	a, b := d.Agents[1], d.Agents[2]
	if a.State != "entrando" || a.Coordinator != opener || a.Pane != 7 || a.Use.Today != nil || a.Use.State != "entrando" {
		t.Fatalf("%+v", a)
	}
	if b.Name != "Agente novo" || b.Pane != -1 { // o terminal de outro host não é mais o dele
		t.Fatalf("%+v", b)
	}
	v := h.groupsView(time.Now(), false)["groups"].([]groupView)[0]
	if len(v.Members) != 1 || len(v.Pending) != 2 {
		t.Fatalf("%+v", v)
	}
}

// Custo com um arquivo grande: MAPA_GRANDE=<MB> go test -run TestMapaCustoGrande -v
func TestMapaCustoGrande(t *testing.T) {
	var mb int64
	if _, err := fmt.Sscan(os.Getenv("MAPA_GRANDE"), &mb); err != nil {
		t.Skip("só medição")
	}
	w := newMapWorld(t)
	p := w.file(rqSID(0))
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	res := mapUser("r", mapNow, strings.Repeat("saída de comando ", 1500)) // ~25 KB, como um resultado comum
	size, n := int64(0), 0
	for ; size < mb<<20; n++ {
		at := mapNow.Add(-time.Duration(mb<<20-size) * time.Second / 2000)
		k, _ := f.WriteString(res + mapLine(fmt.Sprint(n), at, 10, 200, 90000, 1000, `{"type":"text","text":"`+strings.Repeat("a", 2000)+`"}`))
		size += int64(k)
	}
	f.Close()
	run := func(what string, all bool) {
		start, peak := time.Now(), uint64(0)
		for i := 1; ; i++ {
			m := w.s.refresh("g", []amapWant{{ID: "m", Side: "windows", Sessions: []string{rqSID(0)}, All: all}}).Members["m"]
			peak = max(peak, mapHeap())
			if m.Today != nil && (!all || m.All != nil) {
				t.Logf("%s: %v em %d voltas, memória Go em uso %d MB, lido no total %d MB, %+v", what, time.Since(start).Round(time.Microsecond), i, peak>>20, w.s.files[p].read>>20, m.Today)
				return
			}
		}
	}
	t.Logf("arquivo de %d MB, %d respostas", size>>20, n)
	run("hoje, primeira vez", false)
	run("sem mudança", false)
	for i := range 3 {
		mapAppend(t, p, mapLine(fmt.Sprint("novo", i), mapNow, 1, 1, 1, 1, ""))
		// abrir logo depois de uma gravação espera o antivírus: medido à parte
		start := time.Now()
		if h, err := os.Open(p); err == nil {
			h.Close()
		}
		t.Logf("só abrir o arquivo recém-gravado: %v", time.Since(start).Round(time.Microsecond))
		run("cresceu uma linha", false)
	}
	run("conversa inteira", true)
	run("conversa inteira, sem mudança", true)
}

func mapHeap() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse
}
