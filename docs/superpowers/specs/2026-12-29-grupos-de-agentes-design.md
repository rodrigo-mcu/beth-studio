# Grupos de agentes — decisões (2026-12-29)

Pedido do Rodrigo: recurso genérico, para qualquer usuário. Criar grupos de
agentes, ver um mapa de cada um com a troca de informações e, depois de reiniciar
o PC, reabrir cada grupo sem perder as sessões. A etapa 1 foi implementada em
2026-12-29 (seção "Etapa 1"), e o mapa também (seção "Mapa: o que foi feito").

## Decidido ("sim pra todas", 2026-12-29)

- A primeira etapa é criar o grupo e "Abrir grupo": cada agente na pasta certa e
  na mesma conversa, começando só pelo Claude Code.
- Depois de um reinício, os grupos **esperam o clique**; não abrem sozinhos
  (há dezenas de agentes e o PC já fica perto do limite de processos).
- Cada agente fica em **um grupo só** (evita abrir a mesma conversa duas vezes).

## Mapa (pedido em 2026-12-29; desenho aprovado no mesmo dia)

O Rodrigo aprovou a maquete `2026-12-29-grupos-de-agentes-maquete.html` (dados
inventados; abre direto no navegador). Ela vale como referência da tela. As linhas de
"quem coordena quem" ficam sempre visíveis, com um botão para esconder.

O Rodrigo pediu uma página em Ferramentas, em tela cheia, com os grupos, cada
agente com nome e o que está fazendo, requisições e tokens, e as informações
trocadas pela ponte: "Uma representação gráfica [...] Da organização." Pediu para
ver o desenho antes.

Como fica:

- A tela do grupo e o mapa viram uma só (Ferramentas > Grupos de agentes).
- Estado por cor; linhas entre agentes pelas mensagens da ponte, com o texto ao
  clicar; agentes arrastáveis, com a posição guardada.
- Requisições e tokens saem da conversa gravada no PC; "o que está fazendo" é a
  última ação registrada, sem pedir resumo a nenhuma IA.
- O histórico de mensagens da ponte guarda 7 dias, ou menos se passar de 3.000 mensagens
  ou 2 MB; a tela avisa quando está perto disso.

## Etapa 1: o que foi feito (2026-12-29)

- Tela: Ferramentas > Grupos de agentes, só no PC. Cartões da maquete, sem "Abrir mapa",
  requisições nem tokens. Rotas em `agent_groups_api.go`.
- Cadastro: `agent-groups.json` (`agent_groups.go`). O agente é a sessão do Claude; o membro
  guarda também o terminal onde ela foi vista, e segue `/clear` e `/resume` pelo registro do
  gancho. Um Claude novo no mesmo terminal (`source: startup`) não é continuação.
- Abrir (`agent_groups_open.go`): lotes de 3, pela fila `retomadas.json`. Nada fica gravado
  para continuar sozinho.

Por que a mesma conversa não abre duas vezes:

- `resume_claims.go`: uma reserva por sessão, em memória, tomada antes de digitar. Fila, faixa,
  pausa e grupo digitam por `hub.resumeIn`, que só passa com a reserva. Vale 3 min (o registro do
  gancho demora a aparecer) ou até o terminal fechar, o host mudar ou a pessoa sair do Claude.
- O grupo toma a vez da restauração (`restoreCoordinator.beginGroup`): espera ela decidir e
  terminar, e ela espera o grupo. Oferta na faixa: o grupo usa o terminal já recriado.
- Com a sessão reservada, lê os processos vivos. Leitura que falha, ou Claude de conversa
  desconhecida na mesma pasta: não abre, e diz por quê.

Limites conhecidos: um Claude morto sem avisar, com o terminal aberto, ainda conta como aberto;
no Mac não há leitura de processos, só os registros; cliques no segundo em que o host cai não
fazem nada (os agentes ainda aparecem abertos).

Teste isolado com `BETHSTUDIO_HOST_ID`: sem `hosts\<id>.pid` não há restauração nem registro de
sessão. Crie-o com o PID do host só se ele não existir: regravá-lo muda a identidade do host (é a
hora do arquivo) e descarta a fila. O terminal usa o
PATH do Windows, não o do Studio: `claude` abre o verdadeiro. Chame o falso pelo caminho
completo e troque o comando em Retomar sessões.

## Mapa: o que foi feito (2026-12-29)

Código: `agent_map.go` (conta), `agent_map_api.go` (rotas, só no PC), `AgentMap.tsx`,
`lib/agentMap.ts` (disposição e linhas) e `agentMap.css`.

- **Requisição** é uma resposta do modelo (`message.id` + `requestId`), contada uma vez mesmo
  repetida em várias linhas do `.jsonl`. **Tokens** = entrada + escrita de cache + saída; o
  relido do cache aparece em linha própria. "Hoje" é desde a meia-noite. Entram as conversas
  anteriores do membro (até 8) e os subagentes (até 2.000 arquivos); respostas com erro
  (`<synthetic>`), não. O total do grupo não soma duas vezes a resposta que está em dois membros.
