# Beth Studio

**Beth Studio** is a mouse-first terminal for Windows. Your terminals, AI agents and WSL sessions live in a process that keeps running when you close a window, and the interface (tabs, splits, files, databases, SSH, voice) runs on top of it.

This wiki is the user and developer manual. The app's interface is currently in Brazilian Portuguese; an English interface is planned. UI labels in this wiki are quoted exactly as they appear in the app, with the English meaning in parentheses.

## Start here

1. [Install](Installation) it with `BethStudio-Setup.exe`.
2. Open the Studio and create your first terminal: [Terminals and tabs](Terminals-and-tabs).
3. Read about everything else it does in the sections below.

Common questions are answered in the [FAQ](FAQ).

## The idea in three sentences

- A **host** (`bethstudio-host.exe`) owns the terminals. The Studio only shows what the host has.
- Closing the Studio, freezing the interface or restarting it **does not kill** any terminal.
- If the host itself crashes, the Studio starts a new one and **recreates the terminals** in the same tabs and folders.

## What Beth Studio does

**Terminals**

- [Terminals and tabs](Terminals-and-tabs): tabs, splits, search, views by layout, host, type or folder.
- [Detached terminal](Detached-terminal): a terminal in its own window, on any monitor, and back into the tabs by dragging.
- [Themes and fonts](Themes-and-fonts): Gogh and VS Code themes, favorites, per-terminal font and theme.

**Work around the terminal**

- [Files, notes and clipboard](Files-notes-and-clipboard): editor, notes, preview, pasting files and images.
- [SSH, serial and SFTP](SSH-serial-and-SFTP): saved hosts, serial ports and the SFTP window.
- [Agents and voice](Agents-and-voice): "agent waiting" alerts, voice dictation, AI providers and usage, and optional agent roles, isolated tasks, the agent bridge, hibernation, the agent chat, the Claude Studio with its Router, and agent groups.
- [Database](Database): PostgreSQL, MySQL/MariaDB, SQL Server and SQLite.
- [System monitor](System-monitor): CPU, memory, GPU, disk and per-terminal usage.

**Reliability**

- [Persistent host and restore](Persistent-host-and-restore)
- [WSL](WSL): startup that waits for the distro and the folder.
- [Tray and supervision](Tray-and-supervision)

**Away from the PC**

- [Phone and remote access](Phone-and-remote-access)
- [Security and privacy](Security-and-privacy)

**For developers**

- [Architecture](Architecture)
- [CLI and API reference](CLI-and-API-reference)
- [Build from source](Build-from-source)
- [Relationship with WezTerm](Relationship-with-WezTerm)

## Project

- Open source, MIT license; free at home and at work. Site and download: [bethstudio.dev](https://bethstudio.dev/).
- The project started from [WezTerm](https://github.com/wezterm/wezterm) and is independent of it.
- Full feature list: `FEATURES.md` in the repository root.
- History and decisions: `docs/HISTORY.md`.
