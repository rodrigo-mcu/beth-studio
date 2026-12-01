package main

// durable_write.go — gravação que sobrevive a uma queda de energia ou travamento do PC.
//
// Em 2026-12-01 o PC travou (cooler) e, depois do reinício, web-settings.json e
// pane-specs.json estavam cheios de bytes zero: o tamanho novo já estava no disco, o
// conteúdo não (os.WriteFile + rename não esperam o disco). O Studio começou do zero e
// a lista dos 38 terminais se perdeu. Agora o arquivo temporário vai para o disco
// (fsync / FlushFileBuffers) antes do rename, o rename espera o disco (write-through no
// Windows) e os arquivos importantes guardam a última versão boa em "<arquivo>.bak",
// que a leitura usa quando o arquivo principal está ilegível. O histórico de cópias
// (pasta backups) fica em config_backups.go.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// tmpSeq: nome de temporário único. O Studio e a janela do banco são processos
// diferentes e gravam o mesmo arquivo; com um nome só, um gravava no temporário do outro.
var tmpSeq atomic.Int64

// writeFileSynced grava e só volta depois que os dados estão no disco.
func writeFileSynced(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_ = f.Chmod(perm)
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

// filePerm: as permissões do arquivo que já existe; num arquivo novo, só o dono lê o
// cofre e os aparelhos do celular.
func filePerm(path string) os.FileMode {
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		return st.Mode().Perm() | 0o600
	}
	switch strings.TrimSuffix(filepath.Base(path), ".bak") {
	case secretsFile, phoneDevicesFile:
		return 0o600
	}
	return 0o644
}

// writeDurable: arquivo temporário no disco + troca atômica. Quem lê vê o arquivo
// antigo inteiro ou o novo inteiro, também depois de o PC desligar no meio. Depois de
// gravar, guarda uma cópia no histórico se for um arquivo de configuração.
func writeDurable(path string, data []byte) error {
	if err := writeDurableRaw(path, data); err != nil {
		return err
	}
	configBackups.saved(path, data)
	return nil
}

// writeDurableRaw: writeDurable sem o histórico de cópias.
func writeDurableRaw(path string, data []byte) error {
	return writeDurablePerm(path, data, filePerm(path))
}

func writeDurablePerm(path string, data []byte, perm os.FileMode) (err error) {
	defer func() {
		if err != nil {
			noteFileError("gravacao", path, err)
		}
	}()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-web-%d-%d", path, os.Getpid(), tmpSeq.Add(1))
	if err := writeFileSynced(tmp, data, perm); err != nil {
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

// validConfig: o conteúdo serve para esse arquivo (o cofre é um blob, o resto é JSON).
func validConfig(name string, b []byte) bool {
	if name == secretsFile {
		return secretsBlobOK(b)
	}
	return validJSONFile(b)
}

// configScore: quanto o conteúdo guarda (0 = vazio ou padrão). 1 para o que não está na
// lista de cópias: lá não há como comparar.
func configScore(name string, b []byte) int {
	if k := backupKindOf(name); k != nil {
		return k.score(b)
	}
	return 1
}

// writeDurableWithBackup: como writeDurable, e antes copia a versão atual para
// "<arquivo>.bak" quando ela é legível e diferente da nova. Arquivo ilegível, ou vazio
// quando a .bak tem conteúdo, nunca substitui a cópia boa.
func writeDurableWithBackup(path string, data []byte) error {
	name := filepath.Base(path)
	if old, err := os.ReadFile(path); err == nil && validConfig(name, old) && !bytes.Equal(old, data) && !bakBetter(path, name, old) {
		if err := writeDurablePerm(path+".bak", old, filePerm(path)); err != nil {
			log.Printf("gravação: não guardei a cópia %s.bak: %v", name, err)
		}
	}
	return writeDurable(path, data)
}

// bakBetter: old está vazio/padrão e a .bak que existe não está.
func bakBetter(path, name string, old []byte) bool {
	if configScore(name, old) > 0 {
		return false
	}
	bak, err := os.ReadFile(path + ".bak")
	return err == nil && validConfig(name, bak) && configScore(name, bak) > 0
}

// recoverCandidate: uma cópia que pode ficar no lugar do arquivo ilegível.
type recoverCandidate struct {
	data  []byte
	label string
	at    time.Time
	score int
}

// recoverCandidates: a .bak e a cópia boa mais nova do histórico, a melhor primeiro
// (com conteúdo antes de vazia; depois a mais nova).
func recoverCandidates(path string, usable func([]byte) bool) []recoverCandidate {
	name := filepath.Base(path)
	var out []recoverCandidate
	if b, err := os.ReadFile(path + ".bak"); err == nil && validConfig(name, b) && usable(b) {
		c := recoverCandidate{data: b, label: name + ".bak", score: configScore(name, b)}
		if st, err := os.Stat(path + ".bak"); err == nil {
			c.at = st.ModTime()
		}
		out = append(out, c)
	}
	list, _ := listBackups(backupsDir(filepath.Dir(path)))
	for _, v := range list { // da mais nova para a mais velha
		if v.File != name {
			continue
		}
		if b, err := readBackup(v); err == nil && usable(b) {
			out = append(out, recoverCandidate{data: b, label: backupDirName + "/" + v.Name, at: v.At, score: v.Score})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].score > 0) != (out[j].score > 0) {
			return out[i].score > 0
		}
		return out[i].at.After(out[j].at)
	})
	return out
}

