package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func aaWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func aaClaudeJSON(uuid, email, plan string) string {
	return `{"numStartups":3,"oauthAccount":{"accountUuid":"` + uuid + `","emailAddress":"` + email + `","displayName":"Fulano","planDisplayName":"` + plan + `"}}`
}

func aaCreds(exp time.Time) string {
	return `{"claudeAiOauth":{"accessToken":"tok-falso","refreshToken":"r-falso","expiresAt":` + itoa64(exp.UnixMilli()) + `,"subscriptionType":"max","rateLimitTier":"default_claude_max_5x"}}`
}

func itoa64(v int64) string { b, _ := json.Marshal(v); return string(b) }

func aaReset() {
	aaAPI.mu.Lock()
	aaAPI.m = map[string]*aaAPIState{}
	aaAPI.mu.Unlock()
}

const aaUsageBody = `{"five_hour":{"utilization":42.0,"resets_at":"2026-12-15T20:00:00+00:00"},"seven_day":{"utilization":91.0,"resets_at":"2026-12-17T08:00:00+00:00"},"seven_day_opus":null}`

func TestParseClaudeUsage(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC).Unix()
	w, ok := parseClaudeUsage([]byte(aaUsageBody), now)
	if !ok || len(w) != 2 || w[0].Key != "5h" || w[0].UsedPct != 42 || w[1].UsedPct != 91 || w[0].ResetsAt == 0 {
		t.Fatalf("%+v %v", w, ok)
	}
	// janela de 5 h que ainda não começou
	w, ok = parseClaudeUsage([]byte(`{"five_hour":null,"seven_day":{"utilization":10,"resets_at":"2026-12-17T08:00:00Z"},"seven_day_sonnet":{"utilization":5,"resets_at":"2026-12-17T08:00:00Z"}}`), now)
	if !ok || !w[0].Idle || w[0].UsedPct != 0 || len(w) != 3 || w[2].Label != "Semana (Sonnet)" {
		t.Fatalf("%+v", w)
	}
	// renovada desde a leitura
	w, _ = parseClaudeUsage([]byte(aaUsageBody), time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC).Unix())
	if !w[0].Expired || w[0].UsedPct != 0 || w[1].Expired {
		t.Fatalf("%+v", w)
	}
	for _, bad := range []string{``, `{}`, `[1]`, `{"error":"x"}`} {
		if _, ok := parseClaudeUsage([]byte(bad), now); ok {
			t.Fatalf("aceitou %q", bad)
		}
	}
}

func TestAAPlanAndLabel(t *testing.T) {
	if aaPlanName("", "default_claude_max_20x", "max") != "Max 20x" || aaPlanName("Ultra", "x", "") != "Ultra" || aaPlanName("", "", "pro") != "Pro" || aaPlanName("", "", "") != "" {
		t.Fatal("plano")
	}
	if aaShortLabel("claude-max1", "a@b.c", "Claude") != "claude-max1" || aaShortLabel("padrão", "rodrigo@x.com", "Claude") != "rodrigo" || aaShortLabel("padrão", "", "Grok") != "Grok" {
		t.Fatal("rótulo")
	}
	if k, l := aaWinLabel(300); k != "5h" || l != "5 horas" {
		t.Fatal(k, l)
	}
	if k, _ := aaWinLabel(10080); k != "semana" {
		t.Fatal(k)
	}
}

