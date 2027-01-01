# How to make a release

The installers and updates are published on the site, not on GitHub:

| Where | What |
| --- | --- |
| `https://bethstudio.dev/download/windows` (and `windows-zip`, `mac`, `proxy-linux-amd64`, `proxy-linux-arm64`, `sha256sums`) | Stable addresses: always the newest version |
| `https://baixar.bethstudio.dev/v<version>/<file>` | The files of each version. Never changed after publishing |
| `https://bethstudio.dev/versions.json` | The list the program reads in **Verificar atualização** |

Version 0.8.0 and earlier look for updates in the GitHub releases, so they only see a version that is also published there.

The phone app is separate: see [`bethstudio-mobile/README.md`](bethstudio-mobile/README.md).

What each version ships:

| File | For whom |
| --- | --- |
| `BethStudio-Setup.exe` | Most people: one file, two clicks, installs into a visible folder |
| `BethStudio-<version>-windows-x64.zip` | People who prefer a portable copy: unzip it and open `bethstudio-web.exe` |
| `BethStudio-ui-<version>.zip` | The interface only. Inside, `ui.json` holds the version, `requires_api` and the SHA-256 of each file. Used by the program, not by people |
| `BethStudio-<version>-macos-arm64.dmg` | Mac with Apple Silicon |
| `bethstudio-proxy-linux-amd64.tar.gz`, `-arm64.tar.gz` | The phone server with its licenses, for who installs it by hand on their own server |
| `SHA256SUMS.txt` | To verify the download |

Every package includes `LICENSE.md`, `NOTICE.md` (with the WezTerm license), `THIRD-PARTY-NOTICES.md` and the license texts of the dependencies. The licenses require it: never publish a package without them.

## 0. Before you start (once)

- **Build tools:** Rust nightly + MSVC + Strawberry Perl, Go 1.24+, Node.js 24 + pnpm, Python 3.
- **rclone** on the machine that publishes, with a remote called `r2-bethstudio`: provider Cloudflare, `no_check_bucket = true`, and an R2 token with **Object Read & Write** restricted to the bucket `bethstudio-downloads`.
- **wrangler** (runs through `npx`): `npx wrangler login` once, or `CLOUDFLARE_ACCOUNT_ID` and `CLOUDFLARE_API_TOKEN` in the environment of that terminal. The token needs only **Account > Cloudflare Pages > Edit**. On Windows, `publish-site.ps1` also reads the folder `%APPDATA%\bethstudio-publicar\`: `account-id.txt` (the 32 characters of the account id) and `pages-token.dpapi` (the token, encrypted by Windows for this user). Without an account id it stops before sending anything.

These credentials live on the machine and in MCU's private credentials repository. Never in this tree, in a GitHub or Gitea secret, in a log or in a command saved in a file (see "Secrets and signing" in `AGENTS.md`).

## 1. Prepare the version

1. Choose the version (`MAJOR.MINOR.PATCH`, e.g. `0.9.0`; pre-release: `0.9.0-rc.1`). It must be higher than every version on the site.
2. In `CHANGELOG.md`, rename `## [Unreleased]` to `## [0.9.0] - YYYY-MM-DD` and add a new, empty `## [Unreleased]` above it.
3. If the API between the Studio (Go) and the interface (React) changed in a way that breaks older interfaces, bump `apiLevel` in `bethstudio-web/uiroot.go`.
4. Put the version in `bethstudio-web/winres/winres.json` (four places): it is the one Windows shows in the properties of `bethstudio-web.exe` and `bethstudio-tool.exe`. `build.ps1` rebuilds `rsrc_windows_amd64.syso` from it (needs `go-winres`); commit both.
5. Update **What's new** / **Novidades** on the site (`site/index.html`, `site/pt/index.html`). The program's "Ver as novidades" link opens it. User-level text only.
6. Check that `git status` is clean and that the tests pass.
7. Commit: `git commit -am "Release 0.9.0"`.

## 2. Build

### 2a. On your machine

```powershell
.\release.ps1 -Version 0.9.0 -Tag          # build + tests + packages in dist\release\
git push gitea main v0.9.0
```

Options: `-SkipHost` reuses the host/CLI already built; `-SkipTests` skips the tests (not recommended). `CARGO_TARGET_DIR` in the environment chooses another build folder. The version in the properties of the host, the CLI and the installer comes from `-Version`. The script stops if a program carries a path of this machine (your user folder or the repository). It does not upload anything.

### 2b. With GitHub Actions

`git push origin main v0.9.0` runs the `Release` workflow. It builds and keeps the files as artifacts for 3 days; it does not publish. Download both artifacts into `dist\release`. It takes about 35 minutes.

