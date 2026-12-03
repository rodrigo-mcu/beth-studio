package main

// session_handoff.go — conversa grande do Claude e "Nova sessão com handoff".
//
// Em 2026-12-03 a conversa do MOBI-WIN tinha um .jsonl de 1,4 GB com 54
// compactações. O /compact do Claude Code resume o contexto, mas o arquivo da
// sessão continua crescendo, e cada `claude --resume` lê o arquivo inteiro.
// O aviso do pane_usage só olhava RAM e CPU ocioso.
//
// Tamanho: a cada leitura de processos (15 s), para o agente Claude com
// sessão conhecida, um os.Stat do .jsonl (no máximo a cada sessionSizeTTL; no
// WSL pelo \\wsl.localhost). Passou do limite (Configurações > Retomar
// sessões, padrão 200 MB): o indicador fica amarelo.
//
// Compactações: só nos arquivos acima do limite, uma goroutine conta as
// linhas `"subtype":"compact_boundary"` lendo o arquivo em pedaços, um arquivo
// por vez, com pausa entre os pedaços, até sessionCountMax por passada. Depois
// lê só o que cresceu (guarda onde parou). A contagem usa a forma com
// "subtype" para não contar a palavra dentro de uma mensagem (lá as aspas vêm
// escapadas).
//
// Nova sessão com handoff (só pelo clique; ver serveAgentHandoff):
//   1. "ask": Esc se o agente estiver trabalhando (a pessoa confirmou), digita
//      o pedido de gravar o HANDOFF e responder PRONTO;
//   2. "check": a interface pergunta de tempos em tempos se apareceu PRONTO
//      na tela (linha de resposta do Claude, com ● ou ⏺) e se o arquivo existe;
//   3. "continue": digita /clear e a primeira mensagem da sessão nova.
// O events.log registra cada passo, sem o conteúdo.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	defaultBigSessionMB = 200
	sessionSizeTTL      = 30 * time.Second
	sessionCountChunk   = 1 << 20
	sessionCountMax     = 8 << 30
	compactNeedle       = `"subtype":"compact_boundary"`
)

// sessionCountPause: pausa entre pedaços da contagem (não disputar o disco).
var sessionCountPause = 2 * time.Millisecond

type sessFile struct {
	path     string
	pathAt   time.Time
	size     int64
	statAt   time.Time
	counted  int64 // bytes já contados
	compacts int
	carry    []byte
	known    bool // uma passada chegou ao fim do arquivo
	gen      int  // muda quando o arquivo é trocado
}

type sessionSizeState struct {
	mu    sync.Mutex
	files map[string]*sessFile // lado|distro|sessão
	busy  bool
}

var sessionSizes = &sessionSizeState{files: map[string]*sessFile{}}

