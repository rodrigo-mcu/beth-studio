# Beth Studio

Beth Studio é a interface (Go + React, WebView2) para os terminais do
Beth Studio: organização, aparência e funções próprias. Desde a Fase B é a
única interface (a janela nativa do WezTerm foi removida; ver
`docs/HISTORY.md`).

Abre pelo atalho do instalador, por `run-bethstudio.cmd` ou diretamente:

```powershell
.\bethstudio-web.exe
```

## Como funciona

```
navegador (WebView2)  <-- WebSocket -->  bethstudio-web.exe (Go)  <-- stdin/stdout JSON -->  bethstudio.exe cli bridge  <-- mux -->  bethstudio-host.exe
```

- **`bethstudio-web.exe`** é um processo Go (`windowsgui`, sem console)
  que serve a página React embutida (`//go:embed`) em
  `http://127.0.0.1:<porta aleatória>`, dentro de uma janela WebView2
  própria (`webhost_windows.go`, via `pkg/edge`), e faz a ponte entre o
  navegador e o `bethstudio cli bridge`.
- **`bethstudio cli bridge`** (upstream-wezterm, patch 0171 em diante) é
  um cliente do mux do Beth Studio que fala JSON-lines por stdin/stdout:
  lista painéis, observa telas, envia teclas/colagens, cria, redimensiona,
  separa e encerra terminais — sempre conectado direto ao **host**, nunca
  ao Studio (o bridge pode ser reiniciado sem afetar os terminais). Protocolo completo em
  `upstream-wezterm/patches/0171-cli-bridge.md` e nas patches seguintes
  (0172–0182).
- Todas as chamadas de rede saem do **Go**; o navegador nunca fala
  direto com o bridge nem com provedores externos.

## Segurança

- Escuta só em `127.0.0.1`, porta aleatória por execução.
- Token aleatório por execução, exigido em toda requisição HTTP/WS
  (cookie HttpOnly + SameSite=Strict, nunca em URL/log). Checagem de
  `Origin` e de `Host` (anti DNS-rebinding).
- `--read-only` recusa `send`/`paste`/`kill`/`resize`/`spawn`/`separate`
  e as chamadas pagas de voz.
- Chaves de provedores de IA ficam cifradas com DPAPI do Windows
  (`%APPDATA%\bethstudio\secrets.dat`), fora do `web-settings.json`; a
  API só devolve uma máscara (`••••1234`), nunca a chave.
- Sobe e vigia o `bethstudio-host.exe` (supervisor.go, hostctl_windows.go):
  se não existe, inicia; se cai, reinicia no máximo 3 vezes em 10 minutos e
  depois mostra "Host indisponível" com **Tentar de novo**. Nunca encerra o
  host por conta própria: só **Encerrar tudo** na bandeja, depois de uma
  confirmação que diz quantos terminais serão fechados.
- Depois de uma queda, o Studio recria os terminais (supervisor + restore.go): a receita de cada
  terminal fica em `%APPDATA%\bethstudio\pane-specs.json`; só restaura quando o host é **outro processo**,
  está vazio e a receita tem menos de 7 dias. Terminais WSL esperam a distro, o comando de
  inicialização opcional de `wsl-distros.json` (uma vez por boot da VM) e a pasta (wsl_ready.go).
- Configurações em disco: gravação durável (`durable_write.go`) e histórico de
  cópias em `%APPDATA%\bethstudio\backups` (`config_backups.go`: 10 últimas
  versões por arquivo e uma por dia por 30 dias; vazio ou ilegível nunca vira
  cópia). Arquivo ilegível vira `<arquivo>.corrupt-<data>`, a melhor cópia
  assume e a interface mostra um aviso (`config-notices.json`). O cofre que não
  abre nunca é sobrescrito (`secrets_store.go`). As rotas
  `/api/config-backups*` só existem no Studio do PC e recebem o nome de uma
  versão da lista, nunca um caminho. A cópia de `secrets.dat` é o blob cifrado;
  na pasta extra em outro disco ele só vai no Windows (DPAPI). Uma chave apagada
  continua, cifrada, nas cópias até elas vencerem.
- A janela principal, ao fechar, esconde na bandeja (o ícone fica no relógio);
  **Avançado → Sair da bandeja** fecha o Studio e deixa o host e os terminais rodando.
- Fechar uma aba/visualização no web nunca encerra um terminal — só
  "Encerrar terminal…" com confirmação explícita (patch 0180) faz isso.
