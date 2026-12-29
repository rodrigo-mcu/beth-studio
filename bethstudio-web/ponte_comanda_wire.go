package main

// ponte_comanda_wire.go — liga a ponte que comanda agentes (ponte_comanda.go)
// ao hub (abrir terminal, digitar, ler a tela, encerrar) e às rotas:
//
//	POST /api/ponte/cmd       {op, id, pid, pane, ...}  agentes (MCP e CLI), com a ponte ligada
//	GET  /api/ponte/comandar                            as opções e os agentes abertos (tela)
//	POST /api/ponte/comandar  {comandar, qualquer, encadear}
//	POST /api/ponte/revisao   {folder, mode, tool|pane, reply_to?, file?}  "Pedir revisão" da tela

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ponteCmd: o coordenador do Studio (nil até o hub subir; Label aceita nil).
var ponteCmd *ponteCmdCoord

func newHubPonteCmd(h *hub) *ponteCmdCoord {
	return newPonteCmdCoord(ponteCmdDeps{
		now:      time.Now,
		settings: settings.ponte,
		spawn:    h.ponteCmdSpawn,
		typeLine: func(pane int, line string) error {
			if h.bridge == nil {
				return errBridgeDown
			}
			// o shell novo ainda está subindo (perfil do PowerShell, login do bash)
			time.Sleep(1200 * time.Millisecond)
			return h.typeLine(pane, line)
		},
		waitAgent: func(ctx context.Context, pane int, tool string) error {
			return h.waitAgentIn(ctx, pane, tool, autoAgentWait)
		},
		paste: h.pastePrompt,
		renamed: func(pane int, name string) {
			if r, ok := recordAt(agentRecordsFor(agentSessionsDir(), settings.hostID()), pane); ok {
				sessionNames.ByAgent(r.SessionID, name)
			}
		},
		screen: func(pane int) (string, error) {
			return h.requestScrollback(pane, scrollbackTimeout)
		},
		phase: h.ponteCmdPhase,
		alive: func(pane int) bool {
			_, ok := h.paneLite(pane)
			return ok
		},
		agentAt: func(pane int) string {
			m, _ := h.paneAgentsNow()
			return m[pane]
		},
		kill: func(pane int) error {
			if h.readOnly {
				return errors.New("modo somente leitura")
			}
			if h.bridge == nil {
				return errBridgeDown
			}
			lifeLog(fmt.Sprintf("ponte: encerrar o terminal #%d aberto pela ponte, pedido por quem o abriu", pane))
			return h.bridge.write(map[string]any{"op": "kill", "pane_id": pane})
		},
		barred: h.ponteCmdBarred,
		seat:   h.ponteCmdSeat,
		logf:   func(format string, args ...any) { eventsLog.note("studio", format, args...) },
	})
}

// ponteCmdBarred: um grupo de ponte fechada separa quem chama do agente do terminal?
func (h *hub) ponteCmdBarred(cl ponteCaller, pane int) bool {
	if !ponteGroupsOn() {
		return false
	}
	me, _ := h.ponteCmdWho(cl)
	to, _ := h.pontePaneSide(pane)
	return !ponteMayTalk(me, to)
}

// ponteCmdWho: o lado de quem chama e, se é de um grupo, qual agente dele.
func (h *hub) ponteCmdWho(cl ponteCaller) (ponteGroupSide, groupRef) {
	ponte.mu.Lock()
	me, ref := ponte.sideLocked(cl.ID), ponte.refLocked(cl.ID)
	ponte.mu.Unlock()
	if me.Unsure && cl.Pane >= 0 {
		return h.pontePaneSide(cl.Pane) // o comando rodado no terminal de um agente
	}
	return me, ref
}

