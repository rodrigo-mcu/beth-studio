# Chat nativo: ver a sessão do agente como conversa (e como terminal) — desenho

Data: 2026-12-04. Status: proposta para decisão do Rodrigo. Nada foi implementado.
Base: `agent_resume.go` (hook de sessão), `agent_title.go` (leitura de .jsonl),
`pausa.go`, `frontend/src/lib/agents.ts` (fase do agente), `frontend/src/phone/AgentChat.tsx`.

## 0. Resumo

Dá para fazer, e com risco baixo no MVP, **sem raspar a tela**: o Studio lê o
transcrito (.jsonl) que o próprio agente grava e desenha como conversa. O agente
continua rodando no terminal de sempre (o PTY); o chat é só **outra visão do mesmo
terminal**, e o que a pessoa digita no chat vai para o PTY exatamente como digitar
hoje. A hipótese do pedido foi **confirmada com ressalvas** (seção 2). O padrão
continua "Só terminal" (comportamento de hoje); chat é opt-in, global e por terminal.

Diferença para o ORCA (conferida em orca.dev/docs/agents/native-chat): o "chat
estruturado" deles guarda o estado da sessão no próprio ORCA e só consulta o
transcrito para conferir entrega depois de reiniciar; para WSL, SSH e agentes sem
implementação eles caem num "chat com base em terminal". Nós fazemos o oposto e
mais simples: o PTY é a fonte da verdade, o transcrito é só leitura. Por isso não
precisamos de "não enviar enquanto o terminal pode estar escrevendo" (o terminal é
o mesmo) e Windows, WSL e agentes de terceiros entram pelo mesmo caminho.

## 1. Como o Studio é hoje (o que já existe e serve)

Backend Go (`bethstudio-web/`):
- **Pane → sessão:** o hook `bethstudio-tool.exe agent-hook` (SessionStart e
  SessionEnd) grava um arquivo por terminal em `<dados>\agent-sessions`
  (`agentRecord`: `session_id`, `pane` = `WEZTERM_PANE`, `host`, `cwd`, `side`
  windows|wsl, `at`, `ended`). `agentRecordsFor(dir, host)` lista os registros do
  host atual. **O mapa pane → session-id existe e é durável.** Terminal WSL de host
  sem o patch 0205 grava sem pane (só pasta): vale a regra de hoje (casa pela
  pasta se for única).
- **Session-id → arquivo:** `sessionHistoryGlobs(home, distros, id)` já devolve os
  caminhos possíveis do `.jsonl`, incluindo `\\wsl.localhost\<distro>\home\*\.claude\...`
  e `\\wsl$\...`; `listWSLDistros()` lê o registro (sem `wsl.exe`). `jsonlFirstCwd`,
  `claudeTitleFrom`/`readPart` (`agent_title.go`) já leem cabeça e cauda do .jsonl
  com cache por mtime. O Codex também já é mapeado ali (`codexSession`,
  `~/.codex/session_index.jsonl`, rollout `~/.codex/sessions/AAAA/MM/DD/rollout-...-<id>.jsonl`).
- **Fase do agente (ocupado/pronto/aguardando):** hoje é no **frontend**,
  `agentChatPhase()` em `lib/agents.ts`, deduzida do título da aba (spinner
  braille/emoji), de trechos da tela e do evento `{"ev":"agent","waiting":...}`
  (sino/notificação/`user_var`, guardado em `hub.agents`). `pausa.go` recebe a fase
  da janela (`Phases`). Ou seja, é heurística de tela; o transcrito dá um sinal
  melhor (seção 2.4) e pode corrigir isso.
- **Entrada no PTY:** o frontend chama `conn.send(paneId, dados)` (TerminalView);
  o celular usa `Composer.tsx`. Chat enviaria pelo mesmo caminho.
- **Dados por terminal:** `web-settings.json` guarda aparência e nome por pane com
  identidade id+host e adoção depois de reiniciar o host (`panenames.go`,
  `PaneAppearance`). Dá o lugar para "modo de visão" por terminal.

Frontend (`bethstudio-web/frontend/src`):
- `TerminalView.tsx` (2139 linhas) desenha um terminal com `@xterm/xterm`, com
  cabeçalho próprio, barra de rolagem, arrastar/soltar e menu (`PaneMenu`). É
  montado por `SplitView.tsx` (folhas do layout) e `TermWindowApp.tsx` (janela
  separada). `TabBar`, `Sidebar` e `TerminalGrid` mostram os terminais.
