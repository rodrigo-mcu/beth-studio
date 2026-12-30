package main

// phone_files.go — ver e salvar no celular um arquivo que o agente citou na conversa.
//
// O celular manda o caminho como está no texto do agente (POST /api/phone/chat/files) e
// recebe um código para cada arquivo que pode abrir; o GET /api/phone/file/<código> entrega o
// conteúdo, só para leitura. O que nunca depende de o celular dizer a verdade:
//   - o caminho tem de estar escrito num texto do AGENTE da conversa aberta naquele terminal
//     (o que a pessoa escreve não conta);
//   - arquivo de senha, chave ou credencial não sai, nem citado, nem por um atalho com outro nome;
//   - pasta de rede só a do WSL que está rodando: pedir "\\servidor\…" já mandaria a
//     identificação do usuário do Windows ao servidor de quem escreveu o caminho.
// O caminho não vai na URL nem em log.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	phoneFilesMax  = 40 // caminhos por pedido
	phoneFileTTL   = 6 * time.Hour
	phoneFileCodes = 2000
	phoneFileWait  = 5 * time.Second // disco ou WSL que não responde
)

// mídia que o painel do PC não mostra e o celular sim
var phoneMediaExt = map[string][2]string{
	".mp4": {"video/mp4", "video"}, ".m4v": {"video/mp4", "video"}, ".mov": {"video/quicktime", "video"}, ".webm": {"video/webm", "video"},
	".mp3": {"audio/mpeg", "audio"}, ".m4a": {"audio/mp4", "audio"}, ".aac": {"audio/aac", "audio"}, ".wav": {"audio/wav", "audio"},
	".ogg": {"audio/ogg", "audio"}, ".opus": {"audio/ogg", "audio"}, ".flac": {"audio/flac", "audio"},
	".pdf": {"application/pdf", "pdf"},
}

// phoneFileType: tipo e como o celular mostra (video, audio, image, pdf, text; other = só salvar).
func phoneFileType(path string) (ctype, kind string) {
	if m, ok := phoneMediaExt[strings.ToLower(filepath.Ext(path))]; ok {
		return m[0], m[1]
	}
	if m, k := localFileCategory(path); k != "" {
		return m, k
	}
	return "application/octet-stream", "other"
}

var (
	secretFileExt = map[string]bool{".pem": true, ".key": true, ".p8": true, ".p12": true, ".pfx": true, ".jks": true, ".keystore": true,
		".kdbx": true, ".kdb": true, ".ppk": true, ".ovpn": true, ".mobileprovision": true, ".rdp": true, ".gpg": true, ".asc": true, ".env": true}
	secretFileName = regexp.MustCompile(`(?i)^(?:\.env(?:\..*)?|id_(?:rsa|dsa|ecdsa|ed25519).*|\.netrc|_netrc|\.npmrc|\.pypirc|\.pgpass|\.git-credentials|\.claude\.json|authorized_keys|known_hosts|shadow|ntuser\.dat.*|sam)$`)
	secretFileWord = regexp.MustCompile(`(?i)senha|passw(?:or)?d|secret|segredo|credencia|credential|(?:api|private|access)[-_ ]?key|(?:^|[-_. ])tokens?\.(?:txt|json|ya?ml|ini|cfg|conf)$`)
	secretDirs     = map[string]bool{".ssh": true, ".gnupg": true, ".aws": true, ".azure": true, ".kube": true, ".docker": true, "gcloud": true}
	secretDirWord  = regexp.MustCompile(`(?i)credencia|credential|secrets?$|segredos?$|^senhas?$`)
)

// phoneFileSecret: arquivo que pode guardar senha, chave ou credencial. Na dúvida, não sai.
func phoneFileSecret(path string) bool {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '\\' || r == '/' })
	if len(parts) == 0 {
		return true
	}
	name := parts[len(parts)-1]
	if secretFileExt[strings.ToLower(filepath.Ext(name))] || secretFileName.MatchString(name) || secretFileWord.MatchString(name) {
		return true
	}
	for _, p := range parts[:len(parts)-1] {
		if secretDirs[strings.ToLower(p)] || secretDirWord.MatchString(p) {
			return true
		}
	}
	return underDir(path, dataDir()) // sessões, senha do celular e chaves do próprio Studio
}

func underDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	p, d := strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(dir))
	return p == d || strings.HasPrefix(p, strings.TrimRight(d, `\/`)+string(filepath.Separator))
}

