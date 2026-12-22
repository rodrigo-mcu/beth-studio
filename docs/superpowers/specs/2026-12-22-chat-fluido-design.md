# Chat do agente: estilo Fluido — desenho

Data: 2026-12-22. Status: **aprovado por Rodrigo em 2026-12-22**, com três ajustes aprovados no mesmo dia
(seções 3.2, 3.3 e 3.4).

## 1. Intenção

Rodrigo pediu um chat gráfico "melhor, mais moderno, mais bonito, mais fluido". Na captura dele, o texto fica
preso à esquerda de uma coluna de 1400 px, e narração, ações e relatório final têm o mesmo peso, em caixas
parecidas. O que importa, a resposta, se perde.

Ideia central: **o trabalho recolhe e a resposta fica**.

Fora do escopo: mudar o padrão, o celular, o que o servidor lê, e a rolagem suave (já brigou com a mão antes).

## 2. Abordagens

| Abordagem | Troca |
| --- | --- |
| Retocar os balões | Menos trabalho, mas o excesso de caixas continua |
| Trocar o visual atual direto | Todos veriam; contraria a regra de design do CONTRIBUTING.md |
| **Estilo com nome, desligado por padrão (escolhida)** | Dois visuais para manter; quem usa hoje não perde nada |

## 3. Decisões

### 3.1 Turnos (`lib/chatFluid.ts`, puro)

- `fluidRows` parte de `buildRows`. Resposta = o texto depois da última ação; o resto são passos.
- A pausa de 10 min não parte o turno. Dia, aviso, compactação ou mensagem do usuário no meio partem em
  trechos, e todos recolhem quando a resposta chega.
- O turno acaba antes disso com uma interrupção, ou com uma ação que ficou sem resultado.
- Sem resposta final, ou com o agente ocupado, os passos ficam abertos: nenhum texto some.
- Turno sem ações não ganha linha. A duração vai do que iniciou o turno até a última mensagem do agente e some
  quando não dá para saber. Com o começo fora da janela, a linha diz "mais de N ações".
- O turno que acaba com a pessoa lendo mais acima não recolhe: o texto não some da frente dela.

### 3.2 O que mudou (ajuste 1)

`changedFiles`: arquivos distintos das edições concluídas e sem erro. No Windows o caminho não diferencia
maiúsculas nem barras. A soma de linhas vem de `editStat`. Entrada cortada ou `replace_all` tira a soma inteira:
nunca aparece uma soma parcial como total. Os erros vêm antes dos arquivos na linha, que quebra em vez de cortar.

### 3.3 Escolha à mão (ajuste 2)

`lib/chatKept.ts` guarda, fora dos componentes, o que foi aberto ou fechado (passos, grupos, ações, dobras). A
chave é o id de qualquer mensagem do trecho, então resiste a janela cortada, a séries que se juntam e à troca de
visão. Fica só em memória, com limite de 6000 chaves, sem texto da conversa. Uma ação aberta à mão mantém abertos
o grupo e os passos onde ela está.

### 3.4 Preferências

Locais, como as outras do chat: `bethstudio.chatStyle` (`bubbles` | `fluid`) e `bethstudio.chatSteps`
(`auto` | `open`, ajuste 3), a segunda visível só com o Fluido.

### 3.5 Visual

Só cores e fonte do tema. Uma coluna central de 680, 760 ou 1120 px; texto até 76ch. Um fio à esquerda dos passos;
só erro e ação em curso têm ponto. Tabela com linhas horizontais. Rodapé do campo fora da caixa. Todo o CSS que
muda algo existente fica sob `.bc-root[data-style="fluid"]`; sem o atributo, DOM e CSS são os de antes.

### 3.6 Rolagem

No Fluido, um `ResizeObserver` mantém o fim quando uma imagem carrega depois (nos Balões a conversa pode abrir até
88 px acima do fim; ficou como estava). Não age na busca nem logo depois de um clique na lista.

## 4. Passos

1. Testes e funções puras: `tests/chatFluid.test.ts`, `lib/chatFluid.ts`, `lib/chatKept.ts`.
2. `ChatText` (texto comum aos dois estilos), `ChatFluid`, `ChatKeep`; integração em `ChatView`, `ChatActions` e
   `ChatComposer`.
3. CSS, Configurações e página de conferência (`/dev/chat-preview.html?style=fluid&talk=work`, com `busy=1`,
   `edits=1`, `steps=open`, `settings=1`).
4. Comparar o DOM e as capturas dos Balões com o código anterior.

## 5. Segunda entrega: arquivos alterados e índice

### 5.1 Arquivos alterados no fim da resposta (`lib/chatFiles.ts`, puro; `ChatFiles.tsx`)

- A lista sai das ferramentas de edição gravadas no turno inteiro (todos os trechos, se a pessoa escreveu no meio) e
  aparece só no último trecho, com o turno concluído. O que um comando ou um subagente alterou não entra.
- A linha recolhida continua com o resumo ("alterou chat.ts e mais 2 (+48 −12)"): ela fica no topo, antes de uma
  resposta que pode ser longa. A lista é o detalhe clicável no fim e não repete o total.
- **+/−**: comparação linha a linha do trecho antigo com o novo. O contexto que o agente repete nos dois não conta;
  `editStat`, dos Balões, soma os trechos inteiros e ficou como estava. Sem número quando a conta não seria certa:
  entrada cortada em 4 KB, `replace_all`, ou `Write` por cima de um arquivo que já existia.
- **Clique**: o chat pergunta a `/api/worktree/diff` antes. Com diferença, abre o painel Mudanças (que mostra a mudança
  pendente do arquivo, não só a deste turno), na pasta do terminal ou, se o arquivo é de outro repositório, na raiz
  dele. Sem diferença ou com erro, o painel não abre: a linha diz o motivo e mostra a edição gravada.
- Caminhos do WSL passam por `paneFolder` (viram `\\wsl.localhost\<distro>\...` no Windows).

### 5.2 Índice das mensagens da pessoa (`lib/chatIndex.ts`, puro; `ChatIndex.tsx`)

- Ponto atual: a última mensagem cujo topo passou de um terço da tela; no fim da conversa, a última; depois de um
  salto, a escolhida, até a pessoa rolar.
- O salto desenha mais mensagens se precisar, deixa de seguir o fim e devolve o foco a quem o tinha.
- O aviso de mensagens não carregadas fica no topo da lista; carregar não move a lista nem a conversa.
- Atalhos no catálogo (`chat_prev_message`, `chat_next_message`): Alt+↑/↓ no Windows; ⌘⌥↑/↓ no Mac, onde ⌥ com seta
  edita texto. Valem só com o foco no chat. No meio de uma resposta, "anterior" volta primeiro ao começo dela.

### 5.3 Página "Chat do agente" nas Configurações

No grupo "IA e voz", com Visão, Aparência, Contexto e "Perguntas do Claude em painel". "Sessões e processos" ficou com um
atalho. Nenhuma chave nem padrão mudou.

Conferência: `/dev/chat-preview.html?style=fluid&talk=work&files=9`, `?style=fluid&asks=60&older=1`, `?page=chat`,
`?page=retomar`.
