# 0211 — A cycle of reused parent pids no longer overflows the host's stack

**Status:** Implemented 2026-11-30.

## Why

`LocalProcessInfo::with_root_pid` (Windows) built the process tree of a pane
by recursion over `th32ParentProcessID`, with no visited set, no depth limit
and no creation-time check. A parent id is only a number: when the parent
ends, Windows gives the number to another process.

The host outlives the Studio that started it (Studio restarts, updates). If a
program in one of the host's terminals then gets the old Studio's pid, the
host becomes a "child" of that program, so the pane's shell is its own
descendant and the recursion never ends. It runs on a helper thread (patch
0200) for the panes the Studio lists, every 2 s. A stack overflow ends the
whole process with 0xC00000FD and does not run the panic hook. Because the
host inherits `SEM_NOGPFAULTERRORBOX` from the Studio (the Go runtime sets
it), Windows writes no event, report or dump either.

The code is older than the fork. The defect is proven by a test; that it
caused the loss of the host on 2026-11-30 13:16 is **not** proven. It fits
(host pid 17588, started by Studio pid 17552, which had already ended; path
active; no trace), and so would a `TerminateProcess` by another program. The
pid reuse itself was not reproduced on a live host: 100 s of forced churn on
an isolated one did not get the old pid back.

## What

- `from_entries` replaces the recursion: a breadth-first walk that takes each
  process once, never this process, never one created before its would-be
  parent, and not below 64 levels (callers walk the result recursively).
- `read_process_wchar`: an odd byte length read from another process could
  write one byte past the buffer. The size passed is now the buffer's.
- Studio: `hostTree` (CPU and RAM limit) had the same cycle as an endless
  append. It now uses `buildTree`/`subtree`, which drop a parent newer than
  the child and visit once.
- Checked and left alone: `mux/src/proctree.rs` (already has both guards);
  the Linux and macOS versions (the kernel reparents orphans, so a live
  process does not point at a reused id).

## Files

- `procinfo/src/windows.rs`, `procinfo/Cargo.toml` (`errhandlingapi` for the
  test, `winbase`, which it already used through other crates)
- `bethstudio-web/cpu_limit_windows.go`, `cpu_limit_tree_windows_test.go`

## Tests

`cargo +nightly test -p procinfo --no-default-features`. The cycle test runs
in a child process; with the old code the child ended with 0xC00000FD.
`go test -run HostTree` in `bethstudio-web`.

## Revert

Restore the recursive `build_proc` in `with_root_pid`. Remove row 0211 and
this file.
