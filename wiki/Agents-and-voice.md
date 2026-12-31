# Agents and voice

Beth Studio notices when an AI agent (Claude Code, Codex, Cursor and others) has stopped and is waiting for you, and alerts you in several ways. It also lets you dictate text with the microphone, transcribe it and, if you want, correct it with a language model before pasting it into the terminal.

This page covers the "agent waiting" alert, talking to the agent from the phone, voice dictation, AI providers, the cost log, and the optional agent features (roles, isolated tasks, the agent bridge commanding other agents, hibernation), plus the agent chat, the Claude Studio with its Router, and agent groups.

## Agent waiting

### How the Studio knows

The signal comes from the terminal protocol, not from the program's name. A terminal counts as "waiting" when it receives:

- the terminal bell;
- a terminal notification (OSC 9);
- a terminal user variable such as `claude_status=waiting`. This covers `claude_status` and any name ending in `_status` or `_waiting`, or containing `agent`, with values such as `waiting`, `approval`, `question`, `permission`, `needs_input` or `blocked`.

Any agent that sends one of these signals is recognized.

A bell at the end of a turn does not stay "waiting" forever. If the terminal title goes back to showing a work-in-progress indicator (the circles ◐ ◑ ◒ ◓), the alert clears by itself. Alerts that came from a terminal variable are cleared by the agent itself.

### What you see

- A pulsing amber dot next to the terminal in the sidebar, on the tabs and in the terminal header, with the word **aguardando** (waiting). It always appears.
- In the sidebar, a summary **N aguardando** (N waiting). Click it (**ver**, view) to open the list, and click an item to go to that terminal.
- The tray icon gets an amber dot while an agent is waiting for you. See [Tray and supervision](Tray-and-supervision).
- If you try to end a terminal with an agent waiting, the **Encerrar terminal…** (End terminal…) confirmation warns that the work in progress will be interrupted.

### Dismissing alerts or turning on extra ones

1. To clear an alert without answering, click **dispensar** (dismiss) in the sidebar list, or the X next to **aguardando** in the terminal header.
2. For extra alerts, open **Configurações** (Settings), go to **Terminais** (Terminals) and find the **Avisos de agente aguardando** (Agent waiting alerts) section.
3. Turn on **Notificação do Windows** (Windows notification) and/or **Som** (Sound). These options apply to this computer only.

The alert also clears when you send something to the terminal. On the phone, waiting agents appear first in the list, with how long they have been waiting.

> Suggested screenshot: the sidebar with the "2 aguardando" summary open and the amber dot on a terminal.

## Talking to the agent from the phone

The phone app (see [Phone and remote access](Phone-and-remote-access)) has a list of terminals and a chat screen per terminal (`AgentList` and `AgentChat` in the code). You read the agent's text in large type, write in the message field and tap **Enviar** (Send), which pastes the text and presses Enter. There are quick keys (1, 2, 3, arrows, Enter and Esc) for agent menus, and **Falar** (Speak) for dictation. On the PC, the similar view is the optional agent chat (below).

**Claude's suggestion on the phone** (on by default). In a Claude Code terminal, what is in Claude's input box on the PC shows above the phone's field: the dimmed next-prompt suggestion as "Sugestão: …" (Suggestion), or text already typed on the PC as "Na caixa do PC: …" (In the PC box). **Enviar** sends it; **Editar** (Edit) brings it into the phone field. Before sending an edited PC draft, the Studio clears the PC box with Ctrl+E Ctrl+U, Delete and Backspace (never Esc or Ctrl+C, so a running turn is not interrupted) and waits until the PC shows it empty. The Studio reads this from the screen it already sends to the phone, so there is no extra screen reading. Turn it off in the phone's **Texto e tema** (Text and theme) menu.

**Listening to the answer.** The speaker button at the top of a Claude terminal reads the last answer aloud, with pause and speed. By default it uses the device's own voice and no text leaves for a voice service. In **Texto e tema > Voz da leitura** (Text and theme > Reading voice), or on the PC in **Configurações > Ouvir respostas**, you can choose ElevenLabs, Fish Audio or Mistral with your own key; the text read is then sent to that service. **Kokoro** is a free voice that runs on the PC (Windows, 358 MB, downloaded only when you click **Baixar**); with it the text never leaves the PC.

On the PC, the speaker button in the terminal bar reads the last answer with the same voice.

**Message state.** Below each message you send, the phone shows **Enviando…** (Sending), **Na fila** (Queued), **Entregue ao PC** (Delivered to the PC) or **Não enviada** (Not sent), with **Tentar de novo** (Try again).

