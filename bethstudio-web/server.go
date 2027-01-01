package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	tokenHeader  = "X-BethStudio-Token"
	maxDataBytes = 4 << 20 // send/paste payload limit
)

type server struct {
	token string
	// ponteToken: o que vai no ponte.json e no ponte-wsl.json. Só abre os
	// caminhos de agente da ponte (ponteAgentPaths), nunca o resto da API.
	ponteToken string
	port       int
	origin     string // http://127.0.0.1:<port>
	devOrigin  string
	cookieName string
	hub        *hub
	static     http.Handler
}

func newServer(token string, port int, devOrigin string, h *hub) http.Handler {
	s := &server{
		token:      token,
		ponteToken: randomToken(),
		port:       port,
		origin:     fmt.Sprintf("http://127.0.0.1:%d", port),
		devOrigin:  strings.TrimRight(strings.TrimSpace(devOrigin), "/"),
		cookieName: fmt.Sprintf("bethstudio_web_%d", port),
		hub:        h,
		static: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.FileServer(http.FS(currentUI().FS)).ServeHTTP(w, r)
		}),
	}
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	watchHTTP(w, r, s.serveLocal) // http_watch.go: lento, 5xx e panic nos logs
}

func (s *server) serveLocal(w http.ResponseWriter, r *http.Request) {
	// DNS-rebinding guard: only our own loopback host names.
	host := r.Host
	if host != fmt.Sprintf("127.0.0.1:%d", s.port) && host != fmt.Sprintf("localhost:%d", s.port) {
		http.Error(w, "host inválido", http.StatusForbidden)
		return
	}
	if o := r.Header.Get("Origin"); o != "" && !s.originOK(o) {
		http.Error(w, "origem inválida", http.StatusForbidden)
		return
	}
	// A página e os arquivos dela (JS, CSS, ícone) não levam o token. O
	// WebKit do macOS não manda o cookie de volta nesses pedidos, e a tela
	// ficava vazia. O token continua obrigatório na API e no WebSocket.
	if isPageAsset(r.URL.Path) {
		s.serveAsset(w, r)
		return
	}
	fromQuery, ok := s.tokenOK(r)
	if !ok && s.ponteTokenOK(r) {
		s.servePonteAgent(w, r) // ponte_tela.go
		return
	}
	if !ok {
		http.Error(w, "token ausente ou inválido", http.StatusUnauthorized)
		return
	}

	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer") // the token travels in the first URL
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", fmt.Sprintf(
		"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; "+
			"font-src 'self' data:; media-src 'self' blob:; connect-src 'self' ws://127.0.0.1:%d ws://localhost:%d; frame-ancestors 'none'",
		s.port, s.port))

	if fromQuery {
		// Module scripts and CSS loaded by index.html carry no token; a
		// strict, HttpOnly, per-port cookie covers them.
		s.setPageCookie(w)
	}

	s.route(w, r, "")
}

// setPageCookie: cookie da porta (HttpOnly, SameSite=Strict) com o token.
func (s *server) setPageCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName, Value: s.token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

