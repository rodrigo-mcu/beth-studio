package main

// kokoro.go — a voz Kokoro na "Voz da leitura": lida neste PC, sem conta, sem custo e sem o
// texto sair daqui.
//
//	GET  /api/voice/tts/kokoro                                  -> kokoroStatus
//	POST /api/voice/tts/kokoro {action: download|cancel|remove} -> kokoroStatus (só no PC)
//
// Quem fala é o sherpa-onnx-offline-tts.exe, o programa de linha de comando que o projeto
// sherpa-onnx publica, sem alteração: recebe o texto, grava um WAV e sai. Dentro dele há o
// espeak-ng, que é GPL-3, e o Beth Studio é MIT. Por isso:
//   - nunca carregue uma DLL do sherpa-onnx (nem num processo auxiliar nosso): ligar o nosso
//     código a ela faria dos dois um programa só, e a GPL-3 valeria para ele;
//   - nada disso vai no nosso pacote nem num servidor nosso: modelo (Apache 2.0) e programa são
//     baixados por clique do site do projeto, conferidos pelo SHA-256 e guardados em
//     <dados>\voices\kokoro.

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	kokoroID        = "kokoro"
	kokoroModel     = "v1.0"
	kokoroModelFile = "model.onnx" // o int8 é menor, mas mais que duas vezes mais lento na CPU
	kokoroProgram   = "bin/sherpa-onnx-offline-tts.exe"
	kokoroVersion   = "sherpa-onnx 1.13.8 (programa), kokoro-multi-lang-v1_0"
	kokoroMaxFile   = 512 << 20
	kokoroMaxWAV    = 64 << 20
)

const kokoroMissing = "a voz Kokoro não está baixada no PC; baixe em Configurações › Ouvir respostas"

// kokoroArchive: um .tar.bz2 da página de releases do sherpa-onnx. want traduz o caminho sem a
// primeira pasta para o lugar na instalação; "" = não precisa.
type kokoroArchive struct {
	url    string
	size   int64
	sha256 string
	want   func(name string) string
}

var kokoroArchives = []kokoroArchive{
	{
		url:  "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-shared-MT-Release.tar.bz2",
		size: 24805859, sha256: "6dffdc715a4465b989446a6105265d2cb345e7101591a17d35534b6758f6e8df",
		want: func(n string) string {
			switch n {
			case kokoroProgram, "bin/onnxruntime.dll", "bin/onnxruntime_providers_shared.dll":
				return n
			}
			return ""
		},
	},
	{
		url:  "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/kokoro-multi-lang-v1_0.tar.bz2",
		size: 349894751, sha256: "554078e536e7f426be00f3bda601307dbc26b3baa3607af962abe61fe167c25c",
		want: func(n string) string {
			switch n {
			case kokoroModelFile, "voices.bin", "tokens.txt", "LICENSE":
				return "model/" + n
			}
			if strings.HasPrefix(n, "espeak-ng-data/") {
				return "model/" + n
			}
			return ""
		},
	},
}

type kokoroVoice struct {
	id, name, gender string
	speaker          int32 // posição em voices.bin
}

var kokoroVoices = []kokoroVoice{{"pf_dora", "Dora", "female", 42}, {"pm_alex", "Alex", "male", 43}, {"pm_santa", "Santa", "male", 44}}

func kokoroVoiceList() []ttsVoice {
	out := make([]ttsVoice, 0, len(kokoroVoices))
	for _, v := range kokoroVoices {
		out = append(out, ttsVoice{ID: v.id, Name: v.name, Gender: v.gender, Portuguese: true})
	}
	return out
}

func kokoroSpeaker(voice string) (int32, bool) {
	for _, v := range kokoroVoices {
		if v.id == voice {
			return v.speaker, true
		}
	}
	return 0, false
}

// Poucas threads: a leitura não pode disputar o PC com os terminais.
func kokoroThreads(cpus int) int32 { return int32(max(1, min(4, cpus/2))) }

var (
	kokoroClock = regexp.MustCompile(`\b(\d{1,2}):(\d{2})\b`)
	kokoroMoney = regexp.MustCompile(`R\$\s?(\d[\d.,]*\d|\d)`)
)

