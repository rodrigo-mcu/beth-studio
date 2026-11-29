# FAQ

Short answers to the most common questions. Each answer points to the page with the details.

## What happens if I close the Studio?

The terminals keep running. When you close the main window, the Studio hides in the tray and its icon stays by the clock. **Sair da bandeja** (Exit the tray) closes the Studio and leaves the host and the terminals running. Closing a tab in the Studio does not end the terminal either: only **Encerrar terminal…** (End terminal…), with confirmation, does that. See [Tray and supervision](Tray-and-supervision).

## What happens if the host crashes?

The Studio notices and restarts the host, at most 3 times in 10 minutes. Beyond that, it shows the **Host indisponível** (Host unavailable) notice with the **Tentar de novo** (Try again) button. After a crash, the Studio recreates the terminals from a recipe (shell, folder, WSL distro, saved SSH host or serial port). This only happens when the new host is a different process, is empty, and the recipe is less than 7 days old. What was running inside the terminals (programs, agents) does not come back: the terminal is recreated, not resumed. See [Persistent host and restore](Persistent-host-and-restore).

## How do I really shut everything down?

From the tray, with **Encerrar tudo** (Shut everything down). The Studio asks first and tells you how many terminals will be closed. It is the only way Beth Studio stops the host. The installer has a similar option, **Encerrar tudo antes de instalar** (Shut everything down before installing), which also asks for confirmation.

## Can I use it on macOS or Linux?

Not yet. Beth Studio only runs on Windows: it uses ConPTY, WebView2, the Windows tray and a Win32 installer. The upstream WezTerm is cross-platform, but Beth Studio has not been ported. There are plans to port it to **Linux** and **macOS** (without WSL, which only exists on Windows), but with no date and no commitment to deliver. The planned order is Linux first, with the interface opened in a browser, and then macOS, which also requires Apple signing and notarization. What still has to be replaced: the window (WebView2), the terminals on the Go side (ConPTY for a regular PTY), the password vault (DPAPI), the tray, start with the system, the clipboard and the folder picker, plus the installers. The persistent host, the web interface and the phone page are already portable in principle. Want to help? Open an issue before sending code. The only Linux program is `bethstudio-proxy`, the optional relay for phone access (see [Phone and remote access](Phone-and-remote-access)).

## Is there a native window?

Not anymore. The native WezTerm window was removed (patch 0198). The Studio is the only interface. The `start`, `ssh`, `serial` and `connect` subcommands of `bethstudio.exe` answer with a message asking you to open Beth Studio. See [Relationship with WezTerm](Relationship-with-WezTerm).

## Where is my data stored?

In `%APPDATA%\bethstudio\`: session, downloaded themes, favorites, Studio settings, notes and the terminal recipe. The Studio log is in `%LOCALAPPDATA%\bethstudio-web\bethstudio-web.log`. AI provider keys are encrypted with DPAPI in `secrets.dat`. The programs live only in the installation folder. See [Installation](Installation).

## Does it work offline?

Yes, for local use: terminals, tabs, notes, the editor and themes already saved in the themes folder do not need the internet. Only the features that by nature leave the machine need a network: voice and AI (with the provider you choose), SSH connections and remote databases, phone access, and **Verificar atualização** (Check for update) when you click that button. The Studio does not query GitHub on its own. See [Installation](Installation) and [Security and privacy](Security-and-privacy).

## Does Beth Studio send data about me?

No. The project has no telemetry, crash reports or statistics, and uses no third-party analytics SDKs. The network calls it makes are the ones you trigger, such as using voice and AI, or **Verificar atualização** in Configurações → Sobre (Settings → About), which is an anonymous request to GitHub, with no account. See [Security and privacy](Security-and-privacy).

## Is it safe to open it from my phone?

Access is optional and off by default. Nothing leaves your computer until you set up the relay (`bethstudio-proxy`) on a Linux server of your own, or turn on the phone-through-Cloudflare option. The local Studio listens only on the local interface (loopback), on a random port, and requires a token on every request. The phone has its own page, behind a password, that only reads agents and sends text or audio. Database, SSH and files stay in the Studio window. The full Studio in a browser is another option, off by default: it asks for a password and a 6-digit code (authenticator app), ends the session after 12 hours of inactivity and after 7 days at most, limits wrong attempts, and logs sign-ins and failures in `remote-access.log`. A misconfigured relay or an exposed server is still your risk. Read [Phone and remote access](Phone-and-remote-access) and [Security and privacy](Security-and-privacy).

## Do I need to install WebView2?

Windows 11 and current Windows 10 already have the WebView2 Runtime. If it is missing, the Studio shows a message asking you to install the Microsoft Edge WebView2 Runtime. See [Installation](Installation).

## Can I update without losing my terminals?

Yes. The installer only replaces the host when you tell it to. While the host is running, the new executable is saved as `bethstudio-host.exe.new` and takes effect the next time the host starts. If the host changed and terminals are open, the installer asks whether you want to close them or update only the interface. See [Installation](Installation).

## Can I use my `wezterm.lua`?

Yes. Beth Studio reads `wezterm.lua` (or `.wezterm.lua`) unchanged. Its own options go in a `wtinator = { ... }` table, the crate's historical name. Most features work with the mouse and need no configuration. See [Terminals and tabs](Terminals-and-tabs).

## Can I run Beth Studio alongside an installed WezTerm?

Beth Studio uses executables with their own names (`bethstudio*.exe`) and its own data folder (`%APPDATA%\bethstudio`). A WezTerm installation in `C:\Program Files\WezTerm` is not used by it. When testing Beth Studio from the command line, call `bethstudio.exe`, not the `wezterm` on your `PATH`.

## Is Beth Studio just WezTerm with another name?

No. It is a derivative of WezTerm: it reuses the terminal engine, the multiplexer and the host, but has its own interface and a series of documented changes. Everything is in [Relationship with WezTerm](Relationship-with-WezTerm). WezTerm is MIT, and so is Beth Studio.

## How do I report a bug or a security issue?

- **Regular bug:** open an issue in the GitHub repository. For something larger, open the issue before sending a pull request. Include the steps to reproduce and the version. If a terminal disappeared, attach the relevant lines from `%APPDATA%\bethstudio\host-life.log`.
- **A bug in the WezTerm core** that also exists there: report it at [wezterm/wezterm](https://github.com/wezterm/wezterm).
- **Security issue:** do not open a public issue. Use GitHub's private vulnerability reporting (Security, Advisories, Report a vulnerability). The project aims to respond within 3 business days.

See also [Build from source](Build-from-source) if you want to contribute a fix.
