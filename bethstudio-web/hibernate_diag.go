package main

// hibernate_diag.go — por que nenhum terminal hiberna: o resumo dos bloqueios da
// regra (hibBlock e hibDeepBlock), por motivo, no events.log (1 min depois de ligar e
// a cada 10 min) e em Configurações (GET /api/hibernate, campos blocks e diag).
//
// Privacidade: só números, motivos e nomes de processo (sem argumentos); nada de
// tela, conversa, caminho nem comando.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	hibSumFirst = time.Minute      // primeiro resumo depois de ligar
	hibSumEvery = 10 * time.Minute // e depois, a cada isto
)

// hibSumPane: um terminal com agente (ou com hibernação em curso) no último giro.
type hibSumPane struct {
	Block       string        // motivo de hibBlock ("" = as condições baratas valem)
	Kids        []string      // filhos ativos, quando Block == "filhos ativos"
	Deep        string        // motivo da última conferência funda ("" = não conferido ou passou)
	Counting    time.Duration // > 0 = contando o tempo parado há isto
	Hibernating bool          // hibernado ou a caminho (saindo, voltando, aviso de falha)
}

// hibSummary: o resumo para o log e para a janela.
type hibSummary struct {
	Terminals  int `json:"terminals"`
	Agents     int `json:"agents"`
	OK         int `json:"ok"`
	Counting   int `json:"counting"`
	OldestMin  int `json:"oldest_min"`
	InHib      int `json:"in_hibernation"`
	ReportAgeS int `json:"report_age_s"` // relatório mais novo da janela (-1 = nunca)
	ProcAgeS   int `json:"proc_age_s"`   // leitura de processos (-1 = nunca)
	// ScreenReads: telas lidas pelo próprio Studio (terminais que a janela não observa)
	// desde que ele abriu; o motivo "sem leitura de tela" é a fila delas, e "tela mostra
	// ocupado" é uma leitura (da janela ou do Studio) que viu o Claude trabalhando.
	ScreenReads int            `json:"screen_reads"`
	Blocks      map[string]int `json:"-"`
	Kids        map[string]int `json:"kids,omitempty"`
	Deep        map[string]int `json:"deep,omitempty"`
}

var (
	hibKidName  = regexp.MustCompile(`^[a-z0-9._+-]{1,40}$`)
	hibFlagName = regexp.MustCompile(`^-{1,2}[a-z][a-z0-9-]{0,40}$`)
)

// hibReasonKey: o motivo sem o que veio da linha de comando. O nome de uma opção do
// claude fica (diz qual opção segura); qualquer outra coisa sai.
func hibReasonKey(r string) string {
	for _, sep := range []string{": ", " em "} {
		if i := strings.LastIndex(r, sep); i > 0 {
			if tail := r[i+len(sep):]; strings.HasPrefix(tail, "-") || sep == ": " {
				if hibFlagName.MatchString(tail) {
					return r
				}
				return r[:i]
			}
		}
	}
	return r
}

func hibSummarize(terminals, agents int, panes []hibSumPane) hibSummary {
	s := hibSummary{Terminals: terminals, Agents: agents, ReportAgeS: -1, ProcAgeS: -1,
		Blocks: map[string]int{}, Kids: map[string]int{}, Deep: map[string]int{}}
	for _, p := range panes {
		switch {
		case p.Hibernating:
			s.InHib++
		case p.Block != "":
			s.Blocks[hibReasonKey(p.Block)]++
			if p.Block == "filhos ativos" {
				for _, k := range p.Kids {
					if !hibKidName.MatchString(k) {
						k = "outro"
					}
					s.Kids[k]++
				}
			}
		default:
			s.OK++
			if p.Counting > 0 {
				s.Counting++
				if m := int(p.Counting / time.Minute); m > s.OldestMin {
					s.OldestMin = m
				}
			}
			if p.Deep != "" {
				s.Deep[hibReasonKey(p.Deep)]++
			}
		}
	}
	return s
}

// hibCountsText: "a=3 b=1", do maior para o menor.
func hibCountsText(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, m[k])
	}
	return strings.Join(parts, " ")
}

// line: a linha do events.log.
func (s hibSummary) line() string {
	age := func(n int) string {
		if n < 0 {
			return "nunca"
		}
		return fmt.Sprint(n)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "HIBERNA resumo terminais=%d com_agente=%d candidatos_ok=%d contando=%d contando_mais_antigo_min=%d hibernados=%d janela_relatou_ha_s=%s processos_ha_s=%s leituras_tela=%d",
		s.Terminals, s.Agents, s.OK, s.Counting, s.OldestMin, s.InHib, age(s.ReportAgeS), age(s.ProcAgeS), s.ScreenReads)
	if len(s.Blocks) == 0 {
		b.WriteString(" bloqueios: nenhum")
	} else {
		b.WriteString(" bloqueios: " + hibCountsText(s.Blocks))
	}
	if len(s.Kids) > 0 {
		b.WriteString(" | filhos: " + hibCountsText(s.Kids))
	}
	if len(s.Deep) > 0 {
		b.WriteString(" | fundo: " + hibCountsText(s.Deep))
	}
	return b.String()
}

// summaryLocked: o resumo do último giro de considerLocked.
func (c *hibCoord) summaryLocked(now time.Time, panes map[int]hibPaneMeta) hibSummary {
	var list []hibSumPane
	for pane, why := range c.lastBlock {
		p := hibSumPane{Block: why}
		if why == "filhos ativos" {
			p.Kids = c.procs[pane].BusyKids
		}
		if why == "" {
			if s, ok := c.since[pane]; ok {
				p.Counting = now.Sub(s)
				if p.Counting <= 0 {
					p.Counting = time.Nanosecond
				}
			}
			p.Deep = c.deepWhy[pane]
		}
		list = append(list, p)
	}
	for range c.f.Entries {
		list = append(list, hibSumPane{Hibernating: true})
	}
	s := hibSummarize(len(panes), len(c.procs), list)
	var newest time.Time
	for _, t := range c.repAt {
		if t.After(newest) {
			newest = t
		}
	}
	if !newest.IsZero() {
		s.ReportAgeS = int(now.Sub(newest) / time.Second)
	}
	if !c.procsAt.IsZero() {
		s.ProcAgeS = int(now.Sub(c.procsAt) / time.Second)
	}
	s.ScreenReads = c.readsN
	return s
}

// summaryTickLocked: grava o resumo 1 min depois de ligar e depois a cada 10 min.
func (c *hibCoord) summaryTickLocked(now time.Time, panes map[int]hibPaneMeta) {
	switch {
	case c.sumNext.IsZero():
		c.sumNext = now.Add(hibSumFirst)
	case !now.Before(c.sumNext):
		c.sumNext = now.Add(hibSumEvery)
		c.d.logf("%s", c.summaryLocked(now, panes).line())
	}
}
