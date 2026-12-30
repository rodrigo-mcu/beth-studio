package main

// claude_router_fit.go — a conversa que não cabe mais no provedor. Em vez de mandar vários MB para
// receber uma recusa, o Router responde na hora o erro que o provedor daria, no formato que faz o Claude
// Code resumir a conversa sozinho (https://code.claude.com/docs/en/errors.md, "Prompt is too long").
//
// Só trava com certeza razoável, e na dúvida o provedor decide:
//   - o limite é o que ele informou numa recusa, ou o contexto do cadastro;
//   - o tamanho é o que ele mediu na última resposta desta conversa, mais o que o texto cresceu, contado
//     por baixo;
//   - se a conversa volta sem encolher depois de uma trava, o pedido passa.
//
// O último tamanho fica só na memória do processo; no disco, só o limite informado. Nada do conteúdo.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Os valores da opção. Vazio = o padrão, compactar.
const (
	rtrFitCompact = "compactar"
	rtrFitOff     = "desligado"

	rtrLimitAge = 7 * 24 * time.Hour // um limite informado vale isto; depois, o do cadastro
	rtrMaxFits  = 1000
	rtrFitSmall = 1 << 20 // um corpo até aqui é medido sempre; maior, só perto do limite
)

func (c *rtrCfg) fit() string {
	if c.Fit == rtrFitOff {
		return rtrFitOff
	}
	return rtrFitCompact
}

// --- o limite -------------------------------------------------------------------------------

// rtrLimit: o tamanho máximo que um provedor informou para um modelo.
type rtrLimit struct {
	Max  int64  `json:"max"`
	At   int64  `json:"at"`
	Mark string `json:"mark"` // muda com o endereço ou a chave (markOf)
}

var rtrLimitRe = regexp.MustCompile(`(?i)prompt is too long:?\s*(\d[\d.,]*) tokens?\s*>\s*(\d[\d.,]*)`)

// rtrLimitOf lê "prompt is too long: 1202415 tokens > 1048447 maximum". Outras frases somam a resposta
// ao pedido, e o número delas não serve.
func rtrLimitOf(text string) int64 {
	m := rtrLimitRe.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	num := func(s string) int64 {
		n, _ := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(s), 10, 64)
		return n
	}
	n, most := num(m[1]), num(m[2])
	if n <= most || most < 1000 || most > 20_000_000 {
		return 0
	}
	return most
}

// limit: o tamanho máximo de um pedido a este provedor; 0 = não se sabe.
func (m *rtrMem) limit(s *rtrSnap, t rtrTarget) int64 {
	m.mu.Lock()
	m.sync()
	l, ok := m.d.Limits[t.key()]
	now := m.now().UnixMilli()
	m.mu.Unlock()
	if ok && l.Mark == s.markOf(t.P) && now-l.At < rtrLimitAge.Milliseconds() {
		return l.Max
	}
	for _, n := range t.P.names() {
		if rtrSame(n, t.Model) {
			return int64(t.P.Context)
		}
	}
	if x := s.cfg.model(t.Logical); x != nil {
		return int64(x.Context)
	}
	return 0
}

// setLimit guarda o limite informado; 0 apaga (o provedor aceitou mais do que ele).
func (m *rtrMem) setLimit(s *rtrSnap, t rtrTarget, most int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sync()
	was, has := m.d.Limits[t.key()]
	if most == 0 {
		if has {
			delete(m.d.Limits, t.key())
			m.save()
		}
		return
	}
	now := m.now().UnixMilli()
	l := rtrLimit{Max: most, At: now, Mark: s.markOf(t.P)}
	if has && was.Max == l.Max && was.Mark == l.Mark && now-was.At < time.Hour.Milliseconds() {
		return
	}
	if m.d.Limits == nil {
		m.d.Limits = map[string]rtrLimit{}
	}
	for k, x := range m.d.Limits {
		if now-x.At > rtrLimitAge.Milliseconds() {
			delete(m.d.Limits, k)
		}
	}
	m.d.Limits[t.key()] = l
	m.save()
}

// --- o tamanho ------------------------------------------------------------------------------

// rtrShape: quanto texto há num pedido, em bytes.
type rtrShape struct {
	Text  int // tudo, menos imagens, arquivos em base64 e raciocínio
	Think int // os blocos de raciocínio, com a assinatura
	// First: a primeira mensagem (hash). Depois do /compact é outra, e a medida antiga não serve
	First string
}