### 2c. macOS: signed and notarized .dmg (MCU's Mac only)

On MCU's Mac, in a logged-in desktop session (not over ssh):

```bash
git checkout v<version>
BETHSTUDIO_VERSION=<version> ./sign-bethstudio-macos.sh
```

The script uses the "Developer ID Application" certificate from the login keychain and the App Store Connect API key, both outside the repository. Copy the `.dmg` to `dist\release` on the machine that publishes. If `SHA256SUMS.txt` already has a line for an unsigned `.dmg`, delete that line: `publish-site.ps1` writes the new one. Without a `.dmg`, `/download/mac` stays on the previous version.

## 3. Test what will be published (required)

In a clean folder, **without touching the installation you use**:

1. Unzip the portable zip into a short folder (`C:\bstest`), point `APPDATA` at another short folder and run `bethstudio-web.exe`. In **Configurações > Sobre** (Settings > About), check the version and that the interface loads.
2. Test the installer in a folder other than the real installation. Do not tick *Encerrar tudo* (Quit everything).
3. Never stop the `bethstudio-host.exe` of someone who is using it (see `AGENTS.md`).

## 4. Publish

```powershell
.\publish-site.ps1 -Version 0.9.0             # rehearsal: checks everything, builds dist\site, sends nothing
.\publish-site.ps1 -Version 0.9.0 -Publish    # sends
```

It refuses: a version not higher than the ones on the site, a file that does not match `SHA256SUMS.txt`, a package without the license files, and a package that carries libssh, libgit2 or a copyleft license that was not approved (`tools/collect-licenses.py --check`). With `-Publish` it uploads the files, downloads each one again from the public address to compare the SHA-256, and only then publishes the site. If something fails before that, nobody sees the new version.

The site keeps **only the latest version**: once `versions.json` shows the new one, the script deletes the older `v…` folders from the bucket. A pre-release does not remove the stable one. The source of every version stays in the repository, under its tag; keep `dist\release` of the previous version on the machine until the new one has proved good.

Then:

- commit `site/versions.json` and `site/_redirects` (they are the record of what is live) and push to `gitea`;
- open **Verificar atualização** on a Studio with the previous version: it must offer the new one;
- publish the wiki, if it changed (`docs/WIKI-PUBLICAR.md`).

To change only the pages: `.\publish-site.ps1 -SiteOnly -Publish`.

**By hand, without the script.** In the Cloudflare dashboard: R2 > `bethstudio-downloads` > upload the files into a folder `v<version>`; then Workers & Pages > `bethstudio-site` > Create deployment > upload the `dist\site` folder that the rehearsal prepared. Files first, site last.

## 5. If a version is bad

- Publish a higher version with the fix. The program never goes back to a lower one, by design.
- The previous files are no longer on the site. To stop offering the bad one meanwhile: remove its entry from `site/versions.json`, remove the `/download/` lines from `site/_redirects` (or upload the previous version's folder again and point to it), and run `.\publish-site.ps1 -SiteOnly -Publish`. Do not replace files in `v<version>`: the edge cache and the published checksums would disagree.

## Format of versions.json

```json
{
  "schema": 1,
  "releases": [
    {
      "version": "0.9.0",
      "published": "2027-01-10",
      "files": [
        { "name": "BethStudio-Setup.exe", "url": "https://baixar.bethstudio.dev/v0.9.0/BethStudio-Setup.exe", "size": 54477765, "sha256": "…" }
      ]
    }
  ]
}
```

`"prerelease": true` and `"draft": true` are ignored by the program. The program accepts only `https` on `bethstudio.dev` and `baixar.bethstudio.dev`, requires the `sha256` here **and** the same value in the version's `SHA256SUMS.txt`, and refuses a `schema` higher than it knows: raising the number cuts off every older Studio, so add fields instead.

## Common problems

- **`pnpm`/`corepack` not found**: `corepack enable` (Node 20+).
- **The Rust build asks for `perl`/`nmake`**: open Visual Studio's *x64 Native Tools Command Prompt* or put Strawberry Perl on `PATH`.
- **`collect-licenses` fails with "SEM ARQUIVO DE LICENÇA"** (no license file): a new dependency does not ship a license; see `docs/THIRD-PARTY-NOTICES.md`, section *Adding a new third-party dependency*.
- **rclone answers 403 AccessDenied**: `no_check_bucket = true` is missing in the remote (the token cannot list buckets).
- **rclone says the file is immutable and modified**: that version was already published with other contents. Use a higher version.
