//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procIsProcessInJob        = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
	procOpenJobObject         = windows.NewLazySystemDLL("kernel32.dll").NewProc("OpenJobObjectW")
	procSetProcessAffinityMsk = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetProcessAffinityMask")
	procGetProcessAffinityMsk = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessAffinityMask")
)

const (
	jobCPURateEnable   = 0x1
	jobCPURateHardCap  = 0x4
	jobObjectAllAccess = 0x1F001F
	cpuLimitEvery      = 20 * time.Second
)

type jobCPURate struct{ Flags, Rate uint32 }

// Jobs do teto. Nenhum tem KILL_ON_JOB_CLOSE: fechar o Studio não encerra nada.
//
// O teto de CPU segura o processo INTEIRO que está no job: com o host dentro
// (como era até 2026-12-01), bastava um terminal gastar a cota para a digitação
// de todos parar. O host, os consoles dele e o Studio ficam de fora.
//
// O nome do job some quando a última handle fecha, mesmo com processos dentro:
// o Studio seguinte criava outro job vazio dentro do antigo, os tetos se
// multiplicavam e o antigo não podia mais ser solto. Por isso uma cópia da
// handle fica guardada no host (keepJobInHost): enquanto ele viver, o Studio
// seguinte reabre o mesmo job.
var (
	cpuJobMu   sync.Mutex
	cpuJob     windows.Handle // o job dos terminais
	cpuJobHost uint32         // host que já guarda a cópia de cpuJob
	// legacyJob: o job das versões até 2026-12-01, que tinha o host dentro. Só
	// é aberto para soltar os tetos; nada novo entra nele.
	legacyJob     windows.Handle
	legacyJobHost uint32
	orphanWarned  uint32 // host cujo job sem nome já foi registrado
	assignFailed  = map[procKey]bool{}
)

