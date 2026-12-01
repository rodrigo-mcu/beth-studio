//go:build windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestCPULimitHelper é o processo auxiliar dos testes abaixo (o próprio binário
// de teste): "lag" faz o papel do host e mede o atraso de um timer de 10 ms;
// "spin" gira 4 threads; "sleep" só espera. Sai quando a entrada fecha, ou em 60 s.
func TestCPULimitHelper(t *testing.T) {
	mode := os.Getenv("BETH_CPU_HELPER")
	if mode == "" {
		t.Skip("só como auxiliar")
	}
	time.AfterFunc(60*time.Second, func() { os.Exit(0) })
	var max atomic.Int64
	switch mode {
	case "spin":
		for i := 0; i < 4; i++ {
			go func() {
				for x := 0; ; x++ {
					_ = x * x
				}
			}()
		}
	case "lag":
		go func() {
			for {
				t0 := time.Now()
				time.Sleep(10 * time.Millisecond)
				if d := int64(time.Since(t0)) - int64(10*time.Millisecond); d > max.Load() {
					max.Store(d)
				}
			}
		}()
	}
	in := bufio.NewScanner(os.Stdin)
	var kids []io.Closer
	for in.Scan() {
		switch in.Text() {
		case "lag":
			fmt.Println("=", time.Duration(max.Swap(0)).Milliseconds())
		case "abrir":
			c := helperCmd("sleep")
			w, _ := c.StdinPipe()
			kids = append(kids, w)
			if err := c.Start(); err != nil {
				fmt.Println("= 0")
				continue
			}
			fmt.Println("=", c.Process.Pid)
		}
	}
	for _, k := range kids {
		_ = k.Close()
	}
	os.Exit(0)
}

func helperCmd(mode string) *exec.Cmd {
	c := exec.Command(os.Args[0], "-test.run=^TestCPULimitHelper$")
	c.Env = append(os.Environ(), "BETH_CPU_HELPER="+mode, "GOMAXPROCS=4")
	return c
}

type cpuHelper struct {
	p   *procInfo
	in  io.Writer
	out *bufio.Scanner
}

func (h cpuHelper) ask(t *testing.T, q string) int {
	t.Helper()
	fmt.Fprintln(h.in, q)
	for h.out.Scan() {
		if v, ok := strings.CutPrefix(h.out.Text(), "= "); ok {
			n, _ := strconv.Atoi(v)
			return n
		}
	}
	t.Fatal("o auxiliar saiu")
	return 0
}

func startCPUHelper(t *testing.T, mode string) cpuHelper {
	t.Helper()
	c := helperCmd(mode)
	in, _ := c.StdinPipe()
	out, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	// prioridade normal: o teste pode rodar em Idle, e aí o atraso seria dele
	if h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(c.Process.Pid)); err == nil {
		_ = windows.SetPriorityClass(h, windows.NORMAL_PRIORITY_CLASS)
		_ = windows.CloseHandle(h)
	}
	t.Cleanup(func() { _ = in.Close(); _ = c.Process.Kill(); _ = c.Wait() })
	return cpuHelper{procByPID(t, uint32(c.Process.Pid)), in, bufio.NewScanner(out)}
}

func procByPID(t *testing.T, pid uint32) *procInfo {
	t.Helper()
	ps, err := readProcesses()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.PID == pid {
			p.Name = "pwsh.exe" // o binário do go test se chama bethstudio-web.test.exe
			return p
		}
	}
	t.Fatalf("pid %d não está na lista", pid)
	return nil
}

// coresOf: núcleos gastos pelo processo durante d.
func coresOf(t *testing.T, p *procInfo, d time.Duration) float64 {
	t.Helper()
	a, t0 := procByPID(t, p.PID).CPUTime, time.Now()
	time.Sleep(d)
	return float64(procByPID(t, p.PID).CPUTime-a) / float64(time.Since(t0)/100)
}

func pidInJob(t *testing.T, pid uint32, job windows.Handle) bool {
	t.Helper()
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	return processInJob(h, job)
}

// isolateCPUJobs: jobs com nome próprio do teste; nunca os do Studio em uso.
func isolateCPUJobs(t *testing.T) {
	t.Helper()
	if testing.Short() || os.Getenv("CI") != "" {
		t.Skip("mede CPU de verdade")
	}
	t.Setenv("BETHSTUDIO_HOST_ID", fmt.Sprintf("cputest-%d-%d", os.Getpid(), time.Now().UnixNano()))
	oc, oh, ol, olh, ow, ot := cpuJob, cpuJobHost, legacyJob, legacyJobHost, orphanWarned, limitTree
	cpuJob, cpuJobHost, legacyJob, legacyJobHost = 0, 0, 0, 0
	t.Cleanup(func() {
		forgetCPUJobs()
		cpuJob, cpuJobHost, legacyJob, legacyJobHost, orphanWarned, limitTree = oc, oh, ol, olh, ow, ot
	})
}

