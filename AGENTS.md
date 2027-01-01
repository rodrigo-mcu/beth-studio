# Agent Notes

Last major update: 2026-10-03 (Phase B: the native window is gone).

This file records the current operational rules for agents working on this
workspace. Read this before changing or testing the project.

## Open source, and what stays out (Rodrigo, 2027-01-01)

Everything here is open source under the MIT License: the PC program, the phone
web page and the iOS and Android app.

- This repository is public on GitHub, `rodrigo-mcu/beth-studio`. MCU's Git
  server (`gitea`) has a copy. Whatever is committed will be read by anyone,
  history included: no server names, private addresses, paths of our machines,
  account ids, customer names, prices under study or business plans.
- Free: the PC program and the phone web page. Paid: only the ready-made app in
  the stores (a subscription). Whoever wants to can build their own app
  (`bethstudio-mobile/README.md`); never block that.
- Installers and updates are published on `bethstudio.dev` with
  `publish-site.ps1` (`RELEASING.md`).
- New dependencies: MIT, BSD, Apache-2.0 and similar only
  (`docs/LICENSE-NOTES.md`). The WezTerm credits stay in `NOTICE.md` and
  `upstream-wezterm/`.

## Project Shape

- The product name is **Beth Studio** (named for Elizabeth). It is more than a terminal: the Studio and the phone page are one product. The native window (`bethterm-gui.exe`, crate `wezterm-gui`) was removed in Phase B (see `docs/HISTORY.md`). The program files on disk are `bethstudio.exe`, `bethstudio-host.exe`, and `bethstudio-web.exe` (renamed from `bethterm*` in patch 0199).
- The real Rust workspace is `upstream-wezterm/`.
- **`bethstudio-web/`** (Go + React, WebView2) is **Beth Studio**: a
  separate UI for the same terminals, reached through `bethstudio cli bridge`
  (`upstream-wezterm/patches/0171-cli-bridge.md` onward). It is now the
  only interface. The Studio **supervises the
  host**: it starts `bethstudio-host.exe` when none runs, restarts it after a
  crash (at most 3 times in 10 minutes), owns the tray icon, and hides to
  the tray when its window is closed. It still **never stops the host on
  its own**: only the tray entry "Encerrar tudo", after the user confirms in
  a dialog, asks the host to quit. After a host crash it restores the
  terminals. See
  `docs/superpowers/specs/2026-10-03-studio-supervisor-design.md` and
  `bethstudio-web/README.md`.
- **`bethstudio-mobile/`** (Expo/TypeScript) is the iOS and Android app, open
  source like the rest: a shell around the phone web page plus native recording,
  a persistent send queue, secure storage and the first native screens
  (`bethstudio-mobile/docs/ARQUITETURA.md`, rules in `bethstudio-mobile/AGENTS.md`).
  The phone web page is free and stays complete: separate build
  `bethstudio-web/frontend/phone.html`, `src/phone/`, output `dist/phone`
  (never the Studio page), plus the Linux program
  `bethstudio-web/cmd/bethstudio-proxy`. Do not take a feature away from the
  page because the app has it. See
  `docs/superpowers/specs/2026-09-27-celular-remoto-design.md`. Pure code both
  use lives in `bethstudio-web/frontend/src/shared/`; the app keeps a copy
  (`npm run sync:shared`; a test fails when it is old).
- The end-user binaries are `bethstudio.exe` (CLI and `cli bridge`),
  `bethstudio-host.exe`, and `bethstudio-web.exe` (Cargo packages `wezterm` and
  `wezterm-mux-server`, plus the Go Studio). The placeholder crate in
  `upstream-wezterm/wezterminator/` is not what users launch.
  `bethstudio-host.exe` owns the PTYs; Beth Studio attaches to it. Do not
  kill a running host unless the user asks.
- The host may also have an installed WezTerm at `C:\Program Files\WezTerm`.
  Do not use plain `wezterm` from PATH when testing this fork.
- Existing upstream files may be changed only as documented patches. Every
  such change must be recorded in `upstream-wezterm/PATCHES.md` and a matching
  `upstream-wezterm/patches/NNNN-*.md` file.
