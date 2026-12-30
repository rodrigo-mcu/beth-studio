package main

// claude_router_auto.go — a troca automática do Router (etapa 2): as opções, o que cada resposta
// de erro quer dizer e a escolha do provedor de cada tentativa. As mesmas funções servem ao proxy
// (que tenta) e ao Studio (que mostra quem atende agora).

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Os valores das opções. Vazio = o que vale no geral; no geral, o padrão (o primeiro de cada).
const (
	rtrSwitch  = "trocar"
	rtrAsk     = "perguntar" // só no crédito
	rtrStop    = "parar"     // no crédito e em "ninguém mais tem"
	rtrRepeat  = "repetir"   // só no limite/erro/queda: quem repete é o Claude
	rtrOther   = "outro"     // usa o modelo Other
	rtrBackNew = "conversa"  // volta ao preferido na próxima conversa
	rtrBackNow = "pedido"    // volta no próximo pedido
)

// rtrAuto: o que fazer quando um provedor não atende.
type rtrAuto struct {
	Credit string `json:"credit,omitempty"`
	Limit  string `json:"limit,omitempty"`
	Nobody string `json:"nobody,omitempty"`
	Other  string `json:"other,omitempty"` // o id do modelo usado com Nobody = outro
	Back   string `json:"back,omitempty"`
}

// auto: as opções que valem para um modelo (nil = só o geral), com os padrões no lugar do vazio.
func (c *rtrCfg) auto(m *rtrModel) rtrAuto {
	a := rtrAuto{Credit: rtrSwitch, Limit: rtrSwitch, Nobody: rtrStop, Back: rtrBackNew}
	put := func(x *rtrAuto) {
		if x == nil {
			return
		}
		for _, v := range []struct {
			to *string
			v  string
		}{{&a.Credit, x.Credit}, {&a.Limit, x.Limit}, {&a.Back, x.Back}} {
			if v.v != "" {
				*v.to = v.v
			}
		}
		if x.Nobody != "" {
			a.Nobody, a.Other = x.Nobody, x.Other
		}
	}
	put(&c.Auto)
	if m != nil {
		put(m.Auto)
	}
	// o outro modelo foi apagado, ou é este mesmo: não há outro
	if o := c.model(a.Other); a.Nobody == rtrOther && (o == nil || m != nil && o.ID == m.ID) {
		a.Nobody = rtrStop
	}
	if a.Nobody != rtrOther {
		a.Other = ""
	}
	return a
}

// rtrCleanAuto confere o que veio da tela. self = o modelo a que as opções pertencem.
func rtrCleanAuto(c *rtrCfg, a *rtrAuto, self string) error {
	for _, x := range []struct {
		v  string
		ok []string
	}{{a.Credit, []string{"", rtrSwitch, rtrAsk, rtrStop}}, {a.Limit, []string{"", rtrSwitch, rtrRepeat}},
		{a.Nobody, []string{"", rtrStop, rtrOther}}, {a.Back, []string{"", rtrBackNew, rtrBackNow}}} {
		if !containsStr(x.ok, x.v) {
			return errors.New("opção desconhecida")
		}
	}
	if a.Nobody != rtrOther {
		a.Other = ""
		return nil
	}
	o := c.model(a.Other)
	if o == nil {
		return errors.New("escolha qual modelo usar quando ninguém mais tiver este")
	}
	if a.Other = o.ID; strings.EqualFold(o.ID, self) {
		return errors.New("escolha um modelo diferente deste")
	}
	return nil
}

// --- o que a resposta quer dizer ------------------------------------------------------------

// rtrVerdict: uma falha, e o que ela diz sobre o provedor.
type rtrVerdict struct {
	Why string
	// Out: o provedor não pode atender agora; false = o pedido é que foi recusado, e mandá-lo a
	// outro servidor não resolve.
	Out bool
	// Account: vale para a conta toda, e não só para este modelo.
	Account bool
	Until   time.Time // quando ele disse que volta; zero = não disse
}

// rtrLasting: motivos que o tempo sozinho não resolve em minutos. Seguem a opção do crédito.
func rtrLasting(why string) bool { return why == "sem_credito" || why == "recusada" }

// rtrBrief: motivos passageiros. Seguem a opção do limite.
func rtrBrief(why string) bool { return why == "limite" || why == "servidor" || why == rtrWhyNet }

