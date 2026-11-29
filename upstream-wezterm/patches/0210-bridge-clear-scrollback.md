# 0210 — Bridge op `clear_scrollback`

**Status:** Implemented 2026-11-29.

## Why

Beth Studio got "Limpar histórico" and "Reiniciar sessão" for a terminal
(a Claude Code process that ran for hours spent 105–130% CPU idle; leaving
and resuming the session fixed it). Both need to erase the terminal's
history. The Studio's xterm.js keeps no history (`scrollback: 0`, only the
visible screen); the history lives in the host (`scrollback_lines`, default
3500 lines per pane). Typing `clear`/`cls` in the shell is not enough: it
goes through ConPTY and depends on the shell, and it cannot run while a
program owns the screen.

## What

- New request `{"op":"clear_scrollback","pane_id":N,"viewport":B?,"request_id":"..."?}`.
  It sends the existing `EraseScrollbackRequest` PDU to the host, with
  `ScrollbackOnly` (default) or `ScrollbackAndViewport` (`viewport: true`:
  the screen is erased too, the cursor line moves to the top). This is the
  same path as the GUI's `ClearScrollback` key assignment.
- Answers `{"ev":"cleared","request_id":"...","pane_id":N}`, or
  `{"ev":"error","message":"clear_scrollback pane N (request r): ..."}`.
- An older bridge answers `bad request: unknown variant ...`; the Studio
  then falls back to the shell's clear command (Reiniciar sessão) or says
  the bridge is old (Limpar histórico).
- Only the CLI (`bethstudio.exe cli bridge`) changes. The host already
  handles the PDU, so no host restart is needed; a running Studio picks the
  new op up when its bridge is restarted.

## Files

- `wezterm/src/cli/bridge.rs` — `Request::ClearScrollback`, `Event::Cleared`,
  the handler, test `clear_scrollback_parses`
- Beth Studio side: `bethstudio-web/pane_clear.go`, `bethstudio-web/hub.go`

## Revert

Remove the `ClearScrollback` request, the `Cleared` event and the handler
from `bridge.rs`; the Studio falls back on its own.
