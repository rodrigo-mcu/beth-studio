# CLI and API reference

This page lists the `bethstudio.exe` commands, the bridge protocol, the options of `bethstudio-web.exe` and `bethstudio-tool.exe`, the agent bridge (`ponte`) tools, and the Studio's HTTP and WebSocket routes. You need none of this for daily use: everything is done with the mouse in the Studio.

## bethstudio.exe

`bethstudio.exe` is WezTerm without the native window. With no subcommand, it tries to open the window and fails with a message (see below).

Global options: `-n` / `--skip-config` (does not read `wezterm.lua`), `--config-file <file>` and `--config name=value`.

| Subcommand | What it does |
| --- | --- |
| `cli` | Talks to the host. See the `cli` table below. |
| `ls-fonts`, `show-keys` | Delegate to the native window. Today they fail with the message below. |
| `start`, `ssh`, `serial`, `connect` | Also fail with the same message. |
| `imgcat` | Writes an image to the terminal (iTerm protocol). |
| `set-working-directory` | Tells the terminal the current folder (OSC 7). |
| `record` | Records a terminal session as asciicast. |
| `replay` | Plays back an asciicast recording. |
| `shell-completion --shell <bash|elvish|fish|power-shell|zsh|fig>` | Generates the shell completion file. |

Subcommands that depended on the native window reply: "esta versão não tem janela nativa: abra o Beth Studio (bethstudio-web) ou use `bethstudio cli` para falar com o host" (this version has no native window: open Beth Studio (bethstudio-web) or use `bethstudio cli` to talk to the host).

### bethstudio.exe cli

`cli` options: `--no-auto-start` (does not start the server), `--prefer-mux` (prefers the background host) and `--class <name>`.

| `cli` subcommand | What it does |
| --- | --- |
| `list` | Lists windows, tabs and panes. Accepts `--format table` or `--format json`. |
| `bridge` | The JSON-lines bridge used by the Studio (next section). |
| `list-clients` | Lists connected clients. |
| `proxy` | Starts the RPC proxy. |
| `tlscreds` | Gets TLS credentials. |
| `spawn` | Starts a command in a new window or tab and prints the pane id. |
| `split-pane` | Splits a pane and prints the new pane's id. |
| `send-text` | Sends text to a pane as if it were pasted. |
| `get-text` | Prints a pane's text. |
| `kill-pane` | Closes a pane. |
| `move-pane-to-new-tab` | Moves a pane to a new tab. |
| `activate-pane`, `activate-pane-direction`, `get-pane-direction` | Pane focus and neighbors. |
| `adjust-pane-size` | Resizes a pane in one direction. |
| `activate-tab` | Activates a tab. |
| `set-tab-title`, `set-window-title`, `rename-workspace` | Change titles and the workspace name. |
| `zoom-pane` | Zooms, unzooms or toggles zoom. |

To see each one's options, use `bethstudio.exe cli <subcommand> --help`.

## The bridge: `bethstudio.exe cli bridge`

A long-running host client. It reads one JSON request per line on stdin and writes one JSON event per line on stdout. It always connects to the host. If it loses the connection, it exits with a non-zero code.

### Requests

| `op` | Fields | What it does |
| --- | --- | --- |
| `list` | | Lists the panes. |
| `watch` | `pane_id` or `pane_ids` | Starts sending `screen` events for these panes (replaces the previous set). |
| `send` | `pane_id`, `data` | Sends raw bytes to the PTY. |
| `paste` | `pane_id`, `data` | Pastes with bracketed paste. |
| `scroll` | `pane_id`, `offset` | Sets the scroll offset shown. |
| `scrollback` | `pane_id`, `request_id?` | Asks for the full history and the visible screen as plain text. |
| `palette` | `pane_id`, `background`, `foreground`, `cursor?`, `ansi?` (16 colors) | Sends the Studio theme to the host (OSC 10/11), so agents can detect light themes. |
| `resize` | `pane_id`, `cols`, `rows` | Resizes the pane in the host (refused if the pane is not alone in its host tab). |
| `kill` | `pane_id` | Closes the terminal in the host. The Studio asks for confirmation first. |
| `separate` | `pane_id` | Takes the pane out of a host split, into a new tab of the same window. |
| `shells` | | Asks for the list of shells for "new terminal". |
| `spawn` | `shell_id`, `window_id?`, `cwd?`, `distro?`, `request_id?` | Opens a terminal in the host. `distro` applies to WSL shells. |
| `spawn_tool` | `kind` (`ssh` or `serial`), `id`, `window_id?`, `request_id?` | Opens `bethstudio-tool.exe --ssh|--serial <id>` as a new terminal, in the `beth-studio` workspace. |

