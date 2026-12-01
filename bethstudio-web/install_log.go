package main

// install_log.go — registro do que acontece com os arquivos da instalação e
// com o próprio Studio, para achar a causa quando algo some.
//
// Em 2026-12-01 o bethstudio-web.exe e os atalhos sumiram de um dia para o
// outro e nenhum log dizia quando. A causa estava no antivírus (Kaspersky,
// PDM:Trojan.Win32.Generic na cópia .running, aplicada no boot), mas só deu
// para provar pelos arquivos dele. Agora o Studio grava em install.log
// (%APPDATA%\bethstudio, 512 KB e um arquivo anterior):
//
//   - cada cópia antiga apagada pela limpeza, com caminho, tamanho e data;
//   - a troca de bethstudio-host.exe.new (applyPendingHostFiles);
//   - os programas da pasta (nome, tamanho, data) ao abrir, e o que mudou ou
//     FALTA em cada rodada da limpeza (a cada 30 min, a mesma leitura da
//     pasta: sem varredura nova);
//   - se os atalhos BethStudio.lnk existem, e quando aparecem ou somem.
//
// No host-life.log entram o início do Studio (versão, build, exe) e a saída,
// com o motivo. Nada de conteúdo de terminal, linha de comando ou segredo.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const installLogMax = 512 << 10

var installLogMu sync.Mutex

// installLogTo acrescenta uma linha a <dir>\install.log, girando para
// install.1.log quando passa de installLogMax.
func installLogTo(dir, msg string, now time.Time) {
	if dir == "" {
		return
	}
	installLogMu.Lock()
	defer installLogMu.Unlock()
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "install.log")
	if st, err := os.Stat(p); err == nil && st.Size() > installLogMax {
		_ = os.Remove(filepath.Join(dir, "install.1.log"))
		_ = os.Rename(p, filepath.Join(dir, "install.1.log"))
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintln(f, lifeLine(now, os.Getpid(), msg))
}

func installLog(msg string) { installLogTo(dataDir(), msg, time.Now()) }

// --- programas da pasta ------------------------------------------------------

// installPrograms: o que tem de estar na pasta do Studio instalado.
var installPrograms = []string{
	"bethstudio-web.exe", "bethstudio.exe", "bethstudio-host.exe",
	"bethstudio-tool.exe", "conpty.dll", "OpenConsole.exe",
}

type instStamp struct {
	Size int64
	Mod  time.Time
}

func (s instStamp) String() string {
	return fmt.Sprintf("%d bytes, %s", s.Size, s.Mod.Format("2006-01-02 15:04:05"))
}

// installInventory: os programas de installPrograms presentes em dir, mais
// qualquer bethstudio-* (cópias, .new, ponte do Linux).
func installInventory(dir string) map[string]instStamp {
	out := map[string]instStamp{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	want := map[string]bool{}
	for _, n := range installPrograms {
		want[strings.ToLower(n)] = true
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		low := strings.ToLower(e.Name())
		if !want[low] && !strings.HasPrefix(low, "bethstudio") {
			continue
		}
		if info, err := e.Info(); err == nil {
			out[e.Name()] = instStamp{Size: info.Size(), Mod: info.ModTime()}
		}
	}
	return out
}

// inventoryText: uma linha com os programas e os que faltam.
func inventoryText(inv map[string]instStamp) string {
	var parts []string
	for _, n := range installPrograms {
		if s, ok := inv[n]; ok {
			parts = append(parts, n+" ("+s.String()+")")
		} else {
			parts = append(parts, n+" FALTANDO")
		}
	}
	return strings.Join(parts, "; ")
}

// inventoryDiff: o que apareceu, mudou ou sumiu entre duas leituras.
func inventoryDiff(prev, cur map[string]instStamp) []string {
	var out []string
	names := map[string]bool{}
	for n := range prev {
		names[n] = true
	}
	for n := range cur {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	for _, n := range sorted {
		a, had := prev[n]
		b, has := cur[n]
		switch {
		case had && !has:
			out = append(out, fmt.Sprintf("sumiu %s (era %s)", n, a))
		case !had && has:
			out = append(out, fmt.Sprintf("apareceu %s (%s)", n, b))
		case a.Size != b.Size || !a.Mod.Equal(b.Mod):
			out = append(out, fmt.Sprintf("mudou %s (%s -> %s)", n, a, b))
		}
	}
	return out
}

// --- atalhos -----------------------------------------------------------------

// shortcutPaths: onde o instalador (bethstudio-setup) cria BethStudio.lnk.
func shortcutPaths() map[string]string {
	out := map[string]string{}
	if up := os.Getenv("USERPROFILE"); up != "" {
		out["Área de Trabalho"] = filepath.Join(up, "Desktop", "BethStudio.lnk")
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		out["Menu Iniciar"] = filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "BethStudio.lnk")
	}
	return out
}

func shortcutState(paths map[string]string) map[string]bool {
	out := map[string]bool{}
	for k, p := range paths {
		st, err := os.Stat(p)
		out[k] = err == nil && st.Mode().IsRegular()
	}
	return out
}

func shortcutText(paths map[string]string, st map[string]bool) string {
	keys := make([]string, 0, len(paths))
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		v := "não existe"
		if st[k] {
			v = "existe"
		}
		parts = append(parts, fmt.Sprintf("%s %s (%s)", k, v, paths[k]))
	}
	return strings.Join(parts, "; ")
}

