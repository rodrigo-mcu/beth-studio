package main

// agent_map.go — o mapa do grupo: requisições, tokens e a última ação de cada agente, lidos
// da conversa que o Claude Code grava neste PC. Rotas: agent_map_api.go.
//
// Só lê quando a tela do mapa pergunta, e nunca o arquivo inteiro na memória (há conversas
// de mais de 1 GB): começa pelo fim, em blocos, e para quando chega ao dia anterior; depois
// lê só o que cresceu. "Conversa inteira" lê o resto, só do agente escolhido. Cada pedido
// trabalha até amapBudget e o seguinte continua dali. Ninguém perguntou por amapIdle: solta
// a memória. Nenhum processo é aberto, e no WSL só se toca numa distro que a varredura de
// processos (wsl_meter.go) acabou de ver ligada: abrir o caminho de rede ligaria uma parada.
//
// Guarda números, horas e o tipo da ação; do texto da conversa, só o nome do arquivo mexido
// e o título.

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// variáveis só para os testes
var (
	amapBlock   int64 = 1 << 20
	amapLineMax int64 = 16 << 20 // linha maior que isto é pulada
)

const (
	amapMark      = 64 // bytes antes do ponto lido, para notar um arquivo trocado
	amapActBytes  = 256 << 10
	amapMaxActs   = 12
	amapMaxSubs   = 2000
	amapBudget    = 1200 * time.Millisecond
	amapWait      = 1500 * time.Millisecond
	amapSlowEvery = 10 * time.Second // pasta dos subagentes e conversas anteriores
	amapFindEvery = time.Minute      // conversa não achada: procura de novo
	amapIdle      = 10 * time.Minute
	amapWSLFresh  = 40 * time.Second // a varredura é a cada 15 s
)

// amapAct: uma ação do agente, sem o texto dela.
type amapAct struct {
	At   int64  `json:"at"`   // unix (s)
	Kind string `json:"kind"` // pedido | ferramenta | texto | fim | parou
	Text string `json:"text"`
}

// amapFile: o que já foi lido de um arquivo: as linhas inteiras entre lo e hi.
type amapFile struct {
	path    string
	size    int64
	mod     time.Time
	started bool
	lo, hi  int64
	// o começo (ou o fim) lido está no meio de uma linha pulada
	loMid, hiMid bool
	mark         []byte
	recs         map[string]cstUseRec
	reached      int64 // já se leu para trás até respostas desta hora (0 = nenhuma)
	read         int64 // bytes lidos (medição)

	withActs bool
	acts     []amapAct
	pending  string // ferramenta ainda sem resultado
	title    sessionTitle
}

func newAmapFile(path string, acts bool) *amapFile { return &amapFile{path: path, withActs: acts} }

func (f *amapFile) reset() {
	*f = amapFile{path: f.path, withActs: f.withActs, read: f.read}
}

func (f *amapFile) at(h *os.File, s, e int64) ([]byte, error) {
	b, err := readRange(h, s, e)
	f.read += int64(len(b))
	return b, err
}

// covered: já se leu tudo o que há desde until (all = desde o começo)?
func (f *amapFile) covered(until int64, all bool) bool {
	return f.started && (f.lo == 0 || !all && f.reached != 0 && f.reached < until)
}

// sync lê o que falta, em blocos, enquanto more deixar. done = não falta nada.
func (f *amapFile) sync(st fs.FileInfo, until int64, all bool, more func() bool) (done bool, err error) {
	old := !all && !f.withActs && st.ModTime().Unix() < until // nada foi escrito hoje
	if old && !f.started {
		return true, nil
	}
	same := f.started && st.Size() == f.size && st.ModTime().Equal(f.mod)
	if same && f.covered(until, all) {
		return true, nil
	}
	h, err := os.Open(f.path)
	if err != nil {
		return false, err
	}
	defer h.Close()
	size := st.Size()
	if f.started && !same {
		m, err := f.at(h, max(0, f.hi-int64(len(f.mark))), f.hi)
		if err != nil {
			return false, err
		}
		if size < f.hi || !bytes.Equal(m, f.mark) {
			f.reset()
		}
	}
	if !f.started {
		if err := f.start(h, size); err != nil {
			return false, err
		}
	} else if !same {
		if done, err := f.forward(h, size, more); !done || err != nil {
			return false, err
		}
	}
	f.size, f.mod = st.Size(), st.ModTime()
	return f.backward(h, until, all, more)
}

