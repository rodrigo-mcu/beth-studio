package main

// claude_studio_thinking.go — o raciocínio no modo direto, com um servidor que não entende o
// "adaptive" do Claude Code (fixedThinking) e por isso responde sem raciocinar.
//
// O Claude Code só manda um limite fixo para o Sonnet 4.6 e o Opus 4.6. Com modelOverrides ele trata
// o modelo do provedor como um desses dois, e CLAUDE_CODE_DISABLE_ADAPTIVE_THINKING e
// MAX_THINKING_TOKENS passam a valer; o nome que vai ao servidor não muda (visto na 2.1.358). Em troca,
// a janela passa a ser a deles, 200 mil: por isso os nomes levam [1m], que o Claude tira ao enviar, e
// um modelo com outra janela fica sem o ajuste.

import (
	"encoding/json"
	"strconv"
	"strings"
)

const (
	cstThinkMain  = "claude-sonnet-4-6"
	cstThinkOther = "claude-opus-4-6" // o modelo do Opus, quando é outro
	cstThink1M    = "[1m]"
	cstThinkMax   = 8192
)

// cstFixedThinking: pelo servidor, como cstNoToolSearch.
func cstFixedThinking(p cstProvider) bool {
	for _, c := range cstCatalog {
		if c.fixedThinking && cstHost(c.BaseURL) == cstHost(p.BaseURL) {
			return true
		}
	}
	return false
}

// cstThinkWanted: a janela tem de ser de 1 milhão (a que o Claude supõe quando não há número), e a
// resposta precisa de espaço além do raciocínio.
func cstThinkWanted(p cstProvider) bool {
	return cstFixedThinking(p) && p.full().Main != "" && (p.Context == 0 || p.Context >= 1_000_000) && (p.Output == 0 || p.Output >= 2*cstThinkMax)
}

func cstThinkName(n string) string {
	if n == "" || strings.HasSuffix(strings.ToLower(n), cstThink1M) {
		return n
	}
	return n + cstThink1M
}

// cstThinkModels: os modelos como vão no perfil.
func cstThinkModels(p cstProvider) (cstModels, bool) {
	m := p.full()
	if !cstThinkWanted(p) {
		return m, false
	}
	on := map[string]bool{m.Main: true, m.Opus: true}
	for _, n := range []*string{&m.Main, &m.Opus, &m.Sonnet, &m.Haiku, &m.Fable, &m.Small} {
		if on[*n] {
			*n = cstThinkName(*n)
		}
	}
	return m, true
}

// cstThinkSet liga o ajuste. O limite que a pessoa já tinha posto fica.
func cstThinkSet(o, e *jsonObj, p cstProvider) {
	m := p.full()
	ov, err := parseJSONObj(o.vals["modelOverrides"])
	if err != nil {
		ov = &jsonObj{vals: map[string]json.RawMessage{}}
	}
	ov.setStr(cstThinkMain, m.Main)
	if m.Opus != m.Main {
		ov.setStr(cstThinkOther, m.Opus)
	}
	o.set("modelOverrides", ov.bytes())
	e.setStr(envFixed, "1")
	if e.str(envBudget) == "" {
		e.setStr(envBudget, strconv.Itoa(cstThinkMax))
	}
}

func cstThinkOn(o, e *jsonObj) (*jsonObj, bool) {
	ov, err := parseJSONObj(o.vals["modelOverrides"])
	return ov, err == nil && ov.str(cstThinkMain) != "" && e.str(envFixed) == "1" && cstFixedThinking(cstProvider{BaseURL: e.str(envBase)})
}

// cstThinkClear tira o que cstThinkSet pôs, antes de gravar outro provedor.
func cstThinkClear(o, e *jsonObj) {
	ov, on := cstThinkOn(o, e)
	if !on {
		return
	}
	ov.del(cstThinkMain)
	ov.del(cstThinkOther)
	if len(ov.keys) == 0 {
		o.del("modelOverrides")
	} else {
		o.set("modelOverrides", ov.bytes())
	}
	e.setStr(envFixed, "")
	if e.str(envBudget) == strconv.Itoa(cstThinkMax) {
		e.setStr(envBudget, "")
	}
}

// cstThinkRead devolve aos modelos lidos do perfil o nome do cadastro.
func cstThinkRead(o, e *jsonObj, c *cstCfg) {
	ov, on := cstThinkOn(o, e)
	if c.Thinking = on; !on {
		return
	}
	for _, n := range []*string{&c.Main, &c.Opus, &c.Sonnet, &c.Haiku, &c.Fable, &c.Small, &c.Pinned} {
		for _, k := range []string{cstThinkMain, cstThinkOther} {
			if v := ov.str(k); v != "" && *n == v+cstThink1M {
				*n = v
			}
		}
	}
}

// cstThinkPicker: a lista do /model com os mesmos nomes; o nome puro valeria uma janela de 200 mil.
func cstThinkPicker(p cstProvider, think bool) json.RawMessage {
	raw := cstPicker(p)
	o, err := parseJSONObj(raw)
	if !think || err != nil {
		return raw
	}
	m := p.full()
	if l, ok := rtrEach(o.vals["options"], func(r *jsonObj) bool {
		n := r.str("model")
		if n != m.Main && n != m.Opus || cstThinkName(n) == n {
			return false
		}
		r.setStr("model", cstThinkName(n))
		return true
	}); ok {
		o.vals["options"] = l
	}
	return o.bytes()
}
