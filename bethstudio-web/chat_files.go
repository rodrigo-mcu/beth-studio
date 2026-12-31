package main

// chat_files.go — arquivos e pastas que a conversa do chat do PC cita.
//
//	POST /api/chat/files      {files:[{raw, tries:[caminho…]}]} -> {files:[{raw, state, path, name, size, kind, error}]}
//	POST /api/chat/files/open {path}                            -> abre no programa padrão (PDF, áudio e vídeo)
//	POST /api/chat/files/go   {tries:[caminho…]}                -> {action, path}: o clique num caminho qualquer (chatFileGo)
//
// A página resolve o caminho pela pasta e pela distro do terminal (chatImagePaths.ts) e manda os
// candidatos em ordem. O texto é saída de agente, não é confiável: aqui o tipo tem de estar na lista,
// o conteúdo tem de ser desse tipo e o caminho tem de ser de uma unidade ou de um WSL ligado. Pasta de
// rede não: só tocar em "\\servidor\…" já manda a identificação do Windows a esse servidor. A imagem
// aparece no próprio chat por /api/local-file e nunca vai a outro programa (um SVG abriria no navegador).

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	chatFilesMax      = 40
	chatFileTriesMax  = 10
	chatFileHead      = 4096
	chatFileBodyBytes = 1 << 20
)

// só o programa do PC abre estes
var chatExtraMedia = map[string]string{".mkv": "video", ".avi": "video"}

func chatMediaKind(path string) string {
	if k := chatExtraMedia[strings.ToLower(filepath.Ext(path))]; k != "" {
		return k
	}
	switch _, k := phoneFileType(path); k {
	case "image", "pdf", "audio", "video":
		return k
	}
	return ""
}

var (
	errChatFileType    = errors.New("este tipo de arquivo não abre pelo chat")
	errChatFileNetwork = errors.New("arquivo de pasta de rede não abre pelo chat")
	errChatFileWSL     = errors.New("o WSL está desligado ou não respondeu")
	errChatFileMissing = errors.New("arquivo não encontrado")
	errChatFileEmpty   = errors.New("o arquivo está vazio")
	errChatFileContent = errors.New("o conteúdo não é do tipo que o nome diz")
	errChatFileSlow    = errors.New("o disco ou o WSL não respondeu")

	chatDrivePath = regexp.MustCompile(`^[A-Za-z]:\\[^:]*$`) // sem "arquivo:fluxo"
)

// chatFilePath: o caminho limpo, se for de um tipo e de um lugar que o chat abre. Não toca no disco.
func chatFilePath(raw string, running func() []string) (path, kind string, err error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\x00\r\n") {
		return "", "", errChatFileMissing
	}
	if path, err = validateLocalPath(raw); err != nil {
		return "", "", err
	}
	if kind = chatMediaKind(path); kind == "" {
		return "", "", errChatFileType
	}
	if err = chatFilePlace(path, running); err != nil {
		return "", "", err
	}
	return path, kind, nil
}

// chatFilePlace: o caminho (já limpo) é de uma unidade ou de um WSL ligado? Não toca no disco.
func chatFilePlace(path string, running func() []string) error {
	if filepath.Separator == '/' || chatDrivePath.MatchString(path) {
		return nil
	}
	distro := wslDistroFromUNC(path)
	if distro == "" || strings.Contains(path, ":") {
		return errChatFileNetwork
	}
	for _, d := range running() {
		if strings.EqualFold(d, distro) {
			return nil
		}
	}
	return errChatFileWSL // abrir o caminho ligaria a distro
}

// chatMediaContent: o começo do arquivo é mesmo desse tipo?
func chatMediaContent(kind, path string, head []byte) bool {
	switch kind {
	case "pdf":
		return bytes.Contains(head[:min(len(head), 1024)], []byte("%PDF-"))
	case "image":
		if strings.EqualFold(filepath.Ext(path), ".svg") {
			return bytes.Contains(head, []byte("<svg"))
		}
		return strings.HasPrefix(http.DetectContentType(head), "image/")
	}
	h := bytes.TrimLeft(head, "\x00")
	for _, sig := range []string{"ID3", "OggS", "fLaC", "ADIF", "\x1a\x45\xdf\xa3"} {
		if bytes.HasPrefix(h, []byte(sig)) {
			return true
		}
	}
	if len(h) > 1 && h[0] == 0xff && h[1]&0xe0 == 0xe0 { // quadro de MP3 ou AAC
		return true
	}
	if len(head) < 12 {
		return false
	}
	switch string(head[4:8]) {
	case "ftyp", "moov", "mdat", "wide", "free", "skip":
		return true
	}
	riff := string(head[:4])
	form := string(head[8:12])
	return (riff == "RIFF" || riff == "RF64") && (form == "WAVE" || form == "AVI ")
}

