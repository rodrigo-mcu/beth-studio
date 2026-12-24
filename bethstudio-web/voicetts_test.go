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
	v.Providers = map[string]ProviderPrefs{"elevenlabs": {BaseURL: up.URL + "/v1"}, "mistral": {BaseURL: up.URL + "/v1"}, "fishaudio": {BaseURL: up.URL}}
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
	_ = secrets.set("elevenlabs", ttsFakeKey)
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
	_ = secrets.set("elevenlabs", ttsFakeKey)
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
		if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 422 || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("%s: %d %s", body, rr.Code, rr.Body)
		}
	}
	s.hub.readOnly = true
	if rr := ttsCall(s, "POST", "/api/voice/tts", ok); rr.Code != 403 {
		t.Fatalf("somente leitura: %d", rr.Code)
	}
}

func TestTTSFishAndMistral(t *testing.T) {
	s := ttsFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ttsFakeKey {
			t.Errorf("sem chave em %s", r.URL.Path)
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/model":
			switch {
			case q.Get("self") == "true":
				_, _ = io.WriteString(w, `{"items":[{"_id":"aaaa1111","type":"tts","state":"trained","title":"Minha"},{"_id":"aaaa2222","type":"tts","state":"training","title":"Treinando"}]}`)
			case q.Get("language") != "pt":
				t.Errorf("busca sem idioma: %v", q)
			case q.Get("licensed") == "true":
				_, _ = io.WriteString(w, `{"items":[{"_id":"cccc1111","type":"tts","state":"trained","title":"Oficial","languages":["pt"],"licensed":true,"tags":["Female"]}]}`)
			case q.Get("page_number") == "2":
				_, _ = io.WriteString(w, `{"items":[]}`)
			default:
				_, _ = io.WriteString(w, `{"items":[{"_id":"bbbb2222","type":"tts","state":"trained","title":"Zeca","languages":["pt"]},{"_id":"bbbb1111","type":"tts","state":"trained","title":"Bia","languages":["pt"]},{"_id":"cccc1111","type":"tts","state":"trained","title":"Oficial","languages":["pt"],"licensed":true}]}`)
			}
		case "/v2/audio/voices":
			if q.Get("page_token") == "" {
				_, _ = io.WriteString(w, `{"data":[{"id":"gb_jane_neutral","name":"Jane","type":"preset","languages":["en"]}],"next_page_token":"p2"}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"voice_480","name":"Gabriela","type":"preset","gender":"female","languages":["pt"]}],"next_page_token":null}`)
		case "/v1/tts":
			if r.Header.Get("model") != "s3-pro" || b["reference_id"] != "aaaa1111" || b["text"] != "(rindo) Olá." {
				t.Errorf("fish %s %v", r.Header.Get("model"), b)
			}
			_, _ = io.WriteString(w, "ID3fish")
		case "/v1/audio/speech":
			if b["model"] != "voxtral-mini-tts-3-0" || b["voice_id"] != "voice_480" || b["language"] != "pt" {
				t.Errorf("mistral %v", b)
			}
			_, _ = io.WriteString(w, `{"audio_data":"SUQzbWlzdHJhbA=="}`)
		default:
			t.Errorf("pedido %s", r.URL.Path)
		}
	})
	_ = secrets.set("fishaudio", ttsFakeKey)
	_ = secrets.set("mistral", ttsFakeKey)
	for id, want := range map[string]string{"fishaudio": "Minha Oficial Zeca Bia", "mistral": "Gabriela Jane"} {
		rr := ttsCall(s, "GET", "/api/voice/tts/voices?provider="+id, "")
		var got struct {
			Provider string
			Voices   []ttsVoice
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &got)
		names := []string{}
		for _, v := range got.Voices {
			names = append(names, v.Name)
		}
		if got.Provider != id || strings.Join(names, " ") != want {
			t.Errorf("%s: %v %s", id, names, rr.Body)
		}
	}
	for body, want := range map[string]string{
		`{"provider":"fishaudio","text":"[rindo] Olá.","voice":"aaaa1111","model":"s3-pro"}`:         "ID3fish",
		`{"provider":"mistral","text":"Olá.","voice":"voice_480","model":"voxtral-mini-tts-3-0"}`: "ID3mistral",
	} {
		if rr := ttsCall(s, "POST", "/api/voice/tts", body); rr.Code != 200 || rr.Body.String() != want {
			t.Errorf("%s: %d %s", body, rr.Code, rr.Body)
		}
	}
	// modelo de um serviço não vale no outro; provedor sem leitura é recusado
	for _, bad := range []string{
		`{"provider":"mistral","text":"a","voice":"voice_480","model":"s3-pro"}`,
		`{"provider":"openai","text":"a","voice":"voice_480","model":"tts-1"}`,
	} {
		if rr := ttsCall(s, "POST", "/api/voice/tts", bad); rr.Code != 400 {
			t.Errorf("aceitou %s", bad)
		}
	}
	if rr := ttsCall(s, "GET", "/api/voice/tts/voices?provider=openai", ""); rr.Code != 400 {
		t.Errorf("listou provedor sem leitura: %d", rr.Code)
	}
}

