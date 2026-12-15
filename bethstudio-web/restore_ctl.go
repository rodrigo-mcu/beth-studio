package main

// restore_ctl.go — `bethstudio-tool restaurar`: reabrir terminais sem o token da página.
//
// Em 2026-12-15 o WSL travou e ~35 terminais WSL fecharam. Um agente reabriu
// tudo chamando a API da página de início (POST /api/start/recreate), e para
// isso tirou o token da sessão do histórico do WebView2. Agora agentes e
// scripts usam este comando, que fala com o Studio por um canal local do
// próprio usuário (restore_ctl_windows.go: named pipe com ACL só do usuário;
// fora do Windows, socket Unix com permissão 0600) e nunca vê o token.
//
// O que o canal aceita é só isto (nada de enviar texto a terminal, ler tela ou
// mudar configuração):
//
//	listar     o que dá para restaurar: a queda do WSL sem resposta, as listas
//	           guardadas (quedas do WSL, receitas de outro host, cópias) e as
//	           organizações de abas salvas;
//	terminais  recria os que faltam de uma lista, da queda ou de um arquivo de
//	           receita, pela mesma restauração da faixa (WSL, init, pastas,
//	           retomada das sessões), em lotes com checagem da memória do WSL;
//	abas       põe de volta abas salvas (a página do Studio monta, como na
//	           página de início);
//	nomes      reaplica os nomes dos terminais a terminais já recriados.
//
// Cada pedido vai para o events.log e o host-life.log com o PID e o programa
// de quem pediu (lidos do sistema, não do pedido).
//
// Protocolo: o cliente manda UMA linha JSON (ctlReq) e só lê; o Studio responde
// com linhas JSON (ctlMsg), a última com "fim". Um pedido por conexão.

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	restaurarFlag   = "restaurar"
	ctlMaxReq       = 4 << 20
	ctlTabsPatience = 20 * time.Second
)

// ctlChannelName: o nome do canal. Muda com a pasta de dados e o BETHSTUDIO_HOST_ID,
// para o Studio isolado de teste nunca atender o comando do Studio de verdade.
func ctlChannelName() string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir())) + "|" + hostID()))
	return "bethstudio-ctl-" + hex.EncodeToString(sum[:8])
}

type ctlReq struct {
	Op      string     `json:"op"`             // listar | terminais | abas | nomes
	Quem    string     `json:"quem,omitempty"` // rótulo livre de quem pede (vai para o log)
	PID     int        `json:"pid,omitempty"`  // o que o cliente diz; o log usa o PID lido do canal
	Lista   string     `json:"lista,omitempty"`
	Receita *specsFile `json:"receita,omitempty"` // o conteúdo do arquivo de receita
	Panes   []int      `json:"panes,omitempty"`   // números antigos escolhidos (vazio = todos)
	Lote    int        `json:"lote,omitempty"`
	PausaS  int        `json:"pausa_s,omitempty"`
	MemMin  int        `json:"mem_min,omitempty"` // % mínima de memória livre do WSL entre lotes
	Retomar bool       `json:"retomar,omitempty"`
	Simular bool       `json:"simular,omitempty"`
	Layout  string     `json:"layout,omitempty"`
	Abas    []string   `json:"abas,omitempty"`
	Forcar  bool       `json:"forcar,omitempty"`
}

type ctlMsg struct {
	Msg   string          `json:"msg,omitempty"`
	Fim   bool            `json:"fim,omitempty"`
	OK    bool            `json:"ok,omitempty"`
	Erro  string          `json:"erro,omitempty"`
	Dados json.RawMessage `json:"dados,omitempty"`
}

// ctlPeer: quem está do outro lado do canal (lido do sistema).
type ctlPeer struct {
	PID int
	Exe string
}

func (p ctlPeer) String() string {
	if p.PID == 0 {
		return "pid ?"
	}
	return fmt.Sprintf("pid %d, %s", p.PID, filepath.Base(p.Exe))
}

// ---------------------------------------------------------------------------
// lado do Studio
// ---------------------------------------------------------------------------