- Celular: `phone/AgentChat.tsx` já é uma "visão de conversa" do celular, mas é a
  **tela do terminal em texto** (`plainScreen`, `screenLines`, `detectAgent`) com
  rolagem e campo de digitar; não é estruturada. O chat novo seria o substituto
  natural dela quando houver transcrito.

Onde o chat entra: dentro de `TerminalView`/`SplitView` como **segunda visão da
mesma folha** (`mode: "terminal" | "chat" | "split"`), sem criar tipo novo de pane.
O xterm continua montado e recebendo a tela mesmo em modo chat (assim alternar é
instantâneo e o PTY nunca perde o tamanho/redesenho); só fica oculto. Hoje o
xterm já existe para terminais fora de vista? Não verificado; ver risco R4.

## 2. O transcrito: formato, leitura e robustez (conferido nesta máquina)

Só estrutura e chaves foram examinadas (26 arquivos do Claude, 1 do Codex);
nenhum texto de conversa foi copiado.

### 2.1 Claude Code (`~/.claude/projects/<pasta codificada>/<session-id>.jsonl`)

Uma linha JSON por registro, campo `type`. Tipos vistos:
- `user` e `assistant`: o corpo está em `message`; `message.content` é **string**
  (prompt digitado) ou **lista de blocos**. Blocos vistos: `text`, `thinking`,
  `tool_use` (no assistant), `tool_result` (num `user`), e `image`/`text` em
  `user`. O `user` com `tool_result` não é fala da pessoa: deve virar o resultado
  do `tool_use` de mesmo `tool_use_id`, dentro do item colapsável. `toolUseResult`
  no mesmo registro é a versão estruturada (dict, lista ou string); ignorar no MVP.
- Metadados úteis no registro: `uuid`, `parentUuid`, `timestamp`, `sessionId`,
  `cwd`, `gitBranch`, `isSidechain`, `isMeta`, `version`, `permissionMode`,
  `promptId`, `origin`, `requestId`.
- `assistant`: **uma mensagem da API vira várias linhas** (uma por bloco; 20214
  de 31221 ids de mensagem apareceram em mais de uma linha), todas com o mesmo
  `message.id`. Cada linha já vem completa (não há texto parcial/streaming no
  arquivo): agrupar por `message.id` e acrescentar blocos. `message.stop_reason`:
  `tool_use`, `end_turn`, `stop_sequence`, `refusal`, ou nulo na linha ainda
  intermediária.
- `system` com `subtype`: `turn_duration` (fim de turno, com `durationMs`),
  `stop_hook_summary`, `compact_boundary` (compactação), `local_command` (saída de
  comando de barra), `informational`, `away_summary`, `scheduled_task_fire`,
  `model_refusal_fallback`.
- `user` com `isCompactSummary` logo depois de `compact_boundary`: é o resumo
  que substitui o histórico; mostrar como separador "Conversa compactada" com o
  resumo recolhido, não como mensagem da pessoa.
- `attachment` (tipos `hook_success`, `environment`, `skill_listing`,
  `queued_command`, `deferred_tools_record`, ...): contexto injetado; **ocultar**
  por padrão. `queued_command` é prompt enfileirado pelo Claude.
- `queue-operation` (`operation`: enqueue / dequeue / remove / popAll; `reason`:
  `absorbed_mid_turn` ou `delivered_to_agent`): **o Claude Code já enfileira
  mensagens digitadas enquanto trabalha** (6972 enqueue em 26 arquivos). Isto muda
  o desenho da fila (seção 5).
- Ruído a ignorar: `file-history-snapshot`, `file-history-delta`, `api-request*`,
  `atis-latch`, `session-owner`, `mode`, `permission-mode`, `tools-used`,
  `cost-state`, `last-prompt`, `data-flow-records`. `ai-title` e `custom-title`
  dão o título (já usado por `agent_title.go`).
- **Subagentes** ficam em arquivos próprios:
  `<session-id>/subagents/agent-<id>.jsonl` (+ `.meta.json`), com `isSidechain`
  verdadeiro. O .jsonl principal não contém as linhas deles. MVP: mostrar a
  chamada `Task`/`Agent` como item colapsável com o texto final dela (o
  `tool_result`); abrir o arquivo do subagente só numa fase posterior.
- Resultados grandes ficam em `<session-id>/tool-results/` (referência no
  `tool_result`); mostrar "resultado grande, ver no terminal" no MVP.
- Tamanho: o maior arquivo aqui tem **1,4 GB** (outros 72 e 75 MB). Nunca ler
  inteiro (a regra dos 300 MB do "Retomar" nasceu de um caso real de 1,3 GB).

