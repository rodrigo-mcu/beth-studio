# Project history

How BethTerm and Beth Studio got to where they are, from the first snapshot
(2026-06-07) to 2026-10-03. This is a narrative summary of about 100 commits.
For the exact change behind any item, see the numbered patch notes in
[`upstream-wezterm/patches/`](../upstream-wezterm/patches/) (index:
[`PATCHES.md`](../upstream-wezterm/PATCHES.md)). For what ships today, see
[`FEATURES.md`](../FEATURES.md). Patch numbers below are the ones in those files.

The project began as a fork of [WezTerm](https://github.com/wezterm/wezterm)
(MIT, Wez Furlong). Its goal from day one: a Windows terminal that works with
the mouse first, without Lua or keyboard chords. It has since grown into three
parts: a native window, a persistent terminal host, and **Beth Studio**, a
separate UI for the same terminals.

## Timeline

### 2026-06-07 — First snapshot ("WezTerminator", patches 0001–0024)

- Added the `wtinator` crate as the home of all new code, and started the rule
  that every edit to an existing WezTerm file is a numbered, documented patch.
- Replaced keyboard-first menus with native Windows menus: right-click on a
  pane, the `+` button, split pickers (0005–0018). Two bugs shaped the design
  and are still the rule: the popup must be shown from the UI thread after the
  mouse callback returns (0010), and re-entrant paint messages must not borrow
  twice (0011).
- Custom title bar that holds the tabs and the window controls (0020), which
  later fixes made work with a borderless window and the taskbar.
- Everyday behavior: `Alt+Enter` newline, `Ctrl+C`/`Ctrl+V`, paste image,
  VS Code font, cursor colour that follows the theme (0019–0024).

### 2026-06-13 → 06-14 — Every terminal looks the way you want (0025–0055)

- Screenshot menu, tab groups with "move pane to…", saved layout across
  restarts, per-terminal status header, rename dialogs, drag-and-drop for
  tabs and panes, VS-style pane docking (0025–0037).
- Settings companion app (React + WebView2) talking to the GUI over a named
  pipe (0034, 0036).
- Theme downloader (Gogh catalog), theme browser with search and favourites
  (0038, 0046).
- Per-terminal font size, then family, bold and italic, then a per-terminal
  config window, persisted across restarts (0039–0047, 0054). This was the
  hardest area: shape-cache leaks, a config swap per pane, and cursor effects
  that had to be dropped. The working design is recorded in those patch notes.
- Session restore stops hanging on a missing folder (0049, 0055).

### 2026-06-22 — Checkpoint and a dead end (0056–0065)

- Smarter hyperlinks, smart paste for WSL paths, favourites that become
  presets (theme + font), and a tab alert when an agent is waiting
  (0056–0063).
- A pane-tab bar (0065) did not work and was shelved on a separate branch.
  Lesson: model sub-tabs as real tabs grouped by project, not as a custom bar.

### 2026-09-07 — Rebrand to BethTerm (0066–0104)

- Rendering and resize fixes for panes (0067–0076), detachable tabs and named
  windows (0068, 0085), two-step close confirmations (0080–0084).
- Product rename to BethTerm with `bethterm.exe` and `bethterm-gui.exe`
  (0088–0089), a native Win32 installer with embedded compression
  (0091–0094), app icon, bundled theme catalog (0095–0099).
- Repository cleanup for public release.

### 2026-09-10 → 09-16 — Tray and responsiveness (0105–0120)

- Closing a window hides it to the tray (0105–0107); shortcuts reuse the
  running GUI instead of starting another GPU process (0108–0109).
- Default theme for all terminals (0110), a tray launcher and a system panel
  (0111–0112).
- Removed Windows freezes (ConPTY close, session I/O, disk sampling) and made
  typing fluid (0113–0119).

### 2026-09-21 → 09-23 — A persistent host (0121–0160)

- **Terminals moved into `bethterm-host.exe`** (0121). Closing the GUI no
  longer loses terminals; the GUI attaches to the host. Host updates are
  staged and applied on the next start (0122, 0128, 0141–0144).
- Left-rail "Painel" listing live terminals (0124); tray watchdog and
  recovery from Explorer restarts (0126, 0145–0146); restart only the GUI
  (0147); windows come back where they were (0148).
- Hide all windows, per-window icon colour, agent-waiting alerts on icons and
  tray, CPU or GPU drawing (0150–0156).
- Diagnostics: a host life log (0157) and a click log (0158).
- Reverted: 0129. "One host per window" (0159) caused duplicated tabs,
  collapsed splits and lost hosts, and was replaced by a single host with
  automatic recovery (0167).

### 2026-09-25 — The bridge and Beth Studio (0161–0190)

- Restore fixes (shell kept for WSL, sliver panes, saved sizes), a UI stall
  watchdog that kills only the stuck host, a GDI leak fixed, latency meters
  (0161–0170, 0174, 0177).
- `bethterm cli bridge` (0171): a JSON line protocol to list, watch, resize,
  spawn and close terminals. It never starts or stops the host or the GUI.
- **Beth Studio** (Go + React in WebView2) built on that bridge: its own tabs
  and splits, search, drag-and-drop, custom frameless window, links and file
  preview, a database panel, SSH and serial sessions, voice dictation with a
  technical vocabulary (0173, 0186, 0188, 0190).
- A skeleton mobile app (Expo) for remote access; user-defined shells in a
  JSON file (0183).

### 2026-09-26 → 09-27 — Studio grows, native window becomes optional (0191–0192)

- Database window, SFTP window, grid cell editing, terminal list that follows
  the PowerShell prompt after `cd` (0191).
- **The native window can be turned off** while the host, the tray and Studio
  keep running (0192, 0193).
- Redesigned task manager with WSL2 memory and swap, clearer tray labels,
  and the first phone page served through a Linux proxy.

### 2026-09-29 → 10-01 — Studio as the daily interface

- Text editor panel and notes, sidebar grouped by folder, dictation into the
  right terminal, opening progress screen.
- The whole Studio in a browser, and a separate phone web app with its own
  build and themes.
- Folder browser, "new file", paste any file from Explorer and hand the path
  to the agent.
- Database: row insert, delete and duplicate applied in one transaction;
  many bug fixes.

### 2026-10-02 — Detached terminals and a calmer layout

- Database tree lists every database the user can reach, multi-row delete,
  saved queries and a searchable history across connections.
- Notes save themselves; the text panel is movable and resizable.
- **Detached terminals**: a terminal or SSH session can become its own native
  window, go to another monitor, and be dropped back onto the tab bar. Closing
  it never stops the terminal. Design:
  [`superpowers/specs/2026-10-02-terminal-destacado-design.md`](superpowers/specs/2026-10-02-terminal-destacado-design.md).
- Tool buttons moved to the left panel, connection LED beside the title,
  opening screen lists the terminals being assembled, a 28 px tab bar.
- The installer now packages Beth Studio.

### 2026-10-03 — Tray menu, a clean tree, and the Studio takes over the host (0194–0199)

- **Beth Studio now supervises the host** (phase A of the plan to retire the
  native window): it starts `bethterm-host.exe`, restarts it after a crash
  (3 in 10 minutes), has its own tray icon, and hides there when its window
  is closed. Stopping the host still needs a confirmed **Encerrar tudo**.
  Spec: [`superpowers/specs/2026-10-03-studio-supervisor-design.md`](superpowers/specs/2026-10-03-studio-supervisor-design.md).
  Tests use a host id so the real host is never seen.
- **Phase A2: terminals come back after a host crash.** A per-terminal recipe
  (`pane-specs.json`), a restore that recreates terminals in the same tabs and
  folders, and a WSL gate that waits for the distro, runs an optional init command
  once per boot, and waits for the folder (patch 0197: `--cd` and `-d`).
- **Phase B: the native window is gone (0198).** `wezterm-gui` and everything only
  it needed (window system, fonts, toast, the settings app, vendored C libraries,
  ANGLE/Mesa) left the tree. The host and the bridge are what remain of WezTerm,
  plus `wtinator` trimmed to what they use. The installer ships `bethterm-web.exe`;
  `start`/`ssh`/`serial`/`connect` now point to Beth Studio. 611 base files were
  removed (`UPSTREAM_REMOVED.txt`); 27 are still modified.
- **The product is renamed to Beth Studio (0199).** `bethterm` became `bethstudio` in every
  executable, folder, environment variable, host mutex and token header; no migration. The
  Alt key stopped opening the Windows menu over the Studio window.
- Tray menu regrouped: Beth Studio first, everything about the native window
  in one submenu, and clearer exit labels (0196).
- Test fixtures made neutral (no real hosts, addresses or personal paths),
  and an importer for another product's saved connections was removed to
  keep the project free of third-party references.

## Dead ends and reversals worth remembering

| What | Outcome |
| --- | --- |
| Skia overlay for the right-click menu | Replaced by native Windows menus (0009–0010) |
| Pane-tab bar (0065) | Shelved; retry as real tabs grouped by project |
| 0129 | Reverted |
| One host per window (0159) | Reverted by a single host with recovery (0167) |
| Moving native popups to a helper thread | Fixed one crash, broke every menu; they must stay on the UI thread |

## Rules that came out of incidents

- Never stop the host while terminals are live. The host life log
  (`host-life.log`) records every start, stop and who asked.
- Test in isolation with a short temporary `APPDATA`; never install over a
  running host.
- Close views and windows never kill a terminal. Only an explicit, confirmed
  action does.

## 2026-11-01 — Falar, menu de links e limpeza de temporários

Resumo das mudanças desta rodada (todas no `main`; detalhes por commit em `git log`):

- **Falar (voz):** o prompt de correção corta o ruído inventado no fim do áudio
  (`270f1e9`); captação que se recupera sozinha quando o microfone não capta, com
  botão **Reiniciar**; texto longo (mais de 100 palavras ou 1000 caracteres) vai
  por arquivo temporário com instruções de "áudio transcrito"; card de gravação
  compacto e de tamanho fixo, com **Cancelar** no meio embaixo e **Transcrever** à
  direita; texto do nível curto (Sem sinal, Fraco, Bom nível, Quase estourando,
  Estourando) para a janela não mudar de altura.
- **Terminal:** o menu do botão direito sobre uma seleção oferece abrir link,
  abrir no Explorer (pasta), abrir arquivo e mostrar na pasta. Cada clique grava
  uma linha `menu:` em `host-life.log`. `b352533`: o `explorer.exe` deixou de ser
  iniciado com a janela escondida, o que deixava um processo extra vivo a cada
  "Mostrar na pasta" e fazia a pasta não aparecer.
- **Limpeza de temporários:** apaga, por padrão, arquivos `clipboard-`, `file-` e
  `fala-` com mais de 10 dias (configurável em **Configurações > Arquivos
  temporários**).
- **Repositório:** o `main` local e o branch `perf/terminal-render-dell` foram
  unificados no commit `b352533` (tag de backup `backup-branches-20261101-234457`)
  e o `origin/main` foi atualizado. O trabalho passa a ficar no `main`.
- **Regra de trabalho:** commit e push a cada alteração, com mensagem descrevendo
  a correção.
## 2026-11-29 — PC travando por falta de memória, WSL que cai e digitação lenta

O PC travou várias vezes (15:24, 17:01, ~18:20) por falta de memória de
commit (64 GB de RAM + 16 GB de paginação). O arquivo de paginação não
aumenta (pouco espaço no disco do Windows): o que se limita são os
processos dos agentes.

**Causas encontradas**

- Um teste de Go de outro repositório (`chatagentes.test.exe`, Cardea) se
  chamava em laço: centenas de cópias de 50 MB, nenhuma crescendo sozinha,
  então o detector de fuga de memória não via. Corrigido no repositório
  dele; aqui virou o alerta de "muitas cópias do mesmo programa".
- Sobras de agentes (shells, `node` de MCP, Chrome de automação) chegaram a
  676 processos e 95 consoles. (Correção de 2026-12-01: a explicação antiga,
  de que o Windows ficou sem memória para consoles e por isso o host morreu,
  não foi provada. Houve falta de memória de commit naquele dia.)
- Organização das abas regravada sem parar (`15c744c`): a barra de abas
  carimbava `tool` durante o render e o Go descartava o campo; cada resposta
  voltava sem ele e disparava outra gravação (56 POST em 12 s). Veio do
  commit `097457f` (Mac).
- Digitação lenta (`1792c18`, patch 0208): os agentes de outras abas eram
  consultados pela ponte a cada 30 ms só para o "rodando/pronto" da barra
  lateral; a tecla esperava atrás deles. Agora vão em rodízio de 60 ms em
  segundo plano. Eco no teste isolado com 15 agentes: p50 104 → 13 ms,
  máx 495 → 70 ms.
- Restauração depois da queda do WSL: o `init-wsl2` parava no menu de rede
  esperando Enter e o Studio abria os terminais depois de 5 min mesmo assim.
  O comando configurado passou a `init-wsl2 --normal`, e o Studio agora
  pergunta antes de abrir quando o init passa do tempo (`d15d78e`).

**O que entrou**

- Alertas de consumo: CPU, memória de commit a 85%, fuga de memória,
  memória por agente, memória do WSL, muitas cópias do mesmo programa
  (`bff6c14`), com freio automático só para o que cresce e é de agente,
  terminal ou teste temporário (nunca `bethstudio*`).
- Sobras de agente encerradas sozinhas depois de 15 min.
- Memória do WSL nas Configurações (`.wslconfig`, `memory=20GB`) com
  reinício do WSL que reabre os terminais; WSL que cai pergunta se reabre.
- Restauração: marcador de restauração interrompida, sessões com histórico
  acima de 300 MB não são retomadas sozinhas, etapas visuais na faixa.
- Medidor de RAM do WSL (pinguim) na barra lateral (`1400014`); números de
  linha no editor (`59acd40`); PowerShell como administrador com escudo;
  página do Antivírus para exclusões do Defender; celular pela Cloudflare
  com código do autenticador.

**Regras que saíram daqui**

- Quem abre processo de teste, fecha (seção no `~/.claude/CLAUDE.md` do
  Windows e do WSL).
- A conversa principal só orquestra; o trabalho vai para subagentes ou para
  o agente do repositório certo pela ponte.

## 2026-11-30 e 2026-12-01 — host que caiu calado, PC travado, perda das configurações e congelamentos

Pendências e como continuar: `docs/checkpoints/2026-12-01-pendencias.md`.

**Queda do host (30/11, 13:16)**

- Não há prova da causa. Achado e corrigido um defeito real: seguir a cadeia
  de processos pais sem proteção contra ciclo estourava a pilha quando o
  Windows reaproveitava o PID do Studio que abriu o host (`d05a8c4`, patch
  0211; o `hostTree` do Studio tinha o mesmo laço).
- Faltavam logs, e o modo herdado do Studio esconde a falha nativa. Patches
  0212 (`db6703b`) e 0213 (`6e8a0b0`, sem linha de comando no log).

**PC travado (01/12, pouco antes das 08:00; cooler com problema)**

- `web-settings.json` e `pane-specs.json` voltaram só com zeros. O Studio
  gravava sem fsync e sem cópia, começou do zero sem avisar e gravou a lista
  vazia por cima. Corrigido em `ec492be` e `958b364` (este tirou a oferta
  repetida que o primeiro criou). As sessões do WSL não eram oferecidas por
  uma barra a menos no caminho (`ec492be`). Que o travamento zerou os arquivos
  é o mais provável, não provado.
- As configurações de voz e LLM, aparência e atalhos se perderam; o cofre
  `secrets.dat` ficou inteiro. Provedor e modelos foram refeitos pelo log de
  uso; vocabulário, instruções e aparência não têm de onde voltar.
- O Kaspersky pôs `bethstudio-web.exe` em quarentena ao ligar o PC (falso
  positivo, confirmado no banco de detecções dele). Sumiço dos atalhos: causa
  não provada.
- A limpeza não reconhecia as cópias `.running` da ponte do Linux (`6e8a0b0`).

**Congelamentos da digitação (01/12)**

- 12:49 a 12:51: duas paradas da thread principal do host, de 10 a 15 s cada;
  15:04 a 15:06: uma de 150 s. Causa não provada. No primeiro caso, o resto do
  processo seguiu no horário.
- Reproduzidos e corrigidos dois mecanismos: escrita no PTY esperando programa
  que não lê, em colagem grande (`fec6a12`, patch 0215), e enxurrada de saída
  que enfileirava dezenas de milhares de tarefas (`7d19704`, patch 0216). Em
  host isolado: eco em outro pane 2977 → 33 ms (máximo, 3 colagens de 3 MB);
  60 mil linhas 44,5 → 8,3 s.
- Em uso: abrir terminal parou tudo por 38 a 45 s com o PC lento. O código roda
  CreatePseudoConsole e CreateProcess na thread principal. Correção escrita,
  não compilada (patch 0217, ramo `wip/abrir-terminal-e-copias`).
- Logs novos: `freeze.log` (`5f8724b`, patch 0214; `3f171cc`), `events.log` e
  `bethstudio-tool.exe --diagnostico` (`ce861d8`).
- Quatro `wsl.exe` do host passaram a girar (cerca de 2 núcleos cada) perto do
  fim da parada de 150 s. Causa não achada.
- À tarde, criar um processo chegou a levar 18 s no PC inteiro; às 17:43 levou
  41 ms. Não se sabe o que mudou.

**O limite de CPU segurava o host (01/12, 17:47 a 18:12)**

- O teto punha no job o próprio host e a árvore dele. O Windows segura o
  processo inteiro do job quando a cota do período acaba.
- Provado com processos próprios (24 núcleos, laço de 4 threads, teto de 5%):
  atraso máximo de um timer de 10 ms no "host": sem teto 1 ms, dentro do teto
  555 ms, fora do teto com só o laço nele 1 ms (repetido no `go test`: 10, 422 e
  3 ms). `TestHostForaDoTetoNaoAtrasa`.
- No host real, com 60%: atraso da thread principal de 594 ms (repetido) e
  1165 a 1186 ms, e batimento de 60 s, que é de outra thread, em 61 a 66 s. A
  medida é compatível com o teste; a carga daquela hora não foi reproduzida.
- Provado também: o job perde o nome quando a última handle fecha, mesmo com
  processos dentro. Cada Studio que saía com o limite ligado deixava um teto que
  nenhum outro consegue tirar, e o seguinte criava um job dentro dele. Os tetos
  se multiplicam (10% = 2,56 núcleos; 50% dentro de 10% = 0,92; removido o de
  dentro = 2,41). O Studio reiniciou quatro vezes com 60% ligado entre 16:27 e
  16:45; que o host 27728 ficou com tetos presos é a conclusão provável, sem
  leitura direta. Só reiniciar o host os solta.
- Corrigido: host, consoles e programas do Beth Studio fora do teto de CPU e do
  de RAM; job novo (`BethStudioTerminais`) com a handle guardada também no host;
  o job antigo, se ainda tem nome, perde os tetos; nunca `KILL_ON_JOB_CLOSE`.
- O teto **não** explica as paradas longas: em 12:49–12:52, 15:03–15:08,
  15:54–15:57 e 16:14–16:17 o batimento ficou em 60,0 a 60,2 s com a thread
  principal parada por 10 a 150 s. Ali só ela esperava. A de 150 s acabou 19 s
  depois de o limite ser removido; isso sozinho não prova ligação.

**Erros de operação e regras que ficam**

- `bethstudio.exe cli spawn` chamado de dentro de um Claude levou as variáveis
  `CLAUDE*` para o terminal Windows novo: o Claude aberto ali não gravou a
  conversa. Antes de abrir terminal pela CLI, limpe essas variáveis; antes de
  dizer que uma conversa está salva, confira o `.jsonl`.
- Antes de mandar `/exit` a um agente, veja se há tarefas em segundo plano.
- Código não compilado não entra no `main`: fica num ramo `wip/`.
- Compilar no PC de trabalho pesa: prioridade Idle, 2 jobs, hora anotada.

**Noite de 01/12: o ramo `wip/abrir-terminal-e-copias` compilado, provado e no `main`**

- Patch 0217 (abrir terminal fora da thread principal) compilou de primeira. Com
  um gancho de teste (`freeze-test`, só em build de teste) que atrasa cada
  abertura em 10 s, o eco de outro terminal pela ponte ficou em p50 12 ms e
  máximo 18 ms (90 teclas); 5 aberturas de 2 s saíram na ordem, sem duplicar;
  fechar o alvo do split, a janela, a ponte ou o host no meio não deixou
  terminal escondido nem shell sobrando. A 0215 foi refeita com a escrita do
  PTY atrasada (eco de outro terminal máx. 19 ms, conteúdo com o mesmo sha256).
- Achado no teste: a CLI nova estourava a pilha da thread principal em todo
  `cli` (o laço da ponte, maior, ia por valor). Corrigido com `Box::pin`. Uma
  CLI antiga com o host novo funciona, mas a ponte dela ainda espera cada
  abertura: CLI e host vão juntos.
- Patch 0218: `cli spawn`/`split-pane` e um host aberto de dentro do Claude não
  levam mais as marcas de sessão (`CLAUDECODE`, `CLAUDE_CODE_SESSION_ID`, socket
  e token de mensagens...) para o terminal novo; as variáveis de configuração
  ficam. Provado em host isolado também com a CLI antiga (o host limpa). O
  texto de erro de abertura não leva mais o ambiente de quem pediu.
- Terminal aberto pela CLI com o Claude aberto (10 e 33 reais) ficava fora da
  `pane-specs.json`: o tipo vinha do título. Agora vem do programa raiz (filho
  direto do host, com `WEZTERM_PANE`), lido pela varredura de processos de 15 s.
  Funciona com o host que já está aberto (provado contra o host do `.new`); o
  que ainda for desconhecido entra como o shell padrão do lado certo, com a
  sessão do agente para retomar.
- Cópias das configurações: revisadas. O cofre ilegível não é trocado por uma
  cópia se não deu para guardá-lo à parte; nomes `.corrupt-*` não se
  sobrescrevem no mesmo segundo; uma falha passageira da DPAPI é tentada de
  novo; o motivo do erro nos logs passa pelo `redactText`. As rotas seguem
  fechadas para o celular e para o Studio remoto (teste).
- Medição curta, host do `.new` x host novo, isolados: eco sem carga p50 16/17
  ms; com 3 colagens de 3 MB em outro, máx. 57/105 ms; 60 mil linhas 24,6/23,8 s;
  2 x 60 mil 36,4/31,2 s, eco máx. 232/144 ms; memória 18/18 MB; nenhuma parada.
- Teste longo de 10 min (host novo): 3 leitores com o mesmo sha256 (64 MB no
  total), memória 21 → 30 → 21 MB, nenhuma parada da thread principal, 0 erros
  da ponte; eco p50 26 ms, mas máx. 7,6 s e 46 teclas acima de 1 s, com o PC a
  100% (vmmem e um `cl.exe` de fora). A/B logo depois, 3 min cada, alternados:
  host antigo 7 e 8 teclas acima de 1 s (máx. 2,1 e 1,6 s), host novo 10 e 8
  (máx. 3,7 e 2,0 s). Às 14h, com o PC mais calmo, o mesmo teste dava 0.

**Madrugada de 02/12: consulta de processos fora da thread principal (0219)**

- Provado em host isolado (38 terminais, cada um com shell, filho e neto) com um
  gancho de teste que atrasa em 4,5 s o `OpenProcess` de um processo: no código
  de antes, a primeira lista de um terminal nunca listado parou a thread
  principal 4,6 s (`pedido=ListPanes etapa=lista_processos`), o `split-pane`
  sem pasta 9,1 s e o `kill-pane` 9,1 s (`etapa=encerra_arvore`); o eco de
  outro terminal esperou 9,1 s. Com a lista já em cache, o `ListPanes` não
  esperava o processo lento, mas custava 26 ms (38 threads criadas a partir da
  main a cada lista).
- Corrigido (0219): título, pasta e programa vêm só do cache; uma thread única
  lê os processos, cada um com prazo de 500 ms (o lento é pulado com os últimos
  valores e não segura os outros); o `kill_tree` roda em outra thread. Depois:
  listas de 3 ms, `split-pane` 123 ms, `kill-pane` 102 ms, eco máx. 15 ms,
  nenhuma parada da thread principal.
- A parada de 1,2 s do `ListPanes` no host real (build antigo, cache quente)
  não foi reproduzida: ali o caminho síncrono só roda para terminal sem lista.
  As candidatas que sobram para aquele host são a criação de 38 threads por
  lista com o PC lento para criar threads e processos (o mesmo das 4,5 s), ou a
  espera pelo lock do terminal. Sem prova.
- Achado no teste: 50 ou mais cópias novas do mesmo programa abertas por um
  agente acionam o freio de enxurrada do Studio (`proc_storm.go`), que encerrou
  os shells das primeiras rodadas isoladas. O teste usa nomes únicos.

## 2026-12-02 — Reiniciar com pausa combinada

- Pedido do Rodrigo: reiniciar o host (e aplicar o `.new`) sem perder o
  trabalho dos agentes. Desenho em
  `docs/superpowers/specs/2026-12-02-pausa-combinada-design.md`; código em
  `pausa.go`, `pausa_wire.go` e `PausaDialog.tsx`. Bandeja e Configurações >
  Retomar sessões; nada do padrão mudou.
- O Studio fala com os agentes pela ponte como remetente "Beth Studio"
  (`sendFromStudio`); a resposta `ponte_enviar(para="Beth Studio")` vai para a
  pausa. O supervisor e a receita ficam segurados durante o reinício.
- Teste isolado de ponta a ponta (host e Studio com `BETHSTUDIO_HOST_ID=pz1`,
  `--supervise`, 3 agentes falsos que usam o servidor MCP da ponte de
  verdade, um terminal comum): 40 de 40 verificações, nas duas últimas
  rodadas. Pausa e PRONTO em 1 s, cancelar libera os 3, segundo clique 409,
  Studio fechado e reaberto no meio da espera continua com o mesmo prazo,
  sem resposta depois de 1 min, reinício com `.new` aplicado em 1,0 s,
  retomada dos 3 e "continue" entregue aos 3 em cerca de 8 s.
- Achados do teste: (1) um PRONTO atrasado de uma pausa cancelada contava na
  seguinte; agora o pedido leva um número de 4 algarismos e um PRONTO com
  outro número é recusado. (2) Na primeira rodada, o `claude --resume`
  digitado no terminal restaurado achou o Claude real (o PATH do shell
  restaurado não era o do teste) e 3 Claude reais ficaram na tela de boas-vindas
  com a pasta de usuário de teste, por cerca de 4 min, até o fim do teste
  (encerrados pela árvore do host de teste). O teste passou a usar o comando
  de retomar configurável apontando para o agente falso.

## 2026-12-03 — Ponte: caixa de entrada, outros agentes e nome estável

- Pedido do Rodrigo (02/12): a ponte recusava mensagem a quem não estava
  esperando ("ninguém responde por X") e agentes que entram e saem (Grok,
  Cursor, Codex) perdiam tudo. Desenho em
  `docs/superpowers/specs/2026-12-02-ponte-caixa-de-entrada-design.md`;
  código em `ponte_caixa.go`, `ponte_cli.go`, `ponte_tools.go`, `ponte.go`,
  `ponte_mcp.go` e `PonteSection.tsx`.
- Caixa persistente por agente (7 dias, `ponte-caixa.json`), avisos de
  entregue/lida/venceu ao remetente, ausentes na lista, CLI `ponte`, servidor
  MCP com `--ferramenta`, registro por clique para Codex, Grok e Cursor.
- Pesquisa da documentação oficial (02/12, só leitura): Codex lê
  `~/.codex/config.toml` (`[mcp_servers.x]`) e tem hooks com `SessionStart`
  (`~/.codex/hooks.json`, texto da saída entra no contexto, hook novo precisa
  ser marcado como confiável); o Grok CLI oficial (Grok Build, `grok`) lê
  `~/.grok/config.toml` e hooks em `~/.grok/hooks/*.json` (saída do
  SessionStart provavelmente ignorada); a página do Cursor CLI agora diz
  "Cursor is now Grok Build" e as páginas de docs redirecionam para o Grok
  Build, que documenta `~/.cursor/mcp.json` e `~/.cursor/hooks.json`
  (`sessionStart` com `additional_context`). Nada disso foi testado com as
  ferramentas reais.
- Item 3 (a sessão do app aparecia como BETH-STUDIO): além da 0218, a ponte
  agora não funde dois servidores vivos que alegam a mesma sessão com Claudes
  vivos diferentes; o segundo fica com id e nome próprios e o conflito vai ao
  `events.log`. O teste de ponta a ponta achou mais um furo: o segundo
  servidor, antes de terminar de entrar, mandava mensagem com o id herdado,
  em nome do primeiro. Agora o servidor entra na ponte antes da primeira
  ferramenta e o Studio recusa envio de uma sessão do Claude vindo de outro
  processo.
- Achado nos testes: um agente chamado "BETH-STUDIO" era tomado pela busca
  tolerante como o próprio Studio ("Beth Studio"), e as mensagens a ele iam
  para a caixa da pausa combinada. Nome exato de agente agora vale antes.
- Retomar sessões: o comando entra antes na pasta onde a sessão começou
  (registro do hook, ou o `cwd` do `.jsonl`), porque `claude --resume` procura
  a conversa pela pasta do projeto.
- Teste isolado de ponta a ponta (host e Studio isolados, `BETHSTUDIO_HOST_ID=cx7`,
  PATH só com o System32, agentes falsos: um "Claude" pelo MCP, Grok e Cursor
  pelo CLI, Codex pelo MCP com `--ferramenta codex`): 36 de 36 verificações,
  0 processos sobrando. Envio a 3 ausentes guardado e no disco, Studio
  reiniciado no meio com a caixa intacta (o servidor MCP do Claude voltou em
  1,5 s), cada um lê e responde, Claude recebe as 3 respostas e os 3 avisos
  de lida, conflito de identidade, prazo vencido com aviso, logs sem texto.

## 2026-12-03 — Retomada durável e o mesmo limite de histórico na pausa

Dois defeitos vistos no uso real (03/12, 01:46–01:49), com prova no
`events.log` e no `host-life.log`:

- **Retomada interrompida pelo reinício do Studio.** A pausa combinada recriou
  39 terminais e começou a retomar 26 sessões em lotes; às 01:47:38 o Studio
  foi reiniciado pela bandeja depois de 21. O novo Studio registrou
  `PAUSA continua etapa=retomando` mas não retomou mais nenhuma: a fila só
  existia na memória do Studio antigo (13 sessões ficaram de fora e foram
  retomadas à mão). Agora a fila e a faixa ficam em `retomadas.json`
  (gravação durável com `.bak`), com o mapa terminal antigo → novo; cada item
  passa por "digitando" antes do comando ir ao terminal; o Studio reaberto
  continua no mesmo host, não digita de novo o que estava sendo digitado (vai
  para a faixa como "incerta"), não retoma sessão já aberta em outro terminal
  e não digita em terminal que já tem agente (registro do hook e leitura dos
  processos feita depois). A pausa recebe o resultado de cada um.
- **Sessão de 1,4 GB retomada.** A receita da pausa tinha, no #33 (Windows,
  `C:\mcu\repo\mobi`), a sessão `b80dea7c` (o hook gravou um SessionStart dela
  nesse terminal às 01:12:34; a `3e2eaec9` era a de antes, sem `.jsonl`, e só
  aparece em receitas anteriores). A pausa marcou corretamente "grande" e a
  deixou na faixa, mas a oferta ia sem o tamanho e às 01:47:22 o **Retomar
  todas** da faixa digitou as 4 ofertas dela (2 gigantes, 2 encerradas) em
  0,9 s. Agora restauração e pausa usam a mesma classificação
  (`classifyOffers`: sem conversa, grande, encerrada), a faixa mostra o motivo,
  **Retomar todas** não leva as grandes nem as sem conversa (a grande só pelo
  botão dela, com `force`) e o servidor confere isso também.
