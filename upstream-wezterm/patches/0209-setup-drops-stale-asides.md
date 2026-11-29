# 0209 — Setup deletes old `.running` copies before making a new one

**Status:** Implemented 2026-11-29.

## Why

Patch 0128 renames a file in use to `name.<stamp>.running` so the new file
can land. Nothing ever deleted those copies. By 2026-11-29 the install folder
(`C:\Users\Public\BethStudio`) had 76 of them, and the antivirus flagged one
old `bethstudio-web.exe.<stamp>.running` (a behavior false positive). Old
program copies lying around are a liability.

## What

- `place_extracted`, before renaming a file in use aside, deletes the earlier
  `name.<digits>.running` copies of that same file (case-insensitive,
  `is_stale_aside`). A copy still running cannot be deleted on Windows; that
  error is ignored and the copy stays.
- Beth Studio (`bethstudio-web/stale_copies.go`, not an upstream file) also
  deletes, in its own folder, at start and every 30 minutes, the files named
  `<bethstudio*.exe|openconsole.exe|conpty.dll>.<digits>.running` and
  `bethstudio*.exe.old` that are not in use, and logs how many.

Nothing else is touched: `.bak` (the previous host, kept on purpose), `.new`
(a staged host) and any other name stay.

## Files

- `bethstudio-setup/src/main.rs`

## Revert

Remove `is_stale_aside`, `remove_stale_asides`, their call in
`place_extracted` and the `aside_tests` module. Remove this document and its
row in `PATCHES.md`.
