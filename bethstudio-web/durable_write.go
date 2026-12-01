package main

// durable_write.go — gravação que sobrevive a uma queda de energia ou travamento do PC.
//
// Em 2026-12-01 o PC travou (cooler) e, depois do reinício, web-settings.json e
// pane-specs.json estavam cheios de bytes zero: o tamanho novo já estava no disco, o
// conteúdo não (os.WriteFile + rename não esperam o disco). O Studio começou do zero e
// a lista dos 38 terminais se perdeu. Agora o arquivo temporário vai para o disco
// (fsync / FlushFileBuffers) antes do rename, o rename espera o disco (write-through no
// Windows) e os arquivos importantes guardam a última versão boa em "<arquivo>.bak",
// que a leitura usa quando o arquivo principal está ilegível.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// writeFileSynced grava e só volta depois que os dados estão no disco.
func writeFileSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// replaceFile: tmp vira path. No Windows o rename falha com "Acesso negado" enquanto
// outro programa (antivírus, indexador, um leitor) está com o arquivo aberto: tenta de
// novo por até ~1,5 s antes de desistir.
func replaceFile(tmp, path string) error {
	var err error
	for i := 0; i < 8; i++ {
		if err = renameDurable(tmp, path); err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrPermission) {
			break
		}
		time.Sleep(time.Duration(50*(i+1)) * time.Millisecond)
	}
	return err
}

// writeDurable: arquivo temporário no disco + troca atômica. Quem lê vê o arquivo
// antigo inteiro ou o novo inteiro, também depois de o PC desligar no meio.
func writeDurable(path string, data []byte) (err error) {
	defer func() {
		if err != nil {
			noteFileError("gravacao", path, err)
		}
	}()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp-web"
	if err := writeFileSynced(tmp, data); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replaceFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// validJSONFile: o conteúdo é JSON de verdade (não vazio, não só zeros).
func validJSONFile(b []byte) bool {
	b = bytes.TrimSpace(stripBOM(b))
	return len(b) > 0 && json.Valid(b)
}

// writeDurableWithBackup: como writeDurable, e antes copia a versão atual para
// "<arquivo>.bak" quando ela é JSON válido e diferente da nova. Arquivo ilegível
// nunca substitui a cópia boa.
func writeDurableWithBackup(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && validJSONFile(old) && !bytes.Equal(old, data) {
		if err := writeDurable(path+".bak", old); err != nil {
			log.Printf("gravação: não guardei a cópia %s.bak: %v", filepath.Base(path), err)
		}
	}
	return writeDurable(path, data)
}

// recoverFromBackup: o arquivo principal está ilegível. Guarda-o como
// "<arquivo>.corrupt-<data>" (nunca apaga), e se a cópia .bak é boa, devolve o
// conteúdo dela e a põe de volta no lugar. Registra no host-life.log.
func recoverFromBackup(path string, parseErr error) ([]byte, bool) {
	bad := fmt.Sprintf("%s.corrupt-%s", path, time.Now().Format("20060102-150405"))
	moved := os.Rename(path, bad) == nil
	name := filepath.Base(path)
	bak, err := os.ReadFile(path + ".bak")
	if err != nil || !validJSONFile(bak) {
		eventsLog.note("studio", "RESTAURA leu arquivo=%s estado=ilegivel bak=nao_serve erro=%s", name, redactText(fmt.Sprint(parseErr)))
		msg := fmt.Sprintf("%s ilegível (%v); sem cópia .bak boa", name, parseErr)
		if moved {
			msg += "; guardado como " + filepath.Base(bad)
		}
		log.Print("gravação: " + msg)
		lifeLog(msg)
		return nil, false
	}
	when := ""
	if st, err := os.Stat(path + ".bak"); err == nil {
		when = " (de " + st.ModTime().Format("2006-01-02 15:04:05") + ")"
	}
	if err := writeDurable(path, bak); err != nil {
		log.Printf("gravação: não consegui repor %s a partir da cópia .bak: %v", name, err)
	}
	eventsLog.note("studio", "RESTAURA leu arquivo=%s estado=ilegivel bak=usado%s erro=%s", name, when, redactText(fmt.Sprint(parseErr)))
	msg := fmt.Sprintf("%s ilegível (%v); usei a cópia %s.bak%s", name, parseErr, name, when)
	if moved {
		msg += "; o ilegível ficou como " + filepath.Base(bad)
	}
	log.Print("gravação: " + msg)
	lifeLog(msg)
	return bak, true
}
