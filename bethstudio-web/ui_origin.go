package main

// ui_origin.go — a interface abre sempre no mesmo endereço, e as preferências da página
// não se perdem quando ele muda.
//
// As preferências da página (medidor de limites, largura do chat, renderizador...) ficam
// no localStorage do WebView2, que é separado por origem, porta incluída. Antes cada
// abertura usava uma porta aleatória e, a cada reinício, a página começava sem nada (em
// 2026-12-10 o leveldb do Rodrigo tinha chaves sob três portas e o medidor de limites
// sumiu). Agora:
//
//  1. Porta lembrada: cada janela grava a porta que usou em <dataDir>/ui-port (Studio) ou
//     ui-port-<janela> e tenta a mesma na próxima abertura. Ocupada, usa outra e anota no
//     events.log. --port continua mandando.
//  2. Cópia das preferências: a página guarda as chaves dela em <dataDir>/ui-prefs/<perfil>.json
//     (/api/ui-prefs) e, numa origem nova e vazia, as recupera antes de abrir
//     (frontend/src/lib/uiPrefsSync.ts). Rascunhos e textos ditados não entram.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// uiPortFile: o arquivo da porta lembrada. "" = o Studio principal.
func uiPortFile(dir, window string) string {
	name := "ui-port"
	if window != "" {
		name += "-" + window
	}
	return filepath.Join(dir, name)
}

func readUIPort(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 1024 || n > 65535 {
		return 0
	}
	return n
}

func writeUIPort(path string, port int) error {
	return writeDurablePerm(path, []byte(strconv.Itoa(port)+"\n"), 0o644)
}

// uiListenRetry: quanto esperar pela porta lembrada. No "Reiniciar Beth Studio" o
// anterior pode estar soltando a porta ainda.
var (
	uiListenTries = 8
	uiListenPause = 200 * time.Millisecond
)

// listenUI abre a porta local da interface.
//
//   - flagPort > 0: só ela (--port).
//   - remember false (--no-window, testes): porta aleatória, sem ler nem gravar arquivo.
//   - senão: a porta lembrada; ocupada, outra aleatória. single = só uma janela desse
//     tipo por vez (Studio, banco, tarefas): a porta nova passa a ser a lembrada. Nas
//     janelas que abrem várias ao mesmo tempo (editor, SFTP), a segunda não toma o
//     lugar da primeira.
func listenUI(dir, window string, flagPort int, remember, single bool) (net.Listener, error) {
	if flagPort > 0 || !remember {
		return net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", flagPort))
	}
	path := uiPortFile(dir, window)
	want := readUIPort(path)
	if want > 0 {
		for i := 0; i < uiListenTries; i++ {
			if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", want)); err == nil {
				return ln, nil
			}
			if !single {
				break // outra janela igual já está nela
			}
			time.Sleep(uiListenPause)
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	got := ln.Addr().(*net.TCPAddr).Port
	who := window
	if who == "" {
		who = "studio"
	}
	if want > 0 {
		eventsLog.note("studio", "PORTA interface=%s lembrada=%d ocupada nova=%d gravada=%v", who, want, got, single)
		if !single {
			return ln, nil
		}
	} else {
		eventsLog.note("studio", "PORTA interface=%s nova=%d", who, got)
	}
	if err := writeUIPort(path, got); err != nil {
		eventsLog.note("studio", "PORTA interface=%s gravar falhou: %v", who, err)
	}
	return ln, nil
}

// --- cópia das preferências da página ---------------------------------------

const (
	uiPrefsMaxBody  = 2 << 20
	uiPrefsMaxItems = 500
	uiPrefsMaxKey   = 200
)

var uiPrefsProfileRe = regexp.MustCompile(`^[a-z]{1,12}$`)

type uiPrefsFile struct {
	V     int               `json:"v"`
	At    int64             `json:"at"`
	Items map[string]string `json:"items"`
}

func uiPrefsPath(dir, profile string) string {
	return filepath.Join(dir, "ui-prefs", profile+".json")
}

func loadUIPrefs(path string) uiPrefsFile {
	var f uiPrefsFile
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.Items == nil {
		f.Items = map[string]string{}
	}
	return f
}

// serveUIPrefs: GET devolve a cópia do perfil (?p=main, db, editor, sftp, tasks, term);
// POST {"items":{...}} troca a cópia. Só no PC: o Studio remoto e o celular guardam no
// navegador deles.
func (s *server) serveUIPrefs(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "só no PC"})
		return
	}
	profile := r.URL.Query().Get("p")
	if !uiPrefsProfileRe.MatchString(profile) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "perfil inválido"})
		return
	}
	code, v := handleUIPrefs(dataDir(), profile, r.Method, r.Body, time.Now())
	writeJSON(w, code, v)
}

func handleUIPrefs(dir, profile, method string, body io.Reader, now time.Time) (int, any) {
	path := uiPrefsPath(dir, profile)
	switch method {
	case http.MethodGet:
		f := loadUIPrefs(path)
		return http.StatusOK, f
	case http.MethodPost:
		var in struct {
			Items map[string]string `json:"items"`
		}
		dec := json.NewDecoder(io.LimitReader(body, uiPrefsMaxBody+1))
		if err := dec.Decode(&in); err != nil {
			return http.StatusBadRequest, map[string]string{"error": "json inválido"}
		}
		if err := validUIPrefs(in.Items); err != nil {
			return http.StatusBadRequest, map[string]string{"error": err.Error()}
		}
		// Uma página que não recuperou nada não apaga a cópia boa.
		if len(in.Items) == 0 && len(loadUIPrefs(path).Items) > 0 {
			return http.StatusOK, map[string]any{"ok": true, "kept": true}
		}
		b, _ := json.Marshal(uiPrefsFile{V: 1, At: now.Unix(), Items: in.Items})
		if len(b) > uiPrefsMaxBody {
			return http.StatusRequestEntityTooLarge, map[string]string{"error": "grande demais"}
		}
		if err := writeDurablePerm(path, b, 0o600); err != nil {
			return http.StatusInternalServerError, map[string]string{"error": "não gravou"}
		}
		return http.StatusOK, map[string]any{"ok": true}
	}
	return http.StatusMethodNotAllowed, map[string]string{"error": "método"}
}

func validUIPrefs(items map[string]string) error {
	if len(items) > uiPrefsMaxItems {
		return errors.New("chaves demais")
	}
	for k := range items {
		if k == "" || len(k) > uiPrefsMaxKey {
			return errors.New("chave inválida")
		}
	}
	return nil
}
