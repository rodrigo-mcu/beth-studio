package main

// phone_ssh.go — os servidores SSH salvos neste PC, para o app do celular mostrar a lista pronta:
//
//	GET  /api/phone/ssh/servidores  a lista (sessão do celular, só leitura)
//	GET  /api/phone/ssh             {ligado, servidores}   Configurações > Celular, só no PC
//	POST /api/phone/ssh             {ligado}               idem
//
// O celular continua sem SSH neste PC: não abre, não edita, não testa e não navega arquivos (phone_gate.go só
// serve rotas listadas; phoneOpAllowed não tem spawn_tool). Esta lista é a única exceção. Ela é montada campo a
// campo: SSHSavedHost nunca é serializado para o celular, e o cofre de senhas nem é aberto. Campo novo lá faz
// TestPhoneSSHEveryFieldIsDecided falhar até alguém decidir. Contrato: docs/phone-ssh-api.md.

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"
)

const (
	phoneSSHConfigRoute = "/api/phone/ssh"
	phoneSSHListRoute   = "/api/phone/ssh/servidores"
	phoneSSHVersion     = 1
)

// phoneSSHKey: uma chave do servidor que a pessoa já aceitou neste PC.
type phoneSSHKey struct {
	Type   string `json:"tipo"`
	SHA256 string `json:"sha256"` // "SHA256:…", como o OpenSSH mostra
}

// phoneSSHServer: tudo o que sai deste PC sobre um servidor.
type phoneSSHServer struct {
	Name  string        `json:"nome"`
	Host  string        `json:"endereco"`
	Port  int           `json:"porta"`
	User  string        `json:"usuario"` // "" = o app pergunta
	Group string        `json:"grupo,omitempty"`
	Color string        `json:"cor,omitempty"` // #rrggbb
	Keys  []phoneSSHKey `json:"impressoes,omitempty"`
	// Unsupported: depende de algo que o app não faz (salto, interface de rede deste PC). Sem dizer o quê.
	Unsupported bool `json:"nao_suportado,omitempty"`
}

type phoneSSHList struct {
	Version int              `json:"versao"`
	Servers []phoneSSHServer `json:"servidores"`
}

func (st *settingsStore) phoneSSHOn() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.s.PhoneSSHOff
}

func (st *settingsStore) setPhoneSSH(on bool) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	old := st.s.PhoneSSHOff
	st.s.PhoneSSHOff = !on
	err := st.saveLocked()
	if err != nil {
		st.s.PhoneSSHOff = old
	}
	return err
}

// servePhoneSSHList: o lado do celular; a sessão já foi conferida (servePhonePublic, que também põe no-store).
func servePhoneSSHList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if !settings.phoneSSHOn() {
		writeJSON(w, http.StatusForbidden, map[string]string{"codigo": "desligado",
			"error": "A lista de servidores SSH está desligada no PC (Configurações > Celular)."})
		return
	}
	list, err := phoneSSHServers()
	if err != nil { // o erro cita arquivo e conteúdo: fica no PC
		writeJSON(w, http.StatusInternalServerError, map[string]string{"codigo": "leitura", "error": "O PC não conseguiu ler os servidores salvos."})
		return
	}
	writeJSON(w, http.StatusOK, phoneSSHList{Version: phoneSSHVersion, Servers: list})
}

// servePhoneSSHConfig: a chave em Configurações > Celular.
func servePhoneSSHConfig(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "só no computador"})
		return
	}
	if r.Method != http.MethodGet {
		var req struct {
			On *bool `json:"ligado"`
		}
		if !sshDecodePOST(w, r, &req) {
			return
		}
		if req.On == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pedido inválido"})
			return
		}
		if err := settings.setPhoneSSH(*req.On); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		remoteLog("celular: lista de servidores SSH %s no PC", map[bool]string{true: "ligada", false: "desligada"}[*req.On])
	}
	list, err := phoneSSHServers()
	v := map[string]any{"ligado": settings.phoneSSHOn(), "servidores": len(list)}
	if err != nil {
		v["erro"] = "Não foi possível ler os servidores salvos."
	}
	writeJSON(w, http.StatusOK, v)
}

