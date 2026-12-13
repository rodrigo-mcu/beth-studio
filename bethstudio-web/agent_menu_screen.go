package main

// agent_menu_screen.go — a tela da ponte (texto com escapes SGR) em células com cor e
// negrito, para os detectores de menu (claude_menu.go) saberem o que está destacado,
// o que é título (negrito) e o que é texto apagado (a cor do rodapé).

import (
	"strings"
	"unicode/utf8"
)

type scrCell struct {
	r    rune
	bold bool
	fg   string // "" = cor padrão
}

type scrLine []scrCell

func (l scrLine) text() string {
	var b strings.Builder
	for _, c := range l {
		b.WriteRune(c.r)
	}
	return strings.TrimRight(b.String(), " \t ")
}

// indent: colunas em branco no começo (linha vazia = -1).
func (l scrLine) indent() int {
	for i, c := range l {
		if c.r != ' ' && c.r != ' ' {
			return i
		}
	}
	return -1
}

// firstCell: a primeira célula com texto.
func (l scrLine) firstCell() (scrCell, bool) {
	if i := l.indent(); i >= 0 {
		return l[i], true
	}
	return scrCell{}, false
}

// allFg: todo o texto da linha está na cor fg.
func (l scrLine) allFg(fg string) bool {
	seen := false
	for _, c := range l {
		if c.r == ' ' || c.r == ' ' {
			continue
		}
		if c.fg != fg {
			return false
		}
		seen = true
	}
	return seen
}

// parseScreenCells: o texto da ponte em linhas de células. Só SGR muda o estado; o
// resto dos escapes (OSC de link, troca de conjunto de caracteres) some.
func parseScreenCells(sgr string) []scrLine {
	var lines []scrLine
	var cur scrLine
	bold := false
	fg := ""
	for i := 0; i < len(sgr); {
		ch := sgr[i]
		if ch == 0x1b {
			m := hibEscape.FindStringSubmatchIndex(sgr[i:])
			if m == nil {
				i++
				continue
			}
			if m[4] >= 0 && sgr[i+m[4]:i+m[5]] == "m" {
				params := ""
				if m[2] >= 0 {
					params = sgr[i+m[2] : i+m[3]]
				}
				bold, fg = applySGR(params, bold, fg)
			}
			i += m[1]
			continue
		}
		if ch == '\n' {
			lines = append(lines, cur)
			cur = nil
			i++
			continue
		}
		if ch < 0x20 || ch == 0x7f {
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(sgr[i:])
		cur = append(cur, scrCell{r: r, bold: bold, fg: fg})
		i += n
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

// applySGR: negrito e cor do texto depois de "ESC [ params m" (aceita ; e :).
func applySGR(params string, bold bool, fg string) (bool, string) {
	if params == "" {
		return false, ""
	}
	toks := strings.Split(params, ";")
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if strings.Contains(t, ":") { // 38:2::r:g:b, 4:3 …
			sub := strings.Split(t, ":")
			if sub[0] == "38" {
				fg = "rgb" + strings.Join(sub[1:], ",")
			}
			continue
		}
		switch t {
		case "", "0":
			bold, fg = false, ""
		case "1":
			bold = true
		case "22":
			bold = false
		case "39":
			fg = ""
		case "38", "48":
			if i+1 < len(toks) {
				switch toks[i+1] {
				case "5":
					if t == "38" && i+2 < len(toks) {
						fg = "p" + toks[i+2]
					}
					i += 2
				case "2":
					if t == "38" && i+4 < len(toks) {
						fg = "rgb" + strings.Join([]string{"", toks[i+2], toks[i+3], toks[i+4]}, ",")
					}
					i += 4
				}
			}
		default:
			if len(t) == 2 && (t[0] == '3' || t[0] == '9') && t[1] >= '0' && t[1] <= '7' {
				fg = "c" + t
			}
		}
	}
	return bold, fg
}