func shortcutDiff(paths map[string]string, prev, cur map[string]bool) []string {
	var out []string
	keys := make([]string, 0, len(paths))
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if prev[k] && !cur[k] {
			out = append(out, fmt.Sprintf("atalho sumiu: %s (%s)", k, paths[k]))
		} else if !prev[k] && cur[k] {
			out = append(out, fmt.Sprintf("atalho apareceu: %s (%s)", k, paths[k]))
		}
	}
	return out
}

// installWatch: as leituras anteriores, para registrar só o que mudou.
type installWatch struct {
	dir       string
	logf      func(string)
	inv       map[string]instStamp
	shortcuts map[string]bool
	paths     map[string]string
	kept      string // as cópias em uso da última rodada
}

// round: uma rodada (abertura ou a cada 30 min). A primeira registra o
// estado inteiro; as outras, só o que mudou.
func (w *installWatch) round() {
	inv := installInventory(w.dir)
	sc := shortcutState(w.paths)
	if w.inv == nil {
		w.logf("pasta " + w.dir + ": " + inventoryText(inv))
		w.logf("atalhos: " + shortcutText(w.paths, sc))
	} else {
		for _, l := range inventoryDiff(w.inv, inv) {
			w.logf("pasta " + w.dir + ": " + l)
		}
		for _, l := range shortcutDiff(w.paths, w.shortcuts, sc) {
			w.logf(l)
		}
	}
	w.inv, w.shortcuts = inv, sc

	removed, kept := cleanStaleCopiesReport(w.dir)
	for _, r := range removed {
		w.logf("limpeza: apagada " + r + " (cópia antiga da instalação, fora de uso)")
	}
	if k := strings.Join(kept, ", "); k != w.kept {
		if k != "" {
			w.logf("limpeza: em uso, ficam para a próxima rodada: " + k)
		}
		w.kept = k
	}
	if len(removed) > 0 {
		// o que a limpeza apagou não é "sumiu" na próxima rodada
		w.inv = installInventory(w.dir)
	}
}

// --- vida do Studio ----------------------------------------------------------

var studioExitReason atomic.Value // string

// setStudioExitReason: quem pediu a saída (bandeja, reinício, Encerrar tudo).
func setStudioExitReason(r string) { studioExitReason.Store(r) }

func studioExitText(uptime time.Duration) string {
	r, _ := studioExitReason.Load().(string)
	if r == "" {
		r = "a janela fechou sem pedido da bandeja (Windows encerrando a sessão, ou o processo pedido para sair)"
	}
	return fmt.Sprintf("Studio encerrando: %s; aberto havia %s", r, uptime.Round(time.Second))
}

// studioStartText: versão, build e o exe, para saber qual Studio rodou.
func studioStartText() string {
	exe, _ := os.Executable()
	mod := ""
	if st, err := os.Stat(exe); err == nil {
		mod = st.ModTime().Format("2006-01-02 15:04:05")
	}
	b := buildTime
	if b == "" {
		b = "?"
	}
	return fmt.Sprintf("Studio iniciado: versão %s, commit %s, build %s, %s (arquivo de %s), pai pid %d", appVersion, studioCommit(), b, exe, mod, os.Getppid())
}

// studioCommit: o commit gravado pelo go build (vcs.revision), 8 dígitos,
// com "+mudanças" se a árvore tinha alterações. "?" fora de um repositório.
func studioCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "?"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "?"
	}
	if len(rev) > 8 {
		rev = rev[:8]
	}
	if dirty {
		rev += "+mudanças"
	}
	return rev
}
