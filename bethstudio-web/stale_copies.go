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

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// staleCopyRe: só os nomes que a instalação cria. Nada fora disto é tocado
// (nem .bak, que guarda o host anterior de propósito, nem .new).
var staleCopyRe = regexp.MustCompile(`(?i)^(?:(?:bethstudio(?:-[a-z]+)*\.exe|openconsole\.exe|conpty\.dll)\.\d+\.running|bethstudio(?:-[a-z]+)*\.exe\.old)$`)

func isStaleCopyName(name string) bool {
	return staleCopyRe.MatchString(name)
}

// cleanStaleCopies apaga, em dir (sem descer em subpastas), os arquivos com
// nome de cópia antiga. Devolve quantos apagou e quantos ficaram (em uso).
func cleanStaleCopies(dir string) (removed, kept int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !isStaleCopyName(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			kept++ // em uso (ou sem permissão): fica para a próxima rodada
			continue
		}
		removed++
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
func startStaleCopiesClean() {
	if runtime.GOOS != "windows" {
		return
	}
	dir := studioExeDir()
	if dir == "" {
		return
	}
	go func() {
		for {
			if removed, kept := cleanStaleCopies(dir); removed > 0 || kept > 0 {
				log.Printf("limpeza: %d cópia(s) antiga(s) de programa apagada(s) em %s; %d em uso ficaram", removed, dir, kept)
			}
			time.Sleep(30 * time.Minute)
		}
	}()
}
