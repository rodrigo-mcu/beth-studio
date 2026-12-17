package main

// claude_questions.go — "Perguntas do Claude em painel": acha as perguntas que o Claude
// deixou na última resposta (texto do transcrito .jsonl, nunca a tela) para o Studio
// listar num painel ao lado do terminal, com as opções detectadas como botões.
//
// Heurística pura, sem IA:
//   - frase que termina em "?" (fora de bloco de código, código em linha, URL, citação
//     e tabela; título com "?" não conta, costuma ser retórico);
//   - item de lista numa seção de perguntas ("Pendências", "Perguntas", "Decida",
//     "Dúvidas"...), mesmo sem "?";
//   - opções: "sim ou não", "a) ... b) ...", "Opção A/B", "continua ou sai?" e a lista
//     curta logo depois de uma pergunta ("1. ... 2. ...").
//
// O conteúdo é privado: nada daqui vai para log.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	cqMaxText    = 200 // pergunta mostrada (runas)
	cqMaxContext = 80  // título da seção
	cqMaxOption  = 80
	cqMaxOptions = 6
	cqMaxItems   = 15
)

// claudeQuestion: uma pergunta achada na resposta do Claude.
type claudeQuestion struct {
	Text    string   `json:"text"`
	Context string   `json:"context,omitempty"` // título da seção ou frase que abre a lista
	Options []string `json:"options,omitempty"`
}

type cqBlock struct {
	kind   byte // 'h' título, 'p' parágrafo, 'i' item de lista
	indent int
	text   string
}

var (
	cqFence      = regexp.MustCompile("^\\s*(```|~~~)")
	cqHeading    = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	cqBoldLine   = regexp.MustCompile(`^\s*(?:\*\*|__)([^*_]+?)(?:\*\*|__)\s*:?\s*$`)
	cqItem       = regexp.MustCompile(`^(\s*)(?:[-*+•]|\d{1,2}[.)]|[a-hA-H][.)]|\([a-hA-H0-9]\))\s+(.*)$`)
	cqQuote      = regexp.MustCompile(`^\s*>`)
	cqTable      = regexp.MustCompile(`^\s*\|`)
	cqInlineCd   = regexp.MustCompile("`[^`]*`")
	cqURL        = regexp.MustCompile(`(?i)\b(?:https?|ftp|file)://[^\s)>\]]+`)
	cqLink       = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	cqEmph       = regexp.MustCompile(`\*\*|__|~~`)
	cqQSection   = regexp.MustCompile(`(?i)(pend[eê]ncia|pergunta|\bdecida\b|\bdecidir\b|decis(?:ão|ões) (?:sua|suas|sua:|pendentes?|em aberto)|d[uú]vida|preciso (?:de |que )?voc[eê]|com voc[eê]|para voc[eê] (?:decidir|responder|escolher|confirmar)|\bconfirme\b|\bescolha\b|em aberto|open questions?|questions? for you|decide|decisions? (?:for|needed))`)
	cqYesNoAsk   = regexp.MustCompile(`(?i)^(?:e\s+)?(?:quer que eu|posso|fa[cç]o|devo|pode ser|sigo|continuo|[eé] isso|incluo|mando|envio)\b[^?]*\?$`)
	cqCommaSplit = regexp.MustCompile(`,\s+`) // "9,99" não separa
	cqOrTail     = regexp.MustCompile(`(?i)[\s,]+(?:ou|or)(?:\s+(?:a|o|as|os|the))?\s*$`)
	cqYesNo      = regexp.MustCompile(`(?i)\b(?:sim ou n[aã]o|sim/n[aã]o|s/n|y/n|yes or no|ou n[aã]o)\b`)
	cqLetterOpt  = regexp.MustCompile(`(?:^|[\s(:])\(?([a-fA-F])\)\s+`)
	cqOpcaoOpt   = regexp.MustCompile(`(?i)\bop[cç][aã]o\s+([A-F1-6])\b\s*[:)\-–—]?\s*`)
	cqAsking     = regexp.MustCompile(`(?i)^(?:e\s+)?(?:qual|quais|o que|como|quando|onde|quem|por que|pode|posso|devo|quer|prefere)\b`)
	cqLeadVerb   = regexp.MustCompile(`(?i)^(?:e\s+)?(?:voc[eê]\s+)?(?:prefere|quer que eu|quer|devo|posso|vamos|sigo com|fico com|fica com|[eé] melhor|mantenho|uso|fa[cç]o)\s+`)
)

