package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// msgBridge: ponte falsa que guarda a ordem do que foi escrito e pode falhar no Enter.
type msgBridge struct {
	mu        sync.Mutex
	got       []string
	failEnter bool
}

func (b *msgBridge) Write(p []byte) (int, error) {
	var m struct {
		Op   string `json:"op"`
		Pane int    `json:"pane_id"`
		Data string `json:"data"`
	}
	_ = json.Unmarshal(p, &m)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failEnter && m.Data == "\r" {
		return 0, errors.New("cano fechado")
	}
	b.got = append(b.got, fmt.Sprintf("%s:%d:%s", m.Op, m.Pane, m.Data))
	return len(p), nil
}
func (b *msgBridge) Close() error { return nil }
func (b *msgBridge) all() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Join(b.got, "|")
}

func msgServer(t *testing.T, readOnly bool) (*server, *msgBridge, string) {
	t.Helper()
	tok := withPhoneSession(t)
	h := newHub(readOnly)
	h.bridge = newBridge("fake.exe", h)
	b := &msgBridge{}
	h.bridge.stdin = b
	h.lastList = []byte(`{"ev":"list","panes":[{"pane_id":3},{"pane_id":4}]}`)
	h.phoneMsgs.sleep = func(time.Duration) {}
	return &server{hub: h}, b, tok
}

func postMsg(s *server, tok, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/phone/message", strings.NewReader(body))
	r.Header.Set("Origin", "https://"+testDomain)
	r.Header.Set("Content-Type", "application/json")
	if tok != "" {
		r.AddCookie(&http.Cookie{Name: phoneCookie, Value: tok})
	}
	rec := httptest.NewRecorder()
	s.servePhonePublic(rec, r)
	return rec
}

type msgReply struct {
	OK, Pasted, Again bool
	At                int64
	Error             string
}

func reply(t *testing.T, r *httptest.ResponseRecorder) (v msgReply) {
	t.Helper()
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	return v
}

func TestPhoneMessageTypesOncePerID(t *testing.T) {
	s, b, tok := msgServer(t, false)
	body := `{"id":"aaaa-0001","pane_id":3,"text":"linha um\nlinha dois"}`
	a := reply(t, postMsg(s, tok, body))
	if !a.OK || a.At == 0 || a.Again {
		t.Fatalf("%+v", a)
	}
	again := reply(t, postMsg(s, tok, body))
	if !again.OK || !again.Again || again.At != a.At {
		t.Fatalf("repetição: %+v", again)
	}
	if got := b.all(); got != "paste:3:linha um\nlinha dois|send:3:\r" {
		t.Fatalf("escrito: %q", got)
	}
	// mesmo id com outro texto: recusado, nada digitado
	if r := postMsg(s, tok, `{"id":"aaaa-0001","pane_id":3,"text":"outro"}`); r.Code != http.StatusConflict {
		t.Fatalf("id reusado: %d", r.Code)
	}
	if strings.Contains(b.all(), "outro") {
		t.Fatal("digitou com id reusado")
	}
}

func TestPhoneMessageSimultaneousSameID(t *testing.T) {
	s, b, tok := msgServer(t, false)
	s.hub.phoneMsgs.sleep = func(time.Duration) { time.Sleep(20 * time.Millisecond) }
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r := postMsg(s, tok, `{"id":"aaaa-0002","pane_id":3,"text":"oi"}`); r.Code != 200 {
				t.Errorf("%d %s", r.Code, r.Body)
			}
		}()
	}
	wg.Wait()
	if got := b.all(); got != "paste:3:oi|send:3:\r" {
		t.Fatalf("escrito: %q", got)
	}
}

// Dois envios ao mesmo terminal: nada entra entre o texto e o Enter de cada um.
func TestPhoneMessageKeepsTextAndEnterTogether(t *testing.T) {
	s, b, tok := msgServer(t, false)
	s.hub.phoneMsgs.sleep = func(time.Duration) { time.Sleep(10 * time.Millisecond) }
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			postMsg(s, tok, fmt.Sprintf(`{"id":"bbbb-%04d","pane_id":3,"text":"m%d"}`, i, i))
		}(i)
	}
	wg.Wait()
	got := strings.Split(b.all(), "|")
	if len(got) != 8 {
		t.Fatalf("%q", got)
	}
	for i := 0; i < 8; i += 2 {
		if !strings.HasPrefix(got[i], "paste:3:m") || got[i+1] != "send:3:\r" {
			t.Fatalf("misturou: %q", got)
		}
	}
}

func TestPhoneMessageEnterFailureRetriesOnlyEnter(t *testing.T) {
	s, b, tok := msgServer(t, false)
	b.failEnter = true
	body := `{"id":"cccc-0001","pane_id":3,"text":"oi"}`
	r := postMsg(s, tok, body)
	if v := reply(t, r); r.Code != http.StatusBadGateway || v.OK || !v.Pasted {
		t.Fatalf("%d %+v", r.Code, v)
	}
	b.failEnter = false
	s.hub.bridge.stdin = b // a ponte voltou
	if v := reply(t, postMsg(s, tok, body)); !v.OK {
		t.Fatalf("%+v", v)
	}
	if got := b.all(); got != "paste:3:oi|send:3:\r" {
		t.Fatalf("escrito: %q", got)
	}
}

