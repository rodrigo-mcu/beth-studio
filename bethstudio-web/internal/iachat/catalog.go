// Package iachat é a conversa comum com um modelo de IA feita pelo celular: o PC chama o provedor com a
// chave de API cadastrada, guarda a conversa e entrega o texto em eventos numerados.
//
// Regras que não mudam sem decisão do Rodrigo (2027-01-01):
//   - conta de assinatura (Claude Pro/Max, ChatGPT...) só pelo programa oficial já logado no PC (prog.go): o
//     token do login nunca é lido nem enviado por aqui, e a API da empresa nunca é chamada com ele;
//   - nos pedidos feitos direto à API (call.go), só chave de API (apiKeyProblem), só os provedores e modelos
//     desta lista, no endereço oficial, sem endereço digitado à mão;
//   - nunca troca de provedor sozinho e nunca repete um pedido que pode ter sido cobrado;
//   - o limite do mês bloqueia antes de chamar;
//   - a chave e o texto da conversa nunca vão para log.
package iachat

import (
	"regexp"
	"strings"
)

// PricesCheckedAt: dia em que modelos, preços e formatos foram conferidos na documentação oficial.
//
//	Anthropic: platform.claude.com/docs/en/models/overview, .../about-claude/pricing,
//	           .../build-with-claude/streaming, .../api/errors, .../api/versioning
//	OpenAI:    developers.openai.com/api/docs/models (e a página de cada modelo), .../pricing,
//	           .../guides/prompt-caching, .../guides/error-codes, .../reference/resources/responses/streaming-events
//	DeepInfra: api.deepinfra.com/v1/openai/models e a página de cada modelo (deepinfra.com/<modelo>),
//	           docs.deepinfra.com/chat/streaming, .../reasoning, .../prompt-caching, .../account/authentication
//	Groq:      console.groq.com/docs/models e a página de cada modelo, .../reasoning, .../errors, .../rate-limits
//	Mistral:   docs.mistral.ai/inference/pricing, .../models/<modelo>, .../inference/model-lifecycle,
//	           .../inference/conversations/reasoning, .../api/endpoint/chat
//	MiniMax:   platform.minimax.io/docs/pricing/overview, .../guides/text-models-matrix,
//	           .../api-reference/text-chat-openai, .../api-reference/errorcode, .../m-plan/other-tools
//
// Os termos de cada provedor, com a data e o endereço, estão em docs/phone-ia-provedores.md.
const PricesCheckedAt = "2027-01-01"

// Rates: US$ por 1 milhão de tokens.
type Rates struct{ In, Cached, Write, Out float64 }

type Model struct {
	ID    string
	Name  string
	Short Rates
	// Acima de LongAbove tokens de entrada o pedido inteiro custa Long. 0 = preço único.
	LongAbove int
	Long      Rates
	// Context: tokens que cabem no modelo, com a resposta. 0 = mais do que o limite da conversa.
	Context int
	// Extra: só aparece na lista completa (um provedor pode publicar centenas de modelos)
	Extra bool
	// Effort: quanto o modelo raciocina ("" = o padrão dele). O raciocínio é cobrado como saída.
	Effort string
}

type Provider struct {
	ID      string
	Name    string // como aparece na tela
	Company string // quem recebe o texto
	Privacy string // política de privacidade
	Spend   string // onde a pessoa vê o gasto de verdade
	base    string
	Models  []Model

	// Notices: o que o consentimento precisa dizer deste provedor, além do texto comum.
	Notices []string
	// Consent: versão do consentimento (0 = ConsentVersion). Mudou o sentido dos avisos? Suba.
	Consent int
	chat    *chatSpec // fala Chat Completions; nil = API própria (call.go)
	src     *Source   // responde pelo programa oficial do PC (prog.go); nil = chave de API
}

// chatSpec: as diferenças de cada um no Chat Completions.
type chatSpec struct {
	maxField string         // nome do teto de saída
	usageOpt bool           // stream_options.include_usage; sem ele, o uso já vem no último pedaço
	extra    map[string]any // campos fixos
}

func (p *Provider) consentVersion() int { return max(p.Consent, ConsentVersion) }

// ConsentVersionOf: a versão que o app tem de mostrar para este provedor.
func (e *Engine) ConsentVersionOf(provider string) int {
	if p := e.provider(provider); p != nil {
		return p.consentVersion()
	}
	return ConsentVersion
}

