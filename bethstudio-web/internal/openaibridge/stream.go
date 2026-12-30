package openaibridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
)

// ErrCut: a conexão acabou sem o evento final. O Claude precisa ver uma conexão caída, e não um fim
// normal: quem chama derruba a dele.
var ErrCut = errors.New("the provider closed the stream before the end")

const (
	maxEvent = 64 << 20 // um evento maior que isto é defeito do servidor
	keepBuf  = 256 << 10
)

// skipped: eventos que repetem o que já veio, ou que não interessam. Os dados deles nem são guardados.
var skipped = map[string]bool{
	"response.created": true, "response.in_progress": true, "response.queued": true,
	"response.content_part.added": true, "response.content_part.done": true, "response.output_text.done": true,
	"response.refusal.done": true, "response.function_call_arguments.done": true, "response.output_text.annotation.added": true,
	"response.reasoning_summary_part.added": true, "response.reasoning_summary_part.done": true,
	"response.reasoning_summary_text.done": true, "response.reasoning_text.done": true,
}

// Stream traduz os eventos à medida que chegam. Não serve para uso simultâneo: Feed, Ping e Close
// têm de ser chamados pela mesma goroutine, ou com uma trava.
type Stream struct {
	r *Request
	m *machine

	line []byte // a linha ainda incompleta
	data []byte // o data: do evento atual
	skip bool   // o evento atual não interessa
	long bool

	out     []byte
	began   bool // message_start já saiu
	index   int
	over    bool
	err     *Error
	finish  string // Chat: o finish_reason, que vem antes do uso
	pending bool   // Chat: há finish, falta o fim
}

// NewStream começa a tradução de uma resposta aos pedaços.
func (r *Request) NewStream() *Stream {
	s := &Stream{r: r}
	s.m = newMachine(r, s)
	return s
}

// Feed recebe bytes do provedor, cortados em qualquer ponto, e devolve os eventos prontos para o
// Claude (nil = nada ainda). O resultado vale até a próxima chamada.
func (s *Stream) Feed(p []byte) []byte {
	s.out = s.out[:0]
	for len(p) > 0 && !s.over {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			s.keep(p)
			break
		}
		l := p[:i]
		if len(s.line) > 0 || s.long {
			s.keep(l)
			l = s.line
		}
		p = p[i+1:]
		if s.long {
			s.fail(&Error{Kind: KindServer, Status: 502, Type: "api_error", Message: "the provider sent an event that is too large"})
			break
		}
		s.take(bytes.TrimSuffix(l, []byte("\r")))
		if s.line = s.line[:0]; cap(s.line) > keepBuf {
			s.line = nil
		}
	}
	return s.result()
}

func (s *Stream) result() []byte {
	if len(s.out) == 0 {
		return nil
	}
	return s.out
}

func (s *Stream) keep(p []byte) {
	if s.skip && bytes.HasPrefix(s.line, []byte("data:")) {
		return // o resto de um data: que não interessa
	}
	if len(s.line)+len(p) > maxEvent {
		s.long = true
		return
	}
	s.line = append(s.line, p...)
}

func (s *Stream) take(l []byte) {
	if len(l) == 0 {
		if len(s.data) > 0 && !s.skip {
			s.dispatch(s.data)
		}
		if s.data, s.skip = s.data[:0], false; cap(s.data) > keepBuf {
			s.data = nil
		}
		return
	}
	if v, ok := field(l, "event:"); ok {
		if len(s.data) > 0 && !s.skip { // faltou a linha em branco
			s.dispatch(s.data)
			s.data = s.data[:0]
		}
		s.skip = skipped[string(v)]
		return
	}
	v, ok := field(l, "data:")
	if !ok || s.skip {
		return
	}
	if len(s.data) > 0 {
		// há servidor que não separa os eventos com linha em branco
		if json.Valid(s.data) {
			s.dispatch(s.data)
			s.data = s.data[:0]
		} else {
			s.data = append(s.data, '\n')
		}
	}
	if len(s.data)+len(v) > maxEvent {
		s.fail(&Error{Kind: KindServer, Status: 502, Type: "api_error", Message: "the provider sent an event that is too large"})
		return
	}
	s.data = append(s.data, v...)
}

