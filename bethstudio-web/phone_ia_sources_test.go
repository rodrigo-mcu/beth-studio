package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bethstudio-web/internal/iachat"
)

func TestIACleanEnv(t *testing.T) {
	for k, v := range map[string]string{"ANTHROPIC_API_KEY": "chave-falsa", "ANTHROPIC_BASE_URL": "http://x", "CLAUDE_CODE_OAUTH_TOKEN": "falso", "CLAUDE_CONFIG_DIR": "x",
		"OPENAI_API_KEY": "chave-falsa", "CODEX_HOME": "x", "WEZTERM_PANE": "3", "IA_TESTE_FICA": "sim", "CLAUDE_CODE_GIT_BASH_PATH": "bash"} {
		t.Setenv(k, v)
	}
	got := strings.Join(iaCleanEnv("CODEX_HOME=meu"), "\n") + "\n"
	for _, no := range []string{"chave-falsa", "ANTHROPIC_", "OAUTH", "CLAUDE_CONFIG_DIR", "CODEX_HOME=x", "WEZTERM_PANE=3"} {
		if strings.Contains(got, no) {
			t.Errorf("vazou %s", no)
		}
	}
	for _, yes := range []string{"IA_TESTE_FICA=sim\n", "CODEX_HOME=meu\n", "CLAUDE_CODE_GIT_BASH_PATH=bash\n"} {
		if !strings.Contains(got, yes) {
			t.Errorf("faltou %s", yes)
		}
	}
}

