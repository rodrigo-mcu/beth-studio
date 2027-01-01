package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"bethstudio-web/phonelink"
)

// O registro do Windows pode dizer que .mjs é text/plain (editores fazem isso) e, com nosniff,
// o navegador recusa o módulo do leitor de PDF.
func init() { _ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8") }

func phoneOpAllowed(op string) bool {
	switch op {
	case "list", "watch", "scroll", "send", "paste", "menu_pick":
		return true
	default:
		return false
	}
}

// phoneVoiceView é o que o celular pode ver. Sem endereço de provedor e sem chave:
// o áudio sobe para este PC, e a transcrição acontece aqui.
func phoneVoiceView() map[string]any {
	v := settings.voice()
	prefix := true
	if v.PrefixEnabled != nil {
		prefix = *v.PrefixEnabled
	}
	return map[string]any{
		"settings": map[string]any{
			"privacy_ack":         v.PrivacyAck,
			"llm_enabled":         v.LLMEnabled,
			"prefix_enabled":      prefix,
			"prefix_text":         v.PrefixText,
			"correct_timeout_sec": v.CorrectTimeoutSec,
		},
	}
}

// phoneStatic: o app do celular (frontend/dist/phone, build própria). É
// público porque não tem dado nenhum: os terminais e a voz só vêm por /api e
// /ws, que pedem a senha. Nada do Studio do PC é servido neste domínio.
var phoneStatic http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(currentUI().FS, "phone")
	if err != nil {
		http.Error(w, "app do celular indisponível", http.StatusInternalServerError)
		return
	}
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
})

func phonePublicFile(p string) bool {
	switch p {
	case "/", "/index.html", "/manifest.webmanifest", "/sw.js":
		return true
	}
	return strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/icons/")
}

func servePhoneStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	h := w.Header()
	switch {
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		// nome com hash: nunca muda
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasPrefix(r.URL.Path, "/icons/"):
		h.Set("Cache-Control", "public, max-age=86400")
	default:
		h.Set("Cache-Control", "no-cache")
	}
	if r.URL.Path == "/manifest.webmanifest" {
		h.Set("Content-Type", "application/manifest+json")
	}
	if r.URL.Path == "/index.html" {
		http.Redirect(w, r, "/", http.StatusMovedPermanently)
		return
	}
	phoneStatic.ServeHTTP(w, r)
}

