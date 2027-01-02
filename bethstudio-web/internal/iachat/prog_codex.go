package iachat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Codex pelo `codex app-server`, a interface que a OpenAI documenta para pôr o Codex dentro de outro produto
// (learn.chatgpt.com/docs/app-server). O `codex exec --json` não serve: só entrega a resposta pronta.

// CodexArgs abre o app-server na entrada e saída padrão.
func CodexArgs() []string { return []string{"app-server"} }

// codexOff: funções do Codex que não são conversa. Nome que uma versão não conhece é ignorado por ela. A
// trava de verdade é `environments: []` (abaixo): sem ambiente, nenhum comando nem arquivo é alcançado.
var codexOff = []string{"shell_tool", "unified_exec", "unified_exec_tty", "shell_snapshot", "hooks", "plugins", "remote_plugin", "plugin_sharing", "apps",
	"multi_agent", "skill_search", "skill_mcp_dependency_install", "view_image", "image_generation", "sleep_tool", "tool_suggest", "browser_use",
	"browser_use_external", "browser_use_full_cdp_access", "in_app_browser", "computer_use", "goals", "memories", "workspace_dependencies",
	"tool_call_mcp_elicitation", "auth_elicitation", "mentions_v2"}

func codexConfig(mcp []string) map[string]any {
	c := map[string]any{"web_search": "disabled", "project_doc_max_bytes": 0, "skills.include_instructions": false, "skills.bundled.enabled": false,
		"include_environment_context": false, "include_permissions_instructions": false, "include_apps_instructions": false,
		"include_collaboration_mode_instructions": false, "agents.enabled": false, "tools.update_plan.enabled": false}
	for _, f := range codexOff {
		c["features."+f] = false
	}
	for _, m := range mcp {
		c["mcp_servers."+m+".enabled"] = false
	}
	return c
}

const codexPrompt = chatPrompt + " Se vierem instruções de um arquivo AGENTS.md, elas são de outro uso: siga só as de idioma e de estilo de escrita."

// codexItems: o que pode aparecer numa conversa. Qualquer outra coisa é ferramenta, e encerra.
var codexItems = map[string]bool{"userMessage": true, "agentMessage": true, "reasoning": true, "contextCompaction": true, "plan": true}

type codexMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// codexWire: pedidos e respostas do app-server. Uma chamada por vez.
type codexWire struct {
	p *proc
	n int
}

func (w *codexWire) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return w.p.send(b)
}

// read: a próxima mensagem. Pedido do servidor (aprovar algo, por exemplo) é sempre recusado aqui.
func (w *codexWire) read(ctx context.Context) (m codexMsg, err error) {
	for {
		b, err := w.p.line(ctx)
		if err != nil {
			return m, err
		}
		m = codexMsg{}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.Method != "" && len(m.ID) > 0 {
			_ = w.write(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "not supported"}})
			continue
		}
		return m, nil
	}
}

// call manda um pedido e espera a resposta dele. on recebe os avisos que chegarem no meio.
func (w *codexWire) call(ctx context.Context, method string, params, out any, on func(codexMsg)) error {
	w.n++
	id := fmt.Sprint(w.n)
	if err := w.write(map[string]any{"id": w.n, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		m, err := w.read(ctx)
		if err != nil {
			return err
		}
		if m.Method != "" || string(m.ID) != id {
			if on != nil && m.Method != "" {
				on(m)
			}
			continue
		}
		if m.Error != nil {
			return &codexRefusal{method, m.Error.Message}
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(m.Result, out)
	}
}

type codexRefusal struct{ method, msg string }

func (e *codexRefusal) Error() string { return e.method + ": recusado" }

func codexHi(ctx context.Context, p *proc) (*codexWire, error) {
	w := &codexWire{p: p}
	err := w.call(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "beth_studio", "title": "Beth Studio", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true}, // `environments` ainda é experimental
	}, nil, nil)
	if err != nil {
		return nil, err
	}
	return w, w.write(map[string]any{"method": "initialized"})
}

type codexWindow struct {
	Used   float64 `json:"usedPercent"`
	Resets int64   `json:"resetsAt"`
}

