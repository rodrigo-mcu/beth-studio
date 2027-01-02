package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bethstudio-web/internal/iachat"
	"bethstudio-web/phonelink"
)

const iaTestKey = "sk-ant-" + "api03-mentira-0000000000000000"

// iaRig: celular com sessão, cofre e pasta temporários e um provedor de mentira.
func iaRig(t *testing.T, provider http.HandlerFunc) (srv *server, tok, dir string) {
	t.Helper()
	tok = withPhoneSession(t)
	isolatedUsage(t)
	oldSecrets, oldSrc := secrets, iaSrc
	iaSrc = &iaSourceSet{find: func() []iaProg { return nil }, studio: func() []iachat.Source { return nil }} // nada do PC de verdade
	secrets = &secretStore{}
	secrets.load(t.TempDir())
	if err := secrets.set("anthropic", iaTestKey); err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewServer(provider)
	dir = filepath.Join(t.TempDir(), iaChatDir)
	d := iaDeps(dir)
	d.Base = map[string]string{"anthropic": fake.URL, "openai": fake.URL}
	d.Flush, d.PollWait = 10*time.Millisecond, 2*time.Second
	e, err := iachat.Open(d)
	if err != nil {
		t.Fatal(err)
	}
	iaChat.e = e
	t.Cleanup(func() {
		_ = e.DeleteAll()
		iaChat.e = nil
		fake.CloseClientConnections()
		fake.Close()
		time.Sleep(50 * time.Millisecond) // a resposta cancelada ainda fecha o gasto
		secrets, iaSrc = oldSecrets, oldSrc
	})
	return &server{hub: newHub(false)}, tok, dir
}

func iaReq(srv *server, method, path, body, tok string) (int, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", "https://"+testDomain)
	r.Header.Set("Content-Type", "application/json")
	if tok != "" {
		r.AddCookie(&http.Cookie{Name: phoneCookie, Value: tok})
	}
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, r)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func iaAnswer(parts ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(s string) { fmt.Fprintf(w, "data: %s\n\n", s); w.(http.Flusher).Flush() }
		send(`{"type":"message_start","message":{"usage":{"input_tokens":10,"output_tokens":1}}}`)
		for _, p := range parts {
			send(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"` + p + `"}}`)
			time.Sleep(40 * time.Millisecond)
		}
		send(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`)
		send(`{"type":"message_stop"}`)
	}
}

const iaSend = `{"id":"envio-0001","revisao":0,"texto":"pergunta secreta","provedor":"anthropic","modelo":"claude-sonnet-5-6"}`

