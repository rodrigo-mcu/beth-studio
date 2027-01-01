# Third-Party Notices

Beth Studio contains or links the third-party software below. Each package
carries the full license texts: the `licenses/` folder (Windows zip, and
`Contents/Resources/licenses` in the macOS app) or `THIRD-PARTY-LICENSES.txt`
(Windows installer, and the `bethstudio-proxy` packages for Linux). They are produced by `tools/collect-licenses.py` (see
[`RELEASING.md`](../RELEASING.md)). This file is the human-readable summary; it
was reviewed on 2027-01-01.

Almost everything is permissive: it only asks that the notices go with the
program. What asks for more:

| Component | License | Where | What it asks |
| --- | --- | --- | --- |
| `go-sql-driver/mysql`, `hashicorp/yamux` | MPL-2.0 | Studio (Go) | Say where the source of those files is. See [Go](#go-bethstudio-web). |

Nothing that we distribute is GPL, LGPL, AGPL, SSPL, EPL or CDDL. Two LGPL-2.1
libraries that were linked until 0.8.0 left on 2027-01-01: libssh (patch 0223)
and xdiff, which came inside libgit2 (patch 0224).

## Our own code

| Part | License |
| --- | --- |
| `upstream-wezterm/` (WezTerm and our patches, `wtinator`, `bethstudio-setup`) | MIT (Wez Furlong, and Rodrigo Peres Assis / Beth Studio contributors); full text in `NOTICE.md` |
| `bethstudio-web/` (Beth Studio, phone page) and `bethstudio-mobile/` (iOS and Android app) | MIT (Rodrigo Peres Assis / Beth Studio contributors) |

## Bundled with the installer

| Component | License | Notes |
| --- | --- | --- |
| `OpenConsole.exe`, `conpty.dll` (Microsoft Windows Terminal) | MIT | Lives in `upstream-wezterm/assets/windows/conhost/` (see its README). Needed for mouse reporting in the host. |
| Gogh theme catalog (`wtinator/data/gogh-themes.json`) | MIT or Apache-2.0, theme authors credited in the data | Snapshot of <https://github.com/Gogh-Co/Gogh>; kept in the source tree and compiled into `wtinator`. |
| File icons (`bethstudio-web/frontend/src/assets/symbols/`), from [vscode-symbols](https://github.com/miguelsolorio/vscode-symbols) | MIT, Copyright (c) 2020-22 Miguel Solorio | Compiled into the Studio. Text in `tools/third-party-licenses/vscode-symbols/`. |
| `WebView2Loader.dll` (Microsoft) | BSD-3-Clause style, `webviewloader/sdk/LICENSE.txt` | Embedded in the Studio by `go-webview2`. |
| `bethstudio-proxy`, `bethstudio-ponte-linux-amd64` | Ours; Go modules below | Linux programs carried by the Windows package. `bethstudio-proxy` is also published alone, in a `.tar.gz` with its licenses. |
| Microsoft Edge WebView2 Runtime | Microsoft license | **Not bundled.** The Studio window uses the runtime already installed with Windows 10/11. |

The license texts of the items that no package manager knows are in
`tools/third-party-licenses/`.

The logos of other products shown next to their files or agents (Claude, Codex,
Mikasa, Mocida, KSON, KModel) belong to their owners and only identify them.

## Downloaded only when the user asks

These are not in our packages. The Studio downloads them from the project's own
site, after a click, and checks the SHA-256 where the project publishes fixed
files.

| Component | License | Notes |
| --- | --- | --- |
| `sherpa-onnx` 1.13.8 (the program `sherpa-onnx-offline-tts.exe`) and the Kokoro model | Apache-2.0 (onnxruntime: MIT) | Kokoro voice, Windows only. |
| `espeak-ng`, inside that program, and `espeak-ng-data` | **GPL-3.0** | See below. |
| `cloudflared` (Cloudflare) | Apache-2.0 | Separate program. |

**The Kokoro voice and the GPL-3.** The speech program is a separate program, by
another project, which the user gets from that project. Beth Studio runs it with
command-line arguments and reads the WAV file it writes. By the
[GNU GPL FAQ](https://www.gnu.org/licenses/gpl-faq.html#MereAggregation), pipes
and command-line arguments are normally used between separate programs, while a
library loaded in the same address space makes one combined program. Two rules
follow:

- Never load a `sherpa-onnx` or `espeak-ng` library in a program of ours, not
  even in a helper process, as it was until 0.8.0: whoever redistributes the
  package would have to follow the GPL.
- Never put these files in a package, a mirror or a server of ours.

## Go (bethstudio-web)

| Module | License |
| --- | --- |
| `github.com/go-sql-driver/mysql` | **MPL-2.0** (file-level copyleft; used unmodified) |
| `github.com/hashicorp/yamux` | **MPL-2.0** (file-level copyleft; used unmodified) |
| `github.com/pkg/sftp`, `github.com/kr/fs`, `github.com/dustin/go-humanize`, `github.com/golang-sql/*`, `github.com/jackc/*`, `github.com/jchv/*`, `github.com/mattn/go-isatty`, `github.com/microsoft/go-mssqldb`, `github.com/ncruces/go-strftime`, `github.com/remyoudompheng/bigfft`, `github.com/boombuler/barcode`, `github.com/google/uuid`, `filippo.io/edwards25519`, `golang.org/x/*`, `modernc.org/*` | MIT, BSD-2/3-Clause, ISC or Apache-2.0 |

MPL-2.0 covers only the files of those two modules, not ours. It asks us to tell who receives the program
where the source of **those files** is, and not to limit that right in our own
license terms. We use them unmodified. The source, at the exact version, is at:

- <https://proxy.golang.org/github.com/go-sql-driver/mysql/@v/v1.8.1.zip>
  (<https://github.com/go-sql-driver/mysql>)
- <https://proxy.golang.org/github.com/hashicorp/yamux/@v/v0.1.2.zip>
  (<https://github.com/hashicorp/yamux>)

`collect-licenses.py` writes the same addresses, for the version in the build,
in a `SOURCE.txt` next to each license. If we ever change one of those files,
the changed file has to be published under the MPL-2.0.

The Go standard library (BSD-3-Clause) is in every Go program.

## Frontend (npm, runtime dependencies)

`react`, `react-dom`, `clsx`, `lucide-react`, `marked`, `@xterm/xterm`,
`@xterm/addon-webgl` and `@xterm/addon-unicode11`: MIT or ISC. `pdfjs-dist`
(Mozilla PDF.js): Apache-2.0 (its fonts and character maps are not shipped). File icons from
[vscode-symbols](https://github.com/miguelsolorio/vscode-symbols): MIT, see above. Development-only tools (Vite, Tailwind,
TypeScript, Vitest) are not shipped.

## Rust (host and CLI)

About 470 crates. By what each one declares, all are permissive: MIT, Apache-2.0,
BSD-2/3-Clause, ISC, Zlib, CC0-1.0, WTFPL, Unlicense or Unicode (many with dual
licensing). The workspace crates are WezTerm's own, under MIT, and the notice of
WezTerm has to stay in every copy (`LICENSE.md`, `NOTICE.md`).

Some crates carry a C library with its own license, which their `Cargo.toml`
does not mention:

| Library (crate) | License |
| --- | --- |
| OpenSSL 3 (`openssl-src`; Windows and macOS) | Apache-2.0 |
| libssh2 (`libssh2-sys`) | BSD-3-Clause |
| LuaJIT (`luajit-src`) | MIT |
| zlib (`libz-sys`) | Zlib |
| zstd (`zstd-sys`) | BSD-3-Clause or GPL-2.0: we use it under the **BSD** |

## Fonts and icons

The Studio uses the fonts installed on the machine and does not bundle font
files. The application icons may derive from WezTerm artwork; see the
exception in `bethstudio-web/LICENSE`.

## Adding a new third-party dependency

`tools/collect-licenses.py` picks up the license texts and fails the release when
the declared license is not in its `PERMISSIVE` list, or when a copyleft license
shows up in a license file or in a C source of a package that is not in its
`APPROVED` list. `publish-site.ps1` opens the finished packages and checks again.
An entry in `APPROVED` needs the license read and this file updated first.

1. A file copied into the repository by hand: put its license in
   `tools/third-party-licenses/<name>/`.
2. Update this file.
3. Call out the new license in the pull request.

PRs that add GPL, LGPL, AGPL, SSPL or other copyleft licenses will be rejected
unless there is a documented reason.