- Os terminais abertos pelo Studio herdam o ambiente do `bethstudio-web.exe`
  (o bridge cria o comando com `os.Environ`). Ao iniciar, ele tira as
  variáveis de sessão de agente (`NO_COLOR`, `CLAUDECODE`, `CLAUDE_CODE_*`,
  `CODEX_*`, `GIT_EDITOR`…) que não estão salvas nas variáveis do Windows:
  quando um agente reabria o Studio, os terminais novos ficavam sem cor e
  recebiam o token da sessão do agente (`agentenv.go`).
- Nunca inicia uma distro WSL parada (o Gerenciador de tarefas só lê
  distros já `Running`).
- `/api/local-file` (e `save-as`/`reveal`) exige caminho absoluto, sem
  `..`, extensão da lista e limite de tamanho; "Salvar como" revalida o
  destino no Go e escreve via arquivo temporário + rename.

## Funcionalidades

- **Terminais**: xterm.js por painel, tamanho do host respeitado por
  padrão, com opção de "Ajustar à janela" (redimensiona o pane no host
  quando ele está sozinho em sua aba do host; patch 0178). Um
  terminal aberto ao lado no Studio é uma aba própria no host e mantém a
  largura da coluna (patch 0194). "Separar no Beth Studio" tira um pane de um split de
  verdade (patch 0182). **Reparar visualização** reconstrói só o
  xterm.js local a partir da última tela e pede uma nova fotografia ao
  bridge; não envia `reset` e pode ser usado com Claude Code em
  execução. Se a saída chega mais depressa do que o desenho, fica só o
  quadro completo mais recente. Rolagem de histórico (patch 0171
  `scroll`, âncoras estáveis no 0187). Colar no terminal: uma imagem da
  área de transferência vira PNG; um arquivo copiado no Explorer (PDF,
  vídeo ou qualquer outro, Ctrl+V ou Colar) é copiado para
  `C:\tmp\bethstudio\clipboard-images` e o caminho entra no terminal para o
  agente. Imagem de arquivo cola como `![image](caminho)`; o resto cola o
  caminho. Em painel WSL o caminho vira `/mnt/c/...`. Até 8 arquivos. Pasta,
  ou arquivo acima de 2 GB, cola o caminho original em vez de copiar. Letras
  fora do ASCII no nome da cópia viram `_`. Soltar um arquivo no terminal
  continua enviando uma cópia, até 25 MB. No código, o handler `paste` lê
  `clipboardData` (texto e arquivos) antes de qualquer `await`: o navegador
  o esvazia quando o handler síncrono retorna, e ler depois deixa o Ctrl+V
  sem colar nada. O Studio remoto não lê a área de
  transferência deste computador. Menu do terminal: copiar/salvar histórico
  completo e print (patch 0188).
- **SSH / SFTP**: hosts salvos; título `user@host:port`; senhas em
  DPAPI (`secrets.dat`). Janela SFTP separada (`--sftp <id>` ou ícone
  pasta no terminal SSH) com dual-pane Local|Remoto e fila de
  upload/download — ver `docs/FEATURES-gaps.md`.
- **Organização própria**: abas e splits do web, independentes da
  janela/aba/split do Beth Studio; arrastar e soltar; "Novo terminal à
  direita/abaixo/acima/à esquerda" com escolha do shell; visões "Minha
  organização", "Como no Beth Studio" e "Por tipo" (WSL/PowerShell/cmd/Git
  Bash/Agentes, por distro).
- **Busca**: por título, pasta, aba, janela/aba do host, id, e
  (opcional) pelo conteúdo visível da tela.
- **Aparência**: temas VS Code/Gogh/embutidos (favoritos compartilhados via `theme-favorites.json`), fontes do
  sistema, tema de interface derivado do tema dos terminais ou fixo
  (Escuro = VS Code Dark Modern, Claro, Azul-marinho). "Aplicar também aos
  terminais" desligada troca só a interface (`ui_theme.term_theme` guarda o
  tema dos terminais). O xterm.js usa
  `minimumContrastRatio: 3`: cor quase igual ao fundo é escurecida ou
  clareada até ficar legível (ex.: o negrito do Claude Code vem como
  SGR 97, branco brilhante, e sumia nos temas claros).
- **Avisos de agente**: ponto/contador quando um painel espera resposta
  (sino, OSC 9 toast ou `claude_status`-like; patch 0175/0181).
