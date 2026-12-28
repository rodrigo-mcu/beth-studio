package main

// kokoro_worker_windows.go — o processo que fala com a voz Kokoro (kokoro.go):
//
//	bethstudio-web.exe --kokoro-worker <pasta>
//
// Um processo só para isso: a memória do modelo volta inteira quando ele sai, uma falha da
// biblioteca não derruba o Studio e o espeak-ng (GPL-3, dentro da biblioteca) não entra no
// processo do Studio. O texto chega pela entrada padrão (nunca pela linha de comando) e o
// áudio sai pela saída padrão; nada vai a log nem a disco. A entrada fechou (o Studio saiu,
// caiu ou dispensou a voz): termina na hora.

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O pacote baixado é o de 64 bits da Intel/AMD.
const kokoroSupported = runtime.GOARCH == "amd64"

// Estruturas de sherpa-onnx/c-api/c-api.h da versão fixada em kokoro.go: trocar a versão
// obriga a conferir o cabeçalho dela.
type (
	soVits struct {
		model, lexicon, tokens, dataDir      *byte
		noiseScale, noiseScaleW, lengthScale float32
		dictDir                              *byte
	}
	soMatcha struct {
		acoustic, vocoder, lexicon, tokens, dataDir *byte
		noiseScale, lengthScale                     float32
		dictDir                                     *byte
	}
	soKokoro struct {
		model, voices, tokens, dataDir *byte
		lengthScale                    float32
		dictDir, lexicon, lang         *byte
	}
	soKitten struct {
		model, voices, tokens, dataDir *byte
		lengthScale                    float32
	}
	soZipvoice struct {
		tokens, encoder, decoder, vocoder, dataDir, lexicon *byte
		featScale, tShift, targetRMS, guidanceScale         float32
	}
	soPocket struct {
		lmFlow, lmMain, encoder, decoder, text, vocab, scores *byte
		cache                                                 int32
	}
	soSupertonic struct {
		duration, text, vector, vocoder, ttsJSON, indexer, style *byte
	}
	soTTSConfig struct {
		vits           soVits
		threads, debug int32
		provider       *byte
		matcha         soMatcha
		kokoro         soKokoro
		kitten         soKitten
		zipvoice       soZipvoice
		pocket         soPocket
		supertonic     soSupertonic
		ruleFsts       *byte
		maxSentences   int32
		ruleFars       *byte
		silenceScale   float32
	}
	soGenConfig struct {
		silenceScale, speed float32
		sid                 int32
		refAudio            *float32
		refLen, refRate     int32
		refText             *byte
		steps               int32
		extra               *byte
	}
	soAudio struct {
		samples *float32
		n, rate int32
	}
)

func hideKokoroWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func runKokoroWorker(dir string) int {
	// A biblioteca escreve nas saídas padrão; a nossa resposta usa uma cópia só dela, e o que
	// a biblioteca disser (pode citar o texto) se perde.
	in, out := os.Stdin, os.Stdout
	if null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		for _, h := range []uint32{windows.STD_INPUT_HANDLE, windows.STD_OUTPUT_HANDLE, windows.STD_ERROR_HANDLE} {
			_ = windows.SetStdHandle(h, windows.Handle(null.Fd()))
		}
	}
	_ = windows.SetPriorityClass(windows.CurrentProcess(), windows.BELOW_NORMAL_PRIORITY_CLASS)

	reqs := make(chan kokoroReq)
	go func() {
		dec := json.NewDecoder(in)
		for {
			var r kokoroReq
			if dec.Decode(&r) != nil {
				os.Exit(0)
			}
			reqs <- r
		}
	}()

	runtime.LockOSThread()
	w := bufio.NewWriter(out)
	tts, err := openKokoro(dir)
	if err != nil {
		_ = writeKokoroReply(w, nil, err)
		return 1
	}
	for r := range reqs {
		wav, err := tts.speak(r)
		if writeKokoroReply(w, wav, err) != nil {
			return 1
		}
	}
	return 0
}

func writeKokoroReply(w *bufio.Writer, wav []byte, err error) error {
	h := kokoroReply{Bytes: len(wav)}
	if err != nil {
		h = kokoroReply{Error: err.Error()}
	}
	b, _ := json.Marshal(h)
	_, _ = w.Write(append(b, '\n'))
	_, _ = w.Write(wav)
	return w.Flush()
}

type kokoroTTS struct {
	h            uintptr
	gen, destroy *windows.Proc
}

func openKokoro(dir string) (*kokoroTTS, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// Caminhos relativos: a biblioteca não abre pasta com acento (C:\Users\José).
	if err := os.Chdir(dir); err != nil {
		return nil, err
	}
	// Procura as dependências ao lado da biblioteca: o System32 tem outra onnxruntime.dll.
	path := filepath.Join(dir, "lib", "sherpa-onnx-c-api.dll")
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return nil, err
	}
	dll := &windows.DLL{Name: path, Handle: h}
	procs := map[string]*windows.Proc{}
	for _, n := range []string{"SherpaOnnxCreateOfflineTts", "SherpaOnnxOfflineTtsGenerateWithConfig", "SherpaOnnxDestroyOfflineTtsGeneratedAudio"} {
		if procs[n], err = dll.FindProc(n); err != nil {
			return nil, err
		}
	}
	str := func(s string) *byte { p, _ := windows.BytePtrFromString(s); return p }
	cfg := &soTTSConfig{threads: kokoroThreads(runtime.NumCPU()), provider: str("cpu"), maxSentences: 1, silenceScale: 0.2}
	cfg.kokoro = soKokoro{model: str("model/" + kokoroModelFile), voices: str("model/voices.bin"), tokens: str("model/tokens.txt"),
		dataDir: str("model/espeak-ng-data"), lengthScale: 1, lang: str("pt-br")}
	tts, _, _ := procs["SherpaOnnxCreateOfflineTts"].Call(uintptr(unsafe.Pointer(cfg)))
	runtime.KeepAlive(cfg)
	if tts == 0 {
		return nil, errors.New("o modelo não abriu")
	}
	return &kokoroTTS{h: tts, gen: procs["SherpaOnnxOfflineTtsGenerateWithConfig"], destroy: procs["SherpaOnnxDestroyOfflineTtsGeneratedAudio"]}, nil
}

func (t *kokoroTTS) speak(r kokoroReq) ([]byte, error) {
	text, err := windows.BytePtrFromString(r.Text)
	if err != nil {
		return nil, errors.New("texto inválido")
	}
	cfg := &soGenConfig{silenceScale: 0.2, speed: 1, sid: r.Speaker}
	p, _, _ := t.gen.Call(t.h, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(cfg)), 0, 0)
	runtime.KeepAlive(cfg)
	if p == 0 {
		return nil, errors.New("nenhum áudio")
	}
	defer t.destroy.Call(p)
	a := *(**soAudio)(unsafe.Pointer(&p))
	if a.samples == nil || a.n <= 0 || a.rate <= 0 {
		return nil, errors.New("nenhum áudio")
	}
	return kokoroWAV(unsafe.Slice(a.samples, a.n), int(a.rate)), nil
}
