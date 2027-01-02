package main

// ponte_v2_shared.go — partes da ponte v2 que vão nos dois programas: no
// Studio/bethstudio-tool.exe e no programa Linux do WSL (ponte_linux_shim.go).
// Desenho: docs/superpowers/specs/2026-12-03-ponte-v2-design.md.
//
// Só pode usar o que existe nos dois builds (ponte_mcp.go, ponte_cli.go,
// ponte_hook.go e este arquivo).

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ponteTrackView: o estado de uma mensagem para o remetente (/estado). Vai nos
// dois programas (o Studio responde, o servidor MCP e o CLI mostram).
type ponteTrackView struct {
	ID    int64  `json:"id"`
	To    string `json:"to"`
	At    int64  `json:"at"`
	State string `json:"state"`
	Late  bool   `json:"late,omitempty"`
	// ReadAt: quando o destino leu (só no estado "lida").
	ReadAt int64 `json:"read_at,omitempty"`
	// ReplyAt: a primeira mensagem do destino ao remetente depois desta
	// (0 = ainda não respondeu).
	ReplyAt int64 `json:"reply_at,omitempty"`
	// Dest: o terminal do destino agora, quando a mensagem foi entregue ou lida
	// e ainda não teve resposta (nil = o Studio não sabe).
	Dest *ponteDestView `json:"dest,omitempty"`
	// Paused: o usuário pausou a entrega ao destino (ponte_tela.go).
	Paused bool `json:"paused,omitempty"`
}

// ---------------------------------------------------------------------------
// data e idade de uma mensagem
// ---------------------------------------------------------------------------
//
// Uma mensagem pode ser lida horas ou dias depois de mandada (a caixa guarda 7
// dias, e um agente parado só lê quando volta). A moldura dizia só a hora, e o
// pedido de anteontem parecia de agora.

const (
	ponteRecent   = time.Hour     // até aqui, só a hora
	ponteOldAfter = 6 * time.Hour // daqui em diante, o aviso para conferir com o usuário
)

// ponteAge: "há 40 min", "há 3 horas", "há 2 dias".
func ponteAge(d time.Duration) string {
	n, one, many := int(d/(24*time.Hour)), "dia", "dias"
	if d < 48*time.Hour {
		n, one, many = int(d/time.Hour), "hora", "horas"
	}
	if d < time.Hour {
		return fmt.Sprintf("há %d min", int(d/time.Minute))
	}
	if n == 1 {
		return "há 1 " + one
	}
	return fmt.Sprintf("há %d %s", n, many)
}

// ponteWhen: "às 15:04:05" ou, passada uma hora, "de 26/12 às 14:03, há 2 dias".
func ponteWhen(ms int64, now time.Time) string {
	t := time.UnixMilli(ms)
	d := now.Sub(t)
	if d < ponteRecent {
		return "às " + t.Format("15:04:05")
	}
	return "de " + t.Format("02/01") + " às " + t.Format("15:04") + ", " + ponteAge(d)
}

// ponteStaleText: o aviso de uma mensagem antiga ("" = não é).
func ponteStaleText(ms int64, now time.Time) string {
	if now.Sub(time.UnixMilli(ms)) < ponteOldAfter {
		return ""
	}
	return "; pode estar desatualizada: confira com o usuário antes de agir"
}

// ponteOldPrefix: a data no próprio texto, para um cliente antigo, que escreve
// só a hora na moldura ("" = recente, ou um aviso da ponte).
func ponteOldPrefix(m ponteMsg, now time.Time) string {
	if m.Kind != "" || now.Sub(time.UnixMilli(m.At)) < ponteRecent {
		return ""
	}
	return "[Mensagem " + ponteWhen(m.At, now) + ponteStaleText(m.At, now) + "]\n"
}

// ponteDestView: o que o Studio sabe do terminal de um agente (a mesma fase da
// aba Início, da fila de mensagens e da hibernação).
type ponteDestView struct {
	// State: esperando (pergunta ou permissão aberta) | pronto (no prompt, à
	// espera do usuário) | trabalhando | hibernado | saiu (o agente fechou;
	// o terminal ficou) | fechado (o terminal não existe mais)
	State string `json:"state"`
	Since int64  `json:"since,omitempty"` // unix ms (0 = não sabe desde quando)
	Pane  int    `json:"pane,omitempty"`
}

// ponteLinuxBinName: o programa Linux da ponte instalado no WSL, em
// ~/.local/bin (caminho fixo, no disco do Linux).
const ponteLinuxBinName = "bethstudio-ponte"

