package main

// agent_permission.go — o pedido de permissão do agente ("Do you want to proceed?") como
// cartão com Permitir e Negar no chat (Studio e celular), sem abrir o terminal.
//
// Quem acha o pedido é o detector de menus (claude_menu.go), o mesmo dos botões do celular.
// Aqui ficam as duas coisas que o cartão precisa a mais:
//
//  1. claudePermission: o texto inteiro do que será permitido e qual opção é o "Yes" puro e
//     qual é o "No". Só diz Safe quando a caixa inteira está na tela e tem a forma conhecida;
//     sem isso a interface mostra só o aviso, com o atalho para o terminal.
//  2. a identificação do pedido. Cada pedido que aparece num terminal ganha um id novo, que
//     vale enquanto ESSE pedido fica na tela: qualquer tela sem ele, ou com outro texto,
//     encerra o id. Assim dois pedidos seguidos com o mesmo comando têm ids diferentes, e uma
//     resposta atrasada, repetida ou de outro aparelho não serve para o seguinte.
//
// Responder: {"op":"menu_pick","pane_id":N,"kind":"allow"|"deny"|"option","data":"rótulo","id":"…"}.
// O PC pede uma tela nova à ponte, confere o id, leva o cursor até a opção, confere de novo
// (id e cursor) e só então manda o Enter. Um id aceita uma resposta só.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type agentPerm struct {
	// Safe: reconhecido com segurança; só assim há Permitir e Negar
	Safe bool `json:"safe"`
	// Tool: a primeira linha da caixa ("Bash command", "Edit file")
	Tool string `json:"tool,omitempty"`
	// Body: o que será permitido, linha a linha, como está na tela
	Body []string `json:"body,omitempty"`
	// Allow, Deny: posição em Options. Deny -1 = a caixa não tem "No": negar é o Esc
	Allow int `json:"allow"`
	Deny  int `json:"deny"`
}

var (
	permQuestion = regexp.MustCompile(`(?i)^(?:do you want to|would you like to)\b`)
	permNo       = regexp.MustCompile(`(?i)^no(?:$|[,.]|\s+\()`)
	permEsc      = regexp.MustCompile(`(?i)\besc\b\s+to\s+(?:cancel|reject|deny)`)
	// o agente encurtou o texto: o que será permitido não está todo na tela
	permHidden = regexp.MustCompile(`(?i)(?:^\s*(?:…|\.{3})\s*\+?\s*\d+\s+(?:more\s+)?lines?\b|\bctrl\+\w to (?:expand|view|see|show)\b)`)
)

// claudePermission: completa m quando ele é um pedido de permissão. top = primeira linha das
// opções, sel = linha do cursor.
func claudePermission(m *agentMenu, lines []scrLine, plain []string, top, sel int) {
	border := -1
	for i := top - 1; i >= 0; i-- {
		if permBorder(lines[i]) {
			border = i
			break
		}
	}
	// a pergunta: a linha logo acima das opções, que pode quebrar em várias
	end := top - 1
	for end > border && lines[end].indent() < 0 {
		end--
	}
	ask := -1
	for i := end; i > border && end-i < 6 && lines[i].indent() >= 0; i-- {
		if permQuestion.MatchString(strings.TrimSpace(plain[i])) {
			ask = i
			break
		}
	}
	if ask >= 0 {
		var parts []string
		for i := ask; i <= end; i++ {
			parts = append(parts, strings.TrimSpace(plain[i]))
		}
		if q := strings.Join(parts, " "); strings.HasSuffix(q, "?") && claudeMenuPerm.MatchString(q) {
			m.Kind, m.Question = "permission", q
		} else {
			ask = -1
		}
	}
	if m.Kind != "permission" {
		return
	}
	for _, o := range m.Options { // pergunta do agente à pessoa (AskUserQuestion), não permissão
		if claudeMenuCheck.MatchString(o.Label) || strings.HasPrefix(strings.ToLower(o.Label), "type something") {
			m.Kind = "menu"
			return
		}
	}
	p := &agentPerm{Allow: -1, Deny: -1}
	m.Perm = p
	m.sig = permSig(m, plain[border+1:top])
	for i := range m.Options {
		m.Options[i].Label = visibleText(m.Options[i].Label)
		m.Options[i].Detail = visibleText(m.Options[i].Detail)
	}
	m.Question = visibleText(m.Question)
	if border < 0 || ask < 0 || !cursorHighlighted(lines[sel]) {
		return
	}
	first := border + 1
	for first < ask && lines[first].indent() < 0 {
		first++
	}
	if first >= ask {
		return
	}
	// o título da caixa: negrito, na cor da borda (texto do comando não tem essa forma)
	if c, _ := lines[first].firstCell(); !c.bold || c.fg != lines[border][0].fg {
		return
	}
	p.Tool = visibleText(strings.TrimSpace(plain[first]))
	m.Title = p.Tool
	hidden := false
	p.Body, hidden = permBody(lines[first+1:ask], plain[first+1:ask])
	if hidden || len(p.Body) == 0 || m.MoreAbove > 0 || m.MoreBelow > 0 {
		return
	}
	seen := map[string]bool{}
	for i, o := range m.Options {
		if o.Num != i+1 || seen[o.Label] {
			return
		}
		seen[o.Label] = true
		switch {
		case strings.EqualFold(o.Label, "yes") && o.Detail == "":
			if p.Allow >= 0 {
				return
			}
			p.Allow = i
		case permNo.MatchString(o.Label):
			if p.Deny >= 0 {
				return
			}
			p.Deny = i
		}
	}
	esc := permEsc.MatchString(m.Hint) || (p.Deny >= 0 && strings.Contains(strings.ToLower(m.Options[p.Deny].Label), "(esc)"))
	p.Safe = p.Allow >= 0 && esc
}

