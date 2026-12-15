package main

// start_page.go — a página de início: aparece quando nenhuma aba tem terminal (pedido do
// Rodrigo em 2026-12-04, depois de um reinício em que o host voltou com 40 terminais e as
// abas voltaram como "Aba 1" vazia).
//
// GET /api/start diz o que dá para pôr de volta:
//   - organizações de abas anteriores, tiradas das cópias do web-settings.json (pasta
//     backups/) e do .bak. Cada terminal de cada aba é procurado no host de agora: o mesmo
//     terminal (mesmo host), o terminal que a restauração recriou para ele (as linhas
//     "RESTAURA terminal era=X ... agora=Y" do events.log) ou, por último, um terminal com o
//     mesmo título;
//   - listas de terminais guardadas (pane-specs.json, a cópia de antes da restauração, a
//     receita guardada de outro host, a restauração em andamento e as cópias da pasta
//     backups/), cada uma com os terminais que faltam no host;
//   - um resumo: tempo do host no ar, processos e consoles do Windows e o fim da última
//     restauração.
//
// POST /api/start/recreate recria terminais escolhidos de uma lista com a mesma restauração
// do "Restaurar" da faixa (restore_saved.go): WSL que ainda não subiu, init da distro e
// pastas que faltam funcionam igual. A organização das abas é montada pela interface.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	startMaxLayouts = 8
	startMaxLists   = 10
	startMaxLog     = 8
	startMaxLogRead = 4 << 20
)

// startLeaf: um terminal de uma aba da organização anterior.
type startLeaf struct {
	Old   int    `json:"old"`  // o id no host em que a aba foi gravada
	Pane  int    `json:"pane"` // o id de agora (-1 = não está no host)
	Title string `json:"title,omitempty"`
	Cwd   string `json:"cwd,omitempty"`
	Tool  string `json:"tool,omitempty"`
	// How: "host" (o mesmo terminal), "restaurado" (recriado pela restauração) ou "titulo".
	How string `json:"how,omitempty"`
}

type startTab struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Root: a árvore da aba com os ids de agora; folha que não está no host vem com gone.
	Root   *LayoutNode `json:"root"`
	Leaves []startLeaf `json:"leaves"`
}

type startLayout struct {
	ID        string     `json:"id"`
	Source    string     `json:"source"` // copia | bak
	SavedAt   string     `json:"saved_at"`
	Host      string     `json:"host_id,omitempty"`
	Tabs      []startTab `json:"tabs"`
	Terminals int        `json:"terminals"`
	Found     int        `json:"found"`
}

type startSpec struct {
	Pane   int    `json:"pane_id"`
	Kind   string `json:"kind"`
	Distro string `json:"distro,omitempty"`
	Cwd    string `json:"cwd,omitempty"`
	Title  string `json:"title,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Agent  bool   `json:"agent,omitempty"` // tinha sessão de agente para retomar
	Name   string `json:"name,omitempty"`  // nome dado ao terminal no Studio
}

type startList struct {
	ID      string      `json:"id"`
	Label   string      `json:"label"`
	SavedAt string      `json:"saved_at"`
	Host    string      `json:"host_id"`
	Total   int         `json:"total"`
	Missing []startSpec `json:"missing"`

	file specsFile
}

type startLogLine struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

type startRestore struct {
	At        string `json:"at"`
	From      string `json:"from"`
	Total     int    `json:"total"`
	Recreated int    `json:"recreated"`
	Failed    int    `json:"failed"`
	Pending   int    `json:"pending"`
}

type startStats struct {
	HostID      string         `json:"host_id"`
	HostStarted string         `json:"host_started,omitempty"`
	UptimeSec   int64          `json:"uptime_sec,omitempty"`
	Procs       int            `json:"procs,omitempty"`
	Consoles    int            `json:"consoles,omitempty"`
	Restoring   bool           `json:"restoring"`
	LastRestore *startRestore  `json:"last_restore,omitempty"`
	RestoreLog  []startLogLine `json:"restore_log"`
}

type startView struct {
	Layouts []startLayout `json:"layouts"`
	Lists   []startList   `json:"lists"`
	Stats   startStats    `json:"stats"`
}

// --- o que a restauração já recriou (events.log) ----------------------------------------

var (
	evHeadRe     = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})(?:\.\d+)? pid=\d+ host_id=(\S+) \S+ sessao=\S+ (.*)$`)
	evTerminalRe = regexp.MustCompile(`^RESTAURA terminal era=(\d+) .*resultado=recriado agora=(\d+)`)
	evFinishedRe = regexp.MustCompile(`^RESTAURA terminou receita_de=(\S+) terminais=(\d+) recriados=(\d+) falharam=(\d+) pendentes=(\d+)`)
)

