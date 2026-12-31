package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type fakeSettingsProc struct{ focus, kill int }

func (f *fakeSettingsProc) Focus() { f.focus++ }
func (f *fakeSettingsProc) Kill()  { f.kill++ }

func settingsWinCall(s *server, method, body, remote string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.serveSettingsWindow(rec, httptest.NewRequest(method, "/api/settings/window", strings.NewReader(body)), remote)
	return rec
}

// drain devolve os ui_open que chegaram a um cliente.
func drainUIOpen(c *client) string {
	var got []string
	for {
		select {
		case b := <-c.out:
			if s := string(b); strings.Contains(s, "ui_open") {
				got = append(got, s)
			}
		default:
			return strings.Join(got, "\n")
		}
	}
}

func TestSettingsWindowSingle(t *testing.T) {
	proc := &fakeSettingsProc{}
	started := 0
	var exit func(bool)
	prev := startSettingsWindow
	startSettingsWindow = func(_ *server, _ string, onExit func(bool)) (termProc, error) {
		started++
		exit = onExit
		return proc, nil
	}
	t.Cleanup(func() { startSettingsWindow = prev })
	s := &server{hub: newHub(false)}
	c := s.hub.add()

	for _, sec := range []string{"aparencia", "provedores"} {
		if rec := settingsWinCall(s, http.MethodPost, `{"action":"open","section":"`+sec+`"}`, ""); rec.Code != http.StatusOK {
			t.Fatalf("abrir %s: %d %s", sec, rec.Code, rec.Body)
		}
	}
	if started != 1 || proc.focus != 1 {
		t.Fatalf("processos=%d focos=%d, quero 1 e 1", started, proc.focus)
	}
	if got := drainUIOpen(c); !strings.Contains(got, "config-janela:provedores") {
		t.Fatalf("a janela aberta não soube da seção: %q", got)
	}
	if b := settingsWinCall(s, http.MethodGet, "", "").Body.String(); !strings.Contains(b, `"open":true`) || !strings.Contains(b, "provedores") {
		t.Fatalf("estado: %s", b)
	}
	exit(false)
	if got := drainUIOpen(c); !strings.Contains(got, "config-janela-fechou") {
		t.Fatalf("aviso de fechada: %q", got)
	}
	// fechada: o pedido seguinte abre outra; esta falha e a página fica sabendo da seção
	settingsWinCall(s, http.MethodPost, `{"action":"open","section":"sobre"}`, "")
	exit(true)
	if got := drainUIOpen(c); started != 2 || !strings.Contains(got, "config-janela-falhou:sobre") {
		t.Fatalf("processos=%d aviso=%q", started, got)
	}
	s.hub.settingsWin.close() // sem janela: nada a fazer
	settingsWinCall(s, http.MethodPost, `{"action":"open","section":"sobre"}`, "")
	s.hub.settingsWin.close()
	if proc.kill != 1 {
		t.Fatalf("sair do Studio: kill=%d, quero 1", proc.kill)
	}
}

