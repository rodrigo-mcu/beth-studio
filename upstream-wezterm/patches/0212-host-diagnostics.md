# 0212 — The host records why it ends and how it is doing

**Status:** Implemented 2026-11-30.

## Why

On 2026-11-30 the host disappeared with 37 terminals and left nothing: the
last line of `host-life.log` was the heartbeat. Only panics and the quit
event were recorded.

## What goes to `host-life.log`

- **Exits**: `main` returning, the main loop or the start failing, the last
  terminal of a window host, and any other `ExitProcess`, even from a library
  (`ExitProcess called with no reason recorded above`, from a TLS callback).
- **Native faults** (`NATIVE FAULT`): code, `module+offset`, thread, address
  read or written, and a stack of up to 24 `module+offset`. Through
  `SetUnhandledExceptionFilter`, so only exceptions nobody handled; the
  exception is passed on unchanged. No allocation, no lock of our own, a
  handle opened beforehand and static buffers, so it works after a stack
  overflow.
- **Session**: logoff, shutdown and an installer asking for the file, through
  an invisible window on its own thread (the host has no console), plus a
  console handler that does not handle anything.
- **Panics**: thread, place, text without what it quotes, `module+offset`
  stack (first 20 panics).
- **Heartbeat**, still once a minute and still starting with `alive panes=N`:
  `main_lag_ms` (worst of 12 samples of an empty main-thread task; `N+` is
  one still waiting), clients, connections, private memory, working set,
  handles, threads, USER/GDI objects, system commit used/limit, free RAM,
  system handles, processes, consoles, and `parent_pid_reused_by=` when
  another image holds the pid of the process that started the host (0211).
- **Processes the host ends**: KillPane, each process ended by `kill_tree`
  (first 40; `THIS HOST` if it ever were the host), protected ones found in
  the tree, and `TerminateProcess` on the shell of a pane. The shell may show
  twice: `kill_tree` and the removal both ask.
- **Terminals and clients**: shell pid, shell exit code, ConPTY start and
  read errors, client connections that end with an error, `accept` failing.

Never written: terminal contents, keys, command lines, environment, tokens.
`lifelog::redact` replaces everything from the first to the last quote (back
quote or double quote) and cuts at 240 characters.

Notes are queued and written by one thread; a full queue drops and counts
them instead of blocking. Rotation is the existing one (4 MB, one previous
file). About 330 KB a day more.

## What cannot be recorded

`TerminateProcess` from outside, a fast fail (`abort`, heap corruption, which
skip every handler) and power loss. The exit code of those is recorded by the
Studio (81ea781). Offsets need the same build to be turned into names.

## Cost

Isolated hosts side by side, 10 panes, 127 s, a list every 2 s, 706 processes
on the machine: 1.44 s of CPU before, 1.98 s after (0.4% of one core more).
One run, so an order of magnitude. The process snapshot of the heartbeat runs
off the main thread.

## Not done: Windows Error Reporting for the host

The host inherits `SEM_NOGPFAULTERRORBOX` from the Studio, so an access
violation leaves no event 1000 and no dump (tested). Clearing it at the host's
start, with `WerSetFlags(WER_FAULT_REPORTING_NO_UI)`, should bring both back,
but every program started in a terminal inherits the error mode and would
change too, unless each is created with the Studio's mode restored. The dump
also holds terminal text. It needs a decision and a test that cannot show a
window, so it is only proposed. `SetErrorMode` does not stop the window of a
`RaiseFailFastException` (seen in a test).

## Files

- `wtinator/src/host_diag.rs` (new), `wtinator/src/host.rs`, `lib.rs`,
  `Cargo.toml` (`promise`, two `windows-sys` features), `Cargo.lock`
- `mux/src/lifelog.rs` (new), `lib.rs`, `localpane.rs`, `domain.rs`,
  `proctree.rs`
- `wezterm-mux-server-impl/src/local.rs`, `sessionhandler.rs`
- `wezterm-mux-server/src/main.rs`

## Tests

`cargo +nightly test -p wtinator --lib host_diag` (a real stack overflow, a
panic and an unexplained exit in child processes with their own `APPDATA`),
`cargo +nightly test -p mux --lib`. Against an isolated host: access
violation, 0xC00000FD, ExitProcess, the quit event, session messages, shell
exit code, KillPane of a tree and a command that does not exist (its token
must not reach the log).

## Revert

Remove the two new modules, their `mod` lines and the `lifelog::note` /
`host_diag` calls; restore `note_life`, the heartbeat and the panic hook.
Remove row 0212 and this file.