// Três contas Claude: uma com API, uma com login vencido mas statusline, uma
// sem nada. Mais Codex, Cursor CLI e Grok só com identidade.
func TestCollectAIAccountsSimulated(t *testing.T) {
	aaReset()
	home := t.TempDir()
	taps := t.TempDir()
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	aaWrite(t, filepath.Join(home, ".claude.json"), aaClaudeJSON("u1", "rodrigo@exemplo.com", "Max 20x"))
	aaWrite(t, filepath.Join(home, ".claude", ".credentials.json"), aaCreds(now.Add(time.Hour)))
	aaWrite(t, filepath.Join(home, ".claude-max1", ".claude.json"), aaClaudeJSON("u2", "trabalho@exemplo.com", ""))
	aaWrite(t, filepath.Join(home, ".claude-max1", ".credentials.json"), aaCreds(now.Add(-time.Hour)))
	aaWrite(t, filepath.Join(taps, "claude-limits-claude-max1.json"), `{"account":"claude-max1","ts":`+itoa64(now.Unix()-120)+`,"five_hour":{"used_percentage":77,"resets_at":`+itoa64(now.Unix()+3600)+`},"seven_day":null}`)
	aaWrite(t, filepath.Join(home, ".claude-pessoal", ".claude.json"), aaClaudeJSON("u3", "eu@pessoal.com", ""))
	aaWrite(t, filepath.Join(home, ".claude-shared", "settings.json"), `{}`) // não é perfil

	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"dev@openai-exemplo.com","https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`))
	aaWrite(t, filepath.Join(home, ".codex", "auth.json"), `{"auth_mode":"chatgpt","tokens":{"id_token":"h.`+claims+`.s","access_token":"x"}}`)
	day := filepath.Join(home, ".codex", "sessions", "2026", "11", "30")
	aaWrite(t, filepath.Join(day, "rollout-a.jsonl"), cxLine+"\n")
	aaWrite(t, filepath.Join(home, ".cursor", "cli-config.json"), `{"authInfo":{"email":"cursor@exemplo.com","userId":1}}`)
	aaWrite(t, filepath.Join(home, ".grok", "auth.json"), `{"https://auth.x.ai::id":{"key":"segredo","email":"grok@exemplo.com","first_name":"Rod"}}`)

	var calls int32
	old := aaFetch
	defer func() { aaFetch = old }()
	aaFetch = func(_ context.Context, tok string) (int, []byte, time.Duration, error) {
		atomic.AddInt32(&calls, 1)
		if tok != "tok-falso" {
			t.Errorf("token %q", tok)
		}
		return 200, []byte(aaUsageBody), 0, nil
	}
	r := collectAIAccounts([]aaHome{{home, "Windows", true}}, taps, now, false)
	byID := map[string]aaAccount{}
	for _, a := range r.Accounts {
		byID[a.ID] = a
	}
	def := byID["claude/Windows/padrão"]
	if !def.Active || def.Email != "rodrigo@exemplo.com" || def.Plan != "Max 20x" || len(def.Windows) != 2 || def.Windows[1].UsedPct != 91 || def.NoData != "" || def.Label != "rodrigo" {
		t.Fatalf("padrão %+v", def)
	}
	m1 := byID["claude/Windows/claude-max1"]
	if m1.Active || m1.Source != "statusline do Claude Code" || m1.Windows[0].UsedPct != 77 || !m1.Windows[1].Idle || m1.Plan != "Max 5x" {
		t.Fatalf("max1 %+v", m1)
	}
	p := byID["claude/Windows/claude-pessoal"]
	if p.Windows != nil || !strings.Contains(p.NoData, "sem login de conta Claude") {
		t.Fatalf("pessoal %+v", p)
	}
	if _, ok := byID["claude/Windows/claude-shared"]; ok {
		t.Fatal("pasta compartilhada virou conta")
	}
	cx := byID["codex/Windows/padrão"]
	if cx.Email != "dev@openai-exemplo.com" || cx.Plan != "Plus" || len(cx.Windows) != 2 || cx.Windows[0].Key != "5h" {
		t.Fatalf("codex %+v", cx)
	}
	var cur, grok aaAccount
	for _, a := range r.Accounts {
		switch a.Tool {
		case "cursor":
			cur = a
		case "grok":
			grok = a
		}
	}
	if cur.Email != "cursor@exemplo.com" || cur.NoData == "" || grok.Email != "grok@exemplo.com" || grok.NoData == "" {
		t.Fatalf("cursor %+v grok %+v", cur, grok)
	}
	if r.Accounts[0].Tool != "claude" || !r.Accounts[0].Active {
		t.Fatal("ordem", r.Accounts[0])
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("chamadas à API", calls)
	}
	// nenhum token no JSON da resposta
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "tok-falso") || strings.Contains(string(b), "segredo") {
		t.Fatal("token vazou na resposta")
	}
	// segunda leitura logo depois: não chama a API de novo
	collectAIAccounts([]aaHome{{home, "Windows", true}}, taps, now.Add(time.Minute), false)
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatal("martelou a API", calls)
	}
	// "Atualizar" depois de 45 s chama
	collectAIAccounts([]aaHome{{home, "Windows", true}}, taps, now.Add(2*time.Minute), true)
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatal("refresh não chamou", calls)
	}
}

