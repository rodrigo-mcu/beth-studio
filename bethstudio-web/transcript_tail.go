package main

// transcript_tail.go — leitor incremental do transcrito do Claude (chat nativo, fase 1).
//
// Nunca lê o arquivo inteiro (há .jsonl de 1,4 GB): começa pela cauda, segue por
// deslocamento, corta no último \n (linha parcial espera o próximo ciclo) e relê a
// cauda se o arquivo encolheu ou foi trocado. O arquivo é aberto só durante a leitura
// (o agente continua escrevendo; no WSL, pelo 9P, não segura nada aberto).

import (
	"bytes"
	"encoding/json"
	"hash/fnv"
	"io"
	"os"
	"time"
)

const (
	tailBlock      = 1 << 20  // bloco de leitura para trás
	tailMaxBlocks  = 4        // quantos blocos a partida lê até achar mensagens
	tailWantItems  = 120      // mensagens que a partida quer mostrar
	tailForwardMax = 8 << 20  // leitura por ciclo ao seguir
	tailReloadGap  = 16 << 20 // cresceu mais que isto entre dois ciclos: relê a cauda
	tailMaxRecs    = 6000     // registros guardados (o resto sai pelo início)
)

type claudeTail struct {
	path    string
	recs    []claudeRec
	head    int64 // início da linha mais antiga guardada
	off     int64 // fim da última linha completa lida
	started bool
	lastMod time.Time

	// contagens (nunca conteúdo)
	lines, skipped int
	readBytes      int64

	epoch int64 // muda quando a conversa é relida do zero
	rev   int64
	prev  map[string]itemMark // id -> impressão e revisão do item (para saber o que mudou)
	items []chatItem
	phase string
	usage *chatCtxUsage
	opts  chatBuildOpts

	queue   []chatQueued // na fila do Claude (transcript_queue.go)
	compact string

	codex bool // o arquivo é um rollout do Codex (transcript_codex.go)
}

func (t *claudeTail) decode(line []byte, seq int64) (claudeRec, decodeStatus) {
	if t.codex {
		return decodeCodexLine(line, seq)
	}
	return decodeClaudeLine(line, seq)
}

func (t *claudeTail) build() ([]chatItem, string) {
	if t.codex {
		return codexBuild(t.recs, t.opts)
	}
	return chatBuild(t.recs, t.opts)
}

func newClaudeTail(path string, o chatBuildOpts) *claudeTail {
	return &claudeTail{path: path, opts: o, epoch: 1}
}

// refresh lê o que há de novo. changed: os itens mudaram. reloaded: foi relido do zero
// (a janela deve trocar a lista inteira).
func (t *claudeTail) refresh() (changed, reloaded bool, err error) {
	f, err := os.Open(t.path)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false, false, err
	}
	size := st.Size()
	switch {
	case !t.started:
		err = t.load(f, size)
		reloaded = true
	case size < t.off || st.ModTime().Before(t.lastMod) || size-t.off > tailReloadGap:
		t.reset()
		err = t.load(f, size)
		reloaded = true
	case size == t.off:
		t.lastMod = st.ModTime()
		return false, false, nil
	default:
		err = t.forward(f, size)
	}
	if err != nil {
		return false, reloaded, err
	}
	t.lastMod = st.ModTime()
	return t.rebuild(reloaded), reloaded, nil
}

func (t *claudeTail) reset() {
	t.recs, t.head, t.off, t.started = nil, 0, 0, false
	t.epoch++
	t.prev = nil
}

// load: a partida. Lê blocos do fim até ter mensagens suficientes.
func (t *claudeTail) load(f *os.File, size int64) error {
	t.started = true
	s := tailMax(0, size-tailBlock)
	data, err := readRange(f, s, size)
	if err != nil {
		return err
	}
	nl := bytes.LastIndexByte(data, '\n')
	if nl < 0 {
		if s == 0 {
			t.off, t.head = 0, 0 // só uma linha parcial por enquanto
			return nil
		}
		t.off, t.head = size, size // linha enorme sem fim na cauda: segue dali
		t.skipped++
		return nil
	}
	end := s + int64(nl) + 1
	t.off, t.head = end, end
	t.prepend(data[:nl+1], s, end)
	for tries := 1; tries < tailMaxBlocks && t.head > 0; tries++ {
		if items, _ := t.build(); len(items) >= tailWantItems {
			break
		}
		s2 := tailMax(0, t.head-tailBlock)
		d, err := readRange(f, s2, t.head)
		if err != nil {
			return err
		}
		t.prepend(d, s2, t.head)
	}
	return nil
}

