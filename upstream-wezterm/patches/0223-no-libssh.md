# 0223 — libssh (LGPL) is out of the binaries

**Status:** Implemented 2027-01-01. Takes effect with a new `bethstudio.exe`
and a new `bethstudio-host.exe`.

## Why

`wezterm-ssh` linked the `libssh` C
library (LGPL-2.1) **statically** into the CLI and the host. The LGPL then asks
for a way to relink the program with another libssh, which we met by publishing
the whole source. Whoever redistributes the program would have to do the same.
Without the library, the whole program only asks for notices.

## Who used it

`wezterm-ssh` has two backends, chosen by `ssh_backend`: `LibSsh` (was the
default) and `Ssh2` (libssh2, BSD-3-Clause, already linked). They serve only:

- `ssh_domains` of a `wezterm.lua`, and the domains made from `~/.ssh/config`
  (`SSH:host`, `SSHMUX:host`), opened with
  `bethstudio cli spawn --domain-name SSH:host`;
- `tls_clients` with `bootstrap_via_ssh`;
- the Lua functions `default_ssh_domains` and `enumerate_ssh_hosts`, which only
  read `~/.ssh/config`.

The Studio does not use any of them: its SSH and SFTP are in Go, its bridge only
opens terminals in the default domain, and `bethstudio ssh` ended in patch 0198.
Taking SSH out completely would touch `config`, `mux`, `wezterm-client` and the
Lua API, and would end something a user may have in `wezterm.lua`. Turning one
feature off is smaller.

## What

- `wezterm-ssh/Cargo.toml`: `default = ["ssh2"]`. The `libssh-rs` feature stays
  in the source (off) to keep the distance from upstream small.
  `vendored-openssl` no longer turns it on (`libssh-rs?/...`).
- `config/src/ssh.rs`: `ssh_backend` defaults to `Ssh2`.
- `"LibSsh"` in a config is still accepted. An error there would throw away the
  whole `wezterm.lua`. The connection uses libssh2, and its banner and the log
  say `ssh_backend "LibSsh" is not available in this build`.
- `deny.toml` bans `libssh-rs` and `libssh-rs-sys` and no longer allows
  LGPL-2.1. `tools/collect-licenses.py`, which runs in every release, fails if
  they come back.

libssh2 was never the default, and its code here had gaps that libssh did not:

- **Key type.** libssh2 asks for an ECDSA host key first. If known_hosts only had
  the ED25519 key of that host (what OpenSSH writes), the answer was "Host key
  verification failed". `prefer_known_host_keys` asks first for the types that
  known_hosts has, then in the order of OpenSSH.
- **No known_hosts file:** it connected without asking. Now it asks and creates
  the file.
- **New host:** it rewrote the whole known_hosts, without the comments. Now it
  adds one line.
- **Another port of the same host:** the key of `host` refused `host:2222`. Now,
  as in OpenSSH, it only counts when it is equal.
- **`ServerAliveInterval`** was ignored. Now it sends keep alives.

## What changes for who uses SSH domains

| | libssh (before) | libssh2 (now) |
| --- | --- | --- |
| Key exchange | curve25519, ECDH, DH | the same families (no post-quantum one) |
| Ciphers | chacha20-poly1305, AES-GCM, AES-CTR | the same |
| Key files | RSA, ECDSA, ED25519 | the same |
| Agent | the one in `SSH_AUTH_SOCK` or `IdentityAgent` | `SSH_AUTH_SOCK`; on Windows, Pageant and the Windows OpenSSH agent. `IdentityAgent` is ignored |
| `ForwardAgent` | works | **does not work** (logs an error and goes on) |
| `HostKeyAlgorithms`, `PubkeyAcceptedTypes` | honoured | ignored |
| GSSAPI/Kerberos | not built | not built |

Who needs agent forwarding can run the `ssh` program inside a terminal, or use
the Studio's own SSH.

## Checks

```
cargo +nightly tree -p wezterm -p wezterm-mux-server -e normal --target <t> -i libssh-rs
cargo +nightly test -p wezterm-ssh
```

`tree` must answer that the package was not found, for Windows, macOS and Linux.
The tests of known_hosts are in `wezterm-ssh/src/host.rs`.

## Revert

Put `libssh-rs` back in `default`, `LibSsh` back in `config/src/ssh.rs`, and
remove the entries of `deny.toml` and of `BLOCKED` in `tools/collect-licenses.py`.
Only for a build that is not distributed. The fixes in `host.rs` can stay.