// pontePaneSide: o lado do agente do terminal. Um terminal pendente é do grupo que o abriu.
func (h *hub) pontePaneSide(pane int) (ponteGroupSide, groupRef) {
	dir, host := agentSessionsDir(), settings.hostID()
	if g := agentGroups.Load().index().pending[pendingKey(host, pane)]; g != "" {
		return ponteGroupSide{Only: g}, groupRef{}
	}
	m, _ := h.paneAgentsNow()
	r, ok := chatRecordFor(agentRecordsFor(dir, host), pane)
	if !ok {
		// a lista é relida a cada 3 s, e o agente pode ter acabado de entrar no grupo. O
		// registro encerrado vale enquanto nada mais roda ali: é a tela de quem saiu
		r, ok = readAgentRecord(agentRecordFile(dir, host, pane))
		ok = ok && r.Pane == pane && r.Host == host && (r.Ended == 0 || m[pane] == "")
	}
	if ok && r.isClaude() {
		s, known := ponteSideOfSessions(r.SessionID)
		if !known {
			return ponteGroupSide{}, groupRef{} // sabe-se o terminal: não é um pendente
		}
		ref, _ := groupOfSession(r.SessionID)
		return s, ref
	}
	return ponteGroupSide{Unsure: m[pane] == "claude"}, groupRef{} // um Claude sem registro: não se sabe
}

// ponteCmdSpawn abre o terminal: WSL (distro pedida ou a padrão) ou o shell
// padrão do Windows; fora do Windows, o primeiro shell que o host oferece.
func (h *hub) ponteCmdSpawn(ctx context.Context, side, distro, cwd string) (int, string, error) {
	if h.readOnly {
		return 0, "", errors.New("modo somente leitura")
	}
	spec := paneSpec{}
	shell := ""
	switch {
	case side == "wsl":
		if distro != "" && !distroRe.MatchString(distro) {
			return 0, "", errors.New("distro inválida")
		}
		spec.ShellID, spec.Kind, spec.Distro = "wsl.default", "wsl", distro
		shell = "bash"
		if gate := h.wslGate; gate != nil {
			d := wslDistroForShell(spec.ShellID, distro, listWSLDistros(), defaultWSLDistro())
			if d != "" {
				if err := gate.Ensure(ctx, d); err != nil {
					return 0, "", err
				}
				if strings.HasPrefix(cwd, "/") && !gate.WaitDir(ctx, d, cwd) {
					return 0, "", fmt.Errorf("a pasta %s não existe no WSL %s", cwd, d)
				}
			}
		}
	case runtime.GOOS == "windows":
		spec.ShellID = defaultWindowsShell()
		shell = spec.ShellID
	default:
		ss := h.shellsList()
		if len(ss) == 0 {
			return 0, "", errors.New("o host ainda não disse quais shells existem")
		}
		spec.ShellID = ss[0].ID
		shell = "sh"
	}
	pane, err := (&hubRestoreEnv{h: h}).Spawn(ctx, spec, cwd)
	return pane, shell, err
}

// ponteCmdPhase: a fase que a janela calcula (gancho quando ligado, senão a
// tela); sem janela, o arquivo do gancho e o aviso do agente.
func (h *hub) ponteCmdPhase(pane int) string {
	if h.msgq != nil {
		if p, ok := h.msgq.PhaseOf(pane, 10*time.Second); ok && p != "unknown" {
			return p
		}
	}
	if rec, ok := agentFaseList()[strconv.Itoa(pane)]; ok {
		if rec.Phase != "running" || time.Since(time.UnixMilli(rec.At)) < 45*time.Minute {
			return rec.Phase
		}
	}
	if h.paneWaiting(pane) {
		return "waiting"
	}
	return ""
}

// ponteCmdCallerFor: quem chama, pelo id na ponte (precisa estar registrado).
func ponteCmdCallerFor(id string, pane int) (ponteCaller, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ponteCaller{}, errors.New("entre na ponte antes (ponte_agentes)")
	}
	for _, a := range ponte.list() {
		if a.ID == id {
			return ponteCaller{ID: id, Name: a.Name, Pane: pane, Side: a.Side}, nil
		}
	}
	return ponteCaller{}, errPonteUnknown
}

