package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- matcher (dobra, palavra inteira, regex) ---------------------------------------

func matchCount(t *testing.T, req sessSearchReq, text string) int {
	t.Helper()
	m, err := newMatcher(req)
	if err != nil {
		t.Fatalf("newMatcher: %v", err)
	}
	ft := foldText(text, req.Fold)
	return len(m.find(ft, 100))
}

func TestMatcherFoldAccentCase(t *testing.T) {
	// "acao" casa "Ação" e "ação" com a dobra ligada; nada sem a dobra.
	if n := matchCount(t, sessSearchReq{Term: "acao", Fold: true}, "A Ação e a ação"); n != 2 {
		t.Fatalf("com dobra esperava 2, veio %d", n)
	}
	if n := matchCount(t, sessSearchReq{Term: "acao", Fold: false}, "A Ação e a ação"); n != 0 {
		t.Fatalf("sem dobra esperava 0, veio %d", n)
	}
	// maiúscula: "libblas" casa "LibBlas" com a dobra
	if n := matchCount(t, sessSearchReq{Term: "libblas", Fold: true}, "usar LibBlas aqui"); n != 1 {
		t.Fatalf("esperava 1, veio %d", n)
	}
}

func TestMatcherWholeWord(t *testing.T) {
	if n := matchCount(t, sessSearchReq{Term: "lib", Fold: true, Word: true}, "a lib e a libblas"); n != 1 {
		t.Fatalf("palavra inteira: esperava 1 (só 'lib'), veio %d", n)
	}
	if n := matchCount(t, sessSearchReq{Term: "lib", Fold: true}, "a lib e a libblas"); n != 2 {
		t.Fatalf("sem palavra inteira: esperava 2, veio %d", n)
	}
}

func TestMatcherRegex(t *testing.T) {
	if n := matchCount(t, sessSearchReq{Term: `lib\w+`, Fold: true, Regex: true}, "libnt_runtime e libblas"); n != 2 {
		t.Fatalf("regex: esperava 2, veio %d", n)
	}
	if _, err := newMatcher(sessSearchReq{Term: `lib(`, Regex: true}); err == nil {
		t.Fatalf("regex inválida devia dar erro")
	}
}

func TestSnippetKeepsOriginalAccents(t *testing.T) {
	m, _ := newMatcher(sessSearchReq{Term: "acao", Fold: true})
	text := "antes da ação depois"
	ft := foldText(text, true)
	locs := m.find(ft, 1)
	if len(locs) != 1 {
		t.Fatalf("esperava 1 faixa, veio %d", len(locs))
	}
	snip := snippetAround(ft, locs[0][0], locs[0][1])
	if !contains(snip, "ação") {
		t.Fatalf("o trecho devia conter o original 'ação', veio %q", snip)
	}
}

func contains(s, sub string) bool { return len(s) >= len(sub) && (indexOf(s, sub) >= 0) }
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ---- busca ponta a ponta com fixtures ----------------------------------------------

type fixture struct {
	dir      string
	records  []agentRecord
	stateDir string
}

// layout de perfil: <home>/<profile>/projects/<folder>/<sid>.jsonl (+ memory, CLAUDE.md).
func (f *fixture) writeSession(t *testing.T, profile, folder, sid, jsonl string) {
	t.Helper()
	proj := filepath.Join(f.dir, profile, "projects", folder)
	writeFile(t, filepath.Join(proj, sid+".jsonl"), jsonl)
	writeFile(t, filepath.Join(proj, "memory", "MEMORY.md"), "memória: o projeto usa libnt_runtime no boot.\n")
	writeFile(t, filepath.Join(f.dir, profile, "CLAUDE.md"), "instruções globais: responder em pt-BR.\n")
}

func (f *fixture) deps() sessSearchDeps {
	home := f.dir
	return sessSearchDeps{
		records:   func() []agentRecord { return f.records },
		livePanes: nil, // aceita todos
		paths: chatPathDeps{
			home:           func() string { return home },
			runningDistros: func() []string { return nil },
			glob:           globFiles,
		},
		stateDirs: func(agentRecord, string) []string {
			if f.stateDir == "" {
				return nil
			}
			return []string{f.stateDir}
		},
		now:      time.Now,
		deadline: 5 * time.Second,
	}
}

const convUser = `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00Z","message":{"role":"user","content":"instalar a libnt_runtime e configurar a ação de boot"}}`
const convAsst = `{"type":"assistant","uuid":"a1","parentUuid":"u1","timestamp":"2026-12-20T10:00:05Z","message":{"id":"m1","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"vou linkar a libnt_runtime"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"cc -o app -lnt_runtime"}}]}}`

