package main

// hibernate_screen.go — a tela dos terminais que a janela não observa.
//
// A janela só recebe a tela de MAX_WATCH (16) terminais (frontend watchSet.ts; o Go
// também corta em 16 por página). Os outros iam com a tela "sem confirmação" e nunca
// hibernavam. Aqui o próprio Studio lê a tela de um terminal quando todas as outras
// condições já valem e só falta a tela: uma leitura pontual pela ponte
// (hub.paneContents, a mesma de "procurar também no conteúdo da tela"), com o MESMO
// critério da janela (hibScreenIdle, porte de frontend/src/lib/hibernate.ts; os dois
// lados passam pelos mesmos casos em frontend/tests/fixtures/hib_screens.json).
//
// Ritmo: no máximo uma leitura (de até hibScreenBatch terminais) a cada hibScreenGap,
// e cada terminal no máximo a cada hibScreenPaneGap. O relógio de N minutos conta com
// leituras espaçadas: a última leitura "parado" vale até uma leitura mostrar
// "ocupado" ou outra trava aparecer (aí a leitura cai e o relógio zera). Antes de
// digitar /exit, uma leitura na hora (no máximo hibReportFresh de idade) confirma.
//
// Privacidade: a tela nunca vai para log; só o resultado (parado ou não).

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	hibScreenGap     = 20 * time.Second // entre duas leituras (de qualquer terminal)
	hibScreenBatch   = 6                // terminais por leitura, no máximo
	hibScreenPaneGap = 5 * time.Minute  // cada terminal, no máximo uma vez por isto
)

// Motivos de hibBlock ligados à tela.
const (
	hibWhyNotReady   = "não está pronto"
	hibWhyNoScreen   = "sem leitura de tela"
	hibWhyScreenBusy = "tela mostra ocupado"
)

// hibScr: a última leitura da tela de um terminal.
type hibScr struct {
	At     time.Time
	Idle   bool
	Window bool // veio do relatório da janela (senão, leitura do Studio)
}

// --- critério (porte de hibernate.ts, msgQueue.ts e agents.ts) -----------------

const hibWS = `[\s\p{Z}\x{FEFF}]`

var (
	// Linha da caixa de entrada do Claude Code: "> texto" (ou "❯"), às vezes dentro de "│ … │".
	hibPromptLine = regexp.MustCompile(`^` + hibWS + `*[│|]?` + hibWS + `*[>❯]` + hibWS + `?(.*?)` + hibWS + `*[│|]?` + hibWS + `*$`)
	// Borda da caixa (───, ╭───╮, ╰───╯); a de cima pode trazer um rótulo no fim
	// ("──────── nome ─"): começa e termina na linha de borda.
	hibBorderLine = regexp.MustCompile(`^` + hibWS + `*[╭╰┌└]?[─━═]{6,}(?:.*[─━═])?[╮╯┐┘]?` + hibWS + `*$`)
	// A sugestão que o Claude mostra na caixa vazia.
	hibPlaceholder = regexp.MustCompile(`^Try "[^"]*"` + hibWS + `*$`)
	// Rodapé falando de algo em andamento ("N agents" só como contagem: não o fim de um
	// decimal nem o começo de um nome, como "Opus 5.5 agents-repo" na linha do modelo).
	hibBusyFooter = regexp.MustCompile(`(?i)(?:background|(?:^|[^\d.])\d+\s+(?:bash\s+)?(?:shells?|tasks?|agents?|subagents?)(?:$|[^\w-])|esc to interrupt|\brunning\b|in progress|\bqueued\b)`)
	// "← 4 agents": atalho para os agentes em segundo plano da máquina inteira
	// (~/.claude/jobs), o mesmo número em todas as sessões; não é trabalho desta.
	hibAgentsShortcut = regexp.MustCompile(`(?i)←\s*\d+\s+agents?(?:$|[^\w-])`)
	// Linha de subagente no painel de agentes aberto.
	hibSubagentRow = regexp.MustCompile(`(?m)^` + hibWS + `*[◯○◌]` + hibWS + `+\S`)
	// Escape inteiro (como plainText) e o começo da linha da caixa.
	hibEscape      = regexp.MustCompile("^\x1b(?:\\[([0-9;:?<=>!]*)[ -/]*([@-~])|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|[()*+][0-9A-Za-z]|[@-Z\\\\-_=>78])")
	hibPromptStart = regexp.MustCompile(`^` + hibWS + `*[│|]?` + hibWS + `*[>❯]`)
	// msgQueue.ts PROMPT_TAIL: pedido de permissão ou escolha no fim da tela.
	hibPromptTail = regexp.MustCompile(`(?i)(?:do you want to (?:proceed|make|create|run|allow|edit|apply)|would you like to (?:run|proceed|apply|make)|\(y/n\)|\[y/n\]|\ballow (?:this|once|always)\b|\bapprove\b|\bpermission (?:to|required|request)\b|\b1\.\s*yes\b|press enter to (?:confirm|continue|select)|esc to cancel|yes, and don't ask again)`)
	// agents.ts WORKING_SCREEN: turno em andamento no rodapé.
	hibWorkingScreen = regexp.MustCompile(`(?i)(?:ctrl\+c to stop|\bCalling\s+[\d.,]+\s*k?\s*tokens|\bCalling[.…]+|\bThinking[.…]+|\bGenerating[.…]+|\bEsc to (?:cancel|interrupt|stop))`)
	hibLeadSide      = regexp.MustCompile(`^` + hibWS + `*[│|]?`)
	hibTrailSide     = regexp.MustCompile(`[│|]?` + hibWS + `*$`)
	hibTrailSpace    = regexp.MustCompile(hibWS + `+$`)
	hibLineSplit     = regexp.MustCompile(`\r?\n`)
)

