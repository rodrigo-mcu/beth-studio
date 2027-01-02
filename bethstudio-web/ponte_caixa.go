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
	"maps"
	"os"
	"regexp"
	"slices"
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
	// ponte v2 (docs/superpowers/specs/2026-12-03-ponte-v2-design.md)
	ponteLateAfter       = 10 * time.Minute // aviso de "ainda não entregue"
	ponteTrackKeep       = 24 * time.Hour   // recibo final (lida, venceu) e o uid do reenvio
	ponteInFlight        = 3 * time.Second  // devolvida ao mesmo processo e ainda não confirmada
	ponteReconnectWindow = 10 * time.Minute // volta dentro disto = reconexão (events.log)
	ponteEstadoMax       = 20
	// entregue e não lida (o cliente não mandou /ack: sessão de canal sem
	// ponte_aguardar, Codex/Grok parados): fica no máximo isto na caixa, e um
	// processo novo do agente recebe de novo no máximo ponteRedeliverMax.
	ponteGotKeep      = 24 * time.Hour
	ponteRedeliverMax = 20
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
	Tracked bool   `json:"tracked,omitempty"` // tem recibo (ponteTrack)
	// protocolo 2: Got = o cliente confirmou o recebimento (fica até a
	// leitura); SentPID/SentAt = a quem e quando foi devolvida pela última vez.
	Got     bool  `json:"got,omitempty"`
	SentPID int   `json:"sent_pid,omitempty"`
	SentAt  int64 `json:"sent_at,omitempty"`
	GotAt   int64 `json:"got_at,omitempty"` // quando foi confirmada
	// Resent: reentregue a um processo novo do agente (vai com "(reenvio)" e
	// não acorda a sessão); Redone: já foi reentregue uma vez (não volta de novo).
	Resent bool `json:"resent,omitempty"`
	Redone bool `json:"redone,omitempty"`
	// Base: quando a entrega foi retomada depois de uma pausa: o prazo conta daqui
	Base int64 `json:"base,omitempty"`
}