// claudeQuestions: as perguntas do texto de uma resposta do assistente.
func claudeQuestions(text string) []claudeQuestion {
	blocks := cqParse(text)
	var out []claudeQuestion
	seen := map[string]bool{}
	add := func(q claudeQuestion) {
		q.Text = cqClip(strings.TrimSpace(q.Text), cqMaxText)
		q.Context = cqClip(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(q.Context), ":")), cqMaxContext)
		if q.Text == "" || seen[strings.ToLower(q.Text)] || len(out) >= cqMaxItems {
			return
		}
		if strings.EqualFold(q.Context, q.Text) {
			q.Context = ""
		}
		seen[strings.ToLower(q.Text)] = true
		out = append(out, q)
	}
	section, secQ := "", false
	for i := 0; i < len(blocks); {
		b := blocks[i]
		switch b.kind {
		case 'h':
			section, secQ = b.text, cqQSection.MatchString(b.text)
			i++
		case 'p':
			qs := cqSentenceQuestions(b.text, section)
			next := i + 1
			if next < len(blocks) && blocks[next].kind == 'i' {
				end := cqRunEnd(blocks, next)
				run := blocks[next:end]
				switch {
				case cqEndsQ(b.text) && len(qs) > 0 && cqOptionLike(run):
					last := &qs[len(qs)-1]
					last.Options = cqOptionsFrom(run)
					for _, q := range qs {
						add(q)
					}
					i = end
					continue
				case strings.HasSuffix(strings.TrimSpace(b.text), ":"):
					for _, q := range qs {
						add(q)
					}
					lead := strings.TrimSpace(b.text)
					// só a última frase da abertura decide ("Fiz X e Y. Preciso que você decida:")
					leadSents := cqSentences(lead)
					leadQ := len(leadSents) > 0 && cqQSection.MatchString(leadSents[len(leadSents)-1])
					for _, q := range cqItemQuestions(run, lead, secQ || leadQ) {
						add(q)
					}
					i = end
					continue
				}
			}
			for _, q := range qs {
				add(q)
			}
			i++
		case 'i':
			end := cqRunEnd(blocks, i)
			for _, q := range cqItemQuestions(blocks[i:end], section, secQ) {
				add(q)
			}
			i = end
		default:
			i++
		}
	}
	return out
}

// cqParse: o texto em títulos, parágrafos e itens de lista, sem código, citação e tabela.
// "?" dentro de código em linha e de URL vira "？" (não conta como pergunta) e volta no fim.
func cqParse(text string) []cqBlock {
	var blocks []cqBlock
	inFence, blank := false, true
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if cqFence.MatchString(raw) {
			inFence = !inFence
			blank = true
			continue
		}
		if inFence {
			continue
		}
		line := strings.TrimRight(raw, " \t")
		if strings.TrimSpace(line) == "" {
			blank = true
			continue
		}
		if cqQuote.MatchString(line) || cqTable.MatchString(line) {
			blank = true
			continue
		}
		line = cqMask(line)
		if m := cqHeading.FindStringSubmatch(line); m != nil {
			blocks = append(blocks, cqBlock{kind: 'h', text: cqClean(m[1])})
			blank = true
			continue
		}
		if m := cqBoldLine.FindStringSubmatch(line); m != nil {
			blocks = append(blocks, cqBlock{kind: 'h', text: cqClean(m[1])})
			blank = true
			continue
		}
		if m := cqItem.FindStringSubmatch(line); m != nil {
			blocks = append(blocks, cqBlock{kind: 'i', indent: cqIndent(m[1]), text: cqClean(m[2])})
			blank = false
			continue
		}
		ind := cqIndent(line[:len(line)-len(strings.TrimLeft(line, " \t"))])
		if n := len(blocks); n > 0 && !blank {
			last := &blocks[n-1]
			if last.kind == 'p' || (last.kind == 'i' && ind > last.indent) {
				last.text += " " + cqClean(line)
				continue
			}
		}
		if n := len(blocks); n > 0 && blank && blocks[n-1].kind == 'i' && ind > blocks[n-1].indent && ind >= 2 {
			blocks[n-1].text += " " + cqClean(line) // parágrafo de continuação do item
			blank = false
			continue
		}
		blocks = append(blocks, cqBlock{kind: 'p', text: cqClean(line)})
		blank = false
	}
	return blocks
}

func cqIndent(s string) int {
	n := 0
	for _, r := range s {
		if r == '\t' {
			n += 4
		} else {
			n++
		}
	}
	return n
}

func cqMask(line string) string {
	hide := func(s string) string { return strings.ReplaceAll(s, "?", "？") }
	line = cqInlineCd.ReplaceAllStringFunc(line, hide)
	return cqURL.ReplaceAllStringFunc(line, hide)
}

// cqClean: tira a marcação de ênfase, crases e links (fica o texto do link).
func cqClean(s string) string {
	s = cqLink.ReplaceAllString(s, "$1")
	s = cqEmph.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.Join(strings.Fields(s), " ")
}

// cqUnmask: o "?" de código e URL volta para o texto mostrado.
func cqUnmask(s string) string { return strings.ReplaceAll(s, "？", "?") }

