package main

// phone_message.go — envio confirmado do celular: POST /api/phone/message {id, pane_id, text, kind}.
//
// Pelo WebSocket o celular não sabe se o texto chegou (socket meio aberto depois de voltar do
// segundo plano). Aqui o PC cola o texto, espera, manda o Enter e só então responde.
//
// O `id` vem do celular e torna a repetição segura: o mesmo id nunca é digitado duas vezes. Se
// colou e o Enter falhou, a resposta traz pasted=true e a repetição manda só o Enter (o celular
// devolve o pasted, que vale também se o Studio reiniciou e esqueceu o id).
//
// kind: "" cola (bracketed paste) e dá Enter; "command" digita como teclas (o agente abre o
// autocompletar do "/") e dá Enter; "enter" só dá Enter (o texto já está na caixa do PC).
//
// O texto nunca vai para log: só tamanho e terminal, como na colagem pelo WebSocket.

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	phoneMsgKeep = 500 // ids recentes guardados em memória
	// o host recusa em milissegundos; quem escreve espera isto pelo aviso de erro da ponte
	phoneMsgSettle = 150 * time.Millisecond
)

var (
	phoneMsgIDRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	paneWriteErrorRe = regexp.MustCompile(`^(?:paste|send) to pane (\d+):`)
)

type phoneMsg struct {
	mu     sync.Mutex // duas chamadas do mesmo id: a segunda espera e vê o resultado
	refs   int        // chamadas em andamento (com phoneMsgs.mu)
	sum    [sha256.Size]byte
	pasted bool
	done   bool
	at     int64 // hora do PC (ms) em que começou a escrever
}

type phoneMsgs struct {
	mu    sync.Mutex
	byID  map[string]*phoneMsg
	order []string
	lanes map[int]*sync.Mutex // um envio por terminal: nada entra entre o texto e o Enter
	errs  map[int]bool        // terminal com envio em andamento -> a ponte recusou
	sleep func(time.Duration) // nil = time.Sleep (trocado nos testes)
}

func (p *phoneMsgs) acquire(id string, pane int) (*phoneMsg, *sync.Mutex) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byID == nil {
		p.byID, p.lanes, p.errs = map[string]*phoneMsg{}, map[int]*sync.Mutex{}, map[int]bool{}
	}
	m := p.byID[id]
	if m == nil {
		m = &phoneMsg{}
		p.byID[id] = m
		p.order = append(p.order, id)
		for i := 0; len(p.order) > phoneMsgKeep && i < len(p.order); {
			if old := p.order[i]; p.byID[old].refs == 0 && old != id {
				delete(p.byID, old)
				p.order = append(p.order[:i], p.order[i+1:]...)
			} else {
				i++
			}
		}
	}
	m.refs++
	if p.lanes[pane] == nil {
		p.lanes[pane] = &sync.Mutex{}
	}
	return m, p.lanes[pane]
}

// lane: a trava de escrita do terminal, para quem escreve fora desta rota.
func (p *phoneMsgs) lane(pane int) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byID == nil {
		p.byID, p.lanes, p.errs = map[string]*phoneMsg{}, map[int]*sync.Mutex{}, map[int]bool{}
	}
	if p.lanes[pane] == nil {
		p.lanes[pane] = &sync.Mutex{}
	}
	return p.lanes[pane]
}

func (p *phoneMsgs) release(m *phoneMsg) {
	p.mu.Lock()
	m.refs--
	p.mu.Unlock()
}

// noteBridgeError: a ponte avisa a recusa do host num evento à parte ("paste to pane 3: ...").
func (p *phoneMsgs) noteBridgeError(msg string) {
	g := paneWriteErrorRe.FindStringSubmatch(msg)
	if g == nil {
		return
	}
	pane, _ := strconv.Atoi(g[1])
	p.mu.Lock()
	if _, busy := p.errs[pane]; busy {
		p.errs[pane] = true
	}
	p.mu.Unlock()
}

// watchErrors liga a escuta de recusas do terminal; refused diz se houve uma.
func (p *phoneMsgs) watchErrors(pane int) (refused func() bool, stop func()) {
	p.mu.Lock()
	p.errs[pane] = false
	p.mu.Unlock()
	return func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.errs[pane]
		}, func() {
			p.mu.Lock()
			delete(p.errs, pane)
			p.mu.Unlock()
		}
}

func (p *phoneMsgs) wait(d time.Duration) {
	if p.sleep != nil {
		p.sleep(d)
		return
	}
	time.Sleep(d)
}

// phoneEnterDelay: a pausa entre o texto e o Enter (a mesma de chatEnterDelayMs, em
// frontend/src/lib/chat.ts). No WSL a colagem chega marcada (bracketed paste) e o agente sabe onde
// ela acaba. No PowerShell/cmd a ConPTY tira essas marcas: o agente adivinha a colagem pelo ritmo,
// e um Enter que chega logo atrás entra como quebra de linha dentro dela em vez de enviar. Texto
// maior leva mais tempo para passar.
func phoneEnterDelay(kind, text string) time.Duration {
	if kind == "command" {
		return 250 * time.Millisecond
	}
	return time.Duration(min(1500, 400+utf8.RuneCountInString(text)/10)) * time.Millisecond
}

