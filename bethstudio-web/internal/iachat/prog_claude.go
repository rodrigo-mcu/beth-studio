package iachat

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Claude Code em modo não interativo, com entrada e saída em stream JSON (code.claude.com/docs/en/headless e
// .../agent-sdk). Serve à conta logada e aos provedores do Claude Studio.

// chatPrompt: a única instrução do Studio. Sem ela, o programa usaria a dele, de programação.
const chatPrompt = "Esta é uma conversa de texto com uma pessoa, num aplicativo de celular. Responda no idioma dela. " +
	"Você não tem ferramentas, nem acesso a arquivos, terminais, internet ou projetos. Trate o texto como conversa, e não como tarefa de programação num computador."

// ClaudeArgs: conversa pura. Cada opção fecha uma porta, e as que se repetem são de propósito: a pessoa pode
// ter outra versão do programa. Conferido no 2.1.358 com um provedor de mentira que pede ferramentas à força.
//
//	--tools ""                 nenhuma ferramenta embutida
//	--strict-mcp-config        nenhum servidor MCP
//	--setting-sources ""       nenhum settings.json (permissões, hooks, env)
//	--safe-mode                sem CLAUDE.md, skills, plugins, hooks, agentes
//	--disable-slash-commands   sem comandos
//	--no-session-persistence   nada gravado: não aparece no /resume nem no Studio
//
// --bare não serve: ele ignora o login da assinatura.
func ClaudeArgs(model, effort string) []string {
	a := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--no-session-persistence", "--tools", "", "--strict-mcp-config", "--setting-sources", "", "--safe-mode", "--disable-slash-commands",
		"--no-chrome", "--permission-mode", "dontAsk", "--permission-prompts", "none", "--system-prompt", chatPrompt}
	if model != "" {
		a = append(a, "--model", model)
	}
	if effort != "" {
		a = append(a, "--effort", effort)
	}
	return a
}

