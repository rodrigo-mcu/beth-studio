package main

// claude_router_api.go — /api/claude-studio/router. Só no PC, como o resto do Claude Studio.
//
//	GET  .../router                        -> rtrView
//	GET  .../router/stats?dias&model&side  -> rtrBoard (o painel; claude_router_board.go)
//	GET  .../router/live                   -> rtrLiveView (quem atende agora; claude_router_live.go)
//	POST .../router/on | off | retry       -> rtrView
//	POST .../router/firewall               -> rtrView (pede a permissão de administrador)
//	POST .../router/apply {side}           -> rtrView (volta a usar o Router num perfil mudado à mão)
//	POST .../router/refresh                -> rtrView (lê de novo os modelos dos provedores)
//	POST .../router/model {model, new}     -> rtrView
//	POST .../router/remove {id}            -> rtrView
//	POST .../router/pick {add, remove}     -> rtrView (as marcas da lista: add = nomes publicados, remove = ids)
//	POST .../router/order {ids}            -> rtrView
//	POST .../router/join | ignore {model, provider, name} -> rtrView (a sugestão "é o mesmo modelo?")
//	POST .../router/auto {auto}            -> rtrView (as opções gerais da troca automática)
//	POST .../router/fit {fit}              -> rtrView (conversa que não cabe mais no provedor: compactar | desligado)
//	POST .../router/loop {loop}            -> rtrView (agente repetindo a mesma chamada: pausar | avisar | desligado)
//	POST .../router/wake {provider, name}  -> rtrView ("Tentar agora": name = o model do descanso)
//	POST .../router/answer {id, provider}  -> rtrView (quem continua com o modelo id)
//	POST .../router/start {side, main, fast}       -> rtrView
//
// Nenhuma resposta leva chave nem o token do Router.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type rtrModelView struct {
	rtrModel
	// Now: quem atende a próxima conversa; "" = ninguém pode agora
	Now string `json:"now"`
	// NowModel: o outro modelo que está respondendo no lugar deste ("" = ele mesmo)
	NowModel string `json:"now_model,omitempty"`
	// Rule: as opções que valem para este modelo, com as gerais no lugar do que não foi escolhido
	Rule rtrAuto `json:"rule"`
	// CompactAuto: o que vale com o campo Compact vazio, pelos provedores do modelo
	CompactAuto int `json:"compact_auto,omitempty"`
}

type rtrSideView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	On    bool   `json:"on"`
	Main  string `json:"main"`
	Fast  string `json:"fast"`
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"` // firewall | fora
	// LastAt: o último pedido que chegou deste lado em 7 dias. Shared (wsl | windows+wsl): a conexão
	// só diz o grupo. Old: há pedidos de antes de o lado ser gravado.
	LastAt int64  `json:"last_at,omitempty"`
	Shared string `json:"shared,omitempty"`
	Old    bool   `json:"old,omitempty"`
}

type rtrListView struct {
	At     int64       `json:"at,omitempty"`
	Error  string      `json:"error,omitempty"`
	NoKey  bool        `json:"no_key,omitempty"`
	Models []rtrListed `json:"models"`
	// Unfit: nome -> por que ele não conversa
	Unfit map[string]string `json:"unfit,omitempty"`
}

type rtrView struct {
	Supported   bool                   `json:"supported"`
	On          bool                   `json:"on"`
	Running     bool                   `json:"running"`
	Error       string                 `json:"error,omitempty"`
	Port        int                    `json:"port,omitempty"`
	Since       int64                  `json:"since,omitempty"`
	Active      int64                  `json:"active"`
	Models      []rtrModelView         `json:"models"`
	Suggestions []rtrSuggestion        `json:"suggestions"`
	Lists       map[string]rtrListView `json:"lists"`
	Sides       []rtrSideView          `json:"sides"`
	// Auto: as opções gerais da troca automática, já com os padrões
	Auto rtrAuto `json:"auto"`
	// Loop: o que fazer com o agente que repete a mesma chamada
	Loop string `json:"loop"`
	// Fit: o que fazer com a conversa que não cabe mais no provedor
	Fit   string        `json:"fit"`
	Rests []rtrRestView `json:"rests"`
	Asks  []rtrAskView  `json:"asks"`
	// News: os últimos avisos dados, o mais novo primeiro
	News []rtrNewsView `json:"news"`
}