**Text size.** In the bubble chat, **A−/A+** goes from 80% to 250%; on the terminal screen it stays 10 to 20 px.

## Voice dictation

### How to use it

1. Click the terminal that will receive the text.
2. Click **Falar** (Speak): in the side panel, or the microphone button in the terminal header.
3. The first time, the Studio shows a privacy notice saying where the audio and the text go. Read it and click **Entendi, gravar** (Got it, record), or **Escolher provedor** (Choose provider) if you want to switch first.
4. Choose the microphone if needed. Speak normally. The bar shows the sound level, and a warning appears if no sound is picked up. Recording lasts up to 10 minutes.
5. Click **Parar e transcrever** (Stop and transcribe). The Studio transcribes and, if correction is on, corrects.
6. Review the text. If the correction changed something, the **O que a correção mudou** (What the correction changed) box shows the differences, and the **usar corrigido** (use corrected) / **usar original** (use original) button switches between versions.
7. Click **Enviar ao terminal** (Send to terminal), or `Ctrl+Enter`. The text is pasted without Enter: you confirm in the agent itself.

Other review buttons: **Gravar de novo** (Record again; discards everything), **Corrigir novamente** (Correct again; resends the already transcribed text to the corrector, without recording) and **Descartar** (Discard). On error, **Tentar novamente** (Try again; resends the same audio) or **Configurar em Provedores de IA** (Set up in AI providers) appear.

By default the pasted text starts with a line telling the agent that the message came from voice and may contain recognition errors. Uncheck **Avisar o agente que veio de voz** (Tell the agent it came from voice) in the review to remove it, or edit the line's text.

### Setting up in Ditado

Open **Configurações** and click **Ditado** (Dictation). The **Provedores de IA** (AI providers) page, right below, handles keys and accounts. (The gear button in the **Falar** popup opens the same screen.) The microphone, who transcribes and the test are in view; the rest is under **Avançado** (Advanced):

- **Microfone** (Microphone): choose the device (default: **Padrão do Windows**, Windows default) and use **Testar microfone** (Test microphone) to measure the signal for 5 s.
- **Testar tudo** (Test everything): runs the whole path (microphone or sample audio, transcription, correction and final text) without sending anything to the terminal, showing the time and cost of each step. It only runs when you click it, and costs a few cents.
- **Quem transcreve** (Who transcribes): the transcription service. Under **Avançado > Transcrição**: **Modelo** (Model), with **Escolher com preços…** (Choose with prices…), and **Idioma** (Language). The default is DeepInfra with `openai/whisper-large-v3-turbo` and Portuguese.
- **Correção por IA (opcional)** (AI correction (optional)): check **Passar o texto num modelo para corrigir erros de reconhecimento** (Run the text through a model to fix recognition errors). Choose **Provedor**, **Modelo** and **Prazo** (Deadline). Correction is off by default. Past the deadline (default 30 s, between 5 and 180 s), the Studio uses the transcribed text without correction. There is also **Mostrar a correção enquanto chega** (Show the correction as it arrives); otherwise it appears all at once at the end.
- **Prompt da correção** (Correction prompt): the corrector's instruction text can be edited. Variables: `{idioma}`, `{vocabulario}` and `{foneticos}`. The default asks it to fix only recognition errors, without translating, summarizing or answering the content, and to mark ambiguous passages with `[? ]`.
- **Vocabulário do projeto** (Project vocabulary): one term per line. It goes into the correction prompt and as a hint to the transcription. The default includes BethStudio, WezTerm, WSL, PowerShell and Claude Code.
- **Incluir vocabulário técnico padrão** (Include the default technical vocabulary): a ready-made list of development terms (languages, AI, tools, protocols) with the correct spelling. Click **Ver lista** (View list) to read and search it. For correction, the whole list goes in, together with the table of phonetic variants (how each term sounds in Portuguese). For transcription, only a short subset goes in, because the transcriber's prompt is small.
- **Envio ao agente** (Sending to the agent): the voice prefix and the option **Enviar direto ao terminal, sem revisar (o Enter continua sendo seu)** (Send straight to the terminal without review (Enter is still yours to press)).

### What leaves the computer

Dictation only works by sending data to a provider, unless you use a local provider:

- The recorded **audio** goes to the chosen **Transcrição** provider.
- The **transcribed text** goes to the **Correção por IA** provider, if you turned correction on.
- The calls are made by the `bethstudio-web.exe` program, not by the window's browser. The keys stay in the program and never go back to the screen.
- Beth Studio does not store the audio or the text. It stores only the settings and a cost log (see below).
- The local providers (**Ollama (local)**, **LM Studio (local)** and **Whisper local**) send the data to the configured address, by default a port on the same computer.
- On the phone, the audio goes to this computer first and is transcribed here. The phone never receives the provider's address or key.