// ponteTrack: o recibo de uma mensagem guardada para um ausente (sem o texto).
type ponteTrack struct {
	ID     int64  `json:"id"`
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
	ToName string `json:"to_name"`
	At     int64  `json:"at"`
	State  string `json:"state"` // enviada | guardada | entregue | lida | venceu | recusada | apagada
	// Notice: o aviso ainda não pego pelo remetente (atualizado no lugar)
	Notice int64 `json:"notice,omitempty"`
	// UID: o id do cliente (reenvio idempotente)
	UID string `json:"uid,omitempty"`
	// Quiet: o destino estava ligado: sem avisos de entregue/lida (só o de
	// atraso; depois dele, os outros também).
	Quiet bool `json:"quiet,omitempty"`
	// Late: o aviso de atraso já foi dado
	Late bool `json:"late,omitempty"`
	// Done: quando chegou a um estado final (lida, venceu); fica ponteTrackKeep
	Done int64 `json:"done,omitempty"`
	// Why: no estado "recusada", o motivo (ponte entre PCs: o outro PC recusou)
	Why string `json:"why,omitempty"`
	// RDest: o estado do terminal do destino em outro PC, quando o dono de lá
	// libera (ponte_rede.go)
	RDest *ponteDestView `json:"rdest,omitempty"`
	// pending: aceita e ainda não gravada no disco (não é oferecida nem vale
	// para o reenvio com o mesmo uid até gravar)
	pending bool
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
// nome (ou apelido): uma sessão nova do mesmo agente assume a caixa dele. Não quando um
// dos dois é de um grupo de ponte fechada (ou liberado nele) e o outro não.
func (h *ponteHub) adoptableLocked(newID, session, side, cwd, tool, name string) *ponteKnown {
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
		if match && ponteGroupsOn() {
			me, _ := ponteSideOfSessions(session, strings.TrimPrefix(newID, "cc-"))
			old := h.sideLocked(id)
			match = me.Only == old.Only && slices.Equal(me.Guest, old.Guest)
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
	h.moveScreenLocked(from, to) // pausa e histórico (ponte_tela.go)
	delete(h.known, from)
	h.dirtyLocked()
}

// rememberLocked: atualiza o cadastro com o agente ligado.
func (h *ponteHub) rememberLocked(a *ponteAgent) {
	if ponteIsConversa(a.ID) {
		return // some com a conversa (ponte_conversa.go)
	}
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

// logNow: o mesmo, fora da trava (logf é posto uma vez, antes dos pedidos).
func (h *ponteHub) logNow(format string, args ...any) { h.logLocked(format, args...) }

// ---------------------------------------------------------------------------
// caixa
// ---------------------------------------------------------------------------

// boxStoredLocked: mensagens (não avisos) na caixa ainda não entregues.
func (h *ponteHub) boxStoredLocked(id string) int {
	n := 0
	for _, m := range h.box[id] {
		if m.Kind == "" && !m.Got {
			n++
		}
	}
	return n
}

// boxCountLocked: mensagens (não avisos) na caixa ainda não confirmadas (o
// limite: as confirmadas e não lidas não enchem a caixa; ver trimGotLocked).
func (h *ponteHub) boxCountLocked(id string) int {
	return h.boxStoredLocked(id)
}

// boxTopLocked: o maior id de mensagem (não aviso) ainda não entregue. As já
// entregues (e as reentregues a um processo novo) não acordam a sessão, nem as
// que já estavam na ponte quando o usuário a interrompeu (pause.QuietUpto).
func (h *ponteHub) boxTopLocked(id string) int64 {
	var top int64
	for _, m := range h.box[id] {
		if m.Kind == "" && !m.Got && !m.Resent && m.ID > top && m.ID > h.pause.QuietUpto && !h.msgBarredLocked(&m, id) {
			top = m.ID
		}
	}
	return top
}

// roomLocked: cabe mais uma mensagem de `size` caracteres na caixa de `id`?
// Só contam as ainda não confirmadas.
func (h *ponteHub) roomLocked(id, name string, size int) error {
	if h.boxCountLocked(id) >= ponteBoxMax {
		return &ponteSendErr{msg: fmt.Sprintf("a caixa de %s está cheia (%d mensagens não entregues). Nada foi enviado; espere ele ler.", name, ponteBoxMax)}
	}
	total := size
	for _, q := range h.box {
		for _, m := range q {
			if !m.Got {
				total += len(m.Text)
			}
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
// "entregue". É o /wait do cliente antigo (sem confirmação de recebimento).
func (h *ponteHub) takeBoxLocked(id string) []ponteMsg {
	q := h.box[id]
	if len(q) == 0 {
		return nil
	}
	var keep []ponteBoxMsg
	out := make([]ponteMsg, 0, len(q))
	paused, now := h.pausedLocked(id), h.now()
	for _, m := range q {
		if t := h.track[m.ID]; (t != nil && t.pending) || (paused && !m.fromStudio()) || h.msgBarredLocked(&m, id) {
			keep = append(keep, m) // ainda não está no disco, entrega pausada ou retida pelo grupo
			continue
		}
		c := m.ponteMsg
		c.Text = ponteOldPrefix(c, now) + c.Text
		out = append(out, c)
		if h.track[m.ID] == nil {
			h.histStateLocked(m.ID, "entregue")
		}
		if t := h.track[m.ID]; t != nil && m.Tracked && !m.Got {
			h.noticeLocked(t, "entregue")
		}
	}
	if len(keep) > 0 {
		h.box[id] = keep
	} else {
		delete(h.box, id)
	}
	h.dirtyLocked()
	if len(out) == 0 {
		return nil
	}
	return out
}

// offerLocked: o /wait do protocolo 2. Devolve o que ainda não foi confirmado
// (sem tirar da caixa). O que acabou de ser devolvido a este mesmo processo
// espera ponteInFlight pela confirmação antes de ir de novo. Com a entrega
// pausada, só o que o próprio Studio mandou. v = o protocolo do cliente: o
// anterior ao 3 não escreve a data na moldura, então ela vai no texto.
func (h *ponteHub) offerLocked(id string, pid, v int) []ponteMsg {
	q := h.box[id]
	now := h.now().UnixMilli()
	paused := h.pausedLocked(id)
	var out []ponteMsg
	for i := range q {
		m := &q[i]
		if m.Got || (paused && !m.fromStudio()) || h.msgBarredLocked(m, id) {
			continue
		}
		if t := h.track[m.ID]; t != nil && t.pending {
			continue // ainda não está no disco (sendUIDInner)
		}
		if m.SentAt != 0 && m.SentPID == pid && now-m.SentAt < ponteInFlight.Milliseconds() {
			continue
		}
		if m.SentAt != 0 {
			// devolvida antes e não confirmada: a resposta se perdeu
			h.logLocked("PONTE REENTREGA msg=#%d para=%s", m.ID, ponteShortID(id))
		}
		m.SentPID, m.SentAt = pid, now
		c := m.ponteMsg
		if m.Resent {
			c.Text = ponteResentPrefix + c.Text
		}
		if v < 3 {
			c.Text = ponteOldPrefix(c, h.now()) + c.Text
		}
		out = append(out, c)
	}
	return out
}

// ponteResentPrefix: o começo do texto reentregue a um processo novo do agente.
const ponteResentPrefix = "(reenvio: entregue antes a outra sessão deste agente e talvez não lida) "

// confirmLocked: o cliente de `id` recebeu estas mensagens. Viram "entregue"
// e ficam na caixa até a leitura (/ack).
func (h *ponteHub) confirmLocked(id string, pid int, got []int64) {
	want := make(map[int64]bool, len(got))
	for _, g := range got {
		want[g] = true
	}
	q := h.box[id]
	for i := range q {
		m := &q[i]
		if !want[m.ID] || m.Got || (m.SentAt == 0 && h.msgBarredLocked(m, id)) {
			continue
		}
		m.Got, m.SentPID, m.GotAt, m.Resent = true, pid, h.now().UnixMilli(), false
		if t := h.track[m.ID]; t != nil && m.Tracked {
			h.noticeLocked(t, "entregue")
		}
		h.dirtyLocked()
	}
	h.trimGotLocked(id)
}

// trimGotLocked: das entregues e não lidas, a caixa guarda só as
// ponteRedeliverMax mais novas (é o máximo que um processo novo recebe de
// novo) e, somando todas as caixas, até ponteBoxMaxBytes de texto.
func (h *ponteHub) trimGotLocked(id string) {
	q := h.box[id]
	got := 0
	for i := len(q) - 1; i >= 0; i-- {
		if q[i].Got {
			got++
		}
	}
	if got > ponteRedeliverMax {
		drop := got - ponteRedeliverMax
		out := q[:0]
		for _, m := range q { // em ordem de id: as mais velhas primeiro
			if m.Got && drop > 0 {
				drop--
				h.dirtyLocked()
				continue
			}
			out = append(out, m)
		}
		h.box[id] = out
	}
	// texto entregue somando todas as caixas: sai o mais velho
	type ref struct {
		box string
		id  int64
		at  int64
		n   int
	}
	var refs []ref
	total := 0
	for bid, bq := range h.box {
		for _, m := range bq {
			if m.Got {
				refs = append(refs, ref{bid, m.ID, m.GotAt, len(m.Text)})
				total += len(m.Text)
			}
		}
	}
	if total <= ponteBoxMaxBytes {
		return
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].at < refs[j].at })
	for _, r := range refs {
		if total <= ponteBoxMaxBytes {
			break
		}
		h.dropMsgLocked(r.box, r.id)
		total -= r.n
		h.dirtyLocked()
	}
}

// redeliverLocked: um processo novo do agente (`pid`) entrou na ponte. O que
// foi entregue a outro processo e não foi lido volta a ser oferecido (o
// processo velho morreu ou foi trocado antes de o modelo ler).
//
// Limites: o que nunca foi confirmado volta sempre (não foi entregue). O que
// foi confirmado volta só se foi há menos de ponteGotKeep e só as
// ponteRedeliverMax mais novas, marcadas "(reenvio)", sem acordar a sessão
// (boxTopLocked); as outras confirmadas saem da caixa. Volta uma vez: uma
// mensagem reentregue e confirmada de novo não é reentregue outra vez.
//
// Com a entrega pausada nada muda aqui: a retomada (resumeLocked) chama de novo.
func (h *ponteHub) redeliverLocked(id string, pid int) {
	if h.pausedLocked(id) {
		return
	}
	q := h.box[id]
	cut := h.now().UnixMilli() - ponteGotKeep.Milliseconds()
	var got []int // índices das confirmadas a outro processo, mais nova primeiro
	for i := len(q) - 1; i >= 0; i-- {
		m := &q[i]
		if m.SentPID == pid || (!m.Got && m.SentAt == 0) {
			continue
		}
		if !m.Got {
			m.SentAt, m.SentPID = 0, 0 // oferecida e não confirmada: não foi entregue
			h.dirtyLocked()
			continue
		}
		got = append(got, i)
	}
	drop := map[int64]bool{}
	for n, i := range got {
		m := &q[i]
		if n >= ponteRedeliverMax || m.GotAt < cut || m.Redone {
			drop[m.ID] = true
			continue
		}
		m.Got, m.SentAt, m.SentPID, m.Resent, m.Redone = false, 0, 0, true, true
		h.dirtyLocked()
	}
	if len(drop) > 0 {
		out := q[:0]
		for _, m := range q {
			if !drop[m.ID] {
				out = append(out, m)
			}
		}
		if len(out) == 0 {
			delete(h.box, id)
		} else {
			h.box[id] = out
		}
		h.dirtyLocked()
	}
}

// readLocked: o agente `id` leu até `upto`. Recibos: "lida". O texto do que
// foi lido sai da caixa (e do disco).
//
// Protocolo 2: só sai da caixa o que já foi devolvido a um processo do agente
// (Got ou SentAt): a leitura pode chegar antes da confirmação do recebimento
// (o modelo leu enquanto o laço do cliente ainda não tinha confirmado).
func (h *ponteHub) readLocked(id string, upto int64) {
	h.readMatchLocked(id, func(m int64) bool { return m <= upto })
}

// readMatchLocked: readLocked para as mensagens em que match(id) vale.
func (h *ponteHub) readMatchLocked(id string, match func(int64) bool) {
	if q := h.box[id]; len(q) > 0 {
		out := q[:0]
		var gone []int64
		for _, m := range q {
			if match(m.ID) && (m.Got || m.SentAt != 0) {
				if h.track[m.ID] == nil {
					h.histStateLocked(m.ID, "lida")
				}
				if t := h.track[m.ID]; t != nil && m.Tracked && !m.Got {
					gone = append(gone, m.ID)
				}
				h.dirtyLocked()
				continue
			}
			out = append(out, m)
		}
		if len(out) == 0 {
			delete(h.box, id)
		} else {
			h.box[id] = out
		}
		for _, g := range gone {
			if t := h.track[g]; t != nil {
				h.noticeLocked(t, "entregue")
			}
		}
	}
	for _, t := range h.track {
		if t.ToID == id && match(t.ID) && t.State == "entregue" {
			h.noticeLocked(t, "lida")
		}
	}
}

// trackByUIDLocked: o recibo de um envio anterior com o mesmo uid.
func (h *ponteHub) trackByUIDLocked(fromID, uid string) *ponteTrack {
	if uid == "" {
		return nil
	}
	for _, t := range h.track {
		if t.UID == uid && t.FromID == fromID {
			return t
		}
	}
	return nil
}

// estado: as últimas mensagens de `fromID` e o estado de cada uma. A que foi
// entregue ou lida e ainda não teve resposta leva o estado do terminal do
// destino (esperando o usuário, trabalhando, hibernado...), para o remetente
// não ficar só com "lida".
func (h *ponteHub) estado(fromID string) []ponteTrackView {
	h.mu.Lock()
	var out []ponteTrackView
	toIDs := map[int64]string{}
	for _, t := range h.track {
		if t.FromID == fromID && fromID != "" {
			v := ponteTrackView{ID: t.ID, To: t.ToName, At: t.At, State: t.State, Late: t.Late}
			if t.State == "lida" {
				v.ReadAt = t.Done
			}
			barred := h.barredLocked(fromID, t.ToID)
			if t.Done == 0 && (h.pausedLocked(t.ToID) || (barred && t.State != "entregue")) {
				v.Paused = true
				if v.State == "enviada" {
					v.State = "guardada"
				}
			}
			v.ReplyAt = h.replyAtLocked(t)
			if t.RDest != nil && !barred && v.ReplyAt == 0 && (t.State == "lida" || t.State == "entregue") {
				c := *t.RDest
				v.Dest = &c
			}
			out = append(out, v)
			toIDs[t.ID] = t.ToID
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if len(out) > ponteEstadoMax {
		out = out[:ponteEstadoMax]
	}
	// a sessão de cada destino sem resposta (o terminal é procurado fora da trava)
	sids := map[int]string{}
	for i, v := range out {
		if v.ReplyAt == 0 && (v.State == "lida" || v.State == "entregue") {
			if sid := h.sessionOfLocked(toIDs[v.ID]); sid != "" && !h.barredLocked(fromID, toIDs[v.ID]) {
				sids[i] = sid
			}
		}
	}
	dest := h.dest
	h.mu.Unlock()
	if dest != nil {
		seen := map[string]*ponteDestView{}
		for i, sid := range sids {
			d, ok := seen[sid]
			if !ok {
				if v, found := dest(sid); found {
					d = &v
				}
				seen[sid] = d
			}
			if d != nil {
				c := *d
				out[i].Dest = &c
			}
		}
	}
	if out == nil {
		out = []ponteTrackView{}
	}
	return out
}

// ponteUnanswered: uma mensagem lida há algum tempo e sem resposta, com o
// terminal do destino (para o aviso da aba Início).
type ponteUnanswered struct {
	ID     int64
	From   string
	To     string
	ReadAt int64
	Dest   ponteDestView
}

// unanswered: as mensagens entre agentes lidas há mais de `after`, ainda sem
// resposta, cujo destino o Studio sabe onde está.
func (h *ponteHub) unanswered(after time.Duration) []ponteUnanswered {
	h.mu.Lock()
	cut := h.now().Add(-after).UnixMilli()
	old := h.now().Add(-24 * time.Hour).UnixMilli()
	type cand struct {
		u   ponteUnanswered
		sid string
	}
	var cands []cand
	for _, t := range h.track {
		if t.State != "lida" || t.Done == 0 || t.Done > cut || t.Done < old || t.FromID == "" {
			continue
		}
		if h.replyAtLocked(t) != 0 || h.barredLocked(t.FromID, t.ToID) {
			continue
		}
		sid := h.sessionOfLocked(t.ToID)
		if sid == "" {
			continue
		}
		from := t.FromID
		if a := h.agents[t.FromID]; a != nil {
			from = a.Name
		} else if k := h.known[t.FromID]; k != nil {
			from = k.Name
		}
		cands = append(cands, cand{ponteUnanswered{ID: t.ID, From: from, To: t.ToName, ReadAt: t.Done}, sid})
	}
	dest := h.dest
	h.mu.Unlock()
	if dest == nil {
		return nil
	}
	var out []ponteUnanswered
	for _, c := range cands {
		if d, ok := dest(c.sid); ok {
			c.u.Dest = d
			out = append(out, c.u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// replyAtLocked: quando o destino de `t` mandou a primeira mensagem ao
// remetente depois dela (0 = ainda não).
func (h *ponteHub) replyAtLocked(t *ponteTrack) int64 {
	if t.ToID == "" || t.FromID == "" {
		return 0
	}
	var at int64
	for _, r := range h.track {
		if r.FromID == t.ToID && r.ToID == t.FromID && r.ID > t.ID && (at == 0 || r.At < at) {
			at = r.At
		}
	}
	return at
}

// sessionOfLocked: a sessão do Claude do agente `id` ("" = não é Claude ou
// não se sabe).
func (h *ponteHub) sessionOfLocked(id string) string {
	if a := h.agents[id]; a != nil && a.Session != "" {
		return a.Session
	}
	if k := h.known[id]; k != nil && k.Session != "" {
		return k.Session
	}
	if strings.HasPrefix(id, "cc-") {
		return strings.TrimPrefix(id, "cc-")
	}
	return ""
}

// setDest: liga o estado dos terminais (o Studio que supervisiona o host).
func (h *ponteHub) setDest(f func(sid string) (ponteDestView, bool)) {
	h.mu.Lock()
	h.dest = f
	h.mu.Unlock()
}

// lateLocked: mensagem ainda não entregue depois de h.late: um aviso ao
// remetente (uma vez) e a linha PONTE ATRASO.
func (h *ponteHub) lateLocked(now int64) {
	late := h.late
	if late <= 0 {
		late = ponteLateAfter
	}
	cut := now - late.Milliseconds()
	for _, t := range h.track {
		if t.Late || (t.State != "enviada" && t.State != "guardada") || t.At > cut || h.pausedLocked(t.ToID) || h.barredLocked(t.FromID, t.ToID) {
			continue
		}
		t.Late, t.Quiet = true, false
		why := "fora da ponte"
		if h.agents[t.ToID] != nil {
			why = "na ponte, sem confirmar o recebimento"
		}
		h.logLocked("PONTE ATRASO msg=#%d de=%s para=%s destino=%q", t.ID, ponteShortID(t.FromID), ponteShortID(t.ToID), why)
		h.noticeLocked(t, "atrasada")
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
// Recibo quieto (o destino estava ligado): só muda o estado. "atrasada" não
// muda o estado: só avisa.
func (h *ponteHub) noticeLocked(t *ponteTrack, state string) {
	now := h.now().UnixMilli()
	var text string
	switch state {
	case "entregue":
		text = fmt.Sprintf("sua mensagem #%d para %s (enviada às %s) foi entregue às %s; ainda não lida.", t.ID, t.ToName, ponteClock(t.At), ponteClock(now))
		if t.State == "guardada" {
			text = fmt.Sprintf("sua mensagem #%d para %s (guardada às %s) foi entregue às %s; ainda não lida.", t.ID, t.ToName, ponteClock(t.At), ponteClock(now))
		}
	case "lida":
		text = fmt.Sprintf("sua mensagem #%d para %s (enviada às %s) foi lida às %s.", t.ID, t.ToName, ponteClock(t.At), ponteClock(now))
	case "venceu":
		text = fmt.Sprintf("sua mensagem #%d para %s (guardada às %s) venceu sem ser entregue (prazo de %s) e foi apagada.", t.ID, t.ToName, ponteClock(t.At), ponteTTLText(h.ttl))
	case "recusada":
		text = fmt.Sprintf("sua mensagem #%d para %s (enviada às %s) não foi entregue: %s.", t.ID, t.ToName, ponteClock(t.At), t.Why)
	case "atrasada":
		text = fmt.Sprintf("sua mensagem #%d para %s (enviada às %s) ainda não foi entregue: %s não confirmou o recebimento. Ela continua guardada e será entregue quando %s voltar à ponte; você recebe outro aviso quando for entregue.",
			t.ID, t.ToName, ponteClock(t.At), t.ToName, t.ToName)
	default:
		return
	}
	if state != "atrasada" {
		t.State = state
	}
	if state == "lida" || state == "venceu" || state == "recusada" {
		t.Done = now
	}
	h.dirtyLocked()
	if t.FromID == "" || (t.Quiet && state != "atrasada" && state != "recusada") || h.rede[t.FromID] != nil {
		// remetente de outro PC: o Studio de lá pergunta o estado (ponte_rede.go)
		return
	}
	if t.Notice != 0 {
		q := h.box[t.FromID]
		for i := range q {
			if q[i].ID == t.Notice && q[i].Kind == "aviso" && !q[i].Got && q[i].SentAt == 0 {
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
	h.histSyncLocked() // antes de os recibos finais saírem
	defer h.histTrimLocked(now)
	for id, at := range h.erased {
		if at < now-(ponteBoxTTL+24*time.Hour).Milliseconds() {
			delete(h.erased, id)
			h.dirtyLocked()
		}
	}
	cut := now - h.ttl.Milliseconds()
	for id, q := range h.box {
		if h.pausedLocked(id) {
			continue // entrega pausada pelo usuário: nada vence
		}
		out := q[:0]
		gotCut := now - ponteGotKeep.Milliseconds()
		for _, m := range q {
			if m.Got && m.GotAt != 0 && m.GotAt < gotCut {
				h.dirtyLocked() // entregue há mais de um dia e nunca lida: sai
				continue
			}
			if max(m.At, m.Base) >= cut {
				out = append(out, m)
				continue
			}
			if t := h.track[m.ID]; t != nil && m.Tracked && !m.Got && (t.State == "guardada" || t.State == "enviada") {
				defer h.noticeLocked(t, "venceu") // depois do laço: o aviso entra noutra caixa
			}
			if h.msgBarredLocked(&m, id) {
				h.erased[m.ID] = now // retida pelo grupo: o programa do agente pode ainda a segurar
			}
			h.dirtyLocked()
		}
		if len(out) == 0 {
			delete(h.box, id)
		} else {
			h.box[id] = out
		}
	}
	keep := now - ponteTrackKeep.Milliseconds()
	for id, t := range h.track {
		switch {
		case t.Done != 0:
			if t.Done < keep {
				delete(h.track, id) // final (lida, venceu): some depois de um dia
				h.dirtyLocked()
			}
		case t.At < cut && t.State != "guardada" && t.State != "enviada":
			delete(h.track, id) // entregue e nunca lida: sem mais avisos
			h.dirtyLocked()
		}
	}
	h.lateLocked(now)
	var absent []*ponteKnown
	for id, k := range h.known {
		if h.agents[id] != nil || h.pause.Agents[id] != 0 {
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
	Pause   *pontePause              `json:"pause,omitempty"`
	Erased  map[int64]int64          `json:"erased,omitempty"`
}

type ponteStore struct {
	path    string
	mu      sync.Mutex // uma gravação de cada vez
	dirty   uint64     // sob h.mu
	written uint64     // sob mu
	write   func(path string, b []byte) error
	lastBak time.Time // sob mu: a .bak é regravada no máximo a cada ponteBakEvery
	// bakGen (sob mu): o usuário apagou mensagens nesta versão: a .bak também
	// tem de ser regravada com ela ou uma mais nova (0 = não)
	bakGen uint64
}

// ponteBakEvery: a .bak (a versão anterior do arquivo) não é regravada a cada
// envio; uma vez por minuto basta para sobreviver a um arquivo estragado.
const ponteBakEvery = time.Minute

// ponteSnap: uma cópia do estado, tirada sob h.mu; o JSON é montado fora dela.
type ponteSnap struct {
	gen uint64
	f   ponteStoreFile
}

func (h *ponteHub) dirtyLocked() {
	if h.store != nil {
		h.store.dirty++
	}
}

// snapshotLocked: copia o estado para gravar (a serialização e o disco ficam
// fora da trava, em saveSnapshot).
func (h *ponteHub) snapshotLocked() *ponteSnap {
	if h.store == nil {
		return nil
	}
	f := ponteStoreFile{Version: ponteStoreVersion, Seq: h.seq, Box: make(map[string][]ponteBoxMsg, len(h.box))}
	f.Known = make([]*ponteKnown, 0, len(h.known))
	for _, k := range h.known {
		cp := *k
		cp.Aliases = append([]string(nil), k.Aliases...) // rememberLocked reusa o vetor
		f.Known = append(f.Known, &cp)
	}
	for id, q := range h.box {
		f.Box[id] = append([]ponteBoxMsg(nil), q...)
	}
	f.Track = make([]*ponteTrack, 0, len(h.track))
	for _, t := range h.track {
		cp := *t
		f.Track = append(f.Track, &cp)
	}
	f.Pause = h.pause.clone()
	f.Erased = maps.Clone(h.erased)
	return &ponteSnap{gen: h.store.dirty, f: f}
}

// saveSnapshot monta o JSON e grava (durável). Uma foto mais velha que a
// última gravada não volta atrás.
func (h *ponteHub) saveSnapshot(s *ponteSnap) error {
	if s == nil || h.store == nil {
		return nil
	}
	sort.Slice(s.f.Known, func(i, j int) bool { return s.f.Known[i].ID < s.f.Known[j].ID })
	sort.Slice(s.f.Track, func(i, j int) bool { return s.f.Track[i].ID < s.f.Track[j].ID })
	b, err := json.Marshal(s.f)
	if err != nil {
		return err
	}
	st := h.store
	st.mu.Lock()
	defer st.mu.Unlock()
	if s.gen >= st.written {
		if err := st.write(st.path, b); err != nil {
			return err
		}
		st.written = s.gen
	}
	if st.bakGen != 0 && s.gen >= st.bakGen {
		// o que o usuário apagou não pode voltar pela cópia de recuperação
		if err := writeDurablePerm(st.path+".bak", b, 0o600); err != nil {
			return err
		}
		st.bakGen, st.lastBak = 0, time.Now()
	}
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
	same := h.store.written == h.store.dirty && h.store.bakGen == 0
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

// writeThrottled: a gravação padrão. A .bak só é regravada se passou
// ponteBakEvery desde a última (chamada sob st.mu).
func (st *ponteStore) writeThrottled(path string, b []byte) error {
	if time.Since(st.lastBak) >= ponteBakEvery {
		if old, err := os.ReadFile(path); err == nil && json.Valid(old) {
			if writeDurablePerm(path+".bak", old, 0o600) == nil {
				st.lastBak = time.Now()
			}
		}
	}
	return writeDurablePerm(path, b, 0o600)
}

// openStore lê o arquivo (ou a .bak, se ele estiver ilegível) e passa a
// gravar nele. Chamado uma vez, antes de a ponte receber pedidos.
func (h *ponteHub) openStore(path string, write func(string, []byte) error) error {
	st := &ponteStore{path: path, write: write}
	if write == nil {
		st.write = st.writeThrottled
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
	h.store = st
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
		if ponteIsConversa(id) {
			continue // conversa do celular de antes de o Studio reabrir
		}
		h.box[id] = append(h.box[id], q...)
	}
	for _, t := range f.Track {
		if t != nil && t.ID != 0 {
			h.track[t.ID] = t
		}
	}
	if f.Pause != nil {
		h.pause = *f.Pause.clone()
	}
	for id, at := range f.Erased {
		h.erased[id] = at
	}
	h.purgeLocked(h.now().UnixMilli(), true)
	return nil
}

// runPonteStore grava a caixa em até 1 s depois de cada mudança e na saída.
func runPonteStore(ctx context.Context, h *ponteHub) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			_ = h.flush()
			_ = h.flushHist(true)
			return
		case <-t.C:
			if n%10 == 0 {
				h.tick() // prazo e aviso de atraso, mesmo sem nenhum agente ativo
			}
			_ = h.flush()
			if n%5 == 0 {
				_ = h.flushHist(false)
			}
		}
	}
}

// tick: limpeza e aviso de atraso (no máximo a cada pontePurgeEvery).
func (h *ponteHub) tick() {
	h.mu.Lock()
	h.regroupLocked()
	h.purgeLocked(h.now().UnixMilli(), false)
	h.mu.Unlock()
}

// ponteLateFromEnv: BETHSTUDIO_PONTE_ATRASO_S encurta o aviso de atraso (só para testes).
func ponteLateFromEnv() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("BETHSTUDIO_PONTE_ATRASO_S"))); err == nil && v >= 5 && time.Duration(v)*time.Second < ponteLateAfter {
		return time.Duration(v) * time.Second
	}
	return ponteLateAfter
}

// ponteTTLFromEnv: BETHSTUDIO_PONTE_PRAZO_S encurta o prazo (só para testes).
func ponteTTLFromEnv() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("BETHSTUDIO_PONTE_PRAZO_S"))); err == nil && v >= 5 && time.Duration(v)*time.Second < ponteBoxTTL {
		return time.Duration(v) * time.Second
	}
	return ponteBoxTTL
}
