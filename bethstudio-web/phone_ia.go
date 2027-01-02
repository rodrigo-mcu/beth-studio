package main

// phone_ia.go — conversa com IA no app do celular: as rotas /api/phone/ia/* (sessão do celular) e a tela
// do PC (/api/ia-chat, só no PC). O motor está em internal/iachat; o contrato, em docs/phone-ia-api.md.
//
// Duas formas de responder: o programa oficial já logado neste PC (phone_ia_sources.go) ou uma chave de API
// guardada no cofre. callFor (voice.go) não serve aqui: aceita variável de ambiente e endereço trocado. O texto da conversa nunca vai para log nem para o registro de gasto.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bethstudio-web/internal/iachat"
)

const (
	phoneIARoute = "/api/phone/ia/"
	iaChatRoute  = "/api/ia-chat"
	iaChatDir    = "conversas-ia"
	iaListPage   = 50
)

var iaChat struct {
	sync.Mutex
	e *iachat.Engine
}

// iaEngine abre o motor no primeiro uso: sem ninguém usando, nada é lido nem criado.
func iaEngine() (*iachat.Engine, error) {
	iaChat.Lock()
	defer iaChat.Unlock()
	if iaChat.e != nil {
		return iaChat.e, nil
	}
	iaCleanProg()
	e, err := iachat.Open(iaDeps(filepath.Join(dataDir(), iaChatDir)))
	if err != nil {
		log.Printf("ia: não abriu: %v", err)
		return nil, err
	}
	iaChat.e = e
	return e, nil
}

func iaDeps(dir string) iachat.Deps {
	return iachat.Deps{
		Dir: dir,
		// sem cópia no histórico de configurações: apagar tem de apagar
		Write:   func(path string, b []byte) error { return writeDurablePerm(path, b, 0o600) },
		Key:     func(provider string) string { k, _ := secrets.get(provider, nil); return k },
		Alive:   func(device string) bool { return phone.deviceAlive(device) },
		Logf:    log.Printf,
		Sources: iaSrc.now,
		OnUsage: func(u iachat.Usage) {
			if u.Code == "entrar" || u.Code == "cota" {
				iaSrc.stale()
			}
			rec := UsageRecord{TS: time.Now(), Func: "conversa", Provider: u.Provider, Model: u.Model, InTokens: u.In, OutTokens: u.Out,
				Estimated: u.Estimated, Ms: u.Took.Milliseconds(), OK: u.OK, Error: u.Code, CostUSD: u.CostUSD, PriceSource: "reference",
				Price: &UsagePrice{InPerM: u.Rates.In, OutPerM: u.Rates.Out}}
			if u.Rates == (iachat.Rates{}) { // cota ou saldo da pessoa: o Studio não sabe o preço
				rec.PriceSource, rec.Price = "none", nil
			}
			if err := usageLog.append(rec); err != nil {
				log.Printf("uso de IA: não foi possível gravar: %v", err)
			}
		},
	}
}

// iaClose encerra os programas das conversas abertas, na saída do Studio.
func iaClose() {
	iaChat.Lock()
	e := iaChat.e
	iaChat.Unlock()
	if e != nil {
		e.Close()
	}
}

// iaDropDevices para as respostas de aparelho que saiu ou foi revogado. Não abre o motor à toa.
func iaDropDevices(alive func(string) bool) {
	iaChat.Lock()
	e := iaChat.e
	iaChat.Unlock()
	if e != nil {
		e.DropDevices(alive)
	}
}

func iaFail(w http.ResponseWriter, err *iachat.Error) {
	out := map[string]any{"error": err.Msg, "codigo": err.Code}
	for k, v := range err.Data {
		out[k] = v
	}
	writeJSON(w, err.Status, out)
}

func iaBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		iaFail(w, &iachat.Error{Status: http.StatusUnsupportedMediaType, Code: "pedido", Msg: "use application/json"})
		return false
	}
	// o JSON escapa o texto: folga sobre o limite, conferido de novo no motor
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*iachat.MaxText)).Decode(v)
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		iaFail(w, &iachat.Error{Status: http.StatusRequestEntityTooLarge, Code: "texto_grande", Msg: "A mensagem é grande demais."})
	case err != nil:
		iaFail(w, &iachat.Error{Status: http.StatusBadRequest, Code: "pedido", Msg: "Pedido inválido."})
	}
	return err == nil
}