### 2.2 Codex (`~/.codex/sessions/AAAA/MM/DD/rollout-<data>-<id>.jsonl`)

Envelope `{timestamp, ordinal, type, payload}`. Tipos: `session_meta` (pasta, id),
`turn_context`, `world_state`, `response_item` (payload `type: message` com
`role` developer/user/assistant, além de chamadas de ferramenta e resultados) e
`event_msg` (payload `task_started`, `item_completed`, `task_complete`, ...).
O fim de turno é `task_complete`; o começo é `task_started`. Só havia um
arquivo pequeno para conferir: o conjunto completo de `payload.type` das
chamadas de ferramenta precisa ser levantado na Fase 3 com amostras novas.
`ordinal` dá ordem estável (útil para retomar a leitura).

### 2.3 Ler incrementalmente, sem quebrar

Algoritmo do leitor (`transcript_tail.go`, um por arquivo aberto, só para
terminais **visíveis em modo chat**):
1. Abrir com compartilhamento total de leitura (o agente continua escrevendo;
   no Windows usar `FILE_SHARE_READ|WRITE|DELETE`).
2. **Partida:** ler a cauda (últimos N KB, começando no primeiro `\n`), montar as
   últimas ~200 mensagens e guardar o `offset` do fim. Rolar para cima lê blocos
   anteriores sob demanda (paginação por offset, sem índice do arquivo todo). Um
   arquivo de 1,4 GB custa o mesmo que um de 1 MB.
3. **Seguir:** a cada tick (alvo 500 ms com o terminal visível e ocupado, 2 s se
   pronto, nada se oculto) comparar `size`/`mtime`; se cresceu, ler de `offset`
   até o fim, **cortar no último `\n`** e guardar o resto (linha parcial) para o
   próximo tick. Linha que não decodifica é contada e pulada (nunca derruba).
4. **Encolheu ou mudou de identidade** (size < offset, ou file-id/mtime anterior
   ao que vimos): reler a cauda do zero e avisar a UI ("conversa reescrita").
5. **Troca de sessão no mesmo terminal** (`/clear`, `/resume`, `claude --resume`,
   nova sessão): o Claude abre **outro** `session_id`. O hook SessionStart grava
   o novo id no registro do pane; o leitor observa a mudança do `agentRecord`
   (mtime do arquivo do pane) e troca de arquivo, mostrando um separador
   "nova sessão". Sem hook (sessão antiga), cair para "arquivo mais novo da pasta
   do terminal, se único" e marcar como incerto.
6. **Fork/rewind do Claude:** `parentUuid` forma uma árvore dentro do mesmo
   arquivo; um rewind cria um galho novo. Desenhar só o caminho do último
   `leaf` (seguir `parentUuid` do último registro `user`/`assistant` para trás),
   não a ordem das linhas. Ver 3.3.
7. **Compactação:** `compact_boundary` + `isCompactSummary` viram separador; o que
   vem antes continua no arquivo e pode ser mostrado, recolhido.
8. Tudo isso é decodificação de dados não confiáveis: limite por linha (ex.
   2 MB; acima disso vira "(registro muito grande)"), por item e por mensagem.

### 2.4 Fase do agente a partir do transcrito (bônus)

Ocupado = último registro útil é `user` ou `assistant` com `stop_reason`
`tool_use`/nulo, ou há `tool_use` sem `tool_result`; **pronto** = `system
turn_duration` ou `assistant` com `end_turn` depois do último `user`. Codex:
`task_started` sem `task_complete`. Isso é mais confiável que o spinner do
título e pode alimentar o `agentChatPhase` e a fila (seção 5) como **sinal
adicional**, nunca substituto no MVP (o padrão não pode mudar: Design rule).
Aguardando permissão não aparece no arquivo (3.1).

### 2.5 WSL a partir do Studio no Windows

- Caminho: `\\wsl.localhost\<distro>\home\<usuário>\.claude\projects\...` (o
  `sessionHistoryGlobs` atual; `\\wsl$` como segunda via). **Sem `wsl.exe`** no
  caminho quente; as distros vêm do registro. O `home` Linux real vem do
  `ponteWSLHomeCached` (um `wsl.exe` por distro, já em cache, usado só quando o
  glob `/home/*` não achar).
- Cuidado já anotado no código: abrir `\\wsl.localhost` **liga a distro parada**.
  Só ler se `ponteDistroRunning(d)` (o terminal WSL aberto prova que ela roda);
  nunca varrer distros sem terminal.
