# Claude Studio: proxy local que escolhe o provedor

Pedido do Rodrigo em 2026-12-29. Estado (2026-12-29): **etapas 1 a 3 programadas e instaladas**,
desligadas por padrão; veja os "como ficou". A etapa 4 (OpenAI e Codex) não está ligada ao Router.

## Problema

Hoje a troca de provedor regrava o `settings.json` do perfil do `claude-studio`. Cada servidor
recusa uma coisa diferente (blocos `tool_reference`, imagens), a falta de crédito para a conversa
até a pessoa trocar à mão, e o Studio só conta o que o Claude grava no histórico, sem erros nem
tempos.

## Decisões do Rodrigo

- O `claude-studio` fala com um endereço fixo neste PC, e o proxy escolhe o provedor de cada pedido.
- O proxy sabe **quais provedores têm o modelo pedido** e só manda para eles.
- Troca automática quando o crédito acaba: **configurável**.
- Cair para outro modelo (ex.: do sem censura para o normal): **configurável**.
- Contar as requisições e ter um **painel de estatísticas** (tempo de resposta, tok/s etc.) que
  ajude a definir a prioridade dos provedores.
- Ao cadastrar um provedor, o Studio **coleta os modelos dele**. O `/model` do `claude-studio`
  lista os modelos de todos os provedores; escolher o modelo define o provedor.
- A cota pode acabar **só para um modelo** num provedor: a troca é por par provedor + modelo.
- Quer contas de vários tipos: DeepSeek, GLM, OpenAI por API e a conta do ChatGPT/Codex.
- O Claude Code oficial (`~/.claude`) fica de fora, como sempre.

## Modelos

