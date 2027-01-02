package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bethstudio-web/internal/iachat"
)

// Teste com provedores de verdade: gasta dinheiro. Só roda com BETHSTUDIO_IA_REAL=1.
//
//	$env:BETHSTUDIO_IA_REAL='1'; go test -count=1 -timeout 30m -v -run 'TestPhoneIAReal$' .
//
// BETHSTUDIO_IA_REAL_SO=groq,mistral limita os provedores. BETHSTUDIO_IA_REAL_COFRE aponta outro secrets.dat.
//
// As chaves saem do cofre por uma leitura simples (os.ReadFile) e ficam só na memória: nada de secrets.load,
// que recupera e grava. Conversas, gasto e registro vão para uma pasta temporária. Limite: US$ 0,50 no total.
func TestPhoneIAReal(t *testing.T) {
	if os.Getenv("BETHSTUDIO_IA_REAL") != "1" {
		t.Skip("gasta dinheiro: defina BETHSTUDIO_IA_REAL=1")
	}
	vault := os.Getenv("BETHSTUDIO_IA_REAL_COFRE")
	if vault == "" {
		base, err := os.UserConfigDir() // %APPDATA%; não usa dataDir(), que nos testes é outra pasta
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "linux" {
			base = linuxConfigBase(os.Getenv)
		}
		vault = filepath.Join(base, "bethstudio", secretsFile)
	}
	iaRealRun(t, vault, "", os.Getenv("BETHSTUDIO_IA_REAL_SO"))
}

// iaRealRun é o roteiro. base troca o endereço dos provedores (só o ensaio abaixo usa).
func iaRealRun(t *testing.T, vault, base, only string) (spent iachat.Spend) {
	t.Helper()
	enc, err := os.ReadFile(vault)
	if err != nil {
		t.Fatal("não li o cofre")
	}
	keys, err := secretsDecode(enc)
	if err != nil {
		t.Fatal("o cofre não abriu para este usuário") // o erro não é mostrado: pode citar o conteúdo
	}
	clean := func(s string) string {
		for _, k := range keys {
			if len(k) >= 8 {
				s = strings.ReplaceAll(s, k, "(segredo)")
			}
		}
		return s
	}
	say := func(format string, a ...any) { t.Helper(); t.Log(clean(fmt.Sprintf(format, a...))) }
	bad := func(format string, a ...any) { t.Helper(); t.Error(clean(fmt.Sprintf(format, a...))) }

	tmp := t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", tmp) // nada escreve na pasta do Studio
	isolatedUsage(t)
	var logs bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(oldLog)

	var calls atomic.Int32
	d := iaDeps(filepath.Join(tmp, iaChatDir))
	d.Key = func(p string) string { return keys[p] }
	d.Alive = func(string) bool { return true }
	d.Client = &http.Client{Transport: countCalls{&calls}}
	if base != "" {
		d.Base = map[string]string{"anthropic": base, "openai": base, "deepinfra": base, "groq": base, "mistral": base, "minimax": base}
	}
	e, err := iachat.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetConfig(iachat.Config{On: true, LimitUSD: 0.50}); err != nil {
		t.Fatal(err)
	}
	const device = "teste-real"
	for _, p := range e.Admin().Providers {
		if err := e.SetConsent(device, p.ID, true); err != nil {
			t.Fatal(err)
		}
		if p.Why != "" {
			say("%s fora: %s", p.Name, p.Why)
		}
	}

	seq := 0
	newID := func() string { seq++; return fmt.Sprintf("real-%04d-%d", seq, time.Now().UnixNano()) }
	send := func(conv string, q iachat.SendReq) (iachat.SendRes, bool) {
		res, err := e.Send(device, conv, q)
		if err != nil {
			bad("  envio recusado: %s %s", err.Code, err.Msg)
		}
		return res, err == nil
	}
	// wait acompanha até o fim; stopAt > 0 toca em Parar quando o texto passa desse tamanho.
	wait := func(reply string, stopAt int) iachat.Message {
		last, text := 0, ""
		for start := time.Now(); time.Since(start) < 4*time.Minute; {
			p, err := e.Poll(context.Background(), reply, last)
			if err != nil {
				bad("  busca: %s", err.Code)
				return iachat.Message{}
			}
			if p.Restart && p.End {
				return *p.Msg
			}
			for _, ev := range p.Events {
				text += ev.Text
				if ev.Msg != nil {
					return *ev.Msg
				}
			}
			last = p.Last
			if stopAt > 0 && len(text) >= stopAt {
				_ = e.Stop(reply)
				stopAt = 0
			}
		}
		_ = e.Stop(reply)
		bad("  não terminou em 4 minutos")
		return iachat.Message{}
	}
	show := func(what string, m iachat.Message, start time.Time) {
		text := strings.Join(strings.Fields(m.Text), " ")
		if r := []rune(text); len(r) > 160 {
			text = string(r[:160]) + "…"
		}
		say("  %s: %s%s, %d+%d tokens, US$ %.6f (estimado=%v), %d ms: %q %s %s", what, m.State, map[bool]string{true: " (" + m.Note + ")"}[m.Note != ""],
			m.In, m.Out, m.CostUSD, m.Estimate, time.Since(start).Milliseconds(), text, m.Code, m.Err)
	}
	checkDone := func(m iachat.Message) {
		if m.State != iachat.StDone || m.Estimate || m.In == 0 || m.Out == 0 || strings.TrimSpace(m.Text) == "" {
			bad("  a resposta não terminou direito, ou veio sem o uso")
		}
		if low := strings.ToLower(m.Text); strings.Contains(low, "<think>") || strings.Contains(low, "</think>") {
			bad("  o raciocínio apareceu na resposta")
		}
	}

	for _, p := range e.Catalog(device, false).Providers {
		if only != "" && !strings.Contains(","+only+",", ","+p.ID+",") {
			continue
		}
		for i, model := range p.Models {
			say("%s · %s", p.Name, model.ID)
			conv := newID()
			q := iachat.SendReq{ID: newID(), Text: "Responda em português, em uma frase curta: por que o céu é azul?", Provider: p.ID, Model: model.ID}
			before, start := calls.Load(), time.Now()
			a, ok := send(conv, q)
			if !ok {
				continue
			}
			m := wait(a.Reply, 0)
			show("pergunta", m, start)
			checkDone(m)
			if i > 0 || m.State != iachat.StDone {
				continue
			}

			// o mesmo envio de novo: a mesma resposta, sem outra chamada
			b, ok := send(conv, q)
			if n := calls.Load() - before; !ok || !b.Again || b.Reply != a.Reply || n != 1 {
				bad("  repetição: %d chamadas", n)
			} else {
				say("  repetição: a mesma resposta, 1 chamada")
			}

			start = time.Now()
			if c, ok := send(conv, iachat.SendReq{ID: newID(), Rev: a.Rev, Text: "E ao pôr do sol? Também em uma frase.", Provider: p.ID, Model: model.ID}); ok {
				m = wait(c.Reply, 0)
				show("continuação", m, start)
				checkDone(m)
			}

			start = time.Now()
			if s, ok := send(newID(), iachat.SendReq{ID: newID(), Text: "Escreva um texto de dez parágrafos sobre a história do Brasil.", Provider: p.ID, Model: model.ID}); ok {
				m = wait(s.Reply, 80)
				show("parar", m, start)
				if m.State != iachat.StStopped || m.Text == "" {
					bad("  não parou no meio")
				}
			}
		}
	}
	s := e.Catalog(device, false).Spend
	say("gasto contado: US$ %.6f de US$ %.2f, em %d chamadas", s.SpentUSD, s.LimitUSD, calls.Load())

	// nenhuma chave no log nem em arquivo da pasta temporária
	leak := func(where string, b []byte) {
		for _, k := range keys {
			if len(k) >= 8 && bytes.Contains(b, []byte(k)) {
				t.Errorf("há uma chave em %s", where)
			}
		}
	}
	leak("log", logs.Bytes())
	_ = filepath.WalkDir(tmp, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(path)
			leak(filepath.Base(path), b)
		}
		return nil
	})
	return s
}