// start acha o fim da última linha inteira.
func (f *amapFile) start(h *os.File, size int64) error {
	for n := min(amapBlock, 64<<10); ; n *= 2 {
		s := max(0, size-n)
		b, err := f.at(h, s, size)
		if err != nil {
			return err
		}
		nl := int64(bytes.LastIndexByte(b, '\n'))
		if nl < 0 && s > 0 && n < amapLineMax {
			continue
		}
		f.lo = s + nl + 1
		if nl < 0 {
			if f.lo = 0; s > 0 {
				f.lo, f.loMid, f.hiMid = size, true, true
			}
		}
		f.hi, f.started, f.recs = f.lo, true, map[string]cstUseRec{}
		return f.remember(h)
	}
}

func (f *amapFile) remember(h *os.File) (err error) {
	f.mark, err = f.at(h, max(0, f.hi-amapMark), f.hi)
	return err
}

func (f *amapFile) forward(h *os.File, size int64, more func() bool) (bool, error) {
	for n := amapBlock; f.hi < size; {
		if !more() {
			return false, nil
		}
		end := min(size, f.hi+n)
		b, err := f.at(h, f.hi, end)
		if err != nil {
			return false, err
		}
		nl := bytes.LastIndexByte(b, '\n')
		if nl < 0 {
			switch {
			case n < amapLineMax && end < size:
				n *= 2
				continue
			case end < size || f.hiMid:
				f.hi, f.hiMid = end, true // linha enorme: pula
				if err := f.remember(h); err != nil {
					return false, err
				}
				n = amapBlock
				continue
			}
			return true, nil // linha pela metade: espera o resto
		}
		b = b[:nl+1]
		f.hi += int64(len(b))
		if f.hiMid {
			b, f.hiMid = b[bytes.IndexByte(b, '\n')+1:], false
		}
		f.scan(b)
		f.note(b)
		if err := f.remember(h); err != nil {
			return false, err
		}
		n = amapBlock
	}
	return true, nil
}

func (f *amapFile) backward(h *os.File, until int64, all bool, more func() bool) (bool, error) {
	first := f.lo == f.hi
	for n := amapBlock; !f.covered(until, all); {
		if !more() {
			return false, nil
		}
		s := max(0, f.lo-n)
		b, err := f.at(h, s, f.lo)
		if err != nil {
			return false, err
		}
		if int64(len(b)) != f.lo-s {
			return false, errors.New("o arquivo mudou durante a leitura")
		}
		if f.loMid { // o fim do bloco é o começo de uma linha pulada
			b = b[:bytes.LastIndexByte(b, '\n')+1]
			if len(b) == 0 {
				f.lo, f.loMid = s, s > 0
				continue
			}
			f.lo, f.loMid = s+int64(len(b)), false
		}
		if s > 0 {
			i := bytes.IndexByte(b, '\n') + 1
			if i == len(b) { // o bloco é um pedaço de uma linha só
				if n < amapLineMax {
					n *= 2
				} else {
					f.lo, f.loMid, n = s, true, amapBlock
				}
				continue
			}
			s, b = s+int64(i), b[i:]
		}
		if at := f.scan(b); at != 0 && (f.reached == 0 || at < f.reached) {
			f.reached = at
		}
		if first {
			f.note(b)
			first = false
		}
		f.lo, n = s, amapBlock
	}
	return true, nil
}

// scan conta as respostas destas linhas e devolve a hora da mais nova.
func (f *amapFile) scan(b []byte) (last int64) {
	for line := range bytes.Lines(b) {
		if k, r := cstUseLine(line); k != "" {
			last = max(last, r.at)
			r.model = ""
			cstUseMerge(f.recs, k, r)
		}
	}
	return last
}

