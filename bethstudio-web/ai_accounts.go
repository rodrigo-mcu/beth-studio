package main

// ai_accounts.go — "Contas de IA": as cotas de TODAS as contas das ferramentas
// de agente deste PC (Claude, Codex, Cursor, Grok, Gemini, OpenCode Go), para a lateral
// (opção desligada por padrão) e para Configurações › Provedores de IA; sem a
// página pedindo, nada aqui roda.
//
// Uma conta = um perfil de configuração da ferramenta:
//   - Claude: ~/.claude (o `claude` sem CLAUDE_CONFIG_DIR) e cada ~/.claude-*,
//     ~/.claude[0-9]* que tenha .claude.json ou .credentials.json (um
//     CLAUDE_CONFIG_DIR); no Windows e nas distros WSL que já rodam.
//     E-mail e plano vêm do oauthAccount do .claude.json. As janelas de 5 h e
//     da semana vêm de duas fontes, a mais nova vence:
//       1. a API de uso da conta (GET api.anthropic.com/api/oauth/usage), com o
//          access token que o próprio Claude Code guardou em
//          <perfil>/.credentials.json. O token é lido no lugar, só vai no
//          cabeçalho Authorization, nunca é renovado, copiado, gravado nem
//          registrado; token vencido = "sem dados" com o motivo (o Claude
//          renova quando a conta for usada). No Mac o token fica no Keychain:
//          lá só vale a fonte 2.
//       2. o arquivo claude-limits-<perfil>.json que o statusline grava
//          (usage_limits.go, o Medidor de limites).
//   - Codex: ~/.codex e cada ~/.codex-* (CODEX_HOME): janelas dos rollouts
//     (mesma leitura do Medidor de limites), e-mail e plano do id_token do
//     auth.json (só as claims; o token não sai daqui).
//   - Cursor, Grok, Gemini: só e-mail e plano locais. Nenhum grava a cota no
//     PC, então a conta aparece com "sem dados" e o motivo.
//   - OpenCode Go: a chave `opencode-go` que o OpenCode guardou em
//     ~/.local/share/opencode/auth.json (Windows e WSL; a mesma chave nos dois
//     é um cartão só) e as janelas de 5 h, semana e mês da API oficial de uso
//     (GET opencode.ai/inference/go/v1/usage). A chave só vai no cabeçalho
//     Authorization; nunca é registrada nem enviada à página. Uma chave colada
//     em Provedores de IA (/api/ai-accounts/opencode/key) é conferida na API,
//     fica no cofre do sistema e vale no lugar da do auth.json, que não muda.
//
// Leve: a página pede a cada 5 min (e ao abrir o popover); cada conta Claude
// ou OpenCode Go consulta a API no máximo a cada aaClaudeEvery (aaClaudeForce com "Atualizar")
// e, depois de 429/erro, espera o Retry-After ou aaBackoff.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type aaWin struct {
	Key      string  `json:"key"`   // 5h | semana | mes | outro
	Label    string  `json:"label"` // "5 horas", "Semana", "Semana (Opus)"
	UsedPct  float64 `json:"used_pct"`
	ResetsAt int64   `json:"resets_at,omitempty"`
	Idle     bool    `json:"idle,omitempty"`    // janela ainda não começou (0%)
	Expired  bool    `json:"expired,omitempty"` // renovou desde a leitura
	Limited  bool    `json:"limited,omitempty"` // a API diz que este limite acabou
}

type aaAccount struct {
	Tool    string  `json:"tool"`              // claude | codex | cursor | grok | gemini | opencode
	ID      string  `json:"id"`                // estável: ferramenta/onde/perfil
	Profile string  `json:"profile"`           // "padrão" ou o nome da pasta do perfil
	Where   string  `json:"where"`             // Windows, WSL Ubuntu, Mac, Linux
	Label   string  `json:"label"`             // rótulo curto da lateral
	Email   string  `json:"email,omitempty"`   // e-mail da conta
	Name    string  `json:"name,omitempty"`    // nome da pessoa/organização
	Plan    string  `json:"plan,omitempty"`    // plano, se a ferramenta informa
	Active  bool    `json:"active,omitempty"`  // a conta do comando sem perfil
	Windows []aaWin `json:"windows,omitempty"` // limites que a ferramenta expõe
	At      int64   `json:"at,omitempty"`      // quando o dado foi gerado
	Source  string  `json:"source,omitempty"`  // de onde veio
	NoData  string  `json:"no_data,omitempty"` // motivo de não haver cota
	Stored  bool    `json:"stored,omitempty"`  // conta logada no Studio (claude_accounts.go)
	Pending bool    `json:"pending,omitempty"` // leitura em andamento
	Status  string  `json:"status,omitempty"`  // exhausted | warning (contas guardadas e OpenCode Go)
	// NoLogin: perfil detectado sem login nenhum (sem token e sem statusline).
	// A página recolhe esses num rodapé "N perfis sem login".
	NoLogin bool `json:"no_login,omitempty"`
	// StoredID: a conta guardada no Studio (claude_accounts.go) por trás do
	// cartão, para "Remover da lista" apagar o token do cofre.
	StoredID string `json:"stored_id,omitempty"`
	// AlsoStored: perfil detectado que é a mesma conta (mesmo e-mail) de uma
	// conta guardada no Studio; as duas viraram um cartão só.
	AlsoStored bool `json:"also_stored,omitempty"`
}

type aaResp struct {
	Now      int64       `json:"now"`
	Accounts []aaAccount `json:"accounts"`
}

const (
	aaClaudeEvery = 4 * time.Minute
	aaClaudeForce = 45 * time.Second
	aaBackoff     = 10 * time.Minute
	aaCacheTTL    = 60 * time.Second
)

var aaUsageURL = "https://api.anthropic.com/api/oauth/usage"

// aaFetch busca a API de uso. Trocável nos testes.
var aaFetch = func(ctx context.Context, token string) (int, []byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, aaUsageURL, nil)
	if err != nil {
		return 0, nil, 0, err
	}
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	return aaDo(req, token)
}

