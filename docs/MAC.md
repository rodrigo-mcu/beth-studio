# Beth Studio no Mac: ponte de agentes e ponte entre PCs

Guia curto para quem usa o Beth Studio no macOS (2026-12-15).

## 1. Atualizar e gerar o app

No clone do repositório:

```sh
git pull
./pack-bethstudio-macos.sh --install   # compila, gera o .app e o .dmg e copia para /Applications
```

Sem `--install`, arraste `dist/macos/Beth Studio.app` para a pasta
**Aplicativos**. Abra sempre de lá: aberto do Downloads ou de dentro do DMG,
o macOS roda uma cópia temporária e o registro da ponte não vale na próxima
abertura (o Studio recusa e avisa).

## 2. Ponte de agentes (os agentes deste Mac)

**Configurações › Ponte de agentes**:

1. **Ligar**.
2. Em **Falta configurar**, **Claude neste Mac › Registrar automaticamente**. O
   Studio roda, no Claude Code deste Mac:

   ```sh
   claude mcp add --scope user beth-ponte -- '/Applications/Beth Studio.app/Contents/MacOS/bethstudio-tool' ponte-mcp --lado mac
   ```

   (o mesmo comando aparece para copiar, em “Prefere fazer à mão?”). O Studio
   acha o `claude` instalado pelo instalador nativo (`~/.local/bin`), Homebrew,
   npm, nvm, bun ou volta, e guarda uma cópia do `~/.claude.json` antes.
3. Feche e abra de novo as sessões do Claude.

Os agentes do Mac aparecem como lado **mac** (nome `mac-<pasta>` ou o nome da
sessão). Para falar com um deles: `para="mac"` (se houver só um) ou o nome.
Em **Avançado** ficam **Ouvir sozinho** (o Claude parado acorda quando chega
mensagem), o registro (Verificar, Remover), os avisos e **Abrir e comandar
agentes**.

Perfis do Claude com `CLAUDE_CONFIG_DIR` próprio precisam do comando acima em
cada perfil (`CLAUDE_CONFIG_DIR=... claude mcp add ...`).

## 3. Ponte entre PCs (o Mac e o Windows do Rodrigo)

**Configurações › Ponte entre PCs**:

1. **Ligar**. Na primeira vez o macOS pergunta se o Beth Studio pode encontrar
   dispositivos na rede local: **Permitir** (se negou: Ajustes do Sistema ›
   Privacidade e Segurança › Rede Local › Beth Studio).
2. Com o firewall do macOS ligado, responda **Permitir** quando ele perguntar
   sobre conexões de entrada. **Como liberar** (no passo 1 ou em Avançado) diz
   se o firewall está ligado e o comando para liberar o app, se ele não
   perguntar. Depois de atualizar o app, o macOS pode perguntar de novo.
3. Parear: um PC clica **Mostrar código**, o outro escolhe o PC em **Procurar
   na rede** (ou digita `IP:porta`), digita o código e clica **Parear**; depois o
   contrário (**Confirmar**).
4. No cartão do PC pareado, ligue os terminais que o outro PC pode ver (nenhum
   vem liberado).

## Como funciona (para quem mexe no código)

- O Studio publica `~/Library/Application Support/bethstudio/ponte.json`
  (endereço `127.0.0.1` e token, modo 0600); o servidor MCP de cada Claude fala
  HTTP com o Studio por ele, como no Windows e no Linux.
- O servidor MCP é o `bethstudio-tool` de dentro do `.app` (o mesmo binário do
  Studio), com `ponte-mcp --lado mac`. Código: `bethstudio-web/ponte_mac.go`.
- A ponte entre PCs usa TCP 47931 (TLS 1.3, certificado dos dois lados) e UDP
  47931 para **Procurar na rede**. O `Info.plist` tem
  `NSLocalNetworkUsageDescription` (pack-bethstudio-macos.sh).