// chatFileCheck: existe, é arquivo comum e o conteúdo confere. Devolve o caminho que abriu de fato.
func chatFileCheck(path, kind string) (real string, size int64, err error) {
	f, err := openLocalFile(path)
	if err != nil {
		if os.IsPermission(err) {
			return "", 0, errors.New(friendlyFileError(err))
		}
		return "", 0, errChatFileMissing
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", 0, errChatFileMissing
	}
	if st.Size() == 0 {
		return "", 0, errChatFileEmpty
	}
	head := make([]byte, chatFileHead)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", 0, errors.New("não foi possível ler o arquivo")
	}
	if !chatMediaContent(kind, path, head[:n]) {
		return "", 0, errChatFileContent
	}
	return f.Name(), st.Size(), nil
}

type chatFileAsk struct {
	Raw   string   `json:"raw"`
	Tries []string `json:"tries"`
}

type chatFileInfo struct {
	Raw   string `json:"raw"`
	State string `json:"state"` // ok | missing
	Path  string `json:"path,omitempty"`
	Name  string `json:"name,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`
}

// chatFileLook: o primeiro candidato que serve. Sem nenhum, vale o motivo mais útil:
// o de um arquivo que existe e não abre ganha de "não encontrado".
func chatFileLook(ask chatFileAsk, running func() []string) chatFileInfo {
	why := errChatFileMissing
	for _, try := range ask.Tries[:min(len(ask.Tries), chatFileTriesMax)] {
		path, kind, err := chatFilePath(try, running)
		if err == nil {
			var real string
			var size int64
			if real, size, err = chatFileCheck(path, kind); err == nil {
				return chatFileInfo{Raw: ask.Raw, State: "ok", Path: real, Name: filepath.Base(real), Size: size, Kind: kind}
			}
		}
		if why == errChatFileMissing {
			why = err
		}
	}
	return chatFileInfo{Raw: ask.Raw, State: "missing", Error: why.Error()}
}

// Disco ou WSL travado prende a consulta; o teto impede que as novas tentativas se acumulem.
var (
	chatFileSlots = make(chan struct{}, 32)
	chatFileWait  = phoneFileWait
)

func chatFilesLook(asks []chatFileAsk, running func() []string) []chatFileInfo {
	out := make([]chatFileInfo, len(asks))
	type found struct {
		i    int
		info chatFileInfo
	}
	ch := make(chan found, len(asks))
	quit := make(chan struct{})
	defer close(quit)
	for i, a := range asks {
		out[i] = chatFileInfo{Raw: a.Raw, State: "missing", Error: errChatFileSlow.Error()}
		go func() {
			select {
			case chatFileSlots <- struct{}{}:
			case <-quit:
				return
			}
			defer func() { <-chatFileSlots }()
			ch <- found{i, chatFileLook(a, running)}
		}()
	}
	late := time.After(chatFileWait)
	for range asks {
		select {
		case f := <-ch:
			out[f.i] = f.info
		case <-late:
			return out
		}
	}
	return out
}