// kokoroText: o que o fonemizador lê mal ("14:40" virava "14, 40" e "R$", letra por letra).
func kokoroText(s string) string {
	return kokoroMoney.ReplaceAllString(kokoroClock.ReplaceAllString(s, "$1 e $2"), "$1 reais")
}

type kokoroStatus struct {
	Supported bool   `json:"supported"`
	State     string `json:"state"` // absent | downloading | unpacking | ready
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	Error     string `json:"error,omitempty"` // a última tentativa de baixar
}

type kokoroSvc struct {
	root     func() string // <dados>\voices
	archives []kokoroArchive
	client   *http.Client
	say      func(ctx context.Context, dir, text string, speaker int32) ([]byte, error)

	mu     sync.Mutex // estado do download
	st     kokoroStatus
	cancel context.CancelFunc

	turn chan struct{} // quem tem a vez de falar, instalar ou remover
}

var kokoro = &kokoroSvc{
	root:     func() string { return filepath.Join(dataDir(), "voices") },
	archives: kokoroArchives,
	client: &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return errors.New("redirecionamento recusado")
		}
		return nil
	}},
	say:  runKokoro,
	turn: make(chan struct{}, 1),
}

func (k *kokoroSvc) dir() string { return filepath.Join(k.root(), kokoroID) }

func (k *kokoroSvc) installed() bool {
	b, err := os.ReadFile(filepath.Join(k.dir(), "versao.txt"))
	return err == nil && strings.TrimSpace(string(b)) == kokoroVersion
}

func (k *kokoroSvc) status() kokoroStatus {
	k.mu.Lock()
	defer k.mu.Unlock()
	st := k.st
	st.Supported = kokoroSupported
	for _, a := range k.archives {
		st.Total += a.size
	}
	if k.cancel == nil {
		st.State, st.Done = "absent", 0
		if k.installed() {
			st.State, st.Error = "ready", ""
		}
	}
	return st
}

// download começa a baixar em segundo plano; já baixando ou já baixado, não faz nada.
func (k *kokoroSvc) download() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cancel != nil || k.installed() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	k.cancel, k.st = cancel, kokoroStatus{State: "downloading"}
	go func() {
		err := k.install(ctx)
		k.mu.Lock()
		defer k.mu.Unlock()
		canceled := ctx.Err() != nil
		cancel()
		k.cancel, k.st = nil, kokoroStatus{}
		switch {
		case err == nil:
			log.Printf("voz: Kokoro baixado")
		case canceled:
		default:
			log.Printf("voz: Kokoro não foi baixado: %v", err)
			k.st.Error = err.Error()
		}
	}()
}

func (k *kokoroSvc) cancelDownload() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cancel != nil {
		k.cancel()
	}
}

func (k *kokoroSvc) progress(state string, add int64) {
	k.mu.Lock()
	k.st.State = state
	k.st.Done += add
	k.mu.Unlock()
}

func (k *kokoroSvc) install(ctx context.Context) error {
	root := k.root()
	k.sweep()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return errors.New("não consegui criar a pasta da voz")
	}
	stage, err := os.MkdirTemp(root, ".kokoro-")
	if err != nil {
		return errors.New("não consegui criar a pasta da voz")
	}
	defer os.RemoveAll(stage)
	files := make([]string, len(k.archives))
	for i, a := range k.archives {
		files[i] = filepath.Join(stage, fmt.Sprintf("pacote-%d", i))
		if err := k.fetch(ctx, a, files[i]); err != nil {
			return err
		}
	}
	ready := filepath.Join(stage, "pronto")
	for i, a := range k.archives {
		k.progress("unpacking", 0)
		if err := untarBz2(ctx, files[i], ready, a.want); err != nil {
			return err
		}
		_ = os.Remove(files[i])
	}
	if err := os.WriteFile(filepath.Join(ready, "versao.txt"), []byte(kokoroVersion+"\n"), 0o644); err != nil {
		return errDisk(err)
	}
	if err := k.take(ctx); err != nil {
		return err
	}
	defer k.release()
	if err := k.discard(); err != nil { // versão anterior
		return err
	}
	if err := os.Rename(ready, k.dir()); err != nil {
		return errDisk(err)
	}
	return nil
}

