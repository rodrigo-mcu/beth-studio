package main

// msg_queue_wire.go — liga a fila de mensagens (msg_queue.go) ao Studio:
// arquivo message-queue.json (gravação atômica com .bak), digitação no terminal
// pela mesma ponte da colagem e a API /api/msgqueue.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func msgQueuePath() string { return filepath.Join(dataDir(), "message-queue.json") }

func mqSessionOf(pane int) string {
	var best agentRecord
	for _, r := range agentRecordsFor(agentSessionsDir(), settings.hostID()) {
		if r.Pane == pane && r.Ended == 0 && r.At >= best.At {
			best = r
		}
	}
	return best.SessionID
}

var mqCommandRe = regexp.MustCompile(`^/[A-Za-z][\w:.-]*$`)

// mqOneWordCommand: "/compact", sem argumento. "/tmp/x" e frases são texto comum.
func mqOneWordCommand(text string) bool { return mqCommandRe.MatchString(strings.TrimSpace(text)) }

func newHubMsgQueue(h *hub) *mqCoord {
	return newMQCoord(mqDeps{
		now: time.Now,
		save: func(b []byte) error {
			return writeDurableWithBackup(msgQueuePath(), b)
		},
		load: func() ([]byte, bool) {
			p := msgQueuePath()
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, false
			}
			if !json.Valid(stripBOM(b)) {
				if bak, ok := recoverFromBackup(p, errors.New("ilegível"), json.Valid); ok {
					return bak, true
				}
				return nil, false
			}
			return stripBOM(b), true
		},
		send: func(pane int, text string) error {
			if h.bridge == nil {
				return errBridgeDown
			}
			// colagem (bracketed paste) e, um instante depois, Enter: como o "Falar" e a ponte;
			// comando de uma palavra vai como teclas, como na lista "/" do celular
			op := "paste"
			if mqOneWordCommand(text) {
				op = "send"
			}
			if err := h.bridge.write(map[string]any{"op": op, "pane_id": pane, "data": text}); err != nil {
				return err
			}
			go func() {
				time.Sleep(300 * time.Millisecond)
				_ = h.bridge.write(map[string]any{"op": "send", "pane_id": pane, "data": "\r"})
			}()
			return nil
		},
		sessionOf: mqSessionOf,
		logf:      func(format string, args ...any) { eventsLog.note("studio", format, args...) },
		newID: func() string {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			return hex.EncodeToString(b)
		},
	})
}

type mqAPIView struct {
	Enabled bool              `json:"enabled"`
	Views   map[string]mqView `json:"views"`
}

func mqAPIViewOf(c *mqCoord) mqAPIView {
	out := mqAPIView{Enabled: c.Enabled(), Views: map[string]mqView{}}
	for p, v := range c.Views() {
		out.Views[strconv.Itoa(p)] = v
	}
	return out
}

// serveMsgQueue:
//
//	GET  /api/msgqueue                  -> {enabled, views}
//	POST /api/msgqueue/report  {panes}  -> idem (a janela repete a cada ~1,5 s)
//	POST /api/msgqueue/enabled {enabled}
//	POST /api/msgqueue/add     {pane,text} | /edit {pane,id,text} | /delete {pane,id}
//	POST /api/msgqueue/move    {pane,id,dir} | /pause {pane,paused} | /send-now {pane,id}
func (s *server) serveMsgQueue(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A fila de mensagens só existe no Studio deste computador."})
		return
	}
	h := s.hub
	if h == nil || h.msgq == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "esta janela não supervisiona o host"})
		return
	}
	c := h.msgq
	path := strings.TrimPrefix(r.URL.Path, "/api/msgqueue")
	if path == "" || path == "/" {
		writeJSON(w, http.StatusOK, mqAPIViewOf(c))
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if h.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		Panes   []mqPaneReport `json:"panes"`
		Pane    int            `json:"pane"`
		ID      string         `json:"id"`
		Text    string         `json:"text"`
		Dir     int            `json:"dir"`
		Paused  bool           `json:"paused"`
		Enabled bool           `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	var err error
	switch path {
	case "/report":
		c.Report(body.Panes)
	case "/enabled":
		c.SetEnabled(body.Enabled)
	case "/add":
		_, err = c.Add(body.Pane, body.Text)
	case "/edit":
		_, err = c.Edit(body.Pane, body.ID, body.Text)
	case "/delete":
		_, err = c.Delete(body.Pane, body.ID)
	case "/move":
		_, err = c.Move(body.Pane, body.ID, body.Dir)
	case "/pause":
		err = c.SetPaused(body.Pane, body.Paused)
	case "/send-now":
		err = c.SendNow(body.Pane, body.ID)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, mqAPIViewOf(c))
}
