# 0219 — No process query on the host main thread

**Status:** Implemented and tested 2026-12-02.

## Why

On 2026-12-01, with the PC idle (38 panes, WSL load 0.1, `CreateProcess`
10-20 ms), the bridge logged `PEDIDO PARADO op=ListPanes ms=1219` and the host
`main_lag_ms=1560` in the same minute; `ListPanes` was slow at 20:54 (1290 ms)
and 21:25 (1047 ms) too. The same day `OpenProcess` of one process and
`CreateProcess` took exactly 4.5 s for a while (an antivirus driver is
suspected), and the main thread stopped for 10 s, 150 s and 207 s with no known
cause. That host was an old build with no `freeze.log`, so which of the paths
below held it then is not proven.

## Where the main thread asked Windows about processes

`ListPanes` (`sessionhandler.rs`, `spawn_into_main_thread`) →
`Tab::codec_pane_tree` → `pane_tree` (`tab.rs`) → `LocalPane::get_title` and
`get_current_working_dir(AllowStale)` → `windows_powershell_prompt_cwd` /
`divine_current_working_dir` / `get_foreground_process_name` →
`divine_foreground_process` → `divine_process_list`. With no list yet (a new
pane, or a host just started) it called `build_cached_proc_info` →
`LocalProcessInfo::with_root_pid` → `Snapshot::shared_entries` (a lock held
while a snapshot is taken) → `from_entries` → `one_proc` for every process of
the tree: `OpenProcess`, `QueryFullProcessImageNameW`,
`NtQueryInformationProcess`, `ReadProcessMemory` of the PEB and command line,
`GetProcessTimes`. With a stale list it created a thread per pane from the
main thread (patch 0200). The push of changes (`compute_changes`: title and
folder) goes the same way. Also on the main thread:

- `Mux::split_pane` / `spawn_tab_or_window` with no folder: `resolve_cwd` with
  `FetchImmediate`, which always read the tree synchronously;
- `KillPane` → `kill_tree` → `proctree::kill_descendants`: a snapshot that
  opens **every** process of the machine for its start time, then again to
  check that nothing new was born (at least two passes).

Measured (item "Before" below): one process that takes 4.5 s to open held the
main thread 4.6 s in `ListPanes` (`etapa=lista_processos pane=38`), 9.1 s in
`SplitPane` and 9.1 s in `KillPane` (`etapa=encerra_arvore`), and every key of
every other terminal waited that long.

## What changed

- `mux/src/proc_watch.rs` (new): one thread (`bethstudio-proc-watch`) runs the
  refresh jobs in order; another (`bethstudio-proc-kill`) ends trees. Queuing
  never waits. A job that panics is logged and the thread goes on (a dead
  thread is replaced on the next job).
- Each process is read by a reader thread with a deadline of 500 ms. One that
  does not answer is skipped: its last known values are kept (same pid and
  parent), or only what the snapshot says (name, no folder, no command line);
  the reader is left to finish alone, a new one takes over, and that pid is not
  opened again for 30 s. At most 4 readers may be stuck; past that nothing is
  opened until one returns. A line goes to `host-life.log`
  (`process list: <name> pid N did not answer in 500 ms; skipped for 30 s`).