// ctlServeConn atende um pedido. rw: a conexão (síncrona: lê tudo, depois só escreve).
func (h *hub) ctlServeConn(rw io.ReadWriter, peer ctlPeer) {
	br := bufio.NewReader(io.LimitReader(rw, ctlMaxReq))
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return
	}
	var mu sync.Mutex
	enc := json.NewEncoder(rw)
	gone := false
	send := func(m ctlMsg) error {
		mu.Lock()
		defer mu.Unlock()
		if gone {
			return errCtlGone
		}
		if err := enc.Encode(m); err != nil {
			gone = true
			return errCtlGone
		}
		return nil
	}
	var req ctlReq
	if err := json.Unmarshal(line, &req); err != nil {
		_ = send(ctlMsg{Fim: true, Erro: "pedido inválido"})
		return
	}
	who := ctlWho(peer, req.Quem)
	eventsLog.note("studio", "COMANDO_LOCAL op=%s %s quem=%q simular=%v", req.Op, peerLog(peer), oneLine(req.Quem), req.Simular)
	if !req.Simular && req.Op != "listar" {
		lifeLog(fmt.Sprintf("comando local (%s) pediu: restaurar %s%s", who, req.Op, ctlReqSummary(req)))
	}
	data, err := h.ctlDo(req, peer, func(s string) error { return send(ctlMsg{Msg: s}) })
	m := ctlMsg{Fim: true, OK: err == nil, Dados: data}
	if err != nil {
		m.Erro = err.Error()
		eventsLog.note("studio", "COMANDO_LOCAL op=%s %s resultado=erro motivo=%s", req.Op, peerLog(peer), oneLine(err.Error()))
	}
	_ = send(m)
}

var errCtlGone = errors.New("o comando foi interrompido")

func peerLog(p ctlPeer) string {
	return fmt.Sprintf("pid=%d exe=%s", p.PID, strings.ReplaceAll(filepath.Base(p.Exe), " ", "_"))
}

func ctlWho(p ctlPeer, quem string) string {
	s := p.String()
	if q := strings.TrimSpace(quem); q != "" {
		s += ", " + oneLine(q)
	}
	return s
}

func ctlReqSummary(r ctlReq) string {
	var b strings.Builder
	if r.Lista != "" {
		fmt.Fprintf(&b, " lista=%s", r.Lista)
	}
	if r.Receita != nil {
		fmt.Fprintf(&b, " arquivo de receita (%d terminais)", len(r.Receita.Specs))
	}
	if r.Layout != "" {
		fmt.Fprintf(&b, " abas=%s", r.Layout)
	}
	if len(r.Panes) > 0 {
		fmt.Fprintf(&b, " terminais=%d", len(r.Panes))
	}
	if r.Lote > 0 {
		fmt.Fprintf(&b, " lote=%d", r.Lote)
	}
	if r.Retomar {
		b.WriteString(" retomar")
	}
	return b.String()
}

func (h *hub) ctlDo(req ctlReq, peer ctlPeer, emit func(string) error) (json.RawMessage, error) {
	if req.Op != "listar" && !req.Simular && h.readOnly {
		return nil, errors.New("o Studio está em modo somente leitura")
	}
	switch req.Op {
	case "listar":
		return marshalRaw(h.ctlListing())
	case "terminais":
		return h.ctlTerminals(req, peer, emit)
	case "abas":
		return h.ctlTabs(req, emit)
	case "nomes":
		return h.ctlNames(req, emit)
	}
	return nil, fmt.Errorf("operação desconhecida: %q", req.Op)
}

func marshalRaw(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	return b, err
}

// ctlQueda: a queda do WSL que ainda espera resposta na faixa.
type ctlQueda struct {
	Distro    string      `json:"distro"`
	Terminais []startSpec `json:"terminais"`
}

type ctlListing struct {
	Host        string        `json:"host_id"`
	Restaurando bool          `json:"restaurando"`
	Pendente    *ctlQueda     `json:"queda_pendente,omitempty"`
	Listas      []startList   `json:"listas"`
	Abas        []startLayout `json:"abas"`
}

func (h *hub) ctlListing() ctlListing {
	v := h.startView(time.Now())
	out := ctlListing{Host: v.Stats.HostID, Restaurando: v.Stats.Restoring, Listas: v.Lists, Abas: v.Layouts}
	if h.restore != nil {
		if distro, _, specs := h.restore.wslPendingCopy(); len(specs) > 0 {
			q := &ctlQueda{Distro: distro}
			for _, s := range specs {
				q.Terminais = append(q.Terminais, toStartSpec(s))
			}
			out.Pendente = q
		}
	}
	return out
}

