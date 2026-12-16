# 0221 — The mux client keeps reading while a request waits to be written

**Status:** Implemented 2026-12-15.

## Why

`wezterm-client/src/client.rs`, `client_thread_async`: one loop reads the
answers and pushes from the host and writes the requests. A request was
written with `encode_async` + `flush` and the loop did not read again until
the whole request was in the socket.

With panes dumping output, the host pushes screens to the client faster than
it reads them; when the client's receive buffer is full the host waits to
write and stops reading that client. If the client is writing a request at
that moment and the host's receive buffer is full too, the client waits to
write and stops reading: neither side moves again.

Seen 2026-12-15 on an isolated host (three `cmd.exe` panes running `dir /s`
in a loop, one pane typed at ~10 keys/s from Beth Studio), three times in
about 15 minutes of typing:

- `freeze.log`: bridge `PEDIDO PARADO op=tela pane=1` and host
  `LENTO etapa=escreve_no_cliente pane=2 main=nao` that ended only when the
  bridge was killed, `ms=365850` (6 minutes);
- the bridge ignored its closed stdin, the Studio showed no new screen and
  the page reported `WS SEM RESPOSTA` every 20 s;
- with patch 0220's 15 s deadline the bridge exits instead (`the host did not
  answer send in 15s`), which is still a 15 s freeze.

## What

- The request is encoded into a buffer (`Pdu::encode`, the same bytes as
  `encode_async`) and written only as far as the socket takes it now
  (`write_some`, `poll_once`). What is left waits in the buffer.
- While something waits, the loop waits for "readable", "writable" or a new
  request, whichever comes first, so the answers and pushes from the host are
  always read.
- `AsyncReadAndWrite::wait_for_writable` (`Async::writable`).

Order of requests is kept (one buffer, appended in order).

## Measured

Same setup, before this patch (with 0220): three stalls in about 15 minutes
of typing (one of 6 minutes before 0220's deadline, two of 15 s after it).
After: two runs of 2 minutes each (about 2,160 keys), no stall, no key without
echo, key to drawn p50 24 / p95 34–35 / max 47–53 ms, bridge round trip
p50 9 / p95 19–23 ms, and no host `escreve_no_cliente` in `freeze.log`.

## Files

- `wezterm-client/src/client.rs` — `client_thread_async`, `write_some`,
  `AsyncReadAndWrite::wait_for_writable`

## Revert

Go back to `encode_async` + `flush` in `SendPdu` and the two-way `or`; remove
`write_some` and `wait_for_writable`. Remove row 0221 and this file.
