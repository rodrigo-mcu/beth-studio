package main

// session_search.go — "Buscar nas sessões" (Ferramentas): procura um texto em TODAS as
// sessões de Claude Code ABERTAS agora (Windows e WSL) e diz em qual terminal ele aparece,
// com os trechos. Só leitura: nunca escreve, move ou apaga arquivo de sessão.
//
// Fonte da verdade de "aberto": os terminais vivos do host (sysmonPanes) cruzados com o
// registro das sessões do agente (agent-sessions/*.json). Para cada terminal aberto resolve
// o .jsonl da conversa (o mesmo caminho do chat nativo — WSL pelo caminho de rede, sem shell
// novo por busca), os arquivos de memória (projects/<pasta>/memory/*.md), as instruções
// (CLAUDE.md do perfil e CLAUDE.md/AGENTS.md do cwd) e o estado salvo (estado--/resumo--/
// compactar-- do /compactar). Cada arquivo é lido em streaming, linha a linha, com limite de
// tempo, de tamanho e de nº de trechos.
//
// O termo buscado e os trechos NUNCA vão para log (só contagens e caminhos). Rodrigo é o dono
// das sessões e quer ver o conteúdo exato: a interface local mostra os trechos sem máscara.

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	sessSearchDeadline    = 40 * time.Second // a janela não bloqueia o Studio; a busca comum leva poucos segundos
	sessMaxSnippetsPerSes = 12               // trechos devolvidos por terminal
	sessMaxSnippetPerFile = 6                // trechos por arquivo
	sessMaxTotalSnippets  = 300              // teto geral (evita resposta gigante)
	sessMaxMemFileBytes   = 8 << 20          // arquivo de memória/instrução/estado maior que isto: pulado
	sessMaxJSONLBytes     = 2 << 30          // transcrito maior que isto: corta e marca parcial
	sessMaxTermLen        = 512
	sessSnippetCtx        = 48 // runas de contexto de cada lado do trecho
	sessWorkers           = 4  // sessões buscadas em paralelo
)

// papéis (pt-BR) de um trecho.
const (
	sessRolePessoa     = "pessoa"
	sessRoleAgente     = "agente"
	sessRoleFerramenta = "ferramenta"
	sessRoleSistema    = "sistema"
	sessRoleMemoria    = "memória"
	sessRoleInstrucao  = "instrução"
	sessRoleEstado     = "estado salvo"
)

// escopos (quais arquivos entram na busca).
type sessScopes struct {
	Conversa   bool `json:"conversa"`
	Memoria    bool `json:"memoria"`
	Instrucoes bool `json:"instrucoes"`
	Estado     bool `json:"estado"`
}

func (s sessScopes) none() bool { return !s.Conversa && !s.Memoria && !s.Instrucoes && !s.Estado }

type sessSearchReq struct {
	Term   string     `json:"term"`
	Fold   bool       `json:"fold"`  // sem acento/maiúscula (padrão ligado)
	Word   bool       `json:"word"`  // palavra inteira
	Regex  bool       `json:"regex"` // expressão regular
	Scopes sessScopes `json:"scopes"`
	Closed bool       `json:"closed"` // também as sessões encerradas dos terminais deste host
}

// um trecho encontrado.
type sessHit struct {
	Scope   string `json:"scope"` // conversa | memoria | instrucoes | estado
	File    string `json:"file"`  // nome do arquivo (sem o caminho)
	Line    int    `json:"line"`  // nº da linha (md) ou ordinal do registro (jsonl); aproximado
	Role    string `json:"role"`  // quem falou / origem do texto
	Date    string `json:"date,omitempty"`
	Snippet string `json:"snippet"`
}

