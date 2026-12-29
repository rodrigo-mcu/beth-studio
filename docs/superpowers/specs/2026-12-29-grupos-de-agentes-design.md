# Grupos de agentes — decisões (2026-12-29)

Pedido do Rodrigo: recurso genérico, para qualquer usuário. Criar grupos de
agentes, ver um mapa de cada um com a troca de informações e, depois de reiniciar
o PC, reabrir cada grupo sem perder as sessões. Nada implementado em 2026-12-29.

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

## Depois

Codex e OpenCode nos grupos, quando o chat deles estiver fechado; limite por
memória livre na hora de abrir. Tarefas agendadas dentro da sessão, comandos em
segundo plano e respostas pela metade não voltam após o reinício.