var rtrCacheMarkRe = regexp.MustCompile(`,?\s*"cache_control"\s*:\s*\{[^{}]*\}`)

func rtrShapeOf(b []byte) (s rtrShape) {
	rtrFields(b, func(k string, start, end int) {
		if k != "messages" {
			s.Text += end - start
			return
		}
		next := rtrFromEnd(b[start:end])
		var first []byte
		for raw := next(); raw != nil; raw = next() {
			first = raw
			s.Text += len(raw)
			if !bytes.Contains(raw, []byte(`thinking"`)) && !bytes.Contains(raw, []byte(`"base64"`)) {
				continue
			}
			var m struct {
				Content json.RawMessage `json:"content"`
			}
			_ = json.Unmarshal(raw, &m)
			think, data := rtrNotText(m.Content)
			s.Think += think
			s.Text -= think + data
		}
		if first != nil {
			s.First = rtrHash("f", string(rtrCacheMarkRe.ReplaceAll(first, nil)))
		}
	})
	return s
}

// rtrNotText: os bytes de raciocínio e de arquivos em base64 de uma lista content. Um resultado de
// ferramenta também pode ter imagens.
func rtrNotText(content []byte) (think, data int) {
	if len(content) == 0 || content[0] != '[' {
		return 0, 0
	}
	next := rtrFromEnd(content)
	for raw := next(); raw != nil; raw = next() {
		var b struct {
			Type   string `json:"type"`
			Source struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			} `json:"source"`
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal(raw, &b)
		switch {
		case b.Type == "thinking" || b.Type == "redacted_thinking":
			think += len(raw)
		case b.Source.Type == "base64":
			data += len(b.Source.Data)
		case b.Type == "tool_result":
			_, d := rtrNotText(b.Content)
			data += d
		}
	}
	return think, data
}

// rtrFit: o que se sabe do tamanho de uma conversa.
type rtrFit struct {
	Key    string // provedor|modelo que mediu
	Form   string // a API da OpenAI, ou a forma do raciocínio enviada: outra forma conta blocos diferentes
	Tokens int64
	Shape  rtrShape
	// Held: o texto do pedido que o Router não enviou; 0 = nenhum desde a última resposta
	Held int
}

// tokens: o tamanho de um pedido com esta forma. Só o que cresceu é calculado, com o peso que o próprio
// provedor deu ao resto, no máximo 1 token a cada 3 bytes, e contando 3/4: a conta erra para menos.
// 0 = a medida não serve para este pedido.
func (f rtrFit) tokens(sh rtrShape) int64 {
	grew := sh.Text - f.Shape.Text
	if f.Tokens <= 0 || f.Shape.Text <= 0 || sh.First != f.Shape.First || grew <= 0 {
		return 0
	}
	each := min(float64(f.Tokens)/float64(f.Shape.Text+f.Shape.Think), 1.0/3)
	return f.Tokens + int64(float64(grew)*each*3/4)
}

// rtrInputOf: a entrada que o provedor mediu. Alguns servidores já incluem o cache em input_tokens; na
// dúvida, o menor número.
func rtrInputOf(row *rtrRow) int64 {
	if cache := row.CacheR + row.CacheW; cache > row.In {
		return row.In + cache
	}
	return max(row.In, row.CacheR+row.CacheW)
}

func (m *rtrMem) fitOf(who string) rtrFit {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fits[who]
}

func (m *rtrMem) setFit(who string, f rtrFit) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fits == nil || len(m.fits) >= rtrMaxFits {
		m.fits = map[string]rtrFit{}
	}
	m.fits[who] = f
}

// hold diz se este pedido fica retido. Um que volta sem encolher (nem 5%) passa: ou a conta está errada,
// ou o Claude não tem como compactar, e a conversa não pode ficar presa aqui.
func (m *rtrMem) hold(who string, text int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.fits[who]
	if !ok || f.Held > 0 && text > f.Held/100*95 {
		return false
	}
	f.Held = text
	m.fits[who] = f
	return true
}

// --- a trava --------------------------------------------------------------------------------

// rtrGate confere cada tentativa de um pedido.
type rtrGate struct {
	p     *rtrProxy
	s     *rtrSnap
	who   string // vazio = este pedido não é conferido nem medido
	count bool
	t     rtrTarget
	row   *rtrRow
	body  []byte // o último corpo enviado, e a forma dele
	form  string
}

