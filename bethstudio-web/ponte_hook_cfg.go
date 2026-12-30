package main

// ponte_hook_cfg.go — ligar/desligar o hook "ouvir sozinho" (ponte_hook.go) no
// settings.json do Claude, e os hooks de início das outras ferramentas. Só no
// Studio: o programa Linux da ponte (ponte_linux_shim.go) leva só o hook.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ---------------------------------------------------------------------------
// ligar/desligar o hook no settings.json do Claude (Windows e WSL)
// ---------------------------------------------------------------------------

const (
	ponteHookMarker  = "ponte-hook"
	ponteHookTimeout = 21000 // s (5h50): o Claude Code ainda impõe o timeout no asyncRewake
)

var ponteHookEvents = []string{"SessionStart", "Stop"}

// ponteHookCommand: barras normais e aspas, como os hooks que já existem.
func ponteHookCommand(tool string, wsl bool) string {
	if wsl {
		return shSingleQuote(windowsPathToWSLMount(tool)) + " " + ponteHookMarker + " " + hookModeArg
	}
	return `"` + strings.ReplaceAll(tool, `\`, "/") + `" ` + ponteHookMarker
}

func ponteHookIsOurs(h any) bool {
	m, ok := h.(map[string]any)
	if !ok {
		return false
	}
	cmd, _ := m["command"].(string)
	return strings.Contains(cmd, ponteHookMarker) && ponteCmdIsOurs(cmd)
}

// claudeHookSpec: um hook nosso no settings.json do Claude (eventos, como
// reconhecer o nosso e a entrada a gravar).
type claudeHookSpec struct {
	events []string
	isOurs func(any) bool
	entry  func() map[string]any
}

func ponteHookSpec(command string) claudeHookSpec {
	return claudeHookSpec{
		events: ponteHookEvents,
		isOurs: ponteHookIsOurs,
		entry: func() map[string]any {
			return map[string]any{"type": "command", "command": command, "asyncRewake": true, "timeout": ponteHookTimeout}
		},
	}
}

// ponteHookEdit aplica add/remove/check sobre o conteúdo de um settings.json.
// Devolve o novo conteúdo (nil = sem mudança) e se o hook está ligado depois.
func ponteHookEdit(raw []byte, action, command string) (out []byte, on bool, err error) {
	return claudeHookEdit(raw, action, ponteHookSpec(command))
}

func claudeHookEdit(raw []byte, action string, spec claudeHookSpec) (out []byte, on bool, err error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &root); err != nil {
			return nil, false, fmt.Errorf("o settings.json não é um JSON válido (%v): não mexi nele", err)
		}
	}
	hooks, _ := root["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	changed := false
	present := 0
	for _, ev := range spec.events {
		groups, _ := hooks[ev].([]any)
		var keep []any
		found := false
		for _, g := range groups {
			gm, _ := g.(map[string]any)
			inner, _ := gm["hooks"].([]any)
			var innerKeep []any
			for _, h := range inner {
				if spec.isOurs(h) {
					found = true
					if action == "remove" || action == "add" {
						changed = true // add: recria abaixo com o caminho atual
						continue
					}
				}
				innerKeep = append(innerKeep, h)
			}
			if gm != nil && len(inner) > 0 && len(innerKeep) == 0 {
				continue // grupo só com o nosso hook: some
			}
			if gm != nil && len(innerKeep) != len(inner) {
				gm["hooks"] = innerKeep
			}
			keep = append(keep, g)
		}
		if action == "check" && found {
			present++
		}
		if action == "add" {
			keep = append(keep, map[string]any{"hooks": []any{spec.entry()}})
			changed = true
		}
		if action == "add" || (action == "remove" && found) {
			if len(keep) == 0 {
				delete(hooks, ev)
			} else {
				hooks[ev] = keep
			}
		}
	}
	switch action {
	case "check":
		return nil, present == len(spec.events), nil
	case "add":
		root["hooks"] = hooks
	case "remove":
		if len(hooks) == 0 {
			delete(root, "hooks")
		} else {
			root["hooks"] = hooks
		}
	default:
		return nil, false, fmt.Errorf("ação inválida")
	}
	if !changed {
		return nil, action == "add", nil
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return append(b, '\n'), action == "add", nil
}

// ponteHookApply lê, edita e grava (com cópia de segurança) um settings.json.
func ponteHookApply(path, action, command string) (on bool, msg string, err error) {
	return claudeHookApply(path, action, ponteHookSpec(command))
}

func claudeHookApply(path, action string, spec claudeHookSpec) (on bool, msg string, err error) {
	raw, rerr := os.ReadFile(path)
	if rerr != nil && !os.IsNotExist(rerr) {
		return false, "", rerr
	}
	out, on, err := claudeHookEdit(raw, action, spec)
	if err != nil {
		return false, "", err
	}
	if out == nil {
		if action == "check" {
			return on, "", nil
		}
		return on, "Já estava assim; nada mudou.", nil
	}
	if len(raw) > 0 {
		bak := path + ".beth-ponte.bak"
		if _, serr := os.Stat(bak); os.IsNotExist(serr) { // guarda o original uma vez só
			if werr := os.WriteFile(bak, raw, 0o600); werr != nil { // só o original, uma vez
				return false, "", fmt.Errorf("não consegui guardar a cópia de segurança: %w", werr)
			}
		}
	}
	// durável; se o disco não aceita (pasta do WSL pela rede), do jeito simples
	if err := writeDurablePerm(path, out, 0o600); err != nil {
		tmp := path + ".beth-ponte.tmp"
		if err := os.WriteFile(tmp, out, 0o600); err != nil {
			return false, "", err
		}
		if err := os.Rename(tmp, path); err != nil {
			_ = os.Remove(tmp)
			return false, "", err
		}
	}
	if action == "add" {
		return true, "Ligado. Vale para sessões do Claude abertas a partir de agora.", nil
	}
	return false, "Desligado.", nil
}
