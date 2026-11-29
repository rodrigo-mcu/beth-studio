# How to make a release

Steps to publish a Beth Studio version with binaries that anyone can download and use. There are two ways: **with GitHub Actions** (recommended) or **on your own machine**. Both use the same `release.ps1`.

What each release ships (the GitHub **Releases** page):

| File | For whom |
| --- | --- |
| `BethStudio-Setup.exe` | Most people: one file, two clicks, installs into a visible folder |
| `BethStudio-<version>-windows-x64.zip` | People who prefer a portable copy: unzip it and open `bethstudio-web.exe` |
| `BethStudio-ui-<version>.zip` | The interface only. Inside, `ui.json` holds the version, `requires_api` and the SHA-256 of each file. The Studio checks the zip against `SHA256SUMS.txt` before swapping the interface, without restarting the host |
| `SHA256SUMS.txt` | To verify the download |

Every package already includes `LICENSE.md`, `NOTICE.md`, `THIRD-PARTY-NOTICES.md` and the license texts of the dependencies (required by MIT/BSD/LGPL).

## 0. Before you start (once)

- GitHub remote configured: `git remote add origin https://github.com/<user>/<repository>.git`.
- Tools on the machine (only for the local path): Rust nightly + MSVC + Strawberry Perl, Go 1.24+, Node.js 24 (the TypeScript tests need 22.18 or later) + pnpm, Python 3.
- In the repository's **Settings > Actions > General**, set **Workflow permissions** to *Read and write* (the release uses `contents: write`).

## 1. Prepare the version

1. Choose the version (`MAJOR.MINOR.PATCH`, e.g. `0.2.0`; pre-release: `0.2.0-rc.1`).
2. In `CHANGELOG.md`, rename `## [Unreleased]` to `## [0.2.0] - YYYY-MM-DD` and add a new, empty `## [Unreleased]` above it. The text of that block becomes the release notes.
3. If the API between the Studio (Go) and the interface (React) changed in a way that breaks older interfaces, bump `apiLevel` in `bethstudio-web/uiroot.go`.
4. Check that `git status` is clean and that CI on `main` is green.
5. Commit: `git commit -am "Release 0.2.0"`.

## 2a. With GitHub Actions (recommended)

```powershell
git tag -a v0.2.0 -m "Beth Studio 0.2.0"
git push origin main v0.2.0
```

The `Release` workflow runs the tests, builds everything and creates a **draft release** with the files. It takes 30 to 60 minutes (Rust is the slowest part). If the message of the commit the tag points to contains `[publicar]`, the release comes out **published** (not as a draft). A version with a hyphen, such as `0.3.0-rc.1`, is marked as a pre-release.

## 2b. On your own machine

```powershell
.\release.ps1 -Version 0.2.0 -Tag          # build + tests + packages in dist\release\
```

Options: `-SkipHost` reuses the host/CLI already built; `-SkipTests` skips the tests (not recommended). The script **does not upload anything**. To publish what it produced:

```powershell
git push origin main v0.2.0                # then create the release at github.com/<user>/<repository>/releases/new
# or, with the GitHub CLI:
gh release create v0.2.0 dist\release\BethStudio-Setup.exe dist\release\BethStudio-0.2.0-windows-x64.zip dist\release\BethStudio-ui-0.2.0.zip dist\release\SHA256SUMS.txt --draft --title "Beth Studio 0.2.0" --notes-file dist\release\RELEASE_NOTES.md
```
## 3. Test what will be published (required)

In a clean folder, **without touching the installation you use**:

1. Download the draft (or use `dist\release\`) and verify `SHA256SUMS.txt`: `Get-FileHash BethStudio-Setup.exe`.
2. Unzip the portable zip into a short folder (`C:\bstest`), point `APPDATA` at another short folder and run `bethstudio-web.exe`. In **Configurações > Sobre** (Settings > About), check the version and that the interface loads.
3. Test the installer in a folder other than the real installation. Do not tick *Encerrar tudo* (Quit everything).
4. Never stop the `bethstudio-host.exe` of someone who is using it (see `AGENTS.md`).

## 4. Publish

On GitHub, open the draft, review the notes and click **Publish release**. Announce the link to the Releases page (not to the file), because it always shows the newest version.

## 4b. macOS: signed and notarized .dmg (MCU's Mac only)

The release on GitHub gets an unsigned `BethStudio-<version>-macos-arm64.dmg`
from the `macos` job. To replace it with the signed and notarized one, on
MCU's Mac, in a logged-in desktop session (not over ssh):

```bash
git checkout v<version>
BETHSTUDIO_VERSION=<version> ./sign-bethstudio-macos.sh --upload v<version>
```

The script uses the "Developer ID Application" certificate from the login
keychain and the App Store Connect API key from
`~/credenciais-apple/apple-api.env`, both outside the repository. It prints
the new SHA-256: replace the `.dmg` line in the release's `SHA256SUMS.txt`.
Nothing about signing goes to GitHub (see "Secrets and signing" in
`AGENTS.md`).

## 5. Afterwards

- `git push` the wiki, if it changed (`docs/WIKI-PUBLICAR.md`).
- Updating for existing users: the installer keeps the host running; only tick *Encerrar tudo* if the release changed the host (the notes say so).

## Common problems

- **`pnpm`/`corepack` not found**: `corepack enable` (Node 20+).
- **The Rust build asks for `perl`/`nmake`**: open Visual Studio's *x64 Native Tools Command Prompt* or put Strawberry Perl on `PATH`.
- **`collect-licenses` fails with "SEM ARQUIVO DE LICENÇA"** (no license file): a new dependency does not ship a license; see `docs/THIRD-PARTY-NOTICES.md`, section *Adding a new third-party dependency*.
- **The tag already exists**: `git tag -d v0.2.0` (local) before redoing it; if it was already pushed, use another version.
