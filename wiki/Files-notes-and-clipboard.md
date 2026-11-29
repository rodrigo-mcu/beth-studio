# Files, notes and clipboard

The Studio has a panel for reading and editing text and Markdown files, a notepad that saves on its own, and ways to bring text, images and files into the terminal (for example, for an agent). It also copies the terminal history and opens clickable links.

> Suggested screenshot: file panel open over the Studio, showing a rendered `.md` and the list of notes.

## How to use

### Tab folder

The panel button on the right of the tab bar opens a column for the active tab only. It shows the folder of the focused terminal in that tab: the file tree and, under **Mudanças** (Changes), the git state of that folder (branch and modified, new and deleted files). Opening it in one tab does not open it in the others; going back to the tab finds the column as you left it. Clicking a text or image file opens the file panel. The list refreshes on its own every few seconds, so a file an agent writes to that folder shows up there.

### Open a file

1. Click **Abrir arquivo** (Open file), in the sidebar or, with the sidebar collapsed, in the tab bar.
2. Pick the file in the Windows dialog. It opens in the folder of the focused terminal.
3. The panel opens with the content. It accepts `.md`, `.markdown`, `.txt`, `.log` and images (png, jpg, gif, webp, bmp, svg).

In the Studio opened from a browser, the dialog is the page's own [folder browser](Terminals-and-tabs), titled **Abrir arquivo**.

### Edit and save

1. Click **Editar este arquivo** (Edit this file, pencil icon). It works only for text of reasonable size; a file that is too large shows only its beginning and suggests the default editor.
2. Edit and click **Salvar** (Save), or press Ctrl+S. The file is written in place, keeping its line endings and symbolic links.
3. To stop, click **Parar de editar** (Stop editing).

In Markdown, the **Ver o fonte (editar)** (View source (edit)) / **Ver formatado** (View rendered) button switches between the source text and the rendered version. The rendered version shows text that is not saved yet.

Safeguards:

- Closing, or opening another file, with unsaved changes asks first (**Fechar assim mesmo?** (Close anyway?) / **Parar de editar assim mesmo?** (Stop editing anyway?)).
- If the file changed on disk after you opened it (another program or an agent saved it), the panel warns you before overwriting.

Other panel buttons: **Copiar tudo** (Copy all), **Copiar a seleção** (Copy selection), **Selecionar tudo no painel** (Select all in panel), **Salvar uma cópia como…** (Save a copy as…), **Abrir com o editor padrão do Windows** (Open with the Windows default editor), **Mostrar na pasta (Explorer)** (Show in folder), **Copiar o caminho** (Copy path), **Quebra de linha** (Word wrap), plus font size and image zoom buttons (**Ajustar ao painel** (Fit to panel), **Tamanho real (100%)** (Actual size)). There is also a right-click menu with **Recortar** (Cut), **Copiar** (Copy), **Colar** (Paste) and **Selecionar tudo** (Select all).

### New file

1. Click **Novo arquivo** (New file). The editor opens blank, titled "Sem título" (Untitled).
2. Write. Saving is optional.
3. To keep it in a file, click **Salvar** (or Ctrl+S). Choose the folder and the name (**Salvar como**, Save as). The name ends in `.md` or `.txt`, and it never overwrites an existing file. After saving, you keep editing the saved file.
4. Closing an untitled text asks nothing. The next time you click **Novo arquivo**, you see "Você fechou um texto sem salvar…" (You closed a text without saving…) with **Recuperar** (Recover) and **Esquecer** (Forget).

Inside the panel of an open file, the **Novo arquivo de texto nesta pasta** (New text file in this folder) button creates a new text in the same folder.

### Notes

What you write in **Novo arquivo** is saved on its own as a note.

1. Type. The note is saved 1.5 seconds after the last keystroke and again when you close it.
2. Click **Mostrar a lista de notas** (Show the list of notes, notebook icon in the panel title). The list shows the title (first line), date and time.
3. Click a note to open it and keep editing. **Nova nota em branco** (New blank note, **+**) starts another.
4. To delete, click the trash icon on the row and confirm in **Apagar esta nota?** (Delete this note?).

