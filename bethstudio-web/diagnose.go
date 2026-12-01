package main

// diagnose.go — `bethstudio-tool.exe --diagnostico [--desde 2h] [--tudo]`: junta os logs em
// ordem de hora e resume em português. Só lê arquivos da pasta de dados: não fala com o
// Studio, com o host nem com a rede, e não grava nada.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const diagnoseFlag = "--diagnostico"

// diagFiles: nome curto e arquivos (o anterior primeiro).
var diagFiles = []struct{ name, file, old string }{
	{"vida", "host-life.log", "host-life.1.log"},
	{"parada", "freeze.log", "freeze.1.log"},
	{"evento", "events.log", "events.1.log"},
	{"eco", "bridge-latency.log", "bridge-latency.1.log"},
	{"instal", "install.log", "install.1.log"},
}

type diagEntry struct {
	at   time.Time
	from string // nome curto do arquivo
	text string // a linha sem a hora
}

func parseDiagLine(from, line string) (diagEntry, bool) {
	if len(line) < len(diagStamp)+1 {
		return diagEntry{}, false
	}
	at, err := time.ParseInLocation(diagStamp, line[:len(diagStamp)], time.Local)
	if err != nil {
		return diagEntry{}, false
	}
	return diagEntry{at, from, strings.TrimSpace(line[len(diagStamp):])}, true
}

