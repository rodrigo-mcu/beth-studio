# Ponte que abre e comanda agentes, e "Pedir revisão a outro agente"

Data: 2026-12-10. Aprovado por Rodrigo (itens 3 e 5 da lista inspirada em
Herdr, Maestri e Conductor). Tudo desligado por padrão; liga em
**Configurações → Ponte de agentes → Abrir e comandar agentes**. O visual
padrão não muda: os botões e o rótulo só aparecem com a opção ligada.

## O que entra

### 1. Ferramentas novas da ponte (MCP `beth-ponte` e CLI `ponte`)

| MCP | CLI | O que faz |
| --- | --- | --- |
| `ponte_abrir_agente` | `ponte abrir <ferramenta> <pasta> [--prompt T] [--nome-agente N]` | abre um terminal novo na pasta, inicia o agente (claude, codex, cursor-agent, gemini, opencode, grok) e cola o prompt inicial quando o agente aparece |
| `ponte_ler_tela` | `ponte tela <agente> [linhas]` | últimas N linhas (padrão 40, máx. 400) do terminal do agente |
| `ponte_escrever_agente` | `ponte escrever <agente> <texto>` | cola um texto e Enter no terminal do agente (como a fila de mensagens) |
| `ponte_esperar_estado` | `ponte esperar-estado <agente> [segundos]` | espera o agente ficar **pronto** ou **esperando você** (padrão 120 s, máx. 600) |
| `ponte_fechar_agente` | `ponte fechar <agente>` | encerra o terminal de um agente que **o próprio chamador** abriu |

`<agente>` é o número do terminal (o que `ponte_abrir_agente` devolve) ou o
nome dado ao abrir. As ferramentas só aparecem em `tools/list` quando a
opção está ligada (o servidor pergunta ao Studio; sem Studio, não aparecem).
Quem já estava aberto vê as ferramentas na próxima sessão.

Caminho: servidor MCP / CLI → `POST /api/ponte/cmd {op,...}` (mesmo token
da ponte; também pela porta do WSL) → Studio → host. O terminal é aberto
pelo host, como "Novo terminal": não herda o ambiente do agente que pediu
(o problema de `CLAUDE_CODE_CHILD_SESSION` de `cli spawn` não acontece). Por
garantia, o comando digitado ainda tira `CLAUDECODE`,
`CLAUDE_CODE_CHILD_SESSION` e `CLAUDE_CODE_SESSION_ID` e põe
`BETHSTUDIO_PONTE_NOME=<nome>` (no WSL, também no `WSLENV`), para o agente
aberto entrar na ponte com esse nome e poder responder ao pai com
`ponte_enviar`.

Estado do agente: o que a janela do Studio já calcula para a fila de
mensagens (gancho de fase quando ligado, senão a tela), repetido a cada
1,5 s; sem janela, o arquivo do gancho (`agent-phase`) e o aviso do agente.
Logo depois de colar um texto, "pronto" só vale depois de ver "rodando" ou
de 20 s, para não devolver o pronto de antes do prompt.

### 2. Regras de segurança

- Só com **Abrir e comandar agentes** ligada (e a ponte ligada). Desligada,
  o Studio recusa todo `/cmd`.
- Ler tela, escrever e esperar valem só para agentes que o próprio chamador
  abriu (mesmo id na ponte, ou o mesmo terminal). A segunda opção,
  **Permitir comandar qualquer agente** (desligada), libera ler, escrever e
  esperar em qualquer terminal com agente.
- Fechar vale **só** para agentes que o chamador abriu, mesmo com a segunda
  opção. Terminais do usuário nunca são fechados pela ponte.
- No máximo 4 agentes abertos ao mesmo tempo por chamador.
- Profundidade: um agente aberto pela ponte não abre outro. A terceira
  opção, **Agente aberto pode abrir outro**, permite um nível a mais (2).
  O Studio reconhece o agente aberto pelo terminal ou pelo nome na ponte.
- Cada ação vai para o `events.log` (`PONTE_CMD op=... dono=... terminal=...
  ferramenta=... resultado=...`), nunca o texto do prompt nem da tela.
- Prompt e texto: até 20 000 caracteres. Nome: letras, números, `.`, `_`,
  `-` (até 40). Pasta: Windows `C:\...` ou Linux `/...` no WSL.
- O Studio guarda quem abriu quem só na memória: depois de reiniciar o
  Studio, ninguém mais comanda o agente aberto antes (falha fechada).

### 3. Quem abriu quem

A lista de terminais ganha `opened_by` para o terminal aberto pela ponte; o
cartão da barra lateral mostra "aberto por <nome>" numa linha pequena. Sem
agente aberto pela ponte, nada muda.

### 4. Pedir revisão a outro agente / Ajudar a resolver conflitos

No painel da pasta, aba **Mudanças**, e no diff de um arquivo, com a opção
ligada, aparece **Pedir revisão**. A caixa escolhe:

- **Revisor:** um agente novo (Codex, Claude, ...) aberto na mesma pasta, ou
  um agente já aberto nessa pasta.
- **Devolver a revisão para:** um agente da ponte nessa pasta (o revisor
  manda pela `ponte_enviar`) ou "só no terminal do revisor".

O Studio (`POST /api/ponte/revisao`) monta o prompt: rodar `git status`,
`git diff` e `git diff --staged` (ou só o arquivo do diff aberto), revisar
sem alterar arquivos nem fazer commit (só leitura, por instrução), listar
problemas com arquivo:linha, e mandar o resultado ao agente indicado. O
agente aberto conta no limite do "Studio" (dono "você") e aparece com
"aberto por você".

Quando a pasta está em conflito de merge/rebase/cherry-pick (`/api/worktree`
passa a devolver `conflicts` e `op`), aparece **Ajudar a resolver
conflitos**: manda a lista de arquivos em conflito e a operação ao agente
escolhido (novo ou já aberto), pedindo para resolver, mostrar o que decidiu
e não fazer commit, push nem `--continue` sem o usuário pedir.

## Fora desta vez

- Avisar o agente sozinho quando as ferramentas ligam (`tools/list_changed`).
- Guardar quem abriu quem entre reinícios do Studio.
- Mandar o diff inteiro no prompt (vai a instrução de rodar `git diff`).
