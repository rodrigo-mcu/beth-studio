package tunel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const tokenAPITeste = "cfapi_TOKEN-secreto-de-teste_0123456789"

func tokenTunelTeste() string {
	return base64.StdEncoding.EncodeToString([]byte(`{"a":"conta1","t":"11111111-2222-3333-4444-555555555555","s":"segredo-do-tunel"}`))
}

type chamadaCF struct{ metodo, caminho, corpo string }

// falsaCF: um servidor que imita o pedaço usado da API da Cloudflare.
type falsaCF struct {
	mu        sync.Mutex
	t         *testing.T
	chamadas  []chamadaCF
	userOK    bool
	negar     map[string]int // "METODO caminho-prefixo" -> status
	zonas     []map[string]any
	registros []map[string]any // dns da zona
	curinga   []map[string]any
	tuneis    []map[string]any
	ingress   json.RawMessage
	saude     string
	deletados []string
}

func novaFalsa(t *testing.T) (*falsaCF, *httptest.Server) {
	f := &falsaCF{t: t, userOK: true, negar: map[string]int{}, saude: "healthy",
		zonas: []map[string]any{{"id": "z1", "name": "exemplo.com", "status": "active", "account": map[string]any{"id": "conta1"}}}}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	return f, s
}

func (f *falsaCF) resp(w http.ResponseWriter, st int, result any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(st)
	if st >= 300 {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": 9109, "message": "x"}}, "result": nil})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": result})
}

func (f *falsaCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := io.ReadAll(r.Body)
	caminho := r.URL.Path
	f.chamadas = append(f.chamadas, chamadaCF{r.Method, r.URL.RequestURI(), string(b)})
	if r.Header.Get("Authorization") != "Bearer "+tokenAPITeste {
		f.resp(w, 401, nil)
		return
	}
	for k, st := range f.negar {
		partes := strings.SplitN(k, " ", 2)
		if partes[0] == r.Method && strings.HasPrefix(caminho, partes[1]) {
			f.resp(w, st, nil)
			return
		}
	}
	q := r.URL.Query()
	switch {
	case caminho == "/user/tokens/verify":
		if f.userOK {
			f.resp(w, 200, map[string]any{"status": "active"})
		} else {
			f.resp(w, 401, nil)
		}
	case strings.HasSuffix(caminho, "/tokens/verify"):
		f.resp(w, 200, map[string]any{"status": "active"})
	case caminho == "/zones":
		var out []map[string]any
		for _, z := range f.zonas {
			if z["name"] == q.Get("name") {
				out = append(out, z)
			}
		}
		f.resp(w, 200, out)
	case caminho == "/zones/z1/dns_records" && r.Method == "GET":
		var out []map[string]any
		nome := q.Get("name")
		for _, x := range append(append([]map[string]any{}, f.registros...), f.curinga...) {
			if x["name"] == nome {
				out = append(out, x)
			}
		}
		f.resp(w, 200, out)
	case caminho == "/zones/z1/dns_records" && r.Method == "POST":
		var n map[string]any
		_ = json.Unmarshal(b, &n)
		n["id"] = "reg1"
		f.registros = append(f.registros, n)
		f.resp(w, 200, n)
	case strings.HasPrefix(caminho, "/zones/z1/dns_records/") && r.Method == "GET":
		id := strings.TrimPrefix(caminho, "/zones/z1/dns_records/")
		for _, x := range f.registros {
			if x["id"] == id {
				f.resp(w, 200, x)
				return
			}
		}
		f.resp(w, 404, nil)
	case strings.HasPrefix(caminho, "/zones/z1/dns_records/") && r.Method == "DELETE":
		f.deletados = append(f.deletados, "dns:"+strings.TrimPrefix(caminho, "/zones/z1/dns_records/"))
		f.resp(w, 200, map[string]any{"id": "reg1"})
	case caminho == "/accounts/conta1/cfd_tunnel" && r.Method == "GET":
		f.resp(w, 200, f.tuneis)
	case caminho == "/accounts/conta1/cfd_tunnel" && r.Method == "POST":
		var n map[string]any
		_ = json.Unmarshal(b, &n)
		n["id"] = "11111111-2222-3333-4444-555555555555"
		n["status"] = "inactive"
		f.tuneis = append(f.tuneis, n)
		f.resp(w, 200, n)
	case strings.HasSuffix(caminho, "/configurations") && r.Method == "PUT":
		var c struct {
			Config json.RawMessage `json:"config"`
		}
		_ = json.Unmarshal(b, &c)
		f.ingress = c.Config
		f.resp(w, 200, map[string]any{})
	case strings.HasSuffix(caminho, "/configurations") && r.Method == "GET":
		if f.ingress == nil {
			f.resp(w, 200, map[string]any{"config": map[string]any{"ingress": []any{}}})
			return
		}
		f.resp(w, 200, map[string]any{"config": json.RawMessage(f.ingress)})
	case strings.HasSuffix(caminho, "/token"):
		f.resp(w, 200, tokenTunelTeste())
	case strings.HasSuffix(caminho, "/connections") && r.Method == "DELETE":
		f.resp(w, 200, nil)
	case strings.HasPrefix(caminho, "/accounts/conta1/cfd_tunnel/") && r.Method == "GET":
		id := strings.TrimPrefix(caminho, "/accounts/conta1/cfd_tunnel/")
		for _, x := range f.tuneis {
			if x["id"] == id {
				y := map[string]any{}
				for k, v := range x {
					y[k] = v
				}
				y["status"] = f.saude
				f.resp(w, 200, y)
				return
			}
		}
		f.resp(w, 404, nil)
	case strings.HasPrefix(caminho, "/accounts/conta1/cfd_tunnel/") && r.Method == "DELETE":
		f.deletados = append(f.deletados, "tunel:"+strings.TrimPrefix(caminho, "/accounts/conta1/cfd_tunnel/"))
		f.resp(w, 200, nil)
	default:
		f.t.Errorf("rota inesperada: %s %s", r.Method, r.URL.RequestURI())
		f.resp(w, 404, nil)
	}
}