// aaDo faz a consulta com o token no cabeçalho Authorization.
func aaDo(req *http.Request, token string) (int, []byte, time.Duration, error) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bethstudio")
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return 0, nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	var ra time.Duration
	if s, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && s > 0 {
		ra = time.Duration(s) * time.Second
	}
	return resp.StatusCode, b, ra, nil
}

// --- utilidades -------------------------------------------------------------------

func aaReadSmall(p string, max int64) []byte {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() || st.Size() > max {
		return nil
	}
	b, _ := os.ReadFile(p)
	return b
}

func aaExists(p string) bool { _, err := os.Stat(p); return err == nil }

// aaShortLabel: o rótulo da lateral. Perfil nomeado vale mais que o e-mail.
func aaShortLabel(profile, email, tool string) string {
	if profile != "" && profile != "padrão" {
		return profile
	}
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i]
	}
	if email != "" {
		return email
	}
	return tool
}

// aaPlanName: "default_claude_max_20x" → "Max 20x"; "max" → "Max".
func aaPlanName(display, tier, sub string) string {
	if display != "" {
		return display
	}
	t := strings.ToLower(tier)
	switch {
	case strings.Contains(t, "max_20x"):
		return "Max 20x"
	case strings.Contains(t, "max_5x"):
		return "Max 5x"
	}
	if sub != "" {
		return strings.ToUpper(sub[:1]) + sub[1:]
	}
	return ""
}

func aaWinLabel(min int) (string, string) {
	switch {
	case min > 0 && min <= 360:
		if min%60 == 0 {
			return "5h", fmt.Sprintf("%d horas", min/60)
		}
		return "5h", fmt.Sprintf("%d min", min)
	case min >= 1440*6 && min <= 1440*8:
		return "semana", "Semana"
	case min >= 1440:
		return "outro", fmt.Sprintf("%d dias", min/1440)
	}
	return "outro", "Janela"
}

// --- Claude ----------------------------------------------------------------------

type aaClaudeProf struct {
	Dir     string // CLAUDE_CONFIG_DIR (ou ~/.claude)
	JSON    string // .claude.json com o oauthAccount
	Profile string // "padrão" ou o nome da pasta sem o ponto
	TapName string // nome que o statusline usa em claude-limits-<nome>.json
	Where   string
	Default bool
}

// aaClaudeProfiles: os perfis de uma home. Pasta só vira perfil com .claude.json
// ou .credentials.json dentro (pasta de configuração compartilhada não conta).
func aaClaudeProfiles(home, where string) []aaClaudeProf {
	var out []aaClaudeProf
	def := aaClaudeProf{Dir: filepath.Join(home, ".claude"), JSON: filepath.Join(home, ".claude.json"), Profile: "padrão", TapName: "default", Where: where, Default: true}
	if !aaExists(def.JSON) {
		def.JSON = filepath.Join(def.Dir, ".claude.json")
	}
	if aaExists(def.JSON) || aaExists(filepath.Join(def.Dir, ".credentials.json")) {
		out = append(out, def)
	}
	seen := map[string]bool{}
	var dirs []string
	for _, pat := range []string{".claude-*", ".claude[0-9]*", "claude-*", "claude[0-9]*"} {
		m, _ := filepath.Glob(filepath.Join(home, pat))
		dirs = append(dirs, m...)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			continue
		}
		j := filepath.Join(d, ".claude.json")
		if !aaExists(j) && !aaExists(filepath.Join(d, ".credentials.json")) {
			continue
		}
		base := filepath.Base(d)
		// o statusline usa basename(CLAUDE_CONFIG_DIR) sem o primeiro caractere
		tap := base[1:]
		out = append(out, aaClaudeProf{Dir: d, JSON: j, Profile: strings.TrimPrefix(base, "."), TapName: tap, Where: where})
	}
	return out
}

type aaClaudeIdent struct {
	UUID, Email, Name, Plan string
	APIKey                  bool
}

func aaClaudeIdentity(p aaClaudeProf) aaClaudeIdent {
	var id aaClaudeIdent
	var j struct {
		OAuth *struct {
			UUID      string `json:"accountUuid"`
			Email     string `json:"emailAddress"`
			Display   string `json:"displayName"`
			Org       string `json:"organizationName"`
			PlanName  string `json:"planDisplayName"`
			OrgTier   string `json:"organizationRateLimitTier"`
			UserTier  string `json:"userRateLimitTier"`
			OrgType   string `json:"organizationType"`
			BillingTp string `json:"billingType"`
		} `json:"oauthAccount"`
		PrimaryAPIKey string `json:"primaryApiKey"`
	}
	if b := aaReadSmall(p.JSON, 64<<20); b != nil && json.Unmarshal(b, &j) == nil {
		if o := j.OAuth; o != nil {
			id.UUID, id.Email = o.UUID, o.Email
			id.Name = o.Display
			if id.Name == "" {
				id.Name = o.Org
			}
			tier := o.UserTier
			if tier == "" || tier == "default" {
				tier = o.OrgTier
			}
			id.Plan = aaPlanName(o.PlanName, tier, strings.TrimPrefix(o.OrgType, "claude_"))
		}
		if j.PrimaryAPIKey != "" && j.OAuth == nil {
			id.APIKey = true
		}
	}
	return id
}

// aaClaudeToken lê o access token no lugar (sem copiar). ok=false sem login.
func aaClaudeToken(dir string, now time.Time) (tok string, exp time.Time, sub, tier string, ok bool) {
	var c struct {
		O *struct {
			Access string `json:"accessToken"`
			Exp    int64  `json:"expiresAt"`
			Sub    string `json:"subscriptionType"`
			Tier   string `json:"rateLimitTier"`
		} `json:"claudeAiOauth"`
	}
	b := aaReadSmall(filepath.Join(dir, ".credentials.json"), 64<<10)
	if b == nil || json.Unmarshal(b, &c) != nil || c.O == nil || c.O.Access == "" {
		return "", time.Time{}, "", "", false
	}
	return c.O.Access, time.UnixMilli(c.O.Exp), c.O.Sub, c.O.Tier, true
}