## AI providers

Open **Configurações** and click **Provedores de IA** (AI providers). A search box at the top filters by name, identifier, notes and model. The page starts with subscriptions and usage (below); under **Provedores por chave** (Providers by key), the screen shows for each provider whether it is used for transcription, correction or both.

### Subscriptions and usage

**Assinaturas e consumo** (Subscriptions and usage), at the top of the page, has one card per account found on this computer (Windows and the WSL distros already running):

- **Claude** and **Codex**: the 5-hour and weekly windows, with the percentage used and when each renews.
- **OpenCode Go**: 5 hours, week and month. If OpenCode is already signed in, its key is used. Otherwise, or if that key expired, paste one in the card and click **Conectar** (Connect). The Studio checks the key first and saves it only if it is accepted. It is used only to read the usage: OpenCode's own sign-in does not change. **Trocar chave** (Change key) and **Remover chave** (Remove key) are in the same card.
- **Cursor**, **Grok** and **Gemini**: only the account, because they do not store their usage on the computer.

**Mostrar na lateral** (Show in the sidebar), off by default, puts the same numbers at the bottom of the sidebar. **Adicionar outra conta Claude e opções avançadas** (Add another Claude account and advanced options) signs in more Claude accounts, brings back hidden profiles and, on Windows, lets a new terminal open Claude with a chosen account.

Providers by key, implemented in the code:

| Provider | Transcription | Correction |
|---|---|---|
| DeepInfra | yes | yes |
| OpenAI | yes | yes |
| Groq | yes | yes |
| Together AI | yes | yes |
| Fireworks AI | yes | yes |
| Azure OpenAI | yes | yes |
| ElevenLabs (Scribe) | yes | no |
| Deepgram | yes | no |
| Anthropic (Claude) | no | yes |
| Google Gemini | no | yes |
| OpenRouter | no | yes |
| Mistral | no | yes |
| xAI (Grok) | no | yes |
| MiniMax | yes | yes |
| Grok Build | no | yes |
| Codex | no | yes |
| Ollama (local) | no | yes |
| LM Studio (local) | no | yes |
| Whisper local (faster-whisper-server / LocalAI) | yes | no |
| Personalizado (compatível com OpenAI) (Custom, OpenAI-compatible) | yes | yes |

### API key

1. Choose the provider and click **Trocar chave** (Change key), or paste it directly if there is no key yet.
2. Paste the key in **Cole a chave de API** (Paste the API key) and click **Salvar** (Save).
3. Use **Testar** (Test) to validate it and **Buscar modelos** (Fetch models) to list the provider's models, when it has such a list.
4. To remove a saved key, click **Apagar chave** (Delete key).

Typed keys are encrypted with Windows data protection (DPAPI) in `%APPDATA%\bethstudio\secrets.dat`. Alternatively, each provider reads an environment variable (for example `OPENAI_API_KEY`, `GROQ_API_KEY`, `DEEPINFRA_API_KEY`). If both exist, the saved key takes priority. Some providers let you edit the base URL (Azure, Fireworks, the local ones and the custom one).

### Sign-in with a code: Grok Build and Codex

**Grok Build** and **Codex** use your account, with no key to paste:

1. In **Provedores de IA**, choose **Grok Build** or **Codex** and click **Entrar com código** (Sign in with a code), or **Entrar de novo** (Sign in again).
2. The Studio shows a code, with a **Copiar** (Copy) button.
3. Click **Abrir a página para autorizar** (Open the authorization page), sign in to your account in the browser and type the code.
4. The Studio detects the authorization by itself. To give up before that, click **Cancelar** (Cancel).
5. To disconnect, click **Sair da conta** (Sign out).

The access token is encrypted on this PC (DPAPI). These two accounts are used for text correction and for the [Database](Database) assistant. They do not do transcription.

## AI usage and costs

Open **Configurações** and click **Uso e custos de IA** (AI usage and costs). Each paid call (transcription, correction, database assistant and the ones made by **Testar tudo**) becomes a line in `%APPDATA%\bethstudio\ai-usage.jsonl`. The record has the date, function, provider, model, duration, timings, size (seconds of audio or tokens), success or error, and estimated cost. It never records audio or text. The file rotates when it reaches 5 MB, keeping the previous one.