// permBorder: a borda de cima da caixa: ─ desde a coluna 0, com cor. O conteúdo da caixa vem
// sempre recuado, então uma régua dentro do comando ou do arquivo não passa por borda.
func permBorder(l scrLine) bool {
	if len(l) < 6 || l[0].fg == "" {
		return false
	}
	for _, c := range l {
		if c.r != '─' && c.r != ' ' {
			return false
		}
	}
	return l[0].r == '─' && l[5].r == '─'
}

// permBody: as linhas entre o título e a pergunta, sem as réguas pontilhadas e sem o recuo comum.
func permBody(lines []scrLine, plain []string) (body []string, hidden bool) {
	min := -1
	var kept []string
	for i, l := range lines {
		ind := l.indent()
		if ind == 0 && claudeMenuRule.MatchString(plain[i]) {
			continue
		}
		if ind >= 0 && (min < 0 || ind < min) {
			min = ind
		}
		if permHidden.MatchString(plain[i]) {
			hidden = true
		}
		kept = append(kept, plain[i])
	}
	for _, s := range kept {
		if r := []rune(s); min > 0 && len(r) >= min {
			s = string(r[min:])
		}
		s = visibleText(s)
		if s == "" && (len(body) == 0 || body[len(body)-1] == "") {
			continue
		}
		body = append(body, s)
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	return body, hidden
}

// visibleText: caracteres que não aparecem ou invertem a leitura viram \uXXXX, para o cartão
// não mostrar um comando diferente do que será executado.
func visibleText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x061c, r == 0x00ad, r >= 0x200b && r <= 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2060 && r <= 0x2069, r == 0xfeff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// permSig: o conteúdo do pedido (sem o cursor, que anda).
func permSig(m *agentMenu, text []string) string {
	b, _ := json.Marshal([]any{m.Question, text, m.Options})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// --- identificação ---------------------------------------------------------------

type permEntry struct {
	sig   string
	id    string
	spent bool // já recebeu uma resposta
}

// issuePermLocked: põe no menu o id do pedido (h.mu preso; m é o menu da tela atual).
func (h *hub) issuePermLocked(pane int, m *agentMenu) {
	if m == nil || m.Kind != "permission" {
		delete(h.perms, pane)
		return
	}
	e := h.perms[pane]
	if e == nil || e.sig != m.sig {
		var nonce [9]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			delete(h.perms, pane) // sem id não há resposta
			return
		}
		e = &permEntry{sig: m.sig, id: m.sig[:12] + "-" + hex.EncodeToString(nonce[:])}
		if h.perms == nil {
			h.perms = map[int]*permEntry{}
		}
		h.perms[pane] = e
	}
	m.ID, m.Answered = e.id, e.spent
}

// permScreenLocked: chegou uma tela. Só custa alguma coisa com um pedido em aberto (a tela
// quase não muda nessa hora).
func (h *hub) permScreenLocked(pane int, raw []byte) {
	if h.screenSeq == nil {
		h.screenSeq = map[int]uint64{}
	}
	h.screenSeq[pane]++
	e := h.perms[pane]
	if e == nil {
		return
	}
	m, err := menuOfScreen(h.paneAgentMap[pane], raw)
	if err != nil || m == nil || m.sig != e.sig {
		delete(h.perms, pane)
	}
}

func (h *hub) spendPerm(pane int, id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if e := h.perms[pane]; e != nil && e.id == id {
		e.spent = true
	}
}

// --- responder -------------------------------------------------------------------

var (
	errPermGone     = errors.New("O pedido não está mais na tela. Nada foi respondido.")
	errPermChanged  = errors.New("O pedido na tela é outro. Nada foi respondido; confira o novo pedido.")
	errPermAnswered = errors.New("Este pedido já foi respondido. Se ele continua na tela, responda no terminal.")
	errPermStuck    = errors.New("O cursor não chegou à opção. Nada foi confirmado; responda no terminal.")
	errPermStale    = errors.New("O PC não conseguiu reler a tela do terminal. Nada foi respondido.")
	errPermNoID     = errors.New("O agente pede permissão. Recarregue a página para responder por aqui, ou responda no terminal.")
	errPermUnsure   = errors.New("O Studio não reconheceu este pedido com segurança. Responda no terminal.")
)

// freshScreen: espera uma tela nova deste terminal (o "watch" repetido faz a ponte mandar
// todas de novo), para não responder com base numa tela parada.
func (h *hub) freshScreen(pane int, limit time.Duration) error {
	if h.bridge == nil {
		return nil // testes
	}
	h.mu.Lock()
	before := h.screenSeq[pane]
	h.mu.Unlock()
	if err := h.bridge.write(h.watchRequest()); err != nil {
		return err
	}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		h.mu.Lock()
		now := h.screenSeq[pane]
		h.mu.Unlock()
		if now != before {
			return nil
		}
	}
	return errPermStale
}

