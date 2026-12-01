# 0217 — Terminals are created off the main thread

**Status:** Written 2026-12-01. NOT COMPILED NOR TESTED YET (the PC could not
take a build). Do not commit to `main` before both.

## Why

On 2026-12-01 the host's main thread stopped for 44.8 s while pane 38 was
created and 38.4 s for pane 39: no key of any terminal went through. The
console (`CreatePseudoConsole`), the process (`CreateProcessW`) and, before
them, the folder check and `wsl.exe -l -v` (twice, `resolve_wsl_domain` with no
`wsl_domains` in the configuration) all ran on the main thread. Which of them
took the time that day is not known: that host had no `freeze.log`.

## What changed

- `mux/src/spawner.rs` (new): one thread, in the order asked. The caller waits
  without holding its thread. Giving up skips a job that did not start and
  drops what a running one makes (dropping a `LocalPane` ends its shell and
  closes its console). A panic or an error reaches its caller only.
- `mux/src/domain.rs`: `PaneCreation::create` builds the whole pane (folder,
  console, process, reader/writer threads of `LocalPane`); on Windows it runs
  there, elsewhere where it did. The main thread only does `Mux::add_pane`.
  `is_conpty` is known from the start, so the main thread never takes the lock
  of the pty system. `resolve_wsl_domain` no longer lists the distributions:
  the default entries are known by their names (`WSL:<distro>`). If the window
  or the split target was closed meanwhile, the new pane is ended and the
  request fails, instead of leaving a pane nobody sees.
- `wezterm-mux-server-impl/src/sessionhandler.rs`: `AsClient` sets the client's
  identity only while its request is polled. Held over an await, as before, it
  leaked into everything that ran meanwhile.
- `wtinator/src/host.rs`: "pane N opened/closed" is queued; it waited for the
  disk (fsync) on the main thread.
- `wezterm/src/cli/bridge.rs`: `spawn` and `spawn_tool` run beside the loop.
  Without this every key of the Studio would wait in the bridge instead.
- Studio (not upstream): `restore_wire.go`, `hub.go`: waits 10 minutes instead
  of 30 s; a terminal that answers after the restore gave up is closed, so a
  retry cannot leave two; request ids are unique across `hubRestoreEnv`s. The
  page waits 120 s for a new terminal instead of 8 or 20 s.

## Decisions

- **One creation at a time.** Creating a console briefly makes handles
  inheritable; two at once could hand one's handles to the other's process.
  Order is kept. A creation that never returns holds the next ones, not the
  host.
- **The client that asked goes away**: the terminal is created and listed, as
  before. The bridge request is not a cancellation.
- **"Encerrar tudo" during a creation**: the process exits as before; the
  console of a half-made terminal closes with it.
- **Closing terminals while a new window is being created**: `Activity` already
  held back the pruning of dead tabs during the creation of a new window; now
  that the host keeps running, a terminal closed in that time may stay in the
  list until the creation ends.

## Still on the main thread (found, not changed)

- `mux/src/lib.rs` `Mux::split_pane`/`spawn_tab_or_window`: `resolve_cwd` with
  `FetchImmediate` walks the process table when no folder is given.
- `mux/src/localpane.rs` `divine_process_list`: the first list of a pane is
  made where it is asked for; each later one starts a thread from there.
- `mux/src/localpane.rs` `kill_tree` (process snapshots; no proof of a delay:
  the KillPane of 15:55:18 was quick), `resize` (`ResizePseudoConsole`).
- `mux/src/lib.rs` `add_pane`: starts the reader thread.
- `wezterm-mux-server-impl/src/lib.rs` `update_mux_domains_for_server`:
  `wsl.exe -l -v` at the start of the host and at each configuration reload.
- `mux/src/domain.rs` `fixup_command`: `flatpak-spawn` (Linux sandbox only).
- `PsuedoCon::drop` already closes the console on a thread of its own (0113).

## Tests (written, not run)

`spawner::tests` (caller goes on, order and one at a time, giving up, error and
panic), `pane_creation_tests`, `wsl_domain_tests`, `as_client_tests`; Go:
`restore_late_spawn_test.go`.

## Revert

Restore `LocalDomain::spawn_pane`, `fixup_command`, `resolve_wsl_domain`, the
identity in `domain_spawn_v2`/`split_pane`, `note_life` in `log_pane_changes`
and the inline spawns of the bridge; remove `spawner.rs`, `PaneCreation`,
`AsClient`, `report_spawn`, `spawnGivenUp`, the tests, row 0217 and this file.
