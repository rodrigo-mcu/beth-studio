package main

// ponte_conversa.go — a "Conversa com IA" do celular na ponte de agentes. Ela usa o mesmo servidor MCP da ponte que
// a pessoa registrou no programa, mas não é um agente de terminal: tem id, nome e caixa próprios, que nascem e
// somem com o programa da conversa (phone_ia_sources.go).
//
//   - só recebe o que foi mandado a ela pelo nome: nunca "windows", pasta ou parte do nome, e nunca herda a caixa de
//     um agente ausente;
//   - entra na lista só quando usa a ponte pela primeira vez, e sai sem ficar "conhecida";
//   - não abre nem comanda terminais, e não troca de nome: seria um shell e a identidade de outro agente.
//
// O lado do servidor MCP está em ponte_v2_shared.go.

// openConversa dá uma identidade a uma conversa; só as dadas aqui entram na ponte com esse tipo de id.
func (h *ponteHub) openConversa() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	id := "ia-" + randomToken()[:16]
	h.talks[id] = true
	return id
}

// closeConversa: o programa da conversa fechou. Nada dela fica, e quem escreveu a ela e não foi lido é avisado.
func (h *ponteHub) closeConversa(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.talks[id] {
		return
	}
	delete(h.talks, id)
	delete(h.agents, id)
	delete(h.clientHeld, id)
	delete(h.pause.Agents, id)
	for _, m := range h.box[id] {
		if t := h.track[m.ID]; t != nil && m.Kind == "" && t.Done == 0 {
			t.Why = "a conversa do celular foi fechada"
			h.noticeLocked(t, "recusada")
		}
	}
	delete(h.box, id)
	for n, t := range h.track {
		if t.FromID == id { // os recibos dela não têm mais quem leia; a mensagem continua na caixa do destino
			delete(h.track, n)
		}
	}
	h.dirtyLocked()
}