// ctlSource: a receita pedida (host de origem, terminais) e se é a queda sem resposta.
func (h *hub) ctlSource(req ctlReq, have []paneSpec) (host string, specs []paneSpec, pendingQueda bool, err error) {
	switch {
	case req.Receita != nil:
		if len(req.Receita.Specs) == 0 {
			return "", nil, false, errors.New("o arquivo de receita não tem terminais")
		}
		return req.Receita.HostID, req.Receita.Specs, false, nil
	case req.Lista == "queda":
		if h.restore != nil {
			if _, host, specs := h.restore.wslPendingCopy(); len(specs) > 0 {
				return host, specs, true, nil
			}
		}
		// sem queda pendente: a última guardada em quedas-wsl/
		names := quedaFiles(dataDir())
		if len(names) == 0 {
			return "", nil, false, errors.New("não há queda do WSL guardada")
		}
		f, ok := loadSpecs(filepath.Join(dataDir(), quedasDir, names[0]))
		if !ok || len(f.Specs) == 0 {
			return "", nil, false, errors.New("não consegui ler " + names[0])
		}
		return f.HostID, f.Specs, false, nil
	case req.Lista != "":
		for _, s := range listSources(dataDir()) {
			if s.id == req.Lista {
				return s.file.HostID, s.file.Specs, false, nil
			}
		}
		return "", nil, false, fmt.Errorf("lista %q não encontrada (veja `restaurar listar`)", req.Lista)
	}
	return "", nil, false, errors.New("diga de onde: --lista, --queda ou --arquivo")
}

func pickPanes(specs []paneSpec, panes []int) []paneSpec {
	if len(panes) == 0 {
		return specs
	}
	want := map[int]bool{}
	for _, p := range panes {
		want[p] = true
	}
	var out []paneSpec
	for _, s := range specs {
		if want[s.PaneID] {
			out = append(out, s)
		}
	}
	return out
}

type ctlTermResult struct {
	Faltavam  []startSpec `json:"faltavam"`
	Recriados int         `json:"pedidos"`
	Parou     string      `json:"parou,omitempty"`
}

func (h *hub) ctlTerminals(req ctlReq, peer ctlPeer, emit func(string) error) (json.RawMessage, error) {
	if h.restore == nil {
		return nil, errors.New("a restauração não está disponível neste Studio")
	}
	have := h.haveSpecs()
	host, specs, pendingQueda, err := h.ctlSource(req, have)
	if err != nil {
		return nil, err
	}
	want := pickPanes(missingSpecs(specs, have), req.Panes)
	res := ctlTermResult{Faltavam: []startSpec{}}
	for _, s := range want {
		res.Faltavam = append(res.Faltavam, toStartSpec(s))
	}
	if len(want) == 0 {
		raw, _ := marshalRaw(res)
		return raw, errors.New("nenhum desses terminais falta no host")
	}
	if req.Simular {
		return marshalRaw(res)
	}
	who := "comando_local"
	life := fmt.Sprintf("comando local (%s): recriando %%d terminais da lista do host %%s", ctlWho(peer, req.Quem))
	eventsLog.note("studio", "RESTAURA pedido_por=comando_local %s terminais=%d lote=%d retomar=%v", peerLog(peer), len(want), req.Lote, req.Retomar)
	if pendingQueda && req.Lote <= 0 && len(req.Panes) == 0 {
		// a queda sem resposta, inteira: o mesmo "Reabrir" da faixa
		if h.restore.busy() {
			return nil, errStartBusy
		}
		_ = emit(fmt.Sprintf("reabrindo os %d terminais da queda do WSL (o mesmo Reabrir da faixa)", len(want)))
		if !h.restore.reopenWSLOpt(req.Retomar) {
			return nil, errStartBusy
		}
		res.Recriados = len(want)
		if !waitCond(func() bool { return !h.restore.busy() }, 2*time.Hour, time.Sleep) {
			return nil, errors.New("a restauração não terminou em 2 h")
		}
		_ = emit("restauração terminou")
		return marshalRaw(res)
	}
	if pendingQueda {
		h.restore.takeWSLPending() // o comando cuida dela; a faixa sai quando a restauração começar
	}
	n, err := runBatches(want, batchOpts{
		lote: req.Lote, pausa: time.Duration(req.PausaS) * time.Second, memMin: req.MemMin,
		memWait: 3 * time.Minute, maxWait: 2 * time.Hour, resumeWait: 15 * time.Minute,
	}, batchDeps{
		start: func(batch []paneSpec) bool {
			return h.restore.startKeptOpt(host, batch, req.Retomar, who, life)
		},
		busy: h.restore.busy,
		resumes: func() int {
			if h.resumeQ == nil {
				return 0
			}
			return h.resumeQ.Pending()
		},
		mem:   wslMemRead,
		sleep: time.Sleep,
		emit:  emit,
	})
	res.Recriados = n
	if err != nil {
		res.Parou = err.Error()
		raw, _ := marshalRaw(res)
		return raw, err
	}
	return marshalRaw(res)
}

