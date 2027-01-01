package main

import (
	"errors"
	"os/exec"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cpUTF8 = 65001

var procWideCharToMultiByte = windows.NewLazySystemDLL("kernel32.dll").NewProc("WideCharToMultiByte")

// O pacote baixado é o de 64 bits da Intel/AMD.
const kokoroSupported = runtime.GOARCH == "amd64"

// Sem janela e com prioridade baixa: a leitura não disputa o PC com os terminais.
func hideKokoroWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | windows.BELOW_NORMAL_PRIORITY_CLASS}
}

// kokoroArgText prepara o texto para a linha de comando do programa da voz. Ele espera UTF-8,
// mas recebe os argumentos na página de código do Windows (1252 no Brasil): "ã" chegaria como
// um byte só e seria lido errado. Aqui vão os caracteres que o Windows converte exatamente nos
// bytes UTF-8 do texto.
func kokoroArgText(text string) (string, error) {
	return ansiArg(text, windows.GetACP())
}

func ansiArg(text string, acp uint32) (string, error) {
	const bad = "esta configuração de idioma do Windows não deixa a voz Kokoro ler o texto"
	for _, r := range text {
		if r == 0 {
			return "", errors.New("texto inválido")
		}
	}
	if text == "" || acp == cpUTF8 {
		return text, nil
	}
	raw := []byte(text)
	n, err := windows.MultiByteToWideChar(acp, 0, &raw[0], int32(len(raw)), nil, 0)
	if err != nil || n <= 0 {
		return "", errors.New(bad)
	}
	wide := make([]uint16, n)
	if _, err := windows.MultiByteToWideChar(acp, 0, &raw[0], int32(len(raw)), &wide[0], n); err != nil {
		return "", errors.New(bad)
	}
	// A volta precisa dar os mesmos bytes; nas páginas de dois bytes (japonês, chinês) pode não dar.
	back := make([]byte, len(raw)+1)
	m, _, _ := procWideCharToMultiByte.Call(uintptr(acp), 0, uintptr(unsafe.Pointer(&wide[0])), uintptr(n),
		uintptr(unsafe.Pointer(&back[0])), uintptr(len(back)), 0, 0)
	if string(back[:m]) != text {
		return "", errors.New(bad)
	}
	return string(utf16.Decode(wide)), nil
}