// newGate: só os pedidos do trabalho do agente. O que compacta, os auxiliares, a contagem e um pedido que
// não diz o que é (Claude Code antigo) nunca são retidos.
func (p *rtrProxy) newGate(r *http.Request, s *rtrSnap, base *rtrRow) *rtrGate {
	g := &rtrGate{p: p, s: s, count: base.Kind != "messages"}
	if g.count || base.Class == "" || !rtrLoopClass(base.Class) || base.Session == "" ||
		r.Header.Get("X-Claude-Code-Compaction") != "" || s.cfg.fit() == rtrFitOff {
		return g
	}
	g.who = base.Session + "|" + base.Agent
	if r.Header.Get("X-Claude-Code-Context-Compacted") != "" { // acabou de compactar: a medida era da outra
		p.mem.setFit(g.who, rtrFit{})
	}
	return g
}

func (g *rtrGate) at(t rtrTarget, row *rtrRow) *rtrGate {
	g.t, g.row = t, row
	return g
}

// stop vê o pedido como ele iria. Para a API da OpenAI vale o corpo do Claude, antes da tradução: a conta
// só usa quanto o texto cresceu desde a última medida, e as duas são do mesmo corpo. first = nada foi enviado ainda nesta tentativa. Devolve a resposta para
// o Claude quando ele não cabe; nil = enviar.
func (g *rtrGate) stop(body []byte, form string, first bool) *rtrBad {
	g.body, g.form = body, form
	if g.who == "" || !first {
		return nil
	}
	f := g.p.mem.fitOf(g.who)
	if f.Key != g.t.key() || f.Form != form || f.Tokens <= 0 {
		return nil
	}
	most := g.p.mem.limit(g.s, g.t)
	// se ele já aceitou mais do que isto, o limite não é este; a segunda conta evita ler o corpo à toa
	if most <= 0 || f.Tokens > most || f.Tokens+int64(len(body)/4) <= most {
		return nil
	}
	sh := rtrShapeOf(body)
	est := f.tokens(sh)
	least := est
	switch form {
	case "":
	case cstAPIResponses, cstAPIChat:
		// só o raciocínio que este provedor criou vai a ele, e ele ainda pode ignorar o antigo
		least -= int64(sh.Think / 4)
	default:
		// com "enabled" os blocos de raciocínio contam, e uma recusa ainda pode tirá-los (sendThinking):
		// só não cabe se não couber nem sem eles, a no máximo 1 token por byte
		least -= int64(sh.Think)
	}
	if least <= most {
		return nil
	}
	g.row.Est, g.row.Limit = est, most
	held := g.p.mem.hold(g.who, sh.Text)
	what := "passou (a conversa voltou sem encolher)"
	if held {
		what = "não enviado"
	}
	g.p.note("conversa grande demais: %s provedor=%s calculado=%d limite=%d medido=%d corpo=%dKB", what, g.t.P.ID, est, most, f.Tokens, len(body)>>10)
	if !held {
		return nil
	}
	// a frase exata: é por ela que o Claude Code sabe que tem de compactar, e quanto
	b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": "invalid_request_error",
		"message": fmt.Sprintf("prompt is too long: %d tokens > %d maximum", est, most)}})
	return &rtrBad{v: rtrVerdict{Why: rtrWhyFit}, status: http.StatusBadRequest, body: b,
		head: http.Header{"Content-Type": {"application/json"}, "X-Should-Retry": {"false"}}}
}

// learn guarda o limite que o provedor informa ao recusar.
func (g *rtrGate) learn(bad *rtrBad) {
	if g.count || !rtrRefused(bad) {
		return
	}
	if most := rtrLimitOf(bad.text()); most > 0 {
		g.p.mem.setLimit(g.s, g.t, most)
	}
}

// measure guarda o tamanho que o provedor mediu, depois de uma resposta inteira.
func (g *rtrGate) measure() {
	n := rtrInputOf(g.row)
	if g.who == "" || g.row.Why != "" || g.row.Status != http.StatusOK || n <= 0 {
		return
	}
	most := g.p.mem.limit(g.s, g.t)
	if most > 0 && n > most {
		g.p.mem.setLimit(g.s, g.t, 0)
	}
	f := rtrFit{} // também solta o que estava retido
	if len(g.body) <= rtrFitSmall || most > 0 && n > most/2 {
		f = rtrFit{Key: g.t.key(), Form: g.form, Tokens: n, Shape: rtrShapeOf(g.body)}
	}
	g.p.mem.setFit(g.who, f)
}
