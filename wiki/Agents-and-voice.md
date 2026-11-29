# Agents and voice

Beth Studio notices when an AI agent (Claude Code, Codex, Cursor and others) has stopped and is waiting for you, and alerts you in several ways. It also lets you dictate text with the microphone, transcribe it and, if you want, correct it with a language model before pasting it into the terminal.

This page covers the "agent waiting" alert, talking to the agent from the phone, voice dictation, AI providers and the cost log.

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

The phone app (see [Phone and remote access](Phone-and-remote-access)) has a list of terminals and a chat screen per terminal (`AgentList` and `AgentChat` in the code). You read the agent's text in large type, write in the message field and tap **Enviar** (Send), which pastes the text and presses Enter. There are quick keys (1, 2, 3, arrows, Enter and Esc) for agent menus, and **Falar** (Speak) for dictation. This screen does not exist in the PC Studio: there you type into the terminal itself.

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

### Setting up in Voz e IA

Open **Configurações** and click **Voz e IA** (Voice and AI). The **Provedores de IA** (AI providers) section, right below, handles keys and accounts. (The gear button in the **Falar** popup opens the same screen.) In **Voz e IA** you find:

- **Microfone** (Microphone): choose the device (default: **Padrão do Windows**, Windows default) and use **Testar microfone** (Test microphone) to measure the signal for 5 s.
- **Testar tudo** (Test everything): runs the whole path (microphone or sample audio, transcription, correction and final text) without sending anything to the terminal, showing the time and cost of each step. It only runs when you click it, and costs a few cents.
- **Transcrição (voz → texto)** (Transcription (voice → text)): **Provedor** (Provider), **Modelo** (Model), with **Escolher com preços…** (Choose with prices…), and **Idioma** (Language). The default is DeepInfra with `openai/whisper-large-v3-turbo` and Portuguese.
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

Open **Configurações** and click **Provedores de IA** (AI providers). A search box at the top filters by name, identifier, notes and model. For each provider, the screen shows whether it is used for transcription, correction or both.

Providers implemented in the code:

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

## Details and limits

- The agent waiting alert counts only alerts received while the Studio is running. It cannot query a terminal's current state.
- The agent chat screen belongs to the phone app.
- Dictation needs microphone permission in the Studio window. Microphone names appear after the first permission is granted.
- Voice settings (without keys) are stored in `%APPDATA%\bethstudio\web-settings.json`.

## See also

- [Terminals and tabs](Terminals-and-tabs)
- [Tray and supervision](Tray-and-supervision)
- [Phone and remote access](Phone-and-remote-access)
- [Database](Database)
- [Security and privacy](Security-and-privacy)
