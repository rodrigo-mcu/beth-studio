package main

// opencode_db.go — chat do agente: lê uma conversa do OpenCode no banco dele
// (SQLite, ~/.local/share/opencode/opencode.db). Só leitura, sempre.
//
// Este arquivo entra em dois programas: no Studio (banco do Windows) e no programa
// Linux da ponte (`opencode-leitor`, banco do WSL). Um banco SQLite em WAL aberto por
// \\wsl.localhost não é confiável: as travas e a memória partilhada (-shm) não
// atravessam o 9P. Por isso, no WSL, quem abre o banco é um processo de dentro da
// distro, e o Studio só recebe a resposta. Por ser compilado também sozinho, este
// arquivo não usa nada do resto do pacote.
//
// Dois formatos: o 1.x (tabelas message e part) e o 2.x (session_v2, session_message e
// session_part, com o conteúdo dentro da mensagem nas mais antigas). Um banco migrado
// tem os dois; vale o que foi escrito por último para a sessão.
//
// Conteúdo de conversa nunca vai para log nem para a saída de erro.

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const ocReaderFlag = "opencode-leitor"

const (
	ocMaxLimit  = 2000
	ocMaxText   = 64 << 10
	ocMaxResult = 8 << 10
	ocMaxField  = 4 << 10 // cada texto dentro da entrada de uma ferramenta
)

var ocSessionRe = regexp.MustCompile(`^ses_[A-Za-z0-9]{8,64}$`)