// hibTail: os últimos n caracteres (o JS corta por unidade UTF-16; aqui por rune).
func hibTail(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}

func hibScreenLooksLikePrompt(screen string) bool {
	return screen != "" && hibPromptTail.MatchString(hibTail(screen, 1600))
}

func hibScreenLooksWorking(screen string) bool {
	return screen != "" && hibWorkingScreen.MatchString(hibTail(screen, 2400))
}

// hibClaudeInput: o texto digitado na caixa de entrada do Claude e o rodapé abaixo dela
// (ok=false = não achou a caixa: dúvida). Igual a claudeInputText.
func hibClaudeInput(screen string) (text, footer string, ok bool) {
	if screen == "" {
		return "", "", false
	}
	lines := hibLineSplit.Split(hibTrailSpace.ReplaceAllString(screen, ""), -1)
	from := len(lines) - 24
	if from < 0 {
		from = 0
	}
	for i := len(lines) - 1; i > from; i-- {
		m := hibPromptLine.FindStringSubmatch(lines[i])
		if m == nil || !hibBorderLine.MatchString(lines[i-1]) {
			continue
		}
		text = strings.TrimSpace(m[1])
		j := i + 1
		for ; j < len(lines) && !hibBorderLine.MatchString(lines[j]); j++ {
			cont := strings.TrimSpace(hibTrailSide.ReplaceAllString(hibLeadSide.ReplaceAllString(lines[j], ""), ""))
			if cont != "" {
				text += "\n" + cont
			}
		}
		if j >= len(lines) {
			return "", "", false // sem a borda de baixo: não é a caixa
		}
		return text, strings.Join(lines[j+1:], "\n"), true
	}
	return "", "", false
}

// hibScreenIdle: a tela (texto puro) confirma que o Claude está parado, sem nada
// digitado nem nada em andamento. Igual a hibScreenIdle do frontend.
func hibScreenIdle(screen string) bool {
	if screen == "" || hibScreenLooksLikePrompt(screen) || hibScreenLooksWorking(screen) {
		return false
	}
	text, footer, ok := hibClaudeInput(screen)
	if !ok {
		return false
	}
	if text != "" && !hibPlaceholder.MatchString(text) {
		return false
	}
	return !hibFooterBusy(footer)
}

// hibFooterBusy: o rodapé abaixo da caixa fala de algo em andamento nesta sessão.
func hibFooterBusy(footer string) bool {
	return hibBusyFooter.MatchString(hibAgentsShortcut.ReplaceAllString(footer, " ")) || hibSubagentRow.MatchString(footer)
}

// hibMuted: texto "apagado". É como o Claude Code mostra, na caixa de entrada, a sugestão
// que a pessoa ainda não digitou: antes vinha esmaecida (SGR 2); a 2.1.356 manda só uma
// cor cinza (38:2::95:95:95). Mesma regra de frontend/src/lib/sgrMuted.ts.
type hibMuted struct{ faint, gray bool }

// hibIsGray: cinza de verdade, sem matiz, e longe do preto e do branco (texto normal dos temas).
func hibIsGray(r, g, b int) bool {
	lo, hi := min(r, g, b), max(r, g, b)
	return hi-lo <= 8 && lo >= 48 && hi <= 207
}

// hibIsGray256: na paleta 256, o 8 (cinza escuro) e a rampa 232-255.
func hibIsGray256(n int) bool {
	v := 8 + 10*(n-232)
	return n == 8 || (n >= 232 && n <= 255 && hibIsGray(v, v, v))
}

