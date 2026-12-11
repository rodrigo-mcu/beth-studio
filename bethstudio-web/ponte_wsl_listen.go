//go:build windows

package main

// ponte_wsl_listen.go — a ponte de agentes também na placa do WSL
// ("vEthernet (WSL)"), para o servidor MCP Linux (ponte_linux_shim.go) dos
// agentes do WSL falar com o Studio sem rodar um .exe do Windows pelo interop.
//
//   - escuta só no IP do Windows na rede do WSL (172.x, muda a cada boot: é
//     conferido a cada 30 s e a porta é reaberta no IP novo);
//   - só os caminhos que um agente usa (register, agents, send, wait, ack,
//     notify, bye) e só com o token do Studio; nada de configuração;
//   - grava <dados>\ponte-wsl.json com o endereço e o token (a pasta de dados
//     só é legível pelo usuário);
//   - o firewall do Windows precisa de uma regra de entrada para a porta na
//     placa do WSL (ponteWSLFirewallScript; o Studio pede com UAC).

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ponteWSLPort     = 47920
	ponteWSLFileName = "ponte-wsl.json"
	ponteWSLRuleName = "Beth Studio - ponte de agentes do WSL"
)

// ponteWSLPaths: o que um agente usa; o resto da ponte (ligar, configurar) fica só no PC.
var ponteWSLPaths = map[string]bool{
	"/api/ponte/register": true, "/api/ponte/agents": true, "/api/ponte/send": true, "/api/ponte/wait": true,
	"/api/ponte/ack": true, "/api/ponte/notify": true, "/api/ponte/bye": true,
	// ponte v2: o estado das mensagens do agente e o diagnóstico (só leitura)
	"/api/ponte/estado": true, "/api/ponte/diagnostico": true,
	// abrir e comandar agentes (o Studio recusa com a opção desligada)
	"/api/ponte/cmd": true,
}

type ponteWSLState struct {
	mu   sync.Mutex
	want bool // a tela de Configurações pediu a porta (teste antes de ligar)
	ip   string
	srv  *http.Server
	err  string
	url  string
	file string
}

var ponteWSL = &ponteWSLState{}

// wslHostIP: o IPv4 do Windows na placa virtual do WSL ("" se não houver).
func wslHostIP() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || !strings.Contains(strings.ToLower(i.Name), "(wsl") {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				return n.IP.String()
			}
		}
	}
	return ""
}

func (s *server) ponteWSLHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ponteWSLPaths[r.URL.Path] || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		tok := r.Header.Get(tokenHeader)
		if tok == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			http.Error(w, "token", http.StatusUnauthorized)
			return
		}
		if !settings.ponte().Enabled {
			http.Error(w, "ponte desligada", http.StatusServiceUnavailable)
			return
		}
		// marcado: o diagnóstico vindo do WSL nunca confere registros (wsl.exe)
		s.servePonte(w, r.WithContext(context.WithValue(r.Context(), ponteFromWSLKey{}, true)), "")
	})
}

var ponteWSLSrv *server

// ponteWSLServer: o servidor do Studio (para reabrir a porta na hora).
func ponteWSLServer() (*server, bool) { return ponteWSLSrv, ponteWSLSrv != nil }

// runPonteWSL: mantém a porta no IP atual da placa do WSL enquanto a ponte estiver ligada.
func (s *server) runPonteWSL(ctx context.Context) {
	ponteWSL.mu.Lock()
	ponteWSL.file = filepath.Join(dataDir(), ponteWSLFileName)
	ponteWSLSrv = s
	ponteWSL.mu.Unlock()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		s.ponteWSLTick()
		select {
		case <-ctx.Done():
			ponteWSL.stop()
			return
		case <-t.C:
		}
	}
}

func (s *server) ponteWSLTick() {
	ip := ""
	ponteWSL.mu.Lock()
	want := ponteWSL.want
	ponteWSL.mu.Unlock()
	// só abre a porta com a ponte ligada e a opção do WSL pelo Linux ligada (ou em teste)
	if p := settings.ponte(); p.Enabled && (p.WSLLinux || want) {
		ip = wslHostIP()
	}
	ponteWSL.mu.Lock()
	same := ip == ponteWSL.ip && (ip == "" || ponteWSL.srv != nil)
	ponteWSL.mu.Unlock()
	if same {
		return
	}
	ponteWSL.stop()
	if ip == "" {
		return
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(ponteWSLPort))
	ln, err := net.Listen("tcp4", addr)
	ponteWSL.mu.Lock()
	defer ponteWSL.mu.Unlock()
	ponteWSL.ip = ip
	if err != nil {
		ponteWSL.err = fmt.Sprintf("não consegui abrir a porta %d na placa do WSL: %v", ponteWSLPort, err)
		log.Printf("ponte wsl: %s", ponteWSL.err)
		return
	}
	srv := &http.Server{Handler: s.ponteWSLHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("ponte wsl: %v", err)
		}
	}()
	ponteWSL.srv, ponteWSL.err = srv, ""
	ponteWSL.url = "http://" + addr
	b, _ := json.Marshal(ponteDiscovery{URL: ponteWSL.url, Token: s.token, PID: os.Getpid()})
	tmp := ponteWSL.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, ponteWSL.file)
	}
	log.Printf("ponte wsl: escutando em %s", ponteWSL.url)
}

