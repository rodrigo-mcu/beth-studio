# Ponte: caixa de entrada persistente, outros agentes e nome estável — desenho

Data: 2026-12-02. Pedido do Rodrigo (texto integral no fim). Base:
`2026-10-31-ponte-agentes-design.md` (a ponte) e
`2026-12-02-pausa-combinada-design.md` (o Studio na ponte).

## Problema

A ponte só entregava a quem estava registrado e esperando. Agentes que entram,
fazem algo e saem (Grok CLI, Cursor, Codex, um Claude fechado) perdiam a
mensagem ("ninguém responde por X"). Também apareceu uma sessão com o nome de
outra (a da pasta do app como BETH-STUDIO).

## 1. Caixa de entrada persistente

- **Agente conhecido**: todo agente que já entrou na ponte fica num cadastro
  (`id`, nome, lado, pasta, ferramenta, apelidos, visto pela última vez).
  Sai do cadastro 7 dias depois de visto pela última vez, se não tiver nada
  guardado. Máximo 200 conhecidos (sai o ausente mais antigo sem mensagens).
- **Caixa** por agente (pelo `id`): as mensagens ainda não entregues. Toda
  mensagem passa por ela; o agente ligado a recebe na hora (como antes), o
  ausente quando voltar.
- **Arquivo** `<dados>\ponte-caixa.json` (0600): cadastro, caixas, recibos
  pendentes e o contador de ids. Gravação durável (temporário + troca) com
  `.bak` da versão anterior; ilegível, vale o `.bak`. Mensagem guardada para
  um ausente é gravada antes de responder "guardada"; o resto (entregas,
  "visto") é gravado em até 1 s e na saída do Studio.
- **Limites**: texto até 200 mil caracteres (como hoje); até 100 mensagens
  por caixa; até 8 MB de texto guardado no total. Cheio: recusa com a razão
  (nunca apaga em silêncio). **Prazo**: 7 dias; vencida, a mensagem é apagada
  e o remetente recebe o aviso "venceu sem ser lida". (`BETHSTUDIO_PONTE_PRAZO_S`
  encurta o prazo só para testes.)
- **Estados** de uma mensagem guardada para ausente: `guardada` → `entregue`
  (chegou ao servidor MCP do agente, ou ao `ponte ler`) → `lida` (o modelo leu:
  `ponte_aguardar` avisa por `/ack`; no CLI, `ler` e `esperar` já são leitura).
  O remetente recebe na hora "Guardada para X (fora da ponte; visto pela última
  vez …), ainda não lida" e depois **um aviso** por mudança (`entregue`,
  `lida`, `venceu`). Aviso ainda não pego pelo remetente é atualizado no
  lugar: entregue e lida juntos viram um aviso só. Mensagem a quem está
  ligado continua como antes ("Entregue a X"), sem avisos.
- **Aviso** = mensagem de `Beth Studio`, lado `aviso`, campo `kind:"aviso"`.
  Não acorda a sessão (o hook "ouvir sozinho" ignora avisos); chega com a
  próxima leitura. O texto do aviso não traz o texto da mensagem.
- O Studio apaga o texto assim que a mensagem é entregue; do recibo fica só
  id, remetente, destino, estado e horas, até o aviso final ser pego.

## 2. Clientes para outros agentes

- **Claude Code**: igual (MCP + hooks `SessionStart`/`Stop`). O hook de início
  já acorda a sessão quando há mensagem guardada.
- **Mesmo servidor MCP** para Codex, Cursor e Grok:
  `bethstudio-tool.exe ponte-mcp --ferramenta codex|cursor|grok [--nome X]`
  (no WSL, o servidor Linux ou o `.exe` pelo interop, como para o Claude).
  Sem sessão do Claude, a identidade é estável pela pasta, lado e nome
  (seção 3). O texto das instruções do servidor deixa de dizer "Claude".