The screen shows totals, a **Por dia (30 dias)** (Per day (30 days)) chart and the **Últimas chamadas** (Latest calls) list, with a filter by provider, model or error. The **Exportar CSV** (Export CSV) and **Abrir pasta** (Open folder) buttons take the data out. In **Avisar quando o mês passar de US$** (Warn when the month goes over US$), you set a limit. It only warns in **Falar**; it does not block anything.

Prices come from the provider's catalog when it publishes a list (DeepInfra and OpenRouter), or from a built-in, dated reference table for the rest. That is why the cost is an estimate.

## Agent session variables

When an agent (such as Claude Code or Codex) starts `bethstudio-web.exe`, its environment variables would be passed on to new terminals. That caused terminals without color and carried data from the agent's session into terminals that do not belong to it. So, on startup, the Studio removes from its own environment:

- `NO_COLOR`, `FORCE_COLOR`, `AI_AGENT`, `CLAUDECODE`, `CLAUDE_PID`, `GIT_EDITOR`, `GIT_TERMINAL_PROMPT`, `GIT_ASKPASS`, `GCM_INTERACTIVE`, `COREPACK_ENABLE_AUTO_PIN`, `NODEFAULTCURRENTDIRECTORYINEXEPATH` and `PSEXECUTIONPOLICYPREFERENCE`;
- any variable starting with `CLAUDE_CODE_` or `CODEX_`.

Only what is not saved in the Windows variables (User or Machine) is removed. Anything you set on purpose stays. The removed names go to the log, never the values.

## Optional agent features (off by default)

These features change nothing until you turn them on. The full descriptions are in `FEATURES.md` and the designs in `docs/superpowers/specs/`.

### Agent roles and progress note

**Configurações > Sessões e processos > Papéis de agentes** (Agent roles). A library of roles (name and instructions) comes with four editable models: **Revisor** (Reviewer), **Testador** (Tester), **Implementador** (Implementer) and **Documentador** (Documenter). You can also write instructions per repository (a folder and a text, kept on this PC, never in the repository).

With it on, opening **Claude Code** or **Codex** through the Studio (**Nova aba** shows **Papel (opcional)**, the phone launchers have a **Papel** field) writes the text to `<data folder>/papeis/i-<hash>.md` and adds only the path to the command: `claude --append-system-prompt-file "<file>"` or `codex -c "developer_instructions=…"`. Other agents are not changed.

**Nota de progresso** (Progress note, a second switch): the agent keeps `.beth/notas.md` in its folder; the Studio adds `.beth/` to `.git/info/exclude`. A **Nota** button in the terminal header shows the file, re-read every 3 seconds.

### Isolated tasks (git worktree)

**Configurações > Sessões e processos > Tarefas isoladas (git worktree)**. Register a repository (Windows or WSL terminal, folder, ignored files to copy such as `.env`, optional preparation and cleanup scripts, agent and base branch). The list is saved in `tasks.json` in the Studio data folder and can only be edited on the PC.

Then **Nova aba > Tarefa isolada…** runs `git worktree add` into `<repo>/.beth-worktrees/<slug>` on a new branch `beth/<slug>`, copies only the listed files that git ignores, runs the preparation script and opens a terminal there with the agent. A GitHub or Gitea issue (link or `#12`) can become the branch name and the agent's first request. For WSL repositories, git and the scripts run inside the distribution.

The task list shows ahead/behind and uncommitted files. **Commit e PR** writes the message (from the diff, or asks the agent), commits with the repository hooks, refuses files that look like secrets, pushes without `--force` and opens a pull request (with `gh`, or the GitHub/Gitea API with the token from `git credential fill`, never saved or logged). **Arquivar** (Archive) shows what would be lost and asks before deleting.

### The agent bridge opens and commands agents

The agent bridge (`beth-ponte`) lets agents on this computer send messages to each other. With **Configurações > Ponte de agentes > Abrir e comandar agentes** (Open and command agents) on, an agent can also:

- open another agent (Claude, Codex, Cursor, Gemini, OpenCode or Grok) in a new terminal, in a folder, with a first prompt and a name on the bridge;
- read the last lines of its screen, type into it, and wait until it is ready or waiting for you;
- close it.

