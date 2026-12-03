package main

// ponte_caixa.go — caixa de entrada persistente da ponte de agentes.
// Desenho: docs/superpowers/specs/2026-12-02-ponte-caixa-de-entrada-design.md.
//
// Todo agente que já entrou na ponte fica conhecido (nome, lado, pasta,
// ferramenta). Toda mensagem passa pela caixa do destino: quem está ligado a
// recebe na hora; quem está fora, quando voltar. Mensagem guardada para um
// ausente tem recibo: o remetente recebe um aviso quando ela é entregue, lida
// ou vence. Tudo isso fica em <dados>\ponte-caixa.json, para o Studio
// reiniciar sem perder nada.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ponteBoxTTL        = 7 * 24 * time.Hour
	ponteBoxMax        = 100     // mensagens não entregues por caixa
	ponteBoxMaxBytes   = 8 << 20 // texto guardado, somando todas as caixas
	ponteKnownMax      = 200
	ponteConflictFresh = 30 * time.Second // "vivo": deu sinal há menos que isto
	ponteStoreName     = "ponte-caixa.json"
	ponteStoreVersion  = 1
	pontePurgeEvery    = 30 * time.Second
)

// ponteKnown: um agente que já entrou na ponte (ligado ou ausente).
type ponteKnown struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Side    string   `json:"side"`
	Cwd     string   `json:"cwd"`
	Tool    string   `json:"tool,omitempty"`
	Session string   `json:"session,omitempty"`
	Aliases []string `json:"aliases,omitempty"`
	Since   int64    `json:"since"`
	Seen    int64    `json:"seen"`
}

func (k *ponteKnown) agent() *ponteAgent {
	return &ponteAgent{ID: k.ID, Name: k.Name, Side: k.Side, Cwd: k.Cwd, Tool: k.Tool, Session: k.Session,
		Aliases: append([]string(nil), k.Aliases...), Since: k.Since, Seen: k.Seen}
}

// ponteBoxMsg: uma mensagem ainda não entregue.
type ponteBoxMsg struct {
	ponteMsg
	FromID  string `json:"from_id,omitempty"`
	Tracked bool   `json:"tracked,omitempty"` // guardada para ausente: tem recibo
}

// ponteTrack: o recibo de uma mensagem guardada para um ausente (sem o texto).
type ponteTrack struct {
	ID     int64  `json:"id"`
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
	ToName string `json:"to_name"`
	At     int64  `json:"at"`
	State  string `json:"state"` // guardada | entregue
	// Notice: o aviso ainda não pego pelo remetente (atualizado no lugar)
	Notice int64 `json:"notice,omitempty"`
}

// ---------------------------------------------------------------------------
// identidade
// ---------------------------------------------------------------------------