// --- lotes ------------------------------------------------------------------

type batchOpts struct {
	lote       int
	pausa      time.Duration
	memMin     int // % livre mínima (0 = não confere)
	memWait    time.Duration
	maxWait    time.Duration
	resumeWait time.Duration
}

type batchDeps struct {
	start   func(batch []paneSpec) bool
	busy    func() bool
	resumes func() int
	mem     func(distro string) (linuxMemInfo, bool)
	sleep   func(time.Duration)
	emit    func(string) error
}

// waitCond: espera cond (conferindo a cada segundo) até max.
func waitCond(cond func() bool, max time.Duration, sleep func(time.Duration)) bool {
	for waited := time.Duration(0); ; waited += time.Second {
		if cond() {
			return true
		}
		if waited >= max {
			return false
		}
		sleep(time.Second)
	}
}

func batchDistro(batch []paneSpec) string {
	for _, s := range batch {
		if s.Kind == "wsl" && s.Distro != "" {
			return s.Distro
		}
	}
	return ""
}

func memText(m linuxMemInfo) string {
	return fmt.Sprintf("%s livres de %s", gbText(m.Avail), gbText(m.Total))
}

// runBatches recria os terminais em lotes: cada lote é uma restauração inteira (WSL,
// init, pastas, retomada); entre um e outro espera as retomadas, a pausa e a memória
// do WSL. Devolve quantos terminais foram pedidos.
func runBatches(specs []paneSpec, o batchOpts, d batchDeps) (int, error) {
	if o.lote <= 0 || o.lote > len(specs) {
		o.lote = len(specs)
	}
	total := (len(specs) + o.lote - 1) / o.lote
	for i, k := 0, 1; i < len(specs); i, k = i+o.lote, k+1 {
		end := i + o.lote
		if end > len(specs) {
			end = len(specs)
		}
		batch := specs[i:end]
		if i > 0 && o.memMin > 0 {
			if distro := batchDistro(batch); distro != "" && d.mem != nil {
				m, ok := d.mem(distro)
				switch {
				case !ok:
					_ = d.emit("não consegui ler a memória do WSL " + distro + "; sigo com o próximo lote")
				case m.Total > 0 && m.Avail*100 < m.Total*uint64(o.memMin):
					_ = d.emit(fmt.Sprintf("memória do WSL baixa (%s, mínimo %d%%): esperando até %s", memText(m), o.memMin, limitText(o.memWait)))
					low := func() bool {
						m2, ok := d.mem(distro)
						if ok {
							m = m2
						}
						return ok && m2.Avail*100 >= m2.Total*uint64(o.memMin)
					}
					// confere a cada 15 s
					ok2 := false
					for waited := time.Duration(0); waited < o.memWait; waited += 15 * time.Second {
						d.sleep(15 * time.Second)
						if low() {
							ok2 = true
							break
						}
					}
					if !ok2 {
						return i, fmt.Errorf("parei: a memória do WSL continua baixa (%s); faltam %d terminais. Rode o mesmo comando de novo depois de liberar memória (os que já abriram não são repetidos)", memText(m), len(specs)-i)
					}
					_ = d.emit("memória do WSL de volta: " + memText(m))
				default:
					_ = d.emit("memória do WSL: " + memText(m))
				}
			}
		}
		if !waitCond(func() bool { return !d.busy() }, o.maxWait, d.sleep) {
			return i, errStartBusy
		}
		if !d.start(batch) {
			return i, errStartBusy
		}
		if err := d.emit(fmt.Sprintf("lote %d de %d: recriando %d terminais", k, total, len(batch))); err != nil && end < len(specs) {
			// quem pediu saiu: este lote segue; os próximos não começam
			waitCond(func() bool { return !d.busy() }, o.maxWait, d.sleep)
			return end, err
		}
		if !waitCond(func() bool { return !d.busy() }, o.maxWait, d.sleep) {
			return end, errors.New("a restauração do lote não terminou no prazo")
		}
		if end >= len(specs) {
			_ = d.emit(fmt.Sprintf("lote %d de %d terminou", k, total))
			break
		}
		_ = d.emit(fmt.Sprintf("lote %d de %d terminou; esperando as retomadas das sessões", k, total))
		if d.resumes != nil {
			waitCond(func() bool { return d.resumes() == 0 }, o.resumeWait, d.sleep)
		}
		if o.pausa > 0 {
			if err := d.emit(fmt.Sprintf("pausa de %s antes do próximo lote", limitText(o.pausa))); err != nil {
				return end, err
			}
			d.sleep(o.pausa)
		}
	}
	return len(specs), nil
}

