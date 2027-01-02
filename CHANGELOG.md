# Changelog

All notable changes to Beth Studio are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Phone app, AI conversation: internet, agent bridge and your MCP servers.** Claude and ChatGPT search and read the web and use the MCP servers already set up on the PC, with nothing to turn on; Claude Studio providers read web pages and use the same servers, without web search. Read-only tools and what your rules on the PC allow run right away; the rest asks in the chat: **Permitir**, **Negar** or **Permitir nesta conversa**, which covers that one tool until the conversation closes. Terminal and file tools stay off. Needs a new Studio; the permission card needs a new app build.
- **Phone app, AI conversation: use the accounts already signed in on the PC.** Claude through Claude Code, ChatGPT through Codex, and the providers saved in Claude Studio, with their models, with nothing to set up. The official program runs hidden and without access to your files or terminals, and the Studio never reads its login. It uses your plan's quota, not the limit in dollars; when the quota ends, the app says when it returns. It works in the app already installed. Searching long model lists needs a new app build.
- **Phone app, native chat (test): Claude's suggestion above the field.** The next message Claude Code suggests, or the text already typed in its box on the PC, now shows above the message field, as on the phone page: **Enviar** sends it, **Editar** brings it into the field, and nothing goes by itself. Needs a new app build.
- **Phone app: Chat | Terminal switch.** At the top of every terminal, one tap, remembered per terminal. The unsent text goes with you. Needs a new app build; keeping the text and the loaded terminal between sides also needs a new Studio.
- **Phone app, native chat (test): paste, copy and listen.** A Paste button for text and images (on the iPhone, the system button, with no permission alert), Copy on every message and code block, and Listen on each agent reply with pause, speed and stop, in the voice chosen in **Configurações > Ouvir respostas**. Needs a new app build, not a new Studio.
- **SSH servers saved on the PC, ready for the phone app.** Connected phones can receive the name, address, port, user, group, color and known fingerprint of each server. Passwords, keys and key paths never leave the PC. On by default, with a switch in **Configurações > Celular > Servidores SSH no app**. The app's SSH client is not out yet, so for now only its test build shows the list.

### Fixed

- **Phone app, native chat: blank screen on replies with a table or code block.** On the iPhone, such a reply got a bubble as tall as the whole conversation: the screen showed an empty bubble, and the newest messages could not be reached by scrolling. Replies made only of a list no longer shrink to the width of the bullet. Needs a new app build, not a new Studio.
- **Phone app: the chat no longer leaves you stuck.** When the conversation does not open, the screen says what happened and offers **Abrir o terminal** and **Tentar de novo**, instead of loading forever. After going to the terminal you can come back to the chat.

### Changed

- **Phone app: nothing to activate.** The AI conversation and the native chat are ready as soon as the phone is connected. The PC can still turn the AI conversation off. The notice about the AI company is one sentence, shown once.

## [0.9.1] - 2027-01-01

Same program as 0.9.0, with the phone app's code and the right license text in the packages.

### Changed

- **MIT license** for the PC program, the phone web page and the iOS and Android app (`bethstudio-mobile/`). The packages carry its text, and it also covers 0.9.0.
- **Phone app: build your own.** The ready-made app in the store is paid; an app you build yourself can turn the subscription off with `EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD=1` (`bethstudio-mobile/README.md`).

## [0.9.0] - 2027-01-01

