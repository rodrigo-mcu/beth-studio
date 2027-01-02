package main

// ponte.go — ponte de agentes (Claude do Windows <-> Claude do WSL2) pelo
// Studio. Desenho: docs/superpowers/specs/2026-10-31-ponte-agentes-design.md.
//
// O Studio é o carteiro: guarda em memória quem está na ponte e as filas de
// mensagens. Cada agente fala com ele pelo servidor MCP `bethstudio-tool.exe
// ponte-mcp` (ponte_mcp.go), que acha o Studio pelo arquivo <dados>\ponte.json
// (url + token). No WSL, o Claude roda esse mesmo .exe pelo interop: o
// processo é do Windows e chega em 127.0.0.1 sem passar pela rede do WSL.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	ponteServerName = "beth-ponte"
	ponteFileName   = "ponte.json"
	ponteMaxText    = 200_000
	ponteMaxQueue   = 100
	ponteStale      = 75 * time.Second // o laço do MCP renova a cada 20 s
	ponteMaxWait    = 25 * time.Second
)

// PonteSettings fica em web-settings.json ("ponte").
type PonteSettings struct {
	Enabled bool `json:"enabled"`
	// WSLLinux: os agentes do WSL usam o servidor MCP Linux pela placa do WSL
	// (ponte_wsl_listen.go), em vez do .exe do Windows pelo interop.
	WSLLinux bool `json:"wsl_linux,omitempty"`
	// Abrir e comandar agentes (ponte_comanda.go), tudo desligado por padrão:
	// Comandar liga as ferramentas; ComandarQualquer deixa ler, escrever e
	// esperar em qualquer agente (fechar continua só os abertos pelo chamador);
	// ComandarEncadear deixa um agente aberto abrir outro (2 níveis).
	Comandar         bool `json:"comandar,omitempty"`
	ComandarQualquer bool `json:"comandar_qualquer,omitempty"`
	ComandarEncadear bool `json:"comandar_encadear,omitempty"`
	// AvisoSemResposta: aviso na aba Início quando um agente leu uma mensagem
	// da ponte, não respondeu e está esperando o usuário (ponte_destino.go).
	// Desligado por padrão.
	AvisoSemResposta bool `json:"aviso_sem_resposta,omitempty"`
	// "leia a ponte" sozinho (ponte_leia.go): ligado junto com a ponte; LeiaFora
	// são os ids dos agentes em que o Studio não escreve.
	LeiaDesligado bool     `json:"leia_desligado,omitempty"`
	LeiaFora      []string `json:"leia_fora,omitempty"`
	// Ponte entre PCs na rede local (ponte_rede.go), desligada por padrão:
	// a porta (RedePort, padrão 47931) só escuta com Enabled e Rede ligados.
	// RedeNome: como este PC aparece para os outros ("Rodrigo (Windows)").
	Rede     bool   `json:"rede,omitempty"`
	RedePort int    `json:"rede_porta,omitempty"`
	RedeNome string `json:"rede_nome,omitempty"`
	// SemHistorico: não guardar o histórico das mensagens (ponte_historico.go)
	SemHistorico bool `json:"sem_historico,omitempty"`
}

func (st *settingsStore) ponte() PonteSettings {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.Ponte == nil {
		return PonteSettings{}
	}
	return *st.s.Ponte
}

func (st *settingsStore) setPonte(p PonteSettings) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.s.Ponte = &p
	return st.saveLocked()
}

// ---------------------------------------------------------------------------
// quadro de mensagens
// ---------------------------------------------------------------------------

type ponteMsg struct {
	ID       int64  `json:"id"`
	From     string `json:"from"`
	FromSide string `json:"from_side"`
	To       string `json:"to"`
	Text     string `json:"text"`
	At       int64  `json:"at"` // unix ms
	// Kind: "" = mensagem; "aviso" = aviso da ponte ao remetente (entregue,
	// lida, venceu) de uma mensagem guardada (ponte_caixa.go).
	Kind string `json:"kind,omitempty"`
	// Ref: no aviso, o id da mensagem de que ele fala.
	Ref int64 `json:"ref,omitempty"`
	// State: na resposta do envio, "entregue" (o destino está na ponte) ou
	// "guardada" (ausente: fica na caixa); no aviso, o estado novo.
	State string `json:"state,omitempty"`
	// ToSeen: na resposta "guardada", quando o destino foi visto pela última vez.
	ToSeen int64 `json:"to_seen,omitempty"`
	// Dup: na resposta do envio, o mesmo uid já tinha sido enviado (reenvio
	// idempotente: nada foi duplicado).
	Dup bool `json:"dup,omitempty"`
	// FromPC: a mensagem veio de outro PC pela ponte entre PCs
	// (ponte_rede.go): o nome daquele PC ("Brian (Mac)").
	FromPC string `json:"from_pc,omitempty"`
	// Paused: na resposta "guardada", a entrega ao destino está pausada pelo
	// usuário (ponte_tela.go).
	Paused bool `json:"paused,omitempty"`
}

type ponteAgent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Side  string `json:"side"` // windows | wsl
	Cwd   string `json:"cwd"`
	PID   int    `json:"pid"`
	Since int64  `json:"since"`
	Seen  int64  `json:"seen"`
	// Session: id ATUAL da sessão do Claude que este servidor atende (lido no
	// registro do Claude pelo pid). Pode diferir do id do agente: numa sessão
	// retomada (--resume) ou depois de /clear, o Claude passa ao servidor MCP
	// um id e ao hook outro. O hook procura por este campo.
	Session string `json:"session,omitempty"`
	// Aliases: nomes que este agente já teve (o de antes de um /rename, o da
	// pasta). ponte_enviar ainda acha o agente por eles.
	Aliases []string `json:"aliases,omitempty"`
	// sessName: o último nome lido no registro da sessão do Claude pelo Studio
	// (ponteRefreshNames), ou o nome que o harness escolheu. Um servidor antigo
	// que volta com o nome velho não o desfaz.
	sessName string
	// harnessName: o nome veio do harness (user_name), não da pasta nem do
	// registro do Claude. Uma leitura automática não troca; um /rename troca.
	harnessName bool
	// Tool: claude, codex, cursor, grok... ("" = servidor antigo, não disse)
	Tool string `json:"tool,omitempty"`
	// Online: está na ponte agora (false = ausente conhecido, recebe na caixa)
	Online bool `json:"online"`
	// Stored: mensagens guardadas na caixa, ainda não entregues
	Stored int `json:"stored,omitempty"`
	// Oldest: quando a mais antiga delas foi mandada (unix ms). Paused: a
	// entrega a este agente está pausada pelo usuário (ponte_tela.go).
	Oldest int64 `json:"oldest,omitempty"`
	Paused bool  `json:"paused,omitempty"`
	// Ver: versão do protocolo do cliente (2 = confirma o recebimento; 0 =
	// cliente antigo). Bin: o programa do cliente ("linux" = o nativo do WSL,
	// "windows" = o bethstudio-tool.exe; no lado wsl, pelo interop).
	Ver int    `json:"ver,omitempty"`
	Bin string `json:"bin,omitempty"`
	// As e Unsure só existem na resposta a um comando de terminal: ele foi reconhecido como este
	// agente (caller), ou não se sabe de quem é e há um grupo com a ponte fechada.
	As     bool `json:"as,omitempty"`
	Unsure bool `json:"unsure,omitempty"`
	// PC: agente de outro PC (lado "rede", ponte_rede.go): o nome daquele PC.
	// peer = o id do Studio de lá; rkey = o id do agente lá.
	PC         string `json:"pc,omitempty"`
	peer, rkey string
	// ppid: o processo que abriu o servidor (Codex, Grok...): diagnóstico
	ppid int
	// transient: entrou pelo CLI (`ponte ler`, `ponte enviar`): só enquanto
	// o comando roda; outro processo do mesmo agente não o substitui.
	transient bool
	// claudePID: o pid do Claude que abriu o servidor (conflito de sessão)
	claudePID int
	wake      chan struct{}
	// maior id de mensagem entregue a este agente e maior já lida pelo modelo
	// (ponte_aguardar avisa por /ack). Entregue > lida = há mensagem não lida:
	// é o que o hook "ouvir sozinho" espera para acordar a sessão.
	lastSent, lastRead int64
	// quantas vezes o hook já acordou a sessão pela mesma mensagem não lida
	wokeFor int64
	wakes   int
}

// ponteMaxWakes: o hook acorda a sessão no máximo esta quantidade de vezes
// pela mesma mensagem. Se o modelo não a lê (identidade trocada, servidor
// antigo), o aviso não vira um laço que gasta tokens a cada resposta.
const ponteMaxWakes = 2

// ponteGoneFor: por quanto tempo um processo substituído não volta à ponte.
const ponteGoneFor = 12 * time.Hour

type ponteGone struct {
	pid   int
	until int64
}

type ponteHub struct {
	mu     sync.Mutex
	agents map[string]*ponteAgent
	// gone: id -> processo substituído por outro da mesma sessão. Um servidor
	// órfão (o Claude dele morreu, o processo do Windows ficou) não entra de novo.
	gone map[string]ponteGone
	seq  int64
	// cliRead: lidas pelo comando `ponte`; o servidor do agente não as mostra de novo
	cliRead map[int64]bool
	now     func() time.Time
	// namesAt: última releitura dos nomes das sessões (ponteRefreshNames)
	namesMu sync.Mutex
	namesAt time.Time
	// studioInbox: recebe as respostas a "Beth Studio" (pausa.go)
	studioInbox func(fromID, fromName, text string) error

	// Caixa de entrada persistente (ponte_caixa.go): todo agente que já entrou
	// fica conhecido; a caixa guarda o que ainda não foi entregue, também para
	// quem está fora da ponte.
	known   map[string]*ponteKnown
	box     map[string][]ponteBoxMsg
	track   map[int64]*ponteTrack
	ttl     time.Duration
	late    time.Duration // aviso de atraso (0 = ponteLateAfter)
	purgeAt int64
	store   *ponteStore // nil = sem arquivo (testes)
	// logf: events.log (conflito de sessão); nil = nada
	logf func(format string, args ...any)
	// dest: o estado do terminal de um agente pela sessão do Claude
	// (ponte_destino.go); nil = sem Studio supervisionando (CLI, testes)
	dest func(sid string) (ponteDestView, bool)

	// Ponte entre PCs (ponte_rede.go): os agentes de outros PCs liberados
	// para este (lado "rede"), fora de agents/known; redeGate diz se um agente
	// daqui pode falar com aquele PC ("" = pode; senão o motivo); redeKick
	// acorda o laço que leva as mensagens.
	rede     map[string]*ponteAgent
	redeGate func(fromID, peer string) string
	redeKick chan struct{}
	// redeSending: mensagens indo para outro PC agora (não dá mais para apagar)
	redeSending map[int64]bool

	// Tela "Mensagens da ponte" (ponte_tela.go): pausa, o que o usuário apagou
	// (id -> quando: um cliente que já recebeu não a mostra ao agente) e o
	// histórico local (ponte_historico.go; nil = sem).
	pause  pontePause
	erased map[int64]int64
	hist   *ponteHist

	// "Ponte só dentro deste grupo" (ponte_grupos.go): as mensagens retidas na última
	// conferência, e as que o programa de cada agente segura (id -> remetente)
	retained   map[int64]bool
	clientHeld map[string]map[int64]string
	// talks: as conversas do celular abertas agora (ponte_conversa.go)
	talks map[string]bool
}