// --- abas -------------------------------------------------------------------

type ctlTabAck struct {
	Req     int64  `json:"req"`
	Tabs    int    `json:"tabs"`
	Panes   int    `json:"panes"`
	Skipped int    `json:"skipped"`
	Error   string `json:"error,omitempty"`
}

var (
	ctlTabSeq  atomic.Int64
	ctlTabWait sync.Map // req -> chan ctlTabAck
)

// ctlTabsDone: a página respondeu (POST /api/start/tabs-done).
func ctlTabsDone(a ctlTabAck) bool {
	v, ok := ctlTabWait.Load(a.Req)
	if !ok {
		return false
	}
	select {
	case v.(chan ctlTabAck) <- a:
	default:
	}
	return true
}

// broadcastDesktop: só as páginas do Studio neste PC (sem celular e sem Studio remoto).
func (h *hub) broadcastDesktop(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	h.mu.Lock()
	var cs []*client
	for c := range h.clients {
		if !c.phone && c.remote == "" {
			cs = append(cs, c)
		}
	}
	h.mu.Unlock()
	for _, c := range cs {
		c.enqueue(b)
	}
	return len(cs)
}

func (h *hub) ctlTabs(req ctlReq, emit func(string) error) (json.RawMessage, error) {
	if req.Layout == "" {
		return nil, errors.New("diga qual organização de abas: --layout (veja `restaurar listar`)")
	}
	v := h.startView(time.Now())
	var cand *startLayout
	for i := range v.Layouts {
		if v.Layouts[i].ID == req.Layout {
			cand = &v.Layouts[i]
		}
	}
	if cand == nil {
		return nil, fmt.Errorf("organização de abas %q não encontrada (veja `restaurar listar`)", req.Layout)
	}
	tabs := req.Abas
	if len(tabs) == 0 {
		for _, t := range cand.Tabs {
			tabs = append(tabs, t.ID)
		}
	}
	if req.Simular {
		return marshalRaw(cand)
	}
	id := ctlTabSeq.Add(1)
	ch := make(chan ctlTabAck, 1)
	ctlTabWait.Store(id, ch)
	defer ctlTabWait.Delete(id)
	if h.broadcastDesktop(map[string]any{"ev": "start_tabs", "req": id, "layout": req.Layout, "tabs": tabs}) == 0 {
		return nil, errors.New("a janela do Studio não está conectada (abra o Beth Studio pela bandeja)")
	}
	_ = emit("pedi à janela do Studio para montar as abas")
	select {
	case a := <-ch:
		if a.Error != "" {
			return nil, errors.New(a.Error)
		}
		lifeLog(fmt.Sprintf("comando local: %d abas restauradas (%d terminais; %d já estavam em abas)", a.Tabs, a.Panes, a.Skipped))
		return marshalRaw(a)
	case <-time.After(ctlTabsPatience):
		return nil, errors.New("a janela do Studio não respondeu em 20 s (ela precisa de um Beth Studio novo)")
	}
}

// --- nomes ------------------------------------------------------------------

type ctlNameItem struct {
	Old  int    `json:"antigo"`
	New  int    `json:"novo"`
	Name string `json:"nome"`
	Had  string `json:"tinha,omitempty"`
	Skip string `json:"pulado,omitempty"`
}

