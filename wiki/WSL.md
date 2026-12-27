# WSL

Beth Studio opens WSL terminals only after WSL is ready. This avoids terminals that close right after opening, or that land in the wrong folder when the distro is stopped.

## How it works

Before opening a WSL terminal, the Studio goes through four steps, always without opening windows and with a time limit per command (20 seconds):

1. **Waits for the distro to respond.** It asks Windows which distros are running (`wsl.exe -l --running -q`). If yours is not, it runs `wsl.exe -d <distro> --exec true` and retries at growing intervals for up to **60 seconds**. If the distro does not respond in that time, the terminal does not open and the Studio shows the reason ("a distro X não respondeu em 60 s", meaning distro X did not respond within 60 s).
2. **Runs the init command, if there is one** (optional, see below). It runs **once per WSL VM boot**.
3. **Waits for the folder to exist.** If the terminal should open in a Linux folder, the Studio tests `wsl.exe -d <distro> --exec test -d <folder>` every second for up to **30 seconds**. This covers folders on mounts (for example `/mnt/d/...`) that take a while to appear.
4. **Opens the terminal** with `wsl.exe -d <distro> --cd <folder>`. The Linux folder goes in `--cd` (not as a Windows working directory) and the distro goes in `-d`. Without a folder, it opens in the distro's home folder.

**Fallback to home.** If the folder does not appear within 30 seconds, the terminal opens in the distro's home folder, never in `/` and never in a Windows folder. When restoring after a crash, the final summary says: "A pasta … ainda não existia; o terminal abriu na pasta inicial." (The folder … did not exist yet; the terminal opened in the home folder.)

The same care applies in two places:

- **New WSL terminal** (the interface's new terminal menu and the tray's **Novo terminal** (New terminal) item).
- **Restoring** terminals after a host crash (see [Persistent host and restore](Persistent-host-and-restore)). In that case the wait for the distro runs once for each distro involved, and terminals are recreated up to 3 at a time.

During a restore, the banner at the top of the Studio shows "Aguardando o WSL (Debian)…" (Waiting for WSL (Debian)…) while the distro starts.

> Suggested screenshot: the "Aguardando o WSL (Debian)…" banner at the top of the Studio.

### Per-distro init command

Some distros need a command after they start (starting services, mounting a disk). You set it in `%APPDATA%\bethstudio\wsl-distros.json`:

```json
{
  "Debian": { "init": "service ssh start", "user": "root", "timeout_sec": 60 }
}
```

- `init`: the command, run with `sh -c` inside the distro.
- `user`: the user who runs it. If missing, `root` is used.
- `timeout_sec`: the maximum time. If missing or zero, 60 seconds is used.
- The distro name is compared case-insensitively.

How the Studio knows "once per boot": it reads the distro's `/proc/sys/kernel/random/boot_id` and records which boot the command already ran in. After a `wsl --shutdown`, the identifier changes and the command runs again. If the command fails, the Studio logs the warning and does not repeat it for every terminal.

## How to use it

1. Open the interface's new terminal menu (or the tray's **Novo terminal** item) and choose WSL or a named distro.
2. If the distro was stopped, wait: the terminal appears when it responds. You do not need to open the distro first.
3. For an init command, create or edit `%APPDATA%\bethstudio\wsl-distros.json` using the format above. The file is read when the Studio starts; reopen the Studio after changing it.

**Configurações → WSL2** shows each distro as stopped, starting, running or stuck, with memory and disks, and can start, stop or restart it. Stopping and restarting ask first and say how many WSL terminals will close. Reading the state never starts a stopped distro. The memory limit of WSL is in **Configurações → Terminais → Memória do WSL**.

If WSL falls while the Studio is open, a banner offers **Reabrir** (Reopen) for the terminals that closed. The paired phone shows the same question.

## Limits and behaviors to know

- **A distro that does not start within 60 seconds** (5 minutes if Windows started less than 10 minutes ago): for a new terminal, the reason appears as an error. During a restore, the other terminals open and the banner offers **Tentar de novo** (Try again) or **Desistir** (Give up); the WSL terminals stay saved.
- **A folder that does not appear within 30 seconds:** the terminal opens in the distro's home. For an empty folder or `~`, the Studio does not wait at all.
- **A failing init command:** becomes a warning (in the restore summary) and the terminal opens anyway.
- **An invalid `wsl-distros.json`** is ignored, with a line in the Studio log. The file accepts a UTF-8 BOM (Notepad and Windows PowerShell 5.1 write one).
- **Distro names:** only letters, digits, dot, underscore and hyphen, up to 64 characters. Other names are rejected.
- **A Windows folder in a WSL shell** remains a Windows working directory; only Linux folders (starting with `/`, or `~`) become `--cd`.
- **An old bridge** ignores the distro field without an error.
- There is no screen for editing `wsl-distros.json`; you edit the file by hand.

See also: [Persistent host and restore](Persistent-host-and-restore), [Terminals and tabs](Terminals-and-tabs), [System monitor](System-monitor), [FAQ](FAQ).
