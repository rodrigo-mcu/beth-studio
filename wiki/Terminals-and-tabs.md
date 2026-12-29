# Terminals and tabs

Beth Studio organizes your terminals into tabs and splits, all with the mouse. Closing a tab or a view never ends the terminal: it keeps running in the [persistent host](Persistent-host-and-restore).

> Suggested screenshot: Studio window with the sidebar, the tab bar and two split terminals.

## How to use it

### Create a terminal (Nova aba)

1. Click **Nova aba** (New tab), the **+** button in the tab bar.
2. In **Novo terminal no Beth Studio** (New terminal in Beth Studio), choose the type: cmd, PowerShell, WSL, Git Bash and any others that appear in the list. **SSH…** and **Serial…** lead to the screens described in [SSH, serial and SFTP](SSH-serial-and-SFTP).
3. In **Pasta inicial (opcional)** (Starting folder (optional)), type the path or click **Procurar…** (Browse…).
4. In **Onde abrir no Beth Studio** (Where to open in Beth Studio), choose between **Como nova aba da janela do terminal em foco** (As a new tab in the focused terminal's window) and **Em janela nova do Beth Studio** (In a new Beth Studio window).
5. Optionally fill in **Nome da aba no web** (Tab name in the web UI).
6. Click **Criar terminal** (Create terminal).

For a tab with no terminal (where you drop terminals later), click **Aba vazia** (Empty tab) in the same dialog. You can also drop a dragged terminal on the **+** to open it in a new tab.

### Choose the folder with "Procurar…"

1. Choose the terminal type first. The field and the button only appear after that. If a terminal has focus, its folder is already filled in.
2. Click **Procurar…**. The Windows folder picker opens.
3. The chosen folder fills the field. For a WSL terminal, a folder on a drive becomes `/mnt/…`, and a folder inside the Linux distro becomes the Linux path.

In the Studio opened from a browser, **Procurar…** opens the page's own folder browser (see below).

### Splits

1. In the terminal header, click the **Dividir** (Split) button (it opens another terminal to the right, below, above or to the left). Or right-click the terminal and choose **Novo terminal à direita…** (New terminal to the right…), **Novo terminal abaixo…** (New terminal below…), **Novo terminal acima…** (New terminal above…) or **Novo terminal à esquerda…** (New terminal to the left…).
2. Choose the type. **Mesmo tipo deste** (Same type as this one) creates the new terminal with the same shell and the same folder.
3. To resize each part, drag the divider. Double-clicking the divider makes the sizes equal.

You can also drag a terminal by its header and drop it on another one. The edges split (**Dividir à esquerda** (Split left), **Dividir à direita** (Split right), **Dividir acima** (Split above), **Dividir abaixo** (Split below)) and the center swaps the two (**Trocar de lugar** (Swap places)).

### Organize a terminal

Right-click the terminal and choose **Organizar este terminal…** (Organize this terminal…). The menu has:

- **Mover para aba…** (Move to tab…) and **Abrir numa aba nova** (Open in a new tab).
- **Destacar em janela** (Detach into a window); see [Detached terminal](Detached-terminal).
- **Dividir ao lado com…** (Split beside with…) and **Dividir abaixo com…** (Split below with…), which join this terminal to another existing one.
- **Tirar de "nome da aba"** (Remove from "tab name"): the terminal leaves the tab and keeps running under **Não organizados** (Unorganized).
- **Encerrar terminal…** (End terminal…): asks for confirmation before ending the process.

### Rename, reorder and reopen tabs

1. Double-click a tab to rename it (**Enter** confirms, **Esc** cancels).
2. Right-click the tab to see **Renomear…** (Rename…), **Usar o nome do terminal** (Use the terminal's name), **Fechar aba** (Close tab) and **Reabrir aba fechada** (Reopen closed tab).
3. Drag a tab to reorder it.

Without a name of its own, a tab shows the title of the focused terminal (and follows its changes). With no live terminal, it shows "Aba N" (Tab N).

### Início tab

**Ctrl+Shift+H**, or **Início** (Home) in Nova aba, opens a tab with the PC, WSL, terminals and agents, recent warnings and AI usage. Click an agent to go to its terminal. The tab is not saved with the others.

### Sidebar and tool buttons

The sidebar lists your terminals. It has four views: **Minha organização** (My organization), **Como no Beth Studio** (As in Beth Studio), **Por tipo** (By type) and **Por pasta** (By folder). There is a search box at the top and type filters right below it.

The tool buttons sit in a row under the panel title: **SSH e Serial** (SSH and Serial), **Abrir arquivo** (Open file), **Novo arquivo** (New file), **Falar** (Speak), **Tarefas** (Tasks), **Banco de dados** (Database) and **Configurações** (Settings). **Buscar** (Search) is in the search box. With the panel collapsed, the buttons move to the tab bar; the ones that do not fit go into the **Mais ações** (More actions) menu. Use the collapse/show sidebar button to the left of the tab bar.

On Windows, **Configurações** can have its own window, for example on another monitor: click **Abrir em janela separada** (Open in a separate window) next to the close button, or double click the title bar. The Studio remembers the choice. **Voltar para dentro do Studio** (Back inside the Studio) returns to the box.

### All terminals

1. In the tab bar, click the grid button next to **+**.
2. The first row filters by state: **Todos** (All), **Em abas** (In tabs), **Sem aba** (No tab) and **Encerrados** (Ended). Clicking the selected state again goes back to **Todos**.
3. The second row filters by type. There is **Todos** and one button for each type that exists right now (WSL, PowerShell, cmd, Git Bash, SSH, Serial and the rest). PowerShell 5.1 and PowerShell 7 are grouped together, as in the sidebar. **Agentes** (Agents) appears when there is an agent. The order is the one set in Configurações, **Barra lateral** (Sidebar).
4. State, type and search all apply at once. The number on each button counts what the other filters let through: choosing WSL changes the count on **Em abas**, and choosing **Em abas** changes the count on WSL, without zeroing the selected button.
5. An ended terminal does not keep its type. It is counted in **Todos** and **Encerrados**, and does not appear under WSL, PowerShell or any other type.
6. If the combination finds nothing, the grid shows **Nenhum terminal encontrado** (No terminal found) and the **Limpar filtros** (Clear filters) button, which resets state, type and search.
7. The type chosen here does not change the sidebar filter, and vice versa.
8. On the phone, the grid view has the same two rows. A type the host does not classify yet (for example bash, zsh, fish or sh) goes under **Outros** (Others).

### Folder browser

The Studio opened from a browser uses an in-page folder browser for **Procurar…** and **Abrir arquivo**. The same browser appears as **Salvar como** (Save as) when saving a new text file.

1. Use the shortcuts on the left: **Pasta do usuário** (User folder), each drive and each WSL distro.
2. Click the segments of the path breadcrumb to go up. Click the empty space in the breadcrumb to type or paste a path.
3. Double-click a folder to enter it, or a file to open it.
4. **Criar uma pasta aqui** (Create a folder here) asks for the **Nome da pasta nova** (New folder name).

## Terminal indicators

- **"Agent waiting" dot.** A pulsing amber dot appears when an agent is waiting for your answer: on the tab, in the sidebar and, in the terminal header, as **aguardando** (waiting). The **x** next to it dismisses the alert. Typing in the terminal also clears it. In Configurações, **Terminais** (Terminals), you can turn on **Notificação do Windows** (Windows notification) and **Som** (Sound). See [Agents and voice](Agents-and-voice).
- **Ended terminal.** When the process ends, the terminal's spot shows "terminal encerrado" (terminal ended) with a **Remover** (Remove) button. If the terminal no longer exists in the host, the panel shows **Remover daqui** (Remove from here).
- **Repair view.** The circular-arrows button in the header rebuilds only that panel's screen in the Studio. It does not send `reset` or touch the host, so it is safe to use while an agent is running.
- **Reconnect.** If the Studio loses its connection to the local program, a banner "Sem conexão com o bethstudio-web" (No connection to bethstudio-web) appears with a **Reconectar agora** (Reconnect now) button. It also retries on its own. The terminals stay alive in the host.

## Details and limits

- **Closing does not end.** Closing a tab moves its terminals to **Não organizados**. Only **Encerrar terminal…** (with confirmation) ends the process.
- **Studio splits and host splits.** A split that exists only in Beth Studio keeps the column's size. To fit the terminal to the window, use **Separar no Beth Studio para ajustar à janela…** (Separate in Beth Studio to fit the window…), which pulls the panel out of the host split without ending anything.
- **Size.** The size buttons in the header toggle between **Ajustar à janela** (Fit to window) and **Manter tamanho do terminal** (Keep terminal size). In Configurações, **Terminais**, you set the default.
- **Studio in the browser.** Folders, files and native PC windows do not open remotely: the page's folder browser replaces the Windows picker. See [Phone and remote access](Phone-and-remote-access).
- **WSL.** A WSL terminal waits for the distro to respond before opening. See [WSL](WSL).

See also: [Themes and fonts](Themes-and-fonts), [Files, notes and clipboard](Files-notes-and-clipboard), [Tray and supervision](Tray-and-supervision).