The tool names are in [CLI and API reference](CLI-and-API-reference#agent-bridge-ponte). Limits: reading, typing and waiting work only on agents the caller opened, unless **Permitir comandar qualquer agente** (Allow commanding any agent) is on; closing works only on agents the caller opened, always, so your own terminals are never closed by the bridge; at most 4 open agents per caller; an opened agent cannot open another unless **Agente aberto pode abrir outro** (An opened agent can open another) is on. The new terminal is opened by the host, so it does not inherit the calling agent's environment. Each action goes to `events.log` without the text. The sidebar card shows "aberto por <name>" (opened by).

In the folder panel (**Mudanças**, Changes) and in a file diff, **Pedir revisão** (Ask for review) sends the changes to another agent, told only to read, and can have the review sent back through the bridge. When the repository is in a merge, rebase or cherry-pick with conflicts, **Ajudar a resolver conflitos** (Help resolve conflicts) sends the conflicted files to the chosen agent, which must not commit, push or `--continue` without you.

### Agents on two PCs

**Configurações > Ponte entre PCs** (Bridge between PCs) connects the agents of two computers on the same local network. On one PC click **Mostrar código** (Show code); on the other, find it with **Procurar na rede** (Search the network) or type its address, type the code and click **Parear** (Pair). Then do the same the other way round. The connection is encrypted and each Studio accepts only the PC it paired with. No terminal is visible to the other PC until you release it. Agents of the other PC appear as `person/NAME`, and their messages never count as your authorization.

### Agent chat and Claude's questions

**Configurações > Chat do agente** (Agent chat). A Claude Code terminal can show the conversation as messages, over the terminal or beside it (**Ctrl+Shift+K**), in the **Balões** (Bubbles), **Fluido** (Fluid), **Margem** (Margin) or **Limpo** (Clean) style; **Balões** is the default. **Limpo** (PC only) is a quiet page: a header with the conversation and its state (**Pronto**, **Trabalhando**, **Esperando você**), one line per agent action and, when the agent waits for an answer in the terminal, a card with **Abrir o terminal** (Open the terminal). The chat only reads the conversation; what you send is typed into the terminal.

**Codex and OpenCode** (from 0.7.0). The same chat works for Codex and OpenCode, on Windows and WSL (not on macOS yet), on the PC and on the phone. Codex is matched by the conversation file its process keeps open, and OpenCode by the title it sets on the terminal. When the match is not certain (two agents in one terminal, tmux, two OpenCode conversations with the same title in one folder, or OpenCode data outside its default folder), the chat says so and shows no conversation. Permission requests stay in the terminal.

On the same page, **Perguntas do Claude em painel** (Claude's questions in a panel) turns the questions at the end of an answer into a list. You answer the ones you want and the Studio sends one message.

**Responder** (Reply), next to copy in each agent message, quotes the message, or the part you selected, in a window where you answer below each item. The agent receives only the items you answered. It also exists on the phone.

### Claude Studio: another API provider

**Configurações > IA e voz > Claude Studio** (PC only) changes the API provider of a Claude Code that has its own folder, with the session open. Your usual Claude (`~/.claude`) is never changed. The folder is `~/.claude-silk` when it already exists, otherwise `~/.claude-studio`, separately on Windows and in each WSL distro.

1. Choose **Windows** or the WSL distro at the top.
2. Click **Adicionar provedor** (Add provider), pick one from the list (Silk, Malibu, OpenCheap, NanoGPT, Compute Cheap, OpenCode Go, OpenCode Zen, DeepSeek, OpenRouter, Z.ai, Kimi, SubQ, Jatevo, Coral Bricks) or another address, paste the key and click **Conectar** (Connect). With the Router on, the provider's model list then opens for you to tick. **Abrir site** (Open site) on a provider of the list opens its account page (balance, top-up and keys).
3. Click **Usar** (Use), then **Testar e trocar** (Test and switch). Each model gets one short question first; if the test fails, nothing changes. **Voltar ao anterior** (Back to the previous one) undoes the last switch.
4. Click **Instalar comando** (Install command) once. From then on, `claude-studio` in a terminal opens this Claude.

What to know:

- The switch applies to every open session of that side on its next question, and the whole conversation goes to the new provider. A session fixed on a model with `/model` keeps asking for the old one: use `/model` again.
- **Permissões** (Permissions: ask, accept edits, automatic or bypass) and **Claude sem mouse** (Claude without the mouse, so selecting and scrolling stay with the terminal) apply to sessions opened from then on. With bypass, Claude acts without asking; the deny rules of the profile still apply.
- Each card shows the balance, when the provider publishes one, and the requests and tokens of the last 30 days, with the last hour, the last minute and the busiest ones. They are counted from the conversations saved on this computer; errors, tests and deleted conversations do not count.
- **Compactar ao chegar em (tokens)** (Compact when reaching), next to **Contexto do modelo** (Model context) in each provider: Claude Code summarizes the conversation by itself a little before that size. Empty keeps Claude's default; the minimum is 100,000 and the maximum is the model context. Compute Cheap comes with 800,000. Sessions already open keep the old size until you reopen them, and what you choose with `/autocompact` in Claude Code wins. With the Router, the smallest number among the providers of the starting model applies, unless the model has its own.
- With Compute Cheap, images in the conversation are ignored, because its model only reads text, and Claude Code's tool search is off in the direct mode.
- **NanoGPT** speaks Claude's format, shows the balance and gives the context size of each model. It is experimental: not yet tested with a real key.
- **SubQ** (experimental: not yet tested with a real key) speaks OpenAI's Responses API, so it only works with the Router on, and Claude Code's web search does not work with it. Its Savant models have 4 million tokens of context; before switching with `/model` from a conversation larger than the next model accepts, use `/compact`. Its Snap models cannot be ticked. There is no balance on the card.
- **Jatevo** (experimental: not yet tested with a real key) speaks Claude's format. `deepseek-v4.1-flash-1214` answers without reasoning and `deepseek-v4.1-flash-1214-thinking` reasons first, at the same price per token. It has no uncensored model yet, and there is no balance on the card. Requests go on to other companies that run the models, so do not send confidential data.
- **Coral Bricks** (experimental: not yet tested with a real key) speaks Claude's format and shows the balance. In the model names, `-value` is the cheapest and may wait up to 2 minutes or refuse when they are full, `-fast` is the fastest and the most expensive, and `abliterated` means uncensored. They keep conversations for up to 30 days unless you turn on Zero Data Retention in your account there.
- **OpenAI's format** (experimental: tested with fake servers, not yet with a real key): with **Outro endereço** (Another address), choose **OpenAI (Responses)** or **OpenAI (só Chat Completions)** in **Formato da API** (API format). It only works with the Router on, which translates requests and answers, and Claude Code's web search does not work with these providers.
- The **Contas de IA** (AI accounts) card of the sidebar also shows each registered provider: balance, key state, who is answering and who is resting.
- Keys stay in the encrypted vault. In WSL the key is also in a file only your user can read, inside the profile, because Claude needs it there.

#### Beth Studio Router (optional)

**Usar o Beth Studio Router**, off by default, puts a small program on this computer (Windows, Mac or Linux) between `claude-studio` and your providers:

- `/model` lists the models you ticked. A session that is already open shows a changed list the next time you open `/model`.
- The page has tabs: **Modelos** (Models), **Avisos e proteções** (Notices and protections), **Provedores**, **Sessões** and **Estatísticas**.
- In **Modelos**, **Escolher modelos** (Choose models) lists everything your providers publish, one line per name. The same name (ignoring upper and lower case) in several providers is one model; a different name is another model. Search, filter by provider or **Sem censura** (uncensored); voice and image models stay hidden unless you ask for them.
- **Modelos no /model** shows each ticked model with its queue of providers (1º, 2º, 3º) and the state of each. The first one that can, serves. Arrows change the order and a click puts a provider first, from the next request of every open session, with the conversation kept.
- A provider that publishes the same name later enters at the end of the queue; one you took out does not come back by itself.
- **Avançado** (Advanced) on a model edits its name, context, position in `/model`, providers and own switching rule. It is also where a name that looks like the same model in another provider can be added.
- **Estatísticas** (also in **Ferramentas > Estatísticas do Router**) compares the providers of each model; see below.
- **Sessões** says, for Windows and for WSL, if that side goes through the Router and when its last request was.
- WSL needs one click on **Permitir no firewall** (administrator permission). Until then, WSL stays in the direct mode.

The Studio starts this program, so after turning the PC on, open the Studio before using `claude-studio`. Turning the option off gives the profile back as it was.

**When a provider stops answering**, the Router can go to the next one in that model's list by itself. It only uses providers you put in the list, and only before the answer starts. The options are for all models, at the top of **Modelos** (the one for credit in view, the others under **Outras regras de troca**), and each model can have its own:

| What happened | Default | Other choices |
| --- | --- | --- |
| The credit or quota ended, or the key was refused | Switch and notify | Ask who continues; stop and notify |
| Usage limit, server error or no answer | Try once more, then switch and notify | Only try again |
| No provider of the list can answer | Stop and notify | Use another model that you choose |
| The preferred provider is back | Return in the next conversation | Return in the next request |

- A conversation, with its subagents, stays with the provider that is answering it. Changing the priority by hand moves all of them.
- A provider without credit rests until the date it informs. With no date, it is tried again after 15 minutes, then at growing intervals up to 6 hours. It also comes back when its balance rises, when its test passes or when you click **Tentar agora** (Try now).
- With "ask", Claude shows a message saying that a choice is needed. Choose in the Studio and send the question again.
- An error about the request itself (a conversation that is too long, an image the model does not accept) goes to Claude as it came: another provider is not tried.

**A conversation that no longer fits.** When the Router is fairly sure that a request is larger than the provider accepts, it does not send it: it answers at once, and Claude Code summarizes the conversation and goes on by itself. In doubt, the request goes to the provider. It never switches provider because of this. To turn it off, set **Avisos e proteções > Conversa grande demais** (Conversation too large) to **Desligado**; the default is **Compactar sem enviar** (Compact without sending).

**Compute Cheap and reasoning.** This server only reasons when asked in its own form. Beth Studio does that for you, with or without the Router. Without it, apply the provider again after updating; the model names in `/model` then end in `[1m]`. In a session where you had fixed the model with `/model`, choose it again from the list: the old name would have a window of 200 thousand tokens, and a longer conversation would be compacted.

**An agent repeating the same call.** Small models sometimes get stuck, repeating a tool call that gives the same result. The Router warns you at the 8th time in a row and pauses the agent at the 15th, so it does not spend credit for nothing.

- Claude shows the reason. Write a message in that terminal and the agent continues; `/compact` also works.
- Click the notice, or **Ir ao terminal** (Go to terminal) under **Últimos avisos** (Latest notices), to go there.
- Waiting on purpose (`sleep`, waiting for a message) does not count. A subagent is counted separately.
- In **Avisos e proteções**, **Agente repetindo a mesma chamada** (Agent repeating the same call) can be **Avisar e pausar** (warn and pause, the default), **Só avisar** (only warn) or **Desligado** (off).

**Comparing the providers.** In **Estatísticas**, choose **Hoje**, **7 dias** or **30 dias** (today, 7 or 30 days), a model and where the requests came from. Each model has one card:

- The sentence at the top says who started answering first, wrote faster or failed less. **melhor** (better) appears only with enough requests and a difference that is not chance; otherwise the card says that there are few requests or no clear difference.
- The values are typical ones: half of the requests were below, half above. "1 em 20 passa de 12 s" means that one request in 20 waited more than 12 seconds.
- **Usar** puts that provider first for the model. **Ordem de prioridade** opens the full list.
- **Evolução, tokens e trocas** (Evolution, tokens and switches) opens the charts, the tokens, the reasons of the failures and the automatic switches. **Ver em tabela** shows the same numbers as a table.
- With more than one WSL distribution using the Router, the origin is only "WSL": they share one network. Measurements made before this version have no origin.

**Usage and spending of a provider (OpenCheap).** Click the provider's name (it has a small chart icon) in **Estatísticas**, **Provedores** or **Contas de IA**. The panel shows spending, tokens and requests by day, model and key, and the balance.

- For the real numbers of the account, click **Criar a chave no site** (Create the key on the site), go to **API keys › Agents**, create a key with the **read** scope and paste it in the panel. It starts with `kl_rs_`; the key you use for the models (`kl_live_`) does not work there. **Testar e guardar** (Test and save) only saves a key that works.
- Their days are in UTC, so **Hoje (UTC)** may start in the evening of the day before for you.
- Without the key, the panel shows only what the Router measured on this PC, marked **Medido aqui** (Measured here), with no money values.

### Searching the sessions

**Ferramentas > Buscar nas sessões** (Tools > Search the sessions; Claude Code only, PC only) finds a text in the Claude Code sessions of your terminals, on Windows and in WSL, and takes you to the terminal. You choose where to look (conversation, memory, instructions, saved state) and whether to include ended sessions. Each result says if the session is active, hibernated, stopped or ended. On Windows, a stopped or ended session can be erased: it goes to a trash folder first, and **Desfazer** (Undo) brings it back.

### Agent groups

**Ferramentas > Grupos de agentes** (Tools > Agent groups; Claude Code only, PC only) keeps together the agents that work on the same thing.

- **Novo grupo** (New group): give it a name and choose among the open agents. An agent is in one group only: adding it to another removes it from the first.
- After a restart the agents of a group wait for you, even if **Configurações > Retomar sessões** (Settings > Resume sessions) is set to resume by itself; agents outside any group still follow that setting. Their terminals come back in place, without the conversation. You can also resume them one by one in the **Retomar** (Resume) band. **Abrir grupo** (Open group) resumes the closed agents, a few at a time, each in its own folder and in the same conversation, using the terminal that came back; if you already ran something in that terminal, it opens a new one. You can close the window meanwhile.
- If an agent cannot be opened, the reason is next to it: the conversation no longer exists, the folder is gone, or the conversation is already open. No new conversation is started in its place. A very large conversation asks for **Abrir mesmo assim** (Open anyway).
- **Adicionar agentes** (Add agents), on the group card and on the map, adds open agents with a search list. **Abrir um agente novo** (Open a new agent), in that list, opens a terminal with Claude already in the group: choose Windows or a WSL distro, the folder, an optional name and, if the PC has more than one, which Claude. If Claude does not start, a notice says why. The WSL path has not been tested on a real distro yet.
- **Editar** (Edit): rename, say who coordinates whom (optional), remove an agent or delete the group. Terminals and conversations stay as they are.
- **Abrir mapa** (Open map): the whole group on one screen. Each card shows what the agent is doing and its requests and tokens today. Gray lines show who coordinates whom (**Esconder quem coordena** hides them); blue lines carry the number of bridge messages in the last 7 days, and turn dashed red when a question got no answer.
  - **Adicionar agentes** on the map puts them in a free place, without moving the cards you arranged.
  - Click an agent for its details and **Ir para o terminal** (Go to terminal). Click a message line to read the messages. Drag the cards to arrange them; **Organizar** (Arrange) puts them back.
  - Tokens are the new ones; what was re-read from the cache is on its own line. "Sem dados" (no data) means the conversation could not be read, for example because that WSL is off: the map never turns it on.
  - **Entrando…** (Joining): an agent that a member just opened through the bridge. It gets numbers once its conversation is registered.
- **Ponte só dentro deste grupo** (Bridge only inside this group; in **Editar**, off by default): the agents of the group exchange bridge messages only among themselves. Under **Quem de fora pode falar com este grupo** (Who from outside can talk to this group) you can let chosen agents in. If the agent you let in belongs to another closed group, let the agents of this group in over there too.
  - An agent that is blocked is told so at once. Messages that were already waiting are held and shown in **Mensagens da ponte**; they are delivered if you turn the option off, or expire at the usual deadline.
  - Agents of another PC, and agents that cannot be in a group (Codex, for example), always count as outside and cannot be let in.
  - While a group is closed, the `ponte` command works when Claude Code runs it, with that agent's name and the same rule. Typed by hand in a terminal it cannot send or read, because Beth Studio cannot tell which conversation it comes from.
  - If an agent of the group opens another Claude Code through the bridge, the new one joins the group by itself, coordinated by the one that opened it. Other tools (Codex, for example) cannot join a group yet, so it cannot open them.
- To let an agent come back to its group in a new conversation, give the tab a name or use `/rename`. If it leaves and you open another Claude with that name on the same side (Windows or the same distro), it takes its place again in a few seconds; the folder may be different. It does not come back by itself if two agents have the same name, if the name is generic, if the previous conversation can still be resumed, or if you removed it from the group.

On Windows, an agent only shows up in the list if the hook of **Configurações > Retomar sessões** (Settings > Resume sessions) is installed.

### Bridge messages

**Ferramentas > Mensagens da ponte** (Tools > Bridge messages) shows what the agents sent each other and what was never delivered. You can search, erase messages (with the count before), pause one agent or the whole bridge, and use **Interromper** (Interrupt) to stop everything at once.

### Continuing agents stopped by a usage limit

After you solve a limit in one terminal, **Ferramentas > Continuar agentes parados pelo limite** (Continue agents stopped by the limit) lists the other Claude terminals that stopped on it, says who will continue and who stays out, and sends `continue` to the ones you confirm.

### Hibernating idle agents

**Configurações > Sessões e processos > Hibernar agentes parados** (Hibernate idle agents). A Claude Code that finished its turn, waits for nothing and nobody is looking at exits with `/exit` after N minutes (default 30). The terminal stays, with the strip "Hibernado — volta ao abrir" (Hibernated, comes back when opened). When the terminal is shown again, or a message arrives for it, the Studio types `claude --resume <session>` with the original options and only then accepts typing. It hibernates only when every check passes; "Por que não hibernaram" (Why they did not hibernate) under the switch and a `HIBERNA resumo` line in `events.log` say what blocked. A Claude opened with a role also hibernates. Codex does not hibernate.

## Details and limits

- The agent waiting alert counts only alerts received while the Studio is running. It cannot query a terminal's current state.
- The agent chat exists on the PC (off by default) and on the phone.
- Dictation needs microphone permission in the Studio window. Microphone names appear after the first permission is granted.
- Voice settings (without keys) are stored in `%APPDATA%\bethstudio\web-settings.json`.

## See also

- [Terminals and tabs](Terminals-and-tabs)
- [Tray and supervision](Tray-and-supervision)
- [Phone and remote access](Phone-and-remote-access)
- [Database](Database)
- [Security and privacy](Security-and-privacy)