- **Conversa grande e Nova sessão com handoff** (`session_handoff.go`,
  `HandoffDialog.tsx`): com a sessão do Claude conhecida, o indicador de CPU e
  memória do terminal fica amarelo quando o `.jsonl` passa do limite de
  Configurações > Retomar sessões (padrão 200 MB; `big_session_mb`), com o
  tamanho e as compactações (contadas em fundo, só acima do limite). A ação
  (aviso ou menu do terminal) usa `POST /api/pane/agent-handoff` com
  `step` = `ask` (digita o pedido do HANDOFF), `check` (PRONTO na tela e o
  arquivo), `continue` (`/clear` e "Leia ... e continue") ou `cancel`. Só por
  clique; `events.log` sem conteúdo.
- **Reiniciar com pausa combinada** (`pausa.go`, `pausa_wire.go`,
  `PausaDialog.tsx`): bandeja ou Configurações > Retomar sessões. O Studio
  manda pela ponte, como "Beth Studio" e a pedido do usuário, só aos agentes
  rodando: terminar o passo, gravar `HANDOFF-beth-studio-<data>-<sessão>.md`
  e responder `PRONTO <n>`. Espera com prazo (padrão 5 min), copia a receita
  para `pausa\`, confere as conversas, reinicia o host (aplica o `.new`) só
  com confirmação, retoma em lotes de 3 e manda "Reiniciamos... continue". O
  estado fica em `pausa-combinada.json` (gravação durável). Rotas
  `/api/pausa/*` só no PC. Desenho:
  `docs/superpowers/specs/2026-12-02-pausa-combinada-design.md`.
- **Ponte entre PCs na rede local** (`ponte_rede*.go`, opcional, desligada
  por padrão). Pareamento mútuo por código (cada lado digita o código do
  outro; HMAC do código sobre as impressões digitais dos dois certificados),
  HTTPS com TLS 1.3 e certificado dos dois lados (cada Studio só aceita o que
  pareou), porta TCP 47931 (configurável) e descoberta por broadcast UDP na
  47931; tudo só escuta com a opção ligada. Os agentes que o outro PC libera
  entram na ponte daqui como `prefixo/NOME` (lado `rede`); a mensagem para
  eles fica na caixa (gravada) até o outro Studio aceitar e o estado
  (entregue, lida) é perguntado lá. Permissões por PC pareado: por terminal,
  nome ou agente; padrão nenhum. Estado em `%APPDATA%\bethstudio\ponte-rede.json`
  (0600, com a chave privada do Studio). `BETHSTUDIO_PONTE_REDE_HOST=127.0.0.1`
  (só testes) escuta só no loopback. Desenho:
  `docs/superpowers/specs/2026-12-15-ponte-entre-pcs-design.md`.
- **Ponte de agentes: caixa de entrada e outras ferramentas**
  (`ponte_caixa.go`, `ponte_cli.go`, `ponte_tools.go`, `ponte_agents_cfg.go`).
  Toda mensagem passa
  pela caixa do destino; quem está fora da ponte recebe quando voltar (até 7
  dias; 100 por caixa; 8 MB no total). Tudo fica em
  `%APPDATA%\bethstudio\ponte-caixa.json` (0600, gravação durável com `.bak`);
  o texto sai do arquivo na entrega. O remetente de uma mensagem guardada
  recebe avisos de entregue, lida ou venceu (remetente "Beth Studio", lado
  `aviso`, não acordam a sessão). Codex, Grok, Cursor, Muse Code e OpenCode
  usam o mesmo servidor MCP
  (`ponte-mcp --ferramenta codex|grok|cursor|muse|opencode`). Codex, Grok e
  Cursor avisam no início da sessão (`ponte inicio`, só o nome e a contagem).
  O Muse faz o mesmo e, no prompt seguinte, só se houver mensagem guardada
  (`--so-se-houver`, em `~/.config/muse/settings.json`). O OpenCode entrega
  esse aviso pelo plugin `~/.config/opencode/plugins/beth-ponte.js`. Qualquer
  agente usa o CLI
  `bethstudio-tool.exe ponte entrar|quem|enviar|ler|esperar|renomear` (no WSL também
  `bethstudio-ponte-linux-amd64 ponte ...`). Registro por clique em
  Configurações > Ponte de agentes > Outros agentes, com cópia
  `<arquivo>.beth-ponte.bak` e "Remover". Identidade: `cc-<sessão>` (Claude)
  ou `ag-<hash de lado, pasta e nome>`. O nome mostrado é o da sessão quando
  o harness passa `--nome`, `BETHSTUDIO_PONTE_NOME` ou a primeira linha de
  `BETHSTUDIO_PONTE_NOME_ARQUIVO` (relido com o servidor aberto).
  `ponte_renomear` e `ponte renomear` trocam o nome de qualquer ferramenta;
  o anterior fica como apelido. No Muse, o Studio lê o nome atual da sessão
  (`logged_session_name`) e acompanha um rename feito depois do início, cerca
  de cada 20 segundos. Só quem está na ponte agora reserva o nome.
  Dois servidores vivos com a mesma sessão em Claudes vivos
  diferentes não se fundem (`PONTE CONFLITO` no `events.log`). Texto com cara
  de segredo é recusado. `BETHSTUDIO_PONTE_PRAZO_S` encurta o prazo só em
  teste. Desenho:
  `docs/superpowers/specs/2026-12-02-ponte-caixa-de-entrada-design.md`.
- **Registro da ponte no Claude** (`ponte_registro.go`). O registro só tem
  caminhos literais, nunca `$`: no WSL, modo servidor Linux, é `sh
  <dados>/bethstudio-ponte-launch.sh <servidor> ponte-mcp --lado wsl`; o
  lançador (cópia do servidor para `~/.cache/bethstudio-ponte`, ver
  `ponteLinuxLauncher`) é um arquivo que o Studio grava. Todo `wsl.exe` da
  ponte usa `--exec`: sem ele o shell de login do `wsl.exe` expande os `$` do
  script (foi o que estragou o registro em 03/12). O Verificar e o Studio ao
  abrir leem `mcpServers.beth-ponte` do `~/.claude.json` de cada lado
  (Windows; no WSL só distros já rodando) e acusam registro estragado em
  `GET /api/ponte/registro` (faixa no topo e cartão "⚠ Registro estragado").
  "Registrar de novo" copia o arquivo para `.claude.json.antes-ponte-<data>`
  antes. Teste no WSL real, com HOME temporário e `claude` falso:
  `BETHSTUDIO_TEST_WSL_DISTRO=Debian go test -run TestPonteWSLRealFakeClaude .`
- **Ponte: abrir e comandar agentes** (`ponte_comanda.go`,
  `ponte_comanda_client.go`, `ponte_comanda_wire.go`). Desligado por padrão
  (Configurações > Ponte de agentes > Abrir e comandar agentes). Ferramentas
  `ponte_abrir_agente`, `ponte_ler_tela`, `ponte_escrever_agente`,
  `ponte_esperar_estado` e `ponte_fechar_agente` (CLI `ponte abrir|tela|
  escrever|esperar-estado|fechar`), só em `tools/list` com a opção ligada.
  Caminho: MCP/CLI → `POST /api/ponte/cmd` → Studio → host (o terminal não
  herda o ambiente de quem pediu). Só os agentes que o chamador abriu (salvo
  "Permitir comandar qualquer agente"), fechar só os próprios, até 4 por
  chamador, 1 nível (2 com a opção), `PONTE_CMD` no `events.log` sem texto.
  "Pedir revisão" e "Ajudar a resolver conflitos" usam `POST
  /api/ponte/revisao`; `/api/worktree` devolve `conflicts` e `op`. Desenho:
  `docs/superpowers/specs/2026-12-10-ponte-comanda-agentes-design.md`.
- **Papéis de agentes e nota de progresso** (`papeis.go`). Desligado por
  padrão. Biblioteca e instruções por repositório em `papeis.json` na pasta
  de dados; ao abrir Claude ou Codex, o texto vai para
  `<dados>/papeis/i-<hash>.md` e o comando ganha
  `--append-system-prompt-file` (Claude) ou `-c developer_instructions`
  (Codex). Rotas `/api/papeis`, `/save`, `/comando`, `/instrucao`, `/nota`.
  Desenho: `docs/superpowers/specs/2026-12-10-papeis-agentes-design.md`.
- **Tarefas isoladas** (`git_tasks*.go`). Desligado por padrão. `git
  worktree add` em `<repo>/.beth-worktrees/<slug>`, branch `beth/<slug>`,
  tarefa a partir de issue, commit/push/PR (`gh` ou API do GitHub/Gitea com
  o token do `git credential fill`, nunca gravado). Repositórios em
  `tasks.json` (0600); `/api/tasks/config` só no PC. Desenho:
  `docs/superpowers/specs/2026-12-10-tarefa-isolada-design.md`.
- **Sugestão do Claude no celular** (`claude_input.go`). Sobre a tela que já
  vai ao celular, lê a caixa do Claude com o leitor da hibernação e manda
  `{"ev":"claude_input"}` só quando muda, só a clientes do celular e só em
  terminais com o processo do Claude. Fixtures em
  `testdata/claude_input_screens.json`.
- **Microfone e IA de voz** (página "Ditado"): grava, transcreve
  (Whisper-compatível) e opcionalmente corrige o texto com um LLM antes
  de colar no terminal (sem Enter — o usuário revisa e confirma), com
  prefixo avisando o agente que o texto veio de voz. Provedores prontos
  para transcrição e correção (DeepInfra — rota nativa de transcrição —
  OpenAI, Groq, Anthropic, Gemini, Azure, MiniMax, locais etc.),
  cartões de modelo com preço, "Testar tudo" (pipeline completo sem
  enviar ao terminal) e registro de custo por chamada
  (`%APPDATA%\bethstudio\ai-usage.jsonl`, nunca grava áudio/texto).
  **Grok Build** e **Codex** entram com um código: o Studio mostra o
  código, com botão **Copiar**, e abre a página de autorização no
  navegador. O token fica cifrado no mesmo `secrets.dat` (`acct:<id>`).
  A conta corrige texto e responde no assistente do banco.
- **Gerenciador de tarefas**: RAM/CPU/GPU/disco C: do sistema, dos
  processos do Beth Studio e de cada terminal (soma da subárvore de
  processos do shell, associada por título de console lido por um
  processo auxiliar descartável), RAM/CPU da VM do WSL2 e de cada
  distro em execução.
- **Banco de dados**: janela própria na barra de tarefas
  (`bethstudio-web.exe --db`, título "Banco de dados"). O botão no Studio
  abre ou foca essa janela. PostgreSQL, MySQL, SQL Server e SQLite;
  senhas em DPAPI (`secrets.dat`, chave `db:<id>`). Árvore
  conexão → banco → schema → Tables, Views, Materialized Views,
  Functions, Queries. Consultas salvas, autocomplete e assistente de
  SQL (não executa o SQL e não envia linhas nem senhas). O botão de
  paleta abre a mesma lista de temas de um terminal (busca, filtros,
  amostras); passar o mouse só pré-visualiza, o clique grava, e clicar
  fora fecha o painel. A escolha vale nesta janela e no Studio
  (`web-settings.json`). Na grade, duplo clique ou F2 edita uma célula
  quando a linha tem chave primária (visão da tabela, ou um SELECT de
  uma tabela só que inclui todas as colunas da chave). Enter grava, Esc
  cancela; o menu da célula pode definir NULL. JOIN, tabela sem chave
  e conexão somente leitura continuam só para leitura. O UPDATE altera
  uma coluna e só confirma se exatamente uma linha bater com a chave.
- **Links no terminal**: hyperlinks OSC 8 têm prioridade (vale o
  destino real, não o texto exibido); URLs e caminhos soltos no texto
  são só o fallback, com colunas medidas nas células do xterm (o
  sublinhado termina na extensão). `http(s)` abre no navegador padrão
  por uma rota única (`/api/open-link`); a janela WebView2 bloqueia
  popups e navegação.
- **Painel de arquivo** (`FilePreviewPanel`): caminhos locais
  `.md`/`.txt`/`.log` e imagens (png/jpg/gif/webp/bmp/svg, svg só como
  `<img>`) abrem num painel flutuante redimensionável. Caminhos WSL
  (`file:///mnt/...` ou texto) são convertidos: `/mnt/<letra>/x` →
  `<LETRA>:\x`, o resto → `\\wsl.localhost\<distro>\...` (fallback
  `\\wsl$`); a distro vem do argv `-d`, do cwd UNC ou da distro padrão
  no registro, sem iniciar nenhuma. Markdown renderizado e sanitizado
  (títulos, tabelas, código com quebra de linha, autolink); links
  relativos abrem no mesmo painel; imagens locais do `.md` carregam por
  `/api/local-file`, remotas nunca carregam sozinhas (marcador que abre
  no navegador). Ações só com ícone: copiar tudo (fonte cru)/seleção,
  selecionar tudo, salvar como (Ctrl+S), abrir no editor padrão,
  mostrar na pasta, copiar caminho, renderizado/fonte, quebra de linha,
  fonte/zoom, maximizar; Esc fecha.
- **⚙ Configurações**: tela única (Aparência, Terminais, Celular, Ouvir respostas, Ditado,
  Provedores de IA, Uso e custos de IA, Barra lateral, Sobre) com os
  caminhos de todos os arquivos de dados e logs. Em Provedores de IA,
  o campo **Buscar provedor** filtra por nome, id, notas e modelo.
- **Celular**: web-app próprio, instalável na tela inicial — build
  separada do Studio (`frontend/phone.html` + `src/phone/`, `vite.phone.config.ts`,
  saída `dist/phone`). O domínio do celular só serve `dist/phone`
  (`phone_gate.go`); o app é público, `/api` e `/ws` pedem a senha.
  Localmente, para teste: `http://127.0.0.1:<porta>/phone/?t=<token>`.
  Lista cada terminal em execução uma vez, abre um agente por
  vez, rola o histórico e envia texto (colar e Enter) ou áudio. O ditado
  cai no campo para revisão; só **Enviar** manda. A gravação usa o
  MediaRecorder e, em paralelo, PCM → WAV 16 kHz; se o arquivo do
  MediaRecorder vier oco (Safari do iPhone), sobe o WAV (`src/phone/audio.ts`). O áudio
  sobe para este PC e é transcrito aqui; o celular não recebe o endereço
  nem a chave do provedor. Em **Configurações → Celular** cola-se a linha
  que o servidor imprimiu (`bethstudio://link…`), cria-se a senha do
  telefone, e a tela mostra se este computador está conectado.
  O programa Linux é `cmd/bethstudio-proxy` (`bethstudio-proxy-linux` no
  build). Dois modos: `-tls` (HTTPS próprio nas portas 443/80, certificado
  Let's Encrypt automático via autocert, sem outro programa no servidor;
  é o que o assistente "Instalar servidor" instala) ou `-listen` (atrás do
  proxy HTTPS que já existe no servidor, que encaminha o domínio, inclusive
  WebSocket, para a porta ou o socket escolhidos). O Studio liga para fora. Banco, SSH e arquivos não passam
  por essa página.
- **Studio completo pelo navegador** (`remote_auth.go`, `remote_gate.go`,
  `src/lib/remote.ts`): o mesmo túnel do celular serve o Studio inteiro em
  `https://<domínio>/studio/`. Desligado por padrão; liga em
  **Configurações → Celular** depois de configurar o segundo fator (TOTP,
  QR gerado aqui). Entra com a senha do celular + código; cookie próprio
  (`Path=/studio`), sessão de 12 h sem uso / 7 dias, token só como SHA-256
  em `remote-sessions.json`. Tentativas limitadas por IP e no geral
  (`login_limit.go`, vale também para o login do celular). O que abre algo
  na tela do PC responde 403 pelo túnel e some da interface; links abrem no
  navegador de quem usa, Banco e SFTP em outra aba, "Salvar como" vira
  download, e "Procurar…" / "Abrir arquivo" usam o navegador de pastas da
  página (`FolderBrowser.tsx`, sobre `/api/local-fs/list`, que também lista
  as distros WSL). O remoto nunca muda o tamanho dos terminais no host.
  Registro em `%LOCALAPPDATA%\bethstudio-web\remote-access.log`.
  No modo `-listen`, o `bethstudio-proxy` usa o último `X-Forwarded-For` (ou `X-Real-IP`)
  quando o pedido vem do proxy HTTPS local; no modo `-tls` o IP é o da
  conexão e esses cabeçalhos nunca valem. No nginx, no nginx,
  `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.
  Vitrine manual com a ponte real: `BETH_REMOTE_PREVIEW=1
  BETHSTUDIO_DATA_DIR=<temp> BETHSTUDIO_EXE=<bethstudio.exe> go test -v -run
  TestRemotePreview -timeout 0 .` Especificação:
  `docs/superpowers/specs/2026-09-30-studio-remoto-design.md`.

## Build

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1            # frontend (Vite) + bethstudio-web.exe e bethstudio-tool.exe
powershell -ExecutionPolicy Bypass -File build.ps1 -SkipFrontend
```

Roda em prioridade `BelowNormal` e com metade dos núcleos
(`GOMAXPROCS`), para não travar a máquina do usuário durante o build.
Requer `bethstudio.exe` (das patches 0171+, build com
`cargo +nightly build --release -p wezterm -p wezterm-mux-server`) em
`../upstream-wezterm/target/release` ou via `--bethstudio`/`BETHSTUDIO_EXE`.
O instalador (`pack-bethstudio-setup.ps1`, na raiz) empacota `bethstudio.exe`,
`bethstudio-host.exe`, `bethstudio-web.exe`, `bethstudio-tool.exe`,
`OpenConsole.exe` e `conpty.dll`.

### Atualizar só a interface (sem reiniciar Studio nem host)

```powershell
powershell -ExecutionPolicy Bypass -File deploy-ui.ps1             # compila a UI e instala
powershell -ExecutionPolicy Bypass -File deploy-ui.ps1 -Rollback   # volta a anterior
powershell -ExecutionPolicy Bypass -File deploy-ui.ps1 -Publish    # + branch git "release" e tag ui-<versão>
```

O Studio serve a interface de `%APPDATA%\bethstudio\ui\current` quando ela existe, tem `ui.json` válido e `requires_api` <= `apiLevel` (`uiroot.go`); senão usa a embutida. Para aplicar: **Configurações > Sobre > Recarregar interface**. Mudou a API ou o WebSocket de um jeito que quebra UIs antigas (ou a UI passou a depender de algo novo)? Suba `apiLevel`. Plano completo: `../docs/superpowers/specs/2026-10-08-atualizacao-por-camadas-design.md`.

## Arquivos de dados (`%APPDATA%\bethstudio\`)

| Arquivo | Conteúdo |
|---|---|
| `web-settings.json` | organização, aparência, configuração de voz (sem chaves), preferências |
| `secrets.dat` | chaves de IA, tokens de conta (Grok Build e Codex) e senhas de banco/SSH, cifradas (DPAPI) |
| `db-connections.json` | conexões de banco (sem senha) |
| `db-queries.json` | consultas SQL salvas |
| `ai-usage.jsonl` | log de custo de cada chamada de transcrição/correção |
| `model-prices.json` | cache de 24h dos preços de modelos |
| `bridge-latency.log` | medidor de latência de eco por painel (patch 0177) |
| `pausa-combinada.json`, `pausa\` | estado da pausa combinada em andamento; cópias da receita e pausas encerradas |
| (lidos, não escritos) `theme-favorites.json`, `pane-commands.json`, `default-theme.json` | compartilhados com o host e o `bethstudio` CLI |

Log do processo: `%LOCALAPPDATA%\bethstudio-web\bethstudio-web.log`.

### Logs para diagnóstico

Todos com tamanho limitado (o atual e um anterior), sem conteúdo de
terminal, linha de comando, variável de ambiente ou senha:

| Arquivo | O que tem |
|---|---|
| `%LOCALAPPDATA%\bethstudio-web\bethstudio-web.log` (4 MB, `.old`) | o log do processo do Studio |
| `%APPDATA%\bethstudio\host-life.log` (4 MB, `host-life.1.log`) | vida do host (início com versão e build, batimento, saída com motivo e tempo no ar, falhas; patches 0212/0213) e do Studio: início com versão, build e exe; saída com o motivo (Sair da bandeja, Reiniciar, Encerrar tudo, ou a janela fechada sem pedido da bandeja); host iniciado ou reiniciado pelo supervisor, com pid e vagas de reinício; código de saída do host |
| `%APPDATA%\bethstudio\host-stderr.log` (1 MB, `host-stderr.1.log`) | o stderr do host iniciado pelo Studio (mensagem de um panic); o erro de `CreateProcessW` traz só o nome do programa (patch 0213) |
| `%APPDATA%\bethstudio\freeze.log` (512 KB, `freeze.1.log`) | as paradas, com hora em ms e o mesmo formato para host, ponte, Studio e página: `PARADA INICIO/SEGUE/FIM` do host com a tarefa, o pedido, o terminal, os bytes e a etapa que segurava (patch 0214), o estado do PC no instante, `LENTO` (etapa fora da thread principal, pedido HTTP acima de 2 s, trava do hub ou das configurações e escrita na ponte ou na página acima de 1 s), `PEDIDO LENTO` e `ECO LENTO` da ponte, `PARADA PAGINA`, `WS LENTO`, `VIGIA ATRASADO` (processo ou PC inteiro) e `SUSPENSO` (o PC dormiu). A tabela de sinais está em `upstream-wezterm/patches/0214-freeze-log.md` |
| `%APPDATA%\bethstudio\events.log` (512 KB, `events.1.log`) | o que o usuário e o Studio fizeram, só com números: `ACAO` (colagem e ditado com bytes, resize com colunas x linhas, terminal ativo, abrir/encerrar, limite de CPU e RAM; repetições juntas numa linha a cada 5 s), `WS` e `PONTE` (conectou, caiu, motivo), `INICIO` (o encerramento anterior foi limpo? o Windows reiniciou? o host é o mesmo?), `FIM limpo`, `RESTAURA` (o que leu, o que decidiu e por quê, resultado por terminal e por sessão) e `ERRO` (página, fetch, HTTP 5xx, panic, gravação e leitura de configuração) |
| `%APPDATA%\bethstudio\studio-running.json` | marca gravada ao abrir o Studio, renovada a cada minuto e apagada na saída limpa; a que sobra diz quando foi o último sinal de vida |
| `%APPDATA%\bethstudio\bridge-latency.log` (1 MB, `bridge-latency.1.log`) | resumo do eco por terminal a cada 30 s de digitação. `max=3000` é o teto de "a tela não mudou em 3 s" (tecla sem eco é normal), não um atraso medido; `host_rpc_max` só cobre a leitura da tela, não a escrita da tecla, a colagem, o resize nem a lista |
| `%APPDATA%\bethstudio\typing-latency.log` (1 MB, `typing-latency.1.log`) | só com **Configurações › Terminais › Desempenho › Medir a digitação** ligado (desligado por padrão): um resumo por minuto de digitação, da tecla até a tela desenhada na página, em partes (na página até enviar, esperando o eco, eco recebido até desenhado), tarefas longas do thread principal, o lado Go (entrada até a ponte, ida e volta na ponte, fila até a página), quem mais mandou tela e os cinco piores casos com o que acontecia. Só números e ids de terminal (`typing_meter.go`, `frontend/src/lib/typingMeter.ts`) |
| `%APPDATA%\bethstudio\install.log` (512 KB, `install.1.log`) | a pasta da instalação: programas presentes ao abrir o Studio (tamanho e data, `FALTANDO` quando falta), o que apareceu, mudou ou sumiu a cada 30 min, cada cópia `.running`/`.old` apagada pela limpeza (caminho, tamanho, data), as que ficaram em uso, a troca de `bethstudio-host.exe.new`, e se os atalhos `BethStudio.lnk` (Área de Trabalho e Menu Iniciar) existem, aparecem ou somem |

Cada linha do Studio tem `sessao=` (um id por execução do Studio; a ponte dele
leva o mesmo) e `pid=`; as de `freeze.log` e `events.log` têm também `host_id=`.

| Pergunta | Onde |
|---|---|
| A digitação parou: foi o host, a ponte, a página ou o PC? | `freeze.log`: `PARADA` (host), `ECO LENTO`/`PEDIDO` (ponte), `PARADA PAGINA`/`WS LENTO` (página), `VIGIA ATRASADO` em todos (PC) |
| O que segurava o host? | `freeze.log`: `pedido=`, `etapa=`, `outra_thread=`, `gasto=`, `PARADA PC main=` |
| O que foi feito logo antes? | `events.log`: `ACAO` |
| O PC travou, o Studio caiu ou o host caiu? | `events.log`: `INICIO anterior=PC_REINICIOU`, `STUDIO_CAIU` ou `limpo`, e `host=`; `host-life.log` |
| Por que não restaurou (ou ofereceu de novo)? | `events.log`: `RESTAURA decisao= motivo=` |
| Que terminal não voltou e por quê? | `events.log`: `RESTAURA terminal era=N resultado=` |
| A configuração se perdeu? | `events.log`: `RESTAURA leu ... estado=ilegivel bak=`, `ERRO gravacao` |
| Que arquivo sumiu da instalação? | `install.log` |
| Erro da página ou do servidor? | `events.log`: `ERRO`; detalhes em `bethstudio-web.log` |

`bethstudio-tool.exe --diagnostico [--desde 2h] [--tudo]` junta esses arquivos
(menos o `bethstudio-web.log`) em ordem de hora e resume em português: paradas
com as ações do minuto anterior, quedas, restaurações, arquivos sumidos e
erros. Só lê arquivos; não fala com o Studio, com o host nem com a rede.

O boot vem do contador do Windows: com a Inicialização Rápida ligada,
"Desligar" não zera esse contador, e um desligamento assim aparece como
`STUDIO_CAIU` se o Studio estava aberto.

Um arquivo que some da pasta sem linha de limpeza no `install.log` foi
apagado por outro programa (em 2026-12-01, o antivírus).

## Ferramentas de desenvolvimento

- `tools/probe`: cliente de linha de comando do protocolo WS, para
  testar sem abrir a janela.
- `tools/fakebridge`: substituto do `bethstudio cli bridge` para testes
  sem tocar em terminais reais.
- `tools/makesample.ps1`: gera o áudio de exemplo (`voicesample/`) com
  a voz SAPI pt-BR do Windows, usado pelo "Testar tudo".

Ver também `docs/INTEGRATION-sysmon.md` (como o Gerenciador de tarefas
foi ligado ao resto do app) e
`upstream-wezterm/patches/0171-cli-bridge.md` em diante para o
protocolo do bridge.
