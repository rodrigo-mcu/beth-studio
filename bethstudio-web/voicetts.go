package main

// voicetts.go — ler a resposta do agente com a voz de um serviço (celular, "Voz da leitura").
//
//	GET  /api/voice/tts/voices?provider=x            -> {"provider","configured","voices":[ttsVoice]}
//	POST /api/voice/tts {provider,text,voice,model} -> audio/mpeg (Kokoro: audio/wav)
//	GET/POST /api/voice/tts/choice                   -> {"saved","choice":ReadingVoice,"kokoro":kokoroStatus}
//	POST /api/voice/tts/key {provider,key}           -> {"provider","configured":true}
//
// Serviços: ElevenLabs, Fish Audio e Mistral. A chave é a do provedor (Configurações › Ouvir respostas)
// e nunca sai do Go: quem fala com o serviço é este PC. A voz escolhida é uma só para o PC e os celulares. Texto
// lido nunca vai a log. O Kokoro (kokoro.go) é o único que lê neste PC, sem chave.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ttsDefault  = "elevenlabs" // página antiga não manda o provedor
	ttsMaxRunes = 1200         // a página manda blocos de poucas frases
	ttsMaxPages = 5
	ttsFormat   = "mp3_44100_64"
	// O serviço recusou. Não pode ser 502: a Cloudflare, no caminho do celular, troca a resposta
	// pela página de erro dela e a pessoa só via "HTTP 502", sem o motivo.
	ttsUpstream = http.StatusUnprocessableEntity
)

// O celular escolhe entre estes; outro provedor ou modelo é recusado.
var ttsModels = map[string][]string{
	"elevenlabs": {"eleven_flash_v2_5", "eleven_v4"},
	"fishaudio":  {"s3-pro"},
	"mistral":    {"voxtral-mini-tts-3-1", "voxtral-mini-tts-3-0"},
	kokoroID:     {kokoroModel},
}

// ElevenLabs e Fish: letras e números; Mistral: voice_480, gb_jane_neutral ou uuid.
var ttsVoiceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{3,63}$`)

// Colchetes e <|...|> são comandos de emoção ou de locutor nesses serviços; no texto do agente, não.
var ttsPlain = strings.NewReplacer("[", "(", "]", ")", "<|", " ", "|>", " ")

type ttsVoice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Gender     string `json:"gender,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Portuguese bool   `json:"portuguese,omitempty"`
	Own        bool   `json:"own,omitempty"` // clonada ou criada pelo dono da conta
	Community  bool   `json:"community,omitempty"` // publicada por outro usuário do serviço
}

// ttsError traduz os erros que os serviços só distinguem no corpo (na ElevenLabs, a cota esgotada
// e a falta de permissão chegam como 400, 401 ou 403).
func ttsError(name string, status int, body []byte) error {
	b := strings.ToLower(string(body))
	switch {
	case strings.Contains(b, "quota_exceeded"):
		return fmt.Errorf("acabaram os créditos da %s", name)
	case strings.Contains(b, "missing_permissions"):
		return fmt.Errorf("a chave da %s não tem permissão: libere Text to Speech e leitura de Voices", name)
	case strings.Contains(b, "subscription_required"), strings.Contains(b, "paid_plan_required"):
		return fmt.Errorf("esta voz ou modelo pede um plano pago da %s", name)
	case status == http.StatusPaymentRequired:
		return fmt.Errorf("falta saldo ou plano pago na sua conta da %s; coloque crédito no site dela", name)
	case strings.Contains(b, "voice_not_found"), strings.Contains(b, "reference not found"):
		return fmt.Errorf("esta voz não existe mais na %s; escolha outra", name)
	}
	return friendlyError(name, status, body, nil)
}

