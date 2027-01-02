package iachat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Ferramentas nas conversas pelo programa oficial: web e os servidores MCP da pessoa. As regras que ela já tem no PC
// valem; o que o programa pediria para confirmar vira um pedido de Permitir/Negar no celular. Nome, argumento e
// resultado de ferramenta não vão para log nem para o arquivo da conversa.

// Ask: um pedido de permissão. Detail tem os argumentos inteiros: a pessoa tem de ver o que autoriza.
type Ask struct {
	ID     string `json:"id"`
	Server string `json:"servidor,omitempty"`
	Tool   string `json:"ferramenta"`
	Detail string `json:"detalhe,omitempty"`
	// Session: a pessoa pode permitir até a conversa fechar. Não vale para o que ela mandou perguntar no PC.
	Session bool `json:"sessao,omitempty"`

	key string // a ferramenta exata, com o servidor; Server e Tool podem estar cortados
}

// decision: o que a pessoa escolheu. why: o que dizer ao modelo quando não pode.
type decision struct {
	ok, session bool
	why         string
}

// maxDetail: acima disto o pedido é negado, e não mostrado pela metade.
const maxDetail = 60_000

// sink: para onde vai o que acontece durante uma resposta.
type sink struct {
	text  func(string)
	using func(string) // "Pesquisando na web…"; "" = acabou
	// decide espera a pessoa.
	decide func(ctx context.Context, a Ask) decision
	// ask é o que os programas chamam: não pergunta de novo o que já foi permitido nesta conversa (pool.ask).
	ask func(ctx context.Context, a Ask) (ok bool, why string)
}

const (
	usingWeb  = "Pesquisando na web…"
	usingPage = "Lendo uma página da web…"
)

func usingServer(s string) string { return "Usando " + oneLine(clean(s), 40) + "…" }

// clean tira o que poderia disfarçar o texto de um pedido: controles e troca de direção da escrita.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return '\uFFFD'
		}
		return r
	}, s)
}

// detail: os argumentos em linhas "nome: valor".
func detail(raw json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return clean(strings.TrimSpace(string(raw)))
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := string(m[k])
		var s string
		if json.Unmarshal(m[k], &s) == nil {
			v = s
		} else {
			var out bytes.Buffer
			if json.Indent(&out, m[k], "", "  ") == nil {
				v = out.String()
			}
		}
		b.WriteString(k + ": " + v + "\n")
	}
	return clean(strings.TrimRight(b.String(), "\n"))
}

// waiting: um pedido na tela.
type waiting struct {
	ask     Ask
	answer  chan bool // com folga de 1: só a primeira resposta vale
	done    bool
	by, ok  bool // by: foi a pessoa, e não o prazo
	session bool
}

const (
	whyOldApp  = "O aplicativo desta pessoa é antigo e não mostra pedidos de permissão. Nada foi feito. Diga a ela para atualizar o aplicativo Beth Studio."
	whyNo      = "A pessoa negou. Nada foi feito. Não tente de novo nem por outro caminho; pergunte o que ela prefere."
	whySilent  = "A pessoa não respondeu ao pedido de permissão, e nada foi feito. Não tente de novo; diga a ela o que faltou autorizar."
	whyTooBig  = "O pedido é grande demais para a pessoa conferir no celular. Nada foi feito. Divida em partes menores."
	whyUnknown = "Esta ferramenta não está disponível nesta conversa. Nada foi feito."
)

// push acrescenta um evento, depois do texto que já chegou. Com a trava.
func (j *job) push(ev Event) {
	j.flush()
	ev.N = len(j.events) + 1
	j.events = append(j.events, ev)
	j.wake()
}

func (e *Engine) onUsing(j *job, s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if j.using == s || !j.ended.IsZero() {
		return
	}
	j.using = s
	j.push(Event{Type: "uso", Using: s})
}

// onAsk mostra o pedido e espera. O prazo recomeça quando a pessoa responde a outro pedido desta resposta.
func (e *Engine) onAsk(ctx context.Context, j *job, a Ask) decision {
	if len(a.Detail) > maxDetail {
		return decision{why: whyTooBig}
	}
	e.mu.Lock()
	if !j.canAsk {
		e.mu.Unlock()
		return decision{why: whyOldApp}
	}
	a.ID = randHex(8)
	a.Server, a.Tool = oneLine(clean(a.Server), 80), oneLine(clean(a.Tool), 120)
	w := &waiting{ask: a, answer: make(chan bool, 1)}
	if j.asks == nil {
		j.asks = map[string]*waiting{}
	}
	j.asks[a.ID] = w
	j.push(Event{Type: "pedido", Ask: &a})
	start := time.Now()
	e.mu.Unlock()

	ok, why := false, whySilent
	for left := e.d.AskWait; left > 0; {
		t := time.NewTimer(left)
		select {
		case ok = <-w.answer:
			left = 0
			if why = ""; !ok {
				why = whyNo
			}
		case <-ctx.Done():
			left = 0
		case <-t.C:
			e.mu.Lock()
			last := start
			if j.answered.After(last) {
				last = j.answered
			}
			left = e.d.AskWait - time.Since(last)
			e.mu.Unlock()
		}
		t.Stop()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !w.done { // venceu, ou a resposta parou
		w.done = true
	} else if w.ok && !ok && ctx.Err() == nil { // respondeu no último instante
		ok, why = true, ""
	}
	if j.ended.IsZero() {
		j.push(Event{Type: "respondido", Ask: &Ask{ID: a.ID}})
	}
	return decision{ok: ok, session: ok && w.session, why: why}
}

// Answer: a escolha da pessoa. Repetir a mesma vale; mudar depois, não. session: vale para esta ferramenta até a
// conversa fechar no PC.
func (e *Engine) Answer(reply, ask string, ok, session bool) *Error {
	e.mu.Lock()
	defer e.mu.Unlock()
	j := e.jobs[reply]
	if j == nil || j.asks[ask] == nil {
		return fail(http.StatusNotFound, "pedido_vencido", "Este pedido não está mais aberto.")
	}
	w := j.asks[ask]
	if w.done {
		if w.answeredAs(ok) {
			return nil
		}
		return fail(http.StatusConflict, "pedido_vencido", "Este pedido já foi encerrado.")
	}
	session = session && ok && w.ask.Session
	for _, x := range j.asks { // o mesmo pedido repetido na fila sai junto
		if x == w || (session && !x.done && x.ask.Session && x.ask.key == w.ask.key) {
			x.done, x.by, x.ok, x.session = true, true, ok, session
			x.answer <- ok
			x.ask.Detail = ""
		}
	}
	j.answered = time.Now()
	return nil
}

// answeredAs: já respondido assim (o celular repetiu porque a confirmação se perdeu).
func (w *waiting) answeredAs(ok bool) bool { return w.by && w.ok == ok }

// PonteEnv: a identidade da conversa para o servidor MCP da ponte de agentes.
const PonteEnv = "BETHSTUDIO_PONTE_CONVERSA"

// progKids: os descendentes de pid numa lista "pid ppid" do ps.
func progKids(ps string, pid int) (out []int) {
	kids := map[int][]int{}
	for _, l := range strings.Split(ps, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		a, err1 := strconv.Atoi(f[0])
		b, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil && a != b {
			kids[b] = append(kids[b], a)
		}
	}
	for next := kids[pid]; len(next) > 0; next = next[1:] {
		out = append(out, next[0])
		next = append(next, kids[next[0]]...)
	}
	return out
}
