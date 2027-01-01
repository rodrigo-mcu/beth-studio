# Installation

Beth Studio installs from a single file, `BethStudio-Setup.exe`. The installation is portable: everything goes into one visible folder, with no Windows registry entries and no hidden folders.

## Requirements

- Windows 10 or 11. This page covers Windows; for macOS and Linux see the [FAQ](FAQ).
- Microsoft Edge **WebView2 Runtime**. It ships with Windows 11 and current Windows 10. The Studio uses WebView2 to draw its window.
- To build from source, see [Build from source](Build-from-source).

If WebView2 is missing, the Studio shows a message asking you to install it. It can also be started with `--no-window` and used from a browser (see [CLI and API reference](CLI-and-API-reference)).

## Install with BethStudio-Setup.exe

1. Double-click `BethStudio-Setup.exe`. The installer is a native Windows window (it does not use WebView).
2. Under **Pasta** (Folder), check the destination. The suggestion is the machine's Public folder, usually `C:\Users\Public\BethStudio`. Click **Procurar…** (Browse…) to choose another one.
3. Leave **Criar atalhos na Área de Trabalho e no Menu Iniciar** (Create shortcuts on the Desktop and in the Start Menu) checked if you want the shortcuts. It is checked by default.
4. **Encerrar tudo antes de instalar (fecha o Beth Studio e todos os terminais)** (Shut everything down before installing (closes Beth Studio and all terminals)) is unchecked by default. Check it only if you want the installation to close everything and update the host too. The installer asks for confirmation first (OK or Cancel), because everything running in the terminals will be lost.
5. Click **Instalar** (Install). If an installation already exists in the folder, the button is called **Atualizar** (Update).
6. When it finishes, click **Abrir** (Open) to start Beth Studio. **Abrir** only works if the folder already contains `bethstudio-web.exe`.

> Suggested screenshot: the installer window with the folder, the two checkboxes and the Abrir and Instalar buttons.

The text in the window itself sums up the policy: the files stay in that folder only, and the installer does not write to the registry or use AppData or hidden folders.

## What gets installed

The installer extracts these files into the chosen folder:

| File | Purpose |
| --- | --- |
| `bethstudio-web.exe` | The Studio (Go + React in WebView2). This is the program you open. |
| `bethstudio-host.exe` | The persistent host. It owns every terminal. |
| `bethstudio.exe` | The CLI and the bridge (`cli bridge`) between the Studio and the host. |
| `bethstudio-tool.exe` | Tool terminals (SSH and serial) that the host creates. |
| `OpenConsole.exe` and `conpty.dll` | Bundled ConPTY, used by the host. |
| `LICENSE.md` and `NOTICE.md` | License and attribution to WezTerm. |

The shortcuts (`BethStudio.lnk`) always point to `bethstudio-web.exe`.

## Where data and logs are stored

| What | Where |
| --- | --- |
| User data (session, themes, favorites, Studio settings, notes, terminal recipe) | `%APPDATA%\bethstudio\` |
| Host life log (starts, stops, who asked) | `%APPDATA%\bethstudio\host-life.log` |
| Studio log | `%LOCALAPPDATA%\bethstudio-web\bethstudio-web.log` |
| AI provider keys (encrypted with DPAPI) | `%APPDATA%\bethstudio\secrets.dat` |

If a terminal disappeared, read `host-life.log` first. A stop with `requester UNKNOWN` came from outside Beth Studio.

For more on what is stored and what leaves your machine, see [Security and privacy](Security-and-privacy) and [Persistent host and restore](Persistent-host-and-restore).

## Updating without losing terminals

Terminals, agents and WSL sessions live in `bethstudio-host.exe`. Stopping the host loses all of them. So:

- If you update only the interface, the host and the terminals keep running.
- If the host executable changed and terminals are running, the installer asks:
  - **Sim** (Yes): stops the hosts and updates everything (the terminals are closed).
  - **Não** (No): updates only the interface. The hosts and terminals keep running.
  - **Cancelar** (Cancel): does not update.
- While the host is running, the new executable is saved as `bethstudio-host.exe.new` and takes effect the next time the host starts. To apply it, choose **Encerrar tudo** (Shut everything down) in the tray and open Beth Studio again (see [Tray and supervision](Tray-and-supervision)).
- **Encerrar tudo antes de instalar** does the full path: it closes the interface first, then each host (first through the quit event, then by force after 10 seconds).

In short: nothing closes your terminals unless you ask. Only the **Encerrar tudo** option (in the installer or in the tray) does that, and always after a confirmation.

## Checking for updates

In **Configurações → Sobre** (Settings → About), the **Verificar atualização** (Check for update) button looks at the latest version published on [bethstudio.dev](https://bethstudio.dev/). (Version 0.8.0 and earlier look at GitHub.) The check is manual: the Studio does not keep asking on its own. If there is no newer version, it says so. If the internet fails or the site does not answer, the message appears on the same screen and the rest of the Studio is unaffected.

When a newer version exists, you choose what to do. Nothing is installed before you choose.

- **Instalar só a interface** (Install only the interface) downloads the screen package, checks the SHA-256 checksum published with the release and replaces the interface. The Studio, the host and the terminals keep running. Then **Recarregar interface** (Reload interface), or F5, shows the new screen. If that interface needs a newer Studio, it is not applied and the notice says so.
- **Baixar o instalador (Studio e host)** (Download the installer (Studio and host)) saves `BethStudio-Setup.exe` to a folder of yours after checking the checksum. Beth Studio shows the path. **Mostrar na pasta** (Show in folder) opens that folder. **Abrir o instalador** (Open the installer) only runs after you confirm again. The Studio does not check **Encerrar tudo**: that box starts unchecked. If you check it in the installer, the host stops and open terminals will be lost.

In read-only mode, and when the Studio is opened through the remote browser, the screen only says that a new version exists. There is no install button. The phone page does not have this check.

The check does not send your account, name or anything you type. It is an anonymous request to the Beth Studio site.

## Uninstalling

There is no uninstaller. Since the installation is portable, remove it by hand:

1. If you want to keep the terminals, do nothing yet. To really quit, use **Encerrar tudo** in the tray and confirm.
2. Delete the installation folder (for example `C:\Users\Public\BethStudio`).
3. Delete the `BethStudio.lnk` shortcuts from the Desktop and the Start Menu, if you created them.
4. If you also want to delete your data, delete `%APPDATA%\bethstudio\` and `%LOCALAPPDATA%\bethstudio-web\`.

## Useful environment variables

| Variable | Effect |
| --- | --- |
| `BETHSTUDIO_DATA_DIR` | Changes the Studio's data folder (the tests use a copy). |
| `BETHSTUDIO_EXE` | Path of the `bethstudio.exe` the Studio uses as the bridge. |
| `BETHSTUDIO_HOST_ID` | Gives the host its own identifier (separate mutex, quit event and files). Used in isolated tests. |
| `BETHSTUDIO_HOST_EXE` | Path of a hand-picked host (integration tests). |
| `APPDATA` | Sets the data folder. The host socket path must stay under 108 characters. |

These variables exist mostly for testing and development. In normal use you need none of them.

## Next steps

- [Home](Home)
- [Terminals and tabs](Terminals-and-tabs)
- [Build from source](Build-from-source)
