# Conversa com IA no celular: API v1

Rotas do Studio do PC usadas pelo app (`phone_ia.go`; motor em `internal/iachat`). Todas exigem a sessão do
celular. Fora do `GET`, o pedido leva `Origin: https://<domínio>` e `Content-Type: application/json`.

| Rota | Função |
| --- | --- |
| `GET /api/phone/ia/catalogo?todos=1` | `versao`, `ligado`, provedores e modelos que podem ser usados, preços com data, consentimento deste aparelho, gasto e limite do mês, `indisponiveis` (têm chave que não serve, ou o PC bloqueou) com o motivo, `aceitos` (nomes de quem serve com chave). Sem `todos=1`, um provedor com centenas de modelos manda só os escolhidos e `mais_modelos` |
| `POST /api/phone/ia/consentimento` | `{provedor, aceito, versao}`; `versao` é o `consentimento_versao` **do provedor** no catálogo (1 se ausente) |
| `GET /api/phone/ia/conversas?antes=<atualizada>` | `{conversas, mais, apagadas}`, 50 por vez, a mais nova primeiro |
| `GET /api/phone/ia/conversas/{id}?tenho=<marca>` | a conversa com `marca`, ou `{igual: true}` |
| `PATCH /api/phone/ia/conversas/{id}` | `{titulo}` |
| `DELETE /api/phone/ia/conversas/{id}` | apaga do PC e para a resposta |
| `POST /api/phone/ia/conversas/{id}/mensagens` | `{id, revisao, texto, provedor, modelo}` ou, para gerar de novo, `{id, revisao, refazer, provedor, modelo}` → `{resposta_id, revisao, titulo}` |
| `GET /api/phone/ia/respostas/{id}/eventos?depois=N` | próximos eventos; espera até 20 s |
| `POST /api/phone/ia/respostas/{id}/parar` | para a resposta |
| `POST /api/phone/ia/respostas/{id}/permissao` | `{pedido, permitir, sessao}`: responde a um pedido de permissão. `sessao: true` (opcional) permite a mesma ferramenta até a conversa fechar no PC. Repetir a mesma resposta vale; 404 ou 409 `pedido_vencido` = não está mais aberto |

- O `id` da conversa e o do envio nascem no celular (`[A-Za-z0-9_-]{8,64}`). Repetir o envio com o mesmo `id`
  devolve a mesma resposta; com outro conteúdo, 409 `id_usado`. A resposta traz o `envio` que a pediu.
- `revisao` 0 cria a conversa. Valor velho: 409 `revisao`.
- O envio aceita `permissoes: true`: o app mostra pedidos de permissão. Sem isso (app anterior), o que precisaria de
  permissão é negado na hora e a resposta continua.
- Evento: `{n, tipo: "texto", texto}`, `{n, tipo: "fim", resposta}`, `{n, tipo: "uso", uso}` (o que está em uso; sem
  `uso` = acabou), `{n, tipo: "pedido", pedido: {id, servidor, ferramenta, detalhe, sessao}}` (`sessao: true` = aceita "Permitir nesta conversa") e `{n, tipo: "respondido",
  pedido: {id}}` (sai da tela). Tipo novo nunca usa o campo `texto`: um app anterior o somaria à resposta. `reinicio: true` diz que a numeração não
  vale mais: troque o texto por `resposta` e continue de `ultimo`.
- Situação: `aceita → chamando → recebendo → pronta | parada | falhou | interrompida`.
- Erro: `{error, codigo}`. Códigos: `desligado`, `provedor`, `modelo`, `consentimento`, `consentimento_versao`,
  `limite` (402, com `gasto` e `maximo_usd`), `ocupada`, `muitas`, `revisao`, `id_usado`, `texto_grande`,
  `conversa_longa`, `cota`, `entrar`, `versao`, `programa` (estes quatro na resposta, não no envio), `apagada` (410), `nao_encontrada`, `disco`, `gasto_ilegivel`, `login`, `pedido`.
- Consentimento: a versão 2 obriga a mostrar os `avisos` do provedor (país, treino, idade). O app que só conhece a 1
  recebe 409 `consentimento_versao` ao aceitar. O que já foi aceito de Anthropic e OpenAI (versão 1) continua valendo.
- 404 sem `codigo` no catálogo: Studio antigo.
- No PC: `GET`/`POST /api/ia-chat` (`{ligado, limite_usd, liberados}`) e `POST /api/ia-chat/apagar`.

## Contas logadas e provedores do Claude Studio

Além das chaves de API, respondem à conversa os **programas oficiais** já instalados e logados no PC (`prog.go`,
`phone_ia_sources.go`). Eles vêm primeiro no catálogo, com os campos novos `tipo` (`conta` ou `provedor`), `uso` (o
que a conversa gasta) e `so_site` (`politica` é só o site da empresa). Modelo sem `entrada`/`saida`: sem preço por
token. Um app anterior ignora os campos novos e mostra estas origens como as outras; só os textos fixos dele falam em
chave de API, e por isso os `avisos` dizem como cada uma responde.

