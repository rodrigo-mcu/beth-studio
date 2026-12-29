package main

// session_delete.go — "Buscar nas sessões": a sessão de cada resultado está ativa? E apagar a
// conversa de uma que não está.
//
// Apagar é mover: o .jsonl e a pasta de mesmo nome (subagentes, resultados de ferramentas)
// vão para <perfil>/bethstudio-lixeira/<sessão>_<hora>/, no mesmo disco, e voltam com
// "Desfazer". O que está lá há mais de 30 dias sai na próxima vez que algo for apagado.
//
// Só se apaga o que com certeza não está em uso: os processos são lidos de novo no pedido, e
// sem essa leitura nada é apagado. A página manda só a sessão e o terminal, nunca um caminho.
// Memória, instruções e estado salvo não são tocados, e nenhum terminal é fechado.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessStActive     = "ativa"
	sessStHibernated = "hibernada"
	sessStIdle       = "parada"    // terminal aberto, sem o Claude desta sessão
	sessStClosed     = "encerrada" // o Claude saiu ou o terminal fechou

	sessTrashName = "bethstudio-lixeira"
	sessTrashKeep = 30 * 24 * time.Hour
	sessTrashInfo = "origem.json"
	// conversa gravada há menos que isto: pode haver um Claude que a leitura não viu
	sessDeleteQuiet = time.Minute
)

var sessTrashEntryRe = regexp.MustCompile(`^[0-9A-Za-z-]{8,64}_([0-9]{9,12})$`)

// sessClaude: um Claude vivo. session vazia = não deu para saber qual sessão é.
type sessClaude struct {
	session, cwd, cmd string
	pane              int
	hasPane           bool
}

func sessClaudes(win []apNode, linux map[string][]apNode) []sessClaude {
	var out []sessClaude
	add := func(nodes []apNode) {
		for _, n := range nodes {
			if agentOfNode(n) != "claude" {
				continue
			}
			c := sessClaude{session: n.Session, cwd: n.Cwd, cmd: n.Cmd, pane: n.Pane, hasPane: n.HasPane}
			if n.Live != nil {
				c.session = n.Live.SessionID
			}
			out = append(out, c)
		}
	}
	add(win)
	for _, nodes := range linux {
		add(nodes)
	}
	return out
}

// sessInUse: algum Claude vivo está nesta sessão? Um Claude de sessão desconhecida, no mesmo
// terminal ou na mesma pasta, conta como sim.
func sessInUse(live []sessClaude, rec agentRecord) bool {
	for _, c := range live {
		if c.session == rec.SessionID || strings.Contains(c.cmd, rec.SessionID) {
			return true
		}
		if c.session == "" && ((c.hasPane && c.pane == rec.Pane) || sameCwd(c.cwd, rec.Cwd)) {
			return true
		}
	}
	return false
}

// sessState: o estado de uma sessão com a leitura de processos `live`.
func sessState(d sessSearchDeps, live []sessClaude, rec agentRecord, open bool) string {
	switch {
	case sessInUse(live, rec):
		return sessStActive
	case d.hibernated != nil && d.hibernated(rec.Pane, rec.SessionID):
		return sessStHibernated
	case open:
		return sessStIdle
	}
	return sessStClosed
}

// sessDeletable: o .jsonl está no lugar normal (<perfil>/projects/<pasta>/<sessão>.jsonl)?
// Cópias guardadas em outras pastas não são apagadas por aqui.
func sessDeletable(jsonl, sid string) bool {
	return jsonl != "" && agentSessionIDRe.MatchString(sid) && filepath.Base(jsonl) == sid+".jsonl" &&
		filepath.Base(filepath.Dir(filepath.Dir(jsonl))) == "projects"
}

type sessTrashed struct {
	From   string      `json:"from"` // a pasta projects/<pasta> de onde saiu
	Record agentRecord `json:"record"`
	dir    string
}

// sessTrash guarda o que foi apagado neste Studio aberto, para o "Desfazer".
type sessTrash struct {
	mu sync.Mutex
	m  map[string]sessTrashed
}

var sessionTrash sessTrash

