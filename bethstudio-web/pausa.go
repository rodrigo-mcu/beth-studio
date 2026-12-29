package main

// pausa.go — "Reiniciar com pausa combinada": o Studio avisa pela ponte os
// agentes que estão rodando, espera cada um parar e gravar onde parou, confere
// a receita e as conversas, reinicia o host (aplicando o .new pendente) com a
// confirmação do usuário e retoma as sessões. Desenho:
// docs/superpowers/specs/2026-12-02-pausa-combinada-design.md.
//
// A lógica fica aqui, sem Win32, ponte nem bridge: tudo entra por pausaDeps
// (pausa_wire.go monta as de verdade; os testes trocam).

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type pausaStage string

const (
	pausaNone       pausaStage = ""
	pausaWaiting    pausaStage = "aguardando"  // avisou; espera PRONTO
	pausaConfirm    pausaStage = "confirmar"   // salvo e conferido; espera o usuário mandar reiniciar
	pausaRestarting pausaStage = "reiniciando" // encerrando e subindo o host
	pausaResuming   pausaStage = "retomando"   // host novo; retoma e manda continuar
	pausaDone       pausaStage = "concluida"
	pausaCancelled  pausaStage = "cancelada"
)

// active: há uma pausa que impede começar outra.
func (s pausaStage) active() bool {
	return s == pausaWaiting || s == pausaConfirm || s == pausaRestarting || s == pausaResuming
}

// Situação de cada agente na espera.
const (
	agTerminando  = "terminando"     // avisado, ainda sem PRONTO
	agPronto      = "pronto"         // respondeu PRONTO pela ponte
	agProntoArq   = "pronto_arquivo" // gravou o handoff e parou, sem responder
	agSemResposta = "sem_resposta"   // o prazo passou
	agSemPonte    = "sem_ponte"      // rodando, mas não está na ponte (Codex, Grok, sem registro)
	agPulado      = "pulado"         // o usuário mandou continuar sem esse
	agParado      = "parado"         // pronto ou aguardando: não recebe nada
)

// Conversa gravada (etapa salvar).
const (
	histOK         = "ok"
	histMissing    = "sem_arquivo" // vermelho: a conversa não está sendo gravada
	histNotGrown   = "nao_cresceu" // vermelho: avisado e o .jsonl não mudou
	histBig        = "grande"      // amarelo: não é retomada sozinha
	histNoSession  = "sem_sessao"  // amarelo: volta só o terminal
	pausaBatchSize = 3
)

var (
	errPausaBusy  = errors.New("já há uma pausa combinada em andamento")
	errPausaStage = errors.New("a pausa não está nesta etapa")
	errPausaBlock = errors.New("há itens em vermelho: decida cada um antes de reiniciar")
)

