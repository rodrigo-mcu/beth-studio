package main

// claude_studio_options.go — como o Claude do perfil abre: o mouse e o modo de permissão.
// Ficam no settings.json do perfil, então valem para o claude-studio, o claude-silk e o
// Retomar. O Claude lê os dois ao abrir: a sessão aberta não muda.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

const (
	envNoMouse   = "CLAUDE_CODE_DISABLE_MOUSE"
	envNoClicks  = "CLAUDE_CODE_DISABLE_MOUSE_CLICKS"
	cstBypass    = "bypassPermissions"
	cstSkipAsk   = "skipDangerousModePermissionPrompt"
	cstModeAsk   = "default"
	cstModeField = "defaultMode"
)

// cstModes: os modos que a página oferece.
var cstModes = []string{cstModeAsk, "acceptEdits", "auto", cstBypass}

type cstOptions struct {
	NoMouse bool   `json:"no_mouse"`
	Mode    string `json:"mode"` // permissions.defaultMode; vazio no arquivo = default
}

func cstPerms(o *jsonObj) (*jsonObj, error) {
	raw := o.vals["permissions"]
	if len(raw) == 0 || string(raw) == "null" {
		return &jsonObj{vals: map[string]json.RawMessage{}}, nil
	}
	return parseJSONObj(raw)
}

func cstReadOptions(b []byte) (cstOptions, error) {
	v := cstOptions{Mode: cstModeAsk}
	o, err := parseJSONObj(b)
	if err != nil {
		return v, err
	}
	e, err := cstEnv(o)
	if err != nil {
		return v, err
	}
	p, err := cstPerms(o)
	if err != nil {
		return v, err
	}
	switch strings.ToLower(e.str(envNoMouse)) {
	case "1", "true", "yes", "on":
		v.NoMouse = true
	}
	v.Mode = firstStr(p.str(cstModeField), cstModeAsk)
	return v, nil
}

// cstSetOptions muda só o que veio (nil = fica como está).
func cstSetOptions(old []byte, noMouse *bool, mode *string) ([]byte, error) {
	o, err := parseJSONObj(old)
	if err != nil {
		return nil, err
	}
	if noMouse != nil {
		e, err := cstEnv(o)
		if err != nil {
			return nil, err
		}
		for _, k := range []string{envNoMouse, envNoClicks} {
			if *noMouse {
				e.setStr(k, "1")
			} else {
				e.del(k)
			}
		}
		o.set("env", e.bytes())
	}
	if mode != nil {
		if !containsStr(cstModes, *mode) {
			return nil, errors.New("modo de permissão desconhecido")
		}
		p, err := cstPerms(o)
		if err != nil {
			return nil, err
		}
		p.setStr(cstModeField, *mode)
		o.set("permissions", p.bytes())
		if *mode == cstBypass { // sem isto o Claude pede para confirmar ao abrir
			o.set(cstSkipAsk, json.RawMessage("true"))
		}
	}
	return o.pretty(), nil
}

// cstSaveOptions não guarda cópia em cstPrevFile: ela é do "Voltar ao anterior", de provedor.
func cstSaveOptions(ctx context.Context, s cstSide, noMouse *bool, mode *string) error {
	if !cst.op.TryLock() {
		return errors.New("já há uma troca em andamento")
	}
	defer cst.op.Unlock()
	if err := s.usable(); err != nil {
		return err
	}
	old, err := s.fs.read(s.Profile + "/settings.json")
	if err != nil {
		return err
	}
	next, err := cstSetOptions(old, noMouse, mode)
	if err != nil || string(next) == string(old) {
		return err
	}
	return s.fs.write(ctx, s.Profile, "settings.json", next, &old, false)
}
