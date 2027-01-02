package iachat

import (
	"context"
	"strings"
	"time"
)

// Ids das origens do programa oficial. O prefixo separa dos provedores por chave de API.
const (
	PrefixPlan = "conta-"
	PrefixKey  = "studio-"
)

func progID(id string) bool {
	return strings.HasPrefix(id, PrefixPlan) || strings.HasPrefix(id, PrefixKey)
}

// providers: as contas e os provedores deste PC primeiro, depois os de chave de API.
func (e *Engine) providers() []*Provider {
	var out []*Provider
	if e.d.Sources != nil {
		for _, s := range e.d.Sources() {
			if progID(s.ID) {
				out = append(out, sourceProvider(s))
			}
		}
	}
	for i := range providers {
		out = append(out, &providers[i])
	}
	return out
}

func sourceProvider(s Source) *Provider {
	// a versão 2 obriga o app a mostrar os avisos
	return &Provider{ID: s.ID, Name: s.Name, Company: s.Company, Privacy: s.Privacy, Spend: s.Spend, Models: s.Models, Notices: s.Notices, Consent: 2, src: &s}
}

func (e *Engine) provider(id string) *Provider {
	if !progID(id) {
		return providerOf(id)
	}
	for _, p := range e.providers() {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (e *Engine) keyOf(p *Provider) string {
	if p.src != nil {
		return ""
	}
	return e.d.Key(p.ID)
}

// Arrive: o aparelho leu uma conversa, ou seja, a pessoa está nela. Ao entrar, o programa da origem já fica
// aberto, sem mandar nada a ninguém; enquanto as leituras continuam, ele não fecha.
func (e *Engine) Arrive(device, conv string) {
	if !idRe.MatchString(conv) || !e.pool.arrive(conv) {
		return
	}
	e.mu.Lock()
	prov, model := "", ""
	if s, ok := e.list[conv]; ok {
		prov, model = s.Provider, s.Model
	} else { // conversa nova: o app começa com o último modelo usado, ou com o primeiro da lista
		var last int64
		for _, s := range e.list {
			if s.Updated > last {
				last, prov, model = s.Updated, s.Provider, s.Model
			}
		}
		if prov == "" {
			for _, p := range e.providers() {
				if e.usable(p) == "" && len(p.Models) > 0 {
					prov, model = p.ID, p.Models[0].ID
					break
				}
			}
		}
	}
	var p *Provider
	if progID(prov) && e.cfg.On && !e.isDeleted(conv) {
		p = e.provider(prov)
	}
	ok := p != nil && e.usable(p) == "" && e.hasConsent(device, prov)
	e.mu.Unlock()
	if !ok {
		return
	}
	if m := p.model(model); m != nil {
		e.pool.take(conv, p, m, nil, true)
	}
}

// Close encerra os programas abertos.
func (e *Engine) Close() { e.pool.shut() }

// Probe: o que o programa diz de si, sem mandar mensagem nem gastar cota.
type Probe struct {
	Models []Model
	Why    string    // por que não dá para usar; "" = dá
	Empty  time.Time // cota acabada até esta hora
}

// probe abre o programa só para perguntar.
func probe(ctx context.Context, c Command, f func(*proc) error) error {
	p, err := startProc(c)
	if err != nil {
		return err
	}
	defer p.close()
	return f(p)
}

// ProbeClaude: a conta logada e os modelos que ela oferece.
func ProbeClaude(ctx context.Context, c Command) (out Probe, err error) {
	err = probe(ctx, c, func(p *proc) error {
		h, err := claudeHi(ctx, p)
		if err != nil {
			return err
		}
		if !h.signedIn() {
			out.Why = "Sem login. Abra o Claude no PC e entre na sua conta."
			return nil
		}
		out.Models = claudeModels(h.Models)
		return nil
	})
	return out, err
}

// claudeModels: a ordem do programa, com o recomendado na frente. O id é o apelido ("opus"), que continua
// valendo quando sai uma versão nova.
func claudeModels(in []claudeModel) []Model {
	first := ""
	for _, m := range in {
		if m.Value == "default" {
			first = m.Resolved
		}
	}
	var out []Model
	for _, m := range in {
		if m.Value == "default" || m.Value == "" {
			continue
		}
		v := Model{ID: m.Value, Name: m.Name}
		// "Opus 5.6 · For complex work": a versão só vem na descrição
		if full, _, ok := strings.Cut(m.About, " · "); ok && strings.HasPrefix(full, m.Name) && len(full) < 40 {
			v.Name = full
		}
		if m.Effort && hasStr(m.Levels, "medium") {
			v.Effort = "medium" // o padrão do programa é para programar: pensa mais e demora a começar
		}
		if m.Resolved == first && first != "" {
			out, first = append([]Model{v}, out...), ""
			continue
		}
		out = append(out, v)
	}
	return out
}

func hasStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// ProbeCodex: a conta logada, os modelos e a cota.
func ProbeCodex(ctx context.Context, c Command) (out Probe, err error) {
	err = probe(ctx, c, func(p *proc) error {
		w, err := codexHi(ctx, p)
		if err != nil {
			return err
		}
		var acc struct {
			Account *struct {
				Type string `json:"type"`
			} `json:"account"`
		}
		if err := w.call(ctx, "account/read", map[string]any{"refreshToken": false}, &acc, nil); err != nil {
			return err
		}
		switch {
		case acc.Account == nil:
			out.Why = "Sem login. Abra o Codex no PC e entre com a sua conta do ChatGPT."
			return nil
		case acc.Account.Type != "chatgpt":
			out.Why = "O Codex deste PC usa chave de API, e não a conta do ChatGPT."
			return nil
		}
		var list struct {
			Data []struct {
				Model   string `json:"model"`
				Name    string `json:"displayName"`
				Hidden  bool   `json:"hidden"`
				Default bool   `json:"isDefault"`
				Effort  string `json:"defaultReasoningEffort"`
			} `json:"data"`
		}
		if err := w.call(ctx, "model/list", map[string]any{}, &list, nil); err != nil {
			return err
		}
		for _, m := range list.Data {
			if m.Hidden {
				continue
			}
			v := Model{ID: m.Model, Name: m.Name, Effort: m.Effort}
			if m.Default {
				out.Models = append([]Model{v}, out.Models...)
			} else {
				out.Models = append(out.Models, v)
			}
		}
		var lim struct {
			Limits codexLimits `json:"rateLimits"`
		}
		if w.call(ctx, "account/rateLimits/read", nil, &lim, nil) == nil { // sem isto, a cota só aparece no envio
			if until, full := lim.Limits.full(); full {
				out.Empty = until
			}
		}
		return nil
	})
	return out, err
}

// NoteEmpty: a origem está sem cota até esta hora (zero = voltou).
func (e *Engine) NoteEmpty(id string, until time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if until.IsZero() {
		delete(e.empty, id)
		return
	}
	e.empty[id] = until
}
