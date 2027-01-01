# Security and privacy

Beth Studio is a local program. By default it talks only to its own computer, collects no data about you and has no telemetry. Whatever leaves the machine leaves because you turned on a feature that needs it, and this page lists each one.

## How it works

### Threat model, in short

Beth Studio is designed for a personal computer used by one person. It protects against:

- other sites open in your browser trying to talk to the Studio;
- other programs or users on the network trying to reach the Studio;
- someone who finds out the remote access address, when you turn it on.

It does **not** protect against: an attacker already running as your Windows user (they can read your files anyway); dependencies compromised at build time; you pasting malicious text into the terminal; or running a hostile configuration file. The repository's `docs/SECURITY.md` describes this model, and its starting point is the same: a local threat with the same user account is not something the program can prevent.

### Local Studio access

The Studio (`bethstudio-web`) works as a page running inside WebView2, served by the program itself:

- **Listens only on `127.0.0.1`**, on a random port each run. Nothing is visible on the local network.
- **Random per-run token**, required on every HTTP and WebSocket request. It can come in the first URL, in the `X-BethStudio-Token` header, or in the port's own cookie (`HttpOnly`, `SameSite=Strict`). The comparison is constant-time.
- **Origin required on the WebSocket.** A WebSocket connection without the `Origin` header is refused. Any request with `Origin` must come from the Studio itself (`http://127.0.0.1:<port>` or `localhost` on the same port).
- **`Host` check.** Only `127.0.0.1:<port>` and `localhost:<port>` are accepted, to prevent DNS rebinding.
- **Strict content security policy (CSP)** and `frame-ancestors 'none'`. The browser does not talk to external providers: every network call goes out from the Go program.
- **File operations** require an absolute path, with no `..`. Preview and writing accept only text or image extensions, with a size limit; writing uses a temporary file and a rename. Opening in the default program works for any existing file that is not a program or script; those are only shown in their folder, never run.

### Secrets vault

Keys and passwords are encrypted with **Windows DPAPI** (user scope), in `secrets.dat` in the Beth Studio data folder. That includes AI provider keys, account tokens, database and SSH connection passwords and, for remote access, the server line, the phone password hash and the second-factor secret. The interface shows only a mask (for example `••••1234`), never the key. These values do not go into `web-settings.json`.

Honest limit: user DPAPI protects against other users and against someone who copies just the file to another machine. It does not protect against a program running as you on the same Windows, which can ask the system to decrypt.

### What leaves the computer

Nothing, by default. These are the exceptions, all triggered by you:

