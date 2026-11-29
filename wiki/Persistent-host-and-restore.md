# Persistent host and restore

The host (`bethstudio-host.exe`) is the process that holds your terminals. Beth Studio is just a window onto it: closing the Studio does not close any terminal, and if the host itself crashes, the Studio starts it again and recreates the terminals.

## How it works

```
 Beth Studio (bethstudio-web.exe)          bethstudio-host.exe
 interface + tray + supervisor     <--->   owner of the PTYs (shells,
        |                                  agents, WSL sessions)
        |  bethstudio.exe cli bridge             ^
        +----------------------------------------+
                  socket %APPDATA%\bethstudio\host.sock
```

- **The host owns the terminals.** Every shell, agent or WSL session lives inside it. The interface connects through the bridge (`bethstudio cli bridge`) and only shows and controls those terminals.
- **That is why terminals survive.** Closing the Studio window, exiting the tray or updating the interface does not touch the host. When you open the Studio again, it connects to the same terminals.
- **A single host.** There is one host per user. Opening the Studio a second time just focuses the existing window.

### The supervisor

The Studio is also the host's supervisor. Every 2 seconds it checks that the host is up (by looking for the `Local\BethStudioHost` mutex):

1. **Host missing when the Studio opens:** the Studio starts the `bethstudio-host.exe` next to it, with no console window and detached. It waits up to 8 seconds for the host to be ready (mutex and `host.sock`).
2. **Host crashed while the Studio is open:** the Studio starts it again.
3. **Restart limit:** at most 3 restarts in 10 minutes. The first start (opening the Studio with no host) does not count against this limit.
4. **Over the limit:** the Studio stops trying and shows a banner at the top of the window with the message "O host caiu 3 vezes em 10 minutos. Nova tentativa automática às HH:MM, ou use Tentar de novo." (The host crashed 3 times in 10 minutes. Automatic retry at HH:MM, or use Tentar de novo.) and the **Tentar de novo** (Try again) button. The limit also frees up by itself when old crashes fall out of the 10-minute window.
5. **Failure to start:** if the host does not come up, the banner shows the reason, and the supervisor retries within the limit.

The Studio never stops the host on its own. You are the one who shuts it down, with **Encerrar tudo** (Shut everything down; see below).

If an old native window is still running and looking after the host, the Studio does not start the supervision or the tray, so there are never two supervisors. When the old window exits, the Studio takes over by itself (it checks every 5 seconds).

### Restoring after a host crash

While everything is fine, the Studio keeps the "recipe" of each live terminal in `%APPDATA%\bethstudio\pane-specs.json`. It is written atomically (temporary file and rename), a few seconds after the terminal list changes. Each terminal records:

- the type and the shell (WSL, PowerShell, cmd, Git Bash);
- the current folder (for WSL, the Linux folder; for the others, the Windows folder);
- the distro, for WSL;
- the title;
- the saved tool, for SSH (saved host) and serial (port profile);
- its position in the layout order.

When the host comes back, the Studio decides whether to restore:

| Situation | Restore? |
|---|---|
| The new host is a **different process** from the one in the recipe, is **empty**, and the recipe is **less than 7 days old** | Yes |
| You closed a terminal on purpose (the same host keeps running) | No. A terminal closed on purpose never comes back |
| The host is the same process as in the recipe | No |
| The recipe is older than 7 days, empty or unreadable | No |

When it restores:

1. For each WSL distro involved, it runs the wait described in [WSL](WSL) once (distro responding, init command, folder).
2. It recreates the terminals in layout order, up to 3 at a time.
3. It maps the old ids to the new ones and repoints the layout (tabs and splits), the names and each terminal's settings. So each terminal comes back in the same tab and position, and the names and themes follow.
4. It shows a progress banner: "Aguardando o WSL (Debian)…" (Waiting for WSL (Debian)…) and "Restaurando terminais (3 de 22)…" (Restoring terminals (3 of 22)…).
5. At the end, the banner shows "N terminais restaurados." (N terminals restored.), which disappears by itself after 8 seconds, or a summary of what did not come back, with details.

If one terminal fails, the others continue. If a WSL terminal's folder does not appear, it opens in the distro's home folder and the summary says so.