- Achado junto: o `SessionEnd` dos Claudes do host que acabava de sair chegava
  depois de o host novo gravar o `host.pid` e marcava o terminal de mesmo
  número do host novo com uma sessão que nunca rodou nele (o #33 WSL novo
  ficou com a `b80dea7c` encerrada na receita). Agora o hook fecha o registro
  do host antigo e não troca uma sessão aberta por uma encerrada.
- Studio sem janela (`--no-window --supervise`, só nos testes) não põe ícone
  na bandeja.
- Teste isolado (host e Studio isolados, `BETHSTUDIO_HOST_ID=rq6`, PATH só com
  o System32, comando de retomar `echo RETOMAR {id}`, nenhum claude): 12
  terminais (9 a retomar, 1 de 400 MB, 1 sem conversa, 1 encerrado), Studio
  morto depois da 3ª retomada, o novo continuou: cada sessão digitada uma vez,
  a que estava sendo digitada ficou "incerta" e não foi repetida, a gigante e
  a sem conversa nunca foram digitadas, a faixa voltou com os motivos, 0
  processos sobrando.

## 2026-12-03 — Registro da ponte no WSL estragado pelo shell do wsl.exe

- Sintoma (madrugada de 03/12): nenhum agente do WSL aparecia na ponte. O
  `~/.claude.json` do WSL tinha o servidor `beth-ponte` como `sh -c 'src=;
  shift ... exec "" ""'` e o log do MCP dizia `exec: : Permission denied` /
  `CONNECTION_CLOSED`. O Rodrigo consertou o ambiente à mão (registro simples
  com o `.exe` e `WSLENV`, cópia `~/.claude.json.antes-ponte-*`).