func (f *falsaCF) escritas() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.chamadas {
		if c.metodo != "GET" {
			out = append(out, c.metodo+" "+c.caminho)
		}
	}
	return out
}

func params(s *httptest.Server, host string) ParamsCF {
	return ParamsCF{TokenAPI: tokenAPITeste, Host: host, Porta: 48760, Base: s.URL}
}

func TestCFFluxoFeliz(t *testing.T) {
	f, s := novaFalsa(t)
	res, err := ConfigurarAutomatico(context.Background(), params(s, "Bethstudio-Rpa.exemplo.com"))
	if err != nil {
		t.Fatal(err)
	}
	if res.TunelNome != "bethstudio-rpa" || !res.TunelNovo || res.RegistroID != "reg1" || res.ContaID != "conta1" || res.ZonaID != "z1" {
		t.Fatalf("res = %+v", res)
	}
	if res.TokenTunel != tokenTunelTeste() {
		t.Fatal("token do túnel não veio")
	}
	// o token do túnel não vai no JSON do resultado
	if b, _ := json.Marshal(res); strings.Contains(string(b), res.TokenTunel) {
		t.Fatal("token do túnel serializado")
	}
	var ing struct {
		Ingress []struct{ Hostname, Service string }
	}
	if err := json.Unmarshal(f.ingress, &ing); err != nil || len(ing.Ingress) != 2 || ing.Ingress[0].Hostname != "bethstudio-rpa.exemplo.com" ||
		ing.Ingress[0].Service != "http://127.0.0.1:48760" || ing.Ingress[1].Service != "http_status:404" {
		t.Fatalf("ingress = %s", f.ingress)
	}
	reg := f.registros[0]
	if reg["type"] != "CNAME" || reg["proxied"] != true || reg["content"] != "11111111-2222-3333-4444-555555555555.cfargotunnel.com" || reg["name"] != "bethstudio-rpa.exemplo.com" {
		t.Fatalf("dns = %v", reg)
	}
	tun := f.tuneis[0]
	if tun["config_src"] != "cloudflare" || tun["name"] != "bethstudio-rpa" {
		t.Fatalf("túnel = %v", tun)
	}
}

func TestCFTokenAPINaoApareceEmErro(t *testing.T) {
	_, s := novaFalsa(t)
	p := params(s, "x.exemplo.com")
	p.TokenAPI = "token_errado_AAAAAAAAAAAAAAAAAAAA"
	_, err := ConfigurarAutomatico(context.Background(), p)
	if !errors.Is(err, ErrTokenAPIInvalido) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), p.TokenAPI) {
		t.Fatal("token no erro")
	}
	p.TokenAPI = "curto com espaço"
	if _, err := ConfigurarAutomatico(context.Background(), p); !errors.Is(err, ErrTokenAPIFormato) || strings.Contains(err.Error(), "curto") {
		t.Fatalf("err = %v", err)
	}
}

