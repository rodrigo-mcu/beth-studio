# Project website

Static Beth Studio page in two languages. English is the default:

- `index.html`: English (served at `/`)
- `pt/index.html`: Brazilian Portuguese (served at `/pt/`)
- `en/index.html`: a small redirect to `/`, so old `/en/` links keep working
- `assets/style.css`: shared styles

No build, no dependencies, no external fonts or scripts, no trackers. You can open the files straight from disk.

## Publishing

The site is published on Cloudflare Pages from MCU's machine, by `publish-site.ps1` (see `RELEASING.md`).

- `versions.json`: the list the program reads in **Verificar atualização**. Written by `publish-site.ps1`; do not edit by hand.
- `_redirects`: the stable addresses `/download/windows`, `/download/windows-zip`, `/download/mac` and `/download/sha256sums`.
  Written by the same script. They only work on Cloudflare Pages.
- `404.html`: without it Cloudflare Pages answers every missing address with the home page.

The installers are not here: they are in `baixar.bethstudio.dev`, one folder per version. Check the pages before
publishing with `python tools/check-site.py`.

All internal links are relative, so they work both at the domain root and under a subpath.

## Screenshots (placeholders)

The page reserves fixed-ratio slots for real screenshots. While a file does not exist, a labeled diagram is shown; once the image loads, the diagram disappears. Just put the files in `assets/shots/`:

| File | Size/ratio | What to show |
|---|---|---|
| `hero-studio.webp` | 4:3 (1044x788) | Studio window with the sidebar, tabs and two split terminals (PowerShell and cmd) |
| `voz-configuracao.webp` | 4:3 (1044x788) | Configurações > Voz e IA (Settings > Voice and AI): microphone, "Testar tudo" (test everything), provider, model and transcription language |
| `tarefas.webp` | 4:3 (1044x788) | Task manager with CPU, memory, GPUs, disk and WSL2 in layers |
| `wsl-ubuntu.webp` | 4:3 (1044x788) | WSL terminal with Ubuntu open in the Windows terminal's folder |
| `grade-terminais.webp` | 4:3 (1044x788) | "Todos os terminais" (all terminals): grid with preview, search and filters |
| `colar-arquivo-windows.webp` | 4:3 (1044x788) | A file copied and pasted into the PowerShell terminal: the full path is pasted |
| `colar-arquivo-wsl.webp` | 1320x180 | The same file pasted into the WSL terminal: the path becomes /mnt/c/... (cropped to the terminal only) |
| `provedores-ia.webp` | 4:3 (1044x788) | Configurações > Provedores de IA (Settings > AI providers), with no keys saved |
| `persistencia.webp` | 4:3 (1044x788) | Terminal showing the same host Id before and after restarting the interface |
| `banco-consulta.webp` | 4:3 (1044x788) | Banco de dados (Database) window: SQL editor, results per statement and export (sample SQLite database) |
| `banco-confirmacao.webp` | 4:3 (1044x788) | Confirmation before changing the database, listing each statement |
| `banco-nova-conexao.webp` | 4:3 (1044x788) | New connection form (PostgreSQL, MySQL/MariaDB, SQL Server, SQLite) |
| `ssh-novo-host.webp` | 4:3 (1044x788) | New SSH host form (no real host) |
| `instalador-pergunta-host.webp` | 520x459 | The installer's question when updating over an existing install: "Não" (No) updates only the interface and keeps the host |
| `celular-lista.webp` | 412x713 | Phone page (opened on localhost, in a phone-sized window): list with "Esperando você" (waiting for you) at the top |
| `celular-conversa.webp` | 412x713 | Phone page: a terminal's conversation, quick keys and the microphone button |
| `agente-aguardando.webp` | 4:3 (1044x788) | Studio with the "aguardando" (waiting) notice on the terminal, in the sidebar and on the tab |
| `voz-celular.webp` | 9:19 (e.g. 900x1900) | (replaced by `celular-conversa.webp`) Phone web app with the dictated text in the message field |

Light/dark theme: follows the system and has a button in the header; the choice is stored in `localStorage` (the page works without it).

## How the screenshots were made

All of them come from a test Windows 11 PC with Beth Studio installed from the release, using neutral folders and prompts (`C:\demo\…`). Before publishing a new screenshot, check that it does not show a Windows user name, computer name, personal paths, passwords, or names of clients or of the company.