var errPaneRefused = errors.New("O PC não conseguiu escrever neste terminal.")

// deliver escreve o que ainda falta de uma mensagem: texto e Enter.
func (p *phoneMsgs) deliver(m *phoneMsg, pane int, kind, text string, write func(op, data string) error) error {
	refused, stop := p.watchErrors(pane)
	defer stop()
	if m.at == 0 || !m.pasted {
		m.at = time.Now().UnixMilli()
	}
	if !m.pasted && kind != "enter" {
		op := "paste"
		if kind == "command" {
			op = "send"
		}
		if err := write(op, text); err != nil {
			return err
		}
		m.pasted = true
		p.wait(phoneEnterDelay(kind, text))
		if refused() {
			m.pasted = false
			return errPaneRefused
		}
	}
	if err := write("send", "\r"); err != nil {
		return err
	}
	p.wait(phoneMsgSettle)
	if refused() {
		return errPaneRefused
	}
	m.done = true
	return nil
}

func (s *server) servePhoneMessage(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string, pasted bool) {
		writeJSON(w, code, map[string]any{"ok": false, "pasted": pasted, "error": msg})
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	h := s.hub
	if h.readOnly {
		fail(http.StatusForbidden, "O PC está em somente leitura.", false)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "use application/json", http.StatusUnsupportedMediaType)
		return
	}
	var req struct {
		ID     string `json:"id"`
		Pane   *int   `json:"pane_id"`
		Text   string `json:"text"`
		Kind   string `json:"kind"`
		Pasted bool   `json:"pasted"`
	}
	// o JSON escapa o texto: folga de 2x sobre o limite, conferido de novo abaixo
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxDataBytes)).Decode(&req); err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			fail(http.StatusRequestEntityTooLarge, "Texto grande demais.", false)
			return
		}
		fail(http.StatusBadRequest, "pedido inválido", false)
		return
	}
	enter := req.Kind == "enter"
	if !phoneMsgIDRe.MatchString(req.ID) || req.Pane == nil || *req.Pane < 0 ||
		(req.Kind != "" && req.Kind != "command" && !enter) || enter != (strings.TrimSpace(req.Text) == "") {
		fail(http.StatusBadRequest, "pedido inválido", false)
		return
	}
	if len(req.Text) > maxDataBytes {
		fail(http.StatusRequestEntityTooLarge, "Texto grande demais.", false)
		return
	}
	pane := *req.Pane
	m, lane := h.phoneMsgs.acquire(req.ID, pane)
	defer h.phoneMsgs.release(m)
	m.mu.Lock()
	defer m.mu.Unlock()
	sum := sha256.Sum256([]byte(strconv.Itoa(pane) + "|" + req.Kind + "|" + req.Text))
	if m.at != 0 && m.sum != sum {
		fail(http.StatusConflict, "Este envio já foi usado por outra mensagem.", m.pasted)
		return
	}
	m.sum = sum
	m.pasted = m.pasted || (req.Pasted && m.at == 0)
	if m.done { // repetição: já está no terminal
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pasted": true, "at": m.at, "again": true})
		return
	}
	lane.Lock()
	defer lane.Unlock()
	if h.bridge == nil {
		fail(http.StatusBadGateway, msgConnecting, m.pasted)
		return
	}
	if panes := h.sysmonPanes(); len(panes) > 0 {
		if _, ok := h.paneLite(pane); !ok {
			// 410 e não 404: 404 é "PC antigo sem esta rota"
			fail(http.StatusGone, "Este terminal não está mais aberto no PC.", m.pasted)
			return
		}
	}
	if h.hib != nil && h.hib.InputBlocked(pane) { // o texto cairia no shell
		fail(http.StatusConflict, msgHibBlocked, m.pasted)
		return
	}
	if !m.pasted && !enter {
		actions.add(fmt.Sprintf("paste%d", pane), fmt.Sprintf("ACAO colagem pane=%d bytes=%d", pane, len(req.Text)), len(req.Text))
	}
	// Não depende da conexão do celular: se ela cair no meio, o Enter vai do mesmo jeito.
	err := h.phoneMsgs.deliver(m, pane, req.Kind, req.Text, func(op, data string) error {
		return h.bridge.write(map[string]any{"op": op, "pane_id": pane, "data": data})
	})
	if err != nil {
		msg := err.Error()
		if !errors.Is(err, errPaneRefused) {
			msg = msgConnecting
		}
		fail(http.StatusBadGateway, msg, m.pasted)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pasted": true, "at": m.at})
}