func TestCFTokenSemPermissao(t *testing.T) {
	f, s := novaFalsa(t)
	f.negar["POST /accounts/conta1/cfd_tunnel"] = 403
	_, err := ConfigurarAutomatico(context.Background(), params(s, "x.exemplo.com"))
	if !errors.Is(err, ErrCFSemPermissao) || strings.Contains(err.Error(), tokenAPITeste) {
		t.Fatalf("err = %v", err)
	}
	if len(f.registros) != 0 {
		t.Fatal("criou DNS apesar do erro")
	}
	// sem Zone Read
	f2, s2 := novaFalsa(t)
	f2.negar["GET /zones"] = 403
	if _, err := ConfigurarAutomatico(context.Background(), params(s2, "x.exemplo.com")); !errors.Is(err, ErrCFSemPermissao) {
		t.Fatalf("err = %v", err)
	}
}

func TestCFZonaInexistente(t *testing.T) {
	f, s := novaFalsa(t)
	_, err := ConfigurarAutomatico(context.Background(), params(s, "x.outro.com.br"))
	if !errors.Is(err, ErrCFZonaNaoAchada) {
		t.Fatalf("err = %v", err)
	}
	if len(f.escritas()) != 0 {
		t.Fatalf("escreveu algo: %v", f.escritas())
	}
	if _, err := ConfigurarAutomatico(context.Background(), params(s, "exemplo.com")); !errors.Is(err, ErrCFHostSemSubdominio) {
		t.Fatalf("apex: %v", err)
	}
}

func TestCFConflitoDNSNaoSobrescreve(t *testing.T) {
	for _, tipo := range []string{"A", "CNAME", "TXT"} {
		f, s := novaFalsa(t)
		f.registros = []map[string]any{{"id": "x9", "type": tipo, "name": "celular.exemplo.com", "content": "outro.exemplo.net"}}
		_, err := ConfigurarAutomatico(context.Background(), params(s, "celular.exemplo.com"))
		var c *ConflitoDNSError
		if !errors.As(err, &c) || c.Tipo != tipo {
			t.Fatalf("%s: err = %v", tipo, err)
		}
		if !strings.Contains(err.Error(), "já existe um registro "+tipo+" para celular.exemplo.com; escolha outro nome ou apague-o no painel") {
			t.Fatalf("mensagem: %v", err)
		}
		if w := f.escritas(); len(w) != 0 {
			t.Fatalf("%s: alterou algo: %v", tipo, w)
		}
	}
}