- The delta crate is still named `wtinator`. Do not mass-rename it.

## Feature catalog

User-facing features are listed in `FEATURES.md`. When you add, change, or
remove one, update that file in the same change and set its `Atualizado`
date. The same rule is in `.cursor/rules/features-catalog.mdc`. Bugfixes
and internal refactors do not belong there. Patch notes stay in
`upstream-wezterm/PATCHES.md`.

## Working together (Windows, Mac and the look of the product)

Follow the "Working together" section of `CONTRIBUTING.md`. In short, for
agents:

- Keep both platforms working: platform behavior goes behind a check, and
  the other platform's path stays as it was.
- Before saying a change is pushed or done, run `pnpm build` and `pnpm test`
  in `bethstudio-web/frontend` and `go test ./...` in `bethstudio-web`, then
  report the result of the `CI` run of the commit. If you touched
  `bethstudio-mobile/` or `frontend/src/shared/`, also run `npm run verify` in
  `bethstudio-mobile`.
- **Design rule (firm, see "Design rule" in `CONTRIBUTING.md`).** The
  original design of Beth Studio is the default and does not change as
  part of other work: neither its look (themes, colors, fonts, logo,
  sidebar, tab bar, margins, glass/Acrylic/vibrancy, default view) nor its
  behavior (where things open, floating window or side panel, what a click
  or shortcut does, what is on by default, a feature taken away). A
  different design goes in as a named design (theme, style or mode, for
  example "Mac" or "Modo Brian") chosen in Configurações, off by default,
  in its own commit (`Visual:` for looks). Changing the original is
  Rodrigo's decision: propose it and ask. When asked to "improve the
  design" or "make it look like the Mac", deliver it as a named design.
- If `frontend/tests/identity.test.ts` or `TestIdentityDefaultsStayClassic`
  fails, the change touched the default look: make it an option instead.

## Secrets and signing (firm rule, 2026-11-28)

Signing material and secrets never enter this repository or GitHub, not even
as GitHub Actions secrets: certificates (`.p12`, `.pfx`, `.cer`), private keys
(`.p8`, `.pem`, `.key`), provisioning profiles, API keys and tokens
(Cloudflare, GitHub, Apple, AI providers), passwords, and IDs that are only
useful with them. Rodrigo's rule: "essas coisas sobre assinaturas não podem
entrar no github e as chaves também não podem".

- **macOS:** CI builds an unsigned `.dmg`. The signed and notarized one is made
  only on MCU's Mac with `sign-bethstudio-macos.sh`, in a logged-in desktop
  session. The Developer ID certificate stays in that Mac's login keychain;
  the notarization key is in `~/credenciais-apple/` (mode 600). The script
  refuses a key path inside the repository.
- **Windows:** same rule for any code-signing certificate, if one is added.
- **Where credentials live:** MCU's private credentials repository and the
  machines that sign. Never copy them into this tree, a commit message, an
  issue, a log, the wiki or a test fixture. Tests use obviously fake values.
- **Guards:** `.gitignore` blocks the file types; `tools/git-hooks/pre-commit`
  blocks them and key/token patterns (enable once per clone with
  `git config core.hooksPath tools/git-hooks`); the `secrets` job in
  `ci.yml` runs gitleaks over the whole history. A finding that is a fake test
  value goes in `.gitleaksignore` only after a person checks it.
- If a secret is ever pushed: revoke it at the provider first, then clean the
  history. Deleting the file is not enough.

## Live Terminals Rule (2026-09-23)

The user's terminals, agents, and WSL sessions live in the running
`bethstudio-host.exe`. Stopping it loses them. On 2026-09-23 a host was
stopped while an agent was installing a build, and the user had not
asked for it.

- Do not install to `C:\Users\Public\BethStudio`, run `BethStudio-Setup.exe`,
  or run `install-bethstudio-release.ps1` while a `bethstudio-host.exe` from
  that folder is running, unless the user explicitly says to do it now.
- Never set the `Local\BethStudioHostQuit*` events, never `taskkill` /
  `Stop-Process` a `bethstudio-host.exe` or `bethstudio-web.exe` you did not
  start, and never tick "Encerrar tudo" in the setup on the user's
  behalf.