// forgetCPUJobs: o que acontece quando o Studio sai (as handles dele fecham).
func forgetCPUJobs() {
	for _, h := range []windows.Handle{cpuJob, legacyJob} {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}
	cpuJob, cpuJobHost, legacyJob, legacyJobHost = 0, 0, 0, 0
}

// oldStudioJob: o job das versões até 2026-12-01.
func oldStudioJob(t *testing.T) windows.Handle {
	t.Helper()
	p, _ := windows.UTF16PtrFromString(cpuJobName("BethStudioCpuLimit"))
	j, err := windows.CreateJobObject(nil, p)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func jobRate(t *testing.T, job windows.Handle) jobCPURate {
	t.Helper()
	var r jobCPURate
	if err := windows.QueryInformationJobObject(job, windows.JobObjectCpuRateControlInformation, uintptr(unsafe.Pointer(&r)), uint32(unsafe.Sizeof(r)), nil); err != nil {
		t.Fatal(err)
	}
	return r
}

func jobMemLimited(t *testing.T, job windows.Handle) bool {
	t.Helper()
	var i windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&i)), uint32(unsafe.Sizeof(i)), nil); err != nil {
		t.Fatal(err)
	}
	if i.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE != 0 {
		t.Fatal("KILL_ON_JOB_CLOSE ligado")
	}
	return i.BasicLimitInformation.LimitFlags&windows.JOB_OBJECT_LIMIT_JOB_MEMORY != 0
}

// O caminho inteiro, com processos próprios: o host preso no job antigo atrasa;
// o Studio novo solta o job antigo e aplica o teto só aos terminais; o terminal
// aberto depois entra na passada seguinte; trocar de Studio não perde o job.
func TestHostForaDoTetoNaoAtrasa(t *testing.T) {
	isolateCPUJobs(t)
	host, shell := startCPUHelper(t, "lag"), startCPUHelper(t, "spin")
	host.p.Name = "bethstudio-host.exe" // só na lista: é o auxiliar do teste
	tree := []*procInfo{host.p, shell.p}
	limitTree = func() ([]*procInfo, error) { return tree, nil }
	pct := 5
	if m := 100 / cpuLimit.total; m > pct {
		pct = m // perto de 1 núcleo; o laço pede 4
	}
	limit := float64(pct*cpuLimit.total) / 100
	lag := func() int {
		host.ask(t, "lag")
		time.Sleep(3 * time.Second)
		return host.ask(t, "lag")
	}

	old := oldStudioJob(t)
	assignToJob(old, tree)
	if !pidInJob(t, host.p.PID, old) || !pidInJob(t, shell.p.PID, old) {
		t.Fatal("não entraram no job antigo")
	}
	free, base := coresOf(t, shell.p, time.Second), lag()
	if err := setJobCPURate(old, pct); err != nil {
		t.Fatal(err)
	}
	if err := setJobMemoryLimit(old, 4<<30); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	inside := lag()

	// Studio novo, com o antigo ainda segurando o job dele
	if n, err := applyWinCPULimit(pct, false); err != nil || n != 1 {
		t.Fatalf("aplicar: %d %v", n, err)
	}
	if jobRate(t, old).Flags != 0 || jobMemLimited(t, old) {
		t.Fatal("o job antigo ficou com teto")
	}
	if pidInJob(t, host.p.PID, cpuJob) || !pidInJob(t, shell.p.PID, cpuJob) {
		t.Fatal("host dentro ou terminal fora do job novo")
	}
	time.Sleep(time.Second)
	outside, capped := lag(), coresOf(t, shell.p, 2*time.Second)
	t.Logf("atraso máximo do timer do host em 3 s: sem teto %d ms, host no teto %d ms, só o terminal no teto %d ms; laço: livre %.2f, com teto de %d%% %.2f núcleos (máx %.2f)",
		base, inside, outside, free, pct, capped, limit)
	if inside < 100 || outside*3 > inside {
		t.Errorf("atraso dentro %d ms, fora %d ms", inside, outside)
	}
	if capped > limit*1.5 {
		t.Errorf("o teto não valeu: %.2f núcleos", capped)
	}

	// terminal novo: nasce só no job antigo (sem teto) e entra na passada
	pid := uint32(host.ask(t, "abrir"))
	if !pidInJob(t, pid, old) || pidInJob(t, pid, cpuJob) {
		t.Fatal("herança diferente da esperada")
	}
	tree = append(tree, procByPID(t, pid))
	if _, err := applyWinCPULimit(pct, false); err != nil || !pidInJob(t, pid, cpuJob) {
		t.Fatalf("o terminal novo não entrou: %v", err)
	}

	// o teto de RAM usa o mesmo job e também deixa o host fora
	if n, _, err := applyWinRAMLimit(4 << 30); err != nil || n != 2 || !jobMemLimited(t, cpuJob) {
		t.Fatalf("RAM: %d %v", n, err)
	}

	// todos os Studios saem; o seguinte reabre os dois jobs pela cópia no host
	_ = windows.CloseHandle(old)
	forgetCPUJobs()
	if _, err := applyWinCPULimit(0, true); err != nil {
		t.Fatal(err)
	}
	if legacyJob == 0 || !pidInJob(t, host.p.PID, legacyJob) || !pidInJob(t, shell.p.PID, cpuJob) {
		t.Fatal("o Studio seguinte não reabriu os mesmos jobs")
	}
	if _, _, err := applyWinRAMLimit(0); err != nil || jobMemLimited(t, cpuJob) {
		t.Fatalf("RAM não saiu: %v", err)
	}

	// o Studio antigo volta, põe o teto de novo e sai: o novo solta
	old = oldStudioJob(t)
	_ = setJobCPURate(old, pct)
	_ = windows.CloseHandle(old)
	forgetCPUJobs()
	if _, err := applyWinCPULimit(0, false); err != nil || jobRate(t, legacyJob).Flags != 0 || jobRate(t, cpuJob).Flags != 0 {
		t.Fatalf("sobrou teto: %v", err)
	}
	if c := coresOf(t, shell.p, time.Second); c < capped*1.5 {
		t.Fatalf("sem limite continuou preso: %.2f núcleos", c)
	}
}

