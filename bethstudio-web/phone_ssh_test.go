package main

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// phoneSSHDecided: o que cada campo de SSHSavedHost faz no celular. Campo novo sem linha aqui faz o teste falhar:
// decida se ele pode sair deste PC. Na dúvida, não sai.
var phoneSSHDecided = map[string]bool{
	"Name": true, "Group": true, "Host": true, "Port": true, "User": true, "Color": true,
	"ID": false, "Auth": false, "KeyPath": false, "Tag": false, "Notes": false, "InitialDir": false,
	"CreatedAt": false, "UpdatedAt": false, "HasPassword": false, "HasPassphrase": false,
}

const phoneSSHSecret = "SenhaPlantada"

// phoneSSHRig: celular com sessão e uma pasta de dados vazia, com configurações e cofre próprios.
func phoneSSHRig(t *testing.T) (srv *server, tok, dir string) {
	t.Helper()
	tok = withPhoneSession(t)
	dir = t.TempDir()
	t.Setenv("BETHSTUDIO_DATA_DIR", dir)
	t.Setenv("BETHSTUDIO_SSH_CONFIG", filepath.Join(dir, "ssh_config"))
	oldSettings, oldSecrets := settings, secrets
	settings, secrets = &settingsStore{}, &secretStore{}
	settings.load(dir)
	secrets.load(dir)
	t.Cleanup(func() { settings, secrets = oldSettings, oldSecrets })
	return &server{hub: newHub(false)}, tok, dir
}