// older: lê mais um bloco para trás (rolar para cima). Devolve false quando já está no início.
func (t *claudeTail) older() (bool, error) {
	if t.head <= 0 {
		return false, nil
	}
	f, err := os.Open(t.path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	s := tailMax(0, t.head-tailBlock)
	data, err := readRange(f, s, t.head)
	if err != nil {
		return false, err
	}
	t.prepend(data, s, t.head)
	return t.rebuild(false), nil
}

// prepend: decodifica data = bytes [s,end) (end é início de linha) e põe os registros antes dos atuais.
// A primeira linha, se s>0, pode estar cortada: fica para o bloco anterior (head só recua até ela).
func (t *claudeTail) prepend(data []byte, s, end int64) int {
	if len(data) == 0 {
		t.head = tailMin(t.head, end)
		return 0
	}
	base := s
	if s > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			// o bloco é um pedaço de uma linha só (maior que o bloco): pula
			t.skipped++
			t.head = s
			return 0
		}
		data = data[i+1:]
		base = s + int64(i) + 1
	}
	recs := t.decodeLines(data, base)
	t.recs = append(recs, t.recs...)
	t.head = base
	return len(recs)
}

func (t *claudeTail) decodeLines(data []byte, base int64) []claudeRec {
	var out []claudeRec
	pos := 0
	for pos < len(data) {
		nl := bytes.IndexByte(data[pos:], '\n')
		var line []byte
		next := len(data)
		if nl < 0 {
			line = data[pos:]
		} else {
			line = data[pos : pos+nl]
			next = pos + nl + 1
		}
		if len(bytes.TrimSpace(line)) > 0 {
			t.lines++
			rec, st := t.decode(line, base+int64(pos))
			switch st {
			case decOK:
				out = append(out, rec)
			case decBad, decTooBig:
				t.skipped++
			}
		}
		pos = next
	}
	t.readBytes += int64(len(data))
	return out
}

// forward: segue de t.off até o fim, só linhas completas.
func (t *claudeTail) forward(f *os.File, size int64) error {
	end := tailMin(size, t.off+tailForwardMax)
	data, err := readRange(f, t.off, end)
	if err != nil {
		return err
	}
	nl := bytes.LastIndexByte(data, '\n')
	if nl < 0 {
		if int64(len(data)) > chatMaxLine {
			t.skipped++
			t.off = end // linha enorme sem fim: pula
		}
		return nil // linha parcial: espera o próximo ciclo
	}
	data = data[:nl+1]
	recs := t.decodeLines(data, t.off)
	t.off += int64(len(data))
	t.recs = append(t.recs, recs...)
	if len(t.recs) > tailMaxRecs {
		drop := len(t.recs) - tailMaxRecs*3/4
		t.head = t.recs[drop].Seq
		t.recs = append([]claudeRec(nil), t.recs[drop:]...)
	}
	return nil
}

type itemMark struct {
	hash uint64
	rev  int64
}

func itemPrint(it *chatItem) uint64 {
	c := *it
	c.Rev = 0
	b, _ := json.Marshal(&c)
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

// rebuild refaz os itens e marca a revisão dos que mudaram. Devolve true se algo mudou.
func (t *claudeTail) rebuild(force bool) bool {
	items, phase := t.build()
	changed := t.mark(items, phase, force)
	if t.codex {
		t.usage = codexUsage(t.recs)
		return changed
	}
	t.usage = chatLastUsage(t.recs)
	t.queue, t.compact = chatQueue(t.recs)
	return changed
}

// mark troca os itens e marca a revisão dos que mudaram.
func (t *claudeTail) mark(items []chatItem, phase string, force bool) bool {
	next := make(map[string]itemMark, len(items))
	changed := force || phase != t.phase || t.prev == nil
	var newRev int64
	for i := range items {
		h := itemPrint(&items[i])
		old, ok := t.prev[items[i].ID]
		if !ok || old.hash != h {
			if newRev == 0 {
				t.rev++
				newRev = t.rev
			}
			items[i].Rev = newRev
			changed = true
		} else {
			items[i].Rev = old.rev
		}
		next[items[i].ID] = itemMark{h, items[i].Rev}
	}
	for id := range t.prev {
		if _, ok := next[id]; !ok {
			changed = true // item saiu (galho): a janela precisa da lista inteira
			t.epoch++
			break
		}
	}
	if changed && newRev == 0 {
		t.rev++
	}
	t.prev, t.items, t.phase = next, items, phase
	return changed
}

func (t *claudeTail) hasOlder() bool { return t.head > 0 }

func readRange(f *os.File, s, e int64) ([]byte, error) {
	if e <= s {
		return nil, nil
	}
	buf := make([]byte, e-s)
	n, err := f.ReadAt(buf, s)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf[:n], nil
}

func tailMax(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
func tailMin(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
