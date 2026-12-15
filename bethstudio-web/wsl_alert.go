package main

// wsl_alert.go — o WSL caiu com o host no ar (restore_wsl_lost.go).
//
// Além da faixa do Studio (stage ask_reopen), que fica até a pessoa responder:
//   - um aviso do Windows saindo do ícone da bandeja; clicar nele abre o Studio,
//     onde a faixa mostra o botão Reabrir;
//   - o celular pareado recebe o mesmo evento pela conexão dele e mostra o aviso
//     com Reabrir (frontend/src/phone/WslDownAlert.tsx; rota /api/phone/restore/answer);
//   - a receita dos terminais que fecharam fica em quedas-wsl/, para o comando
//     `bethstudio-tool restaurar` e a página de início (mesmo depois de "não reabrir").

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	quedasDir  = "quedas-wsl"
	quedasKeep = 20
)

// wslDownText: o título e o texto do aviso.
func wslDownText(distro string, n int) (title, text string) {
	if distro == "" {
		distro = "WSL"
	}
	what := fmt.Sprintf("%d terminais fecharam", n)
	if n == 1 {
		what = "1 terminal fechou"
	}
	return fmt.Sprintf("O WSL %s caiu: %s", distro, what), "Restaurar? Clique para abrir o Beth Studio e escolher Reabrir."
}

// wslDownAlert: o aviso do Windows (o celular recebe o evento da faixa).
func (h *hub) wslDownAlert(distro string, n int) {
	title, text := wslDownText(distro, n)
	trayBalloonAct(title, text, wslAlertOpen)
	eventsLog.note("studio", "WSL_CAIU distro=%s terminais=%d aviso=bandeja", distro, n)
}

// saveQuedaFile grava a receita dos terminais perdidos em <dados>\quedas-wsl\ e
// apaga as mais velhas (fica com quedasKeep). Devolve o caminho ("" = não gravou).
func saveQuedaFile(dir, distro string, f specsFile, now time.Time) string {
	if dir == "" || len(f.Specs) == 0 {
		return ""
	}
	d := filepath.Join(dir, quedasDir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		return ""
	}
	name := "queda-wsl-" + unsafeHostRe.ReplaceAllString(strings.ToLower(distro), "_") + "-" + now.Format("20060102-150405") + ".json"
	p := filepath.Join(d, name)
	if err := saveSpecs(p, f); err != nil {
		return ""
	}
	pruneQuedas(d, quedasKeep)
	return p
}

// quedaFiles: os arquivos de quedas-wsl/, o mais novo primeiro.
func quedaFiles(dir string) []string {
	ents, err := os.ReadDir(filepath.Join(dir, quedasDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, "queda-wsl-") && strings.HasSuffix(n, ".json") {
			out = append(out, n)
		}
	}
	// o nome termina em AAAAMMDD-HHMMSS: a ordem do texto do fim é a ordem do tempo
	sort.Slice(out, func(i, j int) bool { return quedaStamp(out[i]) > quedaStamp(out[j]) })
	return out
}

func quedaStamp(name string) string {
	n := strings.TrimSuffix(name, ".json")
	if len(n) < 15 {
		return n
	}
	return n[len(n)-15:]
}

// quedaLabel: "Queda do WSL debian em 15/12 06:48".
func quedaLabel(name string) string {
	n := strings.TrimSuffix(strings.TrimPrefix(name, "queda-wsl-"), ".json")
	st := quedaStamp(name)
	distro := strings.TrimSuffix(strings.TrimSuffix(n, st), "-")
	t, err := time.ParseInLocation("20060102-150405", st, time.Local)
	if err != nil {
		return "Queda do WSL " + distro
	}
	return fmt.Sprintf("Queda do WSL %s em %s", distro, t.Format("02/01 15:04"))
}

func pruneQuedas(d string, keep int) {
	names := quedaFiles(filepath.Dir(d))
	for i, n := range names {
		if i >= keep {
			_ = os.Remove(filepath.Join(d, n))
		}
	}
}