func TestSearchConversaRolesAndDate(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	f.writeSession(t, ".claude", "proj-a", "11111111-aaaa-bbbb-cccc-000000000001", convUser+"\n"+convAsst+"\n")
	f.records = []agentRecord{{Agent: "claude", SessionID: "11111111-aaaa-bbbb-cccc-000000000001", Pane: 5, Side: "windows", Cwd: "C:/work/proj", At: 100}}

	res, err := searchSessions(f.deps(), sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Conversa: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Groups) != 1 {
		t.Fatalf("esperava 1 grupo, veio %d", len(res.Groups))
	}
	g := res.Groups[0]
	if g.Pane != 5 || g.Count < 2 {
		t.Fatalf("pane/count inesperados: %+v", g)
	}
	var sawPessoa, sawAgente bool
	for _, h := range g.Hits {
		if h.Role == sessRolePessoa {
			sawPessoa = true
		}
		if h.Role == sessRoleAgente {
			sawAgente = true
		}
		if h.Date != "2026-12-20" {
			t.Fatalf("data inesperada: %q", h.Date)
		}
	}
	if !sawPessoa || !sawAgente {
		t.Fatalf("faltou papel pessoa/agente: %+v", g.Hits)
	}
}

func TestSearchAccentInConversa(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	f.writeSession(t, ".claude", "proj-a", "22222222-aaaa-bbbb-cccc-000000000002", convUser+"\n")
	f.records = []agentRecord{{SessionID: "22222222-aaaa-bbbb-cccc-000000000002", Pane: 1, Side: "windows", At: 1}}
	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "acao", Fold: true, Scopes: sessScopes{Conversa: true}})
	if len(res.Groups) != 1 || res.Groups[0].Count < 1 {
		t.Fatalf("acento+dobra devia casar 'ação': %+v", res.Groups)
	}
}

func TestSearchScopesMemoriaInstrucoes(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	f.writeSession(t, ".claude", "proj-a", "33333333-aaaa-bbbb-cccc-000000000003", convUser+"\n")
	cwd := filepath.Join(f.dir, "cwd")
	writeFile(t, filepath.Join(cwd, "AGENTS.md"), "AGENTS: libnt_runtime é obrigatório.\n")
	f.records = []agentRecord{{SessionID: "33333333-aaaa-bbbb-cccc-000000000003", Pane: 2, Side: "windows", Cwd: cwd, At: 1}}

	// só memória
	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Memoria: true}})
	if len(res.Groups) != 1 {
		t.Fatalf("memória: esperava 1 grupo, veio %+v", res.Groups)
	}
	if res.Groups[0].Hits[0].Role != sessRoleMemoria {
		t.Fatalf("papel memória esperado, veio %q", res.Groups[0].Hits[0].Role)
	}
	// só instruções (CLAUDE.md do perfil + AGENTS.md do cwd)
	res, _ = searchSessions(f.deps(), sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Instrucoes: true}})
	if len(res.Groups) != 1 || res.Groups[0].Count < 1 {
		t.Fatalf("instruções: %+v", res.Groups)
	}
	foundAgents := false
	for _, h := range res.Groups[0].Hits {
		if h.File == "AGENTS.md" {
			foundAgents = true
		}
	}
	if !foundAgents {
		t.Fatalf("devia achar no AGENTS.md do cwd: %+v", res.Groups[0].Hits)
	}
}

// (a) sessão aberta cujo .jsonl não existe mais, mas há estado salvo ligado a ela.
func TestSearchMissingTranscriptButState(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	f.stateDir = filepath.Join(f.dir, "estado")
	sid := "44444444-aaaa-bbbb-cccc-000000000004"
	writeFile(t, filepath.Join(f.stateDir, "resumo--NEUROTEC.md"), "sessao: "+sid+"\n\nresumo: compilar libnt_runtime.\n")
	f.records = []agentRecord{{SessionID: sid, Pane: 3, Side: "windows", At: 1}}

	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Conversa: true, Estado: true}})
	if len(res.Groups) != 1 {
		t.Fatalf("esperava 1 grupo, veio %+v", res.Groups)
	}
	g := res.Groups[0]
	if g.Note == "" || !contains(g.Note, "arquivado") {
		t.Fatalf("devia avisar transcrito ausente: %q", g.Note)
	}
	if g.Count < 1 || g.Hits[0].Role != sessRoleEstado {
		t.Fatalf("devia achar no estado salvo: %+v", g.Hits)
	}
}

// (b) dois panes com o mesmo session_id em perfis diferentes: dois grupos.
func TestSearchSameSessionDifferentProfiles(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	sid := "55555555-aaaa-bbbb-cccc-000000000005"
	f.writeSession(t, ".claude", "proj-a", sid, convUser+"\n")
	// perfil não-padrão precisa ser caminho de drive do Windows para claudeProfileDir aceitar
	profAbs := filepath.Join(f.dir, ".claude-silk")
	writeFile(t, filepath.Join(profAbs, "projects", "proj-a", sid+".jsonl"), convAsst+"\n")

	f.records = []agentRecord{
		{SessionID: sid, Pane: 10, Side: "windows", At: 1},
		{SessionID: sid, Pane: 11, Side: "windows", Profile: profAbs, At: 1},
	}
	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Conversa: true}})
	if len(res.Groups) != 2 {
		t.Fatalf("esperava 2 grupos (perfis diferentes), veio %d: %+v", len(res.Groups), res.Groups)
	}
	panes := map[int]bool{}
	for _, g := range res.Groups {
		panes[g.Pane] = true
	}
	if !panes[10] || !panes[11] {
		t.Fatalf("faltou um dos panes: %+v", panes)
	}
}