- `mux/src/localpane.rs`:
  - `divine_process_list` answers from the cache only, whatever the policy and
    the thread; with no list yet it answers nothing (title and folder come from
    the terminal: OSC title, OSC 7, PowerShell prompt). A list older than 1 s,
    or `FetchImmediate`, queues one refresh per pane (a flag keeps one queued
    or running). A new pane queues its first read when it is made.
  - On Windows the tree is one shared snapshot (0202) plus the reads with a
    deadline; when the shell is newer than the shared snapshot a fresh one is
    taken.
  - `kill_tree` queues "end the descendants, then the shell" on the kill thread
    and marks the pane, so `kill` and `Drop` do not end the shell first (the
    shell's pid is what names the tree, patch 0203).
  - Linux and macOS: `get_leader` (foreground pid, its program and folder) is
    filled by the same refresh thread; no thread is created per pane and nothing
    is read where it is asked.
- `procinfo/src/windows.rs`: `snapshot`, `fresh_snapshot`, `tree_from_snapshot`,
  `read_snapshot_entry`, `unread_snapshot_entry` (`SnapshotEntry`), the same
  tree rules as `with_root_pid`.
- `promise/src/busy.rs`: labels `atualiza_processos` (one pane's refresh),
  `foto_processos` (the snapshot) and `le_processo` (one process); they are off
  the main thread, so a slow one shows as `LENTO INICIO/FIM` in `freeze.log`.
  `encerra_arvore` now appears there with `main=não`.
- Test hook (`freeze-test` only, never in a release): `processo <pid> <ms>` in
  the `freeze-test` file makes every `OpenProcess` of that pid take that long
  (`procinfo::test_open_delay`, also called by `proctree`).

## What stays

- The value may be up to about 1 s old when someone asks every second (the
  Studio lists every 2 s), older when nobody asked for a while: the first ask
  then gets the old value and queues a new one.
- A split or new tab with no folder uses the folder known at that moment
  (before: read right then).
- Lua `pane:get_foreground_process_info()` on Linux/macOS still reads the tree
  where it is called (only a user configuration calls it; the host and the
  Studio do not).
- The Studio's own process scan (`pane_roots`, agents, root program of 0218)
  never used these paths.

## Tests

Unit: `proc_watch::tests` (order and off the caller; a slow job does not hold
the caller and a panic does not stop the thread; kills not held by a stuck
refresh; with `freeze-test`, a process slowed to 3 s is skipped in under 1.5 s,
keeps its last values, does not hold the next process and is not opened again),
`procinfo` `snapshot_entries_give_the_same_tree`.

Isolated host, 38 panes each with a shell, a child and a grandchild (copies of
`cmd.exe` and `PING.EXE` with one name per pane), one more pane made later,
`OpenProcess` of one grandchild slowed to 4.5 s:

| | before (main `c5a3d9c` + hook) | after |
|---|---|---|
| `ListPanes`, every list cached, 10x | p50 26 ms, max 31 | p50 3 ms, max 4 |
| the same, grandchild of pane 20 slowed, 8x | p50 27, max 32; echo of pane 0 max 34 ms | p50 3, max 5; echo max 15 ms |
| first `ListPanes` with a pane never listed whose grandchild is slow | **4681 ms** (`PARADA` 4.6 s, `pedido=ListPanes etapa=lista_processos pane=38`) | 127 ms (the bridge starting), next 3 ms |
| `split-pane` of pane 20, no folder | **9184 ms**; a `ListPanes` meanwhile 8879 ms (`pedido=SplitPane etapa=lista_processos`, 9.1 s) | 123 ms; list 3 ms; echo max 12 ms |
| `kill-pane` of pane 5 (the slow process is elsewhere) | **9188 ms**; list 8911 ms; echo of pane 0 **9088 ms** (`pedido=KillPane etapa=encerra_arvore`, 9.1 s) | 102 ms; list 3 ms; echo max 15 ms; tree gone 2.2 s after the request |
| `PARADA` (main thread) in `freeze.log` | 3 (4.6, 9.1, 9.1 s) | 0 |

After the change the slow process shows only off the main thread:
`LENTO FIM ... ms=4500 etapa=le_processo main=nao`, and in `host-life.log`
`process list: gk20.exe pid N did not answer in 500 ms; skipped for 30 s`.
`cd /d C:\Windows` in a `cmd` pane (folder read from the process) is in the
list 0.9 s later. With the cache warm, "before" took 26 ms per list against
3 ms: the 38 threads it created from the main thread on each one.

`TestLiveRootProgramsOfARunningHost` (root program, 0218) against the new host:
passes (`0:[powershell.exe] 1:[cmd.exe]`).

Found while testing: 50 or more new copies of one program started from an
agent trip the Studio's flood brake (`proc_storm.go`), which ended the shells of
the first isolated runs (all at once, exit code 1). The test gives every pane
its own program names.

## Revert

Remove `proc_watch.rs`, its `mod`, the new `procinfo` functions and
`SnapshotEntry`, the labels, the `freeze-test` features of `procinfo` and `mux`
and the `procinfo` dependency of `wtinator`; restore `divine_process_list`,
`get_leader`, `CachedLeaderInfo::new`, `kill_tree`, `kill` and `Drop` of
`LocalPane`. Remove row 0219 and this file.