// servePonteCmd: POST /api/ponte/cmd (agentes). A ponte já está ligada (servePonte confere).
func (s *server) servePonteCmd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Op     string `json:"op"`
		ID     string `json:"id"`
		Pane   *int   `json:"pane"` // o terminal de quem chama (WEZTERM_PANE)
		Tool   string `json:"tool"`
		Cwd    string `json:"cwd"`
		Prompt string `json:"prompt"`
		Name   string `json:"name"`
		Side   string `json:"side"`
		Target string `json:"target"`
		Text   string `json:"text"`
		Lines  int    `json:"lines"`
		WaitMS int    `json:"timeout_ms"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	c := ponteCmd
	if req.Op == "info" {
		on := settings.ponte().Comandar && c != nil
		writeJSON(w, http.StatusOK, map[string]any{"comandar": on})
		return
	}
	if c == nil || (s.hub != nil && s.hub.readOnly) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "o Studio não pode abrir terminais agora (modo somente leitura ou sem host)"})
		return
	}
	if !settings.ponte().Comandar {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": errPonteCmdOff.Error()})
		return
	}
	pane := -1
	if req.Pane != nil && *req.Pane >= 0 {
		pane = *req.Pane
	}
	cl, err := ponteCmdCallerFor(req.ID, pane)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errPonteUnknown) {
			code = http.StatusGone
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	bad := func(err error) { writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()}) }
	switch req.Op {
	case "abrir":
		side := req.Side
		if side == "" && cl.Side == "wsl" && strings.HasPrefix(strings.TrimSpace(req.Cwd), "/") {
			side = "wsl"
		}
		ch, note, err := c.Open(r.Context(), cl, ponteOpenReq{Tool: req.Tool, Cwd: req.Cwd, Prompt: req.Prompt, Name: req.Name, Side: side})
		if err != nil && ch.At == 0 { // o terminal nem abriu (o número 0 é um terminal válido)
			bad(err)
			return
		}
		resp := map[string]any{"agent": ch, "note": note}
		if err != nil {
			resp["warning"] = err.Error()
		}
		writeJSON(w, http.StatusOK, resp)
	case "tela":
		p, txt, err := c.Screen(cl, req.Target, req.Lines)
		if err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane": p, "text": txt})
	case "escrever":
		p, err := c.Write(cl, req.Target, req.Text)
		if err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane": p})
	case "esperar":
		d := time.Duration(req.WaitMS) * time.Millisecond
		if d <= 0 || d > ponteMaxWait {
			d = ponteMaxWait
		}
		p, phase, done, err := c.Wait(r.Context(), cl, req.Target, d)
		if err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane": p, "phase": phase, "done": done})
	case "fechar":
		p, err := c.Close(cl, req.Target)
		if err != nil {
			bad(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pane": p})
	case "lista":
		writeJSON(w, http.StatusOK, map[string]any{"agents": c.List(&cl)})
	default:
		bad(errors.New("op inválida"))
	}
}

// servePonteComandar: a tela de Configurações (GET estado, POST opções).
func (s *server) servePonteComandar(w http.ResponseWriter, r *http.Request) {
	view := func() map[string]any {
		p := settings.ponte()
		list := []ponteChild{}
		if ponteCmd != nil {
			list = ponteCmd.List(nil)
		}
		return map[string]any{"enabled": p.Enabled, "comandar": p.Comandar, "qualquer": p.ComandarQualquer, "encadear": p.ComandarEncadear, "agents": list}
	}
	if r.Method == http.MethodGet {
		v := view()
		// ?folder=: os agentes da ponte nesta pasta (o "Devolver a revisão para")
		if f := r.URL.Query().Get("folder"); f != "" {
			v["ponte_agents"] = ponteAgentsInFolder(f)
		}
		writeJSON(w, http.StatusOK, v)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use GET ou POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub != nil && s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		Comandar *bool `json:"comandar"`
		Qualquer *bool `json:"qualquer"`
		Encadear *bool `json:"encadear"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	cur := settings.ponte()
	if body.Comandar != nil {
		cur.Comandar = *body.Comandar
	}
	if body.Qualquer != nil {
		cur.ComandarQualquer = *body.Qualquer
	}
	if body.Encadear != nil {
		cur.ComandarEncadear = *body.Encadear
	}
	if err := settings.setPonte(cur); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	eventsLog.note("studio", "PONTE_CMD opcoes comandar=%v qualquer=%v encadear=%v", cur.Comandar, cur.ComandarQualquer, cur.ComandarEncadear)
	writeJSON(w, http.StatusOK, view())
}

