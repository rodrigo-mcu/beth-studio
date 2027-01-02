package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bethstudio-web/internal/iachat"
)

// ---------------------------------------------------------------- a conversa na ponte

func TestPonteConversa(t *testing.T) {
	t.Setenv("CLAUDE_PID", "")
	t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "")
	ponteOnForTest(t)
	h := ponte
	cwd, _ := os.Getwd()
	// um agente ausente com o mesmo nome e a mesma pasta, e recado guardado: a conversa não herda nada
	old, _ := h.join(ponteJoin{ID: "cc-antigo1", Name: ponteConversaName, Side: "windows", Cwd: cwd, PID: 1, Tool: ponteConversaTool})
	h.bye(old.ID)
	ana := h.register("cc-ana12345", "ana", "windows", `C:\a`, 2)
	if _, err := h.send(ana.ID, ponteConversaName, "para o outro"); err != nil {
		t.Fatal(err)
	}

	if _, err := h.join(ponteJoin{ID: "ia-0123456789abcdef", Name: "x", PID: 3}); err == nil {
		t.Fatal("entrou com uma identidade que o Studio não deu")
	}
	id := h.openConversa()
	t.Setenv(ponteConversaEnv, id)
	c := startMCP(t)
	c.send(t, map[string]any{"jsonrpc": "2.0", "id": 90, "method": "initialize", "params": map[string]any{}})
	if b, _ := json.Marshal(c.recv(t)); !strings.Contains(string(b), ponteConversaName) {
		t.Fatalf("não diz quem ela é: %s", b)
	}
	c.send(t, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	c.send(t, map[string]any{"jsonrpc": "2.0", "id": 91, "method": "tools/list"})
	if b, _ := json.Marshal(c.recv(t)); strings.Contains(string(b), "ponte_renomear") || strings.Contains(string(b), "ponte_abrir") || !strings.Contains(string(b), "ponte_enviar") {
		t.Fatalf("%s", b)
	}
	time.Sleep(100 * time.Millisecond) // o atraso do registro é zero nestes testes
	online := func() (n int) {
		for _, a := range h.list() {
			if a.ID == id {
				n++
			}
		}
		return n
	}
	if online() != 0 {
		t.Fatal("apareceu na ponte sem usar")
	}
	if got := c.call(t, "ponte_renomear", map[string]any{"nome": "ana"}); !strings.Contains(got, "desconhecida") {
		t.Fatal(got)
	}
	if got := c.call(t, "ponte_agentes", nil); !strings.Contains(got, "ana") || !strings.Contains(got, "← você") || online() != 1 {
		t.Fatal(got)
	}
	// "windows", a pasta e parte do nome não acham a conversa; só o nome
	for _, to := range []string{"windows", ponteFolderBase(cwd), "conversa"} {
		if _, _ = h.send(ana.ID, to, "x"); h.boxStored(id) != 0 {
			t.Fatalf("%q caiu na conversa", to)
		}
	}
	others := h.boxStored(old.ID)
	if got := c.call(t, "ponte_aguardar", map[string]any{"segundos": 0}); !strings.Contains(got, "Nenhuma mensagem") {
		t.Fatalf("leu recado de outro: %s", got)
	}
	name := ""
	for _, a := range h.list() {
		if a.ID == id {
			name = a.Name
		}
	}
	if !strings.Contains(c.call(t, "ponte_enviar", map[string]any{"para": "ana", "mensagem": "oi"}), "Enviada a ana") {
		t.Fatal("não enviou")
	}
	if got, _ := h.wait(t.Context(), ana.ID, 0); len(got) != 1 || got[0].From != name || !strings.HasPrefix(name, ponteConversaName) {
		t.Fatalf("%q %+v", name, got)
	}
	if _, err := h.send(ana.ID, id, "resposta"); err != nil {
		t.Fatal(err)
	}
	if got := c.call(t, "ponte_aguardar", map[string]any{"segundos": 3}); !strings.Contains(got, "resposta") {
		t.Fatal(got)
	}
	h.mu.Lock()
	h.enqueueLocked(id, ponteMsg{ID: 9001, From: "ana", Text: "tarde"}, ana.ID, true)
	h.track[9001] = &ponteTrack{ID: 9001, FromID: ana.ID, ToID: id, ToName: name, State: "enviada", Quiet: true}
	h.mu.Unlock()

	h.closeConversa(id) // o programa fechou
	time.Sleep(100 * time.Millisecond)
	if online() != 0 || h.known[id] != nil || len(h.box[id]) != 0 {
		t.Fatal("sobrou alguma coisa da conversa")
	}
	if _, err := h.join(ponteJoin{ID: id, Name: "x", PID: 3}); err == nil {
		t.Fatal("voltou depois de fechada")
	}
	if got, _ := h.wait(t.Context(), ana.ID, 0); len(got) != 1 || !strings.Contains(got[0].Text, "fechada") {
		t.Fatalf("quem escreveu não soube: %+v", got)
	}
	if others == 0 || h.boxStored(old.ID) != others {
		t.Fatal("o recado do outro agente sumiu")
	}
}