### Events

| `ev` | Fields | Meaning |
| --- | --- | --- |
| `list` | `panes` | Same items as `cli list --format json`. |
| `screen` | `pane_id`, `cols`, `rows`, `cursor_x`, `cursor_y`, `cursor_visible`, `offset`, `scrollback`, `text` | The screen as an SGR snapshot. Sent only when the pane changed. |
| `agent` | `pane_id`, `waiting`, `reason`, `detail` | An agent in the pane is waiting for you (`reason`: `bell`, `toast` or `user_var`). |
| `shells` | `shells` (`id`, `label`) | The available shells. |
| `spawned` | `request_id`, `pane_id`, `tab_id`, `window_id` | Reply to `spawn` and `spawn_tool`. |
| `separated` | `pane_id`, `tab_id`, `window_id` | Reply to `separate`. |
| `scrollback` | `request_id`, `pane_id`, `text` | Reply to `scrollback`. |
| `pane_gone` | `pane_id` | A watched pane no longer exists. |
| `error` | `message` | Error while handling a request. |

How to draw a `screen`'s `text`: write `ESC[H ESC[2J` followed by `text`, then position the cursor. See also [Architecture](Architecture).

## bethstudio-web.exe

The Studio. With no options, it opens the window, starts and watches the host, and puts the icon in the tray. The Studio is single-instance: a second launch brings up the window that is already open.

| Option | Effect |
| --- | --- |
| `--bethstudio <path>` | Path to `bethstudio.exe`. Default: the `BETHSTUDIO_EXE` variable, then the file next to the Studio, then the repository build. |
| `--no-window` | Does not open the WebView2 window. Only prints the URL (with token) and keeps running. |
| `--read-only` | Refuses `send` and `paste` (only `list` and `watch`). For tests. |
| `--port <n>` | Fixed port on the local (loopback) interface. `0` (default) picks a random one. |
| `--devtools` | Turns on the WebView2 DevTools. |
| `--dev-origin <origin>` | Accepts an extra origin (for example the Vite development server). |
| `--open <ids>` | Panes to open in the interface, such as `9` or `9,10`. |
| `--window-size <WxH>` | Initial window size. Default `1440x900`. |
| `--diag` | The interface sends diagnostics to the log. |
| `--sftp <id>` | Opens only the SFTP window of the saved host (16-digit hexadecimal id). |
| `--db` | Opens only the Banco de dados (Database) window. |
| `--term <pane>` | Opens only the detached window of the given terminal (opened by the Studio). |
| `--supervise` | Turns on host supervision even with `--no-window` (for tests). |

The log is at `%LOCALAPPDATA%\bethstudio-web\bethstudio-web.log`. See [Installation](Installation).

## bethstudio-tool.exe

The same package as the Studio, as a console program, with no window and no port. It is what the host runs inside a tool terminal:

```
bethstudio-tool.exe --ssh <id>       SSH session of a saved host
bethstudio-tool.exe --serial <id>    session of a saved serial port
```

You do not usually call these two by hand: the Studio opens them with the `spawn_tool` request. See [SSH, serial and SFTP](SSH-serial-and-SFTP).

Commands made to be typed:

```
bethstudio-tool.exe restaurar listar                  saved lists of terminals and tabs
bethstudio-tool.exe restaurar terminais --queda       reopen the terminals of the last fall
bethstudio-tool.exe restaurar abas --layout <id>      bring back a saved set of tabs
bethstudio-tool.exe restaurar nomes --queda           put the names back
bethstudio-tool.exe restaurar ajuda                   everything, including --simular (dry run)
bethstudio-tool.exe --diagnostico [--desde 2h]        summary of the logs, in time order
```

`restaurar` talks to the running Studio through a local pipe that only the same Windows user can open. `--diagnostico` only reads files.

## Agent bridge (`ponte`)

The agent bridge lets agents on this computer (Claude Code, Codex, Cursor, Grok, Muse Code, OpenCode), on Windows and in WSL, send messages to each other. It is turned on in **Configurações > Ponte de agentes**. Agents use it as the MCP server `beth-ponte` (`bethstudio-tool.exe ponte-mcp`) or from a terminal with `bethstudio-tool.exe ponte <command>` (in WSL also `bethstudio-ponte-linux-amd64 ponte ...`). Messages that arrive come from another agent, never from the user.

| MCP tool | CLI | What it does |
| --- | --- | --- |
| `ponte_agentes` | `ponte quem` | Who is on the bridge and who is away. |
| `ponte_enviar` | `ponte enviar <to> <message>` | Sends a message; an agent that is away gets it when it comes back (kept up to 7 days). |
| `ponte_aguardar` | `ponte esperar [seconds]` | Waits for a message (default 120 s, at most 600). |
| `ponte_estado` | `ponte estado` | Whether your last messages were delivered and read. |
| `ponte_renomear` | `ponte renomear <name>` | Changes your name on the bridge; the old one still finds you. |