type ponteFolderAgent struct {
	Name   string `json:"name"`
	Tool   string `json:"tool,omitempty"`
	Online bool   `json:"online"`
}

// ponteAgentsInFolder: os agentes da ponte (ligados primeiro) cuja pasta é a pedida.
func ponteAgentsInFolder(folder string) []ponteFolderAgent {
	out := []ponteFolderAgent{}
	side, _, cwd, err := ponteFolderSide(folder)
	if err != nil || !settings.ponte().Enabled {
		return out
	}
	norm := func(p string) string {
		p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
		if side == "windows" {
			p = strings.ToLower(p)
		}
		return p
	}
	want := norm(cwd)
	for _, a := range ponte.list() {
		if a.Side == side && norm(a.Cwd) == want {
			out = append(out, ponteFolderAgent{Name: a.Name, Tool: a.Tool, Online: a.Online})
		}
	}
	return out
}

// ponteFolderSide: a pasta da tela (C:\... ou \\wsl.localhost\Distro\...) como
// o agente a vê: lado, distro e caminho.
func ponteFolderSide(folder string) (side, distro, cwd string, err error) {
	f := strings.TrimSpace(folder)
	low := strings.ToLower(f)
	for _, pre := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
		if strings.HasPrefix(low, pre) {
			rest := f[len(pre):]
			d := rest
			if i := strings.IndexAny(rest, `\/`); i >= 0 {
				d = rest[:i]
			}
			return "wsl", d, wslLinuxCwd(f), nil
		}
	}
	if w := windowsCwd(f); w != "" {
		return "windows", "", w, nil
	}
	if strings.HasPrefix(f, "/") {
		return "windows", "", f, nil // Mac/Linux: pasta local
	}
	return "", "", "", errors.New("pasta inválida")
}