- Causa, provada no Debian desta máquina: o Studio rodava o `claude mcp add`
  por `wsl.exe -d <distro> -- bash -lic <script>`. Sem `--exec`, o `wsl.exe`
  passa a linha de comando pelo shell de login, e o Go põe o script entre
  aspas duplas (tem espaço). O shell de fora expandiu `$1`, `$HOME`,
  `$(sha256sum ...)` e `"$@"` antes do bash de dentro: o mesmo `printf` pelos
  dois caminhos deu, sem `--exec`, exatamente o texto estragado (`src=; shift`,
  `d=; [ -n "" ] || d=/home/rodrigo/.cache`, `exec "" ""`) e, com `--exec`, o
  texto intacto. Não foi o Claude Code (ele só expande `${...}`, que o
  lançador já evitava). Registro feito à mão no terminal funcionava.
- Correção: (1) todo `wsl.exe` da ponte vai com `--exec`; (2) o registro não
  tem nenhum `$`: o lançador virou o arquivo
  `%APPDATA%\bethstudio\bethstudio-ponte-launch.sh` (gravado pelo Studio ao
  ligar a ponte e ao registrar, com LF) e o registro é `sh <lançador>
  <servidor> ponte-mcp --lado wsl`; (3) `ponte_registro.go` lê o
  `~/.claude.json` de cada lado e acusa registro estragado no Verificar e ao
  abrir o Studio, com "Registrar de novo" por clique (cópia
  `.claude.json.antes-ponte-<data>` antes). Os registros de Codex, Grok e
  Cursor foram conferidos: não têm `$`.