> Suggested screenshot: the "Restaurando terminais (3 de 22)…" banner at the top of the Studio during a restore.

> Suggested screenshot: the "Host indisponível" banner with the Tentar de novo button.

## How to use it

### Close the Studio without losing anything

1. Click the **X** on the Beth Studio window.
2. The window hides in the tray. The host and the terminals keep running.
3. To come back, click the tray icon (see [Tray and supervision](Tray-and-supervision)) or open the Studio again.

### When "Host indisponível" appears

When the "Host indisponível" (Host unavailable) banner appears:

1. Read the banner's message: it says when the next automatic attempt will be.
2. Click **Tentar de novo**. The restart counter is reset and the Studio tries to start the host right away.
3. If it keeps failing, check `host-life.log` (below).

### Shut everything down

**Encerrar tudo** is the only way the Studio stops the host. It closes every terminal.

1. Right-click the Beth Studio icon in the tray.
2. Click **Encerrar tudo (fecha os terminais)** (Shut everything down (closes the terminals)). The item only appears while the host is running.
3. A confirmation window titled **Encerrar tudo** asks "Encerrar o Beth Studio e fechar N terminais?" (Shut down Beth Studio and close N terminals?) and warns: "Shells, agentes e sessões WSL abertos serão fechados. Isso não pode ser desfeito." (Open shells, agents and WSL sessions will be closed. This cannot be undone.)
4. Click **Sim** (Yes) to confirm. The default button is **Não** (No).

After confirmation, the Studio records who asked (the `host.quit-request` file), signals the `Local\BethStudioHostQuit` event and waits up to 5 seconds for the host to exit. If it does not, the Studio ends the process using `host.pid`. Then the Studio itself closes, and the host does not come back on its own.

### Reading host-life.log

`%APPDATA%\bethstudio\host-life.log` records every start and stop of the host, who asked for a stop, and the Studio's decisions. Each line has the date, `pid=`, the role of the writer (`host`, `studio`, `cli`...) and the message. The messages are in Portuguese. Examples of Studio lines: "host ausente; iniciando" (host missing; starting), "host iniciado" (host started), "falha ao iniciar o host: …" (failed to start the host: …), "Encerrar tudo confirmado pelo usuário na bandeja do Studio" (Encerrar tudo confirmed by the user in the Studio tray), "host novo e vazio; recriando N terminais da receita" (new, empty host; recreating N terminals from the recipe), "restauração terminou: N recriados, M falharam, K abriram na home" (restore finished: N recreated, M failed, K opened in home).

A quit request that came neither from the Studio nor from the installer appears as `requester UNKNOWN`. The host also writes `alive panes=N` every 60 seconds. The file rotates when it goes over 4 MB (the previous one becomes `host-life.1.log`).

If a terminal disappeared and you do not know why, read this file before assuming anything.

## Limits and behaviors to know

- **The never-lose-terminals rule.** The Studio only stops the host after a confirmed **Encerrar tudo**. Nothing in the interface or the tray stops it automatically. Installing a new version should not stop a host in use without your request either.
- **Restoring recreates terminals; it does not recover their content.** When the host crashes, what was running inside the terminals (processes, agents, screen history) is lost. The shell, folder, distro, title and position come back.
- **It only restores when the host comes back empty and as a different process.** If you closed terminals on purpose, they do not come back to life.
- **A recipe older than 7 days is ignored.**
- **Types that come back:** WSL, PowerShell, cmd, Git Bash, SSH (saved hosts only) and serial (only with the port profile). Other types are not in the recipe. See [SSH, serial and SFTP](SSH-serial-and-SFTP).
- **Unreadable or missing recipe:** nothing is restored; the Studio logs it and rewrites the recipe when it can.
- **Host control only on the computer.** The **Tentar de novo** button and the host state only respond on the PC, never in the remote Studio or on the phone (see [Phone and remote access](Phone-and-remote-access)).
- **Updating while the host is in use:** an installer that runs with the host alive writes `bethstudio-host.exe.new` and swaps the file the next time the host starts (see [Installation](Installation)).

See also: [Tray and supervision](Tray-and-supervision), [WSL](WSL), [Terminals and tabs](Terminals-and-tabs), [Architecture](Architecture), [FAQ](FAQ).
