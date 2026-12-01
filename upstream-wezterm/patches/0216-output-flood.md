# 0216 — A flood of output no longer holds the main thread

**Status:** Implemented 2026-12-01.

## Why

Heavy output from one pane stopped the whole host: 60000 lines with a bridge
connected held the main thread for seconds at a time (one poll of the client
loop, `tarefa=local.rs:24`, up to 15.5 s, `girando`), with 40000 tasks queued
and the host's private memory above 1 GB. Root causes, each confirmed in code
and in `freeze.log`:

1. every chunk of output queued one `PaneOutput` task, and every title change
   one or two alert tasks (a batch file changes the title at each command:
   54630 alerts in the test);
2. each of them became a push of its own (`GetPaneRenderChangesResponse`,
   compressed), with no regard for what the client had not taken yet;
3. the loop of a client has no reason to yield while its queue has something,
   and does not look at what its own client sent meanwhile either.

## What changed

- `mux/src/lib.rs`: one `PaneOutput` notification per pane at a time. The flag
  is cleared before it is delivered, so later output announces itself again.
- `mux/src/localpane.rs`: one task delivers the alerts waiting; `merge_alert`
  keeps only the last of the kinds that are a state (titles, folder, palette,
  progress, unseen output). Toasts, user variables and bells are kept (the
  very same one twice in a row is one).
- `wezterm-mux-server-impl/src/sessionhandler.rs`: `PushFlow`: at most one push
  of a pane scheduled, and none while messages of that pane are still queued
  for that client; when they are written and something changed meanwhile,
  another one. What a client asks for is answered at once, as before.
- `wezterm-mux-server-impl/src/dispatch.rs`: the loop gives the main thread
  back every 64 items or 4 ms, and every other item it checks (`WSAPoll` /
  `poll` with no wait) whether the client sent something.

The bytes of the programs are not touched: they go from the reader thread to
the parser and to the screen as before. A push is computed from the screen of
then, so the last screen always arrives. The order of messages to a client
does not change.

## Tried and dropped

`poll_readable` instead of `readable()`: in the release build the host used a
whole core while idle. The waker of an `async_task` does not compare equal to
its clone there, and `async-io` then wakes the task it replaces, which is the
same one. Found by the CPU measurement below.

## Measured

Isolated host, 5 panes watched, bridge, 2026-12-01; `before` is `ce861d8`
(with freeze.log, without 0215/0216). Echo is key to changed screen in another
pane, 10 keys/s:

| | before | after |
|---|---|---|
| idle, 30 s, host / bridge (% of a core) | 5.57 / 1.82 | 6.04 / 1.82 |
| echo, no load: p50 / p95 / max | 11 / 14 / 21 ms | 11 / 13 / 15 ms |
| echo during 3 pastes of 3 MB + a key in a pane that does not read | 11 / 26 / 2977 ms | 11 / 14 / 33 ms |
| 60000 lines in one pane | 44.5 s, 51.2 s CPU, peak 1302 MB | 8.3 s, 12.7 s CPU, peak 21 MB |
| echo meanwhile | 44415 ms (2 keys) | 17 / 22 / 27 ms |
| 60000 lines in each of two panes | 91.8 s, 104.3 s CPU, peak 1393 MB | 8.0 s, 19.7 s CPU, peak 23 MB |
| echo meanwhile | more than 60000 ms | 12 / 51 / 61 ms |
| `PARADA INICIO` in freeze.log | 17 | 0 |

16 minutes with everything at once (2 panes with 15000 lines every 45 s,
resizes every 2 s, keys and pastes of 1 byte to 200 KB into 3 programs, two of
which stop reading for 3 s and 12 s): the SHA-256 of what each program received
is the one of what was sent (32.0, 32.8 and 35.6 MB); echo in another pane p50
12 ms, p95 18 ms, max 277 ms (4505 keys); memory 19 to 29 MB; no bridge error,
no `PARADA`. Closing a pane with 23 MB waiting: 0.3 s, and its threads end.
The host quits with a write stuck, exit code 0.

One key of the 4505 took 277 ms: 268 ms in its `WriteToPane` request. One of 100
took 186 ms on the code before, its stage not recorded. Neither is explained,
and it was not reproduced on demand.

## Tests

`cargo +nightly test -p mux -p wezterm-mux-server-impl --lib`:
`a_flood_for_one_client_leaves_turns_for_the_others` (fails on the old code),
`push_flow_tests`, `merge_alert_tests`.

## Not compiled here

Linux and macOS (no `cfg` added; `filedescriptor::poll` is already used there).

## Revert

Restore `send_actions_to_mux`, `LocalPaneNotifHandler`, `schedule_pane_push`
and the loop of `process_async`; remove `PushFlow`, `merge_alert`, `Turn`,
`has_input`, the `filedescriptor` dependency, the tests, row 0216 and this
file.
