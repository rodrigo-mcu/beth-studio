package main

// voicetts.go — ler a resposta do agente com uma voz da ElevenLabs (celular, "Voz da leitura").
//
//	GET  /api/voice/tts/voices            -> {"configured":bool,"voices":[ttsVoice]}
//	POST /api/voice/tts {text,voice,model} -> audio/mpeg
//
// A chave é a do provedor ElevenLabs (Voz e IA › Provedores) e nunca sai do Go: quem fala com a
// ElevenLabs é este PC. A voz escolhida fica no aparelho. Texto lido nunca vai a log.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ttsProvider = "elevenlabs"
	ttsMaxRunes = 1200 // a página manda blocos de poucas frases
	ttsMaxPages = 5
	ttsFormat   = "mp3_44100_64"
)

// O celular escolhe entre estes; outro modelo é recusado.
var ttsModels = map[string]bool{"eleven_flash_v2_5": true, "eleven_v4": true}

var ttsVoiceID = regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`)

type ttsVoice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Gender     string `json:"gender,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Portuguese bool   `json:"portuguese,omitempty"`
	Own        bool   `json:"own,omitempty"` // clonada ou criada pelo dono da conta
}

// ttsError traduz os erros que a ElevenLabs só distingue no corpo (a cota esgotada e a falta de
// permissão chegam como 400, 401 ou 403).
func ttsError(status int, body []byte) error {
	b := strings.ToLower(string(body))
	switch {
	case strings.Contains(b, "quota_exceeded"):
		return errors.New("acabaram os créditos da ElevenLabs")
	case strings.Contains(b, "missing_permissions"):
		return errors.New("a chave da ElevenLabs não tem permissão: libere Text to Speech e leitura de Voices")
	case strings.Contains(b, "subscription_required"), strings.Contains(b, "paid_plan_required"), status == http.StatusPaymentRequired:
		return errors.New("esta voz ou modelo pede um plano pago da ElevenLabs")
	case strings.Contains(b, "voice_not_found"):
		return errors.New("esta voz não existe mais na sua conta da ElevenLabs; escolha outra")
	}
	return friendlyError("ElevenLabs", status, body, nil)
}

func (pc providerCall) ttsDo(ctx context.Context, req *http.Request) ([]byte, error) {
	pc.auth(req)
	resp, err := pc.client.Do(req.WithContext(ctx))
	if err != nil {
		return nil, friendlyError("ElevenLabs", 0, nil, err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(http.MaxBytesReader(nil, resp.Body, 16<<20)); err != nil {
		return nil, friendlyError("ElevenLabs", 0, nil, err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, ttsError(resp.StatusCode, buf.Bytes())
	}
	return buf.Bytes(), nil
}

// ttsVoices: as vozes da conta, em português primeiro.
func (pc providerCall) ttsVoices(ctx context.Context) ([]ttsVoice, error) {
	base := strings.TrimSuffix(pc.base(), "/v1") + "/v2/voices"
	out := []ttsVoice{}
	next := ""
	for page := 0; page < ttsMaxPages; page++ {
		q := url.Values{"page_size": {"100"}, "include_total_count": {"false"}}
		if next != "" {
			q.Set("next_page_token", next)
		}
		req, err := http.NewRequest(http.MethodGet, base+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		body, err := pc.ttsDo(ctx, req)
		if err != nil {
			return nil, err
		}
		var r struct {
			Voices []struct {
				ID       string            `json:"voice_id"`
				Name     string            `json:"name"`
				Category string            `json:"category"`
				Labels   map[string]string `json:"labels"`
				Verified []struct {
					Language string `json:"language"`
				} `json:"verified_languages"`
			} `json:"voices"`
			More bool   `json:"has_more"`
			Next string `json:"next_page_token"`
		}
		if err := json.Unmarshal(body, &r); err != nil {
			return nil, errors.New("a ElevenLabs respondeu algo que não entendi")
		}
		for _, v := range r.Voices {
			if !ttsVoiceID.MatchString(v.ID) {
				continue
			}
			pt := strings.HasPrefix(strings.ToLower(v.Labels["language"]), "pt")
			for _, l := range v.Verified {
				pt = pt || strings.HasPrefix(strings.ToLower(l.Language), "pt")
			}
			out = append(out, ttsVoice{ID: v.ID, Name: v.Name, Gender: v.Labels["gender"], Accent: v.Labels["accent"],
				Portuguese: pt, Own: v.Category == "cloned" || v.Category == "generated"})
		}
		if next = r.Next; !r.More || next == "" {
			break
		}
	}
	rank := func(v ttsVoice) int {
		switch {
		case v.Own:
			return 0
		case v.Portuguese:
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := rank(out[i]), rank(out[j]); a != b {
			return a < b
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (pc providerCall) ttsSpeak(ctx context.Context, text, voice, model string) ([]byte, error) {
	payload, _ := json.Marshal(map[string]any{"text": text, "model_id": model, "language_code": "pt"})
	req, err := http.NewRequest(http.MethodPost, pc.base()+"/text-to-speech/"+url.PathEscape(voice)+"?output_format="+ttsFormat, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/mpeg")
	return pc.ttsDo(ctx, req)
}

func (s *server) serveVoiceTTS(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, err error) { writeJSON(w, code, map[string]string{"error": err.Error()}) }
	if r.URL.Path == "/api/voice/tts/voices" {
		if r.Method != http.MethodGet {
			fail(http.StatusMethodNotAllowed, errors.New("método não permitido"))
			return
		}
		pc, err := settings.callFor(ttsProvider)
		if err != nil { // sem chave: a página explica onde cadastrar
			writeJSON(w, http.StatusOK, map[string]any{"configured": false, "voices": []ttsVoice{}})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		vs, err := pc.ttsVoices(ctx)
		if err != nil {
			fail(http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"configured": true, "voices": vs})
		return
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, errors.New("método não permitido"))
		return
	}
	if s.hub.readOnly { // gasta créditos: como transcrever
		fail(http.StatusForbidden, errors.New("modo somente leitura"))
		return
	}
	var req struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
		Model string `json:"model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		fail(http.StatusBadRequest, errors.New("pedido inválido"))
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	n := utf8.RuneCountInString(req.Text)
	if n == 0 || n > ttsMaxRunes || !ttsVoiceID.MatchString(req.Voice) || !ttsModels[req.Model] {
		fail(http.StatusBadRequest, errors.New("texto, voz ou modelo inválido"))
		return
	}
	pc, err := settings.callFor(ttsProvider)
	if err != nil {
		fail(http.StatusBadRequest, errors.New("falta a chave da ElevenLabs no PC"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	start := time.Now()
	audio, err := pc.ttsSpeak(ctx, req.Text, req.Voice, req.Model)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("voz: leitura ElevenLabs falhou caracteres=%d: %v", n, err)
		}
		fail(http.StatusBadGateway, err)
		return
	}
	log.Printf("voz: leitura ElevenLabs caracteres=%d modelo=%s ms=%d", n, req.Model, time.Since(start).Milliseconds())
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(audio)
}