// permPick: responde ao pedido id. done = este id não aceita mais resposta.
func (h *hub) permPick(pane int, kind, label, id string, p menuPicker) (done bool, err error) {
	check := func() (*agentMenu, error) {
		m, err := h.currentMenu(pane)
		switch {
		case err != nil:
			return nil, err
		case m == nil || m.Kind != "permission" || m.Perm == nil:
			return nil, errPermGone
		case id == "" || m.ID != id:
			return nil, errPermChanged
		case m.Answered:
			return nil, errPermAnswered
		}
		return m, nil
	}
	fail := func(err error) (bool, error) {
		return errors.Is(err, errPermGone) || errors.Is(err, errPermChanged) || errors.Is(err, errPermAnswered) || errors.Is(err, errPermStuck), err
	}
	if _, err := check(); err != nil {
		return fail(err)
	}
	if err := h.freshScreen(pane, 2*time.Second); err != nil {
		return fail(err)
	}
	m, err := check()
	if err != nil {
		return fail(err)
	}
	confirm := "\r"
	switch kind {
	case "allow":
		if !m.Perm.Safe {
			return fail(errPermUnsure)
		}
		label = m.Options[m.Perm.Allow].Label
	case "deny":
		if m.Perm.Safe && m.Perm.Deny >= 0 {
			label = m.Options[m.Perm.Deny].Label
		} else {
			confirm = "\x1b"
		}
	default:
		if findOption(m, label) < 0 {
			return fail(errPermChanged)
		}
	}
	if confirm == "\r" {
		moved := false
		keys := p.keys
		p.menu = check
		p.once = true
		p.keys = func(k string) error { moved = true; return keys(k) }
		moveErr := p.moveTo(label)
		m, err := check()
		if err == nil && (moveErr != nil || findOption(m, label) != m.Selected) {
			err = errPermStuck
		}
		if err != nil {
			if moved {
				h.spendPerm(pane, id) // setas ainda a caminho mudariam a próxima escolha
			}
			return fail(err)
		}
		p.keys = keys
	}
	h.spendPerm(pane, id) // antes da tecla: nem um erro na escrita permite mandar duas
	return true, p.keys(confirm)
}