func TestPhoneIAGate(t *testing.T) {
	srv, tok, dir := iaRig(t, iaAnswer("oi"))
	for _, p := range []string{"GET catalogo", "GET conversas", "GET conversas/conversa-0001", "DELETE conversas/conversa-0001", "POST conversas/conversa-0001/mensagens", "GET respostas/conversa-0001.aa/eventos"} {
		m, path, _ := strings.Cut(p, " ")
		if code, _ := iaReq(srv, m, phoneIARoute+path, `{}`, ""); code != http.StatusUnauthorized {
			t.Fatalf("%s sem sessão: %d", p, code)
		}
	}
	// a configuração não existe no celular
	if code, _ := iaReq(srv, "POST", iaChatRoute, `{"ligado":true}`, tok); code != http.StatusNotFound {
		t.Fatalf("configuração pelo celular: %d", code)
	}
	if !remoteBlocked(iaChatRoute, http.MethodGet) || !remoteBlocked(iaChatRoute+"/apagar", http.MethodPost) {
		t.Fatal("configuração pelo Studio remoto")
	}
	// ligado por padrão: quem conectou o celular não precisa ativar nada no PC
	if code, out := iaReq(srv, "GET", phoneIARoute+"catalogo", "", tok); code != 200 || out["ligado"] != true {
		t.Fatalf("%d %v", code, out)
	}
	pc := func(body string) map[string]any {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", iaChatRoute, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		srv.serveIAChat(rec, r, "")
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if strings.Contains(rec.Body.String(), iaTestKey) {
			t.Fatal("a chave foi para a tela do PC")
		}
		return out
	}
	// desligado no PC: nada é enviado
	if out := pc(`{"ligado":false}`); out["ligado"] != false {
		t.Fatalf("%v", out)
	}
	if code, out := iaReq(srv, "GET", phoneIARoute+"catalogo", "", tok); code != 200 || out["ligado"] != false {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := iaReq(srv, "POST", phoneIARoute+"conversas/conversa-0001/mensagens", iaSend, tok); code != 403 || out["codigo"] != "desligado" {
		t.Fatalf("%d %v", code, out)
	}
	if out := pc(`{"ligado":true,"limite_usd":2}`); out["ligado"] != true || out["gasto"].(map[string]any)["limite_usd"] != 2.0 {
		t.Fatalf("%v", out)
	}
	if out := pc(`{"limite_usd":-1}`); out["error"] == nil {
		t.Fatalf("limite negativo aceito: %v", out)
	}
	// sem permissão da pessoa, o PC recusa mesmo que o app peça
	if code, out := iaReq(srv, "POST", phoneIARoute+"conversas/conversa-0001/mensagens", iaSend, tok); code != 403 || out["codigo"] != "consentimento" {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := iaReq(srv, "POST", phoneIARoute+"consentimento", `{"provedor":"anthropic","aceito":true,"versao":99}`, tok); code != http.StatusConflict {
		t.Fatalf("consentimento de outro texto: %d", code)
	}
	if code, _ := iaReq(srv, "POST", phoneIARoute+"consentimento", `{"provedor":"anthropic","aceito":true,"versao":1}`, tok); code != 200 {
		t.Fatalf("consentimento: %d", code)
	}
	// chave só na variável de ambiente não conta: a OpenAI não aparece
	t.Setenv("OPENAI_API_KEY", "sk-proj-da_variavel_de_ambiente_0000")
	_, cat := iaReq(srv, "GET", phoneIARoute+"catalogo", "", tok)
	if p := cat["provedores"].([]any); len(p) != 1 || p[0].(map[string]any)["id"] != "anthropic" {
		t.Fatalf("%v", p)
	}
	code, out := iaReq(srv, "POST", phoneIARoute+"conversas/conversa-0001/mensagens", iaSend, tok)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	reply := out["resposta_id"].(string)
	for i := 0; ; i++ {
		_, c := iaReq(srv, "GET", phoneIARoute+"conversas/conversa-0001", "", tok)
		if m := c["mensagens"].([]any)[1].(map[string]any); m["estado"] == "pronta" {
			if m["texto"] != "oi" || m["id"] != reply || m["envio"] != "envio-0001" || m["soma"] != nil {
				t.Fatalf("%v", m)
			}
			break
		}
		if i > 200 {
			t.Fatal("não terminou")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, c := iaReq(srv, "GET", phoneIARoute+"conversas/conversa-0001", "", tok)
	if _, same := iaReq(srv, "GET", phoneIARoute+"conversas/conversa-0001?tenho="+c["marca"].(string), "", tok); same["igual"] != true || same["mensagens"] != nil {
		t.Fatalf("%v", same)
	}
	var log []byte
	for i := 0; i < 100 && len(log) == 0; i++ {
		log, _ = os.ReadFile(usageLog.path)
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(string(log), `"conversa"`) || strings.Contains(string(log), "secreta") || strings.Contains(string(log), iaTestKey) {
		t.Fatalf("registro de uso: %s", log)
	}
	if code, c := iaReq(srv, "PATCH", phoneIARoute+"conversas/conversa-0001", `{"titulo":"Novo nome"}`, tok); code != 200 || c["titulo"] != "Novo nome" {
		t.Fatalf("%d %v", code, c)
	}
	if code, _ := iaReq(srv, "DELETE", phoneIARoute+"conversas/conversa-0001", "", tok); code != 200 {
		t.Fatal(code)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "c-*")); len(left) != 0 {
		t.Fatalf("sobrou %v", left)
	}
	if code, out := iaReq(srv, "GET", phoneIARoute+"conversas/conversa-0001", "", tok); code != http.StatusGone || out["codigo"] != "apagada" {
		t.Fatalf("%d %v", code, out)
	}
}

// Revogar o aparelho no PC corta o acesso e para a resposta dele.
func TestPhoneIARevoked(t *testing.T) {
	stopped := make(chan struct{})
	srv, tok, _ := iaRig(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	})
	phone.onDrop = iaDropDevices
	_ = iaChat.e.SetConfig(iachat.Config{On: true, LimitUSD: 5})
	iaReq(srv, "POST", phoneIARoute+"consentimento", `{"provedor":"anthropic","aceito":true,"versao":1}`, tok)
	if code, out := iaReq(srv, "POST", phoneIARoute+"conversas/conversa-0001/mensagens", iaSend, tok); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	time.Sleep(50 * time.Millisecond)
	phone.revokeAllDevices()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("a resposta continuou")
	}
	if code, _ := iaReq(srv, "GET", phoneIARoute+"conversas", "", tok); code != http.StatusUnauthorized {
		t.Fatalf("%d", code)
	}
}

// Pelo bethstudio-proxy sem alteração: o texto chega aos poucos, em pedidos com espera.
func TestPhoneIAThroughProxy(t *testing.T) {
	srv, tok, _ := iaRig(t, iaAnswer("um ", "dois ", "três ", "quatro"))
	_ = iaChat.e.SetConfig(iachat.Config{On: true, LimitUSD: 5})
	secret := strings.Repeat("0123456789abcdef", 2)
	const domain = "127.0.0.1" // o proxy confere o Host também na ligação do Studio
	phone.domain = domain
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() { _ = http.Serve(ln, &phonelink.Proxy{Domain: domain, Secret: secret}) }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, err := phonelink.Dial(ctx, "ws://"+ln.Addr().String(), secret)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	go func() { _ = http.Serve(sess, http.HandlerFunc(srv.servePhonePublic)) }()

	call := func(method, path, body string, out any) {
		t.Helper()
		r, _ := http.NewRequest(method, "http://"+ln.Addr().String()+phoneIARoute+path, bytes.NewReader([]byte(body)))
		r.Host = domain
		r.Header.Set("Origin", "https://"+domain)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", phoneCookie+"="+tok)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	var ok map[string]any
	call("POST", "consentimento", `{"provedor":"anthropic","aceito":true,"versao":1}`, &ok)
	var res iachat.SendRes
	call("POST", "conversas/conversa-0001/mensagens", iaSend, &res)
	text, last, polls := "", 0, 0
	for end := false; !end; polls++ {
		var p iachat.Poll
		call("GET", fmt.Sprintf("respostas/%s/eventos?depois=%d", res.Reply, last), "", &p)
		for _, ev := range p.Events {
			text += ev.Text
		}
		last, end = p.Last, p.End
		if polls > 50 {
			t.Fatal("não terminou")
		}
	}
	if text != "um dois três quatro" || polls < 3 {
		t.Fatalf("%q em %d pedidos", text, polls)
	}
}
