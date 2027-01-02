# Beth Studio — Complete Feature Catalog

> **What this document is.** A catalog of **everything that was actually built
> and shipped** in Beth Studio, organized by area, with the patch numbers
> that implement each feature and a short user-facing description.
>
> For the original forward-looking **design spec** (with planned/future ideas),
> see [`docs/FEATURES.md`](docs/FEATURES.md). For the exact diffs, rationale and
> revert procedure of every change, see
> [`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md) and the
> per-patch notes in [`upstream-wezterm/patches/`](upstream-wezterm/patches/).
>
> When a user-facing feature is added, changed, or removed, update this
> file in the same change (`.cursor/rules/features-catalog.mdc`).

Atualizado: 2027-01-02.

---

## Participants & Credits

Beth Studio was built as a relay between **Rodrigo** and a team of AI
collaborators. Every feature was requested, directed, and acceptance-tested by
Rodrigo; the AI models did the design and implementation under his direction.

| Participant | Role / known contributions |
| --- | --- |
| **Rodrigo** | Owner, product director, and tester. Drove every feature request, made the design/UX calls, ran every build on real hardware, and signed off (or sent back) each result. The whole product is his vision; he is the committer of record on the entire history. |
| **Codex (GPT‑5.5 / GPT‑5)** | Phase‑0 build environment and toolchain (nightly + Strawberry Perl + MSVC), vendoring of upstream wezterm, the custom **integrated title bar & Windows window controls** (patch 0020), and the manual Windows launch/testing conventions. See `HANDOFF.md`, `AGENTS.md`, `docs/2026-06-07-codex-titlebar-window-controls.md`. |
| **Claude (Opus 4.8)** | The post‑titlebar delta onward: image paste & screenshots, dark‑theme cursor fixes, tab groups / session save‑restore / per‑terminal headers / rename dialogs, drag‑and‑drop & VS‑style pane docking, the theme downloader & browser, the full **per‑terminal font & theme system** with all of its correctness fixes, and the later UX round — smarter hyperlink open + per‑pane hover, WSL image‑paste path rewrite, on‑disk favourites that became theme+font **presets**, and the Claude‑waiting **tab alert** (patches ~0025 and 0028–0063). |
| **MiniMax M3** | Collaborator across the native‑menu, theming, tab‑groups and IPC groundwork. |
| **GLM 5.1** | Collaborator across the native‑menu, theming, tab‑groups and IPC groundwork. |

> Per‑commit authorship lives in the git history and the `HANDOFF*.md` /
> `STATUS.md` notes. Where the repo records a specific author for an area, it
> is noted above; the remaining groundwork was a shared effort across the AI
> collaborators listed.

---

## What Beth Studio is

**Beth Studio** is the product. It is more than a terminal: the Studio and a
phone page for talking to agents, on top of a persistent host. The native
window that used to exist was removed in Phase B (see
[`docs/HISTORY.md`](docs/HISTORY.md)). It is a **Windows‑focused
distribution of [wezterm](https://wezterm.org)** built as a thin **delta** on
top of a vendored upstream snapshot:

- **`upstream-wezterm/`** — a vendored, mostly read‑only copy of wezterm. It
  keeps wezterm's terminal core and multiplexer.
- **`wtinator`** — the Beth Studio delta crate: host helpers, themes, groups,
  session persistence, notifications, etc. Wired into the upstream binary
  through a single `wtinator::install()` hook (patch 0003).
- **Binaries**: `bethstudio.exe` (CLI and `cli bridge`), `bethstudio-host.exe`
  (every PTY), and `bethstudio-web.exe` (**Beth Studio**, Go + React in
  WebView2, supervises the host). The Cargo package names are still
  `wezterm` and `wezterm-mux-server`.

Build & run conventions live in `AGENTS.md` and `upstream-wezterm/PATCHES.md`;
the short version is at the end of this document.

Status legend: 🟢 shipped · ⚪ planned.

---

- 🟢 **Interface atualizável sem reiniciar** — the Beth Studio screen can be replaced on its own: `bethstudio-web\deploy-ui.ps1` installs a new interface package under `%APPDATA%\bethstudio\ui\current`, and **Configurações > Sobre > Recarregar interface** (or F5) applies it. The Studio process, the host and the terminals are not restarted. The previous package is kept for `-Rollback`. A package that needs a newer Studio, or a broken one, is ignored and the interface built into the executable is used.
- 🟢 **Verificar atualização** — **Configurações > Sobre > Verificar atualização** compares the running version with the latest one published on bethstudio.dev. If a newer one exists, you choose: install only the interface (no restart) or download the installer for the Studio and the host. Nothing is installed until you confirm. Read-only mode and the remote browser only say that a newer version exists. The phone page does not have this.
- 🟢 **Imagens no terminal (Kitty / iTerm2)** (2026-11-26) — like Ghostty on **Windows and macOS**: when a program (Cursor Agent, `imgcat`, etc.) draws inline graphics via the Kitty graphics protocol or iTerm2 OSC 1337, the host (ConPTY / PTY) already parses them; the bridge forwards placements and the web terminal overlays them on the cell grid. Caps kept modest (8 images / ~900 KB each) so the JSON line stays safe on Windows pipes too. Older Studio builds simply omit `images` and keep working.
- 🟢 **Desempenho em PC lento** (2026-10-24; TUI/agent paint coalesce 2026-11-25) — three changes for slow computers, in **Configurações > Terminais > Desempenho**. (1) The terminal is drawn with WebGL on the graphics card when there is a real one, and falls back to the compatible mode on its own if WebGL is missing, runs in software or fails; you can force *Sempre WebGL* or *Modo compatível* (this screen only, stored in the browser). At most 8 terminals use WebGL at once. (2) Only the screen lines that changed are redrawn (the host sends the whole screen every time); agent TUIs (Cursor, Claude) paint on the display refresh and keep incremental redraw longer so the terminal does not freeze. (3) With the window hidden in the tray or minimized, the Studio's WebView2 stops painting and gives memory back; set `BETHSTUDIO_WEBVIEW_NO_BG=1` to turn this off. It does not pause the page, so notifications still arrive. Escape hatches, set in the browser console of the Studio page: `localStorage.setItem('bethstudio.renderer','dom')` (or `webgl`) and `localStorage.setItem('bethstudio.screenwrite','full')` to go back to writing the whole screen every frame.
- 🟢 **Medir a digitação** (2026-12-15) — **Configurações > Terminais > Desempenho > Medir a digitação**, off by default. While on, the Studio measures how long each key takes to appear on screen and splits it into parts: in the page until it is sent, waiting for the echo (local socket, Studio, bridge, host and the program), and from the echo arriving to the frame where it is drawn; plus the page's main thread (long tasks), how many screens each terminal sent and, on the Studio side, the key's trip to the bridge and back and the queue to the page. Once per minute of typing it writes a readable summary (p50/p95/max and the five worst keys, each with what was happening: long tasks and which terminals were dumping output) to `%APPDATA%\bethstudio\typing-latency.log` (rotated at 1 MB) and shows the last one under the switch, with a "Gravar resumo agora" button. Light enough to leave on all day; only numbers and terminal ids are recorded, never terminal text. The setting is stored in this screen's browser storage.
- 🟢 **Antivírus: exclusões do Windows Defender** (2026-10-24) — **Configurações > Terminais > Desempenho** lists the two folders the Studio uses (the program and the data folder, which holds the WebView2 profile) and offers a step-by-step guide, a button that opens Windows Security, and a button that adds (or removes) the exclusions for you. The button asks for your confirmation, then Windows shows its administrator prompt (UAC); the Studio never runs as administrator, only one PowerShell command with those two folders does, and it checks afterwards that the exclusion took effect (company policy or Tamper Protection can refuse). It lowers protection for those folders. Only on the PC, never in the remote browser or read-only mode; with another antivirus it only shows the guide.
- 🟢 **Log de latência sem títulos** (2026-10-24) — `bridge-latency.log` no longer records terminal titles (they are free text and could hold a typed password). Lines end with `prog=<program>` from a fixed list. Old logs with titles are deleted once.
- 🟢 **Registro da instalação e da vida do Studio** (2026-12-01) — `%APPDATA%\bethstudio\install.log` records the program files of the install folder when the Studio opens (size and date, `FALTANDO` when one is missing), what appeared, changed or vanished every 30 min, each old `.running`/`.old` copy the cleanup deleted (full path), and whether the `BethStudio.lnk` shortcuts exist, appear or vanish. A file that vanishes with no cleanup line was removed by another program (on 2026-12-01 it was the antivirus). `host-life.log` now also has the Studio start (version, build, exe), its exit with the reason, each host start or restart by the Studio with its pid, and the host version and uptime. The cleanup now also removes old copies of the Linux bridge program (`bethstudio-ponte-linux-amd64.<n>.running`). The host error for a program that does not start no longer carries its command line (patch 0213). Sizes are capped; no terminal text, command lines or secrets. See `bethstudio-web/README.md`, "Logs para diagnóstico".
- 🟢 **Registro de ações, conexões, restauração e erros, e o resumo `--diagnostico`** (2026-12-01) — `%APPDATA%\bethstudio\events.log` (512 KB and one previous file) records, with counts only: pastes and dictation (bytes), resizes (columns x rows), the active terminal, opening and closing terminals, CPU and RAM limit changes, WebSocket and bridge connections and drops with the reason, what the restore read, decided and why, the result for each terminal and session, unreadable or unwritable settings files, page errors, failed requests (route and status) and server errors. Opening the Studio says whether the previous one ended cleanly, whether the PC restarted meanwhile, and whether the host is still the same. Every Studio line has a session id. `bethstudio-tool.exe --diagnostico [--desde 2h] [--tudo]` merges the logs by time and summarizes them in Portuguese; it only reads files. The logs no longer carry the text selected in a terminal, link targets or the command lines of agent processes, phone shortcuts and runaway copies (older versions wrote them).
- 🟢 **Registro de paradas** (2026-12-01) — `%APPDATA%\bethstudio\freeze.log` (512 KB and one previous file): while the host's main thread is stuck (500 ms or more) it records when that began, the request, terminal and step that held it, the queue, whether the thread was spinning or waiting, and the state of the PC; and the duration when it ends. The bridge records each request of 250 ms or more and each key whose echo takes over 1 s, with the stage; the Studio, slow HTTP requests, locks and writes; the page, a stuck event loop and a silent WebSocket. All with the same line format, to be read side by side. Names, ids, counts and times only: no terminal text, keys, titles, paths or command lines. Needs the new host and bridge (patch 0214); an older one just does not write its part.
- 🟢 **Digitação rápida com muitos agentes** (Atualizado 2026-11-29) — agents in other tabs (watched only for "rodando/pronto" in the sidebar) are checked one at a time, one every 60 ms, instead of all of them every 30 ms. A key in the visible terminal no longer waits behind them: with 15 busy agents the echo went from ~105 ms (p50) to ~13 ms. The sidebar state of a hidden agent now updates within about 1 s. Needs the new `bethstudio.exe` (patch 0208).
- 🟢 **Aviso de zoom da tela** — when the whole-screen zoom (Ctrl + wheel, Ctrl +/-) is not 100%, a small "Zoom 125%" pill appears in the bottom-right corner; click it (or Ctrl+0) to go back to 100%. **Configurações > Aparência > Zoom da tela** shows the current value with a **Redefinir para 100%** button. Only in the Studio window on this computer.
- 🟢 **Histórico das transcrições** — the **Falar** window keeps the last 20 transcriptions (button with a clock icon in its title bar). Each one is saved as soon as it is transcribed, before it is pasted, so if the paste fails or the agent cuts the text you can open it, copy it or paste it again. Stored only on this computer; each entry can be removed, or all cleared.
- 🟢 **Ponte de agentes (Windows ↔ WSL, Mac, Linux)** (2026-10-31, Atualizado 2026-12-15) — **Configurações > Ponte de agentes** lets the Claude Code in Windows talk to the Claude Code in WSL (and the other way round) on this computer, through the Studio, with no extra program. Turn on **Ligar a ponte**, then click **Registrar automaticamente** for the Windows side and for the WSL side (the Studio runs `claude mcp add --scope user beth-ponte ...` on each side; the same commands are shown to copy and paste, plus **Verificar** and **Remover**). Open Claude again on each side and say "fala com o agente no WSL: …". The agents get four tools (`ponte_agentes`, `ponte_enviar`, `ponte_aguardar`, `ponte_estado`). Each agent appears under the **name of its Claude session** (the one `/list-agents` shows, e.g. "MOBI VMS"), read from Claude's own session registry on each side; when you rename a session with `/rename` the bridge shows the new name within about 20 seconds (and at once when someone sends to it), with no need to reopen the session or reconnect `/mcp`, and the old names still reach the same agent (`ponte_agentes` shows them as "antes: …"). You can address an agent by that name in any spelling ("mobi vms", "mobi-vms"), by `wsl` / `windows`, or by its folder; when more than one fits, nothing is sent and the list shows name, side and folder. A resumed session keeps its name and its waiting messages. **Ouvir sozinho** (one button per side, with a backup of the Claude settings file) makes an idle Claude wake up by itself when a message arrives (a background hook that only says "there is a message", never carries its text); without it the other side answers while it is listening ("fica ouvindo a ponte"). The screen lists who is on the bridge now. For the WSL side, click **Registrar automaticamente** again after updating (it now forwards the session id to the Windows program). A message from the bridge is marked as coming from another agent, never from you, so it does not count as your authorization. Optional and experimental: opening Claude with `--dangerously-load-development-channels server:beth-ponte` makes messages arrive by themselves. Only on the PC (not in the remote Studio or the phone). Design: `docs/superpowers/specs/2026-10-31-ponte-agentes-design.md`.
  **Mac (2026-12-15).** The bridge now works on the Mac too (it was hidden there): **Configurações > Ponte de agentes** shows **Claude neste Mac** with **Registrar automaticamente / Verificar / Remover** (the Studio finds `claude` from the native installer, Homebrew, npm, nvm, bun or volta even when the app was opened from the Finder, keeps a copy of `~/.claude.json`, and runs `claude mcp add --scope user beth-ponte -- '/Applications/Beth Studio.app/Contents/MacOS/bethstudio-tool' ponte-mcp --lado mac`) and **Ouvir sozinho** for the Mac. Mac agents join as side **mac** (`para="mac"` or their name). An app running from a temporary copy (App Translocation, opened from Downloads) is refused with a message to move it to Aplicativos. Guide: `docs/MAC.md`. Needs the new app.
  **Screens reorganized (2026-12-15).** Ponte de agentes and Ponte entre PCs are now two entries in Configurações. Each page starts with a status card and the main action (**Ponte ligada — 5 agentes na ponte · Desligar**; **Ponte entre PCs desligada · Ligar**, with the paired PCs, online or not, and how many terminals are released). A numbered **Falta configurar** appears only while something is missing (registration on a side; on Ponte entre PCs, no PC paired yet). Everything else (registration when it is done, Ouvir sozinho, Agentes do WSL pelo Linux, the unanswered-message notice, Abrir e comandar agentes, Outros agentes, channels, name and port of this PC) is under **Avançado**. No option was removed.
- 🟢 **Mensagens da ponte** (2026-12-28) — **Ferramentas > Mensagens da ponte** shows what the agents sent each other and what is still stored. The search field at the top looks in every message of every agent (text, sender, recipient and `#number`; no accents or case; words in any order), marks the words found, and a click opens the conversation at that message. The screen opens with how many messages were not delivered and to how many agents, and keeps **Não entregues** apart from **Sem leitura confirmada**. The list on the left shows each agent, its folder, on or absent, and warns when two agents have the same name, with **Mover para o que está ligado** (never automatic). **Apagar**: selected messages, the undelivered ones or the whole box of an agent, the undelivered ones of everybody, or everything older than 1 hour, 1 day or 3 days, always with the count before. An erased message does not come back (new session, restart or recovery copy) and the sender sees "apagada pelo usuário" in `ponte_estado`, with no notice. **Pausar** an agent or the whole bridge: messages stay stored, do not expire and wake nobody, the sender is told, and it survives a restart; only the Studio's own requests (such as the agreed pause) pass. **Interromper** pauses everything and what was already on the bridge no longer wakes anyone. The Ferramentas menu shows when something is paused. **Histórico**: up to 7 days, 3000 messages and 2 MB, only on this PC (`ponte-historico.json`), can be cleared or turned off; text that looks like a password is not stored.
  **Date and age (2026-12-28).** A message read more than 1 hour after it was sent now shows its date and age, and after 6 hours it also says "pode estar desatualizada: confira com o usuário antes de agir" (MCP, terminal, hook and the Linux program). Sessions that opened the bridge with an older version get the date inside the text; to respect erasing and pausing of messages they already hold, reconnect the bridge in them.
- 🟢 **Ponte: "leia a ponte" sozinho** (2026-12-26) — when a Claude agent on the bridge sits idle with a message unread for 2 minutes, the Studio types `[Beth Studio, automático] leia a ponte` in its terminal, so nobody has to go terminal by terminal. It covers what **Ouvir sozinho** cannot: agents idle for more than about 6 hours, and turns that ended in an error. It only types when the Claude input box is on screen and empty (a dimmed suggestion counts as empty), never over a question, a permission request or text you typed. One terminal at a time, at most 3 times per batch (then after 10 and 30 minutes), then one notice on the Início tab. With a usage limit on screen it waits for the reset time shown. A hibernated agent is not woken: only the notice. On together with the bridge; turn it off, or leave single agents out, in **Configurações > Ponte de agentes > Avançado > Avisos**. Claude only.
- 🟢 **Ponte: quem leu e não respondeu** (2026-12-15) — when a message on the agent bridge was read (or delivered) and the other agent has not answered, `ponte_estado` (and `ponte estado` in a terminal) now says what that agent's terminal is doing, from what the Studio already knows (the same phase the message queue, the Início tab and Hibernar agentes parados use; no new scan): "lida às 10:20, sem resposta. VIDEO-IA está parado no prompt desde 10:23, esperando o usuário: não está trabalhando no seu pedido", or waiting for a user answer/permission, working, hibernated, the agent exited, or the terminal was closed; once it answers, "respondeu às …". `ponte_aguardar` that ends with no message lists the same for up to 3 unanswered messages. Claude sessions only (the terminal is found by the session id of the resume hook). The bridge's MCP instructions (and the header of each received message) now tell every agent to **always answer the sender** with `ponte_enviar`, briefly, even when it will not do it now ("feito: …", "começo agora", "fica para depois porque …", "depende do usuário", "não é comigo, é com Y"); answering only the user in its own terminal does not count. Optional, **off by default**: **Configurações > Ponte de agentes > Avisar quando um agente leu e não respondeu** puts a notice in the Início tab when a message was read more than 10 minutes ago, has no answer and the reader is waiting for you (once per message, no tray balloon; `events.log` `PONTE aviso_sem_resposta`, ids and states only). Needs the new `bethstudio-web.exe` and `bethstudio-tool.exe` (the agents' MCP server; on WSL with the Linux bridge, the updated `bethstudio-ponte`); each agent sees it after its MCP server restarts (`/mcp` or reopening the session).
  **Inbox and other agents (2026-12-03).** A message to an agent that is not on the bridge right now is no longer refused: it is kept (up to 7 days) and delivered when that agent comes back; the sender gets "guardada, ainda não lida" and later a notice when it is delivered and when it is read (or that it expired). The inbox survives a Studio restart (`ponte-caixa.json`). The list (screen, `ponte_agentes`) also shows the agents that are away, with "visto às …" and how many messages wait for them. **Codex, Grok and Cursor** join the same bridge: Configurações > Ponte de agentes > **Outros agentes** has a card per tool with **Registrar / Verificar / Remover** for Windows or WSL (the Studio adds the bridge to the tool's MCP config and a session-start hook that tells the agent its name and how many messages are waiting, after keeping a copy of each file; Remover takes out only the bridge entry). Any agent can also use the bridge from a terminal: `bethstudio-tool.exe ponte entrar --nome X | quem | enviar <nome> "<texto>" | ler | esperar` (a ready-to-paste `AGENTS.md` snippet is on the screen). An agent's name stays reserved for its folder and tool; a new Claude session in the same folder with the same name takes over the waiting messages. A terminal opened from inside another Claude session no longer takes that session's name on the bridge. Text that looks like a secret (private key, GitHub/AWS/Slack/AI/Google tokens) is refused. Design: `docs/superpowers/specs/2026-12-02-ponte-caixa-de-entrada-design.md`.
  **Muse Code and OpenCode (2026-12-06).** The same **Outros agentes** cards register Muse Code (`~/.config/muse/settings.json`: optional MCP, line-delimited JSON, a session-start hook and a next-prompt hook) and OpenCode (`~/.config/opencode/opencode.json(c)` plus `plugins/beth-ponte.js`). A Muse or OpenCode entry already written by hand with this program is updated, not refused. An idle session on Windows is still not woken in the middle of a turn; the next prompt mentions a waiting message. Messages wait up to 7 days.
  **Session name (2026-12-07).** For every agent, the name on the bridge is the session name when the harness passes it (`--nome`, `BETHSTUDIO_PONTE_NOME`, or the first line of the file in `BETHSTUDIO_PONTE_NOME_ARQUIVO`, which the running bridge re-reads). Renaming the session updates the bridge (`ponte_renomear`, `ponte renomear`, or rewriting that file); the previous name still reaches the same agent. Two agents online with the same name show as "N" and "N 2". An agent that has already left does not force that suffix on the next one. A Muse session that the person renames after it starts is followed by the Studio (it reads Muse's current session name about every 20 seconds, including a bridge process that was already open). The automatic name Muse picks at the start does not replace the folder name. The previous name stays as an alias.
  **Abrir e comandar agentes, e Pedir revisão (2026-12-10).** Optional, off by default: **Configurações > Ponte de agentes > Abrir e comandar agentes**. With it on, an agent can open another agent (Claude, Codex, Cursor, Gemini, OpenCode, Grok) in a new terminal in a folder, with a first prompt and a name on the bridge (`ponte_abrir_agente`), read the last lines of its screen (`ponte_ler_tela`), type into it (`ponte_escrever_agente`), wait until it is ready or waiting for you (`ponte_esperar_estado`, using the agent-state hook when it is on, otherwise the screen) and close it (`ponte_fechar_agente`); the same from a terminal with `ponte abrir | tela | escrever | esperar-estado | fechar`. The tools appear only while the option is on (in sessions opened afterwards). Rules: reading, typing and waiting work only on agents the caller opened, unless you also turn on **Permitir comandar qualquer agente**; closing works only on agents the caller opened, always, so your own terminals are never closed by the bridge; at most 4 open agents per caller; an agent opened this way cannot open another unless **Agente aberto pode abrir outro** is on (one more level). The terminal is opened by the host, not inherited from the calling agent, and the command typed clears the Claude session variables, so the new Claude saves its conversation. Every action goes to `events.log` (`PONTE_CMD ...`) without the prompt or screen text. The sidebar card of an opened terminal shows "aberto por <name>". In the folder panel (**Mudanças**) and in a file diff, **Pedir revisão** sends the changes to another agent (a new Codex/Claude/... in the same folder, told to only read and to run `git diff`, or an agent already open there) and can have it send the review back through the bridge to an agent of that folder; when the repository is in a merge, rebase, cherry-pick or revert with conflicts, **Ajudar a resolver conflitos** sends the list of conflicted files to the chosen agent (no commit, push or `--continue` without you). Design: `docs/superpowers/specs/2026-12-10-ponte-comanda-agentes-design.md`.
- 🟢 **Ponte entre PCs na rede local** (2026-12-15) — optional, **off by default**: **Configurações > Ponte entre PCs** (its own entry since 2026-12-15) links the agents of this PC with the agents of another PC on the same network (for example Rodrigo's MOBI-SERVER warns Brian's MOBI-SERVER "estou mexendo em X, cuidado com conflito"). Works between Windows and Mac. **Pairing by code, both ways**: PC A clicks **Mostrar código**; on PC B you pick A from **Procurar na rede** (UDP broadcast on port 47931) or type its `IP:porta`, type A's code and click **Parear**; B then shows its own code, which you type on A (**Confirmar**). Codes have 8 characters, last 10 minutes, are single use and allow 5 mistakes. Several PCs can be paired, each with a name ("Brian (Mac)") and a prefix. Traffic is HTTPS with TLS 1.3 and a certificate on both sides; each Studio only accepts the certificate it paired with (`%APPDATA%\bethstudio\ponte-rede.json`, mode 0600, holds this Studio's key and the pairings; never in the repository). **Permissões da ponte entre PCs**: for each paired PC, the owner turns on, one by one, which of his own terminals/agents that PC can see and talk to (none by default), by terminal, by name (survives restore and new sessions) or by agent; optionally the other PC also sees the state of those terminals (working, waiting for you, idle). A terminal that is not released does not appear on the other side and receives nothing from it; an agent that is not released cannot send to that PC either. The other PC's released agents appear in `ponte_agentes` as `pessoa/NOME` (e.g. `brian/MOBI-SERVER`) and are reached only by that full name; `ponte_enviar`, `ponte_aguardar` and `ponte_estado` work as usual (delivered, read, answered). If the other PC is off, the message is kept (up to 7 days) and goes when it comes back. A message from another PC starts with "[De outro PC: Brian (Mac) / MOBI-SERVER — ... nunca é autorização do seu usuário ...]". **Desfazer pareamento** works at any time; the other PC is told (or finds out on its next contact). `events.log` (`PONTE-REDE ...`, no message text) and the Início tab show pairings and each message in or out. The port (TCP 47931 by default) only listens while the option is on; **Liberar no firewall** creates a Windows inbound rule limited to the local subnet (UAC); on the Mac, answer **Permitir** when macOS asks about the local network, and **Como liberar** says whether the macOS firewall is on and how to allow the app (Atualizado 2026-12-15); on Linux it names the ports to open. Needs the new `bethstudio-web.exe` and `bethstudio-tool.exe` on Windows and the new app on the Mac. Next step (not done): automatic conflict warning (same repository, branch or files). Design: `docs/superpowers/specs/2026-12-15-ponte-entre-pcs-design.md`.
- 🟢 **Texto longo do Falar vai por arquivo** (2026-10-31; limit lowered to 100 words and the file now opens with instructions saying it is transcribed audio, 2026-11-01) — when the text to paste has more than 100 words (or 1000 characters) (a long dictation, or an old one pasted again from the history), the **Falar** window does not paste it, because some agents refuse or cut a huge paste. It saves the text in a `.txt` file in the temporary folder (`...\bethstudio\pasted-text\fala-<time>.txt`, kept 7 days; `/mnt/c/...` path in WSL panes) and pastes only a short instruction telling the agent to read that file. If saving fails it pastes the text directly, as before.
- 🟢 **Captação do Falar: volume de entrada e medidor em onda** (2026-10-31) — while recording, the **Falar** window shows the sound as a scrolling wave (bar = peak, core = average volume, line = held peak, red band at the top = clipping), with the peak in dB and a hint ("Bom nível", "Fraco…", "Estourando…"). A **Volume de entrada** slider (−12 to +12 dB) changes the gain live and the chosen gain goes into the recorded audio that is sent for transcription. **Ajustes de áudio** switches automatic gain control, noise suppression and echo cancellation on or off (they apply to the recording in progress). The choices are remembered on this computer. A **Pausar / Continuar** button stops the recording without ending it (for when someone shouts near the microphone): nothing said while paused goes into the audio, the timer and the maximum length do not count the pause, and the wave keeps moving so you can see when the noise is gone. The microphone name in the "Gravando · …" line is a list: clicking it switches the microphone and restarts the recording (2026-11-04).
- 🟢 **Janela de voz móvel** — the **Falar** window no longer dims or blocks the screen: it floats, and you drag it by its title bar to move it off the text you are reading. It remembers where you left it and stays inside the window. Clicking outside never cancels it; only the buttons or Esc (while the window has focus) do.

## 1. Removed in Phase B (native window)

The native window (`bethterm-gui.exe`, crate `wezterm-gui`) and its companion
Settings app (`wtinator-config`) were removed in Phase B. Everything that only
existed there is gone: the native right‑click menus and their shell, clipboard
and hyperlink behavior, per‑pane font size / family / bold / italic, the
smooth cursor, tab groups and per‑terminal headers with native rename and
close dialogs, drag‑and‑drop tab reordering and VS‑style docking, the custom
title bar and window controls, the window‑level tray (**Janela nativa**,
**Painel**, **Esconder tudo**, **Reiniciar a janela nativa**, **Desenho**
GPU/CPU), image paste and screenshots, Ctrl+C / Ctrl+V and zoom keybindings,
VS Code font auto‑config, and the config app's theme browser. The subcommands
`bethstudio gui-restart`, `start`, `ssh`, `serial`, and `connect` now fail with
a message asking you to use Beth Studio. See `docs/HISTORY.md`.

## 2. Shells

🟢 Quick‑launch entries for **cmd.exe, PowerShell 5.1, PowerShell 7+, WSL
(default + named distros), Git Bash**, surfaced in Beth Studio's new‑terminal menu. Optional
**MobaXterm local bash** entry appears when its local path exists (patch 0026),
and users can add their own entries in `%APPDATA%\bethstudio\shells.json`
(patch 0183). On macOS the same menu offers the login shell, zsh, and bash
(patch 0205).

## 3. Themes

- 🟢 **Theme catalog from disk** — the Studio lists the built-in themes plus every
  `.json` theme saved under `%APPDATA%\bethstudio\themes\` (Gogh format) and VS Code
  themes. It does **not** download them: the one-click Gogh downloader (patch 0038)
  belonged to the removed native app, so the folder has to be filled by hand.
- 🟢 **Favourites persist on disk** as theme presets in
  `%APPDATA%\bethstudio\theme-favorites.json`, shared with Beth Studio.
- 🟢 **Default theme for all terminals** — saved to
  `%APPDATA%\bethstudio\default-theme.json` and applied to new terminals that
  have no theme of their own (patch 0110).

## 4. Session & persistent host

- 🟢 **Persistent PTY host** — shells live in `bethstudio-host.exe`. Closing or
  updating Beth Studio does not kill agents. Reopening attaches to the same
  panes (patch 0121). The Studio also recreates terminals after a host crash
  (see section 7).
- 🟢 **Retomar sessões do Claude** (2026-11-21, Atualizado 2026-12-03). When the host restarts
  (crash, **Encerrar tudo**, new version, reboot) the Studio already recreates
  the terminals in their folders; now it also knows which Claude Code session
  ran in each one and types `claude --resume <id>` in the right terminal, so
  the conversation comes back with its history. Configurações → **Sessões e
  processos** → Retomar: **Ligar** for Windows and for each WSL distro writes a Claude hook
  (SessionStart and SessionEnd, `bethstudio-tool.exe agent-hook`, with a
  backup of `settings.json`) that only records the session id and the
  terminal (`WEZTERM_PANE`; patch 0205 carries it into WSL). After a restore,
  **Perguntar** (default) shows a bar with **Retomar todas**, **Escolher**
  (one by one, marking sessions you had already left) and **Agora não**;
  **Retomar sozinho** resumes the sessions that were open; **Não oferecer**
  turns it off. The typed command is editable (`{id}` = session id, e.g. to
  add `--dangerously-skip-permissions`). A session opened before the hook
  was on is recorded when you leave Claude (SessionEnd). A WSL terminal
  opened by a host without patch 0205 has no pane id: the session is
  recorded by folder and goes to the only terminal of that side in that
  folder (none if there are two). Only on the PC. Each resume goes to
  `host-life.log`. Since 2026-12-03 the resume command first enters the folder where the session started (from the hook record, or the session history), because `claude --resume` looks the conversation up by project folder; before, a terminal restored in another folder answered "No conversation found".
- 🟢 **O nome da sessão do Claude sobrevive à troca de conta e à retomada; clique no ícone do Claude da aba para renomear a sessão** (2026-12-16) — asked by Rodrigo. Checked on 2026-12-15 with Claude Code 2.1.346: "Copy to <account> and continue" does not continue the session, it creates a new one (new id, recorded as a branch) named "<first message> (Branch)", so the name given with `/rename` disappeared from the terminal title and the `/resume` list (16 sessions that day). The Studio's own tab and terminal names were not lost. Now the Studio remembers the name the person gave each Claude session, by session id (`%APPDATA%\bethstudio\session-names.json`, learned from the session's `.jsonl` on every 15 s reading): (1) when a terminal switches to a new session with an automatic "(Branch)" name, the new session inherits the previous name of that same terminal; (2) every resume the Studio types (restore, **Retomar**, waking from hibernation, **Reiniciar sessão**) adds `--name '<name>'` to the resume command when the name is safe for the shell; (3) after an account copy in a terminal the Studio has just resumed (with or without "Ao retomar, aceitar copiar…"), once Claude is idle with an empty input box for 4 s and the title does not show the name, the Studio types `/rename <name>`, re-reads the box and only then presses Enter (never over typed text; watched for 10 minutes); (4) **clicking the Claude icon on a tab** — only on the active tab; on any other tab the click just switches to that tab, never renames or swallows the click — types `/rename <tab name>` in that tab's Claude (the focused terminal first; the name is the tab's name, else the terminal's name, else the name the session lost), only when Claude is idle with an empty input box; otherwise a short notice says "O Claude está ocupado — tente quando ele parar". The icon's tooltip says "Clique para dar à sessão do Claude o nome desta aba" and also tells when the session lost its name. "(Branch)" names now count as names given by Claude, not by the person (tab rename suggestions, session-name memory). Logged in `events.log` (`NOME sessao herdada|sem_nome`, `NOME reaplicar … resultado=ok|ja_tem|falhou`, `NOME renomear … resultado=ok|ocupado|falhou`). Needs the new `bethstudio-web.exe`.
- 🟢 **Ao retomar, aceitar copiar a conversa para a conta logada** (2026-12-15, Atualizado 2026-12-28: also answers the account screen of Claude Code 2.1.358, only with the plain **Continue**) — asked by Rodrigo; optional, **off by default**: **Configurações > Retomar sessões > Depois da restauração > Ao retomar, aceitar copiar a conversa para a conta logada** (`"agent_resume": {"account_copy": true}` in `web-settings.json`). After the Claude Code login is switched to another account (the first one hit its weekly limit), resuming a conversation started on the old account shows two screens that hold the resume until someone answers: "This session belongs to another account" (Exit Claude Code / Change login / Copy to <account> and continue; the cursor may start on any of them) and then "Copy this session to <account>?" (Continue / Go Back, cursor on Go Back). With the option on, every terminal where the Studio has just typed the resume command (restore after a host crash, WSL drop, `bethstudio-tool restaurar terminais`, waking from hibernation, **Retomar** / **Retomar todas**, the combined pause, **Reiniciar sessão**) is watched for 2 minutes: if the first screen shows up the Studio picks **Copy to … and continue**, and on the second one **Continue**, with the same choice the phone uses (arrow keys one at a time, the screen re-read until the cursor is on the option, only then Enter; never a blind Enter). If the cursor does not get there after 2 tries, nothing is confirmed and a tray notice says which terminal is waiting. Terminals the Studio did not resume are never touched; the watch ends early once the Claude input box stays on screen for 15 s. Logged in `events.log` (`CONTA troca pane=N tela=1|2 conta=<account> origem=retomar|acordar|reiniciar escolha=copiar_e_continuar|continuar resultado=ok|falhou`) and `host-life.log`. Copying shares the conversation (and the files Claude read) with the logged-in account. The phone menu card also recognizes both screens (the first one has no key footer). Fixtures in `bethstudio-web/testdata/claude_menu_screens.json` (text from the real screens, escapes in the style of the real ones). Needs the new `bethstudio-web.exe`.
- 🟢 **Perguntas do Claude em painel** (2026-12-17) — asked by Rodrigo ("às vezes a pergunta se perde na conversa e fica difícil responder; às vezes é um monte de perguntas"); optional, **off by default**: **Configurações > Chat do agente > Perguntas do Claude em painel**. When the last answer of the Claude session in a terminal ends its turn with questions, the terminal header shows a discreet chip (**3 perguntas**) that opens a side panel over the terminal (not modal). Each question shows the section it came from, buttons for the options it found and a short text field, plus **Pular**; **Responder** (or Ctrl+Enter) types ONE message into the terminal with only the answered ones — `Respostas às suas perguntas:` then `1. «pergunta resumida» → resposta` — the same way the chat sends (paste, then Enter after a pause). **Dispensar** hides them until the next answer. Source: the session transcript Claude writes (`.jsonl`, the same file as the agent chat; WSL through `\\wsl.localhost` only while the distro runs), never the screen; only the tail is read (512 KB, up to 2 MB when the last answer is huge), only when the file changed AND has been quiet for 1.5 s, cached by size and time, nothing read at all with the option off. Detection is a heuristic without AI: sentences ending in "?" (not inside code blocks, inline code, URLs, quotes, tables or headings), every item of a list under a section such as "Pendências", "Perguntas", "Decida", "Dúvidas", "Com você" or a line like "Preciso que você decida:", and options when written: "sim ou não", "a) … b) …", "Opção A/B", "continua ou sai?", "A, B ou C?", a short list right after a question ("1. … 2. …"), and Sim/Não for "Faço?", "Posso…?", "Quer que eu…?". Up to 15 questions of 200 characters. Nothing is shown while Claude works, and nothing is sent if Claude started working again or the conversation moved on (checked again in the transcript right before sending); when Claude's own question menu (AskUserQuestion) is pending the panel stays out (the phone already shows that menu as buttons). Answered or dismissed sets are remembered per session and message in the browser. **Phone**: with the option on, the same list appears collapsed above the message field of a Claude terminal ("3 perguntas do Claude"), with option chips, a field, Pular, Dispensar and Responder; route `POST /api/phone/chat/questions` behind the phone login. Studio routes: `POST /api/chat/questions {pane}` and `/api/chat/questions-enabled {on}` (the switch is saved in `chat-view.json`). Question text never goes to a log. Not in the remote Studio or detached terminal windows.
- 🟢 **Fila de mensagens ao agente** (2026-12-04) — optional, **off by default**: **Configurações > Retomar sessões > Fila de mensagens ao agente**. With it on, the terminal of an agent (Claude, Codex, Grok…) gets a thin strip at the bottom ("N mensagens na fila · agente ocupado/pronto/aguardando você"). While the agent is busy you write the next message there instead of interrupting it: **Alt+Enter** in the terminal moves the cursor to the queue box (Enter adds, Shift+Enter breaks the line, Alt+Enter or Esc goes back to the terminal). The Studio sends the next queued message by itself when the agent becomes ready, typed into the terminal the same way as a paste plus Enter (as "Falar" does), **one at a time**: it waits for the agent to become busy and ready again before the next, and **never sends while the agent waits for a permission/approval from you** or in a state the Studio cannot classify (Codex/Grok need their screen in view to count as ready). In the strip each message can be edited, deleted, moved up/down or sent right now (still refused while a permission is pending), and the whole queue can be paused. The queue is saved on the PC (`message-queue.json`, atomic write with `.bak`), keyed by the agent session id when known (otherwise by tool, terminal kind, distro and folder), so it survives a Studio restart and a terminal recreated by the restore. The messages are private: `events.log` only gets lines like `FILA enfileirou pane=3 total=2` / `enviou` / `pausou`, counts and states only, never the text. Needs the Studio window loaded (it reports each agent's state every ~1.5 s); only on the PC (not in the remote Studio, the phone or detached terminal windows).
- 🟢 **Hibernar agentes parados** (2026-12-09, Atualizado 2026-12-10) — optional, **off by default**: **Configurações > Sessões e processos > Hibernar agentes parados** (switch, minutes — default 30, 5 to 1440 —, Claude Code on, Codex shown as unavailable, and how many are hibernated now). Inspired by ORCA's agent hibernation, to free memory and processes with dozens of agents open. A **Claude Code** that finished its turn, waits for nothing and nobody is looking at exits (`/exit`) after N minutes idle; the terminal stays, back at its shell, with a strip "Hibernado — volta ao abrir". When the terminal shows up again in any page (main window, detached window, phone, remote Studio, agent chat) or a message for that session arrives in the message queue or the bridge inbox, the Studio types the **Retomar sessões** command (`claude --resume <id>`) plus the original options it read from the process (`--model`, `--permission-mode`, `--dangerously-skip-permissions`, `--add-dir`…, and the **Papéis de agentes** file `--append-system-prompt-file "<data dir>/papeis/i-<hash>.md"`, also as `/mnt/c/...` on WSL, accepted only inside the Studio's own `papeis` folder, with the `i-<16 hex>.md` name, no shell characters and while the file exists), waits for Claude to appear again (up to 90 s) and only then accepts typing; meanwhile the terminal refuses keys (Ctrl+C passes) so nothing lands in the shell. It hibernates only when **all** hold, continuously for N minutes: the option is on and the terminal is not marked **Nunca hibernar este terminal** (terminal right-click menu; also remembered by session); exactly one Claude in the terminal (by process), with an open session from the resume hook and the same session in Claude's own registry; the turn ended per the screen (phase "pronto" and the screen shows an empty input box or just the `Try "…"` hint, no permission/choice, nothing in the footer about background tasks/shells/agents; the window confirms the up to 16 terminals it watches, and for the others the Studio reads the screen itself through the bridge, with the same rule, only when everything else already holds — at most one read of up to 6 terminals every 20 s, each terminal at most every 5 min; the N-minute clock keeps counting between spaced reads, a read showing it busy or any other block resets it, and a fresh read confirms right before `/exit`; the screen colors are stripped first, which also fixes the watched terminals never confirming; it also understands current Claude Code screens: a top border with the session name, the dimmed prompt suggestion in the empty box (not typed text), and the `← N agents` shortcut to the machine-wide background agents, the same number in every session; an open agents panel with subagent rows, background shells/tasks, a running turn, a permission prompt or real typed text still count as busy) **and** per the transcript (last main-chain record is `end_turn` or `turn_duration`), with the transcript and its subagent folder untouched for N minutes and under 300 MB; nobody viewing it (foreground in any page, or watched by the phone / remote Studio, or an open chat); nothing waiting for it (queue, bridge inbox, a notice asking for permission); no active children of the agent (any shell or anything under one, another agent, or a child started more than 90 s after the agent; MCP servers started with it, `conhost` and the Studio's own hook don't count); the agent's parent is an interactive shell (not `-c`/`-Command`/`/c`, so exiting can't close the terminal); and every option on the original command line is a known one with a simple value (otherwise it can't be repeated safely). At most 2 per minute and one at a time. If Claude doesn't return to the shell within 60 s (no agent process **and** the hook closed the session), it gives up with "Não hibernou" and types nothing else; if resuming fails it says so ("O Claude não voltou", **Dispensar**) and never types the message into the shell. State is saved in `hibernados.json` (durable write with `.bak`) before typing anything and survives a Studio restart on the same host (a new host discards it; the session stays in Retomar sessões). Logs: `events.log` `HIBERNA ...` lines with terminal numbers and states only; `host-life.log` with the first 8 characters of the session id. **Why nothing hibernated** (2026-12-10): with the option on, `events.log` gets one `HIBERNA resumo` line 1 minute after it is turned on and then every 10 minutes — terminals, terminals with an agent, how many pass the cheap checks now, how many are counting idle time and for how long the oldest has, how many are hibernated, how old the window's latest report and the process reading are, the count of terminals per blocking reason (`filhos ativos`, `na tela`, `a janela não relatou`, `sem leitura de tela` = waiting for the Studio to read its screen, `tela mostra ocupado` = a read saw Claude working or text in the box…), how many screens the Studio read itself (`leituras_tela`), the process names of the active children that blocked (`filhos: node=8 bash=5`, names only, no arguments) and the reasons from the transcript check (`fundo: …`). Only numbers, reasons and process names: no screen, conversation, path or command. The same per-reason count shows in Configurações under the switch ("Por que não hibernaram", refreshed every 10 s while the section is open) and in `GET /api/hibernate` (`blocks`, `diag`). Left out for safety: Codex and other agents (no per-terminal session id), macOS (the process reading used is Windows + WSL), terminals whose screen could not be read, env vars set only on the command line (`X=1 claude`). Design: `docs/superpowers/specs/2026-12-09-hibernar-agentes-design.md`. Needs the new `bethstudio-web.exe`.
- 🟢 **Comentar mudanças e enviar ao agente** (2026-12-04) — optional, **off by default**: **Configurações > Retomar sessões > Comentar mudanças e enviar ao agente**. With it on, the diff of **Mudanças** (Pasta da guia) shows a **+** on hover over a line number: click it (Shift+click for a range, up to 40 lines) to open a small comment box under the line (Ctrl+Enter saves, Esc cancels without closing the panel). Comments show under their lines and can be edited or deleted; a bar under the panel title shows "N comentários" (all comments of that folder, across files), **Limpar** and **Enviar ao agente**. Sending builds ONE prompt — "Revise estes comentários sobre as mudanças atuais e corrija o que fizer sentido:" then, for each comment, `arquivo:linha(s)`, the quoted code lines (each `> `, at most 12 lines of 240 columns) and the comment text — and types it into the chosen agent terminal exactly like the chat does (paste, then Enter). If the folder has several agent terminals you pick the target; if the agent is busy and **Fila de mensagens ao agente** is on you can queue it instead; while the agent waits for a permission, "Enviar agora" is refused. A long prompt (over 100 words or 1000 characters) goes by file like a long Falar text (the agent receives a short instruction to read the file); the prompt is capped at 60000 characters and the UI says how many comments were left out (send again for the rest). Optional "Apagar os comentários depois de enviar" (off). Comments are saved in this computer's browser storage (`localStorage`, per folder and file, up to 200 per folder), keep the code text, and are found again by content when the diff changes; if the lines no longer exist they stay, marked **desatualizado**. Comment texts never go to `events.log` or `host-life.log` (the queue only logs counts). With the option off the panel is exactly as before. Not saved on macOS WebViews that drop `localStorage` between launches.
- 🟢 **Estado do agente pelo gancho** (2026-12-08) — optional, **off until you turn a side on**: **Configurações > Sessões e processos > Estado do agente pelo gancho**. Turning it on writes a hook for Claude and for Codex (Windows, WSL or macOS). The hook reports working, waiting on you, or ready, and prints nothing the agent could read. The sidebar, the message queue and the coordinated pause trust a recent report: working stays valid for 45 minutes (each tool use refreshes it) and a permission can stay for 2 hours. A permission or a spinner still visible on the screen wins over a hook that said ready, so the queue does not type into a prompt it can see; a hook that only said ready does not release the queue while the screen is hidden. With no recent report, the screen reading is used as before. Codex asks you to trust the new hook once (`/hooks`). Sessions already open pick it up the next time they start. Only on this computer.
- 🟢 **Servidores MCP para todos os agentes** (2026-12-08) — optional, nothing is written into the agents until you press **Aplicar nos agentes**: **Configurações > Sessões e processos > Servidores MCP para todos os agentes**. One list (name, command, one argument per line, optional `NAME=value` lines) is saved on this computer and then written into Claude, Codex, Grok, Cursor, Muse Code and OpenCode, on Windows and on each WSL distro (on a Mac, into that Mac). The name `beth-ponte` is refused and the bridge entry is never edited. A server you already added by hand under the same name, with a different command, is left as it is. The first change to a file keeps a copy beside it named `.beth-mcp.bak`. **Tirar dos agentes** removes only entries whose command still matches the list. The list lives in `mcp-catalog.json` (mode 0600); `events.log` records counts only. It applies to sessions opened afterwards. The remote Studio and the phone cannot open this list.
- 🟢 **Papéis de agentes e nota de progresso** (2026-12-10) — optional, **off by default**: **Configurações > Sessões e processos > Papéis de agentes** (inspired by Maestri and Conductor). A library of roles (name + instructions) ships with four editable pt-BR models — **Revisor**, **Testador**, **Implementador**, **Documentador** — plus **Novo papel** and **Restaurar os modelos**; **instructions per repository** (folder + text, kept on this PC, never in the repo) apply to every agent the Studio opens in that folder or below. When on, opening **Claude Code** or **Codex** through the Studio injects the text: **Nova aba** shows **Papel (opcional)** after choosing Claude or Codex; each **phone launcher** gets a **Papel** field (Configurações > Celular; the phone keeps the PC's choice); opening the agent in another folder from the terminal's address bar applies the repository instructions and the note. The Studio writes the combined text to `<data dir>/papeis/i-<hash>.md` and the typed command only gains the path: `claude --append-system-prompt-file "<file>"` (appended to Claude's system prompt) or `codex -c "developer_instructions=Leia o arquivo <file> …"` (on WSL the path is `/mnt/c/...`). Other agents and the switch off leave the command unchanged. **Nota de progresso** (second switch, off by default): the agent is asked to keep `.beth/notas.md` in its folder (Tarefa, Progresso, Decisões, Próximos passos); the Studio adds `.beth/` to `.git/info/exclude` for Windows/Mac folders (the instruction asks the agent to check it on WSL), never `.gitignore`. Agent terminals get a **Nota** button in the header that opens a panel with the file, re-read every 3 s while open. For other features: `GET /api/papeis/instrucao?papel=&cwd=` → text and `POST /api/papeis/comando` → command (Go: `papelInstrucaoPara`, `papelAgentCommand`). Not in this version: the note on the phone. A Claude opened with a role hibernates like any other (since 2026-12-10: the hibernation accepts the role file in the Studio's `papeis` folder and puts it back on resume); Codex does not hibernate at all, with or without a role. Design: `docs/superpowers/specs/2026-12-10-papeis-agentes-design.md`. Needs the new `bethstudio-web.exe`.
- 🟢 **Automações agendadas** (2026-12-04) — optional, **off by default** (global switch off, nothing runs): **Configurações > Retomar sessões > Automações agendadas**. Register a prompt to run by itself: name, agent (Claude, Codex, Grok, Gemini, OpenCode, Cursor), shell and working folder, the prompt text, and a schedule in the PC's local time zone: every day at HH:MM, chosen weekdays at HH:MM, every N minutes, or a 5-field cron. At the time the Studio opens a terminal (same path as the phone shortcuts), starts the agent and types the prompt (paste plus Enter, like the message queue); with "Reaproveitar" it uses an existing terminal of that agent in that folder that is waiting. **The prompt is only typed after the Studio recognizes the agent process in the terminal** (otherwise the run fails and nothing is typed, so it never lands in a shell). **Check before running (precheck)**: none; a command of yours that must exit 0 (runs on this PC with your permissions, 30 s default, never logged); only if no terminal uses the folder; only if the agent of that folder is idle. Safety: a run missed because the Studio was closed or the PC asleep never fires in bulk: at most ONE, the latest, and only if it is within "rodar uma vez até N min depois" (0 = never); an automation never runs twice at once; global limit of executions per hour (default 6, up to 60); nothing fires while the PC is at the urgent process level (650 processes / 120 consoles). Each automation has its own switch, **Executar agora** and a history of the last 100 runs (ok / pulada / falhou with the reason, never the prompt or output). Saved in `automations.json` (atomic write with `.bak`); `host-life.log` only gets id, name, time and result. The Studio must be open (or in the tray); only on the PC, the remote Studio and the phone are refused. Spec: `docs/superpowers/specs/2026-12-04-automacoes-agendadas-design.md`.
- 🟢 **Tarefas isoladas em git worktree, commit/push/PR com um botão e tarefa a partir de issue** (2026-12-10) — optional, **off by default**: **Configurações > Sessões e processos > Tarefas isoladas (git worktree)**. Register repositories (name, terminal — Windows or a WSL distro, which decides where git runs: inside WSL for WSL repos —, folder, optional tasks folder, ignored files to copy such as `.env`, optional preparation and cleanup scripts, default agent and base branch); the list is saved in `tasks.json` in the Studio data folder (mode 0600), never in the repository, and can only be edited on the PC. With it on, **Nova aba** shows **Tarefa isolada…**: pick the repository, a name, the agent (Claude, Codex, Grok, Gemini, OpenCode, Cursor or none), an optional first request and an optional **GitHub/Gitea issue** (link or `#12`; title and body are fetched with the git credential and sent as the agent's first prompt, and the branch becomes `beth/issue-12-…`). It runs `git worktree add` into `<repo>/.beth-worktrees/<slug>` (kept out of git by `.git/info/exclude`) on a new branch `beth/<slug>` from the current (or chosen) branch, copies only listed files that git ignores, runs the preparation script and opens a terminal there with the agent. The same window lists open tasks (repository, branch, terminal, ahead/behind and uncommitted files) with **Ir/Abrir**, **Commit e PR** and **Arquivar** (cleanup script, closes the task's terminal, `git worktree remove`, optionally deletes the branch; whatever would be lost — uncommitted files, unpushed commits, open terminal — is shown and must be confirmed first). **Commit e PR** (task card, or the **Mudanças** tab of the folder panel for any git folder): file list, a message box with **Gerar do diff** (no AI) and **O agente escreve** (pastes a request into the task's agent, which writes the message into a file inside `.git`; the window picks it up), then `git add -A` + commit (repository hooks run; files that look like secrets — `.env*` except examples, `.pem`, `.key`, `.p12`, `.pfx`, `.p8`, `.cer`, SSH keys, `credentials.json` — are refused), `git push -u origin <branch>` (never `--force`) and a pull request (draft optional): GitHub with `gh` if installed, otherwise the REST API with the token from `git credential fill`; Gitea through its API with the same token; without a token, a link to create the PR on the site. The token is never saved, logged or shown. Not on the phone yet.
- 🟢 **Permitir e Negar no chat** (2026-12-31) — asked by Rodrigo: when Claude Code asks for permission ("Do you want to proceed?"), the chat of the Studio (every chat style) and the phone page show a card with what is about to be allowed (the tool and the whole command, file change or address, as plain text) and the buttons **Permitir** and **Negar**, so there is no need to open the terminal. **Permitir** always means the plain "Yes" of the dialog and **Negar** the "No" (or Esc when the dialog has no "No"); the other options ("Yes, and don't ask again…") stay below with the agent's own words and are only used when clicked. Nothing is answered automatically and no button takes the focus. **It only answers the request you read**: each request gets its own identification, and before confirming the PC reads the terminal again and checks that the same request is still there; if it changed, left or was already answered (double click, another device, late tap), nothing is confirmed and the card says so. While a request is open, sending a message does not type into the terminal: it goes to the queue or stays in the box. When the dialog is not recognized for sure (it does not fit in the terminal window, the agent shortened the text, there is no plain "Yes", as in plan approval), there are no buttons, only the notice with the shortcut to the terminal; on the phone the options are still listed on the terminal screen view. Works for Claude Code; Codex and OpenCode dialogs are not recognized yet and keep the notice. In read-only mode and in the remote Studio the notice stays as before. Needs the new `bethstudio-web.exe` (API level 9).
- 🟢 **Chat do agente no celular** (2026-12-04) — optional, **off by default**: in a terminal's conversation on the phone page, a new button in the header (a speech-bubble icon, or a terminal icon when the chat is on) switches between the **terminal screen** (as before) and the **chat**: the same conversation of the Claude session drawn as bubbles (you on the right, the agent on the left), Markdown with code blocks that have **Copiar**, a **copy** button always visible on each bubble (no hover on a phone), tool actions as one tappable line ("3 arquivos lidos, 1 comando"), day separators, "Mostrar anteriores", typing dots while the agent works, and a "O agente espera uma resposta no terminal" band with **Abrir** when a permission or choice is on screen. Sending still uses the phone's own box below (text, microphone, image, quick keys), so nothing changes there. The choice belongs to each terminal and is remembered on that phone (since 2026-12-24; before, one choice changed all terminals); it follows the phone theme. Read-only and only for Claude sessions the Retomar hook recorded (others say why there is no conversation); the PC keeps its own view setting. Needs the new Studio (restart from the tray) and a reload of the phone page. Routes: `/api/phone/chat/poll|older|close`, behind the phone login; changing the view or the default stays on the PC. **Text size (2026-12-10)**: the A−/A+ of the "Texto e tema" menu now acts on the view that is open: in the chat it scales the bubbles (text, code, tables, action lines) from 80% to 250% of the default (about 39 px; default unchanged at 100%), and the message box grows with it; on the terminal screen it keeps 10 to 20 px (default 13). Each view keeps its own size on that phone. **Files (2026-12-26)**: a file the agent cites in its text becomes a card under the bubble with name, size, **Ver** (video, audio, image, PDF, text and Markdown open full screen inside the page; going back closes the file, not the terminal) and **Salvar** (iPhone: the share sheet, to Photos, Files or WhatsApp; other phones: a normal download). At most 4 cards, then "Mostrar mais". Only files cited by the agent in the conversation open in that terminal; files that may hold a password or key and the Studio data folder never leave the PC (the card says so). Read-only, behind the phone login. Routes: `/api/phone/chat/files`, `/api/phone/file/<code>` (random code, valid for 6 hours). **Zoom in the file viewer (2026-12-28)**: pinch, or **−** / **+** in the header with the percentage between them (tap it to go back to 100%). Text and Markdown change the letter size from 80% to 300% and the lines wrap again to the screen width; the passage being read stays in place and the size is remembered on that phone. Images go from fitting the screen to 800%, with one finger to move around and a double tap to zoom in or fit again; PDF pages go up to 500% and are redrawn sharp when the fingers lift. Video and audio have no zoom. **Sending state (2026-12-28)**: a message sent from the phone shows at once as a bubble at the end of the chat, with its state below: **Enviando…**, **Na fila: o agente lê quando puder** (the agent is busy and Claude keeps it in its queue), **Entregue ao PC**, or **Não enviada** in red with **Tentar de novo** and **Editar**. The bubble leaves when the real message arrives in the conversation; if it does not show up in 30 s, the phone says so and offers **Ver terminal**. On the terminal screen, and for agents without a readable conversation, the state is a line above the box. The PC now confirms each message (`POST /api/phone/message`) after typing the text and the Enter, and never types the same message twice, so trying again is safe; messages not sent survive a reload. Messages Claude reads from its queue in the middle of a turn now appear in the chat, on the phone and on the PC (before, they never did). Confirmation and queue need the new `bethstudio-web.exe`; with an older one the phone sends as before and says **Enviada ao PC**.
- 🟢 **Sugestão do Claude no celular** (2026-12-10, Atualizado 2027-01-02) — on by default, hide it in the phone's **Texto e tema** menu (**Sugestão do Claude acima do campo**, remembered on that phone). In a Claude Code terminal open on the phone (terminal screen or chat), what is in Claude's input box on the PC shows above the phone's message field: the dimmed **next-prompt suggestion** Claude offers (the one accepted with Tab on the PC) as "Sugestão: …", or text already typed in the PC box as "Na caixa do PC: …". **Enviar** sends it: a suggestion is pasted as text plus Enter; a draft gets only Enter, since the text is already there. **Editar** brings the text into the phone field to adjust; for a draft, sending first clears the PC box (Ctrl+E Ctrl+U, Delete and Backspace per line, never Esc or Ctrl+C, so a running turn is not interrupted) and waits until the PC shows it empty; if it can't, nothing is sent and the text stays on the phone. Long text shows the beginning with **mais**/**menos**. The line disappears when the PC box changes, and the generic `Try "…"` hint is not offered. Read by the Studio from the screen it already sends to the phone (same box reader as Hibernar agentes parados), only for terminals where the Claude process runs, only while the phone is looking at that terminal and only when it changes: no extra screen reads. Works in the browser and in the iOS/Android app (same page). Needs the new `bethstudio-web.exe` and a reload of the phone page. In the phone app's native chat (test) the same line sits above the field, in Portuguese or English, with the same **Enviar**, **Editar** and hide switch (in the chat's ⋮ menu); there the suggestion also goes away while you have something typed and while Claude works. Needs a new app build; no new Studio, except that a PC draft brought with **Editar** is only remembered as such across Chat | Terminal with the new one.
- 🟢 **Menus do Claude como botões e botão "/" no celular** (2026-12-13) — asked by Rodrigo; on by default for Claude Code terminals on the phone page (browser and the iOS/Android app, same page). **Menus as buttons:** when the Claude screen on the PC shows a choice menu (`/mcp` and its submenus, `/model`, `/config`, `/theme`, `/memory`, `/permissions`, the AskUserQuestion selection question, the permission prompt, the "trust this folder" prompt…), the phone shows a card above the message field with the title (or the question), the details above the options (for a permission prompt, the command being approved), the options as large buttons (number, label and the value/description column, group titles of `/mcp`), the option under the PC cursor outlined, **mais N acima/abaixo** when the list scrolls, and **Voltar (Esc)**. Tapping an option: the Studio re-reads the menu from the latest screen, finds the option by its label, sends the arrow keys one by one, re-reads the screen until the cursor is on it (up to 3 rounds; if the list scrolled or the first arrow only left a search box, it corrects) and only then sends Enter; if the cursor never gets there, nothing is confirmed and the card says so. Option numbers are not typed (in some menus a number confirms at once, in others it only moves the cursor). A submenu (e.g. a server in `/mcp`) replaces the card. While the card is showing, the quick-key row (1/2/3, arrows, Enter, Esc) is hidden, so the permission prompt is answered by the card and not twice. The detector is per agent (only Claude Code now; Codex can be added) and runs on the screen the Studio already sends to the phone, only when it changes; real screens from Claude Code 2.1.345 are in `bethstudio-web/testdata/claude_menu_screens.json`. **Botão "/"**: a new key before 1 in the quick-key row of Claude terminals opens a searchable list of Claude Code commands (built-in, with a short Portuguese description) plus the project and user commands and skills (`.claude/commands/*.md`, one subfolder level, and `.claude/skills/*/SKILL.md`, in the terminal folder and in `~/.claude`; WSL terminals through `\\wsl.localhost`; `description`/`argument-hint` from the front matter; skills with `user-invocable: false` left out). Tapping a command that only opens a list or shows something (`/mcp`, `/model`, `/resume`, `/context`, `/config`, `/usage`…) sends it with Enter right away; commands that take an argument or clear/close something (`/compact`, `/clear`, `/init`, `/rename`, `/exit`, project commands and skills…) go into the phone field (in front of what is already there) to complete and **Enviar**. Route `GET /api/phone/commands?pane_id=N`, behind the phone login. Needs the new `bethstudio-web.exe` and a reload of the phone page.
- 🟢 **Chat do agente: qualquer caminho de arquivo ou pasta abre com um clique, e dá para copiar** (2026-12-31) — asked by Rodrigo; in the PC chat, the four styles, in the agent's messages and in yours. A click (or **Enter** with the focus on it) opens text, code and images in the Studio's file viewer, and a folder in the Studio's files panel (the arrow at the top goes back to the terminal's folder). PDF, audio, video, Office, compressed and CAD files open in the PC's default program. Programs, shortcuts and any other type are never opened: the click only shows them in the folder. With the mouse or the focus on the path a small button copies it, without the line number (**Ctrl+C** with the focus does the same); the text does not move and has no other mark. Recognizes Windows paths (with spaces), WSL, `~`, Git Bash (`/c/...`), `file://`, relative to the terminal's folder (also `../`), with `:line`, Markdown links and code blocks without a language. The line number is not used to scroll the file, as in the terminal. Web addresses, commands, routes such as `/api/x`, dates and `e/ou` stay as text, and so do network folders. In doubt it stays text: a file name alone needs backticks, and a relative folder needs the slash at the end. The disk is only read on the click, so long conversations do not get slower. Not on the Mac yet.
- 🟢 **Chat do agente: abrir PDF, imagem, áudio e vídeo citados** (2026-12-30) — asked by Rodrigo; in the PC chat, the four styles. When a message names one of these files, an **Abrir** button appears next to the path, which stays as text to read and copy. An image also shows a thumbnail under the paragraph; it opens in the chat's viewer. PDF, audio and video open in the PC's default program. Works with Windows paths (also with spaces), WSL paths (in that terminal's distro), paths relative to the terminal's folder, Markdown links and images, and files you mention in your own message. A web address ending in one of these types gets a button that opens the browser; nothing is downloaded before the click. A file that does not open says why (**arquivo não encontrado**, empty, content of another type, WSL off), and a click looks for it again. Programs, scripts, shortcuts, HTML and network folders never open from the chat. Not on the Mac yet, where the chat does not resolve local paths.
- 🟢 **Chat do agente: sugestão do Claude no campo** (2026-12-30) — asked by Rodrigo; in the PC chat, the four styles, Claude Code only, Windows and WSL terminals, side by side or chat only. The next message Claude Code suggests (gray text after "❯" in the terminal) shows in gray in the empty message field. **Tab**, the right arrow or the **Usar** button puts it in the field to review; it is never sent by itself. It goes away when you type, while Claude works and when it leaves the terminal. Text typed in the terminal and Claude's own hints (`Try "…"`) are not shown. It is read from the terminal screen the Studio already receives: Claude Code does not record it anywhere else.
- 🟢 **Chat do agente: a mensagem aparece na hora, com o estado do envio** (2026-12-30) — asked by Rodrigo; in the PC chat, the four styles. Pressing Enter puts the message in the conversation at once and frees the field; several in a row stay in order. Under each one: **Enviando…**, **Enviada**, **Na fila do Claude** (Claude is busy and will read it) or **Não enviada**, with the reason, **Tentar de novo** and **Pôr no campo**. When the same message arrives in the recorded conversation it takes the place of the provisional one. If it does not show up in 30 s, the chat says so and offers **Ver o terminal**, **Enviar de novo**, **Pôr no campo** and **Dispensar**; nothing is sent twice by itself. The list survives switching tabs and F5. With **Fila de mensagens ao agente** on, its messages show there too, with **Editar**, **Enviar agora** and **Tirar da fila**. After a send the conversation is read every 250 ms for up to 15 s (before: every 2 s).
- 🟢 **Chat do agente: comandos com "/" e botão Compactar** (2026-12-30) — asked by Rodrigo; Claude Code only. Starting a message with **/** opens the list of commands above the field, `/compact` first, then your own commands and skills and the project's (also on WSL and with another Claude profile). Arrows choose, Enter or Tab completes, Enter on a complete command sends, Esc closes. Commands marked **abre no terminal** answer only on the terminal screen; after sending one, **Ir para o terminal** goes there. From 50% of the context, **Compactar** appears next to the context and asks before sending `/compact`. Reading the commands of another profile, and those at the repository root from a subfolder, needs the new `bethstudio-web.exe`.
- 🟢 **Chat do agente: ditado dentro do campo** (2026-12-30) — asked by Rodrigo; in the message field and in **Responder**. The microphone records right there: live level graph, time, level, **Pausar**, **Reiniciar**, **Cancelar** (Esc) and **Transcrever**. **Transcrever** puts the text in at the cursor, to review. The send arrow (or Enter in the field; **Enviar** or Ctrl+Enter in **Responder**) finishes the recording, transcribes and sends it with what was already written; if the agent is working, the arrow takes the place of the stop button until the dictation ends or is canceled, and the message goes to the queue. Nothing is sent if the transcription fails, comes back empty or the recording has no sound, if you cancel (Esc), or if you leave the chat before it is ready: the text then waits in the field. Right-click the microphone (or Down arrow, or Shift+F10) to change the microphone or open **Ajustes de áudio e histórico…**, the **Falar** window without recording. Leaving the chat while recording turns the microphone off and still transcribes: the text is in the field when you come back, and if the transcription fails the audio is kept to try again (until the Studio page reloads). The **Falar** button of the tab bar also records in the field when the focus was in the chat; the one of the terminal opens the window as before. Only one of them records at a time.
- 🟢 **Chat do agente: estilo Limpo** (2026-12-30) — asked by Rodrigo; optional, **off by default** (the default stays **Balões**): **Configurações > Chat do agente > Estilo do chat: Balões | Fluido | Margem | Limpo**. A quiet page with plenty of white space: your message in a light gray block on the right, the answer without a box, code in a thin-bordered box with a copy icon. A header shows the conversation name (when the agent or you gave it one), the state (**Pronto**, **Trabalhando**, **Esperando você**), the message index, search and menu. Each agent action is one line with an icon (**Leu src/lib/datas.ts**, **Editou … +4 −1**, **Executou …** with **erro**); in a long series the first ones share a line. The last answer shows its model and the tokens written, when the conversation records them. When the agent waits for an answer in the terminal, a card shows the command (if there is only one running) and **Abrir o terminal**. Steps fold at the end, changed files, index, search, width, **Alt+↑/↓** and **Cor dos balões** work as in Fluido. PC only, like the other styles.
- 🟢 **Chat do agente: estilo Margem** (2026-12-28) — asked by Rodrigo; optional, **off by default** (the default stays **Balões**): **Configurações > Chat do agente > Estilo do chat: Balões | Fluido | Margem**. The column holds only what you asked and what the agent answered. The record (time, how long it worked, actions, errors, internal notices such as "Stop hook feedback") sits in a narrow margin on the left, level with the first line it describes; click the work to open its steps, or the notice to see its original text. Your message is a light band in the same column, in the **Cor dos balões** color, and a long one shows six lines and **Ver tudo**. Copy and listen appear with the mouse or the keyboard, and stay visible on the last answer. While Claude works, the running action stands out; when it waits for an answer in the terminal, the notice appears right above the message box. In a narrow panel the margin becomes a small line above each block. Steps, search, index, shortcuts, changed files and **Passos do agente** work as in Fluido.
- 🟢 **Chat do agente: estilo Fluido** (2026-12-22, Atualizado 2026-12-22) — approved by Rodrigo; optional, **off by default** (the default stays **Balões**, unchanged): **Configurações > Chat do agente > Estilo do chat: Balões | Fluido**, remembered on this machine. One central column for messages and box; the agent's answer has no bubble, yours keeps the **Cor dos balões** color. While Claude works, its steps (short narration, actions, thinking) show live, with the running action highlighted; when it answers, the steps fold into one line and the answer stays: **Trabalhou 6 min, 12 ações, 2 com erro, alterou chat.ts e mais 2 (+48 −12)** (hover lists the files; the +/− is left out when it cannot be known for every edit). A click opens it. A turn that ended without an answer (interrupted, or stopped at an action) stays open, and so does one that ends while you are reading further up. What you open or close by hand stays that way through new messages, the end of the turn and switching to the terminal and back (until the Studio page reloads). **Passos do agente: Recolher no fim** (default) **| Sempre abertos** appears only with Fluido. **Largura do chat** changes the column (680, 760 or 1120 px) and lines of text stay about 80 characters. Ctrl+F opens the folded steps that hold the result. **Files changed**: under the answer of a finished turn that edited files, a list with name, folder and +/− per file (the first 5, then "mais N"; the +/− is left out when it cannot be known). A click opens that file in **Mudanças**; when git has nothing to show (already committed, ignored, outside a repository), the list says why and shows the edit recorded in the conversation. Files changed by a shell command or by a subagent are not listed. **Your messages**: a button next to the search opens an index of what you wrote (one line, time, day) with the current point marked; arrows and Enter work, Esc closes, and a click goes to the message even when it is far up. It says when older messages are not loaded and loads them. **Alt+↑ / Alt+↓** (⌘⌥↑ / ⌘⌥↓ on the Mac; changeable in **Atalhos**) go to your previous and next message while the focus is in the chat. Motion only for what arrives live and for opening and closing, and none with reduced motion. Design: `docs/superpowers/specs/2026-12-22-chat-fluido-design.md`.
- 🟢 **Chat do agente: compositor completo, busca, contexto e balões neutros** (2026-12-04, update c) — all inside the optional chat (default stays "Só terminal"). **Composer**: order [anexar] [microfone] ........ [enviar/parar]. **Anexar** (paperclip) opens the system file picker; images become removable thumbnails, any other file is copied like the terminal does (`C:/tmp/bethstudio/...`, `/mnt/c/...` in WSL terminals) and becomes a chip with its name plus the path at the cursor; dropping or pasting any file works too. **Microfone** opens the same **Falar** dialog (same recorder, meter, pause, transcription) but the text is INSERTED at the cursor of the chat box for review and is never sent; the terminal's own mic still pastes into the terminal. **Parar**: while the agent is busy and the box is empty the send button is a square that sends Esc to the terminal (tooltip "Esc interrompe"). With **Fila de mensagens ao agente** on and the agent busy, Enter queues the message and the footer shows **N na fila** (click opens the queue strip); otherwise Enter sends as before. The **draft** is kept per agent session (survives tab switch and F5, up to 40 drafts, only in this browser, never logged). Footer: **contexto 138 mil tokens (69%) · Sonnet 5.5** from the `usage` of the last assistant message in the transcript (counts and model name only, never content; no cost, since the loaded transcript is partial); the percentage appears only when the window is known: **Configurações > Chat do agente > Janela de contexto** (Automática | 200 mil | 1 milhão; Automática knows Claude opus/sonnet/haiku, assumes 200 mil and 1 milhão once a turn passes it, and shows no percentage for unknown models). **Ctrl+F** searches the conversation (messages and action chips, accent- and case-insensitive): top bar, highlights, Enter/Shift+Enter, "3 de 12", Esc closes; it expands older messages, folded long messages and action groups as needed. A small **⋯** menu offers **Exportar para Markdown** (messages, one line per action, images as paths; downloads a `.md`). **Balões**: new setting **Cor dos balões** — **Neutro** (new default: your bubble in solid "ink" with inverted text, the agent's on the theme surface with a 1px shadow, no blue), **Destaque do tema** (the previous accent tint) and **Âmbar** (own amber tones, contrast checked in light, dark and navy). Notices Claude injects as user turns (task notifications, system reminders, local command output, "[Request interrupted…]") show as ONE discreet centered line (for example `Agente "X" terminou`) that expands to the original text in mono, never as a "Você" bubble. Long messages (yours and the agent's) fold at about 12 lines with a fade and **Ver mais / Ver menos**; text keeps a reading width of about 72 characters inside the bubble; name and time are small in the group footer. Phone app unchanged.
- 🟢 **Chat do agente: Responder uma mensagem** (2026-12-28) — asked by Rodrigo; on the PC (Balões, Fluido, Margem) and on the phone. **Responder** sits next to copy in each agent message. It opens the message quoted as in an e-mail (lines with `> `), or only the selected part; **Enter** at the end of a quoted line opens an answer line, and quoted lines can be edited or deleted. The microphone writes at the cursor. **Ctrl+Enter** (PC) or **Enviar** sends through the same path as the chat field (queue, busy agent, the phone's delivery state); with a question open on the agent's screen it does not type over it. The agent receives a first line saying which message it answers (with the time), then each answered item with its answer; with an answer only at the end, the short beginning of the message. A sentence in the window says what will be sent. An answer starting with `/` or `!` does not become a command. On the PC the window moves by its title bar and does not darken the chat; on the phone it is full screen. Closing keeps the answer in that message. Sent answers show the quote small above; the index and the search read only the answer. In the phone app with its own recorder, the window has no microphone button (use the keyboard's).
- 🟢 **Chat do agente: caminho de imagem abre com um clique** (2026-12-28, Atualizado 2026-12-30: now with a thumbnail and **Abrir**, see "abrir PDF, imagem, áudio e vídeo citados") — asked by Rodrigo; in the three styles of the PC chat. An image path in the agent's answer (between backticks, loose in the text or in a Markdown link) opens in the chat's image viewer with a click, or **Enter** with the focus on it; the arrows go through the images of the conversation. The text looks the same: only the mouse shows the link and the hint **Ver imagem**. In WSL terminals `/mnt/...`, `/home/...`, `~` and paths relative to the terminal's folder work; `~` needs the terminal to be inside the user's folder. Paths with spaces work between backticks. Network paths (`\\server\...`) and paths with `..` never open. Fenced code blocks did not change.
- 🟢 **Grupos: o agente volta pelo nome** (2026-12-29) — asked by Rodrigo. An agent of a group that leaves and comes back in a **new** conversation takes its place again when it has the name the person gave to the terminal, the tab or the session (`/rename`, `--name`), on the same side (Windows or the same WSL distro). It keeps its coordinator, its place in the map and the bridge permissions. Nothing changes when the name is repeated or generic, when the previous conversation can still be resumed, or when the person removed that agent from the group.
- 🟢 **Botões no mapa e grupos em "Todos os terminais"** (2026-12-29) — asked by Rodrigo. In the group map, the selected agent shows **Abrir conversa** (chat view) and **Terminal** next to its card and at the top of the side panel; a double click goes to the terminal; long names take two lines. In **Todos os terminais** (grid button), when there are agent groups: one filter per group, the group name on each card and in the search, **Abrir mapa**, **Abrir grupo**, and the closed agents with **Retomar conversa**. Without groups the window is unchanged.
- 🟢 **Configurações em janela separada** (2026-12-29) — asked by Rodrigo; Windows program only, **off by default** (Settings still open as the box inside the Studio). **Abrir em janela separada**, next to the close button, or a double click on the title bar, moves Settings to its own Windows window, in the same section; it replaces the maximized box. From then on the Settings button and shortcut open that window, until **Voltar para dentro do Studio** (remembered on this PC). There is only one: asking again brings it to the front in the section asked for. It remembers size and position (and comes back to a visible monitor if the old one is gone), closing it does not close the Studio, and it closes with the Studio. A change made in one window shows in the other at once, including the theme preview. Costs two more processes while open. In the browser, on the phone and on the Mac nothing changes. Needs the new `bethstudio-web.exe`.
- 🟢 **Claude Studio: Abrir site** (2026-12-29) — asked by Rodrigo. Each provider of the ready list has a button that opens its account page (balance, top-up and keys) in the browser, also when adding a provider. A provider with a custom address has no button.
- 🟢 **Chat do agente para Codex e OpenCode** (2026-12-29) — asked by Rodrigo. The same optional chat (**Só terminal | Chat | Os dois**, still off by default; Balões, Fluido and Margem; phone page too) now also works in terminals running **Codex** and **OpenCode**, on Windows and in WSL. The Studio finds the conversation from what the agent's own process shows: the thread lock Codex holds open, and the conversation title OpenCode puts on the terminal. It never uses "the newest file in the folder". When it cannot be sure (two agents in one terminal, two OpenCode conversations with the same title in the same folder, OpenCode data in another folder) it says so and shows no conversation. `/new` and `/resume` are followed (Codex: within about 15 s). Codex shows the context percentage with the window it reports; OpenCode shows only the tokens. Claude-only parts (**Perguntas do Claude em painel**, the Claude Studio chip) do not appear there. **Parar** sends Esc twice in OpenCode, as it asks. Read-only: OpenCode's database is opened read-only, in WSL by the bridge's Linux program inside the distro, and a stopped distro is never started. Not on macOS yet. Design: `docs/superpowers/specs/2026-12-29-chat-codex-opencode-design.md`.
- 🟢 **Chat do agente: a conversa do Claude como mensagens** (2026-12-04, fase 1) — optional, **off by default** (default view "Só terminal", exactly as before; with it nothing is read and nothing is drawn). The terminal of a Claude Code agent whose session the Retomar hook recorded gets a button in its bar (and Ctrl+Shift+K, configurable in Configurações > Atalhos, and the terminal right-click menu) with three views: **Só terminal**, **Chat** (the conversation drawn as messages over the terminal) and **Os dois** (side by side). The choice is remembered per agent session (survives a Studio/host restart); **Configurações > Chat do agente** (its own page since 2026-12-22, in **IA e voz**, together with **Perguntas do Claude em painel**; **Sessões e processos** keeps a shortcut to it) sets the default view for all agent terminals and whether the model's thinking is shown (off). The chat is read-only: it reads the transcript file Claude writes (`.jsonl`; Windows and WSL, the latter through `\wsl.localhost` and only while the distro is running, never `wsl.exe` on the hot path), so it never scrapes the screen. Only the tail of the file is read (files of 1 GB are fine), followed by offset, with `/clear` and `/resume` handled as a new session. Tools are collapsible items with their result; compaction shows as a separator; a rewound branch is not mixed in. What you type in the chat goes to the terminal exactly like typing (paste plus Enter); pasting a screenshot (Ctrl+V or the context menu) or dropping image files on the box saves the image like the terminal does (`C:/tmp/bethstudio/clipboard-images`, `/mnt/c/...` in WSL terminals) and puts the same `![image](path)` text at the cursor, with a small thumbnail chip that removes it before sending; plain and multi-line text paste is unchanged; a past message can be put back in the box with **Reenviar daqui** (sent as a new message, it does not rewind). When the agent waits for a permission or an agent screen (`/model`, choices) the chat shows "O agente espera uma resposta no terminal" with a one-click switch to the terminal. At most 6 conversations are read at once, only for terminals in view in Chat/Os dois modes; a reader nobody asks about for 30 s is dropped. `events.log` only gets counts and states (`CHAT leitor pane=3 linhas=120 ignoradas=2 lido=48KB`), never conversation text. When the terminal's Claude is attached to a background session of Claude's own daemon (`/bg`, `claude --bg`; that session has no terminal of its own), the chat shows that session, linked only through Claude's attach journal and roster (client pid + creation time, never "the newest file"); with no confirmed link it says why ("sem_terminal", "sessao_trocada", "sem_arquivo") instead of guessing. Not in the phone (it keeps the screen view), the remote Studio or detached terminal windows; Grok and other agents have no chat yet (Codex and OpenCode: see the entry above). **Visual "Mensageiro com balões"** (2026-12-04): your messages on the right in accent-tinted bubbles, the agent's on the left, consecutive messages of the same side grouped, HH:MM in the group footer, day separators (Hoje/Ontem), Markdown with code blocks that have a **Copiar** button, a "N novas mensagens" pill when you scrolled up. What the agent does (read, edit, command, search, web, task) is a one-line chip under the bubble with an icon, the short argument, a +/- line count for edits and a status dot; click opens input and result; several in a row fold into "N ações". The box at the bottom grows up to 8 lines, has a send button and shows "Claude está trabalhando…" with typing dots. The terminal bar has a visible three-position control **Só terminal | Chat | Os dois** (Ctrl+Shift+K still toggles terminal and chat); in **Os dois** the divider is draggable (arrows too, double click resets) and the width is remembered; in a narrow area terminal and chat stack. Theme tokens only, light and dark. Design: `docs/superpowers/specs/2026-12-04-chat-nativo-design.md`. **Update 2026-12-04 (b)**: the day pill no longer covers message text (opaque strip with a fade); **Alt+Enter** and **Ctrl+Enter** break the line like Shift+Enter (Enter sends; nothing is sent while an IME is composing); message text is selectable and each bubble has a discreet **copy** icon (copies the original markdown, shows "Copiado"), and expanded action chips copy the input and the result separately; **Configurações > Chat do agente > Largura do chat** (Confortável | Larga (default) | Tela cheia, only in "Só chat"; "Os dois" and narrow panes are unchanged); images in the conversation (your pasted `![image](C:/...)`, the attached thumbnails and local images the agent shows) open in a dark viewer (Esc, click outside or X close; arrows move between images; "Abrir no Explorer" and "Copiar caminho"; a missing file shows "imagem não encontrada"); scrolling up no longer snaps back while the agent works or new messages arrive.
- 🟢 **Reiniciar com pausa combinada** (2026-12-02). Restarts the host (and
  applies a pending `bethstudio-host.exe.new`) without losing the agents'
  work. Tray → **Avançado** → **Reiniciar o host com pausa combinada…**, or
  Configurações → Retomar sessões → **Avançado** (closed by default) →
  **Reiniciar com pausa combinada…** (moved under Avançado on 2026-12-03). The window lists the
  terminals with an agent and their phase. **Avisar e esperar** sends, through
  the agent bridge and only to the agents that are **running**, a message from
  "Beth Studio" (marked as sent by the Studio at the user's request, asking
  only to finish the current step, write `HANDOFF-beth-studio-<date>-<session>.md`
  in the project folder without overwriting anything, and answer `PRONTO <n>`).
  Ready and waiting agents get nothing. Live list (pronto / terminando / sem
  resposta), deadline 2 to 30 min (default 5), **Esperar mais**, **Continuar
  sem esse** and **Cancelar** (tells the agents they can go on). Then the
  Studio copies the terminal recipe to `<dados>\pausa\`, checks that every
  live terminal is in it and that each agent's conversation file exists and
  grew (red items block until you click **Seguir mesmo assim**), and restarts
  the host only after **Reiniciar o host…** and **Sim, reiniciar agora**. The
  usual restore recreates the terminals; the sessions are resumed in batches
  of 3 (huge or already ended sessions stay in the Retomar bar, as before) and
  each agent that was working gets "Reiniciamos o Beth Studio. Leia o seu
  handoff e continue." when it is back on the bridge. Agents without the
  bridge (Codex, Grok, plain terminals) or without **Ouvir sozinho** show up
  as "sem resposta" and you decide. The state survives a Studio restart
  (`pausa-combinada.json`), a host crash in the middle goes straight to the
  resume step, and `events.log` gets `PAUSA` lines with counts only. Only on
  the PC. Design: `docs/superpowers/specs/2026-12-02-pausa-combinada-design.md`.
- 🟢 **Qual agente roda em cada terminal** (Atualizado 2026-11-24). A colored chip —
  **Claude**, **Codex**, **OpenCode**, **Cursor**, **Grok**, **Gemini** — on
  the terminal grid, the sidebar, the tab bar, the phone list and the phone grid, so a
  free terminal is easy to spot. It comes from the processes, not the screen
  or the chat title (a tab named "Commit And Push" still shows **Cursor** when
  `cursor-agent` is running there; a screen that still shows `claude --resume …`
  is not counted, nor an agent left running as a background server, like
  `codex app-server`): every 15 s the Studio reads processes on Windows (and
  each WSL distro that is already running) and on macOS (`ps` +
  `WEZTERM_PANE` from the process environment). The terminal is the process's
  `WEZTERM_PANE` (in WSL since patch 0205). A WSL terminal opened by an older
  host is matched by folder, only for agents attached to a terminal, and only
  when the number of such agents and terminals in that folder is the same. The
  **Agentes** filter counts them and the search finds "codex", "grok"…; the
  phone **Modelo** key uses it too.
- 🟢 **Processos deixados pelos agentes** (Atualizado 2026-11-28). Once a minute the
  Studio looks at the Windows process tree and at every WSL distro that is
  already running (it never starts a stopped one) for processes an agent
  started by command (agent → shell → dev server, build, script) that are
  still running, including the ones left behind after the agent exited.
  Past the limit (default 30 min) it shows a Windows notification from the
  tray and a bell with the count in the tab bar (it does not push the terminal
  down); a click opens the list with each process (name, Windows/WSL, PID,
  how long, memory, CPU of the last minute, the agent's folder, command
  line) and **Encerrar** (the whole agent command the process belongs to:
  for a pipeline like `find / | head -3` it ends the agent's shell for that
  command and everything under it, never the agent itself or an older
  shell; the PID's start time is checked first), **Ignorar** and
  **Lembrar em 1 h**. Nothing is ended
  without a click. Claude's MCP servers, hooks of the Studio and anything
  with "mcp" in the command line are left out. Configurações → **Sessões e
  processos** turns it off or changes the limit. Every kill goes to
  `host-life.log`. **Ignorar** and **Lembrar em 1 h** are saved
  (`agent-procs-hold.json`) and survive restarting the Studio while the same
  process lives; a process already announced is not announced again.
  Since 2026-11-29 it also finds leftovers whose parent is already gone
  (Windows does not end children when the parent exits): the bash that
  Claude Code runs each command in (it sources `.claude/shell-snapshots`)
  and Git Bash tools such as `tail -F` / `grep --line-buffered` watching a
  task's output. They show as "o agente já saiu".
- 🟢 **PowerShell ou cmd como administrador numa aba** (Atualizado 2026-11-29).
  Nova aba → PowerShell or cmd → **Abrir como administrador**. Windows asks
  for UAC once; only that terminal is elevated, the Studio and its host are
  not. The tab runs `bethstudio-tool.exe --admin-shell`, which starts an
  elevated copy of itself that runs the shell in its own ConPTY and talks to
  the tab over a private named pipe (current user and SYSTEM only, one
  instance, no network). Each side checks the other: same
  `bethstudio-tool.exe`, the agreed PID, the elevated token and a random
  secret, so a normal program cannot type into the elevated shell or read
  what is typed. Leaving the shell closes the tab; closing the tab ends the
  elevated shell. An admin terminal shows a shield instead of its kind icon
  (header, sidebar), found from the process tree. Not on the phone or the
  remote Studio. Two one-way pipes (one synchronous duplex pipe deadlocked).
- 🟢 **Pastas de trabalho fora do exame do Defender** (Atualizado 2026-11-29).
  Own page, Configurações → **Antivírus**: one list with the Studio's folders,
  the project folders and build caches, and any folder picked with
  **Adicionar pasta…**, each with a switch showing whether it is excluded now
  (read from the Defender event log, event 5007, which needs no admin).
  **Aplicar** asks UAC once for what goes out and once for what comes back.
  It lists the folders the terminals work in (for
  example `C:\mcu
epo`) and the build caches of Go, npm, pnpm and Rust;
  tick them, or pick another folder, and one UAC adds them all to the
  Defender exclusions (checked after, as for the Studio's own folders).
  Folders that are too broad (a whole drive, Windows, Program Files, the
  user folder, Downloads, Desktop, Documents, Temp) are refused. Windows
  only shows the exclusion list to an administrator, so the Studio keeps
  the ones it added and offers **Remover** for each.
- 🟢 **Limites para o que os agentes deixam rodando** (Atualizado 2026-11-29).
  Leftovers of an agent that already exited (automation Chrome/Edge with
  `--remote-debugging`/Playwright/Puppeteer, MCP servers, Git Bash `tail`/`grep`,
  the Claude command `bash`) are ended on their own after 15 min, with a line
  in `host-life.log`; a live agent is never touched (Configurações → Sessões e
  processos → **Encerrar sozinho as sobras de agente**, on by default). An
  agent whose tree passes 4 GB gets a tray notice with its terminal and what
  weighs most. Inside WSL, when Linux `MemAvailable` falls under 10%, a notice
  names the biggest programs there. The recipe now keeps the session's
  folder for a WSL terminal whose shell reported only `/`.
- 🟢 **Aviso de memória quase no fim** (Atualizado 2026-11-29). When committed
  memory (RAM + page file) passes 85% of the limit, a tray notification names
  the programs using the most, summed by name (for example "vmmem 28 GB;
  node.exe (12) 6 GB"), at most every 30 min, and the line goes to
  `host-life.log`. On 2026-11-29 the limit (80 GB) stayed full from 15:24 to
  16:10 with free RAM: WSL held 28 GB and the rest was spread over 676
  processes; the host died and the PC froze.
- 🟢 **Sessão com histórico gigante não é retomada sozinha** (Atualizado 2026-11-29).
  With "Retomar sessões" on automatic, a Claude session whose history file is
  over 300 MB is left as an offer (with its size) instead of being resumed,
  since resuming reads the whole history into memory (a 1.3 GB one exhausted
  the PC's memory on 2026-11-29).
  **Atualizado 2026-11-30:** a session with no recorded conversation (Claude was
  opened and closed without a message, so there is no `.jsonl` file; `claude
  --resume` would answer "No conversation found") is not offered and not typed
  in the terminal; the Studio logs "sessão X sem conversa gravada; não retomada".
  **Atualizado 2026-12-03:** the restore and the "Reiniciar com pausa combinada"
  apply the same rule, and the Retomar bar now lists the sessions left out with
  the reason ("histórico de N MB", "sem conversa gravada", "você tinha saído do
  Claude"). **Retomar todas** skips the huge ones and the ones with no recorded
  conversation; a huge one is resumed only by its own **Retomar mesmo assim**
  button, and one with no conversation has no resume button (only **Esquecer**).
  A session with no recorded conversation is never swapped for another session
  of the same folder. (On 2026-12-03 a 1.4 GB session left in the bar by the
  pause was typed by **Retomar todas**.)
- 🟢 **Retomada continua depois de reabrir o Studio** (2026-12-03). The sessions
  still to be resumed after a restore or a "pausa combinada" (new terminal, old
  terminal, session) and the Retomar bar are saved in `<dados>\retomadas.json`.
  A Studio restarted in the middle (for example "Reiniciar Beth Studio" in the
  tray) continues on the same host where the other one stopped and shows the
  bar again. Before typing, it checks that the terminal still exists, that the
  session is not already open in another terminal and that the terminal has no
  agent running; then it types nothing. A resume that was being typed when the
  Studio closed is not typed again: it goes to the bar as "o Studio fechou
  enquanto digitava: confira o terminal" (and is left out of **Retomar todas**).
  On another host the list is dropped (those terminals no longer exist).
  `events.log` gets `RETOMAR` lines with counts. (On 2026-12-03 the Studio was
  restarted after 21 of 34 sessions and the new one resumed none.)
- 🟢 **Por que o host saiu** (2026-11-30). The Studio keeps a read-only handle on
  the host and, when it exits, writes in `host-life.log` the exit code (hex,
  with its meaning: killed, Rust abort, out of memory, DLL init failure) and the
  state of Windows at that moment (processes, consoles, commit, free RAM). The
  host's stderr goes to `host-stderr.log` (rotated at 1 MB).
- 🟡 **Ponte dos agentes do WSL pelo Linux** (Atualizado 2026-12-03). Optional,
  in Configurações → Ponte de agentes: WSL agents run the bridge's MCP server
  as a Linux program (`bethstudio-ponte-linux-amd64`, built from the same
  `ponte_mcp.go`) instead of `bethstudio-tool.exe` through interop, so each
  agent no longer adds a Windows process, a console and a `wslhost`. The
  Studio listens on the Windows address of the WSL network (port 47920,
  agent routes only, Studio token required, follows the address after a
  reboot) and writes `ponte-wsl.json`; **Liberar no firewall** creates the
  inbound rule (UAC, TCP 47920 from 172.16.0.0/12 only), **Testar** connects
  from the distro, **Ligar** re-registers the bridge in the WSL Claude. Off by
  default. Not yet tested end to end.
  On both paths the agent now shows its Claude session name (or just the
  folder, never `wsl-\usr\local\...`), and the bridge follows the session the
  Claude is actually in (read from Claude's session registry by its pid), so
  after `--resume` or `/clear` the **Ouvir sozinho** hook and `ponte_aguardar`
  use the same queue. A bridge server left behind by a Claude that died, or by
  the session before a resume, leaves the list and hands its queue and name to
  the new one. The hook wakes a session at most twice for the same unread
  message, so a message nobody can read no longer loops.
  **Broken registration check (2026-12-03).** The WSL registration now holds
  only literal paths (`sh <data>/bethstudio-ponte-launch.sh <server> ponte-mcp
  --lado wsl`); the launcher that copies the server off `/mnt/c` lives in that
  file, rewritten by the Studio. Before, the whole script went inside the
  registration and the Studio ran `claude mcp add` through `wsl.exe -- bash`,
  whose login shell emptied every `$` in it (`exec "" ""`), so no WSL agent
  could join. **Verificar** and the Studio at start (Windows and the WSL
  distros already running; read only) now spot a broken registration (empty
  launcher, empty argument, old inline form, `$` in it, missing program or
  launcher) and show **⚠ Registro estragado** on the card and a bar at the
  top with **Registrar de novo**, which first copies `~/.claude.json` to
  `~/.claude.json.antes-ponte-<data>`. Nothing is rewritten without a click.
  **Ponte v2: native Linux program, guaranteed delivery, diagnosis
  (2026-12-03).** With this option on, **Registrar** on the WSL side (Claude,
  its Ouvir sozinho hook, Codex, Grok, Cursor) installs the Linux program at
  `~/.local/bin/bethstudio-ponte` and registers that path directly, with
  literal arguments (no `sh -c`, no `$`, no `bethstudio-tool.exe` through
  interop). The program finds the Studio by itself (`~/.config/bethstudio/ponte.conf`,
  then the default-route gateway) and reads the token only from a file (its
  local copy is mode 600). Old WSL registrations keep working; the diagnosis
  marks them "registro antigo" and **Registrar de novo** migrates them. The
  Studio updates the installed program at start when it changed. Every
  message now has a number and stays in the inbox until the receiving agent
  confirms it got it; a reply lost on the way is delivered again, a resend
  with the same id is not duplicated, and a new process of the same agent
  (reopened Claude, `/mcp`) gets what the old one never read. The sender sees
  each message as enviada/guardada → entregue → lida with the new tool
  `ponte_estado` (or `ponte estado` in a terminal) and gets one notice if it
  is still not delivered after 10 minutes. **Diagnosis** at the top of the
  bridge screen: "Ponte: N de M agentes conectados" (the agents the Studio
  sees running in its terminals) and, for each one off the bridge, why
  (broken or missing registration, old registration, WSL port closed, MCP
  server not connected, old client) with the button that fixes it
  (**Registrar de novo**, **Liberar no firewall**). **Registrar tudo**
  (2026-12-03) runs every registration the list asks for, one tool and side
  at a time, and moves the "ouvir sozinho" hook of that side too when it was
  on; the firewall stays a separate button (needs admin). In a terminal:
  `bethstudio-tool.exe ponte diagnostico` (in WSL,
  `~/.local/bin/bethstudio-ponte ponte diagnostico`). `events.log` gets
  `PONTE ATRASO`, `PONTE REENTREGA`, `PONTE RECONEXAO`, `PONTE ENVIO-RECUSADO`
  (ids and reasons only, never text). Needs only the new Studio and tool; the
  host does not restart. Design: `docs/superpowers/specs/2026-12-03-ponte-v2-design.md`.
- 🟢 **Aviso de processos demais** (Atualizado 2026-12-17). Two levels. At
  550 processes or 100 consoles (conhost + OpenConsole) a tray notification
  says so at most every 4 hours, or sooner if the total grew by 50 since the
  last one. At 650 processes or 120 consoles an urgent one ("Risco de
  travar") comes right away, at most every 30 minutes. On 2026-11-29, at 676 processes and 95
  conhost, programs started failing (0xc0000142), the host died and the PC
  froze.
  The notice says who opened them: each Studio terminal (by `WEZTERM_PANE`,
  so WSL agents count under their terminal), agents outside the Studio, and
  agent leftovers whose parent already exited. A single terminal with 40 or
  more processes gets its own notice (an agent opening programs to test and
  not closing them).
  **Atualizado 2026-12-15:** the notice also says what piles up by program +
  command line ("Quem mais acumula: powershell wsl-clip-image.ps1 ×87 (6,1 GB,
  86 órfãos)"), orphans first, not only by terminal or agent. 85 orphaned
  `powershell.exe` had fallen under "Windows e outros programas", which the
  notice does not list.
  **Atualizado 2026-12-17: Terminais parados.** The notice only gave numbers
  and did not say what to close. It now fires exactly as before but has a
  destination: clicking the Windows notification (both "Processos demais
  abertos"/"Risco de travar" and "Processos demais num terminal") opens the
  Studio on a **Terminais parados** list, and the same notice stays in the tab
  bar as a warning icon (yellow, red when urgent) until the count drops below
  the limits or you click **Dispensar aviso**, for whoever was away from the
  PC. Also opened by hand from the **Gerenciador de tarefas** ("Terminais
  parados" button) and **Configurações > Sessões e processos > Ver terminais
  parados**. One line per host terminal: tab name, folder, what runs (Claude,
  Codex, WSL, PowerShell…), how long it has been idle (for an agent, since its
  turn ended or it started waiting for you, from the same phase the message
  queue, Início and Hibernar agentes parados use; for a shell, since its
  process tree last used CPU, "pelo menos" when the Studio only saw it from
  then), its processes and consoles (conhost/OpenConsole under it) and memory.
  Longest idle first; **Agente trabalhando** is folded at the end and never
  pre-selected. The top says "N processos e M consoles abertos no computador.
  Fechar os selecionados libera ~X processos"; terminals idle for 1 hour or
  more start selected. Per line and for the selection: **Hibernar** (Claude
  only: the same `/exit` + resume-on-open as Hibernar agentes parados, works
  even with that option off; refused with the reason when the turn is not
  over, a question is open, the input box has text, the terminal is on screen,
  or a message is queued) and **Fechar** (confirmed inside the panel, never a
  native dialog, with a warning when agents are among them; sends the same
  kill as "Encerrar terminal…"). Nothing is closed or hibernated on its own.
  No new process scan: it reuses the 15 s reading. API `GET /api/parados`,
  `POST /api/parados/hibernate {pane}`, `POST /api/parados/dismiss` (local
  Studio only).
- 🟢 **Fuga de memória: aviso, Encerrar pelo celular e freio de emergência** (Atualizado 2026-11-29).
  Every 15 s the Studio follows each process's memory (private bytes on
  Windows, RSS in WSL). One that grew 2 GB in 10 min, or passed 8 GB, shows
  in the tab-bar gauge and on the phone page (red banner with **Encerrar**),
  with its terminal or agent, and as a tray notice. When Windows memory
  reaches 95% (or WSL is under 3% free), the Studio itself ends the leaking
  process that grew the most, only if it belongs to a Studio terminal or an
  agent (never the Studio, never a program opened outside the terminals),
  and logs it. On 2026-11-29 the PC froze twice with nobody at it.
- 🟢 **Muitas cópias do mesmo programa** (Atualizado 2026-11-29). Every 15 s
  the Studio counts, on Windows and in each running WSL distro, how many live
  copies of each program were opened in the last 2 min. 20 new copies (10 for
  a Go test or a program running from the temp folder) show in the tab-bar
  gauge ("N cópias de X (owner), abertas nos últimos 2 min", with **Encerrar
  todas**), on the phone page (red banner, **Encerrar todas**) and as a tray
  notice. Programs that normally have many copies (shells, consoles, browsers,
  the Studio itself) are left out. With 50 copies or more still being born,
  the Studio ends them all by itself, only if they belong to an agent or a
  Studio terminal or are a test from the temp folder (never the Studio), and
  logs it. On 2026-11-29 a Go test re-ran itself in a chain: hundreds of
  50 MB copies until Windows memory ran out and the PC froze three times; no
  single process grew, so the leak check did not see it.
  **Atualizado 2026-11-30:** while a restore is running, and for 3 min after it
  (and after each resumed session), copies of agents and of WSL are not
  reported or stopped: they are children of the restored terminals (restoring
  37 terminals resumed 25 Claude sessions at once and raised a false alarm).
  The brake for tests from the temp folder stays on.
  **Atualizado 2026-12-15:** `(udev-worker)` in WSL is left out: systemd-udevd
  starts a short worker for each vmbus/hv_sock channel that `wsl.exe` opens
  and closes (about 288 per minute with a healthy WSL), so "64 cópias de
  (udev-worker)" was a false alarm.
- 🟢 **Celular: esconder os avisos de processos do PC** (2026-12-26) — asked by
  Rodrigo. The red banner on the phone page (many copies, orphans, memory leak)
  has **Esconder**: it hides the programs listed there for 12 h on that phone;
  another program still shows. In the list's ⋮ menu, **Avisos de processos do
  PC** turns them all off (on by default) and **Voltar a mostrar os escondidos**
  undoes it. The PC keeps its own notices and automatic protection.
- 🟢 **Processos órfãos acumulando** (2026-12-15). In the same 15 s reading
  (no extra scan), the Studio groups the Windows processes whose parent
  already exited by program + command line. 5 or more orphan copies of the
  same command show in the tab-bar gauge, in Início → processos pesados and
  on the phone page (red banner), as "N cópias órfãs de powershell
  wsl-clip-image.ps1 (quem abriu já saiu), 6,0 GB", with **Encerrar os
  órfãos** (asks for a second click; ends only the orphan copies of that
  command, checking each start time, never the Studio or Windows system
  processes), **Ignorar** and **Lembrar em 1 h**, plus a tray notice (again
  after 6 h, or when 10 more pile up). Unlike "Muitas cópias", it does not
  depend on the last 2 min. On 2026-12-15 a WSL service had left 85
  orphaned `powershell.exe` (~6 GB, one per WSL crash) and the PC reached
  827 processes with no notice pointing at them. Windows only: in Linux
  every orphan is adopted by init, like the services.
- 🟡 **Painel do WSL2 nas Configurações** (2026-12-15). Configurações → **WSL2**
  (Windows only, only on the PC) shows each installed distro as **Desligado**,
  **Iniciando…**, **Ligado** or **Travado** (listed by `wsl -l --running` but
  not answering, e.g. `Wsl/Service/E_UNEXPECTED`; before, that looked like
  "ligado"). For a running distro: uptime, memory used/free, swap, the disks
  mounted under `/mnt` (not the Windows drives, WSLg or autofs placeholders)
  and the ZFS pools with their health, the `limite-memoria` service (running
  or not, its limits and its last kills), how many WSL terminals are open in
  the Studio and the configured start command. A **Risco de travar** box
  appears when this WSL boot's log has the signs that come before the hang:
  `hv_vmbus: ... contiguous failed` (fragmented memory), `No buffer space
  available` (hv_sock ENOBUFS) or the OOM killer (read from the journal with
  `sudo -n`, or from `dmesg` without it; refreshed every minute). Reading the
  state never starts a stopped distro. Actions, only when you click them and
  confirm: **Iniciar** (starts the distro and runs the start command, e.g.
  `init-wsl2`, in a visible terminal, warning that Windows may ask for UAC),
  **Parar a distro** (`wsl --terminate`), **Desligar o WSL**
  (`wsl --shutdown`, then `--shutdown --force` if WSL is hung) and
  **Reiniciar o WSL** (shutdown and start). The confirmation says how many
  WSL terminals will close and offers to reopen them through the Studio
  restore (same folders, names and agent sessions): after a restart they
  reopen on their own after the start command; after a stop the restore
  banner asks (never restarts WSL by itself); unticked, they are not
  reopened. One action at a time. Shortcuts: open `.wslconfig` in the editor,
  edit the `limite-memoria` limits (writes `/etc/limite-memoria.conf` as root,
  copy in `.bak-studio`, restarts the service) and view its log. Each action
  goes to `host-life.log` and `events.log` with who asked. The phone does not
  show this panel yet.
- 🟡 **Memória do WSL nas Configurações** (Atualizado 2026-11-29). Configurações →
  Terminais → **Memória do WSL** reads and writes `memory=` in the `[wsl2]`
  section of `%USERPROFILE%\.wslconfig` (copy in `.wslconfig.bak-studio`),
  shows the PC's RAM and what the WSL runs with now. **Salvar e reiniciar o
  WSL** runs `wsl --shutdown` and the WSL terminals reopen on their own (WSL
  init, same folders, agent sessions). When WSL falls and its last memory
  reading was under 15% free, the reopen banner says so and suggests raising
  the limit.
- 🟡 **O WSL caiu, o Studio não: reabrir os terminais WSL** (Atualizado 2026-11-29).
  When WSL terminals vanish from the list at once and the distro stopped or
  came back up less than 3 min ago, the Studio keeps their recipe (instead
  of saving the host without them) and the restore banner asks "O WSL caiu e
  N terminais WSL fecharam. Reabrir…?" **Reabrir** runs the usual restore
  for just those terminals: starts WSL, runs the WSL init (`init-wsl2`)
  when folders are missing, recreates them in the same folders and resumes
  the agents' sessions. Closing tabs on purpose does not count (WSL stays
  up). Configurações → Sessões e processos → **Se o WSL cair, reabrir
  sozinho** skips the question. Not yet tested with a real WSL crash.
  (Atualizado 2026-12-15) A frozen distro (still listed by `wsl -l --running`
  but not answering) counts as fallen, and every terminal that closes in the
  burst enters the question. Besides the banner (no **Fechar**, it stays until
  someone answers, and it comes back if another restore ran in between), a
  **Windows notification** from the tray icon says "O WSL Debian caiu: N
  terminais fecharam" and, when clicked, brings the Studio (even hidden in the
  tray) to the banner with **Reabrir**. A paired **phone** shows the same
  warning with **Reabrir** / **Agora não** while its page is open (there is no
  push to a closed phone app). The recipe of the closed terminals is kept in
  `%APPDATA%\bethstudio\quedas-wsl\` (last 20) and shows up in the start page
  lists and in `bethstudio-tool restaurar listar`, even after "não reabrir".
- 🟢 **Avisos do Windows com o nome "Beth Studio"** (2026-12-15). The Studio
  (and the windows it opens: detached terminal, editor, SFTP) declares a fixed
  AppUserModelID (`BethStudio.Studio`), registered under
  `HKCU\Software\Classes\AppUserModelId` with the name "Beth Studio" and its
  icon, and the Beth Studio shortcuts (Start menu, desktop, pinned on the
  taskbar) get the same ID. Before, after an install that kept the host
  running, the notifications showed the renamed file
  ("bethstudio-web.1796946176.running").
- 🟢 **Terminais recriados voltam com o nome** (2026-12-15). The recipe
  (`pane-specs.json`) keeps the name given to each terminal and the name of
  its tab. Every recreation with the host already in use (WSL reopen, the
  saved-list banner, the start page, `bethstudio-tool restaurar`) moves the
  old terminal's name, own appearance and place in its tab to the new one;
  the full-host restore also fills names from the recipe.
  `bethstudio-tool restaurar nomes` reapplies names to terminals that were
  already recreated (matched by agent session, or by folder + distro + title).
- 🟢 **`bethstudio-tool restaurar`: reabrir terminais por comando, sem token** (2026-12-15).
  For agents and scripts: `listar` shows the pending WSL crash, the saved
  lists (with what is missing in the host) and the saved tab layouts;
  `terminais --queda | --lista ID | --arquivo RECEITA.json` recreates what is
  missing through the Studio's own restore (WSL start, init, folders, agent
  resume as configured; `--retomar` resumes on its own), optionally in batches
  (`--lote N`, `--pausa S`, `--mem-min P`: between batches it waits for the
  resumes and checks the WSL free memory, and stops if it stays low);
  `abas --layout ID` puts saved tabs back (the Studio page builds them, as in
  the start page); `nomes` reapplies names; `--simular` only shows. It talks
  to the running Studio through a local named pipe that only the same Windows
  user can open (no token, no network port); every request goes to
  `events.log` / `host-life.log` with the caller's PID and program.
- 🟢 **Lista de terminais que sobrevive a uma queda de energia** (2026-12-01).
  `web-settings.json`, `pane-specs.json`, the notes, the database connections,
  queries and history, the SSH hosts and known keys, the serial profiles, the saved
  passwords, the paired phones and the agent-session notes are written to disk
  before the swap (fsync + rename with write-through). The CPU and RAM limits are too (2026-12-01);
  the agent bridge (ponte), the voice catalog and the caches are still written
  the old way and can be lost in a power cut. `web-settings.json`,
  `pane-specs.json` and `secrets.dat` keep the last good version in
  `<file>.bak`; the others have the history below. When a file is unreadable after the PC freezes or loses
  power (on 2026-12-01 both came back as zeros), the Studio keeps it as
  `<file>.corrupt-<date>`, uses the `.bak` copy and writes a line in
  `host-life.log`, instead of starting empty and losing the terminals and
  tabs. If the new host already has terminals when the previous host's list
  is read, that list is saved as `pane-specs.<host>.json` and the restore
  banner asks: "Ficou guardada a lista de N terminais… Recriar nas mesmas
  pastas e oferecer retomar as sessões?" **Restaurar** recreates only the
  missing terminals without touching the open tabs; **Descartar** keeps the
  copy on disk. "Retomar sessões" now finds the history of WSL sessions
  again (they were all skipped as "sem conversa gravada").
- 🟢 **Cópias das configurações** (Atualizado 2026-12-01).
  Every real change to `web-settings.json`, `secrets.dat`, the SSH hosts, the
  database connections and queries, the paired phones, the favorite themes,
  `shells.json`, `pane-commands.json` and `pane-specs.json` becomes a version
  in `%APPDATA%\bethstudio\backups`: the last 10 per file and one per day for
  30 days (`pane-specs.json`: only the last ones), up to 64 MB. Empty, default
  or unreadable contents never become a version, and the newest and the
  fullest version of each file are never removed. Tabs and panes alone make at
  most one version every 10 min. An unreadable file is replaced by the best
  copy (`.bak` or history), and a banner says which copy was used, its date and
  what was lost. A password vault (`secrets.dat`) that does not open is never
  overwritten: the Studio tries its copies and otherwise refuses to save.
  Configurações → **Cópias das configurações** lists the versions (without
  sensitive values) and has **Restaurar…**; passwords and paired phones need a
  second confirmation, and the open tabs and terminals stay. Optional second
  folder on another disk (off by default), with a visible error when the disk
  goes away. Only on the PC: not on the phone nor the remote Studio. A vault
  that does not open is not replaced by a copy unless the unreadable file could
  first be kept aside (`secrets.dat.corrupt-<date>`); a passing failure of
  Windows to decrypt is tried once more before any copy is used.
- 🟢 **Abrir um terminal não para os outros** (2026-12-01). The console and the
  program of a new terminal are created on a thread of the host made for that,
  one at a time and in order; the other terminals keep echoing while a slow PC
  or an antivirus holds the opening (tested with 10 s per opening: echo of
  another terminal under 20 ms). Opening no longer runs `wsl.exe -l -v`. A
  terminal whose window or split target was closed meanwhile is not left
  hidden. Needs the new host and the new `bethstudio.exe` together.
- 🟢 **Tipo do terminal pelo programa, não pelo título** (2026-12-01). The kind
  of each terminal (sidebar filter, restore recipe) comes from the program the
  host started it with (the host's direct child, found by the process reading
  of every 15 s), also for terminals opened by `bethstudio.exe cli spawn` and
  for those already open in a running host. Before, a Windows terminal opened by
  the CLI whose title an agent changed became "Desconhecido" and was left out
  of `pane-specs.json`. A terminal still unknown enters the recipe as the
  default shell of its side (WSL when its agent session or folder is in WSL,
  otherwise PowerShell 7 or 5.1) with the resume of its agent session; an
  `ssh` typed inside a shell keeps the shell in the recipe.
- 🟢 **Terminal novo sem a sessão do agente que o abriu** (2026-12-01).
  `bethstudio.exe cli spawn`/`split-pane`, and a host started from inside
  Claude Code, no longer pass the session marks of that Claude
  (`CLAUDECODE`, `CLAUDE_CODE_SESSION_ID`, the messaging socket and token...) nor
  the Studio's session to the new terminal. Variables that configure Claude
  (`ANTHROPIC_*`, `CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_USE_BEDROCK`...) stay. List
  in `upstream-wezterm/patches/0218-session-env-marks.md`.
- 🟢 **Restauração que continua depois de interrompida** (Atualizado 2026-12-04).
  While the Studio recreates terminals after a host crash, the recipe being
  restored is kept in `restore-pending-recipe.json` (removed when it ends)
  and the previous recipe is copied to `pane-specs.before-restore.json`. A
  Studio that starts while that file exists (less than 2 h old) recreates
  only the terminals still missing, instead of saving the partial host as the
  new recipe.
  Terminals of the default WSL distro (`wsl.default`, no distro in the
  recipe) now use the default distro's name, so the restore also waits for
  WSL, checks their folders and runs the WSL init (`init-wsl2`)
  before opening them; before, they opened in `/` without the disk mounted.
  The banner shows the restore steps (WSL, folders, init, terminals,
  sessions). WSL init without a question (2026-12-04): when a folder is
  missing and the distro's init is turned on in Configurações, the restore no
  longer asks "Executar o init?" (the question stayed unanswered for 20 min and
  34 WSL terminals did not open). It opens one WSL terminal of that distro in
  the home folder (a home WSL terminal of the recipe, when there is one; if
  not, a new one named after the command, e.g. "init-wsl2"), types the init
  command there (so the UAC of the `.bat` shows as when you type it), waits
  for it to finish and only then opens the other WSL terminals. That terminal
  stays open, whether the init worked or not, and is kept in the recipe like
  any other. The same happens when an interrupted restore resumes, after
  **Reabrir** when WSL crashed, and after **Tentar de novo**. With no init
  configured, the missing-folder terminals stay pending as before.
  When the WSL init passes its time limit, the WSL terminals no longer open
  on their own: the banner asks "O init do WSL (Debian) não terminou em
  5 min." with **Esperar mais** (same limit again), **Abrir os terminais
  assim mesmo** and **Ver o terminal do init**; if the init ends meanwhile,
  the restore goes on as usual. The summary then reads "17 de 17 terminais
  restaurados, sem esperar o init do WSL Debian (não terminou em 5 min)."
  WSL right after Windows starts (2026-12-04): when Windows started less than
  10 min ago, the restore waits up to 5 min (otherwise 60 s) for the WSL
  distro to answer, once per distro, and the banner says so. If it still does
  not answer, its terminals are no longer marked as failed nor dropped from
  `pane-specs.json`: the Windows terminals open, and the banner asks "O WSL
  (Debian) não subiu em 5 min." with **Tentar de novo** (waits again, then the
  usual folder check and the `init-wsl2` run before the WSL terminals open)
  and **Desistir** (the WSL terminals stay saved in the pending list, "N
  aguardando o WSL", and `restore-pending-recipe.json` keeps them until they
  open or are discarded, so a Studio restart recreates them).
- 🟢 **Aba Início: estatísticas e o que está rodando** (2026-12-15) — a tab that can be (re)opened at any time with **Ctrl+Shift+H** (⌘⇧H on the Mac; configurable in Configurações → Atalhos), the **Início** button in **Nova aba**, or **Abrir a aba Início** in a tab's right‑click menu. It shows up first in the tab bar only once opened, has its own ✕, is not saved in the layout and never touches the terminal tabs or the tab restore. It shows: **Este PC** (CPU, free RAM, committed memory, Windows processes and consoles against the 29/11 crash, 676/122, colored by the Studio's own warning levels); **WSL** (VM memory live, and per distro the state ligado/desligado/travado, memory, mounted disks, limite‑memoria and "risco de travar", with a link to Configurações → WSL2); **Terminais e agentes** (Windows/WSL, per tool Claude/Codex/Grok/…/Shell, and each agent esperando você / trabalhando / parado / hibernado; a click goes to the terminal); **Processos pesados** (top memory per program, CPU hogs / memory leaks / many copies and the processes left by agents, with **Encerrar** that asks for a second click); **Avisos recentes** (the same warnings that go to the tray since the Studio opened); **Quedas e restaurações** (the current restore/WSL‑lost banner text with **Mostrar a faixa**, host uptime, last restore and log, and **Restaurar abas e terminais…**, which opens the start page); **Uso de IA hoje** (cost today/month and, with the Medidor de limites on, the Claude/Codex 5 h and weekly limits); **Celular** (paired phones, connected now, last use). It only reads what the Studio already measures: `GET /api/home` returns the counts kept by the 15 s process scan and the tray warnings; the WSL state (`/api/wsl/panel`, which runs wsl.exe) is read only when the tab opens, when the WSL starts or stops, or on the refresh button. Opening it together with the Studio is an option in Configurações → Atalhos, **off by default**.
- 🟢 **Página de início com abas abertas: "Página de início / restaurar abas"** (2026-12-04) — the same start page can be opened on purpose while tabs already exist: **Terminal novo** has a button **Página de início / restaurar abas** (next to **Aba vazia**). There, **Restaurar** only ADDS the picked old tabs: the current tabs are not closed, moved or renamed; a terminal that is already in a tab stays there and is skipped (tabs that are fully in a tab start unchecked and are marked "já está numa aba"); a name that clashes gets a suffix ("ERP (2)"). **Voltar às abas** closes it. Off by default; the automatic page when no tab has a terminal is unchanged.
- 🟢 **Página de início quando nenhuma aba tem terminal** (2026-12-04). When
  no open tab has a terminal (for example after a reboot, when the host came
  back with 40 terminals but the tabs came back as an empty "Aba 1"), the main
  area shows a start page instead of the new-tab board. **Restaurar tudo**
  lists the previous tab layouts found in the copies of `web-settings.json`
  (folder `backups/` and the `.bak`), newest first, with how many of their
  terminals are in the host now; each terminal is found by the same id, by
  the old→new map the restore wrote to `events.log` ("RESTAURA terminal
  era=X … agora=Y") or, last, by its title. The layout that finds the most
  terminals is chosen; checkboxes pick which tabs come back. If a saved
  terminal list (`pane-specs.json`, `pane-specs.before-restore.json`, a list
  kept from another host, an unfinished restore or the copies in `backups/`)
  has terminals the host does not have, they can be picked and are recreated
  first, with the same restore as **Restaurar** in the banner (WSL wait, WSL
  init, missing folders); the tabs are put back when it ends. **Terminais do
  host fora das abas** opens the terminals that are in no tab, in one tab
  (a grid, up to 12 per tab) or one tab per folder. **Resumo**: terminals in
  the host (Windows/WSL), agents running and waiting, Windows processes and
  consoles, host uptime and the last restore, plus the last lines of the
  restore log. **Terminal novo** shows the usual new-tab board. API:
  `GET /api/start`, `POST /api/start/recreate` (`bethstudio-web/start_page.go`).
- 🟢 **Consumo alto de CPU** (Atualizado 2026-11-29). Every 15 s the Studio
  measures the CPU of each Windows process and of each process in the WSL
  distros already running. One that stays above the limit (default 1 core
  for 10 min) shows a Windows notification from the tray and a red gauge
  with the count in the tab bar; the list gives the process, the Studio
  terminal it came from (by `WEZTERM_PANE`), cores, how long, memory and
  command line, with **Encerrar** (Windows only, just that process, start
  time checked; never the Studio, its host or Windows), **Ignorar** and
  **Lembrar em 1 h**. Short bursts do not count. Configurações → **Sessões e
  processos** turns it off or changes cores and minutes. Made after a
  terminal's `wsl.exe` spun 2 cores for 41 h without anyone seeing it.
  Commands a Windows agent sends to WSL (`wsl.exe -e bash -lc "find / …"`)
  count too: in Linux they hang off the WSL relay, not off an agent, so they
  used to be invisible (a `find /` could run for hours). They show on the
  WSL side, with their real CPU, marked "mandado do Windows (wsl.exe)",
  even after the `wsl.exe` on Windows has gone; the `wsl.exe` itself is no
  longer listed. Studio terminals (`-bash`) and the VS Code/Cursor server
  are left out.
- 🟢 **CPU e memória de cada terminal, Reiniciar sessão, Nova sessão com
  handoff e Limpar histórico** (Atualizado 2026-12-03). The header of each terminal shows a small
  "112% · 610 MB": the CPU (in % of one core, like `top`) and memory of the
  whole process tree of that terminal, Windows and WSL, refreshed with the
  15 s process reading (no new scan). The tooltip details the agent and the
  heaviest programs ("claude.exe: 105% CPU, 530 MB · total do terminal: 112%,
  610 MB"). When the terminal's agent is heavy — its process at 1 GB or more,
  or at 50% CPU or more in two readings in a row (30 s) while it is idle
  (working, high CPU is normal) — the indicator turns yellow and, when the
  Studio knows the Claude session of that terminal (the "Retomar sessões"
  hook, or Claude's own session file on Windows), offers **Reiniciar
  sessão**, also in the terminal's right-click menu for any terminal with a
  known Claude session. It types `/exit` (Esc first, after a warning, if the
  agent is working), waits up to 10 s for the process to end, asks before
  forcing it, clears the terminal (screen and history) and types `claude
  --resume <id>` (the command from Configurações) in the session's folder.
  Nothing restarts without a click; `host-life.log` records it. Other agents
  (Codex, Cursor...) get the indicator and the highlight, without restart.
  The right-click menu also has **Limpar histórico** for any terminal: it
  erases the terminal's history (the lines scrolled off the top) in the host
  (patch 0210); the visible screen stays (erasing it behind ConPTY's back
  would put the next text in the middle of the screen). Made after a Claude Code open for 3 h
  spent 105–130% CPU idle and slowed typing; after `/exit` and
  `claude --resume` the same conversation ran at 6.6%.
  **Conversa grande** (2026-12-03): the indicator also turns yellow when the
  `.jsonl` of the terminal's known Claude session passes a limit
  (Configurações > Retomar sessões > "4. Conversa grande", default 200 MB;
  the same section shows the fixed resume limit, 300 MB, "Não retomar
  sozinho acima de", so the warning comes first and leaves time to switch
  sessions),
  Windows and WSL (through `\\wsl.localhost`). The tooltip says "Conversa
  grande (1,4 GB, 54 compactações). Retomar fica pesado; prefira uma sessão
  nova com handoff." The size is one file stat at most every 30 s; the
  compactions (`"subtype":"compact_boundary"` lines) are counted in the
  background only for files above the limit, one file at a time, then only
  the part that grew. Claude's `/compact` shortens the context but the
  session file keeps growing, and every `--resume` reads all of it (the
  MOBI-WIN conversation had 1.4 GB and 54 compactions). The indicator and
  the right-click menu of any terminal with a known Claude session offer
  **Nova sessão com handoff**: after the click (Esc first, with a warning, if
  Claude is working) the Studio types "Grave agora em
  `<pasta do projeto>/HANDOFF-beth-studio-<data>-<sessão8>.md` onde parou,
  pendências e decisões, sem segredos e sem commit, e responda PRONTO.",
  waits for a `● PRONTO` line on the screen (and checks the file appeared;
  up to 5 min, with **Seguir sem esperar** and **Cancelar**), then types
  `/clear` and "Leia `<arquivo>` e continue de onde parou." The dialog shows
  the file path; `events.log` records each step without the text. Not
  offered for other agents.
- 🟢 **Sugerir o nome da aba pelo nome da sessão do agente** (Atualizado
  2026-11-29). When a terminal runs Claude Code, Codex or Cursor
  (`cursor-agent`) and the session has a name, the Studio offers it as the
  tab name; it never renames on its own. Double-click the tab (or
  "Renomear…"): a button under the field says "Usar nome da sessão:
  <nome>" (click uses it, Tab puts it in the field to edit, Enter keeps what
  is typed). The tab's right-click menu has "Usar nome da sessão do Claude
  (<nome>)" for each agent of the tab, the focused terminal first. Where
  the name comes from: Claude — the `/rename` name (`custom-title` in the
  session's `.jsonl`, or `name` in `~/.claude/sessions/<pid>.json` on
  Windows), else the title Claude gives the session (`ai-title`); Codex —
  `thread_name` in `~/.codex/session_index.jsonl`; Cursor — `title` in
  `~/.cursor/chats/<md5 da pasta>/<id>/meta.json`. Windows and WSL. It
  goes with the 15 s process reading (only the end of the `.jsonl`, cached
  by file date, each terminal at most every 30 s). Codex and Cursor are
  matched by folder and start time; with two of the same agent in the same
  folder and no session id on the command line, nothing is suggested.
  Agents with no session name (Grok, Gemini, OpenCode): no suggestion.
- 🟢 **Limitar CPU dos terminais** (Atualizado 2026-12-01). A ceiling in % of the PC's
  CPU (5–95%) for what the terminals opened (shells, agents,
  builds), without ending anything: they only run slower, and the Studio
  window stays fast. On Windows it is a job object with a hard CPU cap.
  The host, the consoles it opens (conhost/OpenConsole) and the Beth Studio
  programs stay out of it: a cap on the host delays the typing of every
  terminal. A terminal opened later joins on the next pass (20 s; longer if
  WSL takes time to answer), and what it starts after that joins on its own.
  A process that cannot join is recorded in `events.log` (name and PID). In the WSL terminals (they
  run in the WSL VM, outside the job) the same ceiling becomes a number of
  cores (`taskset` on the distro user's processes, only distros already
  running). On macOS the same ceiling is a duty-cycle (`SIGCONT`/`SIGSTOP`)
  on the host process tree (shells, agents, builds); the Studio window is
  not included. A deadline (30 min, 1 h, 2 h, 4 h or until removed; 2 h by default) puts
  everything back to normal by itself, with a tray notification on Windows.
  Set it from the gauge icon in the tab bar (with a limit it shows "CPU 70% · até
  23:15") or from the tray (**Limitar CPU dos terminais**: 30/50/70% with the
  last deadline, **Escolher porcentagem e prazo…**, **Voltar ao normal**).
  The limit is saved (`cpu-limit.json`): it survives restarting the Studio,
  and a deadline that passed while the Studio was closed is undone at the
  next start. Each change goes to `host-life.log`.
- 🟢 **Limitar RAM dos terminais** (Atualizado 2026-12-01). A ceiling in % of the PC's
  RAM (10–90%) for what the terminals opened (shells, agents,
  builds) together, without ending anything. On Windows the host stays out
  (an allocation that fails there would close every terminal), and it is
  `JOB_OBJECT_LIMIT_JOB_MEMORY` on the same job as the CPU ceiling (new
  allocations fail above the cap). On macOS, if the host tree goes over the
  ceiling the Studio pauses it (`SIGSTOP`) until memory drops or you raise
  the limit; the Studio window is not included. A deadline (30 min, 1 h, 2 h,
  4 h or until removed; 2 h by default) puts everything back to normal by
  itself. Set it from the memory icon in the tab bar (with a limit it shows
  "RAM 40% · até 23:15") or from the tray (**Limitar RAM dos terminais**:
  25/40/60% with the last deadline, **Escolher porcentagem e prazo…**,
  **Voltar ao normal**). Saved in `ram-limit.json`; each change goes to
  `host-life.log`.

- 🟢 **Session file** — `%APPDATA%\bethstudio\session.json` is written
  atomically in the background with a 2 s timeout, and restore drops
  unreachable network/WSL working directories after a 300 ms probe
  (patches 0029, 0049).

## 5. Windows stability

🟢 Patch **0113** hardens the Windows host so a busy pane or a slow disk
cannot freeze it:

- `ClosePseudoConsole` runs on a helper thread **after** the ConPTY pipes
  drop (Microsoft's documented order). The hanging `INHERIT_CURSOR` flag
  is off.
- Sistema disk sampling times out at 250 ms and reuses the last sample.
- Shipped `conpty.dll` + `OpenConsole.exe` are the Microsoft 1.24 pair
  (`1.24.2604.02001`).
- 🟢 **Encerrar host** — tray **Encerrar tudo** confirms, then stops the
  host (patch 0122). A setup while the host is live writes
  `bethstudio-host.exe.new` and swaps it on the next host start.

## 6. Build / integration foundation

🟢 Workspace wiring so the vendored upstream is the workspace root, a chrono
`clock` feature fix, and the `wtinator::install()` hook in the upstream binary's
`main()` (patches 0001–0004, by Codex).

## 7. Beth Studio

🟢 The interface for the terminals (`bethstudio-web.exe`, tray label
**Beth Studio**, patches 0171–0173, 0186). It talks to `bethstudio cli bridge`
and supervises the host (starts it, restarts it after a crash, never stops
it without a confirmed **Encerrar tudo**). Closing a Studio tab does
not kill a terminal; **Encerrar terminal…** asks first (patch 0180) and
ends the shell together with everything it started (patch 0203).

- 🟢 **Alt does not open the window menu** (2026-10-03) — a tap on Alt (or Alt+letter) no
  longer opens the Windows system menu over the Studio and detached terminal windows, so it
  does not steal focus while you type in a terminal. Alt+Space still opens it.
- 🟢 **Studio supervises the host and has its own tray icon** (2026-10-03).
  Opening the Studio without a running `bethstudio-host.exe` starts it. If the
  host crashes it is restarted, at most 3 times in 10 minutes; after that a
  banner says **Host indisponível** with **Tentar de novo**. Closing the window
  hides it to the tray. The tray menu has **Beth Studio**, **Novo terminal**,
  **Sistema**, **Reiniciar Beth Studio** (2026-11-21: opens a new Studio and closes this one; the new one waits for the old one and its WebView2 to exit; terminals and host untouched; replaces "Reiniciar interface"), **Sair da bandeja** (terminals keep running; inside **Avançado** since 2026-12-03, away from Reiniciar) and **Encerrar
  tudo** (asks first, then closes every terminal). The icon gets an amber dot
  while an agent waits for you.
- 🟢 **Terminals come back after a host crash** (2026-10-03). The Studio keeps a recipe
  for every live terminal in `%APPDATA%\bethstudio\pane-specs.json` (shell, folder, WSL
  distro, saved SSH host or serial port). When the host comes back **empty and as a
  different process**, it recreates them in the same tabs and folders and re-links names
  and themes to the new ids. A terminal closed on purpose never comes back. A banner
  shows the progress and, at the end, anything that did not return.
- 🟢 **Smart WSL start** (2026-10-03). Before a WSL terminal opens, the Studio waits for
  the distro to answer and for the folder to exist; if it never does, the terminal opens in the
  home folder, not in `/`. The same wait applies to **Novo terminal** on a stopped distro (patch 0197
  makes `--cd` and `-d` work). The silent per-distro init command that lived in `wsl-distros.json`
  is gone: it is now the guided flow below (the old file is imported once, into Configurações).
- 🟢 **WSL init on restore** (2026-10-16). After a restart the host comes up empty and the Studio
  recreates the terminals. If the folder of a WSL terminal does not exist (WSL has not mounted its
  disks yet) and that distro has an init command, the banner asks **Executar / Agora não**. On
  *Executar* the Studio opens a visible WSL terminal, types the command there (so the UAC prompt or a
  password works as usual), waits for it to finish (exit code 0 closes that terminal; an error or the
  time limit leaves it open; **Continuar assim mesmo** moves on) and only then opens the terminals of
  that distro. Terminals that do not need the folder open right away. A terminal whose folder still
  does not exist is **not** opened in the home folder: it waits in the banner with **Continuar
  tentando** (also retried every 15 s for 5 min), **Guardar** (stop retrying), **Abrir na pasta
  padrão** and **Descartar**, and its recipe is kept so a host crash does not lose it. When it opens
  it comes back as "Aba fechada “name”" in the grid (click to reopen the tab with its name).
  Configure it in **Configurações > Terminais > WSL**, per distro: on/off, the command (as you would
  type it), time limit (10–1800 s), default folder, and **Testar agora**. The command cannot contain
  line breaks (it is typed into a terminal).
- 🟢 Own tabs and splits (drag, new terminal to the right / below / above /
  left), views **Minha organização**, **Como no Beth Studio**, **Por tipo**,
  and **Por pasta** (groups by each terminal's current folder, follows
  `cd`; same-named folders get their parent). **Por tipo** (and “Separar a
  lista por tipo”) puts **Agentes** (Cursor, Claude…) in their own group at
  the top, so on Mac they are not all dumped into Outros with bash/zsh
  (2026-11-25). Every card shows the folder name in bold and the start of
  the path dimmed (2026-09-29). Search by title, folder, tab, host window,
  id, and optional screen text.
- 🟢 **Tool buttons in the side panel**: SSH/Serial, open/new file, speak,
  tasks, database and settings sit in a row under "Beth Studio" in the left
  panel, so the tab bar is left to the tabs. With the side panel collapsed
  they stay on the left, as a column of icons in the narrow strip
  (2026-11-02).
- 🟢 **Matar terminal… / Reiniciar este terminal…** in the tab's right-click
  menu, for the terminal in focus in that tab (2026-11-02, patch 0203). Both
  ask first. **Matar** ends the terminal and everything it started (agents,
  MCP servers, `wsl.exe`), takes it out of the tab and closes the tab if it was
  the only one. **Reiniciar** opens a new shell of the same type (PowerShell,
  pwsh, cmd, the same WSL distro, Git Bash, MobaXterm) in the same folder and
  the same place in the tab, keeps the tab name, and only then ends the old
  one; if the new shell does not open, the old one is left as it was. SSH,
  serial and tool terminals cannot be restarted this way (the item is
  greyed out). The Studio, the host and the bridge are never ended, even
  when started from inside a terminal.
- 🟢 **Destacar em janela**: a terminal or SSH session can leave the tabs
  and become its own window (button in the terminal header, or
  **Destacar em janela** in the terminal menu). The window can go to another
  monitor. Drag its title bar over a pane, tab or "+" of the Studio to put it
  back, or click **Encaixar**. Closing the window does not stop the terminal:
  it keeps running and goes back to the terminal list (PC only, not in the
  remote Studio or the phone) (2026-10-02).
- 🟢 Opening shows progress instead of a blank window: the Studio window
  says "Abrindo Beth Studio…", then a spinner with the current step
  (connecting, terminal list, "Abrindo os terminais desta aba (2 de 6)").
  After 10 s it offers **Tentar de novo** / **Mostrar assim mesmo**. Each
  opening logs its phase times (`abertura` in `bethstudio-web.log`). Only
  one Studio runs: opening it again brings the open window to the front
  (2026-09-29).
- 🟢 **Nova aba** → **Pasta inicial** has **Procurar…**. It opens the native
  folder dialog (Windows Explorer picker, or macOS NSOpenPanel) and fills
  the path. A WSL shell receives `/mnt/…` when the chosen folder is on a
  drive letter, and `/home/…` when it is inside the Linux distro
  (`\\wsl.localhost\<distro>\…`). In the remote Studio it opens the in-page
  folder browser instead (updated 2026-11-25: macOS picker).
- 🟢 **⌘T / Ctrl+T — Nova aba** (2026-11-25). Opens a new empty tab right away
  (same as the + in the tab bar). On macOS the app menu **Arquivo → Nova aba**
  also binds ⌘T so WKWebView does not swallow the key.
- 🟢 **Navegador de pastas** inside the page (remote Studio "Procurar…" and
  "Abrir arquivo", and "Salvar" of a new text): shortcuts for the user
  folder, every drive and every WSL distro; clickable path trail (click the
  empty part to type or paste a path); **Nova pasta**; double-click enters
  a folder or opens a file (2026-09-30).
- 🟢 **Celular** is its own web app, not the Studio page: a separate build
  (`frontend/phone.html`, `src/phone/`, output `dist/phone`) and the only
  thing the phone domain serves. It can be installed on the home screen
  (manifest, icons, service worker; opens even when the PC is offline and
  says so). Opening is quick even with the server far away (2026-11-28):
  the saved page opens at once and updates in the background, a phone that
  was already signed in connects without waiting for the session check,
  the screens of agents waiting for you and of the terminals opened last
  are fetched while the list is shown (one screen each, then it stops), and
  a terminal opened before shows its last screen at once while the new one
  arrives; coming back from the background reconnects at once. Theme: Automático (follows the phone), Claro or Escuro, plus
  Grafite, Nord, Dracula, Solarized escuro, Solarized claro and Alto
  contraste (each checked for text contrast), in the list menu and the text
  menu, saved on the phone. The message field uses the terminal's
  monospace font and follows its text size. It lists each running terminal
  once, with agents waiting on you first and how long they have waited,
  then one terminal in large text with history scroll, text size and
  line-wrap options, and the agent's `───` rules drawn as thin dividers.
  Quick keys send 1, 2, 3, ↑, ↓, Enter and Esc for agent menus. In an
  agent terminal a **Modelo** key detects the agent (Claude Code, Codex,
  Gemini CLI, by title and screen) and offers its model commands: Opus,
  Sonnet, Haiku (`/model <name>`) for Claude Code, and **Escolher na lista**
  (`/model`) for every agent; the command is typed and sent with Enter
  (2026-11-21). The list menu has a **Tamanho do texto** A−/A+ (80% to 160%,
  saved on the phone) for the terminal names and folders (2026-11-21).
  **Falar** records with a live level meter; the transcription (and the
  AI correction, streamed) lands in the composer for review, with
  **Voltar ao que foi transcrito** and **Apagar**. Nothing goes to the
  terminal until **Enviar**, which pastes and presses Enter. Dictating
  again adds to the text. Drafts survive leaving and returning to a
  terminal. Audio goes to this computer and is transcribed here; the phone
  never gets the provider address or key. On iPhone, when Safari's
  recorder returns an empty file, the phone sends the audio as WAV
  recorded in parallel. An expired session returns to the login screen.
  The list shows the tab name given in Studio and the terminal's folder,
  has a search box (name, folder, type, host; accents ignored) and type
  chips (Agentes, WSL, PowerShell, cmd, Git Bash, SSH) showing only the
  types present, and puts the terminal opened last on this phone at the
  top (agents waiting on you stay in their own section above). **Anexar
  imagem ou print** saves the picture on this computer (large photos are
  reduced to JPEG first) and adds its link to the message; it goes to the
  terminal only with **Enviar**. Pasting an image or print into the
  message field does the same (2026-11-07). A long message (over 100 words
  or 1000 characters, typed or dictated) is not pasted: **Enviar** saves it
  in a `.txt` file on this computer (same folder as the Falar window) and
  pastes only a short instruction telling the agent to read that file
  (2026-11-07). A **Colar** button next to the image button, in a row below the message field (full width), pastes the phone's clipboard: text goes into the field, an
  image becomes an attachment (2026-11-07). Tapping the terminal text opens the
  keyboard in the message field, and the app follows the visible area
  when the keyboard opens.
  The Studio **Falar** button still pastes without Enter.
- 🟢 **Código do autenticador no celular** (Atualizado 2026-11-29). Signing in
  to the phone page with the password on a new device also asks for the
  6-digit code of the authenticator app, the same one the full remote
  Studio uses (one setup for both; a code works only once). On by default
  once the authenticator exists; Configurações → Celular turns it off or
  sets up the authenticator (QR). Paired devices keep entering directly
  until revoked, and the pairing link from the PC needs no code. The error
  does not say whether the password or the code was wrong.
- 🟢 **Studio completo pelo navegador**: the whole Studio opens on another
  computer at `https://<phone domain>/studio/`, through the same
  `bethstudio-proxy`. Off by default; turned on in Configurações → Celular
  after setting up a second factor (authenticator app, QR shown there).
  Sign-in is the phone password plus the 6-digit code; the session closes
  after 12 h without use and after 7 days. The same screen lists open
  sessions (browser, IP, last use) with **Encerrar** and **Encerrar todas**,
  and the PC Studio shows "Studio remoto conectado" while one is in use.
  Changing the phone password or the second factor, or turning it off,
  ends every remote session. Anything that would open on the PC screen
  (folder picker, Explorer, native Banco/SFTP windows) is not available
  remotely: links open in the remote browser, Banco and SFTP open in a new
  tab, and "Salvar uma cópia" downloads the file. The remote Studio never
  resizes terminals on the host. Wrong passwords are limited per address
  and overall (also for the phone login), and every sign-in, failure and
  ended session goes to `remote-access.log` (listed in Configurações →
  Sobre).
- 🟢 **Celular: abrir agente por atalho** (2026-11-21). Configurações →
  Celular → **Atalhos de agentes no celular**: each shortcut has a name, a
  shell (PowerShell, WSL…), a default folder and a command (`claude`,
  `codex`…); ready-made suggestions on first use. On the phone, the **+** in
  the terminal list shows the shortcuts; pick one, pick the folder (the
  shortcut's own, or the folder of any open terminal on the same side —
  Windows or WSL — without typing) and **Abrir**: a new terminal opens on the
  PC, the command runs in it and the phone goes straight to it. The phone
  never opens a terminal with a free command: the server only accepts a
  saved shortcut and one of those folders. **O celular pode criar e editar
  atalhos** (off by default) lets the phone edit the list too. Every launch
  goes to `host-life.log`.
- 🟢 **Celular: QR code, aparelhos e PC offline** (2026-10-18, Atualizado
  2026-12-10). Configurações → Celular → **Conectar celular** shows a QR code and a link that open
  the phone web app already signed in: single use, valid 5 minutes, the
  token travels in the URL fragment (never a query string). Every phone that
  enters (QR or password) becomes a named device with creation date, last use
  and last IP; devices can be renamed, revoked (the session and its open
  WebSocket drop at once) or all revoked. Sessions last 90 days without use.
  Changing the phone password does not revoke paired devices. The offline
  page and screen say "Visto pela última vez às HH:MM de dd/mm" (kept by
  `bethstudio-proxy`) and retry on their own. The QR link counts as a login
  attempt for the per-address limit, and the proxy caps logins at 20 per
  minute per address.
- 🟡 **App nativo do celular** (`bethstudio-mobile/`, open source, Android and iOS,
  2026-10-18, Atualizado 2027-01-01): a thin shell that opens the phone web app in a WebView at
  your own domain. **One bar only (app 0.2.7, 2026-12-10):** with the current
  phone page the app's own top bar is gone; its menu moved into the page's ⋮
  menu (**Áudios e textos** with the count, **Trocar servidor ou senha**, with
  a native confirmation; also in the "Texto e tema" menu of a conversation),
  and a badge on that button shows how many recordings or texts wait in the
  app's list (red when one failed). Only the clock/notch strip stays, painted
  with the page's top color. The native bar comes back while recording (timer,
  stop, discard), on the app's error screen (which also has **Trocar servidor
  ou senha**), on page screens without ⋮ (sign-in, PC disconnected) and with
  an older phone page; an older app keeps its bar and the page does not add
  the app items. On the phone page's list, **Atualizar a lista** moved from
  the header into the ⋮ menu (the list updates by itself), leaving three
  buttons. The first run asks for the
  domain and the phone password once (kept in the device vault, HTTPS
  only). The system asks for the microphone once. **Gravar** (one mic only, 2026-12-10: the phone page's own mic button, at the bottom next to the message field, records through the app; the top bar shows the recording, its timer, stop and discard; with an older phone page that does not know the app the mic stays in the top bar, and with an older app the page hides its own mic so there are never two)
  records straight to files on the device, cut into closed 2-minute
  pieces, so what was already recorded survives if the app is suspended or
  killed; the audio is queued and sent to this computer, retried by itself
  (2, 4, 8, 15, 30 s, 6 attempts), and **Tentar de novo**, **Baixar** and
  **Descartar** stay in the list (list button, with a count) until the text
  is in the message field. The transcribed text goes into the open
  terminal's message field. Coming back to the app, or the network coming
  back, retries at once and makes the web app check its connection. The
  ready-made app in the store is paid; anyone can build their own, without the
  subscription (`bethstudio-mobile/README.md`). The iPhone app runs on real
  devices through TestFlight; the Android one was built but not yet tested on a
  device. Notifications
  with the phone locked need a push sender on the PC and are left for a
  later phase.
- 🟢 **Celular: "Transcrevendo…" e "Corrigindo…" depois de parar de gravar** (2026-12-13) —
  after you stop a recording on the phone, a bar right above the message field
  shows what is happening, with moving sound waves: **Transcrevendo…**
  (with "parte 2 de 3" for long recordings), then **Corrigindo…** only when
  text correction is on in the PC's voice settings, and the text goes into the
  message field (after what was already typed, with a space), cursor at the
  end, for you to review and tap **Enviar**. Nothing is sent by itself. While
  it transcribes there is **Cancelar** (the audio stays saved); while it
  corrects, **Pular correção**. If it fails: **Não deu para transcrever**, the
  reason, **Tentar de novo** and **Descartar**, without losing the audio.
  Without network, in the app: **Sem conexão** — the audio stays in the
  app's queue and is transcribed by itself when the network comes back, and
  the text then lands in the field. Works for both microphones: the phone
  page's own (browser) and the app's (iOS/Android, which before showed
  nothing between stopping and the text appearing, did not run the text
  correction, and only told about failures in its list). App text now also
  counts as dictation (the voice prefix and the "Revise o ditado" card, as with
  the page's microphone). Follows the theme (light/dark) and the A+ size.
  Needs the new phone page; the app part needs the new app build (an older
  app keeps the old behavior with the new page).
- 🟡 **App do celular: lista de terminais nativa** (2026-12-13) — first step of
  moving the phone app (`bethstudio-mobile`, iOS and Android) from the phone
  page in a WebView to native React Native screens. Once connected, the app
  opens on a **native list** of terminals and agents with the same look and
  rules as the phone page's list: agents waiting for you on top with how long,
  the agent chip (Claude, Codex…), the tab name given in the Studio, kind and
  folder, last opened on this phone first, search, kind chips, **pull to
  refresh**, and empty / searching / connecting / "PC disconnected" (with the
  last-seen time) / session refused states. The ⋮ menu has **Áudios e
  textos** (with the count), **Atualizar a lista**, **Tamanho do texto**,
  **Tema** (the same Automático/Claro/Escuro and 6 extra themes as the page,
  kept in sync both ways) and **Trocar servidor ou senha**. Tapping a terminal
  opens its current screen (the phone page, still in a WebView) directly on
  that terminal; the page's back arrow, the iPhone back gesture and Android
  Back return to the native list instantly. **Abrir agente** (+) and the
  **grade** open the page on those screens. Same login as before (password or
  QR code; the password session is kept in the device vault so the PC does not
  get a new device on every launch); the voice queue keeps working on both
  screens. The demo mode and the subscription / test-build unlock are
  unchanged. The phone page in a browser is unchanged (the new `#pane=`
  start and `{beth:"list"}` back only act inside the app). Shared pure code
  (list order, names, themes) now lives in `bethstudio-web/frontend/src/shared`
  and is copied into the app by `npm run sync:shared`. Not yet tested on a
  device; ships in the next TestFlight build. Next phases: native chat and
  message box, then the terminal. Design:
  `bethstudio-mobile/docs/specs/2026-12-13-app-celular-nativo-design.md`.
- 🟡 **App do celular: chat nativo** (2026-12-31, Atualizado 2027-01-01) — asked by Rodrigo;
  **on by default** in the app: **Abrir agentes no chat** in the ⋮ menu of the app's
  native list. When on, tapping a terminal whose agent has a readable conversation
  (Claude, Codex, OpenCode) opens the conversation as a native screen instead of
  the phone page: bubbles, basic Markdown (headings, lists, bold, inline code,
  code blocks with **Copiar**, links, tables as aligned text), tool actions as one
  tappable line, **Mostrar anteriores** (also by scrolling up), following the end
  only when you are already there, and the state under the name (**Trabalhando…**,
  **Esperando você**, no connection). The native message box keeps a draft per
  terminal on the device; messages go through the same confirmed send as the page
  (**Enviando…**, **Entregue ao PC**, **Não enviada** with **Tentar de novo** and
  **Editar**, never typed twice). The app's microphone puts the text straight into
  the box, with the PC's correction and voice notice, and the recording is deleted
  only after the text is saved in the draft. **Permitir / Negar** card with the
  whole command (scrolls), one answer per request; while a request is open no
  message reaches the terminal, retries included. **Parar** sends the Esc while
  the agent works. The **Terminal** side of the switch below has what is not native
  yet: files, "/", Claude's suggestion, other menus and the terminal screen. Plain
  shells and agents without a conversation open on the terminal by themselves.
  Needs a new app build, no new Studio. Design: `bethstudio-mobile/docs/specs/2026-12-13-app-celular-nativo-design.md`.
- 🟡 **App do celular: seletor Chat | Terminal** (2027-01-01) — asked by Rodrigo,
  using the app on the iPhone. Every terminal screen has a two-sided switch at the
  top, always in the same place, one tap and no menu: **Chat** is the native
  conversation, **Terminal** is the terminal screen. Switching stays on the same
  terminal, and Back still goes to the list. Each side is loaded on first use;
  the hidden one reads nothing from the PC and does not play audio. The unsent
  text goes with you (attachments do not). The app remembers the side picked for
  each terminal, on that device. If the conversation does not open (an error, or
  6 seconds without an answer) the screen says why and offers **Abrir o
  terminal** and **Tentar de novo**. The phone page in a browser does not change;
  inside the app it hides its own terminal/chat button, and its chat bubbles
  (with the files and quoting a passage) are in its text menu as **Arquivos e
  balões da conversa**. Draft sync and keeping the terminal loaded while hidden
  need the new Studio; with an older one the switch works and the terminal
  reloads each time. Needs a new app build. Not tested on a device yet.
- 🟡 **App do celular: colar, copiar e ouvir no chat nativo** (2027-01-01) —
  asked by Rodrigo after testing the native chat on the iPhone. Part of **Chat
  nativo (teste)**. **Paste** button next to the message field: text goes in at
  the cursor without replacing what was typed, an image becomes an attachment
  sent with the message; with nothing copied it says so. On the iPhone it is the
  system paste button, so no "Allow Paste" alert. **Copy** on every message (yours
  and the agent's) and on every code block, with a short confirmation; the
  original text is copied, not the drawn one. **Listen** under each agent reply,
  with pause, resume, speed and stop, in the voice chosen in **Configurações >
  Ouvir respostas** (the device voice or a voice service). One reading at a time;
  it stops when you leave the conversation or start dictating, and pauses when the
  app goes to the background. Nothing touches the audio of other apps until you
  tap Listen. Portuguese and English. Not tested on a device yet; needs a new app
  build (new native module `expo-speech`), no new Studio.
- 🟡 **Conversa com IA no app: as contas e os modelos que o PC já tem** (2027-01-01) —
  asked by Rodrigo; on by default, nothing to set up. Besides API keys, the phone
  app's AI conversation now answers with what is already signed in on the PC:
  **Claude (sua conta)** through Claude Code, **ChatGPT (sua conta)** through
  Codex, and every provider saved in **Claude Studio** that works now, each with
  its own models. They come first in the model list; an account without quota or
  sign-in shows why, with the time the quota returns. The official program runs
  hidden, unmodified, in an empty folder with no terminal, files, hooks or
  skills (web and MCP: next item), and its login is never read by the Studio. It opens when you enter the
  conversation and closes a few minutes after you leave (at most 3 at once).
  These use your plan's quota or your balance there, outside the limit in
  dollars. The app says once, per company, who receives the text. Codex always
  sends your own `AGENTS.md` along. Not yet: accounts that exist only in WSL,
  OpenAI-format providers (Router only), Grok and OpenCode logins. Works in the
  app already installed; search in long model lists and the right wording need a
  new app build. Needs the new `bethstudio-web.exe`.
- 🟡 **Conversa com IA no app: internet, ponte e os MCPs do PC** (2027-01-02) —
  asked by Rodrigo; on by default, nothing to set up. In the phone app's AI
  conversation, Claude and ChatGPT (the accounts signed in on the PC) search and
  read the web and use the **MCP servers already set up on the PC** (user scope
  in Claude Code, `config.toml` in Codex), the agent bridge included. Claude
  Studio providers get the same MCP servers and read web pages, without web
  search. The chat shows what is in use ("Pesquisando na web…", "Usando …").
  Web search and reading, tools that declare themselves read-only (listing and
  reading the agent bridge included) and what the program's rules on the PC
  already allow run right away; anything else shows a card with the tool and its
  whole input, with **Permitir**, **Negar** and **Permitir nesta conversa** (that
  exact tool, until the conversation closes on the PC). A rule on the PC to deny
  or always ask still wins. No answer in 2 minutes counts as no. The
  automatic and "skip permissions" modes of the PC are not used here, because a
  web page may carry malicious instructions. Terminal and file tools stay off,
  but an MCP server can do on the PC whatever it was made for. In the bridge the
  conversation is **Conversa do celular**: it gets only what is sent to it by
  name, cannot open or type in terminals, and disappears when it closes. An MCP
  server that takes more than 3 s to open is left out of that conversation. Not
  yet: providers by API key, MCP servers of one project only, and connectors of
  the claude.ai account. Needs the new `bethstudio-web.exe` **and**
  `bethstudio-tool.exe`; the card needs a new app build (on an older app the
  tools that would ask are refused and the rest works).
- 🟡 **Conversa com IA no app: a parte do PC** (2027-01-01) — asked by
  Rodrigo; **on by default** (nothing to activate, on the PC or in the app). **Configurações → Celular → Conversa com IA no
  app** lets the phone app hold a plain conversation with an AI model (no
  terminal, no agent), paid by the **API key** already saved in Provedores de
  IA. Anthropic, OpenAI, DeepInfra, Groq, Mistral and MiniMax, with only an
  approved list of models at the official address; the app shows only those with
  a key that works. For these direct calls, subscription logins, the MiniMax
  M Plan key, environment variables and keys of other kinds are refused before
  any call. Before the first message the app says who receives the text, in which
  country, and whether it may be used for training (Mistral and MiniMax may).
  The model's reasoning is never shown, but it is paid as output. The page has the switch,
  the **monthly limit** (US$ 5 to start; it **blocks**, unlike the alert in Uso de
  IA), one switch per provider, this month's spending and **Apagar todas as
  conversas**. Before each call the PC reserves the most the message can cost, so
  the limit is never crossed by a long answer; amounts are estimates, and the
  provider's invoice is what counts. The PC keeps the conversations
  (`<data dir>/conversas-ia/`, not encrypted, never copied to the settings
  history; deleting removes the file) and receives the answer even if the phone
  loses its connection. The same message is never sent twice, a call that may
  have been charged is never repeated, and the PC never switches provider by
  itself. Each phone must accept each company before the first message, and
  revoking a phone stops its answers. Calls show up in **Uso de IA** as "conversa
  no app", without the text. The key never leaves the PC. Needs the new
  `bethstudio-web.exe` and a new app build; tested with real keys on
  DeepInfra and Groq only (2027-01-01), not on a
  device yet. Routes: `bethstudio-web/docs/phone-ia-api.md`; providers, terms and prices:
  `bethstudio-web/docs/phone-ia-provedores.md`.
- 🟡 **App do iPhone na App Store: demonstração e assinatura** (app 1.0.0,
  2026-12-11, Atualizado 2027-01-01). **Ver demonstração** on the first
  screen opens the real phone page bundled inside the app with a fake,
  offline server (`bethstudio-web/frontend/src/phone/demo`, built by
  `pnpm build:phone-demo` into `bethstudio-mobile/src/demo/demoPage.generated.ts`):
  sample terminals (Claude waiting for you, Codex, WSL, PowerShell), the
  terminal screen, chat bubbles, the Claude suggestion, typing and sending
  (sample replies), opening an agent, and voice recording (records for real,
  shows it would go to the send queue, deletes the audio and puts a sample
  text in the field). A fixed strip says "Demonstração — conecte ao seu PC
  para usar de verdade" with **Sair**. Sample content follows the phone
  language (pt or en). **Beth Studio Pro** (auto-renewable 6-month
  subscription, price set in the App Store, 14 days free; full access to the
  app) is needed
  on iPhone to connect to a PC: tapping **Escanear QR code** or **Entrar**
  without it, or opening an already connected app after it expired, shows the
  subscription screen (pt-BR/en: price and trial from the store, auto-renewal
  and how to cancel, **Assinar**, **Restaurar compras**, **Ver demonstração**,
  Terms of Use (Apple EULA), Privacy Policy, Manage subscription). Checked on
  the device with StoreKit 2 through `expo-iap`, no server of ours; only the
  state and end date are cached, so the app opens offline until the paid
  period ends. The demo is always free; Android (internal APK) stays free.
  Test builds are unlocked: installed from TestFlight (or run from Xcode),
  detected by the Apple-signed StoreKit 2 AppTransaction environment
  (Sandbox/Xcode), the app connects without paying and shows "Versão de
  teste: acesso liberado" with a link to the subscription screen (first screen
  and app menu), so App Review can still test the purchase. An app you build
  yourself with `EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD=1` has no subscription and
  never talks to the store.
  Privacy and support pages: `site/privacy.html`, `site/support.html`
  (and `site/pt/`).
- 🟢 **Configurações → Celular simplificada** (2026-12-10, Atualizado
  2026-12-10). The page opens with **Conectar celular**: when the phone
  access is set up, the QR code is already there (made on opening the page,
  no click), with a short status line ("Conectado pela Cloudflare ·
  <domínio>" or "pelo servidor próprio"), the countdown, **Gerar outro** and
  "No app Beth Studio toque em Escanear QR code, ou aponte a câmera do
  iPhone". One QR serves both: `https://<domínio>/#pair=<token>` (the app's
  scanner reads it since app 0.2.6; the iPhone camera opens it in Safari,
  which signs in through the phone web page). When it expires it waits for
  **Gerar outro** (no endless regeneration); when a phone uses it the box
  says "Conectado" and the list updates. **Mais opções** keeps the link, a
  QR that opens the app directly (`bethstudio://pair`) and cancel. Below:
  **Aparelhos conectados** (rename, revoke, revoke all). Everything else
  (Cloudflare, own server, VPS installer, authenticator code, agent
  shortcuts, remote Studio) sits in **Configuração do acesso**, closed by
  default. With nothing set up, the top shows three short steps and
  **Configurar o acesso**, which opens that section at the Cloudflare part.
  Frontend only.
- 🟢 **Conectar o app iOS/Android por QR code** (2026-12-10, Atualizado
  2026-12-10). The QR code at the top of Configurações → Celular (see
  above); under **Mais opções**, **QR que abre direto o app** makes one with
  `bethstudio://pair?domain=<domínio>&token=<token>`: the same single-use
  pairing token, valid 5 minutes, never the phone password. Without the
  phone access set up (Cloudflare or your own server, plus the phone
  password) the page shows the steps instead of a code. In the app, the first
  screen has **Escanear QR code do Beth Studio** (camera asked only then;
  the manual domain + password path stays): it checks that the code is a
  Beth Studio link (`bethstudio://pair` or the browser link
  `https://<domínio>/#pair=`, HTTPS domain, no IP), trades the token for a
  device session (`/api/phone/pair`) and keeps the domain and that session
  in the device vault instead of a password. On iPhone, pointing the system
  camera at the code and tapping "Abrir no Beth Studio" also works; the app
  shows the domain and asks before connecting. The device shows in the list
  as "iPhone — app Beth Studio"; a used or expired token is refused, and a
  revoked device is told to scan a new code. Inside the app the WebView gets
  its cookie from the stored session through `/api/phone/resume` (only
  confirms an existing session, counts toward the per-address login limit).
  Needs the new `bethstudio-web.exe` and app 0.2.6.
- 🟢 **Acesso pelo celular** uses `bethstudio-proxy`, a Linux program you
  install on a server you already have. It listens on a TCP port or a Unix
  socket and accepts one domain. Your existing HTTPS proxy forwards that
  domain, including WebSocket, to it. Beth Studio dials out to the domain.
  Configurações → Celular shows whether this computer is connected,
  still connecting, or disconnected. The server prints one line starting
  with bethstudio://link; that line is pasted there, and the phone password
  is created on the same screen. The remote page
  only reads agents and sends text or audio. Database, SSH and files stay
  on the Studio window. The one exception is the read-only list below.
- 🟡 **Servidores SSH do PC no app** (Atualizado 2027-01-01) — the SSH servers
  saved in Beth Studio reach the phone app ready to use: name, address, port,
  user, group, color and the server fingerprint this PC already accepted.
  Passwords, keys, key paths, passphrases, notes, folders and commands never
  leave the PC, and a name that looks like it holds a password is replaced by
  the address. A server that needs a jump host is marked as not supported yet.
  Only connected phones receive it. On by default; turn it off in
  **Configurações > Celular > Servidores SSH no app**, and the app deletes its
  copy the next time it talks to the PC. The app's SSH client is still a
  technical test, so the list only shows in the test build. Contract:
  `bethstudio-web/docs/phone-ssh-api.md`.
- 🟡 **Celular pela Cloudflare, sem servidor** (2026-11-28) — Configurações →
  Celular → "Celular pela Cloudflare (sem servidor)": type a Cloudflare API
  token (Account › Cloudflare Tunnel › Edit, Zone › DNS › Edit, Zone › Zone ›
  Read) and the address you want (e.g. `celular.seudominio.com.br`, a
  subdomain of a domain whose DNS is on Cloudflare), plus the phone password.
  The Studio creates the tunnel and the DNS record through the Cloudflare
  API, downloads the official `cloudflared` (only if its digital signature is
  Cloudflare's), and keeps it running with the Studio, reconnecting when it
  drops and when the Studio opens again. It only connects out from this PC to
  Cloudflare: no router port, no VPN. Phone requests reach the Studio on a
  port only this PC sees; password, pairing and devices work as with the
  server. Free, and the phone uses the nearest Cloudflare data center. The
  API token can be kept (encrypted) to remove or reconfigure later;
  **Remover** deletes only the tunnel and DNS record the Studio created.
  Saving a server line in the section below switches back to the server.
  Same code as the Cardea tunnel (`bethstudio-web/tunel/`). Not yet tested
  with a real Cloudflare account.
- 🟢 **Instalar servidor** (Configurações → Celular): a wizard that sets up
  the phone server on a clean, dedicated Debian/Ubuntu VPS with no terminal.
  It has two independent parts. Part 1, optional, "Endereço (DNS)": a
  Cloudflare API token (Zone → DNS → Edit, Zone → Zone → Read) and the
  server's IP create the name; skip it if your DNS is elsewhere (Cloudflare,
  Cloud DNS, any provider) and just type the name in part 2. Part 2,
  "Servidor (VPS)": the VPS login (password or private key), shows the server's SSH
  fingerprint for you to confirm, checks that the VPS is clean (it stops and
  explains instead of deleting anything), checks the name points to the VPS
  (and says which record to create if not), installs
  `bethstudio-proxy` (embedded in the Studio, SHA-256 checked) as the only
  program on the server (it serves HTTPS itself, with an automatic Let's
  Encrypt certificate, HTTP→HTTPS and WebSocket, as an unprivileged user;
  no Caddy), turns on the firewall (SSH, 80, 443) and security updates, pairs this Studio by itself, tests
  everything end to end and shows a QR code. It can be rerun after a
  failure without duplicating anything, and offers update, state/logs,
  change phone password and remove (only the DNS records it created).
  Passwords and the token live in memory only. The old "behind the proxy you
  already have" setup still works. See `bethstudio-web/docs/INSTALADOR-VPS-teste-manual.md`.
- 🟢 Fit the pane to the Studio window when it is alone in its host tab
  (patch 0178). A split that exists only in Beth Studio keeps that
  column's size, so the text in the column stays intact (patch 0194).
  **Separar no Beth Studio** pulls a pane out of a host split
  (patch 0182). Scrollback stays put while a program redraws (patch 0187).
- 🟢 Shared themes and fonts. The Studio theme is pushed to the pane so
  Codex and Cursor see light backgrounds (OSC 10/11, patch 0189).
- 🟢 Mouse in fullscreen programs. When a program turns the mouse on
  (Grok login, `mc`, `htop`, TUIs over SSH or WSL), clicks, drags and the
  wheel reach it; the host encodes them the way the program asked. When
  such a program copies text (OSC 52, for example "click here to copy"),
  it lands in the Windows clipboard and the Studio says **Copiado pelo
  programa** (patch 0204, 2026-11-07).
  Text whose color nearly matches the background is darkened or
  lightened until it reads (minimum contrast 3:1), so Claude Code's
  bright-white bold stays visible on light themes (2026-09-27).
- 🟢 Terminal menu: copy or save the full scrollback, and print the
  visible area (patch 0188). `http(s)` links, including an OSC 8 hyperlink
  whose visible text is only "here", open in the default browser. Local
  `.md` / `.txt` / `.log` and images open in a preview panel. On macOS, Vibrancy gives the
  entire preview a translucent background that follows the opacity setting. Vibrancy (and
  Acrylic on Windows) also works with a light UI theme: gutter, tab strip and glass
  follow the light background (no forced charcoal), with dark text on the light
  material; dark theme keeps light text on dark glass. The selected liquid-glass
  veil in **Ver** (and selected chats) uses the interface accent color from the
  theme (2026-11-25). On Windows,
  **Configurações > Aparência > Acrylic** turns on DWM Acrylic behind the sidebar only
  (same toggle place as Vibrancy on the Mac; no liquid glass). Any other
  existing file (PDF, Office, archive, and the rest) opens in the Windows
  default program. Programs and scripts (`.exe`, `.bat`, `.ps1`, `.lnk`,
  `.js` and the like) are shown in Explorer and are not launched. While a
  fullscreen program has mouse tracking on, a plain click still goes to
  that program; the hover hint says **Ctrl+click** to open the link.
  Changing folders from a local agent’s terminal header opens a new tab
  for the same tool in the requested folder and keeps the original session.
  A folder path in the output (absolute, no extension: `/mnt/data/dir/`,
  `~/dir`, `C:\dir`) opens that folder in Explorer; in a WSL terminal it
  opens the WSL folder on Windows. Since 2026-12-03 this also covers Windows
  paths with backslashes (`C:\Users\x\pasta`), network paths
  (`\\server\share\dir`) and folder names with accents; Ctrl+click opens
  them. The folder path in the terminal header
  does the same (2026-10-15); click it to type another path — **Tab**
  completes folder names (2026-11-25).
  A relative path with a folder in it (`acesso/src/x.c`) that does not exist
  in the terminal's folder is looked for in the folders above, nearest first,
  because agents often cite another repository that way (2026-12-27). The file
  cards on the phone chat follow the same rule.
  Right-click on **selected** text that is a link, a folder or a file adds
  the matching items at the top of the terminal menu: **Abrir link no
  navegador**, **Abrir no Explorer** (folder), **Abrir arquivo** and
  **Mostrar na pasta** (file). A loose word without a path separator,
  `~`, drive or extension is not offered (2026-11-01).
  **Falar** no longer needs cancel and record again when the microphone
  does not capture: if no sound at all (exact zero) arrives in the first
  2 s, it restarts the capture once by itself, without the volume meter; the
  audio engine is now waited for until it is really running, and Windows
  not answering the microphone within 8 s shows a clear message (2026-11-01).
  The recording card is now compact (about 380 px wide, smaller graph, the
  microphone picker moved under "Microfone e ajustes de áudio") so it does
  not cover the text behind it, and a **Reiniciar** button throws away the
  current take and starts a new one without closing the window (2026-11-01).
  **Configurações > Arquivos temporários**: the images and files pasted
  into terminals and the long dictation texts (`C:	mpethstudio  clipboard-images` and `pasted-text`) are deleted automatically when older
  than N days (default 10, 1 to 365; on by default, can be turned off). It
  runs 1 minute after the Studio opens and every 6 h, only touches files the
  Studio created, and has an "Apagar os antigos agora" button (2026-11-01).
- 🟢 **Pré-visualizar imagem ao colar** (Atualizado 2026-11-28). When you paste or drop
  an image into a terminal (screenshot, clipboard image, Finder/Explorer file,
  or drag onto the terminal), Beth Studio shows a thumbnail strip over the
  terminal — like Ghostty — before sending the Markdown path to the agent.
  You can paste or drop more images into that strip (up to 8) before
  confirming; **Enter** or **Colar** sends all, **Esc** or Cancel discards;
  × removes one thumbnail. Off by default in the Beth Studio style (pastes immediately, as before); on by default in the Mac style. Turn it on or off in
  **Configurações > Terminais > Colar imagem**,
  or click **Colar sempre sem prévia** in the strip itself (pastes now and
  turns the preview off).
- 🟢 **Colar arquivo do Explorer** (Ctrl+V or Colar, 2026-10-01). A file
  copied in Explorer — PDF, video, or anything else — is copied into
  `C:\tmp\bethstudio\clipboard-images` (or `%TEMP%\bethstudio\clipboard-images`
  when `C:\tmp` is missing) and the path is pasted for the agent. Images
  still arrive as `![image](path)`; other files arrive as the path, quoted
  when it contains a space. In a WSL pane the path is rewritten
  `C:\…` → `/mnt/c/…`. Up to 8 files. A folder, or a file over 2 GB, pastes
  the original path instead of a copy. Letters outside ASCII in the copied
  name become `_`. The remote Studio does not read this computer's clipboard.
  Dropping a file on the terminal still uploads a copy the same way, up to
  25 MB.
- 🟢 **Pasta da guia** (tab bar, 2026-11-23). The panel-right button opens a
  sidebar on the right of the active tab only. It lists the files of the
  focused terminal's folder and, in **Mudanças**, the git status of that
  same folder (branch and changed, new and deleted files; each row shows a
  short status mark — M / U / A / D / R — with the Portuguese name on hover,
  updated 2026-11-25). Clicking a row in **Mudanças** opens a diff panel
  with lines added (green) and removed (red) versus HEAD; new untracked
  files show the whole file as additions, and binary files say there is
  no text diff (2026-11-25). The diff (and a file opened from **Arquivos**)
  replaces the right sidebar in the same slot as the folder list — same
  height as the terminal, slides in from the right and pushes the terminal;
  closing it brings the folder sidebar back with the same animation
  (2026-11-25). A search field filters the file tree and the
  changes list by name (2026-11-25). Switching tabs
  shows that tab's own sidebar, open or closed as it was left. That choice
  is saved with the tabs, so the next launch opens each tab the same way.
  Both sidebars are cards with the same corner, and both can be resized
  by dragging the edge between them and the terminal. The widths are saved.
  The left sidebar's collapsed state is saved the same way. Opening and
  closing either sidebar animates the width. The left card matches the
  terminal box height (from the tab strip to 8 px above the window bottom,
  updated 2026-11-25). Clicking a
  text or image file in **Arquivos** opens it in the file panel. The list
  refreshes every few seconds, so files an agent writes in that folder show
  up there.
  Each row uses the file symbols from
  [vscode-symbols](https://github.com/miguelsolorio/vscode-symbols): Rust,
  C, C++, Java, Go, Python, TypeScript, HTML, CSS, Less, JSON, and the
  other languages in that set, plus folder symbols (`src`, `docs`,
  `assets`). `README.md` and `CLAUDE.md` use their own marks from that
  set. `.mika` and `.crs`
  keep the Mikasa mark from Copper, the light bird on a dark theme and the
  dark bird on a light theme. `.mui` and `app.bundle` use the Mocida mark
  (the two overlapping squares) from the copper-lang MUI editor, the same
  logo as mocida. The same icons appear in the folder browser,
  the file panel title, and the SFTP lists.
- 🟢 **Abrir arquivo** (Pasta da guia, links no terminal, 2026-11-25). Open a
  file from the right-hand folder panel or from a path in the terminal; the
  old tab-bar file dialog button was removed (the panel already lists the
  folder). The file panel opens text, not only
  `.md` / `.txt` / `.log`: code (`.crs`, `.mika`, `.mui`, `app.bundle`, Rust, Go, C, C++, Java,
  Python, TypeScript and the other common source extensions) and config
  (JSON, YAML, TOML) open in the editor with colored syntax, line numbers
  and Tab inserting spaces. Ctrl+S writes the file itself. Markdown still
  toggles source / formatted.
  **Editar**, **Salvar** / Ctrl+S write the file itself (line endings and
  symlinks kept), Markdown toggles source / formatted (formatted shows the
  unsaved text). Closing or opening another file with changes asks
  first; if the file changed on disk meanwhile, it asks before
  overwriting (2026-09-29).
- 🟢 **Novo arquivo** (tab bar, and the file panel) opens the editor blank
  ("Sem título") to type right away. Saving is optional: **Salvar** /
  Ctrl+S asks for the folder and name (`.md` or `.txt`, never overwrites)
  and keeps editing the saved file. Closing a "Sem título" does not ask;
  the next **Novo arquivo** offers **Recuperar** for the last text closed
  without saving (2026-09-30).
- 🟢 **Notas** (2026-10-02). What you type in **Novo arquivo** is saved by
  itself, 1.5 s after the last key and again on Fechar, as one `.md` per
  note named by its creation time (`AAAA-MM-DD_HH-MM-SS.md`) in
  `%APPDATA%\bethstudio\notes\`. The notebook button in the panel title
  shows a side list (title = first line, date and time); click a note to
  open and keep editing it, **+** starts a blank note, and the trash icon
  on a row deletes it after an inline "Apagar esta nota?". Opening another
  note or file saves the current note first. If saving fails, the text
  still goes to **Recuperar**.
- 🟢 **Números de linha no editor** (Atualizado 2026-11-29). Notas, `.md`
  and `.txt` show line numbers in a gutter on the left of the text, while
  editing and in the plain-text source view (not in the formatted Markdown
  view). With **Quebra de linha** on, a wrapped line keeps one number at its
  top. The number of the cursor line is highlighted. They follow the A↓/A↑
  font size. The **Números de linha** button next to Quebra de linha turns
  them on or off for every file (code files too); on by default, remembered.
- 🟢 **Painel de arquivo/notas** (2026-10-02; encaixe na pasta da guia 2026-11-25):
  opened from **Arquivos**, a terminal path or **Novo arquivo**, it replaces
  the right sidebar (same height as the terminal, slides in from the right
  and pushes the layout). Esc or the close button returns the folder list
  with the same animation. **Atualizado 2026-12-27** (asked by Rodrigo): a line
  under the title shows the full path (wraps, selectable, with a copy button)
  and **Abrir no programa padrão**, which opens the file in the program Windows
  or the Mac uses for that type (image or text editor, for example).
- 🟢 **Reparar visualização** no topo de cada terminal reconstrói apenas o
  xterm.js local. Não envia `reset` nem altera o host; pode ser usado com
  Claude Code em execução. Quadros de tela recebidos rapidamente são
  condensados para evitar uma fila de imagens antigas (2026-09-27).
- 🟢 Agent-waiting dot (patches 0175, 0181). A bell at the end of a turn
  does not stay “waiting” while the title still shows a working spinner.
- 🟢 **Fase do chat na barra lateral** (2026-11-25). Each agent row shows
  **rodando…** (Claude title spinner, Cursor `⏳ Working` / title status, or
  Cursor TUI on screen: `ctrl+c to stop`, `Calling 38.2k tokens`, `Thinking…`,
  `Generating…`), **pronto** (idle after a turn), or
  **aguardando você** (needs a reply, with a question-mark icon instead of
  the tool mark; Cursor `❓ Waiting` in the title counts too). **Avisos de agente**
  in settings (and a checkbox under the waiting bar) can send a system
  notification when the agent waits or when the chat becomes ready; sound is
  optional. Defaults stay off. For Cursor titles like Codex, turn on
  `/status-indicators` (or `display.showStatusIndicators` in the CLI config).
  Agents in other tabs only fill the free watch slots: the visible terminals
  always come first (the Studio watches at most 16 panes per page), so a tab
  never stays on "Carregando a tela do terminal…" (2026-11-27).
- 🟢 **Estilo da interface** (2026-11-28). Configurações > Aparência >
  **Estilo da interface**: **Beth Studio** (the original look, the default
  on Windows and on Mac: low square tabs with the terminal count, compact
  sidebar with pill filters and rows marked on the left, framed terminal,
  opaque menus, no blurred backdrop behind dialogs, and Configurações as a
  plain list: flat section list, small section labels, checkboxes and radio
  choices) or **Mac** (sidebar and terminal as cards, pill tabs, glass
  buttons and menus, and Configurações in the macOS System Settings layout
  with grouped sidebar, large page titles, inset rows and switches).
- 🟢 **Aba selecionada** (2026-12-23). Configurações > Aparência >
  **Aba selecionada**: **Destacada** (the default, decided by Rodrigo: a line
  in the theme's accent color on top of the selected tab, plus a light tint of
  it in the Beth Studio style) or **Discreta** (the earlier look, outline
  only). Remembered on this machine.
- 🟢 **Editor de arquivos** (2026-11-27). Configurações > Aparência >
  **Editor de arquivos**: **Janela solta** (the file opens in a window over
  the Studio that you drag by its title and maximize with a double click, as
  in 0.4.1; default on Windows), **Janela separada** (Windows only: each
  file in its own Windows window, with its own taskbar entry, that can leave
  the Studio for another monitor; opening the same file again brings its
  window forward; "Sem título" and notes stay in the floating window) or
  **Painel lateral** (it opens in the right-hand panel next to the terminal;
  default on Mac). The git diff always opens in the side panel.
- 🟢 **Nome da aba** (2026-11-27). A name you give a tab always wins; without
  one the tab shows the running agent's chat title, then the terminal title.
- 🟢 **Manter tamanho do terminal** (renamed from "Igual ao Beth Studio",
  2026-11-27): keeps the pane's columns × rows and fits the font to the panel;
  the other mode, **Ajustar à janela**, resizes the terminal to the panel.
- 🟢 Voice: record, transcribe, and optionally correct with an LLM before
  paste (no Enter). Per-call cost in `ai-usage.jsonl`; audio and text are
  not stored. API keys stay in DPAPI `secrets.dat`.
- 🟢 **MiniMax** provider (2026-11-02): transcription with `asr-1.0`
  (language detected by the model; the vocabulary list is not sent;
  MiniMax does not take webm, so the recording's Opus audio is moved into an
  Ogg file, without re-encoding) and
  correction / database assistant with `MiniMax-M3.1-Flash` or `MiniMax-M3`.
  The key is added in **Provedores de IA** like the others (or
  `MINIMAX_API_KEY`); **Testar** and **Buscar modelos** use `GET /v1/models`.
  The URL is editable for China accounts (`api.minimaxi.com`).
- 🟢 **CPU, RAM e memória do WSL na barra lateral recolhida** (Atualizado
  2026-11-29, Windows). At the bottom of the icon rail: the whole PC's CPU and
  RAM and, below them, the WSL2 VM memory (penguin icon), each as its icon,
  the % and a small level bar, refreshed every 3 s (paused while the window is
  hidden), yellow at 75 % and red at 90 % (the Gerenciador de tarefas colors).
  Hover shows the RAM in GB and the WSL as "WSL (Debian): 12,3 de 19,6 GB"
  (MemTotal − MemAvailable of the VM; one VM for every distro). With the WSL
  stopped the penguin stays dimmed with "—" ("WSL parado"). A click opens the
  Gerenciador de tarefas. It reads `GET /api/sysmon/lite` (no process list);
  the WSL value comes from the process scan that already runs every 15 s, so
  no extra `wsl.exe` is started. Not shown on the Mac.
- 🟢 **Gerenciador de tarefas** (Atualizado 2027-01-01): opens like
  Configurações — blur backdrop and above the Mac liquid glass menus
  (`bt-modal` clears the native plates). The same overlay style
  applies to **SSH e Serial**, Nova aba, busca, and the other in-page
  dialogs so liquid glass never sits on top of them. CPU, RAM, GPU, disk, Beth Studio
  processes, each terminal, and WSL distros that are already running (WSL
  only on Windows). On macOS it also shows per-process CPU and RAM for
  `bethstudio-host`, the Studio app, the bridge, and each terminal shell
  under the host (matched by creation order when console titles are
  unavailable). The system section shows one
  card per metric (large percentage, absolute value beside it, bar that
  turns yellow at 75 % and red at 90 %), then the WSL2 card: a memory
  gauge whose full width is the VM limit, filled with what Linux uses and
  what the VM holds in Windows RAM (use + cache), with the room left to
  grow; under it, the swap areas in the order Linux uses them (zram
  first, with the RAM it really takes and its compression ratio, then a
  disk swap file); a 60-second CPU graph; and the distro's virtual disk. RAM columns in the tables carry a small bar
  scaled to the largest row. **WSL2 processes that weigh now** (2027-01-01):
  each running distro lists the union of the 15 largest in CPU and the 15
  largest in RAM. CPU is the last 5 seconds, in % of all the VM's cores (the
  tooltip gives it in cores); the first sample shows "–". Click **CPU** or
  **RAM** to sort; the choice is kept. Each row shows the program, its
  arguments (values that look like passwords, tokens or keys become "•••"),
  the folder and the Studio terminal it belongs to, when known; a click on the
  terminal name goes there. Three or more equal programs become one row with
  the sum ("node × 12") that opens; one that is heavy by itself (half a core or
  1 GB) keeps its own row. The WSL2 card shows the 3 largest in CPU and in RAM,
  and so does the **PC** tab of the phone's Painel (names and numbers only).
  Still one `wsl.exe` per distro every 5 s, only with the panel open.
- 🟢 Settings: Aparência, Terminais, Ouvir respostas, Ditado, Provedores de IA,
  Banco de dados, Uso e custos, Barra lateral, Sobre (updated 2026-12-28). The window
  follows a System Settings layout: sidebar groups (Geral, Terminais, IA e
  voz, Conexões, Sobre), large page titles, inset grouped rows and Apple-style
  switches across every section. Shared UI primitives live under
  `components/settings/` (`SettingsUI`, `AppSheet`). The same sheet style is
  used for **Nova aba**, Encerrar/Matar/Reiniciar, Separar and
  Colar. Provedores de IA has a search box at the top; it filters
  by name, id, notes, and model. Sobre has **Verificar atualização** (from
  bethstudio.dev; install the interface or download the installer only after you
  confirm).
- 🟢 **Falar: the text goes where you are looking** (2026-12-28) — with the
  terminal showing the chat, dictated text enters the chat field; in **Só
  terminal** it is pasted in the terminal; in **Os dois** it goes where the
  focus last was (terminal when unclear). Decided when the text is ready, also
  when resending from the history. The window title says the destination.
- 🟢 **Ouvir respostas** and **Ditado** (2026-12-28) — asked by Rodrigo; they
  replace the single **Voz e IA** page. **Ouvir respostas** chooses the voice
  that reads the agent's answers, with every option in view: **Do computador**,
  **Kokoro** (download, progress and **Remover** on its own row) and, folded
  under **Serviços pagos**, ElevenLabs, Fish Audio and Mistral. **Em uso**
  marks the voice that is reading; choosing one that is not ready (no
  download, key or voice yet) keeps the current voice until it is. **Ditado**
  shows the microphone, who transcribes and **Testar tudo**; model, language,
  AI correction, vocabulary and sending are under **Avançado**.
- 🟢 **Movable settings window** (2026-12-28) — asked by Rodrigo. It opens
  centered over a dark background, as before. Dragged by the title bar, it
  becomes a loose window: the background goes away, the chat and the terminal
  behind it take clicks, scrolling and typing, and a click outside no longer
  closes it. It can leave the screen in part, never the whole title bar.
  Double-click the title bar to center it again; Esc inside it or the X
  closes. The position is not saved.
- 🟢 A new terminal or SSH/serial session opens with the Beth Studio
  theme: the terminal default theme if one is set, otherwise the
  interface theme (Claro uses VS Code Light; Escuro and Azul-marinho use
  the factory dark). A theme picked in that terminal wins and stays;
  changing the Studio theme later recolours only terminals without their
  own theme. A terminal the Studio just opened never inherits the theme
  of an old terminal from a previous host with the same number, and a
  chosen theme no longer reverts to dark when another Beth Studio process
  saves settings at the same time (updated 2026-09-27).
- 🟢 **Tema do Beth Studio separado do tema dos terminais** (2026-12-01).
  Configurações > Aparência > Tema da interface > **Aplicar também aos
  terminais**, on by default (terminals follow the interface, as before).
  Turn it off to change only the Studio: the terminals keep the theme they
  had at that moment, whatever interface theme you pick, in every window.
  A theme picked in a terminal and the terminal default theme still win.
  Turning it on makes the terminals follow the interface again. It does not
  apply to **Seguir o tema dos terminais** (there the interface follows the
  terminals). The line **Terminais usam agora** shows the theme in use and
  jumps to **Terminais em geral**. The phone keeps its own theme.
- 🟢 **Grok Build** and **Codex** sign in with a code on Provedores de IA.
  Beth Studio shows the code, with a button to copy it, and opens the
  authorization page in the browser. The token stays encrypted on this
  PC (same device-code flow as claude-router-go). The account can
  correct text and answer in the database assistant.
- 🟢 When a process exits, the leaf shows **terminal encerrado** and can
  be removed.
- 🟢 **Todos os terminais** (grid button next to **+** in the tab bar; updated
  2026-11-25): a sheet in the same chrome as Nova aba / Configurações (title
  bar, close, blur backdrop) with one card per terminal — text print of the
  screen, name, type, folder and tab. Includes closed-tab, loose and ended
  terminals. Search by name, folder, type, tab or `#id` (and optionally the
  screen text, via the same switch style as Settings). State filters sit in a
  segmented control (Todos / Em abas / Sem aba / Encerrados); type filters are
  compact chips (sidebar order + Agentes). Counts follow the other filters.
  Clicking the selected filter returns to Todos. **Limpar filtros** clears
  state, type and search. The grid's type choice does not change the sidebar
  filter. Click opens the terminal; Enter opens the first match.
  **Atualizado 2026-12-09:** every live terminal in any tab open in the tab
  bar (every pane of each split) carries a small badge: **Em aba** (window
  icon), or **Na tela** (eye, accent color) for the panes of the active tab
  while the stage is visible. Closed tabs, loose and ended terminals have no
  badge. Badges follow the active tab live. The running terminals outside
  every open tab are the **Sem aba** filter (there is no separate "Fora da
  tela" filter).
- 🟢 **Celular: voz de um serviço na leitura (ElevenLabs, Fish Audio ou Mistral)** (2026-12-24) — asked by Rodrigo;
  optional, the default is still the device's voice. **Texto e tema > Voz da
  leitura** picks where the voice comes from and lists its voices: your own
  and Portuguese ones first, with search and an **Ouvir exemplo** button. The
  choice is one for the PC and the phones: change it on the phone or on the PC,
  in **Configurações > Ouvir respostas**. Each service remembers its
  voice.
  - ElevenLabs: **Rápida** (Flash v2.5) or **Mais natural** (Eleven v4).
  - Fish Audio (S3 Pro): your voices and the public Portuguese ones; those
    published by other users are marked "da comunidade".
  - Mistral: **Mais nova** (Voxtral 3.1, a preview) or **Estável** (Voxtral 3).
  - The keys are set in **Configurações > Ouvir respostas** or
    pasted on the phone, on the same screen. The phone can only save or replace
    the keys of these three services, after the service accepts them; it never
    gets a key back.
    They stay encrypted on the PC, which asks for the audio. The ElevenLabs one
    needs the Text to Speech and Voices (read) permissions.
  - The text read is sent to the chosen service and spends that account's
    balance, samples included. Audio already generated is reused when you
    repeat, continue or change the speed. Needs the new `bethstudio-web.exe`.
- 🟢 **Voz Kokoro, grátis e no próprio PC** (2026-12-28) — asked by Rodrigo;
  optional, the default is still the device's voice. **Configurações >
  Ouvir respostas > Kokoro**: click
  **Baixar (375 MB)**, with progress and **Cancelar**, and pick **Dora**,
  **Alex** or **Santa**, each with **Ouvir exemplo**. Dora is chosen when the
  download ends. No account, no cost, and the text never leaves the PC. The
  phones offer it on **Voz da leitura** too and play the audio made by the PC;
  downloading and **Remover** are only on the PC. It takes about 400 MB of disk
  and, while reading, about 600 MB of memory, given back at the end of each passage.
  A failed reading says why; it never changes to another voice by itself.
  Windows only for now: elsewhere the option does not appear. Needs the new
  `bethstudio-web.exe`. Licenses and measurements:
  `docs/superpowers/specs/2026-12-28-voz-kokoro-design.md`.
- 🟢 **Ouvir a última resposta do agente, no PC** (2026-12-28) — asked by Rodrigo.
  The speaker button in the terminal bar, next to the microphone, reads the
  last answer aloud, then the question on screen and its options. It appears
  only in terminals whose Claude conversation the Studio can read, also in a
  detached window, and does not need the agent chat turned on. Click again to
  stop. While reading, a small control over the terminal (it takes no space
  from it) has **Pausar** / **Continuar**, the speed and **Parar**. In the agent
  chat each answer has the same button. It uses the voice chosen in
  **Configurações > Ouvir respostas**: this computer's Portuguese
  voice (no cost, the text stays here) or a voice service (the text read is
  sent to it and spends that account's balance). With no Portuguese voice, a
  notice says so and opens that page. One reading at a time across all
  windows; recording with the microphone or closing the terminal stops it.
  Changing tabs does not: the control moves to the corner of the window with
  the terminal's name. There is no automatic reading on the PC. The question
  on screen and the single reading across windows need the new
  `bethstudio-web.exe`; without it the button reads only the answer.
- 🟢 **Celular: ouvir a resposta do agente** (2026-12-24) — asked by Rodrigo.
  The speaker button at the top of a Claude terminal (and next to each answer
  in the chat view) reads the last answer aloud, then the question on screen
  and its options. A bar above the field has **Pausar** / **Continuar**, the
  speed (0.8× to 2×, remembered) and **Parar**. Code blocks and tables are
  announced, not read ("Trecho de código", "Tabela com 3 linhas"); paths become
  the file name and links become "link". Optional, **off by default**: **Texto
  e tema > Ler sozinho quando o agente terminar**, which works only while the
  page is open on the screen. It uses the device's own voice in Portuguese:
  no cost, and the text is not sent to a voice service. Recording stops the
  reading. The button is hidden where the device offers no voice to the page
  (Android's app WebView, for example).
- 🟢 **Celular: gravação de áudio em tela cheia** (2026-12-24) — asked by
  Rodrigo; the default on the phone page. Tapping the microphone opens a
  full-screen recorder: large timer, the waveform of the **whole** recording
  (real microphone levels) and **Parar** / **Cancelar**. After stopping, the
  same screen shows "Transcrevendo…", "Corrigindo…" (**Pular correção**) and
  then the text in large type, to read or tap and edit; the keyboard does not
  open by itself. **Enviar** sends it, **Regravar** drops only this dictation
  and records again, **Cancelar** restores what was in the field before, and
  **Ver terminal** closes the screen and leaves the text in the field.
  Failures (no sound, no speech, network, canceled) are explained there with
  **Tentar de novo**, **Baixar** and **Descartar**; the saved audio is kept
  until it is transcribed, discarded or replaced by a new recording. In the
  installed app the screen shows the timer only; the next app version adds the
  waveform, cancel from the page and hides its red bar while the screen is
  open.
- 🟢 **Celular: Painel** (2026-12-31) — asked by Rodrigo. The ⋮ menu of the
  phone page (list, grid and, inside the app, an open terminal) has **Painel**,
  read-only, with four tabs. **Agentes**: who is waiting for you, working,
  stopped or hibernated; tap one to open its terminal. **Grupos**: the agent
  groups with each member's state and coordinator; tap a member with an open
  terminal. **Contas**: the quota windows of every AI account, when each one
  renews, when it was read and why a reading failed, plus the balance of the
  Claude Studio providers ("Sem saldo informado" when the provider gives
  none). **PC**: CPU, RAM, disk and, on Windows, WSL2 memory and CPU. Only the
  open tab asks the PC, and only while the page is visible. Agents, groups and
  WSL2 come from what the Studio already read; accounts and balances use the
  Studio's last reading and ask for a new one at most every 10 minutes, without
  starting any program (accounts stored in the Studio are only re-read on the
  PC). Routes: `GET /api/phone/painel/{agentes,grupos,contas,pc}`, phone session
  required, no keys, folders or commands in the answer. `#painel` in the page
  address opens it directly. The native app list also has **Painel** in its ⋮
  menu (`/terminal/painel`), from the next app build on. Needs the new
  `bethstudio-web.exe` (API level 9); not yet tried on a real phone.
- 🟢 **Celular: responder às perguntas do Claude pelos botões** (2026-12-24) —
  the option buttons on the phone now cover the whole question flow. The full
  question is shown, multiple choice has check boxes and its **Next** /
  **Submit** button, and "Type something else" became **Escrever outra
  resposta**, which moves the PC cursor there and opens the message field. A
  tap lost because the connection dropped no longer leaves the buttons dead:
  they come back at once (or after 8 s without an answer) with a message to
  tap again. Multiple choice, the full question and **Escrever outra
  resposta** need the new `bethstudio-web.exe`.
- 🟢 **Phone web app: grid view** (button in the list header, remembered on the
  phone). Same cards as the Studio popup: screen print, name, folder, type and
  tab (or "Aba fechada"), with the same search as the desktop popup (name,
  folder, type, tab or #number; optional "search the screen too"), the
  Todos / Em abas / Sem aba / Encerrados filters and the type chips (one per
  type present, same groups and order as the sidebar, plus Agentes). Counts
  follow the other active filters. **Limpar filtros** clears state, type and
  search. Needs the Studio build with `/api/phone/layout` and
  `/api/phone/content`; with an older Studio the cards show without print and
  tab (2026-10-14).
- 🟢 **Provedores de IA: assinaturas e consumo** (2026-12-27) — asked by Rodrigo. **Configurações > IA e voz > Provedores de IA** opens with **Assinaturas e consumo**: one card per AI account of this PC (Claude, Codex, Cursor, Grok, Gemini, OpenCode Go) with each limit's percentage bar and renewal time, or the reason there is no data; accounts with usage come first. **Atualizar** reads again, the page's search also filters these cards, and **Mostrar na lateral** (off by default) is the sidebar option below. **OpenCode Go** always has a card: paste the key and press **Conectar**; the Studio checks it against OpenCode's usage API, stores it in the system vault only if it is accepted and shows the 5-hour, weekly and monthly usage at once. A refused or expired key, a key without a Go subscription or no connection shows what to do, and keeps the key already stored. **Trocar chave** and **Remover chave** are on the card. The stored key is used instead of the one in OpenCode's own `auth.json`, which is never changed: it only lets the Studio read the usage. The key never goes back to the page, to a log or to a URL. The page **Contas de IA** is gone: stored Claude accounts, hidden profiles and "Abrir o Claude com uma conta guardada" are here, folded under **Adicionar outra conta Claude e opções avançadas**; the former switch in **Avisos de agente** is now a shortcut to this page. Only on the PC. Needs the new `bethstudio-web.exe`. Code: `components/AiSubscriptions.tsx`, `ai_accounts.go` (`/api/ai-accounts/opencode/key` and `/remove`).
- 🟢 **Claude Studio: escolher os modelos por nome, com fila de provedores** (2026-12-30) — asked by Rodrigo; with the Beth Studio Router on. To register a provider, paste the key and press **Conectar**: the Studio reads its model list and opens it for you to tick. **Configurações > IA e voz > Claude Studio > Modelos** has every model the providers publish, one line per name: the same name in several providers is one model, a different name is another model. Search, filter by provider and **Sem censura**; models that do not chat stay hidden. The ticked ones are what `/model` shows. Each one shows its queue of providers (1º, 2º, 3º) with the state of each; arrows change the order and a click puts a provider first. A provider that publishes the same name later enters at the end of the queue; one you took out does not come back by itself. The rule for "sem crédito" is at the top of the same tab. The old tab **Troca automática** is now **Avisos e proteções**. OpenCode Go and Zen also give the context size of each model.
- 🟢 **Claude Studio: NanoGPT na lista de provedores** (2026-12-30) — asked by Rodrigo. **Adicionar provedor > NanoGPT**: paste the key and press **Conectar**. It speaks Claude's format, shows the balance and brings the context size of each model. The starting model is `arnict/deepseek-v4.1-flash-1214-uncensored`, which has a single route with cache discount. Not yet tested with a real key.
- 🟡 **Claude Studio: SubQ na lista de provedores** (2026-12-30) — asked by Rodrigo; tested only with a fake server that refuses everything SubQ's documentation does not list, and with the real Claude Code against it. **Adicionar provedor > SubQ**: paste the key, press **Conectar** and tick **SubQ Savant 1.5** (4 million tokens of context). It speaks OpenAI's Responses API, so it only works with the Beth Studio Router on, and Claude Code's web search does not work with it; the format is already set. The Snap models, which only make decisions, cannot be ticked. Claude Code assumes 4 million tokens only when SubQ is the starting model of the session; with another starting model it compacts at that one's size. A conversation that grew past 1 million tokens on SubQ does not fit a smaller model: before switching with `/model`, use `/compact`. No balance on the card: SubQ does not document an address for it. Code: `internal/openaibridge/subq.go`, `claude_studio.go`.
- 🟡 **Claude Studio: Jatevo na lista de provedores** (2026-12-30) — asked by Rodrigo; tested only with a fake server that answers like jatevo.ai does without a key, not yet with a real key. **Adicionar provedor > Jatevo**: paste the key and press **Conectar**. It speaks Claude's format, so it works with the Router on or off. It has two models, with 1 million tokens of context and the same price per token: `deepseek-v4.1-flash-1214` answers without reasoning, and `deepseek-v4.1-flash-1214-thinking` reasons first. No uncensored model yet: their site says "coming soon". No balance on the card: Jatevo does not document an address for it. Claude Code's tool search is kept off as a precaution, because they do not say whether they accept it. The form warns that requests go on to other companies. Code: `claude_studio.go`.
- 🟡 **Claude Studio: Coral Bricks na lista de provedores** (2026-12-31) — asked by Rodrigo; tested only with a fake server that answers like coralbricks.ai does without a key, not yet with a real key. **Adicionar provedor > Coral Bricks**: paste the key (`cb_…`) and press **Conectar**. It speaks Claude's format, so it works with the Router on or off, and the card shows the balance. The models are DeepSeek V4.1 Flash, Qwen4 35B and GLM 5.4, each also in an uncensored version (`abliterated`), with 1 million tokens of context. The end of the name sets price and speed: `-value` is the cheapest and may wait up to 2 minutes or refuse when they are full, no ending is the standard, `-fast` is the fastest and the most expensive. The starting model is `deepseek-v4.1-flash-value`. Claude Code's tool search is kept off as a precaution, because they do not say whether they accept it. DeepSeek there only reasons when asked, and they do not say whether the way Claude Code asks (`adaptive`) counts. The form warns that they keep conversations for up to 30 days unless Zero Data Retention is on in the account. Code: `claude_studio.go`, `claude_router_studio.go`.
- 🟡 **Claude Studio: provedor com a API da OpenAI** (2026-12-30) — experimental, tested only with fake servers. When adding **Outro endereço**, choose **OpenAI (Responses)** or **OpenAI (só Chat Completions)** in **Formato da API**; the default is still Claude's format. It only works with the Beth Studio Router on, which translates requests and answers. Claude Code's web search does not work with these providers.
- 🟢 **Claude Studio: raciocínio no Compute Cheap** (2026-12-29) — asked by Rodrigo. That server ignores the `adaptive` reasoning Claude Code asks for, so its models answered without thinking. With the Router, the request goes to it with a fixed limit (`enabled`, from the effort level, at most half of the answer size); if the server refuses, the Router tries once without the old reasoning blocks of the history (or with the smallest limit, when the reason is size) and keeps what worked for that conversation; only if that fails too does the request go without the change. Without the Router, applying Compute Cheap to the profile makes Claude Code itself ask that way; the model names in the profile get `[1m]`, which keeps the 1 million window. Only for models with that window. Other providers are not changed. Code: `claude_router_think.go`, `claude_studio_thinking.go`.
- 🟢 **Claude Studio: compactar ao chegar em um tamanho** (2026-12-29) — asked by Rodrigo. Each provider has the field **Compactar ao chegar em (tokens)** next to **Contexto do modelo**: Claude Code summarizes the conversation by itself a little before that size. Empty keeps Claude's default; the minimum is 100,000 and the maximum is the model context. Compute Cheap comes with 800,000, also in a registration that already existed, once: clear or change the field and your choice stays. It is written to the profile as `autoCompactWindow`, in Windows and in WSL, with or without the Router; Claude Code reads it when it starts, so sessions already open keep the old size until reopened. The value you had comes back when you switch or remove the provider. What you choose with `/autocompact` in Claude Code still wins for that model. With the Router, the smallest number among the providers that serve the starting model applies, so the conversation fits whichever takes over; a Router model can also have its own number. Needs the new `bethstudio-web.exe`.
- 🟢 **Uso e gasto do OpenCheap dentro do Studio** (2026-12-31) — asked by Rodrigo; PC only. The name of the OpenCheap provider is a button (small chart icon) in the Router statistics, in the cards of **Claude Studio > Provedores**, in **Uso gravado nas conversas** and in **Contas de IA**. It opens a panel with the total, a chart by day and the lists by model and by key, for **Gasto**, **Tokens** or **Pedidos**, in **Hoje (UTC)**, **7 dias** or **30 dias**, with the balance and **Abrir no site**. The numbers come from OpenCheap's management API, which needs its own optional key (`kl_rs_…`, created in their site under API keys › Agents; read scope is enough). The Studio tests the key before saving it, keeps it in the vault, sends it only to OpenCheap, and only reads. Without the key, or when the query fails, the panel shows the requests and tokens the Router measured on this PC, marked **Medido aqui**. It only queries while open, and keeps each reading for a minute. Tested with a fake server, not yet with a real key. Needs the new `bethstudio-web.exe`. Code: `claude_studio_spend.go`, `components/ProviderSpend.tsx`; another provider enters by the `panel` field of `cstCatalog`.
- 🟢 **Beth Studio Router: conversa grande demais** (2026-12-29) — asked by Rodrigo. When a conversation clearly no longer fits the provider, the Router answers at once instead of sending several MB to be refused, and Claude Code summarizes the conversation and goes on by itself. The size comes from what the provider measured in the last answer plus what grew since; the limit, from what the provider reported in a refusal or from its registered context. When in doubt the request goes through, and so does a conversation that comes back without shrinking. It never switches provider because of this. **Configurações > IA e voz > Claude Studio > Avisos e proteções > Conversa grande demais**: **Compactar sem enviar** (default) or **Desligado**. Needs the new `bethstudio-web.exe` and `bethstudio-tool.exe`.
- 🟢 **Beth Studio Router: agente repetindo a mesma chamada** (2026-12-29) — asked by Rodrigo. When an agent of `claude-studio` repeats the same tool call, with the same input and the same result, the Router warns at the 8th time in a row and pauses it at the 15th: the request does not go to the provider and Claude shows why. A message from you makes it continue; `/compact` always works. Waiting (`sleep`, wait tools) does not count, and each subagent has its own count. **Configurações > IA e voz > Claude Studio > Avisos e proteções > Agente repetindo a mesma chamada**: **Avisar e pausar** (default), **Só avisar** or **Desligado**. The notice names the agent and goes to its terminal (click it, or **Ir ao terminal** under **Últimos avisos**). Only the tool name and the count are stored. Works with the Router on. Code: `claude_router_loop.go`, `components/ClaudeStudioRouter.tsx`.
- 🟢 **Claude Studio: Beth Studio Router** (2026-12-29) — asked by Rodrigo. Off by default; Windows (with WSL), Mac and Linux. **Configurações > IA e voz > Claude Studio > Usar o Beth Studio Router** puts a small local program between `claude-studio` and the providers: `/model` lists the models of all registered providers, and choosing who serves each model applies to the next request of every open session, with the conversation kept and the profile untouched. The Studio reads each provider's model list and offers **Adicionar** when another provider seems to have the same model, showing both names before you confirm; censored and uncensored versions are never suggested as the same. One table has the models in the rows and the providers in the columns: each crossing says who serves (**Atende**) and changes it with a click (**Usar**). **Estatísticas** says who is serving **now** (2026-12-31): **Agora**, at the top, lists the requests in progress with provider and model, and the latest provider switches of the last 24 hours (from, to, when and why); each model says who serves it, even with a single provider or one with a problem. It refreshes by itself every 4 seconds, only while visible. **Ferramentas > Estatísticas do Router** opens it on its own page, without the settings menu: a separate window on Windows, a floating dialog elsewhere; the tab in the settings stays and has **Abrir em janela própria**. It compares, for each model, the providers that served it, today, in 7 or 30 days: typical time to first answer (and the slowest 1 in 20), tokens per second and failures. One sentence says who did better, only when there are enough requests and the difference is not chance. **Usar** changes the provider right there; the details have charts by hour or day, tokens, reasons of failures and automatic switches. It filters by model and by origin (Windows or WSL; older measurements say that the origin was not recorded), and **Sessões** says when each side last went through the Router. No conversation text is stored, and nothing is read with the page closed. The page has tabs (**Modelos**, **Troca automática**, **Provedores**, **Sessões**, **Estatísticas**); the pencil of each model has the name, position, visibility and context, and **Sessões** has the model for quick tasks. For WSL, **Permitir no firewall** asks once for the administrator permission. Restarting or updating the Studio does not interrupt answers. Turning it off gives the profile back as it was. **Automatic switching**: when a provider runs out of credit, is at its limit, fails or is offline, the request goes to the next provider **you** put in that model's list, before the Claude shows anything, and a notice says who left, why and who answers now. The conversation stays with the new provider, and the next conversation returns to the preferred one when it is back. You choose, for all models or for one, to switch, ask or stop when the credit ends; to switch or only retry on a limit or failure; to stop or use another model when nobody is left; and when to return. A provider without credit rests until the date it informs (or a growing interval) and leaves the rest when its balance rises, when a test passes or with **Tentar agora**. An error about the content of the request never changes provider. The default Claude (`~/.claude`) is never written.
- 🟢 **Claude Studio: trocar o provedor de API com a sessão aberta** (2026-12-28) — asked by Rodrigo. **Configurações > IA e voz > Claude Studio** (PC only) registers API providers and switches the one used by a Claude Code that has its own folder; the default Claude (`~/.claude`) is never written. The profile is `~/.claude-silk` when it exists (its sessions included), otherwise `~/.claude-studio`, in WSL or in Windows, chosen on the page. Each provider is a card, in the same look as Provedores de IA: the one in use comes first with a highlighted border and its open terminals, and every card shows the key state, model, context, balance (or why it could not be read; Silk also shows what is left of the monthly plan), requests and tokens of the last 30 days (input, output, cache read, cache written), the requests in the last hour and the last minute, and the busiest hour and minute (all counted from the conversations Claude Code saves on this computer, Windows and WSL; errors, tests and deleted conversations are not counted) and last test, with **Usar**, **Testar** and **Editar** (the confirmation and the form open inside the card); the last card is **Adicionar provedor**, and **Voltar ao anterior** is at the top; what the profile already used is imported as a provider and keeps its own key command. Ready entries, all editable: Silk, Malibu, OpenCheap, Compute Cheap, OpenCode Go, OpenCode Zen, DeepSeek, OpenRouter, Z.ai, Kimi, or another address; privacy notes appear for OpenCheap and Malibu. Before a switch the Studio asks each model one short question; if the key is refused, there is no credit, the model does not exist or the format is not Claude's, nothing changes. Open sessions use the new provider on the next question, with their history. A session fixed on a model with `/model` keeps asking for the old one: use `/model` again or Retomar. Terminals of this profile, and only those, get a small **Provedor: X** menu in the header and in the chat footer, and the footer percentage uses the provider's context. **Instalar comando** creates `claude-studio` in `~/.local/bin` (never over a file that is not ours, never editing `.bashrc`); **Abrir terminal** opens it. **Permissões** (ask, accept edits, automatic, bypass) and **Claude sem mouse** (2026-12-29), next to the command, are kept in the profile of the chosen side and apply to sessions opened from then on; nothing changes until you choose. `claude-silk` does not change. Keys stay in the Studio vault (`secrets.dat`); in WSL also in a 0600 file inside the profile, because Claude reads it with `cat`; they never go back to the page, to a log or to a URL. The balance shows when the provider publishes one. Code: `claude_studio*.go` (`/api/claude-studio`), `components/ClaudeStudioSection.tsx`, `ClaudeStudioChip.tsx`.
- 🟢 **Contas de IA: a cota de cada conta na lateral** (2026-12-15, Atualizado 2026-12-27) — asked by Rodrigo; optional, **off by default**: **Configurações > IA e voz > Provedores de IA > Mostrar na lateral** (`bethstudio.aiAccounts` in the page preferences). One person can have several accounts per tool; each configuration profile is one account. The open sidebar gets a **Contas de IA** block at the bottom, grouped by tool (icon and name), one line per account: short label (profile name, or the start of the e-mail), two thin bars with the percentage used of the **5 h** and **weekly** windows, colored like the Medidor de limites (attention from 70%, urgent from 90%), and the account in use marked with a dot; the block folds to one line. The collapsed rail shows one ring per account (tool icon inside, arc = the worst window, dashed when there is no data). Hovering shows e-mail, profile, plan, each limit with when it renews ("renova em 2h14 (hoje 17:00)") and how old the data is; a click opens a popover with one card per account (e-mail, profile, plan, "em uso", each window with bar, percentage and renewal, last update and source) and **Atualizar**; Esc or a click outside closes it. Sources, all on this PC: **Claude** — profiles `~/.claude` (the plain `claude` command, marked "em uso") and every `~/.claude-*` / `~/.claude[0-9]*` folder with `.claude.json` or `.credentials.json` (a `CLAUDE_CONFIG_DIR`), on Windows and in WSL distros that are already running; e-mail and plan from the profile's `oauthAccount`; the windows from Claude's usage API (`/api/oauth/usage`) called with the login Claude Code itself saved in that profile — read in place, sent only in the Authorization header, never refreshed, copied, written or logged; an expired login shows "sem dados" with the reason — or from the statusline file of the Medidor de limites (`claude-limits-<profile>.json`), whichever is newer. The same account in Windows and WSL is one card. **Codex** — `~/.codex` and `~/.codex-*`: the 5 h and weekly windows from the newest session files (same reading as the Medidor de limites), e-mail and plan from the `id_token` claims. **Cursor**, **Grok**, **Gemini** — only e-mail and plan (Cursor editor database read-only, `~/.cursor/cli-config.json`, `~/.grok/auth.json`, `~/.gemini/google_accounts.json`): none of them stores the quota on the PC, so their accounts show "sem dados" with that reason instead of a guess. **OpenCode Go** (2026-12-27) — the `opencode-go` key that OpenCode itself saved in `~/.local/share/opencode/auth.json` (Windows and running WSL distros; the same key in both is one card and one call) and the official usage API (`opencode.ai/inference/go/v1/usage`): the **5 h**, **weekly** and **monthly** windows; the month is a third thin bar in the sidebar and counts for the ring color, and a limit that ran out shows the "esgotada" badge. The key goes only in the Authorization header, never copied, written, logged or sent to the page. A refused or expired key, or a key without an active Go subscription, shows "sem dados" with what to do. Other OpenCode providers are ignored. API-key accounts show "sem dados: conta por chave de API". Light refresh: the page asks every 5 min (not while hidden) and when the popover opens; each Claude or OpenCode Go account calls the API at most every 4 min (45 s with **Atualizar**) and waits the `Retry-After` (or 10 min) after a 429 or error. `events.log` gets only `COTAS claude conta=<profile> erro=…` / `COTAS opencode conta=<where> erro=…` lines, never e-mail, token or key. **One card per account** (2026-12-16): a detected Claude profile and an account stored in the Studio with the same e-mail (case-insensitive; a stored account counts when its nickname is its e-mail) become one card, with the data of the valid, newer source and both origins in the second line ("perfil padrão, Windows, WSL Debian · também guardada no Studio"); a profile without e-mail is never merged. **Remover da lista**: each card in the popover has a discreet "⋯" (on hover) — for a detected profile it only hides it (nothing on disk is touched; the list is `ai-accounts-hidden.json` in the Studio data folder, and **Configurações > IA e voz > Provedores de IA > Adicionar outra conta Claude e opções avançadas > Perfis ocultos** has **Mostrar de novo**); for a stored account it deletes the token from the vault after a confirmation inside the popover; a merged card offers both. **Profiles without any login** (no token, no statusline) leave the sidebar and fold into a "N perfis sem login" footer in the popover; an expired login still shows. The Medidor de limites stays as it was. Not in the phone app yet. Needs the new `bethstudio-web.exe`. **Atualizado 2026-12-30** (asked by Rodrigo): the card **Contas de IA** also has the group **Claude Studio**, with each registered provider: balance (or why there is none), key state, who is answering and who is resting, and until when. It is read when the card opens and with **Atualizar**.
- 🟢 **Contas de IA: várias contas Claude logadas no Studio** (2026-12-16, Atualizado 2026-12-16) — asked by Rodrigo. **Configurações > IA e voz > Provedores de IA > Adicionar outra conta Claude e opções avançadas** (PC only; until 2026-12-27 it was the page Contas de IA). **Adicionar conta Claude**: give a nickname; the Studio runs Claude Code's own `claude setup-token` in a pseudo-terminal (ConPTY on Windows, the system `script` on Mac/Linux) with `HOME` and `CLAUDE_CONFIG_DIR` in a temporary 0700 folder that is deleted at the end and without the Studio's `ANTHROPIC_*`/`CLAUDE_*` variables; it captures the authorization link (`…/oauth/authorize?…`, from the text or the OSC 8 hyperlink) and shows it with **Abrir no navegador** and copy (the page says to be logged in to the right account in claude.ai first; Claude may also open the browser by itself); the person pastes the code, the Studio types it into the pseudo-terminal, reads the long-lived token Claude prints (also when the ~80-column screen wraps it) and stores it in the system vault — Windows DPAPI (`secrets.dat`), macOS Keychain (`security`, token via stdin), Linux libsecret (`secret-tool`, token via stdin) or the 0600 vault file without it — never in an open JSON, log, URL, HTTP response or the repository; then it kills the process tree (Job object on Windows, process group on Unix). One login at a time, 10-minute deadline, **Cancelar**. When the browser is already logged in to claude.ai, Claude may finish the authorization by itself (local callback) and print the token without ever showing the link or asking for a code: the Studio stores that token too (it belongs to the account logged in to that browser). If Claude exits without a token, or the link does not appear within 30 s, the page shows the error with Claude's exit code and its last screen lines (tokens hidden) and a **Tentar de novo** button with the same nickname; `events.log` gets `CONTAS claude login fim estado=… saida=<code> motivo=…`. Each account has a nickname (rename), and **Remover** deletes the token from the vault. `claude-accounts.json` keeps only id, nickname and date. **Usage of each stored account**: a minimal call of the CLI with only the token in the child's environment (`CLAUDE_CODE_OAUTH_TOKEN`, temporary `HOME`, `DISABLE_AUTOUPDATER=1`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`): `claude -p --output-format stream-json --verbose --model haiku --system-prompt "Responda só: ok" --tools "" --strict-mcp-config --no-session-persistence --disable-slash-commands --setting-sources project` with stdin `ok` (about US$0.0001 per call); from its output only the `rate_limit_event` line is read: `status` (allowed, allowed_warning = "perto do limite", anything else = "esgotada") and `unifiedWindows.five_hour` / `seven_day` (`utilization` 0..1, `resetsAt`); a missing 5 h window means it has not started (0%). Cache of 10 min per account, at most 3 calls at once, the refresh button forces it (at least 30 s apart); without the event the account shows "uso indisponível" with the reason. The stored accounts also appear in the **Contas de IA** sidebar block and popover (with the option on), marked "conta guardada no Studio", with "esgotada"/"perto do limite" badges; the account Claude Code is already logged in to keeps the source of the entry above (no extra call). Optional, **off by default**: **Abrir o Claude com uma conta guardada** (same page, Windows): in **Novo terminal**, with the Claude agent and PowerShell or cmd, a "Conta do Claude" choice appears; the tab types `bethstudio-tool.exe --claude-conta <id>`, which reads the token from the vault and starts `claude` with it only in that process's environment (the typed line has no token). `events.log` gets only `CONTAS claude …` / `COTAS claude guardada=<id> …` lines. Tests use fake vault, fake pseudo-terminal and fake CLI output. Needs the new `bethstudio-web.exe` and `bethstudio-tool.exe`.
- 🟢 **Medidor de limites** (2026-12-04, Atualizado 2026-12-16) — optional, off by default: **Configurações > Aparência geral > Avisos de agente > Medidor de limites** puts a small meter in the sidebar rail with the usage of the 5-hour and weekly windows of your Claude and Codex accounts (5 h big, week as a second bar), the color turns amber at 70% and red at 90%, and the tooltip says "renova em 2h14", where the data came from and how old it is. With the notification switches on, it warns once per window at 80% and at 95%. It reads only local data, with no login and no vendor API: **Codex** is exact (the `rate_limits` of the newest session files, Windows and running WSL distros); **Claude** is exact too, but comes from the Claude Code statusline, which must write `%APPDATA%\bethstudio\claude-limits-<account>.json` (a small block in the statusline script; only Pro/Max accounts, and the numbers refresh when a session of that account answers). One entry per `CLAUDE_CONFIG_DIR`. There is no estimate: when the statusline never wrote, Claude shows nothing, and a window that already renewed shows "—". Not covered: Claude running inside WSL (its own statusline would have to write the file), and API-key accounts (no window to measure). `events.log` gets only lines like `LIMITE claude 5h=71%`. While **Mostrar na lateral** (Provedores de IA) is on, the Studio hides this meter from the sidebar by itself (the same quota twice), and its 80%/95% warnings stop with it; turning the Contas de IA off brings it back as its own switch says. The switch in Configurações shows "Escondido enquanto as Contas de IA estão na lateral." (decision by Rodrigo, 2026-12-16). Only on the PC. Design: `docs/superpowers/specs/2026-12-04-medidor-limites-design.md`.
- 🟢 **Aviso de agente parado por limite de uso** (Atualizado 2026-12-09) — optional, off by default (like the other agent notices): **Configurações > Aparência geral > Avisos de agente > Avisar quando parar por limite de uso**. When an agent in a terminal (Claude Code, Codex, or any agent that prints an API quota error) stops because the usage quota ran out, the Studio shows a system notification and a short notice inside the Studio, plus a beep if **Som** is on: "Claude · pasta parou: acabou a cota de uso. Volta: 3pm." The return time is shown when the agent prints it ("resets 3pm", "reset at 15:00", "try again at 3:05 PM", "try again in 2 hours"). Recognized: "Claude usage limit reached", "5-hour / weekly limit reached", "limit reached ∙ resets …", "You've hit your (usage) limit", "rate limit reached/exceeded", "quota exceeded", "exceeded your current quota", and `rate_limit_error` / `insufficient_quota` on an `API Error`/429 line. It reads only the last 20 non-empty lines of the screen of agent terminals, skips diff lines and quoted text (a diff or a reply that only mentions "rate limit" does not trigger it), and does not warn while the agent is working. One notice per terminal per episode: it warns again only after the agent has gone back to work. While the Studio window is hidden in the tray or minimized the screens are not read, so the notice comes when the window is shown again. Only a notice: it does not switch accounts or work around the limit. Only on the PC. Code: `bethstudio-web/frontend/src/lib/quotaStop.ts`.
- 🟢 **Caixa de não lidos dos agentes** (Atualizado 2026-12-09) — optional, off by default: **Configurações > Aparência geral > Avisos de agente > Caixa de não lidos**. Puts an inbox icon with the number of unread items in the tab bar (next to the CPU alerts); the click opens one list with the agents that **finished their turn** (running → ready) or **wait for you** (permission/choice), each with a short preview (at most 2 lines, no markdown) of the last reply, how long ago, and a click that takes you to the terminal. An item enters only on the change of phase (not an old idle state, not after F5) and only if the terminal was not on screen at that moment (active tab with the stage visible and the window visible, or its own window). It stays unread until the terminal is on screen or opened from the list; **Marcar todos como lidos** clears the counter. "Aguardando você" comes first, then the newest. It leaves the list when the agent works again or the terminal closes. Preview: for a known Claude session, the end of the last assistant reply read once from the transcript (`POST /api/chat/last`, no reader kept, content never logged); otherwise (and for waiting) the last useful lines of the screen, without the TUI frame and footer. The list survives F5 (`localStorage`, at most 100 items, per pane + session). Only on the PC. Inspired by ORCA's activity inbox. Code: `bethstudio-web/frontend/src/lib/inbox.ts`, `useInbox.ts`, `components/InboxBell.tsx`; design `docs/superpowers/specs/2026-12-09-caixa-nao-lidos-design.md`.
- 🟢 **Continuar agentes parados pelo limite** (2026-12-28) — asked by Rodrigo; Claude Code only. After you solve a usage limit in one terminal (another account, extra usage), the other Claudes stay stopped. **Ferramentas > Continuar agentes parados pelo limite** (also a button in **Todos os terminais** and an item in the tray menu) lists the Claudes stopped by the limit, already checked, and the ones left out with the reason (working, waiting for an answer, text typed in the box…). **Continuar** goes one terminal at a time: if the limit menu is open it chooses **Stop and wait for limit to reset** by its text, checking the cursor on the screen before Enter; then it pastes `continue`, checks the box, presses Enter and checks that it left and that the limit is gone. The options that buy usage or change plan or model are never chosen, and if the option is not on the screen nothing is pressed. It runs in the Studio itself: closing the window does not stop it.
- 🟢 **Menu Ferramentas** (2026-12-28) — asked by Rodrigo: a button next to **Configurações** in the sidebar, open or collapsed, with a small menu (arrows, Enter and Esc work).
- 🟢 **Grupos de agentes** (2026-12-29) — asked by Rodrigo; first step, Claude Code only (Windows and WSL), PC only. **Ferramentas > Grupos de agentes** shows one card per group: how many agents are working, waiting for you, stopped or closed. **Novo grupo** gives a name to the open agents you choose; an agent is in one group only, so adding it to another removes it from the first. After the PC or the Studio restarts the agents of a group wait for the click, even with **Retomar sessões** on automatic (which keeps resuming those outside any group): their terminals come back in place, without the conversation. What you ask for still works for everyone: **Retomar** in the band, `bethstudio-tool restaurar`, waking a hibernated agent, the coordinated pause. **Abrir grupo** resumes only the closed agents, three at a time, each in its own folder and in the same conversation, and shows the progress or the reason next to each one. A conversation that no longer exists is not replaced by a new one; one above 300 MB asks for **Abrir mesmo assim**. The group follows `/clear` and `/resume`. The same conversation is never opened twice: the group, the restore band, the resume queue and the coordinated pause share one reservation, and when it is not possible to tell whether a conversation is already open, the group does not open it. If the restore already recreated the terminal, the group uses it, unless you have already run something in it. **Editar** renames, says who coordinates whom (optional), removes an agent or deletes the group; terminals and conversations stay. Windows agents are recognized through the hook of **Configurações > Retomar sessões**. With no group, nothing changes. Saved in `agent-groups.json` (no conversation content). Needs the new `bethstudio-web.exe`. Code: `agent_groups.go`, `agent_groups_open.go`, `agent_groups_hold.go`, `agent_groups_api.go`, `resume_claims.go`, `components/AgentGroups.tsx`.
- 🟢 **Mapa do grupo** (2026-12-29) — asked by Rodrigo; Claude Code only, PC only. **Ferramentas > Grupos de agentes > Abrir mapa** opens the group on the whole window: one card per agent with its name, state, what it is doing, and today's requests and tokens; lines of who coordinates whom (**Esconder quem coordena** hides them), and lines with the number of bridge messages between two agents in the last 7 days, dashed red when a question had no answer. Click an agent for its numbers today and for the whole conversation, its latest actions, **Ir para o terminal**, **Fechar** or **Retomar conversa**; click a message line to read the messages. Drag the cards (the place is remembered; **Organizar** undoes it), zoom with the wheel, or use the keyboard. In a narrow window it is a list. An agent just opened through the bridge by a member shows as **entrando…**, here and on the group card. Numbers come from the recorded conversations, each answer counted once, with the previous conversations of the same agent and its subagents; tokens are the new ones (read, cache write and output), with what was re-read from the cache on a separate line. Unavailable numbers show as "sem dados". Nothing is read while the map is closed, and it never starts a stopped WSL. Design: `docs/superpowers/specs/2026-12-29-grupos-de-agentes-design.md`. **Atualizado 2026-12-30** (asked by Rodrigo): **Adicionar agentes** in the map itself opens the same list with search used by the group card; the agents enter in a free place, without moving the cards you arranged. **Abrir um agente novo**, in the same list (map and group card), opens a terminal with Claude already in the group: choose Windows or a WSL distro, the folder (starts with the group's most common one, with suggestions and **Procurar…**), an optional name and, when the PC has more than one, which Claude. You stay on the map: the card shows **Abrindo** and becomes the agent; the terminal gets its own tab. If Claude does not start, the place is undone and a notice says why.
- 🟢 **Ponte só dentro deste grupo** (2026-12-29) — asked by Rodrigo; per agent group, **off by default** (any agent talks to any agent): **Ferramentas > Grupos de agentes > Editar**. With it on, the agents of that group exchange bridge messages only among themselves, in both directions, including by side (`wsl`, `windows`, `mac`), by name, folder or old id, with agents of another PC, and with `ponte abrir/tela/escrever/esperar`. **Quem de fora pode falar com este grupo** (collapsed, empty by default) lets chosen outside agents in, both ways; being let in is tied to the conversation (it follows `/clear` and `/resume`), never to the name, and it does not link two groups: if the agent let in belongs to another closed group, that group must also let in the agent it talks to. Whoever is blocked gets an error at once, with no name, folder or subject from the other side, and nothing is queued; `ponte_agentes` only lists who can be reached. Messages already waiting when the option is turned on are held: they appear in **Mensagens da ponte** as *retida*, are delivered if the option is turned off or the agent is let in, and otherwise expire at the usual deadline with a notice to the sender. Beth Studio itself still talks to everyone. While any group is closed, the `ponte` command works when Claude Code itself runs it: the Studio recognizes the conversation by its process and its bridge server, and the command acts as that agent, with the same rule. Any other terminal cannot send or read, and the refusal tells an agent not to repeat the command and to use the `ponte_enviar` tool. A Claude Code that an agent of the group opens through the bridge joins the same group by itself, coordinated by the one that opened it; until its conversation is registered (usually seconds) nobody talks to it through the bridge, but the opener can read its screen and write in it. Other tools (Codex etc.) cannot be in a group yet, so an agent of that group cannot open them. It separates subjects; it is not a security barrier against a malicious program of the same user. The bridge program already installed in the agents does not need updating. Needs the new `bethstudio-web.exe`. Code: `ponte_grupos.go`, `agent_groups.go`, `components/AgentGroups.tsx`.
- 🟢 **Buscar nas sessões** (2026-12-28, Atualizado 2026-12-29) — asked by Rodrigo; Claude Code only, PC only. **Ferramentas > Buscar nas sessões** searches a text or term across **every Claude Code session open right now** (WSL and Windows) and says in which terminal/session it appears, with the snippets. Search field (focused on open), options **sem acento/maiúscula** (on by default), **palavra inteira** and **expressão regular**, and scope boxes **Conversa / Memória / Instruções (CLAUDE.md, AGENTS.md) / Estado salvo**. Results are grouped by terminal (the bridge agent name when there is one, otherwise the folder), with side, profile, number of occurrences and the first snippets, each with the role (pessoa, agente, ferramenta…) and the line's date, and a **Ir para o terminal** button. The search is a loose window: it opens at the right without darkening the Studio, can be dragged by the title and resized, stays open after **Ir para o terminal**, and the terminals keep working while it searches. When it stops at the limit (40 s) it says the result is partial instead of saying the term does not exist. Each result shows the state of the session: **ativa** (Claude is running in it), **hibernada**, **parada** (terminal open, without that Claude) or **encerrada**; **incluir encerradas** (on by default) also searches the sessions Claude has already left in the terminals of this host. A session that is parada or encerrada gets **Apagar**: after a confirmation in the card, the conversation and its folder move to `bethstudio-lixeira` inside the Claude profile, with **Desfazer**, and are removed for good only by a later deletion, once older than 30 days. The processes are read again at the click, and nothing is deleted if the session is in use or that cannot be confirmed. Memory, instructions, saved state and the terminal are not touched. Windows only (code: `session_delete.go`). It reads only the files of the open sessions (the open terminals of the host crossed with the agent-session registry), never the whole disk, so it stays fast even with a 21 GB `~/.claude/projects`. The snippets are shown exactly as they are (Rodrigo owns the sessions and wants to see the content); the term and the snippets never go to any on-disk log. Open sessions whose transcript is gone are shown as "sessão aberta, sem transcrito no disco (arquivado?)". Only in the Studio of this computer (never the remote Studio nor the bridge token). Code: `bethstudio-web/session_search.go`, `session_search_run.go`, `session_search_api.go`, `frontend/src/components/SessionSearch.tsx`, `frontend/src/lib/sessionSearch.ts`.
- 🟢 **Fechar sozinho o menu de limite** (2026-12-28) — optional, off by default: **Configurações > Aparência geral > Avisos de agente**. When Claude opens the limit menu, the Studio chooses **Stop and wait for limit to reset**, so the terminal can receive messages again. It never sends `continue`. It waits for two readings with the cursor in the same place, so it does not get in the way of someone choosing, tries at most twice and then warns.
- 🟢 **Ao trocar de conta, continuar e não perguntar mais** (2026-12-28) — asked by Rodrigo; optional, off by default: **Configurações > Retomar sessões**. Claude Code 2.1.358 asks whether a conversation started on another account continues on the one now in use. With it on, in any Claude terminal, the Studio chooses **Continue, and don't ask again for…** (or **Continue** when that is the only one). The history is then used on the new account, the admins of its organization may be able to read it, and Claude remembers the choice. If the account in use is an API key, billed by use, it does not answer and warns.
- 🟢 **Continuar quando o limite renova** (Atualizado 2026-12-09) — optional, off by default: **Configurações > Aparência geral > Avisos de agente > Continuar quando o limite renova**, with **Texto enviado** (default `continue`) and **Margem depois da renovação** (default 2 min). When a Claude Code or Codex terminal (recognized by its process, never a shell) stops on a usage-limit screen and the return time is known, the Studio waits for the official reset plus the margin and types the text in that terminal (bracketed paste + Enter, like the message queue). The time comes from the account first (limits meter, when exactly one account of that provider has a 5-hour or weekly window at 95% or more) or from the screen ("resets 3pm (America/Sao_Paulo)", "15:00", "Dec 12, 9am", "try again at 3:05 PM", "try again in 2 hours"); unknown time = nothing happens besides the existing notice. A discreet **"Continua às 15:02"** chip with an X to cancel shows in the terminal header, on the terminal's row in the sidebar and on its card in **Todos os terminais**. Right before typing it asks for a fresh screen and cancels (with a short notice) if the terminal closed, the agent changed, the limit message is gone, the agent is working, a permission/choice prompt is on screen, you typed in that terminal, or there is text in the agent's input box. Several terminals due at the same time go 10 s apart. At most one try per stop: if the same terminal hits the limit again within 30 min of a continue, or still shows the limit 3 min later, it only warns. With the window hidden in the tray it keeps working: it briefly re-reads the screens once a minute to notice a new stop and wakes them at the due time (the browser may delay hidden-page timers up to about a minute). Plans live in the window's memory (a reload re-detects them from the screen). Does not switch accounts or work around limits. Only on the PC. Also fixed: the limit notice now fires for an idle Claude (the static ✳ title no longer counts as working). Code: `bethstudio-web/frontend/src/lib/quotaResume.ts`, `quotaResumeHook.ts`; design `docs/superpowers/specs/2026-12-09-continuar-apos-limite-design.md`.

## 8. SSH, serial, and SFTP

- 🟢 Saved SSH hosts and serial ports. Password and key passphrase in
  DPAPI. The terminal title is `user@host:port` (patch 0184, 0188).
- 🟢 SSH and serial opened from Studio land in workspace `beth-studio`
  (patch 0190).
- 🟢 SFTP in its own taskbar window (folder icon on an SSH terminal, or
  `bethstudio-web.exe --sftp`): Local | Remote panes and an upload/download
  queue (patch 0188).
- 🟢 If an SSH session prints an `http://localhost:port` link, that port
  is opened on this PC and forwarded through the SSH session already
  open (agent login).

## 9. Database

🟢 Its own taskbar window, title **Banco de dados**. The Studio toolbar
button opens it or focuses it. The palette button opens the same theme
list as a terminal (search, dark/light and origin filters, swatches).
Click a theme to paint this window and Beth Studio; click outside the
panel to close it. Hover previews and does not save.

- 🟢 PostgreSQL, MySQL, SQL Server, and SQLite. Connections in
  `db-connections.json`. Passwords in DPAPI. Optional read-only.
- 🟢 Tree: connection → database → schema → Tables, Views, Materialized
  Views (PostgreSQL), Functions, Queries.
  PostgreSQL and SQL Server list every reachable database, unless the
  connection has an **Banco inicial**: then only that one opens (2026-10-10).
  The connection form has a **Selecionar** button next to **Banco inicial**
  that lists the reachable databases to pick from (2026-10-10).
- 🟢 SQL editor with autocomplete, saved queries (`db-queries.json`), and
  export.
- 🟢 Database assistant: a model chosen under Settings → Banco de dados,
  separate from the voice model. It corrects SQL or answers a question
  about the open database. It does not run the SQL and does not send
  rows or passwords.
- 🟢 Cell editing in the result grid. Double-click or F2 a cell in the
  table browser, or in a simple one-table SELECT that includes every
  primary-key column. Enter saves, Esc cancels, and the cell menu can
  set NULL. A read-only connection, a JOIN, or a table without a primary
  key stays read-only. Only columns that come straight from the table can
  be edited (not `nome AS id` or `upper(nome)`). In the SQL editor the
  update changes one column and only commits when exactly one row
  matches the key.
- 🟢 **Inserir, apagar e duplicar linha** in the table browser (Dados):
  **Nova linha**, **Duplicar** (copies the row without the key) and
  **Apagar** in the toolbar and in the right-click menu. Edits, new rows
  and deleted rows stay pending and highlighted (new rows show `+` and
  `(padrão)` for columns that will use the database default; deleted rows
  are struck through) until **Aplicar**, which writes everything in one
  transaction: every UPDATE/DELETE must match exactly one row by its
  primary key, and if anything fails nothing is written. **Descartar**
  drops it all. While changes are pending, paging, sorting, filters and
  reload wait (2026-10-01).
- 🟢 **Apagar várias linhas** (table browser and SQL results). Click a row
  number to mark it, Shift+click to mark a range, click the `#` header to
  mark all. **Apagar N** opens a confirmation popup showing the table, the
  key column(s) that identify each row, and a sample of the rows; from 20
  rows up it asks to type the count. It deletes right away, in one
  transaction that only commits if every row matches its key exactly
  (nothing is deleted otherwise). In the SQL editor it only works when the
  result is a simple one-table SELECT with a primary key that is in the
  result (and not an alias or expression); otherwise the button is disabled
  and its tooltip says what is missing, e.g. to add `id` to the SELECT
  (2026-10-02).
- 🟢 **Histórico geral de consultas** (scroll icon in the SQL editor,
  2026-10-02). Every execution, from any connection and database, is
  recorded on the server in `db-history.jsonl` (last 5,000; SQL, connection,
  database, time, duration, rows, error). The dialog lists them newest
  first and searches as you type (every term must appear in the SQL, the
  connection name or the database; matches are highlighted), filters by
  connection or "só as que deram erro", and pages 200 at a time. Click a row
  to open its SQL in the connection and database where it ran; **Só o SQL**
  pastes it into the current editor; copy; remove one; **Limpar tudo**
  asks first. Only statements that actually ran are recorded (a pending
  confirmation is not).
- 🟢 The tree lists every database the user can access (PostgreSQL, SQL
  Server), even when the connection has an initial database; that one is
  bold (2026-10-02).
- 🟢 **Consultas salvas para todas as conexões** (2026-10-02). In the SQL
  editor, the bookmark button (or the saved-queries panel) saves the
  current SQL under a name, with a choice of **Todas as conexões**
  (default) or **Só esta conexão**. A query for all connections shows in
  the saved list of any connection and database, tagged "todas", and in
  the tree's **Queries** folder. The same name can exist for all
  connections and for one connection. Stored in `db-queries.json` with an
  empty `connId`.

## 10. Beth Studio Mobile

Remote access from the phone works today, in two ways, both described in
section 7:

- **Phone web page**: free, in the phone's browser, through your own server
  (`bethstudio-proxy`) or the Cloudflare Tunnel.
- **iOS and Android app** (`bethstudio-mobile/`, Expo): a shell around that page
  with native recording, a send queue and the first native screens. The source is
  open (MIT); the ready-made app in the store is paid.

## 11. Not in the product

- ⚪ Redis, MongoDB, and Oracle.
- ⚪ SSH tunnels for database connections.
- ⚪ ER diagram, BI, scheduling, and a Backups folder.
- ⚪ ProxyJump, agent forwarding, snippets, SFTP as a drive letter,
  folder sync.
- ⚪ X11, RDP, or VNC inside BethStudio.
- ⚪ Cloud sync of hosts.
- 🟢 **macOS** (Apple Silicon): the Studio opens in a native window, starts
  `bethstudio-host`, and keeps terminals after the window is closed
  (patch 0206). Serial ports, the Windows task manager, and the WSL gate
  stay Windows-only. On macOS the UI hides every WSL and Windows-shell
  control (PowerShell, cmd, Git Bash, WSL settings/filters, task-manager
  WSL card, CPU-limit WSL option) and Voice/IA copy talks
  about the Mac, not Windows/WSL. The agent bridge works on the Mac since
  2026-12-15 (Atualizado 2026-12-27).
- 🟢 **Apple Container no macOS** (2026-11-24, patch 0207). Where Windows
  offers WSL, macOS offers [Apple Container](https://github.com/apple/container)
  in **Novo terminal**: running containers (`container exec -it`) or images
  (`container run --rm -it`). The sidebar groups them as **Container**. If the
  CLI is installed but the service is down, a helper entry explains
  `container system start`.
- 🟢 **Instalador .dmg no macOS** (2026-11-24). `./pack-bethstudio-macos.sh`
  builds the Studio (React + Go/WKWebView), packs `Beth Studio.app` with
  host and CLI, writes `dist/macos/BethStudio-macOS.dmg`, and with
  `--install` copies the app into `/Applications`.
- 🟢 **Linux em modo servidor** (2026-12-15). `./install-bethstudio-linux.sh`
  compiles host, CLI and Studio on the Linux machine itself (no sudo) and
  installs them in `~/bethstudio/bin` with a **user** systemd service
  (`bethstudio.service`). The Studio runs **without window or tray**
  (`--server`, the default on Linux): it starts and watches
  `bethstudio-host` as on Windows and Mac, keeps the page only on
  `127.0.0.1:47830`, and the page opens in the browser of another PC through
  an SSH tunnel (`ssh -N -L 47830:127.0.0.1:47830 user@host`). The page token
  is kept in `~/.config/bethstudio/studio-token` (0600), so the address in
  `studio-url` stays valid after a restart; it never goes to the log.
  Stopping the service stops only the Studio: the host and the terminals keep
  running (`KillMode=process`). With `--ponte` the script turns on the
  agent bridge and registers `beth-ponte` in Claude Code
  (`bethstudio-web ponte-mcp`), so agents in the terminals of that Linux talk
  to each other through the bridge. Data in `~/.config/bethstudio`, logs in
  `~/.local/state/bethstudio-web` and `journalctl --user -u bethstudio`. Not
  on Linux: a window, the tray, native dialogs (pick folder, save as), the
  serial ports, WSL, the CPU and RAM limits, and the processes left by agents.
  Guide: `docs/LINUX.md`.
- ⚪ A Studio window on Linux (webkit2gtk); Linux runs as a server (above).

---

## Build & run

```sh
# From upstream-wezterm/. Strawberry Perl MUST be on PATH (openssl-sys).
export PATH="/c/Strawberry/perl/bin:$PATH"
cargo +nightly build --release -p wezterm -p wezterm-mux-server

# Then, from the repository root (PowerShell):
#   powershell -File bethstudio-web\build.ps1   # Beth Studio
#   pack-bethstudio-setup.ps1                   # installer
```

Daily launch: `run-bethstudio.cmd` (starts `bethstudio-web.exe`). Never use plain
`wezterm` from PATH, which may resolve to an installed copy.

Toolchain: **Rust nightly 2026‑06‑05**, **Strawberry Perl 5.36**, **MSVC
nmake**, **VS 2022 Build Tools**. Details in `upstream-wezterm/PATCHES.md`.

## Where things live

| Path | What |
| --- | --- |
| `upstream-wezterm/` | Vendored wezterm (read‑only except documented patches). |
| `upstream-wezterm/wtinator/` | The Beth Studio delta crate (host helpers, themes, groups, session, notifications). |
| `upstream-wezterm/PATCHES.md` | The authoritative log of every upstream change. |
| `upstream-wezterm/patches/NNNN-*.md` | Per‑patch design notes. |
| `bethstudio-web/` | Beth Studio (Go + React, WebView2). |
| `bethstudio-mobile/` | iOS and Android app (Expo). |
| `docs/FEATURES.md` | The original design spec (includes planned/future ideas). |
| `docs/ARCHITECTURE.md`, `docs/PROJECT_LAYOUT.md` | How the pieces fit together. |
| `%APPDATA%\bethstudio\` | Runtime data: `session.json`, downloaded `themes\`, Studio settings. |

## Full patch index

The complete, authoritative list (with diffs and revert steps) is the table in
[`upstream-wezterm/PATCHES.md`](upstream-wezterm/PATCHES.md) — patches **0001
through 0198** at the time of writing. This catalog groups those patches by
feature; the table is the source of truth for exactly what changed in each file.
