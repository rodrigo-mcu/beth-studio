# Beth Studio Router: provedores que falam a API da OpenAI

Estado em 2026-12-30: **ligado ao Router e desligado por padrão: só vale para o provedor cadastrado com a API da
OpenAI. Testado com servidores falsos e com o Claude Code de verdade; nada foi testado com uma chave real.** Conta do ChatGPT/Codex fica fora deste trabalho. Contexto:
[proxy do Claude Studio](2026-12-29-claude-studio-proxy-design.md).

Código: `bethstudio-web/internal/openaibridge/`. É um pacote puro: não abre rede, não grava em disco,
não guarda estado entre pedidos e só usa a biblioteca padrão do Go.

## Qual API usar

**Responses é a principal. Chat Completions também é atendida, para os servidores que só têm essa.**

- A OpenAI recomenda a Responses para projetos novos, e a documentação diz que o Chat **não aceita
  ferramentas** com o GPT-6 Astra e o GPT-6.1 Sol. Sem ferramentas o Claude Code não funciona.
- Só a Responses devolve o raciocínio cifrado, que mantém a qualidade entre uma ferramenta e outra.
- Só ela conta tokens antes do envio (`POST /v1/responses/input_tokens`) e aceita imagem no resultado
  de uma ferramenta.
- Muitos servidores "compatíveis com OpenAI" só têm o Chat. As duas usam o mesmo código para montar a
  resposta, então o custo de manter a segunda é pequeno.

A pessoa escolhe a API no cadastro. O pacote não tenta adivinhar.

## Como o pedido é convertido

| Claude | OpenAI |
|---|---|
| `system` | Mensagem `developer` no começo do `input` (no Chat, `system`). Não usa `instructions`: a partir do GPT-6.2 a OpenAI o coloca depois da conversa e fora do cache |
| Mensagem `system` no meio da conversa | `developer`, no mesmo lugar. No Chat vira texto da pessoa dentro de `<system-reminder>` |
| `tool_use` / `tool_result` | `function_call` / `function_call_output`, com o mesmo id |
| `is_error` | Texto `[tool error]` antes do resultado; a OpenAI não tem esse campo |
| Imagem no resultado | Vai no próprio resultado. No Chat vai na mensagem seguinte, com um aviso |
| Chamada sem resultado, resultado sem chamada | Recebe um resultado "interrupted" ou vira texto; a OpenAI recusaria o pedido inteiro |
| `max_tokens` | `max_output_tokens`, com teto opcional. Se o Claude não pediu raciocínio, soma 4.096, porque na OpenAI o raciocínio gasta do mesmo limite |
| `stop_sequences` | A Responses não tem. O corte é feito aqui, também no Chat |
| `output_config.effort` | `reasoning.effort`, mesmos nomes; no Chat, `max` vira `xhigh`. Vale também com raciocínio desligado. Desligado e sem esforço pedido vira `low`, porque vários modelos recusam `none` |
| Esforço mudado no meio da conversa | `configuration_update`, do GPT-6 em diante na Responses, para não perder o cache |
| `tool_addition` no meio da conversa | `additional_tools` no mesmo lugar; no Chat e em modelo que não aceita, entra em `tools` |
| `tool_removal` | `allowed_tools` na OpenAI, que preserva o cache; nos outros servidores com Chat, a ferramenta sai da lista |
| Mensagens seguidas do mesmo papel | São juntadas, na ordem, como a Anthropic faz |
| `temperature`, `top_p` | Só para modelo que não raciocina; os outros recusam |
| `output_config.format` | `text.format` (no Chat, `response_format`), sem modo estrito |
| Esquema das ferramentas | `strict: false`; tira combinações como `anyOf` da raiz, que a OpenAI não aceita |
| `defer_loading`, `tool_reference` | Todas as ferramentas vão desde o começo. Opção `AppendTool`: cada uma entra quando o Claude a carrega (`additional_tools`) |
| `metadata.user_id` | **Não sai.** Antes do GPT-5.6, um resumo criptográfico dele vira `prompt_cache_key` |

