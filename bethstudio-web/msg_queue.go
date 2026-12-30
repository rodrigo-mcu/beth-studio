package main

// msg_queue.go — "Fila de mensagens ao agente": com o agente ocupado, a pessoa
// deixa mensagens na fila do terminal em vez de interromper; o Studio manda a
// próxima quando o agente fica pronto. Opcional (desligada por padrão).
//
// A janela já sabe a fase de cada agente (rodando / pronto / aguardando você,
// como na lista lateral) e a repete a cada ~1,5 s em /api/msgqueue/report; a
// decisão de enviar é daqui, sem Win32 nem bridge: tudo entra por mqDeps
// (msg_queue_wire.go monta as de verdade; os testes trocam).
//
// Regras de envio (uma mensagem por vez):
//   - só com a fase "ready" estável por mqReadyStable relatórios seguidos;
//   - "waiting" (pedido de permissão) e qualquer outra fase ("unknown") bloqueiam;
//   - depois de enviar, espera o agente ficar "running" e voltar a "ready";
//     se nunca ficar ocupado, libera depois de mqBusyWait;
//   - a fila só anda se a janela estiver relatando (sem janela, nada é enviado).
//
// Privacidade: o texto das mensagens só existe na memória e em message-queue.json;
// o log recebe só contagens e estados.

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	mqReadyStable = 2                // relatórios "ready" seguidos antes de enviar
	mqBusyWait    = 30 * time.Second // depois de enviar, quanto esperar o agente ficar ocupado
	mqMaxText     = 20000            // bytes por mensagem
	mqMaxItems    = 50               // mensagens por fila
	mqStaleQueue  = 30 * 24 * time.Hour
	mqPaneGone    = 30 * time.Second
)

type mqItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type mqQueue struct {
	Paused  bool     `json:"paused,omitempty"`
	Items   []mqItem `json:"items"`
	Touched int64    `json:"touched"`
}

type mqFile struct {
	Version int                 `json:"version"`
	Enabled bool                `json:"enabled"`
	Queues  map[string]*mqQueue `json:"queues"`
}

