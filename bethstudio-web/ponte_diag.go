package main

// ponte_diag.go — diagnóstico automático da ponte (ponte v2, seção 3):
// "Ponte: 34 de 38 agentes conectados" e, por agente fora, o porquê e o botão.
// Desenho: docs/superpowers/specs/2026-12-03-ponte-v2-design.md.
//
// Junta os agentes que o Studio vê rodando nos terminais (a leitura de
// processos de agent_procs_*.go) com os agentes ligados à ponte (pelo pid do
// agente, senão pela pasta e ferramenta). O porquê de quem está fora sai da
// conferência dos registros de cada lado e ferramenta (só leitura, guardada
// por um tempo) e do estado da porta do WSL.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// ponteDiagTools: as ferramentas que a ponte atende (o resto não conta).
var ponteDiagTools = map[string]bool{"claude": true, "codex": true, "grok": true, "cursor": true, "muse": true, "opencode": true}

// ponteTermAgent: um agente rodando num terminal do Studio.
type ponteTermAgent struct {
	Side, Distro, Tool, Cwd string
	PID, Pane               int
}

var ponteTerms struct {
	mu   sync.Mutex
	list []ponteTermAgent
	at   time.Time
}

// ponteTermAgents: o agente de cada terminal (o mais antigo do terminal, como
// em paneAgents). No Windows só os de terminal do Studio (WEZTERM_PANE); no
// WSL também os de um /dev/pts sem a variável (host antigo), um por terminal.
func ponteTermAgents(nodes []apNode, side, distro string) []ponteTermAgent {
	sorted := append([]apNode(nil), nodes...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	seenPane := map[int]bool{}
	seenTTY := map[string]bool{}
	var out []ponteTermAgent
	for _, n := range sorted {
		tool := agentOfNode(n)
		if tool == "" {
			continue
		}
		pane := -1
		switch {
		case n.HasPane:
			if seenPane[n.Pane] {
				continue
			}
			seenPane[n.Pane] = true
			pane = n.Pane
		case side == "wsl" && strings.HasPrefix(n.TTY, "/dev/pts/"):
			if seenTTY[n.TTY] {
				continue
			}
			seenTTY[n.TTY] = true
		default:
			continue
		}
		if !ponteDiagTools[tool] {
			continue
		}
		out = append(out, ponteTermAgent{Side: side, Distro: distro, Tool: tool, Cwd: n.Cwd, PID: n.PID, Pane: pane})
	}
	return out
}

// ponteNoteTerminals: chamado a cada leitura de processos (agent_procs_windows.go).
func ponteNoteTerminals(win []apNode, linux map[string][]apNode) {
	list := ponteTermAgents(win, "windows", "")
	for d, nodes := range linux {
		list = append(list, ponteTermAgents(nodes, "wsl", d)...)
	}
	ponteTerms.mu.Lock()
	ponteTerms.list, ponteTerms.at = list, time.Now()
	ponteTerms.mu.Unlock()
}

func ponteTermsNow() []ponteTermAgent {
	ponteTerms.mu.Lock()
	defer ponteTerms.mu.Unlock()
	return append([]ponteTermAgent(nil), ponteTerms.list...)
}

// ---------------------------------------------------------------------------
// conferência dos registros (lado + ferramenta), guardada por um tempo
// ---------------------------------------------------------------------------

// ponteRegState: o registro de uma ferramenta num lado.
type ponteRegState struct {
	State  string // ok | missing | broken | old | unknown
	Detail string
}

var ponteRegCache struct {
	mu      sync.Mutex
	at      time.Time
	running bool
	done    chan struct{} // fecha quando a conferência em andamento acaba
	m       map[string]ponteRegState // "lado|distro|ferramenta"
}

const ponteRegCacheFor = 5 * time.Minute

// ponteDiagDistros: as distros que já rodam (variável para os testes, que não
// chamam o wsl.exe).
var ponteDiagDistros = ponteRunningDistros

func ponteRegKey(side, distro, tool string) string { return side + "|" + distro + "|" + tool }

// ponteRegCheckSide confere os registros de todas as ferramentas num lado
// (home = a pasta do usuário do lado, vista do Windows).
func ponteRegCheckSide(side, home string, native bool, exists func(string) bool) map[string]ponteRegState {
	out := map[string]ponteRegState{}
	// Claude: ~/.claude.json
	e, found, err := ponteReadMCPEntry(filepath.Join(home, ".claude.json"))
	switch {
	case err != nil:
		out["claude"] = ponteRegState{"unknown", err.Error()}
	case !found:
		out["claude"] = ponteRegState{"missing", "a ponte não está registrada no Claude deste lado"}
	default:
		if p := ponteDiagnoseEntry(e, exists); p != "" {
			out["claude"] = ponteRegState{"broken", p}
		} else if o := ponteWSLEntryOutdated(e); side == "wsl" && native && o != "" {
			out["claude"] = ponteRegState{"old", o}
		} else {
			out["claude"] = ponteRegState{State: "ok"}
		}
	}
	// Codex, Grok, Cursor: o arquivo do MCP
	for _, t := range []struct{ id, rel string }{{"codex", ".codex/config.toml"}, {"grok", ".grok/config.toml"}, {"cursor", ".cursor/mcp.json"}} {
		raw, err := os.ReadFile(filepath.Join(home, filepath.FromSlash(t.rel)))
		if err != nil {
			if os.IsNotExist(err) {
				out[t.id] = ponteRegState{"missing", "a ponte não está registrada no " + t.id + " deste lado (~/" + t.rel + ")"}
			} else {
				out[t.id] = ponteRegState{"unknown", err.Error()}
			}
			continue
		}
		var on bool
		if t.id == "cursor" {
			_, on, err = ponteJSONEdit(raw, "check", nil)
		} else {
			_, on, err = ponteTomlEdit(raw, "check", "")
		}
		switch {
		case err != nil:
			out[t.id] = ponteRegState{"broken", err.Error()}
		case !on:
			out[t.id] = ponteRegState{"missing", "a ponte não está registrada no " + t.id + " deste lado (~/" + t.rel + ")"}
		case side == "wsl" && native && !strings.Contains(string(raw), "/.local/bin/"+ponteLinuxBinName):
			out[t.id] = ponteRegState{"old", "registro antigo: usa o bethstudio-tool.exe do Windows pelo interop"}
		default:
			out[t.id] = ponteRegState{State: "ok"}
		}
	}
	// Muse e OpenCode: o arquivo do MCP (o aviso de sessão não entra no "ok")
	for _, t := range []struct {
		id   string
		path string
		edit func([]byte) ([]byte, bool, error)
	}{
		{"muse", ponteMuseConfigPath(side, home), func(raw []byte) ([]byte, bool, error) {
			return ponteMuseMCPEdit(raw, "check", "", nil)
		}},
		{"opencode", ponteOpenCodeConfigPath(side, home), func(raw []byte) ([]byte, bool, error) {
			return ponteOpenCodeMCPEdit(raw, "check", "", nil)
		}},
	} {
		rel, rerr := filepath.Rel(home, t.path)
		if rerr != nil {
			rel = t.path
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(t.path)
		if err != nil {
			if os.IsNotExist(err) {
				out[t.id] = ponteRegState{"missing", "a ponte não está registrada no " + t.id + " deste lado (~/" + rel + ")"}
			} else {
				out[t.id] = ponteRegState{"unknown", err.Error()}
			}
			continue
		}
		_, on, err := t.edit(raw)
		switch {
		case err != nil:
			out[t.id] = ponteRegState{"broken", err.Error()}
		case !on:
			out[t.id] = ponteRegState{"missing", "a ponte não está registrada no " + t.id + " deste lado (~/" + rel + ")"}
		case side == "wsl" && native && !strings.Contains(string(raw), "/.local/bin/"+ponteLinuxBinName):
			out[t.id] = ponteRegState{"old", "registro antigo: usa o bethstudio-tool.exe do Windows pelo interop"}
		default:
			out[t.id] = ponteRegState{State: "ok"}
		}
	}
	return out
}

// ponteRegCheckAll confere o Windows e as distros que já rodam (nunca liga uma).
// Uma conferência por vez: quem chega com outra em andamento espera por ela
// (ou desiste com o ctx) em vez de abrir outra.
func ponteRegCheckAll(ctx context.Context) {
	ponteRegCache.mu.Lock()
	if ponteRegCache.running {
		done := ponteRegCache.done
		ponteRegCache.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
		}
		return
	}
	ponteRegCache.running = true
	done := make(chan struct{})
	ponteRegCache.done = done
	ponteRegCache.mu.Unlock()
	m := map[string]ponteRegState{}
	defer func() {
		ponteRegCache.mu.Lock()
		ponteRegCache.m, ponteRegCache.at, ponteRegCache.running = m, time.Now(), false
		ponteRegCache.mu.Unlock()
		close(done)
	}()
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for t, s := range ponteRegCheckSide("windows", home, false, ponteWindowsPathExists) {
			m[ponteRegKey("windows", "", t)] = s
		}
	}
	native := ponteNativeWSL()
	for _, d := range ponteDiagDistros() {
		if ctx.Err() != nil {
			break
		}
		// a distro pode ter parado durante a conferência: o wsl.exe -d e o
		// \\wsl.localhost a ligariam de novo
		if !ponteDistroRunning(d) {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		home, err := ponteWSLHomeCached(c, d) // o $HOME já descoberto: um wsl.exe a menos
		cancel()
		if err != nil {
			continue
		}
		for t, s := range ponteRegCheckSide("wsl", home, native, ponteWSLPathExists(d)) {
			m[ponteRegKey("wsl", d, t)] = s
		}
	}
}

// ponteDistroRunning: a distro ainda roda (leitura nova; variável nos testes
// pela ponteDiagDistros).
func ponteDistroRunning(d string) bool {
	return slices.Contains(ponteDiagDistros(), d)
}

// ponteRegChecking: há uma conferência em andamento.
func ponteRegChecking() bool {
	ponteRegCache.mu.Lock()
	defer ponteRegCache.mu.Unlock()
	return ponteRegCache.running
}

// ponteFromWSLKey: no contexto do pedido que veio pela porta do WSL
// (ponte_wsl_listen.go).
type ponteFromWSLKey struct{}

func ponteFromWSL(ctx context.Context) bool {
	v, _ := ctx.Value(ponteFromWSLKey{}).(bool)
	return v
}

func ponteRegCached() (map[string]ponteRegState, time.Time) {
	ponteRegCache.mu.Lock()
	defer ponteRegCache.mu.Unlock()
	return ponteRegCache.m, ponteRegCache.at
}

// ---------------------------------------------------------------------------
// o diagnóstico
// ---------------------------------------------------------------------------

// ponteDiagInput: o que o diagnóstico junta (separado para os testes).
type ponteDiagInput struct {
	Enabled bool
	Terms   []ponteTermAgent
	Agents  []ponteDiagAgent
	Reg     map[string]ponteRegState
	// WSL: a porta da ponte na placa do WSL (só vale com Native)
	Native  bool
	WSLUp   bool
	WSLErr  string
	RegNote []ponteRegProblem
}

// ponteDiagAgent: um agente ligado à ponte, com o que o diagnóstico usa.
type ponteDiagAgent struct {
	Name, Side, Tool, Cwd, Bin string
	Ver, ClaudePID, PPID       int
}

// diagAgents: os agentes ligados agora (com os pids).
func (h *ponteHub) diagAgents() []ponteDiagAgent {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	out := make([]ponteDiagAgent, 0, len(h.agents))
	for _, a := range h.agents {
		if a.transient {
			continue
		}
		out = append(out, ponteDiagAgent{Name: a.Name, Side: a.Side, Tool: a.Tool, Cwd: a.Cwd, Bin: a.Bin, Ver: a.Ver, ClaudePID: a.claudePID, PPID: a.ppid})
	}
	return out
}

// ponteToolMatches: a ferramenta do agente na ponte é a do terminal.
func ponteToolMatches(agentTool, termTool string) bool {
	if agentTool == termTool {
		return true
	}
	// servidor antigo (sem --ferramenta) ou sem sessão do Claude: "mcp" / ""
	return termTool == "claude" && (agentTool == "" || agentTool == "mcp")
}

// ponteDiagnose: o diagnóstico (sem efeitos: os testes chamam direto).
func ponteDiagnose(in ponteDiagInput) ponteDiagView {
	v := ponteDiagView{Enabled: in.Enabled, Items: []ponteDiagItem{}}
	used := make([]bool, len(in.Agents))
	// pela pasta e ferramenta, se só um servir
	byFolder := func(t ponteTermAgent) int {
		found := -1
		for i, a := range in.Agents {
			if used[i] || a.Side != t.Side || !ponteToolMatches(a.Tool, t.Tool) || t.Cwd == "" || ponteCwdKey(a.Cwd) != ponteCwdKey(t.Cwd) {
				continue
			}
			if found >= 0 {
				return -1
			}
			found = i
		}
		return found
	}
	// primeiro os casamentos pelo pid (exatos), depois os pela pasta
	idx := make([]int, len(in.Terms))
	for i := range idx {
		idx[i] = -1
	}
	for pass := 0; pass < 2; pass++ {
		for i, t := range in.Terms {
			if idx[i] >= 0 {
				continue
			}
			j := -1
			if pass == 0 {
				for k, a := range in.Agents {
					if !used[k] && a.Side == t.Side && t.PID > 0 && (a.ClaudePID == t.PID || a.PPID == t.PID) {
						j = k
						break
					}
				}
			} else {
				j = byFolder(t)
			}
			if j >= 0 {
				used[j], idx[i] = true, j
			}
		}
	}
	for i, t := range in.Terms {
		it := ponteDiagItem{Pane: t.Pane, Side: t.Side, Distro: t.Distro, Tool: t.Tool, Cwd: t.Cwd, PID: t.PID}
		if j := idx[i]; j >= 0 {
			a := in.Agents[j]
			it.Name, it.OK, it.Code, it.Reason = a.Name, true, "ok", "conectado"
			switch {
			case a.Ver < ponteProtoVersion && t.Side == "windows":
				// o registro do Windows já aponta para o bethstudio-tool.exe
				// novo: basta a sessão abrir o servidor de novo
				it.Code, it.Reason = "old_version", "conectado com um cliente antigo da ponte (sem confirmação de recebimento): feche e abra a sessão (no Claude: /mcp e reconectar beth-ponte)"
			case a.Ver < ponteProtoVersion:
				it.Code, it.Reason = "old_version", "conectado com um cliente antigo da ponte (sem confirmação de recebimento): use Registrar de novo e depois feche e abra a sessão"
				it.Fix = "setup"
			case t.Side == "wsl" && in.Native && a.Bin == "windows":
				it.Code, it.Reason = "reg_old", "conectado pelo bethstudio-tool.exe do Windows (interop): use Registrar de novo para o programa Linux"
				it.Fix = "setup"
			}
			v.Connected++
		} else {
			it.Code, it.Reason, it.Fix = ponteDiagWhy(in, t)
		}
		v.Items = append(v.Items, it)
	}
	v.Total = len(in.Terms)
	sort.SliceStable(v.Items, func(i, j int) bool {
		if v.Items[i].OK != v.Items[j].OK {
			return !v.Items[i].OK // os de fora primeiro
		}
		return v.Items[i].Pane < v.Items[j].Pane
	})
	v.Summary = ponteDiagSummary(v.Connected, v.Total, in.Enabled)
	if in.Native && !in.WSLUp {
		msg := "a porta da ponte na placa do WSL não está aberta: os agentes do WSL não alcançam o Studio"
		if in.WSLErr != "" {
			msg = in.WSLErr
		}
		v.Notes = append(v.Notes, msg)
	}
	for _, p := range in.RegNote {
		side := "Claude no Windows"
		if p.Target == "wsl" {
			side = "Claude no WSL (" + p.Distro + ")"
		}
		v.Notes = append(v.Notes, side+": registro estragado: "+p.Problem)
	}
	return v
}

// ponteDiagWhy: por que um agente do terminal não está na ponte.
func ponteDiagWhy(in ponteDiagInput, t ponteTermAgent) (code, reason, fix string) {
	if !in.Enabled {
		return "ponte_off", "a ponte está desligada", ""
	}
	if t.Side == "wsl" && in.Native && !in.WSLUp {
		r := "o WSL não alcança o Studio: a porta da ponte na placa do WSL não está aberta"
		if in.WSLErr != "" {
			r = in.WSLErr
		}
		return "hub_unreachable", r, "firewall"
	}
	st, ok := in.Reg[ponteRegKey(t.Side, t.Distro, t.Tool)]
	if ok {
		switch st.State {
		case "broken":
			return "reg_broken", "registro estragado: " + st.Detail, "setup"
		case "missing":
			return "reg_missing", st.Detail, "setup"
		case "old":
			return "reg_old", st.Detail + " (pode ter caído com ele)", "setup"
		}
	}
	return "mcp_not_connected", "o servidor da ponte desta sessão não conectou: a sessão foi aberta antes do registro, ou o servidor caiu. Feche e abra a sessão (no Claude: /mcp e reconectar beth-ponte)", ""
}

// ponteDiagNow: GET/POST /api/ponte/diagnostico[?full=1]. full confere os
// registros agora; senão usa a conferência guardada (e a refaz em segundo
// plano se passou de ponteRegCacheFor).
//
// mayCheck=false (pedido vindo da porta do WSL): nunca confere os registros
// (nada de wsl.exe a pedido de um agente); usa só o que já foi conferido.
func ponteDiagNow(ctx context.Context, full, mayCheck bool) ponteDiagView {
	reg, at := ponteRegCached()
	enabled := settings.ponte().Enabled
	switch {
	case !enabled || !mayCheck:
		// desligada (todos fora pelo mesmo motivo) ou pedido do WSL
	case full || reg == nil:
		c, cancel := context.WithTimeout(ctx, 90*time.Second)
		ponteRegCheckAll(c)
		cancel()
		reg, at = ponteRegCached()
	case time.Since(at) > ponteRegCacheFor && !ponteRegChecking():
		go ponteRegCheckAll(context.Background()) // uma por vez (ponteRegCheckAll)
	}
	url, werr := ponteWSLStatus()
	v := ponteDiagnose(ponteDiagInput{
		Enabled: enabled, Terms: ponteTermsNow(), Agents: ponte.diagAgents(), Reg: reg,
		Native: ponteNativeWSL(), WSLUp: url != "", WSLErr: werr, RegNote: ponteRegList(),
	})
	if !at.IsZero() {
		v.Checked = at.UnixMilli()
	}
	return v
}