func readDiag(dir string, since time.Time) (out []diagEntry, missing []string) {
	for _, f := range diagFiles {
		found := false
		for _, name := range []string{f.old, f.file} {
			fh, err := os.Open(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			found = true
			sc := bufio.NewScanner(fh)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				if e, ok := parseDiagLine(f.name, sc.Text()); ok && !e.at.Before(since) {
					out = append(out, e)
				}
			}
			_ = fh.Close()
		}
		if !found {
			missing = append(missing, f.file)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out, missing
}

var (
	diagKVRe  = regexp.MustCompile(`\b(inicio|ms|id|pid|pane|bytes|etapa|pedido|tarefa|op)=(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3}|\S+)`)
	diagNumRe = regexp.MustCompile(`\d+`)
)

func diagKV(text string) map[string]string {
	out := map[string]string{}
	for _, m := range diagKVRe.FindAllStringSubmatch(text, -1) {
		if _, dup := out[m[1]]; !dup {
			out[m[1]] = m[2]
		}
	}
	return out
}

// afterHead: a linha sem "pid=… host_id=… papel sessao=…".
func afterHead(text string) string {
	for {
		i := strings.IndexByte(text, ' ')
		if i < 0 {
			return text
		}
		w := text[:i]
		switch {
		case strings.HasPrefix(w, "pid="), strings.HasPrefix(w, "host_id="), strings.HasPrefix(w, "sessao="),
			w == "host", w == "studio", w == "ponte", w == "pagina", w == "cli", w == "gui", strings.HasPrefix(w, "host["):
			text = strings.TrimSpace(text[i+1:])
		default:
			return text
		}
	}
}

type diagStall struct {
	start   time.Time
	ms      string
	open    bool
	first   string
	details []string
}

// diagnose escreve o resumo. Devolve quantas linhas entraram.
func diagnose(w io.Writer, dir string, since, now time.Time, all bool) int {
	entries, missing := readDiag(dir, since)
	fmt.Fprintf(w, "Diagnóstico do Beth Studio, de %s até %s\n", since.Format("2006-01-02 15:04:05"), now.Format("2006-01-02 15:04:05"))
	count := map[string]int{}
	for _, e := range entries {
		count[e.from]++
	}
	for _, f := range diagFiles {
		fmt.Fprintf(w, "  %-20s %d linhas\n", f.file, count[f.name])
	}
	if len(missing) > 0 {
		fmt.Fprintf(w, "  não existem: %s\n", strings.Join(missing, ", "))
	}

	// paradas da thread principal do host, com o que veio antes
	stalls := map[string]*diagStall{}
	var order []string
	for _, e := range entries {
		t := afterHead(e.text)
		kv := diagKV(e.text)
		switch {
		case strings.HasPrefix(t, "PARADA INICIO"):
			k := kv["pid"] + "#" + kv["id"]
			start, err := time.ParseInLocation(diagStamp, kv["inicio"], time.Local)
			if err != nil {
				start = e.at
			}
			stalls[k] = &diagStall{start: start, ms: kv["ms"] + "+", open: true, first: t}
			order = append(order, k)
		case strings.HasPrefix(t, "PARADA FIM"), strings.HasPrefix(t, "PARADA SEGUE"), strings.HasPrefix(t, "PARADA PC"):
			if s := stalls[kv["pid"]+"#"+kv["id"]]; s != nil {
				s.details = append(s.details, t)
				if strings.HasPrefix(t, "PARADA FIM") {
					s.ms, s.open = kv["ms"], false
				} else if kv["ms"] != "" && strings.HasPrefix(t, "PARADA SEGUE") {
					s.ms = kv["ms"] + "+"
				}
			}
		}
	}
	section := func(title string) { fmt.Fprintf(w, "\n%s\n", title) }
	section(fmt.Sprintf("PARADAS DO HOST: %d", len(order)))
	for i, k := range order {
		if i == 20 {
			fmt.Fprintf(w, "  … e mais %d\n", len(order)-20)
			break
		}
		s := stalls[k]
		end := ""
		if s.open {
			end = " (sem FIM: o host ainda estava parado, acabou ou foi encerrado)"
		}
		fmt.Fprintf(w, "  %s  durou %s ms%s\n    %s\n", s.start.Format(diagStamp), s.ms, end, s.first)
		for j, d := range s.details {
			if j >= 4 && j < len(s.details)-1 {
				continue
			}
			fmt.Fprintf(w, "    %s\n", d)
		}
		printBefore(w, entries, s.start)
	}

	pick := func(title string, max int, ok func(diagEntry, string) bool) {
		var hits []diagEntry
		for _, e := range entries {
			if ok(e, afterHead(e.text)) {
				hits = append(hits, e)
			}
		}
		section(fmt.Sprintf("%s: %d", title, len(hits)))
		if len(hits) > max {
			fmt.Fprintf(w, "  (as %d mais recentes)\n", max)
			hits = hits[len(hits)-max:]
		}
		for _, e := range hits {
			fmt.Fprintf(w, "  %s [%s] %s\n", e.at.Format(diagStamp), e.from, afterHead(e.text))
		}
	}
	hasAny := func(s string, parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(s, p) {
				return true
			}
		}
		return false
	}
	pick("PC OU PROCESSO INTEIRO PARADO", 20, func(e diagEntry, t string) bool {
		return e.from == "parada" && hasAny(t, "VIGIA ATRASADO", "SUSPENSO")
	})
	pick("ECO E PEDIDOS LENTOS (ponte)", 30, func(e diagEntry, t string) bool {
		return e.from == "parada" && (strings.HasPrefix(t, "ECO LENTO") || strings.HasPrefix(t, "PEDIDO "))
	})
	pick("ETAPAS LENTAS E PÁGINA", 30, func(e diagEntry, t string) bool {
		return e.from == "parada" && hasAny(t, "LENTO INICIO", "LENTO FIM", "PARADA PAGINA", "TAREFA LONGA", "WS LENTO", "WS SEM RESPOSTA") && !strings.HasPrefix(t, "ECO ")
	})
	pick("INÍCIOS, SAÍDAS E QUEDAS", 40, func(e diagEntry, t string) bool {
		if e.from == "evento" {
			return strings.HasPrefix(t, "INICIO ") || strings.HasPrefix(t, "FIM limpo") || strings.HasPrefix(t, "PONTE ")
		}
		return e.from == "vida" && hasAny(t, "host exiting", "host started", "NATIVE FAULT", "panic:", "ExitProcess called", "Studio aberto", "Studio encerrado", "Studio iniciado",
			"host ausente", "host iniciado", "código de saída", "session is ending", "não saiu de forma limpa", "caiu")
	})
	pick("RESTAURAÇÕES", 80, func(e diagEntry, t string) bool {
		return (e.from == "evento" && strings.HasPrefix(t, "RESTAURA")) || (e.from == "vida" && hasAny(t, "restaura", "recriando", "receita"))
	})
	pick("ARQUIVOS SUMIDOS OU ILEGÍVEIS", 30, func(e diagEntry, t string) bool {
		return (e.from == "instal" && hasAny(t, "FALTANDO", "sumiu")) || hasAny(t, "ilegível", "ERRO gravacao", "ERRO leitura")
	})

	// erros iguais numa linha só
	type group struct {
		n           int
		first, last time.Time
		text        string
	}
	groups := map[string]*group{}
	var keys []string
	for _, e := range entries {
		t := afterHead(e.text)
		if e.from != "evento" || !strings.HasPrefix(t, "ERRO ") {
			continue
		}
		k := diagNumRe.ReplaceAllString(t, "#")
		g := groups[k]
		if g == nil {
			g = &group{first: e.at, text: t}
			groups[k] = g
			keys = append(keys, k)
		}
		g.n++
		g.last = e.at
	}
	section(fmt.Sprintf("ERROS: %d tipos", len(keys)))
	sort.SliceStable(keys, func(i, j int) bool { return groups[keys[i]].n > groups[keys[j]].n })
	for i, k := range keys {
		if i == 30 {
			break
		}
		g := groups[k]
		fmt.Fprintf(w, "  %dx de %s a %s  %s\n", g.n, g.first.Format("15:04:05"), g.last.Format("15:04:05"), g.text)
	}

	if all {
		section("LINHA DO TEMPO")
		for _, e := range entries {
			fmt.Fprintf(w, "  %s [%s] %s\n", e.at.Format(diagStamp), e.from, e.text)
		}
	}
	return len(entries)
}

// printBefore: as últimas ações e eventos nos 60 s antes de uma parada.
func printBefore(w io.Writer, entries []diagEntry, start time.Time) {
	var before []diagEntry
	for _, e := range entries {
		if e.at.After(start) {
			break
		}
		if start.Sub(e.at) > time.Minute {
			continue
		}
		t := afterHead(e.text)
		life := e.from == "vida" && !strings.HasPrefix(t, "alive ")
		if life || (e.from == "evento" && !strings.HasPrefix(t, "ERRO ")) || strings.HasPrefix(t, "LENTO") || strings.HasPrefix(t, "VIGIA") {
			before = append(before, e)
		}
	}
	if len(before) > 6 {
		before = before[len(before)-6:]
	}
	if len(before) == 0 {
		fmt.Fprintln(w, "    antes (60 s): nenhuma ação registrada")
		return
	}
	fmt.Fprintln(w, "    antes (60 s):")
	for _, e := range before {
		fmt.Fprintf(w, "      %s [%s] %s\n", e.at.Format(diagStamp), e.from, afterHead(e.text))
	}
}

// diagnoseMain: argumentos depois de --diagnostico.
func diagnoseMain(args []string, w io.Writer) int {
	since, all := 2*time.Hour, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--tudo":
			all = true
		case args[i] == "--desde" && i+1 < len(args):
			d, err := time.ParseDuration(args[i+1])
			if err != nil || d <= 0 {
				fmt.Fprintln(w, "--desde quer um tempo como 30m, 2h ou 48h")
				return 2
			}
			since = d
			i++
		default:
			fmt.Fprintln(w, "uso: bethstudio-tool.exe --diagnostico [--desde 2h] [--tudo]")
			return 2
		}
	}
	dir := dataDir()
	if dir == "" {
		fmt.Fprintln(w, "não achei a pasta de dados do Beth Studio")
		return 1
	}
	now := time.Now()
	diagnose(w, dir, now.Add(-since), now, all)
	return 0
}