func errDisk(err error) error { return fmt.Errorf("não consegui gravar a voz no disco: %w", err) }

// fetch baixa um pacote e só o aceita com o tamanho e o SHA-256 fixados aqui.
func (k *kokoroSvc) fetch(ctx context.Context, a kokoroArchive, dest string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url, nil)
	if err != nil || req.URL.Scheme != "https" {
		return errors.New("endereço de download inválido")
	}
	const stalled = "o download parou no meio; confira a internet e tente de novo"
	resp, err := k.client.Do(req)
	if err != nil {
		return errors.New("não consegui baixar a voz; confira a internet e tente de novo")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("o site da voz respondeu HTTP %d; tente de novo mais tarde", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return errDisk(err)
	}
	defer f.Close()
	idle := time.AfterFunc(time.Minute, cancel) // conexão muda não espera para sempre
	defer idle.Stop()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var n int64
	for {
		c, rerr := resp.Body.Read(buf)
		if c > 0 {
			idle.Reset(time.Minute)
			if n += int64(c); n > a.size {
				break
			}
			h.Write(buf[:c])
			if _, err := f.Write(buf[:c]); err != nil {
				return errDisk(err)
			}
			k.progress("downloading", int64(c))
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return errors.New(stalled)
		}
	}
	if n < a.size {
		return errors.New(stalled)
	}
	if n != a.size || hex.EncodeToString(h.Sum(nil)) != a.sha256 {
		return errors.New("o arquivo baixado não é o esperado e foi descartado")
	}
	return nil
}

// untarBz2 grava em dest só os arquivos que want pede. Link e caminho para fora são recusados.
func untarBz2(ctx context.Context, src, dest string, want func(string) string) error {
	f, err := os.Open(src)
	if err != nil {
		return errDisk(err)
	}
	defer f.Close()
	bad := errors.New("o pacote da voz veio com defeito e foi descartado")
	tr := tar.NewReader(bzip2.NewReader(bufio.NewReaderSize(f, 1<<20)))
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return bad
		}
		_, name, _ := strings.Cut(strings.TrimPrefix(h.Name, "./"), "/") // sem a pasta do pacote
		out := want(name)
		if out == "" || h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size > kokoroMaxFile || path.Clean(out) != out || !filepath.IsLocal(filepath.FromSlash(out)) {
			return bad
		}
		target := filepath.Join(dest, filepath.FromSlash(out))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return errDisk(err)
		}
		w, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return errDisk(err)
		}
		_, err = io.Copy(w, ctxReader{ctx, tr})
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var pe *os.PathError
			if errors.As(err, &pe) {
				return errDisk(err)
			}
			return bad
		}
	}
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// sweep apaga o que um download ou uma remoção interrompidos deixaram.
func (k *kokoroSvc) sweep() {
	old, _ := filepath.Glob(filepath.Join(k.root(), ".kokoro-*"))
	for _, p := range old {
		_ = os.RemoveAll(p)
	}
}

// discard tira a pasta do lugar de uma vez e depois a apaga: nunca fica meia instalação.
func (k *kokoroSvc) discard() error {
	if _, err := os.Lstat(k.dir()); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	trash := filepath.Join(k.root(), fmt.Sprintf(".kokoro-removida-%d", time.Now().UnixNano()))
	if err := os.Rename(k.dir(), trash); err != nil {
		return errors.New("a pasta da voz está em uso; tente de novo")
	}
	return os.RemoveAll(trash)
}

func (k *kokoroSvc) remove(ctx context.Context) error {
	if err := k.take(ctx); err != nil {
		return errors.New("a voz está lendo agora; tente de novo")
	}
	defer k.release()
	return k.discard()
}