func (h *hub) ctlNames(req ctlReq, emit func(string) error) (json.RawMessage, error) {
	have := h.haveSpecs()
	if len(have) == 0 {
		return nil, errors.New("o host ainda não mandou a lista de terminais")
	}
	host, specs, _, err := h.ctlSource(req, have)
	if err != nil {
		return nil, err
	}
	specs = pickPanes(specs, req.Panes)
	m := matchRecreated(specs, have)
	names := settings.paneNamesCopy()
	byID := map[int]paneSpec{}
	for _, s := range specs {
		byID[s.PaneID] = s
	}
	var items []ctlNameItem
	apply := map[int]int{}
	specNames := map[int]string{}
	olds := make([]int, 0, len(m))
	for o := range m {
		olds = append(olds, o)
	}
	sort.Ints(olds)
	for _, old := range olds {
		nid := m[old]
		name := ""
		if n := names[strconv.Itoa(old)]; n != nil && sameOldHost(n.HostID, host) {
			name = n.Name
		}
		if name == "" {
			name = byID[old].Name
		}
		if name == "" {
			continue
		}
		it := ctlNameItem{Old: old, New: nid, Name: name}
		if cur := names[strconv.Itoa(nid)]; cur != nil {
			it.Had = cur.Name
			if cur.Name == name {
				it.Skip = "já tem esse nome"
			} else if !req.Forcar {
				it.Skip = "já tem outro nome (use --forcar)"
			}
		}
		items = append(items, it)
		if it.Skip == "" {
			apply[old] = nid
			specNames[old] = name
		}
	}
	if items == nil {
		items = []ctlNameItem{}
	}
	if !req.Simular && len(apply) > 0 {
		got := settings.carryIdentity(host, settings.hostID(), apply, specNames, req.Forcar)
		lifeLog(fmt.Sprintf("comando local: nomes reaplicados a %d terminais recriados (%d nomes, %d aparências, %d lugares em abas)", len(apply), got.Names, got.Looks, got.Leaves))
		_ = emit(fmt.Sprintf("%d nomes aplicados", got.Names))
	}
	return marshalRaw(items)
}

// ---------------------------------------------------------------------------
// lado do comando
// ---------------------------------------------------------------------------

const restaurarUso = `Uso: bethstudio-tool restaurar <comando> [opções]

Fala com o Beth Studio aberto por um canal local deste usuário do Windows
(sem token, sem rede). Para agentes e scripts: é assim que se reabre terminal.

Comandos:
  listar [--json]
      O que dá para restaurar: a queda do WSL sem resposta, as listas
      guardadas (com o que falta no host) e as organizações de abas salvas.

  terminais (--queda | --lista ID | --arquivo RECEITA.json) [opções]
      Recria os terminais que faltam no host pela restauração do Studio
      (liga o WSL, init, pastas) e retoma as sessões dos agentes como o
      Studio estiver configurado. Nome, aparência e lugar na aba voltam.
        --panes 86,87     só estes (números antigos, como no listar)
        --lote N          N terminais por vez; entre lotes espera as retomadas
        --pausa S         segundos de pausa entre lotes (padrão 20 com --lote)
        --mem-min P       entre lotes, exige P% de memória livre no WSL
                          (padrão 20 com --lote; 0 = não confere)
        --retomar         retoma as sessões sozinho mesmo com "perguntar"
        --simular         só mostra o que faria

  abas --layout ID [--abas id1,id2] [--simular]
      Põe de volta abas de uma organização salva (soma às de agora).

  nomes (--queda | --lista ID | --arquivo RECEITA.json) [--forcar] [--simular]
      Reaplica o nome de cada terminal antigo ao terminal que o recriou
      (casados pela sessão do agente ou pela pasta + distro).

Em todos: --quem "TEXTO" diz no log quem pediu (o PID vai sempre).

Exemplos:
  bethstudio-tool restaurar listar
  bethstudio-tool restaurar terminais --queda --lote 4 --retomar
  bethstudio-tool restaurar terminais --arquivo C:\receita.json --simular
  bethstudio-tool restaurar abas --layout backup:web-settings.json.20261215-064500
  bethstudio-tool restaurar nomes --arquivo C:\receita.json
`

func restaurarMain(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "ajuda" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, restaurarUso)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	req, asJSON, err := parseRestaurar(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprintln(stderr, "Veja: bethstudio-tool restaurar ajuda")
		return 2
	}
	req.PID = os.Getpid()
	conn, err := ctlDial()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	defer conn.Close()
	return ctlRun(conn, req, asJSON, stdout, stderr)
}

// ctlRun manda o pedido e mostra as respostas.
func ctlRun(conn io.ReadWriter, req ctlReq, asJSON bool, stdout, stderr io.Writer) int {
	b, _ := json.Marshal(req)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		fmt.Fprintln(stderr, "não consegui falar com o Studio:", err)
		return 3
	}
	dec := json.NewDecoder(conn)
	for {
		var m ctlMsg
		if err := dec.Decode(&m); err != nil {
			fmt.Fprintln(stderr, "o Studio fechou o canal sem terminar:", err)
			return 1
		}
		if m.Msg != "" {
			fmt.Fprintln(stderr, "·", m.Msg)
		}
		if !m.Fim {
			continue
		}
		if asJSON {
			if len(m.Dados) > 0 {
				fmt.Fprintln(stdout, string(m.Dados))
			}
		} else {
			printCtlResult(stdout, req, m)
		}
		if !m.OK {
			fmt.Fprintln(stderr, "erro:", m.Erro)
			return 1
		}
		return 0
	}
}

