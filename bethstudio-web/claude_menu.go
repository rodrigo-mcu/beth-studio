package main

// claude_menu.go — o detector de menus do Claude Code (o /mcp, /model, /config, /theme,
// /memory, /permissions, a pergunta de seleção AskUserQuestion, o pedido de permissão,
// a confiança na pasta…). Lê a tela da ponte e devolve o menu que está nela, ou nil.
//
// Como o Claude Code desenha um menu (telas reais em testdata/claude_menu_screens.json):
//   - a caixa de entrada (❯ entre as bordas ─) some enquanto o menu está aberto;
//   - a opção do cursor começa com "❯ " e vem na cor de destaque (o ❯ e o texto);
//     as outras ficam na mesma coluna do texto, sem o ❯;
//   - um ✔/✘ na frente de todas (status no /mcp) ou só da atual (no /theme, as outras
//     ficam 2 colunas para dentro);
//   - linhas mais para dentro continuam a opção de cima (descrição);
//   - grupos com título em negrito (/mcp: "User MCPs", "claude.ai");
//   - aviso que não é opção, todo na cor apagada do rodapé (/config: "Thinking can't…");
//   - pergunta longa (AskUserQuestion, visto na 2.1.358): cada linha com a barra "│";
//   - múltipla escolha: "1. [ ] Rótulo", e embaixo um botão sem número ("Next"/"Submit")
//     alinhado com o texto das opções; com o cursor nele a linha é "❯    Next";
//   - "↓ 15 more" / "↑ 3 more" quando a lista rola;
//   - rodapé "↑/↓ to navigate · enter to select · esc to cancel".
// O histórico da conversa também tem linhas "❯ /model" (o que a pessoa digitou): vale a
// última linha com o ❯ destacado.

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	claudeMenuCursor  = regexp.MustCompile(`^(\s*)❯( +)(\S.*)$`)
	claudeMenuFooter  = regexp.MustCompile(`(?i)(?:to navigate|enter to|to select|to confirm|esc to|to cancel|to go back|to close)`)
	claudeMenuMore    = regexp.MustCompile(`^\s*([↑↓])\s*(\d+)\s+more\b`)
	claudeMenuNumber  = regexp.MustCompile(`^(\d{1,2})\.\s+(.*)$`)
	claudeMenuCheck   = regexp.MustCompile(`^\[.\]\s`)
	claudeMenuColumns = regexp.MustCompile(`\s{2,}`)
	claudeMenuRule    = regexp.MustCompile(`^\s*[─━═╌┄]{6,}`)
	claudeMenuPerm    = regexp.MustCompile(`(?i)do you want to (?:proceed|make|create|run|allow|edit|apply|overwrite)|would you like to`)
)

// glifos de estado na frente da opção (✔ conectado, ✘ falhou, ⚠ falta entrar, ● ○ ☐ ☑ marcadores)
const claudeMenuGlyphs = "✔✓✗✘⚠●○◉◯☐☑☒■□"