func TestSearchLivePanesFilter(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	sid := "66666666-aaaa-bbbb-cccc-000000000006"
	f.writeSession(t, ".claude", "proj-a", sid, convUser+"\n")
	f.records = []agentRecord{{SessionID: sid, Pane: 7, Side: "windows", At: 1}}
	d := f.deps()
	d.livePanes = func() map[int]bool { return map[int]bool{99: true} } // o pane 7 não está vivo
	res, _ := searchSessions(d, sessSearchReq{Term: "libnt_runtime", Fold: true, Scopes: sessScopes{Conversa: true}})
	if len(res.Groups) != 0 {
		t.Fatalf("terminal não vivo não devia aparecer: %+v", res.Groups)
	}
}

func TestSearchEmptyTermAndNoScope(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	if _, err := searchSessions(f.deps(), sessSearchReq{Term: "x", Fold: true}); err == nil {
		t.Fatalf("sem escopo devia dar erro")
	}
	if _, err := searchSessions(f.deps(), sessSearchReq{Term: "   ", Scopes: sessScopes{Conversa: true}}); err == nil {
		t.Fatalf("termo vazio devia dar erro")
	}
}

func TestSearchNotFound(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	f.writeSession(t, ".claude", "proj-a", "77777777-aaaa-bbbb-cccc-000000000007", convUser+"\n")
	f.records = []agentRecord{{SessionID: "77777777-aaaa-bbbb-cccc-000000000007", Pane: 1, Side: "windows", At: 1}}
	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "libblas", Fold: true, Scopes: sessScopes{Conversa: true, Memoria: true, Instrucoes: true}})
	if len(res.Groups) != 0 {
		t.Fatalf("libblas não devia aparecer em nenhuma sessão: %+v", res.Groups)
	}
	if res.Panes != 1 {
		t.Fatalf("devia ter considerado 1 terminal, veio %d", res.Panes)
	}
}

// 2026-12-28: sem resultado, "groups" (e "hits" de um terminal só com aviso) saíam null no
// JSON e derrubavam a tela inteira do Studio. Lista vazia tem de sair [].
func TestSearchJSONNuncaTemListaNula(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	req := sessSearchReq{Term: "nada_disto", Fold: true, Scopes: sessScopes{Conversa: true}}
	for _, recs := range [][]agentRecord{nil, {{SessionID: "88888888-aaaa-bbbb-cccc-000000000008", Pane: 1, Side: "windows", At: 1}}} {
		f.records = recs
		res, err := searchSessions(f.deps(), req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		if strings.Contains(string(b), "null") {
			t.Fatalf("lista nula na resposta: %s", b)
		}
	}
}

// O filtro sobre a linha crua (antes de decodificar o JSON) nunca pode esconder o que a busca acharia.
func TestSearchFiltroDaLinhaCrua(t *testing.T) {
	line := func(text string) string {
		return `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00Z","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	for _, c := range []struct {
		term, raw string
		fold      bool
	}{
		{"acao", `uma A\u00e7\u00c3o aqui`, true},
		{"ação", `uma AÇÃO aqui`, true},
		{"acao", "uma ac\u0327a\u0303o aqui", true},
		{"foo", `antes\nfoo\tdepois`, true},
		{`c:\temp`, `em C:\\Temp\\x`, true},
		{"diz \"oi\"", `ele diz \"Oi\" e sai`, true},
		{"ação", `uma A\u00c7\u00c3O aqui`, false},
		{"😀", `um \ud83d\ude00 aqui`, true},
		{"...", `fim...`, true},
	} {
		f := &fixture{dir: t.TempDir()}
		sid := "99999999-aaaa-bbbb-cccc-000000000009"
		f.writeSession(t, ".claude", "proj-a", sid, line("nada")+line(c.raw))
		f.records = []agentRecord{{SessionID: sid, Pane: 1, Side: "windows", At: 1}}
		res, _ := searchSessions(f.deps(), sessSearchReq{Term: c.term, Fold: c.fold, Scopes: sessScopes{Conversa: true}})
		if len(res.Groups) != 1 || res.Groups[0].Count != 1 || res.Scanned != 1 {
			t.Errorf("%q em %q: %+v", c.term, c.raw, res)
		}
	}
}

// "arquivos" conta os lidos, e não só os que tinham o termo.
func TestSearchContaArquivosLidos(t *testing.T) {
	f := &fixture{dir: t.TempDir()}
	sid := "aaaaaaaa-aaaa-bbbb-cccc-00000000000a"
	f.writeSession(t, ".claude", "proj-a", sid, convUser+"\n")
	f.records = []agentRecord{{SessionID: sid, Pane: 1, Side: "windows", At: 1}}
	res, _ := searchSessions(f.deps(), sessSearchReq{Term: "nada_disto", Fold: true, Scopes: sessScopes{Conversa: true, Memoria: true}})
	if res.Scanned != 2 {
		t.Fatalf("lidos = %d, esperava 2 (conversa e memória)", res.Scanned)
	}
}