- Testes: comando gerado sem `$`; o script do reparo rodado num sh de verdade
  com `claude` falso, inclusive passando por um shell de fora entre aspas
  duplas (o caminho antigo) sem mudar o registro; detecção com o texto real;
  e, no WSL real (`BETHSTUDIO_TEST_WSL_DISTRO=Debian`), registro pelo
  `wsl.exe --exec` com HOME temporário e `claude` falso, e o registro gravado
  rodando o servidor pelo lançador. Nem o `claude` nem o `~/.claude.json`
  reais foram tocados.

## 2026-12-03 — Conversa grande e Nova sessão com handoff

- Medido no MOBI-WIN: o `.jsonl` da conversa tinha 1,4 GB com 54
  compactações. O `/compact` do Claude Code resume o contexto, mas o arquivo
  da sessão continua crescendo, e cada `claude --resume` lê o arquivo
  inteiro. O indicador do terminal só olhava RAM (1 GB) e CPU ocioso.
- `session_handoff.go`: o tamanho do `.jsonl` da sessão conhecida (stat a
  cada 30 s, Windows e `\\wsl.localhost`) e a contagem de
  `"subtype":"compact_boundary"` em fundo, só acima do limite, um arquivo por
  vez, depois só o que cresceu. Limite em Configurações > Retomar sessões
  (padrão 200 MB). "Nova sessão com handoff" (aviso e menu do terminal):
  pede o HANDOFF, espera `● PRONTO` na tela (o próprio pedido termina em
  "responda PRONTO." e pode quebrar a linha antes da palavra, por isso só
  vale a linha de resposta), digita `/clear` e a primeira mensagem.