func (s *server) servePhonePublic(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == remoteBase || strings.HasPrefix(r.URL.Path, remoteBase+"/") {
		s.serveRemote(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	// same-origin: com no-referrer o navegador manda "Origin: null" nos POSTs
	// da própria página, e a checagem de origem recusaria tudo.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Permissions-Policy", "microphone=(self), camera=(), geolocation=()")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; media-src 'self' blob:; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")

	// Pedido que muda algo, ou o WebSocket, só da própria página.
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || r.URL.Path == "/ws" {
		if !remoteOriginOK(r) {
			notePhoneWSRefused(r, "origem")
			http.Error(w, "origem inválida", http.StatusForbidden)
			return
		}
	}
	if r.URL.Path == "/api/phone/login" && r.Method == http.MethodGet {
		// a tela de entrada pergunta se precisa do campo de código
		writeJSON(w, http.StatusOK, map[string]bool{"code": phoneNeedsCode()})
		return
	}
	if r.URL.Path == "/api/phone/login" && r.Method == http.MethodPost {
		s.servePhoneLogin(w, r)
		return
	}
	if r.URL.Path == "/api/phone/logout" && r.Method == http.MethodPost {
		for _, tok := range phoneTokens(r) {
			phone.logout(tok)
		}
		iaDropDevices(phone.deviceAlive)
		setPhoneCookie(w, "", -1)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if r.URL.Path == "/api/phone/pair" && r.Method == http.MethodPost {
		s.servePhonePair(w, r)
		return
	}
	if r.URL.Path == "/api/phone/resume" && r.Method == http.MethodPost {
		s.servePhoneResume(w, r)
		return
	}
	if phonePublicFile(r.URL.Path) {
		servePhoneStatic(w, r)
		return
	}
	device, authed := phone.authenticate(r)
	if !authed {
		notePhoneWSRefused(r, "sessao")
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
			http.Error(w, "login", http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
		return
	}
	s.servePhoneAuthed(w, r, device)
}

func (s *server) servePhoneLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	token, err := phone.login(phoneClientIP(r), r.UserAgent(), req.Password, req.Code)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	setPhoneCookie(w, token, phoneCookieMaxAge)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// servePhonePair troca o token do link mágico (que vem no # da URL e a página
// manda no corpo) por uma sessão de aparelho novo.
func (s *server) servePhonePair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	token, err := phone.pairRedeem(phoneClientIP(r), r.UserAgent(), strings.TrimSpace(req.Token))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	setPhoneCookie(w, token, phoneCookieMaxAge)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// servePhoneResume: o app nativo guarda no cofre do aparelho a sessão que
// ganhou no pareamento por QR code e, dentro do WebView, a troca pelo cookie
// HttpOnly (que só nasce numa resposta do servidor). Não cria sessão nova:
// só confirma uma que já vale; errar conta nas travas do login.
func (s *server) servePhoneResume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	tok := strings.TrimSpace(req.Token)
	if err := phone.resume(phoneClientIP(r), tok); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	setPhoneCookie(w, tok, phoneCookieMaxAge)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) servePhoneAuthed(w http.ResponseWriter, r *http.Request, device string) {
	switch {
	case r.URL.Path == "/ws":
		s.serveWSWith(w, r, func(c *client) { c.phone = true; c.device = device })
	case r.URL.Path == "/api/phone/me":
		// renova o cookie: a validade (90 dias) conta do último uso
		if tok, ok := phone.validToken(r); ok {
			setPhoneCookie(w, tok, phoneCookieMaxAge)
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case r.URL.Path == "/api/phone/hogs/kill" && r.Method == http.MethodPost:
		// fuga de memória no PC (mem_leak.go): encerrar pelo celular
		var body struct {
			ID string `json:"id"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || !(strings.HasPrefix(body.ID, "mem|") || strings.HasPrefix(body.ID, "storm|") || strings.HasPrefix(body.ID, "orphans|")) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pedido inválido"})
			return
		}
		if strings.HasPrefix(body.ID, "orphans|") { // órfãos acumulando (proc_orphans.go)
			if err := orphanAction(body.ID, "kill", "pelo celular ("+device+")"); err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		if strings.HasPrefix(body.ID, "storm|") { // muitas cópias do mesmo programa (proc_storm.go)
			g, ok := procStorms.find(body.ID)
			if !ok {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "essas cópias não estão mais na lista"})
				return
			}
			if strings.HasPrefix(strings.ToLower(g.Name), "bethstudio") {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "o Beth Studio não é encerrado por aqui"})
				return
			}
			n, err := killStorm(g)
			if err != nil {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			lifeLog(fmt.Sprintf("muitas cópias: encerradas %d pelo celular (%s): %s", n, device, stormText(g)))
			procStorms.drop(body.ID)
			s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		it, ok := memLeaks.find(body.ID)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "esse processo não está mais na lista"})
			return
		}
		if strings.HasPrefix(strings.ToLower(it.Name), "bethstudio") {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "o Beth Studio não é encerrado por aqui"})
			return
		}
		if err := chKill(it, apKey{}); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		lifeLog("fuga de memória: encerrado pelo celular (" + device + "): " + memLeakText(it))
		memLeaks.drop(body.ID)
		s.hub.publishCPUHogs(withTitles(cpuHogs.list(), s.hub.paneTitles()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case r.URL.Path == "/api/phone/restore/answer" && r.Method == http.MethodPost:
		// o WSL caiu (wsl_alert.go): Reabrir ou "Agora não" pelo celular
		var body struct {
			Distro string `json:"distro"`
			Action string `json:"action"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil || (body.Action != "reopen" && body.Action != "discard") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pedido inválido"})
			return
		}
		if s.hub.readOnly || s.hub.restore == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "a restauração não está disponível"})
			return
		}
		if distro, n := s.hub.restore.pendingWSL(); n == 0 || (body.Distro != "" && !strings.EqualFold(distro, body.Distro)) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "não há queda do WSL esperando resposta"})
			return
		}
		lifeLog("queda do WSL: resposta " + body.Action + " pelo celular (" + device + ")")
		if body.Action == "reopen" {
			if !s.hub.restore.reopenWSL() {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "já há uma restauração em andamento"})
				return
			}
		} else {
			s.hub.restore.discardWSL()
			s.hub.setRestore(map[string]any{"stage": "finished", "total": 0, "done": 0})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case r.URL.Path == "/api/phone/names":
		// Nomes que a pessoa deu às abas no Studio (pane id -> nome).
		names := settings.snapshot().PaneNames
		if names == nil {
			names = map[string]string{}
		}
		writeJSON(w, http.StatusOK, names)
	case r.URL.Path == "/api/phone/layout":
		// Abas do Studio (e as fechadas) para a grade "Todos os terminais" mostrar
		// em que aba cada terminal está. Só ids, nomes de aba e pastas.
		l := settings.snapshot().Layout
		if l == nil {
			l = &WebLayout{Tabs: []LayoutTab{}}
		}
		writeJSON(w, http.StatusOK, l)
	case r.URL.Path == "/api/phone/content":
		// Últimas linhas das telas (o "print" da grade). O celular já pode ver a
		// tela de qualquer terminal pelo WebSocket; isto só junta tudo num pedido.
		s.serveContent(w, r)
	case r.URL.Path == "/api/phone/image":
		s.servePhoneImage(w, r)
	case r.URL.Path == "/api/phone/message":
		// mensagem com confirmação: o PC cola e manda o Enter (phone_message.go)
		s.servePhoneMessage(w, r)
	case r.URL.Path == "/api/phone/commands":
		// lista do botão "/" no chat (agent_commands.go)
		s.serveAgentCommands(w, r)
	case r.URL.Path == "/api/phone/text":
		// Texto longo: grava num arquivo no PC e devolve a instrução curta;
		// o celular é quem cola (como o Falar no desktop).
		s.servePasteText(w, r)
	case r.URL.Path == "/api/phone/launchers" || r.URL.Path == "/api/phone/launch":
		// Atalhos de agentes (launchers.go): o celular só escolhe um atalho do PC.
		s.servePhoneLaunchers(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/voice"):
		s.servePhoneVoice(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/phone/chat/"):
		// chat nativo (phone_chat.go): só leitura da conversa de um terminal
		s.servePhoneChat(w, r)
	case strings.HasPrefix(r.URL.Path, phoneIARoute):
		s.servePhoneIA(w, r, device) // conversa com IA (phone_ia.go)
	case strings.HasPrefix(r.URL.Path, phonePanelRoute):
		s.servePhonePanel(w, r) // o Painel (phone_panel.go): só leitura
	case r.URL.Path == phoneSSHListRoute:
		// servidores SSH salvos no PC (phone_ssh.go): nome e endereço, nunca credencial
		servePhoneSSHList(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/phone/file/"):
		// arquivo que o agente citou na conversa (phone_files.go): só leitura
		servePhoneFile(w, r)
	default:
		http.NotFound(w, r)
	}
}

// servePhoneImage guarda a imagem neste PC (como colar imagem no Studio) e
// devolve o link, sem colar: o celular põe o link no rascunho e só o Enviar
// manda para o terminal.
func (s *server) servePhoneImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	pane, err := strconv.Atoi(r.URL.Query().Get("pane_id"))
	if err != nil || pane < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pane_id inválido"})
		return
	}
	ctype := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if !allowedImageTypes[ctype] {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "tipo de imagem não aceito: " + ctype})
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPasteBytes))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "imagem grande demais (máx. 25 MB)"})
		return
	}
	if len(data) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "imagem vazia"})
		return
	}
	path, _, _, err := savePastedImage(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "text": markdownImageLink(path, s.hub.paneLooksWSL(pane))})
}

