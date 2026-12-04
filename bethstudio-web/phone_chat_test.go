package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func phoneChatPost(srv *server, path, body, cookie string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Origin", "https://"+testDomain)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: phoneCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, r)
	return rec
}

// O chat do celular exige a senha do celular e só libera leitura (poll, older, close).
func TestPhoneChatNeedsLoginAndReadOnly(t *testing.T) {
	tok := withPhoneSession(t)
	h := newHub(false)
	h.chat = newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	srv := &server{hub: h}

	if rec := phoneChatPost(srv, "/api/phone/chat/poll", `{"pane":1}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem senha: %d", rec.Code)
	}
	rec := phoneChatPost(srv, "/api/phone/chat/poll", `{"pane":1}`, tok)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state"`) {
		t.Fatalf("poll: %d %s", rec.Code, rec.Body.String())
	}
	if rec := phoneChatPost(srv, "/api/phone/chat/close", `{"pane":1}`, tok); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	// trocar a visão do PC não vale pelo celular
	for _, p := range []string{"/api/phone/chat/view", "/api/phone/chat/default", "/api/chat/view", "/api/chat/poll"} {
		if rec := phoneChatPost(srv, p, `{"pane":1,"mode":"chat"}`, tok); rec.Code != http.StatusNotFound {
			t.Fatalf("%s deveria ser 404 no celular: %d", p, rec.Code)
		}
	}
}