func (k *kokoroSvc) take(ctx context.Context) error {
	select {
	case k.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *kokoroSvc) release() { <-k.turn }

// speak devolve o áudio em WAV. Um pedido por vez: cada um abre o programa, que usa uns 600 MB
// e sai no fim da frase.
func (k *kokoroSvc) speak(ctx context.Context, text, voice string) ([]byte, error) {
	speaker, ok := kokoroSpeaker(voice)
	if !ok {
		return nil, errors.New("esta voz não existe no Kokoro; escolha outra")
	}
	slow := func() error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("a voz Kokoro demorou demais; o PC pode estar ocupado")
		}
		return ctx.Err()
	}
	if err := k.take(ctx); err != nil {
		return nil, slow()
	}
	defer k.release()
	if !kokoroSupported || !k.installed() {
		return nil, errors.New(kokoroMissing)
	}
	wav, err := k.say(ctx, k.dir(), kokoroText(text), speaker)
	if ctx.Err() != nil {
		return nil, slow()
	}
	if err != nil {
		return nil, fmt.Errorf("a voz Kokoro não leu o texto: %w", err)
	}
	return wav, nil
}

const kokoroOut = "fala.wav" // na pasta da voz; apagado assim que é lido

// kokoroArgs: caminhos relativos à pasta da voz, porque o programa não abre pasta com acento
// (C:\Users\José). O "--" impede que um texto começado por "-" vire opção.
func kokoroArgs(text string, speaker int32) []string {
	return []string{
		fmt.Sprintf("--num-threads=%d", kokoroThreads(runtime.NumCPU())),
		"--kokoro-model=model/" + kokoroModelFile,
		"--kokoro-voices=model/voices.bin",
		"--kokoro-tokens=model/tokens.txt",
		"--kokoro-data-dir=model/espeak-ng-data",
		"--kokoro-lang=pt-br",
		fmt.Sprintf("--sid=%d", speaker),
		"--output-filename=" + kokoroOut,
		"--", text,
	}
}

// runKokoro chama o programa uma vez. O que ele escreve na tela cita o texto: não vai a log.
func runKokoro(ctx context.Context, dir, text string, speaker int32) ([]byte, error) {
	arg, err := kokoroArgText(text)
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, kokoroOut)
	_ = os.Remove(out) // sobra de uma leitura interrompida
	defer os.Remove(out)
	cmd := exec.CommandContext(ctx, filepath.Join(dir, filepath.FromSlash(kokoroProgram)), kokoroArgs(arg, speaker)...)
	cmd.Dir = dir
	cmd.WaitDelay = 5 * time.Second
	hideKokoroWindow(cmd)
	if err := cmd.Run(); err != nil {
		var ended *exec.ExitError
		if errors.As(err, &ended) {
			return nil, errors.New("o programa da voz terminou com erro")
		}
		return nil, errors.New("o programa da voz não abriu")
	}
	return readKokoroWAV(out)
}

func readKokoroWAV(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, errors.New("nenhum áudio")
	}
	defer f.Close()
	wav, err := io.ReadAll(io.LimitReader(f, kokoroMaxWAV+1))
	if err != nil || len(wav) <= 44 || len(wav) > kokoroMaxWAV || string(wav[:4]) != "RIFF" {
		return nil, errors.New("nenhum áudio")
	}
	return wav, nil
}

func (s *server) serveKokoro(w http.ResponseWriter, r *http.Request, remoteKey string) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if remoteKey != "" {
			fail(http.StatusForbidden, "a voz Kokoro só é baixada ou removida no próprio computador")
			return
		}
		if s.hub.readOnly {
			fail(http.StatusForbidden, "modo somente leitura")
			return
		}
		if !kokoroSupported {
			fail(http.StatusBadRequest, "a voz Kokoro ainda não funciona neste sistema")
			return
		}
		var req struct {
			Action string `json:"action"`
		}
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
		switch req.Action {
		case "download":
			kokoro.download()
		case "cancel":
			kokoro.cancelDownload()
		case "remove":
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			if err := kokoro.remove(ctx); err != nil {
				fail(http.StatusConflict, err.Error())
				return
			}
			// sem a voz, quem lê volta a ser o aparelho
			if v, saved := settings.readingVoice(); saved && v.Engine == kokoroID {
				v.Engine = "device"
				if err := settings.setReadingVoice(v); err != nil {
					fail(http.StatusInternalServerError, err.Error())
					return
				}
			}
			log.Printf("voz: Kokoro removido")
		default:
			fail(http.StatusBadRequest, "pedido inválido")
			return
		}
	default:
		fail(http.StatusMethodNotAllowed, "método não permitido")
		return
	}
	writeJSON(w, http.StatusOK, kokoro.status())
}
