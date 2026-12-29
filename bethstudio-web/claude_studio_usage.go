package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Uso do Claude Studio por provedor: requisições e tokens, lidos das conversas que o próprio
// Claude Code grava no perfil (message.usage de cada resposta). Nada sai do computador, e o
// provedor não é consultado. Não entram: respostas com erro, os testes do Studio e conversas
// já apagadas (o Claude Code apaga as antigas, por padrão com 30 dias).

const cstUsageDays = 30

type cstTokens struct {
	Requests   int64 `json:"requests"`
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

func (t *cstTokens) add(r cstUseRec) {
	t.Requests++
	t.Input += r.in
	t.Output += r.out
	t.CacheRead += r.read
	t.CacheWrite += r.write
}

type cstUsage struct {
	Today cstTokens `json:"today"`
	Total cstTokens `json:"total"` // os últimos cstUsageDays dias
	// Ritmo, em requisições: a última hora e o último minuto corridos, e os maiores do período
	// (hora e minuto do relógio).
	LastHour   int64   `json:"last_hour"`
	LastMinute int64   `json:"last_minute"`
	PeakHour   cstPeak `json:"peak_hour"`
	PeakMinute cstPeak `json:"peak_minute"`

	minutes map[int64]int64 // início do minuto -> requisições
}

type cstPeak struct {
	Requests int64 `json:"requests"`
	At       int64 `json:"at"` // início da hora ou do minuto
}

func (u *cstUsage) add(r cstUseRec, now, today int64) {
	u.Total.add(r)
	if r.at >= today {
		u.Today.add(r)
	}
	if ago := now - r.at; ago < 3600 {
		u.LastHour++
		if ago < 60 {
			u.LastMinute++
		}
	}
	if u.minutes == nil {
		u.minutes = map[int64]int64{}
	}
	u.minutes[r.at-r.at%60]++
}

// peaks: no empate, vale o mais recente.
func (u *cstUsage) peaks(loc *time.Location) {
	top := func(m map[int64]int64) (p cstPeak) {
		for at, n := range m {
			if n > p.Requests || n == p.Requests && at > p.At {
				p = cstPeak{Requests: n, At: at}
			}
		}
		return p
	}
	hours := map[int64]int64{}
	for at, n := range u.minutes {
		hours[at-int64(time.Unix(at, 0).In(loc).Minute())*60] += n
	}
	u.PeakMinute, u.PeakHour = top(u.minutes), top(hours)
	u.minutes = nil
}

type cstUsageView struct {
	Days      int                  `json:"days"`
	Providers map[string]*cstUsage `json:"providers"`
	// Other: respostas de um modelo que não é de nenhum provedor do cadastro.
	Other cstUsage `json:"other"`
	// Missing: lados que não deu para ler agora (WSL desligado, por exemplo).
	Missing []string `json:"missing"`
}

// cstUseMark: a partir de At, este lado passou a usar este provedor.
type cstUseMark struct {
	Side     string `json:"side"`
	Provider string `json:"provider"`
	At       int64  `json:"at"`
}

const cstMaxMarks = 300

func cstNoteUse(side, provider string) {
	if provider == "" {
		return
	}
	_ = cst.change(func(d *cstStoreData) error {
		d.Uses = append(d.Uses, cstUseMark{Side: side, Provider: provider, At: time.Now().Unix()})
		if n := len(d.Uses) - cstMaxMarks; n > 0 {
			d.Uses = d.Uses[n:]
		}
		return nil
	})
}

type cstUseRec struct {
	at                   int64
	model                string
	in, out, read, write int64
}

// cstUseFile: o que já foi lido de um arquivo; ele só cresce, então a próxima leitura continua
// de onde parou.
type cstUseFile struct {
	size, off int64
	mod       time.Time
	recs      map[string]cstUseRec // message.id + requestId
}

var cstUseCache = struct {
	sync.Mutex
	files map[string]*cstUseFile
}{files: map[string]*cstUseFile{}}

// cstUseLine lê o uso de uma linha da conversa; key "" = não é uma resposta do modelo.
func cstUseLine(b []byte) (key string, r cstUseRec) {
	if !bytes.Contains(b, []byte(`"usage"`)) || !bytes.Contains(b, []byte(`"assistant"`)) {
		return "", r
	}
	var l struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		RequestID string `json:"requestId"`
		Message   struct {
			ID    string `json:"id"`
			Model string `json:"model"`
			Usage *struct {
				In    int64 `json:"input_tokens"`
				Out   int64 `json:"output_tokens"`
				Read  int64 `json:"cache_read_input_tokens"`
				Write int64 `json:"cache_creation_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil || l.Type != "assistant" || l.Message.Usage == nil || l.Message.ID+l.RequestID == "" {
		return "", r
	}
	at, err := time.Parse(time.RFC3339, l.Timestamp)
	if err != nil || l.Message.Model == "" || l.Message.Model == "<synthetic>" { // aviso do próprio Claude Code
		return "", r
	}
	u := l.Message.Usage
	return l.Message.ID + "|" + l.RequestID, cstUseRec{at: at.Unix(), model: l.Message.Model, in: u.In, out: u.Out, read: u.Read, write: u.Write}
}

// cstUseMerge: a mesma resposta aparece em várias linhas (uma por bloco) e em conversas
// copiadas; as primeiras linhas podem ter a contagem ainda incompleta.
func cstUseMerge(m map[string]cstUseRec, k string, r cstUseRec) {
	if o, ok := m[k]; ok {
		r.at = min(o.at, r.at)
		r.in, r.out, r.read, r.write = max(o.in, r.in), max(o.out, r.out), max(o.read, r.read), max(o.write, r.write)
	}
	m[k] = r
}

// update lê o que chegou desde a última vez. Uma linha sem o fim fica para a próxima.
func (f *cstUseFile) update(ctx context.Context, path string, st fs.FileInfo) error {
	if f.recs != nil && st.Size() == f.size && st.ModTime().Equal(f.mod) {
		return nil
	}
	if f.recs == nil || st.Size() < f.off {
		f.off, f.recs = 0, map[string]cstUseRec{}
	}
	h, err := os.Open(path)
	if err != nil {
		return err
	}
	defer h.Close()
	if _, err := h.Seek(f.off, io.SeekStart); err != nil {
		return err
	}
	br := bufio.NewReaderSize(h, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := br.ReadBytes('\n')
		if err != nil {
			if err != io.EOF {
				return err
			}
			break
		}
		f.off += int64(len(line))
		if k, r := cstUseLine(line); k != "" {
			cstUseMerge(f.recs, k, r)
		}
	}
	f.size, f.mod = st.Size(), st.ModTime()
	return nil
}

// cstSideUsage: as respostas gravadas no perfil de um lado, sem repetir.
func cstSideUsage(ctx context.Context, s cstSide) (map[string]cstUseRec, error) {
	p, ok := s.fs.(interface{ path(string) string })
	if !ok {
		return nil, errors.New("perfil sem pasta")
	}
	root := p.path(s.Profile + "/projects")
	out := map[string]cstUseRec{}
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return out, nil // perfil ainda sem conversas
		}
		return nil, err
	}
	type item struct {
		path string
		st   fs.FileInfo
		f    *cstUseFile
		err  error
	}
	var items []*item
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path != root { // apagada no meio
				return nil
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		st, err := e.Info()
		if err != nil {
			return nil
		}
		f := cstUseCache.files[path]
		if f == nil {
			f = &cstUseFile{}
			cstUseCache.files[path] = f
		}
		seen[path] = true
		items = append(items, &item{path: path, st: st, f: f})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for path := range cstUseCache.files { // conversas que já não existem
		if strings.HasPrefix(path, root) && !seen[path] {
			delete(cstUseCache.files, path)
		}
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			it.err = it.f.update(ctx, it.path, it.st)
		}()
	}
	wg.Wait()
	for _, it := range items {
		if it.err != nil && !os.IsNotExist(it.err) {
			return nil, it.err
		}
		for k, r := range it.f.recs {
			cstUseMerge(out, k, r)
		}
	}
	return out, nil
}

func cstBaseModel(m string) string { return strings.ToLower(m[strings.LastIndex(m, "/")+1:]) }

// cstUsageOwner: de qual provedor é uma resposta. A conversa guarda só o nome do modelo, então
// vale o provedor que tem esse modelo; se mais de um tem (ou nenhum), vale o que estava em uso
// naquele lado, segundo as trocas anotadas. "" = não dá para dizer.
func cstUsageOwner(d cstStoreData, side, model string, at int64) string {
	inUse := ""
	for _, u := range d.Uses {
		if u.Side == side && u.At <= at {
			inUse = u.Provider
		}
	}
	own := func(p cstProvider) []string { return p.names() }
	listed := func(p cstProvider) []string {
		if c := cstCatalogOf(p); c != nil {
			return append(c.names(), c.Suggestions...)
		}
		return nil
	}
	exact := func(a string) bool { return strings.EqualFold(a, model) }
	base := func(a string) bool { return cstBaseModel(a) == cstBaseModel(model) }
	for _, try := range []struct {
		names func(cstProvider) []string
		same  func(string) bool
	}{{own, exact}, {listed, exact}, {own, base}, {listed, base}} {
		var ids []string
		for _, p := range d.Providers {
			for _, n := range try.names(p) {
				if try.same(n) {
					ids = append(ids, p.ID)
					break
				}
			}
		}
		if len(ids) == 1 || len(ids) > 1 && containsStr(ids, inUse) {
			if len(ids) > 1 {
				return inUse
			}
			return ids[0]
		}
		if len(ids) > 1 {
			return ""
		}
	}
	if d.find(inUse) == nil { // provedor já removido
		return ""
	}
	return inUse
}

func cstUsageNow(ctx context.Context, now time.Time) (cstUsageView, error) {
	v := cstUsageView{Days: cstUsageDays, Providers: map[string]*cstUsage{}, Missing: []string{}}
	d, err := cst.load()
	if err != nil {
		return v, err
	}
	for _, p := range d.Providers {
		v.Providers[p.ID] = &cstUsage{}
	}
	y, m, day := now.Date()
	today := time.Date(y, m, day, 0, 0, 0, 0, now.Location())
	from := today.AddDate(0, 0, 1-cstUsageDays).Unix()
	cstUseCache.Lock()
	defer cstUseCache.Unlock()
	for _, s := range cstSides(ctx) {
		if !s.Running || s.Err != "" {
			v.Missing = append(v.Missing, s.Label)
			continue
		}
		if !s.Exists {
			continue
		}
		recs, err := cstSideUsage(ctx, s)
		if err != nil {
			v.Missing = append(v.Missing, s.Label)
			continue
		}
		for _, r := range recs {
			if r.at < from {
				continue
			}
			u := v.Providers[cstUsageOwner(d, s.ID, r.model, r.at)]
			if u == nil {
				u = &v.Other
			}
			u.add(r, now.Unix(), today.Unix())
		}
	}
	for _, u := range v.Providers {
		u.peaks(now.Location())
	}
	v.Other.peaks(now.Location())
	return v, nil
}
