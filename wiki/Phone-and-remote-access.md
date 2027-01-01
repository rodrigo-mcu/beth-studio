# Phone and remote access

Beth Studio can be used away from the PC in two ways: a web app for the phone, built for talking to agents, and the full Studio opened in another computer's browser. Both go through a Linux program called `bethstudio-proxy`, which runs on a server you already have. For the phone there is also a way with no server at all, through a Cloudflare Tunnel (see [Option C](#option-c-phone-through-cloudflare-no-server)).

All of this is optional and off by default. Without any setup, Beth Studio only listens on `127.0.0.1` (see [Security and privacy](Security-and-privacy)).

## How it works

The network architecture, in generic terms:

```
phone ───HTTPS──> bethstudio-proxy (on the server) ────────────────────┐
                  (gets the certificate by itself)                    │ tunnel
laptop ──HTTPS──> (same path, under /studio/)                         │ opened
                                                                      │ by the PC
                                    Beth Studio on the PC <───────────┘
```

- **PC.** Beth Studio still listens only on `127.0.0.1`, with no login screen. When the link is configured, it dials out itself, to `wss://meu-dominio.exemplo`, and reconnects if the connection drops. Nobody needs to open a port on the home router.
- **Server.** `bethstudio-proxy` receives the phone and the PC's tunnel. There are two modes. In **its own HTTPS mode** (`-tls`, the one the wizard installs) it serves ports 443 and 80 itself and takes care of the Let's Encrypt certificate: no other program on the server. In **behind-a-proxy mode** (`-listen`) it listens only locally, and the HTTPS proxy you already have terminates TLS and forwards the domain (including WebSocket) to the TCP port or the Unix socket.
- **Phone or laptop.** They open `https://meu-dominio.exemplo` (phone app) or `https://meu-dominio.exemplo/studio/` (full Studio).

In its own HTTPS mode, the browser padlock is the certificate of `bethstudio-proxy` itself. In behind-a-proxy mode, it is the certificate of the server's HTTPS proxy, and between it and `bethstudio-proxy` the traffic stays on the same machine. The link from the PC to the domain is authenticated by a secret carried inside the "server line" (see below).

## How to use it

**Configurações → Celular** (Settings → Phone) starts with what you use every day: the **Conectar celular** (Connect phone) box with the QR code, and **Aparelhos conectados** (Connected devices) below it. The setup options in the steps below (Cloudflare, own server, the VPS installer, the authenticator, phone launchers and the remote Studio) are under **Configuração do acesso** (Access setup), collapsed. With nothing set up yet, the top box shows three steps and **Configurar o acesso** (Set up access), which opens that part.

### Option A: the "Instalar servidor" wizard (clean VPS, no terminal)

For a **new VPS used only for this** (Debian 11/12/13 or Ubuntu 22.04/24.04/26.04, amd64 or arm64). In **Configurações → Celular → Instalar servidor** (Settings → Phone → Install server):

There are **two independent parts**; do only the one you need.

**Part 1: Endereço (DNS) (Address (DNS)), optional.** Use it if your domain is on Cloudflare and you want the Studio to create the name. If your DNS is with another provider (Cloud DNS, Registro.br, etc.) or the name already exists, skip it: in part 2 you just type the name and create the A record there.

1. **Cloudflare.** Paste an API token with the **Zone → DNS → Edit** and **Zone → Zone → Read** permissions (only on the zone you will use). The wizard lists the zones; choose the zone and the subdomain (for example `agentes.exemplo.com`).
   The record is always **DNS only (grey cloud)**: the server requests the certificate from Let's Encrypt by itself, and that requires the internet to reach it directly. Cloudflare's orange cloud is not offered because it sits in the middle of that challenge (the TLS-ALPN challenge, on port 443, does not pass through it, and the HTTP challenge depends on zone settings such as *Always Use HTTPS* and WAF rules, which the wizard does not control).
2. **Server IP.** The wizard creates the A (or AAAA) record pointing the name to it. Repeating it does not duplicate anything and does not touch records the wizard did not create.