// servePhoneIA: device é o aparelho da sessão (servePhoneAuthed).
func (s *server) servePhoneIA(w http.ResponseWriter, r *http.Request, device string) {
	e, err := iaEngine()
	if err != nil {
		iaFail(w, &iachat.Error{Status: http.StatusInternalServerError, Code: "indisponivel", Msg: "O PC não conseguiu abrir as conversas com IA."})
		return
	}
	done := func(v any, err *iachat.Error) {
		if err != nil {
			iaFail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, v)
	}
	ok := map[string]bool{"ok": true}
	part := strings.Split(strings.TrimPrefix(r.URL.Path, phoneIARoute), "/")
	route := r.Method + " " + part[0]
	if len(part) > 1 {
		route += "/*"
	}
	if len(part) == 3 {
		route += "/" + part[2]
	}
	if len(part) > 3 {
		http.NotFound(w, r)
		return
	}
	switch route {
	case "GET catalogo":
		iaSrc.refresh(iaProbeWait, e.NoteEmpty)
		writeJSON(w, http.StatusOK, e.Catalog(device, r.URL.Query().Get("todos") == "1"))
	case "POST consentimento":
		var q struct {
			Provider string `json:"provedor"`
			Yes      bool   `json:"aceito"`
			Version  int    `json:"versao"`
		}
		if !iaBody(w, r, &q) {
			return
		}
		if q.Yes && q.Version != e.ConsentVersionOf(q.Provider) { // a pessoa leu outro texto
			iaFail(w, &iachat.Error{Status: http.StatusConflict, Code: "consentimento_versao", Msg: "Atualize o aplicativo para ler o aviso atual."})
			return
		}
		done(ok, e.SetConsent(device, q.Provider, q.Yes))
	case "GET conversas":
		before, _ := strconv.ParseInt(r.URL.Query().Get("antes"), 10, 64)
		list, more, deleted := e.List(before, iaListPage)
		writeJSON(w, http.StatusOK, map[string]any{"conversas": list, "mais": more, "apagadas": deleted})
	case "GET conversas/*":
		e.Arrive(device, part[1])
		c, err := e.Get(part[1])
		if err != nil {
			iaFail(w, err)
			return
		}
		// marca: o app com a conversa aberta pergunta de tempos em tempos e só recebe se mudou
		b, _ := json.Marshal(c)
		sum := sha256.Sum256(b)
		mark := hex.EncodeToString(sum[:8])
		if r.URL.Query().Get("tenho") == mark {
			writeJSON(w, http.StatusOK, map[string]any{"igual": true, "marca": mark})
			return
		}
		writeJSON(w, http.StatusOK, struct {
			*iachat.Conversation
			Mark string `json:"marca"`
		}{c, mark})
	case "PATCH conversas/*":
		var q struct {
			Title string `json:"titulo"`
		}
		if iaBody(w, r, &q) {
			c, err := e.Rename(part[1], q.Title)
			done(c, err)
		}
	case "DELETE conversas/*":
		done(ok, e.Delete(part[1]))
	case "POST conversas/*/mensagens":
		var q iachat.SendReq
		if iaBody(w, r, &q) {
			res, err := e.Send(device, part[1], q)
			done(res, err)
		}
	case "GET respostas/*/eventos":
		after, err := strconv.Atoi(r.URL.Query().Get("depois"))
		if err != nil {
			after = 0
		}
		p, perr := e.Poll(r.Context(), part[1], after)
		done(p, perr)
	case "POST respostas/*/permissao":
		var q struct {
			Ask     string `json:"pedido"`
			Allow   *bool  `json:"permitir"`
			Session bool   `json:"sessao"`
		}
		if !iaBody(w, r, &q) {
			return
		}
		if q.Allow == nil {
			iaFail(w, &iachat.Error{Status: http.StatusBadRequest, Code: "pedido", Msg: "Pedido inválido."})
			return
		}
		done(ok, e.Answer(part[1], q.Ask, *q.Allow, q.Session))
	case "POST respostas/*/parar":
		done(ok, e.Stop(part[1]))
	default:
		http.NotFound(w, r)
	}
}

// serveIAChat: Configurações → Celular → Conversa com IA. Ligar, limite, provedores e apagar tudo, só no PC.
func (s *server) serveIAChat(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "só no computador"})
		return
	}
	e, err := iaEngine()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "não foi possível abrir a pasta das conversas com IA"})
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET " + iaChatRoute:
		iaSrc.refresh(iaProbeWait, e.NoteEmpty)
	case "POST " + iaChatRoute:
		var q struct {
			On      *bool           `json:"ligado"`
			Limit   *float64        `json:"limite_usd"`
			Allowed map[string]bool `json:"liberados"`
		}
		if !iaBody(w, r, &q) {
			return
		}
		old := e.Config()
		c := iachat.Config{On: old.On, LimitUSD: old.LimitUSD, Blocked: map[string]bool{}}
		for id, b := range old.Blocked {
			c.Blocked[id] = b
		}
		if q.On != nil {
			c.On = *q.On
		}
		if q.Limit != nil {
			c.LimitUSD = *q.Limit
		}
		for id, yes := range q.Allowed {
			c.Blocked[id] = !yes
		}
		if err := e.SetConfig(c); err != nil {
			iaFail(w, err)
			return
		}
	case "POST " + iaChatRoute + "/apagar":
		if err := e.DeleteAll(); err != nil {
			iaFail(w, err)
			return
		}
	default:
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, e.Admin())
}
