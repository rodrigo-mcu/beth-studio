# Tarefa isolada em git worktree, commit/push/PR com um botão e tarefa a partir de issue — desenho

Data: 2026-12-10. Aprovado pelo Rodrigo (itens 1, 2 e 7 da lista inspirada em
Conductor, T3 Code e Herdr). Detalhes decididos pelo agente, sem perguntas.

Opcional e **desligado por padrão**: Configurações > Sessões e processos >
Tarefas isoladas (git worktree). Com a opção desligada nada aparece (regra de
design): nem a escolha "Tarefa isolada…" na Nova aba, nem o botão "Commit e
PR…" no painel Mudanças.

## Onde fica a configuração

`tasks.json` na pasta de dados do Studio (`%APPDATA%\bethstudio`, modo 0600),
nunca no repositório:

- `enabled`: a chave da seção.
- `repos[]`: nome, shell (`powershell`, `wsl.Ubuntu`…; define o lado), pasta
  do repositório, pasta das tarefas (vazia = `<repo>/.beth-worktrees`),
  arquivos ignorados a copiar (um caminho relativo por linha, ex. `.env`),
  script de preparação, script de limpeza, agente padrão e branch base
  (vazia = a branch atual do repositório).
- `tasks[]`: id, repositório, nome, slug, branch, base, pasta, terminal,
  agente, issue (número, título, link) e data.

`POST /api/tasks/config` (salvar repositórios e a chave) só vale no PC: o
Studio remoto e o celular recebem 403, porque os scripts rodam no PC.

## Onde o git roda

O shell do repositório decide o lado. Repositório de shell WSL: o git, os
scripts e as cópias rodam **dentro do WSL**
(`wsl.exe -d <distro> --cd <pasta> --exec …`); a pasta é Linux. Um caminho
`\\wsl$\Distro\…` ou `\\wsl.localhost\Distro\…` vira `/…` e `C:\…` vira
`/mnt/c/…`. Repositório do Windows (ou do Mac): o git do próprio sistema, sem
janela. O painel Mudanças manda caminhos que o Windows abre; um caminho UNC do
WSL também roda o git dentro da distro.

## Nova tarefa

1. Escolhe repositório, nome (opcional se houver issue), agente, issue
   (URL ou número) e um primeiro pedido opcional.
2. Slug: minúsculas sem acento, `[a-z0-9-]`, até 40 letras; com issue,
   `issue-<n>-<título>`. Branch `beth/<slug>`; se a branch ou a pasta já
   existe, `-2`, `-3`…
3. Pasta das tarefas dentro do repositório: entra no
   `<git-common-dir>/info/exclude` (`/.beth-worktrees/`), nunca no
   `.gitignore`.
4. `git worktree add -b beth/<slug> <pasta> <base>`.
5. Copia os arquivos da lista que o git **ignora** (`git check-ignore`); um
   arquivo que o git não ignora não é copiado (vira aviso), para não aparecer
   como mudança nem ir num commit.
6. Script de preparação na pasta nova (até 10 min, saída final como aviso se
   falhar). A tarefa é criada mesmo assim.
7. Abre um terminal na pasta com o agente (mesmo caminho dos atalhos e das
   automações: `hub.launch`). Com issue ou primeiro pedido, espera o agente
   aparecer no terminal e cola o texto (como a fila de mensagens).

## Lista de tarefas

Repositório, branch, terminal (aberto/fechado), e git: à frente/atrás do
upstream (ou da base, sem upstream) e arquivos não commitados. Ações: ir ao
terminal (ou abrir de novo na pasta), Commit e PR…, Arquivar…

## Arquivar

Mostra o que se perde: arquivos não commitados, commits não enviados e o
terminal aberto. Nada é apagado sem a pessoa confirmar: o pedido sem confirmação
volta com `need_confirm` e o estado de agora; se o estado mudou desde que a
tela abriu, a tela mostra de novo antes de confirmar. Depois: script de limpeza, fecha o terminal da
tarefa, `git worktree remove` (com `--force` só se confirmou perder mudanças) e,
se marcado, apaga a branch (`git branch -d`; `-D` só se confirmou perder
commits não enviados).

## Commit, push e PR

No cartão da tarefa e no painel Mudanças (qualquer pasta git):

- Resumo do diff (arquivos e status), mensagem com dois atalhos: **Gerar do
  diff** (sem IA: verbo e lista de arquivos) e **O agente escreve** (só com
  terminal da tarefa aberto: cola um pedido para o agente gravar a mensagem em
  `<git-dir>/beth-commit-msg.txt`; o diálogo lê esse arquivo a cada 3 s, até
  3 min).
- Commit: `git add -A`, recusa se algum arquivo preparado parecer segredo
  (`.env*` fora de exemplo, `.pem`, `.key`, `.p12`, `.pfx`, `.p8`, `.cer`,
  `id_rsa`…, `credentials.json`), e `git commit -F -`. Os ganchos do
  repositório (ex. `tools/git-hooks/pre-commit`) rodam normalmente.
- Push: `git push -u origin <branch>`. Nunca `--force`.
- PR (opcional, rascunho como opção): GitHub com `gh` se estiver instalado no
  Windows; senão a API REST com o token do `git credential fill` (no mesmo
  lado do git). Gitea (qualquer outro host): API `/api/v1` com o mesmo token;
  rascunho vira título `WIP: `. Sem token ou se a API recusar, mostra o link
  de comparar/criar PR do host. O token nunca é gravado, logado nem mostrado;
  URLs com usuário:senha são apagadas das mensagens de erro.
- Recusa push/PR quando a branch é a própria base.

## Issue

`POST /api/tasks/issue {repo_id, ref}`: URL completa (`…/issues/12`) ou
`#12`/`12` (usa o `origin` do repositório). GitHub e Gitea, mesmo token (issue
pública funciona sem token). Título e corpo (até 8000 letras) vão no primeiro
pedido ao agente, com o link.

## Fora desta versão

- Botão no celular (o app do celular não ganha a tela nesta versão).
- Escolher a branch base numa lista (é um campo de texto).
- Teste real com WSL na CI: só a montagem dos comandos do WSL é testada.

## Testes

Go: repositórios git temporários (criar, copiar ignorados, exclude, status,
arquivar com e sem confirmação, branch duplicada, commit com segredo recusado,
push para remoto bare, PR no GitHub e no Gitea com servidor HTTP falso, issue
com servidor falso, link de comparar sem token). Frontend: funções puras de
`lib/gitTasks.ts` (status, slug de prévia, mensagem gerada).
