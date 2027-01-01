# Relationship with WezTerm

Beth Studio started as a fork of [WezTerm](https://github.com/wezterm/wezterm) (Wez Furlong and contributors, MIT license). The terminal engine, the multiplexer and the host come from there. The interface is new.

Beth Studio is an independent project. It is not affiliated with or endorsed by Wez Furlong or the WezTerm project.

## Where it came from

WezTerm already has tabs, splits, a multiplexer, SSH, GPU rendering and Lua configuration. What it does not do by default is treat the mouse as the main way to work on Windows: tabs, splits, themes and fonts are things you configure or bind to keys. Beth Studio kept the engine and added a Windows workflow that works without a configuration file. The full story is in `docs/HISTORY.md`.

Beth Studio still reads your `wezterm.lua` unchanged. Its own options go in a `wtinator = { ... }` table, the historical name of the delta crate.

## What changed

- **Native window removed (patch 0198).** The Studio (Go + React in WebView2) became the only interface. The GUI (`wezterm-gui`), the windowing layer, the fonts, the vendored C libraries and the old settings app were removed. The host and the bridge stayed.
- **Names (patch 0199).** The technical name `bethterm` became `bethstudio`: `bethstudio.exe`, `bethstudio-host.exe`, `bethstudio-web.exe`, `bethstudio-tool.exe` and `BethStudio-Setup.exe`. The Cargo packages (`wezterm`, `wezterm-mux-server`) and the `wtinator` crate were not renamed.
- **Persistent host.** The terminals live in `bethstudio-host.exe`. Closing any window does not end them.
- **Bridge.** `bethstudio cli bridge` is a new JSON-lines subcommand that the Studio uses to talk to the host.
- **Subcommands that depended on the window** (`start`, `ssh`, `serial`, `connect`) now fail with a message that points to Beth Studio.
- **Rust delta** in the `wtinator` crate: session, themes, agent notifications, ways of opening shells and other modules that the host and the bridge use. See [Architecture](Architecture).

## How the difference is recorded

According to `docs/UPSTREAM.md`, what differs from the base is in four places, inside `upstream-wezterm/`:

| File | What it holds |
| --- | --- |
| `UPSTREAM_DIFF.patch` | The exact diff, against the base, of the 27 WezTerm files that are still modified (about 2,900 lines). |
| `UPSTREAM_ADDED.txt` | The 25 files that do not exist in WezTerm (mostly `wtinator/` and `bethstudio-setup/`). They never conflict. |
| `UPSTREAM_REMOVED.txt` | The 611 base files that went away with the native window. |
| `PATCHES.md` and `patches/` | The reason for each change, one numbered note per patch. |

Left out of the diff on purpose: `Cargo.lock`, the binaries in `assets/` (icons, `OpenConsole.exe`, `conpty.dll`) and the local configuration `.cargo/config.toml`.

## The frozen base

The base is the WezTerm commit recorded in `upstream-wezterm/UPSTREAM_BASE`:

| | |
| --- | --- |
| Repository | `https://github.com/wez/wezterm.git` |
| Commit | `05c5c9cc15e7bc195cd1938fdc7ba2f7dad26590` |
| Date | 2026-06-06 |
| Subject | `docs: changelog for #7137 & #7710` |

**Beth Studio does not track WezTerm.** The copied tree stays at the base commit. A WezTerm fix is brought in by hand, only when it matters (security, or a defect that affects Beth Studio). The reasons: the delta touches the multiplexer and the client in several places, and the main interface does not depend on the WezTerm GUI.

You do not need the WezTerm repository to build or run Beth Studio. There is no submodule and no nested `.git`. See [Build from source](Build-from-source).

## How to port a WezTerm fix

1. Clone `https://github.com/wez/wezterm` and read the commit with the fix.
2. Apply the same change to the matching file in `upstream-wezterm/`.
3. If the file appears in `UPSTREAM_DIFF.patch`, check that your edit does not collide with a Beth Studio change.
4. Record it as a numbered patch in `PATCHES.md`, with the note in `patches/NNNN-*.md`, like any other edit to an existing file.

To move to a newer WezTerm in the future, the path described in `docs/UPSTREAM.md` is: clone WezTerm at the base commit, apply `UPSTREAM_DIFF.patch`, copy the files listed in `UPSTREAM_ADDED.txt` and rebase. Expect real conflicts in the multiplexer and client files. That is the cost the freeze avoids.

## Licenses

- Beth Studio uses the **MIT** license, the same as WezTerm. The text is in `LICENSE.md`.
- Copyright: 2018 onward, Wez Furlong; 2026 onward, Beth Studio contributors. The original WezTerm notices were preserved.
- `NOTICE.md` has the attribution for redistributors. The installer packs `LICENSE.md` and `NOTICE.md` together with the executables.
- The original license, unchanged, is in `upstream-wezterm/LICENSE.md`.
- The fonts bundled by WezTerm remain under their original terms (OFL).
- Contributions come in under MIT. There is no CLA. The project does not accept GPL, AGPL or SSPL dependencies, or telemetry.

## Where to report a defect

Defects in the WezTerm core that also exist there should go to [wezterm/wezterm](https://github.com/wezterm/wezterm). Defects in the host, the session, the bridge and the Studio belong in the [Beth Studio issues](https://github.com/rodrigo-mcu/beth-studio/issues). See [FAQ](FAQ).