| `id` | Programa | De onde vêm os modelos |
| --- | --- | --- |
| `conta-claude`, `conta-claude-…` | Claude Code, na conta logada de cada perfil | o próprio programa |
| `conta-codex`, `conta-codex-…` | Codex, na conta do ChatGPT de cada `CODEX_HOME` | o próprio programa |
| `studio-<id>` | Claude Code apontado para o provedor do Claude Studio | o cadastro, o Router e a lista que o provedor publica |

- **O login.** O Studio nunca lê, copia nem envia o token: quem usa é o programa, sem modificação. O ambiente vai sem
  `ANTHROPIC_*`, `CLAUDE*`, `OPENAI_*` e `CODEX*`, para uma chave esquecida no Windows não ser cobrada no lugar da
  assinatura. A conta guardada no Studio por token não entra. A chave do provedor do Claude Studio sai do cofre pelo
  `apiKeyHelper`, como nos terminais.
- **Isolamento.** Pasta vazia, só a web e os servidores MCP (abaixo): nenhum terminal, ferramenta de arquivo, hook, skill,
  plugin ou `CLAUDE.md`, e nada gravado: não aparece nas sessões do programa nem do Studio. No Claude, as opções estão em `ClaudeArgs`; o `@arquivo` no texto é
  lido pelo próprio programa, sem ferramenta, e quem impede é `CLAUDE_CODE_DISABLE_ATTACHMENTS=1`. No Codex, a trava é
  `environments: []`, conferida na resposta; a mensagem entra por `thread/inject_items`, porque no `turn/start` um
  `$nome` carregaria a skill. Outra ferramenta pedida mesmo assim encerra o programa.
- **Limite do Codex.** Ele sempre envia junto o `AGENTS.md` pessoal de `CODEX_HOME`: não há opção para desligar. O
  aviso diz isso quando o arquivo existe.
- **Ciclo de vida.** O programa abre quando a pessoa entra na conversa (o primeiro `GET conversas/{id}`), sem mandar
  nada, e só se ela já permitiu aquela empresa. Fecha 3 min depois da última leitura, ou 15 min depois da última
  mensagem. No máximo 3 abertos; o parado há mais tempo sai primeiro. Trocar de modelo, gerar de novo ou voltar depois
  abre outro, com o histórico do PC junto da mensagem. **Parar** encerra o processo. No Windows um Job Object fecha
  tudo se o Studio cair; no Mac e no Linux a entrada fecha e o programa termina.
