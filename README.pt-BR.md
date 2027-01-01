# Beth Studio

> **English:** [README.md](README.md). Este é o README em português do Brasil.

**Site e download:** [bethstudio.dev/pt](https://bethstudio.dev/pt/) (português) · [English](https://bethstudio.dev/)

> **Código aberto, MIT.** O programa do PC e a página web do celular são gratuitos. O app de iOS e Android também é aberto: o app pronto da loja é pago, e quem quiser [compila o seu](bethstudio-mobile/README.md).

**Beth Studio** é um terminal para Windows feito para quem trabalha com muitos terminais ao mesmo tempo e não quer perdê-los quando a interface trava. Um host persistente é o dono dos terminais, dos agentes de IA e das sessões WSL; a interface (abas, divisões, arquivos, banco de dados, SSH, voz) é só uma camada por cima, e é pensada para o mouse.

Mais do que um terminal, o Beth Studio é um estúdio de trabalho: o terminal, um editor, um cliente de banco de dados, SSH/serial/SFTP e acesso pelo navegador ou pelo celular, tudo no mesmo programa.

> **Idioma.** A interface do Beth Studio está em português do Brasil; uma interface em inglês está planejada. A documentação principal e a wiki agora estão em inglês.

## Por que existe

Em muitos terminais, o terminal e a interface gráfica vivem no mesmo processo. Quando a interface trava ou fica lenta, os terminais morrem junto e você perde o que estava rodando. Na experiência do autor, o problema quase sempre está na interface, não no console. O Beth Studio separa as duas coisas.

- **Terminais que sobrevivem.** Um host persistente (`bethstudio-host.exe`) é o dono de todos os terminais. Fechar o Studio, travar a interface ou reiniciá-la não mata os shells, os agentes nem as sessões WSL.
- **Interface que se troca a qualquer momento.** Uma versão nova da interface entra com **Configurações > Sobre > Recarregar interface**, sem reiniciar o Studio e sem encostar no `bethstudio-host.exe`: o host continua rodando e os terminais e agentes seguem vivos. Cada release traz o `BethStudio-ui-<versão>.zip` só com a interface. Atualizar pelo instalador com o host rodando também não derruba os terminais.
- **Feito para muitos terminais.** O autor usa o Beth Studio todo dia com cerca de 35 terminais abertos ao mesmo tempo: sessões em WSL2 e PowerShell, vários agentes de IA e builds longos. Na experiência do autor, a digitação continua fluida nesse cenário. Isso é uso real do projeto, não um teste de desempenho com medidas publicadas.
- **Gerenciador de tarefas interno.** Mostra CPU, memória, GPU e disco do computador e o consumo de cada terminal, separando o host, a interface e os processos dentro dos terminais. Serve para ver se o peso está na interface ou nos programas que você roda. Veja [Monitor do sistema](wiki/System-monitor.md).
- **Recupera sozinho.** Se o próprio host cair, o Studio sobe outro e recria os terminais nas mesmas abas e pastas.
- **Imagens e arquivos chegam ao agente.** Copie uma imagem (Print Screen, "copiar imagem") ou um arquivo no Explorer e cole no terminal: o Studio salva um arquivo e cola o caminho, para o agente conseguir abri-lo. Imagens chegam como `![image](caminho)`. Num terminal WSL o caminho já vem reescrito de `C:\…` para `/mnt/c/…`. Soltar o arquivo sobre o terminal faz o mesmo. Veja [Arquivos, notas e área de transferência](wiki/Files-notes-and-clipboard.md).
- **Mouse primeiro.** Nova aba, divisão, tema, fonte, destacar em janela: tudo se faz clicando, sem arquivo de configuração e sem atalho para decorar.
- **Uma interface só.** O Studio (Go + React em WebView2) é a única interface. A janela nativa que existia antes foi removida.

## O que dá para fazer

| Área | O que tem | Detalhes |
| --- | --- | --- |
| Terminais | Abas, divisões, busca, vistas por layout, host, tipo ou pasta | [Terminais e abas](wiki/Terminals-and-tabs.md) |
| Janelas | Destacar um terminal em janela própria (inclusive em outro monitor) e arrastar de volta | [Terminal destacado](wiki/Detached-terminal.md) |
| Aparência | Temas (Gogh, VS Code), fontes, tema e fonte por terminal | [Temas e fontes](wiki/Themes-and-fonts.md) |
| Arquivos | Editor de texto e Markdown, notas, prévia, colar arquivo do Explorer | [Arquivos, notas e área de transferência](wiki/Files-notes-and-clipboard.md) |
| Resiliência | Host persistente, supervisão, restauração após queda | [Host persistente e restauração](wiki/Persistent-host-and-restore.md) |
| WSL | Início inteligente: espera a distro e a pasta montada | [WSL](wiki/WSL.md) |
| Bandeja | Ícone próprio, menu do sistema, "Encerrar tudo" com confirmação | [Bandeja e supervisão](wiki/Tray-and-supervision.md) |
| Conexões | SSH, portas seriais e janela SFTP | [SSH, serial e SFTP](wiki/SSH-serial-and-SFTP.md) |
| Agentes e voz | Aviso de agente esperando, ditado por voz com correção opcional | [Agentes e voz](wiki/Agents-and-voice.md) |
| Claude Studio | Trocar o provedor de API de um Claude Code separado com a sessão aberta, com uso e saldo por provedor; Beth Studio Router opcional, com modelos por nome, fila de provedores, troca automática e estatísticas | [Agentes e voz](wiki/Agents-and-voice.md#claude-studio-another-api-provider) |
| Sessões dos agentes | Buscar um texto em todas as sessões do Claude Code, chat do agente (Claude, Codex e OpenCode), ponte entre agentes | [Agentes e voz](wiki/Agents-and-voice.md#searching-the-sessions) |
| Grupos de agentes | Reabrir juntos os agentes do Claude Code e vê-los num mapa (só no PC) | [Agentes e voz](wiki/Agents-and-voice.md#agent-groups) |
| Banco de dados | PostgreSQL, MySQL/MariaDB, SQL Server e SQLite | [Banco de dados](wiki/Database.md) |
| Remoto | Studio no navegador e página própria para o celular | [Celular e acesso remoto](wiki/Phone-and-remote-access.md) |
| Sistema | Gerenciador de tarefas com CPU, memória, GPU, disco e por terminal | [Monitor do sistema](wiki/System-monitor.md) |

A lista completa e atualizada está em [`FEATURES.md`](FEATURES.md). O manual passo a passo está na [wiki](wiki/Home.md).

## Como as peças se encaixam

```
 Studio (bethstudio-web.exe)           Go + React/xterm.js em WebView2
        │  HTTP + WebSocket (só em 127.0.0.1, com token)
        ▼
 Ponte (bethstudio.exe cli bridge)     linhas JSON; o terminal chega como "snapshot"
        │
        ▼
 Host (bethstudio-host.exe)            dono dos terminais (PTYs); sobrevive ao Studio
        │
        ▼
 Shells: PowerShell, cmd, WSL, Git Bash, SSH, serial…
```

Detalhes em [Arquitetura](wiki/Architecture.md).

## Baixar

Em [bethstudio.dev/pt](https://bethstudio.dev/pt/#baixar), baixe:

- **`BethStudio-Setup.exe`**: instalador de um arquivo só (recomendado).
- **`BethStudio-<versão>-windows-x64.zip`**: versão portátil; descompacte e abra `bethstudio-web.exe`.

Confira o arquivo com `SHA256SUMS.txt`. Requer Windows 10 ou 11.

> **macOS e Linux.** O **macOS** (Apple Silicon, macOS 14 ou mais novo) tem um `.dmg` no site. Ele é mais novo e menos testado que a versão do Windows. É assinado pela MCU e notarizado pela Apple. O **Linux** está planejado, sem data. Detalhes em [Perguntas frequentes](wiki/FAQ.md).

Ajuda e limites do projeto: [`SUPPORT.md`](SUPPORT.md). Para gerar um release você mesmo: [`RELEASING.md`](RELEASING.md).

## Instalação

1. Baixe o `BethStudio-Setup.exe`.
2. Execute, escolha a pasta (a sugestão é `C:\Users\Public\BethStudio`) e clique em **Instalar**.
3. Abra pelo atalho ou pelo botão **Abrir** do instalador.

O instalador é portátil: sem registro do Windows e sem pastas escondidas. Atualizar com o host rodando não derruba seus terminais. Requisitos e detalhes em [Instalação](wiki/Installation.md).

## Compilar do código

```powershell
# host e CLI (Rust nightly, MSVC e Strawberry Perl no PATH)
cd upstream-wezterm
cargo +nightly build --release -p wezterm -p wezterm-mux-server

# Studio (Go 1.24+, Node.js com pnpm)
cd ..\bethstudio-web
.\build.ps1

# instalador
cd ..
.\pack-bethstudio-setup.cmd
```

Passo a passo, testes e dicas em [Compilar do código](wiki/Build-from-source.md).

## Segurança e privacidade

O Studio escuta só em `127.0.0.1`, numa porta aleatória, e exige um token em toda requisição. Nada sai do seu computador a menos que você ligue o acesso remoto (que usa um relé que você mesmo hospeda) ou use recursos que chamam provedores de IA. O que sai e quando está em [Segurança e privacidade](wiki/Security-and-privacy.md). Para reportar uma vulnerabilidade, veja [`SECURITY.md`](SECURITY.md).

## Base no WezTerm

O Beth Studio **nasceu do [WezTerm](https://github.com/wezterm/wezterm)** (Wez Furlong e colaboradores, licença MIT). O host, a ponte e o núcleo de emulação de terminal vêm de lá. O código-fonte do WezTerm usado fica em [`upstream-wezterm/`](upstream-wezterm/), com a base congelada num commit conhecido; cada alteração em arquivo existente está registrada em [`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md).

É um projeto **independente**: não é afiliado nem endossado por Wez Furlong ou pelo projeto WezTerm. Veja [Relação com o WezTerm](wiki/Relationship-with-WezTerm.md), [`docs/UPSTREAM.md`](docs/UPSTREAM.md) e [`NOTICE.md`](NOTICE.md).

## Como o projeto chegou aqui

A linha do tempo está em [`docs/HISTORY.md`](docs/HISTORY.md).

## Contribuir

Veja [`CONTRIBUTING.md`](CONTRIBUTING.md) e [`docs/HACKING.md`](docs/HACKING.md). Se o defeito também existe no WezTerm original, envie para o [projeto dele](https://github.com/wezterm/wezterm). Host, ponte, sessão e o Studio são daqui.

## Licença

**MIT** para todo o projeto, inclusive o app do celular, a mesma licença do WezTerm, de onde vem o host. Veja [`LICENSE.md`](LICENSE.md). O Beth Studio é um trabalho derivado do WezTerm, © Wez Furlong e colaboradores; os avisos originais foram mantidos. Quem redistribuir precisa manter o aviso de copyright e o texto da licença. As dependências de terceiros mantêm as licenças delas ([`docs/THIRD-PARTY-NOTICES.md`](docs/THIRD-PARTY-NOTICES.md)). Autor: Rodrigo.

## Agradecimentos

- **[Wez Furlong](https://github.com/wezterm)** e os colaboradores do WezTerm, a base de tudo.
- **[Terminator](https://gnome-terminator.org/)**, cuja grade de divisões inspirou a camada de mouse.
- **[Gogh](https://github.com/Gogh-Co/Gogh)**, o catálogo comunitário de temas.
- **[VS Code](https://github.com/microsoft/vscode)**, pelas convenções de tema e fonte.
- **Elizabeth**, que dá o nome.

Este projeto foi desenvolvido com a ajuda de agentes de programação com IA. O registro de engenharia de cada mudança está em [`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md).
