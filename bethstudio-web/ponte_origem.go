package main

// ponte_origem.go — de qual conversa vem um comando `ponte` rodado no terminal.
//
// O Claude roda o comando num shell, então o primeiro processo acima dos shells é ele, e o
// servidor MCP da ponte é filho do mesmo Claude. O comando manda ao Studio os dois lados disso (o
// pid de quem o rodou e os filhos dele); o Studio só reconhece quem já está na ponte com esse par
// (ponteHub.caller). Variável de ambiente, --nome e pasta não valem: qualquer agente as
// escreve. Sem o par (ponte desligada na sessão, outro programa no meio, .exe chamado de dentro do
// WSL), o comando é um terminal qualquer.
//
// Vai nos dois programas (Windows e o Linux do WSL: build.ps1).

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

type ponteProcInfo struct {
	PPID int
	Name string
}

// ponteProcSnapOS e ponteProcStartOS: a lista de processos e a hora em que um começou, no Windows
// (ponte_names.go). O pid do pai pode ter sido reaproveitado: pai mais novo que o filho não é pai.
var (
	ponteProcSnapOS  func() map[int]ponteProcInfo
	ponteProcStartOS func(pid int) (int64, bool)
)

func ponteProcSnap() map[int]ponteProcInfo {
	if ponteProcSnapOS != nil {
		return ponteProcSnapOS()
	}
	out := map[int]ponteProcInfo{}
	if runtime.GOOS == "darwin" {
		b, _ := exec.Command("ps", "-axo", "pid=,ppid=,comm=").Output()
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 3 {
				continue
			}
			pid, _ := strconv.Atoi(f[0])
			pp, _ := strconv.Atoi(f[1])
			n := strings.Join(f[2:], " ")
			out[pid] = ponteProcInfo{pp, strings.TrimPrefix(n[strings.LastIndex(n, "/")+1:], "-")}
		}
		return out
	}
	es, _ := os.ReadDir("/proc")
	for _, e := range es {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		// "123 (nome) S 45 ...": o nome pode ter espaço e parênteses
		s := string(b)
		i, j := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if i < 0 || j < i {
			continue
		}
		if f := strings.Fields(s[j+1:]); len(f) > 1 {
			pp, _ := strconv.Atoi(f[1])
			out[pid] = ponteProcInfo{pp, s[i+1 : j]}
		}
	}
	return out
}

// ponteShells: o que pode estar entre o Claude e o comando. Qualquer outro programa no meio (o
// Codex aberto pelo Claude, um script) é outra origem.
var ponteShells = map[string]bool{"bash": true, "sh": true, "dash": true, "zsh": true, "fish": true, "ksh": true, "busybox": true,
	"pwsh": true, "powershell": true, "cmd": true, "timeout": true, "env": true, "nohup": true, "xargs": true, "time": true, "stdbuf": true, "setsid": true}

// ponteOrigin: o primeiro processo acima dos shells e os filhos diretos dele. 0 = não se sabe.
func ponteOrigin(procs map[int]ponteProcInfo, pid int, start func(int) (int64, bool)) (caller int, children []int) {
	for i := 0; i < 32; i++ {
		p, ok := procs[pid]
		if !ok || p.PPID <= 1 || p.PPID == pid {
			return 0, nil
		}
		up, ok := procs[p.PPID]
		if !ok {
			return 0, nil
		}
		if start != nil {
			a, ok1 := start(p.PPID)
			b, ok2 := start(pid)
			if !ok1 || !ok2 || a > b {
				return 0, nil
			}
		}
		pid = p.PPID
		if !ponteShells[strings.TrimSuffix(strings.ToLower(up.Name), ".exe")] {
			for c, x := range procs {
				if x.PPID == pid && c != pid && len(children) < 500 {
					children = append(children, c)
				}
			}
			return pid, children
		}
	}
	return 0, nil
}

// ponteUnsureText: a recusa de quem não se sabe quem é. Direta, porque quem lê é um agente: um
// deles repetiu o comando recusado quase 200 vezes.
func ponteUnsureText(tool string) string {
	return "a ponte não sabe de qual conversa vem este comando, e o usuário deixou a ponte de um grupo só entre os agentes dele. " +
		"Não repita este comando: ele vai falhar de novo. Use a ferramenta mcp__beth-ponte__" + tool +
		". Se ela não está entre as suas ferramentas, a ponte está desligada nesta sessão: avise o usuário."
}