// servePonteRevisao: "Pedir revisão" e "Ajudar a resolver conflitos" da tela.
// A pessoa pede: o dono é o Studio ("aberto por você").
func (s *server) servePonteRevisao(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub == nil || s.hub.readOnly || ponteCmd == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	if !settings.ponte().Comandar {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": errPonteCmdOff.Error()})
		return
	}
	var body struct {
		Folder  string `json:"folder"`
		Mode    string `json:"mode"` // revisar | conflitos
		Tool    string `json:"tool"` // agente novo
		Pane    *int   `json:"pane"` // ou um agente já aberto
		ReplyTo string `json:"reply_to"`
		File    string `json:"file"` // revisar só este arquivo (relativo à raiz)
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	side, distro, cwd, err := ponteFolderSide(body.Folder)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var conflicts []string
	op := ""
	if body.Mode == "conflitos" {
		clean, cerr := localFSClean(body.Folder)
		if cerr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": cerr.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		conflicts, op = worktreeConflicts(ctx, clean)
		cancel()
		if len(conflicts) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "não há arquivos em conflito nesta pasta agora"})
			return
		}
	} else if body.Mode != "revisar" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "modo inválido"})
		return
	}
	prompt, err := ponteReviewPrompt(body.Mode, cwd, body.File, body.ReplyTo, conflicts, op)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.Pane != nil {
		// um agente já aberto: a pessoa escolheu na tela
		m, _ := s.hub.paneAgentsNow()
		if m[*body.Pane] == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "esse terminal não tem agente agora"})
			return
		}
		if err := s.hub.pastePrompt(*body.Pane, prompt); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		eventsLog.note("studio", "PONTE_CMD op=%s dono=studio terminal=%d destino=aberto resultado=enviado", body.Mode, *body.Pane)
		writeJSON(w, http.StatusOK, map[string]any{"pane": *body.Pane, "note": "enviado ao agente"})
		return
	}
	cl := ponteCaller{ID: ponteCmdStudio, Name: "você", Pane: -1}
	name := ""
	if body.Mode == "revisar" {
		name = "revisor-" + strings.ToLower(strings.TrimSpace(body.Tool))
	}
	ch, note, err := ponteCmd.Open(r.Context(), cl, ponteOpenReq{Tool: body.Tool, Cwd: cwd, Prompt: prompt, Name: ponteUniqueName(name), Side: side, Distro: distro})
	if err != nil && ch.At == 0 { // o terminal nem abriu (o número 0 é um terminal válido)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp := map[string]any{"pane": ch.Pane, "name": ch.Name, "note": note}
	if err != nil {
		resp["warning"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// ponteUniqueName: "revisor-codex", "revisor-codex-2"... entre os abertos pela ponte.
func ponteUniqueName(base string) string {
	if base == "" || !ponteCmdNameRe.MatchString(base) || ponteCmd == nil {
		return ""
	}
	used := map[string]bool{}
	for _, ch := range ponteCmd.List(nil) {
		used[strings.ToLower(ch.Name)] = true
	}
	if !used[base] {
		return base
	}
	for i := 2; i < 100; i++ {
		n := fmt.Sprintf("%s-%d", base, i)
		if !used[n] {
			return n
		}
	}
	return ""
}

// ponteReviewPrompt: o prompt de revisão (só leitura, por instrução) ou de
// ajuda com conflitos. replyTo: o agente da ponte que recebe a resposta.
func ponteReviewPrompt(mode, cwd, file, replyTo string, conflicts []string, op string) (string, error) {
	file = strings.TrimSpace(file)
	replyTo = strings.TrimSpace(replyTo)
	if len(file) > 1024 || strings.ContainsAny(file, "\x00\r\n\"`$") || len(replyTo) > 120 || strings.ContainsAny(replyTo, "\x00\r\n\"") {
		return "", errors.New("pedido inválido")
	}
	var b strings.Builder
	switch mode {
	case "revisar":
		b.WriteString("Revisão pedida pelo usuário no Beth Studio. Pasta: " + cwd + "\n\n")
		if file != "" {
			b.WriteString("Revise as mudanças não commitadas do arquivo " + file + " (caminho a partir da raiz do repositório): rode `git diff -- \":/" + file + "\"` e `git diff --staged -- \":/" + file + "\"`.\n")
		} else {
			b.WriteString("Revise as mudanças não commitadas desta pasta: rode `git status`, `git diff` e `git diff --staged`, e leia os arquivos novos.\n")
		}
		b.WriteString("Esta é uma revisão SOMENTE LEITURA: não altere, crie nem apague arquivos, não rode formatadores, não faça commit, push nem stash.\n")
		b.WriteString("Aponte bugs, riscos e o que falta (testes, casos de borda), cada item com arquivo:linha e o porquê, do mais grave ao menos grave. Se estiver tudo certo, diga isso.\n")
	case "conflitos":
		what := "um merge/rebase"
		if op != "" {
			what = "um " + op
		}
		b.WriteString("O usuário pediu ajuda no Beth Studio para resolver os conflitos de " + what + " em andamento. Pasta: " + cwd + "\n\nArquivos em conflito:\n")
		for i, c := range conflicts {
			if i >= 200 {
				fmt.Fprintf(&b, "- ... e mais %d\n", len(conflicts)-i)
				break
			}
			b.WriteString("- " + c + "\n")
		}
		b.WriteString("\nLeia cada arquivo, entenda os dois lados (git log, git diff) e resolva os marcadores de conflito preservando o trabalho de ambos. Explique o que decidiu em cada arquivo. Não rode `git add`, `--continue`, commit nem push sem o usuário pedir.\n")
	default:
		return "", errors.New("modo inválido")
	}
	if replyTo != "" {
		b.WriteString("\nAo terminar, mande o resultado ao agente \"" + replyTo + "\" pela ponte do Beth Studio (ferramenta ponte_enviar, ou `ponte enviar` no terminal). Se a ponte não estiver disponível, deixe o resultado aqui no terminal.\n")
	}
	return b.String(), nil
}