**Part 2: Servidor (VPS) (Server (VPS)).** Step 1 of 3:

1. **Server.** IP (or name), SSH port, user, and password **or** private key (paste the text or choose the file; passphrase optional). If the user is not root, it needs sudo (enter its password).
2. **Fingerprint.** The wizard shows the SHA256 of the server's key. Compare it with your provider's dashboard and confirm. If it was already confirmed before, it says so; if it **changed**, it blocks until you confirm on purpose (normal only if the server was reinstalled).
3. **Options and "Ver o que será feito"** (See what will be done). The **phone address** (already filled in if you did part 1; otherwise type the name that points to the server), the phone password and automatic security updates. The button lists every step and every command that will run on the server.
4. **Install.** Progress appears step by step: connection, check (if the server is **not** clean, it stops and explains, without deleting anything), DNS check (if the name does not point to the server yet, it says which record to create and continues; the certificate is only issued once the name resolves), `bethstudio-proxy`, firewall, updates, HTTPS certificate, pairing and end-to-end test. At the end: the address, a **QR code** and the link state.

If something fails, the screen shows the step, the error and what to do. Just run it again: the wizard checks what already exists and continues, without duplicating anything. After the installation the same screen offers **Atualizar o servidor** (Update the server; sends the program embedded in this Studio), **Ver estado** (View state) and **Ver logs** (View logs), **Trocar senha do celular** (Change phone password) and **Remover o servidor** (Remove the server; stops the service and deletes the program, the data with the certificates, the `bethstudio` service user and **only** the DNS records the wizard itself created; it does not uninstall packages and does not close ports).

What it installs: **only `bethstudio-proxy`**, as a systemd service. It serves HTTPS by itself (ports 443 and 80), with a Let's Encrypt certificate obtained and renewed automatically, HTTP→HTTPS redirect, WebSocket, HSTS and `nosniff`. It runs as the `bethstudio` user (no shell, not root), with permission only to open ports 80 and 443. There is no Caddy, nginx, extra apt repository or GPG key. `ufw` allows only SSH, 80 and 443 (the SSH port is allowed **before** the firewall is turned on). If your provider has its own firewall in its dashboard, open 80 and 443 there too.

Security: the SSH password, the key, the passphrase and the Cloudflare token stay only in memory during the wizard (never on disk or in a log); that is why Update, View state and Remove ask for the credentials again. Only `vps-server.json` (server, domain, record ids, fingerprint) and `vps-hostkeys.json` are saved on the PC, with no secrets. The server program comes **inside the Studio** (checked by SHA-256 before use, and again on the server after upload), so it works offline and nothing is downloaded without a checksum. The wizard's routes only answer the Studio window on the PC: the phone and the remote Studio cannot reach them.

Script for testing with a real VPS and Cloudflare account: `bethstudio-web/docs/INSTALADOR-VPS-teste-manual.md`.

### Option B: install by hand behind the proxy you already have

### B1. Install `bethstudio-proxy` on the server

Download the Linux program from `https://bethstudio.dev/download/proxy-linux-amd64` or `https://bethstudio.dev/download/proxy-linux-arm64`, check it against `https://bethstudio.dev/download/sha256sums` and unpack it (`tar xzf bethstudio-proxy-linux-amd64.tar.gz`). The folder has the program, `bethstudio-proxy`, and its licenses. It is available since version 0.9.0. To build it yourself: `GOOS=linux GOARCH=amd64 go build -o bethstudio-proxy ./cmd/bethstudio-proxy`, inside `bethstudio-web/` (see [Build from source](Build-from-source)).

When you run the program in a terminal, it asks what to do: install, start, stop, restart or remove the service. During installation you choose:

- the folder where it keeps its configuration and the link secret;
- the domain it accepts (a different `Host` is refused);
- how the phone reaches it: `host:port` (for example `127.0.0.1:8787`) or a Unix socket (`unix:/path/to.sock`) behind your HTTPS proxy, **or** direct HTTPS (`-tls`, which serves 443 and 80 and obtains the certificate).