// phoneSSHServers monta a lista, por grupo e nome.
func phoneSSHServers() ([]phoneSSHServer, error) {
	hosts, err := sshHostsNoVault()
	if err != nil {
		return nil, err
	}
	known, _ := sshKnownAll() // sem ela a lista sai igual, só sem as impressões
	jumps := sshJumpTargets()
	out := []phoneSSHServer{}
	for _, h := range hosts {
		if s, ok := phoneSSHServerOf(h, known, jumps); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// phoneSSHServerOf: um servidor como o celular o vê. ok=false: não há endereço que sirva.
func phoneSSHServerOf(h SSHSavedHost, known map[string][]ssh.PublicKey, jumps map[string]bool) (phoneSSHServer, bool) {
	a, ok := phoneSSHAddress(h.Host)
	if !ok || h.Port < 0 || h.Port > 65535 {
		return phoneSSHServer{}, false
	}
	s := phoneSSHServer{Host: a.host, Port: h.Port, User: phoneSSHUser(h.User), Unsupported: a.zone}
	if s.Port == 0 {
		s.Port = a.port
	}
	if s.Port == 0 {
		s.Port = 22
	}
	if s.User == "" {
		s.User = phoneSSHUser(a.user)
	}
	if s.Name = phoneSSHText(h.Name, h.KeyPath); s.Name == "" {
		s.Name = s.Host
	}
	s.Group = phoneSSHText(h.Group, h.KeyPath)
	if sshColorRe.MatchString(h.Color) {
		s.Color = h.Color
	}
	h.Port = s.Port // a chave foi salva com o endereço que o PC usa
	for _, k := range known[sshKnownName(h)] {
		s.Keys = append(s.Keys, phoneSSHKey{Type: k.Type(), SHA256: ssh.FingerprintSHA256(k)})
	}
	if jumps[sshJumpKey(s.Host, s.Port, s.User)] {
		s.Unsupported = true
	}
	return s, true
}

type phoneSSHAddr struct {
	host, user string
	port       int  // 0 = não veio no endereço
	zone       bool // IPv6 preso a uma interface de rede deste PC (fe80::1%eth0)
}

var phoneSSHNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,252}$`)

// phoneSSHAddress separa o que alguém pode ter posto no endereço: "ssh://usuario:senha@host:porta". A tela não
// deixa salvar assim, mas o arquivo pode ter sido editado. A senha é descartada; o que não der para separar com
// certeza não vai ("host:algo", resto com barra).
func phoneSSHAddress(raw string) (a phoneSSHAddr, ok bool) {
	s := strings.TrimSpace(raw)
	if i := strings.Index(s, "://"); i >= 0 {
		s = strings.TrimSuffix(s[i+3:], "/")
	}
	if strings.ContainsAny(s, `/\`) {
		return a, false
	}
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		a.user, s = s[:i], s[i+1:]
	}
	if a.setHost(s) {
		return a, true
	}
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return a, false
	}
	a.port, err = strconv.Atoi(port)
	return a, err == nil && a.port > 0 && a.port < 65536 && a.setHost(host)
}

func (a *phoneSSHAddr) setHost(s string) bool {
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		a.host, a.zone = ip.WithZone("").String(), ip.Zone() != ""
		return true
	}
	a.host = s
	return phoneSSHNameRe.MatchString(s)
}

// phoneSSHUser: "usuario:senha" vira "usuario". O que parece chave ou token não vai, e o app pergunta.
func phoneSSHUser(s string) string {
	s, _, _ = strings.Cut(s, ":")
	s = phoneSSHClean(s)
	if len(s) > 128 || maskText(s) != s {
		return ""
	}
	return s
}

// phoneSSHLeak: "usuario:senha@host", caminho de chave e linha de comando no meio de um nome.
var phoneSSHLeak = regexp.MustCompile(`(?i):.*@|\.ssh[\\/]|\bid_(?:rsa|dsa|ecdsa|ed25519)|\bssh(?:pass)?(?:\.exe)?\s+-`)

// phoneSSHText: nome ou grupo. Com cara de segredo, não vai nem um pedaço.
func phoneSSHText(s, keyPath string) string {
	s = phoneSSHClean(s)
	if phoneSSHLeak.MatchString(s) || maskText(s) != s || keyPath != "" && strings.Contains(s, keyPath) {
		return ""
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120])
	}
	return s
}

// phoneSSHClean tira controles e marcas invisíveis, que enganam quem lê o nome na tela.
func phoneSSHClean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s))
}

func sshJumpKey(host string, port int, user string) string {
	return strings.ToLower(net.JoinHostPort(host, strconv.Itoa(port))) + " " + user
}

// sshJumpTargets: os destinos que o ~/.ssh/config só alcança por salto. O Studio não guarda o salto ao importar
// (ssh_config_import.go), então é lá que se descobre. Daqui só sai um sim ou não.
func sshJumpTargets() map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(sshConfigPath())
	if err != nil {
		return out
	}
	for _, c := range sshConfigCandidates(string(b), nil) {
		if c.jump {
			out[sshJumpKey(c.Host.Host, c.Host.Port, c.Host.User)] = true
		}
	}
	return out
}