- 9P (rede do WSL): **não há notificação de mudança** (nada de
  `ReadDirectoryChangesW`); é sondagem por `Stat`. O custo por tick é um `Stat` e
  uma leitura pequena; ler com blocos grandes (64 KB+) porque cada ida e volta
  custa. Latência de 0,5 a 2 s é aceitável e honesta; avisar que no WSL a conversa
  pode atrasar um pouco.
- Alternativa se o 9P ficar lento ou instável: o programa Linux
  `~/.local/bin/bethstudio-ponte` (ponte v2) ganha um subcomando
  `tail-transcript <arquivo> <offset>` que devolve só os bytes novos pelo canal já
  existente. Mais rápido e sem ligar nada, mas exige reinstalar o programa nas
  distros. **Decisão: começar pelo 9P; o helper só se a medição reprovar** (Fase
  1, critério na seção 7).
- Mac: sem WSL; `~/.claude/projects` direto (o resto igual). Manter o caminho do
  Windows atrás de verificação de plataforma (AGENTS.md: as duas plataformas).

## 3. Limites: o que o chat NÃO mostra

### 3.1 O que força voltar ao terminal (com aviso claro)

- **Pedido de permissão** (aprovar ferramenta), **diálogos de TUI** (`/mcp`,
  `/model`, `/config`, `/resume`, seleção de opções do `AskUserQuestion`, login),
  `/compact` em andamento, **modo vim**, autocompletar de `@arquivo` e de `/`,
  Shift+Tab (troca de modo), colar de imagem. Nada disso vira registro no
  transcrito, ou só aparece depois de decidido.
- Como o Studio **sabe** que há algo esperando: já recebe o evento
  `{"ev":"agent","waiting":true}` (sino/notificação do agente) e tem a heurística
  de tela de `lib/agents.ts`. Em modo chat, esse estado mostra uma faixa fixa
  **"O agente espera uma resposta no terminal — Abrir o terminal"** (um clique ou
  atalho alterna), pisca o ícone da aba como hoje e **não** tenta responder pelo
  chat. No modo "Os dois" o terminal já está ao lado.
- Comandos de barra digitados no campo do chat vão para o PTY como texto (funciona
  para `/clear`, `/compact`, `/rename`), mas a **UI** que eles abrem não aparece
  no chat: ao enviar um `/comando` o chat mostra o aviso do mesmo jeito.
- O chat é um espelho de **uma** sessão. Se a sessão do terminal mudou (3.2),
  mostrar "esta conversa não é mais a do terminal".

### 3.2 Casos sem transcrito

