package main

// stale_copies.go — apaga as cópias antigas dos programas que a instalação
// deixa na pasta do Studio (C:\Users\Public\BethStudio).
//
// Para instalar sem derrubar o host, o setup (place_extracted em
// bethstudio-setup, patch 0128) e a instalação à mão renomeiam o exe em uso
// para "<nome>.<unix>.running" e põem o novo no lugar. Uma ferramenta que se
// renomeia em uso fica como "<nome>.exe.old". Essas cópias acumulavam (76 em
// 2026-11-29, uma delas marcada pelo antivírus). O Studio apaga as que não
// estão em uso ao abrir e a cada 30 min. Um exe em uso não pode ser apagado
// no Windows: o erro é ignorado e a cópia sai numa próxima rodada.
//
// 2026-12-01: a ponte do Linux (bethstudio-ponte-linux-amd64, sem .exe) também
// é trocada por cópia .running e acumulava 7 cópias; agora entra na limpeza.
// Cada arquivo apagado vai para o install.log (install_log.go).

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// staleCopyRe: só os nomes que a instalação cria. Nada fora disto é tocado
// (nem .bak, que guarda o host anterior de propósito, nem .new).
var staleCopyRe = regexp.MustCompile(`(?i)^(?:(?:bethstudio(?:-[a-z]+)*\.exe|bethstudio-ponte-linux-(?:amd64|arm64)|openconsole\.exe|conpty\.dll)\.\d+\.running|bethstudio(?:-[a-z]+)*\.exe\.old)$`)

func isStaleCopyName(name string) bool {
	return staleCopyRe.MatchString(name)
}

// cleanStaleCopies apaga, em dir (sem descer em subpastas), os arquivos com
// nome de cópia antiga. Devolve quantos apagou e quantos ficaram (em uso).
func cleanStaleCopies(dir string) (removed, kept int) {
	r, k := cleanStaleCopiesReport(dir)
	return len(r), len(k)
}

// cleanStaleCopiesReport: como cleanStaleCopies, mas devolve o que apagou
// (caminho completo, tamanho e data) e o nome das que ficaram em uso.
func cleanStaleCopiesReport(dir string) (removed, kept []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !isStaleCopyName(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		what := p
		if info, err := e.Info(); err == nil {
			what = fmt.Sprintf("%s (%d bytes, %s)", p, info.Size(), info.ModTime().Format("2006-01-02 15:04:05"))
		}
		if err := os.Remove(p); err != nil {
			kept = append(kept, e.Name()) // em uso (ou sem permissão): fica para a próxima rodada
			continue
		}
		removed = append(removed, what)
	}
	return removed, kept
}

func studioExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Dir(exe)
}

// startStaleCopiesClean: uma rodada ao abrir e depois a cada 30 min (Windows).
// Cada rodada também registra a pasta e os atalhos (install_log.go).
func startStaleCopiesClean() {
	if runtime.GOOS != "windows" {
		return
	}
	dir := studioExeDir()
	if dir == "" {
		return
	}
	w := &installWatch{dir: dir, logf: installLog, paths: shortcutPaths()}
	go func() {
		for {
			w.round()
			time.Sleep(30 * time.Minute)
		}
	}()
}