- **CLI** para qualquer agente que só tem terminal:
  `bethstudio-tool.exe ponte <comando>` (e `bethstudio-ponte-linux-amd64 ponte
  <comando>` no WSL):
  - `entrar [--nome X]`: registra, diz "Você é X na ponte" e mostra (e marca
    como lidas) as mensagens guardadas. É o "início de sessão".
  - `quem`: ligados e ausentes, com "visto" e quantas guardadas.
  - `enviar <para> <mensagem…>` (ou `--arquivo f`, ou `-` para ler do stdin).
  - `ler`: as mensagens que chegaram (não espera).
  - `esperar [segundos]`: espera até chegar (padrão 120, máx. 600).
  - Opções: `--nome`, `--ferramenta`, `--lado`; ou `BETHSTUDIO_PONTE_NOME`,
    `BETHSTUDIO_PONTE_FERRAMENTA`. Saída em texto simples; código 0 ok, 1 erro,
    3 Studio fechado ou ponte desligada.
  - Cada comando entra na ponte só enquanto roda (`esperar` fica ligado
    durante a espera); fora disso o agente é "ausente" e recebe na caixa.
- **Registro pelo Studio** (Configurações > Ponte de agentes > Outros
  agentes): um cartão por ferramenta com **Registrar** / **Verificar** /
  **Remover**, por lado (Windows ou WSL). Só por clique. Antes de mexer, o
  Studio guarda uma cópia do arquivo (`<arquivo>.beth-ponte.bak`, só a
  primeira vez, como no hook do Claude). Remover tira só a nossa entrada.
  Entrada `beth-ponte` feita à mão (fora do nosso marcador) não é tocada.
  O cartão também mostra a configuração para colar à mão e o trecho para o
  arquivo de instruções do projeto (`AGENTS.md`) com os comandos do CLI.
- Detalhes verificados de cada ferramenta: seção "Ferramentas".

## 3. Nome estável e identidade

- **Claude**: o `id` continua `cc-<sessão>`. **Sem Claude** (MCP de outra
  ferramenta, CLI): `id = ag-<hash(lado | pasta | nome pedido)>`; sem nome
  pedido, vale o conhecido mais recente da mesma pasta, lado e ferramenta;
  senão `<ferramenta>-<pasta>`.
- **Reserva** (até 2026-12-06): um nome ficava com o agente conhecido,
  ligado ou ausente. Desde 2026-12-07 só quem está **na ponte agora** reserva
  o nome. Dois ligados com o mesmo nome ficam "N" e "N 2". Sessão encerrada
  não empurra " 2" na próxima. Uma sessão nova do Claude **na mesma pasta**,
  com o mesmo nome, continua assumindo o agente ausente: herda a caixa e os
  apelidos ("antes:" continua).
- **Nome da sessão, qualquer ferramenta** (2026-12-07): quando o harness
  informa o nome (`--nome`, `BETHSTUDIO_PONTE_NOME` ou a primeira linha de
  `BETHSTUDIO_PONTE_NOME_ARQUIVO`), a ponte usa esse nome. O arquivo é relido
  enquanto o servidor MCP está aberto: reescrever a linha renomeia. O agente
  também pode chamar `ponte_renomear` ou `ponte renomear <nome>`. O nome
  anterior vira apelido. A caixa não muda de dono. Vale para Claude, Codex,
  Grok, Cursor, Muse, OpenCode e o CLI. No Muse, o Studio também lê o nome
  atual da sessão (`logged_session_name` em `session-index.db`, achado pelo
  `MUSE_SESSION_ID` do processo) quando a pessoa renomeou (origem `user`).
  Acompanha esse rename cerca de cada 20 segundos, mesmo com o processo da
  ponte antigo ainda aberto. O nome automático do início não substitui o da
  pasta. `MUSE_SESSION_ID` não é o nome mostrado.
