package main

// mcp_catalog.go — um servidor MCP cadastrado uma vez e aplicado nos agentes
// que a ponte já conhece (Claude, Codex, Grok, Cursor, Muse, OpenCode), no
// Windows e no WSL. Não mexe em beth-ponte nem numa entrada com o mesmo nome
// feita à mão. Cada arquivo ganha uma cópia .beth-mcp.bak na primeira gravação.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const mcpCatalogFile = "mcp-catalog.json"

var (
	mcpNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,40}$`)
	mcpEnvRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

type mcpServer struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

type mcpCatalog struct {
	Servers []mcpServer `json:"servers"`
}

func mcpCatalogPath() string { return filepath.Join(ponteDataDir(), mcpCatalogFile) }

func mcpCatalogLoad() (mcpCatalog, error) {
	var cat mcpCatalog
	b, err := os.ReadFile(mcpCatalogPath())
	if err != nil {
		if os.IsNotExist(err) {
			return cat, nil
		}
		return cat, err
	}
	if len(b) > 1<<20 {
		return cat, errors.New("cadastro grande demais")
	}
	if err := json.Unmarshal(b, &cat); err != nil {
		return cat, errors.New("o cadastro não é um JSON válido")
	}
	if cat.Servers == nil {
		cat.Servers = []mcpServer{}
	}
	return cat, nil
}

func mcpCatalogSave(cat mcpCatalog) error {
	norm, err := mcpNormalize(cat.Servers)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(mcpCatalog{Servers: norm}, "", "  ")
	if err != nil {
		return err
	}
	return writeDurablePerm(mcpCatalogPath(), append(b, '\n'), 0o600)
}

func mcpNormalize(in []mcpServer) ([]mcpServer, error) {
	if len(in) > 24 {
		return nil, errors.New("no máximo 24 servidores")
	}
	seen := map[string]bool{}
	out := make([]mcpServer, 0, len(in))
	for _, s := range in {
		s.Name = strings.TrimSpace(s.Name)
		s.Command = strings.TrimSpace(s.Command)
		if !mcpNameRe.MatchString(s.Name) {
			return nil, fmt.Errorf("nome inválido: %q", s.Name)
		}
		if strings.EqualFold(s.Name, "beth-ponte") {
			return nil, errors.New("o nome beth-ponte é da ponte")
		}
		if seen[strings.ToLower(s.Name)] {
			return nil, fmt.Errorf("nome repetido: %s", s.Name)
		}
		seen[strings.ToLower(s.Name)] = true
		if s.Command == "" || strings.ContainsAny(s.Command, "\r\n") || len(s.Command) > 512 {
			return nil, fmt.Errorf("%s: comando inválido", s.Name)
		}
		if len(s.Args) > 32 {
			return nil, fmt.Errorf("%s: argumentos demais", s.Name)
		}
		args := make([]string, 0, len(s.Args))
		for _, a := range s.Args {
			if strings.ContainsAny(a, "\r\n") || len(a) > 512 {
				return nil, fmt.Errorf("%s: argumento inválido", s.Name)
			}
			args = append(args, a)
		}
		s.Args = args
		if len(s.Env) > 24 {
			return nil, fmt.Errorf("%s: variáveis demais", s.Name)
		}
		env := map[string]string{}
		for k, v := range s.Env {
			k = strings.TrimSpace(k)
			if !mcpEnvRe.MatchString(k) || strings.ContainsAny(v, "\r\n") || len(v) > 4096 {
				return nil, fmt.Errorf("%s: variável %q inválida", s.Name, k)
			}
			env[k] = v
		}
		if len(env) == 0 {
			s.Env = nil
		} else {
			s.Env = env
		}
		out = append(out, s)
	}
	return out, nil
}

func mcpSameArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mcpCmdOf(m map[string]any) (string, []string) {
	cmd, _ := m["command"].(string)
	return cmd, mcpStringList(m["args"])
}

func mcpCmdOfList(m map[string]any) (string, []string) {
	all := mcpStringList(m["command"])
	if len(all) == 0 {
		return "", nil
	}
	return all[0], all[1:]
}

func mcpStringList(v any) []string {
	switch a := v.(type) {
	case []any:
		out := make([]string, 0, len(a))
		for _, x := range a {
			s, ok := x.(string)
			if !ok {
				return nil
			}
			out = append(out, s)
		}
		return out
	case []string:
		return append([]string{}, a...)
	default:
		return nil
	}
}

func mcpEnvMap(env map[string]string) any {
	if len(env) == 0 {
		return nil
	}
	m := map[string]any{}
	for k, v := range env {
		m[k] = v
	}
	return m
}

type mcpNote struct {
	Tool   string
	Side   string
	Name   string
	Status string // added, updated, removed, skipped, absent, unchanged
}

func (n mcpNote) line() string {
	where := n.Tool + " (" + n.Side + ")"
	switch n.Status {
	case "added":
		return where + ": " + n.Name + " gravado"
	case "updated":
		return where + ": " + n.Name + " atualizado"
	case "removed":
		return where + ": " + n.Name + " removido"
	case "skipped":
		return where + ": " + n.Name + " já existia, não mexi"
	case "absent":
		return where + ": " + n.Name + " não estava"
	default:
		return where + ": " + n.Name + " já estava assim"
	}
}

// mcpTouchBucket aplica a lista num mapa de servidores. changed diz se o mapa mudou.
func mcpTouchBucket(bucket map[string]any, servers []mcpServer, action string, ours func(map[string]any) (string, []string), entry func(mcpServer) map[string]any) (bool, []mcpNote) {
	changed := false
	notes := make([]mcpNote, 0, len(servers))
	for _, s := range servers {
		cur, has := bucket[s.Name].(map[string]any)
		note := mcpNote{Name: s.Name}
		switch action {
		case "add":
			next := entry(s)
			if has {
				cmd, args := ours(cur)
				if cmd != s.Command || !mcpSameArgs(args, s.Args) {
					note.Status = "skipped"
					notes = append(notes, note)
					continue
				}
				if mcpJSONEqual(cur, next) {
					note.Status = "unchanged"
					notes = append(notes, note)
					continue
				}
				bucket[s.Name] = next
				note.Status = "updated"
				changed = true
			} else {
				bucket[s.Name] = next
				note.Status = "added"
				changed = true
			}
		case "remove":
			if !has {
				note.Status = "absent"
				notes = append(notes, note)
				continue
			}
			cmd, args := ours(cur)
			if cmd != s.Command || !mcpSameArgs(args, s.Args) {
				note.Status = "skipped"
				notes = append(notes, note)
				continue
			}
			delete(bucket, s.Name)
			note.Status = "removed"
			changed = true
		}
		notes = append(notes, note)
	}
	return changed, notes
}

func mcpJSONEqual(a, b map[string]any) bool {
	ja, ea := json.Marshal(a)
	jb, eb := json.Marshal(b)
	return ea == nil && eb == nil && bytes.Equal(ja, jb)
}

func mcpStdEntry(s mcpServer) map[string]any {
	e := map[string]any{"command": s.Command, "args": s.Args}
	if env := mcpEnvMap(s.Env); env != nil {
		e["env"] = env
	}
	return e
}

func mcpMuseEntry(s mcpServer) map[string]any {
	e := mcpStdEntry(s)
	e["type"] = "stdio"
	e["mode"] = "optional"
	e["framing"] = "line_delimited_json"
	return e
}

func mcpOpenCodeEntry(s mcpServer) map[string]any {
	cmd := make([]any, 0, 1+len(s.Args))
	cmd = append(cmd, s.Command)
	for _, a := range s.Args {
		cmd = append(cmd, a)
	}
	e := map[string]any{
		"type":    "local",
		"command": cmd,
		"timeout": map[string]any{"startup": 20000, "execution": 600000},
	}
	if env := mcpEnvMap(s.Env); env != nil {
		e["environment"] = env
	}
	return e
}

func mcpJSONApply(raw []byte, servers []mcpServer, action, kind string) ([]byte, []mcpNote, error) {
	if len(raw) > 32<<20 {
		return nil, nil, errors.New("arquivo grande demais, não mexi")
	}
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		clean := raw
		if c, err := ponteJSONC(raw); err == nil {
			clean = c
		}
		if err := json.Unmarshal(stripBOM(clean), &root); err != nil {
			return nil, nil, fmt.Errorf("não é um JSON válido (%v): não mexi", err)
		}
	}
	var notes []mcpNote
	var changed bool
	switch kind {
	case "opencode":
		mcp, _ := root["mcp"].(map[string]any)
		if mcp == nil {
			mcp = map[string]any{}
		}
		serversMap, _ := mcp["servers"].(map[string]any)
		if serversMap == nil {
			serversMap = map[string]any{}
		}
		changed, notes = mcpTouchBucket(serversMap, servers, action, mcpCmdOfList, mcpOpenCodeEntry)
		if changed {
			mcp["servers"] = serversMap
			root["mcp"] = mcp
		}
	default:
		key := "mcpServers"
		serversMap, _ := root[key].(map[string]any)
		if serversMap == nil {
			serversMap = map[string]any{}
		}
		entry := mcpStdEntry
		if kind == "muse" {
			entry = mcpMuseEntry
		}
		changed, notes = mcpTouchBucket(serversMap, servers, action, mcpCmdOf, entry)
		if changed {
			root[key] = serversMap
			if kind == "muse" {
				if _, ok := root["schema_version"]; !ok {
					root["schema_version"] = 1
				}
			}
		}
	}
	if !changed {
		return nil, notes, nil
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, notes, err
	}
	return append(b, '\n'), notes, nil
}

func mcpTomlBegin(name string) string { return "# bethstudio-mcp-begin " + name + "\n" }
func mcpTomlEnd(name string) string   { return "# bethstudio-mcp-end " + name + "\n" }

func mcpTomlHasForeign(rest, name string) bool {
	return strings.Contains(rest, "[mcp_servers."+name+"]") || strings.Contains(rest, `[mcp_servers."`+name+`"]`)
}

func mcpTomlCut(s, name string) (string, bool, error) {
	begin, end := mcpTomlBegin(name), mcpTomlEnd(name)
	bi := strings.Index(s, begin)
	if bi < 0 {
		return s, false, nil
	}
	ei := strings.Index(s[bi:], end)
	if ei < 0 {
		return s, false, fmt.Errorf("%s: bloco incompleto, não mexi", name)
	}
	ei = bi + ei + len(end)
	return s[:bi] + s[ei:], true, nil
}

func mcpTomlBlockHeader(s mcpServer) string {
	var b strings.Builder
	b.WriteString(mcpTomlBegin(s.Name))
	fmt.Fprintf(&b, "[mcp_servers.\"%s\"]\n", strings.ReplaceAll(s.Name, `"`, ""))
	b.WriteString("command = " + tomlString(s.Command) + "\n")
	qs := make([]string, len(s.Args))
	for i, a := range s.Args {
		qs[i] = tomlString(a)
	}
	b.WriteString("args = [" + strings.Join(qs, ", ") + "]\n")
	if len(s.Env) > 0 {
		keys := make([]string, 0, len(s.Env))
		for k := range s.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + " = " + tomlString(s.Env[k])
		}
		b.WriteString("env = { " + strings.Join(parts, ", ") + " }\n")
	}
	b.WriteString("startup_timeout_sec = 20\n")
	b.WriteString(mcpTomlEnd(s.Name))
	return b.String()
}

