package main

// session_search_run.go — o motor de "Buscar nas sessões": enumera os terminais abertos,
// resolve os arquivos de cada um por escopo e os lê em streaming, com limite de tempo, de
// tamanho e de nº de trechos. Fora da thread de UI (o handler HTTP roda em sua própria
// goroutine) e com concorrência limitada entre sessões.

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// searchSessions faz a busca inteira e devolve os grupos por terminal.
func searchSessions(d sessSearchDeps, req sessSearchReq) (sessSearchResult, error) {
	if req.Scopes.none() {
		return sessSearchResult{}, &sessErr{"escolha ao menos um escopo (Conversa, Memória, Instruções ou Estado salvo)"}
	}
	m, err := newMatcher(req)
	if err != nil {
		return sessSearchResult{}, err
	}
	start := d.now()
	dl := d.deadline
	if dl <= 0 {
		dl = sessSearchDeadline
	}
	deadline := start.Add(dl)

	recs := d.records()
	var live map[int]bool
	if d.livePanes != nil {
		live = d.livePanes()
	}
	sessions := openSessions(recs, live)
	open := len(sessions)
	if req.Closed {
		sessions = append(sessions, closedSessions(recs, sessions)...)
	}
	// os processos são lidos junto com a busca (no WSL leva um ou dois segundos)
	var claudes []sessClaude
	claudesErr := error(&sessErr{"sem leitura"})
	read := make(chan struct{})
	go func() {
		defer close(read)
		if d.claudes != nil {
			claudes, claudesErr = d.claudes()
		}
	}()

	var (
		mu      sync.Mutex
		groups  = []sessGroup{} // nunca nil: a tela espera uma lista no JSON
		scanned int
		partial bool
		total   int // trechos já coletados (teto geral)
	)
	states := &sessStateIndex{}
	sem := make(chan struct{}, sessWorkers)
	var wg sync.WaitGroup
	for i, rec := range sessions {
		rec, isOpen := rec, i < open
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if d.now().After(deadline) {
				mu.Lock()
				partial = true
				mu.Unlock()
				return
			}
			g, filesRead, cut := searchOneSession(d, m, req, rec, states, deadline, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return total >= sessMaxTotalSnippets
			}, func(n int) {
				mu.Lock()
				total += n
				mu.Unlock()
			})
			g.Open = isOpen
			if !isOpen && g.Count == 0 {
				g.Note = "" // encerrada e sem o termo: nada a dizer
			}
			<-read
			if claudesErr == nil {
				g.State = sessState(d, claudes, rec, isOpen)
				g.CanDelete = g.CanDelete && (g.State == sessStIdle || g.State == sessStClosed)
			} else {
				g.CanDelete = false
			}
			mu.Lock()
			scanned += filesRead
			if cut {
				partial = true
			}
			if g.Count > 0 || g.Note != "" {
				groups = append(groups, g)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	// ordem estável: mais ocorrências primeiro, depois por pane
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Pane < groups[j].Pane
	})
	res := sessSearchResult{Groups: groups, Scanned: scanned, Panes: open, Closed: len(sessions) - open, Elapsed: d.now().Sub(start).Milliseconds(), Partial: partial}
	if partial {
		res.Note = "Resultado parcial: a busca parou no limite de tempo ou de tamanho."
	}
	// Só contagens e tempo no log — nunca o termo nem os trechos.
	if d.logf != nil {
		d.logf("BUSCA-SESSOES terminais=%d arquivos=%d trechos=%d parcial=%v tempo=%dms", len(sessions), scanned, total, partial, res.Elapsed)
	}
	return res, nil
}

// openSessions: uma sessão por terminal aberto (registro não encerrado, com pane vivo).
// Terminais sem sessão do agente ficam de fora. Dois panes com o mesmo session_id (perfis
// diferentes) viram dois grupos.
func openSessions(recs []agentRecord, live map[int]bool) []agentRecord {
	panes := map[int]bool{}
	for _, r := range recs {
		if r.Pane >= 0 && r.Ended == 0 && agentSessionIDRe.MatchString(r.SessionID) {
			panes[r.Pane] = true
		}
	}
	var out []agentRecord
	for pane := range panes {
		if live != nil && !live[pane] {
			continue // o registro ficou, mas o terminal não está mais aberto
		}
		if rec, ok := chatRecordFor(recs, pane); ok {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pane < out[j].Pane })
	return out
}

