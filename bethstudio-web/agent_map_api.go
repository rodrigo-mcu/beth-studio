package main

// agent_map_api.go — o mapa em tela cheia de um grupo de agentes (agent_map.go faz a conta).
// Só no PC, como as outras rotas de grupos (serveAgentGroups confere).
//
//	GET /api/agent-groups/mapa?grupo=G[&agente=M]     situação, uso de hoje e mensagens por
//	                                                  par; agente = também a conversa inteira
//	GET /api/agent-groups/mapa/conversa?grupo=G&a=M&b=M   as mensagens da ponte entre dois
//
// O texto das mensagens só sai na segunda, quando a pessoa clica no par.

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

const amapTalkMax = 50

type amapAgentView struct {
	groupMemberView
	Use amapMember `json:"use"`
}

// amapLink: as mensagens entre dois agentes do grupo, nos dois sentidos (A < B).
type amapLink struct {
	A     string `json:"a"`
	B     string `json:"b"`
	Count int    `json:"count"`
	Open  int    `json:"open"` // perguntas sem resposta
}

type amapMsg struct {
	ID     int64  `json:"id"`
	From   string `json:"from"`
	To     string `json:"to"`
	At     int64  `json:"at"` // unix ms
	State  string `json:"state"`
	Text   string `json:"text,omitempty"`
	Cut    bool   `json:"cut,omitempty"`
	Secret bool   `json:"secret,omitempty"`
	Open   bool   `json:"open,omitempty"`
}

// amapAskRe: uma frase que termina em "?" (não o "?" de um endereço).
var amapAskRe = regexp.MustCompile(`\?["'”’)\]*_]*(\s|$)`)

// amapTalk: as mensagens entre a e b nos últimos 7 dias, da mais nova para a mais antiga.
// Open: há uma pergunta e, depois dela, o outro não mandou mais nada.
func amapTalk(ms []ponteHistMsg, member func(id string) string, now int64, a, b string) []amapMsg {
	var out []amapMsg
	for _, m := range ms {
		from, to := member(m.FromID), member(m.ToID)
		if !(from == a && to == b || from == b && to == a) || a == b || m.State == "apagada" || m.At < now-ponteHistTTL.Milliseconds() {
			continue
		}
		out = append(out, amapMsg{ID: m.ID, From: from, To: to, At: m.At, State: m.State, Text: m.Text, Cut: m.Cut, Secret: m.Secret})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	for i := range out {
		if out[i].From != out[0].From {
			break // daqui para trás, o outro já falou depois
		}
		out[i].Open = amapAskRe.MatchString(out[i].Text)
	}
	return out
}

func amapLinks(ms []ponteHistMsg, member func(id string) string, now int64) []amapLink {
	type pair struct{ a, b string }
	by := map[pair][]ponteHistMsg{}
	for _, m := range ms {
		a, b := member(m.FromID), member(m.ToID)
		if a == "" || b == "" || a == b {
			continue
		}
		if a > b {
			a, b = b, a
		}
		by[pair{a, b}] = append(by[pair{a, b}], m)
	}
	out := []amapLink{}
	for p, l := range by {
		k := amapLink{A: p.a, B: p.b}
		for _, m := range amapTalk(l, member, now, p.a, p.b) {
			k.Count++
			if m.Open {
				k.Open++
			}
		}
		if k.Count > 0 {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].A+"|"+out[i].B < out[j].A+"|"+out[j].B })
	return out
}

// groupMsgs: cópia do histórico e o membro deste grupo por trás de cada agente da ponte.
// full: o histórico está perto do teto, então pode ter menos de 7 dias.
func (h *ponteHub) groupMsgs(group string) (ms []ponteHistMsg, member map[string]string, full bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	member = map[string]string{}
	if h.hist == nil {
		return nil, member, false
	}
	h.histSyncLocked()
	of := func(id string) string {
		if m, ok := member[id]; ok {
			return m
		}
		own := ""
		if s, ok := strings.CutPrefix(id, "cc-"); ok {
			own, _, _ = strings.Cut(s, "~")
		}
		member[id] = ""
		for _, sid := range []string{h.sessionOfLocked(id), own} {
			if ref, ok := groupOfSession(sid); ok && ref.GroupID == group {
				member[id] = ref.MemberID
				break
			}
		}
		return member[id]
	}
	size := 0
	for _, m := range h.hist.m {
		size += len(m.Text)
		if m.FromID != "" && of(m.FromID) != "" && of(m.ToID) != "" {
			ms = append(ms, *m)
		}
	}
	return ms, member, len(h.hist.m) >= ponteHistMax*9/10 || size >= ponteHistMaxBytes*9/10
}

func (s *server) serveAgentMap(w http.ResponseWriter, r *http.Request, store *groupStore, talk bool) {
	q, now := r.URL.Query(), time.Now()
	data := store.Snapshot()
	g := data.group(q.Get("grupo"))
	if g == nil {
		writeJSON(w, http.StatusGone, map[string]string{"error": errGroupGone.Error()}) // 404 = Studio sem esta rota
		return
	}
	ms, who, full := ponte.groupMsgs(g.ID)
	member := func(id string) string { return who[id] }
	w.Header().Set("Cache-Control", "no-store")
	if talk {
		a, b := q.Get("a"), q.Get("b")
		if g.member(a) == nil || g.member(b) == nil {
			writeJSON(w, http.StatusGone, map[string]string{"error": errMemberGone.Error()})
			return
		}
		l := amapTalk(ms, member, now.UnixMilli(), a, b)
		total := len(l)
		l = append([]amapMsg{}, l[:min(total, amapTalkMax)]...)
		for i := range l {
			t, cut := ponteCutText(l[i].Text, ponteTelaText)
			l[i].Text, l[i].Cut = t, l[i].Cut || cut
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "messages": l, "total": total})
		return
	}
	wants := make([]amapWant, 0, len(g.Members))
	for _, m := range g.Members {
		x := amapWant{ID: m.ID, Side: m.Side, Distro: m.Distro, Profile: m.Profile, Sessions: []string{m.Session}, All: m.ID == q.Get("agente")}
		for i := len(m.Prev) - 1; i >= 0; i-- {
			if m.Prev[i] != m.Session {
				x.Sessions = append(x.Sessions, m.Prev[i])
			}
		}
		wants = append(wants, x)
	}
	snap := agentMap.refresh(g.ID, wants)
	agents := []amapAgentView{}
	for _, m := range g.Members {
		use, ok := snap.Members[m.ID]
		if !ok {
			use.State = amapOK // ainda contando
		}
		agents = append(agents, amapAgentView{s.hub.groupMemberView(m, now), use})
	}
	for _, v := range s.hub.pendingViews(*g, settings.hostID()) {
		agents = append(agents, amapAgentView{v, amapMember{State: "entrando"}}) // sem conversa, sem números
	}
	res := map[string]any{"ok": true, "id": g.ID, "name": g.Name, "agents": agents, "now": now.Unix(),
		"links":   amapLinks(ms, member, now.UnixMilli()),
		"history": map[string]bool{"off": settings.ponte().SemHistorico, "full": full}}
	if snap.Ready && snap.Members != nil && snap.NoData < len(g.Members) {
		res["today"] = snap.Today
	}
	res["no_data"] = snap.NoData
	if l := s.hub.groupLost(g.ID); len(l) > 0 {
		res["lost"] = l
	}
	writeJSON(w, http.StatusOK, res)
}