// ClaudeEnv: o que vai além do ambiente limpo. CLAUDE_CODE_DISABLE_ATTACHMENTS é o que impede um "@arquivo"
// escrito na mensagem de ler o arquivo do PC: isso não passa por ferramenta.
func ClaudeEnv() []string {
	return []string{"CLAUDE_CODE_DISABLE_ATTACHMENTS=1", "CLAUDE_CODE_DISABLE_CLAUDE_MDS=1", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1", "DISABLE_TELEMETRY=1"}
}

type claudeModel struct {
	Value    string   `json:"value"`
	Resolved string   `json:"resolvedModel"`
	Name     string   `json:"displayName"`
	About    string   `json:"description"`
	Effort   bool     `json:"supportsEffort"`
	Levels   []string `json:"supportedEffortLevels"`
}

type claudeHello struct {
	Models  []claudeModel `json:"models"`
	Account struct {
		Plan     string `json:"subscriptionType"`
		Provider string `json:"apiProvider"`
	} `json:"account"`
}

// claudeHi: a apresentação do programa, com a conta e os modelos. Não gasta cota.
func claudeHi(ctx context.Context, p *proc) (h claudeHello, err error) {
	if err := p.send([]byte(`{"type":"control_request","request_id":"beth-1","request":{"subtype":"initialize"}}`)); err != nil {
		return h, err
	}
	for {
		b, err := p.next(ctx)
		if err != nil {
			return h, err
		}
		var m struct {
			Type     string `json:"type"`
			Response struct {
				ID   string      `json:"request_id"`
				Kind string      `json:"subtype"`
				Body claudeHello `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(b, &m) != nil || m.Type != "control_response" || m.Response.ID != "beth-1" {
			continue
		}
		if m.Response.Kind != "success" {
			return h, &progError{"versao", "A versão do Claude Code neste PC não conversa com o Beth Studio. Atualize-o e tente de novo."}
		}
		return m.Response.Body, nil
	}
}

func (h claudeHello) signedIn() bool {
	return h.Account.Plan != "" && (h.Account.Provider == "" || h.Account.Provider == "firstParty")
}

var errClaudeLogin = &progError{"entrar", "O Claude Code deste PC está sem login de assinatura. Abra o Claude no PC e entre na sua conta."}

type claudeTalker struct{ prov *Provider }

func (t *claudeTalker) open(ctx context.Context, p *proc) error {
	h, err := claudeHi(ctx, p)
	if err == nil && t.prov.src.Kind == KindPlan && !h.signedIn() {
		return errClaudeLogin // nunca cair numa chave de API sem a pessoa saber
	}
	return err
}

// claudeText: a mensagem como vai ao programa. Ao retomar, o que já foi dito vai junto.
func claudeText(hist []turn, fresh bool) string {
	last := hist[len(hist)-1].text
	if !fresh || len(hist) == 1 {
		if strings.HasPrefix(strings.TrimSpace(last), "/") { // no começo, a barra seria um comando do programa
			return "Mensagem:\n" + last
		}
		return last
	}
	type line struct {
		Who  string `json:"quem"`
		Text string `json:"texto"`
	}
	var old []line
	for _, h := range hist[:len(hist)-1] {
		who := "você"
		if h.user {
			who = "pessoa"
		}
		old = append(old, line{who, h.text})
	}
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(old)
	return "Esta conversa já estava em andamento. O que foi dito até aqui, em JSON (\"você\" é você):\n\n" + b.String() +
		"\nContinue a conversa, sem comentar este resumo. A nova mensagem da pessoa:\n\n" + last
}

func (t *claudeTalker) ask(ctx context.Context, p *proc, hist []turn, fresh bool, onText func(string)) outcome {
	name := t.prov.Name
	var msg struct {
		Type    string `json:"type"`
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		Parent  *string `json:"parent_tool_use_id"`
		Session string  `json:"session_id"`
	}
	msg.Type, msg.Message.Role, msg.Message.Content = "user", "user", claudeText(hist, fresh)
	b, _ := json.Marshal(msg)
	r := reader{p: t.prov, onText: onText}
	if err := p.send(b); err != nil && ctx.Err() == nil {
		return progCut(err, name, false)
	}
	var q quota
	rejected := false
	kind, why := "", ""
	for {
		b, err := p.line(ctx)
		if err != nil {
			return progCut(err, name, r.any)
		}
		var ev struct {
			Type    string            `json:"type"`
			Sub     string            `json:"subtype"`
			Event   json.RawMessage   `json:"event"`
			Parent  *string           `json:"parent_tool_use_id"`
			Tools   []json.RawMessage `json:"tools"`
			MCP     []json.RawMessage `json:"mcp_servers"`
			Error   string            `json:"error"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
			Limit struct {
				Status string `json:"status"`
				Resets int64  `json:"resetsAt"`
				Type   string `json:"rateLimitType"` // five_hour, seven_day, seven_day_opus…
			} `json:"rate_limit_info"`
			IsError bool   `json:"is_error"`
			Result  string `json:"result"`
			Status  int    `json:"api_error_status"`
		}
		if json.Unmarshal(b, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "system":
			if ev.Sub == "init" && len(ev.Tools)+len(ev.MCP) > 0 {
				// uma versão que ignora as opções: melhor não conversar do que conversar com ferramentas
				p.close()
				return outcome{state: StFailed, code: "programa", msg: "O Claude Code deste PC abriu com ferramentas ligadas, e a conversa foi encerrada. Atualize-o e tente de novo."}
			}
		case "stream_event":
			if ev.Parent == nil {
				r.anthropic(ev.Event, "")
			}
		case "rate_limit_event":
			if rejected = ev.Limit.Status == "rejected"; rejected {
				q.week = strings.HasPrefix(ev.Limit.Type, "seven_day")
				q.model = strings.HasPrefix(ev.Limit.Type, "seven_day_")
				if ev.Limit.Resets > 0 {
					q.until = time.Unix(ev.Limit.Resets, 0)
				}
			}
		case "assistant":
			for _, c := range ev.Message.Content {
				if c.Type == "tool_use" {
					p.close()
					return outcome{state: StInterrupted, code: "programa", msg: "O modelo tentou usar uma ferramenta, e a conversa foi encerrada. Nada foi executado."}
				}
				if ev.Error != "" && c.Type == "text" {
					why = c.Text
				}
			}
			if ev.Error != "" {
				kind = ev.Error
			}
		case "result":
			if !ev.IsError && kind == "" && ev.Sub == "success" {
				o := r.done()
				if o.usage == nil {
					o.usage = &usage{}
				}
				return *o
			}
			return t.failed(kind, firstOf(why, ev.Result), ev.Status, rejected, q, r.any)
		}
	}
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// failed: o motivo do programa (agent-sdk/typescript, SDKAssistantMessageError) nas palavras do app.
func (t *claudeTalker) failed(kind, text string, status int, rejected bool, q quota, started bool) outcome {
	name, plan := t.prov.Name, t.prov.src.Kind == KindPlan
	o := outcome{state: StFailed}
	if started {
		o.state = StInterrupted
	}
	set := func(code, msg string) outcome { o.code, o.msg = code, msg; return o }
	e := apiError{Message: text}
	switch {
	case plan && (rejected || e.has("hit your", "limit reached") || ((kind == "rate_limit" || status == 429) && e.has("limit"))):
		// "You've hit your weekly limit · resets Jan 6, 9pm": o texto vale quando o aviso não veio antes
		q.week = q.week || e.has("weekly")
		q.model = q.model || modelLimitRe.MatchString(text)
		if q.until.IsZero() {
			q.until = resetsAt(text, time.Now())
		}
		return quotaOutcome(t.prov, q, started)
	case kind == "authentication_failed" || kind == "oauth_org_not_allowed" || status == 401:
		if plan {
			return set(errClaudeLogin.code, "O login do Claude neste PC venceu ou foi recusado. Abra o Claude no PC e entre de novo.")
		}
		return set("chave", name+" recusou a chave guardada no PC. Confira em Configurações → Claude Studio.")
	case kind == "account_on_hold":
		return set("conta", "A conta em "+name+" está suspensa. Veja no site.")
	case kind == "billing_error" || status == 402 || e.noMoney():
		return set("saldo", "Sem saldo ou no limite de gasto em "+name+".")
	case kind == "rate_limit" || status == 429:
		return set("muitos_pedidos", name+" pediu para esperar: muitos pedidos agora.")
	case kind == "overloaded" || status == 529:
		return set("sobrecarga", name+" está sobrecarregado agora.")
	case kind == "model_not_found" || status == 404:
		return set("modelo", name+" não tem este modelo para a sua conta.")
	case e.tooLong() || e.has("prompt is too long"):
		return set("conversa_longa", "A conversa ficou grande demais para "+name+".")
	case kind == "server_error" || status >= 500:
		return set("servidor", name+" deu erro no servidor.")
	}
	return set("provedor_erro", strings.TrimSpace(name+" não respondeu. "+scrub(text, "")))
}