func TestAAClaudeAPIBackoff(t *testing.T) {
	aaReset()
	dir := t.TempDir()
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	aaWrite(t, filepath.Join(dir, ".credentials.json"), aaCreds(now.Add(time.Hour)))
	var calls int32
	old := aaFetch
	defer func() { aaFetch = old }()
	aaFetch = func(context.Context, string) (int, []byte, time.Duration, error) {
		atomic.AddInt32(&calls, 1)
		return 429, nil, 20 * time.Minute, nil
	}
	w, _, why := aaClaudeAPI("k", dir, now, false)
	if w != nil || !strings.Contains(why, "esperar") || !strings.Contains(why, "20 min") {
		t.Fatal(w, why)
	}
	// mesmo forçando, respeita o Retry-After
	aaClaudeAPI("k", dir, now.Add(5*time.Minute), true)
	if calls != 1 {
		t.Fatal("ignorou Retry-After", calls)
	}
	aaClaudeAPI("k", dir, now.Add(21*time.Minute), true)
	if calls != 2 {
		t.Fatal("não tentou depois da espera", calls)
	}
	// login vencido: não chama
	aaReset()
	aaWrite(t, filepath.Join(dir, ".credentials.json"), aaCreds(now.Add(-time.Minute)))
	_, _, why = aaClaudeAPI("k", dir, now, false)
	if !strings.Contains(why, "vencido") || calls != 2 {
		t.Fatal(why, calls)
	}
}