// O host recusou a colagem (evento de erro da ponte): não conta como entregue e nada de Enter.
func TestPhoneMessageHostRefusal(t *testing.T) {
	s, b, tok := msgServer(t, false)
	s.hub.phoneMsgs.sleep = func(time.Duration) {
		s.hub.fromBridge([]byte(`{"ev":"error","message":"paste to pane 3: no such pane"}`))
	}
	r := postMsg(s, tok, `{"id":"dddd-0001","pane_id":3,"text":"oi"}`)
	if v := reply(t, r); r.Code != http.StatusBadGateway || v.Pasted {
		t.Fatalf("%d %+v", r.Code, v)
	}
	if strings.Contains(b.all(), "\r") {
		t.Fatalf("mandou Enter: %q", b.all())
	}
}

func TestPhoneMessageKinds(t *testing.T) {
	s, b, tok := msgServer(t, false)
	postMsg(s, tok, `{"id":"eeee-0001","pane_id":3,"text":"/model","kind":"command"}`)
	postMsg(s, tok, `{"id":"eeee-0002","pane_id":4,"kind":"enter"}`)
	if got := b.all(); got != "send:3:/model|send:3:\r|send:4:\r" {
		t.Fatalf("%q", got)
	}
}

func TestPhoneMessageRejects(t *testing.T) {
	s, b, tok := msgServer(t, false)
	ok := `{"id":"ffff-0001","pane_id":3,"text":"oi"}`
	if r := postMsg(s, "", ok); r.Code != http.StatusUnauthorized {
		t.Fatalf("sem sessão: %d", r.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/phone/message", strings.NewReader(ok))
	req.Header.Set("Origin", "https://outro.exemplo.com")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: phoneCookie, Value: tok})
	rec := httptest.NewRecorder()
	s.servePhonePublic(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("outra origem: %d", rec.Code)
	}
	big := strings.Repeat("a", maxDataBytes+1)
	for name, c := range map[string]struct {
		body string
		code int
	}{
		"sem id":       {`{"pane_id":3,"text":"oi"}`, 400},
		"id ruim":      {`{"id":"a b","pane_id":3,"text":"oi"}`, 400},
		"sem terminal": {`{"id":"ffff-0002","text":"oi"}`, 400},
		"vazio":        {`{"id":"ffff-0003","pane_id":3,"text":"  "}`, 400},
		"tipo":         {`{"id":"ffff-0004","pane_id":3,"text":"oi","kind":"x"}`, 400},
		"grande":       {`{"id":"ffff-0005","pane_id":3,"text":"` + big + `"}`, 413},
		"enorme":       {`{"id":"ffff-0006","pane_id":3,"text":"` + big + big + `"}`, 413},
		"fechado":      {`{"id":"ffff-0007","pane_id":9,"text":"oi"}`, 410},
	} {
		if r := postMsg(s, tok, c.body); r.Code != c.code {
			t.Fatalf("%s: %d, esperado %d", name, r.Code, c.code)
		}
	}
	if b.all() != "" {
		t.Fatalf("digitou: %.80q", b.all())
	}
	ro, b2, tok2 := msgServer(t, true)
	if r := postMsg(ro, tok2, ok); r.Code != http.StatusForbidden || b2.all() != "" {
		t.Fatalf("somente leitura: %d", r.Code)
	}
}

func TestPhoneMessageBridgeDownThenRetry(t *testing.T) {
	s, b, tok := msgServer(t, false)
	s.hub.bridge.stdin = nil
	body := `{"id":"gggg-0001","pane_id":3,"text":"oi"}`
	r := postMsg(s, tok, body)
	if v := reply(t, r); r.Code != http.StatusBadGateway || v.Pasted {
		t.Fatalf("%d %+v", r.Code, v)
	}
	s.hub.bridge.stdin = b
	if v := reply(t, postMsg(s, tok, body)); !v.OK || b.all() != "paste:3:oi|send:3:\r" {
		t.Fatalf("%+v %q", v, b.all())
	}
}

func TestPhoneMessageForgetsOldIDs(t *testing.T) {
	var p phoneMsgs
	for i := 0; i < phoneMsgKeep+50; i++ {
		m, _ := p.acquire(fmt.Sprintf("id-%06d", i), 1)
		if i > 0 { // o primeiro continua em andamento: não pode ser esquecido
			p.release(m)
		}
	}
	if len(p.byID) != phoneMsgKeep || len(p.order) != phoneMsgKeep || p.byID["id-000000"] == nil || p.byID["id-000001"] != nil {
		t.Fatalf("guardados=%d", len(p.byID))
	}
}

func TestPhoneEnterDelay(t *testing.T) {
	if d := phoneEnterDelay("", "é"); d != 400*time.Millisecond {
		t.Fatal(d)
	}
	if d := phoneEnterDelay("", strings.Repeat("a", 90000)); d != 1500*time.Millisecond {
		t.Fatal(d)
	}
}

// O Studio reiniciou depois de colar (id esquecido): o celular lembra que já colou.
func TestPhoneMessagePastedSurvivesRestart(t *testing.T) {
	s, b, tok := msgServer(t, false)
	if v := reply(t, postMsg(s, tok, `{"id":"hhhh-0001","pane_id":3,"text":"oi","pasted":true}`)); !v.OK || b.all() != "send:3:\r" {
		t.Fatalf("%+v %q", v, b.all())
	}
}