With all options on the command line it asks nothing, so systemd can start it by itself:

```
bethstudio-proxy -listen 127.0.0.1:8787 -domain meu-dominio.exemplo -data /var/lib/bethstudio-proxy
bethstudio-proxy -listen unix:/run/bethstudio-proxy.sock -domain meu-dominio.exemplo -data /var/lib/bethstudio-proxy
bethstudio-proxy -tls -domain meu-dominio.exemplo -data /var/lib/bethstudio-proxy [-acme-email eu@exemplo.com] [-acme-staging]
```

**`-tls` mode** requests the Let's Encrypt certificate for the domain (and only for it), stores it in `<data folder>/certs` (permission 0700) and renews it by itself. It requires the domain to point to the server and ports 80 and 443 to be free and open. It speaks TLS 1.2 or 1.3, redirects HTTP to HTTPS, sends HSTS (180 days, no subdomains) and `nosniff`, and does not use HTTP/2 (the phone's and the PC's WebSocket need HTTP/1.1). The client IP, used for the attempt limit, is the connection's; an `X-Forwarded-For` sent by the client never counts. `-acme-staging` uses the Let's Encrypt test environment (no request limit; the browser does not trust the certificate and HSTS is not sent). With `-service` and `-tls`, the unit runs as the `bethstudio` user (created if missing), with `CAP_NET_BIND_SERVICE` and `ProtectSystem=strict`. The `-listen` modes stay as before (unit runs as root).

The `-service` option installs and starts it as a systemd service (`bethstudio-proxy.service`, restarted automatically on failure). Then point your HTTPS proxy's domain at that port or socket. If your proxy uses `X-Forwarded-For`, keep `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` (nginx example): `bethstudio-proxy` uses the last address in that list as the client IP. Without it, every request seems to come from the same IP and the per-IP limit becomes a global limit.

At the end, the program prints a line starting with `bethstudio://link`. It contains the domain and the link secret. Treat it like a password: whoever has this line can connect a PC to your proxy.

### B2. Link the PC to the proxy (Option A does this by itself)

1. In Beth Studio, open **Configurações → Celular** (Settings → Phone).
2. Paste the line into **Linha do servidor** (Server line).
3. Type the **Senha do celular** (Phone password), at least 8 characters. To keep the current password later, leave the field blank.
4. Click **Salvar** (Save).

The same screen shows the link state: **Conectado** (Connected), **Conectando…** (Connecting…) or **Desconectado** (Disconnected), with the reason when there is one. It also shows the address to open on the phone. If the link drops, the computer retries by itself.

> Suggested screenshot: Configurações → Celular with the line pasted, the password filled in and the "Conectado" indicator.

### Option C: phone through Cloudflare (no server)

In **Configurações → Celular → "Celular pela Cloudflare (sem servidor)"** (Phone through Cloudflare (no server)), type a Cloudflare API token (with **Account › Cloudflare Tunnel › Edit**, **Zone › DNS › Edit** and **Zone › Zone › Read**), the address you want (for example `celular.seudominio.com.br`, a subdomain of a domain whose DNS is on Cloudflare) and the phone password.