Sempre vai `store: false`. São descartados, e listados em `Request.Dropped`: `top_k`,
`context_management`, `mcp_servers`, `container`, `safeguards`, raciocínio de outro provedor,
raciocínio sem texto nem chamada depois dele, bloco `system` desconhecido e ferramentas que rodam na
Anthropic. `cache_control` some sem aviso: o cache da OpenAI é automático. Se o pedido só tem ferramentas da Anthropic
(a busca na web do Claude Code), a resposta é um erro 400 claro; sem isso o modelo responderia de
memória como se tivesse pesquisado.

**Ids de ferramenta.** Um id que o Claude aceita passa igual. Outro formato (`functions.Bash:0`) vai
codificado dentro do próprio id e é desfeito na volta. Id vazio ou repetido ganha um novo.

**Raciocínio entre turnos, sem disco.** O `encrypted_content` viaja no campo `signature` do bloco
`thinking`. O Claude Code guarda esse bloco no histórico dele e o devolve; o Router não grava nada. A
assinatura leva a origem (um resumo de provedor e conta), e o pacote só devolve o raciocínio a quem o
criou. `StripReasoning` tira esses blocos quando a conversa vai para um provedor da Anthropic.

## Como a resposta é convertida

- Sai a sequência da Anthropic, com um bloco aberto por vez. Chamadas em paralelo que chegam
  intercaladas são postas em ordem: só a que espera a vez fica na memória.
- `message_start` só sai com o primeiro conteúdo. Um erro que venha antes é o primeiro evento, e o
  Router ainda pode trocar de provedor.
- A OpenAI não manda `ping`. `Stream.Ping()` monta um; quem chama cuida do relógio.
- Fim: `end_turn`, `tool_use`, `max_tokens`, `stop_sequence` ou `refusal` (com `stop_details`).
- Conexão que cai sem o evento final devolve `ErrCut`, e não parece um fim normal. Exceção: no Chat, a
  queda depois do `finish_reason` é aceita, porque há servidor que não manda `[DONE]`; o uso pode vir zerado.
- Ferramenta com argumentos pela metade nunca é entregue como completa. `stop_sequences` não corta uma
  ferramenta que começou antes dela.
- Os blocos que esperam a vez têm limite somado de 64 MB.
- Uso: a OpenAI soma tudo em `input_tokens`. Aqui a entrada nova é o total menos o lido do cache e
  menos o gravado nele, como a Anthropic conta.
- Blocos `thinking` só saem se o cliente pediu raciocínio.

## Erros

| Da OpenAI | Para o Claude | O Router lê |
|---|---|---|
| Sem crédito, cota ou teto de gasto (vem como 429) | 402 `billing_error`, sem repetir | `sem_credito` |
| Limite por minuto, `slow_down`, "quota exceeded" que volta logo | 429 `rate_limit_error`, com `Retry-After` | `limite` |
| Pedido maior que o limite por minuto inteiro | 429 com `X-Should-Retry: false` | `limite` |
| Chave recusada, também quando vem com 400 | 401 `authentication_error` | `recusada` |
| Entrada que cabe, mas estoura somada ao `max_tokens` | 400 ``input length and `max_tokens` exceed context limit: N + M > L``, que o Claude Code 2.1.358 lê | `formato` |
| Resposta interrompida pelo provedor ou ferramenta pela metade | 529 `overloaded_error` ou 502 `api_error` | `servidor` |
| Espera de 10 minutos ou mais | 429 com `Retry-After` | `sem_credito` |
| Contexto grande demais | 400 `prompt is too long: ...`, o texto que faz o Claude Code compactar | `formato` |
| Modelo inexistente ou sem acesso | 404 `not_found_error` | `modelo` |
| Raciocínio cifrado recusado, ou item `rs_` não encontrado | 400 com o texto que faz o Claude Code tirá-lo e repetir | `formato` |
| Esforço recusado | 400 com a frase que faz o Claude Code repetir sem ele | `formato` |
| Servidor sem este endereço | 404 pedindo para conferir endereço e tipo de API | `formato` |
| Sobrecarga / erro interno | 529 `overloaded_error` / 5xx `api_error` | `servidor` |

Os testes passam cada corpo por uma cópia das regras de `rtrJudge`. Se elas mudarem no Router, a cópia
em `errors_test.go` precisa mudar junto. `Error.Kind` já traz o motivo pronto e é mais seguro que ler
o texto.

## Contagem de tokens

