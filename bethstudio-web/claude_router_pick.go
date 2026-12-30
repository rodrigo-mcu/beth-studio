package main

// claude_router_pick.go — quais modelos aparecem no /model: a pessoa marca pelo nome publicado, e o
// Router põe na fila todos os provedores que têm aquele nome. Um provedor que passa a publicar o nome
// depois entra sozinho no fim da fila. Só nomes idênticos, sem diferença de maiúsculas; os parecidos
// continuam sendo perguntados (suggestions).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"bethstudio-web/internal/openaibridge"
)

// rtrOut fica no lugar do nome em rtrCfg.Ignored: a pessoa tirou este provedor da fila.
const rtrOut = "*"

// errRtrSame: nada mudou, e rtrChange não grava.
var errRtrSame = errors.New("nada mudou")

// rtrUnseen: "modelo|provedor" que entrou sozinho e que nenhuma tela mostrou ainda. Uma edição sem ele não
// quer dizer que a pessoa o tirou. Protegido por rtrMu.
var rtrUnseen = map[string]bool{}

// names: os nomes que identificam o modelo: o id e o nome em cada provedor.
func (m *rtrModel) names() []string {
	out := []string{m.ID}
	for _, r := range m.Routes {
		out = append(out, r.Model)
	}
	return out
}

func (m *rtrModel) named(name string) bool {
	for _, n := range m.names() {
		if rtrSame(n, name) {
			return true
		}
	}
	return false
}

func (m *rtrModel) has(provider string) bool {
	for _, r := range m.Routes {
		if r.Provider == provider {
			return true
		}
	}
	return false
}

// refuse guarda uma recusa da pessoa; no limite, a mais antiga sai.
func (c *rtrCfg) refuse(g rtrSuggestion) {
	if containsStr(c.Ignored, g.key()) {
		return
	}
	c.Ignored = append(c.Ignored, g.key())
	if n := len(c.Ignored) - 1000; n > 0 {
		c.Ignored = c.Ignored[n:]
	}
}

func (c *rtrCfg) refused(g rtrSuggestion) bool {
	k, out := g.key(), rtrSuggestion{g.Model, g.Provider, rtrOut}.key()
	for _, x := range c.Ignored {
		if strings.EqualFold(x, k) || strings.EqualFold(x, out) {
			return true
		}
	}
	return false
}

// forgive desfaz as recusas sobre os nomes deste modelo; provider "" = de todos.
func (c *rtrCfg) forgive(m *rtrModel, provider string) {
	var keep []string
	for _, x := range c.Ignored {
		f := strings.SplitN(x, "|", 3)
		if len(f) == 3 && strings.EqualFold(f[0], m.ID) && (provider == "" || f[1] == provider) && (f[2] == rtrOut || m.named(f[2])) {
			continue
		}
		keep = append(keep, x)
	}
	c.Ignored = keep
}

// unfit: por que este modelo não serve para conversar; "" = serve, ou o provedor não diz.
func (l rtrList) unfit(name string) string {
	for _, m := range l.Models {
		if rtrSame(m.ID, name) {
			return m.Unfit
		}
	}
	return ""
}

// attach põe no fim da fila os provedores que têm um nome idêntico (only = só estes; nil = todos).
// Quem já atende outro modelo com esse nome fica lá: dois modelos não são fundidos.
func (s *rtrSnap) attach(c *rtrCfg, m *rtrModel, only []string) (added []string) {
	names := m.names()
	for _, p := range s.provs {
		if only != nil && !containsStr(only, p.ID) || s.keys[p.ID] == "" || m.has(p.ID) || len(m.Routes) >= rtrMaxRoutes {
			continue
		}
		for _, name := range names {
			n, ok := rtrHas(p, s.lists[p.ID], name)
			if n = rtrBare(n); !ok || s.lists[p.ID].unfit(n) != "" || c.refused(rtrSuggestion{m.ID, p.ID, n}) || rtrServes(c.Models, p.ID, n) {
				continue
			}
			m.Routes = append(m.Routes, rtrRoute{Provider: p.ID, Model: n})
			added = append(added, p.ID)
			break
		}
	}
	return added
}

const rtrMaxListedOut = 64_000

// limits: o menor contexto e a menor resposta conhecidos entre os provedores da fila; 0 = ninguém diz.
func (s *rtrSnap) limits(m *rtrModel) (context, output int) {
	least := func(v *int, n int) {
		if n > 0 && (*v == 0 || n < *v) {
			*v = n
		}
	}
	for _, r := range m.Routes {
		if p := s.provider(r.Provider); p != nil {
			if _, typed := rtrHas(*p, rtrList{}, r.Model); typed {
				least(&context, p.Context)
				least(&output, p.Output)
			}
		}
		for _, x := range s.lists[r.Provider].Models {
			if rtrSame(x.ID, r.Model) {
				least(&context, x.Context)
				least(&output, x.Output)
				break
			}
		}
	}
	// o teto só serve quando o modelo aceita menos do que o Claude pediria. Um valor grande (384 mil no
	// DeepSeek, o contexto inteiro no Kimi) só tiraria lugar da conversa
	if output > rtrMaxListedOut || context > 0 && output > context/2 {
		output = 0
	}
	return context, output
}

