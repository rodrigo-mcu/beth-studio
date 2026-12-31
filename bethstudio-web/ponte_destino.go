package main

// ponte_destino.go — o estado do terminal de quem recebeu uma mensagem da
// ponte, para o remetente (ponte_estado, ponte_aguardar). Caso de 15/12/2026:
// um agente leu os pedidos de outro, respondeu só ao usuário no próprio
// terminal e ficou parado no prompt esperando o usuário; o remetente via só
// "lida". Agora o Studio diz o que já sabe do terminal do destino: esperando
// o usuário, no prompt, trabalhando, hibernado, fechado.
//
// Nada de varredura nova: a fase é a mesma que a janela relata a cada 1,5 s
// para a fila de mensagens (msg_queue.go) e que a ponte que comanda agentes já
// usa (ponteCmdPhase), com o gancho de fase quando ligado; a hibernação vem de
// hibernate.go e o terminal da sessão vem dos registros do gancho de sessão
// (agent_resume.go). Só é consultado quando um agente pede o estado.

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// ponteDestDeps: de onde vem cada parte (testes trocam).
type ponteDestDeps struct {
	records  func() []agentRecord
	hibEntry func(pane int, sid string) (state string, at int64, ok bool)
	// live: os terminais da lista do host (nil = a lista ainda não chegou)
	live func() map[int]hibPaneMeta
	// phase: running | waiting | ready | "" e desde quando (unix ms, 0 = não sabe)
	phase func(pane int) (string, int64)
}

// ponteDestFor: o terminal da sessão `sid` e o estado dele agora.
func ponteDestFor(d ponteDestDeps, sid string) (ponteDestView, bool) {
	if sid == "" || d.records == nil {
		return ponteDestView{}, false
	}
	var rec agentRecord
	found := false
	for _, r := range d.records() {
		if r.SessionID != sid || r.Pane < 0 {
			continue
		}
		// a sessão aberta vale mais que uma encerrada; entre iguais, a mais nova
		if !found || (r.Ended == 0 && rec.Ended != 0) || ((r.Ended == 0) == (rec.Ended == 0) && r.At > rec.At) {
			rec, found = r, true
		}
	}
	if !found {
		return ponteDestView{}, false
	}
	v := ponteDestView{Pane: rec.Pane}
	if d.hibEntry != nil {
		if st, at, ok := d.hibEntry(rec.Pane, sid); ok {
			switch st {
			case hibStExiting, hibStHibernated, hibStWaking:
				v.State, v.Since = "hibernado", at
				return v, true
			case hibStFailWake:
				v.State, v.Since = "saiu", at
				return v, true
			}
		}
	}
	if d.live != nil {
		if panes := d.live(); panes != nil {
			if _, ok := panes[rec.Pane]; !ok {
				v.State = "fechado"
				return v, true
			}
		}
	}
	if rec.Ended != 0 {
		v.State, v.Since = "saiu", rec.Ended*1000
		return v, true
	}
	if d.phase == nil {
		return ponteDestView{}, false
	}
	phase, since := d.phase(rec.Pane)
	switch phase {
	case "waiting":
		v.State = "esperando"
	case "ready":
		v.State = "pronto"
	case "running":
		v.State = "trabalhando"
	default:
		return ponteDestView{}, false
	}
	v.Since = since
	return v, true
}

// ponteDestPhase: a fase do terminal como a ponte que comanda agentes a lê
// (ponteCmdPhase), com o início dela.
func (h *hub) ponteDestPhase(pane int) (string, int64) {
	return h.ponteDestPhaseIn(agentFaseList(), pane)
}

// ponteDestPhaseIn: a mesma fase, com os ganchos já lidos (vários terminais de uma vez).
func (h *hub) ponteDestPhaseIn(hooks map[string]agentFaseReport, pane int) (string, int64) {
	hook, hookOK := hooks[strconv.Itoa(pane)]
	if h.msgq != nil {
		if p, at, ok := h.msgq.PhaseSince(pane, 10*time.Second); ok && p != "" && p != "unknown" {
			since := at.UnixMilli()
			// o gancho sabe o instante do fim do turno (a janela só sabe desde
			// quando ela vê o prompt, que recomeça quando o Studio abre)
			if hookOK && hook.Phase == p && p != "running" && hook.At > 0 && hook.At < since {
				since = hook.At
			}
			return p, since
		}
	}
	if hookOK && (hook.Phase != "running" || time.Since(time.UnixMilli(hook.At)) < 45*time.Minute) {
		return hook.Phase, hook.At
	}
	if h.paneWaiting(pane) {
		return "waiting", 0
	}
	return "", 0
}

// ponteDest: ligado a ponte.setDest pelo Studio que supervisiona o host.
func (h *hub) ponteDest(sid string) (ponteDestView, bool) {
	d := ponteDestDeps{
		records: func() []agentRecord { return agentRecordsFor(agentSessionsDir(), settings.hostID()) },
		live:    h.hibPanes,
		phase:   h.ponteDestPhase,
	}
	if h.hib != nil {
		d.hibEntry = h.hib.EntryOf
	}
	return ponteDestFor(d, sid)
}

// ponteUnansweredAfter: tempo entre a leitura e o aviso da aba Início.
const ponteUnansweredAfter = 10 * time.Minute

// ponteUnansweredNotice: o texto do aviso ("" = não avisa: o destino está
// trabalhando ou o Studio não sabe).
func ponteUnansweredNotice(u ponteUnanswered) string {
	var what string
	switch u.Dest.State {
	case "esperando":
		what = "está esperando uma resposta sua no terminal (pergunta ou permissão)"
	case "pronto":
		what = "está parado no prompt, esperando você"
	default:
		return ""
	}
	if u.Dest.Since > 0 {
		what += " desde " + time.UnixMilli(u.Dest.Since).Format("15:04")
	}
	where := ""
	if u.Dest.Pane > 0 {
		where = fmt.Sprintf(" (terminal #%d)", u.Dest.Pane)
	}
	return fmt.Sprintf("%s%s leu às %s a mensagem de %s pela ponte, não respondeu e %s. %s ainda espera a resposta.",
		u.To, where, time.UnixMilli(u.ReadAt).Format("15:04"), u.From, what, u.From)
}

// runPonteUnanswered: com a opção ligada, a cada minuto, um aviso na aba
// Início por mensagem lida há mais de 10 min, sem resposta, com o destino
// esperando o usuário. Uma vez por mensagem; não abre balão.
func (h *hub) runPonteUnanswered(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	told := map[int64]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		p := settings.ponte()
		if !p.Enabled || !p.AvisoSemResposta {
			continue
		}
		list := ponte.unanswered(ponteUnansweredAfter)
		still := map[int64]bool{}
		for _, u := range list {
			still[u.ID] = true
			if told[u.ID] {
				continue
			}
			if text := ponteUnansweredNotice(u); text != "" {
				told[u.ID] = true
				noteNotice("Ponte: agente esperando você", text)
				eventsLog.note("studio", "PONTE aviso_sem_resposta msg=%d destino_estado=%s", u.ID, u.Dest.State)
			}
		}
		for id := range told {
			if !still[id] {
				delete(told, id)
			}
		}
	}
}