- **Responses:** `ConvertCount` monta o pedido para `/v1/responses/input_tokens`, que dá o número exato.
- **Chat, ou se o endereço falhar:** `EstimateTokens`. Comparada com o vocabulário `o200k_base` em 13
  tipos de texto, ficou entre 0,96 e 2,1 vezes o real: código 1,3; português 1,1; inglês 1,15;
  registros 1,1; hexadecimal 1,0; base64 0,96; russo 2,1.
- **Risco:** o vocabulário dos modelos novos ou de outros fabricantes pode ser diferente, e imagem e PDF
  são palpites. Se a conta der para menos, o pedido passa do limite, volta "prompt is too long" e o
  Claude Code compacta. Se der para mais, ele compacta antes da hora.

## Interface

```go
r, bad := openaibridge.Convert(body, openaibridge.Options{API: openaibridge.Responses, Model: "...", Echo: "...", Origin: "..."})
// POST openaibridge.URL(base, r.Path) com r.Body

s := r.NewStream()
s.Feed(bytes)        // eventos prontos para o Claude; vale até a próxima chamada
s.Ping()             // numa pausa longa
s.Close()            // o provedor fechou; ErrCut = faltou o fim
s.Err(); s.Usage(); s.Done(); s.Removed()

r.Response(body)                      // resposta inteira, sem streaming; aceita SSE também
openaibridge.Whole(start)             // o corpo é uma resposta inteira, e não SSE
s.FeedWhole(body)                     // resposta inteira a quem pediu streaming
openaibridge.ConvertError(status, header, body) // *Error: Kind, Status, Body(), Header()
openaibridge.ConvertCount(body, o); openaibridge.ParseCount(b); openaibridge.CountBody(n); openaibridge.EstimateTokens(body, o)
openaibridge.StripReasoning(body)     // ao mandar a conversa a um provedor da Anthropic
openaibridge.TextModel(id)            // esconde da lista modelos de voz, imagem etc.
```

`Options` tem ainda: `Official` (é a própria OpenAI: no Chat muda o nome do limite e manda
`store: false`), `Reasoning` (automático pelo nome, sim, não), `NoSummary`, `AppendTool` e `MaxOutput`.
`Reasoning` automático decide pelo nome na Responses e no Chat com `Official`.
`Stream` não aceita uso simultâneo: `Feed` e `Ping` na mesma goroutine.

## Como ficou no Router (30/12/2026)

Código: `claude_router_openai.go`, chamado por `claude_router_proxy.go`. O formato de um pedido é decidido
só em `rtrTarget.api()`; as opções do tradutor, em `rtrTarget.bridge()`.

1. **Cadastro** (`cstProvider`): `api` (vazio = Anthropic, `openai` = Responses, `openai-chat` = Chat) e
   `reasons` (vazio = automático, `yes`, `no`; limpo quando a API é a da Anthropic). O teto de saída é o
   `output` que já existia. O teste do cadastro e o "Tentar agora" falam o formato do provedor. `apiLevel` = 4.
   Mudar `api` apaga o teste e a lista de modelos; descansos e limites aprendidos caem porque a marca
   (`markOf`) inclui a API. A marca de um provedor da Anthropic não mudou.
2. **Só pelo Router.** `cstUse`, "Voltar" e `cstApply` recusam. Mudar para a API da OpenAI é recusado se um
   perfil usa o provedor direto, se voltaria para ele ao desligar o Router, ou se um lado que já o usou não
   pode ser lido (WSL desligado). Se mesmo assim a cópia do modo direto apontar para um, desligar o Router
   deixa o perfil sem provedor e avisa.
3. **Endereço:** `URL`, com ou sem `/v1`, sem o `?beta=true`.
4. **Modelos:** `GET /v1/models`, filtrado por `TextModel`. A pessoa informa o contexto.
5. **Pedido:** `Convert`, com `Authorization`, `Content-Type`, `Accept`, `Accept-Encoding: identity` e
   `User-Agent: beth-studio`. Nada é copiado do Claude. Um erro de `Convert` vai ao Claude sem trocar.
6. **Para a Anthropic:** todo corpo passa por `StripReasoning` antes da trava e do ajuste de raciocínio.
   Sem a marca é só uma busca, e o corpo é o mesmo.
