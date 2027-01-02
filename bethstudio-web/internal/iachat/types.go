package iachat

import (
	"net/http"
	"regexp"
	"strings"
)

const (
	APIVersion = 1
	// ConsentVersion é a do texto comum. O provedor com avisos próprios tem a dele (Provider.Consent).
	ConsentVersion = 1
	// MaxOutput: teto de tokens por resposta (o raciocínio do modelo conta aqui e é cobrado).
	MaxOutput = 16_000
	// MaxText: uma mensagem; MaxHistory: a conversa inteira que vai a cada envio (bytes).
	MaxText    = 100_000
	MaxHistory = 400_000
	maxActive  = 2
	maxTitle   = 80

	DefaultLimitUSD = 5
)

// Situação de uma resposta, gravada em disco antes de cada passo.
const (
	StAccepted    = "aceita"
	StCalling     = "chamando"
	StReceiving   = "recebendo"
	StDone        = "pronta"
	StStopped     = "parada"
	StFailed      = "falhou"
	StInterrupted = "interrompida"
)

func running(st string) bool { return st == StAccepted || st == StCalling || st == StReceiving }

// Error: recusa com o código que o app entende. Data vai junto no JSON.
type Error struct {
	Status int
	Code   string
	Msg    string
	Data   map[string]any
}

func (e *Error) Error() string { return e.Msg }

func fail(status int, code, msg string) *Error { return &Error{Status: status, Code: code, Msg: msg} }

var (
	idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

	errNotFound = fail(http.StatusNotFound, "nao_encontrada", "Esta conversa não está no PC.")
	errDeleted  = fail(http.StatusGone, "apagada", "Esta conversa foi apagada.")
	errDisk     = fail(http.StatusInsufficientStorage, "disco", "O PC não conseguiu gravar. Nada foi enviado ao provedor.")
)

type Message struct {
	ID   string `json:"id"`
	Role string `json:"papel"` // "pessoa" | "modelo"
	Text string `json:"texto"`
	At   int64  `json:"em"` // ms, relógio do PC

	// só em "modelo"
	ReplyTo  string `json:"responde,omitempty"`
	Provider string `json:"provedor,omitempty"`
	Model    string `json:"modelo,omitempty"`
	State    string `json:"estado,omitempty"`
	// Note: por que uma resposta pronta está incompleta ("tamanho", "recusa", "contexto")
	Note string `json:"nota,omitempty"`
	Code string `json:"codigo,omitempty"`
	Err  string `json:"erro,omitempty"`
	// Maybe: o provedor pode ter cobrado e não disse quanto
	Maybe    bool    `json:"pode_ter_cobrado,omitempty"`
	In       int     `json:"tokens_entrada,omitempty"`
	Out      int     `json:"tokens_saida,omitempty"`
	CostUSD  float64 `json:"custo_usd,omitempty"`
	Estimate bool    `json:"custo_estimado,omitempty"`
	// Quota: gastou a cota ou o saldo da pessoa no programa dela; não entra no limite em dólares
	Quota bool `json:"cota,omitempty"`
	// Replaced: trocada por "Gerar de novo"; continua guardada e não vai mais ao provedor
	Replaced bool `json:"substituida,omitempty"`

	// Req: o id do envio que pediu esta resposta; o app acha por ele o envio que ficou sem confirmação
	Req string `json:"envio,omitempty"`
	Sum string `json:"soma,omitempty"` // só no arquivo
}

type Conversation struct {
	ID       string    `json:"id"`
	Title    string    `json:"titulo"`
	Created  int64     `json:"criada"`
	Updated  int64     `json:"atualizada"`
	Rev      int       `json:"revisao"`
	Provider string    `json:"provedor"`
	Model    string    `json:"modelo"`
	Messages []Message `json:"mensagens"`
}

// Summary: uma linha da lista.
type Summary struct {
	ID       string `json:"id"`
	Title    string `json:"titulo"`
	Snippet  string `json:"trecho"`
	Updated  int64  `json:"atualizada"`
	Rev      int    `json:"revisao"`
	Provider string `json:"provedor"`
	Model    string `json:"modelo"`
	Running  bool   `json:"respondendo"`
}

func (c *Conversation) summary() Summary {
	s := Summary{ID: c.ID, Title: c.Title, Updated: c.Updated, Rev: c.Rev, Provider: c.Provider, Model: c.Model}
	for i := len(c.Messages) - 1; i >= 0; i-- {
		m := &c.Messages[i]
		if !m.Replaced && strings.TrimSpace(m.Text) != "" {
			s.Snippet = oneLine(m.Text, 120)
			break
		}
	}
	return s
}

func oneLine(s string, n int) string {
	if len(s) > n*8 { // não varre uma resposta enorme para mostrar o começo
		s = strings.ToValidUTF8(s[:n*8], "")
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}

func (c *Conversation) find(id string) *Message {
	for i := range c.Messages {
		if c.Messages[i].ID == id {
			return &c.Messages[i]
		}
	}
	return nil
}

func (c *Conversation) byReq(req string) *Message {
	for i := range c.Messages {
		if c.Messages[i].Req == req {
			return &c.Messages[i]
		}
	}
	return nil
}

// turn: o que vai ao provedor.
type turn struct {
	user bool
	text string
}

// history: as mensagens que valem, sem respostas trocadas nem vazias. Termina na última da pessoa.
func (c *Conversation) history() []turn {
	var out []turn
	for _, m := range c.Messages {
		if m.Replaced || strings.TrimSpace(m.Text) == "" {
			continue
		}
		out = append(out, turn{user: m.Role == "pessoa", text: m.Text})
	}
	return out
}

func histBytes(h []turn) (n int) {
	for _, t := range h {
		n += len(t.text)
	}
	return n
}

// Event: um pedaço numerado da resposta. Type: "texto", "fim" (Msg tem a resposta final, com o texto), "uso" (o que
// está sendo usado), "pedido" (permissão) ou "respondido". Um app anterior soma `texto` de qualquer tipo: os novos não
// podem usar esse campo.
type Event struct {
	N    int      `json:"n"`
	Type string   `json:"tipo"`
	Text string   `json:"texto,omitempty"`
	Msg  *Message `json:"resposta,omitempty"`

	Using string `json:"uso,omitempty"`
	Ask   *Ask   `json:"pedido,omitempty"`
}

// Poll: resposta da busca com espera. Restart: a numeração não vale mais (o PC reiniciou, ou já faz
// tempo que acabou): o app troca o que tem por Msg.
type Poll struct {
	Events  []Event  `json:"eventos"`
	Last    int      `json:"ultimo"`
	End     bool     `json:"fim"`
	State   string   `json:"estado"`
	Restart bool     `json:"reinicio,omitempty"`
	Msg     *Message `json:"resposta,omitempty"`
}