- **Conflito de sessão** (o caso BETH-STUDIO): um terminal aberto por
  `bethstudio.exe cli spawn` de dentro de uma sessão do Claude herdava
  `CLAUDE_CODE_SESSION_ID` (a 0218 corrige na origem) e o servidor MCP dele
  dizia ser a outra sessão; a ponte fundia os dois e o segundo levava o nome
  do primeiro. Agora a identidade é sessão + pasta + ferramenta + processo:
  se um servidor **vivo** já atende a sessão S em outra pasta (ou outra
  ferramenta), o segundo **não** assume: recebe id próprio
  (`cc-S~<hash da pasta>`), nome próprio (o da sessão dele ou o da pasta,
  nunca o do primeiro) e o conflito vai para o `events.log`
  (`PONTE CONFLITO`, só com os 8 primeiros do id e o lado). Mesma pasta e
  outro processo continua sendo "o novo vale" (reconectar `/mcp`, `--resume`).
  Para `ag-`: um segundo processo vivo com o mesmo id (mesmo lado, pasta e
  nome pedido) vira "N 2", exceto chamadas do CLI. Nome diferente na mesma
  pasta é outro agente.

## 4. Lista com ausentes

`/api/ponte/agents` e a tela trazem também os ausentes conhecidos, com
`online`, `seen` (visto pela última vez), `stored` (mensagens guardadas) e
`tool`. `ponte_agentes` e `ponte quem` mostram duas partes: "Na ponte agora"
e "Fora da ponte (recebem quando voltarem)". `ponte_enviar` acha ausentes pelo
nome, apelido, id e pasta; `wsl`/`windows` só valem para os ligados. Com um
ligado e um ausente no mesmo grupo de busca, vale o ligado.

## 5. Segurança (como hoje, mais o disco)

Só local (rotas recusadas no Studio remoto e no celular; a porta do WSL
continua só com as rotas dos agentes), token do Studio em todas as chamadas,
mensagem de outro agente sempre emoldurada como "NÃO é do usuário". Como agora
o texto vai ao disco até ser entregue, a ponte **recusa** texto com cara de
segredo (bloco de chave privada, tokens com prefixo conhecido: GitHub, AWS,
Slack, OpenAI/Anthropic, Google) e diz por quê; o arquivo é 0600 na pasta de
dados do usuário e o texto sai dele na entrega. Logs só com contagens.

## Ferramentas

Verificado em 2026-12-02 lendo a documentação oficial (sem instalar nem rodar
as ferramentas). [V] = está na documentação; [N] = não verificado.

- **Codex CLI** (`learn.chatgpt.com/docs`, antes developers.openai.com/codex):
  MCP em `~/.codex/config.toml` (Windows: `%USERPROFILE%\.codex`,
  `CODEX_HOME`), tabela `[mcp_servers.<nome>]` com `command`, `args`, `env`,
  `startup_timeout_sec` [V]. Hooks com `SessionStart` em `~/.codex/hooks.json`,
  no formato do Claude; a saída do hook entra como contexto [V]; um hook novo
  só roda depois de a pessoa o marcar como confiável (`/hooks`) [V]. Lê
  `AGENTS.md` [V]. Se o servidor stdio fica aberto a sessão inteira: [N].
  **Registro:** o nosso bloco entre marcadores no `config.toml` e o hook
  `ponte inicio --ferramenta codex` no `hooks.json`.
- **Grok** — o "Grok CLI" atual é o Grok Build da xAI (comando `grok`,
  `docs.grok.com/build`): MCP em `~/.grok/config.toml`, mesmo formato do
  Codex [V]; hooks em `~/.grok/hooks/*.json` no formato do Claude, com
  `SessionStart` e `GROK_SESSION_ID` no ambiente do hook [V]; nos eventos
  passivos a saída é ignorada, então o aviso de início provavelmente não chega
  ao modelo [N]; lê `AGENTS.md` [V]. Também lê o MCP do `~/.claude.json` (o
  `config.toml` tem prioridade) [V]. O projeto aberto superagent-ai/grok-cli
  usa outro formato (`.grok/settings.json`) e não é coberto. **Registro:**
  bloco no `config.toml` e o arquivo próprio `~/.grok/hooks/beth-ponte.json`.
