package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Pacotes de teste em .tar.bz2: o Go só descomprime bzip2, quem comprime é o programa do sistema.
func tarBz2(t *testing.T, hs ...tar.Header) []byte {
	t.Helper()
	bz, err := exec.LookPath("bzip2")
	if err != nil {
		t.Skip("sem bzip2 neste computador")
	}
	var raw bytes.Buffer
	w := tar.NewWriter(&raw)
	for _, h := range hs {
		body := "conteudo de " + h.Name
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(body))
		}
		h.Mode = 0o644
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = io.WriteString(w, body)
		}
	}
	_ = w.Close()
	cmd := exec.Command(bz, "-c")
	cmd.Stdin = &raw
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func kokoroFixture(t *testing.T, body []byte, h http.HandlerFunc) *kokoroSvc {
	t.Helper()
	if h == nil {
		h = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }
	}
	up := httptest.NewTLSServer(h)
	t.Cleanup(up.Close)
	sum := sha256.Sum256(body)
	root := filepath.Join(t.TempDir(), "voices")
	return &kokoroSvc{
		root: func() string { return root }, client: up.Client(), idle: time.Hour, turn: make(chan struct{}, 1),
		archives: []kokoroArchive{{url: up.URL + "/p", size: int64(len(body)), sha256: hex.EncodeToString(sum[:]), want: kokoroArchives[1].want}},
		open:     func(string) (*kokoroProc, error) { t.Error("não era para abrir"); return nil, os.ErrInvalid },
	}
}