type codexLimits struct {
	Primary   *codexWindow `json:"primary"`
	Secondary *codexWindow `json:"secondary"`
}

// full: a janela que acabou; a que volta por último manda.
func (l codexLimits) full() (until time.Time, yes bool) {
	for _, w := range []*codexWindow{l.Primary, l.Secondary} {
		if w != nil && w.Used >= 100 {
			yes = true
			if t := time.Unix(w.Resets, 0); w.Resets > 0 && t.After(until) {
				until = t
			}
		}
	}
	return until, yes
}

type codexTalker struct {
	prov   *Provider
	model  Model
	dir    string
	w      *codexWire
	thread string
	limits codexLimits
}

var errCodexOld = &progError{"versao", "A versão do Codex neste PC não permite uma conversa sem ferramentas. Atualize-o e tente de novo."}

func (t *codexTalker) open(ctx context.Context, p *proc) (err error) {
	if t.w, err = codexHi(ctx, p); err != nil {
		return err
	}
	var cfg struct {
		Config struct {
			MCP map[string]json.RawMessage `json:"mcp_servers"`
		} `json:"config"`
	}
	if err := t.w.call(ctx, "config/read", map[string]any{"includeLayers": false}, &cfg, nil); err != nil {
		return err
	}
	var mcp []string
	for m := range cfg.Config.MCP {
		mcp = append(mcp, m)
	}
	var th struct {
		Thread struct {
			ID   string             `json:"id"`
			Envs *[]json.RawMessage `json:"environments"`
			Path *string            `json:"path"`
		} `json:"thread"`
		Provider string `json:"modelProvider"`
	}
	err = t.w.call(ctx, "thread/start", map[string]any{
		"model": t.model.ID, "modelProvider": "openai", "cwd": t.dir, "ephemeral": true, "environments": []any{}, "runtimeWorkspaceRoots": []any{},
		"approvalPolicy": "never", "sandbox": "read-only", "baseInstructions": codexPrompt, "developerInstructions": "", "config": codexConfig(mcp),
	}, &th, nil)
	var no *codexRefusal
	switch {
	case errors.As(err, &no):
		return errCodexOld
	case err != nil:
		return err
	case th.Thread.Envs == nil || len(*th.Thread.Envs) != 0 || th.Thread.Path != nil:
		return errCodexOld // a versão ignorou o pedido de ficar sem ambiente ou sem gravar
	}
	t.thread = th.Thread.ID
	return nil
}

func codexItem(h turn) map[string]any {
	role, kind := "assistant", "output_text"
	if h.user {
		role, kind = "user", "input_text"
	}
	return map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": kind, "text": h.text}}}
}