func TestAACodexAPIKeyAndDuplicates(t *testing.T) {
	h1, h2 := t.TempDir(), t.TempDir()
	aaWrite(t, filepath.Join(h1, ".codex-chave", "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"sk-falsa"}`)
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"x@y.z"}`))
	for _, h := range []string{h1, h2} {
		aaWrite(t, filepath.Join(h, ".codex", "auth.json"), `{"tokens":{"id_token":"a.`+claims+`.b"}}`)
	}
	got := aaCodexAccounts([]aaHome{{h1, "Windows", true}, {h2, "WSL Ubuntu", false}}, time.Now())
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if got[0].Where != "Windows, WSL Ubuntu" || got[0].NoData == "" {
		t.Fatalf("duplicada %+v", got[0])
	}
	if got[1].Profile != "codex-chave" || !strings.Contains(got[1].NoData, "chave de API") {
		t.Fatalf("chave %+v", got[1])
	}
}

// Mesma conta como perfil detectado e como conta guardada no Studio: um cartão
// só, com os dados válidos mais novos e as duas origens. Perfil sem login fica
// marcado para o rodapé recolhido; perfil oculto some e a conta guardada do
// mesmo e-mail volta a aparecer sozinha.
func TestAAMergeStoredAndHide(t *testing.T) {
	aaReset()
	t.Setenv("BETHSTUDIO_DATA_DIR", t.TempDir())
	home := t.TempDir()
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	// padrão: login válido (API responde)
	aaWrite(t, filepath.Join(home, ".claude.json"), aaClaudeJSON("u1", "Dev@Exemplo.com", "Max 20x"))
	aaWrite(t, filepath.Join(home, ".claude", ".credentials.json"), aaCreds(now.Add(time.Hour)))
	// claude-max3: login vencido, sem statusline
	aaWrite(t, filepath.Join(home, ".claude-max3", ".claude.json"), aaClaudeJSON("u3", "claude3@exemplo.com", ""))
	aaWrite(t, filepath.Join(home, ".claude-max3", ".credentials.json"), aaCreds(now.Add(-time.Hour)))
	// claude-muse: sem login nenhum
	aaWrite(t, filepath.Join(home, ".claude-muse", ".claude.json"), `{"numStartups":1}`)

	old, oldStored := aaFetch, aaStoredClaude
	defer func() { aaFetch, aaStoredClaude = old, oldStored }()
	aaFetch = func(context.Context, string) (int, []byte, time.Duration, error) {
		return 200, []byte(aaUsageBody), 0, nil
	}
	stored := func(id, nick string, at int64) aaAccount {
		a := aaAccount{Tool: "claude", ID: "claude/studio/" + id, Profile: nick, Where: "guardada no Studio", Label: nick, Stored: true, StoredID: id, Email: nick,
			Windows: []aaWin{{Key: "5h", Label: "5 horas", UsedPct: 10}, {Key: "semana", Label: "Semana", UsedPct: 20}}, At: at, Source: "chamada mínima do Claude Code"}
		return a
	}
	aaStoredClaude = func(bool) []aaAccount {
		return []aaAccount{
			stored("aaaaaaaaaaaaaaaa", "dev@exemplo.com", now.Unix()-3600),   // mais velha que a API do perfil
			stored("bbbbbbbbbbbbbbbb", "CLAUDE3@exemplo.com", now.Unix()-60), // perfil vencido: vale a guardada
			{Tool: "claude", ID: "claude/studio/cccccccccccccccc", Label: "trabalho", Stored: true, StoredID: "cccccccccccccccc", NoData: "lendo o uso…"},
		}
	}
	collect := func() map[string]aaAccount {
		r := collectAIAccounts([]aaHome{{home, "Windows", true}}, t.TempDir(), now, false)
		m := map[string]aaAccount{}
		for _, a := range r.Accounts {
			m[a.ID] = a
		}
		if len(m) != len(r.Accounts) {
			t.Fatalf("ids repetidos %+v", r.Accounts)
		}
		return m
	}
	m := collect()
	if len(m) != 4 {
		t.Fatalf("esperava 4 cartões, veio %d: %+v", len(m), m)
	}
	def := m["claude/Windows/padrão"]
	if !def.AlsoStored || def.StoredID != "aaaaaaaaaaaaaaaa" || def.Source != "API de uso da conta" || def.Windows[1].UsedPct != 91 || !def.Active {
		t.Fatalf("padrão %+v", def)
	}
	m3 := m["claude/Windows/claude-max3"]
	if !m3.AlsoStored || m3.StoredID != "bbbbbbbbbbbbbbbb" || m3.Source != "chamada mínima do Claude Code" || m3.Windows[0].UsedPct != 10 || m3.NoData != "" || m3.NoLogin {
		t.Fatalf("max3 %+v", m3)
	}
	muse := m["claude/Windows/claude-muse"]
	if !muse.NoLogin || muse.AlsoStored {
		t.Fatalf("muse %+v", muse)
	}
	if s := m["claude/studio/cccccccccccccccc"]; !s.Stored || s.AlsoStored {
		t.Fatalf("guardada sem e-mail %+v", s)
	}

	// ocultar: só perfil detectado; conta guardada recusa
	if err := aaHide(m["claude/studio/cccccccccccccccc"], now); err == nil {
		t.Fatal("ocultou conta guardada")
	}
	for _, id := range []string{"claude/Windows/claude-muse", "claude/Windows/claude-max3"} {
		if err := aaHide(m[id], now); err != nil {
			t.Fatal(err)
		}
	}
	_ = aaHide(m["claude/Windows/claude-muse"], now) // repetido não duplica
	if l := aaHiddenLoad(); len(l) != 2 || l[0].Label != "claude-muse" || l[1].Email != "claude3@exemplo.com" {
		t.Fatalf("ocultos %+v", l)
	}
	m = collect()
	if _, ok := m["claude/Windows/claude-muse"]; ok {
		t.Fatal("perfil oculto apareceu")
	}
	if _, ok := m["claude/Windows/claude-max3"]; ok {
		t.Fatal("perfil oculto apareceu")
	}
	if s, ok := m["claude/studio/bbbbbbbbbbbbbbbb"]; !ok || !s.Stored {
		t.Fatalf("a conta guardada do perfil oculto sumiu: %+v", m)
	}
	// mostrar de novo
	if err := aaUnhide("claude/Windows/claude-muse"); err != nil {
		t.Fatal(err)
	}
	m = collect()
	if _, ok := m["claude/Windows/claude-muse"]; !ok {
		t.Fatal("mostrar de novo não voltou o perfil")
	}
	if l := aaHiddenLoad(); len(l) != 1 {
		t.Fatalf("ocultos %+v", l)
	}
}

func TestAAEmailKey(t *testing.T) {
	for in, want := range map[string]string{" Dev@Exemplo.com ": "dev@exemplo.com", "trabalho": "", "@x": "", "a@": "", "a b@c.d": ""} {
		if got := aaEmailKey(in); got != want {
			t.Fatalf("%q → %q, queria %q", in, got, want)
		}
	}
}