- Dois limites de propósito, não unificados na junção com o main: o aviso
  (200 MB, ajustável, `big_session_mb`) e o de não retomar sozinho (300 MB,
  fixo, `resumeBigHistory`: retomada automática, pausa e "Retomar todas"). A
  seção "4. Conversa grande" mostra os dois (`resume_big_mb` vem de
  `GET /api/agent-resume`); o comportamento de retomada não mudou.
- Teste isolado (host e Studio com `BETHSTUDIO_HOST_ID=hf1`, `--supervise`,
  USERPROFILE de teste, um `claude.exe` FALSO que registra a sessão como o
  Claude no Windows e responde `● PRONTO`, um `.jsonl` falso de 210 MB com 54
  compactações e a palavra dentro de mensagens): 14 de 14 verificações, 0
  processos sobrando. Achado: o PATH do shell do terminal não herda o do
  teste; o roteiro digita o caminho completo do agente falso.

## 2026-12-06 — Ponte: Muse Code e OpenCode

- Pedido do Rodrigo: a ponte funcionar com o Muse Code (Meta) e, no mesmo
  trabalho, com o OpenCode. A seção "Muse Code e OpenCode" de
  `docs/superpowers/specs/2026-12-02-ponte-caixa-de-entrada-design.md` registra
  o que a documentação e o Muse 1.4.25 desta máquina aceitam. Código em
  `ponte_agents_cfg.go`, `ponte_tools.go`, `ponte_cli.go`, `ponte_mcp.go`,
  `ponte_diag.go`, `panekind.go` e `agent_ident.go`.
- Muse: um arquivo, `%USERPROFILE%\.config\muse\settings.json`
  (`schema_version` 1; no Windows, `XDG_CONFIG_HOME` se estiver definida).
  MCP opcional, JSON por linha. `SessionStart` roda `ponte inicio`;
  `UserPromptSubmit` roda o mesmo com `--so-se-houver`. Entrada feita à mão
  cujo comando é o nosso programa é atualizada; outra entrada `beth-ponte`
  não é tocada.