// restoreEras: o que o events.log diz sobre as restaurações feitas NESTE host:
// receita_de -> (id antigo -> id novo), o fim da última e as últimas decisões.
type restoreEras struct {
	maps map[string]map[int]int
	last *startRestore
	log  []startLogLine
}

func parseRestoreEras(lines []string, host string) restoreEras {
	out := restoreEras{maps: map[string]map[int]int{}}
	batch := map[int]int{}
	for _, ln := range lines {
		m := evHeadRe.FindStringSubmatch(ln)
		if m == nil || !strings.HasPrefix(m[3], "RESTAURA ") {
			continue
		}
		at, lineHost, text := m[1], m[2], m[3]
		if t := evTerminalRe.FindStringSubmatch(text); t != nil && lineHost == host {
			era, _ := strconv.Atoi(t[1])
			now, _ := strconv.Atoi(t[2])
			batch[era] = now
		}
		// o resumo fica com as decisões e os fins: cada terminal, cada sessão e o
		// "mesmo host" de toda abertura do Studio são miúdos demais
		if strings.HasPrefix(text, "RESTAURA terminal ") || strings.HasPrefix(text, "RESTAURA sessao ") ||
			strings.HasPrefix(text, "RESTAURA leu ") || strings.Contains(text, "motivo=mesmo_host") {
			continue
		}
		if f := evFinishedRe.FindStringSubmatch(text); f != nil {
			if lineHost == host {
				dst := out.maps[f[1]]
				if dst == nil {
					dst = map[int]int{}
					out.maps[f[1]] = dst
				}
				for k, v := range batch {
					dst[k] = v
				}
			}
			batch = map[int]int{}
			n := func(i int) int { v, _ := strconv.Atoi(f[i]); return v }
			out.last = &startRestore{At: at, From: f[1], Total: n(2), Recreated: n(3), Failed: n(4), Pending: n(5)}
		}
		out.log = append(out.log, startLogLine{At: at, Text: strings.TrimPrefix(text, "RESTAURA ")})
		if len(out.log) > startMaxLog {
			out.log = out.log[len(out.log)-startMaxLog:]
		}
	}
	return out
}

// readEventLines: events.1.log e events.log, do mais velho para o mais novo (no máximo os
// últimos 4 MB de cada).
func readEventLines(dir string) []string {
	var out []string
	for _, name := range []string{"events.1.log", "events.log"} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if fi, err := f.Stat(); err == nil && fi.Size() > startMaxLogRead {
			_, _ = f.Seek(fi.Size()-startMaxLogRead, 0)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			out = append(out, sc.Text())
		}
		f.Close()
	}
	return out
}

// --- organizações de abas anteriores ----------------------------------------------------

// titleKey: o título sem o indicador do agente na frente ("✳ ERP", "⠂ ERP" -> "erp").
func titleKey(s string) string {
	s = strings.TrimLeftFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.ToLower(strings.TrimSpace(s))
}

