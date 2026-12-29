package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeStudioOptions(t *testing.T) {
	home, _ := cstLab(t)
	file := filepath.Join(home, ".claude-silk", "settings.json")
	std := filepath.Join(home, ".claude", "settings.json")
	cstWrite(t, std, `{"meu":1}`)
	cstWrite(t, file, `{"env":{"X":"1"},"permissions":{"allow":["Bash(ls)"],"deny":["Bash(rm)"],"defaultMode":"auto"},"outro":[1]}`)
	s := cstSides(context.Background())[0]
	read := func() (cstOptions, string) {
		b, err := os.ReadFile(file)
		cstMust(t, err)
		v, err := cstReadOptions(b)
		cstMust(t, err)
		return v, string(b)
	}
	if v, _ := read(); v.NoMouse || v.Mode != "auto" {
		t.Fatalf("início: %+v", v)
	}
	yes, no, bypass, bad := true, false, cstBypass, "tudo"
	cstMust(t, cstSaveOptions(context.Background(), s, &yes, nil))
	if v, _ := read(); !v.NoMouse || v.Mode != "auto" {
		t.Fatalf("mouse: %+v", v)
	}
	cstMust(t, cstSaveOptions(context.Background(), s, nil, &bypass))
	v, body := read()
	if !v.NoMouse || v.Mode != cstBypass {
		t.Fatalf("modo: %+v", v)
	}
	for _, want := range []string{"Bash(ls)", "Bash(rm)", `"X": "1"`, `"outro"`, `"` + cstSkipAsk + `": true`} {
		if !strings.Contains(body, want) {
			t.Errorf("faltou %s em %s", want, body)
		}
	}
	if err := cstSaveOptions(context.Background(), s, nil, &bad); err == nil {
		t.Error("aceitou um modo que não existe")
	}
	cstMust(t, cstSaveOptions(context.Background(), s, &no, nil))
	if v, body := read(); v.NoMouse || strings.Contains(body, "DISABLE_MOUSE") {
		t.Errorf("mouse de volta: %s", body)
	}
	if b, _ := os.ReadFile(std); string(b) != `{"meu":1}` {
		t.Errorf("mexeu no Claude padrão: %s", b)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude-silk", cstPrevFile)); err == nil {
		t.Error("trocou a cópia do Voltar ao anterior")
	}
	if v, err := cstReadOptions(nil); err != nil || v.Mode != cstModeAsk {
		t.Errorf("perfil vazio: %+v %v", v, err)
	}
}
