# 0215 — The main thread never waits for a program to read its input

**Status:** Implemented 2026-12-01.

## Why

`WriteToPane` wrote to the pty on the main thread: a blocking `WriteFile` on a
pipe, behind a mutex shared with the thread that writes pastes
(`ThreadedWriter`). A 3 MB paste into a program that does not read, then one
key in the same pane, and the main thread waited for the program: every pane of
the host stopped (measured 1.5 s with OpenConsole, 5.9 s with the console
suspended for 6 s; `freeze.log`: `pedido=WriteToPane etapa=espera_mutex_pty`).

The same two paths let keys overtake pastes: what `WriteToPane` wrote went
straight to the pipe while the paste and the terminal's answers went through
the thread. The order test fails on the old code
(`<key0><paste0><key1><key2>...<paste1>`).

## What changed

- `mux/src/pty_input.rs` (new): one queue and one thread per pane. Keys,
  pastes, mouse reports, answers of the terminal (DSR, DA, ...), `send-text`
  and tmux/ssh panes only queue, in the order they are made.
- `mux/src/domain.rs`: `WriterWrapper` is that queue; `new_terminal`.
- `term/src/terminalstate/mod.rs`, `terminal.rs`: `new_with_queued_writer`
  writes without the `ThreadedWriter`, so there is one order, and still one
  thread per pane for it.
  `Terminal::new` keeps its thread for other users.
- `mux/src/tmux_pty.rs`: `write` returns the bytes it took; it returned 0,
  which `write_all` reports as an error after having queued the keys.
- `promise/src/busy.rs`: label `fila_pty` (time in the queue, off the main
  thread). `WriteFile_pty` is now always off the main thread;
  `espera_mutex_pty` no longer happens.

## Policies

- **Limit**: 64 MB waiting per pane. An input that does not fit is refused
  whole, with an error that reaches the client (`send to pane N: ...` in the
  Studio) and a line in `host-life.log`. Nothing is cut and nothing already
  accepted is dropped. Ctrl+C waits its turn behind what was typed and pasted
  before it, as in any terminal; "Encerrar terminal" does not wait.
- **Write error**: what waited is discarded (the pipe is gone), the error goes
  to `host-life.log` and to every later write. The write that found it was
  already answered: it was queued.
- **Short write / `WouldBlock`** (ssh sockets): continued, not lost.
  `ThreadedWriter` ignored the count `write` returned.
- **Closing the pane**: the queue closes and what waits is discarded; nobody
  waits for the thread. A thread inside a write ends when the console does.
- **Reply to a request**: `WriteToPane` answers when the input was accepted,
  not when the program read it. The bridge used it only to report an error.

## Tests

`cargo +nightly test -p mux --lib pty_input` (7 tests; 6 fail on the old code).

## Not compiled here

Linux and macOS: the code has no `cfg`; CI builds it.

## Revert

Restore `WriterWrapper`, the `Terminal::new` calls and `Ok(0)`; remove
`pty_input*.rs`, `new_terminal`, `TermWriter`, `new_with_queued_writer`, the
label, row 0215 and this file.
