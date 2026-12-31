package main

import (
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	phoneCookie       = "bethstudio_phone"
	phoneCookieMaxAge = int(deviceIdleMax / time.Second)
)

type phoneAuth struct {
	mu       sync.Mutex
	dir      string
	domain   string
	secret   string
	cf       bool // túnel da Cloudflare no lugar do bethstudio-proxy (phone_cloudflare.go)
	hash     []byte
	limit    *loginLimiter // nil = tunnelLogins
	now      func() time.Time

	// aparelhos e links de pareamento (phone_devices.go)
	devices       []*phoneDevice
	pairs         []pairEntry
	devicesLoaded bool
	saveMu        sync.Mutex
	onDrop        func(alive func(id string) bool)
}

var phone = &phoneAuth{now: time.Now}

func (a *phoneAuth) limiter() *loginLimiter {
	if a.limit != nil {
		return a.limit
	}
	return tunnelLogins
}

func (a *phoneAuth) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func validatePhonePassword(pw string) error {
	pw = strings.TrimSpace(pw)
	if utf8.RuneCountInString(pw) < 8 {
		return errors.New("a senha precisa de pelo menos 8 caracteres")
	}
	if len(pw) > 200 {
		return errors.New("senha grande demais")
	}
	return nil
}

func (a *phoneAuth) load() {
	domain, _ := secrets.get("phone_domain", nil)
	secret, _ := secrets.get("phone_link_secret", nil)
	hash, _ := secrets.get("phone_password_hash", nil)
	mode, _ := secrets.get("phone_mode", nil)
	a.mu.Lock()
	a.domain = domain
	a.secret = secret
	a.cf = mode == phoneModeCloudflare
	a.hash = []byte(hash)
	if a.dir == "" {
		a.dir = dataDir()
	}
	a.mu.Unlock()
	a.loadDevices()
}

func (a *phoneAuth) creds() (domain, secret string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.domain, a.secret
}

func (a *phoneAuth) configured() (domain string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.domain, a.domain != "" && (a.secret != "" || a.cf) && len(a.hash) > 0
}

func (a *phoneAuth) setLink(domain, secret string) error {
	if err := secrets.set("phone_domain", domain); err != nil {
		return err
	}
	if err := secrets.set("phone_link_secret", secret); err != nil {
		return err
	}
	a.mu.Lock()
	a.domain = domain
	a.secret = secret
	a.mu.Unlock()
	return nil
}

func (a *phoneAuth) setPassword(pw string) error {
	if err := validatePhonePassword(pw); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(pw)), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := secrets.set("phone_password_hash", string(hash)); err != nil {
		return err
	}
	a.mu.Lock()
	a.hash = hash
	a.mu.Unlock()
	// Trocar a senha NÃO revoga os aparelhos já pareados (há "Revogar todos").
	// A senha é a mesma do Studio remoto: trocar derruba as sessões de lá também.
	remote.revoke("", "senha trocada")
	return nil
}

// phoneNeedsCode: o celular pede o código do autenticador no login com senha.
// Ligado sempre que o autenticador existe, a menos que o dono desligue
// (segredo phone_totp = "off").
func phoneNeedsCode() bool {
	if !remote.hasTOTP() {
		return false
	}
	v, _ := secrets.get("phone_totp", nil)
	return v != "off"
}

func (a *phoneAuth) login(ip, ua, password, code string) (string, error) {
	lim := a.limiter()
	if err := lim.check(ip); err != nil {
		remoteLog("celular: login recusado (espera) ip=%s", ip)
		return "", err
	}
	a.mu.Lock()
	hash := a.hash
	a.mu.Unlock()
	if len(hash) == 0 {
		return "", errors.New("a senha do celular ainda não foi criada neste PC")
	}
	// A senha é gravada sem espaços nas pontas (setPassword); o teclado do
	// celular costuma pôr um espaço depois da palavra.
	needCode := phoneNeedsCode()
	pwOK := bcrypt.CompareHashAndPassword(hash, []byte(strings.TrimSpace(password))) == nil
	codeOK := !needCode || (pwOK && remote.useCode(code))
	if !pwOK || !codeOK {
		what := "senha"
		if pwOK {
			what = "código"
		}
		if lim.fail(ip) {
			remoteLog("celular: %s errado, ip travado ip=%s", what, ip)
		} else {
			remoteLog("celular: %s errado ip=%s", what, ip)
		}
		if needCode {
			return "", errors.New("senha ou código incorretos") // não diz qual dos dois
		}
		return "", errors.New("senha incorreta")
	}
	lim.ok(ip)
	a.mu.Lock()
	token, err := a.addDeviceLocked(ip, ua)
	a.mu.Unlock()
	if err != nil {
		return "", err
	}
	remoteLog("celular: login ip=%s", ip)
	a.saveDevices()
	return token, nil
}

// logout: o aparelho sai (some da lista).
func (a *phoneAuth) logout(token string) {
	a.mu.Lock()
	if d, ok := a.findLocked(token); ok {
		a.removeLocked(d.ID)
	}
	a.mu.Unlock()
	a.saveDevices()
}

func phoneClientIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-BethStudio-Client")); v != "" {
		return v
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		return r.RemoteAddr
	}
	return host
}

// phoneCookieMax limita quantas sessões de um mesmo pedido são conferidas.
const phoneCookieMax = 6

// phoneTokens lê as sessões do pedido. O normal é uma; o React Native do iOS
// soma o cookie guardado no sistema ao que o app manda no WebSocket, e chega
// "bethstudio_phone=A,bethstudio_phone=B" (vírgula, não ponto e vírgula), que
// r.Cookie leria como uma sessão só. Nenhuma sessão nossa tem vírgula.
func phoneTokens(r *http.Request) []string {
	var out []string
	for _, line := range r.Header.Values("Cookie") {
		for _, part := range strings.FieldsFunc(line, func(c rune) bool { return c == ';' || c == ',' }) {
			v, ok := strings.CutPrefix(strings.TrimSpace(part), phoneCookie+"=")
			v = strings.Trim(v, `"`)
			if !ok || v == "" || slices.Contains(out, v) {
				continue
			}
			if out = append(out, v); len(out) == phoneCookieMax {
				return out
			}
		}
	}
	return out
}

// authenticate confere o cookie, registra o uso e devolve o id do aparelho.
func (a *phoneAuth) authenticate(r *http.Request) (string, bool) {
	ip := phoneClientIP(r)
	for _, tok := range phoneTokens(r) {
		if id, ok := a.session(tok, ip); ok {
			return id, true
		}
	}
	return "", false
}

// validToken devolve a sessão do pedido que vale (para renovar o cookie).
func (a *phoneAuth) validToken(r *http.Request) (string, bool) {
	for _, tok := range phoneTokens(r) {
		if a.valid(tok) {
			return tok, true
		}
	}
	return "", false
}

func (a *phoneAuth) authorized(r *http.Request) bool {
	_, ok := a.authenticate(r)
	return ok
}

func setPhoneCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: phoneCookie, Value: token, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
		MaxAge: maxAge,
	})
}