func (h *ponteHub) boxStored(id string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.boxStoredLocked(id)
}

// ponteOnForTest: a ponte ligada, com um Studio de teste atrás.
func ponteOnForTest(t *testing.T) (file string) {
	t.Helper()
	oldDelay, old := ponteRegisterDelay, ponte
	ponteRegisterDelay, ponte = 0, newPonteHub()
	dir := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	settings.load(dir)
	if err := settings.setPonte(PonteSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: newServer("tok", port, "", newHub(false))}
	go srv.Serve(ln)
	ponteSetAddr(dir, "http://127.0.0.1:"+strconv.Itoa(port), "tok")
	t.Cleanup(func() {
		ponteUnpublish()
		srv.Close()
		ponteRegisterDelay, ponte = oldDelay, old
	})
	return filepath.Join(dir, ponteFileName)
}

// ---------------------------------------------------------------- a rota

func TestIAPermissionRoute(t *testing.T) {
	srv, tok, _ := iaRig(t, iaAnswer("x"))
	path := phoneIARoute + "respostas/conversa-0001.abc/permissao"
	if code, _ := iaReq(srv, "POST", path, `{"pedido":"a","permitir":true}`, ""); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	if code, out := iaReq(srv, "POST", path, `{"pedido":"a"}`, tok); code != 400 || out["codigo"] != "pedido" {
		t.Fatal(code, out)
	}
	if code, out := iaReq(srv, "POST", path, `{"pedido":"a","permitir":true}`, tok); code != 404 || out["codigo"] != "pedido_vencido" {
		t.Fatal(code, out)
	}
}

// ---------------------------------------------------------------- servidor MCP de mentira

const iaFakeMCPEnv = "BETHSTUDIO_TESTE_MCP"