| Feature | What leaves | Where to |
|---|---|---|
| Voice and AI correction | Recorded audio (transcription) and the text (optional correction) | The provider you chose and configured. Beth Studio does not keep the audio or the text; only the cost of each call is kept, in `ai-usage.jsonl`. On the first recording the Studio says where the audio goes and asks for confirmation (**Entendi, gravar**, Got it, record). |
| Model and price list | A catalog request, with none of your data | Public provider pages, when looking up models |
| Reading answers aloud with a voice service (optional; the default is the device's own voice) | The text that is read | The service you chose (ElevenLabs, Fish Audio or Mistral) |
| AI usage (the Provedores de IA page, the sidebar option) | A usage request with the account's own sign-in or key; for Claude accounts added in the Studio, a minimal call with the text "ok" | The account's provider (Claude, OpenCode Go) |
| Claude Studio (optional) | The conversation of the Claude Code sessions opened with it, including the earlier part when you switch; a short test question; a balance request; when you connect a provider, a request for its model list | The API provider you chose. Read its privacy policy: the Studio shows a note for the ones known to route through third parties |
| Beth Studio Router (optional, off by default) | The same as the Claude Studio, plus a request for each registered provider's model list, with its key (and, for some providers, their public list of model details, without the key) | The provider you chose for each model or, if it stops answering, the next one in the list you made for that model (you can turn this off). The program listens on this PC only (and on the WSL network, if you allow it), requires its own token, and keeps local measurements without the conversation; see below |
| Kokoro voice (optional) | Nothing of yours: a one-time download when you click **Baixar** | The text is read on the PC and does not leave it |
| Account login (Grok Build, Codex) | OAuth device flow | The provider's authentication servers |
| Themes | Nothing: the Studio does not download themes, it only reads the files in `%APPDATA%\bethstudio\themes` | Does not leave your computer |
| SSH, serial, database | The traffic of the connection you configured | The host or database you chose |
| Remote access (phone and Studio in a browser) | Terminal content and what you type, through the tunnel | Your server and the domain you configured, or Cloudflare with the Cloudflare Tunnel option; see below |
| Check for updates | Nothing of yours: an anonymous request, with no account, only when you click **Configurações → Sobre → Verificar atualização** (Settings → About → Check for updates) | The Beth Studio site, bethstudio.dev (versions up to 0.8.0 ask GitHub). The Studio does not check on its own |

The update check is not automatic and is not telemetry. In read-only mode and in the Studio opened from a browser, the screen only says that a new version exists. The phone page does not have this button.

### What goes through the Router

Only with **Usar o Beth Studio Router** on. Every request of the `claude-studio` sessions that use it, with the whole conversation, goes through a program on your computer (`bethstudio-tool.exe` on Windows) and from there to the provider. It listens on `127.0.0.1` and, for WSL, on the WSL network if you allow it, never on your local network, and requires its own token. It changes the address, the key and the model name, plus the adjustments a provider needs (for example, for reasoning, images or tool search). For a provider registered with OpenAI's format, it translates requests and answers.

What it writes is in `claude-studio-router` inside the Beth Studio data folder (`%APPDATA%\bethstudio` on Windows), and is not sent anywhere:

| File | What it holds |
|---|---|
| `medidas-*.jsonl` | One line per attempt: time, provider, model asked and used, Claude session and subagent identifiers, kind of request, Windows or WSL, status and failure reason, provider switches, times, token counts and whether the answer had reasoning. Kept for 31 days, at most 256 MB. **Estatísticas** is calculated from these |
| `memoria.json` | What the Router remembers: resting providers, which provider each conversation is using, recent notices (which may name a tool and how many times it repeated), the reasoning form each provider accepts (hashes only) and the size limits they reported |
| `router.log` | What the program did. When a provider refuses the reasoning adjustment, the reason it gave, shortened and filtered to leave out the key and the text of the conversation |

No key and no conversation text is written to these files. The conversation itself is read in memory to do the routing, and to notice a call repeated in a loop or a request too large to send.

### The usage panel of a provider

Only for OpenCheap, and only if you save a management key: while the panel is open, the Studio asks `app.opencheap.si` for the usage and balance of your account. The key stays in the Studio's vault, is sent to no other address and never returns to the page. The Studio only reads; prefer a key with the **read** scope, because one that also writes could change the account if it leaked.

### Agent groups and agent chat

Both stay on the computer. A group is saved in `agent-groups.json`, with no conversation content; the group map reads the conversations Claude Code recorded on this PC, only while it is open. The chat of Codex and OpenCode only reads their files. On the phone, the chat travels like the rest of remote access. **Ponte só dentro deste grupo** separates subjects; it is not a barrier against a malicious program running as you.

### Telemetry

**There is no telemetry.** No usage event, crash report or anonymous statistic is sent. The policy in `docs/PRIVACY.md` says the same, inheriting WezTerm's stance. In the log files, no level includes the content of what you type or of the clipboard. The clipboard is local and is not synced with any other device.

### Remote access, when turned on

Access from the phone and from a browser (see [Phone and remote access](Phone-and-remote-access)) is the only feature that exposes Beth Studio outside the PC. It is off by default. The PC keeps listening only on `127.0.0.1`: it is the PC that connects out, to your server.

With the Cloudflare Tunnel option instead of your own server, Cloudflare terminates TLS, the PC only makes outbound connections to Cloudflare (no router port, no VPN), and the phone password and pairing are still checked on the PC.

- **Separate routes.** The phone app only reads agents and sends text, voice and images. Database, SSH, SFTP, files and settings have no route through the phone tunnel.
- **Phone password.** At least 8 characters, stored only as a hash (bcrypt) on the PC. The proxy on the server does not know it. It still works as an alternative to the QR code.
- **QR code / pairing link.** A random 256-bit token, single use, valid for 5 minutes, carried in the URL fragment (`#`) (never in the query string) and exchanged for a session with a POST. Only the SHA-256 is kept on disk; the comparison is constant-time; it never goes to the log. Generating, listing, renaming and revoking devices exists only in the Studio interface on the PC: neither the phone nor the remote Studio can reach those routes.
- **Devices.** Each phone has its own session (256-bit token, only the SHA-256 on disk), 90 days without use or 365 at most. Revoking drops the session and the open WebSocket immediately. Changing the password does not revoke devices; **Revogar todos** (Revoke all) does.
- **Second factor for the full Studio.** Password plus a 6-digit TOTP code (a code cannot be used twice). The full Studio turns on only with the second factor set up.
- **Cookies** `HttpOnly`, `Secure`, `SameSite=Strict`. The phone cookie does not open the full Studio, and the full Studio cookie is valid only under `/studio`.
- **Sessions.** Phone: per device, 90 days without use. Full Studio: 12 hours without use and 7 days at most; only the SHA-256 of the token is kept on disk. Changing the password, changing the second factor or turning access off ends the full Studio sessions. There are **Encerrar** (End) and **Encerrar todas** (End all) buttons.
- **Attempt limits.** Per IP: 5 errors in a row lock that IP for 1 minute, with a wait that doubles up to 15 minutes. Overall: 30 errors in 10 minutes refuse all logins through the tunnel until the window passes. The Studio on the PC is not affected.
- **Proxy.** `bethstudio-proxy` limits entry routes to 20 attempts per minute per IP, and overwrites the client IP it forwards to the Studio. The public "disconnected" page shows only the time the PC was last seen.
- **Origin and host.** The proxy accepts only the configured domain, and requests that change something, as well as the WebSocket, need an `Origin` equal to `https://<domain>`.
- **Operations tied to the PC.** Anything that would open something on the PC screen (choosing a folder, Explorer, the Database and SFTP windows, opening a link) answers 403 through the tunnel.
- **Log** in `remote-access.log`: logins, errors, lockouts and ended sessions.
- **Notice.** While someone is using the full Studio, the Studio on the PC shows **Studio remoto conectado** (Remote Studio connected).

What remote access does **not** do: it does not encrypt end to end beyond the TLS of your server's HTTPS proxy. Whoever controls that server can see the traffic; with the Cloudflare Tunnel option, that is Cloudflare. And the full Studio gives broad control over the PC (terminals, files, databases, SSH): protect the password and the authenticator app as you would protect access to the computer itself.

### Read-only mode

If `bethstudio-web` is started with `--read-only`, it refuses to send text, paste, close, resize, open or separate terminals, and paid voice calls, and database connections become read-only. It is a command-line option, meant for tests and demos; there is no button to turn it on in the interface. The phone app shows "O PC está em somente leitura" (The PC is in read-only mode) when this mode is on. Each database connection can also be marked read-only (see [Database](Database)).

### Terminals you do not want to lose

Security also means not losing work. The Studio never stops the host on its own: only **Encerrar tudo** (Quit everything), in the tray, after a confirmation that says how many terminals will be closed. See [Tray and supervision](Tray-and-supervision) and [Persistent host and restore](Persistent-host-and-restore).

## Details and limits

- **Data files** are in `%APPDATA%\bethstudio\` (session, themes, settings, `secrets.dat`) and `%LOCALAPPDATA%\bethstudio-web\` (logs). None of this is sent. **Configurações → Sobre** (Settings → About) shows the path of each one.
- **Older documents.** `docs/SECURITY.md` and `docs/PRIVACY.md` were written before remote access and describe Beth Studio as purely local, with theme download as the only network traffic. Remote access, voice and AI are optional and are described here. Where they differ, what this page describes from the current code is what holds.
- **The local token is not a user password.** It protects against pages and programs that do not know the token, not against someone already running as you.
- **Your own server.** `bethstudio-proxy` needs a server of yours, with HTTPS already set up. Keep it up to date and access to it restricted.
- **Secrets must never go into tickets or screenshots.** The `bethstudio://link` line and the second-factor QR are credentials.

### How to report a vulnerability

**Do not open a public issue.** Use private vulnerability reporting in the [GitHub repository](https://github.com/rodrigo-mcu/beth-studio/security): **Security → Advisories → Report a vulnerability**. Include:

- a description of the problem;
- steps to reproduce;
- the affected version;
- your assessment of the impact;
- optionally, a suggested fix.

The goal is to acknowledge receipt within 3 business days. The project commits to taking no legal action against anyone acting in good faith, to keeping you informed about the fix timeline, and to crediting you in the release notes (unless you prefer to stay anonymous). There is no paid bounty program and no guaranteed timeline for non-critical issues. The latest released version is covered; `main` under development is supported on a best-effort basis. Issues in unmodified WezTerm are out of scope and should go to the original project (see [Relationship with WezTerm](Relationship-with-WezTerm)).

See also [Architecture](Architecture) and [Installation](Installation).