// O host nunca esteve em job: o terminal entra no job novo do mesmo jeito.
// Host novo com o job vazio: começa outro job.
func TestJobDosTerminaisSemJobAntigo(t *testing.T) {
	isolateCPUJobs(t)
	host, shell := startCPUHelper(t, "sleep"), startCPUHelper(t, "sleep")
	tree := []*procInfo{host.p, shell.p}
	limitTree = func() ([]*procInfo, error) { return tree, nil }
	if n, err := applyWinCPULimit(50, false); err != nil || n != 1 || legacyJob != 0 {
		t.Fatalf("%d %v", n, err)
	}
	if pidInJob(t, host.p.PID, cpuJob) {
		t.Fatal("o host entrou")
	}
	if err := setJobCPURate(cpuJob, 0); err != nil {
		t.Fatal(err)
	}
}

// O defeito das versões até 2026-12-01: fechado o Studio, o job perde o nome e o
// teto fica; o job do Studio seguinte se encaixa dentro e os tetos se multiplicam.
func TestTetosDeJobsEncaixadosSeMultiplicam(t *testing.T) {
	isolateCPUJobs(t)
	p := startCPUHelper(t, "spin")
	outer := oldStudioJob(t)
	assignToJob(outer, []*procInfo{p.p})
	if err := setJobCPURate(outer, 10); err != nil {
		t.Fatal(err)
	}
	_ = windows.CloseHandle(outer) // o Studio antigo saiu
	inner := oldStudioJob(t)
	defer windows.CloseHandle(inner)
	if pidInJob(t, p.p.PID, inner) {
		t.Fatal("reabriu o mesmo job")
	}
	time.Sleep(time.Second)
	one := coresOf(t, p.p, 2*time.Second)
	assignToJob(inner, []*procInfo{p.p})
	if err := setJobCPURate(inner, 50); err != nil || !pidInJob(t, p.p.PID, inner) {
		t.Fatalf("não encaixou: %v", err)
	}
	time.Sleep(time.Second)
	two := coresOf(t, p.p, 2*time.Second)
	_ = setJobCPURate(inner, 0) // "remover o limite"
	time.Sleep(time.Second)
	after := coresOf(t, p.p, 2*time.Second)
	t.Logf("10%% = %.2f núcleos; 50%% dentro de 10%% = %.2f; removido o de dentro = %.2f (PC: %d)", one, two, after, cpuLimit.total)
	if two >= one || after > float64(cpuLimit.total)*0.15 {
		t.Fatalf("esperado: multiplica e o de fora fica; %.2f %.2f %.2f", one, two, after)
	}
}
