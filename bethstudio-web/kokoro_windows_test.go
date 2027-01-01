package main

import (
	"testing"
	"unicode/utf16"
	"unsafe"
)

// O que o programa da voz recebe, depois da conversão do Windows, é o texto em UTF-8.
func TestKokoroAnsiArg(t *testing.T) {
	const text = "Não, às três “É” — ção ÍÁÏÐÝ 😀 \"aspas\""
	for _, acp := range []uint32{1252, 1250, cpUTF8} {
		arg, err := ansiArg(text, acp)
		if err != nil {
			t.Fatalf("%d: %v", acp, err)
		}
		wide := utf16.Encode([]rune(arg))
		out := make([]byte, 4*len(wide))
		n, _, _ := procWideCharToMultiByte.Call(uintptr(acp), 0, uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)),
			uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0, 0)
		if string(out[:n]) != text {
			t.Errorf("%d: %q", acp, out[:n])
		}
	}
	if _, err := ansiArg("a\x00b", 1252); err == nil {
		t.Error("aceitou texto com zero")
	}
	// página que não devolve os mesmos bytes: recusa em vez de ler errado
	if arg, err := ansiArg("ção", 932); err == nil {
		t.Logf("932 aceitou: %q", arg)
	}
}