func (s *server) servePhoneVoice(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/voice":
		if r.Method != http.MethodGet {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, phoneVoiceView())
	case "/api/voice/transcribe":
		if r.Method != http.MethodPost {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		s.serveTranscribe(w, r)
	case "/api/voice/correct":
		if r.Method != http.MethodPost {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		s.serveVoice(w, r)
	case "/api/voice/tts", "/api/voice/tts/voices", "/api/voice/tts/choice":
		s.serveVoiceTTS(w, r) // voicetts.go
	case "/api/voice/tts/key":
		s.serveVoiceTTSKey(w, r) // só grava; /api/voice/key continua fora do celular
	case "/api/voice/settings":
		s.servePhonePrivacy(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *server) servePhonePrivacy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PrivacyAck bool `json:"privacy_ack"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	v := settings.voice()
	v.PrivacyAck = req.PrivacyAck
	if err := settings.setVoice(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, phoneVoiceView())
}

func (s *server) servePhoneSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, phoneSetupView())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	code, err := phonelink.ParseCode(req.Code)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	pw := strings.TrimSpace(req.Password)
	if pw != "" {
		if err := phone.setPassword(pw); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	} else if !phone.hasPassword() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "crie a senha do celular"})
		return
	}
	phoneCF.leaveForProxy()
	if err := phone.setLink(code.Domain, code.Secret); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	phoneLink.set("connecting", "")
	kickPhoneLink()
	writeJSON(w, http.StatusOK, phoneSetupView())
}

func phoneSetupView() map[string]any {
	domain, ok := phone.configured()
	link, detail := phoneLinkView()
	return map[string]any{"domain": domain, "configured": ok, "link": link, "detail": detail, "mode": map[bool]string{true: "cloudflare", false: "proxy"}[phoneCFMode()],
		"totp_ready": remote.hasTOTP(), "totp_on": phoneNeedsCode()}
}

// servePhoneTOTP: POST {on} liga ou desliga o código do autenticador no login
// do celular (só no PC). Ligar exige o autenticador já cadastrado.
func (s *server) servePhoneTOTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		On bool `json:"on"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return
	}
	if req.On && !remote.hasTOTP() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cadastre o autenticador primeiro"})
		return
	}
	v := "off"
	if req.On {
		v = ""
	}
	if err := secrets.set("phone_totp", v); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	remoteLog("celular: código do autenticador %s no PC", map[bool]string{true: "ligado", false: "desligado"}[req.On])
	writeJSON(w, http.StatusOK, phoneSetupView())
}

// notePhoneWSRefused: o celular tenta de novo sozinho e só mostra "Sem conexão";
// o motivo fica no events.log, sem a sessão.
func notePhoneWSRefused(r *http.Request, why string) {
	if r.URL.Path != "/ws" {
		return
	}
	actions.add("ws!celular"+why, fmt.Sprintf("WS recusado tipo=celular motivo=%s sessoes_no_pedido=%d", why, len(phoneTokens(r))), 0)
}