Downloads and updates now come from [bethstudio.dev](https://bethstudio.dev/), and the program stays free. The agent chat does more without opening the terminal, the task manager shows which WSL2 processes weigh on the PC, and the phone page has a panel of everything that is running.

**Coming from 0.8.0 or earlier?** Install it with `BethStudio-Setup.exe`, from the site or from **Configurações > Sobre > Verificar atualização > Baixar o instalador**. **Instalar só a interface** (interface only) does not work this time. The host changed: if you answer **Não** in the installer, your terminals keep running with the previous host, and everything except the two host changes below (SSH domains and plugins of a `wezterm.lua`) already works.

### Added

- **Agent chat: Permitir and Negar.** When Claude Code asks for permission, the chat shows what will be allowed and answers with one click, on the PC and on the phone. Only for requests it recognizes for sure; Codex and OpenCode still need the terminal.
- **Agent chat: messages show right away**, with their state (sending, sent, queued, not sent), and switching tabs brings the conversation back at once.
- **Agent chat: type `/` to choose a Claude Code command**, and **Compactar** appears when the conversation passes half of the context.
- **Agent chat: dictate in the message field**, and finish and send with one click. If the transcription fails, nothing is sent.
- **Agent chat: Claude's suggestion in the message field**, in gray; **Tab** accepts it. Nothing is sent until you press Enter.
- **Agent chat: click a file or folder path to open it, or copy it** (PC). PDF, image, audio and video files have an **Abrir** button. Programs are never run.
- **Task manager: the WSL2 processes that use the most CPU and RAM now**, with their folder and terminal. Values that look like passwords or keys are hidden.
- **Phone: Painel**, with agents, groups, AI accounts and the PC on one read-only screen.
- **AI conversation in the phone app: the PC's part.** Off by default. It uses your own API key (OpenAI, Anthropic, DeepInfra, Groq, Mistral or MiniMax), which never leaves the PC, and stops at the monthly limit you set. It needs a version of the app that is not out yet, and so far only DeepInfra and Groq were tested with real keys.
- **Router statistics: who is serving now**, with the requests in progress and the latest provider switches.
- **OpenCheap: spending, tokens and balance inside the Studio**, with an optional read-only key. Experimental: not yet tested with a real key.
- **Jatevo** and **Coral Bricks** in the list of providers of the Claude Studio. Experimental: not yet tested with a real key.

### Changed

- **Verificar atualização now looks at bethstudio.dev** instead of GitHub, and checks each file against two checksums. The site keeps only the latest version.
- **Kokoro voice: download it again** in **Configurações > Ouvir respostas > Kokoro** (375 MB). Each passage takes about 2 seconds more to start, and no memory stays in use between readings. The text still never leaves the PC.
- **SSH domains of a `wezterm.lua` always use libssh2.** `ssh_backend = "LibSsh"` is accepted and uses libssh2 too; `ForwardAgent`, `IdentityAgent` and `HostKeyAlgorithms` no longer have any effect there. The Studio's own SSH and SFTP did not change.
- **Plugins of a `wezterm.lua` need `git` installed on the PC.** A plugin already downloaded still loads without it.
- **Estatísticas do Router** opens on its own page.
- The buttons that finish a recording and transcribe it have a check mark instead of a square, which looked like the button that stops the agent.
- The phone server for Linux is now a `.tar.gz` with the program and its licenses.

### Fixed

- A message that started with a pasted image was run as a shell command by Claude Code and Codex.
- The cards in **O que abrir nesta aba** (empty tab) had no text in the default style.
- **Phone:** opening the page, or coming back to it, stopped the music or video of other apps on the iPhone.
- **Phone:** **Colar** did not paste a copied image on the iPhone. When nothing can be pasted, the page now says why.
- **iPhone app:** the list of terminals could stay on "Sem conexão com o PC" while the grid worked.

## [0.8.0] - 2026-12-30

The Claude Studio gets easier to set up and to choose models in: you connect a provider with just its key and tick models by name, each with a queue of providers. The agent chat gains a fourth style, and the group map can add and open agents.

**Coming from 0.7.0?** The host did not change in this version, so there is no need to restart it: your terminals can keep running. Install it with `BethStudio-Setup.exe` or the zip. **Instalar só a interface** (interface only) does not work from 0.7.0, because the new interface needs the new Studio program. **Coming from 0.6.0 or 0.6.1?** The host did not change either. **Coming from 0.4.1 or earlier?** The host changed in 0.5.0; see the note under 0.6.1.

### New since 0.7.0

- **Models by name, with a queue of providers** (Claude Studio with the Router): tick a model once and every provider that publishes that name can serve it.
- **Connect with just the key**: the Studio reads the provider's model list and opens it for you.
- **NanoGPT** and, experimentally, **SubQ** in the list of providers, and **providers with OpenAI's API** (experimental).
- **Claude Studio providers in the Contas de IA card**.
- **Group map**: add agents and open a new one without leaving it.
- **Limpo chat style** (optional; the default does not change).
- Fixed: a `claude -p` run inside an agent's terminal no longer takes the place of its conversation.

### Added

- **Claude Studio, models by name** (with the Beth Studio Router on). **Modelos** lists everything your providers publish, one line per name: the same name in several providers is one model, a different name is another model. Search, filter by provider or **Sem censura**, and tick what `/model` should show. Each model shows its queue of providers (1º, 2º, 3º) with the state of each; arrows change the order and a click puts a provider first. A provider that publishes the same name later enters at the end of the queue; one you took out does not come back by itself.
- **Claude Studio: connect with the key.** Paste the key and click **Conectar**. With the Router on, the provider's model list opens for you to tick.
- **NanoGPT** in the list of providers, with balance and the context size of each model. Experimental: not yet tested with a real key.
- **SubQ** in the list of providers, with a context of 4 million tokens. Experimental: tested with a fake server and the real Claude Code, not yet with a real key. It needs the Router, Claude Code's web search does not work with it and there is no balance on its card.
- **Providers with OpenAI's API** (Responses or Chat Completions): **Outro endereço > Formato da API**. Experimental: tested with fake servers and the real Claude Code, not yet with a real key. It needs the Router, which translates requests and answers, and Claude Code's web search does not work with these providers. The default is still Claude's format.
- OpenCode Go and Zen: the context size and type of each model, from their public list.
- **Contas de IA** card: a **Claude Studio** group with each registered provider, its balance, the state of its key, who is answering and who is resting, and until when.
- **Group map**: **Adicionar agentes** opens the same search list as the group card, and the agents enter in a free place without moving the cards you arranged.
- **Abrir um agente novo** (in that list, on the map and on the group card): choose Windows or a WSL distro, the folder, an optional name and which Claude, and a terminal opens with Claude already in the group. If Claude does not start, the place is undone and a notice says why. The WSL path has not been tested on a real distro.
- **Agent chat: Limpo style** (Configurações > Chat do agente > Estilo do chat; optional, PC only). A quiet page with a header showing the conversation and its state, one line per agent action and a card when the agent waits for you in the terminal. The default is still **Balões**.

### Changed

- Claude Studio: the **Troca automática** tab is now **Avisos e proteções**, and the rule for a provider without credit is at the top of **Modelos**. The **Modelos** tab replaces the table of models and providers.

### Fixed

- A `claude -p` run inside an agent's terminal no longer takes the place of its conversation, in the graphical chat and when resuming. **WSL:** if you had turned on session resume or the bridge's automatic listening there, turn it on again in each distribution so the new hook command is written.
- Claude Studio: the OpenCheap balance is read from the right address.
- Claude Studio: after a provider's address changes to another server, the model list of the old one is no longer kept.
- A name with curly quotes no longer breaks the command that opens an agent in PowerShell.

## [0.7.0] - 2026-12-29

Agents that work together get a group and a map, the chat now reads Codex and OpenCode, and the Claude Studio gains the Beth Studio Router.

**Coming from 0.6.0 or 0.6.1?** The host did not change in this version, so there is no need to restart it: your terminals can keep running. Install it with `BethStudio-Setup.exe` or the zip, not with **Instalar só a interface** (interface only), because most of what is new is in the Studio program. **Coming from 0.4.1 or earlier?** The host changed in 0.5.0; see the note under 0.6.1.

### New since 0.6.1

- **Agent groups and group map**: name the agents that work together, reopen them with one click after a restart, and see them on one screen.
- **Chat for Codex and OpenCode**, on the PC and on the phone.
- **Beth Studio Router** (optional): the models of all your providers in `/model`, automatic switching and statistics.
- **Compact at a chosen size** in the Claude Studio.
- **Settings in a separate window** (Windows only).
- Fixed: Claude Studio conversations refused by Compute Cheap.

### Added

- **Agent groups** (Tools > Grupos de agentes; Claude Code only, on the PC, Windows and WSL). Give a name to the agents that work together and, after a restart, reopen the closed ones with one click on **Abrir grupo**: each in its own folder and in the same conversation, a few at a time. Agents in a group wait for that click even with **Retomar sessões** on automatic: their terminals come back in place, without the conversation, and **Abrir grupo** uses them. What you ask for yourself (**Retomar** in the band, `bethstudio-tool restaurar`, waking a hibernated agent, the coordinated pause) still works for everyone. The same conversation is never opened twice, even together with the terminal restore. If a conversation cannot be resumed, the reason is shown and no new one takes its place.
- **Group map** (Tools > Grupos de agentes > **Abrir mapa**). A full-window picture of a group: what each agent is doing, its requests and tokens today, who coordinates whom, and how many bridge messages the agents exchanged in the last 7 days, with unanswered questions in red. Click an agent for details and to go to its terminal, or a line to read the messages. Numbers come from the conversations recorded on this PC, count each answer once and are read only while the map is open.
- **Keep the bridge inside a group** (Tools > Grupos de agentes > Editar > **Ponte só dentro deste grupo**; off by default). Agents of that group exchange bridge messages only among themselves; you can let chosen outside agents in. Blocked senders are told at once, and messages that were already waiting are held, not lost: they are delivered if you turn the option off, or expire at the usual deadline. While a group is closed, `ponte enviar` typed by hand in a terminal cannot send; the agents can. When an agent of that group opens another Claude Code through the bridge, the new one joins the same group, coordinated by the one that opened it; until its session is registered it stays isolated from everyone on the bridge.
- Agent groups: a new Claude with the same name as an agent that left takes its place in the group. Repeated names or a pending resume change nothing. With the bridge closed to the group, a new conversation is checked before each message.
- Agent group map: the selected agent shows "Abrir conversa" and "Terminal"; double click opens the terminal.
- "Todos os terminais": filter by agent group, open its map and resume its closed agents.
- **Agent chat for Codex and OpenCode**, on the PC and on the phone, on Windows and WSL. It opens as chat for those who already use Chat as the default view. The Studio shows a conversation only when it is sure which one belongs to the terminal (for example, not inside tmux, or with two OpenCode conversations of the same title in one folder); otherwise it says so and leaves the terminal on screen. Their files are only read. Claude's questions panel stays Claude only.
- **Beth Studio Router** for the Claude Studio (Configurações > IA e voz > Claude Studio; off by default; on Windows, with WSL; also offered on Mac and Linux, where it has not been tested yet). `/model` lists the models of all your API providers, and choosing who serves a model applies to the next request of every open session. Shows requests, failures and speed per provider. Turning it off returns to the direct mode.
- Beth Studio Router: automatic switching to the next provider of the model's list when one runs out of credit, hits a limit or fails, with a notice. Options to ask, stop, only retry or use another model, for all models or for one.
- Beth Studio Router: the **Estatísticas** tab compares the providers of each model (time to first answer, tokens per second, failures) today, in 7 or 30 days, and says who did better when there is enough data. Filter by Windows or WSL, see the evolution and the automatic switches, and change the provider there. Also in **Ferramentas > Estatísticas do Router**.
- Beth Studio Router: when an agent repeats the same call with the same result, it warns at the 8th time and pauses the agent at the 15th, before spending more credit. A message from you makes it continue. Options: warn and pause, only warn, off.
- Settings can open in a separate window (Windows; button or double click on the title bar). The choice is remembered; **Voltar para dentro do Studio** returns to the box.
- Claude Studio: field **Compactar ao chegar em (tokens)** in each provider, next to **Contexto do modelo** (and in each Router model). Claude Code then summarizes the conversation by itself a little before that size. Empty keeps Claude's default; minimum 100,000, maximum the model context. Compute Cheap comes with 800,000, also in a registration that already existed, once: your own change stays. Claude Code reads it when it starts, so reopen the sessions that were already open. What you choose with `/autocompact` still wins.
- Beth Studio Router: when a conversation clearly no longer fits the provider, the request is not sent; the Router answers at once and Claude Code summarizes the conversation and goes on by itself. In doubt, the request goes through. It never switches provider because of this. **Troca automática > Conversa grande demais**: **Compactar sem enviar** (default) or **Desligado**.
- Claude Studio: "Abrir site" opens the provider's account page.

### Changed

- The Claude Studio page is organised in tabs: **Modelos**, **Troca automática**, **Provedores**, **Sessões** and **Estatísticas** (**Modelos** and **Troca automática** only with the Router on).

### Fixed

- Claude Studio: models served by **Compute Cheap** think again. That server ignores the way Claude Code asks for reasoning, and agents answered without it. The Router and the direct profile now ask in the form it accepts. If the server refuses that form for a conversation, the Router tries once more without the old reasoning blocks (or with a smaller limit, when the reason is size), remembers what worked for that conversation, and writes the cleaned reason to `router.log`.
- **Claude Studio with Compute Cheap**: a conversation that had used Claude Code's tool search failed after switching to this provider ("unsupported content block type tool_reference"). Switching to it now turns tool search off in that profile (`ENABLE_TOOL_SEARCH=false`), and switching away puts Claude's default back. A conversation with images was also refused; they are now ignored there, because the model only reads text. If the profile is already on Compute Cheap, click **Aplicar** on its card.
- Agent bridge: the `ponte` command run by Claude Code (Windows and WSL) is recognized as that conversation, so it also works inside a group with the bridge closed. When it is not recognized, it says so instead of showing an empty inbox.
- The Settings window no longer flashes when it opens: it starts with the saved theme.

## [0.6.1] - 2026-12-29

Same features as 0.6.0, released hours earlier without the Mac file and without its notes. The full list is under 0.6.0 and 0.5.0 in the [changelog](https://github.com/rodrigo-mcu/beth-studio/blob/main/CHANGELOG.md).

**Coming from 0.4.1?** Version 0.5.0 was not offered as a download, so this one also brings its new host. Running terminals keep the old host until it restarts: leave each Claude with `/exit` so **Retomar** can bring the sessions back, then use the tray's **Encerrar tudo** and open Beth Studio again.

### New since 0.5.0

- **Claude Studio**: change the API provider of a separate Claude Code with the session open, with usage and balance per provider. Your usual Claude is never touched.
- **Buscar nas sessões**: search a text across the Claude Code sessions of your terminals.
- **Mensagens da ponte**: see, search, erase and pause the messages between agents.
- **Responder**: answer an agent message item by item, on the PC and on the phone.
- **Kokoro**: a free reading voice that runs on your PC, and a button to hear the last answer.
- **Continuar agentes parados pelo limite**, and the state of each message sent from the phone.
- Fixed: terminals that froze for 15 seconds, a few times a day.

### Fixed

- The macOS `.dmg` was missing from 0.6.0 because the Mac build failed.
- Release notes came out empty since 0.4.0.

## [0.6.0] - 2026-12-29

**Version 0.5.0 was not offered as a download, so if you come from 0.4.1 this release also brings everything listed under 0.5.0**, including its new host (patches 0206–0221). Running terminals keep the old host until it restarts: leave each Claude with `/exit` so **Retomar** can bring the sessions back, then use the tray's **Encerrar tudo** and open Beth Studio again.

If you already run the 0.5.0 host, it does not have to restart.

### Added

- **Claude Studio** (**Configurações → IA e voz → Claude Studio**, PC only): register API providers (Silk, Malibu, OpenCheap, Compute Cheap, OpenCode Go and Zen, DeepSeek, OpenRouter, Z.ai, Kimi or another address) and change the one used by a Claude Code with its own folder, with the session open: the next question already goes to the new provider, with the history. Each switch is tested first; if the test fails, nothing changes, and **Voltar ao anterior** undoes the last one. Your usual Claude (`~/.claude`) is never touched.
  - One card per provider with the key state, model, context, balance (when the provider publishes one), last test, and what was used: requests and tokens of the last 30 days, requests in the last hour and minute, and the busiest hour and minute. It is counted from the conversations saved on this computer.
  - **Permissões** (ask, accept edits, automatic or bypass) and **Claude sem mouse**, separately for Windows and WSL. Nothing changes until you choose, and it applies to sessions opened from then on.
  - The `claude-studio` command opens it from any terminal, after **Instalar comando**.
- **Mensagens da ponte**, in the **Ferramentas** menu: search and read what the agents sent each other, see what was never delivered, erase messages (selected, of one agent, undelivered, or old ones, with the count before), pause one agent or the whole bridge, and **Interromper**. Warns when two agents have the same name and can move the stored messages to the one that is on. Keeps a history of up to 7 days on this PC, which you can clear or turn off.
- **Responder**, a button in each message of the agent chat, on the PC (three styles) and on the phone: it copies the message, or the part you selected, into a window (movable on the PC, full screen on the phone) where you answer below each item or only at the end, by typing or dictating. The agent receives only the items you answered, each with its answer; in the conversation the quote appears small above your answer. Closing keeps what you wrote.
- **Buscar nas sessões** (**Ferramentas → Buscar nas sessões**, Claude Code only, PC only): search a text across the Claude Code sessions of your terminals, on Windows and in WSL, and see in which one it appears, with the snippets and **Ir para o terminal**. You choose whether to look in the conversation, memory, instructions (CLAUDE.md, AGENTS.md) and saved state, and whether to include sessions already ended. Each result shows if the session is active, hibernated, stopped or ended. A stopped or ended one can be erased (Windows): it goes to a trash folder first, with **Desfazer**. What you search is never written to a log, and the screen says when a result is partial.
- **Move the Configurações window**: drag it by the title bar. The dark background goes away and the terminal and the agent chat behind it work again, so you see each change as you make it. Double-click the title bar to put it back in the center.
- **Kokoro**, a free reading voice that runs on your computer, in **Configurações → Ouvir respostas** (Windows): three Brazilian voices (Dora, Alex and Santa), no account and no cost, and the text never leaves the PC. It is downloaded only when you click **Baixar** (358 MB). Phones use it too.
- **Ouvir a última resposta do agente** on the PC: a speaker button in the terminal bar, and in each answer of the agent chat, reads Claude's last answer aloud, then the question on screen. **Pausar**, speed and **Parar** stay visible while it reads, even in another tab. It uses the voice chosen in **Configurações → Ouvir respostas**.
- **Margem**, a third style for the agent chat (**Configurações → Chat do agente → Estilo do chat**, off by default): the column holds only what you asked and the answer; time, work, errors and internal notices go to a narrow margin on the left.
- **Zoom in the phone's file viewer**: pinch, or use **−** and **+** in the header (tap the percentage to go back to 100%). Text and Markdown change the letter size (80% to 300%) and wrap to the screen, and the size is remembered on that phone. Images zoom up to 800%, with a double tap to zoom in or fit again, and PDF pages up to 500%, redrawn sharp.
- **Continuar agentes parados pelo limite**: after you solve a usage limit in one terminal, continue the other Claude terminals that stopped on it. A list shows who will continue and who stays out, with the reason. In each one the Studio closes the limit menu by choosing **Stop and wait for limit to reset**, sends `continue` and checks that it went. Opens from the new **Ferramentas** menu, **Todos os terminais** and the tray.
- **Ferramentas** menu in the sidebar, next to **Configurações**.
- **Fechar sozinho o menu de limite** (off by default): the Studio closes Claude's limit menu with the same option, without sending anything.
- **Ao trocar de conta, continuar e não perguntar mais** (off by default): answers Claude's new screen that asks whether a conversation continues on the account now in use. It does not answer when that account is an API key.
- **State of each message sent from the phone**: **Enviando…**, **Na fila**, **Entregue ao PC** or **Não enviada** (with **Tentar de novo** and **Editar**), below the message until it appears in the conversation. The PC confirms each one and never types the same message twice.

### Changed

- **Configurações → Voz e IA** is now two pages: **Ouvir respostas** (which voice reads the answers: the computer's, Kokoro, or a paid service) and **Ditado** (microphone, who transcribes and **Testar tudo**, with the rest under **Avançado**). Nothing you had set changes. A new voice only takes over when it is ready: until Kokoro is downloaded, or a paid service has its key and voice, the current one keeps reading.

### Fixed

- **`<pasted_content>` marks in your own messages in the agent chat**: Claude Code wraps pasted text in these marks, and the chat sends messages of several lines as pasted text. The chat, on the PC and on the phone, now shows only what you wrote, in old conversations too.
- **Old bridge messages looked new**: an agent that came back read messages from hours or days before with only the time on them, and acted on requests already settled. They now show the date and age and, after 6 hours, ask to check with you first. Sessions already open need to reconnect the bridge for all of it.
- **Agent bridge token too broad**: the token the agents use for the bridge also opened the rest of the Studio's local API. It now opens only the bridge calls an agent needs.
- **Dictated text went to the terminal with the chat open**: **Falar**, from any microphone button, now puts the text where you are looking: in the chat field when the terminal shows the chat, in the terminal when it shows only the terminal, and where the focus last was in **Os dois**. It is decided when the text is ready, so switching views while it transcribes works, and the window title says where the text will go. If the chat is closed at that moment, the text waits in its field.
- **No agent chat for Claude Code opened with another profile** (`CLAUDE_CONFIG_DIR`, such as `claude-silk` or `~/.claude-max3`), on Windows and in WSL: the Studio only looked for the conversation in `~/.claude`. The chat, the read-aloud button, the session name and the session size now work for every profile folder that **Uso e custos** already knows. **Retomar**, **Reiniciar sessão** and waking a hibernated terminal reopen the conversation in the same profile, and only that command uses it. Models that are not Claude show the tokens used, without a guessed percentage.
- **Chat stuck on the old conversation after `/clear` in WSL**: when WSL stopped opening Windows programs, the hook that tells the Studio about a new session failed, and the chat, the read-aloud button and **Retomar** stayed on the previous conversation. The Studio now also reads the current session from Claude itself, within about 15 seconds, and corrects terminals that were already behind. It also warns once when WSL stops opening Windows programs.
- **Image paths in the agent chat did not open** on the PC: a path such as `C:\captures\1.png` in the agent's answer now opens in the image viewer with a click or **Enter**, in the three chat styles, for Windows and WSL terminals. Nothing is read before the click, and network paths never open. The viewer's title bar now shows only the file name, not the whole Windows path.
- **Terminals frozen for 15 seconds, a few times a day**: the program that brings the screens to the Studio could miss the notice that the host had answered, and only recovered when it was restarted (patch 0222). Needs the new `bethstudio.exe`; the host does not have to restart.
- **Messages missing from the chat**: a message sent while Claude was busy, and read by it in the middle of the turn, never appeared in the chat, on the phone or on the PC.
- **Phone messages lost without notice**: the phone said "Enviado." even when the connection had already dropped, and a failed Enter was ignored.
- **Ao retomar, aceitar copiar a conversa para a conta logada** did not know the account screen of Claude Code 2.1.358, and the resume stayed waiting. It now chooses the plain **Continue**; when only "don't ask again" is offered, it leaves the choice to you and warns.

## [0.5.0] - 2026-12-27

This release changes the host (patches 0206–0221). Running terminals keep the old host until it restarts: the new one is applied the next time the host starts (tray **Encerrar tudo**, then open Beth Studio again). Before that, leave each Claude with `/exit` so **Retomar** can bring the sessions back, or use **Reiniciar o host com pausa combinada…** (tray → **Avançado**), new in this release.

Almost everything new that touches the agents is optional and off by default. Items below say so.

### Added

**AI accounts and usage**
- **Provedores de IA** opens with **Assinaturas e consumo**: one card per account of Claude, Codex and OpenCode Go with the percentage used and when each window renews. Cursor, Grok and Gemini appear with their account and the reason there is no usage to show. **Mostrar na lateral** puts the same numbers in the sidebar (off by default).
- **OpenCode Go**: 5-hour, weekly and monthly usage. Paste the key and press **Conectar**; the Studio checks it, keeps it encrypted on this computer and uses it only to read the usage. Without a pasted key it uses the one OpenCode already saved.
- Several Claude accounts signed in to the Studio, each with its own usage, and optionally a new terminal that opens Claude with a chosen account (Windows, off by default).
- **Medidor de limites** (off by default): the 5-hour and weekly windows of Claude and Codex in the sidebar, with warnings at 80% and 95%.

**Working with agents**
- **Chat do agente** (off by default): the Claude Code conversation as messages, over the terminal or beside it, with search, attachments, microphone, export to Markdown, and two styles, **Balões** and **Fluido**.
- **Perguntas do Claude em painel** (off by default): the questions in the last answer become a list you answer in one go.
- **Caixa de não lidos**, a notice when an agent stops on a usage limit, and **Continuar quando o limite renova** (all off by default).
- **Hibernar agentes parados** (off by default, Claude Code on Windows): an idle Claude exits to free memory and comes back in the same conversation when its terminal is opened or a message arrives.
- **Fila de mensagens** and **Automações agendadas** (off by default).
- **Papéis de agentes** with a progress note, **Tarefas isoladas** in a git worktree with commit, push and pull request in one window, and comments on diff lines sent to the agent in one prompt (all off by default).
- **Estado do agente pelo gancho** (off by default): Claude and Codex report whether they are working, waiting or done.
- **Servidores MCP para todos os agentes**: one list, written to Claude, Codex, Grok, Cursor, Muse Code and OpenCode only when you press **Aplicar nos agentes**.
- **Nova sessão com handoff** and **Reiniciar sessão** for a Claude that got heavy or whose conversation grew too large.
- Session names: the tab can take the agent session's name, and the Claude icon on the active tab gives the session the tab's name. The name survives a resume and an account switch.
- **Ao retomar, aceitar copiar a conversa para a conta logada** (off by default), for when you resume after switching Claude accounts.

**Agent bridge**
- Codex, Grok, Cursor, Muse Code and OpenCode join Claude on the bridge. Messages to an agent that is away are kept for up to 7 days, and the sender sees when each one was delivered, read or answered.
- A native Linux program for the agents inside WSL, a diagnosis of who is connected and why someone is not, and **Registrar tudo**.
- **Abrir e comandar agentes** and **Pedir revisão** to another agent (off by default).
- When a Claude sits idle with an unread message, the Studio types a short reminder in its terminal, only with the input box empty. On together with the bridge; it can be turned off in general or per agent.
- **Ponte entre PCs** (off by default): agents on two computers of the same local network talk to each other. Pairing is by code on both sides, the connection is encrypted, and no terminal is shared until you release it.

**Terminals and files**
- **Início** tab (Ctrl+Shift+H): the PC, WSL, terminals and agents, recent warnings and AI usage in one place.
- Start page that brings back earlier tabs and loose terminals without touching the open ones.
- PowerShell or cmd **as administrator** in one tab, with one UAC prompt; the Studio stays unelevated.
- CPU and memory of each terminal in its header, **Limpar histórico**, and the **Em aba** / **Na tela** badges in Todos os terminais.
- Inline images from programs that use the Kitty or iTerm2 protocol.
- Links: Windows folders with backslashes, network folders and names with accents; a relative path from another repository now opens the right file.
- An open file shows its full path and an **Abrir no programa padrão** button. Files can open in a floating window, a separate window (Windows) or the side panel. Notes, `.md` and `.txt` have line numbers.
- Git status colors in the file tree and a worktrees panel.
- Studio theme separate from the terminals' theme, and **Estilo da interface**: Beth Studio (default) or Mac.

**Keeping the PC up**
- Warnings for high CPU, memory almost full, a process that keeps growing, too many processes, too many copies of one program and orphaned processes, each naming the terminal or agent it came from.
- Emergency brake: with memory at 95%, or a program multiplying without stopping, the Studio ends the culprit if it came from a terminal or an agent, and logs it. Leftovers of an agent that already exited are ended after 15 minutes (on by default, with a switch).
- **Terminais parados**: a list to hibernate or close what was left idle.
- **Limitar RAM dos terminais**, next to the CPU limit.
- **Configurações → Antivírus**: Defender exclusions for the Studio, projects and build caches, with one UAC prompt.
- **Configurações → WSL2**: state of each distro, start, stop, restart and signs of trouble. WSL memory can be changed in Configurações → Terminais.
- `bethstudio-tool.exe restaurar` reopens terminals, tabs and names from the command line, and `bethstudio-tool.exe --diagnostico` summarizes the logs.

**Phone**
- Phone access through Cloudflare, with no server of your own, and sign-in with a QR code. The Celular page starts with the code and the connected devices.
- Authenticator code when signing in with the password.
- Agent chat (off by default) with text up to 250%, and the files the agent mentioned as cards to view or save.
- Claude's menus and questions as large buttons, a **/** button with the commands, and Claude's suggestion above the message field.
- Full-screen recording with the text to review before sending.
- **Ouvir**: reads the agent's answer aloud with the device's own voice or, if you choose, ElevenLabs, Fish Audio or Mistral. With a service, the text read is sent to it. The same choice works on the PC.

**Other systems**
- macOS (Apple Silicon): native window, persistent host, Apple Container shells and the agent bridge. The `.dmg` attached by the release build is unsigned.
- Linux in server mode, without a window: built on the machine with `install-bethstudio-linux.sh` and opened in a browser through an SSH tunnel. See `docs/LINUX.md`.

### Changed
- The selected tab is highlighted by default. The earlier look is in Configurações → Aparência → **Aba selecionada → Discreta**.
- **Contas de IA** is no longer a separate page: it is part of **Provedores de IA**. **Ponte de agentes**, **Ponte entre PCs** and **Chat do agente** have pages of their own.
- On the phone, the microphone opens the full-screen recorder.
- Tray: **Sair da bandeja** moved to **Avançado**, away from **Reiniciar Beth Studio**.
- The CPU and RAM limit no longer includes the host, so typing does not stall when the terminals reach the ceiling.

### Fixed

**Freezes and typing**
- A large paste into a program that does not read, a flood of output or a slow process query no longer stops every terminal (patches 0215, 0216, 0217 and 0219).
- The bridge and the host could wait for each other for minutes, with the screen frozen (patch 0221).
- Typing is faster with many agents open: the terminal you type in is read and drawn first (patches 0208 and 0220).
- The layout was saved several times a second with nothing changed, which kept a CPU core busy.
- Reused process ids could overflow the host's stack and end it (patch 0211).
- The host and the Studio now record why they stopped and what held them (`host-life.log`, `freeze.log`, `events.log`), without terminal content or command lines.

**Restore and WSL**
- The terminal list and the settings survive a power cut or a PC freeze.
- A restore that is interrupted continues. WSL terminals wait for WSL to start after the PC boots, and run the distro's init command first.
- When WSL falls or hangs, the Studio keeps the list of its terminals and offers to reopen them, on the PC and on the phone.
- Resuming sessions continues after a Studio restart, finds WSL sessions, and leaves out very large or empty conversations.
- A terminal opened from inside Claude Code no longer inherits that session's variables, which kept its conversation from being saved (patch 0218).

**Other**
- Image preview works again.
- Page preferences no longer vanish when the Studio restarts.
- Old program copies no longer pile up in the install folder. An update with the Studio open renames the program in use to `<name>.<n>.running`; the setup and the Studio delete the copies no longer in use (patch 0209).
- Phone: reconnects at once when it comes back from the background, and opens the last screen right away.

## [0.4.1] - 2026-11-24

Studio update only (the host is unchanged; no need to restart it).

### Fixed
- **Processos dos agentes**: **Encerrar** now ends the whole tree of the agent's command. In a pipeline such as `bash -c 'find / | head -3'` it used to end only one stage and leave the others (and the waiting shells) alive. The other items of the same tree leave the list at once.

## [0.4.0] - 2026-11-21

This release changes the host (patches 0202–0205). Running terminals keep the old host until it restarts: the new one is applied the next time the host starts (tray **Encerrar tudo**, then open Beth Studio again). Before that, leave each Claude with `/exit` so **Retomar** can bring the sessions back.

### Added
- **Limitar CPU dos terminais**: a ceiling in % of the CPU (5–95%) for the host and everything it started, without ending anything. On Windows it is a job object with a hard cap (processes started later join it); in WSL the ceiling becomes a number of cores (`taskset`). Optional deadline (30 min to 4 h, 2 h by default, or until removed) that puts everything back with a tray notification. From the gauge icon in the tab bar or the tray.
- **Retomar sessões do Claude** after the host restarts (patch 0205 adds `WEZTERM_PANE` to `WSLENV`): a Claude Code hook (SessionStart/SessionEnd, installed from Configurações → **Sessões e processos**, Windows and WSL) records each terminal's session; after the restore the Studio offers to resume each one (or all) with `claude --resume`, or does it on its own.
- **Processos deixados pelos agentes**: dev servers, builds and scripts an agent started that run past a limit (30 min by default) show up under a bell in the tab bar and in a tray notification, with Encerrar, Ignorar and Lembrar em 1 h (saved across Studio restarts).
- Agent tag on each terminal (Claude, Codex, OpenCode, Cursor, Grok, Gemini) in the grid, the sidebar and the phone; background servers (`codex app-server`, MCP, daemons) do not count.
- Tray: **Reiniciar Beth Studio (terminais continuam)** in place of Reiniciar interface.
- Phone: **+** in the terminal list opens an agent from a shortcut set on the PC (Configurações → Celular), in a fixed folder or a recent one; text size in the terminal list; **Modelo** button that detects the agent and sends its switch-model command; **Colar** button; a pasted image becomes an attachment; long text goes to the PC as a file and only the instruction to read it is sent.
- Patch 0204: clicks, drags and the wheel reach full-screen programs that use the mouse; OSC 52 copy goes to the clipboard.
- Falar: the microphone name in the recording card opens the list to switch it.
- Indicator for the whole-screen zoom: a "Zoom N%" pill when it is not 100% (click to reset) and a "Redefinir para 100%" button in Configurações > Aparência.
- Tab right-click menu: **Reiniciar este terminal…** and **Matar terminal…** for the terminal in focus in that tab, both with confirmation. Reiniciar opens a new shell of the same type in the same folder and place (tab name kept) before ending the old one, and leaves the old one alone if the new shell does not open. Matar ends the terminal, takes it out of the tab and closes the tab if it was the only one.
- **MiniMax** in Provedores de IA: transcription (`asr-1.0`, $0.38/hour) and correction or database assistant (`MiniMax-M3.1-Flash`, `MiniMax-M3`). (Studio update needed.)

### Changed
- Patch 0203: ending a terminal (**Encerrar terminal…**, **Matar**, **Reiniciar**) ends everything it started (agents, MCP servers, `wsl.exe`), not only the shell. The Studio, the host and the bridge are never ended. (Host update needed.)
- With the side panel collapsed, the tool icons (SSH e Serial, files, Falar, Buscar, Tarefas, Banco de dados, Configurações) are a column in the narrow left strip instead of the top-right corner of the tab bar.

### Fixed
- The Studio now applies a staged `bethstudio-host.exe.new` when it starts the host (only the removed native window did it before, so a host update staged while terminals were open never went in). The previous file is kept as `.bak`; a stale `.new` is discarded.
- Configurações: **Ponte de agentes** and **Sessões e processos** show Ligado/Desligado as soon as they open, without pressing Verificar.
- The Studio supervisor no longer scans every process every 2 s, and a hidden Studio stops watching the terminal screens.
- Phone: Enter after a paste waits for the paste to finish (PowerShell and cmd did not send).
- Patch 0202: the host no longer takes a snapshot of every process on the machine once per pane every 2 s. All panes share one snapshot per second; with 30 panes and ~580 processes the host went from ~6 cores to 0.04 while the Studio is open.
- Switching between terminal tabs no longer flickers or leaves the text scaled wrong when the WebGL renderer loads.

## [0.3.1] - 2026-10-26

### Added
- **Falar**: history of the last 20 transcriptions inside the voice window (copy, paste again, remove, clear). Each speech is saved right after transcription, before being pasted into the terminal.
- **Configurações > Terminais > Desempenho**: choose how the terminal is drawn (Automático, Sempre WebGL, Modo compatível) and set up the Windows Defender exclusions for the Studio folders, with a step-by-step guide, a button that opens Windows Security and a button that asks for administrator permission (UAC) to add or remove them. Never available in the remote browser or read-only mode.

### Changed
- The terminal uses the WebGL renderer when the graphics card allows it, with automatic fallback to the DOM renderer (`@xterm/addon-webgl` 0.19.0). Terminals beyond 8 at once use DOM.
- The terminal redraws only the lines that changed instead of the whole screen on every frame.
- With the window hidden in the tray or minimized, the Studio's WebView2 is set to not visible and to low memory use, and back to normal when shown. Turn off with `BETHSTUDIO_WEBVIEW_NO_BG=1`.
- Patch 0201: `bridge-latency.log` records `prog=<program>` instead of the terminal title; old logs with titles are deleted once.

### Fixed
- A hyperlink (OSC 8) still open at the end of the last screen line no longer leaks to the first line of the next frame (the whole line was drawn underlined).

## [0.3.0] - 2026-10-18

### Added
- Phone: **Conectar um celular** (Configurações → Celular → Aparelhos conectados) shows a QR code and a link that sign the phone in without typing the domain or password. The link is single use and valid for 5 minutes; the token travels in the URL fragment and is exchanged by a POST for a normal session cookie. (Studio update needed.)
- Phone: **Aparelhos conectados**. Each phone that enters is a named device (suggested from the browser, editable) with creation date, last use and last IP. Rename, revoke one (its session and open WebSocket drop at once) or revoke all. Sessions expire after 90 days without use (365 at most); the old phone password still works, creates a device too, and changing it does not revoke paired devices. Sessions of the old `phone-sessions.json` are migrated to devices. (Studio update needed.)
- Phone: the offline page and screen show "Visto pela última vez às HH:MM de dd/mm" and retry by themselves. (Studio update needed for the screen; server (`bethstudio-proxy`) update needed for the time.)
- Phone link: `bethstudio-proxy` caps `/api/phone/login` and `/api/phone/pair` at 20 attempts per minute per address. (server (`bethstudio-proxy`) update needed.)
- **Instalar servidor** (Configurações > Celular): a wizard that installs the phone server on a clean, dedicated Debian/Ubuntu VPS, in two independent parts: an optional "Endereço (DNS)" (Cloudflare token + server IP creates the name; skip it if your DNS is elsewhere) and "Servidor (VPS)" (the SSH login, asks you to confirm the server fingerprint, checks the VPS is clean and compatible (and stops without changing anything if not), checks the name points to the VPS and says which record to create if not (the DNS record made in part 1 is DNS only; the orange cloud is not offered), installs `bethstudio-proxy` (embedded in the Studio for linux/amd64 and linux/arm64, SHA-256 checked) as the only program on the server, with automatic HTTPS from the proxy itself (no Caddy, no extra apt repository), enables ufw (SSH, 80, 443) and unattended security upgrades, pairs this Studio by itself and tests end to end, ending with a QR code). Rerunning fixes instead of duplicating; update, state/logs, change phone password and remove are available afterwards. SSH passwords and the Cloudflare token are never written to disk or logs. (Studio update needed; `build.ps1` now cross-compiles the proxy and embeds it.)
- Native phone app (`bethstudio-mobile/`, Expo, Android and iOS): a thin shell that loads the phone web app from your domain in a WebView. It asks for the domain and the phone password once (secure storage, HTTPS only) and logs in by itself. The microphone permission is asked once by the system (`NSMicrophoneUsageDescription` / `RECORD_AUDIO`).
- Native audio recording straight to files on the device, in closed 2-minute pieces, so a suspended or killed app does not lose what was already recorded. Recordings go to a persistent queue and are sent to the PC with the same retry policy as the web app (2, 4, 8, 15, 30 s, 6 attempts); **Tentar de novo**, **Baixar** and **Descartar** stay on screen. The text is put in the open terminal message field.
- Quick reconnection in the native app: coming back to the app or the network coming back retries the queue at once, reloads a page that failed to load and wakes the web app connection watchdog.
- EAS build profiles for internal distribution (`eas.json`) and the publishing guide `bethstudio-mobile/docs/PUBLICACAO.md`. Bundle identifiers are placeholders (`com.exemplo.bethstudio`).

- `bethstudio-proxy` **own HTTPS mode** (`-tls`): serves 443 and 80 by itself with a Let's Encrypt certificate obtained and renewed automatically (`golang.org/x/crypto/acme/autocert`, one domain only, cache in `<data>/certs` with mode 0700, `-acme-email`, `-acme-staging`), redirects HTTP to HTTPS, TLS 1.2+, HSTS (180 days, no subdomains, off in staging) and `nosniff`, HTTP/2 off so WebSocket stays on HTTP/1.1. The client IP is the TCP peer, never `X-Forwarded-For`. With `-service` the unit runs as the `bethstudio` user with `CAP_NET_BIND_SERVICE` only. The `-listen` modes behind your own HTTPS proxy are unchanged. (server (`bethstudio-proxy`) update needed.)

### Changed
- **Instalar servidor** no longer installs Caddy: the owner decided that no extra program may live on the server. The proxy serves HTTPS itself; the wizard now creates the `bethstudio` service user, installs the unit in `-tls` mode, waits for the certificate and tests end to end. Remove also deletes the service user and the certificates. The orange-cloud DNS option was removed (it gets in the way of the certificate challenge). (Studio update and server (`bethstudio-proxy`) update needed.)
- Phone: a wrong, used or expired QR link counts as a failed login for the per-address lock (5 errors, then 1 to 15 minutes). (Studio update needed.)
- `bethstudio-mobile` no longer contains the unused WebSocket client and xterm terminal skeleton (it stays in the repository history up to commit 349c55a). The architecture is in `bethstudio-mobile/docs/ARQUITETURA.md`.

### Known limits
- The native app was not built or run on a device yet. Notifications with the phone locked are not part of this version (they need a push sender on the PC).

## [0.2.5] - 2026-10-17

### Fixed
- Phone: a recorded audio is no longer lost when sending fails. It is kept (in memory and in the browser storage) until the transcription works. If the network or the PC does not answer, the app retries by itself (2, 4, 8, 15, 30 s, up to 6 times) and shows the countdown; afterwards **Tentar de novo**, **Baixar** and **Descartar** stay on screen, also after reloading the page.
- Phone: the connection no longer stays dead after the screen turns off or the network changes. The app probes the PC every 20 s and reconnects at once when the socket does not answer, when the network comes back and when you return to the app.
- Phone: "O PC está desconectado do servidor" appears only after three failed checks in a row (3 s apart), not after a single failed one.
- Phone link: the keepalive of the PC-to-server link is 10 s (was 30 s), so a dead session is noticed and replaced sooner. (Studio update needed; the server program `bethstudio-proxy` needs the new build too.)

## [0.2.4] - 2026-10-16

### Added
- WSL init on restore: when the folder of a WSL terminal does not exist after a restart (the WSL has not mounted its disks), the banner asks whether to run the distro's init command; it runs in a visible WSL terminal and the Studio waits for it before opening that distro's terminals. Terminals whose folder still does not exist wait in the banner (**Continuar tentando**, **Guardar**, **Abrir na pasta padrão**, **Descartar**) instead of opening in the home folder, and their recipe is kept. Configured in **Configurações > Terminais > WSL** (per distro, with **Testar agora**). (Studio update needed.)
- The **Falar** window floats without dimming or blocking the screen and is dragged by its title bar, so it no longer covers the text you are reading. It remembers where you left it.
- Diagnostic log lines `layout: …` record every time a terminal moves from one tab to another (and which action did it), what the interface saved, and what it loaded at startup. They go to `bethstudio-web.log`, and also to `host-life.log` once the Studio is updated.

### Changed
- The silent init command of `wsl-distros.json` no longer runs before every WSL terminal; the file is imported once into Configurações > Terminais > WSL and renamed `wsl-distros.json.migrado`. (Studio update needed.)
- Grid: a terminal that is in no tab now says "Sem aba — clique para abrir" instead of "Não organizado".

### Fixed
- Terminals appeared as PowerShell when they were WSL (and the reverse) in the grid and in the restore recipe: an old `pane-commands.json` from before the rename (domain `bethterm-host`) overrode the real type of terminals that reused those ids. Entries of other domains are now ignored, and the Studio's own record of what it spawned takes priority over that file. (Studio update needed.)
- The restore recipe no longer forgets the work folder of a WSL terminal that opened broken (`wslhost.exe`, folder `/`): it keeps the folder the recipe had until the shell really starts. (Studio update needed.)
- Reloading the interface no longer puts terminal 0 side by side with the terminal in the active tab: a missing or empty `open=` was read as terminal 0 (`Number("")` is 0). Also, `--open <ids>` no longer pulls a terminal out of the tab it was already in, and the parameter is applied once and removed from the address.

## [0.2.3] - 2026-10-15

### Added
- Terminal: a folder path in the output (absolute and without extension, such as `/mnt/data/dir/` or `~/dir`) is now a link that opens the folder in Explorer. In a WSL terminal it opens the WSL folder on Windows. The folder path in the terminal header opens the terminal's current folder the same way. Slash commands, dates and `and/or` are not links.
- Tray icon menu: **Reiniciar interface** reloads the Studio page without touching the host, the terminals or the Studio process.

### Fixed
- Terminal cursor: a theme whose cursor color has little contrast with its background (32 of the 455 bundled themes) is pushed to black or white so the cursor is always visible, and the cursor block over dim text (placeholders) is no longer drawn at half opacity.
- A terminal saved in two tabs (a corrupt layout) used to vanish from one of them silently, which looked like two terminals side by side in the wrong tab. The Studio now keeps it in the tab where it is alone (else the first), saves the fixed layout and shows a notice saying where it stayed.
- Text that reaches a terminal without a key press (Windows voice typing, touch keyboard, emoji picker, some input methods) was silently dropped when the terminal had been idle for 1.5 s. It now counts as user input.

### Changed
- **Todos os terminais**: a terminal alone in a tab (or in a closed tab) is shown with the tab's name, the same one the tab bar shows. Search still matches the terminal's own title.

## [0.2.2] - 2026-10-14

### Added
- **Todos os terminais** and the phone grid: a second chip row filters by terminal type (WSL, PowerShell, cmd, SSH, Serial and the other groups the sidebar already uses, plus Agentes). Chips are only the types present, in the sidebar's group order. State, type and search combine. Each row's counts follow the other filters. An ended terminal has no stored type and only matches Todos. **Limpar filtros** clears state, type and search. The grid filter does not change the sidebar filter.
- Site: a "Se a interface travar, os terminais continuam" section with a before/after proof, a GitHub button and MIT badge in the header, and screenshots of the database panel and SSH.

### Fixed
- Pasting a file or image into a WSL terminal opened by the Studio now converts the path to `/mnt/c/...`. The host lists such a terminal's cwd as a Windows folder, so the check looked only at the cwd and treated the pane as Windows; it now also uses the pane's WSL flag.
- The restore progress could be delivered out of order when several terminals started at once, so the bar could move backwards. Updates are now delivered in order.

### Changed
- The copyright notice carries the author's full name (licenses, third-party notices and the site footer).

## [0.2.1] - 2026-10-14

### Fixed
- The installer, the wiki install page and the phone page use Brazilian Portuguese ("arquivo", "Registro", "Área de Trabalho", "conexão") instead of European Portuguese.
- Clicking a file path in terminal output opens more than preview types: PDF, Office documents, archives and other existing files open in the Windows default program. Text and images still open in the preview panel. Programs and scripts are shown in Explorer instead of being launched.
- With mouse tracking on, Ctrl+click (or Cmd+click) opens the link and the hover hint says so; a plain click still goes to the program. OSC 8 hyperlinks open their real http(s) target in the default browser.

### Added
- Site (`site/`, Portuguese and English) with real screenshots of the Studio on Windows 11, and a `Pages` workflow that publishes it to GitHub Pages.
- Settings → About → **Verificar atualização** checks the latest published GitHub release. You can install only the interface (the Studio and the host keep running) or download the installer for the Studio and the host. Nothing is installed until you choose. Read-only mode and the remote browser only report that a newer version exists. The phone page does not offer this.
- README links to the site (GitHub Pages), in Portuguese and English.

## [0.2.0] - 2026-10-14

### Changed
- Docs: the README and the FAQ say that Linux and macOS ports are planned (no date, no commitment).
- Docs: the whole project is MIT; `LICENSE.md`, `NOTICE.md` and the README say so.
- Docs: the README now opens with the problem it solves (terminals dying when the interface hangs) and highlights the persistent host, interface reload without stopping the hosts, daily use with about 35 terminals (the author's experience, not a benchmark), the built-in task manager, and image and file paste for agents.

### Added
- Database connection form: a **Selecionar** button next to **Banco inicial** connects with the form's data and lists the databases to pick from (PostgreSQL and SQL Server).

### Fixed
- PostgreSQL and SQL Server connections with an **Banco inicial** filled in open only that database (tree and query panel) instead of listing every database the user can reach.

### Added
- Phone web app: grid view of all terminals (screen print, name, folder, type, tab), toggled from the list header. The grid has the desktop's search (name, folder, type, tab, #id, optional screen text) and the Em abas / Sem aba / Encerrados filters.
- **Todos os terminais**: a grid button next to **+** opens a searchable popup with a screen print, name, type, folder and tab of every terminal, including those in closed tabs.
- The Beth Studio screen can be updated on its own (`bethstudio-web/deploy-ui.ps1`, **Configurações > Sobre > Recarregar interface**), without restarting the Studio or the host. A package that needs a newer Studio is ignored.
- `release.ps1`, `RELEASING.md` and a GitHub Actions workflow produce the installer, a portable zip, a UI-only zip and `SHA256SUMS.txt`, with the third-party license texts included.
- `SUPPORT.md` says what is supported.
- Tray **Esconder tudo** hides every visible window. Shells stay in the host (patch 0150).
- Right-click **Cor do ícone** colors that window's taskbar button. The swatch is stored with the window name (patch 0151).
- An agent waiting for you (bell, OSC 9, OSC 777, OSC 99, or a `*_status=waiting` user var) marks the window icon, the tray icon, and that window's tray-menu row (patches 0152–0153).
- Tray **Desenho** picks GPU (OpenGL) or CPU (Mesa). Switching restarts only the GUI (patch 0155). Notes: `docs/changelog/2026-09-23-patches-0149-0156.md`.
- Settings **Usar em todos** sets a default theme for every terminal (`%APPDATA%\bethterm\default-theme.json`). It recolours live panes and stamps new tabs/windows that have no per-pane theme. Splits still inherit (patch 0110). Notes: `docs/changelog/2026-09-10-patches-0105-0110.md`.
- The notification-area menu (icon next to the clock) offers **Novo terminal** as its first entry: it opens a default terminal in a brand-new window, so a new terminal is one click away even with nothing minimized (patch 0111).
- The notification-area menu offers **Sistema** (second entry): it opens a separate **BethTerm — Sistema** window with CPU/RAM/disk usage bars refreshed every second (patch 0112).

### Fixed
- The voice panel no longer closes (and loses what you said) when you click outside it while recording, transcribing, correcting or reviewing; only its buttons and Esc close it.
- The terminal list follows the PowerShell prompt after `cd`. Windows PowerShell leaves the process directory at the folder where it started, so the list kept showing that startup folder (patch 0191). A title that is only the path of `powershell.exe` is no longer shown as the terminal name in Beth Studio.
- Restoring saved window positions on a GUI restart no longer panics the new interface (patch 0149).
- A stuck native menu (Windows error 1446) is cancelled before the next menu opens (patch 0154).
- Opening a window from the tray list, or **Abrir todas**, shows it maximized (patch 0156).
- Closing a pane, tab, or a busy agent CLI no longer freezes the whole window. ConPTY now closes off the UI thread after the pipes drop, skips the hanging `INHERIT_CURSOR` flag, and ships Microsoft's 1.24 host (`conpty.dll` + `OpenConsole.exe`). Session auto-save and disk sampling no longer block the GUI if AppData or a volume stalls (patch 0113).
- Daily use stays fluid: the release launcher no longer enables paint/mouse debug logs, the caret blinks without a GPU fade, and the cursor glide is off unless `BETHTERM_CURSOR_GLIDE=1` (patch 0114).
- Default launch is release `bethterm-gui.exe` with no arguments (`run-bethterm.cmd`). A second click focuses the same GPU process; installer shortcuts and Abrir match (patch 0115).
- Minimized or tray-hidden windows no longer run GPU paint. PTY and session stay alive; restore forces one full redraw (patch 0116).
- **Novo terminal** in the notification-area menu opens a shell picker (cmd, PowerShell, WSL, …) instead of launching the default program immediately (patch 0117).
- Choosing a shell from that tray submenu no longer closes BethTerm. Spawn runs on the GUI thread (patch 0118).
- Tab completion and other PTY floods no longer freeze the window: line caches stay warm, output is painted as frames, not per-chunk full redraws (patch 0119).
- The notification-area menu keeps every open terminal in the list, even when the window is already visible, so a click focuses it (patch 0120).
- Shells and agents live in `bethterm-host.exe`. Closing or updating the GUI no longer kills the PTYs; the next launch attaches to the same panes (patch 0121).
- Tray **Encerrar host** stops the PTY process (after confirm). Theme, font, and header survive reconnect. A live host update stages `bethterm-host.exe.new` (patch 0122).
- Opening a second GUI next to a live host no longer crashes during session restore (patch 0123).
- Tray **Painel** opens a fixed-width list of live terminals by name. Click a row to switch that terminal onto the right. Tray **Janela nova como** picks classic tabs or Painel for new windows (patch 0124).
- Tray left-click always shows the window list; already-open windows are marked with `*` (patch 0125).
- The notification-area icon reappears after Explorer restarts (or if the shell drops it): `TaskbarCreated`, failed `NIM_MODIFY` fallback, and a quiet 15s health check (patch 0126).
- Double-click rename on the pane header uses black text on a white field with a blinking caret, so the typed name stays readable on dark themes.
- Clicking the window X (or Alt+F4) shows the close confirmation immediately instead of waiting three seconds with no dialog.
- “Save as JPEG…” suggests `bethterm-screenshot-YYYYMMDD-HHMMSS.jpg` (not `wezterm-screenshot-<unix>.jpg`) and opens in Pictures. Scrollback Save-As uses the same `bethterm-` prefix and civil timestamp.
- Clicking the window X (or Alt+F4) hides BethTerm to the notification area next to the clock instead of killing the session. Click the icon to restore; right-click picks a hidden window or **Sair** to quit (patches 0105–0107).
- The notification-area icon next to the clock now stays visible as long as BethTerm runs, even with no minimized terminal — its menu is always available (patch 0111).
- A second Desktop/Start Menu shortcut click no longer starts another GPU process or a huge white WGL probe window. It focuses the running GUI. Installer shortcuts omit `--always-new-process` (patches 0108–0109).

### Changed
- Product renamed from WezTerminator to **BethTerm** (named for Elizabeth). Launchers, Settings UI, data directory (`%APPDATA%\bethterm`), and public docs use the new name. The internal crate remains `wtinator`. The previous `%APPDATA%\wezterminator` directory is migrated on first launch. `BETHTERM_ACTIVE=1` enables product mode; `WTINATOR_ACTIVE=1` still works.
- Shipped binaries are `bethterm.exe`, `bethterm-gui.exe`, and `bethterm-host.exe` (Cargo packages still `wezterm` / `wezterm-gui` / `wezterm-mux-server`).
- App menu About reads **BethTerm (based on WezTerm …)**. Quit copy uses BethTerm. `TERM_PROGRAM` stays `WezTerm` so shells still detect the engine.
- Mouse text selection uses the same pixel origin as painting (list-mode strip + per-pane font), so the highlight tracks the click.
- Native Win32 installer/updater `BethTerm-Setup.exe` (no WebView). Each setup embeds the zstd package in the same executable. Suggests the Windows Public folder (detected via `SHGetKnownFolderPath`, not hardcoded), states it writes no registry and uses no hidden folders, can update an existing copy, optional Desktop/Start Menu shortcuts (`pack-bethterm-setup.cmd`).
- App icon is a large **B** over a split-pane window, replacing WezTerm’s `$w`.

### Added (Phase 0 + Phase 1.B/1.D)
- Documentation set: `FEATURES.md`, `CONFIG.md`, `THEMING.md`, `HACKING.md`, `ARCHITECTURE.md`, `IMPLEMENTATION.md`, `ROADMAP.md`, `CONTRIBUTING.md`, `PROJECT_LAYOUT.md`, `SCREENSHOTS.md` (placeholder), `SECURITY.md`, `PRIVACY.md`.
- `IMPLEMENTATION.md` with a phased plan and acceptance criteria.
- `docs/LICENSE-NOTES.md` covering MIT obligations.
- Repository layout documentation in `PROJECT_LAYOUT.md`.
- Cargo workspace at `upstream-wezterm/Cargo.toml` (the upstream is the workspace root) with two new members: `wtinator/` and `wezterminator/`.
- `wtinator` crate: `groups`, `broadcast`, `clipboard`, `config_lua`, `context_menu`, `font_presets`, `shell_menu`, `status_bar`, `picker`, `layout_io`, `vscode_theme`, `vscode_settings`. `context_menu` is fully implemented (native Win32 HMENU builder + dispatch).
- `install()` entry point on `wtinator` that sets `WTINATOR_ACTIVE` env var and runs `config_lua::initialize()`.
- **Patched upstream `wezterm` binary** (patches 0003 and 0004 in `upstream-wezterm/PATCHES.md`) calls `wtinator::install()` before config loads. Verified by `cargo run -p wezterm -- start` opening a wezterm window.
- **Right-click context menu** (Phase 1.B, patch 0009) — a **native Win32 HMENU** built with `CreatePopupMenu` + `AppendMenuW` + `TrackPopupMenuEx`. Three pickers: shell picker (6 shells), split picker (2 directions), and a full menu. Always visible, OS-themed, never occluded.
- **`+` button on the tab bar** (Phase 1.D, patches 0006 + 0009) shows the shell picker on left-click and the full menu on right-click.
- **`│ Split` label on the tab bar** (Phase 1.B, patches 0007 + 0008 + 0009) shows the split picker on left-click.
- Root launchers `run-wezterminator-release.cmd` and `run-wezterminator-debug.cmd`. Both launch this checkout's `wezterm.exe start --always-new-process` and set `WTINATOR_ACTIVE=1` plus debug logging for manual testing.
- `AGENTS.md` with the local agent runbook: use `upstream-wezterm/` as the Rust workspace, build both `wezterm` and `wezterm-gui`, and always launch manual Windows tests with a new process.
- The Windows menu/runbook documentation above was recorded by Codex gpt-5.5.
- CI workflow at `.github/workflows/ci.yml` with Windows / Linux / macOS matrix and `cargo deny` job. **CI must use `nightly-2026-06-05` toolchain.**
- `rustfmt.toml`, `clippy.toml`, `.gitignore`, `.gitmodules` (placeholder).
- Cross-project memory `gterminator-vs-wezterminator.md` documenting the architectural comparison with the sibling Zig project.
- Build-environment memory `phase-0-build-environment.md` documenting the nightly toolchain, Windows PATH (Strawberry perl + nmake), and the dual-binary insight (wezterm.exe + wezterm-gui.exe).
- Local patches tracked in `upstream-wezterm/PATCHES.md` and `upstream-wezterm/patches/`:
  - **0001**: workspace members and dependencies
  - **0002**: chrono `clock` feature (upstream build bug)
  - **0003**: wezterm main calls `wtinator::install()`
  - **0004**: wezterm depends on wtinator
  - **0005**: right-click on terminal pane → Skia overlay context menu (**superseded by 0009**)
  - **0006**: `+` button shows the picker
  - **0007**: LeftStatus/RightStatus opens the split picker
  - **0008**: render `│ Split` label on the tab bar
  - **0009**: **native Win32 HMENU context menu** (the active path)
  - **0010**: right-click opens on button-up; native menus are deferred to the UI/main thread after the mouse callback; `TPM_RIGHTBUTTON` removed
  - **0011**: reentrant `WM_PAINT` and `WM_MOUSELEAVE` use `try_borrow_mut()` guards instead of panic-closing the GUI

### Changed
- `README.md` cross-references resolve to the new docs (16 entries in the Documentation table).
- `docs/ARCHITECTURE.md` adds a section "Alternatives considered" with the gterminator comparison.
- `LICENSE.md` links to `docs/templates/about.hbs` and `docs/THIRD-PARTY-NOTICES.md`.
- `docs/PROJECT_LAYOUT.md` rewritten to reflect the new directory layout (wtinator/ and wezterminator/ live inside `upstream-wezterm/`).
- `docs/IMPLEMENTATION.md` Phase 0 status flipped from ⚠️ partial to ✅ complete. Phase 1.B/1.D added as a new sub-section.
- `docs/ROADMAP.md` v0.1.0 status flipped to 🔵 in progress. Acceptance criteria items 1-4 marked done.
- `docs/FEATURES.md` §1.1-1.5 status tables updated. §1.4 rewritten to describe the native Win32 HMENU (rather than the Skia overlay originally planned).

- `docs/HACKING.md` now documents the Windows launcher rule: always test with `--always-new-process` via the root launchers, never plain `wezterm` from PATH.

### Build environment
- Requires **Rust nightly** (currently 2026-06-05) because upstream uses `edition = "2024"`. `rustup toolchain install nightly` is the only setup step.
- On Windows, `PATH` must include `C:\Strawberry\perl\bin` and the MSVC `nmake.exe` directory, in that order, for OpenSSL to build via `openssl-sys`.
- VS 2022 Build Tools are required for the linker (preinstalled on `windows-latest` GitHub Actions).
- The upstream wezterm build produces **two binaries** (wezterm.exe CLI + wezterm-gui.exe). `cargo build -p wezterm` alone is **not** enough; you must build both: `cargo build --release -p wezterm -p wezterm-gui`.

- Manual Windows runs must use `--always-new-process`; the root launchers enforce this.

### Known limitations (as of 2026-06-06)
- 12 `missing_docs` warnings in `wtinator/` (expected: Phase 0 stubs).
- CI has not been run end-to-end on GitHub Actions yet.
- The `wezterminator` binary (separate from the patched `wezterm`) is a thin placeholder; end users run the patched `wezterm.exe`. On Windows manual tests should use `run-wezterminator-release.cmd` or `run-wezterminator-debug.cmd`.
- The right-click-on-terminal-pane menu (patch 0009) does **not** include "Copy / Paste" sub-menus — those are upstream wezterm text-selection behavior and we do not modify them.
- Nushell and custom shell commands are not yet in the picker.
- Tab groups, broadcast, and the other 1.C-1.D-1.E sub-phases are pending.

### Verified (2026-06-06)
- `cargo +nightly build --release -p wezterm -p wezterm-gui` succeeds.
- `cargo +nightly test -p wtinator` → 7/7 tests pass.
- `run-wezterminator-release.cmd` opens this checkout's release build with `wezterm.exe start --always-new-process`.
- Clicking the `+` button shows a native Win32 popup menu with 6 shells. Selecting one spawns the corresponding shell in a new tab.
- Clicking the `│ Split` label shows a native split picker (Split right / Split down).
- Right-clicking in a terminal pane shows the full menu (shells + splits + close pane).
- Selecting an item from any picker executes the corresponding `KeyAssignment` and the change is visible in the UI.
- The right-click close/crash regression is fixed by patches 0010 and 0011. A helper-thread attempt fixed the panic but broke all menu entry points; the working implementation defers to the UI/main thread.

## [0.0.0] - 2026-06-06

### Added
- Initial repository bootstrap.
- Vendored wezterm as `upstream-wezterm/` (git submodule).
- `LICENSE.md` (MIT).
- `README.md` (draft).
- `docs/ARCHITECTURE.md`.
- `docs/LICENSE-NOTES.md`.

[Unreleased]: https://github.com/<OWNER>/bethterm/compare/v0.0.0...HEAD
[0.0.0]: https://github.com/<OWNER>/bethterm/releases/tag/v0.0.0