func newPonteHub() *ponteHub {
	return &ponteHub{agents: map[string]*ponteAgent{}, gone: map[string]ponteGone{}, now: time.Now,
		known: map[string]*ponteKnown{}, box: map[string][]ponteBoxMsg{}, track: map[int64]*ponteTrack{}, ttl: ponteBoxTTL,
		rede: map[string]*ponteAgent{}, redeKick: make(chan struct{}, 1), redeSending: map[int64]bool{},
		pause: pontePause{Agents: map[string]int64{}}, erased: map[int64]int64{}, clientHeld: map[string]map[int64]string{}, talks: map[string]bool{}}
}

// ponteFixFolderName: o servidor Linux antigo montava o nome com o caminho
// inteiro ("wsl-\usr\local\mcu\repo\x"); fica só a pasta ("wsl-x").
func ponteFixFolderName(name, side string) string {
	if !strings.HasPrefix(name, side+"-") {
		return name
	}
	rest := name[len(side)+1:]
	if !strings.ContainsAny(rest, `\/`) {
		return name
	}
	if b := ponteFolderBase(rest); b != "" && !strings.HasSuffix(b, ":") {
		return side + "-" + strings.ToLower(b)
	}
	return side
}

// ponteDefaultish: nome gerado pela pasta ("windows", "wsl-mobi-server").
func ponteDefaultish(name, side string) bool {
	return name == side || strings.HasPrefix(name, side+"-")
}

func normSide(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "wsl":
		return "wsl"
	case ponteMacSide, "macos":
		return ponteMacSide // os agentes do Mac (ponte_mac.go)
	}
	return "windows"
}

// pruneLocked tira da ponte quem não dá sinal de vida há ponteStale (ele
// continua conhecido, como ausente) e limpa a caixa vencida.
func (h *ponteHub) pruneLocked() {
	now := h.now()
	cut := now.Add(-ponteStale).UnixMilli()
	for id, a := range h.agents {
		if a.Seen < cut {
			h.rememberLocked(a)
			delete(h.agents, id)
		}
	}
	h.purgeLocked(now.UnixMilli(), false)
}