- **Sem dados** nunca vira zero: conversa não achada, erro de leitura ou WSL desligado. O mapa
  não liga distro nem abre processo; vê se ela está ligada pela varredura que o Studio já faz
  (até 40 s de atraso).
- **Custo:** lê do fim para o começo, em blocos de 1 MB, até o dia anterior; depois só o que
  cresceu; no máximo 1,2 s de leitura por pedido. A conversa inteira só é contada para o agente
  selecionado. Arquivo de 1,2 GB: 0,13 a 0,18 s na primeira vez (106 MB de "hoje"), 1 a 5 ms sem
  mudança, 1,3 s a conversa inteira. Com o mapa fechado, nada é lido.
- **O que está fazendo:** a última ação, em palavras simples. Mostra só o nome do arquivo,
  nunca o comando (pode ter senha).
- **Sem resposta:** mensagem com frase terminada em "?" depois da qual o outro não mandou nada.
  A ponte não registra a que mensagem uma resposta se refere.
- **Entrando:** o agente em `bridge_pending` aparece sob quem o abriu, no mapa e no cartão, sem
  números; só dá para ir ao terminal dele.
- **Diferenças da maquete:** cartões da lista sem requisições nem tokens (nada é lido com o mapa
  fechado); sem botão de tema (o Studio já tem); lista no lugar do mapa abaixo de 760 px, porque
  em 700 px os nomes de 12 agentes não se liam.

## Retomada automática espera o grupo (2026-12-29)

Decisão do Rodrigo: com "Retomar sessões" no automático, quem está num grupo não volta sozinho;
espera "Abrir grupo". Código: `agent_groups_hold.go`.

- **Sozinho** (não retoma membro): restauração após queda do host; WSL com "reabrir sozinho";
  restauração interrompida que era automática; fila `retomadas.json` de origem `restauracao`,
  inclusive a gravada por versão anterior.
- **Pedido** (vale para todos): faixa, "Reabrir" da queda do WSL (PC e celular), reinício do WSL
  pedido com reabertura, "Restaurar" lista guardada, página de início, `restaurar`, pausa
  combinada, acordar da hibernação. `specsFile.Asked` marca a restauração pedida; cada item da
  fila guarda a origem (`from`).
- **O terminal do membro volta, sem a conversa**, para não perder o lugar na aba, o nome e a
  aparência. A fila guarda qual terminal é de qual conversa (`waiting`), em qualquer opção de
  "Retomar sessões" e mesmo se a oferta for esquecida; a receita também o leva, para uma segunda
  queda antes do clique. "Abrir grupo" digita nele. Se algo já foi executado nele (um Enter), ele
  é da pessoa e o grupo abre outro.
- No automático, o membro também aparece na faixa, com o motivo `grupo`.
- **Terminal que ainda esperava a pasta ou o WSL:** se abrir depois, fica guardado para o grupo;
  se o grupo abrir antes, ele não abre mais.
- **Conversa trocada logo antes da queda** (`/clear`): grupo e receita são postos de acordo antes
  de restaurar.
- **Entrou no grupo com a retomada andando:** o que já foi digitado segue; o que está na fila
  passa a esperar.
- `agent-groups.json` ilegível: tudo como antes dos grupos, e o `events.log` registra.

Limite: um comando enviado por fora do Studio (`bethstudio cli send-text`) não conta como uso do
terminal.

## Ponte só dentro deste grupo (2026-12-29)

Pedido do Rodrigo: às vezes são projetos ou assuntos separados. Opção por grupo, desligada por
padrão, com lista de exceções (decisão dele no mesmo dia). Código: `ponte_grupos.go`.

- **Regra** (`ponteMayTalk`): cada um dos dois lados tem de deixar o outro passar. Quem está num
  grupo fechado só deixa passar o mesmo grupo e os liberados nele. Vale para todos, inclusive o
  agente chamado COORDENADOR.
- **Liberado que é de outro grupo fechado:** só fala com quem o grupo dele também liberou. A
  liberação é de um agente, nunca de um grupo inteiro; a tela avisa quando falta o outro lado.
- **Quem é quem:** pela sessão do Claude, nunca pelo nome. Membros e liberados seguem a troca de
  sessão pelo registro do gancho. Só aparece para liberar quem pode entrar num grupo (Claude
  aberto, com registro): Codex, WSL sem registro e outro PC são sempre de fora.
- **Sem identificação:** com algum grupo fechado, o comando `ponte` de terminal, e o servidor sem
  sessão na pasta de um agente do grupo, não falam com ninguém. Sem isso, um agente do grupo
  sairia dele rodando `ponte enviar`.
