# 0214 — freeze.log: what held the main thread, and since when

**Status:** Implemented 2026-12-01.

## Why

On 2026-12-01 the host reported `main_lag_ms=10536` and `10208` in two
minutes, and the bridge an echo of 13510 ms. The heartbeat only says the worst
delay of a minute: not when it began, how long it lasted, nor what held the
main thread. `bridge-latency.log` did not help: its `host_rpc_max` covers the
screen reads only, and `max=3000` is a ceiling, not a delay. The cause is
still unknown; this patch only makes the next one visible. No behavior change.

## What is recorded

`%APPDATA%\bethstudio\freeze.log` (512 KB, `freeze.1.log`), shared with the
Studio and the page (Go, `bethstudio-web/freeze_watch.go`), one line each:

    2026-12-01 12:50:29.123 pid=N host_id=ID role text

- **`PARADA INICIO`** while the main thread is stuck (200 ms tick, 500 ms
  limit), **`PARADA SEGUE`** after 2 s, 4 s, 8 s, ... (then every minute) and
  **`PARADA FIM`** with the duration. Fields: `tarefa` (the source line that
  spawned the running task, or `outra`), `pedido` (PDU), `pane`, `bytes`,
  `tarefa_ms`, `etapa`/`dentro` (open steps, outermost first, with
  `etapa_ms`), `outra_thread` (a step of 200 ms or more on another thread: the
  likely owner of a lock), `fila` (tasks waiting), `rodou` (tasks run since),
  `cpu_main_ms` (GetThreadTimes: `girando`, `parte_do_tempo`, `esperando`),
  `faltas_pag`, `gasto` (the origins of the finished tasks that used most of
  the pause: this is what names a flood of short tasks).
- **`PARADA PC`**: state of the main thread as Windows sees it (`main=`,
  from `SYSTEM_THREAD_INFORMATION`, so without touching the thread), CPU of
  the PC, free RAM, commit, hard faults, the five processes using most CPU
  (name and pid), disk queue and time per operation. At most every 5 s and 20
  times in 10 minutes.
- **`LENTO INICIO` / `LENTO FIM`**: a step of 500 ms or more off the main
  thread (paste writer, output to the parser, applying output, waiting for the
  terminal lock, writing to a client), and the end of any step that long on
  the main thread; `fila_do_cliente` is the time a message waited to be sent.
- **`VIGIA ATRASADO`**: the watchdog itself did not run (process or whole PC);
  **`SUSPENSO`**: the PC slept (QueryUnbiasedInterruptTime), not a freeze.
- Bridge: **`PEDIDO LENTO`** (every request of 250 ms or more: kind, pane,
  bytes), **`PEDIDO PARADO`** (no answer after 1 s), **`ECO LENTO`**
  `INICIO`/`FIM`/`SEM_ECO`/`DESISTIU` for a key with no echo after 1 s: how
  long it waited in the bridge's queue, how long the host took to answer the
  write, and how many screens were read without a change.

Reading the candidates apart:

| Sign | Candidate |
|---|---|
| `pedido=WriteToPane etapa=espera_mutex_pty` + `outra_thread=[etapa=WriteFile_pty bytes=N]` | a paste (writer thread) holds the pane's input pipe |
| `pedido=WriteToPane etapa=WriteFile_pty` | the pipe itself does not drain (ConPTY) |
| `pedido=Resize etapa=ResizePseudoConsole` | resize |
| `etapa=push_mudancas` + `outra_thread=[etapa=aplica_saida pane=N]` | terminal lock held by the parser |
| `etapa=lista_processos` | process list in the synchronous path |
| `tarefa=nenhuma` or `fila` large + `gasto=[... 10ms/900x]` | flood of short tasks |
| `main=pronta_sem_processador`, `cpu_pc=100%` | no processor for the host |
| `main=esperando:pagina_do_disco`, `faltas_disco` high | paging |
| `VIGIA ATRASADO` in host, bridge and Studio at once | the whole PC |

Added with 0216: inside `push_mudancas`, `titulo`, `pasta`, `linhas`,
`espera_lista_processos` and `cria_thread`. In one 90 s run of the final test
the main thread waited 1053 ms inside `push_mudancas` of a `SendPaste` (and
318 ms of a `WriteToPane` just before), with no CPU, no disk fault and no other
thread in a known step. Not reproduced in 12 minutes of the same load with
these labels; the cause is not known.