func claudeMenuDetect(sgr string) *agentMenu {
	lines := parseScreenCells(sgr)
	if len(lines) == 0 {
		return nil
	}
	plain := make([]string, len(lines))
	for i, l := range lines {
		plain[i] = l.text()
	}
	// caixa de entrada à vista: não há menu (a lista do "/" que abre embaixo dela também não é)
	if _, _, ok := hibClaudeInput(strings.Join(plain, "\n")); ok {
		return nil
	}
	sel := -1
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-60; i-- {
		cur := claudeMenuCursor.FindStringSubmatch(plain[i])
		if cur == nil || (len(cur[2]) > 1 && !cursorHighlighted(lines[i])) {
			continue // recuado só vale como o botão da múltipla escolha, que vem destacado
		}
		if sel < 0 {
			sel = i // a última, se nenhuma estiver destacada
		}
		if cursorHighlighted(lines[i]) {
			sel = i
			break
		}
	}
	if sel < 0 {
		return nil
	}
	cm := claudeMenuCursor.FindStringSubmatch(plain[sel])
	col := len([]rune(cm[1]))
	t := col + 2
	glyph := startsWithGlyph(cm[3])

	// rodapé: a primeira linha abaixo que fala das teclas; a cor dele é a "apagada"
	footer, subtle := "", ""
	footerAt := len(lines)
	for i := sel + 1; i < len(lines); i++ {
		if claudeMenuFooter.MatchString(plain[i]) && lines[i].indent() < t {
			footer = strings.TrimSpace(plain[i])
			if c, ok := lines[i].firstCell(); ok {
				subtle = c.fg
			}
			footerAt = i
			break
		}
	}

	inBlock := func(i int) bool {
		ind := lines[i].indent()
		if ind < 0 {
			return true
		}
		if claudeMenuRule.MatchString(plain[i]) {
			return false
		}
		return ind >= t
	}
	top := sel
	for blank := 0; top-1 >= 0 && inBlock(top-1); top-- {
		if lines[top-1].indent() < 0 {
			if blank++; blank > 1 {
				break
			}
		} else {
			blank = 0
		}
	}
	bottom := sel
	for blank := 0; bottom+1 < footerAt && inBlock(bottom+1); bottom++ {
		if lines[bottom+1].indent() < 0 {
			if blank++; blank > 1 {
				break
			}
		} else {
			blank = 0
		}
	}

	m := &agentMenu{Selected: -1}
	notes := map[int]bool{}
	group := ""
	var last *agentMenuOption
	for i := top; i <= bottom; i++ {
		ind := lines[i].indent()
		if ind < 0 {
			continue
		}
		txt := strings.TrimSpace(plain[i])
		if mm := claudeMenuMore.FindStringSubmatch(txt); mm != nil {
			n, _ := strconv.Atoi(mm[2])
			if mm[1] == "↓" {
				m.MoreBelow = n
			} else {
				m.MoreAbove = n
			}
			last = nil
			continue
		}
		if i == sel {
			txt = strings.TrimSpace(cm[3])
		}
		// botão da múltipla escolha: sem número, na coluna do texto depois do "4. "
		button := last != nil && last.Num > 0 && claudeMenuCheck.MatchString(last.Label) && ind == t+3
		option := i == sel || ind == t || (glyph && ind == t+2) || button
		if !option {
			if last != nil && ind > t {
				last.Detail = joinDetail(last.Detail, txt)
			}
			continue
		}
		if i != sel && !button {
			if c, ok := lines[i].firstCell(); ok && c.bold && !claudeMenuNumber.MatchString(txt) {
				group = txt // título de grupo
				last = nil
				continue
			}
		}
		o := splitMenuOption(txt)
		if i != sel && o.Num == 0 && subtle != "" && lines[i].allFg(subtle) && o.Detail == "" {
			notes[len(m.Options)] = true // talvez aviso (veja abaixo)
		}
		o.Group = group
		if o.Num > 0 {
			m.Numbered = true
		}
		if i == sel {
			m.Selected = len(m.Options)
		}
		m.Options = append(m.Options, o)
		last = &m.Options[len(m.Options)-1]
	}
	m.dropNotes(notes)
	if m.Selected < 0 || len(m.Options) < 2 {
		return nil
	}
	m.Title, m.Question, m.Context = claudeMenuHeader(lines, plain, top)
	// sem rodapé nem números só a tela de conta (account_copy.go), que vem sem rodapé, e o
	// menu de limite (limit_continue.go)
	if _, limit := claudeLimitMenu(m); footer == "" && !m.Numbered && !limit && !claudeAccountMenu(m) {
		return nil
	}
	m.Hint = footer
	m.Kind = "menu"
	if claudeMenuPerm.MatchString(m.Question) || claudeMenuPerm.MatchString(m.Title) {
		m.Kind = "permission"
	}
	claudePermission(m, lines, plain, top, sel) // agent_permission.go
	return m
}