- Test in isolation: start the build from `target\release` with
  `APPDATA` pointed at a short temp folder (the socket path must stay
  under 108 characters) and stop only the processes you started.
- To test the Studio supervisor, set `BETHSTUDIO_HOST_ID=<unique id>` (a
  separate mutex, quit event and files, so the real host is never seen) and
  `BETHSTUDIO_IGNORE_GUI=1` (set by the tests only). Never run the supervisor tests without an id.
- `%APPDATA%\bethstudio\host-life.log` records every start, stop, pane
  open/close, and who asked for a stop (patch 0168). Read it before
  guessing why a terminal disappeared. A stop with
  `requester UNKNOWN` came from outside BethStudio.

## Reopening terminals (2026-12-15)

To reopen terminals that closed (the WSL fell, the host restarted, a list was
kept), or to put saved tabs or terminal names back, use the command, never
the Studio's HTTP API:

```cmd
bethstudio-tool.exe restaurar listar
bethstudio-tool.exe restaurar terminais --queda --lote 4 --quem "agente X"
bethstudio-tool.exe restaurar terminais --arquivo C:\caminho\receita.json --simular
bethstudio-tool.exe restaurar abas --layout <id do listar>
bethstudio-tool.exe restaurar nomes --queda
```

(`bethstudio-tool.exe restaurar ajuda` shows everything.) It talks to the
running Studio through a local named pipe that only the same Windows user can
open, and every request is logged with the caller's PID. From WSL, run the
same `.exe` through interop.

- **Never take the session token from the WebView2 profile, history, cookies
  or the page URL** to call `/api/...`. On 2026-12-15 an agent did that to
  reopen ~35 terminals; Rodrigo does not want it. If the command cannot do
  what is needed, stop and ask.
- Do not reopen terminals in Rodrigo's Studio unless he asked for it. Try
  `--simular` first.
- Never stop, restart or shut down the real WSL (`wsl --shutdown`,
  `wsl --terminate`, `wsl -t`) to test anything: it closes every WSL terminal
  of the user. Simulate WSL states with a fake runner in tests.
- Do not edit `web-settings.json` or `pane-specs.json` by hand while the
  Studio runs: it rewrites them. Use `restaurar nomes` for names.

## Architecture: one host (patch 0167)

One `bethstudio-host.exe` owns every PTY; Beth Studio and its single tray
icon attach to it. Patch 0159 (one host per window) was reverted by
0167 after it caused duplicated tabs, collapsed splits, hosts left
running, and a window that closed when a host was slow. Do not bring it
back without a new, tested design.

## Default Run Rule

Default daily launch:

```cmd
run-bethstudio.cmd
```

That is the same as `run-bethstudio-release.cmd`: it starts
`bethstudio-web.exe` (Beth Studio) from `bethstudio-web\`, which supervises the
host and owns the tray icon. Build it first with
`powershell -File bethstudio-web\build.ps1`.

`run-bethstudio-debug.cmd` is only for traces: it sets `WEZTERM_LOG=debug`.

Do not copy over a running installed copy, and do not kill a
`bethstudio-web.exe` or `bethstudio-host.exe` the user is using unless they
explicitly ask.

## Windows Build Commands

From `upstream-wezterm/`, use the Windows PATH that has worked on this machine:

```powershell
$env:PATH='C:\Strawberry\perl\bin;C:\Program Files\Microsoft Visual Studio\2022\Community\VC\Tools\MSVC\14.29.30133\bin\HostX64\x64;' + $env:PATH
cargo +nightly check -p wezterm -p wezterm-mux-server
cargo +nightly build --release -p wezterm -p wezterm-mux-server
cargo +nightly test -p wtinator
```

Build `wezterm` (`bethstudio.exe`) and `wezterm-mux-server`
(`bethstudio-host.exe`). Then, from the repository root,
`powershell -File bethstudio-web\build.ps1` builds the Studio and
`pack-bethstudio-setup.ps1` builds the installer. Updating only the CLI binary
is not enough for host behavior changes.