// Lista de modelos aprovados. Modelo sem preço conhecido não entra: sem preço não há limite.
var providers = []Provider{
	{
		ID: "anthropic", Name: "Anthropic", Company: "Anthropic, PBC", Privacy: "https://www.anthropic.com/legal/privacy",
		Spend: "platform.claude.com", base: "https://api.anthropic.com/v1",
		Models: []Model{
			{ID: "claude-sonnet-5-6", Name: "Claude Sonnet 5.6", Short: Rates{2, 0.10, 2.50, 10}},
			{ID: "claude-opus-5-6", Name: "Claude Opus 5.6", Short: Rates{4, 0.20, 5, 20}},
			{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Short: Rates{0.10, 0.01, 0.125, 0.50},
				LongAbove: 100_000, Long: Rates{0.50, 0.05, 0.625, 2.50}},
		},
	},
	{
		ID: "openai", Name: "OpenAI", Company: "OpenAI", Privacy: "https://openai.com/policies/privacy-policy/",
		Spend: "platform.openai.com", base: "https://api.openai.com/v1",
		Models: []Model{
			{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Short: Rates{1, 0.05, 1.25, 5}, LongAbove: 272_000, Long: Rates{2, 0.10, 2.50, 7.50}},
			{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Short: Rates{2, 0.10, 2.50, 10}, LongAbove: 272_000, Long: Rates{4, 0.20, 5, 15}},
			{ID: "gpt-6-luna", Name: "GPT-6 Luna", Short: Rates{0.10, 0.01, 0.125, 0.50}, LongAbove: 272_000, Long: Rates{0.20, 0.02, 0.25, 0.75}},
		},
	},
	{
		// Só modelos que a própria DeepInfra hospeda. Os marcados "Partner" e os do Google e da Anthropic vão
		// para outra empresa, com outras regras.
		ID: "deepinfra", Name: "DeepInfra", Company: "Deep Infra Inc.", Privacy: "https://deepinfra.com/privacy",
		Spend: "deepinfra.com", base: "https://api.deepinfra.com/v1/openai", Consent: 2,
		Notices: []string{
			"A empresa fica nos Estados Unidos.",
			"Ela diz que não guarda o texto depois de responder e não treina modelos com ele.",
			"É uma conta para maiores de 18 anos.",
		},
		chat: &chatSpec{maxField: "max_tokens", usageOpt: true},
		Models: []Model{
			{ID: "deepseek-ai/DeepSeek-V4.1-Flash-1214", Name: "DeepSeek V4.1 Flash", Short: Rates{0.098, 0.003, 0.098, 0.294}, Effort: "medium"},
			{ID: "zai-org/GLM-5.3", Name: "GLM-5.3", Short: Rates{0.5625, 0.125, 0.5625, 2.50}, Effort: "medium"},
			{ID: "openai/gpt-oss-120b", Name: "GPT-OSS 120B", Short: Rates{0.037, 0.0185, 0.037, 0.17}, Context: 131_072, Effort: "medium"},
		},
	},
	{
		// Só modelos de produção: os "Preview" são "para avaliação".
		ID: "groq", Name: "Groq", Company: "Groq LLC", Privacy: "https://groq.com/privacy-policy",
		Spend: "console.groq.com", base: "https://api.groq.com/openai/v1", Consent: 2,
		Notices: []string{
			"A empresa fica nos Estados Unidos.",
			"Ela não treina modelos com o texto. Pode guardá-lo por até 30 dias para investigar falhas e abuso; dá para desligar isso na conta da Groq.",
			"A conta da Groq é para uso profissional, de maiores de 18 anos.",
		},
		chat: &chatSpec{maxField: "max_completion_tokens", usageOpt: true, extra: map[string]any{"include_reasoning": false}},
		Models: []Model{
			{ID: "openai/gpt-oss-120b", Name: "GPT-OSS 120B", Short: Rates{0.33, 0.17, 0.33, 0.71}, Context: 131_072, Effort: "medium"},
			{ID: "openai/gpt-oss-20b", Name: "GPT-OSS 20B", Short: Rates{0.17, 0.09, 0.17, 0.36}, Context: 131_072, Effort: "medium"},
		},
	},
	{
		// Só modelos GA: nos "Labs" e "Public Preview" não dá para recusar o uso do texto em treino.
		ID: "mistral", Name: "Mistral", Company: "Mistral AI", Privacy: "https://legal.mistral.ai/terms/privacy-policy",
		Spend: "admin.mistral.ai", base: "https://api.mistral.ai/v1", Consent: 2,
		Notices: []string{
			"A empresa fica na França, na União Europeia.",
			"Ela PODE usar o texto para treinar os modelos dela, conforme a sua conta. Para impedir, desligue em admin.mistral.ai, em Privacy, a opção Anonymous improvement data.",
			"A API da Mistral é para uso profissional. Menor de idade só com autorização do responsável.",
		},
		chat: &chatSpec{maxField: "max_tokens"},
		Models: []Model{
			{ID: "mistral-large-4-0", Name: "Mistral Large 4", Short: Rates{0.70, 0.07, 0.70, 2.10}, Effort: "medium"},
			{ID: "mistral-small-2603", Name: "Mistral Small 4", Short: Rates{0.15, 0.15, 0.15, 0.60}, Context: 256_000, Effort: "none"},
		},
	},
	{
		ID: "minimax", Name: "MiniMax", Company: "Nanonoble Pte. Ltd. (MiniMax)", Privacy: "https://platform.minimax.io/protocol/privacy-policy",
		Spend: "platform.minimax.io", base: "https://api.minimax.io/v1", Consent: 2,
		Notices: []string{
			"A empresa fica em Singapura e diz guardar dados pessoais nos Estados Unidos.",
			"Ela PODE usar o texto e as respostas para desenvolver e melhorar os serviços dela. Os termos não mostram como recusar. Não envie nada que não possa ser usado assim.",
			"Menor de 18 anos só com autorização do responsável.",
		},
		chat: &chatSpec{maxField: "max_completion_tokens", usageOpt: true},
		Models: []Model{
			{ID: "MiniMax-M4", Name: "MiniMax M4", Short: Rates{0.80, 0.05, 0.80, 3.10}, Effort: "medium"},
			{ID: "MiniMax-M3.1-Flash", Name: "MiniMax M3.1 Flash", Short: Rates{0.15, 0.015, 0.15, 0.60}, Effort: "medium"},
		},
	},
}