// Mais estreitas que as do teste do cadastro (cstNoCreditRe, cstNoModelRe): aqui um engano manda a
// conversa inteira a outro provedor.
var (
	rtrNoCreditRe = regexp.MustCompile(`(?i)credit balance|insufficient[ _](?:\w+[ _])?(?:balance|credits?|funds|quota)|out of credits?|no credits? (?:left|remaining|available)|not enough (?:credits?|balance|funds)|payment[ _]required|exceeded your current quota|used (?:up )?(?:all )?(?:of )?your plan|usage limit (?:reached|exceeded)|quota[ _]exceeded|billing_error`)
	rtrNoModelRe  = regexp.MustCompile(`(?i)model_not_found|\b(?:unknown|invalid|no such|unsupported) model\b|\bmodel\b.{0,140}(?:not[ _]found|do(?:es)? not exist|doesn't exist|no longer available|not available|is not supported|has been (?:removed|retired))|not_found_error.{0,60}model`)
	// o erro fala do conteúdo do pedido, e não da conta nem do nome do modelo
	rtrContentRe  = regexp.MustCompile(`(?i)messages[.\[]|content[ _]?(?:block|polic|filter)|tool_|\btools?\b|image|thinking|signature|too long|context (?:length|window)|max_tokens`)
	rtrOneModelRe = regexp.MustCompile(`(?i)\b(?:for|on|of|to use|with) (?:this|that|the requested|the selected) model\b|model (?:quota|limit|usage)|per[- ]model`)
	rtrDateRe2    = regexp.MustCompile(`(?i)(?:until|reset|renew|available|again|retry)[^0-9]{0,40}(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
)

const (
	rtrFarDate  = 62 * 24 * time.Hour // uma data além disto não é uma renovação
	rtrLongWait = 10 * time.Minute    // um limite que demora isto é cota esgotada, e não pressa
)

// rtrWhen: quando o provedor disse que volta (Retry-After ou uma data no erro; vale a mais longe).
func rtrWhen(h http.Header, b []byte, now time.Time) time.Time {
	var out time.Time
	put := func(t time.Time) {
		if t.After(now) && t.Sub(now) <= rtrFarDate && t.After(out) {
			out = t
		}
	}
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 && n < rtrFarDate.Seconds() {
			put(now.Add(time.Duration(n * float64(time.Second))))
		} else if t, err := http.ParseTime(v); err == nil {
			put(t)
		}
	}
	for _, m := range rtrDateRe2.FindAllSubmatch(b[:min(len(b), 8<<10)], 4) {
		if t, err := time.Parse(time.RFC3339Nano, string(m[1])); err == nil {
			put(t)
		}
	}
	return out
}

// rtrErrText: o tipo, o código e a mensagem do erro. Um servidor pode repetir o pedido em outro
// campo, e o texto da conversa não pode decidir nada.
func rtrErrText(b []byte) string {
	var r struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(b, &r) != nil {
		return string(b[:min(len(b), 2<<10)])
	}
	out := []string{r.Message}
	for _, raw := range []json.RawMessage{r.Error, r.Detail} {
		var o struct {
			Type    string `json:"type"`
			Code    any    `json:"code"`
			Message string `json:"message"`
		}
		var s string
		if json.Unmarshal(raw, &o) == nil {
			code, _ := o.Code.(string)
			out = append(out, o.Type, code, o.Message)
		} else if json.Unmarshal(raw, &s) == nil {
			out = append(out, s)
		}
	}
	return strings.Join(out, " ")
}

// rtrAccountWide: a falta de crédito é da conta toda, e não só deste modelo.
func rtrAccountWide(text, model string) bool {
	return !rtrOneModelRe.MatchString(text) && (len(model) < 4 || !strings.Contains(strings.ToLower(text), strings.ToLower(model)))
}

// rtrJudge: o que um erro do provedor quer dizer. model = o nome pedido a ele.
func rtrJudge(status int, h http.Header, b []byte, model string, now time.Time) rtrVerdict {
	text := rtrErrText(b)
	v := rtrVerdict{Until: rtrWhen(h, b, now)}
	credit := func() rtrVerdict {
		v.Why, v.Out = "sem_credito", true
		v.Account = rtrAccountWide(text, model)
		return v
	}
	switch {
	case status == 402:
		return credit()
	case status == 400 || status == 403 || status == 404 || status == 422:
		if !rtrContentRe.MatchString(text) {
			if rtrNoCreditRe.MatchString(text) {
				return credit()
			}
			if rtrNoModelRe.MatchString(text) {
				v.Why, v.Out = "modelo", true
				return v
			}
		}
		// 403 pode ser recusa do conteúdo: não se manda o mesmo texto a outro servidor
		if v.Why = "formato"; status == 403 {
			v.Why = "recusada"
		}
		return v
	case status == 401:
		v.Why, v.Out, v.Account = "recusada", true, true
		return v
	case status == 429:
		if rtrNoCreditRe.MatchString(text) || v.Until.Sub(now) >= rtrLongWait {
			return credit()
		}
		v.Why, v.Out = "limite", true
		return v
	case status == 408 || status >= 500:
		v.Why, v.Out = "servidor", true
		return v
	}
	v.Why = "formato"
	return v
}

// rtrRestFor: quanto tempo o provedor fica de fora. n = quantas vezes seguidas falhou antes.
func rtrRestFor(v rtrVerdict, n int, now time.Time) time.Duration {
	if d := v.Until.Sub(now); !v.Until.IsZero() && d > 0 && v.Why != "modelo" {
		return max(d, 5*time.Second)
	}
	first, most := time.Minute, 10*time.Minute
	switch v.Why {
	case "sem_credito":
		first, most = 15*time.Minute, 6*time.Hour
	case "recusada":
		first, most = 30*time.Minute, 6*time.Hour
	case "modelo":
		return rtrListEvery
	}
	return min(first<<min(n, 10), most)
}

// --- a escolha ------------------------------------------------------------------------------

func (t rtrTarget) key() string { return t.P.ID + "|" + strings.ToLower(t.Model) }

// rtrPick: a próxima tentativa de um pedido.
type rtrPick struct {
	// T: para onde ir; nil = não há mais ninguém.
	T *rtrTarget
	// Last: T está em descanso, e é o único caminho. Se ele responder, sai do descanso.
	Last bool
	// Ask: há outro provedor, mas a pessoa pediu para escolher. Stop: pediu para parar.
	Ask, Stop bool
	// From e Why: o provedor que devia atender e por que não atende.
	From, Why string
	Logical   string
	Known     bool
	Auto      rtrAuto
}

func (m *rtrModel) firstRoute() string {
	for _, r := range m.Routes {
		if !r.Off {
			return r.Provider
		}
	}
	return ""
}

// Por que uma conversa mudou de provedor sem que o anterior tenha falhado.
const (
	rtrMovedBack = "voltou"  // o preferido se recuperou
	rtrMovedPick = "escolha" // a pessoa mudou a prioridade
)

// pick escolhe a próxima tentativa. tried = as que este pedido já fez. É o único lugar que decide
// para onde um pedido vai.
func (s *rtrSnap) pick(d *rtrMemData, name, session string, tried map[string]bool, now time.Time) (p rtrPick) {
	all, logical, known := s.candidates(name)
	p = rtrPick{Logical: logical, Known: known}
	if logical == "" { // nome solto: ninguém pôs outros provedores na lista dele
		if len(all) > 0 && len(tried) == 0 {
			p.T = &all[0]
		}
		return p
	}
	m := s.cfg.model(logical)
	p.Auto = s.cfg.auto(m)
	var others []rtrTarget
	if p.Auto.Nobody == rtrOther {
		others, _, _ = s.candidates(p.Auto.Other)
	}
	rest := func(t rtrTarget) *rtrRest {
		r := d.rest(s, t, now)
		if r != nil && p.Auto.Limit == rtrRepeat && rtrBrief(r.Why) {
			return nil
		}
		return r
	}
	free := func(t rtrTarget) bool { return !tried[t.key()] && rest(t) == nil }

	st, stuck := d.Sticks[rtrStickKey(session, logical)]
	stuck = stuck && session != ""
	cur := -1 // onde a conversa está, ou o preferido
	both := append(append([]rtrTarget{}, all...), others...)
	for i, t := range both {
		if stuck && t.P.ID == st.Provider && t.Logical == st.Logical || !stuck && cur < 0 {
			cur = i
		}
	}
	if cur >= 0 {
		stay := stuck && p.Auto.Back != rtrBackNow && st.First == m.firstRoute()
		if stay && free(both[cur]) {
			p.T = &both[cur]
			return p
		}
		defer func() { // de onde a conversa sai, para o aviso e as medidas
			if p.T == nil || p.From != "" || p.T.key() == both[cur].key() {
				return
			}
			p.From, p.Why = both[cur].P.ID, rtrMovedPick
			if r := rest(both[cur]); r != nil {
				p.Why = r.Why
			} else if st.First == m.firstRoute() {
				p.Why = rtrMovedBack
			}
		}()
	}

	var gate *rtrTarget // quem está sem crédito e segura a troca
	for i, t := range all {
		if free(t) {
			p.T = &all[i]
			return p
		}
		r := rest(t)
		if r == nil || !rtrLasting(r.Why) || p.Auto.Credit == rtrSwitch {
			continue
		}
		if p.Auto.Credit == rtrStop {
			p.Stop, p.From, p.Why, gate = true, t.P.ID, r.Why, &all[i]
			break
		}
		var next *rtrTarget
		any := false
		to := d.answer(logical, t.P.ID)
		for j, x := range all {
			any = any || free(x)
			if x.P.ID == to && to != t.P.ID {
				next = &all[j]
			}
		}
		if next != nil {
			if free(*next) {
				p.T = next
				return p
			}
			nr := rest(*next)
			if nr == nil { // já tentado neste pedido, e quem repete é o Claude
				return p
			}
			if rtrBrief(nr.Why) { // o escolhido tropeçou: vale a opção do limite
				continue
			}
			t, r = *next, nr
		}
		if any {
			p.Ask, p.From, p.Why, gate = true, t.P.ID, r.Why, &all[i]
			break
		}
	}
	if gate == nil {
		for i := range others {
			if free(others[i]) {
				p.T = &others[i]
				return p
			}
		}
	}
	if len(tried) > 0 {
		return p
	}
	// ninguém livre: tenta assim mesmo quem segurou a troca, ou quem está mais perto de voltar
	if p.T, p.Last = gate, true; gate != nil {
		return p
	}
	var best int64
	for i, t := range all {
		if r := rest(t); r != nil && (p.T == nil || r.Until < best) {
			p.T, best = &all[i], r.Until
		}
	}
	return p
}
