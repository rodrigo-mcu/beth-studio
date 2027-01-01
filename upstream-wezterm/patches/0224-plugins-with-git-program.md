# 0224 — Plugins use the installed `git`, without libgit2

**Status:** Implemented 2027-01-01. Takes effect with a new `bethstudio.exe`
and a new `bethstudio-host.exe`.

## Why

`lua-api-crates/plugin` cloned the plugins of a `wezterm.lua` with the `git2`
crate, which links libgit2 statically. libgit2 itself (GPL-2.0) has an exception
for linking, but it carries **xdiff**, a separate library under LGPL-2.1 whose
files do not have that exception: the same obligation that libssh brought (patch
0223).

## What

- `lua-api-crates/plugin/src/git.rs` runs the `git` program. `require`, `list`
  and `update_all` keep their names, results and folders.
- Safety: the arguments go one by one, never through a shell, with `--` before
  the address. An address that starts with `-`, has control characters, or uses
  a `helper::` transport (`ext::` runs a command) or a scheme other than https,
  http, git and file is refused. `GIT_ALLOW_PROTOCOL` makes git apply the same
  rule to redirects, `insteadOf` and submodules; a remote plugin cannot have a
  submodule with a local path.
- git never asks for a password (`GIT_TERMINAL_PROMPT=0`, no askpass,
  `GCM_INTERACTIVE=never`) and opens no console window on Windows.
- Deadline: 5 minutes for clone and fetch, 1 minute for the rest. The config
  waits for the clone. (libgit2 had no limit.)
- Without `git` in the PATH, the error says so. A plugin that is already cloned
  loads without it.
- `wezterm-version/build.rs` used `git2` only to find the branch file while
  building. It now asks `git` as well, so libgit2 is out of `Cargo.lock`.
- `deny.toml` bans `libgit2-sys`; `tools/collect-licenses.py` refuses it in a
  release and refuses a finished package whose programs still carry it.

## Differences

- `git` has to be installed to clone or update a plugin.
- `update_all` with commits on both sides now records the merge, and a conflict
  leaves the plugin as it was. libgit2 left the merge unfinished.
- A temporary folder left by an interrupted clone no longer breaks `list`.

## Checks

```
cargo +nightly tree -p wezterm -p wezterm-mux-server -e normal,build --target <t> -i libgit2-sys
cargo +nightly test -p plugin
```

`tree` must answer that the package was not found.

## Revert

Restore `lua-api-crates/plugin/src/lib.rs`, `wezterm-version/build.rs` and the
`git2` lines of the three `Cargo.toml`. Only for a build that is not distributed.