// hibSGRMuted: aplica um SGR (os parâmetros entre "ESC [" e "m") ao estado.
func hibSGRMuted(params string, m hibMuted) hibMuted {
	num := func(s string) int {
		n, _ := strconv.Atoi(s) // vazio = 0
		return n
	}
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		sub := strings.Split(ps[k], ":")
		n := num(sub[0])
		switch {
		case n == 0:
			m = hibMuted{}
		case n == 2:
			m.faint = true
		case n == 22:
			m.faint = false
		case n == 90:
			m.gray = true
		case n == 39 || (n >= 30 && n <= 37) || (n >= 91 && n <= 97):
			m.gray = false
		case n == 38 || n == 48 || n == 58:
			// 38:5:N, 38:2::r:g:b e 38:2:r:g:b num parâmetro só; 38;5;N e 38;2;r;g;b em vários
			c := sub[1:]
			if len(c) == 0 && k+1 < len(ps) {
				size := map[string]int{"5": 2, "2": 4}[ps[k+1]]
				end := min(k+1+size, len(ps))
				c = ps[k+1 : end]
				k += size
			}
			if n != 38 {
				continue
			}
			switch {
			case len(c) >= 2 && c[0] == "5":
				m.gray = hibIsGray256(num(c[1]))
			case len(c) >= 5 && c[0] == "2":
				m.gray = hibIsGray(num(c[2]), num(c[3]), num(c[4]))
			case len(c) == 4 && c[0] == "2":
				m.gray = hibIsGray(num(c[1]), num(c[2]), num(c[3]))
			default:
				m.gray = false
			}
		}
	}
	return m
}

// hibDropDimInput: tira o texto apagado (hibMuted) da linha da caixa de entrada: é a
// sugestão de prompt que o Claude Code mostra na caixa vazia, não texto digitado.
// O cinza só vale se vier depois do ❯: com o turno rodando, o próprio ❯ é cinza.
// Igual a hibDropDimInput do frontend.
func hibDropDimInput(raw string) string {
	lines := strings.Split(raw, "\n")
	for li, line := range lines {
		if !hibPromptStart.MatchString(ansiRe.ReplaceAllString(line, "")) {
			continue
		}
		var b strings.Builder
		var mut hibMuted
		prompt := false
		for i := 0; i < len(line); {
			if line[i] == 0x1b {
				if m := hibEscape.FindStringSubmatch(line[i:]); m != nil {
					if m[2] == "m" {
						mut = hibSGRMuted(m[1], mut)
					}
					b.WriteString(m[0])
					i += len(m[0])
					continue
				}
			}
			r, size := utf8.DecodeRuneInString(line[i:])
			if !(mut.faint || mut.gray) || !prompt || r == '\r' {
				b.WriteString(line[i : i+size])
			}
			if !prompt && (r == '>' || r == '❯') {
				prompt, mut.gray = true, false
			}
			i += size
		}
		lines[li] = b.String()
	}
	return strings.Join(lines, "\n")
}

// hibScreenPlain: o texto puro (sem escapes e sem a sugestão esmaecida da caixa) que
// vai ao critério, a partir do texto SGR da ponte.
func hibScreenPlain(sgr string) string {
	return plainText(hibDropDimInput(sgr))
}

// --- leituras ---------------------------------------------------------------

// pickReadsLocked: os terminais a ler agora (nil = nenhum): primeiro os que só esperam
// a tela, depois as releituras dos que já contam o tempo ou mostravam ocupado.
func (c *hibCoord) pickReadsLocked(now time.Time, ids []int) []int {
	if c.d.readScreens == nil || (!c.readAt.IsZero() && now.Sub(c.readAt) < hibScreenGap) {
		return nil
	}
	var first, later []int
	for _, p := range ids {
		why, ok := c.lastBlock[p]
		if !ok || c.f.Entries[p] != nil || c.reports[p].Screen {
			continue
		}
		if t, ok := c.readTry[p]; ok && now.Sub(t) < hibScreenPaneGap {
			continue
		}
		s, has := c.scr[p]
		switch {
		case why == hibWhyNoScreen:
			first = append(first, p)
		case (why == "" || why == hibWhyScreenBusy) && has && now.Sub(s.At) >= hibScreenPaneGap:
			later = append(later, p)
		}
	}
	out := append(first, later...)
	if len(out) > hibScreenBatch {
		out = out[:hibScreenBatch]
	}
	if len(out) == 0 {
		return nil
	}
	c.readAt = now
	for _, p := range out {
		c.readTry[p] = now
	}
	return out
}

// readScreens: lê fora da trava e guarda o resultado. Leitura "ocupado" zera o relógio.
func (c *hibCoord) readScreens(ids []int) {
	if c.d.readScreens == nil || len(ids) == 0 {
		return
	}
	got := c.d.readScreens(ids)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.d.now()
	for _, p := range ids {
		text, ok := got[p]
		if !ok || c.reports[p].Screen {
			continue // falhou, ou a janela já tem uma tela mais nova
		}
		c.readsN++
		idle := hibScreenIdle(hibScreenPlain(text))
		c.scr[p] = hibScr{At: now, Idle: idle}
		if !idle {
			delete(c.since, p)
		}
	}
}

// needFinalRead: antes de digitar, a tela tem de ter sido vista há no máximo
// hibReportFresh.
func (c *hibCoord) needFinalRead(pane int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.scr[pane]
	return !ok || c.d.now().Sub(s.At) > hibReportFresh
}