// note guarda as últimas ações e o título, do fim destas linhas.
func (f *amapFile) note(b []byte) {
	if !f.withActs {
		return
	}
	if len(b) > amapActBytes {
		b = b[len(b)-amapActBytes:]
		b = b[bytes.IndexByte(b, '\n')+1:]
	}
	if t := claudeTitleFrom(b); t.Title != "" && (t.Source == "user" || f.title.Source != "user") {
		f.title = t
	}
	for line := range bytes.Lines(b) {
		rec, st := decodeClaudeLine(line, 0)
		if st != decOK || rec.Sidechain || rec.Meta || rec.Model == "<synthetic>" {
			continue
		}
		switch rec.Type {
		case "user":
			tool := false
			for _, x := range rec.Blocks {
				if x.Kind == "tool_result" {
					tool = true
					if x.ToolID == f.pending {
						f.pending = ""
					}
				}
			}
			switch {
			case strings.HasPrefix(strings.TrimSpace(rec.Text), "[Request interrupted by user"):
				f.act(rec.TS, "parou", "Interrompido por você")
			case rec.Summary:
				f.act(rec.TS, "texto", "Resumiu a conversa para caber")
			case !tool && (strings.TrimSpace(rec.Text) != "" || rec.Images > 0):
				f.act(rec.TS, "pedido", "Recebeu um pedido")
			}
		case "assistant":
			for _, x := range rec.Blocks {
				switch x.Kind {
				case "tool_use":
					f.act(rec.TS, "ferramenta", amapToolText(x.Name, x.Brief))
					f.pending = x.ToolID
				case "text":
					f.act(rec.TS, "texto", "Escrevendo a resposta")
				}
			}
			if rec.Stop == "end_turn" {
				f.act(rec.TS, "fim", "Terminou a resposta")
			}
		}
	}
}

func (f *amapFile) act(ts, kind, text string) {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return
	}
	if kind != "ferramenta" {
		f.pending = ""
	}
	a := amapAct{At: t.Unix(), Kind: kind, Text: text}
	n := len(f.acts)
	if n > 0 && (f.acts[n-1].Text == text || kind == "fim" && f.acts[n-1].Kind == "texto") {
		f.acts[n-1] = a // repetida: vale a última hora
		return
	}
	f.acts = append(f.acts, a)
	if n >= amapMaxActs {
		f.acts = slices.Clone(f.acts[n+1-amapMaxActs:])
	}
}

