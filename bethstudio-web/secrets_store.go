//go:build windows || darwin || linux

package main

// secrets_store.go — o cofre de senhas e chaves (secrets.dat). A cifra é de cada sistema:
// secrets_windows.go (DPAPI) e darwin_stubs.go.
//
// Regra: um cofre que não abriu nunca é sobrescrito. Antes, a falha de leitura era ignorada
// e a gravação seguinte podia trocar todas as chaves por um mapa vazio. Agora se tenta a
// .bak e o histórico (guardando o ilegível como .corrupt-<data>) e, sem cópia boa, a
// gravação é recusada.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const secretsFile = "secrets.dat"

type secretStore struct {
	mu   sync.Mutex
	dir  string
	keys map[string]string // provider id -> chave
	// bad: o arquivo do disco existe e não pôde ser lido ou decifrado
	bad error
}

var secrets = &secretStore{}

func (s *secretStore) path() string { return filepath.Join(s.dir, secretsFile) }

func (s *secretStore) load(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	s.keys = map[string]string{}
	s.reloadLocked(true)
	if _, err := os.Stat(s.path()); dir != "" && errors.Is(err, os.ErrNotExist) {
		noteMissingConfig(s.path())
	}
}

// reloadLocked relê secrets.dat. O Studio e a janela do banco são processos
// diferentes e os dois gravam o arquivo inteiro; sem reler, um apaga a chave
// que o outro acabou de salvar. Se a leitura falhar, fica o que já está na
// memória e s.bad diz por quê. recover: insiste na leitura e tenta as cópias.
func (s *secretStore) reloadLocked(recover bool) {
	if s.dir == "" {
		return
	}
	enc, err := os.ReadFile(s.path())
	for i := 0; recover && i < 3 && err != nil && !os.IsNotExist(err); i++ {
		time.Sleep(50 * time.Millisecond) // preso por outro programa
		enc, err = os.ReadFile(s.path())
	}
	if os.IsNotExist(err) {
		s.keys, s.bad = map[string]string{}, nil
		return
	}
	if err != nil {
		s.bad = err
		return
	}
	keys, err := secretsDecode(enc)
	if err != nil && recover {
		keys, err = recoverSecrets(s.path(), enc, err)
	}
	if err != nil {
		s.bad = err
		return
	}
	s.keys, s.bad = keys, nil
}

// recoverSecrets: o cofre não abre. Com uma cópia que abre, guarda o ilegível como
// .corrupt-<data> e põe a cópia no lugar. Sem, o arquivo fica onde está (pode voltar a
// abrir) e uma cópia dele fica guardada à parte.
func recoverSecrets(path string, bad []byte, parseErr error) (map[string]string, error) {
	usable := func(b []byte) bool { _, err := secretsDecode(b); return err == nil }
	cands := recoverCandidates(path, usable)
	if now, err := os.ReadFile(path); err == nil && !bytes.Equal(now, bad) {
		return secretsDecode(now) // outro processo já gravou
	}
	if keys, err := secretsDecode(bad); err == nil {
		return keys, nil // a falha do sistema ao decifrar foi passageira: o cofre está bom
	}
	if len(cands) == 0 {
		if !alreadyAside(path, bad) {
			_ = writeDurablePerm(corruptName(path), bad, filePerm(path))
		}
		_, _ = recoverOrKeep(path, parseErr, usable)
		return nil, parseErr
	}
	b, ok := applyRecovery(path, parseErr, cands)
	if !ok {
		return nil, parseErr
	}
	// o ilegível continua no lugar e não há cópia dele à parte: usar a cópia faria a
	// próxima gravação passar por cima dele
	if now, err := os.ReadFile(path); (err != nil && !os.IsNotExist(err)) || (err == nil && bytes.Equal(now, bad) && !alreadyAside(path, bad)) {
		return nil, parseErr
	}
	return secretsDecode(b)
}

// alreadyAside: esse mesmo conteúdo já está num .corrupt-*.
func alreadyAside(path string, b []byte) bool {
	list, _ := filepath.Glob(path + ".corrupt-*")
	for _, p := range list {
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
			return true
		}
	}
	return false
}

// hasKeys: o cofre abriu e tem alguma chave.
func (s *secretStore) hasKeys() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bad == nil && len(s.keys) > 0
}

// set grava (ou apaga, com chave vazia) a chave de um provedor.
func (s *secretStore) set(provider, key string) error {
	key = strings.TrimSpace(key)
	if secretsStrictKeys && (len(key) > 4096 || strings.ContainsAny(key, "\r\n\x00")) {
		return errors.New("chave inválida")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadLocked(true)
	if s.bad != nil {
		return fmt.Errorf("%s não abriu e nada foi gravado, para não apagar as chaves guardadas. Restaure uma cópia em Configurações → Cópias das configurações (%s)", secretsFile, redactText(fileErrText(s.bad)))
	}
	if s.keys == nil {
		s.keys = map[string]string{}
	}
	had := len(s.keys) > 0
	if key == "" {
		delete(s.keys, provider)
	} else {
		s.keys[provider] = key
	}
	enc, err := secretsEncode(s.keys)
	if err != nil {
		return err
	}
	switch {
	case len(s.keys) == 0: // cofre vazio não vira cópia, mas o anterior vai para a .bak
		if old, err := os.ReadFile(s.path()); had && err == nil {
			_ = writeDurablePerm(s.path()+".bak", old, filePerm(s.path()))
		}
		return writeDurableRaw(s.path(), enc)
	case !had:
		return writeDurable(s.path(), enc) // o anterior era vazio: não troca a .bak
	}
	return writeDurableWithBackup(s.path(), enc)
}

// restore troca o cofre inteiro por uma cópia escolhida pelo usuário.
func (s *secretStore) restore(enc []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := secretsDecode(enc)
	if err != nil {
		return errors.New("esta cópia do cofre não abre neste computador e usuário; nada foi alterado")
	}
	if err := keepBeforeRestore(s.path()); err != nil {
		return err
	}
	if err := writeDurableWithBackup(s.path(), enc); err != nil {
		return err
	}
	s.keys, s.bad = keys, nil
	return nil
}

// get: chave salva; senao a primeira variavel de ambiente definida.
func (s *secretStore) get(provider string, env []string) (key, source string) {
	s.mu.Lock()
	s.reloadLocked(false)
	k := s.keys[provider]
	s.mu.Unlock()
	if k != "" {
		return k, "salva"
	}
	for _, e := range env {
		if v := strings.TrimSpace(os.Getenv(e)); v != "" {
			return v, secretsEnvSource(e)
		}
	}
	return "", ""
}