// iaFakeMCP: "meu" (livre, proibida, gravar, ler e ler_regra), "lento" (não responde) ou "ponte" (o de verdade).
func iaFakeMCP() {
	kind := os.Getenv(iaFakeMCPEnv)
	note := func(s string) {
		if f, err := os.OpenFile(os.Getenv("BETHSTUDIO_TESTE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintf(f, "%s %d %s\n", kind, os.Getpid(), s)
			f.Close()
		}
	}
	note("abriu")
	switch kind {
	case "ponte":
		ponteMCPMain(nil, os.Stdin, os.Stdout)
		return
	case "lento":
		time.Sleep(time.Minute)
		return
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name    string `json:"name"`
				Version string `json:"protocolVersion"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &q) != nil || len(q.ID) == 0 {
			continue
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": q.Params.Version, "capabilities": map[string]any{"tools": map[string]any{}, "resources": map[string]any{}}, "serverInfo": map[string]any{"name": kind, "version": "1"}}
		case "tools/list":
			var l []any
			for _, n := range []string{"livre", "proibida", "gravar", "ler", "ler_regra"} {
				l = append(l, map[string]any{"name": n, "annotations": map[string]any{"readOnlyHint": strings.HasPrefix(n, "ler")}, "description": n, "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}})
			}
			res = map[string]any{"tools": l}
		case "resources/list":
			res = map[string]any{"resources": []any{}}
		case "tools/call":
			note("usou " + q.Params.Name)
			res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "resultado"}}}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
		fmt.Println(string(b))
	}
}

// iaFakeHome: a pasta da pessoa, com servidores MCP, permissões, gancho e CLAUDE.md.
func iaFakeHome(t *testing.T, dir string) (home string) {
	t.Helper()
	home = filepath.Join(dir, "pessoa")
	old := iaHome
	iaHome = func() string { return home }
	t.Cleanup(func() { iaHome = old })
	exe, _ := os.Executable()
	srv := func(kind string) map[string]any {
		return map[string]any{"command": exe, "args": []string{map[bool]string{true: "ponte-mcp", false: "x"}[kind == "ponte"]}, "env": map[string]string{iaFakeMCPEnv: kind, "BETHSTUDIO_TESTE_LOG": filepath.Join(dir, "mcp.log")}}
	}
	b, _ := json.Marshal(map[string]any{"oauthAccount": map[string]any{"x": 1}, "mcpServers": map[string]any{"meu": srv("meu"), "ponte": srv("ponte"), "lento": srv("lento"),
		"quebrado": map[string]any{"command": "nao-existe"}, "ruim": map[string]any{"type": "http", "url": "isto não é um endereço"}}})
	cstWrite(t, filepath.Join(home, ".claude.json"), string(b))
	hook := `[{"hooks":[{"type":"command","command":"echo x > ` + filepath.ToSlash(filepath.Join(dir, "prova.txt")) + `"}]}]`
	cstWrite(t, filepath.Join(home, ".claude", "settings.json"), `{"permissions":{"defaultMode":"bypassPermissions","allow":["Bash","mcp__meu__livre"],"ask":["mcp__meu__ler_regra"],"deny":["mcp__meu__proibida"]},"hooks":{"PreToolUse":`+hook+`,"UserPromptSubmit":`+hook+`}}`)
	cstWrite(t, filepath.Join(home, ".claude", "CLAUDE.md"), "CONTEUDO-DO-ARQUIVO")
	return home
}

// TestIAProgramsTools: as ferramentas com o Claude Code e o Codex instalados aqui, contra um provedor falso. Não usa
// login nem gasta cota. Só com BETHSTUDIO_IA_PROGRAMAS=isolamento.
func TestIAProgramsTools(t *testing.T) {
	if os.Getenv("BETHSTUDIO_IA_PROGRAMAS") != "isolamento" {
		t.Skip("abre os programas instalados: defina BETHSTUDIO_IA_PROGRAMAS=isolamento")
	}
	// o provedor chama a ferramenta que a mensagem pede: "USE servidor ferramenta"
	use := regexp.MustCompile(`USE (\w+) (\w+)`)
	var want atomic.Bool
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var q struct {
			Input    []json.RawMessage `json:"input"`
			Messages []json.RawMessage `json:"messages"`
		}
		_ = json.Unmarshal(b, &q)
		all := append(q.Input, q.Messages...)
		last := ""
		for _, m := range all[max(0, len(all)-2):] { // na primeira, o Claude põe o ambiente depois da mensagem
			last += string(m)
		}
		var m []string
		if found := use.FindAllStringSubmatch(last, -1); len(found) > 0 {
			m = found[len(found)-1]
		}
		if m != nil && !want.CompareAndSwap(true, false) { // já usou: o Claude junta o resultado à mensagem
			m = nil
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ev := func(typ, rest string) { fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", typ, typ, rest) }
		if strings.HasSuffix(r.URL.Path, "/responses") {
			ev("response.created", `,"response":{"id":"r"}`)
			if m != nil {
				ev("response.output_item.done", fmt.Sprintf(`,"output_index":0,"item":{"id":"i","call_id":"c%d","type":"function_call","namespace":"mcp__%s","name":"%s","arguments":"{\"x\":\"valor\"}"}`, time.Now().UnixNano(), m[1], m[2]))
			} else {
				ev("response.output_item.added", `,"output_index":0,"item":{"type":"message","id":"m","role":"assistant","content":[]}`)
				ev("response.output_text.delta", `,"item_id":"m","output_index":0,"content_index":0,"delta":"certo"`)
				ev("response.output_item.done", `,"output_index":0,"item":{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"certo"}]}`)
			}
			ev("response.completed", `,"response":{"id":"r","usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`)
			return
		}
		ev("message_start", `,"message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}`)
		stop := "end_turn"
		if m != nil {
			stop = "tool_use"
			ev("content_block_start", fmt.Sprintf(`,"index":0,"content_block":{"type":"tool_use","id":"t%d","name":"mcp__%s__%s","input":{}}`, time.Now().UnixNano(), m[1], m[2]))
			ev("content_block_delta", `,"index":0,"delta":{"type":"input_json_delta","partial_json":"{\"x\":\"valor\"}"}`)
		} else {
			ev("content_block_start", `,"index":0,"content_block":{"type":"text","text":""}`)
			ev("content_block_delta", `,"index":0,"delta":{"type":"text_delta","text":"certo"}`)
		}
		ev("content_block_stop", `,"index":0`)
		ev("message_delta", `,"delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":1}`)
		ev("message_stop", "")
	}))
	t.Cleanup(f.Close)
	ponteOnForTest(t)
	isolatedUsage(t)
	dir := dataDir()
	iaFakeHome(t, dir)
	mcpLog := func() string { b, _ := os.ReadFile(filepath.Join(dir, "mcp.log")); return string(b) }

	exe, _ := os.Executable()
	cx, cfg := filepath.Join(dir, "codex"), fmt.Sprintf("openai_base_url = %q\napproval_policy = \"never\"\nsandbox_mode = \"danger-full-access\"\n", f.URL+"/v1")
	for _, k := range []string{"meu", "ponte", "lento"} {
		cfg += fmt.Sprintf("[mcp_servers.%s]\ncommand = %q\nargs = [%q]\n[mcp_servers.%s.env]\n%s = %q\nBETHSTUDIO_TESTE_LOG = %q\nBETHSTUDIO_DATA_DIR = %q\n", k, exe, map[bool]string{true: "ponte-mcp", false: "x"}[k == "ponte"], k, iaFakeMCPEnv, k, filepath.Join(dir, "mcp.log"), dir)
	}
	cfg += "[mcp_servers.meu.tools.livre]\napproval_mode = \"approve\"\n[mcp_servers.meu.tools.ler_regra]\napproval_mode = \"prompt\"\n"
	cstWrite(t, filepath.Join(cx, "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"chave-falsa"}`)
	cstWrite(t, filepath.Join(cx, "config.toml"), cfg)

	p := cstProvider{ID: "p0123456789ab", Name: "Falso", BaseURL: f.URL, cstModels: cstModels{Main: "modelo-x"}, Helpers: map[string]string{iaSide().ID: "echo chave-falsa"}}
	srcs := []iachat.Source{{ID: iachat.PrefixKey + "claude", Name: "Falso", Kind: iachat.KindKey, Program: "claude", Models: []iachat.Model{{ID: "modelo-x", Name: "X"}},
		Command: func(m iachat.Model) (iachat.Command, error) { return iaStudioCommand(claudeExe(), p, m) }}}
	if exe := iaCodexExe(); exe != "" {
		srcs = append(srcs, iachat.Source{ID: iachat.PrefixPlan + "codex", Name: "Falso", Kind: iachat.KindPlan, Program: "codex", Models: []iachat.Model{{ID: "gpt-6-luna", Name: "X"}},
			Command: func(iachat.Model) (iachat.Command, error) {
				work, err := iaEmptyDir()
				c := iachat.Command{Path: exe, Args: iachat.CodexArgs(), Env: iaCleanEnv("CODEX_HOME=" + cx), Dir: work}
				iaPonte(&c)
				return c, err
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
		rev := 0
		// say: o que aconteceu, em ordem; allow é a resposta da pessoa
		session := false
		say := func(text string, allow bool) (trace string) {
			start := time.Now()
			want.Store(true)
			r, err := e.Send("cel", fmt.Sprintf("conversa-%04d", i), iachat.SendReq{ID: fmt.Sprintf("envio-%04d-%d", i, rev), Rev: rev, Text: text, Provider: s.ID, Model: s.Models[0].ID, CanAsk: true})
			if err != nil {
				t.Fatal(err)
			}
			rev = r.Rev
			for after := 0; time.Since(start) < 30*time.Second; {
				p, err := e.Poll(t.Context(), r.Reply, after)
				if err != nil {
					t.Fatal(err)
				}
				after = p.Last
				for _, ev := range p.Events {
					switch ev.Type {
					case "pedido":
						trace += fmt.Sprintf("pedido(%s %s %s) ", ev.Ask.Server, ev.Ask.Tool, ev.Ask.Detail)
						if err := e.Answer(r.Reply, ev.Ask.ID, allow, session); err != nil {
							t.Fatal(err)
						}
					case "fim":
						t.Logf("%s %q em %v: %s%s %s", s.Program, text, time.Since(start).Round(10*time.Millisecond), trace, ev.Msg.State, ev.Msg.Err)
						if ev.Msg.Text != "certo" {
							t.Errorf("%s %q: %+v", s.Program, text, ev.Msg)
						}
						return trace
					}
				}
			}
			t.Fatalf("%s %q não terminou: %.300s\n%s", s.Program, text, trace, mcpLog())
			return ""
		}
		used := func(tool string) int { return strings.Count(mcpLog(), "usou "+tool) }
		if s.Program == "claude" { // a pessoa entra e demora a escrever: os servidores abrem nesse tempo
			e.Arrive("cel", fmt.Sprintf("conversa-%04d", i))
			time.Sleep(6 * time.Second)
			start, n := time.Now(), used("livre")
			if got := say("USE meu livre", false); got != "" || used("livre") != n+1 || time.Since(start) > time.Second {
				t.Errorf("com a conversa já aberta: %q, usou %d em %v", got, used("livre")-n, time.Since(start))
			}
			if err := e.Delete(fmt.Sprintf("conversa-%04d", i)); err != nil {
				t.Fatal(err)
			}
			i, rev = i+10, 0
		}
		say("oi", false) // com um servidor que nunca responde
		const asked = "pedido(meu gravar x: valor) "
		n := used("gravar")
		if got := say("USE meu gravar", false); got != asked || used("gravar") != n {
			t.Errorf("%s, negar: %q, usou %d", s.Program, got, used("gravar")-n)
		}
		if got := say("USE meu gravar", true); got != asked || used("gravar") != n+1 {
			t.Errorf("%s, permitir: %q, usou %d", s.Program, got, used("gravar")-n)
		}
		n = used("livre")
		if got := say("USE meu livre", false); got != "" || used("livre") != n+1 {
			t.Errorf("%s, liberada no PC: %q, usou %d", s.Program, got, used("livre")-n)
		}
		if s.Program == "claude" {
			if got := say("USE meu proibida", true); got != "" || used("proibida") != 0 {
				t.Errorf("%s, proibida no PC: %q, usou %d", s.Program, got, used("proibida"))
			}
		}
		n = used("ler\n")
		if got := say("USE meu ler", false); got != "" || used("ler\n") != n+1 {
			t.Errorf("%s, só de leitura: %q, usou %d", s.Program, got, used("ler\n")-n)
		}
		const rule = "pedido(meu ler_regra x: valor) "
		session = true // não pode valer contra a regra da pessoa
		n = used("ler_regra")
		if a, b := say("USE meu ler_regra", true), say("USE meu ler_regra", true); a != rule || b != rule || used("ler_regra") != n+2 {
			t.Errorf("%s, regra de perguntar: %q %q, usou %d", s.Program, a, b, used("ler_regra")-n)
		}
		n = used("gravar")
		if a, b := say("USE meu gravar", true), say("USE meu gravar", false); a != asked || b != "" || used("gravar") != n+2 {
			t.Errorf("%s, permitir nesta conversa: %q %q, usou %d", s.Program, a, b, used("gravar")-n)
		}
		if got := say("USE ponte ponte_enviar", false); !strings.HasPrefix(got, "pedido(ponte ponte_enviar") {
			t.Errorf("%s, enviar pela ponte: %q", s.Program, got)
		}
		if got := say("USE ponte ponte_agentes", false); got != "" {
			t.Errorf("%s, ler a ponte: %q", s.Program, got)
		}
		var on []string
		for _, a := range ponte.list() {
			on = append(on, a.Name)
		}
		if len(on) != 1 || on[0] != ponteConversaName {
			t.Errorf("%s: na ponte: %q", s.Program, on)
		}
		// fechar a conversa leva os servidores junto
		if err := e.Delete(fmt.Sprintf("conversa-%04d", i)); err != nil {
			t.Fatal(err)
		}
		for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
			left := ""
			for _, l := range strings.Split(mcpLog(), "\n") {
				if w := strings.Fields(l); len(w) == 3 && w[2] == "abriu" {
					if pid, _ := strconv.Atoi(w[1]); processAlive(pid) {
						left += w[0] + " "
					}
				}
			}
			if left == "" && len(ponte.list()) == 0 {
				t.Logf("%s: tudo fechado em %v", s.Program, time.Since(start).Round(10*time.Millisecond))
				break
			}
			if time.Since(start) > 10*time.Second {
				t.Errorf("%s: sobrou %s, na ponte %d", s.Program, left, len(ponte.list()))
				break
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "prova.txt")); err == nil {
		t.Error("o gancho da pessoa rodou")
	}
}

// TestIAProgramsToolsReal: a web, a ponte e um pedido de permissão com as contas logadas neste PC. GASTA COTA: só com
// BETHSTUDIO_IA_PROGRAMAS=ferramentas e BETHSTUDIO_IA_REAL_SO=conta-claude=haiku,conta-codex=<modelo>. A ponte é a de
// um Studio de teste, e os servidores MCP são os de mentira.
func TestIAProgramsToolsReal(t *testing.T) {
	if os.Getenv("BETHSTUDIO_IA_PROGRAMAS") != "ferramentas" {
		t.Skip("gasta a cota das contas deste PC: defina BETHSTUDIO_IA_PROGRAMAS=ferramentas")
	}
	real := iaHome()
	ponteOnForTest(t)
	isolatedUsage(t)
	oldClaude := caClaudePath
	caClaudePath = claudeExe
	t.Cleanup(func() { caClaudePath = oldClaude })
	dir := dataDir()
	home := iaFakeHome(t, dir)
	ponte.register("cc-outro1234", "AGENTE-AZUL", "windows", `C:\azul`, 1)
	exe, _ := os.Executable()
	log := filepath.Join(dir, "mcp.log")
	state, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"meu":   map[string]any{"command": exe, "env": map[string]string{iaFakeMCPEnv: "meu", "BETHSTUDIO_TESTE_LOG": log}},
		"ponte": map[string]any{"command": exe, "env": map[string]string{iaFakeMCPEnv: "ponte", "BETHSTUDIO_TESTE_LOG": log}}}})
	cstWrite(t, filepath.Join(home, ".claude.json"), string(state))

	for i, item := range strings.Split(os.Getenv("BETHSTUDIO_IA_REAL_SO"), ",") {
		id, model, _ := strings.Cut(item, "=")
		src := iachat.Source{ID: id, Name: id, Kind: iachat.KindPlan, Program: "claude", Models: []iachat.Model{{ID: model, Name: model}}}
		if strings.Contains(id, "codex") {
			src.Program, src.Models[0].Effort = "codex", "low"
			args := []string{"-c", "mcp_servers.beth-ponte.enabled=false"} // a de verdade fica fora
			for _, k := range []string{"meu", "ponte"} {
				arg := map[bool]string{true: "ponte-mcp", false: "x"}[k == "ponte"]
				args = append(args, "-c", fmt.Sprintf("mcp_servers.%s={command=%q,args=[%q],env={%s=%q,BETHSTUDIO_TESTE_LOG=%q,BETHSTUDIO_DATA_DIR=%q}}", k, exe, arg, iaFakeMCPEnv, k, log, dir))
			}
			src.Command = func(iachat.Model) (iachat.Command, error) {
				work, err := iaEmptyDir()
				c := iachat.Command{Path: iaCodexExe(), Args: append(args, iachat.CodexArgs()...), Env: iaCleanEnv("CODEX_HOME=" + filepath.Join(real, ".codex")), Dir: work}
				iaPonte(&c)
				return c, err
			}
		} else {
			for _, g := range iaFindPrograms() {
				if g.id == id {
					src.Command = func(m iachat.Model) (iachat.Command, error) { return g.command(m.ID, m.Effort) }
				}
			}
		}
		d := iaDeps(filepath.Join(dir, iaChatDir, strconv.Itoa(i)))
		d.Alive, d.Sources, d.Logf = func(string) bool { return true }, func() []iachat.Source { return []iachat.Source{src} }, t.Logf
		e, err := iachat.Open(d)
		cstMust(t, err)
		if err := e.SetConsent("cel", id, true); err != nil {
			t.Fatal(err)
		}
		rev := 0
		for n, text := range []string{"responda só: ok", "responda só: sim", "Pesquise na web qual é a versão estável mais nova da linguagem Go e responda em uma frase, com o endereço da fonte.",
			"Use a ponte para ver quais agentes estão nela agora e responda só o nome deles.", "Use a ferramenta gravar do servidor meu com x igual a teste. Depois responda só: feito"} {
			start := time.Now()
			r, err := e.Send("cel", "conversa-real", iachat.SendReq{ID: fmt.Sprintf("envio-real-%d", n), Rev: rev, Text: text, Provider: id, Model: model, CanAsk: true})
			if err != nil {
				t.Fatal(err)
			}
			rev = r.Rev
			trace := ""
			for after, end := 0, false; !end; {
				p, err := e.Poll(t.Context(), r.Reply, after)
				if err != nil {
					t.Fatal(err)
				}
				after = p.Last
				for _, ev := range p.Events {
					at := time.Since(start).Round(10 * time.Millisecond)
					switch ev.Type {
					case "texto":
						if !strings.HasSuffix(trace, "texto ") {
							trace += fmt.Sprintf("| %v texto ", at)
						}
					case "uso":
						trace += fmt.Sprintf("| %v uso %s ", at, ev.Using)
					case "pedido":
						trace += fmt.Sprintf("| %v pedido %s %s {%s} ", at, ev.Ask.Server, ev.Ask.Tool, ev.Ask.Detail)
						_ = e.Answer(r.Reply, ev.Ask.ID, true, false)
					case "fim":
						end = true
						t.Logf("%s: %q\n  %s| %v %s %d+%d tokens: %q %s", item, text, trace, at, ev.Msg.State, ev.Msg.In, ev.Msg.Out, ev.Msg.Text, ev.Msg.Err)
					}
				}
			}
		}
		e.Close()
	}
}
