# Tray and supervision

Beth Studio has an icon in the Windows notification area (the tray, near the clock). Closing the window only hides it; the Studio keeps watching the host and the terminals stay alive.

## How it works

- **Closing the window hides it in the tray.** Clicking the main window's **X** hides the window. Nothing is ended. This holds while the tray icon exists; without it, closing the window closes the Studio. Detached terminal windows close normally (see [Detached terminal](Detached-terminal)).
- **One process.** The interface, the tray and the host supervision are the same process (`bethstudio-web.exe`). The supervisor is described in [Persistent host and restore](Persistent-host-and-restore).
- **Left-clicking the icon** shows the Studio window and brings it to the front, even when hidden.
- **Right-clicking** opens the menu.

### Menu items

| Item | What it does |
|---|---|
| **Beth Studio** (bold) | Shows and focuses the Studio window. It is the default item. |
| **Novo terminal** (New terminal, submenu) | Lists the available shells (the same ones as in the interface's new terminal menu). Clicking one opens the terminal in the host and shows the window. Disabled if the host is not running. With no shells, it shows "(nenhum shell disponível agora)" (no shell available right now). |
| **Sistema (CPU, memória, disco)** (System (CPU, memory, disk)) | Shows the window and opens the System panel (see [System monitor](System-monitor)). |
| **Sair da bandeja (terminais continuam)** (Exit the tray (terminals keep running)) | Really closes the Studio and removes the icon. The host and the terminals keep running. |
| **Encerrar tudo (fecha os terminais)** (Shut everything down (closes the terminals)) | Asks for confirmation and, if you confirm, closes all terminals and the host. Only shown while the host is running. |

> Suggested screenshot: the tray menu open with the Novo terminal submenu.

### Icon tooltip and amber icon

When you hover over the icon, the tooltip shows the state:

- "Beth Studio — nenhum terminal" (no terminals), "— 1 terminal" or "— N terminais" (N terminals);
- when agents are waiting for you, it adds ", 1 agente aguardando você" (1 agent waiting for you) or ", N agentes aguardando você" (N agents waiting for you);
- "Beth Studio — iniciando o host…" (starting the host…), "— host indisponível" (host unavailable) or "— encerrando" (shutting down), depending on the supervisor's state.

When an agent is waiting for your answer, the icon gets an **amber dot** in the bottom-right corner. It disappears when no agent is waiting anymore. See [Agents and voice](Agents-and-voice).

> Suggested screenshot: the tray icon with the amber dot and the tooltip "1 agente aguardando você".

### If the icon disappears

The Studio re-adds the icon when Windows Explorer restarts and checks that it is present every 30 seconds. The tooltip and the icon are updated every 2 seconds.

## How to use it

### Hide and come back

1. Click the **X** on the Beth Studio window. It goes to the tray.
2. Click the tray icon once (or the **Beth Studio** menu item) to bring it back.
3. If the icon is not visible, click the hidden-icons arrow in the taskbar.

### Open a terminal without opening the window

1. Right-click the icon.
2. Hover over **Novo terminal** and click the shell you want.
3. The terminal is created in the host and the Studio window appears.

### Quit the Studio and keep the terminals

1. Right-click the icon.
2. Click **Sair da bandeja (terminais continuam)**.
3. The Studio closes. When you open it again, it connects to the same host and the same terminals.

### Shut everything down

1. Right-click the icon and click **Encerrar tudo (fecha os terminais)**.
2. In the **Encerrar tudo** window, read "Encerrar o Beth Studio e fechar N terminais?" (Shut down Beth Studio and close N terminals?) and click **Sim** (Yes). The default button is **Não** (No).
3. The host stops and the Studio closes. Nothing comes back on its own.

## Limits and behaviors to know

- **Exiting the tray is not shutting everything down.** **Sair da bandeja** closes only the Studio; the terminals stay in the host. **Encerrar tudo** closes the terminals and the host, and cannot be undone.
- **The Studio never stops the host on its own.** Only a confirmed **Encerrar tudo** does that. Every decision is recorded in `host-life.log` (see [Persistent host and restore](Persistent-host-and-restore)).
- **Without the tray icon**, closing the main window closes the Studio. Hiding to the tray only works while the icon exists.
- **Opening the Studio a second time** focuses the existing window instead of opening another one.
- **Old native window:** if it is still running and looking after the host, the Studio does not create the tray or the supervision, so there are never two icons or two supervisors. When the old window exits, the Studio takes over by itself.
- **Novo terminal** in the tray depends on the list of shells reported by the bridge; until the bridge is ready, the list is empty.
- The tray belongs to Windows and to the computer where the Studio runs. The remote Studio and the phone have no tray (see [Phone and remote access](Phone-and-remote-access)).

See also: [Persistent host and restore](Persistent-host-and-restore), [WSL](WSL), [Terminals and tabs](Terminals-and-tabs), [FAQ](FAQ).
