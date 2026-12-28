# 0222 — A socket registration is not lost while the reactor goes to sleep (Windows)

**Status:** Implemented 2026-12-28. Client side takes effect with a new
`bethstudio.exe`; the host links the same crate and gets it when it is replaced.

## Why

After patches 0220 and 0221 the bridge still stopped for exactly 15 s, 1 to 7
times a day: `freeze.log` has bridge `PEDIDO PARADO op=tela`, then, 2 to 11 s
later, host `LENTO etapa=escreve_no_cliente`, and the bridge leaves at its 15 s
deadline (`HOST_DEADLINE`). The bridge stops reading **first**; the host only
blocks when the socket buffers are full. So it is not the deadlock of 0221.

The cause is in `polling` 3.11.0 (used by `async-io`/`smol`), `src/iocp/mod.rs`.
`Poller::update_packet` reads the `polling` flag to choose between updating the
socket now and queueing the update for the next `wait`:

1. thread A (the mux client, about to wait for "readable") sees `polling == false`;
2. thread B (whoever drives the reactor) sets `polling`, drains the empty queue
   and sleeps in the completion port;
3. thread A pushes the update to the queue.

Nobody looks at the queue until the port wakes for another reason. The bridge is
waiting for that very answer, so the next reason is its own 15 s timer (before
0220 there was no timer: 6 minutes). The window is a few instructions wide,
which is why it took hundreds of thousands of requests to hit. `polling` 3.12.0 has the
same code.

## What

- `upstream-wezterm/polling/`: `polling` 3.11.0 from crates.io (Apache-2.0 OR
  MIT, licenses kept), used through `[patch.crates-io]`. The only source change:
  after queueing an update, `update_packet` looks at `polling` again and drains
  the queue if a `wait` has started. Only the Windows backend changes.
- `HOST_DEADLINE` stays at 15 s as a guard.

## Measured

Same programs, only the crate changed:

| | before | after |
| --- | --- | --- |
| registrations while another thread enters `wait` | 997 lost in 1,915,138 | 0 in 8,806,281 |
| `smol` client on a socket, asked by a thread that only has a 3 s timer (14 processes) | 3 of 1,826,510 stopped, each for the 3 s of the timer | 0 of 1,930,667 |

## Tests

`cargo +nightly test --release` in `upstream-wezterm/polling`
(`tests/iocp_lost_update.rs`, Windows). Without the fix: 40 of 67,724
registrations waited for the long wait to end.

## Revert

Remove `[patch.crates-io]` and the `polling` line of `exclude` in `Cargo.toml`,
the `polling/` folder, row 0222 and this file. Drop it when a `polling` release
has the fix.