// parseClaudeUsage: a resposta de /api/oauth/usage. five_hour null = a janela
// de 5 h ainda não começou (0%).
func parseClaudeUsage(b []byte, now int64) ([]aaWin, bool) {
	type w struct {
		Util   *float64 `json:"utilization"`
		Resets string   `json:"resets_at"`
	}
	var r map[string]json.RawMessage
	if json.Unmarshal(b, &r) != nil {
		return nil, false
	}
	if _, ok := r["five_hour"]; !ok {
		if _, ok := r["seven_day"]; !ok {
			return nil, false
		}
	}
	get := func(k string) *w {
		raw, ok := r[k]
		if !ok || string(raw) == "null" {
			return nil
		}
		var x w
		if json.Unmarshal(raw, &x) != nil || x.Util == nil {
			return nil
		}
		return &x
	}
	mk := func(key, label string, x *w) aaWin {
		out := aaWin{Key: key, Label: label}
		if x == nil {
			out.Idle = true
			return out
		}
		out.UsedPct = *x.Util
		if t, err := time.Parse(time.RFC3339Nano, x.Resets); err == nil {
			out.ResetsAt = t.Unix()
		}
		if out.ResetsAt > 0 && now >= out.ResetsAt {
			out.Expired, out.UsedPct = true, 0
		}
		return out
	}
	wins := []aaWin{mk("5h", "5 horas", get("five_hour")), mk("semana", "Semana", get("seven_day"))}
	for _, ex := range []struct{ k, l string }{{"seven_day_opus", "Semana (Opus)"}, {"seven_day_sonnet", "Semana (Sonnet)"}} {
		if x := get(ex.k); x != nil {
			wins = append(wins, mk("outro", ex.l, x))
		}
	}
	return wins, true
}

// aaFromUl: a janela do Medidor de limites no formato daqui.
func aaFromUl(key, label string, w *ulWin) aaWin {
	if w == nil {
		return aaWin{Key: key, Label: label, Idle: true}
	}
	return aaWin{Key: key, Label: label, UsedPct: w.UsedPct, ResetsAt: w.ResetsAt, Expired: w.Expired}
}

// estado por conta da API (intervalo mínimo e espera depois de erro)
type aaAPIState struct {
	last    time.Time // última tentativa
	until   time.Time // não tentar antes disso (429/erro)
	wins    []aaWin
	at      int64
	lastErr string
}

var aaAPI = struct {
	mu sync.Mutex
	m  map[string]*aaAPIState
}{m: map[string]*aaAPIState{}}

// aaClaudeAPI devolve as janelas da conta pela API, respeitando os intervalos.
// key identifica a conta (uuid ou pasta). Sem token válido devolve o motivo.
func aaClaudeAPI(key, dir string, now time.Time, force bool) (wins []aaWin, at int64, why string) {
	tok, exp, _, _, ok := aaClaudeToken(dir, now)
	if !ok {
		if runtime.GOOS == "darwin" {
			return nil, 0, "no Mac o login fica no Keychain; a cota vem do statusline quando a conta é usada"
		}
		return nil, 0, "sem login de conta Claude neste perfil (chave de API ou login nunca feito)"
	}
	src := aaAPISource{
		tool: "claude", logName: aaSafeKey(key), token: tok, fetch: aaFetch, parse: parseClaudeUsage,
		unauthorized: "a API recusou o login guardado: abra o Claude desta conta",
		forbidden:    "a API recusou o login guardado: abra o Claude desta conta",
	}
	if !exp.IsZero() && now.After(exp.Add(-30*time.Second)) {
		src.expired = "login vencido: abra o Claude desta conta para renovar"
	}
	return aaAPIRead(key, src, now, force)
}

// aaAPISource: o que muda de uma API de uso para outra.
type aaAPISource struct {
	tool, logName string // para o log (nunca o token nem algo derivado dele)
	token         string
	expired       string // não vazio: o login já venceu, nem consulta
	fetch         func(context.Context, string) (int, []byte, time.Duration, error)
	parse         func([]byte, int64) ([]aaWin, bool)
	unauthorized  string // motivo do 401
	forbidden     string // motivo do 403
}

