# 0218 — A new terminal does not inherit the session of an agent

**Status:** Implemented and tested 2026-12-01.

## Why

On 2026-12-01 `bethstudio.exe cli spawn`, run from inside Claude Code, opened a
Windows terminal with the `CLAUDE*` variables of that Claude. The Claude
started there took itself for a child session and did not save its
conversation. The CLI sends its whole environment with the command
(`CommandBuilder` copies it), and a host started from inside an agent passes
its own environment to every terminal.

## What changed

- `mux/src/session_env.rs` (new): the list of session marks and two helpers.
  Claude Code: `CLAUDECODE`, `CLAUDE_PID`, `CLAUDE_CODE_SESSION_ID`,
  `CLAUDE_CODE_CHILD_SESSION`, `CLAUDE_CODE_CHILD_NOTES_DIR`,
  `CLAUDE_CODE_SESSION_ATTENDED`, `CLAUDE_CODE_MESSAGING_SOCKET`,
  `CLAUDE_CODE_MESSAGING_TOKEN`, `CLAUDE_CODE_ENTRYPOINT`,
  `CLAUDE_CODE_EXECPATH`. Beth Studio: `BETHSTUDIO_SESSION`,
  `BETHSTUDIO_PONTE_NOME`, `BETHSTUDIO_TERM_URL`, `BETHSTUDIO_TERM_API`,
  `BETHSTUDIO_TERM_TOKEN`.
- `mux/src/domain.rs` `build_command`: a command sent by a client loses those
  names, unless the machine has the same value saved (user or machine
  variables in the registry, which `CommandBuilder` reads). It works for any
  client, also an old CLI.
- `wezterm-mux-server/src/main.rs`: the host removes them from its own
  environment first thing.
- `wezterm/src/cli/mod.rs`: every `cli` command removes them before it starts
  (the bridge first keeps `BETHSTUDIO_SESSION` for its log, as before in
  `bridge_trace.rs`).
- `mux/src/lib.rs` `spawn_tab_or_window`: the error text names the program,
  not the whole `CommandBuilder` (it carried every variable of the caller to
  the client, the bridge and the Studio log).

## What stays, on purpose

Variables a person sets to configure Claude or the Studio: `ANTHROPIC_*`,
`CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_MAX_OUTPUT_TOKENS`,
`CLAUDE_CODE_DISABLE_MOUSE*`, `CLAUDE_EFFORT`, `BETHSTUDIO_HOST_ID`,
`BETHSTUDIO_DATA_DIR`, `WEZTERM_UNIX_SOCKET` (set again by the host). The
Studio (`bethstudio-web/agentenv.go`) already drops a wider list from its own
process (`NO_COLOR`, `GIT_EDITOR`, every `CLAUDE_CODE_*` not saved in the
registry); terminals it opens go through it.

## Tests

`session_env::tests`; isolated host started with the marks and with four
configuration variables: `cli spawn`, `cli split-pane` and the default shell
of the host have none of the marks and all four of the others.

## Revert

Remove `session_env.rs`, its `pub mod`, the call in `build_command`, in the
host's `run` and in `run_cli`; give `bridge_trace::start` back its
`adopt_session` call; restore the `with_context` text of
`spawn_tab_or_window`; remove the row 0218 and this file.
