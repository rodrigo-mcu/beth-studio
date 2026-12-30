package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"
)

func TestSafePaste(t *testing.T) {
	const win = "![image](C:/tmp/bethstudio/clipboard-images/clipboard-1x1-1.png)"
	const wsl = "![image](/mnt/c/tmp/bethstudio/clipboard-images/clipboard-1x1-1.png)"
	h, _ := newWatchHub()
	h.paneAgentMap = map[int]string{4: "claude", 5: "codex", 6: "claude"}
	h.screens = map[int][]byte{}
	for pane, scr := range map[int]string{4: ciDraft, 5: ciDraft, 6: ciSuggest} {
		h.screens[pane] = screenEvent(pane, scr, 0)
	}
	for _, c := range []struct {
		name     string
		op       string
		pane     int
		in, want string
	}{
		{"imagem na frente", "paste", 1, win + "\nveja isto", "Imagem: " + win + "\nveja isto"},
		{"WSL", "paste", 1, wsl + " veja", "Imagem: " + wsl + " veja"},
		{"espaço e quebra antes (o Codex apara)", "paste", 5, " \n" + win, "Imagem: " + win},
		{"duas imagens", "paste", 6, win + "\n" + wsl, "Imagem: " + win + "\n" + wsl},
		{"rascunho na caixa do Claude", "paste", 4, win, " " + win},
		{"imagem no meio", "paste", 1, "veja " + win, "veja " + win},
		{"comando da pessoa", "paste", 1, "!ls -la", "!ls -la"},
		{"comando da pessoa com colchete", "paste", 1, "![ -f x ] && ls", "![ -f x ] && ls"},
		{"markdown da pessoa", "paste", 1, "![logo](img/logo.png)", "![logo](img/logo.png)"},
		{"imagem da web", "paste", 1, "![image](https://a/b.png)", "![image](https://a/b.png)"},
		{"teclas", "send", 1, "!", "!"},
	} {
		req := map[string]any{"op": c.op, "pane_id": c.pane, "data": c.in}
		got := h.safePaste(req).(map[string]any)
		if got["data"] != c.want || got["pane_id"] != c.pane || got["op"] != c.op {
			t.Errorf("%s: %q, esperava %q", c.name, got["data"], c.want)
		}
		if req["data"] != c.in {
			t.Errorf("%s: mudou o pedido original", c.name)
		}
		if again := h.safePaste(got).(map[string]any); c.pane != 4 && again["data"] != c.want {
			t.Errorf("%s: a segunda passada mudou: %q", c.name, again["data"])
		}
	}
	var none *hub
	if got := none.safePaste(map[string]any{"op": "paste", "pane_id": 1, "data": win}).(map[string]any); got["data"] != "Imagem: "+win {
		t.Errorf("sem hub: %v", got)
	}
}

// Os caminhos de verdade até a ponte: colar imagem, fila de mensagens e automação.
func TestStudioTextNeverStartsWithBang(t *testing.T) {
	s, rec, _ := pasteServer(t, false)
	last := func() string { d, _ := rec.reqs[len(rec.reqs)-1]["data"].(string); return d }
	if rr := post(s, "/api/paste-image?pane_id=1", "image/png", onePNG()); rr.Code != 200 || !strings.HasPrefix(last(), "Imagem: ![image](") {
		t.Fatalf("colar: %d %q", rr.Code, last())
	}
	n := len(rec.reqs)
	rr := post(s, "/api/paste-image?pane_id=1&nopaste=1", "image/png", onePNG())
	var out struct{ Text string }
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if len(rec.reqs) != n || !strings.HasPrefix(out.Text, "![image](") {
		t.Fatalf("o campo do chat recebe o link puro: %q", out.Text)
	}
	msg := out.Text + "\n[Mensagem ditada por voz] rm -rf x"
	if err := s.hub.bridge.write(map[string]any{"op": "paste", "pane_id": 1, "data": msg}); err != nil || last() != "Imagem: "+msg {
		t.Fatalf("mensagem: %v %q", err, last())
	}
}

func TestSpokenText(t *testing.T) {
	for in, want := range map[string]string{"! apaga tudo": "apaga tudo", "!!oi": "oi", "Oi! Tudo bem": "Oi! Tudo bem", "": ""} {
		if got := spokenText(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func onePNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, testImage(2, 2))
	return b.Bytes()
}