// mapStartLayout copia as abas abertas de l com os ids de agora. used: terminais já
// atribuídos (um terminal vai para uma aba só).
func mapStartLayout(l *WebLayout, live map[int]paneMeta, host string, eras map[string]map[int]int) []startTab {
	used := map[int]bool{}
	byTitle := map[string][]int{}
	ids := make([]int, 0, len(live))
	for id := range live {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if k := titleKey(live[id].title); k != "" {
			byTitle[k] = append(byTitle[k], id)
		}
	}
	type pend struct {
		n    *LayoutNode
		info *startLeaf
	}
	var tabs []startTab
	var later []pend
	// primeiro o que é certo (mesmo terminal ou recriado pela restauração), depois o título
	for _, t := range l.Tabs {
		if t.Root == nil {
			continue
		}
		root := cloneNode(t.Root)
		tab := startTab{ID: t.ID, Name: t.Name, Root: root}
		var leaves []*LayoutNode
		forEachLeafOf(root, func(n *LayoutNode) {
			if !n.Gone {
				leaves = append(leaves, n)
			}
		})
		if len(leaves) == 0 {
			continue
		}
		tab.Leaves = make([]startLeaf, len(leaves))
		for i, n := range leaves {
			info := &tab.Leaves[i]
			*info = startLeaf{Old: n.Pane, Pane: -1, Title: n.Title, Cwd: n.Cwd, Tool: n.Tool}
			if _, ok := live[n.Pane]; ok && (n.HostID == "" || n.HostID == host) && !used[n.Pane] {
				info.Pane, info.How = n.Pane, "host"
			} else if nid, ok := eras[n.HostID][n.Pane]; ok && n.HostID != host && !used[nid] {
				if _, alive := live[nid]; alive {
					info.Pane, info.How = nid, "restaurado"
				}
			}
			if info.Pane >= 0 {
				used[info.Pane] = true
				n.Pane, n.HostID, n.Title, n.Cwd = info.Pane, host, live[info.Pane].title, live[info.Pane].cwd
				continue
			}
			later = append(later, pend{n, info})
		}
		tabs = append(tabs, tab)
	}
	for _, p := range later {
		for _, id := range byTitle[titleKey(p.info.Title)] {
			if !used[id] && titleKey(p.info.Title) != "" {
				used[id] = true
				p.info.Pane, p.info.How = id, "titulo"
				p.n.Pane, p.n.HostID, p.n.Title, p.n.Cwd = id, host, live[id].title, live[id].cwd
				break
			}
		}
		if p.info.Pane < 0 {
			p.n.Gone = true
		}
	}
	return tabs
}

func cloneNode(n *LayoutNode) *LayoutNode {
	if n == nil {
		return nil
	}
	c := *n
	c.Sizes = append([]float64(nil), n.Sizes...)
	c.Children = nil
	for _, k := range n.Children {
		c.Children = append(c.Children, cloneNode(k))
	}
	return &c
}

// layoutSig: o que distingue duas organizações (nomes e terminais das abas abertas).
func layoutSig(l *WebLayout) string {
	var b strings.Builder
	for _, t := range l.Tabs {
		b.WriteString(t.Name)
		b.WriteByte('[')
		forEachLeafOf(t.Root, func(n *LayoutNode) {
			if !n.Gone {
				fmt.Fprintf(&b, "%s/%d,", n.HostID, n.Pane)
			}
		})
		b.WriteString("]")
	}
	return b.String()
}

func layoutLeafCount(l *WebLayout) int {
	n := 0
	for _, t := range l.Tabs {
		forEachLeafOf(t.Root, func(x *LayoutNode) {
			if !x.Gone {
				n++
			}
		})
	}
	return n
}

type layoutSource struct {
	id, source string
	at         time.Time
	data       []byte
}

// startLayouts: as organizações anteriores, a mais nova primeiro, sem repetidas e sem a de agora.
func startLayouts(srcs []layoutSource, current *WebLayout, live map[int]paneMeta, host string, eras map[string]map[int]int) []startLayout {
	seen := map[string]bool{}
	if current != nil {
		seen[layoutSig(current)] = true
	}
	sort.SliceStable(srcs, func(i, j int) bool { return srcs[i].at.After(srcs[j].at) })
	var out []startLayout
	for _, s := range srcs {
		if len(out) >= startMaxLayouts {
			break
		}
		var ws struct {
			Layout *WebLayout `json:"layout"`
		}
		if json.Unmarshal(stripBOM(s.data), &ws) != nil || ws.Layout == nil || layoutLeafCount(ws.Layout) == 0 {
			continue
		}
		sig := layoutSig(ws.Layout)
		if seen[sig] {
			continue
		}
		seen[sig] = true
		tabs := mapStartLayout(ws.Layout, live, host, eras)
		sl := startLayout{ID: s.id, Source: s.source, SavedAt: s.at.Format(time.RFC3339), Tabs: tabs}
		for _, t := range tabs {
			for _, lf := range t.Leaves {
				sl.Terminals++
				if lf.Pane >= 0 {
					sl.Found++
				}
			}
		}
		forEachLeaf(ws.Layout, func(n *LayoutNode) {
			if sl.Host == "" && !n.Gone && n.HostID != "" {
				sl.Host = n.HostID
			}
		})
		out = append(out, sl)
	}
	return out
}

