package main

// debug_pprof.go — perfil do próprio Studio para achar consumo alto de CPU
// (em 2026-11-29 o bethstudio-web chegou a 2,6 núcleos e não havia como ver
// onde). Só no PC e com o token do Studio, como o resto de /api/:
//
//	/api/debug/pprof/profile?seconds=20   CPU
//	/api/debug/pprof/goroutine?debug=1    goroutines
//	/api/debug/pprof/heap                 memória

import (
	"net/http"
	"net/http/pprof"
	"strings"
)

func servePprof(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/debug/pprof/")
	switch name {
	case "profile":
		pprof.Profile(w, r)
	case "trace":
		pprof.Trace(w, r)
	case "symbol":
		pprof.Symbol(w, r)
	case "cmdline":
		http.NotFound(w, r) // a linha de comando não sai daqui
	case "":
		pprof.Index(w, r)
	default:
		pprof.Handler(name).ServeHTTP(w, r)
	}
}
