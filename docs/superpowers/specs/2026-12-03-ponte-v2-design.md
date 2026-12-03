# Ponte v2: programa Linux nativo, entrega garantida e diagnóstico — desenho

Data: 2026-12-03. Base: `2026-10-31-ponte-agentes-design.md` (a ponte) e
`2026-12-02-ponte-caixa-de-entrada-design.md` (a caixa de entrada).

## Problema (medido em 2026-12-03)

- O Claude do Windows manda para o Grok (WSL) e chega; o Grok manda e não
  chega ao Claude. O registro do WSL já foi estragado uma vez por um `sh -c`
  com `$` expandido cedo (`exec ""`, corrigido em f5d9bee com o lançador em
  arquivo). No WSL tudo ainda passa por caminhos frágeis: o `.exe` do Windows
  pelo interop (hooks e as outras ferramentas) ou `sh <lançador> <.../mnt/c/...>`.
- Custo com 6 agentes: 6 servidores MCP (118 MB) e 16 processos de hook
  (183 MB), quase todos `.exe` do Windows rodando pelo interop.
- A entrega não tinha confirmação: o Studio tirava a mensagem da caixa ao
  responder o `/wait`. Se a resposta se perdia (conexão do WSL caiu, servidor
  MCP morreu antes de o modelo ler), a mensagem sumia sem ninguém saber.
- Não havia como ver, num lugar só, quais agentes não estão na ponte e por quê.

## 1. Programa Linux nativo no WSL, registro literal

- **Caminho fixo**: `~/.local/bin/bethstudio-ponte` (no disco do Linux, não no
  `/mnt/c`: sem o problema de páginas misturadas do drvfs, ver
  `ponteLinuxLauncher`). O "Registrar" do lado WSL (Claude, hook do Claude,
  Codex, Grok, Cursor) instala/atualiza o programa antes de registrar: um
  script em arquivo (`<dados>\bethstudio-ponte-install.sh`) roda com
  `wsl.exe -d D --exec sh <script> <origem> <pasta de dados>` (argumentos
  literais, nenhum shell no meio); copia com nome temporário e troca com `mv`
  (processos que rodam a versão velha continuam com o inode velho).
- **Registro** (só texto literal, sem `sh -c`, sem `$`, sem `env`):
  - Claude: `claude mcp add --scope user beth-ponte -- /home/u/.local/bin/bethstudio-ponte ponte-mcp --lado wsl`
  - hook do Claude: `/home/u/.local/bin/bethstudio-ponte ponte-hook`
  - Codex/Grok/Cursor: `command = "/home/u/.local/bin/bethstudio-ponte"`,
    `args = ["ponte-mcp","--lado","wsl","--ferramenta","grok"]`; hook de início
    `/home/u/.local/bin/bethstudio-ponte ponte inicio --lado wsl --ferramenta grok`.
- **Descoberta** (no próprio programa): a pasta de dados do Studio vem de
  `~/.config/bethstudio/ponte.conf` (`dir=/mnt/c/Users/<u>/AppData/Roaming/bethstudio`,
  gravado pelo instalador), senão `BETHSTUDIO_PONTE_DIR` (registros antigos),
  senão a busca em `/mnt/c/Users/*`. Lê `ponte-wsl.json` dali e guarda uma
  cópia em `~/.config/bethstudio/ponte-wsl.json` com permissão 600 (vale se o
  `/mnt/c` não responder). O endereço: o do arquivo; se não conecta, o gateway
  da rota padrão (`/proc/net/route`) na porta 47920; depois o `127.0.0.1` do
  `ponte.json` (rede espelhada). O token só sai de arquivo: nunca em argumento,
  variável do registro ou log.
- **Windows** continua igual (`bethstudio-tool.exe ponte-mcp`, hook, CLI).
- **Migração**: o registro antigo do WSL (`.exe` pelo interop ou
  `sh <lançador>`) continua funcionando, mas a conferência o marca como
  "registro antigo" e o diagnóstico oferece **Registrar de novo**, que instala
  o programa e troca o registro (com a cópia de segurança de sempre). O modo
  nativo vale quando a opção "Agentes do WSL pelo Linux" está ligada (a porta
  na placa do WSL); desligada, o WSL fica no modo antigo, como hoje.

## 2. Entrega garantida

- **Id e reenvio idempotente**: cada envio leva um `uid` do cliente (sorteado
  uma vez por mensagem). Se a resposta do `/send` se perde, o cliente repete
  com o mesmo `uid` (até 3 vezes) e o Studio devolve a mesma mensagem, sem
  duplicar. O `uid` fica no recibo por 24 h.
- **Confirmação de recebimento (protocolo 2)**: o `/wait` do cliente novo
  (`v:2`) não tira mais a mensagem da caixa. Ele devolve as não confirmadas e,
  no `/wait` seguinte, o cliente manda `got` (os ids que recebeu). Só então a
  mensagem vira **entregue**. Sem confirmação, ela volta no próximo `/wait`
  (o cliente ignora id repetido). O texto fica guardado até a **leitura**
  (`/ack`, como hoje: `ponte_aguardar`, `ponte ler`) e então sai do disco.
  Processo novo do mesmo agente (Claude reaberto, `/mcp`, `--resume`): o que
  foi entregue ao processo velho e não foi lido é entregue de novo.
