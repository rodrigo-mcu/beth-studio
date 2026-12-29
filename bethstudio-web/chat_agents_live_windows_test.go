package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestChatAgentsLive acompanha agentes de teste abertos fora do Studio (com WEZTERM_PANE de
// mentira) pela leitura de processos de verdade. Só imprime estados e contagens.
//
//	BETHSTUDIO_CHAT_LIVE=<segundos>
//	BETHSTUDIO_CHAT_SCR=<pane>=<arquivo com a saída bruta do terminal>[;...]   (o título)
//	BETHSTUDIO_CHAT_OCHOME=<HOME de teste no WSL>; o programa Linux da ponte fica ao lado do teste
func TestChatAgentsLive(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("BETHSTUDIO_CHAT_LIVE"))
	if secs == 0 {
		t.Skip("sem BETHSTUDIO_CHAT_LIVE")
	}
	scr := map[int]string{}
	for _, kv := range strings.Split(os.Getenv("BETHSTUDIO_CHAT_SCR"), ";") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			n, _ := strconv.Atoi(k)
			scr[n] = v
		}
	}
	titleRe := regexp.MustCompile("\x1b\\][02];([^\x07\x1b]*)")
	titles := func() map[int]string {
		out := map[int]string{}
		for p, f := range scr {
			b, _ := os.ReadFile(f)
			if m := titleRe.FindAllSubmatch(b, -1); m != nil {
				out[p] = string(m[len(m)-1][1])
			}
		}
		return out
	}
	ask := ocAskFor
	ocHome := os.Getenv("BETHSTUDIO_CHAT_OCHOME")
	if ocHome != "" {
		h := &ocHelper{start: liveOCHelper(ocHome)}
		defer func() { h.mu.Lock(); h.closeLocked(); h.mu.Unlock() }()
		ask = func(string, string) ocAsk { return h.ask }
	}
	c := newChatCoord(chatDeps{records: func() []agentRecord { return nil }, now: time.Now, logf: func(string, ...any) {}})
	c.live = newChatLive(chatLiveDeps{now: time.Now, titles: titles, ask: ask, glob: globFiles})
	last := map[int]string{}
	var scan, worst time.Duration
	scans := 0
	begin := time.Now()
	for time.Since(begin) < time.Duration(secs)*time.Second {
		t0 := time.Now()
		win, byPID, err := apWindowsNodes()
		if err != nil {
			t.Fatal(err)
		}
		t1 := time.Now()
		noteAgentData(win, byPID, t1)
		if d := time.Since(t1); d > worst {
			worst = d
		}
		running := apRunningDistros()
		linux := map[string][]apNode{}
		for _, d := range running {
			if ns, err := apLinuxNodes(d); err == nil {
				linux[d] = ns
			}
		}
		marked := 0
		if ocHome != "" {
			for _, ns := range linux {
				for i := range ns {
					if ns[i].OtherData && ns[i].Pane >= 900000 {
						marked++
						ns[i].OtherData = false // o HOME de teste é outro de propósito
					}
				}
			}
		}
		c.live.feed(win, linux, running)
		scan += time.Since(t0)
		scans++
		for i := 0; i < 3; i++ {
			for _, p := range c.live.panes() {
				if p < 900000 {
					continue // terminais da pessoa: nem abrir
				}
				r := c.Poll(chatPollReq{Pane: p})
				kinds := map[string]int{}
				for _, it := range r.Items {
					kinds[it.Kind]++
				}
				sid := r.Session
				if len(sid) > 6 {
					sid = sid[len(sid)-6:]
				}
				s := fmt.Sprintf("%s estado=%s sessão=%s itens=%v fase=%s fila=%d outra-pasta=%d", r.Agent, r.State, sid, kinds, r.Phase, len(r.Queued), marked)
				if s != last[p] {
					last[p] = s
					t.Logf("%5.1fs pane %d %s", time.Since(begin).Seconds(), p, s)
				}
			}
			time.Sleep(700 * time.Millisecond)
		}
	}
	t.Logf("leituras=%d média=%v; travas do Codex no Windows, a pior: %v", scans, scan/time.Duration(scans), worst)
}

// liveOCHelper: o leitor aberto como o Studio abre (ocHelperCmd e o lançador da ponte), com o
// HOME de teste. O lançador é gravado em dataDir(): rode com APPDATA isolado.
func liveOCHelper(home string) func() (*exec.Cmd, error) {
	return func() (*exec.Cmd, error) {
		if os.Getenv("BETHSTUDIO_HOST_ID") == "" {
			return nil, errors.New("rode com APPDATA e BETHSTUDIO_HOST_ID isolados")
		}
		ds := apRunningDistros()
		if len(ds) == 0 {
			return nil, errors.New("nenhuma distro ligada")
		}
		cmd, err := ocHelperCmd(ds[0])
		if err != nil {
			return nil, err
		}
		i := slices.Index(cmd.Args, "--exec")
		cmd.Args = slices.Insert(cmd.Args, i+1, "env", "HOME="+home)
		return cmd, nil
	}
}
