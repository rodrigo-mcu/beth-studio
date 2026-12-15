package main

// ponte_rede_api.go — Configurações › Ponte de agentes › Ponte entre PCs
// (/api/ponte/rede...). Só no Studio deste computador (servePonte recusa o
// remoto e o celular). Desenho: docs/superpowers/specs/2026-12-15-ponte-entre-pcs-design.md.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ponteRedeCfgFromSettings: o que o laço da ponte entre PCs aplica.
func ponteRedeCfgFromSettings() redeCfg {
	p := settings.ponte()
	return redeCfg{On: p.Enabled && p.Rede, Port: p.RedePort, Name: p.RedeNome}
}

// ponteRedeFirewallScript: as regras de entrada (elevado, pelo UAC): só a
// sub-rede local, a porta TCP escolhida e o UDP da descoberta, só para o
// programa do Studio.
func ponteRedeFirewallScript(exe string, port int) string {
	name := "Beth Studio - ponte entre PCs"
	common := " -Direction Inbound -Action Allow -RemoteAddress LocalSubnet -Profile Any -Program " + psQuote(exe)
	return "$ErrorActionPreference='Stop'\n" +
		"try {\n" +
		"  Get-NetFirewallRule -DisplayName " + psQuote(name+" (TCP)") + " -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n" +
		"  Get-NetFirewallRule -DisplayName " + psQuote(name+" (UDP)") + " -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n" +
		"  New-NetFirewallRule -DisplayName " + psQuote(name+" (TCP)") + common + " -Protocol TCP -LocalPort " + strconv.Itoa(port) + " | Out-Null\n" +
		"  New-NetFirewallRule -DisplayName " + psQuote(name+" (UDP)") + common + " -Protocol UDP -LocalPort " + strconv.Itoa(ponteRedeUDPPort) + " | Out-Null\n" +
		"  exit 0\n" +
		"} catch { exit 3 }\n"
}

func (s *server) servePonteRede(w http.ResponseWriter, r *http.Request, sub string) {
	rd := ponteRedeSvc
	if rd == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "a ponte entre PCs não está disponível neste Studio"})
		return
	}
	if sub == "" || sub == "/" {
		writeJSON(w, http.StatusOK, rd.view())
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if s.hub != nil && s.hub.readOnly {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "modo somente leitura"})
		return
	}
	var body struct {
		On    *bool  `json:"on"`
		Port  int    `json:"port"`
		Name  string `json:"name"`
		Addr  string `json:"addr"`
		Code  string `json:"code"`
		Peer  string `json:"peer"`
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
		return
	}
	fail := func(err error) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	// aplica na hora (sem esperar a volta do laço)
	applyNow := func() {
		rd.apply(ponteRedeCfgFromSettings())
		rd.refreshAllowed()
	}
	switch sub {
	case "/ligar":
		cur := settings.ponte()
		if body.On != nil {
			cur.Rede = *body.On
		}
		if body.Port != 0 {
			if body.Port < 1024 || body.Port > 65535 {
				fail(errString("porta inválida (use de 1024 a 65535)"))
				return
			}
			cur.RedePort = body.Port
		}
		if n := redeCleanName(body.Name, 60); n != "" {
			cur.RedeNome = n
		}
		if err := settings.setPonte(cur); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		eventsLog.note("studio", "PONTE-REDE opcao ligada=%v porta=%d", cur.Rede, cur.RedePort)
		applyNow()
		writeJSON(w, http.StatusOK, rd.view())
	case "/codigo":
		code, exp, err := rd.newOffer()
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": redeShowCode(code), "exp": exp.UnixMilli()})
	case "/procurar":
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		found, err := rd.discover(ctx, 1500*time.Millisecond)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"found": found})
	case "/parear":
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		p, err := rd.pair(ctx, body.Addr, body.Code)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"peer": p.ID, "name": p.Name, "code": redeShowCode(p.Code), "exp": p.CodeExp})
	case "/confirmar":
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		if err := rd.confirm(ctx, body.Peer, body.Code); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, rd.view())
	case "/desfazer":
		if err := rd.unpair(body.Peer); err != nil {
			fail(err)
			return
		}
		writeJSON(w, http.StatusOK, rd.view())
	case "/permitir":
		on := body.On != nil && *body.On
		if err := rd.setAllow(body.Peer, body.Kind, body.Value, on); err != nil {
			fail(err)
			return
		}
		rd.refreshAllowed()
		writeJSON(w, http.StatusOK, rd.view())
	case "/firewall":
		if runtime.GOOS != "windows" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "No Mac não há regra para criar: na primeira vez, o macOS pergunta se o Beth Studio pode encontrar dispositivos na rede local; responda Permitir (Ajustes do Sistema › Privacidade e Segurança › Rede Local). Com o firewall do macOS ligado, aceite também as conexões de entrada."})
			return
		}
		exe, err := os.Executable()
		if err != nil {
			fail(err)
			return
		}
		_, port := rd.listening()
		if port == 0 {
			port = ponteRedeCfgFromSettings().Port
			if port == 0 {
				port = ponteRedePortDefault
			}
		}
		code, err := perfElevate(r.Context(), ponteRedeFirewallScript(exe, port))
		switch {
		case err != nil:
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "Não consegui pedir a permissão de administrador."})
		case code == defenderCancelled:
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "Você recusou a permissão de administrador. Nada foi alterado."})
		case code != 0:
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "O Windows não aceitou a regra do firewall."})
		default:
			lifeLog("ponte entre PCs: regra do firewall criada (porta " + strconv.Itoa(port) + ", só a rede local)")
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Regra criada: os outros PCs da rede local alcançam a ponte deste Studio."})
		}
	default:
		http.NotFound(w, r)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// ponteRedeTerms: os terminais deste Studio (número e nome), para a tela.