// O celular grava a chave só depois que o serviço a aceita, e nunca a recebe de volta.
func TestTTSKeyFromPhone(t *testing.T) {
	const old, bad = "chave-FALSA-anterior", "chave-FALSA-recusada"
	s := ttsFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+ttsFakeKey {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":"`+r.Header.Get("Authorization")+`"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	_ = secrets.set("mistral", old)
	_ = secrets.set("openai", old)
	post := func(provider, key string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]string{"provider": provider, "key": key})
		return ttsCall(s, "POST", "/api/voice/tts/key", string(b))
	}
	saved := func(id string) string { k, _ := secrets.get(id, nil); return k }
	if rr := post("mistral", bad); rr.Code != 422 || strings.Contains(rr.Body.String(), bad) || saved("mistral") != old {
		t.Fatalf("recusada: %d %s", rr.Code, rr.Body)
	}
	for _, c := range [][2]string{{"mistral", ""}, {"mistral", "curta"}, {"mistral", "com espaço no meio dela"}, {"openai", ttsFakeKey}, {"outro", ttsFakeKey}} {
		if rr := post(c[0], c[1]); rr.Code != 400 {
			t.Errorf("aceitou %v: %d", c, rr.Code)
		}
	}
	if saved("openai") != old || saved("mistral") != old {
		t.Fatal("pedido inválido mexeu nas chaves")
	}
	if rr := ttsCall(s, "GET", "/api/voice/tts/key", ""); rr.Code != 405 {
		t.Fatalf("GET: %d", rr.Code)
	}
	s.hub.readOnly = true
	if rr := post("mistral", ttsFakeKey); rr.Code != 403 || saved("mistral") != old {
		t.Fatalf("somente leitura: %d", rr.Code)
	}
	s.hub.readOnly = false
	if rr := post("mistral", " "+ttsFakeKey+"\n"); rr.Code != 200 || strings.Contains(rr.Body.String(), "FALSA") || saved("mistral") != ttsFakeKey {
		t.Fatalf("aceita: %d %s", rr.Code, rr.Body)
	}
}

// Sem senha do celular, a rota da chave não responde.
func TestTTSKeyNeedsPhoneLogin(t *testing.T) {
	withVoiceStores(t)
	withPhoneSession(t)
	srv := &server{hub: newHub(false)}
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, phoneReq(http.MethodPost, "/api/voice/tts/key", ""))
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("sem login: %d", rec.Code)
	}
}

// A escolha da voz é uma só: gravada pelo PC ou pelo celular, vale para os dois.
func TestReadingChoice(t *testing.T) {
	dir := withVoiceStores(t)
	s := newServer("tok", 5555, "", newHub(false)).(*server)
	const path = "/api/voice/tts/choice"
	if rr := ttsCall(s, "GET", path, ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"saved":false`) || !strings.Contains(rr.Body.String(), `"engine":"device"`) {
		t.Fatalf("vazia: %d %s", rr.Code, rr.Body)
	}
	for _, bad := range []string{
		`{"engine":"mistral","picks":{}}`,
		`{"engine":"openai","picks":{"openai":{"voice":"abcdefgh","model":"tts-1"}}}`,
		`{"engine":"device","picks":{"mistral":{"voice":"../../x","model":"voxtral-mini-tts-3-0"}}}`,
		`{"engine":"device","picks":{"mistral":{"voice":"voice_480","model":"s3-pro"}}}`,
		`lixo`,
	} {
		if rr := ttsCall(s, "POST", path, bad); rr.Code != 400 {
			t.Errorf("aceitou %s: %d", bad, rr.Code)
		}
	}
	ok := `{"engine":"mistral","picks":{"mistral":{"voice":"voice_480","name":"Gabriela","model":"voxtral-mini-tts-3-0"}}}`
	if rr := ttsCall(s, "POST", path, ok); rr.Code != 200 {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	// salvar as outras opções de voz não mexe na escolha, e ela volta do disco
	if err := settings.setVoice(settings.voice()); err != nil {
		t.Fatal(err)
	}
	settings = &settingsStore{}
	settings.load(dir)
	if v, saved := settings.readingVoice(); !saved || v.Engine != "mistral" || v.Picks["mistral"].Name != "Gabriela" {
		t.Fatalf("do disco: %+v", v)
	}
	s.hub.readOnly = true
	if rr := ttsCall(s, "POST", path, ok); rr.Code != 403 {
		t.Fatalf("somente leitura: %d", rr.Code)
	}
}