// um terminal aberto com o que casou nele.
type sessGroup struct {
	Pane      int       `json:"pane"`
	Side      string    `json:"side,omitempty"` // windows | wsl
	Profile   string    `json:"profile,omitempty"`
	Cwd       string    `json:"cwd,omitempty"`
	Session   string    `json:"session,omitempty"`
	SessShort string    `json:"sess_short,omitempty"`
	Count     int       `json:"count"` // ocorrências (todas), mesmo além dos trechos mostrados
	Note      string    `json:"note,omitempty"`
	Hits      []sessHit `json:"hits"`
	State     string    `json:"state,omitempty"` // ativa | hibernada | parada | encerrada; vazio = não deu para saber
	Open      bool      `json:"open"`            // o terminal está aberto
	CanDelete bool      `json:"can_delete,omitempty"`
}

type sessSearchResult struct {
	Groups  []sessGroup `json:"groups"`
	Scanned int         `json:"scanned"` // nº de arquivos lidos
	Panes   int         `json:"panes"`   // terminais abertos considerados
	Closed  int         `json:"closed"`  // sessões encerradas consideradas
	Elapsed int64       `json:"elapsed_ms"`
	Partial bool        `json:"partial"` // cortado por tempo/tamanho
	Note    string      `json:"note,omitempty"`
}

// sessTarget: um arquivo a buscar para uma sessão.
type sessTarget struct {
	scope string
	role  string // papel fixo (md); vazio no jsonl (vem do registro)
	path  string
	jsonl bool
}

type sessSearchDeps struct {
	records   func() []agentRecord
	livePanes func() map[int]bool // panes vivos do host; nil = aceitar todos (testes)
	paths     chatPathDeps
	// claudes: os Claudes vivos agora; nil = esta plataforma não sabe dizer
	claudes    func() ([]sessClaude, error)
	hibernated func(pane int, sid string) bool
	recordsDir string // agent-sessions; vazio = não mexe nos registros (testes)
	// stateDirs: pastas de estado salvo a varrer para esta sessão (Windows %TEMP%\claude-compactar
	// e, no WSL, /mnt/kingston/claude-conversas pelo caminho de rede). Em teste é injetado.
	stateDirs func(rec agentRecord, jsonl string) []string
	now       func() time.Time
	logf      func(string, ...any)
	deadline  time.Duration
}