func rtrState(ctx context.Context) (rtrView, error) {
	v := rtrView{Supported: rtrSupported, Models: []rtrModelView{}, Suggestions: []rtrSuggestion{}, Lists: map[string]rtrListView{}, Sides: []rtrSideView{},
		Rests: []rtrRestView{}, Asks: []rtrAskView{}, News: []rtrNewsView{}}
	s, err := rtrSnapNow()
	if err != nil {
		return v, err
	}
	if v.On = s.cfg.On; !v.On {
		return v, nil
	}
	v.Port = s.cfg.Port
	_, v.Error = rtrKeep.now()
	if i, err := rtrStatus(ctx, s.cfg.Port, s.token); err == nil {
		v.Running, v.Since, v.Active, v.Error = true, i.Since, i.Active, ""
	}
	mem, now := rtrMemRead(dataDir()), time.Now()
	v.Loop, v.Fit = s.cfg.loop(), s.cfg.fit()
	v.Auto, v.Rests, v.Asks, v.News = s.cfg.auto(nil), s.rests(mem, now), s.asks(mem, now), s.news(mem, now)
	for _, m := range s.cfg.Models {
		x := rtrModelView{rtrModel: m, Rule: s.cfg.auto(&m)}
		auto := m
		auto.Compact = 0
		x.CompactAuto = rtrCompact(&auto, s.provs)
		if k := s.pick(mem, m.ID, "", nil, now); k.T != nil && !k.Last {
			if x.Now = k.T.P.ID; k.T.Logical != m.ID {
				x.NowModel = k.T.Logical
			}
		}
		v.Models = append(v.Models, x)
	}
	rtrSeen(v.Models)
	v.Suggestions = s.suggestions()
	for _, p := range s.provs {
		l := s.lists[p.ID]
		x := rtrListView{At: l.At, Error: l.Err, NoKey: s.keys[p.ID] == "", Models: l.Models}
		for _, n := range p.names() { // o digitado também vale
			if _, ok := rtrHas(cstProvider{}, l, n); !ok {
				x.Models = append([]rtrListed{{ID: rtrBare(n), Context: p.Context}}, x.Models...)
			}
		}
		for _, m := range l.Models {
			if m.Unfit != "" {
				if x.Unfit == nil {
					x.Unfit = map[string]string{}
				}
				x.Unfit[m.ID] = m.Unfit
			}
		}
		v.Lists[p.ID] = x
	}
	last := rtrReader.lastSeen(rtrStatsDir(), now)
	for _, sd := range cstSides(ctx) {
		x := s.cfg.Sides[sd.ID]
		if !sd.Exists && x == nil {
			continue
		}
		m := rtrSideModels(s.cfg, sd.ID)
		w := rtrSideView{ID: sd.ID, Label: sd.Label, On: x != nil && x.Applied, Main: rtrBare(m.Main), Fast: rtrBare(m.full().Haiku)}
		w.LastAt, w.Shared = rtrSideSeen(last, sd)
		w.Old = last[""] > 0
		rtrSideErrs.Lock()
		if e := rtrSideErrs.m[sd.ID]; e != nil {
			w.Error = e.Error()
			var ce *cstError
			if errors.As(e, &ce) {
				w.Code = ce.Code
			}
		}
		rtrSideErrs.Unlock()
		if w.Error == "" && !w.On && !sd.Running {
			w.Error = sd.Label + " está desligado: passa a usar o Router quando for ligado."
		}
		v.Sides = append(v.Sides, w)
	}
	return v, nil
}

// rtrDirectOnly: com o Router ligado, quem escolhe o provedor é ele.
func rtrDirectOnly() error {
	if c, err := rtrLoad(); err == nil && c.On {
		return errors.New("o Beth Studio Router está ligado: escolha o provedor em Modelos, ou desligue o Router")
	}
	return nil
}

// rtrProviderSaved: com o Router ligado, o provedor salvo entra na fila dos modelos que ele tem, e a lista
// dele é lida. Os modelos digitados não vão sozinhos para o /model: a pessoa marca na lista. ms = a lista,
// se acabou de ser lida.
func rtrProviderSaved(id string, ms []rtrListed) {
	c, err := rtrLoad()
	if err != nil || !c.On {
		return
	}
	d, err := cst.load()
	if err != nil {
		return
	}
	p := d.find(id)
	if p == nil {
		return
	}
	_ = rtrChange(func(c *rtrCfg) error { // nem na próxima vez que o Router for ligado
		n := len(c.Seeded)
		for _, name := range p.names() {
			if mark := id + "|" + rtrBare(name); !containsStr(c.Seeded, mark) {
				c.Seeded = append(c.Seeded, mark)
			}
		}
		if len(c.Seeded) == n {
			return errRtrSame
		}
		return nil
	})
	if ms != nil {
		rtrNoteList(id, ms, nil, time.Now())
	}
	rtrAutoJoin(id)
	key := firstStr(cstKey(id), rtrCopiedKey(id))
	read := ms == nil && key != ""
	if read {
		rtrReading.Store(id, true)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if read {
			ok := rtrRead(ctx, *p, key)
			rtrReading.Delete(id)
			if ok {
				rtrAutoJoin(id)
			}
		}
		rtrSyncSides(ctx)
	}()
}