// aaAPIRead consulta a API de uso respeitando o intervalo mínimo e a espera
// depois de erro; a última leitura boa continua valendo, junto com o motivo.
func aaAPIRead(key string, src aaAPISource, now time.Time, force bool) (wins []aaWin, at int64, why string) {
	aaAPI.mu.Lock()
	st := aaAPI.m[key]
	if st == nil {
		st = &aaAPIState{}
		aaAPI.m[key] = st
	}
	min := aaClaudeEvery
	if force {
		min = aaClaudeForce
	}
	cached := func() ([]aaWin, int64, string) {
		w, a, e := st.wins, st.at, st.lastErr
		return w, a, e
	}
	if now.Before(st.until) || (!st.last.IsZero() && now.Sub(st.last) < min) {
		w, a, e := cached()
		aaAPI.mu.Unlock()
		if w == nil && e == "" {
			e = "aguardando a próxima leitura"
		}
		return w, a, e
	}
	st.last = now
	aaAPI.mu.Unlock()

	if src.expired != "" {
		aaAPI.mu.Lock()
		st.lastErr = src.expired
		w, a, e := cached()
		aaAPI.mu.Unlock()
		return w, a, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	code, body, ra, err := src.fetch(ctx, src.token)
	aaAPI.mu.Lock()
	defer aaAPI.mu.Unlock()
	switch {
	case err != nil:
		st.until = now.Add(2 * time.Minute)
		st.lastErr = "sem conexão com a API de uso"
	case code == http.StatusTooManyRequests:
		if ra <= 0 {
			ra = aaBackoff
		}
		st.until = now.Add(ra)
		st.lastErr = fmt.Sprintf("a API de uso pediu para esperar (tenta de novo em %d min)", int((ra+time.Minute-1)/time.Minute))
	case code == http.StatusUnauthorized:
		st.until = now.Add(aaBackoff)
		st.lastErr = src.unauthorized
	case code == http.StatusForbidden:
		st.until = now.Add(aaBackoff)
		st.lastErr = src.forbidden
	case code != http.StatusOK:
		st.until = now.Add(aaBackoff)
		st.lastErr = fmt.Sprintf("a API de uso respondeu %d", code)
	default:
		if w, ok := src.parse(body, now.Unix()); ok {
			st.wins, st.at, st.lastErr = w, now.Unix(), ""
		} else {
			st.until = now.Add(aaBackoff)
			st.lastErr = "resposta da API de uso em formato desconhecido"
		}
	}
	if st.lastErr != "" {
		eventsLog.note("studio", "COTAS %s conta=%s erro=%q", src.tool, src.logName, st.lastErr)
	}
	w, a, e := cached()
	return w, a, e
}

// aaSafeKey: para o log, só o nome da pasta/uuid curto (nada de e-mail).
func aaSafeKey(k string) string {
	k = filepath.Base(k)
	if len(k) > 12 {
		k = k[:8]
	}
	return k
}

func aaClaudeAccounts(homes []aaHome, taps map[string]ulEntry, now time.Time, force bool) []aaAccount {
	var out []aaAccount
	usedTaps := map[string]bool{}
	byKey := map[string]int{}
	for _, h := range homes {
		for _, p := range aaClaudeProfiles(h.Path, h.Where) {
			id := aaClaudeIdentity(p)
			a := aaAccount{Tool: "claude", ID: "claude/" + p.Where + "/" + p.Profile, Profile: p.Profile, Where: p.Where, Email: id.Email, Name: id.Name, Plan: id.Plan, Active: p.Default && h.Primary}
			key := id.UUID
			if key == "" {
				key = p.Dir
			}
			if i, ok := byKey[key]; ok && id.UUID != "" {
				// mesma conta em outro lugar (Windows e WSL): um card só
				if !strings.Contains(out[i].Where, p.Where) {
					out[i].Where += ", " + p.Where
				}
				continue
			}
			var why string
			okTok := false
			if id.APIKey {
				why = "conta por chave de API: não tem janela de 5 h nem semanal"
			} else {
				var sub, tier string
				_, _, sub, tier, okTok = aaClaudeToken(p.Dir, now)
				if a.Plan == "" && okTok {
					a.Plan = aaPlanName("", tier, sub)
				}
				wins, at, w := aaClaudeAPI(key, p.Dir, now, force)
				if wins != nil {
					a.Windows, a.At, a.Source = wins, at, "API de uso da conta"
				}
				why = w
			}
			// statusline (Windows): vale se for mais novo que a API
			if h.Primary {
				if t, ok := taps[p.TapName]; ok {
					usedTaps[p.TapName] = true
					if t.At > a.At {
						a.Windows = []aaWin{aaFromUl("5h", "5 horas", t.Short), aaFromUl("semana", "Semana", t.Long)}
						a.At, a.Source = t.At, "statusline do Claude Code"
					}
				}
			}
			if a.Windows == nil {
				if why == "" {
					why = "ainda sem leitura"
				}
				a.NoData = why
				// sem token e sem statusline: perfil sem login nenhum (no Mac o
				// login fica no Keychain, então lá não dá para afirmar)
				a.NoLogin = !id.APIKey && !okTok && runtime.GOOS != "darwin"
			}
			a.Label = aaShortLabel(a.Profile, a.Email, "Claude")
			byKey[key] = len(out)
			out = append(out, a)
		}
	}
	// statusline de perfil que não achamos (CLAUDE_CONFIG_DIR fora da home)
	names := make([]string, 0, len(taps))
	for n := range taps {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if usedTaps[n] {
			continue
		}
		t := taps[n]
		out = append(out, aaAccount{Tool: "claude", ID: "claude/tap/" + n, Profile: n, Where: "Windows", Label: n,
			Windows: []aaWin{aaFromUl("5h", "5 horas", t.Short), aaFromUl("semana", "Semana", t.Long)}, At: t.At, Source: "statusline do Claude Code"})
	}
	return out
}

// --- Codex -----------------------------------------------------------------------

// aaJWTClaims decodifica só o meio do JWT (as claims públicas).
func aaJWTClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

func aaCodexIdentity(root string) (email, plan string, apiKey, logged bool) {
	var a struct {
		Mode   string  `json:"auth_mode"`
		Key    *string `json:"OPENAI_API_KEY"`
		Tokens *struct {
			ID string `json:"id_token"`
		} `json:"tokens"`
	}
	b := aaReadSmall(filepath.Join(root, "auth.json"), 256<<10)
	if b == nil || json.Unmarshal(b, &a) != nil {
		return "", "", false, false
	}
	if a.Tokens != nil && a.Tokens.ID != "" {
		if c := aaJWTClaims(a.Tokens.ID); c != nil {
			email, _ = c["email"].(string)
			if au, ok := c["https://api.openai.com/auth"].(map[string]any); ok {
				plan, _ = au["chatgpt_plan_type"].(string)
			}
		}
		return email, plan, false, true
	}
	if strings.EqualFold(a.Mode, "apikey") || (a.Key != nil && *a.Key != "") {
		return "", "", true, true
	}
	return "", "", false, false
}

func aaCodexAccounts(homes []aaHome, now time.Time) []aaAccount {
	var out []aaAccount
	byEmail := map[string]int{}
	for _, h := range homes {
		roots := []string{filepath.Join(h.Path, ".codex")}
		m, _ := filepath.Glob(filepath.Join(h.Path, ".codex-*"))
		sort.Strings(m)
		roots = append(roots, m...)
		for i, root := range roots {
			if st, err := os.Stat(root); err != nil || !st.IsDir() {
				continue
			}
			email, plan, apiKey, logged := aaCodexIdentity(root)
			e, ok := codexRootEntry(root, h.Where, now.Unix())
			if !logged && !ok {
				continue
			}
			prof := "padrão"
			if i > 0 {
				prof = strings.TrimPrefix(filepath.Base(root), ".")
			}
			a := aaAccount{Tool: "codex", ID: "codex/" + h.Where + "/" + prof, Profile: prof, Where: h.Where, Email: email, Plan: plan, Active: i == 0 && h.Primary}
			if ok {
				if a.Plan == "" {
					a.Plan = e.Plan
				}
				for _, w := range []*ulWin{e.Short, e.Long} {
					if w == nil {
						continue
					}
					k, l := aaWinLabel(w.WindowMin)
					a.Windows = append(a.Windows, aaFromUl(k, l, w))
				}
				a.At, a.Source = e.At, "sessões do Codex ("+h.Where+")"
			} else if apiKey {
				a.NoData = "conta por chave de API: o Codex não tem janela de uso"
			} else {
				a.NoData = "nenhuma sessão recente com limites: use o Codex desta conta uma vez"
			}
			if a.Plan != "" {
				a.Plan = strings.ToUpper(a.Plan[:1]) + a.Plan[1:]
			}
			a.Label = aaShortLabel(a.Profile, a.Email, "Codex")
			if email != "" {
				if j, dup := byEmail[email]; dup {
					if a.At > out[j].At {
						a.Where = out[j].Where + ", " + a.Where
						a.Active = a.Active || out[j].Active
						out[j] = a
					} else if !strings.Contains(out[j].Where, h.Where) {
						out[j].Where += ", " + h.Where
					}
					continue
				}
				byEmail[email] = len(out)
			}
			out = append(out, a)
		}
	}
	return out
}

// --- Cursor, Grok, Gemini (só identidade) ------------------------------------------

func aaCursorDB(home string) string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(home, "AppData", "Roaming", "Cursor", "User", "globalStorage", "state.vscdb")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb")
	}
	return filepath.Join(home, ".config", "Cursor", "User", "globalStorage", "state.vscdb")
}