func cqClip(s string, max int) string {
	s = cqUnmask(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimRightFunc(string(r[:max-1]), unicode.IsSpace) + "…"
}

func cqEndsQ(s string) bool {
	s = strings.TrimRight(strings.TrimSpace(s), `"”')*_`)
	return strings.HasSuffix(s, "?")
}

// cqRunEnd: fim da sequência de itens de lista que começa em i.
func cqRunEnd(blocks []cqBlock, i int) int {
	j := i
	for j < len(blocks) && blocks[j].kind == 'i' {
		j++
	}
	return j
}

// cqTop: os itens do nível de cima da sequência, cada um com os subitens.
type cqTopItem struct {
	text string
	subs []cqBlock
}

func cqTop(run []cqBlock) []cqTopItem {
	if len(run) == 0 {
		return nil
	}
	base := run[0].indent
	for _, b := range run {
		if b.indent < base {
			base = b.indent
		}
	}
	var out []cqTopItem
	for _, b := range run {
		if b.indent <= base+1 || len(out) == 0 {
			out = append(out, cqTopItem{text: b.text})
			continue
		}
		out[len(out)-1].subs = append(out[len(out)-1].subs, b)
	}
	return out
}

// cqOptionLike: uma lista curta que parece um cardápio de respostas (nada de perguntas nela).
func cqOptionLike(run []cqBlock) bool {
	top := cqTop(run)
	if len(top) < 2 || len(top) > 8 {
		return false
	}
	for _, t := range top {
		if cqEndsQ(t.text) || strings.Contains(t.text, "?") || utf8.RuneCountInString(t.text) > 160 {
			return false
		}
	}
	return true
}

func cqOptionsFrom(run []cqBlock) []string {
	var out []string
	for _, t := range cqTop(run) {
		if o := cqOptText(t.text); o != "" {
			out = append(out, o)
		}
		if len(out) >= cqMaxOptions {
			break
		}
	}
	return out
}

func cqOptText(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, ".;,")
	s = strings.TrimSuffix(strings.TrimSpace(s), " ou")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return cqClip(s, cqMaxOption)
}

// cqItemQuestions: perguntas de uma sequência de itens. Numa seção de perguntas cada item
// é uma pergunta (os subitens curtos viram as opções); fora dela, só as frases com "?".
func cqItemQuestions(run []cqBlock, ctx string, isQ bool) []claudeQuestion {
	var out []claudeQuestion
	for _, t := range cqTop(run) {
		if isQ {
			q := claudeQuestion{Text: t.text, Context: ctx}
			var subQs []claudeQuestion
			if len(t.subs) > 0 && cqOptionLike(t.subs) {
				q.Options = cqOptionsFrom(t.subs)
			} else {
				q.Options = cqInlineOptions(t.text)
				if sents := cqSentences(t.text); len(q.Options) == 0 && len(sents) > 0 && cqYesNoAsk.MatchString(sents[len(sents)-1]) {
					q.Options = []string{"Sim", "Não"}
				}
				for _, s := range t.subs {
					subQs = append(subQs, cqSentenceQuestions(s.text, ctx)...)
				}
			}
			out = append(out, q)
			out = append(out, subQs...)
			continue
		}
		qs := cqSentenceQuestions(t.text, ctx)
		if len(qs) > 0 && cqEndsQ(t.text) && len(t.subs) > 0 && cqOptionLike(t.subs) {
			qs[len(qs)-1].Options = cqOptionsFrom(t.subs)
			out = append(out, qs...)
			continue
		}
		out = append(out, qs...)
		for _, s := range t.subs {
			out = append(out, cqSentenceQuestions(s.text, ctx)...)
		}
	}
	return out
}

// cqSentences: o texto em frases (termina em . ! ? seguidos de espaço ou do fim).
func cqSentences(s string) []string {
	r := []rune(s)
	var out []string
	start := 0
	for i := 0; i < len(r); i++ {
		c := r[i]
		if c != '.' && c != '!' && c != '?' {
			continue
		}
		j := i + 1
		for j < len(r) && strings.ContainsRune(`"”')*_`, r[j]) {
			j++
		}
		if j < len(r) && !unicode.IsSpace(r[j]) {
			continue
		}
		if c == '.' && i > 0 && unicode.IsDigit(r[i-1]) && j < len(r) && j+1 < len(r) && unicode.IsDigit(r[j+1]) {
			continue
		}
		out = append(out, strings.TrimSpace(string(r[start:j])))
		start = j
	}
	if rest := strings.TrimSpace(string(r[start:])); rest != "" {
		out = append(out, rest)
	}
	return out
}