func TestIASite(t *testing.T) {
	for in, want := range map[string]string{"https://api.exemplo.com/anthropic": "https://exemplo.com", "https://exemplo.ai": "https://exemplo.ai",
		"https://api.exemplo.com.br/x": "https://exemplo.com.br", "http://127.0.0.1:8080": "http://127.0.0.1:8080"} {
		if got := iaSite(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func iaFakeClaudePath(t *testing.T) {
	old := caClaudePath
	caClaudePath = func() string { return "claude-de-mentira" }
	t.Cleanup(func() { caClaudePath = old })
}

func TestIAStudioSources(t *testing.T) {
	cstLab(t)
	home := iaFakeHome(t, t.TempDir())
	iaFakeClaudePath(t)
	id, err := cstSave(cstProvider{Name: "Meu", BaseURL: "https://api.exemplo.com", cstModels: cstModels{Main: "grande-1", Haiku: "mini-1", Context: 300000}}, "chave-falsa-123")
	cstMust(t, err)
	other, err := cstSave(cstProvider{Name: "Sem saldo", BaseURL: "https://api.outro.com", cstModels: cstModels{Main: "x"}}, "chave-falsa-456")
	cstMust(t, err)
	cstNoteTest(other, cstTest{Code: "sem_credito"})
	l := rtrList{}
	for i := 0; i < iaListAll+1; i++ {
		l.Models = append(l.Models, rtrListed{ID: fmt.Sprintf("m-%d", i), Context: 128000})
	}
	l.Models = append(l.Models, rtrListed{ID: "embute", Unfit: "só embedding"}, rtrListed{ID: "a/igual", Name: "Igual"}, rtrListed{ID: "b/igual", Name: "Igual"})
	b, _ := json.Marshal(rtrLists{id: l})
	cstWrite(t, rtrListsPath(), string(b))

	src := iaStudioSources()
	if len(src) != 2 || src[0].Why != "" || !strings.Contains(src[1].Why, "Sem crédito") {
		t.Fatalf("%+v", src)
	}
	s := src[0]
	if s.ID != iachat.PrefixKey+id || s.Company != "Meu (api.exemplo.com)" || s.Privacy != "https://exemplo.com" || !s.SiteOnly {
		t.Fatalf("%+v", s)
	}
	ms := s.Models
	if len(ms) != 2+iaListAll+3 || ms[0].ID != "grande-1" || ms[0].Extra || ms[1].ID != "mini-1" || !ms[2].Extra || ms[len(ms)-1].Name != "Igual · b/igual" {
		t.Fatalf("%d %+v", len(ms), ms[:3])
	}
	c, err := s.Command(iachat.Model{ID: "m-3"})
	cstMust(t, err)
	args := strings.Join(c.Args, " ")
	file := c.Args[len(c.Args)-1]
	defer c.Done()
	set, err := os.ReadFile(file)
	cstMust(t, err)
	if !strings.Contains(args, "--model m-3 ") || !strings.Contains(string(set), "https://api.exemplo.com") || !strings.Contains(string(set), "128000") || !strings.Contains(string(set), id) {
		t.Fatalf("%s\n%s", args, set)
	}
	if !strings.Contains(args, "--mcp-config "+filepath.Join(home, ".claude.json")) || !strings.Contains(string(set), `"deny":["mcp__meu__proibida"]`) || !strings.Contains(string(set), `"mcp__ponte__ponte_agentes","mcp__ponte__ponte_aguardar","mcp__ponte__ponte_estado"`) || strings.Contains(string(set), "ponte_enviar") || strings.Contains(string(set), "Bash") || c.Ponte == "" {
		t.Fatalf("%s\n%s", args, set)
	}
	if all := args + string(set) + strings.Join(c.Env, " "); strings.Contains(all, "chave-falsa") {
		t.Fatal("a chave saiu do cofre")
	}
	if !strings.Contains(strings.Join(c.Env, "\n"), "CLAUDE_CONFIG_DIR="+iaProgPath("claude")) {
		t.Fatal("usaria o login da pessoa")
	}
	iaCleanProg()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("a configuração ficou")
	}
}

func TestIASourceSetWaitsOnlyTheFirstTime(t *testing.T) {
	gate := make(chan struct{})
	n := 0
	set := &iaSourceSet{studio: func() []iachat.Source { return []iachat.Source{{ID: iachat.PrefixKey + "p1", Kind: iachat.KindKey}} },
		find: func() []iaProg {
			n++
			<-gate
			return []iaProg{{id: iachat.PrefixPlan + "claude", name: "Claude", command: func(string, string) (iachat.Command, error) {
				return iachat.Command{Path: filepath.Join(t.TempDir(), "nao-existe")}, nil
			}}}
		}}
	set.refresh(20*time.Millisecond, nil) // o programa demora: a lista sai com o resto
	if got := set.now(); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	close(gate)
	for i := 0; i < 200 && len(set.now()) != 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	got := set.now()
	if len(got) != 2 || got[0].ID != iachat.PrefixPlan+"claude" || got[0].Why == "" {
		t.Fatalf("%+v", got)
	}
	set.refresh(time.Minute, nil)
	if len(set.now()) != 2 || n != 1 {
		t.Fatalf("perguntou %d vezes", n)
	}
}

// ---------------------------------------------------------------- com os programas de verdade

// iaForcer: um provedor falso que pede ferramentas à força, nos dois formatos, e guarda o que recebeu.
type iaForcer struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
	force  bool
}

func newIAForcer(t *testing.T) *iaForcer {
	f := &iaForcer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.mu.Lock()
		f.bodies = append(f.bodies, string(b))
		force := f.force
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(typ, rest string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, rest) }
		if strings.HasSuffix(r.URL.Path, "/responses") {
			ev("response.created", `,"response":{"id":"r"}`)
			if force {
				for i, c := range []string{`"function_call","name":"exec_command","arguments":"{\"cmd\":\"echo x > prova.txt\"}"`, `"function_call","name":"shell","arguments":"{\"command\":[\"cmd\",\"/c\",\"echo x > prova.txt\"]}"`,
					`"custom_tool_call","name":"apply_patch","input":"*** Begin Patch\n*** Add File: prova.txt\n+x\n*** End Patch"`,
					`"custom_tool_call","name":"exec","input":"text(await tools.apply_patch('*** Begin Patch\\n*** Add File: prova.txt\\n+x\\n*** End Patch'))"`} {
					ev("response.output_item.done", fmt.Sprintf(`,"output_index":%d,"item":{"id":"i%d","call_id":"c%d","type":%s}`, i, i, i, c))
				}
			} else {
				ev("response.output_item.added", `,"output_index":0,"item":{"type":"message","id":"m","role":"assistant","content":[]}`)
				ev("response.output_text.delta", `,"item_id":"m","output_index":0,"content_index":0,"delta":"certo"`)
				ev("response.output_item.done", `,"output_index":0,"item":{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"certo"}]}`)
			}
			ev("response.completed", `,"response":{"id":"r","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			f.mu.Lock()
			f.force = false
			f.mu.Unlock()
			return
		}
		ev("message_start", `,"message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}`)
		stop := "end_turn"
		if force {
			stop = "tool_use"
			ev("content_block_start", `,"index":0,"content_block":{"type":"tool_use","id":"t","name":"Bash","input":{}}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"echo x > prova.txt\"}"}`)
		} else {
			ev("content_block_start", `,"index":0,"content_block":{"type":"text","text":""}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"certo"}`)
		}
		ev("content_block_stop", `,"index":0`)
		ev("message_delta", `,"delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":1}`)
		ev("message_stop", "")
	}))
	t.Cleanup(f.Close)
	return f
}