type ocReq struct {
	Op string `json:"op"` // find | read
	// find: a sessão que a tela mostra
	Title string `json:"title,omitempty"` // o título do terminal ("OC | ..." ou "OpenCode")
	Dir   string `json:"dir,omitempty"`
	Arg   string `json:"arg,omitempty"` // o id da linha de comando (-s)
	// read
	Session string `json:"session,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Since   int64  `json:"since,omitempty"` // só o conteúdo das mensagens mexidas desde então
	Stamp   string `json:"stamp,omitempty"` // o último carimbo do banco: igual = nada mudou
}

type ocPart struct {
	Kind   string          `json:"k"` // text | reasoning | tool | image
	Text   string          `json:"t,omitempty"`
	Tool   string          `json:"n,omitempty"`
	Input  json.RawMessage `json:"i,omitempty"`
	Status string          `json:"s,omitempty"` // running | completed | error
	Big    bool            `json:"b,omitempty"`
}

type ocMsg struct {
	ID     string   `json:"id"`
	Seq    int64    `json:"q"`
	Kind   string   `json:"k"` // user | assistant | compaction | idle
	TS     int64    `json:"ts"`
	Model  string   `json:"m,omitempty"`
	Tokens int64    `json:"tk,omitempty"`
	Output int64    `json:"to,omitempty"`
	Done   bool     `json:"d,omitempty"` // a mensagem terminou de ser escrita
	Finish string   `json:"f,omitempty"`
	Err    string   `json:"e,omitempty"`
	Parts  []ocPart `json:"p,omitempty"`
}

type ocQueued struct {
	ID   string `json:"id"`
	Text string `json:"t"`
	TS   int64  `json:"ts"`
}

type ocResp struct {
	Err string `json:"err,omitempty"` // sem_banco | leitura
	// find
	Found string `json:"found,omitempty"`
	Many  bool   `json:"many,omitempty"` // mais de uma sessão serve: não dá para saber
	// read
	Missing bool       `json:"missing,omitempty"`
	Same    bool       `json:"same,omitempty"`
	Stamp   string     `json:"stamp,omitempty"`
	Order   []string   `json:"order,omitempty"` // as mensagens da janela, na ordem
	Msgs    []ocMsg    `json:"msgs,omitempty"`  // só as mexidas desde Since
	Since   int64      `json:"since,omitempty"`
	More    bool       `json:"more,omitempty"`
	Busy    *bool      `json:"busy,omitempty"` // só o formato 2.x diz
	Queue   []ocQueued `json:"queue,omitempty"`
}

// ocDefaultDB: o banco do usuário deste sistema.
func ocDefaultDB(home string) string {
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

// ocStamp muda quando alguém escreve no banco (o WAL recebe toda escrita).
func ocStamp(path string) string {
	one := func(p string) string {
		st, err := os.Stat(p)
		if err != nil {
			return "-"
		}
		return strconv.FormatInt(st.Size(), 36) + "." + strconv.FormatInt(st.ModTime().UnixNano(), 36)
	}
	return one(path) + "/" + one(path+"-wal")
}

// ocOpen abre só para leitura. Sem -wal não há escrita pendente nem quem escreva: abre como
// imutável, e o SQLite nem cria os arquivos de apoio ao lado do banco do usuário.
func ocOpen(path string) (*sql.DB, error) {
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return nil, os.ErrNotExist
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	q := "mode=ro&_pragma=busy_timeout(1500)&_pragma=query_only(1)"
	if _, err := os.Stat(path + "-wal"); os.IsNotExist(err) {
		q = "immutable=1&" + q
	}
	db, err := sql.Open("sqlite", "file://"+(&url.URL{Path: p}).EscapedPath()+"?"+q)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

type ocQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func ocColumns(q ocQuerier, table string) map[string]bool {
	out := map[string]bool{}
	rows, err := q.Query("select name from pragma_table_info(?)", table)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			out[n] = true
		}
	}
	return out
}

// ocQuery responde um pedido com o banco em path.
func ocQuery(path string, req ocReq) ocResp {
	stamp := ""
	if req.Op == "read" {
		stamp = ocStamp(path) // antes de ler: o que entrar durante a leitura aparece na próxima
		if req.Stamp != "" && req.Stamp == stamp {
			return ocResp{Same: true, Stamp: stamp}
		}
	}
	db, err := ocOpen(path)
	if err != nil {
		return ocResp{Err: "sem_banco"}
	}
	defer db.Close()
	tx, err := db.Begin() // um retrato só para todas as consultas
	if err != nil {
		return ocResp{Err: "leitura"}
	}
	defer tx.Rollback()
	var r ocResp
	switch req.Op {
	case "find":
		r, err = ocFind(tx, req)
	case "read":
		r, err = ocRead(tx, req)
		r.Stamp = stamp
	default:
		err = errors.New("pedido desconhecido")
	}
	if err != nil {
		return ocResp{Err: "leitura"}
	}
	return r
}

// ---- qual sessão a tela mostra ----------------------------------------------------------

type ocSession struct{ ID, Title, Dir string }

// ocShownTitle: o título como o OpenCode o põe no terminal (mais de 40 = 37 e reticências,
// contando como o JavaScript).
func ocShownTitle(t, dots string) string {
	u := utf16.Encode([]rune(t))
	if len(u) <= 40 {
		return t
	}
	return string(utf16.Decode(u[:37])) + dots
}

var ocDefaultTitleRe = regexp.MustCompile(`^(?:New session|Child session) - \d{4}-\d\d-\d\dT`)

func ocUntitled(t string) bool { return strings.TrimSpace(t) == "" || ocDefaultTitleRe.MatchString(t) }

// ocTitleOf: o que vem depois de "OC | " no título do terminal; home = a tela inicial, ou uma
// conversa ainda sem título (o OpenCode mostra "OpenCode" nos dois casos).
func ocTitleOf(term string) (title string, home, ok bool) {
	term = strings.TrimSpace(term)
	if term == "OpenCode" {
		return "", true, true
	}
	if t, has := strings.CutPrefix(term, "OC | "); has && strings.TrimSpace(t) != "" {
		return strings.TrimSpace(t), false, true
	}
	return "", false, false
}

func ocSameDir(a, b string) bool {
	n := func(s string) string {
		s = strings.TrimRight(strings.ReplaceAll(s, `\`, "/"), "/")
		if len(s) > 1 && s[1] == ':' { // Windows: maiúsculas não contam
			s = strings.ToLower(s)
		}
		return s
	}
	return a != "" && n(a) == n(b)
}

// ocMatch escolhe a sessão que o terminal mostra: a que tem o título que está nele. Duas
// com o mesmo título: vale a única da pasta do processo ou a da linha de comando; senão,
// não escolhe (many).
func ocMatch(ss []ocSession, term, dir, arg string) (id string, many bool) {
	title, home, ok := ocTitleOf(term)
	if !ok {
		return "", false
	}
	if home {
		// aberto com -s numa conversa sem título: é ela. Com título, a pessoa já saiu dela.
		for _, s := range ss {
			if arg != "" && s.ID == arg && ocUntitled(s.Title) {
				return s.ID, false
			}
		}
		return "", false
	}
	var all, here []ocSession
	for _, s := range ss {
		if t := strings.TrimSpace(s.Title); strings.TrimSpace(ocShownTitle(t, "…")) != title && strings.TrimSpace(ocShownTitle(t, "...")) != title {
			continue
		}
		if s.ID == arg {
			return s.ID, false
		}
		all = append(all, s)
		if ocSameDir(s.Dir, dir) {
			here = append(here, s)
		}
	}
	if len(here) == 1 {
		return here[0].ID, false
	}
	if len(all) == 1 {
		return all[0].ID, false
	}
	return "", len(all) > 1
}

func ocFind(q ocQuerier, req ocReq) (ocResp, error) {
	byID := map[string]ocSession{}
	for _, table := range []string{"session", "session_v2"} { // a 2.x por último: o título dela vale
		if !ocColumns(q, table)["parent_id"] {
			continue
		}
		rows, err := q.Query("select id, coalesce(title,''), directory from " + table + " where parent_id is null")
		if err != nil {
			return ocResp{}, err
		}
		for rows.Next() {
			var s ocSession
			if err := rows.Scan(&s.ID, &s.Title, &s.Dir); err != nil {
				rows.Close()
				return ocResp{}, err
			}
			byID[s.ID] = s
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return ocResp{}, err
		}
	}
	ss := make([]ocSession, 0, len(byID))
	for _, s := range byID {
		ss = append(ss, s)
	}
	id, many := ocMatch(ss, req.Title, req.Dir, req.Arg)
	return ocResp{Found: id, Many: many}, nil
}

// ---- a conversa -------------------------------------------------------------------------

func ocRead(q ocQuerier, req ocReq) (ocResp, error) {
	if !ocSessionRe.MatchString(req.Session) {
		return ocResp{Missing: true}, nil
	}
	if req.Limit <= 0 || req.Limit > ocMaxLimit {
		req.Limit = ocMaxLimit
	}
	at := func(table string) int64 { // -1 = a sessão não está nesta tabela
		var v int64
		if !ocColumns(q, table)["time_updated"] || q.QueryRow("select time_updated from "+table+" where id=?", req.Session).Scan(&v) != nil {
			return -1
		}
		return v
	}
	v1, v2 := at("session"), at("session_v2")
	switch {
	case v1 < 0 && v2 < 0:
		return ocResp{Missing: true}, nil
	case v2 >= v1:
		return ocReadV2(q, req)
	}
	return ocReadV1(q, req)
}

// ocRow: uma linha de mensagem da janela e a última mexida nela ou nas partes.
type ocRow struct {
	id, typ, data string
	seq, ts, upd  int64
}

// ocWindow: as últimas Limit mensagens, da mais antiga à mais nova.
func ocWindow(q ocQuerier, query string, req ocReq) (rows []ocRow, more bool, err error) {
	rs, err := q.Query(query, req.Session, req.Limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rs.Close()
	for rs.Next() {
		var r ocRow
		if err := rs.Scan(&r.id, &r.typ, &r.seq, &r.ts, &r.upd, &r.data); err != nil {
			return nil, false, err
		}
		rows = append(rows, r)
	}
	if err := rs.Err(); err != nil {
		return nil, false, err
	}
	if more = len(rows) > req.Limit; more {
		rows = rows[:req.Limit]
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, more, nil
}

// ocPartsOf: as partes de uma mensagem, em ordem.
func ocPartsOf(q ocQuerier, query, id string) ([]json.RawMessage, error) {
	rs, err := q.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []json.RawMessage
	for rs.Next() {
		var d []byte
		if err := rs.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, append(json.RawMessage(nil), d...))
	}
	return out, rs.Err()
}

// ocCollect monta a resposta: a ordem inteira e o conteúdo só do que mudou desde Since (com
// igual, para não perder o que foi gravado no mesmo milissegundo).
func ocCollect(rows []ocRow, more bool, req ocReq, decode func(ocRow) (ocMsg, bool, error)) (ocResp, error) {
	r := ocResp{More: more, Since: req.Since, Order: []string{}}
	for _, w := range rows {
		r.Order = append(r.Order, w.id)
		if w.upd > r.Since {
			r.Since = w.upd
		}
		if w.upd < req.Since {
			continue
		}
		m, ok, err := decode(w)
		if err != nil {
			return ocResp{}, err
		}
		if ok {
			r.Msgs = append(r.Msgs, m)
		}
	}
	return r, nil
}

type ocTokens struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Cache  struct {
		Read  float64 `json:"read"`
		Write float64 `json:"write"`
	} `json:"cache"`
}

func (t ocTokens) context() int64 { return int64(t.Input + t.Cache.Read + t.Cache.Write) }

type ocError struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Message string `json:"message"`
	Data    struct {
		Message string `json:"message"`
	} `json:"data"`
}

// ocErrText: a mensagem do erro ("" = sem erro). Interromper com Esc não é erro.
func ocErrText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return ocClipText(s, 600)
	}
	var e ocError
	_ = json.Unmarshal(raw, &e)
	kind := strings.ToLower(e.Name + e.Type)
	if strings.Contains(kind, "abort") || strings.Contains(kind, "interrupt") {
		return ""
	}
	for _, t := range []string{e.Message, e.Data.Message, e.Name, e.Type} {
		if strings.TrimSpace(t) != "" {
			return ocClipText(t, 600)
		}
	}
	return "erro"
}

type ocRawPart struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Synthetic bool            `json:"synthetic"`
	Ignored   bool            `json:"ignored"`
	Mime      string          `json:"mime"`
	Tool      string          `json:"tool"` // 1.x
	Name      string          `json:"name"` // 2.x
	State     json.RawMessage `json:"state"`
}

type ocRawState struct {
	Status  string          `json:"status"`
	Input   json.RawMessage `json:"input"`
	Output  json.RawMessage `json:"output"`  // 1.x: texto
	Content json.RawMessage `json:"content"` // 2.x: blocos
	Error   json.RawMessage `json:"error"`
}

func ocClipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "…"
}

// ocClipInput encurta os textos longos de dentro da entrada sem quebrar o JSON.
func ocClipInput(raw json.RawMessage) json.RawMessage {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil {
		return nil
	}
	if len(raw) <= ocMaxField {
		return raw
	}
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			return ocClipText(x, ocMaxField)
		case []any:
			if len(x) > 50 {
				x = x[:50]
			}
			for i := range x {
				x[i] = walk(x[i])
			}
			return x
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k])
			}
		}
		return v
	}
	b, _ := json.Marshal(walk(v))
	return b
}

func ocTextOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bs []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &bs)
	var out []string
	for _, b := range bs {
		if b.Text != "" {
			out = append(out, b.Text)
		} else if b.Type != "" && b.Type != "text" {
			out = append(out, "["+b.Type+"]")
		}
	}
	return strings.Join(out, "\n")
}

func ocDecodePart(raw json.RawMessage) (ocPart, bool) {
	var p ocRawPart
	if json.Unmarshal(raw, &p) != nil {
		return ocPart{}, false
	}
	switch p.Type {
	case "text", "reasoning":
		if p.Synthetic || p.Ignored || strings.TrimSpace(p.Text) == "" {
			return ocPart{}, false
		}
		return ocPart{Kind: p.Type, Text: ocClipText(p.Text, ocMaxText)}, true
	case "file":
		if strings.HasPrefix(p.Mime, "image/") {
			return ocPart{Kind: "image"}, true
		}
	case "tool":
		var st ocRawState
		_ = json.Unmarshal(p.State, &st)
		out := ocPart{Kind: "tool", Tool: p.Name, Status: "running", Input: ocClipInput(st.Input)}
		if out.Tool == "" {
			out.Tool = p.Tool
		}
		switch st.Status {
		case "completed":
			out.Status = "completed"
			t := ocTextOf(st.Output)
			if t == "" {
				t = ocTextOf(st.Content)
			}
			out.Text, out.Big = ocClipText(t, ocMaxResult), len(t) > ocMaxResult
		case "error":
			out.Status, out.Text = "error", ocErrText(st.Error)
		}
		return out, true
	}
	return ocPart{}, false
}

func ocDecodeParts(raws []json.RawMessage) []ocPart {
	var out []ocPart
	for _, r := range raws {
		if p, ok := ocDecodePart(r); ok {
			out = append(out, p)
		}
	}
	return out
}

// ocRevert: a mensagem a partir da qual a pessoa desfez (/undo); as seguintes ainda estão no
// banco, mas o OpenCode já não as mostra.
func ocRevert(q ocQuerier, table, session string) string {
	var raw sql.NullString
	if !ocColumns(q, table)["revert"] || q.QueryRow("select revert from "+table+" where id=?", session).Scan(&raw) != nil {
		return ""
	}
	var v struct {
		MessageID string `json:"messageID"`
	}
	_ = json.Unmarshal([]byte(raw.String), &v)
	return v.MessageID
}

func ocCutRevert(rows []ocRow, from string) []ocRow {
	for i, r := range rows {
		if from != "" && r.id == from {
			return rows[:i]
		}
	}
	return rows
}

func ocReadV1(q ocQuerier, req ocReq) (ocResp, error) {
	rows, more, err := ocWindow(q, `select m.id, '', m.time_created, m.time_created,
		max(m.time_updated, coalesce((select max(p.time_updated) from part p where p.message_id=m.id),0)), m.data
		from message m where m.session_id=? order by m.time_created desc, m.id desc limit ?`, req)
	if err != nil {
		return ocResp{}, err
	}
	rows = ocCutRevert(rows, ocRevert(q, "session", req.Session))
	return ocCollect(rows, more, req, func(w ocRow) (ocMsg, bool, error) {
		var d struct {
			Role string `json:"role"`
			Time struct {
				Completed float64 `json:"completed"`
			} `json:"time"`
			ModelID string          `json:"modelID"`
			Tokens  ocTokens        `json:"tokens"`
			Error   json.RawMessage `json:"error"`
			Finish  string          `json:"finish"`
			Summary json.RawMessage `json:"summary"` // no assistente, true = resumo da compactação
		}
		if json.Unmarshal([]byte(w.data), &d) != nil || (d.Role != "user" && d.Role != "assistant") {
			return ocMsg{}, false, nil
		}
		raws, err := ocPartsOf(q, "select data from part where message_id=? order by id", w.id)
		if err != nil {
			return ocMsg{}, false, err
		}
		m := ocMsg{ID: w.id, Seq: w.seq, Kind: d.Role, TS: w.ts, Parts: ocDecodeParts(raws)}
		if d.Role == "assistant" {
			m.Model, m.Tokens, m.Output, m.Finish = d.ModelID, d.Tokens.context(), int64(d.Tokens.Output), d.Finish
			m.Err = ocErrText(d.Error)
			m.Done = d.Time.Completed > 0 || (len(d.Error) > 0 && string(d.Error) != "null")
			if string(d.Summary) == "true" {
				m.Kind = "compaction"
			}
		}
		return m, true, nil
	})
}

func ocReadV2(q ocQuerier, req ocReq) (ocResp, error) {
	hasParts := ocColumns(q, "session_part")["ordinal"]
	upd := "m.time_updated"
	if hasParts {
		upd = "max(m.time_updated, coalesce((select max(p.time_updated) from session_part p where p.message_id=m.id),0))"
	}
	rows, more, err := ocWindow(q, `select m.id, m.type, m.seq, m.time_created, `+upd+`, m.data
		from session_message m where m.session_id=? and m.type in ('user','assistant','compaction','idle') order by m.seq desc limit ?`, req)
	if err != nil {
		return ocResp{}, err
	}
	rows = ocCutRevert(rows, ocRevert(q, "session_v2", req.Session))
	r, err := ocCollect(rows, more, req, func(w ocRow) (ocMsg, bool, error) {
		var d struct {
			Text  string `json:"text"`
			Files []struct {
				Mime string `json:"mime"`
			} `json:"files"`
			Time struct {
				Completed float64 `json:"completed"`
			} `json:"time"`
			Model struct {
				ID string `json:"id"`
			} `json:"model"`
			Content []json.RawMessage `json:"content"`
			Tokens  ocTokens          `json:"tokens"`
			Error   json.RawMessage   `json:"error"`
			Finish  string            `json:"finish"`
			Summary string            `json:"summary"`
		}
		if json.Unmarshal([]byte(w.data), &d) != nil {
			return ocMsg{}, false, nil
		}
		m := ocMsg{ID: w.id, Seq: w.seq, Kind: w.typ, TS: w.ts}
		switch w.typ {
		case "user":
			if strings.TrimSpace(d.Text) != "" {
				m.Parts = append(m.Parts, ocPart{Kind: "text", Text: ocClipText(d.Text, ocMaxText)})
			}
			for _, f := range d.Files {
				if strings.HasPrefix(f.Mime, "image/") {
					m.Parts = append(m.Parts, ocPart{Kind: "image"})
				}
			}
		case "compaction":
			m.Done = true
			if d.Summary != "" {
				m.Parts = []ocPart{{Kind: "text", Text: ocClipText(d.Summary, ocMaxResult)}}
			}
		case "assistant":
			raws := d.Content
			if hasParts && len(raws) == 0 {
				var err error
				if raws, err = ocPartsOf(q, "select data from session_part where message_id=? order by ordinal", w.id); err != nil {
					return ocMsg{}, false, err
				}
			}
			m.Parts = ocDecodeParts(raws)
			m.Model, m.Tokens, m.Output, m.Finish = d.Model.ID, d.Tokens.context(), int64(d.Tokens.Output), d.Finish
			m.Err = ocErrText(d.Error)
			m.Done = d.Time.Completed > 0
		}
		return m, true, nil
	})
	if err != nil {
		return r, err
	}
	if cols := ocColumns(q, "session_v2"); cols["time_busy"] && cols["time_idle"] {
		var busy, idle sql.NullInt64
		if q.QueryRow("select time_busy, time_idle from session_v2 where id=?", req.Session).Scan(&busy, &idle) == nil && busy.Valid {
			b := !idle.Valid || busy.Int64 > idle.Int64
			r.Busy = &b
		}
	}
	r.Queue = ocInbox(q, req.Session)
	return r, nil
}

// ocInbox: o que a pessoa mandou com o agente ocupado e ele ainda não leu.
func ocInbox(q ocQuerier, session string) []ocQueued {
	c := ocColumns(q, "session_inbox")
	if !c["type"] || !c["payload"] || !c["time_created"] {
		return nil
	}
	rs, err := q.Query("select id, payload, time_created from session_inbox where session_id=? and type='user' order by time_created limit 20", session)
	if err != nil {
		return nil
	}
	defer rs.Close()
	var out []ocQueued
	for rs.Next() {
		var id, data string
		var ts int64
		var d struct {
			Text string `json:"text"`
		}
		if rs.Scan(&id, &data, &ts) == nil && json.Unmarshal([]byte(data), &d) == nil && strings.TrimSpace(d.Text) != "" {
			out = append(out, ocQueued{ID: id, Text: ocClipText(d.Text, ocMaxText), TS: ts})
		}
	}
	return out
}

// ocServe atende pedidos de uma linha (JSON) até a entrada fechar: o modo do programa Linux.
func ocServe(path string, in io.Reader, out io.Writer) int {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req ocReq
		r := ocResp{Err: "leitura"}
		if json.Unmarshal(sc.Bytes(), &req) == nil {
			r = ocQuery(path, req)
		}
		if enc.Encode(r) != nil {
			return 1
		}
	}
	return 0
}