- The Studio creates the tunnel and the DNS record through the Cloudflare API, downloads the official `cloudflared` (only if its digital signature is Cloudflare's), and keeps it running with the Studio, reconnecting when it drops and when the Studio opens again.
- It only connects out from this PC to Cloudflare: no router port, no VPN. Phone requests reach the Studio on a port only this PC sees. The password, pairing and devices work the same as with the server.
- It is free, and the phone uses the nearest Cloudflare data center.
- The API token can be kept (encrypted) so you can remove or reconfigure later. **Remover** (Remove) deletes only the tunnel and the DNS record the Studio created.
- Saving a server line in the section below switches back to the server.
- This option has not yet been tested with a real Cloudflare account.

### 3. Use it on the phone

**With the QR code (recommended).**

1. On the PC, open **Configurações → Celular** (Settings → Phone). When the phone access is set up, the **Conectar celular** (Connect phone) box at the top already shows the QR code.
2. In the Beth Studio app tap **Escanear QR code**, or point the iPhone camera at the code (or copy the link and send it to the phone).
3. The phone opens already signed in. That's it: no domain and no password.

The same QR code works for the app's scanner and for the iPhone camera (which opens it in Safari). Under **Mais opções** (More options) there is also a QR code that opens the app directly (`bethstudio://pair?domain=&token=`).

The link is valid for **5 minutes** and **once only**. Generating another one invalidates the previous one. If the phone shows "Link inválido ou expirado" (Invalid or expired link), generate a new one.

**With the password (alternative).**

1. On the phone, open `https://meu-dominio.exemplo`.
2. Sign in with the phone password. The sign-in screen says: "Entre com a senha do celular que você criou no PC, em Configurações → Celular." (Sign in with the phone password you created on the PC, in Configurações → Celular.)

Then choose the agent in the list and answer.

The app can be installed on the home screen (manifest, icons and service worker). If the PC is offline, the app opens and says the computer is disconnected, with **"Visto pela última vez às HH:MM de dd/mm"** (Last seen at HH:MM on dd/mm) and an automatic retry every 15 seconds. The service worker caches only the app, never `/api` or `/ws`.

### Connected devices

Every phone that signs in (with the QR code or the password) becomes a **device**, with a name suggested by the browser (for example "iPhone — Safari"), sign-in date, last use and last IP. In **Configurações → Celular → Aparelhos conectados** you can:

- **Renomear** (Rename) a device;
- **Revogar** (Revoke) a device: the session drops immediately, including the open connection, and the phone goes back to the sign-in screen;
- **Revogar todos** (Revoke all).

A device session expires after **90 days without use** (and, in any case, 365 days after sign-in). **Changing the phone password does not revoke devices already connected**; to drop them, use Revogar. Remote Studio sessions are still ended when the password changes.

> Suggested screenshot: the terminal list on the phone, with an agent waiting for an answer at the top.

## The phone app

It is a web app separate from the Studio (`phone.html`, its own build). The phone domain does not serve any file of the PC Studio. The app itself is public because it carries no data; what shows terminals and voice comes through `/api` and `/ws`, which require the session.

What it does:

- **Lists** each running terminal only once (a tab, the sidebar and side-by-side splits do not duplicate the entry). Agents waiting for an answer come first, with how long they have waited; the terminal last opened on the phone comes at the top of the rest.
- **Searches** with **Procurar terminal** (Find terminal), by name, folder, type or host, ignoring accents, and type chips (Agents, WSL, PowerShell, cmd, Git Bash, SSH), showing only the types that exist.
- **One terminal at a time**, in large type, with history scrolling, text size and line wrapping. The agents' `───` lines become thin dividers.
- **Quick keys** that send 1, 2, 3, up arrow, down arrow, Enter and Esc, for agent menus.
- **Enviar** (Send) pastes the text into the terminal and presses Enter, so the agent carries on by itself. Drafts survive leaving and coming back.
- **Falar** (Speak) records with a level meter. The audio is uploaded to the PC and transcribed there; the AI correction streams into the field itself. The text lands in the field for review, with **Voltar ao que foi transcrito** (Back to what was transcribed) and **Apagar** (Clear). Nothing goes to the terminal before **Enviar**. On iPhone, when Safari's recorder delivers an empty file, the phone sends a WAV recorded in parallel.
- **Anexar imagem ou print** (Attach image or screenshot) saves the image on the PC (large photos are reduced to JPEG first) and puts the link in the text; it only goes to the terminal with **Enviar**. The limit is 25 MB.
- **Themes**: Automático (Automatic, follows the phone), Claro (Light), Escuro (Dark), Grafite (Graphite), Nord, Dracula, Solarized escuro (Solarized dark), Solarized claro (Solarized light) and Alto contraste (High contrast).
- **Sair deste celular** (Sign out of this phone) ends the device's session.

What the phone **cannot** access: databases, SSH, SFTP, files, folder picking, Studio themes and fonts, and settings. Only the list, follow, scroll, send text and paste operations pass through the phone tunnel, plus the voice and image requests. The phone never receives the voice provider's address or key: transcription and correction happen on the PC.

See also [Agents and voice](Agents-and-voice).

## Full Studio in the browser

The same tunnel serves the whole Studio at `https://meu-dominio.exemplo/studio/`, for following agents from a laptop, for example. It is **off** by default.

### Turning it on

1. In **Configurações → Celular**, scroll to **Studio completo pelo navegador** (Full Studio in the browser).
2. Click **Configurar o segundo fator** (Set up the second factor). The screen shows a QR code (scan it with an authenticator app such as Google Authenticator, Microsoft Authenticator, 1Password or Aegis) and the key as text, for those without a camera.
3. Type the 6-digit code and click **Confirmar** (Confirm).
4. Check the box that turns on the remote Studio. It only turns on with the second factor configured.

> Suggested screenshot: the "Studio completo pelo navegador" section with the second-factor QR code.

### Signing in

The sign-in page asks for **Senha** (Password; the same as the phone's) and **Código** (Code; TOTP: SHA-1, 6 digits, 30 seconds, accepts one step back and one forward; the same code does not work twice). The page uses no JavaScript. The error message does not say which of the two was wrong.

### Sessions

- A session closes after 12 hours without use and after 7 days, even while in use.
- Only the SHA-256 of the token is stored on disk (`remote-sessions.json`).
- The **Sessões abertas** (Open sessions) section lists browser, IP and last use, with **Encerrar** (End) and **Encerrar todas** (End all).
- Changing the password, changing the second factor or turning off access ends all remote sessions.
- While someone is connected, the PC Studio shows a badge in the corner, **Studio remoto conectado** (Remote Studio connected). Clicking it opens the sessions screen.

### What changes in the remote Studio

The remote Studio gives broad control: whoever signs in can work with this PC's terminals, files, databases and SSH as if sitting at it. That is why it has two factors. Anything that would open something on the PC's screen is not available through the tunnel (the server answers "Disponível só no PC", meaning Available only on the PC):

- picking a folder, Open, Save as, Show in Explorer and opening with the default program;
- opening a link in the PC's browser (in the remote Studio, links open in the user's own browser);
- native Database and SFTP windows (in the remote Studio they open in another tab);
- saving history or a screenshot through a dialog.

Instead, the remote Studio uses an in-page folder browser, "Salvar uma cópia" (Save a copy) becomes a download, and **Destacar em janela** (Detach into a window) does not exist. The remote Studio never changes the size of the terminals in the host: the interface shows the host's size, scaled to fit. The native window and the PC Studio do not change when the laptop opens it. The access setup screens (`/api/phone/setup`, `/api/remote*`) also stay PC-only.

## Details and limits

**Phone password.** Created on the PC, at least 8 characters. Only the hash (bcrypt) is stored on the PC, in the encrypted Windows secrets. `bethstudio-proxy` does not store the password. Each device's session lasts 90 days without use (365 at most), in an `HttpOnly`, `Secure`, `SameSite=Strict` cookie; only the SHA-256 of the token is stored on the PC. The phone sign-in asks only for the password; the second factor applies only to the remote Studio. The phone cookie never opens the remote Studio (the remote Studio cookie has `Path=/studio`).

**The server line is not the password.** It only authorizes this PC to connect to your proxy, and it is kept in Beth Studio's local secrets. A new link with the same line replaces the previous one.

**Attempt limit.** It applies to the phone sign-in and the remote Studio sign-in:

- per IP: 5 consecutive errors lock that IP for 1 minute; each new lock doubles, up to 15 minutes; the counter resets after 1 hour without errors;
- global: 30 errors in 10 minutes, across all IPs, refuse sign-in through the tunnel until the window passes. The Studio on the PC is not affected;
- the QR code link counts the same way: a wrong, expired or already used link is a failed attempt;
- `bethstudio-proxy` also limits `/api/phone/login` and `/api/phone/pair` to 20 attempts per minute per IP (response 429), just to spare the PC.

The IP comes from the proxy (which overwrites the `X-BethStudio-Client` header), so changing headers on the phone does not get around the limit.

**Checks on every request through the tunnel.** The `Host` must be the configured domain. Requests that change something, and the WebSocket, need an `Origin` equal to `https://meu-dominio.exemplo`. There is a strict content security policy (CSP), `X-Frame-Options: DENY` and `Referrer-Policy: same-origin`.

**Log.** Sign-ins, wrong passwords or codes, lockouts and ended sessions go to `remote-access.log` (in `%LOCALAPPDATA%\bethstudio-web`). **Configurações → Sobre** (Settings → About) shows the file's path.

**Read-only mode.** If Beth Studio was started with `--read-only` (a command-line option meant for testing), the phone shows "O PC está em somente leitura" (The PC is in read-only mode) in the message field and refuses sending, pasting, voice and images. There is no button for this in the interface.

**Trust in the server.** TLS terminates at the server's HTTPS proxy, so whoever controls that server can see the traffic passing through it (terminal text, what you type). To sign in, that person would still need the password (and the code, for the remote Studio), but the content is not end-to-end encrypted beyond the proxy's TLS. Use a server that is yours and that you trust.

**Phone QR code.** The **Conectar celular** QR code leads to `https://meu-dominio.exemplo/#pair=<token>`. The token sits after the `#`, which the browser does not send to the server (it does not appear in the proxy log or in `Referer`); the app reads it, removes it from the address bar and exchanges it for a session with a POST. Do not confuse it with the remote Studio's second-factor QR code (authenticator app).

**Last seen.** `bethstudio-proxy` records the time the PC was online (on connect, every 30 seconds and on disconnect) in the `last-seen` file in its data folder, so the information survives a proxy restart. The public "computer disconnected" page shows only that time, nothing else. This needs the new version of `bethstudio-proxy` on the server.

**Out of scope.** A native app with notifications, several people on the same proxy, and simultaneous layout editing in both Studios (the last write wins).

## The native app (iOS and Android)

The app is in `bethstudio-mobile/`, open source under the MIT license like the rest. It is a thin shell around the phone web app above: a WebView on the same page, plus native recording, a persistent send queue and secure storage for the connection. The ready-made app in the store is paid (a subscription). To use the phone for free, open the web page in the browser or build your own app: [`bethstudio-mobile/README.md`](https://github.com/rodrigo-mcu/beth-studio/blob/main/bethstudio-mobile/README.md).

- **Connecting.** The first screen has **Escanear QR code do Beth Studio** (Scan the Beth Studio QR code); the camera permission is asked only when you tap it. The app accepts the QR code from **Conectar celular** and rejects any other QR code with an explanation. It stores the domain and the device session in the phone's secure storage, not the password. Typing the domain and the password still works. If the PC revokes the device, the app asks for a new QR code.
- **One bar.** With the current phone page the app's own top bar disappears and only the page header remains. The app's items, **Áudios e textos** (Recordings and texts, with the send-queue count) and **Trocar servidor ou senha** (Change server or password), are in the page's ⋮ menu. The app bar comes back while recording, on the error screen, on screens without ⋮, and with an older page.
- **One microphone.** The microphone button next to the message field records through the app. With an older page, the app keeps its own microphone at the top.
- Text size in the chat, and Claude's suggestion above the field, work the same as in the browser (see [Agents and voice](Agents-and-voice#talking-to-the-agent-from-the-phone)).

How the page and the app talk to each other, and which combinations of old and new versions work, is in `bethstudio-mobile/docs/ARQUITETURA.md`.

To see how the rest fits together, see [Architecture](Architecture), [Tray and supervision](Tray-and-supervision) and [Persistent host and restore](Persistent-host-and-restore).