func serveChatFiles(w http.ResponseWriter, r *http.Request, running func() []string) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "use POST application/json", http.StatusBadRequest)
		return
	}
	var body struct {
		Files []chatFileAsk `json:"files"`
		Tries []string      `json:"tries"`
		Path  string        `json:"path"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, chatFileBodyBytes)).Decode(&body) != nil || len(body.Files) > chatFilesMax {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	running = sync.OnceValue(running)
	if strings.HasSuffix(r.URL.Path, "/files") {
		writeJSON(w, http.StatusOK, map[string]any{"files": chatFilesLook(body.Files, running)})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/go") {
		serveChatFileGo(w, body.Tries, running)
		return
	}
	// abrir: confere tudo de novo, o arquivo pode ter mudado desde que o botão apareceu
	f := chatFilesLook([]chatFileAsk{{Tries: []string{body.Path}}}, running)[0]
	if f.State != "ok" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": f.Error})
		return
	}
	if f.Kind == "image" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a imagem abre no próprio chat"})
		return
	}
	if err := launchLocalFileDefault(f.Path); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "não foi possível abrir: confira se há um programa para este tipo de arquivo"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": f.Path})
}

// ---- o clique num caminho qualquer ----

// Só estes vão ao programa padrão do PC, além de PDF, áudio e vídeo. É lista do que pode, não do que é
// proibido: sempre há mais uma extensão que o Windows executa (.pyw, .chm, .settingcontent-ms…).
var chatOpenExt = func() map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields("doc docx xls xlsx ppt pptx odt ods odp rtf zip rar 7z tar gz bz2 xz tgz stl step stp dxf dwg cdr psd ai eps heic tif tiff") {
		m["."+e] = true
	}
	return m
}()

// "CON", "COM3.txt": nome de dispositivo, em qualquer pasta. Abrir mexeria no aparelho.
var chatDeviceName = regexp.MustCompile(`(?i)\\(?:con|prn|aux|nul|conin\$|conout\$|(?:com|lpt)[0-9¹²³])[ .]*(?:\.[^\\]*)?(?:\\|$)`)

var chatReveal = func(path string) error { return revealInExplorer(path, true) }

// chatFileGo: o primeiro candidato que existe e o que fazer com ele:
//
//	folder  — a página mostra no painel de arquivos do Studio
//	preview — a página abre no visualizador (texto, código e imagem: nada executa)
//	open    — programa padrão (PDF, áudio e vídeo conferidos pelo conteúdo, e chatOpenExt)
//	reveal  — o resto, inclusive programa, script e atalho: só mostra na pasta
func chatFileGo(tries []string, running func() []string) (action, path string, err error) {
	why := errChatFileMissing
	for _, try := range tries[:min(len(tries), chatFileTriesMax)] {
		p, err := chatGoStat(try, running)
		if err == nil {
			return p.action, p.path, nil
		}
		if why == errChatFileMissing {
			why = err
		}
	}
	return "", "", why
}

type chatGoHit struct{ action, path string }

func chatGoStat(raw string, running func() []string) (hit chatGoHit, err error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\x00\r\n") {
		return hit, errChatFileMissing
	}
	path, err := validateLocalPath(raw)
	if err != nil {
		return hit, err
	}
	if err := chatFilePlace(path, running); err != nil {
		return hit, err
	}
	if filepath.Separator == '\\' && chatDeviceName.MatchString(path) {
		return hit, errChatFileMissing
	}
	st, err := os.Stat(path)
	if err != nil {
		if alt := wslUNCAlternative(path); alt != "" {
			if st2, err2 := os.Stat(alt); err2 == nil {
				path, st, err = alt, st2, nil
			}
		}
	}
	switch {
	case os.IsPermission(err):
		return hit, errors.New(friendlyFileError(err))
	case err != nil:
		return hit, errChatFileMissing
	case st.IsDir():
		return chatGoHit{"folder", path}, nil
	case !st.Mode().IsRegular():
		return hit, errChatFileMissing
	}
	if _, category := localFileCategory(path); category != "" {
		return chatGoHit{"preview", path}, nil
	}
	if kind := chatMediaKind(path); kind != "" {
		real, _, err := chatFileCheck(path, kind)
		return chatGoHit{"open", real}, err
	}
	if chatOpenExt[strings.ToLower(filepath.Ext(path))] {
		return chatGoHit{"open", path}, nil
	}
	return chatGoHit{"reveal", path}, nil
}

func serveChatFileGo(w http.ResponseWriter, tries []string, running func() []string) {
	type answer struct {
		action, path string
		err          error
	}
	late := time.After(chatFileWait)
	ch := make(chan answer, 1)
	a := answer{err: errChatFileSlow}
	select {
	case chatFileSlots <- struct{}{}:
		go func() {
			defer func() { <-chatFileSlots }()
			action, path, err := chatFileGo(tries, running)
			ch <- answer{action, path, err}
		}()
		select {
		case a = <-ch:
		case <-late: // quem abre é este lado: a resposta atrasada não abre nada
		}
	case <-late:
	}
	if a.err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": a.err.Error()})
		return
	}
	var err error
	switch a.action {
	case "open":
		err = launchLocalFileDefault(a.path)
	case "reveal":
		err = chatReveal(a.path)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "não foi possível abrir: confira se há um programa para este tipo de arquivo"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"action": a.action, "path": a.path})
}