- **Entregue e não lida** (revisão de 03/12): quem não manda `/ack` (sessão
  de canal sem `ponte_aguardar`, Codex/Grok/Cursor parados) não pode encher
  a ponte. Os limites (100 por caixa, 8 MB) contam só as não confirmadas;
  das confirmadas e não lidas a caixa guarda as 20 mais novas, no máximo
  24 h e 8 MB no total. Processo novo recebe de novo no máximo essas 20,
  uma vez só, com "(reenvio: ...)" no começo, sem acordar a sessão (o hook
  só acorda pelo que ainda não foi entregue). Numa sessão de canal (linha de
  comando do Claude com `--dangerously-load-development-channels
  server:beth-ponte`, ou `BETHSTUDIO_PONTE_CANAL=1`), entregue pelo canal
  conta como lida.
- **Gravação**: a cópia do estado é tirada sob a trava e o JSON é montado
  fora dela; a `.bak` é regravada no máximo uma vez por minuto. A mensagem
  fica "pendente" até gravar: não é oferecida, e um reenvio com o mesmo uid
  espera o resultado (se a gravação falhar, não responde "já chegou").
- **Estados para o remetente**: `enviada` (destino na ponte) ou `guardada`
  (destino fora) → `entregue` → `lida` (ou `venceu`, 7 dias). Nova ferramenta
  `ponte_estado` e `ponte estado` no CLI: as últimas mensagens de quem pergunta,
  com o estado. A resposta do envio já traz o número (#N).
- **Aviso de atraso**: mensagem ainda não entregue depois de 10 min
  (`BETHSTUDIO_PONTE_ATRASO_S` só para testes) gera **um** aviso ao remetente
  ("ainda não entregue a X; continua guardada e será entregue quando X
  voltar") e a linha `PONTE ATRASO` no `events.log`. Depois do aviso, o
  remetente também recebe "entregue" e "lida" dessa mensagem. Mensagem a quem
  está ligado e entregue a tempo continua sem avisos.
- Cliente antigo (sem `v:2`) continua com o comportamento de antes.
- **Caso Grok→Claude**: o Claude sem conexão (servidor fora, registro
  estragado, Studio reiniciado) recebe tudo ao voltar; o Grok vê "guardada"
  ou "enviada" e, se passar de 10 min, recebe o aviso de atraso.

## 3. Diagnóstico automático

- `GET /api/ponte/diagnostico` (só no PC; a porta do WSL deixa só ler):
  junta os agentes que o Studio vê rodando nos terminais (Claude, Codex,
  Grok, Cursor; pela leitura de processos que já existe) com os agentes na
  ponte (pelo pid do agente, senão pela pasta e ferramenta).
- Resumo: **"Ponte: 34 de 38 agentes conectados"**. Para cada agente fora, o
  porquê, do mais provável ao menos:
  1. ponte desligada;
  2. registro estragado (`ponteDiagnoseEntry`) → **Registrar de novo**;
  3. não registrado nesta ferramenta/lado → **Registrar**;
  4. WSL: a porta da ponte na placa do WSL não está aberta ou o WSL não a
     alcança → **Liberar no firewall** / **Testar**;
  5. registro antigo (WSL pelo `.exe`) → **Registrar de novo**;
  6. o processo MCP não conectou (sessão aberta antes do registro, ou o
     servidor morreu) → "feche e abra a sessão, ou `/mcp` → reconectar".
  Conectado com cliente antigo (protocolo < 2): "versão antiga" (aviso, sem
  contar como fora).
- Os registros são conferidos ao pedir o diagnóstico completo (botão
  "Verificar de novo") e guardados por 5 min; a lista ao vivo usa o guardado.
  Uma conferência por vez; antes de cada distro a lista das que rodam é lida
  de novo (o `wsl.exe -d` e o `\\wsl.localhost` ligariam uma parada) e o
  `$HOME` já descoberto é reaproveitado (30 min). Pedido que chega pela porta
  do WSL nunca confere registros (sem `wsl.exe`): usa só o guardado.
- CLI: `bethstudio-tool.exe ponte diagnostico` (e
  `bethstudio-ponte ponte diagnostico` no WSL): versão, lado, arquivo de
  descoberta e token (só "ok" e a permissão, nunca o valor), qual endereço
  respondeu, o resumo do Studio e, no Linux, os registros locais
  (`~/.claude.json`, `~/.codex`, `~/.grok`, `~/.cursor`). Código 0 tudo bem,
  1 há problema, 3 Studio fechado.
- `events.log`: `PONTE ENVIO-RECUSADO` (motivo, sem texto), `PONTE ATRASO`,
  `PONTE REENTREGA`, `PONTE RECONEXAO` (agente que volta depois de cair),
  sempre só com os 8 primeiros do id e o lado.

## Não reinicia o host

Mexe só no Studio (`bethstudio-web.exe`), no `bethstudio-tool.exe` e no
programa Linux. O host e os terminais não mudam.

## Fora deste trabalho

- Detectar a versão do programa Linux instalado em cada distro sem a distro
  estar ligada (o diagnóstico só olha distros que já rodam).
- `arm64`.