// apagar move a conversa para a lixeira e devolve o código do "Desfazer".
func (t *sessTrash) apagar(d sessSearchDeps, sid string, pane int) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var rec agentRecord
	found := false
	recs := d.records()
	for _, r := range recs {
		if r.SessionID == sid && r.Pane == pane && pane >= 0 && agentSessionIDRe.MatchString(sid) {
			rec, found = r, true
		}
	}
	if !found {
		return "", &sessErr{"esta sessão mudou de terminal ou já foi apagada: busque de novo"}
	}
	if d.claudes == nil {
		return "", &sessErr{"apagar sessão só funciona no Windows"}
	}
	live, err := d.claudes()
	if err != nil {
		return "", &sessErr{"não deu para confirmar que a sessão está parada; nada foi apagado (" + err.Error() + ")"}
	}
	for _, r := range recs { // a mesma sessão pode estar em outro terminal
		if r.SessionID != sid {
			continue
		}
		switch sessState(d, live, r, true) {
		case sessStActive:
			return "", &sessErr{"a sessão está ativa: saia do Claude nela antes de apagar"}
		case sessStHibernated:
			return "", &sessErr{"a sessão está hibernada e volta ao abrir o terminal: acorde-a e saia do Claude antes de apagar"}
		}
	}
	jsonl, _ := chatResolvePath(rec, d.paths)
	if !sessDeletable(jsonl, sid) {
		return "", &sessErr{"a conversa desta sessão não está na pasta do Claude"}
	}
	st, err := os.Lstat(jsonl)
	if err != nil || !st.Mode().IsRegular() {
		return "", &sessErr{"não consegui abrir a conversa desta sessão"}
	}
	now := d.now()
	if now.Sub(st.ModTime()) < sessDeleteQuiet {
		return "", &sessErr{"a conversa foi gravada há menos de um minuto: espere um pouco e tente de novo"}
	}

	proj := filepath.Dir(jsonl)
	trash := filepath.Join(filepath.Dir(filepath.Dir(proj)), sessTrashName)
	item := sessTrashed{From: proj, Record: rec, dir: filepath.Join(trash, fmt.Sprintf("%s_%d", sid, now.Unix()))}
	if err := os.MkdirAll(trash, 0o700); err != nil {
		return "", &sessErr{"não consegui criar a lixeira: " + err.Error()}
	}
	if err := os.Mkdir(item.dir, 0o700); err != nil {
		return "", &sessErr{"não consegui criar a lixeira: " + err.Error()}
	}
	info, _ := json.MarshalIndent(item, "", "  ")
	if err = os.WriteFile(filepath.Join(item.dir, sessTrashInfo), info, 0o600); err == nil {
		err = sessMove(proj, item.dir, sid)
	}
	if err != nil {
		_ = os.Remove(filepath.Join(item.dir, sessTrashInfo))
		_ = os.Remove(item.dir) // só sai se estiver vazia
		return "", &sessErr{"não consegui apagar; a conversa continua no lugar: " + err.Error()}
	}
	sessDropRecord(d, rec)
	sessPurgeTrash(trash, now)
	id := randomToken()[:16]
	if t.m == nil {
		t.m = map[string]sessTrashed{}
	}
	t.m[id] = item
	return id, nil
}

func (t *sessTrash) desfazer(d sessSearchDeps, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	item, ok := t.m[id]
	if !ok {
		return &sessErr{"não há mais o que desfazer aqui; a conversa fica 30 dias na pasta " + sessTrashName + " do perfil do Claude"}
	}
	if err := sessMove(item.dir, item.From, item.Record.SessionID); err != nil {
		return &sessErr{"não consegui devolver a conversa: " + err.Error()}
	}
	delete(t.m, id)
	_ = os.Remove(filepath.Join(item.dir, sessTrashInfo))
	_ = os.Remove(item.dir)
	if d.recordsDir != "" {
		f := agentRecordFile(d.recordsDir, item.Record.Host, item.Record.Pane)
		if _, err := os.Stat(f); os.IsNotExist(err) { // o terminal pode já ter outra sessão
			if b, err := json.Marshal(item.Record); err == nil {
				_ = writeAtomic(f, b)
			}
		}
		sessForgetRecords()
	}
	return nil
}

// sessMove leva o .jsonl e a pasta da sessão de from para to. Nunca escreve por cima; se a
// segunda parte falha, a primeira volta.
func sessMove(from, to, sid string) error {
	names := []string{sid, sid + ".jsonl"}
	for _, n := range names {
		if _, err := os.Lstat(filepath.Join(to, n)); err == nil {
			return fmt.Errorf("já existe %s no destino", n)
		}
	}
	moved := false
	if _, err := os.Lstat(filepath.Join(from, sid)); err == nil {
		if err := os.Rename(filepath.Join(from, sid), filepath.Join(to, sid)); err != nil {
			return err
		}
		moved = true
	}
	if err := os.Rename(filepath.Join(from, names[1]), filepath.Join(to, names[1])); err != nil {
		if moved {
			_ = os.Rename(filepath.Join(to, sid), filepath.Join(from, sid))
		}
		return err
	}
	return nil
}

// sessDropRecord tira o registro terminal -> sessão, para o Studio não oferecer retomá-la.
func sessDropRecord(d sessSearchDeps, rec agentRecord) {
	if d.recordsDir == "" {
		return
	}
	f := agentRecordFile(d.recordsDir, rec.Host, rec.Pane)
	var cur agentRecord
	if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &cur) == nil && cur.SessionID == rec.SessionID {
		_ = os.Remove(f)
	}
	sessForgetRecords()
}

func sessForgetRecords() {
	agentRecCache.mu.Lock()
	agentRecCache.recs = nil
	agentRecCache.mu.Unlock()
}

// sessPurgeTrash apaga de vez o que está na lixeira há mais de 30 dias. Só mexe no que tem o
// nome e o origem.json que este arquivo grava.
func sessPurgeTrash(trash string, now time.Time) {
	list, _ := os.ReadDir(trash)
	for _, e := range list {
		m := sessTrashEntryRe.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() {
			continue
		}
		at, _ := strconv.ParseInt(m[1], 10, 64)
		dir := filepath.Join(trash, e.Name())
		if _, err := os.Stat(filepath.Join(dir, sessTrashInfo)); err == nil && now.Sub(time.Unix(at, 0)) > sessTrashKeep {
			_ = os.RemoveAll(dir)
		}
	}
}