func field(l []byte, name string) ([]byte, bool) {
	v, ok := bytes.CutPrefix(l, []byte(name))
	return bytes.TrimPrefix(v, []byte(" ")), ok
}

func (s *Stream) dispatch(d []byte) {
	if s.over {
		return
	}
	d = bytes.TrimSpace(d)
	if len(d) == 0 {
		return
	}
	if string(d) == "[DONE]" {
		s.chatEnd()
		return
	}
	unreadable := &Error{Kind: KindServer, Status: 502, Type: "api_error", Message: "the provider sent an event that cannot be read"}
	if s.r.o.API == Chat {
		var c chatChunk
		if json.Unmarshal(d, &c) != nil {
			s.fail(unreadable)
			return
		}
		if len(c.Error) > 0 && string(c.Error) != "null" {
			s.fail(classify(0, nil, readError(d)))
			return
		}
		if len(c.Choices) == 0 && c.Usage == nil { // há servidor que manda o erro solto, sem "error"
			if x := readError(d); x.Message != "" {
				s.fail(classify(0, nil, x))
				return
			}
		}
		f := s.m.chat(&c)
		if s.m.bad != nil {
			s.fail(s.m.bad)
		} else if f != "" {
			if _, bad := chatReason(f); bad != nil {
				s.fail(bad)
				return
			}
			s.finish, s.pending = f, true
		}
		return
	}
	var e outEvent
	if json.Unmarshal(d, &e) != nil {
		s.fail(unreadable)
		return
	}
	if e.Type == "error" || e.Type == "" {
		if x := readError(d); e.Type == "error" || x.Message != "" {
			s.fail(classify(0, nil, x))
		}
		return
	}
	if skipped[e.Type] {
		return
	}
	over, bad := s.m.event(&e)
	if bad == nil {
		bad = s.m.bad
	}
	switch {
	case bad != nil:
		s.fail(bad)
	case over:
		s.end()
	}
}

// chatEnd: no Chat o consumo vem depois do finish_reason, e o fim é o [DONE] ou o fim da conexão.
func (s *Stream) chatEnd() {
	if s.over || !s.pending {
		return
	}
	reason, _ := chatReason(s.finish) // o motivo que é erro já parou em dispatch
	if bad := s.m.end(reason); bad != nil {
		s.fail(bad)
		return
	}
	s.end()
}

