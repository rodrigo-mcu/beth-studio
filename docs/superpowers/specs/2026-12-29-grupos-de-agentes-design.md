# Grupos de agentes — decisões (2026-12-29)

Pedido do Rodrigo: recurso genérico, para qualquer usuário. Criar grupos de
agentes, ver um mapa de cada um com a troca de informações e, depois de reiniciar
o PC, reabrir cada grupo sem perder as sessões. A etapa 1 foi implementada em
2026-12-29 (seção "Etapa 1"); o mapa ainda não.

## Decidido ("sim pra todas", 2026-12-29)

- A primeira etapa é criar o grupo e "Abrir grupo": cada agente na pasta certa e
  na mesma conversa, começando só pelo Claude Code.
- Depois de um reinício, os grupos **esperam o clique**; não abrem sozinhos
  (há dezenas de agentes e o PC já fica perto do limite de processos).
- Cada agente fica em **um grupo só** (evita abrir a mesma conversa duas vezes).

## Mapa (pedido em 2026-12-29; desenho aprovado no mesmo dia)

O Rodrigo aprovou a maquete `2026-12-29-grupos-de-agentes-maquete.html` (dados
inventados; abre direto no navegador). Ela vale como referência da tela. As linhas de
"quem coordena quem" sempre visíveis, com um botão para esconder, são sugestão ainda
sem resposta dele (pergunta 10).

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
- O histórico de mensagens da ponte limita o mapa a cerca de 7 dias (não
  conferido).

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