- **O comando rodado pelo próprio Claude** (`ponte_origem.go`): sobe pelos shells até o primeiro
  programa que não é shell e manda ao Studio o pid dele e os filhos. O Studio só o reconhece se um
  agente ligado tem esse par (pid do Claude e, entre os filhos, o servidor da ponte dele), e então o
  comando age com a identidade dele, com a mesma regra do grupo. Variável de ambiente, `--nome` e
  pasta não valem. Sem o par, segue sem identificação: a recusa diz para não repetir e qual
  ferramenta usar, e `ler`/`estado` não mostram caixa vazia. Como o resto da regra, separa assuntos:
  não é barreira contra um programa malicioso do mesmo usuário.
- **Barrado:** erro na hora, igual para o destino que não existe, e nada na fila. Se o melhor
  destino é barrado, não se tenta um nome parecido (iria para o agente errado); por lado
  ("wsl"), só contam os alcançáveis.
- **O que já estava na fila:** fica retido na caixa, com o prazo correndo, e aparece na tela de
  mensagens. Vencer avisa quem mandou. O programa da ponte já instalado entende a retida como uma
  pausa, e por isso pode dizer ao agente que o usuário pausou a entrega.
- **Comandar terminais:** `tela`, `escrever` e `esperar` seguem a regra; um agente de grupo
  fechado que abre outro Claude o põe no mesmo grupo, coordenado por ele (`agent_groups_pending.go`).
  O terminal fica pendente, gravado em `bridge_pending` antes de se digitar nele, até o gancho
  registrar a conversa naquele terminal. Enquanto há pendente, uma conversa nova sem terminal
  conhecido não fala com ninguém. Não há prazo que libere: dura até o registro ou o terminal
  fechar; em 2 min quem abriu é avisado. Os pendentes contam no limite de 60. Outra ferramenta
  (Codex etc.) é recusada. Fechar o que ele abriu continua valendo.
- **O Studio** (avisos, a pessoa, pausa combinada, destino "studio") fala com todos.

Limites: é separação de assuntos, não segurança. O token da ponte é um só, e um programa do mesmo
usuário pode dizer que é outra sessão, usar arquivos ou o `bethstudio cli`. Clientes antigos
(protocolo 1 e 2) mostram o que já tinham recebido. Se `agent-groups.json` não puder ser lido, a
ponte fica aberta e o `events.log` registra.

## Depois

Codex e OpenCode nos grupos, quando o chat deles estiver fechado; limite por
memória livre na hora de abrir. Tarefas agendadas dentro da sessão, comandos em
segundo plano e respostas pela metade não voltam após o reinício.

## Volta pelo nome (Rodrigo, 2026-12-29)

`agent_groups_return.go`, no fim de `Follow`. Chave = lado + distro + nome dado pela pessoa. Exige um só
agente e um só Claude vivo com a chave, aberto (`startup`/`resume`) depois da saída (`left_at`), sem
retomada possível (`groupHeldBy`) e fora de `removed_sessions`. `name_by_bridge` marca o nome escolhido
por um agente, que não vale. A conversa antiga vai para `Prev`. `/register` de conversa desconhecida e
`/send` releem os registros quando há grupo fechado: sem isso, quem voltou falava com quem é de fora
por até 5 s.

## Abrir um agente novo no grupo (pergunta 41, aprovada pelo Rodrigo em 2026-12-30)

No seletor "Adicionar agentes" (mapa e cartão): onde (Windows ou a distro), pasta, nome opcional e,
se há mais de um, qual Claude. Código: `agent_groups_new.go`; tela: `NewAgentForm` em
`AgentGroups.tsx`. A interface pede `apiLevel` 5.

- **Entra pelo terminal**, nunca por pasta ou nome: o lugar é um `bridge_pending` com `opener` vazio,
  gravado antes de abrir o terminal e ligado ao número dele antes de digitar. Vale em qualquer grupo;
  no de ponte fechada, o terminal já segue a regra do grupo. Ao virar membro mantém o id, e por isso
  o cartão não sai do lugar.
- **Prazo:** 2 min sem Claude no terminal (5 se os processos não estão sendo lidos, contados também
  da abertura do Studio), ou 30 s com o terminal fechado: o lugar é desfeito e a tela diz por quê
  (`lost`, só em memória, 15 min). Com o Claude vivo não há prazo: pode haver uma pergunta na tela.
- **Aba:** a página cria a aba sem trocar a que está ativa. Se a página fechar antes, o terminal fica
  em "Não organizados".
- **Pasta e nome:** a pasta vai como argumento ao host, nunca no comando. O nome vai entre aspas na
  variável `BETHSTUDIO_PONTE_NOME`; no `--name`, só se `nameArg` o aceita, porque um `claude.cmd`
  passaria `&` ao cmd. A aspa curva (’) também fecha texto no PowerShell: `nameArg` a recusa.
- **Qual Claude:** `claude`, o `claude-studio` (se o comando é o do Studio) e os perfis com login ou já
  usados no grupo; o servidor só aceita o que ele mesmo achou. O WSL parado não é ligado para procurar.

Teste isolado: o Studio de teste lê os processos do PC inteiro, e um Claude real no terminal de mesmo
número parece ser o dele. Filtre por `WEZTERM_UNIX_SOCKET` na compilação de teste (`-overlay`).