// amapToolText: a ferramenta em palavras simples. Do que ela recebeu, só o nome do arquivo
// (um comando pode ter senha).
func amapToolText(name, brief string) string {
	file := ""
	if brief != "" && !strings.HasSuffix(brief, "…") {
		file = path.Base(strings.ReplaceAll(brief, `\`, "/"))
	}
	on := func(verb string) string {
		if file == "" || file == "." || file == "/" {
			return verb + " um arquivo"
		}
		return verb + " " + file
	}
	switch name {
	case "Bash", "PowerShell":
		return "Rodando um comando"
	case "BashOutput", "TaskOutput", "Monitor":
		return "Acompanhando um comando"
	case "Edit", "MultiEdit":
		return on("Editando")
	case "Write":
		return on("Escrevendo")
	case "NotebookEdit":
		return "Editando um caderno"
	case "Read":
		return on("Lendo")
	case "Grep", "Glob", "LS":
		return "Procurando nos arquivos"
	case "WebSearch", "WebFetch":
		return "Pesquisando na internet"
	case "Task", "Agent":
		return "Passando trabalho a um subagente"
	case "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList":
		return "Organizando as tarefas"
	case "AskUserQuestion":
		return "Fazendo uma pergunta a você"
	case "ExitPlanMode":
		return "Mostrando o plano a você"
	case "Skill":
		return "Usando uma habilidade"
	case "mcp__beth-ponte__ponte_enviar":
		return "Mandando mensagem a outro agente"
	case "mcp__beth-ponte__ponte_aguardar":
		return "Esperando mensagem de outro agente"
	}
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		server, _, _ := strings.Cut(rest, "__")
		if server == "beth-ponte" {
			return "Usando a ponte de agentes"
		}
		name, _ = clipRunes(server, 40)
		return "Usando " + name
	}
	name, _ = clipRunes(name, 40)
	return "Usando a ferramenta " + name
}

func amapDay(now time.Time) int64 {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location()).Unix()
}

// amapSum: as respostas desde from, sem repetir as que aparecem em mais de um arquivo.
func amapSum(from int64, files []*amapFile) (t cstTokens) {
	all := map[string]cstUseRec{}
	for _, f := range files {
		for k, r := range f.recs {
			if r.at >= from {
				cstUseMerge(all, k, r)
			}
		}
	}
	for _, r := range all {
		t.add(r)
	}
	return t
}

// --- os agentes do grupo --------------------------------------------------------

const (
	amapOK      = "ok"
	amapNoFile  = chatStNoFile
	amapWSLDown = chatStWSLDown
	amapError   = chatStError
)

// amapWant: um agente do mapa. Sessions: a conversa de agora e as anteriores dele.
type amapWant struct {
	ID, Side, Distro, Profile string
	Sessions                  []string
	All                       bool // também a conversa inteira
}

type amapMember struct {
	State string `json:"state"`
	// Today e All: nil = ainda contando, ou sem dados (State)
	Today *cstTokens `json:"today,omitempty"`
	All   *cstTokens `json:"all,omitempty"`
	// Progress: quanto da conversa inteira já foi lido (%)
	Progress  int       `json:"progress,omitempty"`
	Missing   int       `json:"missing,omitempty"`   // conversas deste agente que não foram achadas
	Subagents int       `json:"subagents,omitempty"` // arquivos de subagentes
	Cut       bool      `json:"cut,omitempty"`       // há subagentes demais: nem todos entram
	Acts      []amapAct `json:"acts,omitempty"`      // da mais velha para a mais nova
	Pending   bool      `json:"pending,omitempty"`   // a última ferramenta ainda não respondeu
	Title     string    `json:"title,omitempty"`
}

type amapSnap struct {
	Members map[string]amapMember
	Today   cstTokens
	Ready   bool // Today já inclui todos os que têm dados
	NoData  int
}

type amapLoc struct {
	path string
	at   time.Time // procurado ou conferido
	st   fs.FileInfo
}

type amapSubs struct {
	at    time.Time
	files []amapLoc
	cut   bool
}

type amapStore struct {
	home    func() string
	glob    func(string) []string
	running func(now time.Time) []string // distros do WSL ligadas, sem abrir processo
	stat    func(string) (os.FileInfo, error)
	now     func() time.Time
	idle    time.Duration

	work  sync.Mutex // quem lê os arquivos; protege o que segue
	files map[string]*amapFile
	locs  map[string]amapLoc // sessão
	subs  map[string]amapSubs

	mu    sync.Mutex
	busy  chan struct{}
	snaps map[string]amapSnap // grupo
	timer *time.Timer
}

func newAmapStore() *amapStore {
	s := &amapStore{home: windowsHomeDir, glob: globFiles, stat: os.Stat, now: time.Now, idle: amapIdle,
		running: func(now time.Time) []string { return wslRunningSeen(now, amapWSLFresh) }}
	s.clear()
	return s
}

var agentMap = newAmapStore()

func (s *amapStore) clear() {
	s.files, s.locs, s.subs = map[string]*amapFile{}, map[string]amapLoc{}, map[string]amapSubs{}
}

func (s *amapStore) drop() {
	s.work.Lock()
	s.clear()
	s.work.Unlock()
	s.mu.Lock()
	s.snaps = nil
	s.mu.Unlock()
}

// refresh lê o que falta e devolve o que se sabe. Uma leitura por vez; se ela demorar (rede do
// WSL), devolve o último resultado e a próxima chamada pega o novo.
func (s *amapStore) refresh(group string, wants []amapWant) amapSnap {
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(s.idle, s.drop)
	done := s.busy
	if done == nil {
		done = make(chan struct{})
		s.busy = done
		go func() {
			snap := s.count(wants)
			s.mu.Lock()
			if s.snaps == nil {
				s.snaps = map[string]amapSnap{}
			}
			s.snaps[group] = snap
			s.busy = nil
			s.mu.Unlock()
			close(done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-done:
	case <-time.After(amapWait):
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snaps[group]
}

func (s *amapStore) count(wants []amapWant) amapSnap {
	s.work.Lock()
	defer s.work.Unlock()
	now := s.now()
	day := amapDay(now)
	start := time.Now()
	more := func() bool { return time.Since(start) < amapBudget }
	snap := amapSnap{Members: map[string]amapMember{}, Ready: true}
	var distros []string
	if slices.ContainsFunc(wants, func(w amapWant) bool { return w.Side == "wsl" }) {
		distros = s.running(now)
	}
	type job struct {
		w     amapWant
		m     amapMember
		main  *amapFile
		files []*amapFile
		locs  []amapLoc
		ready bool
	}
	jobs := make([]*job, len(wants))
	var known []*amapFile
	for i, w := range wants {
		j := &job{w: w}
		jobs[i] = j
		up := []string{""}
		if w.Side == "wsl" {
			up = slices.DeleteFunc(slices.Clone(distros), func(d string) bool { return w.Distro != "" && d != w.Distro })
		}
		if len(up) == 0 { // desligada: o que já foi lido ainda vale; nada de disco
			j.m.State = amapWSLDown
			for _, sid := range w.Sessions {
				if f := s.files[s.locs[amapKey(w, sid)].path]; f != nil {
					j.files = append(j.files, f)
					j.main = cmpFile(j.main, f)
				}
			}
			j.ready = len(j.files) > 0 && !slices.ContainsFunc(j.files, func(f *amapFile) bool { return !f.covered(day, false) })
		} else {
			s.locate(j.w, up, now, func(l amapLoc, sub bool) {
				f := s.files[l.path]
				if f == nil {
					f = newAmapFile(l.path, !sub)
					s.files[l.path] = f
				}
				if sub {
					j.m.Subagents++
				} else {
					j.main = cmpFile(j.main, f)
				}
				j.files, j.locs = append(j.files, f), append(j.locs, l)
			}, &j.m)
			j.m.State = amapOK
			if len(j.files) == 0 {
				j.m.State = amapNoFile
			}
			j.ready = len(j.files) > 0
			for k, f := range j.files {
				done, err := f.sync(j.locs[k].st, day, false, more)
				if err != nil && !f.started {
					j.m.State = amapError
				}
				j.ready = j.ready && done
			}
		}
		if j.ready {
			t := amapSum(day, j.files)
			j.m.Today = &t
		}
		switch {
		case j.ready:
		case j.m.State == amapOK:
			snap.Ready = false
		default:
			snap.NoData++
		}
		known = append(known, j.files...)
	}
	for _, j := range jobs {
		if j.w.All && j.m.State == amapOK && j.ready {
			done, left, total := true, int64(0), int64(0)
			for k, f := range j.files {
				ok, _ := f.sync(j.locs[k].st, 0, true, more)
				done = done && ok
				left, total = left+f.lo, total+max(f.hi, f.size)
			}
			if done {
				t := amapSum(0, j.files)
				j.m.All = &t
			} else if total > 0 {
				j.m.Progress = int(100 * (total - left) / total)
			}
		}
		if f := j.main; f != nil {
			j.m.Acts, j.m.Pending, j.m.Title = slices.Clone(f.acts), f.pending != "", f.title.Title
		}
		snap.Members[j.w.ID] = j.m
	}
	snap.Today = amapSum(day, known)
	return snap
}

func cmpFile(a, b *amapFile) *amapFile {
	if a != nil {
		return a
	}
	return b
}

func amapKey(w amapWant, sid string) string { return w.Side + "|" + w.Distro + "|" + sid }

// locate acha os arquivos do agente: a conversa de agora, as anteriores e os subagentes
// (<sessão>\subagents). A de agora é conferida sempre; o resto, a cada amapSlowEvery.
func (s *amapStore) locate(w amapWant, distros []string, now time.Time, found func(l amapLoc, sub bool), m *amapMember) {
	for i, sid := range w.Sessions {
		key := amapKey(w, sid)
		l, seen := s.locs[key]
		if l.path == "" && (!seen || now.Sub(l.at) >= amapFindEvery) {
			l = amapLoc{at: now}
			l.path, _ = chatResolvePath(agentRecord{SessionID: sid, Side: w.Side, Profile: w.Profile},
				chatPathDeps{home: s.home, glob: s.glob, runningDistros: func() []string { return distros }})
		}
		if l.path != "" && (l.st == nil || i == 0 || now.Sub(l.at) >= amapSlowEvery) {
			st, err := s.stat(l.path)
			if err != nil {
				delete(s.files, l.path)
				l = amapLoc{at: now}
			} else {
				l.st, l.at = st, now
			}
		}
		s.locs[key] = l
		if l.path == "" {
			m.Missing++
			continue
		}
		found(l, false)
		sub, ok := s.subs[l.path]
		if !ok || now.Sub(sub.at) >= amapSlowEvery {
			sub = amapSubagents(strings.TrimSuffix(l.path, ".jsonl"), now)
			s.subs[l.path] = sub
		}
		m.Cut = m.Cut || sub.cut
		for _, x := range sub.files {
			found(x, true)
		}
	}
}

func amapSubagents(dir string, now time.Time) amapSubs {
	out := amapSubs{at: now}
	_ = filepath.WalkDir(filepath.Join(dir, "subagents"), func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		if len(out.files) >= amapMaxSubs {
			out.cut = true
			return fs.SkipAll
		}
		if st, err := e.Info(); err == nil {
			out.files = append(out.files, amapLoc{path: p, st: st})
		}
		return nil
	})
	return out
}