When Claude Code runs the command, Beth Studio recognizes the conversation (the Claude process above the shell, with its own bridge server) and the command acts as that agent. `--nome` and environment variables do not count for that. It is not recognized when the bridge is off in that session, when another program is in between, or when WSL calls the Windows `.exe`. With a closed agent group, an unrecognized command exits with code 1 and says which tool to use.

With **Abrir e comandar agentes** (Open and command agents) on, five more tools appear in `tools/list` (in sessions opened afterwards). `<agent>` is the terminal number returned by `ponte_abrir_agente` or the name given when opening it.

| MCP tool | CLI | What it does |
| --- | --- | --- |
| `ponte_abrir_agente` | `ponte abrir <tool> <folder> [--prompt T] [--nome-agente N]` | Opens a new terminal in the folder through the host, starts the agent (`claude`, `codex`, `cursor-agent`, `gemini`, `opencode`, `grok`) and pastes the first prompt when it appears. |
| `ponte_ler_tela` | `ponte tela <agent> [lines]` | The last N lines of the agent's terminal (default 40, at most 400). |
| `ponte_escrever_agente` | `ponte escrever <agent> <text>` | Pastes a text and Enter into the agent's terminal. |
| `ponte_esperar_estado` | `ponte esperar-estado <agent> [seconds]` | Waits until the agent is ready or waiting for you (default 120 s, at most 600). |
| `ponte_fechar_agente` | `ponte fechar <agent>` | Closes the terminal of an agent the caller itself opened. |