// aaCursorDBIdentity lê só o e-mail e o plano do banco do editor (somente leitura).
func aaCursorDBIdentity(p string) (email, plan string) {
	if !aaExists(p) {
		return "", ""
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(p)+"?mode=ro&_pragma=busy_timeout(500)")
	if err != nil {
		return "", ""
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM ItemTable WHERE key IN ('cursorAuth/cachedEmail','cursorAuth/stripeMembershipType')`)
	if err != nil {
		return "", ""
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v any
		if rows.Scan(&k, &v) != nil {
			continue
		}
		s := ""
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		}
		if k == "cursorAuth/cachedEmail" {
			email = s
		} else {
			plan = s
		}
	}
	return email, plan
}

const aaCursorWhy = "o Cursor não grava a cota no PC; o uso do plano só aparece no painel do site (cursor.com)"
const aaGrokWhy = "o Grok não grava a cota no PC; ele avisa só quando o limite acaba"
const aaGeminiWhy = "o Gemini CLI não grava a cota no PC"

func aaOtherAccounts(h aaHome) []aaAccount {
	var out []aaAccount
	// Cursor: editor e cursor-agent (CLI) podem estar em contas diferentes
	emails := map[string]bool{}
	add := func(email, plan, prof string) {
		if email == "" || emails[email] {
			return
		}
		emails[email] = true
		a := aaAccount{Tool: "cursor", ID: "cursor/" + h.Where + "/" + prof, Profile: prof, Where: h.Where, Email: email, NoData: aaCursorWhy}
		if plan != "" && plan != "unknown" {
			a.Plan = strings.ToUpper(plan[:1]) + plan[1:]
		}
		a.Label = aaShortLabel("", email, "Cursor")
		out = append(out, a)
	}
	if h.Primary {
		e, p := aaCursorDBIdentity(aaCursorDB(h.Path))
		add(e, p, "editor")
	}
	var cli struct {
		Auth *struct {
			Email string `json:"email"`
		} `json:"authInfo"`
	}
	if b := aaReadSmall(filepath.Join(h.Path, ".cursor", "cli-config.json"), 1<<20); b != nil && json.Unmarshal(b, &cli) == nil && cli.Auth != nil {
		add(cli.Auth.Email, "", "cursor-agent")
	}
	if len(out) > 0 && h.Primary {
		out[0].Active = true
	}

	// Grok Build: ~/.grok/auth.json, um item por login
	var grok map[string]struct {
		Email string `json:"email"`
		First string `json:"first_name"`
	}
	if b := aaReadSmall(filepath.Join(h.Path, ".grok", "auth.json"), 256<<10); b != nil && json.Unmarshal(b, &grok) == nil {
		keys := make([]string, 0, len(grok))
		for k := range grok {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			g := grok[k]
			if g.Email == "" {
				continue
			}
			out = append(out, aaAccount{Tool: "grok", ID: "grok/" + h.Where + "/" + g.Email, Profile: "padrão", Where: h.Where, Email: g.Email, Name: g.First,
				Label: aaShortLabel("", g.Email, "Grok"), NoData: aaGrokWhy, Active: i == 0 && h.Primary})
		}
	}

	// Gemini CLI: ~/.gemini/google_accounts.json (só e-mails)
	var gem struct {
		Active string `json:"active"`
	}
	if b := aaReadSmall(filepath.Join(h.Path, ".gemini", "google_accounts.json"), 64<<10); b != nil && json.Unmarshal(b, &gem) == nil && gem.Active != "" {
		out = append(out, aaAccount{Tool: "gemini", ID: "gemini/" + h.Where + "/" + gem.Active, Profile: "padrão", Where: h.Where, Email: gem.Active,
			Label: aaShortLabel("", gem.Active, "Gemini"), NoData: aaGeminiWhy, Active: h.Primary})
	}
	return out
}

// --- OpenCode Go -------------------------------------------------------------------

var aaOpencodeURL = "https://opencode.ai/inference/go/v1/usage"

// aaOpencodeFetch busca a API de uso do OpenCode Go. Trocável nos testes.
var aaOpencodeFetch = func(ctx context.Context, key string) (int, []byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, aaOpencodeURL, nil)
	if err != nil {
		return 0, nil, 0, err
	}
	return aaDo(req, key)
}

// aaOpencodeKey: a chave do plano Go guardada pelo OpenCode; "" se não há.
func aaOpencodeKey(home string) string {
	var all map[string]json.RawMessage
	b := aaReadSmall(filepath.Join(home, ".local", "share", "opencode", "auth.json"), 256<<10)
	if b == nil || json.Unmarshal(b, &all) != nil {
		return ""
	}
	var c struct {
		Type string `json:"type"`
		Key  string `json:"key"`
	}
	if json.Unmarshal(all["opencode-go"], &c) != nil || c.Type != "api" {
		return ""
	}
	return strings.TrimSpace(c.Key)
}

// parseOpencodeUsage: a resposta de /inference/go/v1/usage. Janela que não veio
// (ou veio sem percentual) fica de fora; sem nenhuma, o formato é desconhecido.
func parseOpencodeUsage(b []byte, now int64) ([]aaWin, bool) {
	type meter struct {
		Status  string   `json:"status"`
		Percent *float64 `json:"percent"`
		Resets  string   `json:"resetsAt"`
	}
	var r struct {
		Usage struct {
			Rolling *meter `json:"rolling"`
			Weekly  *meter `json:"weekly"`
			Monthly *meter `json:"monthly"`
		} `json:"usage"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil, false
	}
	var wins []aaWin
	add := func(key, label string, m *meter) {
		if m == nil || m.Percent == nil {
			return
		}
		w := aaWin{Key: key, Label: label, UsedPct: *m.Percent, Limited: m.Status == "rate-limited"}
		if t, err := time.Parse(time.RFC3339Nano, m.Resets); err == nil {
			w.ResetsAt = t.Unix()
		}
		wins = append(wins, w)
	}
	add("5h", "5 horas", r.Usage.Rolling)
	add("semana", "Semana", r.Usage.Weekly)
	add("mes", "Mês", r.Usage.Monthly)
	return aaExpireWins(wins, now), len(wins) > 0
}

