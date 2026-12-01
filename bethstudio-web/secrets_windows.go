//go:build windows

package main

// secrets_windows.go — chaves de API dos provedores de IA, cifradas com a
// DPAPI do Windows (CryptProtectData, escopo do usuario) em
// <data dir>\secrets.dat. Nunca vao para web-settings.json nem voltam para o
// navegador (a API so' mostra "••••1234").
//
// As chaves tambem podem vir das variaveis de ambiente de cada provedor
// (DEEPINFRA_TOKEN/DEEPINFRA_API_KEY, OPENAI_API_KEY, ...); a chave salva
// aqui tem prioridade. O cofre em si (ler, gravar, recuperar) é secrets_store.go.

import (
	"bytes"
	"encoding/json"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var secretsEntropy = []byte("bethstudio-web/secrets/v1")

func dpapiProtect(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, errors.New("vazio")
	}
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	ent := windows.DataBlob{Size: uint32(len(secretsEntropy)), Data: &secretsEntropy[0]}
	var out windows.DataBlob
	desc, _ := windows.UTF16PtrFromString("bethstudio-web")
	if err := windows.CryptProtectData(&in, desc, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func dpapiUnprotect(enc []byte) ([]byte, error) {
	if len(enc) == 0 {
		return nil, errors.New("vazio")
	}
	in := windows.DataBlob{Size: uint32(len(enc)), Data: &enc[0]}
	ent := windows.DataBlob{Size: uint32(len(secretsEntropy)), Data: &secretsEntropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// secretsStrictKeys: chave sem quebra de linha e com tamanho limitado.
const secretsStrictKeys = true

func secretsEnvSource(name string) string { return "env:" + name }

// dpapiMagic: todo blob da DPAPI começa com a versão 1 e o GUID do provedor.
var dpapiMagic = []byte{1, 0, 0, 0, 0xD0, 0x8C, 0x9D, 0xDF, 0x01, 0x15, 0xD1, 0x11, 0x8C, 0x7A, 0x00, 0xC0, 0x4F, 0xC2, 0x97, 0xEB}

// secretsBlobOK: parece um cofre (sem decifrar). Só zeros ou cortado não parece.
func secretsBlobOK(b []byte) bool {
	return len(b) > len(dpapiMagic)+32 && bytes.HasPrefix(b, dpapiMagic)
}

func secretsEncode(keys map[string]string) ([]byte, error) {
	b, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	return dpapiProtect(b)
}

func secretsDecode(enc []byte) (map[string]string, error) {
	plain, err := dpapiUnprotect(enc)
	if err != nil {
		return nil, err
	}
	var keys map[string]string
	if json.Unmarshal(plain, &keys) != nil || keys == nil {
		return nil, errors.New("conteúdo inesperado") // sem citar o conteúdo
	}
	return keys, nil
}