func (t *codexTalker) ask(ctx context.Context, p *proc, hist []turn, fresh bool, onText func(string)) outcome {
	name := t.prov.Name
	// A mensagem entra como histórico, e a resposta é pedida sem texto novo: pelo turn/start, um "$nome" no
	// texto carregaria a skill de mesmo nome do PC.
	if !fresh {
		hist = hist[len(hist)-1:]
	}
	items := make([]any, len(hist))
	for i, h := range hist {
		items[i] = codexItem(h)
	}
	var (
		wrote bool
		item  string
		u     usage
		end   *outcome
		fatal *outcome
	)
	on := func(m codexMsg) {
		var v struct {
			Thread string `json:"threadId"`
			Delta  string `json:"delta"`
			ItemID string `json:"itemId"`
			Item   struct {
				Type string `json:"type"`
			} `json:"item"`
			Usage struct {
				Last struct {
					In     int `json:"inputTokens"`
					Cached int `json:"cachedInputTokens"`
					Out    int `json:"outputTokens"`
				} `json:"last"`
			} `json:"tokenUsage"`
			Limits codexLimits `json:"rateLimits"`
			Turn   struct {
				Status string          `json:"status"`
				Error  *codexTurnError `json:"error"`
			} `json:"turn"`
		}
		if json.Unmarshal(m.Params, &v) != nil || (v.Thread != "" && v.Thread != t.thread) {
			return
		}
		switch m.Method {
		case "item/started":
			if !codexItems[v.Item.Type] {
				p.close()
				fatal = &outcome{state: StInterrupted, code: "programa", msg: "O modelo tentou usar uma ferramenta, e a conversa foi encerrada."}
			}
		case "item/agentMessage/delta":
			if v.Delta == "" {
				return
			}
			if item != "" && item != v.ItemID && wrote {
				onText("\n\n")
			}
			item = v.ItemID
			wrote = wrote || strings.TrimSpace(v.Delta) != ""
			onText(v.Delta)
		case "thread/tokenUsage/updated":
			u = usage{in: u.in + v.Usage.Last.In, cached: u.cached + v.Usage.Last.Cached, out: u.out + v.Usage.Last.Out}
		case "account/rateLimits/updated":
			if v.Limits.Primary != nil {
				t.limits.Primary = v.Limits.Primary
			}
			if v.Limits.Secondary != nil {
				t.limits.Secondary = v.Limits.Secondary
			}
		case "turn/completed":
			switch {
			case v.Turn.Status == "completed" && wrote:
				end = &outcome{state: StDone}
			case v.Turn.Status == "completed":
				end = &outcome{state: StFailed, code: "vazia", msg: name + " terminou sem escrever nada."}
			default:
				o := t.failed(v.Turn.Error, wrote)
				end = &o
			}
			end.usage = &u
		}
	}
	refused := func(err error) outcome {
		var no *codexRefusal
		if errors.As(err, &no) {
			return t.failed(&codexTurnError{Message: no.msg}, wrote)
		}
		return progCut(err, name, wrote)
	}
	if err := t.w.call(ctx, "thread/inject_items", map[string]any{"threadId": t.thread, "items": items}, nil, on); err != nil {
		return refused(err)
	}
	turn := map[string]any{"threadId": t.thread, "input": []any{}}
	if t.model.Effort != "" {
		turn["effort"] = t.model.Effort
	}
	if err := t.w.call(ctx, "turn/start", turn, nil, on); err != nil && fatal == nil {
		return refused(err)
	}
	for end == nil && fatal == nil {
		m, err := t.w.read(ctx)
		if err != nil {
			return progCut(err, name, wrote)
		}
		if m.Method != "" {
			on(m)
		}
	}
	if fatal != nil {
		return *fatal
	}
	return *end
}

type codexTurnError struct {
	Message string          `json:"message"`
	Info    json.RawMessage `json:"codexErrorInfo"`
}

func (t *codexTalker) failed(e *codexTurnError, started bool) outcome {
	name := t.prov.Name
	o := outcome{state: StFailed}
	if started {
		o.state = StInterrupted
	}
	set := func(code, msg string) outcome { o.code, o.msg = code, msg; return o }
	if e == nil {
		return set("provedor_erro", name+" interrompeu a resposta.")
	}
	var info string
	_ = json.Unmarshal(e.Info, &info)
	switch info {
	case "usageLimitExceeded", "sessionBudgetExceeded":
		until, _ := t.limits.full()
		w := t.limits.Secondary
		return quotaOutcome(t.prov, quota{until: until, week: w != nil && w.Used >= 100}, started)
	case "rateLimitExceeded":
		return set("muitos_pedidos", name+" pediu para esperar: muitos pedidos agora.")
	case "unauthorized":
		return set("entrar", "O login do Codex neste PC venceu ou foi recusado. Abra o Codex no PC e entre de novo.")
	case "contextWindowExceeded":
		return set("conversa_longa", "A conversa ficou grande demais para "+name+".")
	case "serverOverloaded", "flexUnavailable", "policyCapacityUnavailable":
		return set("sobrecarga", name+" está sobrecarregado agora.")
	case "modelNotFound":
		return set("modelo", name+" não tem este modelo para a sua conta.")
	case "cyberPolicy", "bioPolicy", "misalignmentPolicyViolation":
		return set("recusado", name+" bloqueou o conteúdo desta mensagem ou da resposta.")
	case "internalServerError":
		return set("servidor", name+" deu erro no servidor.")
	}
	return set("provedor_erro", strings.TrimSpace(name+" não respondeu. "+scrub(e.Message, "")))
}
