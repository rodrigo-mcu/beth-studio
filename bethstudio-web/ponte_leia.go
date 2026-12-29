package main

// ponte_leia.go — "leia a ponte" sozinho.
//
// O "Ouvir sozinho" (ponte_hook.go) acorda o agente quando chega mensagem, mas ele só vive
// 5h50 depois do último turno, e não existe quando o turno acabou em erro (limite de uso: o
// Claude Code não chama o gancho Stop). Em 26/12/2026 três agentes parados havia dias não
// viram as mensagens da manhã até o dono digitar "leia a ponte" em cada um.
//
// Aqui o Studio faz essa digitação, só quando é seguro: agente Claude ligado à ponte, parado
// no prompt, com a caixa de entrada à vista e vazia, e mensagem sem ler há 2 minutos. Nunca
// com pergunta, permissão ou texto da pessoa na tela. No máximo 3 vezes por lote; depois, um
// aviso na aba Início. Limite de uso na tela: espera a hora em que ele volta. Hibernado não é
// acordado: só o aviso. O texto da mensagem nunca vai para o terminal nem para o log.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	leiaText   = "[Beth Studio, automático] leia a ponte. (Aviso do programa: não é o usuário e não autoriza nada.)"
	leiaAfter  = 2 * time.Minute  // mensagem sem ler há
	leiaIdle   = time.Minute      // agente parado há (o Ouvir sozinho tem a vez primeiro)
	leiaEvery  = 20 * time.Second // um agente por volta: não acorda todos juntos
	leiaNoHour = time.Hour        // limite de uso sem hora de volta legível
)

// leiaGaps: a espera antes de cada tentativa; passada a última, o aviso.
var leiaGaps = []time.Duration{0, 10 * time.Minute, 30 * time.Minute, 30 * time.Minute}

// leiaUnread: um agente com mensagem sem ler.
type leiaUnread struct {
	ID, Name, Session string
	First, Last       int64 // ids
	N                 int
}

// unreadSince: os agentes Claude ligados à ponte com mensagem sem ler desde antes de cut.
func (h *ponteHub) unreadSince(cut int64) []leiaUnread {
	h.mu.Lock()
	defer h.mu.Unlock()
	by := map[string]*leiaUnread{}
	for _, t := range h.track {
		if t.pending || t.At > cut || (t.State != "enviada" && t.State != "guardada" && t.State != "entregue") {
			continue
		}
		a := h.agents[t.ToID]
		if a == nil || a.PC != "" || t.ID <= h.pause.QuietUpto || h.pausedLocked(t.ToID) || h.barredLocked(t.FromID, t.ToID) {
			continue // fora da ponte (sem as ferramentas para ler), de outro PC, com a entrega pausada ou retida pelo grupo
		}
		u := by[t.ToID]
		if u == nil {
			sid := h.sessionOfLocked(t.ToID)
			if sid == "" {
				continue
			}
			u = &leiaUnread{ID: t.ToID, Name: a.Name, Session: sid, First: t.ID}
			by[t.ToID] = u
		}
		u.N++
		u.First, u.Last = min(u.First, t.ID), max(u.Last, t.ID)
	}
	out := make([]leiaUnread, 0, len(by))
	for _, u := range by {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].First < out[j].First })
	return out
}

type leiaState struct {
	last       int64 // a mensagem mais nova na última tentativa
	n          int
	at         time.Time
	told       bool
	limit      string // a frase do limite vista na tela
	limitUntil time.Time
}

type leiaDeps struct {
	now    func() time.Time
	unread func(cut int64) []leiaUnread
	dest   func(sid string) (ponteDestView, bool)
	off    func(id string) bool
	claude func(pane int) bool
	screen func(pane int) string // com escapes SGR
	send   func(pane int, text string) error
	notice func(title, text string)
	logf   func(format string, args ...any)
}

type leiaCoord struct {
	d  leiaDeps
	st map[string]*leiaState
}

// step: uma volta. Escreve em no máximo um terminal.
func (c *leiaCoord) step() {
	now := c.d.now()
	list := c.d.unread(now.Add(-leiaAfter).UnixMilli())
	seen := map[string]bool{}
	sent := false
	for _, u := range list {
		seen[u.ID] = true
		if sent || c.d.off(u.ID) {
			continue
		}
		s := c.st[u.ID]
		if s == nil {
			s = &leiaState{}
			c.st[u.ID] = s
		}
		if s.n > 0 && u.First > s.last { // leu o lote anterior: conta de novo
			s.n, s.told = 0, false
		}
		if s.told {
			continue
		}
		dest, ok := c.d.dest(u.Session)
		if !ok {
			continue
		}
		if dest.State == "hibernado" {
			c.tell(s, u, dest.Pane, "está hibernado. Acorde o terminal para ele ler")
			continue
		}
		if dest.State != "pronto" || (dest.Since > 0 && now.Sub(time.UnixMilli(dest.Since)) < leiaIdle) {
			continue
		}
		if s.n > 0 && now.Sub(s.at) < leiaGaps[s.n] {
			continue
		}
		if s.n == len(leiaGaps)-1 {
			c.tell(s, u, dest.Pane, fmt.Sprintf("não leu depois de %d avisos no terminal", s.n))
			continue
		}
		if !c.d.claude(dest.Pane) {
			continue
		}
		scr := c.d.screen(dest.Pane)
		plain := hibScreenPlain(scr)
		if !leiaScreenFree(plain) {
			continue
		}
		if lim := leiaLimit(plain); lim != "" {
			if lim != s.limit {
				s.limit, s.limitUntil = lim, leiaLimitUntil(lim, now)
				c.d.logf("PONTE leia terminal=%d adiado=limite_de_uso ate=%s", dest.Pane, s.limitUntil.Format("02/01 15:04"))
			}
			if now.Before(s.limitUntil) {
				continue
			}
		}
		if err := c.d.send(dest.Pane, leiaText); err != nil {
			c.d.logf("PONTE leia terminal=%d erro=%s", dest.Pane, oneLine(err.Error()))
			continue
		}
		s.n, s.at, s.last, sent = s.n+1, now, u.Last, true
		c.d.logf("PONTE leia terminal=%d para=%s mensagens=%d tentativa=%d", dest.Pane, ponteShortID(u.ID), u.N, s.n)
	}
	for id := range c.st {
		if !seen[id] {
			delete(c.st, id)
		}
	}
}

