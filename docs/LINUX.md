# Beth Studio no Linux (modo servidor)

Atualizado: 2026-12-15.

No Linux o Beth Studio roda **sem janela e sem bandeja**. O host
(`bethstudio-host`) guarda os terminais, como no Windows e no Mac, e o Studio
(`bethstudio-web --server`) sobe e vigia o host. A página do Studio fica só em
`127.0.0.1` da máquina Linux. Para abrir de outro PC, use um túnel SSH.

Serve para um servidor sem tela (ou com tela que ninguém usa) que mantém
terminais e agentes (Claude Code, Codex...) rodando, e que você abre pelo
navegador de outro computador.

## O que precisa

- Linux x86_64 com systemd (testado no Debian forky/sid do server21).
- Para compilar: Go (1.24 ou mais novo), Node 20+ com `corepack` (ou `pnpm`), Rust
  **nightly** pelo rustup (`~/.cargo/bin/cargo`), `build-essential`,
  `libssl-dev`, `pkg-config`, `libfontconfig1-dev`. Nada de WebKit nem GTK: não há
  janela.
- **Não precisa de sudo** para instalar nem rodar. Só se o "linger" do usuário
  estiver desligado e você quiser que o serviço suba com o computador sem login
  (`sudo loginctl enable-linger $USER`; veja com
  `loginctl show-user $USER -p Linger`).
- Nenhuma porta nova no firewall: a página fica em `127.0.0.1` e o acesso é pelo
  SSH que já existe.

## Instalar

No próprio Linux, num clone do repositório:

```sh
git clone https://github.com/rodrigo-mcu/beth-studio.git
cd beth-studio
./install-bethstudio-linux.sh --ponte
```

O script:

1. compila a página (pnpm), o host e o CLI (cargo nightly, metade dos núcleos, com
   `nice`) e o Studio (Go, sem cgo);
2. instala `bethstudio-web`, `bethstudio` e `bethstudio-host` em
   `~/bethstudio/bin` (troca por cópia + `mv`, sem mexer no que está rodando);
3. grava `~/.config/systemd/user/bethstudio.service`, liga e (re)inicia o
   serviço;
4. com `--ponte`, liga a ponte de agentes e registra o servidor MCP `beth-ponte`
   no Claude Code do usuário (`claude mcp add --scope user`).

Opções: `--skip-frontend`, `--skip-rust` (reusa o que já compilou),
`--no-service`. Variáveis: `BETHSTUDIO_PREFIX` (padrão `~/bethstudio`),
`BETHSTUDIO_PORT` (padrão `47830`), `BETHSTUDIO_RUST_TOOLCHAIN`.

## Abrir o Studio de outro PC

1. No PC (Windows, Mac ou Linux), abra o túnel e deixe-o aberto:

   ```sh
   ssh -N -L 47830:127.0.0.1:47830 rodrigo@192.168.0.21
   ```

   Use a **mesma porta** dos dois lados: a página confere a origem
   (`http://127.0.0.1:47830`).

2. Pegue o endereço com o token (só o dono lê o arquivo):

   ```sh
   ssh rodrigo@192.168.0.21 cat ~/.config/bethstudio/studio-url
   ```

3. Abra esse endereço no navegador do PC. O token fica guardado em
   `~/.config/bethstudio/studio-token` (0600), então o endereço continua valendo
   depois de reiniciar o serviço ou o computador. Para trocar o token, apague o
   arquivo e reinicie o serviço.

Quem abre a página por esse túnel é "o PC" para o Studio: pode configurar tudo,
inclusive o celular. Não há tela no servidor, então o que abriria uma janela ali
(escolher pasta, salvar como, abrir no Explorer) responde que não há tela.

## Serviço

```sh
systemctl --user status bethstudio        # estado
journalctl --user -u bethstudio -f        # log do Studio (sem o token)
systemctl --user restart bethstudio       # reinicia só o Studio
```

- Parar ou reiniciar o serviço **não fecha os terminais**: o host continua
  (`KillMode=process`) e o Studio novo se liga a ele.
- Para encerrar o host e todos os terminais (o "Encerrar tudo" da bandeja do
  Windows): `touch ~/.config/bethstudio/host.quit`. Só faça isso de propósito.
- Para usar um host novo depois de atualizar, encerre o host como acima (os
  terminais fecham) e o Studio sobe o novo sozinho.

Arquivos: dados em `~/.config/bethstudio` (`host-life.log`, `events.log`,
`web-settings.json`, `secrets.dat` em 0600, `ponte.json`), log do Studio em
`~/.local/state/bethstudio-web/bethstudio-web.log`.

## Agentes e a ponte

Os agentes abertos nos terminais do Linux usam a ponte de agentes do Studio
daquele Linux:

- `ponte.json` (endereço e token, 0600) fica em `~/.config/bethstudio`;
- o Claude Code chama `~/bethstudio/bin/bethstudio-web ponte-mcp` (registro
  `beth-ponte`, feito pelo `--ponte` do instalador);
- os agentes daqui aparecem como lado `wsl` (o lado Linux da ponte) com o nome
  `wsl-<pasta>`, ou o nome da sessão do Claude (`/rename`);
- `ponte_agentes`, `ponte_enviar`, `ponte_aguardar` e `ponte_estado` funcionam
  entre os agentes **deste** Linux.

Conversar com agentes de **outros PCs** (o Windows do Rodrigo, o Mac) é a
ponte entre PCs na rede local (pareamento por código e permissões por
terminal): na página do Studio, **Configurações › Ponte entre PCs**. Libere no
firewall do Linux, se houver, a porta 47931/tcp e a 47931/udp só para a rede
local. A página **Configurações › Ponte de agentes** mostra o comando de
registro deste Linux para copiar.

Perfis do Claude com `CLAUDE_CONFIG_DIR` próprio (ex.: `claude1`, `claude2`)
precisam do registro em cada perfil:

```sh
CLAUDE_CONFIG_DIR=~/.claude-max1 claude mcp add --scope user beth-ponte -- ~/bethstudio/bin/bethstudio-web ponte-mcp
```

## O que não existe no Linux

Janela (webkit2gtk), bandeja, diálogos nativos, portas seriais, WSL, limites de
CPU e RAM por terminal, processos deixados pelos agentes e o "Reiniciar Beth
Studio" da bandeja. O Gerenciador de tarefas mostra memória, CPU, disco e os
processos do Beth Studio lidos do `/proc` (sem GPU).

## Cuidados

- Se `XDG_CONFIG_HOME` estiver definida, o host usa essa pasta, mas o CLI
  (`bethstudio cli`) procura o socket em `~/.config/bethstudio`. Deixe
  `XDG_CONFIG_HOME` sem definir (o serviço não define), ou igual a `~/.config`.
- Para testar sem tocar no host instalado, use outro `HOME` e
  `BETHSTUDIO_HOST_ID=<id>` (sem `XDG_CONFIG_HOME`, nem vazia) e outra porta
  (`--port`), e encerre o que abriu (`touch <HOME>/.config/bethstudio/hosts/<id>.quit`).
