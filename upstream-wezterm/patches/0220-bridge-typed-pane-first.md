# 0220 — The bridge reads the typed pane first, drains its input and gives up on a silent host

**Status:** Implemented 2026-12-15.

## Why

"Às vezes estou digitando e dá uma engasgada no terminal." After patch 0208
the agents of other tabs left the 30 ms sweep, but the visible panes did not:

- after every request line (each key is one line) the loop read the screen
  of **every** visible pane before it read the next line, so a burst of keys
  waited one full sweep per key;
- while a key waited for its echo the loop woke every 4 ms (`POLL_ECHO`) and
  read every visible pane each time, not only the one being typed in. With
  three visible panes dumping output, the typed pane's echo waited behind
  their screen reads, and the host answered three times more reads than it
  needed.

## What

- Every line already waiting on stdin is handled before the next screen read
  (`rx.try_recv` after each line).
- A full sweep of the visible panes runs at most every `POLL` (30 ms), as
  before. Between sweeps only the panes that need a read now are read: a key
  waiting for its echo, or a screen to re-send (after `watch`, `scroll`,
  `resize`). Those come first in a full sweep too (`sweep_targets`).
- Background panes (patch 0208) keep their own 60 ms round robin.

- A screen read, a key write or the pane list without an answer from the
  host for 15 s (`HOST_DEADLINE`) ends the bridge with an error; the Studio
  starts a new one (500 ms later). Seen 2026-12-15 on an isolated host with
  three panes dumping output and one being typed in: the bridge waited 6
  minutes for a screen (`freeze.log`: bridge `PEDIDO PARADO op=tela`, host
  `LENTO etapa=escreve_no_cliente ms=365850 main=nao`). The mux client
  thread (`wezterm-client/src/client.rs`, `client_thread_async`) does not read
  while it writes a request: with both socket buffers full, the host waits to
  write to the bridge and the bridge waits to write to the host. The Studio
  showed no new screen and the bridge ignored its closed stdin. Killing the
  bridge released the host at once. The cause is fixed in patch 0221 (the client
  keeps reading while it writes); this deadline stays as a guard.

Nothing changes in the protocol; an older Studio works the same.

## Measured

Isolated host (`BETHSTUDIO_HOST_ID`), Beth Studio page in headless Edge (WebGL),
4 visible `cmd.exe` panes, 3 running `dir /s` in a loop, ~10 keys/s typed in
the fourth by CDP for 2 minutes. Numbers from the new typing measurement
(`typing-latency.log`), ms, p50 / p95:

| | key to drawn | waiting for echo | bridge round trip | echo to drawn |
| --- | --- | --- | --- | --- |
| before (old page, old bridge) | 47 / 60–62 | 20–21 / 34–35 | 19 / 32–33 | 26–27 / 33 |
| new page, old bridge | 29–30 / 43–48 | 19–20 / 32–36 | 18–19 / 31–34 | 9 / 16 |
| new page, this bridge | 24–25 / 35–37 | 12 / 23–25 | 10 / 20–23 | 11–12 / 17 |

## Files

- `wezterm/src/cli/bridge.rs` — the request drain, `last_sweep`,
  `sweep_targets`, `HOST_DEADLINE`/`host_deadline`, test
  `typed_pane_first_and_alone_between_sweeps`

## Tests

`cargo +nightly test --release -p wezterm --bin bethstudio -- bridge`

## Revert

Remove the inner `loop`/`try_recv`, `last_sweep`, `sweep_targets` and
`host_deadline`, and read every visible pane on every pass again. Remove row 0220 and this file.