- OpenCode: `~/.config/opencode/opencode.jsonc` (ou `.json` se só ele
  existir), formato `mcp.servers` (`type: local`, comando em lista, timeout
  20 s para subir e 600 s para executar, sem `disabled`). Entrada antiga em
  `mcp.beth-ponte` é atualizada no lugar. O aviso de sessão é o plugin
  `plugins/beth-ponte.js`, descoberto sozinho: `session.created` guarda o
  texto e `chat.message` entrega na mensagem seguinte.
- No Windows uma sessão parada do Muse ou do OpenCode não acorda no meio do
  turno; a mensagem espera até 7 dias e o próximo prompt avisa. Duas sessões
  do Muse na mesma pasta compartilham a identidade (não se usa
  `MUSE_SESSION_ID` como nome). As ferramentas que só leem declaram
  `readOnlyHint`. O chip do terminal reconhece `muse`, `muse.exe` e
  `muse-bin-…`; `claude-muse` continua Claude.

## 2026-12-07 — Ponte: nome da sessão em qualquer agente

- Pedido do Rodrigo, vindo da sessão Muse no WSL: o nome na ponte era
  `muse-<pasta>` e cada sessão encerrada ainda reservava o nome, então a
  seguinte virava `muse-mobi-server 2 2 2`. Agora só quem está na ponte
  reserva o nome. Dois ligados com o mesmo nome ficam "N" e "N 2". Quem já
  saiu não empurra sufixo.
- O nome da sessão vale para qualquer ferramenta: `--nome`,
  `BETHSTUDIO_PONTE_NOME` ou a primeira linha de
  `BETHSTUDIO_PONTE_NOME_ARQUIVO` (o servidor MCP relê o arquivo). Renomear
  a sessão atualiza a ponte com `ponte_renomear`, `ponte renomear <nome>`
  ou reescrevendo o arquivo. O nome anterior fica como apelido e a caixa
  continua do mesmo agente.
- O Muse troca o nome da sessão depois de aberto (começa automático, por
  exemplo `aqua-carina`, e a pessoa muda). O Studio lê o nome atual em
  `session-index.db` (`logged_session_name`) quando o último rename gravado
  tem origem `user`, pelo `MUSE_SESSION_ID` do processo, e atualiza a ponte
  em cerca de 20 segundos. O nome automático do início não substitui o da
  pasta. O processo da ponte que já estava aberto não precisa reiniciar.
  `MUSE_SESSION_ID` continua só identificando a ferramenta, não o nome mostrado.

## 2026-12-10 — Preferências da página não somem ao reabrir o Studio

- Defeito: o Studio abria a interface em `127.0.0.1:<porta aleatória>` e o
  localStorage do WebView2 é separado por origem, porta incluída. A cada
  reinício a página começava vazia (no PC do Rodrigo havia chaves sob três
  portas; o "Medidor de limites" sumiu).
- Porta lembrada (`bethstudio-web/ui_origin.go`): o Studio grava a porta em
  `<pasta de dados>\ui-port` e tenta a mesma ao abrir (até ~1,6 s, para o
  "Reiniciar Beth Studio"); ocupada, usa outra, grava e anota `PORTA` no
  events.log. Banco e Gerenciador de tarefas usam `ui-port-db` e
  `ui-port-tasks`; editor e SFTP (várias janelas ao mesmo tempo) usam
  `ui-port-editor` e `ui-port-sftp`, e a segunda janela não troca a lembrada.
  A janela destacada do terminal já abre na origem do Studio. `--port` manda;
  `--no-window` (testes) continua aleatória e não grava nada.
- Cópia das preferências (`/api/ui-prefs`, `frontend/src/lib/uiPrefsSync.ts`):
  a página guarda as chaves dela em `<pasta de dados>\ui-prefs\<janela>.json`
  a cada 15 s quando mudam e ao esconder a janela; numa origem que nunca
  recuperou, busca a cópia antes de abrir e preenche só o que falta. Ficam de
  fora rascunhos do chat, o rascunho da pasta, texto ditado, histórico de falas
  e a caixa de avisos. Sem a cópia (falha de rede) a página não grava, e o
  servidor não troca uma cópia boa por uma vazia. O Studio remoto e o celular
  não usam a rota.

## 2026-12-09 e 2026-12-10 — Avisos de agente e hibernação (opcionais)

- Tudo desligado por padrão; detalhes em `FEATURES.md`. Avisos de agente
  (Configurações > Aparência geral > Avisos de agente): agente parado por
  limite de uso (`cf7e2d3`), caixa de não lidos na barra de abas (`5fc8a67`,
  rota `POST /api/chat/last`) e continuar sozinho quando o limite renova
  (`7964735`, texto padrão "continue", margem padrão 2 min).
- Hibernar agentes parados (`eaf368b`, desenho em
  `docs/superpowers/specs/2026-12-09-hibernar-agentes-design.md`): um Claude
  Code parado há N minutos (padrão 30), sem ninguém olhando, sai com `/exit` e
  volta com `claude --resume` quando o terminal aparece ou chega mensagem.
- Ligada no PC do Rodrigo, nada hibernava, e o `events.log` não dizia por quê.
  Em sequência: a linha `HIBERNA resumo` e "Por que não hibernaram"
  (`69f64c1`); o resumo mostrou 28 terminais sem tela confirmada, porque a
  janela só observa 16 terminais e o critério rodava sobre o texto ainda com
  cores (`eacaee4`: o Studio passa a ler a tela dos outros e tira os escapes);
  depois, 24 a 26 de 37 terminais com "tela mostra ocupado", por três falsos
  positivos do Claude Code atual: nome da sessão na borda da caixa, sugestão
  esmaecida no campo vazio e o rodapé `← N agents` (`758804b`).
- O que aprendemos: com uma regra que só age quando tudo confere, o primeiro
  entregável é o motivo de não agir. Sem o resumo, as três causas não
  apareceriam.
- "Todos os terminais" ganhou os selos "Na tela" e "Em aba" (`7adeea8`,
  `6e3a8f5`, `e9b8172`).

## 2026-12-10 — Celular: app conectado por QR code e página simplificada

- Antes, o app iOS/Android pedia domínio e senha digitados. `f1d3e18`:
  Configurações → Celular ganha o QR `bethstudio://pair?domain=&token=`, com o
  mesmo token de uso único e 5 minutos do link de pareamento que já existia
  (nunca a senha). `/api/phone/devices/pairing` aceita `{"app":true}`; a rota
  pública `/api/phone/resume` troca, dentro do WebView, a sessão guardada pelo
  app pelo cookie HttpOnly (só confere sessão que já vale; erro conta nas
  travas do login). O aparelho aparece como "iPhone — app Beth Studio".
- `60338a5` (app 0.2.6): a primeira tela do app tem "Escanear QR code do Beth
  Studio" (expo-camera, permissão pedida só ao tocar). `parsePairLink` aceita
  o QR do app e o link do navegador `https://<domínio>/#pair=` e recusa
  qualquer outro QR com explicação. O cofre guarda o domínio e a sessão do
  aparelho no lugar da senha; sem senha, um 401 pede um novo QR.
- Pedido do Rodrigo: "tem que simplificar a vida para os humanos".
  `a15d954`: a página Celular começa pelo quadro "Conectar celular", com o QR
  já aberto (gerado uma vez por abertura; ao vencer, espera "Gerar outro", sem
  laço), a linha de status curta e "Aparelhos conectados" logo abaixo.
  Cloudflare, servidor próprio, instalador do VPS, autenticador, atalhos e
  Studio remoto ficam em "Configuração do acesso", recolhido. Um QR só,
  `https://<domínio>/#pair=<token>`: o scanner do app lê desde a 0.2.6 e a
  câmera do iPhone abre no Safari. O QR `bethstudio://pair` ficou em "Mais
  opções". No mesmo espírito, `d920487` levou "Atualizar a lista" do cabeçalho
  do celular para o ⋮ (a lista já se atualiza sozinha).