7. **Resposta:** `rtrTranslate` fica entre `rtrPump` e o resto, numa goroutine só; `rtrFirstEvent`, `relay` e
   `rtrMeter` continuam lendo o formato do Claude. Os cabeçalhos ao Claude são novos.
8. **Erro:** `ConvertError`, `Error.Header()` e `rtrBridgeVerdict`, que segue as regras de `rtrJudge`. A chave
   vira "(chave)" também no evento de erro no meio do streaming.
9. **Medidas:** não mudaram. O modelo na resposta é o nome no provedor, como o uso por provedor precisa.
10. **Contagem:** 5 s para `input_tokens`; depois, a estimativa. Uma falha não descansa o provedor.
11. **Origem:** id do provedor mais `KeyRev`.

**Espera do primeiro conteúdo.** O Router segura os cabeçalhos até o primeiro conteúdo ou o primeiro ping, aos
15 s. Até ali um erro ainda troca de provedor, ou chega com o status certo. Depois, um `ping` a cada 15 s sem
nada entregue. Sem nenhum byte do provedor por 10 minutos, a conexão é dada como morta: sem isso, os nossos
pings esconderiam a queda.

**Formato trocado.** JSON a quem pediu streaming, e SSE a quem não pediu, são convertidos (`Whole`,
`FeedWhole`, `Response`), pelo começo do corpo e não pelo `Content-Type`.

**Trava da conversa grande demais.** Mede o corpo do Claude, antes da tradução, dos dois lados da conta. O
raciocínio é descontado (1 token a cada 4 bytes), porque a OpenAI pode ignorar o antigo.

**Decidido:** busca na web dá erro claro; MCP vai inteiro desde o começo; o resumo do raciocínio é pedido
quando o Claude Code o pede; `Official` = o endereço é `api.openai.com`.

**Fica como limite:** a busca na web do Claude Code é um pedido só com essa ferramenta. Com a OpenAI na
frente ela sempre falha, mesmo que outro provedor da lista, da Anthropic, pudesse atender.

### O que faltaria para o formato por modelo

No OpenCode Go só alguns modelos falam o formato da Anthropic. Um pedido já passa por `rtrTarget`, que tem o
modelo: no envio, só `api()` e `bridge()` mudam. Faltaria: guardar o formato por modelo no cadastro ou na rota
e mostrá-lo na tela; `markOf`, que é por provedor, levar em conta o modelo; as travas do modo direto
(`openai()`, `cstNotDirect`, `directOpenAI`) olharem os modelos que o perfil usa; a lista de modelos aceitar
os dois formatos no mesmo servidor; e o teto de saída e o `reasons` por modelo.

## Servidores com regras próprias (SubQ, 30/12/2026)

Um servidor pode falar a Responses e recusar parte dela. `Options.Server` diz qual é, decidido pelo endereço em
`cstServerOf` (campo `server` do catálogo), e as regras ficam num arquivo do pacote (`subq.go`). Para os outros
nada muda: o pacote de antes e o de agora deram os mesmos bytes em 59.564 pedidos sorteados.

No catálogo, `API` fixa o formato (a tela não pergunta, e `cstClean` o põe também num cadastro à mão) e `known` traz
o que a lista de modelos não diz: aqui, o contexto dos Savant e que os Snap não conversam.

**SubQ usa a Responses, e não o Chat.** A documentação aceita as duas com o histórico inteiro no pedido, e as duas
devolvem o raciocínio cifrado. A Responses ganha porque:

- `store: false` é documentado; no Chat, o conteúdo fica até 60 dias.
- Um erro no meio vem como `response.failed`, com o código. No Chat a conexão só fecha.
- O raciocínio usa a assinatura que o pacote já tem. No Chat, `reasoning` cifrado apareceria como texto.
- O item de raciocínio abre assim que o modelo começa a pensar.

O Chat só ganha em `stop`, que já cortamos aqui. Imagem no resultado de ferramenta não é documentada em nenhuma.

