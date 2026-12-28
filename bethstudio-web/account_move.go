package main

// account_move.go — a tela de troca de conta do Claude Code 2.1.358: a conversa começou
// numa conta e o Claude está noutra.
//
//	Continue this session as nova@exemplo?
//	Started as    antiga@exemplo
//	Using         nova@exemplo
//	  Continue
//	  Continue, and don't ask again for nova@exemplo
//	  Change login
//	  Exit Claude Code
//
// O título, a ordem das opções e a existência do "Continue" simples NÃO foram vistos num
// terminal: os textos vêm das cadeias do claude.exe. Por isso a detecção é por texto.
//
// Duas opções respondem a ela, ambas desligadas por padrão:
//   - "Ao trocar de conta, continuar e não perguntar mais" (agent_resume.account_keep):
//     qualquer terminal com Claude, pelo vigia de limit_continue.go. Escolhe "don't ask
//     again"; sem ela, "Continue".
//   - "Ao retomar, aceitar copiar…" (account_copy.go), só nos terminais que o Studio
//     retomou: escolhe só o "Continue" simples. Quem ligou só esta não aceitou gravar "não
//     perguntar mais".
//
// Nunca "Change login" nem "Exit". Se a conta em uso é uma chave de API (cobrada por
// consumo), nenhuma das duas responde: a pessoa decide. As contas não vão para log nem aviso.

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	accountMoveHeadRe   = regexp.MustCompile(`(?i)\bcontinue this session as\b|^started as\b`)
	accountMoveAlwaysRe = regexp.MustCompile(`(?i)^continue, and don['’]t ask again for \S`)
	accountMoveSideRe   = regexp.MustCompile(`(?i)^(?:change login|exit claude code)$`)
	accountMoveKeyRe    = regexp.MustCompile(`(?i)^(?:using|continue this session as)\b.*\bapi key\b`)
)

type accountMove struct {
	Seen   bool
	Always string // "Continue, and don't ask again for …" ("" = não está na tela)
	Once   string // "Continue"
	APIKey bool   // a conta em uso é uma chave de API
}

func claudeAccountMove(m *agentMenu) accountMove {
	if m == nil || accountCopyStep(m).Stage > 0 {
		return accountMove{}
	}
	var mv accountMove
	head := false
	for _, h := range append([]string{m.Title, m.Question}, m.Context...) {
		h = strings.TrimSpace(h)
		head = head || accountMoveHeadRe.MatchString(h)
		mv.APIKey = mv.APIKey || accountMoveKeyRe.MatchString(h)
	}
	if !head {
		return accountMove{}
	}
	always, once, side := 0, 0, false
	for _, o := range m.Options {
		l := strings.TrimSpace(o.Label)
		switch {
		// terminal estreito: o fim do rótulo vem como continuação da linha
		case strings.HasPrefix(strings.ToLower(l), "continue, and don") && accountMoveAlwaysRe.MatchString(l+" "+strings.TrimSpace(o.Detail)):
			mv.Always = o.Label
			always++
		case strings.EqualFold(l, "continue"):
			mv.Once = o.Label
			once++
		case accountMoveSideRe.MatchString(l):
			side = true
		}
	}
	if always != 1 {
		mv.Always = ""
	}
	if once != 1 || !side { // um "Continue" sozinho pode ser de outra pergunta
		mv.Once = ""
	}
	mv.Seen = mv.Always != "" || mv.Once != ""
	if !mv.Seen {
		return accountMove{}
	}
	return mv
}

// choice: o que a opção "continuar e não perguntar mais" escolhe, ou por que não escolhe.
func (mv accountMove) choice() (label, why string) {
	switch {
	case mv.APIKey:
		return "", limWhyAPIKey
	case mv.Always != "":
		return mv.Always, ""
	case mv.Once != "":
		return mv.Once, ""
	}
	return "", limWhyNoContinue
}

// handleMove: a tela nova num terminal que o Studio retomou, com a opção antiga ligada.
func (w *acctWatch) handleMove(pane int, p *acctPane, mv accountMove, now time.Time) {
	if !w.d.enabled() || now.After(p.pickUntil) || (w.d.keep != nil && w.d.keep()) {
		return
	}
	giveUp := func(why string) {
		w.drop(pane)
		w.d.logf("CONTA continuar pane=%d origem=%s resultado=nao_escolheu motivo=%s", pane, p.source, why)
		w.d.warn("Conversa parada na troca de conta",
			fmt.Sprintf("O terminal #%d pergunta se continua a conversa na conta em uso e o Studio não respondeu (%s). Responda no terminal.", pane, why))
	}
	switch {
	case mv.APIKey:
		giveUp(limWhyAPIKey)
		return
	case mv.Once == "":
		giveUp("só há a opção de não perguntar mais, que esta configuração não aceita")
		return
	}
	mu, _ := menuLocks.LoadOrStore(pane, &sync.Mutex{})
	lock := mu.(*sync.Mutex)
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	if err := w.picker(pane).pick(mv.Once); err != nil {
		p.fails[3]++
		if p.fails[3] >= accountCopyTries {
			giveUp(redactText(err.Error()))
		}
		return
	}
	w.d.logf("CONTA continuar pane=%d origem=%s resultado=ok", pane, p.source)
	w.d.life(fmt.Sprintf("conta: terminal #%d, conversa continuada na conta em uso (%s)", pane, p.source))
}
