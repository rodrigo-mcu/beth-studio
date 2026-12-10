# Papéis de agentes e nota de progresso — desenho

Data: 2026-12-10. Ideia aprovada pelo Rodrigo (item 8 da lista inspirada em
Maestri e Conductor). Opcional e **desligada por padrão**: Configurações >
Sessões e processos > Papéis de agentes. Com a chave desligada nada muda
(regra de design): o "Nova aba" não mostra a escolha de papel, o cabeçalho do
terminal não ganha botão e os comandos digitados são os de sempre.

## O que é

- **Biblioteca de papéis.** Cada papel tem nome e instruções. Já vêm quatro
  modelos editáveis em pt-BR: Revisor, Testador, Implementador e
  Documentador. Dá para editar, apagar, criar outros e "Restaurar os
  modelos".
- **Instruções por repositório.** Pasta + texto. O texto vale para todo
  agente que o Studio abre dentro daquela pasta (ou de uma subpasta). Fica na
  pasta de dados do Studio, nunca no repositório.
- **Nota de progresso** (chave separada, desligada por padrão). O agente
  recebe a instrução de manter `.beth/notas.md` na pasta em que foi aberto
  (tarefa, progresso, decisões, próximos passos). O cabeçalho do terminal de
  agente ganha o botão "Nota", que abre um painel com o arquivo, relido a
  cada 3 s enquanto está aberto.

## Onde a instrução entra

O Studio monta um texto único (papel + instruções dos repositórios que
casam com a pasta + instrução da nota) e grava em
`<pasta de dados>/papeis/i-<sha256>.md` (nome pelo conteúdo, então o mesmo
texto reaproveita o arquivo). O comando digitado no terminal ganha só uma
opção com o caminho desse arquivo, logo depois do nome do programa:

- **Claude Code:** `claude --append-system-prompt-file "<arquivo>" ...`
  (`claude --help` lista `--append-system-prompt[-file]`). O texto entra no
  fim do system prompt, sem trocar o do Claude.
- **Codex:** `codex -c "developer_instructions=Leia o arquivo <arquivo> antes
  de comecar e siga as instrucoes dele durante toda a sessao." ...`. A chave
  `developer_instructions` do `config.toml` acrescenta instruções de
  desenvolvedor sem trocar as do modelo; o valor não é TOML válido, então o
  Codex usa o texto cru (`codex --help`: "If it fails to parse as TOML, the
  raw string is used as a literal"). Só ASCII nesse texto: o PowerShell 5
  pode estragar acentos ao repassar argumentos.
- **Outros agentes** (Cursor, Grok, Gemini): sem mecanismo conhecido; o
  comando fica como está e a escolha de papel não aparece para eles.

Por que arquivo e não o texto na linha de comando: o texto tem várias linhas
e aspas, e o mesmo comando é digitado em PowerShell, cmd, Git Bash, bash do
WSL e zsh do Mac, cada um com regras de aspas diferentes. Um caminho entre
aspas duplas funciona nos cinco. O Studio recusa (e abre sem papel, avisando
no log) um caminho com `"`, `$`, `` ` ``, `%` ou `!`. No WSL o caminho vira
`/mnt/c/...`.

## Onde se escolhe o papel

1. **Nova aba** (`NewTerminalDialog`): com Claude ou Codex escolhido, aparece
   "Papel (opcional)": "Sem papel" + os papéis. As instruções do repositório
   e a nota entram mesmo sem papel.
2. **Atalhos de agentes** (celular, `launchers.go`): cada atalho ganha o campo
   "Papel" (vazio = sem papel), editado em Configurações > Celular. O PC
   monta o comando ao abrir (`hub.launch`), então o celular não precisa saber
   nada de papéis.
3. **Abrir o agente em outra pasta** pela barra de endereço do terminal
   (`openAgentFolder`): sem escolha de papel (o gesto é rápido, sem
   diálogo); entram as instruções do repositório e a nota.

## Nota: arquivo e não a ponte

A nota é um arquivo `.beth/notas.md` na pasta da tarefa, e não uma
ferramenta MCP `ponte_nota`, porque:

- funciona com qualquer agente que escreve arquivos, com ou sem a ponte
  instalada (a ponte é opcional e só existe nos agentes registrados);
- o agente já tem permissão para escrever na pasta em que trabalha; um
  arquivo fora dela (pasta de dados do Studio) faria o Claude pedir
  permissão a cada atualização;
- a nota fica junto da tarefa e sobrevive ao Studio fechado.

Para não sujar o repositório, o Studio põe `.beth/` em `.git/info/exclude`
(o caminho vem de `git rev-parse --git-path info/exclude`, que acerta também
em worktrees) quando a pasta é do Windows ou do Mac; a instrução também
pede ao agente que confira isso (é o que cobre o WSL). Nunca no
`.gitignore`.

O painel lê pela pasta atual do terminal (`GET /api/papeis/nota?pane=N`): o
Studio acha a pasta do terminal na lista do host e, no WSL, lê por
`\\wsl.localhost\<distro>\...`. Até 256 KB. Um terminal = uma pasta = uma
nota; dois agentes na mesma pasta dividem a nota (limite aceito nesta
versão).

## Para outros recursos (ponte, revisão por outro agente)

- Go: `papelInstrucaoPara(roleID, cwd string) string` devolve o texto pronto
  (vazio com a chave desligada) e `papelAgentCommand(command, roleID, cwd,
  shellID string) (string, error)` devolve o comando com a opção certa.
- HTTP: `GET /api/papeis/instrucao?papel=<id>&cwd=<pasta>` -> `{text}` e
  `POST /api/papeis/comando {command, role_id, cwd, shell_id}` ->
  `{command}`.

## Arquivos

- `bethstudio-web/papeis.go` (+ `papeis_test.go`): configuração
  (`papeis.json` na pasta de dados), modelos, texto, comando, exclude, nota.
- `frontend/src/lib/papeis.ts` (+ `tests/papeis.test.ts`), 
  `components/PapeisSection.tsx`, `components/AgentNotePanel.tsx`; ajustes em
  `NewTerminalDialog.tsx`, `App.tsx`, `TerminalView.tsx`,
  `LaunchersSection.tsx`.

## Fora desta versão

- Nota no celular.
- Hibernar um Claude aberto com papel: `--append-system-prompt-file` é uma
  opção que a hibernação não conhece, então esse terminal não hiberna (o
  caminho seguro).
- Papel por atalho escolhido no próprio celular (o atalho já traz o papel).
