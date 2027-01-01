# 0225 — The Windows programs carry the version of the release

**Status:** Implemented 2027-01-01. Takes effect with a new `bethstudio.exe`,
`bethstudio-host.exe` and `BethStudio-Setup.exe`.

## Why

The installer always showed 0.1.0 in its file properties, and `bethstudio.exe`
and `bethstudio-host.exe` showed no version.

## What

- `assets/windows/version_info.rs` writes the VERSIONINFO block from
  `BETHSTUDIO_VERSION`, which `release.ps1` sets. The `build.rs` of `wezterm`,
  `wezterm-mux-server` and `bethstudio-setup` include it.
- Without the variable (a development build) the version is `0.0.0-dev`.
- `0.9.0-rc.1` becomes 0.9.0.0 in the numeric fields and stays whole in the text.
- `--version` still answers `wezterm <date>-<commit>`.

`release.ps1` also passes `--remap-path-prefix` to rustc and refuses a program
that carries a path of the build machine. That needs no change in this tree.