Each note is a `.md` file named after its creation time (`YYYY-MM-DD_HH-MM-SS.md`) in `%APPDATA%\bethstudio\notes`. Opening another note or file saves the current one first. If saving fails, the text still goes to **Recuperar**.

### Panel window

The panel floats over the Studio and behaves like a window.

1. Drag the title bar to move it.
2. Drag any edge or corner to resize it.
3. Double-click the title (or use **Maximizar o painel**, Maximize the panel) to maximize. **Restaurar o tamanho do painel** (Restore panel size) brings it back.
4. **Encostar na esquerda (altura toda)** (Dock left, full height) and **Encostar na direita (altura toda)** (Dock right, full height) pin the panel to one side.
5. **Fechar (Esc)** (Close) closes it.

Position and size are remembered. If the app window shrinks, the panel moves back inside it.

### Paste into the terminal

Use **Colar no terminal** (Paste into terminal) in the header, **Colar** in the right-click menu, or Ctrl+V (Shift+Insert also works).

- **File copied in Explorer** (PDF, video, anything): the Studio copies the file to `C:\tmp\bethstudio\clipboard-images` (or `%TEMP%\bethstudio\clipboard-images` if `C:\tmp` does not exist) and pastes the path into the terminal. Images arrive as `![image](path)`; other files arrive as the path, in quotes if it has a space.
- **Image on the clipboard** (Print Screen, "copy image"): saved as a file and pasted the same way.
- **Text**: pasted normally. If the system does not allow reading the clipboard, **Colar no terminal** opens with a box where you paste the text and click **Enviar** (Send).
- **Dropping a file on the terminal**: an image becomes a file and other files become a copy; the path goes to the terminal. Drop up to 5 files at a time, up to 25 MB each.
- **WSL terminal**: the path is rewritten from `C:\…` to `/mnt/c/…`.

### Copy and save the history

Right-click the terminal:

- **Copiar histórico** (Copy history) copies the whole history (scrollback).
- **Salvar histórico…** (Save history…) writes it to a file.
- **Copiar print do terminal** (Copy terminal screenshot) and **Salvar print…** (Save screenshot…) make an image of what is on screen.
- **Copiar** (Copy) copies the selection (Ctrl+C with text selected, or Ctrl+Shift+C, also copies).

### Clickable links

Links and paths in terminal output are underlined. On hover, a tooltip says what clicking does.

- `http` and `https` links open in the default browser, never inside the Studio.
- Paths to `.md`, `.txt`, `.log` and images open in the file panel, relative to the terminal's folder (WSL included).
- Any other file that exists (PDF, document, spreadsheet, archive and the rest) opens in the Windows default program.
- Programs and scripts (`.exe`, `.bat`, `.cmd`, `.ps1`, `.lnk`, `.js`, `.vbs`, `.msi`, `.scr` and similar) are not run: clicking shows the file in its folder.
- Hyperlinks the program itself sends (OSC 8) go to their real target, not the text shown. A short text such as "here" opens the actual URL.
- With a full-screen program that uses the mouse, a plain click still goes to the program. The tooltip then says **Ctrl+clique para abrir** (Ctrl+click to open). Hold Ctrl and click the link.

## Details and limits

- **Explorer copy limit.** Up to 8 files at a time. A folder, or a file over 2 GB, pastes the original path instead of a copy. Non-ASCII letters in the copied name become `_`.
- **Studio in a browser.** The remote Studio does not read the PC clipboard. The folder browser replaces the Windows dialogs, and **Salvar uma cópia como…** downloads the file. See [Phone and remote access](Phone-and-remote-access).
- **Read-only.** In read-only mode, pasting is disabled.
- **Privacy.** Pasted files stay in a local temporary folder. See [Security and privacy](Security-and-privacy).

See also: [Terminals and tabs](Terminals-and-tabs), [Agents and voice](Agents-and-voice), [Themes and fonts](Themes-and-fonts).