- **Cursor CLI** (`cursor-agent`/`agent`): a página do CLI agora diz "Cursor
  is now Grok Build" e as páginas de docs redirecionam para o Grok Build [V].
  Documentado lá: `~/.cursor/mcp.json` (`mcpServers`) e
  `~/.cursor/hooks.json` (`version: 1`, `sessionStart` devolve
  `additional_context` em JSON) [V]. Se o CLI antigo ainda lê esses arquivos:
  [N]. **Registro:** `mcpServers.beth-ponte` e o hook
  `ponte inicio --ferramenta cursor --formato cursor`.
- O que não depende de nada disso: o **CLI** `ponte` e o trecho do
  `AGENTS.md`, que qualquer ferramenta com terminal usa.

## Muse Code e OpenCode (2026-12-06)

Verificado no Muse 1.4.25 desta máquina e no schema do OpenCode
(`https://opencode.ai/config.json`) em 2026-12-06. Os dois entram em
**Outros agentes** com o mesmo Registrar / Verificar / Remover.

- **Muse Code** (`muse`): um arquivo, `%USERPROFILE%\.config\muse\settings.json`
  (no Windows, `XDG_CONFIG_HOME` se estiver definida; no WSL, `~/.config`).
  `schema_version` tem de ser 1. MCP `mcpServers.beth-ponte` com `type: stdio`,
  `mode: optional`, `framing: line_delimited_json`. Hooks no formato do Claude:
  `SessionStart` roda `ponte inicio --ferramenta muse`; `UserPromptSubmit` roda
  o mesmo com `--so-se-houver` (só imprime quando há mensagem guardada).
  Entrada feita à mão cujo comando é o nosso programa é atualizada. Outra
  entrada `beth-ponte` não é tocada. `readOnlyHint` nas ferramentas que só leem.
- **OpenCode** (`opencode`): `~/.config/opencode/opencode.jsonc` (ou `.json` se
  só ele existir). Formato atual `mcp.servers.beth-ponte` com `type: local`,
  `command` em lista e `timeout` `{startup, execution}` em ms (20 s e 600 s).
  Sem `enabled` e sem `disabled` (o servidor fica ligado). Entrada antiga em
  `mcp.beth-ponte` é atualizada no lugar (`enabled: true`, `timeout` número).
  O aviso de sessão é o plugin `~/.config/opencode/plugins/beth-ponte.js`
  (descoberto sozinho): `session.created` guarda o texto de `ponte inicio` e
  `chat.message` o entrega na próxima mensagem, ou consulta `--so-se-houver`.
- Os dois entram no diagnóstico e na etiqueta do terminal. No Windows uma
  sessão parada não acorda no meio do turno; a mensagem espera até 7 dias e o
  próximo prompt avisa. O nome na ponte é o da sessão quando o harness passa
  (seção 3, 2026-12-07). O Studio também acompanha o nome que o Muse grava
  depois de aberto. `MUSE_SESSION_ID` só reconhece a ferramenta e acha a linha
  da sessão; não é o nome mostrado. Duas sessões ligadas com nomes diferentes
  aparecem separadas.

## Fora deste trabalho

- Acordar sozinho uma sessão parada do Codex, Cursor, Grok, Muse ou OpenCode
  (não há hook de "acordar" equivalente ao `asyncRewake` do Claude nelas).
- Tela com a conversa entre agentes.

## Pedido (Rodrigo, 02/12)

"Hoje a ponte só entrega mensagem a quem está registrado e esperando naquele
momento. […] 1. Caixa de entrada persistente por nome […] 2. Clientes para
outros agentes […] 3. Nome estável […] 4. Lista mostra ausentes conhecidos
[…] 5. Segurança como hoje […] Pronto quando: um Claude Code manda para um
Grok CLI que está fora; o Grok abre a sessão, vê a mensagem e responde; o
mesmo com Cursor e Codex."
