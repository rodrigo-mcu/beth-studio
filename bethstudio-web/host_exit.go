package main

// host_exit.go — por que o host saiu. Em 2026-11-30 o bethstudio-host.exe
// sumiu às 13:16:19 sem uma linha de motivo em host-life.log, sem evento de
// falha do Windows e sem dump: o Studio atual não tinha iniciado aquele host
// (foi um Studio anterior) e, mesmo quando inicia, jogava o código de saída
// fora (go cmd.Wait()). Agora o Studio guarda um handle de leitura do host
// (só PROCESS_QUERY_LIMITED_INFORMATION e SYNCHRONIZE: não dá para encerrá-lo
// por ele), tanto do host que inicia quanto do que encontra rodando, e quando
// ele sai grava o código de saída, com tradução, e o estado do Windows nesse
// instante (processos, consoles, memória) em host-life.log.
//
// O stderr do host também ia para o nada: agora vai para host-stderr.log (com
// rotação), onde o abort de um panic do Rust deixa a mensagem.

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// hostExitMeaning: o que um código de saída do Windows costuma querer dizer.
func hostExitMeaning(code uint32) string {
	switch code {
	case 0:
		return "saída normal (o host encerrou a pedido)"
	case 1:
		return "encerrado por TerminateProcess/taskkill (ou saída com erro 1)"
	case 0xC0000005:
		return "violação de acesso (crash do programa)"
	case 0xC0000409:
		return "abort do Rust (panic) ou estouro de buffer (fail-fast)"
	case 0xC000012D:
		return "memória virtual esgotada (commit do Windows acabou)"
	case 0xC0000017, 0xC00000FD:
		return "sem memória ou pilha estourada"
	case 0xC0000142:
		return "falha ao iniciar uma DLL (consoles ou desktop heap esgotados é só uma causa possível)"
	case 0xC000013A:
		return "interrompido por Ctrl+C / fechamento do console"
	case 0xC0000374:
		return "heap corrompida"
	case 259:
		return "ainda ativo (código 259)"
	}
	return "código desconhecido"
}

// hostExitState: o estado do Windows quando o host saiu.
type hostExitState struct {
	OK          bool
	Procs       int
	Consoles    int
	CommitUsed  uint64
	CommitLimit uint64
	RAMAvail    uint64
	RAMTotal    uint64
}

func hostExitLine(pid, code uint32, exited time.Time, st hostExitState) string {
	when := ""
	if !exited.IsZero() {
		when = ", saiu às " + exited.Format("15:04:05.000")
	}
	s := fmt.Sprintf("o host pid %d saiu com código 0x%08X (%s)%s", pid, code, hostExitMeaning(code), when)
	if st.OK {
		s += fmt.Sprintf("; Windows: %d processos, %d consoles", st.Procs, st.Consoles)
		if st.CommitLimit > 0 {
			s += fmt.Sprintf(", commit %s de %s (%d%%)", gbText(st.CommitUsed), gbText(st.CommitLimit), st.CommitUsed*100/st.CommitLimit)
		}
		if st.RAMTotal > 0 {
			s += fmt.Sprintf(", RAM livre %s de %s", gbText(st.RAMAvail), gbText(st.RAMTotal))
		}
	}
	return s
}

// hostWatch guarda um handle do host por vez e avisa quando ele sai.
type hostWatch struct {
	mu      sync.Mutex
	pid     uint32
	wait    func(pid uint32) (code uint32, exited time.Time, ok bool) // bloqueia até o processo sair
	state   func() hostExitState
	logf    func(string)
	pidFile func() uint32
}

func newHostWatch() *hostWatch {
	return &hostWatch{wait: waitProcessExit, state: systemExitState, logf: lifeLog, pidFile: hostPIDFromFile}
}

// ensure: começa a vigiar o host do host.pid, se ainda não vigia esse pid.
func (w *hostWatch) ensure() {
	pid := w.pidFile()
	if pid == 0 {
		return
	}
	w.mu.Lock()
	if w.pid == pid {
		w.mu.Unlock()
		return
	}
	w.pid = pid
	w.mu.Unlock()
	go func() {
		code, exited, ok := w.wait(pid)
		if !ok {
			// não deu para abrir o handle (processo já foi): tenta de novo no próximo tick
			w.mu.Lock()
			if w.pid == pid {
				w.pid = 0
			}
			w.mu.Unlock()
			return
		}
		w.logf(hostExitLine(pid, code, exited, w.state()))
	}()
}

// --- stderr do host --------------------------------------------------------

const hostStderrMax = 1 << 20

// openHostStderr abre host-stderr.log em dir para o host escrever o stderr
// dele, girando para host-stderr.1.log quando passa de 1 MB.
func openHostStderr(dir string) *os.File {
	if dir == "" {
		return nil
	}
	_ = os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "host-stderr.log")
	if st, err := os.Stat(p); err == nil && st.Size() > hostStderrMax {
		_ = os.Remove(filepath.Join(dir, "host-stderr.1.log"))
		_ = os.Rename(p, filepath.Join(dir, "host-stderr.1.log"))
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil
	}
	fmt.Fprintf(f, "--- %s: host iniciado pelo Studio (pid %d)\n", time.Now().Format("2006-01-02 15:04:05"), os.Getpid())
	return f
}