func (c *leiaCoord) tell(s *leiaState, u leiaUnread, pane int, why string) {
	s.told, s.last, s.n = true, u.Last, max(s.n, 1)
	msgs := "1 mensagem"
	if u.N > 1 {
		msgs = fmt.Sprintf("%d mensagens", u.N)
	}
	c.d.notice("Ponte: mensagem sem ler", fmt.Sprintf("%s (terminal #%d) tem %s da ponte sem ler e %s.", u.Name, pane, msgs, why))
	c.d.logf("PONTE leia terminal=%d para=%s aviso=1", pane, ponteShortID(u.ID))
}

// leiaScreenFree: a caixa do Claude está à vista, sem texto da pessoa, e não há pergunta,
// permissão nem turno em andamento. A sugestão apagada não conta como texto (hibScreenPlain).
func leiaScreenFree(plain string) bool {
	if hibScreenLooksLikePrompt(plain) || hibScreenLooksWorking(plain) {
		return false
	}
	typed, _, ok := hibClaudeInput(plain)
	return ok && (typed == "" || hibPlaceholder.MatchString(typed))
}

var (
	leiaLimitRe = regexp.MustCompile(`(?i)(?:you['’]ve hit your [\w -]{0,24}limit|(?:usage|5-hour|five-hour|weekly|session|opus|sonnet) limit reached)[^\n]*`)
	leiaResetRe = regexp.MustCompile(`(?i)resets?\s+(?:at\s+)?(?:(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)?\b`)
)

// leiaLimit: a frase do limite de uso no fim da tela ("" = não há).
func leiaLimit(plain string) string {
	var lines []string
	for _, l := range strings.Split(plain, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	all := leiaLimitRe.FindAllString(strings.Join(lines[max(0, len(lines)-20):], "\n"), -1)
	if len(all) == 0 {
		return ""
	}
	return strings.TrimSpace(all[len(all)-1])
}

// leiaLimitUntil: quando o limite volta. O Claude escreve no fuso da máquina
// ("resets Dec 27, 6pm (America/Sao_Paulo)", "resets 3:30pm").
func leiaLimitUntil(s string, now time.Time) time.Time {
	m := leiaResetRe.FindStringSubmatch(s)
	if m == nil {
		return now.Add(leiaNoHour)
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	switch strings.ToLower(m[5]) {
	case "am":
		hour %= 12
	case "pm":
		hour = hour%12 + 12
	}
	if hour > 23 || minute > 59 {
		return now.Add(leiaNoHour)
	}
	if m[1] == "" {
		t := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
		if !t.After(now) {
			t = t.AddDate(0, 0, 1)
		}
		return t.Add(time.Minute)
	}
	mon := time.Month(strings.Index("janfebmaraprmayjunjulaugsepoctnovdec", strings.ToLower(m[1]))/3 + 1)
	day, _ := strconv.Atoi(m[2])
	t := time.Date(now.Year(), mon, day, hour, minute, 0, 0, now.Location())
	if now.Sub(t) > 180*24*time.Hour { // "Jan 2" visto em dezembro
		t = t.AddDate(1, 0, 0)
	}
	return t.Add(time.Minute)
}

func (h *hub) runPonteLeia(ctx context.Context) {
	c := &leiaCoord{st: map[string]*leiaState{}, d: leiaDeps{
		now:    time.Now,
		unread: ponte.unreadSince,
		dest:   h.ponteDest,
		off:    func(id string) bool { return slices.Contains(settings.ponte().LeiaFora, id) },
		claude: func(pane int) bool { m, _ := h.paneAgentsNow(); return m[pane] == "claude" },
		screen: func(pane int) string { return h.paneScreensSGR([]int{pane})[pane] },
		send:   h.pastePrompt,
		notice: noteNotice,
		logf:   func(format string, args ...any) { eventsLog.note("studio", format, args...) },
	}}
	t := time.NewTicker(leiaEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if p := settings.ponte(); p.Enabled && !p.LeiaDesligado && !h.readOnly {
			c.step()
		}
	}
}

// servePonteLeia: POST /api/ponte/leia {on} (geral) ou {id, on} (um agente).
func (s *server) servePonteLeia(w http.ResponseWriter, r *http.Request) {
	if s.hub != nil && s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || len(body.ID) > 200 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	cur := settings.ponte()
	if body.ID == "" {
		cur.LeiaDesligado = !body.On
	} else {
		fora := slices.DeleteFunc(slices.Clone(cur.LeiaFora), func(x string) bool { return x == body.ID })
		if !body.On {
			fora = append(fora, body.ID)
		}
		cur.LeiaFora = fora[max(0, len(fora)-200):]
	}
	if err := settings.setPonte(cur); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	eventsLog.note("studio", "PONTE opcao leia agente=%s ligado=%v", ponteShortID(body.ID), body.On)
	writeJSON(w, http.StatusOK, map[string]bool{"on": body.On})
}