// cursorHighlighted: o ❯ tem cor e a mesma cor volta no texto da opção (o cursor de
// verdade). O ❯ do histórico e o de um item ligado (/memory "❯ Auto-memory on") não.
func cursorHighlighted(l scrLine) bool {
	at := -1
	for i, c := range l {
		if c.r == '❯' {
			at = i
			break
		}
	}
	if at < 0 || l[at].fg == "" {
		return false
	}
	for _, c := range l[at+1:] {
		if c.r != ' ' && c.fg == l[at].fg {
			return true
		}
	}
	return false
}

func startsWithGlyph(s string) bool {
	r := []rune(s)
	return len(r) >= 2 && strings.ContainsRune(claudeMenuGlyphs, r[0]) && r[1] == ' '
}

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}

// splitMenuOption: "2.  Opus 5.5 ✔             For complex work" -> número 2,
// rótulo "Opus 5.5 ✔", detalhe "For complex work".
func splitMenuOption(txt string) agentMenuOption {
	var o agentMenuOption
	if m := claudeMenuNumber.FindStringSubmatch(txt); m != nil {
		o.Num, _ = strconv.Atoi(m[1])
		txt = m[2]
	}
	parts := claudeMenuColumns.Split(strings.TrimSpace(txt), -1)
	label := parts[0]
	rest := parts[1:]
	// "▸   More models": o glifo sozinho não é o rótulo
	if len([]rune(label)) <= 2 && len(rest) > 0 {
		label = label + " " + rest[0]
		rest = rest[1:]
	}
	o.Label = label
	o.Detail = strings.Join(rest, " · ")
	return o
}

// claudeMenuHeader: o que vem acima das opções até a borda: título (a primeira linha
// em negrito, ou a primeira linha), a pergunta (linha terminada em "?") e o resto
// (o comando do pedido de permissão, o status do servidor no /mcp).
func claudeMenuHeader(lines []scrLine, plain []string, top int) (title, question string, context []string) {
	start := top
	for start > 0 && top-start < 14 {
		if claudeMenuRule.MatchString(plain[start-1]) && !strings.ContainsAny(strings.TrimSpace(plain[start-1]), "╌┄") {
			break
		}
		start--
	}
	var rest, quote []string
	for i := start; i < top; i++ {
		txt := strings.TrimSpace(plain[i])
		if q, ok := strings.CutPrefix(txt, "│"); ok && !strings.HasSuffix(q, "│") {
			quote = append(quote, strings.TrimSpace(q)) // pergunta longa, quebrada em linhas
			continue
		}
		if txt == "" || claudeMenuRule.MatchString(plain[i]) || strings.HasPrefix(txt, "⌕") {
			continue
		}
		if title == "" {
			if c, ok := lines[i].firstCell(); ok && c.bold {
				title = txt
				continue
			}
		}
		rest = append(rest, txt)
	}
	if title == "" && len(rest) > 0 {
		title, rest = rest[0], rest[1:]
	}
	question = strings.Join(strings.Fields(strings.Join(quote, " ")), " ")
	for i := len(rest) - 1; i >= 0 && question == ""; i-- {
		if strings.HasSuffix(rest[i], "?") {
			question = rest[i]
			rest = append(rest[:i:i], rest[i+1:]...)
			break
		}
	}
	size := 0
	for _, r := range rest {
		if len(context) >= 8 || size+len(r) > 600 {
			break
		}
		context = append(context, r)
		size += len(r)
	}
	return title, question, context
}

// dropNotes: linha toda na cor apagada do rodapé, sem coluna de valor, numa lista em que
// as opções têm valor (/config: "Thinking can't be turned off…") é aviso, não opção. Numa
// lista sem valores (/theme deixa algumas opções apagadas) fica.
func (m *agentMenu) dropNotes(notes map[int]bool) {
	if len(notes) == 0 {
		return
	}
	withDetail := 0
	for _, o := range m.Options {
		if o.Detail != "" {
			withDetail++
		}
	}
	if withDetail*2 < len(m.Options) {
		return
	}
	kept := m.Options[:0]
	sel := -1
	for i, o := range m.Options {
		if notes[i] {
			continue
		}
		if i == m.Selected {
			sel = len(kept)
		}
		kept = append(kept, o)
	}
	m.Options, m.Selected = kept, sel
}