// O roteiro do teste real contra um provedor de mentira e um cofre de mentira: roda sempre.
func TestPhoneIARealRehearsal(t *testing.T) {
	keys := map[string]string{"groq": "gsk" + "_" + strings.Repeat("Ensaio00", 6), "minimax": "sk-" + "cp-" + strings.Repeat("Ensaio00", 6), "outro": "senha-de-outra-coisa"}
	enc, err := secretsEncode(keys)
	if err != nil {
		t.Fatal(err)
	}
	vault := filepath.Join(t.TempDir(), secretsFile)
	if err := os.WriteFile(vault, enc, 0o600); err != nil {
		t.Fatal(err)
	}
	var calls, stopped atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(s string) { fmt.Fprintf(w, "data: %s\n\n", s); w.(http.Flusher).Flush() }
		for strings.Contains(string(b), "dez parágrafos") {
			select {
			case <-r.Context().Done():
				stopped.Add(1)
				return
			case <-time.After(10 * time.Millisecond):
				send(`{"choices":[{"delta":{"content":"mais um pedaço do texto "}}]}`)
			}
		}
		send(`{"choices":[{"delta":{"content":"curta"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
		send("[DONE]")
	}))
	defer srv.Close()
	s := iaRealRun(t, vault, srv.URL, "")
	// 2 modelos da Groq + continuação + parada; a repetição não chama, e a chave de plano da MiniMax fica fora
	if calls.Load() != 4 || s.SpentUSD <= 0 || s.SpentUSD > 0.50 || s.ReservedUSD != 0 {
		t.Fatalf("%d chamadas, %+v", calls.Load(), s)
	}
	for i := 0; stopped.Load() == 0 && i < 100; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if now, _ := os.ReadFile(vault); stopped.Load() != 1 || !bytes.Equal(now, enc) {
		t.Fatal("não parou, ou mexeu no cofre")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(vault), "*")); len(left) != 1 {
		t.Fatalf("apareceu arquivo ao lado do cofre: %v", left)
	}
}

type countCalls struct{ n *atomic.Int32 }

func (c countCalls) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}
