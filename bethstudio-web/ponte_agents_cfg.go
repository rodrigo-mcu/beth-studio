package main

// ponte_agents_cfg.go — registro da ponte no Muse Code e no OpenCode.
// Muse: ~/.config/muse/settings.json (schema_version 1, mcpServers no formato
// que o `muse mcp add` grava, hooks SessionStart e UserPromptSubmit).
// OpenCode: ~/.config/opencode/opencode.json(c), mcp.servers (o formato atual;
// uma entrada antiga em mcp.<nome> é atualizada no lugar) e o plugin
// ~/.config/opencode/plugins/beth-ponte.js.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const ponteOpenCodePluginMark = "beth-ponte-plugin"

// ponteUserConfigDir: a pasta de configuração do usuário no lado. No Windows,
// XDG_CONFIG_HOME vale quando está definida (o Muse e o OpenCode leem de lá).
func ponteUserConfigDir(side, home string) string {
	if side == "windows" {
		if x := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); x != "" {
			return x
		}
	}
	return filepath.Join(home, ".config")
}

func ponteMuseConfigPath(side, home string) string {
	return filepath.Join(ponteUserConfigDir(side, home), "muse", "settings.json")
}

// ponteOpenCodeConfigPath: o opencode.jsonc, ou o opencode.json se só ele existir.
func ponteOpenCodeConfigPath(side, home string) string {
	dir := filepath.Join(ponteUserConfigDir(side, home), "opencode")
	jsonc := filepath.Join(dir, "opencode.jsonc")
	js := filepath.Join(dir, "opencode.json")
	if _, err := os.Stat(jsonc); err == nil {
		return jsonc
	}
	if _, err := os.Stat(js); err == nil {
		return js
	}
	return jsonc
}

func ponteOpenCodePluginPath(side, home string) string {
	return filepath.Join(ponteUserConfigDir(side, home), "opencode", "plugins", "beth-ponte.js")
}

func hookCmdOf(h any) string {
	m, ok := h.(map[string]any)
	if !ok {
		return ""
	}
	s, _ := m["command"].(string)
	return s
}

func ponteJSONC(raw []byte) ([]byte, error) {
	s := string(stripBOM(raw))
	var b strings.Builder
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '*') {
			if s[i+1] == '/' {
				for i < len(s) && s[i] != '\n' {
					i++
				}
				b.WriteByte('\n')
				continue
			}
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i++
			}
			continue
		}
		b.WriteByte(c)
	}
	s = b.String()
	b.Reset()
	inStr, esc = false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			b.WriteByte(c)
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			b.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(s) && (s[j] == ' ' || s[j] == '\n' || s[j] == '\r' || s[j] == '\t') {
				j++
			}
			if j < len(s) && (s[j] == '}' || s[j] == ']') {
				continue
			}
		}
		b.WriteByte(c)
	}
	return []byte(b.String()), nil
}

func ponteUnmarshalConfig(raw []byte) (map[string]any, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return root, nil
	}
	clean, err := ponteJSONC(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(clean, &root); err != nil {
		return nil, fmt.Errorf("o arquivo não é um JSON válido (%v): não mexi nele", err)
	}
	return root, nil
}