// layoutSources: as cópias do web-settings.json (pasta backups/) e o .bak.
func layoutSources(dir string) []layoutSource {
	var out []layoutSource
	if vs, err := listBackups(backupsDir(dir)); err == nil {
		for _, v := range vs {
			if v.File != webSettingsFile {
				continue
			}
			if b, err := readBackup(v); err == nil {
				out = append(out, layoutSource{id: "backup:" + v.Name, source: "copia", at: v.At, data: b})
			}
		}
	}
	p := filepath.Join(dir, webSettingsFile+".bak")
	if fi, err := os.Stat(p); err == nil && fi.Size() < backupMaxOne {
		if b, err := os.ReadFile(p); err == nil {
			out = append(out, layoutSource{id: "bak", source: "bak", at: fi.ModTime(), data: b})
		}
	}
	return out
}

// --- listas de terminais ----------------------------------------------------------------

type listSource struct {
	id, label string
	file      specsFile
}

// listSources: as listas de terminais no disco, na ordem em que valem mais.
func listSources(dir string) []listSource {
	var out []listSource
	add := func(id, label, path string) {
		if f, ok := loadSpecs(path); ok && len(f.Specs) > 0 {
			out = append(out, listSource{id, label, f})
		}
	}
	add("marker", "Restauração que não terminou", filepath.Join(dir, "restore-pending-recipe.json"))
	// terminais que fecharam numa queda do WSL (wsl_alert.go), a mais nova primeiro
	for i, n := range quedaFiles(dir) {
		if i >= 3 {
			break
		}
		add("queda:"+n, quedaLabel(n), filepath.Join(dir, quedasDir, n))
	}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			n := e.Name()
			if !e.Type().IsRegular() || !strings.HasPrefix(n, "pane-specs.") || !strings.HasSuffix(n, ".json") {
				continue
			}
			if n == "pane-specs.json" || n == "pane-specs.before-restore.json" {
				continue
			}
			add("file:"+n, "Lista guardada de outro host", filepath.Join(dir, n))
		}
	}
	add("before", "Lista de antes da última restauração", filepath.Join(dir, "pane-specs.before-restore.json"))
	add("before-bak", "Cópia da lista de antes da restauração", filepath.Join(dir, "pane-specs.before-restore.json.bak"))
	if vs, err := listBackups(backupsDir(dir)); err == nil {
		for _, v := range vs {
			if v.File != "pane-specs.json" {
				continue
			}
			b, err := readBackup(v)
			if err != nil {
				continue
			}
			var f specsFile
			if json.Unmarshal(stripBOM(b), &f) == nil && len(f.Specs) > 0 {
				out = append(out, listSource{"backup:" + v.Name, "Cópia da lista de terminais", f})
			}
		}
	}
	add("current", "Lista de agora", filepath.Join(dir, "pane-specs.json"))
	return out
}

func toStartSpec(s paneSpec) startSpec {
	out := startSpec{Pane: s.PaneID, Kind: s.Kind, Distro: s.Distro, Cwd: s.Cwd, Title: s.Title, Agent: s.Resume != nil, Name: s.Name}
	if s.Tool != nil {
		out.Tool = s.Tool.Kind
	}
	return out
}

// startLists: as listas sem repetidas, cada uma com o que falta no host (have).
func startLists(srcs []listSource, have []paneSpec) []startList {
	seen := map[string]bool{}
	var out []startList
	for _, s := range srcs {
		if len(out) >= startMaxLists {
			break
		}
		key := s.file.HostID + "#" + structKey(s.file.Specs)
		if seen[key] {
			continue
		}
		seen[key] = true
		l := startList{ID: s.id, Label: s.label, SavedAt: s.file.SavedAt, Host: s.file.HostID, Total: len(s.file.Specs), Missing: []startSpec{}, file: s.file}
		for _, m := range missingSpecs(s.file.Specs, have) {
			l.Missing = append(l.Missing, toStartSpec(m))
		}
		out = append(out, l)
	}
	return out
}