func (s *Stream) end() {
	s.begin()
	s.out = append(s.out, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{"...)
	s.out = s.m.final(s.out)
	s.out = append(s.out, `},"usage":`...)
	s.out = s.m.usage.json(s.out)
	s.out = append(s.out, "}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"...)
	s.over = true
}

func (s *Stream) fail(e *Error) {
	if s.over {
		return
	}
	s.err, s.over = e, true
	s.out = append(s.out, "event: error\ndata: "...)
	s.out = append(s.out, e.Body()...)
	s.out = append(s.out, "\n\n"...)
}

// Ping devolve um evento ping, para o Claude não desistir numa pausa longa. A OpenAI não manda um:
// quem chama usa um relógio (15 s sem nada entregue é bastante). Se a resposta ainda não começou, o
// message_start sai antes, e a partir daí um erro do provedor já não permite trocar por outro.
func (s *Stream) Ping() []byte {
	s.out = s.out[:0]
	if !s.over {
		s.begin()
		s.out = append(s.out, "event: ping\ndata: {\"type\":\"ping\"}\n\n"...)
	}
	return s.result()
}

// FeedWhole recebe uma resposta inteira (Whole) no lugar do SSE pedido e devolve todos os eventos.
func (s *Stream) FeedWhole(body []byte) []byte {
	s.out = s.out[:0]
	if !s.over {
		if bad := s.r.whole(s.m, body); bad != nil {
			s.fail(bad)
		} else {
			s.end()
		}
	}
	return s.result()
}

// Close diz que o provedor fechou a conexão. ErrCut = faltou o fim.
func (s *Stream) Close() ([]byte, error) {
	s.out = s.out[:0]
	if !s.over && !s.long {
		if len(s.line) > 0 {
			s.take(bytes.TrimSuffix(s.line, []byte("\r")))
			s.line = nil
		}
		if len(s.data) > 0 && !s.skip && json.Valid(s.data) || string(bytes.TrimSpace(s.data)) == "[DONE]" {
			s.dispatch(s.data)
		}
		s.data = nil
		s.chatEnd() // alguns servidores não mandam [DONE]
	}
	if !s.over {
		return s.result(), ErrCut
	}
	return s.result(), nil
}

// Done: a resposta acabou, bem ou com erro. O que ainda vier do provedor é ignorado.
func (s *Stream) Done() bool { return s.over }

// Err é o erro que o provedor mandou no meio do stream (já entregue como evento error).
func (s *Stream) Err() *Error { return s.err }

// Usage é o consumo, completo depois de Done.
func (s *Stream) Usage() Usage { return s.m.usage }

// Removed conta os itens de raciocínio que a OpenAI diz ter ignorado neste pedido.
func (s *Stream) Removed() int { return s.m.removed }

// --- sink -------------------------------------------------------------------------------

// begin espera o primeiro conteúdo: assim um erro que venha antes dele é o primeiro evento, e o
// Router ainda pode mandar o pedido a outro provedor.
func (s *Stream) begin() {
	if s.began {
		return
	}
	s.began = true
	s.out = append(s.out, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_"...)
	s.out = append(s.out, randomHex(12)...)
	s.out = append(s.out, `","type":"message","role":"assistant","model":`...)
	s.out = appendString(s.out, s.r.echo)
	s.out = append(s.out, `,"content":[],"stop_reason":null,"stop_sequence":null,"usage":`...)
	s.out = Usage{}.json(s.out)
	s.out = append(s.out, "}}\n\n"...)
}

func (s *Stream) blockEvent(name string) {
	s.out = append(s.out, "event: "...)
	s.out = append(s.out, name...)
	s.out = append(s.out, "\ndata: {\"type\":\""...)
	s.out = append(s.out, name...)
	s.out = append(s.out, `","index":`...)
	s.out = strconv.AppendInt(s.out, int64(s.index), 10)
}

func (s *Stream) start(k blockKind, id, name string) {
	s.begin()
	s.blockEvent("content_block_start")
	switch k {
	case textBlock:
		s.out = append(s.out, `,"content_block":{"type":"text","text":""}`...)
	case thinkBlock:
		s.out = append(s.out, `,"content_block":{"type":"thinking","thinking":"","signature":""}`...)
	case toolBlock:
		s.out = append(s.out, `,"content_block":{"type":"tool_use","id":`...)
		s.out = appendString(s.out, id)
		s.out = append(s.out, `,"name":`...)
		s.out = appendString(s.out, name)
		s.out = append(s.out, `,"input":{}}`...)
	}
	s.out = append(s.out, "}\n\n"...)
}

func (s *Stream) delta(head, v string) {
	s.blockEvent("content_block_delta")
	s.out = append(s.out, `,"delta":{"type":`...)
	s.out = append(s.out, head...)
	s.out = appendString(s.out, v)
	s.out = append(s.out, "}}\n\n"...)
}

func (s *Stream) text(k blockKind, v string) {
	s.delta([...]string{`"text_delta","text":`, `"thinking_delta","thinking":`, `"input_json_delta","partial_json":`}[k], v)
}

func (s *Stream) sign(sig string) {
	s.delta(`"signature_delta","signature":`, sig)
}

func (s *Stream) stop() {
	s.blockEvent("content_block_stop")
	s.out = append(s.out, "}\n\n"...)
	s.index++
}
