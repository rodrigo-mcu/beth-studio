# Build from source

This page shows how to build the host and the CLI (Rust) and the Studio (Go + React), package the installer, and run the tests. Builds exist for Windows only.

## Prerequisites

| Tool | What it is for |
| --- | --- |
| Rust **nightly** (`rustup toolchain install nightly`) | WezTerm uses `edition = 2024`, which is not stable yet. |
| **MSVC** toolchain (Visual Studio 2022 Build Tools, "Desktop development with C++" workload) | Compiler and `nmake`. |
| **Strawberry Perl** | `openssl-sys` needs it to build OpenSSL. MSYS2's perl does not work. |
| **Go 1.24+** | Studio backend. |
| **Node.js** with **pnpm** | React frontend (Vite). |
| WebView2 Runtime | To open the Studio window. |

Perl and MSVC must be on `PATH`. Adjust the MSVC version to yours:

```powershell
$env:PATH = 'C:\Strawberry\perl\bin;' + $env:PATH
```

## 1. Host and CLI (Rust)

```powershell
git clone <this-repository>
cd beth-studio\upstream-wezterm
cargo +nightly build --release -p wezterm -p wezterm-mux-server
```

This produces `bethstudio.exe` (CLI and bridge) and `bethstudio-host.exe` (host). The Cargo packages are still called `wezterm` and `wezterm-mux-server`. To check without producing binaries:

```powershell
cargo +nightly check -p wezterm -p wezterm-mux-server
```

Updating only the CLI is not enough when you change host behavior: build both.

## 2. Studio and frontend (Go + React)

```powershell
cd beth-studio\bethstudio-web
.\build.ps1
```

`build.ps1` does, in order:

1. `pnpm install` and `pnpm build` in `frontend\` (Vite). Produces the Studio page and the phone page.
2. Copies `frontend\dist\*` to `webui\dist` (embedded in Go with `//go:embed`).
3. Generates the executable resources (icon and version) if `go-winres` is installed.
4. `go vet` and `go build`, producing `bethstudio-web.exe` (no console) and `bethstudio-tool.exe` (console, for the SSH and serial terminals).

To skip the frontend when it has not changed: `.\build.ps1 -SkipFrontend`.

`bethstudio-web.exe` talks to the host through `bethstudio.exe cli bridge`. Keep both in the same folder or use `--bethstudio <path>` (see [CLI and API reference](CLI-and-API-reference)).

To run the current checkout, from the repository root:

```cmd
run-bethstudio.cmd
```

`run-bethstudio.cmd` starts `bethstudio-web.exe` from `bethstudio-web\`. The Studio starts and watches the host. Use `run-bethstudio-debug.cmd` only when you want detailed logs.

## 3. Package the installer

First build the Rust code (step 1) and the Studio (step 2). Then, from the root:

```cmd
pack-bethstudio-setup.cmd
```

or `powershell -File pack-bethstudio-setup.ps1`. The script:

1. Checks that `bethstudio.exe` and `bethstudio-host.exe` exist in `upstream-wezterm\target\release` (or in the folder given with `-Dist`).
2. Copies `bethstudio-web.exe`, `bethstudio-tool.exe`, `OpenConsole.exe` and `conpty.dll` there.
3. Builds `bethstudio-setup`, which produces `BethStudio.pkg.zst` (zstd).
4. Appends the package to the installer executable and checks the `BTZSTPKG` footer.

The result is `dist\BethStudio-Setup.exe`, a single file. Usage steps are in [Installation](Installation).

## 4. Run the tests

| What | Command | Where |
| --- | --- | --- |
| Host and bridge modules (`wtinator`) | `cargo +nightly test -p wtinator` | `upstream-wezterm\` |
| Studio backend | `go test ./...` | `bethstudio-web\` |
| Frontend | `npm test` (or `pnpm test`) | `bethstudio-web\frontend\` |

Notes:

- CI runs only `cargo test -p wtinator --lib`, on Linux, plus a check that the required files (`NOTICE.md`, `LICENSE.md` and others) exist. Building the installer and the Studio window is up to you, on Windows.
- The Studio supervisor tests must never run against the real host. Set `BETHSTUDIO_HOST_ID=<unique id>` to isolate them (their own mutex, quit event and files).

## 5. End-to-end test: restore

The script `bethstudio-web\tools\e2e-restore.ps1` tests the supervisor and the restoring of terminals after a crash. It runs everything in isolation: a test host with its own id, a temporary `APPDATA`, and processes that live in `-WorkDir`. It only stops processes whose path is inside `-WorkDir`.

The scenario:

1. A pre-recorded recipe of a host that "already crashed".
2. The test Studio (`--no-window --supervise`) starts the test host, sees that it is empty, and recreates the terminals.
3. Checks the terminals, folders, layout, names and remapped appearance.
4. Kills only the test host: the Studio restarts it and restores again.
5. Restarts only the test Studio (host and terminals alive): nothing is restored a second time.

```powershell
powershell -ExecutionPolicy Bypass -File bethstudio-web\tools\e2e-restore.ps1 -AppDir C:\bs-test\app
```

`-AppDir` must contain `bethstudio-web.exe`, `bethstudio.exe`, `bethstudio-host.exe`, `conpty.dll` and `OpenConsole.exe`. The default `-WorkDir` is `C:\bs-e2e` and must not exist beforehand. Pick a short path: the host socket path must be under 108 characters. Options: `-Distro` (WSL distro for the WSL cases) and `-KeepFiles`.

## Tips

- **Low priority.** `build.ps1` already runs at `BelowNormal` priority and uses at most half the cores. For Cargo, run at low priority and limit jobs (for example `cargo build -j 8`), or the computer may freeze during a full build.
- **`CARGO_TARGET_DIR` outside the repository.** Point it at a folder outside the checkout if you do not want the `target\` folder inside it. The root scripts (`pack-bethstudio-setup.ps1`, `install-bethstudio-release.ps1`) expect the binaries in `upstream-wezterm\target\release`; when you change the target, pass `-Dist` to the packager.
- **The first build takes a while.** Building all of WezTerm takes 10 to 30 minutes. Later builds are incremental. To work only on the host modules, `cargo +nightly build -p wtinator` is enough.
- **Do not install over a host in use.** The terminals live in the host. To test, run the build from `target\release` with `APPDATA` pointing to a short temporary folder, and stop only the processes you started.
- **Formatting.** Run `cargo fmt` before each commit. More rules in `CONTRIBUTING.md`.

## See also

- [Architecture](Architecture)
- [Relationship with WezTerm](Relationship-with-WezTerm)
- [Installation](Installation)