func ponteMarshalConfig(root map[string]any) ([]byte, error) {
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func ponteMuseMCPEdit(raw []byte, action, cmd string, args []string) ([]byte, bool, error) {
	root, err := ponteUnmarshalConfig(raw)
	if err != nil {
		return nil, false, err
	}
	if v, ok := root["schema_version"]; ok {
		n, ok := v.(float64)
		if !ok || n != 1 {
			return nil, false, errors.New("schema_version do Muse não é 1: não mexi no arquivo")
		}
	}
	servers, _ := root["mcpServers"].(map[string]any)
	cur, has := servers[ponteServerName].(map[string]any)
	ours := has && ponteEntryIsOurs(cur)
	if has && !ours {
		if action == "check" {
			return nil, true, nil
		}
		return nil, false, errors.New("já existe uma entrada beth-ponte feita à mão neste arquivo: não mexi nele")
	}
	switch action {
	case "check":
		return nil, ours, nil
	case "remove":
		if !ours {
			return nil, false, nil
		}
		delete(servers, ponteServerName)
		if len(servers) == 0 {
			delete(root, "mcpServers")
		}
	case "add":
		if _, ok := root["schema_version"]; !ok {
			root["schema_version"] = 1
		}
		if servers == nil {
			servers = map[string]any{}
		}
		servers[ponteServerName] = map[string]any{
			"type": "stdio", "command": cmd, "args": args,
			"mode": "optional", "framing": "line_delimited_json",
		}
		root["mcpServers"] = servers
	default:
		return nil, false, errors.New("ação inválida")
	}
	// arquivo que era só a nossa entrada: apaga. schema_version que a pessoa
	// já tinha fica (o Muse exige 1 quando a chave existe).
	if action == "remove" && len(root) == 0 {
		return []byte{}, false, nil
	}
	out, err := ponteMarshalConfig(root)
	if err != nil {
		return nil, false, err
	}
	return out, action == "add", nil
}

func ponteMuseHooksEdit(raw []byte, action, sessionHook, promptHook string) ([]byte, bool, error) {
	if clean, err := ponteJSONC(raw); err == nil {
		raw = clean
	}
	session := ponteStartHookSpec(sessionHook, 8)
	session.events = []string{"SessionStart"}
	session.isOurs = func(h any) bool {
		return ponteHookEntryOurs(h) && !strings.Contains(hookCmdOf(h), "--so-se-houver")
	}
	prompt := ponteStartHookSpec(promptHook, 8)
	prompt.events = []string{"UserPromptSubmit"}
	prompt.isOurs = func(h any) bool {
		return ponteHookEntryOurs(h) && strings.Contains(hookCmdOf(h), "--so-se-houver")
	}
	_, onS, err := claudeHookEdit(raw, "check", session)
	if err != nil {
		return nil, false, err
	}
	_, onP, err := claudeHookEdit(raw, "check", prompt)
	if err != nil {
		return nil, false, err
	}
	if action == "check" {
		return nil, onS && onP, nil
	}
	if action != "add" && action != "remove" {
		return nil, false, errors.New("ação inválida")
	}
	cur := raw
	for _, spec := range []claudeHookSpec{session, prompt} {
		out, _, err := claudeHookEdit(cur, action, spec)
		if err != nil {
			return nil, false, err
		}
		if out != nil {
			cur = out
		}
	}
	if bytes.Equal(cur, raw) {
		return nil, action == "add", nil
	}
	return cur, action == "add", nil
}

func ponteOpenCodeCommand(cmd string, args []string) []any {
	out := make([]any, 0, 1+len(args))
	out = append(out, cmd)
	for _, a := range args {
		out = append(out, a)
	}
	return out
}

func ponteOpenCodeOurs(v any) bool {
	m, _ := v.(map[string]any)
	switch cmd := m["command"].(type) {
	case []any:
		if len(cmd) == 0 {
			return false
		}
		s, _ := cmd[0].(string)
		return ponteCmdIsOurs(s)
	case string:
		return ponteCmdIsOurs(cmd)
	}
	return false
}

func ponteOpenCodeEntry(cmd string, args []string, legacy bool) map[string]any {
	e := map[string]any{"type": "local", "command": ponteOpenCodeCommand(cmd, args)}
	if legacy {
		e["enabled"] = true
		e["timeout"] = 600000
		return e
	}
	e["timeout"] = map[string]any{"startup": 20000, "execution": 600000}
	return e
}

func ponteOpenCodeMCPEdit(raw []byte, action, cmd string, args []string) ([]byte, bool, error) {
	root, err := ponteUnmarshalConfig(raw)
	if err != nil {
		return nil, false, err
	}
	mcp, _ := root["mcp"].(map[string]any)
	servers, _ := mcp["servers"].(map[string]any)
	var cur any
	where := ""
	if servers != nil {
		if v, ok := servers[ponteServerName]; ok {
			cur, where = v, "servers"
		}
	}
	if where == "" && mcp != nil {
		if v, ok := mcp[ponteServerName]; ok {
			cur, where = v, "legacy"
		}
	}
	has := where != ""
	ours := has && ponteOpenCodeOurs(cur)
	if has && !ours {
		if action == "check" {
			return nil, true, nil
		}
		return nil, false, errors.New("já existe uma entrada beth-ponte feita à mão neste arquivo: não mexi nele")
	}
	switch action {
	case "check":
		return nil, ours, nil
	case "remove":
		if !ours {
			return nil, false, nil
		}
		if where == "servers" {
			delete(servers, ponteServerName)
			if len(servers) == 0 {
				delete(mcp, "servers")
			}
		} else {
			delete(mcp, ponteServerName)
		}
		if len(mcp) == 0 {
			delete(root, "mcp")
		}
	case "add":
		if mcp == nil {
			mcp = map[string]any{}
		}
		legacy := where == "legacy"
		entry := ponteOpenCodeEntry(cmd, args, legacy)
		if legacy {
			mcp[ponteServerName] = entry
		} else {
			if servers == nil {
				servers = map[string]any{}
			}
			servers[ponteServerName] = entry
			mcp["servers"] = servers
		}
		root["mcp"] = mcp
		if _, ok := root["$schema"]; !ok && len(bytes.TrimSpace(raw)) == 0 {
			root["$schema"] = "https://opencode.ai/config.json"
		}
	default:
		return nil, false, errors.New("ação inválida")
	}
	if action == "remove" && len(root) == 0 {
		return []byte{}, false, nil
	}
	out, err := ponteMarshalConfig(root)
	if err != nil {
		return nil, false, err
	}
	return out, action == "add", nil
}

func ponteOpenCodePluginSource(bin, side string) string {
	tail := " ponte inicio --ferramenta opencode"
	if side == "wsl" {
		tail = " ponte inicio --lado wsl --ferramenta opencode"
	}
	q, _ := json.Marshal(bin)
	return "// " + ponteOpenCodePluginMark + " (Beth Studio: Configurações > Ponte de agentes; \"Remover\" apaga este arquivo)\n" +
		"export const BethPonte = async (ctx) => {\n" +
		"  const sh = ctx[\"$\"]\n" +
		"  const bin = " + string(q) + "\n" +
		"  let pending = \"\"\n" +
		"  const run = async (onlyStored) => {\n" +
		"    try {\n" +
		"      const extra = onlyStored ? \" --so-se-houver\" : \"\"\n" +
		"      const strings = [\"\", " + ponteJSString(tail) + " + extra]\n" +
		"      strings.raw = strings\n" +
		"      const text = await sh(strings, bin).quiet().nothrow().text()\n" +
		"      return String(text || \"\").trim()\n" +
		"    } catch (e) {\n" +
		"      return \"\"\n" +
		"    }\n" +
		"  }\n" +
		"  return {\n" +
		"    event: async (input) => {\n" +
		"      try {\n" +
		"        const ev = input && (input.event || input)\n" +
		"        if (!ev || ev.type !== \"session.created\") return\n" +
		"        pending = await run(false)\n" +
		"      } catch (e) {}\n" +
		"    },\n" +
		"    \"chat.message\": async (_input, output) => {\n" +
		"      try {\n" +
		"        const text = pending || (await run(true))\n" +
		"        pending = \"\"\n" +
		"        if (!text || !output || !Array.isArray(output.parts)) return\n" +
		"        output.parts.push({ type: \"text\", text: text, synthetic: true })\n" +
		"      } catch (e) {}\n" +
		"    },\n" +
		"  }\n" +
		"}\n" +
		"export default BethPonte\n"
}

func ponteJSString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func ponteOpenCodePluginEdit(raw []byte, action, body string) ([]byte, bool, error) {
	text := string(raw)
	ours := strings.Contains(text, ponteOpenCodePluginMark)
	if len(bytes.TrimSpace(raw)) > 0 && !ours {
		if action == "check" {
			return nil, false, nil
		}
		return nil, false, errors.New("já existe plugins/beth-ponte.js feito à mão: não mexi nele")
	}
	switch action {
	case "check":
		return nil, ours, nil
	case "remove":
		if !ours {
			return nil, false, nil
		}
		return []byte{}, false, nil
	case "add":
		if ours && text == body {
			return nil, true, nil
		}
		return []byte(body), true, nil
	default:
		return nil, false, errors.New("ação inválida")
	}
}

func ponteForwardSlash(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}