// closedSessions: as sessões gravadas que não estão entre as abertas (o Claude saiu, ou o
// terminal fechou). A mesma sessão no mesmo perfil entra uma vez só.
func closedSessions(recs, open []agentRecord) []agentRecord {
	key := func(r agentRecord) string { return r.SessionID + "|" + r.Side + "|" + r.Profile }
	seen := map[string]bool{}
	for _, r := range open {
		seen[key(r)] = true
	}
	var out []agentRecord
	for _, r := range recs {
		if r.Pane < 0 || seen[key(r)] || !agentSessionIDRe.MatchString(r.SessionID) {
			continue
		}
		seen[key(r)] = true
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// searchOneSession resolve os arquivos da sessão e busca em cada um.
func searchOneSession(d sessSearchDeps, m *matcher, req sessSearchReq, rec agentRecord, states *sessStateIndex, deadline time.Time, atCap func() bool, addN func(int)) (sessGroup, int, bool) {
	g := sessGroup{Pane: rec.Pane, Side: rec.Side, Profile: profileShort(rec.Profile), Cwd: cwdPath(rec.Cwd), Session: rec.SessionID, Hits: []sessHit{}}
	if len(rec.SessionID) >= 8 {
		g.SessShort = rec.SessionID[:8]
	}

	jsonl, state := "", chatStNoSession
	if req.Scopes.Conversa || req.Scopes.Memoria || req.Scopes.Instrucoes || req.Scopes.Estado {
		jsonl, state = chatResolvePath(rec, d.paths)
	}
	if req.Scopes.Conversa && state != chatStOK {
		g.Note = sessStateText(state)
	}

	g.CanDelete = state == chatStOK && sessDeletable(jsonl, rec.SessionID)

	targets := sessTargetsFor(req.Scopes, rec, jsonl, d.stateDirs, states)
	filesRead := 0
	cut := false
	for _, t := range targets {
		if d.now().After(deadline) {
			cut = true
			break
		}
		if atCap() {
			cut = true
			break
		}
		room := sessMaxSnippetsPerSes - len(g.Hits)
		if room > sessMaxSnippetPerFile {
			room = sessMaxSnippetPerFile
		}
		if room < 1 {
			room = 1 // ainda conta ocorrências, só não guarda mais trechos
		}
		count, hits, fcut := searchFile(m, t, room, deadline, d.now)
		if count < 0 {
			continue // não existe ou não abriu
		}
		filesRead++
		g.Count += count
		if len(g.Hits) < sessMaxSnippetsPerSes {
			take := hits
			if n := sessMaxSnippetsPerSes - len(g.Hits); len(take) > n {
				take = take[:n]
			}
			g.Hits = append(g.Hits, take...)
			addN(len(take))
		}
		if fcut {
			cut = true
		}
	}
	return g, filesRead, cut
}

func profileShort(p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), `/\`)
	if p == "" {
		return ""
	}
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func sessStateText(state string) string {
	switch state {
	case chatStNoFile:
		return "sessão aberta, sem transcrito no disco (arquivado?)"
	case chatStWSLDown:
		return "a distro do WSL deste terminal não está ligada"
	case chatStNoSession:
		return "este terminal ainda não gravou a sessão do agente"
	default:
		return ""
	}
}

// sessTargetsFor monta a lista de arquivos a buscar para a sessão, por escopo.
func sessTargetsFor(sc sessScopes, rec agentRecord, jsonl string, stateDirs func(agentRecord, string) []string, states *sessStateIndex) []sessTarget {
	var out []sessTarget
	if sc.Conversa && jsonl != "" {
		out = append(out, sessTarget{scope: "conversa", path: jsonl, jsonl: true})
	}
	// memória e instruções do perfil dependem da pasta projects/<pasta> do .jsonl
	if jsonl != "" {
		projDir := filepath.Dir(jsonl)                   // projects/<pasta>
		configDir := filepath.Dir(filepath.Dir(projDir)) // raiz do perfil
		if sc.Memoria {
			for _, p := range globFiles(filepath.Join(projDir, "memory", "*.md")) {
				out = append(out, sessTarget{scope: "memoria", role: sessRoleMemoria, path: p})
			}
		}
		if sc.Instrucoes {
			out = append(out, sessTarget{scope: "instrucoes", role: sessRoleInstrucao, path: filepath.Join(configDir, "CLAUDE.md")})
		}
	}
	if sc.Instrucoes {
		if cwd := sessCwdFsPath(rec, jsonl); cwd != "" {
			out = append(out, sessTarget{scope: "instrucoes", role: sessRoleInstrucao, path: filepath.Join(cwd, "CLAUDE.md")})
			out = append(out, sessTarget{scope: "instrucoes", role: sessRoleInstrucao, path: filepath.Join(cwd, "AGENTS.md")})
		}
	}
	if sc.Estado && stateDirs != nil {
		for _, dir := range stateDirs(rec, jsonl) {
			for _, p := range states.files(dir, rec) {
				out = append(out, sessTarget{scope: "estado", role: sessRoleEstado, path: p})
			}
		}
	}
	return out
}

// sessCwdFsPath: o cwd da sessão como caminho de arquivo. No WSL, caminho de rede da distro.
func sessCwdFsPath(rec agentRecord, jsonl string) string {
	cwd := cwdPath(rec.Cwd)
	if cwd == "" {
		return ""
	}
	if strings.HasPrefix(cwd, `\\`) {
		return cwd // já é caminho de rede
	}
	if rec.Side == "wsl" && strings.HasPrefix(cwd, "/") {
		if distro := wslDistroFromUNC(jsonl); distro != "" && safeDistroName(distro) {
			return `\\wsl.localhost\` + distro + strings.ReplaceAll(cwd, "/", `\`)
		}
		return "" // sem distro não dá para abrir o caminho do Linux no Windows
	}
	return cwd
}

// sessStateIndex guarda, durante uma busca, os arquivos de estado de cada pasta e o começo
// deles: sem isto cada sessão relia todos os arquivos da pasta.
type sessStateIndex struct {
	mu   sync.Mutex
	dirs map[string]*sessStateDir
}

type sessStateDir struct {
	once  sync.Once
	files []sessStateFile
}

type sessStateFile struct{ path, head string }

func (x *sessStateIndex) list(dir string) []sessStateFile {
	x.mu.Lock()
	if x.dirs == nil {
		x.dirs = map[string]*sessStateDir{}
	}
	d := x.dirs[dir]
	if d == nil {
		d = &sessStateDir{}
		x.dirs[dir] = d
	}
	x.mu.Unlock()
	d.once.Do(func() {
		for _, pat := range []string{"estado--*.md", "resumo--*.md", "compactar--*.md", "conversa--*.md"} {
			for _, p := range globFiles(filepath.Join(dir, pat)) {
				d.files = append(d.files, sessStateFile{p, fileHead(p)})
			}
		}
	})
	return d.files
}

// files: os arquivos de estado salvo (texto) que dá para ligar a esta sessão.
// Liga pelo id da sessão (completo ou os 8 primeiros) no nome do arquivo ou no começo dele.
// Pula os .zst (conversa-- compactada). Limita o nº de arquivos lidos por pasta.
func (x *sessStateIndex) files(dir string, rec agentRecord) []string {
	sid := rec.SessionID
	short := ""
	if len(sid) >= 8 {
		short = sid[:8]
	}
	var out []string
	for _, f := range x.list(dir) {
		base := filepath.Base(f.path)
		// o começo do arquivo cita o id da sessão (ex. resumo-- traz "sessao: <id>")
		if (short != "" && (strings.Contains(base, short) || strings.Contains(f.head, sid))) || strings.Contains(base, sid) {
			out = append(out, f.path)
		}
		if len(out) >= 24 {
			return out
		}
	}
	return out
}

// fileHead: o começo do arquivo (até 8 KiB); "" se não abriu.
func fileHead(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 8<<10)
	n, _ := f.Read(buf)
	return string(buf[:n])
}

// ---- leitura dos arquivos ----------------------------------------------------------

// searchFile busca em um arquivo. room: quantos trechos no máximo guardar. Devolve o total de
// ocorrências (mesmo além de room; -1 = não abriu), os trechos e se cortou por tempo/tamanho.
func searchFile(m *matcher, t sessTarget, room int, deadline time.Time, now func() time.Time) (int, []sessHit, bool) {
	f, err := os.Open(t.path)
	if err != nil {
		return -1, nil, false
	}
	defer f.Close()
	if t.jsonl {
		return searchJSONL(m, t, f, room, deadline, now)
	}
	return searchMarkdown(m, t, f, room, deadline, now)
}

// searchMarkdown: arquivo de texto, linha a linha.
func searchMarkdown(m *matcher, t sessTarget, f *os.File, room int, deadline time.Time, now func() time.Time) (int, []sessHit, bool) {
	if st, err := f.Stat(); err == nil && st.Size() > sessMaxMemFileBytes {
		return 0, nil, true
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	count, line := 0, 0
	var hits []sessHit
	for sc.Scan() {
		line++
		if line%512 == 0 && now().After(deadline) {
			return count, hits, true
		}
		text := sc.Text()
		ft := foldText(text, m.fold)
		locs := m.find(ft, room+1)
		if len(locs) == 0 {
			continue
		}
		count += len(locs)
		for _, loc := range locs {
			if len(hits) >= room {
				break
			}
			hits = append(hits, sessHit{Scope: t.scope, File: filepath.Base(t.path), Line: line, Role: t.role, Snippet: snippetAround(ft, loc[0], loc[1])})
		}
	}
	return count, hits, false
}

// searchJSONL: transcrito do Claude (uma linha JSON por registro). Decodifica como o chat e
// busca nos trechos de texto (papel por segmento). "linha" = ordinal do registro.
func searchJSONL(m *matcher, t sessTarget, f *os.File, room int, deadline time.Time, now func() time.Time) (int, []sessHit, bool) {
	r := bufio.NewReaderSize(f, 1<<20)
	var lineBuf, foldBuf []byte
	count, ordinal := 0, 0
	var hits []sessHit
	var read int64
	cut := false
	for {
		lineBytes, err := readJSONLLine(r, &lineBuf)
		if len(lineBytes) > 0 {
			read += int64(len(lineBytes))
			ordinal++
			if ordinal%256 == 0 && now().After(deadline) {
				cut = true
				break
			}
			if read > sessMaxJSONLBytes {
				cut = true
				break
			}
			var rec claudeRec
			status := decIgnored
			if m.mayMatch(lineBytes, &foldBuf) {
				rec, status = decodeClaudeLine(lineBytes, 0)
			}
			if status == decOK {
				for _, seg := range sessSegments(rec) {
					ft := foldText(seg.text, m.fold)
					locs := m.find(ft, room+1)
					if len(locs) == 0 {
						continue
					}
					count += len(locs)
					for _, loc := range locs {
						if len(hits) >= room {
							break
						}
						hits = append(hits, sessHit{Scope: t.scope, File: filepath.Base(t.path), Line: ordinal, Role: seg.role, Date: shortDate(rec.TS), Snippet: snippetAround(ft, loc[0], loc[1])})
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	return count, hits, cut
}

// readJSONLLine lê uma linha (até '\n'), com teto de tamanho. Linha maior que chatMaxLine é
// descartada (devolve vazio) para não estourar memória. A linha vale até a próxima leitura
// (usa a memória de keep).
func readJSONLLine(r *bufio.Reader, keep *[]byte) ([]byte, error) {
	buf := (*keep)[:0]
	defer func() { *keep = buf }()
	over := false
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > chatMaxLine {
			over = true
		} else if !over {
			buf = append(buf, chunk...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if over {
			return nil, err
		}
		return buf, err
	}
}

// segmento de texto de um registro, com o papel (pt-BR).
type sessSegment struct {
	role string
	text string
}

func sessSegments(rec claudeRec) []sessSegment {
	var out []sessSegment
	add := func(role, text string) {
		if strings.TrimSpace(text) != "" {
			out = append(out, sessSegment{role: role, text: text})
		}
	}
	switch rec.Type {
	case "user":
		if rec.Summary {
			add(sessRoleSistema, rec.Text)
			return out
		}
		if rec.Meta {
			return out
		}
		add(sessRolePessoa, rec.Text)
		for _, b := range rec.Blocks {
			if b.Kind == "tool_result" {
				add(sessRoleFerramenta, b.Text)
			}
		}
	case "assistant":
		for _, b := range rec.Blocks {
			switch b.Kind {
			case "text", "thinking":
				add(sessRoleAgente, b.Text)
			case "tool_use":
				add(sessRoleFerramenta, strings.TrimSpace(b.Name+" "+b.Brief+" "+b.Input))
			case "tool_result":
				add(sessRoleFerramenta, b.Text)
			}
		}
	case "system":
		add(sessRoleSistema, rec.Sub)
	}
	return out
}

// shortDate: a data (YYYY-MM-DD) do timestamp ISO do registro, se houver.
func shortDate(ts string) string {
	if len(ts) >= 10 && ts[4] == '-' && ts[7] == '-' {
		return ts[:10]
	}
	return ""
}
