package main

// claude_questions_api.go — "Perguntas do Claude em painel" (opcional, desligada por padrão):
// as perguntas da última resposta do Claude no terminal, para o painel do Studio e a lista
// do celular. Fonte: o transcrito .jsonl da sessão do terminal (o mesmo do chat nativo),
// nunca a tela.
//
// Custo: com a opção desligada, nada é lido. Ligada, cada consulta faz um stat no arquivo;
// a cauda (até cqTailBytes) só é lida quando o arquivo mudou E está parado há cqSettle
// (o Claude parou de escrever: fim do turno ou ferramenta demorada). O resultado fica
// guardado pelo tamanho+data do arquivo.
//
// API:
//
//	POST /api/chat/questions {pane}        -> chatQuestions
//	POST /api/chat/questions-enabled {on}  -> chatState (só no Studio do PC)
//	POST /api/phone/chat/questions {pane}  -> chatQuestions (celular autenticado)
//
// Conteúdo nunca vai para log.

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	cqTailBytes   = 512 << 10
	cqTailBytesXL = 2 << 20 // a última resposta não coube na primeira leitura
	cqSettle      = 1500 * time.Millisecond
	cqPathRetry   = 5 * time.Second
	cqCacheMax    = 32
	cqCacheIdle   = 2 * time.Minute
	cqStOff       = "desligada"
)

// chatQuestions: o que o painel mostra para um terminal.
type chatQuestions struct {
	State   string           `json:"state"`
	Session string           `json:"session,omitempty"`
	ID      string           `json:"id,omitempty"`    // mensagem do assistente de onde vieram
	Phase   string           `json:"phase,omitempty"` // busy | ready | ""
	Asking  bool             `json:"asking,omitempty"`
	Items   []claudeQuestion `json:"items"`
}

type cqEntry struct {
	mu      sync.Mutex
	session string
	path    string
	state   string
	lastTry time.Time
	used    time.Time
	size    int64
	mod     time.Time
	res     chatQuestions
}

func (c *chatCoord) QuestionsEnabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.prefs.Questions
}

func (c *chatCoord) SetQuestions(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prefs.Questions = on
	if !on {
		c.cq = nil
	}
	return c.saveLocked()
}

// Questions: as perguntas da última resposta do Claude neste terminal.
func (c *chatCoord) Questions(pane int) chatQuestions {
	if !c.QuestionsEnabled() {
		return chatQuestions{State: cqStOff, Items: []claudeQuestion{}}
	}
	now := c.deps.now()
	rec, ok := c.recordFor(pane, c.deps.records(), now)
	if !ok || !rec.isClaude() {
		return chatQuestions{State: chatStNoSession, Items: []claudeQuestion{}}
	}
	c.mu.Lock()
	if c.cq == nil {
		c.cq = map[int]*cqEntry{}
	}
	for p, e := range c.cq {
		if now.Sub(e.used) > cqCacheIdle {
			delete(c.cq, p)
		}
	}
	e := c.cq[pane]
	if e == nil || e.session != rec.SessionID {
		if len(c.cq) >= cqCacheMax {
			c.cq = map[int]*cqEntry{}
		}
		e = &cqEntry{session: rec.SessionID}
		c.cq[pane] = e
	}
	e.used = now
	c.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.path == "" {
		if !e.lastTry.IsZero() && now.Sub(e.lastTry) < cqPathRetry {
			return chatQuestions{State: e.state, Session: rec.SessionID, Items: []claudeQuestion{}}
		}
		e.lastTry = now
		path, st := chatResolvePath(rec, c.deps.paths)
		e.state = st
		if st != chatStOK {
			return chatQuestions{State: st, Session: rec.SessionID, Items: []claudeQuestion{}}
		}
		e.path = path
	}
	st, err := os.Stat(e.path)
	if err != nil {
		e.path, e.state = "", chatStNoFile
		return chatQuestions{State: chatStNoFile, Session: rec.SessionID, Items: []claudeQuestion{}}
	}
	if st.Size() == e.size && st.ModTime().Equal(e.mod) && e.res.State != "" {
		return e.res
	}
	if now.Sub(st.ModTime()) < cqSettle {
		// o Claude ainda está escrevendo: nada de perguntas enquanto o turno anda
		return chatQuestions{State: chatStOK, Session: rec.SessionID, Phase: "busy", Items: []claudeQuestion{}}
	}
	res, err := cqRead(e.path, st.Size())
	if err != nil {
		c.deps.logf("CHAT perguntas pane=%d tipo=leitura", pane)
		return chatQuestions{State: chatStError, Session: rec.SessionID, Items: []claudeQuestion{}}
	}
	res.Session = rec.SessionID
	e.size, e.mod, e.res = st.Size(), st.ModTime(), res
	return res
}

// cqRead: lê a cauda do transcrito e tira as perguntas da última resposta.
func cqRead(path string, size int64) (chatQuestions, error) {
	f, err := os.Open(path)
	if err != nil {
		return chatQuestions{}, err
	}
	defer f.Close()
	var res chatQuestions
	for _, max := range []int64{cqTailBytes, cqTailBytesXL} {
		s := tailMax(0, size-max)
		data, err := readRange(f, s, size)
		if err != nil {
			return chatQuestions{}, err
		}
		if s > 0 {
			if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
				data, s = data[nl+1:], s+int64(nl)+1
			} else {
				data = nil
			}
		}
		var recs []claudeRec
		off := s
		for _, line := range bytes.Split(data, []byte("\n")) {
			if r, st := decodeClaudeLine(line, off); st == decOK {
				recs = append(recs, r)
			}
			off += int64(len(line)) + 1
		}
		items, phase := chatBuild(recs, chatBuildOpts{})
		var found bool
		res, found = cqFromItems(items, phase)
		if found || s == 0 {
			break
		}
	}
	return res, nil
}

// cqFromItems: as perguntas, se o turno terminou numa resposta do assistente com texto.
// found=false: a cauda lida não tinha nenhuma resposta do assistente (ler mais).
func cqFromItems(items []chatItem, phase string) (chatQuestions, bool) {
	res := chatQuestions{State: chatStOK, Phase: phase, Items: []claudeQuestion{}}
	last := -1
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind != "separator" {
			last = i
			break
		}
	}
	if last < 0 {
		return res, false
	}
	it := items[last]
	if it.Kind != "assistant" {
		return res, true // a pessoa já escreveu depois da última resposta
	}
	for _, b := range it.Blocks {
		if b.Kind == "tool" && b.Tool == "AskUserQuestion" && !b.HasRes {
			res.Asking = true // menu nativo na tela: o celular já mostra como botões
			return res, true
		}
	}
	res.ID = it.ID
	if phase != "ready" || !it.Done {
		return res, true
	}
	var parts []string
	for _, b := range it.Blocks {
		if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	if qs := claudeQuestions(strings.Join(parts, "\n\n")); len(qs) > 0 {
		res.Items = qs
	}
	return res, true
}