func parseRestaurar(args []string) (ctlReq, bool, error) {
	req := ctlReq{Op: args[0]}
	switch req.Op {
	case "listar", "terminais", "abas", "nomes":
	default:
		return req, false, fmt.Errorf("comando desconhecido: %s", args[0])
	}
	asJSON := false
	lote, pausa, mem := -1, -1, -1
	arquivo := ""
	for i := 1; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s precisa de um valor", a)
			}
			i++
			return args[i], nil
		}
		num := func() (int, error) {
			v, err := val()
			if err != nil {
				return 0, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return 0, fmt.Errorf("%s: número inválido %q", a, v)
			}
			return n, nil
		}
		var err error
		switch a {
		case "--json":
			asJSON = true
		case "--simular", "--sim", "--dry-run":
			req.Simular = true
		case "--retomar":
			req.Retomar = true
		case "--forcar":
			req.Forcar = true
		case "--queda":
			req.Lista = "queda"
		case "--lista":
			req.Lista, err = val()
		case "--arquivo":
			arquivo, err = val()
		case "--layout":
			req.Layout, err = val()
		case "--quem":
			req.Quem, err = val()
		case "--abas":
			var v string
			v, err = val()
			for _, s := range strings.Split(v, ",") {
				if s = strings.TrimSpace(s); s != "" {
					req.Abas = append(req.Abas, s)
				}
			}
		case "--panes", "--terminais":
			var v string
			v, err = val()
			for _, s := range strings.Split(v, ",") {
				if s = strings.TrimSpace(s); s == "" {
					continue
				}
				n, e := strconv.Atoi(s)
				if e != nil {
					return req, false, fmt.Errorf("--panes: número inválido %q", s)
				}
				req.Panes = append(req.Panes, n)
			}
		case "--lote":
			lote, err = num()
		case "--pausa":
			pausa, err = num()
		case "--mem-min":
			mem, err = num()
		default:
			return req, false, fmt.Errorf("opção desconhecida: %s", a)
		}
		if err != nil {
			return req, false, err
		}
	}
	if lote > 0 {
		req.Lote = lote
	}
	switch {
	case pausa >= 0:
		req.PausaS = pausa
	case req.Lote > 0:
		req.PausaS = 20
	}
	switch {
	case mem >= 0:
		if mem > 90 {
			return req, false, errors.New("--mem-min vai de 0 a 90")
		}
		req.MemMin = mem
	case req.Lote > 0:
		req.MemMin = 20
	}
	if arquivo != "" {
		f, err := readRecipeFile(arquivo)
		if err != nil {
			return req, false, err
		}
		req.Receita = &f
	}
	if (req.Op == "terminais" || req.Op == "nomes") && req.Lista == "" && req.Receita == nil {
		return req, false, errors.New("diga de onde: --queda, --lista ID ou --arquivo RECEITA.json")
	}
	if req.Op == "abas" && req.Layout == "" {
		return req, false, errors.New("diga qual organização de abas: --layout ID")
	}
	return req, asJSON, nil
}

// readRecipeFile lê um arquivo de receita (o formato do pane-specs.json). Aceita o
// caminho do WSL (/mnt/c/...) de quem roda o .exe pelo interop.
func readRecipeFile(p string) (specsFile, error) {
	if m := mntPathRe(p); m != "" {
		p = m
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return specsFile{}, fmt.Errorf("não consegui ler a receita: %v", err)
	}
	if len(b) > ctlMaxReq/2 {
		return specsFile{}, errors.New("a receita é grande demais")
	}
	var f specsFile
	if err := json.Unmarshal(stripBOM(b), &f); err != nil {
		return specsFile{}, fmt.Errorf("a receita não é um JSON de terminais: %v", err)
	}
	if len(f.Specs) == 0 {
		return specsFile{}, errors.New("a receita não tem terminais (campo specs)")
	}
	return f, nil
}