// phoneSSHSave grava direto no arquivo: assim entram também valores que a tela recusaria.
func phoneSSHSave(t *testing.T, dir string, hosts ...SSHSavedHost) {
	t.Helper()
	b, err := json.Marshal(sshHostsDoc{Version: 1, Hosts: hosts, Recent: []SSHRecent{{ID: phoneSSHSecret + "Recente", At: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, sshHostsFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func phoneSSHGet(srv *server, cookie string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.servePhonePublic(rec, phoneReq(http.MethodGet, phoneSSHListRoute, cookie))
	return rec
}

func phoneSSHListOf(t *testing.T, srv *server, tok string) []phoneSSHServer {
	t.Helper()
	rec := phoneSSHGet(srv, tok)
	var v phoneSSHList
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Version != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return v.Servers
}

func TestPhoneSSHEveryFieldIsDecided(t *testing.T) {
	typ := reflect.TypeOf(SSHSavedHost{})
	for i := 0; i < typ.NumField(); i++ {
		if _, ok := phoneSSHDecided[typ.Field(i).Name]; !ok {
			t.Errorf("SSHSavedHost.%s é novo: decida em phoneSSHDecided se o celular pode receber", typ.Field(i).Name)
		}
	}
	if typ.NumField() != len(phoneSSHDecided) {
		t.Errorf("phoneSSHDecided tem %d campos, SSHSavedHost tem %d", len(phoneSSHDecided), typ.NumField())
	}
	// o que sai também é uma lista fechada
	want := "nome endereco porta usuario grupo cor impressoes nao_suportado"
	var got []string
	out := reflect.TypeOf(phoneSSHServer{})
	for i := 0; i < out.NumField(); i++ {
		name, _, _ := strings.Cut(out.Field(i).Tag.Get("json"), ",")
		got = append(got, name)
	}
	if strings.Join(got, " ") != want {
		t.Errorf("a resposta mudou: %v", got)
	}
}

// Um segredo em cada campo que não sai, e um "usuario:senha@" em cada campo que sai.
func TestPhoneSSHNeverSendsPlantedSecrets(t *testing.T) {
	srv, tok, dir := phoneSSHRig(t)
	good := SSHSavedHost{Name: "Servidor", Group: "Testes", Host: "a.exemplo.com", Port: 22, User: "deploy", Color: "#112233"}
	var hosts []SSHSavedHost
	typ := reflect.TypeOf(good)
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		for _, plant := range []string{"root:" + phoneSSHSecret + "@a.exemplo.com", "ssh://root:" + phoneSSHSecret + "@a.exemplo.com:22/", "senha: " + phoneSSHSecret, "-----BEGIN OPENSSH " + "PRIVATE KEY-----\n" + phoneSSHSecret, phoneSSHSecret} {
			if phoneSSHDecided[name] && plant == phoneSSHSecret {
				continue // nome solto num campo que sai é só um nome: não há o que reconhecer
			}
			h := good
			switch f := reflect.ValueOf(&h).Elem().Field(i); f.Kind() {
			case reflect.String:
				f.SetString(plant)
			case reflect.Bool:
				f.SetBool(true)
			case reflect.Int: // Port: não guarda texto
			default:
				t.Fatalf("tipo novo em %s: ensine este teste a plantar um segredo nele", name)
			}
			hosts = append(hosts, h)
		}
	}
	// todos de uma vez, com id válido e as credenciais no cofre
	all := good
	for i := 0; i < typ.NumField(); i++ {
		if f := reflect.ValueOf(&all).Elem().Field(i); f.Kind() == reflect.String && !phoneSSHDecided[typ.Field(i).Name] {
			f.SetString(phoneSSHSecret + typ.Field(i).Name)
		}
	}
	all.ID = "0123456789abcdef"
	hosts = append(hosts, all)
	for _, p := range []string{sshSecretPw, sshSecretPass} {
		if err := sshSecretSet(p, all.ID, phoneSSHSecret); err != nil {
			t.Fatal(err)
		}
	}
	phoneSSHSave(t, dir, hosts...)

	rec := phoneSSHGet(srv, tok)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "a.exemplo.com") {
		t.Fatalf("%d %s", rec.Code, body)
	}
	for _, bad := range []string{phoneSSHSecret, "U2VuaGFQbGFudGFkY", "PRIVATE KEY", all.ID, "has_pass", dir, "key_path", "auth"} {
		if strings.Contains(strings.ToLower(body), strings.ToLower(bad)) {
			t.Errorf("%q saiu na resposta: %s", bad, body)
		}
	}
	// e o JSON cru só tem as chaves combinadas
	var raw struct {
		Servers []map[string]any `json:"servidores"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw.Servers) < 10 {
		t.Fatalf("%v: %d servidores", err, len(raw.Servers))
	}
	allowed := " nome endereco porta usuario grupo cor impressoes nao_suportado "
	for _, s := range raw.Servers {
		for k := range s {
			if !strings.Contains(allowed, " "+k+" ") {
				t.Errorf("chave %q na resposta", k)
			}
		}
	}
}

func TestPhoneSSHNeedsSessionSwitchAndGET(t *testing.T) {
	srv, tok, dir := phoneSSHRig(t)
	phoneSSHSave(t, dir, SSHSavedHost{Name: "Servidor", Host: "a.exemplo.com", Port: 22, User: "deploy"})
	for _, bad := range []string{"", "sessao-inventada"} {
		if rec := phoneSSHGet(srv, bad); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "exemplo") {
			t.Fatalf("sessão %q: %d %s", bad, rec.Code, rec.Body)
		}
	}
	rec := phoneSSHGet(srv, tok) // ligada por padrão
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "a.exemplo.com") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body)
	}
	for _, m := range []string{http.MethodPost, http.MethodDelete} {
		rec := httptest.NewRecorder()
		srv.servePhonePublic(rec, phoneReq(m, phoneSSHListRoute, tok))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", m, rec.Code)
		}
	}
	// o resto do SSH continua fora do celular, e a chave só existe no PC
	for _, p := range []string{phoneSSHConfigRoute, phoneSSHListRoute + "/", "/api/phone/ssh/", "/api/ssh/hosts", "/api/ssh/hosts/test", "/api/ssh/sftp/list", "/api/ssh/config-import"} {
		rec := httptest.NewRecorder()
		srv.servePhonePublic(rec, phoneReq(http.MethodGet, p, tok))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s pelo celular: %d", p, rec.Code)
		}
	}
	if phoneOpAllowed("spawn_tool") || !remoteBlocked(phoneSSHConfigRoute, http.MethodGet) {
		t.Error("o celular abre SSH, ou o Studio remoto mexe na chave")
	}

	pc := func(method, body, remote string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, phoneSSHConfigRoute, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		servePhoneSSHConfig(rec, r, remote)
		return rec
	}
	if rec := pc("GET", "", ""); !strings.Contains(rec.Body.String(), `"ligado":true`) || !strings.Contains(rec.Body.String(), `"servidores":1`) {
		t.Fatalf("%s", rec.Body)
	}
	if rec := pc("POST", `{"ligado":false}`, "sessao-remota"); rec.Code != http.StatusForbidden || !settings.phoneSSHOn() {
		t.Fatalf("Studio remoto: %d", rec.Code)
	}
	if rec := pc("POST", `{}`, ""); rec.Code != http.StatusBadRequest || !settings.phoneSSHOn() {
		t.Fatalf("sem valor: %d", rec.Code)
	}
	if rec := pc("POST", `{"ligado":false}`, ""); rec.Code != http.StatusOK {
		t.Fatalf("desligar: %d %s", rec.Code, rec.Body)
	}
	again := &settingsStore{} // vale depois de reabrir o Studio
	again.load(dir)
	rec = phoneSSHGet(srv, tok)
	if again.phoneSSHOn() || rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"codigo":"desligado"`) || strings.Contains(rec.Body.String(), "exemplo") {
		t.Fatalf("desligada: %d %s", rec.Code, rec.Body)
	}
	pc("POST", `{"ligado":true}`, "")
	if len(phoneSSHListOf(t, srv, tok)) != 1 {
		t.Fatal("religar")
	}

	phone.mu.Lock() // revogar
	phone.devices = nil
	phone.mu.Unlock()
	if rec := phoneSSHGet(srv, tok); rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "exemplo") {
		t.Fatalf("revogado: %d %s", rec.Code, rec.Body)
	}
}

func TestPhoneSSHUnreadableFileSaysNothing(t *testing.T) {
	srv, tok, dir := phoneSSHRig(t)
	if got := phoneSSHListOf(t, srv, tok); got == nil || len(got) != 0 {
		t.Fatalf("sem arquivo devia ser lista vazia: %v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, sshHostsFile), []byte(`{"hosts": "`+phoneSSHSecret+`"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := phoneSSHGet(srv, tok); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), phoneSSHSecret) || strings.Contains(rec.Body.String(), sshHostsFile) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPhoneSSHAddressAndUser(t *testing.T) {
	type in struct {
		host, user string
		port       int
	}
	for _, c := range []struct {
		in   in
		want string // usuario|endereco|porta|nao_suportado; "" = não vai
	}{
		{in{"a.exemplo.com", "deploy", 2222}, "deploy|a.exemplo.com|2222|"},
		{in{"a.exemplo.com", "", 0}, "|a.exemplo.com|22|"},
		{in{"root@a.exemplo.com", "", 0}, "root|a.exemplo.com|22|"},
		{in{"root@a.exemplo.com:2200", "deploy", 0}, "deploy|a.exemplo.com|2200|"},
		{in{"root:s3nh@:x@a.exemplo.com:2200", "", 22}, "root|a.exemplo.com|22|"},
		{in{"ssh://root:s3nha@a.exemplo.com:2200/", "", 0}, "root|a.exemplo.com|2200|"},
		{in{"ssh://root:s3/nha@a.exemplo.com", "", 0}, ""},
		{in{"a.exemplo.com:s3nha", "root", 22}, ""},
		{in{"a.exemplo.com s3nha", "root", 22}, ""},
		{in{"", "root", 22}, ""},
		{in{"a.exemplo.com", "root", 70000}, ""},
		{in{"2001:DB8::1", "root", 22}, "root|2001:db8::1|22|"},
		{in{"[2001:db8::1]:2200", "root", 0}, "root|2001:db8::1|2200|"},
		{in{"fe80::1%eth0", "root", 22}, "root|fe80::1|22|!"},
		{in{"a.exemplo.com", "deploy:s3nha", 22}, "deploy|a.exemplo.com|22|"},
		{in{"a.exemplo.com", "ana@empresa.exemplo", 22}, "ana@empresa.exemplo|a.exemplo.com|22|"},
		{in{"a.exemplo.com", `EMPRESA\ana`, 22}, `EMPRESA\ana|a.exemplo.com|22|`},
		{in{"a.exemplo.com", "ghp_mentira0000", 22}, "|a.exemplo.com|22|"},
	} {
		s, ok := phoneSSHServerOf(SSHSavedHost{Host: c.in.host, User: c.in.user, Port: c.in.port}, nil, nil)
		got := ""
		if ok {
			b, _ := json.Marshal(s.Port)
			got = s.User + "|" + s.Host + "|" + string(b) + "|" + map[bool]string{true: "!"}[s.Unsupported]
			if s.Name != s.Host {
				t.Errorf("%+v: sem nome, devia mostrar o endereço: %q", c.in, s.Name)
			}
		}
		if got != c.want {
			t.Errorf("%+v: %q, esperava %q", c.in, got, c.want)
		}
	}
}

func TestPhoneSSHText(t *testing.T) {
	for in, want := range map[string]string{
		"  Produção / Web (SP) ":    "Produção / Web (SP)",
		"deploy@a.exemplo.com:22":   "deploy@a.exemplo.com:22",
		"Banco\u202e\x00 1":         "Banco 1",
		"root:s3nha com espaço@a.b": "",
		"Banco senha=s3nha":         "",
		"ssh -i chave root@a.b":     "",
		`C:\Users\ana\.ssh\config`:  "",
		"id_ed25519 do trabalho":    "",
		"usa D:/chaves/web":         "",
		strings.Repeat("é", 200):    strings.Repeat("é", 120),
	} {
		if got := phoneSSHText(in, "D:/chaves/web"); got != want {
			t.Errorf("%q: %q, esperava %q", in, got, want)
		}
	}
}

// A impressão só vai do servidor cuja chave a pessoa aceitou neste PC; o salto vem do ~/.ssh/config.
func TestPhoneSSHFingerprintAndJump(t *testing.T) {
	srv, tok, dir := phoneSSHRig(t)
	pub, _, _ := ed25519.GenerateKey(nil)
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := sshRememberKey("a.exemplo.com:2222", key); err != nil {
		t.Fatal(err)
	}
	cfg := "Host interno\n HostName b.exemplo.com\n User root\n ProxyJump ana@salto.exemplo.com\n" +
		"Host direto\n HostName c.exemplo.com\n User root\n ProxyJump none\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh_config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	phoneSSHSave(t, dir,
		SSHSavedHost{Name: "1", Host: "a.exemplo.com", Port: 2222, User: "root"},
		SSHSavedHost{Name: "2", Host: "a.exemplo.com", Port: 22, User: "root"}, // outra porta: outro servidor
		SSHSavedHost{Name: "3", Host: "b.exemplo.com", Port: 22, User: "root"},
		SSHSavedHost{Name: "4", Host: "c.exemplo.com", Port: 22, User: "root"},
	)
	got := phoneSSHListOf(t, srv, tok)
	if len(got) != 4 || len(got[0].Keys) != 1 || got[0].Keys[0] != (phoneSSHKey{"ssh-ed25519", ssh.FingerprintSHA256(key)}) || got[1].Keys != nil {
		t.Fatalf("impressões: %+v", got)
	}
	if got[0].Unsupported || !got[2].Unsupported || got[3].Unsupported {
		t.Fatalf("salto: %+v", got)
	}
	if b := phoneSSHGet(srv, tok).Body.String(); strings.Contains(b, "salto") || strings.Contains(b, "interno") {
		t.Fatalf("o salto apareceu: %s", b)
	}
}
