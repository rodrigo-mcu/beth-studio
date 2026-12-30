# Chat do agente: estilo Limpo — desenho

Data: 2026-12-30. Status: **pedido por Rodrigo; aguardando a aprovação dele pelas telas**.

## Intenção

Rodrigo pediu o jeito do chat de https://www.freeai.com/ no nosso: uma coluna, muito espaço em branco, cinzas neutros,
uma linha por ação. Foi refeito com os nossos componentes e ícones; nada do site (logo, desenho, código, CSS) foi copiado.

## Decisões

- `bethstudio.chatStyle` ganha `clean`. O padrão continua `bubbles`.
- O Limpo é o Fluido (`data-style="fluid"`) com `data-layout="clean"`: turnos, dobra, rolagem, índice, busca, largura e
  atalhos são os mesmos. O CSS fica em `src/chatClean.css`, sob esse atributo ou em classes `.cl-`. O `[data-style]` a
  mais no seletor vence as regras do Fluido em qualquer ordem de carregamento.
- **Cabeçalho** (48 px): o nome da conversa que o agente ou a pessoa deu (`pane_usage`), senão "Conversa com Claude"; o
  estado (Pronto, Trabalhando, Esperando você), que nos outros estilos fica no rodapé do campo; índice, busca e menu.
- **Ações**: uma linha cada, com o verbo no tempo certo (Lendo, Leu). Acima de seis seguidas, as primeiras se juntam e as
  cinco últimas ficam à vista (`groupedCount`). Ação sem resultado e parada fica no infinitivo: não se diz que terminou.
- **Permissão**: o chat não responde por aqui, então o cartão tem o texto e o botão que já existiam ("Abrir o terminal").
  O comando aparece só com uma única ação em curso; com mais de uma não dá para saber qual espera.
- **Modelo e tokens da resposta**: a conversa só traz a contagem da última, então a etiqueta sai só no último turno
  acabado. Os tokens são os escritos na última mensagem do agente. O contexto continua no campo.
- **Tempo de raciocínio**: não aparece. O servidor não manda, e a diferença entre horários incluiria fila e rede.
- **Barra do código**: mostra a linguagem. O nome do arquivo não vem na conversa.
- **Campo**: "+" anexa, microfone, provedor do Claude Studio (se o terminal usa um), fila, contexto e enviar. Não há
  etiqueta de esforço nem troca de modelo: o Studio não controla isso pelo chat. A dica do Enter está no botão de enviar.
- No claro o fundo é o branco do cartão do tema; a "Cor dos balões" vale como no Fluido.
- A página do celular e a janela de terminal destacada não têm estilos de chat do PC; nada mudou nelas.

## Conferência

`tests/chatClean.test.ts` e `/dev/chat-preview.html?mode=chat&style=clean&talk=limpo&output=412`, com `theme=light|dark`,
`busy=1`, `band=1`, `long=1`, `steps=open`, `queue=2`, `provider=1`, `title=...` e `bubble=accent|amber`.
