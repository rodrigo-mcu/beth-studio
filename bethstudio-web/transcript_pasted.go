package main

// transcript_pasted.go — o Claude Code embrulha texto colado em
// <pasted_content id="8e02">…</pasted_content id="8e02">. O chat manda a mensagem de várias
// linhas como colagem, então as marcas apareciam na mensagem da própria pessoa. Aqui elas
// saem e o texto fica. Só saem em par, com o mesmo id: marca solta é texto de alguém.

import (
	"regexp"
	"strings"
)

var pastedOpenRe = regexp.MustCompile(`<pasted_content id="([0-9A-Za-z_-]{1,64})">\n?`)

func unwrapPasted(s string) string {
	if !strings.Contains(s, "<pasted_content id=") {
		return s
	}
	var parts []string
	rest, from, found := s, 0, false
	for {
		m := pastedOpenRe.FindStringSubmatchIndex(rest[from:])
		if m == nil {
			break
		}
		body := from + m[1]
		end := `</pasted_content id="` + rest[from+m[2]:from+m[3]] + `">`
		n := strings.Index(rest[body:], end)
		if n < 0 {
			from = body
			continue
		}
		parts = append(parts, strings.Trim(rest[:from+m[0]], "\n"), strings.TrimSuffix(rest[body:body+n], "\n"))
		rest, from, found = rest[body+n+len(end):], 0, true
	}
	if !found {
		return s
	}
	parts = append(parts, strings.Trim(rest, "\n"))
	out := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n")
}
