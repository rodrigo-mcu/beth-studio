# Themes and fonts

Each terminal can have its own color theme, font and size. Terminals without their own settings use the default you set in Configurações (Settings). The Studio interface (sidebar, tabs, menus) has a separate theme.

> Suggested screenshot: "Aparência: tema, fonte e tamanho" panel open over a terminal, Tema tab, with favorites at the top.

## How to use

### Change a terminal's theme, font or size

1. In the terminal header, click **Aparência: tema, fonte e tamanho** (Appearance: theme, font and size; palette icon). A panel opens on the right with the **Tema** (Theme) and **Fonte** (Font) tabs.
2. On the **Tema** tab, hover over a theme to see the result (nothing is saved) and click to apply it to this terminal.
3. Use the search box (**Buscar tema…**, Search theme…) and the **Todos** (All), **Escuros** (Dark) and **Claros** (Light) filters, and the sources **Todas as origens** (All sources), **Beth Studio**, **VS Code** and **Gogh**.
4. On the **Fonte** tab, click a font to apply it. **Só monoespaçadas** (Monospaced only, ticked by default) or **Todas** (All). Each row shows sample text in that font.
5. Under **Tamanho** (Size), click **Automático** (Automatic) or use the decrease and increase buttons (5 to 48). Choose **Normal** or **Negrito** (Bold).
6. To close, click the palette button again or the panel's **x**.

The **Atualizar listas** (Refresh lists) button rereads the theme folders and the installed fonts, which is useful after installing a font or a theme.

### Font size right in the header

The terminal header has **A−** and **A+** to decrease and increase the font, and a middle button that shows the size. Clicking it returns to automatic size (fits the area). Ctrl with the mouse wheel also changes the size. A terminal's font size stays fixed only after you change it; the default is automatic.

### Favorites

1. Click the star next to a theme (**Favoritar tema**, Favorite theme) or a font (**Favoritar fonte**, Favorite font).
2. Favorites appear in their own section at the top of the list (**Favoritos** and **Favoritas**, Favorites) and in the pickers in Configurações.
3. Click the star again to remove it.

### Default theme, default font and default size

From a terminal's panel:

1. Choose the theme (or the font and size) you want.
2. Click **Usar como padrão** (Use as default) at the bottom of the tab. Terminals without their own theme start using that theme.
3. To return a terminal to the default, click **Voltar ao padrão** (Back to default).

From Configurações:

1. Open **Configurações** and, under **Aparência** (Appearance), go to **Terminais em geral** (Terminals in general).
2. Under **Tema padrão** (Default theme), **Fonte padrão** (Default font) and **Tamanho padrão** (Default size), click **Trocar…** (Change…), or use the size buttons.
3. **Padrão de fábrica** (Factory default) returns the default theme to the Studio's original.
4. The list below shows the terminals that have their own theme or font, each with **Voltar ao padrão**. **Aplicar o padrão a todos** (Apply the default to all) removes everyone's own settings (it asks for confirmation with **Sim, aplicar a todos**, Yes, apply to all).

### Interface theme

In **Configurações**, **Aparência**, **Tema da interface** (Interface theme) applies to the sidebar, tabs, headers, menus, search and panels. The options are **Escuro** (Dark), **Claro** (Light), **Azul-marinho** (Navy), **Seguir o tema dos terminais** (Follow the terminal theme) and **Escolher um tema…** (Choose a theme…, any theme in the catalog). Hover to preview.

### Terminal settings

In **Configurações**, **Terminais** (Terminals), you set:

- **Tamanho dos terminais** (Terminal size): **Ajustar à janela** (Fit to window) or **Manter tamanho do terminal** (Keep terminal size), as the default for terminals alone in their tab.
- **Avisos de agente aguardando** (Waiting agent alerts): **Notificação do Windows** (Windows notification) and **Som** (Sound).

## Where themes come from

- **Beth Studio**: three built-in themes (VS Code Light, VS Code Dark and the Windows Terminal dark theme).
- **Gogh**: each `.json` file in the `%APPDATA%\bethstudio\themes` folder. The Studio reads the themes in that folder.
- **VS Code**: the color themes of the installed extensions of VS Code, VS Code Insiders, Cursor and VSCodium, and the themes that ship with VS Code itself. The `terminal.*` keys are used; anything missing falls back to the editor colors.

## Mirroring between the Studio and the terminal

- **Colors for programs.** The theme you see in the Studio is sent to the host, so programs that ask for the background and text colors (Codex, Cursor and similar) get them right, light themes included.
- **Minimum contrast.** Text whose color is almost the same as the background is darkened or lightened until it is readable (minimum contrast 3:1). That way the white bold text of some agents stays visible on a light theme.
- **New terminal.** A new terminal (SSH or serial included) opens with the default terminal theme, if there is one; otherwise, with the interface theme. The theme chosen in a terminal wins and stays. Changing the interface theme later only recolors terminals without their own theme.

## Details and limits

- **Where it is saved.** Per-terminal settings and the defaults are in `web-settings.json` inside `%APPDATA%\bethstudio`. Favorites for known catalog themes are in `theme-favorites.json`; the inherited default theme is in `default-theme.json` (the Studio reads that file but does not write it).
- **Missing font.** If the chosen font does not exist on the computer, the panel says so and shows the font used instead.
- **Phone.** The [phone page](Phone-and-remote-access) has its own themes, saved on the device.
- **Detached terminal.** The [detached window](Detached-terminal) shows the same theme and the same font.

See also: [Terminals and tabs](Terminals-and-tabs), [FAQ](FAQ).