// claudeSessionPath: o .jsonl da sessão do Claude no lado do agente.
var claudeSessionPath = func(side, distro, id string) string {
	var globs []string
	switch side {
	case "wsl":
		globs = sessionHistoryGlobs("", []string{distro}, id)
	default:
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			globs = sessionHistoryGlobs(h, nil, id)
		}
	}
	for _, g := range globs {
		if m, _ := filepath.Glob(g); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// sessionInfo: tamanho do .jsonl e compactações (known = contagem completa).
type sessionInfo struct {
	Path     string
	Size     int64
	Compacts int
	Known    bool
}

// lookup: o que se sabe do arquivo da sessão; dispara a contagem em fundo
// quando o arquivo passou de limit.
func (s *sessionSizeState) lookup(side, distro, id string, limit int64, now time.Time) sessionInfo {
	if !agentSessionIDRe.MatchString(id) {
		return sessionInfo{}
	}
	key := side + "|" + distro + "|" + id
	s.mu.Lock()
	f := s.files[key]
	if f == nil {
		f = &sessFile{}
		s.files[key] = f
	}
	fresh := !f.statAt.IsZero() && now.Sub(f.statAt) < sessionSizeTTL
	needPath := f.path == "" && (f.pathAt.IsZero() || now.Sub(f.pathAt) >= time.Minute)
	path := f.path
	s.mu.Unlock()
	if !fresh {
		if needPath {
			path = claudeSessionPath(side, distro, id)
		}
		var size int64 = -1
		if path != "" {
			if st, err := os.Stat(path); err == nil {
				size = st.Size()
			} else {
				path = "" // sumiu: procurar de novo
			}
		}
		s.mu.Lock()
		if needPath || path == "" {
			f.pathAt = now
		}
		f.path = path
		f.statAt = now
		if size < 0 {
			size = 0
		}
		if size < f.counted { // arquivo trocado
			f.counted, f.compacts, f.carry, f.known = 0, 0, nil, false
			f.gen++
		}
		f.size = size
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.path != "" && limit > 0 && f.size >= limit && f.counted < f.size && !s.busy {
		s.busy = true
		go s.count(f, f.gen, f.path, f.counted, f.size)
	}
	return sessionInfo{Path: f.path, Size: f.size, Compacts: f.compacts, Known: f.known}
}

// count conta as compactações de from até to (no máximo sessionCountMax).
func (s *sessionSizeState) count(f *sessFile, gen int, path string, from, to int64) {
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
	fh, err := os.Open(path)
	if err != nil {
		return
	}
	defer fh.Close()
	if _, err := fh.Seek(from, io.SeekStart); err != nil {
		return
	}
	s.mu.Lock()
	carry := append([]byte(nil), f.carry...)
	s.mu.Unlock()
	whole := to
	if to-from > sessionCountMax {
		to = from + sessionCountMax
	}
	buf := make([]byte, sessionCountChunk)
	pos, n := from, 0
	keep := len(compactNeedle) - 1
	for pos < to {
		want := int64(len(buf))
		if to-pos < want {
			want = to - pos
		}
		k, err := io.ReadFull(fh, buf[:want])
		if k > 0 {
			chunk := append(carry, buf[:k]...)
			n += bytes.Count(chunk, []byte(compactNeedle))
			if len(chunk) > keep {
				carry = append([]byte(nil), chunk[len(chunk)-keep:]...)
			} else {
				carry = append([]byte(nil), chunk...)
			}
			pos += int64(k)
		}
		if err != nil {
			break
		}
		time.Sleep(sessionCountPause)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.gen != gen || f.counted != from || f.path != path { // trocado durante a contagem
		return
	}
	f.counted, f.compacts, f.carry = pos, f.compacts+n, carry
	if pos >= whole {
		f.known = true
	}
}

// forget: as sessões que sumiram da lista (nenhum terminal mais com elas).
func (s *sessionSizeState) forget(keep map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.files {
		if !keep[k] {
			delete(s.files, k)
		}
	}
}

// bigSessionLimit: o limite em bytes (Configurações > Retomar sessões).
func bigSessionLimit() int64 {
	return int64(settings.agentResume().BigSessionMB) << 20
}

// applySessionSizes põe o tamanho do .jsonl no agente Claude de cada terminal
// (cópias, como withTitles).
func applySessionSizes(m map[int]PaneUsage, limit int64, now time.Time, look func(side, distro, id string) sessionInfo) map[int]PaneUsage {
	out := make(map[int]PaneUsage, len(m))
	for pn, u := range m {
		if a := u.Agent; a != nil && a.Agent == "claude" && a.Resume && a.Session != "" {
			info := look(a.Side, a.Distro, a.Session)
			if info.Size > 0 {
				c := *a
				c.SessionBytes = info.Size
				c.Compacts, c.CompactsKnown = info.Compacts, info.Known
				u.Agent = &c
				u.BigSession = limit > 0 && info.Size >= limit
			}
		}
		out[pn] = u
	}
	return out
}

func (t *paneUsageTracker) setLast(m map[int]PaneUsage) {
	t.mu.Lock()
	t.last = m
	t.mu.Unlock()
}

// feedSessionSizes: chamado pelo feedPaneUsage.
func feedSessionSizes(m map[int]PaneUsage, now time.Time) map[int]PaneUsage {
	limit := bigSessionLimit()
	keep := map[string]bool{}
	out := applySessionSizes(m, limit, now, func(side, distro, id string) sessionInfo {
		keep[side+"|"+distro+"|"+id] = true
		return sessionSizes.lookup(side, distro, id, limit, now)
	})
	sessionSizes.forget(keep)
	paneUsage.setLast(out)
	return out
}

// --- Nova sessão com handoff ------------------------------------------------

// handoffFile: o caminho do HANDOFF na pasta da sessão, no lado do agente.
func handoffFile(cwd, session string, day time.Time) (string, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "", errors.New("não sei a pasta da sessão deste terminal")
	}
	if strings.ContainsAny(cwd, "\r\n\x00\x1b") {
		return "", errors.New("a pasta da sessão tem caracteres que não dá para digitar")
	}
	if !agentSessionIDRe.MatchString(session) {
		return "", errors.New("id de sessão inválido")
	}
	s8 := session
	if len(s8) > 8 {
		s8 = s8[:8]
	}
	name := "HANDOFF-beth-studio-" + day.Format("2006-01-02") + "-" + s8 + ".md"
	if strings.HasPrefix(cwd, "/") {
		return strings.TrimRight(cwd, "/") + "/" + name, nil
	}
	return strings.TrimRight(cwd, `\/`) + `\` + name, nil
}

// handoffPrompt: o pedido digitado no Claude.
func handoffPrompt(path string) string {
	return "Grave agora em " + path + " onde parou, pendências e decisões, sem segredos e sem commit, e responda PRONTO."
}

// handoffNext: a primeira mensagem da sessão nova.
func handoffNext(path string) string {
	return "Leia " + path + " e continue de onde parou."
}

// handoffDoneRe: a linha de resposta do Claude com PRONTO (● no Windows, ⏺
// no Linux/Mac). Sem o marcador não vale: o próprio pedido termina em
// "responda PRONTO." e pode quebrar a linha bem antes do PRONTO.
var handoffDoneRe = regexp.MustCompile(`(?m)^\s*[●⏺]\s*\**PRONTO\**[.!]?\s*$`)

func screenSaysDone(screen string) bool { return handoffDoneRe.MatchString(screen) }

// handoffLocalPath: o caminho do HANDOFF visto pelo Studio (WSL pelo
// \\wsl.localhost).
func handoffLocalPath(path, side, distro string) string {
	if side == "wsl" && strings.HasPrefix(path, "/") {
		if runtime.GOOS != "windows" || !safeDistroName(distro) {
			return ""
		}
		return `\\wsl.localhost\` + distro + strings.ReplaceAll(path, "/", `\`)
	}
	return path
}

// handoffWritten: o arquivo existe e foi mexido depois do pedido.
func handoffWritten(local string, since time.Time) bool {
	if local == "" {
		return false
	}
	st, err := openLocalStat(local)
	return err == nil && !st.IsDir() && !st.ModTime().Before(since.Add(-2*time.Second))
}

// openLocalStat: os.Stat, tentando \\wsl$ quando \\wsl.localhost falha.
func openLocalStat(p string) (os.FileInfo, error) {
	st, err := os.Stat(p)
	if err != nil && strings.HasPrefix(strings.ToLower(p), `\\wsl.localhost\`) {
		return os.Stat(`\\wsl$\` + p[len(`\\wsl.localhost\`):])
	}
	return st, err
}

type handoffJob struct {
	pane    int
	session string
	path    string // no lado do agente
	local   string // visto pelo Studio
	at      time.Time
}

var handoffJobs = struct {
	sync.Mutex
	m map[int]*handoffJob
}{m: map[int]*handoffJob{}}

// handoffResult: a resposta de cada passo.
type handoffResult struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Path    string `json:"path,omitempty"`
	Done    bool   `json:"done,omitempty"`    // PRONTO na tela
	Written bool   `json:"written,omitempty"` // o arquivo existe
	// Checkable: o Studio consegue ver o arquivo (no WSL, pelo \\wsl.localhost)
	Checkable bool `json:"checkable,omitempty"`
}

func short8(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// typeLine digita um texto e Enter (separados: o Claude trata o texto como
// colado e o Enter como envio).
func (h *hub) typeLine(pane int, text string) error {
	if err := h.sendKeys(pane, text); err != nil {
		return err
	}
	time.Sleep(400 * time.Millisecond)
	return h.sendKeys(pane, "\r")
}

func (h *hub) handoffAsk(pane int, interrupt bool, now time.Time) handoffResult {
	u, ok := paneUsage.get(pane)
	if !ok || u.Agent == nil {
		return handoffResult{Error: "não achei o agente neste terminal (a leitura é a cada 15 s; tente de novo)"}
	}
	a := *u.Agent
	if a.Agent != "claude" || !a.Resume {
		return handoffResult{Error: "o handoff só vale para o Claude com sessão conhecida"}
	}
	cwd := a.Cwd
	if cwd == "" {
		if lite, ok := h.paneLite(pane); ok {
			if lite.Kind == "wsl" {
				cwd = wslLinuxCwd(lite.CWD)
			} else {
				cwd = windowsCwd(lite.CWD)
			}
		}
	}
	path, err := handoffFile(cwd, a.Session, now)
	if err != nil {
		return handoffResult{Error: err.Error()}
	}
	if interrupt {
		if err := h.sendKeys(pane, "\x1b"); err != nil {
			return handoffResult{Error: err.Error()}
		}
		time.Sleep(700 * time.Millisecond)
	}
	if err := h.typeLine(pane, handoffPrompt(path)); err != nil {
		return handoffResult{Error: err.Error()}
	}
	job := &handoffJob{pane: pane, session: a.Session, path: path, local: handoffLocalPath(path, a.Side, a.Distro), at: now}
	handoffJobs.Lock()
	handoffJobs.m[pane] = job
	handoffJobs.Unlock()
	eventsLog.note("studio", "HANDOFF pedido pane=%d sessao=%s lado=%s interrompeu=%v tamanho_mb=%d", pane, short8(a.Session), a.Side, interrupt, a.SessionBytes>>20)
	return handoffResult{OK: true, Path: path, Checkable: job.local != ""}
}

func (h *hub) handoffCheck(pane int) handoffResult {
	handoffJobs.Lock()
	job := handoffJobs.m[pane]
	handoffJobs.Unlock()
	if job == nil {
		return handoffResult{Error: "nenhum handoff em andamento neste terminal"}
	}
	texts, _ := h.paneContents([]int{pane})
	return handoffResult{OK: true, Path: job.path, Done: screenSaysDone(texts[pane]), Written: handoffWritten(job.local, job.at), Checkable: job.local != ""}
}

func (h *hub) handoffContinue(pane int, forced bool) handoffResult {
	handoffJobs.Lock()
	job := handoffJobs.m[pane]
	delete(handoffJobs.m, pane)
	handoffJobs.Unlock()
	if job == nil {
		return handoffResult{Error: "nenhum handoff em andamento neste terminal"}
	}
	if err := h.typeLine(pane, "/clear"); err != nil {
		return handoffResult{Error: err.Error()}
	}
	time.Sleep(1500 * time.Millisecond) // o Claude limpa a conversa
	if err := h.typeLine(pane, handoffNext(job.path)); err != nil {
		return handoffResult{Error: err.Error()}
	}
	written := handoffWritten(job.local, job.at)
	eventsLog.note("studio", "HANDOFF nova_sessao pane=%d sessao_anterior=%s sem_esperar_pronto=%v arquivo_visto=%v", pane, short8(job.session), forced, written)
	return handoffResult{OK: true, Path: job.path, Written: written, Checkable: job.local != ""}
}

func (h *hub) handoffCancel(pane int) handoffResult {
	handoffJobs.Lock()
	job := handoffJobs.m[pane]
	delete(handoffJobs.m, pane)
	handoffJobs.Unlock()
	if job != nil {
		eventsLog.note("studio", "HANDOFF cancelado pane=%d sessao=%s", pane, short8(job.session))
	}
	return handoffResult{OK: true}
}

// serveAgentHandoff:
//
//	POST /api/pane/agent-handoff {pane_id, step: ask|check|continue|cancel, interrupt?, forced?} -> handoffResult
func (s *server) serveAgentHandoff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		PaneID    int    `json:"pane_id"`
		Step      string `json:"step"`
		Interrupt bool   `json:"interrupt"`
		Forced    bool   `json:"forced"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || body.PaneID < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	var res handoffResult
	switch body.Step {
	case "ask":
		res = s.hub.handoffAsk(body.PaneID, body.Interrupt, time.Now())
	case "check":
		res = s.hub.handoffCheck(body.PaneID)
	case "continue":
		res = s.hub.handoffContinue(body.PaneID, body.Forced)
	case "cancel":
		res = s.hub.handoffCancel(body.PaneID)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("passo desconhecido: %q", body.Step)})
		return
	}
	writeJSON(w, http.StatusOK, res)
}
