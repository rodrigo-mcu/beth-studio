package main

// http_watch.go — pedido HTTP lento (freeze.log), erro 5xx e panic (events.log). A rota vai
// sem query, sem corpo e sem os trechos variáveis.

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"
)

// logRoute: só os trechos fixos da API; o resto vira "*".
func logRoute(path string) string {
	if !strings.HasPrefix(path, "/api/") {
		switch path {
		case "/ws", "/healthz", "/":
			return path
		}
		return "arquivo"
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) > 4 {
		parts = parts[:4]
	}
	for i, p := range parts {
		if !routePartOK(p) {
			parts[i] = "*"
		}
	}
	return "/" + strings.Join(parts, "/")
}

func routePartOK(p string) bool {
	if p == "" || len(p) > 20 {
		return false
	}
	for _, r := range p {
		if (r < 'a' || r > 'z') && r != '-' {
			return false
		}
	}
	return true
}

// waitsByDesign: rotas que esperam o usuário, uma rede ou um agente; lentas por natureza.
func waitsByDesign(route string) bool {
	for _, p := range []string{"/ws", "/api/ponte", "/api/pick-folder", "/api/local-file/open-dialog", "/api/local-file/save-as",
		"/api/voice", "/api/db", "/api/ssh", "/api/serial", "/api/vps", "/api/update", "/api/perf", "/api/admin-shell",
		"/api/debug", "/api/phone", "/api/remote", "/api/temp-clean", "/api/term", "/api/wsl", "/api/ai-usage"} {
		if strings.HasPrefix(route, p) {
			return true
		}
	}
	return false
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush: o ditado ao vivo (voicestream.go) pede http.Flusher.
func (w *statusWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// watchHTTP cronometra o pedido e registra erro 5xx e panic. O panic segue o caminho dele
// (o net/http fecha a conexão), como antes.
func watchHTTP(w http.ResponseWriter, r *http.Request, serve func(http.ResponseWriter, *http.Request)) {
	route := logRoute(r.URL.Path)
	defer notePanic(route)
	if route == "/ws" { // a conexão vive horas e é sequestrada (Hijack)
		serve(w, r)
		return
	}
	if !waitsByDesign(route) {
		defer slowOp(slowHTTP, "etapa=pedido_http rota=%s metodo=%s", route, logMethod(r.Method))()
	}
	sw := &statusWriter{ResponseWriter: w}
	serve(sw, r)
	if sw.code >= 500 {
		eventsLog.note("studio", "ERRO http rota=%s metodo=%s status=%d", route, logMethod(r.Method), sw.code)
	}
}

func logMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return m
	}
	return "outro"
}

func notePanic(route string) {
	p := recover()
	if p == nil {
		return
	}
	if p != http.ErrAbortHandler {
		eventsLog.note("studio", "ERRO panic rota=%s erro=%s em=%s", route, redactText(fmt.Sprint(p)), panicPlace(debug.Stack()))
	}
	panic(p)
}

// panicPlace: as primeiras linhas do programa na pilha (arquivo:linha, sem pasta).
func panicPlace(stack []byte) string {
	var out []string
	for _, l := range strings.Split(string(stack), "\n") {
		l = strings.TrimSpace(l)
		i := strings.LastIndex(l, ".go:")
		if i < 0 {
			continue
		}
		l = l[strings.LastIndexAny(l[:i], `/\`)+1:]
		if j := strings.IndexByte(l, ' '); j > 0 {
			l = l[:j]
		}
		if strings.HasPrefix(l, "stack.go") || strings.HasPrefix(l, "panic.go") || strings.HasPrefix(l, "http_watch.go") {
			continue
		}
		if out = append(out, l); len(out) == 5 {
			break
		}
	}
	return strings.Join(out, "<")
}