// aaExpireWins devolve uma cópia com as janelas que já renovaram marcadas: a
// leitura guardada pode ser antiga quando a API está em espera.
func aaExpireWins(wins []aaWin, now int64) []aaWin {
	out := append([]aaWin(nil), wins...)
	for i := range out {
		if w := &out[i]; w.ResetsAt > 0 && now >= w.ResetsAt {
			w.Expired, w.UsedPct, w.Limited = true, 0, false
		}
	}
	return out
}

// ocVaultID: a chave do OpenCode Go colada no Studio, no mesmo cofre das contas
// Claude guardadas (caTokens).
const ocVaultID = "opencode-go"

func ocStudioKey() string {
	k, err := caTokens.Get(ocVaultID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(k)
}

const (
	ocForbidden = "esta chave não tem assinatura Go ativa: confira em opencode.ai/console"
	ocRefused   = "chave recusada ou vencida: crie outra em opencode.ai/console"
)

// ocStateKey: o hash da chave só identifica o estado em memória.
func ocStateKey(key string) string {
	return fmt.Sprintf("opencode:%x", sha256.Sum256([]byte(key)))
}

// ocCard lê o uso da chave e devolve o cartão, sem dizer de onde ela veio.
func ocCard(key, logName, unauthorized string, now time.Time, force bool) aaAccount {
	wins, at, why := aaAPIRead(ocStateKey(key), aaAPISource{
		tool: "opencode", logName: logName, token: key, fetch: aaOpencodeFetch, parse: parseOpencodeUsage,
		unauthorized: unauthorized, forbidden: ocForbidden,
	}, now, force)
	a := aaAccount{Tool: "opencode", Profile: "padrão", NoData: why}
	if len(wins) > 0 {
		a.Windows, a.At, a.Source = aaExpireWins(wins, now.Unix()), at, "API de uso do OpenCode Go"
		for _, w := range a.Windows {
			if w.Limited {
				a.Status = "exhausted"
			}
		}
	}
	return a
}

// aaOpencodeAccounts: um cartão por chave do plano Go. Com uma chave guardada
// no Studio só ela conta. O auth.json não traz e-mail; com mais de uma chave, o
// rótulo diz de onde ela é.
func aaOpencodeAccounts(homes []aaHome, now time.Time, force bool) []aaAccount {
	if key := ocStudioKey(); key != "" {
		a := ocCard(key, "studio", ocRefused, now, force)
		a.ID, a.Label, a.Active = "opencode/studio", "OpenCode Go", true
		a.Stored, a.StoredID = true, ocVaultID
		for _, h := range homes {
			if aaOpencodeKey(h.Path) != key {
				continue
			}
			a.AlsoStored = true
			if a.Where == "" {
				a.Where = h.Where
			} else if !strings.Contains(a.Where, h.Where) {
				a.Where += ", " + h.Where
			}
		}
		return []aaAccount{a}
	}
	var out []aaAccount
	byKey := map[string]int{}
	for _, h := range homes {
		key := aaOpencodeKey(h.Path)
		if key == "" {
			continue
		}
		if i, ok := byKey[key]; ok {
			if !strings.Contains(out[i].Where, h.Where) {
				out[i].Where += ", " + h.Where
			}
			continue
		}
		place := h.Where
		if !h.Primary { // uma distro pode ter mais de um usuário
			place += "/" + filepath.Base(h.Path)
		}
		a := ocCard(key, strings.ReplaceAll(h.Where, " ", "-"), ocRefused+" e cole em Provedores de IA", now, force)
		a.ID, a.Where, a.Label, a.Active = "opencode/"+place, h.Where, place, h.Primary
		byKey[key] = len(out)
		out = append(out, a)
	}
	if len(out) == 1 {
		out[0].Label = "OpenCode Go"
	}
	return out
}

// ocConnect confere a chave na API de uso e só a guarda se for aceita; a mesma
// leitura já serve para o cartão.
func ocConnect(key string, now time.Time) error {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 512 || strings.ContainsFunc(key, func(r rune) bool { return r <= 0x20 || r >= 0x7f }) {
		return errors.New("cole a chave inteira, sem espaços")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	code, body, _, err := aaOpencodeFetch(ctx, key)
	switch {
	case err != nil: // sem o texto do erro
		return errors.New("sem conexão com o OpenCode; a chave não foi guardada")
	case code == http.StatusUnauthorized:
		return errors.New(ocRefused)
	case code == http.StatusForbidden:
		return errors.New(ocForbidden)
	case code == http.StatusTooManyRequests:
		return errors.New("o OpenCode pediu para esperar; tente de novo em alguns minutos")
	case code != http.StatusOK:
		return fmt.Errorf("o OpenCode respondeu %d; a chave não foi guardada", code)
	}
	wins, ok := parseOpencodeUsage(body, now.Unix())
	if !ok {
		return errors.New("resposta do OpenCode em formato desconhecido; a chave não foi guardada")
	}
	if err := caTokens.Set(ocVaultID, key); err != nil {
		return fmt.Errorf("não consegui guardar a chave: %w", err)
	}
	aaAPI.mu.Lock()
	aaAPI.m[ocStateKey(key)] = &aaAPIState{last: now, wins: wins, at: now.Unix()}
	aaAPI.mu.Unlock()
	eventsLog.note("studio", "CONTAS opencode chave guardada")
	return nil
}

func ocDisconnect() error {
	if ocStudioKey() == "" {
		return nil
	}
	if err := caTokens.Delete(ocVaultID); err != nil {
		return err
	}
	eventsLog.note("studio", "CONTAS opencode chave removida")
	return nil
}

// --- montagem ---------------------------------------------------------------------

type aaHome struct {
	Path    string
	Where   string
	Primary bool // a home deste sistema (Windows/Mac/Linux), não uma do WSL
}

// aaHomeOverride: só para teste visual (Studio isolado com contas simuladas).
func aaHomeOverride() string { return strings.TrimSpace(os.Getenv("BETHSTUDIO_AI_ACCOUNTS_HOME")) }

func aaHomes(now time.Time) []aaHome {
	if runtime.GOOS != "windows" || aaHomeOverride() != "" {
		return aaHomesIn(nil)
	}
	return aaHomesIn(limitsRunningDistros(now))
}

// aaHomesIn: a home deste sistema e as das distros dadas, que já estão ligadas.
func aaHomesIn(distros []string) []aaHome {
	where := map[string]string{"windows": "Windows", "darwin": "Mac"}[runtime.GOOS]
	if where == "" {
		where = "Linux"
	}
	if o := aaHomeOverride(); o != "" {
		return []aaHome{{o, where, true}}
	}
	var out []aaHome
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		out = append(out, aaHome{h, where, true})
	}
	if runtime.GOOS == "windows" {
		for _, d := range distros {
			if !safeDistroName(d) {
				continue
			}
			hs, _ := filepath.Glob(`\\wsl.localhost\` + d + `\home\*`)
			for _, h := range hs {
				out = append(out, aaHome{h, "WSL " + d, false})
			}
		}
	}
	return out
}

// aaStoredClaude: as contas Claude logadas no Studio. Trocável nos testes.
var aaStoredClaude = caSidebarAccounts

var aaToolOrder = map[string]int{"claude": 0, "codex": 1, "cursor": 2, "grok": 3, "gemini": 4, "opencode": 5}

func collectAIAccounts(homes []aaHome, tapDir string, now time.Time, force bool) aaResp {
	return collectAIAccountsWith(homes, tapDir, now, force, aaStoredClaude)
}

func collectAIAccountsWith(homes []aaHome, tapDir string, now time.Time, force bool, storedClaude func(bool) []aaAccount) aaResp {
	taps := map[string]ulEntry{}
	for _, e := range claudeTapEntries(tapDir, now.Unix()) {
		if e.Account != "" {
			taps[e.Account] = e
		}
	}
	r := aaResp{Now: now.Unix()}
	hidden := aaHiddenSet()
	r.Accounts = append(r.Accounts, aaMergeStored(aaDropHidden(aaClaudeAccounts(homes, taps, now, force), hidden), storedClaude(force))...)
	r.Accounts = append(r.Accounts, aaDropHidden(aaCodexAccounts(homes, now), hidden)...)
	idx := map[string]int{}
	for _, h := range homes {
		for _, a := range aaOtherAccounts(h) {
			if hidden[a.ID] {
				continue
			}
			// mesmo login no Windows e no WSL: um card só
			k := a.Tool + "/" + a.Email
			if i, ok := idx[k]; ok {
				if !strings.Contains(r.Accounts[i].Where, a.Where) {
					r.Accounts[i].Where += ", " + a.Where
				}
				continue
			}
			idx[k] = len(r.Accounts)
			r.Accounts = append(r.Accounts, a)
		}
	}
	r.Accounts = append(r.Accounts, aaDropHidden(aaOpencodeAccounts(homes, now, force), hidden)...)
	sort.SliceStable(r.Accounts, func(i, j int) bool {
		a, b := r.Accounts[i], r.Accounts[j]
		if aaToolOrder[a.Tool] != aaToolOrder[b.Tool] {
			return aaToolOrder[a.Tool] < aaToolOrder[b.Tool]
		}
		return a.Active && !b.Active
	})
	if r.Accounts == nil {
		r.Accounts = []aaAccount{}
	}
	return r
}

// --- mesma conta em dois lugares e perfis ocultos ------------------------------------

// aaEmailKey: o e-mail para comparar (sem espaços, minúsculo); "" se não parece e-mail.
func aaEmailKey(e string) string {
	e = strings.ToLower(strings.TrimSpace(e))
	at := strings.IndexByte(e, '@')
	if at <= 0 || at == len(e)-1 || strings.ContainsAny(e, " \t") {
		return ""
	}
	return e
}

// aaMergeStored junta cada conta guardada no Studio ao perfil detectado com o
// mesmo e-mail: um cartão só, com os dados da fonte válida mais nova e as duas
// origens. Perfil sem e-mail não junta; conta guardada sem par fica separada.
func aaMergeStored(prof, stored []aaAccount) []aaAccount {
	idx := map[string]int{}
	for i, a := range prof {
		if e := aaEmailKey(a.Email); e != "" {
			if _, ok := idx[e]; !ok {
				idx[e] = i
			}
		}
	}
	var rest []aaAccount
	for _, s := range stored {
		i, ok := idx[aaEmailKey(s.Email)]
		if aaEmailKey(s.Email) == "" || !ok || prof[i].StoredID != "" {
			rest = append(rest, s)
			continue
		}
		p := &prof[i]
		p.AlsoStored, p.StoredID, p.NoLogin = true, s.StoredID, false
		switch {
		case len(s.Windows) > 0 && (len(p.Windows) == 0 || s.At > p.At):
			p.Windows, p.At, p.Source, p.NoData, p.Status = s.Windows, s.At, s.Source, s.NoData, s.Status
			p.Pending = false
		case len(p.Windows) == 0 && s.Pending:
			p.Pending = true
		}
	}
	return append(prof, rest...)
}

// aaHiddenEntry: um perfil detectado que a pessoa tirou da lista. Nada do disco
// do perfil é apagado; só deixa de aparecer.
type aaHiddenEntry struct {
	ID    string `json:"id"`
	Tool  string `json:"tool"`
	Label string `json:"label"`
	Where string `json:"where,omitempty"`
	Email string `json:"email,omitempty"`
	At    int64  `json:"at"`
}

const aaHiddenFile = "ai-accounts-hidden.json"

var aaHiddenMu sync.Mutex

func aaHiddenPath() string { return filepath.Join(dataDir(), aaHiddenFile) }

func aaHiddenLoad() []aaHiddenEntry {
	var f struct {
		Hidden []aaHiddenEntry `json:"hidden"`
	}
	if b := aaReadSmall(aaHiddenPath(), 1<<20); b != nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.Hidden == nil {
		return []aaHiddenEntry{}
	}
	return f.Hidden
}

func aaHiddenSave(list []aaHiddenEntry) error {
	b, err := json.MarshalIndent(map[string]any{"hidden": list}, "", "  ")
	if err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Dir(aaHiddenPath()), 0o700)
	return writeDurable(aaHiddenPath(), b)
}

func aaHiddenSet() map[string]bool {
	aaHiddenMu.Lock()
	defer aaHiddenMu.Unlock()
	m := map[string]bool{}
	for _, h := range aaHiddenLoad() {
		m[h.ID] = true
	}
	return m
}

func aaDropHidden(list []aaAccount, hidden map[string]bool) []aaAccount {
	if len(hidden) == 0 {
		return list
	}
	out := list[:0]
	for _, a := range list {
		if !hidden[a.ID] {
			out = append(out, a)
		}
	}
	return out
}

func aaValidID(id string) bool {
	if id == "" || len(id) > 300 {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// aaHide tira da lista um perfil detectado (não uma conta guardada: essa se
// remove em /api/claude-accounts/remove).
func aaHide(a aaAccount, now time.Time) error {
	if a.Stored {
		return fmt.Errorf("conta guardada no Studio: use Remover")
	}
	aaHiddenMu.Lock()
	defer aaHiddenMu.Unlock()
	list := aaHiddenLoad()
	for _, h := range list {
		if h.ID == a.ID {
			return nil
		}
	}
	list = append(list, aaHiddenEntry{ID: a.ID, Tool: a.Tool, Label: a.Label, Where: a.Where, Email: a.Email, At: now.Unix()})
	return aaHiddenSave(list)
}

func aaUnhide(id string) error {
	aaHiddenMu.Lock()
	defer aaHiddenMu.Unlock()
	list := aaHiddenLoad()
	out := list[:0]
	for _, h := range list {
		if h.ID != id {
			out = append(out, h)
		}
	}
	return aaHiddenSave(out)
}

var aaState struct {
	mu   sync.Mutex
	at   time.Time
	resp aaResp
}

func cachedAIAccounts(now time.Time, force bool) aaResp {
	aaState.mu.Lock()
	defer aaState.mu.Unlock()
	if !force && !aaState.at.IsZero() && now.Sub(aaState.at) < aaCacheTTL {
		return aaState.resp
	}
	aaState.resp = collectAIAccounts(aaHomes(now), dataDir(), now, force)
	aaState.at = now
	for _, a := range aaState.resp.Accounts {
		if a.Pending { // leitura de conta guardada em andamento: a próxima pergunta relê
			aaState.at = time.Time{}
			break
		}
	}
	return aaState.resp
}

// aaInvalidate: a próxima pergunta relê tudo (depois de ocultar ou remover).
func aaInvalidate() {
	aaState.mu.Lock()
	aaState.at = time.Time{}
	aaState.mu.Unlock()
	panelForget() // o Painel do celular (phone_panel.go)
}

// aaFindCached: a conta pelo id na última resposta.
func aaFindCached(id string) (aaAccount, bool) {
	aaState.mu.Lock()
	defer aaState.mu.Unlock()
	for _, a := range aaState.resp.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return aaAccount{}, false
}

// serveAIAccountsHidden: /api/ai-accounts/hidden (GET), /hide e /unhide (POST
// {"id"}), /opencode/key (POST {"key"}) e /opencode/remove (POST). Só no computador.
func serveAIAccountsHidden(w http.ResponseWriter, r *http.Request, remoteKey string) {
	if remoteKey != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "contas de IA só no computador"})
		return
	}
	list := func() {
		aaHiddenMu.Lock()
		l := aaHiddenLoad()
		aaHiddenMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"hidden": l})
	}
	if r.URL.Path == "/api/ai-accounts/hidden" {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
			return
		}
		list()
		return
	}
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use POST application/json"})
		return
	}
	if op, ok := strings.CutPrefix(r.URL.Path, "/api/ai-accounts/opencode/"); ok {
		serveOpencodeKey(w, r, op)
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil || !aaValidID(body.ID) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conta inválida"})
		return
	}
	var err error
	if r.URL.Path == "/api/ai-accounts/hide" {
		a, ok := aaFindCached(body.ID)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conta não encontrada: atualize a lista"})
			return
		}
		err = aaHide(a, time.Now())
	} else {
		err = aaUnhide(body.ID)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	aaInvalidate()
	list()
}

// serveOpencodeKey guarda ou remove a chave do OpenCode Go e devolve a lista de
// contas já com o resultado. A chave nunca volta na resposta.
func serveOpencodeKey(w http.ResponseWriter, r *http.Request, op string) {
	var err error
	switch op {
	case "key":
		var body struct {
			Key string `json:"key"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			err = errors.New("JSON inválido")
		} else {
			err = ocConnect(body.Key, time.Now())
		}
	case "remove":
		err = ocDisconnect()
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	aaInvalidate()
	writeJSON(w, http.StatusOK, cachedAIAccounts(time.Now(), false))
}

func serveAIAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "use GET"})
		return
	}
	writeJSON(w, http.StatusOK, cachedAIAccounts(time.Now(), r.URL.Query().Get("refresh") == "1"))
}