func defaultSessStateDirs(rec agentRecord, jsonl string) []string {
	var out []string
	if d := strings.TrimSpace(os.TempDir()); d != "" {
		out = append(out, filepath.Join(d, "claude-compactar"))
	}
	if rec.Side == "wsl" {
		if distro := wslDistroFromUNC(jsonl); distro != "" && safeDistroName(distro) {
			out = append(out, `\\wsl.localhost\`+distro+`\mnt\kingston\claude-conversas`)
		}
	}
	return out
}

func defaultSessSearchDeps(h *hub) sessSearchDeps {
	return sessSearchDeps{
		records: func() []agentRecord { return agentRecordsFor(agentSessionsDir(), settings.hostID()) },
		livePanes: func() map[int]bool {
			live := map[int]bool{}
			if h != nil {
				for _, p := range h.sysmonPanes() {
					live[p.ID] = true
				}
			}
			return live
		},
		paths:   defaultChatPathDeps(),
		claudes: sessLiveClaudes,
		hibernated: func(pane int, sid string) bool {
			if h == nil || h.hib == nil {
				return false
			}
			st, _, ok := h.hib.EntryOf(pane, sid)
			return ok && (st == hibStExiting || st == hibStHibernated || st == hibStWaking)
		},
		recordsDir: agentSessionsDir(),
		stateDirs:  defaultSessStateDirs,
		now:        time.Now,
		logf:       func(format string, args ...any) { eventsLog.note("studio", format, args...) },
		deadline:   sessSearchDeadline,
	}
}

// ---- normalização / casamento ------------------------------------------------------

// foldRune: um rune reduzido para a busca "sem acento/maiúscula" (minúscula + sem diacrítico).
// Pode virar 0, 1 ou vários runes; ASCII é só o minúsculo, sem passar pelo NFD.
func foldRune(r rune) []rune {
	if r < 128 {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return []rune{r}
	}
	low := unicode.ToLower(r)
	var out []rune
	for _, d := range norm.NFD.String(string(low)) {
		if unicode.Is(unicode.Mn, d) {
			continue // marca de combinação (acento): descarta
		}
		out = append(out, d)
	}
	return out
}

// foldedText: o texto dobrado para casar e, por rune dobrado, o deslocamento em bytes do
// rune original (início) e o fim em bytes do rune original. Mantém o trecho alinhado ao texto
// original mesmo quando a dobra muda o tamanho.
type foldedText struct {
	runes     []rune // texto dobrado
	origStart []int  // por rune dobrado: byte inicial no texto original
	origEnd   []int  // por rune dobrado: byte final no texto original
	orig      string
}

func foldText(s string, fold bool) foldedText {
	ft := foldedText{orig: s}
	for i, r := range s {
		end := i + utf8.RuneLen(r)
		if r < utf8.RuneSelf {
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			ft.runes = append(ft.runes, r)
			ft.origStart = append(ft.origStart, i)
			ft.origEnd = append(ft.origEnd, end)
			continue
		}
		if !fold {
			ft.runes = append(ft.runes, unicode.ToLower(r))
			ft.origStart = append(ft.origStart, i)
			ft.origEnd = append(ft.origEnd, end)
			continue
		}
		for _, f := range foldRune(r) {
			ft.runes = append(ft.runes, f)
			ft.origStart = append(ft.origStart, i)
			ft.origEnd = append(ft.origEnd, end)
		}
	}
	return ft
}

// matcher: acha as ocorrências no texto dobrado e devolve faixas em índice de rune dobrado.
type matcher struct {
	fold bool
	word bool
	// literal
	pat []rune
	// needle: o maior pedaço só de letras, dígitos e _ do termo dobrado. Todo texto que casa o
	// termo tem este pedaço inteiro; serve para descartar a linha crua antes de decodificar.
	needle []byte
	// regex (sobre a string dobrada)
	re *regexp.Regexp
}

func newMatcher(req sessSearchReq) (*matcher, error) {
	term := req.Term
	if strings.TrimSpace(term) == "" {
		return nil, &sessErr{"digite um texto para buscar"}
	}
	if len(term) > sessMaxTermLen {
		return nil, &sessErr{"o texto da busca é longo demais"}
	}
	m := &matcher{fold: req.Fold, word: req.Word}
	if req.Regex {
		src := term
		if req.Fold {
			src = foldPattern(term)
		}
		re, err := regexp.Compile(src)
		if err != nil {
			return nil, &sessErr{"expressão regular inválida: " + err.Error()}
		}
		re.Longest()
		m.re = re
		return m, nil
	}
	pt := foldText(term, req.Fold)
	if len(pt.runes) == 0 {
		return nil, &sessErr{"digite um texto para buscar"}
	}
	m.pat = pt.runes
	m.needle = longestWordRun(pt.runes)
	return m, nil
}

func longestWordRun(rs []rune) []byte {
	best, start := []rune(nil), 0
	for i := 0; i <= len(rs); i++ {
		if i < len(rs) && sessWordRune(rs[i]) {
			continue
		}
		if i-start > len(best) {
			best = rs[start:i]
		}
		start = i + 1
	}
	return []byte(string(best))
}

// mayMatch: a linha crua do .jsonl pode conter o termo? Desfaz os escapes do JSON e dobra o
// texto em buf (reaproveitado entre linhas). Falso = com certeza não tem; verdadeiro = decodifique.
func (m *matcher) mayMatch(line []byte, buf *[]byte) bool {
	if m.re != nil || len(m.needle) == 0 {
		return true
	}
	*buf = foldJSONLine((*buf)[:0], line, m.fold)
	return bytes.Contains(*buf, m.needle)
}

func foldJSONLine(dst, line []byte, fold bool) []byte {
	put := func(r rune) {
		if !fold {
			dst = utf8.AppendRune(dst, unicode.ToLower(r))
			return
		}
		for _, f := range foldRune(r) {
			dst = utf8.AppendRune(dst, f)
		}
	}
	for i := 0; i < len(line); {
		c := line[i]
		switch {
		case c == '\\' && i+1 < len(line):
			e := line[i+1]
			i += 2
			switch e {
			case 'n', 'r', 't', 'b', 'f':
				dst = append(dst, ' ')
			case 'u':
				r, ok := hex4(line, i)
				if !ok {
					continue
				}
				i += 4
				if utf16.IsSurrogate(r) && i+1 < len(line) && line[i] == '\\' && line[i+1] == 'u' {
					if lo, ok := hex4(line, i+2); ok {
						r = utf16.DecodeRune(r, lo)
						i += 6
					}
				}
				put(r)
			default:
				dst = append(dst, e)
			}
		case c < utf8.RuneSelf:
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			dst = append(dst, c)
			i++
		default:
			r, n := utf8.DecodeRune(line[i:])
			put(r)
			i += n
		}
	}
	return dst
}

func hex4(b []byte, i int) (rune, bool) {
	if i+4 > len(b) {
		return 0, false
	}
	v, err := strconv.ParseUint(string(b[i:i+4]), 16, 16)
	return rune(v), err == nil
}

// foldPattern: dobra cada rune do padrão de regex, preservando os metacaracteres ASCII.
func foldPattern(term string) string {
	var b strings.Builder
	for _, r := range term {
		for _, f := range foldRune(r) {
			b.WriteRune(f)
		}
	}
	return b.String()
}

func sessWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// find devolve as faixas [início,fim) em índice de rune dobrado, no máximo max.
func (m *matcher) find(ft foldedText, max int) [][2]int {
	var out [][2]int
	if m.re != nil {
		s := string(ft.runes)
		// mapa índice-de-rune -> byte inicial na string dobrada
		runeAtByte := make([]int, 0, len(ft.runes))
		for i := range s {
			runeAtByte = append(runeAtByte, i)
		}
		byteToRune := func(b int) int {
			return sort.SearchInts(runeAtByte, b)
		}
		for _, loc := range m.re.FindAllStringIndex(s, max) {
			out = append(out, [2]int{byteToRune(loc[0]), byteToRune(loc[1])})
		}
		return out
	}
	r, p := ft.runes, m.pat
	for i := 0; i+len(p) <= len(r); i++ {
		if !runesEqual(r[i:i+len(p)], p) {
			continue
		}
		if m.word {
			if i > 0 && sessWordRune(r[i-1]) {
				continue
			}
			if i+len(p) < len(r) && sessWordRune(r[i+len(p)]) {
				continue
			}
		}
		out = append(out, [2]int{i, i + len(p)})
		if len(out) >= max {
			break
		}
		i += len(p) - 1
	}
	return out
}

func runesEqual(a, b []rune) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// snippetAround monta o trecho (texto original) ao redor de uma faixa de rune dobrado.
func snippetAround(ft foldedText, lo, hi int) string {
	if lo < 0 || hi > len(ft.runes) || lo >= hi {
		return ""
	}
	start := ft.origStart[lo]
	end := ft.origEnd[hi-1]
	// contexto em runas, no texto original
	ctxStart := trimRunesBefore(ft.orig, start, sessSnippetCtx)
	ctxEnd := trimRunesAfter(ft.orig, end, sessSnippetCtx)
	seg := ft.orig[ctxStart:ctxEnd]
	seg = strings.ReplaceAll(seg, "\n", " ")
	seg = strings.ReplaceAll(seg, "\r", " ")
	seg = strings.Join(strings.Fields(seg), " ")
	if ctxStart > 0 {
		seg = "…" + seg
	}
	if ctxEnd < len(ft.orig) {
		seg = seg + "…"
	}
	return seg
}

func trimRunesBefore(s string, at, runes int) int {
	n := 0
	i := at
	for i > 0 && n < runes {
		_, size := utf8.DecodeLastRuneInString(s[:i])
		if size == 0 {
			break
		}
		i -= size
		n++
	}
	return i
}

func trimRunesAfter(s string, at, runes int) int {
	n := 0
	i := at
	for i < len(s) && n < runes {
		_, size := utf8.DecodeRuneInString(s[i:])
		if size == 0 {
			break
		}
		i += size
		n++
	}
	return i
}

type sessErr struct{ msg string }

func (e *sessErr) Error() string { return e.msg }