| Campo | O que vai à SubQ |
|---|---|
| `system` | `instructions`. Um aviso no meio da conversa vira texto da pessoa em `<system-reminder>` |
| Esforço | `low`, `high` ou `max`. `medium` vira `high` e `xhigh` vira `max`, como eles dizem que rodam. Nunca `none`: raciocínio desligado, ou não pedido e sem esforço, vira `low` |
| `reasoning.summary`, `include` | Não vão. O raciocínio cifrado vem sem pedir |
| `max_output_tokens` | O do Claude; sem raciocínio pedido, mais 16.384, porque eles recomendam mais de 16 mil |
| `prompt_cache_key` | Sempre, um resumo de `metadata.user_id`: igual na conversa toda |
| `store` | `false` |
| `tool_choice` | `auto` ou `none`. Ferramenta obrigatória vira um pedido em texto no fim |
| `parallel_tool_calls`, `phase`, `configuration_update`, `additional_tools`, `allowed_tools` | Não vão. Ferramenta que entra ou sai muda `tools` |
| `strict`, `text.format` | Vão, com `strict: false` |
| Resultado de ferramenta | Só texto, logo depois das chamadas. Imagem e PDF vão na mensagem seguinte |
| Imagem | PNG, JPEG e WebP dentro do pedido. GIF e endereço viram um aviso; PDF por endereço também |
| Contagem | Não existe lá: vale a estimativa, sem gastar um pedido |

`model_not_allowed` vem com 403, mas quer dizer que falta acesso ao modelo: o Router passa ao próximo da fila.

**Contexto de 4 milhões.** `CLAUDE_CODE_MAX_CONTEXT_TOKENS` vale para o processo inteiro e todos os modelos que o
Claude Code não conhece. Conferido no 2.1.358: sem ela, 1 milhão; com 4000000, ele resume perto de 4 milhões. O
perfil continua levando o contexto do modelo de início:

- Início na SubQ: 4 milhões. Um modelo de 1 milhão escolhido na mesma sessão cresce até a recusa, e o Claude resume
  e segue (conferido).
- Início em outro modelo: vale o contexto dele, e a SubQ resume antes da hora. Nada quebra.
- **Fica como limite:** uma conversa que passou de 1 milhão na SubQ não cabe num modelo de 1 milhão, nem para ser
  resumida: o Claude mostra "Prompt is too long" (conferido). Volte à SubQ e use `/compact` antes de trocar.
- `modelSettings.<modelo>.autoCompactWindow` por modelo não resolveu nos testes sem tela, e é da pessoa.

**Só a chave real diz:** se o histórico inteiro com `function_call_output` é aceito sem `previous_response_id` (uma
frase da documentação sugere que não, mas o guia deles para o Codex usa a Responses, que manda assim); se
`strict: false` e esquemas MCP grandes passam; se uma conversa perto de 4 milhões cabe nos 25 MiB por pedido e no
limite de tokens por minuto; o texto do erro de contexto.

Fonte: `https://docs.subq.ai/llms-full.txt`.

## O que se perde em relação à Anthropic

- Busca na web e outras ferramentas que rodam na Anthropic.
- A verificação de segurança do **modo automático** feita no servidor (`safeguards`). Hoje o Claude Code
  usa no lugar dela pedidos comuns ao modelo, e a documentação dele diz que isso acaba em
  **16/02/2027**. Depois dessa data, o modo automático pode não funcionar com estes provedores.
- Controle de cache e edição de contexto no servidor.
- Continuar uma resposta já começada (última mensagem do assistente): a OpenAI começa outra.
- O texto do raciocínio: a OpenAI só dá um resumo, quando dá.
- Vídeo, arquivos enviados pela Files API e, no Chat, PDF. No lugar vai um aviso em texto.

## Riscos

- **Raciocínio descartado pela OpenAI.** Do GPT-6.2 em diante ela ignora o raciocínio se o que veio antes
  mudou, e o Claude Code mexe no histórico às vezes. A conversa continua, com mais custo e possível
  perda de qualidade. `Stream.Removed()` conta os descartes; vale mostrar no painel.
- **`phase` deduzido.** A OpenAI pede que cada texto volte marcado como recado ou resposta final. O
  Claude não guarda isso; o pacote deduz: texto antes de uma ferramenta é recado.
- **Servidores compatíveis** variam muito. Os testes cobrem falta de `[DONE]`, índice repetido, id
  vazio, erro no meio, erro solto, `content` em lista e argumentos em objeto (só no Chat); outros desvios
  vão aparecer. As mensagens de erro de outros servidores nos testes foram escritas por nós, não capturadas.
  O raciocínio em lista da Mistral aparece, mas não volta a ela nos turnos seguintes.