// mqPaneReport: o que a janela diz de cada terminal com agente.
type mqPaneReport struct {
	Pane   int    `json:"pane"`
	Phase  string `json:"phase"` // running | ready | waiting | unknown
	Tool   string `json:"tool,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Distro string `json:"distro,omitempty"`
	Cwd    string `json:"cwd,omitempty"`
}

type mqPane struct {
	key       string
	specKey   string
	phase     string
	phaseAt   time.Time // desde quando a fase é esta (o primeiro relato com ela)
	readyN    int
	awaitBusy bool
	sentAt    time.Time
	sentID    string
	seen      time.Time
}

type mqView struct {
	Key    string   `json:"key"`
	Phase  string   `json:"phase"`
	Paused bool     `json:"paused"`
	Items  []mqItem `json:"items"`
	// Sent: a última que o Studio mandou, para o chat saber que ela saiu por envio e não por exclusão
	Sent *mqSent `json:"sent,omitempty"`
}

type mqSent struct {
	ID string `json:"id"`
	At int64  `json:"at"`
}

type mqDeps struct {
	now  func() time.Time
	save func(b []byte) error
	load func() ([]byte, bool)
	// send digita o texto no terminal como a colagem do Studio (bracketed paste) e dá Enter.
	send func(pane int, text string) error
	// sessionOf: id da sessão do agente neste terminal ("" = não sabe)
	sessionOf func(pane int) string
	logf      func(format string, args ...any)
	newID     func() string
}

type mqCoord struct {
	mu    sync.Mutex
	d     mqDeps
	f     mqFile
	panes map[int]*mqPane
}

var (
	errMQOff     = errors.New("a fila de mensagens está desligada em Configurações")
	errMQUnknown = errors.New("terminal desconhecido: espere a janela atualizar")
	errMQEmpty   = errors.New("mensagem vazia")
	errMQBig     = errors.New("mensagem grande demais")
	errMQFull    = errors.New("a fila deste terminal está cheia")
	errMQItem    = errors.New("essa mensagem não está mais na fila")
	errMQBlocked = errors.New("o agente está esperando uma resposta sua: responda no terminal antes")
)

func newMQCoord(d mqDeps) *mqCoord {
	if d.logf == nil {
		d.logf = func(string, ...any) {}
	}
	c := &mqCoord{d: d, panes: map[int]*mqPane{}}
	c.f = mqFile{Version: 1, Queues: map[string]*mqQueue{}}
	if b, ok := d.load(); ok {
		var f mqFile
		if json.Unmarshal(b, &f) == nil {
			if f.Queues == nil {
				f.Queues = map[string]*mqQueue{}
			}
			f.Version = 1
			c.f = f
		}
	}
	return c
}

// mqSpecKey: identidade do terminal quando a sessão do agente não é conhecida.
func mqSpecKey(r mqPaneReport) string {
	return "spec:" + strings.ToLower(strings.Join([]string{r.Tool, r.Kind, r.Distro, r.Cwd}, "|"))
}

func (c *mqCoord) saveLocked() {
	b, err := json.Marshal(c.f)
	if err == nil {
		err = c.d.save(b)
	}
	if err != nil {
		c.d.logf("FILA erro_ao_gravar")
	}
}

func (c *mqCoord) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.f.Enabled
}

func (c *mqCoord) SetEnabled(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.f.Enabled == on {
		return
	}
	c.f.Enabled = on
	c.saveLocked()
	if on {
		c.d.logf("FILA ligada")
	} else {
		c.d.logf("FILA desligada")
	}
}

func (c *mqCoord) queueLocked(key string, create bool) *mqQueue {
	q := c.f.Queues[key]
	if q == nil && create {
		q = &mqQueue{Items: []mqItem{}}
		c.f.Queues[key] = q
	}
	return q
}

func (c *mqCoord) viewLocked(pane int) mqView {
	st := c.panes[pane]
	if st == nil {
		return mqView{Items: []mqItem{}}
	}
	v := mqView{Key: st.key, Phase: st.phase, Items: []mqItem{}}
	if q := c.f.Queues[st.key]; q != nil {
		v.Paused = q.Paused
		v.Items = append(v.Items, q.Items...)
	}
	if st.sentID != "" {
		v.Sent = &mqSent{ID: st.sentID, At: st.sentAt.UnixMilli()}
	}
	return v
}

// View: a fila do terminal.
func (c *mqCoord) View(pane int) mqView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewLocked(pane)
}

// Views: a fila de cada terminal conhecido.
func (c *mqCoord) Views() map[int]mqView {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int]mqView, len(c.panes))
	for p := range c.panes {
		out[p] = c.viewLocked(p)
	}
	return out
}

func (c *mqCoord) total() int {
	n := 0
	for _, q := range c.f.Queues {
		n += len(q.Items)
	}
	return n
}

// Report: a janela diz a fase de cada terminal com agente; envia o que estiver na hora.
func (c *mqCoord) Report(list []mqPaneReport) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.d.now()
	changed := false
	seen := map[int]bool{}
	for _, r := range list {
		seen[r.Pane] = true
		st := c.panes[r.Pane]
		if st == nil {
			st = &mqPane{}
			c.panes[r.Pane] = st
		}
		st.seen = now
		st.specKey = mqSpecKey(r)
		key := st.specKey
		if sid := c.d.sessionOf(r.Pane); sid != "" {
			key = "sid:" + sid
		}
		if key != st.key {
			if st.key != "" && st.key != key {
				// identidade nova: o terminal mudou de sessão; a espera recomeça
				st.readyN, st.awaitBusy = 0, false
			}
			st.key = key
		}
		if strings.HasPrefix(key, "sid:") {
			// a fila feita antes de a sessão ser conhecida passa para a da sessão
			if old := c.f.Queues[st.specKey]; old != nil && len(old.Items) > 0 && !c.otherPaneUsesSpec(r.Pane, st.specKey) {
				q := c.queueLocked(key, true)
				q.Items = append(q.Items, old.Items...)
				if len(q.Items) > mqMaxItems {
					q.Items = q.Items[:mqMaxItems]
				}
				delete(c.f.Queues, st.specKey)
				changed = true
			}
		}
		if st.phase != r.Phase || st.phaseAt.IsZero() {
			st.phaseAt = now
		}
		st.phase = r.Phase
		switch r.Phase {
		case "running":
			st.awaitBusy = false
			st.readyN = 0
		case "ready":
			st.readyN++
		default:
			st.readyN = 0
		}
		if c.f.Enabled && c.dueLocked(st, now) {
			if c.sendNextLocked(r.Pane, st, now, "enviou") {
				changed = true
			}
		}
	}
	for p, st := range c.panes {
		if !seen[p] && now.Sub(st.seen) > mqPaneGone {
			delete(c.panes, p)
		}
	}
	if c.pruneLocked(now) {
		changed = true
	}
	if changed {
		c.saveLocked()
	}
}

// PhaseOf: a última fase que a janela informou para o terminal (running, ready,
// waiting, unknown), se o relato tem até maxAge. Usada pela ponte que comanda
// agentes (ponte_comanda.go).
func (c *mqCoord) PhaseOf(pane int, maxAge time.Duration) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.panes[pane]
	if st == nil || c.d.now().Sub(st.seen) > maxAge {
		return "", false
	}
	return st.phase, true
}

// PhaseSince: como PhaseOf, e desde quando a janela relata essa fase (o
// primeiro relato com ela; a janela relata a cada 1,5 s).
func (c *mqCoord) PhaseSince(pane int, maxAge time.Duration) (string, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.panes[pane]
	if st == nil || c.d.now().Sub(st.seen) > maxAge {
		return "", time.Time{}, false
	}
	return st.phase, st.phaseAt, true
}

func (c *mqCoord) otherPaneUsesSpec(pane int, spec string) bool {
	for p, st := range c.panes {
		if p != pane && st.key == spec {
			return true
		}
	}
	return false
}

func (c *mqCoord) dueLocked(st *mqPane, now time.Time) bool {
	q := c.f.Queues[st.key]
	if q == nil || len(q.Items) == 0 || q.Paused || st.phase != "ready" || st.readyN < mqReadyStable {
		return false
	}
	if st.awaitBusy {
		if now.Sub(st.sentAt) < mqBusyWait {
			return false
		}
		c.d.logf("FILA liberada_sem_ocupado")
	}
	return true
}

// sendNextLocked manda o primeiro da fila; em falha o item continua nela.
func (c *mqCoord) sendNextLocked(pane int, st *mqPane, now time.Time, what string) bool {
	q := c.f.Queues[st.key]
	it := q.Items[0]
	return c.sendItemLocked(pane, st, q, 0, it, now, what)
}

func (c *mqCoord) sendItemLocked(pane int, st *mqPane, q *mqQueue, idx int, it mqItem, now time.Time, what string) bool {
	if err := c.d.send(pane, it.Text); err != nil {
		c.d.logf("FILA falhou_ao_enviar pane=%d restantes=%d", pane, len(q.Items))
		// espera um pouco antes de tentar de novo, sem martelar a ponte
		st.readyN = 0
		return false
	}
	q.Items = append(q.Items[:idx], q.Items[idx+1:]...)
	q.Touched = now.UnixMilli()
	st.awaitBusy = true
	st.sentAt = now
	st.sentID = it.ID
	st.readyN = 0
	c.d.logf("FILA %s pane=%d restantes=%d", what, pane, len(q.Items))
	return true
}

func (c *mqCoord) pruneLocked(now time.Time) bool {
	ch := false
	for k, q := range c.f.Queues {
		if len(q.Items) == 0 && !q.Paused {
			delete(c.f.Queues, k)
			ch = true
		} else if q.Touched > 0 && now.Sub(time.UnixMilli(q.Touched)) > mqStaleQueue {
			delete(c.f.Queues, k)
			ch = true
		}
	}
	return ch
}

func (c *mqCoord) paneQueue(pane int, create bool) (*mqPane, *mqQueue, error) {
	if !c.f.Enabled {
		return nil, nil, errMQOff
	}
	st := c.panes[pane]
	if st == nil || st.key == "" {
		return nil, nil, errMQUnknown
	}
	return st, c.queueLocked(st.key, create), nil
}

func findItem(q *mqQueue, id string) int {
	if q == nil {
		return -1
	}
	for i, it := range q.Items {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func (c *mqCoord) Add(pane int, text string) (mqView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		return mqView{}, errMQEmpty
	}
	if len(text) > mqMaxText {
		return mqView{}, errMQBig
	}
	_, q, err := c.paneQueue(pane, true)
	if err != nil {
		return mqView{}, err
	}
	if len(q.Items) >= mqMaxItems {
		return mqView{}, errMQFull
	}
	now := c.d.now()
	q.Items = append(q.Items, mqItem{ID: c.d.newID(), Text: text, At: now.UnixMilli()})
	q.Touched = now.UnixMilli()
	c.saveLocked()
	c.d.logf("FILA enfileirou pane=%d total=%d", pane, len(q.Items))
	return c.viewLocked(pane), nil
}

func (c *mqCoord) Edit(pane int, id, text string) (mqView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		return mqView{}, errMQEmpty
	}
	if len(text) > mqMaxText {
		return mqView{}, errMQBig
	}
	_, q, err := c.paneQueue(pane, false)
	if err != nil {
		return mqView{}, err
	}
	i := findItem(q, id)
	if i < 0 {
		return mqView{}, errMQItem
	}
	q.Items[i].Text = text
	c.saveLocked()
	c.d.logf("FILA editou pane=%d total=%d", pane, len(q.Items))
	return c.viewLocked(pane), nil
}

func (c *mqCoord) Delete(pane int, id string) (mqView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, q, err := c.paneQueue(pane, false)
	if err != nil {
		return mqView{}, err
	}
	i := findItem(q, id)
	if i < 0 {
		return mqView{}, errMQItem
	}
	q.Items = append(q.Items[:i], q.Items[i+1:]...)
	c.saveLocked()
	c.d.logf("FILA removeu pane=%d total=%d", pane, len(q.Items))
	return c.viewLocked(pane), nil
}

// Move troca a mensagem de lugar: dir -1 sobe, +1 desce.
func (c *mqCoord) Move(pane int, id string, dir int) (mqView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, q, err := c.paneQueue(pane, false)
	if err != nil {
		return mqView{}, err
	}
	i := findItem(q, id)
	if i < 0 {
		return mqView{}, errMQItem
	}
	j := i + dir
	if j >= 0 && j < len(q.Items) {
		q.Items[i], q.Items[j] = q.Items[j], q.Items[i]
		c.saveLocked()
		c.d.logf("FILA reordenou pane=%d total=%d", pane, len(q.Items))
	}
	return c.viewLocked(pane), nil
}

func (c *mqCoord) SetPaused(pane int, paused bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, q, err := c.paneQueue(pane, paused)
	if err != nil {
		return err
	}
	if q == nil || q.Paused == paused {
		return nil
	}
	q.Paused = paused
	c.saveLocked()
	if paused {
		c.d.logf("FILA pausou pane=%d total=%d", pane, len(q.Items))
	} else {
		c.d.logf("FILA retomou pane=%d total=%d", pane, len(q.Items))
	}
	return nil
}

// SendNow manda esta mensagem já, mesmo com o agente ocupado (a pessoa escolheu);
// nunca sobre um pedido de permissão nem em estado desconhecido.
func (c *mqCoord) SendNow(pane int, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, q, err := c.paneQueue(pane, false)
	if err != nil {
		return err
	}
	i := findItem(q, id)
	if i < 0 {
		return errMQItem
	}
	if st.phase != "ready" && st.phase != "running" {
		return errMQBlocked
	}
	if !c.sendItemLocked(pane, st, q, i, q.Items[i], c.d.now(), "enviar_agora") {
		return errors.New("não consegui digitar no terminal agora")
	}
	c.saveLocked()
	return nil
}
