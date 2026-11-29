package tunel

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// Erros de token para o dono. Nenhuma mensagem leva o token, nem pedaço dele.
var (
	ErrTokenVazio = errors.New("cole o comando de instalação do túnel que o painel da Cloudflare mostra")
	ErrTokenUUID  = errors.New("Isto não é o token do túnel: parece o ID do túnel (UUID). No painel da Cloudflare, copie o comando de instalação inteiro e cole aqui: o Beth Studio separa o token.")
	ErrTokenLixo  = errors.New("Isto não é o token do túnel. No painel da Cloudflare (Networking › Tunnels › seu túnel), copie o comando de instalação inteiro e cole aqui: o Beth Studio separa o token.")
	// ErrTokenRecusado: a Cloudflare recusou o token salvo; só religa depois de salvar outro.
	ErrTokenRecusado = errors.New("o token foi recusado pela Cloudflare; cole de novo")
)

var (
	reUUID       = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	reFragmento  = regexp.MustCompile(`^[A-Za-z0-9_\-+/]{20,}={0,2}$`)
	reFatalToken = regexp.MustCompile(`(?i)(tunnel token is not valid|invalid tunnel token|tunnel token .*(not valid|invalid)|unauthorized: invalid tunnel secret|tunnel not found)`)
)

// ExtrairToken normaliza o que o dono colou: o token puro, ou um comando inteiro (`cloudflared[.exe] service install <token>`,
// `cloudflared tunnel run --token <token>`), com ou sem aspas, quebras de linha e espaços. Devolve só o token, já validado
// (base64 de um JSON com a, t e s).
func ExtrairToken(colado string) (string, error) {
	colado = strings.TrimSpace(colado)
	if colado == "" {
		return "", ErrTokenVazio
	}
	campos := strings.FieldsFunc(colado, func(r rune) bool {
		switch r {
		case ' ', '\t', '\r', '\n', '"', '\'', '`':
			return true
		}
		return false
	})
	for i, c := range campos {
		if k := strings.Index(c, "--token="); k >= 0 {
			campos[i] = c[k+len("--token="):]
		}
	}
	// um token quebrado em várias linhas (puro, sem comando): junta
	if len(campos) > 1 && !strings.Contains(strings.ToLower(colado), "cloudflared") && !strings.Contains(colado, "--") {
		campos = []string{strings.Join(campos, "")}
	}
	vistoUUID := false
	for _, c := range campos {
		if tokenValido(c) {
			return c, nil
		}
		if reUUID.MatchString(c) {
			vistoUUID = true
		}
	}
	// token que o terminal quebrou no meio de um comando: junta os fragmentos que parecem base64 depois do último argumento
	var frag []string
	for _, c := range campos {
		if reFragmento.MatchString(c) && !strings.HasPrefix(c, "--") {
			frag = append(frag, c)
		}
	}
	if len(frag) > 1 {
		if j := strings.Join(frag, ""); tokenValido(j) {
			return j, nil
		}
	}
	if vistoUUID {
		return "", ErrTokenUUID
	}
	return "", ErrTokenLixo
}

// tokenValido: base64 (url ou padrão, com ou sem preenchimento) de um JSON com a (conta), t (UUID do túnel) e s (segredo).
func tokenValido(s string) bool {
	if len(s) < 40 {
		return false
	}
	var b []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err = enc.DecodeString(s); err == nil {
			break
		}
	}
	if err != nil {
		return false
	}
	var j struct {
		A string `json:"a"`
		T string `json:"t"`
		S string `json:"s"`
	}
	if json.Unmarshal(b, &j) != nil {
		return false
	}
	return j.A != "" && reUUID.MatchString(j.T) && j.S != ""
}

// ErroFatalDeToken: a linha do cloudflared diz que o token não presta (não adianta tentar de novo).
func ErroFatalDeToken(linha string) bool { return reFatalToken.MatchString(linha) }

func resumo(token string) [32]byte { return sha256.Sum256([]byte(token)) }

// MsgBloqueioLocal: o que dizer quando um firewall deste PC barra o cloudflared.
const MsgBloqueioLocal = "um firewall deste PC (simplewall, antivírus ou outro) bloqueia o cloudflared: libere na lista dele o programa "

// BloqueioLocal: a linha do cloudflared mostra que o Windows recusou a conexão por permissão (WSAEACCES), o que acontece
// quando um firewall de lista branca ou o antivírus barra este programa; a rede em si funciona.
func BloqueioLocal(linha string) bool {
	l := strings.ToLower(linha)
	return strings.Contains(l, "forbidden by its access permissions") || strings.Contains(l, "proibida pelas permissões de acesso")
}