func cpuJobName(base string) string {
	name := `Local\` + base
	if id := os.Getenv("BETHSTUDIO_HOST_ID"); id != "" {
		name += "-" + id
	}
	return name
}

func cpuJobHandle() (windows.Handle, error) {
	if cpuJob != 0 {
		return cpuJob, nil
	}
	p, _ := windows.UTF16PtrFromString(cpuJobName("BethStudioTerminais"))
	h, err := windows.CreateJobObject(nil, p)
	if h == 0 {
		return 0, err
	}
	cpuJob = h
	return h, nil
}

// releaseLegacyJob tira os tetos de CPU e de RAM do job antigo, se ele ainda
// tem nome, e guarda a handle no host para não o perder. Um processo não sai
// de um job; sem teto, o job antigo não faz nada.
func releaseLegacyJob(host uint32) {
	if legacyJob == 0 {
		p, _ := windows.UTF16PtrFromString(cpuJobName("BethStudioCpuLimit"))
		r, _, _ := procOpenJobObject.Call(jobObjectAllAccess, 0, uintptr(unsafe.Pointer(p)))
		if r == 0 {
			return
		}
		legacyJob, legacyJobHost = windows.Handle(r), 0
		eventsLog.note("studio", "LIMITE job antigo aberto com %d processos; tetos soltos", jobActiveProcesses(legacyJob))
	}
	if err := setJobCPURate(legacyJob, 0); err != nil {
		eventsLog.note("studio", "LIMITE job antigo: soltar CPU falhou: %v", err)
	}
	if err := setJobMemoryLimit(legacyJob, 0); err != nil {
		eventsLog.note("studio", "LIMITE job antigo: soltar RAM falhou: %v", err)
	}
	if host != 0 && legacyJobHost != host && keepJobInHost(legacyJob, host) == nil {
		legacyJobHost = host
	}
}

// keepJobInHost copia a handle do job para dentro do host (não herdável).
func keepJobInHost(job windows.Handle, host uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, host)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var out windows.Handle
	return windows.DuplicateHandle(windows.CurrentProcess(), job, h, &out, 0, false, windows.DUPLICATE_SAME_ACCESS)
}

// warnOrphanJob: o host está num job que não dá mais para abrir (teto posto por
// um Studio antigo que já saiu). Só reiniciar o host solta; fica registrado.
func warnOrphanJob(host uint32) {
	if host == 0 || orphanWarned == host {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, host)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	if !processInJob(h, 0) || (legacyJob != 0 && processInJob(h, legacyJob)) {
		return
	}
	orphanWarned = host
	lifeLog(fmt.Sprintf("o host (pid %d) está em um job que este Studio não consegue abrir, talvez o limite de CPU ou RAM de uma versão anterior; se os terminais ficarem lentos, só reiniciar o host solta", host))
}

func processInJob(proc, job windows.Handle) bool {
	var in int32
	r, _, _ := procIsProcessInJob.Call(uintptr(proc), uintptr(job), uintptr(unsafe.Pointer(&in)))
	return r != 0 && in != 0
}

func setJobCPURate(job windows.Handle, percent int) error {
	r := jobCPURate{}
	if percent > 0 {
		r = jobCPURate{Flags: jobCPURateEnable | jobCPURateHardCap, Rate: uint32(percent * 100)}
	}
	_, err := windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation, uintptr(unsafe.Pointer(&r)), uint32(unsafe.Sizeof(r)))
	return err
}

func jobActiveProcesses(job windows.Handle) int {
	var ji struct {
		TotalUserTime, TotalKernelTime, ThisPeriodUser, ThisPeriodKernel int64
		PageFaults, Total, Active, Terminated                            uint32
	}
	if windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&ji)), uint32(unsafe.Sizeof(ji)), nil) != nil {
		return 0
	}
	return int(ji.Active)
}

// hostTree: o host em execução e todos os descendentes (Windows). O primeiro
// é o host.
func hostTree() ([]*procInfo, error) {
	b, err := os.ReadFile(hostPidPath())
	if err != nil {
		return nil, errors.New("o host não está rodando")
	}
	pid64, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	if err != nil {
		return nil, err
	}
	procs, err := readProcesses()
	if err != nil {
		return nil, err
	}
	return hostTreeOf(uint32(pid64), procs)
}

// limitTree: a árvore do host para os limites (os testes trocam).
var limitTree = hostTree

// hostTreeOf: o host e os descendentes, pela árvore que descarta pai mais novo
// que o filho e não repete processo. O Studio que iniciou o host já pode ter
// saído: se um programa de um terminal recebe o PID dele, o host vira
// "descendente" de si mesmo e a lista crescia sem fim (patch 0211).
func hostTreeOf(root uint32, procs []*procInfo) ([]*procInfo, error) {
	t := buildTree(procs)
	host := t.byPID[root]
	if host == nil || !strings.EqualFold(host.Name, "bethstudio-host.exe") {
		return nil, errors.New("o host não está rodando")
	}
	return t.subtree(host), nil
}

// limitTargets: quem entra no teto, da árvore do host. Ficam de fora o host, os
// consoles (conhost/OpenConsole), os programas do Beth Studio e tudo o que um
// Studio aberto dentro de um terminal abriu (as janelas WebView2 dele).
func limitTargets(tree []*procInfo) []*procInfo {
	var out []*procInfo
	skip := map[uint32]bool{}
	for i, p := range tree {
		name := strings.ToLower(p.Name)
		switch {
		case i == 0: // o host
		case skip[p.PPID] || name == "bethstudio-web.exe":
			skip[p.PID] = true
		case name == "conhost.exe" || name == "openconsole.exe" || strings.HasPrefix(name, "bethstudio"):
		default:
			out = append(out, p)
		}
	}
	return out
}

// applyWinCPULimit põe os programas dos terminais no job com o teto (percent >
// 0) ou tira o teto (0). Ao tirar, também devolve todos os núcleos a quem
// estava preso por afinidade. Devolve quantos processos estão no job.
func applyWinCPULimit(percent int, resetAff bool) (int, error) {
	cpuJobMu.Lock()
	defer cpuJobMu.Unlock()
	job, tree, err := prepareTermJob(percent > 0)
	if job != 0 && percent == 0 {
		// tirar o teto não depende de o host estar vivo
		if e := setJobCPURate(job, 0); e != nil {
			return 0, fmt.Errorf("teto: %w", e)
		}
	}
	if err != nil {
		if percent == 0 && job != 0 {
			return 0, nil // sem host, nada mais a devolver
		}
		return 0, err
	}
	if percent > 0 {
		if err := setJobCPURate(job, percent); err != nil {
			return 0, fmt.Errorf("teto: %w", err)
		}
		assignToJob(job, limitTargets(tree))
	}
	if resetAff {
		resetAffinity(tree)
	}
	return jobActiveProcesses(job), nil
}

// prepareTermJob abre o job dos terminais, solta o antigo e, se vai aplicar um
// teto, garante a cópia da handle no host (sem ela o teto não é aplicado: o
// Studio seguinte não conseguiria tirá-lo). job != 0 com err: host ausente.
func prepareTermJob(apply bool) (windows.Handle, []*procInfo, error) {
	tree, terr := limitTree()
	var host uint32
	if terr == nil {
		host = tree[0].PID
	}
	releaseLegacyJob(host)
	if host != 0 && cpuJob != 0 && cpuJobHost != host && jobActiveProcesses(cpuJob) == 0 {
		// host novo e job vazio: começa outro, sem o job pai do host anterior
		_ = windows.CloseHandle(cpuJob)
		cpuJob, cpuJobHost = 0, 0
	}
	job, err := cpuJobHandle()
	if err != nil {
		return 0, nil, fmt.Errorf("job: %w", err)
	}
	if terr != nil {
		return job, nil, terr
	}
	warnOrphanJob(host)
	if apply && cpuJobHost != host {
		if err := keepJobInHost(job, host); err != nil {
			return job, nil, fmt.Errorf("job no host: %w", err)
		}
		cpuJobHost = host
	}
	return job, tree, nil
}

// assignToJob põe os processos no job. Os pais vêm antes: o primeiro decide em
// que job pai este se encaixa, e os filhos abertos depois entram sozinhos.
// A falha é registrada uma vez por processo, só com nome e pid.
func assignToJob(job windows.Handle, ps []*procInfo) {
	failed := map[procKey]bool{}
	for _, p := range ps {
		h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if err == nil {
			// a handle segura o PID: se não é o mesmo processo, ele já saiu
			if sameProcess(h, p) && !processInJob(h, job) {
				err = windows.AssignProcessToJobObject(job, h)
				if err != nil && processExited(h) {
					err = nil
				}
			}
			_ = windows.CloseHandle(h)
		}
		if err == nil || errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			continue // no job, ou já saiu
		}
		failed[p.key()] = true
		if !assignFailed[p.key()] {
			eventsLog.note("studio", "LIMITE fora do teto: %s pid=%d: %v", p.Name, p.PID, err)
		}
	}
	assignFailed = failed
}

// sameProcess: a handle é do processo da lista (o PID pode ter sido reusado).
func sameProcess(h windows.Handle, p *procInfo) bool {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return false
	}
	return int64(c.HighDateTime)<<32|int64(c.LowDateTime) == p.Created
}

func processExited(h windows.Handle) bool {
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code != 259 // STILL_ACTIVE
}

// resetAffinity devolve todos os núcleos a quem estava preso por afinidade (o
// usuário acabou de ligar, mudar ou tirar o limite), para não somar dois limites.
func resetAffinity(tree []*procInfo) {
	all := cpuMask(cpuLimit.total)
	for _, p := range tree {
		h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION|windows.PROCESS_QUERY_INFORMATION, false, p.PID)
		if err != nil {
			continue
		}
		var pm, sm uintptr
		if r, _, _ := procGetProcessAffinityMsk.Call(uintptr(h), uintptr(unsafe.Pointer(&pm)), uintptr(unsafe.Pointer(&sm))); r != 0 && sm != 0 && pm != sm {
			want := sm
			if uint64(all) < uint64(sm) {
				want = uintptr(all)
			}
			_, _, _ = procSetProcessAffinityMsk.Call(uintptr(h), want)
		}
		_ = windows.CloseHandle(h)
	}
}

// applyWSLCPULimit: cores > 0 prende nos últimos núcleos; 0 devolve todos.
// Só mexe nas distros já ligadas (não liga nenhuma).
func applyWSLCPULimit(cores int) (int, error) {
	held := 0
	var errs []string
	for _, d := range apRunningDistros() {
		o, err := runHiddenOutput(20*time.Second, system32("wsl.exe"), "-d", d, "-e", "sh", "-c", cpuLinuxScript(cores))
		if err != nil && len(o) == 0 {
			errs = append(errs, d+": "+err.Error())
			continue
		}
		k, perr := parseCPULinux(string(o))
		if perr != nil {
			errs = append(errs, d+": "+perr.Error())
			continue
		}
		held += k
	}
	if len(errs) > 0 {
		return held, errors.New("WSL " + strings.Join(errs, "; "))
	}
	return held, nil
}

// runCPULimit: aplica o limite de 20 em 20 s (o terminal aberto depois entra na
// passada seguinte, e o que ele abrir em seguida entra sozinho; no WSL os
// terminais novos nascem do init e também precisam da passada), desfaz ao
// vencer o prazo e avisa na bandeja.
func (h *hub) runCPULimit(ctx context.Context) {
	// com ou sem limite ligado: o job antigo, se ainda tem nome, não segura o host
	cpuJobMu.Lock()
	var host uint32
	if tree, err := limitTree(); err == nil {
		host = tree[0].PID
	}
	releaseLegacyJob(host)
	warnOrphanJob(host)
	cpuJobMu.Unlock()
	t := time.NewTimer(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-cpuLimit.wake:
		}
		p := cpuLimit.plan(time.Now())
		if !p.idle() {
			var win, wsl int
			var msgs []string
			if p.Win >= 0 {
				n, err := applyWinCPULimit(p.Win, p.ResetAff)
				win = n
				if err != nil {
					msgs = append(msgs, err.Error())
				}
			}
			if p.WSL >= 0 {
				n, err := applyWSLCPULimit(p.WSL)
				wsl = n
				if err != nil {
					msgs = append(msgs, err.Error())
				}
			}
			cpuLimit.done(p, win, wsl, strings.Join(msgs, " · "))
			h.publishCPULimit()
			if p.Expired {
				eventsLog.note("studio", "ACAO limite_cpu venceu")
				lifeLog("limite de CPU dos terminais venceu; tudo volta ao normal")
				trayBalloon("CPU dos terminais de volta ao normal", "O prazo do limite acabou. Os terminais voltaram a usar a CPU toda.")
			}
		}
		t.Reset(cpuLimitEvery)
	}
}