func mcpTomlApply(raw []byte, servers []mcpServer, action string) ([]byte, []mcpNote, error) {
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	notes := make([]mcpNote, 0, len(servers))
	changed := false
	for _, srv := range servers {
		rest, found, err := mcpTomlCut(s, srv.Name)
		if err != nil {
			return nil, nil, err
		}
		note := mcpNote{Name: srv.Name}
		switch action {
		case "add":
			if mcpTomlHasForeign(rest, srv.Name) {
				note.Status = "skipped"
				notes = append(notes, note)
				continue
			}
			block := mcpTomlBlockHeader(srv)
			base := strings.TrimRight(rest, "\n")
			next := block
			if base != "" {
				next = base + "\n\n" + block
			}
			prev := strings.TrimRight(s, "\n")
			got := strings.TrimRight(next, "\n")
			if found && got == prev {
				note.Status = "unchanged"
			} else if found {
				note.Status = "updated"
				changed = true
				s = next
			} else {
				note.Status = "added"
				changed = true
				s = next
			}
		case "remove":
			if !found {
				if mcpTomlHasForeign(s, srv.Name) {
					note.Status = "skipped"
				} else {
					note.Status = "absent"
				}
				notes = append(notes, note)
				continue
			}
			s = rest
			note.Status = "removed"
			changed = true
		}
		notes = append(notes, note)
	}
	if !changed {
		return nil, notes, nil
	}
	s = strings.TrimRight(s, "\n")
	if strings.TrimSpace(s) == "" {
		return []byte{}, notes, nil
	}
	return []byte(s + "\n"), notes, nil
}