// route: as rotas do Studio. remoteKey != "" quando o pedido veio do Studio
// remoto (remote_gate.go), que já conferiu login, origem e o que só existe no PC.
func (s *server) route(w http.ResponseWriter, r *http.Request, remoteKey string) {
	// SSH salvo / porta serial (docs/INTEGRATION-ssh.md)
	if strings.HasPrefix(r.URL.Path, "/api/ssh/") {
		s.serveSSH(w, r)
		return
	}
	if r.URL.Path == "/api/ui-prefs" { // ui_origin.go
		s.serveUIPrefs(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/serial/") {
		s.serveSerial(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/term/") {
		s.serveTerm(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/host/") {
		s.serveHost(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/vps/") {
		s.serveVPS(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/pausa" || strings.HasPrefix(r.URL.Path, "/api/pausa/") {
		s.servePausa(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/chat" || strings.HasPrefix(r.URL.Path, "/api/chat/") {
		s.serveChat(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/busca-sessoes" || strings.HasPrefix(r.URL.Path, "/api/busca-sessoes/") {
		s.serveSessionSearch(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/msgqueue" || strings.HasPrefix(r.URL.Path, "/api/msgqueue/") {
		s.serveMsgQueue(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/parados" || strings.HasPrefix(r.URL.Path, "/api/parados/") {
		s.serveIdlePanes(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/limite-parados" || strings.HasPrefix(r.URL.Path, "/api/limite-parados/") {
		s.serveLimitStopped(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/hibernate" || strings.HasPrefix(r.URL.Path, "/api/hibernate/") {
		s.serveHibernate(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/automations" || strings.HasPrefix(r.URL.Path, "/api/automations/") {
		s.serveAutomations(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/ponte" || strings.HasPrefix(r.URL.Path, "/api/ponte/") {
		s.servePonte(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/temp-clean" || r.URL.Path == "/api/temp-clean/run" {
		s.serveTempClean(w, r, remoteKey)
		return
	}
	if r.URL.Path == configBackupsRoute || strings.HasPrefix(r.URL.Path, configBackupsRoute+"/") {
		s.serveConfigBackups(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/debug/pprof/") {
		// perfil de CPU e memória do próprio Studio (só no PC, com o token)
		if remoteKey != "" {
			http.NotFound(w, r)
			return
		}
		servePprof(w, r)
		return
	}
	if r.URL.Path == "/api/claude-accounts" || strings.HasPrefix(r.URL.Path, "/api/claude-accounts/") {
		serveClaudeAccounts(w, r, remoteKey)
		return
	}
	if r.URL.Path == "/api/claude-studio" || strings.HasPrefix(r.URL.Path, "/api/claude-studio/") {
		s.serveClaudeStudio(w, r, remoteKey)
		return
	}
	if r.URL.Path == agentGroupsRoute || strings.HasPrefix(r.URL.Path, agentGroupsRoute+"/") {
		s.serveAgentGroups(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/ai-accounts/") {
		serveAIAccountsHidden(w, r, remoteKey)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/db/") {
		s.serveDB(w, r)
		return
	}
	if r.URL.Path == iaChatRoute || strings.HasPrefix(r.URL.Path, iaChatRoute+"/") {
		s.serveIAChat(w, r, remoteKey)
		return
	}
	if phoneDevicesPath(r.URL.Path) {
		s.servePhoneDevices(w, r, remoteKey)
		return
	}
	switch r.URL.Path {
	case "/ws":
		if remoteKey != "" {
			s.serveWSWith(w, r, func(c *client) { c.remote = remoteKey })
		} else {
			s.serveWS(w, r, false)
		}
	case "/api/phone/commands":
		// a página do celular aberta no PC (teste local): mesma lista do botão "/"
		s.serveAgentCommands(w, r)
	case "/api/phone/message":
		// idem (teste local): o mesmo que o WebSocket já permite
		s.servePhoneMessage(w, r)
	case "/api/phone/cloudflare":
		s.servePhoneCloudflare(w, r)
	case "/api/admin-shell":
		s.serveAdminShell(w, r)
	case "/api/phone/totp":
		s.servePhoneTOTP(w, r)
	case phoneSSHConfigRoute:
		servePhoneSSHConfig(w, r, remoteKey)
	case "/api/phone/setup":
		s.servePhoneSetup(w, r)
	case "/api/remote", "/api/remote/totp", "/api/remote/revoke":
		s.serveRemoteAdmin(w, r)
	case "/healthz":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	case "/api/paste-image", "/api/paste-file":
		s.servePaste(w, r)
	case "/api/paste-text":
		s.servePasteText(w, r)
	case "/api/paste-clipboard":
		if remoteKey != "" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "colar arquivo do Explorer só no computador"})
			return
		}
		s.servePasteClipboard(w, r)
	case "/api/settings/ui-css":
		s.serveUICSS(w, r)
	case "/api/voice", "/api/voice/settings", "/api/voice/key", "/api/voice/test", "/api/voice/models",
		"/api/voice/account/start", "/api/voice/account/poll", "/api/voice/account/logout",
		"/api/voice/open-keys", "/api/voice/correct", "/api/voice/transcribe",
		"/api/voice/open-pricing", "/api/voice/catalog", "/api/voice/sample", "/api/voice/tech-vocab":
		s.serveVoice(w, r)
	case "/api/voice/tts", "/api/voice/tts/voices", "/api/voice/tts/choice":
		s.serveVoiceTTS(w, r) // voicetts.go
	case "/api/voice/tts/kokoro":
		s.serveKokoro(w, r, remoteKey) // kokoro.go; baixar e remover não existem no celular
	case "/api/ai-usage", "/api/ai-usage/export", "/api/ai-usage/open":
		serveAIUsage(w, r)
	case "/api/usage-limits":
		serveUsageLimits(w, r)
	case "/api/ai-accounts":
		serveAIAccounts(w, r)
	case "/api/log":
		serveUILog(w, r)
	case "/api/log/event":
		servePageEvent(w, r)
	case "/api/open-link":
		serveOpenLink(w, r)
	case "/api/local-file":
		serveLocalFile(w, r)
	case "/api/local-file/open-default":
		serveOpenLocalFileDefault(w, r)
	case "/api/local-file/save-as":
		serveLocalFileSaveAs(w, r)
	case "/api/editor/window":
		serveEditorWindow(w, r)
	case "/api/local-file/reveal":
		serveLocalFileReveal(w, r)
	case "/api/local-file/write":
		serveLocalFileWrite(w, r)
	case "/api/local-file/create":
		serveLocalFileCreate(w, r)
	case "/api/local-file/open-dialog":
		serveLocalFileOpenDialog(w, r)
	case "/api/notes", "/api/notes/read", "/api/notes/save", "/api/notes/delete":
		serveNotes(w, r)
	case "/api/pick-folder":
		servePickFolder(w, r)
	case "/api/local-fs/list", "/api/local-fs/mkdir", "/api/local-fs/remove", "/api/local-fs/reveal":
		s.serveLocalFS(w, r)
	case "/api/worktree":
		serveWorktree(w, r)
	case "/api/worktree/diff":
		serveWorktreeDiff(w, r)
	case "/api/tasks", "/api/tasks/config", "/api/tasks/create", "/api/tasks/open", "/api/tasks/archive",
		"/api/tasks/issue", "/api/tasks/ship/info", "/api/tasks/ship", "/api/tasks/ask-message", "/api/tasks/agent-message":
		s.serveGitTasks(w, r)
	case "/api/pane/clear", "/api/pane/agent-restart", "/api/pane/usage":
		s.servePaneClear(w, r)
	case "/api/pane/agent-handoff":
		s.serveAgentHandoff(w, r)
	case "/api/pane/agent-rename":
		s.serveAgentRename(w, r)
	case "/api/pane/scrollback", "/api/pane/scrollback/save":
		s.servePaneScrollback(w, r)
	case "/api/pane/screenshot/save":
		s.servePaneScreenshotSave(w, r)
	case "/api/sysmon":
		s.serveSysmon(w, r)
	case "/api/typing-meter":
		serveTypingMeter(w, r) // typing_meter.go
	case "/api/sysmon/lite":
		serveSysLite(w, r)
	case "/api/home":
		s.serveHome(w, r)
	case "/api/settings/window":
		s.serveSettingsWindow(w, r, remoteKey)
	case "/api/sysmon/window":
		s.serveSysmonWindow(w, r)
	case "/api/about":
		s.serveAbout(w, r)
	case "/api/update/check":
		s.serveUpdateCheck(w, r, remoteKey)
	case "/api/update/apply-ui":
		s.serveUpdateApplyUI(w, r, remoteKey)
	case "/api/update/prepare-setup":
		s.serveUpdatePrepareSetup(w, r, remoteKey)
	case "/api/update/open-setup":
		s.serveUpdateOpenSetup(w, r, remoteKey)
	case "/api/perf/defender", "/api/perf/defender/apply", "/api/perf/defender/remove", "/api/perf/defender/folders", "/api/perf/defender/open-security":
		s.servePerfDefender(w, r, remoteKey)
	case "/api/diag":
		// diagnostico da UI (--diag): so' vai para o log
		b, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
		log.Printf("diag: %s", b)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/api/wsl/running":
		serveWSLRunning(w, r)
	case "/api/cpu-limit", "/api/cpu-limit/set", "/api/cpu-limit/off":
		s.serveCPULimit(w, r)
	case "/api/ram-limit", "/api/ram-limit/set", "/api/ram-limit/off":
		s.serveRAMLimit(w, r)
	case "/api/launchers":
		s.serveLaunchers(w, r)
	case "/api/agents/installed":
		s.serveAgentsInstalled(w, r)
	case "/api/agent-procs", "/api/agent-procs/kill", "/api/agent-procs/ignore", "/api/agent-procs/snooze", "/api/agent-procs/settings":
		s.serveAgentProcs(w, r)
	case "/api/cpu-hogs", "/api/cpu-hogs/kill", "/api/cpu-hogs/ignore", "/api/cpu-hogs/snooze", "/api/cpu-hogs/settings":
		s.serveCPUHogs(w, r)
	case "/api/agent-resume", "/api/agent-resume/settings", "/api/agent-resume/run", "/api/agent-resume/dismiss", "/api/agent-resume/setup":
		s.serveAgentResume(w, r)
	case "/api/agent-phase", "/api/agent-phase/setup":
		s.serveAgentPhase(w, r)
	case "/api/mcp-catalog", "/api/mcp-catalog/save", "/api/mcp-catalog/apply":
		s.serveMCPCatalog(w, r)
	case "/api/papeis", "/api/papeis/save", "/api/papeis/comando", "/api/papeis/instrucao", "/api/papeis/nota":
		s.servePapeis(w, r)
	case "/api/restore/pending":
		restorePendingHandler(s.hub, s.hub.readOnly, s.hub.pendingDeps).ServeHTTP(w, r)
	case "/api/start", "/api/start/recreate", "/api/start/tabs-done":
		s.serveStart(w, r)
	case "/api/restore/answer":
		restoreAnswerHandler(s.hub, s.hub.readOnly).ServeHTTP(w, r)
	case "/api/wsl-init/test":
		wslInitTestHandler(settings, s.hub.readOnly, func(distro string, cfg WSLInitCfg) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
				defer cancel()
				(&hubRestoreEnv{h: s.hub}).TestInit(ctx, distro, cfg)
			}()
		}).ServeHTTP(w, r)
	case "/api/wsl/memory":
		s.serveWSLMemory(w, r)
	case "/api/wsl/panel", "/api/wsl/panel/action", "/api/wsl/panel/log", "/api/wsl/panel/limits":
		s.serveWSLPanel(w, r) // Configurações → WSL2 (wsl_panel.go)
	case "/api/wsl-init":
		wslInitHandler(settings, listWSLDistros, s.hub.readOnly).ServeHTTP(w, r)
	case "/api/content":
		s.serveContent(w, r)
	case "/api/themes", "/api/fonts", "/api/settings", "/api/settings/default", "/api/settings/pane",
		"/api/favorites/theme", "/api/favorites/font", "/api/layout", "/api/settings/ui", "/api/settings/clear-panes", "/api/settings/sidebar", "/api/settings/pane-names", "/api/settings/search-shortcut", "/api/settings/paste-image-preview":
		s.serveAPI(w, r)
	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			s.serveIndex(w)
			return
		}
		s.static.ServeHTTP(w, r)
	}
}

// isPageAsset: o HTML, o JS, o CSS e o ícone. Nada disso fala com o host.
func isPageAsset(path string) bool {
	switch path {
	case "/", "/index.html", "/favicon.ico":
		return true
	}
	if strings.HasPrefix(path, "/assets/") {
		return true
	}
	// As logos da página. O WebKit não manda o cookie nesses pedidos.
	return strings.HasPrefix(path, "/bethstudio-") && strings.HasSuffix(path, ".png")
}

func (s *server) serveAsset(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", fmt.Sprintf(
		"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; "+
			"font-src 'self' data:; media-src 'self' blob:; connect-src 'self' ws://127.0.0.1:%d ws://localhost:%d; frame-ancestors 'none'",
		s.port, s.port))
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		// A página abre com ?t=<token>: é aqui que nasce o cookie da porta.
		// O <img src="/api/local-file?..."> e o link de baixar não mandam
		// o header do token; sem o cookie, a pré-visualização de imagem dava
		// 401 ("Não foi possível mostrar a imagem").
		if fromQuery, ok := s.tokenOK(r); ok && fromQuery {
			s.setPageCookie(w)
		}
		h.Set("Referrer-Policy", "no-referrer") // o token veio na URL
		s.serveIndex(w)
		return
	}
	s.static.ServeHTTP(w, r)
}

func (s *server) originOK(o string) bool {
	o = strings.TrimRight(o, "/")
	if o == s.origin || o == fmt.Sprintf("http://localhost:%d", s.port) {
		return true
	}
	return s.devOrigin != "" && o == s.devOrigin
}

// tokenOK accepts the token from ?t=, the X-BethStudio-Token header, or the
// per-port cookie set on the first authenticated page load.
func (s *server) tokenOK(r *http.Request) (fromQuery bool, ok bool) {
	eq := func(v string) bool {
		return v != "" && subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1
	}
	if eq(r.URL.Query().Get("t")) {
		return true, true
	}
	if eq(r.Header.Get(tokenHeader)) {
		return false, true
	}
	if c, err := r.Cookie(s.cookieName); err == nil && eq(c.Value) {
		return false, true
	}
	return false, false
}

// clientRequest is what the browser may send. Only these ops are relayed,
// and they are re-encoded (never passed through raw).
type clientRequest struct {
	Op      string `json:"op"`
	PaneID  *int   `json:"pane_id"`
	PaneIDs []int  `json:"pane_ids"`
	// watch: panes de pane_ids que a página observa sem mostrar
	BackgroundIDs []int   `json:"background_ids"`
	Data          *string `json:"data"`
	Offset        *int    `json:"offset"`
	ShellID       string  `json:"shell_id"`
	Window        *int    `json:"window_id"`
	Cwd           *string `json:"cwd"`
	ReqID         string  `json:"request_id"`
	Cols          *int    `json:"cols"`
	Rows          *int    `json:"rows"`
	Kind          string  `json:"kind"`   // spawn_tool: ssh | serial
	ID            string  `json:"id"`     // spawn_tool: id do host/perfil salvo
	Distro        string  `json:"distro"` // spawn: distro WSL (so' para shells wsl.*)
	// mouse (patch 0204): kind = press|release|move
	Button string `json:"button"`
	X      *int   `json:"x"`
	Y      *int   `json:"y"`
	Shift  bool   `json:"shift"`
	Ctrl   bool   `json:"ctrl"`
	Alt    bool   `json:"alt"`
	// readAt: quando a mensagem saiu do WebSocket (medição da digitação)
	readAt time.Time
}

var (
	shellIDRe = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)
	reqIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func (s *server) serveWS(w http.ResponseWriter, r *http.Request, phoneClient bool) {
	s.serveWSWith(w, r, func(c *client) { c.phone = phoneClient })
}

func (s *server) serveWSWith(w http.ResponseWriter, r *http.Request, setup func(*client)) {
	if r.Header.Get("Origin") == "" {
		http.Error(w, "origem ausente", http.StatusForbidden)
		return
	}
	conn, rw, err := wsUpgrade(w, r)
	if err != nil {
		log.Printf("ws: upgrade: %v", err)
		return
	}
	defer conn.Close()

	c := s.hub.add()
	s.hub.mu.Lock() // remoteCount/dropRemote leem estes campos com o lock
	setup(c)
	s.hub.mu.Unlock()
	defer s.hub.remove(c)
	kind := "pc"
	if c.phone {
		kind = "celular"
	} else if c.remote != "" {
		kind = "remoto"
	}
	connected := time.Now()
	actions.add("ws+"+kind, "WS conectou tipo="+kind, 0)
	defer func() {
		why, _ := c.why.Load().(string)
		actions.add("ws-"+kind+why, fmt.Sprintf("WS desconectou tipo=%s motivo=%s aberta_s=%d", kind, orDash(why), int(time.Since(connected).Seconds())), 0)
	}()

	var wmu sync.Mutex
	write := func(op byte, data []byte) error {
		defer slowOp(slowStep, "etapa=escreve_na_pagina bytes=%d", len(data))()
		wmu.Lock()
		defer wmu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return wsWriteFrame(rw.Writer, op, data)
	}
	sendErr := func(msg string) {
		b, _ := json.Marshal(map[string]string{"ev": "error", "message": msg})
		c.enqueue(b)
	}

	// Writer: hub -> browser, plus a keepalive ping.
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-c.gone:
				_ = conn.Close()
				return
			case m := <-c.out:
				if err := write(wsOpText, m); err != nil {
					c.because("escrita_falhou")
					c.close()
					return
				}
				c.echoWritten(m) // typing_meter.go
			case <-t.C:
				if c.remote != "" && !remote.touchKey(c.remote) {
					c.because("sessao_remota_encerrada")
					c.close()
					return
				}
				if c.device != "" && !phone.deviceAlive(c.device) {
					c.because("aparelho_revogado")
					c.close()
					return
				}
				if err := write(wsOpPing, nil); err != nil {
					c.because("ping_falhou")
					c.close()
					return
				}
			}
		}
	}()

	c.because(s.readLoop(conn, rw.Reader, c, write, sendErr))
}

// readLoop devolve por que a leitura acabou (para o events.log).
func (s *server) readLoop(conn net.Conn, rd *bufio.Reader, c *client, write func(byte, []byte) error, sendErr func(string)) string {
	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		m, err := wsReadMessage(rd)
		readAt := time.Now()
		if err != nil {
			var ne net.Error
			switch {
			case errors.Is(err, io.EOF):
				return "conexao_fechada"
			case errors.As(err, &ne) && ne.Timeout():
				return "90s_sem_resposta"
			}
			return "leitura_falhou"
		}
		switch m.Op {
		case wsOpClose:
			_ = write(wsOpClose, []byte{0x03, 0xe8})
			return "pagina_fechou"
		case wsOpPing:
			_ = write(wsOpPong, m.Data)
			continue
		case wsOpPong:
			continue
		case wsOpText, wsOpBinary:
		default:
			continue
		}
		var req clientRequest
		if err := json.Unmarshal(m.Data, &req); err != nil {
			sendErr("requisição inválida")
			continue
		}
		req.readAt = readAt
		s.handle(c, req, sendErr)
	}
}

func (s *server) handle(c *client, req clientRequest, sendErr func(string)) {
	if c.phone && !phoneOpAllowed(req.Op) {
		sendErr("operação não disponível no celular")
		return
	}
	// Studio remoto não muda o tamanho dos terminais no host: a janela nativa
	// e o Studio no PC ficariam do tamanho da tela do notebook.
	if c.remote != "" && req.Op == "resize" {
		return
	}
	b := s.hub.bridge
	// Janela SFTP não sobe a ponte. Sem isto, o WebSocket da página (list)
	// chama write num bridge nil e derruba a requisição.
	if b == nil {
		switch req.Op {
		case "list", "watch", "scroll":
			return
		default:
			sendErr("esta janela não está ligada ao Beth Studio")
			return
		}
	}
	// Requisicoes que chegam antes de a ponte subir (a pagina conecta
	// primeiro): list/watch/scroll/shells sao descartadas sem erro (a ponte
	// recebe tudo no resync); acoes do usuario ganham uma mensagem clara.
	quiet := func(err error) {
		if err != nil && !errors.Is(err, errBridgeDown) {
			sendErr(err.Error())
		}
	}
	userErr := func(err error) {
		if errors.Is(err, errBridgeDown) {
			sendErr(msgConnecting)
			return
		}
		sendErr(err.Error())
	}
	switch req.Op {
	case "list":
		// antes da ponte subir: descarta (ela manda a lista ao subir)
		quiet(b.write(map[string]any{"op": "list"}))
	case "watch":
		ids := make([]int, 0, len(req.PaneIDs)+1)
		seen := map[int]bool{}
		add := func(id int) {
			if id >= 0 && !seen[id] && len(ids) < 16 {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		for _, id := range req.PaneIDs {
			add(id)
		}
		if req.PaneID != nil {
			add(*req.PaneID)
		}
		s.hub.setWatch(c, ids, req.BackgroundIDs...)
	case "scroll":
		// Scrollback view (patch 0171): allowed in --read-only, it only
		// changes what the bridge shows, never the pane.
		if req.PaneID == nil || *req.PaneID < 0 || req.Offset == nil || *req.Offset < 0 || *req.Offset > 1_000_000 {
			sendErr("scroll: pane_id e offset (0..1000000) são obrigatórios")
			return
		}
		s.hub.noteScroll(*req.PaneID, *req.Offset) // reaplicado quando a ponte subir
		quiet(b.write(map[string]any{"op": "scroll", "pane_id": *req.PaneID, "offset": *req.Offset}))
	case "separate":
		// Tira o pane do split NO HOST e poe numa aba propria da mesma janela
		// (patch 0182). Nada e' encerrado; depois o web pode ajustar o tamanho.
		if s.hub.readOnly {
			sendErr("modo somente leitura: separar desabilitado")
			return
		}
		if req.PaneID == nil || *req.PaneID < 0 {
			sendErr("separate: pane_id inválido")
			return
		}
		actions.add(fmt.Sprintf("separate%d", *req.PaneID), fmt.Sprintf("ACAO separar_terminal pane=%d", *req.PaneID), 0)
		log.Printf("separate: separar o terminal %d do split no Beth Studio, pedido pela interface web", *req.PaneID)
		if err := b.write(map[string]any{"op": "separate", "pane_id": *req.PaneID}); err != nil {
			userErr(err)
		}
	case "kill":
		// Encerra o processo do terminal NO HOST (patch 0180). So' pelo
		// "Encerrar terminal…" confirmado na UI; fechar aba/visualizacao
		// nunca chega aqui.
		if s.hub.readOnly {
			sendErr("modo somente leitura: encerrar terminal desabilitado")
			return
		}
		if req.PaneID == nil || *req.PaneID < 0 {
			sendErr("kill: pane_id inválido")
			return
		}
		actions.add(fmt.Sprintf("kill%d", *req.PaneID), fmt.Sprintf("ACAO encerrar_terminal pane=%d", *req.PaneID), 0)
		log.Printf("kill: encerrar o terminal %d pedido pela interface web (%s)", *req.PaneID, time.Now().Format(time.RFC3339))
		if err := b.write(map[string]any{"op": "kill", "pane_id": *req.PaneID}); err != nil {
			userErr(err)
		}
	case "resize":
		// Changes the pane size IN THE HOST (patch 0178; the GUI shows it
		// too). The bridge only accepts panes alone in their host tab.
		if s.hub.readOnly {
			sendErr("modo somente leitura: redimensionar desabilitado")
			return
		}
		if req.PaneID == nil || *req.PaneID < 0 || req.Cols == nil || req.Rows == nil ||
			*req.Cols < 10 || *req.Cols > 500 || *req.Rows < 4 || *req.Rows > 300 {
			sendErr("resize: pane_id ≥ 0, cols 10–500 e rows 4–300")
			return
		}
		actions.add(fmt.Sprintf("resize%d", *req.PaneID), fmt.Sprintf("ACAO resize pane=%d cols=%d linhas=%d", *req.PaneID, *req.Cols, *req.Rows), 0)
		if err := b.write(map[string]any{"op": "resize", "pane_id": *req.PaneID, "cols": *req.Cols, "rows": *req.Rows}); err != nil {
			userErr(err)
		}
	case "shells":
		quiet(b.write(map[string]any{"op": "shells"}))
	case "dismiss_agent":
		if req.PaneID == nil || *req.PaneID < 0 {
			sendErr("pane_id obrigatório")
			return
		}
		s.hub.dismissAgent(*req.PaneID)
	case "spawn":
		// Starts a real terminal in the host (patch 0176).
		if s.hub.readOnly {
			sendErr("modo somente leitura: criar terminal desabilitado")
			return
		}
		if !shellIDRe.MatchString(req.ShellID) {
			sendErr("spawn: shell_id inválido")
			return
		}
		actions.add("spawn"+req.ShellID, "ACAO abrir_terminal tipo="+req.ShellID, 0)
		out := map[string]any{"op": "spawn", "shell_id": req.ShellID}
		if req.ReqID != "" {
			if !reqIDRe.MatchString(req.ReqID) {
				sendErr("spawn: request_id inválido")
				return
			}
			out["request_id"] = req.ReqID
		}
		if req.Window != nil {
			if *req.Window < 0 {
				sendErr("spawn: window_id inválido")
				return
			}
			out["window_id"] = *req.Window
		}
		if req.Cwd != nil && *req.Cwd != "" {
			if len(*req.Cwd) > 1024 || strings.ContainsRune(*req.Cwd, 0) {
				sendErr("spawn: cwd inválido")
				return
			}
			out["cwd"] = *req.Cwd
		}
		if req.Distro != "" {
			if !distroRe.MatchString(req.Distro) {
				sendErr("spawn: distro inválida")
				return
			}
			out["distro"] = req.Distro
		}
		send := func() {
			s.hub.noteSpawn(req.ReqID, req.ShellID)
			if err := b.write(out); err != nil {
				userErr(err)
			}
		}
		// Terminal WSL com a distro parada: espera ela responder (e a pasta existir)
		// em vez de correr contra a VM fria (wsl_ready.go).
		if gate := s.hub.wslGate; gate != nil && strings.HasPrefix(req.ShellID, "wsl.") {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				distro := wslDistroForShell(req.ShellID, req.Distro, listWSLDistros(), defaultWSLDistro())
				if distro != "" {
					if err := gate.Ensure(ctx, distro); err != nil {
						sendErr(spawnErrorWithRequest(req.ReqID, err))
						return
					}
					if cwd, _ := out["cwd"].(string); strings.HasPrefix(cwd, "/") && !gate.WaitDir(ctx, distro, cwd) {
						delete(out, "cwd") // a pasta nao apareceu: abre na home
					}
				}
				send()
			}()
			return
		}
		send()
	case "spawn_tool":
		// Terminal de ferramenta no host (SSH salvo / porta serial). O comando
		// e' montado pela ponte a partir de kind + id validados.
		if s.hub.readOnly {
			sendErr("modo somente leitura: criar terminal desabilitado")
			return
		}
		msg, shellID, err := toolSpawnMessage(req.Kind, req.ID, req.ReqID, req.Window)
		if err != nil {
			sendErr(toolSpawnError(req.ReqID, err))
			return
		}
		s.hub.noteSpawn(req.ReqID, shellID)
		if err := b.write(msg); err != nil {
			userErr(err)
		}
	case "send", "paste":
		if s.hub.readOnly {
			sendErr("modo somente leitura: entrada desabilitada")
			return
		}
		if req.PaneID == nil || *req.PaneID < 0 || req.Data == nil {
			sendErr("pane_id e data são obrigatórios")
			return
		}
		if len(*req.Data) == 0 {
			return
		}
		if len(*req.Data) > maxDataBytes {
			sendErr("texto grande demais")
			return
		}
		// hibernate.go: enquanto o agente sai ou volta, o texto cairia no shell
		if s.hub.hib != nil && *req.Data != "\x03" && s.hub.hib.InputBlocked(*req.PaneID) {
			sendErr(msgHibBlocked)
			return
		}
		if req.Op == "paste" {
			actions.add(fmt.Sprintf("paste%d", *req.PaneID), fmt.Sprintf("ACAO colagem pane=%d bytes=%d", *req.PaneID, len(*req.Data)), len(*req.Data))
		}
		if err := b.write(map[string]any{"op": req.Op, "pane_id": *req.PaneID, "data": *req.Data}); err != nil {
			userErr(err)
		} else if req.Op == "send" && !req.readAt.IsZero() {
			typing.keyWritten(*req.PaneID, req.readAt, time.Now()) // typing_meter.go
		}
	case "menu_pick":
		// Opção de um menu do agente tocada no celular (agent_menu.go).
		if s.hub.readOnly {
			sendErr("modo somente leitura: entrada desabilitada")
			return
		}
		if req.PaneID == nil || *req.PaneID < 0 || (req.Data == nil && req.Kind == "") {
			sendErr("pane_id e data são obrigatórios")
			return
		}
		if s.hub.hib != nil && s.hub.hib.InputBlocked(*req.PaneID) {
			sendErr(msgHibBlocked)
			return
		}
		pane, kind, label := *req.PaneID, req.Kind, ""
		if req.Data != nil {
			label = *req.Data
		}
		go func() {
			done, err := s.hub.menuPick(pane, kind, label, req.ID, func(data string) error {
				return b.write(map[string]any{"op": "send", "pane_id": pane, "data": data})
			})
			res := "ok"
			if err != nil {
				res = fmt.Sprintf("falhou motivo=%q", err.Error())
			}
			// sem o rótulo: é conteúdo da conversa
			actions.add(fmt.Sprintf("menu%d%s", pane, res), fmt.Sprintf("ACAO menu pane=%d tipo=%s %s", pane, orDash(kind), res), 0)
			out := map[string]any{"ev": "menu_pick", "pane_id": pane, "ok": err == nil, "label": label}
			if req.ID != "" {
				out["id"], out["done"] = req.ID, done
			}
			if err != nil {
				msg := err.Error()
				if errors.Is(err, errBridgeDown) {
					msg = msgConnecting
				}
				out["error"] = msg
			}
			if bb, e := json.Marshal(out); e == nil {
				c.enqueue(bb)
			}
		}()
	case "mouse":
		// Clique/roda para um programa em tela cheia que ligou o mouse
		// (patch 0204). O host codifica do jeito que o programa pediu.
		if s.hub.readOnly {
			return
		}
		msg, err := mouseMessage(req)
		if err != nil {
			sendErr(err.Error())
			return
		}
		quiet(b.write(msg))
	default:
		sendErr("operação desconhecida: " + req.Op)
	}
}
