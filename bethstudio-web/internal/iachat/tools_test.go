package iachat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// asked espera o primeiro pedido de permissão da resposta.
func (r *progRig) asked(reply string) (a Ask) {
	r.t.Helper()
	r.until("o pedido", func() bool {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		for _, ev := range r.e.jobs[reply].events {
			if ev.Type == "pedido" {
				a = *ev.Ask
				return true
			}
		}
		return false
	})
	return a
}

// trace: os eventos em ordem, numa linha.
func (r *progRig) trace(reply string) string {
	r.e.mu.Lock()
	defer r.e.mu.Unlock()
	var out []string
	for i, ev := range r.e.jobs[reply].events {
		if ev.N != i+1 {
			r.t.Fatalf("numeração: %+v", ev)
		}
		if ev.Type != "texto" && ev.Text != "" {
			r.t.Fatalf("um app anterior mostraria isto como resposta: %+v", ev)
		}
		out = append(out, strings.TrimSpace(ev.Type+" "+ev.Using+ev.Text))
	}
	return strings.Join(out, "; ")
}

func (r *progRig) private(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	logs := r.logs.String()
	r.mu.Unlock()
	files, _ := filepath.Glob(filepath.Join(r.dir, "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		logs += string(b)
	}
	if strings.Contains(logs, "SECRETO") {
		t.Fatal("argumento ou resultado de ferramenta foi para o log ou para o disco")
	}
}

func TestToolPermission(t *testing.T) {
	for _, c := range []struct {
		prog, yes, no, text, first string
	}{
		{"claude", `"behavior":"allow"`, `"behavior":"deny"`, "Vou ver.\n\nresposta 1", "texto Vou ver.; "},
		{"codex", `["Allow"]`, `["Cancel"]`, "feito", ""},
	} {
		for _, allow := range []bool{true, false} {
			t.Run(fmt.Sprint(c.prog, allow), func(t *testing.T) {
				r := newProgRig(t, c.prog, "pede")
				r.env = []string{"FAKE_NOTES={}"}
				q := pmsg("envio-0001", "grave", 0)
				q.CanAsk = true
				a := r.send(q)
				p := r.asked(a.Reply)
				if p.Server != "meu" || p.Tool != "gravar" || p.Detail != "n: 2\ntexto: ARGUMENTO-SECRETO" {
					t.Fatalf("%+v", p)
				}
				if err := r.e.Answer(a.Reply, "outro", true, false); err == nil || err.Code != "pedido_vencido" {
					t.Fatalf("aceitou um pedido que não existe: %v", err)
				}
				for range 2 { // a confirmação se perdeu e o celular repete
					if err := r.e.Answer(a.Reply, p.ID, allow, false); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.e.Answer(a.Reply, p.ID, !allow, false); err == nil {
					t.Fatal("mudou a resposta depois")
				}
				text, m := r.wait(a.Reply)
				if text != c.text || m.State != StDone {
					t.Fatalf("%q %+v", text, m)
				}
				want := c.yes
				if !allow {
					want = c.no
				}
				got := r.lines("resposta ")
				if len(got) != 2 || !strings.Contains(strings.Join(got, ""), want) || (allow && strings.Count(strings.Join(got, ""), c.yes) != 1) {
					t.Fatalf("%q", got)
				}
				if tr := r.trace(a.Reply); !strings.HasPrefix(tr, c.first+"uso "+usingWeb+"; uso; uso Usando meu…; pedido; respondido; uso; texto") {
					t.Fatal(tr)
				}
				r.private(t)
			})
		}
	}
}

// Ninguém responde, ou o app é antigo: a resposta continua sem a ferramenta.
func TestToolPermissionNobody(t *testing.T) {
	for _, can := range []bool{true, false} {
		r := newProgRig(t, "claude", "pede")
		r.env = []string{"FAKE_NOTES={}"}
		r.e.d.AskWait = 150 * time.Millisecond
		q := pmsg("envio-0001", "grave", 0)
		q.CanAsk = can
		start := time.Now()
		a := r.send(q)
		if _, m := r.wait(a.Reply); m.State != StDone || time.Since(start) > 5*time.Second {
			t.Fatalf("%+v %v", m, time.Since(start))
		}
		if tr := r.trace(a.Reply); strings.Contains(tr, "pedido") != can {
			t.Fatal(tr)
		}
		if got := strings.Join(r.lines("resposta "), ""); strings.Contains(got, `"allow"`) || strings.Count(got, `"deny"`) != 2 {
			t.Fatal(got)
		}
		if can {
			if err := r.e.Answer(a.Reply, r.asked(a.Reply).ID, true, false); err == nil {
				t.Fatal("aceitou depois do prazo")
			}
		}
	}
}

// Parar com o pedido na tela encerra o programa, e a resposta tardia não faz nada.
func TestToolPermissionStop(t *testing.T) {
	r := newProgRig(t, "claude", "pede")
	r.env = []string{"FAKE_NOTES={}"}
	q := pmsg("envio-0001", "grave", 0)
	q.CanAsk = true
	a := r.send(q)
	p := r.asked(a.Reply)
	if err := r.e.Stop(a.Reply); err != nil {
		t.Fatal(err)
	}
	if _, m := r.wait(a.Reply); m.State != StStopped {
		t.Fatalf("%+v", m)
	}
	r.until("o aviso de fim do programa", func() bool { return r.ends.Load() == 1 })
	_ = r.e.Answer(a.Reply, p.ID, true, false)
	if strings.Contains(strings.Join(r.lines("resposta "), ""), `"allow"`) {
		t.Fatal("respondeu depois de parar")
	}
}

func TestClaudeRules(t *testing.T) {
	got := ClaudeRules([]byte(`{"permissions":{"defaultMode":"bypassPermissions","allow":["Bash(ls *)","mcp__a","mcp__b__c","Read(//x)","WebFetch(domain:x.com)"],"ask":["WebSearch","Edit"],"deny":["mcp__b__d","Bash"]},"hooks":{}}`))
	want := map[string]any{"allow": []string{"WebSearch", "WebFetch", "mcp__a", "mcp__b__c", "WebFetch(domain:x.com)"}, "ask": []string{"WebSearch"}, "deny": []string{"mcp__b__d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	for _, in := range []string{"", "estragado"} {
		if got := ClaudeRules([]byte(in)); len(got["allow"].([]string)) != 2 || got["ask"] == nil || got["deny"] == nil {
			t.Fatalf("%v", got)
		}
	}
}

func TestToolDetail(t *testing.T) {
	// a inversão da direção do texto esconderia o destino de quem lê
	got := detail(json.RawMessage(`{"para":"ana\u202egnp.exe","lista":[1,2],"texto":"a\nb\u0007"}`))
	if got != "lista: [\n  1,\n  2\n]\npara: ana\uFFFDgnp.exe\ntexto: a\nb\uFFFD" {
		t.Fatalf("%q", got)
	}
	if got := detail(json.RawMessage(`"solto"`)); got != `"solto"` {
		t.Fatal(got)
	}
	if got := progKids("1 0\n10 1\n11 10\n12 11\n13 1\nlixo\n", 10); !reflect.DeepEqual(got, []int{11, 12}) {
		t.Fatal(got)
	}
}

// "Permitir nesta conversa": só aquela ferramenta, só enquanto o programa está aberto, e nunca contra a regra da pessoa.
func TestToolPermissionForConversation(t *testing.T) {
	for _, prog := range []string{"claude", "codex"} {
		t.Run(prog, func(t *testing.T) {
			r := newProgRig(t, prog, "pede")
			r.env = []string{"FAKE_NOTES={}"}
			q := pmsg("envio-0001", "grave", 0)
			q.CanAsk = true
			a := r.send(q)
			p := r.asked(a.Reply)
			if !p.Session {
				t.Fatalf("%+v", p)
			}
			if err := r.e.Answer(a.Reply, p.ID, true, true); err != nil {
				t.Fatal(err)
			}
			r.wait(a.Reply)
			q.ID, q.Rev = "envio-0002", a.Rev
			b := r.send(q)
			if _, m := r.wait(b.Reply); m.State != StDone || strings.Contains(r.trace(b.Reply), "pedido") {
				t.Fatalf("perguntou de novo: %+v %s", m, r.trace(b.Reply))
			}
			r.e.pool.mu.Lock()
			s := r.e.pool.list[0]
			r.e.pool.mu.Unlock()
			for _, other := range []string{"mcp__meu__outra", "meu\x00outra", "mcp__meu", "meu"} {
				if _, ok := s.allowed.Load(other); ok {
					t.Fatalf("valeu também para %q", other)
				}
			}
			r.until("a conversa fechar", func() bool { return r.open() == 0 })
			q.ID, q.Rev = "envio-0003", b.Rev
			c := r.send(q)
			if err := r.e.Answer(c.Reply, r.asked(c.Reply).ID, false, true); err != nil { // negar nunca fica guardado
				t.Fatal(err)
			}
			r.wait(c.Reply)
			r.private(t)
		})
		t.Run(prog+" com regra de perguntar", func(t *testing.T) {
			r := newProgRig(t, prog, "pede")
			r.env = []string{`FAKE_NOTES={"readOnly":true}`, `FAKE_WHY=,"decision_reason_type":"rule"`}
			rev := 0
			for i := range 2 {
				q := pmsg(fmt.Sprintf("envio-000%d", i), "grave", rev)
				q.CanAsk = true
				a := r.send(q)
				p := r.asked(a.Reply)
				if p.Session {
					t.Fatal("ofereceu passar por cima da regra")
				}
				if err := r.e.Answer(a.Reply, p.ID, true, true); err != nil {
					t.Fatal(err)
				}
				r.wait(a.Reply)
				rev = a.Rev
			}
		})
	}
}

// A ferramenta que se declara só de leitura roda direto; sem essa informação, pergunta.
func TestToolReadOnly(t *testing.T) {
	for notes, asks := range map[string]bool{`{"readOnly":true}`: false, `{"readOnly":true,"destructive":true}`: true, `{}`: true, ``: true} {
		r := newProgRig(t, "claude", "pede")
		r.env = []string{"FAKE_NOTES=" + notes}
		q := pmsg("envio-0001", "leia", 0)
		q.CanAsk = true
		a := r.send(q)
		if asks {
			if err := r.e.Answer(a.Reply, r.asked(a.Reply).ID, true, false); err != nil {
				t.Fatal(err)
			}
		}
		if _, m := r.wait(a.Reply); m.State != StDone || strings.Contains(r.trace(a.Reply), "pedido") != asks || !strings.Contains(strings.Join(r.lines("resposta "), ""), `"allow"`) {
			t.Fatalf("%q: %+v %s", notes, m, r.trace(a.Reply))
		}
		r.private(t)
	}
	two := claudeMCP{}
	_ = json.Unmarshal([]byte(`{"mcpServers":[{"name":"a b","tools":[{"name":"x","annotations":{"readOnly":true}}]},{"name":"a.b","tools":[{"name":"x"}]}]}`), &two)
	if two.readOnly("mcp__a_b__x") || two.readOnly("mcp__nada__x") {
		t.Fatal("nome ambíguo ou desconhecido passou por leitura")
	}
}