func waitKokoro(t *testing.T, k *kokoroSvc) kokoroStatus {
	t.Helper()
	for range 500 {
		if st := k.status(); st.State == "ready" || st.State == "absent" {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("o download não terminou")
	return kokoroStatus{}
}

func kokoroLeft(k *kokoroSvc) (names []string) {
	es, _ := os.ReadDir(k.root())
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestKokoroDownloadAndRemove(t *testing.T) {
	body := tarBz2(t, tar.Header{Name: "m/model.onnx"}, tar.Header{Name: "m/espeak-ng-data/lang/roa/pt-BR"}, tar.Header{Name: "m/dict/jieba.dict"})
	k := kokoroFixture(t, body, nil)
	if st := k.status(); st.State != "absent" || st.Total != int64(len(body)) {
		t.Fatalf("antes: %+v", st)
	}
	// sobra de um download interrompido, e um vizinho que não é nosso
	_ = os.MkdirAll(filepath.Join(k.root(), ".kokoro-velho"), 0o755)
	_ = os.MkdirAll(filepath.Join(k.root(), "outra-voz"), 0o755)
	k.download()
	if st := waitKokoro(t, k); st.State != "ready" || st.Error != "" {
		t.Fatalf("depois: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(k.dir(), "model", "espeak-ng-data", "lang", "roa", "pt-BR")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(k.dir(), "model", "dict")); err == nil {
		t.Fatal("gravou o que não precisa")
	}
	if got := strings.Join(kokoroLeft(k), " "); got != "kokoro outra-voz" {
		t.Fatalf("sobrou: %s", got)
	}
	if err := k.remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(kokoroLeft(k), " "); got != "outra-voz" || k.status().State != "absent" {
		t.Fatalf("remover: %s", got)
	}
}

func TestKokoroDownloadRefusals(t *testing.T) {
	good := tarBz2(t, tar.Header{Name: "m/model.onnx"})
	all := func(n string) string { return n }
	for name, c := range map[string]struct {
		body []byte
		h    http.HandlerFunc
		edit func(*kokoroSvc)
		say  string
	}{
		"hash":         {body: good, edit: func(k *kokoroSvc) { k.archives[0].sha256 = strings.Repeat("0", 64) }, say: "não é o esperado"},
		"maior":        {body: good, edit: func(k *kokoroSvc) { k.archives[0].size-- }, say: "não é o esperado"},
		"menor":        {body: good, edit: func(k *kokoroSvc) { k.archives[0].size++ }, say: "parou no meio"},
		"http":         {body: good, h: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }, say: "HTTP 503"},
		"sem https":    {body: good, edit: func(k *kokoroSvc) { k.archives[0].url = "http://exemplo.invalid/p" }, say: "inválido"},
		"para fora":    {body: tarBz2(t, tar.Header{Name: "m/../../fora"}), edit: func(k *kokoroSvc) { k.archives[0].want = all }, say: "defeito"},
		"absoluto":     {body: tarBz2(t, tar.Header{Name: "m//fora"}), edit: func(k *kokoroSvc) { k.archives[0].want = all }, say: "defeito"},
		"link":         {body: tarBz2(t, tar.Header{Name: "m/model.onnx", Typeflag: tar.TypeSymlink, Linkname: "../../x"}), say: "defeito"},
		"não é pacote": {body: []byte("isto não é um pacote"), say: "defeito"},
	} {
		t.Run(name, func(t *testing.T) {
			k := kokoroFixture(t, c.body, c.h)
			if c.edit != nil {
				c.edit(k)
			}
			k.download()
			if st := waitKokoro(t, k); st.State != "absent" || !strings.Contains(st.Error, c.say) {
				t.Fatalf("%+v", st)
			}
			if left := kokoroLeft(k); len(left) != 0 {
				t.Fatalf("sobrou %v", left)
			}
		})
	}
}

func TestKokoroCancelThenRetry(t *testing.T) {
	body := tarBz2(t, tar.Header{Name: "m/model.onnx"})
	var calls atomic.Int32
	k := kokoroFixture(t, body, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = w.Write(body[:10])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(body)
	})
	k.download()
	for range 500 {
		if k.status().Done == 10 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := k.status(); st.State != "downloading" || st.Done != 10 {
		t.Fatalf("progresso: %+v", st)
	}
	k.download() // segundo clique não baixa de novo
	k.cancelDownload()
	if st := waitKokoro(t, k); st.State != "absent" || st.Error != "" || len(kokoroLeft(k)) != 0 {
		t.Fatalf("cancelado: %+v %v", st, kokoroLeft(k))
	}
	k.download()
	if st := waitKokoro(t, k); st.State != "ready" || calls.Load() != 2 {
		t.Fatalf("de novo: %+v pedidos=%d", st, calls.Load())
	}
}

// fakeKokoro: um processo auxiliar de mentira; reply devolve o que ele escreve.
type fakeKokoro struct {
	opened, killed atomic.Int32
	asked          chan kokoroReq
	reply          func(kokoroReq) string
}

func (f *fakeKokoro) open(string) (*kokoroProc, error) {
	f.opened.Add(1)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() {
		dec := json.NewDecoder(inR)
		for {
			var r kokoroReq
			if dec.Decode(&r) != nil {
				return
			}
			f.asked <- r
			if s := f.reply(r); s != "" {
				_, _ = io.WriteString(outW, s)
			}
		}
	}()
	var once atomic.Bool
	return &kokoroProc{in: inW, out: bufio.NewReader(outR), kill: func() {
		if once.CompareAndSwap(false, true) {
			f.killed.Add(1)
			_ = inR.Close()
			_ = outW.Close()
		}
	}}, nil
}

func kokoroReady(t *testing.T, reply func(kokoroReq) string) (*kokoroSvc, *fakeKokoro) {
	t.Helper()
	if !kokoroSupported {
		t.Skip("o Kokoro só existe no Windows")
	}
	root := t.TempDir()
	f := &fakeKokoro{asked: make(chan kokoroReq, 9), reply: reply}
	k := &kokoroSvc{root: func() string { return root }, idle: time.Hour, turn: make(chan struct{}, 1), open: f.open}
	_ = os.MkdirAll(k.dir(), 0o755)
	_ = os.WriteFile(filepath.Join(k.dir(), "versao.txt"), []byte(kokoroVersion), 0o644)
	return k, f
}

func TestKokoroSpeakReusesProcess(t *testing.T) {
	k, f := kokoroReady(t, func(r kokoroReq) string {
		if r.Speaker == 44 {
			return `{"error":"nenhum áudio"}` + "\n"
		}
		return `{"bytes":4}` + "\nWAV!"
	})
	for range 2 {
		wav, err := k.speak(context.Background(), "São 14:40, custou R$ 1.234,56.", "pf_dora")
		if err != nil || string(wav) != "WAV!" {
			t.Fatalf("%q %v", wav, err)
		}
		if r := <-f.asked; r.Speaker != 42 || r.Text != "São 14 e 40, custou 1.234,56 reais." {
			t.Fatalf("pedido %+v", r)
		}
	}
	if _, err := k.speak(context.Background(), "x", "pm_santa"); err == nil || !strings.Contains(err.Error(), "nenhum áudio") {
		t.Fatalf("recusa: %v", err)
	}
	if f.opened.Load() != 1 || f.killed.Load() != 0 {
		t.Fatalf("abriu %d, fechou %d", f.opened.Load(), f.killed.Load())
	}
	if _, err := k.speak(context.Background(), "x", "af_heart"); err == nil {
		t.Fatal("aceitou voz que não oferecemos")
	}
	if err := k.remove(context.Background()); err != nil || f.killed.Load() != 1 {
		t.Fatalf("remover: %v, fechou %d", err, f.killed.Load())
	}
	if _, err := k.speak(context.Background(), "x", "pf_dora"); err == nil || !strings.Contains(err.Error(), "não está baixada") {
		t.Fatalf("sem baixar: %v", err)
	}
}

func TestKokoroProcessLeaves(t *testing.T) {
	k, f := kokoroReady(t, func(r kokoroReq) string {
		if r.Text == "trava" {
			return ""
		}
		return `{"bytes":1}` + "\nW"
	})
	k.idle = 30 * time.Millisecond
	if _, err := k.speak(context.Background(), "oi", "pf_dora"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300 && f.killed.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if f.killed.Load() != 1 {
		t.Fatal("parado, não saiu")
	}
	// pedido que passa do prazo: o processo sai e o próximo pedido abre outro
	k.idle = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := k.speak(ctx, "trava", "pf_dora"); err == nil || !strings.Contains(err.Error(), "demorou demais") {
		t.Fatalf("prazo: %v", err)
	}
	if _, err := k.speak(context.Background(), "oi", "pf_dora"); err != nil || f.opened.Load() != 3 || f.killed.Load() != 2 {
		t.Fatalf("de novo: %v abriu=%d fechou=%d", err, f.opened.Load(), f.killed.Load())
	}
}

func withKokoro(t *testing.T, k *kokoroSvc) {
	old := kokoro
	kokoro = k
	t.Cleanup(func() { kokoro = old })
}

func TestKokoroRoutes(t *testing.T) {
	k, _ := kokoroReady(t, func(r kokoroReq) string { return `{"bytes":4}` + "\nWAV!" })
	withKokoro(t, k)
	withVoiceStores(t)
	s := newServer("tok", 5555, "", newHub(false)).(*server)
	manage := func(method, action, remote string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		s.serveKokoro(rr, httptest.NewRequest(method, "/api/voice/tts/kokoro", strings.NewReader(`{"action":"`+action+`"}`)), remote)
		return rr
	}
	if rr := ttsCall(s, "GET", "/api/voice/tts/voices?provider=kokoro", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"configured":true`) || !strings.Contains(rr.Body.String(), "pm_santa") {
		t.Fatalf("vozes: %d %s", rr.Code, rr.Body)
	}
	rr := ttsCall(s, "POST", "/api/voice/tts", `{"provider":"kokoro","voice":"pf_dora","model":"v1.0","text":"oi"}`)
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "audio/wav" || rr.Body.String() != "WAV!" {
		t.Fatalf("leitura: %d %s", rr.Code, rr.Body)
	}
	rr = ttsCall(s, "POST", "/api/voice/tts/choice", `{"engine":"kokoro","picks":{"kokoro":{"voice":"pf_dora","name":"Dora","model":"v1.0"}}}`)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"state":"ready"`) {
		t.Fatalf("escolha: %d %s", rr.Code, rr.Body)
	}
	// o celular não baixa nem remove; o Studio remoto também não
	if rr := ttsCall(s, "POST", "/api/voice/tts/kokoro", `{"action":"remove"}`); rr.Code != 404 {
		t.Fatalf("celular: %d", rr.Code)
	}
	if rr := manage("POST", "remove", "remoto"); rr.Code != 403 || !k.installed() {
		t.Fatalf("remoto: %d", rr.Code)
	}
	if rr := manage("POST", "outra", ""); rr.Code != 400 {
		t.Fatalf("ação: %d", rr.Code)
	}
	if rr := manage("POST", "remove", ""); rr.Code != 200 || !strings.Contains(rr.Body.String(), `"state":"absent"`) {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}
	if v, _ := settings.readingVoice(); v.Engine != "device" || v.Picks["kokoro"].Voice != "pf_dora" {
		t.Fatalf("a escolha ficou %+v", v)
	}
	rr = ttsCall(s, "POST", "/api/voice/tts", `{"provider":"kokoro","voice":"pf_dora","model":"v1.0","text":"oi"}`)
	if rr.Code != 422 || !strings.Contains(rr.Body.String(), "não está baixada") {
		t.Fatalf("sem baixar: %d %s", rr.Code, rr.Body)
	}
}

func TestKokoroWAV(t *testing.T) {
	b := kokoroWAV([]float32{0, 1, -2}, 24000)
	if len(b) != 50 || string(b[:4]) != "RIFF" || string(b[36:40]) != "data" || b[46] != 0xff || b[47] != 0x7f || b[48] != 0x01 || b[49] != 0x80 {
		t.Fatalf("% x", b)
	}
}

func TestKokoroThreads(t *testing.T) {
	for cpus, want := range map[int]int32{1: 1, 4: 2, 24: 4} {
		if got := kokoroThreads(cpus); got != want {
			t.Errorf("%d CPUs: %d", cpus, got)
		}
	}
}

// Baixa e fala de verdade, com o processo auxiliar real:
//
//	KOKORO_REAL=<pasta de dados> KOKORO_TEXTO=<arquivo> KOKORO_SAIDA=<pasta> go test -run TestKokoroReal -v .
func TestKokoroReal(t *testing.T) {
	data := os.Getenv("KOKORO_REAL")
	if data == "" {
		t.Skip("só quando pedido")
	}
	k := &kokoroSvc{root: func() string { return filepath.Join(data, "voices") }, archives: kokoroArchives, client: kokoro.client,
		idle: time.Hour, turn: make(chan struct{}, 1), open: openKokoroProc}
	start := time.Now()
	k.download()
	last := ""
	for {
		st := k.status()
		if st.State != last {
			t.Logf("%s aos %.1fs", st.State, time.Since(start).Seconds())
			last = st.State
		}
		if st.State == "ready" {
			break
		}
		if st.State == "absent" {
			t.Fatal(st.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
	text, err := os.ReadFile(os.Getenv("KOKORO_TEXTO"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range kokoroVoices {
		t0 := time.Now()
		wav, err := k.speak(context.Background(), strings.TrimSpace(string(text)), v.id)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %.2fs para %.1fs de áudio", v.name, time.Since(t0).Seconds(), float64(len(wav)-44)/48000)
		if err := os.WriteFile(filepath.Join(os.Getenv("KOKORO_SAIDA"), "kokoro-"+strings.ToLower(v.name)+".wav"), wav, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	k.turn <- struct{}{}
	k.stopLocked()
}

// O teste de verdade abre este mesmo executável como processo auxiliar.
func init() {
	if len(os.Args) == 3 && os.Args[1] == kokoroWorkerFlag {
		os.Exit(runKokoroWorker(os.Args[2]))
	}
}
