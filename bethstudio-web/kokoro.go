package main

// kokoro.go — a voz Kokoro na "Voz da leitura": lida neste PC, sem conta, sem custo e sem o
// texto sair daqui. Quem fala é um processo auxiliar (kokoro_worker_windows.go).
//
//	GET  /api/voice/tts/kokoro                                  -> kokoroStatus
//	POST /api/voice/tts/kokoro {action: download|cancel|remove} -> kokoroStatus (só no PC)
//
// Nada vai junto com o programa: o modelo (Apache 2.0) e o sherpa-onnx (Apache 2.0, com o
// espeak-ng, GPL-3, dentro) são baixados por clique do site do projeto, conferidos pelo
// SHA-256 e guardados em <dados>\voices\kokoro.

import (
	"archive/tar"
	"bufio"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	kokoroID        = "kokoro"
	kokoroModel     = "v1.0"
	kokoroModelFile = "model.onnx" // o int8 é menor, mas mais que duas vezes mais lento na CPU
	kokoroVersion   = "sherpa-onnx 1.13.8, kokoro-multi-lang-v1_0"
	kokoroIdle      = 5 * time.Minute // parado, o modelo ocupa uns 600 MB
	kokoroMaxFile   = 512 << 20
	kokoroMaxWAV    = 64 << 20
)

const kokoroMissing = "a voz Kokoro não está baixada no PC; baixe em Configurações › Voz e IA › Voz da leitura"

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
		url:  "https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.8/sherpa-onnx-v1.13.8-win-x64-shared-MT-Release-lib.tar.bz2",
		size: 8032957, sha256: "b8eedf41bd6d3779218887b48367bb7a3ece5aaa7667f01f69ee823a12b0a9e7",
		want: func(n string) string {
			switch n {
			case "lib/onnxruntime.dll", "lib/onnxruntime_providers_shared.dll", "lib/sherpa-onnx-c-api.dll":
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

// Conversa com o processo auxiliar: um pedido em JSON por linha; a resposta é uma linha em JSON
// e, sem erro, os bytes do WAV.
type kokoroReq struct {
	Text    string `json:"text"`
	Speaker int32  `json:"speaker"`
}

type kokoroReply struct {
	Bytes int    `json:"bytes"`
	Error string `json:"error,omitempty"`
}

type kokoroStatus struct {
	Supported bool   `json:"supported"`
	State     string `json:"state"` // absent | downloading | unpacking | ready
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	Error     string `json:"error,omitempty"` // a última tentativa de baixar
}

// kokoroProc: o processo auxiliar aberto.
type kokoroProc struct {
	in   io.WriteCloser
	out  *bufio.Reader
	kill func() // termina e espera sair (os arquivos ficam livres)
}

type kokoroSvc struct {
	root     func() string // <dados>\voices
	archives []kokoroArchive
	client   *http.Client
	open     func(dir string) (*kokoroProc, error)
	idle     time.Duration

	mu     sync.Mutex // estado do download
	st     kokoroStatus
	cancel context.CancelFunc

	turn  chan struct{} // quem tem a vez de falar, instalar ou remover
	proc  *kokoroProc   // só com a vez
	timer *time.Timer   // só com a vez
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
	open: openKokoroProc,
	idle: kokoroIdle,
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
	k.stopLocked()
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
	k.stopLocked()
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

func (k *kokoroSvc) stopLocked() {
	if k.timer != nil {
		k.timer.Stop()
		k.timer = nil
	}
	if k.proc != nil {
		k.proc.kill()
		k.proc = nil
	}
}

// speak devolve o áudio em WAV. Um pedido por vez; o processo fica aberto entre as frases e sai
// depois de alguns minutos parado.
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
	if k.timer != nil {
		k.timer.Stop()
	}
	if k.proc == nil {
		p, err := k.open(k.dir())
		if err != nil {
			return nil, fmt.Errorf("a voz Kokoro não abriu: %w", err)
		}
		k.proc = p
	}
	p := k.proc
	// O pedido desistiu no meio: a frase não tem como ser interrompida, o processo sai.
	stop := context.AfterFunc(ctx, p.kill)
	wav, said, err := p.ask(kokoroReq{Text: kokoroText(text), Speaker: speaker})
	if !stop() || err != nil {
		k.stopLocked()
		if ctx.Err() != nil {
			return nil, slow()
		}
		return nil, errors.New("a voz Kokoro parou de responder; tente de novo")
	}
	var t *time.Timer
	t = time.AfterFunc(k.idle, func() {
		k.turn <- struct{}{}
		defer k.release()
		if k.timer == t { // ninguém falou depois
			k.stopLocked()
		}
	})
	k.timer = t
	if said != "" {
		return nil, fmt.Errorf("a voz Kokoro não leu o texto: %s", said)
	}
	return wav, nil
}

// ask: said é a recusa do processo, que continua servindo; err, o processo não serve mais.
func (p *kokoroProc) ask(r kokoroReq) (wav []byte, said string, err error) {
	b, _ := json.Marshal(r)
	if _, err := p.in.Write(append(b, '\n')); err != nil {
		return nil, "", err
	}
	line, err := p.out.ReadBytes('\n')
	if err != nil {
		return nil, "", err
	}
	var h kokoroReply
	if err := json.Unmarshal(line, &h); err != nil {
		return nil, "", err
	}
	if h.Error != "" {
		return nil, h.Error, nil
	}
	if h.Bytes <= 0 || h.Bytes > kokoroMaxWAV {
		return nil, "", errors.New("resposta inválida")
	}
	wav = make([]byte, h.Bytes)
	_, err = io.ReadFull(p.out, wav)
	return wav, "", err
}

const kokoroWorkerFlag = "--kokoro-worker"

// openKokoroProc abre este mesmo programa como processo auxiliar. Ele sai quando a entrada
// fecha, então não sobra nem se o Studio cair.
func openKokoroProc(dir string) (*kokoroProc, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, kokoroWorkerFlag, dir)
	hideKokoroWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	kill := sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return &kokoroProc{in: in, out: bufio.NewReader(out), kill: kill}, nil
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

// kokoroWAV: PCM de 16 bits, mono.
func kokoroWAV(samples []float32, rate int) []byte {
	n := len(samples) * 2
	b := make([]byte, 0, 44+n)
	le := binary.LittleEndian
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, uint32(36+n))
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint32(b, uint32(rate))
	b = le.AppendUint32(b, uint32(rate*2))
	b = le.AppendUint16(b, 2)
	b = le.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = le.AppendUint32(b, uint32(n))
	for _, s := range samples {
		v := math.Max(-1, math.Min(1, float64(s)))
		b = le.AppendUint16(b, uint16(int16(math.Round(v*32767))))
	}
	return b
}