func ponteRedeTerms() []redeTerm {
	live := settings.liveCopy()
	labels := settings.paneLabels()
	out := make([]redeTerm, 0, len(live))
	for id, m := range live {
		n := labels[id]
		if n == "" {
			n = strings.TrimSpace(m.title)
		}
		if n == "" {
			n = "Terminal " + strconv.Itoa(id)
		}
		out = append(out, redeTerm{Pane: id, Name: n})
	}
	return out
}

// paneLabels: o nome que o usuário deu a cada terminal (host atual).
func (st *settingsStore) paneLabels() map[int]string {
	host := st.hostID()
	st.mu.Lock()
	defer st.mu.Unlock()
	out := map[int]string{}
	for k, n := range st.paneNamesViewLocked(host) {
		if id, err := strconv.Atoi(k); err == nil {
			out[id] = n
		}
	}
	return out
}

// ponteRedePaneOf: o terminal de um agente daqui (a sessão do Claude pelos
// registros do gancho de sessão; senão o processo do agente no terminal).
func ponteRedePaneOf(a ponteAgent) (int, string) {
	pane := 0
	sid := a.Session
	if sid == "" && strings.HasPrefix(a.ID, "cc-") {
		sid = strings.TrimPrefix(a.ID, "cc-")
		if i := strings.IndexByte(sid, '~'); i > 0 {
			sid = sid[:i]
		}
	}
	if sid != "" {
		var best agentRecord
		found := false
		for _, rec := range agentRecordsFor(agentSessionsDir(), settings.hostID()) {
			if rec.SessionID != sid || rec.Pane <= 0 {
				continue
			}
			if !found || (rec.Ended == 0 && best.Ended != 0) || ((rec.Ended == 0) == (best.Ended == 0) && rec.At > best.At) {
				best, found = rec, true
			}
		}
		if found {
			pane = best.Pane
		}
	}
	if pane == 0 && (a.claudePID > 0 || a.ppid > 0) {
		for _, t := range ponteTermsNow() {
			if t.Pane > 0 && (t.PID == a.claudePID || t.PID == a.ppid) {
				pane = t.Pane
				break
			}
		}
	}
	if pane == 0 {
		return 0, ""
	}
	name := settings.paneLabels()[pane]
	if name == "" {
		if m, ok := settings.liveCopy()[pane]; ok {
			name = strings.TrimSpace(m.title)
		}
	}
	return pane, name
}