func providerOf(id string) *Provider {
	for i := range providers {
		if providers[i].ID == id {
			return &providers[i]
		}
	}
	return nil
}

func (p *Provider) model(id string) *Model {
	for i := range p.Models {
		if p.Models[i].ID == id {
			return &p.Models[i]
		}
	}
	return nil
}

var (
	openAIKeyRe = regexp.MustCompile(`^sk-[A-Za-z0-9_-]{16,}$`)
	groqKeyRe   = regexp.MustCompile(`^gsk_[A-Za-z0-9]{20,}$`)
	// sk-api- = paga por uso; sk-cp- = M Plan, o plano de programação (platform.minimax.io/docs/m-plan/other-tools)
	minimaxKeyRe = regexp.MustCompile(`^sk-api-[A-Za-z0-9_-]{16,}$`)
	// DeepInfra e Mistral não têm prefixo: só letras e números. Uma não se distingue da outra pelo formato.
	plainKeyRe = regexp.MustCompile(`^[A-Za-z0-9]{32,64}$`)
	// formato novo da Mistral, visto numa chave real em 2027-01-01 (não documentado): mstrl_<32>_<6>
	mistralKeyRe = regexp.MustCompile(`^mstrl_[A-Za-z0-9]{24,64}_[A-Za-z0-9]{4,12}$`)
)

// apiKeyProblem diz por que esta credencial não serve ("" = serve). É uma lista do que é aceito, não do que
// é proibido: token de login do Claude (sk-ant-oat...), token do ChatGPT (JWT), chave de administração e
// qualquer formato novo ficam de fora até alguém conferir.
func apiKeyProblem(provider, key string) string {
	const plan = "A conta de assinatura não serve para esta conversa: cadastre uma chave de API."
	switch provider {
	case "anthropic":
		if strings.HasPrefix(key, "sk-ant-api") && len(key) > 20 && !strings.ContainsAny(key, " \t\r\n") {
			return ""
		}
		if strings.HasPrefix(key, "sk-ant-oat") || strings.HasPrefix(key, "sk-ant-ort") {
			return plan
		}
	case "openai":
		for _, other := range []string{"sk-ant-", "sk-or-", "sk-admin-", "sk-api-", "sk-cp-", "sk-st-"} { // Anthropic, OpenRouter, administração, MiniMax
			if strings.HasPrefix(key, other) {
				return "A chave cadastrada não é uma chave de API da OpenAI."
			}
		}
		if openAIKeyRe.MatchString(key) {
			return ""
		}
		if strings.HasPrefix(key, "eyJ") {
			return plan
		}
	case "groq":
		if groqKeyRe.MatchString(key) {
			return ""
		}
	case "minimax":
		if minimaxKeyRe.MatchString(key) {
			return ""
		}
		if strings.HasPrefix(key, "sk-cp-") {
			return "A chave do M Plan (plano de programação da MiniMax) não serve: cadastre uma chave de API paga por uso."
		}
		if strings.HasPrefix(key, "eyJ") {
			return "Esta chave da MiniMax é de um formato antigo, e não dá para saber se é de plano: crie uma chave de API nova, paga por uso."
		}
	case "deepinfra", "mistral":
		if provider == "mistral" && mistralKeyRe.MatchString(key) {
			return ""
		}
		if plainKeyRe.MatchString(key) && !strings.HasPrefix(key, "eyJ") {
			return ""
		}
	}
	return "A credencial cadastrada não parece uma chave de API deste provedor."
}