// rtrPickModels: as marcas da lista. add = nomes publicados; remove = ids. Vale tudo ou nada.
func rtrPickModels(add, remove []string) error {
	return rtrChange(func(c *rtrCfg) error {
		s, err := rtrSnapOf(*c)
		if err != nil {
			return err
		}
		var keep []rtrModel
		for _, m := range c.Models {
			if !containsStr(remove, m.ID) {
				keep = append(keep, m)
			}
		}
		c.Models = keep
		for _, name := range add {
			if name = rtrBare(strings.TrimSpace(name)); !cstModelRe.MatchString(name) {
				return errors.New("nome de modelo inválido: use o nome exato que o provedor publica")
			}
			m := c.model(name)
			for i := range c.Models {
				if m == nil && c.Models[i].named(name) {
					m = &c.Models[i]
				}
			}
			isNew := m == nil
			if isNew {
				if len(c.Models) >= rtrMaxModels {
					return fmt.Errorf("no máximo %d modelos no Router. Tire algum antes", rtrMaxModels)
				}
				c.Models = append(c.Models, rtrModel{ID: name})
				m = &c.Models[len(c.Models)-1]
			}
			m.Hidden = false
			c.forgive(m, "")
			s.attach(c, m, nil)
			if !isNew {
				continue
			}
			if len(m.Routes) == 0 {
				return s.whyNone(name)
			}
			m.ID = m.Routes[0].Model
			label := []rune(rtrLabel(m.ID))
			m.Name = rtrFreeName(c, string(label[:min(len(label), 54)])) // com o " (2)", até 60
			m.Context, m.Output = s.limits(m)
		}
		if len(c.visible()) == 0 {
			return errors.New("deixe pelo menos um modelo no /model")
		}
		return nil
	})
}

// whyNone: por que ninguém pode atender um nome marcado.
func (s *rtrSnap) whyNone(name string) error {
	err := fmt.Errorf("nenhum provedor tem o modelo %s. Leia as listas de novo", name)
	for _, p := range s.provs {
		if _, ok := rtrHas(p, s.lists[p.ID], name); !ok {
			continue
		}
		if why := s.lists[p.ID].unfit(name); why != "" {
			return fmt.Errorf("%s não serve para o Claude Code (%s)", name, why)
		}
		err = fmt.Errorf("falta a chave de %s, que tem o modelo %s", p.Name, name)
	}
	return err
}

// rtrAutoJoin: estes provedores acabaram de ter a lista lida, ou de ganhar chave. Entram no fim da fila
// dos modelos do /model com nome idêntico. Diz se algum entrou (o perfil mostra quem atende).
func rtrAutoJoin(ids ...string) bool {
	n := 0
	err := rtrChange(func(c *rtrCfg) error {
		if !c.On || len(ids) == 0 {
			return errRtrSame
		}
		s, err := rtrSnapOf(*c)
		if err != nil {
			return err
		}
		for i := range c.Models {
			m := &c.Models[i]
			if m.Hidden || m.firstRoute() == "" { // todos desligados: a pessoa não quer que ninguém atenda
				continue
			}
			for _, id := range s.attach(c, m, ids) {
				rtrUnseen[m.ID+"|"+id] = true
				n++
			}
		}
		if n == 0 {
			return errRtrSame
		}
		return nil
	})
	if err != nil {
		return false
	}
	eventsLog.note("studio", "CLAUDE_ROUTER mesmo nome em outro provedor: %d entradas no fim da fila", n)
	return true
}

// rtrSeen: a tela já mostra estas filas.
func rtrSeen(ms []rtrModelView) {
	rtrMu.Lock()
	defer rtrMu.Unlock()
	if len(rtrUnseen) == 0 {
		return
	}
	for _, m := range ms {
		for _, r := range m.Routes {
			delete(rtrUnseen, m.ID+"|"+r.Provider)
		}
	}
}

// --- a leitura da lista ----------------------------------------------------------------------

// rtrReading: o provedor recém-salvo já está sendo lido; o laço do Studio não lê de novo.
var rtrReading sync.Map

// rtrRead lê e guarda a lista de um provedor. Uma resposta que chega depois de ele mudar de chave ou de
// endereço não vale.
func rtrRead(ctx context.Context, p cstProvider, key string) bool {
	ms, err := rtrFetchModels(ctx, p, key)
	q, e := cst.provider(p.ID)
	if e != nil || q.KeyRev != p.KeyRev || q.BaseURL != p.BaseURL || q.API != p.API {
		return false
	}
	rtrNoteList(p.ID, ms, err, time.Now())
	return err == nil
}

