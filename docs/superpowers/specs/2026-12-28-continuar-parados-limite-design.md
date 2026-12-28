# Continuar os Claudes parados pelo limite (2026-12-28)

Pedido do Rodrigo: ele resolve o limite num terminal (outra conta, uso extra) e os outros
Claudes ficam parados no menu de limite. "Ele automaticamente dá Enter escolhendo Stop and
wait for limit to reset, e depois manda um continue."

Não confundir com "Continuar quando o limite renova" (2026-12-09), que espera a hora
oficial. Aqui a pessoa diz que o limite já foi resolvido.

## 1. Ação "Continuar agentes parados pelo limite"

Onde abre a lista: menu **Ferramentas** da lateral (principal), botão em **Todos os
terminais** e item na bandeja. O menu Ferramentas é um botão novo ao lado de Configurações,
na lateral aberta e na recolhida, por decisão do Rodrigo (muda o visual padrão). Só tem este item.

A lista mostra os Claudes parados pelo limite, já marcados, e os que ficam de fora com o
motivo. Nada é enviado sem o botão **Continuar**.

Por terminal, no Go (funciona com a janela escondida; fechar a lista não interrompe):

1. relê a tela; trabalhando, pergunta, permissão, texto digitado, sem limite: fica de fora;
2. menu de limite aberto: acha "Stop and wait for limit to reset" **pelo texto**, leva o
   cursor com as setas, relê e só então dá Enter. As outras opções compram uso ou trocam
   modelo ou plano. Sem a opção (ou com ela repetida), nada é apertado;
3. cola `continue`, confere que a caixa mostra exatamente isso, dá Enter e confere que saiu;
4. 4 s depois, olha se o limite ainda vale. Se vale, diz isso; não repete.

Um terminal por vez, 2 s entre eles, no máximo um envio por terminal e uma execução por vez.
Um aviso de limite seguido de mensagem ou resposta é antigo e não conta.

## 2. Opção "Fechar sozinho o menu de limite"

Configurações > Aparência geral > Avisos de agente. **Desligada por padrão**
(`limit_menu_close` no `web-settings.json`). Só faz o passo 2; nunca manda `continue`.

Vigia: a cada 10 s, no máximo 8 terminais com Claude, em rodízio. Responde na segunda leitura
seguida com o cursor no mesmo lugar, para não atropelar quem está escolhendo. No máximo 2
tentativas por aparição; depois avisa uma vez. Desligada, não lê nada.

## 3. Opção "Ao trocar de conta, continuar e não perguntar mais"

Configurações > Retomar sessões. **Desligada por padrão** (`agent_resume.account_keep`). O
Claude Code 2.1.358 tem uma tela nova ("Continue this session as…", "Started as", "Using").
O mesmo vigia escolhe "Continue, and don't ask again for…"; sem ela, "Continue". Nunca
"Change login" nem "Exit Claude Code".

- Se a conta em uso é uma chave de API (cobrada por consumo), não responde e avisa.
- "Ao retomar, aceitar copiar…" também reconhece a tela, só nos terminais retomados, e escolhe
  só o "Continue" simples. Sem ele, não escolhe e avisa.
- Na ação 1, a tela é respondida só com esta opção ligada; senão o terminal fica de fora com
  "pede confirmação da troca de conta". Se ela aparece depois do Enter: se o `continue` voltou
  para a caixa, só dá Enter; se está na conversa, terminou; se não dá para saber, não repete e diz.
- As contas não vão para log nem aviso.

## Rotas

`GET /api/limite-parados`, `GET|POST /api/limite-parados/run`, `GET|POST
/api/limite-parados/settings`. Só no Studio do PC (Studio remoto: 403; o celular não tem a
rota). `apiLevel` não sobe: com um Studio sem a rota, a lista avisa e a opção some.

## O que não foi visto

Nenhuma das duas telas foi capturada num terminal de verdade. Os textos vêm das cadeias do
`claude.exe` 2.1.358; título, ordem, numeração e rodapé são supostos, e as telas dos testes são
montadas. O detector aceita as variações (com e sem número, com e sem rodapé, rótulo quebrado).
Na dúvida ele não aperta nada. Quando uma tela real aparecer, ela entra nas fixtures.