func (p *ponteWSLState) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.srv != nil {
		_ = p.srv.Close()
		p.srv = nil
	}
	p.ip, p.url = "", ""
	if p.file != "" {
		if b, err := os.ReadFile(p.file); err == nil {
			var d ponteDiscovery
			if json.Unmarshal(b, &d) == nil && d.PID == os.Getpid() {
				_ = os.Remove(p.file)
			}
		}
	}
}

// ponteWSLStatus: para a tela de Configurações.
func ponteWSLStatus() (url, errMsg string) {
	ponteWSL.mu.Lock()
	defer ponteWSL.mu.Unlock()
	return ponteWSL.url, ponteWSL.err
}

// ponteWSLFirewallScript: a regra de entrada (roda elevado, pelo UAC). Só a
// porta da ponte, só vinda da rede do WSL (172.16.0.0/12), em qualquer perfil
// (a placa do WSL costuma ser "Pública").
func ponteWSLFirewallScript() string {
	return "$ErrorActionPreference='Stop'\n" +
		"try {\n" +
		"  Get-NetFirewallRule -DisplayName " + psQuote(ponteWSLRuleName) + " -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n" +
		"  New-NetFirewallRule -DisplayName " + psQuote(ponteWSLRuleName) + " -Direction Inbound -Action Allow -Protocol TCP" +
		" -LocalPort " + strconv.Itoa(ponteWSLPort) + " -RemoteAddress 172.16.0.0/12 -Profile Any | Out-Null\n" +
		"  exit 0\n" +
		"} catch { exit 3 }\n"
}

// ponteWSLAction: firewall (UAC), check (o Linux alcança a porta?), on/off
// (liga ou desliga e registra de novo a ponte no Claude do WSL).
func ponteWSLAction(ctx context.Context, action, distro string) (bool, string) {
	if action != "off" {
		ponteWSL.mu.Lock()
		ponteWSL.want = true
		ponteWSL.mu.Unlock()
		if srv, ok := ponteWSLServer(); ok {
			srv.ponteWSLTick()
		}
	} else {
		ponteWSL.mu.Lock()
		ponteWSL.want = false
		ponteWSL.mu.Unlock()
	}
	switch action {
	case "firewall":
		code, err := perfElevate(ctx, ponteWSLFirewallScript())
		switch {
		case err != nil:
			return false, "Não consegui pedir a permissão de administrador."
		case code == defenderCancelled:
			return false, "Você recusou a permissão de administrador. Nada foi alterado."
		case code != 0:
			return false, "O Windows não aceitou a regra do firewall."
		}
		lifeLog("ponte wsl: regra do firewall criada (porta " + strconv.Itoa(ponteWSLPort) + ", só a rede do WSL)")
		return true, "Regra criada: o WSL pode chegar à ponte do Studio."
	case "check":
		return ponteWSLReachable(ctx, distro)
	case "on", "off":
		on := action == "on"
		if on {
			if ponteLinuxPath() == "" {
				return false, "Falta o bethstudio-ponte-linux-amd64 ao lado do Studio (reinstale)."
			}
			if ok, msg := ponteWSLReachable(ctx, distro); !ok {
				return false, msg
			}
		}
		p := settings.ponte()
		p.WSLLinux = on
		if err := settings.setPonte(p); err != nil {
			return false, err.Error()
		}
		if safeDistroName(distro) {
			if ok, out, err := ponteSetup(ctx, "wsl", distro, "add"); !ok {
				msg := out
				if err != nil {
					msg = err.Error()
				}
				return false, "Ligado, mas não consegui registrar a ponte no Claude do WSL: " + msg
			}
		}
		if on {
			return true, "Pronto: os agentes do WSL que abrirem daqui em diante usam a ponte pelo Linux."
		}
		return true, "Voltou ao modo antigo (o .exe do Windows pelo interop)."
	}
	return false, "ação inválida"
}

// ponteWSLReachable: de dentro da distro, abre uma conexão TCP na porta da ponte.
func ponteWSLReachable(ctx context.Context, distro string) (bool, string) {
	if !safeDistroName(distro) {
		return false, "distro do WSL inválida"
	}
	ponteWSL.mu.Lock()
	ip, errMsg := ponteWSL.ip, ponteWSL.err
	listening := ponteWSL.srv != nil
	ponteWSL.mu.Unlock()
	if !listening {
		if errMsg != "" {
			return false, errMsg
		}
		return false, "O Studio ainda não abriu a porta na placa do WSL (a ponte está ligada?)."
	}
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	script := "timeout 4 bash -c '</dev/tcp/" + ip + "/" + strconv.Itoa(ponteWSLPort) + "' && echo ok"
	out, _ := ponteRun(c, "wsl.exe", "-d", distro, "--exec", "bash", "-c", script)
	if strings.Contains(out, "ok") {
		return true, "O WSL alcança a ponte em " + ip + ":" + strconv.Itoa(ponteWSLPort) + "."
	}
	return false, "O WSL não alcança a porta " + strconv.Itoa(ponteWSLPort) + " do Windows: crie a regra do firewall (e, se usa o simplewall, libere o bethstudio-web.exe para entrada)."
}

// ponteRunningDistros: as distros já ligadas (a conferência do registro ao
// abrir nunca liga uma parada).
func ponteRunningDistros() []string { return apRunningDistros() }