// rtrDetails completa a lista com o tipo e os limites da lista pública do provedor, quando o catálogo
// conhece uma. Vai sem a chave. Se falhar, valem os detalhes da última vez.
func rtrDetails(ctx context.Context, p cstProvider, ms []rtrListed) {
	c := cstCatalogOf(p)
	if c == nil || c.details == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	more, _, err := rtrFetchList(ctx, c.details, func(h http.Header) { h.Set("User-Agent", "beth-studio") })
	if err != nil {
		more = rtrLoadLists()[p.ID].Models
	}
	by := map[string]rtrListed{}
	for _, m := range more {
		by[strings.ToLower(m.ID)] = m
	}
	for i := range ms {
		if d, ok := by[strings.ToLower(ms[i].ID)]; ok {
			ms[i].Context, ms[i].Output, ms[i].Unfit = max(ms[i].Context, d.Context), max(ms[i].Output, d.Output), firstStr(ms[i].Unfit, d.Unfit)
		}
	}
}

// rtrKnown completa a lista com o que só a documentação do provedor diz (cstCatalogItem.known).
func rtrKnown(p cstProvider, ms []rtrListed) {
	c := cstServerOf(p.BaseURL)
	if c == nil {
		return
	}
	for i := range ms {
		for _, k := range c.known {
			if strings.HasPrefix(strings.ToLower(ms[i].ID), k.ID) {
				ms[i].Context, ms[i].Unfit = max(ms[i].Context, k.Context), firstStr(ms[i].Unfit, k.Unfit)
			}
		}
	}
}

// Os tipos que conversam. "model" é o que a API da Anthropic põe em todos.
var rtrTalks = map[string]bool{"": true, "model": true, "chat": true, "language": true, "llm": true, "text": true}

var rtrKinds = map[string]string{"embedding": "só embedding", "embeddings": "só embedding", "image": "só imagem", "video": "só vídeo", "audio": "só áudio", "speech": "só voz",
	"tts": "só voz", "transcription": "só transcrição", "realtime": "só voz ao vivo", "moderation": "só moderação", "rerank": "só ordenação de textos", "decision": "só decisão, sem conversa"}

// rtrUnfit: por que um modelo da lista não conversa, só pelo que o provedor informa: o tipo, ou os
// formatos em que ele atende. Um campo de outro feitio não diz nada.
func rtrUnfit(kind, api json.RawMessage) string {
	var k string
	_ = json.Unmarshal(kind, &k)
	if k = strings.ToLower(k); !rtrTalks[k] {
		return firstStr(rtrKinds[k], "não conversa")
	}
	var in map[string]map[string]json.RawMessage
	if json.Unmarshal(api, &in) != nil || len(in) == 0 {
		return ""
	}
	for _, f := range []string{"chat-completions", "responses", "messages", "generate-content"} {
		if _, ok := in[f]; ok {
			return ""
		}
	}
	return "não conversa"
}

// rtrFirstModel escolhe o modelo principal de um cadastro sem ele, pela lista do provedor. Só lê: quem
// grava é o cstSave.
func rtrFirstModel(ctx context.Context, p cstProvider, key string) (string, []rtrListed, error) {
	p.Main = "x" // só para conferir o resto antes de mandar a chave
	if err := cstClean(&p); err != nil {
		return "", nil, err
	}
	if key = strings.TrimSpace(key); key != "" {
		if err := cstKeyOK(key); err != nil {
			return "", nil, err
		}
	} else {
		if p.ID == "" {
			return "", nil, errors.New("cole a chave do provedor")
		}
		old, err := cst.provider(p.ID)
		if err != nil {
			return "", nil, err
		}
		if cstHost(old.BaseURL) != cstHost(p.BaseURL) {
			return "", nil, errCstOtherHost
		}
		if key = firstStr(cstKey(p.ID), rtrCopiedKey(p.ID)); key == "" {
			return "", nil, errors.New("este provedor está sem chave. Cole a chave, ou escreva o modelo principal em Avançado")
		}
	}
	ms, err := rtrFetchModels(ctx, p, key)
	if errors.Is(err, errRtrKey) {
		return "", nil, errors.New("o provedor recusou a chave. Confira se ela é desse provedor e ainda vale. Nada foi salvo")
	}
	if err != nil {
		return "", nil, fmt.Errorf("não consegui escolher o modelo pela lista do provedor: %w. Escreva o modelo principal em Avançado", err)
	}
	first := ""
	for _, m := range ms {
		if m.Unfit != "" {
			continue
		}
		if c := cstCatalogOf(p); c != nil && rtrSame(c.Main, m.ID) {
			return c.Main, ms, nil
		}
		if first == "" && openaibridge.TextModel(m.ID) {
			first = m.ID
		}
	}
	if first == "" {
		return "", nil, errors.New("a lista do provedor não tem um modelo de conversa. Escreva o modelo principal em Avançado")
	}
	return first, ms, nil
}