// --- resumo -----------------------------------------------------------------------------

// hostStarted: o host_id é "pid@<mtime do host.pid>", gravado quando o host sobe.
func hostStarted(host string) (time.Time, bool) {
	i := strings.LastIndexByte(host, '@')
	if i < 0 {
		return time.Time{}, false
	}
	sec, err := strconv.ParseInt(host[i+1:], 10, 64)
	if err != nil || sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(sec, 0), true
}

// --- montagem e HTTP --------------------------------------------------------------------

func (st *settingsStore) liveCopy() map[int]paneMeta {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[int]paneMeta, len(st.live))
	for k, v := range st.live {
		out[k] = v
	}
	return out
}

// busy: uma restauração está rodando.
func (c *restoreCoordinator) busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// haveSpecs: as receitas dos terminais que o host tem agora.
func (h *hub) haveSpecs() []paneSpec {
	h.mu.Lock()
	list := h.lastList
	h.mu.Unlock()
	if len(list) == 0 || h.restore == nil || countPanes(list) == 0 {
		return nil
	}
	return h.restore.d.buildSpecs(list)
}

func (h *hub) startView(now time.Time) startView {
	dir := dataDir()
	host := settings.hostID()
	live := settings.liveCopy()
	eras := parseRestoreEras(readEventLines(dir), host)
	v := startView{
		Layouts: startLayouts(layoutSources(dir), settings.snapshot().Layout, live, host, eras.maps),
		Lists:   startLists(listSources(dir), h.haveSpecs()),
		Stats:   startStats{HostID: host, LastRestore: eras.last, RestoreLog: eras.log},
	}
	if v.Layouts == nil {
		v.Layouts = []startLayout{}
	}
	if v.Lists == nil {
		v.Lists = []startList{}
	}
	if v.Stats.RestoreLog == nil {
		v.Stats.RestoreLog = []startLogLine{}
	}
	if t, ok := hostStarted(host); ok {
		v.Stats.HostStarted = t.Format(time.RFC3339)
		v.Stats.UptimeSec = int64(now.Sub(t) / time.Second)
	}
	if st := systemExitState(); st.OK {
		v.Stats.Procs, v.Stats.Consoles = st.Procs, st.Consoles
	}
	if h.restore != nil {
		v.Stats.Restoring = h.restore.busy()
	}
	return v
}

// chooseSpecs: os terminais escolhidos (ids antigos) entre os que faltam na lista.
func chooseSpecs(l startList, have []paneSpec, panes []int) []paneSpec {
	want := map[int]bool{}
	for _, p := range panes {
		want[p] = true
	}
	var out []paneSpec
	for _, s := range missingSpecs(l.file.Specs, have) {
		if want[s.PaneID] {
			out = append(out, s)
		}
	}
	return out
}

var errStartBusy = errors.New("já há uma restauração em andamento")

func (s *server) serveStart(w http.ResponseWriter, r *http.Request) {
	h := s.hub
	switch r.URL.Path {
	case "/api/start":
		if r.Method != http.MethodGet {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, h.startView(time.Now()))
	case "/api/start/recreate":
		if r.Method != http.MethodPost {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		if h.readOnly {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
			return
		}
		var req struct {
			List  string `json:"list"`
			Panes []int  `json:"panes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.List == "" || len(req.Panes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
			return
		}
		if h.restore == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "a restauração não está disponível"})
			return
		}
		have := h.haveSpecs()
		var chosen []paneSpec
		host := ""
		for _, l := range startLists(listSources(dataDir()), have) {
			if l.ID == req.List {
				chosen, host = chooseSpecs(l, have, req.Panes), l.Host
				break
			}
		}
		if len(chosen) == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "nenhum desses terminais falta no host"})
			return
		}
		if !h.restore.recreateChosen(host, chosen) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": errStartBusy.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": len(chosen)})
	case "/api/start/tabs-done":
		// a página montou (ou não) as abas pedidas pelo comando `restaurar abas` (restore_ctl.go)
		if r.Method != http.MethodPost {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		var a ctlTabAck
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&a); err != nil || a.Req <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": ctlTabsDone(a)})
	default:
		http.NotFound(w, r)
	}
}