- **Dinheiro.** Nada disso entra no limite em dólares nem reserva valor; a resposta vem com `cota: true`. Cota acabada:
  código `cota`, com o dia e a hora de volta quando o programa informa ("resets Jan 6, 9pm" vira "Volta em 06/01, às
  21:00"). Até lá a origem aparece em `indisponiveis` e também no fim de `provedores`: um app anterior só olha
  `provedores` ao escolher, e sem ela trocaria de empresa sozinho. Limite de um modelo só não tira a origem da lista.

### Web, servidores MCP e permissões (2027-01-02)

| | Web | Servidores MCP | Roda direto | Pergunta |
| --- | --- | --- | --- | --- |
| Claude, conta logada | busca e leitura | `mcpServers` do `.claude.json` do perfil (escopo de usuário) | web, leitura da ponte, ferramenta que se declara só de leitura e o que `permissions.allow` libera | o resto |
| Claude Studio | só leitura | os do perfil padrão | idem | o resto |
| Codex | busca | `mcp_servers` do `config.toml` | web, `approval_mode = "approve"` e ferramenta que se declara só de leitura | o resto |
| Chave de API direta | não | não | | |

- **Regras da pessoa.** Do `settings.json` só entram as de `mcp__*`, `WebSearch` e `WebFetch` (`ClaudeRules`); `deny` e
  `ask` valem mais que `allow`. O modo de permissão dela não entra (automático, `bypassPermissions`, `approval_policy =
  "never"` do Codex): página da web e mensagem de terceiros podem trazer instruções maliciosas.
- **Pedido.** No Claude, `can_use_tool` pela saída do programa; no Codex, `item/tool/requestUserInput` da ferramenta em
  andamento. Qualquer outro pedido é recusado. Espera 2 min (`Deps.AskWait`) e vira "não". Argumentos ficam só na memória
  e no celular; nem eles nem os resultados vão para log ou arquivo.
- **Só de leitura.** É o que a ferramenta declara (`readOnlyHint`), e não uma garantia. O Claude não manda isso no pedido:
  o Studio pergunta na hora (`mcp_status`), e sem resposta em 1 s a pessoa decide. O pedido que nasce de uma regra de
  perguntar vem marcado (`decision_reason_type: "rule"`) e sempre vai à pessoa. As três ferramentas de leitura da ponte
  são liberadas pelo nome exato; enviar pergunta.
- **Permitir nesta conversa.** Vale para aquela ferramenta daquele servidor, nunca para o servidor inteiro. Fica só na
  memória, junto do programa aberto: some quando ele fecha, inclusive ao tocar em **Parar** ou trocar de modelo. Não é
  oferecido quando a pessoa mandou perguntar sempre (regra `ask`, ou `approval_mode = "prompt"` no Codex).
- **Chaves dos servidores.** O Claude recebe o caminho do `.claude.json` e o lê sozinho; nada é copiado. Login OAuth de
  um servidor MCP feito no perfil da pessoa não vale nos provedores do Claude Studio, que usam outra pasta.
- **O que um servidor MCP alcança.** O que ele foi feito para alcançar, arquivos e programas do PC inclusive. A trava é a
  permissão, e uma regra `allow` da pessoa para um servidor vale aqui também.
- **Busca fora da Anthropic.** O `WebSearch` do Claude usa uma ferramenta do servidor da Anthropic. Nos dois provedores
  testados, um a recusou com erro 400 e o outro não terminou em 2 min. Por isso ela só é oferecida na Anthropic.
- **Servidor lento ou quebrado.** O Claude espera os servidores na primeira mensagem, no máximo 3 s (`MCP_TIMEOUT`); o
  que não abriu fica fora daquela conversa. O programa abre ao entrar na tela, e esse tempo corre enquanto a
  pessoa escreve (conferido com 6 s de tela aberta: 1ª mensagem com as ferramentas, sem espera). O Codex espera até 1 s.
- **Ponte.** `ponte_conversa.go`: identidade dada pelo Studio (`BETHSTUDIO_PONTE_CONVERSA`), que some com o programa.

1ª palavra no Claude Haiku, com o programa já aberto, três conversas de três mensagens cada, na mesma hora: antes 0,55 a
1,22 s (mediana 0,73); com 4 servidores MCP configurados, 0,60 a 0,77 s (mediana 0,70). Sem esperar a abertura: 0,86 e 0,84 s.

Por que manter aberto, medido em 2027-01-01 num PC com Windows 10, com um provedor local (só o tempo do programa):

| | 1ª mensagem | Seguintes | Texto aos poucos |
| --- | --- | --- | --- |
| `claude -p` por mensagem, com `--resume` | 0,13 s | 0,13 a 0,14 s | sim |
| `claude -p` aberto, `--input-format stream-json` | 0,12 s | 0,01 s | sim |
| `codex exec --json resume` | 0,51 s | 0,14 a 0,17 s | **não**: só a resposta pronta |
| `codex app-server` aberto | 0,13 s para abrir | 0,01 s | sim |

O `--resume` também exigiria gravar a conversa na pasta do programa, onde ela apareceria como sessão e continuaria depois
de apagada aqui.

Testes com os programas instalados, em `bethstudio-web`: `BETHSTUDIO_IA_PROGRAMAS=isolamento go test -v -run
TestIAProgramsIsolated .` (provedor falso que pede ferramentas à força; não usa login) e, com `lista` ou `enviar`,
`-run TestIAProgramsReal` (as contas deste PC; `enviar` gasta cota). As ferramentas: `isolamento` com `-run TestIAProgramsTools`, e `ferramentas`
com `-run TestIAProgramsToolsReal` (gasta cota).

## Arquivos em `<dados>/conversas-ia/`

`c-<id>.json` (uma conversa), `gasto.json` (gasto por mês e reservas), `config.json`, `consentimentos.json` e
`apagadas.json` (só os ids). Em `programas/`, a pasta vazia e a configuração de cada provedor do Claude Studio (0600),
sem texto de conversa. A chave do cofre não fica nela; um comando de chave importado de um perfil vai como estava, e
pode ter a chave escrita dentro. Nada disso entra nas cópias das configurações. Sem cifra própria.

## Gasto

Antes de chamar, o PC reserva o máximo que o pedido pode custar: um token por byte do histórico, 1.000 de folga e mais 16.000
tokens de saída. Gasto do mês + reservas + este máximo acima do limite: recusa. No fim vale o que o provedor
informou. Sem essa informação: conexão cortada, erro do servidor ou Studio fechado no meio contam a reserva
inteira; **Parar** conta uma estimativa por cima (400 tokens por segundo). É estimativa; quem manda é a fatura.

Repete sozinho só o que não pode ter sido cobrado: conexão que não abriu (até 2 vezes) e 429 com `Retry-After`
de até 30 s (1 vez).

## Modelos, preços e credenciais

Provedores, termos, preços e chaves: [phone-ia-provedores.md](phone-ia-provedores.md).

Lista fixa em `internal/iachat/catalog.go`, com a data da conferência (`PricesCheckedAt`) e as páginas usadas.
Para mudar: conferir na documentação oficial, trocar a data e rodar os testes. Endereço e modelo não são
configuráveis. Nestes pedidos diretos, cada provedor aceita só o formato de chave dele, e só a do cofre: variável de
ambiente, login do Claude (`sk-ant-oat…`) e token do ChatGPT são recusados antes de qualquer chamada.