// ponteCwdKey: a pasta para comparar. A mesma pasta do WSL vista pelo .exe
// (\\wsl.localhost\Debian\home\u\x) e pelo servidor Linux (/home/u/x) dá a
// mesma chave.
func ponteCwdKey(cwd string) string {
	c := strings.ReplaceAll(strings.TrimSpace(cwd), `\`, "/")
	l := strings.ToLower(c)
	for _, pre := range []string{"//wsl.localhost/", "//wsl$/"} {
		if strings.HasPrefix(l, pre) {
			rest := c[len(pre):]
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				c = rest[i:]
			} else {
				c = "/"
			}
			break
		}
	}
	return strings.ToLower(strings.TrimRight(c, "/"))
}

// ponteCleanTool: claude, codex, cursor, grok, terminal... (letras, números, traço).
func ponteCleanTool(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
		if b.Len() >= 20 {
			break
		}
	}
	return b.String()
}

func ponteShortID(id string) string {
	id = strings.TrimPrefix(id, "cc-")
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func ponteHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

// stableIDLocked: identidade de quem não tem sessão do Claude (outra
// ferramenta pelo MCP, ou o CLI). Com nome: ag-<hash(lado|pasta|nome)>. Sem
// nome: o conhecido mais recente da mesma pasta, lado e ferramenta; senão
// "<ferramenta>-<pasta>".
func (h *ponteHub) stableIDLocked(side, cwd, tool, name string) (string, string) {
	ck := ponteCwdKey(cwd)
	if name == "" {
		var best *ponteKnown
		for id, k := range h.known {
			if !strings.HasPrefix(id, "ag-") || k.Side != side || ponteCwdKey(k.Cwd) != ck || (tool != "" && k.Tool != tool) {
				continue
			}
			if best == nil || k.Seen > best.Seen {
				best = k
			}
		}
		if best != nil {
			return best.ID, best.Name
		}
		t := tool
		if t == "" || t == "mcp" {
			t = "agente"
		}
		name = t
		if f := strings.ToLower(ponteFolderBase(cwd)); f != "" && !strings.HasSuffix(f, ":") {
			name = t + "-" + f
		}
	}
	return "ag-" + ponteHash(side, ck, normKey(name))[:16], name
}

// ponteClaudeAliveCheck: o Claude de pid `pid` (do lado `side`) ainda existe?
// known=false quando não dá para saber. Variável para os testes.
var ponteClaudeAliveCheck = ponteClaudeProcAlive

// conflictLocked: o agente `a` (ligado) é OUTRO agente e não o mesmo voltando.
//   - cc- (sessão do Claude): os dois servidores dizem o pid do Claude, os pids
//     diferem e o Claude do primeiro ainda está vivo (ou, sem como saber, as
//     pastas diferem); ou as ferramentas diferem. Sem os pids (servidores
//     antigos), vale como antes: o novo assume (sessão retomada, órfão).
//   - ag-: um segundo processo vivo do mesmo nome e pasta (duas sessões).
func (h *ponteHub) conflictLocked(a *ponteAgent, cwd, tool string, claudePID int, now int64) bool {
	if a.transient || a.Seen < now-ponteConflictFresh.Milliseconds() {
		return false
	}
	if strings.HasPrefix(a.ID, "ag-") {
		return true
	}
	if a.Tool != "" && tool != "" && a.Tool != tool {
		return true
	}
	if a.claudePID <= 0 || claudePID <= 0 || a.claudePID == claudePID {
		return false
	}
	if alive, known := ponteClaudeAliveCheck(a.Side, a.Cwd, a.claudePID); known {
		return alive
	}
	ak, nk := ponteCwdKey(a.Cwd), ponteCwdKey(cwd)
	return ak != "" && nk != "" && ak != nk
}

// conflictIDLocked: o id próprio do segundo agente num conflito.
func (h *ponteHub) conflictIDLocked(id, cwd string, pid int, now int64) string {
	base := id + "~" + ponteHash(ponteCwdKey(cwd))[:6]
	if strings.HasPrefix(id, "ag-") {
		base = id
	}
	for n := 2; n < 50; n++ {
		cand := base
		if strings.HasPrefix(id, "ag-") || n > 2 {
			cand = base + "-" + strconv.Itoa(n)
		}
		o := h.agents[cand]
		if o == nil || o.PID == pid || o.Seen < now-ponteConflictFresh.Milliseconds() {
			return cand
		}
	}
	return base + "-" + randomToken()[:6]
}

// adoptableLocked: um ausente conhecido da mesma pasta, lado, ferramenta e
// nome (ou apelido): uma sessão nova do mesmo agente assume a caixa dele.
func (h *ponteHub) adoptableLocked(side, cwd, tool, name string) *ponteKnown {
	ck, nk := ponteCwdKey(cwd), normKey(name)
	if ck == "" || nk == "" || ponteDefaultish(name, side) {
		return nil
	}
	var best *ponteKnown
	for id, k := range h.known {
		if h.agents[id] != nil || strings.HasPrefix(id, "ag-") || k.Side != side || ponteCwdKey(k.Cwd) != ck || k.Tool != tool {
			continue
		}
		match := normKey(k.Name) == nk
		for _, al := range k.Aliases {
			match = match || normKey(al) == nk
		}
		if match && (best == nil || k.Seen > best.Seen) {
			best = k
		}
	}
	return best
}

// moveIDLocked: a caixa, os recibos e o cadastro de `from` passam para `to`.
func (h *ponteHub) moveIDLocked(from, to string) {
	if from == to || from == "" {
		return
	}
	if q := h.box[from]; len(q) > 0 {
		h.box[to] = append(h.box[to], q...)
		sort.Slice(h.box[to], func(i, j int) bool { return h.box[to][i].ID < h.box[to][j].ID })
	}
	delete(h.box, from)
	for _, t := range h.track {
		if t.ToID == from {
			t.ToID = to
		}
		if t.FromID == from {
			t.FromID = to
		}
	}
	for _, q := range h.box {
		for i := range q {
			if q[i].FromID == from {
				q[i].FromID = to
			}
		}
	}
	delete(h.known, from)
	h.dirtyLocked()
}

// rememberLocked: atualiza o cadastro com o agente ligado.
func (h *ponteHub) rememberLocked(a *ponteAgent) {
	k := h.known[a.ID]
	if k == nil {
		k = &ponteKnown{ID: a.ID, Since: a.Since}
		h.known[a.ID] = k
	}
	k.Name, k.Side, k.Cwd, k.Session = a.Name, a.Side, a.Cwd, a.Session
	if a.Tool != "" {
		k.Tool = a.Tool
	}
	k.Aliases = append(k.Aliases[:0], a.Aliases...)
	if a.Seen > k.Seen {
		k.Seen = a.Seen
	}
	h.dirtyLocked()
}

func (h *ponteHub) logLocked(format string, args ...any) {
	if h.logf != nil {
		h.logf(format, args...)
	}
}

// ---------------------------------------------------------------------------
// caixa
// ---------------------------------------------------------------------------

// boxStoredLocked: mensagens (não avisos) na caixa.
func (h *ponteHub) boxStoredLocked(id string) int {
	n := 0
	for _, m := range h.box[id] {
		if m.Kind == "" {
			n++
		}
	}
	return n
}

// boxTopLocked: o maior id de mensagem (não aviso) na caixa.
func (h *ponteHub) boxTopLocked(id string) int64 {
	var top int64
	for _, m := range h.box[id] {
		if m.Kind == "" && m.ID > top {
			top = m.ID
		}
	}
	return top
}

// roomLocked: cabe mais uma mensagem de `size` caracteres na caixa de `id`?
func (h *ponteHub) roomLocked(id, name string, size int) error {
	if h.boxStoredLocked(id) >= ponteBoxMax {
		return &ponteSendErr{msg: fmt.Sprintf("a caixa de %s está cheia (%d mensagens não entregues). Nada foi enviado; espere ele ler.", name, ponteBoxMax)}
	}
	total := size
	for _, q := range h.box {
		for _, m := range q {
			total += len(m.Text)
		}
	}
	if total > ponteBoxMaxBytes {
		return &ponteSendErr{msg: "a caixa da ponte está cheia (8 MB guardados). Nada foi enviado; mande um texto menor ou um caminho de arquivo."}
	}
	return nil
}

// enqueueLocked põe a mensagem na caixa e acorda quem espera.
func (h *ponteHub) enqueueLocked(dstID string, m ponteMsg, fromID string, tracked bool) {
	h.box[dstID] = append(h.box[dstID], ponteBoxMsg{ponteMsg: m, FromID: fromID, Tracked: tracked})
	if a := h.agents[dstID]; a != nil {
		if m.Kind == "" && m.ID > a.lastSent {
			a.lastSent = m.ID
		}
		select {
		case a.wake <- struct{}{}:
		default:
		}
	}
}

func (h *ponteHub) dropMsgLocked(dstID string, id int64) {
	q := h.box[dstID]
	out := q[:0]
	for _, m := range q {
		if m.ID != id {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		delete(h.box, dstID)
	} else {
		h.box[dstID] = out
	}
}

// takeBoxLocked: entrega a caixa toda (o texto sai do Studio). Recibos:
// "entregue".
func (h *ponteHub) takeBoxLocked(id string) []ponteMsg {
	q := h.box[id]
	if len(q) == 0 {
		return nil
	}
	delete(h.box, id)
	out := make([]ponteMsg, 0, len(q))
	for _, m := range q {
		out = append(out, m.ponteMsg)
		if t := h.track[m.ID]; t != nil && m.Tracked {
			h.noticeLocked(t, "entregue")
		}
	}
	h.dirtyLocked()
	return out
}

// readLocked: o agente `id` leu até `upto`. Recibos: "lida".
func (h *ponteHub) readLocked(id string, upto int64) {
	for _, t := range h.track {
		if t.ToID == id && t.ID <= upto && t.State == "entregue" {
			h.noticeLocked(t, "lida")
		}
	}
}

func ponteClock(ms int64) string {
	t, now := time.UnixMilli(ms), time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("02/01 15:04")
}

// noticeLocked: muda o estado do recibo e avisa o remetente. Um aviso ainda
// não pego por ele é atualizado no lugar (entregue + lida = um aviso só).
func (h *ponteHub) noticeLocked(t *ponteTrack, state string) {
	now := h.now().UnixMilli()
	var text string
	switch state {
	case "entregue":
		text = fmt.Sprintf("sua mensagem #%d para %s (guardada às %s) foi entregue às %s; ainda não lida.", t.ID, t.ToName, ponteClock(t.At), ponteClock(now))
	case "lida":
		text = fmt.Sprintf("sua mensagem #%d para %s (guardada às %s) foi lida às %s.", t.ID, t.ToName, ponteClock(t.At), ponteClock(now))
	case "venceu":
		text = fmt.Sprintf("sua mensagem #%d para %s (guardada às %s) venceu sem ser entregue (prazo de %s) e foi apagada.", t.ID, t.ToName, ponteClock(t.At), ponteTTLText(h.ttl))
	default:
		return
	}
	t.State = state
	final := state != "entregue"
	if final {
		delete(h.track, t.ID)
	}
	h.dirtyLocked()
	if t.FromID == "" {
		return
	}
	if t.Notice != 0 {
		q := h.box[t.FromID]
		for i := range q {
			if q[i].ID == t.Notice && q[i].Kind == "aviso" {
				q[i].Text, q[i].State, q[i].At = text, state, now
				return
			}
		}
	}
	h.seq++
	m := ponteMsg{ID: h.seq, From: ponteStudioName, FromSide: "aviso", To: t.ToName, Text: text, At: now, Kind: "aviso", Ref: t.ID, State: state}
	t.Notice = m.ID
	h.enqueueLocked(t.FromID, m, "", false)
}

func ponteTTLText(d time.Duration) string {
	if d >= 48*time.Hour {
		return fmt.Sprintf("%d dias", int(d/(24*time.Hour)))
	}
	if d >= 2*time.Hour {
		return fmt.Sprintf("%d horas", int(d/time.Hour))
	}
	return fmt.Sprintf("%d s", int(d/time.Second))
}

// purgeLocked: mensagens e recibos vencidos, conhecidos esquecidos (no
// máximo a cada pontePurgeEvery, salvo force).
func (h *ponteHub) purgeLocked(now int64, force bool) {
	if !force && now < h.purgeAt {
		return
	}
	h.purgeAt = now + pontePurgeEvery.Milliseconds()
	cut := now - h.ttl.Milliseconds()
	for id, q := range h.box {
		out := q[:0]
		for _, m := range q {
			if m.At >= cut {
				out = append(out, m)
				continue
			}
			if t := h.track[m.ID]; t != nil && m.Tracked {
				defer h.noticeLocked(t, "venceu") // depois do laço: o aviso entra noutra caixa
			}
			h.dirtyLocked()
		}
		if len(out) == 0 {
			delete(h.box, id)
		} else {
			h.box[id] = out
		}
	}
	for id, t := range h.track {
		if t.At < cut && t.State != "guardada" {
			delete(h.track, id) // entregue e nunca lida: sem mais avisos
			h.dirtyLocked()
		}
	}
	var absent []*ponteKnown
	for id, k := range h.known {
		if h.agents[id] != nil {
			continue
		}
		if k.Seen < cut && len(h.box[id]) == 0 {
			delete(h.known, id)
			h.dirtyLocked()
			continue
		}
		absent = append(absent, k)
	}
	if extra := len(h.known) - ponteKnownMax; extra > 0 {
		sort.Slice(absent, func(i, j int) bool { return absent[i].Seen < absent[j].Seen })
		for _, k := range absent {
			if extra == 0 {
				break
			}
			if len(h.box[k.ID]) == 0 {
				delete(h.known, k.ID)
				extra--
				h.dirtyLocked()
			}
		}
	}
}

// ---------------------------------------------------------------------------
// segredos: a ponte não leva (e agora o texto vai ao disco até a entrega)
// ---------------------------------------------------------------------------

var ponteSecretRes = []struct {
	what string
	re   *regexp.Regexp
}{
	{"chave privada", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"token do GitHub", regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,})\b`)},
	{"chave da AWS", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"token do Slack", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{20,}\b`)},
	{"chave de API de IA", regexp.MustCompile(`\bsk-(ant-|proj-)?[A-Za-z0-9_-]{32,}\b`)},
	{"chave do Google", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
}

// ponteLooksSecret: "" ou o tipo de segredo que o texto parece ter.
func ponteLooksSecret(text string) string {
	for _, s := range ponteSecretRes {
		if s.re.MatchString(text) {
			return s.what
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// arquivo (<dados>\ponte-caixa.json)
// ---------------------------------------------------------------------------

type ponteStoreFile struct {
	Version int                      `json:"version"`
	Seq     int64                    `json:"seq"`
	Known   []*ponteKnown            `json:"known"`
	Box     map[string][]ponteBoxMsg `json:"box"`
	Track   []*ponteTrack            `json:"track"`
}

type ponteStore struct {
	path    string
	mu      sync.Mutex // uma gravação de cada vez
	dirty   uint64     // sob h.mu
	written uint64     // sob mu
	write   func(path string, b []byte) error
}

type ponteSnap struct {
	gen uint64
	b   []byte
}

func (h *ponteHub) dirtyLocked() {
	if h.store != nil {
		h.store.dirty++
	}
}

// snapshotLocked: o estado para gravar (fora da trava).
func (h *ponteHub) snapshotLocked() *ponteSnap {
	if h.store == nil {
		return nil
	}
	f := ponteStoreFile{Version: ponteStoreVersion, Seq: h.seq, Box: map[string][]ponteBoxMsg{}}
	for _, k := range h.known {
		cp := *k
		f.Known = append(f.Known, &cp)
	}
	sort.Slice(f.Known, func(i, j int) bool { return f.Known[i].ID < f.Known[j].ID })
	for id, q := range h.box {
		f.Box[id] = append([]ponteBoxMsg(nil), q...)
	}
	for _, t := range h.track {
		cp := *t
		f.Track = append(f.Track, &cp)
	}
	sort.Slice(f.Track, func(i, j int) bool { return f.Track[i].ID < f.Track[j].ID })
	b, _ := json.Marshal(f)
	return &ponteSnap{gen: h.store.dirty, b: b}
}

// saveSnapshot grava (durável, com .bak). Uma foto mais velha que a última
// gravada não volta atrás.
func (h *ponteHub) saveSnapshot(s *ponteSnap) error {
	if s == nil || h.store == nil {
		return nil
	}
	st := h.store
	st.mu.Lock()
	defer st.mu.Unlock()
	if s.gen < st.written {
		return nil
	}
	if err := st.write(st.path, s.b); err != nil {
		return err
	}
	st.written = s.gen
	return nil
}

// flush grava se mudou algo desde a última gravação.
func (h *ponteHub) flush() error {
	h.mu.Lock()
	if h.store == nil || h.store.dirty == 0 {
		h.mu.Unlock()
		return nil
	}
	h.store.mu.Lock()
	same := h.store.written == h.store.dirty
	h.store.mu.Unlock()
	if same {
		h.mu.Unlock()
		return nil
	}
	s := h.snapshotLocked()
	h.mu.Unlock()
	return h.saveSnapshot(s)
}

// ponteWriteStore: gravação durável, guardando a versão anterior em .bak.
func ponteWriteStore(path string, b []byte) error {
	if old, err := os.ReadFile(path); err == nil && json.Valid(old) {
		_ = writeDurablePerm(path+".bak", old, 0o600)
	}
	return writeDurablePerm(path, b, 0o600)
}

// openStore lê o arquivo (ou a .bak, se ele estiver ilegível) e passa a
// gravar nele. Chamado uma vez, antes de a ponte receber pedidos.
func (h *ponteHub) openStore(path string, write func(string, []byte) error) error {
	if write == nil {
		write = ponteWriteStore
	}
	var f ponteStoreFile
	var loadErr error
	read := func(p string) bool {
		b, err := os.ReadFile(p)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				loadErr = err
			}
			return false
		}
		f = ponteStoreFile{}
		if err := json.Unmarshal(stripBOM(b), &f); err != nil || f.Version == 0 {
			loadErr = fmt.Errorf("%s ilegível", p)
			return false
		}
		return true
	}
	ok := read(path) || read(path+".bak")
	h.mu.Lock()
	defer h.mu.Unlock()
	h.store = &ponteStore{path: path, write: write}
	if !ok {
		return loadErr
	}
	if f.Seq > h.seq {
		h.seq = f.Seq
	}
	for _, k := range f.Known {
		if k != nil && k.ID != "" {
			h.known[k.ID] = k
		}
	}
	for id, q := range f.Box {
		for _, m := range q {
			if m.ID > h.seq {
				h.seq = m.ID
			}
		}
		h.box[id] = append(h.box[id], q...)
	}
	for _, t := range f.Track {
		if t != nil && t.ID != 0 {
			h.track[t.ID] = t
		}
	}
	h.purgeLocked(h.now().UnixMilli(), true)
	return nil
}

// runPonteStore grava a caixa em até 1 s depois de cada mudança e na saída.
func runPonteStore(ctx context.Context, h *ponteHub) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = h.flush()
			return
		case <-t.C:
			_ = h.flush()
		}
	}
}

// ponteTTLFromEnv: BETHSTUDIO_PONTE_PRAZO_S encurta o prazo (só para testes).
func ponteTTLFromEnv() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("BETHSTUDIO_PONTE_PRAZO_S"))); err == nil && v >= 5 && time.Duration(v)*time.Second < ponteBoxTTL {
		return time.Duration(v) * time.Second
	}
	return ponteBoxTTL
}