func cqSentenceQuestions(text, ctx string) []claudeQuestion {
	sents := cqSentences(text)
	var out []claudeQuestion
	for i, s := range sents {
		if !cqEndsQ(s) {
			continue
		}
		q := s
		if len(strings.Fields(s)) < 3 && i > 0 && !cqEndsQ(sents[i-1]) {
			q = sents[i-1] + " " + s // "Certo?" sozinho não diz nada
		}
		opts := cqInlineOptions(s)
		if len(opts) == 0 && cqYesNoAsk.MatchString(s) {
			opts = []string{"Sim", "Não"} // "Faço?", "Posso apagar o branch?"
		}
		out = append(out, claudeQuestion{Text: q, Context: ctx, Options: opts})
	}
	return out
}

// cqInlineOptions: opções escritas na própria pergunta.
func cqInlineOptions(s string) []string {
	plain := cqUnmask(s)
	if opts := cqMarkedOptions(plain, cqLetterOpt, "%s) "); len(opts) >= 2 {
		return opts
	}
	if opts := cqMarkedOptions(plain, cqOpcaoOpt, "Opção %s: "); len(opts) >= 2 {
		return opts
	}
	if cqYesNo.MatchString(plain) {
		return []string{"Sim", "Não"}
	}
	return cqOrOptions(plain)
}

// cqMarkedOptions: "a) x b) y" ou "Opção A: x, Opção B: y".
func cqMarkedOptions(s string, re *regexp.Regexp, label string) []string {
	idx := re.FindAllStringSubmatchIndex(s, -1)
	if len(idx) < 2 {
		return nil
	}
	// marcadores em sequência a partir do primeiro (a, b, c… ou 1, 2, 3…): "e)" solto no texto não vira opção
	for k, m := range idx {
		c := unicode.ToLower(rune(s[m[2]]))
		if (k == 0 && c != 'a' && c != '1') || (k > 0 && c != unicode.ToLower(rune(s[idx[k-1][2]]))+1) {
			return nil
		}
	}
	var out []string
	for k, m := range idx {
		end := len(s)
		if k+1 < len(idx) {
			end = idx[k+1][0]
		}
		key := s[m[2]:m[3]]
		body := strings.TrimSpace(s[m[1]:end])
		if k := strings.Index(body, ". "); k >= 0 {
			body = body[:k] // "C) envia livre. Recomendo A ou B": a opção acaba na frase
		}
		for prev := ""; prev != body; {
			prev = body
			body = strings.TrimRight(body, "?.;,: ")
			body = cqOrTail.ReplaceAllString(body, "")
		}
		if strings.HasPrefix(body, "(") && strings.HasSuffix(body, ")") && strings.Count(body, "(") == 1 {
			body = strings.TrimSpace(body[1 : len(body)-1])
		}
		if body == "" {
			continue
		}
		out = append(out, cqClip(strings.Replace(label, "%s", key, 1)+body, cqMaxOption))
		if len(out) >= cqMaxOptions {
			break
		}
	}
	return out
}

// cqOrOptions: "continua ou sai?", "A, B ou C?" (as partes curtas do fim da frase).
func cqOrOptions(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, `"”')*_`)
	if !strings.HasSuffix(s, "?") {
		return nil
	}
	s = strings.TrimSuffix(s, "?")
	if k := strings.LastIndexAny(s, ":;—–"); k >= 0 {
		s = s[k+1:]
	}
	parts := strings.Split(s, " ou ")
	if len(parts) != 2 {
		return nil
	}
	first, second := parts[0], strings.TrimSpace(parts[1])
	var opts []string
	if k := strings.LastIndexAny(first, "\"”»"); k >= 0 {
		_, size := utf8.DecodeRuneInString(first[k:])
		first = first[k+size:] // a linha "Co-Authored-By: Claude" continua ou sai?
	}
	if pieces := cqCommaSplit.Split(first, -1); len(pieces) > 1 {
		if cqAsking.MatchString(strings.TrimSpace(pieces[0])) {
			pieces = pieces[1:] // "Qual você escolhe, A ou B?"
		}
		short := true
		for _, p := range pieces {
			if n := len(strings.Fields(cqLeadVerb.ReplaceAllString(strings.TrimSpace(p), ""))); n == 0 || n > 4 {
				short = false
			}
		}
		if short {
			opts = append(opts, pieces[:len(pieces)-1]...)
		}
		first = pieces[len(pieces)-1]
	}
	first = strings.TrimSpace(cqLeadVerb.ReplaceAllString(strings.TrimSpace(first), ""))
	opts = append(opts, first, second)
	if len(opts) > cqMaxOptions {
		return nil
	}
	for i, o := range opts {
		o = strings.TrimSpace(cqLeadVerb.ReplaceAllString(o, ""))
		n := len(strings.Fields(o))
		if n == 0 || n > 5 {
			return nil
		}
		opts[i] = cqClip(cqCapitalize(o), cqMaxOption)
	}
	return opts
}

func cqCapitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