- **Modelo lógico**: o nome que a pessoa escolhe e o Claude pede (ex.: "DeepSeek V4.1 Flash sem
  censura"). Tem uma lista em ordem de prioridade de *provedor + nome do modelo naquele provedor*,
  porque o mesmo modelo muda de nome (`-uncensored`, `-unrestricted`, prefixo do vendedor).
- **Quem tem o quê**: o proxy lê o `/v1/models` de cada provedor cadastrado, guarda com a data e
  relê de tempos em tempos. Provedor sem essa lista: vale o que a pessoa cadastrou e o que já
  respondeu.
- O Studio **sugere** equivalentes pelo nome; quem confirma é a pessoa. Sem censura e normal nunca
  são tratados como iguais sozinhos.
- Nome pedido que não é um modelo lógico: vai a quem tiver exatamente esse modelo. Ninguém tem:
  erro claro, sem trocar por outro.
- **`/model`**: uma linha por modelo lógico, sem repetir por provedor, com a descrição dizendo quem o
  atende. Caminhos do Claude Code: `modelPicker` no perfil (já usado hoje) ou a descoberta por
  `GET /v1/models` (`CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY=1`), que só aceita ids que contenham
  "claude" ou "anthropic", só é lida ao abrir e some se houver `replaceBuiltInOptions`. Decidir na
  etapa 1, conferindo se a lista muda numa sessão aberta. Provedor com centenas de modelos: a pessoa
  marca quais aparecem.
- "Modelo não existe" respondido por um provedor tira aquele par da escolha até a próxima leitura.

## Escolha do provedor

1. Os provedores do modelo pedido, na ordem da pessoa, menos os desligados, sem chave, sem crédito
   ou em descanso. Sem crédito vale para a conta toda ou só para aquele modelo, conforme a resposta.
2. A conversa **fica no mesmo provedor** enquanto ele servir: trocar perde o cache do histórico.
3. Configurações, gerais e por modelo lógico:

| Opção | Valores | Padrão |
|---|---|---|
| Quando o crédito acabar | trocar e avisar / perguntar / parar e avisar | trocar e avisar |
| Limite de uso, erro 5xx ou queda | trocar e avisar / só tentar de novo | trocar e avisar |
| Se ninguém mais tiver o modelo | parar e avisar / usar outro modelo escolhido | parar e avisar |
| Voltar ao preferido quando ele se recuperar | na próxima conversa / no próximo pedido | na próxima conversa |

- Só entram na troca os provedores que a pessoa pôs na lista do modelo, porque o histórico inteiro
  vai para eles.
- Depois que a resposta começou a chegar ao Claude, não há troca: o erro é repassado.
- Pedido recusado por conteúdo ou formato (400) não é falta de crédito e não gira a lista toda.
- "Perguntar": o proxy responde com erro claro, e o Studio mostra a escolha; nada fica pendurado.

## O proxy

- Processo próprio, separado do Studio: reiniciar o Studio não derruba conversa. O Studio o inicia,
  confere e reabre se cair. Atualizar o programa espera os pedidos em andamento.
- Nas etapas 1 a 3, só o formato do Claude (`/v1/messages`, `count_tokens`, `/v1/models`): DeepSeek,
  GLM (Z.ai) e os outros do catálogo já o falam. A conversão para o formato da OpenAI é a etapa 4.
- Escuta em `127.0.0.1` e, para o WSL, na placa do WSL, como a ponte (`ponte_wsl_listen.go`), com
  token próprio. Nunca na rede.
- Repassa cabeçalhos e corpo como chegam (lista aberta), sem guardar a resposta antes de entregar:
  os `ping` do SSE também passam. Muda só o endereço, a chave, o nome do modelo e o ajuste que o
  servidor exige. Referência: https://code.claude.com/docs/en/llm-gateway-protocol
- Ajustes por servidor saem do perfil e vêm para cá: sem `tool_reference`/`defer_loading` e com o
  cabeçalho que ignora imagens no Compute Cheap. O perfil não precisa mais mudar a cada troca.
- Trocar de provedor no meio da conversa: assinaturas de raciocínio de outro servidor podem ser
  recusadas; conferir com os provedores reais antes de ligar a troca automática.
- Chaves só no cofre e na memória do proxy. Nem chave nem texto da conversa em log ou estatística.
- Opção desligada por padrão. Desligar devolve o perfil ao modo direto de hoje, também se o proxy
  não subir.

## Medidas

Uma linha por tentativa, sem conteúdo, desde a etapa 1: hora, provedor, modelo pedido e usado,
conversa e subagente (`x-claude-code-session-id`, `x-claude-code-agent-id`), tipo do pedido
(`x-claude-code-request-class`), situação, motivo da falha, houve troca, tempos e tokens (novos, de
cache, de saída).

- **Primeira resposta**: do envio ao primeiro pedaço de conteúdo (não o `ping`).
- **tok/s**: tokens de saída ÷ tempo entre o primeiro e o último pedaço. Resposta curta demais não
  entra, porque distorce.
- **Tempo total**, **taxa de sucesso**, **falhas por motivo**, **aproveitamento do cache**,
  requisições por minuto, trocas.
- **Custo** só com preço conhecido ou digitado pela pessoa; senão "sem dados". Saldo onde o provedor
  informa.
- Mediana e p95, não só média, e sempre com o número de amostras. Poucas amostras: a tela diz.

## Painel

Configurações › IA e voz › Claude Studio, na aba Estatísticas (ver "Etapa 3: como ficou"): período (hoje, 7 e 30 dias), filtro por
modelo, uma tabela comparando os provedores **do mesmo modelo**, gráficos ao longo do tempo e a
lista das últimas falhas e trocas. A prioridade é mudada ali mesmo. O Studio pode sugerir uma ordem
e dizer por quê; quem aplica é a pessoa.

## Etapas

1. Proxy, quem tem cada modelo, prioridade e troca manual, contagem e medidas gravadas.
2. Troca automática, com as opções acima.
3. Painel. As medidas já existem desde a etapa 1.

4. OpenAI por chave de API e pela conta do ChatGPT/Codex: converter o pedido e a resposta (texto, ferramentas, imagens, raciocínio e
   streaming). O `claude-router-go` já tem essa conversão, e ela é o ponto de partida.

## Etapa 1: como ficou

Código: `bethstudio-web/claude_router*.go`, `frontend/src/components/ClaudeStudioRouter.tsx`.

- **Programa**: `bethstudio-tool.exe claude-studio-router`. Já é instalado, não abre janela, o
  instalador já o renomeia quando está em uso e ele não se confunde com o Studio único.
- **Vida**: o Studio confere a cada 5 s e reabre, no máximo 3 vezes em 10 minutos; depois avisa uma
  vez e espera "Tentar de novo". O proxy sai sozinho quando a opção é desligada.
- **Porta**: 47941, ou a próxima livre na primeira vez; depois fica fixa. A porta é a trava de uma
  instância só. Na atualização, a versão nova pede a porta, e a antiga termina o que está em
  andamento (até 30 min) antes de sair.
- **Arquivos** (o proxy só lê): `claude-studio-router.json`, `claude-studio-modelos.json` e as medidas
  em `claude-studio-router/medidas-*.jsonl` (31 dias, 256 MB no total; eram 64 MB até a etapa 3). Token e chaves no cofre.
- **Escolha**: só em `rtrSnap.candidates` (`claude_router.go`). A etapa 2 entra ali. O motivo de cada
  falha já é classificado e gravado.
- **`/model`**: `modelPicker` no perfil. A descoberta só aceita ids com "claude" ou "anthropic" e só é
  lida ao abrir. Conferido no Claude Code 2.1.358: a lista **muda numa sessão aberta**. A descrição
  traz os provedores em ordem alfabética, para a prioridade não mexer no perfil.
- **Tool search**: o proxy converte `tool_reference` em texto e tira `defer_loading` só para o servidor
  que não aceita, por pedido. O perfil não desliga mais a função, e a conversa passa de um servidor
  a outro nos dois sentidos.
- **Assinatura de raciocínio**: o proxy só mexe depois de uma recusa com `fixedThinking`. Com servidor falso que recusa a assinatura alheia
  (400), o Claude Code 2.1.358 tirou os blocos e repetiu sozinho, com o histórico inteiro. Os
  provedores reais ainda não foram conferidos.
- **Nosso erro "ninguém atende" é 400**: com 401 ou 403 o Claude relê a chave e repete 10 vezes.
- **Ligar** guarda o `settings.json` em `settings.json.beth-direto`; desligar devolve as chaves do
  provedor de lá, com ou sem o proxy de pé. Não liga se não conseguir ler a chave do provedor em uso.
- **WSL**: só entra depois da regra do firewall (um clique, com permissão de administrador) e de a
  distro alcançar o proxy. Até lá, fica no modo direto.
- **Diferente do desenho**: "modelo não existe" ainda não tira o par da escolha (seria troca
  automática, etapa 2).

Limites conhecidos: depois de ligar o PC, o `claude-studio` só funciona com o Router quando o Studio
abrir; o contexto máximo é um só por perfil (o do modelo de início); os cartões contam as requisições
do Router como "sem provedor identificado" (o número por provedor fica na tabela do Router).

## Etapa 2: como ficou

Troca automática, avisos e Mac/Linux (2026-12-29). Código em `bethstudio-web/`: `claude_router_auto.go`
(regras e escolha), `claude_router_mem.go` (o que o Router lembra), `claude_router_proxy.go`
(tentativas), `claude_router_watch.go` (avisos, saldo, "Tentar agora").

- **O que tira um provedor da escolha**: crédito ou cota (402, ou o texto do erro em 400/403/429),
  chave recusada (401), limite (429), servidor (5xx), rede e modelo inexistente. O texto só conta
  quando está no campo da mensagem de erro. Qualquer outro 400, 403 ou 413 é do pedido: vai ao Claude
  sem alteração e não gira a lista (`tool_reference`, imagem, `thinking` de outro servidor, conversa
  longa). É o texto original que o Claude Code usa para se recuperar.
- **Conta ou modelo**: crédito vale para a conta, a não ser que a mensagem fale do modelo. Chave e
  rede valem para a conta; limite, servidor e modelo inexistente, só para aquele modelo.
- **Descanso**: crédito até a data informada (no texto ou em `retry-after`), ou 15 min dobrando até 6 h;
  chave 30 min até 6 h; limite, servidor e rede 1 min até 10 min; modelo 6 h ou até a lista lida de
  novo o trazer. Acaba antes com saldo maior, teste aprovado, chave ou endereço trocados, "Tentar agora"
  ou um pedido respondido. 429 com volta em 10 min ou mais conta como cota.
- **Tentativas**: falha passageira repete uma vez no mesmo provedor. No máximo 6 tentativas e 3 min.
  Em streaming, 2 min sem resposta também troca. Um erro como primeiro evento ainda permite trocar;
  depois do primeiro conteúdo, não: o erro é repassado e vale para o pedido seguinte.
- **Conversa**: a chave é o id da sessão mais o modelo pedido. Os subagentes têm o mesmo id e ficam no
  provedor da conversa: é previsível e aproveita o cache. Mudar a prioridade à mão move todas.
- **Ninguém livre**: o Router tenta quem volta antes, em vez de recusar sem perguntar. Assim ele se
  recupera sozinho de um descanso errado.
- **Perguntar e parar**: erro 400 com o motivo e o que fazer. O pedido não fica pendurado nem é
  repetido pelo Claude Code.
- **Nome fora do `/model`** e contagem de tokens nunca trocam.
- **Memória**: `<dados>/claude-studio-router/memoria.json`, sem chave nem texto de conversa. Sobrevive
  ao reinício e serve às duas versões durante uma atualização.
- **Avisos**: um por acontecimento. Falhar de novo pelo mesmo motivo em até 6 h não avisa outra vez.
- **Medidas** (para a etapa 3): uma linha por tentativa, com `try`, `switched`, `from`, `from_why` e
  `other`.
- **Mac e Linux**: o Studio inicia o Router numa sessão própria (`setsid`), em 127.0.0.1, com o token
  num arquivo 0600 do perfil. No Mac o programa é o `bethstudio-tool` do `.app`; no Linux, o próprio
  `bethstudio-web`. Com o app aberto de uma cópia temporária do macOS, o Router não liga e diz por quê.
  Ainda não foi testado num Mac nem num Linux de verdade.

## Etapa 3: como ficou

Aba **Estatísticas** (2026-12-29). Código em `bethstudio-web/`: `claude_router_board.go` (leitura e contas),
`frontend/src/components/ClaudeStudioStats.tsx` e `frontend/src/lib/claudeStats.ts`. Rota
`GET /api/claude-studio/router/stats?dias=1|7|30&model=&side=`.

- **De que lado veio** (`side`): pelo endereço local em que o Router recebeu a conexão. 127.0.0.1 é
  `windows`; o endereço da placa do WSL é `wsl:<distro>` com uma só distro aplicada e `wsl` com mais de
  uma, porque todas usam a mesma rede. Com a rede espelhada do WSL os dois chegam por 127.0.0.1:
  `windows+wsl`. Fora do Windows, `local`. Medida antiga não tem o campo: "não registrado".
- **Quem foi melhor**: mediana com intervalo de 95%; só há vencedor se os intervalos não se encostam.
  Falhas, por teste de duas proporções. Mínimo de 20 medidas (30 tentativas nas falhas). A pior
  espera (p95) só é comparável a partir de cerca de 110 medidas. Sem nota única: cada medida diz o seu.
- **O que conta**: a falha é de quem falhou, mesmo que outro tenha respondido depois. Cancelada pela
  pessoa não é falha. Troca feita à mão não é troca automática. Primeira resposta só em streaming.
- **Custo**: não aparece. O Studio não tem o preço de cada provedor.
- **Leitura**: só o que foi acrescentado aos arquivos desde a última vez, em contagens compactas, e só
  quando a aba pergunta (a cada 15 s, visível). A memória é solta 3 min depois. Com 500 mil linhas
  (201 MB): 30 dias em cerca de 1,1 s na primeira vez e 0,15 s depois, com 23 MB guardados.
- **Limite dos arquivos**: 64 MB guardavam cerca de 170 mil linhas, menos que 30 dias de uso pesado.
- **Abrir pelo menu**: Ferramentas grava `bethstudio.cstTab` e abre Configurações na seção.

## Raciocínio por servidor: como ficou

O Claude Code 2.1.358 pede `thinking: {"type":"adaptive"}`. O Compute Cheap não entende e responde sem
raciocinar: 0 de 1.801 mensagens com raciocínio e 11 laços, contra 4.476 de 5.020 e nenhum laço com o
mesmo modelo no provedor anterior (medido em 29/12/2026). A documentação dele só mostra `enabled` com
`budget_tokens` menor que `max_tokens`. O campo `fixedThinking` do catálogo, resolvido pelo servidor
como `noToolSearch`, liga o ajuste.

- **No Router** (`rtrFixThinking`): `adaptive` vira `{"type":"enabled","budget_tokens":N}`; o resto do
  corpo fica byte a byte. N sai do esforço (low 2048, medium 8192, high 16384, xhigh 24576, max 32768),
  até metade de `max_tokens`. Fica como veio com menos de 1024, sem `max_tokens`, com `tool_choice` any
  ou tool (não combina com `enabled` na API da Anthropic), `disabled`, ausente e na contagem de tokens.
- **Recusa** (`claude_router_think.go`): se o servidor responde "pedido inválido" ao ajuste, o Router
  tenta, na mesma tentativa, uma segunda forma ainda com `enabled`. Se o motivo é a soma do pedido com a
  resposta, o orçamento cai para 1024. Senão, inclusive em "prompt is too long", saem os blocos antigos de `thinking` e
  `redacted_thinking`. Só se ela também falhar o pedido vai como o Claude mandou, e a conversa fica sem o
  ajuste por 30 min (dobra a cada recusa seguida, até 4 h). Sem aviso, sem descanso e sem troca.
- **Quais blocos saem:** o pedido não diz de que servidor veio cada bloco. Só se tem certeza dos que
  passaram por este processo do Router, que guarda o hash de cada assinatura (na memória). O corte é
  no último bloco que não se sabe ser do servidor atual, e tudo antes dele sai, menos os que são dele no
  turno em andamento: a DeepSeek pede o raciocínio de volta junto das ferramentas. Se todos são dele,
  saem os dos turnos anteriores. Mensagem que ficaria vazia ganha `(no content)`.
- **Pedidos seguintes:** a forma aceita fica em `memoria.json` por conversa, subagente e provedor (só
  hashes) e vale direto, também depois de reiniciar o Router. O corte é um ponto fixo do histórico,
  então o começo do corpo é igual em todo pedido e o cache continua; os blocos novos ficam. Depois de um
  `/compact` o ponto não existe mais e nada sai. O limite menor e a pausa de 30 min acabam quando o pedido encolhe um terço.
- **Diagnóstico:** cada recusa grava no `router.log` o status, a forma tentada, o tamanho, quantos
  blocos havia e o motivo do servidor (`rtrCleanErr`: até 300 letras, sem a chave; palavra que está no
  pedido ou entre aspas só passa se for do vocabulário de erros de API).
- **Medidas:** `thought` (a resposta trouxe raciocínio) e `think`: `ligado`, `sem_antigos`,
  `limite_menor`, `recusado` (respondeu sem o ajuste) ou `pausado` (nem tentou, por recusa recente). Nas
  medidas de antes, `pausado` aparecia vazio. Nada do texto.
- **Sem o Router** (`claude_studio_thinking.go`): sozinhas, `MAX_THINKING_TOKENS` e
  `CLAUDE_CODE_DISABLE_ADAPTIVE_THINKING` não têm efeito com um modelo que o Claude Code não conhece.
  Com `modelOverrides` ele o trata como Sonnet 4.6 (ou Opus 4.6), e as duas passam a valer. A janela
  também passa a ser a deles, 200 mil; por isso os nomes no perfil levam `[1m]`, e o ajuste só é feito
  em modelo de 1 milhão. Uma sessão com o nome puro fixado por `/model` ficaria com 200 mil: é
  preciso escolher o modelo de novo. O cadastro guarda o nome sem `[1m]`.
- **Custo:** só neste servidor. Num pedido de 5,4 MB com 710 blocos: 37 ms, ou 95 ms tirando os
  blocos. Uma recusa custa mais um ou dois envios da conversa inteira.
- **Recusa real de 29/12 (Windows, 711 blocos do provedor anterior):** `prompt is too long: 1202415 tokens >
  1048447 maximum`. A mesma conversa, sem o ajuste, tinha 920 mil tokens: com `enabled` o Compute Cheap
  conta os blocos antigos, e sem ele não conta. A primeira versão (`5e3e940`) baixava o limite nesse
  caso, o que não adianta; agora saem os blocos antigos.
- **Conferido em 29/12, das 16:22 às 16:33, com o `71ac5ef` instalado:** no WSL (sem blocos de outro
  provedor), 25 de 31 respostas com raciocínio e nenhuma recusa; antes, 0 de 1.801. No Windows, 0 de 12:
  recusado na primeira tentativa (item acima). **Ainda não está provado que os laços acabaram.** O
  ajuste sem o Router só foi provado com servidor falso.
- **Conferido em 29/12, das 17:09 às 17:21, com o `7b61446` instalado:** no WSL, 58 de 59 respostas com
  raciocínio. No Windows, a mesma conversa dos 711 blocos foi recusada uma vez, aceita sem os blocos
  antigos (`sem_antigos`) e seguiu assim nas 18 respostas; 8 trouxeram raciocínio, e as outras são curtas
  (até 785 tokens). Amostra pequena: continua sem prova de que os laços acabaram.
- **Laços não eram do Router:** 2 dos 11 aconteceram com o WSL ligado direto ao Compute Cheap. Que a
  falta de raciocínio os cause é a hipótese mais provável.

## Compactar ao chegar em: como ficou

Código em `bethstudio-web/claude_studio_compact.go` (2026-12-29). O campo fica no cadastro do provedor, ao
lado do contexto: vazio (o padrão do Claude Code) ou de 100 mil até o contexto do modelo. O Claude Code
compacta um pouco antes do número.

- **No perfil:** a chave `autoCompactWindow` do `settings.json`, e não `CLAUDE_CODE_AUTO_COMPACT_WINDOW`, que
  desligaria o `/autocompact`. O que a pessoa escolhe com ele fica em `modelSettings.<modelo>` e vence a
  chave naquele modelo; o Studio não toca nisso. Se a pessoa tem a variável, ela também vence, e segue só
  limitada ao contexto, como antes.
- **Só em sessão nova:** o Claude Code 2.1.358 lê a chave ao abrir (conferido também com `modelSettings`). Uma
  sessão já aberta fica com o número de antes; nela, `/autocompact 800k` vale na hora. A variável não foi
  usada mesmo assim, para não desligar o comando.
- **O valor da pessoa volta:** `BETHSTUDIO_AUTO_COMPACT`, no `env` do mesmo arquivo, guarda o número que o
  Studio pôs e o que havia antes (`800000:500000`). O Claude Code não usa essa variável. Um número escrito à
  mão por cima do nosso fica, até o do cadastro mudar.
- **Com o Router:** o perfil é um só e não muda na troca de provedor. Vale o número do modelo de início ou,
  sem ele, o **menor** entre os provedores ligados nele, em qualquer ordem, para a conversa caber em quem
  assumir. Vale para a sessão inteira, também se ela escolher outro modelo no `/model` (como o contexto).
- **Cadastro que já existia:** ao abrir, o Studio põe 800 mil no Compute Cheap (pelo servidor, não pelo
  nome) se o campo está vazio e o contexto comporta. Uma vez por provedor (`compact_seen`): campo limpo
  depois pela pessoa não volta. Com o Router ligado, chega ao arquivo dos perfis em cerca de 1 minuto; sem ele, o
  cartão mostra que há mudança a aplicar.
- Mudar só este campo não apaga o teste da chave nem a lista do `/model`.

## Conversa que não cabe mais: como ficou

Código em `bethstudio-web/claude_router_fit.go` (2026-12-29). Caso que motivou: pedidos de 5 MB recusados com
`prompt is too long`. O Router responde o mesmo erro na hora, e o Claude Code compacta sozinho. Opção na aba
Troca automática: `compactar` (padrão) ou `desligado`.

- **Limite:** o que o provedor informou numa recusa (`memoria.json`, por provedor e modelo, 7 dias; cai se
  mudar o endereço ou a chave, ou se ele aceitar mais). Sem isso, o contexto do cadastro. Sem nenhum, não trava.
- **Tamanho:** a entrada que o provedor mediu na última resposta da mesma conversa, subagente, provedor e
  modelo, mais o texto que cresceu, contado por baixo (3/4 do peso medido, no máximo 1 token a cada 3 bytes).
  Imagem e arquivo em base64 e blocos de raciocínio não entram no crescimento. Sem medida, com outra
  primeira mensagem ou logo depois de compactar, não trava. A medida fica só na memória do processo.
- **Raciocínio no Compute Cheap:** a conta é do corpo já ajustado, e só antes do primeiro envio. Com
  `enabled`, só trava se não couber nem descontando todos os blocos de raciocínio (1 token por byte), para
  não impedir a recuperação que tira os blocos antigos. Com muitos blocos, portanto, pode deixar passar um
  pedido que será recusado.
- **Nunca travados:** compactação, auxiliares, contagem de tokens e pedido que não diz o tipo (Claude Code
  antigo ou sem os cabeçalhos).
- **Sem conversa presa:** se ela volta sem encolher ao menos 5% depois de uma trava, passa, e o provedor decide.
- **Sem troca:** não troca de provedor, mesmo que a conversa coubesse em outro da fila. É a regra que já valia
  para a recusa real (400 não troca): a conversa compacta e continua onde está.
- **Registro:** não é falha, descanso nem falta de crédito, e fica fora das contas do painel. Uma linha no
  `router.log` com os números, e na medida o motivo `nao_cabe` com `est` e `limit`.
- **Custo:** só lê o corpo de novo perto do limite (antes de enviar) ou, depois da resposta, com pedido de até
  1 MB ou conversa acima de metade do limite: cerca de 30 ms num pedido de 4,6 MB.
- **Conferido** com o Claude Code 2.1.358 e servidor falso (`TestClaudeRouterLiveFit`): um pedido retido, uma
  compactação e a tarefa seguiu, sem repetir o pedido retido. No mesmo teste, uma sessão nova compactou
  sozinha pelos 150 mil do cadastro, e o `/autocompact 900k` da pessoa venceu. Falta ver num provedor real.

## Agente repetindo a mesma chamada: como ficou

Código em `bethstudio-web/claude_router_loop.go` (2026-12-29). Caso que motivou: modelos pequenos com
contexto cheio repetiram o mesmo comando de 92 a 188 vezes (um deles começou com só 188 mil tokens:
o tamanho da conversa não explica sozinho).

Decisão do Rodrigo (pergunta 28, 2026-12-29, "28 sim"): avisar na 8ª repetição e pausar na 15ª, com
opção de desligar. A opção fica na aba Troca automática: `pausar` (padrão), `avisar` ou `desligado`.

- **Contagem:** pelo `messages` do próprio pedido, do fim para o começo. Um turno é igual ao anterior
  quando tem as mesmas ferramentas, a mesma entrada e o mesmo resultado; chamadas em paralelo comparam
  o turno inteiro. O comentário (`description`) de um comando, `cache_control` e os lembretes do Claude
  Code não contam. Aviso na 8ª, pausa na 15ª, sem campo para mudar os números.
- **Zera:** mensagem da pessoa, também a escrita com o agente trabalhando.
- **Não conta:** espera de propósito (`sleep`, `tail -f`, ferramentas de aguardar, `echo waiting`, que
  agentes usam para esperar um trabalho em segundo plano), `/compact`, auxiliares e contagem de tokens.
- **Pausa:** erro 400 com o motivo; com outro código o Claude Code insistiria. Ele ainda tenta 3
  variações do pedido em milésimos, todas barradas aqui, e para. Nada vai ao provedor, não há troca nem
  descanso, e a medida tem o motivo `laco`, fora das contas do painel.
- **Aviso:** um por laço em cada fase, na memória do processo. Só ficam gravados a conversa, a
  ferramenta e o número.
- **Custo:** 0,2 ms sem laço e 0,8 ms num laço de 15, com pedido de 4,6 MB (ler o pedido já custava 22 ms).
- **Limites:** resultado que muda a cada vez (hora, caminho temporário) não é visto como laço, nem um
  provedor que mande sempre o mesmo id de mensagem, porque o Claude Code junta os turnos num só.

## Conta do ChatGPT (Codex)

Decisão do Rodrigo (pergunta 22, 2026-12-29): **entra no roteador**, como mais um provedor. O uso da
própria conta é responsabilidade do cliente.

- O login já existe no Studio: conta por código de aplicativo (`account_oauth.go`, provedor `codex`
  em `voice.go`). O roteador usa essa conta, sem pedir outro login.
- O formato é o Responses da OpenAI, num endereço interno do Codex. O ponto de partida da conversão
  é `internal/transform/codex_*.go` do `claude-router-go`.
- Vem desligada: só entra no roteador, e na troca automática, se a pessoa a puser na lista do modelo.
  O cartão avisa uma vez que é a conta pessoal, que os termos da OpenAI limitam o uso do plano em
  outras ferramentas e que o endereço pode mudar sem aviso.
- Um cliente, a conta dele, no PC dele: sem juntar nem revezar contas de pessoas diferentes.
- Limite do plano (5 h e semanal) conta como cota esgotada, com a hora em que volta, se informada.

## `claude-router-go`

Referência de ideias (catálogo de modelos, repetição, registro de pedidos). Não será embutido: são
28 mil linhas com banco e painel próprios, e não encontramos nele a troca por falta de crédito. A
conversão para o formato da OpenAI pode ser aproveitada na etapa 4.

## Decisões de 2026-12-29 (perguntas 23 a 25)

- **23:** a conta do ChatGPT/Codex fica por último.
- **24:** o Router só funciona com o Beth Studio aberto, e é o Studio que o inicia, sozinho. O
  `claude-studio` não o inicia por conta própria. Vale para Windows, **Linux e Mac**: a etapa 1 só o
  oferece no Windows (com os terminais do WSL), e o suporte aos outros dois entra na etapa 2.
- **25:** conferido com os provedores reais (Compute Cheap e OpenCheap, 6 pedidos mínimos). Uma conversa
  com uso de ferramenta começada em um continuou no outro, nos dois sentidos, com status 200, inclusive
  levando o bloco `thinking` assinado pelo Compute Cheap ao OpenCheap. Silk não foi testado (sem
  crédito). Os pedidos foram diretos aos provedores, sem passar pelo Router.

## Decisões de 2026-12-29 (perguntas 26 e 27)

- **26:** o Router fica visível no Mac e no Linux, mesmo sem ninguém ter testado lá (vem desligado).
- **27:** chave recusada pelo provedor também troca sozinho e avisa.

## Testes ao vivo

`TestClaudeRouterLiveSwitch` e `TestClaudeRouterLiveUpdate` (com `BETHSTUDIO_TEST_CLAUDE`) falharam
em 29/12 rodando em paralelo ("o Router não abriu. Nada mudou no perfil") e passaram isolados: rodar
um por vez.

## Modelos por nome e OpenCode Go (2026-12-30)

- Decisão do Rodrigo: nome igual (sem diferença de maiúsculas) em vários provedores é um modelo só, com fila;
  nome diferente é outro modelo. O Router não monta fila com modelos diferentes. `/model` mostra só os marcados.
- **OpenCode Go converte o formato no servidor dele.** Pelo endereço `/anthropic`, com o Claude Code real, uma
  leitura de arquivo com `Read` e a resposta final funcionaram em `glm-5.3-fast`, `deepseek-v4.1-flash-fast` e
  `kimi-k3.1-pro-fast` (a lista dele os marca só como Chat Completions), `qwen3.8-flash` e `claude-haiku-5-5`.
  Não testados: os que ele marca como Responses (GPT, Grok, Muse, Subq), o Gemini, imagem e conversa longa.
- Teste com `claude -p` no perfil: use `--settings '{"disableAllHooks":true}'`. Com `--strict-mcp-config` a ponte da
  sessão não entra, e o gancho `ponte-hook` espera até 90 s por ela.
- Pergunta 41 (abrir um agente novo pelo mapa do grupo): aprovada em 2026-12-30; está em
  `2026-12-29-grupos-de-agentes-design.md`, seção "Abrir um agente novo no grupo".