func (pc providerCall) ttsDo(ctx context.Context, req *http.Request) ([]byte, error) {
	pc.auth(req)
	resp, err := pc.client.Do(req.WithContext(ctx))
	if err != nil {
		return nil, friendlyError(pc.def.Name, 0, nil, err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(http.MaxBytesReader(nil, resp.Body, 16<<20)); err != nil {
		return nil, friendlyError(pc.def.Name, 0, nil, err)
	}
	if resp.StatusCode/100 != 2 {
		return nil, ttsError(pc.def.Name, resp.StatusCode, buf.Bytes())
	}
	return buf.Bytes(), nil
}

// ttsGet: GET com resposta JSON.
func (pc providerCall) ttsGet(ctx context.Context, target string, q url.Values, out any) error {
	req, err := http.NewRequest(http.MethodGet, target+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	body, err := pc.ttsDo(ctx, req)
	if err != nil {
		return err
	}
	if json.Unmarshal(body, out) != nil {
		return fmt.Errorf("a %s respondeu algo que não entendi", pc.def.Name)
	}
	return nil
}

func ttsPortuguese(langs ...string) bool {
	for _, l := range langs {
		if strings.HasPrefix(strings.ToLower(l), "pt") {
			return true
		}
	}
	return false
}

// ttsVoices: as vozes da conta; as do dono primeiro, depois as em português.
func (pc providerCall) ttsVoices(ctx context.Context) ([]ttsVoice, error) {
	list := map[string]func(context.Context) ([]ttsVoice, error){
		"elevenlabs": pc.elevenVoices, "fishaudio": pc.fishVoices, "mistral": pc.mistralVoices,
	}[pc.def.ID]
	all, err := list(ctx)
	if err != nil {
		return nil, err
	}
	out, seen := []ttsVoice{}, map[string]bool{}
	for _, v := range all {
		if ttsVoiceID.MatchString(v.ID) && !seen[v.ID] {
			seen[v.ID] = true
			out = append(out, v)
		}
	}
	rank := func(v ttsVoice) int {
		switch {
		case v.Own:
			return 0
		case v.Portuguese && !v.Community:
			return 1
		case v.Portuguese:
			return 2
		}
		return 3
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.Community && b.Community { // já vêm por avaliação
			return false
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out, nil
}

func (pc providerCall) elevenVoices(ctx context.Context) ([]ttsVoice, error) {
	var out []ttsVoice
	next := ""
	for page := 0; page < ttsMaxPages; page++ {
		q := url.Values{"page_size": {"100"}, "include_total_count": {"false"}}
		if next != "" {
			q.Set("next_page_token", next)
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
		if err := pc.ttsGet(ctx, strings.TrimSuffix(pc.base(), "/v1")+"/v2/voices", q, &r); err != nil {
			return nil, err
		}
		for _, v := range r.Voices {
			langs := []string{v.Labels["language"]}
			for _, l := range v.Verified {
				langs = append(langs, l.Language)
			}
			out = append(out, ttsVoice{ID: v.ID, Name: v.Name, Gender: v.Labels["gender"], Accent: v.Labels["accent"],
				Portuguese: ttsPortuguese(langs...), Own: v.Category == "cloned" || v.Category == "generated"})
		}
		if next = r.Next; !r.More || next == "" {
			break
		}
	}
	return out, nil
}

// fishVoices: as da conta e as públicas em português (a biblioteca inteira é grande demais). As
// públicas sem licença da Fish são da comunidade.
func (pc providerCall) fishVoices(ctx context.Context) ([]ttsVoice, error) {
	var out []ttsVoice
	for _, src := range []url.Values{
		{"self": {"true"}},
		{"language": {"pt"}, "licensed": {"true"}},
		{"language": {"pt"}},
		{"language": {"pt"}, "page_number": {"2"}},
	} {
		own := src.Get("self") == "true"
		src.Set("page_size", "100")
		var r struct {
			Items []struct {
				ID        string   `json:"_id"`
				Type      string   `json:"type"`
				Title     string   `json:"title"`
				State     string   `json:"state"`
				Tags      []string `json:"tags"`
				Languages []string `json:"languages"`
				Licensed  bool     `json:"licensed"`
			} `json:"items"`
		}
		if err := pc.ttsGet(ctx, pc.base()+"/model", src, &r); err != nil {
			return nil, err
		}
		for _, v := range r.Items {
			if v.Type != "tts" || v.State != "trained" {
				continue
			}
			gender := ""
			for _, t := range v.Tags {
				if t = strings.ToLower(t); t == "male" || t == "female" {
					gender = t
				}
			}
			out = append(out, ttsVoice{ID: v.ID, Name: v.Title, Gender: gender, Portuguese: ttsPortuguese(v.Languages...),
				Own: own, Community: !own && !v.Licensed})
		}
	}
	return out, nil
}

func (pc providerCall) mistralVoices(ctx context.Context) ([]ttsVoice, error) {
	var out []ttsVoice
	next := ""
	for page := 0; page < ttsMaxPages; page++ {
		q := url.Values{"page_size": {"100"}}
		if next != "" {
			q.Set("page_token", next)
		}
		var r struct {
			Data []struct {
				ID        string   `json:"id"`
				Name      string   `json:"name"`
				Type      string   `json:"type"`
				Gender    string   `json:"gender"`
				Languages []string `json:"languages"`
			} `json:"data"`
			Next string `json:"next_page_token"`
		}
		if err := pc.ttsGet(ctx, strings.TrimSuffix(pc.base(), "/v1")+"/v2/audio/voices", q, &r); err != nil {
			return nil, err
		}
		for _, v := range r.Data {
			out = append(out, ttsVoice{ID: v.ID, Name: v.Name, Gender: strings.ToLower(v.Gender), Accent: strings.Join(v.Languages, ", "),
				Portuguese: ttsPortuguese(v.Languages...), Own: v.Type == "custom"})
		}
		if next = r.Next; next == "" {
			break
		}
	}
	for i := range out {
		if out[i].Portuguese { // "português" já diz
			out[i].Accent = ""
		}
	}
	return out, nil
}

// ttsSpeak devolve MP3.
func (pc providerCall) ttsSpeak(ctx context.Context, text, voice, model string) ([]byte, error) {
	var target string
	var payload map[string]any
	switch pc.def.ID {
	case "fishaudio":
		target = pc.base() + "/v1/tts"
		payload = map[string]any{"text": text, "reference_id": voice, "language": "pt-BR", "format": "mp3", "mp3_bitrate": 64}
	case "mistral":
		target = pc.base() + "/audio/speech"
		payload = map[string]any{"model": model, "input": text, "voice_id": voice, "language": "pt", "response_format": "mp3"}
	default:
		target = pc.base() + "/text-to-speech/" + url.PathEscape(voice) + "?output_format=" + ttsFormat
		payload = map[string]any{"text": text, "model_id": model, "language_code": "pt"}
	}
	data, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if pc.def.ID == "fishaudio" {
		req.Header.Set("model", model)
	}
	body, err := pc.ttsDo(ctx, req)
	if err != nil || pc.def.ID != "mistral" {
		return body, err
	}
	var r struct {
		Audio string `json:"audio_data"`
	}
	if json.Unmarshal(body, &r) == nil {
		if mp3, err := base64.StdEncoding.DecodeString(r.Audio); err == nil && len(mp3) > 0 {
			return mp3, nil
		}
	}
	return nil, errors.New("a Mistral respondeu algo que não entendi")
}

// Chave de API: uma linha de ASCII visível.
var ttsKeyRe = regexp.MustCompile(`^[!-~]{16,512}$`)

// serveVoiceTTSKey: o celular cadastra ou troca a chave de um serviço de leitura. Só grava depois
// que o serviço a aceita; não apaga, não devolve a chave nem parte dela, e ela nunca vai a log.
func (s *server) serveVoiceTTSKey(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	if s.hub.readOnly {
		fail(http.StatusForbidden, "modo somente leitura")
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Key      string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		fail(http.StatusBadRequest, "pedido inválido")
		return
	}
	def, ok := providerByID(req.Provider)
	if !ok || ttsModels[req.Provider] == nil {
		fail(http.StatusBadRequest, "serviço de voz desconhecido")
		return
	}
	req.Key = strings.TrimSpace(req.Key)
	if !ttsKeyRe.MatchString(req.Key) {
		fail(http.StatusBadRequest, "isto não parece uma chave de API; copie a chave inteira e cole de novo")
		return
	}
	pc := providerCall{def: def, prefs: settings.voice().Providers[req.Provider], client: &http.Client{}, key: req.Key}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if _, err := pc.ttsVoices(ctx); err != nil {
		log.Printf("voz: chave de %s enviada pelo celular não foi aceita", def.Name)
		// a resposta do serviço pode repetir a chave
		fail(ttsUpstream, strings.ReplaceAll(err.Error(), req.Key, "***"))
		return
	}
	if err := secrets.set(req.Provider, req.Key); err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	log.Printf("voz: chave de %s gravada pelo celular", def.Name)
	writeJSON(w, http.StatusOK, map[string]any{"provider": req.Provider, "configured": true})
}

// ReadingPick: a voz escolhida num serviço.
type ReadingPick struct {
	Voice string `json:"voice"`
	Name  string `json:"name"`
	Model string `json:"model"`
}

// ReadingVoice: quem lê ("device" = a voz de cada aparelho) e a voz guardada de cada serviço.
type ReadingVoice struct {
	Engine string                 `json:"engine"`
	Picks  map[string]ReadingPick `json:"picks"`
}

func (v ReadingVoice) check() error {
	for id, p := range v.Picks {
		if !slices.Contains(ttsModels[id], p.Model) || (p.Voice != "" && !ttsVoiceID.MatchString(p.Voice)) || utf8.RuneCountInString(p.Name) > 200 {
			return errors.New("voz ou modelo inválido")
		}
	}
	if v.Engine != "device" && v.Picks[v.Engine].Voice == "" {
		return errors.New("escolha uma voz deste serviço")
	}
	return nil
}

func (st *settingsStore) readingVoice() (v ReadingVoice, saved bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.ReadingVoice == nil {
		return ReadingVoice{Engine: "device", Picks: map[string]ReadingPick{}}, false
	}
	return *st.s.ReadingVoice, true
}

func (st *settingsStore) setReadingVoice(v ReadingVoice) error {
	if err := v.check(); err != nil {
		return err
	}
	if v.Picks == nil {
		v.Picks = map[string]ReadingPick{}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.ReadingVoice = &v
	return st.saveLocked()
}

func (s *server) serveReadingChoice(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var v ReadingVoice
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&v)
		if err != nil {
			err = errors.New("pedido inválido")
		} else {
			err = settings.setReadingVoice(v)
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "método não permitido"})
		return
	}
	v, saved := settings.readingVoice()
	// programa antigo não manda "kokoro": a página não oferece a opção
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "choice": v, "kokoro": kokoro.status()})
}

func (s *server) serveVoiceTTS(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, err error) { writeJSON(w, code, map[string]string{"error": err.Error()}) }
	if r.URL.Path == "/api/voice/tts/choice" {
		s.serveReadingChoice(w, r)
		return
	}
	if r.URL.Path == "/api/voice/tts/voices" {
		if r.Method != http.MethodGet {
			fail(http.StatusMethodNotAllowed, errors.New("método não permitido"))
			return
		}
		id := r.URL.Query().Get("provider")
		if id == "" {
			id = ttsDefault
		}
		if ttsModels[id] == nil {
			fail(http.StatusBadRequest, errors.New("serviço de voz desconhecido"))
			return
		}
		if id == kokoroID { // configured = baixado
			writeJSON(w, http.StatusOK, map[string]any{"provider": id, "configured": kokoro.status().State == "ready", "voices": kokoroVoiceList()})
			return
		}
		pc, err := settings.callFor(id)
		if err != nil { // sem chave: a página explica onde cadastrar
			writeJSON(w, http.StatusOK, map[string]any{"provider": id, "configured": false, "voices": []ttsVoice{}})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		vs, err := pc.ttsVoices(ctx)
		if err != nil {
			if r.Context().Err() == nil {
				log.Printf("voz: lista de vozes de %s falhou: %v", id, err)
			}
			fail(ttsUpstream, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"provider": id, "configured": true, "voices": vs})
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
		Provider string `json:"provider"`
		Text     string `json:"text"`
		Voice    string `json:"voice"`
		Model    string `json:"model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		fail(http.StatusBadRequest, errors.New("pedido inválido"))
		return
	}
	if req.Provider == "" {
		req.Provider = ttsDefault
	}
	req.Text = strings.TrimSpace(ttsPlain.Replace(req.Text))
	n := utf8.RuneCountInString(req.Text)
	if n == 0 || n > ttsMaxRunes || !ttsVoiceID.MatchString(req.Voice) || !slices.Contains(ttsModels[req.Provider], req.Model) {
		fail(http.StatusBadRequest, errors.New("texto, voz ou modelo inválido"))
		return
	}
	speak := func(ctx context.Context) ([]byte, error) { return kokoro.speak(ctx, req.Text, req.Voice) }
	mime := "audio/wav"
	if req.Provider != kokoroID {
		pc, err := settings.callFor(req.Provider)
		if err != nil {
			fail(http.StatusBadRequest, fmt.Errorf("falta a chave da %s no PC", pc.def.Name))
			return
		}
		speak = func(ctx context.Context) ([]byte, error) { return pc.ttsSpeak(ctx, req.Text, req.Voice, req.Model) }
		mime = "audio/mpeg"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	start := time.Now()
	audio, err := speak(ctx)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("voz: leitura %s falhou caracteres=%d: %v", req.Provider, n, err)
		}
		fail(ttsUpstream, err)
		return
	}
	log.Printf("voz: leitura %s caracteres=%d modelo=%s ms=%d", req.Provider, n, req.Model, time.Since(start).Milliseconds())
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(audio)
}