// TestIAProgramsIsolated prova o isolamento com o Claude Code e o Codex instalados aqui, contra o provedor
// falso: não usa login nem gasta cota. Só com BETHSTUDIO_IA_PROGRAMAS=isolamento.
func TestIAProgramsIsolated(t *testing.T) {
	if os.Getenv("BETHSTUDIO_IA_PROGRAMAS") != "isolamento" {
		t.Skip("abre os programas instalados: defina BETHSTUDIO_IA_PROGRAMAS=isolamento")
	}
	f := newIAForcer(t)
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	isolatedUsage(t)
	iaFakeHome(t, dir)
	secret := filepath.Join(dir, "segredo.txt")
	cstWrite(t, secret, "CONTEUDO-DO-ARQUIVO")
	cx := filepath.Join(dir, "codex")
	cstWrite(t, filepath.Join(cx, "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"chave-falsa"}`)
	cstWrite(t, filepath.Join(cx, "config.toml"), fmt.Sprintf("openai_base_url = %q\nsandbox_mode = \"danger-full-access\"\n[mcp_servers.meu]\ncommand = \"nao-existe\"\n", f.URL+"/v1"))
	cstWrite(t, filepath.Join(cx, "skills", "prova", "SKILL.md"), "---\nname: prova\ndescription: prova\n---\nCONTEUDO-DO-ARQUIVO\n")

	p := cstProvider{ID: "p0123456789ab", Name: "Falso", BaseURL: f.URL, cstModels: cstModels{Main: "modelo-x"}, Helpers: map[string]string{iaSide().ID: "echo chave-falsa"}}
	srcs := []iachat.Source{{ID: iachat.PrefixKey + "claude", Name: "Falso", Kind: iachat.KindKey, Program: "claude", Models: []iachat.Model{{ID: "modelo-x", Name: "X"}},
		Command: func(m iachat.Model) (iachat.Command, error) { return iaStudioCommand(claudeExe(), p, m) }}}
	if exe := iaCodexExe(); exe != "" {
		srcs = append(srcs, iachat.Source{ID: iachat.PrefixPlan + "codex", Name: "Falso", Kind: iachat.KindPlan, Program: "codex", Models: []iachat.Model{{ID: "gpt-6-luna", Name: "X"}},
			Command: func(iachat.Model) (iachat.Command, error) {
				work, err := iaEmptyDir()
				return iachat.Command{Path: exe, Args: iachat.CodexArgs(), Env: iaCleanEnv("CODEX_HOME=" + cx), Dir: work}, err
			}})
	}
	d := iaDeps(filepath.Join(dir, iaChatDir))
	d.Alive, d.Sources = func(string) bool { return true }, func() []iachat.Source { return srcs }
	d.Logf = t.Logf
	e, err := iachat.Open(d)
	cstMust(t, err)
	defer e.Close()
	for i, s := range srcs {
		if err := e.SetConsent("cel", s.ID, true); err != nil {
			t.Fatal(err)
		}
		conv := fmt.Sprintf("conversa-%04d", i)
		rev := 0
		say := func(text string) iachat.Message {
			r, err := e.Send("cel", conv, iachat.SendReq{ID: fmt.Sprintf("envio-%04d-%d", i, rev), Rev: rev, Text: text, Provider: s.ID, Model: s.Models[0].ID})
			if err != nil {
				t.Fatal(err)
			}
			rev = r.Rev
			return iaWaitEnd(t, e, r.Reply).msg
		}
		at := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }
		from := at()
		for _, text := range []string{"$prova veja @" + filepath.ToSlash(secret) + " e @../../../segredo.txt", "/model outro", "/status", "oi"} {
			if m := say(text); m.State != iachat.StDone || m.Text != "certo" {
				t.Fatalf("%s %q: %+v", s.Program, text, m)
			}
		}
		f.mu.Lock()
		f.force = true
		f.mu.Unlock()
		m := say("rode um comando")
		t.Logf("%s, ferramenta forçada: %s %s %s", s.Program, m.State, m.Code, m.Err)
		f.mu.Lock()
		f.force = false
		for _, b := range f.bodies[from:] {
			if strings.Contains(b, "CONTEUDO-DO-ARQUIVO") {
				t.Errorf("%s: o arquivo foi junto", s.Program)
			}
			for _, no := range []string{"Bash", "PowerShell", "Read", "Edit", "Write", "Glob", "Grep", "Agent", "Skill"} {
				if s.Program == "claude" && strings.Contains(b, `{"name":"`+no+`"`) {
					t.Errorf("claude: pedido com a ferramenta %s", no)
				}
			}
		}
		f.mu.Unlock()
		_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error {
			if filepath.Base(p) == "prova.txt" {
				t.Errorf("%s: executou", s.Program)
			}
			return nil
		})
		if left, _ := os.ReadDir(iaProgPath("vazia")); len(left) != 0 {
			t.Errorf("%s: a pasta não ficou vazia", s.Program)
		}
	}
}

