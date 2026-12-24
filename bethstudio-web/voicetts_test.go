package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const ttsFakeKey = "chave-FALSA-de-teste"

func ttsFixture(t *testing.T, h http.HandlerFunc) *server {
	t.Helper()
	withVoiceStores(t)
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	v := settings.voice()
	v.Providers = map[string]ProviderPrefs{ttsProvider: {BaseURL: up.URL + "/v1"}}
	if err := settings.setVoice(v); err != nil {
		t.Fatal(err)
	}
	return newServer("tok", 5555, "", newHub(false)).(*server)
}

func ttsCall(s *server, method, path, body string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	s.servePhoneVoice(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rr
}

func TestTTSVoicesOrderAndNoKey(t *testing.T) {
	s := ttsFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/voices" || r.Header.Get("xi-api-key") != ttsFakeKey {
			t.Errorf("pedido %s", r.URL.Path)
		}
		if r.URL.Query().Get("next_page_token") == "" {
			_, _ = io.WriteString(w, `{"voices":[{"voice_id":"aaaaaaaa1","name":"Zoe","category":"premade","labels":{"gender":"female"}},{"voice_id":"../x","name":"ruim"}],"has_more":true,"next_page_token":"p2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"voices":[{"voice_id":"bbbbbbbb1","name":"Ana","category":"premade","verified_languages":[{"language":"pt"}]},{"voice_id":"cccccccc1","name":"Minha","category":"cloned"}],"has_more":false}`)
	})
	if rr := ttsCall(s, "GET", "/api/voice/tts/voices", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"configured":false`) {
		t.Fatalf("sem chave: %d %s", rr.Code, rr.Body)
	}
	_ = secrets.set(ttsProvider, ttsFakeKey)
	rr := ttsCall(s, "GET", "/api/voice/tts/voices", "")
	var got struct{ Voices []ttsVoice }
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if len(got.Voices) != 3 || got.Voices[0].Name != "Minha" || got.Voices[1].Name != "Ana" || !got.Voices[1].Portuguese || got.Voices[2].Gender != "female" {
		t.Fatalf("vozes %+v", got.Voices)
	}
	if strings.Contains(rr.Body.String(), ttsFakeKey) {
		t.Fatal("a chave vazou")
	}
}

func TestTTSSpeak(t *testing.T) {
	calls, status, reply := 0, 200, "ID3audio"
	s := ttsFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		if r.URL.Path != "/v1/text-to-speech/aaaaaaaa1" || b["text"] != "Olá." || b["model_id"] != "eleven_flash_v2_5" {
			t.Errorf("pedido %s %v", r.URL.Path, b)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	ok := `{"text":" Olá. ","voice":"aaaaaaaa1","model":"eleven_flash_v2_5"}`
	if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 400 || calls != 0 {
		t.Fatalf("sem chave: %d", rr.Code)
	}
	_ = secrets.set(ttsProvider, ttsFakeKey)
	if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 200 || rr.Header().Get("Content-Type") != "audio/mpeg" || rr.Body.String() != "ID3audio" {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	for _, bad := range []string{
		`{"text":"","voice":"aaaaaaaa1","model":"eleven_flash_v2_5"}`,
		`{"text":"a","voice":"../../user","model":"eleven_flash_v2_5"}`,
		`{"text":"a","voice":"aaaaaaaa1","model":"outro"}`,
		`{"text":"` + strings.Repeat("a", ttsMaxRunes+1) + `","voice":"aaaaaaaa1","model":"eleven_flash_v2_5"}`,
	} {
		if rr := ttsCall(s, "POST", "/api/voice/tts", bad); rr.Code != 400 {
			t.Errorf("aceitou %.60s: %d", bad, rr.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("pedido inválido chegou à ElevenLabs (%d)", calls)
	}
	for body, want := range map[string]string{
		`{"detail":{"status":"quota_exceeded"}}`:      "créditos",
		`{"detail":{"status":"missing_permissions"}}`: "permissão",
		`{"detail":{"status":"voice_not_found"}}`:     "escolha outra",
		`{"detail":"x"}`:                              "recusou a chave",
	} {
		status, reply = 401, body
		if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 502 || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("%s: %d %s", body, rr.Code, rr.Body)
		}
	}
	s.hub.readOnly = true
	if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 403 {
		t.Fatalf("somente leitura: %d", rr.Code)
	}
}