- O que aprendemos: o mesmo link serve ao app e ao navegador, então um QR
  basta, e o que é configuração do acesso pode ficar recolhido.

## 2026-12-10 — App iOS no TestFlight

- O app (`bethstudio-mobile`) passou a ser gerado no Mac da MCU com
  `bethstudio-mobile/scripts/ios-testflight.sh --upload` e enviado ao
  TestFlight, grupo interno MCU. Builds do dia, em ordem: 29948227 → 29948405
  → 29948949 → 29948999 (o número padrão do script é a hora em minutos Unix);
  a versão chegou a 0.2.7. Chaves e certificado ficam fora do repositório,
  pela regra de assinatura do `AGENTS.md`.
- O que mudou entre os builds, tudo vindo do uso no aparelho:
  - QR code na primeira tela (`60338a5`, 0.2.6).
  - Uma tarja só (`9e675e9`, 0.2.7): havia a barra nativa e, logo abaixo, o
    cabeçalho da página. Com a página nova a barra nativa some; o menu do app
    ("Áudios e textos", "Trocar servidor ou senha") vai para o ⋮ da página.
    A barra volta enquanto grava, na tela de erro, nas telas sem ⋮ e com
    página antiga. `9860022`: no Android o script do app pode chegar depois
    do React montar, e o ⋮ reconfere o app a cada fila recebida.
  - Um microfone só (`48de658`): o app tinha o seu na barra de cima e a
    página o dela, junto ao campo. Agora o botão de baixo grava pelo app.
  - Texto do chat em balões até 250% (`48de658`): o A−/A+ não mexia nos
    balões (fonte fixa de 15,5 px); agora vai de 80% a 250%.
- `ios-testflight.sh` agora falha se o upload falhar: o `altool` pode sair com
  0 depois de um envio que falhou (só imprime o erro). O envio só conta com
  saída 0 **e** a linha "UPLOAD SUCCEEDED".
- O que aprendemos: no aparelho apareceram coisas que os testes não mostravam
  (duas tarjas, dois microfones, texto pequeno demais). Página e app evoluem
  separados, então cada mudança precisa funcionar com a outra parte antiga
  (tabela de compatibilidade em `bethstudio-mobile/docs/ARQUITETURA.md`).

## 2026-12-10 — Pré-visualização de imagem voltou a falhar

- Defeito: o painel de pré-visualização mostrava "Não foi possível mostrar a
  imagem" para um arquivo que existia (ex. um `.png` em `Downloads`).
- Causa: desde `e57d946e` (Studio no Mac, 2026-11-25) o `/` é servido como
  asset antes de olhar o token, e o cookie do token deixou de ser gravado. O
  `<img src="/api/local-file?...">` (e o link de baixar e as imagens do
  Markdown) não manda o header do token e levava 401. O `/ws` escreve o 101 à
  mão depois do Hijack e jogava fora o `Set-Cookie`.
- Correção: `e004f07` — o index aberto com `?t=` válido grava de novo o
  cookie (HttpOnly, SameSite=Strict, por porta) e manda
  `Referrer-Policy: no-referrer`; sem token ou com token errado, nada de
  cookie. `d3646f9` — o painel busca a imagem com `conn.getBlob` (header do
  token) e mostra por `URL.createObjectURL`, sem depender do cookie; o upgrade
  do WebSocket repassa o `Set-Cookie` (recusado se tiver quebra de linha).
  Teste: `TestIndexTokenSetsCookieForImages`.
- O que aprendemos: uma mudança na ordem das rotas para outro sistema
  operacional quebrou, em silêncio, um efeito colateral (o cookie) de que
  outra tela dependia. O teste novo prende esse efeito.

## 2026-12-10 — Sugestão do Claude no celular

- Pedido do Rodrigo: ver no celular a sugestão de próximo prompt que o Claude
  Code mostra esmaecida na caixa de entrada (ou o texto já digitado nela no PC)
  e enviar dali. `44a6812`.
- `claude_input.go` lê a caixa na tela que a ponte já manda ao celular que olha
  o terminal, com o mesmo leitor da hibernação: sem o esmaecido sobra texto =
  rascunho; só com ele aparece texto = sugestão; `Try "…"` não conta. Só
  terminais com o processo do Claude, só para clientes do celular, e o evento
  `{"ev":"claude_input"}` só vai quando muda. Nenhuma leitura de tela a mais.
- No celular: "Sugestão: …" ou "Na caixa do PC: …" acima do campo, com Enviar
  e Editar. Para enviar um rascunho editado, o Studio apaga antes a caixa do PC
  (Ctrl+E Ctrl+U, Delete e Backspace por linha, nunca Esc nem Ctrl+C, para não
  interromper um turno) e espera o PC mostrar vazia. Ligado por padrão; opção
  no menu Texto e tema.
- O leitor da caixa escrito para a hibernação (`758804b`) serviu aqui sem
  mudança: as telas reais viraram fixtures
  (`testdata/claude_input_screens.json`), com o texto pessoal trocado.

## 2026-12-10 — Trabalho não commitado de 08/12 integrado

- Uma sessão parada em 2026-12-08 15:07 deixou trabalho não commitado na
  árvore principal. Antes de mexer, foi guardado no branch
  `backup/arvore-principal-2026-12-08` (commit `08cb27b5`, também no GitHub e
  no Gitea).
- Foi integrado em commits separados, cada um com seus testes: nome da sessão
  na ponte em qualquer agente e rename do Muse (`1974879`), estado do agente
  pelo gancho (`57f676d`), servidores MCP para todos os agentes (`b40a38d`) e
  a segunda metade da correção da pré-visualização de imagem (`d3646f9`).
- O remote `gitea` (git.mcu.com.br) estava parado desde 2026-11-02 (`eb1f8fa`)
  e voltou a receber o `main` a cada push.
- O que aprendemos: trabalho que fica só na árvore de trabalho some com a
  sessão; o backup em branch antes de integrar permite comparar e desfazer.
  O push passa a ir aos dois remotes.

## 2026-12-10 — Ideias de Conductor, T3 Code, Herdr e Maestri

- Da comparação com Conductor, T3 Code, Herdr e Maestri saiu uma lista de
  ideias; o Rodrigo aprovou itens dela. Regra de design: tudo opcional e **desligado por
  padrão**; com a opção desligada nada muda na tela. Cada item tem desenho em
  `docs/superpowers/specs/2026-12-10-*`.
- Papéis de agentes e nota de progresso (`bb61395`, inspirado em Maestri e
  Conductor): biblioteca de papéis (Revisor, Testador, Implementador,
  Documentador, editáveis) e instruções por repositório, guardadas no PC.
  Abrir Claude ou Codex pelo Studio grava o texto em
  `<dados>/papeis/i-<hash>.md` e o comando ganha só o caminho
  (`--append-system-prompt-file` no Claude, `-c developer_instructions` no
  Codex). A nota de progresso fica em `.beth/notas.md`, posto no
  `.git/info/exclude`, com o botão Nota no cabeçalho. Rotas
  `/api/papeis/*`.
- Tarefas isoladas (`e40c8c1`, itens 1, 2 e 7, de Conductor, T3 Code e Herdr):
  `git worktree add` em `<repo>/.beth-worktrees/<slug>` na branch
  `beth/<slug>`, cópia só de arquivos que o git ignora, script de preparação e
  terminal com o agente; tarefa a partir de issue do GitHub/Gitea; commit,
  push (nunca `--force`) e PR com um botão, recusando arquivos com cara de
  segredo. Repositórios em `tasks.json` (0600), editáveis só no PC. Rotas
  `/api/tasks/*`.
