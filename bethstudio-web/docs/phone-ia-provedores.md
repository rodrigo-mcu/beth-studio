# Conversa com IA no celular: provedores, termos e modelos

Lido nas páginas oficiais em **2027-01-01**. Leitura técnica, não parecer jurídico. Releia antes de publicar o app.
Com chave de API o uso é este: a pessoa cadastra a chave **dela** no PC dela, e o PC chama o provedor. A MCU não vê a chave nem
o texto e não revende acesso.

## Termos

| Provedor | Uso num app de terceiros | Idade | Treino e guarda | Quem recebe |
| --- | --- | --- | --- | --- |
| **DeepInfra** | Nada proíbe. Proíbe revender, repassar o serviço a terceiros e compartilhar a credencial ([termos](https://deepinfra.com/terms), 11) | 18 ([privacidade](https://deepinfra.com/privacy)) | Não treina e não guarda o texto depois de responder, nos modelos que ela hospeda (termos, 7b; [dados](https://docs.deepinfra.com/account/data-privacy)) | Deep Infra Inc., EUA |
| **Groq** | Permite integrar a API na aplicação do cliente ([contrato](https://console.groq.com/docs/legal/services-agreement), 3.1). Proíbe revender a conta. "Not for consumer use" | 18 (2) | Não treina (4.2). Pode guardar até 30 dias por falha ou abuso; dá para desligar ([dados](https://console.groq.com/docs/your-data)) | Groq LLC, EUA |
| **Mistral** | Permite "Customer Offering" ([termos comerciais](https://legal.mistral.ai/terms/commercial-terms-of-service), 1.4). Proíbe vender ou transferir chave e integrar o Vibe (2.2 h, i). O uso por ferramenta de terceiros [conta na cota da API](https://docs.mistral.ai/admin/billing-usage/subscriptions). A API é "limited to business customers" ([termos do consumidor](https://legal.mistral.ai/terms/row-consumer-terms)) | Menor só com autorização do responsável (2.2 c) | **Pode treinar**, conforme a conta; dá para recusar no painel ([ajuda](https://help.mistral.ai/en/articles/455207-can-i-opt-out-of-my-input-or-output-data-being-used-for-training)). Em "Labs" e "Public Preview" [não dá para recusar](https://docs.mistral.ai/inference/model-lifecycle) | Mistral AI, França |
| **MiniMax** | Permite dentro de aplicação integrada; proíbe revender fora dela ([termos](https://platform.minimax.io/protocol/terms-of-service), V, c) | Menor de 18 com o responsável | **Pode usar entrada e saída para desenvolver e melhorar os serviços** (IX); não achei como recusar | Nanonoble Pte. Ltd., Singapura; dados pessoais nos EUA ([privacidade](https://platform.minimax.io/protocol/privacy-policy)) |

**"Não é para consumidor."** A Groq e a Mistral dizem isso da API. A Anthropic usa a mesma frase da Groq ("Services
under these Terms are not for consumer use", [termos](https://www.anthropic.com/legal/commercial-terms)), e o contrato da
OpenAI vale para "businesses and developers" ([contrato](https://openai.com/policies/services-agreement/)). O critério foi
o mesmo para todas: servem a quem tem conta de API para uso profissional, e o aviso da Groq e da Mistral diz isso.

## Conta de assinatura pelo programa oficial

O Studio abre o Claude Code ou o Codex da pessoa, sem modificação e já logado por ela no PC dela.

**Anthropic** ([legal and compliance](https://code.claude.com/docs/en/legal-and-compliance)). A favor: o texto não
impede "an end user from signing in to the unmodified Claude Code binary with their own Claude subscription". **Ponto em
aberto:** quem faz produto "should use API key authentication", e "Anthropic does not permit third-party developers to
offer Claude.ai login into their own applications, or to route requests through Free, Pro, Max, or Ultra plan credentials
on behalf of their users". Rodar o Claude Code dentro de um produto "requires agreeing to our Commercial Terms of
Service". Os limites dos planos "assume ordinary, individual usage of Claude Code and the Agent SDK". O nome só pode
aparecer como descrição, nunca como marca do produto.

**OpenAI.** O app-server é a interface indicada para "a deep integration inside your own product"
([app-server](https://learn.chatgpt.com/docs/app-server)). Para automação a página recomenda chave: "Use API key
authentication for programmatic Codex CLI workflows, such as CI/CD jobs" ([auth](https://learn.chatgpt.com/docs/auth)). Os
[termos](https://openai.com/policies/row-terms-of-use/) proíbem "Automatically or programmatically extract data or
Output" e deixar a conta "available to anyone else": aqui só a própria pessoa usa, do celular dela.

**Provedores do Claude Studio.** Os termos deles não foram lidos, e o aviso do app diz isso.

## Chaves

| Provedor | Aceita | Recusa |
| --- | --- | --- |
| DeepInfra | 32 a 64 letras e números | token `jwt:` |
| Groq | `gsk_…` | |
| Mistral | 32 a 64 letras e números | |
| MiniMax | `sk-api-…` (paga por uso) | `sk-cp-…` (M Plan), `sk-st-…` (temporária) e o formato antigo `eyJ…` |

- A MiniMax [documenta os dois prefixos](https://platform.minimax.io/docs/m-plan/other-tools). O plano tem cota própria e
  não cobra por token, então o limite de gasto não valeria.
- DeepInfra, Groq e Mistral não documentam o formato; a regra veio das chaves conhecidas. Uma chave da DeepInfra
  cadastrada na Mistral (ou o contrário) passa por aqui e o provedor a recusa.
- A Mistral tem chaves "Studio" e "Vibe" ([tipos](https://docs.mistral.ai/admin/identity-access/api-keys)) sem diferença de
  formato documentada. A certa é a **Studio**.

## Modelos e preços (US$ por 1 milhão de tokens)

| Provedor | Modelo | Entrada | Cache | Saída |
| --- | --- | --- | --- | --- |
| DeepInfra | [`deepseek-ai/DeepSeek-V4.1-Flash-1214`](https://deepinfra.com/deepseek-ai/DeepSeek-V4.1-Flash-1214) | 0,098 | 0,003 | 0,294 |
| DeepInfra | [`zai-org/GLM-5.3`](https://deepinfra.com/zai-org/GLM-5.3) | 0,5625 | 0,125 | 2,50 |
| DeepInfra | [`openai/gpt-oss-120b`](https://deepinfra.com/openai/gpt-oss-120b) | 0,037 | 0,0185 | 0,17 |
| Groq | [`openai/gpt-oss-120b`](https://console.groq.com/docs/model/openai/gpt-oss-120b) | 0,33 | 0,17 | 0,71 |
| Groq | [`openai/gpt-oss-20b`](https://console.groq.com/docs/model/openai/gpt-oss-20b) | 0,17 | 0,09 | 0,36 |
| Mistral | [`mistral-large-4-0`](https://docs.mistral.ai/models/mistral-large-4-0) | 0,70 | 0,07 | 2,10 |
| Mistral | [`mistral-small-2603`](https://docs.mistral.ai/models/mistral-small-4-0-26-03) | 0,15 | não informado (conta como entrada) | 0,60 |
| MiniMax | [`MiniMax-M4`](https://platform.minimax.io/docs/pricing/overview) | 0,80 | 0,05 | 3,10 |
| MiniMax | [`MiniMax-M3.1-Flash`](https://platform.minimax.io/docs/pricing/overview) | 0,15 | 0,015 | 0,60 |

Ficaram de fora: na DeepInfra, os modelos "Partner" e os do Google e da Anthropic (o texto vai para outra empresa); na
Groq, os "Preview" ("for evaluation purposes only") e os só para empresas, sem preço; na Mistral, Mistral 5 Flash e Nano
(prévia: não dá para recusar o treino) e Medium 3.5 (sem preço na tabela).

## Protocolo

Chat Completions com streaming, em `internal/iachat/chat.go`; as diferenças de cada um estão no começo do arquivo. O
raciocínio não aparece, não é guardado e é cobrado como saída. Esforço: `medium`; no Mistral Small, `none`.

## Teste real

Gasta dinheiro, no máximo US$ 0,50 pela conta do próprio limite. Em `bethstudio-web`, no PowerShell:

```powershell
$env:BETHSTUDIO_IA_REAL='1'; go test -count=1 -timeout 30m -v -run 'TestPhoneIAReal$' .; Remove-Item Env:BETHSTUDIO_IA_REAL
```

`BETHSTUDIO_IA_REAL_SO=groq,mistral` limita os provedores. Lê o cofre sem gravar nele e usa pasta temporária.
