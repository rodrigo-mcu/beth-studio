package main

// claude_studio_compact.go — "Compactar ao chegar em": com quantos tokens o Claude Code resume a
// conversa sozinho, por provedor.
//
// Vai na chave autoCompactWindow do settings.json, e não em CLAUDE_CODE_AUTO_COMPACT_WINDOW: a variável
// desligaria o comando /autocompact. O que a pessoa escolhe com ele fica em modelSettings, que aqui não é
// tocado e vence esta chave naquele modelo
// (https://code.claude.com/docs/en/model-config.md, "Set the auto-compact window").
//
// O Claude Code (2.1.358) só lê a chave ao abrir: uma sessão já aberta fica com o número de antes.
//
// envCompactMark guarda, no mesmo arquivo, o número que o Studio pôs e o que estava antes ("800000:500000"):
// ao trocar ou tirar o provedor, o valor da pessoa volta. O Claude Code não usa essa variável.

import (
	"errors"
	"strconv"
	"strings"
)

const (
	cstCompactKey  = "autoCompactWindow"
	envCompactMark = "BETHSTUDIO_AUTO_COMPACT"

	cstCompactMin   = 100_000 // o menor que o Claude Code aceita
	cstCompactCheap = 800_000 // Compute Cheap
)

// cstCompactFor: o número que vale, dentro do contexto do modelo; 0 = o padrão do Claude Code.
func cstCompactFor(n, context int) int {
	if context > 0 {
		n = min(n, context)
	}
	if n < cstCompactMin {
		return 0
	}
	return n
}

func cstCompactOK(n, context int) error {
	switch {
	case n == 0:
		return nil
	case n < cstCompactMin:
		return errors.New("em Compactar ao chegar em, o mínimo é 100000 tokens. Deixe em branco para usar o padrão do Claude")
	case context > 0 && n > context:
		return errors.New("em Compactar ao chegar em, o número não pode passar do contexto. Deixe em branco para usar o padrão do Claude")
	case n > 20_000_000:
		return errors.New("em Compactar ao chegar em, use o número de tokens ou deixe em branco")
	}
	return nil
}

// sameModels: os mesmos modelos e limites. Mudar só o Compact não pede outro teste nem outra lista do
// /model, e não faz do perfil um provedor diferente.
func (m cstModels) sameModels(o cstModels) bool {
	m.Compact, o.Compact = 0, 0
	return m == o
}

func cstCompactMark(e *jsonObj) (ours, was string) {
	ours, was, _ = strings.Cut(e.str(envCompactMark), ":")
	return ours, was
}

// cstCompactRead: o número que o Studio pôs no perfil. Um que a pessoa escreveu não é do provedor.
func cstCompactRead(e *jsonObj) int {
	ours, _ := cstCompactMark(e)
	n, _ := strconv.Atoi(ours)
	return n
}

// cstCompactSet põe o número do provedor (0 = nenhum) e devolve à pessoa o que era dela. Um valor
// escrito por cima do nosso é dela, e fica até o número do provedor mudar.
func cstCompactSet(o, e *jsonObj, n int) {
	ours, was := cstCompactMark(e)
	num := ""
	if n > 0 {
		num = strconv.Itoa(n)
	}
	if ours == num {
		return
	}
	if ours != "" {
		if string(o.vals[cstCompactKey]) == ours {
			if was == "" {
				o.del(cstCompactKey)
			} else {
				o.set(cstCompactKey, []byte(was))
			}
		}
		e.del(envCompactMark)
	}
	if num != "" {
		e.setStr(envCompactMark, num+":"+string(o.vals[cstCompactKey]))
		o.set(cstCompactKey, []byte(num))
	}
}

// cstMigrateCompact dá ao provedor já cadastrado o número que o catálogo tem para o servidor dele (hoje, só
// o Compute Cheap). Uma vez por provedor: depois disto, ou de salvar o cadastro, vale o que estiver nele,
// também vazio.
func cstMigrateCompact() {
	todo := func(p *cstProvider) int {
		for _, c := range cstCatalog {
			if c.Compact > 0 && !p.CompactSeen && cstHost(c.BaseURL) == cstHost(p.BaseURL) {
				return c.Compact
			}
		}
		return 0
	}
	d, err := cst.load()
	if err != nil {
		return
	}
	any := false
	for i := range d.Providers {
		any = any || todo(&d.Providers[i]) > 0
	}
	if !any {
		return
	}
	if err := cst.change(func(d *cstStoreData) error {
		for i := range d.Providers {
			p := &d.Providers[i]
			n := todo(p)
			if n == 0 {
				continue
			}
			p.CompactSeen = true
			if p.Compact == 0 && (p.Context == 0 || p.Context >= n) { // um modelo menor fica no padrão do Claude
				p.Compact = n
			}
		}
		return nil
	}); err == nil {
		eventsLog.note("studio", "CLAUDE_STUDIO compactar: número do catálogo posto no cadastro")
	}
}

// rtrCompact: o número de um modelo do Router. O perfil é um só e não muda quando o Router troca de
// provedor; por isso vale o do modelo ou, sem ele, o menor entre os provedores ligados nele, em qualquer
// ordem: assim a conversa cabe em quem assumir.
func rtrCompact(m *rtrModel, provs []cstProvider) int {
	if m == nil {
		return 0
	}
	n := m.Compact
	if n == 0 {
		for _, r := range m.Routes {
			for _, p := range provs {
				if c := p.full().Compact; p.ID == r.Provider && !r.Off && c > 0 && (n == 0 || c < n) {
					n = c
				}
			}
		}
	}
	return cstCompactFor(n, m.Context)
}
