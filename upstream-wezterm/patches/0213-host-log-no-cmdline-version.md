# 0213 — No command line in the spawn error; host version and uptime in the life log

**Status:** Implemented 2026-12-01.

## Why

Since 81ea781 the Studio writes the host's stderr to
`%APPDATA%\bethstudio\host-stderr.log`. When `CreateProcessW` failed, the host
logged (and returned to the client) the whole command line and the working
folder: `CreateProcessW "<program and arguments>" in cwd "<folder>" failed`.
A command line can hold a password or a token, so it could reach that file,
the Studio log and the old `wezterm-mux-server-log-<pid>.txt`.

On 2026-12-01 the user also asked for more logs to find causes after a crash.
The host already says which exe became the owner; it did not say which build
(version) and, on a known exit, for how long it had been up.

## What changed

- `pty/src/win/psuedocon.rs`: the error is
  `CreateProcessW for "<program file name>" failed: <OS error>`. No arguments,
  no folder, no environment. `program_name_for_log` takes the file name of the
  NUL-terminated wide path. Unit test `log_tests`.
- `wtinator/src/host.rs`: `describe_exe` adds `version <WEZTERM_CI_TAG>`
  (commit date and hash at build time) to "host process became the PTY owner".
- `wtinator/src/host_diag.rs`: `note_exit` adds `(up XhYYmZZs[, N note(s) lost])`.
  Unit test `exit_tests`.

The Studio side of the same change (not upstream files) is in
`bethstudio-web/install_log.go` and its README ("Logs para diagnóstico").

## Tests

`cargo +nightly test -p portable-pty --lib log_tests`,
`cargo +nightly test -p wtinator -- --skip stack_overflow_is_recorded --skip child_overflow`
(the skipped pair makes a real stack overflow in a child; not run on the user's
desktop).

## Revert

Restore the `format!` with `cmd_os` and `cwd` in `psuedocon.rs` and remove
`program_name_for_log` and its test; drop `version` from `describe_exe`;
remove `STARTED`, `exit_suffix` and its test from `host_diag.rs`. Remove row
0213 and this file.