// nameTakenLocked: o nome é de outro agente que está na ponte agora.
// Sessão encerrada não reserva o nome: a próxima com o mesmo nome fica
// com ele, sem ganhar " 2". Dois ligados ao mesmo tempo continuam distintos.
func (h *ponteHub) nameTakenLocked(name, exceptID string) bool {
	for _, a := range h.agents {
		if a.ID != exceptID && strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

// ponteAutoBase: o nome que a ponte inventa pela pasta ("muse-mobi-server",
// "wsl-mobi").
func ponteAutoBase(side, cwd, tool string) string {
	if tool == "" || tool == "mcp" || tool == "claude" {
		return ponteDefaultName(side, cwd)
	}
	name := tool
	if f := strings.ToLower(ponteFolderBase(cwd)); f != "" && !strings.HasSuffix(f, ":") {
		name = tool + "-" + f
	}
	return name
}

// ponteUnsuffixAuto: "muse-mobi-server 2 2" volta a "muse-mobi-server" quando
// esse sufixo foi a ponte separando colisões. Um nome escolhido pela pessoa
// não passa por aqui.
func ponteUnsuffixAuto(name, side, cwd, tool string) string {
	base := ponteAutoBase(side, cwd, tool)
	if base == "" || name == base || !strings.HasPrefix(name, base+" ") {
		return name
	}
	for _, p := range strings.Fields(strings.TrimSpace(name[len(base):])) {
		if p == "" || strings.TrimLeft(p, "0123456789") != "" {
			return name
		}
	}
	return base
}

// register entra na ponte. Com o id de antes (o Studio reiniciou ou o laço
// voltou) mantém a fila e, se der, o mesmo nome.
func (h *ponteHub) register(id, name, side, cwd string, pid int) *ponteAgent {
	a, _ := h.join(ponteJoin{ID: id, Name: name, Side: side, Cwd: cwd, PID: pid})
	return a
}

type ponteJoin struct {
	ID, Name, Side, Cwd string
	PID                 int
	Session             string // id atual da sessão do Claude ("" = não sabe)
	// Tool: claude, codex, cursor, grok... Sem id e com Tool, a identidade é
	// estável pela pasta, lado e nome (ag-...).
	Tool string
	// Transient: chamada do CLI (só enquanto o comando roda).
	Transient bool
	// UserName: o harness ou o agente escolheu este nome (sessão, --nome,
	// ponte_renomear). Não é o nome automático da pasta.
	UserName bool
	// ClaudePID: o pid do Claude que abriu o servidor (0 = não sabe).
	ClaudePID int
	// Ver, Bin, PPID: versão do protocolo, programa e pai do cliente (diagnóstico).
	Ver  int
	Bin  string
	PPID int
}

// validSessionID: o mesmo filtro do id que vem do Claude.
func validSessionID(s string) bool {
	return s != "" && len(s) <= 80 && !strings.ContainsAny(s, " \t\r\n/\\")
}

// join entra na ponte. Um servidor novo que diz atender a sessão S assume o
// lugar de qualquer outro que atendia S (servidor órfão de um Claude que
// morreu, ou o anterior a um --resume): herda a fila e, se for o caso, o nome;
// o processo antigo não volta (errPonteSuperseded). Exceção (conflito de
// sessão): se o outro ainda está vivo e atende outra pasta ou ferramenta, o
// novo fica com id e nome próprios.
func (h *ponteHub) join(r ponteJoin) (*ponteAgent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	now := h.now().UnixMilli()
	for gid, g := range h.gone {
		if g.until < now {
			delete(h.gone, gid)
		}
	}
	side := normSide(r.Side)
	tool := ponteCleanTool(r.Tool)
	name := cleanAgentName(ponteFixFolderName(strings.TrimSpace(r.Name), side))
	id, pid := r.ID, r.PID
	if ponteIsConversa(id) && !h.talks[id] {
		return nil, errPonteSuperseded // a conversa já fechou
	}
	if id == "" && tool != "" {
		id, name = h.stableIDLocked(side, r.Cwd, tool, name)
	}
	if g, ok := h.gone[id]; ok && id != "" && pid != 0 && g.pid == pid {
		return nil, errPonteSuperseded
	}
	if name == "" {
		name = side
	}
	session := strings.TrimSpace(r.Session)
	if !validSessionID(session) {
		session = ""
	}
	a := h.agents[id]
	conflict := false
	if a != nil && a.PID != 0 && pid != 0 && a.PID != pid {
		switch {
		case r.Transient:
			// o CLI do mesmo agente: não tira o lugar de quem já está ligado
			a.Seen = now
			h.rememberLocked(a)
			return h.viewLocked(a), nil
		case a.transient:
			// o servidor MCP assume o lugar de uma chamada do CLI
		case h.conflictLocked(a, r.Cwd, tool, r.ClaudePID, now):
			conflict = true
			old := id
			id = h.conflictIDLocked(id, r.Cwd, pid, now)
			a = h.agents[id]
			h.logLocked("PONTE CONFLITO sessao=%s lado=%s: outro servidor vivo já atende este id em outra pasta ou ferramenta; o novo ficou com id e nome próprios", ponteShortID(old), side)
		default:
			// mesmo id, outro processo: o novo é o que vale (e fica com o nome
			// que os outros já usam, se ele só trouxe o da pasta)
			h.gone[id] = ponteGone{pid: a.PID, until: now + ponteGoneFor.Milliseconds()}
			if ponteDefaultish(name, side) && a.Name != "" && !ponteDefaultish(a.Name, a.Side) {
				name = a.Name
			}
		}
	}
	if id == "" || a == nil {
		if id == "" {
			id = randomToken()[:16]
		}
		a = &ponteAgent{ID: id, Since: now, wake: make(chan struct{}, 1), transient: r.Transient}
		if k := h.known[id]; k != nil && !r.Transient && k.Seen > 0 && now-k.Seen < ponteReconnectWindow.Milliseconds() {
			h.logLocked("PONTE RECONEXAO agente=%s lado=%s fora=%ds guardadas=%d", ponteShortID(id), side, (now-k.Seen)/1000, h.boxStoredLocked(id))
		}
		if k := h.known[id]; k != nil {
			// voltou (mesma sessão do Claude, ou mesmo agente do CLI/MCP)
			a.Since = k.Since
			for _, al := range k.Aliases {
				a.addAliasLocked(al)
			}
			// Nome vazio, da pasta, automático ou apelido não desfaz o gravado.
			// Um nome novo no mesmo id substitui, e o anterior vira apelido.
			// (Até 2026-12-07 todo ag- reabria com o primeiro nome, para sempre.)
			incomingAuto := !r.UserName && (name == "" || ponteDefaultish(name, side) ||
				strings.EqualFold(name, ponteAutoBase(side, r.Cwd, tool)) || a.hasAliasLocked(name))
			keep := conflict || strings.EqualFold(name, k.Name) || incomingAuto
			if k.Name != "" && keep {
				name = k.Name
			} else if k.Name != "" {
				a.addAliasLocked(k.Name)
			}
		} else if !conflict && !strings.HasPrefix(id, "ag-") && !ponteIsConversa(id) {
			// sessão nova do mesmo agente: mesma pasta, ferramenta e nome de
			// um ausente conhecido -> herda a caixa e os apelidos dele
			if k := h.adoptableLocked(id, session, side, r.Cwd, tool, name); k != nil {
				name = k.Name
				for _, al := range k.Aliases {
					a.addAliasLocked(al)
				}
				if n := len(h.box[k.ID]); n > 0 {
					h.logLocked("PONTE CAIXA-HERDADA de=%s para=%s mensagens=%d", ponteShortID(k.ID), ponteShortID(id), n)
				}
				h.moveIDLocked(k.ID, id)
			}
		}
		h.agents[id] = a
	} else if !r.Transient {
		a.transient = false
	}
	if session != "" && !conflict {
		for oid, o := range h.agents {
			if oid == id || !(o.Session == session || (o.Session == "" && oid == "cc-"+session)) {
				continue
			}
			if o.PID != pid && h.conflictLocked(o, r.Cwd, tool, r.ClaudePID, now) {
				h.logLocked("PONTE CONFLITO sessao=%s lado=%s: dois servidores vivos dizem atender a mesma sessão em pastas diferentes; não fundi", ponteShortID("cc-"+session), side)
				continue
			}
			if ponteDefaultish(name, side) && !ponteDefaultish(o.Name, o.Side) {
				name = o.Name // o nome que os outros agentes já usam
			}
			for _, al := range append([]string{o.Name}, o.Aliases...) {
				a.addAliasLocked(al)
			}
			if a.sessName == "" {
				a.sessName = o.sessName
			}
			if o.PID != 0 {
				h.gone[oid] = ponteGone{pid: o.PID, until: now + ponteGoneFor.Milliseconds()}
			}
			delete(h.agents, oid)
			h.moveIDLocked(oid, id)
		}
	}
	// O Studio já leu o nome atual da sessão (um /rename): um servidor antigo
	// que entra de novo com o nome velho ou o da pasta não volta atrás.
	// Servidor antigo manda o nome da pasta ou um apelido: não desfaz o rename.
	// Nome escolhido agora (UserName) vale, mesmo que seja um apelido antigo.
	if !r.UserName && a.sessName != "" && a.Name != "" && (ponteDefaultish(name, side) || a.hasAliasLocked(name)) {
		name = a.Name
	}
	if !r.UserName {
		name = ponteUnsuffixAuto(name, side, r.Cwd, tool)
	}
	requested := name
	base, n := name, 2
	for h.nameTakenLocked(name, id) {
		name = fmt.Sprintf("%s %d", base, n)
		n++
	}
	if r.UserName && requested != "" {
		a.sessName = requested
		a.harnessName = true
	}
	old := a.Name
	prevPID := a.PID
	a.Name, a.Side, a.Cwd, a.PID, a.Seen, a.Session = name, side, r.Cwd, pid, now, session
	a.Online = true
	if tool != "" {
		a.Tool = tool
	}
	if r.ClaudePID > 0 {
		a.claudePID = r.ClaudePID
	}
	if !r.Transient {
		if r.Ver > 0 || r.Bin != "" {
			a.Ver, a.Bin = r.Ver, r.Bin
		}
		if r.PPID > 0 {
			a.ppid = r.PPID
		}
		// processo novo do agente: o que foi entregue ao velho e não foi lido
		// é entregue de novo (protocolo 2)
		h.redeliverLocked(id, pid)
		if prevPID != pid {
			delete(h.clientHeld, id)
			// processo novo: o hook só acorda pelo que ainda não foi entregue
			// (o entregue ao processo velho volta como "(reenvio)", quieto)
			a.lastSent = h.boxTopLocked(id)
		}
	}
	a.addAliasLocked(old)
	a.dropAliasLocked(name)
	if top := h.boxTopLocked(id); top > a.lastSent {
		a.lastSent = top
	}
	if len(h.box[id]) > 0 {
		select {
		case a.wake <- struct{}{}:
		default:
		}
	}
	h.rememberLocked(a)
	return h.viewLocked(a), nil
}

// viewLocked: cópia para fora da trava, com a contagem da caixa.
func (h *ponteHub) viewLocked(a *ponteAgent) *ponteAgent {
	cp := *a
	cp.wake = nil
	h.fillBoxLocked(&cp)
	return &cp
}

// findForSessionLocked: o agente que atende a sessão do hook ("cc-<sessão>"):
// primeiro quem declarou essa sessão como atual, senão o de id igual.
func (h *ponteHub) findForSessionLocked(id string) *ponteAgent {
	if s := strings.TrimPrefix(id, "cc-"); s != id && s != "" {
		var best *ponteAgent
		for _, a := range h.agents {
			if a.Session == s && (best == nil || a.Seen > best.Seen) {
				best = a
			}
		}
		if best != nil {
			return best
		}
	}
	return h.agents[id]
}

func (h *ponteHub) bye(id string) { h.byeAs(id, 0) }

// byeAs: sai da ponte (continua conhecido). pid != 0: só se for o processo
// que está ligado (uma chamada do CLI não derruba o servidor MCP do agente).
func (h *ponteHub) byeAs(id string, pid int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.agents[id]
	if a == nil || (pid != 0 && a.PID != 0 && a.PID != pid) {
		return
	}
	a.Seen = h.now().UnixMilli()
	h.rememberLocked(a)
	delete(h.agents, id)
}

// list: os ligados e os ausentes conhecidos (com a contagem da caixa).
func (h *ponteHub) list() []ponteAgent {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	out := make([]ponteAgent, 0, len(h.agents)+len(h.known))
	for _, a := range h.agents {
		out = append(out, *h.viewLocked(a))
	}
	for id, k := range h.known {
		if h.agents[id] == nil {
			v := k.agent()
			h.fillBoxLocked(v)
			out = append(out, *v)
		}
	}
	for _, a := range h.rede {
		out = append(out, *h.viewLocked(a))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		if out[i].Side != out[j].Side {
			return out[i].Side < out[j].Side
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

var errPonteUnknown = errors.New("agente desconhecido: entre na ponte de novo")

// ponteFolderBase: último nome da pasta de trabalho (Windows, WSL ou UNC).
func ponteFolderBase(cwd string) string {
	c := strings.TrimRight(strings.ReplaceAll(cwd, `\`, "/"), "/")
	if i := strings.LastIndexByte(c, '/'); i >= 0 {
		c = c[i+1:]
	}
	return c
}

// ponteLabel: "MOBI VMS (windows) — mobi", para listas em que a pessoa escolhe.
func ponteLabel(a *ponteAgent) string {
	l := a.Name + " (" + a.Side + ")"
	if f := ponteFolderBase(a.Cwd); f != "" {
		l += " — " + f
	}
	return l
}

// resolveLocked acha o destino pelo que a pessoa disse, do mais exato ao mais
// solto, e devolve o primeiro grupo que tiver alguém:
//  0. o id do agente ou da sessão do Claude ("cc-<id>" ou só o id);
//  1. nome igual (sem ligar para maiúsculas);
//  2. nome igual ignorando espaços, traços, acentos ("mobi-vms" = "MOBI VMS"),
//     ou um nome que o agente já teve (antes do /rename, o da pasta);
//  3. "wsl" ou "windows": os agentes daquele lado;
//  4. o nome está dentro do que foi dito, ou o contrário ("agente MOBI VMS");
//  5. a pasta de trabalho bate ("mobi-server").
//
// Nunca o próprio remetente. Com um grupo de ponte fechada (ponte_grupos.go), só quem o
// remetente alcança; se o melhor grupo é todo de barrados, ninguém: cair para uma busca
// mais solta entregaria a mensagem a outro agente.
func (h *ponteHub) resolveLocked(target, fromID string) []*ponteAgent {
	raw := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(target), "@"))
	t := normKey(raw)
	var byID, exact, key, alias, side, nameIn, nameOut, folderEq, folderIn, folderOut []*ponteAgent
	nameInLen, folderInLen := map[string]int{}, map[string]int{}
	sid := strings.TrimPrefix(raw, "cc-")
	// os ligados e os ausentes conhecidos (a caixa guarda para estes)
	cands := make([]*ponteAgent, 0, len(h.agents)+len(h.known))
	for _, a := range h.agents {
		cands = append(cands, a)
	}
	for id, k := range h.known {
		if h.agents[id] == nil {
			cands = append(cands, k.agent())
		}
	}
	for _, a := range h.rede {
		cands = append(cands, a)
	}
	for _, a := range cands {
		if a.ID == fromID {
			continue
		}
		n := normKey(a.Name)
		if a.peer != "" || ponteIsConversa(a.ID) {
			// agente de outro PC, ou conversa do celular: só pelo id, pelo nome exato ou pela chave do
			// nome inteiro ("brian/mobi-server"), nunca pela busca solta
			switch {
			case a.ID == raw:
				byID = append(byID, a)
			case strings.EqualFold(a.Name, raw):
				exact = append(exact, a)
			case t != "" && n == t:
				key = append(key, a)
			}
			continue
		}
		f := normKey(ponteFolderBase(a.Cwd))
		switch {
		case validSessionID(sid) && len(sid) >= 8 && (a.ID == raw || a.ID == "cc-"+sid || a.Session == sid):
			byID = append(byID, a)
		case strings.EqualFold(a.Name, raw):
			exact = append(exact, a)
		case t != "" && n == t:
			key = append(key, a)
		case a.aliasMatchLocked(raw, t):
			alias = append(alias, a)
		case a.Online && ((t == "wsl" || t == "wsl2" || t == "linux") && a.Side == "wsl" ||
			(t == "windows" || t == "win") && a.Side == "windows" ||
			(t == "mac" || t == "macos") && a.Side == ponteMacSide):
			side = append(side, a)
		case len(n) >= 3 && len(t) > len(n) && strings.Contains(t, n): // o nome está dentro do que foi dito
			nameIn = append(nameIn, a)
			nameInLen[a.ID] = len(n)
		case len(t) >= 3 && len(n) > len(t) && strings.Contains(n, t): // o que foi dito é parte do nome
			nameOut = append(nameOut, a)
		case len(t) >= 3 && f == t:
			folderEq = append(folderEq, a)
		case len(f) >= 4 && len(t) > len(f) && strings.Contains(t, f): // a pasta está dentro do que foi dito
			folderIn = append(folderIn, a)
			folderInLen[a.ID] = len(f)
		case len(t) >= 3 && len(f) > len(t) && strings.Contains(f, t):
			folderOut = append(folderOut, a)
		}
	}
	// "dentro do que foi dito": vale o mais específico (a chave mais longa);
	// senão "mobi" (a pasta) empata com "mobi-server" (o que a pessoa disse).
	longest := func(l []*ponteAgent, size map[string]int) []*ponteAgent {
		max := 0
		for _, a := range l {
			if size[a.ID] > max {
				max = size[a.ID]
			}
		}
		var out []*ponteAgent
		for _, a := range l {
			if size[a.ID] == max {
				out = append(out, a)
			}
		}
		return out
	}
	sideWord := slices.Contains([]string{"wsl", "wsl2", "linux", "windows", "win", "mac", "macos"}, t)
	for _, l := range [][]*ponteAgent{byID, exact, key, alias, side, longest(nameIn, nameInLen), nameOut, folderEq, longest(folderIn, folderInLen), folderOut} {
		if len(l) > 0 {
			if l = h.reachLocked(fromID, l); len(l) == 0 {
				if sideWord {
					continue
				}
				return nil
			}
			// no mesmo grupo, um ligado vale mais que um ausente
			var on []*ponteAgent
			for _, a := range l {
				if a.Online {
					on = append(on, a)
				}
			}
			if len(on) > 0 {
				l = on
			}
			sort.Slice(l, func(i, j int) bool { return l[i].Name < l[j].Name })
			return l
		}
	}
	return nil
}

type ponteSendErr struct {
	msg   string
	names []string
}

func (e *ponteSendErr) Error() string { return e.msg }

func (h *ponteHub) send(fromID, target, text string) (ponteMsg, error) {
	return h.sendAs(fromID, 0, target, text)
}

// sendAs: pid = o processo que manda (0 = servidor antigo, não diz). Uma
// sessão do Claude (cc-) só manda pelo processo que está na ponte com ela: um
// servidor que herdou o id de outra sessão não fala em nome dela (o cliente
// entra de novo e recebe a identidade própria).
func (h *ponteHub) sendAs(fromID string, pid int, target, text string) (ponteMsg, error) {
	return h.sendUID(fromID, pid, target, text, "")
}

// ponteValidUID: o id que o cliente sorteia para cada mensagem (reenvio
// idempotente): letras, números, - e _, até 64.
func ponteValidUID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// sendUID: sendAs com o uid do cliente. O mesmo (remetente, uid) devolve a
// mensagem já aceita, sem duplicar (a resposta do primeiro envio se perdeu e o
// cliente repetiu).
func (h *ponteHub) sendUID(fromID string, pid int, target, text, uid string) (ponteMsg, error) {
	m, err := h.sendUIDInner(fromID, pid, target, text, uid)
	if err != nil && !errors.Is(err, errPonteUnknown) {
		// só o começo do motivo, nunca o texto da mensagem
		why := err.Error()
		if i := strings.IndexAny(why, ".:\n"); i > 0 {
			why = why[:i]
		}
		h.logNow("PONTE ENVIO-RECUSADO de=%s motivo=%q", ponteShortID(fromID), why)
	}
	return m, err
}

func (h *ponteHub) sendUIDInner(fromID string, pid int, target, text, uid string) (ponteMsg, error) {
	if pid != 0 && strings.HasPrefix(fromID, "cc-") {
		h.mu.Lock()
		a := h.agents[fromID]
		bad := a != nil && a.PID != 0 && a.PID != pid
		h.mu.Unlock()
		if bad {
			return ponteMsg{}, errPonteUnknown
		}
	}
	if !ponteValidUID(uid) {
		uid = ""
	}
	if uid != "" {
		h.mu.Lock()
		// o mesmo uid ainda gravando (outro pedido): espera o resultado dele,
		// para não responder "já chegou" de uma mensagem que pode ser desfeita
		for w := 0; w < 100; w++ {
			t := h.trackByUIDLocked(fromID, uid)
			if t == nil || !t.pending {
				break
			}
			h.mu.Unlock()
			time.Sleep(50 * time.Millisecond)
			h.mu.Lock()
		}
		if t := h.trackByUIDLocked(fromID, uid); t != nil && !t.pending {
			m := ponteMsg{ID: t.ID, To: t.ToName, At: t.At, State: t.State, Dup: true}
			if from := h.agents[fromID]; from != nil {
				m.From, m.FromSide = from.Name, from.Side
				from.Seen = h.now().UnixMilli()
			}
			h.mu.Unlock()
			return m, nil
		}
		h.mu.Unlock()
	}
	if strings.TrimSpace(text) == "" {
		return ponteMsg{}, errors.New("mensagem vazia")
	}
	if len(text) > ponteMaxText {
		return ponteMsg{}, fmt.Errorf("mensagem grande demais (%d caracteres; máx. %d): mande um caminho de arquivo", len(text), ponteMaxText)
	}
	if what := ponteLooksSecret(text); what != "" {
		return ponteMsg{}, &ponteSendErr{msg: "o texto parece ter um segredo (" + what + "). A ponte não leva senhas, tokens nem chaves: nada foi enviado. Mande o caminho do arquivo ou peça ao usuário."}
	}
	if ponteIsStudioTarget(target) && !h.agentNamed(target, fromID) {
		return h.sendToStudio(fromID, text)
	}
	h.mu.Lock()
	h.pruneLocked()
	from := h.agents[fromID]
	if from == nil {
		h.mu.Unlock()
		return ponteMsg{}, errPonteUnknown
	}
	from.Seen = h.now().UnixMilli()
	to := h.resolveLocked(target, fromID)
	others := func() []string {
		var n []string
		for _, a := range h.agents {
			if a.ID != fromID && !h.barredLocked(fromID, a.ID) {
				n = append(n, ponteLabel(a))
			}
		}
		for id, k := range h.known {
			if id != fromID && h.agents[id] == nil && !h.barredLocked(fromID, id) {
				n = append(n, ponteLabel(k.agent())+" [fora da ponte]")
			}
		}
		for _, a := range h.rede {
			if !h.barredLocked(fromID, a.ID) {
				n = append(n, a.Name+" (outro PC: "+a.PC+")")
			}
		}
		sort.Strings(n)
		return n
	}
	switch {
	case len(to) == 0:
		o := others()
		refusal := h.refusalLocked(fromID, target, o)
		h.mu.Unlock()
		if refusal != nil {
			return ponteMsg{}, refusal
		}
		if len(o) == 0 {
			return ponteMsg{}, &ponteSendErr{msg: "ninguém mais está na ponte nem é conhecido dela. Abra o agente do outro lado (com a ponte registrada nele) e tente de novo."}
		}
		return ponteMsg{}, &ponteSendErr{msg: fmt.Sprintf("ninguém responde por %q. Conhecidos da ponte:\n- %s\nRepita com o nome de um deles (só o nome, sem o lado e a pasta). Quem está fora da ponte recebe quando voltar.", target, strings.Join(o, "\n- ")), names: o}
	case len(to) > 1:
		var n []string
		for _, a := range to {
			l := ponteLabel(a)
			if !a.Online {
				l += " [fora da ponte]"
			}
			n = append(n, l)
		}
		h.mu.Unlock()
		return ponteMsg{}, &ponteSendErr{msg: "mais de um agente responde por " + fmt.Sprintf("%q", target) + ":\n- " + strings.Join(n, "\n- ") +
			"\nNada foi enviado. Se a pessoa já disse qual é, use esse nome exato; senão pergunte a ela qual.", names: n}
	}
	dst := to[0]
	if dst.peer != "" && h.redeGate != nil {
		if why := h.redeGate(fromID, dst.peer); why != "" {
			h.mu.Unlock()
			return ponteMsg{}, &ponteSendErr{msg: why}
		}
	}
	return h.storeLocked(fromID, from.Name, from.Side, "", dst, text, uid)
}

// storeLocked: guarda a mensagem na caixa do destino, com recibo, e grava no
// disco antes de devolver. Chamada com h.mu travado; devolve com ela solta.
// fromPC != "": veio de outro PC (ponte_rede.go).
func (h *ponteHub) storeLocked(fromID, fromName, fromSide, fromPC string, dst *ponteAgent, text, uid string) (ponteMsg, error) {
	if err := h.roomLocked(dst.ID, dst.Name, len(text)); err != nil {
		h.mu.Unlock()
		return ponteMsg{}, err
	}
	h.seq++
	m := ponteMsg{ID: h.seq, From: fromName, FromSide: fromSide, FromPC: fromPC, To: dst.Name, Text: text, At: h.now().UnixMilli()}
	live := h.agents[dst.ID]
	if live == nil && dst.peer != "" && dst.Online {
		live = dst // agente de outro PC, ligado lá agora
	}
	// Toda mensagem entre agentes tem recibo (estado para o remetente e aviso
	// de atraso). A quem está ligado: "enviada", sem avisos de entregue/lida.
	t := &ponteTrack{ID: m.ID, FromID: fromID, ToID: dst.ID, ToName: dst.Name, At: m.At, UID: uid}
	if h.pausedLocked(dst.ID) {
		m.State, m.Paused, t.State = "guardada", true, "guardada"
	} else if live != nil {
		m.State, t.State, t.Quiet = "enviada", "enviada", true
	} else {
		m.State, m.ToSeen, t.State = "guardada", dst.Seen, "guardada"
	}
	// pendente até gravar: não é oferecida ao destino nem confirma um reenvio
	t.pending = true
	h.track[m.ID] = t
	h.enqueueLocked(dst.ID, m, fromID, true)
	// gravada antes de responder: o Studio pode fechar logo depois (a cópia é
	// tirada sob a trava; o JSON e o disco ficam fora dela)
	snap := h.snapshotLocked()
	hasHist := h.hist != nil
	h.mu.Unlock()
	secret := hasHist && ponteLooksSecret(text) != ""
	err := h.saveSnapshot(snap)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		// não ficou no disco: desfaz e diz por quê (nunca "guardada" sem estar)
		h.dropMsgLocked(dst.ID, m.ID)
		delete(h.track, m.ID)
		return ponteMsg{}, fmt.Errorf("não consegui guardar a mensagem no disco (%v); nada foi enviado", err)
	}
	t.pending = false
	h.histAddLocked(m, t.FromID, t.ToID, t.State, secret)
	if a := h.agents[dst.ID]; a != nil { // agora pode ser oferecida
		select {
		case a.wake <- struct{}{}:
		default:
		}
	}
	if dst.peer != "" && h.redeKick != nil {
		select {
		case h.redeKick <- struct{}{}:
		default:
		}
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// o próprio Studio na ponte (pausa combinada, pausa.go)
// ---------------------------------------------------------------------------

// ponteStudioName: o remetente das mensagens que o Studio manda a pedido do
// usuário, e o destino com que o agente responde a elas.
const (
	ponteStudioName = "Beth Studio"
	ponteStudioSide = "studio"
)

// ponteIsStudioTarget: "Beth Studio", "beth-studio", "studio".
func ponteIsStudioTarget(target string) bool {
	k := normKey(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(target), "@")))
	return k == normKey(ponteStudioName) || k == "studio"
}

// agentNamed: algum agente (ligado ou conhecido) tem exatamente esse nome? Um
// agente chamado "BETH-STUDIO" não pode virar o próprio Studio pela busca
// tolerante ("beth-studio" = "Beth Studio"). Só conta quem `from` alcança.
func (h *ponteHub) agentNamed(target, from string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(target), "@"))
	if strings.EqualFold(t, ponteStudioName) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, a := range h.agents {
		if strings.EqualFold(a.Name, t) && !h.barredLocked(from, id) {
			return true
		}
	}
	for id, k := range h.known {
		if strings.EqualFold(k.Name, t) && !h.barredLocked(from, id) {
			return true
		}
	}
	return false
}

// errPonteNoStudioAsk: resposta ao Studio sem pedido dele em andamento.
var errPonteNoStudioAsk = errors.New("nenhum pedido do Beth Studio em andamento; nada foi entregue")

// setStudioInbox: quem recebe o que os agentes mandam para "Beth Studio"
// (nil = ninguém). fn devolve erro quando não há pedido em andamento.
func (h *ponteHub) setStudioInbox(fn func(fromID, fromName, text string) error) {
	h.mu.Lock()
	h.studioInbox = fn
	h.mu.Unlock()
}

func (h *ponteHub) sendToStudio(fromID, text string) (ponteMsg, error) {
	h.mu.Lock()
	h.pruneLocked()
	from := h.agents[fromID]
	if from == nil {
		h.mu.Unlock()
		return ponteMsg{}, errPonteUnknown
	}
	from.Seen = h.now().UnixMilli()
	h.seq++
	m := ponteMsg{ID: h.seq, From: from.Name, FromSide: from.Side, To: ponteStudioName, Text: text, At: h.now().UnixMilli()}
	inbox := h.studioInbox
	id, name := from.ID, from.Name
	h.mu.Unlock()
	if inbox == nil {
		return ponteMsg{}, errPonteNoStudioAsk
	}
	if err := inbox(id, name, text); err != nil {
		return ponteMsg{}, err
	}
	return m, nil
}

// sendFromStudio põe na fila do agente `agentID` (id na ponte) uma mensagem
// do próprio Studio. O agente a vê como vinda do Beth Studio a pedido do
// usuário (ponteFormat), nunca como de outro agente.
func (h *ponteHub) sendFromStudio(agentID, text string) (ponteMsg, error) {
	if strings.TrimSpace(text) == "" || len(text) > ponteMaxText {
		return ponteMsg{}, errors.New("mensagem vazia ou grande demais")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	dst := h.findForSessionLocked(agentID)
	if dst == nil {
		return ponteMsg{}, errPonteUnknown
	}
	h.seq++
	m := ponteMsg{ID: h.seq, From: ponteStudioName, FromSide: ponteStudioSide, To: dst.Name, Text: text, At: h.now().UnixMilli()}
	h.enqueueLocked(dst.ID, m, "", false)
	h.histAddLocked(m, "", dst.ID, "guardada", ponteLooksSecret(text) != "")
	h.dirtyLocked()
	return m, nil
}

// findSession: o agente da ponte que atende a sessão do Claude `sid`.
func (h *ponteHub) findSession(sid string) (ponteAgent, bool) {
	if !validSessionID(sid) {
		return ponteAgent{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	a := h.findForSessionLocked("cc-" + sid)
	if a == nil {
		return ponteAgent{}, false
	}
	return *h.viewLocked(a), true
}

// ack: o modelo leu as mensagens até o id `upto`.
func (h *ponteHub) ack(id string, upto int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if a := h.agents[id]; a != nil && upto > a.lastRead {
		a.lastRead = upto
	}
	h.readLocked(id, upto)
}

// unread: registered=false se o agente não está na ponte; n = mensagens
// entregues ainda não lidas pelo modelo (0 ou 1: só importa se há alguma).
// O id pode ser o do hook ("cc-<sessão atual>"): ver findForSessionLocked.
func (h *ponteHub) unread(id string) (registered bool, n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.findForSessionLocked(id)
	if a == nil {
		return false, 0
	}
	if h.pausedLocked(a.ID) {
		return true, min(1, int(h.studioTopLocked(a.ID)))
	}
	if a.lastSent > a.lastRead {
		return true, 1
	}
	return true, 0
}

// wakeCheck é o unread do hook: cada resposta "não lida" acorda a sessão uma
// vez; pela mesma mensagem, no máximo ponteMaxWakes vezes.
func (h *ponteHub) wakeCheck(id string) (registered bool, n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.findForSessionLocked(id)
	if a == nil {
		return false, 0
	}
	top := a.lastSent
	if h.pausedLocked(a.ID) {
		// entrega pausada: só um pedido do próprio Studio acorda
		if top = h.studioTopLocked(a.ID); top == 0 {
			return true, 0
		}
	} else if top <= a.lastRead {
		return true, 0
	}
	if a.wokeFor != top {
		a.wokeFor, a.wakes = top, 0
	}
	if a.wakes >= ponteMaxWakes {
		return true, 0
	}
	a.wakes++
	return true, 1
}

// notifyWait espera até `timeout` por mensagem não lida (sem consumir nada e
// sem renovar o sinal de vida: quem espera aqui é o hook, não o agente).
func (h *ponteHub) notifyWait(ctx context.Context, id string, timeout time.Duration) (bool, int) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		reg, n := h.wakeCheck(id)
		if !reg || n > 0 {
			return reg, n
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			return true, 0
		case <-ctx.Done():
			return true, 0
		}
	}
}

// wait devolve a fila do agente; vazia, espera até timeout ou ctx.
func (h *ponteHub) wait(ctx context.Context, id string, timeout time.Duration) ([]ponteMsg, error) {
	return h.waitAs(ctx, id, 0, timeout)
}

// waitAs: pid = o processo que pede (0 = servidor antigo, não diz). Um
// processo substituído por outro da mesma sessão não recebe mais nada.
func (h *ponteHub) waitAs(ctx context.Context, id string, pid int, timeout time.Duration) ([]ponteMsg, error) {
	return h.waitProto(ctx, id, pid, timeout, 0, nil, false)
}

// waitV2: o /wait do protocolo 2. got = os ids que o cliente recebeu desde o
// último /wait (viram "entregue"); a caixa só esvazia na leitura (/ack), e o
// que foi devolvido e não confirmado volta no próximo /wait.
func (h *ponteHub) waitV2(ctx context.Context, id string, pid int, timeout time.Duration, got []int64) ([]ponteMsg, error) {
	return h.waitProto(ctx, id, pid, timeout, 2, got, false)
}

// waitProto: v = o protocolo do cliente. No 3, `paused` é o que o cliente sabe
// da pausa: quando ela muda, a espera volta na hora (vazia) para ele saber.
func (h *ponteHub) waitProto(ctx context.Context, id string, pid int, timeout time.Duration, v int, got []int64, paused bool) ([]ponteMsg, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		h.mu.Lock()
		if g, ok := h.gone[id]; ok && pid != 0 && g.pid == pid {
			h.mu.Unlock()
			return nil, errPonteSuperseded
		}
		a := h.agents[id]
		if a == nil {
			h.mu.Unlock()
			return nil, errPonteUnknown
		}
		if pid != 0 && a.PID != 0 && a.PID != pid {
			h.mu.Unlock()
			return nil, errPonteSuperseded
		}
		a.Seen = h.now().UnixMilli()
		var q []ponteMsg
		if v >= 2 {
			if len(got) > 0 {
				h.confirmLocked(id, pid, got)
				got = nil
			}
			q = h.offerLocked(id, pid, v)
		} else {
			q = h.takeBoxLocked(id)
		}
		if len(q) > 0 {
			h.mu.Unlock()
			return q, nil
		}
		wake := a.wake
		changed := v >= 3 && h.clientPausedLocked(id) != paused
		h.mu.Unlock()
		if changed {
			return []ponteMsg{}, nil
		}
		if timeout <= 0 {
			return []ponteMsg{}, nil
		}
		select {
		case <-wake:
		case <-deadline.C:
			return []ponteMsg{}, nil
		case <-ctx.Done():
			return []ponteMsg{}, nil
		}
	}
}

var ponte = newPonteHub()

// ---------------------------------------------------------------------------
// nome atual da sessão do Claude (/rename) relido pelo Studio
// ---------------------------------------------------------------------------
//
// O nome na ponte acompanha o nome da sessão, e a pessoa o troca sem reabrir
// a sessão. Servidores MCP de builds antigos só mandam o nome quando entram
// na ponte; por isso o próprio Studio relê o nome de cada agente de tempos
// em tempos e quando um ponte_enviar não acha ninguém. No Claude, a fonte é
// ~/.claude/sessions/<pid>.json. No Muse, é o logged_session_name da sessão
// (o Muse começa com um nome automático e troca depois). O nome velho fica
// como apelido: quem ainda usa o nome antigo continua achando o agente.

const (
	ponteNamesEvery  = 20 * time.Second // releitura de fundo
	ponteNamesMinGap = 3 * time.Second  // releitura na hora de um envio
	ponteMaxAliases  = 8
)

// ponteNameReq: o que o Studio sabe de um agente para achar a sessão dele.
type ponteNameReq struct {
	ID, Side, Cwd, Session, Tool string
	PID                          int
}

// ponteNameInfo: o nome atual da sessão do Claude do agente.
type ponteNameInfo struct {
	Name string
	User bool // a pessoa deu o nome (/rename, --name); senão é automático
}

// ponteLookupName acha o nome atual da sessão (ponte_session_names.go no
// Windows). Variável para os testes.
var ponteLookupName = ponteSessionLookup

func (a *ponteAgent) hasAliasLocked(n string) bool {
	for _, al := range a.Aliases {
		if strings.EqualFold(al, n) {
			return true
		}
	}
	return false
}

func (a *ponteAgent) addAliasLocked(n string) {
	n = strings.TrimSpace(n)
	if n == "" || strings.EqualFold(n, a.Name) || a.hasAliasLocked(n) {
		return
	}
	a.Aliases = append(a.Aliases, n)
	if len(a.Aliases) > ponteMaxAliases {
		a.Aliases = a.Aliases[len(a.Aliases)-ponteMaxAliases:]
	}
}

func (a *ponteAgent) dropAliasLocked(n string) {
	out := a.Aliases[:0]
	for _, al := range a.Aliases {
		if !strings.EqualFold(al, n) {
			out = append(out, al)
		}
	}
	a.Aliases = out
	if len(a.Aliases) == 0 {
		a.Aliases = nil
	}
}

// aliasMatchLocked: o que foi dito é um nome antigo deste agente.
func (a *ponteAgent) aliasMatchLocked(raw, key string) bool {
	for _, al := range a.Aliases {
		if strings.EqualFold(al, raw) || (key != "" && normKey(al) == key) {
			return true
		}
	}
	return false
}

// nameReqs: os agentes vivos, para reler os nomes fora da trava.
func (h *ponteHub) nameReqs() []ponteNameReq {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	out := make([]ponteNameReq, 0, len(h.agents))
	for _, a := range h.agents {
		out = append(out, ponteNameReq{ID: a.ID, Side: a.Side, Cwd: a.Cwd, Session: a.Session, Tool: a.Tool, PID: a.PID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// applyName troca o nome do agente pelo nome atual da sessão. O nome dado
// pela pessoa (/rename) sempre vale; um nome automático só substitui o da
// pasta ou outro automático lido antes. O nome velho vira apelido.
func (h *ponteHub) applyName(id string, pid int, info ponteNameInfo) bool {
	n := cleanAgentName(info.Name)
	if n == "" || ponteIsConversa(id) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.agents[id]
	if a == nil || a.PID != pid {
		return false
	}
	// Nome que o harness escolheu fica até um /rename de verdade.
	if !info.User && a.harnessName {
		return false
	}
	if !info.User && a.sessName == "" && !ponteDefaultish(a.Name, a.Side) {
		return false
	}
	if a.Name == n || (a.sessName == n && strings.HasPrefix(a.Name, n+" ")) {
		a.sessName = n // igual, ou "N 2" porque outro agente já tem N
		return false
	}
	name, k := n, 2
	for h.nameTakenLocked(name, id) {
		name = fmt.Sprintf("%s %d", n, k)
		k++
	}
	old := a.Name
	a.Name, a.sessName = name, n
	if info.User {
		a.harnessName = false
	}
	a.addAliasLocked(old)
	a.dropAliasLocked(name)
	h.rememberLocked(a)
	return true
}

// setName troca o nome de um agente que está na ponte. O nome anterior vira
// apelido. Vale para qualquer ferramenta: quem está ligado com o mesmo nome
// ganha " 2"; quem já saiu não empurra sufixo.
func (h *ponteHub) setName(id, name string) (*ponteAgent, error) {
	name = cleanAgentName(name)
	if name == "" {
		return nil, errors.New("diga o nome")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.agents[id]
	if a == nil {
		return nil, errPonteUnknown
	}
	base := name
	if !strings.EqualFold(a.Name, name) {
		n := 2
		for h.nameTakenLocked(name, id) {
			name = fmt.Sprintf("%s %d", base, n)
			n++
		}
		old := a.Name
		a.Name = name
		a.addAliasLocked(old)
		a.dropAliasLocked(name)
	}
	a.sessName = base
	a.harnessName = true
	h.rememberLocked(a)
	return h.viewLocked(a), nil
}

// setNameByPlace: o CLI não tem o id. Acha o agente desta pasta e ferramenta
// (o que está ligado; senão o ausente visto por último) e troca o nome.
func (h *ponteHub) setNameByPlace(side, cwd, tool, name string) (*ponteAgent, error) {
	name = cleanAgentName(name)
	if name == "" {
		return nil, errors.New("diga o nome")
	}
	side = normSide(side)
	tool = ponteCleanTool(tool)
	ck := ponteCwdKey(cwd)
	h.mu.Lock()
	var ids []string
	for _, a := range h.agents {
		if a.transient || a.Side != side || ponteCwdKey(a.Cwd) != ck {
			continue
		}
		if tool != "" && a.Tool != "" && a.Tool != tool {
			continue
		}
		ids = append(ids, a.ID)
	}
	knownID := ""
	if len(ids) == 0 {
		var best *ponteKnown
		for id, k := range h.known {
			if h.agents[id] != nil || k.Side != side || ponteCwdKey(k.Cwd) != ck {
				continue
			}
			if tool != "" && k.Tool != "" && k.Tool != tool {
				continue
			}
			if best == nil || k.Seen > best.Seen {
				best, knownID = k, id
			}
		}
	}
	if len(ids) == 0 && knownID != "" {
		k := h.known[knownID]
		if !strings.EqualFold(k.Name, name) {
			old := k.Name
			k.Name = name
			if old != "" {
				k.Aliases = append(k.Aliases, old)
				if len(k.Aliases) > ponteMaxAliases {
					k.Aliases = k.Aliases[len(k.Aliases)-ponteMaxAliases:]
				}
			}
			h.dirtyLocked()
		}
		v := k.agent()
		h.fillBoxLocked(v)
		h.mu.Unlock()
		return v, nil
	}
	h.mu.Unlock()
	if len(ids) > 1 {
		return nil, errors.New("há mais de um agente desta pasta na ponte")
	}
	if len(ids) == 1 {
		return h.setName(ids[0], name)
	}
	return nil, errors.New("ninguém desta pasta está na ponte")
}

// refreshNames relê o nome da sessão de cada agente. force=false respeita
// ponteNamesMinGap (chamada na hora de um envio).
func (h *ponteHub) refreshNames(force bool) {
	h.namesMu.Lock()
	defer h.namesMu.Unlock()
	if !force && time.Since(h.namesAt) < ponteNamesMinGap {
		return
	}
	h.namesAt = time.Now()
	for _, r := range h.nameReqs() {
		h.applyName(r.ID, r.PID, ponteLookupName(r))
	}
}

// refreshOne relê o nome de um agente só (na hora em que ele entra na ponte).
func (h *ponteHub) refreshOne(id string) (ponteAgent, bool) {
	h.mu.Lock()
	a := h.agents[id]
	var r ponteNameReq
	if a != nil {
		r = ponteNameReq{ID: a.ID, Side: a.Side, Cwd: a.Cwd, Session: a.Session, Tool: a.Tool, PID: a.PID}
	}
	h.mu.Unlock()
	if a == nil {
		return ponteAgent{}, false
	}
	h.applyName(r.ID, r.PID, ponteLookupName(r))
	h.mu.Lock()
	defer h.mu.Unlock()
	a = h.agents[id]
	if a == nil {
		return ponteAgent{}, false
	}
	return *h.viewLocked(a), true
}

// runPonteNames: releitura de fundo dos nomes enquanto a ponte estiver ligada.
func runPonteNames(ctx context.Context) {
	t := time.NewTicker(ponteNamesEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if settings.ponte().Enabled {
			ponte.refreshNames(true)
		}
	}
}

// ---------------------------------------------------------------------------
// arquivo de descoberta (<dados>\ponte.json)
// ---------------------------------------------------------------------------

type ponteDiscovery struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

var ponteAddr struct {
	mu        sync.Mutex
	url, tok  string
	dir       string
	published bool
}

// ponteSetAddr: chamado pelo main depois de abrir a porta.
func ponteSetAddr(dir, url, token string) {
	ponteAddr.mu.Lock()
	ponteAddr.dir, ponteAddr.url, ponteAddr.tok = dir, url, token
	ponteAddr.mu.Unlock()
	ponteSync(settings.ponte().Enabled)
}

// ponteSync grava ou apaga o ponte.json conforme a ponte esteja ligada.
func ponteSync(enabled bool) {
	ponteAddr.mu.Lock()
	defer ponteAddr.mu.Unlock()
	if ponteAddr.dir == "" || ponteAddr.url == "" {
		return
	}
	p := filepath.Join(ponteAddr.dir, ponteFileName)
	if enabled {
		b, _ := json.Marshal(ponteDiscovery{URL: ponteAddr.url, Token: ponteAddr.tok, PID: os.Getpid()})
		_ = os.MkdirAll(ponteAddr.dir, 0o755)
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err == nil {
			_ = os.Rename(tmp, p)
			ponteAddr.published = true
		}
		// o registro do WSL (modo servidor Linux) roda este arquivo: ver ponteLinuxLauncher
		_, _ = ponteWriteLauncher(ponteAddr.dir)
		// ponte v2: o instalador do programa Linux (o comando "à mão" usa este arquivo)
		_, _ = ponteWriteInstaller(ponteAddr.dir)
		return
	}
	ponteRemoveOwnLocked(p)
}

// ponteUnpublish: ao sair, apaga o arquivo só se ele ainda é deste Studio.
func ponteUnpublish() {
	ponteAddr.mu.Lock()
	defer ponteAddr.mu.Unlock()
	if ponteAddr.dir != "" {
		ponteRemoveOwnLocked(filepath.Join(ponteAddr.dir, ponteFileName))
	}
}

func ponteRemoveOwnLocked(p string) {
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var d ponteDiscovery
	if json.Unmarshal(b, &d) == nil && d.PID == os.Getpid() {
		_ = os.Remove(p)
	}
	ponteAddr.published = false
}

// ---------------------------------------------------------------------------
// registrar o servidor MCP no Claude (Windows e WSL)
// ---------------------------------------------------------------------------

// ponteToolPath: o bethstudio-tool.exe ao lado deste programa.
var ponteToolPath = func() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(self), "bethstudio-tool.exe")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// ponteLinuxPath: o servidor MCP Linux (bethstudio-ponte-linux-amd64) ao lado deste programa.
var ponteLinuxPath = func() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(self), "bethstudio-ponte-linux-amd64")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// ponteLinuxLauncher: o Claude do WSL não executa o bethstudio-ponte-linux-amd64
// direto do /mnt/c. Este sh copia o arquivo (lendo com read()) para
// ~/.cache/bethstudio-ponte/ponte-<sha256> no disco do Linux e faz exec de lá.
//
// Por quê (2026-11-30): no WSL2 o /mnt/c (drvfs, 9p) guarda as páginas de um
// executável pelo caminho enquanto algum processo ainda o tem mapeado. Ao
// trocar o arquivo por uma versão nova com o mesmo nome, os servidores da ponte
// que ainda rodavam a versão velha deixaram no cache páginas das duas versões
// misturadas: o mmap do arquivo novo diferia do read() em 868 páginas e todo
// servidor novo morria com SIGSEGV antes do main (Claude: "CONNECTION_CLOSED").
// Com outro nome ou fora do /mnt/c o mesmo arquivo funcionava. O nome no cache
// depende do conteúdo, então cada versão tem o seu e nunca herda páginas velhas.
//
// O exec mantém o pid: o pai do servidor continua sendo o Claude (o servidor
// acha a sessão por ele). Se a cópia falhar, roda o arquivo do /mnt/c como antes.
// Guarda as 3 cópias mais novas (fora a que vai rodar).
//
// Desde 2026-12-03 este texto vai num ARQUIVO (ponteLauncherName, na pasta de
// dados, gravado por ponteWriteLauncher) e o registro do MCP só tem caminhos
// literais: `sh <arquivo> <servidor> ponte-mcp --lado wsl`. Antes ia inteiro no
// registro (`sh -c '<texto>'`) e o Studio o mandava por `wsl.exe -d D -- bash
// -lic ...`: sem --exec o wsl.exe passa a linha pelo shell de login, que
// expandia todos os $ antes do `claude mcp add` (o registro ficou com
// `src=; ... exec "" ""` e todo servidor da ponte no WSL morria). Ver
// ponte_registro.go.
const ponteLinuxLauncher = `#!/bin/sh
# Beth Studio: lançador do servidor da ponte de agentes no WSL (gravado pelo
# Studio; não edite: ele é regravado). Uso: sh <este arquivo> <servidor> args...
src=$1; shift
d=$XDG_CACHE_HOME; [ -n "$d" ] || d=$HOME/.cache; d=$d/bethstudio-ponte
h=$(sha256sum "$src" 2>/dev/null | cut -c1-16)
b=$d/ponte-$h
if [ -n "$h" ] && { [ -x "$b" ] || { mkdir -p "$d" && cp "$src" "$b.$$" && chmod 755 "$b.$$" && mv -f "$b.$$" "$b"; }; }; then
  ls -1t "$d" | grep '^ponte-[0-9a-f]*$' | grep -v "^ponte-$h\$" | tail -n +4 | while read -r o; do rm -f "$d/$o"; done
  exec "$b" "$@"
fi
rm -f "$b.$$"
exec "$src" "$@"
`

// ponteWSLLinuxCommand: o registro do servidor Linux da ponte no Claude do WSL
// (caminhos já no formato /mnt/c/...). Só caminhos literais: o lançador está
// no arquivo <dados>/bethstudio-ponte-launch.sh (ver ponteLinuxLauncher).
func ponteWSLLinuxCommand(dataDirWSL, linWSL string) string {
	return "claude mcp add --scope user " + ponteServerName + " -e BETHSTUDIO_PONTE_DIR=" + shSingleQuote(dataDirWSL) +
		" -- sh " + shSingleQuote(dataDirWSL+"/"+ponteLauncherName) + " " + shSingleQuote(linWSL) + " ponte-mcp --lado wsl"
}

func shSingleQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func winQuote(s string) string { return `"` + s + `"` }

// ponteCommands: o que o usuário cola em cada lado (e o que o Studio roda).
func ponteCommands(tool string) (win, wsl, wslPush, winPush string) {
	win = "claude mcp add --scope user " + ponteServerName + " -- " + winQuote(tool) + " ponte-mcp"
	// WSLENV: sem isto o .exe do Windows não recebe o id da sessão do Claude do WSL
	// (e, com ele, o nome da sessão e o "ouvir sozinho" não funcionam). O socket
	// de mensagens traz o pid do Claude: com ele o servidor acha a sessão atual
	// (--resume, /clear) e percebe quando o Claude morreu.
	wsl = "claude mcp add --scope user " + ponteServerName + " -e WSLENV=CLAUDE_CODE_SESSION_ID:CLAUDE_CODE_MESSAGING_SOCKET -- " + shSingleQuote(windowsPathToWSLMount(tool)) + " ponte-mcp --lado wsl"
	// Servidor Linux pela placa do WSL: sem processo do Windows por agente.
	// Ponte v2: o programa instalado em ~/.local/bin, chamado direto
	// (ponte_wsl_native.go).
	if lin := ponteLinuxPath(); lin != "" && settings.ponte().WSLLinux {
		wsl = ponteWSLManualCommand(windowsPathToWSLMount(dataDir()), windowsPathToWSLMount(lin))
	}
	winPush = "claude --dangerously-load-development-channels server:" + ponteServerName
	wslPush = winPush
	return
}

// claudeExe: o claude.exe do Windows (PATH ou o instalador nativo).
func claudeExe() string {
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	if up := os.Getenv("USERPROFILE"); up != "" {
		p := filepath.Join(up, ".local", "bin", "claude.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

var ponteRun = func(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hideChildWindow(&cmd.SysProcAttr)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(strings.ReplaceAll(string(out), "\x00", "")), err
}

// ponteHookSettingsPath: o settings.json de usuário do Claude em cada lado.
func ponteHookSettingsPath(ctx context.Context, target, distro string) (string, error) {
	switch target {
	case "windows":
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", errors.New("não achei a pasta do usuário")
		}
		return filepath.Join(home, ".claude", "settings.json"), nil
	case "wsl":
		home, err := ponteWSLHomeUNC(ctx, distro) // ponte_registro.go
		if err != nil {
			return "", err
		}
		return home + `\.claude\settings.json`, nil
	}
	return "", errors.New("destino inválido")
}

// ponteSetupHook: ligar/desligar/verificar o "ouvir sozinho" (hook) num lado.
func ponteSetupHook(ctx context.Context, target, distro, action string) (bool, string, error) {
	tool := ponteToolPath()
	if tool == "" && action == "hook-add" {
		return false, "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
	}
	path, err := ponteHookSettingsPath(ctx, target, distro)
	if err != nil {
		return false, "", err
	}
	op := strings.TrimPrefix(action, "hook-")
	command := ponteHookCommand(tool, target == "wsl")
	installed := ""
	if target == "wsl" && op == "add" && ponteNativeWSL() {
		// ponte v2: o hook chama o programa Linux direto (sem o .exe pelo interop)
		bin, out, ierr := ponteWSLInstallNative(ctx, distro)
		if ierr != nil {
			return false, out, ierr
		}
		command, installed = shSingleQuote(bin)+" "+ponteHookMarker, out
	}
	on, msg, err := ponteHookApply(path, op, command)
	if err != nil {
		return false, "", err
	}
	msg = ponteJoinOut(msg, installed)
	if op == "check" {
		if on {
			msg = "Ligado neste lado."
		} else {
			msg = "Desligado neste lado."
		}
	}
	return on, msg + "\n(" + path + ")", nil
}

// ponteSetup: action add | remove | check, em "windows" ou "wsl" (distro).
// hook-add | hook-remove | hook-check tratam o "ouvir sozinho".
func ponteSetup(ctx context.Context, target, distro, action string) (bool, string, error) {
	if target == ponteMacSide {
		return ponteSetupMac(ctx, action) // ponte_mac.go (registro e "ouvir sozinho")
	}
	if strings.HasPrefix(action, "hook-") {
		return ponteSetupHook(ctx, target, distro, action)
	}
	tool := ponteToolPath()
	if tool == "" && action == "add" {
		return false, "", errors.New("não achei o bethstudio-tool.exe ao lado do Studio")
	}
	win, wsl, _, _ := ponteCommands(tool)
	switch target {
	case "windows":
		c := claudeExe()
		if c == "" {
			return false, "", errors.New("não achei o Claude Code no Windows (comando claude). Instale-o ou cole o comando à mão.")
		}
		switch action {
		case "check":
			out, err := ponteRun(ctx, c, "mcp", "get", ponteServerName)
			return err == nil, out, nil
		case "remove":
			out, err := ponteRun(ctx, c, "mcp", "remove", "--scope", "user", ponteServerName)
			return false, out, err
		case "add":
			if err := ponteArgsLiteral(tool); err != nil {
				return false, "", err
			}
			bak := ponteBackupClaudeJSON(ponteClaudeJSONPathWindows())
			_, _ = ponteRun(ctx, c, "mcp", "remove", "--scope", "user", ponteServerName)
			out, err := ponteRun(ctx, c, "mcp", "add", "--scope", "user", ponteServerName, "--", tool, "ponte-mcp")
			_ = win
			if err == nil {
				ponteRegClear("windows", "")
			}
			return err == nil, ponteJoinOut(out, bak), err
		}
	case "wsl":
		if !safeDistroName(distro) {
			return false, "", errors.New("distro do WSL inválida")
		}
		var script, installed string
		switch action {
		case "check":
			script = "command -v claude >/dev/null || { echo 'Claude Code não encontrado neste WSL'; exit 3; }; claude mcp get " + ponteServerName
		case "remove":
			script = "claude mcp remove --scope user " + ponteServerName
		case "add":
			if ponteNativeWSL() {
				// ponte v2: instala o programa Linux em ~/.local/bin e registra
				// esse caminho direto (migra o registro antigo, .exe ou lançador)
				bin, out, err := ponteWSLInstallNative(ctx, distro)
				if err != nil {
					return false, out, err
				}
				wsl, installed = ponteWSLClaudeAdd(bin), out
			}
			if err := ponteArgsLiteral(wsl); err != nil {
				return false, "", err
			}
			script = "command -v claude >/dev/null || { echo 'Claude Code não encontrado neste WSL'; exit 3; }; " +
				ponteWSLBackupScript(time.Now()) +
				"claude mcp remove --scope user " + ponteServerName + " >/dev/null 2>&1; " + wsl
		default:
			return false, "", errors.New("ação inválida")
		}
		// -i: o PATH do nvm costuma vir do .bashrc. --exec: sem ele o wsl.exe
		// passa a linha pelo shell de login, que expande os $ do script antes
		// do bash (foi assim que o registro do WSL ficou com `exec "" ""`).
		out, err := ponteRunWSLScript(ctx, distro, script)
		if action == "add" && err == nil {
			ponteRegClear("wsl", distro)
		}
		return err == nil && action != "remove", ponteJoinOut(ponteCleanBashNoise(out), installed), func() error {
			if action == "check" {
				return nil
			}
			return err
		}()
	}
	return false, "", errors.New("destino inválido")
}

// ponteCleanBashNoise tira os avisos do bash interativo sem terminal.
func ponteCleanBashNoise(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "bash: cannot set terminal process group") || strings.HasPrefix(t, "bash: no job control") {
			continue
		}
		keep = append(keep, strings.TrimRight(l, "\r"))
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

// ---------------------------------------------------------------------------
// HTTP: /api/ponte/*
// ---------------------------------------------------------------------------

type ponteView struct {
	Enabled bool `json:"enabled"`
	// AvisoSemResposta: a opção do aviso "leu e não respondeu" (ponte_destino.go)
	AvisoSemResposta bool `json:"aviso_sem_resposta"`
	// "leia a ponte" sozinho (ponte_leia.go) e os agentes fora dele
	Leia     bool     `json:"leia"`
	LeiaFora []string `json:"leia_fora"`
	// ponte dos agentes do WSL pelo Linux (ponte_wsl_listen.go)
	WSLLinux     bool              `json:"wsl_linux"`
	WSLLinuxPath string            `json:"wsl_linux_path,omitempty"`
	WSLURL       string            `json:"wsl_url,omitempty"`
	WSLError     string            `json:"wsl_error,omitempty"`
	Agents       []ponteAgent      `json:"agents"`
	ToolPath     string            `json:"tool_path"`
	Distros      []string          `json:"distros"`
	Commands     map[string]string `json:"commands"`
	// outras ferramentas (ponte_tools.go): lista, configuração à mão e o
	// trecho do AGENTS.md, por lado
	Tools    []ponteToolInfo              `json:"tools"`
	Manual   map[string]map[string]string `json:"manual"`
	Snippets map[string]string            `json:"snippets"`
	// Platform: windows | darwin | linux (a tela mostra os lados que existem aqui)
	Platform string `json:"platform"`
	// MacToolPath: o servidor MCP de dentro do .app (só no Mac)
	MacToolPath string `json:"mac_tool_path,omitempty"`
}

func (s *server) servePonte(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A ponte de agentes só existe no Studio deste computador."})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/ponte")
	// tela de Configurações
	switch path {
	case "", "/":
		tool := ponteToolPath()
		win, wsl, wslPush, winPush := ponteCommands(tool)
		distros := listWSLDistros()
		if distros == nil {
			distros = []string{}
		}
		wurl, werr := ponteWSLStatus()
		manual := map[string]map[string]string{}
		for _, t := range ponteOtherTools {
			manual[t.ID] = map[string]string{"windows": ponteToolManual(t.ID, "windows", tool), "wsl": ponteToolManual(t.ID, "wsl", tool)}
		}
		macTool := ponteMacTool()
		writeJSON(w, http.StatusOK, ponteView{
			Platform: runtime.GOOS, MacToolPath: macTool,
			WSLLinux: settings.ponte().WSLLinux, WSLLinuxPath: ponteLinuxPath(), WSLURL: wurl, WSLError: werr,
			Enabled: settings.ponte().Enabled, AvisoSemResposta: settings.ponte().AvisoSemResposta, Leia: !settings.ponte().LeiaDesligado, LeiaFora: append([]string{}, settings.ponte().LeiaFora...), Agents: ponte.list(), ToolPath: tool, Distros: distros,
			Commands: map[string]string{"windows": win, "wsl": wsl, "windows_push": winPush, "wsl_push": wslPush, "mac": ponteMacCommand(macTool), "linux": ponteLinuxSelfCommand()},
			Tools:    ponteOtherTools, Manual: manual, Snippets: map[string]string{"windows": ponteToolSnippet("windows", tool), "wsl": ponteToolSnippet("wsl", tool)},
		})
		return
	case "/enable":
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		cur := settings.ponte()
		cur.Enabled = body.Enabled
		if err := settings.setPonte(cur); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		ponteSync(body.Enabled)
		// a ponte entre PCs depende desta: abre ou fecha a porta já, sem esperar o laço
		if ponteRedeSvc != nil {
			ponteRedeSvc.apply(ponteRedeCfgFromSettings())
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": body.Enabled})
		return
	case "/leia":
		s.servePonteLeia(w, r)
		return
	case "/aviso-sem-resposta":
		// POST {on}: aviso na aba Início de mensagem lida, sem resposta, com o
		// destino esperando o usuário (ponte_destino.go)
		if s.hub != nil && s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var body struct {
			On bool `json:"on"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		cur := settings.ponte()
		cur.AvisoSemResposta = body.On
		if err := settings.setPonte(cur); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		eventsLog.note("studio", "PONTE opcao aviso_sem_resposta=%v", body.On)
		writeJSON(w, http.StatusOK, map[string]bool{"on": body.On})
		return
	case "/wsl-linux":
		// POST {action: "firewall"|"check"|"on"|"off", distro}
		if s.hub != nil && s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var body struct {
			Action string `json:"action"`
			Distro string `json:"distro"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		ok, msg := ponteWSLAction(r.Context(), body.Action, body.Distro)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "message": msg})
		return
	case "/diagnostico":
		// "Ponte: N de M agentes conectados" e o porquê de cada um fora
		// (ponte_diag.go). full=1: confere os registros agora.
		// Pela porta do WSL: nunca confere (full ignorado, nada de wsl.exe).
		fromWSL := ponteFromWSL(r.Context())
		full := r.URL.Query().Get("full") == "1" && !fromWSL
		if full && s.hub != nil && s.hub.readOnly {
			full = false
		}
		d := ponteDiagNow(r.Context(), full, !fromWSL)
		if fromAgent, _ := r.Context().Value(ponteFromAgentKey{}).(bool); (fromAgent || fromWSL) && ponteGroupsOn() {
			// o pedido não diz de quem é: com um grupo fechado, nem nome nem pasta de ninguém
			for i := range d.Items {
				d.Items[i].Name, d.Items[i].Cwd = "", ""
			}
		}
		writeJSON(w, http.StatusOK, d)
		return
	case "/registro":
		// problemas achados no registro (ao abrir ou no último Verificar)
		writeJSON(w, http.StatusOK, map[string]any{"enabled": settings.ponte().Enabled, "problems": ponteRegList()})
		return
	case "/setup":
		if s.hub != nil && s.hub.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var body struct {
			Target string `json:"target"`
			Distro string `json:"distro"`
			Action string `json:"action"`
			Tool   string `json:"tool"` // codex | grok | cursor | muse | opencode ("" = Claude Code)
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		var ok bool
		var out string
		var err error
		// Claude Code: antes do `claude mcp get`, confere o que está gravado no
		// ~/.claude.json (ponte_registro.go). Estragado: avisa e não roda o get
		// (ele tentaria abrir o servidor estragado).
		if body.Tool == "" && body.Action == "check" && (body.Target == "windows" || body.Target == "wsl" || body.Target == ponteMacSide) {
			problem, found, perr := ponteRegProblemFor(r.Context(), body.Target, body.Distro)
			ponteRegRecord(body.Target, body.Distro, problem, found, perr)
			if perr == nil && found && problem != "" {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "problem": problem,
					"output": "Registro estragado: " + problem + ".\nUse \"Registrar de novo\" (guarda uma cópia do .claude.json antes)."})
				return
			}
		}
		if body.Tool != "" {
			ok, out, err = ponteSetupTool(r.Context(), body.Tool, body.Target, body.Distro, body.Action)
		} else {
			ok, out, err = ponteSetup(r.Context(), body.Target, body.Distro, body.Action)
		}
		resp := map[string]any{"ok": ok, "output": out}
		if err != nil {
			resp["error"] = err.Error()
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	// ponte entre PCs na rede local (ponte_rede_api.go)
	if path == "/rede" || strings.HasPrefix(path, "/rede/") {
		s.servePonteRede(w, r, strings.TrimPrefix(path, "/rede"))
		return
	}
	// abrir e comandar agentes: as opções e o "Pedir revisão" da tela (ponte_comanda_wire.go)
	switch path {
	case "/comandar":
		s.servePonteComandar(w, r)
		return
	case "/revisao":
		s.servePonteRevisao(w, r)
		return
	}
	// tela Ferramentas › "Mensagens da ponte" (ponte_tela.go): só a janela
	if path == "/mensagens" || strings.HasPrefix(path, "/mensagens/") {
		s.servePonteMensagens(w, r, strings.TrimPrefix(path, "/mensagens"))
		return
	}
	// rotas dos agentes (servidor MCP)
	if !settings.ponte().Enabled {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "A ponte de agentes está desligada (Configurações > Ponte de agentes)."})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if path == "/cmd" {
		s.servePonteCmd(w, r)
		return
	}
	var req struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Side      string `json:"side"`
		Cwd       string `json:"cwd"`
		PID       int    `json:"pid"`
		To        string `json:"to"`
		Text      string `json:"text"`
		TimeoutMS int    `json:"timeout_ms"`
		Upto      int64  `json:"upto"`
		AutoName  bool   `json:"auto_name"` // o nome veio da pasta, não de uma escolha
		UserName  bool   `json:"user_name"` // o cliente diz que este nome foi escolhido (sessão, --nome)
		Session   string `json:"session"`   // id atual da sessão do Claude (registro do Claude)
		Tool      string `json:"tool"`      // claude, codex, cursor, grok...
		Transient bool   `json:"transient"` // chamada do CLI (ponte ler/enviar)
		ClaudePID int    `json:"claude_pid"`
		NoWait    bool   `json:"nowait"` // /wait: devolve na hora (ponte ler)
		// protocolo 2 (ponte v2): confirmação de recebimento e reenvio idempotente
		V    int     `json:"v"`
		Got  []int64 `json:"got"` // /wait: ids recebidos desde o último /wait
		UID  string  `json:"uid"` // /send: id do cliente para a mensagem
		Bin  string  `json:"bin"` // /register: linux | windows
		PPID int     `json:"ppid"`
		// comando de terminal: quem o rodou e os filhos dele (ponte_origem.go). As: ele já foi
		// reconhecido como o agente `id`, que continua ligado pelo servidor dele
		CallerPID   int   `json:"caller_pid"`
		CallerProcs []int `json:"caller_procs"`
		As          bool  `json:"as"`
		// protocolo 3: /wait: o que o cliente sabe da pausa; /ack: as mensagens
		// que vai mostrar agora ao modelo (IDs) e, delas, as do Studio (Livres)
		Paused bool    `json:"paused"`
		IDs    []int64 `json:"ids"`
		Livres []int64 `json:"livres"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, ponteMaxText*4+64<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido ou grande demais"})
		return
	}
	switch path {
	case "/register":
		// O nome que o usuário conhece (o atual da sessão do Claude, inclusive
		// depois de um /rename) o Studio relê no registro do Claude, também
		// para servidores antigos que mandam o nome velho ou o da pasta.
		if req.Session != "" && ponteGroupsOn() && s.hub != nil && s.hub.groups != nil {
			if _, known := groupOfSession(req.Session); !known {
				s.hub.groupFollowNew(agentGroups.Load()) // um agente de grupo reaberto com outro id
			}
		}
		as := ""
		if req.Transient {
			if as = ponte.caller(req.CallerPID, req.CallerProcs, req.Bin); as != "" {
				req.ID = as
			}
		}
		a, err := ponte.join(ponteJoin{ID: req.ID, Name: req.Name, Side: normSide(req.Side), Cwd: req.Cwd, PID: req.PID, Session: req.Session,
			Tool: req.Tool, Transient: req.Transient, UserName: req.UserName,
			ClaudePID: req.ClaudePID, Ver: req.V, Bin: req.Bin, PPID: req.PPID})
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if cur, ok := ponte.refreshOne(a.ID); ok {
			a = &cur
		}
		if a.Paused {
			a.Stored, a.Oldest = 0, 0 // nada para o agente ler agora
		}
		if req.Transient {
			a.As, a.Unsure = as != "" && a.ID == as, ponte.unsure(a.ID)
		}
		writeJSON(w, http.StatusOK, a)
	case "/nome":
		var a *ponteAgent
		var err error
		if req.ID == "" {
			req.ID = ponte.caller(req.CallerPID, req.CallerProcs, req.Bin)
		}
		if req.ID != "" {
			a, err = ponte.setName(req.ID, req.Name)
		} else {
			a, err = ponte.setNameByPlace(req.Side, req.Cwd, req.Tool, req.Name)
		}
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, errPonteUnknown) {
				code = http.StatusGone
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, a)
	case "/agents":
		writeJSON(w, http.StatusOK, map[string]any{"agents": ponte.listFor(req.ID)})
	case "/send":
		// alguém pode ter sido renomeado agora (/rename): relê os nomes antes
		// de achar o destino (no máximo a cada ponteNamesMinGap)
		ponte.refreshNames(false)
		// quem voltou numa conversa nova pode ter entrado na ponte antes de o gancho a registrar
		if ponteGroupsOn() && s.hub != nil && s.hub.groups != nil {
			s.hub.groupFollowNew(agentGroups.Load())
		}
		m, err := ponte.sendUID(req.ID, req.PID, req.To, req.Text, req.UID)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, errPonteUnknown) {
				code = http.StatusGone
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, m)
	case "/wait":
		d := time.Duration(req.TimeoutMS) * time.Millisecond
		if d <= 0 || d > ponteMaxWait {
			d = ponteMaxWait
		}
		if req.NoWait {
			d = 0
		}
		if len(req.Got) > 500 {
			req.Got = req.Got[:500]
		}
		hub := ponte // o mesmo do começo ao fim da espera
		var msgs []ponteMsg
		var err error
		if req.As {
			msgs, err = hub.waitCaller(r.Context(), req.ID, d)
		} else if req.V >= 2 {
			msgs, err = hub.waitProto(r.Context(), req.ID, req.PID, d, req.V, req.Got, req.Paused)
		} else {
			msgs, err = hub.waitAs(r.Context(), req.ID, req.PID, d)
		}
		if errors.Is(err, errPonteSuperseded) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusGone, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "paused": hub.clientPaused(req.ID)})
	case "/ack":
		if len(req.IDs) > 0 {
			drop, hold := ponte.ackIDs(req.ID, req.Upto, req.IDs, req.Livres)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "drop": drop, "hold": hold})
			return
		}
		if req.As {
			ponte.callerRead(req.ID, req.Upto)
		}
		ponte.ack(req.ID, req.Upto)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/estado":
		// as últimas mensagens deste agente e o estado de cada uma
		writeJSON(w, http.StatusOK, map[string]any{"messages": ponte.estado(req.ID)})
	case "/notify":
		d := time.Duration(req.TimeoutMS) * time.Millisecond
		if d < 0 {
			d = 0
		}
		if d > ponteMaxWait {
			d = ponteMaxWait
		}
		hub := ponte
		reg, n := hub.notifyWait(r.Context(), req.ID, d)
		writeJSON(w, http.StatusOK, map[string]any{"registered": reg, "unread": n, "oldest": hub.oldestUnread(req.ID)})
	case "/bye":
		ponte.byeAs(req.ID, req.PID)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		http.NotFound(w, r)
	}
}
