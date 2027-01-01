# Support

Beth Studio is maintained by one person, in their spare time. This file says what you can expect.

## What is supported

| | Status |
| --- | --- |
| **Windows 10 / 11 (64-bit)** | Supported. This is where the project is developed and tested. |
| **macOS** | Early version for Apple Silicon (macOS 14 or later), less tested than Windows. |
| **Linux** | Not yet as a download. Help is welcome (open an issue first). |
| **Native terminal window** | Removed. Beth Studio is the web interface (the Studio, in a WebView2 window or in the browser) plus the persistent host. |
| **Version** | Only the latest published version receives fixes. |

## Where to ask for help

1. Read the [**wiki**](https://github.com/rodrigo-mcu/beth-studio/wiki): installation, FAQ and troubleshooting.
2. Search the **issues** to see whether the topic has come up before.
3. Open a new issue with: the version (**Configurações > Sobre**, Settings > About), the Windows version, what you expected, what happened and, if you can, the relevant part of `%APPDATA%\bethstudio\host-life.log`. **Do not paste passwords, tokens or keys.**

There is no guaranteed response time. Issues are at [rodrigo-mcu/beth-studio](https://github.com/rodrigo-mcu/beth-studio/issues). Small pull requests with tests are usually reviewed faster (see `CONTRIBUTING.md`).

## Security

Security issues do **not** go in a public issue. Use *Security > Advisories > Report a vulnerability* on GitHub (see `docs/SECURITY.md`).

## What the project does not do

- There is no telemetry and no automatic data sending. Anything that leaves your computer (voice, AI providers, remote access) happens only when you configure it (see `docs/PRIVACY.md`).
- There is no warranty of any kind; the license is the one in `LICENSE.md`.