func mcpSaveConfig(path string, old, next []byte) error {
	if next == nil {
		return nil
	}
	if bytes.Equal(old, next) {
		return nil
	}
	if len(old) > 0 {
		bak := path + ".beth-mcp.bak"
		if _, err := os.Stat(bak); os.IsNotExist(err) {
			if err := writeDurablePerm(bak, old, 0o600); err != nil {
				return fmt.Errorf("não consegui guardar a cópia de segurança: %w", err)
			}
		}
	}
	if len(bytes.TrimSpace(next)) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	perm := filePerm(path)
	if perm == 0 {
		perm = 0o644
	}
	return writeDurablePerm(path, next, perm)
}

func mcpRead(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return b, nil
}

// mcpApplyAt grava o cadastro nos arquivos de uma pasta de usuário.
// side é "Windows" ou "WSL <distro>", só para o texto. homeSide é "windows" ou "wsl"
// (o Muse e o OpenCode leem XDG_CONFIG_HOME no Windows).
func mcpApplyAt(home, homeSide, sideLabel string, servers []mcpServer, action string) []string {
	type target struct {
		tool string
		path string
		kind string // json, muse, opencode, toml
	}
	targets := []target{
		{"Claude", filepath.Join(home, ".claude.json"), "json"},
		{"Codex", filepath.Join(home, ".codex", "config.toml"), "toml"},
		{"Grok", filepath.Join(home, ".grok", "config.toml"), "toml"},
		{"Cursor", filepath.Join(home, ".cursor", "mcp.json"), "json"},
		{"Muse Code", ponteMuseConfigPath(homeSide, home), "muse"},
		{"OpenCode", ponteOpenCodeConfigPath(homeSide, home), "opencode"},
	}
	var lines []string
	for _, t := range targets {
		old, err := mcpRead(t.path)
		if err != nil {
			lines = append(lines, t.tool+" ("+sideLabel+"): "+err.Error())
			continue
		}
		var next []byte
		var notes []mcpNote
		switch t.kind {
		case "toml":
			next, notes, err = mcpTomlApply(old, servers, action)
		default:
			next, notes, err = mcpJSONApply(old, servers, action, t.kind)
		}
		if err != nil {
			lines = append(lines, t.tool+" ("+sideLabel+"): "+err.Error())
			continue
		}
		if err := mcpSaveConfig(t.path, old, next); err != nil {
			lines = append(lines, t.tool+" ("+sideLabel+"): "+err.Error())
			continue
		}
		for i := range notes {
			notes[i].Tool = t.tool
			notes[i].Side = sideLabel
			if notes[i].Status == "unchanged" || notes[i].Status == "absent" {
				continue
			}
			lines = append(lines, notes[i].line())
		}
	}
	return lines
}