// ponteCmdIsOurs: o comando de um registro (MCP ou hook) é nosso: o
// bethstudio-tool.exe do Windows ou o programa Linux da ponte.
// ponteMacSide: o lado dos agentes do próprio Mac (ponte_mac.go).
const ponteMacSide = "mac"

func ponteCmdIsOurs(cmd string) bool {
	l := strings.ToLower(strings.ReplaceAll(cmd, `\`, "/"))
	if strings.Contains(l, "bethstudio-tool") {
		return true
	}
	// /home/u/.local/bin/bethstudio-ponte (e o antigo bethstudio-ponte-linux-amd64)
	return strings.Contains(l, "/"+ponteLinuxBinName)
}

// ---------------------------------------------------------------------------
// descoberta do Studio a partir do WSL (o programa Linux; testável no Windows)
// ---------------------------------------------------------------------------

// ponteParseRouteGateway: o gateway da rota padrão no /proc/net/route (no WSL2
// com NAT é o IP do Windows na placa do WSL). "" se não achar.
func ponteParseRouteGateway(route string) string {
	for i, line := range strings.Split(route, "\n") {
		if i == 0 {
			continue // cabeçalho
		}
		f := strings.Fields(line)
		if len(f) < 4 || f[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 || (b[0] == 0 && b[1] == 0 && b[2] == 0 && b[3] == 0) {
			continue
		}
		// little-endian
		return net.IPv4(b[3], b[2], b[1], b[0]).String()
	}
	return ""
}

// ponteParseConf: o arquivo ~/.config/bethstudio/ponte.conf (linhas chave=valor).
func ponteParseConf(b []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}

// ponteURLPort: a porta de um http://host:porta ("" se não tiver).
func ponteURLPort(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Port()
}

// ponteDiscCandidates: os endereços a tentar, na ordem, sem repetir: o do
// ponte-wsl.json; o gateway da rota padrão na porta dele; o 127.0.0.1 do
// ponte.json (WSL com rede espelhada).
func ponteDiscCandidates(wslURL, gateway, localURL string) []string {
	var out []string
	add := func(u string) {
		if u == "" {
			return
		}
		for _, o := range out {
			if o == u {
				return
			}
		}
		out = append(out, u)
	}
	add(wslURL)
	if gateway != "" {
		port := ponteURLPort(wslURL)
		if port == "" {
			port = strconv.Itoa(47920)
		}
		add("http://" + net.JoinHostPort(gateway, port))
	}
	add(localURL)
	return out
}

// ponteFirstReachable: o primeiro endereço que aceita conexão TCP ("" = nenhum).
func ponteFirstReachable(cands []string, timeout time.Duration) string {
	for _, c := range cands {
		p, err := url.Parse(c)
		if err != nil || p.Host == "" {
			continue
		}
		conn, err := net.DialTimeout("tcp", p.Host, timeout)
		if err == nil {
			_ = conn.Close()
			return c
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// diagnóstico (/api/ponte/diagnostico e `ponte diagnostico`)
// ---------------------------------------------------------------------------

// ponteDiagItem: um agente que o Studio vê rodando num terminal, e se ele
// está na ponte. Code: ok | old_version | ponte_off | reg_broken |
// reg_missing | reg_old | hub_unreachable | mcp_not_connected.
type ponteDiagItem struct {
	Pane   int    `json:"pane"`
	Side   string `json:"side"`
	Distro string `json:"distro,omitempty"`
	Tool   string `json:"tool"`
	Cwd    string `json:"cwd,omitempty"`
	PID    int    `json:"pid,omitempty"`
	Name   string `json:"name,omitempty"` // o nome na ponte (conectado)
	OK     bool   `json:"ok"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
	// Fix: o que o botão faz: setup (registrar de novo) | firewall | "" (sem botão)
	Fix string `json:"fix,omitempty"`
}

// ponteDiagView: a resposta de /api/ponte/diagnostico.
type ponteDiagView struct {
	Enabled   bool            `json:"enabled"`
	Total     int             `json:"total"`
	Connected int             `json:"connected"`
	Summary   string          `json:"summary"`
	Items     []ponteDiagItem `json:"items"`
	// Notes: problemas que não são de um agente só (registro estragado de um
	// lado, porta do WSL fechada...)
	Notes   []string `json:"notes,omitempty"`
	Checked int64    `json:"checked,omitempty"` // quando os registros foram conferidos (unix ms)
}

// ponteDiagSummary: "Ponte: 34 de 38 agentes conectados".
func ponteDiagSummary(connected, total int, enabled bool) string {
	if !enabled {
		return "Ponte: desligada"
	}
	if total == 0 {
		return "Ponte: nenhum agente rodando nos terminais"
	}
	if total == 1 {
		if connected == 1 {
			return "Ponte: 1 de 1 agente conectado"
		}
		return "Ponte: 0 de 1 agente conectado"
	}
	return fmt.Sprintf("Ponte: %d de %d agentes conectados", connected, total)
}

// ponteDiagText: o diagnóstico do Studio em texto (CLI).
func ponteDiagText(d ponteDiagView) string {
	var b strings.Builder
	b.WriteString(d.Summary + "\n")
	for _, n := range d.Notes {
		b.WriteString("! " + n + "\n")
	}
	for _, it := range d.Items {
		if it.OK && it.Code == "ok" {
			continue
		}
		where := it.Side
		if it.Distro != "" {
			where += " " + it.Distro
		}
		mark := "✗"
		if it.OK {
			mark = "!"
		}
		label := it.Tool
		if it.Name != "" {
			label += " " + it.Name
		}
		folder := ponteFolderBase(it.Cwd)
		if folder != "" {
			folder = ", pasta " + folder
		}
		fmt.Fprintf(&b, "%s %s (%s%s): %s\n", mark, label, where, folder, it.Reason)
	}
	return strings.TrimRight(b.String(), "\n")
}

// ponteDiagLine: uma linha do diagnóstico local (o lado de quem roda o CLI).
type ponteDiagLine struct {
	OK   bool
	Text string
}

// ponteCLIDiag: `ponte diagnostico`. 0 tudo bem, 1 há problema, 3 Studio fechado.
func ponteCLIDiag(c *ponteClient, out io.Writer) int {
	bad := 0
	fmt.Fprintf(out, "Ponte de agentes do Beth Studio — diagnóstico\nPrograma: %s (protocolo %d), lado %s\n", ponteBinDesc(), ponteProtoVersion, c.side)
	for _, l := range ponteLocalDiag(c) {
		mark := "ok"
		if !l.OK {
			mark = "PROBLEMA"
			bad++
		}
		fmt.Fprintf(out, "[%s] %s\n", mark, l.Text)
	}
	if err := c.loadDisc(); err != nil {
		fmt.Fprintf(out, "[PROBLEMA] Studio: %s\n", err.Error())
		return 3
	}
	c.mu.Lock()
	host := c.disc.URL
	c.mu.Unlock()
	if p, err := url.Parse(host); err == nil {
		host = p.Host
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var d ponteDiagView
	if err := c.call(ctx, "/diagnostico", map[string]any{}, &d); err != nil {
		fmt.Fprintf(out, "[PROBLEMA] Studio em %s não respondeu: %s\n", host, err.Error())
		return 3
	}
	fmt.Fprintf(out, "[ok] Studio respondeu em %s (token conferido)\n\n", host)
	fmt.Fprintln(out, ponteDiagText(d))
	if !d.Enabled || d.Connected < d.Total || len(d.Notes) > 0 {
		bad++
	}
	if bad > 0 {
		return 1
	}
	return 0
}

// claudeOwnSessionDirs: o registro de sessões do Claude que abriu este programa (o perfil
// em CLAUDE_CONFIG_DIR, se há um) e o do perfil padrão.
func claudeOwnSessionDirs(home string) []string {
	def := filepath.Join(home, ".claude", "sessions")
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); filepath.IsAbs(d) && filepath.Join(d, "sessions") != def {
		return []string{filepath.Join(d, "sessions"), def}
	}
	return []string{def}
}

// ---------------------------------------------------------------- conversa do celular (ponte_conversa.go)

const (
	ponteConversaEnv  = "BETHSTUDIO_PONTE_CONVERSA" // o mesmo de iachat.PonteEnv
	ponteConversaName = "Conversa do celular"
	ponteConversaTool = "celular"

	ponteConversaText = `
- Você é uma conversa da pessoa pelo celular, com o nome "` + ponteConversaName + `", e não um agente de terminal. Os outros só respondem a você enquanto esta conversa estiver aberta.`
)

var ponteConversaRe = regexp.MustCompile(`^ia-[0-9a-f]{16}$`)

func ponteIsConversa(id string) bool { return strings.HasPrefix(id, "ia-") }

func ponteConversaID(s string) string {
	if ponteConversaRe.MatchString(s) {
		return s
	}
	return ""
}

// ponteConversaTools: as da ponte, sem trocar de nome.
func ponteConversaTools() (out []map[string]any) {
	for _, t := range ponteTools {
		if t["name"] != "ponte_renomear" {
			out = append(out, t)
		}
	}
	return out
}

func ponteConversaMay(name string) bool {
	for _, t := range ponteConversaTools() {
		if t["name"] == name {
			return true
		}
	}
	return false
}