func rtrCopiedKey(id string) string {
	k, _ := secrets.get(rtrKeyCopy(id), nil)
	return k
}

// rtrCanDrop: um provedor de que o Router ou o modo direto ainda precisam não é apagado.
func rtrCanDrop(id string, sides []cstSide) error {
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	for _, s := range sides {
		x := c.Sides[s.ID]
		if x == nil || !x.Applied {
			continue
		}
		if !s.Running {
			return fmt.Errorf("%s está desligado e pode voltar a este provedor: ligue-o e tente de novo", s.Label)
		}
		b, err := s.fs.read(s.Profile + "/" + rtrDirectFile)
		if err != nil {
			return err
		}
		if cfg, err := cstReadCfg(b); err == nil {
			if used, _ := cstImport(s.ID, cfg); used == id {
				return fmt.Errorf("%s volta para este provedor quando o Router for desligado. Desligue o Router e troque de provedor antes de apagar", s.Label)
			}
		}
		main := c.model(rtrBare(rtrSideModels(c, s.ID).Main))
		if main != nil && len(main.Routes) == 1 && main.Routes[0].Provider == id {
			return fmt.Errorf("este é o único provedor de %s, o modelo de início em %s. Escolha outro antes de apagar", main.Name, s.Label)
		}
	}
	return nil
}

// rtrDrop tira um provedor apagado dos modelos do Router.
func rtrDrop(id string) error {
	c, err := rtrLoad()
	if err != nil || len(c.Models) == 0 {
		return err
	}
	_ = secrets.set(rtrKeyCopy(id), "")
	return rtrChange(func(c *rtrCfg) error {
		var ms []rtrModel
		for _, m := range c.Models {
			var rs []rtrRoute
			for _, r := range m.Routes {
				if r.Provider != id {
					rs = append(rs, r)
				}
			}
			if m.Routes = rs; len(rs) > 0 {
				ms = append(ms, m)
			}
		}
		c.Models = ms
		return nil
	})
}

// rtrSaveModel cria ou altera um modelo lógico. O id de um novo é o nome dele no primeiro
// provedor: é o que o Claude manda e o que fica no histórico do /model.
func rtrSaveModel(in rtrModel, isNew bool) error {
	if err := rtrCleanModel(&in); err != nil {
		return err
	}
	d, err := cst.load()
	if err != nil {
		return err
	}
	for _, r := range in.Routes {
		if d.find(r.Provider) == nil {
			return errors.New("esse provedor não existe mais")
		}
	}
	return rtrChange(func(c *rtrCfg) error {
		if isNew {
			in.ID = in.Routes[0].Model
			if c.model(in.ID) != nil {
				in.ID += "@" + in.Routes[0].Provider
			}
			if c.model(in.ID) != nil {
				return errors.New("esse modelo já está na lista")
			}
			if len(c.Models) >= rtrMaxModels {
				return fmt.Errorf("no máximo %d modelos", rtrMaxModels)
			}
			if err := rtrCleanModelAuto(c, &in); err != nil {
				return err
			}
			in.Name = rtrFreeName(c, in.Name)
			c.forgive(&in, "")
			c.Models = append(c.Models, in)
			return nil
		}
		m := c.model(in.ID)
		if m == nil {
			return errors.New("esse modelo não existe mais")
		}
		if err := rtrCleanModelAuto(c, &in); err != nil {
			return err
		}
		for _, o := range c.Models {
			if o.ID != m.ID && strings.EqualFold(o.Name, in.Name) {
				return errors.New("já existe um modelo com esse nome")
			}
		}
		was := *m
		in.ID = m.ID
		*m = in
		back := was.Hidden && !m.Hidden // marcado de novo
		if back {
			c.forgive(m, "")
		}
		for _, r := range was.Routes {
			switch {
			case m.has(r.Provider):
			case rtrUnseen[m.ID+"|"+r.Provider]: // entrou sozinho depois que a tela foi lida
				m.Routes = append(m.Routes, r)
			default:
				c.refuse(rtrSuggestion{m.ID, r.Provider, rtrOut})
			}
		}
		for _, r := range m.Routes {
			c.forgive(m, r.Provider)
		}
		if back {
			s, err := rtrSnapOf(*c)
			if err != nil {
				return err
			}
			s.attach(c, m, nil)
		}
		if in.Hidden && len(c.visible()) == 0 {
			return errors.New("deixe pelo menos um modelo no /model")
		}
		return nil
	})
}