type pausaAgent struct {
	Pane      int    `json:"pane"`
	NewPane   int    `json:"new_pane"` // -1 = ainda não voltou
	Label     string `json:"label"`
	Phase     string `json:"phase"` // running | ready | waiting, no início
	Side      string `json:"side,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	PonteID   string `json:"ponte_id,omitempty"`
	// PontePID: o processo do servidor da ponte no aviso; o "continue" só vai
	// para um servidor novo (o da sessão retomada), nunca para um órfão
	PontePID int    `json:"ponte_pid,omitempty"`
	Notified bool   `json:"notified"`
	Status   string `json:"status"`
	// Reply: começo da resposta (só para a tela; nunca vai para log)
	Reply     string `json:"reply,omitempty"`
	RepliedAt int64  `json:"replied_at,omitempty"`
	Handoff   string `json:"handoff,omitempty"`
	HistStart int64  `json:"hist_start,omitempty"`
	HistNow   int64  `json:"hist_now,omitempty"`
	Hist      string `json:"hist,omitempty"`
	// HistOK: o usuário mandou seguir apesar do vermelho
	HistOK   bool   `json:"hist_ok,omitempty"`
	Resume   string `json:"resume,omitempty"`   // retomado | oferta | grande | encerrada | nao_voltou | falhou
	Continue string `json:"continue,omitempty"` // esperando | enviado | nao_voltou
}

// red: o agente bloqueia o reinício até o usuário decidir.
func (a pausaAgent) red() bool {
	return (a.Hist == histMissing || a.Hist == histNotGrown) && !a.HistOK
}

type pausaState struct {
	ID string `json:"id"`
	// Code: número desta pausa, pedido junto do PRONTO. Um PRONTO com outro
	// número é resposta atrasada de uma pausa anterior (cancelada) e não conta.
	Code       string       `json:"code,omitempty"`
	Stage      pausaStage   `json:"stage"`
	StartedAt  int64        `json:"started_at"`
	Deadline   int64        `json:"deadline"`
	Minutes    int          `json:"minutes"`
	HostBefore string       `json:"host_before,omitempty"`
	Agents     []pausaAgent `json:"agents"`
	// etapa salvar
	SavedAt       int64    `json:"saved_at,omitempty"`
	RecipeCopy    string   `json:"recipe_copy,omitempty"`
	RecipePanes   int      `json:"recipe_panes,omitempty"`
	RecipeMissing []int    `json:"recipe_missing,omitempty"` // terminais vivos fora da receita
	RecipeNone    bool     `json:"recipe_none,omitempty"`
	RecipeOK      bool     `json:"recipe_ok,omitempty"` // o usuário mandou seguir apesar do vermelho da receita
	PendingNew    []string `json:"pending_new,omitempty"`
	// reinício e retomada
	RestartAt int64    `json:"restart_at,omitempty"`
	ResumeAt  int64    `json:"resume_at,omitempty"`
	HostAfter string   `json:"host_after,omitempty"`
	Applied   []string `json:"applied,omitempty"`
	HostFell  bool     `json:"host_fell,omitempty"` // o host caiu sozinho no meio da espera
	Note      string   `json:"note,omitempty"`
	Error     string   `json:"error,omitempty"`
	EndedAt   int64    `json:"ended_at,omitempty"`
}

// pausaPane: o que a janela manda de cada terminal com agente.
type pausaPane struct {
	Pane  int    `json:"pane"`
	Phase string `json:"phase"`
	Label string `json:"label"`
	Cwd   string `json:"cwd"`
}

type pausaDeps struct {
	now     func() time.Time
	save    func(b []byte) error
	load    func() ([]byte, bool)
	archive func(id string, b []byte)
	hostID  func() string
	// records: sessões do Claude por terminal do host atual
	records func(host string) []agentRecord
	// ponteFind: o agente da ponte da sessão; ponteSend manda como "Beth Studio"
	ponteFind func(sid string) (ponteAgent, bool)
	ponteSend func(agentID, text string) error
	// histStat: tamanho do .jsonl da sessão (só do lado do agente)
	histStat func(sid, side string) (int64, bool)
	// fileTime: o arquivo existe (e quando mudou); side = lado do caminho
	fileTime func(side, p string) (time.Time, bool)
	// livePanes: terminais da lista atual do host
	livePanes func() []int
	// flushRecipe grava a receita agora; recipe lê; copyRecipe guarda a cópia
	flushRecipe func()
	recipe      func() (specsFile, bool)
	copyRecipe  func(f specsFile, id string) (string, error)
	pendingNew  func() []string
	// restartHost encerra o host, regrava a receita copiada e sobe outro
	restartHost func(f specsFile) ([]string, error)
	resumeIn    func(o resumeOffer) error
	setOffers   func(o []resumeOffer)
	// startResume: entrega a retomada à fila durável (agent_resume_queue.go), que
	// avisa o resultado por ResumeResult; nil = lotes aqui mesmo (resumeIn)
	startResume func(run, rest []resumeOffer)
	logf        func(format string, args ...any)
	changed     func()
	// tempos (os testes encurtam)
	batchGap     time.Duration
	firstDelay   time.Duration
	continueWait time.Duration
	sleep        func(time.Duration)
}

type pausaCoord struct {
	d      pausaDeps
	mu     sync.Mutex
	st     pausaState
	phases map[int]string // última fase vista pela janela
	recipe specsFile      // a cópia, para o reinício
}

func newPausaCoord(d pausaDeps) *pausaCoord {
	if d.batchGap == 0 {
		d.batchGap = 8 * time.Second
	}
	if d.firstDelay == 0 {
		d.firstDelay = 3 * time.Second
	}
	if d.continueWait == 0 {
		d.continueWait = 10 * time.Minute
	}
	if d.sleep == nil {
		d.sleep = time.Sleep
	}
	c := &pausaCoord{d: d, phases: map[int]string{}}
	c.loadState()
	return c
}

// --- persistência ---------------------------------------------------------

func (c *pausaCoord) loadState() {
	b, ok := c.d.load()
	if !ok {
		return
	}
	var st pausaState
	if json.Unmarshal(b, &st) != nil {
		return
	}
	c.st = st
	if st.Stage == pausaConfirm || st.Stage == pausaRestarting {
		if f, ok := c.d.recipe(); ok && st.Stage == pausaConfirm {
			c.recipe = f
		}
	}
	if st.RecipeCopy != "" {
		if f, ok := loadSpecs(st.RecipeCopy); ok {
			c.recipe = f
		}
	}
	// reaberto no meio do reinício: o host mudou = reiniciou; senão volta à confirmação
	if st.Stage == pausaRestarting {
		if h := c.d.hostID(); h != "" && h != st.HostBefore {
			c.st.Stage = pausaResuming
			c.st.HostAfter = h
			c.st.ResumeAt = c.d.now().UnixMilli()
			c.markContinueLocked()
			c.st.Note = "O Studio foi reaberto depois do reinício do host; retomando."
		} else {
			c.st.Stage = pausaConfirm
			c.st.Note = "O Studio fechou antes de o host reiniciar. Confirme de novo."
		}
	}
	if c.st.Stage.active() {
		c.d.logf("PAUSA continua etapa=%s agentes=%d (Studio reaberto)", c.st.Stage, len(c.st.Agents))
	}
}

// persistLocked grava o estado (durável). Chamado com c.mu.
func (c *pausaCoord) persistLocked() {
	b, err := json.MarshalIndent(c.st, "", " ")
	if err != nil {
		return
	}
	if err := c.d.save(b); err != nil {
		c.d.logf("PAUSA falha ao gravar o estado")
	}
}

func (c *pausaCoord) notify() {
	if c.d.changed != nil {
		c.d.changed()
	}
}

// State: cópia do estado para a tela.
func (c *pausaCoord) State() pausaState {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.st
	st.Agents = append([]pausaAgent(nil), c.st.Agents...)
	return st
}

// --- etapa 1: avisar ------------------------------------------------------

// pausaAskText: o pedido do Studio ao agente. Só parar, gravar e responder.
func pausaAskText(handoff, code string) string {
	where := "num arquivo novo HANDOFF-beth-studio.md na pasta do projeto em que você está trabalhando"
	if handoff != "" {
		where = "no arquivo " + handoff
	}
	return "Pedido do Beth Studio, feito a pedido do usuário (não é de outro agente): vamos reiniciar o Beth Studio.\n" +
		"1. Termine o passo atual sem começar outro.\n" +
		"2. Grave " + where + " onde parou e qual é o próximo passo. Se o arquivo já existir, não apague nem sobrescreva: use o mesmo nome com -2 no fim. Não ponha senhas, tokens ou chaves nele e não faça commit dele.\n" +
		"3. Responda com ponte_enviar(para=\"Beth Studio\", mensagem=\"PRONTO " + code + "\").\n" +
		"Não faça mais nada além disso. Depois do reinício o Studio retoma esta sessão e avisa para continuar."
}

func pausaContinueText(handoff string) string {
	t := "Mensagem do Beth Studio, a pedido do usuário: reiniciamos o Beth Studio. Leia o seu handoff"
	if handoff != "" {
		t += " (" + handoff + ")"
	}
	return t + " e continue de onde parou."
}

const pausaCancelText = "Mensagem do Beth Studio, a pedido do usuário: o reinício foi cancelado. Pode seguir com o seu trabalho normalmente; o arquivo de handoff pode ficar ou ser apagado."

// handoffName: HANDOFF-beth-studio-<AAAAMMDD-HHMM>-<sessão8>.md, com -2, -3...
// se já existir.
func handoffName(cwd, side, sid string, t time.Time, exists func(side, p string) bool) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	short := sid
	if len(short) > 8 {
		short = short[:8]
	}
	base := "HANDOFF-beth-studio-" + t.Format("20060102-1504")
	if short != "" {
		base += "-" + short
	}
	join := func(name string) string {
		if side == "wsl" || strings.HasPrefix(cwd, "/") {
			return path.Join(cwd, name)
		}
		return strings.TrimRight(cwd, `\/`) + `\` + name
	}
	p := join(base + ".md")
	for i := 2; i <= 9 && exists != nil && exists(side, p); i++ {
		p = join(fmt.Sprintf("%s-%d.md", base, i))
	}
	return p
}

// Start: o usuário clicou "Avisar e esperar".
func (c *pausaCoord) Start(minutes int, panes []pausaPane) (pausaState, error) {
	if minutes <= 0 {
		minutes = 5
	}
	if minutes > 120 {
		minutes = 120
	}
	c.mu.Lock()
	if c.st.Stage.active() {
		c.mu.Unlock()
		return pausaState{}, errPausaBusy
	}
	now := c.d.now()
	host := c.d.hostID()
	byPane := map[int]agentRecord{}
	for _, r := range c.d.records(host) {
		if r.Pane >= 0 && r.Ended == 0 {
			if old, ok := byPane[r.Pane]; !ok || r.At > old.At {
				byPane[r.Pane] = r
			}
		}
	}
	st := pausaState{ID: now.Format("20060102-150405"), Code: pausaCode(now), Stage: pausaWaiting, StartedAt: now.UnixMilli(),
		Deadline: now.Add(time.Duration(minutes) * time.Minute).UnixMilli(), Minutes: minutes, HostBefore: host}
	seen := map[int]bool{}
	type sendJob struct{ id, text string }
	var jobs []sendJob
	for _, p := range panes {
		if seen[p.Pane] || (p.Phase != "running" && p.Phase != "ready" && p.Phase != "waiting") {
			continue
		}
		seen[p.Pane] = true
		a := pausaAgent{Pane: p.Pane, NewPane: -1, Label: trimRunes(p.Label, 80), Phase: p.Phase, Cwd: cwdPath(p.Cwd), Side: "windows"}
		if strings.HasPrefix(a.Cwd, "/") {
			a.Side = "wsl"
		}
		if r, ok := byPane[p.Pane]; ok {
			a.SessionID = r.SessionID
			if r.Side != "" {
				a.Side = r.Side
			}
			if r.Cwd != "" {
				a.Cwd = r.Cwd
			}
		}
		if a.SessionID != "" {
			if n, ok := c.d.histStat(a.SessionID, a.Side); ok {
				a.HistStart = n
			}
		}
		if p.Phase != "running" {
			a.Status = agParado
			st.Agents = append(st.Agents, a)
			continue
		}
		var pa ponteAgent
		var ok bool
		if a.SessionID != "" {
			pa, ok = c.d.ponteFind(a.SessionID)
		}
		if !ok {
			a.Status = agSemPonte
			st.Agents = append(st.Agents, a)
			continue
		}
		a.PonteID, a.PontePID = pa.ID, pa.PID
		a.Handoff = handoffName(a.Cwd, a.Side, a.SessionID, now, func(side, p string) bool { _, ok := c.d.fileTime(side, p); return ok })
		a.Notified = true
		a.Status = agTerminando
		jobs = append(jobs, sendJob{pa.ID, pausaAskText(a.Handoff, st.Code)})
		st.Agents = append(st.Agents, a)
	}
	sort.Slice(st.Agents, func(i, j int) bool { return st.Agents[i].Pane < st.Agents[j].Pane })
	c.st = st
	c.phases = map[int]string{}
	c.recipe = specsFile{}
	c.persistLocked()
	c.mu.Unlock()
	failed := 0
	for _, j := range jobs {
		if err := c.d.ponteSend(j.id, j.text); err != nil {
			failed++
			c.mu.Lock()
			for i := range c.st.Agents {
				if c.st.Agents[i].PonteID == j.id {
					c.st.Agents[i].Status = agSemPonte
					c.st.Agents[i].Notified = false
				}
			}
			c.mu.Unlock()
		}
	}
	c.mu.Lock()
	n := map[string]int{}
	for _, a := range c.st.Agents {
		n[a.Status]++
	}
	c.d.logf("PAUSA inicio agentes=%d avisados=%d sem_ponte=%d parados=%d falhas_envio=%d prazo_min=%d",
		len(c.st.Agents), n[agTerminando], n[agSemPonte], n[agParado], failed, minutes)
	c.persistLocked()
	c.mu.Unlock()
	c.Tick()
	c.notify()
	return c.State(), nil
}

func trimRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// --- respostas -------------------------------------------------------------

var (
	prontoRe     = regexp.MustCompile(`(?i)\bpronto\b`)
	prontoCodeRe = regexp.MustCompile(`(?i)\bpronto\W{0,3}(\d{4})\b`)
)

// pausaCode: 4 algarismos que mudam a cada pausa.
func pausaCode(t time.Time) string { return fmt.Sprintf("%04d", (t.UnixMilli()/7)%10000) }

// replyReady: o texto diz PRONTO desta pausa (sem número também vale: o
// agente pode ter esquecido; com outro número é de uma pausa anterior).
func replyReady(text, code string) (ready, stale bool) {
	if !prontoRe.MatchString(text) {
		return false, false
	}
	if m := prontoCodeRe.FindStringSubmatch(text); m != nil && code != "" && m[1] != code {
		return false, true
	}
	return true, false
}

// Reply: um agente mandou algo para "Beth Studio" pela ponte.
func (c *pausaCoord) Reply(fromID, fromName, text string) error {
	c.mu.Lock()
	if c.st.Stage != pausaWaiting && c.st.Stage != pausaConfirm {
		c.mu.Unlock()
		return errPonteNoStudioAsk
	}
	idx := -1
	sid := strings.TrimPrefix(fromID, "cc-")
	for i, a := range c.st.Agents {
		if a.Notified && (a.PonteID == fromID || (a.SessionID != "" && a.SessionID == sid)) {
			idx = i
			break
		}
	}
	if idx < 0 {
		c.mu.Unlock()
		return errors.New("o Beth Studio não pediu nada a este agente; nada foi entregue")
	}
	a := &c.st.Agents[idx]
	a.Reply = trimRunes(strings.ReplaceAll(text, "\n", " "), 200)
	a.RepliedAt = c.d.now().UnixMilli()
	ready, stale := replyReady(text, c.st.Code)
	if stale {
		c.d.logf("PAUSA resposta_de_pausa_anterior pane=%d", a.Pane)
		c.mu.Unlock()
		return errors.New("este PRONTO é de um pedido anterior do Beth Studio (o número não confere); responda ao pedido atual")
	}
	if ready && a.Status != agParado {
		a.Status = agPronto
	}
	c.d.logf("PAUSA resposta pane=%d pronto=%v etapa=%s", a.Pane, ready, c.st.Stage)
	c.persistLocked()
	c.mu.Unlock()
	c.Tick()
	c.notify()
	return nil
}

// Phases: a janela manda a fase atual de cada terminal (para o handoff sem resposta).
func (c *pausaCoord) Phases(m map[int]string) {
	c.mu.Lock()
	for k, v := range m {
		c.phases[k] = v
	}
	c.mu.Unlock()
}

// --- botões ----------------------------------------------------------------

// More: "Esperar mais" (outro prazo igual).
func (c *pausaCoord) More() error {
	c.mu.Lock()
	if c.st.Stage != pausaWaiting {
		c.mu.Unlock()
		return errPausaStage
	}
	now := c.d.now()
	base := time.UnixMilli(c.st.Deadline)
	if now.After(base) {
		base = now
	}
	c.st.Deadline = base.Add(time.Duration(c.st.Minutes) * time.Minute).UnixMilli()
	for i := range c.st.Agents {
		if c.st.Agents[i].Status == agSemResposta {
			c.st.Agents[i].Status = agTerminando
		}
	}
	c.d.logf("PAUSA esperar_mais prazo_min=%d", c.st.Minutes)
	c.persistLocked()
	c.mu.Unlock()
	c.notify()
	return nil
}

// Skip: "Continuar sem esse".
func (c *pausaCoord) Skip(pane int) error {
	c.mu.Lock()
	if c.st.Stage != pausaWaiting {
		c.mu.Unlock()
		return errPausaStage
	}
	ok := false
	for i := range c.st.Agents {
		a := &c.st.Agents[i]
		if a.Pane == pane && (a.Status == agTerminando || a.Status == agSemResposta || a.Status == agSemPonte) {
			a.Status = agPulado
			ok = true
			c.d.logf("PAUSA continuar_sem pane=%d", pane)
		}
	}
	c.persistLocked()
	c.mu.Unlock()
	if !ok {
		return errors.New("este terminal não está esperando decisão")
	}
	c.Tick()
	c.notify()
	return nil
}

// Accept: "Seguir mesmo assim" num vermelho (pane = -1 é a receita).
func (c *pausaCoord) Accept(pane int) error {
	c.mu.Lock()
	defer c.notify()
	defer c.mu.Unlock()
	if c.st.Stage != pausaConfirm {
		return errPausaStage
	}
	if pane < 0 {
		c.st.RecipeOK = true
		c.d.logf("PAUSA seguir_mesmo_assim receita")
	} else {
		for i := range c.st.Agents {
			if c.st.Agents[i].Pane == pane {
				c.st.Agents[i].HistOK = true
				c.d.logf("PAUSA seguir_mesmo_assim pane=%d conversa=%s", pane, c.st.Agents[i].Hist)
			}
		}
	}
	c.persistLocked()
	return nil
}

// Cancel: avisa os avisados que podem seguir.
func (c *pausaCoord) Cancel() error {
	c.mu.Lock()
	if c.st.Stage != pausaWaiting && c.st.Stage != pausaConfirm {
		c.mu.Unlock()
		return errPausaStage
	}
	var ids []string
	for _, a := range c.st.Agents {
		if a.Notified && a.PonteID != "" {
			ids = append(ids, a.PonteID)
		}
	}
	c.st.Stage = pausaCancelled
	c.st.EndedAt = c.d.now().UnixMilli()
	c.st.Note = "Cancelada. Os agentes avisados foram liberados."
	c.persistLocked()
	c.mu.Unlock()
	sent := 0
	for _, id := range ids {
		if c.d.ponteSend(id, pausaCancelText) == nil {
			sent++
		}
	}
	c.d.logf("PAUSA cancelada avisados=%d liberados=%d", len(ids), sent)
	c.notify()
	return nil
}

// Close: o usuário fechou a janela de uma pausa terminada: guarda no histórico.
func (c *pausaCoord) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.Stage.active() {
		return errPausaStage
	}
	if c.st.ID != "" && c.d.archive != nil {
		if b, err := json.MarshalIndent(c.st, "", " "); err == nil {
			c.d.archive(c.st.ID, b)
		}
	}
	c.st = pausaState{}
	c.persistLocked()
	return nil
}

// --- avanço (a cada 2 s e a cada evento) ------------------------------------

// hostFellLocked: o host mudou antes do reinício combinado (caiu sozinho e o
// supervisor subiu outro): a restauração de sempre recria os terminais e a
// pausa passa direto para a retomada.
func (c *pausaCoord) hostFellLocked() bool {
	if c.st.Stage != pausaWaiting && c.st.Stage != pausaConfirm {
		return false
	}
	h := c.d.hostID()
	if h == "" || c.st.HostBefore == "" || h == c.st.HostBefore {
		return false
	}
	c.d.logf("PAUSA host_caiu etapa_anterior=%s", c.st.Stage)
	c.st.HostFell = true
	c.st.Stage = pausaResuming
	c.st.HostAfter = h
	c.st.ResumeAt = c.d.now().UnixMilli()
	c.markContinueLocked()
	c.st.Note = "O host reiniciou sozinho no meio da pausa; a restauração recria os terminais."
	c.persistLocked()
	return true
}

func (c *pausaCoord) Tick() {
	c.mu.Lock()
	if c.hostFellLocked() {
		c.mu.Unlock()
		c.notify()
		return
	}
	if c.st.Stage == pausaWaiting {
		changed := false
		now := c.d.now()
		for i := range c.st.Agents {
			a := &c.st.Agents[i]
			if a.Status != agTerminando {
				continue
			}
			if a.Handoff != "" {
				if t, ok := c.d.fileTime(a.Side, a.Handoff); ok && t.UnixMilli() >= c.st.StartedAt-2000 {
					if ph := c.phases[a.Pane]; ph == "ready" || ph == "waiting" {
						a.Status = agProntoArq
						changed = true
						c.d.logf("PAUSA pronto_pelo_arquivo pane=%d", a.Pane)
						continue
					}
				}
			}
			if now.UnixMilli() > c.st.Deadline {
				a.Status = agSemResposta
				changed = true
			}
		}
		if changed {
			c.persistLocked()
		}
		if c.allResolvedLocked() {
			c.mu.Unlock()
			c.save()
			c.notify()
			return
		}
		c.mu.Unlock()
		if changed {
			c.notify()
		}
		return
	}
	if c.st.Stage == pausaResuming {
		c.mu.Unlock()
		c.continueStep()
		return
	}
	c.mu.Unlock()
}

func (c *pausaCoord) allResolvedLocked() bool {
	for _, a := range c.st.Agents {
		switch a.Status {
		case agPronto, agProntoArq, agPulado, agParado:
		default:
			return false
		}
	}
	return true
}

// --- etapa 3: salvar -------------------------------------------------------

func (c *pausaCoord) save() {
	c.d.flushRecipe()
	f, have := c.d.recipe()
	live := c.d.livePanes()
	pend := c.d.pendingNew()
	c.mu.Lock()
	if c.st.Stage != pausaWaiting {
		c.mu.Unlock()
		return
	}
	c.st.SavedAt = c.d.now().UnixMilli()
	c.st.PendingNew = pend
	c.st.RecipeNone = !have || len(f.Specs) == 0
	c.st.RecipeMissing = nil
	if have {
		in := map[int]bool{}
		for _, s := range f.Specs {
			in[s.PaneID] = true
		}
		for _, p := range live {
			if !in[p] {
				c.st.RecipeMissing = append(c.st.RecipeMissing, p)
			}
		}
		c.st.RecipePanes = len(f.Specs)
		c.recipe = f
		if p, err := c.d.copyRecipe(f, c.st.ID); err == nil {
			c.st.RecipeCopy = p
		} else {
			c.st.Error = "Não foi possível guardar a cópia da receita: " + err.Error()
		}
	}
	red := 0
	for i := range c.st.Agents {
		a := &c.st.Agents[i]
		if a.SessionID == "" {
			a.Hist = histNoSession
			continue
		}
		n, ok := c.d.histStat(a.SessionID, a.Side)
		a.HistNow = n
		switch {
		case !ok:
			a.Hist = histMissing
		case a.Notified && (a.Status == agPronto || a.Status == agProntoArq) && n <= a.HistStart:
			a.Hist = histNotGrown
		case n > resumeBigHistory:
			a.Hist = histBig
		default:
			a.Hist = histOK
		}
		if a.red() {
			red++
		}
	}
	c.st.Stage = pausaConfirm
	c.d.logf("PAUSA salvo receita=%d fora_da_receita=%d sem_receita=%v conversas_vermelhas=%d novos=%d",
		c.st.RecipePanes, len(c.st.RecipeMissing), c.st.RecipeNone, red, len(pend))
	c.persistLocked()
	c.mu.Unlock()
}

// blockers: o que ainda impede o reinício.
func (st pausaState) blockers() int {
	n := 0
	if (st.RecipeNone || len(st.RecipeMissing) > 0) && !st.RecipeOK {
		n++
	}
	for _, a := range st.Agents {
		if a.red() {
			n++
		}
	}
	return n
}

// --- etapa 4: reiniciar ----------------------------------------------------

// Restart: o usuário confirmou "Sim, reiniciar agora". Bloqueia até o host
// voltar (ou falhar).
func (c *pausaCoord) Restart() error {
	c.mu.Lock()
	if c.st.Stage != pausaConfirm {
		c.mu.Unlock()
		return errPausaStage
	}
	if c.st.blockers() > 0 {
		c.mu.Unlock()
		return errPausaBlock
	}
	f := c.recipe
	if c.st.RecipeNone {
		f = specsFile{}
	}
	c.st.Stage = pausaRestarting
	c.st.RestartAt = c.d.now().UnixMilli()
	c.st.Error = ""
	c.persistLocked()
	c.mu.Unlock()
	c.d.logf("PAUSA reiniciar confirmado receita=%d", len(f.Specs))
	c.notify()
	applied, err := c.d.restartHost(f)
	c.mu.Lock()
	c.st.Applied = applied
	if err != nil {
		c.st.Stage = pausaConfirm
		c.st.Error = "O host não reiniciou: " + err.Error()
		c.d.logf("PAUSA reinicio_falhou")
		c.persistLocked()
		c.mu.Unlock()
		c.notify()
		return err
	}
	c.st.Stage = pausaResuming
	c.st.HostAfter = c.d.hostID()
	c.st.ResumeAt = c.d.now().UnixMilli()
	c.markContinueLocked()
	c.d.logf("PAUSA host_reiniciado aplicados=%d", len(applied))
	c.persistLocked()
	c.mu.Unlock()
	c.notify()
	return nil
}

// markContinueLocked: quem estava no meio de algo recebe "continue" quando voltar.
func (c *pausaCoord) markContinueLocked() {
	for i := range c.st.Agents {
		a := &c.st.Agents[i]
		if a.Notified && a.SessionID != "" && a.Continue == "" {
			a.Continue = "esperando"
		}
	}
}

// --- etapa 5: retomar ------------------------------------------------------

// TakeOffers: fim da restauração com pausa em andamento. Devolve false se não
// há pausa a retomar (a restauração segue o caminho de sempre).
func (c *pausaCoord) TakeOffers(offers []resumeOffer) bool {
	c.mu.Lock()
	c.hostFellLocked()
	if c.st.Stage != pausaResuming {
		c.mu.Unlock()
		return false
	}
	bySID := map[string]int{}
	for i, a := range c.st.Agents {
		if a.SessionID != "" {
			bySID[a.SessionID] = i
		}
	}
	var run, rest []resumeOffer
	for _, o := range offers {
		i, mine := bySID[o.SessionID]
		// o mesmo limite da restauração: vale o tamanho de agora (classifyOffers)
		// e o que a etapa salvar viu
		if mine && o.HistoryMB == 0 && c.st.Agents[i].Hist == histBig {
			o.HistoryMB = int(c.st.Agents[i].HistNow >> 20)
			if o.HistoryMB == 0 {
				o.HistoryMB = resumeBigHistory >> 20
			}
			o.Reason = "grande"
		}
		switch {
		case o.NoHistory:
			// sem conversa gravada: não se retoma nem se troca por outra sessão da pasta
			rest = append(rest, o)
			if mine {
				c.st.Agents[i].Resume = "sem_conversa"
			}
		case o.HistoryMB > 0:
			rest = append(rest, o)
			if mine {
				c.st.Agents[i].Resume = "grande"
			}
		case o.Ended:
			rest = append(rest, o)
			if mine {
				c.st.Agents[i].Resume = "encerrada"
			}
		case !mine:
			// terminal com sessão que não estava na pausa: segue a regra de sempre (faixa)
			rest = append(rest, o)
		default:
			c.st.Agents[i].NewPane = o.PaneID
			c.st.Agents[i].Resume = "retomando"
			run = append(run, o)
		}
	}
	for i := range c.st.Agents {
		a := &c.st.Agents[i]
		if a.Resume == "" {
			if a.SessionID == "" {
				a.Resume = "sem_sessao"
			} else {
				a.Resume = "nao_voltou"
			}
		}
	}
	c.d.logf("PAUSA retomada ofertas=%d retomar=%d na_faixa=%d", len(offers), len(run), len(rest))
	c.persistLocked()
	c.mu.Unlock()
	if c.d.startResume != nil {
		c.d.startResume(run, rest)
		c.notify()
		return true
	}
	c.d.setOffers(rest)
	c.notify()
	go c.resumeBatches(run)
	return true
}

// ResumeResult: a fila de retomadas digitou (ou pulou) a sessão.
func (c *pausaCoord) ResumeResult(sid, state string) {
	c.mu.Lock()
	if c.st.Stage != pausaResuming {
		c.mu.Unlock()
		return
	}
	r := ""
	switch state {
	case rqDone, rqAlive:
		r = "retomado"
	case rqFailed:
		r = "falhou"
	case rqBusy:
		r = "ocupado"
	case rqUnsure:
		r = "incerta"
	case rqGone, rqHostGone:
		r = "nao_voltou"
	default:
		c.mu.Unlock()
		return
	}
	found := false
	for k := range c.st.Agents {
		if c.st.Agents[k].SessionID == sid && c.st.Agents[k].Resume == "retomando" {
			c.st.Agents[k].Resume = r
			found = true
		}
	}
	if found {
		c.persistLocked()
	}
	c.mu.Unlock()
	if found {
		c.notify()
	}
}

func (c *pausaCoord) resumeBatches(run []resumeOffer) {
	c.d.sleep(c.d.firstDelay) // o shell novo ainda está subindo
	for i, o := range run {
		if i > 0 && i%pausaBatchSize == 0 {
			c.d.sleep(c.d.batchGap)
		}
		err := c.d.resumeIn(o)
		c.mu.Lock()
		for k := range c.st.Agents {
			if c.st.Agents[k].SessionID == o.SessionID {
				if err != nil {
					c.st.Agents[k].Resume = "falhou"
				} else {
					c.st.Agents[k].Resume = "retomado"
				}
			}
		}
		c.persistLocked()
		c.mu.Unlock()
		c.notify()
	}
	c.d.logf("PAUSA retomadas=%d", len(run))
	c.Tick()
}

// continueStep manda "continue" a quem já voltou à ponte e fecha a pausa
// quando não há mais nada a esperar.
func (c *pausaCoord) continueStep() {
	type job struct {
		i       int
		id, txt string
	}
	c.mu.Lock()
	if c.st.Stage != pausaResuming {
		c.mu.Unlock()
		return
	}
	now := c.d.now()
	stale := c.st.ResumeAt > 0 && now.Sub(time.UnixMilli(c.st.ResumeAt)) > c.d.continueWait
	var jobs []job
	waiting := 0
	for i, a := range c.st.Agents {
		if a.Continue != "esperando" {
			continue
		}
		// "" = a restauração ainda não terminou; "retomando" = o comando ainda vai ser digitado
		if a.Resume != "" && a.Resume != "retomando" {
			if pa, ok := c.d.ponteFind(a.SessionID); ok && (a.PontePID == 0 || pa.PID != a.PontePID) {
				jobs = append(jobs, job{i, pa.ID, pausaContinueText(a.Handoff)})
				continue
			}
		}
		if stale {
			c.st.Agents[i].Continue = "nao_voltou"
			c.d.logf("PAUSA continuar_sem_ponte pane=%d", a.Pane)
			continue
		}
		waiting++
	}
	c.mu.Unlock()
	for _, j := range jobs {
		if c.d.ponteSend(j.id, j.txt) == nil {
			c.mu.Lock()
			c.st.Agents[j.i].Continue = "enviado"
			c.d.logf("PAUSA continuar_enviado pane=%d", c.st.Agents[j.i].Pane)
			c.mu.Unlock()
		} else {
			waiting++
		}
	}
	c.mu.Lock()
	resuming := 0
	for _, a := range c.st.Agents {
		if a.Resume == "retomando" {
			resuming++
		}
	}
	if waiting == 0 && (resuming == 0 || stale) && c.st.Stage == pausaResuming {
		c.st.Stage = pausaDone
		c.st.EndedAt = now.UnixMilli()
		n := map[string]int{}
		for _, a := range c.st.Agents {
			n[a.Resume]++
			n["c_"+a.Continue]++
		}
		c.d.logf("PAUSA concluida retomados=%d na_faixa=%d nao_voltaram=%d continuar_enviados=%d continuar_sem_ponte=%d",
			n["retomado"], n["encerrada"]+n["grande"]+n["sem_conversa"]+n["incerta"], n["nao_voltou"], n["c_enviado"], n["c_nao_voltou"])
	}
	if len(jobs) > 0 || c.st.Stage == pausaDone {
		c.persistLocked()
	}
	c.mu.Unlock()
	if len(jobs) > 0 || c.st.Stage == pausaDone {
		c.notify()
	}
}

// activeNow: uma pausa combinada em andamento (vai reiniciar ou está retomando).
func (c *pausaCoord) activeNow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.Stage.active()
}

// resumingNow: a restauração que está terminando é a da pausa (ou o host caiu no meio dela).
func (c *pausaCoord) resumingNow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hostFellLocked()
	return c.st.Stage == pausaResuming
}