func mcpApplyAll(ctx context.Context, servers []mcpServer, action string) ([]string, error) {
	if action != "add" && action != "remove" {
		return nil, errors.New("ação inválida")
	}
	if len(servers) == 0 {
		return []string{"Nenhum servidor cadastrado."}, nil
	}
	home, err := ponteToolHome(ctx, "windows", "")
	if err != nil {
		return nil, err
	}
	label := "Windows"
	if os.PathSeparator == '/' {
		label = "neste computador"
	}
	lines := mcpApplyAt(home, "windows", label, servers, action)
	for _, d := range listWSLDistros() {
		h, herr := ponteToolHome(ctx, "wsl", d)
		if herr != nil {
			lines = append(lines, "WSL "+d+": "+herr.Error())
			continue
		}
		lines = append(lines, mcpApplyAt(h, "wsl", "WSL "+d, servers, action)...)
	}
	if len(lines) == 0 {
		lines = []string{"Nada mudou."}
	}
	return lines, nil
}

func (s *server) serveMCPCatalog(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/mcp-catalog")
	if path == "" || path == "/" {
		cat, err := mcpCatalogLoad()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		distros := listWSLDistros()
		if distros == nil {
			distros = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"servers": cat.Servers, "distros": distros})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	switch path {
	case "/save":
		var body mcpCatalog
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		if err := mcpCatalogSave(body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		cat, _ := mcpCatalogLoad()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "servers": cat.Servers})
	case "/apply":
		var body struct {
			Action string `json:"action"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		cat, err := mcpCatalogLoad()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		lines, err := mcpApplyAll(r.Context(), cat.Servers, body.Action)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		added, skipped, failed := 0, 0, 0
		for _, ln := range lines {
			switch {
			case strings.Contains(ln, " gravado") || strings.Contains(ln, " atualizado") || strings.Contains(ln, " removido"):
				added++
			case strings.Contains(ln, "não mexi") || strings.Contains(ln, "já existia"):
				skipped++
			case strings.Contains(ln, ": ") && !strings.Contains(ln, "Nada mudou") && !strings.Contains(ln, "Nenhum servidor"):
				failed++
			}
		}
		if eventsLog != nil {
			eventsLog.note("studio", "MCP catalog %s gravados=%d pulados=%d erros=%d", body.Action, added, skipped, failed)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lines": lines})
	default:
		http.NotFound(w, r)
	}
}
