# Architecture

Beth Studio is three programs and a set of terminals. The host owns the terminals, the bridge talks to the host, and the Studio puts everything on screen.

## Overview

```
 browser / WebView2 (React + xterm.js)
        |
        |  HTTP + WebSocket   (local only, random port, token)
        v
 bethstudio-web.exe  (Studio, Go)  -------- supervises / restarts --------+
        |                                                                 |
        |  line-delimited JSON (stdin / stdout)                           |
        v                                                                 v
 bethstudio.exe cli bridge  ------------ mux (socket) ------->  bethstudio-host.exe
        (bridge)                                               (owns the PTYs)
                                                                   |
                                                       ConPTY (OpenConsole.exe)
                                                                   |
                                                    PowerShell, cmd, WSL, agents...
```

Key points:

- Closing the Studio does not end any terminal. The shells live in the host.
- The bridge never talks to the Studio over the network: it is a child process, connected through standard input and output.
- The browser never talks directly to the bridge or to external providers. Every network call goes out from the Go code.
- There is a single host. The "one host per window" idea was tried and reverted (patch 0167).

## Responsibilities

| Executable | Package | What it does |
| --- | --- | --- |
| `bethstudio-host.exe` | Cargo `wezterm-mux-server` | Owns the terminals (PTYs). Outlives any window. Exits only when the user confirms **Encerrar tudo** (Quit everything). |
| `bethstudio.exe` | Cargo `wezterm` | The CLI and `cli bridge`, the Studio's only path to the host. See [CLI and API reference](CLI-and-API-reference). |
| `bethstudio-web.exe` | Go (`bethstudio-web/`) | The Studio. Serves the embedded React interface, opens the WebView2 window, starts the host if none is running, restarts the host after a crash, restores the terminals and handles the tray icon. |
| `bethstudio-tool.exe` | Go (same package) | Console build of the Studio, used as a tool terminal (SSH and serial) inside a host terminal. |
| `BethStudio-Setup.exe` | Cargo `bethstudio-setup` | Installer and updater (Win32 window with the embedded zstd package). See [Installation](Installation). |
| `bethstudio-proxy` | Go (`bethstudio-web/cmd/bethstudio-proxy`) | Optional Linux program for access from the phone and from a remote browser. See [Phone and remote access](Phone-and-remote-access). |

The Studio supervises the host (starts it, restarts it at most 3 times in 10 minutes), but never stops it on its own. Details in [Persistent host and restore](Persistent-host-and-restore) and [Tray and supervision](Tray-and-supervision).

## Path of a keystroke

```
key in xterm.js (WebView2)
  -> Studio (WebSocket)
  -> bridge (JSON line: send or paste)
  -> mux client -> host
  -> terminal (writes to the PTY; output goes through the escape parser)
  -> terminal screen
  -> bridge "screen" event -> Studio -> WebSocket -> xterm.js
```

## Bridge protocol

The bridge (`bethstudio cli bridge`) is a long-running mux client. Each input line is a JSON request; each output line is a JSON event. It always connects to the host. If the connection to the host drops, the bridge exits with a non-zero code and the Studio starts a new one.

- Requests (field `op`): `list`, `watch`, `send`, `paste`, `scroll`, `scrollback`, `palette`, `resize`, `kill`, `separate`, `shells`, `spawn`, `spawn_tool`.
- Events (field `ev`): `list`, `screen`, `error`, `pane_gone`, `separated`, `shells`, `spawned`, `scrollback`, `agent`.
- The `screen` event carries the terminal as an SGR snapshot. The `text` field is the visible screen as SGR sequences, with lines separated by CRLF and no trailing line break. To draw it: write `ESC[H ESC[2J` plus `text`, then position the cursor. A `screen` is sent only when the terminal changed.
- Other `screen` fields: `pane_id`, `cols`, `rows`, `cursor_x`, `cursor_y`, `cursor_visible`, `offset` (scroll position shown) and `scrollback` (lines above the screen).

The full list, with fields, is in [CLI and API reference](CLI-and-API-reference).

## Strategy: frozen base plus delta

The WezTerm code that Beth Studio builds is copied into `upstream-wezterm/`. New code lives mostly in the `wtinator` crate. Every edit to a file that already existed in WezTerm is a numbered, documented patch. See [Relationship with WezTerm](Relationship-with-WezTerm).

## Repository folders

| Path | What it is |
| --- | --- |
| `upstream-wezterm/` | The WezTerm tree (copied) plus the Beth Studio delta. Root of the Cargo workspace. |
| `upstream-wezterm/wtinator/` | The delta crate (historical name, kept). |
| `upstream-wezterm/wezterm/` | The CLI and the bridge (`bethstudio.exe`). |
| `upstream-wezterm/wezterm-mux-server/` | The host (`bethstudio-host.exe`). |
| `upstream-wezterm/bethstudio-setup/` | The installer. |
| `upstream-wezterm/PATCHES.md` and `patches/` | Index and notes for each patch. |
| `bethstudio-web/` | The Studio: Go backend, `frontend/` (React), `cmd/bethstudio-proxy`, `tools/`. |
| `bethstudio-mobile/` | Expo app for iOS and Android: a thin shell (WebView on the phone web app, native recording, send queue, secure storage). On TestFlight for iOS since 2026-12-10. |
| `docs/` | Architecture, configuration, history and specification documents. |
| `dist/` | Packager output (`BethStudio-Setup.exe`). |

## Modules left in wtinator

After the native window was removed (patch 0198), `wtinator` keeps only what the host and the bridge use:

`agent_wait`, `config_lua`, `default_theme`, `echo_latency`, `groups`, `host`, `notify`, `notify_ipc`, `pane_cmd`, `session`, `shells`, `taskbar_icon`, `theme_download`, `vscode_theme` and `window_geom`.

## See also

- [Home](Home)
- [Build from source](Build-from-source)
- [Security and privacy](Security-and-privacy)