// corruptStamp: a parte do nome com a data (trocada nos testes).
var corruptStamp = func() string { return time.Now().Format("20060102-150405") }

// corruptName: um nome que ainda não existe; dois no mesmo segundo não se sobrescrevem.
func corruptName(path string) string {
	base := path + ".corrupt-" + corruptStamp()
	name := base
	for i := 2; i < 100; i++ {
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

// recoverFromBackup: o arquivo principal está ilegível. Guarda-o como
// "<arquivo>.corrupt-<data>" (nunca apaga); se há uma cópia boa (.bak ou histórico),
// devolve o conteúdo dela e a põe de volta no lugar. Registra no host-life.log e deixa
// um aviso para a interface. usable confere o formato além do JSON.
func recoverFromBackup(path string, parseErr error, usable func([]byte) bool) ([]byte, bool) {
	return applyRecovery(path, parseErr, recoverCandidates(path, usable))
}

// recoverOrKeep: como recoverFromBackup, mas sem cópia boa o arquivo fica onde está
// (quem o grava já se recusa a sobrescrever o que não conseguiu ler).
func recoverOrKeep(path string, parseErr error, usable func([]byte) bool) ([]byte, bool) {
	c := recoverCandidates(path, usable)
	if len(c) == 0 {
		name := filepath.Base(path)
		if addConfigNotice(filepath.Dir(path), name, name+" está ilegível e não há cópia boa. O arquivo ficou onde está e não será sobrescrito.") {
			lifeLog(fmt.Sprintf("%s ilegível (%s); sem cópia boa; mantido", name, redactText(fmt.Sprint(parseErr))))
			eventsLog.note("studio", "RESTAURA leu arquivo=%s estado=ilegivel copia=nao_ha", name)
		}
		return nil, false
	}
	return applyRecovery(path, parseErr, c)
}

func applyRecovery(path string, parseErr error, cands []recoverCandidate) ([]byte, bool) {
	name := filepath.Base(path)
	bad := corruptName(path)
	perm := filePerm(path)
	moved := os.Rename(path, bad) == nil
	if !moved { // preso por outro programa: guarda uma cópia
		if b, err := os.ReadFile(path); err == nil {
			moved = writeDurablePerm(bad, b, perm) == nil
		}
	}
	kept := ""
	if moved {
		kept = " O arquivo ilegível ficou guardado como " + filepath.Base(bad) + "."
	}
	if len(cands) == 0 {
		eventsLog.note("studio", "RESTAURA leu arquivo=%s estado=ilegivel bak=nao_serve copia=nao_ha erro=%s", name, redactText(fmt.Sprint(parseErr)))
		msg := fmt.Sprintf("%s ilegível (%s); sem cópia .bak boa nem no histórico", name, redactText(fmt.Sprint(parseErr)))
		if moved {
			msg += "; guardado como " + filepath.Base(bad)
		}
		log.Print("gravação: " + msg)
		lifeLog(msg)
		addConfigNotice(filepath.Dir(path), name, name+" estava ilegível e não havia cópia boa: o Studio começou com os valores padrão deste arquivo."+kept)
		return nil, false
	}
	c := cands[0]
	when := ""
	if !c.at.IsZero() {
		when = " (de " + c.at.Local().Format("2006-01-02 15:04:05") + ")"
	}
	if _, err := os.Stat(path); err == nil && !moved {
		// nem deu para tirar o ilegível do lugar (preso por outro programa): não grava por cima agora
		log.Printf("gravação: %s ilegível e preso; usando a cópia só na memória", name)
	} else if err := writeDurablePerm(path, c.data, perm); err != nil {
		log.Printf("gravação: não consegui repor %s a partir de %s: %v", name, c.label, err)
	}
	eventsLog.note("studio", "RESTAURA leu arquivo=%s estado=ilegivel copia=%s bak=usado%s erro=%s", name, c.label, when, redactText(fmt.Sprint(parseErr)))
	msg := fmt.Sprintf("%s ilegível (%s); usei a cópia %s%s", name, redactText(fmt.Sprint(parseErr)), c.label, when)
	if moved {
		msg += "; o ilegível ficou como " + filepath.Base(bad)
	}
	log.Print("gravação: " + msg)
	lifeLog(msg)
	date := "data desconhecida"
	if !c.at.IsZero() {
		date = c.at.Local().Format("02/01/2006 15:04")
	}
	addConfigNotice(filepath.Dir(path), name, fmt.Sprintf("%s estava ilegível (o PC desligou ou travou no meio de uma gravação?). Foi usada a cópia de %s: o que mudou depois disso se perdeu.%s", name, date, kept))
	return c.data, true
}

// noteMissingConfig: o arquivo sumiu, mas há cópias dele. O Studio não as usa sozinho (a
// pessoa pode tê-lo apagado para recomeçar), mas avisa.
func noteMissingConfig(path string) {
	name := filepath.Base(path)
	if len(recoverCandidates(path, func([]byte) bool { return true })) == 0 {
		return
	}
	if addConfigNotice(filepath.Dir(path), name, name+" não existe mais e o Studio começou com os valores padrão deste arquivo. Há cópias em Configurações → Cópias das configurações.") {
		lifeLog(name + " não existe; há cópias guardadas")
	}
}
