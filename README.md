# Beth Studio

**Site and download:** [bethstudio.dev](https://bethstudio.dev/) (English) · [Português](https://bethstudio.dev/pt/) · [README em português](README.pt-BR.md)

> **Open source, MIT.** The PC program and the phone web page are free. The iOS and Android app is open too: the ready-made app in the store is paid, and anyone can [build their own](bethstudio-mobile/README.md).

**Beth Studio** is a Windows terminal for people who work with many terminals at once and don't want to lose them when the interface freezes. A persistent host owns the terminals, the AI agents and the WSL sessions. The interface (tabs, splits, files, database, SSH, voice) is only a layer on top, and it is designed for the mouse.

Beth Studio is more than a terminal. It is a workspace: the terminal, an editor, a database client, SSH/serial/SFTP, and access from a browser or a phone, all in one program.

> **Language.** The Beth Studio interface is currently in Brazilian Portuguese; an English interface is planned. Menu names below are shown as they appear in the app, with the English meaning in parentheses.

## Why it exists

In many terminals, the terminals and the graphical interface live in the same process. When the interface freezes or slows down, the terminals die with it and you lose whatever was running. In the author's experience, the problem is almost always the interface, not the console. Beth Studio keeps the two apart.

- **Terminals that survive.** A persistent host (`bethstudio-host.exe`) owns every terminal. Closing the Studio, or the interface freezing or restarting, does not kill your shells, agents or WSL sessions.
- **An interface you can replace at any time.** A new version of the interface goes in with **Configurações > Sobre > Recarregar interface** (Settings > About > Reload interface), without restarting the Studio and without touching `bethstudio-host.exe`: the host keeps running and your terminals and agents stay alive. Each release includes `BethStudio-ui-<version>.zip` with only the interface. Updating with the installer while the host is running does not take your terminals down either.
- **Built for many terminals.** The author uses Beth Studio every day with about 35 terminals open at once: WSL2 and PowerShell sessions, several AI agents and long builds. In the author's experience, typing stays smooth in that setup. This is real use of the project, not a benchmark with published measurements.
- **Built-in task manager.** Shows the computer's CPU, memory, GPU and disk, and what each terminal uses, separating the host, the interface and the processes running inside the terminals. It tells you whether the load is in the interface or in the programs you run. See [System monitor](wiki/System-monitor.md).
- **Recovers on its own.** If the host itself crashes, the Studio starts a new one and recreates the terminals in the same tabs and folders.
- **Images and files reach the agent.** Copy an image (Print Screen, "copy image") or a file in Explorer and paste it into the terminal: the Studio saves a file and pastes its path, so the agent can open it. Images arrive as `![image](path)`. In a WSL terminal the path is already rewritten from `C:\…` to `/mnt/c/…`. Dropping the file on the terminal does the same. See [Files, notes and clipboard](wiki/Files-notes-and-clipboard.md).
- **Mouse first.** New tab, split, theme, font, detach into a window: you do all of it by clicking, with no config file and no shortcuts to memorize.
- **One interface.** The Studio (Go + React in WebView2) is the only interface. The native window that existed before has been removed.

## What you can do

| Area | What it has | Details |
| --- | --- | --- |
| Terminals | Tabs, splits, search, views by layout, host, type or folder | [Terminals and tabs](wiki/Terminals-and-tabs.md) |
| Windows | Detach a terminal into its own window (on another monitor too) and drag it back | [Detached terminal](wiki/Detached-terminal.md) |
| Appearance | Themes (Gogh, VS Code), fonts, theme and font per terminal | [Themes and fonts](wiki/Themes-and-fonts.md) |
| Files | Text and Markdown editor, notes, preview, paste a file from Explorer | [Files, notes and clipboard](wiki/Files-notes-and-clipboard.md) |
| Resilience | Persistent host, supervision, restore after a crash | [Persistent host and restore](wiki/Persistent-host-and-restore.md) |
| WSL | Smart start: waits for the distro and the mounted folder | [WSL](wiki/WSL.md) |
| Tray | Its own icon, system menu, "Encerrar tudo" (Quit everything) with confirmation | [Tray and supervision](wiki/Tray-and-supervision.md) |
| Connections | SSH, serial ports and an SFTP window | [SSH, serial and SFTP](wiki/SSH-serial-and-SFTP.md) |
| Agents and voice | Notice when an agent is waiting, voice dictation with optional correction | [Agents and voice](wiki/Agents-and-voice.md) |
| Claude Studio | Change the API provider of a separate Claude Code with the session open, with usage and balance per provider; optional Beth Studio Router with models by name, a queue of providers, automatic switching and statistics | [Agents and voice](wiki/Agents-and-voice.md#claude-studio-another-api-provider) |
| Agent sessions | Search a text in all Claude Code sessions, agent chat (Claude, Codex and OpenCode), bridge between agents | [Agents and voice](wiki/Agents-and-voice.md#searching-the-sessions) |
| Agent groups | Reopen together the Claude Code agents that work on the same thing, and see them on a map (PC only) | [Agents and voice](wiki/Agents-and-voice.md#agent-groups) |
| Database | PostgreSQL, MySQL/MariaDB, SQL Server and SQLite | [Database](wiki/Database.md) |
| Remote | The Studio in a browser and a dedicated page for the phone | [Phone and remote access](wiki/Phone-and-remote-access.md) |
| System | Task manager with CPU, memory, GPU, disk and per-terminal usage | [System monitor](wiki/System-monitor.md) |

The complete, up-to-date list is in [`FEATURES.md`](FEATURES.md). The step-by-step manual is in the [wiki](wiki/Home.md).

## How the pieces fit together

```
 Studio (bethstudio-web.exe)           Go + React/xterm.js in WebView2
        │  HTTP + WebSocket (127.0.0.1 only, with a token)
        ▼
 Bridge (bethstudio.exe cli bridge)    JSON lines; the terminal arrives as a "snapshot"
        │
        ▼
 Host (bethstudio-host.exe)            owns the terminals (PTYs); outlives the Studio
        │
        ▼
 Shells: PowerShell, cmd, WSL, Git Bash, SSH, serial…
```

Details in [Architecture](wiki/Architecture.md).

## Download

On [bethstudio.dev](https://bethstudio.dev/#download), download:

- **`BethStudio-Setup.exe`**: a single-file installer (recommended).
- **`BethStudio-<version>-windows-x64.zip`**: the portable version; unzip it and open `bethstudio-web.exe`.

Verify the file with `SHA256SUMS.txt`. Requires Windows 10 or 11.

> **macOS and Linux.** **macOS** (Apple Silicon, macOS 14 or later) has a `.dmg` on the site. It is newer and less tested than the Windows version. It is signed by MCU and notarized by Apple. **Linux** is planned, with no date. Details in the [FAQ](wiki/FAQ.md).

Help and project limits: [`SUPPORT.md`](SUPPORT.md). To build a release yourself: [`RELEASING.md`](RELEASING.md).

## Installation

1. Download `BethStudio-Setup.exe`.
2. Run it, choose the folder (the suggested one is `C:\Users\Public\BethStudio`) and click **Instalar** (Install).
3. Open it from the shortcut or with the installer's **Abrir** (Open) button.

The installer is portable: no Windows registry entries and no hidden folders. Updating while the host is running does not take your terminals down. Requirements and details in [Installation](wiki/Installation.md).

## Build from source

```powershell
# host and CLI (Rust nightly, MSVC and Strawberry Perl on PATH)
cd upstream-wezterm
cargo +nightly build --release -p wezterm -p wezterm-mux-server

# Studio (Go 1.24+, Node.js with pnpm)
cd ..\bethstudio-web
.\build.ps1

# installer
cd ..
.\pack-bethstudio-setup.cmd
```

Step by step, tests and tips in [Build from source](wiki/Build-from-source.md).

## Security and privacy

The Studio listens only on `127.0.0.1`, on a random port, and requires a token on every request. Nothing leaves your computer unless you turn on remote access (through a Cloudflare Tunnel on your own domain, or a relay you host yourself) or use features that call AI providers. What leaves, and when, is described in [Security and privacy](wiki/Security-and-privacy.md). To report a vulnerability, see [`SECURITY.md`](SECURITY.md).

## Based on WezTerm

Beth Studio **started from [WezTerm](https://github.com/wezterm/wezterm)** (Wez Furlong and contributors, MIT license). The host, the bridge and the terminal emulation core come from there. The WezTerm source code it uses is in [`upstream-wezterm/`](upstream-wezterm/), with the base frozen at a known commit; every change to an existing file is recorded in [`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md).

It is an **independent** project: it is not affiliated with or endorsed by Wez Furlong or the WezTerm project. See [Relationship with WezTerm](wiki/Relationship-with-WezTerm.md), [`docs/UPSTREAM.md`](docs/UPSTREAM.md) and [`NOTICE.md`](NOTICE.md).

## How the project got here

The timeline is in [`docs/HISTORY.md`](docs/HISTORY.md).

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`docs/HACKING.md`](docs/HACKING.md). If the bug also exists in the original WezTerm, report it to [that project](https://github.com/wezterm/wezterm). The host, the bridge, the session and the Studio belong here.

## License

**MIT** for the whole project, including the phone app, the same license as WezTerm, where the host comes from. See [`LICENSE.md`](LICENSE.md). Beth Studio is a derivative work of WezTerm, © Wez Furlong and contributors; the original notices have been kept. Anyone who redistributes it must keep the copyright notice and the license text. Third-party dependencies keep their own licenses ([`docs/THIRD-PARTY-NOTICES.md`](docs/THIRD-PARTY-NOTICES.md)). Author: Rodrigo.

## Acknowledgements

- **[Wez Furlong](https://github.com/wezterm)** and the WezTerm contributors, the foundation of everything.
- **[Terminator](https://gnome-terminator.org/)**, whose split grid inspired the mouse layer.
- **[Gogh](https://github.com/Gogh-Co/Gogh)**, the community theme catalog.
- **[VS Code](https://github.com/microsoft/vscode)**, for its theme and font conventions.
- **Elizabeth**, who gives the project its name.

This project was developed with the help of AI coding agents. The engineering record of each change is in [`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md).
