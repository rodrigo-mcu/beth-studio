# 0208 — The bridge checks hidden agent panes one at a time

**Status:** Implemented 2026-11-29.

## Why

On 2026-11-29 typing in Beth Studio was slow while other programs typed
normally. The Studio watches the visible terminals plus every agent terminal
of the other tabs (up to 16 panes), only to show "rodando/pronto" in the
sidebar. The bridge checked every watched pane every 30 ms (every 4 ms while
a key waits for its echo), two host RPCs per pane, one after the other. A key
sent by the user waited behind that sweep, and the host main thread was busy
answering it.

Measured on an isolated host (`BETHSTUDIO_HOST_ID`), key to echo at the bridge,
one `cmd.exe` pane typed, 15 panes redrawing a full screen 30 times a second:

| watched | echo p50 | p90 | host | bridge | screens |
| --- | --- | --- | --- | --- | --- |
| 1 pane, no load | 8 ms | 14 ms | 0.06 core | 0.04 core | 8/s |
| 1 pane, 15 busy panes not watched | 11–16 ms | 18–55 ms | 0.8–1.4 core | 0.3 core | 8/s |
| 16 panes (today's agents) | 77–107 ms | 133–203 ms | 1.1–1.4 core | 0.5 core | 160–218/s |

## What

- `watch` accepts `background_ids` (a subset of `pane_ids`). Background panes
  are left out of the 30 ms / 4 ms sweep. One background pane is checked
  every `BG_STEP` (60 ms), round robin, so 15 of them take about 0.9 s per
  round and a key never waits behind all of them.
- Without `background_ids` nothing changes (an older Studio keeps working).
- Beth Studio sends the agents of the other tabs as `background_ids`
  (`bethstudio-web` hub, `frontend/src/lib/watchSet.ts`).

## Files

- `wezterm/src/cli/bridge.rs` — `Request::Watch::background_ids`, `BG_STEP`,
  `next_background`, the poll loop, tests `background_poll_tests`

## Revert

Remove `background_ids`, `BG_STEP`, `next_background` and the tests, and poll
every watched pane again. Remove row 0208 and this file.