// mntPathRe: /mnt/c/x/y -> C:\x\y ("" se não for desse jeito).
func mntPathRe(p string) string {
	if len(p) < 7 || !strings.HasPrefix(p, "/mnt/") || p[6] != '/' {
		return ""
	}
	d := p[5]
	if !(d >= 'a' && d <= 'z' || d >= 'A' && d <= 'Z') {
		return ""
	}
	return strings.ToUpper(string(d)) + `:\` + strings.ReplaceAll(p[7:], "/", `\`)
}

func specLine(s startSpec) string {
	where := s.Kind
	if s.Distro != "" {
		where += " " + s.Distro
	}
	if s.Tool != "" {
		where += " " + s.Tool
	}
	t := s.Name
	if t == "" {
		t = s.Title
	}
	agent := ""
	if s.Agent {
		agent = "  [sessão de agente]"
	}
	return fmt.Sprintf("    %5d  %-14s %-40s %s%s", s.Pane, where, s.Cwd, t, agent)
}

func printCtlResult(w io.Writer, req ctlReq, m ctlMsg) {
	switch req.Op {
	case "listar":
		var l ctlListing
		if json.Unmarshal(m.Dados, &l) != nil {
			return
		}
		fmt.Fprintf(w, "Host: %s%s\n", l.Host, map[bool]string{true: "  (restauração em andamento)"}[l.Restaurando])
		if l.Pendente != nil {
			fmt.Fprintf(w, "\nQueda do WSL %s esperando resposta na faixa: %d terminais (use --queda)\n", l.Pendente.Distro, len(l.Pendente.Terminais))
			for _, s := range l.Pendente.Terminais {
				fmt.Fprintln(w, specLine(s))
			}
		}
		fmt.Fprintln(w, "\nListas de terminais (--lista ID):")
		if len(l.Listas) == 0 {
			fmt.Fprintln(w, "  nenhuma")
		}
		for _, x := range l.Listas {
			fmt.Fprintf(w, "  [%s] %s — salva %s, host %s: %d terminais, faltam %d\n", x.ID, x.Label, x.SavedAt, x.Host, x.Total, len(x.Missing))
			for i, s := range x.Missing {
				if i >= 60 {
					fmt.Fprintf(w, "    … e mais %d\n", len(x.Missing)-i)
					break
				}
				fmt.Fprintln(w, specLine(s))
			}
		}
		fmt.Fprintln(w, "\nOrganizações de abas salvas (abas --layout ID):")
		if len(l.Abas) == 0 {
			fmt.Fprintln(w, "  nenhuma")
		}
		for _, x := range l.Abas {
			fmt.Fprintf(w, "  [%s] salva %s: %d abas, %d terminais (%d no host)\n", x.ID, x.SavedAt, len(x.Tabs), x.Terminals, x.Found)
			for _, t := range x.Tabs {
				n := 0
				for _, lf := range t.Leaves {
					if lf.Pane >= 0 {
						n++
					}
				}
				name := t.Name
				if name == "" && len(t.Leaves) > 0 {
					name = t.Leaves[0].Title
				}
				fmt.Fprintf(w, "    aba %s %q: %d terminais (%d no host)\n", t.ID, name, len(t.Leaves), n)
			}
		}
	case "terminais":
		var r ctlTermResult
		if json.Unmarshal(m.Dados, &r) != nil {
			return
		}
		if req.Simular {
			fmt.Fprintf(w, "Recriaria %d terminais:\n", len(r.Faltavam))
		} else {
			fmt.Fprintf(w, "Pedidos %d de %d terminais:\n", r.Recriados, len(r.Faltavam))
		}
		for _, s := range r.Faltavam {
			fmt.Fprintln(w, specLine(s))
		}
		if r.Parou != "" {
			fmt.Fprintln(w, r.Parou)
		}
	case "abas":
		if req.Simular {
			var l startLayout
			if json.Unmarshal(m.Dados, &l) == nil {
				fmt.Fprintf(w, "Abas da organização %s:\n", l.ID)
				for _, t := range l.Tabs {
					fmt.Fprintf(w, "  aba %s %q: %d terminais\n", t.ID, t.Name, len(t.Leaves))
				}
			}
			return
		}
		var a ctlTabAck
		if json.Unmarshal(m.Dados, &a) == nil {
			fmt.Fprintf(w, "%d abas restauradas (%d terminais); %d terminais já estavam em abas\n", a.Tabs, a.Panes, a.Skipped)
		}
	case "nomes":
		var items []ctlNameItem
		if json.Unmarshal(m.Dados, &items) != nil {
			return
		}
		if len(items) == 0 {
			fmt.Fprintln(w, "Nenhum terminal recriado com nome a reaplicar.")
		}
		verb := "nome aplicado"
		if req.Simular {
			verb = "aplicaria"
		}
		for _, it := range items {
			st := verb
			if it.Skip != "" {
				st = "pulado: " + it.Skip
			}
			fmt.Fprintf(w, "  %5d -> %5d  %-30q %s\n", it.Old, it.New, it.Name, st)
		}
	}
}