- **Grok, OpenCode, Gemini, Cursor etc.:** não há .jsonl conhecido (Cursor tem
  `~/.cursor/chats/<md5>/<id>/meta.json`, sem o corpo conferido). No MVP o seletor
  de visão **nem aparece** para eles (ou aparece desabilitado, com a dica "sem
  transcrito deste agente: só terminal"). Nada de chat raspado da tela.
- **Sessão iniciada antes do hook:** o registro nasce no `SessionEnd`; até lá não
  há pane → sessão. Plano B: achar o `.jsonl` mais recente da pasta do terminal
  (`cwd` do pane codificado como o Claude codifica) e que esteja sendo escrito
  (mtime recente), marcado como "incerto" e desligável. Mostrar a dica "ligue o
  Retomar para o chat funcionar com precisão" (a mesma chave).
- **Terminal sem agente / agente trocado:** sem mapa, modo chat indisponível.
- **Hook desligado ou remoto (SSH, container):** só terminal. Chat só no PC.

### 3.3 Rewind

**Não recomendo implementar.** Reverter de verdade é uma operação **do agente**
(`/rewind`, Esc Esc: desfaz arquivos e corta a conversa), feita por UI de
terminal que o Studio não controla; editar o .jsonl por fora corrompe a árvore
`parentUuid` e quebra o `--resume`. O ORCA consegue porque é dono do processo do
agente (protocolo estruturado); nós só somos dono do teclado. O que dá para
entregar com segurança: **"Reenviar daqui / Editar e reenviar"**: copiar o texto
de uma fala anterior para o campo, e enviar como **mensagem nova** (continua a
conversa, não a rebobina). Rotular como isso, nunca como "rewind". Se o Rodrigo
quiser o rewind real, o caminho é abrir o terminal e enviar Esc Esc (botão que
só envia as teclas), sem prometer o resultado.

## 4. Modelo de escolha do usuário

Três modos, por terminal e padrão global:
- **Só terminal** (padrão, igual a hoje; o chat nem é montado nem lido).
- **Só chat** (xterm oculto mas vivo).
- **Os dois** (terminal e chat lado a lado, ou empilhados se o painel for estreito).

Onde:
- Configurações → nova seção "Chat do agente" (ou dentro de "Sessões e
  processos"): **Padrão para terminais de agente: Só terminal / Só chat / Os dois**
  (padrão salvo **Só terminal**), mais "Mostrar atividade interna (pensamento,
  contexto injetado)" (desligado) e "Seguir só terminais visíveis" (ligado, fixo).
- Por terminal: item **Visão** no `PaneMenu` e na barra do `TerminalView` (um
  botão com 3 estados, só em panes com agente que tem transcrito) e atalho
  configurável em `ShortcutsSection` (sugestão: `Ctrl+Shift+K` alterna Terminal ↔
  Chat; `Ctrl+Shift+J` liga "Os dois"; **a conferir contra os atalhos atuais**
  antes de fixar, não foi verificado conflito). "Seguir o padrão" é a quarta opção
  e o valor inicial de cada terminal; escolher outra grava o override.
- Memória por terminal: campo novo `chat_view` (`""` = padrão | `terminal` | `chat`
  | `both`) em `PaneAppearance` (mesma identidade id + host, adoção depois de
  reiniciar o host que `panenames.go` já resolve), guardado em `web-settings.json`.
  Campo ausente = padrão global; o arquivo antigo continua válido (sem migração).
- **Celular:** o padrão global vale também no celular, mas a escolha por terminal
  no celular é separada (`localStorage`, como `bethphone.view`), porque a tela é
  pequena. Se o terminal está em "Só terminal" e o agente tem transcrito, o
  celular continua com o `AgentChat` atual (tela em texto). Nunca trocar sem a
  pessoa ligar. O celular recebe só leitura + campo; sem lado a lado.
- **Acessibilidade:** a lista de mensagens é `role="log"` com `aria-live="polite"`
  só na última mensagem concluída (não a cada pedaço), itens colapsáveis são
  `<details>`/botões com `aria-expanded`, foco visível, navegação por teclado
  (setas entre mensagens, Enter abre/fecha, Esc volta ao campo), contraste dos
  temas já existentes (a `useOriginalStyle` mantém o visual padrão), respeita
  "reduzir movimento", e o modo terminal continua o caminho totalmente acessível.
- **Visual:** a visão de chat é um estilo **novo, nomeado e desligado por padrão**
  (Design rule do AGENTS.md); nada do visual padrão muda. Commit `Visual:` à parte.
- **Desempenho com ~39 terminais:** o leitor só roda para terminais em modo
  chat/both **e visíveis** (aba ativa, folha visível, janela não minimizada);
  oculto = leitor parado e estado descartado (guarda só `offset` e id do arquivo,
  não as mensagens). Teto de 6 leitores simultâneos (lista LRU). Renderização
  **virtualizada** (só as mensagens na tela), itens de ferramenta colapsados
  (corpo montado sob demanda), resultados cortados em 8 KB com "ver mais" que
  pede o trecho ao backend. O backend manda **diferenças** (mensagens novas ou
  atualizadas por id), não o chat inteiro. Meta de orçamento: com 1 chat ao vivo,
  <2% de CPU do Studio e <1 MB/s no canal; com 39 terminais em "Só terminal",
  **custo zero** (nenhum leitor).

## 5. Fila de mensagens

### 5.1 O que o Claude Code já faz

Em `queue-operation` o Claude **já** enfileira o que a pessoa digita enquanto
trabalha, e o "absorve" no meio do turno ou entrega depois. Então "Enter com o
agente ocupado" **já enfileira no terminal hoje**. A fila do Studio só se justifica
pelo que o do Claude não faz: **ficar guardada se o Studio ou o agente reiniciar**,
**esperar o fim do turno** (e não se misturar no meio), **editar/cancelar antes de
enviar**, **funcionar para Codex/Grok** (que enfileiram de outro jeito ou não) e
**aceitar mensagens do celular**. Isto precisa de decisão (pergunta 3).

### 5.2 Desenho

- **Armazenamento:** `<dados>\fila-mensagens.json` (padrão de `retomadas.json` /
  `pausa-combinada.json`: gravação atômica com `durable_write`, 0600). Por
  terminal (identidade id + host + id da sessão): lista de `{id, texto, criada,
  origem: studio|celular, estado: aguardando|enviando|pausada|falhou}`. **O texto
  é conteúdo privado**: arquivo com permissão do usuário, e nunca vai para log.
- **Enviar quando ocioso:** um laço (`runMessageQueue`, no molde de
  `runResumeQueue`) pega a próxima de cada terminal quando a fase passa a
  **pronto** (sinal do transcrito 2.4 quando houver, senão a fase de tela de
  hoje) **e** não há `waiting`, **e** o terminal está vivo e é o mesmo
  host/sessão. Digita o texto no PTY e Enter, como `resumeIn` faz com o comando.
  Depois de enviar, espera ver um `user` novo no transcrito (confirma entrega,
  como o ORCA faz) ou 15 s; sem confirmação vira `falhou`, **não reenvia
  sozinho** (evita mensagem duplicada ao agente).
- **Sobreviver a reinício do Studio:** o laço relê o arquivo ao subir. **Reinício do
  host/agente:** a fila do terminal fica `pausada` até o terminal voltar com a
  mesma sessão (Retomar) e a pessoa mandar "continuar fila" (ou ligar "retomar
  fila sozinho"); nunca digita numa sessão nova ou noutro programa.
- **Cancelar/editar/reordenar:** a UI lista as pendentes acima do campo, cada uma
  com editar, apagar, "enviar agora" (envia mesmo ocupado, como o terminal faria)
  e arrastar para reordenar. Falha de turno (o agente errou ou parou por limite)
  pausa a fila.
- **Padrão de teclas (como o ORCA):** Enter com o agente ocupado **enfileira**;
  Ctrl+Enter envia direto. Inversão em Configurações. Com o agente pronto, Enter
  envia. A fila **só existe no campo do chat**; digitar no terminal continua
  igual a hoje (com a fila do próprio Claude).
- **Celular:** o campo do `Composer` do celular pode enfileirar para um terminal em
  modo chat pelo mesmo endpoint; as pendentes aparecem nos dois lugares (mesmo
  arquivo, eventos `queue` pelo hub). Sem Studio ligado a fila não anda (o celular
  mostra "aguardando o PC").
- **Interação com a pausa combinada:** terminal com fila não vazia aparece na
  janela da pausa como "tem N mensagens na fila" e a fila fica pausada durante a
  pausa e a restauração.

## 6. Segurança e privacidade

- Transcritos são **privados**. O leitor só abre arquivos cujo caminho vem de
  `sessionHistoryGlobs` / `agentRecord` validado por `agentSessionIDRe` (sem
  `..`, sem caminho vindo do cliente); o frontend pede por `pane_id`, nunca por
  caminho.
- **Nada de conteúdo em `events.log` / `host-life.log` / diag:** só contagens
  (`CHAT leitor pane=3 linhas=120 ignoradas=2 lido=48KB`), ids e estados, nunca
  texto de mensagem, ferramenta ou resultado. Erro de decodificação registra o
  tipo e o tamanho, não a linha. A fila: `FILA pane=3 enfileirada n=2`, nunca o
  texto.
- Canal Studio ↔ UI e celular: mesma autenticação da tela do terminal (o chat
  mostra o mesmo que o terminal mostraria; cuidado: o transcrito tem **mais** que a
  tela, ex.: resultados de ferramentas e pensamento. Por isso "atividade interna"
  desligada por padrão e **pensamento nunca vai ao celular** na Fase 1).
- Renderização: texto do agente é **não confiável**. Markdown pelo
  `lib/markdownSafe.ts` que já existe, sem HTML cru, links só `http(s)` com o
  mesmo `openExternal` (e a confirmação) do terminal; imagens do transcrito
  (base64) só com limite de tamanho; nada de `dangerouslySetInnerHTML`.
- Segredos: o transcrito pode conter chaves que o agente leu. Não indexar, não
  enviar a serviço externo, não copiar para a busca global (`SearchPalette`) no
  MVP. Testes usam transcritos **sintéticos** com valores obviamente falsos.
  `secrets.dat` nunca é aberto por este recurso.
- Fila: o arquivo tem o mesmo cuidado (0600, fora do repositório, `.gitignore`
  não precisa; mora em `<dados>`).

## 7. Plano em fases

Convenção: cada fase só entra com `pnpm build`, `pnpm test` (frontend) e
`go test ./...` verdes, `FEATURES.md` atualizado no mesmo commit, e o CI do
commit conferido. TDD: o teste vem antes, com **transcritos sintéticos**.

### Fase 1 — MVP: chat de leitura do Claude (Windows e WSL), alternar por terminal. Esforço: **médio**

Entrega: modo por terminal (Terminal/Chat/Os dois) e padrão global, campo para
digitar (vai ao PTY), faixa "abrir o terminal" quando o agente espera. Sem fila,
sem Codex, sem rewind. Padrão **Só terminal**: custo zero, nada muda.

Arquivos:
- Go novos: `transcript_claude.go` (decodificar linha → itens: mensagem do usuário,
  texto do agente, pensamento, ferramenta + resultado, separador de compactação/
  sessão), `transcript_tail.go` (leitor incremental, 2.3), `transcript_paths.go`
  (pane → arquivo, reaproveitando `agentRecordsFor` e `sessionHistoryGlobs`, `\\wsl.localhost`
  só com distro ligada), `chat_api.go` (HTTP `/api/chat/open|poll|close|older`,
  eventos `chat` pelo hub).
- Go editados: `hub.go` (assinatura de eventos `chat` por cliente, só visíveis),
  `settings.go` + `panenames.go`-style (campo `chat_view` em `PaneAppearance`,
  `agent_chat_default` global), `api.go` (rotas).
- Frontend: `lib/chat.ts` (tipos e reducers puros), `components/ChatView.tsx`
  (lista virtualizada, itens colapsáveis, campo), `components/ChatToggle.tsx`,
  `TerminalView.tsx`/`SplitView.tsx` (modo e layout), `PaneMenu.tsx`, seção em
  `settings/` e `ShortcutsSection.tsx`, `lib/types.ts` (evento).
- Docs: `FEATURES.md`, `upstream-wezterm` **não** é tocado (nada de patch).

Testes (TDD, em ordem):
1. `TestClaudeDecode*`: string vs blocos, `assistant` com vários blocos e mesmo
   `message.id`, `tool_use` + `tool_result` casados por id, `isMeta`/`attachment`/
   ruído ocultos, `isCompactSummary`, linha inválida pulada, linha enorme cortada.
2. `TestTailPartialLine`, `TestTailTruncated`, `TestTailLargeFileTailOnly` (arquivo
   sintético de centenas de MB esparso: só a cauda é lida), `TestTailSessionSwitch`
   (registro do pane muda de id), `TestTailLeafPath` (rewind/galho).
3. `TestPaneToTranscript*`: Windows, WSL (caminho de rede simulado), sem hook,
   pasta ambígua → "incerto", `agentSessionIDRe` barra caminho malicioso.
4. `TestChatNeverLogsContent`: roda o leitor com texto sentinela e confere que o
   log só tem contagens.
5. Frontend (vitest): reducers de `lib/chat.ts`, modo padrão `terminal`,
   `identity.test.ts` e `TestIdentityDefaultsStayClassic` continuam verdes
   (prova de que o padrão não mudou), troca de modo preserva o xterm.
6. Medição manual (isolada, `BETHSTUDIO_HOST_ID` único, nunca o host real) do
   custo no WSL via 9P: se a latência passar de 2 s ou a CPU de 5%, abre-se a
   Fase 1b (subcomando do `bethstudio-ponte`).

Riscos: R1 mapa pane→sessão incerto em sessões sem hook; R2 9P lento ou liga a
distro parada; R3 formato do .jsonl muda sem aviso (versão do Claude): decodificador
tolerante e `version` registrado em contagens, item desconhecido vira "registro
não suportado" recolhido; R4 manter o xterm vivo e oculto em modo chat (memória
por terminal; medir; alternativa: desmontar e restaurar da tela guardada que o
`hub.screens` já tem); R5 expectativa (o chat não mostra permissões): faixa de aviso.

### Fase 2 — Fila de mensagens. Esforço: **médio**

Arquivos: `message_queue.go` (+ `_test.go`, molde `agent_resume_queue.go`),
`chat_api.go` (rotas da fila), `hub.go` (evento `queue`), `ChatView.tsx` (lista de
pendentes, Enter/Ctrl+Enter), `phone/Composer.tsx` (enfileirar do celular),
`pausa.go` (mostrar fila). Fase do agente pelo transcrito (`transcript_phase.go`)
com a heurística de tela como segundo sinal.
Testes: fila em disco sobrevive a recarga; só envia em `pronto`; não envia em
`waiting`; confirmação de entrega por `user` novo; sem confirmação = `falhou` e
sem reenvio; sessão diferente = pausada; editar/apagar/reordenar; teto de itens e
tamanho; `TestQueueNeverLogsContent`; frontend: teclas.
Riscos: R6 duplicar mensagem (por isso a regra de não reenviar), R7 digitar no
PTY errado depois de reinício (checagem host+sessão antes de cada envio), R8
sobreposição com a fila do próprio Claude (documentar; o Enter do terminal segue
igual).

### Fase 3 — Codex. Esforço: **médio**

Arquivos: `transcript_codex.go` (decodificar `response_item`/`event_msg`),
`transcript_paths.go` (rollout por `codexSession` já existente), ajuste de
`ChatView` (ferramentas do Codex). Testes: decodificador com rollouts sintéticos
(mensagens, chamada e saída de ferramenta, `task_started`/`task_complete`),
rollout girando por dia, `ordinal`. Riscos: formato menos conhecido (levantar
mais amostras antes), índice `session_index.jsonl` atrasado.

### Fase 4 — Extras (cada um é um commit próprio). Esforço: **pequeno a grande**

- Subagentes: abrir `subagents/agent-*.jsonl` num item colapsável (médio).
- Celular com chat estruturado no lugar do `AgentChat` de tela (médio).
- Busca na conversa e copiar mensagem/bloco de código (pequeno).
- Estilo visual "Chat" nomeado, com temas (pequeno, commit `Visual:`).
- "Reenviar daqui" (pequeno). **Rewind real: não planejado** (3.3).
- Outros agentes: só se aparecer transcrito documentado (Cursor `meta.json` não
  basta, sem corpo conferido).

### Decisões de 2026-12-29: chat do Codex e do OpenCode

O Rodrigo pediu o chat gráfico também para o Codex e o OpenCode e aceitou as
sugestões ("sim pra todas"). Em 2026-12-29 o trabalho ainda não estava no `main`.

- Quem usa o Chat como visão padrão vê o Codex e o OpenCode abrirem em chat.
- O programa da ponte no WSL pode passar a ter cerca de 10 MB (tamanho não
  conferido), para ler o banco do OpenCode, em vez de virar dois programas.
- Na dúvida sobre qual conversa é de qual terminal, o chat não aparece.

### Decisões de 2026-12-30: envio à vista, comandos com "/" e ditado no campo

Pedido do Rodrigo, por voz. Vale para o chat do PC, nos quatro estilos.

- **Envio** (`shared/outbox.ts`, o mesmo do celular; lista do PC em `lib/chatOutbox.ts`; desenho em
  `ChatPending.tsx`). Entrega por `POST /api/phone/message`, que não digita duas vezes o mesmo id. O provisório
  é conferido no mesmo desenho em que a mensagem gravada chega; casa pelo texto sem espaços e sem marca de
  imagem, só com mensagem mais nova que a última da tela no envio, uma para uma.
- **Onde estava o atraso** (medido neste PC em 85 colagens de `events.log` contra os `.jsonl`): 0,44 s (mediana)
  até o Claude registrar, 0,40 s disso é a espera antes do Enter; depois, até 2 s da leitura seguinte. Com o
  agente ocupado, a mensagem só aparecia quando ele a lia. A espera do Enter ficou: sem ela, na ConPTY, o
  Enter vira quebra de linha.
- **Fila do Studio:** a vista traz `sent` (a última mandada), para o chat distinguir envio de exclusão.
- **Comandos:** nomes em `agent_commands.go`; quais só respondem no terminal, em `lib/chatSlash.ts` (documentação
  oficial e o que as conversas deste PC gravaram). Vão como teclas, não como colagem. Com o agente ocupado, o
  Claude tem a sua própria espera para comandos: não entram na fila do Studio se ela está vazia.
- **Ditado:** `lib/useSpeak.ts` é a gravação e a transcrição, usada pela janela Falar e pelo campo
  (`Dictation.tsx`); `lib/speakSession.ts` garante um microfone por vez e guarda o áudio de quem saiu do chat.

## 8. Perguntas para o Rodrigo

1. **Padrão do celular:** quando o terminal estiver em "Só terminal", o celular
   mantém a visão de tela de hoje (recomendado) ou já mostra o chat quando houver
   transcrito?
2. **Visual do chat:** posso fazer o chat como estilo nomeado desligado
   ("Chat"), com a aparência decidida por você depois, e no MVP usar o mesmo
   visual dos terminais? (Design rule.)
3. **Fila:** como o Claude Code já enfileira o que se digita enquanto ele
   trabalha, você quer a fila do Studio mesmo assim (ela se justifica por
   sobreviver a reinício, esperar o fim do turno, editar e valer para Codex e
   celular), ou prefere parar no chat de leitura?
4. **Rewind:** concorda em **não** ter rewind real e só "Reenviar daqui" /
   botão que manda Esc Esc ao terminal?
5. **Sessões sem hook:** aceita o plano B "arquivo mais novo da pasta, marcado
   como incerto", ou o chat só liga onde o hook do Retomar estiver ligado?