- Ponte que abre e comanda agentes e "Pedir revisão" (`1b316f2`, itens 3 e 5,
  de Herdr, Maestri e Conductor): `ponte_abrir_agente`, `ponte_ler_tela`,
  `ponte_escrever_agente`, `ponte_esperar_estado` e `ponte_fechar_agente` (e o
  CLI `ponte abrir|tela|escrever|esperar-estado|fechar`). Limites: só os
  agentes que o chamador abriu (salvo opção), fechar só os próprios, no máximo
  4 por chamador, um nível de profundidade, cada ação no `events.log` sem o
  texto. O terminal é aberto pelo host, então não herda o ambiente do Claude
  que pediu (o problema de `cli spawn` com `CLAUDE_CODE_CHILD_SESSION`).
  "Pedir revisão" e "Ajudar a resolver conflitos" no painel Mudanças. Rotas
  `/api/ponte/cmd` e `/api/ponte/revisao`.
- Hibernação com papel (`de7b2a6`): a hibernação recusava qualquer opção
  desconhecida, então um Claude aberto com papel nunca hibernava. Agora aceita
  `--append-system-prompt-file` quando o arquivo está na pasta `papeis` do
  Studio, tem o nome `i-<16 hex>.md`, não tem caractere de shell e existe.
- O que aprendemos: um recurso novo que muda a linha de comando do agente
  precisa passar pelas outras partes que leem essa linha (hibernação,
  retomada). Como a hibernação falha fechada, o efeito foi só não hibernar.

## 2026-12-24 — Celular: botões mortos, "erro 502" na voz e CI vermelho

- **Botões das perguntas sem resposta no iPhone.** Causa mais provável (não
  provada: o toque não era registrado): o cartão travava os botões à espera do
  PC, a conexão caía sem aviso e eles ficavam mortos. Agora voltam na queda da
  conexão ou em 8 s (`MENU_REPLY_MS`, `MenuCard.tsx`). Na múltipla escolha, o
  botão **Next** vem em negrito e era lido como título de grupo
  (`claude_menu.go`).
- **"HTTP 502" ao ouvir com um serviço de voz.** A Cloudflare trocava o 502 do
  PC pela página dela, e o motivo sumia (Mistral e Fish Audio: falta de saldo ou
  plano pago). A recusa do serviço passou a responder 422. Regra: erro que o
  celular precisa mostrar não usa 502.
- **ElevenLabs:** o erro visto no mesmo dia ficou sem causa conhecida. Hipótese,
  não confirmada: chave sem Text to Speech ou leitura de Voices. Falhas da lista
  de vozes passaram a ir ao log (`voz: lista de vozes de ... falhou`).
- **CI dos testes Go vermelho duas vezes seguidas**, tratado no início como
  falha intermitente. Era defeito antigo: a leitura do atalho usava COM sem
  prender a goroutine à thread ("CoInitialize não foi chamado", "Função
  incorreta"). Corrigido com `comInit` (`app_identity_windows.go`, teste
  `TestShortcutAppIDKeepsThread`). O CI agora mostra o nome do teste que falha
  como anotação, legível sem entrar no GitHub.
- Para reproduzir o CI num clone limpo, copie antes a interface compilada, como
  o CI faz; sem ela aparecem falhas que não são do código.

## 2026-12-27 — Consumo das contas em Provedores de IA e versão 0.5.0

- O consumo das contas nasceu espalhado: um interruptor em Aparência, uma página
  Contas de IA e as chaves em Provedores de IA. Ao entrar o OpenCode Go, o
  Rodrigo pediu um lugar só. Agora tudo começa em **Provedores de IA >
  Assinaturas e consumo** (`90765fc`, `a8187c4`).
- OpenCode Go tem API oficial de uso, com a mesma chave do plano. Uma chave
  vencida responde 401 `api_key_expired`: entrar de novo com ela não renova, é
  preciso criar outra no console.
- Página aberta com a janela escondida não lia as contas por até 5 minutos.
  Agora lê ao abrir e quando a janela volta a aparecer.
- A 0.5.0 reúne o trabalho desde a 0.4.1, com o host novo (patches 0206 a 0221).

## 2026-12-29 — Claude Studio completo e versão 0.6.0

- Claude Studio (`caa8f85` a `88062ff`): o provedor de API é trocado no
  `settings.json` de um perfil próprio (`~/.claude-silk` ou `~/.claude-studio`),
  que o Claude relê sozinho. O `~/.claude` nunca é gravado.
- O uso por provedor é contado nas conversas gravadas no perfil, não no
  provedor: funciona com todos e nada sai do computador.
- **Permissões** e **Claude sem mouse** entraram porque o perfil do Windows
  não tinha o que o atalho `claude-sem-mouse` do Rodrigo passa por fora. Ficam
  no arquivo do perfil, por lado; o Claude só os lê ao abrir.
- Compute Cheap entrou na lista pronta. O saldo dele vem em nanocréditos
  (1.000.000.000 = US$ 1). Não foi testado com uma chave real.
- A 0.5.0 ficou como rascunho no GitHub (o commit da tag não tinha
  `[publicar]`), enquanto o site já a anunciava. A 0.6.0 é a primeira pública
  desde a 0.4.1 e leva junto o host da 0.5.0.

## 2026-12-29 — 0.6.0 sem o `.dmg` e sem notas; 0.6.1

- **Sem o `.dmg`:** o Studio não compilava no macOS e o erro só apareceria no
  release, que publica mesmo com o job do Mac falho. O CI ganhou o job
  "Studio no macOS (compila)" (`go build` e `go vet`).
- **Notas vazias (0.4.0 a 0.6.0):** defeito do `release.ps1`. Agora ele lê
  primeiro o bloco da versão no `CHANGELOG.md` (o `[Unreleased]`, que vem antes,
  costuma estar vazio) e para se não houver notas.
- `TestAgentHookRecordsPaneSession` falha num PC de desenvolvimento na suíte Go
  completa em um processo só ("gravou sem WEZTERM_PANE"), também sem mudanças
  locais; passa isolado sem `WEZTERM_PANE` e no CI. Causa não investigada.

## 2026-12-29 — Grupos de agentes, Beth Studio Router e versão 0.7.0

- **Grupos de agentes** e **mapa do grupo** (`c5f16de` a `680a1c4`): reabrir juntos os agentes que
  trabalham juntos; a ponte fechada no grupo separa assuntos, não é barreira de segurança.
- **Chat do Codex e do OpenCode** (`01be5e3`): a conversa vem de prova do processo, nunca do
  arquivo mais novo da pasta.
- **Beth Studio Router** (`f84d5bd`, `8d7dea7`, `1d47f93`): nasceu porque cada provedor recusa uma
  coisa diferente e a falta de crédito parava a conversa. O Claude Studio passou a ter abas.
- **Compute Cheap sem raciocínio** (`71ac5ef`, `5e3e940`, `7b61446`): o servidor ignora a forma como
  o Claude Code pede. Não está provado que os laços de agentes acabaram; por isso há a pausa por
  repetição.
- **Configurações em janela separada** (`47b8130`), só no Windows.
- O host não mudou desde a 0.6.1.

## 2026-12-30 — Modelos por nome no Router, API da OpenAI e versão 0.8.0

- **Modelos por nome** (`5c509a4`): decisão do Rodrigo de que nome igual em vários provedores é um
  modelo só, com fila; nome diferente é outro modelo. O Router não monta fila com modelos diferentes.
- **API da OpenAI** (`f413c2c`), **NanoGPT** (`6ec9550`) e **SubQ** (`40c2b05`): experimentais, sem
  teste com chave real.
- **Mapa do grupo**: adicionar e abrir agentes (`0e1985a`, `2c13b6e`); o caminho do WSL não teve
  teste real.
- **Estilo Limpo** do chat (`3208f23`), opcional; o padrão continua Balões.
- Um `claude -p` rodado no terminal de um agente tomava o lugar da conversa dele; corrigido.
- `apiLevel` 5: não dá para instalar só a interface sobre a 0.7.0. O host não mudou desde a 0.7.0.