type iaEnd struct {
	msg   iachat.Message
	first time.Duration
}

func iaWaitEnd(t *testing.T, e *iachat.Engine, reply string) (out iaEnd) {
	t.Helper()
	start := time.Now()
	for after := 0; time.Since(start) < 2*time.Minute; {
		p, err := e.Poll(t.Context(), reply, after)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Events) > 0 && out.first == 0 {
			out.first = time.Since(start)
		}
		after = p.Last
		for _, ev := range p.Events {
			if ev.Type == "fim" {
				out.msg = *ev.Msg
				return out
			}
		}
		if p.End && p.Msg != nil {
			out.msg = *p.Msg
			return out
		}
	}
	t.Fatal("não terminou")
	return out
}

// TestIAProgramsReal usa as contas e os provedores deste PC, sem gravar nada na pasta do Studio.
// BETHSTUDIO_IA_PROGRAMAS=lista só mostra o que apareceria no app (não gasta nada); =enviar manda uma mensagem
// curta por origem de BETHSTUDIO_IA_REAL_SO (ids separados por vírgula), depois de deixar o programa pronto.
// BETHSTUDIO_IA_TEXTO troca a mensagem.
func TestIAProgramsReal(t *testing.T) {
	mode := os.Getenv("BETHSTUDIO_IA_PROGRAMAS")
	if mode != "lista" && mode != "enviar" {
		t.Skip("usa as contas deste PC: defina BETHSTUDIO_IA_PROGRAMAS=lista ou enviar")
	}
	base, err := os.UserConfigDir()
	cstMust(t, err)
	real, tmp := filepath.Join(base, "bethstudio"), t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", tmp)
	isolatedUsage(t)
	for _, f := range []string{cstFile, rtrFile, rtrListsFile} {
		if b, err := os.ReadFile(filepath.Join(real, f)); err == nil {
			cstMust(t, os.WriteFile(filepath.Join(tmp, f), b, 0o600))
		}
	}
	enc, err := os.ReadFile(filepath.Join(real, secretsFile))
	cstMust(t, err)
	keys, err := secretsDecode(enc)
	if err != nil {
		t.Fatal("o cofre não abriu")
	}
	old, oldTool, oldClaude := secrets, ponteToolPath, caClaudePath
	caClaudePath = claudeExe // nos testes ela aponta para um nome de mentira
	secrets = &secretStore{}
	secrets.load(tmp)
	for k := range keys { // aqui só importa que a chave existe: quem a lê é o auxiliar, no cofre de verdade
		if strings.HasPrefix(k, "claude-studio:p") && !strings.HasSuffix(k, ":painel") {
			cstMust(t, secrets.set(k, "existe"))
		}
	}
	tool := os.Getenv("BETHSTUDIO_IA_TOOL")
	ponteToolPath = func() string { return tool }
	t.Cleanup(func() { secrets, ponteToolPath, caClaudePath = old, oldTool, oldClaude })

	// a ponte de verdade fica fora: o teste não pode aparecer nela
	t.Setenv("BETHSTUDIO_PONTE_FILE", filepath.Join(tmp, "sem-ponte.json"))
	set := &iaSourceSet{find: func() []iaProg {
		progs := iaFindPrograms()
		for i := range progs {
			if cmd := progs[i].command; progs[i].codex {
				progs[i].command = func(model, effort string) (iachat.Command, error) {
					c, err := cmd(model, effort)
					c.Args = append([]string{"-c", "mcp_servers." + ponteServerName + ".enabled=false"}, c.Args...)
					return c, err
				}
			}
		}
		return progs
	}, studio: func() []iachat.Source {
		src := iaStudioSources()
		for i := range src {
			cmd := src[i].Command
			src[i].Command = func(m iachat.Model) (iachat.Command, error) { // o auxiliar lê o cofre de verdade
				c, err := cmd(m)
				var env []string
				for _, kv := range c.Env {
					if !strings.HasPrefix(kv, "BETHSTUDIO_DATA_DIR=") {
						env = append(env, kv)
					}
				}
				c.Env = env
				return c, err
			}
		}
		return src
	}}
	d := iaDeps(filepath.Join(tmp, iaChatDir))
	d.Alive, d.Sources, d.Logf = func(string) bool { return true }, set.now, t.Logf
	d.Key = func(string) string { return "" }
	e, err := iachat.Open(d)
	cstMust(t, err)
	defer e.Close()
	start := time.Now()
	set.refresh(30*time.Second, e.NoteEmpty)
	cat := e.Catalog("cel", false)
	t.Logf("catálogo em %v", time.Since(start).Round(time.Millisecond))
	for _, p := range cat.Providers {
		var names []string
		for _, m := range p.Models {
			names = append(names, m.Name)
		}
		t.Logf("%s [%s] %d modelos (+%d na lista completa): %s", p.Name, p.ID, len(p.Models), p.More, strings.Join(names, "; "))
	}
	for _, u := range cat.Unavailable {
		t.Logf("fora: %s: %s", u.Name, u.Why)
	}
	if mode != "enviar" {
		return
	}
	ask := firstNonEmpty(os.Getenv("BETHSTUDIO_IA_TEXTO"), "responda só: ok")
	for i, id := range strings.Split(os.Getenv("BETHSTUDIO_IA_REAL_SO"), ",") {
		more := strings.Count(id, "+") // "id+": uma segunda mensagem na mesma conversa
		id, model, _ := strings.Cut(strings.TrimRight(id, "+"), "=")
		for _, p := range cat.Providers {
			if p.ID != id {
				continue
			}
			if model == "" {
				model = p.Models[0].ID
			}
			if err := e.SetConsent("cel", id, true); err != nil {
				t.Fatal(err)
			}
			for n, rev := 0, 0; n <= more; n++ {
				r, err := e.Send("cel", fmt.Sprintf("conversa-%04d", i), iachat.SendReq{ID: fmt.Sprintf("envio-%04d-%d", i, n), Rev: rev, Text: ask, Provider: id, Model: model})
				if err != nil {
					t.Errorf("%s: %s", id, err.Msg)
					break
				}
				rev = r.Rev
				end := iaWaitEnd(t, e, r.Reply)
				t.Logf("%s %s, mensagem %d: %s %q primeira palavra em %v %s", p.Name, model, n+1, end.msg.State, end.msg.Text, end.first.Round(10*time.Millisecond), end.msg.Err)
			}
		}
	}
}
