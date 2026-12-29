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

Teste isolado com `BETHSTUDIO_HOST_ID`: o host não grava `hosts\<id>.pid`, e sem ele não há
restauração nem registro de sessão; o teste precisa criá-lo com o PID do host. O terminal usa o
PATH do Windows, não o do Studio: `claude` abre o verdadeiro. Chame o falso pelo caminho
completo e troque o comando em Retomar sessões.

## Depois

**A ponte só funciona dentro deste grupo** (pedido do Rodrigo em 2026-12-29): opção por grupo,
desligada por padrão. Ainda sem bloqueio e sem tela. O arquivo já aceita `bridge_only` no grupo
(ausente = desligado), e `groupOfSession(sessão)` responde o grupo sem ler disco nem tomar
trava, inclusive para um id que a conversa tinha antes de um `/clear`.

Codex e OpenCode nos grupos, quando o chat deles estiver fechado; limite por
memória livre na hora de abrir. Tarefas agendadas dentro da sessão, comandos em
segundo plano e respostas pela metade não voltam após o reinício.