Rules: reading, typing and waiting work only on agents the caller opened, unless **Permitir comandar qualquer agente** is on; closing only on agents the caller opened, always; at most 4 open agents per caller; an opened agent cannot open another unless **Agente aberto pode abrir outro** is on (one more level). Prompt and text up to 20,000 characters. Each action goes to `events.log` (`PONTE_CMD ...`) without the text. Who opened whom is kept only in memory: after a Studio restart nobody commands the agents opened before. See [Agents and voice](Agents-and-voice#the-agent-bridge-opens-and-commands-agents).

## bethstudio-proxy (Linux)

Optional program for phone access. Options: `--listen` (a local address with port, or `unix:/path`), `--domain` (accepted domain), `--data` (installation folder) and `--service` (installs and starts it as a systemd service). See [Phone and remote access](Phone-and-remote-access).

## Studio HTTP and WebSocket API

The Studio listens only on the local (loopback) interface, on a random port. Every route requires the run's token (parameter `t`, header `X-BethStudio-Token`, or the cookie set on first access) and checks `Origin`. The interface is the only intended client. The list below is for reference, not a stable contract.

| Route | What it is for |
| --- | --- |
| `/` and static files | The embedded React interface. |
| `/ws` | WebSocket: the Studio receives bridge events and sends the allowed requests. |
| `/healthz` | Replies `ok`. |
| `/api/about` | About: executables, build dates and log files. |
| `/api/update/check` | Is there a newer version on GitHub? Installs nothing. |
| `/api/update/apply-ui`, `/api/update/prepare-setup`, `/api/update/open-setup` | Install only the interface, or download and open the installer. Only in the Studio on this computer, after confirmation. |
| `/api/host/state`, `/api/host/retry` | Host state and "Tentar de novo" (Try again). |
| `/api/term/list`, `detach`, `focus`, `close`, `drag` | Detached terminal windows. |
| `/api/themes`, `/api/fonts` | Theme and font catalogs. |
| `/api/settings`, `/default`, `/pane`, `/pane-names`, `/sidebar`, `/ui`, `/ui-css`, `/clear-panes` | Studio and per-terminal settings. |
| `/api/settings/window` | The separate Settings window (Windows): is it open and in which section; open it or bring it to the front. |
| `/api/favorites/theme`, `/api/favorites/font` | Favorites. |
| `/api/layout` | Layout of tabs and splits. |
| `/api/pane/scrollback`, `/api/pane/screenshot/save` | A terminal's history and screenshot. |
| `/api/paste-image`, `/api/paste-file`, `/api/paste-clipboard` | Paste an image or file. |
| `/api/local-file`, `/open-default`, `/save-as`, `/reveal`, `/write`, `/create`, `/open-dialog` | File editor and preview. |
| `/api/local-fs/list`, `mkdir`, `remove`, `reveal` | Folder browser. |
| `/api/notes`, `/read`, `/save`, `/delete` | Notes. |
| `/api/pick-folder`, `/api/open-link` | Pick a folder and open a link. |
| `/api/ssh/hosts` (and `save`, `delete`, `duplicate`, `test`, `trust`, `forget-key`), `/api/ssh/config-import` | Saved SSH hosts. |
| `/api/ssh/sftp/list`, `download`, `upload`, `mkdir`, `rename`, `remove`, `window`, `jobs` (and `enqueue`, `cancel`, `clear`) | SFTP and the transfer queue. |
| `/api/serial/ports`, `profiles` (and `save`, `delete`, `duplicate`) | Serial ports and profiles. |
| `/api/db/connections/save`, `delete`, `test`, `databases`, `schemas`, `objects`, `columns`, `table`, `query`, `row`, `apply`, `assist`, `more`, `cancel`, `queries`, `history`, `window` | Database panel. |
| `/api/voice` and sub-routes (`settings`, `key`, `test`, `models`, `transcribe`, `correct`, `catalog`, `tech-vocab` and others) | Voice and AI. |
| `/api/ai-usage`, `/export`, `/open` | AI usage. |
| `/api/sysmon` | Task manager. |
| `/api/content` | Visible text of the terminal screens, for the "procurar também no conteúdo da tela" (also search screen content) search. |
| `/api/phone/setup`, `/api/remote`, `/totp`, `/revoke` | Phone and remote Studio setup, and remote sessions. |
| `/api/phone/devices/pairing` | Makes the one-time pairing link for the QR code (5 minutes). `{"app":true}` makes the `bethstudio://pair?domain=&token=` link that opens the app. |
| `/api/ui-prefs` | Copy of the page's preferences in the data folder, so they survive a new port. |
| `/api/claude-studio` and sub-routes (`panes`, `usage`, `save`, `remove`, `test`, `use`, `undo`, `options`, `install`, `open`, `balance`) | Claude Studio: providers, switching, usage per provider, permission mode and mouse (PC only). No answer carries a key. |
| `/api/claude-studio/router` and sub-routes (`on`, `off`, `retry`, `firewall`, `apply`, `refresh`, `model`, `pick`, `remove`, `order`, `join`, `ignore`, `start`, `auto`, `loop`, `wake`, `answer`, `stats`) | Beth Studio Router: state, models, priority, automatic switching, agents repeating the same call (`POST loop {"loop":"pausar"\|"avisar"\|"desligado"}`) and measurements (PC only). `GET stats?dias=1\|7\|30&model=&side=` compares the providers of each model. No answer carries a key or the token. |
| `/api/hibernate` | Hibernation state, including why terminals did not hibernate (`blocks`, `diag`). |
| `/api/agent-phase`, `/setup` | Agent state from the Claude/Codex hook, and registering the hook (PC only). |
| `/api/mcp-catalog`, `/save`, `/apply` | MCP servers for all agents (PC only). |
| `/api/papeis`, `/save`, `/comando`, `/instrucao`, `/nota` | Agent roles: the library, saving it, the command with the role applied (`POST /api/papeis/comando`), the instruction text for a role and folder (`GET /api/papeis/instrucao?papel=&cwd=`), and a terminal's progress note. |
| `/api/tasks`, `/config`, `/create`, `/open`, `/archive`, `/issue`, `/ship/info`, `/ship`, `/ask-message`, `/agent-message` | Isolated tasks (git worktree), commit/push/PR and task from an issue. Saving the configuration works only on the PC. |
| `/api/worktree`, `/api/worktree/diff` | The folder's git changes; also returns `conflicts` and `op` during a merge, rebase or cherry-pick. |
| `/api/ponte` and sub-routes (`enable`, `setup`, `registro`, `diagnostico`, `comandar`, `revisao`, `cmd`, `register`, `agents`, `send`, `wait`, `estado` and others) | The agent bridge: settings, the agents' own requests, `POST /api/ponte/cmd` (open and command agents) and `POST /api/ponte/revisao` (Pedir revisão). Only in the Studio on this computer. |
| `/api/log`, `/api/diag` | Interface log and diagnostics. |

The phone page has a smaller set of routes, behind a login: `/api/phone/login`, `logout`, `me`, `names`, `image`, the allowed `/api/voice` routes and `/ws`. Two are public, with `Origin` checked and the sign-in limits: `/api/phone/pair` (exchanges the QR token for a device session) and `/api/phone/resume` (the app exchanges the session it saved for the HttpOnly cookie inside its WebView). Routes that would open something on the computer's screen (folder picker, Explorer, native windows) do not exist in the remote Studio. Details in [Phone and remote access](Phone-and-remote-access) and [Security and privacy](Security-and-privacy).

## Environment variables

See the list in [Installation](Installation).