// As Estatísticas do Router são outra janela: não tocam na de Configurações nem nos avisos dela.
func TestStatsWindowSeparate(t *testing.T) {
	procs := map[string]*fakeSettingsProc{}
	exits := map[string]func(bool){}
	prev := startSettingsWindow
	startSettingsWindow = func(_ *server, section string, onExit func(bool)) (termProc, error) {
		procs[section], exits[section] = &fakeSettingsProc{}, onExit
		return procs[section], nil
	}
	t.Cleanup(func() { startSettingsWindow = prev })
	s := &server{hub: newHub(false)}
	c := s.hub.add()
	settingsWinCall(s, http.MethodPost, `{"action":"open","section":"sobre"}`, "")
	for range 2 {
		if rec := settingsWinCall(s, http.MethodPost, `{"action":"stats"}`, ""); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	if len(procs) != 2 || procs[statsSection].focus != 1 || procs["sobre"].focus != 0 {
		t.Fatalf("janelas: %+v", procs)
	}
	if b := settingsWinCall(s, http.MethodGet, "", "").Body.String(); !strings.Contains(b, `"sobre"`) {
		t.Fatalf("a seção das Configurações mudou: %s", b)
	}
	exits[statsSection](false)
	if got := drainUIOpen(c); got != "" {
		t.Fatalf("aviso a mais: %q", got)
	}
	settingsWinCall(s, http.MethodPost, `{"action":"stats"}`, "")
	exits[statsSection](true)
	if got := drainUIOpen(c); !strings.Contains(got, "estatisticas-janela-falhou") || strings.Contains(got, "config-janela") {
		t.Fatalf("aviso de falha: %q", got)
	}
}

func TestSettingsWindowRequests(t *testing.T) {
	prev := startSettingsWindow
	startSettingsWindow = func(*server, string, func(bool)) (termProc, error) {
		t.Fatal("não deveria abrir")
		return nil, nil
	}
	t.Cleanup(func() { startSettingsWindow = prev })
	s := &server{hub: newHub(false)}
	c := s.hub.add()
	for _, tc := range []struct {
		method, body, remote string
		code                 int
		event                string
	}{
		{"POST", `{"action":"open","section":"aparencia"}`, "chave", 403, ""},
		{"GET", ``, "chave", 403, ""},
		{"PUT", ``, "", 405, ""},
		{"POST", `nada`, "", 400, ""},
		{"POST", `{"action":"open","section":"../x"}`, "", 400, ""},
		{"POST", `{"action":"open"}`, "", 400, ""},
		{"POST", `{"action":"outra"}`, "", 400, ""},
		{"POST", `{"action":"studio","what":"reload"}`, "", 400, ""},
		{"POST", `{"action":"studio","what":"config","section":"A b"}`, "", 400, ""},
		{"POST", `{"action":"studio","what":"parados"}`, "", 200, `"parados"`},
		{"POST", `{"action":"studio","what":"pausa"}`, "", 200, `"pausa"`},
		{"POST", `{"action":"studio","what":"terminal:12"}`, "", 200, `"terminal:12"`},
		{"POST", `{"action":"studio","what":"terminal:x"}`, "", 400, ""},
		{"POST", `{"action":"studio","what":"config","section":"ponte-rede"}`, "", 200, `"config:ponte-rede"`},
		{"POST", `{"action":"studio","what":"config-abrir","section":"claude-studio"}`, "", 200, `"config-abrir:claude-studio"`},
		{"POST", `{"action":"studio","what":"config-abrir"}`, "", 400, ""},
		{"POST", `{"action":"open","section":"@estatisticas"}`, "", 400, ""},
		{"POST", `{"action":"stats"}`, "chave", 403, ""},
	} {
		rec := settingsWinCall(s, tc.method, tc.body, tc.remote)
		got := drainUIOpen(c)
		if rec.Code != tc.code || (tc.event == "") != (got == "") || !strings.Contains(got, tc.event) {
			t.Errorf("%s %s: código %d (quero %d), aviso %q (quero %q)", tc.method, tc.body, rec.Code, tc.code, got, tc.event)
		}
	}
}

func TestFitWinPlace(t *testing.T) {
	work := [4]int{0, 0, 1920, 1040}
	left := [4]int{-1920, 0, 1920, 1040}
	for name, tc := range map[string]struct {
		in   winPlace
		work [4]int
		want winPlace
	}{
		"no lugar":                    {winPlace{100, 50, 1000, 700, true}, work, winPlace{100, 50, 1000, 700, true}},
		"monitor à esquerda":          {winPlace{-1800, 50, 1000, 700, false}, left, winPlace{-1800, 50, 1000, 700, false}},
		"entre dois monitores":        {winPlace{1500, 50, 1000, 700, false}, work, winPlace{1500, 50, 1000, 700, false}},
		"monitor que não existe mais": {winPlace{2500, 300, 1000, 700, false}, work, winPlace{920, 300, 1000, 700, false}},
		"barra acima da tela":         {winPlace{100, -900, 1000, 700, false}, work, winPlace{100, 0, 1000, 700, false}},
		"maior que a tela, fora dela": {winPlace{5000, 5000, 3000, 2000, false}, work, winPlace{0, 0, 1920, 1040, false}},
		"pequena demais":              {winPlace{100, 50, 200, 100, false}, work, winPlace{100, 50, settingsWinMinW, settingsWinMinH, false}},
	} {
		if got := fitWinPlace(tc.in, tc.work, settingsWinMinW, settingsWinMinH); got != tc.want {
			t.Errorf("%s: %+v, quero %+v", name, got, tc.want)
		}
	}
}

func TestWinPlaceFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings-window.json")
	if _, ok := loadWinPlace(path); ok {
		t.Fatal("sem arquivo não há posição")
	}
	want := winPlace{-1200, 40, 900, 640, true}
	if err := saveWinPlace(path, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadWinPlace(path); !ok || got != want {
		t.Fatalf("lido %+v (%v)", got, ok)
	}
	if err := saveWinPlace(path, winPlace{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadWinPlace(path); ok {
		t.Fatal("tamanho zero não vale")
	}
}