// phoneFileCandidates: os caminhos do Windows que o texto do agente pode querer dizer.
func phoneFileCandidates(raw string, dirs []commandDir, running func() []string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 1024 || strings.ContainsAny(raw, "\x00\r\n") {
		return nil
	}
	var project, home string
	for _, d := range dirs {
		if d.source == "project" {
			project = d.root
		} else if d.source == "user" {
			home = d.root
		}
	}
	distro := wslDistroFromUNC(project)
	if distro == "" {
		distro = wslDistroFromUNC(home)
	}
	win := strings.ReplaceAll(raw, "/", `\`)
	var out string
	var up []string
	switch {
	case strings.HasPrefix(win, `\\`):
		d := wslDistroFromUNC(win)
		ok := false
		for _, r := range running() {
			ok = ok || strings.EqualFold(r, d)
		}
		if d == "" || !ok {
			return nil
		}
		out = win
	case len(win) > 2 && win[1] == ':' && win[2] == '\\':
		out = win
	case strings.HasPrefix(raw, "/") && distro != "":
		if m := wslMntDrive.FindStringSubmatch(raw); m != nil {
			out = strings.ToUpper(m[1]) + `:\` + strings.ReplaceAll(m[2], "/", `\`)
		} else {
			out = `\\wsl.localhost\` + distro + win
		}
	case strings.HasPrefix(raw, "/"):
		// Git Bash no Windows: /c/pasta. Em outro sistema, o caminho já é este.
		if m := gitBashDrive.FindStringSubmatch(raw); m != nil && filepath.Separator == '\\' {
			out = strings.ToUpper(m[1]) + `:\` + strings.ReplaceAll(m[2], "/", `\`)
		} else {
			out = raw
		}
	case strings.HasPrefix(win, `~\`):
		if home == "" {
			return nil
		}
		out = strings.TrimRight(home, `\/`) + string(filepath.Separator) + raw[2:]
	case strings.Contains(raw, ":"):
		return nil // esquema (http:, mailto:) ou "arquivo:fluxo"
	default:
		if project == "" {
			return nil
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(raw, "./"), `.\`)
		out = strings.TrimRight(project, `\/`) + string(filepath.Separator) + rel
		up = phoneFileUp(project, rel)
	}
	var list []string
	for _, p := range append([]string{out}, up...) {
		list = append(list, p)
		if strings.Contains(p, "%") { // link em Markdown: "meu%20video.mp4"
			if u, err := url.PathUnescape(p); err == nil && u != p {
				list = append(list, u)
			}
		}
	}
	return list
}

// phoneFileUp: o mesmo relativo visto das pastas de cima, da mais perto para a
// mais longe. O agente cita "acesso/src/x.c" com o terminal em
// repo/mobi-lab/neurotec. Só com pasta no nome: um "README.md" solto na pasta
// de cima seria outro arquivo. No PC é frontend/src/lib/upPaths.ts.
func phoneFileUp(base, rel string) []string {
	parts := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) < 2 || slices.Contains(parts, "..") {
		return nil
	}
	var out []string
	for dir := filepath.Clean(base); len(out) < 8; {
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
		dir = next
		out = append(out, strings.TrimRight(dir, `\/`)+string(filepath.Separator)+rel)
	}
	return out
}

var (
	wslMntDrive  = regexp.MustCompile(`^/mnt/([a-zA-Z])/(.+)$`)
	gitBashDrive = regexp.MustCompile(`^/([a-zA-Z])/(.+)$`)
)

type phoneFileInfo struct {
	Raw   string `json:"raw"`
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Kind  string `json:"kind,omitempty"`
	State string `json:"state"` // ok | missing | blocked
}

// phoneFileLook: acha o arquivo e diz se pode sair. path = o que abrir.
func phoneFileLook(raw string, dirs []commandDir, running func() []string) (info phoneFileInfo, path string) {
	info = phoneFileInfo{Raw: raw, State: "missing"}
	for _, c := range phoneFileCandidates(raw, dirs, running) {
		p, err := validateLocalPath(c)
		if err != nil {
			continue
		}
		if phoneFileSecret(p) {
			info.State = "blocked"
			info.Name = filepath.Base(p)
			return info, ""
		}
		p, err = openRegularFile(p)
		if err != nil {
			continue
		}
		// atalho (link) com nome inocente para um arquivo de chave
		if real, err := filepath.EvalSymlinks(p); err == nil && phoneFileSecret(real) {
			info.State = "blocked"
			info.Name = filepath.Base(p)
			return info, ""
		}
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		_, kind := phoneFileType(p)
		return phoneFileInfo{Raw: raw, Name: filepath.Base(p), Size: st.Size(), Kind: kind, State: "ok"}, p
	}
	return info, ""
}

type phoneFileCode struct {
	path string
	at   time.Time
}

type phoneFileStore struct {
	mu    sync.Mutex
	codes map[string]phoneFileCode
	ids   map[string]string // caminho -> código, para o mesmo arquivo não trocar de endereço
}

var phoneFiles = &phoneFileStore{codes: map[string]phoneFileCode{}, ids: map[string]string{}}

func (s *phoneFileStore) grant(path string, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.ids[path]; ok {
		s.codes[id] = phoneFileCode{path, now}
		return id
	}
	if len(s.codes) >= phoneFileCodes {
		for id, c := range s.codes {
			if now.Sub(c.at) > phoneFileTTL {
				delete(s.codes, id)
				delete(s.ids, c.path)
			}
		}
		if len(s.codes) >= phoneFileCodes {
			s.codes, s.ids = map[string]phoneFileCode{}, map[string]string{}
		}
	}
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	id := hex.EncodeToString(b)
	s.codes[id], s.ids[path] = phoneFileCode{path, now}, id
	return id
}

func (s *phoneFileStore) path(id string, now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[id]
	if !ok || now.Sub(c.at) > phoneFileTTL {
		return "", false
	}
	s.codes[id] = phoneFileCode{c.path, now} // vídeo longo: vale enquanto é usado
	return c.path, true
}

// AgentCites: o texto está escrito em alguma mensagem do agente na conversa aberta deste terminal?
func (c *chatCoord) AgentCites(pane int, raws []string) map[string]bool {
	out := map[string]bool{}
	c.mu.Lock()
	r := c.readers[pane]
	if r != nil && r.parked {
		r = nil // a conversa não está mais aberta
	}
	c.mu.Unlock()
	if r == nil {
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tail == nil {
		return out
	}
	for _, it := range r.tail.items {
		if it.Kind != "assistant" {
			continue
		}
		for _, b := range it.Blocks {
			if b.Kind != "text" {
				continue
			}
			for _, raw := range raws {
				if raw != "" && !out[raw] && strings.Contains(b.Text, raw) {
					out[raw] = true
				}
			}
		}
	}
	return out
}

func (s *server) servePhoneFiles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pane  int      `json:"pane"`
		Paths []string `json:"paths"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body) != nil || body.Pane < 0 || len(body.Paths) > phoneFilesMax {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	cited := s.hub.chat.AgentCites(body.Pane, body.Paths)
	files := make([]phoneFileInfo, len(body.Paths))
	var dirs []commandDir
	if len(cited) > 0 {
		dirs = s.hub.paneCommandDirs(body.Pane)
	}
	running := sync.OnceValue(defaultChatPathDeps().runningDistros)
	type found struct {
		i    int
		info phoneFileInfo
		path string
	}
	ch := make(chan found, len(body.Paths))
	wait := 0
	for i, raw := range body.Paths {
		files[i] = phoneFileInfo{Raw: raw, State: "missing"}
		if !cited[raw] {
			continue
		}
		wait++
		go func() {
			info, path := phoneFileLook(raw, dirs, running)
			ch <- found{i, info, path}
		}()
	}
	late := time.After(phoneFileWait)
	for ; wait > 0; wait-- {
		select {
		case f := <-ch:
			if f.path != "" {
				f.info.ID = phoneFiles.grant(f.path, time.Now())
			}
			files[f.i] = f.info
		case <-late:
			wait = 1 // os que faltam ficam como "missing"; o celular pergunta de novo depois
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

// servePhoneFile: GET /api/phone/file/<código>, com Range (o vídeo toca sem baixar inteiro).
func servePhoneFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	path, ok := phoneFiles.path(strings.TrimPrefix(r.URL.Path, "/api/phone/file/"), time.Now())
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "o arquivo precisa ser aberto de novo pela conversa"})
		return
	}
	f, err := openLocalFile(path)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": friendlyFileError(err)})
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "não foi possível abrir o arquivo"})
		return
	}
	ctype, kind := phoneFileType(path)
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", "private, no-store")
	// aberto direto numa aba, o arquivo (um SVG, por exemplo) não roda nada nem fala com o Studio
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	name := filepath.Base(path)
	if kind == "other" || r.URL.Query().Get("download") == "1" {
		h.Set("Content-Disposition", mimeAttachment(name))
	} else {
		h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}