Never written: terminal contents, keys, titles, command lines, paths; `bytes`
is a count. Source places are `file.rs:line`, without folders. 120 lines a
minute per process; the rest is counted (`SUPRIMIDAS`). A thread of its own
writes, so a stuck disk does not stop the watchdog.

## What changed

- `promise/src/busy.rs` (new): tasks, tags and sections in atomics; no locks.
- `promise/src/spawn.rs`: `spawn*` are `#[track_caller]` and wrap the future
  in `Named` (no allocation); `SimpleExecutor::tick` marks begin and end.
- `mux/src/domain.rs` (`WriterWrapper`, spawn), `localpane.rs` (resize,
  `perform_actions`, process list, `kill_tree`), `lib.rs` (output to parser,
  `count_panes_within`, `try_get_within`), `ssh.rs`, `tmux_commands.rs`:
  sections.
- `wezterm-mux-server-impl/src/sessionhandler.rs` (`busy_tag`, push),
  `dispatch.rs` (client queue and write).
- `wtinator/src/freeze_log.rs`, `host_freeze.rs` (new); `host_diag.rs`: the
  ping is sent every second by its own thread, and the heartbeat no longer
  waits for a locked pane list (`panes=? (lista travada)`). Before, `alive`
  called `Mux::iter_panes`, which can block with the main thread.
- `wezterm/src/cli/bridge.rs`, `bridge_trace.rs` (new).
- Feature `freeze-test` (off; never in a release) provokes a pause from a file
  `freeze-test` in the data folder.

## What it cannot show

The call stack of a stuck thread (it is never suspended); a step with no
section inside a task (only the task's source line shows); which thread owns a
kernel object; a pause shorter than 500 ms (250 ms for a bridge request).

## Cost

Isolated hosts side by side (the build before this patch and this one), 10
`cmd` panes, one bridge watching one pane and the other 9 in the background,
about 430 processes on the machine, 2026-12-01. Processor time, % of one core:

| | before | after |
|---|---|---|
| host idle, 80 s (two runs) | 1.80, 1.89 | 1.89, 1.99 |
| bridge idle, 80 s (two runs) | 0.20, 1.23 | 0.33, 1.50 |
| host, 10 keys/s, 40 s | 3.47 | 3.12 |
| bridge, 10 keys/s, 40 s | 1.13 | 0.94 |
| 8000 lines of output, three runs | 5.7, 6.7, 6.9 s | 5.8, 5.7, 6.3 s |
| the same, host processor time | 6.6, 7.6, 7.7 s | 6.9, 6.7, 7.4 s |

So about 0.1 to 0.3% of one core; the rest is noise. Echo p50 6 ms before and
7 ms after, p95 8 and 10 ms (100 to 299 keys). A `PARADA PC` line costs one
`NtQuerySystemInformation` call twice; its buffers show up as about 1200 page
faults in the next `faltas_pag`.

## Seen in the isolated test (not proof of the 2026-12-01 pause)

- A 3 MB paste into a program that does not read its input, then one key in
  the same pane: the main thread waited in `espera_mutex_pty` while the paste
  writer was in `WriteFile_pty`, and the echo of **another** terminal waited
  too: 1.5 s with the product's `conpty.dll`/OpenConsole, 2.8 s with the
  system console. With the console process suspended for 6 s: 5.9 s.
- Heavy output (60000 lines with a bridge connected): one poll of the client
  loop (`tarefa=local.rs:24`, `girando`) ran up to 15.5 s with a queue of
  40000 tasks and the host's private memory in the hundreds of MB. The build
  before this patch does the same (`main_lag_ms` 12 to 17 s).
- A resize with the console process suspended did not stop the main thread.

## Tests

`cargo +nightly test -p promise -p mux -p wtinator -p wezterm-mux-server-impl --lib -- --skip stack_overflow_is_recorded --skip child_overflow`,
`cargo +nightly test -p wezterm bridge_trace`. Isolated host built with
`--features wezterm-mux-server/freeze-test`.

## Revert

Remove `busy.rs`, `bridge_trace.rs`, `freeze_log.rs`, `host_freeze.rs`, the
sections, `Named`, `TaskRun`, the features and the `ntapi` dependency of
`wtinator`; restore `ping_main_thread` and `heartbeat_loop`. Remove row 0214
and this file.
