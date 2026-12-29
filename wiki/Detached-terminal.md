# Detached terminal

A terminal or an SSH session can leave the tabs and become a native Windows window with its own title bar. It can sit on another monitor. It is the same terminal, with the same content and the same theme.

> Suggested screenshot: a detached terminal window on a second monitor, next to the Studio.

## How to use it

### Detach

1. In the terminal header, click the **Destacar em janela (o terminal continua rodando)** (Detach into a window (the terminal keeps running)) button.
2. Or right-click the terminal, choose **Organizar este terminal…** (Organize this terminal…) and then **Destacar em janela** (Detach into a window).
3. A new window opens with the terminal. Drag its title bar to another monitor if you like.

The terminal leaves the tab it was in. If the tab becomes empty, it is closed.

### Back into the tabs

You have two ways:

- Click **Encaixar de volta no Beth Studio** (Dock back into Beth Studio) in the window's title bar. The terminal goes into the Studio's active tab.
- Drag the window's title bar onto the Studio's tab bar and drop it. When you hover over a tab or over the **+**, the drop zone lights up. Dropping on a tab puts the terminal in it; dropping on the **+** or on empty space in the bar creates a new tab.

After docking, the detached window closes by itself. If the drop is not valid (for example, outside the tab bar), the window stays open.

### Close the window

Click the window's close button (its tooltip says "Fechar a janela (o terminal continua rodando)" (Close the window (the terminal keeps running))). The terminal keeps running in the host and goes back to the terminal list, under **Não organizados** (Unorganized). To really end the process, use **Encerrar terminal…** (End terminal…) in the Studio.

## Settings in their own window

Windows only, off by default. **Abrir em janela separada** (Open in a separate window), next to the close button of Settings, or a double click on its title bar, moves Settings to a Windows window of its own, in the same section. From then on the Settings button and shortcut open that window, until you click **Voltar para dentro do Studio** (Back inside the Studio). The window remembers its size and position, closing it does not close the Studio, and a change made in one window shows in the other. It uses two more processes while open.

## Details and limits

- **Same look.** The window uses the same server and host as the Studio, the interface theme, and the terminal's theme and font. Changes made in **Aparência: tema, fonte e tamanho** (Appearance: theme, font and size) apply in both places. See [Themes and fonts](Themes-and-fonts).
- **One window per terminal.** Asking to detach a terminal that already has a window just brings the existing window to the front. Clicking that terminal in the sidebar does the same.
- **PC only.** The Studio opened from a browser and the [phone page](Phone-and-remote-access) do not detach terminals: the route answers that the detached window exists only on the computer. In read-only mode the button is not available either.
- **Its own window, its own process.** Each window is a `bethstudio-web.exe --term <number>` process that connects to the Studio that opened it. If the Studio closes or crashes, the detached window closes with it, but the terminal stays in the host.
- **It shows in the taskbar** as a separate window, with its own identifier per terminal.
- **SSH.** A detached SSH session behaves like any terminal. The file window (SFTP) is a different window; see [SSH, serial and SFTP](SSH-serial-and-SFTP).
- The window's initial size is 900 x 600 pixels.

See also: [Terminals and tabs](Terminals-and-tabs), [Persistent host and restore](Persistent-host-and-restore).