// rtrCleanModelAuto confere as opções de um modelo; nenhuma escolhida = as gerais.
func rtrCleanModelAuto(c *rtrCfg, m *rtrModel) error {
	if m.Auto == nil {
		return nil
	}
	if err := rtrCleanAuto(c, m.Auto, m.ID); err != nil {
		return err
	}
	if *m.Auto == (rtrAuto{}) {
		m.Auto = nil
	}
	return nil
}

func (s *server) serveClaudeRouter(w http.ResponseWriter, r *http.Request, path string) {
	// fechar a janela no meio não interrompe uma gravação
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	fail := func(err error) {
		out := map[string]string{"error": err.Error()}
		var ce *cstError
		if errors.As(err, &ce) {
			out["code"] = ce.Code
		}
		writeJSON(w, http.StatusBadRequest, out)
	}
	reply := func() {
		v, err := rtrState(ctx)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
	if path == "" || path == "/" {
		if r.Method != http.MethodGet {
			http.Error(w, "use GET", http.StatusMethodNotAllowed)
			return
		}
		reply()
		return
	}
	if path == "/live" && r.Method == http.MethodGet {
		serveRtrLive(w, r)
		return
	}
	if path == "/stats" && r.Method == http.MethodGet {
		serveRtrBoard(w, r)
		return
	}
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST application/json"})
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		ID       string          `json:"id"`
		IDs      []string        `json:"ids"`
		Add      []string        `json:"add"`
		Remove   []string        `json:"remove"`
		Side     string          `json:"side"`
		Main     string          `json:"main"`
		Fast     string          `json:"fast"`
		New      bool            `json:"new"`
		Model    json.RawMessage `json:"model"`
		Provider string          `json:"provider"`
		Name     string          `json:"name"`
		Auto     *rtrAuto        `json:"auto"`
		Loop     string          `json:"loop"`
		Fit      string          `json:"fit"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	if c, err := rtrLoad(); err != nil {
		fail(err)
		return
	} else if !c.On && path != "/on" && path != "/off" {
		fail(errors.New("ligue o Beth Studio Router antes"))
		return
	}
	var err error
	sync := false // a lista do /model ou o modelo de início mudou: o perfil também
	switch path {
	case "/on":
		if err = rtrTurnOn(ctx); err == nil {
			go rtrCollect(context.WithoutCancel(ctx), true)
		}
		cstPanesReset()
	case "/off":
		err = rtrTurnOff(ctx)
	case "/retry":
		rtrKeep.lim.Reset()
		err = rtrKeep.ensure(ctx)
	case "/refresh":
		rtrRefreshKeys(ctx)
		rtrCollect(ctx, true)
	case "/firewall":
		err = rtrOpenFirewall(ctx)
		sync = err == nil
	case "/apply":
		var sd cstSide
		if sd, err = cstSideByID(ctx, body.Side); err == nil {
			err = rtrReapply(ctx, sd)
		}
	case "/model":
		var m rtrModel
		if json.Unmarshal(body.Model, &m) != nil {
			err = errors.New("pedido inválido")
			break
		}
		err, sync = rtrSaveModel(m, body.New), true
	case "/pick":
		err, sync = rtrPickModels(body.Add, body.Remove), true
	case "/remove":
		sync = true
		err = rtrChange(func(c *rtrCfg) error {
			if len(c.Models) < 2 {
				return errors.New("deixe pelo menos um modelo")
			}
			for i := range c.Models {
				if c.Models[i].ID == body.ID {
					c.Models = append(c.Models[:i], c.Models[i+1:]...)
					if len(c.visible()) == 0 {
						return errors.New("deixe pelo menos um modelo no /model")
					}
					return nil
				}
			}
			return errors.New("esse modelo não existe mais")
		})
	case "/order":
		sync = true
		err = rtrChange(func(c *rtrCfg) error {
			var out []rtrModel
			seen := map[string]bool{}
			for _, id := range body.IDs {
				if m := c.model(id); m != nil && !seen[m.ID] {
					seen[m.ID] = true
					out = append(out, *m)
				}
			}
			if len(out) != len(c.Models) || len(out) != len(body.IDs) {
				return errors.New("a lista mudou. Tente de novo")
			}
			c.Models = out
			return nil
		})
	case "/join", "/ignore":
		g := rtrSuggestion{Provider: body.Provider, Name: body.Name}
		_ = json.Unmarshal(body.Model, &g.Model)
		var snap *rtrSnap
		if snap, err = rtrSnapNow(); err != nil {
			break
		}
		found := false
		for _, x := range snap.suggestions() {
			found = found || x == g
		}
		if !found {
			err = errors.New("a lista mudou. Tente de novo")
			break
		}
		sync = path == "/join"
		err = rtrChange(func(c *rtrCfg) error {
			if path == "/join" {
				return rtrJoin(c, g)
			}
			c.refuse(g)
			return nil
		})
	case "/auto":
		if body.Auto == nil {
			err = errors.New("pedido inválido")
			break
		}
		err = rtrChange(func(c *rtrCfg) error {
			if err := rtrCleanAuto(c, body.Auto, ""); err != nil {
				return err
			}
			c.Auto = *body.Auto
			return nil
		})
	case "/loop":
		if !containsStr([]string{rtrLoopPause, rtrLoopTell, rtrLoopOff}, body.Loop) {
			err = errors.New("opção desconhecida")
			break
		}
		err = rtrChange(func(c *rtrCfg) error { c.Loop = body.Loop; return nil })
	case "/fit":
		if !containsStr([]string{rtrFitCompact, rtrFitOff}, body.Fit) {
			err = errors.New("opção desconhecida")
			break
		}
		err = rtrChange(func(c *rtrCfg) error { c.Fit = body.Fit; return nil })
	case "/wake":
		err = rtrWake(ctx, body.Provider, body.Name)
	case "/answer":
		err = rtrChoose(ctx, body.ID, body.Provider)
	case "/start":
		sync = true
		err = rtrSetStart(body.Side, body.Main, body.Fast)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	if sync {
		rtrSyncSides(ctx)
	}
	reply()
}

// rtrSetStart: com que modelo o Claude abre num lado, e qual usa nas tarefas rápidas. O que
// seguia o principal continua seguindo.
func rtrSetStart(side, main, fast string) error {
	return rtrChange(func(c *rtrCfg) error {
		s := c.Sides[side]
		if s == nil || c.model(main) == nil || c.model(fast) == nil {
			return errors.New("esse modelo não existe mais")
		}
		was := rtrSideModels(*c, side)
		m := was.full()
		keep := func(v string) string {
			if v == was.Main {
				return ""
			}
			return v
		}
		s.cstModels = cstModels{Main: main, Opus: keep(m.Opus), Sonnet: keep(m.Sonnet), Fable: keep(m.Fable), Haiku: fast, Small: fast}
		return nil
	})
}

func rtrReapply(ctx context.Context, s cstSide) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	c, err := rtrLoad()
	if err == nil {
		err = rtrSideReach(ctx, c, s, false)
	}
	rtrNoteSide(s.ID, err)
	return err
}

// rtrOpenFirewall: a regra que deixa só a rede do WSL chegar à porta do Router.
func rtrOpenFirewall(ctx context.Context) error {
	c, err := rtrLoad()
	if err != nil {
		return err
	}
	if !rtrFirewallOK(c.Port) {
		code, err := perfElevate(ctx, rtrFirewallScript(c.Port))
		switch {
		case err != nil:
			return errors.New("não consegui pedir a permissão de administrador")
		case code == defenderCancelled:
			return errors.New("você recusou a permissão de administrador. Nada foi alterado")
		case code != 0:
			return errors.New("o Windows não aceitou a regra do firewall")
		}
		lifeLog(fmt.Sprintf("claude router: regra do firewall criada (porta %d, só a rede do WSL)", c.Port))
	}
	if err := rtrChange(func(c *rtrCfg) error { c.WSL = true; return nil }); err != nil {
		return err
	}
	token, _ := secrets.get(rtrTokenKey, nil)
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
		if i, err := rtrStatus(ctx, c.Port, token); err == nil && (i.WSL != "" || i.WSLErr != "") {
			break
		}
	}
	return nil
}