func TestCFCuringaNaoEConflito(t *testing.T) {
	f, s := novaFalsa(t)
	f.curinga = []map[string]any{{"id": "w1", "type": "A", "name": "*.exemplo.com", "content": "1.2.3.4"}}
	res, err := ConfigurarAutomatico(context.Background(), params(s, "celular.exemplo.com"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Avisos) != 1 || !strings.Contains(res.Avisos[0], "curinga") {
		t.Fatalf("avisos = %v", res.Avisos)
	}
	// o registro curinga ficou intocado
	if len(f.deletados) != 0 || f.curinga[0]["content"] != "1.2.3.4" {
		t.Fatal("mexeu no curinga")
	}
}

func TestCFReaproveitaTunelNosso(t *testing.T) {
	f, s := novaFalsa(t)
	id := "11111111-2222-3333-4444-555555555555"
	f.tuneis = []map[string]any{{"id": id, "name": "bethstudio-rpa", "config_src": "cloudflare"}}
	f.ingress = json.RawMessage(`{"ingress":[{"hostname":"outro.exemplo.com","service":"http://localhost:9"},{"service":"http_status:404"}]}`)
	f.registros = []map[string]any{{"id": "reg7", "type": "CNAME", "name": "rpa.exemplo.com", "content": id + ".cfargotunnel.com", "proxied": true}}
	res, err := ConfigurarAutomatico(context.Background(), params(s, "rpa.exemplo.com"))
	if err != nil {
		t.Fatal(err)
	}
	if res.TunelNovo || res.TunelID != id || res.RegistroID != "reg7" {
		t.Fatalf("res = %+v", res)
	}
	for _, w := range f.escritas() {
		if strings.HasPrefix(w, "POST") {
			t.Fatalf("criou algo: %v", f.escritas())
		}
	}
	var ing struct {
		Ingress []struct{ Hostname, Service string }
	}
	_ = json.Unmarshal(f.ingress, &ing)
	if len(ing.Ingress) != 3 || ing.Ingress[0].Hostname != "rpa.exemplo.com" || ing.Ingress[1].Hostname != "outro.exemplo.com" || ing.Ingress[2].Service != "http_status:404" {
		t.Fatalf("ingress = %s", f.ingress)
	}
}

func TestCFNaoReaproveitaTunelDeOutro(t *testing.T) {
	f, s := novaFalsa(t)
	// nome igual ao calculado, mas gerido por arquivo local
	f.tuneis = []map[string]any{{"id": "aaaa", "name": "bethstudio-rpa", "config_src": "local"}}
	if _, err := ConfigurarAutomatico(context.Background(), params(s, "rpa.exemplo.com")); err == nil || !strings.Contains(err.Error(), "arquivo local") {
		t.Fatalf("err = %v", err)
	}
}

func TestCFRemoverSoOQueEDele(t *testing.T) {
	f, s := novaFalsa(t)
	res, err := ConfigurarAutomatico(context.Background(), params(s, "celular.exemplo.com"))
	if err != nil {
		t.Fatal(err)
	}
	ids := IDsCF{ContaID: res.ContaID, ZonaID: res.ZonaID, TunelID: res.TunelID, RegistroID: res.RegistroID, Host: res.Host}
	feito, err := RemoverAutomatico(context.Background(), params(s, ""), ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.deletados) != 2 || f.deletados[0] != "dns:reg1" || f.deletados[1] != "tunel:"+res.TunelID || len(feito) != 2 {
		t.Fatalf("deletados = %v, feito = %v", f.deletados, feito)
	}

	// o registro mudou de dono: não apaga o DNS
	f2, s2 := novaFalsa(t)
	res, _ = ConfigurarAutomatico(context.Background(), params(s2, "celular.exemplo.com"))
	f2.registros[0]["content"] = "alheio.exemplo.net"
	ids = IDsCF{ContaID: res.ContaID, ZonaID: res.ZonaID, TunelID: res.TunelID, RegistroID: res.RegistroID, Host: res.Host}
	feito, err = RemoverAutomatico(context.Background(), params(s2, ""), ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f2.deletados {
		if strings.HasPrefix(d, "dns:") {
			t.Fatal("apagou DNS que não é mais dele")
		}
	}
	if !strings.Contains(strings.Join(feito, " "), "Apague-o no painel") {
		t.Fatalf("feito = %v", feito)
	}

	// túnel que não tem o prefixo do Beth Studio: não apaga
	f3, s3 := novaFalsa(t)
	f3.tuneis = []map[string]any{{"id": "tt", "name": "producao", "config_src": "cloudflare"}}
	feito, err = RemoverAutomatico(context.Background(), params(s3, ""), IDsCF{ContaID: "conta1", TunelID: "tt"})
	if err != nil || len(f3.deletados) != 0 || !strings.Contains(strings.Join(feito, " "), "não é mais o que o Beth Studio criou") {
		t.Fatalf("err=%v deletados=%v feito=%v", err, f3.deletados, feito)
	}
}

func TestCFTokenDeContaFazFluxo(t *testing.T) {
	f, s := novaFalsa(t)
	f.userOK = false // token de conta: /user/tokens/verify recusa
	if _, err := ConfigurarAutomatico(context.Background(), params(s, "celular.exemplo.com")); err != nil {
		t.Fatal(err)
	}
}

func TestCFSemRedeEContexto(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := s.URL
	s.Close()
	_, err := ConfigurarAutomatico(context.Background(), ParamsCF{TokenAPI: tokenAPITeste, Host: "a.exemplo.com", Porta: 1, Base: url})
	if !errors.Is(err, ErrCFSemApi) {
		t.Fatalf("err = %v", err)
	}
	lento := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(2 * time.Second) }))
	defer lento.Close()
	ctx, cancelar := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancelar()
	if _, err := ConfigurarAutomatico(ctx, ParamsCF{TokenAPI: tokenAPITeste, Host: "a.exemplo.com", Porta: 1, Base: lento.URL}); err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestCFConferirDeFora(t *testing.T) {
	f, s := novaFalsa(t)
	res, _ := ConfigurarAutomatico(context.Background(), params(s, "celular.exemplo.com"))
	ids := IDsCF{ContaID: res.ContaID, ZonaID: res.ZonaID, TunelID: res.TunelID, RegistroID: res.RegistroID, Host: res.Host}
	pub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"Beth Studio"}`))
	}))
	defer pub.Close()
	if err := ConferirDeFora(context.Background(), params(s, ""), ids, pub.URL, 2*time.Second, 10*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	// JSON que não é do Beth Studio
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>404</html>")) }))
	defer html.Close()
	if err := ConferirDeFora(context.Background(), params(s, ""), ids, html.URL, 100*time.Millisecond, 10*time.Millisecond); err == nil {
		t.Fatal("aceitou resposta que não é do Beth Studio")
	}
	// túnel nunca saudável
	f.saude = "down"
	if err := ConferirDeFora(context.Background(), params(s, ""), ids, pub.URL, 100*time.Millisecond, 10*time.Millisecond); err == nil || !strings.Contains(err.Error(), "saudável") {
		t.Fatalf("err = %v", err)
	}
}
