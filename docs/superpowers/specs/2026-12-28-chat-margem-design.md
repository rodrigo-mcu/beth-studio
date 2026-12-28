# Chat do agente: estilo Margem — desenho

Data: 2026-12-28. Status: **em prévia, aguardando aprovação do Rodrigo pelas telas**.

## Intenção

Rodrigo pediu para melhorar o design do chat, com uma captura do estilo Fluido em uso. Nela, o pedido é um bloco
cinza que parece desativado, hora, trabalho e avisos internos se misturam ao texto, e o dia fixo no alto passa por
cima da conversa.

Ideia única: **conversa na coluna, registro na margem**. Ler a coluna de cima a baixo dá só pedido e resposta.

## Abordagens

| Abordagem | Troca |
| --- | --- |
| Retocar o Fluido | Muda o que já se usa; contraria a regra de design do CONTRIBUTING.md |
| **Terceiro estilo, desligado por padrão, em cima do Fluido (escolhida)** | Mais uma opção; a lógica de turnos é a mesma |

## Decisões

- Preferência `bethstudio.chatStyle` ganha `margin`. O padrão continua `bubbles`.
- A Margem é o Fluido (`data-style="fluid"`) com `data-layout="margin"`: turnos, dobra, rolagem, índice e atalhos são
  os mesmos. Todo o CSS novo fica sob o segundo atributo ou em classes `.mg-`.
- **Margem** (138 px, à direita dela o texto): hora, tempo de trabalho, ações, erros e avisos internos, na altura da
  primeira linha do que descrevem. O clique no trabalho abre os passos na coluna. Os arquivos alterados não se repetem
  ali: já estão na lista sob a resposta.
- **Aviso interno** entra na margem do turno que ele provocou (`marginRows`). Sem turno depois, antes de uma mensagem da
  pessoa, ou se é uma interrupção, fica numa linha própria.
- **Pedido**: na mesma coluna, tinta de 5% da cor do texto com borda (ou a "Cor dos balões"), hora em negrito na margem.
  Dobra em 6 linhas, com "Ver tudo".
- O fundo do pedido, da ação em curso e do campo sai 14 px da coluna: o texto de tudo começa na mesma linha vertical.
- Copiar e ouvir têm lugar reservado e aparecem com o mouse ou o teclado; na última linha da conversa ficam à vista.
- O dia fica preso na margem, então nunca cobre o texto.
- "O agente espera uma resposta" aparece junto do campo, onde a pessoa já está olhando.
- Abaixo de 760 px de painel, a margem some e o registro vira uma linha acima do bloco. Abaixo de 1140 px, a barrinha
  (índice, busca, menu) ganha uma faixa própria.

## Conferência

`tests/chatMargin.test.ts` e `/dev/chat-preview.html?mode=chat&style=margin&talk=erp`, com `theme=light|dark`, `busy=1`,
`band=1` e `bubble=accent|amber`.