- **`gpt-6-sol` e `gpt-6-luna` no Chat** só aceitam ferramentas com esforço `none`: use a Responses.
- **Evento final grande.** A OpenAI repete a resposta inteira no último evento. Ele fica na memória
  por um instante, com limite de 64 MB.

## Testes e desempenho

- Revisão independente em 29/12: 21 defeitos corrigidos, com teste para cada um. Cobertura de 92% das linhas.
- 3 fuzz de 20 s cada, sem falha.
- Pedido de 4 MB: 40 a 47 ms e 18 MB alocados. Estimar tokens dele: 66 ms, porque agora converte antes de
  contar. As proporções da estimativa, acima, são de antes da revisão; o peso do texto não mudou.
- Streaming: 1,3 µs por pedaço de texto. Depois de 64 MB de resposta, menos de 2 MB guardados.

- Router (`claude_router_openai_test.go`, 30/12): os 11 pontos, os dois formatos, com e sem streaming, troca,
  corte, ping, contagem, chave que não vaza e recusa do modo direto. `TestClaudeRouterLiveOpenAI` passa o Claude
  Code de verdade por um servidor falso da Responses: uma ferramenta vai e volta, e a conversa passa por
  Anthropic, OpenAI, Anthropic e OpenAI.
- Defeito corrigido ao ligar: `StripReasoning` refazia a lista de mensagens quando a marca `oaib1.` só aparecia
  num texto da conversa, e o corpo deixava de ser idêntico.

## Só um teste com chave real responde

1. Se o `id` do raciocínio é aceito de volta com `store: false`, e se o histórico refeito conta como igual
   (`input_transformations` vazio) numa conversa longa.
2. Se `phase` é aceito em todos os modelos a partir do GPT-5.4.
3. Se `include: reasoning.encrypted_content`, `reasoning.summary` e `additional_tools` valem para todos os
   modelos e contas; o resumo pode exigir verificação da organização.
4. O texto exato dos erros de contexto, de limite por minuto e de cota.
5. Se o Claude Code compacta, tira o raciocínio e abaixa o esforço com os textos que montamos.
6. Se centenas de ferramentas MCP são aceitas num pedido.
7. Quanto do cache é aproveitado entre turnos.
8. Em que ponto do `system` vem a identificação `x-anthropic-billing-header: cc_version=`. O nome foi
   confirmado no binário do Claude Code 2.1.358; o pacote só a descarta se ela começar um bloco.
9. Quais modelos aceitam `configuration_update` e `additional_tools` (o corte no GPT-5.4 é dedução), e se
   `allowed_tools` aceita ferramenta que entrou por `additional_tools`.
10. Se um raciocínio sozinho é mesmo recusado.
11. Se um servidor da Anthropic com raciocínio de limite fixo aceita uma ferramenta em andamento sem o bloco de
    raciocínio dela, quando a troca acontece no meio do turno.

## Perguntas para o Rodrigo

Sem número aqui; a conversa principal numera ao perguntar.

- Quais servidores só com Chat interessam primeiro? Vale testar cada um antes de oferecer pronto.
- Pode criar uma chave de API da OpenAI só para estes testes, com teto de gasto baixo?

## Fontes lidas em 2026-12-29

OpenAI (`https://developers.openai.com/api/docs/guides/`): `migrate-to-responses`, `streaming-responses`,
`function-calling`, `tools-tool-search`, `reasoning`, `keep-prefix-unchanged`, `images-vision`,
`prompt-caching`, `token-counting`, `conversation-state`, `rate-limits`, `error-codes`, `compaction`,
`structured-outputs`; referência de `GET /models` em
`https://developers.openai.com/api/reference/resources/models/methods/list`; especificação em
`https://github.com/openai/openai-openapi` (`openapi.yaml`).

Anthropic: `https://code.claude.com/docs/en/llm-gateway-protocol`,
`https://code.claude.com/docs/en/errors`, `https://code.claude.com/docs/en/claude-apps-gateway-config`,
`https://platform.claude.com/docs/en/build-with-claude/streaming`,
`https://platform.claude.com/docs/en/build-with-claude/handling-stop-reasons`,
`https://platform.claude.com/docs/en/build-with-claude/refusals-and-fallback`,
`https://platform.claude.com/docs/en/api/errors`.
